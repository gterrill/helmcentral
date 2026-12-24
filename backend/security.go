package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

/*
The security alarm (ADR 0321): it hears the camera recorder's detections and,
by its mode, raises an alarm that stays until someone acknowledges it with the
PIN. The recorder detects and records whatever the mode is.

Events for the alarm log and the phone leave only through tick, on the alarm
evaluator's goroutine, so they are recorded in the order they happened.
*/

const (
	securityRulePrefix     = "helmcentral:security:"
	securityRecorderRuleID = securityRulePrefix + "recorder"

	securityOff    = "off"
	securityAboard = "aboard"
	securityAway   = "away"

	// securityAwayDelay is how long the crew have to leave.
	securityAwayDelay = time.Minute
	// securitySilence is how long the recorder may say nothing. It sends a
	// heartbeat every five seconds.
	securitySilence = 30 * time.Second
	// securityStartGrace is how long after Helmcentral starts the recorder has
	// to answer for the first time: both may be starting after a power cut.
	securityStartGrace = 3 * time.Minute
	securityReconnect  = 5 * time.Second
	securityMaxBackoff = time.Minute
	securityPictureMax = 10 * time.Second

	securityMaxChannel = 256
)

func isSecurityRule(ruleID string) bool { return strings.HasPrefix(ruleID, securityRulePrefix) }

func securityCameraRuleID(channel int) string {
	return securityRulePrefix + "camera:" + strconv.Itoa(channel)
}

func isSecurityCameraRule(ruleID string) bool {
	return strings.HasPrefix(ruleID, securityRulePrefix+"camera:")
}

// withoutSecurityAlarms is what may be told to Mate, a watch report or the
// heartbeat: they leave the boat, and security alarms go only to ntfy.
func withoutSecurityAlarms(alarms []alarmStatus) []alarmStatus {
	return slices.DeleteFunc(alarms, func(a alarmStatus) bool { return isSecurityRule(a.RuleID) })
}

type securityCamera struct {
	Channel int    `json:"channel"`
	Name    string `json:"name"`
	Aboard  bool   `json:"aboard"` // raises in Aboard as well as Away
}

type securityAlarm struct {
	RuleID   string
	Label    string
	Body     string
	RaisedAt time.Time
	Count    int
	LastAt   time.Time
	AckedAt  time.Time // only the recorder's alarm outlives being acknowledged
}

type securityController struct {
	store    *securityStore
	pin      *securityPIN
	clock    func() time.Time
	ntfyOn   func() bool
	location func() *time.Location // nil when the boat's clock is not known
	notice   func(notificationMessage)
	logOpen  func(ruleID string) (bool, error)
	// picture fetches a camera's picture now. nil sends alerts without one.
	picture func(ctx context.Context, cfg recorderConfig, channel int) ([]byte, error)

	mu              sync.Mutex
	settings        securityState
	awayAt          time.Time // when a waiting Away starts
	startedAt       time.Time
	contactAt       time.Time // zero until the recorder first answers
	alarms          map[string]*securityAlarm
	seen            map[int]time.Time
	lastEvent       map[int]int64
	pending         []alarmEvent
	restarted       bool // a restart while armed still has to be told
	picturesRefused bool
	stopListening   context.CancelFunc
	changed         chan struct{} // the login was saved: connect with it now
}

var globalSecurity *securityController

func init() { globalSecurity = newSecurityController() }

