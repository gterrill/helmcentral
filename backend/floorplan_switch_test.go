package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
)

const (
	switchRigOne   = "electrical.switches.bank.one" // dims
	switchRigTwo   = "electrical.switches.bank.two" // does not dim
	refusedWords   = "SignalK refused the command."
	unconfirmed    = "one didn't confirm. Check the light."
	planMismatch   = "The plan doesn't match this circuit."
	cantSwitch     = "This light can't be switched from here."
	noReadingOne   = "No reading from one, so nothing was sent."
	claimedOne     = "Another command for one is still being answered."
	planChanged    = "This floorplan has changed. Reload the page."
	cantAskSignalK = "Couldn't ask SignalK whether this light can be switched."
)

// switchRig is a plan with two lights, a fake SignalK and the live readings.
type switchRig struct {
	t    *testing.T
	plan string
	echo *echo.Echo
	srv  *httptest.Server
	snap *signalKSnapshot
	now  time.Time

	mu      sync.Mutex
	puts    []string // "path body authorization"
	treeGet int
	tree    string
	// treeHook runs while SignalK is being asked for the switch tree.
	treeHook func()
	treeCode int
	// loginHook runs while SignalK is answering a login.
	loginHook func()
	// putReply answers a PUT; getReply a look at a pending request.
	putReply func(w http.ResponseWriter)
	getReply func(w http.ResponseWriter)
}

const switchRigTree = `{"bank":{
	"one":{"state":{"value":0,"meta":{"supportsPut":true}}},
	"two":{"state":{"value":0,"meta":{"supportsPut":true}}},
	"three":{"state":{"value":0,"meta":{"supportsPut":true}}}}}`

func newSwitchRig(t *testing.T) *switchRig {
	t.Helper()
	floorplanTest(t)
	r := &switchRig{t: t, tree: switchRigTree, treeCode: http.StatusOK,
		now: time.Now().UTC().Truncate(time.Second)}
	r.putReply = func(w http.ResponseWriter) { jsonReply(w, 200, `{"state":"COMPLETED","statusCode":200}`) }
	r.srv = httptest.NewServer(http.HandlerFunc(r.serve))
	t.Cleanup(r.srv.Close)
	r.settings("none")

	vesselFixtureStore(t)
	invalidateEquipmentRefs()
	t.Cleanup(invalidateEquipmentRefs)

	secrets := newTestSecretsStore(t)
	for key, value := range map[string]string{"SIGNALK_USERNAME": "helm", "SIGNALK_PASSWORD": "pw"} {
		if err := secrets.Set(key, value); err != nil {
			t.Fatal(err)
		}
	}
	previous := globalSecretsStore
	globalSecretsStore = secrets
	invalidateSignalKToken()
	oldNow := floorplanSwitchNow
	floorplanSwitchNow = func() time.Time { return r.now }
	floorplanPutWait, floorplanPutPoll = 100*time.Millisecond, 5*time.Millisecond
	t.Cleanup(func() {
		globalSecretsStore = previous
		invalidateSignalKToken()
		floorplanSwitchNow = oldNow
		floorplanPutWait, floorplanPutPoll = 0, 0
	})

	r.plan = lightsPlan(t, "one", "two")
	r.snap = newSignalKSnapshot()
	r.snap.setSelfContext("vessels.self")
	r.snap.setConnected(true)
	withGlobalSnapshot(t, r.snap)
	r.read(time.Second, switchRigOne+".state", 1.0, switchRigOne+".dimmingLevel", 0.5, switchRigTwo+".state", 0.0)

	r.echo = echo.New()
	registerAPIRoutes(r.echo, nil, floorplanRoutes())
	return r
}

// settings points Helmcentral at the fake SignalK.
func (r *switchRig) settings(mode string) {
	r.t.Helper()
	host, port, _ := strings.Cut(strings.TrimPrefix(r.srv.URL, "http://"), ":")
	path := filepath.Join(r.t.TempDir(), "settings.yaml")
	content := fmt.Sprintf("signalk:\n  address: %s\n  port: %s\nauth:\n  mode: %s\n", host, port, mode)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		r.t.Fatal(err)
	}
	r.t.Setenv("SETTINGS_FILE", path)
}

