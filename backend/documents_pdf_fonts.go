package main

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/ledongthuc/pdf"
)

// Font decoding for extractPDF (ADR 0106). The vendored library's own
// encoders cannot say which codes they failed to map, and its CMap reader
// loops a number taken from the file, so fonts are decoded here, code by code.
//
// Limits: a font's decompressed /ToUnicode is read through a cap before it is
// parsed, and the parser never takes a count from the file at its word. What is
// held in memory is bounded by decoderStore, so the document cap is on work: the
// decompressed bytes read in all, a font read again included. 256 MB covers a
// 2,000-page manual merged from many PDFs (10,000 subset fonts of about 1.5 KB).
const (
	maxToUnicodeStreamBytes      = 2 << 20   // one decompressed ToUnicode stream
	maxToUnicodeDocBytes         = 256 << 20 // all of them read for one document
	maxToUnicodeEntries          = 1 << 18   // bfchar and bfrange entries in one map
	maxToUnicodeReplacementBytes = 512
	maxPDFTreeDepth              = 64 // page-tree levels and /Parent hops
	maxSavedFonts                = 256
)

// codeText is one code's text, already clean: control characters other than
// tab and line breaks are dropped. bad is set when the code was unmapped, the
// text holds U+FFFD, or a control character was dropped.
type codeText struct {
	s   string
	bad bool
}

func isDroppedControl(r rune) bool {
	return unicode.IsControl(r) && r != '\t' && r != '\n' && r != '\r'
}

// isBadRune is U+FFFD or a private-use character, which no producer gives a
// meaning a reader can know: a ToUnicode to U+F031 or an "oneoldstyle" mapped to
// U+F731 reads as a digit on the page and as nothing in the text. U+F0A0 to
// U+F0FF (symbol-font bullets and ticks, common in Word) are let through.
func isBadRune(r rune) bool {
	return r == '�' || (unicode.Is(unicode.Co, r) && (r < 0xF0A0 || r > 0xF0FF))
}

func cleanText(s string) codeText {
	bad, dirty := false, false
	for _, r := range s {
		if isBadRune(r) {
			bad = true
		} else if isDroppedControl(r) {
			dirty = true
		}
	}
	if !dirty {
		return codeText{s, bad}
	}
	var b strings.Builder
	for _, r := range s {
		if !isDroppedControl(r) {
			b.WriteRune(r)
		}
	}
	return codeText{b.String(), true}
}

func runeText(r rune, mapped bool) codeText {
	if !mapped {
		return codeText{"�", true}
	}
	return cleanText(string(r))
}

// The simple-font tables, built once. A decoder reads them and only a
// /Differences encoding copies one.
var (
	winAnsiTable  = newSimpleTable("WinAnsiEncoding")
	macRomanTable = newSimpleTable("MacRomanEncoding")
	pdfDocTable   = newSimpleTable("PDFDocEncoding")
)

func newSimpleTable(name string) *[256]codeText {
	runes, _ := pdf.SimpleEncodingTable(name) // only ever called with the three names above
	var t [256]codeText
	for i, r := range runes {
		t[i] = runeText(r, r != '�')
	}
	return &t
}

// maxDifferencesLen bounds one /Differences array (a real one holds at most
// 256 names and a few code numbers); a longer one is not read.
const maxDifferencesLen = 4096

// simpleEnc is a simple font's /Encoding, decoded once.
type simpleEnc struct {
	table *[256]codeText
	// guess is table with every code the Encoding does not set marked bad. It
	// is set when the base is a guess: no Encoding, or a dictionary without a
	// usable /BaseEncoding. A subset font without a /ToUnicode reads through it,
	// because its own built-in encoding, which is not read, decides those codes.
	guess *[256]codeText
	// unmapped: every code counts bad, for an Encoding that cannot be read.
	unmapped bool
	// set: the codes a /Differences array names. A symbol font reads only these.
	set [256]bool
	// selfNamed: the codes whose /Differences name is unknown but says its own
	// number ("a48" at 48, also "g48" and "c48"), the way pdfTeX and dvips name
	// bitmap glyphs. Only a Type3 font reads them as decoded, through base, the
	// table before /Differences; elsewhere they are bad like any unknown name.
	selfNamed [256]bool
	base      *[256]codeText
}

var pdfDocGuessTable = markAllBad(pdfDocTable)

func markAllBad(t *[256]codeText) *[256]codeText {
	g := *t
	for i := range g {
		g[i].bad = true
	}
	return &g
}

