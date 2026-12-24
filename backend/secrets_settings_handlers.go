package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"sort"

	"github.com/labstack/echo/v4"
)

// getSecretsSettingsHandler is GET /api/settings/secrets. It returns, for
// every knownSecretKeys name, a boolean reporting whether a value is
// currently stored - never plaintext or ciphertext. This exact shape is a
// fixed HTTP contract the frontend team builds against; do not change it
// without updating them.
func getSecretsSettingsHandler(c echo.Context) error {
	state, err := globalSecretsStore.All()
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed to read secrets state"})
	}
	return c.JSON(http.StatusOK, state)
}

// updateSecretsSettingsHandler is POST /api/settings/secrets. The request
// body is a partial JSON object of knownSecretKeys names to string values;
// an empty string clears that key. Every key in the request is validated
// against knownSecretKeys BEFORE any write happens, so a request containing
// one bad key name never partially applies. On success, responds with the
// same shape as the GET handler, reflecting the new state.
func updateSecretsSettingsHandler(c echo.Context) error {
	var req map[string]string
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid request payload"})
	}

	pin := req["security_pin"]
	delete(req, "security_pin")
	for key := range req {
		if !isKnownSecretKey(key) {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("unknown secret key: %s", key)})
		}
	}

	if value, sent := req["NTFY_TOKEN"]; sent {
		if err := checkPINForNtfyToken(value, pin); err != nil {
			return securityError(c, err)
		}
	}

	// The Inbox's Mate sorting depends on this key; a save that leaves it as it
	// was does not restart the failed sorts. A key that cannot be read counts as
	// changed.
	keyChanged := false
	if value, sent := req["OPENROUTER_API_KEY"]; sent {
		before, _, err := globalSecretsStore.Get("OPENROUTER_API_KEY")
		keyChanged = err != nil || before != value
	}

	for key, value := range req {
		if err := globalSecretsStore.Set(key, value); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed to save secret"})
		}
	}
	// The learned normal reads InfluxDB with this token (ADR 0276).
	if _, saved := req["INFLUXDB_TOKEN"]; saved {
		normalInputsChanged()
	}

	state, err := globalSecretsStore.All()
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed to read secrets state"})
	}
	// ADR 0120: the OpenRouter key lands here, separately from
	// POST /api/settings, and the Settings page sends both at once. Sweeping
	// after either save means whichever lands last finds Mate ready. In the
	// background for the same reason updateSettingsHandler's call is.
	sweepDocumentsInBackground()
	if keyChanged {
		inboxMateSettingsChanged()
	}
	return c.JSON(http.StatusOK, state)
}

// checkPINForNtfyToken asks for the security PIN when value would replace the
// saved ntfy token. Security alerts go out by ntfy alone, so changing it could
// silence them.
func checkPINForNtfyToken(value, pin string) error {
	if before, _, err := globalSecretsStore.Get("NTFY_TOKEN"); err == nil && before == value {
		return nil
	}
	return globalSecurity.checkPINIfSet(pin)
}

// importEnvSecretsHandler is POST /api/settings/secrets/import-env, the
// one-time migration path from the old backend/.env-based configuration
// into the encrypted store. Always responds 200, even when nothing was
// imported (an empty process environment is not an error case).
func importEnvSecretsHandler(c echo.Context) error {
	var req struct {
		SecurityPIN string `json:"security_pin"`
	}
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid request payload"})
	}
	if value := os.Getenv("NTFY_TOKEN"); value != "" {
		if err := checkPINForNtfyToken(value, req.SecurityPIN); err != nil {
			return securityError(c, err)
		}
	}
	imported, err := globalSecretsStore.ImportFromEnv()
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed to import secrets from environment"})
	}
	sort.Strings(imported)
	log.Printf("secrets: imported %d key(s) from process env: %v", len(imported), imported)

	if imported == nil {
		imported = []string{}
	}
	return c.JSON(http.StatusOK, map[string]any{"imported": imported})
}

// secretsRoutes returns the /api routes for stored secrets.
// Each row carries its own auth tier (docs/adr/0177).
func secretsRoutes() []apiRoute {
	return []apiRoute{
		{http.MethodGet, "/api/settings/secrets", tierAdmin, getSecretsSettingsHandler},
		{http.MethodPost, "/api/settings/secrets", tierAdmin, updateSecretsSettingsHandler},
		{http.MethodPost, "/api/settings/secrets/import-env", tierAdmin, importEnvSecretsHandler},
	}
}
