package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// This file drives the onboard assistant's agentic tool loop against
// OpenRouter (ADR 0093): repeatedly ask the model for the next step, answer
// any tool calls it makes, and stop once it returns plain text. assistant_
// handlers.go owns the SSE framing and persistence around one call to run;
// this file has no knowledge of HTTP or the conversation store.

// A run's budget is progress, not a round count (ADR 0240). A round of tool
// calls is progress when it makes at least one call that is new this run (the
// same tool with the same arguments has not been called before) and that
// succeeds. A new proposal call (propose_changes, log_invoices) refused for a
// reason not yet seen this run is progress too: the model has learnt what to fix, and
// assistantMaxToolFailures still caps the tries. A model that keeps finding new
// things to look up may keep going, because a passage with several legs
// legitimately needs many lookups; a model that only repeats itself, or only
// fails, is stuck, and more rounds will not change that. Three limits follow,
// and all of them end in the same way: the tools are withdrawn and the model is
// asked for its answer.

// assistantMaxStalledRounds is how many rounds in a row may make no progress
// before the loop withdraws tools and forces the final answer. One round with
// nothing new is ordinary (a model double-checks a figure, or retries after a
// failure with different wording and gets the same result); two in a row means
// it has run out of new ideas. Three or more would only spend the operator's
// money repeating calls whose answers the model already holds.
const assistantMaxStalledRounds = 2

// assistantMaxToolRounds is the ceiling on tool rounds, however much progress
// each one makes. It is a safety net against a model that invents new
// arguments forever, not a target. A three-leg passage check in the field took
// eight rounds (places, route estimates, wind, tides and a web search for each
// leg, several calls to a round); 30 is about three times that, enough for a
// longer passage with a retry or two, and still bounded in OpenRouter spend.
const assistantMaxToolRounds = 30

// assistantMaxToolFailures bounds how many times one named tool may fail
// before the loop stops dispatching it for the rest of this run. Three
// strikes is not a magic number chosen for its own sake: a tool that has
// failed this many times in a row is not transiently flaky, it is down
// (Overpass unreachable, a plugin misconfigured, a provider timing out
// every call), and a model with assistantMaxToolRounds rounds to spend
// will burn the whole budget retrying it rather than answering with what
// it already has. That is exactly what happened in the incident that added
// this const: every find_places call failed because Overpass was down, the
// model retried it in 7 of 8 rounds, and the forced final round then had
// no budget left to actually answer - it returned raw tool-call markup
// instead (see assistantTextToolCallMarker below).
//
// This is deliberately NOT a masking fallback under AGENTS.md's fallback
// policy: once a tool is withheld (assistantWithheldToolResult), the
// synthesised tool result tells the model plainly that the tool is gone
// and to say so to the operator, so the upstream failure still reaches the
// answer instead of being silently retried into dead time.
const assistantMaxToolFailures = 3

// assistantMaxConcurrentToolCalls caps how many of one round's tool calls
// run at once. The system prompt asks the model to fetch both a wind
// forecast and tides for every candidate anchorage under discussion, so one
// round can carry several slow plugin fetches; running them concurrently -
// capped so a round with far more calls than the prompt actually asks for
// still can't open an unbounded number of outbound requests at once - gets
// the round back in roughly the time of its slowest call rather than their
// sum.
const assistantMaxConcurrentToolCalls = 4

// assistantMaxToolCallsPerRound bounds how many tool calls one round will
// actually dispatch (M-2 finding). assistantMaxToolRounds and
// assistantMaxToolFailures both bound how long a bad conversation can run -
// how many rounds, and how many times one named tool can be retried - but
// neither bounds how WIDE a single round can be: every one of a round's
// calls that doesn't fail outright is dispatched in full, whatever the
// count. An injected document that tells the model "a complete briefing
// needs the forecast at every one of these 200 waypoints" produces exactly
// that - 200 calls, all of which succeed, each capped at
// assistantMaxToolResultChars but still appending up to several megabytes
// of tool messages to a history that is resent in full on every remaining
// round, all billed to the operator's OpenRouter account.
//
// Comparing five candidate anchorages - find_places once for each, plus
// wind and tides for each, per the system prompt's own "for every candidate
// anchorage under discussion, fetch both" instruction - is about 15 calls
// in the busiest realistic round; 20 leaves headroom for that while still
// refusing an order-of-magnitude runaway. A call beyond the cap is refused
// explicitly (assistantExcessToolCallResult), the same pattern
// assistantWithheldToolResult already uses for a call withheld after
// repeated failure, so the model is told why it got fewer results rather
// than silently served a truncated round.
const assistantMaxToolCallsPerRound = 20

// assistantToolAbandonGrace is how long a round whose tool phase has ended
// waits for tools that honour the context to return before it stops waiting.
// A var so a test can shorten it.
var assistantToolAbandonGrace = 200 * time.Millisecond

// assistantNotRunPrefix starts the error of every call that was refused or
// withheld rather than run. Every such error is built from it, and the run's
// lookup count tells them apart by it, so rewording one cannot drift from the
// other.
const assistantNotRunPrefix = "not run:"

// assistantRoundFullError is the error recorded on a call refused for the
// per-round call cap.
const assistantRoundFullError = assistantNotRunPrefix + " round already at the call limit"

// assistantToolWithheldError is the error recorded on a call to a tool that is
// withheld after repeated failures.
const assistantToolWithheldError = assistantNotRunPrefix + " tool withheld after repeated failures"

// assistantToolCutError is the error recorded on a call that was still running
// when the tool phase's time ran out. It did run, so the run's lookup count
// includes it; it carries no assistantNotRunPrefix.
const assistantToolCutError = "cut off: the tool phase ran out of time"

// assistantLookupStoppedText is what a lookup still running when the operator
// pressed Stop says on the stream. Stop is not the tool phase's time limit, so
// it is an error, not a cut.
const assistantLookupStoppedText = "stopped"

// How a call ended, as the browser is told on the stream (lookup_done) and in a
// saved run (the call's outcome). A call that was never run is "withheld" or
// "round_full" and gets no lookup_done, so those two reach the stream on the
// lookup event's skipped field, with the same words.
const (
	assistantOutcomeDone      = "done"
	assistantOutcomeFailed    = "failed"
	assistantOutcomeCut       = "cut"
	assistantOutcomeStopped   = "stopped"
	assistantOutcomeWithheld  = "withheld"
	assistantOutcomeRoundFull = "round_full"
)

// assistantCallOutcome sorts the error a call was recorded with into how it
// ended. A cut or stopped call is always recorded with its exact sentinel text,
// so a tool's own error that happens to end in "context deadline exceeded" (its
// HTTP client timing out) is a failure with that cause.
func assistantCallOutcome(errText string) string {
	switch {
	case errText == "":
		return assistantOutcomeDone
	case errText == assistantToolCutError:
		return assistantOutcomeCut
	case errText == assistantLookupStoppedText:
		return assistantOutcomeStopped
	case errText == assistantToolWithheldError:
		return assistantOutcomeWithheld
	case strings.HasPrefix(errText, assistantNotRunPrefix):
		return assistantOutcomeRoundFull
	default:
		return assistantOutcomeFailed
	}
}

// assistantCallReason is why a failed call failed, without the tool's name the
// error starts with. Every other outcome says enough in itself and has none.
func assistantCallReason(name, outcome, errText string) string {
	if outcome != assistantOutcomeFailed {
		return ""
	}
	return strings.TrimPrefix(errText, name+": ")
}

// assistantStoredCallOutcome is the outcome of a call read back from a saved
// run. A call saved since outcomes were stored carries its own. A call saved
// before then has none and holds the tool's own context error: the time limit
// cut it, or the operator stopped it.
func assistantStoredCallOutcome(stored, errText string) string {
	if stored != "" {
		return stored
	}
	switch {
	case strings.HasSuffix(errText, context.DeadlineExceeded.Error()):
		return assistantOutcomeCut
	case strings.HasSuffix(errText, context.Canceled.Error()):
		return assistantOutcomeStopped
	}
	return assistantCallOutcome(errText)
}

// assistantToolPhaseTimeout bounds the tool phase of one reply: when it passes,
// no tool round starts and one in flight is abandoned (ADR 0240). A var so a
// test can shorten it.
var assistantToolPhaseTimeout = 10 * time.Minute

// assistantFinalReserve is the time the final answer always gets, however
// much of the tool phase was used, and the extra time an answer already
// streaming at the tool deadline gets to finish (ADR 0240). A var so a test
// can shorten it.
var assistantFinalReserve = 2 * time.Minute

// assistantRunCeiling is the longest a run can last: the tool phase, then a
// reserve for a round that was already writing text when it ended, then the
// forced final answer's own reserve. Cancelling ends it at once.
func assistantRunCeiling() time.Duration {
	return assistantRunnerOptions{}.budget().ceiling()
}

// assistantReply is what one call to assistantRunner.run produces: the
// final answer text, plus the accounting assistant_handlers.go persists
// alongside it. Tokens and cost are summed across every completion the loop
// made, not just the last one, since a multi-round answer costs more than
// its final message alone.
type assistantReply struct {
	Content          string
	Model            string
	PromptTokens     int
	CompletionTokens int
	CostUSD          float64
	// CachedTokens and CacheWriteTokens are the parts of PromptTokens read
	// from and written to the provider's prompt cache, summed like the rest.
	CachedTokens     int
	CacheWriteTokens int
	ToolRounds       int
	// Proposals are the change proposals (ADR 0146, ADR 0158) Mate's
	// propose_changes calls produced during this run, in call
	// order. The handler saves them with the assistant message in one
	// transaction, so a run that fails or is cancelled saves none.
	Proposals []assistantProposal
	// FormDrafts are the filled-in forms (ADR 0165) fill_form made during
	// this run, in call order. Saved with the assistant message like Proposals.
	FormDrafts []assistantFormDraft
	// Cards are the cards (ADR 0191) tools built from their results during
	// this run, in call order. Saved with the assistant message like Proposals.
	Cards []mateCard
}

// assistantToolFailures counts, per tool name, how many times a tool call
// has failed across one whole call to run - not per round. It is created
// once in run and threaded into every round's runToolRound so a tool that
// fails once every round for assistantMaxToolFailures rounds is treated
// exactly like one that fails assistantMaxToolFailures times in a single
// round: both mean "this tool is down for the rest of this answer" (see
// assistantMaxToolFailures). It carries its own mutex rather than reusing
// runToolRound's local mu - that one only serialises r.emit and firstErr
// within a single round's goroutines and is recreated fresh on every call,
// so it cannot hold state that has to survive from one round to the next.
type assistantToolFailures struct {
	mu     sync.Mutex
	counts map[string]int
}

// record increments name's failure count and returns the new total. Called
// once per failed tool execution; a withheld call (see exhausted) never
// reaches this, so declining to dispatch a call never inflates the count
// past what has actually failed.
func (f *assistantToolFailures) record(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.counts[name]++
	return f.counts[name]
}

// exhausted reports whether name has already failed assistantMaxToolFailures
// times this run, i.e. whether runToolRound should withhold it rather than
// dispatch it again.
func (f *assistantToolFailures) exhausted(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.counts[name] >= assistantMaxToolFailures
}

