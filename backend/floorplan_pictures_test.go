package main

import (
	"bytes"
	"encoding/hex"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Made with cwebp, as there is no WebP encoder here. All are 40 by 20.
const (
	// Lossless, solid black.
	webpBlackHex = "524946461a000000574542505650384c0e0000002f27c00400071011fd0f4444ff03"
	// Lossy, solid (200, 40, 0).
	webpLossyHex = "524946464e0000005745425056503820420000005003009d012a280014003e31188a43a221a112b400200304b3803b007e00002bf7c37000fef5891ffffb3bbf4eefd3bbfc957ffff4287f4287f4287ff41200000000"
	// Lossy, (200, 40, 0) at alpha 128.
	webpLossyHalfHex = "524946467200000057454250565038580a00000010000000270000130000414c50480a000000010750c088084444ff0356503820420000005003009d012a280014003e31188a43a221a112b400200304b3803b007e00002bf7c37000fef5891ffffb3bbf4eefd3bbfc957ffff4287f4287f4287ff41200000000"
)

func webpFixture(t *testing.T, h string) []byte {
	t.Helper()
	raw, err := hex.DecodeString(h)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func paintedPicture(t *testing.T, w, h int, at func(x, y int) color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, at(x, y))
		}
	}
	return encodePNG(t, img)
}

func flatPicture(t *testing.T, w, h int, c color.NRGBA) []byte {
	t.Helper()
	return paintedPicture(t, w, h, func(int, int) color.NRGBA { return c })
}

// palettedPicture is half colour 0 and half colour 1.
func palettedPicture(t *testing.T, w, h int, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewPaletted(image.Rect(0, 0, w, h), color.Palette{c, color.NRGBA{255, 255, 255, c.A}})
	for i := range img.Pix {
		img.Pix[i] = uint8(i % 2)
	}
	return encodePNG(t, img)
}

// picturesZip is planManifest's package at w by h with these three pictures.
func picturesZip(t *testing.T, w, h int, night, day, light []byte) []byte {
	t.Helper()
	m := planManifest()
	m["size"] = []int{w, h}
	entries := planEntries(t, m)
	entries[1].body, entries[2].body, entries[3].body = night, day, light
	return buildZip(t, entries)
}

func mustUploadPictures(t *testing.T, w, h int, night, day, light []byte) string {
	t.Helper()
	code, out := uploadPlan(t, picturesZip(t, w, h, night, day, light), "")
	if code != http.StatusCreated {
		t.Fatalf("upload: %d %v", code, out)
	}
	return out["id"].(string)
}

func smallCopy(t *testing.T, dir, id, name string) image.Image {
	t.Helper()
	f, err := os.Open(filepath.Join(dir, id, ".small-"+name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func pixelAt(img image.Image, x, y int) color.NRGBA {
	return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
}

func alphaPlane(img image.Image) []uint8 {
	b := img.Bounds()
	out := make([]uint8, 0, b.Dx()*b.Dy())
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			out = append(out, pixelAt(img, x, y).A)
		}
	}
	return out
}

func TestFloorplanSpan(t *testing.T) {
	spanZip := func(t *testing.T, span any) []byte {
		m := planManifest()
		if span != nil {
			m["span"] = span
		}
		return buildZip(t, planEntries(t, m))
	}
	for name, tc := range map[string]struct {
		span any
		want []any
	}{
		"absent":        {nil, nil},
		"good":          {[]float64{1.8, 11.8}, []any{1.8, 11.8}},
		"negative left": {[]float64{-1.5, 9}, []any{-1.5, 9.0}},
		"both negative": {[]float64{-9, -8}, []any{-9.0, -8.0}},
		"the limits":    {[]float64{-200, 200}, []any{-200.0, 200.0}},
		"one metre":     {[]float64{2, 3}, []any{2.0, 3.0}},
	} {
		t.Run(name, func(t *testing.T) {
			floorplanTest(t)
			code, out := uploadPlan(t, spanZip(t, tc.span), "")
			if code != http.StatusCreated {
				t.Fatalf("upload: %d %v", code, out)
			}
			check := func(when string, plan map[string]any) {
				got, present := plan["span"]
				if tc.want == nil {
					if present {
						t.Fatalf("%s: span should be absent, got %v", when, got)
					}
					return
				}
				if !reflect.DeepEqual(got, any(tc.want)) {
					t.Fatalf("%s: span %v, want %v", when, got, tc.want)
				}
			}
			check("upload", out)
			check("list", listPlans(t)[0])
			loadFloorplans()
			check("after restart", listPlans(t)[0])
		})
	}
	for name, span := range map[string]any{
		"reversed":      []float64{9, 2},
		"equal":         []float64{2, 2},
		"under a metre": []float64{2, 2.9},
		"no numbers":    []float64{},
		"one number":    []float64{2},
		"three numbers": []float64{1, 5, 9},
		"left too far":  []float64{-200.5, 0},
		"right too far": []float64{0, 200.5},
		"a string":      "1 to 9",
		"strings":       []string{"1", "9"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := floorplanTest(t)
			code, out := uploadPlan(t, spanZip(t, span), "")
			if msg, _ := out["error"].(string); code != http.StatusBadRequest || !strings.Contains(msg, "span") {
				t.Fatalf("got %d %v", code, out)
			}
			assertNoPlanDirs(t, dir)
		})
	}
}

