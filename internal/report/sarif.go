package report

import (
	"encoding/json"
	"io"
	"sort"
	"strconv"
	"strings"

	"github.com/Clause-Eight/ato/v2/internal/domain"
)

func init() { register("sarif", writeSARIF) }

const sarifSchema = "https://json.schemastore.org/sarif-2.1.0.json"

type sarifLog struct {
	Schema  string     `json:"$schema"`
	Version string     `json:"version"`
	Runs    []sarifRun `json:"runs"`
}

type sarifRun struct {
	Tool        sarifTool         `json:"tool"`
	Invocations []sarifInvocation `json:"invocations"`
	Results     []sarifResult     `json:"results"`
}

// sarifInvocation carries what the scan did not look at, as notifications.
type sarifInvocation struct {
	ExecutionSuccessful bool                `json:"executionSuccessful"`
	Notifications       []sarifNotification `json:"toolExecutionNotifications,omitempty"`
}

type sarifNotification struct {
	Level     string        `json:"level"`
	Message   sarifText     `json:"message"`
	Locations []sarifUnread `json:"locations,omitempty"`
}

type sarifUnread struct {
	PhysicalLocation struct {
		ArtifactLocation sarifArtifact `json:"artifactLocation"`
	} `json:"physicalLocation"`
}

func invocation(s domain.Summary) sarifInvocation {
	inv := sarifInvocation{ExecutionSuccessful: true}
	lines := UnreadLines(s)
	for i, k := range unread(s) {
		var at sarifUnread
		at.PhysicalLocation.ArtifactLocation = sarifArtifact{URI: k.Path, URIBaseID: "%SRCROOT%"}
		inv.Notifications = append(inv.Notifications, sarifNotification{Level: "warning", Message: sarifText{"ATO " + lines[i]}, Locations: []sarifUnread{at}})
	}
	if s.FilesScanned == 0 {
		inv.Notifications = append(inv.Notifications, sarifNotification{Level: "warning", Message: sarifText{verdict(s)}})
	}
	for _, l := range SettingsLines(s) {
		inv.Notifications = append(inv.Notifications, sarifNotification{Level: "note", Message: sarifText{l}})
	}
	return inv
}

type sarifTool struct {
	Driver sarifDriver `json:"driver"`
}

type sarifDriver struct {
	Name           string      `json:"name"`
	Version        string      `json:"version"`
	InformationURI string      `json:"informationUri"`
	Rules          []sarifRule `json:"rules"`
}

type sarifText struct {
	Text string `json:"text"`
}

type sarifRule struct {
	ID               string         `json:"id"`
	Name             string         `json:"name"`
	ShortDescription sarifText      `json:"shortDescription"`
	FullDescription  sarifText      `json:"fullDescription"`
	Help             sarifText      `json:"help"`
	Properties       map[string]any `json:"properties"`
}

type sarifResult struct {
	RuleID              string            `json:"ruleId"`
	Level               string            `json:"level"`
	Message             sarifText         `json:"message"`
	Locations           []sarifLocation   `json:"locations"`
	PartialFingerprints map[string]string `json:"partialFingerprints"`
	Properties          map[string]any    `json:"properties"`
}

type sarifLocation struct {
	PhysicalLocation sarifPhysical `json:"physicalLocation"`
}

type sarifPhysical struct {
	ArtifactLocation sarifArtifact `json:"artifactLocation"`
	Region           sarifRegion   `json:"region"`
}

type sarifArtifact struct {
	URI       string `json:"uri"`
	URIBaseID string `json:"uriBaseId"`
}

type sarifRegion struct {
	StartLine   int `json:"startLine"`
	StartColumn int `json:"startColumn"`
}

func level(c domain.Confidence) string {
	switch c {
	case domain.High:
		return "error"
	case domain.Medium:
		return "warning"
	}
	return "note"
}

