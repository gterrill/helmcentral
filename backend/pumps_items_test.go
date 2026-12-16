package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
)

// Pump items, their wiring to the controller, the routes and the hooks that
// carry a pump's alarm to the same places the hot water alarms go.

// pumpItemsRig is a document store with the generic profiles, settings, and a
// black water tank item with a pump item inside it.
type pumpItemsRig struct {
	t        *testing.T
	store    *documentStore
	settings string
	tank     equipmentItem
	pump     equipmentItem
}

func newPumpItemsRig(t *testing.T) *pumpItemsRig {
	t.Helper()
	store := withTestDocumentStore(t)
	if err := seedGenericProfiles(store.db); err != nil {
		t.Fatal(err)
	}
	noProfileProblems(t)
	invalidateSourceItems()
	invalidateEquipmentRefs()
	r := &pumpItemsRig{t: t, store: store, settings: writeTestSettings(t, "127.0.0.1", 3000)}
	t.Setenv("SETTINGS_FILE", r.settings)
	r.tank = mustCreate(t, store, equipmentItem{Name: "Black water PORT", ProfileID: genericProfileID(profileKindTank), Sources: oneSource("tanks.blackWater.0")})
	partOf := r.tank.ID
	r.pump = mustCreate(t, store, equipmentItem{
		Name: "Macerator port", ProfileID: genericProfileID(profileKindPump), PartOf: &partOf,
		Sources: oneSource(pumpTestSource),
	})
	invalidateSourceItems()
	invalidateEquipmentRefs()
	return r
}

func (r *pumpItemsRig) seedRoles(roles vesselRoles) {
	r.t.Helper()
	settingsWriteMu.Lock()
	defer settingsWriteMu.Unlock()
	settings, err := readSettings(r.settings)
	if err != nil {
		r.t.Fatal(err)
	}
	block, err := rolesBlockMap(roles)
	if err != nil {
		r.t.Fatal(err)
	}
	settings["roles"] = block
	if err := writeSettings(r.settings, settings); err != nil {
		r.t.Fatal(err)
	}
}

// ----- the kind and the limit -----

func TestPumpIsAPickableKindWithItsOwnGenericProfile(t *testing.T) {
	def, ok := equipmentKindDefFor("pump")
	if !ok || def.Label != "Pump" || !def.Pickable || def.RunsWithItem {
		t.Fatalf("%+v %v", def, ok)
	}
	if genericProfileID("pump") != "generic.pump" || !validEquipmentKind("pump") {
		t.Fatal("generic.pump")
	}
}

func TestAPumpLimitIsZeroOrTenToSixHundredAndOnlyAPumpMayHoldOne(t *testing.T) {
	store := storeWithKinds(t)
	cases := []struct {
		name    string
		profile string
		limit   int
		ok      bool
	}{
		{"default", profileKindPump, 0, true},
		{"lowest", profileKindPump, 10, true},
		{"highest", profileKindPump, 600, true},
		{"too short", profileKindPump, 9, false},
		{"too long", profileKindPump, 601, false},
		{"negative", profileKindPump, -5, false},
		{"not a pump", profileKindTank, 30, false},
		{"no profile", "", 30, false},
		{"not a pump but zero", profileKindTank, 0, true},
	}
	for _, tc := range cases {
		profile := ""
		if tc.profile != "" {
			profile = genericProfileID(tc.profile)
		}
		item, err := store.CreateEquipment(equipmentItem{Name: tc.name, ProfileID: profile, PumpLimitS: tc.limit})
		if tc.ok != (err == nil) {
			t.Errorf("%s: err %v", tc.name, err)
			continue
		}
		if err != nil {
			if !errors.Is(err, errEquipmentSourceInvalid) || !strings.Contains(err.Error(), "pump") {
				t.Errorf("%s: a 400 that says what is wrong: %v", tc.name, err)
			}
			continue
		}
		if got := mustGet(t, store, item.ID); got.PumpLimitS != tc.limit {
			t.Errorf("%s: saved %d", tc.name, got.PumpLimitS)
		}
	}
}

