package provider

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/codexcat"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/proc"
)

// A ChatGPT account's requests are made the way Codex CLI makes them, as
// Alma's Codex plugin does: the backend serves Codex's clients, and gates
// its newest models on a User-Agent that names one — without it
// /codex/responses answers 404 "Model not found" for a model its own
// /codex/models lists.

// codexSign authenticates a request to the ChatGPT backend with the
// tokens token hands out, and says it comes from the Codex client whose
// turn it is (keepCodexClient), else from the one set in Settings, Codex
// CLI by default.
func codexSign(token func(context.Context) (tok, accountID string, err error)) func(context.Context, *http.Request, []byte) error {
	return func(ctx context.Context, req *http.Request, body []byte) error {
		tok, accountID, err := token(ctx)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		if accountID != "" {
			req.Header.Set("chatgpt-account-id", accountID)
		}
		// no OpenAI-Beta: Codex sends one only on its WebSocket handshake
		// (responses_websockets, codexSocketHeaders), never over HTTP, and
		// a header Codex doesn't send marks the request as another client's
		// the version and the User-Agent name one Codex, never older than
		// the client whose request this is (its version header, relayed)
		ver := newerVersion(codexVersion(), req.Header.Get("version"))
		if own := keepCodexClient(req.Header, ver); own != "" {
			ver = own
		} else {
			ver = codexClientHeaders(req.Header, ver)
		}
		req.Header.Set("version", ver)
		if body == nil {
			return nil
		}
		req.Header.Set("Accept", "text/event-stream")
		sessionHeaders(req.Header, body)
		if strings.HasSuffix(req.URL.Path, "/responses") {
			CodexRoutingHint(req.Header, body)
		}
		if model := gjson.GetBytes(body, "model"); model.Type == gjson.String {
			CodexTurnModelHeader(req.Header, req.URL.Path, model.Str)
		}
		return nil
	}
}

// CodexRoutingHintHeader is the header Codex names a turn's model and
// service tier in for the ChatGPT backend.
const CodexRoutingHintHeader = "X-Codex-Routing-Hint"

// CodexRoutingHint says in h the model and service tier body goes out at,
// as Codex 0.17x says them on each turn to the ChatGPT backend (codex-rs
// core/src/client.rs build_routing_hint_header, over HTTP and in the
// WebSocket's handshake): "model=<model>;tier=<service_tier>", or
// "model=<model>" with no tier. Codex sends none with the guardian's
// reviews (x-codex-guardian: reviewer), nor with a request through a
// provider of its own (model_provider = "magpie"), which is how a Codex
// not signed in to ChatGPT reaches magpie's accounts.
//
// It is said from the body that goes, not taken from Codex's: magpie
// changes the tier on the way (the Codex service tier setting, Ultrafast
// sent as priority to an account whose plan lacks it, a model without it,
// the Ultra pick) and the model too (a fallback, a group), and a hint
// naming the tier or model the body doesn't ask is not what Codex ever
// sends (PaulT on Discord: gpt-6.2-astra at Ultrafast on two Pro accounts
// kept answering 529 server_is_overloaded).
func CodexRoutingHint(h http.Header, body []byte) {
	h.Del(CodexRoutingHintHeader)
	if h.Get("X-Codex-Guardian") == "reviewer" {
		return
	}
	model := gjson.GetBytes(body, "model")
	if model.Type != gjson.String || model.Str == "" {
		return
	}
	v := "model=" + model.Str
	if tier := gjson.GetBytes(body, "service_tier"); tier.Type == gjson.String && tier.Str != "" {
		v += ";tier=" + tier.Str
	}
	for i := 0; i < len(v); i++ {
		if v[i] < 0x20 || v[i] > 0x7e {
			return
		}
	}
	h.Set(CodexRoutingHintHeader, v)
}

// CodexTurnMetadata is what Codex says of a turn in, a JSON object: a
// header of the request, and under the same name, in lower case, a string
// of its body's client_metadata.
const CodexTurnMetadata = "X-Codex-Turn-Metadata"

// CodexTurnModel is meta, a turn's metadata, naming model as the turn's,
// every other byte as it was; meta itself when it names no model or that
// one. Codex names there the model it asked for: one of magpie's by
// magpie's name, a routing group by the text the user gave it, which
// ChatGPT is neither asked for nor has any use for.
func CodexTurnModel(meta, model string) string {
	have := gjson.Get(meta, "model")
	if have.Type != gjson.String || have.Str == model || model == "" || have.Index <= 0 || !gjson.Valid(meta) {
		return meta
	}
	name, err := json.Marshal(model)
	if err != nil {
		return meta
	}
	return meta[:have.Index] + string(name) + meta[have.Index+len(have.Raw):]
}

// CodexTurnModelHeader is CodexTurnModel on h, the headers of a request to
// path. Codex's image call asks a drawing model of its own and names the
// chat's in the metadata, as Codex has it: there one of magpie's names
// alone, which Codex's own models never look like, is replaced.
func CodexTurnModelHeader(h http.Header, path, model string) {
	meta := h.Get(CodexTurnMetadata)
	if strings.Contains(path, "/images/") && !strings.Contains(gjson.Get(meta, "model").Str, "/") {
		return
	}
	if to := CodexTurnModel(meta, model); to != meta {
		h.Set(CodexTurnMetadata, to)
	}
}

