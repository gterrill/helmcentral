package main

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

// The heater's tank temperature sensor and the circuit rule (ADR 0314, built
// in PR 5b). The sensor is the temperature source of the heater item. It is
// shown on the tile and watched by an alarm; it never decides anything.

const (
	hwSensorPath = tempSensor24 + ".temperature"
	hwSensorName = "Hot water heater"
)

// sensorHeater makes the heater item: its switch, and a sensor when one is given.
func (s *hwSetupRig) sensorHeater(extras ...string) equipmentItem {
	s.t.Helper()
	item, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: hwSensorName, Sources: sourcesMap(hwSwitchSource, extras...)})
	if err != nil {
		s.t.Fatal(err)
	}
	invalidateSourceItems()
	return item
}

// makeKind changes the item's kind, the way the editor does.
func (s *hwSetupRig) makeKind(item equipmentItem, kind string) {
	s.t.Helper()
	newTestProfileStore(s.t)
	loadEngineProfiles()
	item, err := globalDocumentStore.GetEquipment(item.ID)
	if err != nil {
		s.t.Fatal(err)
	}
	item.ProfileID = genericProfileID(kind)
	if _, err := globalDocumentStore.UpdateEquipment(item.ID, item); err != nil {
		s.t.Fatal(err)
	}
	invalidateSourceItems()
}

// ── the wiring ───────────────────────────────────────────────────────────

func TestWiringTakesTheRelayFromTheSwitchAndTheTemperatureFromTheSensor(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.sensorHeater(tempSensor24)
	s.seedRoles(vesselRoles{HotWaterHeater: item.ID})
	for i := 0; i < 50; i++ { // rows come back in no promised order
		w := s.wiring()
		if w.RelayPath != hwSwitchSource+".state" || w.TemperaturePath != hwSensorPath || w.HeaterName != hwSensorName || w.OnCircuit {
			t.Fatalf("wiring: %+v", w)
		}
	}
	code, out := s.get()
	if code != 200 || out["heater_source"] != hwSwitchSource || out["heater_temperature_source"] != tempSensor24 {
		t.Fatalf("the setup view names the switch and the sensor: %d %+v", code, out)
	}
}

func TestWiringHasNoTemperaturePathWithoutASensor(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.sensorHeater()
	s.seedRoles(vesselRoles{HotWaterHeater: item.ID})
	w := s.wiring()
	if w.RelayPath != hwSwitchSource+".state" || w.TemperaturePath != "" {
		t.Fatalf("wiring: %+v", w)
	}
	code, out := s.get()
	if code != 200 || out["heater_source"] != hwSwitchSource || out["heater_temperature_source"] != "" {
		t.Fatalf("the setup view: %d %+v", code, out)
	}
}

func TestAnotherItemsSensorIsNotTheHeatersSensor(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.sensorHeater()
	if _, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Fridge", Sources: oneSource(tempSensor25)}); err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	s.seedRoles(vesselRoles{HotWaterHeater: item.ID})
	if w := s.wiring(); w.TemperaturePath != "" {
		t.Fatalf("a sensor on another item is not the heater's: %+v", w)
	}
}

func TestWiringMarksAHeaterOnACircuitAndKeepsItsRelay(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.sensorHeater(tempSensor24)
	s.seedRoles(vesselRoles{HotWaterHeater: item.ID})
	s.makeKind(item, profileKindCircuit)
	w := s.wiring()
	if !w.OnCircuit || w.RelayPath != hwSwitchSource+".state" {
		t.Fatalf("a circuit keeps its relay path, so nothing is let go: %+v", w)
	}
	s.makeKind(item, profileKindHeater)
	if w := s.wiring(); w.OnCircuit {
		t.Fatalf("changing the kind back clears the mark: %+v", w)
	}
}

// ── the reading and the alarm ────────────────────────────────────────────

func (r *hwRig) fitSensor() {
	r.wiring.TemperaturePath = hwSensorPath
	r.wiring.HeaterName = hwSensorName
}

func (r *hwRig) setSample(path string, s telemetrySample) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.samples[path] = s
}

func (r *hwRig) setTemperature(kelvin float64, age time.Duration) {
	r.setSample(hwSensorPath, telemetrySample{Present: true, Value: kelvin, Age: age, AgeKnown: true})
}

