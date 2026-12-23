package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
)

const voiceSignedIn = `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`

// voiceOlderConfig is Codex's config.toml as a magpie before this one left
// it on the Windows desktop of someone signed in with ChatGPT, on "magpie
// API" (xiax0603 on X): the two lines they took out for voice to work,
// model_provider = "magpie" and experimental_bearer_token = "magpie", in
// magpie's own table, beside what Codex keeps in it on Windows.
const voiceOlderConfig = "model = \"fake/m1\"\n" +
	"model_provider = \"magpie\"\n" +
	"model_catalog_json = 'C:\\Users\\xiax\\.codex\\magpie-models.json'\n" +
	"notify = ['C:\\Users\\xiax\\AppData\\Local\\OpenAI\\Codex\\bin\\notify.exe', \"turn-ended\"]\n\n" +
	"[windows]\nsandbox = \"elevated\"\n\n" +
	"[projects.'c:\\users\\xiax\\code']\ntrust_level = \"trusted\"\n\n" +
	"[model_providers.magpie]\nname = \"magpie\"\nbase_url = \"http://127.0.0.1:3425/v1\"\nwire_api = \"responses\"\n" +
	"requires_openai_auth = true\nexperimental_bearer_token = \"magpie\"\n" +
	"http_headers = { \"x-openai-actor-authorization\" = \"magpie\" }\n"

// codexJoins is the address Codex joins a voice call at, for the base in
// its config: normalize_realtime_path and the call's id, as
// codex-rs/codex-api/src/endpoint/realtime_websocket/methods.rs has them
// in rust-v0.163.0 to 0.181.0-alpha.3.
func codexJoins(base string, v3 bool) string {
	scheme, rest, _ := strings.Cut(base, "://")
	host, path, _ := strings.Cut(rest, "/")
	path = "/" + path
	ws := map[string]string{"http": "ws", "https": "wss"}[scheme]
	if v3 {
		switch {
		case path == "/" || path == "/v1" || path == "/v1/":
			path = "/v1/live"
		case strings.HasSuffix(strings.TrimSuffix(path, "/"), "/realtime"):
			path = strings.TrimSuffix(strings.TrimSuffix(path, "/"), "/realtime") + "/live"
		}
		return ws + "://" + host + strings.TrimSuffix(path, "/") + "/rtc_1"
	}
	switch {
	case path == "/":
		path = "/v1/realtime"
	case strings.HasSuffix(path, "/realtime"):
	case strings.HasSuffix(path, "/realtime/"):
		path = strings.TrimSuffix(path, "/")
	case strings.HasSuffix(path, "/v1"):
		path += "/realtime"
	case strings.HasSuffix(path, "/v1/"):
		path += "realtime"
	}
	return ws + "://" + host + path + "?intent=quicksilver&call_id=rtc_1"
}

func voiceBaseOf(cfg string) string {
	for _, l := range strings.Split(cfg, "\n") {
		if strings.HasPrefix(l, "[") {
			break
		}
		if k, v, ok := strings.Cut(l, "="); ok && strings.TrimSpace(k) == codexVoiceKey {
			return strings.Trim(strings.TrimSpace(v), `"`)
		}
	}
	return ""
}

// Someone already on magpie, whose config an older one wrote, has voice
// calls joined through magpie by its next look at the config, with no
// reconnect and nothing else of theirs touched, and the lines go with
// Disconnect.
func TestCodexVoiceReachesAConfigFromBefore(t *testing.T) {
	t.Setenv("MAGPIE_ADDR", "")
	home, read := codexHome(t, voiceSignedIn, voiceOlderConfig)
	cx := codex(home)
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	cfg := read()
	if got, want := voiceBaseOf(cfg), "http://127.0.0.1:3425/v1/realtime"; got != want {
		t.Fatalf("%s = %q, want %q:\n%s", codexVoiceKey, got, want, cfg)
	}
	for _, kept := range []string{
		`model_provider = "magpie"`, `experimental_bearer_token = "magpie"`, `sandbox = "elevated"`,
		`[projects.'c:\users\xiax\code']`, `notify = ['C:\Users\xiax\AppData\Local\OpenAI\Codex\bin\notify.exe', "turn-ended"]`,
	} {
		if !strings.Contains(cfg, kept) {
			t.Errorf("%q is gone:\n%s", kept, cfg)
		}
	}
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if again := read(); again != cfg {
		t.Errorf("a second look wrote again:\n%s", again)
	}
	if err := codex(home).Disconnect(); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); strings.Contains(cfg, codexVoiceKey) || strings.Contains(cfg, "127.0.0.1") {
		t.Errorf("left after Disconnect:\n%s", cfg)
	}
	if err := codex(home).Sync(); err != nil {
		t.Fatal(err)
	}
	if m := stashShared()[codexVoiceMark]; m != "" {
		t.Errorf("the mark outlived the line: %q", m)
	}
}