func newSecurityController() *securityController {
	clock := func() time.Time { return time.Now().UTC() }
	c := &securityController{
		pin:    &securityPIN{cost: bcrypt.DefaultCost, clock: clock},
		clock:  clock,
		ntfyOn: func() bool { return getAlarmTransports().Ntfy.Enabled },
		location: func() *time.Location {
			if bt := boatTimeLastFix(false); !bt.NoFix {
				return bt.Loc
			}
			return nil
		},
		notice: func(m notificationMessage) {
			if globalAlarmDispatcher != nil {
				globalAlarmDispatcher.enqueueAlarmReview(m, []string{transportNtfy})
			}
		},
		logOpen: func(ruleID string) (bool, error) {
			_, open, err := globalAlarmLogStore.OpenOccurrence(ruleID)
			return open, err
		},
		picture: func(ctx context.Context, cfg recorderConfig, channel int) ([]byte, error) {
			return newRecorderClient(cfg).snapshot(ctx, channel)
		},
		settings:  securityState{Mode: securityOff},
		alarms:    map[string]*securityAlarm{},
		seen:      map[int]time.Time{},
		lastEvent: map[int]int64{},
		changed:   make(chan struct{}, 1),
	}
	c.pin.tripped = func() {
		c.notice(c.noticeFor("pin", alarmStateAlarm, "Wrong Security PINs",
			fmt.Sprintf("%d wrong PINs were entered.", securityPINFreeTries)))
	}
	return c
}

func (c *securityController) noticeFor(id, state, title, body string) notificationMessage {
	return notificationMessage{Kind: notificationKindSecurityNotice, RuleID: securityRulePrefix + "notice:" + id,
		Label: title, State: state, Message: body, At: c.clock()}
}

// load takes up where the last run stopped. A wait for Away starts afresh, and
// an alarm the last run saved but never handed over is raised.
func (c *securityController) load() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	var err error
	if c.settings, err = c.store.state(); err != nil {
		return err
	}
	if c.alarms, err = c.store.alarms(); err != nil {
		return err
	}
	if c.seen, err = c.store.seen(); err != nil {
		return err
	}
	c.startedAt = c.clock()
	if c.settings.Previous != "" {
		c.awayAt = c.startedAt.Add(securityAwayDelay)
	}
	c.restarted = c.settings.Mode != securityOff

	ids := []string{securityRecorderRuleID}
	for _, cam := range c.settings.Cameras {
		ids = append(ids, securityCameraRuleID(cam.Channel))
	}
	for id := range c.alarms {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	for _, id := range ids {
		open, err := c.logOpen(id)
		if err != nil {
			return err
		}
		a := c.alarms[id]
		switch {
		case a != nil && !open:
			c.pending = append(c.pending, c.eventFor(alarmEventRaised, a))
		case a == nil && open:
			// Ended, and the power went before the log heard.
			c.pending = append(c.pending, c.eventFor(alarmEventCleared, &securityAlarm{RuleID: id, Label: "Security Alarm"}))
		}
	}
	return nil
}

// ----- mode -----

func (c *securityController) effectiveLocked(now time.Time) string {
	if c.settings.Previous != "" && now.Before(c.awayAt) {
		return c.settings.Previous
	}
	return c.settings.Mode
}

// securityReduces is true when going from one mode to another leaves fewer
// cameras watching.
func securityReduces(from, to string) bool {
	return to != from && (to == securityOff || from == securityAway)
}

func (c *securityController) setMode(mode, pin string) error {
	if mode != securityOff && mode != securityAboard && mode != securityAway {
		return refuseSecurity(http.StatusBadRequest, "The mode must be off, aboard or away.")
	}
	_, pinSet, err := c.pin.hash()
	if err != nil {
		return err
	}
	checked := false
	for {
		c.mu.Lock()
		if !securityReduces(c.settings.Mode, mode) || checked {
			defer c.mu.Unlock()
			return c.setModeLocked(mode, pinSet)
		}
		// Comparing a PIN takes a while, and detections must not wait for it.
		c.mu.Unlock()
		if err := c.pin.check(pin); err != nil {
			return err
		}
		checked = true
	}
}

