package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Mate's proposals (ADR 0146, generalised by ADR 0158). Mate never writes a
// record: propose_changes validates a changeset and returns it as data, the
// runner saves it with the assistant message that carries it, and the
// operator's Apply tap runs it (applyAssistantProposal below) through the same
// commands the records' HTTP handlers use. This file is the persistence half;
// changeset.go is the type-agnostic logic and record_type_*.go the types.

const (
	assistantProposalPending   = "pending"
	assistantProposalApplied   = "applied"
	assistantProposalDismissed = "dismissed"
	// assistantProposalStale is a proposal that could no longer be applied as
	// written: a rule changed after Mate proposed it, or an operation failed
	// its validation against the schedule as it now stands. It is stored, with
	// the reason, so a reloaded card and Mate's next turn both know.
	assistantProposalStale = "stale"
	// assistantProposalUndone is an applied proposal the skipper took back with
	// Undo. It is final: the card shows it undone, with no Undo left.
	assistantProposalUndone = "undone"
)

// The refusals Apply and Dismiss report. All are expected conditions, not
// database failures: assistantProposalErrorStatus maps them to 404/409.
var (
	errAssistantProposalNotFound  = errors.New("proposal not found")
	errAssistantProposalStale     = errors.New("a record changed since Mate proposed this, so nothing was applied")
	errAssistantProposalDismissed = errors.New("this proposal was dismissed and can no longer be applied")
	errAssistantProposalApplied   = errors.New("this proposal was already applied and can no longer be dismissed")
	errAssistantProposalUndone    = errors.New("this proposal was undone and can no longer be applied or dismissed")
	// errAssistantProposalNotUndoable is Undo on anything but a kept fact that
	// was applied.
	errAssistantProposalNotUndoable = errors.New("only a fact Mate kept can be undone")
	// errMateMemoryChanged is Undo on a fact rewritten since it was kept.
	errMateMemoryChanged = errors.New("that fact was changed after Mate kept it, so Undo left it alone. Someone who can open Settings, under Mate, can remove it")
)

// assistantProposal is one card under an assistant message: a validated
// changeset waiting for the operator. Status is pending until the operator
// taps Apply or Dismiss; Result is what Apply did (the record each operation
// wrote) and is what a repeated Apply answers with.
type assistantProposal struct {
	ID        string     `json:"id"`
	MessageID string     `json:"message_id"`
	Ops       []changeOp `json:"ops"`
	Status    string     `json:"status"`
	// Notes are what the card says about what it leaves out (ADR 0326),
	// written by the server.
	Notes []string `json:"notes,omitempty"`
	// StaleReason is why a stale proposal was refused, in words for the card.
	StaleReason string          `json:"stale_reason,omitempty"`
	ResolvedAt  *time.Time      `json:"resolved_at,omitempty"`
	Result      json.RawMessage `json:"result,omitempty"`
	CreatedAt   time.Time       `json:"created_at"`
}

// createAssistantProposalsSchema adds the proposals table to the assistant's
// half of the one business database. Called from createAssistantSchema.
//
// The foreign key to messages is real (ON DELETE CASCADE), unlike
// message_attachments' deliberate absence of one (ADR 0141): a proposal has no
// meaning without the message that carries it, and deleting a conversation
// already deletes its messages.
func createAssistantProposalsSchema(db *sql.DB) error {
	if _, err := db.Exec(assistantProposalsTableDDL); err != nil {
		return fmt.Errorf("create assistant_message_proposals table: %w", err)
	}
	// Before the rebuild below, which copies every column.
	if err := addProposalNotesColumn(db); err != nil {
		return err
	}
	if err := allowUndoneProposalStatus(db); err != nil {
		return err
	}
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS assistant_message_proposals_message ON assistant_message_proposals (message_id)`); err != nil {
		return fmt.Errorf("index assistant_message_proposals table: %w", err)
	}
	return convertLegacyProposals(db)
}

const assistantProposalsTableDDL = `
	CREATE TABLE IF NOT EXISTS assistant_message_proposals (
		id          TEXT PRIMARY KEY,
		message_id  TEXT NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
		position    INTEGER NOT NULL,
		ops         TEXT NOT NULL,
		status      TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'applied', 'dismissed', 'stale', 'undone')),
		stale_reason TEXT NOT NULL DEFAULT '',
		resolved_at INTEGER,
		result      TEXT NOT NULL DEFAULT '',
		created_at  INTEGER NOT NULL,
		notes       TEXT NOT NULL DEFAULT ''
	)`

// addProposalNotesColumn gives a proposals table made before cards had notes
// (ADR 0326) its column; those rows have none.
func addProposalNotesColumn(db *sql.DB) error {
	var have int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('assistant_message_proposals') WHERE name = 'notes'`).Scan(&have); err != nil {
		return fmt.Errorf("read assistant_message_proposals columns: %w", err)
	}
	if have > 0 {
		return nil
	}
	if _, err := db.Exec(`ALTER TABLE assistant_message_proposals ADD COLUMN notes TEXT NOT NULL DEFAULT ''`); err != nil {
		return fmt.Errorf("add assistant_message_proposals.notes: %w", err)
	}
	return nil
}