// codexClientHeaders are what every request Codex CLI makes carries,
// whatever it is for: its originator and its User-Agent, naming Codex of
// version ver (codex-rs login/src/auth/default_client.rs default_headers,
// which its token refresh, its /wham reads and its model requests are all
// sent with). The ChatGPT account's own calls that aren't a model's
// (/wham/usage, the reset credits, the token refresh) went with Go's
// User-Agent and no originator, unlike any request Codex makes.
//
// Which Codex that is is settings.CodexClient's: Codex CLI by default, the
// Codex app when the user chose it (ouhthuo on X: the backend routes some
// models by the client's originator).
//
// It gives the version it said, which the version header of a model's
// request says too: ver, or as the Codex app on this machine writes that
// release (codexAppSeen).
func codexClientHeaders(h http.Header, ver string) string {
	if CodexClient() == "desktop" {
		ver, build := codexAppSeen.as(ver)
		h.Set("originator", codexDesktopOriginator)
		h.Set("User-Agent", codexDesktopUserAgent(ver, build))
		return ver
	}
	h.Set("originator", "codex_cli_rs")
	h.Set("User-Agent", codexUserAgent(ver))
	return ver
}

// CodexOwnClient says originator and ua, a request's, name one of OpenAI's
// own Codex clients as each sends itself: an originator beginning "codex"
// (codex_cli_rs, codex_exec, codex_vscode, Codex Desktop…) and a
// User-Agent beginning with it and its version, as codex-rs builds both
// (login/src/auth/default_client.rs). An app that runs Codex under its
// own name (an ACP adapter, VS Code's agent host) is not one.
func CodexOwnClient(originator, ua string) bool {
	o := strings.TrimSpace(originator)
	return strings.HasPrefix(strings.ToLower(o), "codex") && strings.HasPrefix(ua, o+"/")
}

// keepCodexClient keeps the originator and User-Agent of the Codex client
// whose turn h carries (CodexOwnClient), and gives the version that client
// is to say it is: its own, with a pre-release's tag (0.180.0-alpha.5.1),
// when ver is the same release, else ver, put in the User-Agent too. "",
// and nothing changed, when the turn names none of Codex's clients or the
// user chose another one in Settings.
//
// feng on Discord: with the Codex app chosen in Settings, the app's own
// turns went out as magpie's idea of the app, its version without the tag
// and an app build two months old, where the app itself said both right.
//
// AdamLin on Discord: the Codex app's turns on gpt-6.2-sol at max, through
// magpie's four ChatGPT accounts, ended on 529 server_is_overloaded, and
// never with the app talking to ChatGPT itself. Through the accounts they
// went out as codex_cli_rs, magpie's default, where the app says "Codex
// Desktop", and the backend routes some models by the originator
// (35aaaa4b9, ouhthuo on X). A turn relayed as it came to the app's own
// sign-in kept the app's name; one magpie's accounts served did not.
func keepCodexClient(h http.Header, ver string) string {
	o := strings.TrimSpace(h.Get("originator"))
	ua := h.Get("User-Agent")
	if !CodexOwnClient(o, ua) || CodexClient() == "desktop" && o != codexDesktopOriginator {
		return ""
	}
	rest := ua[len(o)+1:]
	m := claudeSemverRE.FindStringIndex(rest)
	if m == nil || m[0] != 0 {
		return ""
	}
	own, system, _ := strings.Cut(rest, " ") // own has a pre-release's tag too
	if rest[:m[1]] == ver && codexVersionRe.MatchString(own) {
		ver = own
	}
	h.Set("originator", o)
	h.Set("User-Agent", strings.TrimSuffix(o+"/"+ver+" "+system, " "))
	return ver
}

// codexVersionRe is a version as codex-rs says its own: a release's, or a
// pre-release's (0.180.0-alpha.5.1).
var codexVersionRe = lazyre.New(`^\d+\.\d+\.\d+(-[0-9A-Za-z.]{1,40})?$`)

// codexDesktopOriginator is the originator the Codex app gives
// (set_default_originator, which codex-rs login/src/auth/default_client.rs
// turns into the first word of the User-Agent as well); its threads record
// the same name.
const codexDesktopOriginator = "Codex Desktop"

// codexDesktopBuild is the app's own version, the last part of the
// User-Agent it sends, until an app on this machine has said its own
// (codexAppSeen): the newest known when this was written, from an app's
// request (feng on Discord).
const codexDesktopBuild = "26.1218.51556"

// codexBuildRe finds it in the app's User-Agent, after the version of
// Codex the app carries.
var codexBuildRe = lazyre.New(`^Codex Desktop/(\S+) .*\(Codex Desktop; (\d{1,4}\.\d{1,6}\.\d{1,8})\)$`)

// codexAppBuildRe is that version alone.
var codexAppBuildRe = lazyre.New(`^\d{1,4}\.\d{1,6}\.\d{1,8}$`)

// codexDesktopUserAgent is the User-Agent the Codex app of codex-rs version
// v and the app's own version build sends: "Codex Desktop/0.166.0 (Mac OS
// 26.6.0; arm64) unknown (Codex Desktop; 26.1026.10807)". The terminal is
// "unknown" on every system, since the app has none.
func codexDesktopUserAgent(v, build string) string {
	ua := codexUserAgent(v)
	if i := strings.Index(ua, ") "); i >= 0 {
		ua = ua[:i+2]
	}
	return codexDesktopOriginator + strings.TrimPrefix(ua, "codex_cli_rs") + "unknown (" + codexDesktopOriginator + "; " + build + ")"
}

// codexAccountHeaders are the headers of a call Codex makes about the
// ChatGPT account (its /wham reads): the account it is about and
// codexClientHeaders. Codex sends no version header with them.
func codexAccountHeaders(accountID string) map[string]string {
	h := http.Header{}
	codexClientHeaders(h, codexVersion())
	m := map[string]string{"chatgpt-account-id": accountID}
	for k := range h {
		m[k] = h.Get(k)
	}
	return m
}

