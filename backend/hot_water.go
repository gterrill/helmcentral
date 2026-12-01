package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v4"
)

/*
The hot water heater controller. Each alarm tick it reads the relay, the
charge stages and the house bank, asks decideHotWater what the relay should be
(hot_water_rules.go), and, when that differs, writes it to SignalK with the
same login the generator uses. A write counts only when the relay's own state
follows it: until then it is pending, and a relay that never follows raises an
alarm and backs off. A relay change with no write pending is someone's hand on
the switch and becomes a manual On or Off.

Nothing acts until the operator chooses the relay in the hot water setup
(Settings > Hot water, or Set up on the tile). The agreed rules and the reasons
are in docs/adr/0307 and docs/adr/0309.
*/

const (
	hotWaterRuleKey = "hot-water-"
	// hotWaterEchoTimeout is how long a write may wait for the relay to follow.
	hotWaterEchoTimeout = 30 * time.Second
	// hotWaterProblemDwell is how long a reading problem must last before it
	// raises an alarm, so a reading that flickers does not wake anyone. A
	// failed write raises at once.
	hotWaterProblemDwell = 30 * time.Second
	// hotWaterWriteBackoffFirst and Max bound the wait after a failed write.
	hotWaterWriteBackoffFirst = 30 * time.Second
	hotWaterWriteBackoffMax   = 10 * time.Minute
	// hotWaterWritableTTL is how long the relay's "accepts commands" answer is
	// kept.
	hotWaterWritableTTL = 10 * time.Minute

	hotWaterPutProblemID   = "hot-water-put"
	hotWaterNotifyBasePath = "notifications.helmcentral.hotWater."
)

// hwWiringSource is one reading the controller watches.
type hwWiringSource struct {
	Path  string
	Label string
}

// hwWiring is where the readings live, resolved from the roles and the
// vessel. An empty RelayPath means the heater isn't set up.
type hwWiring struct {
	RelayPath   string
	ShorePath   string
	ShoreLabel  string
	Sources     []hwWiringSource
	Alternators []hwWiringSource
	SocPath     string
}

type hwPending struct {
	want bool
	at   time.Time
	text string
}

// hwTimedOut is the last write that went unanswered, kept so a relay that
// follows late is still read as our own write.
type hwTimedOut struct {
	path string
	want bool
	at   time.Time
}

// hotWaterLateEchoWindow is how long after its timeout a write may still be
// answered by the relay.
const hotWaterLateEchoWindow = 10 * time.Minute

type hotWaterController struct {
	store *hotWaterStore

	// The seams, so the controller can be tested without a boat.
	read     func() telemetryReader
	wiring   func() (hwWiring, error)
	writable func(path string) (bool, error)
	put      func(path string, want bool) error
	nameOf   func(source string) string
	location func(t telemetryReader) *time.Location

	wg sync.WaitGroup
	mu sync.Mutex

	loaded   bool
	cfg      hwConfig
	st       hwState
	write    hwWriteRecord
	saved    hwSaved
	pending  *hwPending
	timedOut *hwTimedOut
	putting  bool
	// relayPath is the relay the last tick worked with.
	relayPath string
	last      hwDecision
	lastAt    time.Time
	lastIn    hwInput

	// ctlProblem is the standing problem of a write that failed or went
	// unanswered; it clears when a write is next seen on the relay.
	ctlProblem *hwProblem

	// Alarm bookkeeping: when each problem was first seen, which are raised.
	problemSince map[string]time.Time
	raised       map[string]hwProblem
	raisedAt     map[string]time.Time
	owned        map[string]bool

	// The relay's "accepts commands" answer. It is asked on its own
	// goroutine, so a tick never waits on SignalK.
	writableAt       time.Time
	writableFor      string
	writableKnown    bool
	writableOK       bool
	writableChecking bool
	lastLogged       string
}

// globalHotWater is the controller the alarm tick drives. Its store is set in
// main(); without one it does nothing.
var globalHotWater = newHotWaterController()

func newHotWaterController() *hotWaterController {
	settingsPath := getEnv("SETTINGS_FILE", "../settings.yaml")
	return &hotWaterController{
		read:         func() telemetryReader { return globalSignalKSnapshot.liveSelfTelemetry(time.Now().UTC()) },
		wiring:       func() (hwWiring, error) { return loadHotWaterWiring(settingsPath) },
		writable:     hotWaterRelayWritable,
		put:          hotWaterPutRelay,
		nameOf:       func(source string) string { return globalSignalKSnapshot.deviceNameOf(source) },
		location:     hotWaterLocation,
		problemSince: map[string]time.Time{},
		raised:       map[string]hwProblem{},
		raisedAt:     map[string]time.Time{},
		owned:        map[string]bool{},
	}
}

