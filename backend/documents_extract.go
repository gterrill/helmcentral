package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/ledongthuc/pdf"
)

// maxTextExtractBytes caps how large a text-family file (text/plain,
// text/markdown, text/csv, application/json) extractDocumentText will read
// into memory. A file over the cap is a hard error (AGENTS.md's fallback
// policy: fail fast rather than silently truncate a document and index only
// part of it).
const maxTextExtractBytes = 20 * 1024 * 1024 // 20 MB

// maxPDFPages caps how many pages extractDocumentText will read from a PDF.
// A PDF that declares more pages than this fails outright rather than
// spending minutes walking a pathological file.
const maxPDFPages = 2000

// maxPDFExtractedTextBytes caps the cumulative extracted text accumulated
// across every page of one PDF - mirrors maxTextExtractBytes's cap on a
// text-family file's input size, but this one bounds output, not input.
// github.com/ledongthuc/pdf decompresses a PDF content stream (very often
// flate-compressed) and tokenises it lazily as it goes, and Page.GetPlainText
// accumulates every Tj/TJ operand into its own unbounded buffer with no
// limit of its own - a content stream only a few KB compressed can expand to
// hundreds of MB or more (measured in testing: a 3 KB compressed stream of
// repeated "(AAAA...)Tj" expanded to 660 KB of text; scaled up, that's a
// multi-GB allocation, and Go treats an out-of-memory condition as fatal -
// no defer or recover catches it). See extractPageText for where this is
// actually enforced: checked as text accumulates, not after the page has
// already finished decompressing.
const maxPDFExtractedTextBytes = 20 * 1024 * 1024 // 20 MB, matches maxTextExtractBytes

// errPDFTextBudgetExceeded is the exact value extractPageText panics with
// the moment its shared budget (maxPDFExtractedTextBytes) is exceeded.
// extractPDFPage's recover turns it into a returned error like any other
// page-level panic, but extractPDF's loop checks for this specific value
// (errors.Is) so it can fail the whole document immediately rather than
// treating a blown text budget as an ordinary single-page failure that the
// rest of the document should keep going past.
var errPDFTextBudgetExceeded = errors.New("pdf text extraction exceeded the maximum accumulated text budget")

// pdfNeedsOCRAvgCharsPerPage is the average trimmed-characters-per-page
// threshold below which a PDF's text layer is considered too thin to trust
// (e.g. a scanned page with only a handful of OCR'd header characters) and
// extractDocumentText flags NeedsOCR instead.
const pdfNeedsOCRAvgCharsPerPage = 100

// textExtensionMIME refines an http.DetectContentType result of
// "text/plain*" using nothing but a fixed, lowercase-extension lookup - no
// mime.TypeByExtension, which depends on /etc/mime.types and has nothing to
// read on Alpine. An extension not in this map means the file is kept as
// application/octet-stream (indexed with no text) rather than guessed at.
var textExtensionMIME = map[string]string{
	".md":       "text/markdown",
	".markdown": "text/markdown",
	".csv":      "text/csv",
	".json":     "application/json",
	".txt":      "text/plain",
	".log":      "text/plain",
	".nmea":     "text/plain",
	".gpx":      "text/plain",
}

// textMIMETypes is the set of MIME strings detectDocumentMIME can produce
// that extractDocumentText treats as plain text: read whole, validated as
// UTF-8, no page structure.
var textMIMETypes = map[string]bool{
	"text/plain":       true,
	"text/markdown":    true,
	"text/csv":         true,
	"application/json": true,
}

