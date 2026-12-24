package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

/*
The camera recorder (ADR 0321): its detections as they happen, and a picture on
request. Everything here only reads. The password is only ever sent as an HTTP
digest, never readable, and a refused login is not tried again: repeated
attempts can lock the recorder's account.
*/

const (
	recorderEventsPath = "/cgi-bin/eventManager.cgi?action=attach&codes=[CrossRegionDetection]&heartbeat=5"
	recorderEventCode  = "CrossRegionDetection"

	recorderMaxPart    = 1 << 20
	recorderMaxPicture = 8 << 20
)

var (
	errRecorderRefused = errors.New("the recorder refused the user name or password")
	errRecorderSilent  = errors.New("the recorder went quiet")
)

type recorderConfig struct {
	Address  string // host, host:port or http://host
	User     string
	Password string
}

// recorderEvent is one detection starting or stopping. Target is what the
// recorder says it saw ("Human"), empty when it could not be read.
type recorderEvent struct {
	Action  string
	Channel int
	EventID int64
	Target  string
}

type recorderClient struct {
	cfg  recorderConfig
	http *http.Client
}

func newRecorderClient(cfg recorderConfig) *recorderClient {
	return &recorderClient{cfg: cfg, http: &http.Client{
		// No overall timeout: the event stream never ends. Connecting and
		// answering are timed here, and listen times the silence between parts.
		Transport: &http.Transport{
			DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
			ResponseHeaderTimeout: 10 * time.Second,
			DisableKeepAlives:     true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func recorderBaseURL(address string) string {
	if strings.Contains(address, "://") {
		return strings.TrimRight(address, "/")
	}
	return "http://" + address
}

// get signs in and returns the answer, whose body the caller closes.
func (c *recorderClient) get(ctx context.Context, path string) (*http.Response, error) {
	send := func(authorization string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, recorderBaseURL(c.cfg.Address)+path, nil)
		if err != nil {
			return nil, err
		}
		if authorization != "" {
			req.Header.Set("Authorization", authorization)
		}
		return c.http.Do(req)
	}

	// The first 401 is only the challenge. One to a request that carried the
	// login is a refusal, unless the recorder says its nonce had gone stale.
	resp, err := send("")
	for login := 0; err == nil && resp.StatusCode == http.StatusUnauthorized; login++ {
		challenge := resp.Header.Get("WWW-Authenticate")
		resp.Body.Close()
		if login > 0 && (login > 1 || !strings.EqualFold(parseDigestFields(challenge)["stale"], "true")) {
			return nil, errRecorderRefused
		}
		authorization, digestErr := digestAuthorization(challenge, c.cfg.User, c.cfg.Password, path)
		if digestErr != nil {
			return nil, digestErr
		}
		resp, err = send(authorization)
	}
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("the recorder answered %d", resp.StatusCode)
	}
	return resp, nil
}

// listen holds the event stream open, calling alive once connected and for
// every part, and event for every detection. It returns when the stream ends,
// ctx is cancelled, or nothing has arrived for silence.
func (c *recorderClient) listen(ctx context.Context, silence time.Duration, alive func(), event func(recorderEvent)) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	resp, err := c.get(ctx, recorderEventsPath)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	quiet := time.AfterFunc(silence, func() { cancel(errRecorderSilent) })
	defer quiet.Stop()
	alive()
	reader := bufio.NewReader(resp.Body)
	for {
		body, err := readRecorderPart(reader)
		if err != nil {
			if cause := context.Cause(ctx); cause != nil {
				return cause
			}
			return fmt.Errorf("the recorder's event stream ended: %w", err)
		}
		quiet.Reset(silence)
		alive()
		ev, ok, err := parseRecorderEvent(body)
		if err != nil {
			log.Printf("security: unreadable event from the recorder: %v", err)
		}
		if ok {
			event(ev)
		}
	}
}

// snapshot is the camera's picture now, as a JPEG.
func (c *recorderClient) snapshot(ctx context.Context, channel int) ([]byte, error) {
	resp, err := c.get(ctx, "/cgi-bin/snapshot.cgi?channel="+strconv.Itoa(channel))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, recorderMaxPicture+1))
	if err != nil {
		return nil, err
	}
	if len(data) > recorderMaxPicture || !bytes.HasPrefix(data, []byte{0xff, 0xd8}) {
		return nil, fmt.Errorf("the recorder's answer was not a JPEG picture (%d bytes)", len(data))
	}
	return data, nil
}