// loadHotWaterWiring resolves the roles into the paths the controller reads.
func loadHotWaterWiring(settingsPath string) (hwWiring, error) {
	roles, err := loadVesselRoles(settingsPath)
	if err != nil {
		return hwWiring{}, err
	}
	items, err := listSourceItems()
	if err != nil {
		return hwWiring{}, err
	}
	vessel := resolveVesselView(roles, items)
	w := hwWiring{RelayPath: roles.HotWaterRelay, SocPath: vessel.houseBankSocPath()}
	if id := vessel.Electrical.ShoreChargerInstance; id != "" && alternatorInstanceIDRe.MatchString(id) {
		w.ShorePath = "electrical.chargers." + id + ".chargingMode"
		w.ShoreLabel = "The shore charger"
	}
	for _, p := range roles.SolarChargersToWatch {
		if path := solarOperationModePath(p); path != "" {
			w.Sources = append(w.Sources, hwWiringSource{Path: path})
		}
	}
	for _, alt := range []struct{ id, label string }{
		{vessel.Alternators.PortInstance, "The port alternator"},
		{vessel.Alternators.StarboardInstance, "The starboard alternator"},
	} {
		if alt.id != "" && alternatorInstanceIDRe.MatchString(alt.id) {
			w.Alternators = append(w.Alternators, hwWiringSource{Path: "electrical.alternator." + alt.id + ".chargingMode", Label: alt.label})
		}
	}
	return w, nil
}

// hotWaterLocation is the boat's clock, from the last fix the way every other
// background worker gets it.
func hotWaterLocation(t telemetryReader) *time.Location {
	var lat, lon float64
	fix := false
	if p, ok := t.Position(); ok && hasUsableVesselPosition(p.Latitude, p.Longitude) {
		lat, lon, fix = p.Latitude, p.Longitude, true
	}
	bt := boatTimeAt(lat, lon, fix)
	if bt.Loc == nil {
		return time.UTC
	}
	return bt.Loc
}

// hotWaterRelayWritable asks the SignalK server whether the switch at path
// takes commands (its meta.supportsPut). The live stream carries no metadata.
func hotWaterRelayWritable(path string) (bool, error) {
	settingsPath := getEnv("SETTINGS_FILE", "../settings.yaml")
	address, port, err := loadSignalKSettings(settingsPath)
	if err != nil {
		return false, fmt.Errorf("could not read the SignalK connection settings: %w", err)
	}
	switches, err := fetchSignalKSwitches(buildSignalKURL(address, port), "/signalk/v1/api/vessels/self/electrical/switches")
	if err != nil {
		return false, err
	}
	id := strings.TrimSuffix(strings.TrimPrefix(path, "electrical.switches."), ".state")
	for _, sw := range switches {
		if sw.ID == id {
			return sw.Writable, nil
		}
	}
	return false, fmt.Errorf("SignalK has no switch at %s", path)
}

// hotWaterRelayCheck is how a setup save checks the relay; tests replace it.
var hotWaterRelayCheck = hotWaterRelayWritable

// hotWaterPutRelay writes the relay with the login Helmcentral holds.
func hotWaterPutRelay(path string, want bool) error {
	if !hotWaterRelayRe.MatchString(path) || !plainPathSegments(path) {
		return fmt.Errorf("%q is not a switch state path", path)
	}
	settingsPath := getEnv("SETTINGS_FILE", "../settings.yaml")
	address, port, err := loadSignalKSettings(settingsPath)
	if err != nil {
		return fmt.Errorf("could not read the SignalK connection settings: %w", err)
	}
	return generatorPut(buildSignalKURL(address, port), settingsPath,
		"/signalk/v1/api/vessels/self/"+strings.ReplaceAll(path, ".", "/"), want)
}

// ----- the tick -----

func (c *hotWaterController) logOnce(text string) {
	if text != c.lastLogged {
		c.lastLogged = text
		if text != "" {
			log.Printf("hot water: %s", text)
		}
	}
}

func (c *hotWaterController) load() error {
	saved, err := c.store.loadState()
	if err != nil {
		return err
	}
	settings, err := c.store.loadSettings()
	if err != nil {
		return err
	}
	c.st, c.write = saved.state()
	c.saved = saved
	c.cfg = settings.config()
	c.loaded = true
	return nil
}

func (c *hotWaterController) event(at time.Time, kind, text string) {
	if err := c.store.addEvent(at, kind, text); err != nil {
		log.Printf("hot water: %v", err)
	}
}

