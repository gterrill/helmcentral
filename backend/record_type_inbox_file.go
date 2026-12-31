package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
)

// An Inbox file going onto a new log entry (ADR 0326). The Inbox is not a
// record type: a changeset only depends on one of its files, watched by the
// hash of its bytes, and the file is moved after the changeset has committed
// (assistant_proposal_filing.go). The rows are read through the record store's
// transaction, which needs both stores on one database file.

const (
	watchInboxFile = "inbox_file"
	inboxFileIDs   = "inbox_file_ids"
	// logEntryInboxFilesMax is the most files one entry takes from a changeset.
	logEntryInboxFilesMax = 1
)

// inboxBeingFiledError is Apply meeting a file another request is filing. The
// proposal is not stale: it can be applied a moment later.
type inboxBeingFiledError struct{ filename string }

func (e *inboxBeingFiledError) Error() string {
	return e.filename + " is being filed right now. Try again in a moment."
}

// checkInboxStore fails fast unless the Inbox and the record store are on one
// database file, as checkProposalStores does for the proposals.
func checkInboxStore(inbox *inboxStore, records *documentStore) error {
	if inbox == nil {
		return errors.New("the Inbox is not running")
	}
	if inbox.path != records.path {
		return fmt.Errorf("the Inbox store (%s) and the record store (%s) are on different database files; a log entry can't take an Inbox file", inbox.path, records.path)
	}
	return nil
}

// usesInboxFiles says any operation attaches an Inbox file.
func usesInboxFiles(ops []changeOp) bool {
	return slices.ContainsFunc(ops, func(op changeOp) bool {
		_, ok := op.Fields[inboxFileIDs]
		return ok
	})
}

