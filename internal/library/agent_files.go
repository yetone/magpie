package library

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tidwall/gjson"
	"github.com/tidwall/jsonc"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
	"gopkg.in/yaml.v3"
)

// Agents' own settings, carried by a backup or a sync when the user ticks
// them: Claude Code's settings.json, Codex's config.toml, Pi's
// settings.json and omp's config.yml, key by key. What is carried is only what the user set
// for the agent itself (a theme, permissions, a sandbox mode). Left out:
//
//   - what magpie writes there and works out again on each computer (the
//     model, the gateway's address, the status line, the env block), and
//     anything else that names magpie or its port;
//   - what the Library carries already (hooks, MCP servers, plugins, its
//     own permission rules);
//   - what holds a secret: a key named for one (token, key, password,
//     auth…), a value that looks like one, and the helpers that hand one
//     out (apiKeyHelper, otelHeadersHelper);
//   - what belongs to this computer's sign-in or folders (Codex's
//     profiles, projects and login method, Pi's packages and extensions).
//
// A value under the home folder is carried home-relative and put back
// under the other computer's home, in its own separators.
//
// Putting them in never takes a key out and never overwrites a file
// unseen: a key the incoming copy doesn't have stays, a list of
// permission rules gets the incoming rules added to its own, magpie's own
// keys here stay as they are, and every file about to be written is
// copied first into magpie's backups folder (BackupDir).

// AgentFile is one agent's settings file, as its keys.
type AgentFile struct {
	Agent string `json:"agent"`
	// Unread: the file is there but couldn't be read or parsed, so what it
	// holds is unknown; a sync keeps the copy it had
	Unread bool       `json:"unread,omitempty"`
	Keys   []AgentKey `json:"keys,omitempty"`
}

// AgentKey is one key path and its value, JSON; Merge marks a list put in
// as a union with the list there.
type AgentKey struct {
	Path  []string        `json:"path"`
	Value json.RawMessage `json:"value"`
	Merge bool            `json:"merge,omitempty"`
}

// AgentFilesResult is what putting agents' settings in did.
type AgentFilesResult struct {
	// Written are the agents whose file changed
	Written []string `json:"written,omitempty"`
	// Backup is where each file was copied before it was written
	Backup   string    `json:"backup,omitempty"`
	Problems []Problem `json:"problems,omitempty"`
}

// agentFile is one agent's settings file and the rules for what of it is
// carried.
type agentFile struct {
	agent  string
	format string // "json", "toml", or "yaml"
	path   func() string
	// shared reports that the file's folder may belong to another agent
	// (omp under PI_CODING_AGENT_DIR), so a missing file gets none created
	shared func() bool
	// left reports a key path that isn't carried, whatever it holds
	left func(p []string) bool
	// merged are the lists put in as a union
	merged [][]string
}

// homeMark stands for the home folder in a carried value; it can't be in
// a settings file, so it never stands for anything else.
const homeMark = "\x00home\x00"

