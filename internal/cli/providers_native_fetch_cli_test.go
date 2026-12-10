package cli

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

func TestProviderNativeFetchPair(t *testing.T) {
	ds := provider.Provider{ID: "deepseek", Name: "DeepSeek", Anthropic: "https://api.deepseek.com/anthropic", Key: "k"}
	if err := applyPairs(&ds, []string{"native-fetch=on"}); err != nil || !ds.NativeFetch {
		t.Fatalf("native-fetch=on: on=%v err=%v", ds.NativeFetch, err)
	}
	if err := applyPairs(&ds, []string{"native-fetch=off"}); err != nil || ds.NativeFetch {
		t.Fatalf("native-fetch=off: on=%v err=%v", ds.NativeFetch, err)
	}
	if err := applyPairs(&ds, []string{"native-fetch=yes"}); err != nil || !ds.NativeFetch {
		t.Fatalf("native-fetch=yes: on=%v err=%v", ds.NativeFetch, err)
	}
	if err := applyPairs(&ds, []string{"native-fetch=default"}); err != nil || ds.NativeFetch {
		t.Fatalf("native-fetch=default: on=%v err=%v", ds.NativeFetch, err)
	}
	if err := applyPairs(&ds, []string{"native-fetch=maybe"}); err == nil || !strings.Contains(err.Error(), "native-fetch=on|off") {
		t.Fatalf("invalid value: %v", err)
	}

	relay := provider.Provider{ID: "relay", Name: "Relay", Anthropic: "https://relay.example/anthropic", Key: "k"}
	if err := applyPairs(&relay, []string{"native-fetch=on"}); err == nil {
		t.Fatalf("non-DeepSeek provider accepted native-fetch=on")
	}
	if err := applyPairs(&relay, []string{"native-fetch=off"}); err != nil || relay.NativeFetch {
		t.Fatalf("non-DeepSeek turning native-fetch off: on=%v err=%v", relay.NativeFetch, err)
	}
}
