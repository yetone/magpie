package agent

import (
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/usage"
)

// LobeHub names itself in its User-Agent, `lobehub/<version>`, from both of
// the layers it talks to a vendor with. It is a client magpie knows rather
// than an agent it sets up, so the Routing and Usage views draw it with its
// logo, and the Agents page shows no row for it.
func TestLobeHubIsNamed(t *testing.T) {
	for ua, want := range map[string]string{
		"lobehub/2.2.20": "lobehub",
		"LobeHub/2.2.20": "lobehub",
		"LOBEHUB/2.2.20": "lobehub",
		"lobehub":        "lobehub",
	} {
		if got := usage.AgentOf(ua); got != want {
			t.Errorf("%q: %q, want %q", ua, got, want)
		}
	}
	if !slices.ContainsFunc(Clients(), func(a *Agent) bool {
		return a.ID == "lobehub" && a.Name == "LobeHub" && a.Icon == "lobehub-color"
	}) {
		t.Error("LobeHub isn't a client the Usage and Routing views draw")
	}
}

// Only LobeHub's own name is LobeHub: a minified OpenAI SDK's User-Agent,
// which LobeHub's requests can also carry, is not taken for it, and the
// client has nothing magpie could set up.
func TestLobeHubClientIdentityIsExplicit(t *testing.T) {
	for _, ua := range []string{"k/JS 6.49.0", "OpenAI/JS 6.49.0"} {
		if got := usage.AgentOf(ua); got == "lobehub" {
			t.Errorf("unrelated or unnamed SDK %q became LobeHub", ua)
		}
	}
	a, _ := FindIn(ClientsIn(nil), "lobehub")
	if a == nil {
		t.Fatal("LobeHub isn't a client")
	}
	if a.Bin != "" || a.Path != "" || len(a.Fields) != 0 {
		t.Fatalf("client unexpectedly has an editable agent config: %+v", a)
	}
	if a, _ := FindIn(All(), "lobehub"); a != nil {
		t.Fatal("LobeHub became a configurable agent row")
	}
}
