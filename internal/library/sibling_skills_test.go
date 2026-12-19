package library

import (
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/agent"
)

// The agents on the Agents page that read a skills folder of their own and
// were in no skill's picker (as Zed was for xvusrmqj on X): jcode, Prime
// Agent, StepCode, Reasonix, Paimon and AstrBot. Each one's folder is where
// its own source reads it (see targetOf), and moves with the variable that
// moves it.
func TestSiblingSkillsFolders(t *testing.T) {
	h := sandbox(t)
	for _, k := range []string{"JCODE_HOME", "PRIME_AGENT_CODING_AGENT_DIR", "STEP_CODING_AGENT_DIR", "STEPCODE_CONFIG_DIR", "REASONIX_HOME", "PAIMON_CONFIG_HOME", "ASTRBOT_ROOT"} {
		t.Setenv(k, "")
	}
	write(t, filepath.Join(h, ".jcode", "config.toml"), "")
	write(t, filepath.Join(h, ".prime", "agent", "settings.json"), "{}")
	write(t, filepath.Join(h, ".stepcode", "config.toml"), "defaultModel = \"step-3\"\n")
	write(t, filepath.Join(h, ".config", "paimon", "config.json"), "{}")
	write(t, filepath.Join(h, ".astrbot", "data", "cmd_config.json"), "{}")
	for _, b := range []string{"jcode", "prime-agent", "stepcode", "paimon", "astrbot"} {
		holdCLI(t, h, b)
	}
	want := map[string]string{
		"jcode":       filepath.Join(h, ".jcode", "skills"),
		"prime-agent": filepath.Join(h, ".prime", "agent", "skills"),
		"stepcode":    filepath.Join(h, ".stepcode", "agent", "skills"),
		"paimon":      filepath.Join(h, ".config", "paimon", "skills"),
		"astrbot":     filepath.Join(h, ".astrbot", "data", "skills"),
	}
	// those that read ~/.agents/skills whatever their variables say
	shared := map[string]bool{"prime-agent": true, "stepcode": true, "paimon": true}
	var ids []string
	for id, dir := range want {
		ids = append(ids, id)
		tg := targetByID(id)
		if tg == nil || tg.Skills != dir {
			t.Fatalf("%s's skills folder isn't %s: %+v", id, dir, tg)
		}
		if tg.readsSharedDir() != shared[id] {
			t.Errorf("%s reads ~/.agents/skills: %v, want %v", id, tg.readsSharedDir(), shared[id])
		}
		if got, err := Takes(id, "skills"); err != nil || got != id {
			t.Errorf("Takes(%s, skills): %q %v", id, got, err)
		}
	}

	src := filepath.Join(h, "src", "skills")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	ok(t)(InstallSkills(src, []string{"pdf"}, ids))
	for id, dir := range want {
		if !ours(filepath.Join(dir, "pdf"), "pdf") {
			t.Errorf("%s's %s/pdf isn't the library's", id, dir)
		}
	}

	// the variables that move each folder
	moved := map[string]string{
		"JCODE_HOME":                   filepath.Join(h, "jhome"),
		"PRIME_AGENT_CODING_AGENT_DIR": filepath.Join(h, "prime"),
		"STEP_CODING_AGENT_DIR":        filepath.Join(h, "step", "my-agent"),
		"PAIMON_CONFIG_HOME":           filepath.Join(h, "pm"),
		"ASTRBOT_ROOT":                 filepath.Join(h, "ab"),
	}
	for k, v := range moved {
		t.Setenv(k, v)
	}
	write(t, filepath.Join(h, "jhome", "config.toml"), "")
	write(t, filepath.Join(h, "prime", "settings.json"), "{}")
	write(t, filepath.Join(h, "step", "config.toml"), "")
	write(t, filepath.Join(h, "pm", "config.json"), "{}")
	write(t, filepath.Join(h, "ab", "data", "cmd_config.json"), "{}")
	for id, dir := range map[string]string{
		"jcode":       filepath.Join(h, "jhome", "skills"),
		"prime-agent": filepath.Join(h, "prime", "skills"),
		"stepcode":    filepath.Join(h, "step", "my-agent", "skills"),
		"paimon":      filepath.Join(h, "pm", "skills"),
		"astrbot":     filepath.Join(h, "ab", "data", "skills"),
	} {
		if tg := targetByID(id); tg == nil || tg.Skills != dir {
			t.Errorf("%s's skills folder, moved, isn't %s: %+v", id, dir, tg)
		}
	}

	// Reasonix is found by asking its binary, so its target is made here:
	// skills/ in its home folder (agent.reasonixHome: REASONIX_HOME, else
	// %APPDATA%\reasonix on Windows, ~/.reasonix), never its state folder
	rx := filepath.Join(h, ".reasonix")
	reasonix := &agent.Agent{ID: "reasonix", Dir: rx, Path: filepath.Join(rx, "config.toml")}
	write(t, reasonix.Path, "[storage]\nstate = \"~/rx-state\"\n")
	if tg := targetOf(reasonix); tg == nil || tg.Skills != filepath.Join(rx, "skills") || tg.readsSharedDir() {
		t.Errorf("Reasonix's skills folder: %+v", tg)
	}
}