// allowUndoneProposalStatus rebuilds a proposals table made before 'undone'
// existed, because SQLite cannot change a CHECK in place. Every row is kept.
func allowUndoneProposalStatus(db *sql.DB) error {
	var ddl string
	if err := db.QueryRow(`SELECT sql FROM sqlite_master WHERE type = 'table' AND name = 'assistant_message_proposals'`).Scan(&ddl); err != nil {
		return fmt.Errorf("read assistant_message_proposals definition: %w", err)
	}
	if strings.Contains(ddl, "'undone'") {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin rebuild of assistant_message_proposals: %w", err)
	}
	defer tx.Rollback()
	for _, stmt := range []string{
		`DROP INDEX IF EXISTS assistant_message_proposals_message`,
		`ALTER TABLE assistant_message_proposals RENAME TO assistant_message_proposals_old`,
		assistantProposalsTableDDL,
		`INSERT INTO assistant_message_proposals (` + assistantProposalColumns + `, position)
		 SELECT ` + assistantProposalColumns + `, position FROM assistant_message_proposals_old`,
		`DROP TABLE assistant_message_proposals_old`,
	} {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("rebuild assistant_message_proposals: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit rebuild of assistant_message_proposals: %w", err)
	}
	return nil
}

const assistantProposalColumns = `id, message_id, ops, status, stale_reason, resolved_at, result, created_at, notes`

func scanAssistantProposal(row rowScanner) (assistantProposal, error) {
	var p assistantProposal
	var opsJSON, result, notes string
	var resolvedAt sql.NullInt64
	var createdAt int64
	if err := row.Scan(&p.ID, &p.MessageID, &opsJSON, &p.Status, &p.StaleReason, &resolvedAt, &result, &createdAt, &notes); err != nil {
		return assistantProposal{}, err
	}
	if err := json.Unmarshal([]byte(opsJSON), &p.Ops); err != nil {
		return assistantProposal{}, fmt.Errorf("decode proposal %s ops: %w", p.ID, err)
	}
	if notes != "" {
		if err := json.Unmarshal([]byte(notes), &p.Notes); err != nil {
			return assistantProposal{}, fmt.Errorf("decode proposal %s notes: %w", p.ID, err)
		}
	}
	if resolvedAt.Valid {
		t := time.Unix(resolvedAt.Int64, 0).UTC()
		p.ResolvedAt = &t
	}
	if result != "" {
		p.Result = json.RawMessage(result)
	}
	p.CreatedAt = time.Unix(createdAt, 0).UTC()
	return p, nil
}

// newAppliedProposal is a proposal a tool carried out itself: applied at the
// given time, with what each operation wrote. For a kept fact the write itself
// waits for the message save (commitKeptFactsTx), so a run that saves no reply
// keeps no fact.
func newAppliedProposal(id string, ops []changeOp, result json.RawMessage, at time.Time) assistantProposal {
	resolved := at.UTC()
	return assistantProposal{ID: id, Ops: ops, Status: assistantProposalApplied, ResolvedAt: &resolved, Result: result}
}

