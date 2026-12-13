package main

import (
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/language"
)

// Payment details are taken out of a document's text on the boat before the text
// goes to a model (ADR 0318 for Inbox invoices).

// paymentRemoved replaces what redactPaymentDetails takes out.
const paymentRemoved = "[removed]"

// paymentMonthPattern is a month's name or its abbreviation, in any case.
const paymentMonthPattern = `(?i:jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|may|june?|july?|aug(?:ust)?|sep(?:t(?:ember)?)?|oct(?:ober)?|nov(?:ember)?|dec(?:ember)?)`

var (
	// The label of an IBAN, whatever its check digits say. It may follow a letter
	// or a digit directly ("BankIBAN"), so there is no word boundary before it.
	paymentIBANLabelRE = regexp.MustCompile(`(?i:IBAN)`)
	// The label of a SWIFT or BIC code: the word, and a little label text that may
	// follow ("SWIFT Code (BIC)", "SWIFT/BIC", "BIC (SWIFT)"). The separator after
	// it and whether a code follows are judged in redactSwift.
	paymentSwiftLabelRE = regexp.MustCompile(`(?i:(swift|bic)((?:[ \t/(\-]*(?:code|no|number|swift|bic|address)\b\)?\.?)*))`)
	// Two or more markers with at most one separator between them.
	paymentMarkersRE = regexp.MustCompile(`\[removed\](?:[ \-/.,]?\[removed\])+`)
	// An amount: two decimals after at most six digits (or digits grouped in
	// thousands), the point or the comma being the decimal mark. A bare integer is
	// never one, and neither is a long number with an amount glued on its end.
	paymentMoneyRE     = regexp.MustCompile(`^(?:\d{1,3}(?:,\d{3})+|\d{1,6})\.\d{2}$`)
	paymentMoneyEuroRE = regexp.MustCompile(`^(?:\d{1,3}(?:\.\d{3})+|\d{1,6}),\d{2}$`)
	// A date as three numbers joined by one kind of separator.
	paymentDateParts = regexp.MustCompile(`^(\d{1,4})([/.\-])(\d{1,2})([/.\-])(\d{1,4})$`)
	// A date written with its month's name: "28 Nov 2026", "28th November 2026",
	// "28-Nov-26" (day, month, year) and "Nov 28 2026", "Nov 28, 2026" (month,
	// day, year).
	paymentDayMonthYearRE = regexp.MustCompile(`(\d{1,2})(?i:st|nd|rd|th)?([ \-]+)` + paymentMonthPattern + `(\.?)([ \-]+|, *)(\d{4}|\d{2})`)
	paymentMonthDayYearRE = regexp.MustCompile(paymentMonthPattern + `(\.?)( +)(\d{1,2})(?i:st|nd|rd|th)?(,? +)(\d{4})`)
	// The words "sort code" (and a number sign) just before a number.
	paymentSortCodeRE = regexp.MustCompile(`(?i)sort *code *(?:no\.?|num\.?|number)? *[:#.]* *$`)
)

// paymentPlaceholderBase is where a protected date's stand-in starts in the
// private-use area. normalisePaymentText drops private-use characters, so none
// of the text's own can be mistaken for one.
const (
	paymentPlaceholderBase = 0xE000
	paymentPlaceholderMax  = 6000
)

// normalisePaymentText turns the look-alikes of an ordinary character into it, so
// a pattern cannot be got round by a different one: spaces of any width become
// a space, a tab two spaces, every dash (and the soft hyphen and the minus sign)
// a hyphen, and a digit of another script its ASCII digit. Zero-width and other
// format characters, and private-use ones, are dropped.
func normalisePaymentText(text string) string {
	// A tab becomes two spaces, which keeps cells apart for the model to read.
	// A run of digits goes on across them, and is judged token by token.
	text = strings.ReplaceAll(text, "\t", "  ")
	return strings.Map(func(r rune) rune {
		switch {
		case r == 0x00AD || r == 0x2043 || r == 0x2212 || r == 0xFE63 || r == 0xFF0D || unicode.Is(unicode.Pd, r):
			return '-'
		case unicode.Is(unicode.Zs, r):
			return ' '
		case unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Co, r):
			return -1
		case r > unicode.MaxASCII && unicode.Is(unicode.Nd, r):
			return asciiDigitOf(r)
		}
		return r
	}, text)
}

// asciiDigitOf is the value of a decimal digit written in another script, as an
// ASCII digit. Each script's digits are a block of ten that starts at its zero.
func asciiDigitOf(r rune) rune {
	zero := r
	for unicode.Is(unicode.Nd, zero-1) {
		zero--
	}
	return '0' + (r-zero)%10
}

