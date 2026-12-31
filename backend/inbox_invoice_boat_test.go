package main

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// The two things the boat reads from an invoice's raw text, which the blanking
// takes out before Mate sees it (ADR 0318): the work date glued into the header,
// and the serial of the equipment. Every serial and number here is made up.

// gluedLabels is the header's label line, which the PDF sets apart from its values.
const gluedLabels = "FleetNo:Date in Service:Repair Date:C.O.No.Eng No:Reg No:"

var gluedPortLines = []string{
	gluedLabels,
	"PORT           28/10/2408/10/266867079     PAGE74784682  M/V EXAMPLEM/Y EXAMPLE            MARINE         CASH SALE                 935 AUD    3057106    133  120/10/262120736All goods and services provided",
	"INVOICE TOTAL 1998.17",
	"20/10/26",
}

// invoiceFiller keeps a short invoice from being taken for a scan.
const invoiceFiller = "All goods and services provided by the yard are listed on this invoice with the work done on board."

const gluedGensetLine = "GENSET          28/10/2412/10/266867854     PAGEA190488562          M/V EXAMPLE Service of the generator"

func invoiceDateReply(performed, basis string) string {
	day := "null"
	if performed != "" {
		day = `"` + performed + `"`
	}
	kind := "null"
	if basis != "" {
		kind = `"` + basis + `"`
	}
	return `{"fields":{"performed_at":` + day + `,"who":"Example Marine","cost":1998.17,"currency":"AUD","description":"Engine service"},"equipment_hint":"QSB","date_as_printed":"20/10/26","date_basis":` + kind + `,"several_jobs":false,"missing":{}}`
}

// readLines reads one text invoice per set of lines on a boat whose day is
// 2026-12-12, with Mate answering reply.
func readLines(t *testing.T, reply string, files ...[]string) (map[string]any, *fakeMateDoer) {
	t.Helper()
	newInboxWorld(t)
	withBoatDay(t, "2026-12-12")
	doer := replyWith(reply)
	withInboxMate(t, doer)
	var ids []string
	for i, lines := range files {
		ids = append(ids, uploadTextInvoice(t, fmt.Sprintf("invoice%d.pdf", i), append([]string{invoiceFiller}, lines...)))
	}
	code, body := readInvoice(t, ids...)
	if code != http.StatusOK {
		t.Fatal(code, body)
	}
	return body, doer
}

func assertWorkDate(t *testing.T, body map[string]any, day, basis, printed, replaced string) {
	t.Helper()
	got, _ := fieldsOf(body)["performed_at"].(string)
	if got != day || body["date_basis"] != basis || body["date_as_printed"] != printed || body["invoice_date_replaced"] != replaced {
		t.Errorf("performed_at %q basis %v printed %v replaced %v; want %q %q %q %q",
			got, body["date_basis"], body["date_as_printed"], body["invoice_date_replaced"], day, basis, printed, replaced)
	}
}

func TestReadInvoiceTakesTheWorkDateFromTheGluedHeader(t *testing.T) {
	body, _ := readLines(t, invoiceDateReply("2026-10-20", "invoice"), gluedPortLines)
	assertWorkDate(t, body, "2026-10-08", "work", "08/10/26", "2026-10-20")
}

func TestReadInvoiceTakesTheGluedWorkDateWhenMateFoundNone(t *testing.T) {
	body, _ := readLines(t, `{"fields":{},"missing":{"performed_at":"no date on the page"}}`, gluedPortLines)
	assertWorkDate(t, body, "2026-10-08", "work", "08/10/26", "")
	if _, has := missingOf(body)["performed_at"]; has {
		t.Errorf("still says why there is no date: %v", missingOf(body))
	}
}

