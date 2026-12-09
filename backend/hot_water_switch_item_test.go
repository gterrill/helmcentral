package main

import (
	"bytes"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// The hot water heater is an equipment item that owns a switch (ADR 0311):
// the ninth source group, ids with dots in them, the heater role holding an
// item id, and a check on every save that changes the heater's switch.

const (
	hwSwitchSource  = "electrical.switches.gx.gxInternalRelay2"
	hwSwitchSource2 = "electrical.switches.gx.gxInternalRelay1"
)

func TestParseSourceReadsASwitchWithDotsInItsId(t *testing.T) {
	cases := []struct {
		source   string
		instance string
		ok       bool
	}{
		{"electrical.switches.venus-0", "venus-0", true},
		{"electrical.switches.gx.gxInternalRelay2", "gx.gxInternalRelay2", true},
		{"electrical.switches.bank.1.3", "bank.1.3", true},
		{"electrical.switches", "", false},
		{"electrical.switches.", "", false},
		{"electrical.switches.bank..3", "", false},
		{"electrical.switches.a/b", "", false},
	}
	for _, c := range cases {
		group, instance, ok := parseSource(c.source)
		if ok != c.ok || (ok && (group != sourceSwitch || instance != c.instance)) {
			t.Errorf("%s: got %q %q %v", c.source, group, instance, ok)
		}
	}
	if got := sourcePath(sourceSwitch, "bank.1.3"); got != "electrical.switches.bank.1.3" {
		t.Errorf("sourcePath = %q", got)
	}
}

func TestSourceOfPathFindsASwitchByItsLastSegment(t *testing.T) {
	cases := []struct {
		path string
		want string
		ok   bool
	}{
		{"electrical.switches.bank.1.3.state", "electrical.switches.bank.1.3", true},
		{"electrical.switches.bank.1.3.name", "electrical.switches.bank.1.3", true},
		{"electrical.switches.venus-0.state", "electrical.switches.venus-0", true},
		{"electrical.switches.gx.gxInternalRelay2.state", hwSwitchSource, true},
		// bank.1 is only the front of bank.1.3's id, so nothing under it that
		// isn't a state or a name makes it a source.
		{"electrical.switches.bank.1", "", false},
		{"electrical.switches.bank", "", false},
		{"electrical.switches.bank.1.3.dimmingLevel", "", false},
		{"electrical.switches", "", false},
		// The shorter shapes still work.
		{"propulsion.port.revolutions", "propulsion.port", true},
		{"tanks.fuel.2.currentLevel", "tanks.fuel.2", true},
	}
	for _, c := range cases {
		got, ok := sourceOfPath(c.path)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: got %q %v, want %q %v", c.path, got, ok, c.want, c.ok)
		}
	}
}

func TestSwitchesHaveANounASignatureAndAnEntryInTheOrder(t *testing.T) {
	found := false
	for _, g := range sourceGroupOrder {
		found = found || g == sourceSwitch
	}
	if !found {
		t.Fatal("switch is not in sourceGroupOrder")
	}
	if sourceKindNouns[sourceSwitch] != "switch" {
		t.Errorf("noun = %q", sourceKindNouns[sourceSwitch])
	}
	if sig := sourceSignatures[sourceSwitch]; sig.label != "state" || len(sig.leaves) != 1 || sig.leaves[0] != "state" {
		t.Errorf("signature = %+v", sig)
	}
	if !validSourceGroup(sourceSwitch) {
		t.Error("switch is not a valid group")
	}
	if err := validateSource(hwSwitchSource); err != nil {
		t.Errorf("a switch is a source an item can own: %v", err)
	}
}

