package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// A fake SignalK that records every PUT and answers as the test says.
type switchPutServer struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	puts   []string // the Authorization header of each PUT
	bodies []string
	gets   int
	// putReply answers the nth PUT (1-based).
	putReply func(n int, w http.ResponseWriter)
	// getReply answers the nth GET of the request href (1-based).
	getReply func(n int, w http.ResponseWriter)
}

func newSwitchPutServer(t *testing.T) *switchPutServer {
	t.Helper()
	s := &switchPutServer{t: t}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if r.Method == http.MethodPut {
			body, _ := io.ReadAll(r.Body)
			s.puts = append(s.puts, r.Header.Get("Authorization"))
			s.bodies = append(s.bodies, string(body))
			s.putReply(len(s.puts), w)
			return
		}
		s.gets++
		s.getReply(s.gets, w)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *switchPutServer) putCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.puts)
}

func jsonReply(w http.ResponseWriter, httpStatus int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(httpStatus)
	fmt.Fprint(w, body)
}

func testPutConfig(s *switchPutServer, token func(refresh bool) (string, error)) switchPutConfig {
	if token == nil {
		token = func(bool) (string, error) { return "tok-1", nil }
	}
	return switchPutConfig{BaseURL: s.srv.URL, Token: token, Wait: 400 * time.Millisecond, Poll: 5 * time.Millisecond}
}

const putTestPath = "electrical.switches.czone.macerator-pump-port.state"

func TestPutSwitchOnce504SendsExactlyOnePutAndNoTokenResend(t *testing.T) {
	s := newSwitchPutServer(t)
	refreshed := 0
	s.putReply = func(n int, w http.ResponseWriter) {
		jsonReply(w, http.StatusGatewayTimeout, `{"state":"COMPLETED","statusCode":504,"message":"the display did not answer"}`)
	}
	cfg := testPutConfig(s, func(refresh bool) (string, error) {
		if refresh {
			refreshed++
		}
		return "tok-1", nil
	})
	res := putSwitchOnce(context.Background(), cfg, putTestPath, false)
	if s.putCount() != 1 || refreshed != 0 {
		t.Fatalf("a 504 must be sent once with no token resend: %d puts, %d refreshes", s.putCount(), refreshed)
	}
	if !res.Done || res.Status != 504 || !strings.Contains(res.Message, "display did not answer") {
		t.Fatalf("want the final 504 and its message: %+v", res)
	}
	if got := s.bodies[0]; got != `{"value":false}` {
		t.Fatalf("body %s", got)
	}
}

func TestPutSwitchOnceFollowsPendingAndSurfacesTheFinalStatus(t *testing.T) {
	for _, tc := range []struct {
		status int
		msg    string
	}{{200, ""}, {403, "not allowed"}, {409, "only part is on"}, {503, "not connected"}, {504, "no answer"}} {
		t.Run(fmt.Sprint(tc.status), func(t *testing.T) {
			s := newSwitchPutServer(t)
			s.putReply = func(n int, w http.ResponseWriter) {
				jsonReply(w, http.StatusAccepted, `{"state":"PENDING","statusCode":202,"href":"/signalk/v1/requests/abc"}`)
			}
			s.getReply = func(n int, w http.ResponseWriter) {
				if n < 3 {
					jsonReply(w, http.StatusOK, `{"state":"PENDING","statusCode":202}`)
					return
				}
				jsonReply(w, http.StatusOK, fmt.Sprintf(`{"state":"COMPLETED","statusCode":%d,"message":%q}`, tc.status, tc.msg))
			}
			res := putSwitchOnce(context.Background(), testPutConfig(s, nil), putTestPath, true)
			if s.putCount() != 1 {
				t.Fatalf("one PUT, got %d", s.putCount())
			}
			if !res.Done || res.Status != tc.status || res.Message != tc.msg {
				t.Fatalf("want %d %q, got %+v", tc.status, tc.msg, res)
			}
		})
	}
}

