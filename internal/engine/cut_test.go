package engine

import (
	"math/rand"
	"strconv"
	"strings"
	"testing"

	"github.com/Clause-Eight/ato/v2/internal/detectors"
	"github.com/Clause-Eight/ato/v2/internal/domain"
	"github.com/Clause-Eight/ato/v2/internal/synth"
)

// longest is the longest way a detector's value is written: the longest of many generated ones, in groups of four when
// the detector finds it so.
func longest(t *testing.T, r *rand.Rand, d detectors.Detector) string {
	t.Helper()
	gen, ok := synth.For(d.Name)
	if !ok || !d.OnByDefault {
		return ""
	}
	best := ""
	for range 30 {
		v := gen(r)
		var grouped strings.Builder
		for i, c := range v {
			if i > 0 && i%4 == 0 {
				grouped.WriteByte(' ')
			}
			grouped.WriteRune(c)
		}
		for _, w := range []string{v, grouped.String()} {
			if len(w) > len(best) && !strings.Contains(w, "\n") && scanNames(t, w)[d.Name] > 0 {
				best = w
			}
		}
	}
	return best
}

// TestValuesAcrossACut: a line over the limit is scanned in pieces, and each detector's longest value is found once,
// whole, wherever the cut falls in it.
func TestValuesAcrossACut(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	kinds := 0
	for _, d := range detectors.All() {
		v := longest(t, r, d)
		if v == "" {
			continue
		}
		kinds++
		for at := 0; at <= len(v); at++ {
			line := strings.Repeat("ab ", 3000)
			line = line[len(line)-(cutReach+100):] + v + strings.Repeat(" ab", 100)
			cut := cutReach + 100 + at
			// The pieces are cut where a piece of a real line would be, without a line of 1 MiB for every offset.
			first := cutAt([]byte(line[:cut]))
			ctx := lineContext{number: 1}
			ctx.line = line[:first]
			fs := scanLine(ctx, []detectors.Detector{d})
			ctx.line, ctx.offset, ctx.columns = line[first:], first, first
			second := scanLine(ctx, []detectors.Detector{d})
			for i := range second {
				second[i].Span.Start += first
				second[i].Span.End += first
			}
			none := ""
			over := acrossCut(ctx, line[runeStart(line, first-seamReach):first], []detectors.Detector{d}, &none)
			all := append(append(withoutParts(fs, over), over...), withoutParts(second, over)...)
			if len(all) != 1 || line[all[0].Span.Start:all[0].Span.End] != v {
				t.Errorf("%s: %q cut at %d: %d found", d.Name, v, at, len(all))
				break
			}
		}
	}
	if kinds < 40 {
		t.Errorf("only %d kinds of value", kinds)
	}
}

func TestValueAtTheEndOfTheFirstMiB(t *testing.T) {
	gen, _ := synth.For("iban")
	v := gen(rand.New(rand.NewSource(2)))
	var groups []string
	for i := 0; i < len(v); i += 4 {
		groups = append(groups, v[i:min(i+4, len(v))])
	}
	grouped := strings.Join(groups, " ")
	dets := detectors.All()
	for before := 0; before <= len(grouped); before += 3 {
		line := strings.Repeat("ab ", maxLine/3+1)[:maxLine-before-1] + " " + grouped + strings.Repeat(" ab", 50) + "\nlast\n"
		fs, err := ScanReader("a.txt", strings.NewReader(line), dets)
		if err != nil {
			t.Fatal(err)
		}
		if len(fs) != 1 || fs[0].Value != v || fs[0].Location != (domain.Location{Path: "a.txt", Line: 1, Column: maxLine - before + 1}) {
			t.Fatalf("%d bytes before the cut: %+v", before, fs)
		}
	}
}

// TestASampleHidesNothing: a published test card lowers its own confidence and nothing else, whatever is beside it.
func TestASampleHidesNothing(t *testing.T) {
	gen, _ := synth.For("card")
	real := gen(rand.New(rand.NewSource(4)))
	for detectors.CardBrand(real) == "" || len(real) != 16 {
		t.Fatal("not a card of 16 digits")
	}
	four := func(s string) string { return s[:4] + " " + s[4:8] + " " + s[8:12] + " " + s[12:] }
	const sample = "4000000000009995"
	for _, sep := range []string{" ", "  ", ", ", ",", "-", "; "} {
		for _, form := range []func(string) string{four, func(s string) string { return s }} {
			for _, pair := range [][2]string{{sample, real}, {real, sample}, {real, real}, {sample, sample}} {
				text := "card " + form(pair[0]) + sep + form(pair[1])
				fs := found(t, "card", text+"\n")
				if len(fs) != 2 || fs[0].Value != pair[0] || fs[1].Value != pair[1] {
					t.Errorf("%q: %d found", text, len(fs))
					continue
				}
				for i, f := range fs {
					if want := pair[i] == sample; f.Sample != want || f.Sample != (f.Confidence == domain.Low) {
						t.Errorf("%q: card %d is %s, sample %v", text, i+1, f.Confidence, f.Sample)
					}
				}
			}
		}
	}
	if fs := found(t, "card-security-code", "4000 0000 0000 9995 "+four(real)+" cvv: 123\n"); len(fs) != 1 || fs[0].Sample {
		t.Errorf("a security code beside a test card and a real one: %+v", fs)
	}
	iban, _ := synth.For("iban")
	v := iban(rand.New(rand.NewSource(8)))
	if fs := found(t, "iban", v+" that will come soon\n"); len(fs) != 1 {
		t.Errorf("an IBAN before four-letter words: %d found", len(fs))
	}
}

// TestCardsInRowsOfNumbers: a row of 4-digit numbers offers many ways to cut out a valid card, so one needs more than its
// check digit there. Cards beside each other, or beside a few other digits, keep their confidence.
func TestCardsInRowsOfNumbers(t *testing.T) {
	gen, _ := synth.For("card")
	r := rand.New(rand.NewSource(6))
	var cards []string
	for len(cards) < 3 {
		if v := gen(r); len(v) == 16 {
			cards = append(cards, v[:4]+" "+v[4:8]+" "+v[8:12]+" "+v[12:])
		}
	}
	sure := func(text string) int {
		n := 0
		for _, f := range found(t, "card", text+"\n") {
			if f.Confidence > domain.Low {
				n++
			}
		}
		return n
	}
	for text, want := range map[string]int{
		cards[0]:                           1,
		cards[0] + " 1227":                 1,
		"ref: " + cards[0] + " 1227 123":   1,
		cards[0] + " " + cards[1]:          2,
		strings.Join(cards, " "):           3,
		strings.Join(cards, " ") + " 1227": 3,
		"0000 1111 2222 3333 " + cards[0] + " 4444 5555 6666 7777": 0,
		"card 0000 1111 2222 3333 " + cards[0] + " 4444 5555":      1,
	} {
		if got := sure(text); got != want {
			t.Errorf("%q: %d, want %d", text, got, want)
		}
	}
	noise := 0
	for range 1000 {
		var row []string
		for range 12 {
			row = append(row, strconv.Itoa(1000+r.Intn(9000)))
		}
		noise += sure(strings.Join(row, " "))
	}
	if noise > 5 {
		t.Errorf("%d cards in 1000 rows of random numbers", noise)
	}
}
