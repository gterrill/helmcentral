package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/labstack/echo/v4"
)

type zipEntry struct {
	name string
	body []byte
	mode fs.FileMode
}

func buildZip(t *testing.T, entries []zipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		if e.mode != 0 {
			h.SetMode(e.mode)
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(e.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func pngPicture(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func jpegPicture(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, w, h)), nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// webpPicture is the header of a lossless WebP and no picture: enough for a
// size check, and refused by a decode.
func webpPicture(w, h int) []byte {
	chunk := make([]byte, 6)
	chunk[0] = 0x2f
	binary.LittleEndian.PutUint32(chunk[1:], uint32(w-1)|uint32(h-1)<<14)
	out := append([]byte("RIFF"), 0, 0, 0, 0)
	out = append(out, "WEBPVP8L"...)
	out = binary.LittleEndian.AppendUint32(out, 5)
	out = append(out, chunk...)
	binary.LittleEndian.PutUint32(out[4:], uint32(len(out)-8))
	return out
}

func planManifest() map[string]any {
	return map[string]any{
		"name": "Test deck", "size": []int{40, 20}, "night": "night.png", "day": "day.jpg",
		"lights": []any{map[string]any{
			"label": "Lamp one", "image": "one.webp", "path": "electrical.switches.bank.one",
			"dimmable": true, "lamps": [][]float64{{0.25, 0.5}},
		}},
	}
}

func planEntries(t *testing.T, manifest any) []zipEntry {
	t.Helper()
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	return []zipEntry{
		{name: "floorplan.json", body: raw},
		{name: "night.png", body: pngPicture(t, 40, 20)},
		{name: "day.jpg", body: jpegPicture(t, 40, 20)},
		{name: "one.webp", body: webpFixture(t, webpBlackHex)},
	}
}

func goodPlanZip(t *testing.T) []byte {
	t.Helper()
	return buildZip(t, planEntries(t, planManifest()))
}

func floorplanTest(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "floorplans")
	t.Setenv("FLOORPLANS_DIR", dir)
	t.Setenv("SETTINGS_FILE", writeTestSettings(t, "127.0.0.1", 3000))
	setupDashboardPagesTest(t)
	loadFloorplans()
	t.Cleanup(resetFloorplans)
	return dir
}

func planUploadRequest(t *testing.T, packed []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", "plan.zip")
	if err != nil {
		t.Fatal(err)
	}
	part.Write(packed)
	mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/floorplans", &body)
	req.Header.Set(echo.HeaderContentType, mw.FormDataContentType())
	return req
}

func uploadPlan(t *testing.T, packed []byte, role string) (int, map[string]any) {
	t.Helper()
	req := planUploadRequest(t, packed)
	rec := httptest.NewRecorder()
	c := echo.New().NewContext(req, rec)
	if role != "" {
		c.Set("hc_session_role", role)
	}
	if err := uploadFloorplanHandler(c); err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func mustUploadPlan(t *testing.T) string {
	t.Helper()
	code, out := uploadPlan(t, goodPlanZip(t), "")
	if code != http.StatusCreated {
		t.Fatalf("upload: %d %v", code, out)
	}
	return out["id"].(string)
}

func deletePlan(t *testing.T, id, role string) (int, map[string]any) {
	t.Helper()
	c, rec := newDashboardPagesRequest(t, http.MethodDelete, "/api/floorplans/"+id, nil)
	c.SetParamNames("id")
	c.SetParamValues(id)
	if role != "" {
		c.Set("hc_session_role", role)
	}
	if err := deleteFloorplanHandler(c); err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func getPlanFile(t *testing.T, plan, file, query string) *httptest.ResponseRecorder {
	t.Helper()
	c, rec := newDashboardPagesRequest(t, http.MethodGet, "/api/floorplans/x/y"+query, nil)
	c.SetParamNames("id", "file")
	c.SetParamValues(plan, file)
	if err := getFloorplanFileHandler(c); err != nil {
		t.Fatal(err)
	}
	return rec
}

func listPlans(t *testing.T) []map[string]any {
	t.Helper()
	c, rec := newDashboardPagesRequest(t, http.MethodGet, "/api/floorplans", nil)
	if err := listFloorplansHandler(c); err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("list: %v %s", err, rec.Body.String())
	}
	return out
}

func assertNoPlanDirs(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected nothing left in %s, got %v", dir, entries)
	}
}

func TestFloorplanUploadAndList(t *testing.T) {
	floorplanTest(t)
	id := mustUploadPlan(t)
	plans := listPlans(t)
	if len(plans) != 1 {
		t.Fatalf("list: %v", plans)
	}
	p := plans[0]
	if p["id"] != id || p["name"] != "Test deck" || p["night"] != "night.png" || p["day"] != "day.jpg" ||
		len(p["lights"].([]any)) != 1 || p["uploaded_at"] == "" {
		t.Fatalf("summary: %v", p)
	}
	if size := p["size"].([]any); size[0] != float64(40) || size[1] != float64(20) {
		t.Fatalf("size: %v", size)
	}
	// Survives a restart.
	loadFloorplans()
	again := listPlans(t)
	if len(again) != 1 || again[0]["uploaded_at"] != p["uploaded_at"] {
		t.Fatalf("after reload: %v", again)
	}
}

func TestFloorplanUploadFaultsLeaveNothing(t *testing.T) {
	with := func(change func(m map[string]any)) func(t *testing.T) []byte {
		return func(t *testing.T) []byte {
			m := planManifest()
			change(m)
			return buildZip(t, planEntries(t, m))
		}
	}
	light := func(change func(l map[string]any)) func(t *testing.T) []byte {
		return with(func(m map[string]any) { change(m["lights"].([]any)[0].(map[string]any)) })
	}
	entries := func(change func(t *testing.T, e []zipEntry) []zipEntry) func(t *testing.T) []byte {
		return func(t *testing.T) []byte { return buildZip(t, change(t, planEntries(t, planManifest()))) }
	}
	add := func(e zipEntry) func(t *testing.T) []byte {
		return entries(func(_ *testing.T, all []zipEntry) []zipEntry { return append(all, e) })
	}
	replace := func(name string, body func(t *testing.T) []byte) func(t *testing.T) []byte {
		return entries(func(t *testing.T, all []zipEntry) []zipEntry {
			for i := range all {
				if all[i].name == name {
					all[i].body = body(t)
				}
			}
			return all
		})
	}
	cases := []struct {
		name  string
		build func(t *testing.T) []byte
		want  string
	}{
		{"not a zip", func(*testing.T) []byte { return []byte("plain text") }, "zip"},
		{"no manifest", entries(func(_ *testing.T, e []zipEntry) []zipEntry { return e[1:] }), "floorplan.json"},
		{"manifest not JSON", replace("floorplan.json", func(*testing.T) []byte { return []byte("{") }), "floorplan.json"},
		{"manifest trailing data", replace("floorplan.json", func(t *testing.T) []byte {
			raw, _ := json.Marshal(planManifest())
			return append(raw, "{}"...)
		}), "floorplan.json"},
		{"unknown field", with(func(m map[string]any) { m["nmae"] = "x" }), "nmae"},
		{"unnamed entry", add(zipEntry{name: "extra.png", body: []byte("x")}), "extra.png"},
		{"duplicate entry", add(zipEntry{name: "night.png", body: []byte("x")}), "night.png"},
		{"dot dot entry", add(zipEntry{name: "../escape.png", body: []byte("x")}), "../escape.png"},
		{"absolute entry", add(zipEntry{name: "/etc/x.png", body: []byte("x")}), "/etc/x.png"},
		{"folder entry", add(zipEntry{name: "pics/", mode: fs.ModeDir | 0o755}), "pics/"},
		{"link entry", entries(func(_ *testing.T, e []zipEntry) []zipEntry {
			e[1] = zipEntry{name: "night.png", body: []byte("/etc/passwd"), mode: fs.ModeSymlink | 0o777}
			return e
		}), "link"},
		{"dot dot named", with(func(m map[string]any) { m["night"] = "../night.png" }), "../night.png"},
		{"nested name", with(func(m map[string]any) { m["night"] = "a/night.png" }), "a/night.png"},
		{"hidden name", with(func(m map[string]any) { m["night"] = ".meta.json" }), ".meta.json"},
		{"manifest as picture", with(func(m map[string]any) { m["night"] = "floorplan.json" }), "floorplan.json"},
		{"missing picture", entries(func(_ *testing.T, e []zipEntry) []zipEntry { return e[:3] }), "one.webp"},
		{"no night", with(func(m map[string]any) { delete(m, "night") }), "night"},
		{"no day", with(func(m map[string]any) { delete(m, "day") }), "day"},
		{"no name", with(func(m map[string]any) { m["name"] = " " }), "name"},
		{"long name", with(func(m map[string]any) { m["name"] = strings.Repeat("n", 49) }), "name"},
		{"size one number", with(func(m map[string]any) { m["size"] = []int{40} }), "size"},
		{"size three numbers", with(func(m map[string]any) { m["size"] = []int{40, 20, 1} }), "size"},
		{"size zero", with(func(m map[string]any) { m["size"] = []int{0, 20} }), "size"},
		{"side over 4096", with(func(m map[string]any) { m["size"] = []int{4097, 20} }), "4096"},
		{"wrong dimensions", replace("night.png", func(t *testing.T) []byte { return pngPicture(t, 39, 20) }), "night.png"},
		{"wrong webp dimensions", replace("one.webp", func(*testing.T) []byte { return webpPicture(40, 21) }), "one.webp"},
		{"not a picture", replace("night.png", func(*testing.T) []byte { return []byte("GIF89a\x28\x00\x14\x00\x00\x00\x00;") }), "night.png"},
		// A whole GIF of the right size: this binary can decode it, so only the
		// format list refuses it.
		{"gif", replace("night.png", func(t *testing.T) []byte {
			var buf bytes.Buffer
			if err := gif.Encode(&buf, image.NewGray(image.Rect(0, 0, 40, 20)), nil); err != nil {
				t.Fatal(err)
			}
			return buf.Bytes()
		}), "PNG, JPEG or WebP"},
		// The decoder skips a stray byte before the second marker; the type
		// check that serves the picture does not.
		{"jpeg that can't be served", replace("night.png", func(t *testing.T) []byte {
			b := jpegPicture(t, 40, 20)
			return append([]byte{0xff, 0xd8, 0x00}, b[2:]...)
		}), "PNG, JPEG or WebP"},
		{"broken header", replace("night.png", func(*testing.T) []byte { return []byte("\x89PNG\r\n\x1a\nshort") }), "night.png"},
		{"light no label", light(func(l map[string]any) { l["label"] = "" }), "label"},
		{"light image unlisted", light(func(l map[string]any) { delete(l, "image") }), "image"},
		{"light path not a switch", light(func(l map[string]any) { l["path"] = "electrical.batteries.1" }), "switch"},
		{"light path is a leaf", light(func(l map[string]any) { l["path"] = "electrical.switches.bank.one.state" }), "switch"},
		{"no lamps", light(func(l map[string]any) { l["lamps"] = [][]float64{} }), "lamp"},
		{"lamp out of range", light(func(l map[string]any) { l["lamps"] = [][]float64{{1.1, 0}} }), "lamp"},
		{"lamp negative", light(func(l map[string]any) { l["lamps"] = [][]float64{{0, -0.1}} }), "lamp"},
		{"lamp one number", light(func(l map[string]any) { l["lamps"] = [][]float64{{0.5}} }), "lamp"},
		{"lamp three numbers", light(func(l map[string]any) { l["lamps"] = [][]float64{{0.5, 0.5, 0.5}} }), "lamp"},
		{"duplicate light path", with(func(m map[string]any) {
			l := m["lights"].([]any)
			m["lights"] = append(l, l[0])
		}), "same switch"},
		{"33 lights", with(func(m map[string]any) {
			var lights []any
			for i := 0; i < 33; i++ {
				lights = append(lights, map[string]any{"label": "L", "image": "one.webp",
					"path": "electrical.switches.bank." + strings.Repeat("a", i+1), "lamps": [][]float64{{0, 0}}})
			}
			m["lights"] = lights
		}), "32"},
		{"unpacked too big", replace("night.png", func(t *testing.T) []byte {
			return append(pngPicture(t, 40, 20), make([]byte, floorplanMaxBytes)...)
		}), "25 MiB"},
		{"packed too big", func(t *testing.T) []byte { return make([]byte, floorplanMaxBytes+1) }, "25 MiB"},
		{"request too big", func(t *testing.T) []byte { return make([]byte, floorplanMaxBytes+1<<20) }, "25 MiB"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := floorplanTest(t)
			code, out := uploadPlan(t, tc.build(t), "")
			if code != http.StatusBadRequest && code != http.StatusRequestEntityTooLarge {
				t.Fatalf("expected a refusal, got %d %v", code, out)
			}
			if msg, _ := out["error"].(string); !strings.Contains(msg, tc.want) {
				t.Fatalf("message %q does not name %q", msg, tc.want)
			}
			assertNoPlanDirs(t, dir)
		})
	}
}

func TestFloorplanStartClearsLeftoversAndSkipsBrokenPlans(t *testing.T) {
	dir := floorplanTest(t)
	good := mustUploadPlan(t)
	broken := mustUploadPlan(t)
	if err := os.Remove(filepath.Join(dir, broken, "night.png")); err != nil {
		t.Fatal(err)
	}
	leftover := filepath.Join(dir, ".upload-123")
	if err := os.MkdirAll(leftover, 0o755); err != nil {
		t.Fatal(err)
	}
	loadFloorplans()
	if _, err := os.Stat(leftover); !os.IsNotExist(err) {
		t.Fatalf("leftover temp directory not cleared: %v", err)
	}
	plans := listPlans(t)
	if len(plans) != 1 || plans[0]["id"] != good {
		t.Fatalf("a broken plan is missing: %v", plans)
	}
}

func TestFloorplanUnreadableDirectoryIsNotAnEmptyList(t *testing.T) {
	dir := floorplanTest(t)
	if err := os.WriteFile(dir, []byte("not a directory"), 0o644); err != nil {
		t.Fatal(err)
	}
	loadFloorplans()
	c, rec := newDashboardPagesRequest(t, http.MethodGet, "/api/floorplans", nil)
	if err := listFloorplansHandler(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
}

func TestFloorplanFileRouteServesOnlyListedPictures(t *testing.T) {
	floorplanTest(t)
	id := mustUploadPlan(t)
	get := func(plan, file string) *httptest.ResponseRecorder { return getPlanFile(t, plan, file, "") }
	for file, mime := range map[string]string{"night.png": "image/png", "day.jpg": "image/jpeg", "one.webp": "image/webp"} {
		rec := get(id, file)
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != mime ||
			!strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
			t.Fatalf("%s: %d %v", file, rec.Code, rec.Header())
		}
	}
	for _, file := range []string{"floorplan.json", ".meta.json", "other.png", "../" + id + "/night.png", ".."} {
		if rec := get(id, file); rec.Code != http.StatusNotFound || rec.Header().Get("Cache-Control") != "" {
			t.Fatalf("%q: %d %v", file, rec.Code, rec.Header())
		}
	}
	if rec := get("nope", "night.png"); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown plan: %d", rec.Code)
	}
}

