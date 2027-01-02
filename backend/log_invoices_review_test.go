package main

import (
	"slices"
	"strings"
	"testing"
)

// The second review of log_invoices (ADR 0326).

func TestLogInvoices_AReadInvoiceWithNoDateStillNeedsAMention(t *testing.T) {
	e := newMateInvoiceEnv(t)
	s := e.threeInvoices(t)
	e.doer.reply = func(int, string) (string, error) {
		return `{"fields":{"who":"Example Diesel"},"hours_printed":[],"missing":{}}`, nil
	}
	undated := uploadTextInvoice(t, "undated.pdf", []string{"Example Diesel Services - Tax Invoice INVNODATE", "Serviced the unit", "Thank you for your business, please pay within 14 days"})
	e.readInbox(t, undated)

	msg := e.logError(t, logArgs(t, []map[string]any{inv(s.port)}, s.stbd, s.gen))
	if !strings.Contains(msg, "undated.pdf, no date was read from it: list it in left_out") {
		t.Errorf("%s", msg)
	}
	e.logInvoices(t, logArgs(t, []map[string]any{inv(s.port)}, s.stbd, s.gen, undated))
}

func TestLogInvoices_AFileThatCantBeReadIsNotToldToBeReadAgain(t *testing.T) {
	e := newMateInvoiceEnv(t)
	for name, c := range map[string]struct{ id, why string }{
		"photo": {uploadForFiling(t, 91, nil), "is a photo"},
		"scan":  {uploadScannedPDF(t), "scanned PDF"},
	} {
		t.Run(name, func(t *testing.T) {
			e.readInbox(t, c.id)
			msg := e.logError(t, logArgs(t, []map[string]any{inv(c.id)}))
			for _, want := range []string{"can't be logged here", c.why, "left_out"} {
				if !strings.Contains(msg, want) {
					t.Errorf("want %q in %s", want, msg)
				}
			}
			if strings.Contains(msg, "read_inbox first") {
				t.Errorf("%s", msg)
			}
		})
	}
	if n := len(e.doer.bodies); n != 0 {
		t.Errorf("%d model calls", n)
	}
	unread := e.upload(t, "unread.pdf", "INVPORT", portSerial)
	msg := e.logError(t, logArgs(t, []map[string]any{inv(unread)}))
	for _, want := range []string{"read it with read_inbox first", "not_read", "left_out"} {
		if !strings.Contains(msg, want) {
			t.Errorf("want %q in %s", want, msg)
		}
	}
}

func TestLogInvoices_ASameDayJobWithHoursIsLeftAlone(t *testing.T) {
	e := newMateInvoiceEnv(t)
	s := e.threeInvoices(t)
	job := e.job(t, e.starboard, "Anode", 12)
	e.done(t, job, "2026-10-05", fptr(900))
	_, p := e.logInvoices(t, logArgs(t, []map[string]any{inv(s.stbd, "jobs", []string{job})}, s.port, s.gen))
	if len(ticks(p)) != 0 || !strings.Contains(strings.Join(p.Notes, "\n"), "Not ticked: Starboard engine · Anode, already done 5 Oct 2026.") {
		t.Errorf("%+v %q", p.Ops, p.Notes)
	}
}

func TestLogInvoices_AnUndatedJobWithAHigherReadingIsLeftAlone(t *testing.T) {
	// The starboard invoice prints 949 h; the port one has no single figure.
	for name, c := range map[string]struct {
		had    float64
		port   bool
		ticked bool
	}{
		"higher":      {had: 1000},
		"equal":       {had: 949, ticked: true},
		"lower":       {had: 900, ticked: true},
		"no readings": {had: 1000, port: true, ticked: true},
	} {
		t.Run(name, func(t *testing.T) {
			e := newMateInvoiceEnv(t)
			s := e.threeInvoices(t)
			item, file, others := e.starboard, s.stbd, []string{s.port, s.gen}
			if c.port {
				item, file, others = e.port, s.port, []string{s.stbd, s.gen}
			}
			job := e.job(t, item, "Anode", 12)
			if _, err := e.docs.SetMaintenanceRuleLastDoneCmd(e.deps.today, job, maintenanceLastDoneRequest{LastDoneHours: &c.had}); err != nil {
				t.Fatal(err)
			}
			_, p := e.logInvoices(t, logArgs(t, []map[string]any{inv(file, "jobs", []string{job})}, others...))
			noted := strings.Contains(strings.Join(p.Notes, "\n"), "Anode, it already has a higher reading.")
			if (len(ticks(p)) == 1) != c.ticked || noted == c.ticked {
				t.Errorf("%+v %q", p.Ops, p.Notes)
			}
		})
	}
}

