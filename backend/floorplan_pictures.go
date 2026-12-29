package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

const (
	// floorplanSmallSide is the longest side of a picture's small copy, which
	// the overview of several levels draws (ADR 0323 §7).
	floorplanSmallSide = 1100
	// A light may have this much more alpha than the night picture, on at most
	// one pixel in floorplanSolidShare.
	floorplanAlphaSlack = 64
	floorplanSolidShare = 1000
)

// floorplanPictureMu lets one upload decode at a time: a 4096 pixel square is
// 64 MiB or more once decoded.
var floorplanPictureMu sync.Mutex

// floorplanSmallName can't collide with a picture: their names don't start
// with a dot.
func floorplanSmallName(picture string) string { return ".small-" + picture + ".png" }

// drawFloorplanSmallPictures decodes every picture of the unpacked plan in dir,
// writes its small copy, and checks each light against the night picture.
func drawFloorplanSmallPictures(dir string, m floorplanManifest) error {
	floorplanPictureMu.Lock()
	defer floorplanPictureMu.Unlock()

	w, h := m.Size[0], m.Size[1]
	sw, sh := floorplanSmallSize(w, h)
	nightAlpha := make([]uint8, w*h)
	// The night picture goes first, for the lights to be checked against.
	others := slices.DeleteFunc(m.pictures(), func(name string) bool { return name == m.Night })
	for _, name := range append([]string{m.Night}, others...) {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return errFloorplanStore{err}
		}
		img, format, err := image.Decode(bytes.NewReader(raw))
		if err != nil {
			return fmt.Errorf("%q can't be read as a picture: %v", name, err)
		}
		isLight := slices.ContainsFunc(m.Lights, func(l floorplanLight) bool { return l.Image == name })
		rows := floorplanRows(img, format)
		solid := 0
		small := shrinkFloorplanPicture(w, h, sw, sh, func(y int) []byte {
			row, night := rows(y), nightAlpha[y*w:(y+1)*w]
			switch {
			case name == m.Night:
				for x := range night {
					night[x] = row[4*x+3]
				}
			case isLight:
				for x := range night {
					if int(row[4*x+3])-int(night[x]) > floorplanAlphaSlack {
						solid++
					}
				}
			}
			return row
		})
		// Lights are added to the night picture, so a solid part of one over a
		// clear part of it draws a black rectangle.
		if solid*floorplanSolidShare > w*h {
			return fmt.Errorf("%q is solid where the night picture is transparent. Save it with the same transparent background.", name)
		}
		var out bytes.Buffer
		if err := png.Encode(&out, small); err != nil {
			return errFloorplanStore{err}
		}
		if err := os.WriteFile(filepath.Join(dir, floorplanSmallName(name)), out.Bytes(), 0o644); err != nil {
			return errFloorplanStore{err}
		}
	}
	return nil
}

func floorplanSmallSize(w, h int) (int, int) {
	long := max(w, h)
	if long <= floorplanSmallSide {
		return w, h
	}
	scale := func(side int) int { return max(1, (side*floorplanSmallSide+long/2)/long) }
	return scale(w), scale(h)
}

// floorplanRows reads a decoded picture a row at a time, as NRGBA bytes. A row
// is good until the next is asked for.
func floorplanRows(img image.Image, format string) func(y int) []byte {
	b := img.Bounds()
	buf := image.NewNRGBA(image.Rect(0, 0, b.Dx(), 1))
	// WebP keeps colour in video range (16 to 235), JPEG in the full range.
	videoRange := format == "webp"
	return func(y int) []byte {
		switch m := img.(type) {
		case *image.NRGBA:
			return m.Pix[y*m.Stride:][:4*b.Dx()]
		case *image.RGBA:
			// The decoders give RGBA only for solid pictures, where it holds
			// the same bytes as NRGBA.
			return m.Pix[y*m.Stride:][:4*b.Dx()]
		case *image.YCbCr:
			ycbcrRow(buf.Pix, m, y, videoRange)
		case *image.NYCbCrA:
			ycbcrRow(buf.Pix, &m.YCbCr, y, videoRange)
			for x := range b.Dx() {
				buf.Pix[4*x+3] = m.A[m.AOffset(x, y)]
			}
		default:
			draw.Draw(buf, buf.Rect, img, image.Pt(b.Min.X, b.Min.Y+y), draw.Src)
		}
		return buf.Pix
	}
}

// ycbcrRow writes row y as solid NRGBA. image/color knows only the full range.
func ycbcrRow(dst []byte, m *image.YCbCr, y int, videoRange bool) {
	clamp := func(v int) uint8 { return uint8(min(max(v>>8, 0), 255)) }
	for x := range m.Rect.Dx() {
		yy, c := m.Y[m.YOffset(x, y)], m.COffset(x, y)
		var r, g, b uint8
		if videoRange {
			l, u, v := 298*(int(yy)-16)+128, int(m.Cb[c])-128, int(m.Cr[c])-128
			r, g, b = clamp(l+409*v), clamp(l-100*u-208*v), clamp(l+516*u)
		} else {
			r, g, b = color.YCbCrToRGB(yy, m.Cb[c], m.Cr[c])
		}
		dst[4*x], dst[4*x+1], dst[4*x+2], dst[4*x+3] = r, g, b, 255
	}
}

// shrinkFloorplanPicture averages a w by h picture down to sw by sh, asking row
// for each source row once, in order. Colour is weighted by alpha, so what is
// stored under clear pixels doesn't show, and alpha depends on alpha alone.
//
// Across, in units of 1/sw of a source pixel, a source pixel is sw wide and a
// small one w, so every share is a whole number. Down likewise. A small pixel
// is then w*h units.
func shrinkFloorplanPicture(w, h, sw, sh int, row func(y int) []byte) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, sw, sh))
	// One source row shrunk across, and the small row being filled. Each is
	// colour times alpha, then alpha.
	across := make([][4]uint64, sw+1)
	sums := make([][4]uint64, sw)
	dy := 0
	for y := range h {
		src := row(y)
		clear(across)
		for x := range w {
			p := src[4*x : 4*x+4]
			a := uint64(p[3])
			if a == 0 { // most of a light's picture
				continue
			}
			dx := x * sw / w
			first := uint64(min(sw, (dx+1)*w-x*sw))
			for k, v := range [4]uint64{a * uint64(p[0]), a * uint64(p[1]), a * uint64(p[2]), a} {
				across[dx][k] += v * first
				across[dx+1][k] += v * (uint64(sw) - first)
			}
		}
		first := uint64(min(sh, (dy+1)*h-y*sh))
		for i := range sums {
			for k := range sums[i] {
				sums[i][k] += across[i][k] * first
			}
		}
		if (y+1)*sh < (dy+1)*h {
			continue
		}
		total := uint64(w) * uint64(h)
		for i, s := range sums {
			p := out.Pix[dy*out.Stride+4*i:][:4]
			p[3] = uint8((s[3] + total/2) / total)
			if s[3] > 0 {
				for k := range 3 {
					p[k] = uint8((s[k] + s[3]/2) / s[3])
				}
			}
		}
		dy++
		// The rest of this source row starts the next small row.
		for i := range sums {
			for k := range sums[i] {
				sums[i][k] = across[i][k] * (uint64(sh) - first)
			}
		}
	}
	return out
}