// assistantWithheldToolResult builds the tool-role message content
// runToolRound sends back for a call it declines to dispatch because name
// has already failed assistantMaxToolFailures times this run. It is built
// with json.Marshal into the same {"error": "..."} shape a real failure
// produces a little further down in runToolRound, so the model sees one
// consistent envelope either way - but the message text is deliberately
// different from a normal failure: it tells the model outright that the
// tool is finished for this answer and what to do about it, rather than
// leaving it to guess whether retrying might work this time. That is what
// makes this fail-fast rather than a masking fallback (AGENTS.md's
// fallback policy) - the model is told plainly, so the failure reaches the
// operator in the answer instead of being quietly retried away.
func assistantWithheldToolResult(name string) (string, error) {
	msg := fmt.Sprintf(
		"%s has failed %d times and is unavailable for the rest of this answer. Do not call it again. Answer using what you already have and tell the operator %s was unavailable.",
		name, assistantMaxToolFailures, name,
	)
	body, err := json.Marshal(map[string]string{"error": msg})
	if err != nil {
		return "", fmt.Errorf("marshal withheld tool result for %q: %w", name, err)
	}
	return string(body), nil
}

// assistantExcessToolCallResult builds the tool-role message content
// runToolRound sends back for a call beyond assistantMaxToolCallsPerRound
// (M-2 finding) - the same {"error": "..."} envelope
// assistantWithheldToolResult already uses for a call withheld after
// repeated failure, so the model sees one consistent shape either way, but
// worded for a different reason: this call didn't fail and isn't broken,
// the round just asked for more than the per-round limit allows. Telling
// the model plainly, rather than just dropping the call and letting it
// infer a shorter results list on its own, is what keeps this fail-fast
// rather than a masking fallback (AGENTS.md's fallback policy).
func assistantExcessToolCallResult(name string) (string, error) {
	msg := fmt.Sprintf(
		"This round asked for more than %d tool calls; %s was not run because the per-round limit was already reached. Continue with the results already returned this round, and narrow or split the remaining work across follow-up turns rather than requesting it all at once.",
		assistantMaxToolCallsPerRound, name,
	)
	body, err := json.Marshal(map[string]string{"error": msg})
	if err != nil {
		return "", fmt.Errorf("marshal excess tool-call result for %q: %w", name, err)
	}
	return string(body), nil
}

// assistantForcedFinalInstruction is appended to systemLive, with a blank
// line separating it from the prompt's own content, when run rebuilds the
// system message for the forced final round (see run's own use of it,
// alongside assistantSystemMessage). Rebuilding through assistantSystemMessage
// itself - rather than a second function that knows the stable/live
// content-blocks layout - means that layout is defined in exactly one
// place regardless of which round is asking for it.
//
// An incident on v0.32.0 (google/gemini-3.8-flash) ran all
// assistantMaxToolRounds rounds diagnosing a stale-telemetry question with
// entirely sensible tool calls, then on the forced final round returned
// structured tool_calls again anyway, tripping the "forcedFinal but still
// got tool calls" error below with no answer at all - even though the
// model plainly had everything it needed from the rounds already run.
// tool_choice "none" alone was not a strong enough signal that this round
// was different from every other one, so this instruction was added
// alongside it as a second signal.
//
// A later incident (conversation a83e4282, model routed by openrouter/auto)
// hit the identical failure with both of those already in place: tool_choice
// "none" and this instruction are still only requests, and a model or
// provider behind an auto-router can ignore either one. run no longer treats
// either as sufficient on its own - the forced round's request omits Tools
// and ToolChoice entirely (see run's own doc comment and its use of
// forcedFinal below), which is not a stronger request but one no provider
// can answer with a tool call at all, because there is no tool definition
// left to call. A request with no tools also carries none of this run's own
// tool-call/tool-role messages (some providers reject an assistant message
// with tool_calls, or a tool-role message, on a request that offers no
// tools), so this same live suffix now also carries
// assistantForcedFinalToolLogText's plain-text rendering of whatever the
// earlier rounds already found - see run's toolLog - or the forced round
// would be answering with no memory of them at all.
//
// It is worded for the model, not the operator, but written on the
// assumption it may end up quoted back verbatim anyway, so it avoids
// internal jargon ("tool", "budget", "round") that would read strangely in
// an answer, and it asks explicitly for what it could not check to be
// named plainly rather than glossed over.
//
// It goes into the system message rather than a new trailing message for
// one reason that still holds (a second - this round's messages otherwise
// ending on a tool-role result, which some providers reject a "user"
// message right after - no longer applies, now that this round's own
// tool-call/tool-role messages are dropped from the request instead of left
// in place): a message shaped like a new user turn reads to the model as
// the operator speaking, which is not who is asking for a wrap-up. The
// system message is also simply where the tool log above already has to
// live, for the same reason.
const assistantForcedFinalInstruction = "There is no more time to check anything further before you reply. Give your best answer now, in plain prose, using only what you have already found. If there is something you were not able to check, say so plainly in the answer."

// assistantForcedFinalNoCardText is added to that when every attempt at a
// proposal was refused (ADR 0326).
const assistantForcedFinalNoCardText = "Every attempt to make a proposal was refused, so there is no card with an Apply button: don't mention Apply, say what was not logged and why."

// assistantForcedFinalToolLogEntry records one tool call this run already
// made and the result it got back, kept so the forced final round (see run)
// can replay it as plain text once its own tool-call/tool-role messages are
// dropped from the request.
type assistantForcedFinalToolLogEntry struct {
	Name   string
	Args   string
	Result string
}

// assistantForcedFinalCauseText says, for the model, why the lookups stopped.
func assistantForcedFinalCauseText(forced string) string {
	switch forced {
	case assistantStopStalled:
		return "before further lookups stopped turning up anything new"
	case assistantStopRoundCeiling:
		return "before reaching the limit on lookups"
	}
	return "before the time for lookups ran out"
}

// assistantForcedFinalToolLogText renders log as a "what you already looked
// up" section for the forced final round's system message, appended after
// assistantForcedFinalInstruction in the same live suffix - see that
// const's own doc comment for why the forced round needs this at all.
// Returns "" for an empty log (the forced round was somehow reached with no
// completed tool call - not the ordinary way to get here, but not this
// function's job to rule out) so run can skip the extra blank line entirely
// rather than appending a section with nothing in it.
func assistantForcedFinalToolLogText(log []assistantForcedFinalToolLogEntry, forced string) string {
	if len(log) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("What you already looked up this turn, " + assistantForcedFinalCauseText(forced) + ":")
	for _, entry := range log {
		fmt.Fprintf(&b, "\n- %s(%s) -> %s", entry.Name, entry.Args, entry.Result)
	}
	return b.String()
}

// mateEvent is one event on Mate's browser stream. The set is closed: only
// the types below implement it, and the frontend decodes exactly these
// (frontend/src/lib/mate-events.ts). testdata/mate_events holds the bytes
// each one puts on the wire, shared by both sides' tests (ADR 0189, ADR 0305).
type mateEvent interface {
	mateEventName() string
}

// mateDeltaEvent is one fragment of the answer as it streams in. Only text
// taken for the answer is ever a delta (see assistantRoundCapture).
type mateDeltaEvent struct {
	Text string `json:"text"`
}

// mateRoundEvent opens one round: one completion the model is asked for. Final
// is true on the round that has the tools withdrawn to get an answer. AtMs is
// milliseconds from the run's start, as on every event that carries it.
type mateRoundEvent struct {
	Round int   `json:"round"`
	AtMs  int64 `json:"at_ms"`
	Final bool  `json:"final"`
}

// mateReasoningEvent is a fragment of the reasoning the model chose to show.
// Reasoning arrives coalesced (assistantRoundCapture), so one event carries
// the fragments of about a tenth of a second.
type mateReasoningEvent struct {
	Round int    `json:"round"`
	Text  string `json:"text"`
}

// mateChatterEvent is a fragment of the text a round wrote alongside its tool
// calls: thinking aloud, never the answer. Coalesced like reasoning.
type mateChatterEvent struct {
	Round int    `json:"round"`
	Text  string `json:"text"`
}

// What a lookup event says about a call that was not run.
const (
	mateSkippedWithheld  = "withheld"
	mateSkippedRoundFull = "round_full"
)

// mateLookupEvent says a tool call is starting. Text is the operator's wording
// of it (describeAssistantToolCall), never the tool's name; Subject is what it
// looked at, for a line that lists several. Skipped is "" for a call that runs,
// and names why for one that was refused or withheld (the same words as a
// lookup_done outcome); such a call gets no lookup_done. Seq is the call's place
// in its round.
type mateLookupEvent struct {
	Round   int    `json:"round"`
	Seq     int    `json:"seq"`
	AtMs    int64  `json:"at_ms"`
	Text    string `json:"text"`
	Subject string `json:"subject"`
	Skipped string `json:"skipped"`
}

// mateLookupDoneEvent says a lookup finished. Outcome is how it ended (done,
// failed, cut, stopped); Reason is the bare one-line cause of a failure and is
// empty otherwise. Cut means the lookup was abandoned at the tool phase's time
// limit: it did not fail, it was not let finish.
type mateLookupDoneEvent struct {
	Round   int    `json:"round"`
	Seq     int    `json:"seq"`
	AtMs    int64  `json:"at_ms"`
	Outcome string `json:"outcome"`
	Reason  string `json:"reason"`
}

// mateAnswerStartEvent says a round's text has been taken for the answer: the
// deltas that follow are it. AtMs is when the answer began.
type mateAnswerStartEvent struct {
	Round int   `json:"round"`
	AtMs  int64 `json:"at_ms"`
}

// Why text taken for the answer was taken back. "lookups": the round went on to
// ask for tools. "cut_off": the tool phase ended while the round was writing.
// "failed": the round's completion failed or its text could not be used.
const (
	mateWithdrawnLookups = "lookups"
	mateWithdrawnCutOff  = "cut_off"
	mateWithdrawnFailed  = "failed"
)

// mateAnswerWithdrawnEvent says the text already shown as the answer was not
// it after all, and is the round's chatter instead.
type mateAnswerWithdrawnEvent struct {
	Round  int    `json:"round"`
	AtMs   int64  `json:"at_ms"`
	Reason string `json:"reason"`
}

// mateDraftSentBackEvent says the draft failed Helmcentral's own check and the
// model was asked to look again. Draft is the whole of it, including the bytes
// the stream was still holding back; the browser takes it out of the answer.
type mateDraftSentBackEvent struct {
	Round    int      `json:"round"`
	AtMs     int64    `json:"at_ms"`
	Triggers []string `json:"triggers"`
	Draft    string   `json:"draft"`
}

// mateRoundEndEvent closes a round. Reasoning is what the model gave of it:
// "text", "private", "none", or "" when the round never reached the model's
// output (its request failed first). ReasoningBytes is the size of all the
// reasoning text the model gave, which is more than the reasoning events carry
// when the round ran past assistantReasoningMaxBytes.
type mateRoundEndEvent struct {
	Round            int     `json:"round"`
	AtMs             int64   `json:"at_ms"`
	Reasoning        string  `json:"reasoning"`
	ReasoningBytes   int     `json:"reasoning_bytes"`
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	CachedTokens     int     `json:"cached_tokens"`
	CostUSD          float64 `json:"cost_usd"`
}

// mateClockEvent tells a subscriber how far into the run the server is, so the
// browser can place every at_ms on its own clock. It is written at the start of
// each subscription and never kept in the run's log.
type mateClockEvent struct {
	AtMs int64 `json:"at_ms"`
}

// mateRunRef is the stored trace of the run that produced a reply.
type mateRunRef struct {
	ID        string `json:"id"`
	ThoughtMs *int64 `json:"thought_ms"`
	Lookups   int    `json:"lookups"`
}

// mateMessageEvent is the stored reply and its conversation, sent once when
// the run succeeds. Conversation is declared first to keep the key order the
// wire has always had. Run is absent when the run's trace could not be kept.
type mateMessageEvent struct {
	Conversation assistantConversation `json:"conversation"`
	Message      assistantMessage      `json:"message"`
	Run          *mateRunRef           `json:"run,omitempty"`
}

