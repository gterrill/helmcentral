package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
)

// lightsPlan uploads a plan holding a light for each switch name, in order.
// Odd ones don't dim.
func lightsPlan(t *testing.T, names ...string) string {
	t.Helper()
	m := planManifest()
	var lights []any
	for i, name := range names {
		lights = append(lights, map[string]any{
			"label": name, "image": "one.webp", "path": "electrical.switches.bank." + name,
			"dimmable": i%2 == 0, "lamps": [][]float64{{0.25, 0.5}},
		})
	}
	m["lights"] = lights
	entries := planEntries(t, m)
	if len(names) == 0 {
		entries = entries[:3] // no light picture to name
	}
	code, out := uploadPlan(t, buildZip(t, entries), "")
	if code != http.StatusCreated {
		t.Fatalf("upload: %d %v", code, out)
	}
	return out["id"].(string)
}

func lightBound(names ...string) []string {
	var out []string
	for _, name := range names {
		out = append(out, "electrical.switches.bank."+name+".dimmingLevel", "electrical.switches.bank."+name+".state")
	}
	slices.Sort(out)
	return out
}

func assertBound(t *testing.T, want []string) {
	t.Helper()
	if got := gaugeBoundPaths(); !slices.Equal(got, want) {
		t.Fatalf("bound %v, want %v", got, want)
	}
}

func TestFloorplanLightsBindStateAndLevel(t *testing.T) {
	floorplanTest(t)
	// "one" dims and "two" doesn't: both leaves either way.
	id := lightsPlan(t, "one", "two")
	second := floorplanWidget(id)
	second.ID = "floorplan:bbbb2222"
	withPages(t, floorplanWidget(id), second)
	assertBound(t, lightBound("one", "two"))
}

func TestFloorplanLightsBindNothingWithoutAPlan(t *testing.T) {
	_, tank := floorplanBoat(t)
	lightsPlan(t, "unused")
	level := equipmentReading(tank, "currentLevel")
	for name, planID := range map[string]string{"none chosen": "", "gone": "no-such-plan", "no lights": lightsPlan(t)} {
		t.Run(name, func(t *testing.T) {
			withPages(t, floorplanWidget(planID, level))
			assertBound(t, []string{"tanks.fuel.0.currentLevel"})
		})
	}
}

func TestFloorplanLightPathsFollowTheTilesPlan(t *testing.T) {
	floorplanTest(t)
	first, second := lightsPlan(t, "one"), lightsPlan(t, "two")
	withPages(t, floorplanWidget(first))
	assertBound(t, lightBound("one"))
	withPages(t, floorplanWidget(second))
	assertBound(t, lightBound("two"))
}

func TestFloorplanLightValuesAndAges(t *testing.T) {
	floorplanTest(t)
	id := lightsPlan(t, "one", "two", "three", "four")
	now := time.Now().UTC()
	snapshot := newSignalKSnapshot()
	snapshot.applyDelta(signalKDelta{Context: "vessels.self", Updates: []signalKUpdate{{
		Timestamp: now.Add(-30 * time.Second).Format(time.RFC3339Nano),
		Values: []signalKValue{
			{Path: "electrical.switches.bank.one.state", Value: 1.0},
			{Path: "electrical.switches.bank.one.dimmingLevel", Value: 0.6},
			{Path: "electrical.switches.bank.two.state", Value: true},
			{Path: "electrical.switches.bank.three.state", Value: false},
			{Path: "electrical.switches.bank.three.dimmingLevel", Value: true},
			{Path: "electrical.switches.bank.four.state", Value: 0.0},
		},
	}}}, now)
	snapshot.setSelfContext("vessels.self")
	withGlobalSnapshot(t, snapshot)
	withPages(t, floorplanWidget(id))

	b := readBuiltins(t)
	b.want("electrical.switches.bank.one.state", 1, 30*time.Second)
	b.want("electrical.switches.bank.one.dimmingLevel", 0.6, 30*time.Second)
	// SignalK's specification makes a switch's state a boolean.
	b.want("electrical.switches.bank.two.state", 1, 30*time.Second)
	b.want("electrical.switches.bank.three.state", 0, 30*time.Second)
	b.want("electrical.switches.bank.four.state", 0, 30*time.Second)
	// A level is a number, so a boolean there is no level.
	if v, has := b.values["electrical.switches.bank.three.dimmingLevel"]; !has || v != nil {
		t.Errorf("boolean level: got %v (present %v), want null", v, has)
	}
}

