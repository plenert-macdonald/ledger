package ledger

import "strings"

// AccountType is how an account is presented in the financial statements.
type AccountType int

// The five types hledger recognises, and the absence of one.
const (
	Unclassified AccountType = iota
	Asset
	Liability
	Equity
	Income
	Expense
)

// TypeTag is the account tag that says which it is: "; type: Asset".
const TypeTag = "type"

// AccountSeparator divides an account name into its parts.
const AccountSeparator = ":"

// Classify reports how an account is presented, from its own `type:` tag
// where it has one and from its top-level name where it does not.
//
// An account that matches neither is Unclassified rather than guessed at: a
// statement that silently files an account under the wrong heading is worse
// than one that says it does not know.
func Classify(account string, tags Tags) AccountType {
	if value, ok := tags.Get(TypeTag); ok {
		if t, known := typeFromTag(value); known {
			return t
		}
	}
	return typeFromName(topLevel(account))
}

// topLevel is the first part of an account name.
func topLevel(account string) string {
	top, _, _ := strings.Cut(account, AccountSeparator)
	return top
}

// typeFromTag reads a `type:` value. hledger matches on the first letter, so
// both the letter and the spelled-out word are accepted.
func typeFromTag(value string) (AccountType, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "a", "asset", "assets", "c", "cash":
		return Asset, true
	case "l", "liability", "liabilities":
		return Liability, true
	case "e", "equity":
		return Equity, true
	case "r", "revenue", "revenues", "income":
		return Income, true
	case "x", "expense", "expenses":
		return Expense, true
	}
	return Unclassified, false
}

// typeFromName classifies by the conventional top-level account name.
func typeFromName(top string) AccountType {
	switch strings.ToLower(top) {
	case "assets", "asset", "cash":
		return Asset
	case "liabilities", "liability":
		return Liability
	case "equity":
		return Equity
	case "income", "revenue", "revenues":
		return Income
	case "expenses", "expense":
		return Expense
	}
	return Unclassified
}

// OnBalanceSheet reports whether the type carries a balance forward.
func (t AccountType) OnBalanceSheet() bool {
	return t == Asset || t == Liability || t == Equity
}

// OnIncomeStatement reports whether the type is closed out at year end.
func (t AccountType) OnIncomeStatement() bool {
	return t == Income || t == Expense
}

// String is the type's name in the singular.
func (t AccountType) String() string {
	switch t {
	case Asset:
		return "Asset"
	case Liability:
		return "Liability"
	case Equity:
		return "Equity"
	case Income:
		return "Income"
	case Expense:
		return "Expense"
	default:
		return "Unclassified"
	}
}

// Plural is the type's name as a statement heading.
func (t AccountType) Plural() string {
	switch t {
	case Asset:
		return "Assets"
	case Liability:
		return "Liabilities"
	case Income:
		return "Income"
	case Expense:
		return "Expenses"
	case Equity:
		return "Equity"
	default:
		return "Unclassified"
	}
}

// Classifier answers what type an account is, from the book's own account
// declarations. An account the book never declares is classified by name.
type Classifier struct {
	byName map[string]Tags
}

// NewClassifier reads the account declarations once, so that classifying
// every account of a large book does not re-parse their tags each time.
func NewClassifier(decls []AccountDecl) *Classifier {
	byName := make(map[string]Tags, len(decls))
	for _, decl := range decls {
		byName[decl.Name] = decl.Tags()
	}
	return &Classifier{byName: byName}
}

// Classify reports how an account is presented.
//
// A `type:` tag is inherited by everything beneath the account that carries
// it, which is what hledger does: declaring "assets:bank  ; type: Asset" is
// meant to cover assets:bank:checking too.
func (c *Classifier) Classify(account string) AccountType {
	for name := account; name != ""; name = parentOf(name) {
		if tags, declared := c.byName[name]; declared {
			if value, tagged := tags.Get(TypeTag); tagged {
				if t, known := typeFromTag(value); known {
					return t
				}
			}
		}
	}
	return typeFromName(topLevel(account))
}

// parentOf is the account one level up, and "" at the top.
func parentOf(account string) string {
	cut := strings.LastIndex(account, AccountSeparator)
	if cut < 0 {
		return ""
	}
	return account[:cut]
}
