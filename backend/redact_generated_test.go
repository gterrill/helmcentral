package main

import (
	"fmt"
	"math/rand"
	"regexp"
	"sort"
	"strings"
	"testing"
	"unicode"
)

// A seeded generator of invoice lines, each holding one planted payment number
// laid out in a random way. The checker below does not use anything from
// redact.go: it strips what is left of the line down to digits and looks for six
// digits of the planted number in a row.
//
// Classes left out of the generator on purpose, because redact.go cannot tell
// them from a real date or amount without losing real dates or amounts. Each
// one is a leak the help page names:
//
//   - A number split so that a piece reads as a date or an amount ("1234.56",
//     "12/11/26"). genRejected drops those.
//   - A date or an amount glued straight onto the last group of a number written
//     in more than one group, or onto its first ("$30" then "2,764" is the
//     amount "$302,764") ("123 456" then "513.04" with no space is
//     "456513.04", an amount of six digits; "55308. 1" then "3/4/26" is the date
//     "13/4/26"). The account's own digits are mostly left behind.
//   - A number split over a line break, or by a letter ("4111 x 1111"), which
//     are never joined on purpose.
//
// Whole-dollar amounts ("$500", "AUD 125,000") are not protected, so they are
// neither decoys nor excluded: a number laid out beside a currency sign or code,
// or between signs, is attacked like any other.
//
// An IBAN line plants a valid IBAN (check digits worked out below) laid out with
// the same gaps, labelled or not, in either case. It counts as a leak when four
// digits in a row of the number after its country code and check digits survive
// (the BBAN's own digit runs, with only separators dropped from the output, so a
// marker or a letter breaks a run). Its first four characters (country code and
// check digits) are kept together, and a last group that ends in a letter is not
// glued to a letter that follows it, as the end of the number could not be told.

type genSep struct{ raw, canon string }

// genSeps are the ways to join two groups: as written, and with every look-alike
// dash and zero-width character in its plain form (for genRejected). The code
// points are written as numbers so the invisible ones can be read.
func genSepTable() []genSep {
	table := []genSep{
		{" ", " "}, {"  ", "  "}, {"\t", "  "}, {" \t ", "   "}, {"-", "-"}, {" - ", " - "},
		{"/", "/"}, {" / ", " / "}, {".", "."}, {". ", ". "}, {",", ","}, {", ", ", "}, {":", ":"}, {" : ", " : "},
		{"|", "|"}, {" | ", " | "}, {"_", "_"}, {"*", "*"}, {"(", "("}, {")", ")"}, {") ", ") "}, {" (", " ("},
		{"[", "["}, {"]", "]"}, {"'", "'"}, {"", ""},
	}
	for _, r := range []rune{0x2013, 0x2014, 0x2011, 0x2212, 0x00ad, 0xfe63, 0xff0d, 0x2010, 0x2012, 0x2015, 0x301c} {
		table = append(table, genSep{string(r), "-"}, genSep{" " + string(r) + " ", " - "})
	}
	for _, r := range []rune{0x00b7, 0x2022} {
		table = append(table, genSep{string(r), string(r)}, genSep{" " + string(r) + " ", " " + string(r) + " "})
	}
	for _, r := range []rune{0x200b, 0x200c, 0x200d, 0x2060, 0xfeff} {
		table = append(table, genSep{string(r), ""})
	}
	for _, r := range []rune{'$', 0xa3, 0x20ac, 0xa5} {
		s := string(r)
		table = append(table, genSep{s, s}, genSep{" " + s + " ", " " + s + " "}, genSep{s + " ", s + " "}, genSep{" " + s, " " + s})
	}
	table = append(table, genSep{" " + string(rune(0x200b)), " "})
	for _, r := range []rune{0x00a0, 0x202f, 0x2009, 0x3000} {
		table = append(table, genSep{string(r), " "})
	}
	return table
}

var genSeps = genSepTable()

