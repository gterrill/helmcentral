package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"math"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v4"
)

/*
Pump control for tanks. A pump item (kind pump) sits inside a tank item and
holds a switch. Helmcentral starts it with one command, stops it at its time
limit, when it stops drawing current or when the operator asks, and raises an
alarm if it is still on after a stop was sent.

The stop button on the display is a toggle, so a stop is never sent twice by
accident: a stop is only sent again after SignalK has answered the last one
and fresh readings have shown the switch still on for three seconds. A start is
never sent twice.

Everything in-process is timed on the monotonic clock. The wall clock is only
used to save a run and to carry it over a restart.
*/

const (
	pumpDefaultLimitS = 120
	pumpLimitMinS     = 10
	pumpLimitMaxS     = 600

	// pumpFreshWithin is how long the publisher of a switch may stay silent
	// before its readings stop counting. A plain relay keeps the same value
	// for days, so it is the publisher that is timed, not the value.
	pumpFreshWithin = 60 * time.Second
	// pumpDrawingA is the current at which a pump counts as drawing.
	pumpDrawingA = 0.5
	// pumpOffHold is how long an off reading must hold before it counts.
	pumpOffHold        = 3 * time.Second
	pumpOnHold         = 3 * time.Second
	pumpNoCurrentAfter = 8 * time.Second
	pumpAlarmAfter     = 10 * time.Second
	pumpRetryEvery     = 30 * time.Second
	pumpLevelDelay     = 20 * time.Second
	pumpMessageLife    = 10 * time.Minute
	pumpHistoryLimit   = 20

	pumpNotifyBasePath = "notifications.helmcentral.pump."
	// pumpStillOnRulePrefix starts the rule id of a tank pump's still-on alarm.
	// isBuiltInAlarmCheck reads it, so Mate and the chart step know the alarm is
	// Helmcentral's own check.
	pumpStillOnRulePrefix = "pump-still-on-"

	pumpPhaseStarting = "starting"
	pumpPhaseRunning  = "running"
	pumpPhaseStopping = "stopping"

	pumpByHelmcentral = "helmcentral"
	pumpBySwitch      = "switch"

	pumpEndStopped     = "stopped"
	pumpEndTimeLimit   = "time_limit"
	pumpEndNoCurrent   = "no_current"
	pumpEndSwitch      = "switch"
	pumpEndUnconfirmed = "unconfirmed"
)

// pumpConfig is one controllable pump as the items describe it now.
type pumpConfig struct {
	ItemID     string
	Name       string
	TankItemID string
	TankName   string
	TankID     string
	TankSource string
	Switch     string // electrical.switches.<id>
	LimitS     int
}

// pumpSwitchReading is what the switch says and whether to believe it.
type pumpSwitchReading struct {
	Connected  bool
	Present    bool
	On         bool
	Heard      time.Duration // how long ago the publisher was last heard
	HeardKnown bool
	HasCurrent bool
	Current    float64
}

// fresh is true when the stream is up and the switch's publisher has been
// heard lately, so what the state says is what the switch is doing.
func (r pumpSwitchReading) fresh() bool {
	return r.Connected && r.Present && r.HeardKnown && r.Heard <= pumpFreshWithin
}

// pumpView is one pump as the stream and the API show it.
type pumpView struct {
	ItemID      string       `json:"item_id"`
	Name        string       `json:"name"`
	TankItemID  string       `json:"tank_item_id"`
	TankName    string       `json:"tank_name"`
	TankID      string       `json:"tank_id"`
	State       string       `json:"state"`
	Pumping     bool         `json:"pumping"`
	HasCurrent  bool         `json:"has_current"`
	CurrentA    *float64     `json:"current_a"`
	Run         *pumpRunView `json:"run"`
	CanSwitch   bool         `json:"can_switch"`
	LimitS      int          `json:"limit_s"`
	Message     string       `json:"message"`
	MessageTone string       `json:"message_tone"`
	StillOn     bool         `json:"still_on"`
}

type pumpRunView struct {
	StartedBy string `json:"started_by"`
	ElapsedS  *int   `json:"elapsed_s"`
	StopsInS  *int   `json:"stops_in_s"`
}

// pumpRunRecord is one line of a pump's history.
type pumpRunRecord struct {
	ID          int64     `json:"id"`
	StartedAt   time.Time `json:"started_at"`
	DurationS   int       `json:"duration_s"`
	StartedBy   string    `json:"started_by"`
	End         string    `json:"end"`
	LevelBefore *int      `json:"level_before"`
	LevelAfter  *int      `json:"level_after"`
}

// pumpWatch is how long a switch has read on or off, counting only fresh
// readings: a stale or missing one starts the count again.
type pumpWatch struct {
	onKnown  bool
	onSince  time.Duration
	offKnown bool
	offSince time.Duration
	sawOff   bool
}

type pumpMessage struct {
	text string
	tone string
	at   time.Duration
}

type pumpAlarm struct {
	raisedAt time.Time
	label    string
	body     string
}

type pumpLevelAfter struct {
	runID  int64
	source string
	due    time.Duration
}

// pumpRun is a run that has not ended.
type pumpRun struct {
	// cfg is the pump as it was when the run began: its identity and switch.
	// Its LimitS is not the run's limit, which is limitS below.
	cfg pumpConfig

	phase     string
	startedBy string
	startSeen bool

	startedWall time.Time
	startedMono time.Duration
	hasLimit    bool
	// limitS is the limit this run was given: 0 for a run begun at the switch.
	limitS int
	stopAt time.Duration

	drew       bool
	sawCurrent bool
	levelBef   *int

	startPending  bool
	stopRequested bool

	noCurrentKnown bool
	noCurrentSince time.Duration

	stopReason   string
	stopPending  bool
	stopsSent    int
	firstStop    time.Duration
	firstStopAt  time.Time
	lastStopSent time.Duration
	answered     bool
	lastAnswer   time.Duration

	// may is true when the last reading could not show the switch on.
	may bool
	// holdingOff is true while a fresh reading says off and the three seconds
	// that make it count have not yet run.
	holdingOff bool
	// offHeldNow is true while a fresh reading says off and the three seconds
	// have run: the pump is off and only the run's close may be pending.
	offHeldNow bool

	// startAnswerAt is when the start was answered; 0 until it has been.
	startAnswerAt time.Duration
	// confirmedOn is true once SignalK has confirmed the start or the switch
	// has been read on during the run.
	confirmedOn bool
	// partOn is true when the start was answered 409: only part of a joined
	// switch may have come on, and the run is being stopped for that. It is not
	// saved, so a restart words the end as an ordinary unconfirmed start.
	partOn bool
	// alarmFrom is the earliest the alarm may be raised: a restarted process
	// gives the stream ten seconds to connect first.
	alarmFrom time.Duration
	// loadedAt is when this process brought the run back from the store; 0 for a
	// run begun in this process.
	loadedAt time.Duration
	// lostSwitch is true when the run is closed because its switch is no longer
	// the item's and has given no reading: its end is worded for that.
	lostSwitch bool
}

// pumpLostSwitchAfter is how long a stopping run waits, with no fresh reading
// from a switch its item no longer names, before it is closed.
const pumpLostSwitchAfter = 60 * time.Second

const pumpLostSwitchMessage = "Helmcentral lost this pump's old switch, so it can't tell whether the pump went off. Check it."

