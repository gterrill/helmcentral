package main

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// What a proposal beside an Inbox invoice is held to, and what its card says
// (ADR 0326).

func ruleTick(id string, fields map[string]any) changeOp {
	return changeOp{Type: "maintenance_rule", Action: "update", ID: id, Fields: fields}
}

func mustRule(t *testing.T, e *mateInvoiceEnv, req maintenanceRuleRequest) string {
	t.Helper()
	r, err := e.docs.CreateMaintenanceRuleCmd(req)
	if err != nil {
		t.Fatal(err)
	}
	return r.ID
}

func TestProposeInvoiceTick_RefusesAFixedDateOrAcknowledgedJob(t *testing.T) {
	e := newMateInvoiceEnv(t)
	port := e.upload(t, "port.pdf", "INVPORT", portSerial)
	e.readInbox(t, port)
	fixed := mustRule(t, e, maintenanceRuleRequest{EquipmentID: &e.port.ID, Description: "Survey", FixedDueDate: "2027-01-01"})
	acked := mustRule(t, e, maintenanceRuleRequest{EquipmentID: &e.port.ID, Description: "Belt", IntervalMonths: iptr(12)})
	if _, err := e.docs.AcknowledgeMaintenanceRuleCmd(acked, "waiting on parts"); err != nil {
		t.Fatal(err)
	}
	other := mustRule(t, e, maintenanceRuleRequest{EquipmentID: &e.gen.ID, Description: "Survey", FixedDueDate: "2027-01-01"})
	entry := entryOp(e.port.ID, port, "2026-10-05", 1001.5)
	date := func() map[string]any { return map[string]any{"last_done_at": "2026-10-05"} }
	with := func(k string, v any) map[string]any { m := date(); m[k] = v; return m }

	for name, c := range map[string]struct {
		op   changeOp
		want string // empty: proposed
	}{
		"fixed date":               {ruleTick(fixed, date()), "give its rule_id on a log entry instead"},
		"fixed date, reading only": {ruleTick(fixed, map[string]any{"last_done_meter_reading": float64(965)}), "give its rule_id on a log entry instead"},
		"acknowledged":             {ruleTick(acked, date()), "acknowledged_reason: null"},
		"acknowledged, new reason": {ruleTick(acked, with("acknowledged_reason", "still waiting")), "acknowledged_reason: null"},
		"acknowledged, cleared":    {ruleTick(acked, with("acknowledged_reason", nil)), ""},
		"acknowledged, blanked":    {ruleTick(acked, with("acknowledged_reason", " ")), ""},
		"fixed date, no invoice":   {ruleTick(other, date()), ""},
		"fixed date, not a tick":   {ruleTick(fixed, map[string]any{"description": "Hull survey"}), ""},
	} {
		t.Run(name, func(t *testing.T) {
			if c.want == "" {
				runPropose(t, e.deps, opsArgs(entry, c.op))
				return
			}
			if msg := proposeError(t, e.deps, opsArgs(entry, c.op)); !strings.Contains(msg, c.want) {
				t.Errorf("%s", msg)
			}
		})
	}
}

