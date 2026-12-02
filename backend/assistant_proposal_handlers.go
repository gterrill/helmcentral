package main

import (
	"errors"
	"net/http"

	"github.com/labstack/echo/v4"
)

// POST /api/assistant/proposals/:id/apply (ADR 0146)
//
// The operator's Apply tap on a maintenance proposal card. An hours-only
// baseline is converted at the boat's date, which the server works out.
// Answers {proposal} with the stored result; a proposal already applied
// answers the same and writes nothing; a stale or dismissed one is a 409 and
// nothing is written.
func applyAssistantProposalHandler(c echo.Context) error {
	today, err := boatToday()
	if err != nil {
		return writeBoatDayError(c, err)
	}
	// Removing the hot water heater's item takes an admin, however it is asked
	// for (ADR 0311). The proposal stays pending, so an admin can still apply it.
	if refusal := heaterProposalRefusal(c, getEnv("SETTINGS_FILE", "../settings.yaml"), globalAssistantStore, c.Param("id")); refusal != nil {
		return c.JSON(refusal.Status, map[string]string{"error": refusal.Message})
	}
	p, err := applyAssistantProposal(globalAssistantStore, globalDocumentStore, c.Param("id"), today)
	if errors.Is(err, errAlarmRulesNotReloaded) {
		// Saved, so the card gets the proposal as applied beside the reason.
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error(), "proposal": p})
	}
	if err != nil {
		return writeAssistantProposalError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"proposal": p})
}

// POST /api/assistant/proposals/:id/dismiss
func dismissAssistantProposalHandler(c echo.Context) error {
	p, err := dismissAssistantProposal(globalAssistantStore, globalDocumentStore, c.Param("id"))
	if err != nil {
		return writeAssistantProposalError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"proposal": p})
}

// POST /api/assistant/proposals/:id/undo
//
// The Undo on a card for a fact Mate kept: removes the fact and stores the
// proposal as undone, so a reload shows the same. A fact rewritten since it was
// kept, or a proposal that is not a kept fact, is a 409 and nothing is removed.
func undoAssistantProposalHandler(c echo.Context) error {
	p, err := undoAssistantProposal(globalAssistantStore, globalDocumentStore, c.Param("id"))
	if err != nil {
		return writeAssistantProposalError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"proposal": p})
}

// writeAssistantProposalError answers with the status an apply or dismiss
// failure deserves: the proposal's own 404/409, a maintenance command's
// validation or refusal, or the maintenance sentinels' usual mapping.
func writeAssistantProposalError(c echo.Context, err error) error {
	if status, ok := assistantProposalErrorStatus(err); ok {
		body := map[string]string{"error": err.Error()}
		// A 409 is three different refusals; the card must tell a dismissed
		// proposal from one that went out of date.
		switch {
		case errors.Is(err, errAssistantProposalDismissed):
			body["proposal_status"] = assistantProposalDismissed
		case errors.Is(err, errAssistantProposalApplied), errors.Is(err, errMateMemoryChanged):
			body["proposal_status"] = assistantProposalApplied
		case errors.Is(err, errAssistantProposalUndone):
			body["proposal_status"] = assistantProposalUndone
		case errors.Is(err, errAssistantProposalStale):
			body["proposal_status"] = assistantProposalStale
		}
		return c.JSON(status, body)
	}
	var verr *inventoryValidationError
	if errors.As(err, &verr) {
		return c.JSON(http.StatusBadRequest, map[string]string{"field": verr.Field, "message": err.Error(), "error": err.Error()})
	}
	var cerr *maintenanceCommandError
	if errors.As(err, &cerr) {
		return c.JSON(cerr.Status, map[string]string{"error": err.Error()})
	}
	return writeDocumentError(c, err)
}
