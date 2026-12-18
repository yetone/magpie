package provider

import (
	"testing"
	"unsafe"
)

// TestAliasOwnsLentModel is per-hap-s's case from #10533: usage hands the
// alias a model name lent over a decode buffer that the next row reuses. The
// memo must keep its own copy, or the reused bytes rewrite a key already
// hashed into its sync.Map (HashTrieMap "ran out of hash bits" at startup)
// and change an answer handed out before.
func TestAliasOwnsLentModel(t *testing.T) {
	for _, groups := range []map[string]string{{"auto-x": "x"}, nil} {
		f := usageAliasFrom(map[string]string{"old": "new"}, groups)
		buf := []byte("model-a")
		got := f(unsafe.String(&buf[0], len(buf)))
		copy(buf, "model-b")
		if got != "model-a" {
			t.Errorf("groups %v: retained the lent bytes: got %q", groups, got)
		}
		if again := f("model-a"); again != "model-a" {
			t.Errorf("groups %v: memo key rewritten: model-a now maps to %q", groups, again)
		}
		if b := f("model-b"); b != "model-b" {
			t.Errorf("groups %v: model-b maps to %q", groups, b)
		}
	}
}
