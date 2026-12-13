package main

import (
	"regexp"
	"strings"
	"testing"
)

// redactT redacts as if it were 2026, so a date's plausible range does not rot.
func redactT(text string) string { return redactPaymentDetailsAt(text, 2026) }

func TestRedactPaymentDetailsRemovesPaymentDetails(t *testing.T) {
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
		// R1: odd spaces and dashes
		{"no-break space in account", "Account: 1234 5678", []string{"1234", "5678"}, nil},
		{"thin spaces in card", "Card 4111 1111 1111 1111 ok", []string{"4111"}, []string{"ok"}},
		{"non-breaking hyphen in BSB", "BSB 062‑000", []string{"062", "000"}, nil},
		{"en dash in BSB", "BSB 062–000", []string{"062", "000"}, nil},
		{"minus sign in account", "Acc 123−456−789", []string{"123", "456", "789"}, nil},
		// R2: BSB label variants
		{"BSB No colon", "BSB No: 062-000", []string{"062-000"}, []string{"BSB No"}},
		{"BSB Number spaced", "BSB Number 062 000", []string{"062 000"}, nil},
		{"BSB Num hash", "BSB Num #062000", []string{"062000"}, nil},
		{"BSB Nr dot", "BSB Nr. 062000", []string{"062000"}, nil},
		// R3: any grouping after an account label
		{"account odd grouping", "Account: 1234 56789", []string{"1234", "56789"}, []string{"Account"}},
		{"account NZ grouping", "Account no: 12-3456-0123456-00", []string{"12-3456", "0123456", "-00"}, nil},
		{"account tab then groups", "Account Number\t06 2000 1234 5678", []string{"06 2000", "1234 5678"}, nil},
		{"account then amount in next cell", "Acc 12345678   $513.04", []string{"12345678"}, []string{"$513.04"}},
		{"account then amount in next tab cell", "Acc 12345678\t513.04", []string{"12345678"}, []string{"513.04"}},
		{"account then next line", "Acc 1234 5678\nTotal 513.04", []string{"1234 5678"}, []string{"Total 513.04"}},
		{"account then words", "Acc 12345678 paid", []string{"12345678"}, []string{"paid"}},
		// R4: a card with more digits after it
		// The run is one run of digits, so a year after it goes with it.
		{"card then a year", "Card 4111 1111 1111 1111 2025 total", []string{"4111", "1111", "2025"}, []string{"total"}},
		{"card compact then digits", "4111111111111111 2025", []string{"4111111111111111", "2025"}, nil},
		// R5: bare IBAN edges
		{"IBAN short last group", "CH93 0076 2011 6238 5295 7", []string{"6238 5295", "0076"}, nil},
		{"IBAN after a reference", "Ref AB12 3456 7890 GB29 NWBK 6016 1331 9268 19", []string{"NWBK", "6016 1331", "9268 19"}, []string{"Ref"}},
		// R6: SWIFT label text
		{"SWIFT Code (BIC)", "SWIFT Code (BIC): CTBAAU2S", []string{"CTBAAU2S"}, []string{"SWIFT"}},
		{"SWIFT slash BIC", "SWIFT/BIC: CTBAAU2SXXX", []string{"CTBAAU2SXXX"}, nil},
		{"BIC (SWIFT)", "BIC (SWIFT) CTBAAU2S", []string{"CTBAAU2S"}, nil},
		// Default-deny numbers, and labels or values with no word boundary.
		{"run together bank lines", "Commonwealth BankBSB: 062-000Account Number: 12345678Invoice due", []string{"062-000", "12345678"}, []string{"Commonwealth Bank", "Invoice due"}},
		{"card then a word", "4111 1111 1111 1111Total", []string{"4111", "1111"}, []string{"Total"}},
		{"IBAN after a word", "BankIBAN GB29 NWBK 6016 1331 9268 19", []string{"GB29", "NWBK", "6016", "1331", "9268"}, []string{"Bank"}},
		{"IBAN labelled, a letter after it", "IBAN: GB29 NWBK 6016 1331 9268 19Total", []string{"GB29", "NWBK", "6016", "9268"}, nil},
		{"SWIFT after a word", "DueSWIFT: CTBAAU2S", []string{"CTBAAU2S"}, []string{"Due"}},
		{"SWIFT, a letter after it", "SWIFT: CTBAAU2STotal", []string{"CTBAAU2S"}, []string{"Total"}},
		{"BSB and account, no label", "Pay 062-000 12345678", []string{"062-000", "12345678"}, []string{"Pay"}},
		{"BSB and account, no label, no hyphen", "062000 12345678", []string{"062000", "12345678"}, nil},
		{"letters beside the digits", "A190488562Total", []string{"190488562"}, []string{"A", "Total"}},
		{"digits then letters", "Ref 190488562X", []string{"190488562"}, []string{"Ref", "X"}},
		{"comma and dot separators", "Acct 1234,5678", []string{"1234,5678"}, nil},
		{"slash separators", "Acct 1234/5678", []string{"1234/5678"}, nil},
		{"a date does not save a number in its run", "Acc 03/04/26 12345678", []string{"12345678"}, []string{"03/04/26"}},
		// A run goes on across any amount of space, so a tab or a double space does not split a number.
		{"card split by tabs", "4111\t1111\t1111\t1111", []string{"4111", "1111"}, nil},
		{"account split by two spaces", "Acc 1234  5678", []string{"1234", "5678"}, []string{"Acc"}},
		{"card split by wide gaps", "Card 4111      1111   1111 1111 ok", []string{"4111", "1111"}, []string{"ok"}},
		{"quantities, six digits between them", "10  20  30", []string{"10", "20", "30"}, nil},
		// Each token is judged: a date or an amount beside a number stays.
		{"number then date", "12345678 28/11/2026", []string{"12345678"}, []string{"28/11/2026"}},
		{"date, number, amount", "28/11/2026 20431987 513.04", []string{"20431987"}, []string{"28/11/2026", "513.04"}},
		{"number between two amounts", "330.00  12345678  513.04", []string{"12345678"}, []string{"330.00", "513.04"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := redactT(tc.in)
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
			if again := redactT(got); again != got {
				t.Errorf("not idempotent: %q then %q", got, again)
			}
		})
	}
}

