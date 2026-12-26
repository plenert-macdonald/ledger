package ledger

import (
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/shopspring/decimal"
)

// RegisterEntry is one posting as a register shows it: what it was, where it
// went, and what the account stood at afterwards.
type RegisterEntry struct {
	Date     time.Time
	Payee    string
	Account  string
	Currency string
	Amount   decimal.Decimal
	// Running is the total of every entry down to and including this one, in
	// this entry's own currency. Currencies are counted apart: a register of
	// an account holding two of them has two running totals, each shown
	// against the entries that moved it.
	Running decimal.Decimal
	// Totals is every currency's running total at this entry, which is what
	// a register showing a book in more than one currency has to print. It
	// is a snapshot: later entries do not change it.
	Totals Amounts
	Status Status
	Pos    Position
}

// RegisterOptions narrow what a register covers. The zero value is the whole
// book.
type RegisterOptions struct {
	// Accounts keeps only postings whose account contains one of these, as
	// the command line's account filters do. None keeps them all.
	Accounts []string
	// Payee keeps only entries whose payee contains this text.
	Payee string
	// Within keeps only entries dated inside this range.
	Within DateRange
	// Currency keeps only postings in this currency. A statement is in one
	// currency, and a running total across two means nothing.
	Currency string
	// OnlyCurrency distinguishes "no currency asked for" from "the currency
	// with no name", which a book that writes bare numbers uses.
	OnlyCurrency bool
}

// Register lists postings in the order the book reads, each with the running
// total of its account's currency.
//
// This is what a register report is: the arithmetic of it, with no opinion
// about how wide the columns are. The command line formats what comes back,
// and so can anything else.
func Register(transactions []*Transaction, opts RegisterOptions) []RegisterEntry {
	totals := Amounts{}
	var entries []RegisterEntry

	for _, trans := range transactions {
		if !opts.Within.Contains(trans.Date) {
			continue
		}
		if opts.Payee != "" && !strings.Contains(trans.Payee, opts.Payee) {
			continue
		}
		for _, posting := range trans.AccountChanges {
			if !opts.keeps(posting) {
				continue
			}
			totals = totals.Add(posting.Currency, posting.Balance)
			entries = append(entries, RegisterEntry{
				Date:     trans.Date,
				Payee:    trans.Payee,
				Account:  posting.Name,
				Currency: posting.Currency,
				Amount:   posting.Balance,
				Running:  totals.In(posting.Currency),
				Totals:   totals,
				Status:   posting.Status,
				Pos:      posting.Pos,
			})
		}
	}
	return entries
}

// keeps reports whether a posting is one the register was asked for.
func (o RegisterOptions) keeps(posting Account) bool {
	if o.OnlyCurrency && posting.Currency != o.Currency {
		return false
	}
	if len(o.Accounts) == 0 {
		return true
	}
	return lo.SomeBy(o.Accounts, func(filter string) bool {
		return strings.Contains(posting.Name, filter)
	})
}

// RunningBalances is what each account stood at after every transaction up to
// and including the last one given, counted per currency.
//
// It is what a balance assertion is checked against and what a register's
// last line shows, and it is here so that neither has to work it out again.
func RunningBalances(transactions []*Transaction) map[string]Amounts {
	balances := make(map[string]Amounts)
	for _, trans := range transactions {
		for _, posting := range trans.AccountChanges {
			balances[posting.Name] = balances[posting.Name].Add(posting.Currency, posting.Balance)
		}
	}
	return balances
}
