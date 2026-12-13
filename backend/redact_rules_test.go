package main

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"
)

// Rows for the second review of the number rule: what joins a run (L1), what
// counts as an amount (L2), look-alike characters (L3), plausible dates (L4),
// dates written with a month name (K1), more amounts (K2), SWIFT words (K3) and
// Mate's answer carrying the marker back (K4).

type redactRow struct {
	name string
	in   string
	gone []string // must not survive
	kept []string // must survive
}

func runRedactRows(t *testing.T, rows []redactRow) {
	t.Helper()
	for _, tc := range rows {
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
			if len(tc.gone) > 0 && !strings.Contains(got, paymentRemoved) {
				t.Errorf("no marker in %q", got)
			}
			if again := redactT(got); again != got {
				t.Errorf("not idempotent: %q then %q", got, again)
			}
		})
	}
}

func TestRedactL1RunContinuesAcrossAnyNonLetter(t *testing.T) {
	runRedactRows(t, []redactRow{
		{"spaced hyphen", "BSB 062 - 000 Acc 1234 - 5678", []string{"062", "000", "1234", "5678"}, []string{"BSB", "Acc"}},
		{"spaced en dash", "062 \U00002013 000", []string{"062", "000"}, nil},
		{"card with spaced hyphens", "4111 - 1111 - 1111 - 1111", []string{"4111", "1111"}, nil},
		{"colon and bar", "062:000 1234|5678", []string{"062", "000", "1234", "5678"}, nil},
		{"brackets", "(07) 4946 1234", []string{"4946", "1234"}, nil},
		{"underscore", "1234_5678", []string{"1234", "5678"}, nil},
		{"middle dot", "1234 \U000000b7 5678", []string{"1234", "5678"}, nil},
		{"bullet", "1234 \U00002022 5678", []string{"1234", "5678"}, nil},
		{"asterisk", "1234 * 5678", []string{"1234", "5678"}, nil},
		{"apostrophe", "1234'5678", []string{"1234", "5678"}, nil},
		{"mixture", "1234 _ | * 5678", []string{"1234", "5678"}, nil},
		{"a line break still ends a run", "Acc 1234\n5678", nil, []string{"1234\n5678"}},
		{"a letter still ends a run", "Qty 2 x 330.00 = 660.00", nil, []string{"2 x 330.00 = 660.00"}},
	})
}

func TestRedactL2AnAmountGluedToANumberIsNotMoney(t *testing.T) {
	runRedactRows(t, []redactRow{
		{"glued account", "Account Number: 12345678513.04", []string{"12345678"}, nil},
		{"glued card", "4111111111111111513.04", []string{"4111111111111111"}, nil},
		{"six digits kept", "123456.00", nil, []string{"123456.00"}},
		{"seven digits removed", "1234567.00", []string{"1234567"}, nil},
		{"number then comma amount", "123456781,234.50", []string{"12345678"}, nil},
	})
}

// u builds a string from code points, so the invisible ones can be read here.
func u(points ...rune) string { return string(points) }

func TestRedactL3LookAlikeCharacters(t *testing.T) {
	var rows []redactRow
	for name, r := range map[string]rune{
		"soft hyphen": 0x00ad, "hyphen": 0x2010, "figure dash": 0x2012, "horizontal bar": 0x2015,
		"hyphen bullet": 0x2043, "small hyphen minus": 0xfe63, "fullwidth hyphen minus": 0xff0d,
		"wave dash": 0x301c, "minus sign": 0x2212, "em dash": 0x2014,
	} {
		rows = append(rows, redactRow{name, "BSB 062" + u(r) + "000", []string{"062", "000"}, nil})
	}
	for name, r := range map[string]rune{
		"zero width space": 0x200b, "zero width non-joiner": 0x200c, "zero width joiner": 0x200d,
		"word joiner": 0x2060, "byte order mark": 0xfeff, "left-to-right mark": 0x200e, "private use": 0xe000,
	} {
		rows = append(rows, redactRow{name, "Acc 1234" + u(r) + "5678", []string{"1234", "5678"}, nil})
	}
	fullwidth := u(0xff11, 0xff12, 0xff13, 0xff14, 0xff15, 0xff16, 0xff17, 0xff18)
	arabic := u(0x661, 0x662, 0x663, 0x664, 0x665, 0x666, 0x667, 0x668)
	double := u(0x1d7d9, 0x1d7da, 0x1d7db, 0x1d7dc, 0x1d7dd, 0x1d7de)
	rows = append(rows,
		redactRow{"full-width digits", "Acc " + fullwidth, []string{"12345678", u(0xff11)}, nil},
		redactRow{"arabic-indic digits", "Acc " + arabic, []string{"12345678", u(0x661)}, nil},
		redactRow{"double-struck digits", "Acc " + double, []string{"123456", u(0x1d7d9)}, nil},
		redactRow{"full-width digits in a card", "Card 4111 1111 1111 1111", []string{"4111"}, nil},
	)
	runRedactRows(t, rows)
}

