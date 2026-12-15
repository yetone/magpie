package library

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// hermesOwnSkills is a sandbox with Hermes laid out as a real ~/.hermes
// (Hermes 0.21.5, its source in ~/.hermes/hermes-agent), the names and
// manifest lines copied from it: Hermes's own at the first level and in
// category folders, one in .bundled_manifest by its front matter's name
// only, one its curator pruned, one its hub installed from its own
// optional-skills, shipped ones its stale manifest doesn't list, one
// moved within its category since; and the user's own beside them.
func hermesOwnSkills(t *testing.T) (string, string) {
	t.Helper()
	h := sandbox(t)
	noGoose(t, h)
	dir := filepath.Join(h, ".hermes")
	t.Setenv("HERMES_HOME", dir)
	write(t, filepath.Join(dir, "config.yaml"), hermesConfig)
	holdCLI(t, h, "hermes")
	sk := filepath.Join(dir, "skills")

	// Hermes's source, where its installer clones it
	src := filepath.Join(dir, "hermes-agent")
	write(t, filepath.Join(src, "tools/skills_sync.py"), "# Hermes's skills sync\n")
	skill(t, filepath.Join(src, "skills/software-development/dogfood"), "dogfood", "Dogfood")
	skill(t, filepath.Join(src, "skills/productivity/docx"), "docx", "Word files")
	skill(t, filepath.Join(src, "skills/productivity/box"), "box", "Box")
	write(t, filepath.Join(src, "skills/productivity/DESCRIPTION.md"), "Productivity\n")
	skill(t, filepath.Join(src, "optional-skills/yuanbao"), "yuanbao", "Yuanbao")
	skill(t, filepath.Join(src, "optional-skills/mlops/accelerate"), "accelerate", "Accelerate")
	skill(t, filepath.Join(src, "optional-skills/mlops/lambda-labs"), "lambda-labs", "Lambda Labs")

	// Hermes's own in its skills folder
	write(t, filepath.Join(sk, ".bundled_manifest"), "apple-notes:5e448abf984561fb33b197045ce41388\n"+
		"dogfood:ae6e92c2cd27c3da8a0587f089d19fe3\n"+
		"fine-tuning-with-trl:3c0f1a3b0b5e6f2d9a8e7c6b5a4d3c2b\n"+
		"yuanbao\n")
	skill(t, filepath.Join(sk, "apple/apple-notes"), "apple-notes", "Apple Notes")
	skill(t, filepath.Join(sk, "dogfood"), "dogfood", "Dogfood")
	skill(t, filepath.Join(sk, "yuanbao"), "yuanbao", "Yuanbao")
	skill(t, filepath.Join(sk, "mlops/training/trl-fine-tuning"), "fine-tuning-with-trl", "TRL")
	write(t, filepath.Join(sk, ".curator_suppressed"), "# pruned by the curator\nxitter\n")
	skill(t, filepath.Join(sk, "social-media/xitter"), "xitter", "X")
	write(t, filepath.Join(sk, ".hub/lock.json"), `{"version": 1, "installed": {
  "here-now": {"source": "official", "identifier": "official/productivity/here-now", "trust_level": "builtin",
    "scan_verdict": "backfilled", "content_hash": "", "install_path": "productivity/here-now", "files": [],
    "metadata": {"backfilled_from": "optional-skills"}},
  "skill-creator": {"source": "github", "identifier": "openai/skills/skill-creator", "trust_level": "community",
    "scan_verdict": "safe", "content_hash": "", "install_path": "skill-creator", "files": ["SKILL.md"]}
}}`)
	skill(t, filepath.Join(sk, "productivity/here-now"), "here-now", "Here.now")
	// shipped, in no manifest: copied after a failed sync
	skill(t, filepath.Join(sk, "productivity/docx"), "docx", "Word files")
	skill(t, filepath.Join(sk, "productivity/box"), "box", "Box")
	// at another place in its category than the source has it now
	skill(t, filepath.Join(sk, "mlops/training/accelerate"), "accelerate", "Accelerate")
	skill(t, filepath.Join(sk, "mlops/cloud/lambda-labs"), "lambda-labs", "Lambda Labs")

	// the user's: written, had Hermes write, installed from a community
	// hub, and linked in by a name Hermes has one of
	skill(t, filepath.Join(sk, "cloudflare"), "cloudflare", "Cloudflare")
	skill(t, filepath.Join(sk, "wrangler"), "wrangler", "Wrangler")
	skill(t, filepath.Join(sk, "devops/my-deploy"), "my-deploy", "Deploy mine")
	skill(t, filepath.Join(sk, "skill-creator"), "skill-creator", "Make skills")
	// in a category of the user's own
	skill(t, filepath.Join(sk, "office/report"), "report", "Reports")
	mine := filepath.Join(h, "my-skills/dogfood")
	skill(t, mine, "dogfood", "My dogfood")
	if err := os.MkdirAll(filepath.Join(sk, "testing"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(mine, filepath.Join(sk, "testing/dogfood")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	return h, sk
}

// Library › Skills finds only the skills the user added to Hermes, never
// Hermes's own, at whichever level and whatever told it they are Hermes's
// (windy on Discord): a page of Hermes's own to take over was the report.
func TestHermesOwnSkillsNotFound(t *testing.T) {
	_, sk := hermesOwnSkills(t)
	names, v := foundNames(t)
	if want := []string{"cloudflare", "dogfood", "my-deploy", "report", "skill-creator", "wrangler"}; !slices.Equal(names, want) {
		t.Fatalf("found %v, want %v", names, want)
	}
	// the dogfood found is the user's link, not Hermes's at the first level
	f := v.FoundSkills[slices.IndexFunc(v.FoundSkills, func(f FoundSkill) bool { return f.Name == "dogfood" })]
	if f.Description != "My dogfood" || f.entries["hermes"] != filepath.Join(sk, "testing/dogfood") {
		t.Errorf("dogfood: %+v %v", f, f.entries)
	}
	for _, n := range v.NewFoundSkills {
		if !slices.Contains(names, n) {
			t.Errorf("offered to take over: %s", n)
		}
	}
}

// Without its source beside it, Hermes's own are still told by what its
// skills folder records; a shipped one the manifest doesn't list is then
// the user's to see.
func TestHermesOwnSkillsWithoutSource(t *testing.T) {
	h, _ := hermesOwnSkills(t)
	if err := os.RemoveAll(filepath.Join(h, ".hermes/hermes-agent")); err != nil {
		t.Fatal(err)
	}
	names, _ := foundNames(t)
	if want := []string{"accelerate", "box", "cloudflare", "docx", "dogfood", "lambda-labs", "my-deploy", "report", "skill-creator", "wrangler"}; !slices.Equal(names, want) {
		t.Fatalf("found %v, want %v", names, want)
	}
}

// A profile's skills folder is matched against the source in the
// profiles' root, where the installer put it.
func TestHermesSourceOfProfile(t *testing.T) {
	root := filepath.Join(t.TempDir(), ".hermes")
	write(t, filepath.Join(root, "hermes-agent/tools/skills_sync.py"), "")
	if got := hermesSource(filepath.Join(root, "skills")); got != filepath.Join(root, "hermes-agent") {
		t.Errorf("home: %q", got)
	}
	if got := hermesSource(filepath.Join(root, "profiles/work/skills")); got != filepath.Join(root, "hermes-agent") {
		t.Errorf("profile: %q", got)
	}
	if got := hermesSource(filepath.Join(t.TempDir(), "skills")); got != "" {
		t.Errorf("none: %q", got)
	}
}

// An agent the user leaves out is looked through for nothing: none of
// its skills is listed or offered to take over, the others' are, and the
// choice stays through every change until the user changes it.
func TestFoundSkipLeavesAgentOut(t *testing.T) {
	hermesOwnSkills(t)
	g := targetByID("gemini")
	if g == nil || g.Skills == "" {
		t.Fatalf("gemini: %+v", g)
	}
	skill(t, filepath.Join(g.Skills, "gem-own"), "gem-own", "Gemini's")
	names, v := foundNames(t)
	if !slices.Contains(names, "gem-own") || !slices.Contains(names, "cloudflare") || len(v.FoundSkip) != 0 {
		t.Fatalf("before: %v skip %v", names, v.FoundSkip)
	}
	if err := SetFoundSkip([]string{"hermes"}); err != nil {
		t.Fatal(err)
	}
	names, v = foundNames(t)
	if !slices.Equal(names, []string{"gem-own"}) || !slices.Equal(v.FoundSkip, []string{"hermes"}) {
		t.Fatalf("hermes left out: %v skip %v", names, v.FoundSkip)
	}
	if n, err := NewFoundSkills(); err != nil || slices.Contains(n, "cloudflare") {
		t.Errorf("new: %v %v", n, err)
	}
	// a change of another setting keeps it
	if _, err := SetAutoUpdateSkills(true); err != nil {
		t.Fatal(err)
	}
	if l, _ := load(); !slices.Equal(l.FoundSkip, []string{"hermes"}) {
		t.Errorf("after a change: %v", l.FoundSkip)
	}
	if err := SetFoundSkip([]string{"no-such-agent"}); err == nil {
		t.Error("an agent that isn't here was taken")
	}
	if err := SetFoundSkip(nil); err != nil {
		t.Fatal(err)
	}
	if names, _ = foundNames(t); !slices.Contains(names, "cloudflare") {
		t.Errorf("every agent again: %v", names)
	}
}