func (c *hotWaterController) persistLocked() {
	cur := savedOf(c.st, c.write)
	if cur == c.saved {
		return
	}
	if err := c.store.saveState(cur); err != nil {
		c.logOnce(err.Error())
		return
	}
	c.saved = cur
}

// readSource reads one charge-mode leaf and the name the operator knows it by.
func (c *hotWaterController) readSource(t telemetryReader, src hwWiringSource) hwSource {
	s := t.Sample(src.Path)
	stage, _ := s.Value.(string)
	label := src.Label
	if label == "" && s.Source != "" && c.nameOf != nil {
		if name := c.nameOf(s.Source); name != "" {
			label = name
		}
	}
	if label == "" {
		label = "A solar charger"
		if segments := strings.Split(src.Path, "."); len(segments) > 3 {
			label = "Solar charger " + segments[2]
		}
	}
	return hwSource{ID: src.Path, Label: label, Reading: hwReading{Present: s.Present, Stage: stage, Age: s.Age, AgeKnown: s.AgeKnown}}
}

func (c *hotWaterController) readInput(t telemetryReader, w hwWiring, now time.Time) hwInput {
	in := hwInput{}
	if w.RelayPath != "" {
		in.Relay.Set, in.Relay.Path = true, w.RelayPath
		in.Relay.SupportsPut, in.Relay.PutUnknown = c.relayWritable(w.RelayPath, now)
		in.Relay.On, in.Relay.Known = t.Bool(w.RelayPath)
	}
	if w.ShorePath != "" {
		src := c.readSource(t, hwWiringSource{Path: w.ShorePath, Label: w.ShoreLabel})
		in.Shore = &src
	}
	for _, s := range w.Sources {
		in.Sources = append(in.Sources, c.readSource(t, s))
	}
	for _, a := range w.Alternators {
		in.Alternators = append(in.Alternators, c.readSource(t, a))
	}
	if w.SocPath != "" {
		if n, ok := t.Number(w.SocPath); ok {
			in.Soc = hwSoc{Present: true, Pct: n.Value * 100, Age: n.Age, AgeKnown: n.AgeKnown}
		}
	}
	if c.pending != nil {
		want := c.pending.want
		in.Pending = &want
	} else if lt := c.timedOut; lt != nil && lt.path == w.RelayPath && in.Relay.Known && in.Relay.On == lt.want {
		// The relay followed a write we had given up on.
		want := lt.want
		in.Pending = &want
	}
	return in
}

// relayWritable is the cached "accepts commands" answer, and known is false
// until the server has given one. A stale or missing answer starts a check on
// its own goroutine and the tick goes on with what it has. A check that fails
// leaves an earlier answer for this relay standing, and is tried again in a
// minute.
func (c *hotWaterController) relayWritable(path string, now time.Time) (writable, unknown bool) {
	if c.writableFor != path {
		c.writableFor, c.writableKnown, c.writableOK, c.writableAt = path, false, false, time.Time{}
	}
	if !c.writableChecking && !now.Before(c.writableAt) {
		c.writableChecking = true
		c.wg.Add(1)
		go c.checkWritable(path, now)
	}
	return c.writableKnown && c.writableOK, !c.writableKnown
}

func (c *hotWaterController) checkWritable(path string, now time.Time) {
	defer c.wg.Done()
	ok, err := c.writable(path)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.writableChecking = false
	if c.writableFor != path {
		return // the role moved on while we asked
	}
	if err != nil {
		c.logOnce("could not check that the relay accepts commands: " + err.Error())
		c.writableAt = now.Add(time.Minute)
		return
	}
	c.writableKnown, c.writableOK, c.writableAt = true, ok, now.Add(hotWaterWritableTTL)
}