// offHeld is true when fresh off readings have held for three seconds,
// counted from the latest of the first off read, the start's answer and the
// last stop's answer: an off read before those proves nothing about them.
func (run *pumpRun) offHeld(w *pumpWatch, now time.Duration) bool {
	if w == nil || !w.offKnown || run.startPending || run.stopPending {
		return false
	}
	return now-run.offFrom(w, now) >= pumpOffHold
}

// offFrom is when the current off began to count: the latest of the first off
// read, the start's answer and the last stop's answer.
func (run *pumpRun) offFrom(w *pumpWatch, now time.Duration) time.Duration {
	if w == nil || !w.offKnown {
		return now
	}
	base := w.offSince
	// An unanswered start or stop has a zero time, which is never later than
	// the first off read.
	if run.startAnswerAt > base {
		base = run.startAnswerAt
	}
	if run.lastAnswer > base {
		base = run.lastAnswer
	}
	return base
}

// ours is true when Helmcentral started this run, so it has a saved row to
// update and a stop that is always sent.
func (run *pumpRun) ours() bool {
	return run.startedBy == pumpByHelmcentral
}

// newSwitchRun is a run begun at the switch: Helmcentral did not start it, so
// it has no limit.
func newSwitchRun(cfg pumpConfig, startSeen bool, now time.Duration, wall time.Time) *pumpRun {
	return &pumpRun{
		cfg:   cfg,
		phase: pumpPhaseRunning, startedBy: pumpBySwitch, startSeen: startSeen,
		startedWall: wall, startedMono: now,
	}
}

// noteLevelBefore records the tank's level as the run begins, when it is known.
func (c *pumpController) noteLevelBefore(run *pumpRun) {
	if lvl, ok := c.level(run.cfg.TankSource); ok {
		run.levelBef = &lvl
	}
}

// persistLoggedLocked saves the run and logs, once, when it can't.
func (c *pumpController) persistLoggedLocked(run *pumpRun, what string) {
	if err := c.persistLocked(run); err != nil {
		c.logChanged("save-"+run.cfg.ItemID, "could not save the "+what+" of "+run.cfg.Name+": "+err.Error())
	}
}

// pumpController runs the pumps. The seams are replaced by tests.
type pumpController struct {
	store    *pumpStore
	pumps    func() ([]pumpConfig, error)
	read     func(source string) pumpSwitchReading
	level    func(tankSource string) (int, bool)
	writable func(statePath string) (bool, error)
	refuse   func(source string, want bool) error
	put      func(ctx context.Context, statePath string, want bool) switchPutResult
	emit     func(e alarmEvent, now time.Time)
	// alarmOpen says whether the alarm log holds an open entry for a rule.
	alarmOpen func(ruleID string) bool
	mono      func() time.Duration
	wall      func() time.Time

	wg sync.WaitGroup

	mu      sync.Mutex
	ctx     context.Context
	loaded  bool
	runs    map[string]*pumpRun
	watch   map[string]*pumpWatch
	msgs    map[string]pumpMessage
	alarms  map[string]pumpAlarm
	owned   map[string]bool
	after   []pumpLevelAfter
	lastLog map[string]string
	can     map[string]pumpCanEntry
	// stopPresses counts the stops accepted per pump, so a start that was
	// still checking when a stop arrived can tell and send nothing.
	stopPresses map[string]int
	// closedUnraised holds the pumps whose restored stopping run has closed
	// without this process raising its alarm: the alarm log may still hold the
	// old process's entry open, and a cleared event is all that closes it.
	closedUnraised map[string]string
}

// pumpCanEntry is the last answer to "does SignalK take commands for this
// switch", and whether a lookup for it is already running. known and ok are
// SignalK's last definite answer; a failed lookup leaves them as they were.
type pumpCanEntry struct {
	asked      bool // a lookup has come back, with an answer or an error
	known      bool
	ok         bool
	at         time.Duration
	failed     bool
	refreshing bool
}

// canSwitch is the cached answer, never waiting on SignalK. It reads false
// only after SignalK gave a definite no: a path never asked about reads true,
// and a failed lookup keeps the last good answer and is tried again after 5
// seconds. A stale or missing answer starts one background refresh per path.
func (c *pumpController) canSwitch(path string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.can[path]
	life := 30 * time.Second
	if e.failed {
		life = 5 * time.Second
	}
	now := c.mono()
	if !e.refreshing && (!e.asked || now-e.at >= life) {
		e.refreshing = true
		c.can[path] = e
		c.wg.Add(1)
		go func() {
			defer c.wg.Done()
			ok, err := c.writable(path)
			c.mu.Lock()
			defer c.mu.Unlock()
			c.storeCanLocked(path, ok, err)
		}()
	}
	return !e.known || e.ok
}

// storeCanLocked keeps SignalK's answer for a switch. A failed lookup keeps
// the last definite answer.
func (c *pumpController) storeCanLocked(path string, ok bool, err error) {
	e := c.can[path]
	e.asked, e.at, e.failed, e.refreshing = true, c.mono(), err != nil, false
	if err == nil {
		e.known, e.ok = true, ok
	}
	c.can[path] = e
}

// canSwitchFresh waits for SignalK's answer. Only a start may wait: it is
// the one request that has no reason to hurry. The answer is true only when
// SignalK said yes without an error; the error is returned to be worded.
func (c *pumpController) canSwitchFresh(path string) (bool, error) {
	ok, err := c.writable(path)
	c.mu.Lock()
	c.storeCanLocked(path, ok, err)
	c.mu.Unlock()
	return ok && err == nil, err
}

// globalPumps is set in init: the controller's alarm seam leads back to the
// alarm lists, which read it.
var globalPumps *pumpController

func init() { globalPumps = newPumpController() }

var pumpMonoBase = time.Now()

func newPumpController() *pumpController {
	return &pumpController{
		pumps:    func() ([]pumpConfig, error) { return loadPumpConfigs(getEnv("SETTINGS_FILE", "../settings.yaml")) },
		read:     readPumpSwitch,
		level:    readPumpTankLevel,
		writable: hotWaterRelayWritable,
		refuse:   pumpRefuseWrite,
		put:      putPumpSwitch,
		emit:     recordAlarmEvent,
		alarmOpen: func(ruleID string) bool {
			_, open, err := globalAlarmLogStore.OpenOccurrence(ruleID)
			return err == nil && open
		},
		mono:    func() time.Duration { return time.Since(pumpMonoBase) },
		wall:    func() time.Time { return time.Now().UTC() },
		ctx:     context.Background(),
		runs:    map[string]*pumpRun{},
		watch:   map[string]*pumpWatch{},
		msgs:    map[string]pumpMessage{},
		alarms:  map[string]pumpAlarm{},
		owned:   map[string]bool{},
		lastLog: map[string]string{},
		can:     map[string]pumpCanEntry{},

		stopPresses:    map[string]int{},
		closedUnraised: map[string]string{},
	}
}

// logChanged logs text once per key until the text changes.
func (c *pumpController) logChanged(key, text string) {
	if c.lastLog[key] == text {
		return
	}
	c.lastLog[key] = text
	if text != "" {
		log.Printf("pumps: %s", text)
	}
}

// ----- production seams -----