func raisedTemperature(r *hwRig) bool {
	for _, a := range r.c.active() {
		if a.RuleID == "hot-water-temperature" {
			return true
		}
	}
	return false
}

func TestAFreshSensorReadingIsInTheStatusAndRaisesNothing(t *testing.T) {
	r := newHWRig(t)
	r.fitSensor()
	r.setTemperature(331.15, 5*time.Second)
	r.advance(hotWaterProblemDwell + 5*time.Second)
	st, err := r.c.status()
	if err != nil {
		t.Fatal(err)
	}
	if !st.HasTemperatureSensor || st.WaterTemperature == nil || *st.WaterTemperature != 331.15 {
		t.Fatalf("status: %+v", st)
	}
	if raisedTemperature(r) || len(st.Problems) != 0 {
		t.Fatalf("a fresh reading raises nothing: %+v", st.Problems)
	}
}

// PR 7a: the sensor is one of the heater item's sources like any other, so a
// quiet one is the general "<Item> Temperature Sensor Silent" alarm. The
// controller raises nothing of its own, and the tile still shows a dash.
func TestAQuietSensorRaisesNoControllerAlarmAndTheTileShowsADash(t *testing.T) {
	quiet := map[string]func(r *hwRig){
		"absent": func(r *hwRig) {},
		"null": func(r *hwRig) {
			r.setSample(hwSensorPath, telemetrySample{Present: true, Value: nil, Age: time.Second, AgeKnown: true})
		},
		"stale": func(r *hwRig) { r.setTemperature(331.15, 11*time.Minute) },
		"age unknown": func(r *hwRig) {
			r.setSample(hwSensorPath, telemetrySample{Present: true, Value: 331.15})
		},
	}
	for name, setup := range quiet {
		t.Run(name, func(t *testing.T) {
			r := newHWRig(t)
			r.fitSensor()
			setup(r)
			r.tick()
			r.setStage(hwTestShore, "bulk") // shore power: the heater wants to be on
			events := r.advance(hotWaterProblemDwell + 10*time.Second)
			if raisedTemperature(r) || hasAlarm(events, alarmEventRaised, "Hot Water Temperature Missing") {
				t.Fatalf("the controller no longer raises a sensor alarm: %+v", events)
			}
			if r.putCount() != 1 || !r.puts[0] {
				t.Fatalf("the heater still runs on shore power: %v", r.puts)
			}
			st, _ := r.c.status()
			if !st.Want || !st.HasTemperatureSensor || st.WaterTemperature != nil {
				t.Fatalf("status: %+v", st)
			}
			for _, p := range st.Problems {
				if p.ID == "hot-water-temperature" {
					t.Fatalf("no sensor problem: %+v", st.Problems)
				}
			}
		})
	}
}

func TestAReadingJustInsideTheStaleSettingStillShows(t *testing.T) {
	r := newHWRig(t)
	r.fitSensor()
	r.setTemperature(331.15, 9*time.Minute)
	r.advance(hotWaterProblemDwell + 5*time.Second)
	st, _ := r.c.status()
	if st.WaterTemperature == nil || *st.WaterTemperature != 331.15 {
		t.Fatalf("nine minutes old is inside the ten-minute setting: %+v", st)
	}
}

func TestNoSensorMeansNoTileLine(t *testing.T) {
	r := newHWRig(t)
	r.advance(hotWaterProblemDwell + 5*time.Second)
	st, _ := r.c.status()
	if st.HasTemperatureSensor || st.WaterTemperature != nil || raisedTemperature(r) || len(st.Problems) != 0 {
		t.Fatalf("status: %+v", st)
	}
}

func TestClearingTheSensorRemovesTheTileLine(t *testing.T) {
	r := newHWRig(t)
	r.fitSensor()
	r.advance(hotWaterProblemDwell + 5*time.Second)
	r.wiring.TemperaturePath, r.wiring.HeaterName = "", ""
	r.tick()
	if st, _ := r.c.status(); st.HasTemperatureSensor {
		t.Fatalf("the tile line goes: %+v", st)
	}
}