func TestChangingAPumpToAnotherKindWhileItHoldsALimitIsRefused(t *testing.T) {
	store := storeWithKinds(t)
	item := mustCreate(t, store, equipmentItem{Name: "P", ProfileID: genericProfileID(profileKindPump), PumpLimitS: 200})
	item.ProfileID = genericProfileID(profileKindTank)
	if _, err := store.UpdateEquipment(item.ID, item); err == nil {
		t.Fatal("a limit on a tank")
	}
	item.PumpLimitS = 0
	if _, err := store.UpdateEquipment(item.ID, item); err != nil {
		t.Fatalf("after the limit is cleared: %v", err)
	}
}

func TestThePumpLimitIsReadOnlyToMateAndSurvivesMateEditingTheItem(t *testing.T) {
	env := newProposalEnv(t)
	if err := seedGenericProfiles(env.docs.db); err != nil {
		t.Fatal(err)
	}
	noProfileProblems(t)
	pump := env.equipment(t, equipmentItem{Name: "Macerator", ProfileID: genericProfileID(profileKindPump), PumpLimitS: 90})
	env.advance()

	msg := proposeError(t, env.deps, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"pump_limit_s":300}}]}`, pump.ID))
	if !strings.Contains(msg, "pump_limit_s") || !strings.Contains(msg, "read-only") {
		t.Fatalf("Mate cannot change the limit: %s", msg)
	}
	env.applyOK(t, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"name":"Macerator port"}}]}`, pump.ID))
	got, _ := env.docs.GetEquipment(pump.ID)
	if got.Name != "Macerator port" || got.PumpLimitS != 90 {
		t.Fatalf("an edit by Mate kept the limit: %+v", got)
	}
	snap := equipmentSnapshot(got)
	if snap.Fields["pump_limit_s"] != 90 {
		t.Fatalf("a read shows it: %v", snap.Fields["pump_limit_s"])
	}
	for _, f := range equipmentRecordType().Fields {
		if f.Name == "pump_limit_s" && f.Writable {
			t.Fatal("pump_limit_s must not be writable for Mate")
		}
	}
}

func TestMateChangingAPumpToAnotherKindDropsItsLimit(t *testing.T) {
	env := newProposalEnv(t)
	if err := seedGenericProfiles(env.docs.db); err != nil {
		t.Fatal(err)
	}
	newTestProfileStore(t)
	loadEngineProfiles()
	pump := env.equipment(t, equipmentItem{Name: "Macerator", ProfileID: genericProfileID(profileKindPump), PumpLimitS: 90})
	env.advance()

	env.applyOK(t, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"profile_id":%q}}]}`, pump.ID, genericProfileID(profileKindTank)))
	got, _ := env.docs.GetEquipment(pump.ID)
	if got.ProfileID != genericProfileID(profileKindTank) || got.PumpLimitS != 0 {
		t.Fatalf("the kind changed and the limit went with it: %+v", got)
	}
}

// A profile that cannot be read has no kind, and an unreadable kind is never
// taken for "not a pump": the limit it holds is kept.
func TestAPumpLimitIsKeptWhenTheKindCannotBeRead(t *testing.T) {
	store := storeWithKinds(t)
	q := store.db
	if err := validatePumpLimit(q, equipmentItem{ProfileID: "no.such.profile", PumpLimitS: 30}); err != nil {
		t.Fatalf("an in-range limit on an unreadable kind: %v", err)
	}
	if err := validatePumpLimit(q, equipmentItem{ProfileID: "no.such.profile", PumpLimitS: 5}); err == nil || !strings.Contains(err.Error(), "10") {
		t.Fatalf("the range still holds: %v", err)
	}
	if err := validatePumpLimit(q, equipmentItem{ProfileID: genericProfileID(profileKindTank), PumpLimitS: 30}); err == nil {
		t.Fatal("a known other kind is still refused")
	}
}

func TestMateEditingAPumpWhoseProfileCannotBeReadKeepsItsLimit(t *testing.T) {
	env := newProposalEnv(t)
	if err := seedGenericProfiles(env.docs.db); err != nil {
		t.Fatal(err)
	}
	noProfileProblems(t)
	pump := env.equipment(t, equipmentItem{Name: "Macerator", ProfileID: genericProfileID(profileKindPump), PumpLimitS: 90})
	env.advance()
	profiles, problems := engineProfiles()
	storeEngineProfiles(profiles, []engineProfileProblem{{ID: genericProfileID(profileKindPump), Error: "unreadable"}})
	t.Cleanup(func() { storeEngineProfiles(profiles, problems) })

	env.applyOK(t, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"name":"Macerator port"}}]}`, pump.ID))
	got, _ := env.docs.GetEquipment(pump.ID)
	if got.Name != "Macerator port" || got.PumpLimitS != 90 {
		t.Fatalf("the kind could not be read, so the limit stays: %+v", got)
	}
}

