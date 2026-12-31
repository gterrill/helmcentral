package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
)

// The slips a live trial showed while Mate logged invoices (ADR 0326): a long id
// typed with a letter too many, a job and its item both named, a proposal
// refused until the run gave up, and then an answer that pointed at a card that
// did not exist.

func TestInboxShortIDs(t *testing.T) {
	const (
		a = "f13560b2-5bdd-4440-92af-bad3954a06f6"
		b = "f13560b2-9999-4440-92af-bad3954a06f6"
		c = "0a1b2c3d-5bdd-4440-92af-bad3954a06f6"
	)
	ids := []string{a, b, c}
	short := shortInboxIDs(ids)
	if short[c] != "0a1b2c3d" || short[a] != "f13560b2-5" || short[b] != "f13560b2-9" {
		t.Errorf("short ids: %v", short)
	}
	for given, want := range map[string]string{
		a:            a,
		c + "f":      c,
		"0a1b2c3d":   c,
		"0a1b2c3":    "",
		"f13560b2":   "", // two files start this way
		"f13560b2-9": b,
		"deadbeef":   "",
		"":           "",
	} {
		got, ok := resolveInboxID(ids, given)
		if got != want || ok != (want != "") {
			t.Errorf("resolve %q = %q %v, want %q", given, got, ok, want)
		}
	}
}

