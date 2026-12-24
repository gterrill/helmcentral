package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
)

// alarmEvaluationInterval is how often rules are re-evaluated. Dwell and
// hysteresis are expressed in seconds, so anything finer buys nothing.
const alarmEvaluationInterval = 1 * time.Second

var globalAlarmEngine = newAlarmEngine()
var globalBusNotificationWatcher = newBusNotificationWatcher(globalSignalKSnapshot)

// globalBusEchoReconciler clears ghosts: notifications Helmcentral owns that
// are live on the bus but this engine is not currently holding (alarm_reconcile.go).
var globalBusEchoReconciler = newBusEchoReconciler(globalSignalKSnapshot)

// globalCollisionProfileSyncer keeps the AIS target prioritizer's active
// profile in step with navigation.state (ADR 0058). It is edge-triggered on
// that state, so the HTTP round trip happens a handful of times a day rather
// than on every tick.
var globalCollisionProfileSyncer = newCollisionProfileSyncer(globalSignalKSnapshot)

// globalEngineSilentStopper marks an engine stopped on the bus when its RPM goes
// silent, if the operator has switched that on (ADR 0292).
var globalEngineSilentStopper = newEngineSilentStopper(getEnv("SETTINGS_FILE", "../settings.yaml"))

// globalNotificationSyncer re-reads each held vessel context's notifications
// against the server's REST tree every 30s, so a notification the server has
// forgotten (a restart, a debounced clear the stream dropped, its clean()
// sweep) leaves Helmcentral's copy too instead of staying live forever
// (ADR 0086).
var globalNotificationSyncer = newNotificationSyncer(globalSignalKSnapshot)

// startAlarmEvaluator runs the rule engine against the delta-stream snapshot
// until ctx is cancelled, persisting every transition to the alarm log.
func startAlarmEvaluator(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			evaluateAlarmsOnce(now.UTC())
		}
	}
}

func evaluateAlarmsOnce(now time.Time) {
	// Deliberately no early return on an empty rule set: evaluate is also what
	// drops statuses for rules that have been deleted or disabled, so skipping
	// it would leave the last deleted rule's alarm stuck active forever.
	// Stored rules plus the ones derived from gauge zones (ADR 0050) and tank
	// levels (ADR 0214), so a red band on a gauge is the alarm rather than
	// merely looking like one.
	rules := append(listAlarmRules(), derivedAlarmRules()...)

	// Re-wired each tick for the same reason globalBusNotificationWatcher's
	// snapshot is re-read below: production never reassigns
	// globalSignalKSnapshot, so this is a no-op there, but tests substitute
	// both the snapshot and globalAlarmEngine itself per case, and a stale
	// closure would resolve units against whichever snapshot existed when it
	// was created rather than the one the test just installed.
	globalAlarmEngine.unitFor = func(path string) string { return alarmUnitForPath(globalSignalKSnapshot, path) }

	// derivedAwareAlarmReader rather than snapshotAlarmReader, so a rule can
	// name a helmcentral.* path. Reading through the snapshot alone made those
	// rules permanently absent, and so permanently silent (ADR 0070).
	events := globalAlarmEngine.evaluate(rules, tankLevelAlarmReader(derivedAwareAlarmReader(globalSignalKSnapshot)), now)
	for _, event := range events {
		recordAlarmEvent(event, now)
	}

	// Runs after evaluate and before globalBusNotificationWatcher.check so a
	// correction the sync makes to the snapshot is visible to the watcher on
	// this very tick -- a notification the server has forgotten leaves the
	// bus alarm list within one tick of the correction, rather than sitting
	// stale for the rest of the sync interval (ADR 0086).
	globalNotificationSyncer.snapshot = globalSignalKSnapshot
	globalNotificationSyncer.check(now)

	// Re-read each tick, the same reason startStreamWatchdog re-reads its
	// silence threshold: production never reassigns globalSignalKSnapshot, so
	// this is a no-op there, but tests substitute it per case and the watcher
	// must never be left watching a stale snapshot object.
	globalBusNotificationWatcher.snapshot = globalSignalKSnapshot
	for _, event := range globalBusNotificationWatcher.check(now) {
		recordAlarmEvent(event, now)
	}

	globalCollisionProfileSyncer.snapshot = globalSignalKSnapshot
	for _, event := range globalCollisionProfileSyncer.check(now) {
		recordAlarmEvent(event, now)
	}

	// Off unless the operator turned it on; runs on its own goroutine because a
	// publish waits on the SignalK server (ADR 0292).
	globalEngineSilentStopper.tick(now)

	// The hot water heater: does nothing until the operator chooses its relay
	// in Roles. Its writes go out on their own goroutine (ADR 0307).
	for _, event := range globalHotWater.tick(now) {
		recordAlarmEvent(event, now)
	}

	for _, event := range globalSecurity.tick(now) {
		recordAlarmEvent(event, now)
	}

	// Clears any owned notification left live on the bus with nothing behind
	// it in this engine — a ghost. Re-reads the snapshot each tick for the
	// same reason globalBusNotificationWatcher does above.
	globalBusEchoReconciler.snapshot = globalSignalKSnapshot
	liveEnginePaths := liveAlarmPaths()
	globalBusEchoReconciler.check(now, helmcentralOwnershipPredicateFor(rules), liveEnginePaths)
}