// sessionHeaders names the conversation body belongs to (its
// prompt_cache_key) in the headers Codex CLI 0.162 sends it in, session-id
// and thread-id. The ChatGPT backend finds a conversation's cached prompt
// by them, not by the body's key: on a real account a request with tools
// and the key alone was cached 0 tokens six times in a row, and 7552 of
// 7659 from the second on with the headers (#1473). The underscored names
// older Codex sent go no more, since a proxy may drop a header named with
// an underscore. A body without a key leaves the session the client named.
//
// Codex names both itself, and its key is neither: a subagent goes with its
// parent's session and key and a thread of its own, and a review Codex runs
// for itself with a key of its own on the session it reviews
// (build_session_headers, and prompt_cache_key's own policy, in codex-rs
// core/src/client.rs). So the ones a Codex sent stay as it sent them, on
// every account a turn is tried on, and only one it left out is the key.
func sessionHeaders(h http.Header, body []byte) {
	h.Del("session_id")
	h.Del("conversation_id")
	var v struct {
		Key  string `json:"prompt_cache_key"`
		Meta struct {
			Install string `json:"x-codex-installation-id"`
		} `json:"client_metadata"`
	}
	json.Unmarshal(body, &v)
	if v.Key == "" {
		return
	}
	// by what Codex puts on every turn, whoever runs it: its name is the
	// app's in an app, and what the user chose in Settings by now
	codex := v.Meta.Install != "" || h.Get("x-codex-window-id") != "" || h.Get("x-codex-turn-metadata") != ""
	for _, k := range []string{"session-id", "thread-id"} {
		if !codex || h.Get(k) == "" {
			h.Set(k, v.Key)
		}
	}
}

var codexUA struct {
	sync.Once
	os, arch string
}

// codexUserAgent is the User-Agent Codex CLI of version v sends:
// "codex_cli_rs/0.155.1 (Mac OS 26.6.0; arm64) Apple_Terminal/455".
func codexUserAgent(v string) string {
	codexUA.Do(func() { codexUA.os, codexUA.arch = codexSystem(runtime.GOOS, runtime.GOARCH) })
	term := map[string]string{"darwin": "Apple_Terminal/455", "windows": "WindowsTerminal"}[runtime.GOOS]
	if term == "" {
		term = "xterm-256color"
	}
	return "codex_cli_rs/" + v + " (" + codexUA.os + "; " + codexUA.arch + ") " + term
}

var versionRE = lazyre.New(`\d+(\.\d+)+`)

// codexRun is what a command prints, trimmed, "" when it fails; a var so
// tests can fake it.
var codexRun = func(name string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, _ := proc.OutputOf(proc.CommandContext(ctx, name, args...))
	return strings.TrimSpace(string(out))
}

// codexRoot is where codexSystem reads a Linux system's files from; a var
// so tests can give one of their own.
var codexRoot = "/"

// codexSystem names the system goos and the machine goarch as Codex CLI
// does in its User-Agent, through the os_info crate (codex-rs
// login/src/auth/default_client.rs get_codex_user_agent): "Mac OS
// 26.6.0" on arm64, "Windows 10.0.26100" on x86_64, and on Linux the
// distribution and its version, "Ubuntu 24.4.0" or "Debian 13.0.0", on
// the machine `uname -m` names, x86_64 or aarch64 (codexLinuxOS).
func codexSystem(goos, goarch string) (system, arch string) {
	three := func(v string) string {
		for strings.Count(v, ".") < 2 {
			v += ".0"
		}
		return v
	}
	arch = map[string]string{"arm64": "arm64", "amd64": "x86_64"}[goarch]
	if arch == "" {
		arch = goarch
	}
	switch goos {
	case "darwin":
		if v := versionRE.FindString(codexRun("sw_vers", "-productVersion")); v != "" {
			return "Mac OS " + three(v), arch
		}
		return "Mac OS", arch
	case "windows":
		if v := versionRE.FindString(codexRun("cmd", "/c", "ver")); v != "" { // "Microsoft Windows [Version 10.0.26100.4652]"
			if parts := strings.Split(v, "."); len(parts) > 3 {
				v = strings.Join(parts[:3], ".")
			}
			return "Windows " + v, arch
		}
		return "Windows", arch
	}
	// Linux, where os_info's machine is uname's: aarch64 where Go says
	// arm64. magpie said "Linux 6.8.0", the kernel's release, and arm64,
	// which no Codex says, so a magpie in Docker named a system for its
	// ChatGPT accounts that no Codex client has (visamzh on X).
	if m := codexRun("uname", "-m"); m != "" && !strings.ContainsAny(m, " \t\n") {
		arch = m
	} else if goarch == "arm64" {
		arch = "aarch64"
	}
	return codexLinuxOS(codexRoot), arch
}

