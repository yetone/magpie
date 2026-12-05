package library

// PI-Desktop's MCP servers, skills and instructions, as its host keeps
// them (crates/host-core and packages/agent-runtime, PI-Desktop v0.23.0).
//
// Its user-wide folder is $PI_DESKTOP_AGENTS_DIR when set, else ~/.agents
// (global_agents_dir in crates/host-core/src/agent_capabilities.rs).
//
// MCP: a file a server in its servers folder, <folder>/servers/<id>.json
// (mcp_servers.rs McpConfig):
//
//	{"id": "fs", "label": "fs", "transport": "stdio", "command": "npx",
//	  "args": […], "env": {…}, "timeoutSeconds": 120}
//
// or "transport": "http" with url and headers, which it speaks streamable
// HTTP to (apps/desktop/electron/main/user-mcp.ts); there is no SSE. It
// reads every *.json there in name order and takes a file it can parse
// whose id is a letter then at most 63 letters, digits, _ and -, the first
// by an id (scan_level), so the id in the file, not its name, is the
// server's. On or off is the app's own, in its data folder
// (agent-capabilities/mcp.json, on unless turned off), never in the file.
// env and headers go to the server as written, with no variable read in
// them; the host's fetch is Electron's net.fetch (0.24), so the router's
// entry here carries the hub key (hubServerFor, gateway.HubKey).
// timeoutSeconds bounds the start, and a call with at least its own
// 100 seconds (createEntry). A command is a name it finds on the user's
// PATH or a full path (resolveMcpCommand, "trusted"). The host lists the
// folder again as a session starts, so a server written while it runs is
// in the next chat.
//
// Skills: <folder>/skills, a *.md there or a folder's SKILL.md
// (user_skills.rs), a linked folder too.
//
// Instructions: ~/.pi/agent/AGENTS.md, that path whatever
// PI_CODING_AGENT_DIR says, put before a project's own in every session
// (GLOBAL_INSTRUCTION_PATH in packages/agent-runtime/src/
// project-instructions.ts): Pi's own file, so it is shared with the pi
// target (instrOwner writes it once).

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/lazyre"
)

// piDesktopAgentsDir is PI-Desktop's user-wide folder for the home folder
// h, or why it isn't known: a relative $PI_DESKTOP_AGENTS_DIR is read from
// wherever PI-Desktop was started.
func piDesktopAgentsDir(h string) (string, error) {
	env := appdir.Getenv("PI_DESKTOP_AGENTS_DIR")
	if env == "" {
		env = os.Getenv("PI_DESKTOP_AGENTS_DIR")
	}
	if d := strings.TrimSpace(env); d != "" {
		if !filepath.IsAbs(d) {
			return "", fmt.Errorf("PI_DESKTOP_AGENTS_DIR is a relative folder (%s), which PI-Desktop resolves from where it was started", d)
		}
		return filepath.Clean(d), nil
	}
	return filepath.Join(h, ".agents"), nil
}

// piDesktopIDRe is an id PI-Desktop reads a server by (valid_id).
var piDesktopIDRe = lazyre.New(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)

var errPIDesktopName = errors.New("PI-Desktop takes a server name that starts with a letter, of at most 64 letters, digits, - and _")

var errPIDesktopCommand = errors.New(`PI-Desktop runs a server's command by its name or its full path, without ".."`)

