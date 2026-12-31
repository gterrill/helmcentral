package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// log_invoices (ADR 0326): Mate says which invoices and which jobs, and the
// server writes the card from what it read.

// invoiceSet is the three usual invoices, read.
type invoiceSet struct{ port, stbd, gen string }

func (e *mateInvoiceEnv) threeInvoices(t *testing.T) invoiceSet {
	t.Helper()
	s := invoiceSet{
		port: e.upload(t, "port.pdf", "INVPORT", portSerial),
		stbd: e.upload(t, "starboard.pdf", "INVSTBD", starboardSerial),
		gen:  e.upload(t, "generator.pdf", "INVGEN", "ZZ0000000"),
	}
	for _, id := range []string{s.port, s.stbd, s.gen} {
		e.readInbox(t, id)
	}
	return s
}

func logArgs(t *testing.T, invoices []map[string]any, leftOut ...string) string {
	t.Helper()
	args := map[string]any{"invoices": invoices}
	if len(leftOut) > 0 {
		args["left_out"] = leftOut
	}
	b, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func inv(file string, extra ...any) map[string]any {
	m := map[string]any{"file": file}
	for i := 0; i+1 < len(extra); i += 2 {
		m[extra[i].(string)] = extra[i+1]
	}
	return m
}

func (e *mateInvoiceEnv) logInvoices(t *testing.T, args string) (string, assistantProposal) {
	t.Helper()
	raw, _, err := e.deps.execute(context.Background(), "log_invoices", json.RawMessage(args))
	if err != nil {
		t.Fatalf("log_invoices: %v", err)
	}
	var out assistantProposeResult
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("result: %v (%s)", err, raw)
	}
	return raw, out.Proposal
}

func (e *mateInvoiceEnv) logError(t *testing.T, args string) string {
	t.Helper()
	_, _, err := e.deps.execute(context.Background(), "log_invoices", json.RawMessage(args))
	if err == nil {
		t.Fatalf("expected log_invoices to refuse %s", args)
	}
	return err.Error()
}

func (e *mateInvoiceEnv) job(t *testing.T, item equipmentItem, description string, months int) string {
	t.Helper()
	return mustRule(t, e, maintenanceRuleRequest{EquipmentID: &item.ID, Description: description, IntervalMonths: iptr(months)})
}

func (e *mateInvoiceEnv) done(t *testing.T, rule, at string, hours *float64) {
	t.Helper()
	if _, err := e.docs.SetMaintenanceRuleLastDoneCmd(e.deps.today, rule, maintenanceLastDoneRequest{LastDoneAt: &at, LastDoneHours: hours}); err != nil {
		t.Fatal(err)
	}
}

// entryFor is the log entry operation that takes the file.
func entryFor(t *testing.T, p assistantProposal, file string) changeOp {
	t.Helper()
	for _, op := range p.Ops {
		if slices.Contains(opInboxIDs(op.Fields[inboxFileIDs]), file) {
			return op
		}
	}
	t.Fatalf("no entry with %s in %+v", file, p.Ops)
	return changeOp{}
}

// ticks is each maintenance_rule update, by rule id.
func ticks(p assistantProposal) map[string]changeOp {
	out := map[string]changeOp{}
	for _, op := range p.Ops {
		if op.Type == recordTypeMaintenanceRule {
			out[op.ID] = op
		}
	}
	return out
}

func wantFields(t *testing.T, op changeOp, want map[string]any) {
	t.Helper()
	for k, v := range want {
		got, ok := op.Fields[k]
		if v == nil {
			if ok && got != nil {
				t.Errorf("%s: %s = %v, want none", op.Description, k, got)
			}
			continue
		}
		if !ok || !sameFieldValue(got, v) {
			t.Errorf("%s: %s = %v, want %v", op.Description, k, got, v)
		}
	}
}

