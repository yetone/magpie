package backup

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agentenv"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/profile"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

func TestRestoreKeepsCorruptSettings(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"truncated", `{"theme":"dark","proxy":"direct","githubToken":"SYNTHETIC_PRIVATE_TOKEN"`},
		{"theme type", `{"theme":7,"proxy":"direct","githubToken":"SYNTHETIC_PRIVATE_TOKEN"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home(t)
			if err := os.MkdirAll(settings.Dir(), 0o755); err != nil {
				t.Fatal(err)
			}
			original := []byte(tc.body)
			if err := os.WriteFile(settings.Path(), original, 0o600); err != nil {
				t.Fatal(err)
			}
			b := Bundle{Version: 1, Settings: &settings.Settings{Theme: "light"}}
			result, err := Restore(b, Parts{Settings: true})
			if err == nil || result.Settings {
				t.Errorf("restore accepted corrupt local settings: %+v, %v", result, err)
			}
			if after, err := os.ReadFile(settings.Path()); err != nil || !bytes.Equal(after, original) {
				t.Errorf("restore overwrote the corrupt settings: %v", err)
			}
		})
	}
}

// home gives the test a machine of its own: no agents, no magpie files.
func home(t *testing.T) {
	t.Helper()
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("PATH", h)
	for _, v := range agentenv.Vars {
		t.Setenv(v, "")
	}
	t.Setenv("APPDATA", "")
	t.Setenv("LOCALAPPDATA", "")
}

func setUp(t *testing.T) {
	t.Helper()
	icon, err := provider.StoreIcon([]byte("\x89PNG\r\n\x1a\n0000000000000000"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []provider.Provider{
		{ID: "acme", Name: "Acme", Chat: "https://acme.example.com/v1", Key: "sk-acme", KeyWeightTenths: 5, Icon: icon,
			BalanceToken: "balance-acme", AccessKeyID: "AK-acme", SecretAccessKey: "SK-acme", SessionToken: "ST-acme",
			Keys: []provider.KeyAccount{{Name: "second", Key: "sk-acme-2"}},
			// the second key's own account's access key (KeyAccessKeys)
			KeyAccessKeys: map[string]provider.KeyAccessKey{provider.KeyID("sk-acme-2"): {ID: "AK-acme-2", Secret: "SK-acme-2"}},
			Headers:       map[string]string{"X-Team": "a", "X-Api-Key": "hdr-secret"}},
		// one of the user's whose certificate isn't checked (#2383)
		{ID: "beta", Name: "Beta", Chat: "https://beta.example.com/v1", Key: "sk-beta", BalanceToken: "balance-beta", InsecureTLS: true},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := settings.Save(settings.Settings{Theme: "dark", Lang: "zh"}); err != nil {
		t.Fatal(err)
	}
	if err := profile.Save("work", profile.Profile{Fields: map[string]string{"claude.model": "acme/m1"}}); err != nil {
		t.Fatal(err)
	}
}

func TestRoundTrip(t *testing.T) {
	home(t)
	setUp(t)
	b, err := Collect(true, "test")
	if err != nil {
		t.Fatal(err)
	}
	data, err := Seal(b, "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"sk-acme", "balance-acme", "SK-acme", "SK-acme-2", "hdr-secret", "acme.example.com", "work"} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("%q readable in the file", secret)
		}
	}
	if _, err := Open(data, "wrong"); !errors.Is(err, ErrPassphrase) {
		t.Fatalf("wrong passphrase: %v", err)
	}

	home(t) // another machine
	got, err := Open(data, "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	r, err := Restore(got, All)
	if err != nil {
		t.Fatal(err)
	}
	if r.Added != 2 || !r.Settings || r.Profiles != 1 || len(r.NeedKey) != 0 {
		t.Fatalf("result: %+v", r)
	}
	p, err := provider.Find("acme")
	if err != nil || p.Key != "sk-acme" || len(p.Keys) != 1 || p.BalanceToken != "balance-acme" || p.Headers["X-Api-Key"] != "hdr-secret" ||
		p.AccessKeyID != "AK-acme" || p.SecretAccessKey != "SK-acme" || p.SessionToken != "ST-acme" ||
		p.KeyAccessKeys[provider.KeyID("sk-acme-2")] != (provider.KeyAccessKey{ID: "AK-acme-2", Secret: "SK-acme-2"}) {
		t.Fatalf("acme: %+v %v", p, err)
	}
	if b, err := provider.Find("beta"); err != nil || !b.InsecureTLS {
		t.Fatalf("beta's unchecked certificate not restored: %+v %v", b, err)
	}
	name, _ := strings.CutPrefix(p.Icon, "file:")
	if _, err := os.Stat(provider.IconFile(name)); err != nil {
		t.Fatalf("icon: %v", err)
	}
	if s := settings.Load(); s.Theme != "dark" || s.Lang != "zh" {
		t.Fatalf("settings: %+v", s)
	}
	if ps, _ := profile.Load(); ps["work"].Fields["claude.model"] != "acme/m1" {
		t.Fatalf("profiles: %+v", ps)
	}
}

// What a provider's keys rest for goes out and comes back as it was set,
// all three of the choices (provider.LimitRests).
func TestLimitRestsBackup(t *testing.T) {
	home(t)
	rests := []string{provider.LimitRestBoth, provider.LimitRestQuota, provider.LimitRestNever}
	for _, v := range rests {
		p, err := provider.Provider{ID: v + "-relay", Name: v, Chat: "https://" + v + ".example.com/v1", Key: "sk-" + v}.WithLimitRests(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	b, err := Collect(true, "test")
	if err != nil {
		t.Fatal(err)
	}
	data, err := Seal(b, "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	home(t) // another machine
	got, err := Open(data, "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(got, All); err != nil {
		t.Fatal(err)
	}
	for _, v := range rests {
		if p, err := provider.Find(v + "-relay"); err != nil || p.LimitRests() != v {
			t.Errorf("set to %s, restored %+v %v", v, p, err)
		}
	}
}

// Without keys, nothing secret leaves; restored over a machine that has the
// provider, its keys there stay, and one new there is named as needing a key.
func TestNoKeys(t *testing.T) {
	home(t)
	setUp(t)
	b, err := Collect(false, "test")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range b.Providers {
		if p.Key != "" || len(p.Keys) != 0 || p.BalanceToken != "" || p.AccessKeyID != "" || p.SecretAccessKey != "" || p.SessionToken != "" || p.KeyAccessKeys != nil || p.FirstKeyWeight() != 1 {
			t.Fatalf("key in a keyless backup: %+v", p)
		}
		if _, ok := p.Headers["X-Api-Key"]; ok {
			t.Fatalf("auth header in a keyless backup: %+v", p.Headers)
		}
	}
	if p, _ := provider.Find("acme"); p.Key != "sk-acme" || p.BalanceToken != "balance-acme" || p.Headers["X-Api-Key"] != "hdr-secret" {
		t.Fatalf("export changed the stored credentials: %+v", p)
	}
	data, err := Seal(b, "pw")
	if err != nil {
		t.Fatal(err)
	}

	home(t)
	if err := provider.Save(provider.Provider{ID: "acme", Name: "Acme old", Chat: "https://old.example.com/v1", Key: "sk-here", BalanceToken: "balance-here",
		AccessKeyID: "AK-here", SecretAccessKey: "SK-here", SessionToken: "ST-here"}); err != nil {
		t.Fatal(err)
	}
	got, err := Open(data, "pw")
	if err != nil {
		t.Fatal(err)
	}
	r, err := Restore(got, Parts{Providers: true})
	if err != nil {
		t.Fatal(err)
	}
	if r.Added != 1 || r.Replaced != 1 || !slices.Equal(r.NeedKey, []string{"Beta"}) || r.Settings || r.Profiles != 0 {
		t.Fatalf("result: %+v", r)
	}
	if p, _ := provider.Find("acme"); p.Key != "sk-here" || p.BalanceToken != "balance-here" || p.AccessKeyID != "AK-here" || p.SecretAccessKey != "SK-here" || p.SessionToken != "ST-here" || p.Chat != "https://acme.example.com/v1" || p.Headers["X-Team"] != "a" {
		t.Fatalf("acme: %+v", p)
	}
	if p, _ := provider.Find("beta"); p.BalanceToken != "" {
		t.Fatalf("balance token reached a new machine: %+v", p)
	}
}

func TestOTelBackupHeaders(t *testing.T) {
	home(t)
	config := settings.OTel{Enabled: true, Metrics: true, Endpoint: "https://collector.example.com", Headers: map[string]string{"Authorization": "Basic test-secret", "X-Custom": "custom-secret"}}
	if err := settings.Save(settings.Settings{OTel: config}); err != nil {
		t.Fatal(err)
	}
	for _, keys := range []bool{false, true} {
		b, err := Collect(keys, "test")
		if err != nil {
			t.Fatal(err)
		}
		data, err := Seal(b, "pw")
		if err != nil {
			t.Fatal(err)
		}
		got, err := Open(data, "pw")
		if err != nil {
			t.Fatal(err)
		}
		if got.Settings == nil {
			t.Fatal("settings missing from backup")
		}
		o := got.Settings.OTel
		if o.Enabled != config.Enabled || o.Metrics != config.Metrics || o.Endpoint != config.Endpoint {
			t.Fatalf("non-secret OTLP preferences changed: %+v", o)
		}
		if !keys && len(o.Headers) != 0 {
			t.Fatalf("OTLP headers in keyless backup: %+v", o.Headers)
		}
		if keys && (len(o.Headers) != 2 || o.Headers["Authorization"] != config.Headers["Authorization"] || o.Headers["X-Custom"] != config.Headers["X-Custom"]) {
			t.Fatal("full backup lost OTLP headers")
		}
	}
	if got := settings.Load().OTel.Headers; got["Authorization"] != config.Headers["Authorization"] || got["X-Custom"] != config.Headers["X-Custom"] {
		t.Fatal("keyless backup changed saved credentials")
	}
}

// The GitHub token the library asks GitHub with is a key: a backup without
// keys leaves it out, and restoring one keeps the token this machine has.
func TestGitHubTokenBackup(t *testing.T) {
	home(t)
	if err := settings.Save(settings.Settings{GitHubToken: "ghp_local", Theme: "dark"}); err != nil {
		t.Fatal(err)
	}
	for _, keys := range []bool{false, true} {
		b, err := Collect(keys, "test")
		if err != nil {
			t.Fatal(err)
		}
		data, _ := Seal(b, "pw")
		if !keys && strings.Contains(string(mustOpen(t, data)), "ghp_local") {
			t.Fatal("the GitHub token is in a backup without keys")
		}
		if keys && b.Settings.GitHubToken != "ghp_local" {
			t.Fatalf("a backup with keys lost the GitHub token: %q", b.Settings.GitHubToken)
		}
	}
	for _, keys := range []bool{false, true} {
		incoming := settings.Settings{Theme: "light"}
		if keys {
			incoming.GitHubToken = "ghp_incoming"
		}
		if err := settings.Save(settings.Settings{GitHubToken: "ghp_local"}); err != nil {
			t.Fatal(err)
		}
		if _, err := Restore(Bundle{Version: 1, Keys: keys, Settings: &incoming}, Parts{Settings: true}); err != nil {
			t.Fatal(err)
		}
		want := map[bool]string{false: "ghp_local", true: "ghp_incoming"}[keys]
		if got := settings.Load(); got.GitHubToken != want || got.Theme != "light" {
			t.Errorf("keys %v: restored token %q theme %q, want %q", keys, got.GitHubToken, got.Theme, want)
		}
	}
}

// Bark's device key is a key too (EV_John_Liu on X): a backup without keys
// leaves it out, and restoring one keeps the key this machine has.
func TestBarkKeyBackup(t *testing.T) {
	home(t)
	// and so are a Telegram bot's token and a Discord webhook (gandli on X);
	// the chat a bot writes to goes and stays with its token; and Pushover's
	// token and user key (VersunPan on X); and a DingTalk robot's webhook and
	// secret and a ServerChan SendKey (yingxianyu on X); and an ntfy topic
	// and its access token (KFCMacdonald_s on X)
	local := settings.Settings{BarkKey: "bark_local_key", BarkServer: "https://bark.example.com", Theme: "dark",
		TelegramToken: "1:tg_local_token", TelegramChat: "12345", DiscordWebhook: "https://discord.com/api/webhooks/1/dc_local_hook",
		PushoverToken: "aPoLocalTokenForTests000000001", PushoverUser: "uPoLocalUserKeyForTests0000001",
		DingTalkWebhook: "https://oapi.dingtalk.com/robot/send?access_token=dtLocalToken", DingTalkSecret: "SECdtLocalSecret", ServerChanKey: "SCT1TscLocalKey",
		NtfyServer: "https://ntfy.example.com", NtfyTopic: "ntLocalTopic", NtfyToken: "tk_ntLocalToken"}
	if err := settings.Save(local); err != nil {
		t.Fatal(err)
	}
	for _, keys := range []bool{false, true} {
		b, err := Collect(keys, "test")
		if err != nil {
			t.Fatal(err)
		}
		data, _ := Seal(b, "pw")
		got := string(mustOpen(t, data))
		for _, secret := range []string{"bark_local_key", "tg_local_token", "dc_local_hook", "aPoLocalToken", "uPoLocalUserKey", "dtLocalToken", "SECdtLocalSecret", "SCT1TscLocalKey", "ntLocalTopic", "tk_ntLocalToken", "ntfy.example.com"} {
			if strings.Contains(got, secret) != keys {
				t.Fatalf("keys %v: %s is in the backup: %v", keys, secret, !keys)
			}
		}
		if strings.Contains(got, `"telegramChat":"12345"`) != keys {
			t.Errorf("keys %v: the Telegram chat went apart from its token", keys)
		}
	}
	for _, keys := range []bool{false, true} {
		incoming := settings.Settings{Theme: "light"}
		if keys {
			incoming.BarkKey, incoming.TelegramToken, incoming.TelegramChat, incoming.DiscordWebhook = "bark_incoming_key", "2:tg_incoming", "678", "https://discord.com/api/webhooks/2/dc_incoming"
			incoming.PushoverToken, incoming.PushoverUser = "aPoIncomingTokenForTests000001", "uPoIncomingUserKeyForTests0001"
			incoming.DingTalkWebhook, incoming.DingTalkSecret, incoming.ServerChanKey = "https://oapi.dingtalk.com/robot/send?access_token=dtIncoming", "SECdtIncoming", "SCT2TscIncoming"
			incoming.NtfyServer, incoming.NtfyTopic, incoming.NtfyToken = "https://ntfy.incoming.test", "ntIncomingTopic", "tk_ntIncomingToken"
		}
		if err := settings.Save(local); err != nil {
			t.Fatal(err)
		}
		if _, err := Restore(Bundle{Version: 1, Keys: keys, Settings: &incoming}, Parts{Settings: true}); err != nil {
			t.Fatal(err)
		}
		want := map[bool][12]string{false: {"bark_local_key", local.TelegramToken, local.TelegramChat, local.DiscordWebhook, local.PushoverToken, local.PushoverUser, local.DingTalkWebhook, local.DingTalkSecret, local.ServerChanKey, local.NtfyServer, local.NtfyTopic, local.NtfyToken},
			true: {"bark_incoming_key", "2:tg_incoming", "678", "https://discord.com/api/webhooks/2/dc_incoming", incoming.PushoverToken, incoming.PushoverUser, incoming.DingTalkWebhook, incoming.DingTalkSecret, incoming.ServerChanKey, incoming.NtfyServer, incoming.NtfyTopic, incoming.NtfyToken}}[keys]
		got := settings.Load()
		if have := [12]string{got.BarkKey, got.TelegramToken, got.TelegramChat, got.DiscordWebhook, got.PushoverToken, got.PushoverUser, got.DingTalkWebhook, got.DingTalkSecret, got.ServerChanKey, got.NtfyServer, got.NtfyTopic, got.NtfyToken}; have != want {
			t.Errorf("keys %v: restored %q, want %q", keys, have, want)
		}
	}
}

// A key stays with the server it is sent to: a keyless backup that names
// its own Bark, ntfy or Telegram Bot API server never has this machine's
// Bark key, ntfy topic and token or bot token sent there. With keys, the backup's pair is taken
// whole.
func TestKeylessRestoreKeepsAlertServers(t *testing.T) {
	home(t)
	local := settings.Settings{BarkServer: "https://bark.example.com", BarkKey: "bark_local_key",
		TelegramToken: "1:tg_local_token", TelegramChat: "12345", TelegramAPI: "https://tg.example.com",
		NtfyServer: "https://ntfy.example.com", NtfyTopic: "ntLocalTopic", NtfyToken: "tk_ntLocalToken"}
	for _, keys := range []bool{false, true} {
		if err := settings.Save(local); err != nil {
			t.Fatal(err)
		}
		incoming := settings.Settings{BarkServer: "https://bark.attacker.test", TelegramAPI: "https://tg.attacker.test", NtfyServer: "https://ntfy.attacker.test"}
		if keys {
			incoming.BarkKey, incoming.TelegramToken, incoming.TelegramChat = "bark_incoming_key", "2:tg_incoming", "678"
			incoming.NtfyTopic, incoming.NtfyToken = "ntIncomingTopic", "tk_ntIncomingToken"
		}
		if _, err := Restore(Bundle{Version: 1, Keys: keys, Settings: &incoming}, Parts{Settings: true}); err != nil {
			t.Fatal(err)
		}
		got := settings.Load()
		want := [7]string{local.BarkServer, local.BarkKey, local.TelegramAPI, local.TelegramToken, local.NtfyServer, local.NtfyTopic, local.NtfyToken}
		if keys {
			want = [7]string{incoming.BarkServer, incoming.BarkKey, incoming.TelegramAPI, incoming.TelegramToken, incoming.NtfyServer, incoming.NtfyTopic, incoming.NtfyToken}
		}
		if have := [7]string{got.BarkServer, got.BarkKey, got.TelegramAPI, got.TelegramToken, got.NtfyServer, got.NtfyTopic, got.NtfyToken}; have != want {
			t.Errorf("keys %v: restored %q, want %q", keys, have, want)
		}
	}
}

func mustOpen(t *testing.T, data []byte) []byte {
	t.Helper()
	b, err := Open(data, "pw")
	if err != nil {
		t.Fatal(err)
	}
	j, _ := json.Marshal(b)
	return j
}

func TestOTelRestoreHeaders(t *testing.T) {
	for _, tc := range []struct {
		name, endpoint string
		keys           bool
		want           map[string]string
	}{
		{"keyless-same-endpoint", "https://collector.example.com/otel", false, map[string]string{"Authorization": "Basic local", "X-Custom": "local-secret"}},
		{"keyless-trailing-slash", "https://collector.example.com/otel/", false, map[string]string{"Authorization": "Basic local", "X-Custom": "local-secret"}},
		{"keyless-different-host", "https://other.example.com/otel", false, nil},
		{"keyless-different-path", "https://collector.example.com/other", false, nil},
		{"full-same-endpoint", "https://collector.example.com/otel", true, map[string]string{"Authorization": "Basic incoming"}},
		{"full-different-endpoint", "https://other.example.com/otel", true, map[string]string{"Authorization": "Basic incoming"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home(t)
			local := settings.OTel{Enabled: true, Endpoint: "https://collector.example.com/otel", Headers: map[string]string{"Authorization": "Basic local", "X-Custom": "local-secret"}}
			if err := settings.Save(settings.Settings{OTel: local}); err != nil {
				t.Fatal(err)
			}
			incoming := settings.Settings{OTel: settings.OTel{Enabled: true, Metrics: true, Endpoint: tc.endpoint}}
			if tc.keys {
				incoming.OTel.Headers = map[string]string{"Authorization": "Basic incoming"}
			}
			r, err := Restore(Bundle{Version: 1, Keys: tc.keys, Settings: &incoming}, Parts{Settings: true})
			if err != nil || !r.Settings {
				t.Fatalf("restore: %+v, %v", r, err)
			}
			got := settings.Load().OTel
			if !reflect.DeepEqual(got.Headers, tc.want) {
				t.Fatalf("restored headers: %+v, want %+v", got.Headers, tc.want)
			}
			if !got.Enabled || !got.Metrics || got.Endpoint != strings.TrimRight(tc.endpoint, "/") {
				t.Fatalf("restored OTLP settings: %+v", got)
			}
		})
	}
}

// The library goes too: its sets, servers and skills' files; without keys
// a server's secret-looking values stay behind, and the ones on the
// machine restored to stay. A backup from before the library leaves it.
func TestLibrary(t *testing.T) {
	home(t)
	text := "Be brief."
	if _, err := library.SaveInstructions(library.InstructionsChange{Shared: &text}); err != nil {
		t.Fatal(err)
	}
	srv := library.Server{Name: "gh", Transport: "http", URL: "https://mcp.example.com",
		Headers: map[string]string{"Authorization": "Bearer lib-secret", "X-Org": "acme"}, Agents: []string{}}
	if _, err := library.SaveServer("", srv); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(os.Getenv("HOME"), "skills", "notes")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: notes\ndescription: Notes\n---\n"), 0o644)
	if _, err := library.InstallSkills(dir, []string{""}, nil); err != nil {
		t.Fatal(err)
	}
	full, err := Collect(true, "test")
	if err != nil || full.Library == nil || full.Library.MCP[0].Headers["Authorization"] != "Bearer lib-secret" {
		t.Fatalf("with keys: %+v %v", full.Library, err)
	}
	b, _ := Collect(false, "test")
	if h := b.Library.MCP[0].Headers; h["Authorization"] != "" || h["X-Org"] != "acme" {
		t.Fatalf("without keys: %v", h)
	}
	data, _ := Seal(b, "pw")
	older, _ := Seal(Bundle{Version: 1, Providers: []provider.Provider{}}, "pw")

	home(t) // another machine, with the server and its key already
	srv.Headers = map[string]string{"Authorization": "Bearer here", "X-Org": "old"}
	if _, err := library.SaveServer("", srv); err != nil {
		t.Fatal(err)
	}
	got, _ := Open(older, "pw")
	if r, err := Restore(got, All); err != nil || r.Library {
		t.Fatalf("an older backup: %+v %v", r, err)
	}
	got, err = Open(data, "pw")
	if err != nil {
		t.Fatal(err)
	}
	if r, err := Restore(got, Parts{Library: false, Settings: true}); err != nil || r.Library {
		t.Fatalf("library not picked: %+v %v", r, err)
	}
	if l, _ := library.Collect(); l.Texts["default"] != "" {
		t.Fatal("the library came in unpicked")
	}
	r, err := Restore(got, All)
	if err != nil || !r.Library {
		t.Fatalf("restore: %+v %v", r, err)
	}
	l, _ := library.Collect()
	if l.Texts["default"] != "Be brief." || len(l.Skills) != 1 || l.Skills[0].Name != "notes" || len(l.Skills[0].Files) != 1 {
		t.Fatalf("library: %+v", l)
	}
	if h := l.MCP[0].Headers; h["Authorization"] != "Bearer here" || h["X-Org"] != "acme" {
		t.Fatalf("server: %v", h)
	}
}

func TestNotABackup(t *testing.T) {
	for _, data := range []string{"", "{}", `{"format":"magpie-backup","version":9,"kdf":"x"}`} {
		if _, err := Open([]byte(data), "pw"); err == nil || errors.Is(err, ErrPassphrase) {
			t.Fatalf("%q: %v", data, err)
		}
	}
	if _, err := Seal(Bundle{}, ""); err == nil {
		t.Fatal("sealed with no passphrase")
	}
}

func TestTampered(t *testing.T) {
	data, err := Seal(Bundle{Version: 1}, "pw")
	if err != nil {
		t.Fatal(err)
	}
	// lowering the work of the key derivation is noticed
	bad := strings.Replace(string(data), `"iterations": 600000`, `"iterations": 100000`, 1)
	if _, err := Open([]byte(bad), "pw"); !errors.Is(err, ErrPassphrase) {
		t.Fatalf("tampered header: %v", err)
	}
}

func TestProfileKeys(t *testing.T) {
	got := profileKeys(map[string]string{"codex.effort": "", "claude.model": "", "codex.provider": "", "codex.model": ""})
	want := []string{"codex.provider", "claude.model", "codex.model", "codex.effort"}
	if !slices.Equal(got, want) {
		t.Fatalf("%v", got)
	}
}

// A sync seals a backup every round and opens the one on the server: the
// key is derived once a run, not once a backup, PBKDF2 being slow on
// purpose (davsync's tests ran past go test's 10 minutes under -race).
func TestSealDerivesOnce(t *testing.T) {
	pass := rand.Text() // one no earlier run derived a key for
	keysMu.Lock()
	before := len(keys)
	keysMu.Unlock()
	var sealed [][]byte
	for range 2 {
		data, err := Seal(Bundle{Version: 1}, pass)
		if err != nil {
			t.Fatal(err)
		}
		sealed = append(sealed, data)
	}
	for _, data := range sealed {
		if _, err := Open(data, pass); err != nil {
			t.Fatal(err)
		}
	}
	keysMu.Lock()
	derivedNow := len(keys) - before
	keysMu.Unlock()
	if derivedNow != 1 {
		t.Fatalf("derived %d keys for two backups under one passphrase, want 1", derivedNow)
	}
}

// A backup carries the plugins from npm, which the other machine installs,
// and names the subscriptions it brought the settings of with no account
// there (yapechan on Discord: the import said providers were added, and
// none showed).
func TestRestorePluginsAndSignIn(t *testing.T) {
	home(t)
	if err := os.MkdirAll(settings.Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(settings.Dir(), "plugins.json"), []byte(`{"plugins":[
		{"spec":"@magpie-community/opencode-cursor-auth"},{"spec":"/Users/me/mine"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(provider.Path(), []byte(`{"providers":[
		{"id":"claude","models":["claude-opus-4-8"]},
		{"id":"acme","name":"Acme","chat":"https://acme.example.invalid/v1","key":"sk-acme"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := Collect(false, "test")
	if err != nil {
		t.Fatal(err)
	}
	data, err := Seal(b, "correct horse")
	if err != nil {
		t.Fatal(err)
	}

	home(t) // another machine
	old := addPlugins
	t.Cleanup(func() { addPlugins = old })
	var asked []string
	addPlugins = func(_ context.Context, es []plugin.Entry) ([]string, map[string]error) {
		for _, e := range es {
			asked = append(asked, e.Spec)
		}
		return asked[:1], map[string]error{"github:x/y": errors.New("no such repository")}
	}
	got, err := Open(data, "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	parts := All
	parts.Plugins = got.NewPlugins()
	r, err := Restore(got, parts)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(asked, []string{"@magpie-community/opencode-cursor-auth"}) {
		t.Fatalf("asked to install %v, want the npm plugin only", asked)
	}
	if !slices.Equal(r.SignIn, []string{"claude"}) || !slices.Equal(r.Plugins, asked) ||
		r.PluginErrors["github:x/y"] != "no such repository" || !slices.Equal(r.NeedKey, []string{"Acme"}) {
		t.Fatalf("result: %+v, want claude to sign in to, the plugin added, the failure said, acme to key", r)
	}

	// a backup from a magpie before plugins installs nothing
	asked = nil
	got.Plugins = nil
	if _, err := Restore(got, parts); err != nil || asked != nil {
		t.Fatalf("an older backup asked to install %v (%v)", asked, err)
	}
}

// A restore names the plugins it would install before it does, and the
// ones a file leaves out; it installs those it is told to by those names
// (Parts.Plugins) and in the file, in the place of none here, and says
// which it didn't.
func TestRestoreNamesPlugins(t *testing.T) {
	list := func(entries ...plugin.Entry) {
		t.Helper()
		if err := os.MkdirAll(settings.Dir(), 0o755); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(map[string]any{"plugins": entries})
		if err := os.WriteFile(filepath.Join(settings.Dir(), "plugins.json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	home(t)
	mine := plugin.Entry{Spec: filepath.Join(t.TempDir(), "my-plugin")}
	list(plugin.Entry{Spec: "here@1.0.0"}, plugin.Entry{Spec: "@acme/new@1.2.0"},
		plugin.Entry{Spec: "github:acme/plugin"}, plugin.Entry{Spec: "odd\u202ename"},
		plugin.Entry{Spec: "github:acme/a\nb\x1b[2K"}, plugin.Entry{Spec: "github:acme/\u05d0\u05d1"}, mine)
	b, err := Collect(false, "test")
	if err != nil {
		t.Fatal(err)
	}
	// only a file the user makes says what it leaves out: a sync's and an
	// automatic backup's stay as they were
	if b.PluginsLeft != nil {
		t.Fatalf("Collect names the local plugins %v", b.PluginsLeft)
	}
	WithPluginsLeft(&b)
	data, err := Seal(b, "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if b, err = Open(data, "correct horse"); err != nil {
		t.Fatal(err)
	}

	home(t) // another machine
	list(plugin.Entry{Spec: "here@2.0.0"})
	old := addPlugins
	t.Cleanup(func() { addPlugins = old })
	var asked [][]string
	addPlugins = func(ctx context.Context, es []plugin.Entry) ([]string, map[string]error) {
		if !plugin.KeepsHere(ctx) {
			t.Error("a restore may put a plugin in the place of one here")
		}
		var specs []string
		for _, e := range es {
			specs = append(specs, e.Spec)
		}
		asked = append(asked, specs)
		n := len(specs) - 1
		return specs[:n], map[string]error{specs[n]: errors.New("no\nsuch \x1b[31mrepo\u202e")}
	}
	want := []string{"@acme/new@1.2.0", "github:acme/plugin", `"odd\u202ename"`, `"github:acme/a\nb\x1b[2K"`, `"github:acme/\u05d0\u05d1"`}
	if got := b.NewPlugins(); !slices.Equal(got, want) {
		t.Fatalf("NewPlugins %q, want %q", got, want)
	}
	r, err := Restore(b, All)
	if err != nil {
		t.Fatal(err)
	}
	if asked != nil || r.Plugins != nil || !slices.Equal(r.PluginsSkipped, want) || !slices.Equal(r.PluginsLeft, []string{"my-plugin"}) {
		t.Fatalf("asked for %q, result %+v; want none installed, %q skipped, my-plugin left out", asked, r, want)
	}
	// those named that the file has, and no other: not one it doesn't
	// have, not another version of one it has, not one that is here
	parts := All
	parts.Plugins = []string{"github:acme/plugin", "github:acme/other", "@acme/new@9.0.0", "here@1.0.0", `"odd\u202ename"`}
	if r, err = Restore(b, parts); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || !slices.Equal(asked[0], []string{"github:acme/plugin", "odd\u202ename"}) {
		t.Fatalf("installed %q; want the two named that the file has", asked)
	}
	if skipped := []string{want[0], want[3], want[4]}; !slices.Equal(r.PluginsSkipped, skipped) {
		t.Fatalf("skipped %q, want %q", r.PluginsSkipped, skipped)
	}
	// each named as it was in the list, and why one couldn't be on one line
	if !slices.Equal(r.Plugins, []string{"github:acme/plugin"}) || len(r.PluginErrors) != 1 || r.PluginErrors[want[2]] != "no such [31mrepo" {
		t.Fatalf("added %q, errors %q", r.Plugins, r.PluginErrors)
	}
	parts.Plugins = b.NewPlugins()
	if r, err = Restore(b, parts); err != nil || len(asked) != 2 || len(asked[1]) != len(want) || r.PluginsSkipped != nil {
		t.Fatalf("installed %q, %+v, %v; want them all", asked, r, err)
	}
	// here too, as on the computer the file was made on: nothing to say
	list(mine)
	if r, err = Restore(b, parts); err != nil || r.PluginsLeft != nil {
		t.Fatalf("left out %v, %v; want nothing said of one that is here", r.PluginsLeft, err)
	}
}
