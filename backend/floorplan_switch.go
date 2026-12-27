package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v4"
)

// Switching a floorplan's light (ADR 0322 §5). The browser names a plan and a
// light's index, never a path, and one press sends one command.

const (
	// floorplanSwitchDeadline covers one command from asking SignalK whether it
	// can be switched to its last answer. It runs on although the browser has
	// gone: a command half followed tells nobody anything.
	floorplanSwitchDeadline = 25 * time.Second
	floorplanLevelMin       = 0.01
	floorplanSwitchMaxBody  = 1 << 10

	floorplanChangedMessage     = "This floorplan has changed. Reload the page."
	floorplanCantSwitchMessage  = "This light can't be switched from here."
	floorplanCantAskMessage     = "Couldn't ask SignalK whether this light can be switched."
	floorplanNoEquipmentMessage = "Couldn't read Equipment, so nothing was sent."
)

// Test seams. A zero wait or poll means putSwitchOnce's own.
var (
	floorplanSwitchTree = fetchFloorplanSwitches
	floorplanSwitchNow  = func() time.Time { return time.Now().UTC() }

	floorplanPutWait, floorplanPutPoll time.Duration
)

// floorplanClaims holds the path of every circuit with a command out. It is by
// path, because two plans can name one circuit.
var floorplanClaims sync.Map

// fetchFloorplanSwitches asks SignalK which switches it has, keyed by path,
// and whether each takes commands. The live stream carries no metadata.
func fetchFloorplanSwitches() (map[string]bool, error) {
	address, port, err := loadSignalKSettings(getEnv("SETTINGS_FILE", "../settings.yaml"))
	if err != nil {
		return nil, fmt.Errorf("could not read the SignalK connection settings: %w", err)
	}
	switches, err := fetchSignalKSwitches(buildSignalKURL(address, port), "/signalk/v1/api/vessels/self/electrical/switches")
	if err != nil {
		return nil, err
	}
	writable := make(map[string]bool, len(switches))
	for _, sw := range switches {
		writable["electrical.switches."+sw.ID] = sw.Writable
	}
	return writable, nil
}

// floorplanPlanLights copies a plan's lights, so nothing is held while SignalK
// is asked. status is 0 when the plan is there.
func floorplanPlanLights(id string) (lights []floorplanLight, status int, message string) {
	floorplans.mu.RLock()
	defer floorplans.mu.RUnlock()
	if floorplans.err != nil {
		return nil, http.StatusInternalServerError, floorplansUnreadableMessage
	}
	p := floorplans.plans[id]
	if p == nil {
		return nil, http.StatusNotFound, floorplanChangedMessage
	}
	return append([]floorplanLight{}, p.Manifest.Lights...), 0, ""
}

// floorplanEquipment is every equipment item. With no store nobody can tell
// who holds a switch, which is not the same as nobody holding it.
func floorplanEquipment() ([]equipmentRef, error) {
	if globalDocumentStore == nil {
		return nil, errors.New("there is no equipment store")
	}
	return listEquipmentRefs()
}

// floorplanLightHolder is the item holding a source, its own or an extra one,
// that overlaps the light's switch.
func floorplanLightHolder(refs []equipmentRef, path string) (string, bool) {
	for _, ref := range refs {
		for _, group := range ref.heldGroups() {
			if switchSourcesOverlap(ref.sourceIn(group), path) {
				return ref.Name, true
			}
		}
	}
	return "", false
}

func floorplanHeldMessage(light floorplanLight, item string) string {
	return fmt.Sprintf("%s belongs to %s in Equipment, so it can't be switched here.", light.Label, item)
}

type floorplanLightKind int

const (
	floorplanLightNoReading floorplanLightKind = iota
	floorplanLightMismatch
	floorplanLightOff
	// floorplanLightDimmedOut is on at level 0: dark, and drawn as off.
	floorplanLightDimmedOut
	floorplanLightOn
)

