package provider

// A Volcengine plan can also be read by the arkcli sign-in on this machine.
// Its inference key selects the profile: arkcli's usage command is a
// control-plane read and takes no inference key itself. Matching the whole
// key, region and plan keeps another profile's account off this card.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/redact"
)

const volcArkCLITimeout = 20 * time.Second

type volcArkCLIProfile struct {
	APIKey           string   `yaml:"api_key"`
	AvailableAPIKeys []string `yaml:"available_api_keys"`
	Region           string   `yaml:"region"`
	Type             string   `yaml:"type"`
}

type volcArkCLIConfig struct {
	Profiles map[string]volcArkCLIProfile `yaml:"profiles"`
}

func readVolcArkCLIConfig() (*volcArkCLIConfig, bool) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, false
	}
	raw, err := os.ReadFile(filepath.Join(home, ".arkcli", "config.yaml"))
	if err != nil {
		return nil, false
	}
	var cfg volcArkCLIConfig
	if yaml.Unmarshal(raw, &cfg) != nil || len(cfg.Profiles) == 0 {
		return nil, false
	}
	return &cfg, true
}

// match is the unique profile of key's region and plan. A key shared by a
// personal and a team profile is ambiguous: guessing could show the wrong
// seat's allowance, so it gets no arkcli fallback.
func (c *volcArkCLIConfig) match(key, action, region string) (name, product string, ok bool) {
	if c == nil || key == "" {
		return "", "", false
	}
	for n, p := range c.Profiles {
		if n == "" || strings.HasPrefix(n, "-") || !strings.EqualFold(p.Region, region) || !volcArkCLIKeyOf(p, key) {
			continue
		}
		var productOfProfile string
		switch action {
		case "GetCodingPlanUsage":
			switch p.Type {
			case "coding-plan":
				productOfProfile = "coding-plan"
			case "coding-plan-team":
				productOfProfile = "coding-plan-team"
			}
		case "GetAFPUsage":
			switch p.Type {
			case "agent-plan":
				productOfProfile = "agent-plan"
			case "agent-plan-team":
				productOfProfile = "agent-plan-team"
			}
		}
		if productOfProfile == "" {
			continue
		}
		if name != "" {
			return "", "", false
		}
		name, product = n, productOfProfile
	}
	return name, product, name != ""
}

func volcArkCLIKeyOf(p volcArkCLIProfile, key string) bool {
	if p.APIKey == key {
		return true
	}
	for _, k := range p.AvailableAPIKeys {
		if k == key {
			return true
		}
	}
	return false
}

func volcArkCLIEnv(env []string) []string {
	out := make([]string, 0, len(env)+3)
	for _, kv := range env {
		// These choose a data-plane key/profile for inference. The explicit
		// --profile is the control-plane identity; an inherited ARK_PROFILE
		// or key must not override it or fail validation.
		if strings.HasPrefix(kv, "ARK_API_KEY=") || strings.HasPrefix(kv, "ARK_PROFILE=") || strings.HasPrefix(kv, "ARK_BASE_URL=") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "ARKCLI_NO_UPDATE_NOTIFIER=1", "ARKCLI_NO_TUI=1", "NO_COLOR=1")
}

func queryVolcArkCLI(ctx context.Context, path, proxy, profile, product string) ([]byte, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("arkcli not found")
	}
	ctx, cancel := context.WithTimeout(ctx, volcArkCLITimeout)
	defer cancel()
	cmd := proc.CommandContext(ctx, path, "usage", "plan", "--profile", profile, "--product", product, "--format", "json")
	cmd.Env = volcArkCLIEnv(netproxy.EnvWith(proxy, os.Environ()))
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := proc.RunOf(cmd)
	if ctx.Err() != nil {
		return nil, fmt.Errorf("arkcli usage plan timed out after %s: %w", volcArkCLITimeout, ctx.Err())
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if e := arkCLIErrorMessage([]byte(msg)); e != "" {
			msg = e
		}
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("arkcli usage plan: %s", volcArkCLIRedact(msg))
	}
	return stdout.Bytes(), nil
}

// arkCLIErrorMessage reads the {"error":{"message":…}} envelope arkcli
// writes to stderr when a command fails before producing its JSON result.
func arkCLIErrorMessage(raw []byte) string {
	var env struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &env) == nil {
		return env.Error.Message
	}
	return ""
}

func volcArkCLIRedact(s string) string {
	s = strings.TrimSpace(redact.Scrub(s))
	if len(s) > 500 {
		s = s[:500] + "…"
	}
	return s
}

type volcArkCLIPlan struct {
	windows   []QuotaWindow
	tier      string
	edition   string
	profile   string
	itemError string
}

// matchProvider is the profile every active key of p belongs to. Several
// keys of different accounts share one provider-wide card, so a first
// matching key would speak for the others.
func (c *volcArkCLIConfig) matchProvider(p Provider, action, region string) (profile, product string, ok bool) {
	keys := p.KeysOn()
	if len(keys) == 0 {
		return "", "", false
	}
	profile, product, ok = c.match(keys[0].Key, action, region)
	if !ok {
		return "", "", false
	}
	for _, k := range keys[1:] {
		n, v, yes := c.match(k.Key, action, region)
		if !yes || n != profile || v != product {
			return "", "", false
		}
	}
	return profile, product, true
}

