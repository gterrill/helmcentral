package pdf

// Tests for Helmcentral's patches 4 to 8 (see README.md): a crafted file must
// not crash the process, hang it or take its memory.

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"
)

// tablePDF writes objs (object number to body; object 1 is the Catalog) behind
// an xref table. prevSelf makes the trailer's /Prev point at the table itself.
func tablePDF(objs map[int]string, prevSelf bool) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := map[int]int{}
	highest := 0
	for n := 1; n < 100; n++ {
		body, ok := objs[n]
		if !ok {
			continue
		}
		offsets[n] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", n, body)
		highest = n
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", highest+1)
	for n := 1; n <= highest; n++ {
		if off, ok := offsets[n]; ok {
			fmt.Fprintf(&b, "%010d 00000 n \n", off)
		} else {
			b.WriteString("0000000000 00000 f \n")
		}
	}
	prev := ""
	if prevSelf {
		prev = fmt.Sprintf(" /Prev %d", xref)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R%s >>\nstartxref\n%d\n%%%%EOF\n", highest+1, prev, xref)
	return b.Bytes()
}

func streamObj(dict, content string) string {
	return fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dict, len(content), content)
}

// onePagePDF has one page whose /Contents are the given streams.
func onePagePDF(contents ...string) []byte {
	objs := map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
	}
	refs := make([]string, len(contents))
	for i, c := range contents {
		objs[10+i] = streamObj("", c)
		refs[i] = fmt.Sprintf("%d 0 R", 10+i)
	}
	objs[3] = "<< /Type /Page /Parent 2 0 R /Contents [" + strings.Join(refs, " ") + "] >>"
	return tablePDF(objs, false)
}

func openPDFBytes(t *testing.T, data []byte) *Reader {
	t.Helper()
	r, err := NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("NewReader: %v", err)
	}
	return r
}

// interpretOps runs Interpret over the page's content and returns each
// operator, with the string operands of Tj shown as Tj(text), and the panic if
// there was one.
func interpretOps(t *testing.T, data []byte) (ops []string, panicked interface{}) {
	t.Helper()
	r := openPDFBytes(t, data)
	defer func() { panicked = recover() }()
	Interpret(r.Page(1).V.Key("Contents"), func(stk *Stack, op string) {
		if op == "Tj" {
			op = "Tj(" + stk.Pop().RawString() + ")"
		}
		for stk.Len() > 0 {
			stk.Pop()
		}
		ops = append(ops, op)
	})
	return ops, nil
}

// within fails the test when f has not returned in d; a hang is a failure, not
// a stuck test run.
func within(t *testing.T, d time.Duration, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { recover() }()
		f()
	}()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("%s: still running after %v", what, d)
	}
}

// xrefStreamPDF builds a file with an xref stream. Object 1 is the Catalog
// (Pages is object 3), object 4 an object stream holding objstmBody under
// header, and object 5 the xref stream. row4 and row3 are the xref rows of
// objects 4 and 3: "file" is an object at its offset, "in4" is stored in
// object stream 4.
func xrefStreamPDF(objstmDict, objstmBody string, row4, row3 string) []byte {
	return xrefStreamPDFWhole(fmt.Sprintf("/Type /ObjStm %s /Length %d", objstmDict, len(objstmBody)), objstmBody, row4, row3)
}

// xrefStreamPDFWhole is xrefStreamPDF with the whole dictionary of object stream
// 4 given, /Type and /Length included.
func xrefStreamPDFWhole(objstmDict, objstmBody string, row4, row3 string) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.5\n")
	off1 := b.Len()
	b.WriteString("1 0 obj\n<< /Type /Catalog /Pages 3 0 R >>\nendobj\n")
	off4 := b.Len()
	fmt.Fprintf(&b, "4 0 obj\n<< %s >>\nstream\n%s\nendstream\nendobj\n", objstmDict, objstmBody)
	off5 := b.Len()
	row := func(kind string, off int) []byte {
		switch kind {
		case "in4":
			return []byte{2, 0, 4, 0}
		case "free":
			return []byte{0, 0, 0, 0}
		}
		return []byte{1, byte(off >> 8), byte(off), 0}
	}
	rows := []byte{0, 0, 0, 255}
	rows = append(rows, row("file", off1)...)
	rows = append(rows, row("free", 0)...)
	rows = append(rows, row(row3, 0)...)
	rows = append(rows, row(row4, off4)...)
	rows = append(rows, row("file", off5)...)
	fmt.Fprintf(&b, "5 0 obj\n<< /Type /XRef /Size 6 /W [1 2 1] /Root 1 0 R /Length %d >>\nstream\n", len(rows))
	b.Write(rows)
	b.WriteString("\nendstream\nendobj\n")
	fmt.Fprintf(&b, "startxref\n%d\n%%%%EOF\n", off5)
	return b.Bytes()
}

