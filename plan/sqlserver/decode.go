// Package sqlserver reads SQL Server showplan XML into the plan model.
package sqlserver

import (
	"bytes"
	"encoding/binary"
	"regexp"
	"unicode/utf16"
	"unicode/utf8"
)

// MaxPlanBytes is the largest plan file read (spec section 6).
const MaxPlanBytes = 64 << 20

var prolog = regexp.MustCompile(`(?s)^\s*<\?xml.*?\?>`)

// Decode returns the plan as UTF-8 XML without its prolog. The encoding is
// detected from the bytes, as extract.py load_plan does, and the encoding the
// prolog declares is ignored: a plan re-saved by an editor is often UTF-8
// still declaring encoding="utf-16". Detection order: a byte order mark for
// UTF-16 LE, UTF-16 BE or UTF-8; then a zero second byte means UTF-16 LE
// without mark, a zero first byte UTF-16 BE without mark; anything else is
// UTF-8. Invalid sequences become the replacement character, as
// errors="replace" does there.
func Decode(raw []byte) ([]byte, error) {
	var text []byte
	switch {
	case bytes.HasPrefix(raw, []byte{0xFF, 0xFE}):
		text = fromUTF16(raw[2:], binary.LittleEndian)
	case bytes.HasPrefix(raw, []byte{0xFE, 0xFF}):
		text = fromUTF16(raw[2:], binary.BigEndian)
	case bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}):
		text = raw[3:]
	case len(raw) > 1 && raw[1] == 0:
		text = fromUTF16(raw, binary.LittleEndian)
	case len(raw) > 1 && raw[0] == 0:
		text = fromUTF16(raw, binary.BigEndian)
	default:
		text = raw
	}
	if !utf8.Valid(text) {
		text = bytes.ToValidUTF8(text, []byte(string(utf8.RuneError)))
	}
	if loc := prolog.FindIndex(text); loc != nil {
		text = text[loc[1]:]
	}
	return bytes.TrimSpace(text), nil
}

// fromUTF16 converts UTF-16 bytes to UTF-8. A trailing odd byte is dropped.
func fromUTF16(b []byte, order binary.ByteOrder) []byte {
	units := make([]uint16, len(b)/2)
	for i := range units {
		units[i] = order.Uint16(b[2*i:])
	}
	out := make([]byte, 0, len(units)+len(units)/2)
	for _, r := range utf16.Decode(units) {
		out = utf8.AppendRune(out, r)
	}
	return out
}
