package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// log_invoices (ADR 0326). Mate says which Inbox invoices to log and which jobs
// each one covers. The server writes the changeset from what it read off each
// invoice, so no date, cost, hours or file passes through the model, and it
// refuses a call that leaves a read invoice off the card without saying so.
// The result is a proposal like propose_changes', through the same checks.

const logInvoicesTool = "log_invoices"

// isProposalTool says a tool's success puts a card under the reply.
func isProposalTool(name string) bool {
	return name == assistantProposalToolTag || name == logInvoicesTool
}

type logInvoice struct {
	File                   string   `json:"file"`
	EquipmentID            string   `json:"equipment_id"`
	Jobs                   []string `json:"jobs"`
	HoursOperatorConfirmed *float64 `json:"hours_operator_confirmed"`
	Kind                   string   `json:"kind"`
}

type logInvoicesArgs struct {
	Invoices []logInvoice `json:"invoices"`
	LeftOut  []string     `json:"left_out"`
}

// invoiceToLog is one file of the call with what the server knows about it.
type invoiceToLog struct {
	logInvoice
	// at names it in a refusal, "invoices[0]".
	at    string
	facts inboxInvoiceFacts
	item  equipmentItem
	// hours is the reading for the card, nil when there is none to give.
	hours *float64
	// fixed are the fixed-date jobs it completes, ticked the others.
	fixed, ticked []effectiveMaintenanceRule
}

// invoiceCall collects every problem with a call, so Mate can fix them all in
// one more.
type invoiceCall struct{ problems []string }

func (c *invoiceCall) refuse(format string, a ...any) {
	c.problems = append(c.problems, fmt.Sprintf(format, a...))
}

func (c *invoiceCall) err() error {
	if len(c.problems) == 0 {
		return nil
	}
	// One line: only a tool error's first reaches the model.
	return fmt.Errorf("%s: %s", logInvoicesTool, strings.Join(c.problems, "; "))
}

func (d assistantToolDeps) executeLogInvoices(ctx context.Context, raw json.RawMessage) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	records, err := d.recordStore(logInvoicesTool)
	if err != nil {
		return "", err
	}
	if _, err := d.requireToday(logInvoicesTool); err != nil {
		return "", err
	}
	inbox, err := d.inboxStoreFor(logInvoicesTool)
	if err != nil {
		return "", err
	}
	var args logInvoicesArgs
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&args); err != nil {
		return "", fmt.Errorf("parse %s arguments: %w", logInvoicesTool, err)
	}

	waiting, err := inbox.List()
	if err != nil {
		return "", fmt.Errorf("%s: %w", logInvoicesTool, err)
	}
	newestInboxFirst(waiting)

	call := &invoiceCall{}
	invoices := call.resolveFiles(args.Invoices, waiting)
	leftOut := call.resolveLeftOut(args.LeftOut, waiting, invoices)
	if len(args.Invoices) == 0 {
		call.refuse("invoices: give at least one invoice to log")
	}
	equipment, err := records.ListEquipment(equipmentFilter{})
	if err != nil {
		return "", fmt.Errorf("%s: %w", logInvoicesTool, err)
	}
	for _, v := range invoices {
		if err := d.readInvoiceToLog(ctx, call, inbox, equipment, v); err != nil {
			return "", fmt.Errorf("%s: %w", logInvoicesTool, err)
		}
	}
	jobs, err := call.resolveJobs(records, invoices)
	if err != nil {
		return "", fmt.Errorf("%s: %w", logInvoicesTool, err)
	}
	if err := call.checkLeftOff(inbox, waiting, invoices, leftOut); err != nil {
		return "", fmt.Errorf("%s: %w", logInvoicesTool, err)
	}
	if err := call.err(); err != nil {
		return "", err
	}

	var notes []string
	if len(leftOut) > 0 {
		var names []string
		for _, it := range leftOut {
			names = append(names, it.Filename)
		}
		notes = append(notes, "Not on this card: "+strings.Join(names, ", ")+".")
	}
	for _, job := range jobs {
		v, why, err := job.tickedBy(records)
		if err != nil {
			return "", fmt.Errorf("%s: %w", logInvoicesTool, err)
		}
		switch {
		case v == nil:
			notes = append(notes, "Not ticked: "+proposalRuleLabel(job.invoices[0].item.Name, job.rule.Description)+", "+why+".")
		case job.rule.FixedDueDate != "":
			v.fixed = append(v.fixed, job.rule)
		default:
			v.ticked = append(v.ticked, job.rule)
		}
	}
	return d.proposalResult(logInvoicesTool, records, invoiceOps(invoices), notes)
}