func putPumpSwitch(ctx context.Context, statePath string, want bool) switchPutResult {
	cfg, err := signalKSwitchPutConfig()
	if err != nil {
		return switchPutResult{Err: err}
	}
	return putSwitchOnce(ctx, cfg, statePath, want)
}

// readPumpTankLevel is the tank's level in whole percent.
func readPumpTankLevel(tankSource string) (int, bool) {
	if tankSource == "" {
		return 0, false
	}
	t := globalSignalKSnapshot.liveSelfTelemetry(time.Now().UTC())
	n, ok := t.Number(tankSource + ".currentLevel")
	if !ok || !n.AgeKnown || n.Age > 10*time.Minute {
		return 0, false
	}
	pct, ok := tankLevelPercent(n.Value)
	if !ok {
		return 0, false
	}
	return int(math.Round(pct)), true
}

func readPumpSwitch(source string) pumpSwitchReading {
	return readPumpSwitchAt(globalSignalKSnapshot, source, time.Now().UTC())
}

// readPumpSwitchAt reads a switch's state and current from the snapshot. The
// age that matters is the publisher's: a relay that has not changed for days
// is still fresh while the device that publishes it is heard.
func readPumpSwitchAt(snap *signalKSnapshot, source string, now time.Time) pumpSwitchReading {
	var rd pumpSwitchReading
	rd.Connected, _ = snap.status()
	t := snap.liveSelfTelemetry(now)
	sample := t.Sample(source + ".state")
	if sample.Present {
		if on, ok := boolTelemetryValue(sample.Value); ok {
			rd.Present, rd.On = true, on
		}
	}
	if cur, ok := t.Number(source + ".current"); ok {
		rd.HasCurrent, rd.Current = true, cur.Value
	}
	if sample.Source != "" {
		if age, ok := snap.sourceHeardAge(snap.selfContext(), sample.Source, now); ok {
			rd.Heard, rd.HeardKnown = age, true
		}
	}
	return rd
}

// pumpUnreadOffLog makes the one log line for a pump's OFF write that went
// ahead because the switch's holder could not be read. It is the pumps' own:
// the heater's line must not silence it.
var pumpUnreadOffLog sync.Once

// pumpRefuseWrite refuses a write to a switch that a generator or the hot
// water heater holds. A start that cannot find out who holds the switch is
// refused; a stop never is.
func pumpRefuseWrite(source string, want bool) error {
	statePath := source + ".state"
	if err := refuseGeneratorSwitchWrite(statePath); err != nil {
		if want || !errors.Is(err, errSwitchHolderUnread) {
			return err
		}
		pumpUnreadOffLog.Do(func() {
			log.Printf("pumps: switching off %s without checking who holds it: %v", source, err)
		})
		return nil
	}
	roles, err := loadVesselRoles(getEnv("SETTINGS_FILE", "../settings.yaml"))
	if err != nil {
		if want {
			return fmt.Errorf("%w to check the hot water heater's switch: %v", errSwitchHolderUnread, err)
		}
		return nil
	}
	if roles.HotWaterHeater == "" {
		return nil
	}
	refs, err := listEquipmentRefs()
	if err != nil {
		if want {
			return fmt.Errorf("%w to check the hot water heater's switch: %v", errSwitchHolderUnread, err)
		}
		return nil
	}
	for _, ref := range refs {
		if ref.ID == roles.HotWaterHeater && ref.sourceIn(string(sourceSwitch)) == source {
			return fmt.Errorf("%s is the hot water heater's switch. Helmcentral never switches it as a pump", source)
		}
	}
	return nil
}

// validatePumpLimit checks an item's pump time limit: 0 for the default, else
// 10 to 600 seconds, and only on a pump.
func validatePumpLimit(q sqlQueryer, item equipmentItem) error {
	if item.PumpLimitS == 0 {
		return nil
	}
	kind, err := itemKind(q, item.ProfileID)
	if err != nil {
		return err
	}
	// An unreadable kind ("") is never taken for another kind: only a kind
	// that is known and is not a pump refuses the limit.
	if kind != "" && kind != profileKindPump {
		return errors.New("Only a pump can have a pump time limit.")
	}
	if item.PumpLimitS < pumpLimitMinS || item.PumpLimitS > pumpLimitMaxS {
		return fmt.Errorf("The pump time limit must be between %d and %d seconds.", pumpLimitMinS, pumpLimitMaxS)
	}
	return nil
}

// controlledPumpTank is the test for a controllable pump, shared by
// loadPumpConfigs and the dependants check: kind pump, not the hot water
// heater's own item, holding a switch, and sitting inside an item that holds a
// tank source. It returns that tank item.
func controlledPumpTank(ref equipmentRef, heaterID string, byID map[string]equipmentRef) (equipmentRef, bool) {
	if ref.Kind != profileKindPump || ref.ID == heaterID || ref.PartOf == "" || ref.sourceIn(string(sourceSwitch)) == "" {
		return equipmentRef{}, false
	}
	tank, ok := byID[ref.PartOf]
	if !ok || tank.sourceIn(string(sourceTank)) == "" {
		return equipmentRef{}, false
	}
	return tank, true
}

