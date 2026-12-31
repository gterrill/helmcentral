package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// propose_changes (ADR 0146): the tool validates operations with
// the Maintenance handlers' own validators, renders operator-words summaries,
// snapshots the rules it will touch, and writes nothing.

func proposeDeps(t *testing.T) (assistantToolDeps, *documentStore) {
	t.Helper()
	deps, store := maintenanceToolDeps(t)
	withGlobalSnapshot(t, snapshotWithSelfValues(map[string]any{}))
	return deps, store
}

func runPropose(t *testing.T, deps assistantToolDeps, args string) assistantProposal {
	t.Helper()
	raw, _, err := deps.execute(context.Background(), "propose_changes", json.RawMessage(args))
	if err != nil {
		t.Fatalf("propose_changes: %v", err)
	}
	var result assistantProposeResult
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		t.Fatalf("unmarshal: %v (%s)", err, raw)
	}
	return result.Proposal
}

// opsArgs is the propose_changes argument for a list of operations built in Go.
func opsArgs(ops ...changeOp) string {
	b, err := json.Marshal(assistantProposeArgs{Operations: ops})
	if err != nil {
		panic(err)
	}
	return string(b)
}

func proposeError(t *testing.T, deps assistantToolDeps, args string) string {
	t.Helper()
	_, _, err := deps.execute(context.Background(), "propose_changes", json.RawMessage(args))
	if err == nil {
		t.Fatalf("expected propose_changes to fail for %s", args)
	}
	return err.Error()
}

type maintenanceRowCounts struct{ rules, entries int }

func countMaintenanceRows(t *testing.T, store *documentStore) maintenanceRowCounts {
	t.Helper()
	rules, err := store.ListMaintenanceRuleRows(maintenanceRuleFilter{IncludeStored: true})
	if err != nil {
		t.Fatalf("ListMaintenanceRules: %v", err)
	}
	entries, err := store.ListMaintenanceLogEntries(maintenanceLogFilter{})
	if err != nil {
		t.Fatalf("ListMaintenanceLogEntries: %v", err)
	}
	return maintenanceRowCounts{len(rules), len(entries)}
}

// ── validators match the HTTP handlers (shared table cases) ─────────────

func fptr(v float64) *float64 { return &v }
func iptr(v int) *int         { return &v }

// ruleValidationCases feeds both the create handler and create_rule: the
// operator's forms and Mate's proposals are refused for the same reasons, and
// name the same field.
var ruleValidationCases = []struct {
	name           string
	withEquipment  bool
	description    string
	intervalHours  *float64
	intervalMonths *int
	dueSoonHours   *float64
	dueSoonMonths  *int
	fixedDueDate   string
	wantField      string
}{
	{"blank description", true, " ", nil, iptr(12), nil, nil, "", "description"},
	{"zero interval hours", true, "Oil", fptr(0), nil, nil, nil, "", "interval_hours"},
	{"interval hours without an item", false, "Oil", fptr(250), nil, nil, nil, "", "interval_hours"},
	{"zero interval months", true, "Oil", nil, iptr(0), nil, nil, "", "interval_months"},
	{"negative due-soon hours", true, "Oil", fptr(250), nil, fptr(-1), nil, "", "due_soon_hours"},
	{"negative due-soon months", true, "Oil", nil, iptr(12), nil, iptr(-1), "", "due_soon_months"},
	{"malformed fixed date", true, "Oil", nil, nil, nil, nil, "3 March", "fixed_due_date"},
	{"no interval at all", true, "Oil", nil, nil, nil, nil, "", "interval_hours"},
}

func TestRuleValidation_HandlerAndProposalRefuseTheSameCases(t *testing.T) {
	deps, store := proposeDeps(t)
	item := mustToolEquipment(t, store, equipmentItem{Name: "Generator", System: "electrical"})

	for _, tc := range ruleValidationCases {
		t.Run(tc.name, func(t *testing.T) {
			var equipmentID *string
			if tc.withEquipment {
				equipmentID = &item.ID
			}
			body, err := json.Marshal(maintenanceRuleRequest{
				EquipmentID: equipmentID, Description: tc.description, IntervalHours: tc.intervalHours,
				IntervalMonths: tc.intervalMonths, DueSoonHours: tc.dueSoonHours, DueSoonMonths: tc.dueSoonMonths,
				FixedDueDate: tc.fixedDueDate,
			})
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			c, rec := newDocumentEchoContext(http.MethodPost, "/api/inventory/maintenance/rules", string(body), "")
			if err := createMaintenanceRuleHandler(c); err != nil {
				t.Fatalf("createMaintenanceRuleHandler: %v", err)
			}
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("handler: expected 400, got %d: %s", rec.Code, rec.Body.String())
			}
			var resp map[string]string
			_ = json.Unmarshal(rec.Body.Bytes(), &resp)
			if resp["field"] != tc.wantField {
				t.Fatalf("handler: expected field %q, got %v", tc.wantField, resp)
			}

			fields := map[string]any{"description": tc.description}
			if tc.intervalHours != nil {
				fields["interval_hours"] = *tc.intervalHours
			}
			if tc.intervalMonths != nil {
				fields["interval_months"] = *tc.intervalMonths
			}
			if tc.dueSoonHours != nil {
				fields["due_soon_hours"] = *tc.dueSoonHours
			}
			if tc.dueSoonMonths != nil {
				fields["due_soon_months"] = *tc.dueSoonMonths
			}
			if tc.fixedDueDate != "" {
				fields["fixed_due_date"] = tc.fixedDueDate
			}
			if tc.withEquipment {
				fields["equipment_id"] = item.ID
			}
			msg := proposeError(t, deps, opsArgs(changeOp{Type: recordTypeMaintenanceRule, Action: changeCreate, Fields: fields}))
			if !strings.Contains(msg, "operations[0] (maintenance_rule create): "+tc.wantField+":") {
				t.Fatalf("proposal: expected the error to name %q, got %q", tc.wantField, msg)
			}
		})
	}
}

