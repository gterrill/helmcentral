package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"

	"github.com/labstack/echo/v4"
)

/*
The security alarm's routes (ADR 0321). The PIN travels in the request body,
never the address, so it stays out of access logs and browser history.
*/

func securityRoutes() []apiRoute {
	return []apiRoute{
		{http.MethodGet, "/api/security/settings", tierAdmin, securitySettingsAnswer},
		{http.MethodPut, "/api/security/settings", tierAdmin, putSecuritySettingsHandler},
		{http.MethodPut, "/api/security/pin", tierAdmin, putSecurityPINHandler},
		{http.MethodPut, "/api/security/mode", tierWrite, putSecurityModeHandler},
	}
}

// securityError answers a refusal as it stands, and logs anything else rather
// than showing it.
func securityError(c echo.Context, err error) error {
	var refused *securityRefusal
	if errors.As(err, &refused) {
		return c.JSON(refused.Status, refused)
	}
	log.Printf("security: %v", err)
	return c.JSON(http.StatusInternalServerError, map[string]string{"error": "That could not be done. See Settings > Logs."})
}

func badSecurityRequest(c echo.Context) error {
	return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid request payload"})
}

// securitySettingsAnswer is the settings as they stand: the GET, and the answer
// to each change.
func securitySettingsAnswer(c echo.Context) error {
	view, err := globalSecurity.settingsView()
	if err != nil {
		return securityError(c, err)
	}
	return c.JSON(http.StatusOK, view)
}

func putSecuritySettingsHandler(c echo.Context) error {
	var req struct {
		securitySettingsInput
		PIN string `json:"pin"`
	}
	if err := c.Bind(&req); err != nil {
		return badSecurityRequest(c)
	}
	if err := globalSecurity.saveSettings(req.securitySettingsInput, req.PIN); err != nil {
		return securityError(c, err)
	}
	return securitySettingsAnswer(c)
}

func putSecurityPINHandler(c echo.Context) error {
	var req struct {
		PIN    string `json:"pin"`
		NewPIN string `json:"new_pin"`
	}
	if err := c.Bind(&req); err != nil {
		return badSecurityRequest(c)
	}
	if err := globalSecurity.pin.set(req.PIN, req.NewPIN); err != nil {
		return securityError(c, err)
	}
	return securitySettingsAnswer(c)
}

func putSecurityModeHandler(c echo.Context) error {
	var req struct {
		Mode string `json:"mode"`
		PIN  string `json:"pin"`
	}
	if err := c.Bind(&req); err != nil {
		return badSecurityRequest(c)
	}
	if err := globalSecurity.setMode(req.Mode, req.PIN); err != nil {
		return securityError(c, err)
	}
	return c.JSON(http.StatusOK, globalSecurity.view())
}

// securityAlarmAction is alarmActionHandler for a security alarm, which takes
// the PIN whichever screen it is acknowledged from.
func securityAlarmAction(c echo.Context, ruleID, action string) error {
	if action != notificationActionAcknowledge {
		return c.JSON(http.StatusConflict, map[string]string{"error": "a security alarm can only be acknowledged, not silenced"})
	}
	var req struct {
		PIN string `json:"pin"`
	}
	if err := c.Bind(&req); err != nil {
		return badSecurityRequest(c)
	}
	if err := globalSecurity.acknowledge(ruleID, req.PIN); err != nil {
		return securityError(c, err)
	}
	return c.JSON(http.StatusOK, globalSecurity.view())
}

// runResetSecurityPINCommand forgets the PIN, for an operator who can reach the
// boat's computer. The alarm stays in the mode it is in, and a new PIN is set
// in Settings.
func runResetSecurityPINCommand() int {
	dbPath, keyPath := secretsDBPath(), secretsKeyPath()
	err := requireExistingSecretsStore(dbPath, keyPath)
	if err == nil {
		var store *secretsStore
		store, err = newSecretsStore(dbPath, keyPath)
		if err == nil {
			globalSecretsStore = store
			err = newSecurityController().pin.reset()
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "reset-security-pin: %v\n", err)
		return 1
	}
	fmt.Printf("reset-security-pin: the security PIN is cleared in %s. Set a new one in Settings > Security alarm now: until you do, anyone on the boat's network can.\n", dbPath)
	return 0
}

// requireExistingSecretsStore refuses when the secrets database or its master
// key is missing. Opening a store creates both, so a command run without the
// service's environment would reset a new empty store and leave the real PIN
// alone.
func requireExistingSecretsStore(dbPath, keyPath string) error {
	const hint = "run it with the service's environment, for example sudo -u helmcentral HELMCENTRAL_STATE_DIR=/var/lib/helmcentral /usr/local/bin/helmcentral reset-security-pin"
	if _, err := os.Stat(dbPath); err != nil {
		return fmt.Errorf("no secrets database at %s (%v): %s", dbPath, err, hint)
	}
	if _, set := os.LookupEnv("HELMCENTRAL_MASTER_KEY"); set {
		return nil
	}
	if _, err := os.Stat(keyPath); err != nil {
		return fmt.Errorf("no master key at %s (%v) and HELMCENTRAL_MASTER_KEY is not set: %s", keyPath, err, hint)
	}
	return nil
}