func TestAQuietSensorDoesNotHideTheRulesOwnAlarms(t *testing.T) {
	r := newHWRig(t)
	r.fitSensor()
	r.mu.Lock()
	delete(r.samples, hwTestRelay)
	r.mu.Unlock()
	events := r.advance(hotWaterProblemDwell + 5*time.Second)
	if !hasAlarm(events, alarmEventRaised, "Hot Water Relay Missing") {
		t.Fatalf("the relay alarm is the rules' own: %+v", events)
	}
	if hasAlarm(events, alarmEventRaised, "Hot Water Temperature Missing") {
		t.Fatalf("no sensor alarm from the controller: %+v", events)
	}
}

// Every hot water alarm is on the heater item (PR 7a), including a charger or
// solar reading problem.
func TestEveryHotWaterProblemCarriesTheHeatersID(t *testing.T) {
	r := newHWRig(t)
	r.wiring.HeaterID = "heater-1"
	r.mu.Lock()
	delete(r.samples, hwTestRelay)
	r.mu.Unlock()
	events := r.advance(hotWaterProblemDwell + 5*time.Second)
	raised := 0
	for _, e := range events {
		if e.Kind == alarmEventRaised {
			raised++
			if e.Status.ItemID != "heater-1" {
				t.Fatalf("event %q is on item %q", e.Rule.Label, e.Status.ItemID)
			}
		}
	}
	if raised == 0 {
		t.Fatal("no problem raised")
	}
	for _, a := range r.c.active() {
		if a.ItemID != "heater-1" {
			t.Fatalf("active alarm %q is on item %q", a.RuleID, a.ItemID)
		}
	}
	if len(r.c.active()) == 0 {
		t.Fatal("no active alarm")
	}
}

func TestWithNoHeaterSetUpAHotWaterProblemCarriesNoItem(t *testing.T) {
	r := newHWRig(t)
	r.mu.Lock()
	delete(r.samples, hwTestRelay)
	r.mu.Unlock()
	events := r.advance(hotWaterProblemDwell + 5*time.Second)
	for _, e := range events {
		if e.Status.ItemID != "" {
			t.Fatalf("event %q is on item %q", e.Rule.Label, e.Status.ItemID)
		}
	}
	for _, a := range r.c.active() {
		if a.ItemID != "" {
			t.Fatalf("active alarm %q is on item %q", a.RuleID, a.ItemID)
		}
	}
}

func TestLoadingTheWiringNamesTheHeaterItem(t *testing.T) {
	s := newHWSetupRig(t)
	heater := s.sensorHeater()
	s.seedRoles(vesselRoles{HotWaterHeater: heater.ID})
	if w := s.wiring(); w.HeaterID != heater.ID {
		t.Fatalf("wiring %+v, want heater %s", w, heater.ID)
	}
}

// ── a heater on a circuit ────────────────────────────────────────────────

func TestAHeaterOnACircuitIsNeverWrittenAndNeverLetGo(t *testing.T) {
	r := newHWRig(t)
	r.wiring.OnCircuit, r.wiring.HeaterName = true, hwSensorName
	r.tick()
	r.setStage(hwTestShore, "bulk") // shore power: the heater would be switched on
	events := r.advance(hotWaterProblemDwell + 5*time.Second)
	if !hasAlarm(events, alarmEventRaised, "Hot Water Heater On A Circuit") {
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
		if p.Title == "Hot Water Heater On A Circuit" {
			body = p.Body
		}
		if p.Title == "Hot Water Switch Unavailable" {
			t.Fatalf("one reason, not two: %+v", st.Problems)
		}
	}
	if body != "Hot water heater is a circuit, and switching it would switch everything on it. Helmcentral leaves it alone." {
		t.Fatalf("body: %q", body)
	}
}

func TestChangingTheKindBackResumesControl(t *testing.T) {
	r := newHWRig(t)
	r.wiring.OnCircuit, r.wiring.HeaterName = true, hwSensorName
	r.tick()
	r.setStage(hwTestShore, "bulk")
	r.advance(hotWaterProblemDwell + 5*time.Second)
	r.wiring.OnCircuit = false
	events := r.advance(3 * time.Second)
	if !hasAlarm(events, alarmEventCleared, "Hot Water Heater On A Circuit") {
		t.Fatalf("not cleared: %+v", events)
	}
	if r.putCount() != 1 || !r.puts[0] {
		t.Fatalf("control resumes: %v", r.puts)
	}
}

// ── the refusal ──────────────────────────────────────────────────────────

