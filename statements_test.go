package ledger

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// reportBook is a small set of books whose statements are worked out by hand
// below, so the reports are checked against arithmetic rather than against
// themselves.
//
//	assets:bank      10000 + 5000 - 250 - 1200 = 13550 Dr
//	assets:receivable                          =  3000 Dr
//	liabilities:card                           =   150 Cr
//	equity:opening                             = 10000 Cr
//	income:consulting        5000 + 3000       =  8000 Cr
//	expenses:office           250 +  150       =   400 Dr
//	expenses:rent                              =  1200 Dr
//
//	Trial balance: 13550 + 3000 + 400 + 1200 = 18150 Dr
//	                 150 + 10000 + 8000      = 18150 Cr
//
//	Result          = 8000 - 1600 = 6400
//	Assets          = 16550
//	Liabilities     =   150
//	Equity + result = 10000 + 6400 = 16400
//	                    150 + 16400 = 16550  ✓
const reportBook = `account assets:bank
    ; type: Asset
account assets:receivable
    ; type: Asset
account liabilities:card
    ; type: Liability
account equity:opening
    ; type: Equity
account income:consulting
    ; type: Revenue
account expenses:office
    ; type: Expense
account expenses:rent
    ; type: Expense

2024-01-01 Owner's opening contribution
    assets:bank             10000.00
    equity:opening         -10000.00

2024-01-15 Client invoice paid
    assets:bank              5000.00
    income:consulting       -5000.00

2024-01-20 Office supplies
    expenses:office           250.00
    assets:bank              -250.00

2024-02-10 Rent for February
    expenses:rent            1200.00
    assets:bank             -1200.00

2024-02-20 Stationery on the card
    expenses:office           150.00
    liabilities:card         -150.00

2024-03-05 Consulting invoice, not yet paid
    assets:receivable        3000.00
    income:consulting       -3000.00
`

func testBook(t *testing.T, journal string) *Book {
	t.Helper()
	path := filepath.Join(t.TempDir(), "main.journal")
	if err := os.WriteFile(path, []byte(journal), 0o600); err != nil {
		t.Fatalf("writing the book: %v", err)
	}
	transactions, err := ParseLedgerFile(path)
	if err != nil {
		t.Fatalf("parsing: %v", err)
	}
	accounts, err := ParseAccountsFile(path)
	if err != nil {
		t.Fatalf("parsing accounts: %v", err)
	}
	return NewBook(transactions, accounts)
}

// rowOf returns a statement's row by its label.
func rowOf(t *testing.T, s Statement, label string) StatementRow {
	t.Helper()
	for _, row := range s.Rows {
		if row.Label == label {
			return row
		}
	}
	t.Fatalf("%s has no row labelled %q", s.Title, label)
	return StatementRow{}
}

func TestTrialBalance(t *testing.T) {
	s := testBook(t, reportBook).TrialBalance(FiscalYearOf(2024, time.January))

	tests := []struct {
		name          string
		account       string
		debit, credit string
	}{
		{"a bank account is a debit balance", "assets:bank", "13550", "0"},
		{"receivables", "assets:receivable", "3000", "0"},
		{"a card is a credit balance", "liabilities:card", "0", "150"},
		{"contributed capital", "equity:opening", "0", "10000"},
		{"income", "income:consulting", "0", "8000"},
		{"an expense", "expenses:office", "400", "0"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			row := rowOf(t, s, tc.account)
			if got := row.Debit.In("").String(); got != tc.debit {
				t.Errorf("%s debit = %s, want %s", tc.account, got, tc.debit)
			}
			if got := row.Credit.In("").String(); got != tc.credit {
				t.Errorf("%s credit = %s, want %s", tc.account, got, tc.credit)
			}
		})
	}

	t.Run("the totals agree", func(t *testing.T) {
		total := rowOf(t, s, "Total")
		if got := total.Debit.In("").String(); got != "18150" {
			t.Errorf("total debits = %s, want 18150", got)
		}
		if got := total.Credit.In("").String(); got != "18150" {
			t.Errorf("total credits = %s, want 18150", got)
		}
		if !s.Balanced {
			t.Error("the trial balance does not balance")
		}
	})
}

func TestBalanceSheet(t *testing.T) {
	s := testBook(t, reportBook).BalanceSheet(FiscalYearOf(2024, time.January))

	tests := []struct{ name, row, want string }{
		{"total assets", "Total assets", "16550"},
		{"total liabilities", "Total liabilities", "150"},
		{"equity carries the unclosed result", "Total equity", "16400"},
		{"the result is shown", "Result for the period", "6400"},
		{"the two sides agree", "Total liabilities and equity", "16550"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := rowOf(t, s, tc.row).Current.In("").String(); got != tc.want {
				t.Errorf("%s = %s, want %s", tc.row, got, tc.want)
			}
		})
	}
	if !s.Balanced {
		t.Error("the balance sheet does not balance")
	}
	if got := rowOf(t, s, "liabilities:card").Current.In("").String(); got != "150" {
		t.Errorf("a liability reads %s, want 150: it is shown with its natural sign", got)
	}
}

func TestIncomeStatement(t *testing.T) {
	s := testBook(t, reportBook).IncomeStatement(FiscalYearOf(2024, time.January))

	tests := []struct{ name, row, want string }{
		{"income reads positive", "Total income", "8000"},
		{"expenses read positive", "Total expenses", "1600"},
		{"the result", "Result for the period", "6400"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := rowOf(t, s, tc.row).Current.In("").String(); got != tc.want {
				t.Errorf("%s = %s, want %s", tc.row, got, tc.want)
			}
		})
	}
}

// TestPriorColumn checks every statement carries the span before it, which is
// the comparison a reader actually uses.
func TestPriorColumn(t *testing.T) {
	s := testBook(t, reportBook).IncomeStatement(MonthOf(2024, time.February))

	if got := rowOf(t, s, "Total expenses").Current.In("").String(); got != "1350" {
		t.Errorf("February expenses = %s, want 1350 (1200 rent + 150 stationery)", got)
	}
	if got := rowOf(t, s, "Total expenses").Prior.In("").String(); got != "250" {
		t.Errorf("January expenses in the prior column = %s, want 250", got)
	}
	if s.Prior.Label() != "2024-01" {
		t.Errorf("the prior span is %q, want 2024-01", s.Prior.Label())
	}
}

// TestClosingEntriesLeaveTheIncomeStatementAlone checks a year-end close does
// not flatten the statement it was computed from.
func TestClosingEntriesLeaveTheIncomeStatementAlone(t *testing.T) {
	closed := reportBook + `
2024-12-31 Closing entries  ; closing: FY2024
    income:consulting        8000.00
    expenses:office          -400.00
    expenses:rent           -1200.00
    equity:opening          -6400.00
`
	book := testBook(t, closed)

	income := book.IncomeStatement(FiscalYearOf(2024, time.January))
	if got := rowOf(t, income, "Total income").Current.In("").String(); got != "8000" {
		t.Errorf("income after the close = %s, want 8000: closing entries must be left out", got)
	}

	// The balance sheet keeps them, so the result sits in equity rather than
	// being counted twice.
	sheet := book.BalanceSheet(FiscalYearOf(2024, time.January))
	if got := rowOf(t, sheet, "Total equity").Current.In("").String(); got != "16400" {
		t.Errorf("equity after the close = %s, want 16400", got)
	}
	if got := rowOf(t, sheet, "Result for the period").Current.In("").String(); got != "0" {
		t.Errorf("unclosed result after the close = %s, want 0", got)
	}
	if !sheet.Balanced {
		t.Error("the balance sheet does not balance after a year close")
	}
}
