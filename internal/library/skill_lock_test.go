package library

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// cliLock writes the skills CLI's global lock as the CLI does
// (JSON.stringify(lock, null, 2)), with fields magpie doesn't know, and
// the skills named as installed from GitHub a minute from now, after their
// folders were written.
func cliLock(t *testing.T, path string, names ...string) {
	t.Helper()
	at := time.Now().Add(time.Minute).UTC().Format("2006-01-02T15:04:05.000Z")
	var b strings.Builder
	b.WriteString("{\n  \"version\": 3,\n  \"skills\": {")
	for i, n := range names {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString("\n    \"" + n + "\": {\n      \"source\": \"humanlayer/skills\",\n      \"sourceType\": \"github\",\n" +
			"      \"sourceUrl\": \"https://github.com/humanlayer/skills.git\",\n      \"skillPath\": \"skills/" + n + "/SKILL.md\",\n" +
			"      \"skillFolderHash\": \"abc<&>\",\n      \"installedAt\": \"" + at + "\",\n      \"updatedAt\": \"" + at + "\",\n" +
			"      \"futureEntryField\": {\n        \"kept\": [\n          1,\n          2\n        ]\n      }\n    }")
	}
	b.WriteString("\n  },\n  \"dismissed\": {\n    \"findSkillsPrompt\": true\n  },\n  \"lastSelectedAgents\": [\n    \"claude-code\"\n  ],\n  \"futureTopField\": \"kept\"\n}")
	write(t, path, b.String())
}