// simpleEncoding reads a simple font's /Encoding.
func simpleEncoding(enc pdf.Value) simpleEnc {
	switch enc.Kind() {
	case pdf.Null:
		return simpleEnc{table: pdfDocTable, guess: pdfDocGuessTable}
	case pdf.Name:
		switch enc.Name() {
		case "WinAnsiEncoding":
			return simpleEnc{table: winAnsiTable}
		case "MacRomanEncoding":
			return simpleEnc{table: macRomanTable}
		case "StandardEncoding":
			return simpleEnc{table: pdfDocTable}
		}
	case pdf.Dict:
		base, usable := pdfDocTable, true
		switch enc.Key("BaseEncoding").Name() {
		case "WinAnsiEncoding":
			base = winAnsiTable
		case "MacRomanEncoding":
			base = macRomanTable
		case "StandardEncoding":
		default:
			usable = false
		}
		diff := enc.Key("Differences")
		if diff.Len() > maxDifferencesLen {
			break
		}
		t := *base
		var set, selfNamed [256]bool
		code := 0
		for i := 0; i < diff.Len(); i++ {
			switch x := diff.Index(i); x.Kind() {
			case pdf.Integer:
				code = int(x.Int64())
			case pdf.Name:
				if code >= 0 && code < 256 {
					set[code] = true
					if g, ok := glyphText(x.Name()); ok {
						t[code] = g
					} else { // an unknown name: the code's own text, which may be wrong
						t[code] = codeText{base[code].s, true}
						selfNamed[code] = namesItsCode(x.Name(), code)
					}
				}
				code++
			}
		}
		e := simpleEnc{table: &t, set: set, selfNamed: selfNamed, base: base}
		if !usable {
			g := t
			for i := range g {
				g[i].bad = g[i].bad || !set[i]
			}
			e.guess = &g
		}
		return e
	}
	return simpleEnc{table: pdfDocTable, unmapped: true}
}

// glyphText reads a glyph name by the Adobe Glyph List rules: drop a suffix
// from the first dot ("two.tnum"), split at underscores ("f_i"), and read
// each part from the library's table, "uniXXXX" (groups of four, repeated) or
// "uXXXX" to "uXXXXXX". ok is false for a name it cannot read. Old-style digit
// names are digits; the library maps them to private-use characters.
func glyphText(glyph string) (codeText, bool) {
	if i := strings.IndexByte(glyph, '.'); i > 0 {
		glyph = glyph[:i]
	}
	var b strings.Builder
	for _, part := range strings.Split(glyph, "_") {
		s, ok := glyphPart(part)
		if !ok {
			return codeText{}, false
		}
		b.WriteString(s)
	}
	return cleanText(b.String()), true
}

// namesItsCode reports whether a glyph name is "a", "c" or "g" and the decimal
// number of its own code: the convention of pdfTeX and dvips for bitmap glyphs.
func namesItsCode(name string, code int) bool {
	return len(name) > 1 && strings.IndexByte("acg", name[0]) >= 0 && name[1:] == strconv.Itoa(code)
}

var oldstyleDigits = map[string]string{
	"zerooldstyle": "0", "oneoldstyle": "1", "twooldstyle": "2", "threeoldstyle": "3",
	"fouroldstyle": "4", "fiveoldstyle": "5", "sixoldstyle": "6", "sevenoldstyle": "7",
	"eightoldstyle": "8", "nineoldstyle": "9",
}

func glyphPart(p string) (string, bool) {
	if d, ok := oldstyleDigits[p]; ok {
		return d, true
	}
	if r, ok := pdf.GlyphNameRune(p); ok {
		return string(r), true
	}
	if hex, ok := strings.CutPrefix(p, "uni"); ok && len(hex) > 0 && len(hex)%4 == 0 {
		var b strings.Builder
		for i := 0; i < len(hex); i += 4 {
			r, ok := upperHexRune(hex[i : i+4])
			if !ok || (r >= 0xD800 && r <= 0xDFFF) {
				return "", false
			}
			b.WriteRune(r)
		}
		return b.String(), true
	}
	if hex, ok := strings.CutPrefix(p, "u"); ok && len(hex) >= 4 && len(hex) <= 6 {
		if r, ok := upperHexRune(hex); ok && r <= 0x10FFFF && (r < 0xD800 || r > 0xDFFF) {
			return string(r), true
		}
	}
	return "", false
}

