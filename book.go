package ledger

import (
	"sort"

	"github.com/samber/lo"
)

// Book is a parsed journal: the transactions and the account declarations
// that say how to read them.
//
// It is what the reports are built from. Classifying an account reads the
// declarations, so they are held together rather than passed around in pairs.
type Book struct {
	Transactions []*Transaction
	Accounts     []AccountDecl
	// ClosingTag marks the entries a year-end close generates. An income
	// statement leaves them out, because they exist to empty the income and
	// expense accounts and counting them would flatten the result they were
	// computed from. A balance sheet keeps them.
	ClosingTag string

	classifier *Classifier
}

// DefaultClosingTag is the tag a year-end close writes on its entries.
const DefaultClosingTag = "closing"

// NewBook bundles a parsed journal with its account declarations.
func NewBook(transactions []*Transaction, accounts []AccountDecl) *Book {
	return &Book{
		Transactions: transactions,
		Accounts:     accounts,
		ClosingTag:   DefaultClosingTag,
		classifier:   NewClassifier(accounts),
	}
}

// Classify reports how an account is presented in the statements.
func (b *Book) Classify(account string) AccountType {
	if b.classifier == nil {
		b.classifier = NewClassifier(b.Accounts)
	}
	return b.classifier.Classify(account)
}

// Balances totals every account's postings over a range, per currency.
//
// Nothing is rolled up into parent accounts: an account that is posted to
// directly as well as through its children would otherwise be counted twice,
// or have its own postings dropped when the roll-up is undone.
func (b *Book) Balances(within DateRange, withClosing bool) map[string]Amounts {
	balances := make(map[string]Amounts)
	for _, trans := range b.Transactions {
		if !within.Contains(trans.Date) {
			continue
		}
		if !withClosing && b.IsClosingEntry(trans) {
			continue
		}
		for _, posting := range trans.AccountChanges {
			balances[posting.Name] = balances[posting.Name].Add(posting.Currency, posting.Balance)
		}
	}
	return balances
}

// IsClosingEntry reports whether an entry was written by a year-end close.
func (b *Book) IsClosingEntry(trans *Transaction) bool {
	if b.ClosingTag == "" {
		return false
	}
	_, tagged := trans.Tags().Get(b.ClosingTag)
	return tagged
}

// AccountNames are every account the book posts to or declares, in name
// order.
func (b *Book) AccountNames() []string {
	named := lo.Map(b.Accounts, func(a AccountDecl, _ int) string { return a.Name })
	for _, trans := range b.Transactions {
		for _, posting := range trans.AccountChanges {
			named = append(named, posting.Name)
		}
	}
	names := lo.Uniq(named)
	sort.Strings(names)
	return names
}

// sortedAccounts are the accounts a set of balances holds, in name order.
func sortedAccounts(balances map[string]Amounts) []string {
	accounts := lo.Keys(balances)
	sort.Strings(accounts)
	return accounts
}

// currenciesOf is every currency a set of balances holds, in name order.
func currenciesOf(balances ...map[string]Amounts) []string {
	var all []string
	for _, set := range balances {
		for _, amounts := range set {
			all = append(all, amounts.Currencies()...)
		}
	}
	currencies := lo.Uniq(all)
	sort.Strings(currencies)
	return currencies
}

// totalOf adds up the balances of every account of the given types.
func (b *Book) totalOf(balances map[string]Amounts, types ...AccountType) Amounts {
	total := Amounts{}
	for account, amounts := range balances {
		if lo.Contains(types, b.Classify(account)) {
			total = total.AddAmounts(amounts)
		}
	}
	return total
}

// accountsOfType are the accounts of the given type that hold anything, in
// name order.
func (b *Book) accountsOfType(balances map[string]Amounts, t AccountType) []string {
	names := lo.FilterMap(lo.Keys(balances), func(account string, _ int) (string, bool) {
		return account, b.Classify(account) == t && !balances[account].IsZero()
	})
	sort.Strings(names)
	return names
}
