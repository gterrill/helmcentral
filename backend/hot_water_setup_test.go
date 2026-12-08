package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

// The heater's switch item, its solar chargers and its timings are one form,
// saved by one endpoint (ADR 0309, ADR 0311). These tests pin that the whole
// body is checked before anything is written, and that a later save of the
// Roles page cannot undo it.

type hwSetupRig struct {
	t            *testing.T
	settingsPath string
	rig          *hwRig
	relayChecks  []string
	relayAnswer  func(path string) (bool, error)
}

func newHWSetupRig(t *testing.T) *hwSetupRig {
	t.Helper()
	withTestDocumentStore(t)
	invalidateSourceItems()
	s := &hwSetupRig{t: t, rig: newHWRig(t)}
	s.settingsPath = writeTestSettings(t, "127.0.0.1", 3000)
	t.Setenv("SETTINGS_FILE", s.settingsPath)
	prev := globalHotWater
	globalHotWater = s.rig.c
	t.Cleanup(func() { globalHotWater = prev })
	s.relayAnswer = func(string) (bool, error) { return true, nil }
	prevCheck := hotWaterRelayCheck
	hotWaterRelayCheck = func(path string) (bool, error) {
		s.relayChecks = append(s.relayChecks, path)
		return s.relayAnswer(path)
	}
	t.Cleanup(func() { hotWaterRelayCheck = prevCheck })
	return s
}

// seedRoles stores roles in settings.yaml the way the Roles page does.
func (s *hwSetupRig) seedRoles(r vesselRoles) {
	s.t.Helper()
	settingsWriteMu.Lock()
	defer settingsWriteMu.Unlock()
	settings, err := readSettings(s.settingsPath)
	if err != nil {
		s.t.Fatal(err)
	}
	block, err := rolesBlockMap(r)
	if err != nil {
		s.t.Fatal(err)
	}
	settings["roles"] = block
	if err := writeSettings(s.settingsPath, settings); err != nil {
		s.t.Fatal(err)
	}
}

func (s *hwSetupRig) roles() vesselRoles {
	s.t.Helper()
	r, err := loadVesselRoles(s.settingsPath)
	if err != nil {
		s.t.Fatal(err)
	}
	return r
}

