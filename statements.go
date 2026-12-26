package ledger

// RowKind says how a statement row is to be read.
type RowKind int

// The kinds of row a statement holds.
const (
	// DetailRow is one account, or one named figure.
	DetailRow RowKind = iota
	// HeadingRow names a section.
	HeadingRow
	// SubtotalRow totals the section above it.
	SubtotalRow
	// TotalRow totals the statement.
	TotalRow
	// BlankRow separates sections.
	BlankRow
)

// StatementRow is one line of a statement.
type StatementRow struct {
	Kind    RowKind
	Label   string
	Account string
	// Current and Prior are the figures for the span and the one before it.
	Current Amounts
	Prior   Amounts
	// Debit and Credit are filled in by the trial balance only.
	Debit  Amounts
	Credit Amounts
}

// Statement is a finished report: rows, and what it is of.
type Statement struct {
	Title string
	Span  Span
	Prior Span
	Rows  []StatementRow
	// Balanced says whether the statement's own check held. One that does not
	// balance is returned anyway, marked, because refusing to show it leaves
	// the reader no way to find out what is wrong.
	Balanced bool
	// Currencies is every currency the statement holds, in name order, so
	// that a renderer can give each one a column. Nothing is converted.
	Currencies []string
}

// upTo is everything on or before the end of a span, which is what a balance
// is: a position, not a movement.
func upTo(s Span) DateRange { return DateRange{To: s.Range().To} }

// TrialBalance lists every account with a balance, as a debit or a credit,
// and checks that the two sides agree.
func (b *Book) TrialBalance(span Span) Statement {
	balances := b.Balances(upTo(span), true)
	prior := b.Balances(upTo(span.Previous()), true)

	statement := Statement{
		Title:      "Trial balance",
		Span:       span,
		Prior:      span.Previous(),
		Currencies: currenciesOf(balances, prior),
	}

	debits, credits := Amounts{}, Amounts{}
	for _, account := range sortedAccounts(balances) {
		amounts := balances[account]
		if amounts.IsZero() {
			continue
		}
		debit, credit := split(amounts)
		debits = debits.AddAmounts(debit)
		credits = credits.AddAmounts(credit)
		statement.Rows = append(statement.Rows, StatementRow{
			Kind:    DetailRow,
			Label:   account,
			Account: account,
			Current: amounts,
			Prior:   prior[account],
			Debit:   debit,
			Credit:  credit,
		})
	}

	statement.Rows = append(statement.Rows, StatementRow{
		Kind:   TotalRow,
		Label:  "Total",
		Debit:  debits,
		Credit: credits,
	})
	statement.Balanced = debits.AddAmounts(credits.Negate()).IsZero()
	return statement
}

// split puts a balance on the side it belongs: what an account holds is a
// debit, what it owes is a credit.
func split(amounts Amounts) (debit, credit Amounts) {
	debit, credit = Amounts{}, Amounts{}
	for currency, amount := range amounts {
		if amount.IsNegative() {
			credit = credit.Add(currency, amount.Neg())
			continue
		}
		debit = debit.Add(currency, amount)
	}
	return debit, credit
}

// BalanceSheet is what the book holds and owes at the end of the span.
//
// The result for the span is carried into equity, so the sheet balances
// before a year-end close has been run as well as after it.
func (b *Book) BalanceSheet(span Span) Statement {
	current := b.Balances(upTo(span), true)
	prior := b.Balances(upTo(span.Previous()), true)

	statement := Statement{
		Title:      "Balance sheet",
		Span:       span,
		Prior:      span.Previous(),
		Currencies: currenciesOf(current, prior),
	}

	assets, assetTotal, assetPrior := b.section(Asset, current, prior, false)
	liabilities, liabilityTotal, liabilityPrior := b.section(Liability, current, prior, true)
	equity, equityTotal, equityPrior := b.section(Equity, current, prior, true)
	unclassified, unclassifiedTotal, unclassifiedPrior := b.section(Unclassified, current, prior, false)

	result := b.result(upTo(span))
	priorResult := b.result(upTo(span.Previous()))

	statement.Rows = append(statement.Rows, assets...)
	statement.Rows = append(statement.Rows, subtotal("Total assets", assetTotal, assetPrior))
	if len(unclassified) > 0 {
		statement.Rows = append(statement.Rows, blank())
		statement.Rows = append(statement.Rows, unclassified...)
		statement.Rows = append(statement.Rows,
			subtotal("Total unclassified", unclassifiedTotal, unclassifiedPrior))
	}
	statement.Rows = append(statement.Rows, blank())
	statement.Rows = append(statement.Rows, liabilities...)
	statement.Rows = append(statement.Rows, subtotal("Total liabilities", liabilityTotal, liabilityPrior), blank())
	statement.Rows = append(statement.Rows, equity...)
	statement.Rows = append(statement.Rows, StatementRow{
		Kind:    DetailRow,
		Label:   "Result for the period",
		Current: result,
		Prior:   priorResult,
	})

	equityWithResult := equityTotal.AddAmounts(result)
	equityPriorWithResult := equityPrior.AddAmounts(priorResult)
	statement.Rows = append(statement.Rows,
		subtotal("Total equity", equityWithResult, equityPriorWithResult), blank())

	top := assetTotal.AddAmounts(unclassifiedTotal)
	bottom := liabilityTotal.AddAmounts(equityWithResult)
	bottomPrior := liabilityPrior.AddAmounts(equityPriorWithResult)
	statement.Rows = append(statement.Rows,
		StatementRow{Kind: TotalRow, Label: "Total liabilities and equity", Current: bottom, Prior: bottomPrior})

	statement.Balanced = top.AddAmounts(bottom.Negate()).IsZero()
	return statement
}

