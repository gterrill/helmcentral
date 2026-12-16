package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

/*
A one-shot write to a SignalK switch. A bridge between SignalK and a switch
may turn a command into a toggle at the device, so a command that is sent
twice by accident can undo itself. generatorPut resends after any error and
putSignalKValue counts a 202 as done and throws the answer away, so neither is
used here.

putSwitchOnce sends exactly one PUT. It resends only when SignalK answers 401,
which means the login was refused before anything acted, and then once, with a
fresh token. A 202 means SignalK has accepted the command and is still waiting
on the device: the request's href is followed until it completes or the wait
ends, and the final status code and message are handed back.
*/

const (
	// switchPutWait is how long a pending request is followed.
	switchPutWait = 15 * time.Second
	// switchPutPoll is how often a pending request is asked after.
	switchPutPoll = 250 * time.Millisecond
	// switchPutRequestTimeout bounds each HTTP exchange on its own.
	switchPutRequestTimeout = 5 * time.Second
)

// switchPutConfig says where to send the PUT and how to log in. A test sets the
// wait and poll small; zero means the production values.
type switchPutConfig struct {
	BaseURL string
	// Token returns the bearer token. refresh is true when the last one was
	// refused, and asks for a new login.
	Token  func(refresh bool) (string, error)
	Client *http.Client
	Wait   time.Duration
	Poll   time.Duration
}

// switchPutResult is what the switch's request came to.
//
// Done is true when SignalK gave a final answer: Status is then its status
// code (200 for a command that worked) and Message its words. Done is false
// when there was no final answer, because the connection failed (Err) or the
// request was still pending when the wait ended. A command with no final
// answer may still have been acted on.
type switchPutResult struct {
	Done    bool
	Status  int
	Message string
	Err     error
}

// switchPutBody is the part of SignalK's PUT answer that is read.
type switchPutBody struct {
	State      string `json:"state"`
	StatusCode int    `json:"statusCode"`
	Message    string `json:"message"`
	Href       string `json:"href"`
}

func putSwitchOnce(ctx context.Context, cfg switchPutConfig, path string, value any) switchPutResult {
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: switchPutRequestTimeout}
	}
	if cfg.Wait <= 0 {
		cfg.Wait = switchPutWait
	}
	if cfg.Poll <= 0 {
		cfg.Poll = switchPutPoll
	}
	body, err := json.Marshal(map[string]any{"value": value})
	if err != nil {
		return switchPutResult{Err: err}
	}
	url := strings.TrimRight(cfg.BaseURL, "/") + "/signalk/v1/api/vessels/self/" + strings.ReplaceAll(strings.Trim(path, "."), ".", "/")

	refresh := false
	for attempt := 0; ; attempt++ {
		token, err := cfg.Token(refresh)
		if err != nil {
			return switchPutResult{Err: err}
		}
		status, answer, raw, err := sendSwitchPut(ctx, cfg.Client, url, body, token)
		if err != nil {
			return switchPutResult{Err: err}
		}
		// A 401 was turned away before it acted, so one more try with a new
		// login cannot send the command twice. Nothing else is ever resent.
		if status == http.StatusUnauthorized && attempt == 0 && token != "" {
			refresh = true
			continue
		}
		return finishSwitchPut(ctx, cfg, status, answer, raw)
	}
}

func sendSwitchPut(ctx context.Context, client *http.Client, url string, body []byte, token string) (int, switchPutBody, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, bytes.NewReader(body))
	if err != nil {
		return 0, switchPutBody{}, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return doSwitchRequest(client, req)
}

func doSwitchRequest(client *http.Client, req *http.Request) (int, switchPutBody, string, error) {
	resp, err := client.Do(req)
	if err != nil {
		return 0, switchPutBody{}, "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return 0, switchPutBody{}, "", err
	}
	var answer switchPutBody
	_ = json.Unmarshal(raw, &answer)
	return resp.StatusCode, answer, strings.TrimSpace(string(raw)), nil
}

// finishSwitchPut turns the first answer into a result, following a pending
// request until it completes.
func finishSwitchPut(ctx context.Context, cfg switchPutConfig, status int, answer switchPutBody, raw string) switchPutResult {
	if !strings.EqualFold(answer.State, "PENDING") && status != http.StatusAccepted {
		return finalSwitchPut(status, answer, raw)
	}
	if answer.Href == "" {
		return switchPutResult{Status: status, Message: "SignalK accepted the command and gave no way to follow it"}
	}
	href := strings.TrimRight(cfg.BaseURL, "/") + "/" + strings.TrimLeft(answer.Href, "/")
	deadline := time.NewTimer(cfg.Wait)
	defer deadline.Stop()
	poll := time.NewTimer(cfg.Poll)
	defer poll.Stop()
	for {
		select {
		case <-ctx.Done():
			return switchPutResult{Err: ctx.Err()}
		case <-deadline.C:
			return switchPutResult{Status: status, Message: fmt.Sprintf("no final answer in %s", cfg.Wait)}
		case <-poll.C:
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, href, nil)
		if err != nil {
			return switchPutResult{Err: err}
		}
		if token, terr := cfg.Token(false); terr == nil && token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		code, next, nextRaw, err := doSwitchRequest(cfg.Client, req)
		if err == nil && strings.EqualFold(next.State, "COMPLETED") {
			return finalSwitchPut(code, next, nextRaw)
		}
		// A failed look is not a final answer: ask again until the wait ends.
		poll.Reset(cfg.Poll)
	}
}

// finalSwitchPut reads a completed answer. The request's own statusCode wins
// over the HTTP status, because SignalK reports the device's outcome in it.
func finalSwitchPut(httpStatus int, answer switchPutBody, raw string) switchPutResult {
	status := httpStatus
	if answer.StatusCode != 0 {
		status = answer.StatusCode
	}
	message := answer.Message
	if message == "" && answer.State == "" {
		message = raw
	}
	if len(message) > 200 {
		message = message[:200]
	}
	return switchPutResult{Done: true, Status: status, Message: message}
}

// signalKSwitchPutConfig is the production wiring: the SignalK address from
// the settings and the login Helmcentral holds.
func signalKSwitchPutConfig() (switchPutConfig, error) {
	settingsPath := getEnv("SETTINGS_FILE", "../settings.yaml")
	address, port, err := loadSignalKSettings(settingsPath)
	if err != nil {
		return switchPutConfig{}, fmt.Errorf("could not read the SignalK connection settings: %w", err)
	}
	url := buildSignalKURL(address, port)
	return switchPutConfig{
		BaseURL: url,
		Token: func(refresh bool) (string, error) {
			username, password, err := loadSignalKCredentials(settingsPath)
			if err != nil {
				return "", fmt.Errorf("could not read the SignalK credentials: %w", err)
			}
			if refresh {
				invalidateSignalKToken()
			}
			return acquireSignalKToken(url, username, password)
		},
	}, nil
}
