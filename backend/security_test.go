package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const testSecurityPIN = "246810"

// securityRig is a boat with three cameras, a recorder that answers, ntfy on
// and a PIN. The clock moves only when the test moves it.
type securityRig struct {
	t       *testing.T
	c       *securityController
	db      string
	now     time.Time
	up      bool // the recorder is answering
	ntfy    bool
	notices []notificationMessage
	secrets *secretsStore
	log     *alarmLogStore
	nextID  int64
}

func newSecurityRig(t *testing.T) *securityRig {
	t.Helper()
	r := &securityRig{t: t, db: filepath.Join(t.TempDir(), "h.sqlite"), now: alarmNow, up: true, ntfy: true,
		secrets: withTestSecretsStore(t), log: newTestAlarmLog(t)}
	prevLog, prevDispatch, prevSecurity := globalAlarmLogStore, globalAlarmDispatcher, globalSecurity
	globalAlarmLogStore, globalAlarmDispatcher = r.log, nil
	t.Cleanup(func() {
		globalAlarmLogStore, globalAlarmDispatcher, globalSecurity = prevLog, prevDispatch, prevSecurity
	})
	r.start()
	if err := r.c.saveSettings(securitySettingsInput{Address: "192.0.2.5", Username: "cam", Password: "pw", Cameras: []securityCamera{
		{Channel: 1, Name: "Bow"}, {Channel: 2, Name: "Swim platform", Aboard: true}, {Channel: 3, Name: "Side deck"}}}, ""); err != nil {
		t.Fatal(err)
	}
	if err := r.c.pin.set("", testSecurityPIN); err != nil {
		t.Fatal(err)
	}
	r.step(0)
	return r
}

// start is Helmcentral starting on the boat's database.
func (r *securityRig) start() {
	r.t.Helper()
	store, err := newSecurityStore(r.db)
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { store.Close() })
	c := newSecurityController()
	c.store = store
	c.pin.cost = bcrypt.MinCost
	c.clock = func() time.Time { return r.now }
	c.pin.clock = c.clock
	c.ntfyOn = func() bool { return r.ntfy }
	c.location = func() *time.Location { return time.FixedZone("boat", 10*3600) }
	c.notice = func(m notificationMessage) { r.notices = append(r.notices, m) }
	c.picture = nil
	if err := c.load(); err != nil {
		r.t.Fatal(err)
	}
	r.c, globalSecurity = c, c
}

// step moves the clock, lets the recorder answer if it is up, and runs one
// tick as the alarm evaluator does.
func (r *securityRig) step(d time.Duration) []alarmEvent {
	r.now = r.now.Add(d)
	if r.up {
		r.c.contact()
	}
	events := r.c.tick(r.now)
	for _, e := range events {
		recordAlarmEvent(e, r.now)
	}
	return events
}

func (r *securityRig) person(channel int) {
	r.nextID++
	r.c.detected(recorderEvent{Action: "Start", Channel: channel, EventID: r.nextID, Target: "Human"})
}

func (r *securityRig) mode(mode, pin string) {
	r.t.Helper()
	if err := r.c.setMode(mode, pin); err != nil {
		r.t.Fatalf("mode %s: %v", mode, err)
	}
}

func (r *securityRig) away() {
	r.t.Helper()
	r.mode(securityAway, "")
	for range 7 {
		r.step(10 * time.Second)
	}
	if v := r.c.view(); v.Effective != securityAway {
		r.t.Fatalf("not away: %+v", v)
	}
}

func (r *securityRig) logRows() int {
	r.t.Helper()
	rows, err := r.log.Recent(100)
	if err != nil {
		r.t.Fatal(err)
	}
	return len(rows)
}

func kinds(events []alarmEvent) string {
	var out []string
	for _, e := range events {
		out = append(out, e.Kind+" "+e.Rule.Label)
	}
	return strings.Join(out, ", ")
}

