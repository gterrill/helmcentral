package main

import (
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ledongthuc/pdf"
)

// ── Hand-built PDFs for font decoding ─────────────────────────────────────
//
// extraction never reads a font file, so a font here is only its dictionary
// plus, where the test needs one, a /ToUnicode CMap stream.

type testPDFObj struct {
	num  int
	body string
}

// testPDFStream renders a stream object body with a correct /Length.
func testPDFStream(dict, content string) string {
	return fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dict, len(content), content)
}

// assembleTestPDF writes objs (object 1 must be the Catalog) behind a valid
// header, xref table and trailer. Object numbers not in objs stay free.
func assembleTestPDF(objs []testPDFObj) []byte {
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := map[int]int{}
	highest := 0
	for _, o := range objs {
		offsets[o.num] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", o.num, o.body)
		if o.num > highest {
			highest = o.num
		}
	}
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", highest+1)
	for n := 1; n <= highest; n++ {
		if off, ok := offsets[n]; ok {
			fmt.Fprintf(&buf, "%010d 00000 n \n", off)
		} else {
			buf.WriteString("0000000000 00000 f \n")
		}
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", highest+1, xref)
	return buf.Bytes()
}

// testPDFPage is one page: its own /Resources entry (empty for none, so it
// can be inherited), its content stream, and an optional /Parent override.
type testPDFPage struct {
	resources string
	content   string
	parent    string
}

// fontTestPDF builds a PDF of pages under one Pages node (object 2). Page i
// is object 10+2i and its content 11+2i; extra objects (fonts, CMaps) use
// numbers below 10 or above 1000. pagesExtra is appended to the Pages dict,
// for inherited /Resources.
func fontTestPDF(pagesExtra string, pages []testPDFPage, extra ...testPDFObj) []byte {
	kids := make([]string, len(pages))
	objs := []testPDFObj{}
	for i, p := range pages {
		kids[i] = fmt.Sprintf("%d 0 R", 10+2*i)
		parent := p.parent
		if parent == "" {
			parent = "2 0 R"
		}
		res := ""
		if p.resources != "" {
			res = "/Resources " + p.resources
		}
		objs = append(objs,
			testPDFObj{10 + 2*i, fmt.Sprintf("<< /Type /Page /Parent %s %s /Contents %d 0 R >>", parent, res, 11+2*i)},
			testPDFObj{11 + 2*i, testPDFStream("", p.content)},
		)
	}
	all := []testPDFObj{
		{1, "<< /Type /Catalog /Pages 2 0 R >>"},
		{2, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d %s >>", strings.Join(kids, " "), len(pages), pagesExtra)},
	}
	all = append(all, extra...)
	all = append(all, objs...)
	return assembleTestPDF(all)
}

// testCMap wraps a CMap body in the usual preamble and postamble.
func testCMap(codespace, body string) string {
	return "/CIDInit /ProcSet findresource begin\n12 dict begin\nbegincmap\n" +
		"/CMapName /Adobe-Identity-UCS def\n/CMapType 2 def\n" +
		"1 begincodespacerange\n" + codespace + "\nendcodespacerange\n" + body +
		"endcmap\nCMapName currentdict /CMap defineresource pop\nend\nend\n"
}

// identityHFont is a Type0 Identity-H font whose ToUnicode is object tuNum.
func identityHFont(tuNum int) string {
	return fmt.Sprintf("<< /Type /Font /Subtype /Type0 /BaseFont /ABCDEF+Arial /Encoding /Identity-H /DescendantFonts [] /ToUnicode %d 0 R >>", tuNum)
}

// identityHText returns a CMap body assigning codes 1.. to the distinct
// characters of text, and the hex string that shows text with those codes.
func identityHText(text string) (bfchars, hexString string) {
	codes := map[rune]int{}
	var order []rune
	var hex strings.Builder
	hex.WriteString("<")
	for _, r := range text {
		if _, ok := codes[r]; !ok {
			codes[r] = len(order) + 1
			order = append(order, r)
		}
		fmt.Fprintf(&hex, "%04X", codes[r])
	}
	hex.WriteString(">")
	var b strings.Builder
	fmt.Fprintf(&b, "%d beginbfchar\n", len(order))
	for _, r := range order {
		fmt.Fprintf(&b, "<%04X> <%04X>\n", codes[r], r)
	}
	b.WriteString("endbfchar\n")
	return b.String(), hex.String()
}

func extractTestPDF(t *testing.T, data []byte) extractedDocument {
	t.Helper()
	path := writeTestFile(t, t.TempDir(), "font-test.pdf", data)
	ex, err := extractPDF(context.Background(), path)
	if err != nil {
		t.Fatalf("extractPDF: %v", err)
	}
	return ex
}

const helveticaFontObj = "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"

// ── Tests ─────────────────────────────────────────────────────────────────

func TestPDFFonts_IdentityHWithToUnicode(t *testing.T) {
	bf, hex := identityHText("Account 12345678")
	data := fontTestPDF("", []testPDFPage{{
		resources: "<< /Font << /F1 3 0 R >> >>",
		content:   "BT /F1 12 Tf " + hex + " Tj ET",
	}},
		testPDFObj{3, identityHFont(4)},
		testPDFObj{4, testPDFStream("", testCMap("<0000> <FFFF>", bf))},
	)
	ex := extractTestPDF(t, data)
	if got := strings.TrimSpace(ex.Pages[0].Text); got != "Account 12345678" {
		t.Fatalf("text = %q, want %q", got, "Account 12345678")
	}
	if len(ex.UndecodedPages) != 0 {
		t.Fatalf("UndecodedPages = %v, want none", ex.UndecodedPages)
	}
}

func TestPDFFonts_SameNameDifferentFontsOnTwoPages(t *testing.T) {
	data := fontTestPDF("", []testPDFPage{
		{resources: "<< /Font << /F1 3 0 R >> >>", content: "BT /F1 12 Tf <0001> Tj ET"},
		{resources: "<< /Font << /F1 5 0 R >> >>", content: "BT /F1 12 Tf <0001> Tj ET"},
	},
		testPDFObj{3, identityHFont(4)},
		testPDFObj{4, testPDFStream("", testCMap("<0000> <FFFF>", "1 beginbfchar\n<0001> <0041>\nendbfchar\n"))},
		testPDFObj{5, identityHFont(6)},
		testPDFObj{6, testPDFStream("", testCMap("<0000> <FFFF>", "1 beginbfchar\n<0001> <0042>\nendbfchar\n"))},
	)
	ex := extractTestPDF(t, data)
	if got := strings.TrimSpace(ex.Pages[0].Text); got != "A" {
		t.Fatalf("page 1 = %q, want A", got)
	}
	if got := strings.TrimSpace(ex.Pages[1].Text); got != "B" {
		t.Fatalf("page 2 = %q, want B", got)
	}
}

func TestPDFFonts_InheritedResources(t *testing.T) {
	bf, hex := identityHText("Inherited")
	data := fontTestPDF("/Resources << /Font << /F1 3 0 R >> >>", []testPDFPage{
		{content: "BT /F1 12 Tf " + hex + " Tj ET"},
	},
		testPDFObj{3, identityHFont(4)},
		testPDFObj{4, testPDFStream("", testCMap("<0000> <FFFF>", bf))},
	)
	ex := extractTestPDF(t, data)
	if got := strings.TrimSpace(ex.Pages[0].Text); got != "Inherited" {
		t.Fatalf("text = %q, want Inherited", got)
	}
}

func TestPDFFonts_CyclicParentReturns(t *testing.T) {
	// The page names itself as its own parent and holds no /Resources, so a
	// walk up the parents never finds them and never ends.
	data := fontTestPDF("", []testPDFPage{
		{content: "BT /F1 12 Tf (Hello) Tj ET", parent: "10 0 R"},
	}, testPDFObj{3, helveticaFontObj})

	type result struct {
		ex  extractedDocument
		err error
	}
	done := make(chan result, 1)
	path := writeTestFile(t, t.TempDir(), "cyclic.pdf", data)
	go func() {
		ex, err := extractPDF(context.Background(), path)
		done <- result{ex, err}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			t.Fatalf("extractPDF: %v", r.err)
		}
		if len(r.ex.UndecodedPages) != 1 {
			t.Fatalf("font that cannot be found should flag the page, got %v", r.ex.UndecodedPages)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("extractPDF hung on a cyclic /Parent")
	}
}

func TestPDFFonts_CyclicPageTreeReturns(t *testing.T) {
	// A Pages node listing itself as a kid with a big /Count: the library's
	// Reader.Page descends it for ever.
	data := assembleTestPDF([]testPDFObj{
		{1, "<< /Type /Catalog /Pages 2 0 R >>"},
		{2, "<< /Type /Pages /Kids [2 0 R] /Count 5 >>"},
	})
	path := writeTestFile(t, t.TempDir(), "cyclic-tree.pdf", data)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = extractPDF(context.Background(), path)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("extractPDF hung on a cyclic page tree")
	}
}

func TestPDFFonts_NextLineUnderIdentityHIsANewline(t *testing.T) {
	data := fontTestPDF("", []testPDFPage{{
		resources: "<< /Font << /F1 3 0 R >> >>",
		content:   "BT /F1 12 Tf <0001> Tj T* <0002> Tj ET",
	}},
		testPDFObj{3, identityHFont(4)},
		testPDFObj{4, testPDFStream("", testCMap("<0000> <FFFF>", "2 beginbfchar\n<0001> <0041>\n<0002> <0042>\nendbfchar\n"))},
	)
	ex := extractTestPDF(t, data)
	if !strings.Contains(ex.Pages[0].Text, "A\nB") {
		t.Fatalf("text = %q, want A then a newline then B", ex.Pages[0].Text)
	}
	if len(ex.UndecodedPages) != 0 {
		t.Fatalf("UndecodedPages = %v, want none", ex.UndecodedPages)
	}
}

func TestPDFFonts_RestoreOnQ(t *testing.T) {
	data := fontTestPDF("", []testPDFPage{{
		resources: "<< /Font << /F1 3 0 R /F2 5 0 R >> >>",
		content:   "BT /F2 12 Tf (plain) Tj ET q BT /F1 12 Tf <0001> Tj ET Q BT (xyz) Tj ET",
	}},
		testPDFObj{3, identityHFont(4)},
		testPDFObj{4, testPDFStream("", testCMap("<0000> <FFFF>", "1 beginbfchar\n<0001> <0041>\nendbfchar\n"))},
		testPDFObj{5, helveticaFontObj},
	)
	ex := extractTestPDF(t, data)
	text := ex.Pages[0].Text
	if !strings.Contains(text, "plain") || !strings.Contains(text, "A") || !strings.Contains(text, "xyz") {
		t.Fatalf("text = %q, want plain, A and xyz", text)
	}
	if len(ex.UndecodedPages) != 0 {
		t.Fatalf("xyz was read with the wrong font: UndecodedPages = %v", ex.UndecodedPages)
	}
}

func TestPDFFonts_ToUnicodeBeatsWinAnsi(t *testing.T) {
	data := fontTestPDF("", []testPDFPage{{
		resources: "<< /Font << /F1 3 0 R >> >>",
		content:   "BT /F1 12 Tf (123) Tj ET",
	}},
		testPDFObj{3, "<< /Type /Font /Subtype /TrueType /BaseFont /Arial /Encoding /WinAnsiEncoding /ToUnicode 4 0 R >>"},
		testPDFObj{4, testPDFStream("", testCMap("<00> <FF>", "3 beginbfchar\n<31> <0058>\n<32> <0059>\n<33> <005A>\nendbfchar\n"))},
	)
	ex := extractTestPDF(t, data)
	if got := strings.TrimSpace(ex.Pages[0].Text); got != "XYZ" {
		t.Fatalf("text = %q, want XYZ", got)
	}
	if len(ex.UndecodedPages) != 0 {
		t.Fatalf("UndecodedPages = %v, want none", ex.UndecodedPages)
	}
}

func TestPDFFonts_SimpleFontCodeMissingFromToUnicodeFlagsButKeepsSpace(t *testing.T) {
	data := fontTestPDF("", []testPDFPage{
		{resources: "<< /Font << /F1 3 0 R >> >>", content: "BT /F1 12 Tf (A B) Tj ET"},
		{resources: "<< /Font << /F1 3 0 R >> >>", content: "BT /F1 12 Tf (AB) Tj ET"},
	},
		testPDFObj{3, "<< /Type /Font /Subtype /TrueType /BaseFont /Arial /Encoding /WinAnsiEncoding /ToUnicode 4 0 R >>"},
		testPDFObj{4, testPDFStream("", testCMap("<00> <FF>", "1 beginbfchar\n<41> <0041>\nendbfchar\n"))},
	)
	ex := extractTestPDF(t, data)
	if got := strings.TrimSpace(ex.Pages[0].Text); got != "A B" {
		t.Fatalf("page 1 = %q, want %q (the Encoding fallback)", got, "A B")
	}
	// B is in neither the ToUnicode map nor mapped, so both pages flag; the
	// space alone would not have.
	if len(ex.UndecodedPages) != 2 {
		t.Fatalf("UndecodedPages = %v, want both pages", ex.UndecodedPages)
	}
}

// An unknown /Differences name keeps the text of its code from the base table,
// marked bad: a page of such names reads, and a reader that cares is told.
func TestPDFFonts_DifferencesUnknownGlyphKeepsTheCodesTextButIsFlagged(t *testing.T) {
	data := fontTestPDF("", []testPDFPage{{
		resources: "<< /Font << /F1 3 0 R >> >>",
		content:   "BT /F1 12 Tf (AB) Tj ET",
	}},
		testPDFObj{3, "<< /Type /Font /Subtype /Type1 /BaseFont /Foo /Encoding << /Type /Encoding /Differences [65 /g65 /B] >> >>"},
	)
	ex := extractTestPDF(t, data)
	if text := strings.TrimSpace(ex.Pages[0].Text); text != "AB" {
		t.Fatalf("text = %q, want AB", text)
	}
	if len(ex.UndecodedPages) != 1 || ex.UndecodedPages[0] != 1 {
		t.Fatalf("UndecodedPages = %v, want [1]", ex.UndecodedPages)
	}
}

// pdfTeX and dvips name bitmap glyphs after their code. In a Type3 font a name
// that says its own code is decoded; in any other font it is bad.
func TestPDFFonts_LaTeXType3NamesSayingTheirOwnCodeAreDecoded(t *testing.T) {
	var names, shown strings.Builder
	for c := 48; c <= 57; c++ {
		fmt.Fprintf(&names, "/a%d ", c)
	}
	for i := 0; i < 12; i++ {
		shown.WriteString("0123456789")
	}
	for _, tc := range []struct {
		subtype   string
		undecoded bool
	}{{"Type3", false}, {"Type1", true}, {"TrueType", true}} {
		data := fontTestPDF("", []testPDFPage{{
			resources: "<< /Font << /F1 3 0 R >> >>",
			content:   "BT /F1 12 Tf (" + shown.String() + ") Tj ET",
		}},
			testPDFObj{3, fmt.Sprintf("<< /Type /Font /Subtype /%s /Encoding << /Type /Encoding /Differences [48 %s] >> >>", tc.subtype, names.String())},
		)
		ex := extractTestPDF(t, data)
		if text := strings.TrimSpace(ex.Pages[0].Text); text != shown.String() {
			t.Fatalf("%s: text = %q, want %q", tc.subtype, text, shown.String())
		}
		if got := len(ex.UndecodedPages) > 0; got != tc.undecoded {
			t.Errorf("%s: UndecodedPages = %v, want undecoded %v", tc.subtype, ex.UndecodedPages, tc.undecoded)
		}
		if ex.NeedsOCR {
			t.Errorf("%s: a readable page is taken for a scan", tc.subtype)
		}
	}
}

func TestPDFFonts_Type3NameNotSayingItsOwnCodeIsBad(t *testing.T) {
	for _, diff := range []string{"48 /a49", "48 /zz9", "48 /b48"} {
		data := fontTestPDF("", []testPDFPage{{
			resources: "<< /Font << /F1 3 0 R >> >>",
			content:   "BT /F1 12 Tf (0) Tj ET",
		}},
			testPDFObj{3, "<< /Type /Font /Subtype /Type3 /Encoding << /Type /Encoding /Differences [" + diff + "] >> >>"},
		)
		ex := extractTestPDF(t, data)
		if len(ex.UndecodedPages) != 1 {
			t.Errorf("%s: UndecodedPages = %v, want the page", diff, ex.UndecodedPages)
		}
	}
}

func TestPDFFonts_Type3SelfNamedControlCodeNeverComesOut(t *testing.T) {
	data := fontTestPDF("", []testPDFPage{{
		resources: "<< /Font << /F1 3 0 R >> >>",
		content:   "BT /F1 12 Tf <4101> Tj ET",
	}},
		testPDFObj{3, "<< /Type /Font /Subtype /Type3 /Encoding << /Type /Encoding /Differences [1 /a1] >> >>"},
	)
	ex := extractTestPDF(t, data)
	if text := ex.Pages[0].Text; strings.ContainsRune(text, 1) || !strings.Contains(text, "A") {
		t.Fatalf("text = %q, want A and no control character", text)
	}
	if len(ex.UndecodedPages) != 1 {
		t.Fatalf("UndecodedPages = %v, want the page", ex.UndecodedPages)
	}
}

func TestPDFFonts_WinAnsiAccentsAndEuro(t *testing.T) {
	data := fontTestPDF("", []testPDFPage{{
		resources: "<< /Font << /F1 3 0 R >> >>",
		content:   `BT /F1 12 Tf (caf\351 \200 5) Tj ET`,
	}},
		testPDFObj{3, "<< /Type /Font /Subtype /TrueType /BaseFont /Arial /Encoding /WinAnsiEncoding >>"},
	)
	ex := extractTestPDF(t, data)
	if got := strings.TrimSpace(ex.Pages[0].Text); got != "café € 5" {
		t.Fatalf("text = %q, want %q", got, "café € 5")
	}
	if len(ex.UndecodedPages) != 0 {
		t.Fatalf("UndecodedPages = %v, want none", ex.UndecodedPages)
	}
}

func TestPDFFonts_BFRangeOffsetsAndArrays(t *testing.T) {
	cmap := "3 beginbfrange\n" +
		"<00F0> <0110> <0041>\n" + // crosses 0x100
		"<0001> <0003> <0130>\n" + // the library kept only the last byte
		"<0010> <0012> [<0058> <0059> <005A>]\n" +
		"endbfrange\n"
	data := fontTestPDF("", []testPDFPage{{
		resources: "<< /Font << /F1 3 0 R >> >>",
		content:   "BT /F1 12 Tf <00F0 0100 0110 0002 0010 0011 0012> Tj ET",
	}},
		testPDFObj{3, identityHFont(4)},
		testPDFObj{4, testPDFStream("", testCMap("<0000> <FFFF>", cmap))},
	)
	ex := extractTestPDF(t, data)
	if got := strings.TrimSpace(ex.Pages[0].Text); got != "AQaıXYZ" {
		t.Fatalf("text = %q, want %q", got, "AQaıXYZ")
	}
	if len(ex.UndecodedPages) != 0 {
		t.Fatalf("UndecodedPages = %v, want none", ex.UndecodedPages)
	}
}

func TestPDFFonts_Type0WithoutToUnicodeIsFlaggedWithoutNUL(t *testing.T) {
	data := fontTestPDF("", []testPDFPage{{
		resources: "<< /Font << /F1 3 0 R >> >>",
		content:   "BT /F1 12 Tf <00140015> Tj ET",
	}},
		testPDFObj{3, "<< /Type /Font /Subtype /Type0 /BaseFont /ABCDEF+Arial /Encoding /Identity-H /DescendantFonts [] >>"},
	)
	ex := extractTestPDF(t, data)
	if strings.ContainsRune(ex.Pages[0].Text, 0) {
		t.Fatalf("NUL in text: %q", ex.Pages[0].Text)
	}
	if len(ex.UndecodedPages) != 1 {
		t.Fatalf("UndecodedPages = %v, want [1]", ex.UndecodedPages)
	}
}

func TestPDFFonts_OneMissingCodeFlagsOnlyItsPage(t *testing.T) {
	cmap := testCMap("<0000> <FFFF>", "1 beginbfchar\n<0001> <0041>\nendbfchar\n")
	data := fontTestPDF("", []testPDFPage{
		{resources: "<< /Font << /F1 3 0 R >> >>", content: "BT /F1 12 Tf <0001> Tj ET"},
		{resources: "<< /Font << /F1 3 0 R >> >>", content: "BT /F1 12 Tf <00010009> Tj ET"},
		{resources: "<< /Font << /F1 3 0 R >> >>", content: "BT /F1 12 Tf <0001> Tj ET"},
	},
		testPDFObj{3, identityHFont(4)},
		testPDFObj{4, testPDFStream("", cmap)},
	)
	ex := extractTestPDF(t, data)
	if len(ex.UndecodedPages) != 1 || ex.UndecodedPages[0] != 2 {
		t.Fatalf("UndecodedPages = %v, want [2]", ex.UndecodedPages)
	}
}

func TestPDFFonts_HostileToUnicodeEntries(t *testing.T) {
	cases := map[string]struct {
		cmap        string
		wantText    string
		wantFlagged bool
	}{
		"huge count over an empty stack": {
			cmap:        testCMap("<0000> <FFFF>", "2000000000 beginbfchar\n<0001> <0041>\nendbfchar\n"),
			wantText:    "A",
			wantFlagged: true, // codes 2 to 4 have no mapping
		},
		"odd and empty replacements are skipped": {
			cmap: testCMap("<0000> <FFFF>",
				"4 beginbfchar\n<0001> <0041>\n<0002> <004100>\n<0003> <>\n<0004> <0042>\nendbfchar\n"),
			wantText:    "AB",
			wantFlagged: true,
		},
		"five byte codespace makes the font undecodable": {
			cmap:        testCMap("<0000000000> <FFFFFFFFFF>", "1 beginbfchar\n<0001> <0041>\nendbfchar\n"),
			wantText:    "",
			wantFlagged: true,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			data := fontTestPDF("", []testPDFPage{{
				resources: "<< /Font << /F1 3 0 R >> >>",
				content:   "BT /F1 12 Tf <0001 0002 0003 0004> Tj ET",
			}},
				testPDFObj{3, identityHFont(4)},
				testPDFObj{4, testPDFStream("", tc.cmap)},
			)
			start := time.Now()
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			ex := extractTestPDF(t, data)
			runtime.ReadMemStats(&after)
			if d := time.Since(start); d > 5*time.Second {
				t.Fatalf("took %v", d)
			}
			if grew := after.TotalAlloc - before.TotalAlloc; grew > 256<<20 {
				t.Fatalf("allocated %d MB", grew>>20)
			}
			got := strings.TrimSpace(strings.ReplaceAll(ex.Pages[0].Text, "�", ""))
			if got != tc.wantText {
				t.Fatalf("text = %q, want %q", got, tc.wantText)
			}
			if flagged := len(ex.UndecodedPages) > 0; flagged != tc.wantFlagged {
				t.Fatalf("flagged = %v, want %v", flagged, tc.wantFlagged)
			}
		})
	}
}

