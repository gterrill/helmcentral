package main

import (
	"encoding/json"
	"log"
	"regexp"
	"strings"
	"sync"
)

// The passage-check guard (ADR 0234). On the boat, a southbound question got
// an answer that called a northerly on a 152 degree course a head sea and told
// the operator to set passage limits that were already set, with no call to
// assess_passage_window at all. The prompt already says to call it and was
// ignored, so the run loop checks the draft: an answer that judges the wind
// against the course, or talks about passage limits, without the check having
// run is sent back once. The run loop only knows the generic assistantDraftChecker
// seam; this file is what assistantToolDeps answers it with.
//
// A second trigger (ADR 0243) covers anchorages. Asked about a passage to the
// south end of Thomas Island, whose bay faces south, with a northerly forecast,
// Mate said the tip was exposed to the north and sent the operator to the
// north side. It had not called anchorage_details, which reads the charted
// shoreline and would have said the opposite. A draft that judges an
// anchorage's shelter or exposure without that call, or a get_wind_forecast
// that came back with shelter labels, is sent back the same way. The labels are
// the main fix: get_wind_forecast attaches the shelter itself.
//
// A third trigger covers the water under it. Mate has no depth for an anchorage
// of its own: the only sources are a figure the operator gave in the
// conversation and the depth of a saved place, and anchorage_details reports
// which it used. A draft that states a depth in metres, feet or fathoms for an
// anchorage with neither is sent back.

// The corrective messages sent back with a draft, one per trigger. They go in
// as a user turn labelled as Helmcentral's own check: no other part of the
// loop puts a system message mid-conversation, and some providers reject one
// after an assistant turn or hoist it to the top. Only the limits claim may
// say the limits are set, because that trigger fires only when they are.
const (
	assistantCheckLabelText = "[Helmcentral check, not from the operator]"
	assistantCheckLabel     = assistantCheckLabelText + " "
)

// assistantCheckNotice closes every send-back, once however many triggers fired.
// On 2026-11-03 a model took the check as the operator objecting, apologised for
// a comment it never made, and asked for a destination the operator had already
// given. The notice says who wrote the message, and the correction before it
// still stands. It does not say the operator never saw the draft, since a draft
// can stream before it is withdrawn, and it does not send the model to earlier
// figures, since those are what a correction may be asking it to fetch again.
const assistantCheckNotice = "The operator did not write this message. Do not refer to this message or your earlier draft in your reply. Do not ask the operator for anything they have already told you, such as the destination or departure time: take it from the conversation."

const (
	assistantPassageLimitsClaimInstruction             = "Your draft talks about passage limits without the check having run. The operator's passage limits are set. If the question is whether or when to go, call assess_passage_window for the legs and days under discussion and base the answer on its result. Otherwise remove the statements about the limits."
	assistantPassageRelativeWindInstruction            = "Your draft judges the wind or sea against the course without the check having run. If the question is whether or when to go, call assess_passage_window for the legs and days under discussion and base any ahead, abeam or astern judgement on its sectors. Otherwise take the angle only from get_wind_forecast's rel_wind and rel_wave labels, called with course_deg, or remove those statements."
	assistantPassageLimitsClaimCheckFailedInstruction  = "Your draft talks about passage limits, and the passage check failed this run. Do not call assess_passage_window again with the same arguments: it will fail the same way. Say the check could not run, and remove the statements about the limits."
	assistantPassageRelativeWindCheckFailedInstruction = "Your draft judges the wind or sea against the course, and the passage check failed this run. Do not call assess_passage_window again with the same arguments: it will fail the same way. Say the check could not run, and take the angle only from get_wind_forecast's rel_wind and rel_wave labels, called with course_deg, or remove those statements."
	assistantAnchorageDepthLead                        = "Your draft states a water depth for an anchorage that has no source. " + ruleDepth
	assistantAnchorageDepthInstruction                 = assistantAnchorageDepthLead + " If the operator gave the figure, call anchorage_details with it as depth_m and base the answer on its result. Otherwise remove the depth."
	assistantAnchorageDepthNoToolInstruction           = assistantAnchorageDepthLead + " The anchorage tool cannot run here, so state a depth only if the operator gave you the figure in this conversation (say it is theirs) or you read it from a tool result this turn, such as the boat's depth sounder (say where it is from). Otherwise remove the depth and say the depth there is unknown, because Helmcentral holds no charted depth."
	assistantAnchorageShelterInstruction               = "Your draft judges shelter or exposure to the wind without the shoreline check having run. If the statements are about an anchorage, call anchorage_details with its position (a position the skipper gave, else from find_places, or the boat's position if it is where you are now) and when the boat arrives, and base the judgement on its sheltered, partly sheltered and exposed arcs compared against the forecast wind direction. Otherwise remove the statements about shelter and exposure."
)

