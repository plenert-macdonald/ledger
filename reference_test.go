package ledger

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/shopspring/decimal"
)

const qfxTwoEntries = `<?xml version="1.0" ?>
<?OFX OFXHEADER="200" VERSION="202" SECURITY="NONE"?>
<OFX>
	<BANKMSGSRSV1>
		<STMTTRNRS>
			<STMTRS>
				<CURDEF>USD</CURDEF>
				<BANKTRANLIST>
					<STMTTRN>
						<TRNTYPE>DEBIT</TRNTYPE>
						<DTPOSTED>20240105000000.000</DTPOSTED>
						<TRNAMT>-52.00</TRNAMT>
						<FITID>2024010500001</FITID>
						<MEMO>Card transaction</MEMO>
					</STMTTRN>
					<STMTTRN>
						<TRNTYPE>CREDIT</TRNTYPE>
						<DTPOSTED>20240106000000.000</DTPOSTED>
						<TRNAMT>1000.00</TRNAMT>
						<FITID>2024010600002</FITID>
						<MEMO>Payment received</MEMO>
					</STMTTRN>
				</BANKTRANLIST>
			</STMTRS>
		</STMTTRNRS>
	</BANKMSGSRSV1>
</OFX>`

// TestImportReference checks the statement's own identifier for an entry
// reaches the caller as a field.
//
// It is the only dependable way to tell an entry that has already been
// imported from a genuine second payment of the same amount to the same payee
// on the same day. Leaving it buried in a free-text comment alongside memo
// text means an importer cannot tell the two apart, so it either re-imports
// duplicates or drops real payments.
func TestImportReference(t *testing.T) {
	tests := []struct {
		name     string
		filename string
		data     string
		want     []string
	}{
		{
			name:     "qfx FITID",
			filename: "statement.qfx",
			data:     qfxTwoEntries,
			want:     []string{"2024010500001", "2024010600002"},
		},
		{
			name:     "camt proprietary code",
			filename: "statement.xml",
			data:     camtWithBalances,
			want:     []string{"CARD-1", "TRANSFER-1"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), tc.filename)
			if err := os.WriteFile(path, []byte(tc.data), 0o600); err != nil {
				t.Fatalf("writing statement: %v", err)
			}

			imp := &Importer{
				ImportFilename:   path,
				AccountSubstring: "assets:bank",
				DecScale:         decimal.NewFromInt(1),
			}
			transactions, err := imp.Import()
			if err != nil {
				t.Fatalf("import: %v", err)
			}
			if len(transactions) != len(tc.want) {
				t.Fatalf("got %d transactions, want %d", len(transactions), len(tc.want))
			}
			for i, want := range tc.want {
				if got := transactions[i].Reference; got != want {
					t.Errorf("transaction %d reference = %q, want %q", i, got, want)
				}
			}
		})
	}
}