func TestPDFFonts_ToUnicodeFlateBombStopsAtItsCap(t *testing.T) {
	// 64 MB of comment lines compress to a few tens of KB.
	var raw bytes.Buffer
	line := "% " + strings.Repeat("x", 62) + "\n"
	for raw.Len() < 64<<20 {
		raw.WriteString(line)
	}
	var packed bytes.Buffer
	zw := zlib.NewWriter(&packed)
	_, _ = zw.Write(raw.Bytes())
	_ = zw.Close()
	tu := fmt.Sprintf("<< /Filter /FlateDecode /Length %d >>\nstream\n%s\nendstream", packed.Len(), packed.String())

	data := fontTestPDF("", []testPDFPage{{
		resources: "<< /Font << /F1 3 0 R >> >>",
		content:   "BT /F1 12 Tf <0001> Tj ET",
	}},
		testPDFObj{3, identityHFont(4)},
		testPDFObj{4, tu},
	)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	ex := extractTestPDF(t, data)
	runtime.ReadMemStats(&after)
	if grew := after.TotalAlloc - before.TotalAlloc; grew > 48<<20 {
		t.Fatalf("allocated %d MB, the bomb was not stopped at its cap", grew>>20)
	}
	if len(ex.UndecodedPages) != 1 {
		t.Fatalf("UndecodedPages = %v, want [1]", ex.UndecodedPages)
	}
}