// redactPaymentDetails takes the payment details out of a document's text before
// it leaves the boat, and puts "[removed]" in their place. See
// redactPaymentDetailsAt.
func redactPaymentDetails(text string) string {
	return redactPaymentDetailsAt(text, time.Now().Year())
}

// redactPaymentDetailsAt is redactPaymentDetails for a given current year, which
// decides what a plausible date is. The rule is default-deny for numbers, so no
// list of labels has to be right:
//
//   - an IBAN after its label (groups apart by any characters but letters,
//     digits and line breaks, in either case), or with no label if its check
//     digits come out, and a SWIFT or BIC code after its label, are removed;
//   - a date written with a month's name is set aside first, so it is kept;
//   - a run of digits is digits with anything between them but a letter or a
//     line break: spaces, dashes, slashes, colons, bars, brackets, dots,
//     zero-width characters. Letters beside the digits do not protect them.
//     Each token of a run (digits with single inner hyphens, slashes, dots or
//     commas) is judged alone: dates and amounts stay, and if the other tokens
//     hold six or more digits between them they are all removed, otherwise they
//     stay too.
//
// A date is day first, year first or (slashes only) month first with a day from
// 13; two dates with four-digit years joined by a hyphen are a range. A date
// glued to one amount, and a token of three or more amounts whose last is the
// sum of the others, are written with spaces between the parts. Only an amount
// with its cents is protected: a whole number is never one, whatever currency
// sign or code stands beside it, because each such exception let an account
// number through.
//
// So an invoice number, an ABN, a phone number or a long part number goes too,
// and so do quantities that add up to six digits ("10  20  30"), a row of
// whole-dollar amounts, a whole-dollar total of six digits and a row of totals
// run together that does not add up. A date or an amount with cents beside a
// removed number stays. Totals with cents and short numbers stay. A run split by a line
// break or a letter is not joined, so table columns keep apart, and a number
// written with letters between its groups is not caught. It is best effort:
// details written without digits (a PayID email, a bank's name) are not caught
// either, and the help page says so.
func redactPaymentDetailsAt(text string, year int) string {
	text = normalisePaymentText(text)
	text = redactLabelledIBANs(text)
	text = redactBareIBANs(text)
	text = redactSwift(text)
	text, dates := protectNamedDates(text, year)
	text = redactDigitRuns(text, year)
	text = restoreNamedDates(text, dates)
	return paymentMarkersRE.ReplaceAllString(text, paymentRemoved)
}

func isDigitByte(b byte) bool { return b >= '0' && b <= '9' }

func isLineBreak(r rune) bool {
	switch r {
	case '\n', '\r', '\v', '\f', 0x85, 0x2028, 0x2029:
		return true
	}
	return false
}

func isPaymentPlaceholder(r rune) bool {
	return r >= paymentPlaceholderBase && r < paymentPlaceholderBase+paymentPlaceholderMax
}

// ── SWIFT and BIC ────────────────────────────────────────────────────────

// redactSwift removes a SWIFT or BIC code after its label. The label starts at a
// non-letter or at a change from lower to upper case ("DueSWIFT"). Between the
// label and the code lie any characters that are not letters or digits, with at
// most one line break. The code is 8 or 11 characters of the BIC shape and ends
// at a boundary, or is the first 8 of capitals glued on ("CTBAAU2SACCOUNT") when
// they hold a digit and characters 5-6 are a country. A code of letters only is
// taken after "BIC", the word "code", or a colon, bar, equals sign or bracket;
// after plain spaces or a bare line break following "SWIFT" it must hold a
// digit, so "SWIFT CARRIERS PTY LTD" is left alone. A SWIFT code with no digit
// in it after only "SWIFT" therefore stays.
func redactSwift(text string) string {
	var out strings.Builder
	copied, from := 0, 0
	for from < len(text) {
		m := paymentSwiftLabelRE.FindStringSubmatchIndex(text[from:])
		if m == nil {
			break
		}
		start, labelEnd := from+m[0], from+m[1]
		word, extra := strings.ToLower(text[from+m[2]:from+m[3]]), strings.ToLower(text[from+m[4]:from+m[5]])
		n, end := 0, labelEnd
		if swiftLabelStarts(text, start) {
			end = swiftSeparatorEnd(text, labelEnd)
			sep := text[labelEnd:end]
			plain := word == "bic" || strings.Contains(extra, "bic") || strings.Contains(extra, "code") || strings.ContainsAny(sep, ":|=()[]")
			n = swiftCodeLen(text, end, plain)
		}
		if n == 0 {
			from = start + 1
			continue
		}
		out.WriteString(text[copied:end])
		out.WriteString(paymentRemoved)
		copied, from = end+n, end+n
	}
	out.WriteString(text[copied:])
	return out.String()
}