const pagesInStream = "3 0 << /Type /Pages /Count 0 /Kids [] >>"

func TestResolveRefusesAnObjectStreamStoredInsideItself(t *testing.T) {
	// The xref lists object stream 4 as stored in object stream 4: resolving
	// anything in it recursed until the stack overflowed, which no recover
	// catches.
	data := xrefStreamPDF("/N 1 /First 4", pagesInStream, "in4", "in4")
	r := openPDFBytes(t, data)
	within(t, 20*time.Second, "resolve", func() {
		defer func() {
			if recover() == nil {
				t.Error("resolving an object in a self-contained object stream did not fail")
			}
		}()
		r.Trailer().Key("Root").Key("Pages")
	})
}

func TestResolveExtendsPointingAtItsOwnStreamEnds(t *testing.T) {
	// The header names object 9, so object 3 is looked for along /Extends,
	// which points at the stream itself.
	data := xrefStreamPDF("/N 1 /First 4 /Extends 4 0 R", "9 0 << /A 1 >>", "file", "in4")
	r := openPDFBytes(t, data)
	within(t, 10*time.Second, "resolve", func() {
		defer func() {
			if recover() == nil {
				t.Error("an /Extends loop did not fail")
			}
		}()
		r.Trailer().Key("Root").Key("Pages")
	})
}

// A key of an object stream that is a reference to an object inside that same
// stream needs the stream to read the stream: resolving it recursed until the
// stack overflowed, which no recover catches.
func TestResolveRefusesAnObjectStreamWhoseKeyIsStoredInsideIt(t *testing.T) {
	for _, key := range []string{"Length", "N", "First", "Type", "Filter", "DecodeParms", "Extends"} {
		t.Run(key, func(t *testing.T) {
			body := pagesInStream
			if key == "Extends" {
				body = "9 0 << /A 1 >>" // object 3 is looked for along /Extends
			}
			dict := map[string]string{"Type": "/ObjStm", "N": "1", "First": "4", "Length": fmt.Sprint(len(body))}
			dict[key] = "3 0 R"
			var parts []string
			for k, v := range dict {
				parts = append(parts, "/"+k+" "+v)
			}
			data := xrefStreamPDFWhole(strings.Join(parts, " "), body, "file", "in4")
			r := openPDFBytes(t, data)
			within(t, 20*time.Second, "resolve", func() {
				defer func() {
					if got := fmt.Sprint(recover()); !strings.Contains(got, "needed to read itself") {
						t.Errorf("resolving an object whose stream needs itself: %s", got)
					}
				}()
				r.Trailer().Key("Root").Key("Pages")
			})
		})
	}
}

func TestResolveObjectStreamHeaderCountFromTheFileDoesNotSpin(t *testing.T) {
	data := xrefStreamPDF("/N 2000000000 /First 4", "9 0 << /A 1 >>", "file", "in4")
	r := openPDFBytes(t, data)
	within(t, 10*time.Second, "resolve", func() {
		defer func() { _ = recover() }()
		r.Trailer().Key("Root").Key("Pages")
	})
}

func TestOpenEndsOnAnXrefPrevLoop(t *testing.T) {
	data := tablePDF(map[int]string{1: "<< /Type /Catalog >>"}, true)
	var err error
	within(t, 10*time.Second, "NewReader", func() {
		_, err = NewReader(bytes.NewReader(data), int64(len(data)))
	})
	if err == nil {
		t.Fatal("a /Prev chain that loops opened without an error")
	}
}

func TestEnsureXrefLenRefusesAHugeIndex(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("ensureXrefLen(1<<30) did not panic")
		}
	}()
	ensureXrefLen(nil, 1<<30)
}

func TestXrefStreamWithZeroWidthsIsRefused(t *testing.T) {
	var b bytes.Buffer
	b.WriteString("%PDF-1.5\n")
	off := b.Len()
	b.WriteString("5 0 obj\n<< /Type /XRef /Size 6 /W [0 0 0] /Index [0 3000000] /Root 1 0 R /Length 0 >>\nstream\n\nendstream\nendobj\n")
	fmt.Fprintf(&b, "startxref\n%d\n%%%%EOF\n", off)
	var err error
	within(t, 10*time.Second, "NewReader", func() {
		_, err = NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	})
	if err == nil {
		t.Fatal("an xref stream with /W [0 0 0] opened without an error")
	}
}