// piDesktopCommandOK is whether PI-Desktop runs cmd: a name with no
// folder in it, or a full path with no ".." (resolveMcpCommand).
func piDesktopCommandOK(cmd string) bool {
	if !strings.ContainsAny(cmd, `/\`) {
		return true
	}
	if slices.Contains(strings.FieldsFunc(cmd, func(r rune) bool { return r == '/' || r == '\\' }), "..") {
		return false
	}
	return filepath.IsAbs(cmd)
}

// piDesktopServer is a server file of the folder: where it is, and what
// it says.
type piDesktopServer struct {
	path string
	m    map[string]any
}

// piDesktopParses says m is a file PI-Desktop's McpConfig takes: an id, a
// label and a transport, each a string, and every other key it knows of
// the type it reads (a null only where it takes none).
func piDesktopParses(m map[string]any) bool {
	for _, k := range []string{"id", "label", "transport"} {
		if _, ok := m[k].(string); !ok {
			return false
		}
	}
	for _, k := range []string{"description", "command", "url"} {
		if v, ok := m[k]; ok && v != nil {
			if _, ok := v.(string); !ok {
				return false
			}
		}
	}
	if v, ok := m["args"]; ok {
		a, ok := v.([]any)
		if !ok {
			return false
		}
		for _, x := range a {
			if _, ok := x.(string); !ok {
				return false
			}
		}
	}
	for _, k := range []string{"env", "headers"} {
		if v, ok := m[k]; ok {
			o, ok := v.(map[string]any)
			if !ok {
				return false
			}
			for _, x := range o {
				if _, ok := x.(string); !ok {
					return false
				}
			}
		}
	}
	if v, ok := m["timeoutSeconds"]; ok && v != nil {
		n, ok := v.(float64)
		if !ok || n < 0 || n != float64(uint64(n)) {
			return false
		}
	}
	return true
}

// piDesktopScan is each server of the folder by its id, as PI-Desktop
// reads them: the *.json files in name order, the first by an id, none
// it can't parse.
func piDesktopScan(dir string) (map[string]piDesktopServer, error) {
	es, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]piDesktopServer{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]piDesktopServer{}
	for _, e := range es { // ReadDir's order is the names'
		p := filepath.Join(dir, e.Name())
		if !strings.EqualFold(filepath.Ext(e.Name()), ".json") || !isFile(p) {
			continue
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var m map[string]any
		if json.Unmarshal(raw, &m) != nil || m == nil || !piDesktopParses(m) {
			continue
		}
		id := m["id"].(string)
		if !piDesktopIDRe.MatchString(id) {
			continue
		}
		if _, ok := out[id]; !ok {
			out[id] = piDesktopServer{path: p, m: m}
		}
	}
	return out, nil
}

// piDesktopEntries is each server of the folder by its id.
func piDesktopEntries(dir string) (map[string]map[string]any, error) {
	ss, err := piDesktopScan(dir)
	if err != nil {
		return nil, err
	}
	out := make(map[string]map[string]any, len(ss))
	for id, s := range ss {
		out[id] = s.m
	}
	return out, nil
}

// piDesktopFiles are the server files of the folder there now, which a
// write may change.
func piDesktopFiles(dir string) []string {
	ss, _ := piDesktopScan(dir)
	var out []string
	for _, s := range ss {
		out = append(out, s.path)
	}
	slices.Sort(out)
	return out
}

// piDesktopPut writes the server o as name's: over the file that has its
// id, else as <name>.json, as PI-Desktop's own save names it. A file by
// that name PI-Desktop doesn't read as this server is the user's, and
// left alone.
func piDesktopPut(dir, name string, o ordered) error {
	ss, err := piDesktopScan(dir)
	if err != nil {
		return err
	}
	p := filepath.Join(dir, name+".json")
	if s, ok := ss[name]; ok {
		p = s.path
	} else if _, err := os.Lstat(p); err == nil {
		return fmt.Errorf("%s is there already, and PI-Desktop doesn't read it as %s: magpie leaves it alone", p, name)
	}
	entry := append(ordered{{"id", name}}, slices.DeleteFunc(slices.Clone(o), func(e kv) bool { return e.k == "id" })...)
	b, err := json.MarshalIndent(entry, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	_, statErr := os.Stat(p)
	if err := edit.WriteAtomic(p, b); err != nil {
		return err
	}
	if errors.Is(statErr, fs.ErrNotExist) {
		// it holds the server's tokens
		return os.Chmod(p, 0o600)
	}
	return nil
}

// piDesktopDel takes out the file that has the server by that id.
func piDesktopDel(dir, name string) error {
	ss, err := piDesktopScan(dir)
	if err != nil {
		return err
	}
	s, ok := ss[name]
	if !ok {
		return nil
	}
	if err := os.Remove(s.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
