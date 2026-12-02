package main

import (
	"fmt"
	"log"
	"net/http"
	"strings"
)

// The item that holds the hot water heater role is the heater's switch, so any
// save that changes that item's source is a save that changes what the heater
// switches. It gets the check the setup endpoint gives a newly chosen switch:
// SignalK must accept commands for it (ADR 0310). An item edit, a swap and a
// move all end up here.

// itemSourceChange is one item's source before and after a save.
type itemSourceChange struct {
	ID        string
	OldSource string
	NewSource string
}

// heaterSaveRefusal is why an equipment save is refused for the heater's sake.
type heaterSaveRefusal struct {
	Status  int
	Message string
}

// heaterItemSaveCheck judges the changes of one equipment save. It asks
// nothing, and reads no roles, unless a source really changes. An item that is
// not the heater's is never judged.
func heaterItemSaveCheck(settingsPath string, changes []itemSourceChange) *heaterSaveRefusal {
	var moved []itemSourceChange
	for _, ch := range changes {
		if strings.TrimSpace(ch.OldSource) != strings.TrimSpace(ch.NewSource) {
			moved = append(moved, ch)
		}
	}
	if len(moved) == 0 {
		return nil
	}
	// Only the heater's id matters here, so a roles block that doesn't parse as a
	// whole, a house bank field of the wrong type say, doesn't stop an unrelated
	// item being saved. Only a settings file that can't be read at all does.
	settings, err := readSettings(settingsPath)
	if err != nil {
		log.Printf("hot water: %v", err)
		return &heaterSaveRefusal{http.StatusInternalServerError, "The settings can't be read, so Helmcentral can't tell whether this item is the hot water heater's switch. See Settings > Logs."}
	}
	heater := heaterRolesFromRaw(settings).HotWaterHeater
	if heater == "" {
		return nil
	}
	for _, ch := range moved {
		if ch.ID != heater {
			continue
		}
		source := strings.TrimSpace(ch.NewSource)
		if group, _, ok := parseSource(source); !ok || group != sourceSwitch {
			return &heaterSaveRefusal{http.StatusBadRequest, "This item is the hot water heater's switch, so it has to keep a switch. Choose another item for the heater under Settings > Hot water first."}
		}
		if status, msg := heaterSwitchProblem(source); status != 0 {
			return &heaterSaveRefusal{status, fmt.Sprintf("%s (%s is the hot water heater's switch.)", msg, source)}
		}
	}
	return nil
}
