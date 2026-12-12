//go:build !darwin && !windows

package imgmask

import (
	"image"
	"testing"
)

// Tesseract's TSV gives a line a row a word, its line told by its
// block, paragraph and line numbers; rows above words and empty words
// are none, and characters of Chinese are joined with no space.
func TestTSVLines(t *testing.T) {
	tsv := "level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext\n" +
		"1\t1\t0\t0\t0\t0\t0\t0\t800\t200\t-1\t\n" +
		"4\t1\t1\t1\t1\t0\t24\t20\t500\t30\t-1\t\n" +
		"5\t1\t1\t1\t1\t1\t24\t20\t80\t30\t96.1\tcontact:\n" +
		"5\t1\t1\t1\t1\t2\t112\t20\t320\t30\t91.0\tli.wei@northwind-labs.io\n" +
		"5\t1\t1\t1\t1\t3\t440\t20\t5\t30\t-1\t \n" +
		"5\t1\t1\t1\t2\t1\t24\t64\t26\t30\t90.2\t电\n" +
		"5\t1\t1\t1\t2\t2\t52\t64\t26\t30\t90.2\t话\n" +
		"5\t1\t1\t1\t2\t3\t90\t64\t160\t30\t93.4\t13912345678\r\n"
	lines, err := tsvLines([]byte(tsv))
	if err != nil {
		t.Fatal(err)
	}
	text, _ := textOf(lines)
	if text != "contact: li.wei@northwind-labs.io\n电话 13912345678" {
		t.Errorf("text %q", text)
	}
	if b := lines[0][1].Box; b != image.Rect(112, 20, 432, 50) {
		t.Errorf("box %v", b)
	}
	if _, err := tsvLines([]byte("h\n5\t1\t1\t1\t1\tx\t0\t0\t1\t1\t9\ta\n")); err == nil {
		t.Error("a row with a word for a number read")
	}
}