// The address magpie writes is one Codex turns into the gateway's own two,
// with the local key in front of them and without.
func TestCodexVoiceAddressAsCodexReadsIt(t *testing.T) {
	t.Setenv("MAGPIE_ADDR", "")
	home, read := codexHome(t, voiceSignedIn, "")
	cx := codex(home)
	if err := cx.Field("login").Set("api"); err != nil {
		t.Fatal(err)
	}
	if err := cx.Fields[0].Set("fake/m1"); err != nil {
		t.Fatal(err)
	}
	joins := func(before string) {
		t.Helper()
		base := voiceBaseOf(read())
		at := "ws://127.0.0.1:3425" + before + "/v1"
		if got, want := codexJoins(base, true), at+"/live/rtc_1"; got != want {
			t.Errorf("V3 joins at %s, want %s", got, want)
		}
		if got, want := codexJoins(base, false), at+"/realtime?intent=quicksilver&call_id=rtc_1"; got != want {
			t.Errorf("V1 joins at %s, want %s", got, want)
		}
	}
	joins("")
	if err := settings.SetLocalKey(true); err != nil {
		t.Fatal(err)
	}
	if err := codex(home).Sync(); err != nil {
		t.Fatal(err)
	}
	key := gateway.LocalKeyMade()
	if key == "" {
		t.Fatal("no local key made")
	}
	joins("/" + key)
	if err := settings.SetLocalKey(false); err != nil {
		t.Fatal(err)
	}
	if err := codex(home).Sync(); err != nil {
		t.Fatal(err)
	}
	joins("")
	// as Settings turns it on and off, setting every agent again
	for _, on := range []bool{true, false} {
		if again, err := SetKeyHere(on); err != nil || again != nil {
			t.Fatal(err, again)
		}
		if on {
			joins("/" + gateway.LocalKeyMade())
		} else {
			joins("")
		}
	}
	// the gateway on another port
	setPort(t, 3591)
	if err := codex(home).Sync(); err != nil {
		t.Fatal(err)
	}
	if got, want := voiceBaseOf(read()), gateway.URL()+"/v1/realtime"; got != want || !strings.Contains(got, ":3591/") {
		t.Errorf("after the port changed: %q, want %q", got, want)
	}
}

// Beside the sign-in Codex signs its voice calls itself, at OpenAI, which
// works: nothing is written there, and what "magpie API" wrote goes as the
// user moves to it.
func TestCodexVoiceOnlyAsTheProvider(t *testing.T) {
	t.Setenv("MAGPIE_ADDR", "")
	home, read := codexHome(t, voiceSignedIn, "")
	cx := codex(home)
	if err := cx.Fields[0].Set("fake/m1"); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); !strings.Contains(cfg, "openai_base_url") || strings.Contains(cfg, codexVoiceKey) {
		t.Fatalf("beside the sign-in:\n%s", cfg)
	}
	if err := codex(home).Field("login").Set("api"); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); !strings.Contains(cfg, `model_provider = "magpie"`) || voiceBaseOf(cfg) == "" {
		t.Fatalf("on magpie API:\n%s", cfg)
	}
	if err := codex(home).Field("login").Set("chatgpt"); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); strings.Contains(cfg, `model_provider = "magpie"`) || strings.Contains(cfg, codexVoiceKey) {
		t.Fatalf("back beside the sign-in:\n%s", cfg)
	}
}

