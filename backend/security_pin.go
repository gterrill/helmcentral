package main

import (
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"regexp"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

/*
The PIN that turns the security alarm down (ADR 0321). Its hash and the
recorder's password are in the secrets store under names that are not in
knownSecretKeys, so the secrets page can neither show nor replace them.
*/

const (
	securityPINSecret      = "SECURITY_PIN_HASH"
	securityPasswordSecret = "SECURITY_RECORDER_PASSWORD"

	securityPINFreeTries = 5
	securityPINWait      = 30 * time.Second
)

var securityPINShape = regexp.MustCompile(`^[0-9]{6,12}$`)

// securityRefusal is an answer the operator can act on.
type securityRefusal struct {
	Status     int    `json:"-"`
	Message    string `json:"error"`
	NeedsPIN   bool   `json:"needs_pin,omitempty"`
	RetryAfter int    `json:"retry_after,omitempty"` // seconds
}

func (r *securityRefusal) Error() string { return r.Message }

func refuseSecurity(status int, message string) error {
	return &securityRefusal{Status: status, Message: message}
}

// securityPIN checks the PIN. Wrong tries draw on one allowance shared by
// everyone: an address can be forged on the boat's network, so counting by
// address would count nothing. It runs dry but refills, so it never locks the
// operator out for good.
type securityPIN struct {
	cost    int
	clock   func() time.Time
	tripped func() // told once when the allowance runs out

	mu    sync.Mutex
	used  float64
	at    time.Time
	told  bool
	setMu sync.Mutex // one change of PIN at a time
}

func (p *securityPIN) hash() (string, bool, error) {
	if globalSecretsStore == nil {
		return "", false, errors.New("the secrets store is not open")
	}
	hash, set, err := globalSecretsStore.Get(securityPINSecret)
	if err != nil {
		return "", false, fmt.Errorf("read the security PIN: %w", err)
	}
	return hash, set, nil
}

// check is nil for the right PIN. A try is counted before the PIN is compared,
// so tries made at the same moment can't share one place in the allowance.
func (p *securityPIN) check(pin string) error {
	hash, set, err := p.hash()
	if err != nil {
		return err
	}
	if !set {
		return refuseSecurity(http.StatusConflict, "Set a security PIN first, in Settings > Security alarm.")
	}
	if pin == "" {
		return &securityRefusal{Status: http.StatusForbidden, Message: "Enter the security PIN.", NeedsPIN: true}
	}
	if wait := p.take(); wait > 0 {
		seconds := int(math.Ceil(wait.Seconds()))
		return &securityRefusal{Status: http.StatusTooManyRequests, NeedsPIN: true, RetryAfter: seconds,
			Message: fmt.Sprintf("Too many wrong PINs. Try again in %d seconds.", seconds)}
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(pin)); err != nil {
		if !errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) && !errors.Is(err, bcrypt.ErrPasswordTooLong) {
			return fmt.Errorf("compare the security PIN: %w", err)
		}
		log.Printf("security: a wrong PIN was entered")
		if p.ranOut() && p.tripped != nil {
			p.tripped()
		}
		return &securityRefusal{Status: http.StatusForbidden, Message: "That PIN is wrong.", NeedsPIN: true}
	}
	p.mu.Lock()
	p.used, p.told = 0, false
	p.mu.Unlock()
	return nil
}

// take counts one try, or says how long until there is one to take.
func (p *securityPIN) take() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.clock()
	p.used = max(0, p.used-float64(now.Sub(p.at))/float64(securityPINWait))
	p.at = now
	if p.used == 0 {
		p.told = false // a new burst is news again
	}
	if over := p.used + 1 - securityPINFreeTries; over > 1e-9 {
		return time.Duration(over * float64(securityPINWait))
	}
	p.used++
	return 0
}

// ranOut is true once, when the last try of the allowance was wrong.
func (p *securityPIN) ranOut() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.told || p.used+1 <= securityPINFreeTries {
		return false
	}
	p.told = true
	return true
}

// set changes the PIN. The first one needs no PIN, as there is none to give.
func (p *securityPIN) set(current, next string) error {
	p.setMu.Lock()
	defer p.setMu.Unlock()
	_, exists, err := p.hash()
	if err != nil {
		return err
	}
	if exists {
		if err := p.check(current); err != nil {
			return err
		}
	}
	if !securityPINShape.MatchString(next) {
		return refuseSecurity(http.StatusBadRequest, "The PIN must be 6 to 12 digits.")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(next), p.cost)
	if err != nil {
		return fmt.Errorf("hash the security PIN: %w", err)
	}
	return globalSecretsStore.Set(securityPINSecret, string(hash))
}

// reset forgets the PIN. Only the reset-security-pin command calls it, on the
// boat's computer; no web request can.
func (p *securityPIN) reset() error {
	if globalSecretsStore == nil {
		return errors.New("the secrets store is not open")
	}
	return globalSecretsStore.Set(securityPINSecret, "")
}