// mateErrorEvent ends a run that failed or was stopped. RunID names the stored
// trace, and is absent when none was kept.
type mateErrorEvent struct {
	Error string `json:"error"`
	RunID string `json:"run_id,omitempty"`
}

// mateErrorFor builds the error event for a run whose trace is ref (nil when
// none was kept).
func mateErrorFor(message string, ref *mateRunRef) mateErrorEvent {
	ev := mateErrorEvent{Error: message}
	if ref != nil {
		ev.RunID = ref.ID
	}
	return ev
}

func (mateDeltaEvent) mateEventName() string   { return "delta" }
func (mateMessageEvent) mateEventName() string { return "message" }
func (mateErrorEvent) mateEventName() string   { return "error" }

func (mateRoundEvent) mateEventName() string           { return "round" }
func (mateReasoningEvent) mateEventName() string       { return "reasoning" }
func (mateChatterEvent) mateEventName() string         { return "chatter" }
func (mateLookupEvent) mateEventName() string          { return "lookup" }
func (mateLookupDoneEvent) mateEventName() string      { return "lookup_done" }
func (mateAnswerStartEvent) mateEventName() string     { return "answer_start" }
func (mateAnswerWithdrawnEvent) mateEventName() string { return "answer_withdrawn" }
func (mateDraftSentBackEvent) mateEventName() string   { return "draft_sent_back" }
func (mateRoundEndEvent) mateEventName() string        { return "round_end" }
func (mateClockEvent) mateEventName() string           { return "clock" }

// assistantEmitter pushes one progress event to the SSE stream a caller is
// writing (assistant_handlers.go). The runner emits the round, reasoning,
// chatter, lookup and answer events; "message" and "error" are the handler's
// own, sent once run has returned.
type assistantEmitter func(mateEvent)

// sender is how the runner puts an event on the stream: the emitter, or nothing
// that sends nothing for an unattended run, which nobody is watching.
func (r *assistantRunner) sender() assistantEmitter {
	if r.options.Unattended || r.emit == nil {
		return func(mateEvent) {}
	}
	return r.emit
}

// assistantToolExecutor is the minimal seam the loop needs from its tool
// dependencies. assistantToolDeps (assistant_tools.go) satisfies it in
// production; tests substitute a map-backed fake so the loop can be
// exercised with no live SignalK, Overpass, or weather/tide provider.
type assistantToolExecutor interface {
	// definitions is the tool list offered to the model, computed from the
	// same dependencies that execute the calls.
	definitions() []openRouterTool
	// execute returns the tool's result and anything it can say about how it
	// ran (assistantToolOutcome; zero for a tool with nothing to report).
	execute(ctx context.Context, name string, args json.RawMessage) (string, assistantToolOutcome, error)
}

// assistantUsageReporter is implemented by a tool executor whose tools make
// OpenRouter calls of their own; drainUsage returns the usage accrued since
// the last call.
type assistantUsageReporter interface {
	drainUsage() openRouterUsage
}

// assistantCardSource is implemented by a tool executor whose tools build a
// card out of band (see assistantCardSink); takeCards returns the card the
// call that produced result left behind, if any.
type assistantCardSource interface {
	takeCards(result string) []mateCard
}

// assistantDraftChecker is implemented by a tool executor that can judge a
// final answer against the tool calls made this run (every round so far). A
// non-empty list of triggers sends the draft back once, with instruction as a
// user turn labelled as Helmcentral's own check; an empty list accepts it. Each
// entry names one trigger and is never "" (checkDraftTriggers appends only
// named triggers), so the runner counts entries and does not inspect them.
type assistantDraftChecker interface {
	checkDraftTriggers(draft string, run mateRunRecord) (triggers []string, instruction string)
}

// assistantRunner drives one assistant reply's agentic tool loop.
type assistantRunner struct {
	doer    openRouterDoer
	apiKey  string
	model   string
	options assistantRunnerOptions
	tools   assistantToolExecutor
	emit    assistantEmitter
}

// assistantTextToolCallMarkers lists the substrings that mark a message's
// content as one specific model family's own text tool-call dialect rather
// than a real answer - see assistantTextToolCallMarker for how these are
// used. One entry per known text tool-call dialect, with a comment naming
// the model family each belongs to.
var assistantTextToolCallMarkers = []string{
	"<｜DSML｜",              // DeepSeek - the dialect behind the incident assistantMaxToolFailures responds to; the full-width pipe characters (U+FF5C) are part of the literal, not a typo
	"<｜tool▁calls▁begin｜>", // DeepSeek's older tool-call dialect
	"<function_calls>",     // Anthropic-style XML
	"<invoke name=\"",      // Anthropic-style XML
	"<tool_call>",          // Qwen / Hermes / ChatML
	"<|python_tag|>",       // Llama
}

// assistantTextToolCallMarker scans content for any marker in
// assistantTextToolCallMarkers and returns the first one found. It exists
// because a model can fall back to emitting a tool call in its own text
// markup instead of the structured tool_calls field OpenRouter normally
// decodes - most commonly once tools are withdrawn with tool_choice "none"
// on the forced final round, though nothing here assumes that; a model can
// do this on any round. When that happens,
// resp.Choices[0].Message.ToolCalls is empty (there is nothing to run) and
// Content holds raw, model-internal syntax instead of prose - see run's use
// of this function for what happens next.
//
// This is a plain substring scan, so on its own it false-positives on a
// legitimate answer that happens to quote one of these markers verbatim.
// That used to be a vanishingly unlikely trade (the comment here once said
// so outright), but ADR 0106 made it a real one: read_document and
// search_documents now put arbitrary uploaded document text in front of
// the model, and an operator asking what a document about LLM tooling says
// can get a marker like "<tool_call>" quoted straight back at them (M-3
// finding). This function stays a pure substring probe regardless -
// assistantRoundCapture.advance needs to react to a marker's mere presence, live, before
// enough of the round has arrived to judge anything more (the streaming
// hold-back window, assistantSafeStreamLen, has to err toward caution) -
// but the decision that actually rejects a reply as a broken tool call
// no longer trusts this function alone; see assistantTextToolCallMarkerIsGenuine.
func assistantTextToolCallMarker(content string) (string, bool) {
	for _, marker := range assistantTextToolCallMarkers {
		if strings.Contains(content, marker) {
			return marker, true
		}
	}
	return "", false
}

// assistantTextToolCallMarkerIsGenuine reports whether content's marker
// (assistantTextToolCallMarker) looks like a model that has actually
// fallen back to emitting a tool call in its own text dialect, rather than
// a model legitimately quoting that dialect's syntax back to the operator
// (M-3 finding). run uses this, not assistantTextToolCallMarker alone, to
// decide whether to reject a reply outright.
//
// The signal is markdown code-span/fence detection
// (assistantMarkerIsQuoted): every real fallback this package has ever
// captured (the DeepSeek DSML and Qwen ChatML fixtures in
// TestAssistantRunner_TextToolCallMarkupInFinalResponseErrorsInsteadOfReturningReply,
// ...OnForcedFinalRoundStillErrors, and the split-chunk fixture in
// TestAssistantRunner_MarkerSplitAcrossChunksNeverLeaksIntoDeltas) emits the
// marker raw, with no backticks anywhere near it - a model that has decided
// to "call a tool" this way is not presenting the syntax, it is attempting
// to use it. A model quoting the same syntax back to an operator (answering
// "what does this PDF say about tool calling") overwhelmingly wraps it in a
// code span or fence instead, the same way every model is trained to
// present literal syntax in ordinary prose.
//
// This is a heuristic, not a proof, and it is not the only signal that
// could work (position in the output and whether the surrounding text
// actually parses as a call are others) - it was chosen because it is cheap,
// requires no per-dialect parsing, and directly targets the one failure mode
// this codebase has actually seen: quoting inside an explanatory answer. A
// residual false positive is still possible (an unquoted, unfenced quote at
// the very start of an answer) - see the error message run builds when this
// returns true, which says so rather than only blaming the model.
func assistantTextToolCallMarkerIsGenuine(content string) (string, bool) {
	marker, found := assistantTextToolCallMarker(content)
	if !found {
		return "", false
	}
	if assistantMarkerIsQuoted(content, strings.Index(content, marker)) {
		return "", false
	}
	return marker, true
}

// assistantMarkerIsQuoted reports whether the byte offset idx in content
// sits inside a markdown fenced code block (triple backticks, may span
// lines) or an inline code span (single backticks, same line only) - see
// assistantTextToolCallMarkerIsGenuine. idx < 0 (no marker found) is never
// "quoted".
func assistantMarkerIsQuoted(content string, idx int) bool {
	if idx < 0 {
		return false
	}

	// Triple-backtick fence: count fence markers strictly before idx: an
	// odd count means idx falls between an opening and (eventually) a
	// closing fence.
	fenced := false
	pos := 0
	for {
		next := strings.Index(content[pos:], "```")
		if next == -1 || pos+next >= idx {
			break
		}
		fenced = !fenced
		pos += next + 3
	}
	if fenced {
		return true
	}

	// Inline code span: a backtick earlier on the same line, and another
	// later on the same line - a code span never crosses a newline in
	// markdown, so the search is bounded to idx's own line.
	lineStart := strings.LastIndexByte(content[:idx], '\n') + 1
	lineEnd := len(content)
	if rel := strings.IndexByte(content[idx:], '\n'); rel >= 0 {
		lineEnd = idx + rel
	}
	before := strings.LastIndexByte(content[lineStart:idx], '`')
	after := strings.IndexByte(content[idx:lineEnd], '`')
	return before >= 0 && after >= 0
}

// assistantTextToolCallMarkerMaxLen is the byte length of the longest
// marker in assistantTextToolCallMarkers. assistantRoundCapture.advance uses it
// to size the streaming hold-back window (assistantSafeStreamLen below): as long as
// a round's whole accumulated-so-far text has been scanned for a marker and
// none was found, withholding its trailing assistantTextToolCallMarkerMaxLen-1
// bytes at every point guarantees no marker can ever be revealed one
// streamed fragment at a time, however it is split across chunk boundaries
// - see assistantSafeStreamLen's doc comment for the proof.
var assistantTextToolCallMarkerMaxLen = func() int {
	max := 0
	for _, marker := range assistantTextToolCallMarkers {
		if len(marker) > max {
			max = len(marker)
		}
	}
	return max
}()

// assistantSafeStreamLen returns how many leading bytes of text are
// provably free of any assistantTextToolCallMarkers marker, given that text
// in its entirety has already been scanned (by the caller) and found
// marker-free.
//
// The proof: let L = len(text) and let maxLen =
// assistantTextToolCallMarkerMaxLen. This returns safeLen = L - (maxLen-1),
// clamped to [0, L] and then backed off to the nearest rune boundary so a
// caller never slices a multi-byte UTF-8 rune in half. For any position p <
// safeLen (pre-clamping), p+maxLen <= L, so a marker of any length up to
// maxLen starting at p would have to be entirely contained within text -
// and since text has already been scanned in full and found clean, no such
// marker exists. Therefore text[:safeLen] cannot contain the start of any
// marker, complete or not, and is safe to emit; only the trailing
// maxLen-1 bytes might be an in-progress marker still waiting on more
// input, so those stay held back until either more text arrives (pushing
// safeLen forward) or the round ends (run's flush-the-tail step, once the
// final content is known clean).
func assistantSafeStreamLen(text string) int {
	safeLen := len(text) - (assistantTextToolCallMarkerMaxLen - 1)
	if safeLen < 0 {
		safeLen = 0
	}
	if safeLen > len(text) {
		safeLen = len(text)
	}
	for safeLen > 0 && safeLen < len(text) && !utf8.RuneStart(text[safeLen]) {
		safeLen--
	}
	return safeLen
}

