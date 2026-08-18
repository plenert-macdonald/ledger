package ledger

import (
	"encoding/csv"
	"errors"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/araddon/dateparse"
	"github.com/howeyc/ledger/internal/import/camt"
	"github.com/howeyc/ledger/internal/import/iif"
	"github.com/howeyc/ledger/internal/import/qfx"
	"github.com/howeyc/ledger/internal/import/qif"
	"github.com/jbrukh/bayesian"
	"github.com/shopspring/decimal"
)

var (
	ErrNoMatchingAccount = errors.New("Unable to find matching account.")
)

type Importer struct {
	// Public members
	ImportFilename         string
	TrainingLedgerFilePath string
	DecScale               decimal.Decimal
	AccountSubstring       string
	MatchingAccount        string
	OverrideCurrency       string
	FieldDelimiter         string
	CsvDateFormat          string
	AllowMatching          bool
	NegateAmount           bool

	// Private members
	ledger         []*Transaction
	trainingLedger []*Transaction
	reader         *os.File
	classifier     *bayesian.Classifier
}

// Import reads the statement at ImportFilename and returns the imported
// transactions. It returns a non-nil error if the file cannot be opened, the
// optional training ledger cannot be parsed, or the statement fails to parse —
// callers must check it rather than treating an empty result as success.
func (imp *Importer) Import() ([]*Transaction, error) {
	fileReader, err := os.Open(imp.ImportFilename)
	if err != nil {
		return nil, fmt.Errorf("opening statement %s: %w", imp.ImportFilename, err)
	}
	defer fileReader.Close()
	imp.reader = fileReader

	// If a ledger file path is provided, load it and train the classifier.
	// Otherwise, skip loading and prediction will fall back to "unknown:unknown".
	if imp.TrainingLedgerFilePath != "" {
		var parseError error
		imp.trainingLedger, parseError = ParseLedgerFile(imp.TrainingLedgerFilePath)
		if parseError != nil {
			return nil, fmt.Errorf("parsing training ledger %s: %w", imp.TrainingLedgerFilePath, parseError)
		}

		matchingAccount, err := imp.findMatchingAccount(imp.AccountSubstring)
		if err != nil {
			return nil, fmt.Errorf("finding matching account %q: %w", imp.AccountSubstring, err)
		}
		imp.MatchingAccount = matchingAccount

		imp.classifier = imp.trainClassifier(imp.trainingLedger, imp.MatchingAccount)
	} else {
		imp.MatchingAccount = imp.AccountSubstring
	}

	lower := strings.ToLower(imp.ImportFilename)
	switch {
	case strings.HasSuffix(lower, ".xml"):
		err = imp.importCamt()
	case strings.HasSuffix(lower, ".qfx") || strings.HasSuffix(lower, ".ofx"):
		err = imp.importQFX()
	case strings.HasSuffix(lower, ".qif"):
		err = imp.importQIF()
	case strings.HasSuffix(lower, ".iif"):
		err = imp.importIIF()
	default:
		err = imp.importCSV()
	}
	if err != nil {
		return nil, err
	}

	return imp.ledger, nil
}

func (imp *Importer) recordTransaction(trans *Transaction) {
	imp.ledger = append(imp.ledger, trans)
}

func (imp *Importer) trainClassifier(trainingLedger []*Transaction, matchingAccount string) *bayesian.Classifier {
	allAccounts := GetBalances(trainingLedger, []string{})
	uniqueAccounts := make(map[string]bool)
	for _, acc := range allAccounts {
		if ok, _ := uniqueAccounts[acc.Name]; !ok {
			uniqueAccounts[acc.Name] = true
		}
	}

	classes := []bayesian.Class{}
	for name := range uniqueAccounts {
		classes = append(classes, bayesian.Class(name))
	}

	classifier := bayesian.NewClassifier(classes...)
	for _, tran := range trainingLedger {
		payeeWords := strings.Fields(tran.Payee)
		// learn accounts names (except matchingAccount) for transactions where matchingAccount is present
		learnName := false
		for _, accChange := range tran.AccountChanges {
			if accChange.Name == matchingAccount {
				learnName = true
				break
			}
		}
		if learnName {
			for _, accChange := range tran.AccountChanges {
				if accChange.Name != matchingAccount {
					classifier.Learn(payeeWords, bayesian.Class(accChange.Name))
				}
			}
		}
	}

	return classifier
}