func TestRedactL4SortCodeIsNotADate(t *testing.T) {
	runRedactRows(t, []redactRow{
		{"sort code that looks like a date", "20-12-45", []string{"20-12-45"}, nil},
		{"sort code label", "Sort code 20-12-25 Account 12345678", []string{"20-12-25", "12345678"}, []string{"Sort code", "Account"}},
		{"sort code colon", "sort code: 20-12-25", []string{"20-12-25"}, nil},
		{"sort code upper case number", "SORT CODE NO. 20-12-25", []string{"20-12-25"}, nil},
		{"sort code number hash", "Sort Code #20-12-25", []string{"20-12-25"}, nil},
		{"a real date elsewhere", "Dated 20-12-25", nil, []string{"20-12-25"}},
		{"a date a year back", "Date 28/11/2025", nil, []string{"28/11/2025"}},
		{"too old", "Date 28/11/1999 ref 5", []string{"1999"}, nil},
	})
}

func TestRedactK1DatesWithAMonthNameKeepTheirYear(t *testing.T) {
	keep := []string{
		"15 Nov 2026  15 Dec 2026",
		"28 Nov 2026 10:30",
		"Nov 28 2026",
		"Nov 28, 2026",
		"28th November 2026",
		"28-Nov-2026",
		"28-Nov-26",
		"Date: 3 April 2026",
		"Due 1 January 2027",
		"Sept 2 2026",
		"Invoiced 3rd Mar. 2026",
	}
	for _, in := range keep {
		if got := redactT(in); got != in {
			t.Errorf("changed %q to %q", in, got)
		}
	}
	runRedactRows(t, []redactRow{
		{"number then a named date", "12345678 15 Nov 2026", []string{"12345678"}, []string{"15 Nov 2026"}},
		{"named date then number", "15 Nov 2026 12345678", []string{"12345678"}, []string{"15 Nov 2026"}},
		{"day touching a digit", "1234515 Nov 2026", []string{"1234515"}, nil},
		{"year touching a digit", "28 Nov 20261234", []string{"20261234"}, nil},
		{"two digit year only with hyphens", "28 Nov 26 123456", []string{"123456"}, nil},
		{"day out of range is not protected", "99 Nov 2026 12345", []string{"12345"}, nil},
		{"year out of range is not protected", "28 Nov 1999 123", []string{"1999"}, []string{"28 Nov"}},
	})
	for in, want := range map[string]string{
		"1234 15 Nov 2026 5678":   "[removed] 15 Nov 2026 [removed]",
		"12345678 15 Nov 2026":    "[removed] 15 Nov 2026",
		"Acc 1234 5678 28-Nov-26": "Acc [removed] 28-Nov-26",
	} {
		if got := redactT(in); got != want {
			t.Errorf("%q gave %q, want %q", in, got, want)
		}
	}
}

