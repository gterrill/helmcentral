package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

// Equipment kinds and generic profiles (ADR 0314, PR 3a).

var wantKindOrder = []string{
	"engine", "alternator", "generator", "battery", "heater", "tank", "pump",
	"solar_charger", "charger", "inverter", "circuit", "vessel", "other",
}

func genericProfilesIn(profiles []engineProfile) map[string]engineProfile {
	out := map[string]engineProfile{}
	for _, p := range profiles {
		if strings.HasPrefix(p.ID, "generic.") {
			out[p.ID] = p
		}
	}
	return out
}

func TestFreshProfileStoreSeedsExactlyOneEmptyGenericPerKind(t *testing.T) {
	newTestProfileStore(t)
	loadEngineProfiles()
	profiles, problems := engineProfiles()
	if len(problems) != 0 {
		t.Fatalf("seeded generics must load cleanly: %+v", problems)
	}
	generics := genericProfilesIn(profiles)
	if len(generics) != len(wantKindOrder) || len(profiles) != len(wantKindOrder) {
		t.Fatalf("want %d generics and nothing else, got %d of %d profiles", len(wantKindOrder), len(generics), len(profiles))
	}
	for _, def := range equipmentKinds {
		p, ok := generics["generic."+def.ID]
		if !ok {
			t.Fatalf("no generic for kind %s", def.ID)
		}
		if p.Kind != def.ID || p.Name != def.Label {
			t.Errorf("generic.%s: kind %q name %q, want kind %q name %q", def.ID, p.Kind, p.Name, def.ID, def.Label)
		}
		if len(p.Gauges) != 0 || len(p.Service) != 0 || p.Chemistry != "" || p.FullSOC != nil || p.ChargeWarn != nil || p.ChargeHigh != nil {
			t.Errorf("generic.%s must be empty: %+v", def.ID, p)
		}
	}
}

func TestEquipmentKindsTableIsInOrder(t *testing.T) {
	var got []string
	for _, def := range equipmentKinds {
		got = append(got, def.ID)
	}
	if strings.Join(got, ",") != strings.Join(wantKindOrder, ",") {
		t.Fatalf("kinds %v, want %v", got, wantKindOrder)
	}
}