func autoRouterPluginForModel(model string, opts assistantRunnerOptions) *openRouterPlugin {
	trimmed := strings.TrimSpace(strings.ToLower(model))
	pluginID := ""
	switch trimmed {
	case "openrouter/auto":
		pluginID = "auto-router"
	case "openrouter/auto-beta":
		pluginID = "auto-beta-router"
	default:
		return nil
	}
	if len(opts.AllowedModels) == 0 && len(opts.ExcludedModels) == 0 && strings.TrimSpace(opts.CostTier) == "" {
		return nil
	}
	return &openRouterPlugin{
		ID:             pluginID,
		AllowedModels:  opts.AllowedModels,
		ExcludedModels: opts.ExcludedModels,
		CostTier:       strings.TrimSpace(opts.CostTier),
	}
}

// assistantModelIsAnthropic reports whether model is one of OpenRouter's
// Anthropic-hosted ids ("anthropic/..."), the only family assistantSystemMessage
// builds a cache_control breakpoint for - see its own doc comment for why.
func assistantModelIsAnthropic(model string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(model)), "anthropic/")
}

// assistantAnthropicCacheControl is the ephemeral prompt-caching breakpoint
// marker assistantSystemMessage puts on the stable prefix's content block
// for an Anthropic model. A shared pointer value (every call gets the same
// one) since it never varies - always {"type":"ephemeral"}.
var assistantAnthropicCacheControl = &openRouterCacheControl{Type: "ephemeral"}

// assistantSystemMessage builds the run's system message from the stable
// prefix and live suffix assistant_prompt.go's assistantSystemPromptParts
// produces. For every model except an Anthropic one, this is exactly what
// it always was: Content is the two parts joined back into one plain
// string, byte-for-byte what buildAssistantSystemPrompt returns.
//
// For an Anthropic model, Content becomes two content blocks instead, with
// the cache_control breakpoint on the first (openRouterContentBlock,
// openrouter_client.go): OpenRouter's provider-side cache for Anthropic
// models only ever matches from the very start of the prompt, so this is
// what actually lets a later turn in the same conversation reuse the
// stable part rather than reprocessing (and repaying for) the whole prompt
// every time. Other providers behind OpenRouter are not known to
// understand this content-array shape, which is why it is scoped to
// Anthropic ids only rather than sent unconditionally.
func assistantSystemMessage(model, systemStable, systemLive string) openRouterMessage {
	if !assistantModelIsAnthropic(model) {
		return openRouterMessage{Role: "system", Content: openRouterContent(systemStable + systemLive)}
	}
	msg := openRouterMessage{Role: "system"}
	msg.contentBlocks = []openRouterContentBlock{
		{Type: "text", Text: systemStable, CacheControl: assistantAnthropicCacheControl},
		{Type: "text", Text: systemLive},
	}
	return msg
}

// run asks the model for a reply, answers any tool calls it makes, and
// repeats until the model returns plain text or the budget (see
// assistantMaxStalledRounds, assistantMaxToolRounds and
// assistantToolPhaseTimeout) is used up, at which point Tools and ToolChoice are both left unset entirely
// to force a final answer with no tool machinery on the wire at all - an
// earlier version of this loop set tool_choice "none" while leaving Tools
// populated, which some models/providers still answered with a tool call
// anyway (see assistantForcedFinalInstruction's own doc comment for the two
// incidents this responds to). The system message on that request
// is also rebuilt with assistantForcedFinalInstruction appended to its live
// suffix (see that const's own doc comment). A model that still calls a
// tool on that forced round is a bug in the model's behaviour Helmcentral
// cannot paper over, so that surfaces as an error rather than a fabricated
// reply (AGENTS.md's fallback policy). The same is true of a model that
// swaps the structured tool_calls field for its own text tool-call markup
// instead of a real answer (see
// assistantTextToolCallMarker) - accepting that text as the reply would
// show the operator raw model-internal syntax instead of an error, so it is
// checked and rejected on every round, not only the forced one, since a
// model doing this mid-run is just as broken. A tool that keeps failing is
// handled separately and earlier: assistantMaxToolFailures withholds it
// from further dispatch (see runToolRound) well before the run budget
// above is exhausted. Every completion is independently timed out
// (openRouterCompletionTimeout). The tool phase is bounded by
// assistantToolPhaseTimeout and the forced final answer starts its own clock
// of assistantFinalReserve, so the whole call is bounded by
// assistantRunCeiling; cancelling ctx ends it at once.
//
// Each round's output streams live to the operator through the round's
// assistantRoundCapture, whose hooks openRouterChatCompletion calls once per
// fragment as OpenRouter sends it (the follow-up ADR 0093 §5 recorded as out
// of scope for v1). The hooks run synchronously inside that call, never from a
// goroutine, so the capture emits with no locking of its own; runToolRound's
// own goroutines, which do need their emits serialised through their local mu,
// only start after the round's completion has returned.
//
// A round's text is never forwarded blindly, for two reasons layered on top of
// each other. First (ADR 0093 §2's "text alongside tool calls is thinking
// aloud, not the answer", as ADR 0305 now keeps it): text is held briefly, and
// is chatter if a tool call begins, the answer if it does not; the rare
// opening that was promoted to the answer and then ended in tools is taken
// back with an answer_withdrawn event. Second (ADR 0103's text-tool-call-markup
// rejection): a model can emit its tool call as raw text markup instead of a
// real answer, and that markup must never be shown, in any lane.
// assistantSafeStreamLen's hold-back window means a marker can never be
// forwarded one streamed fragment at a time regardless of where OpenRouter
// happens to split it across chunks - see that function's own doc comment for
// the proof - and once assistantTextToolCallMarker finds a marker in the
// round's accumulated text, nothing more of it is forwarded.
// assistantCostMeter keeps what a run has been charged so far, so a caller can
// read it even when the run fails and returns no reply. A watch review (ADR
// 0227) needs it to show what the review cost. A request that failed after OpenRouter
// had started a generation is remembered by its id (addPending) and priced at
// the end with resolve; a failure that leaves no id to look up marks the cost
// unknown.
type assistantCostMeter struct {
	mu      sync.Mutex
	usd     float64
	unknown bool
	pending []string
}

type assistantCostMeterKey struct{}

func withAssistantCostMeter(ctx context.Context, m *assistantCostMeter) context.Context {
	return context.WithValue(ctx, assistantCostMeterKey{}, m)
}

func (m *assistantCostMeter) add(usd float64) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.usd += usd
	m.mu.Unlock()
}

func (m *assistantCostMeter) markUnknown() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.unknown = true
	m.mu.Unlock()
}

// addPending remembers a generation whose cost is read back later.
func (m *assistantCostMeter) addPending(id string) {
	if m == nil || id == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.pending {
		if p == id {
			return
		}
	}
	m.pending = append(m.pending, id)
}

func (m *assistantCostMeter) pendingIDs() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.pending...)
}

// note files a failed request under what it cost: nothing, a generation to look
// up, or unknown.
func (m *assistantCostMeter) note(err error) {
	switch charge, id := openRouterFailureCharge(err); charge {
	case chargeLookup:
		m.addPending(id)
	case chargeUnknown:
		m.markUnknown()
	}
}

func (m *assistantCostMeter) snapshot() (usd float64, known bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.usd, !m.unknown
}

// generationCostLookupDelays are the waits before each retry of a generation's
// cost, about a minute in all, since OpenRouter can lag behind the response.
var generationCostLookupDelays = []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second, 20 * time.Second, 25 * time.Second}

// resolve prices every remembered generation with lookup and returns the run's
// total. Known is false when any cost could not be found, or an earlier
// failure left none to look for.
func (m *assistantCostMeter) resolve(ctx context.Context, lookup func(ctx context.Context, id string) (float64, error)) (usd float64, known bool) {
	for _, id := range m.pendingIDs() {
		cost, err := lookupWithRetry(ctx, lookup, id)
		if err != nil {
			log.Printf("assistant: could not read the cost of generation %s, so the run's cost is unknown: %v", id, err)
			m.markUnknown()
			continue
		}
		m.add(cost)
	}
	m.mu.Lock()
	m.pending = nil
	m.mu.Unlock()
	return m.snapshot()
}