func TestProposeRuleUpdate_SaysTheHoursStayWhenOnlyTheDateMoves(t *testing.T) {
	e := newMateInvoiceEnv(t)
	if _, err := e.docs.RecordHourMeterReset(e.gen.ID, 500, 0, "2025-01-01"); err != nil {
		t.Fatal(err)
	}
	read := mustRule(t, e, maintenanceRuleRequest{EquipmentID: &e.gen.ID, Description: "Oil", IntervalHours: fptr(250), IntervalMonths: iptr(12)})
	at := "2026-01-26"
	if _, err := e.docs.SetMaintenanceRuleLastDoneCmd(e.deps.today, read, maintenanceLastDoneRequest{LastDoneAt: &at, LastDoneHours: fptr(700)}); err != nil {
		t.Fatal(err)
	}
	unread := mustRule(t, e, maintenanceRuleRequest{EquipmentID: &e.gen.ID, Description: "Belt", IntervalHours: fptr(250)})
	calendar := mustRule(t, e, maintenanceRuleRequest{EquipmentID: &e.gen.ID, Description: "Zinc", IntervalMonths: iptr(12)})
	date := func(extra map[string]any) map[string]any {
		m := map[string]any{"last_done_at": "2026-10-05"}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	// No figure: the reading a stored baseline came from can't be worked back.
	const stays = "This job also counts hours, and those stay as they were until you add the reading."
	for name, c := range map[string]struct {
		op   changeOp
		want string
	}{
		"has a reading":      {ruleTick(read, date(nil)), stays},
		"no reading":         {ruleTick(unread, date(nil)), "This job also counts hours, and it has no reading yet."},
		"calendar only":      {ruleTick(calendar, date(nil)), ""},
		"reading given":      {ruleTick(read, date(map[string]any{"last_done_meter_reading": float64(949)})), ""},
		"hours removed":      {ruleTick(read, date(map[string]any{"interval_hours": nil})), ""},
		"hours added":        {ruleTick(calendar, date(map[string]any{"interval_hours": float64(100)})), "This job also counts hours, and it has no reading yet."},
		"not a last done at": {ruleTick(read, map[string]any{"description": "Oil and filter"}), ""},
	} {
		t.Run(name, func(t *testing.T) {
			if got := notesOf(t, runPropose(t, e.deps, opsArgs(c.op)).Ops[0]); got != c.want {
				t.Errorf("notes %q, want %q", got, c.want)
			}
		})
	}
}

func TestProposeRuleUpdate_SaysOnlyTheOldDateItReplaces(t *testing.T) {
	e := newMateInvoiceEnv(t)
	rule := mustRule(t, e, maintenanceRuleRequest{EquipmentID: &e.gen.ID, Description: "Oil", IntervalHours: fptr(250)})
	at := "2026-01-26"
	if _, err := e.docs.SetMaintenanceRuleLastDoneCmd(e.deps.today, rule, maintenanceLastDoneRequest{LastDoneAt: &at, LastDoneHours: fptr(700)}); err != nil {
		t.Fatal(err)
	}
	// A new meter since: 700 h less its offset is not what the old one showed.
	if _, err := e.docs.RecordHourMeterReset(e.gen.ID, 900, 0, "2025-01-01"); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		fields map[string]any
		was    string // empty: nothing replaced
	}{
		"date and reading": {map[string]any{"last_done_at": "2026-10-05", "last_done_meter_reading": float64(49)}, "(was 26 Jan 2026)"},
		"reading only":     {map[string]any{"last_done_meter_reading": float64(49)}, ""},
		"same date":        {map[string]any{"last_done_at": at, "last_done_meter_reading": float64(49)}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			got := runPropose(t, e.deps, opsArgs(ruleTick(rule, c.fields))).Ops[0].Description
			if c.was == "" && strings.Contains(got, "(was") || c.was != "" && !strings.HasSuffix(got, c.was) {
				t.Errorf("line %q, want %q", got, c.was)
			}
		})
	}
}

func TestProposeLogEntry_AnInvoiceForAJobWithNoEquipmentHoldsNoOtherJob(t *testing.T) {
	e := newMateInvoiceEnv(t)
	file := e.upload(t, "survey.pdf", "INVSURVEY", "ZZ0000000")
	e.readInbox(t, file)
	done := mustRule(t, e, maintenanceRuleRequest{Description: "Safety certificate", IntervalMonths: iptr(12)})
	fixed := mustRule(t, e, maintenanceRuleRequest{Description: "Registration", FixedDueDate: "2027-01-01"})
	acked := mustRule(t, e, maintenanceRuleRequest{Description: "Insurance", IntervalMonths: iptr(12)})
	if _, err := e.docs.AcknowledgeMaintenanceRuleCmd(acked, "waiting on a quote"); err != nil {
		t.Fatal(err)
	}
	entry := changeOp{Type: "maintenance_log", Action: "create", Fields: map[string]any{
		"rule_id": done, "performed_at": "2026-10-05", "inbox_file_ids": []any{file},
	}}
	for name, id := range map[string]string{"fixed date": fixed, "acknowledged": acked} {
		t.Run(name, func(t *testing.T) {
			runPropose(t, e.deps, opsArgs(entry, ruleTick(id, map[string]any{"last_done_at": "2026-10-05"})))
		})
	}
}

