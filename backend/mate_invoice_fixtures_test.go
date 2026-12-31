package main

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Fixtures for Mate logging services from Inbox invoices (ADR 0326). Every
// serial, order number and amount here is made up.

const (
	portSerial      = "KX9912345"
	starboardSerial = "KX9954321"
	invoiceAccount  = "1234 5678"
)

// mateInvoiceLines is a yard invoice in the glued header layout.
func mateInvoiceLines(job, serial string) []string {
	return []string{
		"Example Diesel Services - Tax Invoice " + job,
		"Date in Service Repair Date",
		"15/09/2405/10/26555111222",
		"Engine serial " + serial,
		"Serviced the " + job + " unit",
		"Pay to BSB 062-000 Acc " + invoiceAccount,
	}
}

func mateInvoiceReply(job, hours, cost string) string {
	return `{"fields":{"performed_at":"2026-10-20","who":"Example Diesel","cost":` + cost +
		`,"currency":"AUD","description":"Serviced the ` + job + ` unit"},"equipment_hint":"Example 6.7",` +
		`"date_as_printed":"20/10/26","date_basis":"invoice","several_jobs":false,"hours_printed":` + hours + `,"missing":{}}`
}

// mateInvoiceDoer answers each read from the invoice the request holds.
func mateInvoiceDoer() *fakeMateDoer {
	return &fakeMateDoer{reply: func(_ int, body string) (string, error) {
		switch {
		case strings.Contains(body, "INVPORT"):
			return mateInvoiceReply("INVPORT", "[935,965]", "1001.5"), nil
		case strings.Contains(body, "INVSTBD"):
			return mateInvoiceReply("INVSTBD", "[949,949]", "1002.25"), nil
		case strings.Contains(body, "INVGEN"):
			return mateInvoiceReply("INVGEN", "[673]", "503"), nil
		}
		return "", fmt.Errorf("no reply for this request")
	}}
}

// mateInvoiceEnv is a proposalEnv with the Inbox on the same database file, as
// main.go opens it, and Mate set up to read invoices.
type mateInvoiceEnv struct {
	*proposalEnv
	inbox                *inboxStore
	doer                 *fakeMateDoer
	port, starboard, gen equipmentItem
}

func newMateInvoiceEnv(t *testing.T) *mateInvoiceEnv {
	t.Helper()
	env := newProposalEnv(t)
	inbox, err := newInboxStore(env.docs.path)
	if err != nil {
		t.Fatalf("newInboxStore: %v", err)
	}
	t.Cleanup(func() { _ = inbox.Close() })
	prev := globalInboxStore
	globalInboxStore = inbox
	t.Cleanup(func() { globalInboxStore = prev })
	t.Setenv("INBOX_DIR", t.TempDir())
	t.Setenv("DOCUMENTS_DIR", filepath.Join(t.TempDir(), "docs"))
	withTestSecretsStore(t)
	doer := mateInvoiceDoer()
	withInboxMate(t, doer)
	env.deps.inbox = func() *inboxStore { return inbox }
	env.deps.today = mustParseDate(t, "2026-12-12")
	e := &mateInvoiceEnv{proposalEnv: env, inbox: inbox, doer: doer}
	e.port = env.equipment(t, equipmentItem{Name: "Port engine", Serial: portSerial})
	e.starboard = env.equipment(t, equipmentItem{Name: "Starboard engine", Serial: starboardSerial})
	e.gen = env.equipment(t, equipmentItem{Name: "Generator"})
	return e
}

func (e *mateInvoiceEnv) upload(t *testing.T, name, job, serial string) string {
	t.Helper()
	return uploadTextInvoice(t, name, mateInvoiceLines(job, serial))
}

// readInbox runs the read_inbox tool and returns its result, raw and decoded.
func (e *mateInvoiceEnv) readInbox(t *testing.T, id string) (string, map[string]any) {
	t.Helper()
	args := `{}`
	if id != "" {
		args = fmt.Sprintf(`{"id":%q}`, id)
	}
	raw, _, err := e.deps.execute(context.Background(), "read_inbox", json.RawMessage(args))
	if err != nil {
		t.Fatalf("read_inbox: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("read_inbox result: %v (%s)", err, raw)
	}
	return raw, out
}

// entryOp is a standalone log entry for an item with one Inbox file.
func entryOp(equipmentID, fileID, performedAt string, cost float64) changeOp {
	return changeOp{Type: "maintenance_log", Action: "create", Fields: map[string]any{
		"equipment_id": equipmentID, "performed_at": performedAt, "who": "Example Diesel",
		"cost": cost, "currency": "AUD", "description": "Annual service",
		"inbox_file_ids": []any{fileID},
	}}
}

// appliedFiles is each attached-file record in a proposal's stored result.
func appliedFiles(t *testing.T, p assistantProposal) []map[string]any {
	t.Helper()
	var res struct {
		Ops []struct {
			Files []map[string]any `json:"files"`
		} `json:"ops"`
	}
	if err := json.Unmarshal(p.Result, &res); err != nil {
		t.Fatalf("result: %v (%s)", err, p.Result)
	}
	var out []map[string]any
	for _, op := range res.Ops {
		out = append(out, op.Files...)
	}
	return out
}

// notesOf is the notes of an operation, joined.
func notesOf(t *testing.T, op changeOp) string {
	t.Helper()
	raw, err := json.Marshal(op)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Notes []string `json:"notes"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return strings.Join(out.Notes, "\n")
}

func awaitApply(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("timed out")
	}
}
