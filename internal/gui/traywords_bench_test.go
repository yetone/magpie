package gui

import (
	"testing"
	"time"
)

func BenchmarkPageWords(b *testing.B) {
	b.ReportAllocs()
	for range b.N {
		m := pageWords("zh")
		if m["Credits"] == "" {
			b.Fatal("missing Credits")
		}
	}
}

func BenchmarkAskWordColdTable(b *testing.B) {
	wordsMu.Lock()
	oldLang, oldAsked, oldTable, oldAt := wordsLang, wordsAsked, wordsTable, wordsTableAt
	wordsMu.Unlock()
	b.Cleanup(func() {
		wordsMu.Lock()
		wordsLang, wordsAsked, wordsTable, wordsTableAt = oldLang, oldAsked, oldTable, oldAt
		wordsMu.Unlock()
	})
	now := time.Now()
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		wordsMu.Lock()
		wordsLang, wordsAsked, wordsTable = "", nil, nil
		wordsMu.Unlock()
		if v := askWord("zh", "Credits", now.Add(time.Duration(i)*time.Minute)); v == "" {
			b.Fatal("missing Credits")
		}
	}
}