func writeSARIF(w io.Writer, r Report, _ Options) error {
	rules := map[string]sarifRule{}
	results := make([]sarifResult, 0, len(r.Findings))
	for _, f := range r.Findings {
		if _, ok := rules[ruleID(f)]; !ok {
			rules[ruleID(f)] = ruleFor(f)
		}
		results = append(results, sarifResult{
			RuleID:  ruleID(f),
			Level:   level(f.Confidence),
			Message: sarifText{message(f)},
			Locations: []sarifLocation{{PhysicalLocation: sarifPhysical{
				ArtifactLocation: sarifArtifact{URI: f.Location.Path, URIBaseID: "%SRCROOT%"},
				Region:           sarifRegion{StartLine: f.Location.Line, StartColumn: f.Location.Column},
			}}},
			PartialFingerprints: fingerprints(f.Fingerprint),
			Properties:          properties(f),
		})
	}
	return writeLog(w, r, rules, results)
}

func properties(f domain.Finding) map[string]any {
	p := map[string]any{"confidence": f.Confidence.String(), "sample": f.Sample, "testPath": f.TestPath}
	if f.ColumnName != "" {
		p["columnName"] = f.ColumnName
	}
	return p
}

// ruleID is the detector name, with the Art. 9 or Art. 10 category for special-category fields. Sink calls add the sink;
// checks on data stores use the detector name, such as tf-unencrypted.
func ruleID(f domain.Finding) string {
	switch f.Kind {
	case domain.KindField:
		return f.Detector + "/" + string(f.Special)
	case domain.KindSink:
		return f.Detector + "/" + string(f.Sink)
	}
	return f.Detector
}

func ruleFor(f domain.Finding) sarifRule {
	if f.Kind == domain.KindSink {
		return sarifRule{
			ID:               ruleID(f),
			Name:             ruleName(f.Label),
			ShortDescription: sarifText{f.Label},
			FullDescription:  sarifText{f.Label + ". Personal data in logs, error reports and analytics is copied to systems with wider access and longer retention than the data itself."},
			Help:             sarifText{"Log an identifier or a masked value instead, or remove the field from what is sent."},
			Properties:       map[string]any{"tags": []string{"privacy", "gdpr", "logging", string(f.Sink)}},
		}
	}
	if c, ok := domain.InfraCheckFor(f.Detector); ok && f.Kind == domain.KindInfra {
		return sarifRule{
			ID:               c.Detector,
			Name:             ruleName(c.Label),
			ShortDescription: sarifText{c.Label},
			FullDescription:  sarifText{c.Label + ", declared in Terraform. Personal data at rest needs encryption, a retention limit and EU residency or a documented transfer (" + c.Rule + ")."},
			Help:             sarifText{c.Help},
			Properties:       map[string]any{"tags": []string{"privacy", "gdpr", "terraform", "infrastructure"}},
		}
	}
	if f.Kind == domain.KindField && f.Special == domain.SpecialCriminal {
		return sarifRule{
			ID:               ruleID(f),
			Name:             ruleName(f.Label),
			ShortDescription: sarifText{f.Label},
			FullDescription:  sarifText{f.Label + ". Data relating to criminal convictions and offences may be processed only under the control of official authority or where Union or Member State law authorises it."},
			Help:             sarifText{"Record the law that authorises processing this field and its safeguards, or remove it if the data is not needed."},
			Properties:       map[string]any{"tags": []string{"privacy", "gdpr", "gdpr-art-10", string(f.Special)}},
		}
	}
	if f.Kind == domain.KindField {
		return sarifRule{
			ID:               ruleID(f),
			Name:             ruleName(f.Label),
			ShortDescription: sarifText{f.Label},
			FullDescription:  sarifText{f.Label + ". Processing special categories of personal data is prohibited unless an Art. 9(2) condition applies."},
			Help:             sarifText{"Record the Art. 9(2) condition and the safeguards for this field, or remove it if the data is not needed."},
			Properties:       map[string]any{"tags": []string{"privacy", "gdpr", "gdpr-art-9", string(f.Special)}},
		}
	}
	if f.Kind == domain.KindRecord {
		return sarifRule{
			ID:               ruleID(f),
			Name:             ruleName(f.Label),
			ShortDescription: sarifText{f.Label},
			FullDescription:  sarifText{f.Label + ". The record is about an identified person, and processing special categories of personal data is prohibited unless an Art. 9(2) condition applies."},
			Help:             sarifText{"Replace the record with synthetic test data, or record the Art. 9(2) condition and the safeguards for keeping it here."},
			Properties:       map[string]any{"tags": []string{"privacy", "gdpr", "gdpr-art-9", string(f.Special)}},
		}
	}
	if f.Kind == domain.KindLifecycle {
		return sarifRule{
			ID:               ruleID(f),
			Name:             ruleName(f.Label),
			ShortDescription: sarifText{f.Label},
			FullDescription:  sarifText{f.Label + ". ATO found no code it understands that removes this data. If nothing else does, it is kept for ever and cannot be erased on request."},
			Help:             sarifText{"Add a delete or anonymising update, a retention job or a TTL for this store, or record where it happens outside the code."},
			Properties:       map[string]any{"tags": []string{"privacy", "gdpr", "data-lifecycle"}},
		}
	}
	if f.Kind == domain.KindFile {
		return sarifRule{
			ID:               ruleID(f),
			Name:             ruleName(f.Label),
			ShortDescription: sarifText{f.Label},
			FullDescription:  sarifText{f.Label + ". A file committed to a repository is copied to every clone, build and backup, and its metadata travels with it."},
			Help:             sarifText{"Remove the file and replace it with synthetic data, strip its metadata, or move it to a store with access control; remove it from history if it is real."},
			Properties:       map[string]any{"tags": []string{"privacy", "gdpr", "file"}},
		}
	}
	return sarifRule{
		ID:               f.Detector,
		Name:             ruleName(f.Label),
		ShortDescription: sarifText{f.Label},
		FullDescription:  sarifText{f.Label + " found in the repository. Personal data in code, fixtures and logs is easy to copy and hard to delete."},
		Help:             sarifText{"Replace the value with synthetic test data or a reference, and remove it from history if it is real."},
		Properties:       map[string]any{"tags": valueTags(f)},
	}
}