func TestFloorplanRouteTiers(t *testing.T) {
	want := map[string]apiTier{
		"GET /api/floorplans": tierRead, "GET /api/floorplans/:id/:file": tierRead,
		"POST /api/floorplans": tierAdmin, "DELETE /api/floorplans/:id": tierAdmin,
		"GET /api/floorplans/:id/lights": tierRead, "PUT /api/floorplans/:id/lights/:index": tierWrite,
	}
	got := map[string]apiTier{}
	for _, r := range buildAPIRoutes(nil, nil, &motionAccumulator{}) {
		if strings.HasPrefix(r.Path, "/api/floorplans") {
			got[r.Method+" "+r.Path] = r.Tier
		}
	}
	if len(got) != len(want) {
		t.Fatalf("routes: %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("%s: tier %v, want %v", k, got[k], v)
		}
	}
}

func TestFloorplanUploadAndDeleteAreAdminOnly(t *testing.T) {
	dir := floorplanTest(t)
	if code, _ := uploadPlan(t, goodPlanZip(t), roleReadwrite); code != http.StatusForbidden {
		t.Fatalf("upload: %d", code)
	}
	assertNoPlanDirs(t, dir)
	id := mustUploadPlan(t)
	if code, _ := deletePlan(t, id, roleReadwrite); code != http.StatusForbidden {
		t.Fatalf("delete: %d", code)
	}
	if code, out := deletePlan(t, id, roleAdmin); code != http.StatusOK {
		t.Fatalf("admin delete: %d %v", code, out)
	}
	assertNoPlanDirs(t, dir)
	if code, _ := deletePlan(t, id, roleAdmin); code != http.StatusNotFound {
		t.Fatalf("second delete: %d", code)
	}
}

