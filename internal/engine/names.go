package engine

import (
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/Clause-Eight/ato/v2/internal/detectors"
	"github.com/Clause-Eight/ato/v2/internal/domain"
)

// Names are printed: paths, column names, keys, table names. Personal data ends up in them (a file per customer, an
// object keyed by email address), so they are checked like content before anything is printed (GDPR Art. 5(1)(f)).

// nameChecker finds personal data in names.
type nameChecker struct {
	dets []detectors.Detector
	// text is set for text that is not a name, where 7.6971174701310497 is a decimal number.
	text bool
}

// matches are the values found in a name, at medium confidence or above; an email address counts without a word
// next to it, since a name has no room for one. A bare time in milliseconds, common in the names of migrations and
// uploads, does not count, unless it has the date of birth and check digit of a personal number.
func (c nameChecker) matches(name string) []domain.Finding {
	if !strings.ContainsAny(name, "@%") && countDigits(name) < 5 {
		return nil
	}
	var out []domain.Finding
	for _, f := range c.scan(name) {
		if f.Detector == "email" {
			if f.Sample || !mailAddress(&f, name) {
				continue
			}
			f.Confidence = max(f.Confidence, domain.Medium)
		}
		if f.Confidence >= domain.Medium && !f.Sample && (f.Keyword || distinct[f.Detector] || !millisTimestamp(f.Value)) {
			out = append(out, f)
		}
	}
	return out
}

// longDecimal is a computed number written in full, as in loss-0.4926971174701310.ckpt.
var longDecimal = regexp.MustCompile(`^\d\.\d{14}`)

// scan finds values in a name. In the name of a file a dot or a dash is a separator, not a decimal mark or a sign, so the
// name is also read with those written as underscores. Short numbers are left out there: versions are full of them.
func (c nameChecker) scan(name string) []domain.Finding {
	fs := scanLine(lineContext{line: name, number: 1, name: true}, c.dets)
	if c.text {
		return fs
	}
	b := []byte(name)
	for i := range b {
		if i > 0 && longDecimal.MatchString(name[i-1:]) && (i == 1 || !isAlnum(rune(name[i-2]))) {
			continue
		}
		switch {
		case b[i] == '.' && i > 0 && i+1 < len(b) && isDigit(b[i-1]) && isDigit(b[i+1]), b[i] == '-' && (i == 0 || !isAlnum(rune(b[i-1]))):
			b[i] = '_'
		}
	}
	if string(b) == name {
		return fs
	}
	found := len(fs)
	for _, f := range scanLine(lineContext{line: string(b), number: 1, name: true}, c.dets) {
		known := slices.ContainsFunc(fs[:found], func(k domain.Finding) bool { return f.Span.Start < k.Span.End && k.Span.Start < f.Span.End })
		if !known && len(f.Value) >= 10 {
			fs = append(fs, f)
		}
	}
	slices.SortFunc(fs, func(a, b domain.Finding) int { return a.Span.Start - b.Span.Start })
	return fs
}

// mailDomains are the endings that make an @ in a name an email address and not a version, a scale or a unit, as in
// icon@2x.png or getty@tty1.service: the countries' own and the common general ones.
var mailDomains = func() map[string]bool {
	m := map[string]bool{}
	for _, d := range strings.Fields("com net org info biz eu io co me dev app ai gr uk us ca au") {
		m[d] = true
	}
	for _, c := range append(append([]string{}, domain.MemberStates...), domain.OtherCountries...) {
		m[strings.ToLower(c)] = true
	}
	return m
}()

// mailAddress cuts an address found in a name after its last known ending, since a name goes on with others, as in
// a@b.eu.tar.gz. It is false when there is none.
func mailAddress(f *domain.Finding, name string) bool {
	local, host, _ := strings.Cut(f.Value, "@")
	if host == "" || isDigit(host[0]) {
		return false
	}
	labels := strings.Split(host, ".")
	for n := len(labels); n > 1; n-- {
		// A date or a word can follow with a dash: a@b.eu-2026-01-05.pdf.
		last, _, _ := strings.Cut(labels[n-1], "-")
		if !mailDomains[strings.ToLower(last)] {
			continue
		}
		address := local + "@" + strings.Join(append(slices.Clone(labels[:n-1]), last), ".")
		rest := f.Value[len(address):]
		if !strings.HasSuffix(name[:f.Span.End], rest) {
			return true // the ending is encoded, so the whole is masked
		}
		if d, ok := detectors.Get(f.Detector); ok && rest != "" {
			f.Value, f.Span.End, f.Masked = address, f.Span.End-len(rest), d.Mask(address)
		}
		return true
	}
	return false
}

// holdsValue reports whether a name is or contains personal data, including a person's full name.
func (c nameChecker) holdsValue(name string) bool {
	return len(c.matches(name)) > 0 || fullName(name)
}