// insertAssistantProposalsTx saves a message's proposals in the transaction
// that saves the message, so a run that fails or is cancelled (which saves no
// message) saves no proposal, and a message is never saved without them. It
// fills in each proposal's MessageID, Status and CreatedAt on the slice it is
// given.
func insertAssistantProposalsTx(tx *sql.Tx, messageID string, proposals []assistantProposal, now time.Time) error {
	for i := range proposals {
		p := &proposals[i]
		if strings.TrimSpace(p.ID) == "" {
			return errors.New("insert proposal: id is required")
		}
		if len(p.Ops) == 0 {
			return fmt.Errorf("insert proposal %s: no operations", p.ID)
		}
		opsJSON, err := json.Marshal(p.Ops)
		if err != nil {
			return fmt.Errorf("encode proposal %s ops: %w", p.ID, err)
		}
		notes := ""
		if len(p.Notes) > 0 {
			encoded, err := json.Marshal(p.Notes)
			if err != nil {
				return fmt.Errorf("encode proposal %s notes: %w", p.ID, err)
			}
			notes = string(encoded)
		}
		p.MessageID = messageID
		p.CreatedAt = now
		// A proposal comes in pending (the zero value), or applied through
		// newAppliedProposal: one the tool already carried out because the
		// skipper asked for it (remember_fact), saved with what it wrote so the
		// card can show it and offer an undo. Anything else is a mistake.
		var resolvedAt any
		switch p.Status {
		case "", assistantProposalPending:
			if p.ResolvedAt != nil || len(p.Result) > 0 {
				return fmt.Errorf("insert proposal %s: a pending proposal has no result", p.ID)
			}
			p.Status = assistantProposalPending
		case assistantProposalApplied:
			if p.ResolvedAt == nil || len(p.Result) == 0 {
				return fmt.Errorf("insert proposal %s: an applied proposal needs its result and time", p.ID)
			}
			resolvedAt = p.ResolvedAt.Unix()
			// The tool kept nothing yet: the fact commits here, with its card.
			// A full list or a fact kept meanwhile must not cost the reply: the
			// card is stored stale, saying it was not kept and why.
			if err := commitKeptFactsTx(tx, *p, now); err != nil {
				reason := notKeptReason(err)
				if reason == "" {
					return err
				}
				p.Status, p.StaleReason, p.Result = assistantProposalStale, reason, nil
			}
		default:
			return fmt.Errorf("insert proposal %s: cannot be saved as %q", p.ID, p.Status)
		}
		if _, err := tx.Exec(
			`INSERT INTO assistant_message_proposals (id, message_id, position, ops, status, stale_reason, resolved_at, result, created_at, notes)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			p.ID, messageID, i, string(opsJSON), p.Status, p.StaleReason, resolvedAt, string(p.Result), now.Unix(), notes); err != nil {
			return fmt.Errorf("insert proposal %s: %w", p.ID, err)
		}
	}
	return nil
}

// proposalsForMessages returns every proposal on the given messages, grouped
// by message id and position-ordered, with the status each has right now.
func proposalsForMessages(q sqlQueryer, messageIDs []string) (map[string][]assistantProposal, error) {
	if len(messageIDs) == 0 {
		return nil, nil
	}
	marks, args := inPlaceholders(messageIDs)
	rows, err := q.Query(
		`SELECT `+assistantProposalColumns+` FROM assistant_message_proposals
		 WHERE message_id IN (`+marks+`) ORDER BY message_id, position`, args...)
	if err != nil {
		return nil, fmt.Errorf("list message proposals: %w", err)
	}
	defer rows.Close()

	out := map[string][]assistantProposal{}
	for rows.Next() {
		p, err := scanAssistantProposal(rows)
		if err != nil {
			return nil, fmt.Errorf("scan message proposal: %w", err)
		}
		out[p.MessageID] = append(out[p.MessageID], p)
	}
	return out, rows.Err()
}

func assistantProposalByID(q sqlQueryer, id string) (assistantProposal, error) {
	p, err := scanAssistantProposal(q.QueryRow(`SELECT `+assistantProposalColumns+` FROM assistant_message_proposals WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return assistantProposal{}, errAssistantProposalNotFound
	}
	if err != nil {
		return assistantProposal{}, fmt.Errorf("get proposal: %w", err)
	}
	return p, nil
}

// GetProposal reads one proposal with its current status.
func (s *assistantStore) GetProposal(id string) (assistantProposal, error) {
	defer lockAssistantGetProposal.held(&s.mu).release()
	return assistantProposalByID(s.db, id)
}

// Proposal status writes and the record store (ADR 0184).
//
// A proposal's status lives in assistant_message_proposals, the assistant
// store's table, but every write that resolves one (apply, the stale mark
// after a failed apply, dismiss) runs on the record store's connection under
// the record store's mutex. That is what lets an apply's records and its
// applied mark commit in one transaction, and what keeps a Dismiss from
// landing between a failed apply and its stale mark. Only the assistant
// store's mutex is never taken on this path, so there is no lock order
// between the two to get wrong. The assistant store still creates the rows
// (with their message) and reads them.

// checkProposalStores fails fast unless the assistant store and the record
// store were opened on the same database file: the proposal row is written
// through the record store's handle, so a second file would put the applied
// mark and the records in different transactions.
func checkProposalStores(assistant *assistantStore, records *documentStore) error {
	if assistant.path != records.path {
		return fmt.Errorf("proposals: the assistant store (%s) and the record store (%s) are on different database files; a proposal must resolve in the same transaction as its records", assistant.path, records.path)
	}
	return nil
}

// dismissAssistantProposal marks a pending proposal dismissed. Dismissing a
// dismissed one is a no-op; an applied one cannot be dismissed (its writes
// happened) and neither can a stale one (there is nothing left to dismiss: it
// can no longer be applied, and the card says why). It runs in records.RunTx,
// so it waits for any apply in progress and then sees its outcome.
func dismissAssistantProposal(assistant *assistantStore, records *documentStore, id string) (assistantProposal, error) {
	if err := checkProposalStores(assistant, records); err != nil {
		return assistantProposal{}, err
	}
	var p assistantProposal
	err := records.RunTx(lockAssistantDismissProposal, func(tx *sql.Tx, now time.Time) error {
		var err error
		p, err = dismissProposalTx(tx, now, id)
		return err
	})
	if err != nil {
		return assistantProposal{}, err
	}
	return p, nil
}

func dismissProposalTx(tx *sql.Tx, now time.Time, id string) (assistantProposal, error) {
	p, err := assistantProposalByID(tx, id)
	if err != nil {
		return assistantProposal{}, err
	}
	switch p.Status {
	case assistantProposalDismissed:
		return p, nil
	case assistantProposalApplied:
		return assistantProposal{}, errAssistantProposalApplied
	case assistantProposalUndone:
		return assistantProposal{}, errAssistantProposalUndone
	case assistantProposalStale:
		return assistantProposal{}, &staleProposalError{reason: p.StaleReason}
	}
	if _, err := tx.Exec(`UPDATE assistant_message_proposals SET status = 'dismissed', resolved_at = ? WHERE id = ?`, now.Unix(), id); err != nil {
		return assistantProposal{}, fmt.Errorf("dismiss proposal: %w", err)
	}
	return assistantProposalByID(tx, id)
}

// undoAssistantProposal takes back an applied proposal that kept a fact: it
// removes the fact and marks the proposal undone, which is final. It refuses
// when the fact was rewritten since it was kept, so Undo never removes
// something other than what the card shows. A fact already removed counts as
// undone. It runs in records.RunTx, so it waits for any apply in progress.
func undoAssistantProposal(assistant *assistantStore, records *documentStore, id string) (assistantProposal, error) {
	if err := checkProposalStores(assistant, records); err != nil {
		return assistantProposal{}, err
	}
	var p assistantProposal
	err := records.RunTx(lockAssistantUndoProposal, func(tx *sql.Tx, now time.Time) error {
		var err error
		p, err = undoProposalTx(tx, id)
		return err
	})
	if err != nil {
		return assistantProposal{}, err
	}
	return p, nil
}

func undoProposalTx(tx *sql.Tx, id string) (assistantProposal, error) {
	p, err := assistantProposalByID(tx, id)
	if err != nil {
		return assistantProposal{}, err
	}
	switch p.Status {
	case assistantProposalUndone:
		return p, nil
	case assistantProposalApplied:
	default:
		return assistantProposal{}, errAssistantProposalNotUndoable
	}
	var res changeResult
	if len(p.Result) > 0 {
		if err := json.Unmarshal(p.Result, &res); err != nil {
			return assistantProposal{}, fmt.Errorf("read proposal %s result: %w", id, err)
		}
	}
	kept := 0
	for i, op := range p.Ops {
		if op.Type != recordTypeMateMemory || op.Action != changeCreate || i >= len(res.Ops) {
			return assistantProposal{}, errAssistantProposalNotUndoable
		}
		kept++
		m, err := mateMemoryByIDQ(tx, res.Ops[i].ID)
		if errors.Is(err, errMateMemoryNotFound) {
			continue
		}
		if err != nil {
			return assistantProposal{}, err
		}
		if m.Text != stringOf(op.Fields["text"]) || !m.UpdatedAt.Equal(m.CreatedAt) {
			return assistantProposal{}, errMateMemoryChanged
		}
		if err := deleteMateMemoryTx(tx, m.ID); err != nil {
			return assistantProposal{}, err
		}
	}
	if kept == 0 {
		return assistantProposal{}, errAssistantProposalNotUndoable
	}
	if _, err := tx.Exec(`UPDATE assistant_message_proposals SET status = 'undone' WHERE id = ?`, id); err != nil {
		return assistantProposal{}, fmt.Errorf("mark proposal undone: %w", err)
	}
	return assistantProposalByID(tx, id)
}

// applyAssistantProposal runs a pending proposal's operations, all in one
// transaction: every operation succeeds and the proposal is marked applied,
// or nothing is written at all. Before the first write it checks that every
// rule an operation targets is exactly as it was when Mate proposed
// (updated_at against the snapshot), so a proposal built on a stale picture
// of the schedule can never overwrite a later edit.
//
// When the schedule no longer matches the proposal (that check, an operation
// the commands now refuse, or a target that is gone), the transaction
// rolls back and the proposal is then marked stale, with the reason, in a
// second transaction. The card and Mate's next turn both see that; Apply can
// never be offered again for something that can only fail the same way.
//
// An already-applied proposal returns its stored result and writes no record,
// so a double tap or a retried request is safe; a dismissed one is refused, and
// a stale one answers with its stored reason.
//
// Inbox files an operation takes are filed after the commit and the lock
// (assistant_proposal_filing.go); a repeated Apply tries the unfiled ones
// again.
//
// Both transactions run on the record store's connection with records.mu held
// once across the pair, so nothing else that resolves a proposal can land
// between them. The commands read only through tx: calling any documentStore
// method from inside would deadlock on records.mu. The post-commit hooks run
// after the lock is released.
func applyAssistantProposal(assistant *assistantStore, records *documentStore, id string, today time.Time) (assistantProposal, error) {
	if err := checkProposalStores(assistant, records); err != nil {
		return assistantProposal{}, err
	}
	inbox := globalInboxStore
	stored, err := assistant.GetProposal(id)
	if err != nil {
		return assistantProposal{}, err
	}
	if usesInboxFiles(stored.Ops) {
		if err := checkInboxStore(inbox, records); err != nil {
			return assistantProposal{}, err
		}
	}
	p, results, err := applyAssistantProposalUnderLock(records, id, today)
	if err != nil {
		return assistantProposal{}, err
	}
	// The change is committed whatever a hook or a filing says, so the
	// proposal comes back with a hook's error and the handler can report both.
	hookErr := defaultRecordRegistry.afterCommit(results)
	return fileProposalFiles(inbox, records, p), hookErr
}

// applyAssistantProposalUnderLock holds records.mu across
// applyAssistantProposalLocked, releasing it by defer so a panic in an
// operation cannot leave the record store locked. The apply and the stale
// marking that can follow it run under one hold, so they record as one op.
func applyAssistantProposalUnderLock(records *documentStore, id string, today time.Time) (assistantProposal, []changeOpResult, error) {
	h := records.holdForTx(lockAssistantApplyProposal)
	defer h.release()
	return applyAssistantProposalLocked(records, h, id, today)
}

// applyAssistantProposalLocked is applyAssistantProposal's body; the caller
// holds records.mu through h.
func applyAssistantProposalLocked(records *documentStore, h *heldLock, id string, today time.Time) (assistantProposal, []changeOpResult, error) {
	var (
		p       assistantProposal
		results []changeOpResult
	)
	err := records.runTxLocked(h, func(tx *sql.Tx, now time.Time) error {
		var err error
		p, results, err = applyProposalTx(tx, now, today, id)
		return err
	})
	if err == nil {
		return p, results, nil
	}
	if !proposalGoesStale(err) {
		return assistantProposal{}, nil, err
	}
	settled, serr := recordProposalStaleLocked(records, h, id, err.Error())
	if serr != nil {
		if errors.Is(serr, errAssistantProposalStale) || errors.Is(serr, errAssistantProposalDismissed) {
			return assistantProposal{}, nil, serr
		}
		return assistantProposal{}, nil, fmt.Errorf("mark proposal stale: %w (after: %v)", serr, err)
	}
	// Applied meanwhile: answer as a repeated Apply would.
	return settled, nil, nil
}

// recordProposalStaleLocked marks a pending proposal stale with reason and
// returns the stale refusal. If the proposal is no longer pending, nothing is
// written and it answers with what the proposal actually is: the stored
// proposal for an applied one, the dismissed or stored-stale refusal
// otherwise. The caller holds records.mu.
func recordProposalStaleLocked(records *documentStore, h *heldLock, id, reason string) (assistantProposal, error) {
	var (
		marked  bool
		current assistantProposal
	)
	if err := records.runTxLockedAs(h, "mark proposal stale", func(tx *sql.Tx, now time.Time) error {
		var err error
		marked, current, err = markProposalStaleTx(tx, now, id, reason)
		return err
	}); err != nil {
		return assistantProposal{}, err
	}
	if marked {
		return assistantProposal{}, &staleProposalError{reason: reason}
	}
	switch current.Status {
	case assistantProposalApplied:
		return current, nil
	case assistantProposalDismissed:
		return assistantProposal{}, errAssistantProposalDismissed
	case assistantProposalStale:
		return assistantProposal{}, &staleProposalError{reason: current.StaleReason}
	}
	return assistantProposal{}, fmt.Errorf("proposal %s is still %q but the stale mark changed no row", id, current.Status)
}

// applyProposalTx is applyAssistantProposal's transaction body. It returns the
// proposal as stored after the apply and the results for the post-commit
// hooks; an already-applied proposal comes back as stored with no results.
func applyProposalTx(tx *sql.Tx, now, today time.Time, id string) (assistantProposal, []changeOpResult, error) {
	p, err := assistantProposalByID(tx, id)
	if err != nil {
		return assistantProposal{}, nil, err
	}
	switch p.Status {
	case assistantProposalApplied:
		return p, nil, nil
	case assistantProposalDismissed:
		return assistantProposal{}, nil, errAssistantProposalDismissed
	case assistantProposalUndone:
		return assistantProposal{}, nil, errAssistantProposalUndone
	case assistantProposalStale:
		return assistantProposal{}, nil, &staleProposalError{reason: p.StaleReason}
	}

	results, err := defaultRecordRegistry.apply(tx, now, today, p.Ops)
	if err != nil {
		var serials *invoiceSerialsChangedError
		if errors.As(err, &serials) {
			return assistantProposal{}, nil, &staleProposalError{reason: serials.cardReason()}
		}
		var oerr *changeOpError
		if errors.As(err, &oerr) {
			// The operator reads which change failed and why; the original
			// error stays in the chain for proposalGoesStale.
			return assistantProposal{}, nil, &appliedOpError{msg: oerr.applyMessage(len(p.Ops)), cause: err}
		}
		return assistantProposal{}, nil, err
	}
	if err := markProposalAppliedTx(tx, now, id, results); err != nil {
		return assistantProposal{}, nil, err
	}
	p, err = assistantProposalByID(tx, id)
	if err != nil {
		return assistantProposal{}, nil, err
	}
	return p, results, nil
}

// markProposalAppliedTx stores the apply's result on the proposal row and
// marks it applied, inside the transaction that wrote the records.
func markProposalAppliedTx(tx *sql.Tx, now time.Time, id string, results []changeOpResult) error {
	resultJSON, err := json.Marshal(changeResult{Ops: results})
	if err != nil {
		return fmt.Errorf("encode proposal result: %w", err)
	}
	if _, err := tx.Exec(`UPDATE assistant_message_proposals SET status = 'applied', resolved_at = ?, result = ? WHERE id = ?`,
		now.Unix(), string(resultJSON), id); err != nil {
		return fmt.Errorf("mark proposal applied: %w", err)
	}
	return nil
}

// markProposalStaleTx records why a pending proposal can no longer be
// applied. marked is false, and nothing written, when the proposal is no
// longer pending; current is then the proposal as it now stands.
func markProposalStaleTx(tx *sql.Tx, now time.Time, id, reason string) (marked bool, current assistantProposal, err error) {
	res, err := tx.Exec(
		`UPDATE assistant_message_proposals SET status = 'stale', stale_reason = ?, resolved_at = ? WHERE id = ? AND status = 'pending'`,
		reason, now.Unix(), id)
	if err != nil {
		return false, assistantProposal{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, assistantProposal{}, fmt.Errorf("mark proposal stale: rows affected: %w", err)
	}
	if n == 1 {
		return true, assistantProposal{}, nil
	}
	current, err = assistantProposalByID(tx, id)
	if err != nil {
		return false, assistantProposal{}, err
	}
	return false, current, nil
}

// appliedOpError is a failed operation of an Apply, worded for the card and
// keeping the underlying error for classification.
type appliedOpError struct {
	msg   string
	cause error
}

func (e *appliedOpError) Error() string { return e.msg }
func (e *appliedOpError) Unwrap() error { return e.cause }

// staleProposalError is a stale refusal carrying its stored or freshly worked
// out reason. It matches errAssistantProposalStale with errors.Is.
type staleProposalError struct{ reason string }

func (e *staleProposalError) Error() string        { return e.reason }
func (e *staleProposalError) Is(target error) bool { return target == errAssistantProposalStale }

// proposalGoesStale reports whether err means the records no longer match
// what the proposal was written against, so the proposal should be marked
// stale rather than left offering an Apply that can only fail again: the
// freshness check itself, an operation the commands now refuse (validation or
// a refusal), or a target that no longer exists. A database failure is not
// one.
func proposalGoesStale(err error) bool {
	var verr *inventoryValidationError
	var cerr *maintenanceCommandError
	var ferr *fieldedError
	var inUse *inventoryInUseError
	return errors.Is(err, errAssistantProposalStale) || errors.As(err, &verr) || errors.As(err, &cerr) ||
		errors.As(err, &ferr) || errors.As(err, &inUse) ||
		errors.Is(err, errMaintenanceRuleNotFound) || errors.Is(err, errEquipmentNotFound) || errors.Is(err, errRecordNotFound)
}

// assistantProposalErrorStatus maps the proposal sentinels to the status Apply
// and Dismiss answer with.
func assistantProposalErrorStatus(err error) (int, bool) {
	// A file claimed by another filing leaves the proposal pending: not 409,
	// which the card reads as stale.
	var filing *inboxBeingFiledError
	switch {
	case errors.As(err, &filing):
		return http.StatusLocked, true
	case errors.Is(err, errAssistantProposalNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, errAssistantProposalStale),
		errors.Is(err, errAssistantProposalDismissed),
		errors.Is(err, errAssistantProposalUndone),
		errors.Is(err, errAssistantProposalNotUndoable),
		errors.Is(err, errMateMemoryChanged),
		errors.Is(err, errAssistantProposalApplied):
		return http.StatusConflict, true
	}
	return 0, false
}