// tick runs one pass and returns the alarm events it caused.
func (c *hotWaterController) tick(now time.Time) []alarmEvent {
	if c == nil || c.store == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.loaded {
		if err := c.load(); err != nil {
			c.logOnce("could not read its saved state: " + err.Error())
			return nil
		}
	}
	w, err := c.wiring()
	if err != nil {
		c.logOnce("could not read the roles: " + err.Error())
		return nil
	}
	if w.RelayPath != c.relayPath {
		// Another relay: nothing sent or waited for belongs to this one. The
		// first tick after a load has no relay yet, so it only adopts the path
		// and keeps the saved write record.
		if c.relayPath != "" {
			c.pending, c.timedOut, c.ctlProblem = nil, nil, nil
			c.write = hwWriteRecord{}
		}
		c.relayPath = w.RelayPath
	}
	t := c.read()
	in := c.readInput(t, w, now)
	var loc *time.Location
	if in.Relay.Set {
		loc = c.location(t)
	}
	d := decideHotWater(in, c.cfg, c.st, now, loc)
	c.st = d.State
	c.last, c.lastAt, c.lastIn = d, now, in
	c.logOnce("")

	for _, e := range d.Events {
		c.event(now, e.Kind, e.Text)
	}

	// The write in flight: confirmed when the relay follows, lost when it
	// doesn't within the timeout.
	if c.pending != nil {
		switch {
		case in.Relay.Known && in.Relay.On == c.pending.want:
			word := "off"
			if c.pending.want {
				word = "on"
			}
			c.event(now, word, "Heater switched "+word+". "+c.pending.text)
			c.pending, c.ctlProblem = nil, nil
			c.write.BackoffUntil, c.write.BackoffDelay = time.Time{}, 0
		case !in.Relay.Known && now.Sub(c.pending.at) > hotWaterEchoTimeout:
			// Nothing can be read to judge the write by: let go of it, keep it
			// as a possible late echo, and leave the alarm to the missing relay.
			c.timedOut = &hwTimedOut{path: w.RelayPath, want: c.pending.want, at: now}
			c.pending = nil
		case now.Sub(c.pending.at) > hotWaterEchoTimeout:
			c.timedOut = &hwTimedOut{path: w.RelayPath, want: c.pending.want, at: now}
			c.failWriteLocked(now, hwProblem{
				ID:    hotWaterPutProblemID,
				Title: "Hot Water Switch Not Responding",
				Body:  "The hot water heater switch didn't change when Helmcentral asked it to.",
			}, "The switch didn't follow the command. Trying again later.")
			c.pending = nil
		}
	}

	// A relay that followed a write we'd given up on is that write's echo.
	if lt := c.timedOut; lt != nil {
		switch {
		case in.Relay.Known && in.Relay.On == lt.want && c.pending == nil:
			word := "off"
			if lt.want {
				word = "on"
			}
			c.event(now, word, "Heater switched "+word+", after the switch was slow to answer.")
			c.timedOut, c.ctlProblem = nil, nil
			c.write.BackoffUntil, c.write.BackoffDelay = time.Time{}, 0
		case lt.path != w.RelayPath || now.Sub(lt.at) > hotWaterLateEchoWindow:
			c.timedOut = nil
		}
	}

	// A failed-write alarm ends when the relay is where the rules want it, when
	// someone has taken the switch by hand, or when there is no relay left.
	if c.ctlProblem != nil {
		outside := false
		for _, e := range d.Events {
			outside = outside || e.Kind == "outside"
		}
		if d.Inactive || outside || (in.Relay.Known && c.pending == nil && in.Relay.On == d.Want) {
			c.ctlProblem, c.timedOut = nil, nil
			c.write.BackoffUntil, c.write.BackoffDelay = time.Time{}, 0
		}
	}

	if !d.Inactive && !d.NoWrite && in.Relay.Known && c.pending == nil && !c.putting && d.Want != in.Relay.On && !now.Before(c.write.BackoffUntil) {
		c.pending = &hwPending{want: d.Want, at: now, text: d.Text}
		c.timedOut = nil
		c.putting = true
		c.wg.Add(1)
		go c.doPut(w.RelayPath, d.Want, c.pending, now)
	}

	problems := append([]hwProblem(nil), d.Problems...)
	if d.Inactive {
		problems = nil
	}
	c.persistLocked()
	events := c.syncAlarmsLocked(problems, now)
	return events
}

// failWriteLocked holds the problem and backs off: 30 seconds after the first
// failure, doubling to ten minutes while it keeps failing. A write seen on the
// relay starts it over.
func (c *hotWaterController) failWriteLocked(now time.Time, p hwProblem, eventText string) {
	delay := hotWaterWriteBackoffFirst
	if c.write.BackoffDelay > 0 {
		delay = min(2*c.write.BackoffDelay, hotWaterWriteBackoffMax)
	}
	c.write.BackoffDelay, c.write.BackoffUntil = delay, now.Add(delay)
	c.ctlProblem = &p
	c.event(now, "write_failed", eventText)
}