func recordAlarmEvent(event alarmEvent, now time.Time) {
	// Edge-triggered logging, the idiom gnss_validation.go uses: log the
	// transition, never the steady state, so a live alarm does not flood.
	log.Printf("alarm %s: %s [%s] %s", event.Kind, event.Rule.Label, event.Status.State, event.Status.Message)

	source := event.Source
	if source == "" {
		source = alarmSourceRule
	}

	switch event.Kind {
	case alarmEventRaised:
		_, err := globalAlarmLogStore.RecordRaised(alarmLogEntry{
			RuleID:       event.Rule.ID,
			Source:       source,
			Label:        event.Rule.Label,
			Path:         event.Rule.Path,
			State:        event.Status.State,
			Message:      event.Status.Message,
			ValueAtRaise: event.Status.Value,
			RaisedAt:     now,
			UnderWay:     boatUnderWayNow(),
		})
		if err != nil {
			log.Printf("alarm log: %v", err)
		}
	case alarmEventChanged:
		escalated := alarmStateRank[event.Status.State] > alarmStateRank[event.Rule.State]
		if err := globalAlarmLogStore.RecordStateChange(event.Rule.ID, event.Status.State, event.Status.Message, escalated); err != nil {
			log.Printf("alarm log: %v", err)
		}
	case alarmEventCleared:
		if isSecurityRule(event.Rule.ID) && !event.Status.AckedAt.IsZero() {
			// Acknowledging a security alarm is what ends it, so both arrive here.
			if err := globalAlarmLogStore.MarkAcknowledged(event.Rule.ID, event.Status.AckedAt); err != nil {
				log.Printf("alarm log: %v", err)
			}
		}
		if err := globalAlarmLogStore.MarkCleared(event.Rule.ID, now); err != nil {
			log.Printf("alarm log: %v", err)
		}
	}

	// Handed to the dispatcher's own queue and worker (alarm_dispatch.go)
	// rather than dispatched inline: dispatch's transports run serially under
	// a 15s context, and a burst of transitions on a half-open uplink used to
	// freeze this function's caller -- the alarm evaluator tick, the anchor-
	// drag watcher and the stream watchdog all call recordAlarmEvent directly
	// -- for as long as delivery took. The vessel name is still resolved here,
	// at record time, so a later change to it never rewrites history for an
	// event already queued.
	if globalAlarmDispatcher != nil {
		globalAlarmDispatcher.enqueue(event, vesselNameForNotifications())
	}
	// After the alarm's own notification is queued, so a review can only ever
	// follow it (ADR 0237).
	if globalAlarmReviewer != nil {
		globalAlarmReviewer.onRaise(event, now)
	}
}