// loadPumpConfigs lists the controllable pumps: kind pump, holding a switch,
// sitting inside an item that holds a tank source, and not the hot water
// heater's own item.
func loadPumpConfigs(settingsPath string) ([]pumpConfig, error) {
	roles, err := loadVesselRoles(settingsPath)
	if err != nil {
		return nil, fmt.Errorf("could not read the roles: %w", err)
	}
	refs, err := listEquipmentRefs()
	if err != nil {
		return nil, fmt.Errorf("could not read the equipment items: %w", err)
	}
	byID := make(map[string]equipmentRef, len(refs))
	for _, ref := range refs {
		byID[ref.ID] = ref
	}
	var out []pumpConfig
	for _, ref := range refs {
		tank, ok := controlledPumpTank(ref, roles.HotWaterHeater, byID)
		if !ok {
			continue
		}
		sw := ref.sourceIn(string(sourceSwitch))
		tankSource := tank.sourceIn(string(sourceTank))
		limit := pumpDefaultLimitS
		if ref.PumpLimitS != 0 {
			limit = ref.PumpLimitS
		}
		out = append(out, pumpConfig{
			ItemID: ref.ID, Name: ref.Name, TankItemID: tank.ID, TankName: tank.Name,
			TankID: strings.TrimPrefix(tankSource, "tanks."), TankSource: tankSource,
			Switch: sw, LimitS: limit,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ItemID < out[j].ItemID
	})
	return out, nil
}

// ----- saving and loading runs -----

func (c *pumpController) openRowLocked(run *pumpRun) pumpOpenRun {
	row := pumpOpenRun{
		ItemID: run.cfg.ItemID, Name: run.cfg.Name, Source: run.cfg.Switch, TankItemID: run.cfg.TankItemID, TankSource: run.cfg.TankSource,
		Phase: run.phase, StartedBy: run.startedBy, StartedAt: run.startedWall.UnixMilli(),
		StartSeen: run.startSeen, Drew: run.drew, LimitS: run.limitS, StopReason: run.stopReason, LevelBefore: run.levelBef,
	}
	if run.hasLimit {
		row.StopAt = run.startedWall.Add(time.Duration(run.limitS) * time.Second).UnixMilli()
	}
	if !run.firstStopAt.IsZero() {
		row.FirstStopAt = run.firstStopAt.UnixMilli()
	}
	return row
}

func (c *pumpController) persistLocked(run *pumpRun) error {
	if c.store == nil {
		return errors.New("no pump store")
	}
	return c.store.saveOpenRun(c.openRowLocked(run))
}

// ensureLoadedLocked brings back the runs a restart found open. A run keeps
// the stop time it was given: the time left is worked out on the wall clock
// once, and a stop time that has passed, or a clock that went backwards past
// the start, means stop at once.
func (c *pumpController) ensureLoadedLocked(now time.Duration, wall time.Time) {
	if c.loaded || c.store == nil {
		return
	}
	rows, err := c.store.openRuns()
	if err != nil {
		c.logChanged("load", "could not read the saved runs: "+err.Error())
		return
	}
	c.loaded = true
	for _, row := range rows {
		startedWall := time.UnixMilli(row.StartedAt).UTC()
		age := wall.Sub(startedWall)
		backwards := age < 0
		if backwards {
			age = 0
		}
		run := &pumpRun{
			cfg: pumpConfig{
				ItemID: row.ItemID, Name: row.Name, Switch: row.Source, TankItemID: row.TankItemID, TankSource: row.TankSource,
				TankID: strings.TrimPrefix(row.TankSource, "tanks."),
			},
			phase: row.Phase, startedBy: row.StartedBy, startSeen: row.StartSeen, drew: row.Drew,
			startedWall: startedWall, startedMono: now - age, limitS: row.LimitS, levelBef: row.LevelBefore,
			stopReason: row.StopReason, loadedAt: now,
		}
		if row.StopAt != 0 {
			run.hasLimit = true
			remaining := time.UnixMilli(row.StopAt).Sub(wall)
			if backwards || remaining < 0 {
				remaining = 0
			}
			run.stopAt = now + remaining
		}
		run.confirmedOn = run.phase == pumpPhaseRunning
		if run.phase == pumpPhaseStopping {
			// A restarted process gives the stream ten seconds to connect
			// before it raises an alarm about a stop from the old one.
			run.alarmFrom = now + pumpAlarmAfter
			// The old process's stops were answered or lost; treat them as
			// answered now, so the next one waits for three seconds of fresh
			// readings still on.
			run.stopsSent, run.answered, run.lastAnswer, run.lastStopSent = 1, true, now, now // answered: lastAnswer may be 0 on a fresh clock
			if row.FirstStopAt != 0 {
				run.firstStopAt = time.UnixMilli(row.FirstStopAt).UTC()
			} else {
				run.firstStopAt = wall
			}
			since := wall.Sub(run.firstStopAt)
			if since < 0 {
				since = 0
			}
			run.firstStop = now - since
		}
		c.runs[row.ItemID] = run
	}
}

// ----- the one tick -----

func (c *pumpController) observeLocked(source string, rd pumpSwitchReading, now time.Duration) {
	w := c.watch[source]
	if w == nil {
		w = &pumpWatch{}
		c.watch[source] = w
	}
	switch {
	case !rd.fresh():
		// A gap: whatever happens in it is not a start we saw.
		w.onKnown, w.offKnown, w.sawOff = false, false, false
	case rd.On:
		if !w.onKnown {
			w.onKnown, w.onSince = true, now
		}
		w.offKnown = false
	default:
		if !w.offKnown {
			w.offKnown, w.offSince = true, now
		}
		w.onKnown = false
		w.sawOff = true
	}
}

// step looks at every pump once. It never waits on a command: those run on
// their own goroutines and report back.
func (c *pumpController) step() {
	cfgs, cfgErr := c.pumps()
	var events []alarmEvent
	var wall time.Time
	func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		now := c.mono()
		wall = c.wall()
		c.ensureLoadedLocked(now, wall)
		if cfgErr != nil {
			c.logChanged("items", "can't list the pumps: "+cfgErr.Error())
			cfgs = nil
		} else {
			c.logChanged("items", "")
		}
		reads := map[string]pumpSwitchReading{}
		observe := func(source string) {
			if _, done := reads[source]; done {
				return
			}
			rd := c.read(source)
			reads[source] = rd
			c.observeLocked(source, rd, now)
		}
		for _, cfg := range cfgs {
			observe(cfg.Switch)
		}
		ids := slices.Sorted(maps.Keys(c.runs))
		for _, id := range ids {
			observe(c.runs[id].cfg.Switch)
		}
		if cfgErr == nil {
			c.settleMovedRunsLocked(cfgs, reads, ids, now, wall)
		}
		// A pump that came on with no run of ours: begun at the switch.
		for _, cfg := range cfgs {
			if c.runs[cfg.ItemID] != nil {
				continue
			}
			rd := reads[cfg.Switch]
			if !rd.fresh() || !rd.On {
				continue
			}
			w := c.watch[cfg.Switch]
			run := newSwitchRun(cfg, w.sawOff, now, wall)
			c.noteLevelBefore(run)
			c.dropLevelAfterLocked(run.cfg.TankSource)
			w.sawOff = false
			delete(c.msgs, cfg.ItemID)
			c.runs[cfg.ItemID] = run
			ids = append(ids, cfg.ItemID)
		}
		slices.Sort(ids)
		for _, id := range ids {
			run := c.runs[id]
			if run == nil {
				continue
			}
			c.stepRunLocked(run, reads[run.cfg.Switch], c.watch[run.cfg.Switch], now, wall)
		}
		c.stepLevelAfterLocked(now)
		events = c.syncAlarmsLocked(now, wall)
	}()
	for _, e := range events {
		c.emit(e, wall)
	}
}

// settleMovedRunsLocked deals with runs whose item no longer names the switch
// they began on (corrected, deleted, or no longer a pump). It is only called
// when the item list was read. A run begun at the switch is dropped with no
// history line, command or message: nothing of ours ran. A run Helmcentral
// started keeps its switch and is stopped there. A stopping run whose old
// switch gives no reading is closed after a minute, so the pump can be
// started on the corrected switch.
func (c *pumpController) settleMovedRunsLocked(cfgs []pumpConfig, reads map[string]pumpSwitchReading, ids []string, now time.Duration, wall time.Time) {
	listed := make(map[string]string, len(cfgs))
	for _, cfg := range cfgs {
		listed[cfg.ItemID] = cfg.Switch
	}
	for _, id := range ids {
		run := c.runs[id]
		if run == nil {
			continue
		}
		if sw, ok := listed[id]; ok && sw == run.cfg.Switch {
			continue
		}
		switch {
		case run.phase == pumpPhaseRunning && !run.ours():
			delete(c.runs, id)
			if c.store != nil {
				if err := c.store.deleteOpenRun(id); err != nil {
					c.logChanged("drop-"+id, err.Error())
				} else {
					c.logChanged("drop-"+id, "")
				}
			}
		case run.phase == pumpPhaseStopping:
			if reads[run.cfg.Switch].fresh() || run.stopPending {
				continue
			}
			if now-max(run.firstStop, run.loadedAt) < pumpLostSwitchAfter {
				continue
			}
			run.lostSwitch = true
			if !c.closeRunLocked(run, pumpEndUnconfirmed, now, wall, c.watch[run.cfg.Switch]) {
				run.lostSwitch = false
			}
		}
	}
}

