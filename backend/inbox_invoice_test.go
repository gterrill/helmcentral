package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Mate reads an Inbox invoice (ADR 0318): the text of a text PDF, redacted on
// the boat, goes to the document model, and what it finds comes back as a
// suggestion for the log entry form. Nothing here reaches the network.

// ── redaction ────────────────────────────────────────────────────────────

func TestRedactInvoiceTextRemovesPaymentDetails(t *testing.T) {
	cases := []struct {
		name string
		in   string
		gone []string // must not survive
		kept []string // must survive
	}{
		{"BSB and account on one line", "Pay to BSB 062-000 Acc 1234 5678 by 30 days", []string{"062-000", "1234 5678"}, []string{"Pay to", "by 30 days"}},
		{"BSB colon", "BSB: 062000", []string{"062000"}, []string{"BSB"}},
		{"account number label", "Account Number: 12345678", []string{"12345678"}, []string{"Account Number"}},
		{"account no dot", "Account No. 00123456", []string{"00123456"}, nil},
		{"acct", "Acct 987654321", []string{"987654321"}, nil},
		{"A/C", "A/C 11223344", []string{"11223344"}, nil},
		{"account hash", "Account #12345678", []string{"12345678"}, nil},
		{"account across lines", "Account:\n12345678", []string{"12345678"}, nil},
		{"account with hyphens", "Acc 123-456-789", []string{"123-456-789"}, nil},
		{"account in lower case", "bsb 062-000 account 12345678", []string{"062-000", "12345678"}, nil},
		{"IBAN with spaces", "IBAN GB82 WEST 1234 5698 7654 32", []string{"WEST 1234", "5698 7654"}, []string{"IBAN"}},
		{"IBAN bare, valid checksum", "Send to DE89 3704 0044 0532 0130 00 please", []string{"3704 0044", "0532 0130"}, []string{"Send to", "please"}},
		{"IBAN bare, compact", "FR1420041010050500013M02606", []string{"20041010050500013"}, nil},
		{"IBAN labelled, bad checksum", "IBAN: GB00 1234 5678 9012 3456 78", []string{"1234 5678", "9012 3456"}, nil},
		{"SWIFT", "SWIFT: NATAAU33XXX", []string{"NATAAU33"}, []string{"SWIFT"}},
		{"SWIFT code, eight characters", "SWIFT code NATAAU33", []string{"NATAAU33"}, nil},
		{"BIC", "BIC: DEUTDEFF", []string{"DEUTDEFF"}, nil},
		{"Visa test number", "Paid by card 4111 1111 1111 1111 thanks", []string{"4111 1111 1111 1111"}, []string{"Paid by card", "thanks"}},
		{"Visa compact", "Card 4111111111111111", []string{"4111111111111111"}, nil},
		{"Visa hyphens", "4111-1111-1111-1111", []string{"4111-1111-1111-1111"}, nil},
		{"Mastercard", "5555 5555 5555 4444", []string{"5555 5555 5555 4444"}, nil},
		{"Amex", "3782 822463 10005", []string{"822463"}, nil},
		{"two things on one line", "BSB 062-000 Acc 1234 5678 Card 4111 1111 1111 1111", []string{"062-000", "1234 5678", "4111 1111 1111 1111"}, nil},
		{"account then a card with no label of its own", "Acc 4111 1111 1111 1111", []string{"4111", "1111"}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := redactInvoiceText(tc.in)
			for _, s := range tc.gone {
				if strings.Contains(got, s) {
					t.Errorf("%q survived in %q", s, got)
				}
			}
			for _, s := range tc.kept {
				if !strings.Contains(got, s) {
					t.Errorf("%q was removed from %q", s, got)
				}
			}
			if len(tc.gone) > 0 && !strings.Contains(got, "[removed]") {
				t.Errorf("no marker in %q", got)
			}
			if again := redactInvoiceText(got); again != got {
				t.Errorf("not idempotent: %q then %q", got, again)
			}
		})
	}
}