// agentFileSpecs are the files carried; a var for tests.
var agentFileSpecs = func() []agentFile {
	return []agentFile{
		{
			agent:  "claude",
			format: "json",
			path:   func() string { return filepath.Join(claudeDir(), "settings.json") },
			left: keysUnder(
				// magpie's own (Claude Code's field keys, its synced keys)
				"env", "model", "modelPicker", "modelSettings", "autoCompactWindow", "advisorModel",
				"effortLevel", "ultracode", "availableModels",
				// sign-in and credential helpers
				"apiKeyHelper", "awsAuthRefresh", "awsCredentialExport", "otelHeadersHelper",
				"forceLoginMethod", "forceLoginOrgUUID", "primaryApiKey",
				// the Library's
				"hooks", "enabledPlugins", "extraKnownMarketplaces", "mcpServers",
				"enabledMcpjsonServers", "disabledMcpjsonServers", "enableAllProjectMcpServers",
			),
			merged: [][]string{
				{"permissions", "allow"}, {"permissions", "deny"}, {"permissions", "ask"},
				{"permissions", "additionalDirectories"},
			},
		},
		{
			agent:  "codex",
			format: "toml",
			path:   func() string { return filepath.Join(codexDir(), "config.toml") },
			left: func(p []string) bool {
				// model, model_provider(s), model_reasoning_effort,
				// model_catalog_json…: magpie's
				if strings.HasPrefix(p[0], "model") || strings.HasSuffix(p[0], "_model") {
					return true
				}
				return keysUnder(
					"openai_base_url", "experimental_realtime_ws_base_url", "chatgpt_base_url", "oss_provider", "forced_login_method",
					"forced_chatgpt_workspace_id", "cli_auth_credentials_store", "mcp_oauth_credentials_store",
					"profile", "profiles", "projects", "mcp_servers", "shell_environment_policy",
					"hooks", "skills", "plugins", "marketplaces",
					"agents.default_subagent_model", "agents.default_subagent_reasoning_effort",
					"memories", "desktop", "features.async_compaction", "features."+codexStatusFeature,
					"tui.status_line_provider",
				)(p)
			},
		},
		{
			agent:  "pi",
			format: "json",
			path:   func() string { return filepath.Join(agent.PiDir(home()), "settings.json") },
			left: keysUnder(
				"defaultProvider", "defaultModel", "defaultThinkingLevel", "enabledModels",
				"packages", "extensions", "skills", "prompts", "themes", "subagents",
			),
		},
		{
			agent:  "omp",
			format: "yaml",
			path: func() string {
				p, _ := agent.OmpConfigPath(home())
				return p
			},
			shared: func() bool {
				_, sh := agent.OmpConfigPath(home())
				return sh
			},
			left: keysUnder(
				// magpie's own (omp.go, omp_advisor.go)
				"modelRoles", "retry.fallbackChains", "enabledModels", "task.agentModelOverrides",
				"defaultThinkingLevel", "advisor",
				// the Library's and local installs (mirroring Pi)
				"packages", "extensions", "skills", "prompts", "themes", "subagents", "hooks", "mcpServers",
				// provider / model definitions stay local (models.yml is separate)
				"providers", "models",
			),
		},
	}
}

// codexStatusFeature is the feature Codex's status line provider needs,
// which magpie turns on with it (agent/codex_statusline.go).
const codexStatusFeature = "tui_extensions_statusline"

// keysUnder reports a key path that is one of keys (dotted), or under one.
func keysUnder(keys ...string) func(p []string) bool {
	split := make([][]string, len(keys))
	for i, k := range keys {
		split[i] = strings.Split(k, ".")
	}
	return func(p []string) bool {
		for _, k := range split {
			if len(p) >= len(k) && slices.Equal(p[:len(k)], k) {
				return true
			}
		}
		return false
	}
}

// CollectAgentFiles reads each agent's settings file here: an agent
// whose file isn't there has no entry.
func CollectAgentFiles() []AgentFile {
	ownRules := map[string]bool{}
	if l, err := readSaved(); err == nil && l != nil {
		if a := l.Applied["claude"]; a != nil {
			for _, r := range slices.Concat(a.RouterRules, a.ToolRules) {
				ownRules[r] = true
			}
		}
	}
	var out []AgentFile
	for _, s := range agentFileSpecs() {
		doc, ok, err := readAgentFile(s)
		if !ok {
			continue
		}
		if err != nil {
			out = append(out, AgentFile{Agent: s.agent, Unread: true})
			continue
		}
		out = append(out, AgentFile{Agent: s.agent, Keys: carriedKeys(s, doc, ownRules, home())})
	}
	return out
}

// readAgentFile is s's file as a document; ok is false for one that
// isn't there, and err says why one that is couldn't be read.
func readAgentFile(s agentFile) (map[string]any, bool, error) {
	raw, err := os.ReadFile(s.path())
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, true, err
	}
	doc, err := parseAgentFile(s.format, raw)
	return doc, true, err
}

func parseAgentFile(format string, raw []byte) (map[string]any, error) {
	raw = edit.TrimBOM(raw)
	doc := map[string]any{}
	if len(bytes.TrimSpace(raw)) == 0 {
		return doc, nil
	}
	switch format {
	case "toml":
		if err := edit.UnmarshalTOML(raw, &doc); err != nil {
			return nil, err
		}
		return doc, nil
	case "yaml":
		var v any
		if err := yaml.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		if v == nil {
			return doc, nil
		}
		m, ok := v.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("top level is not an object")
		}
		return m, nil
	}
	d := json.NewDecoder(bytes.NewReader(jsonc.ToJSON(raw)))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("top level is not an object")
	}
	return m, nil
}

// leaf is one value of a document at its key path.
type leaf struct {
	path []string
	v    any
}

