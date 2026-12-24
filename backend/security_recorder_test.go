package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"
)

func recorderPart(body string) string {
	return fmt.Sprintf("--myboundary\r\nContent-Type: text/plain\r\nContent-Length:%d\r\n\r\n%s\r\n\r\n", len(body), body)
}

const recorderStartBody = "Code=CrossRegionDetection;action=Start;index=7;data={\n   \"EventID\" : 101,\n   \"Name\" : \"Rule1\",\n   \"Object\" : {\n      \"ObjectType\" : \"Human\"\n   }\n}\n"

// fakeRecorder answers as the recorder at the boat did: a digest challenge,
// then the event stream or a picture.
type fakeRecorder struct {
	*httptest.Server
	challenge string
	logins    atomic.Int32 // requests that carried credentials
	stale     atomic.Bool  // answer the next login with stale=true
	mu        sync.Mutex
	authSeen  string
	stream    func(w http.ResponseWriter, r *http.Request)
}

func newFakeRecorder(t *testing.T) *fakeRecorder {
	f := &fakeRecorder{challenge: `Digest realm="Login to X", qop="auth", nonce="n1", opaque="op"`}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		if header == "" {
			w.Header().Set("WWW-Authenticate", f.challenge)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		f.logins.Add(1)
		f.mu.Lock()
		f.authSeen = header
		f.mu.Unlock()
		if f.stale.Swap(false) {
			w.Header().Set("WWW-Authenticate", f.challenge+", stale=TRUE")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		p := parseDigestFields(strings.TrimPrefix(header, "Digest "))
		want := md5Hex(md5Hex("cam:Login to X:right") + ":n1:" + p["nc"] + ":" + p["cnonce"] + ":auth:" + md5Hex("GET:"+r.URL.RequestURI()))
		if p["response"] != want || p["uri"] != r.URL.RequestURI() {
			w.Header().Set("WWW-Authenticate", f.challenge)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if strings.Contains(r.URL.Path, "snapshot") {
			io.WriteString(w, "\xff\xd8jpeg-of-channel-"+r.URL.Query().Get("channel"))
			return
		}
		f.stream(w, r)
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeRecorder) client(password string) *recorderClient {
	return newRecorderClient(recorderConfig{Address: f.URL, User: "cam", Password: password})
}

func TestRecorderPart_SplitReadsAndSeveralPartsInOneRead(t *testing.T) {
	all := recorderPart("Heartbeat") + recorderPart(recorderStartBody) + recorderPart("Heartbeat")
	for name, r := range map[string]io.Reader{"at once": strings.NewReader(all), "a byte at a time": iotest.OneByteReader(strings.NewReader(all))} {
		br := bufio.NewReader(r)
		var got []string
		for {
			body, err := readRecorderPart(br)
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			got = append(got, body)
		}
		if len(got) != 3 || got[0] != "Heartbeat" || got[1] != strings.TrimSpace(recorderStartBody) {
			t.Fatalf("%s: got %q", name, got)
		}
	}
}

func TestRecorderPart_BadLengthsAreErrors(t *testing.T) {
	for name, in := range map[string]string{
		"huge":      "--b\r\nContent-Type: text/plain\r\nContent-Length: 999999999\r\n\r\nx",
		"negative":  "--b\r\nContent-Type: text/plain\r\nContent-Length: -1\r\n\r\nx",
		"not one":   "--b\r\nContent-Type: text/plain\r\nContent-Length: ten\r\n\r\nx",
		"missing":   "--b\r\nContent-Type: text/plain\r\n\r\nHeartbeat\r\n",
		"cut short": "--b\r\nContent-Type: text/plain\r\nContent-Length: 50\r\n\r\nHeart",
		"long line": "--b\r\n" + strings.Repeat("a", 100000),
	} {
		if body, err := readRecorderPart(bufio.NewReader(strings.NewReader(in))); err == nil || err == io.EOF {
			t.Errorf("%s: got %q, %v; want an error", name, body, err)
		}
	}
}

func TestParseRecorderEvent(t *testing.T) {
	ev, ok, err := parseRecorderEvent(strings.TrimSpace(recorderStartBody))
	if err != nil || !ok || ev != (recorderEvent{Action: "Start", Channel: 8, EventID: 101, Target: "Human"}) {
		t.Fatalf("got %+v %v %v; index counts from 0, channels from 1", ev, ok, err)
	}
	for _, body := range []string{"Heartbeat", "Code=VideoMotion;action=Start;index=0"} {
		if _, ok, err := parseRecorderEvent(body); ok || err != nil {
			t.Errorf("%q: ok %v err %v, want neither", body, ok, err)
		}
	}
	// A detection whose details can't be read is still a detection.
	ev, ok, err = parseRecorderEvent("Code=CrossRegionDetection;action=Start;index=1;data={broken")
	if !ok || err == nil || ev.Channel != 2 || ev.Target != "" {
		t.Errorf("unreadable details: got %+v %v %v", ev, ok, err)
	}
	if _, ok, err := parseRecorderEvent("Code=CrossRegionDetection;action=Start;index=x"); ok || err == nil {
		t.Errorf("no channel: ok %v err %v, want an error", ok, err)
	}
}

func TestRecorderListen_DeliversEventsAndCountsHeartbeats(t *testing.T) {
	f := newFakeRecorder(t)
	f.stream = func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.RawQuery; !strings.Contains(q, "codes=[CrossRegionDetection]") || !strings.Contains(q, "heartbeat=5") {
			t.Errorf("query %q", q)
		}
		io.WriteString(w, recorderPart("Heartbeat")+recorderPart(recorderStartBody))
	}
	alive, events := 0, []recorderEvent{}
	err := f.client("right").listen(context.Background(), time.Second, func() { alive++ }, func(e recorderEvent) { events = append(events, e) })
	if err == nil {
		t.Error("a stream that ends must be reported")
	}
	// Connecting, and each part.
	if alive != 3 || len(events) != 1 || events[0].Channel != 8 {
		t.Fatalf("alive %d events %+v", alive, events)
	}
}

func TestRecorderListen_SilenceEndsIt(t *testing.T) {
	f := newFakeRecorder(t)
	f.stream = func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, recorderPart("Heartbeat"))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}
	start := time.Now()
	err := f.client("right").listen(context.Background(), 150*time.Millisecond, func() {}, func(recorderEvent) {})
	if !errors.Is(err, errRecorderSilent) || time.Since(start) > 5*time.Second {
		t.Fatalf("got %v after %s", err, time.Since(start))
	}
}