func wantRefusal(t *testing.T, err error, status int, words string) {
	t.Helper()
	var refused *securityRefusal
	if !errors.As(err, &refused) || refused.Status != status || !strings.Contains(refused.Message, words) {
		t.Fatalf("got %v, want a %d saying %q", err, status, words)
	}
}

func TestSecurity_OnePersonIsOneAlarmUntilAcknowledged(t *testing.T) {
	r := newSecurityRig(t)
	r.away()
	r.now = time.Date(2026, 8, 13, 16, 14, 0, 0, time.UTC) // 2.14 AM aboard
	r.person(2)
	events := r.step(time.Second)
	if kinds(events) != "raised Person Detected" {
		t.Fatalf("got %q", kinds(events))
	}
	e := events[0]
	if e.Status.Message != "Swim platform at 2.14 AM." || e.Rule.State != alarmStateAlarm || e.Rule.MateReviews {
		t.Errorf("got %+v", e)
	}
	if len(e.Rule.Notify) != 1 || e.Rule.Notify[0] != transportNtfy {
		t.Errorf("goes to %v, want ntfy alone", e.Rule.Notify)
	}
	for range 3 {
		r.person(2)
		if got := r.step(time.Minute); len(got) != 0 {
			t.Fatalf("a repeat sent %q", kinds(got))
		}
	}
	live := r.c.active()
	if len(live) != 1 || !live[0].CanAcknowledge || !strings.Contains(live[0].Message, "Seen 4 times") {
		t.Fatalf("live: %+v", live)
	}
	r.person(1)
	if got := kinds(r.step(time.Second)); got != "raised Person Detected" {
		t.Fatalf("another camera: %q", got)
	}
	if err := r.c.acknowledge(live[0].RuleID, testSecurityPIN); err != nil {
		t.Fatal(err)
	}
	if got := kinds(r.step(time.Second)); got != "cleared Person Detected" {
		t.Fatalf("acknowledging: %q", got)
	}
	rows, _ := r.log.Recent(10)
	acked := 0
	for _, row := range rows {
		if row.RuleID == live[0].RuleID && row.AckedAt != nil && row.ClearedAt != nil {
			acked++
		}
	}
	if acked != 1 {
		t.Errorf("log has %d acknowledged rows for it, want 1: %+v", acked, rows)
	}
	r.person(2)
	if got := kinds(r.step(time.Second)); got != "raised Person Detected" || r.logRows() != 3 {
		t.Fatalf("a new person after acknowledging: %q, %d rows", got, r.logRows())
	}
}

func TestSecurity_WhichCamerasRaiseInEachMode(t *testing.T) {
	r := newSecurityRig(t)
	r.person(2)
	if got := r.step(time.Second); len(got) != 0 {
		t.Fatalf("off: %q", kinds(got))
	}
	r.mode(securityAboard, "")
	r.person(1)
	if got := r.step(time.Second); len(got) != 0 {
		t.Fatalf("aboard, unmarked camera: %q", kinds(got))
	}
	r.person(2)
	if got := r.step(time.Second); len(got) != 1 {
		t.Fatalf("aboard, marked camera: %q", kinds(got))
	}
}

func TestSecurity_WhatIsNotADetection(t *testing.T) {
	r := newSecurityRig(t)
	r.away()
	for name, e := range map[string]recorderEvent{
		"a stop":            {Action: "Stop", Channel: 2, EventID: 900, Target: "Human"},
		"a boat":            {Action: "Start", Channel: 2, EventID: 901, Target: "Vehicle"},
		"an unknown camera": {Action: "Start", Channel: 9, EventID: 902, Target: "Human"},
	} {
		r.c.detected(e)
		if got := r.step(time.Second); len(got) != 0 {
			t.Errorf("%s raised %q", name, kinds(got))
		}
	}
	// One whose details can't be read still counts, without claiming a person.
	r.c.detected(recorderEvent{Action: "Start", Channel: 2})
	if got := kinds(r.step(time.Second)); got != "raised Movement Detected" {
		t.Errorf("unreadable details: %q", got)
	}
}