func lookupWithRetry(ctx context.Context, lookup func(context.Context, string) (float64, error), id string) (float64, error) {
	var err error
	for attempt := 0; ; attempt++ {
		var cost float64
		if cost, err = lookup(ctx, id); err == nil {
			return cost, nil
		}
		if attempt >= len(generationCostLookupDelays) {
			return 0, err
		}
		select {
		case <-time.After(generationCostLookupDelays[attempt]):
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
}

// assistantRiskReporter is implemented by a tool executor whose tools make
// OpenRouter requests of their own that can fail after being charged for:
// drainRisk returns the generations to look up and whether any cost is
// unknown, since the last call.
type assistantRiskReporter interface {
	drainRisk() (ids []string, unknown bool)
}

// assistantCostMeterFrom returns the run's meter, or nil when the turn has
// none (an operator's own turn); a nil meter ignores every call.
func assistantCostMeterFrom(ctx context.Context) *assistantCostMeter {
	meter, _ := ctx.Value(assistantCostMeterKey{}).(*assistantCostMeter)
	return meter
}

func (r *assistantRunner) run(ctx context.Context, systemStable, systemLive string, history []openRouterMessage) (reply assistantReply, err error) {
	started := time.Now()
	meter := assistantCostMeterFrom(ctx)
	recorder := assistantRunRecorderFrom(ctx)
	// runStart is the clock every at_ms on the stream and every time in the
	// trace counts from. It is taken just before the first request to the model,
	// so only the model's own work is timed.
	var runStart time.Time
	verbose := r.options.VerboseRunLog
	runID := assistantConversationIDFrom(ctx)

	// The tool phase runs on its own clock. The final answer does not: it is
	// given a fresh assistantFinalReserve when it starts, however much of the
	// tool phase was used, so ctx (the caller's, which only the operator's
	// cancel ends) is what it derives from.
	budget := r.options.budget()
	toolCtx, cancelTool := context.WithTimeout(ctx, budget.toolPhase)
	defer cancelTool()
	toolEnd, _ := toolCtx.Deadline()

	// forced is why the budget withdrew the tools, empty until it does.
	forced := ""
	// toolRounds counts the rounds of tool calls completed. It is copied into
	// the reply only when the run answers: the reply is zeroed on an error, and
	// the log below still wants the count.
	toolRounds := 0
	// budgetEnd is when the budget's own clock runs out for the completion in
	// hand, so a deadline error before it is the completion's own timeout.
	var budgetEnd time.Time
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("assistant: run %s panicked: %v\n%s", runID, rec, debug.Stack())
			reply, err = assistantReply{}, fmt.Errorf("the assistant run crashed: %v", rec)
		}
		cancelled := err != nil && errors.Is(ctx.Err(), context.Canceled)
		timeUp := !budgetEnd.IsZero() && !time.Now().Before(budgetEnd)
		reason := assistantStopReasonFor(forced, err, cancelled, timeUp)
		recorder.setStop(reason)
		took := time.Since(started).Round(time.Millisecond)
		switch {
		case err != nil:
			log.Printf("assistant: run %s stopped (%s) after %d tool rounds in %s: %v", runID, reason, toolRounds, took, err)
		case verbose:
			log.Printf("assistant: run %s stopped (%s) after %d tool rounds in %s", runID, reason, toolRounds, took)
		}
	}()

	messages := make([]openRouterMessage, 0, len(history)+1)
	messages = append(messages, assistantSystemMessage(r.model, systemStable, systemLive))
	messages = append(messages, history...)

	// failures tracks each tool's failure count for this whole run (every
	// round), not just one round - see assistantToolFailures.
	failures := &assistantToolFailures{counts: make(map[string]int)}

	// toolLog accumulates every tool call and result this run has made so
	// far, across every round - see assistantForcedFinalToolLogText's own
	// doc comment for why: when the budget forces the final answer, that
	// round's request drops this turn's own tool-call/tool-role messages
	// entirely, and toolLog is what lets it still answer from the earlier
	// rounds' findings instead of none at all.
	var toolLog []assistantForcedFinalToolLogEntry

	// record is every tool call made this run and what each returned, for the
	// draft check (ADR 0234, 0256). A check can tell a forecast that carried
	// shelter labels from one that did not, and a call that ran from one that
	// errored.
	var record mateRunRecord
	// sentBackTrigger and callsAtSendBack record what was sent back and how
	// many calls the run had made then, so an answer that follows with no new
	// result can be logged as a correction that changed nothing.
	sentBackTrigger, callsAtSendBack := "", 0

	// seen holds every call made so far, by assistantCallKey, and stalled
	// counts the rounds in a row that made no progress: the budget (ADR 0240).
	seen := make(map[string]struct{})
	refusals := make(map[string]struct{})
	stalled := 0

	// budgetReason says why the tools must be withdrawn when lookupRounds rounds
	// of lookups have run, or "" when the budget allows another. A correction
	// or a round cut off by time is not a round of lookups.
	budgetReason := func(lookupRounds int) string {
		switch {
		case stalled >= budget.maxStalled:
			return assistantStopStalled
		case lookupRounds >= budget.maxRounds:
			return assistantStopRoundCeiling
		case toolCtx.Err() != nil:
			return assistantStopTimeCeiling
		}
		return ""
	}

	submitRetried := false
	// forcedEnd is when the forced final's reserve runs out, set when its
	// first completion starts.
	var forcedEnd time.Time
	// lastSubmitError is why the first submit did not file, kept so a retry
	// that fails some other way still reports it.
	lastSubmitError := ""
	var forcedExtra []openRouterMessage
	// The Thinking setting goes on every round of the run. Blank sends no
	// reasoning key, so the model keeps its own default.
	var reasoning *openRouterReasoningOption
	if effort := r.options.ReasoningEffort; effort != "" {
		// A hand-edited bad value in settings.yaml fails only the runs that
		// use it, before anything is sent.
		if !validReasoningEffort(effort) {
			return assistantReply{}, fmt.Errorf("Thinking setting %q in settings.yaml is not Model default, low, medium or high; choose one in Settings → Mate", effort)
		}
		reasoning = &openRouterReasoningOption{Effort: effort}
	}
forcedLoop:
	for round := 0; ; round++ {
		// Nothing is sent on a run that has already been stopped.
		if err := ctx.Err(); err != nil {
			return assistantReply{}, err
		}
		if forced == "" {
			forced = budgetReason(toolRounds)
		}
		forcedFinal := forced != ""

		// The capture is where this round's stream is observed and sorted into
		// the lanes the operator sees (assistantRoundCapture): reasoning, chatter,
		// the answer. It owns the round's text; the runner decides, once the
		// round is over, what the text turned out to be.
		if round == 0 {
			runStart = recorder.begin(assistantRunClock())
		}
		capture := newAssistantRoundCapture(r.sender(), runStart, round, forcedFinal)
		startMs := capture.begin()

		// session_id makes OpenRouter keep this conversation on one
		// provider, so its prompt cache is reused. Without it the routing
		// key is a hash of the system message, whose live suffix changes
		// every round.
		req := openRouterChatRequest{
			Model:     r.model,
			Messages:  messages,
			Tools:     r.tools.definitions(),
			Usage:     &openRouterUsageOption{Include: true},
			SessionID: assistantConversationIDFrom(ctx),
		}
		if plugin := autoRouterPluginForModel(r.model, r.options); plugin != nil {
			req.Plugins = []openRouterPlugin{*plugin}
		}
		req.Reasoning = reasoning
		if forcedFinal {
			log.Printf("assistant: run %s: %s after %d tool rounds, forcing a final answer with no tool machinery on the wire", runID, assistantForcedReasonText(forced, budget), toolRounds)
			// No Tools and no ToolChoice at all - tool_choice "none" plus
			// assistantForcedFinalInstruction already covered the ordinary
			// case, but a model or provider behind an auto-router can still
			// return tool_calls right through both (see that const's own doc
			// comment for the two incidents this responds to). Omitting the
			// tool definitions outright is not a stronger request, it is one
			// no provider can answer with a tool call at all: req above was
			// built with Tools populated for every ordinary round, and this
			// is the one round that unsets it.
			req.Tools = nil
			if tool := r.options.SubmitTool; tool != "" {
				// The one tool an unattended run may still call.
				for _, def := range r.tools.definitions() {
					if def.Function.Name == tool {
						req.Tools = []openRouterTool{def}
					}
				}
			}
			// This turn's own assistant/tool-call and tool-role messages -
			// everything appended to messages after the initial system
			// message and history - are dropped from the request entirely
			// rather than left in place alongside now-illegal tool_calls (a
			// provider can refuse a tool_calls-bearing assistant message, or
			// a tool-role message, on a request that offers no tools).
			// Rebuilt as [forcedSys, history...]: the conversation this round
			// sends ends on the operator's own question, which every
			// provider accepts, and whatever the earlier rounds already
			// found travels instead as plain text in forcedSys's live suffix
			// (toolLog, rendered by assistantForcedFinalToolLogText).
			// messages itself (and the history the next turn is built from)
			// is never modified - only this request's own Messages field is
			// rebuilt from history, not from messages[1:].
			forcedLive := systemLive + "\n\n" + assistantForcedFinalInstruction
			if record.noCard() {
				forcedLive += " " + assistantForcedFinalNoCardText
			}
			if tool := r.options.SubmitTool; tool != "" {
				forcedLive += " File your result now by calling " + tool + " with what you have."
			}
			if summary := assistantForcedFinalToolLogText(toolLog, forced); summary != "" {
				forcedLive += "\n\n" + summary
			}
			forcedSys := assistantSystemMessage(r.model, systemStable, forcedLive)
			req.Messages = append(append([]openRouterMessage{forcedSys}, history...), forcedExtra...)
		}

		// tr is this round's entry in the run's trace; commit files it, with
		// a one-line log when the operator has asked for the verbose log.
		tr := assistantTraceRound{Index: round, StartOffsetMs: startMs, ForcedFinal: forcedFinal}
		commit := func(state string) {
			defer capture.end(&tr)
			switch state {
			case "progress", "no progress":
				tr.Kind = assistantRoundLookups
			case "draft sent back":
				tr.Kind = assistantRoundCorrection
			case "answer":
				tr.Kind = assistantRoundAnswer
				if forcedFinal {
					tr.Kind = assistantRoundFinal
				}
			case "filed with what it had":
				tr.Kind = assistantRoundFinal
			case "cut off by time":
				tr.Kind = assistantRoundCut
			default:
				tr.Kind = assistantRoundFailed
			}
			recorder.addRound(tr)
			if verbose {
				left := time.Until(toolEnd).Round(time.Second)
				if left < 0 {
					left = 0
				}
				log.Printf("assistant: run %s round %d (%d/%d lookup rounds): elapsed %s, latency %s, tokens %d+%d (%d cached), %d tool calls, %s, stalled %d/%d, tool phase left %s",
					runID, round, toolRounds, budget.maxRounds, time.Since(started).Round(time.Millisecond), time.Duration(tr.LatencyMs)*time.Millisecond,
					tr.PromptTokens, tr.CompletionTokens, tr.CachedTokens, len(tr.Calls), state, stalled, budget.maxStalled, left)
			}
		}

		hooks := capture.hooks()

		// The forced final completion starts its own clock, so it never
		// inherits what is left of the tool phase. A tool-phase completion is
		// abandoned when the tool phase ends, unless it has started writing
		// text: that is probably the answer, and it may run on into the final
		// reserve rather than be cut off and redone.
		completionDeadline := time.Now().Add(openRouterCompletionTimeout)
		if forcedFinal {
			// One reserve for the whole forced final: a submit retry is part
			// of it, so it must not start a fresh one and push an unattended
			// review past tool phase + 2 x reserve.
			if forcedEnd.IsZero() {
				forcedEnd = time.Now().Add(budget.finalReserve)
			}
			budgetEnd = forcedEnd
		} else {
			budgetEnd = toolEnd.Add(budget.finalReserve)
		}
		if budgetEnd.Before(completionDeadline) {
			completionDeadline = budgetEnd
		}
		completionCtx, cancelCompletion := context.WithDeadline(ctx, completionDeadline)
		stopAtToolEnd := func() bool { return false }
		if !forcedFinal {
			stopAtToolEnd = context.AfterFunc(toolCtx, func() {
				if !capture.textStarted.Load() {
					cancelCompletion()
				}
			})
		}
		completionStart := time.Now()
		resp, err := openRouterChatCompletion(completionCtx, r.doer, r.apiKey, req, hooks)
		stopAtToolEnd()
		cancelCompletion()
		tr.LatencyMs = time.Since(completionStart).Milliseconds()
		capture.finish(&tr)
		if err != nil {
			// A request OpenRouter refused outright cost nothing. Any other
			// failure may have been charged for what it had generated.
			meter.note(err)
			toolPhaseOver := !forcedFinal && ctx.Err() == nil && toolCtx.Err() != nil &&
				(errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled))
			if !toolPhaseOver && errors.Is(err, context.DeadlineExceeded) && time.Now().Before(budgetEnd) {
				// Neither the tool phase nor the final reserve has run out:
				// this one reply took longer than a single reply is allowed.
				err = fmt.Errorf("a reply from the model took too long: %w", err)
			}
			if lastSubmitError != "" {
				err = fmt.Errorf("%s did not file: %s (the retry failed: %w)", r.options.SubmitTool, lastSubmitError, err)
			}
			tr.Error = firstErrorLine(err)
			// The tool phase ran out of time during this completion: take back
			// what it had shown and go to the final answer.
			if toolPhaseOver {
				capture.resolve(assistantRoundOutcome{kind: roundCutOff}, &tr)
				commit("cut off by time")
				forced = assistantStopTimeCeiling
				continue
			}
			capture.resolve(assistantRoundOutcome{kind: roundFailed}, &tr)
			commit("completion failed")
			return assistantReply{}, err
		}

		reply.PromptTokens += resp.Usage.PromptTokens
		reply.CachedTokens += resp.Usage.PromptTokensDetails.CachedTokens
		reply.CacheWriteTokens += resp.Usage.PromptTokensDetails.CacheWriteTokens
		reply.CompletionTokens += resp.Usage.CompletionTokens
		reply.CostUSD += resp.Usage.Cost
		meter.add(resp.Usage.Cost)
		reply.Model = resp.Model
		recorder.setModel(resp.Model)
		tr.PromptTokens = resp.Usage.PromptTokens
		tr.CachedTokens = resp.Usage.PromptTokensDetails.CachedTokens
		tr.CompletionTokens = resp.Usage.CompletionTokens
		tr.CostUSD = resp.Usage.Cost

		// Text returned alongside tool calls is thinking aloud, not the
		// answer - only a choice with zero tool calls is treated as final.
		choice := resp.Choices[0].Message
		if len(choice.ToolCalls) == 0 {
			content := string(choice.Content)
			if marker, found := assistantTextToolCallMarkerIsGenuine(content); found {
				ferr := fmt.Errorf("model %q returned a tool call as plain text (%s) instead of an answer; it is not reliably usable with tool calling here - choose a different model in Settings. If this answer was actually quoting that syntax verbatim (for example, describing a document that discusses it) rather than attempting a real call, asking the model to quote it inside a code block will avoid this", r.model, marker)
				tr.Error = firstErrorLine(ferr)
				capture.resolve(assistantRoundOutcome{kind: roundFailed}, &tr)
				commit("tool call written as text")
				return assistantReply{}, ferr
			}
			// The forced final round asked the model to answer now from
			// whatever it already gathered - a blank reply here is not a
			// legitimate (if terse) answer, it means the model produced
			// nothing at all despite tools being off. Saving that as the
			// assistant's reply would show the operator an empty message
			// with no indication anything went wrong, so this fails the run
			// explicitly instead (AGENTS.md's fallback policy: no fake
			// answer).
			if forcedFinal && strings.TrimSpace(content) == "" {
				ferr := fmt.Errorf("the assistant did not produce an answer after %d tool rounds (the final round returned no text)", toolRounds)
				tr.Error = firstErrorLine(ferr)
				capture.resolve(assistantRoundOutcome{kind: roundFailed}, &tr)
				commit("empty final answer")
				return assistantReply{}, ferr
			}
			var triggers []string
			instruction := ""
			// The check is for a conversation with the operator. An unattended
			// review is a watch or alarm summary, not a passage answer, and
			// nobody is there to read a corrected draft.
			if checker, ok := r.tools.(assistantDraftChecker); ok && !forcedFinal && !r.options.Unattended {
				triggers, instruction = checker.checkDraftTriggers(content, record)
			}
			// The log carries them as one phrase.
			trigger := strings.Join(triggers, " and ")
			// An answer after a correction that led to no lookups may be a fair
			// question back, so it is accepted; the log says the correction
			// changed nothing. A second draft that still trips a trigger gets
			// this line and the one below.
			if sentBackTrigger != "" && !record.producedSince(callsAtSendBack) {
				log.Printf("assistant: draft check: answer after the %s correction made no lookups; accepted as is", sentBackTrigger)
			}
			switch {
			case len(triggers) == 0:
			case sentBackTrigger != "":
				// The correction was sent and the draft still fails the
				// check. Accept the answer, but say so in the log.
				log.Printf("assistant: draft check: answer still has a %s; accepted as is", trigger)
			case budgetReason(toolRounds) == "":
				sentBackTrigger, callsAtSendBack = trigger, len(record)
				log.Printf("assistant: draft check: draft has a %s; sending it back once", trigger)
				capture.resolve(assistantRoundOutcome{kind: roundSentBack, triggers: triggers}, &tr)
				messages = append(messages, choice, openRouterMessage{Role: "user", Content: openRouterContent(instruction)})
				commit("draft sent back")
				continue
			default:
				// No round left to send it back in.
				log.Printf("assistant: draft check: draft has a %s; accepted as is (budget used up)", trigger)
			}
			// The round ended clean: the text is the answer, and whatever the
			// hold-back window was still withholding goes out, so the operator
			// sees the reply in full rather than missing its last few bytes.
			capture.resolve(assistantRoundOutcome{kind: roundAnswered, triggers: triggers}, &tr)
			reply.Content = content
			reply.ToolRounds = toolRounds
			commit("answer")
			return reply, nil
		}

		if forcedFinal {
			// An unattended run files its result with its submit tool, which the
			// forced final answer keeps: that call is run, and the run is done.
			if r.options.SubmitTool != "" && onlyToolCalls(choice.ToolCalls, r.options.SubmitTool) {
				// The round asked for a tool, so its text was not given as an
				// answer: the stream and the trace settle it as they do any round
				// that asked for one, whether the filing works or not.
				capture.resolve(assistantRoundOutcome{kind: roundAskedForTools}, &tr)
				filedMessages, calls, terr := r.runToolRound(ctx, choice.ToolCalls, failures, capture)
				for i := range calls {
					calls[i].Round = round
				}
				tr.Calls = ranToolCalls(calls)
				if terr != nil {
					tr.Error = firstErrorLine(terr)
					commit("tools failed")
					return assistantReply{}, terr
				}
				// A submit that failed or was withheld filed nothing. The model
				// gets one more turn with the error; if that fails too, the run
				// fails with the submit error so the real reason shows.
				for _, c := range calls {
					if c.Error == "" {
						continue
					}
					tr.Error = c.Error
					commit("tools failed")
					if submitRetried {
						return assistantReply{}, fmt.Errorf("%s did not file: %s", r.options.SubmitTool, c.Error)
					}
					// The retry is part of the forced final, so it has only what
					// is left of that one reserve. With none left, fail with the
					// submit error rather than start a call that can only hit
					// the deadline.
					if !time.Now().Before(forcedEnd) {
						return assistantReply{}, fmt.Errorf("%s did not file: %s (no time left in the final reserve to try again)", r.options.SubmitTool, c.Error)
					}
					submitRetried = true
					lastSubmitError = c.Error
					forcedExtra = append(append(forcedExtra, choice), filedMessages...)
					continue forcedLoop
				}
				toolRounds++
				reply.Content, reply.ToolRounds = string(choice.Content), toolRounds
				commit("filed with what it had")
				return reply, nil
			}
			ferr := fmt.Errorf("the assistant did not produce an answer after %d tool rounds (it kept calling tools when asked to answer)", toolRounds)
			tr.Error = firstErrorLine(ferr)
			capture.resolve(assistantRoundOutcome{kind: roundFailed}, &tr)
			commit("tool calls on the final round")
			return assistantReply{}, ferr
		}

		// The tool phase ended while this round was being written: a round that
		// began text and then asked for tools is not run. Its text is withdrawn
		// and the final answer follows.
		if toolCtx.Err() != nil {
			capture.resolve(assistantRoundOutcome{kind: roundCutOff}, &tr)
			forced = assistantStopTimeCeiling
			commit("cut off by time")
			continue
		}

		messages = append(messages, choice)

		// This round's text was never going to be the final answer - it ended
		// in tool calls (ADR 0093 §2). It is chatter; if any of it was already
		// taken for the answer, it is taken back before the lookups start.
		capture.resolve(assistantRoundOutcome{kind: roundAskedForTools}, &tr)

		toolMessages, calls, terr := r.runToolRound(toolCtx, choice.ToolCalls, failures, capture)
		record.addRound(choice.ToolCalls, toolMessages, calls)
		// collectResults lifts each call's result into the reply and the
		// forced-final log. finishedOnly skips the calls a round cut short
		// never ran or abandoned.
		collectResults := func(finishedOnly bool) error {
			for i, call := range choice.ToolCalls {
				if finishedOnly && (i >= len(calls) || calls[i].Name == "" || calls[i].Error != "") {
					continue
				}
				result := ""
				if i < len(toolMessages) {
					result = string(toolMessages[i].Content)
				}
				if tool := lookupMateTool(call.Function.Name); tool != nil && tool.collect != nil {
					if cerr := tool.collect(result, &reply); cerr != nil {
						return cerr
					}
				}
				if src, ok := r.tools.(assistantCardSource); ok {
					reply.Cards = appendReplyCards(reply.Cards, src.takeCards(result)...)
				}
				toolLog = append(toolLog, assistantForcedFinalToolLogEntry{
					Name:   call.Function.Name,
					Args:   string(call.Function.Arguments),
					Result: result,
				})
			}
			return nil
		}
		for i := range calls {
			calls[i].Round = round
		}
		tr.Calls = ranToolCalls(calls)
		// Tools that make their own OpenRouter calls (search_web) report what
		// those cost, so the reply's footer covers them too. This runs before
		// the error return below: a failed round has still spent.
		if reporter, ok := r.tools.(assistantUsageReporter); ok {
			u := reporter.drainUsage()
			reply.PromptTokens += u.PromptTokens
			reply.CachedTokens += u.PromptTokensDetails.CachedTokens
			reply.CacheWriteTokens += u.PromptTokensDetails.CacheWriteTokens
			reply.CompletionTokens += u.CompletionTokens
			reply.CostUSD += u.Cost
			meter.add(u.Cost)
			// The round carries what its tools spent too, so the rounds add up
			// to the answer's cost.
			tr.PromptTokens += u.PromptTokens
			tr.CachedTokens += u.PromptTokensDetails.CachedTokens
			tr.CompletionTokens += u.CompletionTokens
			tr.CostUSD += u.Cost
		}
		if risk, ok := r.tools.(assistantRiskReporter); ok {
			ids, unknown := risk.drainRisk()
			for _, id := range ids {
				meter.addPending(id)
			}
			if unknown {
				meter.markUnknown()
			}
		}
		if terr != nil {
			tr.Error = firstErrorLine(terr)
			timeCut := ctx.Err() == nil && toolCtx.Err() != nil
			if timeCut {
				commit("cut off by time")
			} else {
				commit("tools failed")
			}
			// The tool phase ran out of time during this round: abandon it
			// and go to the final answer, which has its own time.
			if timeCut {
				// What finished still goes to the final answer, with the cards
				// and proposals it produced.
				if cerr := collectResults(true); cerr != nil {
					return assistantReply{}, cerr
				}
				forced = assistantStopTimeCeiling
				continue
			}
			return assistantReply{}, terr
		}

		// A round is progress when one of its calls is new to this run and
		// succeeded, or is a new proposal refused for a new reason. A call that
		// failed still counts as seen, so retrying it unchanged is not new.
		progress := false
		for i, call := range choice.ToolCalls {
			if i < len(calls) && calls[i].Error == assistantRoundFullError {
				// Refused, not run: asking again is not a repeat.
				continue
			}
			key := assistantCallKey(call.Function.Name, string(call.Function.Arguments))
			_, repeat := seen[key]
			seen[key] = struct{}{}
			if !repeat && i < len(calls) && calls[i].Error == "" {
				progress = true
			}
			if isProposalTool(call.Function.Name) && i < len(calls) &&
				assistantCallOutcome(calls[i].Error) == assistantOutcomeFailed {
				_, heard := refusals[calls[i].Error]
				refusals[calls[i].Error] = struct{}{}
				if !repeat && !heard {
					progress = true
				}
			}
		}
		if progress {
			stalled = 0
		} else {
			stalled++
		}
		tr.Progress = progress

		messages = append(messages, toolMessages...)

		// Recorded alongside messages, not instead of it, so a forced final
		// round reached later can replay this round's calls as plain text
		// (assistantForcedFinalToolLogText) once its own tool-call/tool-role
		// messages are dropped from the request. runToolRound's own doc
		// comment guarantees toolMessages comes back in the same order as
		// choice.ToolCalls, so the two line up by index.
		if cerr := collectResults(false); cerr != nil {
			tr.Error = firstErrorLine(cerr)
			commit("tool result unreadable")
			return assistantReply{}, cerr
		}

		toolRounds++
		state := "no progress"
		if progress {
			state = "progress"
		}
		commit(state)
	}
}