// doPut sends the write on its own goroutine, since SignalK can take seconds.
func (c *hotWaterController) doPut(path string, want bool, sent *hwPending, now time.Time) {
	defer c.wg.Done()
	err := c.put(path, want)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.putting = false
	if err == nil {
		c.write.Want, c.write.At = want, now
		c.persistLocked()
		return
	}
	if c.pending != sent {
		// The echo timeout already counted this write, or it was replaced.
		log.Printf("hot water: write to %s failed after it was given up on: %v", path, err)
		return
	}
	c.pending = nil
	refused := strings.Contains(err.Error(), "status 401") || strings.Contains(err.Error(), "status 403")
	if !refused {
		// The outcome is unknown: the GX may have switched despite the error
		// (an HTTP timeout, say), so the relay following is this write's echo,
		// not an outside switch. A refusal is definite, so it sets nothing.
		c.timedOut = &hwTimedOut{path: path, want: want, at: now}
	}
	problem := hwProblem{
		ID:    hotWaterPutProblemID,
		Title: "Hot Water Switch Not Responding",
		Body:  "The hot water heater switch didn't take the command from Helmcentral.",
	}
	if refused {
		problem.Title = "Hot Water Switch Refused"
		problem.Body = "SignalK refused Helmcentral's command to the hot water heater switch. Check the login under Settings > SignalK."
	}
	log.Printf("hot water: write to %s failed: %v", path, err)
	c.failWriteLocked(now, problem, strings.TrimSuffix(problem.Body, ".")+". Trying again later.")
	c.persistLocked()
}

// ----- alarms -----

func hotWaterNotifyPath(id string) string {
	key := strings.TrimPrefix(id, hotWaterRuleKey)
	key = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '_'
	}, key)
	return hotWaterNotifyBasePath + key
}

func hotWaterAlarmEvent(kind string, p hwProblem, now time.Time) alarmEvent {
	state := alarmStateWarn
	if p.ID == "hot-water-failsafe" {
		state = alarmStateAlarm
	}
	phase := alarmPhaseActive
	if kind == alarmEventCleared {
		phase = alarmPhaseNormal
		state = alarmStateNormal
	}
	path := hotWaterNotifyPath(p.ID)
	status := alarmStatus{RuleID: p.ID, Label: p.Title, Path: path, Phase: phase, State: state, Message: p.Body}
	if kind == alarmEventRaised {
		status.RaisedAt = now
	}
	return alarmEvent{
		Kind:   kind,
		Rule:   alarmRule{ID: p.ID, Enabled: true, Label: p.Title, Path: path, State: state},
		Status: status,
		Source: alarmSourceRule,
	}
}

// syncAlarmsLocked raises a problem once it has lasted the dwell (a failed
// write at once) and clears it when it goes.
func (c *hotWaterController) syncAlarmsLocked(problems []hwProblem, now time.Time) []alarmEvent {
	if c.ctlProblem != nil {
		problems = append(problems, *c.ctlProblem)
	}
	var events []alarmEvent
	current := map[string]bool{}
	for _, p := range problems {
		current[p.ID] = true
		if _, ok := c.problemSince[p.ID]; !ok {
			c.problemSince[p.ID] = now
		}
		dwell := hotWaterProblemDwell
		if p.ID == hotWaterPutProblemID {
			dwell = 0
		}
		if up, ok := c.raised[p.ID]; ok {
			// Same alarm, new words: the standing text follows the problem.
			if up.Title != p.Title || up.Body != p.Body {
				c.raised[p.ID] = p
				ev := hotWaterAlarmEvent(alarmEventChanged, p, c.raisedAt[p.ID])
				ev.Status.RaisedAt = c.raisedAt[p.ID]
				events = append(events, ev)
			}
		} else if now.Sub(c.problemSince[p.ID]) >= dwell {
			c.raised[p.ID], c.raisedAt[p.ID] = p, now
			c.owned[hotWaterNotifyPath(p.ID)] = true
			events = append(events, hotWaterAlarmEvent(alarmEventRaised, p, now))
		}
	}
	for id := range c.problemSince {
		if current[id] {
			continue
		}
		delete(c.problemSince, id)
		if p, up := c.raised[id]; up {
			delete(c.raised, id)
			delete(c.raisedAt, id)
			events = append(events, hotWaterAlarmEvent(alarmEventCleared, p, now))
		}
	}
	return events
}

// active is the standing alarms, for the alarm list.
func (c *hotWaterController) active() []alarmStatus {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []alarmStatus
	for id, p := range c.raised {
		e := hotWaterAlarmEvent(alarmEventRaised, p, c.raisedAt[id])
		out = append(out, e.Status)
	}
	return out
}

// ownedPaths are the notification paths this controller has published, so
// the bus watcher does not take them for another producer's.
func (c *hotWaterController) ownedPaths() []string {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]string, 0, len(c.owned))
	for p := range c.owned {
		out = append(out, p)
	}
	return out
}

// ----- operator requests -----

// hotWaterManualMaxMinutes is the longest a press of On may run. The
// manual-On setting and the press itself both check against it; the frontend
// repeats it as MANUAL_MAX_MINUTES in lib/hot-water.ts.
const hotWaterManualMaxMinutes = 480

var errHotWaterNotSetUp = errors.New("Choose the hot water heater relay first, under Settings > Hot water or with Set up on the Hot Water tile.")