func TestLastDoneValidation_HandlerAndProposalRefuseTheSameCases(t *testing.T) {
	deps, store := proposeDeps(t)
	item := mustToolEquipment(t, store, equipmentItem{Name: "Generator", System: "electrical"})
	rule := mustToolRule(t, store, maintenanceRuleInput{EquipmentID: &item.ID, Description: "Oil", IntervalHours: fptr(250)})

	str := func(s string) *string { return &s }
	cases := []struct {
		name          string
		at            *string
		hours         *float64
		handlerField  string
		proposalField string
	}{
		{"nothing given", nil, nil, "last_done_at", "fields"},
		{"malformed date", str("9 Jan"), nil, "last_done_at", "last_done_at"},
		{"negative reading", nil, fptr(-5), "last_done_hours", "last_done_meter_reading"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body, _ := json.Marshal(maintenanceLastDoneRequest{LastDoneAt: tc.at, LastDoneHours: tc.hours})
			c, rec := newDocumentEchoContext(http.MethodPost, "/api/inventory/maintenance/rules/"+rule.ID+"/last-done", string(body), rule.ID)
			if err := setMaintenanceRuleLastDoneHandler(c); err != nil {
				t.Fatalf("handler: %v", err)
			}
			var resp map[string]string
			_ = json.Unmarshal(rec.Body.Bytes(), &resp)
			if rec.Code != http.StatusBadRequest || resp["field"] != tc.handlerField {
				t.Fatalf("handler: expected 400 on %q, got %d %v", tc.handlerField, rec.Code, resp)
			}

			fields := map[string]any{}
			if tc.at != nil {
				fields["last_done_at"] = *tc.at
			}
			if tc.hours != nil {
				fields["last_done_meter_reading"] = *tc.hours
			}
			msg := proposeError(t, deps, opsArgs(changeOp{Type: recordTypeMaintenanceRule, Action: changeUpdate, ID: rule.ID, Fields: fields}))
			if !strings.Contains(msg, "operations[0] (maintenance_rule update): "+tc.proposalField+":") {
				t.Fatalf("proposal: expected the error to name %q, got %q", tc.proposalField, msg)
			}
		})
	}
}

func TestCompleteValidation_HandlerAndProposalRefuseTheSameCases(t *testing.T) {
	deps, store := proposeDeps(t)
	item := mustToolEquipment(t, store, equipmentItem{Name: "Generator", System: "electrical"})
	hoursRule := mustToolRule(t, store, maintenanceRuleInput{EquipmentID: &item.ID, Description: "Oil", IntervalHours: fptr(250)})
	fixedRule := mustToolRule(t, store, maintenanceRuleInput{EquipmentID: &item.ID, Description: "Cert", FixedDueDate: "2026-12-01"})

	cases := []struct {
		name          string
		rule          maintenanceRule
		req           maintenanceLogEntryRequest
		handlerField  string
		proposalField string
	}{
		{"malformed date", hoursRule, maintenanceLogEntryRequest{PerformedAt: "yesterday", Hours: fptr(10)}, "performed_at", "performed_at"},
		{"negative reading", hoursRule, maintenanceLogEntryRequest{PerformedAt: "2026-09-01", Hours: fptr(-1)}, "hours", "meter_reading"},
		{"negative cost", hoursRule, maintenanceLogEntryRequest{PerformedAt: "2026-09-01", Hours: fptr(10), Cost: fptr(-3)}, "cost", "cost"},
		{"hours rule needs a reading", hoursRule, maintenanceLogEntryRequest{PerformedAt: "2026-09-01"}, "hours", "meter_reading"},
		{"fixed-date rule needs the next date", fixedRule, maintenanceLogEntryRequest{PerformedAt: "2026-09-01"}, "new_due_date", "new_due_date"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body, _ := json.Marshal(tc.req)
			c, rec := newDocumentEchoContext(http.MethodPost, "/api/inventory/maintenance/rules/"+tc.rule.ID+"/complete", string(body), tc.rule.ID)
			if err := completeMaintenanceRuleHandler(c); err != nil {
				t.Fatalf("handler: %v", err)
			}
			var resp map[string]string
			_ = json.Unmarshal(rec.Body.Bytes(), &resp)
			if rec.Code != http.StatusBadRequest || resp["field"] != tc.handlerField {
				t.Fatalf("handler: expected 400 on %q, got %d %v", tc.handlerField, rec.Code, resp)
			}

			fields := map[string]any{"rule_id": tc.rule.ID, "performed_at": tc.req.PerformedAt}
			if tc.req.Hours != nil {
				fields["meter_reading"] = *tc.req.Hours
			}
			if tc.req.Cost != nil {
				fields["cost"] = *tc.req.Cost
			}
			if tc.req.NewDueDate != "" {
				fields["new_due_date"] = tc.req.NewDueDate
			}
			msg := proposeError(t, deps, opsArgs(changeOp{Type: recordTypeMaintenanceLog, Action: changeCreate, Fields: fields}))
			if !strings.Contains(msg, "operations[0] (maintenance_log create): "+tc.proposalField+":") {
				t.Fatalf("proposal: expected the error to name %q, got %q", tc.proposalField, msg)
			}
		})
	}
}

// ── the tool writes nothing ─────────────────────────────────────────────

