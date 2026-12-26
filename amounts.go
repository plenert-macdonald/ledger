package ledger

import (
	"sort"

	"github.com/samber/lo"
	"github.com/shopspring/decimal"
)

// Amounts is money held in one or more currencies.
//
// Currencies are never added together and never converted: a balance of
// "USD 100, EUR 92" is two figures, and the only honest way to show it is as
// two figures. The empty string is a currency like any other, which is what a
// journal that names no commodity uses.
type Amounts map[string]decimal.Decimal

// Add returns the amounts with one more figure in it.
//
// The amounts added to are left as they were. Every method here reads as a
// value — "a = a.Add(...)" — so none of them may write through the map it was
// called on: a total handed to a caller has to stay the figure they were
// given, whatever is added up afterwards.
func (a Amounts) Add(currency string, amount decimal.Decimal) Amounts {
	next := a.Clone()
	next[currency] = next[currency].Add(amount)
	return next
}

// AddAmounts returns the amounts with every figure of other added to it.
func (a Amounts) AddAmounts(other Amounts) Amounts {
	next := a.Clone()
	for currency, amount := range other {
		next[currency] = next[currency].Add(amount)
	}
	return next
}

// Negate returns the amounts with every figure the other way round, which is
// what turning a credit balance into a debit one needs.
func (a Amounts) Negate() Amounts {
	return lo.MapValues(a, func(amount decimal.Decimal, _ string) decimal.Decimal {
		return amount.Neg()
	})
}

// In is the figure held in one currency, which is zero when none is.
func (a Amounts) In(currency string) decimal.Decimal { return a[currency] }

// Currencies are the currencies with a figure in them, in name order so that
// two reads of the same book agree on the order of the columns.
func (a Amounts) Currencies() []string {
	currencies := lo.Keys(a)
	sort.Strings(currencies)
	return currencies
}

// IsZero reports whether every figure is zero, which includes holding none.
func (a Amounts) IsZero() bool {
	return !lo.SomeBy(lo.Values(a), func(amount decimal.Decimal) bool { return !amount.IsZero() })
}

// Clone returns a copy.
func (a Amounts) Clone() Amounts { return lo.Assign(Amounts{}, a) }
