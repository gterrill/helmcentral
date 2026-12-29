package main

import (
	"encoding/json"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func pinnedOn(plan string, r floorplanReading) floorplanReading {
	r.Pin = &floorplanPin{X: 0.5, Y: 0.5, LabelY: 0.5, Side: "left", Plan: plan}
	return r
}

func decodeFloorplan(t *testing.T, raw string) *dashboardFloorplanConfig {
	t.Helper()
	var c dashboardFloorplanConfig
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		t.Fatal(err)
	}
	return &c
}

// pinPlans is each reading's level, "-" for one in the column.
func pinPlans(c *dashboardFloorplanConfig) []string {
	var out []string
	for _, r := range c.Readings {
		if r.Pin == nil {
			out = append(out, "-")
		} else {
			out = append(out, r.Pin.Plan)
		}
	}
	return out
}

const testPinJSON = `"x":0.5,"y":0.5,"label_y":0.5,"side":"left"`

func TestFloorplanReadsBothForms(t *testing.T) {
	depth := `{"kind":"builtin","builtin":"depth","label":"","pin":{` + testPinJSON + `}}`
	solar := `{"kind":"builtin","builtin":"solar","label":"","pin":null}`
	onB := `{"kind":"builtin","builtin":"depth","label":"","pin":{` + testPinJSON + `,"plan":"b"}}`
	for name, tc := range map[string]struct {
		raw         string
		plans, pins []string
	}{
		"old":           {`{"plan_id":"a","readings":[` + depth + `,` + solar + `]}`, []string{"a"}, []string{"a", "-"}},
		"old, no plan":  {`{"plan_id":"","readings":[` + depth + `,` + solar + `]}`, nil, []string{"-", "-"}},
		"new":           {`{"plans":["a","b"],"readings":[` + onB + `]}`, []string{"a", "b"}, []string{"b"}},
		"both":          {`{"plan_id":"a","plans":["b","c"],"readings":[` + onB + `]}`, []string{"b", "c"}, []string{"b"}},
		"both, emptied": {`{"plan_id":"a","plans":[],"readings":[` + solar + `]}`, nil, []string{"-"}},
	} {
		c := decodeFloorplan(t, tc.raw)
		if !slices.Equal(c.Plans, tc.plans) || !slices.Equal(pinPlans(c), tc.pins) {
			t.Errorf("%s: plans %q, pins %q", name, c.Plans, pinPlans(c))
		}
	}
	for _, raw := range []string{`{"plan_id":5}`, `{"plans":"a"}`, `{"readings":{}}`, `[]`} {
		var c dashboardFloorplanConfig
		if json.Unmarshal([]byte(raw), &c) == nil {
			t.Errorf("%s accepted", raw)
		}
	}
}

// The web app reads the length of both lists, so neither is ever written null.
func TestFloorplanWritesEmptyListsNotNull(t *testing.T) {
	for _, raw := range []string{
		`{}`,
		`{"plans":null,"readings":[]}`,
		`{"plans":[],"readings":[]}`,
		`{"plan_id":"","readings":[]}`,
		`{"plan_id":"","readings":null}`,
	} {
		out, err := json.Marshal(decodeFloorplan(t, raw))
		if err != nil {
			t.Fatal(err)
		}
		if want := `{"plans":[],"readings":[]}`; string(out) != want {
			t.Errorf("%s written as %s", raw, out)
		}
	}
}

