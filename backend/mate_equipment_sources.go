package main

import (
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"
)

// Mate may set an equipment item's sources, with the checks the item page runs
// and one more of its own: a source Mate sets must be one the boat reports or
// Helmcentral has seen, never a guess. Mate never takes a source from another
// item; the operator moves it on that item's page.

// snapshotSources reads the sources map out of a record snapshot's fields.
// It fails on a value that is not a map of text, so a malformed map is never
// read as a partial one.
func snapshotSources(v any) (map[string]string, error) {
	out := map[string]string{}
	if v == nil {
		return out, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// mapMateEquipmentError is mapInventoryError with the taken-source refusal
// worded for Mate: it names the other item and says where the operator moves
// the source.
func mapMateEquipmentError(err error) error {
	var taken *equipmentSourceTakenError
	if errors.As(err, &taken) {
		return fieldErr("sources", "%s is already on %q. Mate can't take a source from another item: move it on that item's page.", taken.Source, taken.ItemName)
	}
	return mapInventoryError(err)
}

// mateSourcesSeen refuses each source in given that differs from the item's
// stored one unless the boat reports it or Helmcentral has seen it. A group
// Discovery lists is judged by sourceListed, Discovery's own rule; a switch is
// judged by whether SignalK reports its state. Whether a switch takes commands
// is not asked: the item page accepts one that does not. With no SignalK data
// at all it refuses, saying so.
func mateSourcesSeen(stored, given map[string]string) error {
	var changed []string
	for _, source := range given {
		source = strings.TrimSpace(source)
		if source == "" {
			continue
		}
		group, _, ok := parseSource(source)
		if ok && strings.TrimSpace(stored[string(group)]) == source {
			continue
		}
		changed = append(changed, source)
	}
	if len(changed) == 0 {
		return nil
	}
	sort.Strings(changed)

	noData := fieldErr("sources", "Helmcentral has no SignalK data, so it can't check that %s is on the boat. Ask the operator to set it on the item page.", changed[0])
	snapshot := globalSignalKSnapshot
	if snapshot == nil {
		return noData
	}
	telemetry := snapshot.liveSelfTelemetry(time.Now().UTC())
	if !telemetry.HasSelf() {
		return noData
	}
	record := currentSourceRecord()
	live := discoveredInstances(telemetry, telemetry.Paths())

	for _, source := range changed {
		group, instance, ok := parseSource(source)
		if !ok {
			continue // the format check has already refused it
		}
		if group == sourceSwitch {
			if !telemetry.Sample(source + ".state").Present {
				return fieldErr("sources", "%s isn't reported by SignalK as a switch. Find the switch with a tool first and use only one it lists.", source)
			}
			continue
		}
		if !sourceListed(telemetry, record, group, instance, slices.Contains(live[group], instance)) {
			return fieldErr("sources", "%s isn't reported by the boat, and Helmcentral hasn't seen it. Find it with a tool first and use only a source it lists.", source)
		}
	}
	return nil
}