// resolveFiles is each file named, once, with the jobs of every mention of it.
func (c *invoiceCall) resolveFiles(given []logInvoice, waiting []inboxItem) []*invoiceToLog {
	ids := inboxIDs(waiting)
	var out []*invoiceToLog
	byID := map[string]*invoiceToLog{}
	for i, g := range given {
		at := fmt.Sprintf("invoices[%d]", i)
		id, ok := resolveInboxID(ids, strings.TrimSpace(g.File))
		if !ok {
			c.refuse("%s.file: %q: %s", at, g.File, noSuchInboxFile(waiting))
			continue
		}
		g.File, g.EquipmentID, g.Kind = id, strings.TrimSpace(g.EquipmentID), strings.TrimSpace(g.Kind)
		first := byID[id]
		if first == nil {
			v := &invoiceToLog{logInvoice: g, at: at}
			byID[id] = v
			out = append(out, v)
			continue
		}
		first.Jobs = append(first.Jobs, g.Jobs...)
		differ := func(field string) {
			c.refuse("%s.%s: %s names the same file with another value; give the file once", at, field, first.at)
		}
		switch {
		case first.EquipmentID == "":
			first.EquipmentID = g.EquipmentID
		case g.EquipmentID != "" && g.EquipmentID != first.EquipmentID:
			differ("equipment_id")
		}
		switch {
		case first.Kind == "":
			first.Kind = g.Kind
		case g.Kind != "" && g.Kind != first.Kind:
			differ("kind")
		}
		switch h := g.HoursOperatorConfirmed; {
		case first.HoursOperatorConfirmed == nil:
			first.HoursOperatorConfirmed = h
		case h != nil && *h != *first.HoursOperatorConfirmed:
			differ("hours_operator_confirmed")
		}
	}
	return out
}

func (c *invoiceCall) resolveLeftOut(given []string, waiting []inboxItem, invoices []*invoiceToLog) []inboxItem {
	ids := inboxIDs(waiting)
	var out []inboxItem
	seen := map[string]bool{}
	for i, g := range given {
		id, ok := resolveInboxID(ids, strings.TrimSpace(g))
		if !ok {
			c.refuse("left_out[%d]: %q: %s", i, g, noSuchInboxFile(waiting))
			continue
		}
		it := waiting[slices.Index(ids, id)]
		if slices.ContainsFunc(invoices, func(v *invoiceToLog) bool { return v.File == id }) {
			c.refuse("left_out[%d]: %s is also in invoices; list it in one of the two", i, it.Filename)
			continue
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, it)
		}
	}
	return out
}

// readInvoiceToLog fills in the facts, the item and the reading of one invoice.
func (d assistantToolDeps) readInvoiceToLog(ctx context.Context, c *invoiceCall, inbox *inboxStore, equipment []equipmentItem, v *invoiceToLog) error {
	it, err := inbox.Get(v.File)
	if err != nil {
		return err
	}
	name := it.Filename
	switch v.Kind {
	case "", "maintenance", "repair", "improvement":
	default:
		c.refuse("%s.kind: must be maintenance, repair or improvement", v.at)
	}
	column, err := inbox.InvoiceRead(v.File)
	if err != nil {
		return err
	}
	_, have, err := decodeInboxRead(column)
	if err != nil {
		return err
	}
	cantLog := func(why string) {
		c.refuse("%s.file: %s can't be logged here (%s): put it in left_out and tell the operator, or use propose_changes with the date the operator gave", v.at, name, strings.TrimSuffix(why, "."))
	}
	if !have {
		// A photo or a scan is never stored, however often it is read.
		_, why, err := inboxTextOrWhy(ctx, it)
		if err != nil {
			return err
		}
		if why != "" {
			cantLog(why)
		} else {
			c.refuse("%s.file: %s hasn't been read; read it with read_inbox first, and if that gives not_read, put it in left_out", v.at, name)
		}
		return nil
	}
	// Worked out again, so a serial recorded since the read is used.
	facts, err := d.readInboxInvoice(ctx, inbox, v.File)
	if err != nil {
		return err
	}
	why := facts.NotRead
	if why == "" && facts.PerformedAt == "" {
		why = "no date was read from it"
	}
	if why != "" {
		cantLog(why)
		return nil
	}
	v.facts = facts

	id := v.EquipmentID
	if facts.EquipmentMatch != nil {
		id = facts.EquipmentMatch.ID
	}
	if id == "" {
		c.refuse("%s.equipment_id: no serial number on %s matches an item; give equipment_id, or put it in left_out and ask which item", v.at, name)
	} else if i := slices.IndexFunc(equipment, func(e equipmentItem) bool { return e.ID == id }); i < 0 {
		c.refuse("%s.equipment_id: no equipment with id %q (find it with find_equipment)", v.at, id)
	} else {
		v.item = equipment[i]
	}

	v.hours = facts.Hours
	if h := v.HoursOperatorConfirmed; h != nil {
		v.hours = h
		if !facts.HoursUnclear && len(facts.HoursPrinted) > 1 && !slices.Contains(facts.HoursPrinted, *h) {
			c.refuse("%s.hours_operator_confirmed: %s prints %s; give the one the operator chose, or leave it out", v.at, name, hoursList(facts.HoursPrinted))
		}
	}
	return nil
}