// setMode is a press of On, Off or Auto. For On, minutes is how long it runs;
// 0 means the manual-On setting.
func (c *hotWaterController) setMode(mode string, minutes int, now time.Time) error {
	if c == nil || c.store == nil {
		return errors.New("The hot water heater isn't available.")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.loaded {
		if err := c.load(); err != nil {
			return err
		}
	}
	if c.lastAt.IsZero() || c.last.Inactive {
		return errHotWaterNotSetUp
	}
	cfg := c.cfg
	if mode == hwModeOn && minutes > 0 {
		cfg.ManualRun = time.Duration(minutes) * time.Minute
	}
	st, ev := applyHotWaterMode(c.st, mode, c.last, cfg, now)
	c.st = st
	c.event(now, ev.Kind, ev.Text)
	c.persistLocked()
	return nil
}

func (c *hotWaterController) setSettings(h hotWaterSettings, now time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.store.saveSettings(h); err != nil {
		return err
	}
	c.cfg = h.config()
	c.event(now, "settings", "The hot water settings were changed.")
	return nil
}

// hotWaterStatus is what GET /api/hot-water returns.
type hotWaterStatus struct {
	// State is "not_set_up", "starting", "on", "off", "unknown" (the relay
	// can't be read) or "unavailable" (it can't be switched; RelayOn still
	// says what it is doing).
	State string `json:"state"`
	// Want is whether the rules want the relay on right now.
	Want          bool       `json:"want"`
	Reason        string     `json:"reason"`
	Text          string     `json:"text"`
	Mode          string     `json:"mode"`
	ModeSource    string     `json:"mode_source,omitempty"`
	OverrideUntil *time.Time `json:"override_until"`
	// OverrideMinutes is the length of the manual On, 0 when none is running.
	OverrideMinutes int             `json:"override_minutes"`
	OnShore         bool            `json:"on_shore"`
	Pending         bool            `json:"pending"`
	Problems        []hwProblem     `json:"problems"`
	Events          []hotWaterEvent `json:"events"`
	// RelayOn is the relay's last reading, null when it can't be read. The
	// tile shows it when the state is "unavailable", where the relay is
	// readable but not switchable.
	RelayOn *bool `json:"relay_on"`

	// relayKnown and relayOn are the relay's last reading, kept for Mate,
	// whose answer must say what the relay is doing even when the heater is
	// unavailable for another reason.
	relayKnown bool
	relayOn    bool
}

func (c *hotWaterController) status() (hotWaterStatus, error) {
	out := hotWaterStatus{State: "starting", Mode: hwModeAuto, Problems: []hwProblem{}, Events: []hotWaterEvent{}}
	if c == nil || c.store == nil {
		out.State, out.Reason, out.Text = "not_set_up", "not_set_up", "Not set up"
		return out, nil
	}
	events, err := c.store.recentEvents(50)
	if err != nil {
		return out, err
	}
	out.Events = events
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lastAt.IsZero() {
		return out, nil
	}
	d := c.last
	// The mode is the one in force now, so a press shows at once; the reason
	// follows on the next tick.
	out.Want, out.Reason, out.Text, out.Mode = d.Want, d.Reason, d.Text, c.st.Mode
	out.ModeSource = c.st.ModeSource
	if out.Mode == hwModeOn && !c.st.OverrideUntil.IsZero() {
		u := c.st.OverrideUntil
		out.OverrideUntil = &u
		out.OverrideMinutes = c.st.OverrideMinutes
	}
	out.OnShore = d.Shore
	out.Pending = c.pending != nil
	out.relayKnown, out.relayOn = c.lastIn.Relay.Known, c.lastIn.Relay.On
	if out.relayKnown {
		on := out.relayOn
		out.RelayOn = &on
	}
	for _, p := range c.raised {
		out.Problems = append(out.Problems, p)
	}
	// A map has no order; the tile and Mate both get the same one.
	sort.Slice(out.Problems, func(i, j int) bool { return out.Problems[i].ID < out.Problems[j].ID })
	switch {
	case d.Inactive && d.Reason == "not_set_up":
		out.State = "not_set_up"
	case d.Inactive, d.NoWrite:
		out.State = "unavailable"
	case !c.lastIn.Relay.Known:
		out.State = "unknown"
	case c.lastIn.Relay.On:
		out.State = "on"
	default:
		out.State = "off"
	}
	return out, nil
}

// ----- routes -----

func getHotWaterHandler(c echo.Context) error {
	status, err := globalHotWater.status()
	if err != nil {
		log.Printf("hot water: %v", err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Couldn't read the hot water log. See Settings > Logs."})
	}
	return c.JSON(http.StatusOK, status)
}

func putHotWaterModeHandler(c echo.Context) error {
	var req struct {
		Mode    string `json:"mode"`
		Minutes *int   `json:"minutes"`
	}
	dec := json.NewDecoder(c.Request().Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Send {\"mode\": \"on\"}, \"off\" or \"auto\"."})
	}
	switch req.Mode {
	case hwModeOn, hwModeOff, hwModeAuto:
	default:
		return c.JSON(http.StatusBadRequest, map[string]string{"field": "mode", "error": "The mode must be on, off or auto."})
	}
	minutes := 0
	if req.Minutes != nil {
		// The same range the manual-On setting allows.
		if req.Mode != hwModeOn || *req.Minutes < 1 || *req.Minutes > hotWaterManualMaxMinutes {
			return c.JSON(http.StatusBadRequest, map[string]string{"field": "minutes", "error": fmt.Sprintf("A press of On must run 1 to %d minutes, and only On takes a time.", hotWaterManualMaxMinutes)})
		}
		minutes = *req.Minutes
	}
	if err := globalHotWater.setMode(req.Mode, minutes, time.Now().UTC()); err != nil {
		if errors.Is(err, errHotWaterNotSetUp) {
			return c.JSON(http.StatusConflict, map[string]string{"error": err.Error()})
		}
		log.Printf("hot water: %v", err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Couldn't save the hot water mode. Try again; if it keeps failing, see Settings > Logs."})
	}
	return getHotWaterHandler(c)
}

// hotWaterSetup is everything about the heater that the operator chooses, in
// one body (ADR 0309): the relay and the solar chargers to watch, which are
// stored in the roles block, and the timings, which the heater's own store
// holds. The JSON is flat.
type hotWaterSetup struct {
	HotWaterRelay        string   `json:"hot_water_relay"`
	SolarChargersToWatch []string `json:"solar_chargers_to_watch"`
	hotWaterSettings
}

// rolesUnreadableError says the roles block of settings.yaml doesn't parse, as
// opposed to the file not being readable at all.
type rolesUnreadableError struct{ err error }

func (e *rolesUnreadableError) Error() string {
	return "the roles in settings.yaml can't be read: " + e.err.Error()
}

func (e *rolesUnreadableError) Unwrap() error { return e.err }

// loadHotWaterSetup reads the saved setup. A store that isn't there reads as
// the default timings, as the status route does. A roles block that doesn't
// parse is a *rolesUnreadableError, unless lenient: then it reads as nothing
// saved, and says so in the log, as the Roles save does.
func loadHotWaterSetup(settingsPath string, lenient bool) (hotWaterSetup, error) {
	setup := hotWaterSetup{hotWaterSettings: defaultHotWaterSettings(), SolarChargersToWatch: []string{}}
	if globalHotWater != nil && globalHotWater.store != nil {
		h, err := globalHotWater.store.loadSettings()
		if err != nil {
			return hotWaterSetup{}, err
		}
		setup.hotWaterSettings = h
	}
	settings, err := readSettings(settingsPath)
	if err != nil {
		return hotWaterSetup{}, fmt.Errorf("reading %s: %w", settingsPath, err)
	}
	roles, err := parseRolesBlock(settings)
	if err != nil {
		if !lenient {
			return hotWaterSetup{}, &rolesUnreadableError{err}
		}
		log.Printf("hot water: %v; treating the heater's relay and solar chargers as not saved", err)
		roles = vesselRoles{}
	}
	setup.HotWaterRelay = roles.HotWaterRelay
	if roles.SolarChargersToWatch != nil {
		setup.SolarChargersToWatch = roles.SolarChargersToWatch
	}
	return setup, nil
}

func getHotWaterSetupHandler(c echo.Context) error {
	setup, err := loadHotWaterSetup(getEnv("SETTINGS_FILE", "../settings.yaml"), false)
	if err != nil {
		log.Printf("hot water: %v", err)
		var unreadable *rolesUnreadableError
		if errors.As(err, &unreadable) {
			return c.JSON(http.StatusInternalServerError, map[string]string{"error": "The saved roles can't be read, so the hot water setup can't be shown (" + unreadable.err.Error() + "). Saving the Roles page again replaces them."})
		}
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "The hot water setup can't be read. See Settings > Logs."})
	}
	return c.JSON(http.StatusOK, setup)
}