func TestGenericEditsSurviveReopenAndADeletedRowComesBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "helmcentral.sqlite")
	open := func() (*documentStore, *profileStore) {
		ds, err := newDocumentStore(path)
		if err != nil {
			t.Fatalf("newDocumentStore: %v", err)
		}
		ps, err := newProfileStore(ds)
		if err != nil {
			t.Fatalf("newProfileStore: %v", err)
		}
		return ds, ps
	}

	ds, ps := open()
	edited := engineProfile{SchemaVersion: 1, Kind: "battery", ID: "generic.battery", Name: "Battery",
		FullSOC: &batteryProfileThreshold{Value: f64(0.9), Source: "operator"}}
	if err := ps.inTx(testTxOp, func(tx *sql.Tx) error { return updateProfileTx(tx, edited) }); err != nil {
		t.Fatal(err)
	}
	if err := ps.inTx(testTxOp, func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM equipment_profiles WHERE id = 'generic.tank'`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	ds.Close()

	ds, ps = open()
	defer ds.Close()
	var battery, tank engineProfile
	if err := ps.inTx(testTxOp, func(tx *sql.Tx) (err error) {
		if battery, _, err = getProfileTx(tx, "generic.battery"); err != nil {
			return err
		}
		tank, _, err = getProfileTx(tx, "generic.tank")
		return err
	}); err != nil {
		t.Fatalf("after reopening: %v", err)
	}
	if battery.FullSOC == nil || battery.FullSOC.Value == nil || *battery.FullSOC.Value != 0.9 {
		t.Errorf("the operator's edit to generic.battery must survive a restart: %+v", battery)
	}
	if tank.Kind != "tank" || tank.Name != "Tank" {
		t.Errorf("a missing generic must come back: %+v", tank)
	}
}

func TestGenericProfileRefusals(t *testing.T) {
	newTestProfileStore(t)
	loadEngineProfiles()

	rec := callHandler(t, deleteEquipmentProfileHandler, http.MethodDelete, "/x", "", idParam("generic.engine"))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "built in") {
		t.Errorf("deleting a generic: %d %s", rec.Code, rec.Body.String())
	}

	// Changing the kind of a generic.
	rec = callHandler(t, updateEquipmentProfileHandler, http.MethodPut, "/x",
		`{"schema_version":1,"kind":"alternator","id":"generic.engine","name":"Engine"}`, idParam("generic.engine"))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("changing a generic's kind: %d %s", rec.Code, rec.Body.String())
	}
	// A generic cannot be renamed to another id either.
	rec = callHandler(t, updateEquipmentProfileHandler, http.MethodPut, "/x",
		`{"schema_version":1,"kind":"engine","id":"engine-two","name":"Engine"}`, idParam("generic.engine"))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("changing a generic's id: %d %s", rec.Code, rec.Body.String())
	}
	// Saving a profile under an unknown generic id.
	rec = callHandler(t, updateEquipmentProfileHandler, http.MethodPut, "/x",
		`{"schema_version":1,"kind":"engine","id":"generic.mine","name":"Mine","service":[{"id":"oil"}]}`, idParam("generic.mine"))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("saving generic.mine: %d %s", rec.Code, rec.Body.String())
	}
	// Creating one, whether the id is taken or not.
	for _, id := range []string{"generic.mine", "generic.engine"} {
		rec = callHandler(t, createEquipmentProfileHandler, http.MethodPost, "/x",
			`{"schema_version":1,"kind":"engine","id":"`+id+`","name":"Mine","service":[{"id":"oil"}]}`)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("creating %s: %d %s", id, rec.Code, rec.Body.String())
		}
	}
	// Copying a catalogue entry onto a generic id.
	entries, err := profileCatalogue()
	if err != nil || len(entries) == 0 {
		t.Fatalf("catalogue: %v", err)
	}
	rec = callHandler(t, copyCatalogueProfileHandler, http.MethodPost, "/x", `{"id":"generic.copied"}`, idParam(entries[0].Profile.ID))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("copying onto generic.copied: %d %s", rec.Code, rec.Body.String())
	}

	// The operator may add limits and service to a generic.
	rec = callHandler(t, updateEquipmentProfileHandler, http.MethodPut, "/x",
		`{"schema_version":1,"kind":"battery","id":"generic.battery","name":"Battery","full_soc":{"value":0.95,"source":"datasheet"}}`, idParam("generic.battery"))
	if rec.Code != http.StatusOK {
		t.Errorf("adding full_soc to generic.battery: %d %s", rec.Code, rec.Body.String())
	}
	rec = callHandler(t, updateEquipmentProfileHandler, http.MethodPut, "/x",
		`{"schema_version":1,"kind":"engine","id":"generic.engine","name":"Engine","service":[{"id":"oil","description":"Oil","interval_hours":100}]}`, idParam("generic.engine"))
	if rec.Code != http.StatusOK {
		t.Errorf("adding service to generic.engine: %d %s", rec.Code, rec.Body.String())
	}
	// ... with the normal validation on what they add.
	rec = callHandler(t, updateEquipmentProfileHandler, http.MethodPut, "/x",
		`{"schema_version":1,"kind":"engine","id":"generic.engine","name":"Engine","service":[{"id":"oil","interval_hours":-1}]}`, idParam("generic.engine"))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("a bad service on a generic: %d %s", rec.Code, rec.Body.String())
	}
}

func TestItemKind(t *testing.T) {
	store := newTestProfileStore(t)
	seedRawProfileRow(t, store, "broken", `{"not":"a profile"}`)
	if err := store.inTx(testTxOp, func(tx *sql.Tx) error {
		return insertProfileTx(tx, mustProfile(t, `{"schema_version":1,"kind":"battery","id":"agm","name":"AGM","chemistry":"AGM",
			"full_soc":{"value":0.9,"source":"x"}}`), profileBasedOn{})
	}); err != nil {
		t.Fatal(err)
	}
	loadEngineProfiles()

	for _, tc := range []struct{ profile, want string }{
		{"", "other"},
		{"generic.tank", "tank"},
		{"agm", "battery"},
		{"broken", ""},
		{"gone", ""},
	} {
		got, err := itemKind(store.ds.db, tc.profile)
		if err != nil {
			t.Fatalf("itemKind(%q): %v", tc.profile, err)
		}
		if got != tc.want {
			t.Errorf("itemKind(%q) = %q, want %q", tc.profile, got, tc.want)
		}
	}
}

func withProfilesAndStore(t *testing.T) *documentStore {
	t.Helper()
	ds := withTestDocumentStore(t)
	newTestProfileStore(t)
	loadEngineProfiles()
	return ds
}

func TestEquipmentItemsCarryADerivedKind(t *testing.T) {
	ds := withProfilesAndStore(t)
	heater, err := ds.CreateEquipment(equipmentItem{Name: "Hot water", ProfileID: "generic.heater"})
	if err != nil {
		t.Fatal(err)
	}
	none, err := ds.CreateEquipment(equipmentItem{Name: "Mystery"})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := ds.GetEquipment(heater.ID)
	if got.Kind != "heater" {
		t.Errorf("Get kind %q", got.Kind)
	}
	list, _ := ds.ListEquipment(equipmentFilter{})
	kinds := map[string]string{}
	for _, it := range list {
		kinds[it.Name] = it.Kind
	}
	if kinds["Hot water"] != "heater" || kinds["Mystery"] != "other" {
		t.Errorf("List kinds %v", kinds)
	}
	// An unreadable profile is unknown, never guessed.
	if _, err := ds.db.Exec(`UPDATE equipment SET profile_id = 'gone' WHERE id = ?`, none.ID); err != nil {
		t.Fatal(err)
	}
	unknown, _ := ds.GetEquipment(none.ID)
	if unknown.Kind != "" {
		t.Errorf("a missing profile must give an unknown kind, got %q", unknown.Kind)
	}
	raw, _ := json.Marshal(unknown)
	if !strings.Contains(string(raw), `"kind":""`) {
		t.Errorf("kind must always be serialised: %s", raw)
	}
}

func TestEquipmentWritesAcceptGenericsAndRefuseVessel(t *testing.T) {
	ds := withProfilesAndStore(t)

	c, rec := newDocumentEchoContext(http.MethodPost, "/api/inventory/equipment", `{"name":"Calorifier","profile_id":"generic.heater"}`, "")
	if err := createEquipmentHandler(c); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("create on generic.heater: %v %d %s", err, rec.Code, rec.Body.String())
	}
	c, rec = newDocumentEchoContext(http.MethodPost, "/api/inventory/equipment", `{"name":"X","profile_id":"generic.nope"}`, "")
	_ = createEquipmentHandler(c)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "unknown profile") {
		t.Errorf("generic.nope: %d %s", rec.Code, rec.Body.String())
	}
	c, rec = newDocumentEchoContext(http.MethodPost, "/api/inventory/equipment", `{"name":"X","profile_id":"generic.vessel"}`, "")
	_ = createEquipmentHandler(c)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("create on generic.vessel: %d %s", rec.Code, rec.Body.String())
	}

	item, err := ds.CreateEquipment(equipmentItem{Name: "Pump"})
	if err != nil {
		t.Fatal(err)
	}
	c, rec = newDocumentEchoContext(http.MethodPut, "/api/inventory/equipment/"+item.ID, `{"name":"Pump","profile_id":"generic.vessel"}`, item.ID)
	_ = updateEquipmentHandler(c)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("update onto generic.vessel: %d %s", rec.Code, rec.Body.String())
	}
	// The store refuses it too, whoever calls.
	if _, err := ds.CreateEquipment(equipmentItem{Name: "Y", ProfileID: "generic.vessel"}); err == nil {
		t.Errorf("the store must refuse a vessel profile on create")
	}
	if _, err := ds.UpdateEquipment(item.ID, equipmentItem{Name: "Pump", ProfileID: "generic.vessel"}); err == nil {
		t.Errorf("the store must refuse a vessel profile on update")
	}
}

func TestMateChangesetRefusesAVesselProfile(t *testing.T) {
	env := newProposalEnv(t)
	newTestProfileStore(t)
	loadEngineProfiles()
	item := env.equipment(t, equipmentItem{Name: "Pump"})

	msg := proposeError(t, env.deps, `{"operations":[{"type":"equipment","action":"create","fields":{"name":"X","profile_id":"generic.vessel"}}]}`)
	if !strings.Contains(msg, "profile_id") {
		t.Errorf("create: %q", msg)
	}
	msg = proposeError(t, env.deps, `{"operations":[{"type":"equipment","action":"update","id":"`+item.ID+`","fields":{"profile_id":"generic.vessel"}}]}`)
	if !strings.Contains(msg, "profile_id") {
		t.Errorf("update: %q", msg)
	}
	// A generic of another kind is fine.
	env.applyOK(t, `{"operations":[{"type":"equipment","action":"create","fields":{"name":"Heater","profile_id":"generic.heater"}}]}`)
}

func TestItemOnGenericEngineHasNoJobsAndNoScheduleError(t *testing.T) {
	ds := withProfilesAndStore(t)
	item, err := ds.CreateEquipment(equipmentItem{Name: "Main engine", Category: "mechanical", ProfileID: "generic.engine"})
	if err != nil {
		t.Fatal(err)
	}
	sched := scheduleFor(t, ds, maintenanceRuleFilter{EquipmentID: item.ID, IncludeStored: true})
	if len(sched.Rules) != 0 || len(sched.Errors) != 0 || len(sched.Removed) != 0 {
		t.Fatalf("a generic has no service: %+v", sched)
	}
}

func TestPreviewToAGenericListsTheJobsThatLeave(t *testing.T) {
	_, item := scheduleFixture(t)
	loadEngineProfiles()
	rec := callHandler(t, maintenanceProfileChangePreviewHandler, http.MethodGet, "/x?profile_id=generic.engine", "", idParam(item.ID))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	var raw map[string][]map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if len(raw["leaving"]) != 2 || len(raw["kept"]) != 0 || len(raw["new"]) != 0 {
		t.Fatalf("both jobs leave: %s", rec.Body.String())
	}
}

func TestHouseBankOnGenericBatteryIsNotReady(t *testing.T) {
	ds := withProfilesAndStore(t)
	item, err := ds.CreateEquipment(equipmentItem{Name: "House bank", ProfileID: "generic.battery"})
	if err != nil {
		t.Fatal(err)
	}
	hb := &vesselHouseBankSetting{Path: "electrical.batteries.0", EquipmentID: item.ID, CapacityAh: 400, Cells: 8}
	if vesselHouseBankReady(hb) {
		t.Fatalf("a bank on the empty generic battery must not be ready")
	}
}

func TestEquipmentKindsHandlerListsKindsInOrder(t *testing.T) {
	rec := callHandler(t, equipmentKindsHandler, http.MethodGet, "/api/equipment-kinds", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("%d", rec.Code)
	}
	var kinds []struct {
		Kind             string `json:"kind"`
		Label            string `json:"label"`
		GenericProfileID string `json:"generic_profile_id"`
		Reserved         bool   `json:"reserved"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &kinds); err != nil {
		t.Fatal(err)
	}
	if len(kinds) != len(wantKindOrder) {
		t.Fatalf("got %d kinds", len(kinds))
	}
	for i, k := range kinds {
		if k.Kind != wantKindOrder[i] || k.GenericProfileID != "generic."+k.Kind || k.Label == "" {
			t.Errorf("kind %d: %+v", i, k)
		}
		if k.Reserved != (k.Kind == "vessel") {
			t.Errorf("%s reserved = %v", k.Kind, k.Reserved)
		}
	}
}

