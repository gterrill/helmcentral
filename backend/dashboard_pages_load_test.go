package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

// A dashboard pages file that exists but can't be used must never be written
// over, and must never be served as "no pages".

const dashboardPagesFixture = `{"pages":[{"id":"p1","name":"Saloon","widgets":[]}],` +
	`"displays":[{"id":"d1","name":"Wall","slug":"wall","width":1920,"height":1080}]}`

// dashboardPagesPaths points both files at an empty directory.
func dashboardPagesPaths(t *testing.T) (pages, legacy string) {
	t.Helper()
	dir := t.TempDir()
	pages = filepath.Join(dir, "dashboard-pages.json")
	legacy = filepath.Join(dir, "dashboard-layout.json")
	t.Setenv("DASHBOARD_PAGES_FILE", pages)
	t.Setenv("DASHBOARD_LAYOUT_FILE", legacy)
	return pages, legacy
}

// loadDamagedDashboardPages loads a pages file that doesn't parse, and returns
// its path and bytes.
func loadDamagedDashboardPages(t *testing.T) (string, []byte) {
	t.Helper()
	path, _ := dashboardPagesPaths(t)
	damaged := []byte(dashboardPagesFixture[:len(dashboardPagesFixture)-5])
	if err := os.WriteFile(path, damaged, 0o600); err != nil {
		t.Fatal(err)
	}
	loadDashboardPagesForTest(t)
	return path, damaged
}

func assertFileUnchanged(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s was rewritten:\n%s", path, got)
	}
}

func assertNoDashboardPagesInMemory(t *testing.T) {
	t.Helper()
	dashboardPagesMu.RLock()
	defer dashboardPagesMu.RUnlock()
	if len(dashboardPagesState) != 0 || len(displaysState) != 0 || dashboardRibbonState != nil {
		t.Errorf("expected nothing in memory, got %d pages, %d displays, ribbon %v",
			len(dashboardPagesState), len(displaysState), dashboardRibbonState)
	}
	if dashboardPagesLoadErr == nil {
		t.Error("expected the load error to be recorded")
	}
}

func TestDashboardPagesLoadLeavesAnUnreadableFileAlone(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a mode 0 file")
	}
	path, _ := dashboardPagesPaths(t)
	if err := os.WriteFile(path, []byte(dashboardPagesFixture), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o600) })

	loadDashboardPagesForTest(t)

	assertNoDashboardPagesInMemory(t)
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	assertFileUnchanged(t, path, []byte(dashboardPagesFixture))
}

func TestDashboardPagesLoadWritesNothingWhenTheLegacyFileIsUnreadable(t *testing.T) {
	path, legacy := dashboardPagesPaths(t)
	// A directory reads as an error for every user, root included.
	if err := os.Mkdir(legacy, 0o755); err != nil {
		t.Fatal(err)
	}

	loadDashboardPagesForTest(t)

	assertNoDashboardPagesInMemory(t)
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a pages file was created (stat: %v)", err)
	}
}

func TestDashboardPagesDamagedFileSurvivesStartup(t *testing.T) {
	vesselFixtureStore(t)
	path, damaged := loadDamagedDashboardPages(t)
	assertNoDashboardPagesInMemory(t)
	assertFileUnchanged(t, path, damaged)

	if err := convertDashboardTilesToEquipment(); err != nil {
		t.Fatalf("the conversion must not stop startup: %v", err)
	}
	assertFileUnchanged(t, path, damaged)
}

