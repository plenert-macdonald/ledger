package ledger

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/araddon/dateparse"
	"github.com/expr-lang/expr"
	"github.com/samber/lo"
	"github.com/shopspring/decimal"
)

// ParseLedgerFile parses a ledger file and returns a list of Transactions.
func ParseLedgerFile(filename string) (generalLedger []*Transaction, err error) {
	ifile, ierr := os.Open(filename)
	if ierr != nil {
		return nil, ierr
	}
	defer ifile.Close()
	return ParseLedger(filename, ifile)
}

// AccountDecl is an `account` directive together with the comment lines
// indented beneath it.
//
// The comments are the account's metadata — hledger and this library treat a
// directive's indented sub-lines as belonging to it — and they are returned
// verbatim, leading `;` included, so a caller can give them whatever meaning it
// likes without this package having to know one.
type AccountDecl struct {
	Name     string
	Comments []string
}

// ParseAccountsFile returns the account declarations of a ledger file.
func ParseAccountsFile(filename string) ([]AccountDecl, error) {
	ifile, ierr := os.Open(filename)
	if ierr != nil {
		return nil, ierr
	}
	defer ifile.Close()
	return ParseAccounts(filename, ifile)
}

// ParseAccounts returns the account declarations of a ledger, following
// `include` directives the same way transaction parsing does.
func ParseAccounts(name string, ledgerReader io.Reader) ([]AccountDecl, error) {
	_, decls, err := parseBlocks(name, ledgerReader)
	if err != nil {
		return nil, err
	}
	return decls, nil
}

// ParseLedger parses a ledger file and returns a list of Transactions.
func ParseLedger(name string, ledgerReader io.Reader) (generalLedger []*Transaction, err error) {
	blocks, _, err := parseBlocks(name, ledgerReader)
	if err != nil {
		return nil, err
	}

	transactions, err := lo.MapErr(blocks, func(b block, _ int) (*Transaction, error) {
		trans, transErr := b.parseTransaction()
		if transErr != nil {
			return nil, fmt.Errorf("%s:%d: unable to parse transaction: %w", b.filename, b.lineNum, transErr)
		}
		return trans, nil
	})
	if err != nil {
		return nil, err
	}

	return transactions, nil
}

// SkipBalanceAssertions, when true, disables balance-assertion validation
// process-wide: CheckBalanceAssertions becomes a no-op and returns nil
// regardless of the transactions passed. Balance assertions are still parsed,
// preserved, and re-encoded — only the validation is turned off. Callers that
// combine fragments whose assertions cannot form a single valid running
// sequence (e.g. interleaved per-account statements) can set this to skip the
// check entirely.
var SkipBalanceAssertions bool

// CheckBalanceAssertions validates any balance assertions embedded in
// transactions. It walks the slice in order, maintains a running balance per
// (account, currency) pair, and returns ErrBalanceAssertionFailed if any
// posting's BalanceAssert does not match the computed running balance. When
// SkipBalanceAssertions is set it returns nil without checking anything.
//
// This is intentionally separate from ParseLedger so callers that work with
// individual statement fragments (whose absolute assertions require prior-
// period context) can defer validation to after all fragments are combined.
func CheckBalanceAssertions(transactions []*Transaction) error {
	if SkipBalanceAssertions {
		return nil
	}

	type acctKey struct{ name, currency string }
	running := make(map[acctKey]decimal.Decimal)

	for _, trans := range transactions {
		for _, acc := range trans.AccountChanges {
			key := acctKey{acc.Name, acc.Currency}
			running[key] = running[key].Add(acc.Balance)

			if acc.BalanceAssert != nil && !running[key].Equal(*acc.BalanceAssert) {
				return ErrBalanceAssertionFailed
			}
		}
	}
	return nil
}

type parser struct {
	scanner   *bufio.Scanner
	filename  string
	lineCount int

	// pending holds one line of lookahead. Directive blocks are terminated by
	// the line that follows them, and that line still has to be parsed, so the
	// reader that found it puts it back.
	pending *string

	comments []string
}