// The ordinary numbers of an invoice are what Mate reads, so they must survive.
func TestRedactPaymentDetailsKeepsOrdinaryNumbers(t *testing.T) {
	keep := []string{
		"Tax Invoice No. 10432",
		"Date: 3 April 2026",
		"Total (incl. GST) $4,512.50",
		"GST $410.23",
		"Subtotal 4102.27",
		"Job 24 hours at $120.00 per hour",
		"Account Name: Pikorua Marine Services",
		"Accounts payable: accounts@example.com",
		"Account 3 of 3 pages",
		"Customer account: Gavin T",
		"Engine hours 2,413 h",
		"Invoice due 2026-04-30",
		"Qty 12 Price 345 Total 4,512.50",
		"Reference: BSBX12345",
		"Bank: Commonwealth",
		"Swift repair of the tender",
		"Dinghy bic pen 12",
		"Account: 4521",
		"Acc 12345\nTotal 513.04",
		// dates
		"28/11/2026",
		"2026-11-28",
		"28.11.26",
		"28-11-2026",
		"dated 03/04/26",
		// amounts
		"Total AUD 513.04",
		"1,234.50",
		"$12,345.00",
		"Labour 3.0 h 330.00",
		"2  330.00  660.00",
		"Subtotal 330.00 GST 33.00 Total 363.00",
		// short and mixed
		"13.5 kW",
		"D2-40",
		"500 hour service",
		"Yanmar 4JH57 port engine",
		"Item 12 1,234.50",
	}
	for _, in := range keep {
		if got := redactT(in); got != in {
			t.Errorf("changed %q to %q", in, got)
		}
	}
}

// Any number of six or more digits that is not a date or an amount is taken out
// on purpose, whatever it is: Mate does not see invoice numbers, ABNs, phone
// numbers or long part numbers.
func TestRedactPaymentDetailsRemovesLongNumbersOnPurpose(t *testing.T) {
	gone := []struct{ in, digits string }{
		{"Invoice no. 20431987", "20431987"},
		{"ABN 51 824 753 556", "824 753"},
		{"ABN: 51824753556", "51824753556"},
		{"Phone 07 4946 1234", "4946 1234"},
		{"Phone (07) 4948 1234", "4948 1234"},
		{"Mobile 0412 345 678", "0412 345"},
		{"Ph: +61 7 4948 1234", "4948 1234"},
		{"Part 3093302000 impeller", "3093302000"},
		{"Part no. 5810-4421-02 x 2 @ $86.40", "5810-4421-02"},
		{"Part 119574-42000 raw water impeller", "119574-42000"},
		{"Order ref 7000123456789", "7000123456789"},
		{"Accessories 1234567", "1234567"},
		{"Serial number 4JH57-123456", "123456"},
		{"Invoice number: INV-2026-0412", "2026-0412"},
		{"Quote 20260412 1500", "20260412"},
		{"Account ref 4521 12", "4521 12"},
		{"1234567", "1234567"},
		{"1234567.5", "1234567.5"},
		{"1234.567", "1234.567"},
		{"12.12.12.12", "12.12.12.12"},
		{"31/02x 20260412", "20260412"},
		{"Total 513.04 ref 062000", "062000"},
	}
	for _, tc := range gone {
		got := redactT(tc.in)
		if strings.Contains(got, tc.digits) || !strings.Contains(got, "[removed]") {
			t.Errorf("%q gave %q", tc.in, got)
		}
	}
}