// floorplanLightState repeats lightState in
// frontend/src/lib/floorplan-lights.ts over the values and ages the gauge
// stream carries: change them together. It alone tells a light that is off from
// one dimmed to nothing.
func floorplanLightState(light floorplanLight, connected bool, values map[string]any, ages map[string]float64) floorplanLightKind {
	if !connected {
		return floorplanLightNoReading
	}
	read := func(path string) (float64, bool) {
		age, has := ages[path]
		if !has || age < 0 || age > derivedInputMaxAge.Seconds() {
			return 0, false
		}
		return numericTelemetryValue(values[path])
	}
	statePath, levelPath := light.Path+".state", light.Path+".dimmingLevel"
	state, ok := read(statePath)
	if !ok || (state != 0 && state != 1) {
		return floorplanLightNoReading
	}
	level, readable := read(levelPath)
	at := 1.0
	switch {
	case light.Dimmable && !readable:
		// A level sent before and unreadable now has gone quiet. One never
		// sent says the circuit isn't what the plan says.
		if age, has := ages[levelPath]; values[levelPath] != nil || (has && age >= 0) {
			return floorplanLightNoReading
		}
		return floorplanLightMismatch
	case light.Dimmable:
		if level < 0 || level > 1 {
			return floorplanLightMismatch
		}
		at = level
	case readable:
		return floorplanLightMismatch
	}
	switch {
	case state == 0:
		return floorplanLightOff
	case at == 0:
		return floorplanLightDimmedOut
	}
	return floorplanLightOn
}

// readFloorplanLight judges a light now, from one copy of the readings, aged as
// the gauge stream ages them.
func readFloorplanLight(light floorplanLight) floorplanLightKind {
	now := floorplanSwitchNow()
	connected, _ := globalSignalKSnapshot.status()
	telemetry := globalSignalKSnapshot.selfTelemetryAt(now)
	read := alarmReaderFromView(telemetry)
	values, ages := map[string]any{}, map[string]float64{}
	for _, path := range []string{light.Path + ".state", light.Path + ".dimmingLevel"} {
		sample := read(path)
		if sample.Present {
			values[path] = sample.Value
		}
		ages[path] = pathAge(telemetry, sample, path, now)
	}
	return floorplanLightState(light, connected, values, ages)
}

type floorplanLightAnswer struct {
	Index     int    `json:"index"`
	CanSwitch bool   `json:"can_switch"`
	Reason    string `json:"reason"`
}

// GET /api/floorplans/:id/lights says which lights take commands. Whether a
// reading is fresh enough is the browser's to judge.
func getFloorplanLightsHandler(c echo.Context) error {
	lights, status, message := floorplanPlanLights(c.Param("id"))
	if status != 0 {
		return floorplanError(c, status, message)
	}
	out := []floorplanLightAnswer{}
	if len(lights) > 0 {
		writable, err := floorplanSwitchTree()
		if err != nil {
			log.Printf("floorplans: could not ask SignalK for its switches: %v", err)
			return floorplanError(c, http.StatusBadGateway, floorplanCantAskMessage)
		}
		refs, err := floorplanEquipment()
		if err != nil {
			log.Printf("floorplans: could not read the equipment items: %v", err)
			return floorplanError(c, http.StatusInternalServerError, floorplanNoEquipmentMessage)
		}
		for i, light := range lights {
			answer := floorplanLightAnswer{Index: i}
			if item, held := floorplanLightHolder(refs, light.Path); held {
				answer.Reason = floorplanHeldMessage(light, item)
			} else if !writable[light.Path] {
				answer.Reason = floorplanCantSwitchMessage
			} else {
				answer.CanSwitch = true
			}
			out = append(out, answer)
		}
	}
	return c.JSON(http.StatusOK, map[string]any{"lights": out})
}

// floorplanCommand is the one thing a PUT asks for.
type floorplanCommand struct {
	on    *bool
	level *float64
}