// valueTags are a value rule's tags: its country, and the Art. 9 category of a code that reveals one.
func valueTags(f domain.Finding) []string {
	tags := []string{"privacy", "gdpr", strings.ToLower(f.Country)}
	if f.Special != "" {
		tags = append(tags, "gdpr-art-9", string(f.Special))
	}
	return tags
}

func writeLog(w io.Writer, r Report, rules map[string]sarifRule, results []sarifResult) error {
	ids := make([]string, 0, len(rules))
	for id := range rules {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	driver := sarifDriver{Name: Product, Version: r.Version, InformationURI: "https://github.com/Clause-Eight/ato", Rules: make([]sarifRule, 0, len(ids))}
	for _, id := range ids {
		driver.Rules = append(driver.Rules, rules[id])
	}
	log := sarifLog{Schema: sarifSchema, Version: "2.1.0", Runs: []sarifRun{{Tool: sarifTool{Driver: driver}, Invocations: []sarifInvocation{invocation(r.Summary)}, Results: results}}}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(log)
}

func message(f domain.Finding) string {
	msg := f.Title() + " " + f.Masked
	if f.ColumnName != "" {
		msg += " in column " + strconv.Quote(f.ColumnName)
	}
	msg += " (" + f.Confidence.String() + " confidence)"
	if len(f.Reasons) > 0 {
		msg += ": " + strings.Join(f.Reasons, "; ")
	}
	return msg
}

// ruleName turns a label into the PascalCase name SARIF viewers expect: "Payment card number" -> "PaymentCardNumber".
func ruleName(label string) string {
	var b strings.Builder
	for _, w := range strings.FieldsFunc(label, func(r rune) bool { return r == ' ' || r == '(' || r == ')' || r == '-' }) {
		r := []rune(w)
		b.WriteString(strings.ToUpper(string(r[0])) + string(r[1:]))
	}
	return b.String()
}

// fingerprints are the partial fingerprints of one result. ato/v1 is the key from 2.0; piiEu/v1 carries the same
// value so that GitHub code scanning keeps matching alerts opened by 1.x. piiEu/v1 is deprecated.
func fingerprints(fp string) map[string]string {
	return map[string]string{"ato/v1": fp, "piiEu/v1": fp}
}