func TestDashboardPagesDamagedFileSurvivesEveryWriter(t *testing.T) {
	for name, w := range map[string]struct {
		handler echo.HandlerFunc
		method  string
		path    string
		body    any
	}{
		"create page":    {createDashboardPageHandler, http.MethodPost, "/api/dashboard-pages", map[string]any{"name": "New"}},
		"create display": {createDisplayHandler, http.MethodPost, "/api/displays", map[string]any{"name": "New", "width": 1920, "height": 1080}},
		"ribbon":         {putDashboardRibbonHandler, http.MethodPut, "/api/dashboard-ribbon", map[string]any{"ribbon": nil}},
		"reorder":        {reorderDashboardPagesHandler, http.MethodPut, "/api/dashboard-pages/order", map[string]any{"page_ids": []string{}}},
	} {
		t.Run(name, func(t *testing.T) {
			path, damaged := loadDamagedDashboardPages(t)
			c, rec := newDashboardPagesRequest(t, w.method, w.path, w.body)
			if err := w.handler(c); err != nil {
				t.Fatal(err)
			}
			if rec.Code < 300 {
				t.Errorf("answered %d %s", rec.Code, rec.Body.String())
			}
			assertFileUnchanged(t, path, damaged)
		})
	}
}

// The display delete writes the file itself; it needs a display in memory to
// get that far.
func TestDashboardPagesDisplayDeleteDoesNotWriteAfterALoadError(t *testing.T) {
	path, damaged := loadDamagedDashboardPages(t)
	dashboardPagesMu.Lock()
	displaysState["d1"] = &displayData{ID: "d1", Name: "Wall", Slug: "wall"}
	dashboardPagesMu.Unlock()

	c, rec := newDashboardPagesRequest(t, http.MethodDelete, "/api/displays/d1", nil)
	c.SetParamNames("id")
	c.SetParamValues("d1")
	if err := deleteDisplayHandler(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code < 300 {
		t.Errorf("answered %d %s", rec.Code, rec.Body.String())
	}
	assertFileUnchanged(t, path, damaged)
}

func dashboardFileRoutes() []apiRoute {
	return append(dashboardRoutes(), displayRoutes()...)
}

func TestDashboardPagesRoutesReportTheLoadError(t *testing.T) {
	for _, route := range dashboardFileRoutes() {
		t.Run(route.Method+" "+route.Path, func(t *testing.T) {
			path, damaged := loadDamagedDashboardPages(t)
			c, rec := newDashboardPagesRequest(t, route.Method, route.Path, nil)
			if err := route.Handler(c); err != nil {
				t.Fatal(err)
			}
			var out map[string]string
			_ = json.Unmarshal(rec.Body.Bytes(), &out)
			if rec.Code != http.StatusInternalServerError || out["error"] != dashboardPagesUnreadableMessage {
				t.Errorf("got %d %s", rec.Code, rec.Body.String())
			}
			assertFileUnchanged(t, path, damaged)
		})
	}
}

// With a good file the same routes reach their handlers, which take the lock
// themselves: holding it across the call would hang here.
func TestDashboardPagesRoutesServeAGoodFile(t *testing.T) {
	setupDashboardPagesTest(t)
	for _, route := range dashboardFileRoutes() {
		c, rec := newDashboardPagesRequest(t, route.Method, route.Path, nil)
		if err := route.Handler(c); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(rec.Body.String(), "couldn't be read") {
			t.Errorf("%s %s: %d %s", route.Method, route.Path, rec.Code, rec.Body.String())
		}
	}
}

func TestEquipmentDependantsReportsUnreadableDashboardPages(t *testing.T) {
	vesselFixtureStore(t)
	spare, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Spare pump"})
	if err != nil {
		t.Fatal(err)
	}
	loadDamagedDashboardPages(t)

	if got, err := equipmentDependantsFor(spare.ID); err == nil {
		t.Errorf("expected an error, got %+v", got)
	}
	c, rec := newDocumentEchoContext(http.MethodGet, "/api/inventory/equipment/"+spare.ID+"/dependants", "", spare.ID)
	if err := equipmentDependantsHandler(c); err != nil {
		t.Fatal(err)
	}
	var out map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != http.StatusInternalServerError || out["error"] != dashboardPagesUnreadableMessage {
		t.Errorf("got %d %s", rec.Code, rec.Body.String())
	}
}
