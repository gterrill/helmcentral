package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// PR 4b (ADR 0314): the equipment API carries sources keyed by group in place
// of signalk_source and source_kind.

// seedSourced creates an item holding source ("" for none) and returns its id.
func seedSourced(t *testing.T, store *documentStore, name, system, source string) string {
	t.Helper()
	item, err := store.CreateEquipment(equipmentItem{Name: name, System: system, Sources: oneSource(source)})
	if err != nil {
		t.Fatalf("create %q: %v", name, err)
	}
	return item.ID
}

// getItemJSON reads an item through GET /api/inventory/equipment/:id as the
// browser sees it.
func getItemJSON(t *testing.T, id string) map[string]any {
	t.Helper()
	c, rec := newDocumentEchoContext(http.MethodGet, "/api/inventory/equipment/"+id, "", id)
	if err := getEquipmentHandler(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status %d: %s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Item map[string]any `json:"item"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	return payload.Item
}

func putSourcesItem(t *testing.T, id, body string) (int, map[string]any) {
	t.Helper()
	c, rec := newDocumentEchoContext(http.MethodPut, "/api/inventory/equipment/"+id, body, id)
	if err := updateEquipmentHandler(c); err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestUpdateEquipmentWithoutSourcesIsRefusedAndKeepsTheSource(t *testing.T) {
	store := withTestDocumentStore(t)
	id := seedSourced(t, store, "Port engine", "propulsion", "propulsion.port")

	code, out := putSourcesItem(t, id, `{"name":"Port engine"}`)
	if code != http.StatusBadRequest || out["field"] != "sources" {
		t.Fatalf("want 400 on sources, got %d %v", code, out)
	}
	got := getItemJSON(t, id)
	if !reflect.DeepEqual(got["sources"], map[string]any{"engine": "propulsion.port"}) {
		t.Fatalf("the refused save changed the source: %v", got["sources"])
	}
}

func TestUpdateEquipmentRefusesASourcesKeyThatIsNotTheGroup(t *testing.T) {
	store := withTestDocumentStore(t)
	id := seedSourced(t, store, "House bank", "electrical", "electrical.batteries.1")

	code, out := putSourcesItem(t, id, `{"name":"House bank","part_of":null,"sources":{"tank":"electrical.batteries.1"}}`)
	if code != http.StatusBadRequest || out["field"] != "sources" {
		t.Fatalf("want 400 on sources, got %d %v", code, out)
	}
}

func TestUpdateEquipmentTakesOneSourcePerGroupAndRefusesASecondInAGroup(t *testing.T) {
	store := withTestDocumentStore(t)
	id := seedSourced(t, store, "House bank", "electrical", "electrical.batteries.1")

	code, out := putSourcesItem(t, id, `{"name":"House bank","part_of":null,"sources":{"battery":"electrical.batteries.1","generator":"electrical.generator.0"}}`)
	if code != http.StatusOK {
		t.Fatalf("two groups are fine, got %d %v", code, out)
	}
	code, out = putSourcesItem(t, id, `{"name":"House bank","part_of":null,"sources":{"battery":"electrical.batteries.1","battery-2":"electrical.batteries.2"}}`)
	if code != http.StatusBadRequest || out["field"] != "sources" || !strings.Contains(fmt.Sprint(out["message"]), "one battery source") {
		t.Fatalf("want the one-per-group refusal on sources, got %d %v", code, out)
	}
}

func TestCreateEquipmentMayLeaveSourcesOut(t *testing.T) {
	withTestDocumentStore(t)
	c, rec := newDocumentEchoContext(http.MethodPost, "/api/inventory/equipment", `{"name":"Spare pump"}`, "")
	if err := createEquipmentHandler(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Item map[string]any `json:"item"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &payload)
	if !reflect.DeepEqual(payload.Item["sources"], map[string]any{}) {
		t.Fatalf("sources: %#v", payload.Item["sources"])
	}
}

func TestEquipmentJSONCarriesSourcesAndNotTheOldFields(t *testing.T) {
	store := withTestDocumentStore(t)
	bare := seedSourced(t, store, "Spare pump", "other", "")
	bank := seedSourced(t, store, "House bank", "electrical", "electrical.batteries.512")

	got := getItemJSON(t, bare)
	if v, ok := got["sources"].(map[string]any); !ok || len(v) != 0 {
		t.Fatalf("an item with none shows {}, got %#v", got["sources"])
	}
	got = getItemJSON(t, bank)
	if !reflect.DeepEqual(got["sources"], map[string]any{"battery": "electrical.batteries.512"}) {
		t.Fatalf("sources: %#v", got["sources"])
	}
	for _, old := range []string{"signalk_source", "source_kind"} {
		if _, ok := got[old]; ok {
			t.Errorf("%s is still in the JSON", old)
		}
	}
}

