package main

import (
	"fmt"
	"log"
	"net/http"
	"strings"
	"testing"
	"time"
)

// The heater's "solar chargers to watch" are solar equipment items, not GX
// ids (ADR 0314, built in PR 2). The wiring follows each item's source every
// tick, so a swap, a move or an edit of the source moves the reading with it.

func (s *hwSetupRig) solarItem(name, source string) equipmentItem {
	s.t.Helper()
	item, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: name, Sources: oneSource(source)})
	if err != nil {
		s.t.Fatal(err)
	}
	invalidateSourceItems()
	return item
}

func (s *hwSetupRig) wiring() hwWiring {
	s.t.Helper()
	w, err := loadHotWaterWiring(s.settingsPath)
	if err != nil {
		s.t.Fatal(err)
	}
	return w
}

func TestSolarWiringReadsTheWatchedItemsSourceUnderTheItemsName(t *testing.T) {
	s := newHWSetupRig(t)
	roof := s.solarItem("Roof MPPT", "electrical.solar.288")
	s.seedRoles(vesselRoles{SolarItemsToWatch: []string{roof.ID}})

	w := s.wiring()
	if len(w.Sources) != 1 || w.Sources[0] != (hwWiringSource{Path: "electrical.solar.288.operationMode", Label: "Roof MPPT"}) {
		t.Fatalf("wiring: %+v", w.Sources)
	}
}

func TestSolarWiringFollowsASwapOfSources(t *testing.T) {
	s := newHWSetupRig(t)
	a := s.solarItem("Roof MPPT", "electrical.solar.288")
	b := s.solarItem("Arch MPPT", "electrical.solar.289")
	s.seedRoles(vesselRoles{SolarItemsToWatch: []string{a.ID}})

	a.Sources = oneSource("electrical.solar.289")
	if _, err := globalDocumentStore.UpdateEquipmentTakingSource(a.ID, a, b.ID, "swap"); err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	w := s.wiring()
	if len(w.Sources) != 1 || w.Sources[0].Path != "electrical.solar.289.operationMode" || w.Sources[0].Label != "Roof MPPT" {
		t.Fatalf("after a swap the same id reads the other source: %+v", w.Sources)
	}
}

func TestSolarWiringOfAnItemWhoseSourceWasMovedAwayIsUnresolved(t *testing.T) {
	s := newHWSetupRig(t)
	giver := s.solarItem("Roof MPPT", "electrical.solar.288")
	taker := s.solarItem("Arch MPPT", "")
	s.seedRoles(vesselRoles{SolarItemsToWatch: []string{giver.ID}})

	taker.Sources = oneSource("electrical.solar.288")
	if _, err := globalDocumentStore.UpdateEquipmentTakingSource(taker.ID, taker, giver.ID, "move"); err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	w := s.wiring()
	if len(w.Sources) != 1 || !w.Sources[0].Unresolved || w.Sources[0].Label != "Roof MPPT" || w.Sources[0].Why != "has no solar charger source" {
		t.Fatalf("a giver with no source: %+v", w.Sources)
	}

	// The heater holds the charging rule off and says which item.
	d := s.decideWith(w, "bulk")
	if len(d.Problems) != 1 || d.Problems[0].ID != "hot-water-solar-item:"+giver.ID || !strings.Contains(d.Problems[0].Body, "Roof MPPT") {
		t.Fatalf("problems: %+v", d.Problems)
	}
	if d.Want {
		t.Fatalf("an unresolved charger must hold the charging rule off: %+v", d)
	}
}

func TestSolarWiringOfAnItemEditedToAnotherGroupIsUnresolved(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.solarItem("Roof MPPT", "electrical.solar.288")
	s.seedRoles(vesselRoles{SolarItemsToWatch: []string{item.ID}})

	item.Sources = oneSource("electrical.batteries.5")
	if _, err := globalDocumentStore.UpdateEquipment(item.ID, item); err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	w := s.wiring()
	if len(w.Sources) != 1 || !w.Sources[0].Unresolved || w.Sources[0].Why != "has no solar charger source" {
		t.Fatalf("a battery source is not a solar charger: %+v", w.Sources)
	}
	d := s.decideWith(w, "bulk")
	if len(d.Problems) != 1 || d.Problems[0].ID != "hot-water-solar-item:"+item.ID {
		t.Fatalf("problems: %+v", d.Problems)
	}
}