// fullName reports whether text is two to four capitalised words that are all known names.
func fullName(s string) bool {
	words := strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '-' })
	if len(words) < 2 || len(words) > 4 {
		return false
	}
	for _, w := range words {
		if !nameWord(w) || !detectors.KnownName(w) {
			return false
		}
	}
	return true
}

// Masker masks the personal data in names and messages: whatever is printed and comes from the scanned folder, such as
// a path, a column, an expression in the code, a resource in Terraform or the text of an error, goes through it.
type Masker struct{ c nameChecker }

// NewMasker masks what the given detectors find.
func NewMasker(dets []detectors.Detector) Masker { return Masker{nameChecker{dets: dets}} }

// Text masks s, and writes control characters as escapes, so that a name cannot start a new line in a log or change
// what a terminal shows. The parts of a path are looked at one by one.
func (m Masker) Text(s string) string {
	parts := strings.Split(s, "/")
	for i, p := range parts {
		for fs := m.c.matches(p); len(fs) > 0; fs = fs[:len(fs)-1] {
			f := fs[len(fs)-1]
			p = p[:f.Span.Start] + f.Masked + p[f.Span.End:]
		}
		parts[i] = p
	}
	return escapeControl(strings.Join(parts, "/"))
}

// Lines masks text of several lines, such as a diff, and leaves its layout alone.
func (m Masker) Lines(s string) string {
	m.c.text = true
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		cells := strings.Split(l, "\t")
		for j, c := range cells {
			cells[j] = m.Text(c)
		}
		lines[i] = strings.Join(cells, "\t")
	}
	return strings.Join(lines, "\n")
}

func escapeControl(s string) string {
	if strings.IndexFunc(s, unicode.IsControl) < 0 {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if unicode.IsControl(r) {
			b.WriteString(strings.Trim(strconv.QuoteRune(r), "'"))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Mask returns a copy of v, such as a scan result or a data map, with every text in it masked for printing. It goes
// through all fields, so that one added later is masked too; notNames are the only ones it leaves out.
func Mask[T any](m Masker, v T) T {
	var out T
	m.copy(reflect.ValueOf(&out).Elem(), reflect.ValueOf(&v).Elem())
	return out
}

// notNames are the fields of a finding that are not text from the scanned folder, or are masked by its detector.
var notNames = map[string]bool{"Value": true, "Fingerprint": true, "Masked": true}

func (m Masker) copy(to, from reflect.Value) {
	switch from.Kind() {
	case reflect.String:
		to.SetString(m.Text(from.String()))
	case reflect.Struct:
		to.Set(from)
		f, finding := from.Interface().(domain.Finding)
		for i := range from.NumField() {
			name := from.Type().Field(i).Name
			if finding && notNames[name] && (name != "Masked" || f.Kind == domain.KindValue) {
				continue
			}
			m.copy(to.Field(i), from.Field(i))
		}
	case reflect.Slice:
		if from.IsNil() {
			return
		}
		to.Set(reflect.MakeSlice(from.Type(), from.Len(), from.Len()))
		for i := range from.Len() {
			m.copy(to.Index(i), from.Index(i))
		}
	case reflect.Map:
		if from.IsNil() {
			return
		}
		to.Set(reflect.MakeMapWithSize(from.Type(), from.Len()))
		for it := from.MapRange(); it.Next(); {
			k, v := reflect.New(from.Type().Key()).Elem(), reflect.New(from.Type().Elem()).Elem()
			m.copy(k, it.Key())
			m.copy(v, it.Value())
			to.SetMapIndex(k, v)
		}
	case reflect.Pointer:
		if from.IsNil() {
			return
		}
		to.Set(reflect.New(from.Type().Elem()))
		m.copy(to.Elem(), from.Elem())
	default:
		to.Set(from)
	}
}

// nameFindings reports the personal data in the names of the files a scan saw, once per file or folder.
func nameFindings(paths []string, dets []detectors.Detector) []domain.Finding {
	m := NewMasker(dets)
	seen := map[string]bool{}
	var out []domain.Finding
	for _, p := range paths {
		parts := strings.Split(p, "/")
		for i, s := range parts {
			at := strings.Join(parts[:i+1], "/")
			if seen[at] {
				continue
			}
			seen[at] = true
			for k, f := range m.c.matches(s) {
				f.Kind = domain.KindFile
				f.Location = domain.Location{Path: p, Line: 1, Column: 1}
				f.Span = domain.Span{}
				f.TestPath = IsTestPath(p)
				where := "in the name of the file"
				if i < len(parts)-1 {
					where = "in the name of a folder"
				}
				f.Reasons = append(f.Reasons, where)
				// The path holds the value, so the fingerprint is built from the masked path.
				f.Fingerprint = fingerprint(f.Detector, m.Text(at), "name", k)
				out = append(out, f)
			}
		}
	}
	return out
}
