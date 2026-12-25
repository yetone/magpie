package agent

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/netguard"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/wslrun"
)

// An agent installed in a WSL distro reads its config there, not in
// Windows' home — so does the Codex app's WSL connection. On Windows magpie
// lists the distros (wsl.exe -l -q), asks each running one once for its
// $HOME and which of wslKinds' agents are there (never starting one that is
// stopped), and edits the files through \\wsl.localhost\<distro>. Each is
// an agent of its own, <id>@wsl:<distro> (codex@wsl:Ubuntu,
// pi@wsl:Ubuntu, claude@wsl:Ubuntu). The gateway it is pointed at is
// 127.0.0.1 when the distro's 127.0.0.1 reaches Windows' (mirrored or
// consomme networking, as the distro's wslinfo says, wslrun.HostLoopback;
// or mirrored in .wslconfig where there is no wslinfo); under NAT it is
// Windows as WSL sees it, which reaches the gateway only while that
// listens beyond loopback.

// place is where an agent lives: its home as magpie opens it, how a path
// there is spelt in the agent's own config, and the gateway as it reaches
// it. here(home) is this machine's.
type place struct {
	home  string
	id    string              // the agent's id when not its own: its stash keys go under it
	spell func(string) string // a path under home as the agent names it; nil: as is
	sys   func(string) string // a path of the agent's system (/etc/…) as magpie opens it; nil: as is
	base  func() string       // the gateway's URL from the agent; nil: gateway.URL
	// cold: a stopped distro's, whose files can't be looked at without
	// starting it — an agent built there takes its files at their defaults
	cold bool
	// version is the agent's CLI's there, as the probe found it; "" when
	// not known (one on this machine is asked itself)
	version string
	// reach is a path under home as magpie can open it (distro.open): one
	// below a link the distro has is opened where the link leads; nil: as
	// is. unreached keeps the first path it couldn't tell the way to.
	reach     func(string) (string, error)
	unreached *error
	// chmod takes the group's and others' bits off a file under home, where
	// magpie's own mode doesn't hold (a distro's: see ownerOnly); nil: here
	chmod func(string) error
	// dir is the agent's config folder when magpie keeps one of its own
	// for it (claude-magpie's launch file, claude_launch.go); "": its own
	dir string
	// wsl is the distro of an agent there, for one magpie runs there
	// itself (Claude Science's daemon); nil on this machine
	wsl *distro
	// gen: a place made for a headless generation (gen.go), whose files
	// go to another computer
	gen bool
	// held is what the change going on there does to the stash, kept until
	// its file is written (once); nil with none
	held *heldStash
	// drafts are the files that change is made in, their text in memory
	// (edit.Once) to their path
	drafts map[string]string
}

func here(home string) place { return place{home: home} }

// open is path, a path under the place's home, where magpie can open it:
// in a WSL distro, a folder that is a link there (~/.codex ->
// /mnt/c/Users/me/.codex, #4502) is opened where it leads, as nothing
// below it can be opened through \\wsl.localhost. A link the distro
// couldn't resolve leaves path as it is, and the place unreached.
func (p place) open(path string) string {
	if p.reach == nil {
		return path
	}
	o, err := p.reach(path)
	if err != nil {
		if p.unreached != nil && *p.unreached == nil {
			*p.unreached = err
		}
		return path
	}
	return o
}

// join is filepath.Join(home, elem...), opened where magpie can (open).
func (p place) join(elem ...string) string {
	return p.open(filepath.Join(append([]string{p.home}, elem...)...))
}

// getenv is this machine's variable for this machine's agent; "" for one
// in a distro, whose variables magpie can't read.
func (p place) getenv(k string) string {
	if p.spell != nil {
		return ""
	}
	return appdir.Getenv(k)
}

// codexHome is Codex's folder at the place: $CODEX_HOME on this machine
// (appdir.CodexHome), ~/.codex in a distro, whose variables magpie can't
// read.
func (p place) codexHome() string {
	if p.spell != nil {
		return p.join(".codex")
	}
	return appdir.CodexHomeIn(p.home)
}

// claudeDir is Claude Code's folder at the place: $CLAUDE_CONFIG_DIR on
// this machine (appdir.ClaudeDir), ~/.claude in a distro, whose variables
// magpie can't read.
func (p place) claudeDir() string {
	if p.dir != "" {
		return p.dir
	}
	if p.spell != nil {
		return p.join(".claude")
	}
	return appdir.ClaudeDirIn(p.home)
}

// hermesHome is Hermes Agent's folder at the place: $HERMES_HOME, else
// %LOCALAPPDATA%\hermes on Windows and ~/.hermes elsewhere, on this machine
// (appdir.HermesHome); ~/.hermes in a distro, which is Linux and whose
// variables magpie can't read.
func (p place) hermesHome() string {
	if p.spell != nil {
		return p.join(".hermes")
	}
	return appdir.HermesHomeIn(p.home)
}

// hermesDefault is Hermes's default folder at the place, whatever
// HERMES_HOME says: the root of its profiles.
func (p place) hermesDefault() string {
	if p.spell != nil {
		return p.join(".hermes")
	}
	return appdir.HermesDefaultIn(p.home)
}