func TestRecorderLogin_ARefusalIsTriedOnce(t *testing.T) {
	f := newFakeRecorder(t)
	_, err := f.client("wrong").snapshot(context.Background(), 2)
	if !errors.Is(err, errRecorderRefused) || f.logins.Load() != 1 {
		t.Fatalf("err %v after %d logins, want one refusal", err, f.logins.Load())
	}
	if strings.Contains(err.Error(), "wrong") {
		t.Error("the error holds the password")
	}
}

func TestRecorderLogin_AStaleNonceIsNotARefusal(t *testing.T) {
	f := newFakeRecorder(t)
	f.stale.Store(true)
	pic, err := f.client("right").snapshot(context.Background(), 2)
	if err != nil || !strings.HasSuffix(string(pic), "channel-2") || f.logins.Load() != 2 {
		t.Fatalf("%q %v after %d logins", pic, err, f.logins.Load())
	}
}

func TestRecorderLogin_NeverSendsAReadablePassword(t *testing.T) {
	f := newFakeRecorder(t)
	f.challenge = `Basic realm="x"`
	_, err := f.client("right").snapshot(context.Background(), 2)
	if err == nil || f.logins.Load() != 0 {
		t.Fatalf("err %v, %d logins sent to a recorder that asked for Basic", err, f.logins.Load())
	}
}

func TestRecorder_FollowsNoRedirect(t *testing.T) {
	var reached atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Store(true) }))
	defer other.Close()
	srv := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusFound))
	defer srv.Close()
	if _, err := newRecorderClient(recorderConfig{Address: srv.URL, User: "cam", Password: "p"}).snapshot(context.Background(), 1); err == nil || reached.Load() {
		t.Fatalf("err %v, redirect followed %v", err, reached.Load())
	}
}

func TestRecorderSnapshot_OnlyAPicture(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "Error") }))
	defer srv.Close()
	if _, err := newRecorderClient(recorderConfig{Address: srv.URL}).snapshot(context.Background(), 1); err == nil {
		t.Fatal("text was accepted as a picture")
	}
}