func (imp *Importer) predictAccount(inputPayeeWords []string) string {
	if imp.classifier == nil {
		return "unknown:unknown"
	}

	// Classify into expense account

	// Find the highest and second highest scores
	highScore1 := math.Inf(-1)
	highScore2 := math.Inf(-1)
	matchIdx := 0
	scores, _, _ := imp.classifier.LogScores(inputPayeeWords)
	for j, score := range scores {
		if score > highScore1 {
			highScore2 = highScore1
			highScore1 = score
			matchIdx = j
		}
	}
	// If the difference between the highest and second highest scores is greater than 10
	// then it indicates that highscore is a high confidence match
	if highScore1-highScore2 > 10 {
		return string(imp.classifier.Classes[matchIdx])
	} else {
		return "unknown:unknown"
	}
}

func (imp *Importer) findMatchingAccount(accountSubstring string) (string, error) {
	var matchingAccount string
	matchingAccounts := GetBalances(imp.trainingLedger, []string{accountSubstring})
	if len(matchingAccounts) < 1 {
		return "", ErrNoMatchingAccount
	}
	for _, m := range matchingAccounts {
		if strings.EqualFold(m.Name, accountSubstring) {
			matchingAccount = m.Name
			break
		}
	}
	if matchingAccount == "" {
		matchingAccount = matchingAccounts[len(matchingAccounts)-1].Name
	}

	return matchingAccount, nil
}

// parseCSVDate reads one statement date, honouring an explicit CsvDateFormat
// and otherwise letting dateparse recognise the layout — the same library
// ParseLedgerFile uses for transaction dates.
//
// dateparse reads an ambiguous separator (05/03/2026) month-first and errors
// outright where month-first is impossible (31/03/2026), so it is consistent
// down a column rather than reading one row each way. A statement it cannot
// read is a failed import, not a transaction dated 0001-01-01; the caller sets
// CsvDateFormat to say what it is.
func (imp *Importer) parseCSVDate(s string) (time.Time, error) {
	s = strings.TrimSpace(s)

	if imp.CsvDateFormat != "" {
		t, err := time.Parse(imp.CsvDateFormat, s)
		if err != nil {
			return time.Time{}, fmt.Errorf("parsing date %q with format %q: %w", s, imp.CsvDateFormat, err)
		}
		return t, nil
	}

	t, err := dateparse.ParseAny(s)
	if err != nil {
		return time.Time{}, fmt.Errorf("parsing date %q: %w (set an explicit date format if this is, say, day-first)", s, err)
	}
	return t, nil
}