// putHotWaterSetupHandler saves the whole setup or none of it: every check runs
// before the first write.
func putHotWaterSetupHandler(c echo.Context) error {
	if globalHotWater == nil || globalHotWater.store == nil {
		return c.JSON(http.StatusServiceUnavailable, map[string]string{"error": "The hot water heater isn't available."})
	}
	settingsPath := getEnv("SETTINGS_FILE", "../settings.yaml")
	// The saved values are the starting point, so a page that leaves one out
	// keeps it.
	setup, err := loadHotWaterSetup(settingsPath, true)
	if err != nil {
		log.Printf("hot water: %v", err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "The hot water setup can't be read. See Settings > Logs."})
	}
	savedRelay := setup.HotWaterRelay
	savedTimings := setup.hotWaterSettings
	dec := json.NewDecoder(c.Request().Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&setup); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid request payload"})
	}
	if field, msg := setup.hotWaterSettings.validate(); field != "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"field": field, "error": msg})
	}
	// The same shape rules the Roles page applied to these two fields.
	picked := normalizeVesselRoles(vesselRoles{HotWaterRelay: setup.HotWaterRelay, SolarChargersToWatch: setup.SolarChargersToWatch})
	if invalid := validateVesselRoles(picked, nil, nil); invalid != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"field": strings.TrimPrefix(invalid.Field, "roles."), "error": invalid.Message})
	}
	// A relay being chosen must take commands. An unchanged one is not asked
	// again, so an unreachable SignalK doesn't block a change of timing.
	if picked.HotWaterRelay != "" && picked.HotWaterRelay != savedRelay {
		writable, err := hotWaterRelayCheck(picked.HotWaterRelay)
		if err != nil {
			return c.JSON(http.StatusBadGateway, map[string]string{"field": "hot_water_relay", "error": "Couldn't check that switch with SignalK: " + err.Error()})
		}
		if !writable {
			return c.JSON(http.StatusBadRequest, map[string]string{"field": "hot_water_relay", "error": "SignalK doesn't accept commands for that switch, so Helmcentral can't switch the heater with it."})
		}
	}
	setup.HotWaterRelay, setup.SolarChargersToWatch = picked.HotWaterRelay, picked.SolarChargersToWatch
	if setup.SolarChargersToWatch == nil {
		setup.SolarChargersToWatch = []string{}
	}

	// The timings go first and the roles second, so a failure of the second
	// write can be undone by putting the first back. Either both are saved or
	// neither is, unless the undo itself fails, which is logged.
	if err := globalHotWater.setSettings(setup.hotWaterSettings, time.Now().UTC()); err != nil {
		log.Printf("hot water: %v", err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Couldn't save the hot water settings. Try again; if it keeps failing, see Settings > Logs."})
	}
	if err := writeHotWaterRoles(settingsPath, picked); err != nil {
		log.Printf("hot water: %v", err)
		if rerr := globalHotWater.setSettings(savedTimings, time.Now().UTC()); rerr != nil {
			log.Printf("hot water: could not put the previous timings back after the roles failed to save: %v", rerr)
		}
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Couldn't save the hot water setup. Try again; if it keeps failing, see Settings > Logs."})
	}
	return c.JSON(http.StatusOK, setup)
}