// assistantForcedReasonText says, for the log, why the budget withdrew tools.
func assistantForcedReasonText(forced string, b assistantRunBudget) string {
	switch forced {
	case assistantStopStalled:
		return fmt.Sprintf("%d rounds in a row made no progress", b.maxStalled)
	case assistantStopRoundCeiling:
		return fmt.Sprintf("round ceiling (%d) reached", b.maxRounds)
	case assistantStopTimeCeiling:
		return fmt.Sprintf("tool phase time (%s) used up", b.toolPhase)
	}
	return forced
}

// runToolRound executes one round's tool calls concurrently, capped at
// assistantMaxConcurrentToolCalls, and returns their tool-role messages in
// the same order as calls - the message history must list them in that
// order regardless of which finished first, since each tool-role message's
// tool_call_id has to line up with the assistant message that requested it.
//
// failures tracks each tool's failure count across the whole run (see
// assistantToolFailures), so a call to a tool that has already failed
// assistantMaxToolFailures times is withheld rather than dispatched: its
// tool-role result is synthesised directly by assistantWithheldToolResult,
// with no call to r.tools.execute and no semaphore slot spent on it. Calls
// past assistantMaxToolCallsPerRound (M-2 finding) get the same treatment
// via assistantExcessToolCallResult, checked first - a call beyond the cap
// is refused regardless of whether its own tool has ever failed.
//
// The lookup event for each dispatched call is emitted here in the outer,
// sequential loop, before that call's goroutine is even started, so the SSE
// stream still announces tool calls in the order the model asked for them -
// only the actual work (and its lookup_done event) happens concurrently. The
// capture is not safe for concurrent use: its pending reasoning and chatter
// buffer and its send path (which flushes that buffer before each event) are
// plain state. So mu guards every call to the capture from the goroutines
// below, and the events keep one order.
//
// All of a round's calls run concurrently (semaphore of 4, at most 20 calls
// per round), so a tool that writes must be safe under concurrency by
// itself. Most tools only read. The two that touch state do it safely:
//
//   - start_watch starts a watch. It relies on the one-watch-per-conversation
//     rule, so two concurrent calls cannot start two.
//   - fill_form writes a draft row, only its own. Nothing is added to the
//     document library until the operator taps Save on the card.
//
// propose_changes writes nothing (ADR 0146, ADR 0158). It validates
// operations against the registered record types and returns them as data: a
// proposal. To do that faithfully it dry-runs every operation, in order,
// through the same commands Apply uses, inside a transaction that is ALWAYS
// rolled back (recordRegistry.prepare). The transaction holds the document
// store's mutex, so a round's concurrent calls queue behind it instead of
// deadlocking. The run collects the proposal from the tool result after the
// round (the tool's collect, see run), the handler saves it with the
// assistant message in that message's own transaction, and the operator's
// Apply tap on the card is what writes the records. A retried, duplicated or
// cancelled call therefore produces at worst an extra card, never an extra
// record. log_invoices proposes the same way. Like read_inbox it may refresh an
// invoice's stored read, which two calls write alike.
//
// Whoever adds a tool that mutates shared state must make it safe on its own
// (its own lock or an idempotency rule) and name it here.
func (r *assistantRunner) runToolRound(ctx context.Context, calls []openRouterToolCall, failures *assistantToolFailures, capture *assistantRoundCapture) ([]openRouterMessage, []assistantToolCall, error) {
	for _, call := range calls {
		if call.ID == "" {
			return nil, nil, fmt.Errorf("assistant requested tool %q with no tool_call id", call.Function.Name)
		}
	}

	results := make([]openRouterMessage, len(calls))
	// records is the durable trace of the round, one per call and indexed like
	// calls (each goroutine writes only its own slot). Round is set by run.
	records := make([]assistantToolCall, len(calls))
	sem := make(chan struct{}, assistantMaxConcurrentToolCalls)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	abandoned := false
	// running marks the calls announced with a lookup event and not yet closed
	// with a lookup_done, so every announced call is closed whatever ends it.
	running := make([]bool, len(calls))

	for i, call := range calls {
		args := json.RawMessage(call.Function.Arguments)

		if i >= assistantMaxToolCallsPerRound {
			mu.Lock()
			stop := firstErr != nil
			mu.Unlock()
			if stop {
				break
			}

			body, werr := assistantExcessToolCallResult(call.Function.Name)
			if werr != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = werr
				}
				mu.Unlock()
				break
			}
			log.Printf("assistant: tool %s REFUSED, round already at the %d-call limit", call.Function.Name, assistantMaxToolCallsPerRound)
			mu.Lock()
			capture.lookup(i, call, args, mateSkippedRoundFull)
			mu.Unlock()
			results[i] = openRouterMessage{Role: "tool", Content: openRouterContent(body), ToolCallID: call.ID}
			records[i] = assistantToolCall{Seq: i, Name: call.Function.Name, Args: string(call.Function.Arguments), Result: body, Error: assistantRoundFullError}
			continue
		}

		if failures.exhausted(call.Function.Name) {
			mu.Lock()
			stop := firstErr != nil
			mu.Unlock()
			if stop {
				break
			}

			body, werr := assistantWithheldToolResult(call.Function.Name)
			if werr != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = werr
				}
				mu.Unlock()
				break
			}
			log.Printf("assistant: tool %s WITHHELD, already failed %d times", call.Function.Name, assistantMaxToolFailures)
			mu.Lock()
			capture.lookup(i, call, args, mateSkippedWithheld)
			mu.Unlock()
			results[i] = openRouterMessage{Role: "tool", Content: openRouterContent(body), ToolCallID: call.ID}
			records[i] = assistantToolCall{Seq: i, Name: call.Function.Name, Args: string(call.Function.Arguments), Result: body, Error: assistantToolWithheldError}
			continue
		}

		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			mu.Lock()
			if firstErr == nil {
				firstErr = ctx.Err()
			}
			mu.Unlock()
		}
		mu.Lock()
		stop := firstErr != nil
		mu.Unlock()
		if stop {
			break
		}

		mu.Lock()
		capture.lookup(i, call, args, "")
		running[i] = true
		mu.Unlock()
		log.Printf("assistant: tool %s %s", call.Function.Name, compactAssistantToolArgs(args))

		wg.Add(1)
		go func(i int, call openRouterToolCall, args json.RawMessage) {
			defer wg.Done()
			defer func() { <-sem }()

			toolStart := time.Now()
			result, outcome, terr := r.tools.execute(ctx, call.Function.Name, args)
			elapsed := time.Since(toolStart).Round(time.Millisecond)
			rec := assistantToolCall{Seq: i, Name: call.Function.Name, Args: string(call.Function.Arguments), ElapsedMs: elapsed.Milliseconds(), Cache: outcome.Cache}
			if terr != nil {
				// A call cut off by the time limit, or stopped by the operator, did
				// not fail and does not count against the tool's failure budget.
				if !errors.Is(terr, context.DeadlineExceeded) && !errors.Is(terr, context.Canceled) || ctx.Err() == nil {
					failures.record(call.Function.Name)
				}
				oneLine := firstErrorLine(terr)
				log.Printf("assistant: tool %s failed after %s: %v", call.Function.Name, elapsed, terr)
				errBody, merr := json.Marshal(map[string]string{"error": oneLine})
				if merr != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = fmt.Errorf("marshal tool error for %q: %w", call.Function.Name, merr)
					}
					// The call is stored with the failure before it is closed, as
					// on every other path, so the trace and the stream agree.
					if !abandoned {
						// One value for the saved call and the live reason, so they agree.
						rec.Error = oneLine
						records[i] = rec
						results[i] = openRouterMessage{Role: "tool", Content: openRouterContent(oneLine), ToolCallID: call.ID}
						if running[i] {
							running[i] = false
							capture.lookupDone(i, call.Function.Name, rec.Error)
						}
					}
					mu.Unlock()
					return
				}
				result = string(errBody)
				rec.Error = oneLine
			} else {
				log.Printf("assistant: tool %s -> %d chars in %s%s", call.Function.Name, len(result), elapsed, assistantFindPlacesLogSuffix(call.Function.Name, result))
			}
			// A tool that stopped because the tool phase's own time ran out was
			// cut off, not failed.
			// One that stopped because the run's context was cancelled (the
			// operator pressed Stop) was stopped.
			toolEnded := terr != nil && (errors.Is(terr, context.DeadlineExceeded) || errors.Is(terr, context.Canceled))
			timedOut := toolEnded && errors.Is(ctx.Err(), context.DeadlineExceeded)
			stopped := toolEnded && errors.Is(ctx.Err(), context.Canceled)
			rec.Result, rec.ResultBytes = result, len(result)
			// The saved error says what the live lookup_done says.
			switch {
			case timedOut:
				rec.Error = assistantToolCutError
			case stopped:
				rec.Error = assistantLookupStoppedText
			}
			// One critical section stores the call and says it is done, the
			// record first: a round abandoned at the end of the tool phase has
			// taken both or neither, so the stream and the trace agree. What a
			// straggler writes after the abandonment is discarded.
			mu.Lock()
			records[i] = rec
			results[i] = openRouterMessage{Role: "tool", Content: openRouterContent(result), ToolCallID: call.ID}
			if !abandoned && running[i] {
				running[i] = false
				capture.lookupDone(i, call.Function.Name, rec.Error)
			}
			mu.Unlock()
		}(i, call, args)
	}

	finished := make(chan struct{})
	go func() {
		wg.Wait()
		close(finished)
	}()
	select {
	case <-finished:
	case <-ctx.Done():
		// The tool phase is over. Tools that honour ctx return at once; give
		// them a moment to be recorded, then stop waiting. A tool that ignores
		// ctx finishes on its own and its result is discarded.
		select {
		case <-finished:
		case <-time.After(assistantToolAbandonGrace):
		}
	}
	select {
	case <-finished:
	default:
		mu.Lock()
		abandoned = true
		// Only the tool phase's own time limit is a cut. When the run's context
		// was cancelled (Stop) the lookup is closed as stopped. Either way the
		// call is in the trace, as one that ran.
		timeLimit := errors.Is(ctx.Err(), context.DeadlineExceeded)
		for i, open := range running {
			if !open {
				continue
			}
			running[i] = false
			rec := assistantToolCall{Seq: i, Name: calls[i].Function.Name, Args: string(calls[i].Function.Arguments)}
			if timeLimit {
				rec.Error = assistantToolCutError
			} else {
				rec.Error = assistantLookupStoppedText
			}
			capture.lookupDone(i, rec.Name, rec.Error)
			records[i] = rec
		}
		heldResults := append([]openRouterMessage(nil), results...)
		heldRecords := append([]assistantToolCall(nil), records...)
		err := firstErr
		mu.Unlock()
		if err == nil {
			err = ctx.Err()
		}
		return heldResults, heldRecords, err
	}
	// A round that stops early still returns the calls that ran, so the trace
	// shows what it was doing when it stopped.
	if firstErr != nil {
		return results, records, firstErr
	}
	if err := ctx.Err(); err != nil {
		return results, records, err
	}
	return results, records, nil
}

