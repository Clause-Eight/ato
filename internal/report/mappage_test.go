package report

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/Clause-Eight/ato/v2/internal/datamap"
	"github.com/Clause-Eight/ato/v2/internal/domain"
)

func mapHTML(t *testing.T, m DataMap) string {
	t.Helper()
	var buf bytes.Buffer
	if err := WriteMap("html", &buf, m); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func field(container, name, path string, line int) domain.InventoryEntry {
	return domain.InventoryEntry{Field: domain.Field{Name: name, Container: container, Location: domain.Location{Path: path, Line: line}}, Classification: domain.Classification{Category: domain.CategoryContact}}
}

func fiveUnread(reason string) (out []domain.Skipped) {
	for i := range 5 {
		out = append(out, domain.Skipped{Path: fmt.Sprintf("model%d.py", i), Reason: reason, NotRead: true})
	}
	return out
}

// A privacy lead must not take "not determined" for "no".
func TestMapHTMLMarksWhatIsNotDetermined(t *testing.T) {
	in := datamap.Input{
		Inventory: []domain.InventoryEntry{field("users", "email", "app/db.sql", 2)},
		Lifecycle: []domain.StoreLifecycle{{Store: "users", Erasure: []domain.Removal{{How: "SQL DELETE", Location: domain.Location{Path: "app/a.sql", Line: 1}}}, Retention: []domain.Removal{}}},
		Infra: []domain.Store{{Type: "aws_s3_bucket", Name: "files", Service: "object-storage", InEEA: domain.Setting{State: domain.Unknown}, Encryption: domain.Setting{State: domain.Unknown},
			Retention: domain.Setting{State: domain.No}, Public: domain.Setting{State: domain.No}, Location: domain.Location{Path: "app/main.tf", Line: 1}}},
	}
	page := mapHTML(t, DataMap{Map: datamap.Build(in)})
	const mark = `<b class="unknown">`
	inOrder(t, page, mark+"Not determined</b></dt><dd>Removal of old data for 1 store and a region or setting of 1 cloud store. The code did not show the answer. That is not a no.",
		"What was not looked at", "Needs a decision", mark+"Not determined</b> for users", "The full map",
		"SQL DELETE.", mark+"Not determined</b>: ATO found no code it understands that removes old data.",
		`Regions">`+mark+"not determined</b> (not set in the code)", `Encrypted">`+mark+"not determined</b>", `Deletes old data">no<`)
	if strings.Contains(page, "Erasure on request for") {
		t.Error("a store with erasure code is counted as not determined")
	}
}

func TestMapAndInventoryHTMLSayFirstWhatWasNotLookedAt(t *testing.T) {
	s := domain.Summary{FilesScanned: 6, FilesSkipped: fiveUnread("a model ATO does not read")}
	entries := []domain.InventoryEntry{field("users", "email", "app/db.sql", 2), field("orders", "phone", "a.sql", 3), field("orders", "email", "b.sql", 4)}
	want := []string{"not complete.", "5 files or folders were not read", "What was not looked at", "model2.py", "and 2 more"}
	page := mapHTML(t, DataMap{Summary: s, Map: datamap.Build(datamap.Input{Inventory: entries})})
	inOrder(t, page, append(want, "Needs a decision", "The full map", "All files not read", "model4.py")...)
	inv := func(i Inventory) string {
		var buf bytes.Buffer
		if err := WriteInventory("html", &buf, i); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	inOrder(t, inv(Inventory{Summary: s, Entries: entries}), "3 personal-data fields in 2 tables and models.", want[0], want[1], want[2], want[3], want[4],
		"a.sql, line\u00a03", "b.sql, line\u00a04", "Declared in", "app/db.sql", "All files not read", "model4.py")
	inOrder(t, inv(Inventory{Summary: s}), "No personal-data fields found in schemas or models that were read.", "not complete.")
}

func TestMapAndInventoryHTMLEscapeEverything(t *testing.T) {
	const bad = `"><img onerror=x><script>`
	s := domain.Summary{FilesScanned: 1, Unreadable: []domain.Skipped{{Path: bad, Reason: bad}}, Settings: domain.Settings{File: bad}}
	entries := []domain.InventoryEntry{field(bad, bad, bad, 1), field(bad, bad, "x"+bad, 2)}
	page := mapHTML(t, DataMap{Version: bad, Summary: s, PreviousName: bad, Previous: &datamap.Map{}, Map: datamap.Build(datamap.Input{Inventory: entries,
		Recipients: []domain.RecipientUse{{Name: bad, Purpose: bad, Location: domain.Location{Path: bad}}},
		Infra:      []domain.Store{{Type: bad, Name: bad, Service: bad, Regions: []string{bad}, PersonalData: true, Location: domain.Location{Path: bad}}}})})
	var buf bytes.Buffer
	if err := WriteInventory("html", &buf, Inventory{Version: bad, Summary: s, Entries: entries}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{page, buf.String()} {
		if strings.Contains(p, "<img") || strings.Contains(p, "<script") {
			t.Error("the page holds text that was not escaped")
		}
	}
}

func TestLongNamesBreakAfterUnderscoresAndDots(t *testing.T) {
	for in, want := range map[string]string{
		"date_of_birth":       "date_<wbr>of_<wbr>birth",
		"module.orders":       "module.<wbr>orders",
		"a_b@example.invalid": "a_b@example.invalid",
		"<b>_x":               "&lt;b&gt;_x",
	} {
		if got := string(breakable(in)); got != want {
			t.Errorf("%s: got %q, want %q", in, got, want)
		}
	}
}