// codexLinuxIDs are the names os_info 3.14, the one Codex 0.172 is built
// with, gives the distributions it knows by etc/os-release's ID.
var codexLinuxIDs = map[string]string{
	"almalinux": "AlmaLinux", "alpaquita": "Alpaquita Linux", "alpine": "Alpine Linux",
	"altlinux": "ALT Linux", "amzn": "Amazon Linux AMI", "aosc": "AOSC OS",
	"arch": "Arch Linux", "archarm": "Arch Linux", "artix": "Artix Linux",
	"bluefin": "Bluefin", "cachyos": "CachyOS Linux", "centos": "CentOS",
	"debian": "Debian", "elementary": "Elementary OS", "fedora": "Fedora",
	"instantos": "instantOS", "kali": "Kali Linux", "manjaro-arm": "Manjaro",
	"linuxmint": "Linux Mint", "mariner": "Mariner", "nixos": "NixOS",
	"nobara": "Nobara Linux", "Uos": "UOS", "opencloudos": "OpenCloudOS",
	"openEuler": "EulerOS", "ol": "Oracle Linux", "opensuse": "openSUSE",
	"opensuse-leap": "openSUSE", "opensuse-microos": "openSUSE",
	"opensuse-tumbleweed": "openSUSE", "pika": "PikaOS",
	"rhel": "Red Hat Enterprise Linux", "rocky": "Rocky Linux",
	"sled": "SUSE Linux Enterprise Server", "sles": "SUSE Linux Enterprise Server",
	"sles_sap": "SUSE Linux Enterprise Server", "ubuntu": "Ubuntu",
	"ultramarine": "Ultramarine Linux", "void": "Void Linux", "zorin": "Zorin OS",
}

// codexLinuxOS names the Linux system under root as os_info does from its
// etc/os-release: the distribution its ID names and its VERSION_ID, made
// major.minor.patch when it is numbers ("24.04" is "24.4.0", "13"
// "13.0.0"), else kept as written; Debian with an etc/rpi-issue is
// Raspberry Pi OS. A distribution os_info doesn't know is "Linux", and a
// version not given "Unknown". magpie's image is Debian 13, so a magpie
// in Docker says "Debian 13.0.0", as a Codex in that container would.
func codexLinuxOS(root string) string {
	b, _ := os.ReadFile(filepath.Join(root, "etc", "os-release"))
	key := func(k string) (string, bool) {
		for _, line := range strings.Split(string(b), "\n") {
			if v, ok := strings.CutPrefix(line, k+"="); ok {
				return strings.Trim(v, "\" \t\r"), true
			}
		}
		return "", false
	}
	id, _ := key("ID")
	name, ok := codexLinuxIDs[id]
	if !ok {
		return "Linux Unknown"
	}
	if id == "debian" {
		if _, err := os.Stat(filepath.Join(root, "etc", "rpi-issue")); err == nil {
			name = "Raspberry Pi OS"
		}
	}
	v, _ := key("VERSION_ID")
	if v == "" {
		return name + " Unknown"
	}
	return name + " " + codexOSVersion(v)
}

// codexOSVersion is a version as os_info writes it: up to three numbers
// joined by dots, a missing one 0, else the text as it is.
func codexOSVersion(v string) string {
	parts := strings.Split(strings.TrimSpace(v), ".")
	if len(parts) > 1 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1] // as Rust's split_terminator, which leaves out a trailing empty part
	}
	if len(parts) > 3 {
		return v
	}
	n := []string{"0", "0", "0"}
	for i, p := range parts {
		x, err := strconv.ParseUint(p, 10, 64)
		if err != nil {
			return v
		}
		n[i] = strconv.FormatUint(x, 10)
	}
	return strings.Join(n, ".")
}

// codexPromptsPath is where the instructions of the account's models are
// kept, next to its model list, for every magpie process to find.
func codexPromptsPath() string {
	return filepath.Join(filepath.Dir(catalog.LivePath("codex")), "codex-prompts.json")
}

// codexPrompts reads the instructions each model is sent with out of a
// /codex/models answer, or Codex CLI's models_cache.json, which is one.
func codexPrompts(b []byte) map[string]string {
	var list struct {
		Models []struct {
			Slug     string `json:"slug"`
			Base     string `json:"base_instructions"`
			Messages struct {
				Template string `json:"instructions_template"`
			} `json:"model_messages"`
		} `json:"models"`
	}
	if json.Unmarshal(b, &list) != nil {
		return nil
	}
	out := map[string]string{}
	for _, m := range list.Models {
		if s := m.Messages.Template; s != "" {
			out[m.Slug] = s
		} else if m.Base != "" {
			out[m.Slug] = m.Base
		}
	}
	return out
}

// saveCodexPrompts keeps the instructions a /codex/models answer carries,
// adding to those of models it doesn't list (another account's).
func saveCodexPrompts(b []byte) {
	fresh := codexPrompts(b)
	if len(fresh) == 0 {
		return
	}
	path := codexPromptsPath()
	all := map[string]string{}
	if old, err := os.ReadFile(path); err == nil {
		json.Unmarshal(old, &all)
	}
	for k, v := range fresh {
		all[k] = v
	}
	out, _ := json.Marshal(all)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	if err := os.WriteFile(path, out, 0o644); err != nil {
		return
	}
	// Two writes in one tick share an mtime, and promptFile.get would
	// keep the first account's list. Drop it under the cache's lock.
	savedPrompts.drop()
}

// promptFile is a file of instructions by model, read again when it changes.
type promptFile struct {
	sync.Mutex
	path string
	mod  time.Time
	m    map[string]string
}

// drop forgets the cached copy so the next get reads the file again even
// when its mtime has not moved.
func (f *promptFile) drop() {
	f.Lock()
	f.path, f.mod, f.m = "", time.Time{}, nil
	f.Unlock()
}

func (f *promptFile) get(path, model string, parse func([]byte) map[string]string) (string, bool) {
	f.Lock()
	defer f.Unlock()
	st, err := os.Stat(path)
	if err != nil {
		return "", false
	}
	if path != f.path || !st.ModTime().Equal(f.mod) {
		f.path, f.mod, f.m = path, st.ModTime(), nil
		if b, err := os.ReadFile(path); err == nil {
			f.m = parse(b)
		}
	}
	s, ok := f.m[model]
	return s, ok
}