func TestLogInvoices_ThreeInvoicesGiveThreeEntriesAndTheirTicks(t *testing.T) {
	e := newMateInvoiceEnv(t)
	s := e.threeInvoices(t)
	oil := e.job(t, e.starboard, "Oil and filter", 12)
	belt := e.job(t, e.gen, "Belt", 12)

	raw, p := e.logInvoices(t, logArgs(t, []map[string]any{
		inv(s.port),
		inv(s.stbd, "jobs", []string{oil}),
		inv(s.gen, "equipment_id", e.gen.ID, "jobs", []string{belt}),
	}))

	if len(p.Ops) != 5 {
		t.Fatalf("ops %+v", p.Ops)
	}
	wantFields(t, entryFor(t, p, s.port), map[string]any{
		"equipment_id": e.port.ID, "performed_at": "2026-10-05", "who": "Example Diesel", "cost": 1001.5,
		"currency": "AUD", "description": "Serviced the INVPORT unit", "meter_reading": nil, "hours_confirmed": nil, "kind": nil,
	})
	wantFields(t, entryFor(t, p, s.stbd), map[string]any{"equipment_id": e.starboard.ID, "cost": 1002.25, "meter_reading": float64(949)})
	wantFields(t, entryFor(t, p, s.gen), map[string]any{"equipment_id": e.gen.ID, "cost": float64(503), "meter_reading": float64(673)})
	wantFields(t, ticks(p)[oil], map[string]any{"last_done_at": "2026-10-05", "last_done_meter_reading": float64(949)})
	wantFields(t, ticks(p)[belt], map[string]any{"last_done_at": "2026-10-05", "last_done_meter_reading": float64(673)})
	if len(p.Notes) != 0 {
		t.Errorf("notes %v", p.Notes)
	}
	for _, secret := range []string{portSerial, starboardSerial, invoiceAccount, "555111222", "Pay to BSB"} {
		if strings.Contains(raw, secret) {
			t.Errorf("result holds %q: %s", secret, raw)
		}
	}
}

func TestLogInvoices_ConflictingHoursLeaveEntryAndTickWithoutAReading(t *testing.T) {
	e := newMateInvoiceEnv(t)
	s := e.threeInvoices(t)
	oil := e.job(t, e.port, "Oil and filter", 12)
	_, p := e.logInvoices(t, logArgs(t, []map[string]any{inv(s.port, "jobs", []string{oil})}, s.stbd, s.gen))
	wantFields(t, entryFor(t, p, s.port), map[string]any{"meter_reading": nil})
	wantFields(t, ticks(p)[oil], map[string]any{"last_done_at": "2026-10-05", "last_done_meter_reading": nil})
}

func TestLogInvoices_HoursTheOperatorConfirmedGoOnBoth(t *testing.T) {
	e := newMateInvoiceEnv(t)
	s := e.threeInvoices(t)
	oil := e.job(t, e.port, "Oil and filter", 12)
	args := func(h float64) string {
		return logArgs(t, []map[string]any{inv(s.port, "jobs", []string{oil}, "hours_operator_confirmed", h)}, s.stbd, s.gen)
	}
	if msg := e.logError(t, args(1000)); !strings.Contains(msg, "hours_operator_confirmed") || !strings.Contains(msg, "935 h and 965 h") {
		t.Errorf("%s", msg)
	}
	_, p := e.logInvoices(t, args(965))
	wantFields(t, entryFor(t, p, s.port), map[string]any{"meter_reading": float64(965), "hours_confirmed": true})
	wantFields(t, ticks(p)[oil], map[string]any{"last_done_meter_reading": float64(965)})
}

func TestLogInvoices_TheSerialBeatsTheItemGiven(t *testing.T) {
	e := newMateInvoiceEnv(t)
	s := e.threeInvoices(t)
	_, p := e.logInvoices(t, logArgs(t, []map[string]any{inv(s.port, "equipment_id", e.gen.ID)}, s.stbd, s.gen))
	wantFields(t, entryFor(t, p, s.port), map[string]any{"equipment_id": e.port.ID})
}

func TestLogInvoices_ASerialRecordedSinceTheReadIsUsed(t *testing.T) {
	e := newMateInvoiceEnv(t)
	file := e.upload(t, "generator.pdf", "INVGEN", "GN7712345")
	e.readInbox(t, file)
	gen := e.equipment(t, equipmentItem{Name: "Spare generator", Serial: "GN7712345"})
	_, p := e.logInvoices(t, logArgs(t, []map[string]any{inv(file)}))
	wantFields(t, entryFor(t, p, file), map[string]any{"equipment_id": gen.ID})
}

