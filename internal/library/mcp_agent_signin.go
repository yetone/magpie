package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/mcpauth"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// An agent can sign in to a remote MCP server itself: Claude Code's /mcp
// does, and keeps the tokens in its own .credentials.json; `codex mcp
// login` does, keeping them in its keyring or, when its config's
// mcp_oauth_credentials_store is file or the keyring is missing, in a
// .credentials.json of its own. magpie's check connects without them, so
// such a server answers it 401 and its row said "needs sign-in" while the
// agent used it fine (CyberCaius on Discord: the server signed in to in
// Claude Code in WSL). The check says which agents hold their own sign-in
// instead, from the files; the keychain only on the user's click (below).
//
// Every target is read where it keeps its files, so an agent in a running
// WSL distro is read under the distro's home (wslTargetOf), as its
// settings are; a stopped distro has no target and is never started for
// this.

// ownSignIns are the agents signed in to a server themselves, by
// signInKey of the server's name and URL.
type ownSignIns map[string][]string

func signInKey(name, url string) string {
	return name + "\n" + strings.TrimRight(url, "/")
}

// of are the agents signed in to s on their own; none for a command.
func (o ownSignIns) of(s *Server) []string {
	if s.Transport == "stdio" {
		return nil
	}
	return o[signInKey(s.Name, s.URL)]
}

// claudeCredentials is the part of Claude Code's .credentials.json that
// holds its MCP sign-ins: mcpOAuth, keyed "<server name>|<16 hex of the
// server's type, url and headers>", each entry naming its server and URL
// (Claude Code 2.1.310's td and its token save). An entry with neither
// token is a sign-in started and not finished, which Claude Code itself
// doesn't count as one.
type claudeCredentials struct {
	MCPOAuth map[string]struct {
		ServerName   string `json:"serverName"`
		ServerURL    string `json:"serverUrl"`
		AccessToken  string `json:"accessToken"`
		RefreshToken string `json:"refreshToken"`
	} `json:"mcpOAuth"`
}

// claudeCredentialsOf is Claude Code's .credentials.json for t, beside its
// settings.json (in its config folder, a WSL distro's for one there); ""
// for any other agent.
func claudeCredentialsOf(t *Target) string {
	if id, _, _ := strings.Cut(t.Agent.ID, "@"); id != "claude" || t.Settings == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(t.Settings), ".credentials.json")
}

// codexCredentials is the part of Codex's .credentials.json that holds its
// MCP sign-ins: an entry per server, under the key codex-rs's
// compute_store_key makes of its name and a 16 hex of the hash of its
// config, each entry naming its server and URL with the tokens flattened
// into it (codex-rs's rmcp-client/src/oauth.rs, its FallbackTokenEntry —
// the file holds those, not the StoredOAuthTokens of the login's memory).
// An entry with neither token is a sign-in started and not finished, and
// one of the executor's (executor_owned) is no `codex mcp login`: codex
// itself answers no host's lookup with either.
type codexCredentials map[string]struct {
	ServerName    string `json:"server_name"`
	ServerURL     string `json:"server_url"`
	AccessToken   string `json:"access_token"`
	RefreshToken  string `json:"refresh_token"`
	ExecutorOwned bool   `json:"executor_owned"`
}

// codexCredentialsOf is Codex's .credentials.json for t, beside the
// config.toml the target already has (in CODEX_HOME, a WSL distro's for
// one there), where codex-rs's own read of the file is; "" for any other
// agent.
func codexCredentialsOf(t *Target) string {
	if id, _, _ := strings.Cut(t.Agent.ID, "@"); id != "codex" || t.MCP == nil || t.MCP.Path == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(t.MCP.Path), ".credentials.json")
}

// readOwnSignIns reads each target's own MCP sign-ins. A file that can't
// be read or parsed says nothing of the agent: it is left out, and the
// check's own answer stands.
func readOwnSignIns() ownSignIns {
	out := ownSignIns{}
	for _, t := range Targets() {
		if p := claudeCredentialsOf(t); p != "" {
			out.readClaude(t.Agent.ID, p)
		}
		if p := codexCredentialsOf(t); p != "" {
			out.readCodex(t.Agent.ID, p)
		}
	}
	for _, ids := range out {
		slices.Sort(ids)
	}
	return out
}