func TestPDFFonts_LongReplacementStopsAtTextBudgetMidString(t *testing.T) {
	repl := strings.Repeat("0041", 256) // 512 bytes: 256 characters
	cmap := testCMap("<0000> <FFFF>", "1 beginbfchar\n<0001> <"+repl+">\nendbfchar\n")
	shown := "<" + strings.Repeat("0001", 100000) + ">" // one string, 25.6 MB of text
	data := fontTestPDF("", []testPDFPage{{
		resources: "<< /Font << /F1 3 0 R >> >>",
		content:   "BT /F1 12 Tf " + shown + " Tj ET",
	}},
		testPDFObj{3, identityHFont(4)},
		testPDFObj{4, testPDFStream("", cmap)},
	)
	path := writeTestFile(t, t.TempDir(), "budget.pdf", data)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := extractPDF(context.Background(), path)
	runtime.ReadMemStats(&after)
	if err == nil || !strings.Contains(err.Error(), "budget") {
		t.Fatalf("err = %v, want the text budget error", err)
	}
	// TotalAlloc counts every allocation, the builder's regrowth included. The
	// 25.6 MB the string would decode to must never be built whole.
	if grew := after.TotalAlloc - before.TotalAlloc; grew > 200<<20 {
		t.Fatalf("allocated %d MB", grew>>20)
	}
}

