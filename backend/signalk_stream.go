package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
)

// subscribe=none, then an explicit subscription sent on connect (see
// streamSubscription). The server's built-in modes are all-or-nothing on rate:
// subscribe=all measured at ~333 frames/s against the live boat, with
// navigation.headingMagnetic alone at 40Hz. Every frame costs a websocket read
// and a json.Unmarshal — together 70% of this process's CPU — and is then
// overwritten before anything reads it, because nothing here consumes faster
// than 1Hz (alarm evaluator 1s, anchor drag 5s, SSE telemetry stream 1s).
// Asking for what we actually use is the only way to say that.
//
// sendMeta=all makes the server send each path's meta (units, display hints)
// as updates of their own. Without it the stream never carries a unit, and
// nothing else in this process supplies one (ADR 0193). Measured against the
// boat: ~600 meta frames, none over 1.3KB, in the first burst.
const signalKStreamPath = "/signalk/v1/stream?subscribe=none&sendMeta=all"

// streamSubscription is sent immediately after the handshake. It caps the rate
// without narrowing coverage:
//
//   - context vessels.* keeps other vessels, which nearby-vessels needs. They
//     are only ~2.3% of frame volume, so narrowing to vessels.self would cost
//     that feature everything and save almost nothing.
//   - path "*" keeps every path, including any the operator has mapped to a
//     widget in settings.yaml. Only the rate is capped, never the coverage.
//   - policy fixed with period buffers each window and delivers the latest
//     value per (context, $source, path) when it closes (signalk-server's
//     subscriptionmanager.ts: bufferWithTime(period)). This used to be policy
//     instant with minPeriod, which sounds equivalent, "no more than once a
//     second" either way, but the server implements instant+minPeriod as
//     Bacon's debounceImmediate(minPeriod): the first value in the window
//     passes and every later one inside it is dropped, not deferred. A path
//     that raises and clears inside one window loses the clear outright and
//     looks live until it next changes, one of the ways a bus notification
//     goes stale in this snapshot (ADR 0086). fixed+period cannot lose the
//     final value: the window is buffered and the last value per path is
//     the one delivered, which is all a consumer this slow ever wanted.
//     Measured against the boat, fixed costs more frames than instant did
//     (210/s against 159/s); that cost is accepted for the correctness.
const streamSubscribePeriodMS = 1000

// Period is omitted when zero: the motion stream's instant policy carries none
// (signalk_motion_stream.go). The main stream always sets it.
type signalKSubscribeEntry struct {
	Path   string `json:"path"`
	Policy string `json:"policy"`
	Period int    `json:"period,omitempty"`
}

type signalKSubscribeMessage struct {
	Context   string                  `json:"context"`
	Subscribe []signalKSubscribeEntry `json:"subscribe"`
}

func streamSubscription() signalKSubscribeMessage {
	return signalKSubscribeMessage{
		Context: "vessels.*",
		Subscribe: []signalKSubscribeEntry{{
			Path:   "*",
			Policy: "fixed",
			Period: streamSubscribePeriodMS,
		}},
	}
}

const (
	defaultStreamMinBackoff = 1 * time.Second
	defaultStreamMaxBackoff = 30 * time.Second

	// coder/websocket defaults to a 32KiB message read limit, and going over it
	// is a fatal connection error, not a dropped frame. SignalK replays its
	// whole model as the initial state dump on every subscribe, and that dump
	// includes one radar-plugin frame carrying a null for each of the ~6,000
	// radar target ids it has ever seen: 402KB measured against the boat. Under the
	// default limit the client died on that frame every single time it
	// connected, so run's reconnect loop below spun for three days against a
	// stream it could never read past, and the whole dashboard sat frozen on
	// snapshot values hours stale. Ten times the largest frame observed, which
	// leaves room for the target list to grow while still bounding what one
	// message can make this process allocate.
	signalKStreamReadLimit = 4 << 20

	// How far ahead of receipt an update's own timestamp may be. One stamped
	// further ahead would count as the newest until the clock caught up, so
	// the streams that go by that timestamp drop it.
	signalKMaxFuture = 5 * time.Second

	// A connection that survived this long is treated as evidence the endpoint
	// is healthy, so the next drop retries promptly instead of inheriting the
	// backoff grown by an earlier outage.
	streamStableDuration = 10 * time.Second
)