// read applies readings, given as path and value pairs, that are age old.
func (r *switchRig) read(age time.Duration, pairs ...any) {
	var values []signalKValue
	for i := 0; i < len(pairs); i += 2 {
		values = append(values, signalKValue{Path: pairs[i].(string), Value: pairs[i+1]})
	}
	stamp := r.now.Add(-age)
	r.snap.applyDelta(signalKDelta{Context: "vessels.self", Updates: []signalKUpdate{{
		Timestamp: stamp.Format(time.RFC3339Nano), Values: values,
	}}}, stamp)
}

func (r *switchRig) serve(w http.ResponseWriter, req *http.Request) {
	switch {
	case req.URL.Path == "/signalk/v1/auth/login":
		if r.loginHook != nil {
			r.loginHook()
		}
		jsonReply(w, 200, `{"token":"login-tok","timeToLive":3600}`)
	case req.Method == http.MethodPut:
		body, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		r.puts = append(r.puts, req.URL.Path+" "+string(body)+" "+req.Header.Get("Authorization"))
		reply := r.putReply
		r.mu.Unlock()
		reply(w)
	case req.URL.Path == "/signalk/v1/api/vessels/self/electrical/switches":
		r.mu.Lock()
		r.treeGet++
		hook, tree, code := r.treeHook, r.tree, r.treeCode
		r.mu.Unlock()
		if hook != nil {
			hook()
		}
		jsonReply(w, code, tree)
	default:
		r.mu.Lock()
		reply := r.getReply
		r.mu.Unlock()
		reply(w)
	}
}

func (r *switchRig) sent() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.puts...)
}

func (r *switchRig) do(req *http.Request) (int, map[string]any) {
	rec := httptest.NewRecorder()
	r.echo.ServeHTTP(rec, req)
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func lightRequest(plan, index, body string) *http.Request {
	return httptest.NewRequest(http.MethodPut, "/api/floorplans/"+plan+"/lights/"+index, strings.NewReader(body))
}

func (r *switchRig) put(plan, index, body string) (int, map[string]any) {
	return r.do(lightRequest(plan, index, body))
}

func (r *switchRig) lights(plan string) (int, map[string]any) {
	return r.do(httptest.NewRequest(http.MethodGet, "/api/floorplans/"+plan+"/lights", nil))
}

// want checks an answer, its words and how many PUTs SignalK has had.
func (r *switchRig) want(code int, out map[string]any, wantCode int, words string, puts int) {
	r.t.Helper()
	got, _ := out["error"].(string)
	if code != wantCode || (words != "" && got != words) {
		r.t.Errorf("got %d %v, want %d %q", code, out, wantCode, words)
	}
	if n := len(r.sent()); n != puts {
		r.t.Errorf("%d PUTs, want %d: %v", n, puts, r.sent())
	}
}

func TestFloorplanSwitchRoles(t *testing.T) {
	r := newSwitchRig(t)
	r.settings("signalk")
	sessions := newTestSessionStore(t)
	r.echo = echo.New()
	registerAPIRoutes(r.echo, sessions, floorplanRoutes())

	for _, tc := range []struct {
		role string
		code int
		puts int
	}{{"", 401, 0}, {roleReadonly, 403, 0}, {roleReadwrite, 200, 1}, {roleAdmin, 200, 2}} {
		req := lightRequest(r.plan, "0", `{"on":true}`)
		if token := mustSessionToken(t, sessions, tc.role); token != "" {
			req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: token})
		}
		code, out := r.do(req)
		r.want(code, out, tc.code, "", tc.puts)
	}
}