func TestProposeMaintenanceChanges_WritesNothing(t *testing.T) {
	deps, store := proposeDeps(t)
	oil := fptr(250)
	gen := mustToolEquipment(t, store, equipmentItem{Name: "Generator", System: "electrical", ProfileID: "onan", Sources: oneSource("electrical.generator.0")})
	rule := mustToolRule(t, store, maintenanceRuleInput{EquipmentID: &gen.ID, Description: "Oil and filter", IntervalHours: oil})
	before := countMaintenanceRows(t, store)
	beforeRule, _ := store.GetMaintenanceRuleRow(rule.ID)

	args := fmt.Sprintf(`{"operations":[
		{"type":"maintenance_rule","action":"create","fields":{"equipment_id":%q,"description":"Belts","interval_months":12}},
		{"type":"maintenance_rule","action":"update","id":%q,"fields":{"interval_hours":300}},
		{"type":"maintenance_rule","action":"update","id":%q,"fields":{"last_done_at":"2025-01-09","last_done_meter_reading":239}},
		{"type":"maintenance_log","action":"create","fields":{"rule_id":%q,"performed_at":"2026-09-01","meter_reading":239}},
		{"type":"maintenance_rule","action":"update","id":%q,"fields":{"acknowledged_reason":"waiting for parts"}}]}`, gen.ID, rule.ID, rule.ID, rule.ID, rule.ID)
	proposal := runPropose(t, deps, args)

	if len(proposal.Ops) != 5 || proposal.ID == "" || proposal.Status != assistantProposalPending {
		t.Fatalf("expected a pending 5-op proposal with an id, got %+v", proposal)
	}
	if after := countMaintenanceRows(t, store); after != before {
		t.Fatalf("propose must write nothing: rows %+v before, %+v after", before, after)
	}
	afterRule, _ := store.GetMaintenanceRuleRow(rule.ID)
	if !afterRule.UpdatedAt.Equal(beforeRule.UpdatedAt) || afterRule.LastDoneAt != beforeRule.LastDoneAt || afterRule.Acknowledged {
		t.Fatalf("propose must not touch the rule: before %+v, after %+v", beforeRule, afterRule)
	}
	for i, op := range proposal.Ops {
		if strings.TrimSpace(op.Description) == "" {
			t.Errorf("op %d (%s) has no description", i, op.Type+" "+op.Action)
		}
	}
}

func TestProposeMaintenanceChanges_SummariesAreInOperatorWords(t *testing.T) {
	deps, store := proposeDeps(t)
	gen := mustToolEquipment(t, store, equipmentItem{Name: "Generator", System: "electrical"})
	rule := mustToolRule(t, store, maintenanceRuleInput{EquipmentID: &gen.ID, Description: "Oil and filter", IntervalHours: fptr(250)})

	proposal := runPropose(t, deps, fmt.Sprintf(`{"operations":[
		{"type":"maintenance_rule","action":"create","fields":{"equipment_id":%q,"description":"Belts","interval_hours":250,"interval_months":12,"last_done_at":"2025-01-09","last_done_meter_reading":239}},
		{"type":"maintenance_rule","action":"create","fields":{"description":"Registration renewal","interval_months":12}},
		{"type":"maintenance_rule","action":"update","id":%q,"fields":{"last_done_at":"2025-01-09","last_done_meter_reading":239}},
		{"type":"maintenance_rule","action":"update","id":%q,"fields":{"acknowledged_reason":"waiting for parts"}}]}`, gen.ID, rule.ID, rule.ID))

	want := []string{
		"Add Generator · Belts: every 250 h or 12 mo, last done 9 Jan 2025 at 239 h (meter)",
		"Add Registration renewal: every 12 mo",
		"Generator · Oil and filter: last done 9 Jan 2025 at 239 h (meter)",
		"Acknowledge Generator · Oil and filter: waiting for parts",
	}
	for i, w := range want {
		if proposal.Ops[i].Description != w {
			t.Errorf("op %d summary:\n got  %q\n want %q", i, proposal.Ops[i].Description, w)
		}
	}
}

func TestProposeMaintenanceChanges_SnapshotsTheTargetRule(t *testing.T) {
	deps, store := proposeDeps(t)
	gen := mustToolEquipment(t, store, equipmentItem{Name: "Generator", System: "electrical"})
	rule := mustToolRule(t, store, maintenanceRuleInput{EquipmentID: &gen.ID, Description: "Oil", IntervalMonths: iptr(12)})

	proposal := runPropose(t, deps, fmt.Sprintf(`{"operations":[{"type":"maintenance_rule","action":"update","id":%q,"fields":{"acknowledged_reason":"later"}},{"type":"maintenance_rule","action":"create","fields":{"description":"X","interval_months":6}}]}`, rule.ID))
	want := rule.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z07:00")
	if proposal.Ops[0].BaseVersion != want {
		t.Fatalf("expected the rule's updated_at %q as the snapshot, got %q", want, proposal.Ops[0].BaseVersion)
	}
	if proposal.Ops[1].BaseVersion != "" {
		t.Fatalf("a create has no rule to snapshot, got %q", proposal.Ops[1].BaseVersion)
	}
}

func TestProposeMaintenanceChanges_UpdateMergesAndClears(t *testing.T) {
	deps, store := proposeDeps(t)
	gen := mustToolEquipment(t, store, equipmentItem{Name: "Generator", System: "electrical"})
	rule := mustToolRule(t, store, maintenanceRuleInput{EquipmentID: &gen.ID, Description: "Oil and filter", IntervalHours: fptr(250), IntervalMonths: iptr(12)})

	proposal := runPropose(t, deps, fmt.Sprintf(`{"operations":[{"type":"maintenance_rule","action":"update","id":%q,"fields":{"interval_hours":300,"interval_months":null}}]}`, rule.ID))
	if got, want := proposal.Ops[0].Description, "Change Generator · Oil and filter: now every 300 h"; got != want {
		t.Fatalf("summary %q, want %q", got, want)
	}
}

