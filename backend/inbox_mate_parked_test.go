package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A photo whose model OpenRouter cannot run is parked, not retried (ADR 0283,
// amended 2026-12-11).

const retiredModelBody = `{"error":{"message":"google/gemini-2.5-flash is no longer available on OpenRouter: no provider serves this model anymore","code":404}}`

// requireParked fails the test unless the item is parked, and returns it.
func requireParked(t *testing.T, store *inboxStore, id string) inboxItem {
	t.Helper()
	it, _ := store.Get(id)
	if !it.parked() {
		t.Fatalf("not parked: %+v", it)
	}
	return it
}

// stubInboxWake replaces the classifier's wake hook for the test and returns a
// channel that receives each wake. inboxMateSettingsChanged requeues in a
// goroutine and wakes after, so a wake means the requeue is done.
func stubInboxWake(t *testing.T) <-chan struct{} {
	t.Helper()
	woken := make(chan struct{}, 8)
	prev := inboxClassifierWake
	inboxClassifierWake = func() { woken <- struct{}{} }
	t.Cleanup(func() { inboxClassifierWake = prev })
	return woken
}

func statusErrorFor(t *testing.T, status int, body string) error {
	t.Helper()
	return openRouterNonSuccessError(&http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))})
}

func TestOpenRouterModelUnavailableIsA404WithTheEnvelope(t *testing.T) {
	envelope := `{"error":{"message":"nope","code":1}}`
	cases := []struct {
		name   string
		status int
		body   string
		want   bool
	}{
		{"404 envelope", 404, envelope, true},
		{"404 html", 404, "<html>Not Found</html>", false},
		{"400 envelope", 400, envelope, false},
		{"402 envelope", 402, envelope, false},
		{"429 envelope", 429, envelope, false},
		{"503 envelope", 503, envelope, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := openRouterModelUnavailable(statusErrorFor(t, c.status, c.body)); got != c.want {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
	if openRouterModelUnavailable(errors.New("openrouter status 404: x")) {
		t.Error("a plain error is not a model-unavailable answer")
	}
	if got := statusErrorFor(t, 404, retiredModelBody).Error(); got != "openrouter status 404: google/gemini-2.5-flash is no longer available on OpenRouter: no provider serves this model anymore" {
		t.Errorf("error text changed: %q", got)
	}
}

func parkedWorld(t *testing.T, calls *atomic.Int32) (inboxWorld, string, *inboxClassifier) {
	t.Helper()
	w := newInboxWorld(t)
	withInboxMate(t, bodyDoer(404, retiredModelBody, calls))
	id := uploadSortable(t, 140)
	return w, id, classifierFor(w)
}

func TestInboxClassifierParksAPhotoWhenTheModelIsRetired(t *testing.T) {
	var calls atomic.Int32
	w, id, c := parkedWorld(t, &calls)
	if err := c.RunPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("calls: %d, want exactly 1", calls.Load())
	}
	it := requireParked(t, w.inbox, id)
	if !strings.Contains(it.ClassifyError, testDocumentModel) || !strings.Contains(it.ClassifyError, "Settings") {
		t.Errorf("stored line: %q", it.ClassifyError)
	}
	if it.ClassifyAttempts != 1 {
		t.Errorf("attempts %d", it.ClassifyAttempts)
	}
	if next, err := w.inbox.NextRetryMs(); err != nil || next != 0 {
		t.Errorf("NextRetryMs %d, %v", next, err)
	}
	if err := c.RunPending(context.Background()); err != nil || calls.Load() != 1 {
		t.Fatalf("a parked photo was asked again: %d calls, %v", calls.Load(), err)
	}
	got := itemJSON(t, id)
	if _, has := got["next_try_ms"]; has {
		t.Errorf("next_try_ms on a parked item: %v", got)
	}
	if line, _ := got["classify_error"].(string); strings.Contains(line, "Trying again") || !strings.Contains(line, testDocumentModel) {
		t.Errorf("tile line %q", line)
	}
}

func TestInboxParkedPhotoIsSortedAfterTheModelChanges(t *testing.T) {
	w := newInboxWorld(t)
	doer := &fakeMateDoer{}
	doer.reply = func(int, string) (string, error) { return `{"kind":"scenery"}`, nil }
	routing := doerFunc(func(r *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(strings.NewReader(string(raw)))
		if strings.Contains(string(raw), testDocumentModel) {
			return bodyDoer(404, retiredModelBody, new(atomic.Int32)).Do(r)
		}
		return doer.Do(r)
	})
	_, model := withSwitchableMate(t, routing)
	id := uploadSortable(t, 141)
	c := classifierFor(w)
	if err := c.RunPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	requireParked(t, w.inbox, id)
	model.Store("google/gemini-3.1-flash-lite")
	woken := stubInboxWake(t)
	inboxMateSettingsChanged()
	select {
	case <-woken:
	case <-time.After(2 * time.Second):
		t.Fatal("the settings change never woke the classifier")
	}
	if err := c.RunPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	if it, _ := w.inbox.Get(id); it.SuggestedKind != "scenery" || it.ClassifyError != "" {
		t.Errorf("not sorted with the new model: %+v", it)
	}
	if !strings.Contains(doer.body(0), "google/gemini-3.1-flash-lite") {
		t.Errorf("new model not used: %s", doer.body(0))
	}
}

func TestInboxSortAgainUnparksAParkedPhoto(t *testing.T) {
	var calls atomic.Int32
	w, id, c := parkedWorld(t, &calls)
	if err := c.RunPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	stubInboxWake(t)
	if code, body := postSortAgain(t); code != 200 || body["requeued"] != float64(1) {
		t.Fatalf("%d %v", code, body)
	}
	if err := c.RunPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Errorf("calls %d, want 2 after Sort again", calls.Load())
	}
	requireParked(t, w.inbox, id)
}

// lateModelUnavailableDoer answers the first call with the retired-model 404 after
// running during, which stands in for a save that came while the call was out.
// Later calls sort the photo.
func lateModelUnavailableDoer(during func()) doerFunc {
	var calls atomic.Int32
	sorter := &fakeMateDoer{}
	return func(r *http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			during()
			return &http.Response{StatusCode: 404, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(retiredModelBody))}, nil
		}
		return sorter.Do(r)
	}
}

