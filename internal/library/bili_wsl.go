package library

import (
	"fmt"
	pathpkg "path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/wslrun"
)

// billion-context for an agent in a WSL distro (Oxidane1 on X: Claude
// Code in WSL had no billion-context from a magpie on Windows). Its
// plugin runs in the distro, beside the agent: bili's Claude Code lane
// starts its proxy from a SessionStart hook there, and Pi, omp and
// OpenCode load it in process. So it is the distro's own bili that is
// installed (billion-context's documented npm install, run there),
// asked which agents have it (bili plugin list) and run for bili plugin
// install and remove, as RTK in WSL is (rtk_wsl.go). magpie keeps each
// file the install writes, under the distro's home as magpie opens it,
// and puts back after a remove what the install changed, as on this
// computer. A distro that isn't running is never started for it.
//
// bili runs on Node.js 20 or later (its package.json's engines). A
// distro without Node, without npm, or with an older Node is said so on
// its card, with what to do, rather than offered an install that fails.
//
// The URL lanes (Hermes, dsh, Grok Build, Qoder) go through the /bili/
// prefix of a bili start magpie keeps running on this computer, which an
// agent in a distro doesn't reach the same way; they are listed in WSL
// with why, and can't be switched on there.

// BiliDistro is the bili of one WSL distro an agent listed lives in.
type BiliDistro struct {
	Name string `json:"name"`
	// Path is bili's in the distro, "" when it isn't installed there
	Path    string `json:"path,omitempty"`
	Version string `json:"version,omitempty"`
	// Node is the distro's node --version, "" when it has none
	Node string `json:"node,omitempty"`
	// Need says what the distro lacks for billion-context: "node" (no
	// Node.js), "node-old" (older than 20), "npm" (Node without npm)
	Need string `json:"need,omitempty"`
	// Install is the command Install runs in the distro, "" when it can't
	Install string `json:"install,omitempty"`
	// ListErr is why bili plugin list said nothing magpie could read
	ListErr string `json:"listErr,omitempty"`
	// Asleep: the distro isn't running, and isn't looked in
	Asleep bool `json:"asleep,omitempty"`
	// Unknown: the distro didn't answer
	Unknown bool `json:"unknown,omitempty"`

	list map[string]string // bili plugin list, by agent
}

// biliNodeMajor is the oldest Node.js bili runs on (package.json engines).
const biliNodeMajor = 20

// biliWSLRun runs wsl.exe with args; a var for tests.
var biliWSLRun = wslrun.Run

// biliWSLPath gives a distro's shell the PATH its agents' terminals have:
// a login shell's (sh -l reads ~/.profile), with an interactive bash's
// added after it (nvm and fnm put node there from ~/.bashrc), and
// ~/.local/bin, where billion-context's documented install puts bili,
// first. A folder on a Windows drive (/mnt/c/…) is left out: a node,
// npm or bili there is Windows', not the distro's. Where the node that
// gives is older than bili runs on, the newest one a version manager keeps
// in the distro goes before it, when that will do (as ctxNodePath here).
const biliWSLPath = `ip=$(bash -ic 'printf "\nMAGPIE_PATH=%s\n" "$PATH"' 2>/dev/null </dev/null | sed -n 's/^MAGPIE_PATH=//p' | tail -n1); ` +
	`PATH=$(printf '%s' "$HOME/.local/bin:$PATH:$ip" | tr ':' '\n' | grep -v '^/mnt/' | grep . | awk '!s[$0]++' | paste -sd: -); export PATH; ` +
	`v=$(node --version 2>/dev/null </dev/null); v=${v#v}; if [ "${v%%.*}" -lt 20 ] 2>/dev/null || [ -z "$v" ]; then ` +
	`n=$(for d in "$HOME"/.nvm/versions/node/*/bin "$HOME"/.local/share/fnm/node-versions/*/installation/bin "$HOME"/.local/share/mise/installs/node/*/bin "$HOME"/.asdf/installs/nodejs/*/bin "$HOME"/.volta/tools/image/node/*/bin "$HOME"/.nodenv/versions/*/bin; do ` +
	`v=$("$d/node" --version 2>/dev/null </dev/null) && echo "${v#v} $d"; done | sort -t. -k1,1n -k2,2n -k3,3n | tail -n1); ` +
	`if [ "${n%%.*}" -ge 20 ] 2>/dev/null; then PATH="${n#* }:$PATH"; fi; fi; `

