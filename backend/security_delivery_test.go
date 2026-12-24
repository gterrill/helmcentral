package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
)

type securityNtfyGot struct {
	method, title, message, priority, filename string
	body                                       string
}

func securityFakeNtfy(t *testing.T, status int) (*httptest.Server, func() []securityNtfyGot) {
	var mu sync.Mutex
	var got []securityNtfyGot
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, securityNtfyGot{r.Method, r.Header.Get("Title"), r.Header.Get("Message"), r.Header.Get("Priority"), r.Header.Get("Filename"), string(body)})
		mu.Unlock()
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	return srv, func() []securityNtfyGot { mu.Lock(); defer mu.Unlock(); return append([]securityNtfyGot(nil), got...) }
}

func securityEvent(picture <-chan []byte) alarmEvent {
	c := newSecurityController()
	e := c.eventFor(alarmEventRaised, &securityAlarm{RuleID: securityCameraRuleID(2), Label: "Person Detected", Body: "Swim platform at 2.14 AM."})
	e.picture = picture
	return e
}

func onePicture() <-chan []byte {
	ch := make(chan []byte, 1)
	ch <- []byte("\xff\xd8secret-picture")
	close(ch)
	return ch
}

func TestSecurityDelivery_TextThenPictureToNtfyAlone(t *testing.T) {
	srv, got := securityFakeNtfy(t, 200)
	hook, hooked := securityFakeNtfy(t, 200)
	bus := &stubTransport{id: transportSignalK}
	d := &alarmDispatcher{store: newTestAlarmLog(t), now: func() time.Time { return alarmNow },
		transports: func() []notificationTransport {
			return []notificationTransport{ntfyTransport{config: ntfyConfig{Server: srv.URL, Topic: "x"}}, webhookTransport{config: webhookConfig{URL: hook.URL}}, bus}
		}}
	d.dispatch(securityEvent(onePicture()), "Test", time.Now().Add(time.Second))
	d.pictures.Wait()
	g := got()
	if len(g) != 2 || g[0].body != "Swim platform at 2.14 AM." || g[0].priority != "5" {
		t.Fatalf("got %+v", g)
	}
	if g[1].method != http.MethodPut || !strings.HasPrefix(g[1].body, "\xff\xd8") || !strings.HasSuffix(g[1].filename, ".jpg") || g[1].priority == "5" {
		t.Errorf("picture %+v", g[1])
	}
	if len(hooked()) != 0 || bus.count() != 0 {
		t.Error("it went to another channel as well")
	}
}

func TestSecurityDelivery_ASlowPictureHoldsNothingUp(t *testing.T) {
	srv, got := securityFakeNtfy(t, 200)
	d, _ := testDispatcher(t, ntfyTransport{config: ntfyConfig{Server: srv.URL, Topic: "x"}})
	slow := make(chan []byte)
	done := make(chan struct{})
	go func() { d.dispatch(securityEvent(slow), "", time.Now().Add(time.Second)); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the text waited for the picture")
	}
	if len(got()) != 1 {
		t.Fatalf("got %+v", got())
	}
	close(slow) // no picture came
	d.pictures.Wait()
	if len(got()) != 1 {
		t.Fatalf("something was sent for a picture that never came: %+v", got())
	}
}

// A 313 kB picture takes over ten seconds on a poor cellular link.
func TestSecurityDelivery_APictureHasTimeOnASlowLink(t *testing.T) {
	if limit := pictureHTTPClient().Timeout; limit < time.Minute {
		t.Errorf("a picture is given up after %s", limit)
	}
}

func TestSecurityDelivery_LinkDownQueuesTheTextWithoutThePicture(t *testing.T) {
	srv, got := securityFakeNtfy(t, 503)
	d, store := testDispatcher(t, ntfyTransport{config: ntfyConfig{Server: srv.URL, Topic: "x"}})
	d.dispatch(securityEvent(onePicture()), "", time.Now().Add(time.Second))
	d.pictures.Wait()
	if len(got()) != 1 {
		t.Fatalf("got %+v", got())
	}
	queued, err := store.DueNotifications(alarmNow.Add(time.Hour), 5, transportNtfy)
	if err != nil || len(queued) != 1 || strings.Contains(string(queued[0].Payload), "secret-picture") {
		t.Fatalf("queued %+v %v", queued, err)
	}
}

func TestSecurityDelivery_APictureNeverGoesToNtfySh(t *testing.T) {
	for _, server := range []string{"https://ntfy.sh", "https://NTFY.SH", "https://ntfy.sh.", "https://ntfy.sh:443", "http://eu.ntfy.sh"} {
		if err := (ntfyTransport{config: ntfyConfig{Server: server, Topic: "x"}}).sendPicture(context.Background(), notificationMessage{}, []byte("x")); err != errPictureToPublicServer {
			t.Errorf("%s: %v", server, err)
		}
	}
	away, got := securityFakeNtfy(t, 200)
	hop := httptest.NewServer(http.RedirectHandler(away.URL, http.StatusTemporaryRedirect))
	defer hop.Close()
	if err := (ntfyTransport{config: ntfyConfig{Server: hop.URL, Topic: "x"}}).sendPicture(context.Background(), notificationMessage{}, []byte("x")); err == nil || len(got()) != 0 {
		t.Errorf("a picture followed a redirect: %v", err)
	}
}