func TestPutSwitchOnceResendsOnlyOn401WithAFreshToken(t *testing.T) {
	s := newSwitchPutServer(t)
	s.putReply = func(n int, w http.ResponseWriter) {
		if n == 1 {
			jsonReply(w, http.StatusUnauthorized, `{"state":"COMPLETED","statusCode":401,"message":"expired"}`)
			return
		}
		jsonReply(w, http.StatusOK, `{"state":"COMPLETED","statusCode":200}`)
	}
	cfg := testPutConfig(s, func(refresh bool) (string, error) {
		if refresh {
			return "tok-2", nil
		}
		return "tok-1", nil
	})
	res := putSwitchOnce(context.Background(), cfg, putTestPath, true)
	if s.putCount() != 2 || s.puts[0] != "Bearer tok-1" || s.puts[1] != "Bearer tok-2" {
		t.Fatalf("one resend with the new token: %v", s.puts)
	}
	if !res.Done || res.Status != 200 {
		t.Fatalf("%+v", res)
	}
}

func TestPutSwitchOnceNeverResendsASecond401(t *testing.T) {
	s := newSwitchPutServer(t)
	s.putReply = func(n int, w http.ResponseWriter) {
		jsonReply(w, http.StatusUnauthorized, `{"state":"COMPLETED","statusCode":401,"message":"no"}`)
	}
	res := putSwitchOnce(context.Background(), testPutConfig(s, nil), putTestPath, true)
	if s.putCount() != 2 || !res.Done || res.Status != 401 {
		t.Fatalf("%d puts, %+v", s.putCount(), res)
	}
}

func TestPutSwitchOnceGivesUpFollowingAfterTheWait(t *testing.T) {
	s := newSwitchPutServer(t)
	s.putReply = func(n int, w http.ResponseWriter) {
		jsonReply(w, http.StatusAccepted, `{"state":"PENDING","statusCode":202,"href":"/signalk/v1/requests/abc"}`)
	}
	s.getReply = func(n int, w http.ResponseWriter) {
		jsonReply(w, http.StatusOK, `{"state":"PENDING","statusCode":202}`)
	}
	cfg := testPutConfig(s, nil)
	cfg.Wait = 60 * time.Millisecond
	res := putSwitchOnce(context.Background(), cfg, putTestPath, false)
	if res.Done || s.putCount() != 1 {
		t.Fatalf("an unanswered request is not final and is not sent again: %+v, %d puts", res, s.putCount())
	}
}

func TestPutSwitchOnceTransportErrorIsNotRetried(t *testing.T) {
	s := newSwitchPutServer(t)
	s.putReply = func(n int, w http.ResponseWriter) {
		// Hang up with no answer at all.
		hj := w.(http.Hijacker)
		conn, _, _ := hj.Hijack()
		conn.Close()
	}
	res := putSwitchOnce(context.Background(), testPutConfig(s, nil), putTestPath, false)
	if res.Done || res.Err == nil || s.putCount() != 1 {
		t.Fatalf("no answer, one PUT: %+v %d", res, s.putCount())
	}
}

func TestPutSwitchOnceStopsFollowingWhenCancelled(t *testing.T) {
	s := newSwitchPutServer(t)
	s.putReply = func(n int, w http.ResponseWriter) {
		jsonReply(w, http.StatusAccepted, `{"state":"PENDING","statusCode":202,"href":"/signalk/v1/requests/abc"}`)
	}
	s.getReply = func(n int, w http.ResponseWriter) {
		jsonReply(w, http.StatusOK, `{"state":"PENDING","statusCode":202}`)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cfg := testPutConfig(s, nil)
	cfg.Wait = time.Minute
	done := make(chan switchPutResult, 1)
	go func() { done <- putSwitchOnce(ctx, cfg, putTestPath, false) }()
	cancel()
	select {
	case res := <-done:
		if res.Done {
			t.Fatalf("cancelled, not final: %+v", res)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("putSwitchOnce did not return after cancel")
	}
}