// CZone puts dozens of switches on the bus; Discovery is not where they are
// offered. A switch an item owns is not listed there either.
func TestDiscoveryNeverListsSwitches(t *testing.T) {
	snapshot := newVesselCandidatesSnapshot(t)
	items := []sourceItem{{ID: "s1", Name: "Hot water heater", Source: hwSwitchSource, Group: sourceSwitch, Instance: "gx.gxInternalRelay2"}}
	last := map[string]time.Time{hwSwitchSource + ".state": time.Now()}
	record := sourceRecord{Last: last, Active: activeSources(last), Now: time.Now()}
	resp := vesselDiscovery(snapshot, vesselView{}, items, record)
	for _, g := range resp.Groups {
		if g.Kind == string(sourceSwitch) {
			t.Fatalf("Discovery lists a switch group: %+v", g)
		}
	}
}

func TestRoleHotWaterHeaterTakesOnlyASwitchItem(t *testing.T) {
	items := []sourceItem{
		{ID: "sw", Name: "Hot water heater", Source: hwSwitchSource, Group: sourceSwitch, Instance: "gx.gxInternalRelay2"},
		{ID: "b1", Name: "House bank", Source: "electrical.batteries.1", Group: sourceBattery, Instance: "1"},
	}
	if invalid := validateVesselRoles(vesselRoles{HotWaterHeater: "sw"}, items, nil); invalid != nil {
		t.Fatalf("a switch item: %+v", invalid)
	}
	invalid := validateVesselRoles(vesselRoles{HotWaterHeater: "b1"}, items, nil)
	if invalid == nil || invalid.Field != "roles.hot_water_heater" || !strings.Contains(invalid.Message, "switch") {
		t.Fatalf("a battery item must be refused: %+v", invalid)
	}
	if invalid := validateVesselRoles(vesselRoles{HotWaterHeater: "gone"}, items, nil); invalid == nil {
		t.Fatal("an unknown item must be refused")
	}
	if invalid := validateVesselRoles(vesselRoles{HotWaterHeater: roleNone}, items, nil); invalid == nil {
		t.Fatal("the heater has no \"none\" answer")
	}
}