func TestLogInvoices_ADatedJobWithAHigherReadingIsLeftAlone(t *testing.T) {
	// The job was last done before the invoice's 5 Oct 2026, which reads 949 h.
	for name, c := range map[string]struct {
		had              float64
		fixed, newMeter  bool
		wantCompleteTick bool
	}{
		"higher":             {had: 1000},
		"lower":              {had: 900, wantCompleteTick: true},
		"fixed date, higher": {had: 1000, fixed: true},
		// The new gauge reads lower, but the engine has done 2949 h.
		"meter replaced": {had: 1000, newMeter: true, wantCompleteTick: true},
	} {
		t.Run(name, func(t *testing.T) {
			e := newMateInvoiceEnv(t)
			s := e.threeInvoices(t)
			rule := maintenanceRuleRequest{EquipmentID: &e.starboard.ID, Description: "Anode", IntervalMonths: iptr(12)}
			if c.fixed {
				rule.FixedDueDate = "2026-11-01"
			}
			job := mustRule(t, e, rule)
			e.done(t, job, "2026-09-01", &c.had)
			if c.newMeter {
				if _, err := e.docs.RecordHourMeterReset(e.starboard.ID, 2000, 0, "2026-09-15"); err != nil {
					t.Fatal(err)
				}
			}
			_, p := e.logInvoices(t, logArgs(t, []map[string]any{inv(s.stbd, "jobs", []string{job})}, s.port, s.gen))
			done := len(ticks(p)) == 1 || slices.ContainsFunc(p.Ops, func(op changeOp) bool { return op.Fields["rule_id"] == job })
			noted := strings.Contains(strings.Join(p.Notes, "\n"), "Anode, it already has a higher reading.")
			if done != c.wantCompleteTick || noted == c.wantCompleteTick {
				t.Errorf("%+v %q", p.Ops, p.Notes)
			}
		})
	}
}

func TestLogInvoices_TheEarlierInvoiceTicksAJobTheLaterOneCannot(t *testing.T) {
	e := newMateInvoiceEnv(t)
	first := e.upload(t, "gen-first.pdf", "INVGEN", "ZZ0000000") // 5 Oct 2026, 673 h
	lines := mateInvoiceLines("INVGEN", "ZZ0000000")
	lines[2] = "15/09/2412/10/26555111222"
	second := uploadTextInvoice(t, "gen-second.pdf", lines)
	e.readInbox(t, first)
	e.readInbox(t, second)
	belt := e.job(t, e.gen, "Belt", 12)
	e.done(t, belt, "2026-09-01", fptr(600))
	for name, order := range map[string][]string{"early first": {first, second}, "late first": {second, first}} {
		t.Run(name, func(t *testing.T) {
			var given []map[string]any
			for _, id := range order {
				one := inv(id, "equipment_id", e.gen.ID, "jobs", []string{belt})
				if id == second {
					one["hours_operator_confirmed"] = 300
				}
				given = append(given, one)
			}
			_, p := e.logInvoices(t, logArgs(t, given))
			wantFields(t, ticks(p)[belt], map[string]any{"last_done_at": "2026-10-05"})
			if len(p.Notes) != 0 {
				t.Errorf("notes %v", p.Notes)
			}
		})
	}
}

func TestProposalHistoryBlockCarriesTheCardsNotes(t *testing.T) {
	block := assistantProposalHistoryBlock(assistantProposal{
		Status: assistantProposalPending,
		Ops:    []changeOp{{Description: "Log a service"}},
		Notes:  []string{"Not on this card: port.pdf.", "Not ticked: Belt, already done 3 Nov 2026."},
	})
	if !strings.HasSuffix(block, "- Log a service\nNot on this card: port.pdf. Not ticked: Belt, already done 3 Nov 2026.") {
		t.Errorf("%q", block)
	}
}