func (lp *parser) Scan() bool {
	if lp.pending != nil {
		return true
	}
	return lp.scanner.Scan()
}

func (lp *parser) Text() string {
	if lp.pending != nil {
		line := *lp.pending
		lp.pending = nil
		lp.lineCount++
		return line
	}
	line := lp.scanner.Text()
	lp.lineCount++
	return line
}

// unread puts a line back for the next Text to return.
func (lp *parser) unread(line string) {
	lp.pending = &line
	lp.lineCount--
}

func (lp *parser) LineNumber() int {
	return lp.lineCount
}

func (lp *parser) Name() string {
	return lp.filename
}

func parseBlocks(filename string, ledgerReader io.Reader) ([]block, []AccountDecl, error) {
	lp := parser{
		scanner:  bufio.NewScanner(ledgerReader),
		filename: filename,
	}

	blocks := []block{}
	decls := []AccountDecl{}
	comments := []string{}
	for lp.Scan() {
		// remove heading and tailing space from the line
		trimmedLine := strings.TrimSpace(lp.Text())

		var currentComment string
		// handle comments
		if commentIdx := strings.Index(trimmedLine, ";"); commentIdx >= 0 {
			currentComment = trimmedLine[commentIdx:]
			trimmedLine = trimmedLine[:commentIdx]
			trimmedLine = strings.TrimSpace(trimmedLine)
		}

		// Skip empty lines
		if len(trimmedLine) == 0 {
			if len(currentComment) > 0 {
				comments = append(comments, currentComment)
			}
			continue
		}

		before, after, split := strings.Cut(trimmedLine, " ")
		if !split {
			return nil, nil, fmt.Errorf(
				"%s:%d: unable to parse transaction: %w",
				lp.Name(),
				lp.LineNumber(),
				fmt.Errorf("unable to parse payee line: %s", trimmedLine),
			)
		}
		switch before {
		case "account":
			decls = append(decls, lp.parseAccount(after))
			comments = []string{}
		case "include":
			paths, _ := filepath.Glob(filepath.Join(filepath.Dir(lp.Name()), after))
			if len(paths) < 1 {
				return nil, nil, fmt.Errorf(
					"%s:%d: unable to include file(%s): %w", lp.Name(), lp.LineNumber(), after, errors.New("not found"))
			}

			for _, path := range paths {
				f, _ := os.Open(path)
				b, d, err := parseBlocks(path, f)
				f.Close()
				if err != nil {
					return nil, nil, err
				}
				blocks = append(blocks, b...)
				decls = append(decls, d...)
			}
		default:
			transDate, derr := dateparse.ParseAny(before)
			if derr != nil {
				return nil, nil, fmt.Errorf("%s:%d: unable to parse transaction: %w", lp.Name(), lp.LineNumber(), derr)
			}

			status, payee := cutStatus(after)
			blocks = append(blocks, lp.parseBlock(transDate, payee, currentComment, status, comments))
			comments = []string{}
		}
	}

	return blocks, decls, nil
}

// parseAccount reads the comment lines indented under an `account` directive.
//
// The block ends at the first line that is not indented, not at the first blank
// line. Ending it on a blank line swallowed whatever came next, and a chart of
// accounts is written as consecutive directives with no blank lines between
// them — so every account after the first, and all of their metadata,
// disappeared from the parse without any error being reported.
func (lp *parser) parseAccount(name string) AccountDecl {
	decl := AccountDecl{Name: strings.TrimSpace(name)}
	for lp.Scan() {
		line := lp.Text()
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			return decl
		}
		if line == strings.TrimLeft(line, " \t") {
			lp.unread(line)
			return decl
		}
		if strings.HasPrefix(trimmed, ";") {
			decl.Comments = append(decl.Comments, trimmed)
		}
	}
	return decl
}