func TestProposeMaintenanceChanges_RefusesBadOps(t *testing.T) {
	deps, store := proposeDeps(t)
	gen := mustToolEquipment(t, store, equipmentItem{Name: "Generator", System: "electrical"})
	rule := mustToolRule(t, store, maintenanceRuleInput{EquipmentID: &gen.ID, Description: "Oil", IntervalMonths: iptr(12)})

	cases := []struct{ name, args, want string }{
		{"no ops", `{"operations":[]}`, "operations is required"},
		{"unknown action", `{"operations":[{"type":"maintenance_rule","action":"rename","id":"x"}]}`, "action: must be create, update or delete"},
		{"delete is not offered", `{"operations":[{"type":"maintenance_rule","action":"delete","id":"x"}]}`, "maintenance_rule records cannot be deleted by a changeset"},
		{"unknown type", `{"operations":[{"type":"anchor","action":"create"}]}`, `type: unknown record type "anchor"`},
		{"unknown operation key", `{"operations":[{"type":"maintenance_rule","action":"update","id":"x","resaon":"typo"}]}`, "resaon"},
		{"unknown field", fmt.Sprintf(`{"operations":[{"type":"maintenance_rule","action":"update","id":%q,"fields":{"resaon":"typo"}}]}`, rule.ID), "resaon: maintenance_rule has no such field"},
		{"field from another type", fmt.Sprintf(`{"operations":[{"type":"maintenance_rule","action":"update","id":%q,"fields":{"meter_reading":3}}]}`, rule.ID), "meter_reading: maintenance_rule has no such field"},
		{"unknown rule", `{"operations":[{"type":"maintenance_rule","action":"update","id":"nope","fields":{"acknowledged_reason":"r"}}]}`, "id: no maintenance rule with id"},
		{"missing rule id", `{"operations":[{"type":"maintenance_rule","action":"update","fields":{"acknowledged_reason":"r"}}]}`, "id: is required"},
		{"copy op is gone", `{"operations":[{"type":"maintenance_rule","action":"copy_profile_schedule"}]}`, "action: must be create, update or delete"},
		{"log needs a rule", `{"operations":[{"type":"maintenance_log","action":"create","fields":{"performed_at":"2026-09-01"}}]}`, "rule_id: is required"},
		{"log for an unknown rule", `{"operations":[{"type":"maintenance_log","action":"create","fields":{"rule_id":"nope","performed_at":"2026-09-01"}}]}`, "rule_id: no maintenance rule with id"},
		{"a log entry cannot be changed", `{"operations":[{"type":"maintenance_log","action":"update","id":"x","fields":{"who":"me"}}]}`, "maintenance_log records cannot be updated by a changeset"},
		{"update changes nothing", fmt.Sprintf(`{"operations":[{"type":"maintenance_rule","action":"update","id":%q,"fields":{"interval_months":12}}]}`, rule.ID), "exactly as it is"},
		{"clearing an acknowledgement that is not there", fmt.Sprintf(`{"operations":[{"type":"maintenance_rule","action":"update","id":%q,"fields":{"acknowledged_reason":""}}]}`, rule.ID), "exactly as it is"},
		{"bad clear", fmt.Sprintf(`{"operations":[{"type":"maintenance_rule","action":"update","id":%q,"fields":{"description":null}}]}`, rule.ID), "description: cannot be cleared"},
		{"an item's own rule cannot move", fmt.Sprintf(`{"operations":[{"type":"maintenance_rule","action":"update","id":%q,"fields":{"equipment_id":"other"}}]}`, rule.ID), "equipment_id: a rule cannot move to another item"},
		{"reading with no item", `{"operations":[{"type":"maintenance_rule","action":"create","fields":{"description":"Cert","interval_months":12,"last_done_meter_reading":10}}]}`, "last_done_meter_reading"},
		{"second op is the bad one", fmt.Sprintf(`{"operations":[{"type":"maintenance_rule","action":"update","id":%q,"fields":{"acknowledged_reason":"r"}},{"type":"maintenance_rule","action":"update","id":"nope","fields":{"acknowledged_reason":"r"}}]}`, rule.ID), "operations[1] (maintenance_rule update)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if msg := proposeError(t, deps, tc.args); !strings.Contains(msg, tc.want) {
				t.Fatalf("expected the error to contain %q, got %q", tc.want, msg)
			}
		})
	}
}

func TestProposeMaintenanceChanges_RequiresToday(t *testing.T) {
	deps, _ := proposeDeps(t)
	deps.today = time.Time{}
	msg := proposeError(t, deps, `{"operations":[{"type":"maintenance_rule","action":"create","fields":{"description":"X","interval_months":6}}]}`)
	if !strings.Contains(msg, "today") {
		t.Fatalf("expected a today error, got %q", msg)
	}
}

// ── acknowledgement through the registered field ────────────────────────

func TestProposeChanges_AcknowledgedReasonSetsAndClears(t *testing.T) {
	deps, store := proposeDeps(t)
	gen := mustToolEquipment(t, store, equipmentItem{Name: "Generator", System: "electrical"})
	rule := mustToolRule(t, store, maintenanceRuleInput{EquipmentID: &gen.ID, Description: "Oil", IntervalMonths: iptr(12)})
	if _, err := store.AcknowledgeMaintenanceRule(rule.ID, "waiting for parts"); err != nil {
		t.Fatalf("acknowledge: %v", err)
	}

	p := runPropose(t, deps, fmt.Sprintf(`{"operations":[{"type":"maintenance_rule","action":"update","id":%q,"fields":{"acknowledged_reason":""}}]}`, rule.ID))
	if got, want := p.Ops[0].Description, "Clear the acknowledgement on Generator · Oil"; got != want {
		t.Fatalf("description %q, want %q", got, want)
	}
	if p.Ops[0].Before["acknowledged_reason"] != "waiting for parts" || p.Ops[0].After["acknowledged_reason"] != nil {
		t.Fatalf("before and after should show the reason going, got %v -> %v", p.Ops[0].Before, p.Ops[0].After)
	}
}

