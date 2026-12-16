package main

import (
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
)

// The item that holds the hot water heater role is the heater's switch, so any
// save that changes that item's source is a save that changes what the heater
// switches. It gets the check the setup endpoint gives a newly chosen switch:
// SignalK must accept commands for it (ADR 0311). An item edit, a swap and a
// move all end up here.

const heaterAdminOnlyMessage = "This item is the hot water heater's switch, and only an admin can change or remove it."

// callerIsAdmin reports whether the request may do what only an admin may. A
// session's role is set by the auth middleware; with no role on the request the
// boat has auth switched off, so everyone is trusted as the routes already do.
func callerIsAdmin(c echo.Context, settingsPath string) bool {
	if role, ok := c.Get("hc_session_role").(string); ok {
		return role == roleAdmin
	}
	return resolveAuthMode(settingsPath) == authModeNone
}

// heaterItemRefusalForDelete refuses deleting the heater's item unless the
// caller is an admin. It reads only the heater's id from the settings.
func heaterItemRefusalForDelete(c echo.Context, settingsPath, itemID string) *heaterSaveRefusal {
	if callerIsAdmin(c, settingsPath) {
		return nil
	}
	settings, err := readSettings(settingsPath)
	if err != nil {
		log.Printf("hot water: %v", err)
		return &heaterSaveRefusal{http.StatusInternalServerError, "The settings can't be read, so Helmcentral can't tell whether this item is the hot water heater's switch. See Settings > Logs."}
	}
	if heaterRolesFromRaw(settings).HotWaterHeater == itemID {
		return &heaterSaveRefusal{http.StatusForbidden, heaterAdminOnlyMessage}
	}
	return nil
}

// heaterProposalRefusal refuses applying a pending Mate changeset that deletes
// the heater's item, unless the caller is an admin. A proposal that can't be
// read is left for the apply to report.
func heaterProposalRefusal(c echo.Context, settingsPath string, assistant *assistantStore, id string) *heaterSaveRefusal {
	if assistant == nil || callerIsAdmin(c, settingsPath) {
		return nil
	}
	p, err := assistant.GetProposal(id)
	if err != nil || p.Status != assistantProposalPending {
		return nil
	}
	for _, op := range p.Ops {
		if op.Type == recordTypeEquipment && op.Action == changeDelete && op.ID != "" {
			if refusal := heaterItemRefusalForDelete(c, settingsPath, op.ID); refusal != nil {
				return refusal
			}
		}
	}
	return nil
}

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
//
// Changing the heater is admin only, so a change to the heater item's source
// from a session that isn't an admin is refused with a 403 before SignalK is
// asked anything.
func heaterItemSaveCheck(settingsPath string, admin bool, changes []itemSourceChange) *heaterSaveRefusal {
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
		if !admin {
			return &heaterSaveRefusal{http.StatusForbidden, heaterAdminOnlyMessage}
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

// heaterPumpKindMessage is why the heater's item can't become a pump.
const heaterPumpKindMessage = "This item is the hot water heater's switch, so it can't become a pump: the hot water rules would keep switching it. Choose another item for the heater under Settings > Hot water first."

// heaterKindSaveCheck refuses a save, from anyone, that would make the item
// the hot water role points at a generator item or a pump. A generator item
// adds a generator source, or its profile becomes the generator kind: the GX
// generator service drives a generator's relay and Helmcentral never writes it,
// so a heater left on could then never be switched off. A pump's profile kind
// is pump: the hot water rules would keep switching it with no time limit, and
// the pump controller leaves it out. kind is the kind of the profile the saved
// item will have; storedKind is the kind it has now. An item already a pump was
// not made one by this save, so only a change to pump is refused. An item that
// is not the heater is never judged.
func heaterKindSaveCheck(settingsPath, id string, item equipmentItem, kind, storedKind string) *heaterSaveRefusal {
	generator := isGeneratorItem(kind, strings.TrimSpace(sourceOf(item, sourceGenerator)) != "")
	becomesPump := kind == profileKindPump && storedKind != profileKindPump
	if !generator && !becomesPump {
		return nil
	}
	settings, err := readSettings(settingsPath)
	if err != nil {
		log.Printf("hot water: %v", err)
		return &heaterSaveRefusal{http.StatusInternalServerError, "The settings can't be read, so Helmcentral can't tell whether this item is the hot water heater's switch. See Settings > Logs."}
	}
	if heaterRolesFromRaw(settings).HotWaterHeater != id {
		return nil
	}
	if !generator {
		return &heaterSaveRefusal{http.StatusBadRequest, heaterPumpKindMessage}
	}
	return &heaterSaveRefusal{http.StatusBadRequest, "This item is the hot water heater's switch, so it can't become a generator: the GX generator service drives a generator's relay and Helmcentral never switches it. Choose another item for the heater under Settings > Hot water first."}
}

// heaterProfileKindRefusal refuses editing a profile into the pump or generator
// kind while the hot water heater's item uses it: that would do to the heater's
// item what heaterKindSaveCheck refuses, without any save of the item. It
// judges only a change of kind: storedKind is the kind the profile has now.
func heaterProfileKindRefusal(q sqlQueryer, settingsPath string, updated engineProfile, storedKind string) *heaterSaveRefusal {
	if updated.Kind == storedKind || (updated.Kind != profileKindPump && updated.Kind != profileKindGenerator) {
		return nil
	}
	settings, err := readSettings(settingsPath)
	if err != nil {
		log.Printf("hot water: %v", err)
		return &heaterSaveRefusal{http.StatusInternalServerError, "The settings can't be read, so Helmcentral can't tell whether this profile is the hot water heater's. See Settings > Logs."}
	}
	heater := heaterRolesFromRaw(settings).HotWaterHeater
	if heater == "" {
		return nil
	}
	items, err := itemsUsingProfileTx(q, updated.ID)
	if err != nil {
		log.Printf("hot water: %v", err)
		return &heaterSaveRefusal{http.StatusInternalServerError, "The items using this profile can't be read, so Helmcentral can't tell whether it is the hot water heater's. See Settings > Logs."}
	}
	for _, it := range items {
		if it.EquipmentID != heater {
			continue
		}
		if updated.Kind == profileKindGenerator {
			return &heaterSaveRefusal{http.StatusBadRequest, "The hot water heater's item uses this profile, so it can't become a generator profile: the GX generator service drives a generator's relay and Helmcentral never switches it. Choose another item for the heater under Settings > Hot water first."}
		}
		return &heaterSaveRefusal{http.StatusBadRequest, "The hot water heater's item uses this profile, so it can't become a pump profile: the hot water rules would keep switching it. Choose another item for the heater under Settings > Hot water first."}
	}
	return nil
}
