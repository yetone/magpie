package library

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestRouterDescSentenceBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, description, summary string
	}{
		{"domain", "Set magpie (usemagpie.ai) up for what the user wants. Read more", "Set magpie (usemagpie.ai) up for what the user wants"},
		{"version", "Use v1.2.3 for this task. Read more", "Use v1.2.3 for this task"},
		{"decimal", "Set the threshold to 0.75 before running. Read more", "Set the threshold to 0.75 before running"},
		{"filename", "Read .pdf files with this tool. Read more", "Read .pdf files with this tool"},
		{"within-word", "Match foo!bar and what?now in text. Read more", "Match foo!bar and what?now in text"},
		{"exclamation", "Review changes! Read more", "Review changes"},
		{"question", "Need help? Read more", "Need help"},
		{"unicode-space", "Read api.example.\u00a0Read more", "Read api.example"},
		{"end-of-text", "Read api.example/v1.2.", "Read api.example/v1.2"},
		{"chinese-stop", "检查 api.example 的配置。然后继续", "检查 api.example 的配置"},
		{"semicolon", "Read api.example; read more", "Read api.example"},
		{"chinese-semicolon", "检查 api.example 的配置；然后继续", "检查 api.example 的配置"},
		{"newline", "Read api.example\nRead more", "Read api.example"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, unnamed := routerDesc([]string{"fixture"}, func(int) string { return tc.description })
			if unnamed != 0 || !strings.Contains(got, "fixture ("+tc.summary+").") {
				t.Errorf("summary = %q, %d unnamed; want %q", got, unnamed, tc.summary)
			}
		})
	}
}

func TestSkillRouterWritesSentenceSummary(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(t.TempDir(), "skills")
	const description = "Set magpie (usemagpie.ai) up for what the user wants. Use its command"
	skill(t, filepath.Join(src, "magpie-setup"), "magpie-setup", description)
	ok(t)(InstallSkills(src, []string{"magpie-setup"}, []string{"claude"}))
	ok(t)(SetSkillRouter(true))
	entry := filepath.Join(h, ".claude", "skills", RouterSkill)
	for _, syncAgain := range []bool{false, true} {
		if syncAgain {
			ok(t)(Sync())
		}
		m, ok := readMeta(entry)
		if !ok || !strings.Contains(m.Description, "magpie-setup (Set magpie (usemagpie.ai) up for what the user wants)") {
			t.Errorf("projected router summary (sync %v): %+v", syncAgain, m)
		}
		if got := read(t, filepath.Join(entry, "SKILL.md")); !strings.Contains(got, description) {
			t.Errorf("router body lost the full description (sync %v): %q", syncAgain, got)
		}
	}
}