var savedPrompts, codexCLIPrompts promptFile

// codexInstructions is what Codex CLI would send as a model's
// instructions: the account's model list's, Codex CLI's own copy of it
// when magpie hasn't asked yet, else its bundled catalog's for the model,
// or Codex's prompt for a model it doesn't know (codexcat.Official).
func codexInstructions(model string) string {
	if s, ok := savedPrompts.get(codexPromptsPath(), model, func(b []byte) map[string]string {
		var m map[string]string
		json.Unmarshal(b, &m)
		return m
	}); ok {
		return s
	}
	if s, ok := codexCLIPrompts.get(catalog.CodexModelsCache(), model, codexPrompts); ok {
		return s
	}
	return codexcat.Official(model)
}

// codexBody makes a Responses request the one Codex CLI would send: it
// streams only, keeps nothing (so its items carry no ids), carries Codex's
// instructions — the client's own riding first in the input — and rejects
// the sampling knobs, explicit cache options and any service tier but
// Fast's ("fast" sent as "priority") and Ultrafast's.
func codexBody(body []byte) []byte {
	m, ok := decodeObject(body)
	if !ok {
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.UseNumber()
		if dec.Decode(&m) != nil || m == nil {
			return body
		}
	}
	if out := codexBodyOf(m); out != nil {
		return out
	}
	return body
}

// codexBodyOf is codexBody's request from the body's decoded object, or
// nil if it can't be encoded.
func codexBodyOf(m map[string]any) []byte {
	// prompt_cache_options, which pi-ai sends as {"mode":"explicit"}: the
	// ChatGPT backend turns it away on every model it serves ("is not
	// supported on this model", 400, tried 2026-10-14 on gpt-5.5,
	// gpt-5.6-sol, gpt-6-sol, gpt-6-astra and gpt-6-luna, #2154); its
	// cache follows the session-id header instead (#1473)
	for _, k := range []string{"max_output_tokens", "max_completion_tokens", "temperature", "top_p", "previous_response_id", "user", "safety_identifier", "prompt_cache_options"} {
		delete(m, k)
	}
	// Codex's Fast mode sends "priority", its Ultrafast "ultrafast"; its
	// older word for Fast, "fast", goes as Codex sends it (Archivemylife
	// on X); any other tier stays out
	if m["service_tier"] == "fast" {
		m["service_tier"] = "priority"
	}
	if t := m["service_tier"]; t != "priority" && t != "ultrafast" {
		delete(m, "service_tier")
	}
	model, _ := m["model"].(string)
	// the turn's metadata names the model this request asks for, the
	// member's a group is on, as the header does (codexSign)
	if cm, _ := m["client_metadata"].(map[string]any); cm != nil {
		key := strings.ToLower(CodexTurnMetadata)
		if meta, _ := cm[key].(string); CodexTurnModel(meta, model) != meta {
			cm = maps.Clone(cm)
			cm[key] = CodexTurnModel(meta, model)
			m["client_metadata"] = cm
		}
	}
	if s, ok := m["input"].(string); ok {
		m["input"] = []any{map[string]any{"type": "message", "role": "user",
			"content": []any{map[string]any{"type": "input_text", "text": s}}}}
	}
	input, _ := m["input"].([]any)
	input = codexInput(input, codexOwnBody(m))
	own, _ := m["instructions"].(string)
	if k, _ := m["prompt_cache_key"].(string); k == "" {
		if k = conversationKey(own, input); k != "" {
			m["prompt_cache_key"] = k
		}
	}

	// the client's instructions go first as a developer message, Codex's
	// in their place — unless they are Codex's, or Codex sent them: its
	// own request's (Codex before 0.162) may be the user's
	// model_instructions_file, which it sends with no prompt beside it. A
	// Responses Lite turn (Codex 0.165 on) carries its system prompt as
	// developer items in input and no instructions at all; Codex's added
	// to it sent the prompt twice, ~4K more input tokens a request
	lite := strings.TrimSpace(own) == "" && codexLite(m, input)
	codex := ""
	if !lite {
		codex = codexInstructions(model)
	}
	if strings.TrimSpace(own) != "" {
		if codexOwnBody(m) || firstLine(own) == firstLine(codex) {
			codex = own
		} else {
			input = append([]any{DeveloperMessage(own)}, input...)
		}
	} else if codex != "" && promptInInput(m, input, codex) {
		codex = ""
		delete(m, "instructions")
	}
	if codex != "" && InstructionsAfterInput(model) {
		// GPT-6.2 reads top-level instructions after the input, so they
		// went uncached every turn; they go first in the input, where
		// Codex puts its own (BaseInstructionsFragment)
		input = append([]any{DeveloperMessage(codex)}, input...)
		codex = ""
		delete(m, "instructions")
	}
	if input == nil {
		input = []any{}
	}
	m["input"] = input
	if codex != "" {
		m["instructions"] = codex
	}
	m["store"] = false
	m["stream"] = true
	// the client's tool_choice goes as it sent it: made auto, a required
	// one (accomplish on Discord, with video_read) was answered without a
	// call and a reply that said auto, and a none let the model call the
	// tools it was told not to. Codex sends auto, and none for a title;
	// a request that names none gets auto, as Codex's does
	if tc, ok := m["tool_choice"]; !ok || tc == nil || tc == "" {
		m["tool_choice"] = "auto"
	}
	declareSearch(m, false)
	// a call's name the backend refuses, in a history another provider's
	// model wrote, turned the whole request away (codex_names.go)
	codexToolNames(m)
	// and a tool's schema the backend's strict mode can't compile, a
	// oneOf above all, turned it away too (codex_strict.go)
	codexToolStrict(m)
	if _, ok := m["parallel_tool_calls"]; !ok {
		m["parallel_tool_calls"] = true
	}
	if _, ok := m["text"]; !ok {
		m["text"] = map[string]any{"verbosity": "medium"}
	}

	// reasoning, and its encrypted content to carry across turns, unless
	// it is turned off; "ultra" is Codex CLI's name for sending "max",
	// and "persistent" its name for the backend's "disabled"
	// (persistent.go), which an agent other than Codex sends as it reads
	// the level in the account's list
	reasoning, _ := m["reasoning"].(map[string]any)
	effort, _ := reasoning["effort"].(string)
	switch effort {
	case "ultra":
		reasoning["effort"] = "max"
	case "persistent":
		reasoning["effort"] = "disabled"
	}
	if effort == "none" {
		delete(m, "include")
	} else {
		if reasoning != nil && !lite {
			if _, ok := reasoning["summary"]; !ok {
				reasoning["summary"] = "auto"
			}
		}
		include, _ := m["include"].([]any)
		if !containsAny(include, "reasoning.encrypted_content") {
			include = append(include, "reasoning.encrypted_content")
		}
		m["include"] = include
	}
	out, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	return out
}

