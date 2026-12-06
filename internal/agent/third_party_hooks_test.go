package agent

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/proc"
)

const disabledPingIsland = `{
  "hooks": {
    "internal": {
      "entries": {
        "ping-island-openclaw": {
          "enabled": false
        }
      }
    }
  }
}`

// These commands and the event/command/timeout/matcher shape are emitted by
// Orca's Kimi hook service and CodeIsland's installKimiHooks. No hook is run.
const reportedOrcaHook = `if [ -f '/Users/reporter/.orca/agent-hooks/kimi-hook.sh' ] && [ -r '/Users/reporter/.orca/agent-hooks/kimi-hook.sh' ] && [ -x '/Users/reporter/.orca/agent-hooks/kimi-hook.sh' ]; then /bin/sh '/Users/reporter/.orca/agent-hooks/kimi-hook.sh'; else { command -p cat 2>/dev/null || cat; } >/dev/null 2>&1 || :; fi`

// Orca's other forms, from wrapPosixHookCommand's history (stablyai/orca):
// its first version, the plain cat drain (c3ab805d12, #8430) and, since
// 1.4.262, the pane guard.
const (
	orcaFirstHook = `if [ -x '/Users/reporter/.orca/agent-hooks/kimi-hook.sh' ]; then /bin/sh '/Users/reporter/.orca/agent-hooks/kimi-hook.sh'; fi`
	orcaCatHook   = `if [ -f '/Users/reporter/.orca/agent-hooks/kimi-hook.sh' ] && [ -r '/Users/reporter/.orca/agent-hooks/kimi-hook.sh' ] && [ -x '/Users/reporter/.orca/agent-hooks/kimi-hook.sh' ]; then /bin/sh '/Users/reporter/.orca/agent-hooks/kimi-hook.sh'; else cat >/dev/null 2>&1 || :; fi`
	orcaPaneHook  = `if [ -n "${ORCA_PANE_KEY-}${ORCA_AGENT_PANE-}" ] && [ -f '/Users/reporter/.orca/agent-hooks/kimi-hook.sh' ] && [ -r '/Users/reporter/.orca/agent-hooks/kimi-hook.sh' ] && [ -x '/Users/reporter/.orca/agent-hooks/kimi-hook.sh' ]; then /bin/sh '/Users/reporter/.orca/agent-hooks/kimi-hook.sh'; else { command -p cat 2>/dev/null || cat; } >/dev/null 2>&1 || :; fi`
)

// orcaKimiConfig is the block Orca's buildManagedKimiHooksBlock writes
// (src/main/kimi/kimi-hook-config-toml.ts): its markers, its nine events,
// SessionStart's resume matcher, timeout 10, one line apart.
func orcaKimiConfig(command string) string {
	b := "# >>> orca-managed-kimi-hooks (managed by Orca; do not edit) >>>\n"
	for _, ev := range []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "PostToolUseFailure", "PermissionRequest", "Stop", "StopFailure", "Interrupt"} {
		b += "[[hooks]]\nevent = \"" + ev + "\"\n"
		if ev == "SessionStart" {
			b += "matcher = \"^resume$\"\n"
		}
		b += "command = " + strconv.Quote(command) + "\ntimeout = 10\n"
	}
	return b + "# <<< orca-managed-kimi-hooks <<<\n"
}

// codeIslandKimiConfig is what CodeIsland's installKimiHooks writes
// (Sources/CodeIsland/ConfigInstaller.swift), in defaultEvents(.kimi)'s
// order: the bridge's absolute path, timeout 5 (Notification 600), and
// ".*" on the tool events only.
func codeIslandKimiConfig() string {
	b := ""
	for _, ev := range []string{"UserPromptSubmit", "PreToolUse", "PostToolUse", "PostToolUseFailure", "Stop", "SubagentStart", "SubagentStop", "SessionStart", "SessionEnd", "Notification", "PreCompact"} {
		timeout := "5"
		if ev == "Notification" {
			timeout = "600"
		}
		b += "[[hooks]]\nevent = \"" + ev + "\"\ncommand = \"/Users/reporter/.codeisland/codeisland-bridge --source kimi\"\ntimeout = " + timeout
		if ev == "PreToolUse" || ev == "PostToolUse" || ev == "PostToolUseFailure" {
			b += "\nmatcher = \".*\""
		}
		b += "\n\n"
	}
	return b
}

func integrationKimiHook(command string) string {
	return "[[hooks]]\nevent = \"PreToolUse\"\ncommand = " + strconv.Quote(command) + "\ntimeout = 10\nmatcher = \".*\"\n\n"
}