// operatorProfiles is engineProfiles without the built-in generics, for the
// tests that count the profiles they put there themselves.
func operatorProfiles() ([]engineProfile, []engineProfileProblem) {
	all, problems := engineProfiles()
	var out []engineProfile
	for _, p := range all {
		if !isGenericProfileID(p.ID) {
			out = append(out, p)
		}
	}
	return out, problems
}

func withoutGenerics(profiles []engineProfile) []engineProfile {
	var out []engineProfile
	for _, p := range profiles {
		if !isGenericProfileID(p.ID) {
			out = append(out, p)
		}
	}
	return out
}

func TestOnlyTheGenericVesselProfileMayHaveKindVessel(t *testing.T) {
	newTestProfileStore(t)
	loadEngineProfiles()

	rec := callHandler(t, createEquipmentProfileHandler, http.MethodPost, "/x",
		`{"schema_version":1,"kind":"vessel","id":"my-vessel","name":"Mine","service":[{"id":"oil"}]}`)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("creating a vessel profile: %d %s", rec.Code, rec.Body.String())
	}
	rec = callHandler(t, createEquipmentProfileHandler, http.MethodPost, "/x",
		`{"schema_version":1,"kind":"engine","id":"my-engine","name":"Mine","service":[{"id":"oil"}]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("creating an engine profile: %d %s", rec.Code, rec.Body.String())
	}
	rec = callHandler(t, updateEquipmentProfileHandler, http.MethodPut, "/x",
		`{"schema_version":1,"kind":"vessel","id":"my-engine","name":"Mine","service":[{"id":"oil"}]}`, idParam("my-engine"))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("editing a profile to kind vessel: %d %s", rec.Code, rec.Body.String())
	}
	if err := validateEngineProfile(engineProfile{SchemaVersion: 1, Kind: "vessel", ID: "generic.vessel", Name: "Vessel"}); err != nil {
		t.Errorf("generic.vessel must stay valid: %v", err)
	}
}

func TestConvertProfileRulesDryRunWritesNoGenericRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "helmcentral.sqlite")
	t.Setenv("HELMCENTRAL_DB_PATH", path)
	t.Setenv("ENGINE_PROFILES_DIR", t.TempDir())
	if code := runConvertProfileRulesCommand(nil); code != 0 {
		t.Fatalf("dry run exited %d", code)
	}
	ds, err := openDocumentStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer ds.Close()
	var n int
	if err := ds.db.QueryRow(`SELECT COUNT(*) FROM equipment_profiles`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("a dry run must write nothing, found %d profile rows", n)
	}
}

func TestItemKindReadsTheStoredKindAndTheLoadedProblems(t *testing.T) {
	store := newTestProfileStore(t)
	// A row whose body would not load, with a kind column that says engine.
	seedRawProfileRow(t, store, "broken", `{"schema_version":1,"kind":"engine","id":"broken","name":"B"}`)
	loadEngineProfiles()
	if got, _ := itemKind(store.ds.db, "broken"); got != "" {
		t.Errorf("a profile that failed to load must be unknown, got %q", got)
	}
	// A valid-looking body is not parsed again on the read path: corrupt it
	// after the load and the kind column still answers.
	if _, err := store.ds.db.Exec(`UPDATE equipment_profiles SET body = 'not json' WHERE id = 'generic.tank'`); err != nil {
		t.Fatal(err)
	}
	if got, _ := itemKind(store.ds.db, "generic.tank"); got != "tank" {
		t.Errorf("the stored kind answers without a parse, got %q", got)
	}
}