func (s *hwSetupRig) call(h echo.HandlerFunc, method, body string) (int, map[string]any) {
	s.t.Helper()
	e := echo.New()
	req := httptest.NewRequest(method, "/api/hot-water/setup", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	if err := h(e.NewContext(req, rec)); err != nil {
		s.t.Fatal(err)
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (s *hwSetupRig) get() (int, map[string]any) {
	return s.call(getHotWaterSetupHandler, http.MethodGet, "")
}

func (s *hwSetupRig) put(body string) (int, map[string]any) {
	return s.call(putHotWaterSetupHandler, http.MethodPut, body)
}

func TestHotWaterSetupGetHoldsEverythingAboutTheHeater(t *testing.T) {
	s := newHWSetupRig(t)
	code, out := s.get()
	if code != 200 || out["hot_water_heater"] != "" || out["morning_time"] != "07:00" || out["floor_percent"] != float64(50) {
		t.Fatalf("defaults: %d %+v", code, out)
	}
	if list, ok := out["solar_items_to_watch"].([]any); !ok || len(list) != 0 {
		t.Fatalf("no chargers must be an empty list, not null: %#v", out["solar_items_to_watch"])
	}

	item := s.heaterItem(hwSwitchSource)
	roof := s.solarItem("Roof MPPT", "electrical.solar.288")
	s.seedRoles(vesselRoles{HotWaterHeater: item.ID, SolarItemsToWatch: []string{roof.ID}})
	code, out = s.get()
	if code != 200 || out["hot_water_heater"] != item.ID {
		t.Fatalf("saved heater: %d %+v", code, out)
	}
	if list, _ := out["solar_items_to_watch"].([]any); len(list) != 1 || list[0] != roof.ID {
		t.Fatalf("saved chargers: %#v", out["solar_items_to_watch"])
	}
}

func TestHotWaterSetupPutWritesRolesAndTimingsAndKeepsOtherRoles(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.heaterItem(hwSwitchSource)
	s.seedRoles(vesselRoles{HouseBank: "bank-3", GeneratorACInstance: "1"})
	roof := s.solarItem("Roof MPPT", "electrical.solar.288")
	arch := s.solarItem("Arch MPPT", "electrical.solar.289")

	code, out := s.put(`{"hot_water_heater":"` + item.ID + `","solar_items_to_watch":["` + roof.ID + `","` + arch.ID + `"],"floor_percent":40,"morning_time":"06:30"}`)
	if code != 200 || out["hot_water_heater"] != item.ID || out["floor_percent"] != float64(40) || out["manual_run_minutes"] != float64(60) {
		t.Fatalf("save: %d %+v", code, out)
	}
	r := s.roles()
	if r.HotWaterHeater != item.ID || len(r.SolarItemsToWatch) != 2 {
		t.Fatalf("roles not written: %+v", r)
	}
	if r.HouseBank != "bank-3" || r.GeneratorACInstance != "1" {
		t.Fatalf("a setup save must leave the other roles alone: %+v", r)
	}
	if s.rig.c.cfg.FloorPct != 40 || s.rig.c.cfg.MorningMinutes != 6*60+30 {
		t.Fatalf("saved timings reach the rules: %+v", s.rig.c.cfg)
	}
	if len(s.relayChecks) != 1 || s.relayChecks[0] != hwTestRelay {
		t.Fatalf("a new switch is checked once: %v", s.relayChecks)
	}
}

func TestHotWaterSetupBadTimingWritesNoHeater(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.heaterItem(hwSwitchSource)
	roof := s.solarItem("Roof MPPT", "electrical.solar.288")
	code, out := s.put(`{"hot_water_heater":"` + item.ID + `","solar_items_to_watch":["` + roof.ID + `"],"morning_time":"25:00"}`)
	if code != 400 || out["field"] != "morning_time" {
		t.Fatalf("bad timing: %d %+v", code, out)
	}
	if r := s.roles(); r.HotWaterHeater != "" || len(r.SolarItemsToWatch) != 0 {
		t.Fatalf("a refused save wrote roles: %+v", r)
	}
	if len(s.relayChecks) != 0 {
		t.Fatalf("the switch is not asked about when the timings are already wrong: %v", s.relayChecks)
	}
}

func TestHotWaterSetupBadSwitchWritesNoTimings(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.heaterItem(hwSwitchSource)
	s.relayAnswer = func(string) (bool, error) { return false, nil }
	code, out := s.put(`{"hot_water_heater":"` + item.ID + `","floor_percent":40}`)
	if code != 400 || out["field"] != "hot_water_heater" || !strings.Contains(out["error"].(string), "doesn't accept commands") {
		t.Fatalf("switch that takes no commands: %d %+v", code, out)
	}
	if s.rig.c.cfg.FloorPct == 40 {
		t.Fatalf("a refused save changed the timings")
	}
	if _, out := s.get(); out["floor_percent"] != float64(50) || out["hot_water_heater"] != "" {
		t.Fatalf("nothing may be stored: %+v", out)
	}

	s.relayAnswer = func(string) (bool, error) { return false, errors.New("SignalK is not answering") }
	code, out = s.put(`{"hot_water_heater":"` + item.ID + `"}`)
	if code != http.StatusBadGateway || out["field"] != "hot_water_heater" || !strings.Contains(out["error"].(string), "Couldn't check that switch") {
		t.Fatalf("unreachable SignalK: %d %+v", code, out)
	}
}

func TestHotWaterSetupRefusesWhatRolesRefused(t *testing.T) {
	s := newHWSetupRig(t)
	bank, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "House bank", Sources: oneSource("electrical.batteries.1")})
	if err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	for name, body := range map[string]string{
		"not a switch": `{"hot_water_heater":"` + bank.ID + `"}`,
		"no such item": `{"hot_water_heater":"gone"}`,
		"none":         `{"hot_water_heater":"none"}`,
		"bad solar":    `{"solar_items_to_watch":["` + bank.ID + `"]}`,
		"too many":     `{"solar_items_to_watch":["1","2","3","4","5","6","7","8","9","10","11","12","13"]}`,
	} {
		code, out := s.put(body)
		field, _ := out["field"].(string)
		if code != 400 || (field != "hot_water_heater" && field != "solar_items_to_watch") {
			t.Errorf("%s: %d %+v", name, code, out)
		}
	}
	if code, _ := s.put(`{"bogus":1}`); code != 400 {
		t.Errorf("unknown field: %d", code)
	}
	if code, _ := s.put(`{"hot_water_relay":"` + hwTestRelay + `"}`); code != 400 {
		t.Errorf("the old relay field is not a field any more: %d", code)
	}
	if len(s.relayChecks) != 0 {
		t.Errorf("a refused item is refused before SignalK is asked: %v", s.relayChecks)
	}
}

func TestHotWaterSetupClearsTheHeater(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.heaterItem(hwSwitchSource)
	roof := s.solarItem("Roof MPPT", "electrical.solar.288")
	s.seedRoles(vesselRoles{HotWaterHeater: item.ID, SolarItemsToWatch: []string{roof.ID}})
	code, _ := s.put(`{"hot_water_heater":"","solar_items_to_watch":[]}`)
	if code != 200 {
		t.Fatalf("clear: %d", code)
	}
	if r := s.roles(); r.HotWaterHeater != "" || len(r.SolarItemsToWatch) != 0 {
		t.Fatalf("not cleared: %+v", r)
	}
}

func TestHotWaterSetupRolesWriteFailingRestoresTheTimings(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("a read-only file doesn't stop root")
	}
	s := newHWSetupRig(t)
	item := s.heaterItem(hwSwitchSource)
	s.seedRoles(vesselRoles{HouseBank: "bank-3"})
	if err := os.Chmod(s.settingsPath, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(s.settingsPath, 0o644) })

	code, out := s.put(`{"hot_water_heater":"` + item.ID + `","floor_percent":40}`)
	if code != http.StatusInternalServerError {
		t.Fatalf("a settings file that can't be written: %d %+v", code, out)
	}
	if s.rig.c.cfg.FloorPct != 50 {
		t.Fatalf("the rules kept the new timings after the save failed: %+v", s.rig.c.cfg)
	}
	saved, err := s.rig.c.store.loadSettings()
	if err != nil || saved.FloorPercent != 50 {
		t.Fatalf("the stored timings were not put back: %+v %v", saved, err)
	}
	if r := s.roles(); r.HotWaterHeater != "" {
		t.Fatalf("roles written despite the failure: %+v", r)
	}
}