// upperHexRune reads uppercase hex digits only, as the glyph-list rules say.
func upperHexRune(s string) (rune, bool) {
	var r rune
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9':
			r = r<<4 | rune(c-'0')
		case c >= 'A' && c <= 'F':
			r = r<<4 | rune(c-'A'+10)
		default:
			return 0, false
		}
	}
	return r, true
}

// pdfFontDecoder turns the bytes of a shown string into text, one code at a
// time, and says whether each code is bad.
type pdfFontDecoder struct {
	composite   bool
	undecodable bool // no text at all; every string reports bad

	tu *toUnicodeMap // usable /ToUnicode, or nil

	table         *[256]codeText // simple fonts: the Encoding
	tableUnmapped bool           // every code read from table counts bad
}

var (
	pdfUndecodableFont = &pdfFontDecoder{undecodable: true}
	pdfPlainFont       = &pdfFontDecoder{table: pdfDocTable}
	// pdfMissingFont reads a font the page names but does not define.
	pdfMissingFont = &pdfFontDecoder{table: pdfDocTable, tableUnmapped: true}
)

// decode calls emit once per code in raw with its clean text and whether it
// is bad. The text of an unmapped code is U+FFFD, or empty for an undecodable
// font.
func (d *pdfFontDecoder) decode(raw string, emit func(text string, bad bool)) {
	switch {
	case d.undecodable:
		if raw != "" {
			emit("", true)
		}
	case d.composite:
		for i := 0; i < len(raw); {
			n, code := d.tu.codeLen(raw[i:])
			if n == 0 {
				emit("�", true)
				i++
				continue
			}
			i += n
			if t, ok := d.tu.lookup(n, code); ok {
				emit(t.s, t.bad)
			} else {
				emit("�", true)
			}
		}
	default:
		for i := 0; i < len(raw); i++ {
			b := raw[i]
			if d.tu != nil {
				if t, ok := d.tu.lookupByte(b); ok {
					emit(t.s, t.bad)
					continue
				}
				// Not in the map: the Encoding's text, bad unless it is a space.
				t := d.table[b]
				emit(t.s, t.bad || b != ' ')
				continue
			}
			t := d.table[b]
			emit(t.s, t.bad || d.tableUnmapped)
		}
	}
}

// fontStack saves the font at q and restores it at Q. Past maxSavedFonts a q
// is counted, not saved, so a Q still pairs with its q.
type fontStack struct {
	saved    []*pdfFontDecoder
	overflow int
}

func (s *fontStack) push(d *pdfFontDecoder) {
	if len(s.saved) < maxSavedFonts {
		s.saved = append(s.saved, d)
	} else {
		s.overflow++
	}
}

// pop returns the font the matching q saved, or cur when there is none.
func (s *fontStack) pop(cur *pdfFontDecoder) *pdfFontDecoder {
	if s.overflow > 0 {
		s.overflow--
	} else if n := len(s.saved); n > 0 {
		cur, s.saved = s.saved[n-1], s.saved[:n-1]
	}
	return cur
}

// decoderStore holds decoders by key within two bounds: how many it holds, and
// how many ToUnicode entries they hold in all. Past either, the oldest go first
// (the newest always stays), and one that comes back is built again. So what is
// held in memory is bounded however long the document is.
type decoderStore struct {
	m     map[string]*pdfFontDecoder
	order []string // oldest first; each key once
	held  int      // ToUnicode entries held
}

// maxCachedFonts bounds the decoders one store holds, and the encodings the cache
// holds. maxHeldToUnicodeEntries (a variable, so a test can lower it) bounds the
// ToUnicode entries a store holds, at roughly 50 MB.
const maxCachedFonts = 4096

var maxHeldToUnicodeEntries = 1 << 19

func newDecoderStore() *decoderStore {
	return &decoderStore{m: make(map[string]*pdfFontDecoder)}
}

func (d *pdfFontDecoder) heldEntries() int {
	if d == nil || d.tu == nil {
		return 0
	}
	return d.tu.entries
}

func (s *decoderStore) get(key string) (*pdfFontDecoder, bool) {
	d, ok := s.m[key]
	return d, ok
}

func (s *decoderStore) put(key string, d *pdfFontDecoder) {
	if old, ok := s.m[key]; ok {
		s.held -= old.heldEntries()
	} else {
		s.order = append(s.order, key)
	}
	s.m[key] = d
	s.held += d.heldEntries()
	for len(s.order) > 1 && (len(s.m) > maxCachedFonts || s.held > maxHeldToUnicodeEntries) {
		oldest := s.order[0]
		s.order = s.order[1:]
		s.held -= s.m[oldest].heldEntries()
		delete(s.m, oldest)
	}
}

