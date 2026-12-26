package ledger

import (
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func encoderFixture() *Transaction {
	return &Transaction{
		Date:  time.Date(2024, 1, 5, 0, 0, 0, 0, time.UTC),
		Payee: "Acme Ltd",
		AccountChanges: []Account{
			{Name: "expenses:office", Balance: decimal.NewFromInt(10)},
			{Name: "assets:bank", Balance: decimal.NewFromInt(-10)},
		},
	}
}

// TestEncoderOptions covers the two things a journal written in hledger style
// needs from the encoder: ISO dates, and postings in the order they were
// given. Writing an imported entry alphabetically puts the category above the
// bank account it came from, which reads as though the import got the
// direction of the payment the wrong way round.
func TestEncoderOptions(t *testing.T) {
	tests := []struct {
		name      string
		configure func(*Encoder) *Encoder
		wantFirst string
		wantOrder []string
	}{
		{
			name:      "defaults keep the given order",
			configure: func(e *Encoder) *Encoder { return e },
			wantFirst: "2024/01/05 Acme Ltd",
			wantOrder: []string{"expenses:office", "assets:bank"},
		},
		{
			name:      "ISO date layout",
			configure: func(e *Encoder) *Encoder { return e.SetDateLayout("2006-01-02") },
			wantFirst: "2024-01-05 Acme Ltd",
			wantOrder: []string{"expenses:office", "assets:bank"},
		},
		{
			name:      "sorting on request",
			configure: func(e *Encoder) *Encoder { return e.SetSortPostings(true) },
			wantFirst: "2024/01/05 Acme Ltd",
			wantOrder: []string{"assets:bank", "expenses:office"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var buf strings.Builder
			if err := tc.configure(NewEncoder(&buf, 80, strings.Repeat(" ", 80))).Encode(encoderFixture()); err != nil {
				t.Fatalf("encode: %v", err)
			}
			lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
			if lines[0] != tc.wantFirst {
				t.Errorf("first line = %q, want %q", lines[0], tc.wantFirst)
			}
			for i, want := range tc.wantOrder {
				if !strings.Contains(lines[i+1], want) {
					t.Errorf("posting line %d = %q, want it to name %q", i, lines[i+1], want)
				}
			}
		})
	}
}

// TestEncoderLeavesInputAlone checks encoding does not reorder the caller's
// postings. Sorting them in place means a transaction changes identity merely
// by being displayed, so a later byte-exact edit built from the same value
// rewrites the wrong posting line.
func TestEncoderLeavesInputAlone(t *testing.T) {
	trans := &Transaction{
		Date:  time.Date(2024, 1, 5, 0, 0, 0, 0, time.UTC),
		Payee: "Acme Ltd",
		AccountChanges: []Account{
			{Name: "expenses:office", Balance: decimal.NewFromInt(10)},
			{Name: "assets:bank", Balance: decimal.NewFromInt(-10)},
		},
	}
	var buf strings.Builder
	if err := NewEncoder(&buf, 80, strings.Repeat(" ", 80)).Encode(trans); err != nil {
		t.Fatalf("encode: %v", err)
	}
	want := []string{"expenses:office", "assets:bank"}
	for i, name := range want {
		if trans.AccountChanges[i].Name != name {
			t.Errorf("posting %d is now %q, want the caller's order %q",
				i, trans.AccountChanges[i].Name, name)
		}
	}
}

// TestEncoderWritesTheAssertionCurrency covers a balance assertion on a
// posting that names its currency.
//
// A journal round-tripped through the encoder has to say the same thing it
// said before. The assertion is checked against the running balance of one
// (account, currency) pair, so writing "= 630.21" where the input said
// "= USD 630.21" states the balance of an account in no currency at all —
// and in an account holding two of them, that reads as the wrong one.
func TestEncoderWritesTheAssertionCurrency(t *testing.T) {
	assert := decimal.RequireFromString("630.21")
	tests := []struct {
		name    string
		posting Account
		want    string
	}{
		{
			name: "a posting with a currency",
			posting: Account{
				Name:          "assets:wise",
				Currency:      "USD",
				Balance:       decimal.RequireFromString("-39.33"),
				BalanceAssert: &assert,
			},
			want: "USD -39.33 = USD 630.21",
		},
		{
			name: "a posting without one",
			posting: Account{
				Name:          "assets:bank",
				Balance:       decimal.RequireFromString("-39.33"),
				BalanceAssert: &assert,
			},
			want: "-39.33 = 630.21",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			trans := &Transaction{
				Date:           time.Date(2024, 1, 5, 0, 0, 0, 0, time.UTC),
				Payee:          "Acme Ltd",
				AccountChanges: []Account{tc.posting},
			}

			var out strings.Builder
			if err := NewEncoder(&out, 80, strings.Repeat(" ", 80)).Encode(trans); err != nil {
				t.Fatalf("Encode: %v", err)
			}
			if !strings.Contains(out.String(), tc.want) {
				t.Errorf("encoded as:\n%s\nwant a posting reading %q", out.String(), tc.want)
			}
		})
	}
}