// opInboxIDs is the file ids an operation's fields name, as propose shaped
// them or as they come back from a stored proposal.
func opInboxIDs(v any) []string {
	switch list := v.(type) {
	case []string:
		return list
	case []any:
		var out []string
		for _, e := range list {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// checkInboxFilesOnce refuses a changeset that puts one file on two entries.
func checkInboxFilesOnce(ops []changeOp) error {
	seen := map[string]int{}
	for i, op := range ops {
		for _, id := range opInboxIDs(op.Fields[inboxFileIDs]) {
			if first, ok := seen[id]; ok {
				return fmt.Errorf("operations[%d] (%s %s): %s: file %q is already attached by operations[%d]; one file goes on one entry. Log each invoice once, with equipment_id, and tick each job it covers with a maintenance_rule update of last_done_at", i, op.Type, op.Action, inboxFileIDs, id, first)
			}
			seen[id] = i
		}
	}
	return nil
}

// checkBesideInvoices holds the rest of a changeset to the invoice entries in
// it. On an item whose entry takes an Inbox file, another reading (a job's
// last_done_meter_reading, or a second entry's meter_reading) must be one of
// those entries', a second entry can't repeat the invoice's cost, and a job's
// last done date can't be moved where only completing the job does the whole of
// it. It reads the dry run, where each operation's item is known however it was
// named and in whichever order. A job with no equipment is left out: such jobs
// have nothing in common.
func checkBesideInvoices(ops []changeOp, runs []opRun) error {
	item := func(i int) string { return stringOf(runs[i].after.Fields["equipment_id"]) }
	takesFile := func(op changeOp) bool {
		return op.Type == recordTypeMaintenanceLog && len(opInboxIDs(op.Fields[inboxFileIDs])) > 0
	}
	invoiced := map[string][]float64{}
	type reading struct {
		item, day string
		hours     float64
	}
	readOn := map[reading]bool{}
	costs := map[string][]float64{}
	for i, op := range ops {
		if !takesFile(op) || item(i) == "" {
			continue
		}
		if cost := floatPtrOf(op.Fields["cost"]); cost != nil {
			costs[item(i)] = append(costs[item(i)], *cost)
		}
		readings := invoiced[item(i)]
		if meter := floatPtrOf(op.Fields["meter_reading"]); meter != nil {
			readings = append(readings, *meter)
			readOn[reading{item(i), stringOf(op.Fields["performed_at"]), *meter}] = true
		}
		invoiced[item(i)] = readings
	}
	for i, op := range ops {
		var field string
		switch {
		case op.Type == recordTypeMaintenanceRule:
			field = "last_done_meter_reading"
		case op.Type == recordTypeMaintenanceLog && !takesFile(op):
			field = "meter_reading"
		default:
			continue
		}
		readings, ok := invoiced[item(i)]
		if !ok {
			continue
		}
		refuse := func(field, reason string) error {
			return &changeOpError{Index: i, Type: op.Type, Action: op.Action, Err: fieldErr(field, "%s", reason)}
		}
		if cost := floatPtrOf(op.Fields["cost"]); op.Type == recordTypeMaintenanceLog && cost != nil && slices.Contains(costs[item(i)], *cost) {
			return refuse("cost", "leave cost out: the entry with this item's invoice carries it, and it would count twice. A job the invoice covers is ticked with a maintenance_rule update of last_done_at, not another entry")
		}
		meter := floatPtrOf(op.Fields[field])
		_, hasAt := op.Fields["last_done_at"]
		if op.Type == recordTypeMaintenanceRule && op.Action == changeUpdate && (hasAt || meter != nil) {
			given := "last_done_at"
			if !hasAt {
				given = field
			}
			before := runs[i].before.Fields
			if before["fixed_due_date"] != nil {
				return refuse(given, "this job has a fixed due date, which only completing it moves on: leave this update out and give its rule_id on a log entry instead (on the invoice's own entry if no other job needs it)")
			}
			ack, clears := op.Fields["acknowledged_reason"]
			if before["acknowledged_reason"] != nil && (!clears || stringOf(ack) != "") {
				return refuse(given, "this job is acknowledged: add acknowledged_reason: null to this update")
			}
		}
		if meter == nil {
			continue
		}
		if slices.Contains(readings, *meter) {
			// A reading becomes engine hours by the meter fitted on its day, so a
			// job's must be dated as the entry it copies.
			if op.Type == recordTypeMaintenanceRule && !readOn[reading{item(i), stringOf(op.Fields["last_done_at"]), *meter}] {
				return refuse(field, "leave last_done_meter_reading out, or give last_done_at with it as the performed_at of the log entry the reading comes from")
			}
			continue
		}
		reason := "leave " + field + " out: no log entry for this item's invoice has a meter_reading"
		if len(readings) > 0 {
			reason = "leave " + field + " out, or give the meter_reading of the log entry for this item's invoice, " + hoursList(readings)
		}
		return refuse(field, reason)
	}
	return nil
}

// invoiceSerialsChangedError is a stored read whose serial match was worked out
// from other serial numbers than are recorded now. Error is what Mate reads;
// cardReason is what the operator reads when Apply meets it.
type invoiceSerialsChangedError struct{ filename string }

func (e *invoiceSerialsChangedError) Error() string {
	return "the recorded serial numbers have changed since " + e.filename + " was read; read it again with read_inbox. " +
		"If this proposal records a serial number, propose that by itself first"
}

func (e *invoiceSerialsChangedError) cardReason() string {
	return "The recorded serial numbers have changed since Mate read " + e.filename + ", so nothing was applied."
}

// equipmentSerialsHash is a hash of every recorded serial and the item it is
// on. Items with none change no match and are left out.
func equipmentSerialsHash(serials map[string]string) string {
	h := sha256.New()
	for _, id := range slices.Sorted(maps.Keys(serials)) {
		if serial := strings.TrimSpace(serials[id]); serial != "" {
			fmt.Fprintf(h, "%q %q\n", id, serial)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// recordedSerialsHash is equipmentSerialsHash of the records as q sees them.
func recordedSerialsHash(q sqlQueryer) (string, error) {
	rows, err := q.Query(`SELECT id, serial FROM equipment`)
	if err != nil {
		return "", fmt.Errorf("read serial numbers: %w", err)
	}
	defer rows.Close()
	serials := map[string]string{}
	for rows.Next() {
		var id string
		var serial sql.NullString
		if err := rows.Scan(&id, &serial); err != nil {
			return "", fmt.Errorf("read serial numbers: %w", err)
		}
		serials[id] = serial.String
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("read serial numbers: %w", err)
	}
	return equipmentSerialsHash(serials), nil
}

// inboxFileRef is what a changeset reads of one Inbox row.
type inboxFileRef struct {
	item     inboxItem
	filingMs sql.NullInt64
	// facts is what read_inbox last made of the file, nil when it wasn't read.
	facts *inboxInvoiceFacts
	// serialsHash is of the serial numbers the facts' match was worked out from.
	serialsHash string
}

func inboxFileRefByID(q sqlQueryer, id string) (inboxFileRef, error) {
	var (
		ref  inboxFileRef
		read string
	)
	err := q.QueryRow(`SELECT id, sha256, filename, mime, filing_ms, invoice_read FROM inbox_items WHERE id = ?`, id).
		Scan(&ref.item.ID, &ref.item.SHA256, &ref.item.Filename, &ref.item.MIME, &ref.filingMs, &read)
	if errors.Is(err, sql.ErrNoRows) {
		return ref, errInboxItemNotFound
	}
	if err != nil {
		return ref, fmt.Errorf("read inbox file: %w", err)
	}
	stored, ok, err := decodeInboxRead(read)
	if err != nil {
		return ref, err
	}
	if ok {
		ref.facts, ref.serialsHash = &stored.Facts, stored.SerialsHash
	}
	return ref, nil
}

// checkInboxFileFresh is a file watch at Apply: filed or binned since is stale;
// claimed by another filing is not.
func checkInboxFileFresh(q sqlQueryer, id, version, filename string) error {
	ref, err := inboxFileRefByID(q, id)
	if errors.Is(err, errInboxItemNotFound) || err == nil && ref.item.SHA256 != version {
		return &staleProposalError{reason: filename + " is no longer in the Inbox, so nothing was applied"}
	}
	if err != nil {
		return err
	}
	if ref.filingMs.Valid && ref.filingMs.Int64 >= time.Now().Add(-inboxClaimStale).UnixMilli() {
		return &inboxBeingFiledError{filename}
	}
	return nil
}

// logEntryInboxFiles reads the files a new log entry names, refusing what an
// entry can't take.
func logEntryInboxFiles(q sqlQueryer, fields fieldSet) ([]inboxFileRef, error) {
	ids := opInboxIDs(fields[inboxFileIDs])
	if len(ids) > logEntryInboxFilesMax {
		return nil, fieldErr(inboxFileIDs, "at most %d file on an entry", logEntryInboxFilesMax)
	}
	var out []inboxFileRef
	for _, id := range ids {
		ref, err := inboxFileRefByID(q, id)
		if errors.Is(err, errInboxItemNotFound) {
			waiting, err := waitingInboxFiles(q)
			if err != nil {
				return nil, err
			}
			return nil, fieldErr(inboxFileIDs, "%q: %s", id, noSuchInboxFile(waiting))
		}
		if err != nil {
			return nil, err
		}
		if err := inboxFileRefusal(ref.item, isLogAttachmentMIME, logAttachmentsAccepted, "a log entry"); err != nil {
			return nil, fieldErr(inboxFileIDs, "%s", err)
		}
		out = append(out, ref)
	}
	return out, nil
}

// sameSupplier compares two names by their letters and digits, in either case:
// a header can lose the space or the full stop inside one.
func sameSupplier(a, b string) bool {
	bare := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				return unicode.ToLower(r)
			}
			return -1
		}, s)
	}
	return bare(a) == bare(b)
}

// hoursList is "935 h and 965 h".
func hoursList(hours []float64) string {
	words := make([]string, len(hours))
	for i, h := range hours {
		words[i] = formatProposalNumber(h) + " h"
	}
	last := len(words) - 1
	if last < 1 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:last], ", ") + " and " + words[last]
}