func TestProposeLogEntry_DisputedHoursCannotComeThroughASecondEntry(t *testing.T) {
	e := newMateInvoiceEnv(t)
	port := e.upload(t, "port.pdf", "INVPORT", portSerial)
	e.readInbox(t, port)
	belt := mustRule(t, e, maintenanceRuleRequest{EquipmentID: &e.port.ID, Description: "Belt", IntervalMonths: iptr(12)})
	entry := func(confirmed float64) changeOp {
		o := entryOp(e.port.ID, port, "2026-10-05", 1001.5)
		if confirmed != 0 {
			o.Fields["meter_reading"], o.Fields["hours_confirmed"] = confirmed, true
		}
		return o
	}
	second := func(item string, meter float64) changeOp {
		fields := map[string]any{"equipment_id": item, "performed_at": "2026-10-05"}
		if meter != 0 {
			fields["meter_reading"] = meter
		}
		return changeOp{Type: "maintenance_log", Action: "create", Fields: fields}
	}
	byRule := changeOp{Type: "maintenance_log", Action: "create", Fields: map[string]any{"rule_id": belt, "performed_at": "2026-10-05", "meter_reading": float64(965)}}

	for name, c := range map[string]struct {
		ops     []changeOp
		refused bool
	}{
		"hours in dispute":    {[]changeOp{entry(0), second(e.port.ID, 965)}, true},
		"second entry first":  {[]changeOp{second(e.port.ID, 965), entry(0)}, true},
		"by rule_id":          {[]changeOp{entry(0), byRule}, true},
		"the other figure":    {[]changeOp{entry(965), second(e.port.ID, 935)}, true},
		"the confirmed one":   {[]changeOp{entry(965), second(e.port.ID, 965)}, false},
		"no reading":          {[]changeOp{entry(0), second(e.port.ID, 0)}, false},
		"another item":        {[]changeOp{entry(0), second(e.gen.ID, 965)}, false},
		"no invoice anywhere": {[]changeOp{second(e.port.ID, 965)}, false},
	} {
		t.Run(name, func(t *testing.T) {
			if !c.refused {
				runPropose(t, e.deps, opsArgs(c.ops...))
				return
			}
			if msg := proposeError(t, e.deps, opsArgs(c.ops...)); !strings.Contains(msg, "maintenance_log") || !strings.Contains(msg, "leave meter_reading out") {
				t.Errorf("%s", msg)
			}
		})
	}
}

func TestProposeLogEntry_SaysFirstWhenOnlyPartOfTheInvoiceWasRead(t *testing.T) {
	e := newMateInvoiceEnv(t)
	long := uploadTextInvoice(t, "long.pdf", append(mateInvoiceLines("INVPORT", portSerial), longInvoiceLines("Part", 1800)...))
	if _, out := e.readInbox(t, long); out["partly_read"] == nil {
		t.Fatalf("not partly read: %v", out)
	}
	p := runPropose(t, e.deps, opsArgs(entryOp(e.port.ID, long, "2026-10-05", 1001.5)))
	want := "Only the first part of the invoice was read, so check the figures against the PDF."
	if got := p.Ops[0].Notes; len(got) == 0 || got[0] != want {
		t.Errorf("notes %q", got)
	}
}

func TestProposeLogEntry_SaysWhatItLeftOutOrChanged(t *testing.T) {
	e := newMateInvoiceEnv(t)
	gen := e.upload(t, "gen.pdf", "INVGEN", "GN7712345")
	e.readInbox(t, gen)
	notes := func(who string) []string {
		op := entryOp(e.gen.ID, gen, "2026-10-05", 503)
		op.Fields["who"] = who
		if who == "" {
			delete(op.Fields, "who")
		}
		return runPropose(t, e.deps, opsArgs(op)).Ops[0].Notes
	}
	const hours = "The invoice says 673 h, but the hours are blank."
	const by = "The invoice says the work was done by Example Diesel."
	if got := notes("  example   DIESEL "); !slices.Contains(got, hours) || slices.Contains(got, by) {
		t.Errorf("same who: %q", got)
	}
	for _, who := range []string{"Harbour Marine", ""} {
		if got := notes(who); !slices.Contains(got, by) {
			t.Errorf("who %q: %q", who, got)
		}
	}

	// An invoice that names nobody has nothing to differ from.
	e.doer.reply = func(int, string) (string, error) {
		return `{"fields":{"performed_at":"2026-10-20","cost":503,"currency":"AUD"},"hours_printed":[],"missing":{}}`, nil
	}
	bare := e.upload(t, "bare.pdf", "INVBARE", "GN7712345")
	e.readInbox(t, bare)
	got := notesOf(t, runPropose(t, e.deps, opsArgs(entryOp(e.gen.ID, bare, "2026-10-05", 503))).Ops[0])
	if strings.Contains(got, "done by") || strings.Contains(got, "hours are blank") {
		t.Errorf("bare: %q", got)
	}
}