func TestDeletingTheHeaterItemClearsTheRole(t *testing.T) {
	s := newHWSetupRig(t)
	item, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Hot water heater", Sources: oneSource(hwSwitchSource)})
	if err != nil {
		t.Fatal(err)
	}
	s.seedRoles(vesselRoles{HotWaterHeater: item.ID, HouseBank: "bank-3"})
	cleared, err := clearRolesForItem(s.settingsPath, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(cleared) != 1 || cleared[0] != "hot_water_heater" {
		t.Fatalf("cleared %v", cleared)
	}
	if r := s.roles(); r.HotWaterHeater != "" || r.HouseBank != "bank-3" {
		t.Fatalf("roles after the delete: %+v", r)
	}
}

func TestLoadHotWaterWiringResolvesTheItemsSwitchState(t *testing.T) {
	s := newHWSetupRig(t)
	invalidateSourceItems()
	item, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Hot water heater", Sources: oneSource(hwSwitchSource)})
	if err != nil {
		t.Fatal(err)
	}
	s.seedRoles(vesselRoles{HotWaterHeater: item.ID})
	w, err := loadHotWaterWiring(s.settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if w.RelayPath != hwSwitchSource+".state" {
		t.Fatalf("relay path = %q", w.RelayPath)
	}

	// An item that lost its switch leaves the heater not set up.
	s.seedRoles(vesselRoles{HotWaterHeater: "gone"})
	if w, err = loadHotWaterWiring(s.settingsPath); err != nil || w.RelayPath != "" {
		t.Fatalf("a role with no item: %+v %v", w, err)
	}
}

func TestAnOldStoredRelayPathIsIgnoredAndLoggedOnce(t *testing.T) {
	s := newHWSetupRig(t)
	invalidateSourceItems()
	resetHotWaterOldRelayLog()
	settingsWriteMu.Lock()
	settings, err := readSettings(s.settingsPath)
	if err != nil {
		settingsWriteMu.Unlock()
		t.Fatal(err)
	}
	settings["roles"] = map[string]any{"hot_water_relay": hwTestRelay}
	err = writeSettings(s.settingsPath, settings)
	settingsWriteMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	w, err := loadHotWaterWiring(s.settingsPath)
	if err != nil || w.RelayPath != "" {
		t.Fatalf("the old relay path must not wire the heater: %+v %v", w, err)
	}
	if _, out := s.get(); out["hot_water_heater"] != "" {
		t.Fatalf("the heater reads as not set up: %+v", out)
	}
	if _, err := loadHotWaterWiring(s.settingsPath); err != nil {
		t.Fatal(err)
	}
	logged := buf.String()
	if n := strings.Count(logged, "no longer used"); n != 1 {
		t.Fatalf("expected one log line, got %d:\n%s", n, logged)
	}
	if !strings.Contains(logged, hwTestRelay) || !strings.Contains(logged, "Settings > Hot water") {
		t.Fatalf("the line must name the path and where to choose again: %s", logged)
	}
}

// ----- the setup endpoint -----

func (s *hwSetupRig) heaterItem(source string) equipmentItem {
	s.t.Helper()
	item, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Hot water heater", Sources: oneSource(source)})
	if err != nil {
		s.t.Fatal(err)
	}
	invalidateSourceItems()
	return item
}

func TestSetupPutChoosesTheHeaterItemAndChecksItsSwitch(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.heaterItem(hwSwitchSource)

	code, out := s.put(`{"hot_water_heater":"` + item.ID + `","floor_percent":40}`)
	if code != 200 || out["hot_water_heater"] != item.ID || out["heater_name"] != "Hot water heater" || out["heater_source"] != hwSwitchSource {
		t.Fatalf("save: %d %+v", code, out)
	}
	if r := s.roles(); r.HotWaterHeater != item.ID {
		t.Fatalf("role not written: %+v", r)
	}
	if len(s.relayChecks) != 1 || s.relayChecks[0] != hwSwitchSource+".state" {
		t.Fatalf("the item's switch is checked: %v", s.relayChecks)
	}
	// GET carries the name and the path for a session that can't read roles.
	if code, out := s.get(); code != 200 || out["heater_name"] != "Hot water heater" || out["heater_source"] != hwSwitchSource {
		t.Fatalf("get: %d %+v", code, out)
	}
}

func TestSetupPutRefusesAnItemWhoseSwitchTakesNoCommands(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.heaterItem(hwSwitchSource)
	s.relayAnswer = func(string) (bool, error) { return false, nil }
	code, out := s.put(`{"hot_water_heater":"` + item.ID + `","floor_percent":40}`)
	if code != http.StatusBadRequest || out["field"] != "hot_water_heater" || !strings.Contains(out["error"].(string), "doesn't accept commands") {
		t.Fatalf("a switch that takes no commands: %d %+v", code, out)
	}
	if s.rig.c.cfg.FloorPct == 40 || s.roles().HotWaterHeater != "" {
		t.Fatal("a refused save wrote something")
	}

	s.relayAnswer = func(string) (bool, error) { return false, errors.New("SignalK is not answering") }
	code, out = s.put(`{"hot_water_heater":"` + item.ID + `"}`)
	if code != http.StatusBadGateway || out["field"] != "hot_water_heater" || !strings.Contains(out["error"].(string), "Couldn't check that switch") {
		t.Fatalf("unreachable SignalK: %d %+v", code, out)
	}
}

func TestSetupPutRefusesAnItemThatIsNotASwitch(t *testing.T) {
	s := newHWSetupRig(t)
	bank, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "House bank", Sources: oneSource("electrical.batteries.1")})
	if err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	code, out := s.put(`{"hot_water_heater":"` + bank.ID + `"}`)
	if code != http.StatusBadRequest || out["field"] != "hot_water_heater" {
		t.Fatalf("a battery item: %d %+v", code, out)
	}
	if len(s.relayChecks) != 0 {
		t.Fatalf("SignalK is not asked about a non-switch: %v", s.relayChecks)
	}
}

