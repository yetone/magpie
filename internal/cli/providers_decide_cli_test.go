package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Bailian's decision model is added with its workspace or plan, and a
// System One API of another vendor with decide= (#647).
func TestProviderDecidePairs(t *testing.T) {
	p, err := provider.FromPreset("bailian-decision")
	if err != nil {
		t.Fatal(err)
	}
	if err := applyPairs(&p, []string{"workspace=ws-1"}); err != nil {
		t.Fatal(err)
	}
	if p.Decide != "https://ws-1.cn-beijing.maas.aliyuncs.com/compatible-mode/v1" {
		t.Fatalf("workspace: %s", p.Decide)
	}
	p, _ = provider.FromPreset("bailian-decision")
	if err := applyPairs(&p, []string{"workspace=ws-2", "region=ap-southeast-1"}); err != nil {
		t.Fatal(err)
	}
	if p.Decide != "https://ws-2.ap-southeast-1.maas.aliyuncs.com/compatible-mode/v1" {
		t.Fatalf("Singapore: %s", p.Decide)
	}
	// each region Bailian's decision API doc lists, at its own host
	for _, region := range []string{"us-east-1", "eu-central-1", "ap-northeast-1", "cn-hongkong"} {
		p, _ = provider.FromPreset("bailian-decision")
		if err := applyPairs(&p, []string{"region=" + region, "workspace=ws-4"}); err != nil {
			t.Fatalf("%s: %v", region, err)
		}
		if p.Decide != "https://ws-4."+region+".maas.aliyuncs.com/compatible-mode/v1" || p.Jev() != "decision-model" {
			t.Fatalf("%s: %s asked as %s", region, p.Decide, p.Jev())
		}
	}
	p, _ = provider.FromPreset("bailian-decision")
	if err := applyPairs(&p, []string{"plan=token-plan"}); err != nil {
		t.Fatal(err)
	}
	if p.Decide != "https://token-plan.cn-beijing.maas.aliyuncs.com/compatible-mode/v1" || !strings.Contains(p.KeysURL, "token-plan") {
		t.Fatalf("Token Plan: %s %s", p.Decide, p.KeysURL)
	}
	if err := applyPairs(&p, []string{"workspace=ws-3"}); err == nil {
		t.Fatal("a workspace taken for the Token Plan")
	}
	if err := applyPairs(&p, []string{"region=mars"}); err == nil || !strings.Contains(err.Error(), "token-plan") {
		t.Fatalf("unknown region: %v", err)
	}
	c := provider.Provider{Name: "My Decider"}
	if err := applyPairs(&c, []string{"decide=https://decide.example.com/v1", "models=my-decision-model", "key=sk-1"}); err != nil {
		t.Fatal(err)
	}
	if !c.DecideOnly() || c.Jev() != "my-decision-model" || !c.DecidesModel("my-decision-model") {
		t.Fatalf("custom: %+v asked as %s", c, c.Jev())
	}
}

func TestRemoteMagpieAddReportsModels(t *testing.T) {
	for _, tc := range []struct{ name, list, want string }{
		{"unreachable", "", "no models exposed yet"},
		{"chat only", `{"data":[{"id":"lib/m1"}]}`, "1 models in the catalog"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			groupsHome(t)
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, tc.list)
			}))
			t.Cleanup(up.Close)
			if tc.list == "" {
				up.Close()
			}
			out, err := stdoutOf(t, func() error {
				return providerCmd([]string{"provider", "add", "remote-magpie", "remote-key", "url=" + up.URL, "id=office"})
			})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out, tc.want) || strings.Contains(out, "classifier=office/") {
				t.Errorf("remote add said %q; want %q and no empty classifier", out, tc.want)
			}
			if tc.list == "" && !strings.Contains(out, "refused") {
				t.Errorf("remote list error hidden: %q", out)
			}
		})
	}
}

// region=enterprise on Tencent Cloud, from before Token Plan 个人版 and
// 企业版 in China were served at one endpoint (ysm119), is the plan's.
func TestTencentOldRegionAtCLI(t *testing.T) {
	p, _ := provider.FromPreset("tencent-cloud")
	if err := applyPairs(&p, []string{"region=intl"}); err != nil {
		t.Fatal(err)
	}
	if err := applyPairs(&p, []string{"region=enterprise"}); err != nil {
		t.Fatal(err)
	}
	if p.Chat != "https://tokenhub.tencentmaas.com/plan/v3" || p.Anthropic != "https://tokenhub.tencentmaas.com/plan/anthropic" {
		t.Fatalf("region=enterprise: %s %s", p.Chat, p.Anthropic)
	}
}

// provider show prints the System One URL a decide= gave, the only
// address a decision-only provider has; one asked where chat goes (Ollama,
// a Remote magpie) isn't said twice.
func TestProviderShowDecide(t *testing.T) {
	groupsHome(t)
	show := func(p provider.Provider) string {
		t.Helper()
		out, err := printed(t, func() error { return showProviderAsking(p, false) })
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(strings.Fields(labelled(out, "decide")), " ")
	}
	c := provider.Provider{ID: "my-decider", Name: "My Decider"}
	if err := applyPairs(&c, []string{"decide=https://decide.example.com/v1", "models=my-decision-model", "key=sk-1"}); err != nil {
		t.Fatal(err)
	}
	if got := show(c); got != "decide https://decide.example.com/v1" {
		t.Errorf("a decision-only provider's show says %q of its address", got)
	}
	const chat = "http://127.0.0.1:1/v1"
	if got := show(provider.Provider{ID: "a", Name: "A", Chat: chat, Decide: chat}); got != "" {
		t.Errorf("chat's own address said again: %q", got)
	}
	if got := show(provider.Provider{ID: "a", Name: "A", Chat: chat}); got != "" {
		t.Errorf("none set, said %q", got)
	}
}