// detectDocumentMIME classifies an uploaded file from its first bytes (head)
// and its filename. http.DetectContentType alone decides the binary formats
// it already recognises correctly (pdf/jpeg/png/gif/webp); everything it
// calls "text/plain" is refined by textExtensionMIME because the sniffer
// itself can't tell a CSV from an NMEA log from a plain log file. HEIC/HEIF
// are special-cased on extension alone: Go's sniffer has no signature for
// them at all, so they'd otherwise always fall through to octet-stream.
// Anything else - including a text/plain sniff whose extension isn't in the
// fixed map - is application/octet-stream: indexed with no local text,
// never guessed at.
func detectDocumentMIME(head []byte, filename string) string {
	ext := strings.ToLower(filepath.Ext(filename))

	if ext == ".heic" || ext == ".heif" {
		return "image/heic"
	}

	sniffed := http.DetectContentType(head)
	switch {
	case strings.HasPrefix(sniffed, "application/pdf"):
		return "application/pdf"
	case strings.HasPrefix(sniffed, "image/jpeg"):
		return "image/jpeg"
	case strings.HasPrefix(sniffed, "image/png"):
		return "image/png"
	case strings.HasPrefix(sniffed, "image/gif"):
		return "image/gif"
	case strings.HasPrefix(sniffed, "image/webp"):
		return "image/webp"
	}

	if strings.HasPrefix(sniffed, "text/plain") {
		if mt, ok := textExtensionMIME[ext]; ok {
			return mt
		}
	}

	return "application/octet-stream"
}

// extractedPage is one page's worth of extracted text, 1-indexed to match
// how PDF viewers and the rest of the document store (page_start/page_end)
// number pages.
type extractedPage struct {
	Number int
	Text   string
}

// extractedDocument is extractDocumentText's result: per-page text when the
// source has real pages (PDFs), a flattened Markdown/text view used both for
// non-paged chunking and for B4's enrichment prompt, and whether the local
// text is thin enough that Mate's OCR should be offered. FailedPages and
// FirstPageErr surface a partial PDF failure (some but not all pages)
// rather than letting it disappear silently: extractPDF used to just skip a
// failed page's text and move on, which meant a page's worth of missing
// text never showed up anywhere the operator could see it (found in B2
// review, addressed in B4 - documents_indexer.go writes FailedPages/
// FirstPageErr to documents.error so it stays visible even once the
// document reaches indexed).
type extractedDocument struct {
	Pages     []extractedPage
	PageCount int
	Markdown  string
	NeedsOCR  bool

	// FailedPages holds the 1-indexed page numbers extractPDFPage could not
	// read, in ascending order. Empty for every non-PDF source and for a
	// PDF whose pages all extracted cleanly.
	FailedPages []int
	// FirstPageErr is the first failed page's own error text (extractPDF's
	// firstErr, already page-numbered and path-qualified). Empty exactly
	// when FailedPages is empty.
	FirstPageErr string

	// UndecodedPages holds the 1-indexed pages where a shown code had no
	// Unicode mapping, or where the text holds U+FFFD or a control character
	// other than tab and line breaks. The text on those pages may be missing
	// or wrong, so they are the pages a later OCR pass should read instead.
	// The Inbox invoice read sends none of a PDF that has any. Empty for every
	// non-PDF source.
	UndecodedPages []int
}

// extractDocumentText extracts whatever local, non-paid text it can from the
// file at path, dispatching purely on mime (as produced by
// detectDocumentMIME). It never calls out to Mate or any other paid
// service - that's B4's enrich stage, gated on operator consent.
func extractDocumentText(ctx context.Context, path, mimeType string) (extractedDocument, error) {
	switch {
	case textMIMETypes[mimeType]:
		return extractTextFile(path, mimeType)
	case mimeType == "application/pdf":
		return extractPDF(ctx, path)
	case strings.HasPrefix(mimeType, "image/"):
		return extractedDocument{NeedsOCR: true}, nil
	default:
		// application/octet-stream, and anything else detectDocumentMIME
		// didn't recognise: no local text, and nothing Mate's OCR could
		// usefully do with it either.
		return extractedDocument{}, nil
	}
}