// boatUnderWayNow is what an alarm log row is stamped with when the alarm is
// raised (ADR 0255). An anchor watch set means at anchor, whatever the state
// says. Otherwise the answer is SignalK's navigation.state, which
// signalk-autostate keeps: motoring or sailing is under way, any other state
// is not. It is nil, never a guess, when there is no state, or when the stream
// is down and the held state may be hours old.
func boatUnderWayNow() *bool {
	var underWay bool
	if anchorWatchActive() {
		return &underWay
	}
	if connected, _ := globalSignalKSnapshot.status(); !connected {
		return nil
	}
	state := vesselNavigationState(globalSignalKSnapshot)
	if state == "" {
		return nil
	}
	underWay = isMotoring(state) || isSailing(state)
	return &underWay
}

// vesselNameForNotifications labels off-boat notifications, which is the whole
// difference between "ALARM: Bilge" and knowing which boat sent it.
func vesselNameForNotifications() string {
	return fetchSignalKSelfName()
}

// alarmProducer is a controller that holds its own alarms outside the engine:
// the standing ones, and the notification paths it publishes.
type alarmProducer interface {
	active() []alarmStatus
	ownedPaths() []string
}

// alarmProducers lists them: the hot water heater, the pumps and the security
// alarm. It reads the
// globals each time, so a controller swapped in by a test is the one asked.
func alarmProducers() []alarmProducer {
	return []alarmProducer{globalHotWater, globalPumps, globalSecurity}
}

// activeAlarms merges rule-driven alarms with notifications raised by anything
// else on the SignalK bus, worst severity first.
func activeAlarms() []alarmStatus {
	// Always a list, never null: the UI iterates this without a nil guard.
	combined := make([]alarmStatus, 0)
	combined = append(combined, withTankAlarmBodies(globalAlarmEngine.active())...)
	// Helmcentral's own collision profile alarm lives in its syncer, not in the
	// engine, and the bus copy is dropped as owned, so it is added here.
	combined = append(combined, globalCollisionProfileSyncer.active()...)
	for _, p := range alarmProducers() {
		combined = append(combined, p.active()...)
	}
	combined = append(combined, attachLoggedOccurrenceTimes(signalKNotifications(globalSignalKSnapshot, helmcentralOwnershipPredicate(), time.Now().UTC()))...)

	// The clock is read here rather than threaded through as a parameter
	// because activeAlarms has no caller-supplied now to thread it from:
	// buildAlarmsPayload is handed to the SSE stream as a bare function value
	// (vessel_state_stream.go's telemetryEmitters, build func() map[string]any),
	// and widening that signature would ripple through worstAlarmState,
	// alarmsHandler, startHeartbeat and five test call sites to serve this one.
	// alarmActionHandler and buildAutopilotPayload (autopilot.go) already read
	// time.Now() at their own call site rather than accepting it from above,
	// so this matches the existing pattern rather than inventing a new one.
	combined = append(combined, signalKCollisionNotifications(globalSignalKSnapshot, time.Now().UTC())...)
	combined = withLiveSensorEvidence(combined, time.Now().UTC())
	combined = withAlarmReviews(combined)
	combined = withLiveAlarmItems(combined)

	sort.Slice(combined, func(i, j int) bool {
		if alarmStateRank[combined[i].State] != alarmStateRank[combined[j].State] {
			return alarmStateRank[combined[i].State] > alarmStateRank[combined[j].State]
		}
		// Every collision alarm shares one path, so path alone leaves two
		// targets in an order sort.Slice is free to shuffle between polls.
		// The rule id carries the vessel and is unique by construction.
		if combined[i].Path != combined[j].Path {
			return combined[i].Path < combined[j].Path
		}
		return combined[i].RuleID < combined[j].RuleID
	})
	return combined
}