func (c *securityController) setModeLocked(mode string, pinSet bool) error {
	if mode == c.settings.Mode {
		return nil
	}
	now := c.clock()
	if mode == securityOff {
		if err := c.store.turnOff(); err != nil {
			return err
		}
		log.Printf("security: turned off")
		c.settings.Mode, c.settings.Previous = securityOff, ""
		for _, id := range slices.Sorted(maps.Keys(c.alarms)) {
			c.endLocked(c.alarms[id], now)
		}
		return nil
	}
	if err := c.armProblemLocked(mode, pinSet, now); err != nil {
		return err
	}
	next := c.settings
	next.Mode, next.Previous = mode, ""
	if mode == securityAway {
		next.Previous = c.effectiveLocked(now)
	}
	if err := c.store.saveState(next); err != nil {
		return err
	}
	log.Printf("security: set to %s", mode)
	c.settings, c.awayAt = next, now.Add(securityAwayDelay)
	return nil
}

func (c *securityController) armProblemLocked(mode string, pinSet bool, now time.Time) error {
	problem := ""
	watching := slices.ContainsFunc(c.settings.Cameras, func(cam securityCamera) bool { return mode == securityAway || cam.Aboard })
	switch {
	case !pinSet:
		problem = "Set a security PIN first, in Settings > Security alarm."
	case !watching && mode == securityAboard:
		problem = "No camera is marked to watch while you are aboard. Choose one in Settings > Security alarm."
	case !watching:
		problem = "No camera is set up. Add one in Settings > Security alarm."
	case !c.ntfyOn():
		problem = "Turn on ntfy first, in Settings > Alarms: the alerts are sent by it."
	case c.settings.LoginRefused:
		problem = "The camera recorder refused its login. Enter it again in Settings > Security alarm."
	case !c.reachableLocked(now):
		problem = "The camera recorder is not answering, so the alarm was not turned on."
	}
	if problem != "" {
		return refuseSecurity(http.StatusConflict, problem)
	}
	return nil
}

func (c *securityController) reachableLocked(now time.Time) bool {
	return !c.contactAt.IsZero() && now.Sub(c.contactAt) < securitySilence
}

// ----- what the recorder says -----

// contact notes that the recorder has just answered.
func (c *securityController) contact() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.contactAt = c.clock()
}

// loginRefused stops the login being tried until it is saved again. It does
// nothing when the login on file is no longer the refused cfg: a new login
// saved meanwhile has not been tried.
func (c *securityController) loginRefused(refused recorderConfig) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if current, _ := c.recorderLocked(); current != refused {
		return
	}
	c.settings.LoginRefused = true
	if err := c.store.saveState(c.settings); err != nil {
		log.Printf("security: %v", err)
	}
}

func (c *securityController) detected(e recorderEvent) {
	if e.Action != "Start" || (e.Target != "" && e.Target != "Human") {
		return
	}
	if at, known := c.sight(e); known {
		// Last and unlocked: it only feeds the settings page, and the alarm and
		// its picture must not wait for it.
		if err := c.store.saveSeen(e.Channel, at); err != nil {
			log.Printf("security: %v", err)
		}
	}
}

// sight takes in one new detection and raises its alarm if its camera is
// watching. known is false for a camera not set up, or an event already heard.
func (c *securityController) sight(e recorderEvent) (at time.Time, known bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	i := slices.IndexFunc(c.settings.Cameras, func(cam securityCamera) bool { return cam.Channel == e.Channel })
	if i < 0 || (e.EventID != 0 && c.lastEvent[e.Channel] == e.EventID) {
		return time.Time{}, false
	}
	c.lastEvent[e.Channel] = e.EventID
	cam, now := c.settings.Cameras[i], c.clock()
	c.seen[cam.Channel] = now
	mode := c.effectiveLocked(now)
	if mode == securityOff || (mode == securityAboard && !cam.Aboard) {
		return now, true
	}
	if live := c.alarms[securityCameraRuleID(cam.Channel)]; live != nil {
		live.Count, live.LastAt = live.Count+1, now
		c.saveAlarmLocked(live)
		return now, true
	}
	label := "Person Detected"
	if e.Target == "" {
		label = "Movement Detected"
	}
	body := cam.Name + "."
	if at := c.clockLabel(now); at != "" {
		body = cam.Name + " at " + at + "."
	}
	c.raiseLocked(&securityAlarm{RuleID: securityCameraRuleID(cam.Channel), Label: label, Body: body, RaisedAt: now, Count: 1, LastAt: now},
		c.fetchPictureLocked(cam.Channel))
	return now, true
}