func TestThePumpLimitSavesThroughTheItemEndpoint(t *testing.T) {
	r := newPumpItemsRig(t)
	body := `{"name":"Macerator port","part_of":"` + r.tank.ID + `","sources":{"switch":"` + pumpTestSource + `"},"profile_id":"generic.pump","pump_limit_s":300}`
	code, out := putItem(t, r.pump.ID, body)
	if code != http.StatusOK {
		t.Fatalf("%d %s", code, out)
	}
	if got := mustGet(t, r.store, r.pump.ID); got.PumpLimitS != 300 {
		t.Fatalf("%d", got.PumpLimitS)
	}
	if code, out = putItem(t, r.pump.ID, strings.Replace(body, `"pump_limit_s":300`, `"pump_limit_s":5`, 1)); code != http.StatusBadRequest || !strings.Contains(out, "pump") {
		t.Fatalf("%d %s", code, out)
	}
	if !strings.Contains(out, "10") || !strings.Contains(out, "600") {
		t.Fatalf("says the range: %s", out)
	}
}

// ----- roles -----

func TestAPumpItemCannotBeTheHotWaterHeater(t *testing.T) {
	items := []sourceItem{
		{ID: "p", Name: "Macerator port", Source: pumpTestSource, Group: sourceSwitch, Instance: "czone.macerator-pump-port", Kind: profileKindPump},
		{ID: "h", Name: "Hot water", Source: hwSwitchSource, Group: sourceSwitch, Instance: "gx.gxInternalRelay2", Kind: profileKindHeater},
	}
	err := validateVesselRoles(vesselRoles{HotWaterHeater: "p"}, items, nil)
	if err == nil || err.Field != "roles.hot_water_heater" || !strings.Contains(err.Message, "pump") || !strings.Contains(err.Message, "Macerator port") {
		t.Fatalf("%+v", err)
	}
	if err := validateVesselRoles(vesselRoles{HotWaterHeater: "h"}, items, nil); err != nil {
		t.Fatalf("the real heater still works: %+v", err)
	}
}

// ----- which items are controllable pumps -----

func TestLoadPumpConfigsFindsKindPumpWithASwitchInsideATank(t *testing.T) {
	r := newPumpItemsRig(t)
	cfgs, err := loadPumpConfigs(r.settings)
	if err != nil || len(cfgs) != 1 {
		t.Fatalf("%v %+v", err, cfgs)
	}
	c := cfgs[0]
	if c.ItemID != r.pump.ID || c.Name != "Macerator port" || c.Switch != pumpTestSource || c.LimitS != 120 ||
		c.TankItemID != r.tank.ID || c.TankName != "Black water PORT" || c.TankID != "blackWater.0" || c.TankSource != "tanks.blackWater.0" {
		t.Fatalf("%+v", c)
	}

	item := mustGet(t, r.store, r.pump.ID)
	item.PumpLimitS = 45
	if _, err := r.store.UpdateEquipment(item.ID, item); err != nil {
		t.Fatal(err)
	}
	invalidateEquipmentRefs()
	if cfgs, _ := loadPumpConfigs(r.settings); len(cfgs) != 1 || cfgs[0].LimitS != 45 {
		t.Fatalf("the limit in force: %+v", cfgs)
	}
}