func TestLogInvoices_Refusals(t *testing.T) {
	e := newMateInvoiceEnv(t)
	s := e.threeInvoices(t)
	oil := e.job(t, e.port, "Oil and filter", 12)
	genBelt := e.job(t, e.gen, "Belt", 12)
	others := []string{s.stbd, s.gen}

	for name, c := range map[string]struct {
		args string
		want []string
	}{
		"unknown field": {`{"invoices":[{"file":"` + s.port + `","cost":1}]}`, []string{`unknown field "cost"`}},
		"no invoices":   {`{"invoices":[]}`, []string{"invoices"}},
		"unknown file":  {logArgs(t, []map[string]any{inv("zzzzzzzz")}, s.port, s.stbd, s.gen), []string{"no waiting file has that id", "port.pdf"}},
		"no item":       {logArgs(t, []map[string]any{inv(s.gen)}, s.port, s.stbd), []string{"generator.pdf", "equipment_id", "ask which item"}},
		"unknown item":  {logArgs(t, []map[string]any{inv(s.gen, "equipment_id", "nope")}, s.port, s.stbd), []string{"equipment_id", `"nope"`}},
		"another item's job": {logArgs(t, []map[string]any{inv(s.port, "jobs", []string{genBelt})}, others...),
			[]string{"jobs", genBelt, oil, "Oil and filter"}},
		"bad kind":            {logArgs(t, []map[string]any{inv(s.port, "kind", "service")}, others...), []string{"kind", "maintenance, repair or improvement"}},
		"left off":            {logArgs(t, []map[string]any{inv(s.port)}), []string{"starboard.pdf", "generator.pdf", s.stbd[:8], "left_out"}},
		"in both":             {logArgs(t, []map[string]any{inv(s.port)}, s.port, s.stbd, s.gen), []string{"left_out", "port.pdf"}},
		"unknown left out id": {logArgs(t, []map[string]any{inv(s.port)}, "zzzzzzzz", s.stbd, s.gen), []string{"left_out", "no waiting file has that id"}},
		"every problem at once": {logArgs(t, []map[string]any{inv(s.gen), inv(s.port, "jobs", []string{"nope"})}),
			[]string{"ask which item", `"nope"`, "starboard.pdf"}},
	} {
		t.Run(name, func(t *testing.T) {
			msg := e.logError(t, c.args)
			for _, want := range c.want {
				if !strings.Contains(msg, want) {
					t.Errorf("want %q in %s", want, msg)
				}
			}
			if strings.Contains(msg, "\n") {
				t.Errorf("only the first line reaches Mate: %q", msg)
			}
		})
	}
}

func TestLogInvoices_RefusesAFileNotReadOrWithNoDate(t *testing.T) {
	e := newMateInvoiceEnv(t)
	unread := e.upload(t, "unread.pdf", "INVPORT", portSerial)
	if msg := e.logError(t, logArgs(t, []map[string]any{inv(unread)})); !strings.Contains(msg, "unread.pdf") || !strings.Contains(msg, "read it with read_inbox first") {
		t.Errorf("%s", msg)
	}
	e.doer.reply = func(int, string) (string, error) {
		return `{"fields":{"who":"Example Diesel"},"hours_printed":[],"missing":{}}`, nil
	}
	undated := uploadTextInvoice(t, "undated.pdf", []string{"Example Diesel Services - Tax Invoice INVNODATE", "Serviced the unit", "Thank you for your business, please pay within 14 days"})
	e.readInbox(t, undated)
	msg := e.logError(t, logArgs(t, []map[string]any{inv(undated)}))
	for _, want := range []string{"undated.pdf", "date", "left_out", "propose_changes"} {
		if !strings.Contains(msg, want) {
			t.Errorf("want %q in %s", want, msg)
		}
	}
}

func TestLogInvoices_TheSameFileTwiceIsOneInvoiceWithItsJobsTogether(t *testing.T) {
	e := newMateInvoiceEnv(t)
	s := e.threeInvoices(t)
	oil := e.job(t, e.port, "Oil and filter", 12)
	belt := e.job(t, e.port, "Belt", 12)
	_, p := e.logInvoices(t, logArgs(t, []map[string]any{
		inv(s.port, "jobs", []string{oil}), inv(s.port[:8], "jobs", []string{belt, oil}),
	}, s.stbd, s.gen))
	if len(p.Ops) != 3 || len(ticks(p)) != 2 {
		t.Fatalf("ops %+v", p.Ops)
	}
}

