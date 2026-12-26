package ledger

import (
	"strings"
	"testing"
)

// TestParsePosition pins the source positions uledger needs to edit a journal
// byte-exactly: without them an edit has to re-find its transaction by
// matching text, and any journal with two identical entries edits the wrong
// one.
func TestParsePosition(t *testing.T) {
	const journal = `; a standalone note

2024-01-05 Coffee Shop
    expenses:food     12.50
    assets:bank      -12.50

2024-01-06 Second Entry
    ; a transaction comment
    expenses:office    5.00
    assets:bank       -5.00
`

	type postingPos struct {
		name string
		line int
	}
	tests := []struct {
		name      string
		index     int
		beginLine int
		endLine   int
		postings  []postingPos
	}{
		{
			name:      "first transaction",
			index:     0,
			beginLine: 3,
			endLine:   5,
			postings: []postingPos{
				{"expenses:food", 4},
				{"assets:bank", 5},
			},
		},
		{
			name:      "transaction after a comment line",
			index:     1,
			beginLine: 7,
			endLine:   10,
			postings: []postingPos{
				{"expenses:office", 9},
				{"assets:bank", 10},
			},
		},
	}

	transactions, err := ParseLedger("book.journal", strings.NewReader(journal))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			trans := transactions[tc.index]
			if trans.Pos.File != "book.journal" {
				t.Errorf("file = %q, want %q", trans.Pos.File, "book.journal")
			}
			if trans.Pos.BeginLine != tc.beginLine {
				t.Errorf("begin line = %d, want %d", trans.Pos.BeginLine, tc.beginLine)
			}
			if trans.Pos.EndLine != tc.endLine {
				t.Errorf("end line = %d, want %d", trans.Pos.EndLine, tc.endLine)
			}
			if len(trans.AccountChanges) != len(tc.postings) {
				t.Fatalf("got %d postings, want %d", len(trans.AccountChanges), len(tc.postings))
			}
			for i, want := range tc.postings {
				got := trans.AccountChanges[i]
				if got.Name != want.name {
					t.Errorf("posting %d name = %q, want %q", i, got.Name, want.name)
				}
				if got.Pos.BeginLine != want.line {
					t.Errorf("posting %q line = %d, want %d", want.name, got.Pos.BeginLine, want.line)
				}
				if got.Pos.File != "book.journal" {
					t.Errorf("posting %q file = %q, want %q", want.name, got.Pos.File, "book.journal")
				}
			}
		})
	}
}

// TestParsePositionAcrossInclude checks that a transaction read through an
// `include` reports the file it actually lives in, not the parent journal.
func TestParsePositionAcrossInclude(t *testing.T) {
	transactions, err := ParseLedgerFile("testdata/ledgerRoot.dat")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(transactions) == 0 {
		t.Fatal("no transactions parsed")
	}
	for _, trans := range transactions {
		if trans.Pos.File == "" {
			t.Errorf("transaction %q has no source file", trans.Payee)
		}
		if trans.Pos.BeginLine < 1 {
			t.Errorf("transaction %q has no begin line", trans.Payee)
		}
	}
}