func TestReadInvoiceKeepsMatesDateWhenTheGluedPairDoesNotHoldUp(t *testing.T) {
	for name, header := range map[string]string{
		"second before the first":    "28/10/2408/10/236867079",
		"after the invoice date":     "28/10/2425/10/266867079",
		"after the boat's day":       "28/10/2408/01/276867079",
		"not a real day":             "28/10/2431/02/266867079",
		"first not a real day":       "31/02/2408/10/266867079",
		"not at the token's start":   "528/10/2408/10/266867079",
		"after a number and a slash": "12/28/10/2408/10/266867079",
		"one date only":              "08/10/266867079",
	} {
		t.Run(name, func(t *testing.T) {
			body, _ := readLines(t, invoiceDateReply("2026-10-20", "invoice"), []string{gluedLabels, "PORT  " + header + "  M/V EXAMPLE engine service"})
			assertWorkDate(t, body, "2026-10-20", "invoice", "20/10/26", "")
		})
	}
}

func TestReadInvoiceWithoutAnInvoiceDateStillRefusesAFutureWorkDate(t *testing.T) {
	body, _ := readLines(t, invoiceDateReply("", ""), []string{gluedLabels, "PORT  28/10/2408/01/276867079  engine service"})
	if v, has := fieldsOf(body)["performed_at"]; has {
		t.Errorf("performed_at %v", v)
	}
}

func TestReadInvoiceTakesNoGluedDateItCannotBeSureOf(t *testing.T) {
	for name, lines := range map[string][]string{
		"no labels: an invoice date and a due date": {"Terms  01/10/2631/10/26  30 days"},
		"one label only":                                    {"Repair Date:", "PORT  28/10/2408/10/266867079"},
		"labels the other way round":                        {"Repair Date:Date in Service:", "PORT  28/10/2408/10/266867079"},
		"month first":                                       {gluedLabels, "PORT  03/04/2405/03/266867079"},
		"a four-digit year on the second":                   {gluedLabels, "PORT  28/10/1908/10/2026"},
		"a pair with no real day beside a good one":         {gluedLabels, "PORT  28/10/2408/10/266867079", "GENSET  31/02/2412/10/266867854"},
		"a pair from an implausible year beside a good one": {gluedLabels, "PORT  28/10/2408/10/266867079", "GENSET  28/10/0412/10/266867854"},
	} {
		t.Run(name, func(t *testing.T) {
			body, _ := readLines(t, invoiceDateReply("", ""), lines)
			if v, has := fieldsOf(body)["performed_at"]; has {
				t.Errorf("performed_at %v", v)
			}
		})
	}
	t.Run("the labels in another file", func(t *testing.T) {
		body, _ := readLines(t, invoiceDateReply("", ""), []string{gluedLabels}, []string{"PORT  28/10/2408/10/266867079"})
		if v, has := fieldsOf(body)["performed_at"]; has {
			t.Errorf("performed_at %v", v)
		}
	})
}

func TestReadInvoiceTakesAGluedDateWithTheEvidence(t *testing.T) {
	for name, c := range map[string]struct{ labels, header, day, printed string }{
		"no colon, other case":             {"DATE IN SERVICE REPAIR DATE", "28/10/2408/10/266867079", "2026-10-08", "08/10/26"},
		"nothing between the labels":       {"Date in ServiceRepair Date", "28/10/2408/10/266867079", "2026-10-08", "08/10/26"},
		"only the first proves day first":  {gluedLabels, "28/10/2408/10/266867079", "2026-10-08", "08/10/26"},
		"only the second proves day first": {gluedLabels, "03/04/2425/03/266867079", "2026-03-25", "25/03/26"},
	} {
		t.Run(name, func(t *testing.T) {
			body, _ := readLines(t, invoiceDateReply("", ""), []string{c.labels, "PORT  " + c.header})
			assertWorkDate(t, body, c.day, "work", c.printed, "")
		})
	}
}