func TestSolarWiringOfAnIdThatNamesNoItemIsUnresolved(t *testing.T) {
	s := newHWSetupRig(t)
	s.seedRoles(vesselRoles{SolarItemsToWatch: []string{"gone-item"}})

	w := s.wiring()
	if len(w.Sources) != 1 || !w.Sources[0].Unresolved || w.Sources[0].Label != "" || w.Sources[0].Why != "is no longer an equipment item" {
		t.Fatalf("wiring: %+v", w.Sources)
	}
	d := s.decideWith(w, "bulk")
	if len(d.Problems) != 1 || d.Problems[0].ID != "hot-water-solar-item:gone-item" || d.Want {
		t.Fatalf("an unknown id holds the rule off and says so: %+v", d)
	}
	if body := d.Problems[0].Body; strings.Contains(body, "gone-item") || !strings.HasPrefix(body, "A watched solar charger is no longer an equipment item, so the heater runs only on shore power") {
		t.Fatalf("the card must not show an internal id: %q", body)
	}
}

func TestSolarWiringWhenTheStoreCannotBeReadKeepsTheControllerRunning(t *testing.T) {
	s := newHWSetupRig(t)
	s.seedRoles(vesselRoles{SolarItemsToWatch: []string{"item-x"}})
	if _, err := listSourceItems(); err != nil { // warm the cache, so only the lookup of the entry fails
		t.Fatal(err)
	}
	var logged strings.Builder
	restore := captureRolesLog(&logged)
	defer restore()
	if err := globalDocumentStore.db.Close(); err != nil {
		t.Fatal(err)
	}

	w, err := loadHotWaterWiring(s.settingsPath)
	if err != nil {
		t.Fatalf("one unreadable item must not stop the heater's other rules: %v", err)
	}
	if len(w.Sources) != 1 || !w.Sources[0].Unresolved || w.Sources[0].Why != "could not be read" {
		t.Fatalf("wiring: %+v", w.Sources)
	}
	if out := logged.String(); !strings.Contains(out, "ERROR") || !strings.Contains(out, "item-x") {
		t.Fatalf("log: %q", out)
	}
	d := s.decideWith(w, "bulk")
	if len(d.Problems) != 1 || d.Problems[0].ID != "hot-water-solar-item:item-x" || !strings.Contains(d.Problems[0].Body, "could not be read") {
		t.Fatalf("problems: %+v", d.Problems)
	}
}

// decideWith reads the wiring the way a tick does, with every resolved charger
// reporting the stage, and runs the rules from a settled start off shore.
func (s *hwSetupRig) decideWith(w hwWiring, stage string) hwDecision {
	s.t.Helper()
	samples := map[string]telemetrySample{}
	for _, src := range w.Sources {
		samples[src.Path] = telemetrySample{Present: true, Value: stage, Age: time.Second, AgeKnown: true}
	}
	in := s.rig.c.readInput(fakeTelemetry{Samples: samples}, hwWiring{Sources: w.Sources}, hwNoon)
	in.Relay = hwRelay{Set: true, Path: "electrical.switches.a.state", SupportsPut: true, Known: true}
	in.Soc = hwSoc{Present: true, Pct: 80, Age: time.Second, AgeKnown: true}
	st := hwState{MorningDate: "2026-12-01", Started: true}
	return decideHotWater(in, defaultHotWaterConfig(), st, hwNoon, time.UTC)
}

func TestUnresolvedSolarItemHoldsOffAResolvedChargerInSpareSolar(t *testing.T) {
	s := newHWSim(t)
	s.in.Sources = append(s.in.Sources, hwSource{ID: "item:abc", Label: "Arch MPPT", Unresolved: true})
	s.stage(0, hwSpare)
	s.advance(10 * time.Minute)
	s.wantNow(false, "")
	if s.last.Reason == "charging" {
		t.Fatalf("an unresolved charger must give no charging verdict: %+v", s.last)
	}
	p := s.problem("hot-water-solar-item:abc")
	if p == nil {
		t.Fatalf("no problem raised: %+v", s.last.Problems)
	}
	if p.Title != "Hot Water Solar Charger Not Set" || !strings.Contains(p.Body, "Arch MPPT") || !strings.Contains(p.Body, "Settings > Hot water") {
		t.Fatalf("wording: %+v", p)
	}
	if len(s.last.Problems) != 1 {
		t.Fatalf("one problem only, the reading of the resolved one is fine: %+v", s.last.Problems)
	}

	// With only the resolved charger the heater behaves as before.
	r := newHWSim(t)
	runChargingOn(r)
	if len(r.last.Problems) != 0 {
		t.Fatalf("resolved only: %+v", r.last.Problems)
	}
}

