package ledger

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	transactionDateFormat = "2006/01/02"
	newLine               = "\n"
)

type Encoder struct {
	w            io.StringWriter
	columns      int
	space        string
	dateLayout   string
	sortPostings bool
}

func NewEncoder(w io.StringWriter, columns int, space string) *Encoder {
	return &Encoder{
		w:            w,
		columns:      columns,
		space:        space,
		dateLayout:   transactionDateFormat,
		sortPostings: false,
	}
}

// SetDateLayout sets the Go time layout transaction dates are written with.
// The default is "2006/01/02", as `ledger print` writes them; a journal kept
// in hledger style wants "2006-01-02".
func (e *Encoder) SetDateLayout(layout string) *Encoder {
	e.dateLayout = layout
	return e
}

// SetSortPostings controls whether postings are written in account-name order.
//
// The default is to write them in the order they were given, so that encoding
// a parsed transaction reproduces the journal's own order. Sorting is what
// `ledger print` historically did, and a caller that wants a normalised chart
// of accounts can ask for it.
func (e *Encoder) SetSortPostings(sort bool) *Encoder {
	e.sortPostings = sort
	return e
}

func (e *Encoder) Encode(v any) error {
	switch t := v.(type) {
	case []*Transaction:
		for _, trans := range t {
			if err := e.encodeTransaction(trans); err != nil {
				return err
			}
		}
		return nil
	case *Transaction:
		return e.encodeTransaction(t)
	}

	return fmt.Errorf("unsupported type: %T", v)
}

func (e *Encoder) encodeTransaction(trans *Transaction) error {
	spaceStr := e.space
	columns := e.columns
	w := e.w

	if len(spaceStr) < columns {
		spaceStr = strings.Repeat(" ", columns)
	}

	for _, c := range trans.Comments {
		w.WriteString(c)
		w.WriteString(newLine)
	}

	// Encoding must not reorder the caller's postings: a transaction that
	// changes identity merely by being displayed makes any byte-exact edit
	// built from the same value rewrite the wrong posting line.
	postings := trans.AccountChanges
	if e.sortPostings {
		postings = slices.Clone(postings)
		slices.SortFunc(postings, func(a, b Account) int {
			return strings.Compare(a.Name, b.Name)
		})
	}

	w.WriteString(trans.Date.Format(e.dateLayout))
	w.WriteString(spaceStr[:1])
	if mark := trans.Status.String(); mark != "" {
		w.WriteString(mark)
		w.WriteString(spaceStr[:1])
	}
	w.WriteString(trans.Payee)
	if len(trans.PayeeComment) > 0 {
		spaceCount := columns - 10 - utf8.RuneCountInString(trans.Payee)
		if spaceCount < 1 {
			spaceCount = 1
		}
		w.WriteString(spaceStr[:spaceCount])
		w.WriteString(trans.PayeeComment)
	}
	w.WriteString(newLine)
	for _, accChange := range postings {
		outBalanceString := accChange.Balance.StringFixedBank(2)
		if accChange.Currency != "" {
			outBalanceString = accChange.Currency + " " + outBalanceString
		}
		// Show converted amount (@@) or conversion factor (@) similar to hledger.
		// The @@ total price is always emitted as a positive magnitude with its
		// currency, e.g. "@@ CZK 300000.00".
		if accChange.Converted != nil {
			outBalanceString += " @@ "
			if accChange.ConvertedCurrency != "" {
				outBalanceString += accChange.ConvertedCurrency + " "
			}
			outBalanceString += accChange.Converted.Abs().StringFixedBank(2)
		} else if accChange.ConversionFactor != nil {
			outBalanceString += " @ "
			if accChange.ConversionFactorCurrency != "" {
				outBalanceString += accChange.ConversionFactorCurrency + " "
			}
			outBalanceString += accChange.ConversionFactor.String()
		}
		if accChange.BalanceAssert != nil {
			// The assertion carries the posting's currency: it is checked
			// against the running balance of one (account, currency) pair, so
			// writing the figure alone states the balance of an account in no
			// currency at all, and in an account holding two of them that
			// reads as the wrong one.
			outBalanceString += " = "
			if accChange.Currency != "" {
				outBalanceString += accChange.Currency + " "
			}
			outBalanceString += accChange.BalanceAssert.StringFixedBank(2)
		}
		// The posting's own mark sits in front of its name and takes up the
		// same column budget, or a marked posting's amount lands two columns
		// further right than an unmarked one.
		postingName := accChange.Name
		if mark := accChange.Status.String(); mark != "" {
			postingName = mark + " " + postingName
		}
		spaceCount := columns - 4 - utf8.RuneCountInString(postingName) - utf8.RuneCountInString(outBalanceString)
		// The parser requires at least two spaces (or a tab) between the account
		// name and the amount; never emit a single space, even when the name and
		// amount already overflow the column budget, or the output won't round-trip.
		if spaceCount < 2 {
			spaceCount = 2
		}
		w.WriteString(spaceStr[:4])
		w.WriteString(postingName)
		w.WriteString(spaceStr[:spaceCount])
		w.WriteString(outBalanceString)
		if len(accChange.Comment) > 0 {
			w.WriteString(spaceStr[:1])
			w.WriteString(accChange.Comment)
		}
		w.WriteString(newLine)
	}
	w.WriteString(newLine)

	return nil
}
