package engine

import (
	"math/rand"
	"strings"
	"testing"

	"github.com/Clause-Eight/ato/v2/internal/detectors"
	"github.com/Clause-Eight/ato/v2/internal/synth"
)

// scanNames are the detectors that report text, each with how often.
func scanNames(t *testing.T, text string) map[string]int {
	t.Helper()
	fs, err := ScanReader("app.log", strings.NewReader(text), detectors.All())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	for _, f := range fs {
		out[f.Detector]++
		for _, p := range f.Possible {
			out[p.Detector]++
		}
	}
	return out
}

// TestValuesBesideASeparator: a value found alone on its line is found beside a number and beside every other kind of
// value, on both sides of each separator that lists and tables use.
func TestValuesBesideASeparator(t *testing.T) {
	r := rand.New(rand.NewSource(17))
	values := map[string]string{} // synthetic, from internal/synth
	for _, d := range detectors.All() {
		gen, ok := synth.For(d.Name)
		if !ok || !d.OnByDefault {
			continue
		}
		if v := gen(r); !strings.Contains(v, "\n") && scanNames(t, v)[d.Name] > 0 {
			values[d.Name] = v
		}
	}
	if len(values) < 40 {
		t.Fatalf("only %d kinds of value", len(values))
	}
	missed := 0
	check := func(name, text string) {
		if scanNames(t, text)[name] == 0 {
			if missed++; missed <= 20 {
				t.Errorf("%s missed in %q", name, text)
			}
		}
	}
	for _, sep := range []string{",", ";", "\t", "|"} {
		for a, va := range values {
			for _, plain := range []string{"1", "Person 1", "x", "2026-01-02"} {
				check(a, plain+sep+va)
				check(a, va+sep+plain)
			}
			for b, vb := range values {
				check(a, va+sep+vb)
				check(b, va+sep+vb)
			}
		}
	}
	if missed > 20 {
		t.Errorf("%d missed in all", missed)
	}
}