// attachLoggedOccurrenceTimes fills in raised_at, and acked_at when present,
// for bus notifications from the alarm log's open occurrence.
//
// signalKNotifications stays a pure read of the snapshot tree -- no log store,
// no global state -- so this lives here instead: the bus itself carries no
// raised time worth reading (SignalK rewrites a notification's own timestamp
// to the moment it is acknowledged), but the log row the bus watcher wrote at
// the dwell boundary (alarm_bus_watch.go) still has it.
func attachLoggedOccurrenceTimes(statuses []alarmStatus) []alarmStatus {
	for i := range statuses {
		entry, ok, err := globalAlarmLogStore.OpenOccurrence(statuses[i].RuleID)
		if err != nil {
			log.Printf("alarm log: %v", err)
			continue
		}
		if !ok {
			continue
		}
		statuses[i].RaisedAt = entry.RaisedAt
		// The server's own stamp (SignalK 2.31+) is when it was acknowledged,
		// wherever that happened; the log row only knows when we noticed. An
		// alarm that worsened after its acknowledgement is active again, and
		// the log's old acknowledgement no longer applies to it.
		if entry.AckedAt != nil && statuses[i].AckedAt.IsZero() && statuses[i].Phase == alarmPhaseAcknowledged {
			statuses[i].AckedAt = *entry.AckedAt
		}
	}
	return statuses
}

func worstAlarmState() string {
	return worstAlarmStateOf(activeAlarms())
}

// worstAlarmStateOf is worstAlarmState over a slice a caller already built,
// so a caller that needs both the list and the worst severity --
// buildAlarmsPayload, startHeartbeat -- calls activeAlarms() exactly once
// instead of twice (backend-perf-audit.md Tier 1 #2: activeAlarms merges
// rule alarms with bus notifications and collision warnings, each of which
// touches the snapshot, so calling it twice paid for that merge twice).
func worstAlarmStateOf(alarms []alarmStatus) string {
	worst := alarmStateNormal
	for _, status := range alarms {
		if alarmStateRank[status.State] > alarmStateRank[worst] {
			worst = status.State
		}
	}
	return worst
}

// ── HTTP ──────────────────────────────────────────────────────────────────────

func listAlarmRulesHandler(c echo.Context) error {
	// Derived rules are listed alongside stored ones so the drawer can show
	// what is actually being evaluated, flagged so it can render them
	// read-only and point back at the gauge that owns the threshold.
	rules := listAlarmRules()
	refs, err := listEquipmentRefs()
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	out := make([]map[string]any, 0, len(rules))
	for _, rule := range rules {
		payload := alarmRulePayload(rule, false)
		payload["needs_item"] = alarmRuleNeedsItem(rule, refs)
		out = append(out, payload)
	}
	for _, rule := range listedDerivedAlarmRules() {
		out = append(out, alarmRulePayload(rule, true))
	}
	return c.JSON(http.StatusOK, map[string]any{"rules": out})
}

// alarmRulePayload marshals a rule with the `derived` flag the frontend keys
// its read-only treatment off.
func alarmRulePayload(rule alarmRule, derived bool) map[string]any {
	encoded, err := json.Marshal(rule)
	if err != nil {
		return map[string]any{"id": rule.ID, "derived": derived}
	}
	var out map[string]any
	if err := json.Unmarshal(encoded, &out); err != nil {
		return map[string]any{"id": rule.ID, "derived": derived}
	}
	out["derived"] = derived
	return out
}

// A derived rule has no stored counterpart, so editing one by id would either
// 404 or create a shadow rule that the derivation immediately duplicates. The
// threshold lives on the gauge; that is where it is changed.
func rejectDerivedAlarmRuleID(c echo.Context) error {
	if isTankDerivedAlarmRuleID(c.Param("id")) {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "this alarm comes from a tank's levels; change them on the tank's equipment page, or in Settings under Alarms",
		})
	}
	if isQuietItemAlarmRuleID(c.Param("id")) {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": quietItemSourcesReason})
	}
	if isZoneDerivedAlarmRuleID(c.Param("id")) {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "this alarm comes from a gauge zone; edit the zone on the gauge instead",
		})
	}
	return nil
}

