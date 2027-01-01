package main

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/currency"
)

// What the boat reads from an invoice's raw text itself (ADR 0318), before the
// blanking takes numbers out of it: the work date a yard's header glues to other
// numbers, the engine hours a header prints apart from their label, and the
// serial of the equipment. The date and serial are never sent to Mate.

// gluedDatesRE is two zero-padded dd/mm/yy dates printed with nothing between.
var gluedDatesRE = regexp.MustCompile(`(\d{2}/\d{2}/\d{2})(\d{2}/\d{2}/\d{2})`)

// digitsRunOnBefore says text[:i] ends in a digit, or in a digit and a mark that
// joins digits, so what starts at i is part of a longer number.
func digitsRunOnBefore(text string, i int) bool {
	if i > 0 && isInnerSeparator(text[i-1]) {
		i--
	}
	return i > 0 && isDigitByte(text[i-1])
}

// gluedLabelsRE is the header's two labels, in the order of the two dates.
var gluedLabelsRE = regexp.MustCompile(`(?i)Date in Service\s*:?\s*Repair Date`)

// fourDigitYear says the two digits at text[i:] and the two after them read as a
// year, so the "date" before them is a date with a four-digit year, cut short.
func fourDigitYear(text string, i, now int) bool {
	if i+4 > len(text) {
		return false
	}
	y, err := strconv.Atoi(text[i : i+4])
	return err == nil && yearPlausible(y, now)
}

// gluedDay reads a dd/mm/yy date that is a real day with a plausible year.
func gluedDay(s string, year int) (string, bool) {
	d, err := time.Parse("02/01/06", s)
	if err != nil || !yearPlausible(d.Year(), year) {
		return "", false
	}
	return d.Format("2006-01-02"), true
}

// gluedWorkDate finds the day the work was done in a header such as
// "28/10/2408/10/26...": the date in service, then the repair date, then
// anything. The repair date is returned, as YYYY-MM-DD and as printed, only if
// every such pair in the texts names the same one, it is not before its date in
// service, not after today, and not after invoiceDay when that is known.
//
// Two glued dates could as well be an invoice date and a due date, month first,
// so one pair must also prove what it is: its text prints the two labels, one of
// its dates can only be day first, and no four-digit year starts in the second.
func gluedWorkDate(texts []string, today time.Time, invoiceDay string) (day, printed string, ok bool) {
	before, proven := false, false
	for _, raw := range texts {
		text := normalisePaymentText(raw)
		labelled := gluedLabelsRE.MatchString(text)
		for _, m := range gluedDatesRE.FindAllStringSubmatchIndex(text, -1) {
			if digitsRunOnBefore(text, m[0]) {
				continue
			}
			first, okFirst := gluedDay(text[m[2]:m[3]], today.Year())
			second, okSecond := gluedDay(text[m[4]:m[5]], today.Year())
			if !okFirst || !okSecond { // unreadable, so it could name another day
				return "", "", false
			}
			if day != "" && second != day {
				return "", "", false
			}
			day, printed = second, text[m[4]:m[5]]
			before = before || second < first
			dayFirst := text[m[2]:m[2]+2] > "12" || text[m[4]:m[4]+2] > "12"
			proven = proven || labelled && dayFirst && !fourDigitYear(text, m[5]-2, today.Year())
		}
	}
	if !proven || before || day > today.Format("2006-01-02") || invoiceDay != "" && day > invoiceDay {
		return "", "", false
	}
	return day, printed, true
}

var (
	// headerHoursLabelsRE is a yard header's hours label next to its currency
	// label. Their figures are printed together too, but far from the labels.
	headerHoursLabelsRE = regexp.MustCompile(`(?i)HRS\s*:?\s*Currency`)
	// headerHoursRE is a whole or one-decimal number and then a word of three
	// capitals.
	headerHoursRE = regexp.MustCompile(`(\d+(?:\.\d)?)\s+([A-Z]{3})\b`)
)

// headerHours is each different figure that could be the engine hours of such a
// header: the one printed just before a currency code. Only a text that prints
// both labels is looked at. A price is left: it has two decimals or a thousands
// separator, or a $ beside it. So is a figure that equals the invoice's cost.
func headerHours(texts []string, cost *float64) []float64 {
	var hours []float64
	for _, raw := range texts {
		text := normalisePaymentText(raw)
		if !headerHoursLabelsRE.MatchString(text) {
			continue
		}
		for _, m := range headerHoursRE.FindAllStringSubmatchIndex(text, -1) {
			if digitsRunOnBefore(text, m[2]) || partOfLongerNumber(text, m[2], m[3]) ||
				strings.HasSuffix(strings.TrimRight(text[:m[2]], " "), "$") {
				continue
			}
			if _, err := currency.ParseISO(text[m[4]:m[5]]); err != nil {
				continue
			}
			h, err := strconv.ParseFloat(text[m[2]:m[3]], 64)
			if err != nil || cost != nil && h == *cost {
				continue
			}
			if h <= inboxHoursMax && !slices.Contains(hours, h) {
				hours = append(hours, h)
			}
		}
	}
	return hours
}