func TestPDFFonts_BadToUnicodeKeepsOtherFontsText(t *testing.T) {
	bad := testCMap("<0000000000> <FFFFFFFFFF>", "")
	data := fontTestPDF("", []testPDFPage{{
		resources: "<< /Font << /F1 3 0 R /F2 5 0 R >> >>",
		content:   "BT /F1 12 Tf <0001> Tj ET BT /F2 12 Tf (Invoice total) Tj ET",
	}},
		testPDFObj{3, identityHFont(4)},
		testPDFObj{4, testPDFStream("", bad)},
		testPDFObj{5, "<< /Type /Font /Subtype /TrueType /BaseFont /Arial /Encoding /WinAnsiEncoding >>"},
	)
	ex := extractTestPDF(t, data)
	if !strings.Contains(ex.Pages[0].Text, "Invoice total") {
		t.Fatalf("text = %q, lost the good font's text", ex.Pages[0].Text)
	}
	if len(ex.UndecodedPages) != 1 {
		t.Fatalf("UndecodedPages = %v, want [1]", ex.UndecodedPages)
	}
}

func TestPDFFonts_PlainHelveticaIsNotFlagged(t *testing.T) {
	data := fontTestPDF("", []testPDFPage{{
		resources: "<< /Font << /F1 3 0 R >> >>",
		content:   "BT /F1 12 Tf (Hello, hull 42) Tj ET",
	}}, testPDFObj{3, helveticaFontObj})
	ex := extractTestPDF(t, data)
	if got := strings.TrimSpace(ex.Pages[0].Text); got != "Hello, hull 42" {
		t.Fatalf("text = %q", got)
	}
	if len(ex.UndecodedPages) != 0 {
		t.Fatalf("UndecodedPages = %v, want none", ex.UndecodedPages)
	}
}

func TestPDFFonts_SubsetSimpleFontWithoutEncodingKeepsTextButFlags(t *testing.T) {
	data := fontTestPDF("", []testPDFPage{{
		resources: "<< /Font << /F1 3 0 R >> >>",
		content:   "BT /F1 12 Tf (Maybe) Tj ET",
	}}, testPDFObj{3, "<< /Type /Font /Subtype /TrueType /BaseFont /ABCDEF+Arial >>"})
	ex := extractTestPDF(t, data)
	if got := strings.TrimSpace(ex.Pages[0].Text); got != "Maybe" {
		t.Fatalf("text = %q", got)
	}
	if len(ex.UndecodedPages) != 1 {
		t.Fatalf("UndecodedPages = %v, want [1]", ex.UndecodedPages)
	}
}

func TestPDFFonts_ControlCharactersNeverReachTheText(t *testing.T) {
	data := fontTestPDF("", []testPDFPage{{
		resources: "<< /Font << /F1 3 0 R >> >>",
		content:   `BT /F1 12 Tf (a\000b\001c\tD) Tj ET`,
	}},
		testPDFObj{3, "<< /Type /Font /Subtype /TrueType /BaseFont /Arial /Encoding /WinAnsiEncoding >>"},
	)
	ex := extractTestPDF(t, data)
	if got := strings.TrimSpace(ex.Pages[0].Text); got != "abc\tD" {
		t.Fatalf("text = %q, want %q", got, "abc\tD")
	}
	if len(ex.UndecodedPages) != 1 {
		t.Fatalf("UndecodedPages = %v, want [1]", ex.UndecodedPages)
	}
}

func TestPDFFonts_SimpleFontReadsTwoByteCodeForOneByte(t *testing.T) {
	// Some producers write <0041> in a one-byte font's ToUnicode.
	data := fontTestPDF("", []testPDFPage{{
		resources: "<< /Font << /F1 3 0 R >> >>",
		content:   "BT /F1 12 Tf (A) Tj ET",
	}},
		testPDFObj{3, "<< /Type /Font /Subtype /TrueType /BaseFont /Arial /Encoding /WinAnsiEncoding /ToUnicode 4 0 R >>"},
		testPDFObj{4, testPDFStream("", testCMap("<0000> <FFFF>", "1 beginbfchar\n<0041> <0058>\nendbfchar\n"))},
	)
	ex := extractTestPDF(t, data)
	if got := strings.TrimSpace(ex.Pages[0].Text); got != "X" {
		t.Fatalf("text = %q, want X", got)
	}
	if len(ex.UndecodedPages) != 0 {
		t.Fatalf("UndecodedPages = %v, want none", ex.UndecodedPages)
	}
}

func TestPDFFonts_BFRangeArrayShorterThanRange(t *testing.T) {
	cmap := "1 beginbfrange\n<0010> <0012> [<0058> <0059>]\nendbfrange\n"
	data := fontTestPDF("", []testPDFPage{{
		resources: "<< /Font << /F1 3 0 R >> >>",
		content:   "BT /F1 12 Tf <0010 0011> Tj ET",
	}, {
		resources: "<< /Font << /F1 3 0 R >> >>",
		content:   "BT /F1 12 Tf <0012> Tj ET",
	}},
		testPDFObj{3, identityHFont(4)},
		testPDFObj{4, testPDFStream("", testCMap("<0000> <FFFF>", cmap))},
	)
	ex := extractTestPDF(t, data)
	if got := strings.TrimSpace(ex.Pages[0].Text); got != "XY" {
		t.Fatalf("text = %q, want XY", got)
	}
	if len(ex.UndecodedPages) != 1 || ex.UndecodedPages[0] != 2 {
		t.Fatalf("UndecodedPages = %v, want [2]", ex.UndecodedPages)
	}
}

func TestPDFFonts_BFRangeArrayElementsCountTowardsTheEntryCap(t *testing.T) {
	// 270,000 elements of one array are over the 262,144 cap for one map.
	cmap := testCMap("<000000> <FFFFFF>",
		"1 beginbfrange\n<000000> <FFFFFF> ["+strings.Repeat("<0041>", 270000)+"]\nendbfrange\n")
	data := fontTestPDF("", []testPDFPage{{
		resources: "<< /Font << /F1 3 0 R >> >>",
		content:   "BT /F1 12 Tf <000001> Tj ET",
	}},
		testPDFObj{3, identityHFont(4)},
		testPDFObj{4, testPDFStream("", cmap)},
	)
	ex := extractTestPDF(t, data)
	if strings.Contains(ex.Pages[0].Text, "A") {
		t.Fatalf("text = %q, the over-cap map was used", ex.Pages[0].Text)
	}
	if len(ex.UndecodedPages) != 1 {
		t.Fatalf("UndecodedPages = %v, want [1]", ex.UndecodedPages)
	}
}