func (c *pumpController) stepRunLocked(run *pumpRun, rd pumpSwitchReading, w *pumpWatch, now time.Duration, wall time.Time) {
	fresh := rd.fresh()
	// A reading that is not fresh leaves it in doubt; a fresh on settles it
	// as certain; a fresh off leaves the wording as it was, so a standing alarm
	// is not reworded in the seconds before it clears.
	if !fresh {
		run.may = true
	} else if rd.On {
		run.may = false
	}
	run.offHeldNow = fresh && !rd.On && run.offHeld(w, now)
	run.holdingOff = fresh && !rd.On && !run.offHeldNow
	if fresh && rd.On {
		run.confirmedOn = true
	}
	if fresh && rd.On && rd.HasCurrent {
		run.sawCurrent = true
		if rd.Current >= pumpDrawingA && !run.drew {
			run.drew = true
			if run.ours() {
				// A restart words the end of the run by whether it drew.
				c.persistLoggedLocked(run, "run")
			}
		}
	}
	pastStop := run.hasLimit && now >= run.stopAt

	if run.phase == pumpPhaseStarting {
		switch {
		case fresh && rd.On:
			// The start has acted, answered or not: from here the limit, the
			// no-current stop and the operator's Stop work as for any running
			// run, and a Stop that was waiting goes out on this tick.
			run.phase, run.startSeen = pumpPhaseRunning, true
			// The pump did come on: the words about a start that could not be
			// confirmed are no longer true.
			if m, ok := c.msgs[run.cfg.ItemID]; ok && m.text == pumpUnconfirmedMessage {
				delete(c.msgs, run.cfg.ItemID)
			}
			if run.ours() {
				c.persistLoggedLocked(run, "run")
			}
			if run.stopRequested {
				c.beginStopLocked(run, pumpEndStopped, now, wall)
			}
		case run.startPending:
			// Nothing read on yet: wait for the start's answer.
		case run.stopRequested:
			c.beginStopLocked(run, pumpEndStopped, now, wall)
		case pastStop:
			// A stop always goes out for a run Helmcentral started: an off
			// reading may be late. The stopping phase closes it after its hold.
			reason := pumpEndTimeLimit
			if !run.confirmedOn {
				reason = pumpEndUnconfirmed
			}
			c.beginStopLocked(run, reason, now, wall)
		}
	}

	if run.phase == pumpPhaseRunning {
		if fresh && !rd.On && run.offHeld(w, now) {
			c.closeRunLocked(run, pumpEndSwitch, now, wall, w)
			return
		}
		switch {
		case pastStop:
			c.beginStopLocked(run, pumpEndTimeLimit, now, wall)
		case run.hasLimit && fresh && rd.On && rd.HasCurrent:
			if rd.Current >= pumpDrawingA {
				run.noCurrentKnown = false
			} else {
				if !run.noCurrentKnown {
					run.noCurrentKnown, run.noCurrentSince = true, now
				}
				if now-run.noCurrentSince >= pumpNoCurrentAfter {
					c.beginStopLocked(run, pumpEndNoCurrent, now, wall)
				}
			}
		default:
			run.noCurrentKnown = false
		}
	}

	if run.phase == pumpPhaseStopping {
		if fresh && !rd.On && run.offHeld(w, now) {
			c.closeRunLocked(run, c.endOfStopLocked(run), now, wall, w)
			return
		}
		if !run.stopPending && fresh && rd.On && w != nil && w.onKnown {
			switch {
			case run.stopsSent == 0:
				// A run in stopping is never left with no stop sent.
				log.Printf("pumps: %s is stopping and no stop has gone out, sending one", run.cfg.Name)
				c.launchPutLocked(run, false, now)
			case run.answered:
				base := w.onSince
				if run.lastAnswer > base {
					base = run.lastAnswer
				}
				if now-base >= pumpOnHold && (run.stopsSent == 1 || now-run.lastStopSent >= pumpRetryEvery) {
					log.Printf("pumps: %s still reads on after a stop, stopping it again", run.cfg.Name)
					c.launchPutLocked(run, false, now)
				}
			}
		}
	}
}

func (c *pumpController) endOfStopLocked(run *pumpRun) string {
	switch run.stopReason {
	case pumpEndTimeLimit, pumpEndNoCurrent:
		return run.stopReason
	case pumpEndUnconfirmed:
		// The switch read on after all, so the pump did start. A start answered
		// 409 stays unconfirmed: only part of the switch came on.
		if run.confirmedOn && !run.partOn {
			return pumpEndTimeLimit
		}
		return pumpEndUnconfirmed
	}
	return pumpEndStopped
}

// beginStopLocked starts a stop: the run is saved as stopping and, unless the
// switch has already read off for three seconds, the one stop command goes.
func (c *pumpController) beginStopLocked(run *pumpRun, reason string, now time.Duration, wall time.Time) {
	if run.phase == pumpPhaseStopping {
		return
	}
	run.phase = pumpPhaseStopping
	if run.stopReason == "" {
		run.stopReason = reason
	}
	run.stopRequested = false
	run.firstStop, run.firstStopAt = now, wall
	// A run Helmcentral started always gets its stop: the bridge sends nothing
	// if the switch is already off. Only a run begun at the switch is not
	// stopped when the switch has held off for three seconds.
	skip := !run.ours() && run.offHeld(c.watch[run.cfg.Switch], now)
	// A stop is never held back for a failed save.
	c.persistLoggedLocked(run, "stop")
	if !skip {
		c.launchPutLocked(run, false, now)
	}
}

// launchPutLocked sends one command on its own goroutine.
func (c *pumpController) launchPutLocked(run *pumpRun, want bool, now time.Duration) {
	ctx := c.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	path := run.cfg.Switch + ".state"
	if want {
		run.startPending = true
	} else {
		run.stopPending = true
		run.stopsSent++
		run.lastStopSent = now
	}
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		res := c.put(ctx, path, want)
		c.answered(run, want, res)
	}()
}

func pumpStartRefusal(status int) string {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return "SignalK refused the command. Check the login under Settings > SignalK, and that this switch may be controlled."
	case status == http.StatusServiceUnavailable:
		return "The switch isn't connected, so the pump wasn't started."
	}
	return "SignalK didn't accept the command, so the pump wasn't started."
}

const (
	pumpPartOnMessage     = "Only part of this switch came on, so Helmcentral is switching it off."
	pumpPartOnDoneMessage = "Only part of this switch came on, so Helmcentral switched it off."
)

const pumpUnconfirmedMessage = "Couldn't confirm the start. Check the pump. If it comes on late, Helmcentral will still stop it."

const pumpNeverSeenOnMessage = "Helmcentral never saw the switch come on, so the pump probably didn't start. Check it."

