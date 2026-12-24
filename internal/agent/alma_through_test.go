package agent

import (
	"os"
	"strings"
	"testing"
)

const almaBili = "http://127.0.0.1:8787/bili/"

func almaHereForTest(t *testing.T) (*fakeAlma, *Agent) {
	t.Helper()
	syncHome(t)
	f := startAlma(t)
	a := alma()
	if err := os.MkdirAll(a.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return f, a
}

// almaListed is how many of p's models are listed with their names, what
// Alma's picker shows.
func almaListed(p map[string]any) int {
	av, _ := p["availableModels"].([]any)
	return len(av)
}

// Alma's magpie provider goes through bili's prefix and back, keeps its
// models each time Alma empties their list for the new baseURL, and a pick
// and a sync keep the prefix, after the gateway's port moved too
// (JohnWangggg on Discord).
func TestAlmaThroughBiliPrefix(t *testing.T) {
	f, a := almaHereForTest(t)
	if err := a.Field("model").Set("magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	p := f.provider(almaPresetID)
	if p == nil {
		t.Fatalf("no magpie provider: %v", f.providers)
	}
	listed := almaListed(p)
	if listed == 0 {
		t.Fatal("no models listed before")
	}
	// a switch of the user's on a model of magpie's
	first := p["availableModels"].([]any)[0].(map[string]any)
	o, _ := first["capabilityOverrides"].(map[string]any)
	if o == nil {
		o = map[string]any{}
	}
	o["mine"] = true
	first["capabilityOverrides"] = o
	check := func(when, want string) {
		t.Helper()
		if got := p["baseURL"]; got != want {
			t.Fatalf("%s: baseURL %v, want %s", when, got, want)
		}
		if got := almaListed(p); got != listed {
			t.Fatalf("%s: %d models listed in Alma, want %d", when, got, listed)
		}
		m := p["availableModels"].([]any)[0].(map[string]any)
		if o, _ := m["capabilityOverrides"].(map[string]any); o["mine"] != true {
			t.Fatalf("%s: the user's override is gone: %v", when, m)
		}
		if len(f.providers) != 2 {
			t.Fatalf("%s: %d providers", when, len(f.providers))
		}
	}
	if err := AlmaThrough(a, almaBili); err != nil {
		t.Fatal(err)
	}
	check("on", almaBili+gatewayV1())
	if got := a.Check(); got != "" {
		t.Fatalf("wiring through bili: %s", got)
	}
	if got := AlmaURL(a); got != almaBili+gatewayV1() {
		t.Fatalf("AlmaURL = %q", got)
	}
	if got := a.Field("model").Get(); got != "magpie/deepseek/pro" {
		t.Fatalf("model reads %q through bili", got)
	}
	if err := a.Field("model").Set("magpie/deepseek/flash"); err != nil {
		t.Fatal(err)
	}
	check("pick", almaBili+gatewayV1())
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	check("sync", almaBili+gatewayV1())
	// the gateway's port moved
	f.repoint(gatewayV1(), "http://127.0.0.1:19425/v1")
	if err := a.Field("model").Set("magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	check("moved gateway", almaBili+gatewayV1())
	if err := AlmaThrough(a, ""); err != nil {
		t.Fatal(err)
	}
	check("off", gatewayV1())
	if got := a.Check(); got != "" {
		t.Fatalf("wiring back on the gateway: %s", got)
	}
}

// Only Alma can say where its provider points. Closed, it is still the
// prefix it was left behind: bili is then up when Alma opens.
func TestAlmaThroughWhileClosed(t *testing.T) {
	_, a := almaHereForTest(t)
	if err := a.Field("model").Set("magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	open := almaAPI
	closed := func(on bool) {
		if almaAPI = open; on {
			almaAPI = "http://127.0.0.1:1"
		}
	}
	closed(true)
	if got := AlmaURL(a); got != "" {
		t.Fatalf("closed, never behind bili: %q", got)
	}
	if err := AlmaThrough(a, almaBili); err == nil {
		t.Fatal("put behind bili while closed")
	}
	closed(false)
	if err := AlmaThrough(a, almaBili); err != nil {
		t.Fatal(err)
	}
	closed(true)
	if got := AlmaURL(a); !strings.HasPrefix(got, almaBili) {
		t.Fatalf("closed, behind bili: %q", got)
	}
	closed(false)
	if err := AlmaThrough(a, ""); err != nil {
		t.Fatal(err)
	}
	closed(true)
	if got := AlmaURL(a); got != "" {
		t.Fatalf("closed, taken off bili: %q", got)
	}
}

// The user's own provider at the gateway goes through the prefix too, and
// is itself again when Alma is taken off magpie.
func TestAlmaThroughOwnProvider(t *testing.T) {
	f, a := almaHereForTest(t)
	f.providers = append(f.providers, almaPreset(true, "deepseek/pro"))
	if err := a.Field("model").Set("magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	p := f.provider(almaPresetID)
	was := p["baseURL"]
	if err := AlmaThrough(a, almaBili); err != nil {
		t.Fatal(err)
	}
	if err := a.Field("model").Set("magpie/deepseek/flash"); err != nil {
		t.Fatal(err)
	}
	if p["baseURL"] != almaBili+gatewayV1() || len(f.providers) != 2 {
		t.Fatalf("baseURL %v, %d providers", p["baseURL"], len(f.providers))
	}
	if err := a.Field("model").Set(""); err != nil {
		t.Fatal(err)
	}
	p = f.provider(almaPresetID)
	if p == nil || p["baseURL"] != was || almaListed(p) == 0 {
		t.Fatalf("the user's own provider after magpie: %v", p)
	}
	if got := AlmaURL(a); strings.HasPrefix(got, almaBili) {
		t.Fatalf("AlmaURL still %q", got)
	}
}

func TestAlmaThroughRequiresConnection(t *testing.T) {
	f, a := almaHereForTest(t)
	for _, x := range []*Agent{nil, {ID: "kigi"}, {ID: "alma"}} {
		if err := AlmaThrough(x, almaBili); err == nil {
			t.Fatal("a different agent was accepted")
		}
	}
	if got := AlmaURL(nil); got != "" {
		t.Fatalf("nil AlmaURL = %q", got)
	}
	if err := AlmaThrough(a, almaBili); err == nil || !strings.Contains(err.Error(), "connect Alma to magpie first") {
		t.Fatalf("Alma not on magpie: %v", err)
	}
	if w := f.takeWrites(); len(w) != 0 {
		t.Fatalf("written to Alma: %v", w)
	}
}
