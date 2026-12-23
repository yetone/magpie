package library

import (
	"context"
	"strings"
	"testing"
)

// A description already in the reader's language isn't sent, and one
// beside it that isn't still is.
func TestTranslateLeavesWhatIsAlreadyRead(t *testing.T) {
	f := &fakeTranslator{say: zhSay}
	sandboxTranslate(t, f)
	got := TranslateAbouts(context.Background(), "zh", []TranslateItem{
		{Name: "a", Text: "把网页保存为可搜索的文件，支持 PDF 和 HTML。"},
		{Name: "b", Text: "Reads PDFs."},
		{Name: "c", Text: "將網頁儲存為可搜尋的檔案。"},
	})
	if got[0] != "" || got[1] != "译：Reads PDFs." || got[2] != "译：將網頁儲存為可搜尋的檔案。" {
		t.Fatalf("%q", got)
	}
	if n := f.items.Load(); n != 2 {
		t.Fatalf("sent %d descriptions, want the 2 not in Chinese: %v", n, f.batches)
	}
}

// NeedsTranslation is a text to translate: in no language descriptions
// aren't translated into, nor empty, nor longer than one description is.
func TestNeedsTranslation(t *testing.T) {
	for _, c := range []struct {
		lang, text string
		want       bool
	}{
		{"zh", "Reads PDFs.", true},
		{"zh", "把网页保存为可搜索的文件。", false},
		{"zh-TW", "把网页保存为可搜索的文件。", true},
		{"en", "把网页保存为可搜索的文件。", false},
		{"fr", "Reads PDFs.", false},
		{"zh", " \n", false},
		{"zh", strings.Repeat("a", translateLongest+1), false},
	} {
		if got := NeedsTranslation(c.lang, c.text); got != c.want {
			t.Errorf("NeedsTranslation(%s, %.30q) = %v, want %v", c.lang, c.text, got, c.want)
		}
	}
}
