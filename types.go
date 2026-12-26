package ledger

import (
	"time"

	"github.com/shopspring/decimal"
)

// Position is where a parsed item was read from. Lines are 1-based and
// inclusive, so a one-line posting has BeginLine == EndLine. A zero BeginLine
// means the item was not read from a file.
//
// Callers that edit a journal in place need this: without it an edit has to
// re-find its transaction by matching text, and a journal holding two
// identical entries then edits whichever one it finds first.
type Position struct {
	File      string
	BeginLine int
	EndLine   int
}

// Status is a transaction or posting status mark.
type Status rune

const (
	// StatusUnmarked is a transaction or posting with no mark.
	StatusUnmarked Status = 0
	// StatusPending is the `!` mark.
	StatusPending Status = '!'
	// StatusCleared is the `*` mark.
	StatusCleared Status = '*'
)

// String returns the mark as it is written in a journal, or "" when unmarked.
func (s Status) String() string {
	if s == StatusUnmarked {
		return ""
	}
	return string(rune(s))
}

// Account holds the name and balance
type Account struct {
	Name string
	// Default "" for no currency/token displayed
	Currency string
	Balance  decimal.Decimal
	Comment  string

	// Balance converted using @@ notation. This is the total price of the
	// posting expressed in ConvertedCurrency, always stored as a positive
	// magnitude (standard ledger/hledger semantics); the cost takes the sign
	// of Balance.
	Converted *decimal.Decimal
	// Currency of the Converted amount (the "@@ <currency> <amount>" token).
	// May be "" if the source omitted it.
	ConvertedCurrency string
	// Conversion factor (per-unit price) using @ notation
	ConversionFactor *decimal.Decimal
	// Currency of the ConversionFactor (the "@ <currency> <rate>" token).
	// May be "" if the source omitted it.
	ConversionFactorCurrency string
	// Balance assertion using = notation
	BalanceAssert *decimal.Decimal

	// Status is the posting's own `*` or `!` mark, if it has one.
	Status Status

	// Pos is where the posting was read from. It is parse metadata rather
	// than part of the posting, so it is left out of marshalled output.
	Pos Position `json:"-"`
}

// Transaction is the basis of a ledger. The ledger holds a list of transactions.
// A Transaction has a Payee, Date (with no time, or to put another way, with
// hours,minutes,seconds values that probably doesn't make sense), and a list of
// Account values that hold the value of the transaction for each account.
type Transaction struct {
	Date           time.Time
	Payee          string
	PayeeComment   string
	AccountChanges []Account
	Comments       []string

	// Status is the transaction's `*` or `!` mark, if it has one.
	Status Status

	// Reference is the statement's own identifier for this entry, when the
	// importer that produced it had one (an OFX FITID, a CAMT proprietary
	// code). It is the only dependable way to tell an entry that has already
	// been imported from a genuine second payment of the same amount to the
	// same payee on the same day.
	Reference string

	// Pos is where the transaction was read from. It is parse metadata rather
	// than part of the transaction, so it is left out of marshalled output.
	Pos Position `json:"-"`
}
