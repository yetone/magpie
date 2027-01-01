package gateway

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// OpenCode, Pi and DeepSeek Harness read the whole disk and, but for dsh's
// sandbox, write it and run commands, with no option of their own that holds
// a run to its folder (#12173). Each loads a module it is given for one run
// and asks it before every call, so a sent comment's run is given magpie's:
// the folder's files, magpie's artifact tools and nothing else, as the other
// agents have it. Each starts nothing, or does nothing, when it can't load
// the module.

//go:embed sendguard/held.mjs
var guardHeld string

//go:embed sendguard/opencode.mjs
var guardOpencode string

//go:embed sendguard/pi.mjs
var guardPi string

//go:embed sendguard/dsh.mjs
var guardDsh string

// moduleHome is the folder the modules are written in; a var for tests.
var moduleHome = os.TempDir

// writeModule writes the module that holds an agent sent to dir, home when
// that is the user's home, as name in a new folder only this user can read.
// The folder starts with a dot, which is what the module writes nothing in:
// a comment can be sent to a run in the temp folder itself.
func writeModule(dir string, home bool, name, own string) (folder string, err error) {
	held, err := json.Marshal(map[string]any{"root": dir, "files": !home, "tools": sendArtifactTools, "ask": sentAsk})
	if err != nil {
		return "", err
	}
	if folder, err = os.MkdirTemp(moduleHome(), ".magpie-comment-*"); err != nil {
		return "", err
	}
	text := "const HELD = " + string(held) + ";\n" + guardHeld + "\n" + own
	if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o600); err != nil {
		os.RemoveAll(folder)
		return "", err
	}
	return folder, nil
}

// fileURL is p as a file: URL, which a module is imported by on Windows too.
func fileURL(p string) string {
	p = filepath.ToSlash(p)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// sendOpencode runs OpenCode's one-shot runner on prompt.
func sendOpencode(ctx context.Context, dir, prompt, bin, sid string, home bool) (string, error) {
	own, err := ownServer(ctx, "opencode", bin)
	if err != nil {
		return "", err
	}
	two := len(own) > 0
	tail := "export const MagpieHeld = held.server;\n"
	if two {
		tail = "export default held;\n"
	}
	guard, err := writeModule(dir, home, "index.js", guardOpencode+tail)
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(guard)
	args := append(append([]string{"run"}, own...), "--agent", "build", "--format", "json")
	if sid != "" {
		args = append(args, "--session", sid)
	}
	env := []string{"OPENCODE_CONFIG_CONTENT=" + opencodeHeld(os.Getenv("OPENCODE_CONFIG_CONTENT"), guard, two)}
	out, errb, err := sendRun(ctx, dir, prompt, env, bin, args...)
	said := opencodeText(out)
	if said == "" {
		return "", runError(err, errb, out)
	}
	return said, nil
}

// opencodeHeld is the configuration a sent OpenCode gets over every other:
// the module in guard, and a build agent that may do nothing, which the
// module puts the real rules in place of. had is the one the user set the
// same way, whose agents and rules give way. OpenCode 2 takes a module by
// its folder, 1 by the file's URL.
func opencodeHeld(had, guard string, two bool) string {
	c := map[string]any{}
	if json.Unmarshal([]byte(had), &c) != nil || c == nil {
		c = map[string]any{}
	}
	for _, k := range []string{"permission", "permissions", "agent", "agents", "mode", "default_agent"} {
		delete(c, k)
	}
	key, module := "plugin", fileURL(filepath.Join(guard, "index.js"))
	if two {
		key, module = "plugins", guard
		c["agents"] = map[string]any{"build": map[string]any{"mode": "primary", "disabled": false,
			"permissions": []any{map[string]string{"action": "*", "resource": "*", "effect": "deny"}}}}
	} else {
		c["agent"] = map[string]any{"build": map[string]any{"mode": "primary", "disable": false,
			"permission": map[string]string{"**": "deny"}}}
	}
	list, _ := c[key].([]any)
	c[key] = append(list, module)
	b, _ := json.Marshal(c)
	return string(b)
}

// sendPi runs Pi's one-shot runner on prompt. Pi doesn't start with an
// extension it can't load.
func sendPi(ctx context.Context, dir, prompt, bin, sid string, home bool) (string, error) {
	if err := takesModule(ctx, "pi", bin, "--session", "--extension"); err != nil {
		return "", err
	}
	guard, err := writeModule(dir, home, "magpie-held.mjs", guardPi)
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(guard)
	args := []string{"-p", "--extension", filepath.Join(guard, "magpie-held.mjs")}
	if sid != "" {
		args = append(args, "--session", sid)
	}
	out, errb, err := sendRun(ctx, dir, prompt, nil, bin, args...)
	if err != nil || strings.TrimSpace(string(out)) == "" {
		return "", runError(err, errb, out)
	}
	return string(out), nil
}

// dshGuard writes dsh's module and the patch of its profile that loads it,
// and is the folder and the patch. The patch has the runner need the service
// the module gives, so dsh ends with "startup failed" without it.
func dshGuard(dir string, home bool) (folder, patch string, err error) {
	folder, err = writeModule(dir, home, "magpie-held.mjs", guardDsh)
	if err != nil {
		return "", "", err
	}
	patch = filepath.Join(folder, "patch.yml")
	module, _ := json.Marshal(fileURL(filepath.Join(folder, "magpie-held.mjs")))
	text := "- id: headless-runner\n  inject: [headlessStartup, magpieHeld]\n" +
		"- insert:\n    - id: magpie-held\n      name: " + string(module) + "\n"
	if err := os.WriteFile(patch, []byte(text), 0o600); err != nil {
		os.RemoveAll(folder)
		return "", "", err
	}
	return folder, patch, nil
}

// takesModule is an error for an agent whose help doesn't name flag, the one
// that loads magpie's module. Every version's help names has.
func takesModule(ctx context.Context, agent, bin, has, flag string) error {
	said := agentHelp(ctx, bin, "--help")
	if namesFlag(said, flag) {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	n := sendAgentNames[agent]
	if !namesFlag(said, has) {
		return fmt.Errorf("%s didn't say which options it has, so the comment wasn't sent to it. Send it again.", n)
	}
	return fmt.Errorf("This version of %s can't be kept to the page's folder, so the comment wasn't sent to it. Update %s and send it again.", n, n)
}