// requireUnparkedThenSorted checks that a late 404 left the item neither parked
// nor on a back-off, and that the next pass sorts it.
func requireUnparkedThenSorted(t *testing.T, w inboxWorld, id string, c *inboxClassifier) {
	t.Helper()
	it, _ := w.inbox.Get(id)
	if it.ClassifyError != "" || it.NextTryMs != 0 || it.ClassifyAttempts != 0 {
		t.Fatalf("not left clear for the next pass: %+v", it)
	}
	if err := c.RunPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	if it, _ := w.inbox.Get(id); it.SuggestedKind != "scenery" || it.ClassifyError != "" {
		t.Errorf("not sorted on the new settings: %+v", it)
	}
}

// BEHAVIOUR: a 404 for a model that is no longer the chosen one says nothing about
// the new model, so the item is un-parked and sorted at once.
func TestInboxLateModelUnavailableAnswerAfterTheModelChangedIsUnparked(t *testing.T) {
	w := newInboxWorld(t)
	var model *atomic.Value
	doer := lateModelUnavailableDoer(func() {
		model.Store("google/gemini-3.1-flash-lite")
		globalInboxMate.forget()
	})
	_, model = withSwitchableMate(t, doer)
	id := uploadSortable(t, 142)
	c := classifierFor(w)
	if err := c.RunPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	requireUnparkedThenSorted(t, w, id, c)
}

// BEHAVIOUR: a 404 for a call that was out while Settings was saved is un-parked
// even when the model did not change (a new key or switch may have fixed it). The
// save's requeue found nothing to clear, so the un-park is what sorts the photo.
func TestInboxModelUnavailableAnswerAfterASaveWithTheSameModelIsUnparked(t *testing.T) {
	w := newInboxWorld(t)
	doer := lateModelUnavailableDoer(func() { globalInboxMate.forget() })
	withSwitchableMate(t, doer)
	id := uploadSortable(t, 143)
	c := classifierFor(w)
	if err := c.RunPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	requireUnparkedThenSorted(t, w, id, c)
}

func TestInboxUnparkClearsOnlyAParkedRow(t *testing.T) {
	w := newInboxWorld(t)
	parked, clean, waiting, sorted := uploadSortable(t, 150), uploadSortable(t, 151), uploadSortable(t, 152), uploadSortable(t, 153)
	if err := w.inbox.SetClassifyRetry(parked, "parked", 2, 0); err != nil {
		t.Fatal(err)
	}
	due := time.Now().Add(time.Hour).UnixMilli()
	if err := w.inbox.SetClassifyRetry(waiting, inboxSortFailedMessage, 2, due); err != nil {
		t.Fatal(err)
	}
	if err := w.inbox.SetSuggestedKind(sorted, "scenery"); err != nil {
		t.Fatal(err)
	}
	if err := w.inbox.SetClassifyRetry(sorted, "stale", 1, 0); err != nil {
		t.Fatal(err)
	}
	if ok, err := w.inbox.Unpark(parked); err != nil || !ok {
		t.Fatalf("parked row: %v, %v", ok, err)
	}
	if it, _ := w.inbox.Get(parked); it.ClassifyError != "" || it.ClassifyAttempts != 0 || it.NextTryMs != 0 {
		t.Errorf("parked not cleared: %+v", it)
	}
	for name, id := range map[string]string{"clean": clean, "waiting": waiting, "sorted": sorted} {
		before, _ := w.inbox.Get(id)
		if ok, err := w.inbox.Unpark(id); err != nil || ok {
			t.Errorf("%s: %v, %v", name, ok, err)
		}
		if after, _ := w.inbox.Get(id); !reflect.DeepEqual(after, before) {
			t.Errorf("%s changed: %+v -> %+v", name, before, after)
		}
	}
}