func TestSetupPutOnlyChecksWhenTheItemChanges(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.heaterItem(hwSwitchSource)
	s.seedRoles(vesselRoles{HotWaterHeater: item.ID})
	s.relayAnswer = func(string) (bool, error) { return false, errors.New("SignalK is down") }
	code, out := s.put(`{"hot_water_heater":"` + item.ID + `","floor_percent":45}`)
	if code != 200 || out["floor_percent"] != float64(45) {
		t.Fatalf("a timing change with SignalK down: %d %+v", code, out)
	}
	if len(s.relayChecks) != 0 {
		t.Fatalf("an unchanged heater is not asked again: %v", s.relayChecks)
	}
}

// ----- the check on saves that change the heater's switch (decision 2) -----

func putItem(t *testing.T, id, body string) (int, string) {
	t.Helper()
	c, rec := newDocumentEchoContext(http.MethodPut, "/api/inventory/equipment/"+id, body, id)
	if err := updateEquipmentHandler(c); err != nil {
		t.Fatal(err)
	}
	return rec.Code, rec.Body.String()
}

func TestEditingTheHeaterItemsSourceChecksTheNewSwitch(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.heaterItem(hwSwitchSource)
	s.seedRoles(vesselRoles{HotWaterHeater: item.ID})

	s.relayAnswer = func(string) (bool, error) { return false, nil }
	code, body := putItem(t, item.ID, `{"name":"Hot water heater","part_of":null,"sources":{"switch":"`+hwSwitchSource2+`"}}`)
	if code != http.StatusBadRequest || !strings.Contains(body, "sources") || !strings.Contains(body, "doesn't accept commands") {
		t.Fatalf("a switch that takes no commands: %d %s", code, body)
	}
	got, _ := globalDocumentStore.GetEquipment(item.ID)
	if tileSource(got) != hwSwitchSource {
		t.Fatalf("a refused save changed the source to %q", tileSource(got))
	}

	s.relayAnswer = func(string) (bool, error) { return false, errors.New("SignalK is not answering") }
	if code, body = putItem(t, item.ID, `{"name":"Hot water heater","part_of":null,"sources":{"switch":"`+hwSwitchSource2+`"}}`); code != http.StatusBadGateway {
		t.Fatalf("SignalK can't be asked: %d %s", code, body)
	}

	s.relayAnswer = func(string) (bool, error) { return true, nil }
	if code, body = putItem(t, item.ID, `{"name":"Hot water heater","part_of":null,"sources":{"switch":"`+hwSwitchSource2+`"}}`); code != http.StatusOK {
		t.Fatalf("a switch that takes commands: %d %s", code, body)
	}
	if got, _ = globalDocumentStore.GetEquipment(item.ID); tileSource(got) != hwSwitchSource2 {
		t.Fatalf("source = %q", tileSource(got))
	}
}

func TestSavingTheHeaterItemWithTheSameSourceDoesNotAskSignalK(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.heaterItem(hwSwitchSource)
	s.seedRoles(vesselRoles{HotWaterHeater: item.ID})
	s.relayAnswer = func(string) (bool, error) { return false, errors.New("SignalK is down") }
	if code, body := putItem(t, item.ID, `{"name":"Immersion heater","part_of":null,"sources":{"switch":"`+hwSwitchSource+`"}}`); code != http.StatusOK {
		t.Fatalf("a rename with SignalK down: %d %s", code, body)
	}
	if len(s.relayChecks) != 0 {
		t.Fatalf("asked SignalK: %v", s.relayChecks)
	}
}

func TestAnItemThatIsNotTheHeaterIsNotChecked(t *testing.T) {
	s := newHWSetupRig(t)
	heater := s.heaterItem(hwSwitchSource)
	other := s.heaterItem(hwSwitchSource2)
	s.seedRoles(vesselRoles{HotWaterHeater: heater.ID})
	s.relayAnswer = func(string) (bool, error) { return false, nil }
	if code, body := putItem(t, other.ID, `{"name":"Other","part_of":null,"sources":{"switch":"electrical.switches.venus-0"}}`); code != http.StatusOK {
		t.Fatalf("another switch item: %d %s", code, body)
	}
	if len(s.relayChecks) != 0 {
		t.Fatalf("asked SignalK: %v", s.relayChecks)
	}
}

