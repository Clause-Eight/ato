package detectors

import (
	"regexp"
	"strconv"

	"github.com/Clause-Eight/ato/v2/internal/domain"
)

// Payment card numbers: a known brand prefix, a length that brand issues, and the Luhn check.
// Output keeps only the last four digits.
func init() {
	Register(Detector{
		Name:        "card",
		Label:       "Payment card number",
		Country:     "EU",
		OnByDefault: true,
		Pattern:     cardPattern,
		Normalize:   DigitsOnly,
		Validate:    func(s string) bool { return CardBrand(s) != "" },
		Mask:        MaskKeepLast(4),
		Keywords:    []string{"card", "pan", "cc_number", "ccnumber", "credit", "debit", "visa", "mastercard", "maestro", "amex", "card_number", "cardnumber"},
		Concepts:    []Concept{Card},
		Unlikely:    []string{"id", "trace", "order", "invoice", "transaction", "txn", "tracking", "correlation", "request", "session", "sequence", "nonce", "timestamp", "serial", "reference", "ref", "build", "gtin", "ean", "barcode", "sku", "upc"},
		Rival:       &Rival{Words: []string{"gtin", "ean", "barcode", "upc"}, Valid: ValidGTIN},
		Base:        domain.Medium,
		Samples:     sampleCards,
		TrimGroups:  true,
		InRow:       cardInRow,
		Formatted:   regexp.MustCompile(`^\d{4} \d{4} \d{4} \d{4}$|^\d{4}-\d{4}-\d{4}-\d{4}$|^\d{4} \d{6} \d{5}$|^\d{4}-\d{6}-\d{5}$`),
		Validation:  "brand prefix, length and Luhn check are valid",
	})
}

var cardPattern = regexp.MustCompile(`\d{4}[ -]?\d{6}[ -]?\d{5}|\d{4}(?:[ -]?\d{4}){2}(?:[ -]?\d{1,4}){1,2}`)

// fours is a number in groups of four digits, the last of which may be shorter.
var fours = regexp.MustCompile(`^\d{4}(?:[ -]\d{4}){2,3}(?:[ -]\d{1,4})?$`)

// cardInRow reports whether a card number written in groups of four is only a part of a longer row of such groups, and the
// row is not a list of cards: cut into fours from its start, with fewer than four groups left over, all are valid cards.
// That keeps cards beside each other, and a card with a number, an expiry date or a security code after it.
func cardInRow(text string, start, end int) bool {
	if !fours.MatchString(text[start:end]) {
		return false
	}
	from, to := start, end
	for from >= 5 && (from == 5 || !isASCIIAlnum(text[from-6])) && isGroup(text[from-5:from-1]) && isGap(text[from-1]) {
		from -= 5
	}
	for to+5 <= len(text) && (to+5 == len(text) || !isASCIIAlnum(text[to+5])) && isGap(text[to]) && isGroup(text[to+1:to+5]) {
		to += 5
	}
	if from == start && to == end {
		return false
	}
	n := (to - from + 1) / 5
	if end-start != 19 || (start-from)%20 != 0 {
		return true
	}
	for i := 0; i+4 <= n; i += 4 {
		if CardBrand(DigitsOnly(text[from+5*i:from+5*i+19])) == "" {
			return true
		}
	}
	return false
}

func isGap(c byte) bool { return c == ' ' || c == '-' }

func isGroup(s string) bool {
	for i := range len(s) {
		if !isASCIIDigit(s[i]) {
			return false
		}
	}
	return true
}

type cardRange struct {
	brand   string
	low, hi int
	digits  int
	lengths []int
}

var cardRanges = []cardRange{
	{"Visa", 4, 4, 1, []int{13, 16}},
	{"Mastercard", 51, 55, 2, []int{16}},
	{"Mastercard", 2221, 2720, 4, []int{16}},
	{"American Express", 34, 34, 2, []int{15}},
	{"American Express", 37, 37, 2, []int{15}},
	{"Discover", 6011, 6011, 4, []int{16, 19}},
	{"Discover", 644, 649, 3, []int{16, 19}},
	{"Discover", 65, 65, 2, []int{16, 19}},
	{"JCB", 3528, 3589, 4, []int{16, 17, 18, 19}},
	{"Maestro", 50, 50, 2, []int{12, 13, 14, 15, 16, 17, 18, 19}},
	{"Maestro", 56, 69, 2, []int{12, 13, 14, 15, 16, 17, 18, 19}},
}

// CardBrand returns the brand of a valid card number, or "" if the number is not a valid card.
func CardBrand(s string) string {
	if len(s) < 12 || len(s) > 19 || !Luhn(s) {
		return ""
	}
	for _, r := range cardRanges {
		prefix, err := strconv.Atoi(s[:r.digits])
		if err != nil || prefix < r.low || prefix > r.hi {
			continue
		}
		for _, l := range r.lengths {
			if l == len(s) {
				return r.brand
			}
		}
	}
	return ""
}

// ValidGTIN reports whether s is a GTIN-8, GTIN-12 (UPC-A), GTIN-13 (EAN-13) or GTIN-14 product code: from the
// right, the digits before the check digit are weighted 3, 1, 3, 1 and the check digit brings the sum to a
// multiple of ten. Source: GS1 General Specifications, section 7.9 (check digit calculation).
func ValidGTIN(s string) bool {
	switch len(s) {
	case 8, 12, 13, 14:
	default:
		return false
	}
	d, ok := Digits(s)
	if !ok {
		return false
	}
	sum := 0
	for i := len(d) - 2; i >= 0; i-- {
		w := 1
		if (len(d)-2-i)%2 == 0 {
			w = 3
		}
		sum += d[i] * w
	}
	return (10-sum%10)%10 == d[len(d)-1]
}

// Luhn reports whether a digit string passes the Luhn (mod 10) check.
func Luhn(s string) bool {
	sum, double := 0, false
	for i := len(s) - 1; i >= 0; i-- {
		c := s[i]
		if c < '0' || c > '9' {
			return false
		}
		n := int(c - '0')
		if double {
			n *= 2
			if n > 9 {
				n -= 9
			}
		}
		sum += n
		double = !double
	}
	return sum%10 == 0
}