func TestFloorplanSwitchSendsOnePut(t *testing.T) {
	for name, tc := range map[string]struct{ index, body, sent string }{
		"on":      {"0", `{"on":true}`, `/signalk/v1/api/vessels/self/electrical/switches/bank/one/state {"value":true}`},
		"off":     {"1", `{"on":false}`, `/signalk/v1/api/vessels/self/electrical/switches/bank/two/state {"value":false}`},
		"level":   {"0", `{"level":0.6}`, `/signalk/v1/api/vessels/self/electrical/switches/bank/one/dimmingLevel {"value":0.6}`},
		"lowest":  {"0", `{"level":0.01}`, `/signalk/v1/api/vessels/self/electrical/switches/bank/one/dimmingLevel {"value":0.01}`},
		"highest": {"0", ` {"level":1} `, `/signalk/v1/api/vessels/self/electrical/switches/bank/one/dimmingLevel {"value":1}`},
	} {
		t.Run(name, func(t *testing.T) {
			r := newSwitchRig(t)
			code, out := r.put(r.plan, tc.index, tc.body)
			r.want(code, out, 200, "", 1)
			if out["status"] != "ok" {
				t.Errorf("answer: %v", out)
			}
			if sent := r.sent(); len(sent) == 1 && sent[0] != tc.sent+" Bearer login-tok" {
				t.Errorf("sent %q, want %q", sent[0], tc.sent)
			}
		})
	}
}

func TestFloorplanSwitchRefusesABadBody(t *testing.T) {
	r := newSwitchRig(t)
	for _, body := range []string{
		``, `x`, `null`, `[]`, `true`, `{}`, `{"on":1}`, `{"on":"true"}`, `{"on":null}`, `{"level":null}`,
		`{"on":true,"level":0.5}`, `{"on":true,"level":null}`, `{"on":true,"path":"x"}`, `{"path":"x"}`, `{"On":true}`,
		`{"on":true}{}`, `{"on":true} x`, `{"level":0}`, `{"level":0.009}`, `{"level":1.01}`, `{"level":-1}`,
		`{"level":1e999}`, `{"level":NaN}`, `{"level":"0.5"}`,
	} {
		code, out := r.put(r.plan, "0", body)
		if words, _ := out["error"].(string); code != 400 || words == "" {
			t.Errorf("%q: %d %v", body, code, out)
		}
	}
	if code, out := r.put(r.plan, "1", `{"level":0.5}`); code != 400 {
		t.Errorf("level for a light that doesn't dim: %d %v", code, out)
	}
	if n := len(r.sent()); n != 0 {
		t.Fatalf("%d PUTs", n)
	}
}

func TestFloorplanSwitchUnknownPlanOrLight(t *testing.T) {
	r := newSwitchRig(t)
	for _, target := range [][2]string{{r.plan, "-1"}, {r.plan, "2"}, {r.plan, "x"}, {r.plan, "1.5"}, {"nope", "0"}} {
		code, out := r.put(target[0], target[1], `{"on":true}`)
		r.want(code, out, 404, planChanged, 0)
	}
	code, out := r.lights("nope")
	r.want(code, out, 404, planChanged, 0)
}

func TestFloorplanSwitchNeedsSupportsPut(t *testing.T) {
	for name, tc := range map[string]struct {
		tree  string
		code  int
		words string
		want  int
	}{
		"false":   {`{"bank":{"one":{"state":{"value":0,"meta":{"supportsPut":false}}}}}`, 200, cantSwitch, 409},
		"missing": {`{"bank":{"one":{"state":{"value":0}}}}`, 200, cantSwitch, 409},
		"no such": {`{"bank":{"two":{"state":{"value":0,"meta":{"supportsPut":true}}}}}`, 200, cantSwitch, 409},
		"down":    {`{}`, 500, cantAskSignalK, 502},
		"denied":  {`{}`, 401, cantAskSignalK, 502},
	} {
		t.Run(name, func(t *testing.T) {
			r := newSwitchRig(t)
			r.tree, r.treeCode = tc.tree, tc.code
			code, out := r.put(r.plan, "0", `{"on":true}`)
			r.want(code, out, tc.want, tc.words, 0)
		})
	}
}

