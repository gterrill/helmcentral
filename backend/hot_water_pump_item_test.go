package main

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

// The hot water heater's item is never a pump: a tank pump is switched by the
// pump controller with its own time limit, and the heater rules would keep
// switching it with none.

const heaterPumpKindWords = "it can't become a pump: the hot water rules would keep switching it"

func TestTheHeaterItemCannotBeSavedAsAPump(t *testing.T) {
	s := newHWSetupRig(t)
	newTestProfileStore(t)
	loadEngineProfiles()
	heater := s.heaterItem(hwSwitchSource)
	other, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Other relay", Sources: oneSource(hwSwitchSource2)})
	if err != nil {
		t.Fatal(err)
	}
	s.seedRoles(vesselRoles{HotWaterHeater: heater.ID})
	pumpProfile := genericProfileID(profileKindPump)

	code, body := putItem(t, heater.ID, `{"name":"Hot water heater","part_of":null,"profile_id":"`+pumpProfile+`","sources":{"switch":"`+hwSwitchSource+`"}}`)
	if code != http.StatusBadRequest || !strings.Contains(body, heaterPumpKindWords) || !strings.Contains(body, `"field":"profile_id"`) {
		t.Fatalf("the heater item as a pump: %d %s", code, body)
	}
	got, _ := globalDocumentStore.GetEquipment(heater.ID)
	if got.ProfileID == pumpProfile {
		t.Fatalf("a refused save changed the profile to %q", got.ProfileID)
	}
	if code, body = putItem(t, other.ID, `{"name":"Other relay","part_of":null,"profile_id":"`+pumpProfile+`","sources":{"switch":"`+hwSwitchSource2+`"}}`); code != http.StatusOK {
		t.Fatalf("another item may become a pump: %d %s", code, body)
	}
}

func TestMateCannotMakeTheHeaterItemAPump(t *testing.T) {
	holdersTest(t)
	store := globalDocumentStore
	newTestProfileStore(t)
	loadEngineProfiles()
	heater := mustCreate(t, store, equipmentItem{Name: "Hot water heater", Sources: oneSource(hwSwitchSource)})
	plain := mustCreate(t, store, equipmentItem{Name: "Other relay", Sources: oneSource("electrical.switches.other")})
	t.Setenv("SETTINGS_FILE", heaterRoleSettings(t, heater.ID))

	setProfile := func(id string) error {
		tx, err := store.db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		before, err := getEquipmentRecord(tx, id)
		if err != nil {
			t.Fatal(err)
		}
		return updateEquipmentRecord(changeEnv{tx: tx, now: time.Now()}, before, fieldSet{"profile_id": genericProfileID(profileKindPump)})
	}
	err := setProfile(heater.ID)
	var fe *fieldedError
	if !errors.As(err, &fe) || fe.Field != "profile_id" || !strings.Contains(fe.Message, heaterPumpKindWords) {
		t.Fatalf("the heater item's profile can't become the pump's: %v", err)
	}
	if err := setProfile(plain.ID); err != nil {
		t.Fatalf("the same update on another item is accepted: %v", err)
	}
}

