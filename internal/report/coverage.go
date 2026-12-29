package report

import (
	"fmt"
	"strings"

	"github.com/Clause-Eight/ato/v2/internal/domain"
)

// Every report ends by saying what the scan did not look at: files that were not read, and what settings, patterns
// and git left out. A scan that read nothing never says that nothing was found (ADR 17).

// jsonCoverage says what a scan read and what it did not. It is shared by the JSON inventory and data map.
type jsonCoverage struct {
	Complete     bool          `json:"complete"`
	FilesScanned int           `json:"files_scanned"`
	SchemasRead  int           `json:"schemas_read"`
	NotRead      []jsonSkipped `json:"not_read"`
	Settings     *jsonSettings `json:"settings,omitempty"`
}

// jsonSettings are the settings that make a scan look at less or report less.
type jsonSettings struct {
	File           string   `json:"file,omitempty"`
	DetectorsOff   []string `json:"detectors_off,omitempty"`
	Countries      []string `json:"countries,omitempty"`
	Include        []string `json:"include,omitempty"`
	FilesNotIn     int      `json:"files_not_included,omitempty"`
	Exclude        []string `json:"exclude,omitempty"`
	FilesExcluded  int      `json:"files_excluded,omitempty"`
	GitIgnored     []string `json:"git_ignored,omitempty"`
	GitIgnoredMore int      `json:"git_ignored_more,omitempty"`
	AllowPartial   bool     `json:"allow_partial,omitempty"`
	MinConfidence  string   `json:"min_confidence"`
	Below          int      `json:"findings_below_min_confidence"`
}

func coverage(s domain.Summary) *jsonCoverage {
	return &jsonCoverage{Complete: Complete(s), FilesScanned: s.FilesScanned, SchemasRead: s.Schemas, NotRead: nonNil(unread(s)), Settings: settings(s)}
}

// maxGitIgnored is how many of the paths git ignores are listed.
const maxGitIgnored = 10

// settings is nil for a report that was not made by a scan.
func settings(s domain.Summary) *jsonSettings {
	t := s.Settings
	if t.MinConfidence == 0 {
		return nil
	}
	ignored := s.LeftOut.GitIgnored
	return &jsonSettings{
		File: t.File, DetectorsOff: t.DetectorsOff, Countries: t.Countries, Include: t.Include, FilesNotIn: s.LeftOut.NotIncluded,
		Exclude: t.Exclude, FilesExcluded: s.LeftOut.Excluded, GitIgnored: ignored[:min(len(ignored), maxGitIgnored)],
		GitIgnoredMore: max(0, len(ignored)-maxGitIgnored), AllowPartial: t.AllowPartial, MinConfidence: t.MinConfidence.String(), Below: t.BelowThreshold,
	}
}

// Complete reports whether a scan read something, and everything it found that may hold personal data.
func Complete(s domain.Summary) bool {
	return s.FilesScanned > 0 && len(unread(s)) == 0
}

// unread are the files that could not be read and those not read in full.
func unread(s domain.Summary) []domain.Skipped {
	return append(append([]domain.Skipped{}, s.Unreadable...), NotRead(s)...)
}

// UnreadLines name each file that was not read, or not in full, with the reason.
func UnreadLines(s domain.Summary) []string {
	var out []string
	for _, k := range s.Unreadable {
		out = append(out, fmt.Sprintf("could not read %s (%s)", k.Path, k.Reason))
	}
	for _, k := range NotRead(s) {
		out = append(out, fmt.Sprintf("did not read all of %s (%s)", k.Path, k.Reason))
	}
	return out
}

// SettingsLines say what settings, patterns and git left out of the scan or the report.
func SettingsLines(s domain.Summary) []string {
	t := s.Settings
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	if t.File != "" {
		add("settings read from %s", t.File)
	}
	if len(t.DetectorsOff) > 0 {
		add("detectors switched off: %s", strings.Join(t.DetectorsOff, ", "))
	}
	if len(t.Countries) > 0 {
		add("national detectors only for %s", strings.Join(t.Countries, ", "))
	}
	if len(t.Exclude) > 0 {
		add("not scanned, excluded by %s: %s", strings.Join(t.Exclude, ", "), files(s.LeftOut.Excluded))
	}
	if len(t.Include) > 0 {
		add("not scanned, not matched by include %s: %s", strings.Join(t.Include, ", "), files(s.LeftOut.NotIncluded))
	}
	if n := len(s.LeftOut.GitIgnored); n > 0 {
		names := strings.Join(s.LeftOut.GitIgnored[:min(n, 3)], ", ")
		if n > 3 {
			names += fmt.Sprintf(" and %d more", n-3)
		}
		add("not scanned, git ignores them: %s (--no-git scans them)", names)
	}
	if t.BelowThreshold > 0 {
		add("not shown: %d %s below %s confidence%s (--min-confidence low shows all)", t.BelowThreshold, plural(t.BelowThreshold, "finding", "findings"), t.MinConfidence, t.BelowSensitive)
	}
	if t.AllowPartial && len(NotRead(s)) > 0 {
		add("files not read in full do not change the exit code, because allow_partial is set")
	}
	return out
}

func files(n int) string { return fmt.Sprintf("%d %s", n, plural(n, "file", "files")) }

// verdict is what a scan without findings may claim.
func verdict(s domain.Summary) string {
	switch {
	case s.FilesScanned == 0:
		return "Nothing was scanned"
	case !Complete(s):
		return "No personal data found in what was read"
	}
	return "No personal data found"
}

// schemasRead says what a map or an inventory rests on.
func schemasRead(s domain.Summary) string {
	return fmt.Sprintf("ATO read %d %s in formats it knows, in %s. That something is not listed here is not evidence that there is no personal data.",
		s.Schemas, plural(s.Schemas, "schema", "schemas"), files(s.FilesScanned))
}
