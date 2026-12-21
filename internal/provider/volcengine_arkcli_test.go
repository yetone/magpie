package provider

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"net/http"
	"net/http/httptest"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/settings"
)

const volcFakeTeamKey = "ark-team-test-key"

// fakeVolcArkCLI writes the argv it saw and answers from ARKCLI_FAKE_REPLY.
// It is a real executable so queryVolcArkCLI's environment, stdout and
// stderr paths run as they do for the installed CLI.
func fakeVolcArkCLI(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell-script fake arkcli")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	path := filepath.Join(dir, "arkcli")
	script := `#!/bin/sh
printf '%s\n' "$@" >> "$ARKCLI_FAKE_ARGV"
if [ -n "$ARKCLI_FAKE_FAIL" ]; then
  printf '%s' "$ARKCLI_FAKE_FAIL" >&2
  exit 1
fi
printf '%s' "$ARKCLI_FAKE_REPLY"
`
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeVolcArkCLIConfig(t *testing.T, home, body string) {
	t.Helper()
	dir := filepath.Join(home, ".arkcli")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func arkCLIProfileYAML(name, typ, key string) string {
	return fmt.Sprintf("  %s:\n    region: cn-beijing\n    type: %s\n    api_key: %q\n    available_api_keys: [%q]\n", name, typ, key, key)
}

func arkCLIPlanJSON(product, edition, tier, profile string, periods string) string {
	return fmt.Sprintf(`{"viewer":{"profile":%q},"items":[{"product":%q,"edition":%q,"tier":%q,"subscribed":true,"periods":[%s]}]}`,
		profile, product, edition, tier, periods)
}

func TestVolcArkCLIMatchUniqueKeyRegionAndPlan(t *testing.T) {
	cfg := &volcArkCLIConfig{Profiles: map[string]volcArkCLIProfile{
		"team":   {Region: "cn-beijing", Type: "agent-plan-team", APIKey: "shared"},
		"person": {Region: "cn-beijing", Type: "agent-plan", APIKey: "other"},
		"coding": {Region: "cn-beijing", Type: "coding-plan", APIKey: "shared"},
		"sh":     {Region: "cn-shanghai", Type: "agent-plan", APIKey: "shared"},
	}}
	if n, p, ok := cfg.match("shared", "GetAFPUsage", "cn-beijing"); !ok || n != "team" || p != "agent-plan-team" {
		// team and person do not share a key; coding is another action and shanghai another region
		t.Fatalf("match = %q %q %v", n, p, ok)
	}
	if n, p, ok := cfg.match("shared", "GetCodingPlanUsage", "cn-beijing"); !ok || n != "coding" || p != "coding-plan" {
		t.Fatalf("coding match = %q %q %v", n, p, ok)
	}
	if _, _, ok := cfg.matchProvider(Provider{Key: "shared", Keys: []KeyAccount{{Key: "other"}}}, "GetAFPUsage", "cn-beijing"); ok {
		t.Fatal("different keys and profiles were treated as one account")
	}
	cfg.Profiles["person"] = volcArkCLIProfile{Region: "cn-beijing", Type: "agent-plan", APIKey: "shared"}
	if _, _, ok := cfg.match("shared", "GetAFPUsage", "cn-beijing"); ok {
		t.Fatal("a key shared by personal and team profiles must be ambiguous")
	}
	if _, _, ok := cfg.match("unknown", "GetAFPUsage", "cn-beijing"); ok {
		t.Fatal("an unknown key matched")
	}
	cfg.Profiles["--bad"] = volcArkCLIProfile{Region: "cn-beijing", Type: "agent-plan", APIKey: "flag-key"}
	if _, _, ok := cfg.match("flag-key", "GetAFPUsage", "cn-beijing"); ok {
		t.Fatal("a profile name starting with '-' matched")
	}
}

func TestReadVolcArkCLIPlan(t *testing.T) {
	raw := []byte(arkCLIPlanJSON("agent-plan-team", "team", "max", "team-profile", `
		{"label":"5h","used":250,"total":1000,"percent":25,"reset_at":"2026-12-18T20:00:00+08:00"},
		{"label":"weekly","used":12500,"total":50000,"percent":25,"reset_at":"2026-12-22T00:00:00+08:00"},
		{"label":"monthly","used":50000,"total":200000,"percent":25}`))
	got, err := readVolcArkCLIPlan(raw, "agent-plan-team")
	if err != nil || got.itemError != "" || got.tier != "max" || got.edition != "team" || got.profile != "team-profile" || len(got.windows) != 3 {
		t.Fatalf("read: %+v %v", got, err)
	}
	ws := got.windows
	if ws[0].Name != "5 hours" || ws[0].Used != 25 || ws[0].Amount != 250 || ws[0].Limit != 1000 || ws[0].ResetsAt == nil {
		t.Errorf("5h: %+v", ws[0])
	}
	if ws[2].Name != "Month" || ws[2].ResetsAt != nil {
		t.Errorf("month: %+v", ws[2])
	}
	// Another subscription in the same answer must not fill this card.
	raw = []byte(`{"viewer":{"profile":"p"},"items":[{"product":"agent-plan","periods":[{"label":"weekly","percent":99}]},{"product":"coding-plan","periods":[{"label":"weekly","percent":88}]}]}`)
	if got, err := readVolcArkCLIPlan(raw, "agent-plan-team"); err == nil || len(got.windows) != 0 {
		t.Fatalf("a missing requested product was accepted: %+v %v", got, err)
	}
}

func TestVolcPlanQuotasArkCLIFallback(t *testing.T) {
	isolate(t)
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("PATH", h)
	lastQuotas.Lock()
	lastQuotas.m, lastQuotas.loaded = nil, false
	lastQuotas.Unlock()
	forgetPlanQuotas()
	t.Cleanup(forgetPlanQuotas)

	var profiles strings.Builder
	profiles.WriteString("default_profile: team-profile\nprofiles:\n")
	profiles.WriteString(arkCLIProfileYAML("team-profile", "agent-plan-team", volcFakeTeamKey))
	writeVolcArkCLIConfig(t, h, profiles.String())
	fakeVolcArkCLI(t)
	argv := filepath.Join(h, "argv")
	t.Setenv("ARKCLI_FAKE_ARGV", argv)
	reply := arkCLIPlanJSON("agent-plan-team", "team", "max", "team-profile", `{"label":"5h","used":42,"total":100,"percent":42,"reset_at":"2026-12-18T20:00:00+08:00"},{"label":"weekly","used":25,"total":100,"percent":25}`)
	t.Setenv("ARKCLI_FAKE_REPLY", reply)

	if err := Save(Provider{ID: "volcengine", Name: "Volcengine Ark", Preset: "volcengine", Chat: "https://ark.cn-beijing.volces.com/api/plan/v3", Key: volcFakeTeamKey}); err != nil {
		t.Fatal(err)
	}
	var card SubscriptionQuota
	for _, q := range PlanQuotas(context.Background()) {
		if q.Provider == "volcengine" {
			card = q
		}
	}
	if card.Plan != "Agent Plan Team Max" || card.Error != "" || card.NeedsAccessKey || len(card.Windows) != 2 || card.Windows[0].Used != 42 {
		t.Fatalf("card: %+v", card)
	}
	gotArgs := readVolcArkCLIArgv(t, argv)
	wantArgs := []string{"usage", "plan", "--profile", "team-profile", "--product", "agent-plan-team", "--format", "json"}
	if fmt.Sprint(gotArgs) != fmt.Sprint(wantArgs) {
		t.Fatalf("argv %q, want %q", gotArgs, wantArgs)
	}

	// The minute's cache does not start another CLI.
	if qs := PlanQuotas(context.Background()); len(qs) == 0 {
		t.Fatal("second read returned no cards")
	}
	if again := readVolcArkCLIArgv(t, argv); fmt.Sprint(again) != fmt.Sprint(wantArgs) {
		t.Fatalf("cached read ran arkcli again: %q", again)
	}
}

func readVolcArkCLIArgv(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(raw)), "\n")
}