// invoiceJob is a job and the invoices that cover it, the one to prefer first.
type invoiceJob struct {
	rule     effectiveMaintenanceRule
	invoices []*invoiceToLog
}

// tickedBy is the first invoice that can tick the job, or nil and why the
// preferred one can't.
func (j invoiceJob) tickedBy(records *documentStore) (*invoiceToLog, string, error) {
	var first string
	for _, v := range j.invoices {
		why, err := jobNotTicked(records, j.rule, v)
		if err != nil {
			return nil, "", err
		}
		if why == "" {
			return v, "", nil
		}
		if first == "" {
			first = why
		}
	}
	return nil, first, nil
}

// resolveJobs is each job named, once, with its invoices: the later date first,
// and of two on one date the one with hours.
func (c *invoiceCall) resolveJobs(records *documentStore, invoices []*invoiceToLog) ([]invoiceJob, error) {
	var out []invoiceJob
	index := map[string]int{}
	for _, v := range invoices {
		if v.item.ID == "" || len(v.Jobs) == 0 {
			continue
		}
		sched, err := records.MaintenanceSchedule(maintenanceRuleFilter{EquipmentID: v.item.ID, IncludeStored: true})
		if err != nil {
			return nil, err
		}
		named := map[string]bool{}
		for _, id := range v.Jobs {
			id = strings.TrimSpace(id)
			if named[id] {
				continue
			}
			named[id] = true
			i := slices.IndexFunc(sched.Rules, func(r effectiveMaintenanceRule) bool { return r.ID == id })
			if i < 0 {
				c.refuse("%s.jobs: %q isn't a job on %s; %s", v.at, id, v.item.Name, itemJobs(sched))
				continue
			}
			at, seen := index[id]
			if !seen {
				index[id] = len(out)
				out = append(out, invoiceJob{sched.Rules[i], []*invoiceToLog{v}})
				continue
			}
			out[at].invoices = append(out[at].invoices, v)
		}
	}
	for _, job := range out {
		slices.SortStableFunc(job.invoices, func(a, b *invoiceToLog) int {
			if c := strings.Compare(b.facts.PerformedAt, a.facts.PerformedAt); c != 0 {
				return c
			}
			switch {
			case a.hours != nil && b.hours == nil:
				return -1
			case a.hours == nil && b.hours != nil:
				return 1
			}
			return 0
		})
	}
	return out, nil
}

// itemJobs is what Mate can pick from, or why there is nothing to.
func itemJobs(sched maintenanceSchedule) string {
	var parts []string
	for _, r := range sched.Rules {
		parts = append(parts, r.ID+" "+r.Description)
	}
	out := "it has no jobs, so leave jobs out"
	if len(parts) > 0 {
		out = "its jobs are " + strings.Join(parts, ", ")
	}
	for _, e := range sched.Errors {
		out += " (its profile can't be read: " + e.Error + ")"
	}
	return out
}