func (imp *Importer) importCSV() error {
	csvReader := csv.NewReader(imp.reader)
	csvReader.Comma, _ = utf8.DecodeRuneInString(imp.FieldDelimiter)
	csvRecords, cerr := csvReader.ReadAll()
	if cerr != nil {
		return fmt.Errorf("parsing CSV: %w", cerr)
	}
	if len(csvRecords) == 0 {
		return fmt.Errorf("CSV file is empty")
	}

	// Find columns from header
	var dateColumn, payeeColumn, amountColumn, commentColumn int
	dateColumn, payeeColumn, amountColumn, commentColumn = -1, -1, -1, -1
	for fieldIndex, fieldName := range csvRecords[0] {
		fieldName = strings.ToLower(fieldName)
		if strings.Contains(fieldName, "date") {
			dateColumn = fieldIndex
		} else if strings.Contains(fieldName, "description") {
			payeeColumn = fieldIndex
		} else if strings.Contains(fieldName, "payee") {
			payeeColumn = fieldIndex
		} else if strings.Contains(fieldName, "amount") {
			amountColumn = fieldIndex
		} else if strings.Contains(fieldName, "expense") {
			amountColumn = fieldIndex
		} else if strings.Contains(fieldName, "note") {
			commentColumn = fieldIndex
		} else if strings.Contains(fieldName, "comment") {
			commentColumn = fieldIndex
		}
	}

	if dateColumn < 0 || payeeColumn < 0 || amountColumn < 0 {
		return fmt.Errorf("unable to find required date/payee/amount columns from CSV header %v", csvRecords[0])
	}

	expenseAccount := Account{Name: "unknown:unknown", Balance: decimal.Zero}
	csvAccount := Account{Name: imp.MatchingAccount, Balance: decimal.Zero}
	for rowIndex, record := range csvRecords[1:] {
		// Row numbers are 1-based and count the header, matching what a
		// spreadsheet shows the user.
		rowNumber := rowIndex + 2

		inputPayeeWords := strings.Fields(record[payeeColumn])
		csvDate, derr := imp.parseCSVDate(record[dateColumn])
		if derr != nil {
			return fmt.Errorf("row %d: %w", rowNumber, derr)
		}
		if imp.AllowMatching || !imp.existingTransaction(csvDate, record[payeeColumn]) {
			expenseAccount.Name = imp.predictAccount(inputPayeeWords)

			dec, aerr := decimal.NewFromString(record[amountColumn])
			if aerr != nil {
				return fmt.Errorf("row %d: parsing amount %q: %w", rowNumber, record[amountColumn], aerr)
			}
			expenseAccount.Balance = dec

			// Negate amount if required
			if imp.NegateAmount {
				expenseAccount.Balance = expenseAccount.Balance.Neg()
			}

			// Apply scale
			expenseAccount.Balance = expenseAccount.Balance.Mul(imp.DecScale)

			// Csv amount is the negative of the expense amount
			csvAccount.Balance = expenseAccount.Balance.Neg()

			trans := &Transaction{Date: csvDate, Payee: record[payeeColumn]}
			trans.AccountChanges = []Account{csvAccount, expenseAccount}

			if imp.OverrideCurrency != "" {
				for i := range trans.AccountChanges {
					trans.AccountChanges[i].Currency = imp.OverrideCurrency
				}
			}
			if commentColumn >= 0 && record[commentColumn] != "" {
				trans.Comments = []string{";" + record[commentColumn]}
			}
			imp.recordTransaction(trans)
		}
	}
	return nil
}

func parseCamtDate(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	return time.Parse("2006-01-02T15:04:05.999999-07:00", s)
}