func TestVolcArkCLIQuotaHeldReadStartsNoProcess(t *testing.T) {
	h := t.TempDir()
	t.Setenv("PATH", h)
	argv := filepath.Join(h, "argv")
	t.Setenv("ARKCLI_FAKE_ARGV", argv)
	ctx := netproxy.Hold(context.Background(), errNotAsked)
	q := volcArkCLIQuota(ctx, Provider{ID: "volc", Key: volcFakeTeamKey}, "Agent Plan", filepath.Join(h, "arkcli"), "team-profile", "agent-plan-team")
	if q.Error != errNotAsked.Error() {
		t.Fatalf("held read: %+v", q)
	}
	if _, err := os.Stat(argv); !os.IsNotExist(err) {
		t.Fatalf("arkcli ran for a held read: %v", err)
	}
}

func TestVolcPlanQuotasArkCLIErrorDoesNotLeakKey(t *testing.T) {
	isolate(t)
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("PATH", h)
	lastQuotas.Lock()
	lastQuotas.m, lastQuotas.loaded = nil, false
	lastQuotas.Unlock()
	forgetPlanQuotas()
	t.Cleanup(forgetPlanQuotas)
	var profiles strings.Builder
	profiles.WriteString("profiles:\n")
	profiles.WriteString(arkCLIProfileYAML("team-profile", "agent-plan-team", volcFakeTeamKey))
	writeVolcArkCLIConfig(t, h, profiles.String())
	fakeVolcArkCLI(t)
	t.Setenv("ARKCLI_FAKE_ARGV", filepath.Join(h, "argv"))
	t.Setenv("ARKCLI_FAKE_FAIL", `{"ok":false,"error":{"message":"ExchangeSTS CredentialInvalid; run arkcli auth login volc-sso"}}`)
	if err := Save(Provider{ID: "volc-error", Name: "Ark", Preset: "volcengine", Chat: "https://ark.cn-beijing.volces.com/api/plan/v3", Key: volcFakeTeamKey}); err != nil {
		t.Fatal(err)
	}
	var card SubscriptionQuota
	for _, q := range PlanQuotas(context.Background()) {
		if q.Provider == "volc-error" {
			card = q
		}
	}
	if card.Error == "" || !strings.Contains(card.Error, "arkcli auth login volc-sso") || !card.NeedsAccessKey || !card.PluginError {
		t.Fatalf("error card: %+v", card)
	}
	if strings.Contains(card.Error, volcFakeTeamKey) {
		t.Fatal("the provider's inference key leaked into the card")
	}

	// Non-auth error containing both the provider key and "requests" (contains
	// "sts" as a substring): must keep the real error text, not rewrite it as
	// an SSO auth error, and must scrub the provider's inference key.
	forgetPlanQuotas()
	lastQuotas.Lock()
	lastQuotas.m, lastQuotas.loaded = nil, false
	lastQuotas.Unlock()
	t.Setenv("ARKCLI_FAKE_FAIL", `{"ok":false,"error":{"message":"too many requests for key `+volcFakeTeamKey+` on hosts"}}`)
	card = SubscriptionQuota{}
	for _, q := range PlanQuotas(context.Background()) {
		if q.Provider == "volc-error" {
			card = q
		}
	}
	if !strings.Contains(card.Error, "too many requests") || strings.Contains(card.Error, "volc-sso") {
		t.Fatalf("non-auth error misclassified: %+v", card)
	}
	if strings.Contains(card.Error, volcFakeTeamKey) || !strings.Contains(card.Error, "***") {
		t.Fatalf("inference key not scrubbed: %q", card.Error)
	}
}