// biliWSLProbe says the distro's node, npm and bili, bili's version and
// what bili plugin list says, in one run.
const biliWSLProbe = biliWSLPath +
	`echo "node:$(node --version 2>/dev/null | head -n1)"; ` +
	`echo "npm:$(command -v npm 2>/dev/null)"; ` +
	`p=$(command -v bili 2>/dev/null); case "$p" in /*) ;; *) exit 0;; esac; ` +
	`echo "bin:$p"; echo "--version"; "$p" --version 2>&1 </dev/null | head -n 20; ` +
	`echo "--list"; "$p" plugin list 2>&1 </dev/null`

// biliWSLInstallArgs is billion-context's documented Linux install, as run
// in a distro: npm's global install with ~/.local as its prefix, so it
// needs no root. The registry magpie was told to use goes with it.
func biliWSLInstallArgs() []string {
	args := []string{"npm", "install", "-g", biliPackage, "--prefix=$HOME/.local"}
	if r := plugin.Registry(); r.From == plugin.FromMagpie && r.URL != "" {
		args = append(args, "--registry="+strings.TrimSuffix(r.URL, "/")+"/")
	}
	return args
}

// biliWSLShown is how the card names the install.
func biliWSLShown() string {
	return strings.Replace(strings.Join(biliWSLInstallArgs(), " "), "$HOME", "~", 1)
}

var biliDistros_ struct {
	sync.Mutex
	at  map[string]time.Time
	got map[string]BiliDistro
}

// biliDistroOf is the bili of distro, asked (never started) unless it
// answered within rtkDistroAge; fresh asks it again.
func biliDistroOf(distro string, fresh bool) BiliDistro {
	// fresh is for what the user just did (an install, a switch), which
	// waits for wsl.exe to say; a page read gives it biliWSLUp's 2s
	up := biliWSLUp
	if fresh {
		up = agent.WSLRunsAsked
	}
	return biliDistroUp(distro, fresh, up)
}

// biliDistroUp is biliDistroOf with up saying whether distro runs.
func biliDistroUp(distro string, fresh bool, up func(string) bool) BiliDistro {
	d := BiliDistro{Name: distro}
	if !up(distro) {
		d.Asleep = true
		return d
	}
	biliDistros_.Lock()
	at, ok := biliDistros_.at[distro]
	kept := biliDistros_.got[distro]
	biliDistros_.Unlock()
	if ok && !fresh && time.Since(at) < rtkDistroAge {
		return kept
	}
	// asked with no lock held: a distro slow to answer holds no other read
	out, err := biliWSLRun(time.Minute, "-d", distro, "-e", "sh", "-lc", biliWSLProbe)
	if err != nil && !strings.Contains(string(out), "node:") {
		// not known: not kept, and not offered an install either
		d.Unknown = true
		return d
	}
	d = parseBiliDistro(distro, string(out))
	biliDistros_.Lock()
	defer biliDistros_.Unlock()
	if biliDistros_.at == nil {
		biliDistros_.at, biliDistros_.got = map[string]time.Time{}, map[string]BiliDistro{}
	}
	biliDistros_.at[distro], biliDistros_.got[distro] = time.Now(), d
	return d
}

// biliWSLUp is whether distro runs, as wsl.exe said lately; a var for
// tests.
var biliWSLUp = agent.WSLRunning

// biliDistroForget has distro's bili asked again on the next read.
func biliDistroForget(distro string) {
	biliDistros_.Lock()
	defer biliDistros_.Unlock()
	delete(biliDistros_.at, distro)
}