func TestFloorplanPictureThatWontDecodeIsRefused(t *testing.T) {
	whole := pngPicture(t, 40, 20)
	jpg := jpegPicture(t, 40, 20)
	for name, tc := range map[string]struct {
		night, day, light []byte
		want              string
	}{
		"webp header only": {whole, whole, webpPicture(40, 20), "one.webp"},
		"png cut short":    {whole[:len(whole)-20], whole, whole, "night.png"},
		"jpeg cut short":   {whole, jpg[:len(jpg)-20], whole, "day.jpg"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := floorplanTest(t)
			code, out := uploadPlan(t, picturesZip(t, 40, 20, tc.night, tc.day, tc.light), "")
			msg, _ := out["error"].(string)
			if code != http.StatusBadRequest || !strings.Contains(msg, tc.want) || !strings.Contains(msg, "can't be read") {
				t.Fatalf("got %d %v", code, out)
			}
			assertNoPlanDirs(t, dir)
		})
	}
}

func TestFloorplanLightsMustBeClearWhereTheNightPictureIs(t *testing.T) {
	const w, h = 40, 20
	clear := color.NRGBA{}
	black := color.NRGBA{0, 0, 0, 255}
	// The left half is clear, the right half solid.
	half := func(x, _ int) color.NRGBA {
		if x < w/2 {
			return clear
		}
		return black
	}
	clearNight := paintedPicture(t, w, h, half)
	solidNight := flatPicture(t, w, h, black)
	solidJPEG := jpegPicture(t, w, h)
	// 100 by 100 has 10,000 pixels, so 10 of them are 0.1%.
	spots := func(n int) []byte {
		return paintedPicture(t, 100, 100, func(x, y int) color.NRGBA {
			if y == 0 && x < n {
				return black
			}
			return clear
		})
	}
	empty := flatPicture(t, 100, 100, clear)

	for name, tc := range map[string]struct {
		w, h         int
		night, light []byte
		ok           bool
	}{
		"matching clear backgrounds":   {w, h, clearNight, paintedPicture(t, w, h, half), true},
		"clear light on solid night":   {w, h, solidNight, flatPicture(t, w, h, clear), true},
		"opaque light on solid night":  {w, h, solidNight, solidJPEG, true},
		"clear light on clear night":   {w, h, clearNight, flatPicture(t, w, h, clear), true},
		"opaque png on clear night":    {w, h, clearNight, solidNight, false},
		"opaque jpeg on clear night":   {w, h, clearNight, solidJPEG, false},
		"opaque webp on clear night":   {w, h, clearNight, webpFixture(t, webpBlackHex), false},
		"lossy webp on clear night":    {w, h, clearNight, webpFixture(t, webpLossyHex), false},
		"half clear webp, clear night": {w, h, clearNight, webpFixture(t, webpLossyHalfHex), false},
		"clear palette light":          {w, h, clearNight, palettedPicture(t, w, h, clear), true},
		"solid palette light":          {w, h, clearNight, palettedPicture(t, w, h, black), false},
		"clear palette night":          {w, h, palettedPicture(t, w, h, clear), solidNight, false},
		"alpha 64 above":               {w, h, flatPicture(t, w, h, clear), flatPicture(t, w, h, color.NRGBA{0, 0, 0, 64}), true},
		"alpha 65 above":               {w, h, flatPicture(t, w, h, clear), flatPicture(t, w, h, color.NRGBA{0, 0, 0, 65}), false},
		"at the tolerance":             {100, 100, empty, spots(10), true},
		"just over the tolerance":      {100, 100, empty, spots(11), false},
	} {
		t.Run(name, func(t *testing.T) {
			dir := floorplanTest(t)
			// The day picture is solid and is not compared.
			day := flatPicture(t, tc.w, tc.h, black)
			code, out := uploadPlan(t, picturesZip(t, tc.w, tc.h, tc.night, day, tc.light), "")
			if tc.ok {
				if code != http.StatusCreated {
					t.Fatalf("got %d %v", code, out)
				}
				return
			}
			msg, _ := out["error"].(string)
			if code != http.StatusBadRequest || !strings.Contains(msg, `"one.webp" is solid where the night picture is transparent`) {
				t.Fatalf("got %d %v", code, out)
			}
			assertNoPlanDirs(t, dir)
		})
	}
}

