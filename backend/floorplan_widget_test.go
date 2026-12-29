package main

import (
	"encoding/json"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func equipmentReading(id, suffix string) floorplanReading {
	return floorplanReading{Kind: floorplanReadingEquipment, EquipmentID: id, Suffix: suffix}
}

func builtinReading(name string) floorplanReading {
	return floorplanReading{Kind: floorplanReadingBuiltin, Builtin: name}
}

func TestFloorplanWidgetValidation(t *testing.T) {
	pinned := func(p floorplanPin) floorplanReading {
		r := builtinReading("depth")
		r.Pin = &p
		return r
	}
	good := floorplanPin{X: 0, Y: 1, LabelY: -0.15, Side: "left", Plan: "p"}
	many := func(n int) []floorplanReading {
		var out []floorplanReading
		for i := 0; i < n; i++ {
			out = append(out, equipmentReading("item", "s"+strconv.Itoa(i)))
		}
		return out
	}
	withPin := func(change func(p *floorplanPin)) floorplanReading {
		p := good
		change(&p)
		return pinned(p)
	}
	label := func(n int) floorplanReading {
		r := builtinReading("depth")
		r.Label = strings.Repeat("l", n)
		return r
	}
	cases := []struct {
		name     string
		readings []floorplanReading
		ok       bool
	}{
		{"none", nil, true},
		{"all builtins", []floorplanReading{builtinReading("house-bank"), builtinReading("dc-load"), builtinReading("solar"),
			builtinReading("true-wind"), builtinReading("pressure"), builtinReading("depth"), builtinReading("anchor")}, true},
		{"24", many(24), true},
		{"25", many(25), false},
		{"pin at the edges", []floorplanReading{pinned(good)}, true},
		{"pin label below", []floorplanReading{withPin(func(p *floorplanPin) { p.LabelY = 1.15; p.Side = "right" })}, true},
		{"x low", []floorplanReading{withPin(func(p *floorplanPin) { p.X = -0.01 })}, false},
		{"x high", []floorplanReading{withPin(func(p *floorplanPin) { p.X = 1.01 })}, false},
		{"y high", []floorplanReading{withPin(func(p *floorplanPin) { p.Y = 1.01 })}, false},
		{"label_y low", []floorplanReading{withPin(func(p *floorplanPin) { p.LabelY = -0.16 })}, false},
		{"label_y high", []floorplanReading{withPin(func(p *floorplanPin) { p.LabelY = 1.16 })}, false},
		{"no side", []floorplanReading{withPin(func(p *floorplanPin) { p.Side = "" })}, false},
		{"odd side", []floorplanReading{withPin(func(p *floorplanPin) { p.Side = "up" })}, false},
		{"x NaN", []floorplanReading{withPin(func(p *floorplanPin) { p.X = math.NaN() })}, false},
		{"y Inf", []floorplanReading{withPin(func(p *floorplanPin) { p.Y = math.Inf(1) })}, false},
		{"label_y NaN", []floorplanReading{withPin(func(p *floorplanPin) { p.LabelY = math.NaN() })}, false},
		{"builtin twice", []floorplanReading{builtinReading("depth"), builtinReading("depth")}, false},
		{"unknown builtin", []floorplanReading{builtinReading("fuel")}, false},
		{"unknown kind", []floorplanReading{{Kind: "path"}}, false},
		{"builtin with an item", []floorplanReading{{Kind: floorplanReadingBuiltin, Builtin: "depth", EquipmentID: "x"}}, false},
		{"equipment with a builtin", []floorplanReading{{Kind: floorplanReadingEquipment, EquipmentID: "x", Suffix: "a", Builtin: "depth"}}, false},
		{"equipment without item", []floorplanReading{equipmentReading("", "a")}, false},
		{"equipment without suffix", []floorplanReading{equipmentReading("x", "")}, false},
		{"bad suffix", []floorplanReading{equipmentReading("x", ".a")}, false},
		{"long item id", []floorplanReading{equipmentReading(strings.Repeat("x", 65), "a")}, false},
		{"label 48", []floorplanReading{label(48)}, true},
		{"label 49", []floorplanReading{label(49)}, false},
	}
	for _, tc := range cases {
		msg := validateDashboardWidgets([]dashboardLayoutItem{floorplanWidget("p", tc.readings...)}, "")
		if (msg == "") != tc.ok {
			t.Errorf("%s: %q", tc.name, msg)
		}
	}
	bad := floorplanWidget("")
	bad.ID = "floorplan:x"
	if validateDashboardWidgets([]dashboardLayoutItem{bad}, "") == "" {
		t.Error("short token accepted")
	}
	if validateDashboardWidgets([]dashboardLayoutItem{{ID: "floorplan:aaaa1111", W: 1, H: 1}}, "") == "" {
		t.Error("missing config accepted")
	}
	if validateDashboardWidgets([]dashboardLayoutItem{floorplanWidget(strings.Repeat("p", 65))}, "") == "" {
		t.Error("long plan id accepted")
	}
}

func TestFloorplanSecuritySwitchSurvivesSaveAndReload(t *testing.T) {
	floorplanTest(t)
	// Sent as JSON, as the dashboard sends it: a field the struct lacks is dropped.
	save := func(name, config string) string {
		t.Helper()
		var widget map[string]any
		body := `{"id":"floorplan:aaaa1111","w":6,"h":6,"floorplan":` + config + `}`
		if err := json.Unmarshal([]byte(body), &widget); err != nil {
			t.Fatal(err)
		}
		c, rec := newDashboardPagesRequest(t, http.MethodPost, "/api/dashboard-pages",
			map[string]any{"name": name, "widgets": []any{widget}})
		if err := createDashboardPageHandler(c); err != nil || rec.Code != http.StatusCreated {
			t.Fatalf("%s: %v %d %s", name, err, rec.Code, rec.Body.String())
		}
		var out struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.ID
	}
	on := save("On", `{"plan_id":"","readings":[],"security_switch":true}`)
	without := save("Without", `{"plan_id":"","readings":[]}`)

	loadDashboardPagesForTest(t)

	for id, want := range map[string]bool{on: true, without: false} {
		dashboardPagesMu.Lock()
		page := dashboardPagesState[id]
		dashboardPagesMu.Unlock()
		if page == nil || len(page.Widgets) != 1 {
			t.Fatalf("%s: not reloaded: %+v", id, page)
		}
		raw, err := json.Marshal(page.Widgets[0].Floorplan)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(string(raw), `"security_switch":true`); got != want {
			t.Errorf("want %v, got %s", want, raw)
		}
	}
}

func TestFloorplanConfigOnlyOnItsOwnKind(t *testing.T) {
	config := &dashboardFloorplanConfig{}
	for _, id := range []string{"wind", "embed:aaaa1111", "gauge:aaaa1111", "gauge-group:aaaa1111", "lamps:aaaa1111", "cluster:aaaa1111", "poi-map:aaaa1111"} {
		msg := validateDashboardWidgets([]dashboardLayoutItem{{ID: id, W: 1, H: 1, Floorplan: config}}, "")
		if !strings.Contains(msg, "floorplan") && !strings.HasPrefix(msg, "only ") {
			t.Errorf("%s: %q", id, msg)
		}
	}
	others := []dashboardLayoutItem{
		{Embed: &dashboardEmbedConfig{}}, {Gauge: &dashboardGaugeConfig{}}, {GaugeGroup: &dashboardGaugeGroupConfig{}},
		{Lamps: &dashboardLampStripConfig{}}, {Cluster: &dashboardClusterConfig{}}, {PoiMap: &dashboardPoiMapConfig{}},
	}
	for i, w := range others {
		w.ID, w.W, w.H, w.Floorplan = "floorplan:aaaa1111", 1, 1, config
		if msg := validateDashboardWidgets([]dashboardLayoutItem{w}, ""); !strings.HasPrefix(msg, "only floorplan config") {
			t.Errorf("other %d: %q", i, msg)
		}
	}
}

// floorplanBoat is an engine with a profile, and a tank.
func floorplanBoat(t *testing.T) (engineID, tankID string) {
	t.Helper()
	floorplanTest(t)
	tankTest(t)
	withTempAlarmRules(t)
	useProfiles(t, engineProfileWithZones())
	engineID = newTileItem(t, "Port engine", "propulsion.port", "yanmar-4jh")
	tankID = newTankItem(t, "Fuel port", "tanks.fuel.0", 0, 0, false)
	invalidateEquipmentRefs()
	t.Cleanup(invalidateEquipmentRefs)
	return engineID, tankID
}

func TestFloorplanSaveRefusesAnUndescribedMeasure(t *testing.T) {
	engine, tank := floorplanBoat(t)
	for name, tc := range map[string]struct {
		reading floorplanReading
		want    int
	}{
		"profile gauge":     {equipmentReading(engine, "oilPressure"), http.StatusCreated},
		"tank level":        {equipmentReading(tank, "currentLevel"), http.StatusCreated},
		"deleted item":      {equipmentReading("gone", "anything"), http.StatusCreated},
		"no gauge":          {equipmentReading(engine, "temperature"), http.StatusBadRequest},
		"level of no tank":  {equipmentReading(engine, "currentLevel"), http.StatusBadRequest},
		"other tank figure": {equipmentReading(tank, "capacity"), http.StatusBadRequest},
	} {
		if code, _ := createFloorplanPage(t, name, floorplanWidget("", tc.reading)); code != tc.want {
			t.Errorf("%s: got %d, want %d", name, code, tc.want)
		}
	}
}

// A profile edited after the tile was saved must not stop the page saving.
func TestFloorplanSaveKeepsAReadingItsPageAlreadyHad(t *testing.T) {
	engine, _ := floorplanBoat(t)
	_, pageID := createFloorplanPage(t, "Engines", floorplanWidget("", equipmentReading(engine, "oilPressure")))
	useProfiles(t)
	if code, body := patchFloorplanPage(t, pageID, floorplanWidget("", equipmentReading(engine, "oilPressure"))); code != http.StatusOK {
		t.Fatalf("got %d %s", code, body)
	}
}

// "Duplicate to" creates a page from another's tiles, so a create keeps what
// some page already holds, and nothing else.
func TestFloorplanCreateCopiesAReadingAPageAlreadyHolds(t *testing.T) {
	engine, _ := floorplanBoat(t)
	if code, _ := createFloorplanPage(t, "Engines", floorplanWidget("", equipmentReading(engine, "oilPressure"))); code != http.StatusCreated {
		t.Fatalf("create: %d", code)
	}
	useProfiles(t)
	if code, _ := createFloorplanPage(t, "Copy", floorplanWidget("", equipmentReading(engine, "oilPressure"))); code != http.StatusCreated {
		t.Fatalf("copy: %d", code)
	}
	if code, _ := createFloorplanPage(t, "New", floorplanWidget("", equipmentReading(engine, "temperature"))); code != http.StatusBadRequest {
		t.Fatalf("a reading no page holds: %d", code)
	}
}

func TestFloorplanGaugeBoundPaths(t *testing.T) {
	engine, tank := floorplanBoat(t)
	pinned := equipmentReading(tank, "currentLevel")
	pinned.Pin = &floorplanPin{Side: "left"}
	withPages(t, floorplanWidget("", equipmentReading(engine, "oilPressure"), pinned,
		equipmentReading("gone", "x"), builtinReading("depth")))
	want := []string{"propulsion.port.oilPressure", "tanks.fuel.0.currentLevel"}
	if got := gaugeBoundPaths(); !slices.Equal(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestFloorplanDependants(t *testing.T) {
	engine, tank := floorplanBoat(t)
	withPages(t, floorplanWidget("", equipmentReading(engine, "oilPressure"), equipmentReading(tank, "currentLevel")))
	for _, id := range []string{engine, tank} {
		d, err := equipmentDependantsFor(id)
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Tiles) != 1 || d.Tiles[0].Title != "Floorplan" || d.Tiles[0].TileID != "floorplan:aaaa1111" {
			t.Fatalf("%s: %+v", id, d.Tiles)
		}
	}
	for group, id := range map[sourceGroup]string{sourceEngine: engine, sourceTank: tank} {
		d, err := equipmentDependantsForGroup(id, group)
		if err != nil || len(d.Tiles) != 1 {
			t.Fatalf("group %s: %v %+v", group, err, d.Tiles)
		}
	}
	d, err := equipmentDependantsForGroup(engine, sourceAC)
	if err != nil || len(d.Tiles) != 0 {
		t.Fatalf("group ac: %v %+v", err, d.Tiles)
	}
}

func TestFloorplanReadingRaisesTheGaugesZoneAlarmOnce(t *testing.T) {
	engine, tank := floorplanBoat(t)
	want := "zone:item:" + engine + ":oilPressure:0"
	withPages(t, floorplanWidget("", equipmentReading(engine, "oilPressure"), equipmentReading(tank, "currentLevel")))
	rules := zoneDerivedAlarmRules()
	if len(rules) != 1 || rules[0].ID != want || rules[0].ItemID != engine {
		t.Fatalf("alone: %+v", rules)
	}
	alone := rules[0]
	withPages(t, floorplanWidget("", equipmentReading(engine, "oilPressure")),
		gaugeGroupWidget("gauge-group:bbbb2222", &dashboardGaugeGroupConfig{EquipmentKind: "engine", EquipmentID: engine,
			Gauges: []dashboardGaugeConfig{{Suffix: "oilPressure", Display: "radial", Quantity: "pressure", Unit: "psi"}}}))
	rules = zoneDerivedAlarmRules()
	if len(rules) != 1 || rules[0].ID != want || rules[0].Label != alone.Label || rules[0].Value != alone.Value {
		t.Fatalf("with a gauge tile: %+v", rules)
	}
}