// Where a run is removed the marker is one marker, not several side by side.
func TestRedactPaymentDetailsMergesTheMarker(t *testing.T) {
	cases := map[string]string{
		"Pay 062-000 12345678 now":                       "Pay [removed] now",
		"Acc 1234  5678 now":                             "Acc [removed] now",
		"12345678 28/11/2026":                            "[removed] 28/11/2026",
		"28/11/2026 20431987 513.04":                     "28/11/2026 [removed] 513.04",
		"Acc 12345678\t513.04":                           "Acc [removed]  513.04",
		"4111 1111 1111 1111Total":                       "[removed]Total",
		"A190488562Total":                                "A[removed]Total",
		"Ref AB12 3456 7890 GB29 NWBK 6016 1331 9268 19": "Ref AB[removed]",
	}
	for in, want := range cases {
		if got := redactT(in); got != want {
			t.Errorf("%q gave %q, want %q", in, got, want)
		}
	}
}

var (
	testDateTokenRE  = regexp.MustCompile(`^(?:\d{1,2}/\d{1,2}/(?:\d{2}|\d{4})|\d{1,2}-\d{1,2}-(?:\d{2}|\d{4})|\d{1,2}\.\d{1,2}\.(?:\d{2}|\d{4})|\d{4}/\d{1,2}/\d{1,2}|\d{4}-\d{1,2}-\d{1,2}|\d{4}\.\d{1,2}\.\d{1,2})$`)
	testMoneyTokenRE = regexp.MustCompile(`^(?:\d{1,3}(?:,\d{3})+|\d+)\.\d{2}$`)
	testDigitRunRE   = regexp.MustCompile(`\d(?:(?: +|[\-/.,])?\d)*`)
)

// riskyDigits lists the runs of six or more digits left in text whose tokens
// are not all a date or an amount (judged by separate patterns from the code's).
func riskyDigits(text string) []string {
	var risky []string
	for _, run := range testDigitRunRE.FindAllString(text, -1) {
		if len(testDigitsOnly(run)) < 6 {
			continue
		}
		loose := 0
		for _, tok := range strings.Fields(run) {
			if !testDateTokenRE.MatchString(tok) && !testMoneyTokenRE.MatchString(tok) {
				loose += len(testDigitsOnly(tok))
			}
		}
		if loose >= 6 {
			risky = append(risky, run)
		}
	}
	return risky
}

func testDigitsOnly(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

var invoiceFixtures = map[string]string{
	"yard": strings.Join(yardInvoiceLines, "\n"),
	"run together": "Hamilton Island Marine ServicesTax Invoice 20431987Date 03/04/26" +
		"Commonwealth BankBSB: 062-000Account Number: 12345678Invoice due 2026-04-30" +
		"Total $1,234.50PayID 0412 345 678ABN 51 824 753 556Card 4111 1111 1111 1111Total",
	"table": "Qty\tDescription\tPrice\tTotal\n2\tImpeller 3093302000\t330.00\t660.00\nGST 66.00\nTotal 726.00\n" +
		"Phone 07 4946 1234  Fax 07 4946 1235\nIBAN GB29 NWBK 6016 1331 9268 19  SWIFT NWBKGB2L",
	"spaced": "Acc 1234  5678\t9012  Card 4111\t1111  1111\t1111\nPart 12345678  28/11/2026  513.04",
	"prose":  "Thanks for your business. Please pay within 14 days to the account below.\nA/C 000123456 BSB 084-004",
}

func TestRedactPaymentDetailsLeavesNoLongNumbers(t *testing.T) {
	for name, in := range invoiceFixtures {
		got := redactT(in)
		if risky := riskyDigits(got); len(risky) > 0 {
			t.Errorf("%s: %q left in %q", name, risky, got)
		}
		if risky := riskyDigits(redactT(got)); len(risky) > 0 {
			t.Errorf("%s: second pass left %q", name, risky)
		}
	}
}

// A whole invoice: what Mate needs survives, and no long number is left.
func TestRedactPaymentDetailsWholeInvoice(t *testing.T) {
	in := strings.Join([]string{
		"Hamilton Island Marine Services - Tax Invoice 10432",
		"Date of invoice: 03/04/26",
		"Customer: Pikorua",
		"Replaced raw water impeller on the Yanmar 4JH57 port engine and serviced the fuel filters",
		"Labour 3.5 h at $120.00 per hour",
		"Impeller kit 1  $200.00",
		"Total (incl. GST) $620.00",
		"Pay to BSB 062-000 Acc 1234 5678",
		"Card on file 4111 1111 1111 1111",
		"ABN 51 824 753 556  Ph 07 4946 1234",
	}, "\n")
	got := redactT(in)
	for _, want := range []string{
		"Hamilton Island Marine Services", "Tax Invoice 10432", "03/04/26",
		"Replaced raw water impeller on the Yanmar 4JH57 port engine and serviced the fuel filters",
		"Labour 3.5 h at $120.00 per hour", "$200.00", "Total (incl. GST) $620.00", "[removed]",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is gone from %q", want, got)
		}
	}
	for _, secret := range []string{"062-000", "1234 5678", "4111", "824 753", "4946"} {
		if strings.Contains(got, secret) {
			t.Errorf("%q survived in %q", secret, got)
		}
	}
	if risky := riskyDigits(got); len(risky) > 0 {
		t.Errorf("long numbers left: %q", risky)
	}
}