func TestLogInvoices_AJobOnTwoInvoicesIsTickedOnceWithTheLaterDate(t *testing.T) {
	e := newMateInvoiceEnv(t)
	first := e.upload(t, "gen-oct.pdf", "INVGEN", "ZZ0000000")
	lines := mateInvoiceLines("INVGEN", "ZZ0000000")
	lines[2] = "15/09/2412/10/26555111222"
	second := uploadTextInvoice(t, "gen-nov.pdf", lines)
	e.readInbox(t, first)
	e.readInbox(t, second)
	belt := e.job(t, e.gen, "Belt", 12)
	for name, order := range map[string][]string{"early first": {first, second}, "late first": {second, first}} {
		t.Run(name, func(t *testing.T) {
			_, p := e.logInvoices(t, logArgs(t, []map[string]any{
				inv(order[0], "equipment_id", e.gen.ID, "jobs", []string{belt}),
				inv(order[1], "equipment_id", e.gen.ID, "jobs", []string{belt}),
			}))
			if len(p.Ops) != 3 {
				t.Fatalf("ops %+v", p.Ops)
			}
			wantFields(t, ticks(p)[belt], map[string]any{"last_done_at": "2026-10-12"})
			if len(p.Notes) != 0 {
				t.Errorf("notes %v", p.Notes)
			}
		})
	}
}

func TestLogInvoices_JobsThatAreNotTickedAreNamed(t *testing.T) {
	e := newMateInvoiceEnv(t)
	s := e.threeInvoices(t)
	later := e.job(t, e.starboard, "Fuel filters", 12)
	e.done(t, later, "2026-11-03", nil)
	sameNoHours := e.job(t, e.port, "Impeller", 12)
	e.done(t, sameNoHours, "2026-10-05", nil)
	sameRead := e.job(t, e.starboard, "Anode", 12)
	e.done(t, sameRead, "2026-10-05", fptr(949))
	sameUnread := e.job(t, e.starboard, "Belt", 12)
	e.done(t, sameUnread, "2026-10-05", nil)
	needsDate := mustRule(t, e, maintenanceRuleRequest{EquipmentID: &e.port.ID, Description: "Survey", FixedDueDate: "2027-01-01"})
	needsHours := mustRule(t, e, maintenanceRuleRequest{EquipmentID: &e.port.ID, Description: "Valves", IntervalHours: fptr(500), IntervalMonths: iptr(12), FixedDueDate: "2027-01-01"})

	_, p := e.logInvoices(t, logArgs(t, []map[string]any{
		inv(s.port, "jobs", []string{sameNoHours, needsDate, needsHours}),
		inv(s.stbd, "jobs", []string{later, sameRead, sameUnread}),
	}, s.gen))

	if got := ticks(p); len(got) != 1 || got[sameUnread].Type == "" {
		t.Errorf("ticks %+v", got)
	}
	for _, op := range p.Ops {
		if op.Fields["rule_id"] != nil {
			t.Errorf("completed: %+v", op)
		}
	}
	notes := strings.Join(p.Notes, "\n")
	for _, want := range []string{
		"Not on this card: generator.pdf.",
		"Not ticked: Starboard engine · Fuel filters, already done 3 Nov 2026.",
		"Not ticked: Port engine · Impeller, already done 5 Oct 2026.",
		"Not ticked: Starboard engine · Anode, already done 5 Oct 2026.",
		"Not ticked: Port engine · Survey, it needs a new due date.",
		"Not ticked: Port engine · Valves, the card has no hours reading for it.",
	} {
		if !strings.Contains(notes, want) {
			t.Errorf("want %q in %q", want, notes)
		}
	}
	if len(p.Notes) != 6 {
		t.Errorf("notes %q", p.Notes)
	}
}

func TestLogInvoices_AJobMarkedNotApplicableIsNotTicked(t *testing.T) {
	e := newMateInvoiceEnv(t)
	s := e.threeInvoices(t)
	useProfiles(t, engineProfile{ID: "diesel", Name: "Diesel", Service: []engineProfileService{{ID: "oil", Description: "Oil", IntervalMonths: iptr(12)}}})
	item := e.equipment(t, equipmentItem{Name: "Watermaker", ProfileID: "diesel"})
	job := maintenanceJobID(item.ID, "oil")
	na := true
	if _, err := e.docs.SetMaintenanceRuleOverridesCmd(job, maintenanceOverridesInput{NotApplicable: &na}); err != nil {
		t.Fatal(err)
	}
	_, p := e.logInvoices(t, logArgs(t, []map[string]any{inv(s.gen, "equipment_id", item.ID, "jobs", []string{job})}, s.port, s.stbd))
	if len(ticks(p)) != 0 || !strings.Contains(strings.Join(p.Notes, "\n"), "Not ticked: Watermaker · Oil, marked not applicable.") {
		t.Errorf("%+v %q", p.Ops, p.Notes)
	}
}

