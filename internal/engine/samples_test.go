package engine

import (
	"strings"
	"testing"

	"github.com/Clause-Eight/ato/v2/internal/detectors"
	"github.com/Clause-Eight/ato/v2/internal/domain"
)

func found(t *testing.T, name, text string) []domain.Finding {
	t.Helper()
	fs, err := ScanReader("src/app.conf", strings.NewReader(text), detectors.All())
	if err != nil {
		t.Fatal(err)
	}
	var out []domain.Finding
	for _, f := range fs {
		if f.Detector == name {
			out = append(out, f)
		}
	}
	return out
}

func TestPublishedTestValuesAreSamples(t *testing.T) {
	for _, c := range []struct{ detector, text string }{
		{"card", "card: 4000 0000 0000 9995"},      // Stripe, insufficient funds
		{"card", "card: 5200828282828210"},         // Stripe, Mastercard debit
		{"card", "card: 4000002500003155"},         // Stripe, 3D Secure
		{"card", "card: 4444333322221111"},         // Adyen
		{"card", "card: 6011000990139424"},         // Braintree
		{"iban", "iban: GB33BUKB20201555555555"},   // published example
		{"iban", "iban: AT611904300234573201"},     // IBAN registry
		{"iban", "iban: ES0700120345030000067890"}, // Stripe
	} {
		fs := found(t, c.detector, c.text+"\n")
		if len(fs) != 1 || !fs[0].Sample || fs[0].Confidence != domain.Low {
			t.Errorf("%s: %+v", c.text, fs)
		}
	}
}

func TestFileTypeIsNotAKeyword(t *testing.T) {
	for _, text := range []string{
		"<FilesMatch \"\\.(ico|pdf|jpg)$\">\nHeader set Cache-Control \"max-age=31536000\"\n",
		"location ~* \\.ico$ { add_header Cache-Control max-age=31536000; }\n",
		"<link href=\"favicon.ico?v=31536000\">\n",
		"types: png, svg, ico\nmaxAge: 31536000\n",
	} {
		for _, f := range found(t, "si-tax-number", text) {
			if f.Confidence > domain.Low {
				t.Errorf("%q: %s, %v", text, f.Confidence, f.Reasons)
			}
		}
	}
	// The same word still names a company number.
	for _, text := range []string{"IČO: 31536000\n", "ico = 31536000\n", "customer.ico = 31536000\n", "\"ico\": \"31536000\"\n"} {
		fs := found(t, "si-tax-number", text)
		if len(fs) != 1 || fs[0].Confidence < domain.Medium {
			t.Errorf("%q: %+v", text, fs)
		}
	}
}