func TestRedactK2MoreAmounts(t *testing.T) {
	keep := []string{"1.234,50", "1234,50", "Total EUR 1.234,50", "AUD 1,613.04", "1,613.04", "$12,345.00", "Total $1250"}
	for _, in := range keep {
		if got := redactT(in); got != in {
			t.Errorf("changed %q to %q", in, got)
		}
	}
	runRedactRows(t, []redactRow{
		{"bare grouped number", "125,000", []string{"125,000"}, nil},
		{"grouped number after a sign", "$125,000", []string{"125,000"}, nil},
		{"grouped number after a code", "AUD 125,000", []string{"125,000"}, nil},
		{"grouped seven digits after a code", "USD 1,250,000", []string{"1,250,000"}, nil},
		{"grouped number after a sign and a space", "$ 125,000", []string{"125,000"}, nil},
		{"code before an ungrouped number", "AUD 12345678", []string{"12345678"}, nil},
		{"sign before an ungrouped number", "$12345678", []string{"12345678"}, nil},
		{"code that is not a currency", "ABN 51,824,753", []string{"824,753"}, nil},
		{"grouped like an account", "AUD 12,345,678,901", []string{"345,678"}, nil},
		{"seven digits of decimal comma", "Ref 1234567,50", []string{"1234567"}, nil},
	})
}

func TestRedactK3SwiftNeedsACodeNotAWord(t *testing.T) {
	keep := []string{
		"SWIFT ELECTRICAL SERVICES",
		"CUBIC CAPACITY",
		"SWIFT CARRIERS",
		"Swift repair of the tender",
	}
	for _, in := range keep {
		if got := redactT(in); got != in {
			t.Errorf("changed %q to %q", in, got)
		}
	}
	runRedactRows(t, []redactRow{
		{"digit, no colon", "SWIFT NWBKGB2L", []string{"NWBKGB2L"}, []string{"SWIFT"}},
		{"colon, no digit", "SWIFT: DEUTDEFF", []string{"DEUTDEFF"}, nil},
		{"the word code, no digit", "SWIFT code DEUTDEFF", []string{"DEUTDEFF"}, nil},
		{"lower to upper before the label", "DueSWIFT CTBAAU2S", []string{"CTBAAU2S"}, []string{"Due"}},
		{"capitalised word after the code", "SWIFT CTBAAU2STotal", []string{"CTBAAU2S"}, []string{"Total"}},
		{"lower case after the code", "SWIFT: CTBAAU2Stotal", []string{"CTBAAU2S"}, nil},
		{"eleven characters", "BIC NATAAU33XXX", []string{"NATAAU33XXX"}, nil},
		{"a label inside a word", "CUBIC: CTBAAU2S", nil, []string{"CTBAAU2S"}},
	})
}

// M1: a labelled IBAN ends where its check digits say, so what follows it is not
// eaten.
func TestRedactM1LabelledIBANStopsAtItsEnd(t *testing.T) {
	runRedactRows(t, []redactRow{
		{"amount after", "IBAN DE89 3704 0044 0532 0130 00 EUR 1234.50", []string{"3704", "0532", "0130"}, []string{"EUR 1234.50"}},
		{"amount after, compact", "IBAN DE89370400440532013000 EUR 1234.50", []string{"3704", "0532"}, []string{"EUR 1234.50"}},
		{"letters glued after", "IBAN DE89370400440532013000EUR", []string{"3704", "0532"}, []string{"EUR"}},
		{"mistyped, the tail of its last token goes too", "IBAN GB00 1234 5678 9012 3456 78.50", []string{"1234 5678", "9012", "78.50", ".50"}, []string{"IBAN"}},
		{"mistyped, nothing after", "IBAN: GB00 1234 5678 9012 3456 78", []string{"1234 5678", "9012 3456"}, nil},
	})
	if got := redactT("IBAN DE89 3704 0044 0532 0130 00 EUR 1234.50"); got != "IBAN [removed] EUR 1234.50" {
		t.Errorf("gave %q", got)
	}
}

