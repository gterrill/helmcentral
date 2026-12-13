# Vendored copy of github.com/ledongthuc/pdf

Upstream: https://github.com/ledongthuc/pdf
Vendored from module version `v0.0.0-20260907135840-6c8c28e0e8a0`
(upstream commit `6c8c28e0e8a0`, per the Go pseudo-version's own encoding of
the commit it was cut from - there is no tagged release at this commit).

This is the whole upstream module (`LICENSE` included, unmodified; the
original upstream `README.md` is kept as `UPSTREAM_README.md`), plus its own
tests and testdata, with small local patches applied directly to the
source below (Patches 1, 2 and 4 to 10) and one added file (Patch 3). It is
pulled in by `backend/go.mod`'s
`replace github.com/ledongthuc/pdf => ./third_party/ledongthuc-pdf` rather
than left on the upstream version, because Patches 1 and 2 fix outright
panics on well-formed PDFs that real Helmcentral operators upload (builder
drawings and manuals), Patches 4 to 10 keep a damaged or crafted PDF from
crashing, hanging or exhausting the server (which also runs the boat's
alarms), and there is no newer upstream release that fixes them.

## Patch 1: `read.go`, `applyFilter` - Predictor 1 ("no prediction")

ISO 32000-2:2020 §7.4.4.4 (Table 8) defines `/Predictor 1` as "no
prediction": the FlateDecode output should be used as-is, with no per-row
filtering. Upstream's `applyFilter` only special-cased an *absent*
`/Predictor` key (`pred.Kind() == Null`) as "no prediction" and treated every
other value, including an explicit `1`, as unknown - `panic("pred")`. A
number of real-world PDF writers do emit `/DecodeParms << /Predictor 1 >>`
explicitly, and every one of them panicked the whole document, not just the
stream in question (`applyFilter` runs during `Page.GetPlainText`'s lazy
decompression, with no recover of its own upstream).

Fixed by treating `Predictor 1` the same as an absent `/Predictor`: return the
zlib reader unchanged.

While in there, `/Predictor 2` (TIFF) and PNG predictors other than "Up"
(`10`, `11`, `13`, `14`, `15`) were split out of the same `default: panic
("pred")` case into their own case with a clearer, explicit
"unsupported predictor" panic message. This is not new support - `pngUpReader`
below only ever implemented the PNG "Up" filter type (it assumes every row's
leading filter-type byte is `2` and errors otherwise) - it only makes the
"we don't decode this" case say so plainly instead of reading as "malformed
PDF" (`panic("pred")`, indistinguishable from an actually-corrupt predictor
value). Both still surface to the caller as an ordinary panic, recovered by
Helmcentral's own `extractPDFPage` (`backend/documents_extract.go`) into a
per-page error, same as before.

## Patch 2: `lex.go`, `readLiteralString` - unrecognised backslash escapes

