package ledger

import (
	"testing"
	"time"
)

const registerJournal = `2024-01-05 Coffee Shop
    expenses:food     12.50
    assets:bank      -12.50

2024-01-06 Taxi
    expenses:travel   20.00
    assets:bank      -20.00

2024-02-01 Euros
    assets:eur     EUR 92.00
    assets:bank    USD -100.00
`

// TestRegister covers what a register is: every posting in the order the book
// reads, each with the running total of its own currency.
func TestRegister(t *testing.T) {
	book := testBook(t, registerJournal)

	t.Run("the whole book", func(t *testing.T) {
		entries := Register(book.Transactions, RegisterOptions{})
		if len(entries) != 6 {
			t.Fatalf("got %d entries, want every posting", len(entries))
		}
		// The running total is of the postings listed, so a register of the
		// whole book comes back to nothing after each balanced entry. It is
		// a running total per currency, not per account: see the filtered
		// case below for an account's own balance.
		want := []struct{ account, amount, running string }{
			{"expenses:food", "12.5", "12.5"},
			{"assets:bank", "-12.5", "0"},
			{"expenses:travel", "20", "20"},
			{"assets:bank", "-20", "0"},
		}
		for i, tc := range want {
			switch {
			case entries[i].Account != tc.account:
				t.Errorf("entry %d is on %s, want %s", i, entries[i].Account, tc.account)
			case entries[i].Amount.String() != tc.amount:
				t.Errorf("entry %d is %s, want %s", i, entries[i].Amount, tc.amount)
			case entries[i].Running.String() != tc.running:
				t.Errorf("entry %d runs to %s, want %s", i, entries[i].Running, tc.running)
			}
		}
	})

	t.Run("one account", func(t *testing.T) {
		entries := Register(book.Transactions, RegisterOptions{Accounts: []string{"assets:bank"}})
		if len(entries) != 3 {
			t.Fatalf("got %d entries, want the three on the bank account", len(entries))
		}
		if got := entries[1].Running.String(); got != "-32.5" {
			t.Errorf("the running total after two is %s, want -32.5", got)
		}
	})

	t.Run("each currency runs on its own", func(t *testing.T) {
		entries := Register(book.Transactions, RegisterOptions{})
		last := entries[len(entries)-1]
		if last.Currency != "USD" || last.Running.String() != "-100" {
			t.Errorf("the USD total is %s %s, want USD -100: currencies are counted apart",
				last.Currency, last.Running)
		}
		eur := entries[len(entries)-2]
		if eur.Currency != "EUR" || eur.Running.String() != "92" {
			t.Errorf("the EUR total is %s %s, want EUR 92", eur.Currency, eur.Running)
		}
	})

	t.Run("a date range", func(t *testing.T) {
		within := DateRange{To: time.Date(2024, 1, 5, 0, 0, 0, 0, time.UTC)}
		entries := Register(book.Transactions, RegisterOptions{Within: within})
		if len(entries) != 2 {
			t.Errorf("got %d entries, want the two of 5 January", len(entries))
		}
	})

	t.Run("a payee", func(t *testing.T) {
		entries := Register(book.Transactions, RegisterOptions{Payee: "Taxi"})
		if len(entries) != 2 || entries[0].Payee != "Taxi" {
			t.Errorf("got %d entries, want the two of the taxi", len(entries))
		}
	})
}

// TestRunningBalances checks what every account stood at, which is what a
// balance assertion is checked against.
func TestRunningBalances(t *testing.T) {
	balances := RunningBalances(testBook(t, registerJournal).Transactions)

	if got := balances["assets:bank"].In("").String(); got != "-32.5" {
		t.Errorf("the bank account holds %s, want -32.5", got)
	}
	if got := balances["assets:bank"].In("USD").String(); got != "-100" {
		t.Errorf("the bank account holds USD %s, want -100: currencies are kept apart", got)
	}
}