// extractTextFile reads path whole (capped at maxTextExtractBytes - an
// oversized file is an error, never a silent truncation) and sanitises it to
// valid UTF-8. For mimeType "text/markdown" it also strips a leading YAML
// frontmatter block (stripLeadingYAMLFrontmatter below) before the text
// ever reaches chunking: without this, every note's first FTS5 chunk would
// open with "id: 0f3b…", and search would rank a query on that opaque UUID
// above a query on what the note actually says. This changes behaviour for
// any already-uploaded .md file that happens to carry its own frontmatter -
// intended, and named in this change's own commit (plan §1's "One
// existing-behaviour change to flag").
func extractTextFile(path, mimeType string) (extractedDocument, error) {
	info, err := os.Stat(path)
	if err != nil {
		return extractedDocument{}, fmt.Errorf("stat text file: %w", err)
	}
	if info.Size() > maxTextExtractBytes {
		// No path here: this error is stored verbatim on documents.error and
		// shown to the operator (Documents list / Details page) - the
		// on-disk storage path (filepath.Join(documentsDirPath(),
		// doc.SHA256)) means nothing to them and isn't even the document's
		// own filename, which the UI already shows separately.
		return extractedDocument{}, fmt.Errorf("text file is %d bytes, over the %d byte cap", info.Size(), maxTextExtractBytes)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		return extractedDocument{}, fmt.Errorf("read text file: %w", err)
	}

	text := strings.ToValidUTF8(string(raw), "")
	if mimeType == "text/markdown" {
		text = stripLeadingYAMLFrontmatter(text)
	}
	return extractedDocument{Markdown: text}, nil
}

// stripLeadingYAMLFrontmatter removes a leading "---"-fenced YAML block
// from text, structurally only - it never validates the YAML between the
// fences, because this function's only job is to keep frontmatter bytes
// out of what gets indexed as searchable body text, not to validate a
// note's shape (that's parseNoteFile's job, notes_format.go, and it is
// deliberately stricter). A leading "---" with no closing "---" line is
// left alone: that is an ordinary Markdown horizontal rule opening the
// document, not a frontmatter fence, and stripping it would silently eat
// the first paragraph of every plain markdown file that happens to start
// with one.
func stripLeadingYAMLFrontmatter(text string) string {
	_, body, ok := splitFrontmatterFence(text)
	if !ok {
		return text
	}
	return body
}

