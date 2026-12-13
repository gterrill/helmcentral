package main

import (
	"context"
	"fmt"
	"math/rand"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Tests for the PDF reader's hardening pass: page numbering, memory, inline
// images, damaged graphics state, text that counts, symbol fonts and codespaces.

// damagedObj is a body the library panics on when something resolves it.
const damagedObj = "<< ((( endobj"

// ── Page tree ─────────────────────────────────────────────────────────────

func TestPDFPageTree_KidsMissingOrNotAnArrayFailsWithItsCount(t *testing.T) {
	// Root /Count 3: A holds two pages it cannot show, B holds the third.
	for name, a := range map[string]string{
		"kids is a free object": "<< /Type /Pages /Parent 2 0 R /Count 2 /Kids 99 0 R >>",
		"kids is a name":        "<< /Type /Pages /Parent 2 0 R /Count 2 /Kids /None >>",
		"no kids":               "<< /Type /Pages /Parent 2 0 R /Count 2 >>",
		"kids is empty":         "<< /Type /Pages /Parent 2 0 R /Count 2 /Kids [] >>",
	} {
		t.Run(name, func(t *testing.T) {
			ex := extractTestPDF(t, assembleTestPDF([]testPDFObj{
				{1, "<< /Type /Catalog /Pages 2 0 R >>"},
				{2, "<< /Type /Pages /Kids [5 0 R 12 0 R] /Count 3 >>"},
				{3, helveticaFontObj},
				{5, a},
				{12, "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 3 0 R >> >> /Contents 13 0 R >>"},
				{13, testPDFStream("", "BT /F1 12 Tf (third) Tj ET")},
			}))
			if fmt.Sprint(ex.FailedPages) != "[1 2]" {
				t.Fatalf("FailedPages = %v, want [1 2]", ex.FailedPages)
			}
			if len(ex.Pages) != 1 || ex.Pages[0].Number != 3 || !strings.Contains(ex.Pages[0].Text, "third") {
				t.Fatalf("pages = %+v, want only page 3 with its text", ex.Pages)
			}
		})
	}
}

func TestPDFPageTree_EmptySubtreeWithNoCountTakesNoNumber(t *testing.T) {
	ex := extractTestPDF(t, assembleTestPDF([]testPDFObj{
		{1, "<< /Type /Catalog /Pages 2 0 R >>"},
		{2, "<< /Type /Pages /Kids [5 0 R 12 0 R] /Count 1 >>"},
		{3, helveticaFontObj},
		{5, "<< /Type /Pages /Parent 2 0 R /Count 0 /Kids [] >>"},
		{12, "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 3 0 R >> >> /Contents 13 0 R >>"},
		{13, testPDFStream("", "BT /F1 12 Tf (only) Tj ET")},
	}))
	if len(ex.FailedPages) != 0 || len(ex.Pages) != 1 || !strings.Contains(ex.Pages[0].Text, "only") {
		t.Fatalf("failed %v, pages %+v; want page 1 with its text", ex.FailedPages, ex.Pages)
	}
}

func TestPDFPageTree_PagesAreNotAllHeldInMemory(t *testing.T) {
	// One page object of about 1 MB listed 100 times: held whole, each would
	// stay in memory until the walk ended (about 12 MB parsed each).
	junk := strings.Repeat("0 ", 500_000)
	kids := strings.Repeat("10 0 R ", 100)
	path := writeTestFile(t, t.TempDir(), "big-pages.pdf", assembleTestPDF([]testPDFObj{
		{1, "<< /Type /Catalog /Pages 2 0 R >>"},
		{2, "<< /Type /Pages /Kids [" + kids + "] /Count 100 >>"},
		{10, "<< /Type /Page /Parent 2 0 R /Junk [" + junk + "] >>"},
	}))
	var peak atomic.Uint64
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		var m runtime.MemStats
		for {
			select {
			case <-stop:
				return
			case <-time.After(2 * time.Millisecond):
				runtime.ReadMemStats(&m)
				if m.HeapAlloc > peak.Load() {
					peak.Store(m.HeapAlloc)
				}
			}
		}
	}()
	runtime.GC()
	ex, err := extractPDF(context.Background(), path)
	close(stop)
	<-done
	if err != nil {
		t.Fatal(err)
	}
	if ex.PageCount != 100 {
		t.Fatalf("PageCount = %d, want 100", ex.PageCount)
	}
	if mb := peak.Load() >> 20; mb > 400 {
		t.Fatalf("heap peaked at %d MB: the walk keeps its pages", mb)
	}
}

