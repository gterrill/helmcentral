package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Fixes from a live trial of Mate logging services from Inbox invoices
// (ADR 0326). Every figure here is made up.

// ── one database file, however its path is written ──────────────────────

func checkStoresShareOneFile(t *testing.T, path string) {
	t.Helper()
	docs, err := newDocumentStore(path)
	if err != nil {
		t.Fatalf("newDocumentStore: %v", err)
	}
	t.Cleanup(func() { _ = docs.Close() })
	inbox, err := newInboxStore(path)
	if err != nil {
		t.Fatalf("newInboxStore: %v", err)
	}
	t.Cleanup(func() { _ = inbox.Close() })
	if err := checkInboxStore(inbox, docs); err != nil {
		t.Error(err)
	}
}

func TestInboxStorePathThroughASymlinkedDirectory(t *testing.T) {
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	checkStoresShareOneFile(t, filepath.Join(link, "helmcentral.sqlite"))
}

func TestInboxStoreRelativePath(t *testing.T) {
	t.Chdir(t.TempDir())
	checkStoresShareOneFile(t, "helmcentral.sqlite")
}

// ── hours printed apart from their label ────────────────────────────────

func headerHoursLines(labels, figureLine string) []string {
	return []string{
		"Example Diesel Services - Tax Invoice INVHRS",
		labels,
		"M/V EXAMPLE            MARINE         CASH SALE                 " + figureLine,
		"Serviced the port engine",
		"@ 965 hrs",
	}
}

// readHeaderHours reads an invoice of lines, for which Mate answers hours.
func readHeaderHours(t *testing.T, hours string, lines []string) (string, map[string]any) {
	t.Helper()
	return readHeaderHoursCosting(t, "100", hours, lines)
}

// readHeaderHoursCosting is readHeaderHours with the cost Mate answers too.
func readHeaderHoursCosting(t *testing.T, cost, hours string, lines []string) (string, map[string]any) {
	t.Helper()
	e := newMateInvoiceEnv(t)
	e.doer.reply = func(int, string) (string, error) {
		return mateInvoiceReply("INVHRS", hours, cost), nil
	}
	return e.readInbox(t, uploadTextInvoice(t, "hrs.pdf", lines))
}

const headerLabels = "Cust Ord NO:HRS:Currency:"

func TestReadInboxHeaderHoursThatDisagreeAreBothShown(t *testing.T) {
	raw, got := readHeaderHours(t, "[965,965]", headerHoursLines(headerLabels, "935 AUD"))
	if fmt.Sprint(got["hours_printed"]) != "[965 935]" || got["hours"] != nil {
		t.Errorf("%s", raw)
	}
}

// One model listed no hours at all, so the header's figure looked undisputed.
func TestReadInboxHoursTheModelMissedAreReadFromTheNotes(t *testing.T) {
	for _, line := range []string{"@ 965 hrs", "Hrs: 965 Hrs", "Hrs:965"} {
		t.Run(line, func(t *testing.T) {
			lines := headerHoursLines(headerLabels, "935 AUD")
			lines[len(lines)-1] = line
			raw, got := readHeaderHours(t, "[]", lines)
			if fmt.Sprint(got["hours_printed"]) != "[935 965]" || got["hours"] != nil {
				t.Errorf("%s", raw)
			}
		})
	}
}

// A figure only the notes give could be anything timed, so it can cast doubt on
// another but never stand as the reading by itself.
func TestReadInboxNotedHoursAloneAreNotTheReading(t *testing.T) {
	raw, got := readHeaderHours(t, "[]", []string{"Example Diesel Services - Tax Invoice INVHRS", headerLabels, "M/V EXAMPLE  CASH SALE  AUD", "Hrs: 4.5"})
	if got["hours"] != nil || got["hours_printed"] != nil {
		t.Errorf("%s", raw)
	}
}

func TestReadInboxReportsWhatItSpent(t *testing.T) {
	e := newMateInvoiceEnv(t)
	e.deps.searchUsage = &assistantUsageSink{}
	id := e.upload(t, "port.pdf", "INVPORT", portSerial)
	e.readInbox(t, id)
	if got := e.deps.drainUsage(); got.Cost == 0 {
		t.Errorf("the read's cost isn't in the reply's: %+v", got)
	}
	e.readInbox(t, id)
	if got := e.deps.drainUsage(); got.Cost != 0 {
		t.Errorf("a stored read cost %v", got.Cost)
	}
}