func TestTheHeaterItemCannotBeGivenASourceThatIsNotASwitch(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.heaterItem(hwSwitchSource)
	s.seedRoles(vesselRoles{HotWaterHeater: item.ID})
	code, body := putItem(t, item.ID, `{"name":"Hot water heater","part_of":null,"sources":{"battery":"electrical.batteries.4"}}`)
	if code != http.StatusBadRequest || !strings.Contains(body, "sources") || !strings.Contains(body, "hot water heater") {
		t.Fatalf("heater item moved to a battery: %d %s", code, body)
	}
	code, body = putItem(t, item.ID, `{"name":"Hot water heater","part_of":null,"sources":{}}`)
	if code != http.StatusBadRequest {
		t.Fatalf("heater item left with no source: %d %s", code, body)
	}
}

func TestASwapOntoTheHeaterItemChecksTheSwitchItGets(t *testing.T) {
	s := newHWSetupRig(t)
	heater := s.heaterItem(hwSwitchSource)
	other := s.heaterItem(hwSwitchSource2)
	s.seedRoles(vesselRoles{HotWaterHeater: heater.ID})

	// The heater item takes the other item's switch: a swap, so the other item
	// gets the heater's old one.
	s.relayAnswer = func(path string) (bool, error) { return path != hwSwitchSource2+".state", nil }
	body := `{"name":"Hot water heater","part_of":null,"sources":{"switch":"` + hwSwitchSource2 + `"},"take_source_from":"` + other.ID + `","take_source_mode":"swap"}`
	code, out := putItem(t, heater.ID, body)
	if code != http.StatusBadRequest || !strings.Contains(out, "doesn't accept commands") {
		t.Fatalf("a swap onto a switch that takes no commands: %d %s", code, out)
	}
	if got, _ := globalDocumentStore.GetEquipment(other.ID); tileSource(got) != hwSwitchSource2 {
		t.Fatalf("a refused swap moved the other item: %q", tileSource(got))
	}

	// The other item takes the heater's switch: the heater item gets the other's.
	body = `{"name":"Other","part_of":null,"sources":{"switch":"` + hwSwitchSource + `"},"take_source_from":"` + heater.ID + `","take_source_mode":"swap"}`
	code, out = putItem(t, other.ID, body)
	if code != http.StatusBadRequest || !strings.Contains(out, "doesn't accept commands") {
		t.Fatalf("a swap that hands the heater a switch that takes no commands: %d %s", code, out)
	}
	if got, _ := globalDocumentStore.GetEquipment(heater.ID); tileSource(got) != hwSwitchSource {
		t.Fatalf("a refused swap moved the heater item: %q", tileSource(got))
	}

	s.relayAnswer = func(string) (bool, error) { return true, nil }
	if code, out = putItem(t, other.ID, body); code != http.StatusOK {
		t.Fatalf("a swap between switches that take commands: %d %s", code, out)
	}
}

func TestAMoveThatTakesTheHeaterItemsSwitchAwayIsRefused(t *testing.T) {
	s := newHWSetupRig(t)
	heater := s.heaterItem(hwSwitchSource)
	spare, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Spare"})
	if err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	s.seedRoles(vesselRoles{HotWaterHeater: heater.ID})
	body := `{"name":"Spare","part_of":null,"sources":{"switch":"` + hwSwitchSource + `"},"take_source_from":"` + heater.ID + `","take_source_mode":"move"}`
	code, out := putItem(t, spare.ID, body)
	if code != http.StatusBadRequest || !strings.Contains(out, "hot water heater") {
		t.Fatalf("a move off the heater item: %d %s", code, out)
	}
	if got, _ := globalDocumentStore.GetEquipment(heater.ID); tileSource(got) != hwSwitchSource {
		t.Fatalf("a refused move took the switch: %q", tileSource(got))
	}
}

// resetHotWaterOldRelayLog makes the next read of an old relay path log again.
func resetHotWaterOldRelayLog() {
	oldRelayLog.mu.Lock()
	defer oldRelayLog.mu.Unlock()
	oldRelayLog.seen = map[string]bool{}
}