func TestReadHexStringCutOffByTheEndOfTheData(t *testing.T) {
	b := newBuffer(strings.NewReader("<4142"), 0)
	b.allowEOF = true
	var got token
	within(t, 3*time.Second, "readToken", func() { got = b.readToken() })
	if s, ok := got.(string); !ok || s != "AB" {
		t.Fatalf("token = %#v, want \"AB\"", got)
	}
	// An odd digit and a lone digit at the end read as well.
	for _, in := range []string{"<414", "<4", "<"} {
		b := newBuffer(strings.NewReader(in), 0)
		b.allowEOF = true
		within(t, 3*time.Second, "readToken "+in, func() { b.readToken() })
	}
}

func TestInterpretSkipsInlineImageBytes(t *testing.T) {
	cases := map[string]struct {
		content string
		want    string
	}{
		"open paren in the data": {
			"BT (a) Tj ET BI /W 1 /H 1 ID \x00(abc\xff EI BT (b) Tj ET BI /W 1 /H 1 ID x) EI",
			"BT Tj(a) ET BI ID EI BT Tj(b) ET BI ID EI",
		},
		"stray close paren and angle": {
			"BI /W 1 /H 1 ID ) > x EI (b) Tj",
			"BI ID EI Tj(b)",
		},
		"EI inside binary data is passed": {
			"BI /W 1 /H 1 ID \nEI \x80\x81\x82 more\nEI Q",
			"BI ID EI Q",
		},
		// An EI with no white space before it, followed by white space and bytes
		// that read as content, ends the image as the operator "EI!", so a
		// reader can tell the end was a guess.
		"EI that is not set apart ends the image and says so": {
			"BI /W 1 /H 1 ID xEI (b) Tj Q",
			"BI ID EI! Tj(b) Q",
		},
		"EI not set apart, with binary after it, is data": {
			"BI /W 1 /H 1 ID xEI \x80\x81 y EI Q",
			"BI ID EI Q",
		},
		"EI not set apart and not followed by white space is data": {
			"BI /W 1 /H 1 ID xEIy EI Q",
			"BI ID EI Q",
		},
		"empty data": {"BI /W 0 /H 0 ID EI Q", "BI ID EI Q"},
		"EI at the very end": {
			"BI /W 1 /H 1 ID abc EI",
			"BI ID EI",
		},
		"an image that never ends": {
			"BT (a) Tj ET BI /W 1 /H 1 ID abc (def",
			"BT Tj(a) ET BI ID",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ops, p := interpretOps(t, onePagePDF(tc.content))
			if p != nil {
				t.Fatalf("panic: %v", p)
			}
			if got := strings.Join(ops, " "); got != tc.want {
				t.Fatalf("ops = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestInterpretJoinsContentStreamsWithANewline(t *testing.T) {
	ops, p := interpretOps(t, onePagePDF("BT (a) Tj", "ET BT (b) Tj ET"))
	if p != nil {
		t.Fatalf("panic: %v", p)
	}
	if got := strings.Join(ops, " "); got != "BT Tj(a) ET BT Tj(b) ET" {
		t.Fatalf("ops = %q, want Tj and ET kept apart", got)
	}
}

// repeatedContentsPDF is a page whose /Contents array lists one stream n times.
func repeatedContentsPDF(n int, stream string) []byte {
	refs := strings.Repeat("10 0 R ", n)
	return tablePDF(map[int]string{
		1:  "<< /Type /Catalog /Pages 2 0 R >>",
		2:  "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3:  "<< /Type /Page /Parent 2 0 R /Contents [" + refs + "] >>",
		10: stream,
	}, false)
}

func TestInterpretOpensEachContentStreamWhenTheOneBeforeItEnds(t *testing.T) {
	// 5,000 flate streams opened up front held about 45 KB each: 225 MB, and
	// 900 MB for the 20,000 a 120 KB file can list.
	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	zw.Write([]byte("q Q"))
	zw.Close()
	data := repeatedContentsPDF(5000, streamObj("/Filter /FlateDecode", zbuf.String()))
	r := openPDFBytes(t, data)
	var live uint64
	ops := 0
	Interpret(r.Page(1).V.Key("Contents"), func(stk *Stack, op string) {
		if ops++; ops == 1000 {
			runtime.GC()
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			live = m.HeapAlloc
		}
	})
	if ops != 10000 {
		t.Fatalf("ops = %d, want 10000", ops)
	}
	if live > 64<<20 {
		t.Fatalf("%d MB live part way through; the streams after this one were opened too", live>>20)
	}
}

func TestInterpretCapsTheDecodedBytesOfAContentsArrayTogether(t *testing.T) {
	old := maxStreamBytes
	maxStreamBytes = 1000
	defer func() { maxStreamBytes = old }()
	// Ten streams of 300 bytes: each is under the cap, all of them are over it.
	data := repeatedContentsPDF(10, streamObj("", strings.Repeat("q ", 150)))
	_, p := interpretOps(t, data)
	if p == nil {
		t.Fatal("3,000 bytes over a 1,000 byte cap did not fail")
	}
}

func TestInterpretReadsAContentsArrayWithinTheCap(t *testing.T) {
	old := maxStreamBytes
	maxStreamBytes = 1000
	defer func() { maxStreamBytes = old }()
	ops, p := interpretOps(t, repeatedContentsPDF(3, streamObj("", strings.Repeat("q ", 150))))
	if p != nil || len(ops) != 450 {
		t.Fatalf("ops %d, panic %v; want 450 operators", len(ops), p)
	}
}

func TestInterpretStopsAtTooManyOperands(t *testing.T) {
	// 2 MB of content pushed 1M operands, and 40 KB of flate holds far more.
	_, p := interpretOps(t, onePagePDF(strings.Repeat("1 ", 1<<20)))
	if p == nil {
		t.Fatal("a million operands did not fail the page")
	}
}

func TestInterpretStopsAtAHugeStringArrayOrDictionary(t *testing.T) {
	cases := map[string]string{
		"string": "(" + strings.Repeat("a", 5<<20) + ") Tj",
		"array":  "[" + strings.Repeat("1 ", 1<<20+10) + "] TJ",
		"dict":   "<<" + strings.Repeat("/K 1 ", 1<<20+10) + ">> gs",
		"nested": "[" + strings.Repeat("[1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20 21 22 23 24 25 26 27 28 29 30 31 32] ", 40000) + "] TJ",
		"name":   "/" + strings.Repeat("a", 5<<20) + " Tf",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			_, p := interpretOps(t, onePagePDF(content))
			if p == nil {
				t.Fatal("did not fail the page")
			}
		})
	}
}

func TestInterpretStopsAtTheDecompressedByteCap(t *testing.T) {
	old := maxStreamBytes
	maxStreamBytes = 1000
	defer func() { maxStreamBytes = old }()
	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	zw.Write([]byte(strings.Repeat("q ", 5000)))
	zw.Close()
	objs := map[int]string{
		1:  "<< /Type /Catalog /Pages 2 0 R >>",
		2:  "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3:  "<< /Type /Page /Parent 2 0 R /Contents 10 0 R >>",
		10: streamObj("/Filter /FlateDecode", zbuf.String()),
	}
	_, p := interpretOps(t, tablePDF(objs, false))
	if p == nil {
		t.Fatal("10000 bytes past a 1000 byte cap did not fail")
	}
}

func TestValueReaderRefusesALongFilterChain(t *testing.T) {
	objs := map[int]string{
		1:  "<< /Type /Catalog /Pages 2 0 R >>",
		2:  "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3:  "<< /Type /Page /Parent 2 0 R /Contents 10 0 R >>",
		10: streamObj("/Filter ["+strings.Repeat("/ASCII85Decode ", 30)+"]", "~>"),
	}
	r := openPDFBytes(t, tablePDF(objs, false))
	defer func() {
		if recover() == nil {
			t.Fatal("a chain of 30 filters was accepted")
		}
	}()
	r.Page(1).V.Key("Contents").Reader()
}

func TestValueReaderRefusesAHugePredictorRow(t *testing.T) {
	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	zw.Write([]byte("x"))
	zw.Close()
	objs := map[int]string{
		1:  "<< /Type /Catalog /Pages 2 0 R >>",
		2:  "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3:  "<< /Type /Page /Parent 2 0 R /Contents 10 0 R >>",
		10: streamObj("/Filter /FlateDecode /DecodeParms << /Predictor 12 /Columns 268435456 >>", zbuf.String()),
	}
	r := openPDFBytes(t, tablePDF(objs, false))
	defer func() {
		if recover() == nil {
			t.Fatal("a 256M-column predictor row was accepted")
		}
	}()
	r.Page(1).V.Key("Contents").Reader()
}

func TestPageEndsOnAPageTreeThatListsItself(t *testing.T) {
	objs := map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [2 0 R] /Count 5 >>",
	}
	r := openPDFBytes(t, tablePDF(objs, false))
	within(t, 5*time.Second, "Page", func() {
		if p := r.Page(3); !p.V.IsNull() {
			t.Error("found a page in a tree with none")
		}
	})
}