func TestProposeChanges_ARuleChangeCarriesItsBaselineAndAcknowledgement(t *testing.T) {
	deps, store := proposeDeps(t)
	gen := mustToolEquipment(t, store, equipmentItem{Name: "Generator", System: "electrical"})
	rule := mustToolRule(t, store, maintenanceRuleInput{EquipmentID: &gen.ID, Description: "Oil", IntervalMonths: iptr(12)})
	p := runPropose(t, deps, fmt.Sprintf(`{"operations":[{"type":"maintenance_rule","action":"update","id":%q,"fields":{"interval_months":6,"last_done_at":"2026-01-05","acknowledged_reason":"later"}}]}`, rule.ID))
	if got, want := p.Ops[0].Description, "Change Generator · Oil: now every 6 mo, last done 5 Jan 2026; acknowledged: later"; got != want {
		t.Fatalf("description %q, want %q", got, want)
	}
}

func TestProposeChanges_ReadOnlyFieldsAreRefused(t *testing.T) {
	deps, store := proposeDeps(t)
	gen := mustToolEquipment(t, store, equipmentItem{Name: "Generator", System: "electrical"})
	rule := mustToolRule(t, store, maintenanceRuleInput{EquipmentID: &gen.ID, Description: "Oil", IntervalMonths: iptr(12)})
	msg := proposeError(t, deps, fmt.Sprintf(`{"operations":[{"type":"maintenance_log","action":"create","fields":{"rule_id":%q,"performed_at":"2026-09-01","engine_hours":10}}]}`, rule.ID))
	if !strings.Contains(msg, "engine_hours: cannot be changed") {
		t.Fatalf("got %q", msg)
	}
}

func TestProposeChanges_NotApplicableIsRefusedOnACreate(t *testing.T) {
	deps, store := proposeDeps(t)
	gen := mustToolEquipment(t, store, equipmentItem{Name: "Generator", System: "electrical"})
	msg := proposeError(t, deps, fmt.Sprintf(`{"operations":[{"type":"maintenance_rule","action":"create","fields":{"equipment_id":%q,"description":"Belts","interval_months":12,"not_applicable":true}}]}`, gen.ID))
	if !strings.Contains(msg, "not_applicable: only a profile job") {
		t.Fatalf("got %q", msg)
	}
}

// ── a log entry on an item, with an Inbox file (ADR 0326) ────────────────

func TestProposeLogEntry_ExactlyOneOfRuleAndEquipment(t *testing.T) {
	e := newMateInvoiceEnv(t)
	for name, fields := range map[string]map[string]any{
		"neither": {"performed_at": "2026-10-05"},
		"both":    {"performed_at": "2026-10-05", "rule_id": "job:x", "equipment_id": e.port.ID},
	} {
		msg := proposeError(t, e.deps, opsArgs(changeOp{Type: "maintenance_log", Action: "create", Fields: fields}))
		if !strings.Contains(msg, "exactly one of rule_id or equipment_id") {
			t.Errorf("%s: %s", name, msg)
		}
	}
	rule, err := e.docs.CreateMaintenanceRuleCmd(maintenanceRuleRequest{EquipmentID: &e.port.ID, Description: "Oil", IntervalMonths: iptr(12)})
	if err != nil {
		t.Fatal(err)
	}
	msg := proposeError(t, e.deps, opsArgs(changeOp{Type: "maintenance_log", Action: "create", Fields: map[string]any{"rule_id": rule.ID, "kind": "repair", "performed_at": "2026-10-05"}}))
	if !strings.Contains(msg, "kind") {
		t.Errorf("kind with rule_id: %s", msg)
	}
}

func TestProposeLogEntry_ForAnItemOrRuleTheSameProposalCreates(t *testing.T) {
	e := newMateInvoiceEnv(t)
	for name, ops := range map[string][]changeOp{
		"rule": {
			{Type: "maintenance_rule", Action: "create", Fields: map[string]any{"equipment_id": e.port.ID, "description": "Oil", "interval_months": 12}},
			{Type: "maintenance_log", Action: "create", Fields: map[string]any{"rule_id": "$1", "performed_at": "2026-10-05"}},
		},
		"item": {
			{Type: "equipment", Action: "create", Fields: map[string]any{"name": "Watermaker", "system": "water"}},
			{Type: "maintenance_log", Action: "create", Fields: map[string]any{"equipment_id": "$1", "performed_at": "2026-10-05"}},
		},
	} {
		t.Run(name, func(t *testing.T) { runPropose(t, e.deps, opsArgs(ops...)) })
	}
}