func TestNotedHoursTakesOnlyALabelledFigure(t *testing.T) {
	for text, want := range map[string]string{
		"change @ 949 hrs":       "[949]",
		"@ 949.5 hours":          "[949.5]",
		"Hrs: 949 Hrs @ 949 hrs": "[949]",
		"Labour 4 hrs":           "[]",
		"Labour @ 4 hrs":         "[]",
		"Labor Hrs: 4.5":         "[]",
		"Travel time Hrs: 2":     "[]",
		"Labour @ 95.50":         "[]",
		"@ 1,949 hrs":            "[]",
		"@ 949.55 hrs":           "[]",
		"@ 100001 hrs":           "[]",
		"HRS:Currency: 949":      "[]",
	} {
		if got := fmt.Sprint(notedHours([]string{headerLabels + "\n" + text})); got != want {
			t.Errorf("%q: %s, want %s", text, got, want)
		}
	}
	if got := notedHours([]string{"@ 949 hrs"}); got != nil {
		t.Errorf("no header labels: %v, want none", got)
	}
}

func TestSameSupplierIgnoresSpacingAndPunctuation(t *testing.T) {
	if !sameSupplier("Example Diesel Pty. Ltd.Townsville", "example diesel Pty Ltd Townsville") {
		t.Error("a missing space made another supplier")
	}
	if sameSupplier("Example Diesel", "Example Marine") {
		t.Error("two suppliers were taken for one")
	}
}

func TestReadInboxHeaderHoursThatAgreeAreSet(t *testing.T) {
	for _, hours := range []string{"[965]", "[]"} {
		t.Run(hours, func(t *testing.T) {
			raw, got := readHeaderHours(t, hours, headerHoursLines("Cust Ord NO: hrs  CURRENCY", "965 AUD"))
			if got["hours"] != float64(965) || fmt.Sprint(got["hours_printed"]) != "[965]" {
				t.Errorf("%s", raw)
			}
		})
	}
}

func TestReadInboxHeaderHoursNeedTheLabels(t *testing.T) {
	raw, got := readHeaderHours(t, "[965]", headerHoursLines("Cust Ord NO: Currency:", "935 AUD"))
	if got["hours"] != float64(965) {
		t.Errorf("%s", raw)
	}
}

func TestReadInboxHeaderHoursSeveralCandidatesAreUnclear(t *testing.T) {
	lines := append(headerHoursLines(headerLabels, "935 AUD"), "Deposit 500 AUD")
	raw, got := readHeaderHours(t, "[965]", lines)
	if fmt.Sprint(got["hours_printed"]) != "[965]" || got["hours"] != nil || got["hours_unclear"] != true {
		t.Errorf("%s", raw)
	}
	if missing, _ := got["missing"].(map[string]any); !strings.Contains(fmt.Sprint(missing["hours"]), "header") {
		t.Errorf("%s", raw)
	}
}

func TestReadInboxHeaderHoursAndTheTotal(t *testing.T) {
	blank := append(headerHoursLines(headerLabels, "AUD"), "Total 620 AUD")
	for name, c := range map[string]struct {
		cost, hours string
		lines       []string
		want        any
		printed     string
		unclear     bool
	}{
		"the total is not hours":         {cost: "620", hours: "[]", lines: blank, printed: "<nil>"},
		"a reading beside the total":     {cost: "620", hours: "[]", lines: append(headerHoursLines(headerLabels, "965 AUD"), "Total 620 AUD"), want: float64(965), printed: "[965]"},
		"no cost to tell them apart":     {cost: "null", hours: "[]", lines: blank, printed: "<nil>", unclear: true},
		"no cost, and Mate read another": {cost: "null", hours: "[965]", lines: blank, printed: "[965]", unclear: true},
		"no cost, but Mate read it too":  {cost: "null", hours: "[965]", lines: headerHoursLines(headerLabels, "965 AUD"), want: float64(965), printed: "[965]"},
	} {
		t.Run(name, func(t *testing.T) {
			raw, got := readHeaderHoursCosting(t, c.cost, c.hours, c.lines)
			if got["hours"] != c.want || fmt.Sprint(got["hours_printed"]) != c.printed || (got["hours_unclear"] == true) != c.unclear {
				t.Errorf("%s", raw)
			}
		})
	}
}

