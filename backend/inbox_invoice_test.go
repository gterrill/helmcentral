package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

// Mate reads an Inbox invoice (ADR 0318): the text of a text PDF, redacted on
// the boat, goes to the document model, and what it finds comes back as a
// suggestion for the log entry form. Nothing here reaches the network.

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
	for _, secret := range []string{"062-000", "1234 5678", "4111 1111 1111 1111", "51 824 753 556"} {
		if strings.Contains(sent, secret) {
			t.Errorf("%q left the boat", secret)
		}
	}
	for _, want := range []string{"[removed]", "raw water impeller", "620.00", "10432", "03/04/26"} {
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

// The answer always carries every key, with empty objects and arrays rather than
// null, whether or not Mate was asked.
func TestReadInvoiceAnswerHasTheSameKeysWhetherOrNotMateWasAsked(t *testing.T) {
	newInboxWorld(t)
	withBoatDay(t, "2026-12-12")
	withInboxMate(t, replyWith(goodInvoiceReply))
	scan := uploadScannedPDF(t)
	code, body := readInvoice(t, scan)
	if code != 200 {
		t.Fatal(code, body)
	}
	reason, _ := body["not_read"].([]any)[0].(map[string]any)["reason"].(string)
	want := map[string]any{
		"fields": map[string]any{}, "missing": map[string]any{}, "equipment_hint": "", "date_as_printed": "", "date_basis": "", "several_jobs": false,
		"equipment_match": nil, "invoice_date_replaced": "",
		"not_read": []any{map[string]any{"id": scan, "name": "scan.pdf", "reason": reason}},
	}
	if !reflect.DeepEqual(body, want) {
		t.Errorf("not asked: %v", body)
	}

	_, body = readWith(t, goodInvoiceReply)
	if got, ok := body["not_read"].([]any); !ok || len(got) != 0 {
		t.Errorf("not_read on a good read: %#v", body["not_read"])
	}
	for _, key := range []string{"fields", "missing", "equipment_hint", "date_as_printed", "date_basis", "several_jobs", "not_read"} {
		if _, has := body[key]; !has {
			t.Errorf("%s missing from %v", key, body)
		}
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

// fontInvoicePDF is a one-page PDF shown through an Identity-H font whose
// ToUnicode is cmap ("" for none), then, when page2 is not empty, a second page.
func fontInvoicePDF(cmap, page1, page2 string) []byte {
	font := identityHFont(4)
	extra := []testPDFObj{{4, testPDFStream("", cmap)}}
	if cmap == "" {
		font = "<< /Type /Font /Subtype /Type0 /BaseFont /ABCDEF+Arial /Encoding /Identity-H /DescendantFonts [] >>"
		extra = nil
	}
	pages := []testPDFPage{{resources: "<< /Font << /F1 3 0 R >> >>", content: "BT /F1 12 Tf " + page1 + " Tj ET"}}
	if page2 != "" {
		pages = append(pages, testPDFPage{resources: "<< /Font << /F1 3 0 R >> >>", content: "BT /F1 12 Tf " + page2 + " Tj ET"})
	}
	return fontTestPDF("", pages, append([]testPDFObj{{3, font}}, extra...)...)
}

// longEmbeddedInvoiceText is long enough that two pages of it, or one, are not
// taken for a scan.
const longEmbeddedInvoiceText = "Account 12345678 total 620.00 for the impeller service, with the port engine raw water pump, the fuel filters and the belts checked and replaced by the yard on the day of the invoice. Thank you for your business."

func uploadPDFBytes(t *testing.T, name string, raw []byte) string {
	t.Helper()
	code, body := inboxUpload(t, raw, name, nil)
	if code != http.StatusCreated {
		t.Fatal(code, body)
	}
	return body["item"].(map[string]any)["id"].(string)
}

func TestReadInvoiceReadsAnEmbeddedFontPDFWithAToUnicodeAndRemovesTheAccount(t *testing.T) {
	newInboxWorld(t)
	withBoatDay(t, "2026-12-12")
	doer := replyWith(goodInvoiceReply)
	withInboxMate(t, doer)
	bf, hex := identityHText(longEmbeddedInvoiceText)
	id := uploadPDFBytes(t, "embedded.pdf", fontInvoicePDF(testCMap("<0000> <FFFF>", bf), hex, ""))
	code, body := readInvoice(t, id)
	if code != 200 || doer.calls() != 1 {
		t.Fatalf("%d %v calls %d", code, body, doer.calls())
	}
	sent := doer.body(0)
	if strings.Contains(sent, "12345678") || !strings.Contains(sent, "[removed]") || !strings.Contains(sent, "impeller") {
		t.Errorf("sent: %s", sent)
	}
}

func TestReadInvoiceDoesNotSendAPDFWithTextItCannotReadReliably(t *testing.T) {
	bf, hex := identityHText(longEmbeddedInvoiceText)
	cmap := testCMap("<0000> <FFFF>", bf)
	cases := map[string][]byte{
		"no ToUnicode":                 fontInvoicePDF("", hex, ""),
		"one undecoded code on 2 of 2": fontInvoicePDF(cmap, hex, "<0FFF>"),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			newInboxWorld(t)
			doer := replyWith(goodInvoiceReply)
			withInboxMate(t, doer)
			code, body := readInvoice(t, uploadPDFBytes(t, "embedded.pdf", raw))
			if code != 200 || doer.calls() != 0 {
				t.Fatalf("%d %v calls %d", code, body, doer.calls())
			}
			notRead, _ := body["not_read"].([]any)
			if len(notRead) != 1 {
				t.Fatalf("%v", body)
			}
			reason := fmt.Sprint(notRead[0].(map[string]any)["reason"])
			if !strings.Contains(reason, "embedded.pdf") || !strings.Contains(reason, "can't read reliably") || !strings.Contains(reason, "wasn't sent") {
				t.Errorf("reason: %s", reason)
			}
		})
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

// The message is about the form's fields, so a hint alone still gets it.
func TestReadInvoiceWithOnlyAHintStillSaysNothingToFillIn(t *testing.T) {
	_, body := readWith(t, `{"fields":{},"equipment_hint":"Yanmar 4JH57"}`)
	if body["message"] != "Mate found nothing to fill in." || body["equipment_hint"] != "Yanmar 4JH57" {
		t.Errorf("%v", body)
	}
}

// Mate may send "missing" as an empty list or null; the good fields still count.
func TestReadInvoiceTakesMissingThatIsNotAnObject(t *testing.T) {
	for _, missing := range []string{`[]`, `null`, `"none"`} {
		reply := strings.Replace(goodInvoiceReply, `"missing":{}`, `"missing":`+missing, 1)
		code, body := readWith(t, reply)
		if code != 200 || fieldsOf(body)["who"] != "Hamilton Island Marine Services" || fieldsOf(body)["cost"] != float64(620) {
			t.Errorf("missing %s: %d %v", missing, code, body)
		}
	}
}

// An unsupported file refuses the request before any file is read.
func TestReadInvoiceChecksEveryFileTypeBeforeReadingAny(t *testing.T) {
	newInboxWorld(t)
	doer := replyWith(goodInvoiceReply)
	withInboxMate(t, doer)
	raw, _ := os.ReadFile(testdataPath("two_page_truncated.pdf"))
	code, up := inboxUpload(t, raw, "broken.pdf", nil)
	if code != http.StatusCreated {
		t.Fatal(code, up)
	}
	broken := up["item"].(map[string]any)["id"].(string)
	gif := uploadInboxGIF(t)
	code, body := readInvoice(t, broken, gif)
	if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(body["error"]), "anim.gif") || doer.calls() != 0 {
		t.Errorf("%d %v calls %d", code, body, doer.calls())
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

// ── long invoices ────────────────────────────────────────────────────────

func longInvoiceLines(prefix string, n int) []string {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = fmt.Sprintf("%s line %d of the work done", prefix, i)
	}
	return lines
}

func TestInvoiceMessageTextSharesTheCapFairly(t *testing.T) {
	short := strings.Repeat("a", 100)
	long := strings.Repeat("b ", 20000)
	msg, cut := invoiceMessageText([]invoiceFile{{name: "one", text: short}, {name: "two", text: long}, {name: "three", text: long}})
	if n := utf8.RuneCountInString(msg); n > documentsEnrichMarkdownCapRunes {
		t.Errorf("%d runes, over the cap", n)
	}
	if !reflect.DeepEqual(cut, []int{1, 2}) {
		t.Errorf("cut %v", cut)
	}
	if !strings.Contains(msg, short) {
		t.Error("the short file was cut")
	}
	if got := strings.Count(msg, invoiceCutNotice); got != 2 {
		t.Errorf("%d notices", got)
	}
	// What the short file did not use goes to the others: each long one gets
	// well over a third of the cap.
	parts := strings.Split(msg, "--- file ")
	for _, p := range parts[2:] {
		if n := utf8.RuneCountInString(p); n < documentsEnrichMarkdownCapRunes*45/100 {
			t.Errorf("a long file got only %d runes", n)
		}
	}
}

func TestInvoiceMessageTextCutsNothingThatFits(t *testing.T) {
	a, b := strings.Repeat("a ", 3000), strings.Repeat("b ", 8000)
	msg, cut := invoiceMessageText([]invoiceFile{{text: a}, {text: b}})
	if len(cut) != 0 || strings.Contains(msg, invoiceCutNotice) || !strings.Contains(msg, strings.TrimSpace(b)) || !strings.Contains(msg, strings.TrimSpace(a)) {
		t.Errorf("cut %v, notice %v", cut, strings.Contains(msg, invoiceCutNotice))
	}
	if msg, cut := invoiceMessageText([]invoiceFile{{text: "Total $620.00"}}); msg != "Total $620.00" || len(cut) != 0 {
		t.Errorf("%q %v", msg, cut)
	}
	big := strings.Repeat("c ", 30000)
	msg, cut = invoiceMessageText([]invoiceFile{{text: big}})
	if len(cut) != 1 || utf8.RuneCountInString(msg) > documentsEnrichMarkdownCapRunes || !strings.HasSuffix(msg, invoiceCutNotice) {
		t.Errorf("one long file: cut %v, %d runes", cut, utf8.RuneCountInString(msg))
	}
}

func TestInvoiceMessageTextRedactsBeforeItCuts(t *testing.T) {
	big := strings.Repeat("x ", 11960) + "Acc 12345678 and more " + strings.Repeat("y ", 20000)
	for pad := 0; pad < 40; pad++ { // the number lands on the cut at one of these
		msg, _ := invoiceMessageText([]invoiceFile{{text: strings.Repeat("z", pad) + big}})
		if strings.Contains(msg, "1234") || strings.Contains(msg, "5678") {
			t.Errorf("pad %d: digits of the number were left at the cut", pad)
		}
	}
}

func TestReadInvoiceLongFileIsCutAndTheOperatorAndMateAreTold(t *testing.T) {
	newInboxWorld(t)
	withBoatDay(t, "2026-12-12")
	doer := replyWith(goodInvoiceReply)
	withInboxMate(t, doer)
	long := uploadTextInvoice(t, "long.pdf", longInvoiceLines("Part", 1800))
	code, body := readInvoice(t, long)
	if code != 200 || doer.calls() != 1 {
		t.Fatal(code, body, doer.calls())
	}
	if !strings.Contains(doer.body(0), "This file is cut short") {
		t.Error("Mate was not told")
	}
	notRead, _ := body["not_read"].([]any)
	if len(notRead) != 1 || notRead[0].(map[string]any)["reason"] != "long.pdf is long, so Mate only read the first part of it." || notRead[0].(map[string]any)["id"] != long {
		t.Errorf("not_read %v", body["not_read"])
	}
	if fieldsOf(body)["who"] != "Hamilton Island Marine Services" {
		t.Errorf("a partly read file was treated as unread: %v", body)
	}
}

// ── read_inbox (ADR 0326) ────────────────────────────────────────────────

func TestReadInboxListsAndReadsCheckedFieldsOnly(t *testing.T) {
	e := newMateInvoiceEnv(t)
	port := e.upload(t, "port.pdf", "INVPORT", portSerial)
	listRaw, list := e.readInbox(t, "")
	items, _ := list["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["id"] != port[:8] || items[0].(map[string]any)["filename"] != "port.pdf" || items[0].(map[string]any)["arrived"] == "" {
		t.Fatalf("list: %s", listRaw)
	}

	raw, got := e.readInbox(t, port)
	if got["performed_at"] != "2026-10-05" || got["date_basis"] != "work" || got["invoice_date_replaced"] != "2026-10-20" {
		t.Errorf("date: %s", raw)
	}
	if got["cost"] != 1001.5 || got["currency"] != "AUD" || got["who"] != "Example Diesel" {
		t.Errorf("fields: %s", raw)
	}
	match, _ := got["equipment_match"].(map[string]any)
	if match["id"] != e.port.ID || match["name"] != "Port engine" {
		t.Errorf("match: %s", raw)
	}
	// Two figures: unset, both listed.
	if printed := fmt.Sprint(got["hours_printed"]); printed != "[935 965]" {
		t.Errorf("hours_printed %s", printed)
	}
	if _, set := got["hours"]; set {
		t.Errorf("hours set though the invoice prints two figures: %s", raw)
	}
	for _, leak := range []string{portSerial, "555111222", invoiceAccount, "062-000", "Pay to", "Tax Invoice"} {
		if strings.Contains(raw, leak) || strings.Contains(listRaw, leak) {
			t.Errorf("the tool result holds %q: %s", leak, raw)
		}
	}
	sent := e.doer.body(0)
	for _, leak := range []string{portSerial, "Port engine", "05/10/26", "2026-10-05"} {
		if strings.Contains(sent, leak) {
			t.Errorf("the document request holds %q", leak)
		}
	}

	// A second read does not pay again, and one figure repeated sets hours.
	if _, again := e.readInbox(t, port); again["performed_at"] != "2026-10-05" || e.doer.calls() != 1 {
		t.Errorf("second read: %v calls %d", again, e.doer.calls())
	}
	_, stbd := e.readInbox(t, e.upload(t, "stbd.pdf", "INVSTBD", starboardSerial))
	if stbd["hours"] != float64(949) || fmt.Sprint(stbd["hours_printed"]) != "[949]" {
		t.Errorf("agreeing hours: %v", stbd)
	}
}

func TestReadInboxMatchIsWorkedOutFreshWithoutPayingAgain(t *testing.T) {
	e := newMateInvoiceEnv(t)
	id := e.upload(t, "gen.pdf", "INVGEN", "GN7712345")
	if _, got := e.readInbox(t, id); got["equipment_match"] != nil {
		t.Fatalf("no serial recorded yet: %v", got)
	}
	e.gen.Serial = "GN7712345"
	if _, err := e.docs.UpdateEquipment(e.gen.ID, e.gen); err != nil {
		t.Fatal(err)
	}
	_, got := e.readInbox(t, id)
	if match, _ := got["equipment_match"].(map[string]any); match["id"] != e.gen.ID || e.doer.calls() != 1 {
		t.Errorf("%v calls %d", got, e.doer.calls())
	}
}

func TestReadInboxGivesAPlainReasonForWhatItCannotRead(t *testing.T) {
	e := newMateInvoiceEnv(t)
	photo := uploadForFiling(t, 40, nil)
	scan := uploadScannedPDF(t)
	gone := e.upload(t, "gone.pdf", "INVPORT", portSerial)
	it, err := e.inbox.Get(gone)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(inboxFilePath(it.SHA256)); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{photo: "is a photo", scan: "scanned PDF", gone: "no longer in the Inbox's files", "nope": "no waiting file has that id"} {
		raw, got := e.readInbox(t, id)
		if !strings.Contains(fmt.Sprint(got["not_read"]), want) {
			t.Errorf("want %q: %s", want, raw)
		}
	}
	if e.doer.calls() != 0 {
		t.Errorf("calls %d", e.doer.calls())
	}
}

func TestReadInboxScrubsASerialMateEchoes(t *testing.T) {
	e := newMateInvoiceEnv(t)
	e.doer.reply = func(int, string) (string, error) {
		return `{"fields":{"who":"Yard ` + portSerial + `","description":"Serviced engine ` + portSerial + `, account 12345678"},"equipment_hint":"6.7 ` + portSerial + `","hours_printed":["935 h", 12]}`, nil
	}
	raw, got := e.readInbox(t, e.upload(t, "port.pdf", "INVPORT", portSerial))
	if strings.Contains(raw, portSerial) || strings.Contains(raw, "12345678") {
		t.Errorf("echoed number survived: %s", raw)
	}
	if _, set := got["hours"]; set {
		t.Errorf("hours set beside a figure that couldn't be used: %s", raw)
	}
}

func TestReadInvoiceEndpointJSONHasNoHours(t *testing.T) {
	reply := strings.Replace(goodInvoiceReply, `"missing":{}`, `"hours_printed":[935,965],"missing":{}`, 1)
	code, body := readWith(t, reply)
	var keys []string
	for k := range body {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	want := "date_as_printed date_basis equipment_hint equipment_match fields invoice_date_replaced missing not_read several_jobs"
	if code != 200 || strings.Join(keys, " ") != want || fieldsOf(body)["hours"] != nil {
		t.Errorf("%d %v", code, body)
	}
}