// InstructionsAfterInput says model is one OpenAI reads a request's
// top-level instructions for after its input, not before it: GPT-6.2 and
// later ("Starting with GPT-6.2, models append top-level instructions
// after input and bill those tokens at the uncached input rate",
// developers.openai.com/api/docs/guides/prompt-caching). Sent so, they
// end the prompt the cache keeps, and from the second turn on what is
// cached ends where the last turn's input did: on a ChatGPT account
// gpt-6.2-sol had 1,920 of 8,271 input tokens cached on a third turn with
// Codex's instructions on top, 6,016 with them first in the input
// (gpt-6-sol cached 5,632 of 6,843 with them on top). Such a model is
// sent its instructions as a developer message first in the input, which
// is where Codex puts its own on every model.
func InstructionsAfterInput(model string) bool {
	if i := strings.LastIndexByte(model, '/'); i >= 0 {
		model = model[i+1:]
	}
	g := gptVersionRE.FindStringSubmatch(strings.ToLower(model))
	if g == nil {
		return false
	}
	major, _ := strconv.Atoi(g[1])
	minor, _ := strconv.Atoi(g[2]) // "" (gpt-7) is 0
	return major > 6 || major == 6 && minor >= 2
}

var gptVersionRE = lazyre.New(`^gpt-(\d+)(?:\.(\d+))?(?:$|-)`)

// DeveloperMessage is text as a Responses developer message, as Codex
// sends its base instructions in the input.
func DeveloperMessage(text string) map[string]any {
	return map[string]any{"type": "message", "role": "developer",
		"content": []any{map[string]any{"type": "input_text", "text": text}}}
}

// conversationKey names the conversation a request belongs to, for a client
// that doesn't (Codex sends its thread's id as prompt_cache_key): the
// backend keeps a conversation's cached prompt, and Codex CLI's session
// headers, by it. It is taken from how the conversation starts — the
// client's instructions and the input up to its first user message — which
// every later turn repeats, so each turn gets the same key.
func conversationKey(instructions string, input []any) string {
	h := sha256.New()
	h.Write([]byte(instructions))
	user := false
	for _, item := range input {
		b, _ := json.Marshal(item)
		h.Write(b)
		if it, _ := item.(map[string]any); it["role"] == "user" {
			user = true
			break
		}
	}
	if !user {
		return ""
	}
	s := hex.EncodeToString(h.Sum(nil))
	return s[:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:32]
}

// BoundCallID is a call's id as the ChatGPT backend takes one: as it is
// when it fits its 64 characters, else the sha256 of it (trimmed, as calls
// and their outputs are paired), 64 hex characters. Foreign providers can
// join two ids into one longer than that (#732, congee949: 86 and 87); the
// same id gives the same hash on every request, so a call and its output
// stay paired, and two ids that differ are never cut down alike.
func BoundCallID(id string) string {
	if len(id) <= 64 {
		return id
	}
	sum := sha256.Sum256([]byte(strings.TrimSpace(id)))
	return hex.EncodeToString(sum[:])
}

// codexOwnBody says m is Codex's own request: Codex puts its install's
// id in every turn's client_metadata (codex-rs responses_metadata.rs),
// and no other agent does.
func codexOwnBody(m map[string]any) bool {
	meta, _ := m["client_metadata"].(map[string]any)
	id, _ := meta["x-codex-installation-id"].(string)
	return id != ""
}

