package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"
)

// The Inbox files of an applied proposal (ADR 0326). Apply writes each as
// waiting in the proposal's result, in the transaction that writes the log
// entries. They are filed here, after that transaction has committed and the
// record store's lock is released: a filing takes the content's lock and then
// that same mutex, and the Inbox store is a second connection to the file.

const (
	proposalFileWaiting     = "waiting"
	proposalFileAttached    = "attached"
	proposalFileNotAttached = "not_attached"
)

// proposalFilingMu lets one request file a proposal's files at a time, so a
// second Apply reads what the first one did instead of racing it for a claim.
var proposalFilingMu sync.Mutex

// filingDone says a file needs no further try.
func filingDone(f changeFileResult) bool {
	return f.Status == proposalFileAttached || f.Retry != nil && !*f.Retry
}

// fileProposalFiles files every file of an applied proposal that is still
// waiting or was not attached, and returns the proposal as it then stands. A
// filing that fails is recorded with its reason, never returned: the entries
// are saved.
func fileProposalFiles(inbox *inboxStore, records *documentStore, p assistantProposal) assistantProposal {
	if p.Status != assistantProposalApplied || !usesInboxFiles(p.Ops) {
		return p
	}
	proposalFilingMu.Lock()
	defer proposalFilingMu.Unlock()

	var res changeResult
	err := records.Read(lockAssistantReadFiling, func(q sqlQueryer) error {
		current, err := assistantProposalByID(q, p.ID)
		if err != nil {
			return err
		}
		p = current
		return json.Unmarshal(current.Result, &res)
	})
	if err != nil {
		log.Printf("proposals: filing %s: %v", p.ID, err)
		return p
	}
	lib := newInboxLibrary(records)
	for i, op := range res.Ops {
		for j, file := range op.Files {
			if filingDone(file) {
				continue
			}
			outcome := fileProposalFile(inbox, records, lib, op.ID, file)
			updated, err := recordFileOutcome(records, p.ID, i, j, outcome)
			if err != nil {
				// The file stays as stored, and the next Apply tries it again.
				log.Printf("proposals: record filing of %s on %s: %v", file.Filename, p.ID, err)
				continue
			}
			p = updated
		}
	}
	return p
}

// fileProposalFile moves one file from the Inbox onto its log entry and says
// how that went.
func fileProposalFile(inbox *inboxStore, records *documentStore, lib *inboxLibrary, entryID string, file changeFileResult) changeFileResult {
	out := changeFileResult{InboxID: file.InboxID, Filename: file.Filename, SHA256: file.SHA256}
	attached := func(documentID string) changeFileResult {
		out.Status, out.DocumentID = proposalFileAttached, documentID
		return out
	}
	notAttached := func(reason string, retry bool) changeFileResult {
		out.Status, out.Reason = proposalFileNotAttached, reason
		if !retry {
			out.Retry = &retry
		}
		return out
	}
	_, err := records.GetMaintenanceLogEntry(entryID)
	if errors.Is(err, errMaintenanceLogEntryNotFound) {
		return notAttached("that log entry no longer exists", false)
	}
	if err != nil {
		return notAttached(inboxFail(file.InboxID, err).Error, true)
	}
	dest := logEntryDestination(records)
	result, err := fileInboxItemAsPhoto(inbox, lib, file.InboxID, entryID, dest)
	if err == nil {
		return attached(result.DocumentID)
	}
	// Those bytes may be on the entry all the same: filed by hand since, or
	// linked and then not cleared from the Inbox.
	documentID, linkErr := dest.linked(entryID, file.SHA256)
	switch {
	case linkErr != nil:
		log.Printf("proposals: filing %s: %v", file.Filename, linkErr)
	case documentID != "":
		// Attached all the same, but the Inbox may not have been cleared.
		_, getErr := inbox.Get(file.InboxID)
		switch {
		case getErr == nil:
			out.Reason = "It is still in the Inbox, so delete it there."
		case !errors.Is(getErr, errInboxItemNotFound):
			log.Printf("proposals: filing %s: %v", file.Filename, getErr)
		}
		return attached(documentID)
	}
	if errors.Is(err, errInboxItemNotFound) {
		return notAttached("no longer in the Inbox", false)
	}
	return notAttached(inboxFail(file.InboxID, err).Error, true)
}

// recordFileOutcome stores how one filing went. An attached file is never
// changed back.
func recordFileOutcome(records *documentStore, proposalID string, op, file int, outcome changeFileResult) (assistantProposal, error) {
	var p assistantProposal
	err := records.RunTx(lockAssistantRecordFiling, func(tx *sql.Tx, _ time.Time) error {
		current, err := assistantProposalByID(tx, proposalID)
		if err != nil {
			return err
		}
		var res changeResult
		if err := json.Unmarshal(current.Result, &res); err != nil {
			return fmt.Errorf("read proposal %s result: %w", proposalID, err)
		}
		if op >= len(res.Ops) || file >= len(res.Ops[op].Files) {
			return fmt.Errorf("proposal %s has no file %d on operation %d", proposalID, file, op)
		}
		if res.Ops[op].Files[file].Status == proposalFileAttached {
			p = current
			return nil
		}
		res.Ops[op].Files[file] = outcome
		encoded, err := json.Marshal(res)
		if err != nil {
			return fmt.Errorf("encode proposal result: %w", err)
		}
		if _, err := tx.Exec(`UPDATE assistant_message_proposals SET result = ? WHERE id = ?`, string(encoded), proposalID); err != nil {
			return fmt.Errorf("record filing: %w", err)
		}
		p, err = assistantProposalByID(tx, proposalID)
		return err
	})
	return p, err
}
