package report

import (
	"fmt"
	"html/template"
	"io"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/Clause-Eight/ato/v2/internal/domain"
)

// The HTML report of a scan has two readers. The first printed page is for a privacy lead: the result, the kinds of
// data and what was not looked at. The findings follow for a developer: the surest first, then by kind and by file,
// with repeats in one line.

func init() { register("html", writeHTML) }

// shownAtFirst is how many files of a kind, and places in a file, are open when the page is; the rest is one key
// press away, and on paper it is printed. Findings of high confidence are always open.
const shownAtFirst = 10

// pathsPerReason is how many unread files are named on the first page for each reason. The full list ends the page.
const pathsPerReason = 3

type findingsPage struct {
	CSS                 template.CSS
	Tool, Version, Root string
	Result, Scanned     string
	Kinds               []kindCount
	Levels              []findingLevel
	notLookedAt
	High, Medium, Low, N int
}

// notLookedAt is the part every HTML report has: the files not read, and what settings left out. The first page names
// a few files for each reason; UnreadAll is set when that leaves some out, and ends the page.
type notLookedAt struct {
	Unread      []reasonGroup
	UnreadCount int
	UnreadAll   []domain.Skipped
	LeftOut     []string
	Complete    bool
	Limit       string
}

func whatWasNotLookedAt(s domain.Summary) notLookedAt {
	notRead := unread(s)
	out := notLookedAt{Unread: byReason(notRead), UnreadCount: len(notRead), LeftOut: leftOut(s), Complete: Complete(s)}
	for _, g := range out.Unread {
		if g.More > 0 {
			out.UnreadAll = notRead
		}
	}
	return out
}

type kindCount struct {
	Title, Countries, ID         string
	High, Medium, Low, FileCount int
}

type findingLevel struct {
	Confidence domain.Confidence
	Count      int
	Kinds      []findingKind
}

type findingKind struct {
	ID, Title, Countries, Why string
	Count, FileCount          int
	Files, More               []findingFile
}

type findingFile struct {
	Path, Why    string
	Count        int
	Places, More []findingPlace
}

// findingPlace is one masked value, or the same one on several lines.
type findingPlace struct {
	Lines               []int
	Masked, Column, Why string
}

// Where names the lines, three or more in a row as a range.
func (p findingPlace) Where() string {
	if len(p.Lines) == 0 {
		return ""
	}
	var parts []string
	for i := 0; i < len(p.Lines); {
		j := i
		for j+1 < len(p.Lines) && p.Lines[j+1] == p.Lines[j]+1 {
			j++
		}
		if j-i < 2 {
			parts = append(parts, fmt.Sprint(p.Lines[i]))
			i++
			continue
		}
		parts = append(parts, fmt.Sprintf("%d to %d", p.Lines[i], p.Lines[j]))
		i = j + 1
	}
	return plural(len(p.Lines), "line ", "lines ") + strings.Join(parts, ", ")
}

// reasonGroup is the files left unread for one reason.
type reasonGroup struct {
	Reason string
	Count  int
	Paths  []string
	More   int
}

// writeHTML writes one self-contained page for people who do not use the command line. It loads nothing from
// the network, and its content security policy forbids it to.
func writeHTML(w io.Writer, r Report, _ Options) error {
	page := findingsPage{
		CSS: htmlCSS("style.css") + htmlCSS("findings.css"), Tool: Product, Version: r.Version, Root: r.Root, N: len(r.Findings),
		Scanned: files(r.Summary.FilesScanned) + " scanned", Kinds: countKinds(r.Findings),
		notLookedAt: whatWasNotLookedAt(r.Summary),
	}
	page.Limit = Product + " finds the identifiers and field names it knows. A short report is not proof that there is no other personal data."
	ids := map[string]string{}
	for _, k := range page.Kinds {
		ids[k.Title] = k.ID
		page.High, page.Medium, page.Low = page.High+k.High, page.Medium+k.Medium, page.Low+k.Low
	}
	page.Levels = levels(r.Findings, ids)
	page.Result = result(r, page.High)
	return htmlTemplates.ExecuteTemplate(w, "findings.html", page)
}