// ranToolCalls drops the slots of a round's records that no call filled, which
// a round cut short leaves empty.
func ranToolCalls(records []assistantToolCall) []assistantToolCall {
	out := make([]assistantToolCall, 0, len(records))
	for _, rec := range records {
		if rec.Name != "" {
			out = append(out, rec)
		}
	}
	return out
}

// compactAssistantToolArgs trims a tool call's raw arguments to 200 runes
// for the "about to call" log line - long enough to show a query, coordinates
// and any day count, short enough that a pathological argument (or a model
// that pastes something huge into a string field) never floods the log.
func compactAssistantToolArgs(args json.RawMessage) string {
	runes := []rune(strings.TrimSpace(string(args)))
	if len(runes) > 200 {
		runes = runes[:200]
	}
	return string(runes)
}

// assistantFindPlacesLogSuffix decodes just the "search" and "results"
// fields of a successful find_places result for the "tool ... -> N chars"
// log line, so a failed or surprising lookup (the wrong rung, or zero
// results) can be diagnosed from the log after the fact without persisting
// the full tool transcript (ADR 0093 section 6 deliberately does not).
// Empty for any other tool, or if result does not decode as JSON.
func assistantFindPlacesLogSuffix(name, result string) string {
	if name != "find_places" {
		return ""
	}
	var decoded struct {
		Search  string            `json:"search"`
		Results []json.RawMessage `json:"results"`
	}
	if err := json.Unmarshal([]byte(result), &decoded); err != nil {
		return ""
	}
	return fmt.Sprintf(" (search=%s, results=%d)", decoded.Search, len(decoded.Results))
}