// M6: a labelled IBAN goes across any gap on its line; so does an unlabelled one
// whose check digits come out. Lower case counts.
func TestRedactM6IBANAcrossAnyGap(t *testing.T) {
	runRedactRows(t, []redactRow{
		{"hyphen gap", "IBAN BE68 5390 075 - 47034", []string{"5390", "47034", "075"}, []string{"IBAN"}},
		{"slash gap", "IBAN DE89 3704 0044 053 / 20130", []string{"3704", "20130", "053"}, []string{"IBAN"}},
		{"two spaces, letters in the middle", "IBAN FR14 2004 1010 0505 0001  3M02 606", []string{"2004", "3M02", "606"}, []string{"IBAN"}},
		{"slashes everywhere", "IBAN FR14/2004/1010/0505/0001/3M02/606", []string{"2004", "3M02", "606"}, []string{"IBAN"}},
		{"gap between the label and the IBAN", "IBAN - : / GB29 NWBK 6016 1331 9268 19", []string{"NWBK", "6016", "9268"}, []string{"IBAN"}},
		{"label, line break, IBAN", "IBAN:\nGB29 NWBK 6016 1331 9268 19", []string{"NWBK", "6016", "9268"}, nil},
		{"lower case, labelled", "iban de89 3704 0044 0532 0130 00", []string{"3704", "0532", "0130"}, []string{"iban"}},
		{"lower case, labelled, odd gaps", "iban gb29-nwbk/6016 . 1331 | 9268 - 19", []string{"6016", "1331", "9268"}, nil},
		{"unlabelled, slashes", "FR14/2004/1010/0505/0001/3M02/606", []string{"2004", "1010", "3M02", "606"}, nil},
		{"unlabelled, mixed gaps", "Send to DE89-3704 / 0044 . 0532 | 0130 - 00 please", []string{"3704", "0044", "0532", "0130"}, []string{"Send to", "please"}},
		{"unlabelled, lower case", "de89 3704 0044 0532 0130 00", []string{"3704", "0044", "0532", "0130"}, nil},
		{"unlabelled, lower case, slashes", "gb29/nwbk/6016/1331/9268/19", []string{"6016", "1331", "9268"}, nil},
		// A mistyped one loses what follows it on the line, a total included.
		{"mistyped, the total goes too", "IBAN DE88 3704 0044 0532 0130 00 EUR 1234.50", []string{"3704", "0532", "0130", "1234"}, []string{"IBAN"}},
		{"mistyped, a gap in it", "IBAN GB00 1234 5678 - 9012 3456 / 78", []string{"1234", "5678", "9012", "3456", "78"}, nil},
		{"a line break ends it", "IBAN GB00 1234 5678\n9012 3456", []string{"1234", "5678"}, nil},
	})
	if got := redactT("IBAN BE68 5390 075 - 47034 Total 513.04"); got != "IBAN [removed] Total 513.04" {
		t.Errorf("gave %q", got)
	}
}

// M7: a gap inside an IBAN's first four characters, and a total that follows an
// IBAN is not lost to a chance check-digit match.
func TestRedactM7IBANGapInItsFirstFour(t *testing.T) {
	runRedactRows(t, []redactRow{
		{"gap after the country", "IBAN FR 14 2004 1010 0505 0001 3M02 606", []string{"2004", "3M02", "M02", "606"}, []string{"IBAN"}},
		{"gaps, mistyped", "IBAN FR 76 30004 00003 12A34 56B78 C9 43", []string{"30004", "A34", "56B78", "C9 43"}, []string{"IBAN"}},
		{"gap after every character", "IBAN: F R 7 6 3 0 0 0 4 0 0 0 0 3 A 1 2 3 4 B 5 6 7 8 C 9 4 3", []string{"3 0 0 0", "A 1 2 3", "B 5 6 7", "C 9 4"}, []string{"IBAN"}},
		{"unlabelled, gap after the country", "Send to FR 14 2004 1010 0505 0001 3M02 606 please", []string{"2004", "1010", "3M02", "606"}, []string{"Send to", "please"}},
		{"unlabelled, gap between check digits", "Send to FR1 4 2004 1010 0505 0001 3M02 606 please", []string{"2004", "1010", "3M02", "606"}, []string{"please"}},
	})
	for _, in := range []string{
		"IBAN payments welcome, invoice date 15/11/2026, total 330.00",
		"Please pay by IBAN transfer. Total 1,613.04 due 15 Dec 2026",
		"AT 15 Nov 2026",
		"Due AT 15 Nov 2026 Total 330.00",
	} {
		if got := redactT(in); got != in {
			t.Errorf("changed %q to %q", in, got)
		}
	}
}

