package library

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/agent"
)

// fakeAlmaSecrets is Alma's secrets as its API keeps them: a value is never
// listed, and each change makes updatedAt now.
type fakeAlmaSecrets struct {
	mu    sync.Mutex
	down  bool
	clock int
	s     map[string]*fakeSecret
	calls []string
}

type fakeSecret struct {
	value, note, at string
	env             bool
}

func (f *fakeAlmaSecrets) tick() string {
	f.clock++
	return fmt.Sprintf("2026-12-07T10:00:%02d.000Z", f.clock)
}

// put is the user setting a secret in Alma themselves.
func (f *fakeAlmaSecrets) put(name, value string, env bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.s[name] = &fakeSecret{value: value, env: env, at: f.tick()}
}

func (f *fakeAlmaSecrets) get(name string) *fakeSecret {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s := f.s[name]; s != nil {
		c := *s
		return &c
	}
	return nil
}

// startAlmaSecrets puts Alma here, its data folder made and its secrets
// faked, in a sandbox.
func startAlmaSecrets(t *testing.T) (string, *fakeAlmaSecrets) {
	t.Helper()
	h := sandbox(t)
	t.Setenv("APPDATA", filepath.Join(h, "AppData", "Roaming"))
	cfg, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(cfg, "alma", "mcp.json"), `{"mcpServers": {}}`)
	f := &fakeAlmaSecrets{s: map[string]*fakeSecret{}}
	down := errors.New("Alma isn't running — open Alma and try again")
	old := almaSecrets
	t.Cleanup(func() { almaSecrets = old })
	almaSecrets.list = func() ([]agent.AlmaSecret, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.down {
			return nil, down
		}
		out := []agent.AlmaSecret{}
		for n, s := range f.s {
			out = append(out, agent.AlmaSecret{Name: n, Env: s.env, UpdatedAt: s.at})
		}
		return out, nil
	}
	almaSecrets.set = func(name, value, note string) (agent.AlmaSecret, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.down {
			return agent.AlmaSecret{}, down
		}
		f.calls = append(f.calls, "set "+name)
		f.s[name] = &fakeSecret{value: value, note: note, env: true, at: f.tick()}
		return agent.AlmaSecret{Name: name, Env: true, UpdatedAt: f.s[name].at}, nil
	}
	almaSecrets.del = func(name string) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.down {
			return down
		}
		f.calls = append(f.calls, "del "+name)
		delete(f.s, name)
		return nil
	}
	return h, f
}