type genNeighbour struct {
	text  string
	kind  string // "label", "date", "amount", "currency"
	decoy bool   // a planted date or amount, taken out of the output before checking
	// shown is what the decoy looks like in the output, when the rules write it
	// differently ("28/11/2026513.04" comes out as "28/11/2026 513.04"); text if blank.
	shown string
}

// genDecoy is the text to take out of the output for a neighbour.
func (n genNeighbour) genDecoy() string {
	if n.shown != "" {
		return n.shown
	}
	return n.text
}

// genGluedDecoys are decoys the PDF printed together, and what they come out as.
var genGluedDecoys = []struct{ text, shown string }{
	{"28/11/2026513.04", "28/11/2026 513.04"},
	{"2026-11-28513.04", "2026-11-28 513.04"},
	{"330.0033.00363.00", "330.00 33.00 363.00"},
	{"100.0020.00120.00", "100.00 20.00 120.00"},
}

var (
	genLabels = []string{"Acc", "BSB", "Account Number:", "A/C", "Total", "Pay to", "x", "Ref", "Card", "Payee", "to", "Sort code", "Bank:", "Number"}
	genDates  = []string{
		"28/11/2026", "3/4/26", "28.11.2025", "2026-11-28", "28-11-2026", "15 Nov 2026", "Nov 28 2026",
		"Nov 28, 2026", "28th November 2026", "28-Nov-2026", "28-Nov-26", "1 Jan 2027", "2/12/2024",
		"11/28/2026", "11/28/26", "12/13/2026", "01/11/2026-30/11/2026", "2026-11-01-2026-11-30",
	}
	genAmounts = []string{
		"$513.04", "513.04", "1,234.50", "$12,345.00", "1.234,50", "1234,50", "330.00", "AUD 1,613.04",
	}
	// Whole-dollar amounts: not decoys, and not protected.
	genWholeAmounts = []string{
		"AUD 125,000", "$125,000", "125,000 AUD", "1,250,000 USD", "$500", "$500 $50 $550", "£ 20", "€30", "$ 12345",
		"AUD 123,456", "123,456 AUD", "Total $1250",
	}
	genCurrency      = []string{"AUD ", "$", "USD ", "$ ", "EUR "}
	genCurrencyRight = []string{" AUD", "AUD", " USD", " $", "$", " EUR", " €"}
	genGlueChars     = []string{"", "", " ", " ", "  "}
)

// Own patterns, so the generator does not rely on redact.go's.
var (
	genDateLikeRE  = regexp.MustCompile(`\d{1,2}[/.\-]\d{1,2}[/.\-]\d{2}|\d{4}[/.\-]\d{1,2}[/.\-]\d{1,2}`)
	genMoneyLikeRE = regexp.MustCompile(`\d[.,]\d{2}(?:\D|$)`)
)

func genNumberDigits(rng *rand.Rand) string {
	var n int
	switch rng.Intn(3) {
	case 0: // BSB and account
		n = 6 + 6 + rng.Intn(5)
	case 1: // account
		n = 6 + rng.Intn(7)
	default: // card
		n = 15 + rng.Intn(2)
	}
	b := make([]byte, n)
	for i := range b {
		b[i] = byte('0' + rng.Intn(10))
	}
	if b[0] == '0' && rng.Intn(2) == 0 {
		b[0] = '4'
	}
	return string(b)
}

// genPlanted lays the digits out in groups. It returns the text as written and
// the same with every look-alike dash and zero-width character in its plain
// form, for genRejected.
func genPlanted(rng *rand.Rand, digits string) (raw, canon string) {
	var groups []string
	for rest := digits; rest != ""; {
		n := 1 + rng.Intn(6)
		if rng.Intn(3) > 0 {
			n = 3 + rng.Intn(4) // mostly groups of three to six
		}
		if n > len(rest) {
			n = len(rest)
		}
		groups = append(groups, rest[:n])
		rest = rest[n:]
	}
	one := genSeps[rng.Intn(len(genSeps))]
	var rb, cb strings.Builder
	fullwidth := rng.Intn(10) == 0
	for i, g := range groups {
		if i > 0 {
			s := one
			if rng.Intn(10) < 3 { // sometimes every gap is its own
				s = genSeps[rng.Intn(len(genSeps))]
			}
			rb.WriteString(s.raw)
			cb.WriteString(s.canon)
		}
		cb.WriteString(g)
		if fullwidth {
			g = strings.Map(func(r rune) rune { return r - '0' + 0xFF10 }, g)
		}
		rb.WriteString(g)
	}
	return rb.String(), cb.String()
}