// floorplanWidget is a tile with one level, or none for "".
func floorplanWidget(planID string, readings ...floorplanReading) dashboardLayoutItem {
	if planID == "" {
		return levelsWidget(nil, readings...)
	}
	return levelsWidget([]string{planID}, readings...)
}

func levelsWidget(plans []string, readings ...floorplanReading) dashboardLayoutItem {
	return dashboardLayoutItem{ID: "floorplan:aaaa1111", W: 6, H: 6,
		Floorplan: &dashboardFloorplanConfig{Plans: plans, Readings: readings}}
}

func createFloorplanPage(t *testing.T, name string, widgets ...dashboardLayoutItem) (int, string) {
	t.Helper()
	c, rec := newDashboardPagesRequest(t, http.MethodPost, "/api/dashboard-pages", map[string]any{"name": name, "widgets": widgets})
	if err := createDashboardPageHandler(c); err != nil {
		t.Fatal(err)
	}
	var out struct {
		ID string `json:"id"`
	}
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out.ID
}

func patchFloorplanPage(t *testing.T, id string, widgets ...dashboardLayoutItem) (int, string) {
	t.Helper()
	c, rec := newDashboardPagesRequest(t, http.MethodPatch, "/api/dashboard-pages/"+id, map[string]any{"widgets": widgets})
	c.SetParamNames("id")
	c.SetParamValues(id)
	if err := patchDashboardPageHandler(c); err != nil {
		t.Fatal(err)
	}
	return rec.Code, rec.Body.String()
}