func TestAPumpThatIsNotControllableIsNotListed(t *testing.T) {
	r := newPumpItemsRig(t)
	// Not inside a tank, inside something that holds no tank, with no switch,
	// not of kind pump, and the hot water heater's own item.
	loose := mustCreate(t, r.store, equipmentItem{Name: "Loose pump", ProfileID: genericProfileID(profileKindPump), Sources: oneSource("electrical.switches.loose")})
	engine := mustCreate(t, r.store, equipmentItem{Name: "Engine bay"})
	inEngine := engine.ID
	mustCreate(t, r.store, equipmentItem{Name: "Bilge", ProfileID: genericProfileID(profileKindPump), PartOf: &inEngine, Sources: oneSource("electrical.switches.bilge")})
	partOf := r.tank.ID
	mustCreate(t, r.store, equipmentItem{Name: "No switch", ProfileID: genericProfileID(profileKindPump), PartOf: &partOf})
	mustCreate(t, r.store, equipmentItem{Name: "Other kind", ProfileID: genericProfileID(profileKindOther), PartOf: &partOf, Sources: oneSource("electrical.switches.other")})
	heater := mustCreate(t, r.store, equipmentItem{Name: "Heater pump", ProfileID: genericProfileID(profileKindPump), PartOf: &partOf, Sources: oneSource("electrical.switches.heater")})
	invalidateEquipmentRefs()
	r.seedRoles(vesselRoles{HotWaterHeater: heater.ID})
	_ = loose
	cfgs, err := loadPumpConfigs(r.settings)
	if err != nil || len(cfgs) != 1 || cfgs[0].ItemID != r.pump.ID {
		t.Fatalf("only the one controllable pump: %v %+v", err, cfgs)
	}
}

func TestLoadPumpConfigsFailsLoudlyWhenTheRolesCannotBeRead(t *testing.T) {
	r := newPumpItemsRig(t)
	r.seedRoles(vesselRoles{})
	settingsWriteMu.Lock()
	settings, _ := readSettings(r.settings)
	settings["roles"] = "not a block"
	_ = writeSettings(r.settings, settings)
	settingsWriteMu.Unlock()
	if _, err := loadPumpConfigs(r.settings); err == nil {
		t.Fatal("a missing answer is an error, not an empty list")
	}
}

// ----- what may be written -----

func TestPumpWritesAreRefusedForAGeneratorRelayAndTheHeatersSwitch(t *testing.T) {
	r := newPumpItemsRig(t)
	gen := mustCreate(t, r.store, equipmentItem{Name: "Genset", Sources: sourcesMap(acGen, gxRelay1)})
	heater := mustCreate(t, r.store, equipmentItem{Name: "Hot water heater", Sources: oneSource(hwSwitchSource)})
	invalidateEquipmentRefs()
	invalidateSourceItems()
	r.seedRoles(vesselRoles{HotWaterHeater: heater.ID})
	_ = gen

	if err := pumpRefuseWrite(gxRelay1, true); err == nil || !strings.Contains(err.Error(), "Genset") {
		t.Fatalf("a generator's relay: %v", err)
	}
	if err := pumpRefuseWrite(gxRelay1, false); err == nil {
		t.Fatal("a stop on a generator's relay is refused too")
	}
	if err := pumpRefuseWrite(hwSwitchSource, true); err == nil || !strings.Contains(err.Error(), "hot water") {
		t.Fatalf("the heater's switch: %v", err)
	}
	if err := pumpRefuseWrite(hwSwitchSource, false); err == nil {
		t.Fatal("never writes the heater's switch, on or off")
	}
	if err := pumpRefuseWrite(pumpTestSource, true); err != nil {
		t.Fatalf("a pump's own switch: %v", err)
	}
}

func TestWhenTheItemsCannotBeReadAStartIsRefusedButAStopIsNot(t *testing.T) {
	r := newPumpItemsRig(t)
	if err := r.store.db.Close(); err != nil {
		t.Fatal(err)
	}
	invalidateEquipmentRefs()
	if err := pumpRefuseWrite(pumpTestSource, true); err == nil || !errors.Is(err, errSwitchHolderUnread) {
		t.Fatalf("a start needs to know who holds the switch: %v", err)
	}
	if err := pumpRefuseWrite(pumpTestSource, false); err != nil {
		t.Fatalf("a stop is never blocked by a failed read: %v", err)
	}
}

// ----- reading the switch -----

func pumpSnapshot(t *testing.T, now time.Time, stateAt, otherAt string) *signalKSnapshot {
	t.Helper()
	s := newSignalKSnapshot()
	s.setSelfContext("vessels.self")
	s.setConnected(true)
	s.applyDelta(signalKDelta{Context: "vessels.self", Updates: []signalKUpdate{{
		SourceRef: "helmzone.1", Timestamp: stateAt,
		Values: []signalKValue{{Path: pumpTestSource + ".state", Value: false}},
	}}}, now)
	if otherAt != "" {
		s.applyDelta(signalKDelta{Context: "vessels.self", Updates: []signalKUpdate{{
			SourceRef: "helmzone.1", Timestamp: otherAt,
			Values: []signalKValue{{Path: pumpTestSource + ".current", Value: 0.0}},
		}}}, now)
	}
	return s
}