func buildSignalKStreamURL(address string, port int) string {
	return signalKStreamURLFor(address, port, signalKStreamPath)
}

// signalKStreamURLFor maps the server's http(s) base to ws(s) and appends the
// stream path and query. The main stream and the motion stream differ only in
// the query.
func signalKStreamURLFor(address string, port int, pathAndQuery string) string {
	base := buildSignalKURL(address, port)

	switch {
	case strings.HasPrefix(base, "https://"):
		base = "wss://" + strings.TrimPrefix(base, "https://")
	case strings.HasPrefix(base, "http://"):
		base = "ws://" + strings.TrimPrefix(base, "http://")
	}

	return base + pathAndQuery
}

// signalKStreamClient keeps a consumer fed from a SignalK delta stream,
// reconnecting for as long as its context lives. The main stream's consumer is
// a signalKSnapshot; the motion stream's is a motionAccumulator
// (signalk_motion_stream.go). Everything else is shared: URL and token
// handling, the read limit, reconnect and backoff.
type signalKStreamClient struct {
	settingsPath string

	// name prefixes every log line, so two streams in one log can be told apart.
	name string
	// subscription is the message sent right after the handshake.
	subscription func() signalKSubscribeMessage
	// onOpen runs once the subscription is sent; the function it returns runs
	// when the connection ends.
	onOpen func() (onClose func())
	// onDelta takes every frame that parses, the opening hello frame included.
	onDelta func(delta signalKDelta)

	minBackoff time.Duration
	maxBackoff time.Duration
	now        func() time.Time

	// Injectable so tests can point the client at a stub without writing
	// settings, and drive the reauth path without a live SignalK server.
	resolveURLs     func() (streamURL string, httpBaseURL string, err error)
	acquireToken    func(httpBaseURL string) (string, error)
	invalidateToken func()
}

func newSignalKStreamClient(snapshot *signalKSnapshot, settingsPath string) *signalKStreamClient {
	c := newStreamClientBase(settingsPath, signalKStreamPath)
	c.name = "signalk stream"
	c.subscription = streamSubscription
	c.onOpen = func() func() {
		snapshot.setConnected(true)
		snapshot.markStreamConnected(c.now())
		return func() { snapshot.setConnected(false) }
	}
	c.onDelta = func(delta signalKDelta) {
		// The server's opening frame is metadata (name, version, self, roles)
		// with no updates at all. It is the only place the self context is
		// named, so it must be captured before the no-updates skip.
		if delta.Self != "" {
			snapshot.setSelfContext(delta.Self)
		}

		if len(delta.Updates) == 0 {
			return
		}

		snapshot.applyDelta(delta, c.now())
	}
	return c
}

// newStreamClientBase holds what every SignalK stream client shares: where the
// server is, how to authenticate, and the reconnect timing. pathAndQuery is the
// stream endpoint with its subscribe mode.
func newStreamClientBase(settingsPath, pathAndQuery string) *signalKStreamClient {
	return &signalKStreamClient{
		settingsPath: settingsPath,
		minBackoff:   defaultStreamMinBackoff,
		maxBackoff:   defaultStreamMaxBackoff,
		now:          func() time.Time { return time.Now().UTC() },
		resolveURLs: func() (string, string, error) {
			address, port, err := loadSignalKSettings(settingsPath)
			if err != nil {
				return "", "", fmt.Errorf("signalk settings unreadable: %w", err)
			}
			return signalKStreamURLFor(address, port, pathAndQuery), buildSignalKURL(address, port), nil
		},
		acquireToken: func(httpBaseURL string) (string, error) {
			username, password, err := loadSignalKCredentials(settingsPath)
			if err != nil {
				return "", fmt.Errorf("could not read the SignalK credentials: %w", err)
			}
			return acquireSignalKToken(httpBaseURL, username, password)
		},
		invalidateToken: invalidateSignalKToken,
	}
}

