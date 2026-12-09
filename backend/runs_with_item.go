package main

import "time"

// runs_with_item.go reads the running state of an item from the live snapshot
// and says which sources belong to a part that runs with an item that is off
// (ADR 0314, PR 7b). The judgement itself is itemRunning in quiet_items.go.

// runsWithProfileIDs is the loaded profiles whose runs_with_item is true. A
// profile that is missing or failed to load is not in it, so its items count as
// flag false.
func runsWithProfileIDs() map[string]bool {
	profiles, _ := engineProfiles()
	var ids map[string]bool
	for _, p := range profiles {
		if profileRunsWithItem(p) {
			if ids == nil {
				ids = map[string]bool{}
			}
			ids[p.ID] = true
		}
	}
	return ids
}

// anyRunsWithPart reports whether any item is a part of another and runs with
// it, so a caller can skip the snapshot reads when none is.
func anyRunsWithPart(refs []equipmentRef, runsWith map[string]bool) bool {
	for _, ref := range refs {
		if ref.PartOf != "" && runsWith[ref.ProfileID] {
			return true
		}
	}
	return false
}

// snapshotRunningInput reads what itemRunning needs from the live snapshot: the
// engines' states, a generator's state and its AC meter's real power. A leaf
// whose device is quiet reads as absent, so a stale "running" or a stale 1800 W
// is never taken for a reading. health is the full source list.
func snapshotRunningInput(snapshot *signalKSnapshot, health []sourceHealth, now time.Time, streamAge time.Duration) runningInput {
	return snapshotRunningInputWith(snapshot, health, now, streamAge, func() map[string]engineStateInfo {
		return engineStates(health, now, streamAge)
	})
}

// snapshotRunningInputWith is snapshotRunningInput with the engine states
// supplied, for a caller that has them already. They are asked for only once the
// feed is known to be live.
func snapshotRunningInputWith(snapshot *signalKSnapshot, health []sourceHealth, now time.Time, streamAge time.Duration, engineStateOf engineStateFunc) runningInput {
	// A dead feed is not a parent switching off or a generator stopping: nothing
	// is claimed at all, as engineStates does.
	if streamAge > silentSourceStreamMaxAge {
		return runningInput{}
	}
	quiet := map[string]bool{}
	for _, q := range quietSources(health, now, streamAge, nil) {
		quiet[q.Source] = true
	}
	view := snapshot.liveSelfTelemetry(now)
	// usable: a reading is present, its device is not quiet, and it arrived
	// within silentSourceQuietFor. quietSources leaves out a device not yet
	// watched, so the age is checked here too.
	usable := func(sample telemetrySample) bool {
		if !sample.Present || quiet[sample.Source] {
			return false
		}
		if sample.Received.IsZero() {
			return false
		}
		return now.Sub(sample.Received) <= silentSourceQuietFor
	}
	return runningInput{
		Engines: engineStateOf(),
		GeneratorState: func(source string) (string, bool) {
			sample := view.Sample(source + ".state")
			text, isText := sample.Value.(string)
			if !isText || !usable(sample) {
				return "", false
			}
			return text, true
		},
		RealPower: func(source string) (float64, bool) {
			for _, suffix := range sourceSignatures[sourceAC].leaves {
				sample := view.Sample(source + "." + suffix)
				if !usable(sample) {
					continue
				}
				if w, ok := numericTelemetryValue(sample.Value); ok {
					return w, true
				}
			}
			return 0, false
		},
	}
}

// runsWithPartsOff lists every source held by an item that runs with its
// parent while the parent is off, as a set. A rule on a reading under one of
// these reads as the engine-off state the Engine Cluster tile shows, so a
// threshold or stale rule does not fire on a part that is switched off with its
// item. The parent running, or its running unknown, adds nothing.
func runsWithPartsOff(refs []equipmentRef, runsWith map[string]bool, run runningInput) map[string]bool {
	if !anyRunsWithPart(refs, runsWith) {
		return nil
	}
	running := partsParentRunning(refs, runsWith, run)
	// Keyed by source: equipment_sources.source is UNIQUE, so no two items hold
	// the same source and muting a part's sources mutes nothing else. Its extra
	// sources (a temperature sensor) are muted with it, on purpose.
	var off map[string]bool
	for _, ref := range refs {
		if ref.PartOf == "" || !runsWith[ref.ProfileID] || running[ref.PartOf] != runOff {
			continue
		}
		for _, group := range ref.heldGroups() {
			if source := ref.sourceIn(group); source != "" {
				if off == nil {
					off = map[string]bool{}
				}
				off[source] = true
			}
		}
	}
	return off
}

// partsOffFor is runsWithPartsOff over the live snapshot. engineStateOf is the
// caller's engine states for this build, so they are not worked out twice. If the
// equipment cannot be read it logs once and reports none: every alarm rule and
// gauge value then reads as it did before the part's item was known, never as a
// part that is off.
func partsOffFor(snapshot *signalKSnapshot, now time.Time, engineStateOf engineStateFunc) map[string]bool {
	refs, err := quietItemRefs()
	noteVesselRead("runs-with parts", err, "could not read the equipment items, alarm rules and gauge values on parts that run with an item read as before: %v")
	if err != nil {
		return nil
	}
	runsWith := runsWithProfileIDs()
	if !anyRunsWithPart(refs, runsWith) {
		return nil
	}
	health := sourceHealthFor(snapshot, snapshot.selfContext())
	_, lastMessage := snapshot.status()
	return runsWithPartsOff(refs, runsWith, snapshotRunningInputWith(snapshot, health, now, now.Sub(lastMessage), engineStateOf))
}