func TestAPlainRelayThatHasNotChangedForDaysIsFreshWhileItsPublisherIsAlive(t *testing.T) {
	now := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	days := now.Add(-72 * time.Hour).Format(time.RFC3339)
	alive := now.Add(-4 * time.Second).Format(time.RFC3339)
	s := pumpSnapshot(t, now, days, alive)
	got := readPumpSwitchAt(s, pumpTestSource, now)
	if !got.Present || got.On || !got.Connected || !got.HeardKnown || got.Heard > 10*time.Second || !got.fresh() {
		t.Fatalf("%+v", got)
	}
	if !got.HasCurrent || got.Current != 0 {
		t.Fatalf("the current leaf: %+v", got)
	}

	silent := pumpSnapshot(t, now, days, now.Add(-5*time.Minute).Format(time.RFC3339))
	if got := readPumpSwitchAt(silent, pumpTestSource, now); got.fresh() {
		t.Fatalf("a publisher silent for five minutes is not fresh: %+v", got)
	}
	s.setConnected(false)
	if got := readPumpSwitchAt(s, pumpTestSource, now); got.fresh() || got.Connected {
		t.Fatalf("a dropped stream is not fresh: %+v", got)
	}
	none := newSignalKSnapshot()
	none.setSelfContext("vessels.self")
	none.setConnected(true)
	if got := readPumpSwitchAt(none, pumpTestSource, now); got.Present || got.fresh() {
		t.Fatalf("%+v", got)
	}
}

func TestASwitchWithNoCurrentLeafReportsNone(t *testing.T) {
	now := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	s := pumpSnapshot(t, now, now.Format(time.RFC3339), "")
	if got := readPumpSwitchAt(s, pumpTestSource, now); got.HasCurrent || !got.fresh() {
		t.Fatalf("%+v", got)
	}
}

// ----- routes and handlers -----

func withPumps(t *testing.T, c *pumpController) {
	t.Helper()
	prev := globalPumps
	globalPumps = c
	t.Cleanup(func() { globalPumps = prev })
}