func TestVolcArkCLIAuthFailureWords(t *testing.T) {
	for _, yes := range []string{
		"ExchangeSTS CredentialInvalid",
		"STS token expired",
		"run arkcli auth login volc-sso",
		"Unauthorized: token revoked",
		"user not logged in",
	} {
		if !volcArkCLIAuthFailure(yes) {
			t.Errorf("volcArkCLIAuthFailure(%q) = false, want true", yes)
		}
	}
	for _, no := range []string{
		"too many requests",
		"dial tcp: lookup open.volcengineapi.com: no such hosts",
		"profile already exists",
		"failed to read lists",
	} {
		if volcArkCLIAuthFailure(no) {
			t.Errorf("volcArkCLIAuthFailure(%q) = true, want false", no)
		}
	}
}

func TestVolcArkCLIAccountDiscoveryOffStartsNoProcess(t *testing.T) {
	isolate(t)
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("PATH", h)
	lastQuotas.Lock()
	lastQuotas.m, lastQuotas.loaded = nil, false
	lastQuotas.Unlock()
	forgetPlanQuotas()
	t.Cleanup(forgetPlanQuotas)

	if err := settings.Save(settings.Settings{NoAccountDiscovery: true}); err != nil {
		t.Fatal(err)
	}
	writeVolcArkCLIConfig(t, h, "profiles:\n"+arkCLIProfileYAML("team-profile", "agent-plan-team", volcFakeTeamKey))
	fakeVolcArkCLI(t)
	argv := filepath.Join(h, "argv")
	t.Setenv("ARKCLI_FAKE_ARGV", argv)
	t.Setenv("ARKCLI_FAKE_REPLY", arkCLIPlanJSON("agent-plan-team", "team", "max", "team-profile", `{"label":"5h","percent":10}`))
	if err := Save(Provider{ID: "volc-nodisc", Name: "Ark", Preset: "volcengine", Chat: "https://ark.cn-beijing.volces.com/api/plan/v3", Key: volcFakeTeamKey}); err != nil {
		t.Fatal(err)
	}
	var card SubscriptionQuota
	for _, q := range PlanQuotas(context.Background()) {
		if q.Provider == "volc-nodisc" {
			card = q
		}
	}
	if !card.NeedsAccessKey || len(card.Windows) != 0 {
		t.Fatalf("expected access-key notice when account discovery is off: %+v", card)
	}
	if _, err := os.Stat(argv); !os.IsNotExist(err) {
		t.Fatalf("arkcli ran with NoAccountDiscovery=true: %v", err)
	}
}