// add names agent as signed in to a server called name at url.
func (o ownSignIns) add(agent, name, url string) {
	key := signInKey(name, url)
	if !slices.Contains(o[key], agent) {
		o[key] = append(o[key], agent)
	}
}

// readClaude adds the sign-ins of the Claude Code whose credentials are at
// p: its mcpOAuth entries, the key's prefix naming the server when the
// entry itself doesn't.
func (o ownSignIns) readClaude(agent, p string) {
	b, err := os.ReadFile(p)
	if err != nil {
		return
	}
	o.addClaude(agent, b)
}

// addClaude adds the sign-ins of Claude Code's credentials b, read from
// its file or its keychain item.
func (o ownSignIns) addClaude(agent string, b []byte) {
	var c claudeCredentials
	if json.Unmarshal(b, &c) != nil {
		return
	}
	for k, e := range c.MCPOAuth {
		if e.AccessToken == "" && e.RefreshToken == "" || e.ServerURL == "" {
			continue
		}
		name := e.ServerName
		if name == "" {
			name, _, _ = strings.Cut(k, "|")
		}
		o.add(agent, name, e.ServerURL)
	}
}

// readCodex adds the sign-ins of the Codex whose credentials are at p: its
// file fallback's entries, each naming its server itself; the executor's
// say nothing of a `codex mcp login`.
func (o ownSignIns) readCodex(agent, p string) {
	b, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var c codexCredentials
	if json.Unmarshal(b, &c) != nil {
		return
	}
	for _, e := range c {
		if e.AccessToken == "" && e.RefreshToken == "" || e.ServerURL == "" || e.ExecutorOwned {
			continue
		}
		o.add(agent, e.ServerName, e.ServerURL)
	}
}

// On a Mac Claude Code keeps its sign-ins, its MCP servers' among them, in
// its keychain item rather than the file, and `codex mcp login` keeps
// Codex's in the login keychain (its keyring) unless its config says file
// (qingnianxiaozhe on X: Figma signed in to in Claude Code, Codex and agy,
// and the row said "needs sign-in"). Reading Claude Code's item can ask
// the user ("magpie wants to use your confidential information"), so it
// is never read on its own: only when the user clicks the server's status
// to look (CheckServersLooking). Codex's item is only looked for, by its
// name, which reads no secret and asks nobody: it is there while codex
// holds a sign-in (codex-rs deletes it on logout).

// keychainAsk bounds one keychain read: with the screen locked, `security`
// waits for an answer to its prompt nobody can give (#9846). It is the
// time to answer one the user can.
const keychainAsk = 2 * time.Minute

// keychainHere is whether this computer has the keychain the agents keep
// their sign-ins in.
var keychainHere = runtime.GOOS == "darwin"

// keychainSecret reads the data of the generic password item of service,
// whatever its account: nil when there is none, an error when it couldn't
// be read (its prompt turned down).
var keychainSecret = func(ctx context.Context, service string) ([]byte, error) {
	if settings.KeychainOff() {
		return nil, errKeychainOff
	}
	ctx, cancel := context.WithTimeout(ctx, keychainAsk)
	defer cancel()
	out, err := proc.OutputOf(proc.CommandContext(ctx, "security", "find-generic-password", "-s", service, "-w"))
	if err != nil {
		return nil, keychainMissing(err)
	}
	return keychainData(bytes.TrimSpace(out)), nil
}

// keychainHas says whether there is a generic password item of service
// and account: its attributes, without -w, which asks nobody.
var keychainHas = func(ctx context.Context, service, account string) (bool, error) {
	if settings.KeychainOff() {
		return false, errKeychainOff
	}
	ctx, cancel := context.WithTimeout(ctx, keychainAsk)
	defer cancel()
	err := proc.RunOf(proc.CommandContext(ctx, "security", "find-generic-password", "-s", service, "-a", account))
	if err != nil {
		return false, keychainMissing(err)
	}
	return true, nil
}

// errKeychainOff is an item left unread while MAGPIE_NO_KEYCHAIN is set
// (settings.KeychainOff): unknown, not missing.
var errKeychainOff = errors.New("MAGPIE_NO_KEYCHAIN is set: magpie leaves the system keychain alone")

// keychainMissing is nil for security's "no such item" (exit 44), and err
// for anything else, which says nothing of whether there is one.
func keychainMissing(err error) error {
	var xe *exec.ExitError
	if errors.As(err, &xe) && xe.ExitCode() == 44 {
		return nil
	}
	return err
}