func TestFloorplanListGivesLights(t *testing.T) {
	floorplanTest(t)
	lightsPlan(t, "zulu", "alpha")
	lights := listPlans(t)[0]["lights"].([]any)
	if len(lights) != 2 {
		t.Fatalf("lights: %v", lights)
	}
	first, second := lights[0].(map[string]any), lights[1].(map[string]any)
	if first["label"] != "zulu" || first["image"] != "one.webp" || first["path"] != "electrical.switches.bank.zulu" ||
		first["dimmable"] != true || second["label"] != "alpha" || second["dimmable"] != false {
		t.Fatalf("lights: %v", lights)
	}
	if lamp := first["lamps"].([]any)[0].([]any); lamp[0] != 0.25 || lamp[1] != 0.5 {
		t.Fatalf("lamps: %v", first["lamps"])
	}
}

func TestFloorplanListGivesNoLightsAsAnEmptyList(t *testing.T) {
	floorplanTest(t)
	lightsPlan(t)
	if lights, ok := listPlans(t)[0]["lights"].([]any); !ok || len(lights) != 0 {
		t.Fatalf("lights: %#v", listPlans(t)[0]["lights"])
	}
}

// stalledClient is a response a slow client has stopped reading.
type stalledClient struct {
	header           http.Header
	writing, release chan struct{}
	once             sync.Once
}

func (w *stalledClient) Header() http.Header { return w.header }
func (w *stalledClient) WriteHeader(int)     {}
func (w *stalledClient) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.writing) })
	<-w.release
	return len(p), nil
}

// The stream takes floorplans.mu on every build, so no answer is written under it.
func TestFloorplanSlowClientHoldsNoLock(t *testing.T) {
	upload := func(t *testing.T) *http.Request { return planUploadRequest(t, goodPlanZip(t)) }
	list := func(*testing.T) *http.Request { return httptest.NewRequest(http.MethodGet, "/api/floorplans", nil) }
	remove := func(*testing.T) *http.Request { return httptest.NewRequest(http.MethodDelete, "/", nil) }

	for _, tc := range []struct {
		name       string
		request    func(*testing.T) *http.Request
		handler    echo.HandlerFunc
		unreadable bool
	}{
		{name: "upload", request: upload, handler: uploadFloorplanHandler},
		{name: "list", request: list, handler: listFloorplansHandler},
		{name: "list, unreadable", request: list, handler: listFloorplansHandler, unreadable: true},
		{name: "delete refused", request: remove, handler: deleteFloorplanHandler},
	} {
		t.Run(tc.name, func(t *testing.T) {
			floorplanTest(t)
			if tc.unreadable {
				floorplans.err = errors.New("unreadable")
			}
			w := &stalledClient{header: http.Header{}, writing: make(chan struct{}), release: make(chan struct{})}
			c := echo.New().NewContext(tc.request(t), w)
			answered := make(chan error, 1)
			go func() { answered <- tc.handler(c) }()
			select {
			case <-w.writing:
			case <-time.After(5 * time.Second):
				t.Fatal("no answer")
			}

			free := make(chan struct{})
			go func() {
				floorplans.mu.Lock()
				floorplans.mu.Unlock()
				close(free)
			}()
			select {
			case <-free:
			case <-time.After(time.Second):
				t.Error("floorplans.mu is held while the answer is written")
			}
			close(w.release)
			if err := <-answered; err != nil {
				t.Fatal(err)
			}
			<-free
		})
	}
}

// Run under -race: a plan comes and goes while the stream reads another's lights.
func TestFloorplanLightsWhilePlansChange(t *testing.T) {
	floorplanTest(t)
	withPages(t, floorplanWidget(lightsPlan(t, "one")))
	spare := goodPlanZip(t)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for range 20 {
			code, out := uploadPlan(t, spare, "")
			if code != http.StatusCreated {
				t.Errorf("upload: %d", code)
				return
			}
			if code, _ := deletePlan(t, out["id"].(string), ""); code != http.StatusOK {
				t.Errorf("delete: %d", code)
			}
		}
	}()
	go func() {
		defer wg.Done()
		for range 200 {
			buildGaugeValuesPayload()
		}
	}()
	wg.Wait()
}