func TestReadInvoiceRecoversNothingWhenTheGluedDatesDisagree(t *testing.T) {
	genset := []string{gluedLabels, gluedGensetLine}
	t.Run("in one file", func(t *testing.T) {
		body, _ := readLines(t, invoiceDateReply("2026-10-20", "invoice"), append([]string{gluedGensetLine}, gluedPortLines...))
		assertWorkDate(t, body, "2026-10-20", "invoice", "20/10/26", "")
	})
	t.Run("across files", func(t *testing.T) {
		body, _ := readLines(t, invoiceDateReply("2026-10-20", "invoice"), gluedPortLines, genset)
		assertWorkDate(t, body, "2026-10-20", "invoice", "20/10/26", "")
	})
	t.Run("files that agree", func(t *testing.T) {
		body, _ := readLines(t, invoiceDateReply("2026-10-20", "invoice"), gluedPortLines, []string{"STBD  28/10/2408/10/266867080 engine service"}, []string{"Terms and conditions"})
		assertWorkDate(t, body, "2026-10-08", "work", "08/10/26", "2026-10-20")
	})
}

func TestReadInvoiceKeepsMatesWorkDateOverTheGluedOne(t *testing.T) {
	body, _ := readLines(t, invoiceDateReply("2026-10-09", "work"), gluedPortLines)
	assertWorkDate(t, body, "2026-10-09", "work", "20/10/26", "")
}

func TestReadInvoiceKeepsMatesDateOfUnknownKind(t *testing.T) {
	body, _ := readLines(t, invoiceDateReply("2026-10-09", ""), gluedPortLines)
	assertWorkDate(t, body, "2026-10-09", "", "20/10/26", "")
}

func addSerialled(t *testing.T, w inboxWorld, name, serial, status string) string {
	t.Helper()
	item, err := w.docs.CreateEquipment(equipmentItem{Name: name, Serial: serial, Status: status})
	if err != nil {
		t.Fatal(err)
	}
	return item.ID
}

type serialled struct{ name, serial, status string }

// matchFor reads one invoice holding line on a boat with these items.
func matchFor(t *testing.T, line string, items ...serialled) (any, []string) {
	t.Helper()
	w := newInboxWorld(t)
	withBoatDay(t, "2026-12-12")
	withInboxMate(t, replyWith(goodInvoiceReply))
	var ids []string
	for _, it := range items {
		ids = append(ids, addSerialled(t, w, it.name, it.serial, it.status))
	}
	code, body := readInvoice(t, uploadTextInvoice(t, "invoice.pdf", []string{line, invoiceFiller}))
	if code != http.StatusOK {
		t.Fatal(code, body)
	}
	got, has := body["equipment_match"]
	if !has {
		t.Fatalf("no equipment_match key: %v", body)
	}
	return got, ids
}

func TestReadInvoiceMatchesTheSerialOnTheBoat(t *testing.T) {
	for name, c := range map[string]struct{ line, serial, status string }{
		"glued to a label":      {"Serial PAGE74784682  M/V EXAMPLE", "74784682", ""},
		"a letter in it":        {gluedGensetLine, "A190488562", ""},
		"letter not recorded":   {gluedGensetLine, "190488562", ""},
		"other case":            {"engine s/n a190488562", "A190488562", ""},
		"recorded with a dash":  {"PAGE74784682 serviced", "7478-4682", ""},
		"printed with a dash":   {"Serial 7478-4682 serviced", "74784682", ""},
		"a slash in the serial": {"Serial EX/74784682 serviced", "EX/74784682", ""},
		"a stored item":         {"PAGE74784682", "74784682", "stored"},
		"columns either side":   {"qty 12  824753  99 end", "824753", ""},
		"ends in a letter":      {"PAGEKX12345B  M/V EXAMPLE", "KX12345B", ""},
	} {
		t.Run(name, func(t *testing.T) {
			got, ids := matchFor(t, c.line, serialled{"Port engine", c.serial, c.status}, serialled{"Bilge pump", "", ""})
			want := map[string]any{"id": ids[0], "name": "Port engine"}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("equipment_match %v want %v", got, want)
			}
		})
	}
}