func TestSolarSourceOfReadsOnlyASolarSource(t *testing.T) {
	if src, ok := solarSourceOf(sourceItem{Group: sourceSolar, Source: "electrical.solar.288"}); !ok || src != "electrical.solar.288" {
		t.Fatalf("solar: %q %v", src, ok)
	}
	for _, it := range []sourceItem{{Group: sourceBattery, Source: "electrical.batteries.1"}, {}} {
		if _, ok := solarSourceOf(it); ok {
			t.Errorf("%+v is not a solar charger", it)
		}
	}
}

func TestSolarItemRolesValidation(t *testing.T) {
	solar := sourceItem{ID: "s1", Name: "Roof MPPT", Source: "electrical.solar.288", Group: sourceSolar}
	bank := sourceItem{ID: "b1", Name: "House bank", Source: "electrical.batteries.1", Group: sourceBattery}
	items := []sourceItem{solar, bank}

	if err := validateVesselRoles(vesselRoles{SolarItemsToWatch: []string{"s1"}}, items, nil); err != nil {
		t.Fatalf("a solar item refused: %v", err)
	}
	var thirteen []string
	for i := 0; i < 13; i++ {
		thirteen = append(thirteen, fmt.Sprint("x", i))
	}
	for name, ids := range map[string][]string{
		"non-solar item": {"b1"},
		"unknown id":     {"nope"},
		"a 13th entry":   thirteen,
	} {
		err := validateVesselRoles(vesselRoles{SolarItemsToWatch: ids}, items, nil)
		if err == nil || err.Field != "roles.solar_items_to_watch" {
			t.Errorf("%s: %+v", name, err)
		}
	}

	// A saved entry is not checked again: an item that lost its source doesn't
	// block an unrelated save. A new one beside it still is.
	current := &vesselRoles{SolarItemsToWatch: []string{"lost"}}
	if err := validateVesselRoles(vesselRoles{SolarItemsToWatch: []string{"lost"}}, items, current); err != nil {
		t.Fatalf("a saved entry was checked again: %v", err)
	}
	if err := validateVesselRoles(vesselRoles{SolarItemsToWatch: []string{"lost", "b1"}}, items, current); err == nil {
		t.Fatal("a new non-solar entry slipped past")
	}
}

func TestSolarItemRolesNormalisingTrimsDedupesAndDropsBlanks(t *testing.T) {
	got := normalizeVesselRoles(vesselRoles{SolarItemsToWatch: []string{" a ", "a", "", "  ", "b"}})
	if len(got.SolarItemsToWatch) != 2 || got.SolarItemsToWatch[0] != "a" || got.SolarItemsToWatch[1] != "b" {
		t.Fatalf("got %q", got.SolarItemsToWatch)
	}
}