func TestInboxParkedPhotoWithMateOffSaysMateIsOff(t *testing.T) {
	var calls atomic.Int32
	_, id, c := parkedWorld(t, &calls)
	if err := c.RunPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	withMateOff(t)
	if got := itemJSON(t, id)["classify_error"]; got != "Mate couldn't sort this. Mate is off" {
		t.Errorf("tile line %q", got)
	}
}

func TestInboxPDFNextToAParkedPhotoIsStillADocument(t *testing.T) {
	var calls atomic.Int32
	w, photo, c := parkedWorld(t, &calls)
	pdfBytes, _ := os.ReadFile(testdataPath("two_page.pdf"))
	_, pb := inboxUpload(t, pdfBytes, "receipt.pdf", nil)
	pdf := pb["item"].(map[string]any)["id"].(string)
	if err := c.RunPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Errorf("calls %d, want 1 (the PDF needs none)", calls.Load())
	}
	if it, _ := w.inbox.Get(pdf); it.SuggestedKind != inboxKindDocument {
		t.Errorf("pdf: %+v", it)
	}
	requireParked(t, w.inbox, photo)
}

func TestInboxNoImageInputEndpointsAlsoParks(t *testing.T) {
	w := newInboxWorld(t)
	var calls atomic.Int32
	withInboxMate(t, bodyDoer(404, `{"error":{"message":"No endpoints found that support image input","code":404}}`, &calls))
	id := uploadSortable(t, 143)
	if err := classifierFor(w).RunPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	if it := requireParked(t, w.inbox, id); !strings.Contains(it.ClassifyError, "Settings") || calls.Load() != 1 {
		t.Errorf("%+v, %d calls", it, calls.Load())
	}
}

func TestInboxA500StillBacksOffOneMinute(t *testing.T) {
	w := newInboxWorld(t)
	var calls atomic.Int32
	withInboxMate(t, bodyDoer(500, `{"error":{"message":"boom"}}`, &calls))
	id := uploadSortable(t, 144)
	clock := time.Now()
	c := classifierFor(w)
	c.now = func() time.Time { return clock }
	if err := c.RunPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	if it, _ := w.inbox.Get(id); it.NextTryMs != clock.Add(time.Minute).UnixMilli() {
		t.Errorf("%+v", it)
	}
}

func TestInboxRequeueWaitingOnSettingsClearsParkedRowsOnly(t *testing.T) {
	w := newInboxWorld(t)
	parked, waiting := uploadSortable(t, 145), uploadSortable(t, 146)
	if err := w.inbox.SetClassifyRetry(parked, "parked", 1, 0); err != nil {
		t.Fatal(err)
	}
	due := time.Now().Add(time.Hour).UnixMilli()
	if err := w.inbox.SetClassifyRetry(waiting, inboxSortFailedMessage, 1, due); err != nil {
		t.Fatal(err)
	}
	n, err := w.inbox.RequeueWaitingOnSettings()
	if err != nil || n != 1 {
		t.Fatalf("%d, %v", n, err)
	}
	if it, _ := w.inbox.Get(parked); it.ClassifyError != "" || it.ClassifyAttempts != 0 {
		t.Errorf("parked not cleared: %+v", it)
	}
	if it, _ := w.inbox.Get(waiting); it.ClassifyError == "" || it.NextTryMs != due {
		t.Errorf("back-off row disturbed: %+v", it)
	}
}

func TestMateTitleNamesAModelOpenRouterCannotRunAndIsNotRemembered(t *testing.T) {
	w := newInboxWorld(t)
	var calls atomic.Int32
	withInboxMate(t, bodyDoer(404, retiredModelBody, &calls))
	id := uploadSortable(t, 147)
	it, _ := w.inbox.Get(id)
	sess, _, _ := globalInboxMate.session()
	_, err := mateTitle(context.Background(), sess, it, inboxTitleInput{})
	var te *inboxTitleError
	if !errors.As(err, &te) {
		t.Fatalf("error %v", err)
	}
	want := "OpenRouter can't run " + testDocumentModel + ", so no title was suggested. Choose another model in Settings → Mate → Document indexing."
	if te.msg != want {
		t.Errorf("msg %q", te.msg)
	}
	if again, _ := w.inbox.Get(id); again.SuggestedTitle != "" {
		t.Errorf("a failure was remembered as a title: %q", again.SuggestedTitle)
	}
}