func integrationHookHome(t *testing.T, id, config string) (*Agent, func() *Agent) {
	t.Helper()
	home, _ := cindyDetectHome(t)
	for _, key := range []string{"KIMI_CODE_HOME", "KIMI_SHARE_DIR", "OPENCLAW_HOME", "OPENCLAW_STATE_DIR", "OPENCLAW_CONFIG_PATH", "OPENCLAW_PROFILE"} {
		t.Setenv(key, "")
	}
	makeAgent := func() *Agent { return kimi(home) }
	if id == "openclaw" {
		makeAgent = func() *Agent { return openClaw(home) }
	}
	a := makeAgent()
	writeAt(t, a.Path, config)
	writeAt(t, filepath.Join(a.Dir, "skills", "fixture", "SKILL.md"), "fixture")
	writeAt(t, filepath.Join(a.Dir, "logs", "fixture.log"), "fixture")
	proc.Forget()
	t.Cleanup(proc.Forget)
	return a, makeAgent
}

// #5302: known integrations alone passed both the config-file gate and the
// directory fallback, so neither command nor application was needed.
func TestThirdPartyHookOnlyConfigsAreNotAgents(t *testing.T) {
	orca := strings.Repeat(integrationKimiHook(reportedOrcaHook), 7)
	island := strings.Repeat(integrationKimiHook("~/.codeisland/codeisland-bridge --source kimi"), 11)
	for _, tc := range []struct{ name, id, config string }{
		{"Orca seven hooks", "kimi", orca},
		{"CodeIsland eleven hooks", "kimi", island},
		{"both eighteen hooks", "kimi", orca + island},
		{"disabled Ping Island", "openclaw", disabledPingIsland},
		{"Orca's file, current", "kimi", orcaKimiConfig(orcaPaneHook)},
		{"Orca's file, first version", "kimi", orcaKimiConfig(orcaFirstHook)},
		{"Orca's file, plain cat drain", "kimi", orcaKimiConfig(orcaCatHook)},
		{"CodeIsland's file", "kimi", codeIslandKimiConfig()},
		{"Orca and CodeIsland", "kimi", orcaKimiConfig(orcaPaneHook) + codeIslandKimiConfig()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, makeAgent := integrationHookHome(t, tc.id, tc.config)
			if a.Detected() || a.configHere() {
				t.Errorf("%s's integration-only config is installation evidence", a.Name)
			}
			// A shared folder cannot pass fallback: exercise the file gate alone.
			a.dirShared = true
			if a.Detected() {
				t.Error("integration-only file passed the config-file gate")
			}
			// Reject the file at pathOwn: it cannot re-enter via the directory.
			a = makeAgent()
			a.pathOwn = func() bool { return false }
			if a.Detected() {
				t.Error("integration-only file re-entered through directory fallback")
			}
			if got := readFile(a.Path); got != tc.config {
				t.Error("detection changed the user's integration config")
			}
		})
	}
}

func TestThirdPartyHookDetectionKeepsIndependentEvidence(t *testing.T) {
	for _, tc := range []struct{ id, config string }{
		{"kimi", integrationKimiHook(reportedOrcaHook)},
		{"openclaw", disabledPingIsland},
	} {
		for _, evidence := range []string{"CLI", "application", "own file"} {
			t.Run(tc.id+"/"+evidence, func(t *testing.T) {
				a, _ := integrationHookHome(t, tc.id, tc.config)
				switch evidence {
				case "CLI":
					bin := filepath.Join(t.TempDir(), exe(a.Bin))
					writeAt(t, bin, "fixture, never executed")
					if err := os.Chmod(bin, 0o755); err != nil {
						t.Fatal(err)
					}
					t.Setenv("PATH", filepath.Dir(bin))
					proc.Forget()
				case "application":
					// sign is the existing application's independent evidence gate.
					a.sign = func() bool { return true }
				case "own file":
					writeAt(t, filepath.Join(a.Dir, "history.jsonl"), "{}")
				}
				if !a.Detected() {
					t.Error("integration config hid independent installation evidence")
				}
			})
		}
	}
}

