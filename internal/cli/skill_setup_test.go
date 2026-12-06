package cli

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
)

// skillSetupPath is the magpie-setup skill (iTokFE5B7bmR9Bg on X asked for
// one that lets an agent manage magpie): the one an agent installs from
// Library › Skills › Discover, which teaches it these commands. The plugins
// repo (magpie-community/plugins, skills/magpie-setup/SKILL.md) serves it;
// this copy is the same bytes, kept here so the test below holds it to the
// commands' usage.
const skillSetupPath = "testdata/magpie-setup/SKILL.md"

// skillCommands are the `magpie …` commands the skill names: each line of
// its sh blocks, and each code span in its text, without a # comment.
func skillCommands(doc string) []string {
	var out []string
	in := false
	for _, l := range strings.Split(doc, "\n") {
		if strings.HasPrefix(l, "```") {
			in = !in
			continue
		}
		if in {
			if i := strings.Index(l, " #"); i >= 0 {
				l = l[:i]
			}
			if strings.HasPrefix(l, "magpie ") {
				out = append(out, strings.TrimSpace(l))
			}
			continue
		}
		for _, m := range regexp.MustCompile("`(magpie [^`]+)`").FindAllStringSubmatch(l, -1) {
			out = append(out, m[1])
		}
	}
	return out
}

// formAllows is whether a usage form's word allows the skill's: a
// placeholder (<id>, [<agent>]) takes any, else one of its a|b|c.
func formAllows(form, word string) bool {
	form = strings.Trim(form, "[]")
	for _, alt := range strings.Split(form, "|") {
		if strings.HasPrefix(alt, "<") || alt == word {
			return true
		}
	}
	return false
}

// TestMagpieSetupSkillNamesRealCommands holds the skill to magpie's CLI: a
// command it names that magpie doesn't know, or a sub-command its usage
// doesn't list, fails here, so a renamed command gets the skill (in the
// plugins repo, and this copy) updated with it.
func TestMagpieSetupSkillNamesRealCommands(t *testing.T) {
	b, err := os.ReadFile(skillSetupPath)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(b)
	if !strings.HasPrefix(doc, "---\nname: magpie-setup\n") {
		t.Fatal("the skill's front matter names it otherwise")
	}
	cmds := skillCommands(doc)
	if len(cmds) < 50 {
		t.Fatalf("found only %d commands in the skill", len(cmds))
	}
	for _, line := range cmds {
		w := strings.Fields(line)
		if len(w) < 2 || strings.HasPrefix(w[1], "-") || w[1] == "help" {
			continue
		}
		cmd, sub := w[1], ""
		if len(w) > 2 {
			sub = w[2]
		}
		if a, err := agent.Find(cmd); err == nil {
			h := agentHelp(a)
			if sub != "" && !strings.ContainsAny(sub, "/<") && !regexp.MustCompile(`\b`+regexp.QuoteMeta(sub)+`\b`).MatchString(h) {
				t.Errorf("%q: %s has no %q (magpie %s --help)", line, a.Name, sub, cmd)
			}
			continue
		}
		h := helpFor(w[1:])
		if h == usage {
			t.Errorf("%q: magpie has no command %q", line, cmd)
			continue
		}
		if sub == "" || strings.ContainsAny(sub[:1], "<-'\"0123456789") || strings.ContainsAny(sub, "/=.") {
			continue
		}
		// the word after the command in each of its usage forms
		var forms []string
		for _, l := range strings.Split(h, "\n") {
			for _, m := range regexp.MustCompile(`magpie (\S+) (\S+)`).FindAllStringSubmatch(l, -1) {
				forms = append(forms, m[2])
			}
		}
		for _, s := range strings.Split(sub, "|") {
			ok := false
			for _, f := range forms {
				if formAllows(f, s) {
					ok = true
					break
				}
			}
			if !ok {
				t.Errorf("%q: magpie %s --help lists no %q", line, cmd, s)
			}
		}
	}
}