func TestSecurityDelivery_NoticesAreNotAlarms(t *testing.T) {
	r := newSecurityRig(t)
	n := r.c.noticeFor("restart", alarmStateWarn, "Helmcentral Restarted", "x")
	if !n.isReport() || n.title() != "Helmcentral Restarted" {
		t.Fatalf("%+v", n)
	}
	bus := &stubTransport{id: transportSignalK}
	ntfy := &stubTransport{id: transportNtfy}
	d := &alarmDispatcher{store: r.log, now: r.c.clock, transports: func() []notificationTransport { return []notificationTransport{bus, ntfy} }}
	d.dispatchAlarmReview(n, []string{transportNtfy})
	if bus.count() != 0 || ntfy.count() != 1 {
		t.Fatalf("bus %d ntfy %d", bus.count(), ntfy.count())
	}
}

// ----- routes -----

func securityCall(t *testing.T, method, path, body string) (int, map[string]any) {
	t.Helper()
	e := echo.New()
	var routes []apiRoute
	routes = append(routes, securityRoutes()...)
	routes = append(routes, alarmRoutes()...)
	routes = append(routes, alarmTransportRoutes()...)
	routes = append(routes, secretsRoutes()...)
	for _, route := range routes {
		e.Add(route.Method, route.Path, route.Handler)
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s: %d %q", method, path, rec.Code, rec.Body.String())
	}
	return rec.Code, out
}

func TestSecurityRoutes_ModeAndAcknowledge(t *testing.T) {
	r := newSecurityRig(t)
	if code, out := securityCall(t, "PUT", "/api/security/mode", `{"mode":"aboard"}`); code != 200 || out["effective"] != "aboard" {
		t.Fatalf("arming: %d %v", code, out)
	}
	r.person(2)
	r.step(time.Second)
	for _, id := range []string{"helmcentral:security:camera:2", "helmcentral%3Asecurity%3Acamera%3A2", "%68elmcentral%3asecurity:camera:2"} {
		code, out := securityCall(t, "POST", "/api/alarms/"+id+"/acknowledge", "")
		if code != 403 || out["needs_pin"] != true {
			t.Fatalf("acknowledging %s without a PIN: %d %v", id, code, out)
		}
	}
	if code, _ := securityCall(t, "POST", "/api/alarms/helmcentral:security:camera:2/silence", `{"pin":"`+testSecurityPIN+`"}`); code != 409 {
		t.Errorf("silencing: %d", code)
	}
	if code, out := securityCall(t, "POST", "/api/alarms/helmcentral%3Asecurity%3Acamera%3A2/acknowledge", `{"pin":"`+testSecurityPIN+`"}`); code != 200 {
		t.Fatalf("acknowledging: %d %v", code, out)
	}
	if len(r.c.active()) != 0 {
		t.Error("still live")
	}
	if code, out := securityCall(t, "PUT", "/api/security/mode", `{"mode":"off"}`); code != 403 || out["needs_pin"] != true {
		t.Fatalf("off without a PIN: %d %v", code, out)
	}
	if code, _ := securityCall(t, "PUT", "/api/security/mode", `{"mode":"off","pin":"`+testSecurityPIN+`"}`); code != 200 {
		t.Fatalf("off: %d", code)
	}
}

func TestSecurityRoutes_TheListSaysWhatModeItIsIn(t *testing.T) {
	newSecurityRig(t)
	if v, ok := buildAlarmsPayload()["security"].(securityView); !ok || !v.SetUp || v.Mode != securityOff {
		t.Fatalf("got %+v", buildAlarmsPayload()["security"])
	}
}

func TestSecurityRoutes_SettingsNeverShowTheSecrets(t *testing.T) {
	r := newSecurityRig(t)
	code, out := securityCall(t, "GET", "/api/security/settings", "")
	raw, _ := json.Marshal(out)
	if code != 200 || out["pin_set"] != true || out["password_set"] != true || strings.Contains(string(raw), `"pw"`) || strings.Contains(string(raw), "$2") {
		t.Fatalf("%d %s", code, raw)
	}
	body := `{"address":"192.0.2.5","username":"cam","cameras":[{"channel":1,"name":"Bow"}]`
	if code, _ := securityCall(t, "PUT", "/api/security/settings", body+`}`); code != 403 {
		t.Errorf("without a PIN: %d", code)
	}
	if code, out := securityCall(t, "PUT", "/api/security/settings", body+`,"pin":"`+testSecurityPIN+`"}`); code != 200 || len(out["cameras"].([]any)) != 1 {
		t.Errorf("with one: %d %v", code, out)
	}
	if code, _ := securityCall(t, "PUT", "/api/security/pin", `{"pin":"`+testSecurityPIN+`","new_pin":"654321"}`); code != 200 {
		t.Errorf("changing the PIN: %d", code)
	}
	if err := r.c.pin.check("654321"); err != nil {
		t.Error(err)
	}
	for _, key := range []string{securityPINSecret, securityPasswordSecret} {
		if code, _ := securityCall(t, "POST", "/api/settings/secrets", `{"`+key+`":""}`); code != 400 {
			t.Errorf("the secrets page wrote %s: %d", key, code)
		}
	}
}