// The leaks the reviews found that no table above holds; with those tables
// (M5 amounts and signs, L2 glued amounts, M3 dotted groups, M6 and M7 IBANs, M2
// SWIFT) they keep every one closed.
func TestRedactReviewLeaksStayClosed(t *testing.T) {
	runRedactRows(t, []redactRow{
		{"amount, a number, then a code", "$ 53662 248,916 AUD", []string{"53662", "248,916"}, nil},
		{"spaced hyphen, wide gap", "BSB 062 - 000   Acc 1234 - 5678", []string{"062", "000", "1234", "5678"}, []string{"BSB", "Acc"}},
		{"card with bars", "Card 4111|1111|1111|1111", []string{"4111", "1111"}, []string{"Card"}},
		{"card with tabs", "4111\t1111\t1111\t1111", []string{"4111", "1111"}, nil},
		{"account glued to an amount", "Account Number: 12345678513.04", []string{"12345678"}, nil},
		{"dotted groups of four", "12.3456.7812.3456.78", []string{"12.34", "56.78"}, nil},
	})
}

func TestRedactM8TotalAfterAnIBANIsKept(t *testing.T) {
	for in, want := range map[string]string{
		"IBAN DE89 3704 0044 0532 0130 00 Total 513.04":         "IBAN [removed] Total 513.04",
		"IBAN: BE68 5390 0754 7034 Due 28/11/2026 Total 220.04": "IBAN: [removed] Due 28/11/2026 Total 220.04",
		"IBAN: NL91 ABNA 0417 1643 00 Total 166.04":             "IBAN: [removed] Total 166.04",
	} {
		if got := redactT(in); got != want {
			t.Errorf("%q gave %q, want %q", in, got, want)
		}
	}
	rng := rand.New(rand.NewSource(97))
	for _, spec := range genIBANSpecs {
		for cents := 10000; cents < 100000; cents += 91 {
			total := fmt.Sprintf("Total %d.%02d", cents/100, cents%100)
			iban := genMakeIBAN(rng, spec.country, spec.bban)
			var groups []string
			for i := 0; i < len(iban); i += 4 {
				groups = append(groups, iban[i:min(i+4, len(iban))])
			}
			spaced := strings.Join(groups, " ")
			for _, in := range []string{"IBAN " + spaced + " " + total, "Send to " + spaced + " " + total} {
				if got := redactT(in); !strings.HasSuffix(got, "[removed] "+total) || strings.Contains(got, iban[4:8]) {
					t.Fatalf("%q gave %q", in, got)
				}
			}
		}
	}
}

// A very long line of IBAN-shaped groups is redacted in well under a second.
func TestRedactLongLineIsFast(t *testing.T) {
	for _, group := range []string{"AB12 ", "AB12/", "AB12 - ", "IBAN AB12 ", "ab12 "} {
		line := strings.Repeat(group, 24000/len(group))
		start := time.Now()
		redactT(line)
		if d := time.Since(start); d > 500*time.Millisecond {
			t.Errorf("%q: %d characters took %v", group, len(line), d)
		}
	}
}

