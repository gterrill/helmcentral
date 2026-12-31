package main

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Mate names Inbox files by the start of their id (ADR 0326): a model that has
// to copy a 36-character id gets one wrong now and then.

// inboxShortIDLen is the shortest id Mate is given, and as much of an id as has
// to be right.
const inboxShortIDLen = 8

// shortInboxIDs is each id cut to inboxShortIDLen, or to as much longer as
// tells it from the others.
func shortInboxIDs(ids []string) map[string]string {
	out := make(map[string]string, len(ids))
	for _, id := range ids {
		n := min(inboxShortIDLen, len(id))
		for n < len(id) && slices.ContainsFunc(ids, func(other string) bool { return other != id && strings.HasPrefix(other, id[:n]) }) {
			n++
		}
		out[id] = id[:n]
	}
	return out
}

// resolveInboxID is the waiting file given names: the exact id, else the one
// file whose id starts with the same inboxShortIDLen characters. Where several
// start that way, given has to be the start of exactly one of them, which is
// what shortInboxIDs hands out for them.
func resolveInboxID(ids []string, given string) (string, bool) {
	if slices.Contains(ids, given) {
		return given, true
	}
	if len(given) < inboxShortIDLen {
		return "", false
	}
	starting := func(prefix string) []string {
		var out []string
		for _, id := range ids {
			if strings.HasPrefix(id, prefix) {
				out = append(out, id)
			}
		}
		return out
	}
	found := starting(given[:inboxShortIDLen])
	if len(found) > 1 {
		found = starting(given)
	}
	if len(found) != 1 {
		return "", false
	}
	return found[0], true
}

// inboxIDs is the ids of items, in their order.
func inboxIDs(items []inboxItem) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.ID
	}
	return out
}

// newestInboxFirst orders items as Mate is told them.
func newestInboxFirst(items []inboxItem) {
	sort.SliceStable(items, func(i, j int) bool { return items[i].CreatedMs > items[j].CreatedMs })
}

// noSuchInboxFile is what Mate is told about an id that names no waiting file:
// the ids it can use. items are newest first.
func noSuchInboxFile(items []inboxItem) string {
	if len(items) == 0 {
		return "no waiting file has that id: nothing is waiting in the Inbox"
	}
	short := shortInboxIDs(inboxIDs(items))
	var names []string
	for _, it := range items[:min(len(items), readInboxListCap)] {
		names = append(names, fmt.Sprintf("%s (%s)", short[it.ID], it.Filename))
	}
	out := "no waiting file has that id. Waiting: " + strings.Join(names, ", ")
	if older := len(items) - len(names); older > 0 {
		out += fmt.Sprintf(", and %d older", older)
	}
	return out
}

// waitingInboxFiles is every waiting file's id and name, newest first, read
// through q.
func waitingInboxFiles(q sqlQueryer) ([]inboxItem, error) {
	rows, err := q.Query(`SELECT id, filename FROM inbox_items ORDER BY created_ms DESC, id`)
	if err != nil {
		return nil, fmt.Errorf("list inbox: %w", err)
	}
	defer rows.Close()
	var out []inboxItem
	for rows.Next() {
		var it inboxItem
		if err := rows.Scan(&it.ID, &it.Filename); err != nil {
			return nil, fmt.Errorf("list inbox: %w", err)
		}
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list inbox: %w", err)
	}
	return out, nil
}

// resolveInboxFileIDs writes the full id over each id Mate gave a file by,
// before anything compares or stores them. One that names no file is left for
// the dry run to refuse.
func resolveInboxFileIDs(store *inboxStore, ops []changeOp) error {
	items, err := store.List()
	if err != nil {
		return err
	}
	ids := inboxIDs(items)
	for _, op := range ops {
		given := opInboxIDs(op.Fields[inboxFileIDs])
		// A list holding something other than ids is left to be refused.
		if list, ok := op.Fields[inboxFileIDs].([]any); !ok || len(given) != len(list) {
			continue
		}
		full := make([]any, len(given))
		for i, id := range given {
			if found, ok := resolveInboxID(ids, strings.TrimSpace(id)); ok {
				id = found
			}
			full[i] = id
		}
		op.Fields[inboxFileIDs] = full
	}
	return nil
}