// bindAlarmRule reads a rule from a request body. A rule names what it
// watches (item_id, role or the vessel, with a reading); the body may not carry
// a path or a path_role, which would be stored as the rule's own.
func bindAlarmRule(c echo.Context) (alarmRule, error) {
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(c.Request().Body).Decode(&raw); err != nil {
		return alarmRule{}, errors.New("invalid request payload")
	}
	for _, key := range []string{"path", "path_role"} {
		if _, has := raw[key]; has {
			return alarmRule{}, fmt.Errorf("an alarm rule takes no %s: say what it watches with item_id, role or the vessel, and a reading", key)
		}
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return alarmRule{}, errors.New("invalid request payload")
	}
	var rule alarmRule
	if err := json.Unmarshal(encoded, &rule); err != nil {
		return alarmRule{}, errors.New("invalid request payload")
	}
	return rule, nil
}

func createAlarmRuleHandler(c echo.Context) error {
	rule, err := bindAlarmRule(c)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": err.Error()})
	}

	created, err := createAlarmRule(rule)
	if err != nil {
		return c.JSON(alarmRuleWriteStatus(err, http.StatusBadRequest), map[string]string{"error": err.Error()})
	}
	return c.JSON(http.StatusCreated, created)
}

func updateAlarmRuleHandler(c echo.Context) error {
	if err := rejectDerivedAlarmRuleID(c); err != nil {
		return err
	}
	rule, err := bindAlarmRule(c)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": err.Error()})
	}

	updated, err := updateAlarmRule(c.Param("id"), rule)
	if err != nil {
		return c.JSON(alarmRuleWriteStatus(err, http.StatusBadRequest), map[string]string{"error": err.Error()})
	}
	return c.JSON(http.StatusOK, updated)
}

func deleteAlarmRuleHandler(c echo.Context) error {
	if err := rejectDerivedAlarmRuleID(c); err != nil {
		return err
	}
	if err := deleteAlarmRule(c.Param("id")); err != nil {
		return c.JSON(alarmRuleWriteStatus(err, http.StatusNotFound), map[string]string{"error": err.Error()})
	}
	return c.NoContent(http.StatusNoContent)
}

// buildAlarmsPayload is shared by the REST handler and the SSE stream so the
// two shapes cannot drift apart.
//
// One activeAlarms() call, not one for "alarms" and a second inside
// worstAlarmState for "worst" -- each call re-merges rule alarms with bus
// notifications and collision warnings from the snapshot, so calling it
// twice paid for that merge twice on every build (backend-perf-audit.md
// Tier 1 #2).
func buildAlarmsPayload() map[string]any {
	alarms := activeAlarms()
	return map[string]any{
		"alarms": alarms,
		"worst":  worstAlarmStateOf(alarms),
		// The mode travels with the alarms, so every screen shows it at once.
		"security": globalSecurity.view(),
	}
}

func alarmsHandler(c echo.Context) error {
	return c.JSON(http.StatusOK, buildAlarmsPayload())
}

func acknowledgeAlarmHandler(c echo.Context) error {
	return alarmActionHandler(c, notificationActionAcknowledge)
}

// silenceAlarmHandler stops an alarm sounding without acknowledging it. SignalK
// draws that distinction and Helmcentral's own engine does not, so this action
// exists only for notifications on the bus.
func silenceAlarmHandler(c echo.Context) error {
	return alarmActionHandler(c, notificationActionSilence)
}