// parseFloorplanCommand reads exactly {"on":bool} or {"level":number}.
func parseFloorplanCommand(body io.Reader) (floorplanCommand, error) {
	var cmd floorplanCommand
	wrong := errors.New(`send either {"on": true or false} or {"level": a number from 0.01 to 1}`)
	dec := json.NewDecoder(body)
	var fields map[string]json.RawMessage
	if err := dec.Decode(&fields); err != nil {
		return cmd, wrong
	}
	if _, err := dec.Token(); err != io.EOF {
		return cmd, errors.New("the request has text after its closing brace")
	}
	if len(fields) != 1 {
		return cmd, wrong
	}
	for name, raw := range fields {
		if string(raw) == "null" {
			return cmd, wrong
		}
		switch name {
		case "on":
			if err := json.Unmarshal(raw, &cmd.on); err != nil {
				return cmd, errors.New("on must be true or false")
			}
		case "level":
			// A number too large for a float64 fails here; JSON has no NaN.
			if err := json.Unmarshal(raw, &cmd.level); err != nil || *cmd.level < floorplanLevelMin || *cmd.level > 1 {
				return cmd, errors.New("level must be a number from 0.01 to 1")
			}
		default:
			return cmd, fmt.Errorf("unknown field %q", name)
		}
	}
	return cmd, nil
}

// PUT /api/floorplans/:id/lights/:index switches one light.
func putFloorplanLightHandler(c echo.Context) error {
	index, err := strconv.Atoi(c.Param("index"))
	if err != nil {
		return floorplanError(c, http.StatusNotFound, floorplanChangedMessage)
	}
	cmd, err := parseFloorplanCommand(http.MaxBytesReader(c.Response(), c.Request().Body, floorplanSwitchMaxBody))
	if err != nil {
		return floorplanError(c, http.StatusBadRequest, err.Error())
	}
	// The answer is written after the circuit is let go, so a slow client holds
	// nothing.
	status, message := switchFloorplanLight(c.Request().Context(), c.Param("id"), index, cmd)
	if status != http.StatusOK {
		return floorplanError(c, status, message)
	}
	return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
}

// switchFloorplanLight claims the circuit, checks it and sends one command.
func switchFloorplanLight(request context.Context, id string, index int, cmd floorplanCommand) (int, string) {
	lights, status, message := floorplanPlanLights(id)
	if status != 0 {
		return status, message
	}
	if index < 0 || index >= len(lights) {
		return http.StatusNotFound, floorplanChangedMessage
	}
	light := lights[index]

	if _, taken := floorplanClaims.LoadOrStore(light.Path, true); taken {
		return http.StatusConflict, fmt.Sprintf("Another command for %s is still being answered.", light.Label)
	}
	defer floorplanClaims.Delete(light.Path)

	ctx, cancel := context.WithTimeout(context.WithoutCancel(request), floorplanSwitchDeadline)
	defer cancel()
	writable, askErr := floorplanSwitchTree()
	if askErr != nil {
		log.Printf("floorplans: could not ask SignalK whether %s can be switched: %v", light.Path, askErr)
		return http.StatusBadGateway, floorplanCantAskMessage
	}

	cfg, err := signalKSwitchPutConfig()
	if err != nil {
		log.Printf("floorplans: switch %s: %v", light.Path, err)
		return http.StatusInternalServerError, "Couldn't read the SignalK settings, so nothing was sent."
	}
	// Logged in before the checks, because a login can take seconds.
	if _, err := cfg.Token(false); err != nil {
		return floorplanLoginFailed(light, err)
	}
	check := func() (path string, value any, status int, message string) {
		return checkFloorplanCommand(id, light, writable[light.Path], cmd)
	}
	path, value, status, message := check()
	if status != 0 {
		return status, message
	}
	return sendFloorplanCommand(ctx, cfg, light, path, value, func() (int, string) {
		_, _, status, message := check()
		return status, message
	})
}