// run blocks until ctx is cancelled, reconnecting with exponential backoff.
// Every attempt is logged: the fallback policy requires retry behaviour to be
// loud rather than silently papering over an unreachable server.
func (c *signalKStreamClient) run(ctx context.Context) {
	backoff := c.minBackoff

	for {
		if ctx.Err() != nil {
			return
		}

		streamURL, httpBaseURL, err := c.resolveURLs()
		if err != nil {
			// No server was chosen, so none is dialled: the default host is
			// not the boat's. The stream stays disconnected, which the
			// dashboard shows, and the next attempt re-reads the settings.
			log.Printf("%s: not connecting, %v; retrying in %s", c.name, err, backoff)
		} else {
			connectedAt := c.now()
			err = c.connectOnce(ctx, streamURL, httpBaseURL)
			if ctx.Err() != nil {
				return
			}

			if c.now().Sub(connectedAt) >= streamStableDuration {
				backoff = c.minBackoff
			}

			log.Printf("%s: %s disconnected (%v); reconnecting in %s", c.name, streamURL, err, backoff)
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}

		backoff *= 2
		if backoff > c.maxBackoff {
			backoff = c.maxBackoff
		}
	}
}

// connectOnce dials and pumps deltas into the snapshot until the connection
// fails or ctx is cancelled. It always returns a non-nil error describing why
// it stopped.
func (c *signalKStreamClient) connectOnce(ctx context.Context, streamURL, httpBaseURL string) error {
	conn, err := c.dial(ctx, streamURL, httpBaseURL)
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	conn.SetReadLimit(signalKStreamReadLimit)

	// Sent before marking connected: with subscribe=none the server sends
	// nothing until it arrives, so a failure here is a dead stream, not a
	// degraded one. Surface it rather than sitting silently on an idle socket
	// — the signalk-stream watchdog would eventually fire, but the reason
	// belongs in the log at the point it happened.
	subscription, err := json.Marshal(c.subscription())
	if err != nil {
		return fmt.Errorf("%s: encoding subscription: %w", c.name, err)
	}
	if err := conn.Write(ctx, websocket.MessageText, subscription); err != nil {
		return fmt.Errorf("%s: sending subscription: %w", c.name, err)
	}

	onClose := c.onOpen()
	defer onClose()

	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return err
		}

		var delta signalKDelta
		if err := json.Unmarshal(data, &delta); err != nil {
			// Dropping the session over one corrupt frame would reset every
			// path to unseen for the whole backoff; the next frame usually parses.
			log.Printf("%s: skipping unparseable frame: %v", c.name, err)
			continue
		}

		c.onDelta(delta)
	}
}

func (c *signalKStreamClient) dial(ctx context.Context, streamURL, httpBaseURL string) (*websocket.Conn, error) {
	token, err := c.acquireToken(httpBaseURL)
	if err != nil {
		log.Printf("%s: token acquisition failed, dialling anonymously: %v", c.name, err)
	}

	conn, response, err := dialSignalKStream(ctx, streamURL, token)
	if err == nil {
		return conn, nil
	}

	// Mirrors the write paths' retry-once idiom (signalk_rest.go): a
	// rejected token is nearly always an expired one.
	if token == "" || response == nil || response.StatusCode != http.StatusUnauthorized {
		return nil, withDialStatus(err, response)
	}

	c.invalidateToken()
	token, tokenErr := c.acquireToken(httpBaseURL)
	if tokenErr != nil {
		return nil, fmt.Errorf("signalk stream reauth failed: %w", tokenErr)
	}

	conn, response, err = dialSignalKStream(ctx, streamURL, token)
	return conn, withDialStatus(err, response)
}

// withDialStatus adds the HTTP status of a refused upgrade to the dial error,
// so a 429 from SignalK's per-IP connection limit or login rate limit shows in
// the log instead of a bare "failed to WebSocket dial".
func withDialStatus(err error, response *http.Response) error {
	if err == nil || response == nil {
		return err
	}
	return fmt.Errorf("%w (HTTP %d)", err, response.StatusCode)
}

func dialSignalKStream(ctx context.Context, streamURL, token string) (*websocket.Conn, *http.Response, error) {
	options := &websocket.DialOptions{}
	if token != "" {
		options.HTTPHeader = http.Header{"Authorization": []string{"Bearer " + token}}
	}

	return websocket.Dial(ctx, streamURL, options)
}