func TestSecurity_ARepeatedEventIsOne(t *testing.T) {
	r := newSecurityRig(t)
	r.away()
	e := recorderEvent{Action: "Start", Channel: 2, EventID: 7, Target: "Human"}
	r.c.detected(e)
	r.step(time.Second)
	if err := r.c.acknowledge(securityCameraRuleID(2), testSecurityPIN); err != nil {
		t.Fatal(err)
	}
	r.step(time.Second)
	r.c.detected(e)
	if got := r.step(time.Second); len(got) != 0 {
		t.Fatalf("the same event raised again: %q", kinds(got))
	}
}

func TestSecurity_AwayWaitsSixtySecondsAndAboardStaysLive(t *testing.T) {
	r := newSecurityRig(t)
	r.mode(securityAboard, "")
	r.mode(securityAway, "")
	for range 5 {
		r.step(10 * time.Second)
	}
	r.step(9 * time.Second) // 59 s
	r.person(1)
	if got := r.step(0); len(got) != 0 {
		t.Fatalf("at 59 s: %q", kinds(got))
	}
	r.person(2)
	if got := r.step(0); len(got) != 1 {
		t.Fatalf("the Aboard camera went quiet during the wait: %q", kinds(got))
	}
	if v := r.c.view(); v.Mode != securityAway || v.Effective != securityAboard || v.AwayInSeconds != 1 {
		t.Errorf("view %+v", v)
	}
	r.step(2 * time.Second) // 61 s
	r.person(1)
	if got := r.step(0); len(got) != 1 {
		t.Fatalf("at 61 s: %q", kinds(got))
	}
}

// The mode holds even if no tick has run since the wait ended.
func TestSecurity_AwayStartsOnTimeWithoutATick(t *testing.T) {
	r := newSecurityRig(t)
	r.mode(securityAway, "")
	r.now = r.now.Add(61 * time.Second)
	r.person(1)
	if got := kinds(r.step(0)); got != "raised Person Detected" {
		t.Fatalf("got %q", got)
	}
}

func TestSecurity_ChoosingAwayAgainDoesNotRestartTheWait(t *testing.T) {
	r := newSecurityRig(t)
	r.mode(securityAway, "")
	r.step(30 * time.Second)
	r.mode(securityAway, "")
	r.step(20 * time.Second)
	r.step(11 * time.Second)
	if v := r.c.view(); v.Effective != securityAway {
		t.Fatalf("the wait restarted: %+v", v)
	}
	r.mode(securityAway, "")
	if v := r.c.view(); v.Effective != securityAway {
		t.Fatalf("choosing Away while Away dropped it: %+v", v)
	}
}

func TestSecurity_TurningItDownTakesThePIN(t *testing.T) {
	r := newSecurityRig(t)
	r.away()
	wantRefusal(t, r.c.setMode(securityOff, ""), 403, "PIN")
	wantRefusal(t, r.c.setMode(securityAboard, "111111"), 403, "PIN")
	if v := r.c.view(); v.Mode != securityAway {
		t.Fatalf("mode is now %s", v.Mode)
	}
	r.mode(securityAboard, testSecurityPIN)
	wantRefusal(t, r.c.setMode(securityOff, ""), 403, "PIN")
	// During the wait too.
	r.mode(securityAway, "")
	wantRefusal(t, r.c.setMode(securityAboard, ""), 403, "PIN")
	r.mode(securityOff, testSecurityPIN)
	r.mode(securityOff, "")
	if err := r.c.setMode("holiday", ""); err == nil {
		t.Error("an unknown mode was accepted")
	}
}

func TestSecurity_TurningItOffEndsEveryAlarm(t *testing.T) {
	r := newSecurityRig(t)
	r.away()
	r.person(1)
	r.person(2)
	r.step(time.Second)
	r.person(3) // not yet handed over when it is turned off
	r.mode(securityOff, testSecurityPIN)
	r.person(1)
	r.step(time.Second)
	if live := r.c.active(); len(live) != 0 {
		t.Fatalf("still live: %+v", live)
	}
	rows, _ := r.log.Recent(10)
	if len(rows) != 3 {
		t.Fatalf("%d log rows, want 3", len(rows))
	}
	for _, row := range rows {
		if row.ClearedAt == nil || row.AckedAt == nil {
			t.Errorf("not closed: %+v", row)
		}
	}
}