func TestFloorplanSwitchRefusesAHeldCircuit(t *testing.T) {
	const words = "one belongs to Deck gear in Equipment, so it can't be switched here."
	for name, sources := range map[string]map[string]string{
		"own":          oneSource(switchRigOne),
		"extra":        sourcesMap("tanks.fuel.0", switchRigOne),
		"above":        oneSource("electrical.switches.bank"),
		"below":        oneSource(switchRigOne + ".sub"),
		"above, extra": sourcesMap("tanks.fuel.0", "electrical.switches.bank"),
	} {
		t.Run(name, func(t *testing.T) {
			r := newSwitchRig(t)
			mustCreate(t, vesselFixtureStore(t), equipmentItem{Name: "Deck gear", Sources: sources})
			for _, body := range []string{`{"on":true}`, `{"on":false}`, `{"level":0.5}`} {
				code, out := r.put(r.plan, "0", body)
				r.want(code, out, 409, words, 0)
			}
			code, out := r.lights(r.plan)
			first, _ := out["lights"].([]any)
			if code != 200 || len(first) != 2 {
				t.Fatalf("lights: %d %v", code, out)
			}
			if got := first[0].(map[string]any); got["can_switch"] != false || got["reason"] != words {
				t.Errorf("light: %v", got)
			}
		})
	}
}

func TestFloorplanSwitchNeighbouringNameIsNotHeld(t *testing.T) {
	r := newSwitchRig(t)
	mustCreate(t, vesselFixtureStore(t), equipmentItem{Name: "Deck gear", Sources: oneSource(switchRigOne + "0")})
	code, out := r.put(r.plan, "0", `{"on":true}`)
	r.want(code, out, 200, "", 1)
}

func TestFloorplanSwitchFailsClosedWithoutEquipment(t *testing.T) {
	const words = "Couldn't read Equipment, so nothing was sent."
	for name, broken := range map[string]func(t *testing.T){
		"unreadable": func(t *testing.T) {
			if err := vesselFixtureStore(t).Close(); err != nil {
				t.Fatal(err)
			}
			invalidateEquipmentRefs()
		},
		"no store": func(t *testing.T) {
			previous := globalDocumentStore
			globalDocumentStore = nil
			t.Cleanup(func() { globalDocumentStore = previous })
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newSwitchRig(t)
			broken(t)
			for _, body := range []string{`{"on":true}`, `{"on":false}`} {
				code, out := r.put(r.plan, "0", body)
				r.want(code, out, 500, words, 0)
			}
			code, out := r.lights(r.plan)
			r.want(code, out, 500, words, 0)
		})
	}
}

func TestFloorplanSwitchChecksAfterAskingSignalK(t *testing.T) {
	t.Run("item created", func(t *testing.T) {
		r := newSwitchRig(t)
		store := vesselFixtureStore(t)
		// Fill the refs cache first, so the create has to invalidate it.
		if _, err := listEquipmentRefs(); err != nil {
			t.Fatal(err)
		}
		r.treeHook = func() {
			if _, err := store.CreateEquipment(equipmentItem{Name: "Pump", Sources: oneSource(switchRigOne)}); err != nil {
				t.Error(err)
			}
		}
		code, out := r.put(r.plan, "0", `{"on":true}`)
		r.want(code, out, 409, "one belongs to Pump in Equipment, so it can't be switched here.", 0)
	})
	t.Run("plan deleted", func(t *testing.T) {
		r := newSwitchRig(t)
		r.treeHook = func() {
			if code, out := deletePlan(t, r.plan, ""); code != 200 {
				t.Errorf("delete: %d %v", code, out)
			}
		}
		code, out := r.put(r.plan, "0", `{"on":true}`)
		r.want(code, out, 404, planChanged, 0)
	})
}

// A login can take seconds, so it comes before the checks, and one forced by a
// 401 has them made again.
func TestFloorplanSwitchChecksAfterALogin(t *testing.T) {
	hold := func(t *testing.T, r *switchRig) {
		if _, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Pump", Sources: oneSource(switchRigOne)}); err != nil {
			t.Error(err)
		}
	}
	const held = "one belongs to Pump in Equipment, so it can't be switched here."
	t.Run("first login", func(t *testing.T) {
		r := newSwitchRig(t)
		r.loginHook = func() { hold(t, r) }
		code, out := r.put(r.plan, "0", `{"on":true}`)
		r.want(code, out, 409, held, 0)
	})
	t.Run("login after a 401", func(t *testing.T) {
		r := newSwitchRig(t)
		logins := 0
		r.loginHook = func() {
			if logins++; logins == 2 {
				hold(t, r)
			}
		}
		r.putReply = func(w http.ResponseWriter) { jsonReply(w, 401, `{}`) }
		code, out := r.put(r.plan, "0", `{"on":true}`)
		r.want(code, out, 409, held, 1) // the one SignalK turned away
	})
}