// pdfFontCache holds the decoders of one document, keyed by what makes two
// fonts decode alike, plus how much ToUnicode data has been read so far.
type pdfFontCache struct {
	fonts          *decoderStore
	encodings      map[string]simpleEnc // by the digest of the raw /Encoding entry
	toUnicodeBytes int64                // decompressed, counting a font read again
}

func newPDFFontCache() *pdfFontCache {
	return &pdfFontCache{fonts: newDecoderStore(), encodings: make(map[string]simpleEnc)}
}

// pdfPageFonts is one page's font resources. Font names repeat across pages
// with different fonts, so they are resolved per page.
type pdfPageFonts struct {
	cache *pdfFontCache
	fonts pdf.Value
	memo  *decoderStore // by font name, bounded like the cache
	// fontsDamaged: the resources or their /Font could not be read, so no font
	// can be told and every one reads as undecodable.
	fontsDamaged bool
	// gsFont: the page's /ExtGState names whose state sets a /Font.
	extGState pdf.Value
	gsMemo    map[string]bool
	// gsDamaged: the resources or their /ExtGState could not be read, so every
	// gs operator flags the page.
	gsDamaged bool
}

// guard runs f and reports whether it returned without a panic. The library
// panics on a damaged object whenever a lookup reaches it.
func guard(f func()) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	f()
	return true
}

// gsSetsFont reports whether the graphics state a gs operator names holds a
// /Font. The font is not followed, so the page cannot be trusted. A state that
// cannot be read cannot be trusted either.
func (p pdfPageFonts) gsSetsFont(name string) bool {
	if b, ok := p.gsMemo[name]; ok {
		return b
	}
	b := true
	if !p.gsDamaged {
		guard(func() { b = slices.Contains(p.extGState.Key(name).Keys(), "Font") })
	}
	p.gsMemo[name] = b
	return b
}

// forPage reads the page's font resources, inherited from its parent page
// nodes up to maxPDFTreeDepth hops (the library's own walk never ends on a
// cyclic /Parent). A lookup that panics on a damaged object marks what it
// needed as damaged, and the page keeps its text.
func (c *pdfFontCache) forPage(page pdf.Page) pdfPageFonts {
	p := pdfPageFonts{cache: c, memo: newDecoderStore(), gsMemo: make(map[string]bool)}
	var res pdf.Value
	if !guard(func() {
		v := page.V
		for hop := 0; hop <= maxPDFTreeDepth && !v.IsNull(); hop++ {
			if r := v.Key("Resources"); !r.IsNull() {
				res = r
				break
			}
			v = v.Key("Parent")
		}
	}) {
		p.fontsDamaged, p.gsDamaged = true, true
		return p
	}
	p.fontsDamaged = !guard(func() { p.fonts = res.Key("Font") })
	p.gsDamaged = !guard(func() { p.extGState = res.Key("ExtGState") })
	return p
}

// lookup returns the decoder for a font name on this page, or nil when the
// page defines no such font.
func (p pdfPageFonts) lookup(name string) *pdfFontDecoder {
	if p.fontsDamaged {
		return pdfUndecodableFont
	}
	if d, ok := p.memo.get(name); ok {
		return d
	}
	d := p.cache.resolve(p.fonts, name)
	p.memo.put(name, d)
	return d
}

func (c *pdfFontCache) resolve(fonts pdf.Value, name string) (d *pdfFontDecoder) {
	key := ""
	defer func() {
		if r := recover(); r != nil {
			d = pdfUndecodableFont
			if key != "" {
				c.fonts.put(key, d)
			}
		}
	}()
	fv := fonts.Key(name)
	if fv.Kind() != pdf.Dict {
		return nil
	}
	// The key is everything build reads, from the entries as the file holds
	// them: a reference is not followed, so a big shared /Encoding is not
	// parsed again for every font. A direct dictionary is digested whole, so two
	// fonts share a decoder only when they hold the same bytes or objects.
	encKey, ok1 := fv.RawKeyDigest("Encoding")
	tuKey, ok2 := fv.RawKeyDigest("ToUnicode")
	if !ok1 || !ok2 { // nested too deep to digest
		return pdfUndecodableFont
	}
	key = strings.Join([]string{fv.Key("Subtype").Name(), fv.Key("BaseFont").Name(), encKey, tuKey}, "\x00")
	if d, ok := c.fonts.get(key); ok {
		return d
	}
	d = c.build(fv, encKey)
	c.fonts.put(key, d)
	return d
}