// writeHotWaterRoles changes the heater's two roles and nothing else in the
// roles block. Storage stays in roles so that every other reader of them keeps
// working.
func writeHotWaterRoles(settingsPath string, picked vesselRoles) error {
	settingsWriteMu.Lock()
	defer settingsWriteMu.Unlock()
	settings, err := readSettings(settingsPath)
	if err != nil {
		return fmt.Errorf("reading %s: %w", settingsPath, err)
	}
	// Read again under the lock, so a settings save that landed since the
	// handler first looked is not undone. A block that doesn't parse is treated
	// as nothing saved, as the Roles save does.
	roles, err := parseRolesBlock(settings)
	if err != nil {
		log.Printf("hot water: %v; replacing the roles block with the heater's two fields", err)
		roles = vesselRoles{}
	}
	roles.HotWaterRelay = picked.HotWaterRelay
	roles.SolarChargersToWatch = picked.SolarChargersToWatch
	block, err := rolesBlockMap(roles)
	if err != nil {
		return err
	}
	settings["roles"] = block
	if err := writeSettings(settingsPath, settings); err != nil {
		return fmt.Errorf("saving the hot water roles: %w", err)
	}
	return nil
}

// hotWaterRoutes returns the /api routes for the hot water heater.
func hotWaterRoutes() []apiRoute {
	return []apiRoute{
		{http.MethodGet, "/api/hot-water", tierRead, getHotWaterHandler},
		{http.MethodPut, "/api/hot-water/mode", tierWrite, putHotWaterModeHandler},
		{http.MethodGet, "/api/hot-water/setup", tierRead, getHotWaterSetupHandler},
		{http.MethodPut, "/api/hot-water/setup", tierAdmin, putHotWaterSetupHandler},
	}
}