// formatProposalCost is "AUD 863.70", "AUD 620" or, with no currency, "620".
func formatProposalCost(cost *float64, currency string) string {
	var words []string
	if currency != "" {
		words = append(words, currency)
	}
	if cost != nil {
		if *cost == float64(int64(*cost)) {
			words = append(words, formatProposalNumber(*cost))
		} else {
			words = append(words, fmt.Sprintf("%.2f", *cost))
		}
	}
	return strings.Join(words, " ")
}

// checkLogEntryInvoices holds an entry against what was read from its files:
// it refuses an item the serial contradicts and hours the invoice disagrees
// about, and writes the card's notes. Every note comes from the stored read.
func checkLogEntryInvoices(q sqlQueryer, files []inboxFileRef, equipmentID string, fields fieldSet) ([]string, error) {
	var notes []string
	performedAt, currency := stringOf(fields["performed_at"]), stringOf(fields["currency"])
	cost, meter := floatPtrOf(fields["cost"]), floatPtrOf(fields["meter_reading"])
	for _, f := range files {
		facts := f.facts
		if facts == nil {
			notes = append(notes, "The invoice wasn't read, so nothing here was checked against it.")
			continue
		}
		current, err := recordedSerialsHash(q)
		if err != nil {
			return nil, err
		}
		if current != f.serialsHash {
			return nil, &invoiceSerialsChangedError{f.item.Filename}
		}
		if facts.PartlyRead != "" {
			notes = append(notes, "Only the first part of the invoice was read, so check the figures against the PDF.")
		}
		switch match := facts.EquipmentMatch; {
		case match == nil:
			notes = append(notes, "No serial match. Check this is the right item.")
		case equipmentID == "":
			notes = append(notes, "The serial number on the invoice belongs to "+match.Name+".")
		case match.ID == equipmentID:
			notes = append(notes, "Matched by the serial number on the invoice.")
		default:
			return nil, fieldErr("equipment_id", "the serial number on %s belongs to %s (equipment id %q), not this item", f.item.Filename, match.Name, match.ID)
		}

		printed := facts.HoursPrinted
		confirmed, _ := fields["hours_confirmed"].(bool)
		switch {
		// A figure that wasn't a number leaves the others in doubt.
		case facts.HoursUnclear && meter == nil:
			notes = append(notes, "The hours on the invoice couldn't be read clearly, so they are blank. Add them to the entry afterwards.")
		case facts.HoursUnclear:
			if !confirmed {
				return nil, fieldErr("meter_reading", "the hours on %s couldn't be read clearly, so leave meter_reading out; give it only when the operator told you the figure, with hours_confirmed true", f.item.Filename)
			}
			notes = append(notes, "The hours on the invoice couldn't be read clearly. "+hoursList([]float64{*meter})+" is the figure you confirmed.")
		case len(printed) == 0 && meter != nil:
			notes = append(notes, "No engine hours were read from the invoice. Check this one.")
		case len(printed) > 1 && meter == nil:
			notes = append(notes, "The invoice prints "+hoursList(printed)+", so the hours are blank. Add the right one to the entry afterwards.")
		case len(printed) > 1:
			if !confirmed || !slices.Contains(printed, *meter) {
				return nil, fieldErr("meter_reading", "%s prints %s, so leave meter_reading out; give it only when the operator told you which of those figures is right, with hours_confirmed true", f.item.Filename, hoursList(printed))
			}
			notes = append(notes, "The invoice prints "+hoursList(printed)+". "+hoursList([]float64{*meter})+" is the one you confirmed.")
		case len(printed) == 1 && meter != nil && *meter != printed[0]:
			notes = append(notes, "The invoice says "+hoursList(printed)+".")
		case len(printed) == 1 && meter == nil:
			notes = append(notes, "The invoice says "+hoursList(printed)+", but the hours are blank.")
		}

		if facts.Who != "" && !sameSupplier(facts.Who, stringOf(fields["who"])) {
			notes = append(notes, "The invoice says the work was done by "+strings.TrimSuffix(facts.Who, ".")+".")
		}

		switch {
		case facts.PerformedAt == "":
			notes = append(notes, "No work date was read from the invoice. Check this one.")
		case facts.PerformedAt != performedAt:
			notes = append(notes, "The invoice says "+formatProposalDate(facts.PerformedAt)+".")
		case facts.DateBasis == "invoice":
			notes = append(notes, "This is the invoice date. The day the work was done couldn't be read.")
		case facts.WorkDateFromHeader:
			note := "Work date from the invoice's header."
			if facts.InvoiceDateReplaced != "" {
				note += " The invoice is dated " + formatProposalDate(facts.InvoiceDateReplaced) + "."
			}
			notes = append(notes, note)
		case facts.DateBasis == "":
			notes = append(notes, "The invoice doesn't say whether this is the day the work was done.")
		}

		costDiffers := facts.Cost != nil && (cost == nil || *cost != *facts.Cost)
		currencyDiffers := facts.Currency != "" && !strings.EqualFold(currency, facts.Currency)
		if costDiffers || currencyDiffers {
			notes = append(notes, "The invoice says "+formatProposalCost(facts.Cost, facts.Currency)+".")
		}
		if facts.Cost == nil && cost != nil {
			notes = append(notes, "No total was read from the invoice. Check this one.")
		}
		if facts.Currency == "" && currency != "" {
			notes = append(notes, "No currency was read from the invoice. Check "+currency+" is right.")
		}
	}
	return notes, nil
}