func TestApplyProposal_AnAttachedFileLeftInTheInboxSaysSo(t *testing.T) {
	for name, gone := range map[string]bool{"row still there": false, "row gone": true} {
		t.Run(name, func(t *testing.T) {
			e := newMateInvoiceEnv(t)
			p, _, _ := threeInvoices(t, e)
			prev := inboxRemoveItem
			inboxRemoveItem = func(s *inboxStore, item inboxItem) error {
				if item.Filename != "port.pdf" {
					return prev(s, item)
				}
				if gone {
					if err := prev(s, item); err != nil {
						return err
					}
				}
				return errors.New("disk trouble")
			}
			t.Cleanup(func() { inboxRemoveItem = prev })
			woken := 0
			prevWake := documentIndexerWake
			documentIndexerWake = func() { woken++ }
			t.Cleanup(func() { documentIndexerWake = prevWake })

			applied, err := e.apply(p.ID)
			if err != nil {
				t.Fatal(err)
			}
			port := appliedFiles(t, applied)[0]
			if port["status"] != "attached" || port["document_id"] == "" {
				t.Fatalf("%v", port)
			}
			if gone {
				if port["reason"] != nil {
					t.Errorf("reason %v", port["reason"])
				}
			} else if port["reason"] != "It is still in the Inbox, so delete it there." {
				t.Errorf("reason %v", port["reason"])
			}
			if woken != 3 {
				t.Errorf("indexer woken %d times for 3 documents", woken)
			}
		})
	}
}

func TestProposeLogEntry_ReadAgainWhenTheRecordedSerialsChanged(t *testing.T) {
	e := newMateInvoiceEnv(t)
	gen := e.upload(t, "gen.pdf", "INVGEN", "GN7712345")
	raw, _ := e.readInbox(t, gen)
	if strings.Contains(raw, "serials") {
		t.Errorf("the chat sees the stored hash: %s", raw)
	}
	op := entryOp(e.gen.ID, gen, "2026-10-05", 503)
	// An item with no serial changes nothing about the match.
	e.equipment(t, equipmentItem{Name: "Watermaker"})
	runPropose(t, e.deps, opsArgs(op))

	moved := e.port
	moved.Serial = "GN7712345"
	if _, err := e.docs.UpdateEquipment(e.port.ID, moved); err != nil {
		t.Fatal(err)
	}
	msg := proposeError(t, e.deps, opsArgs(op))
	if !strings.Contains(msg, "serial numbers have changed") || !strings.Contains(msg, "read_inbox") {
		t.Errorf("%s", msg)
	}
	asked := e.doer.calls()
	e.readInbox(t, gen)
	if e.doer.calls() != asked {
		t.Errorf("paid for the read twice: %d", e.doer.calls())
	}
	if msg := proposeError(t, e.deps, opsArgs(op)); !strings.Contains(msg, "belongs to Port engine") {
		t.Errorf("after reading again: %s", msg)
	}
}

func TestApplyProposal_ASerialRecordedSinceMakesItStaleInPlainWords(t *testing.T) {
	e := newMateInvoiceEnv(t)
	p, _, _ := threeInvoices(t, e)
	gen := e.gen
	gen.Serial = "GN7712345"
	if _, err := e.docs.UpdateEquipment(gen.ID, gen); err != nil {
		t.Fatal(err)
	}
	_, err := e.apply(p.ID)
	if !errors.Is(err, errAssistantProposalStale) {
		t.Fatalf("%v", err)
	}
	want := "The recorded serial numbers have changed since Mate read port.pdf, so nothing was applied."
	got, gerr := e.asst.GetProposal(p.ID)
	if gerr != nil || got.Status != assistantProposalStale || got.StaleReason != want || err.Error() != want {
		t.Errorf("%v %q %q %v", gerr, got.Status, got.StaleReason, err)
	}
	if c := e.counts(t); c.entries != 0 {
		t.Errorf("entries %d", c.entries)
	}
}