// checkFloorplanCommand makes every check that can change while SignalK is
// being asked, and says what to send. status is 0 when nothing stands in the way.
func checkFloorplanCommand(id string, light floorplanLight, writable bool, cmd floorplanCommand) (path string, value any, status int, message string) {
	refuse := func(status int, message string) (string, any, int, string) { return "", nil, status, message }
	if _, status, message := floorplanPlanLights(id); status != 0 {
		return refuse(status, message)
	}
	refs, err := floorplanEquipment()
	if err != nil {
		log.Printf("floorplans: could not read the equipment items: %v", err)
		return refuse(http.StatusInternalServerError, floorplanNoEquipmentMessage)
	}
	if item, held := floorplanLightHolder(refs, light.Path); held {
		return refuse(http.StatusConflict, floorplanHeldMessage(light, item))
	}
	if !writable {
		return refuse(http.StatusConflict, floorplanCantSwitchMessage)
	}
	kind := readFloorplanLight(light)
	switch kind {
	case floorplanLightNoReading:
		return refuse(http.StatusConflict, fmt.Sprintf("No reading from %s, so nothing was sent.", light.Label))
	case floorplanLightMismatch:
		return refuse(http.StatusConflict, "The plan doesn't match this circuit.")
	}

	// On and Off are sent although the reading may already agree: it can lag,
	// and the bridge sends nothing to a circuit that is already there.
	if cmd.on != nil {
		return light.Path + ".state", *cmd.on, 0, ""
	}
	if !light.Dimmable {
		return refuse(http.StatusBadRequest, light.Label+" doesn't dim, so it has no level to set.")
	}
	// A light dimmed to nothing takes a level: On does nothing to it.
	if kind == floorplanLightOff {
		return refuse(http.StatusConflict, "Turn the light on first.")
	}
	return light.Path + ".dimmingLevel", *cmd.level, 0, ""
}

func floorplanLoginFailed(light floorplanLight, err error) (int, string) {
	log.Printf("floorplans: switch %s: could not log in to SignalK: %v", light.Path, err)
	return http.StatusBadGateway, "Couldn't log in to SignalK, so nothing was sent."
}

// sendFloorplanCommand sends one command and words what came of it. recheck
// runs before the resend that follows a refused login.
func sendFloorplanCommand(ctx context.Context, cfg switchPutConfig, light floorplanLight, path string, value any, recheck func() (int, string)) (int, string) {
	cfg.Wait, cfg.Poll = floorplanPutWait, floorplanPutPoll
	// Either of these stops putSwitchOnce with nothing acted on, and must not
	// read as a command that may have gone.
	var loginErr error
	var refused struct {
		status  int
		message string
	}
	errRefused := errors.New("refused on a second look")
	token := cfg.Token
	cfg.Token = func(refresh bool) (string, error) {
		t, err := token(refresh)
		if err != nil {
			loginErr = err
			return "", err
		}
		if refresh {
			if refused.status, refused.message = recheck(); refused.status != 0 {
				return "", errRefused
			}
		}
		return t, nil
	}

	res := putSwitchOnce(ctx, cfg, path, value)
	switch {
	case res.Done && res.Status >= 200 && res.Status < 300:
		return http.StatusOK, ""
	case errors.Is(res.Err, errRefused):
		return refused.status, refused.message
	case loginErr != nil && errors.Is(res.Err, loginErr):
		return floorplanLoginFailed(light, res.Err)
	}
	log.Printf("floorplans: switch %s to %v: status %d %q, error %v", path, value, res.Status, strings.TrimSpace(res.Message), res.Err)
	// A 401 or 403 is SignalK's word about Helmcentral's login, never the
	// browser's session.
	if res.Done && res.Status >= 400 && res.Status < 500 {
		return http.StatusBadGateway, "SignalK refused the command."
	}
	return http.StatusGatewayTimeout, light.Label + " didn't confirm. Check the light."
}
