package main

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

// Twenty messages kept for a channel that is switched off once filled every
// batch, so nothing newer was retried on any channel until they expired.
func TestDrain_MessagesForASwitchedOffChannelDoNotBlockTheOthers(t *testing.T) {
	store := newTestAlarmLog(t)
	payload, _ := json.Marshal(notificationMessage{Kind: alarmEventRaised, RuleID: "r", Label: "Bilge", State: alarmStateAlarm})
	for i := range 20 {
		if err := store.Enqueue(transportSMTP, fmt.Sprintf("old-%d", i), payload, alarmNow); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Enqueue(transportNtfy, "new", payload, alarmNow); err != nil {
		t.Fatal(err)
	}
	ntfy := &stubTransport{id: transportNtfy}
	d := &alarmDispatcher{
		transports: func() []notificationTransport { return []notificationTransport{ntfy} },
		store:      store,
		now:        func() time.Time { return alarmNow.Add(time.Minute) },
	}
	d.drain(context.Background())
	if ntfy.count() != 1 {
		t.Fatalf("ntfy got %d messages, want the one queued for it", ntfy.count())
	}
	if n, _ := store.QueueDepth(); n != 20 {
		t.Fatalf("%d messages left, want the 20 for the switched-off channel kept", n)
	}
}

// An intruder alert is useless half an hour late, which is where the ordinary
// backoff ends up.
func TestDrain_ASecurityAlertIsRetriedAboutEveryMinute(t *testing.T) {
	for attempts := 1; attempts <= 12; attempts++ {
		if got := notifyBackoffForRule(securityRulePrefix+"camera:2", attempts); got > time.Minute {
			t.Fatalf("attempt %d waits %s, want at most a minute", attempts, got)
		}
	}
	if got := notifyBackoffForRule("bilge", 12); got != notifyMaxBackoff {
		t.Fatalf("an ordinary alarm waits %s, want %s", got, notifyMaxBackoff)
	}

	store := newTestAlarmLog(t)
	payload, _ := json.Marshal(notificationMessage{Kind: alarmEventRaised, RuleID: securityRulePrefix + "camera:2", Label: "Person Detected"})
	if err := store.Enqueue(transportNtfy, securityRulePrefix+"camera:2", payload, alarmNow); err != nil {
		t.Fatal(err)
	}
	now := alarmNow
	down := &stubTransport{id: transportNtfy, fail: true}
	d := &alarmDispatcher{
		transports: func() []notificationTransport { return []notificationTransport{down} },
		store:      store, now: func() time.Time { return now },
	}
	for range 8 {
		now = now.Add(61 * time.Second)
		d.drain(context.Background())
	}
	down.setFail(false)
	now = now.Add(61 * time.Second)
	d.drain(context.Background())
	if down.count() != 1 {
		t.Fatalf("a minute after the link returned %d alerts went out, want 1", down.count())
	}
}
