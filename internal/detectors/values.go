package detectors

import (
	"strings"
	"unicode/utf8"
)

// Values finds the detector's values in text: candidates of its pattern that stand on their own and pass its own rules.
// Each span is a start and an end offset. The search goes on right after a value, and, for numbers written in groups,
// from the next group of a candidate that is not one: a value never hides the value beside it.
func (d Detector) Values(text string) [][2]int {
	var out [][2]int
	for pos := 0; pos < len(text); {
		loc := d.Pattern.FindStringIndex(text[pos:])
		if loc == nil {
			break
		}
		start, end := pos+loc[0], pos+loc[1]
		if e, ok := d.valueEnd(text, start, end); ok && e > start {
			out = append(out, [2]int{start, e})
			pos = e
			continue
		}
		pos = max(end, start+1)
		if d.TrimGroups || onlyDigits(text[start:end]) {
			if i := strings.IndexByte(text[start:end], ' '); i > 0 {
				pos = start + i + 1
			}
		}
	}
	return out
}

// valueEnd returns where the value that starts at start ends, without its trailing groups when the detector allows it.
func (d Detector) valueEnd(text string, start, end int) (int, bool) {
	if !beginsHere(text, start) {
		return 0, false
	}
	for {
		if endsHere(text, end) && (d.Validate == nil || d.Validate(d.Normalize(text[start:end]))) {
			return end, true
		}
		if !d.TrimGroups {
			return 0, false
		}
		cut := strings.LastIndexAny(text[start:end], " -")
		if cut <= 0 {
			return 0, false
		}
		end = start + cut
	}
}

// onlyDigits reports whether a candidate has digits and separators only.
func onlyDigits(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return !(r >= '0' && r <= '9') && !strings.ContainsRune(" -./", r) })
}

// beginsHere and endsHere reject a candidate that is part of a longer token, including the digits of a decimal number
// such as 7.6971174701310497. A comma is a separator, not a decimal mark: rows and lists write "1,<value>" far more
// often than text writes a number with that many decimals after a comma.
func beginsHere(text string, start int) bool {
	if start == 0 {
		return true
	}
	r, n := utf8.DecodeLastRuneInString(text[:start])
	at := start - n
	return !(r < utf8.RuneSelf && isASCIIAlnum(byte(r)) ||
		r == '.' && isASCIIDigit(text[start]) && at > 0 && isASCIIDigit(text[at-1]) ||
		r == '-' && isSign(text, at))
}

func endsHere(text string, end int) bool {
	if end >= len(text) {
		return true
	}
	c := text[end]
	return !(isASCIIAlnum(c) || c == '.' && end > 0 && isASCIIDigit(text[end-1]) && end+1 < len(text) && isASCIIDigit(text[end+1]))
}

// isSign reports whether the minus at i is a number's sign: at the start, or after a space, bracket, comma or operator.
func isSign(line string, i int) bool {
	return i == 0 || strings.IndexByte(" \t([{,=:", line[i-1]) >= 0
}
