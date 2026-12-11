package main

import (
	"strings"
	"testing"
)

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
		{"tab in card", "4111\t1111\t1111\t1111", []string{"4111"}, nil},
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
		{"card then a year", "Card 4111 1111 1111 1111 2025 total", []string{"4111", "1111"}, []string{"2025 total"}},
		{"card compact then digits", "4111111111111111 2025", []string{"4111111111111111"}, []string{"2025"}},
		// R5: bare IBAN edges
		{"IBAN short last group", "CH93 0076 2011 6238 5295 7", []string{"6238 5295", "0076"}, nil},
		{"IBAN after a reference", "Ref AB12 3456 7890 GB29 NWBK 6016 1331 9268 19", []string{"NWBK", "6016 1331", "9268 19"}, []string{"Ref"}},
		// R6: SWIFT label text
		{"SWIFT Code (BIC)", "SWIFT Code (BIC): CTBAAU2S", []string{"CTBAAU2S"}, []string{"SWIFT"}},
		{"SWIFT slash BIC", "SWIFT/BIC: CTBAAU2SXXX", []string{"CTBAAU2SXXX"}, nil},
		{"BIC (SWIFT)", "BIC (SWIFT) CTBAAU2S", []string{"CTBAAU2S"}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := redactPaymentDetails(tc.in)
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
			if again := redactPaymentDetails(got); again != got {
				t.Errorf("not idempotent: %q then %q", got, again)
			}
		})
	}
}

// The ordinary numbers of an invoice are what Mate reads, so they must survive.
func TestRedactPaymentDetailsKeepsOrdinaryNumbers(t *testing.T) {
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
		"Account: 4521",
		"Account ref 4521 12",
		"Acc 12345\nTotal 513.04",
	}
	for _, in := range keep {
		if got := redactPaymentDetails(in); got != in {
			t.Errorf("changed %q to %q", in, got)
		}
	}
}

func TestRedactPaymentDetailsLeavesProseAndLayoutAlone(t *testing.T) {
	in := "Tax Invoice\n\nBilge pump replaced.\n  Labour 2.5 h\n\nTotal $620.00\n"
	if got := redactPaymentDetails(in); got != in {
		t.Errorf("changed %q", got)
	}
}