func TestVolcArkCLINonASCIITierAndProxyAndDistinctAccount(t *testing.T) {
	isolate(t)
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("PATH", h)
	lastQuotas.Lock()
	lastQuotas.m, lastQuotas.loaded = nil, false
	lastQuotas.Unlock()
	forgetPlanQuotas()
	t.Cleanup(forgetPlanQuotas)

	// Fake open.volcengineapi.com for the AK/SK provider on the same plan.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ResponseMetadata":{"RequestId":"r1"},"Result":{"Tier":"Pro","AFPFiveHour":{"Quota":100,"Used":10}}}`))
	}))
	defer srv.Close()
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = rewrite{srv}
	t.Cleanup(func() { http.DefaultClient.Transport = old })

	// Two providers on Agent Plan:
	// 1) volc-ak (key "ak-key", with AK/SK)
	// 2) volc-ak-dup (same key "ak-key", no AK/SK, also in arkcli -> suppressed to avoid duplicate card)
	// 3) volc-cli (distinct key volcFakeTeamKey, no AK/SK, in arkcli -> gets its own card with non-ASCII tier)
	writeVolcArkCLIConfig(t, h, "profiles:\n"+
		arkCLIProfileYAML("ak-profile", "agent-plan", "ak-key")+
		arkCLIProfileYAML("team-profile", "agent-plan-team", volcFakeTeamKey))
	fakeVolcArkCLI(t)
	t.Setenv("ARKCLI_FAKE_ARGV", filepath.Join(h, "argv"))
	t.Setenv("ARKCLI_FAKE_REPLY", arkCLIPlanJSON("agent-plan-team", "team", "旗舰版", "team-profile", `{"label":"5h","percent":33}`))

	for _, p := range []Provider{
		{ID: "volc-ak", Name: "Ark AK", Preset: "volcengine", Chat: "https://ark.cn-beijing.volces.com/api/plan/v3", Key: "ak-key", AccessKeyID: "AK1", SecretAccessKey: "SK1"},
		{ID: "volc-ak-dup", Name: "Ark AK Dup", Preset: "volcengine", Chat: "https://ark.cn-beijing.volces.com/api/plan/v3", Key: "ak-key"},
		{ID: "volc-cli", Name: "Ark CLI", Preset: "volcengine", Chat: "https://ark.cn-beijing.volces.com/api/plan/v3", Key: volcFakeTeamKey, Proxy: "http://127.0.0.1:7890"},
	} {
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
	got := map[string]SubscriptionQuota{}
	for _, q := range PlanQuotas(context.Background()) {
		if strings.HasPrefix(q.Provider, "volc-") {
			got[q.Provider] = q
		}
	}
	if _, dup := got["volc-ak-dup"]; dup {
		t.Fatalf("duplicate card emitted for key already covered by AK/SK: %+v", got["volc-ak-dup"])
	}
	cliCard, ok := got["volc-cli"]
	if !ok || !utf8.ValidString(cliCard.Plan) || cliCard.Plan != "Agent Plan Team 旗舰版" || len(cliCard.Windows) != 1 || cliCard.Windows[0].Used != 33 {
		t.Fatalf("distinct arkcli account card: %+v", cliCard)
	}
	env := volcArkCLIEnv(netproxy.EnvWith("http://127.0.0.1:7890", []string{"ARK_API_KEY=old", "HTTPS_PROXY=http://old:1"}))
	joined := strings.Join(env, "\n")
	if !strings.Contains(joined, "HTTPS_PROXY=http://127.0.0.1:7890") || strings.Contains(joined, "ARK_API_KEY=") {
		t.Fatalf("volcArkCLIEnv with proxy: %v", env)
	}
}