// exists is whether there is a file or folder at path, as an agent looks
// for the one it reads; false at a cold place.
func (p place) exists(path string) bool {
	if p.cold {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}

// isDir is isDir at the place; false at a cold one.
func (p place) isDir(path string) bool { return !p.cold && isDir(path) }

func (p place) gw() string {
	if p.base != nil {
		return p.base()
	}
	return gateway.URL()
}

func (p place) v1() string { return p.gw() + "/v1" }

// codexURL is where Codex's built-in OpenAI provider reaches magpie: with
// the local key first in the path while one is asked here (keyPathAt), as
// it sends its ChatGPT sign-in as its bearer.
func (p place) codexURL() string { return p.gw() + keyPathAt(p.gw()) + gateway.CodexPath }

// host is the gateway's host as the agent reaches it.
func (p place) host() string {
	if p.base == nil {
		return "127.0.0.1"
	}
	h, _, err := net.SplitHostPort(strings.TrimPrefix(p.base(), "http://"))
	if err != nil {
		return "127.0.0.1"
	}
	return h
}

// native is a path under home as the agent names it in its config.
func (p place) native(path string) string {
	if p.spell == nil {
		return path
	}
	return p.spell(path)
}

// key is a stash key of this machine's agent ("codex.model") as this
// place's agent's.
func (p place) key(k string) string {
	if p.id == "" {
		return k
	}
	_, rest, _ := strings.Cut(k, ".")
	return p.id + "." + rest
}

// distro is one WSL distro, as probed.
type distro struct {
	Name    string          `json:"name"`
	Home    string          `json:"home"`              // $HOME inside it, e.g. /home/me
	Root    string          `json:"root"`              // where magpie opens its / from, e.g. \\wsl.localhost\Ubuntu
	Has     map[string]bool `json:"has"`               // "dir:.codex", "bin:pi": what the probe found
	Probe   int             `json:"probe,omitempty"`   // the wslProbeVersion that found it
	Gateway string          `json:"gateway,omitempty"` // the Windows host as the distro reaches it, when not at 127.0.0.1
	// Was are the addresses it reached Windows at before, newest last: an
	// agent's config still on one is offered the one now (#1013)
	Was    []string          `json:"was,omitempty"`
	Values map[string]string `json:"values,omitempty"` // its agents' fields as last read (wslKind.memo), shown while it is stopped
	// Net is WSL's networking mode as the distro's wslinfo said at the
	// last probe ("mirrored", "consomme", "nat", "bridged", "none", and
	// "virtioproxy" before WSL 2.9); "" when it couldn't say (a WSL without
	// wslinfo), and .wslconfig is read instead
	Net string `json:"net,omitempty"`
	// Versions is what the CLIs of wslKinds that ask (version) said their
	// versions are at the last probe, by the kind's id
	Versions map[string]string `json:"versions,omitempty"`
	// Paths is where the probe found each command in the distro, by name
	// ("opencode": /home/me/.opencode/bin/opencode); a distro probed
	// before this has none until it is probed again
	Paths map[string]string `json:"paths,omitempty"`
	// OmpProfiles are the named omp profiles the probe found under
	// ~/.omp/profiles there: each is an agent of its own (omp#<name>).
	// Kept so a stopped distro lists them without being started.
	OmpProfiles []string `json:"ompProfiles,omitempty"`
	// Links are the agents' folders (and files) under $HOME that lead
	// elsewhere, by their path under it (".codex"): where readlink -f
	// there says they lead, "" where it couldn't say (#4502)
	Links map[string]string `json:"links,omitempty"`
	// Drives are where Windows' drives are mounted in it, by mount point:
	// "/mnt/c" is "C:"
	Drives map[string]string `json:"drives,omitempty"`
	// Mirrored is whether the distro's 127.0.0.1 is Windows' (mirror): in
	// mirrored networking, or in consomme
	Mirrored bool `json:"-"`
	// noRelay: consomme with localhostForwarding=false in .wslconfig, where
	// the distro's 127.0.0.1 is its own after all
	noRelay bool
	Running bool `json:"-"`
	// up asks whether it runs now (wslUp), for one wslDistros listed
	up func() bool
}

// live is whether the distro runs now: asked of wsl.exe again, at most
// wslRunningAge after the last answer, for one wslDistros listed (an
// agent of it may be read after the user stopped it); Running otherwise.
func (d distro) live() bool {
	if d.up == nil {
		return d.Running
	}
	return d.up()
}

// local is a path inside the distro as magpie opens it.
func (d distro) local(linux string) string {
	return d.Root + strings.ReplaceAll(linux, "/", string(filepath.Separator))
}

// native is a path magpie opens as the distro spells it: one open moved
// to where a link leads is spelt through the link, as the agent knows it.
func (d distro) native(local string) string {
	best, spelt := "", ""
	for rel, to := range d.Links {
		if to == "" {
			continue
		}
		at := d.where(to)
		if r, ok := below(local, at); ok && len(at) > len(best) {
			best, spelt = at, strings.TrimRight(d.Home, "/")+"/"+rel+strings.ReplaceAll(r, string(filepath.Separator), "/")
		}
	}
	if best != "" {
		return spelt
	}
	rel := local
	if len(local) >= len(d.Root) && strings.EqualFold(local[:len(d.Root)], d.Root) {
		rel = local[len(d.Root):]
	}
	rel = strings.ReplaceAll(rel, `\`, "/")
	if !strings.HasPrefix(rel, "/") {
		rel = "/" + rel
	}
	return rel
}

// open is local, a path in the distro as magpie opens it, where magpie can
// open it. Through \\wsl.localhost Windows can't follow a link the
// distro has: a path below ~/.codex, when that leads to
// /mnt/c/Users/me/.codex, can be neither made, written, read nor listed,
// and a mkdir of ~/.codex itself says it exists (linusxiong's #4502). So a
// path at or below one of Links is opened where the link leads: on one of
// Windows' drives, there itself (C:\Users\me\.codex); elsewhere in the
// distro, through \\wsl.localhost again. A link the distro couldn't
// resolve is an error: where it leads isn't guessed.
func (d distro) open(local string) (string, error) {
	h := d.local(d.Home)
	best, rest := "", ""
	for rel := range d.Links {
		at := filepath.Join(h, filepath.FromSlash(rel))
		r, ok := below(local, at)
		if ok && len(rel) > len(best) {
			best, rest = rel, r
		}
	}
	if best == "" {
		return local, nil
	}
	to := d.Links[best]
	if to == "" {
		return "", fmt.Errorf("~/%s in WSL %s is a link magpie couldn't follow (readlink -f there failed), so nothing is written through it; check where it points from a shell there", best, d.Name)
	}
	return d.where(to) + rest, nil
}

// where is linux, a path in the distro, as magpie opens it: on one of
// Windows' drives, the drive's own path; anywhere else, through the
// distro's root.
func (d distro) where(linux string) string {
	drives := d.Drives
	if len(drives) == 0 {
		// a probe before Drives: WSL's default mounts, /mnt/<letter>
		if rest, ok := strings.CutPrefix(linux, "/mnt/"); ok && len(rest) >= 1 && (len(rest) == 1 || rest[1] == '/') && isLetter(rest[0]) {
			drives = map[string]string{"/mnt/" + rest[:1]: strings.ToUpper(rest[:1]) + ":"}
		}
	}
	best := ""
	for m := range drives {
		if (linux == m || strings.HasPrefix(linux, m+"/")) && len(m) > len(best) {
			best = m
		}
	}
	if best == "" {
		return d.local(linux)
	}
	return wslDrive(drives[best]) + strings.ReplaceAll(strings.TrimPrefix(linux[len(best):], "/"), "/", string(filepath.Separator))
}

// wslDrive is the root of a Windows drive ("C:") as magpie opens it; a var
// for tests.
var wslDrive = func(drive string) string { return drive + `\` }

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// below is what path has below dir (with its leading separator, "" for
// dir itself), and whether it is dir or under it; Windows' paths compared
// without case.
func below(path, dir string) (string, bool) {
	if len(path) < len(dir) || !strings.EqualFold(path[:len(dir)], dir) {
		return "", false
	}
	rest := path[len(dir):]
	if rest != "" && rest[0] != filepath.Separator {
		return "", false
	}
	return rest, true
}

// mirror settles Mirrored from what wslinfo said at the probe, or, when it
// couldn't, from cfg (.wslconfig) saying mirrored: a WSL without wslinfo
// predates consomme, so .wslconfig's consomme isn't taken for one. Under
// consomme, cfg's localhostForwarding=false (wsl2.localhostForwarding)
// turns the relay of 127.0.0.1 off; it stays the address, with a notice,
// as Windows' next hop (the default route) is never Windows there.
func (d *distro) mirror(cfg string) {
	d.Mirrored = wslrun.HostLoopback(d.Net) || d.Net == "" && wslMirrored(cfg)
	d.noRelay = d.Net != "mirrored" && wslrun.HostLoopback(d.Net) && wslOff(cfg, "localhostForwarding")
}

// notMirrored is the notice of an agent in a distro not known to be in
// mirrored networking: what WSL said, or that only .wslconfig was read.
func (d distro) notMirrored(agent string) string {
	n := noticeWSLNotMirrored
	if d.Net == "" {
		n = noticeWSLNoMode
	}
	return n.say("distro", d.Name, "net", d.Net, "agent", agent, "url", d.base())
}

// base is the gateway's URL from inside the distro.
func (d distro) base() string {
	if d.Mirrored || d.Gateway == "" {
		return gateway.URL()
	}
	return "http://" + net.JoinHostPort(d.host(), gateway.Port())
}

// host is Windows as the distro reaches it: Gateway, or under NAT the WSL
// via (gateway.WSLVia) where a firewall keeps WSL off Gateway (wslFindVia).
func (d distro) host() string {
	if d.Gateway == "" || d.Net == "bridged" || wslrun.HostLoopback(d.Net) || !gateway.OnWSLNet(d.Gateway) {
		return d.Gateway
	}
	if v := gateway.WSLVia(); len(v) > 0 {
		return v[0].String()
	}
	return d.Gateway
}

func (d distro) place(id string) place {
	kind, _, _ := strings.Cut(id, "@")
	// a profile's row is omp#<name>@wsl:<distro>, whose kind is
	// omp#<name>: the probe keeps the binary version under omp, so the
	// lookup cuts the profile off
	if k, _, ok := strings.Cut(kind, "#"); ok {
		kind = k
	}
	return place{home: d.local(d.Home), id: id, spell: d.native, sys: d.local, base: d.base, cold: !d.Running, version: d.Versions[kind],
		reach: d.open, unreached: new(error), chmod: d.chmod, wsl: &d}
}

// chmod takes the group's and others' bits off local, a file in the distro
// magpie opens, from inside it: a file written through \\wsl.localhost is
// 0644 there whatever mode magpie asks for, and a key store so is refused.
func (d distro) chmod(local string) error {
	if _, err := os.Stat(local); err != nil {
		return nil
	}
	// a failure is said in the log, not as the pick's: the route and the key
	// are written, and the next pick or sync tries again
	if out, err := wslRun(30*time.Second, "-d", d.Name, "-e", "chmod", "go-rwx", d.native(local)); err != nil {
		log.Printf("chmod go-rwx %s in %s: %v %s", d.native(local), d.Name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// wslKind is an agent magpie looks for in a distro: what the probe finds
// of it, and how it lives at a place. Adding one here is all it takes.
type wslKind struct {
	id, name string
	// dir, under $HOME, and bin, on its PATH: either says it is there; ""
	// for one that says nothing (a folder other tools keep too)
	dir, bin string
	// file, under $HOME, is an executable that says it is there, a glob
	// for its version's folder ("" none): one that isn't the distro's
	// command, but another system's (the Antigravity app's language
	// server, which the app on Windows puts there)
	file    string
	in      func(place) *Agent // the agent at a place, as on this machine
	restart notice             // advice after a change, when mirrored; "" none
	// restartAt, when set, is restart's choice at a place (kimi-cli or Kimi
	// Code 2.x, told by the folder there)
	restartAt func(place) notice
	// installed, under $HOME, is where its installer puts bin, looked at
	// before the distro's PATH: a command another tool has the name of,
	// which may come first there ("" none)
	installed string
	// version: the probe asks the distro's own bin its version (--version),
	// for an agent whose config depends on it
	version bool
	// accept, when set, is whether what the probe found is the agent: a
	// command another tool's release shares the name of, told by its version
	accept func(d distro) bool
	// asleep, when set, is a stopped distro's options for a field, which
	// must read nothing of its files; nil keeps the live agent's
	asleep func(key string) func(map[string]string) []Option
	// ownNotice keeps the agent's own notice: one that reaches the gateway
	// under NAT by a way of its own (Claude Science's relay)
	ownNotice bool
}

// served is k with its agent the plugin's, where a plugin that says wsl
// serves the built-in now (agentMovers).
func (k wslKind) served() wslKind {
	if p := movedAgent(k.id); p != nil && p.Desc.WSL {
		k.in = func(at place) *Agent { return plugged(at, p) }
	}
	return k
}

var wslKinds = []wslKind{
	// its daemon, which magpie starts there itself (claudescience_wsl.go):
	// the probe looks in ~/.local/bin, where its installer puts it
	{id: ScienceID, name: scienceName, dir: ".claude-science", bin: "claude-science", in: scienceIn, ownNotice: true},
	{id: "codex", name: "Codex", dir: ".codex", bin: "codex", in: codexIn,
		restart: newNotice("{agent} in WSL {distro} builds its model list at start-up — restart it, the app-server its sessions share ({command} there) and the Codex app's WSL connection to see this."),
		asleep: func(key string) func(map[string]string) []Option {
			switch key {
			case "model", "subagent", "memories":
				return func(map[string]string) []Option {
					// over several accounts magpie routes, so they are
					// offered via magpie too, as on a live Codex (#1603)
					if codexFailover() {
						return withVia(group("OpenAI", codexNamed(ownCodex())), "codex", "")
					}
					own := codexInMagpie(group("OpenAI", codexNamed(ownCodex())))
					return append(own, codexViaMagpieFor(own)...)
				}
			case "effort":
				return func(cur map[string]string) []Option {
					return codexEfforts(append(catalog.Codex(), magpieModels("codex")...), cur["model"])
				}
			case "subagent_effort":
				return func(cur map[string]string) []Option {
					m := cur["subagent"]
					if m == "" {
						m = cur["model"]
					}
					if e := catalog.Efforts(append(catalog.Codex(), magpieModels("codex")...), m); len(e) > 0 {
						return static(e...)
					}
					return static("low", "medium", "high", "xhigh")
				}
			}
			return nil
		}},
	// its version says which file its MCP servers go in (Pi 0.99 reads
	// mcp.json itself, library's piMCP)
	{id: "pi", name: "Pi", dir: ".pi", bin: "pi", in: piIn, version: true,
		asleep: func(key string) func(map[string]string) []Option {
			if key == "model" {
				// the providers of its auth.json are the distro's files
				return func(cur map[string]string) []Option {
					return withVia(ownOptions("", cur["model"]), "pi", magpieID+"/")
				}
			}
			if key == "subagent" {
				// whether pi-subagents is there is the distro's files' to
				// say: offered while one is set, as magpie last saw it
				return func(cur map[string]string) []Option {
					if cur["subagent"] == "" {
						return nil
					}
					return withVia(ownOptions("", cur["subagent"]), "pi", magpieID+"/")
				}
			}
			if key == "subagent_effort" {
				// and the level they run at, the same way
				return func(cur map[string]string) []Option {
					if cur["subagent_effort"] == "" {
						return nil
					}
					return static(piLevels...)
				}
			}
			return nil
		}},
	// OmO, a fork of Pi, at its default folder: the distro's variables
	// that move it aren't read
	{id: "omo", name: "OmO", dir: ".omo", bin: "omo", in: omoIn,
		asleep: func(key string) func(map[string]string) []Option {
			if key == "model" {
				return func(cur map[string]string) []Option {
					return withVia(ownOptions("", cur["model"]), "omo", magpieID+"/")
				}
			}
			return nil
		}},
	// Prime Agent, Pi's files in a folder of its own, at its default
	// folder: the distro's variable that moves it isn't read
	{id: "prime-agent", name: "Prime Agent", dir: ".prime/agent", bin: "prime-agent", in: primeAgentIn,
		asleep: func(key string) func(map[string]string) []Option {
			if key == "model" {
				return func(cur map[string]string) []Option {
					return withVia(ownOptions("", cur["model"]), "prime-agent", magpieID+"/")
				}
			}
			return nil
		}},
	// mu, Pi's files in ~/.mu/agent: the distro's variables that move it
	// and its old ~/.kyrn aren't read. No bin: mu is maildir-utils' too
	{id: "mu", name: "mu", dir: ".mu/agent", in: muIn,
		asleep: func(key string) func(map[string]string) []Option {
			if key == "model" {
				return func(cur map[string]string) []Option {
					return withVia(ownOptions("", cur["model"]), "mu", magpieID+"/")
				}
			}
			return nil
		}},
	// Feynman, Pi's files in ~/.feynman/agent: the distro's FEYNMAN_HOME
	// that moves it isn't read
	{id: "feynman", name: "Feynman", dir: ".feynman/agent", bin: "feynman", in: feynmanIn,
		asleep: func(key string) func(map[string]string) []Option {
			if key == "model" {
				return func(cur map[string]string) []Option {
					return withVia(ownOptions("", cur["model"]), "feynman", magpieID+"/")
				}
			}
			return nil
		}},
	{id: "stepcode", name: "StepCode", dir: ".stepcode", in: stepcodeIn,
		asleep: wslOwnAsleep("stepcode", "model")},
	// only its settings.json: its sign-in, sessions and prompt history,
	// read on this machine for Claude Code here, aren't read in a distro.
	// Its version says whether it still has an auto mode check of its own
	// (claudeLocalCheckEnds)
	{id: "claude", name: "Claude Code", dir: ".claude", bin: "claude", in: claudeIn, version: true,
		asleep: func(key string) func(map[string]string) []Option {
			switch key {
			case "model":
				// whether it has a base URL of its own is the distro's file
				return func(cur map[string]string) []Option {
					return joinedVia(group("Claude Code", claudeOwn(cur["model"], nil, catalog.Provider("anthropic"))), claudeViaShared(false), [2]string{"\x00claude-via", "\x00asleep"})
				}
			case "effort", "ultracode", "statusline":
				// their own options read only what was last seen; magpie's
				// status line isn't offered in a distro
				return nil
			case "login":
				// its sign-in, while the model last seen is magpie's
				return func(cur map[string]string) []Option {
					if !isMagpie(cur["model"]) {
						return nil
					}
					return claudeSignIns()
				}
			}
			// a tier's effort or the subagents': the levels of the model it
			// was last seen on, as when running, not a model to pick
			if tier, ok := strings.CutSuffix(key, "_effort"); ok {
				return func(cur map[string]string) []Option {
					if !isMagpie(cur["model"]) {
						return nil
					}
					return static(tierEfforts(cmp.Or(cur[tier], cur["model"]))...)
				}
			}
			// a tier, the subagents or auto mode: magpie's models while the
			// model last seen is one
			return func(cur map[string]string) []Option {
				if !isMagpie(cur["model"]) {
					return nil
				}
				return claudeViaMagpie(false)
			}
		}},
	// The CLIs below keep a plain file in the distro's home, written as on
	// this machine, at their default folders: the distro's variables that
	// move them (OPENCODE_CONFIG_DIR, KIMI_CODE_HOME, HERMES_HOME, …)
	// aren't read. Each one's restart advice is its own Notice's.
	// its version says whether its config is written in OpenCode 2's words
	// (ocFile)
	{id: "opencode", name: "OpenCode", dir: ".config/opencode", bin: "opencode", in: opencodeIn, version: true,
		restart: newNotice("{agent} in WSL {distro} reads its config at start-up — restart open opencode sessions to use this."),
		asleep:  wslOwnAsleep("opencode", "model", "small")},
	{id: "mimocode", name: "MiMo Code", dir: ".config/mimocode", bin: "mimo", in: mimocodeIn,
		restart: newNotice("{agent} in WSL {distro} reads its config at start-up — restart open mimo sessions to use this."),
		asleep:  wslOwnAsleep("mimocode", "model", "small")},
	// Kimi Code's ~/.kimi-code, or the old kimi-cli's ~/.kimi where that is
	// all there is; a stopped distro's is looked at once it is started
	{id: "kimi", name: "Kimi Code", dir: ".kimi-code", bin: "kimi", in: kimiIn,
		restart: noticeWSLKimiCode, restartAt: kimiWSLNotice,
		asleep: func(key string) func(map[string]string) []Option {
			if key != "model" {
				return nil
			}
			return func(cur map[string]string) []Option {
				return withVia(kimiOwnOptions("", cur["model"]), "kimi", magpieID+"/")
			}
		}},
	// Qwen Code's ~/.qwen, one settings.json of the same shape as this
	// machine's; a stopped distro's is looked at once it is started
	// its version says whether its settings are 1.x's providers or 0.x's
	// modelProviders (qwenOneX)
	{id: "qwen", name: "Qwen Code", dir: ".qwen", bin: "qwen", in: qwenIn, version: true,
		restart: newNotice("{agent} in WSL {distro} reads a session's model at start-up — start a new session, or /model anew, to use this."),
		asleep: func(key string) func(map[string]string) []Option {
			if key != "model" {
				return nil
			}
			return func(cur map[string]string) []Option {
				return withVia(qwenOwnOptions("", "", "", cur["model"]), "qwen", magpieID+"/")
			}
		}},
	{id: "omp", name: "omp", dir: ".omp", bin: "omp", in: ompIn, version: true,
		restart: newNotice("{agent} in WSL {distro} reads its settings at start-up — restart open omp sessions to use this."),
		asleep: func(key string) func(map[string]string) []Option {
			if key == "effort" {
				return nil
			}
			return func(cur map[string]string) []Option {
				return withVia(ompOwnOptions("", cur[key]), "omp", magpieID+"/")
			}
		}},
	{id: "crush", name: "Crush", dir: ".config/crush", bin: "crush", in: crushIn,
		restart: newNotice("{agent} in WSL {distro} reads its settings at start-up — restart open crush sessions to use this."),
		asleep:  wslOwnAsleep("crush", "model", "small")},
	{id: "hermes", name: "Hermes Agent", dir: ".hermes", bin: "hermes", in: hermesIn,
		restart: newNotice("{agent} in WSL {distro} reads its settings at start-up — restart open Hermes sessions to use this.")},
	// no bin: morph is other tools' name too
	{id: "morph", name: "Mister Morph", dir: ".morph", in: morphIn,
		restart: newNotice("{agent} in WSL {distro} uses this for new tasks in its Console — restart open morph chats to use it there.")},
	// no bin: grok is also other tools' name, as on this machine
	{id: "grok", name: "Grok Build CLI", dir: ".grok", in: grokIn,
		restart: newNotice("{agent} in WSL {distro} reads its settings at start-up — restart open grok sessions to use this."),
		asleep: func(key string) func(map[string]string) []Option {
			if key != "model" {
				return nil
			}
			// its models_cache.json and config.toml are the distro's files
			return func(cur map[string]string) []Option {
				opts := viaMagpie("grok", magpieID+"/")
				for i := range opts {
					opts[i].Same = opts[i].own
				}
				return append(grokOwnOptions("", "", cur["model"]), opts...)
			}
		}},
	// Kigi, a fork of Grok Build, with its config.toml in ~/.kigi
	{id: "kigi", name: "Kigi", dir: ".kigi", bin: "kigi", in: kigiIn,
		restart: newNotice("{agent} in WSL {distro} reads its settings at start-up — restart open kigi sessions to use this."),
		asleep: func(key string) func(map[string]string) []Option {
			if key != "model" {
				return nil
			}
			// its models_cache.json and config.toml are the distro's files
			return func(cur map[string]string) []Option {
				return withVia(kigiOwnOptions("", "", cur["model"]), "kigi", magpieID+"/")
			}
		}},
	{id: "droid", name: "Droid", dir: ".factory", bin: "droid", in: droidIn,
		restart: newNotice("{agent} in WSL {distro} reads its settings at start-up — restart open droid sessions to use this."),
		asleep: func(key string) func(map[string]string) []Option {
			if key != "model" {
				return nil
			}
			return func(cur map[string]string) []Option {
				var own []Option
				if c := cur["model"]; c != "" && !usesMagpie(c) {
					own = append(own, Option{Value: c, Icon: modelIcon("", c)})
				}
				return withVia(group("Droid", own), "droid", magpieID+"/")
			}
		}},
	// fx by its folder, or before its first start by a command that says a
	// 0.x version: fx is also the JSON viewer's name (30 on). Its
	// installer's ~/.local/bin/fx is asked before the one on PATH, as on
	// this machine (fxVersion); the version says whether it takes each
	// model's reasoning levels (#6636).
	{id: "fx", name: "fx", dir: ".fx", bin: "fx", installed: ".local/bin/fx", in: fxIn, version: true,
		accept:  func(d distro) bool { return d.Has["dir:.fx"] || strings.HasPrefix(d.Versions["fx"], "0.") },
		restart: newNotice("{agent} in WSL {distro} reads its settings at start-up — restart open fx sessions to use this.")},
	{id: "commandcode", name: "Command Code", dir: ".commandcode", bin: "command-code", in: commandCodeIn,
		restart: newNotice("{agent} in WSL {distro} wants its own sign-in there (cmd login) even for models through magpie, and reads its settings at start-up — restart open Command Code sessions to use this.")},
	{id: "minimax-code", name: "MiniMax Code", dir: ".minimax", bin: "mcode", in: miniMaxIn,
		restart: newNotice("{agent} in WSL {distro} reads its settings at start-up — restart open mcode sessions to use this."),
		asleep: func(key string) func(map[string]string) []Option {
			if key != "model" {
				return nil
			}
			return func(cur map[string]string) []Option {
				return withVia(miniMaxOwnOptions("", cur["model"]), "minimax-code", magpieID+"/")
			}
		}},
	// version: a dsh with no profile yet is told from one before profiles
	// by it (liby233)
	{id: "dsh", name: "DeepSeek Harness", dir: ".dsh", bin: "dsh", in: dshIn, version: true,
		restart: newNotice("{agent} in WSL {distro} reads its config at start-up — restart open dsh sessions to use this."),
		asleep: func(key string) func(map[string]string) []Option {
			// the thinking levels hang on which patch lists there are, the
			// distro's files: a dsh of today's (0.1.5 on) is taken
			if key == "model" {
				return func(map[string]string) []Option {
					own := append([]Option{}, dshModels...)
					for i := range own {
						own[i].Direct = "DeepSeek"
					}
					return withVia(own, "dsh", magpieID+"/")
				}
			}
			if key != "effort" {
				return nil
			}
			return func(cur map[string]string) []Option {
				if ref, ok := strings.CutPrefix(cur["model"], magpieID+"/"); ok {
					return static(dshLevels("dsh", ref)...)
				}
				return static(dshEfforts...)
			}
		}},
	{id: "empryo", name: "Empryo", dir: ".empryo", bin: "empryo", in: empryoIn,
		restart: newNotice("{agent} in WSL {distro} reads its config at start-up — restart open empryo sessions to use this.")},
	// no bin: nanobot is other tools' name too
	{id: "nanobot", name: "nanobot", dir: ".nanobot", in: nanobotIn,
		restart: newNotice("{agent} in WSL {distro}: its gateway and WebUI take this at their next reply; restart an open `nanobot agent` chat to use it there.")},
	{id: "paimon", name: "Paimon", dir: ".config/paimon", bin: "paimon", in: paimonIn,
		restart: newNotice("{agent} in WSL {distro} reads its model at start-up — restart open paimon sessions there to use this.")},
	// Alma's desktop app (its folder made once opened) or alma-server,
	// reached at Windows' localhost (alma_wsl.go): it reads its providers
	// live, so nothing waits on a restart
	{id: "alma", name: "Alma", dir: ".config/alma", bin: "alma-server", in: almaIn,
		asleep: func(key string) func(map[string]string) []Option {
			if key != "model" {
				return nil
			}
			// its own providers are what its API says, which is asked only
			// while the distro runs
			return func(map[string]string) []Option { return withVia(nil, "alma", magpieID+"/") }
		}},
	{id: "miniq", name: "miniQ", dir: ".local/share/miniq", bin: "miniq", in: miniqIn,
		restart: newNotice("{agent} in WSL {distro}: magpie tells its running daemon; if it still answers with the old model, restart miniQ there.")},
	// Ante ships macOS and Linux builds alone, and suggests WSL on Windows,
	// so a Windows machine's Ante is usually this one
	{id: "ante", name: "Ante", dir: ".ante", bin: "ante", in: anteIn,
		restart: newNotice("{agent} in WSL {distro} reads its catalog at start-up — restart open ante sessions to use this.")},
	{id: "muse", name: "Muse Code", dir: ".config/muse", bin: "muse", in: museIn,
		restart: newNotice("{agent} in WSL {distro} reads its settings at start-up — restart open muse sessions to use this.")},
	{id: "qoder", name: "Qoder", dir: ".qoder", bin: "qodercli", in: qoderIn,
		restart: newNotice("{agent} in WSL {distro} reads its settings as a session starts — open sessions keep the model they have; new ones use this.")},
	{id: "qoder-cn", name: "Qoder CN", dir: ".qoder-cn", bin: "qoderclicn", in: qoderCNIn,
		restart: newNotice("{agent} in WSL {distro} reads its settings as a session starts — open sessions keep the model they have; new ones use this.")},
	// lgtm on Discord: magpie didn't find a CodeBuddy Code installed in WSL
	{id: "codebuddy", name: "CodeBuddy Code", dir: ".codebuddy", bin: "codebuddy", in: codebuddyIn,
		restart: newNotice("{agent} in WSL {distro} reads its model when a session starts — restart open codebuddy sessions, or run /clear in them, to use this.")},
	// Cline's CLI, and its VS Code extension in a Remote - WSL window, which
	// keep the same ~/.cline
	{id: "cline", name: "Cline", dir: ".cline", bin: "cline", in: clineIn,
		restart: newNotice("{agent} in WSL {distro} reads its provider as a session starts — open sessions keep the model they have; new ones use this. Reload VS Code's window for its extension."),
		asleep:  wslOwnAsleep("cline", "model")},
	{id: "atomcode", name: "AtomCode", dir: ".atomcode", bin: "atomcode", in: atomcodeIn,
		restart: newNotice("{agent} in WSL {distro} reads its settings at start-up — restart open atomcode sessions to use this."),
		asleep: func(key string) func(map[string]string) []Option {
			if key != "model" {
				return nil
			}
			// the models of its config.toml are the distro's files
			return func(cur map[string]string) []Option {
				return withVia(atomcodeOwnModels("", cur["model"]), "atomcode", magpieID+"/")
			}
		}},
	// Open Code Review's ~/.opencodereview: no bin, as `ocr` is other
	// programs' name too; ocr reads its config on every run. A stopped
	// distro's config.json is looked at once it is started
	{id: ocrID, name: "Open Code Review", dir: ".opencodereview", in: ocrIn,
		asleep: wslOwnAsleep(ocrID, "model")},
	// Snow CLI's ~/.snow, its profiles the distro's own; a stopped
	// distro's are looked at once it is started
	{id: "snow", name: "Snow CLI", dir: ".snow", bin: "snow", in: snowIn,
		restart: newNotice("{agent} in WSL {distro} reads its profile at start-up — restart open snow sessions to use this."),
		asleep:  wslOwnAsleep("snow", "model")},
	// no dir: Antigravity keeps its folders in ~/.gemini too, so only the
	// command says Gemini CLI is there
	{id: "gemini", name: "Gemini CLI", bin: "gemini", in: geminiIn,
		restart: newNotice("{agent} in WSL {distro} reads its settings at start-up — restart open gemini sessions to see this."),
		asleep: func(key string) func(map[string]string) []Option {
			if key != "provider" {
				return nil
			}
			// which key its .env has is the distro's file
			return func(cur map[string]string) []Option {
				out := []Option{
					{Value: "google", Label: "Google", Icon: "gemini-color", Note: "Google account · OAuth sign-in"},
					{Value: "api-key", Label: "API key", Icon: "gemini-color"},
					{Value: "vertex", Label: "Vertex AI", Icon: "googlecloud-color", Note: "Vertex AI · $GOOGLE_CLOUD_PROJECT"},
				}
				if v := cur["provider"]; v == magpieID || v == "custom" {
					out = append(out, Option{Value: v})
				}
				return out
			}
		}},
	// Antigravity CLI, by its own folder under ~/.gemini or its command
	// (mimi001234 on Discord: magpie didn't find agy in WSL); it takes the
	// gateway only from how it is started, so the distro's shells get the
	// function agy (agyDistroFunction)
	{id: "agy", name: "Antigravity CLI", dir: ".gemini/antigravity-cli", bin: "agy", in: agyIn,
		restart: newNotice("{agent} in WSL {distro} takes magpie's gateway and model only from how it is started — type agy in a new terminal there: magpie put it in the shell's profile."),
		asleep: func(key string) func(map[string]string) []Option {
			if key != "model" {
				return nil
			}
			// its custom models are the distro's settings.json
			return func(cur map[string]string) []Option {
				var own []Option
				if c := cur["model"]; c != "" && !usesMagpie(c) {
					own = append(own, Option{Value: c, Icon: modelIcon("", c), Direct: "Google"})
				}
				return withVia(group("Antigravity CLI", own), "agy", magpieID+"/")
			}
		}},
	// the Antigravity app in WSL mode (2.30 on): the app stays on
	// Windows and runs its language server in the distro, which reads
	// the gateway in the distro's ~/.gemini/config/config.json
	// (antigravityIn). Found by that server, which the app installs at
	// $HOME/.antigravity-server/bin/<version>/language_server (its
	// dist/wsl.js, 2.35.1): ~/.gemini is agy's and Gemini CLI's too, and
	// ~/.antigravity-server alone may be Antigravity IDE's remote server
	{id: "antigravity", name: "Antigravity", file: ".antigravity-server/bin/*/language_server", in: antigravityIn,
		restart: newNotice("{agent} in WSL {distro} reads its gateway as its language server starts there — restart Antigravity, still in WSL mode, to use magpie's models."),
		asleep: func(key string) func(map[string]string) []Option {
			// the live one's ask the distro's files whether it is wired
			switch key {
			case "effort":
				return func(cur map[string]string) []Option {
					if !prefixed(cur["model"]) {
						return nil
					}
					return pickedEfforts("antigravity")
				}
			case "flash", "flashlite":
				return func(cur map[string]string) []Option {
					if !prefixed(cur["model"]) {
						return nil
					}
					return withVia(nil, "antigravity", magpieID+"/")
				}
			}
			return nil
		}},
	// Block's goose, by its folder alone: a goose command may be pressly's
	// database migration tool
	{id: "goose", name: "Goose", dir: ".config/goose", in: func(at place) *Agent { return gooseIn(at, at.join(".config")) },
		restart: newNotice("{agent} in WSL {distro} loads its providers at start-up — restart open goose sessions to use magpie's models."),
		asleep:  wslOwnAsleep("goose", "model")},
	// Reasonix's native CLI (1.39 on), by its command and the version it
	// gives: the historical npm client is reasonix too, and ~/.reasonix is
	// both's
	// MothX's ~/.mothx in the distro: its MOTHX_DIR there isn't read
	{id: "mothx", name: "MothX", dir: ".mothx", bin: "mothx", in: mothxIn,
		restart: newNotice("{agent} in WSL {distro} reads its settings at start-up — restart open mothx sessions to use this."),
		asleep:  wslOwnAsleep("mothx", "model")},
	// PenguinHarness's ~/.penguin/data in the distro: its PENGUIN_HOME
	// there isn't read; its server reads the file again as it changes
	{id: "penguin", name: "PenguinHarness", dir: ".penguin", bin: "penguin", in: penguinIn,
		asleep: wslOwnAsleep("penguin", "model")},
	// OpenClaw's ~/.openclaw in the distro (EKvan on Discord): its
	// OPENCLAW_HOME, OPENCLAW_STATE_DIR, OPENCLAW_PROFILE and
	// OPENCLAW_CONFIG_PATH there aren't read. Its gateway reads
	// openclaw.json again as it changes, so nothing restarts; its live
	// options read magpie's memory alone, so a stopped distro's are those.
	{id: "openclaw", name: "OpenClaw", dir: ".openclaw", bin: "openclaw", in: openClawAt,
		restart: newNotice("{agent} in WSL {distro} takes this up without a restart. A chat that already has a model keeps it: send /model default in that chat to move it onto this one.")},
	{id: "reasonix", name: "Reasonix", bin: "reasonix", in: reasonixIn, version: true,
		accept: func(d distro) bool {
			v := d.Versions["reasonix"]
			return strings.HasPrefix(v, "2.") || strings.HasPrefix(v, "1.39.")
		},
		restart: newNotice("{agent} in WSL {distro} reads its settings at start-up — start a new reasonix process to use this."),
		asleep: func(key string) func(map[string]string) []Option {
			switch key {
			case "model", "planner":
				return func(cur map[string]string) []Option {
					out := append(ownOptions("", cur[key]), viaMagpieShared("reasonix", magpieID+"/")...)
					if key == "planner" {
						out = append([]Option{{Value: "off", Label: "off", Note: "Disable the separate planner"}}, out...)
					}
					return out
				}
			case "effort":
				// the levels of magpie's model, as its provider is written them
				return func(cur map[string]string) []Option {
					ref, ok := strings.CutPrefix(cur["model"], magpieID+"/")
					if !ok {
						return nil
					}
					levels := reasonixCatalogAt(magpieModels("reasonix"), ref, "", "").Overrides[ref].Efforts
					if len(levels) == 0 {
						return nil
					}
					return static(append([]string{"auto"}, levels...)...)
				}
			}
			return nil
		}},
}

// wslOwnAsleep is a stopped distro's options for an agent's model fields
// (keys) whose live ones read its files: the providers of the value last
// seen, and magpie's.
func wslOwnAsleep(id string, keys ...string) func(string) func(map[string]string) []Option {
	return func(key string) func(map[string]string) []Option {
		if !slices.Contains(keys, key) {
			return nil
		}
		return func(cur map[string]string) []Option {
			return withVia(ownOptions("", cur[key]), id, magpieID+"/")
		}
	}
}

// found reports whether the probe found the agent in d.
func (k wslKind) found(d distro) bool {
	if k.accept != nil && !k.accept(d) {
		return false
	}
	return k.dir != "" && d.Has["dir:"+k.dir] || k.id == "alma" && d.Has["dir:"+almaWSLDataDir] || k.bin != "" && d.Has["bin:"+k.bin] || k.file != "" && d.Has["file:"+k.file]
}

// memo is the key a field of the agent is kept under in distro.Values:
// Codex's as they are, as wsl.json has always had them.
func (k wslKind) memo(key string) string {
	if k.id == "codex" {
		return key
	}
	return k.id + "." + key
}

// wslFound reports whether any agent magpie knows is in d.
func wslFound(d distro) bool {
	for _, k := range wslKinds {
		if k.found(d) {
			return true
		}
	}
	return false
}

// wslKept is whether magpie keeps a distro it probed: one of wslKinds is
// there, or the Copilot CLI's folder, whose sign-in it reads (#723), or
// the Antigravity app's data, whose sessions it reads.
func wslKept(d distro) bool {
	return wslFound(d) || d.Has["dir:"+wslCopilotDir] ||
		slices.ContainsFunc(wslAntigravityDirs, func(dir string) bool { return d.Has["dir:"+dir] })
}

// ListsFor is whose model lists an agent's are (provider.CatalogFor): its
// own id's, or, for one in a WSL distro, its Windows twin's (claude for
// claude@wsl:Ubuntu). A distro's agent is written magpie's models under
// that id and sends the gateway that id's key, so the models picked for
// its row are the ones it is shown only when kept under that id too (#927).
func (a *Agent) ListsFor() string {
	id, _, _ := strings.Cut(a.ID, "@wsl:")
	// a named omp profile (omp#work) shares omp's lists: it is another
	// omp, not another agent with a catalog of its own
	id, _, _ = strings.Cut(id, "#")
	return id
}

func wslKindOf(id string) wslKind {
	for _, k := range wslKinds {
		if k.id == id {
			return k
		}
	}
	panic("no WSL agent " + id)
}

// wslCodex is Codex in a distro.
func wslCodex(d distro) *Agent { return wslAgent(wslKindOf("codex"), d) }

// wslPi is Pi in a distro.
func wslPi(d distro) *Agent { return wslAgent(wslKindOf("pi"), d) }

// wslAgent is an agent in a distro: its own reading and writing, at the
// distro's home, with the distro's way to the gateway. A distro that isn't
// running is shown as magpie last saw it, and nothing of it is read: any
// access to its files starts it. Picking a value starts it, as asked.
func wslAgent(k wslKind, d distro) *Agent {
	id := k.id + "@wsl:" + d.Name
	at := d.place(id)
	a := k.in(at)
	if k.restartAt != nil {
		k.restart = k.restartAt(at)
	}
	a.ID, a.Name, a.Aliases, a.Bin, a.UA, a.WSL = id, k.name+" · WSL "+d.Name, nil, "", nil, d.Name
	a.wslVersion = at.version
	a.Gateway = d.base
	a.reachFrom = func(base string) (ok, known bool) {
		if !d.live() {
			return false, false // never started to be asked
		}
		key := "wsl " + d.Name + " " + base
		return probed(key, func() bool {
			if !d.live() {
				return true // stopped since: never started to be asked
			}
			ok, told := wslReach(d.Name, base)
			if (told && !ok || !wslViaFits(hostname(base))) && d.Gateway != "" && d.Net != "bridged" && gateway.OnWSLNet(base) {
				// shut from WSL: another of Windows' addresses may answer;
				// or on a via an older magpie took that is never one
				// (wslViaFits), answering or not: back on the WSL network
				if wslFindVia(d, base) {
					ok, told = true, true // asked again, it answered
				}
			} else if ok && told && wslOnVia(d, base) {
				// on a via that answers: the WSL network's address may
				// answer again, and is taken back when it does
				wslViaBack(d)
			}
			return ok || !told // can't tell: taken as answering
		})
	}
	if d.Running {
		a.Home = d.local(d.Home)
	}
	a.detect = func() bool { return k.found(d) }
	// its requests carry the agent's User-Agent and are counted as its
	// Windows twin's, so a prompt with none of "its" own seen isn't a bypass
	a.LastUsed = nil
	own := a.Notice
	a.Notice = func() string {
		if k.ownNotice && own != nil {
			return own()
		}
		if !d.Mirrored {
			return d.notMirrored(k.name)
		}
		if d.noRelay {
			return noticeWSLNoRelay.say("distro", d.Name, "net", d.Net, "agent", k.name)
		}
		if k.restart == "" {
			return ""
		}
		return k.restart.say("agent", k.name, "distro", d.Name, "command", provider.CodexDaemonRestart)
	}
	if !d.Running {
		return asleep(a, k, d)
	}
	if k.dir != "" {
		at.join(filepath.FromSlash(k.dir))
	}
	if err := *at.unreached; err != nil {
		return unreached(a, err)
	}
	if reached := a.Reached; reached != nil {
		a.Reached = func(since time.Time) (time.Time, string, bool) {
			if !d.live() {
				return time.Time{}, "", false
			}
			at, to, refused := reached(since)
			if sameHost(to, d.base()) {
				to = gateway.URL() // the gateway, however WSL reaches it
			}
			return at, to, refused
		}
	}
	if answered := a.Answered; answered != nil {
		a.Answered = func(since time.Time) (time.Time, string, string) {
			if !d.live() {
				return time.Time{}, "", ""
			}
			at, to, status := answered(since)
			if sameHost(to, d.base()) {
				to = gateway.URL() // the gateway, however WSL reaches it
			}
			return at, to, status
		}
	}
	// the agent may be read after the distro stopped (it is made at most
	// wslRunningAge before): what reads its files in the background asks
	// again first, and a stopped one reads as last seen
	for i := range a.Fields {
		f := &a.Fields[i]
		get, key := f.Get, k.memo(f.Key)
		f.Get = func() string {
			if !d.live() {
				return wslLastSeen(d.Name, key)
			}
			v := get()
			wslRemember(d.Name, key, v)
			return v
		}
	}
	if sync := a.Sync; sync != nil {
		a.Sync = func() error {
			if !d.live() {
				return nil // its files get the catalog once it runs
			}
			return sync()
		}
	}
	if check := a.Check; check != nil {
		a.Check = func() string {
			if !d.live() {
				return ""
			}
			return check()
		}
	}
	if outside := a.Outside; outside != nil {
		a.Outside = func() string {
			if !d.live() {
				return ""
			}
			return outside()
		}
	}
	for _, p := range []*func() bool{&a.Routed, &a.Joined, &a.Beside} {
		if f := *p; f != nil {
			*p = func() bool { return d.live() && f() }
		}
	}
	// a stopped distro's app can't be read: unknown, not "not added"
	if f := a.Added; f != nil {
		a.Added = func() (bool, bool) {
			if !d.live() {
				return false, false
			}
			return f()
		}
	}
	// its telemetry is the distro's file's (#7460); one stopped since is
	// asked first, and isn't started for it
	if tm := a.Telemetry; tm != nil {
		stopped := func() error {
			return fmt.Errorf("WSL %s isn't running; start it to change %s's telemetry", d.Name, k.name)
		}
		a.Telemetry = &Telemetry{all: tm.all,
			Get: func() (TelemetryState, error) {
				if !d.live() {
					return TelemetryState{}, stopped()
				}
				return tm.Get()
			},
			Set: func(off bool) error {
				if !d.live() {
					return stopped()
				}
				return tm.Set(off)
			},
		}
	}
	// what a set leaves is kept at once, in case the distro stops before
	// the next look
	kept := func(set func(string) error) func(string) error {
		if set == nil {
			return nil
		}
		return func(v string) error {
			err := set(v)
			for _, g := range a.Fields {
				g.Get()
			}
			wslSave()
			return err
		}
	}
	for i := range a.Fields {
		f := &a.Fields[i]
		f.Set, f.Back = kept(f.Set), kept(f.Back)
	}
	if whole := a.whole; whole != nil {
		a.whole = func(do func(in *Agent) error) error {
			return kept(func(string) error { return whole(do) })("")
		}
	}
	return a
}

// unreached is an agent in a distro whose folder is a link the distro
// couldn't resolve (distro.open): nothing of it is written, and each
// change, and its notice, says why.
func unreached(a *Agent, err error) *Agent {
	a.unreached = err
	a.Notice = func() string { return err.Error() }
	a.Telemetry = nil // its file can't be opened
	for i := range a.Fields {
		if a.Fields[i].Set != nil {
			a.Fields[i].Set = func(string) error { return err }
		}
		if a.Fields[i].Back != nil {
			a.Fields[i].Back = func(string) error { return err }
		}
	}
	if a.Sync != nil {
		a.Sync = func() error { return err }
	}
	if a.whole != nil {
		a.whole = func(func(in *Agent) error) error { return err }
	}
	return a
}

// Unreached is why magpie can't open the folder of a, an agent in a WSL
// distro: a link there the distro couldn't resolve; nil for any other.
func (a *Agent) Unreached() error { return a.unreached }

// WSLOpen is path, under the home of a, an agent in a WSL distro, where
// magpie can open it (distro.open): below a link of the distro's, where
// the link leads. The error says a link there couldn't be resolved. Any
// other agent's path is as it is.
func WSLOpen(a *Agent, path string) (string, error) {
	if a == nil || a.WSL == "" {
		return path, nil
	}
	wsl.Lock()
	d := wsl.seen[a.WSL]
	var c distro
	if d != nil {
		c = *d
	}
	wsl.Unlock()
	if d == nil || c.Root == "" {
		return path, nil
	}
	return c.open(path)
}

// WSLBin is where the distro's probe found the command of a, an agent in
// a WSL distro, as the distro spells it (/home/me/.nvm/…/bin/claude); ""
// when it found none there or a isn't in WSL. A tool run for a in the
// distro (billion-context's installer runs `claude mcp add`) is given its
// folder on PATH, since a login shell's PATH may not reach a Node
// manager's folder (wslbin).
func WSLBin(a *Agent) string {
	if a == nil || a.WSL == "" {
		return ""
	}
	kind, _, _ := strings.Cut(a.ID, "@")
	kind, _, _ = strings.Cut(kind, "#")
	wsl.Lock()
	defer wsl.Unlock()
	d := wsl.seen[a.WSL]
	if d == nil {
		return ""
	}
	for _, k := range wslKinds {
		if k.id == kind && k.bin != "" {
			if p := d.Paths[k.bin]; strings.HasPrefix(p, "/") {
				return p
			}
		}
	}
	return ""
}

// WSLLocal is linux, an absolute path as the distro of a spells it
// (one an agent's own config names), where magpie opens it: through the
// distro's root, below a link where the link leads (WSLOpen).
func WSLLocal(a *Agent, linux string) (string, error) {
	d, err := agentDistro(a)
	if err != nil {
		return "", err
	}
	return d.open(d.local(linux))
}

// asleep is a stopped distro's agent: its fields read what magpie last
// saw, their options come from magpie alone, and it has no files to check,
// sync or migrate (Path and Dir are empty); setting a field goes to the
// files, which starts the distro.
func asleep(live *Agent, k wslKind, d distro) *Agent {
	started := false
	a := &Agent{ID: live.ID, Name: live.Name, Icon: live.Icon, WSL: d.Name, detect: live.detect, Spelled: live.Spelled, ModelAliases: live.ModelAliases, NoNames: live.NoNames,
		Notice: func() string {
			if started {
				return live.Notice()
			}
			return noticeWSLAsleep.say("distro", d.Name)
		}}
	for _, lf := range live.Fields {
		key := lf.Key
		f := Field{Key: key, Label: lf.Label, Quiet: lf.Quiet, Live: lf.Live, Follows: lf.Follows, Own: lf.Own, OwnValue: lf.OwnValue, Setting: lf.Setting, Options: lf.Options,
			Get: func() string { return wslLastSeen(d.Name, k.memo(key)) },
			Set: func(v string) error {
				// opening a stopped distro's files is aborted rather than
				// waiting for it to start, so it is started first
				if _, err := wslRun(time.Minute, "-d", d.Name, "-e", "true"); err != nil {
					return fmt.Errorf("start WSL %s: %w", d.Name, err)
				}
				started = true
				// the agent again, now its files can be looked at: which of
				// them it reads (opencode.jsonc or .json, ~/.kimi-code or
				// ~/.kimi) is theirs to say, not the defaults it was built on
				w := d
				w.Running = true
				warm := k.in(w.place(live.ID))
				wf := warm.Field(key)
				if wf == nil || wf.Set == nil {
					return fmt.Errorf("%s has no %s", live.Name, key)
				}
				err := wf.Set(v)
				// a model settles the effort too
				for _, f := range warm.Fields {
					wslRemember(d.Name, k.memo(f.Key), f.Get())
				}
				wslSave()
				return err
			}}
		if k.asleep != nil {
			if o := k.asleep(key); o != nil {
				f.Options = o
			}
		}
		// Claude Code's claude.ai sign-in is kept only where the gateway
		// takes any key, which the distro's address says without its files
		if k.id == "claude" && key == "login" && d.place(live.ID).gwKey() != gateway.Token {
			f.Options = func(map[string]string) []Option { return nil }
		}
		a.Fields = append(a.Fields, f)
	}
	return a
}

// wslAgents are the agents in this machine's WSL distros; none off Windows.
func wslAgents() []*Agent {
	if !wslLooks() {
		return nil
	}
	return wslAgentsOf(wslDistros())
}

func wslAgentsOf(ds []distro) []*Agent {
	var out []*Agent
	for _, d := range ds {
		// only the agents it has: magpie writes nothing for one that isn't
		// there, and doesn't make it, which reads its files: a stopped
		// distro's files opened start it again (#3896)
		for _, k := range wslKinds {
			if k.found(d) {
				out = append(out, wslAgent(k.served(), d))
			}
		}
		// the named omp profiles the probe remembered: the row is made
		// because the probe found it, not because a default omp row is
		// there, and its detection is that memory
		for _, name := range d.OmpProfiles {
			k := wslKindOf("omp")
			k.id, k.name = "omp#"+name, "omp · "+name
			k.in = func(at place) *Agent {
				dir := at.join(".omp", "profiles", name, "agent")
				return ompAt(at, dir, func() ompProviderEntry { return ompProviderAt(at.gw(), at.ompVersion(dir)) })
			}
			out = append(out, wslAgent(k, d))
		}
	}
	return out
}

// wslHomes are the distros agents (or the Copilot CLI's folder, or the
// Antigravity app's data, wslKept)
// were found in, each user's home as magpie
// opens it, for internal/sessions to read their sessions in; none off
// Windows. A stopped distro's is its home as last probed.
func wslHomes() []sessions.WSLHome {
	if !wslLooks() {
		return nil
	}
	return wslHomesOf(wslDistros())
}

func wslHomesOf(ds []distro) []sessions.WSLHome {
	var out []sessions.WSLHome
	for _, d := range ds {
		if d.Root == "" || d.Home == "" {
			continue
		}
		open := func(path string) string {
			if to, err := d.open(path); err == nil {
				return to
			}
			return path
		}
		out = append(out, sessions.WSLHome{Distro: d.Name, Home: d.local(d.Home), Running: d.Running, Open: open})
	}
	return out
}

// wslAnswered is whether wsl.exe answered the last list of distros, so an
// empty wslHomes means no distro has an agent (sessions.WSLListed).
func wslAnswered() bool {
	wslDistros()
	wsl.Lock()
	defer wsl.Unlock()
	return wsl.listed
}

// wslCopilotDir is the Copilot CLI's folder under a distro's $HOME: not an
// agent magpie sets up, but a sign-in it uses (provider.CopilotWSLDirs),
// so a distro that has only it is kept as one agents are found in (#723).
const wslCopilotDir = ".copilot"

// wslAntigravityDirs are the Antigravity app's data folders under a
// distro's $HOME. The Windows app connected to a WSL distro runs its
// language server there (`$HOME/.antigravity-server/bin/<version>/
// language_server`, started through wsl.exe with --app_data_dir
// antigravity, Antigravity 2.x's dist/wsl.js), which keeps the
// conversations in the distro's ~/.gemini/antigravity, not Windows'
// (@guyng35955 on X: no usage for Antigravity connected to WSL Ubuntu).
// Not an agent magpie sets up, but sessions it reads
// (sessions.wslAgents), so a distro that has only them is kept as one
// agents are found in.
var wslAntigravityDirs = []string{".gemini/antigravity", ".gemini/antigravity-insiders"}

// copilotWSLDirs are the Copilot CLI's folders, as magpie opens them (where
// a link leads, #4502), in the running distros it was found in, for
// provider to read its sign-in in; none off Windows. A stopped distro is
// left out: reading it would start it. It is asked on a request's path
// (provider's accounts), so it waits for WSL at most wslRunningWait.
func copilotWSLDirs() []string {
	if !wslLooks() {
		return nil
	}
	var out []string
	for _, h := range wslHomesOf(wslDistrosWithin(wslRunningWait)) {
		if h.Running && wslHasCopilot(h.Distro) {
			out = append(out, h.Open(filepath.Join(h.Home, wslCopilotDir)))
		}
	}
	return out
}

func wslHasCopilot(name string) bool {
	wsl.Lock()
	defer wsl.Unlock()
	d := wsl.seen[name]
	return d != nil && d.Has["dir:"+wslCopilotDir]
}

// Only running distros are probed — asking one anything starts it — once
// each in a process, and again only after a probe that failed. Those an
// agent of wslKinds was found in are kept in wsl.json beside magpie's settings (not the
// stash, which profiles and backups carry), with their fields as last
// read, so a stopped one is listed without being started.
var wsl struct {
	sync.Mutex
	at      time.Time
	names   []string        // every distro installed
	running map[string]bool // those running
	runAt   time.Time       // when running was listed
	runOK   bool            // running is wsl.exe's answer, not a failure
	listed  bool            // names is a real answer, and may forget distros
	seen    map[string]*distro
	probed  map[string]bool
	failed  map[string]time.Time
	dirty   bool
}

const (
	wslListAge  = time.Minute
	wslRetryAge = 10 * time.Minute
	// wslRunningAge is how long which distros run is taken as wsl.exe
	// said: one the user stops (wsl --shutdown or --terminate, to repair
	// WSL) is seen stopped within it, before anything opens its files,
	// which would start it again (TJHHHH on Discord)
	wslRunningAge = 3 * time.Second
	// wslRunningFailedAge is how long wsl.exe failing to say is kept: each
	// ask that times out takes 10s and leaves a wsl.exe behind (#2341)
	wslRunningFailedAge = 30 * time.Second
)

// wslOn is whether there is WSL to look in: on Windows, or in tests.
var wslOn = runtime.GOOS == "windows"

// wslLooks is whether magpie looks in WSL on its own: there is WSL, and
// Settings' Detect agents in WSL is on (#1264).
func wslLooks() bool { return wslOn && !settings.Shared().NoWSLAgents }

// wslRun runs wsl.exe; a var for tests.
// wslReachScript asks, inside a distro, whether anything answers at $1
// (http://host:port) on host $2, port $3: "ok" when it does, "no" when the
// connection is refused or times out, "?" when the distro has nothing to
// ask with.
const wslReachScript = `u="$1"; h="$2"; p="$3"
if command -v curl >/dev/null 2>&1; then
  curl -s -o /dev/null -m 3 "$u/v1/models"; c=$?
  case $c in 0) echo ok;; 7|28) echo no;; *) echo '?';; esac; exit 0
fi
if command -v wget >/dev/null 2>&1; then
  wget -q -O /dev/null -T 3 -t 1 "$u/v1/models"; c=$?
  case $c in 0|8) echo ok;; 4) echo no;; *) echo '?';; esac; exit 0
fi
if command -v bash >/dev/null 2>&1 && command -v timeout >/dev/null 2>&1; then
  if timeout 3 bash -c 'exec 3<>/dev/tcp/'"$h"'/'"$p" 2>/dev/null; then echo ok; else echo no; fi; exit 0
fi
echo '?'`

// wslReach is whether base answers from inside the running distro name,
// and whether that could be told.
func wslReach(name, base string) (ok, known bool) {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" {
		return false, false
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"https": "443"}[u.Scheme]
		if port == "" {
			port = "80"
		}
	}
	out, err := wslRun(10*time.Second, "-d", name, "-e", "sh", "-c", wslReachScript, "sh", strings.TrimSuffix(base, "/"), u.Hostname(), port)
	if err != nil {
		return false, false
	}
	switch strings.TrimSpace(string(out)) {
	case "ok":
		return true, true
	case "no":
		return false, true
	}
	return false, false
}

var wslRun = func(timeout time.Duration, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := proc.CommandContext(ctx, "wsl.exe", args...)
	// wsl.exe speaks UTF-16 unless told otherwise; either is read
	cmd.Env = append(os.Environ(), "WSL_UTF8=1")
	out, err := cmd.Output()
	// one that says WSL must be updated isn't run again for hours
	proc.WSLSaid(out, err)
	return out, err
}

// wslRunTo is wslRun, with what wsl.exe prints told to w as it comes.
func wslRunTo(timeout time.Duration, w io.Writer, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := proc.CommandContext(ctx, "wsl.exe", args...)
	cmd.Env = append(os.Environ(), "WSL_UTF8=1")
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = io.MultiWriter(&out, w), &errOut
	err := cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		ee.Stderr = errOut.Bytes() // as cmd.Output() keeps it
	}
	proc.WSLSaid(out.Bytes(), err)
	return out.Bytes(), err
}