// anyway is ok without failing on problems, which the test reads.
func anyway(t *testing.T) func(*Result, error) *Result {
	return func(r *Result, err error) *Result {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
}

func (f *fakeAlmaSecrets) running(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.down = !on
}

func almaProblems(res *Result) []string {
	var out []string
	for _, p := range res.Problems {
		if p.Agent == "alma" {
			out = append(out, p.What+": "+p.Error)
		}
	}
	return out
}

// Alma (alviezhang on X) keeps variables for what its agent runs as its
// Secrets: a library variable for Alma is set there, given to its shells,
// changed and taken out with the library, and the tab offers Alma.
func TestEnvAlma(t *testing.T) {
	_, f := startAlmaSecrets(t)

	res := ok(t)(SaveEnv("", EnvVar{Name: "HTTPS_PROXY", Value: "http://127.0.0.1:7890", Agents: []string{"alma", "claude"}}))
	if p := almaProblems(res); len(p) > 0 {
		t.Fatalf("problems: %v", p)
	}
	s := f.get("HTTPS_PROXY")
	if s == nil || s.value != "http://127.0.0.1:7890" || !s.env || s.note != almaEnvNote {
		t.Fatalf("Alma's secret: %+v", s)
	}
	view, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	var at string
	for _, a := range view.EnvAgents {
		if a.ID == "alma" {
			at = a.File + a.No
		}
	}
	if at != almaEnvAt {
		t.Errorf("the tab offers Alma as %q, want %q", at, almaEnvAt)
	}

	// nothing changed is nothing sent
	f.mu.Lock()
	f.calls = nil
	f.mu.Unlock()
	ok(t)(Sync())
	f.mu.Lock()
	calls := f.calls
	f.mu.Unlock()
	if len(calls) != 0 {
		t.Errorf("a sync with nothing changed sent %v", calls)
	}

	// a new value is set; a rename takes the old name out
	ok(t)(SaveEnv("HTTPS_PROXY", EnvVar{Name: "HTTPS_PROXY", Value: "http://127.0.0.1:1080", Agents: []string{"alma"}}))
	if s := f.get("HTTPS_PROXY"); s == nil || s.value != "http://127.0.0.1:1080" {
		t.Errorf("after a new value: %+v", s)
	}
	ok(t)(SaveEnv("HTTPS_PROXY", EnvVar{Name: "ALL_PROXY", Value: "socks5://127.0.0.1:1080", Agents: []string{"alma"}}))
	if f.get("HTTPS_PROXY") != nil || f.get("ALL_PROXY") == nil {
		t.Errorf("after a rename: HTTPS_PROXY %+v, ALL_PROXY %+v", f.get("HTTPS_PROXY"), f.get("ALL_PROXY"))
	}

	// unticking Alma takes out what magpie set
	ok(t)(EnvAgents("ALL_PROXY", []string{"claude"}))
	if f.get("ALL_PROXY") != nil {
		t.Errorf("unticked, Alma still has ALL_PROXY")
	}
}

// A secret the user has in Alma is never written over nor taken out, and
// one magpie set that the user then changed, or turned off for shells, is
// theirs from then on: Alma never gives a value back, so its updatedAt
// says.
func TestEnvAlmaNeverOverridesTheUsers(t *testing.T) {
	_, f := startAlmaSecrets(t)
	f.put("GH_TOKEN", "mine", true)

	res := anyway(t)(SaveEnv("", EnvVar{Name: "GH_TOKEN", Value: "magpie", Agents: []string{"alma"}}))
	if p := almaProblems(res); len(p) != 1 || !strings.Contains(p[0], "already has a secret called GH_TOKEN") {
		t.Errorf("problems: %v", p)
	}
	ok(t)(RemoveEnv("GH_TOKEN"))
	if s := f.get("GH_TOKEN"); s == nil || s.value != "mine" {
		t.Errorf("the user's own secret: %+v", s)
	}

	ok(t)(SaveEnv("", EnvVar{Name: "A", Value: "1", Agents: []string{"alma"}}))
	ok(t)(SaveEnv("", EnvVar{Name: "B", Value: "1", Agents: []string{"alma"}}))
	f.put("A", "edited", true) // changed in Alma's Settings › Secrets
	f.put("B", "1", false)     // turned off for shells
	// a new value for A is not written over the user's
	res = anyway(t)(SaveEnv("A", EnvVar{Name: "A", Value: "2", Agents: []string{"alma"}}))
	if p := almaProblems(res); len(p) != 2 {
		t.Errorf("problems: %v", p)
	}
	anyway(t)(RemoveEnv("A"))
	ok(t)(RemoveEnv("B"))
	if s := f.get("A"); s == nil || s.value != "edited" {
		t.Errorf("the user's edited A: %+v", s)
	}
	if s := f.get("B"); s == nil || s.env {
		t.Errorf("the user's B turned off: %+v", s)
	}
}

// Alma not running is a problem on the variable, nothing recorded, and the
// next sync with Alma open sets it. A name Alma can't keep says why.
func TestEnvAlmaNotRunning(t *testing.T) {
	_, f := startAlmaSecrets(t)
	f.running(false)
	res := anyway(t)(SaveEnv("", EnvVar{Name: "API_BASE", Value: "http://x", Agents: []string{"alma"}}))
	if p := almaProblems(res); len(p) != 1 || !strings.Contains(p[0], "env:API_BASE: Alma isn't running") {
		t.Errorf("problems: %v", p)
	}
	f.running(true)
	res = anyway(t)(Sync())
	if p := almaProblems(res); len(p) > 0 || f.get("API_BASE") == nil {
		t.Errorf("Alma open again: %v %+v", p, f.get("API_BASE"))
	}

	// taken out while Alma is closed: out once it is open
	f.running(false)
	res = anyway(t)(RemoveEnv("API_BASE"))
	if p := almaProblems(res); len(p) != 1 {
		t.Errorf("problems: %v", p)
	}
	f.running(true)
	ok(t)(Sync())
	if f.get("API_BASE") != nil {
		t.Errorf("API_BASE stayed in Alma")
	}

	for _, n := range []string{"http_proxy", "ALMA_X", "_X"} {
		res := anyway(t)(SaveEnv("", EnvVar{Name: n, Value: "1", Agents: []string{"alma", "claude"}}))
		if p := almaProblems(res); len(p) != 1 || !strings.Contains(p[0], "Alma") || f.get(n) != nil {
			t.Errorf("%s: %v", n, p)
		}
		ok(t)(RemoveEnv(n))
	}
}