// genRejected says the planted text, as written, contains a piece that reads as
// a date or an amount on its own (the first excluded class above).
func genRejected(canon string) bool {
	return genDateLikeRE.MatchString(canon) || genMoneyLikeRE.MatchString(canon)
}

// genNeighbour1 is something printed beside the planted number; right is true for
// the side after it, where a currency sign or code comes after the number.
func genNeighbour1(rng *rand.Rand, right bool) genNeighbour {
	switch rng.Intn(8) {
	case 0, 1:
		return genNeighbour{text: genLabels[rng.Intn(len(genLabels))], kind: "label"}
	case 2:
		return genNeighbour{text: genDates[rng.Intn(len(genDates))], kind: "date", decoy: true}
	case 3:
		return genNeighbour{text: genAmounts[rng.Intn(len(genAmounts))], kind: "amount", decoy: true}
	case 4:
		g := genGluedDecoys[rng.Intn(len(genGluedDecoys))]
		return genNeighbour{text: g.text, kind: "glued", decoy: true, shown: g.shown}
	case 5:
		return genNeighbour{text: genWholeAmounts[rng.Intn(len(genWholeAmounts))], kind: "whole"}
	}
	if right {
		return genNeighbour{text: genCurrencyRight[rng.Intn(len(genCurrencyRight))], kind: "currency"}
	}
	return genNeighbour{text: genCurrency[rng.Intn(len(genCurrency))], kind: "currency"}
}

type genLine struct {
	line, digits, class string
	decoys              []string
	ibanRuns            []string // the digit runs of an IBAN's BBAN, when the line plants one
}

// genIBANSpecs are IBAN layouts by country: n a digit, a a capital letter, c a
// capital letter or a digit.
var genIBANSpecs = []struct{ country, bban string }{
	{"DE", "nnnnnnnnnnnnnnnnnn"},
	{"GB", "aaaannnnnnnnnnnnnn"},
	{"FR", "nnnnnnnnnncccccccccccnn"},
	{"IT", "annnnnnnnnncccccccccccc"},
	{"BE", "nnnnnnnnnnnn"},
	{"NL", "aaaannnnnnnnnn"},
	{"ES", "nnnnnnnnnnnnnnnnnnnn"},
	{"CH", "nnnnncccccccccccc"},
	{"PL", "nnnnnnnnnnnnnnnnnnnnnnnn"},
}

// genMakeIBAN builds a valid IBAN for a layout, working the check digits out
// here (mod 97 of the number with the country and "00" moved to the end).
func genMakeIBAN(rng *rand.Rand, country, layout string) string {
	b := make([]byte, len(layout))
	for i, k := range []byte(layout) {
		switch k {
		case 'n':
			b[i] = byte('0' + rng.Intn(10))
		case 'a':
			b[i] = byte('A' + rng.Intn(26))
		default:
			if rng.Intn(2) == 0 {
				b[i] = byte('0' + rng.Intn(10))
			} else {
				b[i] = byte('A' + rng.Intn(26))
			}
		}
	}
	rest := 0
	for _, c := range string(b) + country + "00" {
		if c >= '0' && c <= '9' {
			rest = (rest*10 + int(c-'0')) % 97
		} else {
			rest = (rest*100 + int(c-'A') + 10) % 97
		}
	}
	return fmt.Sprintf("%s%02d%s", country, 98-rest, b)
}

var genIBANLabels = []string{"IBAN", "IBAN:", "IBAN :", "IBAN No.", "iban", "Iban:", "Bank IBAN", "IBAN #", "IBAN - ", "IBAN: ", "IBAN/"}