func TestThirdPartyHookDetectionKeepsUnknownConfigs(t *testing.T) {
	for _, tc := range []struct{ name, id, config string }{
		{"Kimi model", "kimi", "default_model = \"own\"\n" + integrationKimiHook(reportedOrcaHook)},
		{"Kimi user hook", "kimi", integrationKimiHook("~/bin/my-kimi-hook")},
		{"Kimi mixed hooks", "kimi", integrationKimiHook(reportedOrcaHook) + integrationKimiHook("~/bin/my-kimi-hook")},
		{"Kimi not an invocation", "kimi", integrationKimiHook("echo ~/.orca/agent-hooks/kimi-hook.sh")},
		{"Kimi extra command", "kimi", integrationKimiHook("~/.codeisland/codeisland-bridge --source kimi; ~/bin/mine")},
		{"Kimi other source", "kimi", integrationKimiHook("~/.codeisland/codeisland-bridge --source other")},
		{"Kimi unknown hook key", "kimi", integrationKimiHook(reportedOrcaHook) + "own_option = true\n"},
		{"Kimi unknown event", "kimi", strings.Replace(integrationKimiHook(reportedOrcaHook), "PreToolUse", "OwnEvent", 1)},
		{"Orca's pane guard, extra command", "kimi", integrationKimiHook(orcaPaneHook + "; ~/bin/mine")},
		{"Orca's first form, extra command", "kimi", integrationKimiHook(strings.Replace(orcaFirstHook, "; fi", "; ~/bin/mine; fi", 1))},
		{"Orca's guard, another script", "kimi", integrationKimiHook(strings.ReplaceAll(orcaPaneHook, "kimi-hook.sh", "mine.sh"))},
		{"Orca's guard, another drain", "kimi", integrationKimiHook(strings.Replace(orcaCatHook, "cat >/dev/null", "~/bin/mine >/dev/null", 1))},
		{"Orca's file with a model", "kimi", "default_model = \"own\"\n" + orcaKimiConfig(orcaPaneHook)},
		{"Kimi malformed", "kimi", "[[hooks]\ncommand = \"~/.orca/agent-hooks/kimi-hook.sh\"\n"},
		{"Kimi empty hooks", "kimi", "hooks = []\n"},
		{"Kimi empty", "kimi", ""},
		{"OpenClaw models", "openclaw", `{"models":{},"hooks":{"internal":{"entries":{"ping-island-openclaw":{"enabled":false}}}}}`},
		{"OpenClaw user hook", "openclaw", `{"hooks":{"internal":{"entries":{"mine":{"enabled":false}}}}}`},
		{"OpenClaw enabled", "openclaw", strings.Replace(disabledPingIsland, "false", "true", 1)},
		{"OpenClaw unknown entry key", "openclaw", strings.Replace(disabledPingIsland, `"enabled": false`, `"enabled": false, "own": true`, 1)},
		{"OpenClaw unknown hooks key", "openclaw", `{"hooks":{"own":true,"internal":{"entries":{"ping-island-openclaw":{"enabled":false}}}}}`},
		{"OpenClaw malformed", "openclaw", disabledPingIsland + "{"},
		{"OpenClaw empty", "openclaw", "{}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := integrationHookHome(t, tc.id, tc.config)
			if !a.Detected() {
				t.Error("unknown or agent-owned config was hidden")
			}
		})
	}
}

func TestThirdPartyHookRecognitionStaysAtOwnConfig(t *testing.T) {
	for _, tc := range []struct{ id, config string }{
		{"kimi", integrationKimiHook(reportedOrcaHook)},
		{"openclaw", disabledPingIsland},
	} {
		t.Run(tc.id, func(t *testing.T) {
			a, _ := integrationHookHome(t, tc.id, tc.config)
			if err := os.Rename(a.Path, filepath.Join(a.Dir, "own-config-backup")); err != nil {
				t.Fatal(err)
			}
			if !a.Detected() {
				t.Error("a different file was hidden because its bytes match an integration")
			}
			writeAt(t, a.Path, tc.config)
			if err := os.Remove(filepath.Join(a.Dir, "own-config-backup")); err != nil {
				t.Fatal(err)
			}
			other := *a
			other.ID = "other-agent"
			if !other.Detected() {
				t.Error("another agent's config was hidden")
			}
			if a.Detected() {
				t.Fatal("integration-only config unexpectedly detected")
			}
			own := "default_model = \"own\"\n" + tc.config
			if tc.id == "openclaw" {
				own = `{"models":{"providers":{}},"hooks":{"internal":{"entries":{"ping-island-openclaw":{"enabled":false}}}}}`
			}
			writeAt(t, a.Path, own)
			if !a.Detected() {
				t.Error("cached integration-only answer hid new agent settings")
			}
			writeAt(t, a.Path, tc.config)
			if a.Detected() {
				t.Error("cached agent settings kept an integration-only config detected")
			}
		})
	}
}

func TestThirdPartyHookKnownInvocations(t *testing.T) {
	for _, command := range []string{
		"~/.orca/agent-hooks/kimi-hook.sh",
		"/bin/sh '/Users/a user/.orca/agent-hooks/kimi-hook.sh'",
		`"/Users/a user/.codeisland/codeisland-bridge" --source kimi`,
		"'/Users/a user/.codeisland/codeisland-bridge' --source kimi",
	} {
		t.Run(command, func(t *testing.T) {
			a, _ := integrationHookHome(t, "kimi", integrationKimiHook(command))
			if a.Detected() {
				t.Error("known integration invocation is installation evidence")
			}
		})
	}
}