func TestPDFPageTree_WalkStopsWhenTheContextIsCancelled(t *testing.T) {
	kids := strings.Repeat("10 0 R ", 1500)
	path := writeTestFile(t, t.TempDir(), "many-pages.pdf", assembleTestPDF([]testPDFObj{
		{1, "<< /Type /Catalog /Pages 2 0 R >>"},
		{2, "<< /Type /Pages /Kids [" + kids + "] /Count 1500 >>"},
		{10, "<< /Type /Page /Parent 2 0 R >>"},
	}))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := extractPDF(ctx, path); err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Fatalf("err = %v, want the cancellation", err)
	}
}

// ── Inline images ─────────────────────────────────────────────────────────

func TestPDFFonts_InlineImageWithParenthesesAndAnglesInItsData(t *testing.T) {
	cases := map[string]string{
		"open paren then close paren in the next image": "BT /F1 12 Tf (first) Tj ET BI /W 1 /H 1 /BPC 8 /CS /G ID \x00(\xff EI BT /F1 12 Tf (second) Tj ET BI /W 1 /H 1 /BPC 8 /CS /G ID x) EI",
		"stray close paren":                             "BT /F1 12 Tf (first) Tj ET BI /W 1 /H 1 /BPC 8 /CS /G ID a ) b EI BT /F1 12 Tf (second) Tj ET",
		"stray angle":                                   "BT /F1 12 Tf (first) Tj ET BI /W 1 /H 1 /BPC 8 /CS /G ID a > b EI BT /F1 12 Tf (second) Tj ET",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			ex := extractTestPDF(t, oneFontPDF(helveticaFontObj, "", content))
			if len(ex.FailedPages) != 0 || len(ex.UndecodedPages) != 0 {
				t.Fatalf("failed %v, undecoded %v; want a clean page", ex.FailedPages, ex.UndecodedPages)
			}
			if got := strings.Join(strings.Fields(ex.Pages[0].Text), " "); !strings.Contains(got, "first") || !strings.Contains(got, "second") {
				t.Fatalf("text = %q, want first and second", got)
			}
		})
	}
}

func TestPDFFonts_InlineImageNeverLosesTextSilently(t *testing.T) {
	rng := rand.New(rand.NewSource(20261214))
	delims := []byte("()<>\\/[]{}%\x00\r\n \x80\xff")
	for trial := 0; trial < 400; trial++ {
		data := make([]byte, rng.Intn(300))
		for i := range data {
			if trial%2 == 0 {
				data[i] = byte(rng.Intn(256))
			} else {
				data[i] = delims[rng.Intn(len(delims))]
			}
		}
		content := "BT /F1 12 Tf (first) Tj ET\nBI /W 8 /H 8 /BPC 8 /CS /G ID " + string(data) + "\nEI\nBT /F1 12 Tf (second) Tj ET"
		path := writeTestFile(t, t.TempDir(), "image.pdf", oneFontPDF(helveticaFontObj, "", content))
		ex, err := extractPDF(context.Background(), path)
		if err != nil {
			continue // the page failed, and it was said so
		}
		text := ex.Pages
		flagged := len(ex.UndecodedPages) > 0 || len(ex.FailedPages) > 0
		if flagged {
			continue
		}
		if len(text) != 1 || !strings.Contains(text[0].Text, "first") || !strings.Contains(text[0].Text, "second") {
			t.Fatalf("trial %d (data %q): text %+v lost silently", trial, data, text)
		}
	}
}

func TestPDFFonts_ImageThatNeverEndsIsStillFlagged(t *testing.T) {
	ex := extractTestPDF(t, oneFontPDF(helveticaFontObj, "", "BT /F1 12 Tf (a) Tj ET BI /W 1 /H 1 ID (abc"))
	if len(ex.UndecodedPages) != 1 {
		t.Fatalf("UndecodedPages = %v, want [1]", ex.UndecodedPages)
	}
}

// ── Damaged graphics state ────────────────────────────────────────────────