func TestSecurity_ARestartKeepsTheModeAndSaysSo(t *testing.T) {
	r := newSecurityRig(t)
	r.start()
	r.step(time.Second)
	if len(r.notices) != 0 {
		t.Fatalf("off: sent %+v", r.notices)
	}
	r.mode(securityAboard, "")
	r.start()
	r.step(time.Second)
	r.step(time.Second)
	if len(r.notices) != 1 || r.c.view().Effective != securityAboard {
		t.Fatalf("aboard: %d notices, view %+v", len(r.notices), r.c.view())
	}
	if r.notices[0].State != alarmStateWarn || ntfyPriorityFor(r.notices[0]) != "3" {
		t.Errorf("notice %+v", r.notices[0])
	}
}

func TestSecurity_ARestartDuringTheWaitStartsItAfresh(t *testing.T) {
	r := newSecurityRig(t)
	r.mode(securityAboard, "")
	r.mode(securityAway, "")
	r.step(50 * time.Second)
	r.start()
	r.step(20 * time.Second)
	if v := r.c.view(); v.Mode != securityAway || v.Effective != securityAboard {
		t.Fatalf("%+v", v)
	}
	r.step(41 * time.Second)
	if v := r.c.view(); v.Effective != securityAway {
		t.Fatalf("%+v", v)
	}
}

func TestSecurity_ARestartKeepsALiveAlarmWithoutRaisingItAgain(t *testing.T) {
	r := newSecurityRig(t)
	r.away()
	r.person(2)
	r.step(time.Second)
	r.start()
	if got := r.step(time.Second); len(got) != 0 || r.logRows() != 1 {
		t.Fatalf("raised again: %q, %d rows", kinds(got), r.logRows())
	}
	if live := r.c.active(); len(live) != 1 || live[0].Label != "Person Detected" {
		t.Fatalf("live %+v", live)
	}
	if len(r.notices) != 1 || !strings.Contains(r.notices[0].Message, "Swim platform") || ntfyPriorityFor(r.notices[0]) != "5" {
		t.Fatalf("notices %+v", r.notices)
	}
	if err := r.c.acknowledge(securityCameraRuleID(2), testSecurityPIN); err != nil {
		t.Fatal(err)
	}
	r.step(time.Second)
	r.start()
	r.step(time.Second)
	if live := r.c.active(); len(live) != 0 {
		t.Fatalf("an acknowledged alarm came back: %+v", live)
	}
}

func TestSecurity_AnAlarmSavedButNotSentIsRaisedAfterARestart(t *testing.T) {
	r := newSecurityRig(t)
	r.away()
	r.person(2) // power cut before the next tick
	r.start()
	if got := kinds(r.step(time.Second)); got != "raised Person Detected" || r.logRows() != 1 {
		t.Fatalf("got %q, %d rows", got, r.logRows())
	}
}

func TestSecurity_AcknowledgeAndDetectionAtOnce(t *testing.T) {
	r := newSecurityRig(t)
	r.away()
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.c.detected(recorderEvent{Action: "Start", Channel: 1 + i%3, EventID: int64(1000 + i), Target: "Human"})
		}()
	}
	wg.Add(1)
	go func() { defer wg.Done(); _ = r.c.setMode(securityOff, testSecurityPIN) }()
	wg.Wait()
	r.step(time.Second)
	if live := r.c.active(); len(live) != 0 {
		t.Fatalf("live after turning off: %+v", live)
	}
	rows, _ := r.log.Recent(50)
	for _, row := range rows {
		if row.ClearedAt == nil {
			t.Errorf("left open: %+v", row)
		}
	}
}

