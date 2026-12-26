package ledger

import (
	"sort"

	"errors"

	"github.com/shopspring/decimal"
)

var (
	ErrNeedAtLeastTwoPostings        = errors.New("need at least two postings")
	ErrNoEmptyAccountForExtraBalance = errors.New("unable to balance transaction: no empty account to place extra balance")
	ErrMoreThanOneEmptyAccountInTx   = errors.New("unable to balance transaction: more than one account empty")
	ErrBalanceAssertionFailed        = errors.New("balance assertion failed")
)

// convertedCost returns the cost of a posting that carries an @@ total price,
// expressed in its ConvertedCurrency. Converted is stored as a positive
// magnitude, so the cost takes the sign of the posting's own Balance — matching
// standard ledger/hledger semantics where "@@ <amount>" is always positive.
func convertedCost(a *Account) decimal.Decimal {
	c := a.Converted.Abs()
	if a.Balance.IsNegative() {
		return c.Neg()
	}
	return c
}

func (t *Transaction) IsBalanced() error {
	if len(t.AccountChanges) < 2 {
		return ErrNeedAtLeastTwoPostings
	}

	if err := t.inferConversionFactorForTwoCurrencyTx(); err != nil {
		return err
	}

	// Per currency, and at cost: a posting bought with another currency
	// counts in the currency it was paid in. Adding every posting into one
	// total regardless of currency makes a hundred dollars cancel a hundred
	// euros, which is how a transaction between two currencies came to be
	// read one way or another depending on its figures.
	totals := make(map[string]decimal.Decimal, 2)
	var numEmpty int
	var emptyAccIndex int

	for i := range t.AccountChanges {
		acc := &t.AccountChanges[i]
		if acc.Balance.IsZero() && acc.Converted == nil && acc.ConversionFactor == nil {
			numEmpty++
			emptyAccIndex = i
			continue
		}
		currency, amount := costOf(acc)
		totals[currency] = totals[currency].Add(amount)
	}

	mergeUnnamedPrice(totals)

	var left []string
	for currency, total := range totals {
		if !total.IsZero() {
			left = append(left, currency)
		}
	}
	if len(left) == 0 {
		return nil
	}

	switch {
	case numEmpty > 1:
		return ErrMoreThanOneEmptyAccountInTx
	case numEmpty == 1 && len(left) == 1:
		// One posting without an amount and one currency unaccounted for:
		// it is obvious where the remainder goes.
		t.AccountChanges[emptyAccIndex].Balance = totals[left[0]].Neg()
		t.AccountChanges[emptyAccIndex].Currency = left[0]
		return nil
	default:
		return ErrNoEmptyAccountForExtraBalance
	}
}

// mergeUnnamedPrice folds a price written without a commodity into the only
// other one in the transaction.
//
// "@ 0.5" says what a unit is worth but not in what, and there is only one
// other thing it can be in. Left on its own it would read as a currency with
// no name, and the transaction would never balance.
func mergeUnnamedPrice(totals map[string]decimal.Decimal) {
	unnamed, ok := totals[""]
	if !ok || len(totals) != 2 {
		return
	}
	for currency := range totals {
		if currency != "" {
			totals[currency] = totals[currency].Add(unnamed)
			delete(totals, "")
			return
		}
	}
}

// costOf is what a posting contributes to balancing: the currency it was
// paid in and how much, which is its own amount unless it carries a price.
func costOf(a *Account) (string, decimal.Decimal) {
	switch {
	case a.Converted != nil:
		return a.ConvertedCurrency, convertedCost(a)
	case a.ConversionFactor != nil:
		return a.ConversionFactorCurrency, a.Balance.Mul(*a.ConversionFactor)
	default:
		return a.Currency, a.Balance
	}
}

// inferConversionFactorForTwoCurrencyTx works out what a transaction between
// two currencies converted at, when it does not say.
//
// It only does so when nothing says: a written `@` or `@@` is the statement
// of record, and filling in a second price from whatever is left over would
// make any stated price come out right, however wrong it was.
func (t *Transaction) inferConversionFactorForTwoCurrencyTx() error {
	totals := make(map[string]decimal.Decimal, 2)
	for i := range t.AccountChanges {
		acc := &t.AccountChanges[i]
		if acc.Converted != nil || acc.ConversionFactor != nil {
			return nil
		}
		if acc.Currency == "" || acc.Balance.IsZero() {
			return nil
		}
		totals[acc.Currency] = totals[acc.Currency].Add(acc.Balance)
	}
	if len(totals) != 2 {
		return nil
	}

	// The base currency is the lower of the two by name, so that two reads of
	// the same journal agree on which side carries the price.
	currencies := make([]string, 0, 2)
	for currency := range totals {
		currencies = append(currencies, currency)
	}
	sort.Strings(currencies)
	base, other := currencies[0], currencies[1]

	if totals[base].IsZero() || totals[other].IsZero() {
		return nil
	}
	for i := range t.AccountChanges {
		acc := &t.AccountChanges[i]
		if acc.Currency != other {
			continue
		}
		// The total price is stored as a positive magnitude in the base
		// currency; convertedCost reapplies the posting's sign.
		conv := acc.Balance.Mul(totals[base]).Div(totals[other]).Abs()
		acc.Converted = &conv
		acc.ConvertedCurrency = base
	}
	return nil
}