func TestPDFFonts_DamagedGraphicsStateFlagsThePageAndKeepsItsText(t *testing.T) {
	cases := map[string]struct{ resources, content string }{
		"gs names a damaged state": {
			"<< /Font << /F1 3 0 R >> /ExtGState << /G1 4 0 R >> >>",
			"BT /F1 12 Tf (abc) Tj ET /G1 gs",
		},
		"ExtGState is damaged": {
			"<< /Font << /F1 3 0 R >> /ExtGState 4 0 R >>",
			"BT /F1 12 Tf (abc) Tj ET /G1 gs",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ex := extractTestPDF(t, fontTestPDF("", []testPDFPage{{resources: tc.resources, content: tc.content}},
				testPDFObj{3, helveticaFontObj}, testPDFObj{4, damagedObj}))
			if len(ex.FailedPages) != 0 {
				t.Fatalf("FailedPages = %v (%s): the page's text was lost", ex.FailedPages, ex.FirstPageErr)
			}
			if !strings.Contains(ex.Pages[0].Text, "abc") {
				t.Fatalf("text = %q, want abc", ex.Pages[0].Text)
			}
			if fmt.Sprint(ex.UndecodedPages) != "[1]" {
				t.Fatalf("UndecodedPages = %v, want [1]", ex.UndecodedPages)
			}
		})
	}
}

func TestPDFFonts_DamagedResourcesFlagThePageAndDoNotFailIt(t *testing.T) {
	for name, res := range map[string]string{
		"resources":  "4 0 R",
		"font dict":  "<< /Font 4 0 R >>",
		"font entry": "<< /Font << /F1 4 0 R >> >>",
	} {
		t.Run(name, func(t *testing.T) {
			ex := extractTestPDF(t, fontTestPDF("", []testPDFPage{{resources: res, content: "BT /F1 12 Tf (abc) Tj ET"}},
				testPDFObj{4, damagedObj}))
			if len(ex.FailedPages) != 0 {
				t.Fatalf("FailedPages = %v (%s)", ex.FailedPages, ex.FirstPageErr)
			}
			if fmt.Sprint(ex.UndecodedPages) != "[1]" {
				t.Fatalf("UndecodedPages = %v, want [1]", ex.UndecodedPages)
			}
		})
	}
}

// ── Text that counts ──────────────────────────────────────────────────────

func TestPDFExtract_ReplacementCharactersDoNotCountAsText(t *testing.T) {
	// An Identity-H font whose map lacks the code shown: one U+FFFD for each.
	tu := testCMap("<0000> <FFFF>", "1 beginbfchar\n<0001> <0041>\nendbfchar\n")
	ex := extractTestPDF(t, oneFontPDF(identityHFont(4), tu, "BT /F1 12 Tf <"+strings.Repeat("0FFF", 80)+"> Tj ET"))
	if got := strings.Count(ex.Pages[0].Text, "�"); got != 80 {
		t.Fatalf("page holds %d U+FFFD, want 80", got)
	}
	if !ex.NeedsOCR {
		t.Fatal("NeedsOCR = false: 80 U+FFFD are 240 bytes and passed as readable text")
	}
}

func TestDocumentNeedsOCR_ReplacementCharactersDoNotCount(t *testing.T) {
	fffd := strings.Repeat("�", 80)
	if !documentNeedsOCR(document{Markdown: fffd, PageCount: 1}) {
		t.Fatal("80 U+FFFD on one page passed as readable text")
	}
	if documentNeedsOCR(document{Markdown: strings.Repeat("a", 120), PageCount: 1}) {
		t.Fatal("120 letters counted as a scan")
	}
	if documentNeedsOCR(document{Markdown: strings.Repeat("a", 120) + fffd, PageCount: 1}) {
		t.Fatal("readable text beside U+FFFD counted as a scan")
	}
}

// ── ZapfDingbats and Symbol ───────────────────────────────────────────────

func TestPDFFonts_SymbolFontsWithoutToUnicodeAreUndecoded(t *testing.T) {
	for _, base := range []string{
		"ZapfDingbats", "ABCDEF+ZapfDingbats", "ZapfDingbatsITC", "ITCZapfDingbats", "Symbol", "SymbolMT",
		"ABCDEF+Symbol", "Wingdings-Regular", "Wingdings", "Webdings", "OpenSymbol", "StandardSymL",
	} {
		t.Run(base, func(t *testing.T) {
			font := fmt.Sprintf("<< /Type /Font /Subtype /Type1 /BaseFont /%s >>", base)
			ex := extractTestPDF(t, oneFontPDF(font, "", "BT /F1 12 Tf (4) Tj ET"))
			if fmt.Sprint(ex.UndecodedPages) != "[1]" {
				t.Fatalf("a tick shown as %q was not flagged (UndecodedPages %v)", strings.TrimSpace(ex.Pages[0].Text), ex.UndecodedPages)
			}
		})
	}
}

