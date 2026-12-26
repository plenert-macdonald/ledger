package ledger

import (
	"strings"
	"testing"
)

// TestParseStatus covers the `*` and `!` marks. Without them the mark is read
// as part of the payee or the account name, so a reconciled journal reports a
// payee of "* Acme Ltd" and an account of "* assets:bank" — the mark silently
// corrupts both the payee index and the chart of accounts.
func TestParseStatus(t *testing.T) {
	tests := []struct {
		name          string
		data          string
		wantPayee     string
		wantStatus    Status
		wantPostings  []string
		wantPostStats []Status
	}{
		{
			name:          "unmarked",
			data:          "2024-01-05 Acme Ltd\n    expenses:office  10.00\n    assets:bank  -10.00\n",
			wantPayee:     "Acme Ltd",
			wantStatus:    StatusUnmarked,
			wantPostings:  []string{"expenses:office", "assets:bank"},
			wantPostStats: []Status{StatusUnmarked, StatusUnmarked},
		},
		{
			name:          "cleared transaction",
			data:          "2024-01-05 * Acme Ltd\n    expenses:office  10.00\n    assets:bank  -10.00\n",
			wantPayee:     "Acme Ltd",
			wantStatus:    StatusCleared,
			wantPostings:  []string{"expenses:office", "assets:bank"},
			wantPostStats: []Status{StatusUnmarked, StatusUnmarked},
		},
		{
			name:          "pending transaction",
			data:          "2024-01-05 ! Acme Ltd\n    expenses:office  10.00\n    assets:bank  -10.00\n",
			wantPayee:     "Acme Ltd",
			wantStatus:    StatusPending,
			wantPostings:  []string{"expenses:office", "assets:bank"},
			wantPostStats: []Status{StatusUnmarked, StatusUnmarked},
		},
		{
			name:          "cleared posting",
			data:          "2024-01-05 Acme Ltd\n    * expenses:office  10.00\n    ! assets:bank  -10.00\n",
			wantPayee:     "Acme Ltd",
			wantStatus:    StatusUnmarked,
			wantPostings:  []string{"expenses:office", "assets:bank"},
			wantPostStats: []Status{StatusCleared, StatusPending},
		},
		{
			name:          "payee that merely starts with a star word",
			data:          "2024-01-05 *Starred Payee\n    expenses:office  10.00\n    assets:bank  -10.00\n",
			wantPayee:     "*Starred Payee",
			wantStatus:    StatusUnmarked,
			wantPostings:  []string{"expenses:office", "assets:bank"},
			wantPostStats: []Status{StatusUnmarked, StatusUnmarked},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			transactions, err := ParseLedger("", strings.NewReader(tc.data))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if len(transactions) != 1 {
				t.Fatalf("got %d transactions, want 1", len(transactions))
			}
			trans := transactions[0]
			if trans.Payee != tc.wantPayee {
				t.Errorf("payee = %q, want %q", trans.Payee, tc.wantPayee)
			}
			if trans.Status != tc.wantStatus {
				t.Errorf("status = %q, want %q", trans.Status, tc.wantStatus)
			}
			for i, wantName := range tc.wantPostings {
				if got := trans.AccountChanges[i].Name; got != wantName {
					t.Errorf("posting %d name = %q, want %q", i, got, wantName)
				}
				if got := trans.AccountChanges[i].Status; got != tc.wantPostStats[i] {
					t.Errorf("posting %d status = %q, want %q", i, got, tc.wantPostStats[i])
				}
			}
		})
	}
}

// TestEncodeStatusRoundTrip checks the encoder writes the marks back, so a
// reconciled transaction stays reconciled when it is re-encoded.
func TestEncodeStatusRoundTrip(t *testing.T) {
	tests := []struct {
		name string
		data string
	}{
		{"cleared transaction", "2024/01/05 * Acme Ltd\n    assets:bank  -10.00\n    expenses:office  10.00\n"},
		{"pending transaction", "2024/01/05 ! Acme Ltd\n    assets:bank  -10.00\n    expenses:office  10.00\n"},
		{"cleared posting", "2024/01/05 Acme Ltd\n    * assets:bank  -10.00\n    expenses:office  10.00\n"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			transactions, err := ParseLedger("", strings.NewReader(tc.data))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			var buf strings.Builder
			if err := NewEncoder(&buf, 80, strings.Repeat(" ", 80)).Encode(transactions); err != nil {
				t.Fatalf("encode: %v", err)
			}
			reparsed, err := ParseLedger("", strings.NewReader(buf.String()))
			if err != nil {
				t.Fatalf("re-parse of %q: %v", buf.String(), err)
			}
			if reparsed[0].Status != transactions[0].Status {
				t.Errorf("transaction status = %q, want %q (encoded: %q)",
					reparsed[0].Status, transactions[0].Status, buf.String())
			}
			for i := range transactions[0].AccountChanges {
				want := transactions[0].AccountChanges[i].Status
				if got := reparsed[0].AccountChanges[i].Status; got != want {
					t.Errorf("posting %d status = %q, want %q (encoded: %q)", i, got, want, buf.String())
				}
			}
		})
	}
}
