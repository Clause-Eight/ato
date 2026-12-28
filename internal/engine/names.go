package engine

import (
	"path"
	"strings"

	"github.com/Clause-Eight/ato/v2/internal/detectors"
	"github.com/Clause-Eight/ato/v2/internal/domain"
)

// Names are printed: paths, column names, keys, table names. Personal data ends up in them (a file per customer, an
// object keyed by email address), so they are checked like content before anything is printed (GDPR Art. 5(1)(f)).

// nameChecker finds personal data in names.
type nameChecker struct{ dets []detectors.Detector }

// matches are the values found in a name, at medium confidence or above; an email address counts without a word
// next to it, since a name has no room for one. A bare time in milliseconds, common in the
// names of migrations and uploads, does not count.
func (c nameChecker) matches(name string) []domain.Finding {
	if !strings.Contains(name, "@") && countDigits(name) < 5 {
		return nil
	}
	var out []domain.Finding
	for _, f := range scanLine(lineContext{line: name, number: 1}, c.dets) {
		if f.Detector == "email" {
			if f.Sample || !mailDomain(f.Value) {
				continue
			}
			f.Confidence = max(f.Confidence, domain.Medium)
		}
		if f.Confidence >= domain.Medium && !f.Sample && (f.Keyword || !millisTimestamp(f.Value)) {
			out = append(out, f)
		}
	}
	return out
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

func mailDomain(address string) bool {
	_, host, _ := strings.Cut(address, "@")
	return host != "" && !isDigit(host[0]) && mailDomains[strings.ToLower(host[strings.LastIndexByte(host, '.')+1:])]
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

// part checks one part of a path, first without its extension, since `.txt` after an address would be read as its end.
func (c nameChecker) part(s string) []domain.Finding {
	if fs := c.matches(strings.TrimSuffix(s, path.Ext(s))); len(fs) > 0 {
		return fs
	}
	return c.matches(s)
}

// MaskNames returns a function that masks the personal data in a path or name.
func MaskNames(dets []detectors.Detector) func(string) string {
	c := nameChecker{dets}
	return func(p string) string {
		if !strings.Contains(p, "@") && countDigits(p) < 5 {
			return p
		}
		parts := strings.Split(p, "/")
		for i, s := range parts {
			parts[i] = mask(s, c.part(s))
		}
		return strings.Join(parts, "/")
	}
}

// MaskText masks the personal data in a message, such as an error that quotes a settings key.
func MaskText(s string, dets []detectors.Detector) string {
	return mask(s, nameChecker{dets}.matches(s))
}

func mask(s string, fs []domain.Finding) string {
	for i := len(fs) - 1; i >= 0; i-- {
		s = s[:fs[i].Span.Start] + fs[i].Masked + s[fs[i].Span.End:]
	}
	return s
}

// nameFindings reports the personal data in the names of the files a scan saw, once per file or folder.
func nameFindings(paths []string, dets []detectors.Detector) []domain.Finding {
	c, masked := nameChecker{dets}, MaskNames(dets)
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
			for k, f := range c.part(s) {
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
				f.Fingerprint = fingerprint(f.Detector, masked(at), "name", k)
				out = append(out, f)
			}
		}
	}
	return out
}

// MaskNames masks the personal data in every path, column and store name of a result, for printing. Paths masked this
// way no longer open a file, so it is called last.
func (r Result) MaskNames(dets []detectors.Detector) Result {
	m := MaskNames(dets)
	at := func(l domain.Location) domain.Location {
		l.Path = m(l.Path)
		return l
	}
	skipped := func(in []domain.Skipped) []domain.Skipped {
		out := make([]domain.Skipped, len(in))
		for i, s := range in {
			s.Path = m(s.Path)
			out[i] = s
		}
		return out
	}
	r.Findings = append([]domain.Finding(nil), r.Findings...)
	for i := range r.Findings {
		f := &r.Findings[i]
		f.Location, f.ColumnName = at(f.Location), m(f.ColumnName)
		if f.Kind == domain.KindField || f.Kind == domain.KindLifecycle {
			f.Masked = m(f.Masked)
		}
	}
	r.Inventory = append([]domain.InventoryEntry(nil), r.Inventory...)
	for i := range r.Inventory {
		f := &r.Inventory[i].Field
		f.Name, f.Container, f.Location = m(f.Name), m(f.Container), at(f.Location)
	}
	r.Recipients = append([]domain.RecipientUse(nil), r.Recipients...)
	for i := range r.Recipients {
		r.Recipients[i].Location = at(r.Recipients[i].Location)
	}
	removals := func(in []domain.Removal) []domain.Removal {
		out := make([]domain.Removal, len(in))
		for i, x := range in {
			x.Location = at(x.Location)
			out[i] = x
		}
		return out
	}
	r.Lifecycle = append([]domain.StoreLifecycle(nil), r.Lifecycle...)
	for i := range r.Lifecycle {
		l := &r.Lifecycle[i]
		l.Store, l.Erasure, l.Retention = m(l.Store), removals(l.Erasure), removals(l.Retention)
	}
	r.Stores = append([]domain.Store(nil), r.Stores...)
	for i := range r.Stores {
		r.Stores[i].Location = at(r.Stores[i].Location)
	}
	names := func(in []string) []string {
		out := make([]string, len(in))
		for i, s := range in {
			out[i] = m(s)
		}
		return out
	}
	set := &r.Summary.Settings
	set.Include, set.Exclude, r.Summary.LeftOut.GitIgnored = names(set.Include), names(set.Exclude), names(r.Summary.LeftOut.GitIgnored)
	r.Summary.FilesSkipped = skipped(r.Summary.FilesSkipped)
	r.Summary.Unreadable = skipped(r.Summary.Unreadable)
	r.Summary.Sampled = skipped(r.Summary.Sampled)
	return r
}