func TestTheOldSolarChargersKeyParsesIsIgnoredIsLoggedAndNotWrittenBack(t *testing.T) {
	s := newHWSetupRig(t)
	roof := s.solarItem("Roof MPPT", "electrical.solar.288")
	s.setRawRoles(map[string]any{"house_bank": "bank-3", "solar_chargers_to_watch": []any{"288", "289"}})

	var logged strings.Builder
	restore := captureRolesLog(&logged)
	defer restore()

	roles, err := loadVesselRoles(s.settingsPath)
	if err != nil {
		t.Fatalf("the old key must still parse: %v", err)
	}
	if len(roles.SolarItemsToWatch) != 0 {
		t.Fatalf("an old entry must not become an item: %+v", roles)
	}
	if w := s.wiring(); len(w.Sources) != 0 {
		t.Fatalf("the wiring ignores the old list: %+v", w.Sources)
	}
	if _, err := loadVesselRoles(s.settingsPath); err != nil {
		t.Fatal(err)
	}
	out := logged.String()
	if !strings.Contains(out, "288") || !strings.Contains(out, "289") || !strings.Contains(out, "Settings > Hot water") || !strings.Contains(out, "ignored") {
		t.Fatalf("log: %q", out)
	}
	if n := strings.Count(out, "solar_chargers_to_watch"); n != 1 {
		t.Fatalf("logged %d times, want once per process: %q", n, out)
	}

	// A save drops the old key.
	code, body := s.put(`{"solar_items_to_watch":["` + roof.ID + `"]}`)
	if code != 200 {
		t.Fatalf("save: %d %+v", code, body)
	}
	settings, err := readSettings(s.settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := settings["roles"].(map[string]any)
	if _, has := block["solar_chargers_to_watch"]; has {
		t.Fatalf("the old key was written back: %+v", block)
	}
	if block["house_bank"] != "bank-3" {
		t.Fatalf("other roles lost: %+v", block)
	}
}

func TestSetupPutRoundTripsSolarItemIds(t *testing.T) {
	s := newHWSetupRig(t)
	roof := s.solarItem("Roof MPPT", "electrical.solar.288")
	arch := s.solarItem("Arch MPPT", "electrical.solar.289")

	code, out := s.put(`{"solar_items_to_watch":["` + roof.ID + `","` + arch.ID + `"]}`)
	list, _ := out["solar_items_to_watch"].([]any)
	if code != 200 || len(list) != 2 || list[0] != roof.ID {
		t.Fatalf("save: %d %+v", code, out)
	}
	if r := s.roles(); len(r.SolarItemsToWatch) != 2 {
		t.Fatalf("roles: %+v", r)
	}
	if _, out := s.get(); len(out["solar_items_to_watch"].([]any)) != 2 {
		t.Fatalf("get: %+v", out)
	}
}

func TestSetupPutRefusesAnUnknownOrNonSolarItem(t *testing.T) {
	s := newHWSetupRig(t)
	bank := s.solarItem("House bank", "electrical.batteries.1")
	for name, body := range map[string]string{
		"unknown":   `{"solar_items_to_watch":["gone"]}`,
		"non-solar": `{"solar_items_to_watch":["` + bank.ID + `"]}`,
	} {
		code, out := s.put(body)
		if code != 400 || out["field"] != "solar_items_to_watch" {
			t.Errorf("%s: %d %+v", name, code, out)
		}
	}
}

func TestSetupPutKeepingASavedStaleEntryStillSaves(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.solarItem("Roof MPPT", "electrical.solar.288")
	s.seedRoles(vesselRoles{SolarItemsToWatch: []string{item.ID}})
	item.Sources = oneSource("")
	if _, err := globalDocumentStore.UpdateEquipment(item.ID, item); err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()

	code, out := s.put(`{"solar_items_to_watch":["` + item.ID + `"],"floor_percent":40}`)
	if code != 200 || out["floor_percent"] != float64(40) {
		t.Fatalf("a saved entry must not block a timing save: %d %+v", code, out)
	}
	if r := s.roles(); len(r.SolarItemsToWatch) != 1 {
		t.Fatalf("entry lost: %+v", r)
	}
}

func TestSettingsPostKeepsTheSolarItemsWhateverArrives(t *testing.T) {
	s := newHWSetupRig(t)
	withTempAlarmRules(t)
	roof := s.solarItem("Roof MPPT", "electrical.solar.288")
	s.seedRoles(vesselRoles{SolarItemsToWatch: []string{roof.ID}})
	code, body := postSettings(t, s.settingsPath, func(p *settingsPayload) {
		p.Roles = &vesselRoles{SolarItemsToWatch: []string{"other"}}
	})
	if code != http.StatusOK {
		t.Fatalf("save: %d %+v", code, body)
	}
	if r := s.roles(); len(r.SolarItemsToWatch) != 1 || r.SolarItemsToWatch[0] != roof.ID {
		t.Fatalf("a Roles save overwrote the list: %+v", r)
	}
}

func TestDependantsListAWatchedSolarItemWithOrWithoutASource(t *testing.T) {
	f := setUpDependants(t)
	withSource, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Roof MPPT", Sources: oneSource("electrical.solar.288")})
	if err != nil {
		t.Fatal(err)
	}
	bare, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Spare MPPT"})
	if err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	settingsPath := getEnv("SETTINGS_FILE", "")
	settingsWriteMu.Lock()
	settings, err := readSettings(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	block, err := rolesBlockMap(vesselRoles{HouseBank: f.bankID, SolarItemsToWatch: []string{withSource.ID, bare.ID}})
	if err != nil {
		t.Fatal(err)
	}
	settings["roles"] = block
	if err := writeSettings(settingsPath, settings); err != nil {
		t.Fatal(err)
	}
	settingsWriteMu.Unlock()

	for _, id := range []string{withSource.ID, bare.ID} {
		d, err := equipmentDependantsFor(id)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, r := range d.Roles {
			if r.Role == "solar_items_to_watch" && r.Label == "Hot water solar charger" {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: roles %+v", id, d.Roles)
		}
	}
}

func TestDeletingAWatchedSolarItemRemovesOnlyItsIdFromTheList(t *testing.T) {
	f := setUpDependants(t)
	roof, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Roof MPPT", Sources: oneSource("electrical.solar.288")})
	if err != nil {
		t.Fatal(err)
	}
	arch, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Arch MPPT", Sources: oneSource("electrical.solar.289")})
	if err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	settingsPath := getEnv("SETTINGS_FILE", "")
	settingsWriteMu.Lock()
	settings, _ := readSettings(settingsPath)
	block, _ := rolesBlockMap(vesselRoles{HouseBank: f.bankID, GeneratorACInstance: "ac1", SolarItemsToWatch: []string{roof.ID, arch.ID}})
	settings["roles"] = block
	if err := writeSettings(settingsPath, settings); err != nil {
		t.Fatal(err)
	}
	settingsWriteMu.Unlock()

	c, _ := newDocumentEchoContext(http.MethodDelete, "/api/inventory/equipment/"+roof.ID, "", roof.ID)
	if err := deleteEquipmentHandler(c); err != nil {
		t.Fatal(err)
	}
	roles, err := loadVesselRoles(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(roles.SolarItemsToWatch) != 1 || roles.SolarItemsToWatch[0] != arch.ID || roles.HouseBank != f.bankID || roles.GeneratorACInstance != "ac1" {
		t.Fatalf("roles after the delete: %+v", roles)
	}

	cleared, err := clearRolesForItem(settingsPath, arch.ID)
	if err != nil || len(cleared) != 1 || cleared[0] != "solar_items_to_watch" {
		t.Fatalf("cleared %v %v", cleared, err)
	}
}

func TestAMateChangesetDeleteClearsTheRolesNamingTheItem(t *testing.T) {
	env := newProposalEnv(t)
	settingsPath := writeTestSettings(t, "127.0.0.1", 3000)
	t.Setenv("SETTINGS_FILE", settingsPath)
	roof := env.equipment(t, equipmentItem{Name: "Roof MPPT", Sources: oneSource("electrical.solar.288")})
	arch := env.equipment(t, equipmentItem{Name: "Arch MPPT", Sources: oneSource("electrical.solar.289")})
	invalidateSourceItems()
	settingsWriteMu.Lock()
	settings, _ := readSettings(settingsPath)
	block, _ := rolesBlockMap(vesselRoles{HouseBank: "bank-3", SolarItemsToWatch: []string{roof.ID, arch.ID}})
	settings["roles"] = block
	if err := writeSettings(settingsPath, settings); err != nil {
		t.Fatal(err)
	}
	settingsWriteMu.Unlock()

	env.advance()
	env.applyOK(t, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"delete","id":%q}]}`, roof.ID))

	roles, err := loadVesselRoles(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(roles.SolarItemsToWatch) != 1 || roles.SolarItemsToWatch[0] != arch.ID || roles.HouseBank != "bank-3" {
		t.Fatalf("a changeset delete left the item in the roles: %+v", roles)
	}
}

// setRawRoles stores a roles block as written, keys and all.
func (s *hwSetupRig) setRawRoles(block map[string]any) {
	s.t.Helper()
	settingsWriteMu.Lock()
	defer settingsWriteMu.Unlock()
	settings, err := readSettings(s.settingsPath)
	if err != nil {
		s.t.Fatal(err)
	}
	settings["roles"] = block
	if err := writeSettings(s.settingsPath, settings); err != nil {
		s.t.Fatal(err)
	}
}

// captureRolesLog sends the log to w and forgets which old lists were already
// reported, so the once-per-process note can be seen.
func captureRolesLog(w *strings.Builder) (restore func()) {
	prevOut, prevFlags := log.Writer(), log.Flags()
	log.SetOutput(w)
	log.SetFlags(0)
	legacySolarLog.mu.Lock()
	legacySolarLog.seen = map[string]bool{}
	legacySolarLog.mu.Unlock()
	return func() { log.SetOutput(prevOut); log.SetFlags(prevFlags) }
}
