// Command ato-export writes the data other implementations of ATO's checks are tested against: the field-name
// dictionary (keys) and synthetic values with ATO's verdict on each (conformance). It is a development tool and
// is not released.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"os"
	"slices"
	"strings"

	"github.com/Clause-Eight/ato/v2/internal/classify"
	"github.com/Clause-Eight/ato/v2/internal/detectors"
	"github.com/Clause-Eight/ato/v2/internal/synth"
)

const usage = `usage:
  ato-export keys                                  field-name dictionary as JSON
  ato-export key-cases                             field names with ATO's classification, as JSON lines
  ato-export conformance [-n N] detector...        synthetic values with ATO's verdict, as JSON lines
  ato-export samples                               published sample values per detector, normalized, as JSON
`

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "ato-export:", err)
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
}

func run(args []string, w io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("missing command")
	}
	switch args[0] {
	case "keys":
		return keys(w)
	case "key-cases":
		return keyCases(w)
	case "samples":
		return samples(w)
	case "conformance":
		n, names, err := conformanceArgs(args[1:])
		if err != nil {
			return err
		}
		return conformance(w, n, names)
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func conformanceArgs(args []string) (int, []string, error) {
	n := 200
	if len(args) >= 2 && args[0] == "-n" {
		if _, err := fmt.Sscan(args[1], &n); err != nil || n < 1 {
			return 0, nil, fmt.Errorf("-n takes a positive number")
		}
		args = args[2:]
	}
	if len(args) == 0 {
		return 0, nil, fmt.Errorf("name at least one detector")
	}
	return n, args, nil
}

type keyCase struct {
	Name     string `json:"name"`
	Category string `json:"category,omitempty"`
	Special  string `json:"special,omitempty"`
}

// samples writes the published sample values each detector knows (specimen documents, test card numbers, worked
// examples in specifications) in the normalized form a match is compared in, sorted for stable output.
func samples(w io.Writer) error {
	out := map[string][]string{}
	for _, d := range detectors.All() {
		for v := range d.Samples {
			out[d.Name] = append(out[d.Name], v)
		}
		slices.Sort(out[d.Name])
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(out)
}

func keys(w io.Writer) error {
	entries, excluded := classify.Dictionary()
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(struct {
		Entries  []classify.Entry `json:"entries"`
		Excluded [][]string       `json:"excluded"`
	}{entries, excluded})
}

func keyCases(w io.Writer) error {
	entries, excluded := classify.Dictionary()
	names := []string{"id", "orderId", "order_id", "created_at", "traceId", "status", "amount", "currency", "durationMs", "httpStatus", "route", "userAgentHash"}
	for _, e := range entries {
		names = append(names, spellings(e.Tokens)...)
	}
	for _, toks := range excluded {
		names = append(names, spellings(toks)...)
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	seen := map[string]bool{}
	for _, name := range names {
		if seen[name] {
			continue
		}
		seen[name] = true
		c, _ := classify.Field(name)
		if err := enc.Encode(keyCase{Name: name, Category: string(c.Category), Special: string(c.Special)}); err != nil {
			return err
		}
	}
	return nil
}

// spellings writes a phrase the ways field names usually are: snake_case, camelCase, joined and with a prefix.
func spellings(tokens []string) []string {
	camel := tokens[0]
	for _, t := range tokens[1:] {
		camel += strings.ToUpper(t[:1]) + t[1:]
	}
	snake := strings.Join(tokens, "_")
	return []string{snake, camel, strings.Join(tokens, ""), "customer_" + snake, strings.ToUpper(snake)}
}

type valueCase struct {
	Detector string `json:"detector"`
	Value    string `json:"value"`
	Found    bool   `json:"found"`
	Valid    bool   `json:"valid"`
}

func conformance(w io.Writer, n int, names []string) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	for _, name := range names {
		d, ok := detectors.Get(name)
		if !ok {
			return fmt.Errorf("no detector %q", name)
		}
		gen, ok := synth.For(name)
		if !ok {
			return fmt.Errorf("no generator for %q", name)
		}
		r := rand.New(rand.NewSource(1))
		for i := 0; i < n; i++ {
			v := gen(r)
			for _, value := range []string{v, mutate(v, r)} {
				if err := enc.Encode(verdict(d, value)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// verdict is ATO's answer for a value on its own: whether the pattern matches all of it, and whether the
// detector's check accepts it.
func verdict(d detectors.Detector, value string) valueCase {
	loc := d.Pattern.FindStringIndex(value)
	normalized := value
	if d.Normalize != nil {
		normalized = d.Normalize(value)
	}
	valid := d.Validate == nil || d.Validate(normalized)
	return valueCase{Detector: d.Name, Value: value, Found: loc != nil && loc[0] == 0 && loc[1] == len(value), Valid: valid}
}

// mutate changes one digit or letter, so most results fail the check and the rest test it from the other side.
func mutate(v string, r *rand.Rand) string {
	b := []byte(v)
	var at []int
	for i, c := range b {
		if c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' {
			at = append(at, i)
		}
	}
	if len(at) == 0 {
		return v
	}
	i := at[r.Intn(len(at))]
	switch c := b[i]; {
	case c >= '0' && c <= '9':
		b[i] = '0' + (c-'0'+byte(1+r.Intn(9)))%10
	case c >= 'A' && c <= 'Z':
		b[i] = 'A' + (c-'A'+byte(1+r.Intn(25)))%26
	default:
		b[i] = 'a' + (c-'a'+byte(1+r.Intn(25)))%26
	}
	return string(b)
}
