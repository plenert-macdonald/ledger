package ledger

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/samber/lo"
)

// DateLayout is how a date is written and read in a span label and a report.
const DateLayout = "2006-01-02"

const (
	rangeSeparator = ".."
	hoursPerDay    = 24
	quartersInYear = 4
	monthsInYear   = 12
)

// DateRange is a stretch of time, inclusive at both ends.
//
// The zero range holds every date, which is what a report of the whole book
// wants: an unset end is not the beginning of time.
type DateRange struct {
	From time.Time
	To   time.Time
}

// Contains reports whether a date falls in the range.
func (r DateRange) Contains(d time.Time) bool {
	if !r.From.IsZero() && d.Before(r.From) {
		return false
	}
	return r.To.IsZero() || !d.After(r.To)
}

// IsZero reports whether the range holds every date.
func (r DateRange) IsZero() bool { return r.From.IsZero() && r.To.IsZero() }

// TransactionsInRange are the transactions dated within a range, in the order
// they were given.
func TransactionsInRange(transactions []*Transaction, within DateRange) []*Transaction {
	return lo.Filter(transactions, func(t *Transaction, _ int) bool {
		return within.Contains(t.Date)
	})
}

// SpanKind is how a span was chosen, which decides what the span before it is
// and how it is named.
type SpanKind int

// The kinds of span a report can be asked for.
const (
	MonthSpan SpanKind = iota
	QuarterSpan
	FiscalYearSpan
	CustomSpan
)

// Span is a named stretch of time: a month, a quarter, a fiscal year, or a
// range someone typed.
//
// It is distinct from Period, which is a frequency — "Monthly" — used to cut
// a book into repeating sections. A Span is one named section.
type Span struct {
	kind SpanKind
	// year and index identify a month (1-12) or a quarter (1-4); for a
	// fiscal year, index is the month it starts in.
	year  int
	index int
	from  time.Time
	to    time.Time
}

func dayUTC(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// MonthOf is one calendar month.
func MonthOf(year int, month time.Month) Span {
	from := dayUTC(year, month, 1)
	return Span{kind: MonthSpan, year: year, index: int(month), from: from, to: from.AddDate(0, 1, -1)}
}

// QuarterOf is one calendar quarter, 1 to 4.
func QuarterOf(year, quarter int) Span {
	from := dayUTC(year, time.Month(quarter*3-2), 1)
	return Span{kind: QuarterSpan, year: year, index: quarter, from: from, to: from.AddDate(0, 3, -1)}
}

// FiscalYearOf is the fiscal year beginning in the given calendar year, named
// for the year it starts in. A startMonth of January is the calendar year.
func FiscalYearOf(year int, startMonth time.Month) Span {
	from := dayUTC(year, startMonth, 1)
	return Span{kind: FiscalYearSpan, year: year, index: int(startMonth), from: from, to: from.AddDate(1, 0, -1)}
}

// SpanBetween is a range someone chose, inclusive at both ends.
func SpanBetween(from, to time.Time) Span {
	return Span{kind: CustomSpan, from: from, to: to}
}

// Kind reports how the span was chosen.
func (s Span) Kind() SpanKind { return s.kind }

// Range is the span's inclusive date range.
func (s Span) Range() DateRange { return DateRange{From: s.from, To: s.to} }

// Contains reports whether a date falls in the span.
func (s Span) Contains(d time.Time) bool { return s.Range().Contains(d) }

// IsZero reports whether no span was chosen.
func (s Span) IsZero() bool { return s.from.IsZero() && s.to.IsZero() }

// Label names the span, in the form ParseSpan reads back.
func (s Span) Label() string {
	switch s.kind {
	case MonthSpan:
		return fmt.Sprintf("%04d-%02d", s.year, s.index)
	case QuarterSpan:
		return fmt.Sprintf("%04d-Q%d", s.year, s.index)
	case FiscalYearSpan:
		return fmt.Sprintf("FY%04d", s.year)
	case CustomSpan:
		return s.from.Format(DateLayout) + rangeSeparator + s.to.Format(DateLayout)
	}
	return ""
}

// Previous is the span immediately before this one, which is what a report's
// comparison column covers. A typed range steps back by its own length.
func (s Span) Previous() Span {
	switch s.kind {
	case MonthSpan:
		before := s.from.AddDate(0, -1, 0)
		return MonthOf(before.Year(), before.Month())
	case QuarterSpan:
		if s.index == 1 {
			return QuarterOf(s.year-1, quartersInYear)
		}
		return QuarterOf(s.year, s.index-1)
	case FiscalYearSpan:
		return FiscalYearOf(s.year-1, time.Month(s.index))
	case CustomSpan:
		days := int(s.to.Sub(s.from).Hours()/hoursPerDay) + 1
		return SpanBetween(s.from.AddDate(0, 0, -days), s.to.AddDate(0, 0, -days))
	}
	return Span{}
}

// ParseSpan reads a span: "2024-01", "2024-Q1", "FY2024", or a range written
// "2024-01-15..2024-02-10".
//
// fiscalStart is the month a fiscal year begins in, which is January for a
// book that keeps to the calendar.
func ParseSpan(text string, fiscalStart time.Month) (Span, error) {
	text = strings.TrimSpace(text)
	if from, to, isRange := strings.Cut(text, rangeSeparator); isRange {
		return parseSpanRange(from, to)
	}
	if year, isFiscal := strings.CutPrefix(strings.ToUpper(text), "FY"); isFiscal {
		n, err := strconv.Atoi(year)
		if err != nil {
			return Span{}, fmt.Errorf("reading fiscal year %q: %w", text, err)
		}
		return FiscalYearOf(n, fiscalStart), nil
	}
	return parseMonthOrQuarter(text)
}

func parseSpanRange(fromText, toText string) (Span, error) {
	from, err := time.Parse(DateLayout, strings.TrimSpace(fromText))
	if err != nil {
		return Span{}, fmt.Errorf("reading the start of the range: %w", err)
	}
	to, err := time.Parse(DateLayout, strings.TrimSpace(toText))
	if err != nil {
		return Span{}, fmt.Errorf("reading the end of the range: %w", err)
	}
	if to.Before(from) {
		return Span{}, fmt.Errorf("the range %s..%s ends before it starts",
			from.Format(DateLayout), to.Format(DateLayout))
	}
	return SpanBetween(from, to), nil
}

func parseMonthOrQuarter(text string) (Span, error) {
	yearText, rest, found := strings.Cut(text, "-")
	if !found {
		return Span{}, fmt.Errorf("%q is not a span: expected 2024-01, 2024-Q1, FY2024 or a range", text)
	}
	year, err := strconv.Atoi(yearText)
	if err != nil {
		return Span{}, fmt.Errorf("reading the year of %q: %w", text, err)
	}
	if quarter, isQuarter := strings.CutPrefix(strings.ToUpper(rest), "Q"); isQuarter {
		n, convErr := strconv.Atoi(quarter)
		if convErr != nil {
			return Span{}, fmt.Errorf("reading the quarter of %q: %w", text, convErr)
		}
		if n < 1 || n > quartersInYear {
			return Span{}, fmt.Errorf("%q names quarter %d; there are four", text, n)
		}
		return QuarterOf(year, n), nil
	}
	month, err := strconv.Atoi(rest)
	if err != nil {
		return Span{}, fmt.Errorf("reading the month of %q: %w", text, err)
	}
	if month < 1 || month > monthsInYear {
		return Span{}, fmt.Errorf("%q names month %d; there are twelve", text, month)
	}
	return MonthOf(year, time.Month(month)), nil
}
