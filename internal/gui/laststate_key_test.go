package gui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A row whose app takes magpie's gateway key pasted in gives the key to the
// page alone: the state kept on the disk for the next start holds none, and
// no other account on the computer reads that file.
func TestKeptStateHoldsNoPastedKey(t *testing.T) {
	sandboxHome(t)
	forgetLastState()
	t.Cleanup(forgetLastState)
	const key = "magpie-pasted-key-0123"
	s := bigState()
	s.Agents[1].ChosenIn = &chosenInJSON{Where: "Settings", Address: "https://127.0.0.1:3426", Key: key}
	w := &sinkWriter{keep: true}
	sum, ok := writeStateJSON(w, s)
	if !ok || !strings.Contains(w.body.String(), key) {
		t.Fatalf("the page isn't given the key to copy (written %v)", ok)
	}
	if want, err := encodedSum(keptFile(s)); err != nil || sum != want {
		t.Errorf("the sum found while writing isn't that of what is kept: %v", err)
	}
	for _, keep := range []struct {
		name string
		do   func()
	}{
		{"as it is written", func() { keepStateSummed(s, sum) }},
		{"alone", func() { keepState(s) }},
	} {
		os.Remove(lastStatePath())
		lastState.Lock()
		lastState.sum = [32]byte{}
		lastState.Unlock()
		keep.do()
		b, err := os.ReadFile(lastStatePath())
		if err != nil {
			t.Fatalf("%s: %v", keep.name, err)
		}
		if strings.Contains(string(b), key) {
			t.Errorf("%s: the kept state holds the key", keep.name)
		}
		if st, err := os.Stat(lastStatePath()); err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
			t.Errorf("%s: the kept state's mode is %v, %v", keep.name, st.Mode().Perm(), err)
		}
	}
	// the rest of the row is kept, and the state built is left as it was
	got, ok := lastKnown()
	if !ok || got.Agents[1].ChosenIn == nil || got.Agents[1].ChosenIn.Address != "https://127.0.0.1:3426" || got.Agents[1].ChosenIn.Key != "" {
		t.Errorf("the row kept is %+v", got.Agents[1].ChosenIn)
	}
	if s.Agents[1].ChosenIn.Key != key {
		t.Error("keeping the state took the key from the one built")
	}
}

// The state an older version kept, which may hold such a key, goes as this
// one starts; this one's own stays.
func TestOlderKeptStateGoes(t *testing.T) {
	sandboxHome(t)
	forgetLastState()
	t.Cleanup(forgetLastState)
	p := lastStatePath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		version string
		stays   bool
	}{{Version, true}, {Version + "0", false}, {"v0.0.1", false}} {
		b, err := json.Marshal(stateFile{Version: c.version, State: stateJSON{Agents: []agentJSON{}}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
		Handler(nil, nil)
		if _, err := os.Stat(p); (err == nil) != c.stays {
			t.Errorf("the state %q kept: %v, want it to stay: %v", c.version, err, c.stays)
		}
	}
}