func TestIsDateToken(t *testing.T) {
	for in, want := range map[string]bool{
		"28/11/2026": true, "28-11-2026": true, "28.11.2026": true, "28/11/26": true,
		"28.11.26": true, "3/4/26": true, "03/04/2026": true, "2026-11-28": true,
		"2026/11/28": true, "2026.11.28": true, "2026-1-5": true,
		// The year is judged against the current one: 20 years back to next year.
		"31/12/1999": false, "28/11/2006": true, "28/11/2005": false, "28/11/2027": true,
		"28/11/2028": false, "2005-11-28": false, "2027-11-28": true, "2028-11-28": false,
		"28/11/06": true, "28/11/05": false, "28/11/27": true, "28/11/28": false,
		"20-12-45": false, "20-12-25": true, "20-12-27": true, "20-12-28": false,
		"32/11/2026": false, "28/13/2026": false, "0/11/2026": false, "28/0/2026": false,
		"28/11/2101": false, "28/11/1899": false, "28/11/226": false, "28/11/6": false,
		"28/11-2026": false, "2026-13-01": false, "2026-11-32": false, "2026-11-2026": false,
		"5810-4421-02": false, "2026-0412": false, "062-000": false, "123-456-789": false,
		"12-34-56": false, "28/11": false, "1/2/3/4": false, "": false, "28/11/2026x": false,
		// Month first, slashes only: the second part is a day from 13 to 31.
		"11/28/2026": true, "11/28/26": true, "12/13/2026": true, "1/31/26": true,
		"11-28-26": false, "11.28.26": false, "11-28-2026": false, "13/28/2026": false,
		"11/32/2026": false, "11/28/2028": false, "0/28/2026": false, "11/28/2005": false,
	} {
		if got := isDateToken(in, 2026); got != want {
			t.Errorf("isDateToken(%q, 2026) = %v", in, got)
		}
	}
}

func TestIsMoneyToken(t *testing.T) {
	for in, want := range map[string]bool{
		"513.04": true, "1,234.50": true, "12,345.00": true, "1,234,567.89": true,
		"0.50": true, "1234.50": true, "330.00": true,
		// Six digits before the point at most; a glued number is not an amount.
		"123456.00": true, "1234567.00": false, "12345678513.04": false, "123456781,234.50": false,
		// Comma for the decimal, point for the thousands.
		"1.234,50": true, "1234,50": true, "12,50": true, "1.234.567,89": true,
		"123456,50": true, "1234567,50": false, "1,234,50": false, "1234,5678": false, "1.23,50": false,
		"1234567": false, "513": false, "513.4": false, "513.045": false, "1,23.45": false,
		"1234,567.00": false, ",234.50": false, "$12,345.00": false, "12.12.12": false,
		"": false, ".50": false,
	} {
		if got := isMoneyToken(in); got != want {
			t.Errorf("isMoneyToken(%q) = %v", in, got)
		}
	}
}

func TestRedactPaymentDetailsLeavesProseAndLayoutAlone(t *testing.T) {
	in := "Tax Invoice\n\nBilge pump replaced.\n  Labour 2.5 h\n\nTotal $620.00\n"
	if got := redactT(in); got != in {
		t.Errorf("changed %q", got)
	}
}