// keychainData is an item's data as `security -w` prints it: as hex when
// it was written over more than one line.
func keychainData(out []byte) []byte {
	if len(out) == 0 || len(out)%2 != 0 || out[0] == '{' {
		return out
	}
	if b, err := hex.DecodeString(string(out)); err == nil && json.Valid(b) {
		return b
	}
	return out
}

// codexKeyringService is the keyring service `codex mcp login` saves a
// sign-in under (KEYRING_SERVICE in codex-rs's rmcp-client/src/oauth.rs).
const codexKeyringService = "Codex MCP Credentials"

// codexStoreKeys are the keyring accounts codex-rs's compute_store_key
// can make of a server's name and URL: the name, "|" and 16 hex of the
// SHA-256 of {"type":"http","url":…,"headers":{}} as serde_json writes it.
// The codex binary has serde_json's preserve_order (its tui asks for it),
// which keeps that order; a build without it sorts the keys.
func codexStoreKeys(name, url string) []string {
	u := jsonText(url)
	var keys []string
	for _, p := range []string{
		`{"type":"http","url":` + u + `,"headers":{}}`,
		`{"headers":{},"type":"http","url":` + u + `}`,
	} {
		sum := sha256.Sum256([]byte(p))
		keys = append(keys, name+"|"+hex.EncodeToString(sum[:])[:16])
	}
	return keys
}

// jsonText is s as a JSON string, as serde_json writes one: no escaped <,
// > or &.
func jsonText(s string) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(s)
	return strings.TrimSuffix(b.String(), "\n")
}

// looked are the keychain's sign-ins a click found, by signInKey, for the
// rest of the session: a server looked at has its key, with no agents when
// none was found, so the checks after (the page opened again) keep what
// the look found rather than asking again.
var looked = struct {
	sync.Mutex
	m map[string][]string
}{m: map[string][]string{}}

// lookedAt adds what a click found in the keychain for list's servers to
// o, and says which of them were looked at.
func (o ownSignIns) lookedAt(list []*Server) map[string]bool {
	at := map[string]bool{}
	looked.Lock()
	defer looked.Unlock()
	for _, s := range list {
		if s.Transport == "stdio" {
			continue
		}
		k := signInKey(s.Name, s.URL)
		ids, ok := looked.m[k]
		if !ok {
			continue
		}
		at[s.Name] = true
		for _, id := range ids {
			o.add(id, s.Name, s.URL)
		}
		slices.Sort(o[k])
	}
	return at
}

// readKeychains reads the sign-ins this computer's Claude Code and Codex
// keep in the keychain to the servers in list, and keeps them in looked;
// nothing off a Mac.
func readKeychains(ctx context.Context, list []*Server) {
	if !keychainHere {
		return
	}
	o := ownSignIns{}
	var remote []*Server
	for _, s := range list {
		if s.Transport != "stdio" {
			remote = append(remote, s)
		}
	}
	if len(remote) == 0 {
		return
	}
	// a keychain that couldn't be read (its prompt turned down) is no
	// look: the row doesn't say nothing was found there
	for _, t := range Targets() {
		switch t.Agent.ID {
		case "claude":
			b, err := keychainSecret(ctx, provider.ClaudeKeychainService())
			if err != nil {
				return
			}
			o.addClaude(t.Agent.ID, b)
		case "codex":
			for _, s := range remote {
				for _, k := range codexStoreKeys(s.Name, s.URL) {
					has, err := keychainHas(ctx, codexKeyringService, k)
					if err != nil {
						return
					}
					if has {
						o.add(t.Agent.ID, s.Name, s.URL)
						break
					}
				}
			}
		}
	}
	looked.Lock()
	for _, s := range remote {
		looked.m[signInKey(s.Name, s.URL)] = o.of(s)
	}
	looked.Unlock()
}

// ownSignIn is whether each agent given s reaches it at its own address
// and signs in to it there itself: no agent is given it through the MCP
// router, and magpie holds no sign-in of its own to relay it with
// (through). A refusal of magpie's check, which has no token, then says
// nothing of whether the agents are signed in.
func ownSignIn(s *Server) bool {
	if s.Transport == "stdio" {
		return false
	}
	if st := mcpauth.StatusOf(s.Name, s.URL); st.SignedIn || st.Dead {
		return false
	}
	return !throughMagpie(s)
}