func (imp *Importer) importCamt() error {
	stmt, err := camt.ParseCamt(imp.reader)
	if err != nil {
		return fmt.Errorf("parsing CAMT: %w", err)
	}

	// Sort entries chronologically so assertions reflect the real running balance.
	entries := make([]camt.Ntry, len(stmt.Ntry))
	copy(entries, stmt.Ntry)
	sort.SliceStable(entries, func(i, j int) bool {
		ti, erri := parseCamtDate(entries[i].BookgDt.DtTm)
		tj, errj := parseCamtDate(entries[j].BookgDt.DtTm)
		if erri != nil || errj != nil {
			return false
		}
		return ti.Before(tj)
	})

	// Resolve OPBD for running-balance assertions. If both OPBD and CLBD are
	// present we can stamp each entry with the absolute account balance after
	// that posting so that the reconcile UI can pre-confirm them automatically.
	var runningBalance *decimal.Decimal
	var closingBalance *decimal.Decimal
	if opening, ok := stmt.Balance("OPBD"); ok {
		if closing, ok := stmt.Balance("CLBD"); ok {
			openAmt, openErr := opening.SignedAmount()
			closeAmt, closeErr := closing.SignedAmount()
			if openErr == nil && closeErr == nil {
				scaled := openAmt.Mul(imp.DecScale)
				runningBalance = &scaled
				scaledClose := closeAmt.Mul(imp.DecScale)
				closingBalance = &scaledClose
			}
		}
	}

	expenseAccount := Account{Name: "unknown:unknown", Balance: decimal.Zero}
	camtAccount := Account{Name: imp.MatchingAccount, Balance: decimal.Zero}
	var transactions []*Transaction
	for _, entry := range entries {
		dateTime, err := parseCamtDate(entry.BookgDt.DtTm)
		if err != nil {
			fmt.Println("CAMT parse error:", err.Error())
		}

		amount, err := decimal.NewFromString(entry.Amt.Value)
		if err != nil {
			fmt.Println("CAMT parse error:", err.Error())
		}

		reference := entry.BkTxCd.Prtry.Cd
		payee := ""
		if entry.NtryDtls != nil && entry.NtryDtls.TxDtls.RltdPties.Cdtr != nil {
			payee = entry.NtryDtls.TxDtls.RltdPties.Cdtr.Pty.Nm
		} else {
			payee = entry.AddtlNtryInf
		}

		expenseAccount.Name = imp.predictAccount(strings.Fields(payee))
		expenseAccount.Balance = amount
		if entry.CdtDbtInd != "DBIT" {
			expenseAccount.Balance = expenseAccount.Balance.Neg()
		}
		expenseAccount.Balance = expenseAccount.Balance.Mul(imp.DecScale)
		camtAccount.Balance = expenseAccount.Balance.Neg()

		trans := &Transaction{Date: dateTime, Payee: payee}
		trans.AccountChanges = []Account{camtAccount, expenseAccount}
		if imp.OverrideCurrency != "" {
			for i := range trans.AccountChanges {
				trans.AccountChanges[i].Currency = imp.OverrideCurrency
			}
		} else if entry.Amt.Ccy != "" {
			for i := range trans.AccountChanges {
				trans.AccountChanges[i].Currency = entry.Amt.Ccy
			}
		}
		if reference != "" {
			trans.Comments = []string{";" + reference}
		}

		// Currency conversion: when the entry carries exchange details whose
		// original (pre-conversion) amount is in a different currency, record
		// the counter posting in that original currency and price it at the
		// booked amount with @@, so the cross-currency transaction balances
		// exactly (the booked amount is the authoritative converted value).
		if _, ok := entry.Exchange(); ok && imp.OverrideCurrency == "" {
			if orig, ok := entry.OriginalAmount(); ok && orig.Ccy != "" && orig.Ccy != entry.Amt.Ccy {
				if origAmt, err := decimal.NewFromString(orig.Value); err == nil {
					counter := &trans.AccountChanges[1]
					origMag := origAmt.Mul(imp.DecScale).Abs()
					// The counter posting takes the opposite sign of the bank.
					if trans.AccountChanges[0].Balance.IsNegative() {
						counter.Balance = origMag
					} else {
						counter.Balance = origMag.Neg()
					}
					counter.Currency = orig.Ccy
					bookedTotal := trans.AccountChanges[0].Balance.Abs()
					counter.Converted = &bookedTotal
					counter.ConvertedCurrency = entry.Amt.Ccy
				}
			}
		}

		// Advance running balance and stamp this posting's assertion.
		if runningBalance != nil {
			next := runningBalance.Add(camtAccount.Balance)
			runningBalance = &next
			trans.AccountChanges[0].BalanceAssert = runningBalance
		}

		transactions = append(transactions, trans)
	}

	// Verify the last entry's assertion matches the closing balance reported
	// by the bank. A mismatch means entries are missing or failed to parse.
	if closingBalance != nil && len(transactions) > 0 {
		last := transactions[len(transactions)-1]
		if last.AccountChanges[0].BalanceAssert != nil &&
			!last.AccountChanges[0].BalanceAssert.Equal(*closingBalance) {
			fmt.Printf("CAMT warning: computed closing balance %s does not match statement CLBD %s — some entries may be missing\n",
				last.AccountChanges[0].BalanceAssert, closingBalance)
		}
	}

	for _, trans := range transactions {
		imp.recordTransaction(trans)
	}
	return nil
}

func (imp *Importer) importQIF() error {
	entries, err := qif.ParseQIF(imp.reader)
	if err != nil {
		return fmt.Errorf("parsing QIF: %w", err)
	}

	expenseAccount := Account{Name: "unknown:unknown", Balance: decimal.Zero}
	qifAccount := Account{Name: imp.MatchingAccount, Balance: decimal.Zero}
	for _, entry := range entries {
		// Parse date (QIF dates are often locale-specific; assume mm/dd/yyyy here)
		dateTime, err := time.Parse("01/02/2006", entry.Date)
		if err != nil {
			// Try an alternate common QIF date format (dd/mm/yyyy)
			dateTime, err = time.Parse("02/01/2006", entry.Date)
			if err != nil {
				fmt.Println("QIF date parse error:", err.Error())
				continue
			}
		}

		// Parse amount
		amount, err := decimal.NewFromString(entry.Amount)
		if err != nil {
			fmt.Println("QIF amount parse error:", err.Error())
			continue
		}

		payee := entry.Payee
		inputPayeeWords := strings.Fields(payee)

		expenseAccount.Name = imp.predictAccount(inputPayeeWords)
		expenseAccount.Balance = amount

		// Apply scale
		expenseAccount.Balance = expenseAccount.Balance.Mul(imp.DecScale)

		// Account side is the opposite of expense
		qifAccount.Balance = expenseAccount.Balance.Neg()

		trans := &Transaction{Date: dateTime, Payee: payee}
		trans.AccountChanges = []Account{qifAccount, expenseAccount}
		if imp.OverrideCurrency != "" {
			for i := range trans.AccountChanges {
				trans.AccountChanges[i].Currency = imp.OverrideCurrency
			}
		}
		if len(entry.RawLines) > 0 {
			// Join all raw lines except header/type line
			comment := strings.Join(entry.RawLines, " ")
			trans.Comments = []string{";" + comment}
		}
		imp.recordTransaction(trans)
	}
	return nil
}

