package engine

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"path"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/Clause-Eight/ato/v2/internal/walk"
)

// A line is scanned whole up to maxLine bytes. A longer one, such as a minified export, is scanned in pieces: the
// first of maxLine bytes, the others of pieceSize, each cut after a separator so that no value is split.
const (
	maxLine   = 1 << 20
	pieceSize = 128 << 10
	// cutReach is how far back from the end of a piece a separator is looked for.
	cutReach = 4 << 10
)

// lineReader reads lines, handing out a line longer than the limit in pieces. No byte of a line is dropped.
type lineReader struct {
	r *bufio.Reader
	// carry is the part of the line after the last cut, ended says the whole line was read, and err is what ended it.
	carry []byte
	ended bool
	err   error
	more  bool
}

// next returns the next line or piece. more says the line goes on in the next piece.
func (l *lineReader) next() (text string, more bool, err error) {
	limit := maxLine
	if l.more {
		limit = pieceSize
	} else {
		l.carry, l.ended, l.err = nil, false, nil
	}
	for !l.ended && len(l.carry) <= limit {
		chunk, isPrefix, err := l.r.ReadLine()
		l.carry = append(l.carry, chunk...)
		if err != nil || !isPrefix {
			l.ended, l.err = true, err
		}
	}
	if len(l.carry) <= limit {
		text, l.carry, l.more = string(l.carry), nil, false
		return text, false, l.err
	}
	cut := cutAt(l.carry[:limit])
	text, l.more = string(l.carry[:cut]), true
	l.carry = append([]byte(nil), l.carry[cut:]...)
	return text, true, nil
}

// cutAt is where a piece ends: after the last separator between values, or else after the last character that is not
// part of a word, near its end. Text with neither, such as an embedded image, is cut at the limit.
func cutAt(b []byte) int {
	from := max(0, len(b)-cutReach)
	if i := bytes.LastIndexAny(b[from:], ",;}|\t"); i >= 0 {
		return from + i + 1
	}
	if i := bytes.LastIndexAny(b[from:], " \"'<>&="); i >= 0 {
		return from + i + 1
	}
	cut := len(b)
	for cut > from && !utf8.RuneStart(b[cut-1]) {
		cut--
	}
	if cut > from && b[cut-1] >= utf8.RuneSelf {
		cut--
	}
	return max(cut, 1)
}

// readable returns the text of a file, decoded from UTF-16 when it is written so, and whether it is text at all.
// Text with a few stray NUL bytes, as in logs, is text.
func readable(r *bufio.Reader) (*bufio.Reader, bool) {
	head, _ := r.Peek(headSize)
	if !walk.IsBinary(head) {
		return r, !bytes.HasPrefix(head, []byte("%PDF-"))
	}
	if order := utf16Order(head); order != nil {
		return bufio.NewReaderSize(&utf16Reader{r: r, order: order}, 64<<10), true
	}
	return r, mostlyText(head)
}

const headSize = 8000

// utf16Order recognises UTF-16 by its byte order mark or, without one, by the zero bytes that every second byte of
// mostly Latin text has. It is nil when the text it would give does not read like text.
func utf16Order(head []byte) binary.ByteOrder {
	var order binary.ByteOrder
	switch {
	case bytes.HasPrefix(head, []byte{0xff, 0xfe}):
		order = binary.LittleEndian
	case bytes.HasPrefix(head, []byte{0xfe, 0xff}):
		order = binary.BigEndian
	default:
		var zero [2]int
		for i, b := range head {
			if b == 0 {
				zero[i%2]++
			}
		}
		pairs := len(head) / 2
		switch {
		case pairs < 2:
			return nil
		case zero[1]*10 >= pairs*7 && zero[0]*20 <= pairs:
			order = binary.LittleEndian
		case zero[0]*10 >= pairs*7 && zero[1]*20 <= pairs:
			order = binary.BigEndian
		default:
			return nil
		}
	}
	units := make([]uint16, 0, len(head)/2)
	for i := 0; i+1 < len(head); i += 2 {
		units = append(units, order.Uint16(head[i:]))
	}
	odd := 0
	for _, r := range utf16.Decode(units) {
		if r == unicode.ReplacementChar || unicode.IsControl(r) && !strings.ContainsRune("\t\n\r\f", r) {
			odd++
		}
	}
	if odd*50 > len(units) {
		return nil
	}
	return order
}

// utf16Reader turns UTF-16 into UTF-8.
type utf16Reader struct {
	r     io.Reader
	order binary.ByteOrder
	high  uint16
	begun bool
	out   bytes.Buffer
	err   error
}

func (u *utf16Reader) Read(p []byte) (int, error) {
	var buf [4096]byte
	for u.out.Len() == 0 && u.err == nil {
		n, err := io.ReadFull(u.r, buf[:])
		if err == io.ErrUnexpectedEOF {
			err = io.EOF
		}
		u.err = err
		for i := 0; i+1 < n; i += 2 {
			u.unit(u.order.Uint16(buf[i:]))
		}
	}
	if u.out.Len() > 0 {
		return u.out.Read(p)
	}
	return 0, u.err
}

func (u *utf16Reader) unit(c uint16) {
	first := !u.begun
	u.begun = true
	switch {
	case first && c == 0xfeff:
	case u.high != 0:
		r := utf16.DecodeRune(rune(u.high), rune(c))
		u.high = 0
		u.out.WriteRune(r)
	case c >= 0xd800 && c < 0xdc00:
		u.high = c
	default:
		u.out.WriteRune(rune(c))
	}
}

// mostlyText reports whether bytes with a NUL among them are still text: few NULs and hardly any other control bytes.
func mostlyText(head []byte) bool {
	nul, control := 0, 0
	for _, b := range head {
		switch {
		case b == 0:
			nul++
		case b < 0x20 && b != '\t' && b != '\n' && b != '\r' && b != '\f' && b != 0x1b:
			control++
		}
	}
	return nul*20 <= len(head) && control*100 <= len(head)
}

// textExts are extensions of files that hold text or data; content that is not text under one of them was not read,
// not left out as an image or a program would be.
var textExts = map[string]bool{".txt": true, ".log": true, ".csv": true, ".tsv": true, ".tab": true, ".json": true, ".jsonl": true,
	".ndjson": true, ".xml": true, ".yml": true, ".yaml": true, ".sql": true, ".dump": true, ".bak": true, ".md": true, ".html": true,
	".htm": true, ".env": true, ".ini": true, ".conf": true, ".eml": true, ".vcf": true, ".ldif": true}

func textName(rel string) bool { return textExts[strings.ToLower(path.Ext(rel))] }