// swiftSeparatorEnd is where the run of characters that are neither letters nor
// digits ends after a SWIFT or BIC label, with at most one line break in it
// ("\r\n" is one).
func swiftSeparatorEnd(text string, p int) int {
	breaks := 0
	for p < len(text) {
		r, w := utf8.DecodeRuneInString(text[p:])
		switch {
		case r == '\r' && p+1 < len(text) && text[p+1] == '\n':
			w = 2
			fallthrough
		case isLineBreak(r):
			if breaks++; breaks > 1 {
				return p
			}
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			return p
		}
		p += w
	}
	return p
}

func swiftLabelStarts(text string, start int) bool {
	if start == 0 {
		return true
	}
	prev, _ := utf8.DecodeLastRuneInString(text[:start])
	if !unicode.IsLetter(prev) {
		return true
	}
	first, _ := utf8.DecodeRuneInString(text[start:])
	return unicode.IsLower(prev) && unicode.IsUpper(first)
}

// swiftCodeLen is the length of the code at text[p:], or 0 if there is none.
// plain is true when a colon or the word "code" came before it; otherwise the
// code must hold a digit.
func swiftCodeLen(text string, p int, plain bool) int {
	for _, n := range []int{11, 8} {
		if p+n > len(text) || !swiftShape(text[p:p+n]) || !swiftBoundary(text, p+n) {
			continue
		}
		if plain || countDigits(text[p:p+n]) > 0 {
			return n
		}
	}
	// A code glued to capitals that follow it ("CTBAAU2SACCOUNT"): the first 8
	// characters, if they hold a digit and characters 5-6 are a country.
	if p+8 < len(text) && text[p+8] >= 'A' && text[p+8] <= 'Z' && swiftShape(text[p:p+8]) && countDigits(text[p:p+8]) > 0 && isCountryCode(text[p+4:p+6]) {
		return 8
	}
	return 0
}

// isCountryCode says s is the code of a country.
func isCountryCode(s string) bool {
	r, err := language.ParseRegion(s)
	return err == nil && r.IsCountry()
}

// swiftShape is four letters, two letters, two letters or digits, and for 11
// characters three more letters or digits, all in capitals.
func swiftShape(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		upper := c >= 'A' && c <= 'Z'
		if i < 6 && !upper || i >= 6 && !upper && !isDigitByte(c) {
			return false
		}
	}
	return true
}

// swiftBoundary says a code ends before text[e]: at the end, at anything that is
// not a letter or digit, or where capitals give way to lower case ("CTBAAU2STotal"
// or "CTBAAU2Stotal").
func swiftBoundary(text string, e int) bool {
	if e >= len(text) {
		return true
	}
	r, w := utf8.DecodeRuneInString(text[e:])
	switch {
	case !unicode.IsLetter(r) && !unicode.IsDigit(r):
		return true
	case unicode.IsLower(r):
		return text[e-1] >= 'A' && text[e-1] <= 'Z'
	case unicode.IsUpper(r):
		next, _ := utf8.DecodeRuneInString(text[e+w:])
		return unicode.IsLower(next)
	}
	return false
}

// ── dates with a month's name ────────────────────────────────────────────

// protectNamedDates swaps each date written with a month's name for one
// private-use character, so its day and year are not judged as digits, and
// returns the dates in the order of their characters. A date counts only if its
// day is 1 to 31 and touches no other digit, and its year is plausible and
// touches no other digit; a two-digit year is taken only in the "28-Nov-26" form.
func protectNamedDates(text string, year int) (string, []string) {
	var dates []string
	text = replaceNamedDates(text, paymentDayMonthYearRE, year, &dates, func(m []int, s string) (day, yr string, twoDigitOK bool) {
		return s[m[2]:m[3]], s[m[10]:m[11]], s[m[4]:m[5]] == "-" && s[m[8]:m[9]] == "-"
	})
	text = replaceNamedDates(text, paymentMonthDayYearRE, year, &dates, func(m []int, s string) (day, yr string, twoDigitOK bool) {
		return s[m[6]:m[7]], s[m[10]:m[11]], false
	})
	return text, dates
}

