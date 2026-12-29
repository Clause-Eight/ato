package report

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/Clause-Eight/ato/v2/internal/domain"
)

func htmlOf(t *testing.T, r Report) string {
	t.Helper()
	var buf bytes.Buffer
	if err := Write("html", &buf, r, Options{ShowValues: true}); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func finding(label, path string, line int, c domain.Confidence, reasons ...string) domain.Finding {
	return domain.Finding{Label: label, Country: "EU", Location: domain.Location{Path: path, Line: line}, Value: sentinel, Masked: "••••", Confidence: c, Reasons: reasons}
}

// inOrder fails when the parts are missing or come in another order.
func inOrder(t *testing.T, page string, parts ...string) {
	t.Helper()
	at := 0
	for _, p := range parts {
		i := strings.Index(page[at:], p)
		if i < 0 {
			t.Fatalf("%q is missing, or comes too early", p)
		}
		at += i + len(p)
	}
}

func TestHTMLPutsTheSurestFindingsFirst(t *testing.T) {
	page := htmlOf(t, Report{Findings: []domain.Finding{
		finding("Email address", "a.md", 1, domain.Low), finding("Email address", "b.md", 2, domain.Medium), finding("IBAN", "z.csv", 3, domain.High),
	}, Summary: domain.Summary{FilesScanned: 3}})
	inOrder(t, page, "3 findings in 3 files, 1 of high confidence", `<a href="#kind-1">IBAN</a>`, `<a href="#kind-2">Email address</a>`,
		"What was not looked at", "High confidence", `id="kind-1"`, "z.csv", "Medium confidence", `id="kind-2"`, "b.md", "Low confidence", "a.md")
	for i := 1; i <= 2; i++ {
		if n := strings.Count(page, fmt.Sprintf(`id="kind-%d"`, i)); n != 1 {
			t.Errorf("kind-%d is used %d times", i, n)
		}
	}
}

func TestHTMLGroupsRepeats(t *testing.T) {
	var fs []domain.Finding
	for i := range 40 {
		fs = append(fs, finding("Email address", fmt.Sprintf("form%02d.html", i%20), 5+i, domain.Medium, "a full address"))
	}
	page := htmlOf(t, Report{Findings: fs, Summary: domain.Summary{FilesScanned: 20}})
	inOrder(t, page, "40 findings in 20 files. Why: a full address.", "form00.html", "lines 5, 25", "10 more files", "form19.html")
	if n := strings.Count(page, "a full address"); n != 1 {
		t.Errorf("the same reason is written %d times", n)
	}
}

func TestHTMLNeverFoldsHighFindings(t *testing.T) {
	var fs []domain.Finding
	for i := range 50 {
		f := finding("IBAN", fmt.Sprintf("f%d.csv", i%25), i+1, domain.High)
		f.Masked = fmt.Sprintf("••%d", i)
		fs = append(fs, f)
	}
	if strings.Contains(htmlOf(t, Report{Findings: fs}), "<details>") {
		t.Error("findings of high confidence must be open")
	}
}

func TestHTMLAlwaysSaysWhatWasNotLookedAt(t *testing.T) {
	var unread []domain.Skipped
	for i := range 5 {
		unread = append(unread, domain.Skipped{Path: fmt.Sprintf("scan%d.pdf", i), Reason: "a format ATO does not open", NotRead: true})
	}
	page := htmlOf(t, Report{Summary: domain.Summary{FilesScanned: 9, FilesSkipped: unread, Ignored: 2, Baselined: 1}})
	inOrder(t, page, "No personal data found in what was read.", "5 files or folders were not read", "What was not looked at", "<b>5 files or folders:</b> a format ATO does not open",
		"scan2.pdf", "and 2 more", "Not shown: 2 findings ignored by a comment", "Not shown: 1 finding already in the baseline", "All files not read", "scan4.pdf")

	page = htmlOf(t, Report{Summary: domain.Summary{FilesScanned: 1}})
	inOrder(t, page, "No personal data found.", "What was not looked at", "No file was left unread", "is not proof")

	if page = htmlOf(t, Report{}); !strings.Contains(page, "Nothing was scanned.") || strings.Contains(page, "No file was left unread") {
		t.Error("a scan that read nothing must say so and claim nothing else")
	}
}

func TestHTMLEscapesEverything(t *testing.T) {
	const bad = `"><img onerror=x><script>`
	page := htmlOf(t, Report{Version: bad, Root: bad, Findings: []domain.Finding{{Label: bad, Country: bad, ColumnName: bad, Masked: bad, Value: sentinel, Reasons: []string{bad},
		Confidence: domain.High, Location: domain.Location{Path: bad, Line: 1}}},
		Summary: domain.Summary{FilesScanned: 1, Unreadable: []domain.Skipped{{Path: bad, Reason: bad}}, Settings: domain.Settings{File: bad, MinConfidence: domain.Low}}})
	for _, s := range []string{"<img", "<script", sentinel} {
		if strings.Contains(page, s) {
			t.Errorf("the page contains %q", s)
		}
	}
}

func TestHTMLSaysAReasonOnce(t *testing.T) {
	page := htmlOf(t, Report{Findings: []domain.Finding{
		finding("IBAN", "a.csv", 1, domain.High, "the check is valid"), finding("IBAN", "b.csv", 2, domain.High, "the check is valid", "in a test path"),
	}})
	inOrder(t, page, "Why: the check is valid.", "a.csv", "b.csv", "Here: in a test path.")
	if n := strings.Count(page, "the check is valid"); n != 1 {
		t.Errorf("a shared reason is written %d times", n)
	}
}

func TestPlaceNamesLineRanges(t *testing.T) {
	for want, lines := range map[string][]int{"": nil, "line 4": {4}, "lines 1, 2": {1, 2}, "lines 1, 3 to 6, 9": {1, 3, 4, 5, 6, 9}} {
		if got := (findingPlace{Lines: lines}).Where(); got != want {
			t.Errorf("%v: got %q, want %q", lines, got, want)
		}
	}
}