func lockKeys(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Skills map[string]json.RawMessage `json:"skills"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatalf("the lock isn't JSON any more: %v\n%s", err, b)
	}
	var out []string
	for k := range f.Skills {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// @Eternalfate__ on X: a skill the skills CLI installed, brought in and
// then deleted in magpie, was listed by `npx skills list -g` as "Missing
// (in the lock file, not on disk)". Deleted, its lock entry goes with its
// folder, as `npx skills remove` takes it; the rest of the lock is written
// back as it was.
func TestDeleteTakesTheSkillsCLILockEntry(t *testing.T) {
	for _, xdg := range []bool{false, true} {
		t.Run(map[bool]string{false: "agents", true: "xdg"}[xdg], func(t *testing.T) {
			h := sandbox(t)
			lock := filepath.Join(h, ".agents/.skill-lock.json")
			if xdg {
				t.Setenv("XDG_STATE_HOME", filepath.Join(h, "state"))
				lock = filepath.Join(h, "state/skills/.skill-lock.json")
			}
			shared := filepath.Join(h, ".agents/skills")
			skill(t, filepath.Join(shared, "show-me"), "show-me", "Show")
			skill(t, filepath.Join(shared, "keeper"), "keeper", "Stays")
			cliLock(t, lock, "show-me", "keeper")
			was, _ := os.ReadFile(lock)
			if _, err := ImportSkills([]string{"show-me", "keeper"}); err != nil {
				t.Fatal(err)
			}
			if _, err := DeleteSkill("show-me", false); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(filepath.Join(shared, "show-me")); err == nil {
				t.Fatal("the deleted skill's folder is still in ~/.agents/skills")
			}
			if got := lockKeys(t, lock); !slices.Equal(got, []string{"keeper"}) {
				t.Fatalf("lock entries after the delete = %v, want [keeper]", got)
			}
			// the rest as it was: the other entry, the fields magpie doesn't
			// know, in their order, two-space indented
			now, _ := os.ReadFile(lock)
			i := strings.Index(string(was), "\n    \"keeper\"")
			j := strings.Index(string(was), "\n  },\n  \"dismissed\"")
			if i < 0 || j < 0 || !strings.Contains(string(now), string(was)[i:j]) {
				t.Errorf("the kept entry was written otherwise:\n%s", now)
			}
			if k := strings.Index(string(was), "\n  \"dismissed\""); !strings.HasSuffix(string(now), string(was)[k:]) {
				t.Errorf("the lock's own fields were written otherwise:\n%s", now)
			}
			if !strings.HasPrefix(string(now), "{\n  \"version\": 3,\n  \"skills\": {\n    \"keeper\"") {
				t.Errorf("the lock's order changed:\n%s", now)
			}
			// Remove (not Delete) only takes the library's link away: the
			// CLI's skill and entry stay
			if _, err := RemoveSkillsHow([]string{"keeper"}, false); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(shared, "keeper/SKILL.md")); err != nil {
				t.Fatalf("Remove took the CLI's folder: %v", err)
			}
			if got := lockKeys(t, lock); !slices.Equal(got, []string{"keeper"}) {
				t.Errorf("Remove took the lock entry of a skill still there: %v", got)
			}
		})
	}
}

// A skill the CLI installed that was never brought in, removed from the
// agents on the Library page, takes its lock entry too; the entry is by
// the installed name, whose folder is that name as the CLI writes it.
func TestRemoveFoundTakesTheSkillsCLILockEntry(t *testing.T) {
	h := sandbox(t)
	shared := filepath.Join(h, ".agents/skills")
	skill(t, filepath.Join(shared, "show-me"), "show-me", "Show")
	skill(t, filepath.Join(shared, "keeper"), "keeper", "Stays")
	os.MkdirAll(filepath.Join(h, ".claude/skills"), 0o755)
	if err := os.Symlink(filepath.Join(shared, "show-me"), filepath.Join(h, ".claude/skills/show-me")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	lock := filepath.Join(h, ".agents/.skill-lock.json")
	cliLock(t, lock, "Show Me", "keeper")
	if _, err := RemoveFoundSkillsHow([]string{"show-me"}, false); err != nil {
		t.Fatal(err)
	}
	if got := lockKeys(t, lock); !slices.Equal(got, []string{"keeper"}) {
		t.Fatalf("lock entries = %v, want [keeper]", got)
	}
	if _, err := os.Lstat(filepath.Join(h, ".claude/skills/show-me")); err == nil {
		t.Error("the agent's link to the removed skill stayed")
	}
}

// The lock entry stays while the CLI still finds the skill somewhere, as
// `npx skills remove` keeps it then; a lock that can't be read is left as
// it is, byte for byte.
func TestForgetSkillLockKeepsWhatTheCLIStillHas(t *testing.T) {
	h := sandbox(t)
	lock := filepath.Join(h, ".agents/.skill-lock.json")
	cliLock(t, lock, "a", "b")
	skill(t, filepath.Join(h, ".agents/skills/a"), "a", "A")
	forgetSkillLock("a")
	if got := lockKeys(t, lock); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("an entry whose folder is there went: %v", got)
	}
	os.RemoveAll(filepath.Join(h, ".agents/skills/a"))
	skill(t, filepath.Join(h, ".claude/skills/a"), "a", "A")
	forgetSkillLock("a")
	if got := lockKeys(t, lock); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("an entry an agent's folder still has went: %v", got)
	}
	os.RemoveAll(filepath.Join(h, ".claude/skills/a"))
	forgetSkillLock("a")
	if got := lockKeys(t, lock); !slices.Equal(got, []string{"b"}) {
		t.Fatalf("lock entries = %v, want [b]", got)
	}
	bad := `{"version": 3, "skills": {"b": {` // half written
	write(t, lock, bad)
	forgetSkillLock("b")
	if b, _ := os.ReadFile(lock); string(b) != bad {
		t.Errorf("a lock that can't be read was written: %s", b)
	}
}

// cliName is the CLI's sanitizeName (src/sanitize.ts).
func TestCLIName(t *testing.T) {
	for in, want := range map[string]string{
		"show-me":    "show-me",
		"Show Me":    "show-me",
		"../../evil": "evil",
		"a.b_c":      "a.b_c",
		"--x--":      "x",
		"...":        "unnamed-skill",
		"":           "unnamed-skill",
		"Foo@Bar!!":  "foo-bar",
	} {
		if got := cliName(in); got != want {
			t.Errorf("cliName(%q) = %q, want %q", in, got, want)
		}
	}
}
