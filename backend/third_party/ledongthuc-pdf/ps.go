// Copyright 2014 The Go Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package pdf

import (
	"io"
	"runtime"
)

// A Stack represents a stack of values.
type Stack struct {
	stack []Value
}

func (stk *Stack) Len() int {
	return len(stk.stack)
}

// maxStackDepth caps the operand stack (Helmcentral patch 6, README): a stream
// of "1 1 1 ..." pushed one value per two bytes without limit. Content
// operators pop their operands at once; a CMap section holds a few hundred.
const maxStackDepth = 1 << 18

func (stk *Stack) Push(v Value) {
	if len(stk.stack) >= maxStackDepth {
		panic(limitError{"operand stack over its limit"})
	}
	stk.stack = append(stk.stack, v)
}

func (stk *Stack) Pop() Value {
	n := len(stk.stack)
	if n == 0 {
		return Value{}
	}
	v := stk.stack[n-1]
	stk.stack[n-1] = Value{}
	stk.stack = stk.stack[:n-1]
	return v
}

func newDict() Value {
	return Value{nil, objptr{}, make(dict)}
}

// Interpret interprets the content in a stream as a basic PostScript program,
// pushing values onto a stack and then calling the do function to execute
// operators. The do function may push or pop values from the stack as needed
// to implement op.
//
// Interpret handles the operators "dict", "currentdict", "begin", "end", "def", and "pop" itself.
//
// Interpret is not a full-blown PostScript interpreter. Its job is to handle the
// very limited PostScript found in certain supporting file formats embedded
// in PDF files, such as cmap files that describe the mapping from font code
// points to Unicode code points.
//
// A stream can also be represented by an array of streams that has to be handled as a single stream
// In the case of a simple stream read only once, otherwise get the length of the stream to handle it properly
//
// There is no support for executable blocks, among other limitations.
func Interpret(strm Value, do func(stk *Stack, op string)) {
	var stk Stack
	var dicts []dict
	var rd io.Reader
	if strm.Kind() == Array {
		// A newline between the streams (Helmcentral patch 8, README): a
		// "Tj" at the end of one and an "ET" at the start of the next were one
		// word. The PDF spec lets a division fall only between tokens.
		// Each stream is opened when the one before it ends, and the whole
		// array shares one decoded-bytes cap (Helmcentral patch 10).
		ca := &contentsArray{arr: strm}
		defer ca.Close()
		rd = &limitedReader{r: ca, left: maxStreamBytes}
	} else {
		rd = strm.Reader()
	}

	b := newBuffer(rd, 0)
	b.allowEOF = true
	b.allowObjptr = false
	b.allowStream = false

Reading:
	for {
		tok := b.readToken()
		if tok == io.EOF {
			break
		}
		if kw, ok := tok.(keyword); ok {
			switch kw {
			case "null", "[", "]", "<<", ">>":
				break
			default:
				for i := len(dicts) - 1; i >= 0; i-- {
					if v, ok := dicts[i][name(kw)]; ok {
						stk.Push(Value{nil, objptr{}, v})
						continue Reading
					}
				}
				do(&stk, string(kw))
				if kw == "ID" { // Helmcentral patch 4
					// "EI!" is an EI the data did not set apart: a guess at the end.
					switch b.skipInlineImage() {
					case imageEnded:
						do(&stk, "EI")
					case imageEndGuessed:
						do(&stk, "EI!")
					}
				}
				continue
			case "dict":
				stk.Pop()
				stk.Push(Value{nil, objptr{}, make(dict)})
				continue
			case "currentdict":
				if len(dicts) == 0 {
					panic("no current dictionary")
				}
				stk.Push(Value{nil, objptr{}, dicts[len(dicts)-1]})
				continue
			case "begin":
				d := stk.Pop()
				if d.Kind() != Dict {
					panic("cannot begin non-dict")
				}
				dicts = append(dicts, d.data.(dict))
				continue
			case "end":
				if len(dicts) <= 0 {
					panic("mismatched begin/end")
				}
				dicts = dicts[:len(dicts)-1]
				continue
			case "def":
				val := stk.Pop()
				if len(dicts) <= 0 {
					// A "def" with no dict opened by "begin" is invalid
					// PostScript, but producers emit it in practice inside a
					// malformed CMap dictionary LITERAL (e.g.
					// "<</Registry (x) def/Ordering (y) def>>", where "def"
					// should not appear between "<<" and ">>" at all). This
					// package is a limited PostScript subset for embedded
					// CMap/function data, not a strict validator (see the
					// doc comment above), so discard the operand and keep
					// going rather than take the whole Interpret call down
					// over one producer's malformed dict.
					continue
				}
				key, ok := stk.Pop().data.(name)
				if !ok {
					// panic(fmt.Sprintf("def of non-name: %+v", stk.Pop().data))
					// Skip the value if it has key without value
					continue
				}
				dicts[len(dicts)-1][key] = val.data
				continue
			case "pop":
				stk.Pop()
				continue
			}
		}
		b.unreadToken(tok)
		obj, ok := readObjectRecover(b)
		if !ok {
			continue
		}
		stk.Push(Value{nil, objptr{}, obj})
	}
}

