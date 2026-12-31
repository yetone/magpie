package agent

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// movesHome is a home whose OpenCode is on a model by magpie's old name
// each time old is called; model is what its config says, and lists how
// often the moves built the list of agents.
func movesHome(t *testing.T) (old func(), model func() string, lists *int) {
	t.Helper()
	home := syncHome(t)
	if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k", Models: []string{"deepseek-flash"}}); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(home, ".config", "opencode", "opencode.json")
	old = func() {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(`{"model": "dial/deepseek/deepseek-flash", "theme": "dark"}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	model = func() string {
		t.Helper()
		v, _ := edit.GetJSON(p, "model")
		return v
	}
	lists = new(int)
	was := startAgents
	startAgents = func() []*Agent { *lists++; return was() }
	t.Cleanup(func() {
		startAgents = was
		moves.Lock()
		moves.left = false
		moves.Unlock()
	})
	return old, model, lists
}

const (
	oldName = "dial/deepseek/deepseek-flash"
	newName = "magpie/deepseek/deepseek-flash"
)

// The app's window waited at every start for a look through every agent's
// files with, nearly always, nothing in them to move. The first start of a
// version still moves first; the next ones leave it to be done behind the
// window, and it is done: a backup put back since is moved too.
func TestStartMovesBehindTheWindow(t *testing.T) {
	old, model, lists := movesHome(t)
	old()
	StartMoves("2", true)
	if got := model(); got != newName {
		t.Fatalf("a version's first start left %q", got)
	}
	old()
	*lists = 0
	StartMoves("2", true)
	if *lists != 0 || model() != oldName {
		t.Fatalf("the window waited for the moves: %d lists of agents, model %q", *lists, model())
	}
	MakeMoves()
	if got := model(); got != newName {
		t.Fatalf("behind the window: %q", got)
	}
	*lists = 0
	MakeMoves()
	if *lists != 0 {
		t.Fatalf("the moves were made again: %d lists of agents", *lists)
	}
	// a command's start moves at once, and a new version's
	old()
	StartMoves("2", false)
	if got := model(); got != newName {
		t.Fatalf("a command's start left %q", got)
	}
	old()
	StartMoves("3", true)
	if got := model(); got != newName {
		t.Fatalf("a new version's first start left %q", got)
	}
}

// Only the app's start says the moves were made for its version: a command
// writes nothing for it.
func TestStartMovesOfACommandRecordsNothing(t *testing.T) {
	old, model, _ := movesHome(t)
	StartMoves("2", false)
	if v := unstashPeek(movesMadeBy); v != "" {
		t.Fatalf("a command recorded %q", v)
	}
	old()
	StartMoves("2", true)
	if got := model(); got != newName {
		t.Fatalf("the app's first start after a command left %q", got)
	}
}

// What writes the same files by itself as the app starts makes the moves
// that were left first.
func TestLeftMovesComeBeforeOtherWriters(t *testing.T) {
	for name, writer := range map[string]func(){
		"SyncCatalog":   SyncCatalog,
		"RewireOnStart": func() { RewireOnStart(nil) },
	} {
		t.Run(name, func(t *testing.T) {
			old, model, _ := movesHome(t)
			StartMoves("2", true)
			old()
			StartMoves("2", true)
			writer()
			if got := model(); got != newName {
				t.Fatalf("model %q", got)
			}
		})
	}
}

// A provider saved on a subscription's id moves off it at start, the agents
// on it with it, found by the names the other moves write: those aren't
// left for later then.
func TestStartMovesFirstForAProviderOnAnAccountID(t *testing.T) {
	old, model, _ := movesHome(t)
	StartMoves("2", true)
	// Saved as a magpie did that had no such subscription yet: this one refuses the id.
	if err := provider.Save(provider.Provider{ID: "workbuddy-key", Name: "WorkBuddy", Chat: "https://relay.example/v1", Key: "k", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(provider.Path())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(provider.Path(), bytes.ReplaceAll(b, []byte(`"workbuddy-key"`), []byte(`"workbuddy"`)), 0o600); err != nil {
		t.Fatal(err)
	}
	if ids := provider.OnAccountIDs(); len(ids) != 1 {
		t.Fatalf("on a subscription's id: %v", ids)
	}
	old()
	StartMoves("2", true)
	if got := model(); got != newName {
		t.Errorf("the other moves were left: %q", got)
	}
	if ids := provider.OnAccountIDs(); len(ids) != 0 {
		t.Errorf("still on a subscription's id: %v", ids)
	}
}

// With nothing to move, the list of agents is built once for all the
// moves: three times made most of what they cost a start.
func TestMoveOldBuildsTheListOnce(t *testing.T) {
	_, _, lists := movesHome(t)
	MoveOld()
	if *lists != 1 {
		t.Fatalf("%d lists of agents", *lists)
	}
}
