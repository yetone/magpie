package usage

import (
	"encoding/csv"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"
)

// WriteSheet writes rows as WriteCSV does, with no cell a spreadsheet would
// run (csvCell). Every CSV handed to the user is written by it. It reads
// WriteCSV's own output, so a column added there is covered, and so
// ledger.go, which keys the request cache (rowSource), stays as it is.
func WriteSheet(w io.Writer, rows []Row) error {
	pr, pw := io.Pipe()
	go func() { pw.CloseWithError(WriteCSV(pw, rows)) }()
	defer pr.Close()
	in, out := csv.NewReader(pr), csv.NewWriter(w)
	in.ReuseRecord = true
	for {
		cells, err := in.Read()
		if err == io.EOF {
			out.Flush()
			return out.Error()
		}
		if err != nil {
			return err
		}
		for i, c := range cells {
			cells[i] = csvCell(c)
		}
		if err := out.Write(cells); err != nil {
			return err
		}
	}
}

// csvCell is s as a cell of a CSV file a spreadsheet opens. Excel, Numbers
// and Sheets run a cell that begins with =, +, - or @ as a formula, and a
// formula can send the cells beside it to a web address or open a file on
// somebody's share. A row holds words others chose: the model a relay says
// it served, a vendor's error, the model a caller on the network asked for.
// So such a cell gets a ' first, which a spreadsheet shows as text.
//
// Where the comma is the decimal mark a spreadsheet splits a row at ; and,
// the quotes round the cell being none to it there, at the cell's own line
// breaks too, so what follows one of them begins a cell as well.
//
// What +, - or @ begins is left as it is when it can only be a number or a
// name: -1.5, a phone number's account, @cf/meta/llama-3.1-8b-instruct.
func csvCell(s string) string {
	var b strings.Builder
	from, begins := 0, true
	for i, r := range s {
		// by its bytes in s: one that isn't UTF-8 is read as a wider rune
		if _, n := utf8.DecodeRuneInString(s[i:]); begins && opensFormula(r, s[i+n:]) {
			b.WriteString(s[from:i])
			b.WriteByte('\'')
			from = i
		}
		// blanks, control characters and quotes at a cell's start may be
		// dropped before it is read
		begins = r == ';' || r == '\t' || r == '\n' || r == '\r' ||
			begins && (unicode.IsSpace(r) || unicode.IsControl(r) || r == '"' || r == '\ufeff')
	}
	if b.Len() == 0 {
		return s
	}
	b.WriteString(s[from:])
	return b.String()
}

// opensFormula is whether a cell that begins with r, then rest, is run as a
// formula that can do more than sums. The wide forms count: a spreadsheet
// in Chinese or Japanese takes them for the plain ones.
func opensFormula(r rune, rest string) bool {
	switch r {
	case '=', '＝':
		return true
	case '+', '-', '@', '＋', '－', '＠':
		return strings.ContainsFunc(rest, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(" ._/:-+@", r)
		})
	}
	return false
}
