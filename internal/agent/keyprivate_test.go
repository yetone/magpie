package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// opened makes p as an older magpie left it, open to the computer's other
// accounts.
func opened(t *testing.T, p string) {
	t.Helper()
	if err := os.Chmod(p, 0o644); err != nil {
		t.Fatal(err)
	}
}

// Gemini CLI's own .env, which magpie writes the user's Google key into, is
// the user's alone to read: as it is written, and, one an older magpie
// wrote, as a start goes over the agents' files, with no key to the gateway
// asked for either. One with a key magpie doesn't have is the user's own
// business.
func TestGeminiKeyFileIsTheUsersAlone(t *testing.T) {
	syncHome(t)
	if err := provider.Save(provider.Provider{ID: "google", Name: "Google", Chat: "https://generativelanguage.googleapis.com/v1beta/openai", Key: "AIza-saved-in-magpie"}); err != nil {
		t.Fatal(err)
	}
	home := testenv.OtherDrive(t)
	env := filepath.Join(home, ".gemini", ".env")
	writeFile(t, filepath.Join(home, ".gemini", "settings.json"), geminiOwnSettings)
	writeFile(t, env, geminiOwnEnv)
	opened(t, env)
	a := gemini(home)
	keepKeysPrivate([]*Agent{a})
	if fi, err := os.Stat(env); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o644 {
		t.Errorf("the user's own .env is %v %v, want 644", fi, err)
	}
	if err := a.Apply("provider", "api-key"); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetEnvFile(env, "GEMINI_API_KEY"); v != "AIza-saved-in-magpie" {
		t.Fatalf(".env has %q:\n%s", v, readFile(env))
	}
	testenv.OnlyMine(t, env)
	if runtime.GOOS == "windows" {
		return // opened there is by permissions, which Chmod doesn't give
	}
	opened(t, env)
	keepKeysPrivate([]*Agent{gemini(home)})
	testenv.OnlyMine(t, env)
}

// The sharing key is a secret as the local key is, and one whose text the
// user chose has nothing in it that tells it from any other: an agent sent
// to the gateway's address on the network is given it, in a file that is
// the user's alone.
func TestChosenSharingKeyFilesAreTheUsersAlone(t *testing.T) {
	const own = "a-word-of-my-own"
	codexHome(t, "", "")
	if KeyIsSecret() {
		t.Error("with nothing shared the gateway's key is no secret")
	}
	if err := access.ConfigureLAN(true, false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { access.ConfigureLAN(false, false) })
	if KeyIsSecret() {
		t.Error("the agents of this computer are on loopback, where no key is asked")
	}
	keys, err := access.List()
	if err != nil || len(keys) != 1 {
		t.Fatal(keys, err)
	}
	if _, err := access.Update("rotate-key", access.Change{Key: keys[0].ID, Secret: own}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MAGPIE_ADDR", "172.23.80.1:3425")
	if k := keyAt(gateway.URL()); k != own {
		t.Fatalf("the agents are given %q", k)
	}
	if !KeyIsSecret() {
		t.Error("the sharing key is no secret")
	}
	p := filepath.Join(testenv.OtherDrive(t), "config.json")
	if err := os.WriteFile(p, []byte(`{"key":"`+own+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	keepKeysPrivate([]*Agent{{ID: "x", Path: p}})
	testenv.OnlyMine(t, p)
}