func result(r Report, high int) string {
	n := len(r.Findings)
	if n == 0 {
		return verdict(r.Summary)
	}
	return fmt.Sprintf("%d %s in %s, %d of high confidence", n, plural(n, "finding", "findings"), files(countFiles(r.Findings)), high)
}

// groupBy splits findings by key and keeps the order in which the keys first appear.
func groupBy(fs []domain.Finding, key func(domain.Finding) string) [][]domain.Finding {
	index := map[string]int{}
	var out [][]domain.Finding
	for _, f := range fs {
		k := key(f)
		i, ok := index[k]
		if !ok {
			i = len(out)
			index[k] = i
			out = append(out, nil)
		}
		out[i] = append(out[i], f)
	}
	return out
}

func byTitle(f domain.Finding) string { return f.Title() }
func byPath(f domain.Finding) string  { return f.Location.Path }

// countKinds counts each kind of data, those with the surest findings first.
func countKinds(fs []domain.Finding) []kindCount {
	var out []kindCount
	for _, g := range groupBy(fs, byTitle) {
		k := kindCount{Title: g[0].Title(), Countries: countries(g), FileCount: countFiles(g)}
		for _, f := range g {
			switch f.Confidence {
			case domain.High:
				k.High++
			case domain.Medium:
				k.Medium++
			default:
				k.Low++
			}
		}
		out = append(out, k)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.High != b.High {
			return a.High > b.High
		}
		if a.Medium != b.Medium {
			return a.Medium > b.Medium
		}
		if a.Low != b.Low {
			return a.Low > b.Low
		}
		return a.Title < b.Title
	})
	for i := range out {
		out[i].ID = fmt.Sprintf("kind-%d", i+1)
	}
	return out
}

func countries(fs []domain.Finding) string {
	var out []string
	for _, f := range fs {
		for _, c := range f.Countries() {
			if c != "" && !slices.Contains(out, c) {
				out = append(out, c)
			}
		}
	}
	return strings.Join(out, ", ")
}

// levels groups the findings by confidence, kind and file. The first group of each kind takes the kind's ID, so the
// table of kinds links to its surest findings.
func levels(fs []domain.Finding, ids map[string]string) []findingLevel {
	var out []findingLevel
	for _, c := range []domain.Confidence{domain.High, domain.Medium, domain.Low} {
		var at []domain.Finding
		for _, f := range fs {
			if f.Confidence == c || (c == domain.Low && f.Confidence < domain.Low) {
				at = append(at, f)
			}
		}
		if len(at) == 0 {
			continue
		}
		level := findingLevel{Confidence: c, Count: len(at)}
		for _, g := range groupBy(at, byTitle) {
			k := kindOf(g, c == domain.High)
			k.ID = ids[k.Title]
			delete(ids, k.Title)
			level.Kinds = append(level.Kinds, k)
		}
		sort.SliceStable(level.Kinds, func(i, j int) bool {
			a, b := level.Kinds[i], level.Kinds[j]
			if a.Count != b.Count {
				return a.Count > b.Count
			}
			return a.Title < b.Title
		})
		out = append(out, level)
	}
	return out
}

func kindOf(fs []domain.Finding, showAll bool) findingKind {
	k := findingKind{Title: fs[0].Title(), Countries: countries(fs), Count: len(fs)}
	shared := sharedReasons(fs, nil)
	k.Why = strings.Join(shared, "; ")
	for _, g := range groupBy(fs, byPath) {
		k.Files = append(k.Files, fileOf(g, shared, showAll))
	}
	sort.SliceStable(k.Files, func(i, j int) bool { return k.Files[i].Path < k.Files[j].Path })
	k.FileCount = len(k.Files)
	k.Files, k.More = split(k.Files, showAll)
	return k
}