// IncomeStatement is what was earned and spent within the span.
//
// Entries written by a year-end close are left out: they exist to empty the
// income and expense accounts into equity, and counting them would flatten
// the very result they were computed from.
func (b *Book) IncomeStatement(span Span) Statement {
	current := b.Balances(span.Range(), false)
	prior := b.Balances(span.Previous().Range(), false)

	statement := Statement{
		Title:      "Income statement",
		Span:       span,
		Prior:      span.Previous(),
		Currencies: currenciesOf(current, prior),
	}

	income, incomeTotal, incomePrior := b.section(Income, current, prior, true)
	expenses, expenseTotal, expensePrior := b.section(Expense, current, prior, false)

	statement.Rows = append(statement.Rows, heading("Income"))
	statement.Rows = append(statement.Rows, income...)
	statement.Rows = append(statement.Rows, subtotal("Total income", incomeTotal, incomePrior), blank())
	statement.Rows = append(statement.Rows, heading("Expenses"))
	statement.Rows = append(statement.Rows, expenses...)
	statement.Rows = append(statement.Rows, subtotal("Total expenses", expenseTotal, expensePrior), blank())

	statement.Rows = append(statement.Rows, StatementRow{
		Kind:    TotalRow,
		Label:   "Result for the period",
		Current: incomeTotal.AddAmounts(expenseTotal.Negate()),
		Prior:   incomePrior.AddAmounts(expensePrior.Negate()),
	})
	statement.Balanced = true
	return statement
}

// result is what the book earned less what it spent, which the balance sheet
// carries into equity until a close moves it there for good.
//
// Closing entries are counted here, unlike on the income statement: they are
// what empties the income and expense accounts into equity, so once they are
// written this comes to nothing and the sheet stops showing a result twice.
func (b *Book) result(within DateRange) Amounts {
	balances := b.Balances(within, true)
	income := b.totalOf(balances, Income).Negate()
	expenses := b.totalOf(balances, Expense)
	return income.AddAmounts(expenses.Negate())
}

// section is the rows for one type of account, and the type's total.
//
// negate turns a balance that is held as a credit into the positive figure a
// reader expects: income, liabilities and equity are all written negative in
// a journal and read positive on a statement.
func (b *Book) section(
	t AccountType, current, prior map[string]Amounts, negate bool,
) (rows []StatementRow, total, totalPrior Amounts) {
	total, totalPrior = Amounts{}, Amounts{}
	for _, account := range b.accountsOfType(current, t) {
		amounts, priorAmounts := current[account], prior[account]
		if negate {
			amounts, priorAmounts = amounts.Negate(), priorAmounts.Negate()
		}
		total = total.AddAmounts(amounts)
		totalPrior = totalPrior.AddAmounts(priorAmounts)
		rows = append(rows, StatementRow{
			Kind:    DetailRow,
			Label:   account,
			Account: account,
			Current: amounts,
			Prior:   priorAmounts,
		})
	}
	return rows, total, totalPrior
}

func heading(label string) StatementRow {
	return StatementRow{Kind: HeadingRow, Label: label}
}

func subtotal(label string, current, prior Amounts) StatementRow {
	return StatementRow{Kind: SubtotalRow, Label: label, Current: current, Prior: prior}
}

func blank() StatementRow { return StatementRow{Kind: BlankRow} }