// The ordinary numbers of an invoice are what Mate reads, so they must survive.
func TestRedactInvoiceTextKeepsOrdinaryNumbers(t *testing.T) {
	keep := []string{
		"Tax Invoice No. 10432",
		"Invoice number: INV-2026-0412",
		"Invoice 2026-0412 dated 03/04/26",
		"Date: 3 April 2026",
		"Part no. 5810-4421-02 x 2 @ $86.40",
		"Part 119574-42000 raw water impeller",
		"Total (incl. GST) $4,512.50",
		"GST $410.23",
		"Subtotal 4102.27",
		"ABN 51 824 753 556",
		"ABN: 51824753556",
		"Order ref 7000123456789",
		"Job 24 hours at $120.00 per hour",
		"Phone (07) 4948 1234",
		"Mobile 0412 345 678",
		"Ph: +61 7 4948 1234",
		"Account Name: Pikorua Marine Services",
		"Accounts payable: accounts@example.com",
		"Account 3 of 3 pages",
		"Accessories 1234567",
		"Customer account: Gavin T",
		"Serial number 4JH57-123456",
		"Engine hours 2,413 h",
		"Invoice due 2026-04-30",
		"Qty 12 Price 345 Total 4,512.50",
		"Reference: BSBX12345",
		"Bank: Commonwealth",
		"Quote 20260412 1500",
		"Swift repair of the tender",
		"Dinghy bic pen 12",
	}
	for _, in := range keep {
		if got := redactInvoiceText(in); got != in {
			t.Errorf("changed %q to %q", in, got)
		}
	}
}

func TestRedactInvoiceTextLeavesProseAndLayoutAlone(t *testing.T) {
	in := "Tax Invoice\n\nBilge pump replaced.\n  Labour 2.5 h\n\nTotal $620.00\n"
	if got := redactInvoiceText(in); got != in {
		t.Errorf("changed %q", got)
	}
}

// ── fixtures ─────────────────────────────────────────────────────────────