func TestLogInvoices_FixedDateJobsAreCompleted(t *testing.T) {
	e := newMateInvoiceEnv(t)
	s := e.threeInvoices(t)
	fixed := func(name string) string {
		return mustRule(t, e, maintenanceRuleRequest{EquipmentID: &e.starboard.ID, Description: name, IntervalMonths: iptr(12), FixedDueDate: "2026-11-01"})
	}
	survey, liferaft := fixed("Survey"), fixed("Valves")

	_, p := e.logInvoices(t, logArgs(t, []map[string]any{inv(s.stbd, "jobs", []string{survey, liferaft})}, s.port, s.gen))
	if len(p.Ops) != 2 || len(ticks(p)) != 0 {
		t.Fatalf("ops %+v", p.Ops)
	}
	entry := entryFor(t, p, s.stbd)
	wantFields(t, entry, map[string]any{"rule_id": survey, "equipment_id": nil, "cost": 1002.25, "meter_reading": float64(949)})
	for _, op := range p.Ops {
		if op.Fields["rule_id"] == liferaft {
			wantFields(t, op, map[string]any{"performed_at": "2026-10-05", "meter_reading": float64(949), "cost": nil, "currency": nil, "inbox_file_ids": nil})
		}
	}

	// A repair keeps its kind, so the job takes an entry of its own.
	_, p = e.logInvoices(t, logArgs(t, []map[string]any{inv(s.stbd, "jobs", []string{survey}, "kind", "repair")}, s.port, s.gen))
	wantFields(t, entryFor(t, p, s.stbd), map[string]any{"rule_id": nil, "kind": "repair", "equipment_id": e.starboard.ID})
	if len(p.Ops) != 2 || p.Ops[1].Fields["rule_id"] != survey {
		t.Errorf("ops %+v", p.Ops)
	}
}

func TestLogInvoices_AnAcknowledgedJobsAcknowledgementIsCleared(t *testing.T) {
	e := newMateInvoiceEnv(t)
	s := e.threeInvoices(t)
	belt := e.job(t, e.port, "Belt", 12)
	if _, err := e.docs.AcknowledgeMaintenanceRuleCmd(belt, "waiting on parts"); err != nil {
		t.Fatal(err)
	}
	_, p := e.logInvoices(t, logArgs(t, []map[string]any{inv(s.port, "jobs", []string{belt})}, s.stbd, s.gen))
	tick := ticks(p)[belt]
	if v, ok := tick.Fields["acknowledged_reason"]; !ok || v != nil {
		t.Errorf("fields %v", tick.Fields)
	}
}