// cutStatus splits a leading `*` or `!` status mark off a payee line or a
// posting line.
//
// The mark must be followed by whitespace or end the string: a payee such as
// "*Starred Payee" is a payee, not a cleared transaction with the payee
// "Starred Payee".
func cutStatus(s string) (Status, string) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return StatusUnmarked, trimmed
	}
	status := Status(trimmed[0])
	if status != StatusCleared && status != StatusPending {
		return StatusUnmarked, trimmed
	}
	rest := trimmed[1:]
	if rest != "" && !strings.ContainsRune(" \t", rune(rest[0])) {
		return StatusUnmarked, trimmed
	}
	return status, strings.TrimSpace(rest)
}

func (a *Account) parsePosting(trimmedLine string, comment string) (err error) {
	trimmedLine = strings.TrimSpace(trimmedLine)
	a.Status, trimmedLine = cutStatus(trimmedLine)

	// Named regex groups:
	//   name      account name
	//   currency  posting amount currency
	//   amount    amount (number or parenthesized expression)
	//   convcur   @@ converted amount currency (optional)
	//   converted @@ converted (total price) amount
	//   factorcur @ conversion rate currency (optional)
	//   factor    @ conversion rate
	//   assert    balance assertion amount
	re := regexp.MustCompile(
		`^(?P<name>.+?)` +
			`(?:(?:\s{2,}|\t)` +
			`(?:(?P<currency>[A-Z\$]+)\s+)?` +
			`(?P<amount>[\-]?\d+(?:\.\d+)?|\([0-9+\-*\/. ]+\))` +
			`(?:\s*(?:@@\s*` +
			`(?:(?P<convcur>[A-Z\$]+)\s+)?(?P<converted>[\-]?\d+(?:\.\d+)?)|@\s*` +
			`(?:(?P<factorcur>[A-Z\$]+)\s+)?(?P<factor>[\-]?\d+(?:\.\d+)?)))?` +
			`(?:\s*=\s*(?:[A-Z\$]+\s+)?(?P<assert>[\-]?\d+(?:\.\d+)?))?)?\s*$`,
	)

	m := re.FindStringSubmatch(trimmedLine)
	if m == nil {
		return fmt.Errorf("invalid posting: %q", trimmedLine)
	}

	group := func(name string) string {
		idx := re.SubexpIndex(name)
		if idx < 0 {
			return ""
		}
		return m[idx]
	}

	a.Name = group("name")
	a.Currency = group("currency")
	a.Comment = comment

	if amount := group("amount"); amount != "" {
		// A plain number is read as a decimal directly. Routing it through
		// expr makes it a float64 first, which silently rewrites any amount
		// needing more than float64 precision: 123456789012345678.91 came back
		// as 123456789012345680, so the journal stopped saying what the
		// statement said. Only a parenthesised expression needs evaluating,
		// and that is a convenience for small arithmetic, not for money with
		// eighteen significant digits.
		balance, decErr := decimal.NewFromString(amount)
		if decErr != nil {
			var evalErr error
			if balance, evalErr = evalAmountExpression(amount); evalErr != nil {
				return evalErr
			}
		}
		a.Balance = balance
	}

	// @@ explicit converted (total price) amount. Stored as a positive
	// magnitude; the cost takes the sign of Balance during balancing.
	if converted := group("converted"); converted != "" {
		conv, err := decimal.NewFromString(converted)
		if err != nil {
			return err
		}
		conv = conv.Abs()
		a.Converted = &conv
		a.ConvertedCurrency = group("convcur")
	}

	// @ rate-based conversion
	if factor := group("factor"); factor != "" {
		rate, err := decimal.NewFromString(factor)
		if err != nil {
			return err
		}
		a.ConversionFactor = &rate
		a.ConversionFactorCurrency = group("factorcur")
	}

	// = balance assertion
	if assert := group("assert"); assert != "" {
		assertVal, err := decimal.NewFromString(assert)
		if err != nil {
			return err
		}
		a.BalanceAssert = &assertVal
	}
	return
}