func TestProposeLogEntry_SaysWhenNothingCheckedTheFileOrTheHours(t *testing.T) {
	e := newMateInvoiceEnv(t)
	port := e.upload(t, "port.pdf", "INVPORT", portSerial)
	unread := runPropose(t, e.deps, opsArgs(entryOp(e.port.ID, port, "2026-10-05", 1001.5)))
	if got := notesOf(t, unread.Ops[0]); got != "The invoice wasn't read, so nothing here was checked against it." {
		t.Errorf("unread %q", got)
	}

	// One figure the model listed isn't a number, so the other can't be trusted.
	e.doer.reply = func(int, string) (string, error) {
		return mateInvoiceReply("INVPORT", `[935,"965"]`, "1001.5"), nil
	}
	e.readInbox(t, port)
	op := entryOp(e.port.ID, port, "2026-10-05", 1001.5)
	if got := notesOf(t, runPropose(t, e.deps, opsArgs(op)).Ops[0]); !strings.Contains(got, "couldn't be read clearly, so they are blank") {
		t.Errorf("unclear, blank %q", got)
	}
	op.Fields["meter_reading"] = float64(935)
	if msg := proposeError(t, e.deps, opsArgs(op)); !strings.Contains(msg, "leave meter_reading out") {
		t.Errorf("unclear, given %s", msg)
	}
	op.Fields["hours_confirmed"] = true
	runPropose(t, e.deps, opsArgs(op))

	e.doer.reply = func(int, string) (string, error) {
		return mateInvoiceReply("INVGEN", `[]`, "503"), nil
	}
	gen := e.upload(t, "gen.pdf", "INVGEN", "GN7712345")
	e.readInbox(t, gen)
	given := entryOp(e.gen.ID, gen, "2026-10-05", 503)
	given.Fields["meter_reading"] = float64(673)
	if got := notesOf(t, runPropose(t, e.deps, opsArgs(given)).Ops[0]); !strings.Contains(got, "No engine hours were read from the invoice. Check this one.") {
		t.Errorf("no hours %q", got)
	}
}

func TestLogEntryForAnItemWritesWhatTheHandlerWrites(t *testing.T) {
	e := newMateInvoiceEnv(t)
	if _, err := e.docs.RecordHourMeterReset(e.gen.ID, 500, 0, "2026-01-01"); err != nil {
		t.Fatal(err)
	}
	code, body := send(t, createMaintenanceLogEntryHandler, http.MethodPost,
		`{"equipment_id":"`+e.gen.ID+`","kind":"repair","performed_at":"2026-10-05","hours":100,"who":"Example","description":"Pump","cost":12.5,"currency":"AUD"}`)
	if code != http.StatusCreated {
		t.Fatal(code, body)
	}
	p := e.propose(t, opsArgs(changeOp{Type: "maintenance_log", Action: "create", Fields: map[string]any{
		"equipment_id": e.gen.ID, "kind": "repair", "performed_at": "2026-10-05", "meter_reading": float64(100),
		"who": "Example", "description": "Pump", "cost": 12.5, "currency": "AUD",
	}}))
	if _, err := e.apply(p.ID); err != nil {
		t.Fatal(err)
	}
	entries, err := e.docs.ListMaintenanceLogEntries(maintenanceLogFilter{EquipmentID: e.gen.ID})
	if err != nil || len(entries) != 2 {
		t.Fatal(err, len(entries))
	}
	a, b := entries[0], entries[1]
	a.ID, b.ID, a.CreatedAt, b.CreatedAt, a.UpdatedAt, b.UpdatedAt = "", "", time.Time{}, time.Time{}, time.Time{}, time.Time{}
	if !reflect.DeepEqual(a, b) || a.Hours == nil || *a.Hours != 600 {
		t.Errorf("handler and proposal differ, or hours unconverted:\n%+v\n%+v", a, b)
	}
}

func TestProposeLogEntry_RefusesAnItemTheSerialContradicts(t *testing.T) {
	e := newMateInvoiceEnv(t)
	port := e.upload(t, "port.pdf", "INVPORT", portSerial)
	e.readInbox(t, port)
	msg := proposeError(t, e.deps, opsArgs(entryOp(e.starboard.ID, port, "2026-10-05", 1001.5)))
	if !strings.Contains(msg, "Port engine") || !strings.Contains(msg, e.port.ID) || strings.Contains(msg, portSerial) {
		t.Errorf("%s", msg)
	}
}

func TestProposeLogEntry_OneFileGoesOnOneEntry(t *testing.T) {
	e := newMateInvoiceEnv(t)
	port := e.upload(t, "port.pdf", "INVPORT", portSerial)
	msg := proposeError(t, e.deps, opsArgs(entryOp(e.port.ID, port, "2026-10-05", 1), entryOp(e.gen.ID, port, "2026-10-05", 1)))
	if !strings.Contains(msg, "one file goes on one entry") {
		t.Errorf("%s", msg)
	}
	two := entryOp(e.port.ID, port, "2026-10-05", 1)
	two.Fields["inbox_file_ids"] = []any{port, "other"}
	if msg := proposeError(t, e.deps, opsArgs(two)); !strings.Contains(msg, "at most 1") {
		t.Errorf("%s", msg)
	}
	gif := uploadInboxGIF(t)
	if msg := proposeError(t, e.deps, opsArgs(entryOp(e.port.ID, gif, "2026-10-05", 1))); !strings.Contains(msg, "only JPEG or PNG photos or a PDF can go on a log entry; this one is a GIF") {
		t.Errorf("%s", msg)
	}
	if msg := proposeError(t, e.deps, opsArgs(entryOp(e.port.ID, "nope", "2026-10-05", 1))); !strings.Contains(msg, "no waiting file has that id") {
		t.Errorf("%s", msg)
	}
}

func TestProposeLogEntry_HoursStayBlankWhileTheInvoiceDisagrees(t *testing.T) {
	e := newMateInvoiceEnv(t)
	port := e.upload(t, "port.pdf", "INVPORT", portSerial)
	e.readInbox(t, port)
	op := func(reading float64, confirmed bool) changeOp {
		o := entryOp(e.port.ID, port, "2026-10-05", 1001.5)
		o.Fields["meter_reading"] = reading
		if confirmed {
			o.Fields["hours_confirmed"] = true
		}
		return o
	}
	for name, o := range map[string]changeOp{"unconfirmed": op(965, false), "another figure": op(900, true)} {
		if msg := proposeError(t, e.deps, opsArgs(o)); !strings.Contains(msg, "935 h and 965 h") {
			t.Errorf("%s: %s", name, msg)
		}
	}
	p := runPropose(t, e.deps, opsArgs(op(965, true)))
	if !strings.Contains(notesOf(t, p.Ops[0]), "965 h is the one you confirmed") {
		t.Errorf("%q", notesOf(t, p.Ops[0]))
	}
}