// invoicePDF builds a one-page PDF with a text layer holding lines. One text
// object per line, so the extractor puts each on its own line.
func invoicePDF(lines []string) []byte {
	esc := strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`)
	var stream bytes.Buffer
	for i, l := range lines {
		fmt.Fprintf(&stream, "BT /F1 11 Tf 56 %d Td (%s) Tj ET\n", 760-14*i, esc.Replace(l))
	}
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [4 0 R] /Count 1 >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		"<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 3 0 R >> >> /MediaBox [0 0 612 792] /Contents 5 0 R >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", stream.Len(), stream.String()),
	}
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return out.Bytes()
}

var yardInvoiceLines = []string{
	"Hamilton Island Marine Services - Tax Invoice 10432",
	"Date of invoice: 03/04/26",
	"Customer: Pikorua",
	"Replaced raw water impeller on the Yanmar 4JH57 port engine and serviced the fuel filters",
	"Labour 3.5 h at $120.00 per hour",
	"Total (incl. GST) $620.00",
	"Pay to BSB 062-000 Acc 1234 5678",
	"Card on file 4111 1111 1111 1111",
	"ABN 51 824 753 556",
}

func uploadTextInvoice(t *testing.T, name string, lines []string) string {
	t.Helper()
	code, body := inboxUpload(t, invoicePDF(lines), name, nil)
	if code != http.StatusCreated {
		t.Fatal(code, body)
	}
	return body["item"].(map[string]any)["id"].(string)
}

func uploadScannedPDF(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(testdataPath("scanned_two_page.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	code, body := inboxUpload(t, raw, "scan.pdf", nil)
	if code != http.StatusCreated {
		t.Fatal(code, body)
	}
	return body["item"].(map[string]any)["id"].(string)
}

func readInvoice(t *testing.T, ids ...string) (int, map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(map[string][]string{"ids": ids})
	return send(t, inboxReadInvoiceHandler, http.MethodPost, string(raw))
}

// withBoatDay fixes the boat's day for the test.
func withBoatDay(t *testing.T, day string) {
	t.Helper()
	d, err := time.Parse("2006-01-02", day)
	if err != nil {
		t.Fatal(err)
	}
	prev := boatToday
	boatToday = func() (time.Time, error) { return d, nil }
	t.Cleanup(func() { boatToday = prev })
}

func withBoatDayUnknown(t *testing.T) {
	t.Helper()
	prev := boatToday
	boatToday = func() (time.Time, error) { return time.Time{}, errBoatDayUnknown }
	t.Cleanup(func() { boatToday = prev })
}

const goodInvoiceReply = `{"fields":{"performed_at":"2026-04-03","who":"Hamilton Island Marine Services","cost":620,"currency":"AUD","description":"Replaced the raw water impeller and serviced the fuel filters"},"equipment_hint":"Yanmar 4JH57","date_as_printed":"03/04/26","date_basis":"invoice","several_jobs":false,"missing":{}}`

func replyWith(s string) *fakeMateDoer {
	return &fakeMateDoer{reply: func(int, string) (string, error) { return s, nil }}
}

func fieldsOf(body map[string]any) map[string]any {
	f, _ := body["fields"].(map[string]any)
	return f
}

func missingOf(body map[string]any) map[string]any {
	f, _ := body["missing"].(map[string]any)
	return f
}

// readWith uploads a text invoice, has Mate answer reply, and returns the answer.
func readWith(t *testing.T, reply string) (int, map[string]any) {
	t.Helper()
	newInboxWorld(t)
	withBoatDay(t, "2026-12-12")
	withInboxMate(t, replyWith(reply))
	return readInvoice(t, uploadTextInvoice(t, "yard.pdf", yardInvoiceLines))
}

// ── the request ──────────────────────────────────────────────────────────

func TestReadInvoiceMateOffIs409AndMakesNoCall(t *testing.T) {
	newInboxWorld(t)
	withMateOff(t)
	id := uploadTextInvoice(t, "yard.pdf", yardInvoiceLines)
	code, body := readInvoice(t, id)
	if code != http.StatusConflict || body["error"] != "Mate is off, so the invoice wasn't read" {
		t.Errorf("%d %v", code, body)
	}
}

func TestReadInvoiceUnreadableSettingsIs503AndMakesNoCall(t *testing.T) {
	newInboxWorld(t)
	prev := globalInboxMate
	globalInboxMate = &inboxMate{
		readiness: func() (assistantReadiness, string, error) {
			return assistantReadiness{}, "", errors.New("settings.json: bad")
		},
		doer: doerFunc(func(*http.Request) (*http.Response, error) { t.Error("called"); return nil, errors.New("called") }),
	}
	t.Cleanup(func() { globalInboxMate = prev })
	id := uploadTextInvoice(t, "yard.pdf", yardInvoiceLines)
	code, body := readInvoice(t, id)
	if code != http.StatusServiceUnavailable || body["error"] != "Mate's settings couldn't be read, so the invoice wasn't read" {
		t.Errorf("%d %v", code, body)
	}
	if strings.Contains(fmt.Sprint(body), "settings.json") {
		t.Errorf("the cause leaked: %v", body)
	}
}

func TestReadInvoiceSendsRedactedTextOnlyAndNoFileOrPlugin(t *testing.T) {
	newInboxWorld(t)
	withBoatDay(t, "2026-12-12")
	doer := replyWith(goodInvoiceReply)
	withInboxMate(t, doer)
	code, body := readInvoice(t, uploadTextInvoice(t, "yard.pdf", yardInvoiceLines))
	if code != 200 {
		t.Fatal(code, body)
	}
	if doer.calls() != 1 {
		t.Fatalf("calls %d", doer.calls())
	}
	sent := doer.body(0)
	for _, secret := range []string{"062-000", "1234 5678", "4111 1111 1111 1111"} {
		if strings.Contains(sent, secret) {
			t.Errorf("%q left the boat", secret)
		}
	}
	for _, want := range []string{"[removed]", "raw water impeller", "620.00", "10432", "03/04/26", "51 824 753 556"} {
		if !strings.Contains(sent, want) {
			t.Errorf("%q should be in what Mate read", want)
		}
	}
	for _, banned := range []string{"image_url", `"type":"file"`, "plugins", "file-parser", "base64"} {
		if strings.Contains(sent, banned) {
			t.Errorf("%q in the request", banned)
		}
	}
	if strings.Contains(sent, "Pikorua") == false {
		t.Log("the customer line is sent as printed")
	}
}

func TestReadInvoiceDoesNotSendAPhotoOrAScannedPDFAndSaysWhy(t *testing.T) {
	newInboxWorld(t)
	doer := replyWith(goodInvoiceReply)
	withInboxMate(t, doer)
	photo := uploadForFiling(t, 91, nil)
	scan := uploadScannedPDF(t)
	code, body := readInvoice(t, photo, scan)
	if code != 200 {
		t.Fatal(code, body)
	}
	if doer.calls() != 0 {
		t.Errorf("calls %d", doer.calls())
	}
	notRead, _ := body["not_read"].([]any)
	if len(notRead) != 2 || len(fieldsOf(body)) != 0 {
		t.Fatalf("%v", body)
	}
	first := notRead[0].(map[string]any)
	second := notRead[1].(map[string]any)
	if first["id"] != photo || !strings.Contains(fmt.Sprint(first["reason"]), "photo") || !strings.Contains(fmt.Sprint(first["reason"]), "wasn't sent") {
		t.Errorf("photo: %v", first)
	}
	if second["id"] != scan || !strings.Contains(fmt.Sprint(second["reason"]), "scanned") || !strings.Contains(fmt.Sprint(second["reason"]), "wasn't sent") {
		t.Errorf("scan: %v", second)
	}
}

func TestReadInvoiceReadsTheTextPDFAndNamesThePhotoItLeftOut(t *testing.T) {
	newInboxWorld(t)
	withBoatDay(t, "2026-12-12")
	doer := replyWith(goodInvoiceReply)
	withInboxMate(t, doer)
	photoBytes := inboxTestJPEG(t, 92)
	photo := uploadForFiling(t, 92, nil)
	pdf := uploadTextInvoice(t, "yard.pdf", yardInvoiceLines)
	code, body := readInvoice(t, photo, pdf)
	if code != 200 || doer.calls() != 1 {
		t.Fatal(code, body, doer.calls())
	}
	if strings.Contains(doer.body(0), base64.StdEncoding.EncodeToString(photoBytes)) {
		t.Error("the photo was sent")
	}
	if notRead, _ := body["not_read"].([]any); len(notRead) != 1 || notRead[0].(map[string]any)["id"] != photo {
		t.Errorf("not_read %v", body["not_read"])
	}
	if fieldsOf(body)["who"] != "Hamilton Island Marine Services" {
		t.Errorf("fields %v", fieldsOf(body))
	}
}

func TestReadInvoiceRefusesAGIFByNameAndAMissingIdAndTooManyIds(t *testing.T) {
	newInboxWorld(t)
	withInboxMate(t, replyWith(goodInvoiceReply))
	gif := uploadInboxGIF(t)
	if code, body := readInvoice(t, gif); code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(body["error"]), "anim.gif") {
		t.Errorf("gif %d %v", code, body)
	}
	if code, body := readInvoice(t, "nope"); code != http.StatusNotFound {
		t.Errorf("missing %d %v", code, body)
	}
	many := make([]string, 6)
	for i := range many {
		many[i] = fmt.Sprintf("id-%d", i)
	}
	if code, body := readInvoice(t, many...); code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(body["error"]), "at most 5") {
		t.Errorf("six %d %v", code, body)
	}
	if code, _ := readInvoice(t); code != http.StatusBadRequest {
		t.Errorf("none %d", code)
	}
}

func TestReadInvoiceOfABinnedItemIs404(t *testing.T) {
	w := newInboxWorld(t)
	withInboxMate(t, replyWith(goodInvoiceReply))
	id := uploadTextInvoice(t, "yard.pdf", yardInvoiceLines)
	if _, err := w.inbox.DeleteUnclaimed([]string{id}); err != nil {
		t.Fatal(err)
	}
	if code, body := readInvoice(t, id); code != http.StatusNotFound {
		t.Errorf("%d %v", code, body)
	}
}

func TestReadInvoiceWithItsFileGoneNamesTheFileAndIsNot500(t *testing.T) {
	w := newInboxWorld(t)
	doer := replyWith(goodInvoiceReply)
	withInboxMate(t, doer)
	id := uploadTextInvoice(t, "yard.pdf", yardInvoiceLines)
	it, _ := w.inbox.Get(id)
	if err := os.Remove(inboxFilePath(it.SHA256)); err != nil {
		t.Fatal(err)
	}
	code, body := readInvoice(t, id)
	if code == http.StatusInternalServerError || code < 400 || !strings.Contains(fmt.Sprint(body["error"]), "yard.pdf") || !strings.Contains(fmt.Sprint(body["error"]), "so the invoice wasn't read") {
		t.Errorf("%d %v", code, body)
	}
	if doer.calls() != 0 {
		t.Errorf("calls %d", doer.calls())
	}
}

func TestReadInvoiceOfAPDFThatCannotBeReadFailsNamingItAndSendsNothing(t *testing.T) {
	newInboxWorld(t)
	doer := replyWith(goodInvoiceReply)
	withInboxMate(t, doer)
	raw, _ := os.ReadFile(testdataPath("two_page_truncated.pdf"))
	code, up := inboxUpload(t, raw, "broken.pdf", nil)
	if code != http.StatusCreated {
		t.Fatal(code, up)
	}
	id := up["item"].(map[string]any)["id"].(string)
	code, body := readInvoice(t, id)
	if code < 400 || code == 500 || !strings.Contains(fmt.Sprint(body["error"]), "broken.pdf") || doer.calls() != 0 {
		t.Errorf("%d %v calls %d", code, body, doer.calls())
	}
}

func TestReadInvoiceChangesNothingInTheInbox(t *testing.T) {
	w := newInboxWorld(t)
	withBoatDay(t, "2026-12-12")
	withInboxMate(t, replyWith(goodInvoiceReply))
	id := uploadTextInvoice(t, "yard.pdf", yardInvoiceLines)
	before, _ := w.inbox.Get(id)
	if code, body := readInvoice(t, id); code != 200 {
		t.Fatal(code, body)
	}
	after, err := w.inbox.Get(id)
	if err != nil || fmt.Sprintf("%+v", before) != fmt.Sprintf("%+v", after) {
		t.Errorf("before %+v after %+v err %v", before, after, err)
	}
}

// ── what Mate says ───────────────────────────────────────────────────────

func TestReadInvoiceReturnsTheFieldsAndTheHint(t *testing.T) {
	code, body := readWith(t, goodInvoiceReply)
	if code != 200 {
		t.Fatal(code, body)
	}
	f := fieldsOf(body)
	if f["performed_at"] != "2026-04-03" || f["who"] != "Hamilton Island Marine Services" || f["cost"] != float64(620) || f["currency"] != "AUD" || !strings.Contains(fmt.Sprint(f["description"]), "impeller") {
		t.Errorf("fields %v", f)
	}
	if body["equipment_hint"] != "Yanmar 4JH57" || body["date_as_printed"] != "03/04/26" || body["date_basis"] != "invoice" || body["several_jobs"] != false {
		t.Errorf("body %v", body)
	}
	if _, has := body["message"]; has {
		t.Errorf("message on a good read: %v", body["message"])
	}
}

func TestReadInvoiceDropsAFutureOrInvalidDateAndKeepsTheRest(t *testing.T) {
	for _, date := range []string{"2027-01-05", "2026-02-30", "03/04/26", ""} {
		reply := strings.Replace(goodInvoiceReply, `"performed_at":"2026-04-03"`, `"performed_at":"`+date+`"`, 1)
		code, body := readWith(t, reply)
		f := fieldsOf(body)
		if code != 200 || f["performed_at"] != nil || f["who"] == nil || f["cost"] == nil {
			t.Errorf("%q: %d %v", date, code, body)
		}
		if date != "" && missingOf(body)["performed_at"] == nil {
			t.Errorf("%q: no reason for the dropped date: %v", date, body)
		}
	}
}

func TestReadInvoiceDropsTheDateWhenTheBoatDayIsUnknownAndSaysWhy(t *testing.T) {
	newInboxWorld(t)
	withBoatDayUnknown(t)
	withInboxMate(t, replyWith(goodInvoiceReply))
	code, body := readInvoice(t, uploadTextInvoice(t, "yard.pdf", yardInvoiceLines))
	f := fieldsOf(body)
	reason := fmt.Sprint(missingOf(body)["performed_at"])
	if code != 200 || f["performed_at"] != nil || f["cost"] == nil || !strings.Contains(reason, "today's date on the boat is not known") {
		t.Errorf("%d %v", code, body)
	}
}

func TestReadInvoiceTodayIsNotInTheFuture(t *testing.T) {
	reply := strings.Replace(goodInvoiceReply, "2026-04-03", "2026-12-12", 1)
	if _, body := readWith(t, reply); fieldsOf(body)["performed_at"] != "2026-12-12" {
		t.Errorf("%v", body)
	}
}

func TestReadInvoiceDropsACostThatIsNotAPlainNonNegativeNumber(t *testing.T) {
	for _, cost := range []string{`"1,234.50"`, `-50`, `"620"`, `null`, `true`} {
		reply := strings.Replace(goodInvoiceReply, `"cost":620`, `"cost":`+cost, 1)
		code, body := readWith(t, reply)
		f := fieldsOf(body)
		if code != 200 || f["cost"] != nil || f["who"] == nil {
			t.Errorf("%s: %d %v", cost, code, body)
		}
		if cost != "null" && missingOf(body)["cost"] == nil {
			t.Errorf("%s: no reason: %v", cost, body)
		}
	}
	reply := strings.Replace(goodInvoiceReply, `"cost":620`, `"cost":0`, 1)
	if _, body := readWith(t, reply); fieldsOf(body)["cost"] != float64(0) {
		t.Errorf("a zero total is a number: %v", body)
	}
}

func TestReadInvoiceUppercasesTheCurrencyAndDropsWhatIsNotOne(t *testing.T) {
	good := strings.Replace(goodInvoiceReply, `"currency":"AUD"`, `"currency":" aud "`, 1)
	if _, body := readWith(t, good); fieldsOf(body)["currency"] != "AUD" {
		t.Errorf("aud: %v", body)
	}
	for _, cur := range []string{`"$"`, `"XYZ"`, `"dollars"`, `""`, `42`} {
		reply := strings.Replace(goodInvoiceReply, `"currency":"AUD"`, `"currency":`+cur, 1)
		code, body := readWith(t, reply)
		if code != 200 || fieldsOf(body)["currency"] != nil || fieldsOf(body)["cost"] == nil {
			t.Errorf("%s: %d %v", cur, code, body)
		}
	}
	reply := strings.Replace(goodInvoiceReply, `"currency":"AUD"`, `"currency":"$"`, 1)
	if _, body := readWith(t, reply); !strings.Contains(fmt.Sprint(missingOf(body)["currency"]), "$") {
		t.Errorf("a bare dollar sign should be said: %v", body)
	}
}

func TestReadInvoiceCapsAndCleansText(t *testing.T) {
	long := strings.Repeat("Marine ", 40)
	reply := fmt.Sprintf(`{"fields":{"who":%q,"description":%q},"equipment_hint":%q}`, long, strings.Repeat("Job. ", 100), strings.Repeat("Yanmar ", 30))
	_, body := readWith(t, reply)
	f := fieldsOf(body)
	if n := len([]rune(fmt.Sprint(f["who"]))); n == 0 || n > 120 {
		t.Errorf("who %d runes", n)
	}
	if n := len([]rune(fmt.Sprint(f["description"]))); n == 0 || n > 300 {
		t.Errorf("description %d runes", n)
	}
	if n := len([]rune(fmt.Sprint(body["equipment_hint"]))); n == 0 || n > 80 {
		t.Errorf("hint %d runes", n)
	}
	reply = `{"fields":{"who":"  Yard\u0000 \u0007Marine\n\tLtd  "},"equipment_hint":"\u001b[31mYanmar"}`
	_, body = readWith(t, reply)
	if fieldsOf(body)["who"] != "Yard Marine Ltd" || strings.ContainsRune(fmt.Sprint(body["equipment_hint"]), 0x1b) {
		t.Errorf("%v", body)
	}
}

func TestReadInvoiceSaysSeveralJobsOnlyWhenMateDoes(t *testing.T) {
	reply := strings.Replace(goodInvoiceReply, `"several_jobs":false`, `"several_jobs":true`, 1)
	if _, body := readWith(t, reply); body["several_jobs"] != true {
		t.Errorf("%v", body)
	}
	if _, body := readWith(t, strings.Replace(goodInvoiceReply, `"several_jobs":false`, `"several_jobs":"yes"`, 1)); body["several_jobs"] != false {
		t.Errorf("a string is not a yes: %v", body)
	}
}

func TestReadInvoiceKeepsADateBasisOnlyWhenItIsOneWeKnow(t *testing.T) {
	if _, body := readWith(t, strings.Replace(goodInvoiceReply, `"invoice"`, `"work"`, 1)); body["date_basis"] != "work" {
		t.Errorf("%v", body)
	}
	if _, body := readWith(t, strings.Replace(goodInvoiceReply, `"invoice"`, `"whenever"`, 1)); body["date_basis"] != "" {
		t.Errorf("%v", body)
	}
}

func TestReadInvoiceWithNothingFoundSaysSo(t *testing.T) {
	code, body := readWith(t, `{"fields":{"performed_at":null,"who":null,"cost":null,"currency":null,"description":null},"equipment_hint":null,"missing":{"cost":"no total on the page"}}`)
	if code != 200 || body["message"] != "Mate found nothing to fill in." || len(fieldsOf(body)) != 0 {
		t.Errorf("%d %v", code, body)
	}
}

func TestReadInvoiceWithOnlyAHintIsNotNothing(t *testing.T) {
	_, body := readWith(t, `{"fields":{},"equipment_hint":"Yanmar 4JH57"}`)
	if _, has := body["message"]; has || body["equipment_hint"] != "Yanmar 4JH57" {
		t.Errorf("%v", body)
	}
}

func TestReadInvoiceReplyThatIsNotJSONIs502(t *testing.T) {
	code, body := readWith(t, "I could not read this invoice, sorry.")
	if code != http.StatusBadGateway || body["error"] != "Mate's answer couldn't be used, so the invoice wasn't read." {
		t.Errorf("%d %v", code, body)
	}
	if strings.Contains(fmt.Sprint(body["error"]), "sorry") {
		t.Errorf("the model's words leaked: %v", body)
	}
}

func TestReadInvoiceUnreachableModelIs502WithoutTheProvidersWords(t *testing.T) {
	newInboxWorld(t)
	withInboxMate(t, &fakeMateDoer{reply: func(int, string) (string, error) { return "", errors.New("dial tcp 10.0.0.1: refused") }})
	code, body := readInvoice(t, uploadTextInvoice(t, "yard.pdf", yardInvoiceLines))
	if code != http.StatusBadGateway || body["error"] != "Mate couldn't reach the model, so the invoice wasn't read." {
		t.Errorf("%d %v", code, body)
	}
}

func TestReadInvoiceOpenRouterCannotRunTheModelNamesIt(t *testing.T) {
	newInboxWorld(t)
	var calls atomic.Int32
	withInboxMate(t, bodyDoer(404, retiredModelBody, &calls))
	code, body := readInvoice(t, uploadTextInvoice(t, "yard.pdf", yardInvoiceLines))
	want := "OpenRouter can't run " + testDocumentModel + ", so the invoice wasn't read. Choose another model in Settings → Mate → Document indexing."
	if code != http.StatusBadGateway || body["error"] != want {
		t.Errorf("%d %v", code, body)
	}
}

func withInvoiceTimeouts(t *testing.T, call, request time.Duration) {
	t.Helper()
	pc, pr := inboxMateInvoiceTimeout, inboxInvoiceDeadline
	inboxMateInvoiceTimeout, inboxInvoiceDeadline = call, request
	t.Cleanup(func() { inboxMateInvoiceTimeout, inboxInvoiceDeadline = pc, pr })
}

func TestReadInvoiceTimesOutWith504(t *testing.T) {
	newInboxWorld(t)
	withInvoiceTimeouts(t, 100*time.Millisecond, 5*time.Second)
	withInboxMate(t, &fakeMateDoer{delay: 3 * time.Second, reply: func(int, string) (string, error) { return goodInvoiceReply, nil }})
	start := time.Now()
	code, body := readInvoice(t, uploadTextInvoice(t, "yard.pdf", yardInvoiceLines))
	if code != http.StatusGatewayTimeout || body["error"] != "Mate didn't answer in time, so the invoice wasn't read" || time.Since(start) > 2*time.Second {
		t.Errorf("%d %v after %v", code, body, time.Since(start))
	}
}

// BEHAVIOUR: the call's time starts once it holds a Mate slot, not in the queue.
func TestReadInvoiceTimeoutStartsAtTheSlotNotTheQueue(t *testing.T) {
	newInboxWorld(t)
	withBoatDay(t, "2026-12-12")
	withInvoiceTimeouts(t, 300*time.Millisecond, 5*time.Second)
	withInboxMate(t, replyWith(goodInvoiceReply))
	id := uploadTextInvoice(t, "yard.pdf", yardInvoiceLines)
	for i := 0; i < cap(inboxMateSlots); i++ {
		inboxMateSlots <- struct{}{}
	}
	go func() {
		time.Sleep(500 * time.Millisecond) // longer than the call's own time
		for i := 0; i < cap(inboxMateSlots); i++ {
			<-inboxMateSlots
		}
	}()
	code, body := readInvoice(t, id)
	if code != 200 || fieldsOf(body)["cost"] != float64(620) {
		t.Errorf("%d %v", code, body)
	}
}

func TestReadInvoiceWholeRequestStopsAtItsDeadlineWhileQueued(t *testing.T) {
	newInboxWorld(t)
	withInvoiceTimeouts(t, 5*time.Second, 200*time.Millisecond)
	withInboxMate(t, replyWith(goodInvoiceReply))
	id := uploadTextInvoice(t, "yard.pdf", yardInvoiceLines)
	for i := 0; i < cap(inboxMateSlots); i++ {
		inboxMateSlots <- struct{}{}
	}
	t.Cleanup(func() {
		for i := 0; i < cap(inboxMateSlots); i++ {
			<-inboxMateSlots
		}
	})
	code, body := readInvoice(t, id)
	if code != http.StatusGatewayTimeout || body["error"] != "Mate didn't answer in time, so the invoice wasn't read" {
		t.Errorf("%d %v", code, body)
	}
}

func TestReadInvoiceRoutesAreWriteTier(t *testing.T) {
	for _, r := range inboxRoutes() {
		if r.Path == "/api/inbox/read-invoice" {
			if r.Method != http.MethodPost || r.Tier != tierWrite {
				t.Errorf("%+v", r)
			}
			return
		}
	}
	t.Error("no read-invoice route")
}