// clockLabel is a time as the boat's clocks show it, or "" when the boat's zone
// is not known.
func (c *securityController) clockLabel(at time.Time) string {
	loc := c.location()
	if loc == nil {
		return ""
	}
	return boatClock(at, loc)
}

// fetchPictureLocked asks for the picture straight away, while whoever it is
// may still be in it. Its channel gives one picture, or closes with none.
func (c *securityController) fetchPictureLocked(channel int) <-chan []byte {
	cfg, ok := c.recorderLocked()
	if c.picture == nil || !ok || c.picturesRefused {
		return nil
	}
	out := make(chan []byte, 1)
	go func() {
		defer close(out)
		ctx, cancel := context.WithTimeout(context.Background(), securityPictureMax)
		defer cancel()
		data, err := c.picture(ctx, cfg, channel)
		if err != nil {
			log.Printf("security: no picture from channel %d: %v", channel, err)
			if errors.Is(err, errRecorderRefused) {
				// Asking on every alarm could lock the recorder's account.
				c.mu.Lock()
				c.picturesRefused = true
				c.mu.Unlock()
			}
			return
		}
		out <- data
	}()
	return out
}

// ----- alarms -----

// raiseLocked saves the alarm before anything is sent, so a power cut between
// the two can't lose it. One that can't be saved is still raised.
func (c *securityController) raiseLocked(a *securityAlarm, picture <-chan []byte) {
	c.alarms[a.RuleID] = a
	c.saveAlarmLocked(a)
	e := c.eventFor(alarmEventRaised, a)
	e.picture = picture
	c.pending = append(c.pending, e)
}

func (c *securityController) saveAlarmLocked(a *securityAlarm) {
	if err := c.store.saveAlarm(a); err != nil {
		log.Printf("security: %v; it stands, but a restart would forget it", err)
	}
}

// endLocked ends an alarm already gone from the store. acked is zero when it
// ended by itself.
func (c *securityController) endLocked(a *securityAlarm, acked time.Time) {
	delete(c.alarms, a.RuleID)
	if a.AckedAt.IsZero() {
		a.AckedAt = acked
	}
	c.pending = append(c.pending, c.eventFor(alarmEventCleared, a))
}

func (c *securityController) statusFor(a *securityAlarm) alarmStatus {
	s := alarmStatus{RuleID: a.RuleID, Label: a.Label, Path: notificationsRoot + ".helmcentral.security." + strings.ReplaceAll(strings.TrimPrefix(a.RuleID, securityRulePrefix), ":", ""),
		Phase: alarmPhaseActive, State: alarmStateAlarm, Message: a.Body, RaisedAt: a.RaisedAt, AckedAt: a.AckedAt, CanAcknowledge: a.AckedAt.IsZero()}
	if !a.AckedAt.IsZero() {
		s.Phase = alarmPhaseAcknowledged
	}
	return s
}

func (c *securityController) eventFor(kind string, a *securityAlarm) alarmEvent {
	s := c.statusFor(a)
	if kind == alarmEventCleared {
		s.Phase, s.State, s.CanAcknowledge = alarmPhaseNormal, alarmStateNormal, false
	}
	return alarmEvent{Kind: kind, Status: s, Source: alarmSourceRule,
		Rule: alarmRule{ID: a.RuleID, Enabled: true, Label: a.Label, Path: s.Path, State: alarmStateAlarm, Notify: []string{transportNtfy}}}
}