// breakRoles stores a roles block that doesn't decode (house_bank is a list)
// but still holds the heater's two fields.
func (s *hwSetupRig) breakRoles(heater string) {
	s.t.Helper()
	settingsWriteMu.Lock()
	defer settingsWriteMu.Unlock()
	settings, err := readSettings(s.settingsPath)
	if err != nil {
		s.t.Fatal(err)
	}
	settings["roles"] = map[string]any{
		"house_bank":           []any{1, 2},
		"hot_water_heater":     heater,
		"solar_items_to_watch": []any{"item-288"},
	}
	if err := writeSettings(s.settingsPath, settings); err != nil {
		s.t.Fatal(err)
	}
}

func TestSettingsPostKeepsTheHeatersRolesWhenTheBlockWontParse(t *testing.T) {
	s := newHWSetupRig(t)
	withTempAlarmRules(t)
	item := s.heaterItem(hwSwitchSource)
	s.breakRoles(item.ID)
	if _, err := loadVesselRoles(s.settingsPath); err == nil {
		t.Fatal("the fixture's roles block should not parse")
	}
	code, body := postSettings(t, s.settingsPath, func(p *settingsPayload) {
		p.Roles = &vesselRoles{HotWaterHeater: "other-item"}
	})
	if code != http.StatusOK {
		t.Fatalf("settings save: %d %+v", code, body)
	}
	r := s.roles()
	if r.HotWaterHeater != item.ID || len(r.SolarItemsToWatch) != 1 || r.SolarItemsToWatch[0] != "item-288" {
		t.Fatalf("a Roles save over an unreadable block blanked the heater's roles: %+v", r)
	}
}