var (
	// passageLimitsClaimRE matches an answer that tells the operator to set
	// passage limits, or says they are not set.
	passageLimitsClaimRE = regexp.MustCompile(`(?i)(\bset\b[^.\n]{0,60}passage limits|passage limits[^.\n]{0,40}\b(not set|aren'?t set|isn'?t set|unset|not been set|haven'?t been set)|\b(haven'?t|have not|don'?t have|do not have|without)\s+(set\s+|yet\s+|any\s+|your\s+)*passage limits)`)

	// passageRelativeWindRE matches wind or sea described relative to the
	// boat's course.
	passageRelativeWindRE = regexp.MustCompile(`(?i)(\bbow[- ]quarter|\bhead[- ]quarter|\b(stern|following) quarter|\bon (the|your) (bow|beam|quarter|nose|stern)\b|\b(head|beam|quartering|stern)\s+(sea|seas|wind|winds|swell)\b|\b(a|have|get|got|with|expect|expecting)\s+following\s+(sea|seas|wind|winds|swell)\b|\bheadwind|\bbeam reach|\bbroad reach|\bdead run\b|\bastern\b)`)

	// passageWindOrSeaRE matches a word that names wind or sea. A relative
	// term alone ("astern", "on the beam") is ordinary boat-handling or
	// target talk, so a sentence counts only when it also names wind or sea.
	passageWindOrSeaRE = regexp.MustCompile(`(?i)(wind|breeze|\bseas?\b|swell|\bwaves?\b|chop|gust|\w+erly\b|nor'?easter|sou'?wester)`)

	// anchorageShelterRE matches a shelter or exposure judgement. Bare
	// "sheltered" is left out: "the sheltered marina" is a description, not a
	// judgement against a wind.
	anchorageShelterRE = regexp.MustCompile(`(?i)(\bexposed (to|in|from)\b|\b(sheltered|untenable) in\b|\bshelter in\b|\bgood shelter\b|\bexposure to\b|\bopen to\b|\b(in|into|under) the lee of\b|\bsheltered from\b|\bshelter from\b|\bshelter against\b|\bprotected from\b|\bprotection from\b|\blee shore\b|\broadstead\b|\b(well|poorly|badly|fully|partly)[- ](sheltered|protected)\b|\bunsheltered\b)`)

	// anchorageDirectionRE matches a compass point or wind named in words, so
	// a sentence counts only when the shelter word is set against a wind or a
	// direction. The abbreviations are case-sensitive.
	anchorageDirectionRE = regexp.MustCompile(`(?i:\b(north|south|east|west)\w*|\bwinds?\b|\bbreezes?\b|\btrades?\b|\bswells?\b|\bblow(s|ing|n)?\b|nor'?easter|sou'?wester)|\b(N|NNE|NE|ENE|E|ESE|SE|SSE|S|SSW|SW|WSW|W|WNW|NW|NNW)\b`)

	// anchorageDepthFigureRE matches a depth-sized figure with a unit.
	anchorageDepthFigureRE = regexp.MustCompile(`(?i)\b\d+(?:[.,]\d+)?\s*(?:m|metres?|meters?|ft|feet|foot|fathoms?|fm)\b`)

	// anchorageDepthWordRE matches the words that make a figure a water depth.
	// A bare "charted" is left out: "a mooring charted at 12 m" is a vessel size.
	anchorageDepthWordRE = regexp.MustCompile(`(?i)\b(depths?|deep(?:er|est)?|shoal(?:s|ed|er|est)?|shallow(?:er|est)?|soundings?|fathoms?|of water|water depth|under (?:the|your|her) keel|below (?:the )?keel)\b`)

	// anchorageAnchorInRE matches the common phrasing that needs no depth word:
	// "anchored in 5 m", "anchor in 12 feet", "drop the anchor in 3 fathoms".
	// The figure must follow "in" directly, so "anchored in the bay, 5 m from
	// the reef" and a mooring size do not match.
	anchorageAnchorInRE = regexp.MustCompile(`(?i)\banchor(?:ed|ing)?\s+in\s+(?:about\s+|around\s+|roughly\s+|some\s+)?\d+(?:[.,]\d+)?\s*(?:m|metres?|meters?|ft|feet|foot|fathoms?|fm)\b`)

	// anchorageWordRE matches the places a depth is being given for.
	anchorageWordRE = regexp.MustCompile(`(?i)\b(anchor\w*|bay|cove|bight|inlet|moorings?|roadstead|holding|swing\w*)\b`)

	// passageSentenceSplitRE splits a draft at sentence ends and newlines,
	// leaving decimals such as "1.4 m" whole.
	passageSentenceSplitRE = regexp.MustCompile(`[.!?]+(\s|$)|\n`)
)