// M2: a SWIFT or BIC code after any run of separators, with at most one line break.
func TestRedactM2SwiftLayouts(t *testing.T) {
	runRedactRows(t, []redactRow{
		{"bracket", "SWIFT (CTBAAU2S)", []string{"CTBAAU2S"}, []string{"SWIFT"}},
		{"bar", "SWIFT | CTBAAU2S", []string{"CTBAAU2S"}, nil},
		{"equals", "SWIFT = CTBAAU2S", []string{"CTBAAU2S"}, nil},
		{"BIC, no digit", "BIC DEUTDEFF", []string{"DEUTDEFF"}, []string{"BIC"}},
		{"BIC eleven", "BIC: DEUTDEFF500", []string{"DEUTDEFF500"}, nil},
		{"colon and a line break", "SWIFT:\nCTBAAU2S", []string{"CTBAAU2S"}, nil},
		{"colon and CRLF", "SWIFT:\r\nCTBAAU2S", []string{"CTBAAU2S"}, nil},
		{"a bare line break, a digit", "SWIFT\nCTBAAU2S", []string{"CTBAAU2S"}, nil},
		{"a bare line break, NATAAU33", "SWIFT\nNATAAU33", []string{"NATAAU33"}, nil},
		{"capitals glued after", "SWIFT: CTBAAU2SACCOUNT", []string{"CTBAAU2S"}, []string{"ACCOUNT"}},
		{"capitals glued after, plain space", "SWIFT CTBAAU2SACCOUNT", []string{"CTBAAU2S"}, []string{"ACCOUNT"}},
		{"BIC, a word of letters", "BIC CAPACITY 2", []string{"CAPACITY"}, nil},
	})
	for _, in := range []string{
		"SWIFT CARRIERS PTY LTD",
		"SWIFT ELECTRIC PTY LTD",
		"SWIFT MARINE ELECTRICAL PTY LTD",
		"SWIFT\nCARRIERS PTY LTD",
		"SWIFT\n\nCTBAAU2S",
		"SWIFT: ABCDXX2SACCOUNT", // characters 5-6 are not a country
		"SWIFT: DEUTDEFFACCOUNT", // glued, and no digit in it
	} {
		if got := redactT(in); got != in {
			t.Errorf("changed %q to %q", in, got)
		}
	}
}

// M3: dates and amounts the PDF prints together.
func TestRedactM3DatesAndAmountsPrintedTogether(t *testing.T) {
	for _, in := range []string{
		"01/11/2026-30/11/2026",
		"Period 01/11/2026-30/11/2026 Total 513.04",
		"2026-11-01-2026-11-30",
	} {
		if got := redactT(in); got != in {
			t.Errorf("changed %q to %q", in, got)
		}
	}
	for in, want := range map[string]string{
		"28/11/2026513.04":        "28/11/2026 513.04",
		"2026-11-28513.04":        "2026-11-28 513.04",
		"28.11.20260.50":          "28.11.2026 0.50",
		"330.0033.00363.00":       "330.00 33.00 363.00",
		"Total 330,0033,00363,00": "Total 330,00 33,00 363,00",
		"10.0020.0030.0060.00":    "10.00 20.00 30.00 60.00",
	} {
		if got := redactT(in); got != want {
			t.Errorf("%q gave %q, want %q", in, got, want)
		}
	}
	runRedactRows(t, []redactRow{
		{"dotted groups of four are an account", "12.3456.7812.3456.78", []string{"12.34", "56.78"}, nil},
		{"sum does not match", "330.0033.00364.00", []string{"330.00", "364.00"}, nil},
		{"only two amounts", "330.00363.00", []string{"330.00363"}, nil},
		{"leading zero in a part", "10.0005.0015.00", []string{"10.00"}, nil},
		{"a date glued to a leading-zero amount", "28/11/2026013.04", []string{"2026013"}, nil},
		{"a date glued to a bare number", "28/11/20261234567", []string{"1234567"}, nil},
		{"a date glued to two amounts", "28/11/2026513.0413.00", []string{"513.0413"}, nil},
		{"a range of a date and a number", "01/11/2026-3011", nil, nil},
	})
}

// M4: month/day/year, with slashes only.
func TestRedactM4USDates(t *testing.T) {
	for _, in := range []string{"11/28/2026", "11/28/26", "Date 12/13/2026", "1/31/26"} {
		if got := redactT(in); got != in {
			t.Errorf("changed %q to %q", in, got)
		}
	}
	runRedactRows(t, []redactRow{
		{"hyphens are a sort code", "11-28-26", []string{"11-28-26"}, nil},
		{"dots are not a US date", "11.28.26", []string{"11.28.26"}, nil},
		{"US date after a sort code", "Sort code 11/28/26", []string{"11/28/26"}, nil},
		{"second part under 13 is not US", "13/12/2026 12/12/12", nil, nil},
		{"day 32", "11/32/2026 1", []string{"11/32/2026"}, nil},
		{"month 13 and day 28 is not a date", "13/28/2026", []string{"13/28/2026"}, nil},
	})
}