func alarmActionHandler(c echo.Context, action string) error {
	// Echo prefers URL.RawPath, so a param arrives still percent-encoded. Rule
	// ids are UUIDs and never notice, but a bus-sourced id carries the
	// "notifications:" namespace colon the browser encodes as %3A — left
	// escaped it matches no prefix and no rule, and answers 409 for every
	// alarm on the bus.
	ruleID, err := url.PathUnescape(c.Param("id"))
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "malformed alarm id"})
	}
	if isSecurityRule(ruleID) {
		return securityAlarmAction(c, ruleID, action)
	}
	now := time.Now().UTC()

	// A bus-sourced notification is never in the engine's status map — it is
	// rebuilt from the SignalK tree on every poll — so the action goes to the
	// SignalK Notifications API, where it survives and where every other
	// consumer sees it.
	if path, busSourced := notificationRuleIDPath(ruleID); busSourced {
		status, err := actOnSignalKNotification(globalSignalKSnapshot, path, action, now, postSignalKNotificationAction)
		if err != nil {
			// A refusal is a 409 the operator can act on; a failed call is an
			// upstream fault and must not be dressed up as one.
			code := http.StatusBadGateway
			if errors.Is(err, errNotificationNotLive) || errors.Is(err, errNotificationEmergency) || errors.Is(err, errNotificationNotAllowed) {
				code = http.StatusConflict
			} else {
				// An upstream fault (not a refusal) means Helmcentral's copy and
				// the server may already disagree -- the "Alarm not found!"
				// shape ADR 0086 documents. Forcing the next tick to re-read the
				// server means the stale card leaves the list within a second
				// rather than sitting for up to the rest of the sync interval.
				// The error below is still returned unchanged; this never masks it.
				globalNotificationSyncer.invalidate()
			}
			return c.JSON(code, map[string]string{"error": err.Error()})
		}

		if action == notificationActionAcknowledge {
			if err := globalAlarmLogStore.MarkAcknowledged(ruleID, now); err != nil {
				log.Printf("alarm log: %v", err)
			}
		}
		return c.JSON(http.StatusOK, status)
	}

	if action == notificationActionSilence {
		// The engine has one action. Silencing a rule alarm without
		// acknowledging it is not a thing it can express, and pretending
		// otherwise would report a silence that never happened.
		return c.JSON(http.StatusConflict, map[string]string{
			"error": "a rule-driven alarm can only be acknowledged, not silenced",
		})
	}

	if !globalAlarmEngine.acknowledge(ruleID, now) {
		// Either there is nothing live to acknowledge, or it is an emergency,
		// which SignalK says cannot be silenced.
		return c.JSON(http.StatusConflict, map[string]string{
			"error": "alarm is not acknowledgeable",
		})
	}

	if err := globalAlarmLogStore.MarkAcknowledged(ruleID, now); err != nil {
		log.Printf("alarm log: %v", err)
	}
	return c.JSON(http.StatusOK, globalAlarmEngine.statusFor(ruleID))
}

func alarmLogHandler(c echo.Context) error {
	entries, err := globalAlarmLogStore.Recent(100)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	if entries == nil {
		entries = []alarmLogEntry{}
	}
	return c.JSON(http.StatusOK, map[string]any{"entries": entries})
}

func getAlarmTransportsHandler(c echo.Context) error {
	return c.JSON(http.StatusOK, getAlarmTransports())
}

func setAlarmTransportsHandler(c echo.Context) error {
	var req struct {
		alarmTransportConfig
		SecurityPIN string `json:"security_pin"`
	}
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid request payload"})
	}
	// Security alerts go out by ntfy alone, so changing it could silence them.
	if req.Ntfy != getAlarmTransports().Ntfy {
		if err := globalSecurity.checkPINIfSet(req.SecurityPIN); err != nil {
			return securityError(c, err)
		}
	}

	saved, err := setAlarmTransports(req.alarmTransportConfig)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": err.Error()})
	}
	return c.JSON(http.StatusOK, saved)
}

