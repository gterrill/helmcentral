package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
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

Nothing acts until the operator chooses the heater's switch in the hot water
setup (Settings > Hot water, or Set up on the tile). The switch is an equipment
item and the heater role holds its id. The agreed rules and the reasons are in
docs/adr/0307, docs/adr/0309 and docs/adr/0311.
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

	hotWaterPutProblemID    = "hot-water-put"
	hotWaterLeftOnProblemID = "hot-water-left-on"
	hotWaterNotifyBasePath  = "notifications.helmcentral.hotWater."
)

// hwWiringSource is one reading the controller watches.
type hwWiringSource struct {
	Path  string
	Label string
	// Unresolved is a watched solar item that has no solar source, or is no item.
	// It has no Path; Why says which, to finish "<Label> ...".
	Unresolved bool
	Why        string
	// ItemID is the watched item, set when Unresolved.
	ItemID string
}

// hwWiring is where the readings live, resolved from the roles and the
// vessel. An empty RelayPath means the heater isn't set up.
type hwWiring struct {
	RelayPath string
	// LegacyRelayPath is the relay path an older version stored. It is never
	// run. The controller uses it once, to switch the heater off if it was
	// left on across the upgrade.
	LegacyRelayPath string
	ShorePath       string
	ShoreLabel      string
	Sources         []hwWiringSource
	Alternators     []hwWiringSource
	SocPath         string
	// HeaterName is the heater item's name, for the words of its alarms.
	HeaterName string
	// HeaterID is the heater item's id: every hot water alarm is on that item.
	HeaterID string
	// TemperaturePath is the leaf of the heater item's temperature sensor. It is
	// empty when the item holds none, and then nothing about a sensor is shown
	// or raised.
	TemperaturePath string
	// OnCircuit says the heater item has been made a circuit, which one switch
	// would switch with everything else on it. The relay path is kept, so the
	// switch is not let go; the rules just don't write it.
	OnCircuit bool
	// OnPump says the heater item has been made a pump. The rules put no time
	// limit on what they switch, so they don't write a pump's switch either; the
	// relay path is kept, and when the heater moves to another switch the pump's
	// is not sent an Off: on some pump switches any press is a toggle, so an Off
	// sent to a stopped pump would start it.
	OnPump bool
	// PumpSwitches is the switch of every pump item. An Off still waiting for one
	// is dropped, for the same reason (dropPumpOffsLocked).
	PumpSwitches []string
}

type hwPending struct {
	want bool
	at   time.Time
	text string
	cmd  *hwSentCmd
}