// answered is the end of a command: what SignalK said, or that it did not.
func (c *pumpController) answered(run *pumpRun, want bool, res switchPutResult) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.mono()
	id := run.cfg.ItemID
	current := c.runs[id] == run
	if !want {
		run.stopPending = false
		run.answered, run.lastAnswer = true, now
		if res.Err != nil || !res.Done || res.Status < 200 || res.Status >= 300 {
			log.Printf("pumps: the stop for %s was not confirmed (status %d): %v", run.cfg.Name, res.Status, res.Err)
		}
		return
	}
	run.startPending = false
	run.startAnswerAt = now
	if !current {
		return
	}
	switch {
	case res.Done && res.Status >= 200 && res.Status < 300:
		run.confirmedOn = true
	case res.Done && res.Status == http.StatusConflict && run.phase != pumpPhaseStopping:
		// Only part of a joined switch is on, and that part reads as the switch
		// on, so this comes before the case below: the run stays and is stopped
		// at once. A stop for it that was waiting is this one.
		run.partOn = true
		c.setMessageLocked(id, pumpPartOnMessage, "error", now)
		c.beginStopLocked(run, pumpEndUnconfirmed, now, c.wall())
	case run.phase == pumpPhaseStopping || run.confirmedOn:
		// The switch has been read on during this run, or its stop is under
		// way: a late refusal or an unconfirmed answer can't undo that, so it
		// is only logged. The stop in progress stands.
		log.Printf("pumps: the start of %s was answered late and was not confirmed (status %d): %v. It had already acted, so the run goes on", run.cfg.Name, res.Status, res.Err)
	case res.Done && (res.Status >= 400 && res.Status < 500 || res.Status == http.StatusServiceUnavailable):
		delete(c.runs, id)
		if c.store != nil {
			if err := c.store.deleteOpenRun(id); err != nil {
				log.Printf("pumps: %v", err)
			}
		}
		c.setMessageLocked(id, pumpStartRefusal(res.Status), "error", now)
		return
	default:
		log.Printf("pumps: the start of %s was not confirmed (status %d): %v", run.cfg.Name, res.Status, res.Err)
		c.setMessageLocked(id, pumpUnconfirmedMessage, "error", now)
	}
	if run.stopRequested {
		c.beginStopLocked(run, pumpEndStopped, now, c.wall())
	}
}

func (c *pumpController) setMessageLocked(id, text, tone string, now time.Duration) {
	c.msgs[id] = pumpMessage{text: text, tone: tone, at: now}
}

// closeRunLocked ends a run: the history line is written and the open run
// removed in one step. A failed write leaves the run open to be tried again.
func (c *pumpController) closeRunLocked(run *pumpRun, end string, now time.Duration, wall time.Time, w *pumpWatch) bool {
	offStart := run.offFrom(w, now)
	if run.lostSwitch {
		// Nothing showed when it went off: the run ends at its first stop.
		offStart = run.firstStop
	}
	dur := offStart - run.startedMono
	if dur < 0 {
		dur = 0
	}
	record := run.ours() || (run.startSeen && (!run.sawCurrent || run.drew))
	itemID := run.cfg.ItemID
	var row *pumpRunRow
	if record {
		row = &pumpRunRow{
			ItemID: itemID, StartedAt: run.startedWall, DurationS: int(dur / time.Second),
			StartedBy: run.startedBy, End: end, LevelBefore: run.levelBef,
		}
	}
	var id int64
	if c.store != nil {
		var err error
		if id, err = c.store.closeRun(itemID, row); err != nil {
			c.logChanged("close-"+itemID, "could not close the run of "+run.cfg.Name+": "+err.Error())
			return false
		}
		c.logChanged("close-"+itemID, "")
	}
	if id != 0 && !c.tankInUseByAnotherLocked(run) {
		c.after = append(c.after, pumpLevelAfter{runID: id, source: run.cfg.TankSource, due: offStart + pumpLevelDelay})
	}
	switch end {
	case pumpEndTimeLimit:
		c.setMessageLocked(itemID, "Stopped. It reached its time limit, so Helmcentral switched it off.", "info", now)
	case pumpEndNoCurrent:
		if run.drew {
			c.setMessageLocked(itemID, "Stopped. The pump stopped drawing current, so Helmcentral switched it off.", "info", now)
		} else {
			c.setMessageLocked(itemID, "Didn't start. The switch came on but the pump drew no current, so Helmcentral switched it off. The tank may be too low to pump.", "error", now)
		}
	case pumpEndUnconfirmed:
		if run.lostSwitch {
			c.setMessageLocked(itemID, pumpLostSwitchMessage, "error", now)
		} else if run.partOn {
			c.setMessageLocked(itemID, pumpPartOnDoneMessage, "error", now)
		} else {
			c.setMessageLocked(itemID, pumpNeverSeenOnMessage, "error", now)
		}
	default:
		delete(c.msgs, itemID)
	}
	if _, up := c.alarms[itemID]; run.alarmFrom != 0 && !up {
		c.closedUnraised[itemID] = run.cfg.Name
	}
	delete(c.runs, itemID)
	return true
}

// tankInUseByAnotherLocked is true when another open run pumps the same tank
// as run: the level read after run would include that run's pumping.
func (c *pumpController) tankInUseByAnotherLocked(run *pumpRun) bool {
	for id, other := range c.runs {
		if id != run.cfg.ItemID && other.cfg.TankSource == run.cfg.TankSource {
			return true
		}
	}
	return false
}

// dropLevelAfterLocked forgets the level readings still due for a tank. A run
// that begins now would show in them. The history line keeps its level after
// empty.
func (c *pumpController) dropLevelAfterLocked(tankSource string) {
	c.after = slices.DeleteFunc(c.after, func(p pumpLevelAfter) bool { return p.source == tankSource })
}

func (c *pumpController) stepLevelAfterLocked(now time.Duration) {
	kept := c.after[:0]
	for _, p := range c.after {
		if now < p.due {
			kept = append(kept, p)
			continue
		}
		if lvl, ok := c.level(p.source); ok && c.store != nil {
			if err := c.store.setLevelAfter(p.runID, lvl); err != nil {
				log.Printf("pumps: %v", err)
			}
		}
	}
	c.after = kept
}

// ----- alarms -----

func pumpNotifyPath(itemID string) string {
	return pumpNotifyBasePath + notifyKey(itemID)
}

func pumpAlarmEvent(kind, itemID string, a pumpAlarm) alarmEvent {
	phase, state := alarmPhaseActive, alarmStateAlarm
	if kind == alarmEventCleared {
		phase, state = alarmPhaseNormal, alarmStateNormal
	}
	path := pumpNotifyPath(itemID)
	ruleID := pumpStillOnRulePrefix + strings.TrimPrefix(path, pumpNotifyBasePath)
	status := alarmStatus{RuleID: ruleID, Label: a.label, Path: path, Phase: phase, State: state, Message: a.body, ItemID: itemID}
	if kind != alarmEventCleared {
		status.RaisedAt = a.raisedAt
	}
	return alarmEvent{
		Kind:   kind,
		Rule:   alarmRule{ID: ruleID, Enabled: true, Label: a.label, Path: path, State: state},
		Status: status,
		Source: alarmSourceRule,
	}
}

func pumpAlarmWords(name string, may, named bool) (label, body string) {
	if may {
		label = "Pump May Still Be On"
		if named {
			label = name + " May Still Be On"
		}
		return label, "Helmcentral can't read " + name + "'s switch after telling it to stop. Check it at its own switch."
	}
	label = "Pump Still On"
	if named {
		label = name + " Still On"
	}
	return label, name + " is still on after Helmcentral told it to stop. Stop it at its own switch."
}

