package detectors

import "testing"

// TestSamplesPassTheirOwnChecks catches a mistyped sample: one that fails the check is never matched.
func TestSamplesPassTheirOwnChecks(t *testing.T) {
	for v := range sampleCards {
		if CardBrand(v) == "" {
			t.Errorf("card sample %s is not valid", v)
		}
	}
	for v := range sampleIBANs {
		if !validIBAN(v) {
			t.Errorf("IBAN sample %s is not valid", v)
		}
	}
}