// hwSentCmd is the last command sent to one switch: what it asked and when it
// was sent or last answered. A command may still land after its answer, or
// after the switch was let go of, so a relay that then follows it is our own
// command and not a hand on the switch.
type hwSentCmd struct {
	want bool
	at   time.Time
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
	location func(t telemetryReader) *time.Location

	// now is the clock. A write's answer is stamped when it returns, not when
	// its tick began.
	now func() time.Time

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

	// temperature is what the heater's sensor read on the last tick. The sensor
	// never decides anything (hotWaterTemperature).
	temperature hwTemperature
	// heaterID is the heater item's id as of the last tick: every alarm the
	// controller raises is on that item. Empty when no heater is set up.
	heaterID string

	// ctlProblem is the standing problem of a write that failed or went
	// unanswered; it clears when a write is next seen on the relay.
	ctlProblem *hwProblem

	// pendingOff holds the switches the heater was let go of whose Off is not
	// confirmed yet, each with its own offState. A path in it is what pending
	// means. It is kept in the store, so a restart keeps trying. startChecked is
	// whether the once-only upgrade switch-off has been considered.
	pendingOff map[string]*offState
	// offsOut counts the Off commands to each switch that have been sent and not
	// answered. It lives apart from pendingOff, whose entry is dropped when the
	// switch becomes the heater's again while its Off is still out.
	offsOut      map[string]int
	startChecked bool
	// lastSent is the last command sent to each switch (noteSentLocked).
	lastSent map[string]*hwSentCmd
	// queueFailed is set while a let-go Off could not be stored, so the failure
	// is logged once and not on every tick.
	queueFailed bool
	// pendingOffStale is set while the stored pending-off list still holds a
	// path retryOffLocked dropped, because saving the shorter list failed.
	pendingOffStale bool
	// puttingPath is the switch the write in flight (putting) is going to.
	puttingPath string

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
		now:          time.Now,
		read:         func() telemetryReader { return globalSignalKSnapshot.liveSelfTelemetry(time.Now().UTC()) },
		wiring:       func() (hwWiring, error) { return loadHotWaterWiring(settingsPath) },
		writable:     hotWaterRelayWritable,
		put:          hotWaterPutRelay,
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
	w := hwWiring{SocPath: vessel.houseBankSocPath()}
	if settings, err := readSettings(settingsPath); err == nil {
		// Not a relay to run: only the one that may have been left on.
		if old := noteOldHotWaterRelay(settings); hotWaterRelayRe.MatchString(old) && plainPathSegments(old) {
			w.LegacyRelayPath = old
		}
	}
	if it, ok := heaterSwitchItem(vessel, items); ok {
		w.RelayPath = it.Source + ".state"
		w.HeaterName = it.Name
		w.HeaterID = it.ID
		// A circuit keeps its relay path, so the switch is not let go, but the rules
		// don't write it (hotWaterCircuitProblem).
		w.OnCircuit = it.Kind == profileKindCircuit
		w.OnPump = it.Kind == profileKindPump
		if src, ok := heaterTemperatureSource(it.ID, items); ok {
			w.TemperaturePath = src + ".temperature"
		}
	}
	for _, it := range items {
		if it.Group == sourceSwitch && it.Kind == profileKindPump {
			w.PumpSwitches = append(w.PumpSwitches, it.Source)
		}
	}
	if id := vessel.Electrical.ShoreChargerInstance; id != "" && alternatorInstanceIDRe.MatchString(id) {
		w.ShorePath = "electrical.chargers." + id + ".chargingMode"
		w.ShoreLabel = "The shore charger"
	}
	byID := solarItemsByID(items)
	for _, id := range roles.SolarItemsToWatch {
		src, err := solarWiringSource(id, byID)
		if err != nil {
			return hwWiring{}, err
		}
		w.Sources = append(w.Sources, src)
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

// solarItemsByID is what the heater's solar list looks items up in: each item
// by id, by its solar row when it holds one, else by its first row, so an item
// that holds no solar source is told apart from one that doesn't exist.
func solarItemsByID(items []sourceItem) map[string]sourceItem {
	holdings := holdingsByID(items)
	out := make(map[string]sourceItem, len(holdings))
	for id := range holdings {
		if it, ok := holdings.in(id, sourceSolar); ok {
			out[id] = it
		} else if it, ok := holdings.first(id); ok {
			out[id] = it
		}
	}
	return out
}

// solarWiringSource is what the heater reads for one watched solar item. An
// item that owns a solar source gives that source's operation mode; anything
// else is returned unresolved, so the rules hold off and say which item it is.
// An entry with no name to show has no Label.
// An item with no source at all is not in items, so it is looked up on its own.
func solarWiringSource(id string, items map[string]sourceItem) (hwWiringSource, error) {
	if it, ok := items[id]; ok {
		if src, solar := solarSourceOf(it); solar {
			return hwWiringSource{Path: src + ".operationMode", Label: it.Name}, nil
		}
		return hwWiringSource{Label: it.Name, ItemID: id, Unresolved: true, Why: "has no solar charger source"}, nil
	}
	if globalDocumentStore == nil {
		return hwWiringSource{ItemID: id, Unresolved: true, Why: "is no longer an equipment item"}, nil
	}
	item, err := globalDocumentStore.GetEquipment(id)
	if errors.Is(err, errEquipmentNotFound) {
		return hwWiringSource{ItemID: id, Unresolved: true, Why: "is no longer an equipment item"}, nil
	}
	if err != nil {
		// Not masked: the entry is unresolved, which holds spare solar off and
		// raises its alarm, while the rest of the controller keeps running.
		log.Printf("ERROR hot water: reading solar item %s: %v", id, err)
		return hwWiringSource{ItemID: id, Unresolved: true, Why: "could not be read"}, nil
	}
	return hwWiringSource{Label: item.Name, ItemID: id, Unresolved: true, Why: "has no solar charger source"}, nil
}

// heaterSwitchItem is the switch item the heater role holds, when the role
// names an item that still owns a switch.
func heaterSwitchItem(vessel vesselView, items []sourceItem) (sourceItem, bool) {
	id := vessel.RoleItems["hot_water_heater"]
	if id == "" {
		return sourceItem{}, false
	}
	// A switch held by a generator item is the GX generator service's relay, never
	// the heater's: Helmcentral does not write it (ADR 0314).
	if holdsGenerator(holdingsByID(items), id) {
		return sourceItem{}, false
	}
	for _, it := range items {
		if it.ID == id && it.Group == sourceSwitch {
			return it, true
		}
	}
	return sourceItem{}, false
}

// heaterTemperatureSource is the temperature sensor the heater item holds, from
// the row of that item in the temperature group. An item with no sensor has no
// such row, and a sensor on another item is not the heater's.
func heaterTemperatureSource(id string, items []sourceItem) (string, bool) {
	for _, it := range items {
		if it.ID == id && it.Group == sourceTemperature && it.Source != "" {
			return it.Source, true
		}
	}
	return "", false
}

// oldRelayLog remembers which stored relay paths have been reported, so each is
// logged once.
var oldRelayLog = struct {
	mu   sync.Mutex
	seen map[string]bool
}{seen: map[string]bool{}}

// noteOldHotWaterRelay logs, once per value, a relay path left in the roles
// block by a version that stored the switch's path instead of an item. It is
// ignored: the operator chooses the heater's switch again (ADR 0311).
//
// It returns the path, so the controller can switch that relay off once if the
// heater was left on by the version that stored it.
func noteOldHotWaterRelay(settings map[string]any) string {
	block, ok := settings["roles"].(map[string]any)
	if !ok {
		return ""
	}
	path, _ := block["hot_water_relay"].(string)
	if path = strings.TrimSpace(path); path == "" {
		return ""
	}
	oldRelayLog.mu.Lock()
	defer oldRelayLog.mu.Unlock()
	if !oldRelayLog.seen[path] {
		oldRelayLog.seen[path] = true
		log.Printf("hot water: the saved relay path %s is no longer used; choose the heater's switch under Settings > Hot water", path)
	}
	return path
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

// hotWaterRelayCheck is how a save checks the heater's switch; tests replace it.
var hotWaterRelayCheck = hotWaterRelayWritable

// heaterSwitchProblem checks that source is a switch SignalK accepts commands
// for. It returns 0 when it is, else the HTTP status to refuse with (400 for a
// source that cannot switch the heater, 502 when SignalK cannot be asked) and
// the words for the operator. Every save that gives the heater a switch asks
// it: choosing the item, editing its source, a swap or a move (ADR 0311).
func heaterSwitchProblem(source string) (int, string) {
	if group, _, ok := parseSource(source); !ok || group != sourceSwitch {
		return http.StatusBadRequest, "The hot water heater needs a switch, and " + source + " is not one."
	}
	writable, err := hotWaterRelayCheck(source + ".state")
	if err != nil {
		return http.StatusBadGateway, "Couldn't check that switch with SignalK: " + err.Error()
	}
	if !writable {
		return http.StatusBadRequest, "SignalK doesn't accept commands for that switch, so Helmcentral can't switch the heater with it."
	}
	return 0, ""
}

// errSwitchHolderUnread is the refusal when the equipment items cannot be read
// to find who holds a switch.
var errSwitchHolderUnread = errors.New("could not read the equipment items")

// unreadOffLog makes the one log line for an OFF write that went ahead because
// the items could not be read.
var unreadOffLog sync.Once

// refuseGeneratorSwitchWrite refuses a write to a switch that a generator item
// holds. The GX generator service drives the generator's start relay from
// manualStart, so a write from here would fight it. A start from the panel or
// the generator's own button is seen through the AC meter, not by writing the
// relay. This is the one place every switch write passes (ADR 0314, PR 8d).
func refuseGeneratorSwitchWrite(statePath string) error {
	refs, err := listEquipmentRefs()
	if err != nil {
		return fmt.Errorf("%w to check who holds %s: %v", errSwitchHolderUnread, statePath, err)
	}
	ix := newEquipmentIndex(refs, nil)
	holder, found := ix.holderOfPath(statePath)
	if !found || holder.group != sourceSwitch {
		return nil
	}
	item := holder.item
	if item.isGenerator() {
		return fmt.Errorf("%s is the start relay of %q, a generator. The GX generator service drives it, so Helmcentral never writes it", statePath, item.Name)
	}
	return nil
}

// hotWaterPutRelay writes the relay with the login Helmcentral holds.
func hotWaterPutRelay(path string, want bool) error {
	if !hotWaterRelayRe.MatchString(path) || !plainPathSegments(path) {
		return fmt.Errorf("%q is not a switch state path", path)
	}
	if err := refuseGeneratorSwitchWrite(path); err != nil {
		// Switching the heater OFF is never blocked by a failed read: a heater
		// left on is worse than an unchecked off. Who may hold the relay is
		// checked when the role is saved. A relay known to be a generator's is
		// refused either way.
		if want || !errors.Is(err, errSwitchHolderUnread) {
			return err
		}
		unreadOffLog.Do(func() {
			log.Printf("hot water: switching off %s without checking who holds it: %v", path, err)
		})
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
	pending, err := c.store.loadPendingOff()
	if err != nil {
		return err
	}
	c.st, c.write = saved.state()
	c.saved = saved
	c.cfg = settings.config()
	c.pendingOff = map[string]*offState{}
	for _, p := range pending {
		// Not confirmed before the restart, so the alarm stays up until it is.
		c.pendingOff[p] = &offState{failed: "not confirmed before the last restart"}
	}
	c.loaded = true
	return nil
}

// offState is what one switch waiting to be switched Off carries. failed says
// why the last try failed, and a switch with a reason keeps the "may still be
// on" alarm raised, unless the switch reads off. busy marks a try in flight.
//
// SignalK answers 202 for a command it has only accepted, so an accepted Off
// is not a confirmed one: accepted holds when the Off was accepted and the
// switch is being followed until it reads off (zero once that times out).
// everAccepted says an Off has been accepted since the switch was queued: only
// then does a reading of off let the switch go, since an earlier reading may
// predate an On. readsOff is the latest reading (unknown counts as not off).
// next and delay are the switch's own backoff.
type offState struct {
	failed       string
	busy         bool
	cmd          *hwSentCmd // the Off in flight
	accepted     time.Time
	everAccepted bool
	readsOff     bool
	next         time.Time
	delay        time.Duration
}

// nextBackoff is the wait after a failure: 30 seconds the first time, then
// double the last, up to ten minutes.
func nextBackoff(prev time.Duration) time.Duration {
	if prev > 0 {
		return min(2*prev, hotWaterWriteBackoffMax)
	}
	return hotWaterWriteBackoffFirst
}

// hwRefused reports whether SignalK refused the command's login.
func hwRefused(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "status 401") || strings.Contains(err.Error(), "status 403"))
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

// hwTemperature is what the heater's tank sensor read: Fitted says the heater
// item holds one, Fresh that it gave a number no older than the stale setting.
type hwTemperature struct {
	Fitted bool
	Fresh  bool
	Kelvin float64
}

// hotWaterTemperature reads the heater's tank sensor for the tile. A heater
// with no sensor has no reading. A sensor that is absent, null or older than the
// stale setting has Fresh false and the tile shows a dash. A quiet sensor is no
// alarm of the controller's: the sensor is one of the heater item's sources, so
// the general "<Item> Temperature Sensor Silent" alarm covers it (ADR 0314). It
// is a reading for the tile only: the rules never see it, so a quiet sensor does
// not change what the heater does.
func hotWaterTemperature(t telemetryReader, w hwWiring, cfg hwConfig) hwTemperature {
	if w.TemperaturePath == "" {
		return hwTemperature{}
	}
	out := hwTemperature{Fitted: true}
	if n, ok := t.Number(w.TemperaturePath); ok && n.AgeKnown && n.Age <= cfg.StaleAfter {
		out.Fresh, out.Kelvin = true, n.Value
	}
	return out
}

// readSource reads one charge-mode leaf and the name the operator knows it by.
func (c *hotWaterController) readSource(t telemetryReader, src hwWiringSource) hwSource {
	if src.Unresolved {
		return hwSource{ID: "item:" + src.ItemID, Label: src.Label, Why: src.Why, Unresolved: true}
	}
	s := t.Sample(src.Path)
	stage, _ := s.Value.(string)
	return hwSource{ID: src.Path, Label: src.Label, Reading: hwReading{Present: s.Present, Stage: stage, Age: s.Age, AgeKnown: s.AgeKnown}}
}

func (c *hotWaterController) readInput(t telemetryReader, w hwWiring, now time.Time) hwInput {
	in := hwInput{}
	if w.RelayPath != "" {
		in.Relay.Set, in.Relay.Path = true, w.RelayPath
		in.Relay.OnCircuit, in.Relay.OnPump, in.Relay.Name = w.OnCircuit, w.OnPump, w.HeaterName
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
		// What the sensor last read is no longer known to be current.
		c.temperature.Fresh = false
		return nil
	}
	c.pruneSentLocked(now)
	if c.relayPath == "" && c.st.RelayPath != "" && c.st.RelayPath != w.RelayPath &&
		!(w.RelayPath == "" && c.st.RelayPath == w.LegacyRelayPath) {
		// The switch the heater ran on before the restart is not the heater's now:
		// it was changed or cleared while the program was stopped. It is let go of
		// like one changed while running. When its Off can't be stored the saved
		// switch is kept, and the next tick tries again.
		// A circuit's switch is never sent an Off: it would switch off everything
		// else on the circuit. Nor is a pump's, which an Off could start.
		if !c.st.RelayNoOff {
			if err := c.queueOffLocked(c.st.RelayPath, now); err != nil {
				return nil
			}
		}
		c.write = hwWriteRecord{}
		c.forgetRelayLocked()
	}
	if w.RelayPath != c.relayPath {
		// Another relay, or none: nothing sent or waited for belongs to this one.
		// The first tick after a load has no relay yet, so it only adopts the
		// path and keeps the saved write record.
		if c.relayPath != "" {
			// The heater is not left running on a switch nobody manages any more.
			// Whatever it reads, it gets one Off: an On may be in flight, given
			// up on, or the switch may be unreadable. When the Off can't be stored
			// nothing changes, and the next tick tries again.
			if !c.st.RelayNoOff {
				if err := c.queueOffLocked(c.relayPath, now); err != nil {
					return nil
				}
			}
			c.pending, c.timedOut, c.ctlProblem = nil, nil, nil
			c.write = hwWriteRecord{}
			c.forgetRelayLocked()
		}
		c.relayPath = w.RelayPath
		c.st.RelayNoOff = false
		// A command of ours to this switch may still land.
		c.adoptLateLocked(w.RelayPath, now)
	}
	// A circuit's switch is spared its Off because other loads share it, and a
	// pump's because an Off can be a toggle that starts it (ADR 0319).
	c.st.RelayNoOff = (w.OnCircuit || w.OnPump) && w.RelayPath != ""
	if !c.startChecked {
		c.startChecked = true
		// An upgrade drops the stored relay path. If the saved state says the
		// heater was on (the last command was On, or it was switched on by hand
		// at its own switch, whatever its timer says now), switch that relay off
		// once, so the heater isn't left running. The saved state is cleared and
		// stored, so the next start does not do it again. The live reading of the
		// old relay is not used: the operator may use it for something else now.
		// When the Off can't be stored the saved state is kept and the check is
		// tried again next tick.
		if w.RelayPath == "" && w.LegacyRelayPath != "" {
			commanded := c.write.Want && !c.write.At.IsZero()
			byHand := c.st.Mode == hwModeOn
			if commanded || byHand {
				if err := c.queueOffLocked(w.LegacyRelayPath, now); err != nil {
					c.startChecked = false
				} else {
					c.write = hwWriteRecord{}
					c.forgetRelayLocked()
					c.st.Mode, c.st.ModeSource = hwModeAuto, ""
					c.st.OverrideUntil, c.st.OverrideMinutes = time.Time{}, 0
				}
			}
		}
	}
	t := c.read()
	c.dropPumpOffsLocked(w.PumpSwitches, now)
	c.retryOffLocked(t, now)
	in := c.readInput(t, w, now)
	var loc *time.Location
	if in.Relay.Set {
		loc = c.location(t)
	}
	c.temperature = hotWaterTemperature(t, w, c.cfg)
	c.heaterID = w.HeaterID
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
			c.forgetSentLocked(w.RelayPath, c.pending.cmd) // seen followed: nothing is left to land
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
			c.event(now, word, "Heater switched "+word+", by an earlier command from Helmcentral.")
			if cmd := c.lastSent[lt.path]; cmd != nil && cmd.want == lt.want {
				c.forgetSentLocked(lt.path, cmd)
			}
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

	if !d.Inactive && !d.NoWrite && in.Relay.Known && c.pending == nil && !c.putting && d.Want != in.Relay.On && !now.Before(c.write.BackoffUntil) && c.offsOut[w.RelayPath] == 0 {
		// A late command is kept only while the relay reads the other way from
		// it, and a write is sent only when the relay reads the other way from the
		// write. So the two ask for the same thing, and this write's pending
		// covers the late one: clearing timedOut here loses nothing.
		c.pending = &hwPending{want: d.Want, at: now, text: d.Text, cmd: c.noteSentLocked(w.RelayPath, d.Want, now)}
		c.timedOut = nil
		c.putting, c.puttingPath = true, w.RelayPath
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

// forgetRelayLocked drops what the rules last saw of the heater's switch. Once a
// switch is let go, choosing it again starts from nothing, so a reading that
// differs from the last one is not taken for a hand on the switch.
func (c *hotWaterController) forgetRelayLocked() {
	c.st.RelayPath, c.st.RelaySeen, c.st.RelayOn = "", false, false
}

// queueOffLocked notes that a relay the controller no longer manages must be
// switched Off, whatever it reads. The path is saved before anything is sent,
// so a restart can't lose it. The tick then sends the command, and sends it
// again until the switch has been sent an Off and reads off (retryOffLocked).
//
// The switch always gets a fresh offState, so an Off accepted in an earlier
// spell (the heater moved away, came back, and moved away again) does not count
// for this one. A reason from an earlier try is kept, so a standing alarm does
// not blink.
//
// It returns the error of the save. Then nothing is queued, in memory or in the
// store, and the caller keeps what it had so the next tick tries again.
func (c *hotWaterController) queueOffLocked(path string, now time.Time) error {
	if c.pendingOff == nil {
		c.pendingOff = map[string]*offState{}
	}
	old := c.pendingOff[path]
	fresh := &offState{}
	if old != nil {
		fresh.failed = old.failed
	}
	c.pendingOff[path] = fresh
	if err := c.savePendingOffLocked(); err != nil {
		if old != nil {
			c.pendingOff[path] = old
		} else {
			delete(c.pendingOff, path)
		}
		if !c.queueFailed {
			c.queueFailed = true
			log.Printf("hot water: could not store that %s must be switched off, so nothing is sent yet: %v", path, err)
		}
		return err
	}
	c.queueFailed = false
	c.event(now, "off", "Switching the heater off: its switch is no longer set.")
	log.Printf("hot water: switching %s off, because it is no longer the heater's switch", path)
	return nil
}

// noteSentLocked records a command about to be sent to path, and returns the
// record so the answer can refresh it.
func (c *hotWaterController) noteSentLocked(path string, want bool, now time.Time) *hwSentCmd {
	if c.lastSent == nil {
		c.lastSent = map[string]*hwSentCmd{}
	}
	cmd := &hwSentCmd{want: want, at: now}
	c.lastSent[path] = cmd
	return cmd
}

// answeredLocked is the answer to a command: its time moves to now, since it
// may land any time after, unless SignalK refused it, which is definite.
func (c *hotWaterController) answeredLocked(path string, cmd *hwSentCmd, err error, now time.Time) {
	if cmd == nil || c.lastSent[path] != cmd {
		return // a newer command to this switch has taken its place
	}
	if hwRefused(err) {
		delete(c.lastSent, path)
		return
	}
	cmd.at = now
}

// forgetSentLocked drops cmd as path's last command, once the switch has been
// seen to follow it. A newer command to the same path is left alone, and an
// answer that arrives later finds nothing to refresh (answeredLocked).
func (c *hotWaterController) forgetSentLocked(path string, cmd *hwSentCmd) {
	if cmd != nil && c.lastSent[path] == cmd {
		delete(c.lastSent, path)
	}
}

// pruneSentLocked forgets commands too old to land.
func (c *hotWaterController) pruneSentLocked(now time.Time) {
	for p, cmd := range c.lastSent {
		if now.Sub(cmd.at) > hotWaterLateEchoWindow {
			delete(c.lastSent, p)
		}
	}
}

// adoptLateLocked is called when path is the heater's switch and a command of
// ours to it may still be on its way: the last one sent, within the window,
// that the switch does not already read. The relay then following it is that
// command's echo, so it is kept as the late write. Commands older than the
// window are forgotten.
func (c *hotWaterController) adoptLateLocked(path string, now time.Time) {
	c.pruneSentLocked(now)
	cmd := c.lastSent[path]
	if cmd == nil || path != c.relayPath {
		return
	}
	if on, known := c.read().Bool(path); known && on == cmd.want {
		return
	}
	c.timedOut = &hwTimedOut{path: path, want: cmd.want, at: cmd.at}
}

// failOffLocked records that an Off did not take, raises the alarm, and backs
// the next try off like a failed write: 30 seconds, doubling to ten minutes.
// There is no giving up: the alarm stays while the switch can't be confirmed off.
func (c *hotWaterController) failOffLocked(path string, st *offState, reason string, now time.Time) {
	st.delay = nextBackoff(st.delay)
	st.next = now.Add(st.delay)
	if st.failed != reason {
		log.Printf("hot water: could not switch %s off: %s. Trying again.", path, reason)
	}
	st.failed = reason
}

func (c *hotWaterController) savePendingOffLocked() error {
	paths := make([]string, 0, len(c.pendingOff))
	for p := range c.pendingOff {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	return c.store.savePendingOff(paths)
}

// dropPumpOffsLocked forgets a waiting Off for a switch that is a pump's now: on
// some pump switches any press is a toggle, so the Off could start the pump. It
// runs before every retry, so none goes out once the item is a pump.
func (c *hotWaterController) dropPumpOffsLocked(switches []string, now time.Time) {
	for _, source := range switches {
		path := source + ".state"
		if c.pendingOff[path] == nil {
			continue
		}
		delete(c.pendingOff, path)
		c.pendingOffStale = true // retryOffLocked stores the shorter list
		c.event(now, "off", "Not switching the heater's old switch off: it's a pump's switch now.")
		log.Printf("hot water: %s is a pump's switch now, so it is no longer waiting to be switched off", path)
	}
}

// retryOffLocked sends Off to every switch still waiting for it, on its own
// goroutine. A switch drops off the list when the heater is set to use it
// again, or when an Off has been accepted since it was queued and it reads off
// now. A reading of off alone is not enough: it may predate an On that is still
// to land, and a restart forgets what was accepted, so the Off goes out again.
//
// SignalK answers 202 to a command it has only accepted, so an accepted Off
// keeps the switch waiting until it reads off. One that has not read off within
// hotWaterEchoTimeout, or can't be read at all, is a failure, as a refused Off
// is. Each switch backs off on its own (failOffLocked); the first try is at
// once, also after a restart. A failed try on a switch that reads off keeps
// retrying quietly (leftOnProblem).
//
// Each switch has at most one try in flight, but tries to different switches
// overlap. No Off is sent while a write to the same switch is still out, so an
// accepted Off is always later than any On to that switch. This runs before
// syncAlarmsLocked in the same tick, so the alarm sees this tick's reading.
func (c *hotWaterController) retryOffLocked(t telemetryReader, now time.Time) {
	changed := false
	for path, st := range c.pendingOff {
		on, known := t.Bool(path)
		if c.relayPath == path {
			log.Printf("hot water: %s is the heater's switch again, so it is no longer waiting to be switched off", path)
			delete(c.pendingOff, path)
			changed = true
			continue // an Off of ours that lands later was kept by adoptLateLocked
		}
		st.readsOff = known && !on
		if c.putting && c.puttingPath == path {
			continue // an On to this switch is still out: wait for it to land
		}
		if st.everAccepted && st.readsOff {
			log.Printf("hot water: %s reads off, so it is no longer waiting to be switched off", path)
			delete(c.pendingOff, path)
			if cmd := c.lastSent[path]; cmd != nil && !cmd.want {
				c.forgetSentLocked(path, cmd) // the Off was followed
			}
			changed = true
			continue
		}
		if !st.accepted.IsZero() {
			if now.Sub(st.accepted) <= hotWaterEchoTimeout {
				continue // accepted: wait for the switch to follow
			}
			st.accepted = time.Time{}
			c.failOffLocked(path, st, "the switch did not read off after the command", now)
		}
		if st.busy || now.Before(st.next) {
			continue
		}
		st.busy = true
		st.cmd = c.noteSentLocked(path, false, now)
		if c.offsOut == nil {
			c.offsOut = map[string]int{}
		}
		c.offsOut[path]++
		c.wg.Add(1)
		go c.doOff(path, st)
	}
	if changed || c.pendingOffStale {
		if err := c.savePendingOffLocked(); err != nil {
			// The stored list still names a path dropped here. It is saved again on
			// the next tick, until it sticks; the failure is logged once.
			if !c.pendingOffStale {
				log.Printf("hot water: could not store the shorter list of switches to switch off, will try again: %v", err)
			}
			c.pendingOffStale = true
		} else {
			c.pendingOffStale = false
		}
	}
}

// doOff is one try at switching a let-go relay Off. A failure is logged when
// its reason changes, not on every tick, and keeps the alarm raised. Accepted
// is not confirmed: the tick drops the switch when it reads off.
//
// st is the offState the try was started for. If the switch was dropped while
// the command was out, or let go of again since (a new offState), the answer
// belongs to an older request and is ignored.
func (c *hotWaterController) doOff(path string, st *offState) {
	defer c.wg.Done()
	err := c.put(path, false)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.offsOut[path] > 1 {
		c.offsOut[path]--
	} else {
		delete(c.offsOut, path)
	}
	st.busy = false
	now := c.now() // when the answer came, not when the tick began
	c.answeredLocked(path, st.cmd, err, now)
	if c.pendingOff[path] != st {
		// The switch was dropped from the list while the Off was out. If it is the
		// heater's again and has not gone off yet, this Off may still land.
		if path == c.relayPath && c.pending == nil {
			c.adoptLateLocked(path, now)
		}
		return
	}
	if err != nil {
		c.failOffLocked(path, st, err.Error(), now)
		return
	}
	log.Printf("hot water: asked %s to switch off", path)
	st.accepted, st.everAccepted = now, true
}

// leftOnProblem is the standing alarm while any let-go switch may still be on:
// a try has failed and the switch does not currently read off. A switch that
// can't be read counts as not off. A restart sets the reason on every saved
// path, so the alarm rises after one only if the switch does not read off.
func (c *hotWaterController) leftOnProblem() *hwProblem {
	var names []string
	for path, st := range c.pendingOff {
		if st.failed == "" || st.readsOff {
			continue
		}
		names = append(names, strings.TrimSuffix(strings.TrimPrefix(path, "electrical.switches."), ".state"))
	}
	if len(names) == 0 {
		return nil
	}
	sort.Strings(names)
	return &hwProblem{
		ID:    hotWaterLeftOnProblemID,
		Title: "Hot Water Heater May Still Be On",
		Body:  "Helmcentral couldn't switch off the old hot water switch (" + strings.Join(names, ", ") + "). It may still be on.",
	}
}

// failWriteLocked holds the problem and backs off: 30 seconds after the first
// failure, doubling to ten minutes while it keeps failing. A write seen on the
// relay starts it over.
func (c *hotWaterController) failWriteLocked(now time.Time, p hwProblem, eventText string) {
	delay := nextBackoff(c.write.BackoffDelay)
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
	answered := c.now()
	c.answeredLocked(path, sent.cmd, err, answered)
	if path != c.relayPath {
		// The switch stopped being the heater's while the write was out. It must
		// not be recorded against the new one. The tick queued the old switch for
		// an Off when it changed, and held that Off back until this write ended.
		if err != nil {
			log.Printf("hot water: write to %s failed after it was given up on: %v", path, err)
		}
		return
	}
	if err == nil {
		c.write.Want, c.write.At = want, now
		c.persistLocked()
		if c.pending == nil {
			// Not waited for any more: the relay may still follow it.
			c.adoptLateLocked(path, answered)
		}
		return
	}
	if c.pending != sent {
		// The echo timeout already counted this write, or it was replaced.
		log.Printf("hot water: write to %s failed after it was given up on: %v", path, err)
		if c.pending == nil {
			c.adoptLateLocked(path, answered)
		}
		return
	}
	c.pending = nil
	refused := hwRefused(err)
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

// notifyKey turns an id into the last part of a notification path: letters and
// digits stay, anything else becomes an underscore.
func notifyKey(id string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '_'
	}, id)
}

func hotWaterNotifyPath(id string) string {
	return hotWaterNotifyBasePath + notifyKey(strings.TrimPrefix(id, hotWaterRuleKey))
}

func hotWaterAlarmEvent(kind string, p hwProblem, itemID string, now time.Time) alarmEvent {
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
	status := alarmStatus{RuleID: p.ID, Label: p.Title, Path: path, Phase: phase, State: state, Message: p.Body, ItemID: itemID}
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
	if p := c.leftOnProblem(); p != nil {
		problems = append(problems, *p)
	}
	var events []alarmEvent
	current := map[string]bool{}
	for _, p := range problems {
		current[p.ID] = true
		if _, ok := c.problemSince[p.ID]; !ok {
			c.problemSince[p.ID] = now
		}
		dwell := hotWaterProblemDwell
		if p.ID == hotWaterPutProblemID || p.ID == hotWaterLeftOnProblemID {
			dwell = 0
		}
		if up, ok := c.raised[p.ID]; ok {
			// Same alarm, new words: the standing text follows the problem.
			if up.Title != p.Title || up.Body != p.Body {
				c.raised[p.ID] = p
				ev := hotWaterAlarmEvent(alarmEventChanged, p, c.heaterID, c.raisedAt[p.ID])
				ev.Status.RaisedAt = c.raisedAt[p.ID]
				events = append(events, ev)
			}
		} else if now.Sub(c.problemSince[p.ID]) >= dwell {
			c.raised[p.ID], c.raisedAt[p.ID] = p, now
			c.owned[hotWaterNotifyPath(p.ID)] = true
			events = append(events, hotWaterAlarmEvent(alarmEventRaised, p, c.heaterID, now))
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
			events = append(events, hotWaterAlarmEvent(alarmEventCleared, p, c.heaterID, now))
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
		e := hotWaterAlarmEvent(alarmEventRaised, p, c.heaterID, c.raisedAt[id])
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

var errHotWaterNotSetUp = errors.New("Choose the hot water heater's switch first, under Settings > Hot water or with Set up on the Hot Water tile.")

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
	// HasTemperatureSensor is whether the heater item holds a temperature
	// sensor; the tile shows a tank line only then. WaterTemperature is the
	// sensor's last fresh reading in kelvin, null when it has none.
	HasTemperatureSensor bool     `json:"has_temperature_sensor"`
	WaterTemperature     *float64 `json:"water_temperature"`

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
	out.HasTemperatureSensor = c.temperature.Fitted
	if c.temperature.Fresh {
		k := c.temperature.Kelvin
		out.WaterTemperature = &k
	}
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
// one body (ADR 0309): the switch item and the solar chargers to watch, which
// are stored in the roles block, and the timings, which the heater's own store
// holds. The JSON is flat.
type hotWaterSetup struct {
	// HotWaterHeater is the id of the switch item that powers the heater.
	HotWaterHeater string `json:"hot_water_heater"`
	// HotWaterHeaterSource, in a request, is a switch source no item owns yet.
	// The save checks it, makes the "Hot water heater" item for it and sets the
	// role to that item, all in the one save. It is never in an answer.
	HotWaterHeaterSource string   `json:"hot_water_heater_source,omitempty"`
	SolarItemsToWatch    []string `json:"solar_items_to_watch"`
	hotWaterSettings
}

// hotWaterSetupView is what GET and PUT answer: the setup, with the switch
// item's name and source beside its id. Roles are admin-only, so a session that
// can only read still sees which switch the heater uses.
type hotWaterSetupView struct {
	hotWaterSetup
	HeaterName   string `json:"heater_name"`
	HeaterSource string `json:"heater_source"`
	// HeaterTemperatureSource is the heater item's temperature sensor, "" when
	// it has none. It is read-only: it is assigned in Discovery, so the setup
	// request has no such field.
	HeaterTemperatureSource string `json:"heater_temperature_source"`
}

// heaterSetupView adds the heater item's name and source, from items the caller
// has already read, so an answer never has to read them again. The source is the
// item's switch, whatever else the item holds.
func heaterSetupView(setup hotWaterSetup, items []sourceItem) hotWaterSetupView {
	setup.HotWaterHeaterSource = ""
	view := hotWaterSetupView{hotWaterSetup: setup}
	for _, it := range items {
		if setup.HotWaterHeater != "" && it.ID == setup.HotWaterHeater && it.Group == sourceSwitch {
			view.HeaterName, view.HeaterSource = it.Name, it.Source
		}
	}
	if setup.HotWaterHeater != "" {
		if src, ok := heaterTemperatureSource(setup.HotWaterHeater, items); ok {
			view.HeaterTemperatureSource = src
		}
	}
	return view
}

// heaterItemName is what the item made for a switch chosen from the boat is called.
const heaterItemName = "Hot water heater"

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
	setup := hotWaterSetup{hotWaterSettings: defaultHotWaterSettings(), SolarItemsToWatch: []string{}}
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
		log.Printf("hot water: %v; treating the heater's switch and solar chargers as not saved", err)
		roles = vesselRoles{}
	}
	noteOldHotWaterRelay(settings)
	setup.HotWaterHeater = roles.HotWaterHeater
	if roles.SolarItemsToWatch != nil {
		setup.SolarItemsToWatch = roles.SolarItemsToWatch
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
	items, err := listSourceItems()
	if err != nil {
		log.Printf("hot water: %v", err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "The hot water setup can't be read. See Settings > Logs."})
	}
	return c.JSON(http.StatusOK, heaterSetupView(setup, items))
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
	savedHeater := setup.HotWaterHeater
	savedSolar := slices.Clone(setup.SolarItemsToWatch)
	savedTimings := setup.hotWaterSettings
	dec := json.NewDecoder(c.Request().Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&setup); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid request payload"})
	}
	if field, msg := setup.hotWaterSettings.validate(); field != "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"field": field, "error": msg})
	}
	// The heater must be a switch item; one that is already saved is not judged
	// again, so an item that has lost its switch doesn't block a change of timing.
	items, err := listSourceItems()
	if err != nil {
		log.Printf("hot water: %v", err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "The hot water setup can't be saved. See Settings > Logs."})
	}
	// A switch chosen from the boat gets its item in this save, after every check
	// has passed, so cancelling the form leaves no item behind.
	newSource := strings.TrimSpace(setup.HotWaterHeaterSource)
	if newSource != "" {
		if setup.HotWaterHeater != "" && setup.HotWaterHeater != savedHeater {
			return c.JSON(http.StatusBadRequest, map[string]string{"field": "hot_water_heater", "error": "Choose an item or a switch from the boat, not both."})
		}
		if group, _, ok := parseSource(newSource); !ok || group != sourceSwitch {
			return c.JSON(http.StatusBadRequest, map[string]string{"field": "hot_water_heater_source", "error": "The hot water heater needs a switch, and " + newSource + " is not one."})
		}
		for _, it := range items {
			if it.Group == sourceSwitch && switchSourcesOverlap(it.Source, newSource) {
				return c.JSON(http.StatusConflict, map[string]string{"field": "hot_water_heater_source", "error": "That switch already belongs to " + it.Name + ". Choose it from the list."})
			}
		}
		if status, msg := heaterSwitchProblem(newSource); status != 0 {
			return c.JSON(status, map[string]string{"field": "hot_water_heater_source", "error": msg})
		}
		setup.HotWaterHeater = ""
	}
	picked := normalizeVesselRoles(vesselRoles{HotWaterHeater: setup.HotWaterHeater, SolarItemsToWatch: setup.SolarItemsToWatch})
	if invalid := validateVesselRoles(picked, items, &vesselRoles{HotWaterHeater: savedHeater, SolarItemsToWatch: savedSolar}); invalid != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"field": strings.TrimPrefix(invalid.Field, "roles."), "error": invalid.Message})
	}
	// A switch being chosen must take commands. An unchanged one is not asked
	// again, so an unreachable SignalK doesn't block a change of timing.
	if picked.HotWaterHeater != "" && picked.HotWaterHeater != savedHeater {
		for _, it := range items {
			// Only the switch row: the item may hold an AC meter or a sensor too.
			if it.ID != picked.HotWaterHeater || it.Group != sourceSwitch {
				continue
			}
			if status, msg := heaterSwitchProblem(it.Source); status != 0 {
				return c.JSON(status, map[string]string{"field": "hot_water_heater", "error": msg})
			}
		}
	}
	setup.HotWaterHeater, setup.SolarItemsToWatch = picked.HotWaterHeater, picked.SolarItemsToWatch
	if setup.SolarItemsToWatch == nil {
		setup.SolarItemsToWatch = []string{}
	}

	// The item for a switch from the boat is made first, since that is the write
	// that can be refused (the switch may have been taken meanwhile). The timings
	// go next and the roles last, so a failure of a later write is undone by
	// putting the earlier ones back. Either everything is saved or nothing is,
	// unless an undo itself fails, which is logged.
	var created *equipmentItem
	if newSource != "" {
		item, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: heaterItemName, System: "electrical", ProfileID: genericProfileID(profileKindHeater), Sources: oneSource(newSource)})
		if errors.Is(err, errAlarmRulesNotReloaded) {
			// The item is saved; only the engine's copy of the rules is stale.
			log.Printf("hot water: %v", err)
			err = nil
		}
		if err != nil {
			if isEquipmentSourceTaken(err) || errors.Is(err, errEquipmentSourceInvalid) {
				return c.JSON(http.StatusConflict, map[string]string{"field": "hot_water_heater_source", "error": "That switch can't be used for the heater any more: " + err.Error()})
			}
			log.Printf("hot water: %v", err)
			return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Couldn't make the item for the heater's switch. Try again; if it keeps failing, see Settings > Logs."})
		}
		invalidateSourceItems()
		created = &item
		picked.HotWaterHeater = item.ID
		setup.HotWaterHeater = item.ID
	}
	undoCreate := func() {
		if created == nil {
			return
		}
		if _, err := globalDocumentStore.DeleteEquipment(created.ID, false); err != nil && !errors.Is(err, errAlarmRulesNotReloaded) {
			log.Printf("hot water: could not remove the heater item made for this save: %v", err)
		}
		invalidateSourceItems()
	}
	if err := globalHotWater.setSettings(setup.hotWaterSettings, time.Now().UTC()); err != nil {
		log.Printf("hot water: %v", err)
		undoCreate()
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Couldn't save the hot water settings. Try again; if it keeps failing, see Settings > Logs."})
	}
	if err := writeHotWaterRoles(settingsPath, picked); err != nil {
		log.Printf("hot water: %v", err)
		if rerr := globalHotWater.setSettings(savedTimings, time.Now().UTC()); rerr != nil {
			log.Printf("hot water: could not put the previous timings back after the roles failed to save: %v", rerr)
		}
		undoCreate()
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Couldn't save the hot water setup. Try again; if it keeps failing, see Settings > Logs."})
	}
	// The answer is built from the items already read, plus the one just made.
	if created != nil {
		if si, ok := newSourceItem(*created); ok {
			items = append(items, si)
		}
	}
	return c.JSON(http.StatusOK, heaterSetupView(setup, items))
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
	roles.HotWaterHeater = picked.HotWaterHeater
	roles.SolarItemsToWatch = picked.SolarItemsToWatch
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