func (c *securityController) acknowledge(ruleID, pin string) error {
	if err := c.pin.check(pin); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	a, now := c.alarms[ruleID], c.clock()
	if a == nil || !a.AckedAt.IsZero() {
		return refuseSecurity(http.StatusConflict, "That alarm has already been acknowledged.")
	}
	if ruleID == securityRecorderRuleID {
		// The cameras are still out of reach, so it stays, marked as seen.
		seen := *a
		seen.AckedAt = now
		if err := c.store.saveAlarm(&seen); err != nil {
			return err
		}
		*a = seen
		if err := globalAlarmLogStore.MarkAcknowledged(ruleID, now); err != nil {
			log.Printf("alarm log: %v", err)
		}
		return nil
	}
	if err := c.store.deleteAlarm(ruleID); err != nil {
		return err
	}
	c.endLocked(a, now)
	return nil
}

func (c *securityController) tick(now time.Time) []alarmEvent {
	if c == nil || c.store == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.settings.Previous != "" && !now.Before(c.awayAt) {
		c.settings.Previous = ""
		if err := c.store.saveState(c.settings); err != nil {
			log.Printf("security: %v", err)
		}
		log.Printf("security: Away has started")
	}
	if c.restarted {
		c.restarted = false
		c.tellRestartLocked()
	}
	c.watchRecorderLocked(now)
	out := c.pending
	c.pending = nil
	return out
}

func (c *securityController) tellRestartLocked() {
	mode := map[string]string{securityAboard: "Aboard", securityAway: "Away"}[c.settings.Mode]
	state, body := alarmStateWarn, "The security alarm is still set to "+mode+"."
	for _, id := range slices.Sorted(maps.Keys(c.alarms)) {
		if a := c.alarms[id]; a.AckedAt.IsZero() {
			state = alarmStateAlarm
			body += "\nNot acknowledged: " + a.Label + ". " + a.Body
		}
	}
	c.notice(c.noticeFor("restart", state, "Helmcentral Restarted", body))
}

// watchRecorderLocked raises the alarm for a recorder that went quiet or
// refused its login while the alarm is on, and ends it when the recorder answers.
func (c *securityController) watchRecorderLocked(now time.Time) {
	live := c.alarms[securityRecorderRuleID]
	if !c.settings.LoginRefused && c.reachableLocked(now) {
		if live != nil {
			if err := c.store.deleteAlarm(live.RuleID); err != nil {
				log.Printf("security: %v", err)
			}
			c.endLocked(live, time.Time{})
		}
		return
	}
	quietSince, limit := c.contactAt, securitySilence
	if quietSince.IsZero() {
		quietSince, limit = c.startedAt, securityStartGrace
	}
	if c.effectiveLocked(now) == securityOff || (!c.settings.LoginRefused && now.Sub(quietSince) < limit) {
		return
	}
	label, body := "Cameras Not Reachable", "The camera recorder is not answering. Nobody would be detected."
	if c.settings.LoginRefused {
		label, body = "Camera Login Refused", "The camera recorder refused its login. Nobody would be detected."
	}
	if live != nil {
		if live.Label == label {
			return
		}
		c.endLocked(live, time.Time{})
	}
	c.raiseLocked(&securityAlarm{RuleID: securityRecorderRuleID, Label: label, Body: body, RaisedAt: now, Count: 1, LastAt: now}, nil)
}

func (c *securityController) active() []alarmStatus {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []alarmStatus
	for _, id := range slices.Sorted(maps.Keys(c.alarms)) {
		a := c.alarms[id]
		s := c.statusFor(a)
		if a.Count > 1 {
			s.Message += fmt.Sprintf(" Seen %d times", a.Count)
			if at := c.clockLabel(a.LastAt); at != "" {
				s.Message += ", last at " + at
			}
			s.Message += "."
		}
		out = append(out, s)
	}
	return out
}

// ownedPaths is empty: security alarms are never published to SignalK.
func (c *securityController) ownedPaths() []string { return nil }

// ----- settings -----

type securitySettingsInput struct {
	Address  string           `json:"address"`
	Username string           `json:"username"`
	Password string           `json:"password"` // empty keeps the saved one
	Cameras  []securityCamera `json:"cameras"`
}

