package ledger

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

func TestImportCSVDates(t *testing.T) {
	cases := []struct {
		name       string
		csv        string
		dateFormat string
		wantDates  []string
		wantErr    string
	}{
		{
			// The regression: with no format given this used to fall back to
			// US month/day/year, fail to parse, and date every transaction
			// 0001-01-01 while reporting success.
			name: "ISO dates are detected, not zeroed",
			csv: "Date,Description,Amount\n" +
				"2026-03-31,Acme Corp,100.00\n" +
				"2026-04-01,Globex,-25.50\n",
			wantDates: []string{"2026-03-31", "2026-04-01"},
		},
		{
			name: "explicit format is honoured",
			csv: "Date,Description,Amount\n" +
				"31.03.2026,Acme Corp,100.00\n",
			dateFormat: "02.01.2006",
			wantDates:  []string{"2026-03-31"},
		},
		{
			name: "explicit format that does not match the data errors",
			csv: "Date,Description,Amount\n" +
				"2026-03-31,Acme Corp,100.00\n",
			dateFormat: "01/02/2006",
			wantErr:    "row 2: parsing date",
		},
		{
			name: "unparseable amount errors instead of importing zero",
			csv: "Date,Description,Amount\n" +
				"2026-03-31,Acme Corp,1 234 00\n",
			wantErr: "row 2: parsing amount",
		},
		{
			// The shape the CSV accounts here actually use (Wise, Capital One).
			name: "US month-first",
			csv: "Date,Description,Amount\n" +
				"05/03/2026,Acme Corp,100.00\n" +
				"05/15/2026,Globex,-25.50\n",
			wantDates: []string{"2026-05-03", "2026-05-15"},
		},
		{
			name: "ISO without leading zeros",
			csv: "Date,Description,Amount\n" +
				"2026-3-5,Acme Corp,100.00\n",
			wantDates: []string{"2026-03-05"},
		},
		{
			name: "ISO with a time of day",
			csv: "Date,Description,Amount\n" +
				"2026-03-31 14:05:00,Acme Corp,100.00\n",
			wantDates: []string{"2026-03-31"},
		},
		{
			name: "textual month",
			csv: "Date,Description,Amount\n" +
				"31-Mar-2026,Acme Corp,100.00\n",
			wantDates: []string{"2026-03-31"},
		},
		{
			// dateparse reads an ambiguous separator month-first, and reads
			// every row the same way — it never takes one row each way, which
			// is the failure that would corrupt a column undetectably.
			name: "an ambiguous column is read month-first throughout",
			csv: "Date,Description,Amount\n" +
				"03/05/2026,Acme Corp,100.00\n" +
				"04/06/2026,Globex,-25.50\n",
			wantDates: []string{"2026-03-05", "2026-04-06"},
		},
		{
			// Where month-first is impossible the import fails rather than
			// guessing; the day-first reading has to be asked for.
			name: "day-first past the 12th fails rather than being guessed",
			csv: "Date,Description,Amount\n" +
				"31/03/2026,Acme Corp,100.00\n",
			wantErr: "row 2: parsing date",
		},
		{
			name: "...and an explicit format reads it",
			csv: "Date,Description,Amount\n" +
				"31/03/2026,Acme Corp,100.00\n",
			dateFormat: "02/01/2006",
			wantDates:  []string{"2026-03-31"},
		},
		{
			// Dotted day-first is the same story — and such statements reach
			// this pipeline as CAMT anyway, whose dates are ISO 8601 by spec.
			name: "dotted day-first fails without a format",
			csv: "Date,Description,Amount\n" +
				"31.03.2026,Acme Corp,100.00\n",
			wantErr: "row 2: parsing date",
		},
		{
			name: "surrounding whitespace is tolerated",
			csv: "Date,Description,Amount\n" +
				" 2026-03-31 ,Acme Corp,100.00\n",
			wantDates: []string{"2026-03-31"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "statement.csv")
			if err := os.WriteFile(path, []byte(tc.csv), 0644); err != nil {
				t.Fatalf("WriteFile() error = %v", err)
			}

			imp := &Importer{
				ImportFilename:   path,
				AccountSubstring: "assets:bank",
				MatchingAccount:  "assets:bank",
				DecScale:         decimal.NewFromInt(1),
				FieldDelimiter:   ",",
				CsvDateFormat:    tc.dateFormat,
				AllowMatching:    true,
			}

			txs, err := imp.Import()

			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("Import() succeeded with %d transactions, want error containing %q", len(txs), tc.wantErr)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Errorf("error = %q, want it to contain %q", err, tc.wantErr)
				}
				return
			}

			if err != nil {
				t.Fatalf("Import() error = %v", err)
			}
			if len(txs) != len(tc.wantDates) {
				t.Fatalf("Import() returned %d transactions, want %d", len(txs), len(tc.wantDates))
			}
			for i, want := range tc.wantDates {
				if got := txs[i].Date.Format("2006-01-02"); got != want {
					t.Errorf("transaction %d date = %s, want %s", i, got, want)
				}
			}
		})
	}
}