// promptInInput says m's input already carries the prompt Codex sends:
// Codex 0.162 on puts it first in the input, a developer message, on every
// model, Lite or not, with no instructions beside it. codexLite knows it
// only on a turn that still has Lite's marks: a routing group's never goes
// with them, and one that came through a provider at a magpie's address
// (this one's own, or another computer's) lost them on the way (fromLite),
// so codex's instructions went on top of the same 17,730 characters
// (sleepy_bin_cat on X).
//
// It is known by where it sits, a message of its own before anything the
// user or the model said, and by what it says: Codex's prompt by its first
// line, as a client's instructions are; or, in Codex's own request, whose
// prompt may be the user's model_instructions_file, by Codex's own word for
// it, its mark (model.base_instructions) or, where the marks are gone (a
// model or a provider without Lite gets none), its id (codexBaseID). Any
// other developer message is text of a client's or a user's own
// (developer_instructions in config.toml can come first, and alone), and
// Codex's prompt still goes with it: the prompt twice costs tokens, none at
// all is another agent.
func promptInInput(m map[string]any, input []any, codex string) bool {
	own := codexOwnBody(m)
	for _, raw := range input {
		it, _ := raw.(map[string]any)
		if it["type"] == "additional_tools" {
			continue
		}
		if it["role"] != "developer" {
			return false
		}
		text, ok := it["content"].(string)
		if parts, _ := it["content"].([]any); len(parts) == 1 {
			p, _ := parts[0].(map[string]any)
			text, ok = p["text"].(string)
		}
		if !ok || text == "" {
			continue // the context, several parts in one message
		}
		if firstLine(text) == firstLine(codex) {
			return true
		}
		if !own {
			continue
		}
		meta, _ := it["internal_chat_message_metadata_passthrough"].(map[string]any)
		if kinds, _ := meta["content_item_kinds"].([]any); slices.Contains(kinds, any("model.base_instructions")) {
			return true
		}
		ids, _ := m["client_metadata"].(map[string]any)
		thread, _ := ids["thread_id"].(string)
		if id, _ := it["id"].(string); thread != "" && id == codexBaseID(thread, text) {
			return true
		}
	}
	return false
}

// codexBaseID is the id Codex gives the message with its base instructions
// in the chat thread: made from the text and the thread, the same on every
// request (thread-context-ids' id_by_content in codex-rs, since 0.162 on
// every model). Every other message's id is made from the time.
func codexBaseID(thread, text string) string {
	return "msg_" + uuid.NewSHA1(uuid.NewSHA1(uuid.NameSpaceOID, []byte(thread)), []byte(text)).String()
}

// codexKeptID says Codex's own input item goes with its id, as Codex sends
// it: Codex 0.179 sends an item's id when it is prefixed ("msg_…", "rs_…",
// "fc_…", "at_…"; prepare_response_items_for_request in codex-rs
// core/src/client.rs, ResponseItemId::is_prefixed), and the backend takes
// it with store false. A reasoning item keeps its id only with its
// encrypted content: one with none (another vendor's, or a Claude block
// magpie took out, withoutClaudeSeals) is looked up by its id, which
// nothing kept, 404 "Item … not found".
func codexKeptID(it map[string]any) bool {
	id, _ := it["id"].(string)
	prefix, suffix, ok := strings.Cut(id, "_")
	if !ok || prefix == "" || suffix == "" {
		return false
	}
	if it["type"] == "reasoning" {
		enc, _ := it["encrypted_content"].(string)
		return enc != ""
	}
	return true
}

// codexInput makes input items fit a request that keeps nothing: no
// references to stored items, no ids (nor a message's status, which goes
// with its id), a tool's output without its call
// kept as a message saying what it was, and no system role, which the
// backend rejects (developer keeps what it means in its place). own says
// the input is Codex's own (codexOwnBody): its items keep the ids Codex
// gave them (codexKeptID), as official Codex sends them; another agent's
// go without, as before.
func codexInput(input []any, own bool) []any {
	calls := map[string]string{} // call id → the type of its output
	for _, item := range input {
		it, _ := item.(map[string]any)
		id, _ := it["call_id"].(string)
		switch it["type"] {
		case "function_call", "function_call_output", "local_shell_call", "local_shell_call_output", "custom_tool_call", "custom_tool_call_output", "tool_search_call", "tool_search_output":
			if b := BoundCallID(id); b != id {
				id = b
				it["call_id"] = id
			}
		}
		switch it["type"] {
		case "function_call":
			calls[strings.TrimSpace(id)] = "function_call_output"
		case "local_shell_call":
			calls[strings.TrimSpace(id)] = "local_shell_call_output"
		case "custom_tool_call":
			calls[strings.TrimSpace(id)] = "custom_tool_call_output"
		}
	}
	var out []any
	for _, item := range input {
		it, ok := item.(map[string]any)
		if !ok {
			out = append(out, item)
			continue
		}
		if it["type"] == "item_reference" {
			continue
		}
		// Codex delivers standalone notifications without a call ID. The
		// native backend understands their name/namespace and item ID;
		// they are not historical results whose calls have gone missing.
		if (it["type"] == "function_call_output" || it["type"] == "custom_tool_call_output") && (it["call_id"] == nil || it["call_id"] == "") {
			out = append(out, it)
			continue
		}
		if !own || !codexKeptID(it) {
			delete(it, "id")
			// A message's status goes only with its id: without one, the
			// backend reads it as an input message, which has no status,
			// and turns the request away 400 "Unknown parameter:
			// 'input[N].status'" (Doby on Discord: Pi gives each assistant
			// message it sends again status "completed"). Codex's own
			// reasoning items carry none.
			if t := it["type"]; t == nil || t == "message" || t == "reasoning" {
				delete(it, "status")
			}
		}
		switch t, _ := it["type"].(string); t {
		case "function_call_output", "custom_tool_call_output", "local_shell_call_output":
			id, _ := it["call_id"].(string)
			id = strings.TrimSpace(id)
			want := calls[id]
			if want == t || t == "function_call_output" && want == "local_shell_call_output" {
				break
			}
			it = orphanOutput(it, id)
		}
		if it["role"] == "system" && (it["type"] == nil || it["type"] == "message") {
			it["role"] = "developer"
		}
		out = append(out, it)
	}
	return out
}