func (in *securitySettingsInput) validate() error {
	bad := func(message string) error { return refuseSecurity(http.StatusBadRequest, message) }
	in.Address, in.Username = strings.TrimSpace(in.Address), strings.TrimSpace(in.Username)
	if in.Address == "" {
		return bad("Enter the recorder's address.")
	}
	u, err := url.Parse("http://" + in.Address)
	if err != nil || u.Host != in.Address || u.User != nil {
		return bad("Enter the recorder's address alone, such as recorder.local or recorder.local:8080.")
	}
	if err := validateWebhookURL("http://" + in.Address); err != nil {
		log.Printf("security: recorder address refused: %v", err)
		return bad("That address can't be used: it is not found on the network, or is this computer's own.")
	}
	if in.Username == "" || strings.ContainsAny(in.Username, "\"\\\r\n:") {
		return bad("Enter the recorder's user name, without quotes or colons.")
	}
	used := map[int]bool{}
	for i := range in.Cameras {
		cam := &in.Cameras[i]
		cam.Name = strings.Join(strings.Fields(cam.Name), " ")
		switch {
		case cam.Channel < 1 || cam.Channel > securityMaxChannel:
			return bad(fmt.Sprintf("A camera's channel must be from 1 to %d.", securityMaxChannel))
		case used[cam.Channel]:
			return bad(fmt.Sprintf("Channel %d is used twice.", cam.Channel))
		case cam.Name == "" || len([]rune(cam.Name)) > 40:
			return bad(fmt.Sprintf("Give the camera on channel %d a name of up to 40 letters.", cam.Channel))
		}
		used[cam.Channel] = true
	}
	return nil
}

func (c *securityController) saveSettings(in securitySettingsInput, pin string) error {
	if err := c.checkPINIfSet(pin); err != nil {
		return err
	}
	if err := in.validate(); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.settings.Mode != securityOff {
		return refuseSecurity(http.StatusConflict, "Turn the security alarm off before changing its settings.")
	}
	saved, hasPassword, err := globalSecretsStore.Get(securityPasswordSecret)
	if err != nil {
		return fmt.Errorf("read the recorder's password: %w", err)
	}
	moved := destinationChanged(c.settings.Address, in.Address) || c.settings.Username != in.Username
	if in.Password == "" && (moved || !hasPassword) {
		return refuseSecurity(http.StatusBadRequest, "Enter the recorder's password.")
	}
	next := c.settings
	next.Address, next.Username, next.Cameras = in.Address, in.Username, in.Cameras
	login := moved || in.Password != "" && (in.Password != saved || c.settings.LoginRefused)
	if login {
		// The old password goes first: a failure part-way leaves no password,
		// never one paired with an address it was not given for.
		if err := globalSecretsStore.Set(securityPasswordSecret, ""); err != nil {
			return err
		}
		next.LoginRefused = false
	}
	if err := c.store.saveState(next); err != nil {
		return err
	}
	c.settings = next
	if !login {
		return nil
	}
	if err := globalSecretsStore.Set(securityPasswordSecret, in.Password); err != nil {
		return err
	}
	c.contactAt, c.picturesRefused = time.Time{}, false
	if c.stopListening != nil {
		c.stopListening()
	}
	select {
	case c.changed <- struct{}{}:
	default:
	}
	return nil
}

// checkPINIfSet guards a setting the alarm depends on. Before there is a PIN
// the alarm can't be on, so there is nothing to guard.
func (c *securityController) checkPINIfSet(pin string) error {
	_, set, err := c.pin.hash()
	if err != nil {
		return err
	}
	if !set {
		return nil
	}
	return c.pin.check(pin)
}

// ----- views -----

type securityView struct {
	SetUp         bool   `json:"set_up"`
	Mode          string `json:"mode"`
	Effective     string `json:"effective"`
	AwayInSeconds int    `json:"away_in_seconds"`
	// Recorder is ok, starting, lost or refused.
	Recorder string `json:"recorder"`
	NtfyOn   bool   `json:"ntfy_on"`
}

