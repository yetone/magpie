package usage

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
)

// 迎风渡 on Discord: a DeepSeek call an agent made on its own, not through
// magpie, came to half what DeepSeek billed in its peak hours, as if every
// hour were off-peak. Such a call is read from the agent's session file
// (session-unknown) and priced at DeepSeek's list price, its off-peak one;
// it now doubles from 01:00 to 04:00 and 06:00 to 10:00 UTC on a weekday,
// as a gateway call to DeepSeek does. The call's own time decides, read
// on a far zone's clock too.
func TestLocalDeepSeekCallAtPeak(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	// models.dev's DeepSeek entry: deepseek-v4.1-flash at its off-peak price
	b, _ := json.Marshal(map[string]any{"deepseek": map[string]any{"id": "deepseek", "models": map[string]any{
		"deepseek-v4.1-flash": map[string]any{"id": "deepseek-v4.1-flash", "cost": map[string]any{"input": 0.15, "output": 0.6, "cache_read": 0.003}}}}})
	if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.CachePath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	off := 0.15 + 0.6 + 0.003 // a million of each
	for _, c := range []struct {
		at   time.Time
		want float64
	}{
		{time.Date(2026, 11, 26, 3, 0, 0, 0, time.UTC), 2 * off}, // Thursday 11:00 in China
		{time.Date(2026, 11, 26, 7, 0, 0, 0, time.UTC), 2 * off}, // 15:00 in China
		{time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC), off},    // 20:00 in China
		{time.Date(2026, 11, 29, 3, 0, 0, 0, time.UTC), off},     // a Sunday
	} {
		for _, z := range []*time.Location{time.UTC, time.FixedZone("-11", -11*3600)} {
			for _, agent := range []string{"claude", "opencode"} {
				call := sessions.Call{Agent: agent, Time: c.at.In(z), Model: "deepseek-v4.1-flash", Upstream: "deepseek",
					Tokens: sessions.Tokens{Input: 1_000_000, Output: 1_000_000, CacheRead: 1_000_000}}
				r := logRecord(call)
				r.SessionProvider = call.Upstream
				row := sessionRowPricer(settings.Settings{})(r, "log")
				if r.Provider != UnknownProvider || !row.Priced || math.Abs(row.Cost-c.want) > 1e-9 {
					t.Errorf("%s at %v: provider %s priced %v cost %v, want %v", agent, c.at.In(z), r.Provider, row.Priced, row.Cost, c.want)
				}
			}
		}
	}
}

// The provider package tells a session file's call by its provider's id,
// so the two names stay one.
func TestUnknownProviderIsProvidersSessionFile(t *testing.T) {
	if UnknownProvider != provider.SessionFileProvider {
		t.Fatalf("usage.UnknownProvider %q, provider.SessionFileProvider %q", UnknownProvider, provider.SessionFileProvider)
	}
}