// contentsArray reads the streams of a /Contents array one after the other, with
// a newline between them, opening each only when the one before it has ended
// (Helmcentral patch 10): an array of thousands of entries held a decoder for each
// at once. A stream that cannot be opened panics as it did when all were opened
// first, and does so again on every read after.
type contentsArray struct {
	arr     Value
	next    int           // the entry to open next
	cur     io.ReadCloser // the entry being read, nil between entries
	pending bool          // a newline is owed before the next entry
	failed  interface{}
}

func (c *contentsArray) Read(p []byte) (int, error) {
	if c.failed != nil {
		panic(c.failed)
	}
	if len(p) == 0 {
		return 0, nil
	}
	for {
		if c.cur == nil {
			if c.next >= c.arr.Len() {
				return 0, io.EOF
			}
			if c.pending {
				c.pending = false
				p[0] = '\n'
				return 1, nil
			}
			func() {
				defer func() {
					if r := recover(); r != nil {
						c.failed = r
						panic(r)
					}
				}()
				c.cur = c.arr.Index(c.next).Reader()
			}()
			c.next++
		}
		n, err := c.cur.Read(p)
		if err == io.EOF {
			c.cur.Close()
			c.cur, c.pending = nil, true
			err = nil
		}
		if n > 0 || err != nil {
			return n, err
		}
	}
}

func (c *contentsArray) Close() error {
	if c.cur != nil {
		return c.cur.Close()
	}
	return nil
}

// readObjectRecover reads one object, recovering a panic from malformed
// input rather than letting it escape Interpret.
//
// Interpret parses an embedded PostScript-SUBSET stream (a CMap, a function)
// that is not always a well-formed PDF object graph — for example, a
// producer's CMap embedding "def" tokens inside what should be a plain
// dictionary literal, which readObject (correctly, for a real PDF object)
// treats as a hard parse error. Letting that escape takes the WHOLE calling
// operation down — e.g. reading a font's /ToUnicode CMap — over one
// unparseable operand, even when the caller (readCmap) only needs the
// recognized cmap operators and the rest of the stream is fine. ok=false
// means the operand is discarded; the Reading loop continues from wherever
// the underlying buffer's position landed.
func readObjectRecover(b *buffer) (obj object, ok bool) {
	defer func() {
		if r := recover(); r != nil {
			// Parse errors are raised with panic(fmt.Errorf(...)) and mean
			// "discard this operand and keep going". Anything else (nil
			// deref, index out of range, ...) is a genuine bug and must not
			// be silently swallowed as malformed input.
			if _, isRuntime := r.(runtime.Error); isRuntime {
				panic(r)
			}
			// A breached limit is not a malformed operand: the caller fails.
			if _, isLimit := r.(limitError); isLimit {
				panic(r)
			}
			obj, ok = nil, false
		}
	}()
	return b.readObject(), true
}