func replaceNamedDates(text string, re *regexp.Regexp, year int, dates *[]string, parts func(m []int, s string) (day, yr string, twoDigitOK bool)) string {
	var out strings.Builder
	copied := 0
	for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
		start, end := m[0], m[1]
		day, yr, twoDigitOK := parts(m, text)
		if len(*dates) >= paymentPlaceholderMax || !namedDateOK(text, start, end, day, yr, twoDigitOK, year) {
			continue
		}
		out.WriteString(text[copied:start])
		out.WriteRune(rune(paymentPlaceholderBase + len(*dates)))
		*dates = append(*dates, text[start:end])
		copied = end
	}
	out.WriteString(text[copied:])
	return out.String()
}

func namedDateOK(text string, start, end int, day, yr string, twoDigitOK bool, year int) bool {
	if d := atoiDigits(day); d < 1 || d > 31 {
		return false
	}
	if end < len(text) && isDigitByte(text[end]) { // the year touches a digit
		return false
	}
	if start > 0 && isDigitByte(text[start-1]) && isDigitByte(text[start]) { // the day touches a digit
		return false
	}
	if start > 0 && !isDigitByte(text[start]) { // a month first: not the end of a word
		if prev, _ := utf8.DecodeLastRuneInString(text[:start]); unicode.IsLetter(prev) {
			return false
		}
	}
	if len(yr) == 2 {
		return twoDigitOK && twoDigitYearPlausible(atoiDigits(yr), year)
	}
	return yearPlausible(atoiDigits(yr), year)
}

func restoreNamedDates(text string, dates []string) string {
	if len(dates) == 0 {
		return text
	}
	var out strings.Builder
	for _, r := range text {
		if i := int(r) - paymentPlaceholderBase; isPaymentPlaceholder(r) && i < len(dates) {
			out.WriteString(dates[i])
			continue
		}
		out.WriteRune(r)
	}
	return out.String()
}

func atoiDigits(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		n = n*10 + int(s[i]-'0')
	}
	return n
}

// yearPlausible is a year from 20 years back to next year.
func yearPlausible(y, now int) bool { return y >= now-20 && y <= now+1 }

// twoDigitYearPlausible reads a two-digit year in the current century, or the
// last if that is past next year, and judges it as yearPlausible does.
func twoDigitYearPlausible(yy, now int) bool {
	y := now/100*100 + yy
	if y > now+1 {
		y -= 100
	}
	return yearPlausible(y, now)
}

// ── runs of digits ───────────────────────────────────────────────────────

// redactDigitRuns judges each run of digits and removes it if redactRunTokens
// says so.
func redactDigitRuns(text string, year int) string {
	var out strings.Builder
	for i := 0; i < len(text); {
		if !isDigitByte(text[i]) {
			out.WriteByte(text[i])
			i++
			continue
		}
		j := runEnd(text, i)
		out.WriteString(redactRunTokens(text, i, j, year))
		i = j
	}
	return out.String()
}

// runEnd is where the run of digits that starts at text[i] ends. A run goes on
// across any characters between two digits except a letter or a line break.
func runEnd(text string, i int) int {
	end := i + 1
	for j := end; j < len(text); {
		if isDigitByte(text[j]) {
			j++
			end = j
			continue
		}
		r, w := utf8.DecodeRuneInString(text[j:])
		if unicode.IsLetter(r) || isLineBreak(r) {
			break
		}
		j += w
	}
	return end
}

func isInnerSeparator(b byte) bool { return b == '-' || b == '/' || b == '.' || b == ',' }

// redactRunTokens judges the run text[start:end] token by token. A token is
// digits with single inner hyphens, slashes, dots or commas; what lies between
// tokens is a gap. Dates and amounts always stay. If the other ("loose") tokens
// hold six or more digits between them, each is replaced by a marker
// (neighbouring loose tokens share one, and the gaps between them go, except for
// a date set aside there); otherwise the run stays as it is. The gaps around the
// tokens that stay are kept. A token that is two amounts or more, or a date and
// an amount, printed together stays but is written with spaces between them.
func redactRunTokens(text string, start, end, year int) string {
	type piece struct {
		gap, tok, shown string
		loose           bool
	}
	run := text[start:end]
	var pieces []piece
	for i := 0; i < len(run); {
		g := i
		for i < len(run) && !isDigitByte(run[i]) {
			i++
		}
		t := i
		i++
		for i < len(run) {
			if isDigitByte(run[i]) {
				i++
			} else if isInnerSeparator(run[i]) && i+1 < len(run) && isDigitByte(run[i+1]) {
				i += 2
			} else {
				break
			}
		}
		p := piece{gap: run[g:t], tok: run[t:i]}
		var safe bool
		p.shown, safe = judgeToken(text, start+t, p.tok, year)
		p.loose = !safe
		pieces = append(pieces, p)
	}
	loose := 0
	for _, p := range pieces {
		if p.loose {
			loose += countDigits(p.tok)
		}
	}
	var out strings.Builder
	if loose < 6 {
		for _, p := range pieces {
			out.WriteString(p.gap + p.shown)
		}
		return out.String()
	}
	afterMarker := false
	for _, p := range pieces {
		switch {
		case !p.loose:
			out.WriteString(p.gap + p.shown)
			afterMarker = false
		case !afterMarker || strings.ContainsFunc(p.gap, isPaymentPlaceholder):
			out.WriteString(p.gap + paymentRemoved)
			afterMarker = true
		}
	}
	return out.String()
}