func pumpCall(t *testing.T, h echo.HandlerFunc, method, id string) (int, map[string]any) {
	t.Helper()
	e := echo.New()
	req := httptest.NewRequest(method, "/api/pumps", nil)
	rec := httptest.NewRecorder()
	ctx := e.NewContext(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues(id)
	if err := h(ctx); err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestPumpsStateAndTheListEndpointCarryTheContractShape(t *testing.T) {
	r := newPumpRig(t)
	withPumps(t, r.c)
	r.runningPump()
	r.advance(5 * time.Second)

	code, out := pumpCall(t, getPumpsHandler, http.MethodGet, "")
	if code != http.StatusOK || out["error"] != "" {
		t.Fatalf("%d %v", code, out)
	}
	list, _ := out["pumps"].([]any)
	if len(list) != 1 {
		t.Fatalf("%v", out)
	}
	p := list[0].(map[string]any)
	for _, key := range []string{"item_id", "name", "tank_item_id", "tank_name", "tank_id", "state", "pumping", "has_current", "current_a", "run", "can_switch", "limit_s", "message", "message_tone", "still_on"} {
		if _, ok := p[key]; !ok {
			t.Errorf("missing %q in %v", key, p)
		}
	}
	run := p["run"].(map[string]any)
	if p["state"] != "on" || p["pumping"] != true || p["tank_id"] != "blackWater.0" || p["limit_s"] != float64(120) ||
		run["started_by"] != "helmcentral" || run["elapsed_s"] != float64(6) || run["stops_in_s"] != float64(114) {
		t.Fatalf("%v", p)
	}
	// The stream carries the identical payload.
	stream := buildPumpsStatePayload()
	var streamMap map[string]any
	raw, _ := json.Marshal(stream)
	_ = json.Unmarshal(raw, &streamMap)
	a, _ := json.Marshal(streamMap)
	b, _ := json.Marshal(out)
	if string(a) != string(b) {
		t.Fatalf("stream %s\nrest   %s", a, b)
	}
}

func TestAnIdlePumpHasNullRunAndNullCurrentWhenNothingCanBeRead(t *testing.T) {
	r := newPumpRig(t)
	r.setStale()
	withPumps(t, r.c)
	_, out := pumpCall(t, getPumpsHandler, http.MethodGet, "")
	p := out["pumps"].([]any)[0].(map[string]any)
	if p["state"] != "unknown" || p["run"] != nil || p["current_a"] != nil || p["pumping"] != false {
		t.Fatalf("%v", p)
	}
}

func TestPumpsStateReportsWhyThePumpsCannotBeListed(t *testing.T) {
	r := newPumpRig(t)
	r.cfgErr = errors.New("could not read the equipment items")
	withPumps(t, r.c)
	_, out := pumpCall(t, getPumpsHandler, http.MethodGet, "")
	if out["error"] == "" || len(out["pumps"].([]any)) != 0 {
		t.Fatalf("%v", out)
	}
}

func TestPumpStartAndStopHandlersReturnTheContractCodes(t *testing.T) {
	r := newPumpRig(t)
	withPumps(t, r.c)
	if code, out := pumpCall(t, postPumpStartHandler, http.MethodPost, pumpTestItem); code != http.StatusAccepted || out["item_id"] != pumpTestItem || out["state"] != "starting" {
		t.Fatalf("%d %v", code, out)
	}
	r.c.wg.Wait()
	r.step()
	if code, _ := pumpCall(t, postPumpStartHandler, http.MethodPost, pumpTestItem); code != http.StatusOK {
		t.Fatalf("already running: %d", code)
	}
	if code, out := pumpCall(t, postPumpStartHandler, http.MethodPost, "nope"); code != http.StatusNotFound || out["error"] == nil {
		t.Fatalf("%d %v", code, out)
	}
	if code, out := pumpCall(t, postPumpStopHandler, http.MethodPost, pumpTestItem); code != http.StatusAccepted || out["state"] != "stopping" {
		t.Fatalf("%d %v", code, out)
	}
	r.c.wg.Wait()
	r.advance(6 * time.Second)
	if code, _ := pumpCall(t, postPumpStopHandler, http.MethodPost, pumpTestItem); code != http.StatusOK {
		t.Fatalf("already off: %d", code)
	}
	r.setOn(true)
	r.step()
	if code, out := pumpCall(t, postPumpStartHandler, http.MethodPost, pumpTestItem); code != http.StatusConflict || out["error"] == nil {
		t.Fatalf("%d %v", code, out)
	}
}

func TestPumpRunsHandlerListsHistoryNewestFirst(t *testing.T) {
	r := newPumpRig(t)
	withPumps(t, r.c)
	r.runningPump()
	r.stop()
	r.c.wg.Wait()
	r.advance(30 * time.Second)
	code, out := pumpCall(t, getPumpRunsHandler, http.MethodGet, pumpTestItem)
	runs, _ := out["runs"].([]any)
	if code != http.StatusOK || len(runs) != 1 {
		t.Fatalf("%d %v", code, out)
	}
	run := runs[0].(map[string]any)
	for _, key := range []string{"id", "started_at", "duration_s", "started_by", "end", "level_before", "level_after"} {
		if _, ok := run[key]; !ok {
			t.Errorf("missing %q: %v", key, run)
		}
	}
	if _, err := time.Parse(time.RFC3339, run["started_at"].(string)); err != nil {
		t.Fatal(err)
	}
	if run["end"] != "stopped" || run["started_by"] != "helmcentral" || run["level_before"] != float64(45) {
		t.Fatalf("%v", run)
	}
	if code, _ := pumpCall(t, getPumpRunsHandler, http.MethodGet, "nope"); code != http.StatusNotFound {
		t.Fatalf("%d", code)
	}
}

func TestPumpRoutesAreReadForTheListAndHistoryAndWriteForStartAndStop(t *testing.T) {
	setupAuthMiddlewareTest(t, "signalk")
	sessions := newTestSessionStore(t)
	routes := pumpRoutes()
	for i := range routes {
		routes[i].Handler = noopOKHandler
	}
	e := echo.New()
	registerAPIRoutes(e, sessions, routes)
	cases := []struct {
		method, path, role string
		want               int
	}{
		{http.MethodGet, "/api/pumps", roleReadonly, http.StatusOK},
		{http.MethodGet, "/api/pumps/abc/runs", roleReadonly, http.StatusOK},
		{http.MethodPost, "/api/pumps/abc/start", roleReadwrite, http.StatusOK},
		{http.MethodPost, "/api/pumps/abc/stop", roleReadwrite, http.StatusOK},
		{http.MethodPost, "/api/pumps/abc/start", roleReadonly, http.StatusForbidden},
		{http.MethodPost, "/api/pumps/abc/stop", roleReadonly, http.StatusForbidden},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: mustSessionToken(t, sessions, tc.role)})
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("%s %s as %s: got %d, want %d", tc.method, tc.path, tc.role, rec.Code, tc.want)
		}
	}
}

