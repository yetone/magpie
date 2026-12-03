package cli

import (
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// `magpie provider set <id> flex=on|off` sets Ark's Flex, and a value it
// doesn't know is refused, never saved.
func TestApplyFlex(t *testing.T) {
	p := provider.Provider{ID: "volcengine"}
	if err := applyPairs(&p, []string{"flex=on"}); err != nil || !p.Flex {
		t.Fatalf("flex=on: %v, %v", err, p.Flex)
	}
	if err := applyPairs(&p, []string{"flex=off"}); err != nil || p.Flex {
		t.Fatalf("flex=off: %v, %v", err, p.Flex)
	}
	p.Flex = true
	if err := applyPairs(&p, []string{"flex=--help"}); err == nil || !p.Flex {
		t.Fatalf("flex=--help: %v, flex %v", err, p.Flex)
	}
}