const circuitRefusal = "Hot water heater is a circuit; switching it switches everything on it. The heater needs a switch of its own."

func TestSetupPutRefusesACircuitAndWritesNothing(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.sensorHeater()
	s.makeKind(item, profileKindCircuit)
	code, out := s.put(`{"hot_water_heater":"` + item.ID + `","floor_percent":40}`)
	if code != http.StatusBadRequest || out["field"] != "hot_water_heater" || out["error"] != circuitRefusal {
		t.Fatalf("a circuit: %d %+v", code, out)
	}
	if s.rig.c.cfg.FloorPct == 40 || s.roles().HotWaterHeater != "" {
		t.Fatal("a refused save wrote something")
	}
	if len(s.relayChecks) != 0 {
		t.Fatalf("SignalK is not asked about a refused item: %v", s.relayChecks)
	}
}

func TestRolesValidationRefusesACircuitForTheHeater(t *testing.T) {
	items := []sourceItem{{ID: "c", Name: "Galley circuit", Source: hwSwitchSource, Group: sourceSwitch, Instance: "gx.gxInternalRelay2", Kind: profileKindCircuit}}
	invalid := validateVesselRoles(vesselRoles{HotWaterHeater: "c"}, items, nil)
	if invalid == nil || invalid.Field != "roles.hot_water_heater" ||
		invalid.Message != "Galley circuit is a circuit; switching it switches everything on it. The heater needs a switch of its own." {
		t.Fatalf("invalid: %+v", invalid)
	}
	// A circuit is fine for a role that is not a heater's: only the heater is switched.
	items[0].Kind = profileKindHeater
	if invalid := validateVesselRoles(vesselRoles{HotWaterHeater: "c"}, items, nil); invalid != nil {
		t.Fatalf("a heater is fine: %+v", invalid)
	}
}

func TestAnUnchangedCircuitRoleDoesNotBlockASaveOfTheTimings(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.sensorHeater()
	s.seedRoles(vesselRoles{HotWaterHeater: item.ID})
	s.makeKind(item, profileKindCircuit)
	code, out := s.put(`{"hot_water_heater":"` + item.ID + `","floor_percent":40}`)
	if code != 200 || s.rig.c.cfg.FloorPct != 40 || s.roles().HotWaterHeater != item.ID {
		t.Fatalf("timings: %d %+v", code, out)
	}
}

func TestSourceItemsCarryTheKindOfTheirProfile(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.sensorHeater(tempSensor24)
	s.makeKind(item, profileKindCircuit)
	items, err := listSourceItems()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, it := range items {
		if it.ID == item.ID {
			n++
			if it.Kind != profileKindCircuit {
				t.Fatalf("%s row has kind %q", it.Group, it.Kind)
			}
		}
	}
	if n != 2 {
		t.Fatalf("both rows are listed: %d", n)
	}
}

// ── dependants ───────────────────────────────────────────────────────────

func TestDependantsOfTheHeatersSensorNameTheTile(t *testing.T) {
	s := newHWSetupRig(t)
	withTempAlarmRules(t)
	store := globalDocumentStore
	heater := s.sensorHeater(tempSensor24)
	s.seedRoles(vesselRoles{HotWaterHeater: heater.ID})
	const line = "Tank temperature on the Hot water tile"
	got, err := equipmentDependantsForGroup(heater.ID, sourceTemperature)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Features) != 1 || got.Features[0] != line || len(got.Roles) != 0 {
		t.Fatalf("group=temperature: %+v", got)
	}
	own, err := equipmentDependantsForGroup(heater.ID, sourceSwitch)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(own.Features, ",") != "" {
		t.Fatalf("the switch group does not list the sensor's line: %v", own.Features)
	}
	whole, err := equipmentDependantsFor(heater.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(whole.Features) != 1 || whole.Features[0] != line {
		t.Fatalf("a delete takes the sensor too: %v", whole.Features)
	}

	// An item that is not the heater has no such line.
	other := mustCreate(t, store, equipmentItem{Name: "Fridge", Sources: oneSource(tempSensor25)})
	if got, err := equipmentDependantsForGroup(other.ID, sourceTemperature); err != nil || len(got.Features) != 0 {
		t.Fatalf("not the heater: %+v %v", got, err)
	}
}

// ── a circuit is never let go of ─────────────────────────────────────────