// encoding reads a simple font's /Encoding once per distinct raw entry.
func (c *pdfFontCache) encoding(fv pdf.Value, key string) simpleEnc {
	if e, ok := c.encodings[key]; ok {
		return e
	}
	e := simpleEncoding(fv.Key("Encoding"))
	if len(c.encodings) < maxCachedFonts {
		c.encodings[key] = e
	}
	return e
}

func (c *pdfFontCache) build(fv pdf.Value, encKey string) *pdfFontDecoder {
	var tu *toUnicodeMap
	broken := false
	if v := fv.Key("ToUnicode"); v.Kind() == pdf.Stream {
		m, err := c.parseToUnicode(v)
		switch {
		case err != nil:
			broken = true
		case m.entries > 0:
			tu = m
		}
	}
	if fv.Key("Subtype").Name() == "Type0" {
		if tu == nil { // no map, or one that failed to parse
			return pdfUndecodableFont
		}
		if !tu.hasSpace && tu.fixed == 0 { // no codespace, and codes of several lengths
			return pdfUndecodableFont
		}
		return &pdfFontDecoder{composite: true, tu: tu}
	}
	// A subset font with no ToUnicode reads its codes through a guessed base
	// encoding plausibly and may be wrong.
	enc := c.encoding(fv, encKey)
	table := enc.table
	baseFont := fv.Key("BaseFont").Name()
	switch {
	case tu == nil && fv.Key("Subtype").Name() == "Type3" && enc.base != nil:
		// pdfTeX and dvips name a bitmap glyph after its code, so a Type3 font
		// reads the names that say their own code as the code's text.
		g := *enc.table
		for i := range g {
			if enc.selfNamed[i] {
				g[i] = enc.base[i]
			}
		}
		table = &g
	case tu == nil && isSymbolFont(baseFont):
		// The font's own built-in encoding decides what a code draws, and a tick
		// mark is the code of "4": only the codes /Differences names are read.
		g := *enc.table
		for i := range g {
			g[i].bad = g[i].bad || !enc.set[i]
		}
		table = &g
	case tu == nil && enc.guess != nil && hasSubsetTag(baseFont):
		table = enc.guess
	}
	return &pdfFontDecoder{tu: tu, table: table, tableUnmapped: broken || enc.unmapped}
}

// symbolFontNames are the parts of a base font name that mark a font drawing
// symbols from letter and digit codes: ZapfDingbats (also "ITC ZapfDingbats"),
// Symbol, SymbolMT, OpenSymbol, StandardSymL, Wingdings and Webdings.
var symbolFontNames = []string{"dingbats", "symbol", "standardsym", "wingdings", "webdings"}

// isSymbolFont reports whether a base font name, with or without a subset tag,
// is one of those. TeX's math fonts (CMSY, CMMI) are not covered.
func isSymbolFont(baseFont string) bool {
	if hasSubsetTag(baseFont) {
		baseFont = baseFont[7:]
	}
	baseFont = strings.ToLower(baseFont)
	for _, n := range symbolFontNames {
		if strings.Contains(baseFont, n) {
			return true
		}
	}
	return false
}

func hasSubsetTag(baseFont string) bool {
	if len(baseFont) < 8 || baseFont[6] != '+' {
		return false
	}
	for i := 0; i < 6; i++ {
		if baseFont[i] < 'A' || baseFont[i] > 'Z' {
			return false
		}
	}
	return true
}

// ── ToUnicode ─────────────────────────────────────────────────────────────

type codeSpan struct{ lo, hi uint32 }

// unicodeRange maps a code to the base text with its last rune moved up by the
// code's offset. The prefix is already clean.
type unicodeRange struct {
	lo, hi uint32
	prefix string
	bad    bool // the prefix was bad
	last   rune
}

// toUnicodeMap is a parsed /ToUnicode CMap. Single codes (an array form
// included) sit in a map and ranges are sorted for binary search, both per
// code length (1 to 4 bytes).
type toUnicodeMap struct {
	space    [5][]codeSpan
	hasSpace bool
	chars    map[uint64]codeText
	ranges   [5][]unicodeRange
	entries  int
	limit    int // entries this map may hold
	// srcLens: the lengths of the codes the map lists, and fixed the length of
	// them all when there is only one (0 when they differ). Read when no
	// codespace is usable.
	srcLens [5]bool
	fixed   int
}