func TestFloorplanSwitchNeedsAFreshReading(t *testing.T) {
	for name, tc := range map[string]struct {
		break_ func(r *switchRig)
		code   int
	}{
		"120 s":        {func(r *switchRig) { r.now = r.now.Add(119 * time.Second) }, 200},
		"121 s":        {func(r *switchRig) { r.now = r.now.Add(120 * time.Second) }, 409},
		"disconnected": {func(r *switchRig) { r.snap.setConnected(false) }, 409},
		"never read": {func(r *switchRig) {
			r.snap = newSignalKSnapshot()
			r.snap.setSelfContext("vessels.self")
			r.snap.setConnected(true)
			withGlobalSnapshot(r.t, r.snap)
		}, 409},
		"state 2": {func(r *switchRig) { r.read(0, switchRigOne+".state", 2.0) }, 409},
		"boolean": {func(r *switchRig) { r.read(0, switchRigOne+".state", true) }, 200},
		"boolean 121 s": {func(r *switchRig) {
			r.read(0, switchRigOne+".state", true)
			r.now = r.now.Add(121 * time.Second)
		}, 409},
		"boolean level": {func(r *switchRig) { r.read(0, switchRigOne+".dimmingLevel", true) }, 409},
		"quiet level":   {func(r *switchRig) { r.now = r.now.Add(130 * time.Second); r.read(0, switchRigOne+".state", 1.0) }, 409},
	} {
		t.Run(name, func(t *testing.T) {
			r := newSwitchRig(t)
			tc.break_(r)
			code, out := r.put(r.plan, "0", `{"on":true}`)
			if tc.code == 200 {
				r.want(code, out, 200, "", 1)
			} else {
				r.want(code, out, 409, noReadingOne, 0)
			}
		})
	}
}

func TestFloorplanSwitchRefusesAMismatch(t *testing.T) {
	for name, tc := range map[string]struct {
		index  string
		change []any
		words  string
	}{
		"level out of range":        {"0", []any{switchRigOne + ".dimmingLevel", 1.5}, planMismatch},
		"level on one that doesn't": {"1", []any{switchRigTwo + ".dimmingLevel", 0.5}, planMismatch},
	} {
		t.Run(name, func(t *testing.T) {
			r := newSwitchRig(t)
			r.read(0, tc.change...)
			code, out := r.put(r.plan, tc.index, `{"on":true}`)
			r.want(code, out, 409, tc.words, 0)
		})
	}
	t.Run("level never sent", func(t *testing.T) {
		r := newSwitchRig(t)
		r.plan = lightsPlan(t, "three")
		r.read(0, "electrical.switches.bank.three.state", 1.0)
		code, out := r.put(r.plan, "0", `{"on":true}`)
		r.want(code, out, 409, planMismatch, 0)
	})
}

func TestFloorplanSwitchRefusesALevelWhileOff(t *testing.T) {
	for name, change := range map[string][]any{
		"state 0":          {switchRigOne + ".state", 0.0},
		"state 0, level 0": {switchRigOne + ".state", 0.0, switchRigOne + ".dimmingLevel", 0.0},
	} {
		t.Run(name, func(t *testing.T) {
			r := newSwitchRig(t)
			r.read(0, change...)
			code, out := r.put(r.plan, "0", `{"level":0.5}`)
			r.want(code, out, 409, "Turn the light on first.", 0)
			// On and Off are sent whatever the reading says.
			for n, body := range []string{`{"on":true}`, `{"on":false}`} {
				code, out := r.put(r.plan, "0", body)
				r.want(code, out, 200, "", n+1)
			}
		})
	}
}