func TestFloorplanDeleteRefusedWhileATileUsesIt(t *testing.T) {
	floorplanTest(t)
	id := mustUploadPlan(t)
	if code, _ := createFloorplanPage(t, "Saloon wall", floorplanWidget(id)); code != http.StatusCreated {
		t.Fatalf("create: %d", code)
	}
	code, out := deletePlan(t, id, "")
	if code != http.StatusConflict || !strings.Contains(out["error"].(string), "Saloon wall") {
		t.Fatalf("got %d %v", code, out)
	}
	if len(listPlans(t)) != 1 {
		t.Fatal("the plan is still there")
	}
}

func TestFloorplanDeleteRefusedWhenPagesFileCouldNotBeRead(t *testing.T) {
	for name, break_ := range map[string]func(t *testing.T, path string){
		"corrupt": func(t *testing.T, path string) { os.WriteFile(path, []byte("{broken"), 0o644) },
		"unreadable": func(t *testing.T, path string) {
			os.Remove(path)
			if err := os.Mkdir(path, 0o755); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			floorplanTest(t)
			id := mustUploadPlan(t)
			break_(t, dashboardPagesFilePath())
			loadDashboardPagesForTest(t)
			code, out := deletePlan(t, id, "")
			if code != http.StatusInternalServerError || !strings.Contains(out["error"].(string), "pages") {
				t.Fatalf("got %d %v", code, out)
			}
			if len(listPlans(t)) != 1 {
				t.Fatal("the plan is still there")
			}
		})
	}
}