func charKey(n int, code uint32) uint64 { return uint64(n)<<32 | uint64(code) }

func (m *toUnicodeMap) lookup(n int, code uint32) (codeText, bool) {
	if t, ok := m.chars[charKey(n, code)]; ok {
		return t, true
	}
	rs := m.ranges[n]
	i := sort.Search(len(rs), func(i int) bool { return rs[i].lo > code }) - 1
	if i < 0 || code > rs[i].hi {
		return codeText{}, false
	}
	r := rs[i]
	t := cleanText(string(r.last + rune(code-r.lo)))
	return codeText{r.prefix + t.s, r.bad || t.bad}, true
}

// lookupByte reads the code of a one-byte font. Some producers write <0041>
// for it, so a two-byte code is tried second.
func (m *toUnicodeMap) lookupByte(b byte) (codeText, bool) {
	if t, ok := m.lookup(1, uint32(b)); ok {
		return t, true
	}
	return m.lookup(2, uint32(b))
}

// codeLen finds the length of the code at the start of raw from the CMap's
// codespace ranges. With no usable codespace it takes the one length the map's
// own codes have (m.fixed). n is 0 when nothing matches.
func (m *toUnicodeMap) codeLen(raw string) (n int, code uint32) {
	if !m.hasSpace {
		fixed := m.fixed
		if fixed == 0 || len(raw) < fixed {
			return 0, 0
		}
		for i := 0; i < fixed; i++ {
			code = code<<8 | uint32(raw[i])
		}
		return fixed, code
	}
	for n = 1; n <= 4 && n <= len(raw); n++ {
		code = code<<8 | uint32(raw[n-1])
		for _, s := range m.space[n] {
			if s.lo <= code && code <= s.hi {
				return n, code
			}
		}
	}
	return 0, 0
}