// extractPDF extracts text from a PDF one page at a time via
// github.com/ledongthuc/pdf, the one pure-Go PDF text library chosen for
// this project (ADR 0106): CGO stays off for the armv7 build, so a
// cgo-backed renderer was never an option. Failures are handled at four
// levels: opening the reader itself is wrapped in a recover (belt-and-braces
// alongside the library's own internal recover in NewReaderEncrypted); the
// page count is read via readPDFPageCount, which has its own recover
// (NumPage() is the first call that actually walks the lazily-resolved page
// tree, and can panic just like Open can - see that function's doc comment)
// and explicitly rejects a negative /Count rather than letting it reach the
// page slice's capacity below; each page's text extraction runs behind
// extractPDFPage's own recover so one malformed page can't take down the
// whole document; and a document-wide extracted-text budget
// (maxPDFExtractedTextBytes, enforced in extractPageText) stops a
// flate-bomb content stream from being decompressed into gigabytes before
// anything notices. The document as a whole only fails if every page
// failed, or if the text budget was blown partway through; an ordinary
// partial page failure just means that page contributes no text and the
// rest of the document proceeds.
func extractPDF(ctx context.Context, path string) (extractedDocument, error) {
	f, reader, err := openPDFReader(path)
	if err != nil {
		return extractedDocument{}, err
	}
	defer f.Close()

	numPages, err := readPDFPageCount(reader)
	if err != nil {
		return extractedDocument{}, err
	}
	if numPages > maxPDFPages {
		// No path in any of extractPDF's errors below (or openPDFReader's/
		// readPDFPageCount's) - every one of them can end up stored verbatim
		// on documents.error and shown to the operator; see extractTextFile's
		// matching comment above for why the on-disk storage path has no
		// place in that message.
		return extractedDocument{}, fmt.Errorf("pdf declares %d pages, over the %d page cap", numPages, maxPDFPages)
	}

	fonts := newPDFFontCache()
	pages := make([]extractedPage, 0, min(numPages, 4096))
	var firstErr error
	var failedPages, undecodedPages []int
	// extractedTextBudget is a running total of extracted-text bytes shared
	// across every page below (extractPDFPage takes a pointer to it) - a
	// document-wide cap, not a per-page one, because /Contents can be one
	// indirect object several pages share, and a per-page-only cap would let
	// the same bomb detonate again on every page that references it.
	var extractedTextBudget int64

	// readPage reads page i, which the walk hands over as it reaches it. A
	// page the walk gave no page for is a failed page with pageErr's reason.
	// It returns an error only to stop the whole document.
	readPage := func(i int, page pdf.Page, pageErr error) error {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("extract pdf: %w", err)
		}
		var text string
		var undecoded bool
		if pageErr == nil {
			text, undecoded, pageErr = extractPDFPage(ctx, page, fonts, &extractedTextBudget)
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("extract pdf: %w", err)
		}
		if pageErr != nil {
			if errors.Is(pageErr, errPDFTextBudgetExceeded) {
				// Not an ordinary single-page failure: the document-wide
				// budget is blown, so there's no point (and no safe way,
				// memory-wise) to keep going into the remaining pages.
				return fmt.Errorf("%w (stopped at page %d of %d declared pages)", pageErr, i, numPages)
			}
			failedPages = append(failedPages, i)
			if firstErr == nil {
				firstErr = fmt.Errorf("pdf page %d: %w", i, pageErr)
			}
			return nil
		}
		pages = append(pages, extractedPage{Number: i, Text: text})
		if undecoded {
			undecodedPages = append(undecodedPages, i)
		}
		return nil
	}

	var stopErr error
	reached, walkErr := walkPDFPages(ctx, reader, numPages, func(i int, page pdf.Page, pageErr error) error {
		stopErr = readPage(i, page, pageErr)
		return stopErr
	})
	if stopErr != nil {
		return extractedDocument{}, stopErr
	}
	if err := ctx.Err(); err != nil {
		return extractedDocument{}, fmt.Errorf("extract pdf: %w", err)
	}
	// A page the walk did not reach is blank, as one Reader.Page cannot find
	// is, unless the walk failed: then it is a failed page.
	for i := reached + 1; i <= numPages; i++ {
		if err := readPage(i, pdf.Page{}, walkErr); err != nil {
			return extractedDocument{}, err
		}
	}

	if numPages > 0 && len(failedPages) == numPages {
		return extractedDocument{}, firstErr
	}

	mdParts := make([]string, len(pages))
	var totalChars int
	for i, p := range pages {
		mdParts[i] = p.Text
		totalChars += pdfReadableChars(p.Text)
	}
	needsOCR := pdfTextIsThin(totalChars, numPages)

	var firstPageErr string
	if firstErr != nil {
		firstPageErr = firstErr.Error()
	}

	return extractedDocument{
		Pages:        pages,
		PageCount:    numPages,
		Markdown:     strings.Join(mdParts, "\n\n"),
		NeedsOCR:     needsOCR,
		FailedPages:  failedPages,
		FirstPageErr: firstPageErr,

		UndecodedPages: undecodedPages,
	}, nil
}

// openPDFReader wraps pdf.Open in its own recover so a panic surfaced while
// merely opening the file (as opposed to reading a specific page) still
// comes back as a plain error - never a crashed indexer goroutine.
func openPDFReader(path string) (f *os.File, reader *pdf.Reader, err error) {
	defer func() {
		if r := recover(); r != nil {
			if f != nil {
				f.Close()
			}
			f, reader = nil, nil
			err = fmt.Errorf("panic opening pdf: %v", r)
		}
	}()
	f, reader, err = pdf.Open(path)
	return f, reader, err
}