// notedHoursRE is a figure the yard's notes give as the engine's: "@ 965 hrs" or
// "Hrs: 965".
var notedHoursRE = regexp.MustCompile(`(?i)(?:@\s*(\d+(?:\.\d)?)\s*h(?:ou)?rs?\b|\bHrs\s*:\s*(\d+(?:\.\d)?)(?:\s|$))`)

// labourWordsRE is a line about someone's time, not the engine's.
var labourWordsRE = regexp.MustCompile(`(?i)\b(?:labou?r|travel|technician|mechanic|rate|overtime)`)

// notedHours is each different figure the notes of such a text give as the
// engine hours, so one Mate misses still counts against another. It is never
// enough by itself. Like headerHours it looks only at a text that prints the
// header's two labels.
func notedHours(texts []string) []float64 {
	var hours []float64
	for _, raw := range texts {
		text := normalisePaymentText(raw)
		if !headerHoursLabelsRE.MatchString(text) {
			continue
		}
		for _, at := range notedHoursRE.FindAllStringSubmatchIndex(text, -1) {
			line := text[strings.LastIndexByte(text[:at[0]], '\n')+1 : at[0]]
			if labourWordsRE.MatchString(line) {
				continue
			}
			figure := text[max(at[2], at[4]):max(at[3], at[5])] // one of the two is -1
			h, err := strconv.ParseFloat(figure, 64)
			if err == nil && h <= inboxHoursMax && !slices.Contains(hours, h) {
				hours = append(hours, h)
			}
		}
	}
	return hours
}

// inboxEquipmentMatch is the equipment item whose serial the invoice prints.
type inboxEquipmentMatch struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

const (
	invoiceSerialMinChars  = 6
	invoiceSerialMinDigits = 4
)

// serialPattern matches a recorded serial by its letters and digits, in either
// case. A space or hyphen may fall between any two of them, and a dot or slash
// too where the record itself has punctuation. A serial too short to identify
// anything has no pattern.
func serialPattern(serial string) (*regexp.Regexp, bool) {
	var b strings.Builder
	chars, digits, punctuated := 0, 0, false
	for _, r := range serial {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			punctuated = true
			continue
		}
		if chars > 0 {
			if punctuated {
				b.WriteString(`[ \-./]?`)
			} else {
				b.WriteString(`[ \-]?`)
			}
		}
		punctuated = false
		chars++
		if unicode.IsDigit(r) {
			digits++
		}
		b.WriteString(regexp.QuoteMeta(string(r)))
	}
	if chars < invoiceSerialMinChars || digits < invoiceSerialMinDigits {
		return nil, false
	}
	return regexp.MustCompile(`(?i)` + b.String()), true
}

// partOfLongerNumber says the digit at one end of text[start:end] carries on
// into another digit, straight on or across one space or inner separator. Two
// spaces are a column gap.
func partOfLongerNumber(text string, start, end int) bool {
	joins := func(b byte) bool { return b == ' ' || isInnerSeparator(b) }
	if isDigitByte(text[start]) {
		i := start - 1
		if i >= 0 && joins(text[i]) {
			i--
		}
		if i >= 0 && isDigitByte(text[i]) {
			return true
		}
	}
	if isDigitByte(text[end-1]) {
		i := end
		if i < len(text) && joins(text[i]) {
			i++
		}
		if i < len(text) && isDigitByte(text[i]) {
			return true
		}
	}
	return false
}

// printsSerial says text holds the pattern and not as part of something longer:
// a number, or a word or model that carries on after it. A letter straight
// before it is allowed: the PDF glues labels on.
func printsSerial(text string, re *regexp.Regexp) bool {
	for _, m := range re.FindAllStringIndex(text, -1) {
		next, _ := utf8.DecodeRuneInString(text[m[1]:])
		if unicode.IsLetter(next) || unicode.IsDigit(next) || partOfLongerNumber(text, m[0], m[1]) {
			continue
		}
		return true
	}
	return false
}

// equipmentSerialMatch is the one item whose serial the texts print, or nil when
// none or more than one does.
func equipmentSerialMatch(texts []string, items []equipmentItem) *inboxEquipmentMatch {
	normalised := make([]string, len(texts))
	for i, t := range texts {
		normalised[i] = normalisePaymentText(t)
	}
	var match *inboxEquipmentMatch
	for _, item := range items {
		re, ok := serialPattern(item.Serial)
		if !ok {
			continue
		}
		for _, text := range normalised {
			if !printsSerial(text, re) {
				continue
			}
			if match != nil {
				return nil
			}
			match = &inboxEquipmentMatch{ID: item.ID, Name: item.Name}
			break
		}
	}
	return match
}