func TestFloorplanSmallCopySizes(t *testing.T) {
	for name, tc := range map[string]struct{ w, h, sw, sh int }{
		"wide":      {2500, 1800, 1100, 792},
		"small":     {40, 20, 40, 20},
		"just 1100": {1100, 900, 1100, 900},
		"tall":      {1000, 2200, 500, 1100},
		"very flat": {4000, 1, 1100, 1},
		"very thin": {1, 4000, 1, 1100},
		"half up":   {2200, 101, 1100, 51},
	} {
		t.Run(name, func(t *testing.T) {
			dir := floorplanTest(t)
			pic := pngPicture(t, tc.w, tc.h)
			id := mustUploadPictures(t, tc.w, tc.h, pic, pic, pic)
			for _, file := range []string{"night.png", "day.jpg", "one.webp"} {
				if b := smallCopy(t, dir, id, file).Bounds(); b.Dx() != tc.sw || b.Dy() != tc.sh {
					t.Fatalf("%s: %v, want %d by %d", file, b, tc.sw, tc.sh)
				}
			}
			if plan := listPlans(t)[0]; plan["small"] != true {
				t.Fatalf("list: %v", plan)
			}
			loadFloorplans()
			if plan := listPlans(t)[0]; plan["small"] != true {
				t.Fatalf("after restart: %v", plan)
			}
		})
	}
}

func TestFloorplanSmallCopiesShareAlpha(t *testing.T) {
	dir := floorplanTest(t)
	const w, h = 1700, 900
	paint := func(tint uint8) []byte {
		return paintedPicture(t, w, h, func(x, y int) color.NRGBA {
			return color.NRGBA{uint8(x) + tint, uint8(y) * tint, tint, uint8(x*7 + y*13)}
		})
	}
	id := mustUploadPictures(t, w, h, paint(3), paint(90), paint(211))
	night := alphaPlane(smallCopy(t, dir, id, "night.png"))
	if !bytes.Equal(night, alphaPlane(smallCopy(t, dir, id, "one.webp"))) {
		t.Fatal("the light's copy has different alpha from the night picture's")
	}
}

