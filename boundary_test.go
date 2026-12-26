package ledger

import (
	"strings"
	"testing"
)

// TestTransactionEndsAtUnindentedLine covers journals written without a blank
// line between entries, which hledger accepts. Ending a transaction only at a
// blank line swallowed the next date line as a zero-amount posting: the
// entries merged, the merged transaction still balanced, and no error was
// reported — the second transaction simply vanished from every report.
func TestTransactionEndsAtUnindentedLine(t *testing.T) {
	tests := []struct {
		name       string
		data       string
		wantPayees []string
	}{
		{
			name: "blank line between entries",
			data: "2024-01-05 One\n    expenses:food  12.50\n    assets:bank  -12.50\n\n" +
				"2024-01-06 Two\n    expenses:food  1.00\n    assets:bank  -1.00\n",
			wantPayees: []string{"One", "Two"},
		},
		{
			name: "no blank line between entries",
			data: "2024-01-05 One\n    expenses:food  12.50\n    assets:bank  -12.50\n" +
				"2024-01-06 Two\n    expenses:food  1.00\n    assets:bank  -1.00\n",
			wantPayees: []string{"One", "Two"},
		},
		{
			name: "directive straight after an entry",
			data: "2024-01-05 One\n    expenses:food  12.50\n    assets:bank  -12.50\n" +
				"account expenses:food\n\n" +
				"2024-01-06 Two\n    expenses:food  1.00\n    assets:bank  -1.00\n",
			wantPayees: []string{"One", "Two"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			transactions, err := ParseLedger("", strings.NewReader(tc.data))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if len(transactions) != len(tc.wantPayees) {
				t.Fatalf("got %d transactions, want %d", len(transactions), len(tc.wantPayees))
			}
			for i, want := range tc.wantPayees {
				if got := transactions[i].Payee; got != want {
					t.Errorf("transaction %d payee = %q, want %q", i, got, want)
				}
				if n := len(transactions[i].AccountChanges); n != 2 {
					t.Errorf("transaction %q has %d postings, want 2", want, n)
				}
			}
		})
	}
}