// judgeToken says whether the token at text[at:] is a date or an amount with its
// cents, and what to write in its place (the token itself, or its parts apart).
// A date right after the words "sort code" is not one. A whole number is never
// an amount, whatever stands beside it.
func judgeToken(text string, at int, tok string, year int) (string, bool) {
	if isMoneyToken(tok) {
		return tok, true
	}
	if shown, ok := dateTokenForms(tok, year); ok {
		if paymentSortCodeRE.MatchString(lineBefore(text, at)) {
			return tok, false
		}
		return shown, true
	}
	if shown, ok := splitAmounts(tok); ok {
		return shown, true
	}
	return tok, false
}

// dateTokenForms reads tok as a date, two dates joined by one hyphen (each with
// a four-digit year), or a date with a four-digit year with one amount glued
// straight onto it. The text to write is tok, or for the last the date and the
// amount with a space between.
func dateTokenForms(tok string, year int) (string, bool) {
	if isDateToken(tok, year) {
		return tok, true
	}
	for i := 0; i < len(tok); i++ {
		if tok[i] == '-' && isFullYearDate(tok[:i], year) && isFullYearDate(tok[i+1:], year) {
			return tok, true
		}
	}
	return gluedDateAmount(tok, year)
}

// isFullYearDate is a date with a four-digit year.
func isFullYearDate(tok string, year int) bool {
	m := paymentDateParts.FindStringSubmatch(tok)
	return m != nil && (len(m[1]) == 4 || len(m[5]) == 4) && isDateToken(tok, year)
}

var paymentGluedDMYRE, paymentGluedYMDRE = func() (*regexp.Regexp, *regexp.Regexp) {
	return regexp.MustCompile(`^(\d{1,2}([/.\-])\d{1,2}[/.\-]\d{4})(\d.*)$`),
		regexp.MustCompile(`^(\d{4}[/.\-]\d{1,2}[/.\-])(\d.*)$`)
}()

// gluedDateAmount splits "28/11/2026513.04" into the date and the amount, if the
// date has a four-digit year and the rest is one amount with no leading zero.
func gluedDateAmount(tok string, year int) (string, bool) {
	if m := paymentGluedDMYRE.FindStringSubmatch(tok); m != nil {
		if isDateToken(m[1], year) && isPlainAmount(m[3]) {
			return m[1] + " " + m[3], true
		}
		return "", false
	}
	if m := paymentGluedYMDRE.FindStringSubmatch(tok); m != nil {
		for _, dayLen := range []int{2, 1} {
			if len(m[2]) > dayLen && isDateToken(m[1]+m[2][:dayLen], year) && isPlainAmount(m[2][dayLen:]) {
				return m[1] + m[2][:dayLen] + " " + m[2][dayLen:], true
			}
		}
	}
	return "", false
}

// isPlainAmount is an amount with no leading zero, except "0.50".
func isPlainAmount(s string) bool {
	return isMoneyToken(s) && (s[0] != '0' || len(s) > 1 && (s[1] == '.' || s[1] == ','))
}

// splitAmounts reads a token that is three or more amounts printed with no space
// between ("330.0033.00363.00") and writes them apart. It does so only if the
// last is the exact sum of the others, in whole cents: an account number in
// groups of four would divide the same way and does not add up. No amount may
// have a leading zero, except "0.50".
func splitAmounts(tok string) (string, bool) {
	var mark byte
	for i := 0; i < len(tok); i++ {
		switch c := tok[i]; {
		case isDigitByte(c):
		case (c == '.' || c == ',') && (mark == 0 || mark == c):
			mark = c
		default:
			return "", false
		}
	}
	parts := strings.Split(tok, string(mark))
	if mark == 0 || len(parts) < 4 || len(parts[len(parts)-1]) != 2 {
		return "", false
	}
	ints, decs := []string{parts[0]}, []string{}
	for _, p := range parts[1 : len(parts)-1] {
		if len(p) < 3 {
			return "", false
		}
		decs, ints = append(decs, p[:2]), append(ints, p[2:])
	}
	decs = append(decs, parts[len(parts)-1])
	var amounts []string
	sum, last := 0, 0
	for i, whole := range ints {
		if len(whole) > 6 || whole[0] == '0' && len(whole) > 1 {
			return "", false
		}
		cents := atoiDigits(whole)*100 + atoiDigits(decs[i])
		if i < len(ints)-1 {
			sum += cents
		}
		last = cents
		amounts = append(amounts, whole+string(mark)+decs[i])
	}
	if last != sum {
		return "", false
	}
	return strings.Join(amounts, " "), true
}

