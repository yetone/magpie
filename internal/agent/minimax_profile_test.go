package agent

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// workersConfig is a profile's own config.yaml: another default model,
// permissions of its own, and a provider the user added there.
const workersConfig = `# the ACP workers
defaultModel: minimax/MiniMax-M3.1-Flash # cheap
permission:
  mode: yolo
custom_provider:
  team:
    name: team
    kind: custom
    enabled: true
    api: openai-completions
    options:
      apiKey: sk-team
      baseURL: https://team.example.test/v1
      authMode: api-key
    models:
      worker-1:
        limit:
          context: 100000
`

// miniMaxProfileHome is miniMaxHome with two profiles: acp-workers, which
// has a config.yaml, and lab, which mcode made and never wrote one in.
func miniMaxProfileHome(t *testing.T) (home, def, workers, lab string) {
	t.Helper()
	home, def = miniMaxHome(t)
	t.Setenv("MAVIS_DATA_DIR", "")
	workers = filepath.Join(home, ".minimax-acp-workers", "config.yaml")
	writeFile(t, workers, workersConfig)
	lab = filepath.Join(home, ".minimax-lab", "config.yaml")
	if err := os.MkdirAll(filepath.Join(filepath.Dir(lab), "sessions"), 0o755); err != nil {
		t.Fatal(err)
	}
	was := Running
	Running = func(...string) bool { return false }
	t.Cleanup(func() { Running = was })
	return
}

// ZeroX2017 on X runs MiniMax Code's profiles side by side (mcode --profile
// acp-workers), each in a data folder of its own, and magpie wrote only the
// default one's config. Each profile is a row: connecting it puts magpie's
// models beside its own, with their context windows and thinking levels, and
// its default model, permissions and providers stay, as do the default
// row's files and every other profile's.
func TestMiniMaxProfiles(t *testing.T) {
	_, def, workers, lab := miniMaxProfileHome(t)
	defBefore := readFile(def)

	w := mustFind(t, "minimax-code#acp-workers")
	if w.Name != "MiniMax Code · acp-workers" || w.Icon != "minimax-color" || w.ListsFor() != "minimax-code" ||
		w.Dir != filepath.Dir(workers) || w.Path != workers || !w.Detected() {
		t.Fatalf("the row: %q %q lists %q dir %q path %q detected %v", w.Name, w.Icon, w.ListsFor(), w.Dir, w.Path, w.Detected())
	}
	if a := mustFind(t, "mcode"); a.ID != "minimax-code" || a.Path != def {
		t.Fatalf("mcode is %s at %s, not the default row", a.ID, a.Path)
	}
	// the name, the client and the program are the default row's: a request
	// or a word that names MiniMax Code means one row
	if len(w.Aliases)+len(w.UA) != 0 || w.Bin != "" {
		t.Errorf("the profile answers to %q, client %q, program %q", w.Aliases, w.UA, w.Bin)
	}
	if w.Wired() {
		t.Fatal("connected before anything was done")
	}

	c, err := w.ConnectHow()
	if err != nil || c.How != "joined" {
		t.Fatalf("connected as %+v, %v; want joined", c, err)
	}
	f, text := readMiniMax(t, workers)
	if got := f.CustomProvider["magpie"].Models["think~deep"]; got.Limit.Context != 400000 || !got.Reasoning {
		t.Errorf("magpie's deep in the profile: %+v\n%s", got, text)
	}
	for _, own := range []string{"# the ACP workers\n", "defaultModel: minimax/MiniMax-M3.1-Flash # cheap\n", "  mode: yolo\n", "apiKey: sk-team\n", "worker-1:\n"} {
		if !strings.Contains(text, own) {
			t.Errorf("the profile lost %q:\n%s", own, text)
		}
	}
	if w = mustFind(t, w.ID); !w.Wired() || w.Field("model").Get() != "minimax/MiniMax-M3.1-Flash" {
		t.Errorf("connected %v on %q", w.Wired(), w.Field("model").Get())
	}
	if got := readFile(def); got != defBefore {
		t.Errorf("the default row's config moved:\n%s", got)
	}
	if _, err := os.Stat(lab); !os.IsNotExist(err) {
		t.Errorf("lab got a config.yaml: %v", err)
	}

	// a profile with no config.yaml yet gets one, and no default model
	if err := mustFind(t, "minimax-code#lab").Connect(); err != nil {
		t.Fatal(err)
	}
	if f, text := readMiniMax(t, lab); f.DefaultModel != "" || len(f.CustomProvider["magpie"].Models) == 0 {
		t.Errorf("lab's config:\n%s", text)
	}

	// out again: the file the user had
	if err := mustFind(t, w.ID).Disconnect(); err != nil {
		t.Fatal(err)
	}
	if got := readFile(workers); got != workersConfig {
		t.Errorf("after Disconnect:\n%s\nwant\n%s", got, workersConfig)
	}
	if f, _ := readMiniMax(t, lab); len(f.CustomProvider["magpie"].Models) == 0 {
		t.Error("lab lost magpie's models with the other profile's disconnect")
	}
}