// blockLine is one line of a transaction block with the line number it was
// read from, so that each posting can report where it lives.
type blockLine struct {
	text string
	num  int
}

// evalAmountExpression evaluates a parenthesised amount such as "(123 * 3)".
func evalAmountExpression(amount string) (decimal.Decimal, error) {
	program, err := expr.Compile(amount)
	if err != nil {
		return decimal.Zero, err
	}
	out, err := expr.Run(program, nil)
	if err != nil {
		return decimal.Zero, err
	}

	switch v := out.(type) {
	case int:
		return decimal.NewFromInt(int64(v)), nil
	case int64:
		return decimal.NewFromInt(v), nil
	case float32:
		return decimal.NewFromFloat32(v), nil
	case float64:
		return decimal.NewFromFloat(v), nil
	default:
		return decimal.Zero, fmt.Errorf("expression did not evaluate to a number: %T", out)
	}
}

type block struct {
	transDate    time.Time
	payeeString  string
	payeeComment string
	status       Status
	comments     []string
	lines        []blockLine
	filename     string
	payeeLine    int
	lineNum      int
}

// parseBlock reads the lines belonging to one transaction.
//
// The block ends at the first line that is not indented, not merely at the
// first blank line. Stopping only at a blank line swallowed the next entry's
// date line as a zero-amount posting whenever a journal was written without
// blank lines between its entries, which hledger accepts: the two entries
// merged, the merged transaction still balanced, and no error was reported, so
// the second entry simply disappeared from every report.
func (lp *parser) parseBlock(transDate time.Time, payeeString, payeeComment string, status Status, comments []string) block {
	payeeLine := lp.LineNumber()
	lines := []blockLine{}
	for lp.Scan() {
		line := lp.Text()
		if len(strings.TrimSpace(line)) == 0 {
			lines = append(lines, blockLine{text: line, num: lp.LineNumber()})
			break
		}
		if line == strings.TrimLeft(line, " \t") {
			lp.unread(line)
			break
		}
		lines = append(lines, blockLine{text: line, num: lp.LineNumber()})
	}

	return block{
		transDate:    transDate,
		payeeString:  payeeString,
		payeeComment: payeeComment,
		status:       status,
		comments:     comments,
		lines:        lines,
		filename:     lp.Name(),
		payeeLine:    payeeLine,
		lineNum:      lp.LineNumber(),
	}
}

func (b *block) parseTransaction() (trans *Transaction, err error) {
	trans = &Transaction{
		Status: b.status,
		Pos:    Position{File: b.filename, BeginLine: b.payeeLine, EndLine: b.payeeLine},
	}
	for _, blockLine := range b.lines {
		trimmedLine := blockLine.text
		postingComment := ""
		// handle comments
		if commentIdx := strings.Index(trimmedLine, ";"); commentIdx >= 0 {
			currentComment := trimmedLine[commentIdx:]
			trimmedLine = trimmedLine[:commentIdx]
			trimmedLine = strings.TrimSpace(trimmedLine)
			if len(trimmedLine) == 0 {
				b.comments = append(b.comments, currentComment)
				trans.Pos.EndLine = blockLine.num
				continue
			}
			postingComment = currentComment
		}

		if len(trimmedLine) == 0 {
			break
		}

		posting := Account{
			Pos: Position{File: b.filename, BeginLine: blockLine.num, EndLine: blockLine.num},
		}
		if err := posting.parsePosting(trimmedLine, postingComment); err != nil {
			return nil, err
		}
		trans.AccountChanges = append(trans.AccountChanges, posting)
		trans.Pos.EndLine = blockLine.num
	}

	trans.Payee = b.payeeString
	trans.Date = b.transDate
	trans.PayeeComment = b.payeeComment
	if len(b.comments) > 0 {
		trans.Comments = b.comments
	}

	if err = trans.IsBalanced(); err != nil {
		return nil, err
	}

	return
}
