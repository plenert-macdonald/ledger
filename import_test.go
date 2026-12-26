package ledger

import (
	"testing"
)

func Test_findMatchingAccount(t *testing.T) {
	tests := []struct {
		name string // description of this test case
		// Named input parameters for target function.
		trainingLedger   []*Transaction
		accountSubstring string
		want             string
		wantErr          bool
	}{
		{
			"simple test",
			[]*Transaction{
				&Transaction{
					AccountChanges: []Account{
						{Name: "Equity:Fake"},
						{Name: "Liability:Real"},
					},
				},
			},
			"Fake",
			"Equity:Fake",
			false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			imp := &Importer{trainingLedger: tt.trainingLedger}
			got, gotErr := imp.findMatchingAccount(tt.accountSubstring)
			if gotErr != nil {
				if !tt.wantErr {
					t.Errorf("findMatchingAccount() failed: %v", gotErr)
				}
				return
			}
			if tt.wantErr {
				t.Fatal("findMatchingAccount() succeeded unexpectedly")
			}
			// TODO: update the condition below to compare got with tt.want.
			if got != tt.want {
				t.Errorf("findMatchingAccount() = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_detectCSVDateLayout(t *testing.T) {
	tests := []struct {
		name    string
		values  []string
		want    string
		wantErr bool
	}{
		{
			name:   "unambiguous ISO column",
			values: []string{"2026-01-15", "2026-02-20"},
			want:   "2006-01-02",
		},
		{
			name:   "a day-first row settles an otherwise ambiguous column",
			values: []string{"03/04/2026", "13/04/2026"},
			want:   "02/01/2006",
		},
		{
			name:   "a month-first row settles an otherwise ambiguous column",
			values: []string{"03/04/2026", "04/13/2026"},
			want:   "01/02/2006",
		},
		{
			name:   "an all-ambiguous column keeps dateparse's month-first reading",
			values: []string{"03/04/2026", "05/06/2026"},
			want:   "01/02/2006",
		},
		{
			name:   "blank rows are ignored",
			values: []string{"", "2026-01-15", ""},
			want:   "2006-01-02",
		},
		{
			name:    "a column no single layout reads is an error",
			values:  []string{"13/04/2026", "04/13/2026"},
			wantErr: true,
		},
		{
			name:    "an unrecognised date is an error",
			values:  []string{"2026-01-15", "not a date"},
			wantErr: true,
		},
		{
			name:    "an empty column is an error",
			values:  []string{"", ""},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, gotErr := detectCSVDateLayout(tt.values)
			if (gotErr != nil) != tt.wantErr {
				t.Fatalf("detectCSVDateLayout(%q) error = %v, wantErr %v", tt.values, gotErr, tt.wantErr)
			}
			if gotErr != nil {
				return
			}
			if got != tt.want {
				t.Errorf("detectCSVDateLayout(%q) = %q, want %q", tt.values, got, tt.want)
			}
		})
	}
}