func TestAProfileCannotBecomeAPumpProfileUnderTheHeaterItem(t *testing.T) {
	const svc = `"service":[{"id":"oil","description":"Oil","interval_hours":100}]`
	s := newHWSetupRig(t)
	newTestProfileStore(t)
	loadEngineProfiles()
	rec := callHandler(t, createEquipmentProfileHandler, http.MethodPost, "/x",
		`{"schema_version":1,"kind":"heater","id":"my-heater","name":"My heater",`+svc+`}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create the profile: %d %s", rec.Code, rec.Body.String())
	}
	loadEngineProfiles()
	heater := s.heaterItem(hwSwitchSource)
	heater.ProfileID = "my-heater"
	if _, err := globalDocumentStore.UpdateEquipment(heater.ID, heater); err != nil {
		t.Fatal(err)
	}
	s.seedRoles(vesselRoles{HotWaterHeater: heater.ID})

	rec = putProfile(t, "my-heater", `{"schema_version":1,"kind":"pump","id":"my-heater","name":"My heater",`+svc+`}`, "")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "can't become a pump profile") {
		t.Fatalf("the heater's profile edited into a pump: %d %s", rec.Code, rec.Body.String())
	}
	rec = putProfile(t, "my-heater", `{"schema_version":1,"kind":"generator","id":"my-heater","name":"My heater",`+svc+`}`, "")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "can't become a generator profile") {
		t.Fatalf("the heater's profile edited into a generator: %d %s", rec.Code, rec.Body.String())
	}
	if rec = putProfile(t, "my-heater", `{"schema_version":1,"kind":"heater","id":"my-heater","name":"My heater, renamed",`+svc+`}`, ""); rec.Code != http.StatusOK {
		t.Fatalf("an ordinary edit of that profile: %d %s", rec.Code, rec.Body.String())
	}

	// A profile that is not under the heater may become a pump.
	if rec := callHandler(t, createEquipmentProfileHandler, http.MethodPost, "/x",
		`{"schema_version":1,"kind":"heater","id":"free","name":"Free",`+svc+`}`); rec.Code != http.StatusCreated {
		t.Fatalf("create the free profile: %d %s", rec.Code, rec.Body.String())
	}
	if rec = putProfile(t, "free", `{"schema_version":1,"kind":"pump","id":"free","name":"Free",`+svc+`}`, ""); rec.Code != http.StatusOK {
		t.Fatalf("a profile no heater uses: %d %s", rec.Code, rec.Body.String())
	}
}

func TestWiringMarksAHeaterOnAPumpAndKeepsItsRelay(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.sensorHeater(tempSensor24)
	s.seedRoles(vesselRoles{HotWaterHeater: item.ID})
	s.makeKind(item, profileKindPump)
	w := s.wiring()
	if !w.OnPump || w.OnCircuit || w.RelayPath != hwSwitchSource+".state" {
		t.Fatalf("a pump keeps its relay path: %+v", w)
	}
	s.makeKind(item, profileKindHeater)
	if w := s.wiring(); w.OnPump {
		t.Fatalf("changing the kind back clears the mark: %+v", w)
	}
}

func TestAHeaterOnAPumpIsNeverWritten(t *testing.T) {
	r := newHWRig(t)
	r.wiring.OnPump, r.wiring.HeaterName = true, hwSensorName
	r.tick()
	r.setStage(hwTestShore, "bulk") // shore power: the heater would be switched on
	events := r.advance(hotWaterProblemDwell + 5*time.Second)
	if !hasAlarm(events, alarmEventRaised, "Hot Water Heater Is A Pump") {
		t.Fatalf("not raised: %+v", events)
	}
	if r.putCount() != 0 {
		t.Fatalf("nothing goes on the wire, on or off: %v", r.puts)
	}
	st, _ := r.c.status()
	if st.State != "unavailable" {
		t.Fatalf("state %q", st.State)
	}
	var body string
	for _, p := range st.Problems {
		if p.Title == "Hot Water Heater Is A Pump" {
			body = p.Body
		}
		if p.Title == "Hot Water Switch Unavailable" || p.Title == "Hot Water Heater On A Circuit" {
			t.Fatalf("one reason, not two: %+v", st.Problems)
		}
	}
	want := "Hot water heater is a pump, so Helmcentral doesn't switch it as the heater. If it is running, stop it at its own switch. Then change its kind back, or choose another switch under Settings > Hot water."
	if body != want {
		t.Fatalf("body: %q", body)
	}
	r.wiring.OnPump = false
	events = r.advance(3 * time.Second)
	if !hasAlarm(events, alarmEventCleared, "Hot Water Heater Is A Pump") {
		t.Fatalf("not cleared: %+v", events)
	}
}

func TestAPumpIsNotSentAnOffWhenTheHeaterMovesOn(t *testing.T) {
	r, puts := newLeftOnRig(t)
	r.setStage(hwTestShore, "bulk")
	r.advance(10 * time.Second)
	if len(puts.all()) == 0 || puts.all()[0] != hwTestRelay+" on" {
		t.Fatalf("the rules should have switched the heater on: %v", puts.all())
	}
	before := len(puts.all())
	r.wiring.OnPump, r.wiring.HeaterName = true, hwSensorName
	r.advance(hotWaterProblemDwell + 5*time.Second)
	if got := puts.all(); len(got) != before {
		t.Fatalf("a heater on a pump is never written: %v", got)
	}
	// The operator picks another switch. Some pump switches take any press as a
	// toggle, so an Off sent without knowing the pump is on could start it.
	r.wiring.RelayPath, r.wiring.OnPump, r.wiring.HeaterName = hwOtherRelay, false, ""
	r.advance(hotWaterWriteBackoffFirst + 5*time.Second)
	for _, p := range puts.all()[before:] {
		if strings.HasPrefix(p, hwTestRelay+" ") {
			t.Fatalf("the pump's switch was written: %v", puts.all())
		}
	}
}

// An item that is already a pump was not made one by a save, so saving it,
// or editing its pump profile, is not refused for a kind change nobody made.
func TestSavingAHeaterItemThatIsAlreadyAPumpIsNotRefused(t *testing.T) {
	s := newHWSetupRig(t)
	heater := s.heaterItem(hwSwitchSource)
	s.seedRoles(vesselRoles{HotWaterHeater: heater.ID})
	s.makeKind(heater, profileKindPump)
	pumpProfile := genericProfileID(profileKindPump)

	code, body := putItem(t, heater.ID, `{"name":"Hot water heater, renamed","part_of":null,"profile_id":"`+pumpProfile+`","sources":{"switch":"`+hwSwitchSource+`"}}`)
	if code != http.StatusOK {
		t.Fatalf("REST save of an item already a pump: %d %s", code, body)
	}
}

func TestMateUpdateOfAHeaterItemThatIsAlreadyAPumpIsNotRefused(t *testing.T) {
	holdersTest(t)
	store := globalDocumentStore
	newTestProfileStore(t)
	loadEngineProfiles()
	heater := mustCreate(t, store, equipmentItem{Name: "Hot water heater", Sources: oneSource(hwSwitchSource), ProfileID: genericProfileID(profileKindPump)})
	t.Setenv("SETTINGS_FILE", heaterRoleSettings(t, heater.ID))
	tx, err := store.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	before, err := getEquipmentRecord(tx, heater.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := updateEquipmentRecord(changeEnv{tx: tx, now: time.Now()}, before, fieldSet{"name": "Hot water heater, renamed"}); err != nil {
		t.Fatalf("a rename of an item already a pump: %v", err)
	}
}

func TestEditingAPumpProfileUnderTheHeaterItemIsNotRefused(t *testing.T) {
	const svc = `"service":[{"id":"oil","description":"Oil","interval_hours":100}]`
	s := newHWSetupRig(t)
	newTestProfileStore(t)
	loadEngineProfiles()
	if rec := callHandler(t, createEquipmentProfileHandler, http.MethodPost, "/x",
		`{"schema_version":1,"kind":"pump","id":"my-pump","name":"My pump",`+svc+`}`); rec.Code != http.StatusCreated {
		t.Fatalf("create the profile: %d %s", rec.Code, rec.Body.String())
	}
	loadEngineProfiles()
	heater := s.heaterItem(hwSwitchSource)
	heater.ProfileID = "my-pump"
	if _, err := globalDocumentStore.UpdateEquipment(heater.ID, heater); err != nil {
		t.Fatal(err)
	}
	s.seedRoles(vesselRoles{HotWaterHeater: heater.ID})
	// A pump profile whose stored body no longer reads can still be repaired.
	if _, err := globalDocumentStore.db.Exec(`UPDATE equipment_profiles SET body = '{"id":' WHERE id = 'my-pump'`); err != nil {
		t.Fatal(err)
	}
	if rec := putProfile(t, "my-pump", `{"schema_version":1,"kind":"pump","id":"my-pump","name":"My pump, renamed",`+svc+`}`, ""); rec.Code != http.StatusOK {
		t.Fatalf("an edit of a pump profile that is already a pump: %d %s", rec.Code, rec.Body.String())
	}
}

// An Off still waiting for the heater's old switch is dropped when that switch
// becomes a pump's: on some pump switches it would start the pump.
func TestAWaitingOffIsDroppedWhenTheSwitchBecomesAPumps(t *testing.T) {
	r, puts := newLeftOnRig(t)
	r.setRelay(true)
	r.tick()
	puts.follow = func(string, bool) {} // the old switch never reads off
	r.wiring.RelayPath = hwOtherRelay
	r.advance(5 * time.Second)
	offs := func() int {
		n := 0
		for _, p := range puts.all() {
			if p == hwTestRelay+" off" {
				n++
			}
		}
		return n
	}
	if offs() == 0 {
		t.Fatalf("the old switch is sent an Off first: %v", puts.all())
	}
	before := offs()
	r.wiring.PumpSwitches = []string{strings.TrimSuffix(hwTestRelay, ".state")}
	r.advance(30 * time.Minute)
	if got := offs(); got != before {
		t.Fatalf("an Off went to a pump's switch: %d, was %d", got, before)
	}
	if saved, err := r.c.store.loadPendingOff(); err != nil || len(saved) != 0 {
		t.Fatalf("the waiting Off is dropped from the store too: %v %v", saved, err)
	}
}

func TestTheWiringNamesEveryPumpsSwitch(t *testing.T) {
	s := newHWSetupRig(t)
	heater := s.heaterItem(hwSwitchSource)
	s.seedRoles(vesselRoles{HotWaterHeater: heater.ID})
	s.makeKind(mustCreate(t, globalDocumentStore, equipmentItem{Name: "Loose pump", Sources: oneSource(hwSwitchSource2)}), profileKindPump)
	if got := s.wiring().PumpSwitches; len(got) != 1 || got[0] != hwSwitchSource2 {
		t.Fatalf("pump switches: %v", got)
	}
}