// M5: only an amount with its cents is kept. A whole number is never an amount,
// whatever sign or code stands beside it.
func TestRedactM5WholeAmounts(t *testing.T) {
	runRedactRows(t, []redactRow{
		{"account split by a dollar sign", "Acc 1234$5678", []string{"1234", "5678"}, nil},
		{"account split by a pound sign", "Account 12345 £ 67890", []string{"12345", "67890"}, nil},
		{"account split by two pound signs", "Account 1234£5678£9012", []string{"1234", "5678", "9012"}, nil},
		{"sign then a loose number", "Pay $123,456 78901", []string{"123,456", "78901"}, nil},
		{"code then a loose number", "AUD 123,456 78901", []string{"123,456", "78901"}, nil},
		{"code then a grouped number", "AUD 123,456", []string{"123,456"}, nil},
		{"total before a grouped number", "Total AUD 125,000", []string{"125,000"}, []string{"Total"}},
		{"total, number, then code", "Total 125,000 AUD", []string{"125,000"}, []string{"Total"}},
		{"a row of whole dollars", "$500 $50 $550", []string{"500", "550"}, nil},
		{"loose token before the grouped one", "12 345,678 AUD", []string{"345,678", "12"}, nil},
		{"sign then two numbers", "$12345 67890", []string{"12345", "67890"}, nil},
		{"sign, space, hyphen", "$ 12345 - 678", []string{"12345", "678"}, nil},
		{"six digits after a sign", "$123456 $50", []string{"123456"}, nil},
		{"ISO code is not a sign", "AUD 1234 5678", []string{"1234", "5678"}, nil},
		{"chain ending in a loose number", "$500 $50 $550 12345678", []string{"550", "12345678", "500"}, nil},
	})
}

func TestCleanInvoiceTextTakesTheMarkerOut(t *testing.T) {
	for in, want := range map[string]string{
		"Yanmar [removed]":                    "Yanmar",
		"Fitted impeller [removed]":           "Fitted impeller",
		"[removed]":                           "",
		"[removed] Marine":                    "Marine",
		"Invoice [removed], paid":             "Invoice, paid",
		"Part [removed] and [removed] fitted": "Part and fitted",
		"Yanmar [removed].":                   "Yanmar.",
		"Ref: [removed]":                      "Ref",
		"Yanmar 4JH57":                        "Yanmar 4JH57",
		"Total (incl. GST).":                  "Total (incl. GST).",
		// Only what touched the marker is tidied.
		"(Yanmar) 4JH [removed]":            "(Yanmar) 4JH",
		"[removed] (Hamilton) Marine":       "(Hamilton) Marine",
		"Fitted .5 hp pump [removed]":       "Fitted .5 hp pump",
		"Fitted [removed] .5 hp pump":       "Fitted .5 hp pump",
		"Part ([removed]) fitted":           "Part fitted",
		"(Part [removed]) fitted":           "(Part) fitted",
		"[removed], Marine":                 "Marine",
		"Fitted (the pump) [removed] (new)": "Fitted (the pump) (new)",
		// Punctuation the marker leaves behind.
		"Replaced pump, [removed], and hose": "Replaced pump, and hose",
		"Pump ([removed], spare) fitted":     "Pump (spare) fitted",
		"A ([removed] / [removed]) B":        "A B",
		"Fitted pump - [removed] - and hose": "Fitted pump - and hose",
		"[removed]. Replaced the pump":       "Replaced the pump",
	} {
		if got := cleanInvoiceText(in, 300); got != want {
			t.Errorf("cleanInvoiceText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCheckInvoiceReplyTreatsAMarkerOnlyValueAsMissing(t *testing.T) {
	var r inboxInvoiceReply
	r.Fields.Who = "[removed]"
	r.Fields.Description = "Fitted impeller [removed]"
	r.EquipmentHint = "Yanmar [removed]"
	r.DateAsPrinted = "[removed]"
	a := checkInvoiceReply(r, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), nil)
	if _, ok := a.fields["who"]; ok || a.missing["who"] == "" {
		t.Errorf("who: fields %v missing %v", a.fields, a.missing)
	}
	if a.fields["description"] != "Fitted impeller" {
		t.Errorf("description: %v", a.fields)
	}
	if a.hint != "Yanmar" || a.printed != "" {
		t.Errorf("hint %q printed %q", a.hint, a.printed)
	}
}