func fileOf(fs []domain.Finding, said []string, showAll bool) findingFile {
	f := findingFile{Path: fs[0].Location.Path, Count: len(fs)}
	shared := sharedReasons(fs, said)
	f.Why = strings.Join(shared, "; ")
	said = slices.Concat(said, shared)
	for _, same := range groupBy(fs, func(f domain.Finding) string {
		return f.Masked + "\x00" + f.ColumnName + "\x00" + strings.Join(f.Reasons, "\x00")
	}) {
		p := findingPlace{Masked: same[0].Masked, Column: same[0].ColumnName, Why: strings.Join(sharedReasons(same, said), "; ")}
		for _, s := range same {
			if n := s.Location.Line; n > 0 && !slices.Contains(p.Lines, n) {
				p.Lines = append(p.Lines, n)
			}
		}
		slices.Sort(p.Lines)
		f.Places = append(f.Places, p)
	}
	f.Places, f.More = split(f.Places, showAll)
	return f
}

// sharedReasons are the reasons that all findings give and that were not said yet. A reason is said once, as high up
// as it holds: for the kind, for the file, or for the place.
func sharedReasons(fs []domain.Finding, said []string) []string {
	var out []string
	for _, reason := range fs[0].Reasons {
		missing := func(f domain.Finding) bool { return !slices.Contains(f.Reasons, reason) }
		if !slices.Contains(said, reason) && !slices.ContainsFunc(fs, missing) {
			out = append(out, reason)
		}
	}
	return out
}

// split keeps the first entries in view. It never folds away a single one: the line that says so is as long.
func split[T any](xs []T, showAll bool) (shown, more []T) {
	if showAll || len(xs) <= shownAtFirst+1 {
		return xs, nil
	}
	return xs[:shownAtFirst], xs[shownAtFirst:]
}

func byReason(skipped []domain.Skipped) []reasonGroup {
	index := map[string]int{}
	var out []reasonGroup
	for _, s := range skipped {
		i, ok := index[s.Reason]
		if !ok {
			i = len(out)
			index[s.Reason] = i
			out = append(out, reasonGroup{Reason: s.Reason})
		}
		out[i].Count++
		if len(out[i].Paths) < pathsPerReason {
			out[i].Paths = append(out[i].Paths, s.Path)
		} else {
			out[i].More++
		}
	}
	return out
}

// leftOut are the things a reader would otherwise not know are missing: settings, comments, the baseline, and files
// that hold nothing ATO reads, such as pictures.
func leftOut(s domain.Summary) []string {
	var out []string
	for _, l := range SettingsLines(s) {
		out = append(out, sentence(l))
	}
	if n := s.Ignored; n > 0 {
		out = append(out, fmt.Sprintf("Not shown: %d %s ignored by a comment in the file", n, plural(n, "finding", "findings")))
	}
	if n := s.Baselined; n > 0 {
		out = append(out, fmt.Sprintf("Not shown: %d %s already in the baseline", n, plural(n, "finding", "findings")))
	}
	var skipped, sampled []domain.Skipped
	for _, k := range s.FilesSkipped {
		if !k.NotRead {
			skipped = append(skipped, k)
		}
	}
	for _, k := range s.Sampled {
		if !k.NotRead {
			sampled = append(sampled, k)
		}
	}
	for _, g := range byReason(skipped) {
		out = append(out, fmt.Sprintf("Skipped: %s (%s)", files(g.Count), g.Reason))
	}
	for _, g := range byReason(sampled) {
		out = append(out, fmt.Sprintf("Read in part: %s (%s)", files(g.Count), g.Reason))
	}
	return out
}

// sentence starts a line with a capital letter, unless it starts with the name of a setting.
func sentence(s string) string {
	first, _, _ := strings.Cut(s, " ")
	if first == "" || strings.Contains(first, "_") {
		return s
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}