// parseBiliDistro reads biliWSLProbe's output.
func parseBiliDistro(distro, out string) BiliDistro {
	d := BiliDistro{Name: distro}
	npm := ""
	part := ""
	var ver, list []string
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimRight(l, "\r")
		switch strings.TrimSpace(l) {
		case "--version", "--list":
			part = strings.TrimSpace(l)
			continue
		}
		switch part {
		case "--version":
			ver = append(ver, l)
			continue
		case "--list":
			list = append(list, l)
			continue
		}
		k, v, _ := strings.Cut(strings.TrimSpace(l), ":")
		switch v = strings.TrimSpace(v); k {
		case "node":
			d.Node = strings.TrimPrefix(v, "v")
		case "npm":
			if distroOwn(v) {
				npm = v
			}
		case "bin":
			if distroOwn(v) {
				d.Path = v
			}
		}
	}
	if d.Path != "" {
		d.Version = strings.TrimPrefix(biliVersion(strings.Join(ver, "\n")), "v")
		text := strings.TrimSpace(strings.Join(list, "\n"))
		if d.list = parseBiliList(text); len(d.list) == 0 {
			d.ListErr = lastLines(text, 2)
			if d.ListErr == "" {
				d.ListErr = "bili plugin list printed nothing"
			}
		}
	}
	switch major := nodeMajor(d.Node); {
	case d.Node == "":
		d.Need = "node"
	case major > 0 && major < biliNodeMajor:
		d.Need = "node-old"
	case npm == "" && d.Path == "":
		d.Need = "npm"
	}
	if d.Path == "" && d.Need == "" {
		d.Install = biliWSLShown()
	}
	return d
}

// distroOwn is whether p, a path the distro's shell found, is the
// distro's own: not a Windows program seen through /mnt.
func distroOwn(p string) bool {
	return strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "/mnt/")
}

// nodeMajor is the major version of a node --version ("22.11.0"), 0 when
// it can't be read.
func nodeMajor(v string) int {
	m, _, _ := strings.Cut(strings.TrimPrefix(v, "v"), ".")
	n, err := strconv.Atoi(m)
	if err != nil {
		return 0
	}
	return n
}

// biliDistros is the bili of each distro an agent of list lives in, that
// could be given billion-context's plugin there, as of says.
func biliDistros(list []BiliAgent, of func(string) BiliDistro) []BiliDistro {
	var names []string
	for _, a := range list {
		if a.WSL != "" && !a.NoLane && !slices.Contains(names, a.WSL) {
			names = append(names, a.WSL)
		}
	}
	var out []BiliDistro
	for _, n := range names {
		out = append(out, of(n))
	}
	return out
}

// biliWSLRunIn runs the distro's bili (bin) with args, in a login shell
// with the PATH its agents' terminals have (biliWSLPath) and the folder of
// a's own command first: bili's installer runs the agent by name
// (`claude mcp add bili`), which a Node manager's folder may hold.
func biliWSLRunIn(a *agent.Agent, bin string, timeout time.Duration, args ...string) (string, error) {
	pre := biliWSLPath
	dirs := []string{pathpkg.Dir(bin)}
	if p := agent.WSLBin(a); p != "" {
		dirs = append([]string{pathpkg.Dir(p)}, dirs...)
	}
	for i := range dirs {
		dirs[i] = shq(dirs[i])
	}
	q := make([]string, len(args))
	for i, s := range args {
		q[i] = shq(s)
	}
	run := pre + `PATH=` + strings.Join(dirs, ":") + `:"$PATH" ` + shq(bin) + " " + strings.Join(q, " ") + " </dev/null 2>&1"
	out, err := biliWSLRun(timeout, "-d", a.WSL, "-e", "sh", "-lc", run)
	text := strings.TrimSpace(string(out))
	if err != nil {
		return text, fmt.Errorf("bili %s in WSL %s: %s", strings.Join(args, " "), a.WSL, installerSaid(text+"\n"+exitSaid(err), 4))
	}
	return text, nil
}