// readPDFPageCount reads reader.NumPage() behind its own recover and rejects
// a negative result outright. pdf.Open only validates the file's outer
// framing (header, xref table, trailer) - github.com/ledongthuc/pdf resolves
// indirect objects LAZILY, so NumPage() (which walks Root -> Pages -> Count)
// is the first call that actually reads the page tree, and therefore the
// first call that can panic on a malformed one. Confirmed by hand: a PDF
// whose xref entry for the Root object points at the wrong byte offset opens
// cleanly (pdf.Open never looks at what's at that offset) and then panics
// inside NumPage() with "unexpected keyword ... parsing object" the moment
// it tries to resolve Root - openPDFReader's own recover, wrapped only
// around pdf.Open, never sees it. Separately, NumPage() does no validation
// of its own beyond int(Count.Int64()) - a forged page tree's /Count can be
// negative, which sails straight past extractPDF's "numPages > maxPDFPages"
// check (false for a negative numPages) and would otherwise reach
// make([]extractedPage, 0, numPages) as an instant "makeslice: cap out of
// range" panic. Rejecting it here, explicitly and by name, keeps that panic
// from ever being reachable instead of adding yet another recover to catch
// it after the fact - a negative page count is exactly as malformed a PDF as
// one that fails to open at all, so it gets the same explicit-error
// treatment as everything else in this file (no clamping to zero: that
// would silently index a document as if it had no pages, when what actually
// happened is a corrupt or hostile page tree).
func readPDFPageCount(reader *pdf.Reader) (numPages int, err error) {
	defer func() {
		if r := recover(); r != nil {
			numPages = 0
			err = fmt.Errorf("panic reading page count of pdf: %v", r)
		}
	}()
	numPages = reader.NumPage()
	if numPages < 0 {
		return 0, fmt.Errorf("pdf declares a negative page count (%d)", numPages)
	}
	return numPages, nil
}

