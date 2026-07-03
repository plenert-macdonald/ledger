package ledger

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

// TestConversionEncodingSign is a regression test for a two-currency conversion
// whose @@ total price was previously inferred/encoded as a *negative* amount
// without its currency, e.g. "USD 14283.61 @@ -300000.00". That output is
// non-standard: the cost then shares the sign of the matching posting, so tools
// like hledger reject the transaction as unbalanced ("the real postings all
// have the same sign"). The total price must be a positive magnitude with its
// currency: "USD 14283.61 @@ CZK 300000.00".
func TestConversionEncodingSign(t *testing.T) {
	// Inputs that must all produce the same canonical, balanced result:
	//   - implicit conversion (no @@ at all; inferred)
	//   - explicit positive @@ with currency (canonical)
	//   - legacy buggy negative @@ (must be read as a positive total price)
	cases := []struct {
		name string
		data string
	}{
		{
			"implicit",
			`2026/05/17 Converted CZK to USD
    assets:wise:czk    CZK -300000.00
    assets:wise:usd    USD 14283.61
`,
		},
		{
			"explicit positive",
			`2026/05/17 Converted CZK to USD
    assets:wise:czk    CZK -300000.00
    assets:wise:usd    USD 14283.61 @@ CZK 300000.00
`,
		},
		{
			"legacy negative",
			`2026/05/17 Converted CZK to USD
    assets:wise:czk    CZK -300000.00
    assets:wise:usd    USD 14283.61 @@ CZK -300000.00
`,
		},
	}

	want := decimal.NewFromInt(300000)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Parsing succeeds only if the transaction balances.
			transactions, err := ParseLedger("", strings.NewReader(tc.data))
			if err != nil {
				t.Fatalf("parse failed (transaction should balance): %v", err)
			}
			if len(transactions) != 1 {
				t.Fatalf("expected 1 transaction, got %d", len(transactions))
			}

			// The USD posting must carry the converted total as a positive
			// magnitude in CZK.
			var usd *Account
			for i := range transactions[0].AccountChanges {
				if transactions[0].AccountChanges[i].Currency == "USD" {
					usd = &transactions[0].AccountChanges[i]
				}
			}
			if usd == nil || usd.Converted == nil {
				t.Fatalf("USD posting missing converted total: %+v", transactions[0].AccountChanges)
			}
			if !usd.Converted.Equal(want) {
				t.Errorf("Converted = %s, want %s", usd.Converted, want)
			}
			if usd.ConvertedCurrency != "CZK" {
				t.Errorf("ConvertedCurrency = %q, want %q", usd.ConvertedCurrency, "CZK")
			}

			// Encoded output must show "@@ CZK 300000.00" — positive, with
			// currency — and never a negative @@.
			var buf strings.Builder
			enc := NewEncoder(&buf, 80, strings.Repeat(" ", 80))
			if err := enc.Encode(transactions); err != nil {
				t.Fatalf("encode failed: %v", err)
			}
			out := buf.String()
			if !strings.Contains(out, "@@ CZK 300000.00") {
				t.Errorf("encoded output missing positive @@ with currency:\n%s", out)
			}
			if strings.Contains(out, "@@ CZK -") || strings.Contains(out, "@@ -") {
				t.Errorf("encoded output has a negative @@ total price:\n%s", out)
			}

			// Re-parsing the encoded output must also balance.
			if _, err := ParseLedger("", strings.NewReader(out)); err != nil {
				t.Errorf("re-parse of encoded output failed: %v\n%s", err, out)
			}
		})
	}
}