// orphanOutput is a tool's output whose call isn't in the input, told as
// the assistant's note of it.
func orphanOutput(it map[string]any, id string) map[string]any {
	name, _ := it["name"].(string)
	if name == "" {
		name = "tool"
	}
	if id == "" {
		id = "unknown"
	}
	text, ok := it["output"].(string)
	if !ok {
		b, _ := json.Marshal(it["output"])
		text = string(b)
	}
	if len(text) > 16000 {
		text = strings.ToValidUTF8(text[:16000], "") + "\n...[truncated]"
	}
	return map[string]any{"type": "message", "role": "assistant",
		"content": "[Previous " + name + " result; call_id=" + id + "]: " + text}
}

// The ChatGPT backend turns away a request whose input replays a web search
// (a web_search_call item) without the web_search tool among its tools: HTTP
// 200, then only an error event, "response protection is unavailable"
// (#1270). Codex's turns declare the tool when search is on, but not every
// request carrying the conversation does: a compaction Codex makes on its
// own for a custom provider (tools: []), magpie's summary request for a
// compaction_trigger, a thread's description, a turn with function tools
// alone. Each failed so on a real account, and each went through once the
// tool was declared. The tool declared is the cached-only one, which
// fetches nothing live; a request that offered no tools gets tool_choice
// "none", so it still calls none.

// cachedSearch is the web_search tool declared for a replayed search.
func cachedSearch() map[string]any {
	return map[string]any{"type": "web_search", "external_web_access": false}
}

// DeclareSearch is body with the web_search tool declared when its input
// replays a web search and nothing declares the tool, or body as it was.
// lite says the request goes as Codex's Responses Lite, whose tools are
// an additional_tools input item: the backend refuses a web_search among
// a Lite request's tools (400 "only supports function tools, custom tools,
// and client-executed tool search").
func DeclareSearch(body []byte, lite bool) []byte {
	if !bytes.Contains(body, []byte(`"web_search_call"`)) {
		return body
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var m map[string]any
	if dec.Decode(&m) != nil || m == nil || !declareSearch(m, lite) {
		return body
	}
	out, err := json.Marshal(m)
	if err != nil {
		return body
	}
	return out
}

// declareSearch declares the web_search tool in m, a Responses request,
// when its input replays a web search and neither its tools nor an
// additional_tools item declares one, and says whether it did. A request
// is taken as Lite, too, when it carries an additional_tools item or asks
// for reasoning context "all_turns", which Lite requires; the backend takes
// the item on a request that isn't Lite as well.
// codexLite says m is a Responses Lite turn: Codex's own, with its tools
// in an additional_tools item and reasoning over all turns.
func codexLite(m map[string]any, input []any) bool {
	if r, _ := m["reasoning"].(map[string]any); r["context"] == "all_turns" {
		return true
	}
	for _, raw := range input {
		if it, _ := raw.(map[string]any); it["type"] == "additional_tools" {
			return true
		}
	}
	return false
}

func declareSearch(m map[string]any, lite bool) bool {
	input, ok := m["input"].([]any)
	if !ok {
		return false
	}
	searched, offered := false, false
	var additional map[string]any // the first additional_tools item
	for _, raw := range input {
		it, _ := raw.(map[string]any)
		switch it["type"] {
		case "web_search_call":
			searched = true
		case "additional_tools":
			tools, _ := it["tools"].([]any)
			if declaresSearch(tools) {
				return false
			}
			offered = offered || len(tools) > 0
			if additional == nil {
				additional = it
			}
		}
	}
	if !searched {
		return false
	}
	var tools []any
	switch t := m["tools"].(type) {
	case nil:
	case []any:
		tools = t
	default:
		return false // not a list: left for the backend to say so
	}
	if declaresSearch(tools) {
		return false
	}
	offered = offered || len(tools) > 0
	reasoning, _ := m["reasoning"].(map[string]any)
	lite = lite || additional != nil || reasoning["context"] == "all_turns"
	switch {
	case additional != nil:
		have, _ := additional["tools"].([]any)
		additional["tools"] = append(have, cachedSearch())
	case lite:
		m["input"] = append([]any{map[string]any{"type": "additional_tools", "role": "developer",
			"tools": []any{cachedSearch()}}}, input...)
	default:
		m["tools"] = append(tools, cachedSearch())
	}
	if !offered {
		switch c := m["tool_choice"].(type) {
		case nil:
			m["tool_choice"] = "none"
		case string:
			if c == "" || c == "auto" || c == "none" {
				m["tool_choice"] = "none"
			}
		}
	}
	return true
}

// declaresSearch says whether tools has a web search among them: the
// hosted one by any of its names (web_search, web_search_preview, a dated
// one), or Codex's own web.run, a function in the "web" namespace.
//
// Codex declares web.run in place of the hosted tool, never beside it: on a
// model its catalog puts on Responses Lite, or with its standalone web
// search on, it offers the function and leaves web_search out. The ChatGPT
// backend refuses a request that carries both ("a single request can't
// contain both a client-declared function web.run and the hosted tool
// web_search", Savin on Discord, Codex 0.163.0-alpha), so a conversation
// that replays an earlier web_search_call under web.run is sent as Codex
// sent it, with no hosted tool added: web.run is the search the backend
// serves it, through /alpha/search.
func declaresSearch(tools []any) bool {
	for _, raw := range tools {
		t, _ := raw.(map[string]any)
		typ, _ := t["type"].(string)
		name, _ := t["name"].(string)
		switch {
		case strings.HasPrefix(typ, "web_search"):
			return true
		case typ == "function" && name == "web.run":
			return true
		case typ == "namespace" && name == "web":
			inner, _ := t["tools"].([]any)
			for _, raw := range inner {
				f, _ := raw.(map[string]any)
				if f["type"] == "function" && f["name"] == "run" {
					return true
				}
			}
		}
	}
	return false
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

func containsAny(list []any, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