// wslRootWait is how long wslRoot waits for Windows to open a distro's
// /: a stat of WSL's file share can't be cancelled, and hangs while WSL
// does. A var for tests.
var wslRootWait = 5 * time.Second

// wslStat is os.Stat, for wslRoot; a var for tests.
var wslStat = os.Stat

// wslRoot is where magpie opens a running distro's / from, "" when
// Windows didn't open it within wslRootWait (the probe failed, and is
// tried again in wslRetryAge); a var for tests.
var wslRoot = func(name string) string {
	ok, stat := make(chan bool, 1), wslStat
	go func() {
		_, err := stat(`\\wsl.localhost\` + name + `\`)
		ok <- err == nil
	}()
	t := time.NewTimer(wslRootWait)
	defer t.Stop()
	select {
	case found := <-ok:
		if found {
			return `\\wsl.localhost\` + name
		}
		return `\\wsl$\` + name // before Windows 11 / WSL 0.50
	case <-t.C:
		return ""
	}
}

// wslHungPath, while recent, says a wsl.exe listing timed out: each
// command a hung WSL held for its 10s timeout (20s with the running list),
// `magpie providers` for Copilot's sign-in in a distro, `magpie version`
// for start-up's moves.
func wslHungPath() string { return filepath.Join(filepath.Dir(provider.Path()), "wsl-hung") }

// wslHungAfter: a failure this slow is a hang, not no WSL; a var for tests.
var wslHungAfter = 5 * time.Second

const wslHungAge = 10 * time.Minute // how long another process takes it as hung

func wslHungLately() bool {
	fi, err := os.Stat(wslHungPath())
	return err == nil && time.Since(fi.ModTime()) < wslHungAge
}

func wslHung(hung bool) {
	if hung {
		_ = os.WriteFile(wslHungPath(), []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o600)
	} else {
		_ = os.Remove(wslHungPath())
	}
}

func wslStatePath() string { return filepath.Join(filepath.Dir(provider.Path()), "wsl.json") }

// wslRefreshMu is held by the one refresh of what magpie knows of WSL
// (wslRefresh) at a time. wsl.exe and the distros' files are asked while
// it is held, never under wsl's own lock: that is taken only to read and
// write what they said. A probe, a listing or an open of a distro's /
// that hangs held wsl's lock before, so the GUI listing agents, a
// request's stand-in and Copilot's sign-in all waited on a hung wsl.exe,
// and the gateway sent 504s after 30s (vsoullai on X, #6167).
var wslRefreshMu sync.Mutex

// wslRefresh lists the distros again when the list is older than
// wslListAge, asks which run, and probes the running ones not probed yet.
func wslRefresh() {
	wslRefreshMu.Lock()
	defer wslRefreshMu.Unlock()
	wsl.Lock()
	wslLoadLocked()
	list := time.Since(wsl.at) > wslListAge
	// another magpie waited out a hung wsl.exe moments ago: a command
	// doesn't wait 10s more (this one lists again in a minute)
	skip := list && wsl.at.IsZero() && wslHungLately()
	wsl.Unlock()
	if list {
		var names []string
		var listed bool
		if !skip {
			start := time.Now()
			names, listed = wslList("-l", "-q")
			wslHung(!listed && time.Since(start) >= wslHungAfter)
		}
		wsl.Lock()
		wsl.names, wsl.listed, wsl.at = names, listed, time.Now()
		if !listed || len(names) == 0 {
			// none to run: a wsl.exe that couldn't list them isn't asked
			// again which run
			wsl.running, wsl.runOK, wsl.runAt = map[string]bool{}, listed, time.Now()
		}
		wsl.Unlock()
	}
	wslRunningWithin(-1)
	wsl.Lock()
	var probe []string
	for _, n := range wsl.names {
		// a distro that stopped is probed again once it runs: WSL may have
		// been restarted meanwhile in another networking mode
		if !wsl.running[n] {
			delete(wsl.probed, n)
		}
		if wsl.running[n] && !wsl.probed[n] {
			if t, ok := wsl.failed[n]; !ok || time.Since(t) > wslRetryAge {
				probe = append(probe, n)
			}
		}
	}
	wsl.Unlock()
	for _, n := range probe {
		d := wslProbe(n)
		wsl.Lock()
		if d == nil {
			wsl.failed[n] = time.Now()
		} else {
			wsl.probed[n] = true
			if wslKept(*d) {
				if old := wsl.seen[n]; old != nil {
					d.Values = old.Values
					d.Was = wslWas(old.Was, old.Gateway, d.Gateway)
				}
				wsl.seen[n] = d
			} else {
				delete(wsl.seen, n)
			}
			wsl.dirty = true
		}
		wsl.Unlock()
	}
	wsl.Lock()
	defer wsl.Unlock()
	// an unregistered distro is forgotten
	if wsl.listed {
		installed := map[string]bool{}
		for _, n := range wsl.names {
			installed[n] = true
		}
		for n := range wsl.seen {
			if !installed[n] {
				delete(wsl.seen, n)
				wsl.dirty = true
			}
		}
	}
	wslSaveLocked()
}

// wslLoadLocked reads wsl.json the first time it is wanted.
func wslLoadLocked() {
	if wsl.seen != nil {
		return
	}
	wsl.seen, wsl.probed, wsl.failed = map[string]*distro{}, map[string]bool{}, map[string]time.Time{}
	if b, err := os.ReadFile(wslStatePath()); err == nil {
		json.Unmarshal(b, &wsl.seen)
	}
	wslForgetOldBins()
}

// wslDistros are the distros agents were found in, after a refresh
// (wslRefresh), which this waits for: for the GUI and what runs in the
// background. A request's path takes wslDistrosWithin.
func wslDistros() []distro {
	wslRefresh()
	return wslKnown()
}

// wslBg is the refresh wslDistrosWithin started, while it runs.
var wslBg struct {
	sync.Mutex
	done chan struct{}
}

// wslDistrosWithin is wslDistros waiting at most wait for the refresh,
// one at a time in the background: what is known then is answered, and
// a distro whose running wsl.exe hasn't said in time is taken as stopped.
func wslDistrosWithin(wait time.Duration) []distro {
	wslBg.Lock()
	if wslBg.done == nil {
		done := make(chan struct{})
		wslBg.done = done
		go func() {
			wslRefresh()
			wslBg.Lock()
			wslBg.done = nil
			wslBg.Unlock()
			close(done)
		}()
	}
	done := wslBg.done
	wslBg.Unlock()
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
	}
	return wslKnown()
}

// wslKnown are the distros as last refreshed, each with whether it runs:
// none does while wsl.exe is being asked and its last answer is older
// than wslRunningAge.
func wslKnown() []distro {
	asking := wslRunAsking()
	cfg := wslConfig()
	wsl.Lock()
	wslLoadLocked()
	known := !asking || wslRunFreshLocked()
	var out []distro
	for _, n := range wsl.names {
		d := wsl.seen[n]
		if d == nil {
			continue
		}
		c := *d
		c.Running = known && wsl.running[n]
		c.up = func() bool { return wslUp(n) }
		out = append(out, c)
	}
	wsl.Unlock()
	for i := range out {
		out[i].mirror(cfg)
	}
	return out
}

// wslWas is the addresses a distro reached Windows at before, with the
// last one (was) added when it reaches Windows elsewhere now: the newest
// few, now's left out.
func wslWas(before []string, was, now string) []string {
	out := slices.DeleteFunc(slices.Clone(before), func(h string) bool { return h == was || h == now })
	if was != "" && was != now {
		out = append(out, was)
	}
	if len(out) > 4 {
		out = out[len(out)-4:]
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// wslForgetOldBins drops the commands a probe before wslProbeVersion
// found: it took a Windows command on the PATH WSL inherits (Windows npm's
// pi under /mnt/c, #406) for one in the distro. A distro then found by
// nothing else is forgotten, until a probe of it while it runs says again.
func wslForgetOldBins() {
	for n, d := range wsl.seen {
		if d == nil || d.Probe >= wslProbeVersion {
			continue
		}
		for k := range d.Has {
			if strings.HasPrefix(k, "bin:") {
				delete(d.Has, k)
				wsl.dirty = true
			}
		}
		if !wslKept(*d) {
			delete(wsl.seen, n)
			wsl.dirty = true
		}
	}
}

// wslRunAsk is the wsl.exe -l --running in flight, and when it started.
// It is asked outside wsl's lock, once at a time however many wait on it.
var wslRunAsk struct {
	sync.Mutex
	done  chan struct{}
	start time.Time
}

// wslRunningWait is how long what reads a distro's files waits for
// wsl.exe to say which run, from when it was asked: one that hangs is
// taken as running none, and a stand-in, a request's or Copilot's
// sign-in, goes without the distro's files rather than waiting out its
// 10s (vsoullai on X, #6167). A var for tests.
var wslRunningWait = 2 * time.Second

// wslRunFreshLocked is whether which distros run is as wsl.exe said at
// most wslRunningAge ago (wslRunningFailedAge when it couldn't say).
func wslRunFreshLocked() bool {
	age := wslRunningAge
	if !wsl.runOK {
		age = wslRunningFailedAge
	}
	return !wsl.runAt.IsZero() && time.Since(wsl.runAt) <= age
}

// wslRunAsking is whether wsl.exe is being asked which distros run.
func wslRunAsking() bool {
	wslRunAsk.Lock()
	defer wslRunAsk.Unlock()
	return wslRunAsk.done != nil
}

// wslRunningWithin lists the running distros again (wsl.exe -l
// --running, which starts none) when the last list is older than
// wslRunningAge, and waits for the answer at most wait from when it was
// asked (a negative wait: until wsl.exe answers or times out). false:
// wsl.exe hasn't said in time, and none is to be taken to run. When
// wsl.exe can't say, none is taken to run either: a distro is never
// opened on a guess. Never called under wsl's lock.
func wslRunningWithin(wait time.Duration) bool {
	wsl.Lock()
	fresh := wslRunFreshLocked()
	wsl.Unlock()
	if fresh {
		return true
	}
	wslRunAsk.Lock()
	if wslRunAsk.done == nil {
		done := make(chan struct{})
		wslRunAsk.done, wslRunAsk.start = done, time.Now()
		go func() {
			run, ok := wslList("-l", "--running", "-q")
			wsl.Lock()
			wsl.runOK = ok
			wsl.running = map[string]bool{}
			for _, n := range run {
				wsl.running[n] = true
			}
			wsl.runAt = time.Now()
			wsl.Unlock()
			wslRunAsk.Lock()
			wslRunAsk.done = nil
			wslRunAsk.Unlock()
			close(done)
		}()
	}
	done, start := wslRunAsk.done, wslRunAsk.start
	wslRunAsk.Unlock()
	if wait < 0 {
		<-done
		return true
	}
	t := time.NewTimer(time.Until(start.Add(wait)))
	defer t.Stop()
	select {
	case <-done:
		return true
	case <-t.C:
		return false
	}
}

// wslUp is whether distro runs, as wsl.exe said at most wslRunningAge ago:
// what reads a distro's files in the background (a field shown, the
// catalog synced, requests counted, sessions listed) asks it first, so a
// distro stopped since its agent was made isn't started again.
func wslUp(distro string) bool {
	if !wslRunningWithin(wslRunningWait) {
		return false
	}
	wsl.Lock()
	defer wsl.Unlock()
	return wsl.running[distro]
}

// WSLRunning is whether the WSL distro runs now (wslUp); false off
// Windows. What another package does in a distro on its own, rather than
// at the user's asking, asks it first.
func WSLRunning(distro string) bool { return wslLooks() && wslUp(distro) }

// WSLRunsAsked is WSLRunning for what the user just asked of a distro (an
// install, a switch): it waits for wsl.exe's answer however long a busy
// Windows takes, up to wsl.exe's own timeout, rather than
// wslRunningWait's, so a running distro isn't called stopped to the
// user's face. Never on a request's path (#6167). It starts no distro.
func WSLRunsAsked(distro string) bool {
	if !wslLooks() {
		return false
	}
	wslRunningWithin(-1)
	wsl.Lock()
	defer wsl.Unlock()
	return wsl.running[distro]
}

// wslSave writes wsl.json if anything in it changed.
func wslSave() {
	wsl.Lock()
	defer wsl.Unlock()
	wslSaveLocked()
}

// wslSaveLocked writes wsl.seen when it changed. wsl.json holds every
// distro's last probe, and wslDistros reads a file that doesn't parse as
// no distro: such a file is copied aside first, and one that can't be
// copied isn't written over (#2263).
func wslSaveLocked() {
	if !wsl.dirty {
		return
	}
	if err := lastgood.KeepUnparsed(wslStatePath(), lastgood.Into[map[string]*distro]); err != nil {
		log.Printf("wsl.json wasn't written over: %v", err)
		return
	}
	if b, err := json.MarshalIndent(wsl.seen, "", "  "); err == nil && edit.WriteAtomic(wslStatePath(), b) == nil {
		wsl.dirty = false
	}
}

// wslRemember keeps what a distro's field reads, for while it is stopped.
func wslRemember(name, key, v string) {
	wsl.Lock()
	defer wsl.Unlock()
	d := wsl.seen[name]
	if d == nil || d.Values[key] == v {
		return
	}
	if d.Values == nil {
		d.Values = map[string]string{}
	}
	d.Values[key] = v
	wsl.dirty = true
}

// WSLKeep has magpie remember v under key for the WSL distro name, in
// wsl.json beside what its probe found, for while the distro is stopped:
// what another package learnt of the distro's files while it ran (the
// library's places for each agent there), which it can't read again then
// without starting it (#3896). Nothing is kept for a distro never found.
func WSLKeep(name, key, v string) {
	wslRemember(name, key, v)
	wslSave()
}

// WSLKept is what WSLKeep last kept under key for the distro; "" for
// nothing.
func WSLKept(name, key string) string { return wslLastSeen(name, key) }

func wslLastSeen(name, key string) string {
	wsl.Lock()
	defer wsl.Unlock()
	if d := wsl.seen[name]; d != nil {
		return d.Values[key]
	}
	return ""
}

// wslPiOffPath is the distro's pi when its probe found it in Pi's own bin
// folder, where it looks last (wslFinder): a terminal there has that on its
// PATH only when Pi's install script was let add it. "" for any other, and
// for a distro never probed; none is asked.
func wslPiOffPath(name string) string {
	wsl.Lock()
	defer wsl.Unlock()
	if d := wsl.seen[name]; d != nil && strings.HasSuffix(d.Paths["pi"], "/.pi/agent/bin/pi") {
		return d.Paths["pi"]
	}
	return ""
}

// wslReady are the distros running now that the probe found kind in, each
// with its mirrored networking settled, ready for a read of its files.
// Only magpie's memory of them and which run (wslRunningWithin) are
// asked — nothing is probed, and a stopped distro is never opened.
// Detection off (wslLooks) reads none: a request's stand-in asks wsl.exe
// nothing, which on a machine without WSL would answer with a console
// window asking to install it (#4872).
func wslReady(kind string) []distro {
	if !wslLooks() {
		return nil
	}
	if !wslRunningWithin(wslRunningWait) {
		return nil
	}
	wsl.Lock()
	var ds []distro
	for _, n := range wsl.names {
		if d := wsl.seen[n]; d != nil && wsl.running[n] && wslKindOf(kind).found(*d) {
			ds = append(ds, *d)
		}
	}
	wsl.Unlock()
	cfg := wslConfig()
	for i := range ds {
		ds[i].mirror(cfg)
	}
	return ds
}

// wslClaudeStandIn is StandIn for a Claude Code in a WSL distro routed
// through magpie: the first, of the distros running now, whose
// settings.json has a stand-in.
func wslClaudeStandIn(model string) string {
	for _, d := range wslReady("claude") {
		path := filepath.Join(d.local(d.Home), ".claude", "settings.json")
		if m := claudeStandInAt(d.place("claude@wsl:"+d.Name), path, model); m != "" {
			return m
		}
	}
	return ""
}

// wslClaudeClassifier is ClassifierStandIn for a Claude Code in a running
// distro, known by the same User-Agent. Detection off reads none (#4872).
func wslClaudeClassifier(model string) string {
	return wslClaudeFirst(func(at place) string { return claudeClassifierIn(at, model) })
}

// wslClaudeFirst is the first answer of read for the Claude Code of a
// running distro, its files mirrored first; "" with detection off (#4872)
// or none running.
func wslClaudeFirst(read func(place) string) string {
	if !wslLooks() {
		return ""
	}
	if !wslRunningWithin(wslRunningWait) {
		return ""
	}
	wsl.Lock()
	var ds []distro
	for _, n := range wsl.names {
		if d := wsl.seen[n]; d != nil && wsl.running[n] && wslKindOf("claude").found(*d) {
			ds = append(ds, *d)
		}
	}
	wsl.Unlock()
	cfg := wslConfig()
	for _, d := range ds {
		d.mirror(cfg)
		if m := read(d.place("claude@wsl:" + d.Name)); m != "" {
			return m
		}
	}
	return ""
}

// wslCodexStandIn is StandIn for a Codex in a WSL distro routed through
// magpie: the first, of the distros running now, whose config.toml has
// magpie as its provider, as this machine's codexStandIn reads it.
func wslCodexStandIn() string {
	for _, d := range wslReady("codex") {
		path := filepath.Join(d.place("codex@wsl:"+d.Name).codexHome(), "config.toml")
		if m := codexStandIn(path); m != "" {
			return m
		}
	}
	return ""
}

// wslList is the names wsl.exe lists with args; ok is false when it
// couldn't say (no WSL, or none installed). With no distro registered at
// all wsl.exe isn't run (proc.ErrNoWSLDistro), and that is an answer:
// none. One refused while WSL asks to be updated is not, so nothing
// remembered of a distro is forgotten for it.
func wslList(args ...string) (names []string, ok bool) {
	b, err := wslRun(10*time.Second, args...)
	if errors.Is(err, proc.ErrNoWSLDistro) {
		return nil, true
	}
	if err != nil {
		return nil, false
	}
	return parseDistros(b), true
}

// wslProbeVersion is that of wslProbeScript(): 2 says where each command is,
// so one from Windows' drives isn't taken for the distro's own.
// (wslinfo's networking mode came without a new version: a probe that
// didn't ask leaves Net "", read as .wslconfig says, as before.)
const wslProbeVersion = 2

// wslFinder is what looks for a command in a distro, in sh: wslcmd <name>
// prints where it is, on PATH or in the folders of wslbin (wslProbeScript
// says which, and why).
const wslFinder = `nv="${NVM_DIR:-$HOME/.nvm}"; nd=; [ -s "$nv/nvm.sh" ] && command -v bash >/dev/null 2>&1 && nd=$(NVM_DIR="$nv" timeout 10 bash -c '. "$NVM_DIR/nvm.sh" --no-use >/dev/null 2>&1; nvm_version default 2>/dev/null' </dev/null 2>/dev/null); ` +
	// Windows' drives, as /proc/mounts has them (C:\ written C:\134)
	`wm=$(awk '$1 ~ /^[A-Za-z]:/ {print $2}' /proc/mounts 2>/dev/null); ` +
	`wslwin() { case "$1" in /mnt/[A-Za-z]/*) return 0;; esac; for m in $wm; do case "$1/" in "$m"/*) return 0;; esac; done; return 1; }; ` +
	`inpath() { o=$IFS; IFS=:; r=; for d in $2; do case "$d" in /*) wslwin "$d" || { [ -f "$d/$1" ] && [ -x "$d/$1" ] && { r="$d/$1"; break; }; };; esac; done; IFS=$o; [ -n "$r" ] && echo "$r"; }; ` +
	`np=$(sed -n 's/^[[:space:]]*prefix[[:space:]]*=[[:space:]]*//p' "$HOME/.npmrc" 2>/dev/null | head -n1 | tr -d "\"'\r"); case "$np" in "~/"*) np="$HOME/${np#??}";; /*) ;; *) np=;; esac; ` +
	`fr=; for r in "$FNM_DIR" "${XDG_DATA_HOME:-$HOME/.local/share}/fnm" "$HOME/.fnm"; do case "$r" in /*) [ -d "$r/node-versions" ] && { fr=$r; break; };; esac; done; ` +
	`vs() { ls "$1" 2>/dev/null | sed 's/^v*\(.*\)$/\1 &/' | sort -t. -k1,1nr -k2,2nr -k3,3nr | cut -d' ' -f2; }; ` +
	`wslbin() { for d in "$HOME/.bun/bin" "$HOME/.local/bin" "$HOME/.npm-global/bin" "$HOME/.volta/bin" "$HOME/.local/share/pnpm"; do [ -x "$d/$1" ] && { echo "$d/$1"; return 0; }; done; ` +
	`for v in $nd $(ls "$nv/versions/node" 2>/dev/null | sort -t. -k1.2,1nr -k2,2nr -k3,3nr); do d="$nv/versions/node/$v/bin"; [ -x "$d/$1" ] && { echo "$d/$1"; return 0; }; done; ` +
	`if [ -n "$fr" ]; then for d in "$fr/aliases/default/bin" $(vs "$fr/node-versions" | sed "s|.*|$fr/node-versions/&/installation/bin|"); do [ -x "$d/$1" ] && { echo "$d/$1"; return 0; }; done; fi; ` +
	`for d in $(vs "$HOME/.local/share/mise/installs/node" | sed "s|.*|$HOME/.local/share/mise/installs/node/&/bin|"); do [ -x "$d/$1" ] && { echo "$d/$1"; return 0; }; done; ` +
	`for d in "$HOME/.local/share/mise/shims" "$HOME/.asdf/shims" "$HOME/.npm/bin" ${np:+"$np/bin"} "$HOME/.cargo/bin" "$HOME/.deno/bin" /home/linuxbrew/.linuxbrew/bin "$HOME/.linuxbrew/bin" "${XDG_DATA_HOME:-$HOME/.local/share}/tern/omp/bin" "$HOME/.opencode/bin" "$HOME/.mimocode/bin" "$HOME/.kimi-code/bin"; do [ -x "$d/$1" ] && { echo "$d/$1"; return 0; }; done; ` +
	// Pi's own bin folder also holds the fd and rg it keeps for itself
	`if [ "$1" = pi ]; then d=${PI_CODING_AGENT_DIR:-$HOME/.pi/agent}; case "$d" in "~") d=$HOME;; "~/"*) d="$HOME/${d#??}";; esac; ` +
	`case "$d" in /*) [ -x "$d/bin/pi" ] && ! wslwin "$(readlink -f "$d/bin/pi" 2>/dev/null)" && { echo "$d/bin/pi"; return 0; };; esac; fi; return 1; }; ` +
	`wslcmd() { p=$(command -v "$1" 2>/dev/null) && case "$p" in /*) wslwin "$p" || { echo "$p"; return 0; };; esac; inpath "$1" "$PATH" || wslbin "$1"; }; `

// wslPiManaged is proc.PiManagedVersion in sh: pimv <pi> prints the version
// of the Pi that Pi's install script put there, read from what the script
// wrote down, and fails for any other pi.
const wslPiManaged = `pimv() { l=$(readlink -f "$1" 2>/dev/null) || l=$1; case "$l" in */bin/pi) ;; *) return 1;; esac; g=${l%/bin/pi}/install; ` +
	`grep -q '"kind":[[:space:]]*"pi-managed-install"' "$g/managed-install.json" 2>/dev/null || return 1; ` +
	`m=; IFS= read -r m 2>/dev/null <"$g/current-version"; case "$m" in ""|.|..|*[!0-9A-Za-z._+-]*) return 1;; esac; ` +
	`[ -x "$g/releases/$m/node_modules/.bin/pi" ] || return 1; echo "$m"; }; `

// wslProbeScript() prints the distro's home, what of each of wslKinds it
// has (each command with where it is), where Windows' drives are mounted,
// its default route (the Windows host under NAT), and WSL's networking
// mode as wslinfo (WSL 2.0 on) says it; and the version of each that asks
// for it (omp, whose models.yml takes max only from 16.4.0).
//
// A command is also looked for in the folders its installers put it in
// (wslbin): sh -l reads ~/.profile but not ~/.bashrc, where bun's and
// nvm's installers add theirs to PATH (whqtian on Discord: a WSL omp from
// bun was never asked its version, so its models still offered xhigh).
// It is asked with its own folder on PATH, where bun's script finds bun.
//
// Of nvm's Nodes, the one a terminal there gets is looked in first: the
// version nvm's default alias resolves to, asked of nvm itself
// (nvm_version default, nvm.sh read by bash with --no-use), then the rest
// highest first. The glob this replaced took them in name order, so a
// command under v18 was found before the default v22's, and v9's after
// both (as proc.UserPath did on a Mac or Linux, 9f407cafa).
//
// The folders are those of proc.UserBinDirs: fnm's default and then its
// versions, mise's installs, ~/.npmrc's prefix, Homebrew's and the omp
// Tern installs (TomXPRIME on #11351) among them, then those that
// OpenCode's, MiMo Code's and Kimi Code's install scripts put their own
// command in (proc's ownBins), on PATH from ~/.bashrc too
// (千里不再 on Discord: a WSL Pi from fnm, not run yet so with no ~/.pi,
// wasn't found). The shell isn't asked interactively for the PATH ~/.bashrc
// builds: under timeout(1) an interactive bash stops itself on the
// terminal (state T) and outlived its timeout on WSL (Ubuntu 24.04).
//
// A command on Windows' drives isn't the distro's (parseProbe), so one
// there is looked past (wslwin): WSL puts Windows' PATH on the distro's,
// and a Pi npm installed on Windows hid the distro's own from wslbin.
//
// The pi of Pi's own install script is looked for in Pi's bin folder last
// (proc's piBin; huoxin on X): with none of the home's bin folders on PATH,
// as in a new Ubuntu, it is there alone. Its version is what the script
// wrote down (wslPiManaged): asked with --version, a Pi on a Node of nvm's
// says only that there is no node.
var wslProbeScript = sync.OnceValue(func() string {
	s := wslFinder + wslPiManaged + `echo "home:$HOME"; `
	for _, k := range wslKinds {
		if k.dir != "" {
			s += `[ -d "$HOME/` + k.dir + `" ] && echo dir:` + k.dir + `; `
		}
		if k.bin != "" {
			look := `wslcmd ` + k.bin
			if k.installed != "" {
				look = `{ [ -f "$HOME/` + k.installed + `" ] && [ -x "$HOME/` + k.installed + `" ] && echo "$HOME/` + k.installed + `"; } || ` + look
			}
			s += `p=$(` + look + `) && echo "bin:` + k.bin + ` $p"`
			if k.version {
				// not one on Windows' drives (WSL's /mnt/c), which isn't the distro's
				ver := `PATH="${p%/*}:$PATH" timeout 10 "$p" --version </dev/null 2>&1 | head -n1`
				if k.id == "pi" {
					ver = `pimv "$p" || ` + ver
				}
				s += ` && case "$p" in /mnt/*) ;; *) echo "ver:` + k.id + ` $(` + ver + `)";; esac`
			}
			s += `; `
		}
		if k.file != "" {
			s += `for f in "$HOME"/` + k.file + `; do [ -f "$f" ] && [ -x "$f" ] && { echo "file:` + k.file + `"; break; }; done; `
		}
	}
	s += `[ -d "$HOME/` + wslCopilotDir + `" ] && echo dir:` + wslCopilotDir + `; `
	s += `[ -d "$HOME/` + almaWSLDataDir + `" ] && echo dir:` + almaWSLDataDir + `; `
	for _, dir := range wslAntigravityDirs {
		s += `[ -d "$HOME/` + dir + `" ] && echo dir:` + dir + `; `
	}
	// where each agent folder that leads elsewhere leads (distro.open):
	// "link:.codex /mnt/c/Users/me/.codex", or "link:.codex" alone where
	// readlink -f couldn't say
	// (a $HOME that is itself through a link is left as it is)
	s += `h=$(readlink -f -- "$HOME" 2>/dev/null); for r in ` + strings.Join(wslLinkPaths(), " ") + `; do p="$HOME/$r"; { [ -e "$p" ] || [ -L "$p" ]; } || continue; ` +
		`if t=$(readlink -f -- "$p" 2>/dev/null) && [ -n "$t" ]; then [ "$t" = "$p" ] || [ "$t" = "$h/$r" ] || echo "link:$r $t"; else echo "link:$r"; fi; done; `
	// a drive's source in /proc/mounts is C:\ (written C:\134), under any
	// automount root: its mount point, and the drive
	s += `awk '$1 ~ /^[A-Za-z]:/ {print "win:" $2 " " toupper(substr($1,1,1)) ":"}' /proc/mounts 2>/dev/null; `
	// named omp profiles: the probe runs only in a distro that is running,
	// so this never starts a stopped one to find them
	s += `for d in "$HOME"/.omp/profiles/*; do [ -d "$d" ] && echo "profile:omp:$(basename "$d")"; done; `
	return s + `ip route show default 2>/dev/null | head -n1 | sed 's/^/route:/'; ` +
		`grep -m1 '^nameserver' /etc/resolv.conf 2>/dev/null | sed 's/^/ns:/'; ` +
		`command -v wslinfo >/dev/null 2>&1 && echo "net:$(wslinfo --networking-mode 2>/dev/null)"; true`
})

// wslLinkPaths are the paths under a distro's $HOME the probe asks where
// they lead (distro.Links): each agent's folder and its skills, and the
// folders and files the agents keep beside theirs.
func wslLinkPaths() []string {
	out := []string{".config", ".local", ".local/share", ".agents", ".agents/skills", ".gemini", ".gemini/config", ".gemini/skills", ".kimi", ".reasonix", ".claude.json", ".slock", ".kimi-code/sessions", wslCopilotDir, almaWSLDataDir}
	for _, k := range wslKinds {
		if k.dir != "" {
			out = append(out, k.dir, k.dir+"/skills")
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func wslProbe(name string) *distro {
	b, err := wslRun(30*time.Second, "-d", name, "-e", "sh", "-lc", wslProbeScript())
	if err != nil {
		return nil
	}
	d := parseProbe(name, string(b))
	if d == nil {
		return nil
	}
	if wslKept(*d) {
		if d.Root = wslRoot(name); d.Root == "" {
			return nil
		}
	}
	return d
}

// parseProbe reads wslProbeScript()'s output. A command on one of Windows'
// drives — WSL puts Windows' PATH on its own, so Windows npm's pi is
// /mnt/c/Users/me/AppData/Roaming/npm/pi there — is Windows', not the
// distro's.
func parseProbe(name, out string) *distro {
	d := &distro{Name: name, Has: map[string]bool{}, Probe: wslProbeVersion}
	var ns string
	bins := map[string]string{}
	var win []string
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		switch k, v, _ := strings.Cut(l, ":"); k {
		case "home":
			d.Home = strings.TrimRight(v, "/")
		case "dir", "file":
			d.Has[l] = true
		case "ver":
			id, said, _ := strings.Cut(v, " ")
			if ver := parseVersion(said); ver != "" {
				if d.Versions == nil {
					d.Versions = map[string]string{}
				}
				d.Versions[id] = ver
			}
		case "bin":
			bin, path, _ := strings.Cut(v, " ")
			bins[bin] = strings.TrimSpace(path)
		case "win":
			// win:/mnt/c C: (a probe before it said only /mnt/c)
			f := strings.Fields(v)
			if len(f) == 0 {
				continue
			}
			if m := strings.TrimRight(f[0], "/"); strings.HasPrefix(m, "/") {
				win = append(win, m+"/")
				if len(f) > 1 && len(f[1]) == 2 && f[1][1] == ':' && isLetter(f[1][0]) {
					if d.Drives == nil {
						d.Drives = map[string]string{}
					}
					d.Drives[m] = strings.ToUpper(f[1])
				}
			}
		case "link":
			// link:.codex /mnt/c/Users/me/.codex; link:.codex alone where
			// it couldn't be resolved
			rel, to, _ := strings.Cut(v, " ")
			if !slices.Contains(wslLinkPaths(), rel) {
				continue
			}
			if to = strings.TrimSpace(to); !strings.HasPrefix(to, "/") {
				to = ""
			}
			if d.Links == nil {
				d.Links = map[string]string{}
			}
			d.Links[rel] = strings.TrimRight(to, "/")
		case "route":
			// default via 172.20.0.1 dev eth0 …
			if f := strings.Fields(v); len(f) >= 3 && f[1] == "via" && net.ParseIP(f[2]) != nil {
				d.Gateway = f[2]
			}
		case "ns":
			if f := strings.Fields(v); len(f) >= 2 && wslNameserverHost(f[1]) {
				ns = f[1]
			}
		case "net":
			// one word; anything else (an old wslinfo's usage) says nothing
			if m := strings.ToLower(strings.TrimSpace(v)); m != "" && !strings.ContainsAny(m, " \t") {
				d.Net = m
			}
		case "profile":
			// profile:omp:<name>: a named omp profile the distro has
			kind, name, _ := strings.Cut(v, ":")
			if kind != "omp" || !ompProfileOK(name) {
				continue
			}
			if !slices.Contains(d.OmpProfiles, name) {
				d.OmpProfiles = append(d.OmpProfiles, name)
			}
		}
	}
	if !strings.HasPrefix(d.Home, "/") {
		return nil
	}
	for bin, path := range bins {
		if !onWindowsDrive(path, win) {
			d.Has["bin:"+bin] = true
			if strings.HasPrefix(path, "/") {
				if d.Paths == nil {
					d.Paths = map[string]string{}
				}
				d.Paths[bin] = path
			}
		}
	}
	if d.Gateway == "" {
		d.Gateway = ns
	}
	// the default route of a distro whose 127.0.0.1 is Windows' is
	// Windows' own next hop (consomme: 198.18.0.2 under a TUN proxy,
	// #1230), not Windows: an agent left on it is moved to 127.0.0.1
	// (wslMovedFrom). A bridged distro's is the LAN's router: Windows is
	// at its address on the bridge's adapter (wslrun.HostAt), and an agent
	// an older magpie pointed at the router is written over on the next
	// sync, the router being among the addresses it was seen at (Was)
	d.Gateway = wslrun.HostAt(d.Net, d.Gateway, gateway.WSLNets())
	return d
}

// wslNameserverHost says ns, a distro's first nameserver, may be Windows,
// for a distro with no default route: under NAT without DNS tunneling WSL
// writes Windows' address on vEthernet (WSL) there. Never WSL's DNS
// tunneling address, 10.255.255.254, which is the distro's own (on its
// lo) and hands names to Windows' resolver: CyberCaius on Discord had it
// under NAT. Nor a loopback one (systemd-resolved's 127.0.0.53), an
// unspecified one, or a fake-ip DNS's (198.18.0.0/15, netguard.FakeIP).
func wslNameserverHost(ns string) bool {
	a, err := netip.ParseAddr(ns)
	if err != nil {
		return false
	}
	a = a.Unmap()
	return a != wslDNSTunnel && !a.IsLoopback() && !a.IsUnspecified() && !a.IsLinkLocalUnicast() && !netguard.FakeIP(a)
}

// wslDNSTunnel is the nameserver WSL writes under dnsTunneling.
var wslDNSTunnel = netip.MustParseAddr("10.255.255.254")

// onWindowsDrive is whether path, inside a distro, is on one of Windows'
// drives: under a mount win lists, or under /mnt/<letter>/ as WSL mounts
// them unless told otherwise.
func onWindowsDrive(path string, win []string) bool {
	for _, w := range win {
		if strings.HasPrefix(path, w) {
			return true
		}
	}
	rest, ok := strings.CutPrefix(path, "/mnt/")
	return ok && len(rest) >= 2 && rest[1] == '/' &&
		(rest[0] >= 'a' && rest[0] <= 'z' || rest[0] >= 'A' && rest[0] <= 'Z')
}

// parseDistros reads wsl.exe -l -q: UTF-16LE (with or without a BOM), or
// UTF-8 under WSL_UTF8. Docker Desktop's own distros are left out.
func parseDistros(b []byte) []string {
	s := decodeWSL(b)
	var out []string
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(strings.Trim(l, "\x00\ufeff\r"))
		if l == "" || strings.HasPrefix(strings.ToLower(l), "docker-desktop") {
			continue
		}
		out = append(out, l)
	}
	return out
}

func decodeWSL(b []byte) string {
	utf16le := len(b) >= 2 && (b[0] == 0xff && b[1] == 0xfe || b[1] == 0 && b[0] != 0)
	if !utf16le {
		return string(b)
	}
	if b[0] == 0xff && b[1] == 0xfe {
		b = b[2:]
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
	}
	return string(utf16.Decode(u))
}

// wslConfig is %UserProfile%\.wslconfig, "" if there is none: UTF-8, or
// UTF-16 as Notepad's "Unicode" saves it, which WSL reads as well.
func wslConfig() string {
	home, _ := os.UserHomeDir() // %UserProfile% on Windows
	b, _ := os.ReadFile(filepath.Join(home, ".wslconfig"))
	return decodeText(b)
}

// decodeText is a text file's contents: UTF-16 with a BOM (either byte
// order), UTF-16LE without one, or else UTF-8.
func decodeText(b []byte) string {
	if len(b) >= 2 && b[0] == 0xfe && b[1] == 0xff {
		u := make([]uint16, (len(b)-2)/2)
		for i := range u {
			u[i] = uint16(b[2+2*i])<<8 | uint16(b[3+2*i])
		}
		return string(utf16.Decode(u))
	}
	return decodeWSL(b)
}

// wslMirrored reports whether a .wslconfig puts WSL 2 in mirrored
// networking: networkingMode=mirrored under [wsl2].
func wslMirrored(cfg string) bool {
	v, _ := wslSetting(cfg, "networkingMode")
	return strings.EqualFold(v, "mirrored")
}

// wslOff reports whether a .wslconfig turns key under [wsl2] off: false,
// as WSL reads a boolean (false, or 0).
func wslOff(cfg, key string) bool {
	v, ok := wslSetting(cfg, key)
	return ok && (strings.EqualFold(v, "false") || v == "0")
}

// wslSetting is key's value under [wsl2] in a .wslconfig, the last one
// set, unquoted and without a trailing comment; ok is false when it isn't
// set there.
func wslSetting(cfg, key string) (val string, ok bool) {
	section := ""
	sc := bufio.NewScanner(strings.NewReader(strings.TrimPrefix(cfg, "\ufeff")))
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if l == "" || l[0] == '#' || l[0] == ';' {
			continue
		}
		if strings.HasPrefix(l, "[") {
			// [wsl2], or [wsl2] # a comment
			if end := strings.Index(l, "]"); end > 0 {
				section = strings.ToLower(strings.TrimSpace(l[1:end]))
				continue
			}
		}
		k, v, found := strings.Cut(l, "=")
		if !found || section != "wsl2" || !strings.EqualFold(strings.TrimSpace(k), key) {
			continue
		}
		if i := strings.IndexAny(v, "#;"); i >= 0 {
			v = v[:i]
		}
		val, ok = strings.Trim(strings.TrimSpace(v), `"`), true
	}
	return val, ok
}

// what an agent in WSL says after a change, besides its kind's restart
// (notice.go)
var (
	noticeWSLNotMirrored = newNotice("WSL {distro} is in {net} networking, not mirrored, so its {agent} was pointed at Windows ({url}) rather than 127.0.0.1; magpie listens there for WSL, and it answers once Windows' firewall lets WSL in. For 127.0.0.1, set networkingMode=mirrored under [wsl2] in %UserProfile%\\.wslconfig and run wsl --shutdown, then pick the model again.")
	noticeWSLNoMode      = newNotice("magpie couldn't ask WSL {distro} its networking mode (it has no wslinfo) and %UserProfile%\\.wslconfig doesn't set it to mirrored, so its {agent} was pointed at Windows ({url}) rather than 127.0.0.1; magpie listens there for WSL, and it answers once Windows' firewall lets WSL in. For 127.0.0.1, set networkingMode=mirrored under [wsl2] in %UserProfile%\\.wslconfig and run wsl --shutdown, then pick the model again.")
	noticeWSLNoRelay     = newNotice("WSL {distro} is in {net} networking with localhostForwarding=false in %UserProfile%\\.wslconfig, so 127.0.0.1 there, where its {agent} was pointed, isn't relayed to Windows, where magpie listens. Remove localhostForwarding=false under [wsl2] (it is on by default) and run wsl --shutdown.")
	noticeWSLAsleep      = newNotice("WSL {distro} isn't running: magpie shows what it last saw there, and starts it only to change something.")
)

// H1_B1_K1 on X: a company's firewall (火绒企业版), which its user can't
// open, kept a distro under NAT off Windows' address on vEthernet (WSL),
// while Windows' own address on the LAN answered from WSL. Where the
// gateway's address on the WSL network (or the WSL via in its place) is
// found shut from inside a distro under NAT, magpie asks the gateway to
// listen at each of Windows' other addresses as well (gateway.SetWSLVia,
// let in only from Windows itself or WSL), asks from the distro which of
// them answers, keeps that one as the via and lets the others go. Every
// NAT distro's agents on magpie are then set again to reach it there
// (distro.host, Rewire), the address they were on being magpie's to move
// (wslHost, wslMovedFrom). Where the via is found shut later and the WSL
// network's address answers again, the via is dropped. A setting isn't
// needed: what answers is found.

// wslViaFits says ip, one of Windows' addresses, may be a WSL via: never
// one in 198.18.0.0/15 (netguard.FakeIP). A TUN proxy's own adapter sits
// there (Clash Verge's, Mihomo's 198.18.0.1), and its fake-ip DNS answers
// every name from there too. It answers from WSL only while the proxy runs
// in TUN mode, and it was taken over Windows' address on vEthernet (WSL),
// which answered as well: CyberCaius on Discord, with
// "default via 172.25.160.1" in WSL under NAT, had Codex there pointed at
// http://198.18.0.x:3425.
//
// Nor one at the edge of its adapter's network (netEdge): the network's own
// address or its broadcast, which no host is given. CyberCaius again, after
// 0.1.5454: Claude Code in WSL stayed on http://192.18.0.0:3425, Clash
// Verge's TUN adapter with its fake-ip range set to 192.18.0.0/16 (Mihomo
// puts the TUN at the range's first address).
func wslViaFits(ip string) bool {
	a, err := netip.ParseAddr(ip)
	if err != nil || netguard.FakeIP(a) {
		return false
	}
	at := net.ParseIP(ip)
	for _, n := range wslWinNets() {
		if n.Contains(at) && netEdge(&net.IPNet{IP: at, Mask: n.Mask}) {
			return false
		}
	}
	return true
}

// netEdge says n's address is its network's own (host bits all zero) or
// its broadcast (all one). A /31 or /32 has neither.
func netEdge(n *net.IPNet) bool {
	ip := n.IP.To4()
	ones, bits := n.Mask.Size()
	if ip == nil || bits != 32 || ones >= 31 {
		return false
	}
	mask := net.IP(n.Mask).To4()
	zero, all := true, true
	for i := range ip {
		host := ip[i] &^ mask[i]
		zero = zero && host == 0
		all = all && host == ^mask[i]
	}
	return zero || all
}

// wslWinNets are the IPv4 networks of Windows' adapters that are up, with
// its address on each: where a via's network is read (wslViaFits). None off
// Windows. A var for the tests.
var wslWinNets = func() []*net.IPNet {
	if runtime.GOOS != "windows" {
		return nil
	}
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []*net.IPNet
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
				out = append(out, n)
			}
		}
	}
	return out
}

// hostname is base's host, without its port; "" when it can't be read.
func hostname(base string) string {
	u, err := url.Parse(base)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// wslViaCandidates are Windows' own IPv4 addresses off the WSL networks:
// its LAN's first, other vEthernet adapters' (Hyper-V's Default Switch)
// last, a TUN proxy's or a network's edge never (wslViaFits, netEdge).
// None off Windows. A var for the tests.
var wslViaCandidates = func() []string {
	if runtime.GOOS != "windows" {
		return nil
	}
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var first, last []string
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 || strings.Contains(i.Name, "(WSL") {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil || n.IP.IsLinkLocalUnicast() || n.IP.IsLoopback() || gateway.OnWSLNet(n.IP.String()) || !wslViaFits(n.IP.String()) || netEdge(n) {
				continue
			}
			if strings.HasPrefix(i.Name, "vEthernet") {
				last = append(last, n.IP.String())
			} else {
				first = append(first, n.IP.String())
			}
		}
	}
	return append(first, last...)
}

// wslViaListening waits until the gateway listens at ip, as told from here
// (a connection from Windows itself is let in there); the gateway in
// another process looks for new vias every 3s. A var for the tests.
var wslViaListening = func(ip string) bool {
	addr := net.JoinHostPort(ip, gateway.Port())
	if netguard.Held(addr) != nil {
		return false
	}
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(250 * time.Millisecond) {
		if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
			c.Close()
			return true
		}
	}
	return false
}

// wslNetListening waits until the gateway listens at ip, Windows' address
// on a WSL network, as told from here: wslViaListening. A var for the
// tests.
var wslNetListening = func(ip string) bool { return wslViaListening(ip) }

// wslViaMu lets one search for a via run at a time.
var wslViaMu sync.Mutex

// wslFindVia looks for a way from distro d to the gateway, once shut, the
// address it found shut: the WSL network's again, else another of
// Windows' addresses (see above), tried one by one while the gateway
// listens at all of them. The one that answers is kept; the agents of
// every distro under NAT on magpie then are set again to reach it there.
// True when shut, asked again, answers after all.
func wslFindVia(d distro, shut string) bool {
	wslViaMu.Lock()
	defer wslViaMu.Unlock()
	port := gateway.Port()
	url := func(ip string) string { return "http://" + net.JoinHostPort(ip, port) }
	// old are the vias held; fit those of them that may be one
	// (wslViaFits): one that may not is let go, and its agents moved
	var old, fit []string
	for _, ip := range gateway.WSLVia() {
		old = append(old, ip.String())
		if wslViaFits(ip.String()) {
			fit = append(fit, ip.String())
		}
	}
	keep := func(via []string) { wslKeepVia(old, via) }
	if len(fit) > 0 && shut != url(fit[0]) {
		// found already, by another agent's ask
		if ok, told := wslReach(d.Name, url(fit[0])); ok && told {
			if len(fit) < len(old) {
				keep(fit)
			}
			return false
		}
	}
	if len(old) > 0 && shut != url(d.Gateway) {
		// the via shut: the WSL network's address may answer again
		if ok, told := wslReach(d.Name, url(d.Gateway)); ok && told {
			log.Printf("wsl: WSL %s reaches magpie at %s again", d.Name, url(d.Gateway))
			keep(nil)
			return false
		}
	}
	if shut == url(d.Gateway) && wslNetListening(d.Gateway) {
		// the WSL network's address, found shut, may have been asked
		// before the gateway listened there: WSL's adapter comes and goes
		// with its VM, and the gateway looks for it every 3s
		// (gateway.serveWSL). It is asked again once the gateway answers
		// there from Windows, and kept when it answers: a via is only for
		// a distro that can't reach it. Once taken, a via is let go only
		// when it shuts, so one taken on a passing failure stayed
		// (CyberCaius on Discord: Codex in WSL on another of Windows'
		// addresses while 172.25.160.1 answered)
		if ok, told := wslReach(d.Name, shut); ok && told {
			if len(old) > 0 {
				keep(nil)
			}
			return true
		}
	}
	var cands []string
	for _, c := range wslViaCandidates() {
		if url(c) != shut && wslViaFits(c) {
			cands = append(cands, c)
		}
	}
	if len(cands) == 0 {
		if len(fit) < len(old) {
			keep(fit)
		}
		return false
	}
	if err := gateway.SetWSLVia(old, cands); err != nil {
		log.Printf("wsl: can't listen for WSL beyond its network: %v", err)
		return false
	}
	for _, c := range cands {
		if !wslViaListening(c) {
			continue
		}
		if ok, told := wslReach(d.Name, url(c)); ok && told {
			log.Printf("wsl: WSL %s can't reach magpie at %s; it reaches it at %s", d.Name, shut, c)
			keep([]string{c})
			return false
		}
	}
	keep(fit)
	return false
}

// wslOnVia says base is on a WSL via held for d, a NAT distro whose own
// way to Windows is its address on the WSL network.
func wslOnVia(d distro, base string) bool {
	if d.Gateway == "" || d.Net == "bridged" || wslrun.HostLoopback(d.Net) || !gateway.OnWSLNet(d.Gateway) {
		return false
	}
	h := net.ParseIP(hostname(base))
	return h != nil && !h.Equal(net.ParseIP(d.Gateway)) && slices.ContainsFunc(gateway.WSLVia(), h.Equal)
}

// A via is for a distro that can't reach Windows at its address on the WSL
// network, and was let go only when it shut. One taken while that address
// failed once, or one that isn't Windows' for good (a TUN proxy's adapter,
// CyberCaius on Discord: 192.18.0.0 with "default via 172.25.160.1"),
// answers on, and the agents on it stayed there after the WSL network's
// address answered again. That address is asked again now and then while a
// via answers (wslViaBack), and every via is let go once it answers.

// wslBackAge is how often a distro on a via that answers asks the WSL
// network's address again (wslViaBack): asked through wsl.exe, which costs a
// distro whose address there stays shut a few seconds each time. A var for
// the tests.
var wslBackAge = 5 * time.Minute

var wslBack struct {
	sync.Mutex
	at map[string]time.Time
}

// wslViaBack asks d's address on the WSL network again, at most once in
// wslBackAge, and lets every via go when it answers: the agents on one are
// moved back there (wslKeepVia).
func wslViaBack(d distro) {
	wslBack.Lock()
	if wslBack.at == nil {
		wslBack.at = map[string]time.Time{}
	}
	if at, ok := wslBack.at[d.Name]; ok && time.Since(at) < wslBackAge {
		wslBack.Unlock()
		return
	}
	wslBack.at[d.Name] = time.Now()
	wslBack.Unlock()
	wslViaMu.Lock()
	defer wslViaMu.Unlock()
	var old []string
	for _, ip := range gateway.WSLVia() {
		old = append(old, ip.String())
	}
	if len(old) == 0 {
		return
	}
	nat := "http://" + net.JoinHostPort(d.Gateway, gateway.Port())
	if ok, told := wslReach(d.Name, nat); ok && told {
		log.Printf("wsl: WSL %s reaches magpie at %s again; %v let go", d.Name, nat, old)
		wslKeepVia(old, nil)
	}
}

// wslKeepVia makes via the WSL vias in place of old, the ones held, and
// moves every agent on magpie in a NAT distro to where it reaches Windows
// then (Codex's own URLs moved, the others set again). Under wslViaMu.
func wslKeepVia(old, via []string) {
	if slices.Equal(via, old) {
		if err := gateway.SetWSLVia(old, nil); err != nil {
			log.Printf("wsl: can't keep the way to magpie from WSL: %v", err)
		}
		return
	}
	on := wslOnGateway()
	from := make([]string, len(on))
	for i, a := range on {
		from[i] = a.pointedAt()
	}
	if err := gateway.SetWSLVia(via, nil); err != nil {
		log.Printf("wsl: can't keep the way to magpie from WSL: %v", err)
		return
	}
	// each via let go is one WSL reached Windows at before, so an agent
	// still on it is magpie's to move
	var left []string
	for _, v := range old {
		if !slices.Contains(via, v) {
			left = append(left, v)
		}
	}
	wslViaLeft(left...)
	// one that moves its own addresses (Codex's two URLs) is moved; one
	// whose way to magpie changed is set again, whether or not its config
	// says it is off (most kinds' Check reads only that magpie's entry is
	// there, so Rewire alone left them on the via: CyberCaius's CodeBuddy
	// and opencode); the others are set again if their wiring is off
	var again, rest []*Agent
	var moved []string
	var errs []error
	for i, a := range on {
		to := ""
		if a.Gateway != nil {
			to = a.Gateway()
		}
		if from[i] == "" || to == "" || from[i] == to {
			rest = append(rest, a)
			continue
		}
		if a.move == nil {
			again = append(again, a)
			continue
		}
		if err := a.move(from[i], to); err != nil {
			errs = append(errs, err)
			continue
		}
		moved = append(moved, a.Name)
	}
	m, e := setAgain(again)
	moved, errs = append(moved, m...), append(errs, e...)
	m, err := Rewire(rest)
	moved = append(moved, m...)
	if err != nil {
		errs = append(errs, err)
	}
	if len(moved) > 0 || len(errs) > 0 {
		log.Printf("wsl: set again to reach magpie from WSL: %v %v", moved, joinErrs(errs))
	}
	if len(moved) > 0 && WSLMoved != nil {
		WSLMoved()
	}
}

// WSLMoved, when set, is told that agents in WSL were moved to where they
// reach magpie now (wslKeepVia): the library writes its entries that name
// magpie's address (the MCP hub's) at that one too. CyberCaius's Codex kept
// the hub at the via after its model's URL moved.
var WSLMoved func()

// wslOnGateway are the agents on magpie in distros under NAT, taken
// before their way to Windows moves (as OnGateway before a port change).
// A var for the tests, set in init: its agents' probes find vias.
var wslOnGateway func() []*Agent

func init() { wslOnGateway = wslOnGatewayNow }

func wslOnGatewayNow() []*Agent { return wslOnGatewayOf(wslAgents()) }

// wslOnGatewayOf are those of as on magpie whose config still sends them
// there.
func wslOnGatewayOf(as []*Agent) []*Agent {
	var out []*Agent
	for _, a := range as {
		if len(a.Fields) == 0 || !a.Wired() {
			continue
		}
		if dr := a.Drift(); dr != nil && dr.Kind == "unwired" {
			continue
		}
		out = append(out, a)
	}
	return out
}

// wslViaLeft notes vias let go as addresses every NAT distro reached
// Windows at before (Was), so an agent still on it is magpie's to move.
func wslViaLeft(vias ...string) {
	if len(vias) == 0 {
		return
	}
	wsl.Lock()
	defer wsl.Unlock()
	for _, d := range wsl.seen {
		if d == nil || d.Gateway == "" || d.Net == "bridged" || wslrun.HostLoopback(d.Net) {
			continue
		}
		for _, via := range vias {
			if !slices.Contains(d.Was, via) {
				d.Was = append(d.Was, via)
				wsl.dirty = true
			}
		}
	}
	wslSaveLocked()
}