// testAlarmTransportsHandler sends a probe through every enabled transport.
// Discovering at 3am that the ntfy topic was mistyped is the failure this
// exists to prevent.
func testAlarmTransportsHandler(c echo.Context) error {
	transports := buildTransports(getAlarmTransports())
	if len(transports) == 0 {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "no transports are enabled"})
	}

	msg := notificationMessage{
		Kind:    alarmEventRaised,
		Label:   "Helmcentral test notification",
		Path:    "notifications.helmcentral.test",
		State:   alarmStateAlert,
		Message: "If you can read this, alarm notifications are working.",
		Vessel:  vesselNameForNotifications(),
		At:      time.Now().UTC(),
	}

	ctx, cancel := context.WithTimeout(c.Request().Context(), 20*time.Second)
	defer cancel()

	// E-3: err.Error() used to go straight into the JSON response -- the
	// upstream status code, or the raw connect error (host/port, "connection
	// refused" vs. a real answer). Combined with the webhook URL allowing
	// RFC1918 destinations (alarm_transports.go's validateWebhookURL), that
	// turned this endpoint into a scanner an attacker could point at the
	// compose network and read the result of directly. The detail still has
	// to go somewhere an operator troubleshooting a misconfigured transport
	// can find it -- dropping it entirely would be exactly the masking
	// fallback AGENTS.md's fallback policy forbids -- so it goes to the log
	// (visible via /api/logs, the same place every other alarm-transport
	// failure in this file already logs to) instead of the HTTP response.
	results := map[string]string{}
	for _, transport := range transports {
		if err := transport.Send(ctx, msg); err != nil {
			log.Printf("alarm transport test %s: %v", transport.ID(), err)
			results[transport.ID()] = "failed: see /api/logs"
			continue
		}
		results[transport.ID()] = "ok"
	}
	return c.JSON(http.StatusOK, map[string]any{"results": results})
}

// alarmRoutes returns the /api routes for the alarm list, log, rules and ignored sensors.
// Each row carries its own auth tier (docs/adr/0177).
func alarmRoutes() []apiRoute {
	return []apiRoute{
		{http.MethodGet, "/api/alarms", tierRead, alarmsHandler},
		{http.MethodGet, "/api/alarms/log", tierRead, alarmLogHandler},
		{http.MethodGet, "/api/alarm-rules", tierRead, listAlarmRulesHandler},
		{http.MethodGet, "/api/alarm-rules/holders", tierRead, alarmRuleHoldersHandler},

		// The per-kind tank levels in Settings (tank_alarms.go).
		{http.MethodGet, "/api/alarms/tank-levels", tierRead, getTankAlarmDefaultsHandler},
		{http.MethodPut, "/api/alarms/tank-levels", tierWrite, setTankAlarmDefaultsHandler},

		// The frozen/impossible/silent-source alarm card's own "Ignore this
		// sensor" action (alarm_ignored_sensors.go) -- not a settings list.
		{http.MethodGet, "/api/alarms/ignored-sensors", tierRead, listIgnoredSensorsHandler},
		{http.MethodPost, "/api/alarms/:id/acknowledge", tierWrite, acknowledgeAlarmHandler},
		{http.MethodPost, "/api/alarms/:id/silence", tierWrite, silenceAlarmHandler},
		{http.MethodPost, "/api/alarm-rules", tierWrite, createAlarmRuleHandler},
		{http.MethodPut, "/api/alarm-rules/:id", tierWrite, updateAlarmRuleHandler},
		{http.MethodDelete, "/api/alarm-rules/:id", tierWrite, deleteAlarmRuleHandler},
		{http.MethodPost, "/api/alarms/ignored-sensors", tierWrite, ignoreSensorHandler},
		{http.MethodPut, "/api/alarms/ignored-sensors", tierWrite, setIgnoredSensorsHandler},
		{http.MethodDelete, "/api/alarms/ignored-sensors/:identifier", tierWrite, unignoreSensorHandler},

		// The network alarm card's "Stop showing" action and its Restore in
		// Settings (alarm_ignored_alarms.go).
		{http.MethodGet, "/api/alarms/ignored-alarms", tierRead, listIgnoredAlarmsHandler},
		{http.MethodPost, "/api/alarms/ignored-alarms", tierWrite, ignoreAlarmHandler},
		{http.MethodDelete, "/api/alarms/ignored-alarms/:kind", tierWrite, unignoreAlarmHandler},
	}
}