// manualPDF is a long manual merged from many PDFs: pages of their own, each with
// five subset fonts of its own, each with a ToUnicode of 60 entries. Page p shows
// the code f+1 of font f, which reads as the letter 'A'+f.
func manualPDF(pages int) []byte {
	var cmap strings.Builder
	cmap.WriteString("60 beginbfchar\n")
	for c := 1; c <= 60; c++ {
		fmt.Fprintf(&cmap, "<%04X> <%04X>\n", c, 'A'+c-1)
	}
	cmap.WriteString("endbfchar\n")
	body := testPDFStream("", testCMap("<0000> <FFFF>", cmap.String()))
	var extra []testPDFObj
	testPages := make([]testPDFPage, pages)
	for p := range testPages {
		var fonts, content strings.Builder
		fonts.WriteString("<< /Font << ")
		content.WriteString("BT ")
		for f := 0; f < 5; f++ {
			num := 10000 + (p*5+f)*2
			fmt.Fprintf(&fonts, "/F%d %d 0 R ", f, num)
			extra = append(extra,
				testPDFObj{num, fmt.Sprintf("<< /Type /Font /Subtype /Type0 /BaseFont /ABCDEF+F%d /Encoding /Identity-H /DescendantFonts [] /ToUnicode %d 0 R >>", f, num+1)},
				testPDFObj{num + 1, body})
			fmt.Fprintf(&content, "/F%d 12 Tf <%04X> Tj ", f, f+1)
		}
		fonts.WriteString(">> >>")
		content.WriteString("ET")
		testPages[p] = testPDFPage{resources: fonts.String(), content: content.String()}
	}
	return fontTestPDF("", testPages, extra...)
}

// 2,000 pages of five fonts of 60 entries hold 600,000 entries, more than the
// store keeps: the early fonts are dropped, and nothing is lost.
func TestPDFFonts_LongMergedManualReadsToTheLastPage(t *testing.T) {
	ex := extractTestPDF(t, manualPDF(2000))
	if len(ex.UndecodedPages) != 0 {
		t.Fatalf("UndecodedPages = %d pages, first %v", len(ex.UndecodedPages), ex.UndecodedPages[:min(5, len(ex.UndecodedPages))])
	}
	for _, i := range []int{0, 1000, 1747, 1748, 1999} {
		if got := strings.Join(strings.Fields(ex.Pages[i].Text), ""); got != "ABCDE" {
			t.Fatalf("page %d = %q, want ABCDE", i+1, got)
		}
	}
}

// What the cache holds stays within its limits however many fonts go by, and a
// font that comes back after it was dropped is read again.
func TestPDFFonts_CacheHoldsABoundedNumberOfEntries(t *testing.T) {
	reader := openTestPDFReader(t, manualPDF(2000))
	pages, err := collectPDFPages(reader, 2000)
	if err != nil {
		t.Fatal(err)
	}
	cache := newPDFFontCache()
	peak := 0
	for i, leaf := range pages {
		pf := cache.forPage(leaf.page)
		for f := 0; f < 5; f++ {
			d := pf.lookup(fmt.Sprintf("F%d", f))
			var got string
			d.decode(string([]byte{0, byte(f + 1)}), func(s string, bad bool) { got += s })
			if got != string(rune('A'+f)) {
				t.Fatalf("page %d font %d reads %q", i+1, f, got)
			}
		}
		peak = max(peak, cache.fonts.held)
		if cache.fonts.held > maxHeldToUnicodeEntries || len(cache.fonts.m) > maxCachedFonts || len(pf.memo.m) > 5 {
			t.Fatalf("page %d: held %d entries in %d fonts", i+1, cache.fonts.held, len(cache.fonts.m))
		}
	}
	if len(cache.fonts.m) >= 10000 || peak == 0 {
		t.Fatalf("nothing was dropped: %d fonts held, peak %d entries", len(cache.fonts.m), peak)
	}
	// Page 1's fonts were dropped long ago; they read again.
	before := cache.toUnicodeBytes
	d := cache.forPage(pages[0].page).lookup("F0")
	var got string
	d.decode("\x00\x01", func(s string, bad bool) { got += s })
	if got != "A" || cache.toUnicodeBytes == before {
		t.Fatalf("a dropped font: reads %q, bytes read %d -> %d", got, before, cache.toUnicodeBytes)
	}
}

// A page's own font memo is bounded as the cache is: 5,000 fonts on one page
// leave the memo within its limits.
func TestPDFFonts_PageFontMemoIsBounded(t *testing.T) {
	const n = 5000
	var fonts strings.Builder
	fonts.WriteString("<< /Font << ")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&fonts, "/F%d << /Type /Font /Subtype /Type1 /BaseFont /Helvetica%d /Encoding /WinAnsiEncoding >> ", i, i)
	}
	fonts.WriteString(">> >>")
	data := fontTestPDF("", []testPDFPage{{resources: fonts.String(), content: "BT ET"}})
	pages, err := collectPDFPages(openTestPDFReader(t, data), 1)
	if err != nil {
		t.Fatal(err)
	}
	pf := newPDFFontCache().forPage(pages[0].page)
	for i := 0; i < n; i++ {
		if pf.lookup(fmt.Sprintf("F%d", i)) == nil {
			t.Fatalf("font F%d not found", i)
		}
	}
	if len(pf.memo.m) > maxCachedFonts || len(pf.memo.order) != len(pf.memo.m) {
		t.Fatalf("memo holds %d fonts (%d ordered), cap %d", len(pf.memo.m), len(pf.memo.order), maxCachedFonts)
	}
	if len(pf.cache.fonts.m) > maxCachedFonts {
		t.Fatalf("cache holds %d fonts", len(pf.cache.fonts.m))
	}
}

func TestPDFFonts_EntriesAreNotCappedAcrossTheDocument(t *testing.T) {
	// Six fonts of 100,000 entries each on one page, 600,000 in all. Nothing caps
	// the entries of a document; the store holds a bounded number of them.
	var cmap strings.Builder
	cmap.WriteString("100000 beginbfchar\n")
	for i := 1; i <= 100000; i++ {
		fmt.Fprintf(&cmap, "<%06X><0041>\n", i)
	}
	cmap.WriteString("endbfchar\n")
	body := testCMap("<000000> <FFFFFF>", cmap.String())

	var extra []testPDFObj
	var fonts, content strings.Builder
	fonts.WriteString("<< /Font << ")
	content.WriteString("BT ")
	for n := 0; n < 6; n++ {
		fonts.WriteString(fmt.Sprintf("/F%d %d 0 R ", n, 1001+2*n))
		fontObj := fmt.Sprintf("<< /Type /Font /Subtype /Type0 /BaseFont /ABCDEF+Font%d /Encoding /Identity-H /DescendantFonts [] /ToUnicode %d 0 R >>", n, 1002+2*n)
		extra = append(extra, testPDFObj{1001 + 2*n, fontObj}, testPDFObj{1002 + 2*n, testPDFStream("", body)})
		fmt.Fprintf(&content, "/F%d 12 Tf <000001> Tj ", n)
	}
	fonts.WriteString(">> >>")
	content.WriteString("ET")
	data := fontTestPDF("", []testPDFPage{{resources: fonts.String(), content: content.String()}}, extra...)
	ex := extractTestPDF(t, data)
	if got := strings.Count(ex.Pages[0].Text, "A"); got != 6 {
		t.Fatalf("text = %q, want six A", ex.Pages[0].Text)
	}
	if len(ex.UndecodedPages) != 0 {
		t.Fatalf("UndecodedPages = %v, want none", ex.UndecodedPages)
	}
}

// ── Page tree ─────────────────────────────────────────────────────────────

func openTestPDFReader(t *testing.T, data []byte) *pdf.Reader {
	t.Helper()
	f, r, err := openPDFReader(writeTestFile(t, t.TempDir(), "tree.pdf", data))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { f.Close() })
	return r
}

// pdfLeaf is one page number's slot in the page tree: its page, or the reason
// the tree could not give one. Production hands each to a callback and keeps
// none; the tests keep them to look at.
type pdfLeaf struct {
	page pdf.Page
	err  error
}

