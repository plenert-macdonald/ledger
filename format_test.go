package ledger

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/shopspring/decimal"
)

// TestImportFormatOverridesTheExtension covers a statement whose name does not
// say what it holds. The extension is a guess; when the caller knows the
// format, the guess must not win.
func TestImportFormatOverridesTheExtension(t *testing.T) {
	const qif = `!Type:Bank
D01/05/2024
T-61.40
PStirling Stationery
^
`
	tests := []struct {
		name     string
		filename string
		format   StatementFormat
		wantPaye string
	}{
		{
			name:     "a QIF statement named .qif needs no help",
			filename: "statement.qif",
			wantPaye: "Stirling Stationery",
		},
		{
			name:     "a QIF statement named .dat is read as QIF when asked",
			filename: "statement.dat",
			format:   FormatQIF,
			wantPaye: "Stirling Stationery",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), tc.filename)
			if err := os.WriteFile(path, []byte(qif), 0o600); err != nil {
				t.Fatalf("writing the statement: %v", err)
			}

			imp := &Importer{
				ImportFilename:   path,
				Format:           tc.format,
				AccountSubstring: "assets:bank:checking",
				DecScale:         decimal.NewFromInt(1),
				FieldDelimiter:   ",",
			}
			got, err := imp.Import()
			if err != nil {
				t.Fatalf("Import: %v", err)
			}
			if len(got) != 1 {
				t.Fatalf("got %d transactions, want 1", len(got))
			}
			if got[0].Payee != tc.wantPaye {
				t.Errorf("payee = %q, want %q", got[0].Payee, tc.wantPaye)
			}
		})
	}
}
