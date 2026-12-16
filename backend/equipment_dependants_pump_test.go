package main

import (
	"slices"
	"testing"
)

const pumpControlLine = "Pump control on the Tanks tile"

func featuresOf(t *testing.T, id string, group sourceGroup) []string {
	t.Helper()
	d, err := equipmentDependantsForGroup(id, group)
	if err != nil {
		t.Fatal(err)
	}
	return d.Features
}

// Taking a pump's switch off, or deleting the pump, ends its control on the
// Tanks tile, so the operator is asked first.
func TestDependantsOfATankPumpNameThePumpControl(t *testing.T) {
	r := newPumpItemsRig(t)

	if got := featuresOf(t, r.pump.ID, ""); !slices.Contains(got, pumpControlLine) {
		t.Fatalf("deleting the pump: %v", got)
	}
	if got := featuresOf(t, r.pump.ID, sourceSwitch); !slices.Contains(got, pumpControlLine) {
		t.Fatalf("taking its switch off: %v", got)
	}
	if got := featuresOf(t, r.pump.ID, sourceTank); slices.Contains(got, pumpControlLine) {
		t.Fatalf("another group of the pump does not end the control: %v", got)
	}

	// A pump that the controller leaves out loses nothing.
	loose := mustCreate(t, r.store, equipmentItem{Name: "Loose pump", ProfileID: genericProfileID(profileKindPump), Sources: oneSource("electrical.switches.loose")})
	invalidateEquipmentRefs()
	if got := featuresOf(t, loose.ID, ""); slices.Contains(got, pumpControlLine) {
		t.Fatalf("a pump in no tank: %v", got)
	}
}

// Taking the tank source off a tank, or deleting the tank, ends the control of
// the pump that sits in it.
func TestDependantsOfATankWithAPumpNameThePumpControl(t *testing.T) {
	r := newPumpItemsRig(t)

	if got := featuresOf(t, r.tank.ID, ""); !slices.Contains(got, pumpControlLine) {
		t.Fatalf("deleting the tank: %v", got)
	}
	if got := featuresOf(t, r.tank.ID, sourceTank); !slices.Contains(got, pumpControlLine) {
		t.Fatalf("taking the tank source off: %v", got)
	}
	if got := featuresOf(t, r.tank.ID, sourceSwitch); slices.Contains(got, pumpControlLine) {
		t.Fatalf("another group of the tank does not end the control: %v", got)
	}
}

// The pump controller leaves out the hot water heater's own item, so losing
// its switch or its tank ends nothing there.
func TestDependantsLeaveOutAPumpThatIsTheHotWaterHeater(t *testing.T) {
	r := newPumpItemsRig(t)
	r.seedRoles(vesselRoles{HotWaterHeater: r.pump.ID})

	if cfgs, err := loadPumpConfigs(r.settings); err != nil || len(cfgs) != 0 {
		t.Fatalf("the controller leaves the heater's item out: %v %v", cfgs, err)
	}
	if got := featuresOf(t, r.pump.ID, ""); slices.Contains(got, pumpControlLine) {
		t.Fatalf("the heater's item is no controlled pump: %v", got)
	}
	if got := featuresOf(t, r.pump.ID, sourceSwitch); slices.Contains(got, pumpControlLine) {
		t.Fatalf("its switch: %v", got)
	}
	if got := featuresOf(t, r.tank.ID, sourceTank); slices.Contains(got, pumpControlLine) {
		t.Fatalf("its tank holds no controlled pump: %v", got)
	}
}
