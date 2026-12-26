package ledger

import (
	"strings"
	"testing"
)

// TestParseAmountPrecision checks amounts keep every digit they were written
// with. Routing them through float64 silently rewrites a large amount: a
// posting of 123456789012345678.91 came back as 123456789012345680, so the
// journal no longer said what the bank statement said.
func TestParseAmountPrecision(t *testing.T) {
	tests := []struct {
		name string
		data string
		want []string
	}{
		{
			name: "ordinary amounts",
			data: "2024-01-05 Coffee\n    expenses:food  12.50\n    assets:bank  -12.50\n",
			want: []string{"12.5", "-12.5"},
		},
		{
			name: "more digits than a float64 holds",
			data: "2024-01-05 Big\n    assets:bank  123456789012345678.91\n    income:x  -123456789012345678.91\n",
			want: []string{"123456789012345678.91", "-123456789012345678.91"},
		},
		{
			name: "many decimal places",
			data: "2024-01-05 Units\n    assets:stock  0.000000000000000001\n    equity:x  -0.000000000000000001\n",
			want: []string{"0.000000000000000001", "-0.000000000000000001"},
		},
		{
			name: "parenthesised expression still evaluates",
			data: "2024-01-05 Three\n    expenses:food  (123 * 3)\n    assets:bank  -369\n",
			want: []string{"369", "-369"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			transactions, err := ParseLedger("", strings.NewReader(tc.data))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			for i, want := range tc.want {
				if got := transactions[0].AccountChanges[i].Balance.String(); got != want {
					t.Errorf("posting %d balance = %s, want %s", i, got, want)
				}
			}
		})
	}
}