// syncAlarmsLocked raises the alarm for a pump still on ten seconds after its
// first stop, and clears it once the run has closed.
func (c *pumpController) syncAlarmsLocked(now time.Duration, wall time.Time) []alarmEvent {
	desired := map[string]*pumpRun{}
	for id, run := range c.runs {
		if run.phase != pumpPhaseStopping || now-run.firstStop < pumpAlarmAfter || now < run.alarmFrom {
			continue
		}
		// An off that has held is the pump off, whatever the close is waiting
		// on: no alarm, and a standing one clears.
		if run.offHeldNow {
			continue
		}
		// A fresh off that is still being held is no alarm; one already
		// standing stays until the off has held.
		if _, up := c.alarms[id]; !up && run.holdingOff {
			continue
		}
		desired[id] = run
	}
	named := len(desired) >= 2
	var events []alarmEvent
	for _, id := range slices.Sorted(maps.Keys(desired)) {
		run := desired[id]
		label, body := pumpAlarmWords(run.cfg.Name, run.may, named)
		prev, up := c.alarms[id]
		switch {
		case !up:
			a := pumpAlarm{raisedAt: wall, label: label, body: body}
			c.alarms[id] = a
			c.owned[pumpNotifyPath(id)] = true
			events = append(events, pumpAlarmEvent(alarmEventRaised, id, a))
		case prev.label != label || prev.body != body:
			prev.label, prev.body = label, body
			c.alarms[id] = prev
			events = append(events, pumpAlarmEvent(alarmEventChanged, id, prev))
		}
	}
	for _, id := range slices.Sorted(maps.Keys(c.alarms)) {
		if desired[id] == nil {
			events = append(events, pumpAlarmEvent(alarmEventCleared, id, c.alarms[id]))
			delete(c.alarms, id)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(c.closedUnraised)) {
		name := c.closedUnraised[id]
		delete(c.closedUnraised, id)
		if _, up := c.alarms[id]; up || c.runs[id] != nil {
			continue
		}
		label, body := pumpAlarmWords(name, false, false)
		event := pumpAlarmEvent(alarmEventCleared, id, pumpAlarm{raisedAt: wall, label: label, body: body})
		if c.alarmOpen != nil && c.alarmOpen(event.Rule.ID) {
			events = append(events, event)
		}
	}
	return events
}

// active is the standing pump alarms, for the alarm list.
func (c *pumpController) active() []alarmStatus {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []alarmStatus
	for _, id := range slices.Sorted(maps.Keys(c.alarms)) {
		out = append(out, pumpAlarmEvent(alarmEventRaised, id, c.alarms[id]).Status)
	}
	return out
}

// ownedPaths are the notification paths published, so the bus watcher does
// not take our own echo for another producer's.
func (c *pumpController) ownedPaths() []string {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Sorted(maps.Keys(c.owned))
}

// ----- views -----

func (c *pumpController) viewLocked(cfg pumpConfig, now time.Duration, can bool) pumpView {
	run := c.runs[cfg.ItemID]
	source := cfg.Switch
	if run != nil {
		source = run.cfg.Switch
	}
	rd := c.read(source)
	fresh := rd.fresh()
	v := pumpView{
		ItemID: cfg.ItemID, Name: cfg.Name, TankItemID: cfg.TankItemID, TankName: cfg.TankName, TankID: cfg.TankID,
		HasCurrent: rd.HasCurrent, CanSwitch: can, LimitS: cfg.LimitS, StillOn: false,
	}
	switch {
	case run != nil && (run.stopRequested || run.phase == pumpPhaseStopping):
		v.State = "stopping"
	case run != nil && run.phase == pumpPhaseStarting:
		v.State = "starting"
	case !fresh:
		v.State = "unknown"
	case run != nil || rd.On:
		v.State = "on"
	default:
		v.State = "off"
	}
	if fresh && rd.HasCurrent {
		a := rd.Current
		v.CurrentA = &a
	}
	v.Pumping = v.State == "on" && fresh && rd.HasCurrent && rd.Current >= pumpDrawingA
	if run != nil {
		rv := &pumpRunView{StartedBy: run.startedBy}
		if run.startSeen || run.ours() {
			e := int((now - run.startedMono) / time.Second)
			if e < 0 {
				e = 0
			}
			rv.ElapsedS = &e
		}
		if run.hasLimit {
			rem := run.stopAt - now
			if rem < 0 {
				rem = 0
			}
			s := int(rem / time.Second)
			rv.StopsInS = &s
		}
		v.Run = rv
	}
	if m, ok := c.msgs[cfg.ItemID]; ok && now-m.at < pumpMessageLife {
		v.Message, v.MessageTone = m.text, m.tone
	}
	_, v.StillOn = c.alarms[cfg.ItemID]
	return v
}

// views lists every controllable pump, or says why it can't.
func (c *pumpController) views() ([]pumpView, string) {
	out := make([]pumpView, 0, 2)
	cfgs, err := c.pumps()
	if err != nil {
		return out, "Couldn't list the pumps: " + err.Error()
	}
	can := make([]bool, len(cfgs))
	for i, cfg := range cfgs {
		can[i] = c.canSwitch(cfg.Switch + ".state")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.mono()
	c.ensureLoadedLocked(now, c.wall())
	for i, cfg := range cfgs {
		out = append(out, c.viewLocked(cfg, now, can[i]))
	}
	return out, ""
}

// ----- operator requests -----

func (c *pumpController) lookup(id string) (pumpConfig, bool, error) {
	cfgs, err := c.pumps()
	if err != nil {
		return pumpConfig{}, false, err
	}
	for _, cfg := range cfgs {
		if cfg.ItemID == id {
			return cfg, true, nil
		}
	}
	return pumpConfig{}, false, nil
}

const pumpSaveFailed = "Couldn't save the run, so the pump wasn't started. See Settings > Logs."

// startAgainLocked answers a start for a pump that already has a run.
func (c *pumpController) startAgainLocked(run *pumpRun, cfg pumpConfig, now time.Duration, can bool) (pumpView, int, string) {
	v := c.viewLocked(cfg, now, can)
	switch {
	case run.ours() && run.phase != pumpPhaseStopping && !run.stopRequested:
		return v, http.StatusOK, ""
	case run.startedBy == pumpBySwitch && run.phase != pumpPhaseStopping:
		return v, http.StatusConflict, "The pump is already on. Press Stop to switch it off."
	}
	return v, http.StatusConflict, "The pump is stopping. Start it again once it is off."
}

// start begins a run: the run is saved, then exactly one start command goes.
func (c *pumpController) start(id string) (pumpView, int, string) {
	cfg, found, err := c.lookup(id)
	if err != nil {
		return pumpView{}, http.StatusInternalServerError, "Couldn't list the pumps: " + err.Error()
	}
	if !found {
		return pumpView{}, http.StatusNotFound, "That isn't a pump Helmcentral can control."
	}
	c.mu.Lock()
	stopsAtEntry := c.stopPresses[id]
	c.mu.Unlock()
	can, werr := c.canSwitchFresh(cfg.Switch + ".state")

	c.mu.Lock()
	c.ensureLoadedLocked(c.mono(), c.wall())
	if run := c.runs[id]; run != nil {
		defer c.mu.Unlock()
		return c.startAgainLocked(run, cfg, c.mono(), can)
	}
	c.mu.Unlock()

	rd := c.read(cfg.Switch)
	switch {
	case !rd.fresh():
		return pumpView{}, http.StatusConflict, "Helmcentral can't read that switch right now, so it didn't start the pump."
	case rd.On:
		return pumpView{}, http.StatusConflict, "The switch already reads on, so Helmcentral didn't send a start. Press Stop first."
	}
	if err := c.refuse(cfg.Switch, true); err != nil {
		return pumpView{}, http.StatusConflict, err.Error()
	}
	if werr != nil {
		return pumpView{}, http.StatusConflict, "Couldn't ask SignalK whether it takes commands for this switch: " + werr.Error()
	}
	if !can {
		return pumpView{}, http.StatusConflict, "SignalK doesn't take commands for this switch, so Helmcentral can't start the pump."
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	now, wall := c.mono(), c.wall()
	if run := c.runs[id]; run != nil {
		return c.startAgainLocked(run, cfg, now, can)
	}
	if c.stopPresses[id] != stopsAtEntry {
		return pumpView{}, http.StatusConflict, "Stop was pressed, so the pump wasn't started."
	}
	if c.store == nil || !c.loaded {
		return pumpView{}, http.StatusInternalServerError, pumpSaveFailed
	}
	run := &pumpRun{
		cfg:   cfg,
		phase: pumpPhaseStarting, startedBy: pumpByHelmcentral, startSeen: true,
		startedWall: wall, startedMono: now, hasLimit: true, limitS: cfg.LimitS,
		stopAt: now + time.Duration(cfg.LimitS)*time.Second,
	}
	c.noteLevelBefore(run)
	if err := c.persistLocked(run); err != nil {
		log.Printf("pumps: %v", err)
		return pumpView{}, http.StatusInternalServerError, pumpSaveFailed
	}
	c.dropLevelAfterLocked(run.cfg.TankSource)
	c.runs[id] = run
	delete(c.msgs, id)
	c.launchPutLocked(run, true, now)
	return c.viewLocked(cfg, now, can), http.StatusAccepted, ""
}

// stop switches a pump off. It is never held back by what the switch can do.
func (c *pumpController) stop(id string) (pumpView, int, string) {
	cfg, found, err := c.lookup(id)
	c.mu.Lock()
	c.ensureLoadedLocked(c.mono(), c.wall())
	run := c.runs[id]
	c.mu.Unlock()
	if run == nil {
		if err != nil {
			return pumpView{}, http.StatusInternalServerError, "Couldn't list the pumps: " + err.Error()
		}
		if !found {
			return pumpView{}, http.StatusNotFound, "That isn't a pump Helmcentral can control."
		}
	} else if !found {
		cfg = run.cfg
		cfg.LimitS = run.limitS // the run's own limit: 0 for one begun at the switch
	}
	can := c.canSwitch(cfg.Switch + ".state")
	rd := c.read(cfg.Switch)

	c.mu.Lock()
	defer c.mu.Unlock()
	now, wall := c.mono(), c.wall()
	c.stopPresses[id]++
	run = c.runs[id]
	if run == nil {
		if rd.fresh() && !rd.On {
			return c.viewLocked(cfg, now, can), http.StatusOK, ""
		}
		if err := c.refuse(cfg.Switch, false); err != nil {
			return pumpView{}, http.StatusConflict, err.Error()
		}
		run = newSwitchRun(cfg, false, now, wall)
		c.noteLevelBefore(run)
		c.dropLevelAfterLocked(run.cfg.TankSource)
		c.runs[id] = run
		c.beginStopLocked(run, pumpEndStopped, now, wall)
		return c.viewLocked(cfg, now, can), http.StatusAccepted, ""
	}
	switch {
	case run.phase == pumpPhaseStopping || run.stopRequested:
		return c.viewLocked(cfg, now, can), http.StatusOK, ""
	case run.phase == pumpPhaseStarting && run.startPending:
		run.stopRequested = true
	default:
		c.beginStopLocked(run, pumpEndStopped, now, wall)
	}
	return c.viewLocked(cfg, now, can), http.StatusAccepted, ""
}

// history is a pump's latest runs, newest first.
func (c *pumpController) history(id string) ([]pumpRunRecord, int) {
	_, found, _ := c.lookup(id)
	out := []pumpRunRecord{}
	if c.store == nil {
		if !found {
			return out, http.StatusNotFound
		}
		return out, http.StatusOK
	}
	n, err := c.store.countRuns(id)
	if err != nil {
		log.Printf("pumps: %v", err)
		return out, http.StatusInternalServerError
	}
	if !found && n == 0 {
		return out, http.StatusNotFound
	}
	rows, err := c.store.recentRuns(id, pumpHistoryLimit)
	if err != nil {
		log.Printf("pumps: %v", err)
		return out, http.StatusInternalServerError
	}
	for _, r := range rows {
		out = append(out, pumpRunRecord{
			ID: r.ID, StartedAt: r.StartedAt, DurationS: r.DurationS, StartedBy: r.StartedBy, End: r.End,
			LevelBefore: r.LevelBefore, LevelAfter: r.LevelAfter,
		})
	}
	return out, http.StatusOK
}

// loop steps the pumps once every interval until ctx ends.
func (c *pumpController) loop(ctx context.Context, interval time.Duration) {
	c.mu.Lock()
	c.ctx = ctx
	c.mu.Unlock()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.step()
		}
	}
}

// ----- the API -----

func buildPumpsStatePayload() map[string]any {
	views := make([]pumpView, 0)
	errText := ""
	if globalPumps != nil {
		views, errText = globalPumps.views()
	}
	return map[string]any{"pumps": views, "error": errText}
}

func getPumpsHandler(c echo.Context) error {
	return c.JSON(http.StatusOK, buildPumpsStatePayload())
}

func pumpAnswer(c echo.Context, view pumpView, code int, msg string) error {
	if msg != "" {
		return c.JSON(code, map[string]any{"error": msg})
	}
	return c.JSON(code, view)
}

func postPumpStartHandler(c echo.Context) error {
	if globalPumps == nil {
		return c.JSON(http.StatusServiceUnavailable, map[string]any{"error": "Pump control isn't running."})
	}
	view, code, msg := globalPumps.start(c.Param("id"))
	return pumpAnswer(c, view, code, msg)
}

func postPumpStopHandler(c echo.Context) error {
	if globalPumps == nil {
		return c.JSON(http.StatusServiceUnavailable, map[string]any{"error": "Pump control isn't running."})
	}
	view, code, msg := globalPumps.stop(c.Param("id"))
	return pumpAnswer(c, view, code, msg)
}

func getPumpRunsHandler(c echo.Context) error {
	if globalPumps == nil {
		return c.JSON(http.StatusServiceUnavailable, map[string]any{"error": "Pump control isn't running."})
	}
	runs, code := globalPumps.history(c.Param("id"))
	switch code {
	case http.StatusNotFound:
		return c.JSON(code, map[string]any{"error": "That isn't a pump Helmcentral can control."})
	case http.StatusOK:
		return c.JSON(code, map[string]any{"runs": runs})
	}
	return c.JSON(code, map[string]any{"error": "Couldn't read the pump's runs. See Settings > Logs."})
}

func pumpRoutes() []apiRoute {
	return []apiRoute{
		{http.MethodGet, "/api/pumps", tierRead, getPumpsHandler},
		{http.MethodPost, "/api/pumps/:id/start", tierWrite, postPumpStartHandler},
		{http.MethodPost, "/api/pumps/:id/stop", tierWrite, postPumpStopHandler},
		{http.MethodGet, "/api/pumps/:id/runs", tierRead, getPumpRunsHandler},
	}
}