func collectPDFPages(reader *pdf.Reader, want int) ([]pdfLeaf, error) {
	var leaves []pdfLeaf
	_, err := walkPDFPages(context.Background(), reader, want, func(n int, page pdf.Page, e error) error {
		if n != len(leaves)+1 {
			panic(fmt.Sprintf("page number %d after %d pages", n, len(leaves)))
		}
		leaves = append(leaves, pdfLeaf{page, e})
		return nil
	})
	return leaves, err
}

// leafMarkers lists each leaf page's /N, which the tree builders set.
func leafMarkers(pages []pdfLeaf) []int64 {
	out := make([]int64, len(pages))
	for i, p := range pages {
		out[i] = p.page.V.Key("N").Int64()
	}
	return out
}

func TestPDFPageTree_FlatTreeOfThousandsReadsInOrderAndQuickly(t *testing.T) {
	const n = 3000
	kids := make([]string, n)
	objs := []testPDFObj{{1, "<< /Type /Catalog /Pages 2 0 R >>"}}
	for i := 0; i < n; i++ {
		kids[i] = fmt.Sprintf("%d 0 R", 10+i)
		objs = append(objs, testPDFObj{10 + i, fmt.Sprintf("<< /Type /Page /N %d >>", i)})
	}
	objs = append(objs, testPDFObj{2, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), n)})
	r := openTestPDFReader(t, assembleTestPDF(objs))
	start := time.Now()
	pages, err := collectPDFPages(r, n)
	if err != nil {
		t.Fatalf("collectPDFPages: %v", err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("took %v", d)
	}
	got := leafMarkers(pages)
	if len(got) != n {
		t.Fatalf("%d pages, want %d", len(got), n)
	}
	for i, v := range got {
		if v != int64(i) {
			t.Fatalf("page %d holds marker %d", i, v)
		}
	}
}

func TestPDFPageTree_NestedTreeInOrderWhateverTheInnerCounts(t *testing.T) {
	// The inner /Count values are wrong on purpose: the walk does not use them.
	r := openTestPDFReader(t, assembleTestPDF([]testPDFObj{
		{1, "<< /Type /Catalog /Pages 2 0 R >>"},
		{2, "<< /Type /Pages /Kids [3 0 R 12 0 R 4 0 R] /Count 5 >>"},
		{3, "<< /Type /Pages /Kids [10 0 R 11 0 R] /Count 0 >>"},
		{4, "<< /Type /Pages /Kids [5 0 R 14 0 R] /Count 50 >>"},
		{5, "<< /Type /Pages /Kids [13 0 R] /Count 1 >>"},
		{10, "<< /Type /Page /N 0 >>"},
		{11, "<< /Type /Page /N 1 >>"},
		{12, "<< /Type /Page /N 2 >>"},
		{13, "<< /Type /Page /N 3 >>"},
		{14, "<< /Type /Page /N 4 >>"},
	}))
	pages, err := collectPDFPages(r, 5)
	if err != nil {
		t.Fatalf("collectPDFPages: %v", err)
	}
	if got := leafMarkers(pages); fmt.Sprint(got) != "[0 1 2 3 4]" {
		t.Fatalf("markers = %v, want [0 1 2 3 4]", got)
	}
	// Asked for fewer, it stops there.
	pages, _ = collectPDFPages(r, 2)
	if got := leafMarkers(pages); fmt.Sprint(got) != "[0 1]" {
		t.Fatalf("markers = %v, want [0 1]", got)
	}
}