// alarmTransportRoutes returns the /api routes for alarm notification transports and Web Push subscriptions.
// Each row carries its own auth tier (docs/adr/0177).
func alarmTransportRoutes() []apiRoute {
	return []apiRoute{
		{http.MethodGet, "/api/alarm-transports", tierAdmin, getAlarmTransportsHandler},
		{http.MethodPost, "/api/alarm-transports", tierAdmin, setAlarmTransportsHandler},
		{http.MethodPost, "/api/alarm-transports/test", tierAdmin, testAlarmTransportsHandler},
		{http.MethodGet, "/api/alarm-transports/webpush/key", tierAdmin, webPushKeyHandler},
		{http.MethodPost, "/api/alarm-transports/webpush/subscribe", tierAdmin, subscribeWebPushHandler},
		{http.MethodPost, "/api/alarm-transports/webpush/unsubscribe", tierAdmin, unsubscribeWebPushHandler},
		{http.MethodGet, "/api/alarm-transports/webpush/subscriptions", tierAdmin, listWebPushSubscriptionsHandler},
		{http.MethodDelete, "/api/alarm-transports/webpush/subscriptions/:id", tierAdmin, deleteWebPushSubscriptionHandler},
	}
}

// liveAlarmPaths is the path of every alarm Helmcentral itself holds live: the
// engine's, and the collision profile refusal its syncer holds. The bus echo
// reconciler clears any owned notification not in this set as a ghost.
func liveAlarmPaths() map[string]bool {
	paths := map[string]bool{}
	// The reconciler compares bare paths, so strip the notifications prefix
	// the syncers' own paths carry.
	for _, status := range globalAlarmEngine.active() {
		paths[strings.TrimPrefix(status.Path, notificationsRoot+".")] = true
	}
	for _, status := range globalCollisionProfileSyncer.active() {
		paths[strings.TrimPrefix(status.Path, notificationsRoot+".")] = true
	}
	for _, p := range alarmProducers() {
		for _, status := range p.active() {
			paths[strings.TrimPrefix(status.Path, notificationsRoot+".")] = true
		}
	}
	return paths
}

// withAlarmItems fills in what each alarm's item is called and the one larger
// item it is part of (ADR 0314), so the card can say where the alarm is. One
// level only: the parent's own parent is never named. The Vessel is a valid
// parent. An alarm whose item is not among refs loses its item id, so the
// card never names an item the store does not hold.
func withAlarmItems(alarms []alarmStatus, refs []equipmentRef) []alarmStatus {
	byID := make(map[string]equipmentRef, len(refs))
	for _, ref := range refs {
		byID[ref.ID] = ref
	}
	for i := range alarms {
		if alarms[i].ItemID == "" {
			continue
		}
		item, ok := byID[alarms[i].ItemID]
		if !ok {
			alarms[i].ItemID = ""
			continue
		}
		alarms[i].ItemName = item.Name
		if parent, ok := byID[item.PartOf]; ok && item.PartOf != "" {
			alarms[i].PartOf, alarms[i].PartOfName = parent.ID, parent.Name
		}
	}
	return alarms
}

// withLiveAlarmItems is withAlarmItems on the items as they stand now. An
// unreadable store is logged once and the alarms list with no item fields:
// the alarm itself is never held back for want of a name.
func withLiveAlarmItems(alarms []alarmStatus) []alarmStatus {
	hasItem := false
	for _, a := range alarms {
		if a.ItemID != "" {
			hasItem = true
			break
		}
	}
	if !hasItem {
		return alarms
	}
	refs, err := listEquipmentRefs()
	noteVesselRead("alarm items", err, "alarm items: could not read the equipment items, alarms show no item: %v")
	if err != nil {
		refs = nil
	}
	return withAlarmItems(alarms, refs)
}
