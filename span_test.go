package ledger

import (
	"testing"
	"time"
)

// TestParseSpan covers the spans a report can be asked for.
func TestParseSpan(t *testing.T) {
	tests := []struct {
		name        string
		text        string
		fiscalStart time.Month
		want        string
		from, to    string
		wantErr     string
	}{
		{name: "a month", text: "2024-02", want: "2024-02", from: "2024-02-01", to: "2024-02-29"},
		{name: "a quarter", text: "2024-Q2", want: "2024-Q2", from: "2024-04-01", to: "2024-06-30"},
		{
			name: "a calendar fiscal year", text: "FY2024", fiscalStart: time.January,
			want: "FY2024", from: "2024-01-01", to: "2024-12-31",
		},
		{
			name: "a fiscal year starting in April", text: "FY2024", fiscalStart: time.April,
			want: "FY2024", from: "2024-04-01", to: "2025-03-31",
		},
		{
			name: "a range", text: "2024-01-15..2024-02-10",
			want: "2024-01-15..2024-02-10", from: "2024-01-15", to: "2024-02-10",
		},
		{name: "a range that ends before it starts", text: "2024-03-01..2024-01-01", wantErr: "ends before"},
		{name: "not a span at all", text: "last tuesday", wantErr: "not a span"},
		{name: "a month that does not exist", text: "2024-13", wantErr: "there are twelve"},
		{name: "a quarter that does not exist", text: "2024-Q5", wantErr: "there are four"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			start := tc.fiscalStart
			if start == 0 {
				start = time.January
			}
			span, err := ParseSpan(tc.text, start)

			if tc.wantErr != "" {
				if err == nil || !contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %v, want one mentioning %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseSpan: %v", err)
			}
			if span.Label() != tc.want {
				t.Errorf("label = %q, want %q", span.Label(), tc.want)
			}
			if got := span.Range().From.Format(DateLayout); got != tc.from {
				t.Errorf("starts %s, want %s", got, tc.from)
			}
			if got := span.Range().To.Format(DateLayout); got != tc.to {
				t.Errorf("ends %s, want %s", got, tc.to)
			}
		})
	}
}

// TestSpanPrevious covers the comparison column: the span before this one.
func TestSpanPrevious(t *testing.T) {
	tests := []struct{ name, span, want string }{
		{"the month before", "2024-02", "2024-01"},
		{"the month before January", "2024-01", "2023-12"},
		{"the quarter before", "2024-Q2", "2024-Q1"},
		{"the quarter before the first", "2024-Q1", "2023-Q4"},
		{"the year before", "FY2024", "FY2023"},
		{"a range steps back by its own length", "2024-01-01..2024-01-10", "2023-12-22..2023-12-31"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			span, err := ParseSpan(tc.span, time.January)
			if err != nil {
				t.Fatalf("ParseSpan: %v", err)
			}
			if got := span.Previous().Label(); got != tc.want {
				t.Errorf("the span before %s is %s, want %s", tc.span, got, tc.want)
			}
		})
	}
}

// TestDateRangeContains checks the zero range holds every date, which is what
// a report of the whole book asks for.
func TestDateRangeContains(t *testing.T) {
	day := func(s string) time.Time {
		d, err := time.Parse(DateLayout, s)
		if err != nil {
			t.Fatalf("parsing %q: %v", s, err)
		}
		return d
	}

	tests := []struct {
		name   string
		within DateRange
		date   string
		want   bool
	}{
		{"the zero range holds everything", DateRange{}, "2024-06-01", true},
		{"inside", DateRange{From: day("2024-01-01"), To: day("2024-12-31")}, "2024-06-01", true},
		{"on the first day", DateRange{From: day("2024-01-01"), To: day("2024-12-31")}, "2024-01-01", true},
		{"on the last day", DateRange{From: day("2024-01-01"), To: day("2024-12-31")}, "2024-12-31", true},
		{"before", DateRange{From: day("2024-01-01")}, "2023-12-31", false},
		{"after", DateRange{To: day("2024-12-31")}, "2025-01-01", false},
		{"an open start", DateRange{To: day("2024-12-31")}, "1999-01-01", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.within.Contains(day(tc.date)); got != tc.want {
				t.Errorf("Contains(%s) = %v, want %v", tc.date, got, tc.want)
			}
		})
	}
}

func contains(haystack, needle string) bool {
	return len(haystack) >= len(needle) && (haystack == needle ||
		len(needle) == 0 || indexOf(haystack, needle) >= 0)
}

func indexOf(haystack, needle string) int {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return i
		}
	}
	return -1
}