// leaves are doc's values, an object's each by its own path, sorted by
// path; a list is one value.
func leaves(doc map[string]any) []leaf {
	var out []leaf
	var walk func(p []string, m map[string]any)
	walk = func(p []string, m map[string]any) {
		for k, v := range m {
			at := append(slices.Clone(p), k)
			if sub, ok := v.(map[string]any); ok && len(sub) > 0 {
				walk(at, sub)
				continue
			}
			out = append(out, leaf{at, v})
		}
	}
	walk(nil, doc)
	slices.SortFunc(out, func(a, b leaf) int { return slices.Compare(a.path, b.path) })
	return out
}

// carriedKeys are the keys of doc that go, s's rules applied: home is this
// computer's home folder, ownRules the permission rules the Library put
// in.
func carriedKeys(s agentFile, doc map[string]any, ownRules map[string]bool, home string) []AgentKey {
	ls := leaves(doc)
	// a value that names magpie or holds a secret takes the object it is
	// in with it (a status line's type without its command is no use).
	// Each is judged with home as homeMark, as it goes: the home folder's
	// own name (a user named magpie) says nothing of the value
	tainted := map[string]bool{}
	isMerged := func(p []string) bool {
		return slices.ContainsFunc(s.merged, func(m []string) bool { return slices.Equal(m, p) })
	}
	for _, l := range ls {
		if isMerged(l.path) || s.left(l.path) {
			continue
		}
		if secretPath(l.path) || !plainValue(homeOut(l.v, home)) {
			if len(l.path) > 1 {
				tainted[strings.Join(l.path[:len(l.path)-1], "\x00")] = true
			} else {
				tainted[l.path[0]] = true
			}
		}
	}
	var out []AgentKey
	for _, l := range ls {
		if s.left(l.path) || inTainted(l.path, tainted) {
			continue
		}
		v := l.v
		merge := isMerged(l.path)
		if merge {
			list, ok := v.([]any)
			if !ok {
				continue
			}
			var kept []any
			for _, e := range list {
				if str, ok := e.(string); ok && ownRules[str] {
					continue
				}
				if str, ok := e.(string); ok && s.agent == "claude" && str == "Artifact" && l.path[1] == "deny" {
					continue // magpie's, while Magpie Artifacts takes its place
				}
				if !plainValue(homeOut(e, home)) {
					continue
				}
				kept = append(kept, e)
			}
			if len(kept) == 0 {
				continue
			}
			// in one order, whatever this file's: two computers with the
			// same items carry the same list, so a sync is done once
			// both have them
			slices.SortFunc(kept, func(a, b any) int {
				x, _ := encodeValue(a)
				y, _ := encodeValue(b)
				return strings.Compare(string(x), string(y))
			})
			v = kept
		}
		raw, ok := encodeValue(homeOut(v, home))
		if !ok {
			continue
		}
		out = append(out, AgentKey{Path: l.path, Value: raw, Merge: merge})
	}
	return out
}

func inTainted(p []string, tainted map[string]bool) bool {
	for i := 1; i <= len(p); i++ {
		if tainted[strings.Join(p[:i], "\x00")] {
			return true
		}
	}
	return false
}

// secretPath reports a key path a part of which is named for a secret.
func secretPath(p []string) bool {
	return slices.ContainsFunc(p, func(k string) bool { return redact.SecretName(k) || redact.SecretHeader(k) })
}

// plainValue reports a value that neither names magpie nor holds a secret,
// in any string inside it or any key of an object in it.
func plainValue(v any) bool {
	switch x := v.(type) {
	case string:
		return !namesMagpie(x) && !secretText(x)
	case []any:
		return !slices.ContainsFunc(x, func(e any) bool { return !plainValue(e) })
	case map[string]any:
		for k, e := range x {
			if redact.SecretName(k) || redact.SecretHeader(k) || !plainValue(k) || !plainValue(e) {
				return false
			}
		}
	}
	return true
}

// namesMagpie reports text that is magpie's: its name, its folder, or
// its gateway's address.
func namesMagpie(s string) bool {
	l := strings.ToLower(s)
	if strings.Contains(l, "magpie") || strings.Contains(s, settings.Dir()) {
		return true
	}
	if d, ok := homeOut(settings.Dir(), home()).(string); ok && strings.Contains(s, d) {
		return true // as it goes, home as homeMark
	}
	for _, port := range []string{gateway.Port(), strconv.Itoa(settings.DefaultPort)} {
		if port == "" {
			continue
		}
		for _, h := range []string{"127.0.0.1:", "localhost:", "[::1]:", "0.0.0.0:"} {
			if strings.Contains(l, h+port) {
				return true
			}
		}
	}
	return false
}