ISO 32000-2:2020 §7.3.4.2: "If the character following the REVERSE SOLIDUS is
not one of those shown [in the escape-sequence table] ... the reverse
solidus shall be ignored." Upstream's `default` case for an unrecognised
escape called `b.errorf(...)`, which - unlike its name suggests - panics
(`lex.go`'s `errorf` is `panic(fmt.Errorf(...))`, not a returned error), and
then appended the backslash and the character anyway. A real builder PDF in
the wild contains a content-stream literal string with an escape sequence
that is not one of the ones the spec defines (for example an escaped letter
that needed no escaping at all), which panicked the whole document on a
single stray backslash.

Fixed to match the spec: keep just the character, drop the backslash
silently, no error.

While fixing that, the same function's octal-escape handling
(`\ddd`, one to three octal digits) was checked against the same section of
the spec: "high-order overflow shall be ignored." Upstream additionally
called `b.errorf` (panicking, as above) whenever three octal digits added up
to more than 255 (`\777` = 511, for instance) - again a spec-legal case
upstream had turned into a crash. The overflow itself was already handled
correctly (`byte(x)` truncates to the low 8 bits); only the panic on the way
there was removed. Backslash followed by an end-of-line marker (line
continuation - CR, LF or CRLF) was checked too and was already correct; no
change was needed there.

## Patch 3: `helmcentral_export.go` - exported code and glyph-name tables

A new file, not a change to upstream source. It exports
`SimpleEncodingTable` (the WinAnsi, MacRoman and PDFDoc code tables) and
`GlyphNameRune` (the glyph-name table behind `/Differences`), both of which
upstream keeps private, and `Value.RawKeyDigest` (a SHA-256 of one dictionary
entry as the file holds it, a reference left unfollowed, for the font cache key). `backend/documents_pdf_fonts.go` decodes fonts code by
code with them, because the library's own encoders cannot say which codes they
failed to map and its `readCmap` trusts a count taken from the file.

## Patch 4: `ps.go` and `lex.go`, `Interpret` - inline image data

After the operator `ID`, `Interpret` skipped nothing: the image bytes were
tokenised, so a "(" in them swallowed the text up to the next ")" and a stray
")" or ">" failed the page. Now `Interpret` skips the raw bytes after `ID`
(`buffer.skipInlineImage`, `buffer.peek`) to an `EI` with white space before
it and white space or the end of the data after it, and whose next ten bytes
read as content (no byte above 0x7F, no control character other than white
space), as other readers do. It then calls `do` with `EI`. An image that never
ends gives no `EI`, so a caller can tell the page ended inside one. An `EI` that
fails only the white-space-before test, but passes the other two, also ends the
image, and `do` gets `EI!` instead: the end is a guess, and a caller flags the
page.

## Patch 5: `read.go`, `page.go` - recursion and loops a file controls

- `resolve`: an object stream the xref lists as stored inside another object
  stream (itself included) is refused; it recursed until the stack overflowed,
  which `recover` cannot catch (Patch 9 covers the same loop through the
  stream's own keys). `/Extends` hops are capped at 32, and the
  `/N` count of an object stream no longer spins at the end of its data.
- `readPrevXrefs`: a `/Prev` chain that returns to an offset it has read is an
  error.
- The cross-reference table is capped at 4,194,304 entries (`/Size`, and any
  index while it is read); `/W` entries are 0 to 8 bytes and not all zero.
- A stream carries at most 8 filters, and a predictor's `/Columns` is 0 to
  1,048,576.
- `Reader.Page` descends at most 64 Pages nodes.

## Patch 6: `lex.go`, `ps.go`, `read.go` - memory a file controls

- The operand stack of `Interpret` holds at most 262,144 values.
- One top-level object holds at most 1,048,576 array elements and dictionary
  entries in all (a string counts one per 16 bytes), and one string, name or
  keyword at most 4 MB. A breach panics with `limitError`, which
  `readObjectRecover` does not swallow, so the page fails.
- A stream decodes to at most 256 MB (`maxStreamBytes`), and an object stream
  read to find one object to 32 MB. Past either, the read fails with an error;
  it is never cut short without a word.

## Patch 7: `lex.go`, `readHexString` - hex string cut off by the end of the data

At the end of the data `readByte` gives a white space for ever, so a hex
string with no closing ">" looped. It now ends at the end of the data, as the
literal string reader does, and an odd last digit reads as if padded with 0.
The other lexer loops (names, keywords, comments, literal strings) already
ended there.

## Patch 8: `ps.go`, `Interpret` - several content streams

The streams of an array `/Contents` were joined with nothing between them, so
a "Tj" at the end of one and an "ET" at the start of the next read as the one
unknown word "TjET" and the text was lost. A newline now goes between them.

## Patch 9: `read.go`, `resolve` - an object stream that needs itself

A key of an object stream (`/Length`, `/N`, `/First`, `/Type`, `/Filter`,
`/DecodeParms`, `/Extends`) that is a reference to an object stored in that same
stream, or in one whose own keys lead back, needed the stream read to read the
stream and recursed until the stack overflowed. The `Reader` now keeps the object
streams being read; a second visit panics with a plain error.

## Patch 10: `ps.go`, `Interpret` - a long `/Contents` array

Every stream of the array was opened before the first was read, so a file listing
thousands of entries held a decoder for each at once. Each is now opened when the
one before it ends, and the decoded bytes of the whole array share one 256 MB cap.

## Known and left

- A decoded stream can be read from the start many times (every `resolve` into
  an object stream decodes it up to the object); the 32 MB cap bounds one
  read, not the sum, so a file of thousands of objects in a large object stream
  is slow, though a caller that checks its context between objects stops it.
- An `EI` inside image data, followed by white space and ten bytes of plain
  text, ends the image early. The caller flags the page only when no white space
  precedes that `EI` (`EI!`).
- Encrypted files: key derivation and `AES` block handling were not reviewed
  beyond the panics `recover` already catches.

## What was not changed

- PNG predictors other than "Up" (`10`, `11`, `13`, `14`, `15`) and TIFF
  predictor 2 remain explicit, unimplemented errors - not silently
  misdecoded, and not claimed as supported.
- Nothing else in this module was modified.
