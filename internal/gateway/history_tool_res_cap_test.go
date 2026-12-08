package gateway

import (
	"fmt"
	"testing"
)

// The tool names come from the client's request, and a name with any
// non-ASCII letter got its regexp compiled and kept on every 4xx, the
// ones that never name it too. 5000 names grew the cache by 5000, and
// nothing ever let one go.
func TestHistoryToolResCacheBounded(t *testing.T) {
	historyToolRes.Clear()
	historyToolResN.Store(0)
	t.Cleanup(func() {
		historyToolRes.Clear()
		historyToolResN.Store(0)
	})
	body := []byte(`{"error":{"message":"rate limited"}}`)
	for i := range 5000 {
		if refusesHistoryTools(body, []string{fmt.Sprintf("工具_%d", i)}, false) {
			t.Fatal("a rate limit read as a refusal of a history tool")
		}
	}
	n := 0
	historyToolRes.Range(func(any, any) bool { n++; return true })
	if n > historyToolResMax {
		t.Fatalf("cache holds %d regexps for one client's names, cap %d", n, historyToolResMax)
	}
	// past the cap, a refusal is still read
	if !refusesHistoryTools([]byte(`tool 工具_9999 not found`), []string{"工具_9999"}, false) {
		t.Fatal("a refusal naming the tool past the cap wasn't read")
	}
}