// anySentenceMatchesAll reports whether any one sentence matches every
// expression. The expressions are tried in the order given, so the cheapest
// goes first.
func anySentenceMatchesAll(sentences []string, res ...*regexp.Regexp) bool {
	for _, sentence := range sentences {
		matched := true
		for _, re := range res {
			if !re.MatchString(sentence) {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

// judgesRelativeWind reports whether any sentence both describes something
// relative to the boat and names wind or sea.
func judgesRelativeWind(sentences []string) bool {
	return anySentenceMatchesAll(sentences, passageRelativeWindRE, passageWindOrSeaRE)
}

// statesAnchorageDepth reports whether any sentence gives a depth figure for
// an anchorage: a figure with a length unit, a depth word and anchorage
// wording together, or "anchor in <figure>" on its own. A vessel size, a tide range or a distance does not carry a
// depth word, and a depth word with no figure is not a figure.
func statesAnchorageDepth(sentences []string) bool {
	return anySentenceMatchesAll(sentences, anchorageDepthFigureRE, anchorageDepthWordRE, anchorageWordRE) ||
		anySentenceMatchesAll(sentences, anchorageAnchorInRE)
}

// judgesAnchorageShelter reports whether any sentence both judges shelter or
// exposure and names a wind or a direction.
func judgesAnchorageShelter(sentences []string) bool {
	return anySentenceMatchesAll(sentences, anchorageShelterRE, anchorageDirectionRE)
}

// checkDraftTriggers makes assistantToolDeps an assistantDraftChecker. It names
// what in a draft answer needs the passage check, as a list, or returns none
// when the draft is fine as it stands. A caller that needs one string (the log
// and the stored check_trigger) joins the list with " and ":
//
//   - "passage limits claim": the draft talks of setting limits that are set,
//     and assess_passage_window did not run this run (it is the only source
//     that says the limits are unset). A failed run of it whose error names
//     the passage limits excuses the claim, since the error is the fix.
//   - "relative wind": the draft judges wind or sea against the course, and
//     neither assess_passage_window nor a get_wind_forecast that returned
//     rel_wind or rel_wave labels ran this run.
//
// A get_plans result that carries a verdict for a leg is the same check run by
// the same code (ADR 0289), and satisfies both.
//
// The passage triggers are off when assess_passage_window is not on offer.
// Unreadable limits skip the claim check (it would be a guess) and log why.
//
// A third trigger stands apart from those two:
//
//   - "anchorage shelter": the draft judges an anchorage's shelter or exposure
//     against a wind or direction, and anchorage_details did not run this
//     run, and no get_wind_forecast result carried shelter_summary. It is on
//     when the tool could run here (the install has an Offline
//     coastline reader; whether the coastline is switched on is not read per
//     draft), whether or not assess_passage_window ran.
//
// A last one, "proposal card claim", is about the card under the reply: see
// checkCardDraft.
//
// A draft that hits more than one trigger gets one message carrying each
// correction, since the run loop sends a draft back only once.
func (d assistantToolDeps) checkDraftTriggers(draft string, run mateRunRecord) (found []string, instruction string) {
	var triggers, instructions []string
	sentences := passageSentenceSplitRE.Split(draft, -1)
	// Whether anchorage_details can run here reads settings, so it is worked
	// out at most once per reply, and only for a draft that reaches it.
	armed := sync.OnceValue(d.anchorageToolArmed)
	if t, i := d.checkPassageDraft(draft, sentences, run); t != "" {
		triggers, instructions = append(triggers, t), append(instructions, i)
	}
	if t, i := d.checkShelterDraft(sentences, run, armed); t != "" {
		triggers, instructions = append(triggers, t), append(instructions, i)
	}
	if t, i := d.checkDepthDraft(sentences, run, armed); t != "" {
		triggers, instructions = append(triggers, t), append(instructions, i)
	}
	if t, i := d.checkComfortDraft(sentences, run); t != "" {
		triggers, instructions = append(triggers, t), append(instructions, i)
	}
	if t, i := checkCardDraft(draft, run); t != "" {
		triggers, instructions = append(triggers, t), append(instructions, i)
	}
	if len(triggers) == 0 {
		return nil, ""
	}
	return triggers, assistantCheckLabel + strings.Join(instructions, " Also: ") + " " + assistantCheckNotice
}

// forecastDeliveredShelter reports whether a get_wind_forecast result carries
// shelter labels. Only a forecast that read the coastline sets shelter_summary:
// a failed call, shelter_unavailable and open water all leave it out.
func forecastDeliveredShelter(result string) bool {
	var r struct {
		ShelterSummary string `json:"shelter_summary"`
	}
	return json.Unmarshal([]byte(result), &r) == nil && r.ShelterSummary != ""
}

// shelterArmed reports whether the coastline is switched on. A coastline the
// operator turned off cannot be read, so sending a draft back to read it would
// only send Mate to a tool that says it is off. An unreadable setting disarms
// the check too, and is logged.
func (d assistantToolDeps) shelterArmed() bool {
	r := d.offlineCoastline()
	if r == nil || r.Enabled == nil {
		return false
	}
	on, err := r.Enabled()
	if err != nil {
		log.Printf("assistant: anchorage shelter check skipped: could not read the Offline coastline setting: %v", err)
		return false
	}
	return on
}

// anchorageToolArmed says whether anchorage_details can run here, so a draft
// can be sent to it: the tool is on offer and the Offline coastline it needs is
// on.
func (d assistantToolDeps) anchorageToolArmed() bool {
	return mateToolAvailable(d, mateToolAnchorageDetails.name) && d.offlineCoastline != nil && d.shelterArmed()
}

// depthSourced reports whether this run produced a depth to state: an
// anchorage_details result whose depth section is known (a saved place's or the
// operator's), or a tool call that carried a depth_m argument and ran, which is
// the operator's figure being passed on or saved. The checker cannot see the
// conversation, so it trusts the argument; the tool's description restricts it.
func depthSourced(run mateRunRecord) bool {
	for _, c := range run {
		if !c.ok() {
			continue // the call errored or did not run
		}
		// A null or a word is the model leaving the figure out, not a depth.
		// The figure can sit deep in the arguments: propose_changes puts it
		// in operations[].fields.
		if c.hasNumber("depth_m") {
			return true
		}
		if c.call.Function.Name != mateToolAnchorageDetails.name {
			continue
		}
		var r struct {
			Depth struct {
				Known bool `json:"known"`
			} `json:"depth"`
		}
		if json.Unmarshal([]byte(c.result), &r) == nil && r.Depth.Known {
			return true
		}
	}
	return false
}

// readOwnDepth reports whether a call that ran read the boat's own depth: the
// Depth & Tide tile with a depth in its snapshot, or the vessel status with a
// depth reading or an Anchor Watch low-water check that worked from one.
func readOwnDepth(c mateRunCall) bool {
	if !c.ok() {
		return false
	}
	switch c.call.Function.Name {
	case mateToolShowTile.name:
		var r mateTileResult
		if json.Unmarshal([]byte(c.result), &r) != nil || r.Tile != "depth-tide" {
			return false
		}
		var snap map[string]any
		if json.Unmarshal(r.Snapshot, &snap) != nil {
			return false
		}
		_, ok := snap["depth_m"].(float64)
		return ok
	case mateToolGetVesselStatus.name:
		var r vesselStatusResult
		if json.Unmarshal([]byte(c.result), &r) != nil {
			return false
		}
		if r.Surroundings.Depth.Value != nil {
			return true
		}
		lw := r.Boat.Anchor.LowWater
		return lw != nil && lw.DepthNow != nil && lw.DepthNow.Value != nil
	}
	return false
}

// askedAboutAnotherPlace reports whether a call that ran this run was about
// somewhere other than the boat's own position, so a depth in the draft may be
// that place's. The calls chosen: the place and marina lookups, the anchorage
// check, saving a place, tidal departures, route distance, the passage tools,
// the documents, web search and the plans (they bring in other places'
// depths), and the tide and wind forecasts when the call names coordinates (without them
// they read the boat's own position).
func askedAboutAnotherPlace(run mateRunRecord) bool {
	for _, c := range run {
		if !c.ok() {
			continue
		}
		switch c.call.Function.Name {
		case mateToolFindPlaces.name, mateToolMarinaDetails.name, mateToolAnchorageDetails.name, mateToolSavePlace.name,
			mateToolPlanTidalDeparture.name, mateToolRouteDistance.name, mateToolAssessPassageWindow.name, mateToolEstimatePassage.name,
			mateToolReadDocument.name, mateToolSearchDocuments.name, mateToolSearchWeb.name, mateToolGetPlans.name:
			return true
		case mateToolGetTides.name, mateToolGetWindForecast.name:
			if c.hasNumber("lat") || c.hasNumber("lon") {
				return true
			}
		}
	}
	return false
}

// boatsOwnDepthSources reports whether the run read the boat's own depth and
// asked about no other place. Then a depth in the draft is taken to be the depth
// where the boat is.
//
// This is a known gap, accepted: the check cannot tell which place a figure in
// the draft is about. "Bay X has 4 m of water" passes after a plain
// get_vessel_status when no place call ran. Matching figures to the ones the
// read returned was tried and dropped as too fragile (ADR 0272).
func boatsOwnDepthSources(run mateRunRecord) bool {
	read := false
	for _, c := range run {
		if readOwnDepth(c) {
			read = true
			break
		}
	}
	return read && !askedAboutAnotherPlace(run)
}

// checkDepthDraft is the "anchorage depth" trigger.
func (d assistantToolDeps) checkDepthDraft(sentences []string, run mateRunRecord, armed func() bool) (trigger, instruction string) {
	if !statesAnchorageDepth(sentences) || depthSourced(run) {
		return "", ""
	}
	if boatsOwnDepthSources(run) {
		return "", ""
	}
	if !armed() {
		// anchorage_details cannot run, whatever the reason (not offered, no
		// Offline coastline, coastline off or unreadable). A depth with no
		// source is as wrong without the tool, and an invented one must never
		// reach the operator, so the guard is not narrowed to one cause. Send
		// nothing to the tool. The checker cannot see the conversation, so a
		// figure the operator gave still costs one send-back; the second
		// answer wins and the instruction says to keep it as theirs.
		return "anchorage depth", assistantAnchorageDepthNoToolInstruction
	}
	return "anchorage depth", assistantAnchorageDepthInstruction
}

// checkShelterDraft is the "anchorage shelter" trigger.
func (d assistantToolDeps) checkShelterDraft(sentences []string, run mateRunRecord, armed func() bool) (trigger, instruction string) {
	if !judgesAnchorageShelter(sentences) || !armed() {
		return "", ""
	}
	if len(run.succeeded(mateToolAnchorageDetails.name)) > 0 {
		return "", ""
	}
	for _, c := range run.succeeded(mateToolGetWindForecast.name) {
		if forecastDeliveredShelter(c.result) {
			return "", ""
		}
	}
	return "anchorage shelter", assistantAnchorageShelterInstruction
}

// checkPassageDraft is the two passage triggers. A call that errored or never
// ran has told Mate nothing, so only calls that ran count, with one exception:
// a failed assess_passage_window whose error names the passage limits carries
// the operator's fix, and Mate may relay it. After any failure the send-back
// must not point Mate at the call again, since the same call fails the same
// way.
func (d assistantToolDeps) checkPassageDraft(draft string, sentences []string, run mateRunRecord) (trigger, instruction string) {
	if !mateToolAvailable(d, mateToolAssessPassageWindow.name) {
		return "", ""
	}
	// A plan's own verdicts are the same check, run by the same code, for the
	// legs of the plan (ADR 0289).
	checked := false
	for _, c := range run.succeeded(mateToolGetPlans.name) {
		checked = checked || plansDeliveredVerdicts(c.result)
	}
	checkFailed, limitsFix := false, false
	for _, c := range run.named(mateToolAssessPassageWindow.name) {
		if c.ok() {
			checked = true
			continue
		}
		checkFailed = true
		limitsFix = limitsFix || strings.Contains(c.err, "Passage limits")
	}
	if checked {
		return "", ""
	}
	angled := false
	for _, c := range run.succeeded(mateToolGetWindForecast.name) {
		angled = angled || forecastDeliveredAngle(c.result)
	}
	switch {
	case passageLimitsClaimRE.MatchString(draft) && d.limitsAreSet() && !limitsFix:
		if checkFailed {
			return "passage limits claim", assistantPassageLimitsClaimCheckFailedInstruction
		}
		return "passage limits claim", assistantPassageLimitsClaimInstruction
	case !angled && judgesRelativeWind(sentences):
		if checkFailed {
			return "relative wind", assistantPassageRelativeWindCheckFailedInstruction
		}
		return "relative wind", assistantPassageRelativeWindInstruction
	}
	return "", ""
}

// plansDeliveredVerdicts reports whether a get_plans result carries a verdict
// for at least one leg. A leg with only a note (no forecast yet, not routed) was
// not judged, and a list of plans with no plan in full judged nothing.
func plansDeliveredVerdicts(result string) bool {
	var r struct {
		Plan *struct {
			Legs []struct {
				Verdict string `json:"verdict"`
			} `json:"legs"`
		} `json:"plan"`
	}
	if json.Unmarshal([]byte(result), &r) != nil || r.Plan == nil {
		return false
	}
	for _, l := range r.Plan.Legs {
		switch l.Verdict {
		case "go", "marginal", "no_go":
			return true
		}
	}
	return false
}

// forecastDeliveredAngle reports whether a get_wind_forecast result carries a
// rel_wind or rel_wave label. The host leaves them out when the course was not
// given or the wind or wave direction is unknown, so asking for a course is not
// enough.
func forecastDeliveredAngle(result string) bool {
	var r struct {
		Days []struct {
			RelWindPrevailing string `json:"rel_wind_prevailing"`
		} `json:"days"`
		Hourly []struct {
			RelWind string `json:"rel_wind"`
			RelWave string `json:"rel_wave"`
		} `json:"hourly"`
	}
	if json.Unmarshal([]byte(result), &r) != nil {
		return false
	}
	for _, d := range r.Days {
		if d.RelWindPrevailing != "" {
			return true
		}
	}
	for _, h := range r.Hourly {
		if h.RelWind != "" || h.RelWave != "" {
			return true
		}
	}
	return false
}

// limitsAreSet reports whether any sector has a no-go wind, the test
// assess_passage_window itself applies before it will judge anything, read
// fresh. False when the limits cannot be read, and the reason is logged.
func (d assistantToolDeps) limitsAreSet() bool {
	if d.passageLimits == nil {
		return false
	}
	l, err := d.passageLimits()
	if err != nil {
		log.Printf("assistant: passage-check guard: passage limits unreadable, claim check skipped: %v", err)
		return false
	}
	return l.anyWindNoGo()
}
