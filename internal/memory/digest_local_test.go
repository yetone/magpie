package memory

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDigestOmitsProjectsMissingHere(t *testing.T) {
	fresh(t)
	p := &Project{Key: "github.com/u/remote", Roots: []string{filepath.Join(t.TempDir(), "missing")}}
	m, _, err := Save(Input{Text: str("Remote project deployment procedure"), Kind: str(Procedure), Scope: str(ScopeOf(p))}, FromAgent, nil, p)
	if err != nil {
		t.Fatal(err)
	}
	save(t, "Answer in Chinese", Preference, Global)
	save(t, "Keep codex commits small", Rule, "agent:codex")
	if _, err := Publish(); err != nil {
		t.Fatal(err)
	}
	d, err := Digest("codex")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(d, m.Text) || strings.Contains(d, p.Roots[0]) {
		t.Fatalf("digest includes a project whose roots are all missing here:\n%s", d)
	}
	for _, want := range []string{"Preferences:\n- Answer in Chinese", "Only for you:\nRules:\n- Keep codex commits small"} {
		if !strings.Contains(d, want) {
			t.Errorf("digest lacks %q:\n%s", want, d)
		}
	}
}

func TestDigestProjectsHere(t *testing.T) {
	root := t.TempDir()
	missing := filepath.Join(root, "missing")
	fileRoot := filepath.Join(root, "file")
	if err := os.WriteFile(fileRoot, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	unknown := filepath.Join(root, "invalid\x00root")
	if _, err := os.Stat(unknown); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected an unknown stat failure, got %v", err)
	}
	type testCase struct {
		name    string
		project *Project
		want    bool
	}
	tests := []testCase{
		{"directory", &Project{Roots: []string{root}}, true},
		{"missing then directory", &Project{Roots: []string{missing, root}}, true},
		{"directory then missing", &Project{Roots: []string{root, missing}}, true},
		{"all missing", &Project{Roots: []string{missing, filepath.Join(root, "other")}}, false},
		{"file", &Project{Roots: []string{fileRoot}}, false},
		{"file and missing", &Project{Roots: []string{fileRoot, missing}}, false},
		{"file then directory", &Project{Roots: []string{fileRoot, root}}, true},
		{"unknown", &Project{Roots: []string{unknown}}, true},
		{"missing then unknown", &Project{Roots: []string{missing, unknown}}, true},
		{"no roots", &Project{}, true},
		{"no metadata", nil, true},
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(root, link); err == nil {
		tests = append(tests, testCase{"directory symlink", &Project{Roots: []string{link}}, true})
	} else {
		t.Logf("directory symlink unavailable: %v", err)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &file{
				Projects: map[string]*Project{"github.com/u/project": tt.project},
				Digest: map[string]string{
					Global:                         "Preferences:\n- Answer in Chinese",
					"project:github.com/u/project": "Facts:\n- Project deployment procedure",
					"agent:codex":                  "Rules:\n- Keep codex commits small",
					"agent:claude":                 "Rules:\n- Keep claude commits small",
				},
			}
			d := digestOf(f, "codex")
			present := strings.Contains(d, "Project deployment procedure")
			if present != tt.want || strings.Contains(d, "When working in ") != tt.want {
				t.Fatalf("project present = %v, want %v:\n%s", present, tt.want, d)
			}
			for _, want := range []string{"Preferences:\n- Answer in Chinese", "Only for you:\nRules:\n- Keep codex commits small"} {
				if !strings.Contains(d, want) {
					t.Errorf("digest lacks %q:\n%s", want, d)
				}
			}
			if strings.Contains(d, "Keep claude commits small") {
				t.Fatal("codex received another agent's memories")
			}
			if tt.want {
				where := "github.com/u/project"
				if tt.project != nil && len(tt.project.Roots) > 0 {
					where = strings.Join(tt.project.Roots, ", ")
				}
				if !strings.Contains(d, "When working in "+where+":\nFacts:\n- Project deployment procedure") {
					t.Fatalf("project heading changed:\n%s", d)
				}
			} else {
				f.Digest = map[string]string{"project:github.com/u/project": f.Digest["project:github.com/u/project"]}
				if d := digestOf(f, "codex"); d != "" {
					t.Fatalf("only absent projects should give an empty digest:\n%s", d)
				}
			}
		})
	}
}