func TestSecurity_CamerasNotReachable(t *testing.T) {
	r := newSecurityRig(t)
	r.away()
	r.up = false
	if got := r.step(29 * time.Second); len(got) != 0 {
		t.Fatalf("at 29 s: %q", kinds(got))
	}
	events := r.step(2 * time.Second)
	if kinds(events) != "raised Cameras Not Reachable" {
		t.Fatalf("at 31 s: %q", kinds(events))
	}
	if p := ntfyPriorityFor(notificationFor(events[0], "", r.now)); p != "4" {
		t.Errorf("priority %s", p)
	}
	// Acknowledging marks it seen; only the recorder answering ends it.
	if err := r.c.acknowledge(securityRecorderRuleID, testSecurityPIN); err != nil {
		t.Fatal(err)
	}
	if got := r.step(time.Minute); len(got) != 0 {
		t.Fatalf("after acknowledging: %q", kinds(got))
	}
	live := r.c.active()
	if len(live) != 1 || live[0].Phase != alarmPhaseAcknowledged || live[0].CanAcknowledge {
		t.Fatalf("live %+v", live)
	}
	r.up = true
	if got := kinds(r.step(time.Second)); got != "cleared Cameras Not Reachable" {
		t.Fatalf("answering again: %q", got)
	}
}

func TestSecurity_NothingIsRaisedForALostRecorderWhileOff(t *testing.T) {
	r := newSecurityRig(t)
	r.up = false
	if got := r.step(10 * time.Minute); len(got) != 0 {
		t.Fatalf("got %q", kinds(got))
	}
}

func TestSecurity_AfterAStartTheRecorderGetsThreeMinutes(t *testing.T) {
	r := newSecurityRig(t)
	r.away()
	r.up = false
	r.start()
	r.step(0)
	if got := r.step(179 * time.Second); len(got) != 0 {
		t.Fatalf("at 2 min 59 s: %q", kinds(got))
	}
	if got := kinds(r.step(2 * time.Second)); got != "raised Cameras Not Reachable" {
		t.Fatalf("at 3 min 1 s: %q", got)
	}
}

func TestSecurity_ARefusedLoginIsItsOwnAlarmAndStaysRefused(t *testing.T) {
	r := newSecurityRig(t)
	r.away()
	r.up = false
	cfg, _ := r.c.recorder()
	r.c.loginRefused(cfg)
	if got := kinds(r.step(time.Second)); got != "raised Camera Login Refused" {
		t.Fatalf("got %q", got)
	}
	r.start()
	if _, ok := r.c.recorder(); ok {
		t.Fatal("a refused login would be tried again after a restart")
	}
	r.mode(securityOff, testSecurityPIN)
	if err := r.c.saveSettings(securitySettingsInput{Address: "192.0.2.5", Username: "cam", Password: "new", Cameras: r.c.settings.Cameras}, testSecurityPIN); err != nil {
		t.Fatal(err)
	}
	if cfg, ok := r.c.recorder(); !ok || cfg.Password != "new" {
		t.Fatal("saving the login did not allow it to be tried")
	}
}

func TestSecurity_ARefusalOfAnOldLoginDoesNotRefuseANewlySavedOne(t *testing.T) {
	r := newSecurityRig(t)
	oldCfg, ok := r.c.recorder()
	if !ok {
		t.Fatal("no login to start from")
	}
	r.mode(securityOff, testSecurityPIN)
	if err := r.c.saveSettings(securitySettingsInput{Address: "192.0.2.5", Username: "cam", Password: "new", Cameras: r.c.settings.Cameras}, testSecurityPIN); err != nil {
		t.Fatal(err)
	}
	r.c.loginRefused(oldCfg)
	if r.c.settings.LoginRefused {
		t.Fatal("the new login was marked refused without being tried")
	}
	current, ok := r.c.recorder()
	if !ok || current.Password != "new" {
		t.Fatal("the new login is no longer offered")
	}
	r.c.loginRefused(current)
	if !r.c.settings.LoginRefused {
		t.Fatal("a refusal of the current login did not stick")
	}
}