func volcArkCLIQuota(ctx context.Context, p Provider, plan, arkPath, profile, product string) SubscriptionQuota {
	q := SubscriptionQuota{Provider: p.ID, Name: p.Name, Icon: p.Icon, Plan: plan, Windows: []QuotaWindow{}}
	clean := func(s string) string {
		for _, k := range p.KeysOn() {
			if k.Key != "" {
				s = strings.ReplaceAll(s, k.Key, "***")
			}
		}
		return volcArkCLIRedact(s)
	}
	fail := func(msg string) SubscriptionQuota {
		q.Error = clean(msg)
		if volcArkCLIAuthFailure(msg) {
			q.Error = "arkcli's control-plane sign-in is unavailable; run `arkcli auth login volc-sso`, then refresh this card"
		}
		q.NeedsAccessKey = true
		// Show the reason on the card, not only in its tooltip. This is not
		// a plugin, but the same "the CLI's own words" rendering fits.
		q.PluginError = true
		return q
	}
	// An external CLI is outside netproxy's HTTP hold. A background read
	// when allowances are asked only manually must not start it.
	if holding(ctx) {
		q.Error = errNotAsked.Error()
		return q
	}
	if arkPath == "" {
		arkPath = proc.FindTool("arkcli")
	}
	raw, err := queryVolcArkCLI(ctx, arkPath, p.Proxy, profile, product)
	if err != nil {
		return fail(err.Error())
	}
	got, err := readVolcArkCLIPlan(raw, product)
	if err != nil {
		return fail(err.Error())
	}
	if got.profile != "" && got.profile != profile {
		return fail(fmt.Sprintf("arkcli answered for profile %q, not %q; refresh the card or check arkcli's config", got.profile, profile))
	}
	if got.itemError != "" {
		return fail(got.itemError)
	}
	if len(got.windows) == 0 {
		return fail(fmt.Sprintf("arkcli has no %s windows for this profile; check that its subscription and seat are active", product))
	}
	if got.edition == "team" {
		q.Plan += " Team"
	}
	if got.tier != "" {
		r, sz := utf8.DecodeRuneInString(got.tier)
		q.Plan += " " + string(unicode.ToUpper(r)) + got.tier[sz:]
	}
	q.Windows = got.windows
	return q
}

var volcArkCLIAuthRe = lazyre.New(`(?i)\b(?:exchangests|sts|sso|credentialinvalid|unauthorized)\b|not logged in|login required`)

func volcArkCLIAuthFailure(msg string) bool {
	return volcArkCLIAuthRe.MatchString(msg)
}

// readVolcArkCLIPlan reads usage plan's items[].periods. The requested
// product is the only item accepted; another subscription on the same
// identity must not fill this provider's card.
func readVolcArkCLIPlan(raw []byte, product string) (volcArkCLIPlan, error) {
	var out struct {
		Viewer struct {
			Profile string `json:"profile"`
		} `json:"viewer"`
		Items []struct {
			Product string `json:"product"`
			Edition string `json:"edition"`
			Tier    string `json:"tier"`
			Error   string `json:"error"`
			Periods []struct {
				Label   string `json:"label"`
				Used    any    `json:"used"`
				Total   any    `json:"total"`
				Percent any    `json:"percent"`
				ResetAt string `json:"reset_at"`
			} `json:"periods"`
		} `json:"items"`
	}
	var got volcArkCLIPlan
	if err := json.Unmarshal(raw, &out); err != nil {
		return got, fmt.Errorf("arkcli usage plan returned something magpie doesn't read: %s", volcHead(raw))
	}
	got.profile = out.Viewer.Profile
	var found bool
	for _, item := range out.Items {
		if item.Product != product {
			continue
		}
		if found {
			return got, fmt.Errorf("arkcli returned more than one %s item", product)
		}
		found = true
		got.tier, got.edition, got.itemError = strings.TrimSpace(item.Tier), strings.TrimSpace(item.Edition), item.Error
		for _, period := range item.Periods {
			w, ok := volcWindow(period.Label)
			if !ok {
				continue
			}
			used, ok := volcNum(period.Percent)
			var amount, limit float64
			if !ok {
				n, nok := volcNum(period.Used)
				of, ook := volcNum(period.Total)
				if !nok || !ook || of <= 0 {
					continue
				}
				used, amount, limit = n/of*100, n, of
			} else {
				amount, _ = volcNum(period.Used)
				limit, _ = volcNum(period.Total)
			}
			w.Used, w.Amount, w.Limit = used, amount, limit
			w.ResetsAt = volcTime(period.ResetAt)
			got.windows = append(got.windows, w)
		}
	}
	if !found {
		return got, fmt.Errorf("arkcli returned no %s item", product)
	}
	return got, nil
}