// Dimmed to nothing at the switching display, a light reads on at level 0. On
// does nothing there, so a level is the only way to bring it up.
func TestFloorplanSwitchRaisesALightDimmedToNothing(t *testing.T) {
	r := newSwitchRig(t)
	r.read(0, switchRigOne+".state", 1.0, switchRigOne+".dimmingLevel", 0.0)
	code, out := r.put(r.plan, "0", `{"level":0.5}`)
	r.want(code, out, 200, "", 1)
}

// A light whose switch says true or false is judged and switched like one that
// says 1 or 0.
func TestFloorplanSwitchReadsABooleanState(t *testing.T) {
	for name, tc := range map[string]struct {
		state bool
		body  string
		want  floorplanLightKind
	}{
		"off, turned on": {false, `{"on":true}`, floorplanLightOff},
		"on, turned off": {true, `{"on":false}`, floorplanLightOn},
		"on, levelled":   {true, `{"level":0.8}`, floorplanLightOn},
	} {
		t.Run(name, func(t *testing.T) {
			r := newSwitchRig(t)
			r.read(0, switchRigOne+".state", tc.state)
			light := floorplanLight{Path: switchRigOne, Dimmable: true}
			if got := readFloorplanLight(light); got != tc.want {
				t.Errorf("read %d, want %d", got, tc.want)
			}
			code, out := r.put(r.plan, "0", tc.body)
			r.want(code, out, 200, "", 1)
		})
	}
}

// Alarm rules read numbers only, a switch's state included.
func TestAlarmReaderStillIgnoresABooleanSwitchState(t *testing.T) {
	r := newSwitchRig(t)
	r.read(0, switchRigOne+".state", true)
	if got := snapshotAlarmReader(r.snap)(switchRigOne + ".state"); got.Present {
		t.Errorf("got %+v, want absent", got)
	}
}

// The cases of lightState in frontend/src/lib/floorplan-lights.ts.
func TestFloorplanLightState(t *testing.T) {
	const state, level = switchRigOne + ".state", switchRigOne + ".dimmingLevel"
	for name, tc := range map[string]struct {
		dimmable     bool
		connected    bool
		state, level any
		stateAge     float64
		levelAge     float64
		want         floorplanLightKind
	}{
		"on":                   {true, true, 1.0, 0.5, 1, 1, floorplanLightOn},
		"on, int":              {false, true, 1, nil, 1, -1, floorplanLightOn},
		"off":                  {true, true, 0.0, 0.5, 1, 1, floorplanLightOff},
		"on at level 0":        {true, true, 1.0, 0.0, 1, 1, floorplanLightDimmedOut},
		"disconnected":         {true, false, 1.0, 0.5, 1, 1, floorplanLightNoReading},
		"state 120":            {false, true, 1.0, nil, 120, -1, floorplanLightOn},
		"state 120.1":          {false, true, 1.0, nil, 120.1, -1, floorplanLightNoReading},
		"state no age":         {false, true, 1.0, nil, -1, -1, floorplanLightNoReading},
		"state missing":        {false, true, nil, nil, -1, -1, floorplanLightNoReading},
		"state half":           {false, true, 0.5, nil, 1, -1, floorplanLightNoReading},
		"level never sent":     {true, true, 1.0, nil, 1, -1, floorplanLightMismatch},
		"level over 1":         {true, true, 1.0, 1.1, 1, 1, floorplanLightMismatch},
		"level below 0":        {true, true, 1.0, -0.1, 1, 1, floorplanLightMismatch},
		"level stale":          {true, true, 1.0, 0.5, 1, 121, floorplanLightNoReading},
		"level null, was sent": {true, true, 1.0, nil, 1, 1, floorplanLightNoReading},
		"level no age":         {true, true, 1.0, 0.5, 1, -1, floorplanLightNoReading},
		"level not a number":   {true, true, 1.0, true, 1, 1, floorplanLightNoReading},
		"undimmed with level":  {false, true, 1.0, 0.5, 1, 1, floorplanLightMismatch},
		"undimmed, old level":  {false, true, 1.0, 0.5, 1, 121, floorplanLightOn},
	} {
		light := floorplanLight{Path: switchRigOne, Dimmable: tc.dimmable}
		got := floorplanLightState(light, tc.connected, map[string]any{state: tc.state, level: tc.level},
			map[string]float64{state: tc.stateAge, level: tc.levelAge})
		if got != tc.want {
			t.Errorf("%s: got %d, want %d", name, got, tc.want)
		}
	}
}

