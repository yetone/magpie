package gateway

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// namedAccountHome is a HOME whose providers.json names Codex's account
// dee@example.com "work", as the editor's name field keeps it.
func namedAccountHome(t *testing.T) {
	t.Helper()
	h := t.TempDir()
	setHome(t, h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	if err := os.MkdirAll(filepath.Dir(provider.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(provider.Path(), []byte(`{"providers":[{"id":"codex","accountNames":{"dee@example.com":"work"}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

// quentin_hsu on X: an account or key the user named reads by that name
// in what the gateway says of it — the fallback list, why a request was
// held, which account a compaction was sealed by — not as the vendor's
// or a mask.
func TestRenamedAccountShownByTheGateway(t *testing.T) {
	namedAccountHome(t)
	acct := provider.Provider{ID: "codex", Name: "Codex", Account: &provider.Account{Agent: "codex", User: "Dee@example.com"},
		AccountNames: map[string]string{"dee@example.com": "work"}}
	if got := (&candidate{p: acct, rest: "codex@dee@example.com"}).label(); got != "codex (work)" {
		t.Fatalf("account label %q", got)
	}
	named := provider.Provider{ID: "relay", Key: "sk-team-1234567890", KeyName: "team"}
	if got := (&candidate{p: named, rest: "relay#0123456789"}).label(); got != "relay (team)" {
		t.Fatalf("named key label %q", got)
	}
	bare := provider.Provider{ID: "relay", Key: "sk-team-1234567890"}
	if got := (&candidate{p: bare, rest: "relay#0123456789"}).label(); got != "relay ("+provider.Mask(bare.Key)+")" {
		t.Fatalf("unnamed key label %q", got)
	}
	why, _ := heldReasons([]Weighed{
		{Name: "Codex", Provider: "codex", Kind: "account", Who: "dee@example.com", Used: 80, Capped: 70},
		{Name: "Codex", Provider: "codex", Kind: "account", Who: "other@example.com", Used: 80, Capped: 70},
		{Name: "Relay", Provider: "relay", Kind: "key", Who: "team", Used: 80, Capped: 70},
	}, time.Now())
	if len(why) != 3 || !strings.HasPrefix(why[0], "Codex (work) ") || !strings.HasPrefix(why[1], "Codex (other@example.com) ") || !strings.HasPrefix(why[2], "Relay (team) ") {
		t.Fatalf("reasons %q", why)
	}
	msg, _ := checkpointCappedError("gpt-5", checkpointWriter{Who: "codex@dee@example.com"}, nil, time.Now())
	// Codex's face is "ChatGPT"; the account reads by its note.
	if !strings.Contains(msg, "compacted natively by ChatGPT (work),") {
		t.Fatalf("sealed by: %s", msg)
	}
}