func TestReadInvoiceMatchesNoSerialItShouldNot(t *testing.T) {
	for name, c := range map[string]struct{ line, serial string }{
		"inside a longer number, before": {"ref 174784682 end", "74784682"},
		"inside a longer number, after":  {"ref 747846829 end", "74784682"},
		"an amount":                      {"total 747846.82 end", "74784682"},
		"split over two words":           {"qty 7478, 4682 end", "74784682"},
		"too short":                      {"PAGE12345 end", "12345"},
		"too few digits":                 {"PAGEABCD123 end", "ABCD123"},
		"only punctuation":               {"--- ... end", "---"},
		"blank":                          {"PAGE74784682 end", "   "},
		"inside a spaced number":         {"ABN 51 824 753 556", "824753"},
		"a number one space before":      {"ref 51 824753 end", "824753"},
		"a number one space after":       {"ref 824753 556 end", "824753"},
		"a longer model, digits follow":  {"model KX12345B07 end", "KX12345B"},
		"a longer model, letter follows": {"model KX12345BX end", "KX12345B"},
	} {
		t.Run(name, func(t *testing.T) {
			if got, _ := matchFor(t, c.line, serialled{"Port engine", c.serial, ""}); got != nil {
				t.Errorf("equipment_match %v", got)
			}
		})
	}
}

func TestReadInvoiceChoosesNoneWhenTwoItemsMatch(t *testing.T) {
	for name, line := range map[string]string{
		"the same serial": "PAGE74784682 serviced",
		"two serials":     "PAGE74784682 and PAGEA190488562 serviced",
	} {
		t.Run(name, func(t *testing.T) {
			second := "74784682"
			if name == "two serials" {
				second = "A190488562"
			}
			if got, _ := matchFor(t, line, serialled{"Port engine", "74784682", ""}, serialled{"Generator", second, ""}); got != nil {
				t.Errorf("equipment_match %v", got)
			}
		})
	}
}

func TestReadInvoiceSendsNoRecoveredDateSerialOrEquipmentName(t *testing.T) {
	w := newInboxWorld(t)
	withBoatDay(t, "2026-12-12")
	doer := replyWith(invoiceDateReply("2026-10-20", "invoice"))
	withInboxMate(t, doer)
	id := addSerialled(t, w, "Cummins Onan", "A190488562", "")
	code, body := readInvoice(t, uploadTextInvoice(t, "genset.pdf", []string{gluedLabels, gluedGensetLine, invoiceFiller}))
	if code != http.StatusOK || doer.calls() != 1 {
		t.Fatal(code, body, doer.calls())
	}
	assertWorkDate(t, body, "2026-10-12", "work", "12/10/26", "2026-10-20")
	if m, _ := body["equipment_match"].(map[string]any); m["id"] != id {
		t.Errorf("equipment_match %v", body["equipment_match"])
	}
	sent := doer.body(0)
	for _, secret := range []string{"12/10/26", "2026-10-12", "190488562", "Cummins Onan", id} {
		if strings.Contains(sent, secret) {
			t.Errorf("%q left the boat: %s", secret, sent)
		}
	}
}

func TestReadInvoiceWithAnUnreadableEquipmentListFailsBeforeAskingMate(t *testing.T) {
	newInboxWorld(t)
	doer := replyWith(goodInvoiceReply)
	withInboxMate(t, doer)
	id := uploadTextInvoice(t, "yard.pdf", yardInvoiceLines)
	prev := globalDocumentStore
	globalDocumentStore = nil
	t.Cleanup(func() { globalDocumentStore = prev })
	code, body := readInvoice(t, id)
	if code != http.StatusServiceUnavailable || body["error"] != "the equipment list couldn't be read, so the invoice wasn't read" || doer.calls() != 0 {
		t.Errorf("%d %v calls %d", code, body, doer.calls())
	}
}

func TestCleanInvoiceTextCutsBetweenWords(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"replaced the oil filter", "replaced the oil filter"},
		{"replaced the oil filter and the drive belt", "replaced the oil filter…"},
		{"replaced the oil, fuel, zinc, and more parts", "replaced the oil, fuel…"},
		{"onelongwordthatneverhasaspaceinit", "onelongwordthatneverhasa…"},
	} {
		got := cleanInvoiceText(c.in, 25)
		if got != c.want {
			t.Errorf("cleanInvoiceText(%q, 25) = %q, want %q", c.in, got, c.want)
		}
		if again := cleanInvoiceText(got, 25); again != got {
			t.Errorf("cleaned twice: %q, want %q", again, got)
		}
	}
}