// jobNotTicked is why the card leaves a job alone, in words for the operator,
// or "" when it can be ticked or completed.
func jobNotTicked(records *documentStore, rule effectiveMaintenanceRule, v *invoiceToLog) (string, error) {
	day := v.facts.PerformedAt
	switch {
	case rule.NotApplicable:
		return "marked not applicable", nil
	case rule.LastDoneAt > day:
		return "already done " + formatProposalDate(rule.LastDoneAt), nil
	// The same day is taken for the same job, unless only the invoice says
	// what the hours were.
	case rule.LastDoneAt == day && (rule.LastDoneHours != nil || v.hours == nil):
		return "already done " + formatProposalDate(rule.LastDoneAt), nil
	case rule.LastDoneHours != nil && v.hours != nil:
		// A job's hours never go backwards, whatever the dates say.
		lower, err := readsLower(records, *rule.LastDoneHours, v)
		if err != nil || lower {
			return "it already has a higher reading", err
		}
	}
	if rule.FixedDueDate == "" {
		return "", nil
	}
	// A fixed-date job is completed, which takes more than a tick does.
	_, _, err := planMaintenanceCompletion(rule.maintenanceRule, maintenanceLogEntryInput{PerformedAt: day, Hours: v.hours}, "")
	var verr *inventoryValidationError
	switch {
	case errors.As(err, &verr) && verr.Field == "hours":
		return "the card has no hours reading for it", nil
	case errors.As(err, &verr) && verr.Field == "new_due_date":
		return "it needs a new due date", nil
	}
	return "", err
}

// readsLower says the invoice's reading, as true hours, is under had.
func readsLower(records *documentStore, had float64, v *invoiceToLog) (bool, error) {
	day, err := time.Parse("2006-01-02", v.facts.PerformedAt)
	if err != nil {
		return false, fmt.Errorf("parse performed_at: %w", err)
	}
	var hours float64
	err = records.Read(lockLogInvoicesReadHours, func(q sqlQueryer) error {
		var err error
		hours, err = convertGaugeHoursToTrueTx(q, v.item.ID, *v.hours, day)
		return err
	})
	return hours < had, err
}

// checkLeftOff refuses a call that says nothing of a waiting file that was
// read, whether or not it can be logged.
func (c *invoiceCall) checkLeftOff(inbox *inboxStore, waiting []inboxItem, invoices []*invoiceToLog, leftOut []inboxItem) error {
	short := shortInboxIDs(inboxIDs(waiting))
	var missing []string
	for _, it := range waiting {
		if slices.ContainsFunc(invoices, func(v *invoiceToLog) bool { return v.File == it.ID }) ||
			slices.ContainsFunc(leftOut, func(l inboxItem) bool { return l.ID == it.ID }) {
			continue
		}
		column, err := inbox.InvoiceRead(it.ID)
		if err != nil {
			return err
		}
		stored, have, err := decodeInboxRead(column)
		if err != nil {
			return err
		}
		if !have {
			continue
		}
		why := ""
		if stored.Facts.PerformedAt == "" {
			why = ", no date was read from it: list it in left_out"
		}
		missing = append(missing, short[it.ID]+" ("+it.Filename+why+")")
	}
	if len(missing) > 0 {
		c.refuse("not on the card: %s; add each to invoices, or list it in left_out if the operator did not ask for it", strings.Join(missing, ", "))
	}
	return nil
}