func TestSettingsPostOverAnUnreadableBlockIsNotRefusedForAHeaterItWontShow(t *testing.T) {
	s := newHWSetupRig(t)
	withTempAlarmRules(t)
	s.breakRoles("deleted-item-id")
	code, body := postSettings(t, s.settingsPath, func(p *settingsPayload) {
		p.Roles = &vesselRoles{}
	})
	if code != http.StatusOK {
		t.Fatalf("a Roles save was refused over a field the page doesn't show: %d %+v", code, body)
	}
	if code, out := s.get(); code != http.StatusOK {
		t.Fatalf("the setup page still can't be read after the repair: %d %+v", code, out)
	}
}

func TestHotWaterSetupWithAnUnreadableRolesBlock(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.heaterItem(hwSwitchSource2)
	s.breakRoles("")

	code, out := s.get()
	msg, _ := out["error"].(string)
	if code != http.StatusInternalServerError || !strings.Contains(msg, "roles") || !strings.Contains(msg, "can't be read") {
		t.Fatalf("GET must say the roles are what's wrong: %d %+v", code, out)
	}

	// A save treats the block as nothing saved, as the Roles save does, so the
	// heater can still be chosen.
	code, out = s.put(`{"hot_water_heater":"` + item.ID + `"}`)
	if code != 200 || out["hot_water_heater"] != item.ID {
		t.Fatalf("PUT over an unreadable block: %d %+v", code, out)
	}
	if r := s.roles(); r.HotWaterHeater != item.ID {
		t.Fatalf("heater not written: %+v", r)
	}
}

func TestSettingsPostKeepsTheHeatersRolesWhateverArrives(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.heaterItem(hwSwitchSource)
	s.seedRoles(vesselRoles{HotWaterHeater: item.ID, SolarItemsToWatch: []string{"item-288"}, HouseBank: "bank-3"})
	withTempAlarmRules(t)

	// A Roles save from a page that still holds the heater's old values (or none).
	// The house bank is unchanged, so it needs no item behind it.
	code, body := postSettings(t, s.settingsPath, func(p *settingsPayload) {
		p.Roles = &vesselRoles{HouseBank: "bank-3", HotWaterHeater: "other-item", SolarItemsToWatch: []string{"item-300"}}
	})
	if code != http.StatusOK {
		t.Fatalf("settings save: %d %+v", code, body)
	}
	r := s.roles()
	if r.HotWaterHeater != item.ID || len(r.SolarItemsToWatch) != 1 || r.SolarItemsToWatch[0] != "item-288" {
		t.Fatalf("a settings save overwrote the heater's roles: %+v", r)
	}
	if len(s.relayChecks) != 0 {
		t.Fatalf("a settings save no longer asks SignalK about the switch: %v", s.relayChecks)
	}

	// An empty roles block, as an old page sends, clears nothing of the heater's.
	if code, body := postSettings(t, s.settingsPath, func(p *settingsPayload) { p.Roles = &vesselRoles{} }); code != http.StatusOK {
		t.Fatalf("empty roles save: %d %+v", code, body)
	}
	if r := s.roles(); r.HotWaterHeater != item.ID || len(r.SolarItemsToWatch) != 1 {
		t.Fatalf("an empty roles block cleared the heater's roles: %+v", r)
	}
}

func TestHotWaterRoutes_OnlyAdminChangesTheSetup(t *testing.T) {
	setupAuthMiddlewareTest(t, "signalk")
	sessions := newTestSessionStore(t)
	routes := hotWaterRoutes()
	for i := range routes {
		routes[i].Handler = noopOKHandler
	}
	e := echo.New()
	registerAPIRoutes(e, sessions, routes)
	cases := []struct {
		method, role string
		want         int
	}{
		{http.MethodPut, roleReadwrite, http.StatusForbidden},
		{http.MethodPut, roleReadonly, http.StatusForbidden},
		{http.MethodPut, roleAdmin, http.StatusOK},
		{http.MethodGet, roleReadonly, http.StatusOK},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, "/api/hot-water/setup", nil)
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: mustSessionToken(t, sessions, tc.role)})
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("%s as %s: got %d, want %d", tc.method, tc.role, rec.Code, tc.want)
		}
	}
}
