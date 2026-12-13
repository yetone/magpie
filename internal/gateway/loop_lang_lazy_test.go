package gateway

import (
	"strings"
	"testing"
)

// TestLoopLanguageReadOnlyForALoop: a streamed reply that never loops
// doesn't have the user's language read from its request; one that loops
// does, and its notice is in that language.
func TestLoopLanguageReadOnlyForALoop(t *testing.T) {
	for _, x := range loopAsks {
		t.Run(x.name, func(t *testing.T) {
			body := strings.Replace(x.body, "add TOML", "parse 为什么会 panic？帮我看看", 1)

			calm := &loopingVendor{loops: 1, letGo: make(chan bool, 4)}
			calm.asked.Store(1) // past its one loop: it answers at once
			before := convLangReads.Load()
			if got := askStream(t, deepseekOn(t, calm)+x.path, body); !strings.Contains(got, x.done) {
				t.Fatalf("no whole reply:\n%s", got)
			}
			if n := convLangReads.Load() - before; n != 0 {
				t.Fatalf("a reply with no loop read the language %d times", n)
			}

			looping := &loopingVendor{letGo: make(chan bool, 4)}
			before = convLangReads.Load()
			if got := askStream(t, deepseekOn(t, looping)+x.path, body); !strings.Contains(got, "这条回复已停止") {
				t.Fatalf("no notice in the user's language:\n%.2000s", got)
			}
			if convLangReads.Load() == before {
				t.Fatal("a looping reply's notice didn't read the language")
			}
		})
	}
}