// parseToUnicode reads the stream through the per-stream and per-document
// caps, then parses it. The document's byte count includes a font read again
// after it was dropped. The library panics on a stream it cannot open (an unsupported filter, damaged
// Flate data); that is an error here, so a simple font keeps its Encoding's text.
func (c *pdfFontCache) parseToUnicode(v pdf.Value) (m *toUnicodeMap, err error) {
	defer func() {
		if r := recover(); r != nil {
			m, err = nil, fmt.Errorf("read ToUnicode: %v", r)
		}
	}()
	room := int64(maxToUnicodeDocBytes) - c.toUnicodeBytes
	if room <= 0 {
		return nil, errors.New("ToUnicode data over the document cap")
	}
	limit := int64(maxToUnicodeStreamBytes)
	if room < limit {
		limit = room
	}
	rd := v.Reader()
	defer rd.Close()
	data, err := io.ReadAll(io.LimitReader(rd, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read ToUnicode: %w", err)
	}
	c.toUnicodeBytes += int64(len(data))
	if int64(len(data)) > limit {
		return nil, errors.New("ToUnicode over its size cap")
	}
	return parseToUnicodeBytes(data, maxToUnicodeEntries)
}

// parseToUnicodeBytes reads a CMap, which may hold at most limit entries.
// It skips entries it cannot read; a codespace over 4 bytes, ranges that
// overlap or too many entries fail the whole map. The map is returned on
// failure too, for its entry count.
func parseToUnicodeBytes(data []byte, limit int) (*toUnicodeMap, error) {
	m := &toUnicodeMap{chars: make(map[uint64]codeText), limit: limit}
	r := &cmapReader{data: data}
	for {
		tok, ok := r.next()
		if !ok {
			break
		}
		var err error
		switch tok.word {
		case "begincodespacerange":
			err = r.codespace(m)
		case "beginbfchar":
			err = r.bfchar(m)
		case "beginbfrange":
			err = r.bfrange(m)
		}
		if err != nil {
			return m, err
		}
	}
	for n := 1; n <= 4; n++ {
		rs := m.ranges[n]
		sort.SliceStable(rs, func(i, j int) bool { return rs[i].lo < rs[j].lo })
		for i := 1; i < len(rs); i++ {
			if rs[i].lo <= rs[i-1].hi {
				return m, errors.New("ToUnicode has overlapping ranges")
			}
		}
	}
	m.finish()
	return m, nil
}

// add counts one entry, whose source code is n bytes, against the map's cap.
func (m *toUnicodeMap) add(n int) error {
	if m.entries++; m.entries > m.limit {
		return errors.New("ToUnicode has too many entries")
	}
	m.srcLens[n] = true
	return nil
}

// finish settles fixed once every entry is read.
func (m *toUnicodeMap) finish() {
	for n := 1; n <= 4; n++ {
		if m.srcLens[n] {
			if m.fixed != 0 {
				m.fixed = 0
				return
			}
			m.fixed = n
		}
	}
}

// Each section reader runs to its end word (or the next begin word, or the end
// of the data) and keeps no state outside its own loop.

// maxCodespaceRanges bounds the codespace ranges of one map: codeLen tries
// every one for every code shown.
const maxCodespaceRanges = 256

// slot reads one element of an entry. Whatever it is takes its place, so an
// element that is not hex skips its entry and never shifts the ones after it.
// An array is one slot, read through its closing bracket.
func (r *cmapReader) slot() (cmapToken, bool) {
	tok, ok := r.item()
	if !ok || tok.kind != '[' {
		return tok, ok
	}
	for depth := 1; depth > 0; {
		t, ok := r.item()
		if !ok {
			return cmapToken{kind: 'a'}, false
		}
		switch t.kind {
		case '[':
			depth++
		case ']':
			depth--
		}
	}
	return cmapToken{kind: 'a'}, true
}

// codespace reads the ranges that say how long a code is. An entry that is not
// two hex codes of one length (a known producer mistake is <00> <FFFF>) is
// skipped, and codeLen reads the codes of what is left; a code over 4 bytes
// fails the map.
func (r *cmapReader) codespace(m *toUnicodeMap) error {
	count := 0
	for {
		lo, ok := r.slot()
		if !ok {
			return nil
		}
		hi, ok := r.slot()
		if !ok {
			return nil
		}
		n := len(lo.hex)
		if lo.kind == 'h' && n > 4 {
			return errors.New("codespace over 4 bytes")
		}
		if lo.kind != 'h' || hi.kind != 'h' || n == 0 || n != len(hi.hex) {
			continue
		}
		if count++; count > maxCodespaceRanges {
			return errors.New("ToUnicode has too many codespace ranges")
		}
		m.space[n] = append(m.space[n], codeSpan{hexCode(lo.hex), hexCode(hi.hex)})
		m.hasSpace = true
	}
}

func (r *cmapReader) bfchar(m *toUnicodeMap) error {
	for {
		src, ok := r.slot()
		if !ok {
			return nil
		}
		dst, ok := r.slot()
		if !ok {
			return nil
		}
		if src.kind != 'h' || dst.kind != 'h' || len(src.hex) == 0 || len(src.hex) > 4 {
			continue
		}
		s, ok := utf16Text(dst.hex)
		if !ok {
			continue
		}
		if err := m.add(len(src.hex)); err != nil {
			return err
		}
		m.chars[charKey(len(src.hex), hexCode(src.hex))] = cleanText(s)
	}
}

func (r *cmapReader) bfrange(m *toUnicodeMap) error {
	for {
		lo, ok := r.slot()
		if !ok {
			return nil
		}
		hi, ok := r.slot()
		if !ok {
			return nil
		}
		dst, ok := r.item() // an array is read as its elements
		if !ok {
			return nil
		}
		switch {
		case dst.kind == '[':
			if err := r.bfrangeArray(m, lo, hi); err != nil {
				return err
			}
		case lo.kind == 'h' && hi.kind == 'h' && dst.kind == 'h':
			if err := m.addRange(lo.hex, hi.hex, dst.hex); err != nil {
				return err
			}
		}
	}
}

// bfrangeArray reads the [ ... ] form, one text per code, as single-code
// entries. Every element takes its code, whether or not it can be read, and
// it reads on to the ] even when the range is bad.
func (r *cmapReader) bfrangeArray(m *toUnicodeMap, lo, hi cmapToken) error {
	var l, h uint32
	valid := false
	if lo.kind == 'h' && hi.kind == 'h' {
		l, h, valid = codeRange(lo.hex, hi.hex)
	}
	for k := uint32(0); ; {
		tok, ok := r.slot()
		if !ok || tok.kind == ']' {
			return nil
		}
		if tok.kind != 'h' {
			k++
			continue
		}
		if valid && k <= h-l {
			if s, ok := utf16Text(tok.hex); ok {
				if err := m.add(len(lo.hex)); err != nil {
					return err
				}
				m.chars[charKey(len(lo.hex), l+k)] = cleanText(s)
			}
		}
		k++
	}
}

// addRange adds one bfrange entry, skipping one that is malformed.
func (m *toUnicodeMap) addRange(lo, hi, dst []byte) error {
	l, h, ok := codeRange(lo, hi)
	s, ok2 := utf16Text(dst)
	if !ok || !ok2 {
		return nil
	}
	runes := []rune(s) // utf16Text gave at least one
	if err := m.add(len(lo)); err != nil {
		return err
	}
	last := len(runes) - 1
	p := cleanText(string(runes[:last]))
	m.ranges[len(lo)] = append(m.ranges[len(lo)], unicodeRange{lo: l, hi: h, prefix: p.s, bad: p.bad, last: runes[last]})
	return nil
}

// codeRange reads the two ends of a range of codes of 1 to 4 bytes.
func codeRange(lo, hi []byte) (l, h uint32, ok bool) {
	if len(lo) == 0 || len(lo) > 4 || len(lo) != len(hi) {
		return 0, 0, false
	}
	l, h = hexCode(lo), hexCode(hi)
	return l, h, h >= l
}

func hexCode(b []byte) (code uint32) {
	for _, c := range b {
		code = code<<8 | uint32(c)
	}
	return code
}

// utf16Text reads a destination: UTF-16BE of even, non-zero length up to
// maxToUnicodeReplacementBytes.
func utf16Text(b []byte) (string, bool) {
	if len(b) == 0 || len(b)%2 != 0 || len(b) > maxToUnicodeReplacementBytes {
		return "", false
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = uint16(b[2*i])<<8 | uint16(b[2*i+1])
	}
	return string(utf16.Decode(u)), true
}

// cmapToken is one token of a CMap: 'h' hex string (bytes in hex), '[' or
// ']', 's' literal string, 'w' anything else (word holds it).
type cmapToken struct {
	kind byte
	hex  []byte
	word string
}

type cmapReader struct {
	data []byte
	pos  int
}

func isCMapSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == 0
}