// secretText reports text that looks like a credential.
func secretText(s string) bool {
	l := strings.ToLower(strings.TrimSpace(s))
	return strings.HasPrefix(l, "bearer ") || strings.HasPrefix(l, "basic ") || redact.Scrub(s) != s
}

// homeOut is v with the home folder in each string as homeMark: a path
// under it with the rest in '/'.
func homeOut(v any, home string) any {
	if home == "" {
		return v
	}
	switch x := v.(type) {
	case string:
		if x == home {
			return homeMark
		}
		for _, sep := range []string{"/", `\`} {
			if rest, ok := strings.CutPrefix(x, home+sep); ok {
				return homeMark + "/" + filepath.ToSlash(strings.ReplaceAll(rest, `\`, "/"))
			}
		}
		return replaceHome(x, home, homeMark)
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = homeOut(e, home)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = homeOut(e, home)
		}
		return out
	}
	return v
}

// replaceHome is s with each home in it that a path goes on from (not
// /Users/ann in /Users/anna) as with.
func replaceHome(s, home, with string) string {
	var b strings.Builder
	for {
		i := strings.Index(s, home)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		end := i + len(home)
		if end < len(s) && !strings.ContainsRune(`/\"' )]:;,`+"`", rune(s[end])) {
			b.WriteString(s[:end])
			s = s[end:]
			continue
		}
		b.WriteString(s[:i])
		b.WriteString(with)
		s = s[end:]
	}
}

// homeIn is v with homeMark as home, a path under it in this system's
// separators.
func homeIn(v any, home string) any {
	switch x := v.(type) {
	case string:
		if rest, ok := strings.CutPrefix(x, homeMark+"/"); ok && !strings.Contains(rest, homeMark) {
			return filepath.Join(home, filepath.FromSlash(rest))
		}
		return strings.ReplaceAll(x, homeMark, home)
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = homeIn(e, home)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = homeIn(e, home)
		}
		return out
	}
	return v
}

// encodeValue is v as JSON, a number as the file has it (a TOML float
// with its ".0", so it stays a float); ok is false for a value JSON
// can't hold (a TOML date).
func encodeValue(v any) (json.RawMessage, bool) {
	var b bytes.Buffer
	if !encodeInto(&b, v) {
		return nil, false
	}
	return b.Bytes(), true
}

func encodeInto(b *bytes.Buffer, v any) bool {
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case bool, string, json.Number, int64, uint64, int:
		j, err := json.Marshal(x)
		if err != nil {
			return false
		}
		b.Write(j)
	case float64:
		if math.IsInf(x, 0) || math.IsNaN(x) {
			return false
		}
		s := strconv.FormatFloat(x, 'g', -1, 64)
		if !strings.ContainsAny(s, ".eE") {
			s += ".0"
		}
		b.WriteString(s)
	case []any:
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			if !encodeInto(b, e) {
				return false
			}
		}
		b.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			kj, _ := json.Marshal(k)
			b.Write(kj)
			b.WriteByte(':')
			if !encodeInto(b, x[k]) {
				return false
			}
		}
		b.WriteByte('}')
	default:
		return false // a TOML date or time
	}
	return true
}

// decodeValue is a carried value as a document's.
func decodeValue(raw json.RawMessage) (any, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	err := d.Decode(&v)
	return v, err
}

// sameValue reports two values that are the same as JSON.
func sameValue(a, b any) bool {
	ea, ok1 := encodeValue(a)
	eb, ok2 := encodeValue(b)
	return ok1 && ok2 && bytes.Equal(ea, eb)
}

// lookup is the value at p in doc.
func lookup(doc map[string]any, p []string) (any, bool) {
	var cur any = doc
	for _, k := range p {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = m[k]; !ok {
			return nil, false
		}
	}
	return cur, true
}

// PutAgentFiles puts agents' settings, as CollectAgentFiles read them on
// another computer, into this one's.
func PutAgentFiles(fs []AgentFile) (*AgentFilesResult, error) {
	mu.Lock()
	defer mu.Unlock()
	res := &AgentFilesResult{}
	b := newBackups()
	specs := map[string]agentFile{}
	for _, s := range agentFileSpecs() {
		specs[s.agent] = s
	}
	for _, f := range fs {
		s, ok := specs[f.Agent]
		if !ok || f.Unread || len(f.Keys) == 0 {
			continue
		}
		wrote, err := putAgentFile(s, f, b)
		if err != nil {
			res.Problems = append(res.Problems, Problem{Agent: f.Agent, What: "settings", Error: err.Error()})
			continue
		}
		if wrote {
			res.Written = append(res.Written, f.Agent)
		}
	}
	if b.dir != "" {
		res.Backup = b.dir
		pruneBackups()
	}
	return res, nil
}

// putAgentFile puts f's keys into s's file here, reporting whether it
// changed it.
func putAgentFile(s agentFile, f AgentFile, b *backups) (bool, error) {
	path := s.path()
	doc, there, err := readAgentFile(s)
	if err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	if !there {
		if s.shared != nil && s.shared() {
			return false, nil // folder is shared with another agent; missing file means this agent isn't set up here
		}
		if _, err := os.Stat(filepath.Dir(path)); err != nil {
			return false, nil // the agent isn't here
		}
		doc = map[string]any{}
	}
	h := home()
	var kvs []edit.KV
	for _, k := range f.Keys {
		if len(k.Path) == 0 || s.left(k.Path) || secretPath(k.Path) {
			continue
		}
		v, err := decodeValue(k.Value)
		if err != nil || !plainValue(v) {
			continue
		}
		v = homeIn(v, h)
		cur, has := lookup(doc, k.Path)
		if has && !k.Merge {
			if _, isObj := cur.(map[string]any); isObj {
				continue // a table here where the other computer has a value
			}
		}
		if k.Merge {
			add, ok := v.([]any)
			if !ok {
				continue
			}
			list, _ := cur.([]any)
			if has && list == nil {
				continue // not a list here
			}
			merged := slices.Clone(list)
			for _, e := range add {
				if !slices.ContainsFunc(merged, func(m any) bool { return sameValue(m, e) }) {
					merged = append(merged, e)
				}
			}
			if len(merged) == len(list) {
				continue
			}
			v = merged
		} else if has && sameValue(cur, v) {
			continue
		}
		if parentNotTable(doc, k.Path) {
			continue // a value here where the other computer has a table
		}
		p, ok := agentKeyPath(k.Path)
		if !ok {
			continue
		}
		raw, ok := encodeValue(v)
		if !ok {
			continue
		}
		if s.format == "toml" || s.format == "yaml" {
			kvs = append(kvs, edit.KV{Path: p, Value: raw})
		} else {
			kvs = append(kvs, edit.KV{Path: p, Value: v})
		}
	}
	if len(kvs) == 0 {
		return false, nil
	}
	if err := b.keep(s.agent, path); err != nil {
		return false, err
	}
	set := func(kvs ...edit.KV) error {
		switch s.format {
		case "toml":
			return edit.SetTOML(path, kvs...)
		case "yaml":
			return edit.SetYAML(path, kvs...)
		}
		return edit.SetJSON(path, kvs...)
	}
	if set(kvs...) == nil {
		return true, nil
	}
	// one key the file can't take (a TOML array of tables written as a
	// list) leaves the others going in, each in a write of its own that
	// is checked before it replaces the file
	var errs []string
	wrote := false
	for _, kv := range kvs {
		if err := set(kv); err != nil {
			errs = append(errs, err.Error())
		} else {
			wrote = true
		}
	}
	if len(errs) > 0 {
		return wrote, errors.New(strings.Join(errs, "; "))
	}
	return wrote, nil
}

// parentNotTable reports a path one of whose parents is a value, not an
// object, in doc.
func parentNotTable(doc map[string]any, p []string) bool {
	var cur any = doc
	for _, k := range p[:len(p)-1] {
		m, ok := cur.(map[string]any)
		if !ok {
			return true
		}
		if cur, ok = m[k]; !ok {
			return false
		}
	}
	_, ok := cur.(map[string]any)
	return !ok
}

// agentKeyPath is p as one edit key path; ok is false for a key it can't
// name.
func agentKeyPath(p []string) (string, bool) {
	parts := make([]string, len(p))
	for i, k := range p {
		if k == "" || strings.ContainsAny(k, "\x00\n\r") {
			return "", false
		}
		parts[i] = gjson.Escape(k)
	}
	return strings.Join(parts, "."), true
}

// AgentFilesChanged is when an agent's settings file here last changed.
func AgentFilesChanged() time.Time {
	var t time.Time
	for _, s := range agentFileSpecs() {
		if st, err := os.Stat(s.path()); err == nil && st.ModTime().After(t) {
			t = st.ModTime()
		}
	}
	return t
}