func TestFloorplanOldTileIsListedInTheNewForm(t *testing.T) {
	floorplanTest(t)
	file := `{"pages":[
		{"id":"p1","name":"Old","position":0,"widgets":[{"id":"floorplan:aaaa1111","w":6,"h":6,"floorplan":
			{"plan_id":"a","readings":[{"kind":"builtin","builtin":"depth","label":"","pin":{` + testPinJSON + `}}]}}]},
		{"id":"p2","name":"Old, no plan","position":1,"widgets":[{"id":"floorplan:bbbb2222","w":6,"h":6,"floorplan":
			{"plan_id":"","readings":[]}}]}
	]}`
	if err := os.WriteFile(dashboardPagesFilePath(), []byte(file), 0o644); err != nil {
		t.Fatal(err)
	}
	loadDashboardPagesForTest(t)
	c, rec := newDashboardPagesRequest(t, http.MethodGet, "/api/dashboard-pages", nil)
	if err := listDashboardPagesHandler(c); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("list: %v %d %s", err, rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{`"plans":["a"]`, `"plan":"a"`, `"plans":[]`} {
		if !strings.Contains(body, want) {
			t.Errorf("no %s in %s", want, body)
		}
	}
	if strings.Contains(body, "plan_id") {
		t.Errorf("old form returned: %s", body)
	}
}

func TestFloorplanPagesFileWithUnlistedPinPlansStillLoads(t *testing.T) {
	floorplanTest(t)
	file := `{"pages":[
		{"id":"p1","name":"Levels","position":0,"widgets":[{"id":"floorplan:aaaa1111","w":6,"h":6,"floorplan":
			{"plans":["a","b"],"readings":[{"kind":"builtin","builtin":"depth","label":"","pin":{` + testPinJSON + `,"plan":"zz"}},
			{"kind":"builtin","builtin":"solar","label":"","pin":{` + testPinJSON + `}}]}}]},
		{"id":"p2","name":"Old, no plan","position":1,"widgets":[{"id":"floorplan:bbbb2222","w":6,"h":6,"floorplan":
			{"plan_id":"","readings":[{"kind":"builtin","builtin":"depth","label":"","pin":{` + testPinJSON + `}}]}}]},
		{"id":"p3","name":"Other","position":2,"widgets":[{"id":"wind","x":0,"y":0,"w":2,"h":2}]}
	]}`
	if err := os.WriteFile(dashboardPagesFilePath(), []byte(file), 0o644); err != nil {
		t.Fatal(err)
	}
	loadDashboardPagesForTest(t)
	dashboardPagesMu.RLock()
	defer dashboardPagesMu.RUnlock()
	if dashboardPagesLoadErr != nil {
		t.Fatal(dashboardPagesLoadErr)
	}
	if len(dashboardPagesState) != 3 || len(dashboardPagesState["p3"].Widgets) != 1 {
		t.Fatalf("pages: %+v", dashboardPagesState)
	}
	if got := dashboardPagesState["p1"].Widgets[0].Floorplan; !slices.Equal(pinPlans(got), []string{"zz", ""}) {
		t.Fatalf("pins: %q", pinPlans(got))
	}
}

func TestFloorplanTwoLevelsSurviveSaveAndReload(t *testing.T) {
	floorplanTest(t)
	top, bottom := mustUploadPlan(t), mustUploadPlan(t)
	code, pageID := createFloorplanPage(t, "Levels", levelsWidget([]string{top, bottom},
		pinnedOn(bottom, builtinReading("depth")), pinnedOn(top, builtinReading("solar")), builtinReading("anchor")))
	if code != http.StatusCreated {
		t.Fatalf("create: %d", code)
	}
	loadDashboardPagesForTest(t)
	dashboardPagesMu.RLock()
	defer dashboardPagesMu.RUnlock()
	c := dashboardPagesState[pageID].Widgets[0].Floorplan
	if !slices.Equal(c.Plans, []string{top, bottom}) || !slices.Equal(pinPlans(c), []string{bottom, top, "-"}) {
		t.Fatalf("plans %q, pins %q", c.Plans, pinPlans(c))
	}
}

func TestFloorplanLevelValidation(t *testing.T) {
	// readings makes n equipment readings pinned on plan, or in the column.
	readings := func(plan string, n int) []floorplanReading {
		var out []floorplanReading
		for i := range n {
			r := equipmentReading("item", plan+"s"+strconv.Itoa(i))
			if plan != "" {
				r = pinnedOn(plan, r)
			}
			out = append(out, r)
		}
		return out
	}
	plans := []string{"a", "b"}
	for name, tc := range map[string]struct {
		plans    []string
		readings []floorplanReading
		want     string // "" is accepted
	}{
		"6 plans":               {[]string{"a", "b", "c", "d", "e", "f"}, nil, ""},
		"7th plan":              {[]string{"a", "b", "c", "d", "e", "f", "g"}, nil, "at most 6"},
		"duplicate":             {[]string{"a", "a"}, nil, "twice"},
		"empty id":              {[]string{"a", ""}, nil, "plan id"},
		"long id":               {[]string{"a", strings.Repeat("p", 65)}, nil, "plan id"},
		"pin with no plan":      {plans, []floorplanReading{pinnedOn("", builtinReading("depth"))}, "tile lists"},
		"unlisted plan":         {plans, []floorplanReading{pinnedOn("c", builtinReading("depth"))}, "tile lists"},
		"pin, no plans":         {nil, []floorplanReading{pinnedOn("a", builtinReading("depth"))}, "tile lists"},
		"24 everywhere":         {plans, slices.Concat(readings("a", 24), readings("b", 24), readings("", 24)), ""},
		"25 on a level":         {plans, readings("b", 25), "pinned readings a level"},
		"25 in the column":      {plans, slices.Concat(readings("a", 1), readings("", 25)), "in the column"},
		"builtin on two levels": {plans, []floorplanReading{pinnedOn("a", builtinReading("depth")), pinnedOn("b", builtinReading("depth"))}, "builtin twice"},
		"measure on two levels": {plans, []floorplanReading{pinnedOn("a", equipmentReading("i", "s")), pinnedOn("b", equipmentReading("i", "s"))}, ""},
	} {
		msg := validateDashboardWidgets([]dashboardLayoutItem{levelsWidget(tc.plans, tc.readings...)}, "")
		if (tc.want == "") != (msg == "") || !strings.Contains(msg, tc.want) {
			t.Errorf("%s: %q, want %q", name, msg, tc.want)
		}
	}
}

func TestFloorplanMissingPlansAreJudgedOneByOne(t *testing.T) {
	floorplanTest(t)
	first, second := mustUploadPlan(t), mustUploadPlan(t)
	_, pageID := createFloorplanPage(t, "Has them", levelsWidget([]string{first, second}))
	// Both go missing from disk; a third is uploaded after.
	resetFloorplans()
	t.Setenv("FLOORPLANS_DIR", t.TempDir())
	loadFloorplans()
	third := mustUploadPlan(t)

	if code, body := patchFloorplanPage(t, pageID, levelsWidget([]string{third, second, first})); code != http.StatusOK {
		t.Fatalf("held and existing: %d %s", code, body)
	}
	if code, body := patchFloorplanPage(t, pageID, levelsWidget([]string{second, "never-was"})); code != http.StatusBadRequest ||
		!strings.Contains(body, "never-was") {
		t.Fatalf("held and unknown: %d %s", code, body)
	}
	if code, _ := createFloorplanPage(t, "Copy", levelsWidget([]string{first, second})); code != http.StatusCreated {
		t.Fatalf("copy: %d", code)
	}
}

func TestFloorplanDeleteRefusedForASecondLevel(t *testing.T) {
	floorplanTest(t)
	top, bottom := mustUploadPlan(t), mustUploadPlan(t)
	if code, _ := createFloorplanPage(t, "Saloon wall", levelsWidget([]string{top, bottom})); code != http.StatusCreated {
		t.Fatalf("create: %d", code)
	}
	code, out := deletePlan(t, bottom, "")
	if code != http.StatusConflict || !strings.Contains(out["error"].(string), "Saloon wall") {
		t.Fatalf("got %d %v", code, out)
	}
}

func TestFloorplanLightsOfEveryLevelAreBound(t *testing.T) {
	floorplanTest(t)
	top, bottom := lightsPlan(t, "one", "shared"), lightsPlan(t, "two", "shared")
	withPages(t, levelsWidget([]string{top, bottom}))
	// Sorted before comparing, so a path listed twice still shows.
	got := gaugeBoundPaths()
	slices.Sort(got)
	if want := lightBound("one", "shared", "two"); !slices.Equal(got, want) {
		t.Fatalf("bound %v, want %v", got, want)
	}
}

// Removing a level moves its readings to the column; their alarms keep their ids.
func TestFloorplanZoneAlarmIDsSurviveARemovedLevel(t *testing.T) {
	engine, tank := floorplanBoat(t)
	level := equipmentReading(tank, "currentLevel")
	pressure := equipmentReading(engine, "oilPressure")
	ids := func(w dashboardLayoutItem) []string {
		withPages(t, w)
		var out []string
		for _, r := range zoneDerivedAlarmRules() {
			out = append(out, r.ID)
		}
		return out
	}
	before := ids(levelsWidget([]string{"a", "b"}, pinnedOn("a", level), pinnedOn("b", pressure)))
	after := ids(levelsWidget([]string{"a"}, pinnedOn("a", level), pressure))
	if len(before) != 1 || !slices.Equal(before, after) {
		t.Fatalf("before %v, after %v", before, after)
	}
}