func TestHeaderHoursTakesNoPrice(t *testing.T) {
	for text, want := range map[string]string{
		"935 AUD":          "[935]",
		"935.5 AUD":        "[935.5]",
		"935 AUD 935 AUD":  "[935]",
		"935 AUD 500 USD":  "[935 500]",
		"1234.50 AUD":      "[]",
		"1,234 AUD":        "[]",
		"1 234 AUD":        "[]",
		"$935 AUD":         "[]",
		"$ 935 AUD":        "[]",
		"100001 AUD":       "[]",
		"935 AUDIT":        "[]",
		"935AUD":           "[]",
		"935 QSB":          "[]",
		"Total: 12.25 AUD": "[]",
	} {
		if got := fmt.Sprint(headerHours([]string{headerLabels + "\n" + text}, nil)); got != want {
			t.Errorf("%q: %s, want %s", text, got, want)
		}
	}
}

// ── a two-digit year is never year first ────────────────────────────────

func TestReadInvoiceTwoDigitYearIsNeverReadYearFirst(t *testing.T) {
	cases := []struct {
		name, performed, printed string
		want                     any
		reason                   string
	}{
		{"day first only", "2020-10-26", "20/10/26", "2026-10-20", ""},
		{"dots", "2020-10-26", "20.10.26", "2026-10-20", ""},
		{"year-first reading in the future", "2028-10-26", "28/10/26", "2026-10-28", ""},
		{"printed year first, dashes", "2026-10-20", "26-10-20", nil, "26-10-20 can be read more than one way"},
		{"printed year first, slashes", "2026-10-20", "26/10/20", nil, "26/10/20 can be read more than one way"},
		{"one day either way round", "2026-10-26", "26/10/26", "2026-10-26", ""},
		{"two readings", "2003-04-26", "03/04/26", nil, "03/04/26 can be read more than one way"},
		{"same either way", "2005-05-26", "05-05-26", "2026-05-05", ""},
		{"neither reading", "2028-12-26", "28/12/26", nil, "year first"},
		{"right already", "2026-10-20", "20/10/26", "2026-10-20", ""},
		{"mixed separators are left", "2020-10-26", "20/10-26", "2020-10-26", ""},
		{"four-digit year is left", "2020-10-26", "20/10/2026", "2020-10-26", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			reply := fmt.Sprintf(`{"fields":{"performed_at":%q},"date_as_printed":%q,"date_basis":"invoice"}`, c.performed, c.printed)
			_, body := readWith(t, reply)
			if got := fieldsOf(body)["performed_at"]; got != c.want {
				t.Errorf("date %v, want %v (%v)", got, c.want, body)
			}
			if c.reason != "" && !strings.Contains(fmt.Sprint(missingOf(body)["performed_at"]), c.reason) {
				t.Errorf("reason %v", missingOf(body))
			}
		})
	}
}

func TestReadInboxGluedWorkDateStillWinsAfterAYearFirstDate(t *testing.T) {
	e := newMateInvoiceEnv(t)
	e.doer.reply = func(int, string) (string, error) {
		return `{"fields":{"performed_at":"2020-10-26"},"date_as_printed":"20/10/26","date_basis":"invoice"}`, nil
	}
	lines := mateInvoiceLines("INVGLUE", "KX0000000")
	lines[2] = "15/09/2412/10/26555111222"
	raw, got := e.readInbox(t, uploadTextInvoice(t, "glued.pdf", lines))
	if got["performed_at"] != "2026-10-12" || got["invoice_date_replaced"] != "2026-10-20" {
		t.Errorf("%s", raw)
	}
}

func TestInvoicePromptSaysATwoDigitYearIsNeverFirst(t *testing.T) {
	for _, want := range []string{"two-digit year is never year first", "label and its figure apart"} {
		if !strings.Contains(inboxInvoicePrompt, want) {
			t.Errorf("the prompt lacks %q", want)
		}
	}
}

// ── which reads are kept ────────────────────────────────────────────────

const replyGivingNothing = `{"fields":{"performed_at":null,"who":"[removed]","cost":null,"currency":"AUD","description":""},"equipment_hint":"Example","hours_printed":[]}`

func TestReadInboxKeepsTheBoatsFactsWhenTheReplyGivesNothing(t *testing.T) {
	e := newMateInvoiceEnv(t)
	e.doer.reply = func(int, string) (string, error) { return replyGivingNothing, nil }
	id := uploadTextInvoice(t, "port.pdf", append(mateInvoiceLines("INVPORT", portSerial), headerLabels, "935 AUD"))
	e.readInbox(t, id)
	got := notesOf(t, runPropose(t, e.deps, opsArgs(entryOp(e.port.ID, id, "2026-10-05", 100))).Ops[0])
	for _, want := range []string{"Matched by the serial number on the invoice.", "The hours on the invoice couldn't be read clearly"} {
		if !strings.Contains(got, want) {
			t.Errorf("notes %q lack %q", got, want)
		}
	}
	msg := proposeError(t, e.deps, opsArgs(entryOp(e.starboard.ID, id, "2026-10-05", 100)))
	if !strings.Contains(msg, "belongs to Port engine") {
		t.Errorf("%s", msg)
	}
}