// lineBefore is a little of the text before pos, back to the start of its line.
func lineBefore(text string, pos int) string {
	from := pos - 40
	if from < 0 {
		from = 0
	}
	for i := pos; i > from; {
		r, w := utf8.DecodeLastRuneInString(text[:i])
		if isLineBreak(r) {
			from = i
			break
		}
		i -= w
	}
	return text[from:pos]
}

func countDigits(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		if isDigitByte(s[i]) {
			n++
		}
	}
	return n
}

// isMoneyToken is an amount with exactly two decimals, written 513.04 or
// 513,04: at most six digits before the decimal mark, or any number if the
// thousands are grouped ("1,234.50", "1.234,50"). A bare integer is not one.
func isMoneyToken(tok string) bool {
	return paymentMoneyRE.MatchString(tok) || paymentMoneyEuroRE.MatchString(tok)
}

// isDateToken is a day, month and year (d/m/y, d-m-y, d.m.y with a 2 or 4 digit
// year) or a year, month and day (y-m-d, with a 4 digit year), joined by one
// kind of separator, with plausible values. The year must lie between 20 years
// before year and the year after it.
func isDateToken(tok string, year int) bool {
	m := paymentDateParts.FindStringSubmatch(tok)
	if m == nil || m[2] != m[4] {
		return false
	}
	a, b, c := m[1], m[3], m[5]
	within := func(s string, lo, hi int) bool {
		n := atoiDigits(s)
		return n >= lo && n <= hi
	}
	if len(a) == 4 { // y-m-d
		return len(c) <= 2 && yearPlausible(atoiDigits(a), year) && within(b, 1, 12) && within(c, 1, 31)
	}
	if len(a) > 2 || len(b) > 2 || len(c) != 2 && len(c) != 4 {
		return false
	}
	var yearOK bool
	if len(c) == 2 {
		yearOK = twoDigitYearPlausible(atoiDigits(c), year)
	} else {
		yearOK = yearPlausible(atoiDigits(c), year)
	}
	if !yearOK {
		return false
	}
	if within(a, 1, 31) && within(b, 1, 12) {
		return true
	}
	// Month, day, year, with slashes only: sort codes are written with hyphens.
	return m[2] == "/" && within(a, 1, 12) && within(b, 13, 31)
}

// ── IBAN ─────────────────────────────────────────────────────────────────

// ibanOK is the mod-97 check of an IBAN written without spaces.
func ibanOK(iban string) bool {
	if len(iban) < 15 || len(iban) > 34 {
		return false
	}
	rest := 0
	for _, r := range iban[4:] + iban[:4] {
		switch {
		case r >= '0' && r <= '9':
			rest = (rest*10 + int(r-'0')) % 97
		case r >= 'A' && r <= 'Z':
			rest = (rest*100 + int(r-'A') + 10) % 97
		default:
			return false
		}
	}
	return rest == 1
}

// ibanMaxChars is the most letters and digits an IBAN holds.
const ibanMaxChars = 34

// ibanSpan is a run of letters and digits (a group) of an IBAN's text, as byte
// offsets.
type ibanSpan struct{ s, e int }

func isASCIIAlnum(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z'
}

// ibanStartsAt says text[p:] opens like an IBAN: two letters and two digits.
func ibanStartsAt(text string, p int) bool {
	if p+4 > len(text) {
		return false
	}
	for i, b := range []byte(text[p : p+4]) {
		letter := b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z'
		if i < 2 && !letter || i >= 2 && !isDigitByte(b) {
			return false
		}
	}
	return true
}

// ibanGapStart says text[p:] opens with two capitals that start a word and are a
// country in ibanLengths, with a gap before the fourth character.
func ibanGapStart(text string, p int) bool {
	if p+2 > len(text) || p > 0 && isASCIIAlnum(text[p-1]) {
		return false
	}
	if _, ok := ibanLengths[text[p:p+2]]; !ok {
		return false
	}
	chars, _, _ := ibanChars(text, ibanGroups(text, p))
	return ibanHead(chars)
}

