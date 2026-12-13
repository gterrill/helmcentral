package main

import (
	"bytes"
	"context"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// A small seeded fuzz of extractPDF: hand-built PDFs with a few bytes changed
// or the end cut off must come back inside the deadline, with an error or
// with pages, and never crash. PDF_FUZZ_CASES raises the count for a long run.

// objStmTestPDF is a PDF whose Pages, Page and font objects sit in an object
// stream, with an xref stream.
func objStmTestPDF() []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.5\n")
	off := map[int]int{}
	put := func(n int, body string) {
		off[n] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", n, body)
	}
	put(1, "<< /Type /Catalog /Pages 2 0 R >>")
	put(4, testPDFStream("", "BT /F1 12 Tf (Object stream text) Tj ET"))
	o2 := "<< /Type /Pages /Kids [3 0 R] /Count 1 >>"
	o3 := "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 6 0 R >> >> /Contents 4 0 R >>"
	o6 := helveticaFontObj
	header := fmt.Sprintf("2 0 3 %d 6 %d ", len(o2)+1, len(o2)+len(o3)+2)
	put(5, testPDFStream(fmt.Sprintf("/Type /ObjStm /N 3 /First %d", len(header)), header+o2+" "+o3+" "+o6))
	xrefAt := b.Len()
	row := func(kind, f2, f3 int) []byte {
		return []byte{byte(kind), byte(f2 >> 16), byte(f2 >> 8), byte(f2), byte(f3)}
	}
	var rows []byte
	rows = append(rows, row(0, 0, 255)...)
	rows = append(rows, row(1, off[1], 0)...)
	rows = append(rows, row(2, 5, 0)...)
	rows = append(rows, row(2, 5, 1)...)
	rows = append(rows, row(1, off[4], 0)...)
	rows = append(rows, row(1, off[5], 0)...)
	rows = append(rows, row(2, 5, 2)...)
	rows = append(rows, row(1, xrefAt, 0)...)
	fmt.Fprintf(&b, "7 0 obj\n<< /Type /XRef /Size 8 /W [1 3 1] /Root 1 0 R /Length %d >>\nstream\n", len(rows))
	b.Write(rows)
	b.WriteString("\nendstream\nendobj\n")
	fmt.Fprintf(&b, "startxref\n%d\n%%%%EOF\n", xrefAt)
	return b.Bytes()
}

func TestPDFFuzz_ObjectStreamPDFReads(t *testing.T) {
	ex := extractTestPDF(t, objStmTestPDF())
	if len(ex.Pages) != 1 || ex.Pages[0].Text == "" || len(ex.FailedPages) != 0 {
		t.Fatalf("pages %+v failed %v (%s)", ex.Pages, ex.FailedPages, ex.FirstPageErr)
	}
}

// mutatePDF changes a few bytes of data, or cuts it short or edits a span. Most
// changes keep every offset and stay in front of the xref, so the file still
// opens and the damage reaches the page reader; the rest meet the open.
func mutatePDF(rng *rand.Rand, data []byte) []byte {
	out := append([]byte(nil), data...)
	body := len(out)
	for _, marker := range []string{"\nxref\n", "\n7 0 obj\n<< /Type /XRef"} {
		if i := bytes.LastIndex(out, []byte(marker)); i > 0 {
			body = i
		}
	}
	switch rng.Intn(10) {
	case 0, 1, 2, 3, 4: // change a few bytes to anything
		for n := 1 + rng.Intn(8); n > 0; n-- {
			out[rng.Intn(body)] = byte(rng.Intn(256))
		}
	case 5, 6, 7: // change a few bytes to what a PDF is made of
		const alphabet = "()<>[]/%0123456789 \n\\RE"
		for n := 1 + rng.Intn(8); n > 0; n-- {
			out[rng.Intn(body)] = alphabet[rng.Intn(len(alphabet))]
		}
	case 8: // cut the file short
		out = out[:rng.Intn(len(out))]
	default: // cut a span out
		i := rng.Intn(len(out))
		j := min(len(out), i+1+rng.Intn(40))
		out = append(out[:i], out[j:]...)
	}
	return out
}

func TestPDFFuzz_DamagedFilesReturnWithoutCrashing(t *testing.T) {
	cases := 300
	if s := os.Getenv("PDF_FUZZ_CASES"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil {
			t.Fatal(err)
		}
		cases = n
	}
	bf, hex := identityHText("Account 12345678")
	bases := map[string][]byte{
		"identity-h": fontTestPDF("", []testPDFPage{{
			resources: "<< /Font << /F1 3 0 R >> >>",
			content:   "BT /F1 12 Tf " + hex + " Tj ET",
		}}, testPDFObj{3, identityHFont(4)}, testPDFObj{4, testPDFStream("", testCMap("<0000> <FFFF>", bf))}),
		"inline-image": oneFontPDF(helveticaFontObj, "",
			"BT /F1 12 Tf (first) Tj ET\nBI /W 4 /H 4 /BPC 8 /CS /G ID \x00(\xff)>\x01\x02\x03\x04\x05\x06\x07\x08\x09\nEI\nBT /F1 12 Tf (second) Tj ET"),
		"object-stream": objStmTestPDF(),
	}
	names := []string{"identity-h", "inline-image", "object-stream"}
	const deadline = 2 * time.Second
	dir := t.TempDir()
	path := filepath.Join(dir, "fuzz.pdf")
	seedBase := 0
	if s := os.Getenv("PDF_FUZZ_SEED"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil {
			t.Fatal(err)
		}
		seedBase = n
	}
	var read, refused int
	defer func() { t.Logf("%d cases: %d read, %d refused with an error", cases, read, refused) }()
	for i := 0; i < cases; i++ {
		seed := int64(seedBase + i)
		name := names[i%len(names)]
		rng := rand.New(rand.NewSource(seed))
		data := mutatePDF(rng, bases[name])
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), deadline)
		type result struct {
			err      error
			panicked interface{}
		}
		done := make(chan result, 1)
		go func() {
			var res result
			defer func() {
				if r := recover(); r != nil {
					res.panicked = r
				}
				done <- res
			}()
			_, res.err = extractPDF(ctx, path)
		}()
		select {
		case res := <-done:
			if res.panicked != nil {
				_ = os.WriteFile(filepath.Join(os.TempDir(), fmt.Sprintf("pdf-fuzz-crash-%d.pdf", seed)), data, 0o600)
				t.Fatalf("case %d (%s, seed %d): extractPDF panicked: %v (file kept in %s)", i, name, seed, res.panicked, os.TempDir())
			}
			if res.err != nil {
				refused++
			} else {
				read++
			}
		case <-time.After(deadline + time.Second):
			_ = os.WriteFile(filepath.Join(os.TempDir(), fmt.Sprintf("pdf-fuzz-hang-%d.pdf", seed)), data, 0o600)
			t.Fatalf("case %d (%s, seed %d): extractPDF still running %v after a %v deadline (file kept in %s)", i, name, seed, time.Second, deadline, os.TempDir())
		}
		cancel()
	}
}