func TestReadInboxAReplyThatGivesNothingReplacesAnOlderModelsRead(t *testing.T) {
	e := newMateInvoiceEnv(t)
	id := e.upload(t, "port.pdf", "INVPORT", portSerial)
	e.readInbox(t, id)
	globalInboxMate.readiness = func() (assistantReadiness, string, error) {
		return assistantReadiness{Enabled: true, Configured: true, Model: "chat/model", DocumentModel: "other/model"}, "test-key", nil
	}
	globalInboxMate.forget()
	e.doer.reply = func(int, string) (string, error) { return replyGivingNothing, nil }
	e.readInbox(t, id)
	op := entryOp(e.port.ID, id, "2026-10-05", 100)
	op.Fields["who"] = "Harbour Marine"
	if got := notesOf(t, runPropose(t, e.deps, opsArgs(op)).Ops[0]); strings.Contains(got, "Example Diesel") {
		t.Errorf("notes still come from the older read: %q", got)
	}
}

func TestReadInboxAsksAgainAfterAReplyThatGivesNothing(t *testing.T) {
	e := newMateInvoiceEnv(t)
	good := e.doer.reply
	e.doer.reply = func(int, string) (string, error) { return replyGivingNothing, nil }
	id := e.upload(t, "port.pdf", "INVPORT", portSerial)
	_, got := e.readInbox(t, id)
	if match, _ := got["equipment_match"].(map[string]any); match["id"] != e.port.ID {
		t.Errorf("the reply wasn't returned: %v", got)
	}
	e.doer.reply = good
	if _, got := e.readInbox(t, id); got["who"] != "Example Diesel" || e.doer.calls() != 2 {
		t.Errorf("not asked again: %v calls %d", got, e.doer.calls())
	}
	if e.readInbox(t, id); e.doer.calls() != 2 {
		t.Errorf("a useful reply wasn't kept: calls %d", e.doer.calls())
	}
}

func TestReadInboxKeepsAReplyThatGivesOnlyHours(t *testing.T) {
	e := newMateInvoiceEnv(t)
	e.doer.reply = func(int, string) (string, error) { return `{"hours_printed":[12]}`, nil }
	id := e.upload(t, "port.pdf", "INVPORT", portSerial)
	e.readInbox(t, id)
	if e.readInbox(t, id); e.doer.calls() != 1 {
		t.Errorf("calls %d", e.doer.calls())
	}
}

func TestReadInboxAsksAgainWhenTheDocumentModelChanged(t *testing.T) {
	e := newMateInvoiceEnv(t)
	id := e.upload(t, "port.pdf", "INVPORT", portSerial)
	e.readInbox(t, id)

	globalInboxMate.readiness = func() (assistantReadiness, string, error) {
		return assistantReadiness{Enabled: true, Configured: true, Model: "chat/model", DocumentModel: "other/model"}, "test-key", nil
	}
	globalInboxMate.forget()
	e.readInbox(t, id)
	if e.readInbox(t, id); e.doer.calls() != 2 {
		t.Fatalf("calls %d, want one for each model", e.doer.calls())
	}

	withMateOff(t)
	if raw, got := e.readInbox(t, id); got["who"] != "Example Diesel" || got["not_read"] != nil {
		t.Errorf("Mate off: %s", raw)
	}
}

// ── a serial recorded on the same card ──────────────────────────────────

func TestProposeLogEntry_ASerialRecordedOnTheSameCardSaysToProposeItFirst(t *testing.T) {
	e := newMateInvoiceEnv(t)
	gen := e.upload(t, "gen.pdf", "INVGEN", "GN7712345")
	e.readInbox(t, gen)
	record := changeOp{Type: "equipment", Action: "update", ID: e.gen.ID, Fields: map[string]any{"serial": "GN7712345"}}
	msg := proposeError(t, e.deps, opsArgs(record, entryOp(e.gen.ID, gen, "2026-10-05", 503)))
	if !strings.Contains(msg, "serial numbers have changed") || !strings.Contains(msg, "propose that by itself first") {
		t.Errorf("%s", msg)
	}
}
