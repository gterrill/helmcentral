package main

import (
	"regexp"
	"slices"
	"strings"
)

// A draft must not point at a card that does not exist (ADR 0326). On a live
// trial propose_changes was refused until the run gave up, and the answer told
// the operator to tap Apply.

var (
	// cardClauseSplitRE splits a draft finely enough that "there is no card" and
	// "but it's waiting" are judged apart.
	cardClauseSplitRE = regexp.MustCompile(`[.!?,;:]+(\s|$)|\n|—|\s[–-]\s`)

	// cardClaimRE matches telling the operator to tap Apply, or that a proposal
	// or card is there for them.
	cardClaimRE = regexp.MustCompile(`(?i)\b(tap|press|click|hit)\b.{0,20}\bapply\b|` +
		`\b(proposal|card)\b.{0,40}\b(waiting|ready|pending|below|under)\b|` +
		`\b(waiting|ready)\b.{0,30}\b(under (this|my) (reply|message|answer)|for you to apply)\b`)

	// cardDeniedRE matches a clause that says the opposite.
	cardDeniedRE = regexp.MustCompile(`(?i)\b(no|not|nothing|cannot|unable)\b|n['’]t\b`)

	// cardUntilRE matches "nothing is written until you tap Apply", whose
	// "nothing" denies no card.
	cardUntilRE = regexp.MustCompile(`(?i)\b(nothing|not)\b.*\b(until|before)\b`)
)

const assistantProposalCardInstruction = "Your draft says a proposal or card is waiting, or to tap Apply, but every attempt to make a proposal this turn was refused, so no card exists with anything to apply. Either fix it and call the same tool again, or say plainly that nothing was proposed and why."

// claimsACard reports whether any clause of draft says there is a card to act on.
func claimsACard(draft string) bool {
	plain := strings.NewReplacer("*", "", "_", "").Replace(draft)
	return slices.ContainsFunc(cardClauseSplitRE.Split(plain, -1), func(clause string) bool {
		clause = cardUntilRE.ReplaceAllString(clause, "$2")
		return cardClaimRE.MatchString(clause) && !cardDeniedRE.MatchString(clause)
	})
}

// checkCardDraft is the "proposal card claim" trigger. It is silent when a
// proposal succeeded, and when none was tried: the operator may be asking about
// an earlier card.
func checkCardDraft(draft string, run mateRunRecord) (trigger, instruction string) {
	if !run.noCard() || !claimsACard(draft) {
		return "", ""
	}
	return "proposal card claim", assistantProposalCardInstruction
}