func TestProposeLogEntry_AJobTickCannotCarryHoursTheEntryLacks(t *testing.T) {
	e := newMateInvoiceEnv(t)
	port := e.upload(t, "port.pdf", "INVPORT", portSerial)
	e.readInbox(t, port)
	rule := func(item, description string) string {
		t.Helper()
		r, err := e.docs.CreateMaintenanceRuleCmd(maintenanceRuleRequest{EquipmentID: &item, Description: description, IntervalMonths: iptr(12)})
		if err != nil {
			t.Fatal(err)
		}
		return r.ID
	}
	oil, belt, genOil := rule(e.port.ID, "Oil"), rule(e.port.ID, "Belt"), rule(e.gen.ID, "Oil")

	entry := func(confirmed float64) changeOp {
		o := entryOp(e.port.ID, port, "2026-10-05", 1001.5)
		if confirmed != 0 {
			o.Fields["meter_reading"], o.Fields["hours_confirmed"] = confirmed, true
		}
		return o
	}
	byRule := entry(0)
	delete(byRule.Fields, "equipment_id")
	byRule.Fields["rule_id"] = oil
	noFile := entry(0)
	delete(noFile.Fields, "inbox_file_ids")
	noFile.Fields["cost"] = float64(40) // its own, not the invoice's
	tick := func(id string, hours float64) changeOp {
		fields := map[string]any{"last_done_at": "2026-10-05"}
		if hours != 0 {
			fields["last_done_meter_reading"] = hours
		}
		return changeOp{Type: "maintenance_rule", Action: "update", ID: id, Fields: fields}
	}
	newRule := changeOp{Type: "maintenance_rule", Action: "create", Fields: map[string]any{
		"equipment_id": e.port.ID, "description": "Impeller", "interval_months": 12, "last_done_meter_reading": float64(965),
	}}

	undated, otherDay := tick(oil, 965), tick(oil, 965)
	delete(undated.Fields, "last_done_at")
	otherDay.Fields["last_done_at"] = "2026-10-06"

	for name, c := range map[string]struct {
		ops     []changeOp
		refused bool
	}{
		"reading with no date":           {[]changeOp{entry(965), undated}, true},
		"reading with another day":       {[]changeOp{entry(965), otherDay}, true},
		"hours in dispute":               {[]changeOp{entry(0), tick(oil, 965)}, true},
		"tick before the entry":          {[]changeOp{tick(oil, 965), entry(0)}, true},
		"confirmed, same figure":         {[]changeOp{entry(965), tick(oil, 965)}, false},
		"confirmed, tick first":          {[]changeOp{tick(oil, 965), entry(965)}, false},
		"confirmed, the other figure":    {[]changeOp{entry(965), tick(oil, 935)}, true},
		"tick with a date only":          {[]changeOp{entry(0), tick(oil, 0)}, false},
		"tick on another item":           {[]changeOp{entry(0), tick(genOil, 965)}, false},
		"entry by rule_id":               {[]changeOp{byRule, tick(belt, 965)}, true},
		"new rule":                       {[]changeOp{entry(0), newRule}, true},
		"entry with no file":             {[]changeOp{noFile, tick(oil, 965)}, false},
		"one of two entries has no file": {[]changeOp{entry(965), noFile, tick(oil, 965)}, false},
	} {
		t.Run(name, func(t *testing.T) {
			if !c.refused {
				runPropose(t, e.deps, opsArgs(c.ops...))
				return
			}
			msg := proposeError(t, e.deps, opsArgs(c.ops...))
			if !strings.Contains(msg, "maintenance_rule") || !strings.Contains(msg, "last_done_meter_reading: ") || !strings.Contains(msg, "leave last_done_meter_reading out") {
				t.Errorf("%s", msg)
			}
		})
	}
}

// The description names the item and the job, so their ids are not listed on
// the card under it.
func TestProposeLogEntry_CardListsNoIds(t *testing.T) {
	e := newMateInvoiceEnv(t)
	rule, err := e.docs.CreateMaintenanceRuleCmd(maintenanceRuleRequest{EquipmentID: &e.port.ID, Description: "Oil", IntervalMonths: iptr(12)})
	if err != nil {
		t.Fatal(err)
	}
	p := runPropose(t, e.deps, opsArgs(
		changeOp{Type: "maintenance_log", Action: "create", Fields: map[string]any{"rule_id": rule.ID, "performed_at": "2026-10-05"}},
		changeOp{Type: "maintenance_log", Action: "create", Fields: map[string]any{"equipment_id": e.gen.ID, "performed_at": "2026-10-05"}},
	))
	for i, field := range []string{"rule_id", "equipment_id"} {
		if _, ok := p.Ops[i].After[field]; ok {
			t.Errorf("operations[%d] lists %s: %v", i, field, p.Ops[i].After)
		}
		if p.Ops[i].Fields[field] == nil {
			t.Errorf("operations[%d] lost %s from what Apply runs: %v", i, field, p.Ops[i].Fields)
		}
	}
}

// The line already gives the date, hours, supplier and cost, so a card of three
// invoices lists only what the line leaves out.
// A job with no equipment can't be the item a serial belongs to, so the card
// names that item and nothing is refused.
func TestProposeLogEntry_AJobWithNoEquipmentTakesAnInvoiceWithASerial(t *testing.T) {
	e := newMateInvoiceEnv(t)
	id := e.upload(t, "port.pdf", "INVPORT", portSerial)
	e.readInbox(t, id)
	rule, err := e.docs.CreateMaintenanceRuleCmd(maintenanceRuleRequest{Description: "Raft service", IntervalMonths: iptr(12)})
	if err != nil {
		t.Fatal(err)
	}
	p := runPropose(t, e.deps, opsArgs(changeOp{Type: "maintenance_log", Action: "create", Fields: map[string]any{
		"rule_id": rule.ID, "performed_at": "2026-10-05", "inbox_file_ids": []any{id},
	}}))
	if want := "The serial number on the invoice belongs to Port engine."; !slices.Contains(p.Ops[0].Notes, want) {
		t.Errorf("notes %q, want %q", p.Ops[0].Notes, want)
	}
}