func (c *securityController) view() securityView {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.clock()
	v := securityView{SetUp: len(c.settings.Cameras) > 0, Mode: c.settings.Mode, Effective: c.effectiveLocked(now), NtfyOn: c.ntfyOn(), Recorder: "lost"}
	if v.Effective != v.Mode {
		v.AwayInSeconds = int((c.awayAt.Sub(now) + time.Second - 1) / time.Second)
	}
	switch {
	case c.settings.LoginRefused:
		v.Recorder = "refused"
	case c.reachableLocked(now):
		v.Recorder = "ok"
	case c.contactAt.IsZero() && now.Sub(c.startedAt) < securityStartGrace:
		v.Recorder = "starting"
	}
	return v
}

type securityCameraView struct {
	securityCamera
	LastSeen *time.Time `json:"last_seen,omitempty"`
}

type securitySettingsView struct {
	Address  string               `json:"address"`
	Username string               `json:"username"`
	Cameras  []securityCameraView `json:"cameras"`
	PINSet   bool                 `json:"pin_set"`
	// PasswordSet says whether the recorder's password is saved, never what it is.
	PasswordSet bool `json:"password_set"`
}

func (c *securityController) settingsView() (securitySettingsView, error) {
	_, pinSet, err := c.pin.hash()
	if err != nil {
		return securitySettingsView{}, err
	}
	passwordSet, err := globalSecretsStore.Has(securityPasswordSecret)
	if err != nil {
		return securitySettingsView{}, fmt.Errorf("read the recorder's password: %w", err)
	}
	v := securitySettingsView{PINSet: pinSet, PasswordSet: passwordSet, Cameras: []securityCameraView{}}
	c.mu.Lock()
	defer c.mu.Unlock()
	v.Address, v.Username = c.settings.Address, c.settings.Username
	for _, cam := range c.settings.Cameras {
		cv := securityCameraView{securityCamera: cam}
		if at, ok := c.seen[cam.Channel]; ok {
			cv.LastSeen = &at
		}
		v.Cameras = append(v.Cameras, cv)
	}
	return v, nil
}

// ----- listening -----

// recorder is the login to use, and false when there is none or it was refused.
func (c *securityController) recorder() (recorderConfig, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.recorderLocked()
}

func (c *securityController) recorderLocked() (recorderConfig, bool) {
	if c.settings.Address == "" || c.settings.LoginRefused || globalSecretsStore == nil {
		return recorderConfig{}, false
	}
	password, ok, err := globalSecretsStore.Get(securityPasswordSecret)
	if err != nil {
		log.Printf("security: read the recorder's password: %v", err)
	}
	if err != nil || !ok {
		return recorderConfig{}, false
	}
	return recorderConfig{Address: c.settings.Address, User: c.settings.Username, Password: password}, true
}

// run listens to the recorder until ctx ends, whatever the mode: the settings
// show when each camera last saw someone, and arming needs to know it answers.
func (c *securityController) run(ctx context.Context) {
	last := ""
	for ctx.Err() == nil {
		if cfg, ok := c.recorder(); ok {
			err := c.listenOnce(ctx, cfg)
			if errors.Is(err, errRecorderRefused) {
				c.loginRefused(cfg)
			}
			if text := fmt.Sprint(err); err != nil && ctx.Err() == nil && text != last {
				log.Printf("security: %s", text)
				last = text
			}
		}
		select {
		case <-ctx.Done():
		case <-c.changed:
		case <-time.After(securityReconnect):
		}
	}
}

func (c *securityController) listenOnce(ctx context.Context, cfg recorderConfig) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	c.mu.Lock()
	if current, _ := c.recorderLocked(); current != cfg {
		// Saved again since cfg was read; c.changed has run start over.
		c.mu.Unlock()
		return nil
	}
	c.stopListening = cancel
	// A recorder that restarted counts its events from the beginning again.
	clear(c.lastEvent)
	c.mu.Unlock()
	return newRecorderClient(cfg).listen(ctx, securitySilence, c.contact, c.detected)
}