func TestSecurityRoutes_NtfyIsGuardedToo(t *testing.T) {
	r := newSecurityRig(t)
	withCleanAlarmTransportsState(t)
	on := `"ntfy":{"enabled":true,"server":"http://192.0.2.9","topic":"boat"}`
	pin := `,"security_pin":"` + testSecurityPIN + `"`
	if code, out := securityCall(t, "POST", "/api/alarm-transports", `{`+on+`}`); code != 403 || out["needs_pin"] != true {
		t.Fatalf("turning ntfy on without a PIN: %d %v", code, out)
	}
	if code, out := securityCall(t, "POST", "/api/alarm-transports", `{`+on+pin+`}`); code != 200 {
		t.Fatalf("with one: %d %v", code, out)
	}
	if code, _ := securityCall(t, "POST", "/api/alarm-transports", `{`+on+`,"webpush":{"enabled":false},"watchdog":{"heartbeat_minutes":5}}`); code != 200 {
		t.Errorf("a change that leaves ntfy alone: %d", code)
	}
	if code, _ := securityCall(t, "POST", "/api/settings/secrets", `{"NTFY_TOKEN":"other"}`); code != 403 {
		t.Errorf("changing the ntfy token without a PIN: %d", code)
	}
	if code, _ := securityCall(t, "POST", "/api/settings/secrets", `{"NTFY_TOKEN":"other"`+pin+`}`); code != 200 {
		t.Errorf("with one: %d", code)
	}
	if code, _ := securityCall(t, "POST", "/api/settings/secrets", `{"NTFY_TOKEN":"other","SMTP_PASSWORD":"x"}`); code != 200 {
		t.Errorf("the same token again: %d", code)
	}
	t.Setenv("NTFY_TOKEN", "from-the-environment")
	if code, _ := securityCall(t, "POST", "/api/settings/secrets/import-env", ``); code != 403 {
		t.Errorf("importing another ntfy token without a PIN: %d", code)
	}
	if got, _, _ := globalSecretsStore.Get("NTFY_TOKEN"); got != "other" {
		t.Errorf("the refused import replaced the token")
	}
	if code, _ := securityCall(t, "POST", "/api/settings/secrets/import-env", `{"security_pin":"`+testSecurityPIN+`"}`); code != 200 {
		t.Errorf("with one: %d", code)
	}
	if code, _ := securityCall(t, "POST", "/api/settings/secrets/import-env", ``); code != 200 {
		t.Errorf("importing the same token again: %d", code)
	}
	if err := r.c.pin.reset(); err != nil {
		t.Fatal(err)
	}
	if code, _ := securityCall(t, "POST", "/api/settings/secrets", `{"NTFY_TOKEN":"third"}`); code != 200 {
		t.Errorf("with no PIN set: %d", code)
	}
}

// ----- what Mate and the heartbeat are told -----

func TestSecurity_MateAndTheHeartbeatAreNotTold(t *testing.T) {
	r := newSecurityRig(t)
	r.away()
	r.person(2)
	r.step(time.Second)
	d := assistantProductionToolDeps(filepath.Join(t.TempDir(), "settings.yaml"))
	for _, a := range d.activeAlarms() {
		if isSecurityRule(a.RuleID) {
			t.Errorf("Mate's list has %s", a.Label)
		}
	}
	id := securityCameraRuleID(2)
	if _, err := d.findAlarmContextSubject(id); err == nil {
		t.Error("Mate can ask about it by rule")
	}
	rows, _ := r.log.Recent(1)
	if _, err := d.findAlarmContextSubject(rows[0].ID); err == nil {
		t.Error("Mate can ask about it by its log row")
	}
	from, to := r.now.Add(-time.Hour), r.now.Add(time.Hour)
	if g, err := r.log.RaisedSummary(from, to, nil); err != nil || len(g) != 0 {
		t.Errorf("a watch report counts it: %+v %v", g, err)
	}
	if g, err := r.log.ChangedBetween(from, to, ""); err != nil || len(g) != 0 {
		t.Errorf("another alarm's review lists it: %+v %v", g, err)
	}
	if g, err := r.log.OverlappingBetween(from, to); err != nil || len(g) != 0 {
		t.Errorf("it stops the boat's normal being learned: %+v %v", g, err)
	}
	if n := len(heartbeatAlarms()); n != 0 {
		t.Errorf("the heartbeat counts %d", n)
	}
	if len(activeAlarms()) != 1 {
		t.Error("the operator's own list lost it")
	}
}