func TestPDFPageTree_DoublingTreeReturnsAndFailsItsPages(t *testing.T) {
	// Each of 40 levels lists the next twice and no level holds a leaf: a walk
	// that visits every path would take 2^40 steps.
	objs := []testPDFObj{
		{1, "<< /Type /Catalog /Pages 2 0 R >>"},
		{2, "<< /Type /Pages /Kids [10 0 R] /Count 3 >>"},
	}
	for i := 0; i < 40; i++ {
		kids := fmt.Sprintf("%d 0 R %d 0 R", 11+i, 11+i)
		if i == 39 {
			kids = ""
		}
		// /Count 0: no level claims a page, so none fails early and the walk
		// would take every path.
		objs = append(objs, testPDFObj{10 + i, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count 0 >>", kids)})
	}
	path := writeTestFile(t, t.TempDir(), "doubling.pdf", assembleTestPDF(objs))
	done := make(chan error, 1)
	go func() {
		_, err := extractPDF(context.Background(), path)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "nodes") {
			t.Fatalf("err = %v, want every page failed with the node cap", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("extractPDF hung on a doubling page tree")
	}
}

func TestPDFPageTree_PanicInTheWalkIsRecoveredPerKid(t *testing.T) {
	// Object 4 is a garbage body behind a valid xref entry, which the library
	// panics on when the walk resolves it. The kid fails, not the walk.
	r := openTestPDFReader(t, assembleTestPDF([]testPDFObj{
		{1, "<< /Type /Catalog /Pages 2 0 R >>"},
		{2, "<< /Type /Pages /Kids [10 0 R 4 0 R] /Count 2 >>"},
		{4, "<< ((( endobj"},
		{10, "<< /Type /Page /N 0 >>"},
	}))
	pages, err := collectPDFPages(r, 2)
	if err != nil {
		t.Fatalf("err = %v, want none: the panic belongs to the kid", err)
	}
	if len(pages) != 2 || pages[0].err != nil || pages[1].err == nil {
		t.Fatalf("leaves = %+v, want a page then a failed leaf", pages)
	}
}

// ── Second review ─────────────────────────────────────────────────────────

// oneFontPDF is one page showing content under /F1 (object 3), with its
// ToUnicode (object 4) when tu is not empty.
func oneFontPDF(font, tu, content string) []byte {
	extra := []testPDFObj{{3, font}}
	if tu != "" {
		extra = append(extra, testPDFObj{4, testPDFStream("", tu)})
	}
	return fontTestPDF("", []testPDFPage{{resources: "<< /Font << /F1 3 0 R >> >>", content: content}}, extra...)
}

func TestPDFFonts_BFRangeArrayNonHexElementTakesItsSlot(t *testing.T) {
	cmap := testCMap("<0000> <FFFF>", "1 beginbfrange\n<0001> <0003> [<0031> /two <0033>]\nendbfrange\n")
	ex := extractTestPDF(t, oneFontPDF(identityHFont(4), cmap, "BT /F1 12 Tf <000100020003> Tj ET"))
	if got := strings.TrimSpace(ex.Pages[0].Text); got != "1�3" {
		t.Fatalf("text = %q, want 1, U+FFFD, 3", got)
	}
	if len(ex.UndecodedPages) != 1 {
		t.Fatalf("UndecodedPages = %v, want [1]", ex.UndecodedPages)
	}
}

func TestPDFFonts_BFCharAndRangeKeepPairsAfterANonHexToken(t *testing.T) {
	cmap := testCMap("<0000> <FFFF>", "2 beginbfchar\n/a <0031>\n<0002> <0032>\nendbfchar\n"+
		"2 beginbfrange\n<0010> /x <0058>\n<0020> <0021> <0041>\nendbfrange\n")
	ex := extractTestPDF(t, oneFontPDF(identityHFont(4), cmap, "BT /F1 12 Tf <0002> Tj ET"))
	if got := strings.TrimSpace(ex.Pages[0].Text); got != "2" {
		t.Fatalf("text = %q, want 2", got)
	}
	if len(ex.UndecodedPages) != 0 {
		t.Fatalf("UndecodedPages = %v, want none", ex.UndecodedPages)
	}
	ex = extractTestPDF(t, oneFontPDF(identityHFont(4), cmap, "BT /F1 12 Tf <0021> Tj ET"))
	if got := strings.TrimSpace(ex.Pages[0].Text); got != "B" {
		t.Fatalf("text = %q, want B (the range after the bad entry)", got)
	}
}

func TestPDFFonts_PrivateUseCharactersAreUndecoded(t *testing.T) {
	cmap := testCMap("<0000> <FFFF>", "2 beginbfchar\n<0001> <F031>\n<0002> <F0B7>\nendbfchar\n")
	for code, want := range map[string]bool{"<0001>": true, "<0002>": false} {
		ex := extractTestPDF(t, oneFontPDF(identityHFont(4), cmap, "BT /F1 12 Tf "+code+" Tj ET"))
		if flagged := len(ex.UndecodedPages) > 0; flagged != want {
			t.Fatalf("%s: flagged = %v, want %v", code, flagged, want)
		}
	}
	// A plane 15 private-use character too.
	cmap = testCMap("<0000> <FFFF>", "1 beginbfchar\n<0001> <DB80DC31>\nendbfchar\n")
	ex := extractTestPDF(t, oneFontPDF(identityHFont(4), cmap, "BT /F1 12 Tf <0001> Tj ET"))
	if len(ex.UndecodedPages) != 1 {
		t.Fatalf("plane 15: UndecodedPages = %v, want [1]", ex.UndecodedPages)
	}
}

func TestPDFFonts_OldstyleDigitNamesReadAsDigits(t *testing.T) {
	font := "<< /Type /Font /Subtype /Type1 /BaseFont /Foo /Encoding << /Differences [49 /oneoldstyle /two.oldstyle /threeoldstyle] >> >>"
	ex := extractTestPDF(t, oneFontPDF(font, "", "BT /F1 12 Tf (123) Tj ET"))
	if got := strings.TrimSpace(ex.Pages[0].Text); got != "123" {
		t.Fatalf("text = %q, want 123", got)
	}
	if len(ex.UndecodedPages) != 0 {
		t.Fatalf("UndecodedPages = %v, want none", ex.UndecodedPages)
	}
}

func TestPDFFonts_GlyphNameVariants(t *testing.T) {
	font := "<< /Type /Font /Subtype /Type1 /BaseFont /Foo /Encoding << /Differences " +
		"[49 /two.tnum /three.lf /uni0034 /u0035 /uni00360037 /u1D7D9 /f_i /uniD800 /uni003] >> >>"
	// Codes 49 to 57 are '1' to '9'.
	for show, want := range map[string]string{
		"12345": "234567", // two.tnum three.lf uni0034 u0035 uni00360037
		"6":     "\U0001D7D9",
		"7":     "fi",
	} {
		ex := extractTestPDF(t, oneFontPDF(font, "", "BT /F1 12 Tf ("+show+") Tj ET"))
		if got := strings.TrimSpace(ex.Pages[0].Text); got != want || len(ex.UndecodedPages) != 0 {
			t.Fatalf("(%s): text = %q flagged %v, want %q clean", show, got, ex.UndecodedPages, want)
		}
	}
	for _, code := range []string{"8", "9"} { // uniD800 and uni003 are not names
		ex := extractTestPDF(t, oneFontPDF(font, "", "BT /F1 12 Tf ("+code+") Tj ET"))
		if len(ex.UndecodedPages) != 1 {
			t.Fatalf("code %s: UndecodedPages = %v, want [1]", code, ex.UndecodedPages)
		}
	}
}

func TestPDFFonts_SubsetFontWithDifferencesOnlyFlagsUncoveredCodes(t *testing.T) {
	font := "<< /Type /Font /Subtype /TrueType /BaseFont /ABCDEF+Arial /Encoding << /Type /Encoding /Differences [66 /B] >> >>"
	ex := extractTestPDF(t, oneFontPDF(font, "", "BT /F1 12 Tf (B) Tj ET"))
	if len(ex.UndecodedPages) != 0 {
		t.Fatalf("covered code flagged: %v", ex.UndecodedPages)
	}
	ex = extractTestPDF(t, oneFontPDF(font, "", "BT /F1 12 Tf (B1) Tj ET"))
	if got := strings.TrimSpace(ex.Pages[0].Text); got != "B1" {
		t.Fatalf("text = %q, want the text kept", got)
	}
	if len(ex.UndecodedPages) != 1 {
		t.Fatalf("UndecodedPages = %v, want [1]", ex.UndecodedPages)
	}
	// The same font, not a subset, is read as before.
	plain := strings.Replace(font, "ABCDEF+Arial", "Arial", 1)
	ex = extractTestPDF(t, oneFontPDF(plain, "", "BT /F1 12 Tf (B1) Tj ET"))
	if len(ex.UndecodedPages) != 0 {
		t.Fatalf("non-subset flagged: %v", ex.UndecodedPages)
	}
}

func TestPDFFonts_InlineImageDataRunsNoOperators(t *testing.T) {
	data := fontTestPDF("", []testPDFPage{{
		resources: "<< /Font << /F1 3 0 R /F2 5 0 R >> >>",
		content:   "BT /F1 12 Tf (a) Tj ET BI /W 1 /H 1 /BPC 8 /CS /G ID /F2 9 Tf Q EI BT (b) Tj ET",
	}},
		testPDFObj{3, helveticaFontObj},
		testPDFObj{5, "<< /Type /Font /Subtype /Type0 /BaseFont /ABCDEF+X /Encoding /Identity-H /DescendantFonts [] >>"},
	)
	ex := extractTestPDF(t, data)
	if got := strings.Join(strings.Fields(ex.Pages[0].Text), ""); got != "ab" {
		t.Fatalf("text = %q, want ab", got)
	}
	if len(ex.UndecodedPages) != 0 {
		t.Fatalf("UndecodedPages = %v, want none", ex.UndecodedPages)
	}
}

// An EI with no white space before it ends the image as a guess: the text after
// it is read, and the page is flagged, never a silent loss.
func TestPDFFonts_EIWithNoWhiteSpaceBeforeItEndsTheImageAndFlagsThePage(t *testing.T) {
	ex := extractTestPDF(t, oneFontPDF(helveticaFontObj, "", "BT /F1 12 Tf (a) Tj ET BI /W 1 /H 1 ID xyzEI BT (b) Tj ET"))
	if got := strings.Join(strings.Fields(ex.Pages[0].Text), ""); got != "ab" {
		t.Fatalf("text = %q, want ab", got)
	}
	if len(ex.UndecodedPages) != 1 {
		t.Fatalf("UndecodedPages = %v, want [1]", ex.UndecodedPages)
	}
}

func TestPDFFonts_PageEndingInsideAnImageIsFlagged(t *testing.T) {
	ex := extractTestPDF(t, oneFontPDF(helveticaFontObj, "", "BT /F1 12 Tf (a) Tj ET BI /W 1 /H 1 ID abc"))
	if len(ex.UndecodedPages) != 1 {
		t.Fatalf("UndecodedPages = %v, want [1]", ex.UndecodedPages)
	}
}

func TestPDFFonts_CodespaceRangesAreCapped(t *testing.T) {
	var sb strings.Builder
	for i := 0; i < 300; i++ {
		fmt.Fprintf(&sb, "<%04X> <%04X>\n", i*2, i*2)
	}
	body := "begincodespacerange\n" + sb.String() + "endcodespacerange\n"
	if _, err := parseToUnicodeBytes([]byte(body), 1000); err == nil {
		t.Fatal("300 codespace ranges: err = nil, want the cap")
	}
	body = "begincodespacerange\n" + sb.String()[:256*len("<0000> <0000>\n")] + "endcodespacerange\n"
	if _, err := parseToUnicodeBytes([]byte(body), 1000); err != nil {
		t.Fatalf("256 codespace ranges: %v", err)
	}
	// A non-hex end of a range is a skipped entry, and the next one is not shifted.
	m, err := parseToUnicodeBytes([]byte("begincodespacerange\n<00> /x <01> <02>\nendcodespacerange\n"), 10)
	if err != nil || len(m.space[1]) != 1 || m.space[1][0] != (codeSpan{1, 2}) {
		t.Fatalf("non-hex codespace: err %v, spans %v; want only <01> <02>", err, m.space)
	}
	// A code over four bytes still fails the map.
	if _, err := parseToUnicodeBytes([]byte("begincodespacerange\n<0000000000> <FFFFFFFFFF>\nendcodespacerange\n"), 10); err == nil {
		t.Fatal("five byte codespace: err = nil")
	}
}

func TestPDFFonts_CancelledContextStopsInsideAPage(t *testing.T) {
	content := "BT /F1 12 Tf ET " + strings.Repeat("q Q ", 5_000_000)
	path := writeTestFile(t, t.TempDir(), "long.pdf", oneFontPDF(helveticaFontObj, "", content))
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := extractPDF(ctx, path)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v after %v, want the deadline", err, time.Since(start))
	}
}

func TestPDFFonts_FontsSharingOneHugeEncodingAreFast(t *testing.T) {
	var diff strings.Builder
	diff.WriteString("<< /Type /Encoding /Differences [0")
	for diff.Len() < 1<<20 {
		diff.WriteString(" /g1 /g2 /g3 /g4 /g5 /g6 /g7 /g8")
	}
	diff.WriteString("] >>")
	extra := []testPDFObj{{3000, diff.String()}}
	var fonts, content strings.Builder
	fonts.WriteString("<< /Font << ")
	for n := 0; n < 400; n++ {
		fmt.Fprintf(&fonts, "/F%d %d 0 R ", n, 3001+n)
		extra = append(extra, testPDFObj{3001 + n,
			fmt.Sprintf("<< /Type /Font /Subtype /Type1 /BaseFont /Font%d /Encoding 3000 0 R >>", n)})
		fmt.Fprintf(&content, "/F%d 12 Tf (x) Tj ", n)
	}
	fonts.WriteString(">> >>")
	data := fontTestPDF("", []testPDFPage{{resources: fonts.String(), content: "BT " + content.String() + "ET"}}, extra...)
	path := writeTestFile(t, t.TempDir(), "shared.pdf", data)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	ex, err := extractPDF(context.Background(), path)
	d := time.Since(start)
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatal(err)
	}
	if d > 2*time.Second {
		t.Fatalf("took %v", d)
	}
	if grew := after.TotalAlloc - before.TotalAlloc; grew > 100<<20 {
		t.Fatalf("allocated %d MB", grew>>20)
	}
	if len(ex.UndecodedPages) != 1 { // an Encoding that big is not trusted
		t.Fatalf("UndecodedPages = %v, want [1]", ex.UndecodedPages)
	}
}

func TestPDFFonts_FontsWhoseEncodingsPrintAlikeAreNotShared(t *testing.T) {
	// /one#20#2Ftwo is one name; /one /two are two. Both print as "/one /two".
	data := fontTestPDF("", []testPDFPage{
		{resources: "<< /Font << /F1 3 0 R >> >>", content: "BT /F1 12 Tf (1) Tj ET"},
		{resources: "<< /Font << /F1 5 0 R >> >>", content: "BT /F1 12 Tf (1) Tj ET"},
	},
		testPDFObj{3, "<< /Type /Font /Subtype /Type1 /BaseFont /Foo /Encoding << /Differences [49 /one /two] >> >>"},
		testPDFObj{5, "<< /Type /Font /Subtype /Type1 /BaseFont /Foo /Encoding << /Differences [49 /one#20#2Ftwo] >> >>"},
	)
	ex := extractTestPDF(t, data)
	if len(ex.UndecodedPages) != 1 || ex.UndecodedPages[0] != 2 {
		t.Fatalf("UndecodedPages = %v, want [2]", ex.UndecodedPages)
	}
}

func TestPDFFonts_UnopenableToUnicodeKeepsTheEncodingsTextAndFlags(t *testing.T) {
	font := "<< /Type /Font /Subtype /TrueType /BaseFont /Arial /Encoding /WinAnsiEncoding /ToUnicode 4 0 R >>"
	for name, dict := range map[string]string{
		"unsupported filter": "/Filter /NoSuchFilter",
		"damaged flate":      "/Filter /FlateDecode",
	} {
		t.Run(name, func(t *testing.T) {
			data := fontTestPDF("", []testPDFPage{{resources: "<< /Font << /F1 3 0 R >> >>", content: `BT /F1 12 Tf (caf\351) Tj ET`}},
				testPDFObj{3, font}, testPDFObj{4, testPDFStream(dict, "this is not a cmap")})
			ex := extractTestPDF(t, data)
			if got := strings.TrimSpace(ex.Pages[0].Text); got != "café" {
				t.Fatalf("text = %q, want café", got)
			}
			if len(ex.UndecodedPages) != 1 {
				t.Fatalf("UndecodedPages = %v, want [1]", ex.UndecodedPages)
			}
		})
	}
}

func TestPDFFonts_ExtGStateFontFlagsThePage(t *testing.T) {
	res := "<< /Font << /F1 3 0 R >> /ExtGState << /G1 << /Type /ExtGState /Font [3 0 R 12] >> /G2 << /Type /ExtGState /CA 1 >> >> >>"
	for gs, want := range map[string]bool{"/G1 gs": true, "/G2 gs": false} {
		data := fontTestPDF("", []testPDFPage{{resources: res, content: "BT /F1 12 Tf " + gs + " (abc) Tj ET"}},
			testPDFObj{3, helveticaFontObj})
		ex := extractTestPDF(t, data)
		if flagged := len(ex.UndecodedPages) > 0; flagged != want {
			t.Fatalf("%s: flagged = %v, want %v", gs, flagged, want)
		}
	}
}

func TestPDFFonts_UndecodablePDFNeedsOCR(t *testing.T) {
	// Documents sends a PDF with no readable text to OCR, as it does a scan.
	ex := extractTestPDF(t, oneFontPDF(
		"<< /Type /Font /Subtype /Type0 /BaseFont /ABCDEF+Arial /Encoding /Identity-H /DescendantFonts [] >>",
		"", "BT /F1 12 Tf <0014001500160017> Tj ET"))
	if !ex.NeedsOCR {
		t.Fatalf("NeedsOCR = false, want true (UndecodedPages %v)", ex.UndecodedPages)
	}
}

// brokenPageTreePDF has page 1 and 3 (or 4) readable and a damaged node between.
func brokenTreePDF(kids, count string, extra ...testPDFObj) []byte {
	objs := []testPDFObj{
		{1, "<< /Type /Catalog /Pages 2 0 R >>"},
		{2, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %s >>", kids, count)},
		{3, helveticaFontObj},
		{10, "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 3 0 R >> >> /Contents 11 0 R >>"},
		{11, testPDFStream("", "BT /F1 12 Tf (first) Tj ET")},
		{12, "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 3 0 R >> >> /Contents 13 0 R >>"},
		{13, testPDFStream("", "BT /F1 12 Tf (last) Tj ET")},
		{4, "<< ((( endobj"},
	}
	return assembleTestPDF(append(objs, extra...))
}

func TestPDFPageTree_DamagedLeafLosesOnlyItsOwnPage(t *testing.T) {
	ex := extractTestPDF(t, brokenTreePDF("10 0 R 4 0 R 12 0 R", "3"))
	if fmt.Sprint(ex.FailedPages) != "[2]" || len(ex.Pages) != 2 {
		t.Fatalf("failed %v, %d pages; want [2] and 2", ex.FailedPages, len(ex.Pages))
	}
	if ex.Pages[0].Number != 1 || ex.Pages[1].Number != 3 || !strings.Contains(ex.Pages[1].Text, "last") {
		t.Fatalf("pages = %+v, want 1 and 3 with the last text on 3", ex.Pages)
	}
}

func TestPDFPageTree_DamagedSubtreeTakesItsCount(t *testing.T) {
	// Node 5 is readable but its /Kids is a damaged object: its 2 pages fail.
	ex := extractTestPDF(t, brokenTreePDF("10 0 R 5 0 R 12 0 R", "4",
		testPDFObj{5, "<< /Type /Pages /Parent 2 0 R /Count 2 /Kids 4 0 R >>"}))
	if fmt.Sprint(ex.FailedPages) != "[2 3]" || len(ex.Pages) != 2 || ex.Pages[1].Number != 4 {
		t.Fatalf("failed %v, pages %+v; want [2 3] and pages 1 and 4", ex.FailedPages, ex.Pages)
	}
	// An implausible count takes one number.
	ex = extractTestPDF(t, brokenTreePDF("10 0 R 5 0 R 12 0 R", "3",
		testPDFObj{5, "<< /Type /Pages /Parent 2 0 R /Count 99999 /Kids 4 0 R >>"}))
	if fmt.Sprint(ex.FailedPages) != "[2]" || len(ex.Pages) != 2 || ex.Pages[1].Number != 3 {
		t.Fatalf("failed %v, pages %+v; want [2] and pages 1 and 3", ex.FailedPages, ex.Pages)
	}
}