// ibanGroups reads the groups of letters and digits that follow from text[from:],
// up to ibanMaxChars of them in all. Between two groups lie any characters that
// are not letters, digits or a line break. It stops at a line break, at a letter
// that is not ASCII, and at the end.
func ibanGroups(text string, from int) []ibanSpan {
	var groups []ibanSpan
	count := 0
	for p := from; p < len(text) && count < ibanMaxChars && isASCIIAlnum(text[p]); {
		s := p
		for p < len(text) && isASCIIAlnum(text[p]) && count < ibanMaxChars {
			p++
			count++
		}
		groups = append(groups, ibanSpan{s, p})
		for p < len(text) && !isASCIIAlnum(text[p]) {
			r, w := utf8.DecodeRuneInString(text[p:])
			if isLineBreak(r) || unicode.IsLetter(r) || unicode.IsDigit(r) {
				break
			}
			p += w
		}
	}
	return groups
}

// ibanPrefixEnd is where the longest prefix of the groups whose check digits come
// out ends, as a byte offset, or -1. A prefix ends at the end of a group or,
// with midGroup, inside one where the kind of character changes (digit to letter
// and back), so a mistyped IBAN does not stop at a chance hit inside its digits.
// The longest goes first, so a shorter chance hit does not leave the end of an
// IBAN behind.
func ibanPrefixEnd(text string, groups []ibanSpan, midGroup bool) int {
	chars, at, groupEnd := ibanChars(text, groups)
	if end := ibanExactEnd(chars, at); end >= 0 {
		return end
	}
	for n := len(chars); n >= 15; n-- {
		if (groupEnd[n] || midGroup && charClass(chars[n-1]) != charClass(chars[n])) && ibanOK(string(chars[:n])) {
			return at[n-1] + 1
		}
	}
	return -1
}

// ibanChars is the letters and digits of the groups, in capitals, with the byte
// offset of each and the counts at which a group ends.
func ibanChars(text string, groups []ibanSpan) (chars []byte, at []int, groupEnd map[int]bool) {
	groupEnd = map[int]bool{}
	for _, g := range groups {
		for i := g.s; i < g.e; i++ {
			chars = append(chars, upperASCII(text[i]))
			at = append(at, i)
		}
		groupEnd[len(chars)] = true
	}
	return chars, at, groupEnd
}

// ibanHead says the characters open like an IBAN: two letters, two digits.
func ibanHead(chars []byte) bool {
	return len(chars) >= 4 && charClass(chars[0]) == 1 && charClass(chars[1]) == 1 &&
		charClass(chars[2]) == 0 && charClass(chars[3]) == 0
}

// ibanExactEnd is where the IBAN of exactly its country's length ends, as a byte
// offset, when the characters open with a country in ibanLengths and that many
// of them pass the check digits, wherever that falls in a group; else -1. It goes
// first, so a total that follows an IBAN is not lost to a longer chance hit.
func ibanExactEnd(chars []byte, at []int) int {
	if len(chars) < 2 {
		return -1
	}
	n, ok := ibanLengths[string(chars[:2])]
	if !ok || len(chars) < n || !ibanHead(chars) || !ibanOK(string(chars[:n])) {
		return -1
	}
	return at[n-1] + 1
}

// ibanLengths is the length of an IBAN by country (the SWIFT IBAN registry).
var ibanLengths = map[string]int{
	"AD": 24, "AE": 23, "AL": 28, "AT": 20, "AZ": 28, "BA": 20, "BE": 16, "BG": 22,
	"BH": 22, "BI": 16, "BR": 29, "BY": 28, "CH": 21, "CR": 22, "CY": 28, "CZ": 24,
	"DE": 22, "DJ": 27, "DK": 18, "DO": 28, "EE": 20, "EG": 29, "ES": 24, "FI": 18,
	"FK": 18, "FO": 18, "FR": 27, "GB": 22, "GE": 22, "GI": 23, "GL": 18, "GR": 27,
	"GT": 28, "HR": 21, "HU": 28, "IE": 22, "IL": 23, "IQ": 23, "IS": 26, "IT": 27,
	"JO": 30, "KW": 30, "KZ": 20, "LB": 28, "LC": 32, "LI": 21, "LT": 20, "LU": 20,
	"LV": 21, "LY": 25, "MC": 27, "MD": 24, "ME": 22, "MK": 19, "MN": 20, "MR": 27,
	"MT": 31, "MU": 30, "NI": 28, "NL": 18, "NO": 15, "OM": 23, "PK": 24, "PL": 28,
	"PS": 29, "PT": 25, "QA": 29, "RO": 24, "RS": 22, "RU": 33, "SA": 24, "SC": 31,
	"SD": 18, "SE": 24, "SI": 19, "SK": 24, "SM": 27, "SO": 23, "ST": 25, "SV": 28,
	"TL": 23, "TN": 24, "TR": 26, "UA": 29, "VA": 22, "VG": 24, "XK": 20, "YE": 30,
}