// The catalog's sync brings a connected profile's models up to date and
// writes nothing in one that isn't connected; a model picked for a profile
// is that profile's alone, and unset it goes back to the profile's own.
func TestMiniMaxProfileSyncs(t *testing.T) {
	_, def, workers, lab := miniMaxProfileHome(t)
	defBefore := readFile(def)
	if err := mustFind(t, "minimax-code#acp-workers").Connect(); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "later", Name: "Later", Chat: "https://later.example.test/v1", Key: "k",
		Models: []string{"new-one"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("later", "https://later.example.test/v1", []catalog.Model{{ID: "new-one", Context: 123000}}); err != nil {
		t.Fatal(err)
	}
	syncRound()
	f, text := readMiniMax(t, workers)
	if f.CustomProvider["magpie"].Models["later~new-one"].Limit.Context != 123000 || f.DefaultModel != "minimax/MiniMax-M3.1-Flash" {
		t.Errorf("after the sync:\n%s", text)
	}
	if _, err := os.Stat(lab); !os.IsNotExist(err) {
		t.Errorf("the sync wrote lab, which isn't connected: %v", err)
	}
	if got := readFile(def); got != defBefore {
		t.Errorf("the sync wrote the default row, which isn't connected:\n%s", got)
	}

	if err := mustFind(t, "minimax-code#acp-workers").Field("model").Set("magpie/later/new-one"); err != nil {
		t.Fatal(err)
	}
	if f, _ := readMiniMax(t, workers); f.DefaultModel != "custom_provider:magpie/later~new-one" {
		t.Errorf("the profile's default is %q", f.DefaultModel)
	}
	if got := readFile(def); got != defBefore {
		t.Errorf("a profile's pick moved the default row:\n%s", got)
	}
	if err := mustFind(t, "minimax-code#acp-workers").Field("model").Set(""); err != nil {
		t.Fatal(err)
	}
	if got := readFile(workers); got != workersConfig {
		t.Errorf("unset:\n%s", got)
	}
}

// What is a profile is MiniMax Code's own rule (@minimax-ai/code 0.9.4):
// its name's shape, never "default", a device's name, a kept copy
// (.minimax.backup-<time>, .minimax-lab.backup-<time>), a file, or the
// folder its installer keeps the program in. A folder reached twice, by a
// link or as $MINIMAX_DATA_DIR, is one row.
func TestMiniMaxProfileNames(t *testing.T) {
	home, _, _, _ := miniMaxProfileHome(t)
	for _, d := range []string{".minimax-default", ".minimax-con", ".minimax-NUL.x", ".minimax-a..b", ".minimax-", ".minimax-_x", ".minimax-a b",
		".minimax-" + strings.Repeat("x", 65), ".minimax-lab.backup-20261231", ".minimax.backup-20261231", ".minimax-code", ".minimaxed", ".minimax-V2.1_x"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(home, ".minimax-notes"), "not a folder\n")
	ids := func() (out []string) {
		for _, a := range miniMaxProfiles(home) {
			out = append(out, strings.TrimPrefix(a.ID, "minimax-code#"))
		}
		return out
	}
	if got := ids(); !slices.Equal(got, []string{"V2.1_x", "acp-workers", "lab"}) {
		t.Errorf("profiles %q", got)
	}
	// a profile the user named "code" has a config.yaml
	writeFile(t, filepath.Join(home, ".minimax-code", "config.yaml"), "")
	if got := ids(); !slices.Equal(got, []string{"V2.1_x", "acp-workers", "code", "lab"}) {
		t.Errorf("with a config.yaml in ~/.minimax-code: %q", got)
	}
	// the default row is on that profile's folder already
	t.Setenv("MINIMAX_DATA_DIR", filepath.Join(home, ".minimax-lab"))
	if got := ids(); !slices.Equal(got, []string{"V2.1_x", "acp-workers", "code"}) {
		t.Errorf("with MINIMAX_DATA_DIR on lab: %q", got)
	}
	t.Setenv("MINIMAX_DATA_DIR", "")
	linkOrSkip(t, filepath.Join(home, ".minimax"), filepath.Join(home, ".minimax-main"))
	linkOrSkip(t, filepath.Join(home, ".minimax-acp-workers"), filepath.Join(home, ".minimax-zz"))
	if got := ids(); !slices.Equal(got, []string{"V2.1_x", "acp-workers", "code", "lab"}) {
		t.Errorf("with links to folders that have a row: %q", got)
	}
}

func linkOrSkip(t *testing.T, to, at string) {
	t.Helper()
	if err := os.Symlink(to, at); err != nil {
		t.Skipf("no links here: %v", err)
	}
}

// MiniMax Code Desktop runs on the default folder, so "pick a model in the
// app" is said on the default row alone; a profile says to restart mcode.
func TestMiniMaxProfileNotice(t *testing.T) {
	home, _, _, _ := miniMaxProfileHome(t)
	apps := t.TempDir()
	wasFolders, wasSpot := appFolders, spotlightApps
	appFolders = func() []string { return []string{apps} }
	spotlightApps = func(string) []string { return nil }
	t.Cleanup(func() { appFolders, spotlightApps = wasFolders, wasSpot })
	writeFile(t, filepath.Join(apps, "MiniMax Code.app", "Contents", "Info.plist"), miniMaxDesktopPlist)
	if n := miniMax(home).Notice(); n != noticeMinimaxDesktop.String() {
		t.Fatalf("the default row's notice %q", n)
	}
	p := miniMaxProfiles(home)[0]
	if n := p.Notice(); n != "" {
		t.Errorf("no mcode running: %q", n)
	}
	Running = func(...string) bool { return true }
	if n := p.Notice(); n != noticeMinimax.String() {
		t.Errorf("mcode running: %q", n)
	}
}

// SyncNow writes a connected agent's models, and a profile's on the first
// go; an agent whose connecting would move its default model is refused,
// and so is one pointed at magpie by hand.
func TestSyncNow(t *testing.T) {
	_, def, workers, lab := miniMaxProfileHome(t)
	defBefore := readFile(def)
	for i, want := range []bool{true, false} {
		was := readFile(workers)
		if changed, err := mustFind(t, "minimax-code#acp-workers").SyncNow(); err != nil || changed != want {
			t.Fatalf("go %d: changed %v, %v; want %v\n%s\n---\n%s", i+1, changed, err, want, was, readFile(workers))
		}
	}
	if f, text := readMiniMax(t, workers); len(f.CustomProvider["magpie"].Models) == 0 || f.DefaultModel != "minimax/MiniMax-M3.1-Flash" {
		t.Errorf("the profile:\n%s", text)
	}
	// connected, and its list is behind the catalog: brought up to date, and
	// the profile's own provider keeps the same figure
	synced := readFile(workers)
	behind := strings.Replace(synced, "context: 400000", "context: 1000", 1)
	if behind == synced {
		t.Fatalf("no model of 400000 to set back:\n%s", synced)
	}
	writeFile(t, workers, behind)
	if changed, err := mustFind(t, "minimax-code#acp-workers").SyncNow(); err != nil || !changed || readFile(workers) != synced {
		t.Errorf("a list behind the catalog: changed %v, %v\n%s\nwant\n%s", changed, err, readFile(workers), synced)
	}
	if _, err := os.Stat(lab); !os.IsNotExist(err) {
		t.Errorf("another profile was written: %v", err)
	}
	if _, err := mustFind(t, "minimax-code").SyncNow(); err == nil || !strings.Contains(err.Error(), "isn't connected") {
		t.Errorf("the default row, not connected: %v", err)
	}
	if got := readFile(def); got != defBefore {
		t.Errorf("refused, and written:\n%s", got)
	}
	// a profile whose magpie entry the user wrote is theirs
	hand := `defaultModel: custom_provider:magpie/mine
custom_provider:
  magpie:
    name: magpie
    kind: custom
    enabled: true
    api: anthropic-messages
    options:
      apiKey: mine
      baseURL: http://127.0.0.1:9
    models:
      mine:
        limit:
          context: 100000
`
	writeFile(t, lab, hand)
	if _, err := mustFind(t, "minimax-code#lab").SyncNow(); err == nil || !strings.Contains(err.Error(), "by hand") {
		t.Errorf("a profile wired by hand: %v", err)
	}
	if got := readFile(lab); got != hand {
		t.Errorf("wired by hand, and written:\n%s", got)
	}

	all := All()
	for name, want := range map[string]string{"": "minimax-code", "default": "minimax-code", "lab": "minimax-code#lab"} {
		if a, err := ProfileIn(all, mustFind(t, "minimax-code"), name); err != nil || a.ID != want {
			t.Errorf("profile %q: %v, %v", name, a, err)
		}
	}
	if _, err := ProfileIn(all, mustFind(t, "minimax-code"), "nope"); err == nil || !strings.Contains(err.Error(), "acp-workers, lab") {
		t.Errorf("an unknown profile: %v", err)
	}
	if _, err := ProfileIn(all, mustFind(t, "gemini"), "nope"); err == nil || !strings.Contains(err.Error(), "finds none") {
		t.Errorf("an agent with no profiles: %v", err)
	}
}
