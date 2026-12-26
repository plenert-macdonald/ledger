package ledger

import (
	"errors"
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

// TestBalancingIsPerCurrency covers a transaction that moves money between
// two currencies.
//
// Balancing added every posting into one total regardless of currency, so a
// hundred dollars against a hundred euros came to nothing and passed for
// balanced, while a hundred dollars against ninety euros did not and had a
// rate worked out for it. The same two postings were read two ways depending
// on the figures.
func TestBalancingIsPerCurrency(t *testing.T) {
	tests := []struct {
		name     string
		postings []Account
		wantErr  error
		// wantCost is the cost the posting at wantCostOn should end up with.
		wantCost   string
		wantCostOn int
	}{
		{
			name: "two currencies, no price, different figures",
			postings: []Account{
				{Name: "assets:eur", Currency: "EUR", Balance: decimal.RequireFromString("92")},
				{Name: "assets:usd", Currency: "USD", Balance: decimal.RequireFromString("-100")},
			},
			wantCost:   "92",
			wantCostOn: 1,
		},
		{
			name: "two currencies, no price, the same figure",
			postings: []Account{
				{Name: "assets:eur", Currency: "EUR", Balance: decimal.RequireFromString("-100")},
				{Name: "assets:usd", Currency: "USD", Balance: decimal.RequireFromString("100")},
			},
			wantCost:   "100",
			wantCostOn: 1,
		},
		{
			name: "a written price that covers the other side",
			postings: []Account{
				{
					Name: "assets:eur", Currency: "EUR", Balance: decimal.RequireFromString("92"),
					Converted: ptr(decimal.RequireFromString("100")), ConvertedCurrency: "USD",
				},
				{Name: "assets:usd", Currency: "USD", Balance: decimal.RequireFromString("-100")},
			},
			wantCost:   "100",
			wantCostOn: 0,
		},
		{
			name: "a written price that does not cover the other side",
			postings: []Account{
				{
					Name: "assets:eur", Currency: "EUR", Balance: decimal.RequireFromString("92"),
					Converted: ptr(decimal.RequireFromString("100")), ConvertedCurrency: "USD",
				},
				{Name: "assets:usd", Currency: "USD", Balance: decimal.RequireFromString("-90")},
			},
			wantErr: ErrNoEmptyAccountForExtraBalance,
		},
		{
			name: "one currency that does not add up",
			postings: []Account{
				{Name: "expenses:food", Currency: "USD", Balance: decimal.RequireFromString("92")},
				{Name: "assets:usd", Currency: "USD", Balance: decimal.RequireFromString("-100")},
			},
			wantErr: ErrNoEmptyAccountForExtraBalance,
		},
		{
			name: "an elided posting still takes the remainder",
			postings: []Account{
				{Name: "expenses:food", Currency: "USD", Balance: decimal.RequireFromString("12.50")},
				{Name: "assets:usd", Currency: "USD"},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			trans := &Transaction{Payee: "Test", AccountChanges: tc.postings}
			err := trans.IsBalanced()

			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("IsBalanced() = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("IsBalanced: %v", err)
			}
			if tc.wantCost == "" {
				return
			}

			got := trans.AccountChanges[tc.wantCostOn].Converted
			if got == nil {
				t.Fatalf("posting %d has no cost, want %s", tc.wantCostOn, tc.wantCost)
			}
			if got.String() != tc.wantCost {
				t.Errorf("posting %d cost %s, want %s", tc.wantCostOn, got, tc.wantCost)
			}
		})
	}
}

func ptr(d decimal.Decimal) *decimal.Decimal { return &d }