// A live trial logged each job an invoice covered as its own entry with the whole
// invoice's cost, so the cost would have counted once for each.
func TestProposeLogEntry_AnInvoicesCostGoesOnOneEntry(t *testing.T) {
	e := newMateInvoiceEnv(t)
	id := e.upload(t, "stbd.pdf", "INVSTBD", starboardSerial)
	e.readInbox(t, id)
	rule, err := e.docs.CreateMaintenanceRuleCmd(maintenanceRuleRequest{EquipmentID: &e.starboard.ID, Description: "Fuel filters", IntervalMonths: iptr(12)})
	if err != nil {
		t.Fatal(err)
	}
	invoice := entryOp(e.starboard.ID, id, "2026-10-05", 1002.25)
	job := changeOp{Type: "maintenance_log", Action: "create", Fields: map[string]any{"rule_id": rule.ID, "performed_at": "2026-10-05", "cost": 1002.25}}
	for name, ops := range map[string][]changeOp{"after": {invoice, job}, "before": {job, invoice}} {
		if msg := proposeError(t, e.deps, opsArgs(ops...)); !strings.Contains(msg, "cost: ") || !strings.Contains(msg, "maintenance_rule update") {
			t.Errorf("%s: %s", name, msg)
		}
	}
	delete(job.Fields, "cost")
	runPropose(t, e.deps, opsArgs(invoice, job))
}

func TestProposeRuleUpdate_SaysAnAcknowledgementIsClearedOnlyWhenThereWasOne(t *testing.T) {
	e := newMateInvoiceEnv(t)
	rule, err := e.docs.CreateMaintenanceRuleCmd(maintenanceRuleRequest{EquipmentID: &e.port.ID, Description: "Oil", IntervalMonths: iptr(12)})
	if err != nil {
		t.Fatal(err)
	}
	tick := changeOp{Type: "maintenance_rule", Action: "update", ID: rule.ID, Fields: map[string]any{"last_done_at": "2026-10-05", "acknowledged_reason": nil}}
	if p := runPropose(t, e.deps, opsArgs(tick)); strings.Contains(p.Ops[0].Description, "acknowledgement") {
		t.Errorf("%s", p.Ops[0].Description)
	}
}

func TestProposeLogEntry_CardDoesNotRepeatTheLine(t *testing.T) {
	e := newMateInvoiceEnv(t)
	p := runPropose(t, e.deps, opsArgs(changeOp{Type: "maintenance_log", Action: "create", Fields: map[string]any{
		"equipment_id": e.gen.ID, "performed_at": "2026-10-05", "meter_reading": 673, "who": "Example Diesel",
		"cost": 863.7, "currency": "AUD", "kind": "repair", "description": "Replaced the impeller",
	}}))
	if got := p.Ops[0].After; len(got) != 1 || got["description"] != "Replaced the impeller" {
		t.Errorf("card lists %v, want only the description", got)
	}
	want := "Log a repair on " + e.gen.Name + ": 5 Oct 2026, at 673 h (meter), by Example Diesel, AUD 863.70"
	if p.Ops[0].Description != want {
		t.Errorf("line %q, want %q", p.Ops[0].Description, want)
	}
}

func TestProposeLogEntry_CardLinesComeFromTheStoredRead(t *testing.T) {
	e := newMateInvoiceEnv(t)
	port := e.upload(t, "port.pdf", "INVPORT", portSerial)
	gen := e.upload(t, "gen.pdf", "INVGEN", "GN7712345")
	e.readInbox(t, port)
	e.readInbox(t, gen)

	p := runPropose(t, e.deps, opsArgs(entryOp(e.port.ID, port, "2026-10-05", 1001.5), entryOp(e.gen.ID, gen, "2026-10-05", 503)))
	want := "Log a service on Port engine: 5 Oct 2026, by Example Diesel, AUD 1001.50, with port.pdf attached"
	if p.Ops[0].Description != want {
		t.Errorf("description %q", p.Ops[0].Description)
	}
	wantNotes := "Matched by the serial number on the invoice.\n" +
		"The invoice prints 935 h and 965 h, so the hours are blank. Add the right one to the entry afterwards.\n" +
		"Work date from the invoice's header. The invoice is dated 20 Oct 2026."
	if got := notesOf(t, p.Ops[0]); got != wantNotes {
		t.Errorf("notes %q", got)
	}
	if got := notesOf(t, p.Ops[1]); !strings.HasPrefix(got, "No serial match. Check this is the right item.") {
		t.Errorf("notes %q", got)
	}
	raw, _ := json.Marshal(p)
	for _, leak := range []string{portSerial, "GN7712345", "555111222", invoiceAccount} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("the proposal holds %q: %s", leak, raw)
		}
	}

	differs := entryOp(e.port.ID, port, "2026-10-20", 900)
	got := notesOf(t, runPropose(t, e.deps, opsArgs(differs)).Ops[0])
	for _, note := range []string{"The invoice says 5 Oct 2026.", "The invoice says AUD 1001.50."} {
		if !strings.Contains(got, note) {
			t.Errorf("missing %q in %q", note, got)
		}
	}
	if strings.Contains(got, "Work date from") {
		t.Errorf("a basis note about a date Mate did not use: %q", got)
	}
}