func TestPumpRoutesAreInTheProductionRouteTable(t *testing.T) {
	var found int
	for _, route := range buildAPIRoutes(newTestSessionStore(t), newWorldImageryHTTPClient(), newTestMotionAccumulator()) {
		if strings.HasPrefix(route.Path, "/api/pumps") {
			found++
		}
	}
	if found != 4 {
		t.Fatalf("%d pump routes", found)
	}
}

func TestPumpsStateIsAnOneSecondStreamEvent(t *testing.T) {
	for _, e := range telemetryEmitters() {
		if e.event == "pumps-state" {
			if e.interval != time.Second {
				t.Fatalf("interval %v", e.interval)
			}
			return
		}
	}
	t.Fatal("no pumps-state emitter")
}

// ----- the alarm reaches the same places as the hot water alarms -----

func TestAPumpAlarmIsHeldInTheSameListsAsTheHotWaterAlarms(t *testing.T) {
	withTempAlarmRules(t)
	r := newPumpRig(t)
	withPumps(t, r.c)
	r.runningPump()
	r.follow = false
	r.stop()
	r.c.wg.Wait()
	r.advance(10 * time.Second)

	active := r.c.active()
	if len(active) != 1 || active[0].Label != "Pump Still On" || active[0].ItemID != pumpTestItem || active[0].State != alarmStateAlarm {
		t.Fatalf("%+v", active)
	}
	bare := strings.TrimPrefix(active[0].Path, notificationsRoot+".")
	if !strings.HasPrefix(active[0].Path, "notifications.helmcentral.pump.") || !liveAlarmPaths()[bare] {
		t.Fatalf("the reconciler would clear it as a ghost: %q %v", active[0].Path, liveAlarmPaths())
	}
	if !ownedNotificationPaths()[active[0].Path] {
		t.Fatalf("the bus watcher would take our own echo for another producer's: %v", ownedNotificationPaths())
	}
	// The event is an ordinary rule alarm with no transports of its own, so
	// every enabled notification service takes it, as it takes the heater's.
	raised := r.alarmEvents(alarmEventRaised)[0]
	hot := hotWaterAlarmEvent(alarmEventRaised, hwProblem{ID: hotWaterLeftOnProblemID, Title: "x", Body: "y"}, "h", time.Now())
	if raised.Source != hot.Source || len(raised.Rule.Notify) != len(hot.Rule.Notify) || len(raised.Rule.Methods) != len(hot.Rule.Methods) {
		t.Fatalf("%+v vs %+v", raised.Rule, hot.Rule)
	}
	if raised.Rule.Path != active[0].Path {
		t.Fatalf("%q %q", raised.Rule.Path, active[0].Path)
	}
}

func TestNoPumpAlarmIsHeldWhenNoPumpHasBeenStopped(t *testing.T) {
	var c *pumpController
	if len(c.active()) != 0 || len(c.ownedPaths()) != 0 {
		t.Fatal("a nil controller holds nothing")
	}
}

// ----- Mate -----

func TestMateIsToldItCanNeverOperateThePumpsAndHasNoPumpTool(t *testing.T) {
	prompt := buildAssistantSystemPrompt(basePromptContext())
	if !strings.Contains(prompt, "You can never operate the boat") || !strings.Contains(prompt, "the tank pumps") {
		t.Fatal("the never-operate line must name the tank pumps")
	}
	for _, tool := range mateTools {
		if strings.Contains(strings.ToLower(tool.name), "pump") {
			t.Fatalf("Mate must have no tool to switch a pump: %s", tool.name)
		}
	}
}