func TestMateNamesAnInboxFileByAShortOrSlippedID(t *testing.T) {
	e := newMateInvoiceEnv(t)
	port := e.upload(t, "port.pdf", "INVPORT", portSerial)
	short := port[:8]

	listRaw, list := e.readInbox(t, "")
	if items, _ := list["items"].([]any); len(items) != 1 || items[0].(map[string]any)["id"] != short {
		t.Fatalf("list: %s", listRaw)
	}
	for _, given := range []string{short, port, port + "f"} {
		raw, got := e.readInbox(t, given)
		if got["id"] != short || got["performed_at"] != "2026-10-05" {
			t.Errorf("read %q: %s", given, raw)
		}
	}

	two := opsArgs(entryOp(e.port.ID, short, "2026-10-05", 1001.5), entryOp(e.gen.ID, port+"f", "2026-10-05", 1001.5))
	if msg := proposeError(t, e.deps, two); !strings.Contains(msg, "one file goes on one entry") {
		t.Errorf("one file named two ways: %s", msg)
	}

	p := e.propose(t, opsArgs(entryOp(e.port.ID, port+"f", "2026-10-05", 1001.5)))
	if got := opInboxIDs(p.Ops[0].Fields[inboxFileIDs]); !slices.Equal(got, []string{port}) {
		t.Errorf("stored ids: %v", got)
	}
	if !slices.ContainsFunc(p.Ops[0].Watches, func(w recordWatch) bool { return w.Type == watchInboxFile && w.ID == port }) {
		t.Errorf("watches: %+v", p.Ops[0].Watches)
	}
	applied, err := e.apply(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if files := appliedFiles(t, applied); len(files) != 1 || files[0]["inbox_id"] != port || files[0]["status"] != proposalFileAttached {
		t.Errorf("files: %v", files)
	}
}

func TestAWrongInboxIDSaysWhatIsWaiting(t *testing.T) {
	e := newMateInvoiceEnv(t)
	port := e.upload(t, "port.pdf", "INVPORT", portSerial)
	waiting := port[:8] + " (port.pdf)"

	raw, got := e.readInbox(t, "deadbeef-0000")
	reason := fmt.Sprint(got["not_read"])
	if !strings.Contains(reason, "no waiting file has that id") || !strings.Contains(reason, waiting) || strings.Contains(raw, "no longer") {
		t.Errorf("read_inbox: %s", raw)
	}

	msg := proposeError(t, e.deps, opsArgs(entryOp(e.port.ID, "deadbeef-0000", "2026-10-05", 1)))
	if !strings.Contains(msg, "no waiting file has that id") || !strings.Contains(msg, waiting) {
		t.Errorf("propose_changes: %s", msg)
	}
}

func TestProposeLogEntry_TheJobAndItsOwnItemMayBothBeNamed(t *testing.T) {
	e := newMateInvoiceEnv(t)
	rule, err := e.docs.CreateMaintenanceRuleCmd(maintenanceRuleRequest{EquipmentID: &e.port.ID, Description: "Oil", IntervalMonths: iptr(12)})
	if err != nil {
		t.Fatal(err)
	}
	loose, err := e.docs.CreateMaintenanceRuleCmd(maintenanceRuleRequest{Description: "Flares", IntervalMonths: iptr(12)})
	if err != nil {
		t.Fatal(err)
	}
	log := func(ruleID, equipmentID string) changeOp {
		return changeOp{Type: "maintenance_log", Action: "create", Fields: map[string]any{
			"rule_id": ruleID, "equipment_id": equipmentID, "performed_at": "2026-10-05",
		}}
	}
	for name, op := range map[string]changeOp{"another item": log(rule.ID, e.gen.ID), "a job with no item": log(loose.ID, e.port.ID)} {
		if msg := proposeError(t, e.deps, opsArgs(op)); !strings.Contains(msg, "exactly one of rule_id or equipment_id") {
			t.Errorf("%s: %s", name, msg)
		}
	}
	runPropose(t, e.deps, opsArgs(
		changeOp{Type: "maintenance_rule", Action: "create", Fields: map[string]any{"equipment_id": e.port.ID, "description": "Belt", "interval_months": 12}},
		log("$1", e.port.ID),
	))

	p := e.propose(t, opsArgs(log(rule.ID, e.port.ID)))
	if !strings.HasPrefix(p.Ops[0].Description, "Log ") || !strings.Contains(p.Ops[0].Description, "as done") {
		t.Errorf("description %q", p.Ops[0].Description)
	}
	if _, err := e.apply(p.ID); err != nil {
		t.Fatal(err)
	}
	entries, err := e.docs.ListMaintenanceLogEntries(maintenanceLogFilter{EquipmentID: e.port.ID})
	if err != nil || len(entries) != 1 || entries[0].RuleID == nil || *entries[0].RuleID != rule.ID {
		t.Fatalf("entries %v %+v", err, entries)
	}
}

// refusingTools refuses each propose_changes call with the next reason, the last
// one repeating.
type refusingTools struct {
	fakeToolExecutor
	reasons []string

	mu   sync.Mutex
	runs int
}

func (r *refusingTools) execute(context.Context, string, json.RawMessage) (string, assistantToolOutcome, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	reason := r.reasons[min(r.runs, len(r.reasons)-1)]
	r.runs++
	return "", assistantToolOutcome{}, errors.New(reason)
}

func proposeRounds(t *testing.T, n int) []*http.Response {
	t.Helper()
	var out []*http.Response
	for i := range n {
		out = append(out, toolCallResponse(t, fmt.Sprintf("p%d", i), "propose_changes", fmt.Sprintf(`{"operations":[%d]}`, i), openRouterUsage{}))
	}
	return append(out, finalResponse(t, "nothing was proposed", "m", openRouterUsage{}))
}

func runRefusals(t *testing.T, rounds int, reasons ...string) (*queuedChatDoer, *refusingTools) {
	t.Helper()
	doer := queued(proposeRounds(t, rounds)...)
	tools := &refusingTools{reasons: reasons}
	emit, _ := recordingEmitter()
	runner := &assistantRunner{doer: doer, apiKey: "k", model: "m", tools: tools, emit: emit}
	if _, err := runner.run(context.Background(), "system", "", nil); err != nil {
		t.Fatalf("run: %v", err)
	}
	return doer, tools
}

func TestAssistantBudget_ADifferentRefusalOfAProposalIsProgress(t *testing.T) {
	// Three refusals, each for a new reason, then the tool is withheld: two
	// rounds of that stall the run.
	rounds := assistantMaxToolFailures + assistantMaxStalledRounds
	doer, tools := runRefusals(t, rounds, "bad date", "bad item", "bad cost", "bad file")
	if len(doer.requests) != rounds+1 {
		t.Fatalf("%d requests, want %d", len(doer.requests), rounds+1)
	}
	for i, req := range doer.requests {
		if last := i == len(doer.requests)-1; (len(req.Tools) == 0) != last {
			t.Errorf("request %d offered %d tools", i, len(req.Tools))
		}
	}
	if tools.runs != assistantMaxToolFailures {
		t.Errorf("propose_changes ran %d times, want %d", tools.runs, assistantMaxToolFailures)
	}
}

func TestAssistantBudget_TheSameRefusalAgainIsNotProgress(t *testing.T) {
	doer, _ := runRefusals(t, stalledToolRounds, "bad date")
	if len(doer.requests) != stalledToolRounds+1 || len(doer.requests[stalledToolRounds].Tools) != 0 {
		t.Fatalf("%d requests: the repeated reason should have stalled the run", len(doer.requests))
	}
}

const noCardSentence = "there is no card"

func TestAssistantBudget_TheForcedFinalIsToldThereIsNoCard(t *testing.T) {
	doer, _ := runRefusals(t, stalledToolRounds, "bad date")
	system := func(i int) string { return string(doer.requests[i].Messages[0].Content) }
	if got := system(stalledToolRounds); !strings.Contains(got, noCardSentence) {
		t.Errorf("forced final: %s", got)
	}

	// Refused once, then accepted: there is a card, so nothing is said of it.
	var responses []*http.Response
	for range stalledToolRounds {
		responses = append(responses, toolCallResponse(t, "p", "get_tides", `{"lat":1}`, openRouterUsage{}))
	}
	doer = queued(append(responses, finalResponse(t, "done", "m", openRouterUsage{}))...)
	emit, _ := recordingEmitter()
	runner := &assistantRunner{doer: doer, apiKey: "k", model: "m", tools: &fakeToolExecutor{}, emit: emit}
	if _, err := runner.run(context.Background(), "system", "", nil); err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := system(stalledToolRounds); strings.Contains(got, noCardSentence) {
		t.Errorf("no proposal was asked for: %s", got)
	}
}

func TestDraftCheck_NoCardNoClaim(t *testing.T) {
	call := func(err string) mateRunCall {
		c := mateRunCall{call: openRouterToolCall{Function: openRouterToolCallFunction{Name: "propose_changes"}}, err: err}
		if err == "" {
			c.result = `{"proposal":{"id":"p","status":"pending","ops":[{"type":"maintenance_rule","action":"create"}]}}`
		}
		return c
	}
	refused := mateRunRecord{call("bad date"), call("bad item")}
	claims := []string{
		"The proposal is waiting under this reply — tap Apply.",
		"Tap **Apply** to save them.",
		"The card is ready below.",
		"I couldn't read the hours, but the proposal is waiting for you.",
		"Nothing is written until you tap Apply.",
	}
	honest := []string{
		"Nothing was proposed, so there is no card.",
		"I couldn't make the proposal: the date was refused. There's nothing waiting for you to apply.",
		"There is no card, so don't tap Apply.",
		"I was not able to get a proposal ready.",
	}
	trips := func(draft string, run mateRunRecord) bool {
		triggers, instruction := assistantToolDeps{}.checkDraftTriggers(draft, run)
		if len(triggers) > 0 && !strings.Contains(instruction, "no card exists") {
			t.Errorf("instruction: %s", instruction)
		}
		return slices.Contains(triggers, "proposal card claim")
	}
	for _, draft := range claims {
		if !trips(draft, refused) {
			t.Errorf("not caught: %q", draft)
		}
		if trips(draft, append(slices.Clone(refused), call(""))) {
			t.Errorf("tripped with a card: %q", draft)
		}
		if trips(draft, nil) {
			t.Errorf("tripped with no propose_changes call: %q", draft)
		}
	}
	for _, draft := range honest {
		if trips(draft, refused) {
			t.Errorf("tripped on the truth: %q", draft)
		}
	}
}