// blockedPut holds SignalK's answer to the first PUT until release is closed.
func (r *switchRig) blockedPut(reply func(w http.ResponseWriter)) (arrived, release chan struct{}) {
	arrived, release = make(chan struct{}), make(chan struct{})
	var once sync.Once
	r.putReply = func(w http.ResponseWriter) {
		first := false
		once.Do(func() { first = true })
		if first {
			close(arrived)
			<-release
			reply(w)
			return
		}
		jsonReply(w, 200, `{"state":"COMPLETED","statusCode":200}`)
	}
	return arrived, release
}

func switchRigAwait(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out: %s", what)
	}
}

func TestFloorplanSwitchOneCommandPerCircuit(t *testing.T) {
	r := newSwitchRig(t)
	other := lightsPlan(t, "one")
	arrived, release := r.blockedPut(func(w http.ResponseWriter) {
		jsonReply(w, 202, `{"state":"PENDING","statusCode":202,"href":"/signalk/v1/requests/abc"}`)
	})
	r.getReply = func(w http.ResponseWriter) { jsonReply(w, 200, `{"state":"COMPLETED","statusCode":200}`) }

	// The browser goes away while its command is still out.
	ctx, leave := context.WithCancel(context.Background())
	done := make(chan struct{})
	var code int
	var out map[string]any
	go func() {
		defer close(done)
		code, out = r.do(lightRequest(r.plan, "0", `{"on":true}`).WithContext(ctx))
	}()
	switchRigAwait(t, arrived, "the first PUT")
	leave()

	for _, plan := range []string{r.plan, other} {
		c, o := r.put(plan, "0", `{"on":false}`)
		r.want(c, o, 409, claimedOne, 1)
	}
	c, o := r.put(r.plan, "1", `{"on":true}`)
	r.want(c, o, 200, "", 2)

	close(release)
	switchRigAwait(t, done, "the first command")
	r.want(code, out, 200, "", 2)
	c, o = r.put(other, "0", `{"on":false}`)
	r.want(c, o, 200, "", 3)
}

func TestFloorplanSwitchFreesTheCircuit(t *testing.T) {
	t.Run("after a failure", func(t *testing.T) {
		r := newSwitchRig(t)
		r.putReply = func(w http.ResponseWriter) { jsonReply(w, 500, `{}`) }
		for n := 1; n <= 2; n++ {
			code, out := r.put(r.plan, "0", `{"on":true}`)
			r.want(code, out, 504, unconfirmed, n)
		}
	})
	t.Run("after a panic", func(t *testing.T) {
		r := newSwitchRig(t)
		ask := floorplanSwitchTree
		t.Cleanup(func() { floorplanSwitchTree = ask })
		floorplanSwitchTree = func() (map[string]bool, error) { panic("boom") }
		func() {
			defer func() {
				if recover() == nil {
					t.Error("no panic")
				}
			}()
			r.put(r.plan, "0", `{"on":true}`)
		}()
		floorplanSwitchTree = ask
		code, out := r.put(r.plan, "0", `{"on":true}`)
		r.want(code, out, 200, "", 1)
	})
}