func TestPDFFonts_SymbolFontCodesNamedByDifferencesAreTrusted(t *testing.T) {
	for _, base := range []string{"ZapfDingbats", "ABCDEF+ZapfDingbats"} {
		font := fmt.Sprintf("<< /Type /Font /Subtype /Type1 /BaseFont /%s /Encoding << /Differences [52 /uni2713] >> >>", base)
		ex := extractTestPDF(t, oneFontPDF(font, "", "BT /F1 12 Tf (4) Tj ET"))
		if got := strings.TrimSpace(ex.Pages[0].Text); got != "✓" || len(ex.UndecodedPages) != 0 {
			t.Fatalf("%s: text %q, undecoded %v; want a tick, clean", base, got, ex.UndecodedPages)
		}
		ex = extractTestPDF(t, oneFontPDF(font, "", "BT /F1 12 Tf (5) Tj ET"))
		if len(ex.UndecodedPages) != 1 {
			t.Fatalf("%s: code 53 is not in Differences, UndecodedPages = %v", base, ex.UndecodedPages)
		}
	}
}

func TestPDFFonts_SymbolFontWithAToUnicodeIsTrusted(t *testing.T) {
	font := "<< /Type /Font /Subtype /Type1 /BaseFont /ZapfDingbats /ToUnicode 4 0 R >>"
	cmap := testCMap("<00> <FF>", "1 beginbfchar\n<34> <2713>\nendbfchar\n")
	ex := extractTestPDF(t, oneFontPDF(font, cmap, "BT /F1 12 Tf (4) Tj ET"))
	if got := strings.TrimSpace(ex.Pages[0].Text); got != "✓" || len(ex.UndecodedPages) != 0 {
		t.Fatalf("text %q, undecoded %v; want a tick, clean", got, ex.UndecodedPages)
	}
}

// ── Codespace ─────────────────────────────────────────────────────────────

func TestPDFFonts_MismatchedCodespaceEntryIsSkipped(t *testing.T) {
	bf, hex := identityHText("Hello")
	for name, space := range map[string]string{
		"only a mismatched entry":  "<00> <FFFF>",
		"a mismatched and a good":  "<00> <FFFF>\n<0000> <FFFF>",
		"a good and a mismatched":  "<0000> <FFFF>\n<00> <FFFF>",
		"a non-hex end of a range": "<00> /x\n<0000> <FFFF>",
	} {
		t.Run(name, func(t *testing.T) {
			ex := extractTestPDF(t, oneFontPDF(identityHFont(4), testCMap(space, bf), "BT /F1 12 Tf "+hex+" Tj ET"))
			if got := strings.TrimSpace(ex.Pages[0].Text); got != "Hello" || len(ex.UndecodedPages) != 0 {
				t.Fatalf("text %q, undecoded %v; want Hello, clean", got, ex.UndecodedPages)
			}
		})
	}
}

func TestPDFFonts_NoUsableCodespaceTakesTheCodeLengthFromTheMap(t *testing.T) {
	// Codes of one byte throughout.
	cmap := testCMap("<00> <FFFF>", "2 beginbfchar\n<41> <0048>\n<42> <0069>\nendbfchar\n")
	ex := extractTestPDF(t, oneFontPDF(identityHFont(4), cmap, "BT /F1 12 Tf <4142> Tj ET"))
	if got := strings.TrimSpace(ex.Pages[0].Text); got != "Hi" || len(ex.UndecodedPages) != 0 {
		t.Fatalf("text %q, undecoded %v; want Hi, clean", got, ex.UndecodedPages)
	}
	// Codes of two lengths: nothing says where one ends.
	cmap = testCMap("<00> <FFFF>", "2 beginbfchar\n<41> <0048>\n<0042> <0069>\nendbfchar\n")
	ex = extractTestPDF(t, oneFontPDF(identityHFont(4), cmap, "BT /F1 12 Tf <41420042> Tj ET"))
	if fmt.Sprint(ex.UndecodedPages) != "[1]" || strings.TrimSpace(strings.ReplaceAll(ex.Pages[0].Text, "�", "")) != "" {
		t.Fatalf("text %q, undecoded %v; want the font undecodable", ex.Pages[0].Text, ex.UndecodedPages)
	}
}
