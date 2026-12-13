package pdf

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"sort"
)

// Local addition for Helmcentral (see README.md, Patch 3): the library keeps
// its simple-font code tables and glyph-name table unexported, and
// backend/documents_pdf_fonts.go needs them to decode single-byte fonts code
// by code.

// SimpleEncodingTable returns the 256-entry code-to-rune table for one of the
// named simple-font encodings: "WinAnsiEncoding", "MacRomanEncoding" or
// "PDFDocEncoding". Codes the encoding leaves undefined hold U+FFFD.
func SimpleEncodingTable(name string) (table [256]rune, ok bool) {
	switch name {
	case "WinAnsiEncoding":
		return winAnsiEncoding, true
	case "MacRomanEncoding":
		return macRomanEncoding, true
	case "PDFDocEncoding":
		return pdfDocEncoding, true
	}
	return table, false
}

// RawKeyDigest returns a SHA-256 (hex) of the entry under key in the
// dictionary v, as the file holds it: a reference stays "N G R" and is not
// followed, so it costs nothing however large the object is. Every kind, name
// and string is length-prefixed, so two entries that print alike but differ
// ("/a#20/b" against "/a /b") get different digests. A missing entry has a
// digest of its own. ok is false for an entry nested deeper than 64 levels.
func (v Value) RawKeyDigest(key string) (digest string, ok bool) {
	var x interface{}
	switch d := v.data.(type) {
	case dict:
		x = d[name(key)]
	case stream:
		x = d.hdr[name(key)]
	}
	h := sha256.New()
	if !writeRaw(h, x, 0) {
		return "", false
	}
	return hex.EncodeToString(h.Sum(nil)), true
}

func writeRaw(w io.Writer, x interface{}, depth int) bool {
	if depth > 64 {
		return false
	}
	switch x := x.(type) {
	case nil:
		fmt.Fprint(w, "n;")
	case bool:
		fmt.Fprintf(w, "b%v;", x)
	case int64:
		fmt.Fprintf(w, "i%d;", x)
	case float64:
		fmt.Fprintf(w, "f%v;", x)
	case string:
		fmt.Fprintf(w, "s%d:%s", len(x), x)
	case name:
		fmt.Fprintf(w, "N%d:%s", len(x), string(x))
	case objptr:
		fmt.Fprintf(w, "R%d.%d;", x.id, x.gen)
	case array:
		fmt.Fprintf(w, "[%d:", len(x))
		for _, e := range x {
			if !writeRaw(w, e, depth+1) {
				return false
			}
		}
		fmt.Fprint(w, "]")
	case dict:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, string(k))
		}
		sort.Strings(keys)
		fmt.Fprintf(w, "<%d:", len(keys))
		for _, k := range keys {
			fmt.Fprintf(w, "%d:%s", len(k), k)
			if !writeRaw(w, x[name(k)], depth+1) {
				return false
			}
		}
		fmt.Fprint(w, ">")
	default:
		return false
	}
	return true
}

// GlyphNameRune returns the rune for a glyph name in the library's name
// table (the one dictEncoder uses for /Differences). ok is false for a name
// the table does not hold, such as a subset font's "g65".
func GlyphNameRune(glyph string) (r rune, ok bool) {
	r, ok = nameToRune[glyph]
	if !ok || r == 0 {
		return 0, false
	}
	return r, true
}
