package main

import "time"

// The evidence stream is a further SignalK websocket that asks for every
// source's values (sourcePolicy=all). The main stream carries only the winning
// source of each path, so a device that shares all its paths with another, such
// as one of several chargers on a bank, looks like it has stopped. This stream
// is used only as evidence that a source is still sending: it can veto a silent
// verdict and nothing else. Readings still come from the main stream alone.

// signalKEvidenceStreamPath carries sourcePolicy in the URL: SignalK ignores it
// inside a subscribe entry.
const signalKEvidenceStreamPath = "/signalk/v1/stream?subscribe=none&sourcePolicy=all"

// signalKEvidencePeriod is how often each path is sent. Measured on the boat
// 2026-12-29: 27 messages a second at 15 s, against 162 at 1 s. It only has to
// be well inside the 120 s floor of the silent threshold.
const signalKEvidencePeriod = 15 * time.Second

func evidenceSubscription() signalKSubscribeMessage {
	return signalKSubscribeMessage{
		Context: "vessels.self",
		Subscribe: []signalKSubscribeEntry{{
			Path:   "*",
			Policy: "fixed",
			Period: int(signalKEvidencePeriod / time.Millisecond),
		}},
	}
}

func newSignalKEvidenceClient(snapshot *signalKSnapshot, settingsPath string) *signalKStreamClient {
	c := newStreamClientBase(settingsPath, signalKEvidenceStreamPath)
	c.name = "signalk evidence stream"
	c.subscription = evidenceSubscription
	// The snapshot's connected state belongs to the main stream.
	c.onOpen = func() func() { return func() {} }
	c.onDelta = func(delta signalKDelta) { snapshot.noteSourcesHeard(delta, c.now()) }
	return c
}
