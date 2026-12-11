package main

import (
	"regexp"
	"strings"
	"unicode"
)

// Payment details are taken out of a document's text on the boat before the text
// goes to a model (ADR 0318 for Inbox invoices).

// paymentRemoved replaces what redactPaymentDetails takes out.
const paymentRemoved = "[removed]"

var (
	// A card number: 13 to 19 digits, run together or in the groups printed on a
	// card (4-4-4-4, or the 4-6-5 of Amex). Luhn decides.
	// Groups may be split by up to two spaces, because a tab becomes two spaces
	// (normalisePaymentText); the Luhn check keeps stray digit runs out.
	paymentCardRE = regexp.MustCompile(`\b(?:\d{4}(?: {1,2}|-)\d{6}(?: {1,2}|-)\d{5}|\d{4}(?:(?: {1,2}|-)?\d{4}){2,3}(?:(?: {1,2}|-)?\d{1,4})?)\b`)
	// An IBAN after its own label, whatever its check digits say.
	paymentIBANLabelledRE = regexp.MustCompile(`((?i:\bIBAN\b)[\s:#.\-]*)[A-Z]{2}\d{2}(?: ?[A-Z0-9]{1,4}){3,8}`)
	// An IBAN with no label: two letters, two digits, then groups. Only one whose
	// check digits come out is taken, so a part number is not.
	paymentIBANBareRE = regexp.MustCompile(`\b[A-Z]{2}\d{2}(?: ?[A-Z0-9]{2,4}){3,8}(?: ?[A-Z0-9]{1,4})?\b`)
	// A SWIFT or BIC code after its own label: 8 or 11 capitals and digits.
	// A little label text may sit between the label and the code: "SWIFT Code
	// (BIC)", "SWIFT/BIC", "BIC (SWIFT)".
	paymentSwiftRE = regexp.MustCompile(`((?i:\b(?:swift|bic)\b(?:[ \t/(\-]*(?:code|no|number|swift|bic|address)\b\.?\)?)*)[\s:#.\-]*)[A-Z]{6}[A-Z0-9]{2}(?:[A-Z0-9]{3})?\b`)
	// An Australian BSB after its own label, with or without "No." or "Number".
	paymentBSBRE = regexp.MustCompile(`((?i:\bBSB\b\.?(?:\s*(?:no|number|num|nr)\b\.?)?)[\s:#.\-]*)\d{3}[ \-]?\d{3}\b`)
	// An account number after "Account", "Acct", "Acc" or "A/C", with or without
	// "No." or "Number": the whole run of digits, single spaces and hyphens, in
	// whatever grouping. Two spaces in a row, a line break or any other character
	// ends it.
	paymentAccountRE = regexp.MustCompile(`((?i:\b(?:account|acct|acc|a/c)\b\.?(?:\s*(?:no|number|num|nr)\b\.?)?)[\s:#\-]*)(\d(?:[\d\-]*\d)?(?: \d(?:[\d\-]*\d)?)*)`)
	// The start of an IBAN inside a longer run of groups.
	paymentIBANStartRE = regexp.MustCompile(`^[A-Z]{2}\d{2}`)
)

// normalisePaymentText turns the spaces and dashes that look like ordinary ones
// (no-break and thin spaces, tabs, non-breaking hyphens, en and em dashes, the
// minus sign) into a plain space and hyphen, so a pattern cannot be got round
// by a different character.
func normalisePaymentText(text string) string {
	// A tab separates table cells, so it becomes two spaces: an account number's
	// run stops at two spaces and leaves the next cell's amount alone.
	text = strings.ReplaceAll(text, "\t", "  ")
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.Is(unicode.Zs, r):
			return ' '
		case (r >= '\u2010' && r <= '\u2015') || r == '\u2212':
			return '-'
		}
		return r
	}, text)
}

// redactPaymentDetails takes the payment details out of a document's text before
// it leaves the boat, and puts "[removed]" in their place. It removes:
//
//   - card numbers of 13 to 19 digits that pass the Luhn check, run together or
//     grouped by spaces or hyphens;
//   - an IBAN, labelled or with check digits that come out;
//   - a SWIFT or BIC code after its label;
//   - a BSB after "BSB";
//   - an account number after "Account", "Acct", "Acc" or "A/C" (with or without
//     "No." or "Number") when it has at least six digits.
//
// It leaves invoice and part numbers, totals, dates, ABN and GST figures and
// phone numbers alone: a phone number on an invoice is the supplier's business
// line, and a pattern for one would eat part numbers and dates. It is best
// effort: details set out in some other way (an account number with no label, a
// PayID) are not caught, and the help page says so.
func redactPaymentDetails(text string) string {
	text = normalisePaymentText(text)
	text = paymentCardRE.ReplaceAllStringFunc(text, redactCard)
	text = paymentIBANLabelledRE.ReplaceAllString(text, "${1}"+paymentRemoved)
	text = paymentIBANBareRE.ReplaceAllStringFunc(text, redactBareIBAN)
	text = paymentSwiftRE.ReplaceAllString(text, "${1}"+paymentRemoved)
	text = paymentBSBRE.ReplaceAllString(text, "${1}"+paymentRemoved)
	text = replaceSubmatchValue(paymentAccountRE, text, func(value string) bool { return len(onlyDigits(value)) >= 6 })
	return text
}

// replaceSubmatchValue replaces group 2 of each match of re with the marker,
// keeping group 1 (the label), when ok says the value is one to remove.
func replaceSubmatchValue(re *regexp.Regexp, text string, ok func(value string) bool) string {
	var out strings.Builder
	last := 0
	for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
		if !ok(text[m[4]:m[5]]) {
			continue
		}
		out.WriteString(text[last:m[4]])
		out.WriteString(paymentRemoved)
		last = m[5]
	}
	out.WriteString(text[last:])
	return out.String()
}

func onlyDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// luhnOK is the Luhn check of a string of digits.
func luhnOK(digits string) bool {
	sum, double := 0, false
	for i := len(digits) - 1; i >= 0; i-- {
		d := int(digits[i] - '0')
		if double {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
	}
	return sum%10 == 0
}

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

// redactCard removes the longest start of a run of digits that is a card number
// (13 to 19 digits that pass Luhn), so a year or an amount after it is kept.
func redactCard(m string) string {
	var ends []int // ends[n-1] is where the n-th digit's text ends in m
	for i, r := range m {
		if r >= '0' && r <= '9' {
			ends = append(ends, i+1)
		}
	}
	digits := onlyDigits(m)
	for n := min(len(digits), 19); n >= 13; n-- {
		if luhnOK(digits[:n]) {
			return paymentRemoved + m[ends[n-1]:]
		}
	}
	return m
}

// redactBareIBAN removes the longest IBAN that starts m, or starts at a later
// group of m, so a capitalised word or a reference around one does not stop it
// being found.
func redactBareIBAN(m string) string {
	for start := 0; start < len(m); start++ {
		if start > 0 && m[start-1] != ' ' || !paymentIBANStartRE.MatchString(m[start:]) {
			continue
		}
		rest := m[start:]
		for end := len(rest); end >= 15; {
			if ibanOK(strings.ReplaceAll(rest[:end], " ", "")) {
				return m[:start] + paymentRemoved + rest[end:]
			}
			i := strings.LastIndexByte(rest[:end], ' ')
			if i < 0 {
				break
			}
			end = i
		}
	}
	return m
}