func isCMapDelim(c byte) bool {
	switch c {
	case '(', ')', '<', '>', '[', ']', '{', '}', '/', '%':
		return true
	}
	return false
}

// item is next, but it stops without reading at the end of the data or at an
// end or begin word, which close the section being read.
func (r *cmapReader) item() (cmapToken, bool) {
	start := r.pos
	tok, ok := r.next()
	if ok && tok.kind == 'w' && (strings.HasPrefix(tok.word, "end") || strings.HasPrefix(tok.word, "begin")) {
		r.pos = start
		return tok, false
	}
	return tok, ok
}

func (r *cmapReader) next() (cmapToken, bool) {
	d, i := r.data, r.pos
	for i < len(d) {
		if isCMapSpace(d[i]) {
			i++
		} else if d[i] == '%' {
			for i < len(d) && d[i] != '\n' && d[i] != '\r' {
				i++
			}
		} else {
			break
		}
	}
	if i >= len(d) {
		r.pos = i
		return cmapToken{}, false
	}
	start, c := i, d[i]
	pair := i+1 < len(d) && d[i+1] == c
	switch {
	case (c == '<' || c == '>') && pair:
		r.pos = i + 2
		return cmapToken{kind: 'w', word: string(d[i : i+2])}, true
	case c == '<':
		var out []byte
		half := -1
		for i++; i < len(d) && d[i] != '>'; i++ {
			if v := hexVal(d[i]); v < 0 {
				continue
			} else if half < 0 {
				half = v
			} else {
				out = append(out, byte(half<<4|v))
				half = -1
			}
		}
		if half >= 0 { // an odd digit is padded with 0
			out = append(out, byte(half<<4))
		}
		r.pos = i + 1 // past the '>'
		return cmapToken{kind: 'h', hex: out}, true
	case c == '[' || c == ']':
		r.pos = i + 1
		return cmapToken{kind: c}, true
	case c == '(':
		for depth := 0; i < len(d); {
			switch d[i] {
			case '\\':
				i++
			case '(':
				depth++
			case ')':
				depth--
			}
			i++
			if depth == 0 {
				break
			}
		}
		r.pos = i
		return cmapToken{kind: 's'}, true
	case c != '/' && isCMapDelim(c):
		r.pos = i + 1
		return cmapToken{kind: 'w', word: string(c)}, true
	}
	// A name or a word.
	for i++; i < len(d) && !isCMapSpace(d[i]) && !isCMapDelim(d[i]); i++ {
	}
	r.pos = i
	return cmapToken{kind: 'w', word: string(d[start:i])}, true
}

func hexVal(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}
