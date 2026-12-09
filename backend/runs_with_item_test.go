package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// PR 7b (ADR 0314): a profile says whether its items run with the larger item
// they are part of.

func runsWithDoc(kind, flag string) string {
	return `{"schema_version":1,"kind":"` + kind + `","id":"generic.` + kind + `","name":"T","runs_with_item":` + flag + `}`
}

func TestRunsWithItemIsAcceptedOnEveryKindAndRefusedWhenNotABoolean(t *testing.T) {
	for _, def := range equipmentKinds {
		kind := def.ID
		p, err := parseProfileDocument([]byte(runsWithDoc(kind, "true")))
		if err != nil {
			t.Errorf("%s: %v", kind, err)
			continue
		}
		if !profileRunsWithItem(p) {
			t.Errorf("%s: true should read true", kind)
		}
		if _, err := parseProfileDocument([]byte(runsWithDoc(kind, `"yes"`))); err == nil {
			t.Errorf("%s: a non-boolean must be refused", kind)
		}
	}
}

func TestProfileRunsWithItemReadsTrueOnlyWhenTheFieldIsTrue(t *testing.T) {
	yes, no := true, false
	if profileRunsWithItem(engineProfile{Kind: profileKindAlternator}) {
		t.Error("an absent field reads false")
	}
	if profileRunsWithItem(engineProfile{RunsWithItem: &no}) {
		t.Error("false reads false")
	}
	if !profileRunsWithItem(engineProfile{RunsWithItem: &yes}) {
		t.Error("true reads true")
	}
}

func TestSeedSetsRunsWithItemOnGenericAlternatorOnly(t *testing.T) {
	newTestProfileStore(t)
	loadEngineProfiles()
	profiles, problems := engineProfiles()
	if len(problems) != 0 {
		t.Fatalf("%+v", problems)
	}
	for id, p := range genericProfilesIn(profiles) {
		want := id == "generic.alternator"
		if profileRunsWithItem(p) != want {
			t.Errorf("%s: runs with item %v, want %v", id, profileRunsWithItem(p), want)
		}
		if !want && p.RunsWithItem != nil {
			t.Errorf("%s must carry no key", id)
		}
	}
}

func storedProfileBody(t *testing.T, store *profileStore, id string) map[string]json.RawMessage {
	t.Helper()
	var body string
	if err := store.ds.db.QueryRow(`SELECT body FROM equipment_profiles WHERE id = ?`, id).Scan(&body); err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestStartupAddsRunsWithItemToAnExistingGenericAlternatorThatLacksIt(t *testing.T) {
	store := newTestProfileStore(t)
	const old = `{"schema_version":1,"kind":"alternator","id":"generic.alternator","name":"Alternator","notes":"mine"}`
	if _, err := store.ds.db.Exec(`UPDATE equipment_profiles SET body = ? WHERE id = 'generic.alternator'`, old); err != nil {
		t.Fatal(err)
	}
	forgetRunsWithUpdate(t, store)
	if err := seedGenericProfiles(store.ds.db); err != nil {
		t.Fatal(err)
	}
	body := storedProfileBody(t, store, "generic.alternator")
	if string(body["runs_with_item"]) != "true" {
		t.Fatalf("key not added: %v", body)
	}
	if string(body["notes"]) != `"mine"` {
		t.Fatalf("the operator's other keys must stay: %v", body)
	}
	if _, bad := storedProfileBody(t, store, "generic.engine")["runs_with_item"]; bad {
		t.Fatal("other kinds carry no key")
	}
}

func TestStartupUpdateKeepsAnExplicitFalseAndIsIdempotent(t *testing.T) {
	store := newTestProfileStore(t)
	const mine = `{"schema_version":1,"kind":"alternator","id":"generic.alternator","name":"Alternator","runs_with_item":false}`
	if _, err := store.ds.db.Exec(`UPDATE equipment_profiles SET body = ? WHERE id = 'generic.alternator'`, mine); err != nil {
		t.Fatal(err)
	}
	forgetRunsWithUpdate(t, store)
	for i := 0; i < 2; i++ {
		if err := seedGenericProfiles(store.ds.db); err != nil {
			t.Fatal(err)
		}
		if got := string(storedProfileBody(t, store, "generic.alternator")["runs_with_item"]); got != "false" {
			t.Fatalf("run %d: an explicit false must stay, got %s", i, got)
		}
	}
	// A row that lacked the key is updated once, then left alone.
	const bare = `{"schema_version":1,"kind":"alternator","id":"generic.alternator","name":"Alternator"}`
	if _, err := store.ds.db.Exec(`UPDATE equipment_profiles SET body = ? WHERE id = 'generic.alternator'`, bare); err != nil {
		t.Fatal(err)
	}
	forgetRunsWithUpdate(t, store)
	if err := seedGenericProfiles(store.ds.db); err != nil {
		t.Fatal(err)
	}
	var first string
	_ = store.ds.db.QueryRow(`SELECT body FROM equipment_profiles WHERE id = 'generic.alternator'`).Scan(&first)
	if err := seedGenericProfiles(store.ds.db); err != nil {
		t.Fatal(err)
	}
	var second string
	_ = store.ds.db.QueryRow(`SELECT body FROM equipment_profiles WHERE id = 'generic.alternator'`).Scan(&second)
	if first != second || !strings.Contains(first, `"runs_with_item":true`) {
		t.Fatalf("second run must change nothing:\n%s\n%s", first, second)
	}
}

// forgetRunsWithUpdate makes the store look as it did before the one-time
// runs_with_item update ran.
func forgetRunsWithUpdate(t *testing.T, store *profileStore) {
	t.Helper()
	if _, err := store.ds.db.Exec(`DELETE FROM equipment_profile_updates`); err != nil {
		t.Fatal(err)
	}
}

func TestStartupUpdateRunsOnceSoADeletedKeyStaysDeleted(t *testing.T) {
	store := newTestProfileStore(t) // first start: seeded with the key, update recorded
	if got := string(storedProfileBody(t, store, "generic.alternator")["runs_with_item"]); got != "true" {
		t.Fatalf("first start: %s", got)
	}
	// The operator deletes the key and restarts.
	const mine = `{"schema_version":1,"kind":"alternator","id":"generic.alternator","name":"Alternator"}`
	if _, err := store.ds.db.Exec(`UPDATE equipment_profiles SET body = ?, updated_at = 5 WHERE id = 'generic.alternator'`, mine); err != nil {
		t.Fatal(err)
	}
	if err := seedGenericProfiles(store.ds.db); err != nil {
		t.Fatal(err)
	}
	if _, back := storedProfileBody(t, store, "generic.alternator")["runs_with_item"]; back {
		t.Fatal("a later start must leave a deleted key deleted")
	}
	var updated int64
	_ = store.ds.db.QueryRow(`SELECT updated_at FROM equipment_profiles WHERE id = 'generic.alternator'`).Scan(&updated)
	if updated != 5 {
		t.Fatalf("a no-op must not bump updated_at, got %d", updated)
	}
}