// genIBANLine plants a valid IBAN, labelled or not, laid out with random gaps.
func genIBANLine(rng *rand.Rand) genLine {
	spec := genIBANSpecs[rng.Intn(len(genIBANSpecs))]
	iban := genMakeIBAN(rng, spec.country, spec.bban)
	lower := rng.Intn(4) == 0
	if lower {
		iban = strings.ToLower(iban)
	}
	labelled := rng.Intn(2) == 0
	// A labelled IBAN, or an unlabelled one in capitals, may have a gap inside its
	// first four characters; the unlabelled one keeps its two country letters
	// together, as redact.go reads only a capital country at the start of a word.
	first := 4
	switch {
	case labelled:
		first = 1 + rng.Intn(4)
	case !lower:
		first = 2 + rng.Intn(3)
	}
	var groups []string
	groups = append(groups, iban[:first])
	for rest := iban[first:]; rest != ""; {
		n := 1 + rng.Intn(6)
		if rng.Intn(3) > 0 {
			n = 3 + rng.Intn(4)
		}
		if n > len(rest) {
			n = len(rest)
		}
		groups = append(groups, rest[:n])
		rest = rest[n:]
	}
	one := genSeps[rng.Intn(len(genSeps))]
	var rb strings.Builder
	for i, g := range groups {
		if i > 0 {
			s := one
			if rng.Intn(10) < 3 {
				s = genSeps[rng.Intn(len(genSeps))]
			}
			rb.WriteString(s.raw)
		}
		rb.WriteString(g)
	}
	raw := rb.String()
	if labelled {
		label := genIBANLabels[rng.Intn(len(genIBANLabels))]
		gap := []string{"", " ", "  ", " : ", " / ", "-"}[rng.Intn(6)]
		raw = label + gap + raw
	}
	left, right := genNeighbour1(rng, false), genNeighbour1(rng, true)
	if rng.Intn(4) == 0 {
		left = genNeighbour{kind: "none"}
	}
	if rng.Intn(4) == 0 {
		right = genNeighbour{kind: "none"}
	}
	gl, gr := genGlueChars[rng.Intn(len(genGlueChars))], genGlueChars[rng.Intn(len(genGlueChars))]
	if !labelled && !lower && first < 4 && gl == "" {
		gl = " " // the country letters start a word
	}
	last := iban[len(iban)-1]
	if gr == "" && right.text != "" {
		first := right.text[0]
		if first >= '0' && first <= '9' || (last < '0' || last > '9') && (first >= 'A' && first <= 'Z' || first >= 'a' && first <= 'z') {
			gr = " " // the end of the number could not be told
		}
	}
	line := left.text + gl + raw + gr + right.text
	if rng.Intn(3) == 0 {
		line = "Pay " + line + " thanks"
	}
	var decoys []string
	for _, n := range []genNeighbour{left, right} {
		if n.decoy {
			decoys = append(decoys, n.genDecoy())
		}
	}
	// A window that is also part of a neighbour's own digits is not counted: the
	// neighbour may be left as it was, or cut a little by a chance check hit, and
	// four digits cannot then be told from the number's.
	var own []string
	for _, n := range []genNeighbour{left, right} {
		own = append(own, testDigitsOnly(n.text), testDigitsOnly(n.genDecoy()))
	}
	var runs []string
	for _, r := range strings.FieldsFunc(iban[4:], func(r rune) bool { return r < '0' || r > '9' }) {
	windows:
		for i := 0; i+4 <= len(r); i++ {
			for _, o := range own {
				if strings.Contains(o, r[i:i+4]) {
					continue windows
				}
			}
			runs = append(runs, r[i:i+4])
		}
	}
	class := fmt.Sprintf("iban %s labelled %t|%s|%s", spec.country, labelled, left.kind, right.kind)
	return genLine{line: line, class: class, decoys: decoys, ibanRuns: runs}
}