// invoiceOps is the changeset: each invoice's entry, then the jobs ticked.
func invoiceOps(invoices []*invoiceToLog) []changeOp {
	var entries, ticks []changeOp
	create := func(fields map[string]any) changeOp {
		return changeOp{Type: recordTypeMaintenanceLog, Action: changeCreate, Fields: fields}
	}
	for _, v := range invoices {
		facts := v.facts
		// common is what every entry this invoice makes says.
		common := func() map[string]any {
			f := map[string]any{"performed_at": facts.PerformedAt}
			if facts.Who != "" {
				f["who"] = facts.Who
			}
			if facts.Description != "" {
				f["description"] = facts.Description
			}
			if v.hours != nil {
				f["meter_reading"] = *v.hours
				if v.HoursOperatorConfirmed != nil {
					f["hours_confirmed"] = true
				}
			}
			return f
		}
		main := common()
		if facts.Cost != nil {
			main["cost"] = *facts.Cost
		}
		if facts.Currency != "" {
			main["currency"] = facts.Currency
		}
		main[inboxFileIDs] = []any{v.File}

		rest := v.fixed
		// Completing a job is maintenance, so a repair or improvement keeps its
		// own entry and each job takes another.
		if len(rest) > 0 && (v.Kind == "" || v.Kind == "maintenance") {
			main["rule_id"], rest = rest[0].ID, rest[1:]
		} else {
			main["equipment_id"] = v.item.ID
			if v.Kind != "" && v.Kind != "maintenance" {
				main["kind"] = v.Kind
			}
		}
		entries = append(entries, create(main))
		for _, rule := range rest {
			f := common()
			f["rule_id"] = rule.ID
			entries = append(entries, create(f))
		}

		for _, rule := range v.ticked {
			f := map[string]any{"last_done_at": facts.PerformedAt}
			if v.hours != nil {
				f["last_done_meter_reading"] = *v.hours
			}
			if rule.Acknowledged {
				f["acknowledged_reason"] = nil
			}
			ticks = append(ticks, changeOp{Type: recordTypeMaintenanceRule, Action: changeUpdate, ID: rule.ID, Fields: f})
		}
	}
	return append(entries, ticks...)
}

var mateToolLogInvoices = mateTool{
	name:      logInvoicesTool,
	effect:    effectActs,
	audiences: audienceNobody,
	function: openRouterFunctionDef{
		Description: "Log the invoices waiting in the Inbox as service records. Read each with read_inbox first, then " +
			"name them all in ONE call. You say which invoices and which jobs each covers; the server writes the date, " +
			"who, cost, work description, hours and the attached file from what it read, and picks the item by the " +
			"serial number on the invoice. It changes nothing: the operator sees a card under your reply and taps " +
			"Apply. Every read invoice still waiting must be in invoices or in left_out.",
		Parameters: json.RawMessage(`{
					"type": "object",
					"properties": {
						"invoices": {
							"type": "array",
							"items": {
								"type": "object",
								"properties": {
									"file": {"type": "string", "description": "The file's id from read_inbox."},
									"equipment_id": {"type": "string", "description": "The item, only when read_inbox gave no equipment_match."},
									"jobs": {"type": "array", "items": {"type": "string"}, "description": "Rule ids from list_maintenance the invoice says were done."},
									"hours_operator_confirmed": {"type": "number", "description": "The meter reading, only when the operator told you the figure."},
									"kind": {"type": "string", "enum": ["maintenance", "repair", "improvement"], "description": "maintenance when left out."}
								},
								"required": ["file"]
							}
						},
						"left_out": {"type": "array", "items": {"type": "string"}, "description": "Ids of files read that are not going on this card: not asked for, or not able to be logged."}
					},
					"required": ["invoices"]
				}`),
	},
	execute:  plainTool(assistantToolDeps.executeLogInvoices),
	subject:  fixedSubject("the invoices"),
	describe: func(json.RawMessage) string { return "Preparing the service records…" },
	collect:  collectProposalFromToolResult,
}

// proposalResult dry-runs ops and answers with them as a proposal: the end of
// every tool that proposes a changeset of Mate's or the server's.
func (d assistantToolDeps) proposalResult(tool string, store *documentStore, given []changeOp, notes []string) (string, error) {
	if usesInboxFiles(given) {
		inbox, err := d.inboxStoreFor(tool)
		if err != nil {
			return "", err
		}
		if err := checkInboxStore(inbox, store); err != nil {
			return "", fmt.Errorf("%s: %w", tool, err)
		}
		if err := resolveInboxFileIDs(inbox, given); err != nil {
			return "", fmt.Errorf("%s: %w", tool, err)
		}
	}
	ops, err := defaultRecordRegistry.prepare(store, d.today, given)
	if err != nil {
		return "", fmt.Errorf("%s: %w", tool, err)
	}

	result := assistantProposeResult{
		Proposal: assistantProposal{ID: uuid.NewString(), Ops: ops, Notes: notes, Status: assistantProposalPending},
		NextStep: "This is a proposal, not a change. Nothing has been written. The operator sees it as a card under your " +
			"reply with Apply and Dismiss buttons. Tell them to tap Apply to make the change, and never say it is done.",
	}
	body, err := json.Marshal(result)
	if err != nil {
		return "", fmt.Errorf("%s: marshal proposal: %w", tool, err)
	}
	return string(body), nil
}