func TestDigestStoredProjectsHere(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		name := "meta"
		if legacy {
			name = "memory.json"
		}
		t.Run(name, func(t *testing.T) {
			fresh(t)
			root := filepath.Join(t.TempDir(), "checkout")
			const scope = "project:github.com/u/remote"
			const text = "Remote project deployment procedure"
			secs := map[string]string{Global: "Preferences:\n- Answer in Chinese", scope: "How things are done:\n- " + text}
			f := &file{
				Version: 1, Published: now(),
				Projects: map[string]*Project{"github.com/u/remote": {Key: "github.com/u/remote", Roots: []string{root}}},
				Memories: []*Memory{{ID: "m_remote", Text: text, Kind: Procedure, Scope: scope, Status: Active, Origin: FromAgent, Created: now(), Updated: now()}},
				Digest:   secs,
				DigestFor: map[string]map[string]string{"codex": {
					Global: secs[Global], scope: secs[scope], "agent:codex": "Rules:\n- Keep codex commits small",
				}},
			}
			if legacy {
				b, err := json.Marshal(f)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(Path(), b, 0o600); err != nil {
					t.Fatal(err)
				}
			} else if err := change(func(current *file) error {
				current.Memories, current.Projects = f.Memories, f.Projects
				current.Digest, current.DigestFor, current.Published = f.Digest, f.DigestFor, f.Published
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			check := func(want bool) {
				t.Helper()
				for _, agent := range []string{"", "codex", "claude"} {
					d, err := Digest(agent)
					if err != nil {
						t.Fatal(err)
					}
					if strings.Contains(d, text) != want || !strings.Contains(d, "Answer in Chinese") || strings.Contains(d, "Keep codex commits small") != (agent == "codex") {
						t.Fatalf("agent %q, project present want %v:\n%s", agent, want, d)
					}
				}
			}
			check(false)
			metaBefore := readFile(t, in(metaName))
			bundle, err := Collect()
			if err != nil || bundle == nil || len(bundle.Memories) != 1 || bundle.Memories[0].Text != text || bundle.Projects["github.com/u/remote"] == nil || !slices.Equal(bundle.Projects["github.com/u/remote"].Roots, []string{root}) {
				t.Fatalf("remote data missing from sync: %+v, %v", bundle, err)
			}
			if err := os.Mkdir(root, 0o700); err != nil {
				t.Fatal(err)
			}
			check(true)
			if err := os.Remove(root); err != nil {
				t.Fatal(err)
			}
			check(false)
			stored, err := view()
			if err != nil {
				t.Fatal(err)
			}
			if stored.Digest[scope] != secs[scope] || stored.DigestFor["codex"][scope] != secs[scope] || !stored.Published.Equal(f.Published) || readFile(t, in(metaName)) != metaBefore {
				t.Fatal("rendering changed the published digests")
			}
			after, err := Collect()
			if err != nil || after.Hash() != bundle.Hash() {
				t.Fatalf("rendering changed the synced data: %v", err)
			}
			other := computer{filepath.Join(t.TempDir(), "memory.json")}
			other.use(t)
			if changed, err := Put(after); err != nil || !changed {
				t.Fatalf("sync to another computer: %v, %v", changed, err)
			}
			if _, err := Publish(); err != nil {
				t.Fatal(err)
			}
			if copied, err := Collect(); err != nil || copied.Hash() != bundle.Hash() {
				t.Fatalf("sync and republish lost remote data: %v", err)
			}
		})
	}
}

func TestPublishKeepsRemoteProjectBudget(t *testing.T) {
	fresh(t)
	old := allBudget
	allBudget = 500
	t.Cleanup(func() { allBudget = old })
	p := &Project{Key: "github.com/u/remote", Roots: []string{filepath.Join(t.TempDir(), "missing")}}
	for _, text := range []string{strings.Repeat("remote", 40), strings.Repeat("another", 35)} {
		if _, _, err := Save(Input{Text: str(text), Kind: str(Fact), Scope: str(ScopeOf(p))}, FromAgent, nil, p); err != nil {
			t.Fatal(err)
		}
	}
	save(t, "Answer in Chinese", Preference, Global)
	save(t, "Keep codex commits small", Rule, "agent:codex")
	if _, err := Publish(); err != nil {
		t.Fatal(err)
	}
	f, err := view()
	if err != nil {
		t.Fatal(err)
	}
	for _, agent := range []string{"", "codex"} {
		secs := f.Digest
		if agent != "" {
			secs = f.DigestFor[agent]
		}
		if secs[ScopeOf(p)] == "" || strings.Contains(secs[ScopeOf(p)], strings.Repeat("remote", 40)) && strings.Contains(secs[ScopeOf(p)], strings.Repeat("another", 35)) {
			t.Fatalf("agent %q: remote scope was dropped or exceeded its budget: %v", agent, secs)
		}
		if n := utf8.RuneCountInString(strings.Join(compose(f, secs, agent), "\n\n")); n > 500 {
			t.Fatalf("agent %q: published %d characters, budget 500", agent, n)
		}
		if d := digestOf(f, agent); strings.Contains(d, p.Roots[0]) || !strings.Contains(d, "Answer in Chinese") {
			t.Fatalf("agent %q: local digest:\n%s", agent, d)
		}
	}
}
