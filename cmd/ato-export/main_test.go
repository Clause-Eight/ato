package main

import (
	"bufio"
	"encoding/json"
	"strings"
	"testing"
)

func TestKeys(t *testing.T) {
	var b strings.Builder
	if err := run([]string{"keys"}, &b); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Entries  []struct{ Tokens []string } `json:"entries"`
		Excluded [][]string                  `json:"excluded"`
	}
	if err := json.Unmarshal([]byte(b.String()), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Entries) < 1000 || len(out.Excluded) == 0 {
		t.Fatalf("dictionary too small: %d entries, %d excluded", len(out.Entries), len(out.Excluded))
	}
}

func TestKeyCases(t *testing.T) {
	var b strings.Builder
	if err := run([]string{"key-cases"}, &b); err != nil {
		t.Fatal(err)
	}
	got := map[string]keyCase{}
	for _, line := range strings.Split(strings.TrimSpace(b.String()), "\n") {
		var c keyCase
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			t.Fatal(err)
		}
		got[c.Name] = c
	}
	for name, category := range map[string]string{"firstName": "name", "customer_email": "contact", "orderId": "", "health_check": ""} {
		if got[name].Category != category {
			t.Errorf("%s: category %q, want %q", name, got[name].Category, category)
		}
	}
}

func TestConformance(t *testing.T) {
	var b strings.Builder
	if err := run([]string{"conformance", "-n", "20", "ro-cnp", "iban", "card"}, &b); err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(strings.NewReader(b.String()))
	lines, invalid := 0, 0
	for sc.Scan() {
		var c valueCase
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		if lines%2 == 0 && !(c.Found && c.Valid) {
			t.Errorf("generated value %q for %s is not found and valid", c.Value, c.Detector)
		}
		if !c.Valid {
			invalid++
		}
		lines++
	}
	if lines != 120 || invalid == 0 {
		t.Fatalf("%d lines, %d invalid", lines, invalid)
	}
}

func TestErrors(t *testing.T) {
	for _, args := range [][]string{{}, {"nope"}, {"conformance"}, {"conformance", "-n", "0", "iban"}, {"conformance", "no-such"}} {
		if err := run(args, &strings.Builder{}); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
}