// Whichever wins, never both: a page saved with a tile for a deleted plan,
// whether the plan is the first level or the second.
func TestFloorplanDeleteRacesWithSave(t *testing.T) {
	floorplanTest(t)
	code, pageID := createFloorplanPage(t, "Other")
	if code != http.StatusCreated {
		t.Fatal(code)
	}
	top := mustUploadPlan(t)
	for i := 0; i < 80; i++ {
		id := mustUploadPlan(t)
		plans := []string{id}
		if i >= 40 {
			plans = []string{top, id}
		}
		var saved, deleted int
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			if i%2 == 0 {
				saved, _ = createFloorplanPage(t, "Racer", levelsWidget(plans))
			} else {
				saved, _ = patchFloorplanPage(t, pageID, levelsWidget(plans))
			}
		}()
		go func() {
			defer wg.Done()
			deleted, _ = deletePlan(t, id, "")
		}()
		wg.Wait()
		ok := saved == http.StatusCreated || saved == http.StatusOK
		if ok == (deleted == http.StatusOK) {
			t.Fatalf("round %d: save %d, delete %d", i, saved, deleted)
		}
	}
}

// A missing plan stays on its page and can be copied to a new one, as
// "Duplicate to" does. A plan no page holds is refused.
func TestFloorplanUnknownPlanIsKeptOnItsPageButRefusedAsNew(t *testing.T) {
	floorplanTest(t)
	id := mustUploadPlan(t)
	_, pageID := createFloorplanPage(t, "Has it", floorplanWidget(id))
	_, otherID := createFloorplanPage(t, "Other")
	// The plan goes missing from disk.
	resetFloorplans()
	loadFloorplansFrom := t.TempDir()
	t.Setenv("FLOORPLANS_DIR", loadFloorplansFrom)
	loadFloorplans()

	if code, body := patchFloorplanPage(t, pageID, floorplanWidget(id)); code != http.StatusOK {
		t.Fatalf("same page: %d %s", code, body)
	}
	if code, _ := patchFloorplanPage(t, otherID, floorplanWidget(id)); code != http.StatusBadRequest {
		t.Fatalf("another page: %d", code)
	}
	if code, _ := createFloorplanPage(t, "Copy", floorplanWidget(id)); code != http.StatusCreated {
		t.Fatalf("copy of the page: %d", code)
	}
	if code, _ := createFloorplanPage(t, "New", floorplanWidget("no-page-holds-this")); code != http.StatusBadRequest {
		t.Fatalf("new page: %d", code)
	}
	if code, _ := createFloorplanPage(t, "Not configured", floorplanWidget("")); code != http.StatusCreated {
		t.Fatalf("no plan yet: %d", code)
	}
}
