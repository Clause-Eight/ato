package report

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/Clause-Eight/ato/v2/internal/domain"
)

// mixed is a scan where many weak findings come before the few that matter in path order.
func mixed() Report {
	r := Report{Tool: "ato", Version: "test", Root: ".", Summary: domain.Summary{FilesScanned: 60,
		FilesSkipped: []domain.Skipped{{Path: "logo.pdf", Reason: "a document format ATO does not open", NotRead: true}}}}
	for i := 0; i < 40; i++ {
		r.Findings = append(r.Findings, domain.Finding{Detector: "email", Label: "Email address", Country: "EU", Confidence: domain.Medium, Masked: "•••@popescu.ro",
			Location: domain.Location{Path: fmt.Sprintf("app/%02d.php", i/2), Line: i + 1, Column: 1}, Reasons: []string{"an address outside documentation and test domains"}})
	}
	for i := 0; i < 6; i++ {
		r.Findings = append(r.Findings, domain.Finding{Detector: "iban", Label: "Bank account number (IBAN)", Country: "EU", Confidence: domain.High, Masked: "RO•••0000",
			Location: domain.Location{Path: "support/export.csv", Line: i + 2, Column: 1}, Reasons: []string{"mod-97 check is valid"}})
	}
	return r
}

func text(t *testing.T, r Report, opts Options) []string {
	t.Helper()
	var buf bytes.Buffer
	if err := Write("text", &buf, r, opts); err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
}

func index(lines []string, part string) int {
	for i, l := range lines {
		if strings.Contains(l, part) {
			return i
		}
	}
	return -1
}

func TestTextPutsWhatMattersFirst(t *testing.T) {
	lines := text(t, mixed(), Options{})
	all := strings.Join(lines, "\n")
	if !strings.Contains(lines[0], "Bank account number (IBAN)") || !strings.Contains(lines[0], "6 in 1 file") || !strings.Contains(lines[1], "40 in 20 files") {
		t.Errorf("it does not start with a summary, highest confidence first:\n%s", all)
	}
	iban, mail := index(lines, "support/export.csv"), index(lines, "app/00.php")
	if iban < 0 || mail < 0 || iban > mail {
		t.Errorf("high confidence is not listed first:\n%s", all)
	}
	if last := lines[len(lines)-1]; !strings.HasPrefix(last, "46 findings in 21 files · 60 files scanned") {
		t.Errorf("the last line is not the result: %q", last)
	}
	if n := strings.Count(all, "an address outside documentation"); n != 1 {
		t.Errorf("the same reason is printed %d times", n)
	}
	if len(lines) > 50 || !strings.Contains(all, "--all") {
		t.Errorf("%d lines, and how to see the rest is missing:\n%s", len(lines), all)
	}
}

func TestTextAllListsEveryFinding(t *testing.T) {
	r := mixed()
	lines := text(t, r, Options{All: true})
	for _, f := range r.Findings {
		if index(lines, fmt.Sprintf("    %d:%d  ", f.Location.Line, f.Location.Column)) < 0 {
			t.Errorf("%s:%d is not listed", f.Location.Path, f.Location.Line)
		}
	}
	if index(lines, "--all") >= 0 {
		t.Error("nothing is left out, but the output says so")
	}
}

// TestTextCountsAddUp: what is left out of the list is counted, so shown and not shown make the total.
func TestTextCountsAddUp(t *testing.T) {
	lines := text(t, mixed(), Options{})
	shown := 0
	for _, l := range lines {
		var line, col int
		if n, _ := fmt.Sscanf(l, "    %d:%d ", &line, &col); n == 2 && strings.HasPrefix(l, "    ") {
			shown++
		}
	}
	left := 0
	if i := index(lines, "not listed"); i >= 0 {
		fmt.Sscanf(lines[i], "%d", &left)
	}
	if shown+left != 46 {
		t.Errorf("%d shown and %d not listed, want 46 in all", shown, left)
	}
}