// readRecorderPart reads one part of the multipart stream by its
// Content-Length. mime/multipart is not used: it finds a part's end by the next
// boundary, so it would hold each event back until the one after it.
func readRecorderPart(r *bufio.Reader) (string, error) {
	length, inHeaders := -1, false
	for {
		raw, err := r.ReadSlice('\n')
		if err != nil {
			if err == io.EOF && !inHeaders && len(raw) == 0 {
				return "", io.EOF
			}
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return "", fmt.Errorf("part header: %w", err)
		}
		line := strings.TrimSpace(string(raw))
		if line == "" {
			if !inHeaders {
				continue // blank lines between parts
			}
			if length < 0 {
				return "", errors.New("part has no Content-Length")
			}
			break
		}
		inHeaders = true
		if name, value, ok := strings.Cut(line, ":"); ok && strings.EqualFold(name, "Content-Length") {
			n, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil || n < 0 || n > recorderMaxPart {
				return "", fmt.Errorf("part has Content-Length %q", strings.TrimSpace(value))
			}
			length = n
		}
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(r, body); err != nil {
		return "", fmt.Errorf("part body: %w", errors.Join(err, io.ErrUnexpectedEOF))
	}
	return strings.TrimSpace(string(body)), nil
}

// parseRecorderEvent reads "Code=...;action=Start;index=1;data={...}". ok is
// false for a heartbeat or another kind of event. Details that can't be read
// give an error with ok still true: the detection itself is not in doubt.
func parseRecorderEvent(body string) (ev recorderEvent, ok bool, err error) {
	head, data, hasData := strings.Cut(body, ";data=")
	fields := map[string]string{}
	for _, field := range strings.Split(head, ";") {
		if name, value, found := strings.Cut(field, "="); found {
			fields[name] = strings.TrimSpace(value)
		}
	}
	if fields["Code"] != recorderEventCode {
		return ev, false, nil
	}
	index, err := strconv.Atoi(fields["index"])
	if err != nil || index < 0 {
		return ev, false, fmt.Errorf("detection with index %q", fields["index"])
	}
	// The event stream counts channels from 0, the recorder's screens from 1.
	ev = recorderEvent{Action: fields["action"], Channel: index + 1}
	if !hasData {
		return ev, true, nil
	}
	var detail struct {
		EventID int64
		Object  struct{ ObjectType string }
	}
	if err := json.Unmarshal([]byte(data), &detail); err != nil {
		return ev, true, fmt.Errorf("details of a detection on channel %d: %w", ev.Channel, err)
	}
	ev.EventID, ev.Target = detail.EventID, detail.Object.ObjectType
	return ev, true, nil
}

var digestField = regexp.MustCompile(`(\w+)=(?:"([^"]*)"|([^\s,]+))`)

func parseDigestFields(header string) map[string]string {
	fields := map[string]string{}
	for _, m := range digestField.FindAllStringSubmatch(header, -1) {
		fields[strings.ToLower(m[1])] = m[2] + m[3]
	}
	return fields
}

func md5Hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

// digestAuthorization answers an RFC 7616 challenge. MD5 is the recorder's
// choice, not Helmcentral's: it offers nothing else.
func digestAuthorization(challenge, user, password, uri string) (string, error) {
	if !strings.HasPrefix(strings.ToLower(challenge), "digest ") {
		return "", errors.New("the recorder did not offer digest login, so the password was not sent")
	}
	c := parseDigestFields(challenge)
	if alg := c["algorithm"]; alg != "" && !strings.EqualFold(alg, "MD5") {
		return "", fmt.Errorf("the recorder asked for %s login, which Helmcentral does not support", alg)
	}
	if qop := c["qop"]; !strings.Contains(","+strings.ReplaceAll(qop, " ", "")+",", ",auth,") {
		return "", fmt.Errorf("the recorder asked for login protection %q, which Helmcentral does not support", qop)
	}
	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	cnonce := hex.EncodeToString(random)
	response := md5Hex(strings.Join([]string{
		md5Hex(user + ":" + c["realm"] + ":" + password), c["nonce"], "00000001", cnonce, "auth", md5Hex("GET:" + uri)}, ":"))
	header := fmt.Sprintf(`Digest username="%s", realm="%s", nonce="%s", uri="%s", qop=auth, nc=00000001, cnonce="%s", response="%s"`,
		user, c["realm"], c["nonce"], uri, cnonce, response)
	if c["opaque"] != "" {
		header += fmt.Sprintf(`, opaque="%s"`, c["opaque"])
	}
	return header, nil
}