func TestFloorplanSmallCopyColours(t *testing.T) {
	t.Run("colour under clear pixels stays out", func(t *testing.T) {
		dir := floorplanTest(t)
		const w, h = 2200, 100
		pic := paintedPicture(t, w, h, func(x, _ int) color.NRGBA {
			if x <= 1100 {
				return color.NRGBA{0, 0, 255, 255}
			}
			return color.NRGBA{255, 0, 0, 0}
		})
		id := mustUploadPictures(t, w, h, pic, pic, pic)
		small := smallCopy(t, dir, id, "night.png")
		// Column 550 is one solid column and one clear one.
		if got := pixelAt(small, 550, 10); got != (color.NRGBA{0, 0, 255, 128}) {
			t.Fatalf("edge: %v", got)
		}
	})
	for name, c := range map[string]color.NRGBA{
		"solid": {17, 130, 201, 255},
		"faint": {17, 130, 201, 77},
	} {
		t.Run("a flat colour stays, "+name, func(t *testing.T) {
			dir := floorplanTest(t)
			pic := flatPicture(t, 1300, 700, c)
			id := mustUploadPictures(t, 1300, 700, pic, pic, pic)
			small := smallCopy(t, dir, id, "night.png")
			b := small.Bounds()
			for y := 0; y < b.Dy(); y++ {
				for x := 0; x < b.Dx(); x++ {
					if got := pixelAt(small, x, y); got != c {
						t.Fatalf("%d,%d: %v, want %v", x, y, got, c)
					}
				}
			}
		})
	}
	// The copy must look as the browser draws the picture itself. WebP and
	// JPEG store colour on different scales.
	near := func(t *testing.T, got, want color.NRGBA) {
		t.Helper()
		off := func(a, b uint8) bool { return int(a)-int(b) > 4 || int(b)-int(a) > 4 }
		if off(got.R, want.R) || off(got.G, want.G) || off(got.B, want.B) || off(got.A, want.A) {
			t.Fatalf("got %v, want about %v", got, want)
		}
	}
	t.Run("lossy webp and jpeg", func(t *testing.T) {
		dir := floorplanTest(t)
		orange := color.NRGBA{200, 40, 0, 255}
		src := image.NewNRGBA(image.Rect(0, 0, 40, 20))
		for i := 0; i < len(src.Pix); i += 4 {
			copy(src.Pix[i:], []uint8{orange.R, orange.G, orange.B, orange.A})
		}
		var jpg bytes.Buffer
		if err := jpeg.Encode(&jpg, src, &jpeg.Options{Quality: 95}); err != nil {
			t.Fatal(err)
		}
		id := mustUploadPictures(t, 40, 20, webpFixture(t, webpLossyHex), jpg.Bytes(), webpFixture(t, webpLossyHalfHex))
		near(t, pixelAt(smallCopy(t, dir, id, "night.png"), 5, 5), orange)
		near(t, pixelAt(smallCopy(t, dir, id, "day.jpg"), 5, 5), orange)
		near(t, pixelAt(smallCopy(t, dir, id, "one.webp"), 5, 5), color.NRGBA{200, 40, 0, 128})
	})
}

func TestFloorplanSmallPictureRoute(t *testing.T) {
	dir := floorplanTest(t)
	id := mustUploadPlan(t)
	get := func(file, query string) *httptest.ResponseRecorder { return getPlanFile(t, id, file, query) }
	refused := func(t *testing.T, rec *httptest.ResponseRecorder, status int) {
		t.Helper()
		if rec.Code != status || rec.Header().Get("Cache-Control") != "" ||
			!strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
			t.Fatalf("got %d %v %s", rec.Code, rec.Header(), rec.Body.String())
		}
	}
	for _, file := range []string{"night.png", "day.jpg", "one.webp"} {
		rec := get(file, "?size=small")
		h := rec.Header()
		if rec.Code != http.StatusOK || h.Get("Content-Type") != "image/png" ||
			h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Cache-Control") != "private, max-age=31536000, immutable" {
			t.Fatalf("%s: %d %v", file, rec.Code, h)
		}
		want, err := os.ReadFile(filepath.Join(dir, id, ".small-"+file+".png"))
		if err != nil || !bytes.Equal(rec.Body.Bytes(), want) {
			t.Fatalf("%s: not the copy: %v", file, err)
		}
	}
	for _, query := range []string{"?size=large", "?size=", "?size=Small"} {
		rec := get("night.png", query)
		refused(t, rec, http.StatusBadRequest)
		if !strings.Contains(rec.Body.String(), "size") {
			t.Fatalf("%s: %s", query, rec.Body.String())
		}
	}
	for _, file := range []string{".small-night.png.png", "floorplan.json", "other.png"} {
		refused(t, get(file, "?size=small"), http.StatusNotFound)
	}

	logged := captureLog(t)
	if err := os.Remove(filepath.Join(dir, id, ".small-night.png.png")); err != nil {
		t.Fatal(err)
	}
	refused(t, get("night.png", "?size=small"), http.StatusNotFound)
	if !strings.Contains(logged.String(), id) || !strings.Contains(logged.String(), ".small-night.png.png") {
		t.Fatalf("a missing copy is logged: %q", logged.String())
	}

	// A plan uploaded before there were copies: its meta has no "small".
	if err := os.WriteFile(filepath.Join(dir, id, ".meta.json"), []byte(`{"uploaded_at":"2026-12-01T00:00:00Z"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	loadFloorplans()
	if plan := listPlans(t)[0]; plan["small"] != false {
		t.Fatalf("list: %v", plan)
	}
	refused(t, get("day.jpg", "?size=small"), http.StatusNotFound)
	if rec := get("day.jpg", ""); rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("full size: %d %v", rec.Code, rec.Header())
	}
}