func (imp *Importer) importIIF() error {
	f, err := iif.NewDecoder(imp.reader).Decode()
	if err != nil {
		return fmt.Errorf("decoding IIF: %w", err)
	}

	tx := []iif.Transaction{}
	for _, b := range f.Blocks {
		tr, err := iif.DeserializeTransactions(b)
		if err != nil {
			return fmt.Errorf("deserializing IIF transactions: %w", err)
		}
		tx = append(tx, tr...)
	}

	for _, itx := range tx {
		trans := &Transaction{
			Date:  itx.Tr.Date,
			Payee: itx.Tr.Class + " " + itx.Tr.Memo,
		}
		trans.AccountChanges = []Account{
			{
				Name:    itx.Tr.Account,
				Balance: itx.Tr.Amount,
			},
		}

		for _, split := range itx.Splits {
			trans.AccountChanges = append(
				trans.AccountChanges,
				Account{
					Name:    split.Account,
					Balance: split.Amount,
				},
			)
		}

		if imp.OverrideCurrency != "" {
			for i := range trans.AccountChanges {
				trans.AccountChanges[i].Currency = imp.OverrideCurrency
			}
		}
		imp.recordTransaction(trans)
	}
	return nil
}

func (imp *Importer) importQFX() error {
	entries, err := qfx.ParseQFX(imp.reader)
	if err != nil {
		return fmt.Errorf("parsing QFX: %w", err)
	}

	expenseAccount := Account{Name: "unknown:unknown", Balance: decimal.Zero}
	qfxAccount := Account{Name: imp.MatchingAccount, Balance: decimal.Zero}
	for _, entry := range entries {
		// QFX DTPOSTED is typically YYYYMMDDHHMMSS.XXX; we only care about the date.
		// Take the first 8 characters as YYYYMMDD.
		dateStr := entry.DtPosted
		if len(dateStr) >= 8 {
			dateStr = dateStr[:8]
		}
		dateTime, err := time.Parse("20060102", dateStr)
		if err != nil {
			fmt.Println("QFX date parse error:", err.Error())
			continue
		}

		// Parse amount
		amount, err := decimal.NewFromString(entry.TrnAmt)
		if err != nil {
			fmt.Println("QFX amount parse error:", err.Error())
			continue
		}

		payee := entry.Memo
		inputPayeeWords := strings.Fields(payee)

		expenseAccount.Name = imp.predictAccount(inputPayeeWords)
		expenseAccount.Balance = amount

		// Apply scale
		expenseAccount.Balance = expenseAccount.Balance.Mul(imp.DecScale)

		// Account side is the opposite of expense
		qfxAccount.Balance = expenseAccount.Balance.Neg()

		trans := &Transaction{Date: dateTime, Payee: payee}
		trans.AccountChanges = []Account{qfxAccount, expenseAccount}
		if imp.OverrideCurrency != "" {
			for i := range trans.AccountChanges {
				trans.AccountChanges[i].Currency = imp.OverrideCurrency
			}
		}
		if entry.FitID != "" {
			trans.Comments = []string{";" + entry.FitID}
		}
		imp.recordTransaction(trans)
	}
	return nil
}

func (imp *Importer) existingTransaction(transDate time.Time, payee string) bool {
	for _, trans := range imp.trainingLedger {
		if trans.Date.Equal(transDate) && strings.TrimSpace(trans.Payee) == strings.TrimSpace(payee) {
			return true
		}
	}
	return false
}
