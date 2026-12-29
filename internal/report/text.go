package report

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/Clause-Eight/ato/v2/internal/domain"
)

func init() { register("text", writeText) }

// Without All, text output shows this many files of a kind and this many findings of it in each file.
const (
	maxTextFiles = 10
	maxTextLines = 3
)

// findingGroup holds the findings of one kind at one confidence.
type findingGroup struct {
	title      string
	confidence domain.Confidence
	findings   []domain.Finding
	files      int
}

// groups sorts findings by what matters: high confidence first, and within a confidence the kinds found least often,
// so that a common one does not bury them. Findings of a kind keep their order.
func groups(fs []domain.Finding) []*findingGroup {
	type key struct {
		title      string
		confidence domain.Confidence
	}
	byKey := map[key]*findingGroup{}
	var out []*findingGroup
	for _, f := range fs {
		k := key{f.Title(), f.Confidence}
		g := byKey[k]
		if g == nil {
			g = &findingGroup{title: k.title, confidence: k.confidence}
			byKey[k] = g
			out = append(out, g)
		}
		g.findings = append(g.findings, f)
	}
	for _, g := range out {
		// Findings in the same file are listed together, whatever order they came in.
		sort.SliceStable(g.findings, func(i, j int) bool { return g.findings[i].Location.Path < g.findings[j].Location.Path })
		g.files = countFiles(g.findings)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.confidence != b.confidence {
			return a.confidence > b.confidence
		}
		if len(a.findings) != len(b.findings) {
			return len(a.findings) < len(b.findings)
		}
		return a.title < b.title
	})
	return out
}

func (g *findingGroup) heading() string {
	return fmt.Sprintf("%-6s  %s: %d in %s", g.confidence, g.title, len(g.findings), files(g.files))
}

// writeText starts with a summary by kind, lists the findings by kind, most certain first, and ends with the result,
// which is what stays on the screen.
func writeText(w io.Writer, r Report, opts Options) error {
	var b strings.Builder
	gs := groups(r.Findings)
	if len(gs) > 1 {
		for _, g := range gs {
			b.WriteString(g.heading() + "\n")
		}
		b.WriteString("\n")
	}
	var left []domain.Finding
	for _, g := range gs {
		b.WriteString(g.heading() + "\n")
		left = append(left, g.write(&b, opts)...)
		b.WriteString("\n")
	}
	if n := len(left); n > 0 {
		fmt.Fprintf(&b, "%d %s not listed%s; --all lists every one\n\n", n, plural(n, "finding", "findings"), Sensitive(left))
	}
	for _, l := range append(UnreadLines(r.Summary), SettingsLines(r.Summary)...) {
		b.WriteString("ato: " + l + "\n")
	}
	b.WriteString(summaryLine(r, countFiles(r.Findings)) + "\n")
	_, err := io.WriteString(w, b.String())
	return err
}

// Sensitive names the special-category data and the national numbers among findings that are not listed, so that a count
// never stands for them without saying so.
func Sensitive(fs []domain.Finding) string {
	has := map[string]bool{}
	for _, f := range fs {
		if f.Special != "" {
			has[specialWords(string(f.Special))] = true
		}
		if f.National || f.Category == domain.CategoryIdentifier {
			has["national numbers"] = true
		}
	}
	if len(has) == 0 {
		return ""
	}
	var kinds []string
	for _, s := range domain.Protected {
		if w := specialWords(string(s)); has[w] {
			kinds = append(kinds, w)
		}
	}
	if has["national numbers"] {
		kinds = append(kinds, "national numbers")
	}
	return ", with " + joinAnd(kinds) + " among them"
}

// sensitive is Sensitive for findings of a group, whose heading already says what a value is.
func (g *findingGroup) sensitive(fs []domain.Finding) string {
	if g.findings[0].Kind == domain.KindValue {
		return ""
	}
	return Sensitive(fs)
}

// write lists the findings of a group by file, a reason only when it differs from the one above, and returns the
// findings it left out.
func (g *findingGroup) write(b *strings.Builder, opts Options) []domain.Finding {
	var left, elsewhere []domain.Finding
	seenFiles, inFile := 0, 0
	path, reasons := "", ""
	more := func() {
		if n := inFile - maxTextLines; n > 0 && !opts.All {
			fmt.Fprintf(b, "    and %d more in this file%s\n", n, g.sensitive(left[len(left)-n:]))
		}
	}
	for i, f := range g.findings {
		if i == 0 || f.Location.Path != path {
			if seenFiles <= maxTextFiles {
				more()
			}
			path, inFile = f.Location.Path, 0
			seenFiles++
			if opts.All || seenFiles <= maxTextFiles {
				b.WriteString("  " + path + "\n")
			}
		}
		inFile++
		if !opts.All && (seenFiles > maxTextFiles || inFile > maxTextLines) {
			left = append(left, f)
			if seenFiles > maxTextFiles {
				elsewhere = append(elsewhere, f)
			}
			continue
		}
		value := f.Masked
		if opts.ShowValues {
			value = f.Value
		}
		if f.ColumnName != "" {
			value += fmt.Sprintf("  in column %q", f.ColumnName)
		}
		fmt.Fprintf(b, "    %d:%d  %s\n", f.Location.Line, f.Location.Column, value)
		if why := strings.Join(f.Reasons, "; "); why != reasons {
			reasons = why
			if why != "" {
				fmt.Fprintf(b, "          %s\n", why)
			}
		}
	}
	if seenFiles <= maxTextFiles {
		more()
	}
	if n := g.files - maxTextFiles; n > 0 && !opts.All {
		fmt.Fprintf(b, "  and %d more %s%s\n", n, plural(n, "file", "files"), g.sensitive(elsewhere))
	}
	return left
}

func summaryLine(r Report, files int) string {
	n := len(r.Findings)
	parts := []string{}
	switch n {
	case 0:
		parts = append(parts, verdict(r.Summary))
	case 1:
		parts = append(parts, "1 finding in 1 file")
	default:
		parts = append(parts, fmt.Sprintf("%d findings in %d %s", n, files, plural(files, "file", "files")))
	}
	parts = append(parts, fmt.Sprintf("%d %s scanned", r.Summary.FilesScanned, plural(r.Summary.FilesScanned, "file", "files")))
	if k := len(r.Summary.FilesSkipped); k > 0 {
		parts = append(parts, fmt.Sprintf("%d skipped", k))
	}
	if k := len(r.Summary.Sampled); k > 0 {
		parts = append(parts, fmt.Sprintf("%d sampled", k))
	}
	if k := r.Summary.Ignored; k > 0 {
		parts = append(parts, fmt.Sprintf("%d ignored by comment", k))
	}
	if k := r.Summary.Baselined; k > 0 {
		parts = append(parts, fmt.Sprintf("%d in the baseline", k))
	}
	if k := len(r.Summary.Unreadable); k > 0 {
		parts = append(parts, fmt.Sprintf("%d unreadable", k))
	}
	if k := len(NotRead(domain.Summary{FilesSkipped: r.Summary.FilesSkipped})); k > 0 {
		parts = append(parts, fmt.Sprintf("%d not read in full", k))
	}
	return strings.Join(parts, " · ")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// NotRead lists the skipped and sampled files that may hold personal data and were not read in full.
func NotRead(s domain.Summary) []domain.Skipped {
	var out []domain.Skipped
	for _, k := range append(append([]domain.Skipped{}, s.FilesSkipped...), s.Sampled...) {
		if k.NotRead {
			out = append(out, k)
		}
	}
	return out
}