// setBiliWSL is SetBili for a, an agent in a WSL distro: the distro's own
// bili installs or removes its plugin, run there.
func setBiliWSL(a *agent.Agent, agents []*agent.Agent, files func(*agent.Agent) []string, on bool) (*BiliView, error) {
	if a.Home == "" || !agent.WSLRunsAsked(a.WSL) {
		return nil, fmt.Errorf("WSL %s isn't running, and magpie doesn't start it to change billion-context for %s: start the distro (open its terminal), then switch it again", a.WSL, a.Name)
	}
	if err := a.Unreached(); err != nil {
		return nil, err
	}
	d := biliDistroOf(a.WSL, true)
	if d.Unknown {
		return nil, fmt.Errorf("%s", biliNeedSaid(d))
	}
	if d.Path == "" {
		if on {
			return nil, fmt.Errorf("billion-context isn't installed in WSL %s — install it there first", a.WSL)
		}
		return nil, fmt.Errorf("billion-context isn't installed in WSL %s any more, so its remover can't run there: install it there again, then switch this off", a.WSL)
	}
	lane := biliLane(rtkKind(a.ID))
	run := func(args ...string) (string, error) {
		// what bili lists there is asked again after it ran
		defer biliDistroForget(a.WSL)
		return biliWSLRunIn(a, d.Path, 2*time.Minute, args...)
	}
	listed := func() (*BiliView, bool) {
		on := biliOn(biliDistroOf(a.WSL, true).list[lane])
		return readBili(agents), on
	}
	var paths, extra []string
	for _, p := range files(a) {
		if o, err := agent.WSLOpen(a, p); err == nil {
			p = o
		}
		paths = append(paths, p)
	}
	if rtkKind(a.ID) == "claude" {
		extra = []string{rtkAt(a, ".claude.json")}
	}
	return biliSwitch(a, agents, paths, extra, lane, on, run, listed)
}

// InstallBiliIn installs billion-context in WSL distro the way its README
// says for Linux, run there, when the user asks for it. A distro that
// isn't running isn't started for it.
func InstallBiliIn(distro string) (*BiliView, error) {
	biliMu.Lock()
	known := false
	for _, a := range biliAgents(detected()) {
		if a.WSL != "" && strings.EqualFold(a.WSL, distro) {
			if _, ok := biliLanes[rtkKind(a.ID)]; ok {
				known, distro = true, a.WSL
			}
		}
	}
	if !known {
		biliMu.Unlock()
		return nil, fmt.Errorf("no agent billion-context's plugin is for is in a WSL distro named %q", distro)
	}
	if !agent.WSLRunsAsked(distro) {
		biliMu.Unlock()
		return nil, fmt.Errorf("WSL %s isn't running, and magpie doesn't start it to install billion-context: start the distro (open its terminal), then install again", distro)
	}
	d := biliDistroOf(distro, true)
	if d.Path != "" {
		biliMu.Unlock()
		return readBili(detected()), nil
	}
	if why := biliNeedSaid(d); why != "" {
		biliMu.Unlock()
		return nil, fmt.Errorf("%s", why)
	}
	q := biliWSLInstallArgs()
	for i, s := range q {
		if strings.HasPrefix(s, "--prefix=") {
			q[i] = `--prefix="$HOME/.local"`
		} else {
			q[i] = shq(s)
		}
	}
	out, err := biliWSLRun(5*time.Minute, "-d", distro, "-e", "sh", "-lc", biliWSLPath+strings.Join(q, " ")+" </dev/null 2>&1")
	d = biliDistroOf(distro, true)
	biliMu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("billion-context's install failed in WSL %s: %s", distro, installerSaid(string(out)+"\n"+exitSaid(err), 3))
	}
	if d.Path == "" {
		return nil, fmt.Errorf("npm installed billion-context in WSL %s, but bili still isn't found there: %s", distro, installerSaid(string(out), 3))
	}
	return readBili(detected()), nil
}

// biliNeedSaid is why billion-context can't be installed in d, "" when it
// can: the card says the same in the page's language.
func biliNeedSaid(d BiliDistro) string {
	switch d.Need {
	case "node":
		return fmt.Sprintf("billion-context runs on Node.js %d or later, and WSL %s has no Node.js: install it there (for example with nvm), then install again", biliNodeMajor, d.Name)
	case "node-old":
		return fmt.Sprintf("billion-context runs on Node.js %d or later, and WSL %s has Node.js %s: update it there, then install again", biliNodeMajor, d.Name, d.Node)
	case "npm":
		return fmt.Sprintf("WSL %s has Node.js but no npm, which installs billion-context: install npm there, then install again", d.Name)
	}
	if d.Unknown {
		return fmt.Sprintf("magpie couldn't look for Node.js and billion-context in WSL %s", d.Name)
	}
	return ""
}

// biliURLWSLSaid is why a, an agent in WSL whose billion-context would go
// through bili's URL prefix, can't be given it from here.
func biliURLWSLSaid(a *agent.Agent) string {
	return fmt.Sprintf("billion-context reaches %s through the bili start magpie runs on this computer, which an agent in WSL %s doesn't go through: magpie can't switch it on there", a.Name, a.WSL)
}