func genOneLine(rng *rand.Rand) genLine {
	if rng.Intn(3) == 0 {
		return genIBANLine(rng)
	}
	for {
		digits := genNumberDigits(rng)
		raw, canon := genPlanted(rng, digits)
		if genRejected(canon) {
			continue
		}
		multi := strings.TrimFunc(canon, func(r rune) bool { return r >= '0' && r <= '9' }) != ""
		left, right := genNeighbour1(rng, false), genNeighbour1(rng, true)
		if rng.Intn(4) == 0 {
			left = genNeighbour{kind: "none"}
		}
		if rng.Intn(4) == 0 {
			right = genNeighbour{kind: "none"}
		}
		gl, gr := genGlueChars[rng.Intn(len(genGlueChars))], genGlueChars[rng.Intn(len(genGlueChars))]
		if multi && gr == "" && right.text != "" && right.text[0] >= '0' && right.text[0] <= '9' {
			gr = " " // the second excluded class
		}
		if multi && gl == "" && left.text != "" && left.text[len(left.text)-1] >= '0' && left.text[len(left.text)-1] <= '9' {
			gl = " " // the second excluded class, glued onto the first group
		}
		line := left.text + gl + raw + gr + right.text
		if rng.Intn(3) == 0 {
			line = "Pay " + line + " thanks"
		}
		var decoys []string
		for _, n := range []genNeighbour{left, right} {
			if n.decoy {
				decoys = append(decoys, n.genDecoy())
			}
		}
		class := fmt.Sprintf("%s|%s|glued %t/%t", left.kind, right.kind, gl == "", gr == "")
		return genLine{line: line, digits: digits, class: class, decoys: decoys}
	}
}

// genSurvives is the checker: with the planted dates and amounts taken out of
// what is left, and everything but digits stripped, do six digits of the number
// still follow each other in order?
func genSurvives(out string, g genLine) bool {
	for _, d := range g.decoys {
		out = strings.ReplaceAll(out, d, "")
	}
	if g.ibanRuns != nil {
		// A whole-dollar neighbour that is still there as printed is its own
		// digits, not the number's; four of them can match a window by chance.
		for _, w := range genWholeAmounts {
			out = strings.ReplaceAll(out, w, "")
		}
		// Only separators are dropped, so a letter or a marker breaks a run.
		kept := strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' {
				return r
			}
			return -1
		}, out)
		for _, w := range g.ibanRuns {
			if strings.Contains(kept, w) {
				return true
			}
		}
		return false
	}
	var b strings.Builder
	for _, r := range out {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r >= 0xFF10 && r <= 0xFF19: // a full-width digit left as it was
			b.WriteRune(r - 0xFF10 + '0')
		case unicode.IsDigit(r):
			b.WriteRune('?')
		}
	}
	left := b.String()
	for i := 0; i+6 <= len(g.digits); i++ {
		if strings.Contains(left, g.digits[i:i+6]) {
			return true
		}
	}
	return false
}

func TestRedactGeneratedLayoutsLeakNoPlantedNumber(t *testing.T) {
	runGeneratedLayouts(t, 20261212, 12000)
}

func runGeneratedLayouts(t *testing.T, seed int64, lines int) {
	t.Helper()
	rng := rand.New(rand.NewSource(seed))
	type failure struct{ in, out string }
	byClass := map[string][]failure{}
	failed := 0
	for i := 0; i < lines; i++ {
		g := genOneLine(rng)
		out := redactT(g.line)
		if genSurvives(out, g) {
			failed++
			byClass[g.class] = append(byClass[g.class], failure{g.line, out})
		}
		if again := redactT(out); again != out {
			t.Fatalf("not idempotent: %q gave %q then %q", g.line, out, again)
		}
	}
	if failed == 0 {
		return
	}
	var classes []string
	for c := range byClass {
		classes = append(classes, c)
	}
	sort.Strings(classes)
	t.Errorf("%d of %d lines leaked six digits of the planted number", failed, lines)
	for _, c := range classes {
		fs := byClass[c]
		t.Errorf("class %s: %d lines", c, len(fs))
		for i := 0; i < len(fs) && i < 3; i++ {
			t.Errorf("   %q -> %q", fs[i].in, fs[i].out)
		}
	}
}