func upperASCII(b byte) byte {
	if b >= 'a' && b <= 'z' {
		return b - 'a' + 'A'
	}
	return b
}

// skipIBANGap moves past characters that are not letters or digits.
func skipIBANGap(text string, p int) int {
	for p < len(text) && !isASCIIAlnum(text[p]) {
		r, w := utf8.DecodeRuneInString(text[p:])
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			break
		}
		p += w
	}
	return p
}

// redactLabelledIBANs removes an IBAN after its label, whatever its check digits
// say. Between the label and the IBAN, and between the IBAN's groups, lie any
// characters that are not letters or digits (a line break only before the first
// group). The IBAN ends at the longest prefix whose check digits come out, and
// what follows goes through the other rules. If no prefix comes out (a mistyped
// IBAN) it ends with the last group that holds a digit, within 34 letters and
// digits, and the rest of the number that group ends in goes too, so no tail
// like ".50" is left behind.
func redactLabelledIBANs(text string) string {
	var out strings.Builder
	copied := 0
	for _, m := range paymentIBANLabelRE.FindAllStringIndex(text, -1) {
		if m[0] < copied {
			continue
		}
		bodyStart := skipIBANGap(text, m[1])
		if chars, _, _ := ibanChars(text, ibanGroups(text, bodyStart)); !ibanHead(chars) {
			// A short word between the label and the number ("IBAN No. ...").
			w := bodyStart
			for w < len(text) && w-bodyStart < 7 && (text[w] >= 'A' && text[w] <= 'Z' || text[w] >= 'a' && text[w] <= 'z') {
				w++
			}
			if w == bodyStart || w-bodyStart > 6 {
				continue
			}
			bodyStart = skipIBANGap(text, w)
			if chars, _, _ := ibanChars(text, ibanGroups(text, bodyStart)); !ibanHead(chars) {
				continue
			}
		}
		end := labelledIBANEnd(text, bodyStart)
		out.WriteString(text[copied:bodyStart])
		out.WriteString(paymentRemoved)
		copied = end
	}
	out.WriteString(text[copied:])
	return out.String()
}

// labelledIBANEnd is where the IBAN that starts at text[start] ends.
func labelledIBANEnd(text string, start int) int {
	groups := ibanGroups(text, start)
	if end := ibanPrefixEnd(text, groups, true); end >= 0 {
		return end
	}
	end := start
	for _, g := range groups {
		if countDigits(text[g.s:g.e]) > 0 {
			end = g.e
		}
	}
	if end > 0 && isDigitByte(text[end-1]) { // the rest of the digit token it ends in
		for end < len(text) {
			switch {
			case isDigitByte(text[end]):
				end++
			case isInnerSeparator(text[end]) && end+1 < len(text) && isDigitByte(text[end+1]):
				end += 2
			default:
				return end
			}
		}
	}
	return end
}

// charClass is 0 for a digit, 1 for a letter and 2 for anything else.
func charClass(b byte) int {
	switch {
	case isDigitByte(b):
		return 0
	case b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z':
		return 1
	}
	return 2
}

// redactBareIBANs removes an IBAN with no label whose check digits come out: two
// letters, two digits, then groups with any gap between them as for a labelled
// one, in either case. It tries each place that opens like an IBAN, so a word or
// a reference before one does not stop it being found.
func redactBareIBANs(text string) string {
	var out strings.Builder
	copied := 0
	for p := 0; p < len(text); p++ {
		end := -1
		switch {
		case ibanStartsAt(text, p):
			end = ibanPrefixEnd(text, ibanGroups(text, p), true)
		case ibanGapStart(text, p):
			// A gap inside the first four characters: only a capital country at the
			// start of a word, and only at exactly that country's length.
			chars, at, _ := ibanChars(text, ibanGroups(text, p))
			end = ibanExactEnd(chars, at)
		}
		if end < 0 {
			continue
		}
		out.WriteString(text[copied:p])
		out.WriteString(paymentRemoved)
		copied, p = end, end-1
	}
	out.WriteString(text[copied:])
	return out.String()
}