func TestATakeFromAnotherItemStillSwapsAndMovesWithSources(t *testing.T) {
	tankTest(t)
	store := vesselFixtureStore(t)
	a := seedSourced(t, store, "Fuel starboard", "fuel", "tanks.fuel.2")
	b := seedSourced(t, store, "Fuel port", "fuel", "tanks.fuel.5")
	spare := seedSourced(t, store, "Spare tank", "fuel", "")

	code, out := putSourcesItem(t, a, `{"name":"Fuel starboard","part_of":null,"sources":{"tank":"tanks.fuel.5"},"take_source_from":"`+b+`","take_source_mode":"swap"}`)
	if code != http.StatusOK {
		t.Fatalf("swap: %d %v", code, out)
	}
	if got := getItemJSON(t, a)["sources"]; !reflect.DeepEqual(got, map[string]any{"tank": "tanks.fuel.5"}) {
		t.Fatalf("a after swap: %v", got)
	}
	if got := getItemJSON(t, b)["sources"]; !reflect.DeepEqual(got, map[string]any{"tank": "tanks.fuel.2"}) {
		t.Fatalf("b after swap: %v", got)
	}

	code, out = putSourcesItem(t, spare, `{"name":"Spare tank","part_of":null,"sources":{"tank":"tanks.fuel.2"},"take_source_from":"`+b+`","take_source_mode":"move"}`)
	if code != http.StatusOK {
		t.Fatalf("move: %d %v", code, out)
	}
	if got := getItemJSON(t, spare)["sources"]; !reflect.DeepEqual(got, map[string]any{"tank": "tanks.fuel.2"}) {
		t.Fatalf("spare after move: %v", got)
	}
	if got := getItemJSON(t, b)["sources"]; !reflect.DeepEqual(got, map[string]any{}) {
		t.Fatalf("b after move: %v", got)
	}
}

func TestMateSnapshotShowsSourcesAndTheOldKeyIsGone(t *testing.T) {
	env := newProposalEnv(t)
	id := seedSourced(t, env.docs, "Port engine", "propulsion", "propulsion.port")
	snap, err := getEquipmentRecord(env.docs.db, id)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(snap.Fields["sources"])
	if string(raw) != `{"engine":"propulsion.port"}` {
		t.Fatalf("sources: %s", raw)
	}
	if _, ok := snap.Fields["signalk_source"]; ok {
		t.Fatal("signalk_source is still in the snapshot")
	}
}

func TestMateUpdateWithoutSourcesKeepsThem(t *testing.T) {
	env := newProposalEnv(t)
	id := seedSourced(t, env.docs, "Port engine", "propulsion", "propulsion.port")
	env.advance()
	env.applyOK(t, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"notes":"serviced"}}]}`, id))
	snap, err := getEquipmentRecord(env.docs.db, id)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(snap.Fields["sources"])
	if string(raw) != `{"engine":"propulsion.port"}` || snap.Fields["notes"] != "serviced" {
		t.Fatalf("sources %s, notes %v", raw, snap.Fields["notes"])
	}
}

func TestMateRefusesToSetSourcesAsAFieldError(t *testing.T) {
	env := newProposalEnv(t)
	id := seedSourced(t, env.docs, "House bank", "electrical", "electrical.batteries.1")
	env.advance()
	msg := proposeError(t, env.deps, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"sources":{"tank":"electrical.batteries.1"}}}]}`, id))
	if !strings.Contains(msg, "sources:") {
		t.Fatalf("want a field error on sources, got %q", msg)
	}
}

func TestMateMapsASourceRefusalToTheSourcesField(t *testing.T) {
	err := mapInventoryError(fmt.Errorf("%w: boom", errEquipmentSourceInvalid))
	fe, ok := err.(*fieldedError)
	if !ok || fe.Field != "sources" {
		t.Fatalf("got %#v", err)
	}
}

func TestAnObjectFieldHoldsOnlyText(t *testing.T) {
	f := recordField{Name: "sources", Kind: kindObject, Writable: true}
	if _, err := normalizeFieldValue(f, map[string]any{"engine": "propulsion.port"}, nil, 0); err != nil {
		t.Fatalf("an object of text: %v", err)
	}
	_, err := normalizeFieldValue(f, map[string]any{"engine": 4.0}, nil, 0)
	if err == nil || !strings.Contains(err.Error(), "must be an object of text") {
		t.Fatalf("a number value should be refused, got %v", err)
	}
	if _, err := normalizeFieldValue(f, "propulsion.port", nil, 0); err == nil {
		t.Fatal("a bare string should be refused")
	}
}