// A value of the user's own stays: one there before magpie, one they
// changed magpie's to, and through Disconnect.
func TestCodexVoiceKeepsTheUsersOwn(t *testing.T) {
	t.Setenv("MAGPIE_ADDR", "")
	const own = `experimental_realtime_ws_base_url = "wss://voice.example/v1"`
	home, read := codexHome(t, voiceSignedIn, own+"\n"+voiceOlderConfig)
	keeps := func(when string) {
		t.Helper()
		if cfg := read(); strings.Count(cfg, codexVoiceKey) != 1 || !strings.Contains(cfg, own) {
			t.Fatalf("%s:\n%s", when, cfg)
		}
	}
	if err := codex(home).Sync(); err != nil {
		t.Fatal(err)
	}
	keeps("after a look at the config")
	if err := codex(home).Disconnect(); err != nil {
		t.Fatal(err)
	}
	keeps("after Disconnect")

	path := filepath.Join(home, ".codex", "config.toml")
	if err := os.WriteFile(path, []byte(voiceOlderConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := codex(home).Sync(); err != nil {
		t.Fatal(err)
	}
	if voiceBaseOf(read()) == "" {
		t.Fatalf("nothing written:\n%s", read())
	}
	if err := edit.SetTOMLTop(path, edit.KV{Path: codexVoiceKey, Value: "wss://voice.example/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := codex(home).Sync(); err != nil {
		t.Fatal(err)
	}
	keeps("changed by the user")
	if err := codex(home).Disconnect(); err != nil {
		t.Fatal(err)
	}
	keeps("changed by the user, after Disconnect")
}

// A Codex that reaches the gateway over the network isn't sent to it for
// voice, which the gateway refuses it; one in a distro on Windows'
// loopback is. A value written while it was on loopback goes.
func TestCodexVoiceNotFromAnotherMachine(t *testing.T) {
	t.Setenv("MAGPIE_ADDR", "")
	home, _ := codexHome(t, voiceSignedIn, voiceOlderConfig)
	path := filepath.Join(home, ".codex", "config.toml")
	gw := "http://127.0.0.1:3425"
	at := place{home: home, id: "codex-wsl-Ubuntu", base: func() string { return gw }}
	if err := codexVoiceSync(at, path, true); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetTOMLTop(path, codexVoiceKey); v != gw+"/v1/realtime" {
		t.Fatalf("on loopback: %q", v)
	}
	gw = "http://172.28.0.1:3425"
	if err := codexVoiceSync(at, path, true); err != nil {
		t.Fatal(err)
	}
	if v, set := edit.GetTOMLTop(path, codexVoiceKey); set {
		t.Fatalf("over the network: %q", v)
	}
}

// Marks gone with magpie's own files, uninstall still takes the line out,
// by its being magpie's gateway, and leaves one that isn't.
func TestCodexVoiceLeftoverGoes(t *testing.T) {
	t.Setenv("MAGPIE_ADDR", "")
	for v, goes := range map[string]bool{
		"http://127.0.0.1:3425/v1/realtime":                                       true,
		"http://127.0.0.1:3425/local-" + strings.Repeat("a", 32) + "/v1/realtime": gateway.LocalKeySegment("local-" + strings.Repeat("a", 32)),
		"http://127.0.0.1:3425/other/v1/realtime":                                 false,
		"http://127.0.0.1:9999/v1/realtime":                                       false,
		"wss://voice.example/v1":                                                  false,
	} {
		home, read := codexHome(t, voiceSignedIn, codexVoiceKey+" = \""+v+"\"\n"+voiceOlderConfig)
		if _, err := codex(home).TakeLeftovers(); err != nil {
			t.Fatal(err)
		}
		if cfg := read(); strings.Contains(cfg, codexVoiceKey) == goes {
			t.Errorf("%s: taken out %v, want %v:\n%s", v, !goes, goes, cfg)
		}
	}
}

// codex -p magpie, the profile file: the line is in the profile, never in
// config.toml, and a value of the user's own there is the one Codex takes.
func TestCodexVoiceInTheProfile(t *testing.T) {
	t.Setenv("MAGPIE_ADDR", "")
	const mine = "model = \"gpt-5.5\"\n"
	home, read := codexHome(t, voiceSignedIn, mine)
	if err := codex(home).Field("scope").Set("profile"); err != nil {
		t.Fatal(err)
	}
	cx := codex(home)
	if err := cx.Apply("model", "fake/m1"); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetTOMLTop(cx.Path, codexVoiceKey); v != "http://127.0.0.1:3425/v1/realtime" {
		t.Fatalf("the profile has %q", v)
	}
	if read() != mine {
		t.Fatalf("config.toml changed:\n%s", read())
	}
	// a profile from an older magpie
	if err := edit.DelTOMLTop(cx.Path, codexVoiceKey); err != nil {
		t.Fatal(err)
	}
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetTOMLTop(cx.Path, codexVoiceKey); v == "" {
		t.Fatal("not written to a profile from before")
	}
	own := filepath.Join(home, ".codex", "config.toml")
	if err := edit.SetTOMLTop(own, edit.KV{Path: codexVoiceKey, Value: "wss://voice.example/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if v, set := edit.GetTOMLTop(cx.Path, codexVoiceKey); set {
		t.Fatalf("over the user's own: %q", v)
	}
	if err := cx.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetTOMLTop(own, codexVoiceKey); v != "wss://voice.example/v1" {
		t.Fatalf("the user's own became %q", v)
	}
}

// A config put back as it was by something that failed after the line was
// taken out still has it as magpie's, and the next look takes it out.
func TestCodexVoiceTakenOutAfterARollback(t *testing.T) {
	t.Setenv("MAGPIE_ADDR", "")
	home, read := codexHome(t, voiceSignedIn, voiceOlderConfig)
	path := filepath.Join(home, ".codex", "config.toml")
	at := here(home)
	if err := codexVoiceSync(at, path, true); err != nil {
		t.Fatal(err)
	}
	err := edit.Atomically(func() error {
		if err := codexVoiceSync(at, path, false); err != nil {
			return err
		}
		return os.ErrInvalid
	}, path)
	if err == nil || voiceBaseOf(read()) == "" {
		t.Fatalf("not put back (%v):\n%s", err, read())
	}
	if err := codexVoiceSync(at, path, false); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); strings.Contains(cfg, codexVoiceKey) {
		t.Fatalf("magpie's line reads as the user's:\n%s", cfg)
	}
}