func noOffTo(t *testing.T, puts *leftOnPuts, path string) {
	t.Helper()
	for _, p := range puts.all() {
		if strings.HasPrefix(p, path+" ") {
			t.Fatalf("a command went to the circuit's switch: %v", puts.all())
		}
	}
}

func circuitRig(t *testing.T) (*hwRig, *leftOnPuts) {
	r, puts := newLeftOnRig(t)
	r.wiring.OnCircuit, r.wiring.HeaterName = true, hwSensorName
	r.setRelay(true)
	r.tick()
	r.tick()
	return r, puts
}

func TestMovingACircuitHeaterToAnotherSwitchSendsNoOffToTheCircuit(t *testing.T) {
	r, puts := circuitRig(t)
	r.wiring.RelayPath, r.wiring.OnCircuit = hwOtherRelay, false
	r.advance(hotWaterWriteBackoffFirst + 5*time.Second)
	noOffTo(t, puts, hwTestRelay)
	if pending, _ := r.c.store.loadPendingOff(); len(pending) != 0 {
		t.Fatalf("nothing is queued to be switched off: %v", pending)
	}
	for _, a := range r.c.active() {
		if a.Label == "Hot Water Heater May Still Be On" {
			t.Fatalf("no may-still-be-on alarm: %+v", a)
		}
	}
}

func TestMovingACircuitHeaterAcrossARestartSendsNoOffToTheCircuit(t *testing.T) {
	r, puts := circuitRig(t)
	r.c = restart(r)
	r.wiring.RelayPath, r.wiring.OnCircuit = hwOtherRelay, false
	r.advance(hotWaterWriteBackoffFirst + 5*time.Second)
	noOffTo(t, puts, hwTestRelay)
	if pending, _ := r.c.store.loadPendingOff(); len(pending) != 0 {
		t.Fatalf("nothing is queued to be switched off: %v", pending)
	}
}

func TestDeletingACircuitHeaterItemSendsNoOff(t *testing.T) {
	r, puts := circuitRig(t)
	r.wiring.RelayPath, r.wiring.OnCircuit, r.wiring.HeaterName = "", false, ""
	r.advance(hotWaterWriteBackoffFirst + 5*time.Second)
	noOffTo(t, puts, hwTestRelay)
	r2, puts2 := circuitRig(t)
	r2.c = restart(r2)
	r2.wiring.RelayPath, r2.wiring.OnCircuit, r2.wiring.HeaterName = "", false, ""
	r2.advance(hotWaterWriteBackoffFirst + 5*time.Second)
	noOffTo(t, puts2, hwTestRelay)
}

func TestACircuitHeaterWithAnUnreadableRelayStillSaysItIsOnACircuit(t *testing.T) {
	r := newHWRig(t)
	r.wiring.OnCircuit, r.wiring.HeaterName = true, hwSensorName
	r.mu.Lock()
	delete(r.samples, hwTestRelay)
	r.mu.Unlock()
	events := r.advance(hotWaterProblemDwell + 5*time.Second)
	if !hasAlarm(events, alarmEventRaised, "Hot Water Heater On A Circuit") {
		t.Fatalf("not raised: %+v", events)
	}
}

func TestTheSetupViewNamesTheSensorEvenWhenTheHeaterHasNoSwitch(t *testing.T) {
	s := newHWSetupRig(t)
	item, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: hwSensorName, Sources: oneSource(tempSensor24)})
	if err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	s.seedRoles(vesselRoles{HotWaterHeater: item.ID})
	code, out := s.get()
	if code != 200 || out["heater_temperature_source"] != tempSensor24 {
		t.Fatalf("the sensor is assigned: %d %+v", code, out)
	}
}

func TestTheTileLosesTheOldTankFigureWhenTheRolesCantBeRead(t *testing.T) {
	r := newHWRig(t)
	r.fitSensor()
	r.setTemperature(331.15, time.Second)
	r.tick()
	if st, _ := r.c.status(); st.WaterTemperature == nil {
		t.Fatal("no reading to begin with")
	}
	r.c.wiring = func() (hwWiring, error) { return hwWiring{}, errors.New("roles broken") }
	r.tick()
	if st, _ := r.c.status(); st.WaterTemperature != nil {
		t.Fatalf("an old figure is still shown: %v", *st.WaterTemperature)
	}
}