// extractPDFPage reads one page's plain text, recovering any panic raised
// while interpreting that page's content stream into a page-scoped error -
// one malformed page's operators can't take the rest of the document down
// with it. budget is extractPDF's shared, document-wide running total of
// extracted-text bytes (see extractPageText's doc comment for why it has to
// be document-wide rather than reset per page). A panic that is exactly
// errPDFTextBudgetExceeded is returned as-is, not rewrapped into the generic
// "panic: %v" error below, so extractPDF's loop can recognise it with
// errors.Is and treat it differently from an ordinary page failure.
func extractPDFPage(ctx context.Context, page pdf.Page, fonts *pdfFontCache, budget *int64) (text string, undecoded bool, err error) {
	defer func() {
		if r := recover(); r != nil {
			text, undecoded = "", false
			if r == errPDFTextBudgetExceeded {
				err = errPDFTextBudgetExceeded
				return
			}
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return extractPageText(ctx, page, fonts, budget)
}

// maxPDFTreeNodes caps the nodes walkPDFPages visits: a tree whose nodes list
// the same child twice doubles at every level without holding a page.
const maxPDFTreeNodes = 4 * maxPDFPages

// walkPDFPages walks the page tree once, in order, and hands each of up to want
// pages to emit as the walk reaches it, with its number from 1: the page, or the
// reason the tree could not give one. It keeps none, so a tree that lists one
// large page object thousands of times costs one page of memory at a time.
// emit's error stops the walk and is returned. reached is the last number
// handed out. It does not use the inner /Count values, which Reader.Page trusts
// to skip subtrees, except to number a subtree it cannot read.
//
// A kid that panics when read is handed on as failed with its reason and its
// siblings are still read, so later pages keep their numbers. An unreadable kid
// takes one number, since nothing says what it was. An unreadable subtree
// takes its /Count numbers when that is a whole number from 1 to the pages still
// wanted, and one otherwise: a forged count cannot push the later pages out of
// place, but a wrong one that passes shifts them, and nothing in the file can say
// which. A Pages node counts as unreadable when its /Kids is not an array (the
// object is missing, a name, damaged), when its /Kids or depth fails, or when it
// yields no page though its /Count is at least 1; a node that did give pages
// takes only the numbers it gave, or, when it fails part way, what is left of its
// count. A kid with no /Type that is Page or Pages takes one number as a failed
// page. On the node cap, a cancelled context or a panic reading the root, it
// returns the pages handed out so far and an error the caller applies to every
// page after them.
func walkPDFPages(ctx context.Context, reader *pdf.Reader, want int, emit func(n int, page pdf.Page, err error) error) (reached int, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	root := reader.Trailer().Key("Root").Key("Pages")
	if want <= 0 || root.Key("Type").Name() != "Pages" {
		return 0, nil
	}
	nodes := 0
	give := func(page pdf.Page, reason error) error {
		reached++
		return emit(reached, page, reason)
	}
	fail := func(count int, reason error) error {
		for ; count > 0 && reached < want; count-- {
			if err := give(pdf.Page{}, reason); err != nil {
				return err
			}
		}
		return nil
	}
	var walkNode func(node pdf.Value, count int, declared int64, depth int) error
	// visit reads kid i of kids. Only a stop or the node cap comes back as an error.
	visit := func(kids pdf.Value, i, depth int) (abort error) {
		count, start := 1, reached
		defer func() {
			if r := recover(); r != nil {
				abort = fail(count-(reached-start), fmt.Errorf("page tree node: panic: %v", r))
			}
		}()
		kid := kids.Index(i)
		switch kid.Key("Type").Name() {
		case "Pages":
			declared := kid.Key("Count").Int64()
			if declared >= 1 && declared <= int64(want-reached) {
				count = int(declared)
			}
			if depth+1 > maxPDFTreeDepth {
				return fail(count, fmt.Errorf("page tree deeper than %d levels", maxPDFTreeDepth))
			}
			return walkNode(kid, count, declared, depth+1)
		case "Page":
			return give(pdf.Page{V: kid}, nil)
		default:
			return fail(1, errors.New("page tree entry is not a page"))
		}
	}
	walkNode = func(node pdf.Value, count int, declared int64, depth int) error {
		kids := node.Key("Kids") // a panic here is the caller's visit
		if kids.Kind() != pdf.Array {
			return fail(count, errors.New("page tree node has no /Kids array"))
		}
		start := reached
		for i := 0; i < kids.Len() && reached < want; i++ {
			if err := ctx.Err(); err != nil {
				return err
			}
			if nodes++; nodes > maxPDFTreeNodes {
				return fmt.Errorf("page tree over %d nodes", maxPDFTreeNodes)
			}
			if err := visit(kids, i, depth); err != nil {
				return err
			}
		}
		if reached == start && declared >= 1 {
			return fail(count, errors.New("page tree node holds no pages"))
		}
		return nil
	}
	err = walkNode(root, want, int64(want), 0)
	return reached, err
}

// pdfReadableChars counts the bytes of s, trimmed, that are not U+FFFD: a
// replacement character stands for text that could not be read, so a page of
// them is no more text than an empty one.
func pdfReadableChars(s string) int {
	return len(strings.TrimSpace(strings.ReplaceAll(s, "�", "")))
}

// pdfTextIsThin reports whether the text layer is too thin to trust: readable
// bytes over pages, as pdfReadableChars counts them, average under
// pdfNeedsOCRAvgCharsPerPage. A document with no pages is not thin; callers that
// read it as a scan say so themselves (documentNeedsOCR).
func pdfTextIsThin(readableChars, pages int) bool {
	return pages > 0 && float64(readableChars)/float64(pages) < pdfNeedsOCRAvgCharsPerPage
}

// extractPageText re-implements github.com/ledongthuc/pdf's own
// Page.GetPlainText (page.go in that module: the same BT/T*/Tf/Tj/TJ/'/"
// operator handling, operator for operator) using the library's own
// exported Interpret hook instead of calling GetPlainText directly. The one
// thing GetPlainText cannot do is stop partway through a page: it
// accumulates every Tj/TJ operand into its own unbounded buffer, and a PDF
// content stream is very often flate-compressed and decompressed LAZILY,
// token by token, as Interpret reads it - so a content stream of only a few
// KB compressed can expand to hundreds of MB or more of accumulated text
// well before GetPlainText would ever return (see maxPDFExtractedTextBytes's
// doc comment for the measured numbers). budget is a running total of
// extracted-text bytes shared across every page of the whole document -
// extractPDF passes the same pointer into each call in its loop, because
// /Contents can be one indirect object several pages share, and a per-page-
// only cap would let the same bomb detonate again on every page that
// references it. Once *budget exceeds maxPDFExtractedTextBytes this panics
// with errPDFTextBudgetExceeded from inside the same closures GetPlainText
// itself writes through (appendText below), so Interpret's token loop
// unwinds immediately and no further bytes of the stream are decompressed at
// all - checked as text accumulates, not only noticed after the fact once
// the damage is already allocated. extractPDFPage's own recover (wrapping
// this call) is what turns that panic into a returned error. Fonts are
// resolved per page at each Tf and decoded by documents_pdf_fonts.go.
func extractPageText(ctx context.Context, page pdf.Page, fonts *pdfFontCache, budget *int64) (result string, undecoded bool, err error) {
	// A page with no /Contents at all is not malformed, just blank.
	if page.V.IsNull() || page.V.Key("Contents").Kind() == pdf.Null {
		return "", false, nil
	}
	strm := page.V.Key("Contents")
	pageFonts := fonts.forPage(page)
	cur := pdfPlainFont
	var stack fontStack // q and Q save and restore the font

	var textBuilder strings.Builder
	appendText := func(s string) {
		*budget += int64(len(s))
		if *budget > maxPDFExtractedTextBytes {
			panic(errPDFTextBudgetExceeded)
		}
		textBuilder.WriteString(s)
	}
	// Each decoded code goes through appendText, so the budget holds in the
	// middle of a string. The decoder says which codes make the page undecoded.
	showEncodedText := func(raw string) {
		cur.decode(raw, func(s string, bad bool) {
			undecoded = undecoded || bad
			appendText(s)
		})
	}

	ops := 0
	// Interpret reads the data of an inline image past without tokenising it and
	// reports the EI that ends it. A BI never closed by an EI means the page ended
	// inside an image, with operators the reader never saw.
	inImage := false
	pdf.Interpret(strm, func(stk *pdf.Stack, op string) {
		args := popPDFArgs(stk)
		// A page is read operator by operator, so a long one still sees a
		// cancelled context at this interval.
		if ops++; ops%1024 == 0 {
			if err := ctx.Err(); err != nil {
				panic(err)
			}
		}

		switch op {
		case "BI":
			inImage = true
		case "EI":
			inImage = false
		case "EI!": // an EI with no white space before it: the end is a guess
			inImage = false
			undecoded = true
		default:
			return
		case "gs": // a graphics state may set the font; it is not followed
			if len(args) != 1 || pageFonts.gsSetsFont(args[0].Name()) {
				undecoded = true
			}
		case "q":
			stack.push(cur)
		case "Q":
			cur = stack.pop(cur)
		case "BT": // add a space between text objects
			appendText("\n")
		case "T*": // move to start of next line
			appendText("\n")
		case "Tf": // set text font and size
			if len(args) != 2 {
				panic("bad TL")
			}
			if cur = pageFonts.lookup(args[0].Name()); cur == nil {
				cur = pdfMissingFont
			}
		case "\"": // set spacing, move to next line, and show text
			if len(args) != 3 {
				panic("bad \" operator")
			}
			args = args[2:]
			fallthrough
		case "'": // move to next line and show text
			if len(args) != 1 {
				panic("bad ' operator")
			}
			fallthrough
		case "Tj": // show text
			if len(args) != 1 {
				panic("bad Tj operator")
			}
			showEncodedText(args[0].RawString())
		case "TJ": // show text, allowing individual glyph positioning
			if len(args) != 1 {
				panic("bad TJ operator")
			}
			v := args[0]
			for i := 0; i < v.Len(); i++ {
				x := v.Index(i)
				if x.Kind() == pdf.String {
					showEncodedText(x.RawString())
				}
			}
		}
	})
	// A page that ends inside an image has operators the reader never saw.
	return textBuilder.String(), undecoded || inImage, nil
}

// popPDFArgs pops every value currently on stk and returns them with the
// bottom of the stack at index 0 - the operand order PDF content-stream
// operators expect. Reimplemented here (github.com/ledongthuc/pdf has an
// identical unexported popArgs in page.go) only because extractPageText,
// needing to reimplement GetPlainText itself (see its own doc comment), has
// no access to the library's own private helper.
func popPDFArgs(stk *pdf.Stack) []pdf.Value {
	n := stk.Len()
	args := make([]pdf.Value, n)
	for i := n - 1; i >= 0; i-- {
		args[i] = stk.Pop()
	}
	return args
}