func TestFloorplanSwitchMapsTheAnswer(t *testing.T) {
	final := func(status int) func(w http.ResponseWriter) {
		return func(w http.ResponseWriter) {
			jsonReply(w, status, fmt.Sprintf(`{"state":"COMPLETED","statusCode":%d,"message":"nope"}`, status))
		}
	}
	for name, tc := range map[string]struct {
		reply func(w http.ResponseWriter)
		code  int
		words string
		puts  int
	}{
		"400":       {final(400), 502, refusedWords, 1},
		"401 twice": {final(401), 502, refusedWords, 2},
		"403":       {final(403), 502, refusedWords, 1},
		"405":       {final(405), 502, refusedWords, 1},
		"409":       {final(409), 502, refusedWords, 1},
		"500":       {final(500), 504, unconfirmed, 1},
		"502":       {final(502), 504, unconfirmed, 1},
		"503":       {final(503), 504, unconfirmed, 1},
		"504":       {final(504), 504, unconfirmed, 1},
		"pending": {func(w http.ResponseWriter) {
			jsonReply(w, 202, `{"state":"PENDING","statusCode":202,"href":"/signalk/v1/requests/abc"}`)
		}, 504, unconfirmed, 1},
		"dropped": {func(w http.ResponseWriter) {
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
		}, 504, unconfirmed, 1},
	} {
		t.Run(name, func(t *testing.T) {
			r := newSwitchRig(t)
			r.putReply = tc.reply
			r.getReply = func(w http.ResponseWriter) { jsonReply(w, 200, `{"state":"PENDING","statusCode":202}`) }
			code, out := r.put(r.plan, "0", `{"on":true}`)
			r.want(code, out, tc.code, tc.words, tc.puts)
		})
	}
}

// Nothing has gone anywhere when the login fails, so it isn't "didn't confirm".
func TestFloorplanSwitchLoginFailureSendsNothing(t *testing.T) {
	r := newSwitchRig(t)
	if err := globalSecretsStore.db.Close(); err != nil {
		t.Fatal(err)
	}
	code, out := r.put(r.plan, "0", `{"on":true}`)
	r.want(code, out, 502, "Couldn't log in to SignalK, so nothing was sent.", 0)
}

func TestFloorplanSwitchHoldsNoLock(t *testing.T) {
	r := newSwitchRig(t)
	spare := lightsPlan(t, "one")
	arrived, release := r.blockedPut(func(w http.ResponseWriter) { jsonReply(w, 200, `{}`) })
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.put(r.plan, "0", `{"on":true}`)
	}()
	switchRigAwait(t, arrived, "the PUT")

	free := make(chan struct{})
	go func() {
		defer close(free)
		if code, out := deletePlan(t, spare, ""); code != 200 {
			t.Errorf("delete: %d %v", code, out)
		}
		if code, out := deletePlan(t, r.plan, ""); code != 200 {
			t.Errorf("delete: %d %v", code, out)
		}
		buildGaugeValuesPayload()
	}()
	select {
	case <-free:
	case <-time.After(2 * time.Second):
		t.Error("a plan delete or the gauge stream waited for the PUT")
	}
	close(release)
	switchRigAwait(t, done, "the command")
	<-free
}

func TestFloorplanLightsAsksSignalKOnce(t *testing.T) {
	r := newSwitchRig(t)
	r.tree = `{"bank":{"one":{"state":{"value":0,"meta":{"supportsPut":true}}},"two":{"state":{"value":0}}}}`
	// Readings are the browser's business.
	r.snap.setConnected(false)
	rec := httptest.NewRecorder()
	r.echo.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/floorplans/"+r.plan+"/lights", nil))
	want := `{"lights":[{"index":0,"can_switch":true,"reason":""},{"index":1,"can_switch":false,"reason":"` + cantSwitch + `"}]}`
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != want {
		t.Errorf("got %d %s", rec.Code, rec.Body.String())
	}
	if r.treeGet != 1 || len(r.sent()) != 0 {
		t.Errorf("asked %d times, %d PUTs", r.treeGet, len(r.sent()))
	}
	r.treeCode = 500
	code, out := r.lights(r.plan)
	r.want(code, out, 502, cantAskSignalK, 0)
}

func TestFloorplanRefusesAPictureNamedLights(t *testing.T) {
	floorplanTest(t)
	m := planManifest()
	m["lights"].([]any)[0].(map[string]any)["image"] = "lights"
	entries := planEntries(t, m)
	entries[3].name = "lights"
	code, out := uploadPlan(t, buildZip(t, entries), "")
	if words, _ := out["error"].(string); code != 400 || words != `"lights" is not a picture name: Helmcentral uses it for the plan's lights` {
		t.Fatalf("got %d %v", code, out)
	}
}