func TestLogInvoices_AppliedThroughApplyWithFilesAndNotesKept(t *testing.T) {
	e := newMateInvoiceEnv(t)
	s := e.threeInvoices(t)
	oil := e.job(t, e.starboard, "Oil and filter", 12)
	survey := mustRule(t, e, maintenanceRuleRequest{EquipmentID: &e.starboard.ID, Description: "Survey", IntervalMonths: iptr(12), FixedDueDate: "2026-11-01"})
	old := e.job(t, e.port, "Impeller", 12)
	e.done(t, old, "2026-11-03", nil)

	_, p := e.logInvoices(t, logArgs(t, []map[string]any{
		inv(s.port, "jobs", []string{old}), inv(s.stbd, "jobs", []string{oil, survey}),
	}, s.gen))
	msg := e.saveOnMessage(t, "Tap Apply.", p)
	want := []string{"Not on this card: generator.pdf.", "Not ticked: Port engine · Impeller, already done 3 Nov 2026."}

	applied, err := e.apply(msg.Proposals[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(applied.Notes, want) {
		t.Errorf("notes after apply %q", applied.Notes)
	}
	files := appliedFiles(t, applied)
	if len(files) != 2 || files[0]["status"] != proposalFileAttached || files[1]["status"] != proposalFileAttached {
		t.Errorf("files %v", files)
	}
	msgs, err := e.asst.ListMessages(e.conv.ID)
	if err != nil || !slices.Equal(msgs[0].Proposals[0].Notes, want) {
		t.Errorf("reload %v %+v", err, msgs)
	}
	entries, err := e.docs.ListMaintenanceLogEntries(maintenanceLogFilter{})
	if err != nil || len(entries) != 2 {
		t.Fatalf("entries %v %+v", err, entries)
	}
	for _, id := range []string{oil, survey} {
		eff, err := e.docs.ResolveMaintenanceRule(id)
		if err != nil || eff.LastDoneAt != "2026-10-05" {
			t.Errorf("%s last done %v %v", eff.Description, eff.LastDoneAt, err)
		}
	}
}

func TestProposalNotesColumnIsAddedToAnOlderTable(t *testing.T) {
	env := newProposalEnv(t)
	env.propose(t, `{"operations":[{"type":"maintenance_rule","action":"create","fields":{"description":"X","interval_months":12}}]}`)
	if _, err := env.asst.db.Exec(`ALTER TABLE assistant_message_proposals DROP COLUMN notes`); err != nil {
		t.Fatal(err)
	}
	if err := createAssistantProposalsSchema(env.asst.db); err != nil {
		t.Fatal(err)
	}
	msgs, err := env.asst.ListMessages(env.conv.ID)
	if err != nil || len(msgs[0].Proposals) != 1 || msgs[0].Proposals[0].Notes != nil {
		t.Fatalf("%v %+v", err, msgs)
	}
}

func TestLogInvoicesIsNotForOutsideAssistants(t *testing.T) {
	if lookupMateTool("log_invoices") == nil {
		t.Fatal("log_invoices is not registered")
	}
	if watchReviewReadTool("log_invoices") || alarmReviewReadTool("log_invoices") || mcpOffered("log_invoices") {
		t.Error("log_invoices belongs to the operator's chat alone")
	}
	if p, ok := mcpPolicyFor("log_invoices"); !ok || p.Status != mcpNever {
		t.Errorf("mcp policy %+v %v", p, ok)
	}
}

// ── a card from either tool ─────────────────────────────────────────────

func TestDraftCheck_EitherProposalToolMakesACard(t *testing.T) {
	call := func(tool, err string) mateRunCall {
		c := mateRunCall{call: openRouterToolCall{Function: openRouterToolCallFunction{Name: tool}}, err: err}
		if err == "" {
			c.result = `{"proposal":{"id":"p","status":"pending","ops":[{"type":"maintenance_rule","action":"create"}]}}`
		}
		return c
	}
	refused := call("log_invoices", "left off")
	// A fact the skipper asked for is kept at once: its card has no Apply.
	kept := call("remember_fact", "")
	kept.result = `{"saved":true,"proposal":{"id":"k","status":"applied","ops":[{"type":"memory","action":"create"}]}}`
	for name, c := range map[string]struct {
		run  mateRunRecord
		want bool
	}{
		"only log_invoices refused":   {mateRunRecord{refused}, true},
		"then propose_changes":        {mateRunRecord{refused, call("propose_changes", "")}, false},
		"then log_invoices":           {mateRunRecord{refused, call("log_invoices", "")}, false},
		"propose refused, log ok":     {mateRunRecord{call("propose_changes", "no"), call("log_invoices", "")}, false},
		"then save_place":             {mateRunRecord{refused, call("save_place", "")}, false},
		"then a fact's card":          {mateRunRecord{refused, call("remember_fact", "")}, false},
		"then a kept fact":            {mateRunRecord{refused, kept}, true},
		"a fact's card, none refused": {mateRunRecord{call("remember_fact", "")}, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := c.run.noCard(); got != c.want {
				t.Errorf("noCard %v", got)
			}
			triggers, instruction := assistantToolDeps{}.checkDraftTriggers("Tap Apply to save them.", c.run)
			if slices.Contains(triggers, "proposal card claim") != c.want {
				t.Errorf("triggers %v", triggers)
			}
			if c.want && !strings.Contains(instruction, "no card exists") {
				t.Errorf("instruction %s", instruction)
			}
		})
	}
}

func TestAssistantBudget_ADifferentRefusalOfLogInvoicesIsProgress(t *testing.T) {
	rounds := assistantMaxToolFailures + assistantMaxStalledRounds
	var responses []*http.Response
	for i := range rounds {
		responses = append(responses, toolCallResponse(t, fmt.Sprintf("p%d", i), "log_invoices", fmt.Sprintf(`{"left_out":["%d"]}`, i), openRouterUsage{}))
	}
	doer := queued(append(responses, finalResponse(t, "nothing was proposed", "m", openRouterUsage{}))...)
	tools := &refusingTools{reasons: []string{"a", "b", "c", "d"}}
	emit, _ := recordingEmitter()
	runner := &assistantRunner{doer: doer, apiKey: "k", model: "m", tools: tools, emit: emit}
	if _, err := runner.run(context.Background(), "system", "", nil); err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(doer.requests) != rounds+1 {
		t.Fatalf("%d requests, want %d", len(doer.requests), rounds+1)
	}
}
