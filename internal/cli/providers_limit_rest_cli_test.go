package cli

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// asterwyx on X: magpie provider limit-rest <id> quota has a provider's
// keys rest only once their quota is used up. It takes both, quota and
// never, alone says which is set, `magpie provider <id>` names one that
// isn't the default, and an unknown value, a missing provider or a
// preset's is refused and changes nothing.
func TestProviderLimitRest(t *testing.T) {
	groupsHome(t)
	run := func(args ...string) string {
		t.Helper()
		out, err := printed(t, func() error { return providerCmd(append([]string{"provider"}, args...)) })
		if err != nil {
			t.Fatal(args, err)
		}
		return out
	}
	if out := run("limit-rest", "a"); !strings.Contains(out, "out of quota or rate limited") {
		t.Fatalf("as it comes: %s", out)
	}
	if strings.Contains(run("a"), "limit-rest") {
		t.Error("the default is named")
	}
	for _, x := range []struct{ to, saved, says string }{
		{"quota", provider.LimitRestQuota, "only once its quota is used up"},
		{"NEVER", provider.LimitRestNever, "never rests for a limit"},
		{"quota", provider.LimitRestQuota, "only once its quota is used up"},
	} {
		if out := run("limit-rest", "a", x.to); !strings.Contains(out, x.says) {
			t.Errorf("limit-rest a %s says %s", x.to, out)
		}
		if p := mustFind(t, "a"); p.LimitRests() != x.saved {
			t.Fatalf("limit-rest a %s saved %s", x.to, p.LimitRests())
		}
		if out := run("a"); !strings.Contains(out, "limit-rest") || !strings.Contains(out, x.says) {
			t.Errorf("magpie provider a doesn't say it:\n%s", out)
		}
	}
	if err := provider.Save(provider.Provider{ID: "openai", Name: "OpenAI", Preset: "openai", Key: "k", Chat: "https://api.openai.com/v1", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"limit-rest", "a", "sometimes"}, {"limit-rest", "a", "--help"}, {"limit-rest"}, {"limit-rest", "nobody", "quota"}, {"limit-rest", "openai", "quota"}} {
		if _, err := printed(t, func() error { return providerCmd(append([]string{"provider"}, args...)) }); err == nil && args[len(args)-1] != "--help" {
			t.Errorf("magpie provider %v was taken", args)
		}
	}
	if p := mustFind(t, "a"); p.LimitRests() != provider.LimitRestQuota {
		t.Errorf("a refused value left it at %s", p.LimitRests())
	}
	if p := mustFind(t, "openai"); p.LimitRests() != provider.LimitRestBoth {
		t.Errorf("a preset's set to %s", p.LimitRests())
	}
	run("limit-rest", "a", "both")
	if p := mustFind(t, "a"); p.LimitRests() != provider.LimitRestBoth || p.LimitRestOff || p.RateRestOff {
		t.Errorf("set back: %+v", p)
	}
}
