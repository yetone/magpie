package agent

import (
	"testing"

	"github.com/yetone/magpie/internal/edit"
)

// Grok Build writes one magpie model table per catalog model. Its bili prefix
// must survive model picks and syncs, and turning bili off must restore every
// table to the gateway (#8369).
func TestGrokThroughBiliPrefix(t *testing.T) {
	home, path := grokSandbox(t)
	a := grok(home)
	if err := a.Field("model").Set("magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	const prefix = "http://127.0.0.1:8787/bili/"
	check := func(when, want string) {
		t.Helper()
		for _, model := range []string{"flash", "pro"} {
			m, err := edit.GetTOMLTable(path, `model."magpie/deepseek/`+model+`"`)
			if err != nil {
				t.Fatal(err)
			}
			if got := m["base_url"]; got != want {
				t.Fatalf("%s: %s base_url = %q, want %q", when, model, got, want)
			}
		}
	}
	if err := GrokThrough(a, prefix); err != nil {
		t.Fatal(err)
	}
	check("on", prefix+gatewayV1())
	if got := a.Check(); got != "" {
		t.Fatalf("wiring through bili: %s", got)
	}
	if err := a.Field("model").Set("magpie/deepseek/flash"); err != nil {
		t.Fatal(err)
	}
	check("pick", prefix+gatewayV1())
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	check("sync", prefix+gatewayV1())
	if got := GrokURL(a); got != prefix+gatewayV1() {
		t.Fatalf("GrokURL = %q", got)
	}
	// every table still names the gateway's port before it moved
	for _, model := range []string{"flash", "pro"} {
		if err := edit.SetTOMLKey(path, `model."magpie/deepseek/`+model+`"`, "base_url", prefix+"http://127.0.0.1:19425/v1"); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	check("moved gateway", prefix+gatewayV1())
	if err := GrokThrough(a, ""); err != nil {
		t.Fatal(err)
	}
	check("off", gatewayV1())
	if got := a.Check(); got != "" {
		t.Fatalf("wiring back on the gateway: %s", got)
	}
}

func TestGrokThroughRequiresConnection(t *testing.T) {
	for _, a := range []*Agent{nil, {ID: "kigi"}} {
		if err := GrokThrough(a, "http://127.0.0.1:8787/bili/"); err == nil {
			t.Fatal("a different agent was accepted")
		}
	}
	if got := GrokURL(nil); got != "" {
		t.Fatalf("nil GrokURL = %q", got)
	}
	home, _ := grokSandbox(t)
	if err := GrokThrough(grok(home), "http://127.0.0.1:8787/bili/"); err == nil {
		t.Fatal("Grok Build was enabled on a disconnected config")
	}
}