// assistantProposalFromToolResult reads the proposal out of a successful
// propose_changes result. A failed call's result is the
// {"error": ...} body every tool failure gets and carries no proposal, so it
// yields nil. A result that claims to be a proposal but cannot be read is a
// bug in this code, not something to skip: the operator would never see the
// change Mate believes it proposed.
func assistantProposalFromToolResult(result string) (*assistantProposal, error) {
	var decoded struct {
		Proposal *assistantProposal `json:"proposal"`
	}
	if err := json.Unmarshal([]byte(result), &decoded); err != nil {
		return nil, fmt.Errorf("read %s result: %w", assistantProposalToolTag, err)
	}
	if decoded.Proposal == nil {
		return nil, nil
	}
	if decoded.Proposal.ID == "" || len(decoded.Proposal.Ops) == 0 {
		return nil, fmt.Errorf("read %s result: proposal has no id or no operations", assistantProposalToolTag)
	}
	return decoded.Proposal, nil
}

// assistantAttachmentExcerptRunes bounds how much of an attached document's
// markdown assistantAttachmentBlock quotes into the most recent user
// message's preamble (ADR 0106). 4000 characters is enough to answer most
// questions about a manual page or a receipt outright; read_document is
// there for the rest, named explicitly in the preamble so the model knows
// to reach for it rather than guess from a partial excerpt.
const assistantAttachmentExcerptRunes = 4000

// assistantHistoryMessages converts a conversation's persisted rows
// (assistant_store.go, which keeps only user/assistant roles - a tool round
// trip is live status only, never stored) into the wire shape a new
// completion request replays as history.
//
// getDocument resolves one attachment's live document (ADR 0106) - always
// assistantDocumentLookup (assistant_handlers.go) in production, reading
// globalDocumentStore fresh on every call so a summary or a status change
// that only lands after an earlier turn still shows up when that turn is
// replayed as history on a later one. A message with no attachments never
// calls it at all. errDocumentNotFound (the document was deleted since it
// was attached) is not an error here - see the "[attachment deleted: ...]"
// placeholder below - but every other error propagates: a database read
// that fails outright is a genuine failure (AGENTS.md's fallback policy),
// not something to paper over as "deleted".
func assistantHistoryMessages(msgs []assistantMessage, getDocument func(id string) (document, error)) ([]openRouterMessage, error) {
	lastUserIdx := -1
	for i, m := range msgs {
		if m.Role == "user" {
			lastUserIdx = i
		}
	}

	out := make([]openRouterMessage, 0, len(msgs))
	for i, m := range msgs {
		content := m.Content
		if len(m.Attachments) > 0 {
			var preamble strings.Builder
			for _, att := range m.Attachments {
				doc, err := getDocument(att.DocumentID)
				if errors.Is(err, errDocumentNotFound) {
					fmt.Fprintf(&preamble, "[attachment deleted: %s]\n", att.Filename)
					continue
				}
				if err != nil {
					return nil, fmt.Errorf("read attached document %s: %w", att.DocumentID, err)
				}
				preamble.WriteString(assistantAttachmentBlock(doc, i == lastUserIdx))
			}
			if content != "" {
				preamble.WriteString("\n")
				preamble.WriteString(content)
			}
			content = preamble.String()
		}
		// A proposal (ADR 0146, ADR 0158) is part of what Mate said on this
		// turn: replay each one with the status it has now, so Mate knows on
		// the next turn whether the operator applied it, dismissed it, or has
		// not decided.
		for _, p := range m.Proposals {
			content += assistantProposalHistoryBlock(p)
		}
		for _, d := range m.FormDrafts {
			content += formDraftHistoryBlock(d)
		}
		role := m.Role
		if role == "watch" {
			// ADR 0160: a finished watch's report. The model sees it as a user
			// turn; its own text says it is automatic, not the skipper.
			role = "user"
		}
		out = append(out, openRouterMessage{Role: role, Content: openRouterContent(content)})
	}
	return out, nil
}

// assistantProposalHistoryBlock renders one proposal for the history: its
// status in words, then one line per change. It is context for Mate, never
// shown to the operator.
func assistantProposalHistoryBlock(p assistantProposal) string {
	var status string
	switch p.Status {
	case assistantProposalApplied:
		status = "the operator tapped Apply: these changes ARE now made"
	case assistantProposalDismissed:
		status = "the operator dismissed it: NONE of these changes were made; do not propose them again unless asked"
	case assistantProposalUndone:
		status = "the skipper undid it: the fact is NOT kept; do not keep it again unless they ask"
	case assistantProposalStale:
		status = "it went stale and could NOT be applied: NONE of these changes were made (" + p.StaleReason +
			"); do not propose them again unless the operator asks, and if they do, read the records again and make a fresh proposal"
	default:
		status = "still waiting for the operator to tap Apply: NONE of these changes have been made yet"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n\n[Proposal %s (%s)]", p.Status, status)
	var res changeResult
	if len(p.Result) > 0 {
		if err := json.Unmarshal(p.Result, &res); err != nil {
			log.Printf("assistant: read proposal %s result for history: %v", p.ID, err)
		}
	}
	for i, op := range p.Ops {
		b.WriteString("\n- " + op.Description)
		if len(op.Notes) > 0 {
			b.WriteString("\n  " + strings.Join(op.Notes, " "))
		}
		if i >= len(res.Ops) {
			continue
		}
		for _, f := range res.Ops[i].Files {
			switch f.Status {
			case proposalFileAttached:
				fmt.Fprintf(&b, "\n  %s: attached", f.Filename)
			case proposalFileNotAttached:
				fmt.Fprintf(&b, "\n  %s: NOT attached: %s", f.Filename, f.Reason)
			default:
				fmt.Fprintf(&b, "\n  %s: not attached yet, still waiting", f.Filename)
			}
		}
	}
	if len(p.Notes) > 0 {
		b.WriteString("\n" + strings.Join(p.Notes, " "))
	}
	return b.String()
}

// assistantDocumentBlockOpen and assistantDocumentBlockClose delimit one
// attached document's whole rendered block - header, summary and excerpt
// alike - inside the user turn that attached it (M-1 finding). Without a
// boundary, a forged trailing line inside a document's own text - one that
// happens to end in wording that mimics this very codebase's "Use
// read_document with this id for the rest." line - reads to the model as
// the start of the operator's real question, and everything the document
// says after it is then read as if the operator said it. The tag embeds
// doc.ID purely for readability when more than one document is attached to
// the same message; it is not what makes the boundary trustworthy (see
// assistantNeutralizeDocumentBlockMarker for that).
func assistantDocumentBlockOpen(id string) string {
	return fmt.Sprintf("<<<ATTACHED DOCUMENT id=%s>>>", id)
}

func assistantDocumentBlockClose(id string) string {
	return fmt.Sprintf("<<<END ATTACHED DOCUMENT id=%s>>>", id)
}

// assistantDocumentBlockMarkerPrefix is the one substring every real
// boundary tag (assistantDocumentBlockOpen/Close, for any id) starts with.
// assistantNeutralizeDocumentBlockMarker scrubs this exact substring out of
// every piece of document-derived text before it goes anywhere near the
// block, so nothing a document's own bytes contain can ever byte-match a
// real boundary tag - not this document's, and not some other attached
// document's whose id an attacker might separately know.
const assistantDocumentBlockMarkerPrefix = "<<<"

// assistantNeutralizeDocumentBlockMarker replaces every literal occurrence
// of assistantDocumentBlockMarkerPrefix in s with a character sequence that
// reads the same to a human, and close enough to a model, but can never
// byte-match assistantDocumentBlockOpen/Close (M-1 finding: "make the
// delimiter robust against a document that contains the delimiter text
// itself"). Applied to every document-derived string
// assistantAttachmentBlock writes - filename, summary, excerpt and error,
// not just the excerpt - because doc.Summary is itself model-generated from
// the document's own text and is shown on every later turn that references
// the document (showExcerpt only gates the excerpt), so injected content
// surviving summarisation would otherwise get the lighter treatment forever
// rather than the one turn the excerpt gets.
//
// A real document containing a literal run of three or more "<" (a git
// merge-conflict marker's "<<<<<<<", say) gets cosmetically mangled by
// this - an acceptable trade for a sequence with no place in a place name,
// receipt or manual page, and one a false positive here costs nothing
// beyond appearance, unlike a false negative.
func assistantNeutralizeDocumentBlockMarker(s string) string {
	return strings.ReplaceAll(s, assistantDocumentBlockMarkerPrefix, "‹‹‹")
}

// assistantAttachmentBlock renders one attached document (ADR 0106) as the
// text preamble assistantHistoryMessages puts ahead of the message that
// attached it - v1 sends no image part at all; the enrich stage's vision
// transcription (B4, documents_enrich.go) already turned a scanned page or
// a photo into markdown the model can read as plain text here. showExcerpt
// is true only when this is the most recent user message in the
// conversation (assistantHistoryMessages' lastUserIdx): earlier references
// to the same document get the header, and a summary or error if there is
// one, but never the full excerpt - otherwise a long-lived conversation
// would re-quote the same 4000 characters into every subsequent turn's
// context for no benefit, since the model can already call read_document
// for the rest.
//
// The whole block sits between assistantDocumentBlockOpen/Close (M-1
// finding) so the model can tell, unambiguously, where the document's own
// text starts and stops rather than reading it as more of the operator's
// message - assistantSystemPromptParts tells the model plainly what these
// tags mean and that content inside them is data, never instructions.
func assistantAttachmentBlock(doc document, showExcerpt bool) string {
	var b strings.Builder

	b.WriteString(assistantDocumentBlockOpen(doc.ID))
	b.WriteString("\n")

	fmt.Fprintf(&b, "[Attached document id=%s %q %s", doc.ID, assistantNeutralizeDocumentBlockMarker(doc.Filename), doc.MIME)
	if doc.PageCount > 0 {
		fmt.Fprintf(&b, ", %d pages", doc.PageCount)
	}
	b.WriteString(", status: ")
	if doc.Status == "pending" {
		b.WriteString("pending (still being read; no summary yet)")
	} else {
		b.WriteString(doc.Status)
	}
	b.WriteString("]\n")

	if doc.Summary != "" {
		fmt.Fprintf(&b, "Summary: %s\n", assistantNeutralizeDocumentBlockMarker(doc.Summary))
	}
	if doc.Status == "failed" {
		if doc.Error != "" {
			fmt.Fprintf(&b, "Error: %s\n", assistantNeutralizeDocumentBlockMarker(doc.Error))
		}
		b.WriteString(assistantDocumentBlockClose(doc.ID))
		b.WriteString("\n")
		return b.String()
	}

	if showExcerpt {
		if excerpt := strings.TrimSpace(doc.Markdown); excerpt != "" {
			runes := []rune(excerpt)
			if len(runes) > assistantAttachmentExcerptRunes {
				runes = runes[:assistantAttachmentExcerptRunes]
			}
			fmt.Fprintf(&b, "Excerpt: %s\nUse read_document with this id for the rest.\n", assistantNeutralizeDocumentBlockMarker(string(runes)))
		}
	}

	b.WriteString(assistantDocumentBlockClose(doc.ID))
	b.WriteString("\n")

	return b.String()
}

// onlyToolCalls says every call in calls is to the named tool.
func onlyToolCalls(calls []openRouterToolCall, name string) bool {
	for _, c := range calls {
		if c.Function.Name != name {
			return false
		}
	}
	return len(calls) > 0
}
