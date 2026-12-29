package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	_ "golang.org/x/image/webp"
)

// Floorplans (ADR 0322 §2) are uploaded packages: a zip of floorplan.json and
// the pictures it names. Each upload is a directory under FLOORPLANS_DIR with
// a new random id, and never changes under that id.

const (
	// floorplanMaxBytes caps a package both packed and unpacked.
	floorplanMaxBytes         = 25 << 20
	floorplanMaxManifestBytes = 1 << 20
	floorplanMaxSide          = 4096
	floorplanMaxLights        = 32
	floorplanMaxSpan          = 200 // metres either side of the stern

	floorplanManifestName = "floorplan.json"
	// floorplanLightsRouteName is the one picture name a route has taken.
	floorplanLightsRouteName = "lights"
	// floorplanMetaName is the server's own file in a plan directory. A picture
	// name can't start with a dot, so no package can supply or be served it.
	floorplanMetaName = ".meta.json"
	// floorplanTempPrefix marks a directory that is not a plan: an upload in
	// progress or a plan being removed. Any left over is cleared at start.
	floorplanTempPrefix = ".upload-"
)

var floorplanPictureName = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]{0,127}$`)

type floorplanManifest struct {
	Name   string           `json:"name"`
	Size   []int            `json:"size"`
	Night  string           `json:"night"`
	Day    string           `json:"day"`
	Lights []floorplanLight `json:"lights,omitempty"`
	// Span is the distance in metres from the stern to the picture's left and
	// right edges.
	Span []float64 `json:"span,omitempty"`
}

type floorplanLight struct {
	Label    string      `json:"label"`
	Image    string      `json:"image"`
	Path     string      `json:"path"`
	Dimmable bool        `json:"dimmable"`
	Lamps    [][]float64 `json:"lamps"`
}

type floorplanMeta struct {
	UploadedAt time.Time `json:"uploaded_at"`
	// Small says the pictures have small copies. Plans from before them don't.
	Small bool `json:"small,omitempty"`
}

type floorplan struct {
	ID       string
	Manifest floorplanManifest
	floorplanMeta
}

type floorplanSummary struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Size  []int  `json:"size"`
	Night string `json:"night"`
	Day   string `json:"day"`
	// Lights is in manifest order, and never null.
	Lights     []floorplanLight `json:"lights"`
	UploadedAt time.Time        `json:"uploaded_at"`
	Span       []float64        `json:"span,omitempty"`
	Small      bool             `json:"small"`
}

func (p *floorplan) summary() floorplanSummary {
	m := p.Manifest
	return floorplanSummary{ID: p.ID, Name: m.Name, Size: m.Size, Night: m.Night, Day: m.Day,
		Lights: append([]floorplanLight{}, m.Lights...), UploadedAt: p.UploadedAt, Span: m.Span, Small: p.Small}
}

// floorplanLightPaths is what the stream has to send for a plan's lights: the
// state and the level of each, dimmable or not, so the tile can tell a circuit
// that doesn't match the plan. A missing plan has none. Reads memory only.
func floorplanLightPaths(id string) []string {
	floorplans.mu.RLock()
	defer floorplans.mu.RUnlock()
	p := floorplans.plans[id]
	if p == nil {
		return nil
	}
	var paths []string
	for _, light := range p.Manifest.Lights {
		paths = append(paths, light.Path+".state", light.Path+".dimmingLevel")
	}
	return paths
}

// floorplans is the manifests held in memory. Lock order: dashboardPagesMu
// first, floorplans.mu second.
var floorplans struct {
	mu    sync.RWMutex
	plans map[string]*floorplan
	// err is why the directory could not be read at start. An unreadable
	// directory is not an empty one.
	err error
}

const floorplansUnreadableMessage = "The floorplans directory couldn't be read. See Settings > Logs."

func floorplansDirPath() string {
	return cacheFilePath("FLOORPLANS_DIR", "data/floorplans")
}

func resetFloorplans() {
	floorplans.mu.Lock()
	defer floorplans.mu.Unlock()
	floorplans.plans, floorplans.err = nil, nil
}

// loadFloorplans reads every plan's manifest and clears leftover temporary
// directories. A plan that won't load is logged and is then missing.
func loadFloorplans() {
	floorplans.mu.Lock()
	defer floorplans.mu.Unlock()
	floorplans.plans, floorplans.err = map[string]*floorplan{}, nil

	dir := floorplansDirPath()
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil {
		log.Printf("floorplans: could not read %s: %v", dir, err)
		floorplans.err = err
		return
	}
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		if strings.HasPrefix(entry.Name(), floorplanTempPrefix) {
			if err := os.RemoveAll(path); err != nil {
				log.Printf("floorplans: could not clear %s: %v", path, err)
			}
			continue
		}
		if !entry.IsDir() {
			continue
		}
		p, err := readFloorplanDir(path)
		if err != nil {
			log.Printf("floorplans: %s won't load, so the plan is missing: %v", path, err)
			continue
		}
		p.ID = entry.Name()
		floorplans.plans[p.ID] = p
	}
}

func readFloorplanDir(path string) (*floorplan, error) {
	raw, err := os.ReadFile(filepath.Join(path, floorplanManifestName))
	if err != nil {
		return nil, err
	}
	manifest, err := parseFloorplanManifest(raw)
	if err != nil {
		return nil, err
	}
	for _, name := range manifest.pictures() {
		info, err := os.Lstat(filepath.Join(path, name))
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s is not a file", name)
		}
	}
	rawMeta, err := os.ReadFile(filepath.Join(path, floorplanMetaName))
	if err != nil {
		return nil, err
	}
	var meta floorplanMeta
	if err := json.Unmarshal(rawMeta, &meta); err != nil {
		return nil, fmt.Errorf("%s: %w", floorplanMetaName, err)
	}
	return &floorplan{Manifest: manifest, floorplanMeta: meta}, nil
}

func floorplanExists(id string) bool {
	floorplans.mu.RLock()
	defer floorplans.mu.RUnlock()
	_, ok := floorplans.plans[id]
	return ok
}

// pictures lists, once each, every file the manifest names.
func (m floorplanManifest) pictures() []string {
	names := []string{m.Night, m.Day}
	for _, light := range m.Lights {
		names = append(names, light.Image)
	}
	sort.Strings(names)
	return slices.Compact(names)
}

// parseFloorplanManifest reads and checks floorplan.json. Every error names
// the fault for the operator.
func parseFloorplanManifest(raw []byte) (floorplanManifest, error) {
	var m floorplanManifest
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return m, fmt.Errorf("floorplan.json can't be read: %v", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return m, errors.New("floorplan.json has text after its closing brace")
	}

	m.Name = strings.TrimSpace(m.Name)
	if m.Name == "" || len(m.Name) > gaugeLabelMaxLen {
		return m, fmt.Errorf("the plan needs a name of at most %d characters", gaugeLabelMaxLen)
	}
	if len(m.Size) != 2 || m.Size[0] <= 0 || m.Size[1] <= 0 {
		return m, errors.New("size must be the width and height in pixels")
	}
	if m.Size[0] > floorplanMaxSide || m.Size[1] > floorplanMaxSide {
		return m, fmt.Errorf("size is over %d pixels on the long side", floorplanMaxSide)
	}
	if s := m.Span; s != nil && (len(s) != 2 || s[0] < -floorplanMaxSpan || s[1] > floorplanMaxSpan || s[1]-s[0] < 1) {
		return m, fmt.Errorf("span is the distance in metres from the stern to the picture's left and right edges: two numbers from %d to %d, the right at least 1 more than the left",
			-floorplanMaxSpan, floorplanMaxSpan)
	}
	if m.Night == "" || m.Day == "" {
		return m, errors.New("both a night picture and a day picture are required")
	}
	checkName := func(name string) error {
		if !floorplanPictureName.MatchString(name) || name == floorplanManifestName {
			return fmt.Errorf("%q is not a picture name: use letters, digits, dots, dashes and underscores, with no folders", name)
		}
		return nil
	}
	if err := errors.Join(checkName(m.Night), checkName(m.Day)); err != nil {
		return m, err
	}

	if len(m.Lights) > floorplanMaxLights {
		return m, fmt.Errorf("a plan holds at most %d lights", floorplanMaxLights)
	}
	paths := map[string]bool{}
	for i, light := range m.Lights {
		at := fmt.Sprintf("light %d", i+1)
		if strings.TrimSpace(light.Label) == "" || len(light.Label) > gaugeLabelMaxLen {
			return m, fmt.Errorf("%s needs a label of at most %d characters", at, gaugeLabelMaxLen)
		}
		if light.Image == "" {
			return m, fmt.Errorf("%s names no image", at)
		}
		if err := checkName(light.Image); err != nil {
			return m, err
		}
		if group, _, ok := parseSource(light.Path); !ok || group != sourceSwitch {
			return m, fmt.Errorf("%s: %q is not a switch under electrical.switches", at, light.Path)
		}
		if paths[light.Path] {
			return m, fmt.Errorf("two lights name the same switch, %s", light.Path)
		}
		paths[light.Path] = true
		if len(light.Lamps) == 0 {
			return m, fmt.Errorf("%s needs at least one lamp", at)
		}
		for _, lamp := range light.Lamps {
			if len(lamp) != 2 || !isFraction(lamp[0]) || !isFraction(lamp[1]) {
				return m, fmt.Errorf("%s: each lamp is two numbers from 0 to 1", at)
			}
		}
	}
	return m, nil
}

// isFraction is false for NaN too.
func isFraction(v float64) bool { return v >= 0 && v <= 1 }

// unpackFloorplan checks the package at zipPath and writes it into dir. The
// manifest is read first and only the files it names are extracted.
func unpackFloorplan(zipPath, dir string) (floorplanManifest, error) {
	var none floorplanManifest
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return none, errors.New("the file is not a zip package")
	}
	defer zr.Close()

	entries := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		if entries[f.Name] != nil {
			return none, fmt.Errorf("the package holds %q twice", f.Name)
		}
		entries[f.Name] = f
	}
	manifestEntry := entries[floorplanManifestName]
	if manifestEntry == nil || !manifestEntry.Mode().IsRegular() {
		return none, errors.New("the package has no floorplan.json")
	}

	// remaining counts the bytes actually written, not what the zip declares.
	remaining := int64(floorplanMaxBytes)
	raw, err := readZipEntry(manifestEntry, floorplanMaxManifestBytes)
	if err != nil {
		return none, err
	}
	manifest, err := parseFloorplanManifest(raw)
	if err != nil {
		return none, err
	}
	pictures := manifest.pictures()
	// GET /api/floorplans/:id/lights would hide a picture of this name.
	if slices.Contains(pictures, floorplanLightsRouteName) {
		return none, fmt.Errorf("%q is not a picture name: Helmcentral uses it for the plan's lights", floorplanLightsRouteName)
	}
	for _, f := range zr.File {
		switch {
		case f.Mode()&fs.ModeSymlink != 0:
			return none, fmt.Errorf("%q is a link", f.Name)
		case f.Name != floorplanManifestName && !slices.Contains(pictures, f.Name):
			return none, fmt.Errorf("%q is in the package but floorplan.json doesn't name it", f.Name)
		case !f.Mode().IsRegular():
			return none, fmt.Errorf("%q is not a file", f.Name)
		}
	}

	if err := os.WriteFile(filepath.Join(dir, floorplanManifestName), raw, 0o644); err != nil {
		return none, errFloorplanStore{err}
	}
	remaining -= int64(len(raw))
	for _, name := range pictures {
		entry := entries[name]
		if entry == nil {
			return none, fmt.Errorf("floorplan.json names %q but the package doesn't hold it", name)
		}
		path := filepath.Join(dir, name)
		n, err := extractZipEntry(entry, path, remaining)
		if err != nil {
			return none, err
		}
		remaining -= n
		if err := checkFloorplanPicture(path, name, manifest.Size[0], manifest.Size[1]); err != nil {
			return none, err
		}
	}
	// Only now, with every header read, is any picture decoded.
	if err := drawFloorplanSmallPictures(dir, manifest); err != nil {
		return none, err
	}
	return manifest, nil
}

// errFloorplanStore is a fault of this machine rather than of the package.
type errFloorplanStore struct{ err error }

func (e errFloorplanStore) Error() string { return e.err.Error() }

var errFloorplanUnpackedTooBig = errors.New("the package unpacks to more than 25 MiB")

func readZipEntry(f *zip.File, limit int64) ([]byte, error) {
	r, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("%q can't be unpacked: %v", f.Name, err)
	}
	defer r.Close()
	raw, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, fmt.Errorf("%q can't be unpacked: %v", f.Name, err)
	}
	if int64(len(raw)) > limit {
		return nil, fmt.Errorf("%q is too large", f.Name)
	}
	return raw, nil
}

func extractZipEntry(f *zip.File, path string, limit int64) (int64, error) {
	r, err := f.Open()
	if err != nil {
		return 0, fmt.Errorf("%q can't be unpacked: %v", f.Name, err)
	}
	defer r.Close()
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return 0, errFloorplanStore{err}
	}
	n, copyErr := io.Copy(out, io.LimitReader(r, limit+1))
	if err := out.Close(); err != nil {
		return n, errFloorplanStore{err}
	}
	if copyErr != nil {
		return n, fmt.Errorf("%q can't be unpacked: %v", f.Name, copyErr)
	}
	if n > limit {
		return n, errFloorplanUnpackedTooBig
	}
	return n, nil
}

// floorplanPictureType is the real format of a picture, by its first bytes,
// "" for anything that is not PNG, JPEG or WebP.
func floorplanPictureType(head []byte) string {
	switch t := http.DetectContentType(head); t {
	case "image/png", "image/jpeg", "image/webp":
		return t
	}
	return ""
}

// checkFloorplanPicture reads the header only, never the whole picture.
func checkFloorplanPicture(path, name string, width, height int) error {
	f, err := os.Open(path)
	if err != nil {
		return errFloorplanStore{err}
	}
	defer f.Close()
	// The same check that serves it, so an accepted picture can always be shown.
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	if floorplanPictureType(head[:n]) == "" {
		return fmt.Errorf("%q is not a PNG, JPEG or WebP picture", name)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return errFloorplanStore{err}
	}
	config, _, err := image.DecodeConfig(f)
	if err != nil {
		return fmt.Errorf("%q can't be read as a picture: %v", name, err)
	}
	if config.Width != width || config.Height != height {
		return fmt.Errorf("%q is %d by %d pixels, but size says %d by %d", name, config.Width, config.Height, width, height)
	}
	return nil
}

const floorplanAdminOnlyMessage = "Only an admin can upload or remove a floorplan."

func floorplanError(c echo.Context, status int, message string) error {
	return c.JSON(status, map[string]string{"error": message})
}

// POST /api/floorplans
func uploadFloorplanHandler(c echo.Context) error {
	if !callerIsAdmin(c, getEnv("SETTINGS_FILE", "../settings.yaml")) {
		return floorplanError(c, http.StatusForbidden, floorplanAdminOnlyMessage)
	}
	floorplans.mu.RLock()
	loadErr := floorplans.err
	floorplans.mu.RUnlock()
	if loadErr != nil {
		return floorplanError(c, http.StatusInternalServerError, floorplansUnreadableMessage)
	}
	storeFailed := func(err error) error {
		log.Printf("floorplans: upload: %v", err)
		return floorplanError(c, http.StatusInternalServerError, "The floorplan couldn't be saved. See Settings > Logs.")
	}

	dir := floorplansDirPath()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return storeFailed(err)
	}
	temp, err := os.MkdirTemp(dir, floorplanTempPrefix+"*")
	if err != nil {
		return storeFailed(err)
	}
	defer func() {
		if err := os.RemoveAll(temp); err != nil {
			log.Printf("floorplans: could not clear %s: %v", temp, err)
		}
	}()

	up, err := receiveUploadedFile(c, temp, floorplanMaxBytes, nil)
	if err != nil || c.Response().Committed { // the intake already answered
		return err
	}
	unpacked := filepath.Join(temp, "plan")
	if err := os.Mkdir(unpacked, 0o755); err != nil {
		return storeFailed(err)
	}
	manifest, err := unpackFloorplan(up.tmpPath, unpacked)
	var store errFloorplanStore
	if errors.As(err, &store) {
		return storeFailed(err)
	}
	if err != nil {
		return floorplanError(c, http.StatusBadRequest, err.Error())
	}
	p := &floorplan{ID: uuid.NewString(), Manifest: manifest, floorplanMeta: floorplanMeta{UploadedAt: time.Now().UTC(), Small: true}}
	if err := writeJSONFileAtomic(filepath.Join(unpacked, floorplanMetaName), p.floorplanMeta); err != nil {
		return storeFailed(err)
	}

	if err := addFloorplan(unpacked, p); err != nil {
		return storeFailed(err)
	}
	return c.JSON(http.StatusCreated, p.summary())
}

// addFloorplan moves an unpacked plan into service.
func addFloorplan(unpacked string, p *floorplan) error {
	floorplans.mu.Lock()
	defer floorplans.mu.Unlock()
	if err := os.Rename(unpacked, filepath.Join(floorplansDirPath(), p.ID)); err != nil {
		return err
	}
	if floorplans.plans == nil {
		floorplans.plans = map[string]*floorplan{}
	}
	floorplans.plans[p.ID] = p
	return nil
}

// floorplanSummaries is every plan in memory, or why they couldn't be read.
func floorplanSummaries() ([]floorplanSummary, error) {
	floorplans.mu.RLock()
	defer floorplans.mu.RUnlock()
	if floorplans.err != nil {
		return nil, floorplans.err
	}
	out := []floorplanSummary{}
	for _, p := range floorplans.plans {
		out = append(out, p.summary())
	}
	return out, nil
}

// GET /api/floorplans
func listFloorplansHandler(c echo.Context) error {
	// No answer is written under floorplans.mu: the gauge stream takes it on
	// every build, so a slow client would freeze everybody's readings.
	out, err := floorplanSummaries()
	if err != nil {
		return floorplanError(c, http.StatusInternalServerError, floorplansUnreadableMessage)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].UploadedAt.Equal(out[j].UploadedAt) {
			return out[i].UploadedAt.Before(out[j].UploadedAt)
		}
		return out[i].ID < out[j].ID
	})
	return c.JSON(http.StatusOK, out)
}

// GET /api/floorplans/:id/:file serves a picture the manifest names, or with
// ?size=small its small copy, and nothing else.
func getFloorplanFileHandler(c echo.Context) error {
	id, file := c.Param("id"), c.Param("file")
	floorplans.mu.RLock()
	p := floorplans.plans[id]
	floorplans.mu.RUnlock()
	if p == nil || !slices.Contains(p.Manifest.pictures(), file) {
		return floorplanError(c, http.StatusNotFound, "no such floorplan picture")
	}
	name := file
	if size, asked := c.QueryParams()["size"]; asked {
		if !slices.Equal(size, []string{"small"}) {
			return floorplanError(c, http.StatusBadRequest, `size can only be "small"`)
		}
		// Never the full picture instead: it is what would exhaust a wall
		// display.
		if !p.Small {
			return floorplanError(c, http.StatusNotFound, "this floorplan has no small pictures: upload it again")
		}
		name = floorplanSmallName(file)
	}
	f, err := os.Open(filepath.Join(floorplansDirPath(), id, name))
	if err != nil {
		log.Printf("floorplans: %s: %v", id, err)
		return floorplanError(c, http.StatusNotFound, "the floorplan picture is missing")
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	contentType := floorplanPictureType(head[:n])
	if _, err := f.Seek(0, io.SeekStart); err != nil || contentType == "" {
		log.Printf("floorplans: %s/%s is no longer a readable picture: %v", id, name, err)
		return floorplanError(c, http.StatusInternalServerError, "the floorplan picture can't be read")
	}
	header := c.Response().Header()
	header.Set("Content-Type", contentType)
	header.Set("X-Content-Type-Options", "nosniff")
	// A plan never changes under its id.
	header.Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeContent(c.Response(), c.Request(), file, p.UploadedAt, f)
	return nil
}

// DELETE /api/floorplans/:id
func deleteFloorplanHandler(c echo.Context) error {
	if !callerIsAdmin(c, getEnv("SETTINGS_FILE", "../settings.yaml")) {
		return floorplanError(c, http.StatusForbidden, floorplanAdminOnlyMessage)
	}
	removed, status, body := retireFloorplan(c.Param("id"))
	// The locks are released by now: clearing the files holds nobody up.
	if removed != "" {
		if err := os.RemoveAll(removed); err != nil {
			log.Printf("floorplans: could not clear %s, it is cleared at the next start: %v", removed, err)
		}
	}
	return c.JSON(status, body)
}

// retireFloorplan takes an unused plan out of service. removed is the directory
// left for the caller to clear, "" when the plan was not retired; status and
// body are the answer.
func retireFloorplan(id string) (removed string, status int, body any) {
	refuse := func(status int, message string) (string, int, any) {
		return "", status, map[string]string{"error": message}
	}

	// Held until the plan is gone, so no save can add a tile for it meanwhile.
	dashboardPagesMu.RLock()
	defer dashboardPagesMu.RUnlock()
	floorplans.mu.Lock()
	defer floorplans.mu.Unlock()

	if floorplans.err != nil {
		return refuse(http.StatusInternalServerError, floorplansUnreadableMessage)
	}
	if floorplans.plans[id] == nil {
		return refuse(http.StatusNotFound, "no such floorplan")
	}
	if dashboardPagesLoadErr != nil {
		return refuse(http.StatusInternalServerError,
			"The dashboard pages file couldn't be read at start, so Helmcentral can't tell which tiles use this plan. See Settings > Logs.")
	}
	if pages := floorplanPagesLocked(id); len(pages) > 0 {
		return "", http.StatusConflict, map[string]any{
			"error": "A tile still uses this floorplan, on: " + strings.Join(pages, ", ") + ".",
			"pages": pages,
		}
	}

	dir := floorplansDirPath()
	removed = filepath.Join(dir, floorplanTempPrefix+"removed-"+id)
	if err := os.Rename(filepath.Join(dir, id), removed); err != nil {
		log.Printf("floorplans: remove %s: %v", id, err)
		return refuse(http.StatusInternalServerError, "The floorplan couldn't be removed. See Settings > Logs.")
	}
	delete(floorplans.plans, id)
	return removed, http.StatusOK, map[string]string{"status": "deleted"}
}

func floorplanRoutes() []apiRoute {
	return []apiRoute{
		{http.MethodGet, "/api/floorplans", tierRead, listFloorplansHandler},
		{http.MethodGet, "/api/floorplans/:id/:file", tierRead, getFloorplanFileHandler},
		{http.MethodGet, "/api/floorplans/:id/lights", tierRead, getFloorplanLightsHandler},
		{http.MethodPut, "/api/floorplans/:id/lights/:index", tierWrite, putFloorplanLightHandler},
		// Admin only: a plan decides which circuits the tile can switch.
		{http.MethodPost, "/api/floorplans", tierAdmin, uploadFloorplanHandler},
		{http.MethodDelete, "/api/floorplans/:id", tierAdmin, deleteFloorplanHandler},
	}
}