func TestSecurity_ArmingSaysWhatIsMissing(t *testing.T) {
	r := newSecurityRig(t)
	r.ntfy = false
	wantRefusal(t, r.c.setMode(securityAway, ""), 409, "ntfy")
	r.ntfy = true
	r.up = false
	r.now = r.now.Add(time.Minute)
	wantRefusal(t, r.c.setMode(securityAway, ""), 409, "recorder")
	r.up = true
	r.step(0)
	if err := r.c.saveSettings(securitySettingsInput{Address: "192.0.2.5", Username: "cam", Cameras: []securityCamera{{Channel: 1, Name: "Bow"}}}, testSecurityPIN); err != nil {
		t.Fatal(err)
	}
	r.step(0)
	wantRefusal(t, r.c.setMode(securityAboard, ""), 409, "camera")
	if err := r.c.pin.reset(); err != nil {
		t.Fatal(err)
	}
	wantRefusal(t, r.c.setMode(securityAway, ""), 409, "PIN")
	if v := r.c.view(); v.Mode != securityOff {
		t.Fatalf("mode %s", v.Mode)
	}
}

func TestSecurity_Settings(t *testing.T) {
	r := newSecurityRig(t)
	in := securitySettingsInput{Address: "192.0.2.5", Username: "cam", Cameras: []securityCamera{{Channel: 1, Name: "Bow"}}}
	wantRefusal(t, r.c.saveSettings(in, ""), 403, "PIN")
	if err := r.c.saveSettings(in, testSecurityPIN); err != nil {
		t.Fatal(err)
	}
	if cfg, ok := r.c.recorder(); !ok || cfg.Password != "pw" {
		t.Error("the password was lost by a save that left it alone")
	}
	moved := in
	moved.Address = "192.0.2.6"
	wantRefusal(t, r.c.saveSettings(moved, testSecurityPIN), 400, "password")
	for name, bad := range map[string]securitySettingsInput{
		"loopback":     {Address: "127.0.0.1", Username: "cam", Password: "p"},
		"a path":       {Address: "192.0.2.5/x?y", Username: "cam", Password: "p"},
		"a login":      {Address: "a:b@192.0.2.5", Username: "cam", Password: "p"},
		"no user":      {Address: "192.0.2.5", Password: "p"},
		"quoted user":  {Address: "192.0.2.5", Username: `a"b`, Password: "p"},
		"same channel": {Address: "192.0.2.5", Username: "cam", Cameras: []securityCamera{{Channel: 1, Name: "A"}, {Channel: 1, Name: "B"}}},
		"no name":      {Address: "192.0.2.5", Username: "cam", Cameras: []securityCamera{{Channel: 1, Name: " "}}},
		"channel 0":    {Address: "192.0.2.5", Username: "cam", Cameras: []securityCamera{{Channel: 0, Name: "A"}}},
	} {
		if err := r.c.saveSettings(bad, testSecurityPIN); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	r.step(0)
	r.mode(securityAway, "")
	wantRefusal(t, r.c.saveSettings(in, testSecurityPIN), 409, "off")
}

func TestSecurity_LastSeenIsKept(t *testing.T) {
	r := newSecurityRig(t)
	r.person(3)
	r.start()
	view, err := r.c.settingsView()
	if err != nil {
		t.Fatal(err)
	}
	for _, cam := range view.Cameras {
		if (cam.Channel == 3) != (cam.LastSeen != nil) {
			t.Errorf("%+v", cam)
		}
	}
}

func TestSecurity_IsOneOfTheAlarmProducers(t *testing.T) {
	r := newSecurityRig(t)
	r.away()
	r.person(2)
	r.step(time.Second)
	found := false
	for _, p := range alarmProducers() {
		found = found || p == alarmProducer(r.c)
	}
	if !found || !isBuiltInAlarmCheck(securityCameraRuleID(2)) {
		t.Fatalf("producer %v, built in %v", found, isBuiltInAlarmCheck(securityCameraRuleID(2)))
	}
}

func TestSecurityPIN_Guessing(t *testing.T) {
	r := newSecurityRig(t)
	for i := range 5 {
		wantRefusal(t, r.c.pin.check("000000"), 403, "PIN")
		if i < 4 && len(r.notices) != 0 {
			t.Fatal("told too early")
		}
	}
	// Even the right one waits now, so a wrong answer says nothing.
	wantRefusal(t, r.c.pin.check(testSecurityPIN), 429, "second")
	if len(r.notices) != 1 {
		t.Fatalf("%d notices, want one", len(r.notices))
	}
	r.now = r.now.Add(31 * time.Second)
	wantRefusal(t, r.c.pin.check("000000"), 403, "PIN")
	wantRefusal(t, r.c.pin.check("000000"), 429, "second")
	r.now = r.now.Add(31 * time.Second)
	if err := r.c.pin.check(testSecurityPIN); err != nil {
		t.Fatal(err)
	}
	if err := r.c.pin.check(testSecurityPIN); err != nil {
		t.Fatalf("the right PIN did not end the slowing: %v", err)
	}
	if len(r.notices) != 1 {
		t.Fatalf("%d notices, want one", len(r.notices))
	}
}

func TestSecurityPIN_ALaterBurstIsToldToo(t *testing.T) {
	r := newSecurityRig(t)
	for burst := 1; burst <= 2; burst++ {
		for range 5 {
			wantRefusal(t, r.c.pin.check("000000"), 403, "PIN")
		}
		if len(r.notices) != burst {
			t.Fatalf("%d notices after burst %d", len(r.notices), burst)
		}
		r.now = r.now.Add(24 * time.Hour)
	}
}

// A save landing after the old login was read must not leave Helmcentral on the
// recorder it was moved away from.
func TestSecurity_AReplacedLoginIsNotListenedTo(t *testing.T) {
	r := newSecurityRig(t)
	asked := false
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { asked = true }))
	defer old.Close()
	if err := r.c.listenOnce(context.Background(), recorderConfig{Address: old.URL, User: "cam", Password: "pw"}); err != nil {
		t.Errorf("%v", err)
	}
	if asked {
		t.Error("the old recorder was listened to")
	}
}

func TestSecurityPIN_GuessesAtOnceShareTheLimit(t *testing.T) {
	r := newSecurityRig(t)
	var mu sync.Mutex
	tried := 0
	var wg sync.WaitGroup
	for range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var refused *securityRefusal
			if err := r.c.pin.check("999999"); errors.As(err, &refused) && refused.Status == 403 {
				mu.Lock()
				tried++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if tried != 5 {
		t.Fatalf("%d guesses were tried, want 5", tried)
	}
}

func TestSecurityPIN_SetChangeAndReset(t *testing.T) {
	r := newSecurityRig(t)
	wantRefusal(t, r.c.pin.set("", "135791"), 403, "PIN")
	for _, bad := range []string{"12345", "abcdef", "1234567890123", "12 456"} {
		wantRefusal(t, r.c.pin.set(testSecurityPIN, bad), 400, "digits")
	}
	if err := r.c.pin.set(testSecurityPIN, "135791"); err != nil {
		t.Fatal(err)
	}
	if err := r.c.pin.check(testSecurityPIN); err == nil {
		t.Error("the old PIN still works")
	}
	hash, _, _ := r.secrets.Get(securityPINSecret)
	if strings.Contains(hash, "135791") || !strings.HasPrefix(hash, "$2") {
		t.Errorf("stored as %q", hash)
	}
	for _, key := range []string{securityPINSecret, securityPasswordSecret} {
		if isKnownSecretKey(key) {
			t.Errorf("the secrets page can write %s", key)
		}
	}
	if err := r.c.pin.reset(); err != nil {
		t.Fatal(err)
	}
	if err := r.c.pin.set("", "222222"); err != nil {
		t.Fatalf("after a reset: %v", err)
	}
}
