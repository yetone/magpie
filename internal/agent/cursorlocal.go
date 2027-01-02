package agent

// Cursor Private Inference is a build of Cursor whose agent runs on this
// machine (its cursor-local-agent-runtime extension) and asks a model
// endpoint of the user's rather than Cursor's backend (#299). It is
// installed as Cursor is — the same app name, bundle id and ~/.cursor —
// and tells itself apart only by its product.json ("nameShort": "Cursor
// Private Inference"). The endpoint it takes from a model's own settings,
// else its Open configuration dialog's (kept in the state.vscdb regular
// Cursor shares), else from its environment: CURSOR_LOCAL_AGENT_BASE_URL
// and CURSOR_LOCAL_AGENT_API_KEY. magpie writes nothing of Cursor's — the
// Open configuration's base URL and key are regular Cursor's own override
// settings too, so writing them would move regular Cursor as well. It sets
// the two variables, which only this build reads, for the user instead
// (cursorLocalUserEnv: launchctl on the Mac, the registry's Environment on
// Windows, environment.d on Linux), so an app opened from the Dock or the
// Start menu has them, and the row is connected like any other agent's;
// the command that starts it with them (Agent.Launch) stays for a start
// from a shell. From 3.35.4 the build takes its endpoint from a
// private-inference.toml instead, so magpie sets neither variable for it,
// and clears what it set, unless the user's own config sends it to the
// gateway with that key (cursorlocal_config.go). The row stays as the user
// set it, and an older build put back has its variables again
// (cursorLocalCheck). The gateway's /models tells it, for each model, the APIs
// it is served on (api_types) and its limits (capabilities), which it
// reads to pick Anthropic Messages, Responses or Chat and its context.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/beat"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
)

// CursorLocalID is the agent's id, which its key names (TokenFor).
const CursorLocalID = "cursor-local"

// cursorLocalName is product.json's nameShort for the build.
const cursorLocalName = "Cursor Private Inference"

// cursorLocalApp is where the build is installed: its program, to start,
// and "" when it isn't. A var so tests can point it elsewhere.
var cursorLocalApp = func() string {
	cursorLocalSeen.Lock()
	defer cursorLocalSeen.Unlock()
	if time.Since(cursorLocalSeen.at) > 30*time.Second {
		cursorLocalSeen.app, cursorLocalSeen.at = findCursorLocal(cursorLocalRoots(), cursorLocalInstalls()...), time.Now()
	}
	return cursorLocalSeen.app
}

// cursorLocalSeen is where the build was last found, looked for again
// after half a minute: the apps folder is read every time the agents are.
var cursorLocalSeen struct {
	sync.Mutex
	app string
	at  time.Time
}

// cursorLocalRoots are the folders apps are installed in on this system.
// On Linux the build comes as an AppImage (Cursor_Private_Inference-<v>-
// x86_64.AppImage), kept wherever it was downloaded, so the folders it is
// usually kept in are looked in too.
func cursorLocalRoots() []string {
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "darwin":
		return macAppFolders(home)
	case "windows":
		// LOCALAPPDATA is the user's (a test's lies under its home);
		// ProgramFiles is the machine's, so it goes through SystemDirs
		var out []string
		for _, d := range append([]string{os.Getenv("LOCALAPPDATA")}, proc.SystemDirs(os.Getenv("ProgramFiles"))...) {
			if d != "" {
				out = append(out, filepath.Join(d, "Programs"), d)
			}
		}
		return out
	}
	return append(proc.SystemDirs("/opt", "/usr/share", "/usr/lib"), filepath.Join(home, ".local", "share"), filepath.Join(home, "Applications"),
		filepath.Join(home, ".local", "bin"), filepath.Join(home, "bin"), appdir.Downloads(), filepath.Join(home, "Downloads"), home)
}

// findCursorLocal is the program of the Cursor Private Inference among the
// apps in roots, else the first of installs (folders it was installed in,
// as Windows' list of installed programs gives them, which may be any
// folder the user picked in its installer).
func findCursorLocal(roots []string, installs ...string) string {
	for _, root := range roots {
		ents, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if exe := cursorLocalAt(filepath.Join(root, e.Name())); exe != "" {
				return exe
			}
		}
	}
	for _, dir := range installs {
		if exe := cursorLocalAt(dir); exe != "" {
			return exe
		}
	}
	return ""
}

// cursorLocalAt is the program of the build installed at dir, "" when dir
// isn't it: one whose product.json names it, a Mac's bundle by its
// Info.plist's CFBundleExecutable, else by the applicationName product.json
// gives (cursor, Cursor.exe); or its AppImage on Linux, by the name it is
// downloaded under.
func cursorLocalAt(dir string) string {
	name := filepath.Base(dir)
	if strings.HasSuffix(name, ".app") {
		res := filepath.Join(dir, "Contents", "Resources", "app")
		if p, ok := cursorLocalProduct(res); ok {
			if exe := plistExecutable(filepath.Join(dir, "Contents", "Info.plist")); exe != "" {
				return filepath.Join(dir, "Contents", "MacOS", exe)
			}
			return filepath.Join(dir, "Contents", "MacOS", p.macExe())
		}
		return ""
	}
	if cursorLocalAppImage(name) && isFile(dir) {
		return dir
	}
	if p, ok := cursorLocalProduct(filepath.Join(dir, "resources", "app")); ok {
		exe := p.exe()
		if runtime.GOOS == "windows" {
			exe = p.NameShort + ".exe"
			if !isFile(filepath.Join(dir, exe)) {
				exe = p.exe() + ".exe"
			}
		}
		return filepath.Join(dir, exe)
	}
	return ""
}

// cursorLocalAppImage says a file's name is the build's AppImage as it is
// downloaded (Cursor_Private_Inference-3.24.9-x86_64.AppImage), which
// regular Cursor's (Cursor-3.24.9-x86_64.AppImage) isn't.
func cursorLocalAppImage(name string) bool {
	n := strings.ToLower(name)
	if !strings.HasSuffix(n, ".appimage") {
		return false
	}
	return strings.HasPrefix(strings.NewReplacer("_", "", "-", "", " ", "").Replace(n), "cursorprivateinference")
}

type cursorProduct struct {
	NameShort       string `json:"nameShort"`
	Version         string `json:"version"`
	ApplicationName string `json:"applicationName"`
}

// exe is the program's name as product.json gives it: Cursor for cursor.
func (p cursorProduct) exe() string {
	n := p.ApplicationName
	if n == "" {
		return "Cursor"
	}
	if runtime.GOOS == "linux" {
		return n
	}
	return p.macExe()
}

// macExe is the program's name in a .app, which is a Mac's on any system.
func (p cursorProduct) macExe() string {
	n := p.ApplicationName
	if n == "" {
		return "Cursor"
	}
	return strings.ToUpper(n[:1]) + n[1:]
}

// cursorLocalProduct reads the product.json in an app's resources, which
// is the build's when it names it.
func cursorLocalProduct(res string) (cursorProduct, bool) {
	var p cursorProduct
	b, err := os.ReadFile(filepath.Join(res, "product.json"))
	if err != nil || json.Unmarshal(b, &p) != nil {
		return p, false
	}
	return p, strings.EqualFold(strings.TrimSpace(p.NameShort), cursorLocalName)
}

// cursorLocalVersion is the version of the build whose program is exe, as
// its product.json says it, or its AppImage's name; "" when neither can be
// read. The file is read again only once it changed: every /api/state asks.
func cursorLocalVersion(exe string) string {
	if exe == "" {
		return ""
	}
	if name := filepath.Base(exe); cursorLocalAppImage(name) {
		return cursorVersionRe.FindString(name)
	}
	dir := filepath.Dir(exe)
	res := filepath.Join(dir, "resources", "app")
	if filepath.Base(dir) == "MacOS" {
		res = filepath.Join(filepath.Dir(dir), "Resources", "app")
	}
	st, err := os.Stat(filepath.Join(res, "product.json"))
	if err != nil {
		return ""
	}
	cursorLocalRead.Lock()
	defer cursorLocalRead.Unlock()
	if cursorLocalRead.res != res || !cursorLocalRead.mod.Equal(st.ModTime()) {
		p, _ := cursorLocalProduct(res)
		cursorLocalRead.res, cursorLocalRead.mod, cursorLocalRead.version = res, st.ModTime(), p.Version
	}
	return cursorLocalRead.version
}

// cursorLocalRead is the version last read, of which product.json.
var cursorLocalRead struct {
	sync.Mutex
	res, version string
	mod          time.Time
}

var cursorVersionRe = lazyre.New(`\d+\.\d+\.\d+`)

// cursorLocalTakes says whether a version of the build takes its endpoint
// from cursorLocalVars: 3.34.23 does, 3.35.4 and later don't (read in both
// builds' own files; #10521). known is false for a version that isn't one.
func cursorLocalTakes(version string) (takes, known bool) {
	var a, b, c int
	if n, _ := fmt.Sscanf(version, "%d.%d.%d", &a, &b, &c); n != 3 {
		return false, false
	}
	return slices.Compare([]int{a, b, c}, []int{3, 35, 4}) < 0, true
}

var plistExeRe = lazyre.New(`<key>CFBundleExecutable</key>\s*<string>([^<]+)</string>`)

// plistExecutable is CFBundleExecutable of an XML Info.plist, "" when it
// can't be read.
func plistExecutable(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	if m := plistExeRe.FindSubmatch(b); m != nil {
		return strings.TrimSpace(string(m[1]))
	}
	return ""
}

// CursorLocalLaunch is the command that starts the build at app on the
// gateway at gw, in the shell of this system. Started so, from a shell,
// the app has the variables; opened from the Dock or Finder it has only
// the login shell's.
func CursorLocalLaunch(app, gw string) string {
	return cursorLocalLaunchIn(app, gw, agentKeyAt(CursorLocalID, gw), runtime.GOOS == "windows")
}

// cursorLocalLaunchIn is CursorLocalLaunch with key, in PowerShell or the
// user's own shell.
func cursorLocalLaunchIn(app, gw, key string, powershell bool) string {
	set := envLine([]string{"CURSOR_LOCAL_AGENT_BASE_URL=" + gw + "/v1", "CURSOR_LOCAL_AGENT_API_KEY=" + key}, powershell)
	if powershell {
		return set + "& " + proc.PowerShellQuote(app)
	}
	return set + proc.ShellQuote(app)
}

// cursorLocalVars are the variables the build reads its endpoint from.
var cursorLocalVars = []string{"CURSOR_LOCAL_AGENT_BASE_URL", "CURSOR_LOCAL_AGENT_API_KEY"}

// cursorLocalEnv is what they are set to for the gateway at gw.
func cursorLocalEnv(gw string) map[string]string {
	return map[string]string{cursorLocalVars[0]: gw + "/v1", cursorLocalVars[1]: agentKeyAt(CursorLocalID, gw)}
}

// cursorLocalUses says whether the build installed uses the gateway when
// magpie sets the variables: by its version, or by the user's own config
// (cursorLocalOwn, which takes ask). known is false when its version can't
// be read, and when it isn't installed.
func cursorLocalUses(ask bool) (uses, known bool) {
	app := cursorLocalApp()
	if app == "" {
		return false, false
	}
	takes, known := cursorLocalTakes(cursorLocalVersion(app))
	return takes || cursorLocalOwn(ask), known
}

// cursorLocalMark is magpie's own note that the row is on, with the values
// it set for the user: the Mac forgets launchctl's at a restart, and magpie
// sets them again when it starts (KeepCursorLocalEnv). It is empty while
// the build installed doesn't use them, and none are set.
func cursorLocalMark() string { return filepath.Join(appdir.Config(), "cursor-local.env") }

func cursorLocalWired() bool { return isFile(cursorLocalMark()) }

// cursorLocalNoted is what the note says magpie set; on is whether there
// is one.
func cursorLocalNoted() (set map[string]string, on bool, err error) {
	b, err := os.ReadFile(cursorLocalMark())
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	set = map[string]string{}
	for l := range strings.Lines(string(b)) {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), "="); ok && v != "" && slices.Contains(cursorLocalVars, k) {
			set[k] = v
		}
	}
	return set, true, nil
}

// cursorLocalNote writes the note.
func cursorLocalNote(set map[string]string) error {
	var b strings.Builder
	for _, k := range cursorLocalVars {
		if v := set[k]; v != "" {
			b.WriteString(k + "=" + v + "\n")
		}
	}
	if err := os.MkdirAll(filepath.Dir(cursorLocalMark()), 0o700); err != nil {
		return err
	}
	return os.WriteFile(cursorLocalMark(), []byte(b.String()), 0o600)
}

// cursorLocalUserEnv sets the variables given a value for the user's apps
// started from now on, clears those given an empty one, and leaves one it
// isn't given. The system's own (cursorlocal_env_*.go), a var so tests set
// nothing outside their folder.
var cursorLocalUserEnv = setUserEnv

// cursorLocalUserHas is what the user's apps are given for the variables
// now, one that isn't set left out; a var as cursorLocalUserEnv is.
var cursorLocalUserHas = userEnvNow

// cursorLocalSetEnv is cursorLocalUserEnv, but for the disconnect
// preview's process: the user's own session (launchd's, the registry's)
// isn't in its copy, so it is left as it is (disconnectDryRun).
func cursorLocalSetEnv(env map[string]string) error {
	if disconnectDryRun.Load() {
		return nil
	}
	return cursorLocalUserEnv(env)
}

// cursorLocalMu is held while the variables and the note change together.
var cursorLocalMu sync.Mutex

// cursorLocalFailed is when cursorLocalCheck last couldn't change them,
// tried again after a minute; under cursorLocalMu.
var cursorLocalFailed time.Time

// cursorLocalOn turns the row on or off. On, it sets the variables for the
// gateway and notes them, or, for a build that doesn't use them, clears
// what magpie set; with a version that can't be read (its app halfway
// through an update) they are left cleared if they were. Off clears what
// magpie set.
func cursorLocalOn(on bool) error {
	cursorLocalMu.Lock()
	defer cursorLocalMu.Unlock()
	if !on {
		if err := cursorLocalClear(); err != nil {
			return err
		}
		if err := os.Remove(cursorLocalMark()); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if uses, known := cursorLocalUses(true); !uses {
		if known {
			return cursorLocalOff()
		}
		if set, was, err := cursorLocalNoted(); err == nil && was && len(set) == 0 {
			return nil
		}
	}
	return cursorLocalSet()
}

// cursorLocalSet sets the variables and notes them; cursorLocalOff clears
// them and leaves the row on. Both under cursorLocalMu.
func cursorLocalSet() error {
	env := cursorLocalEnv(gateway.URL())
	if err := cursorLocalSetEnv(env); err != nil {
		return err
	}
	return cursorLocalNote(env)
}

func cursorLocalOff() error {
	if err := cursorLocalClear(); err != nil {
		return err
	}
	return cursorLocalNote(nil)
}

// cursorLocalClear clears the variables that still have the value magpie
// set, by its note: one the user has changed since is theirs. When what is
// set can't be read nothing is cleared, and the note is kept to go by the
// next time.
func cursorLocalClear() error {
	if disconnectDryRun.Load() {
		return nil
	}
	set, _, err := cursorLocalNoted()
	if err != nil {
		return err
	}
	env := map[string]string{}
	if len(set) > 0 {
		has, err := cursorLocalUserHas()
		if err != nil {
			return err
		}
		for k, v := range set {
			if has[k] == v {
				env[k] = ""
			}
		}
	}
	return cursorLocalSetEnv(env)
}

// cursorLocalCheck has the variables follow the build installed while the
// row is on: the app updates itself, and an older one may be put back. It
// changes them only as the build goes from using them to not, or back, so
// it is cheap to ask on every read of the row, which passes it by while
// another change is being made.
func cursorLocalCheck() {
	if disconnectDryRun.Load() || !cursorLocalWired() || !cursorLocalMu.TryLock() {
		return
	}
	defer cursorLocalMu.Unlock()
	if time.Since(cursorLocalFailed) < time.Minute {
		return
	}
	set, on, err := cursorLocalNoted()
	uses, known := cursorLocalUses(false)
	if err != nil || !on || !uses && !known || uses == (len(set) > 0) {
		return
	}
	if uses {
		err = cursorLocalSet()
	} else if uses, _ = cursorLocalUses(true); !uses {
		err = cursorLocalOff()
	}
	if err != nil {
		cursorLocalFailed = time.Now()
		log.Printf("%s: having its variables follow its version: %v", cursorLocalName, err)
	}
}

// cursorLocalEvery is how often the build installed is looked at while the
// gateway is served; a var for the tests.
var cursorLocalEvery = time.Minute

// KeepCursorLocalEnv sets the variables again when the gateway is served,
// with its address now, while Cursor Private Inference is connected: the
// Mac's launchctl ones are gone after a restart, and the port may have
// changed. The app takes them when it is next opened. Until ctx ends it
// has them follow the build installed (cursorLocalCheck).
func KeepCursorLocalEnv(ctx context.Context) {
	cursorLocalAgain()
	for {
		select {
		case <-ctx.Done():
			return
		case <-beat.Next(cursorLocalEvery):
			cursorLocalCheck()
		}
	}
}

// cursorLocalAgain sets the variables anew while the row is on, for the
// gateway's address and key now.
func cursorLocalAgain() {
	if !cursorLocalWired() {
		return
	}
	if err := cursorLocalOn(true); err != nil {
		log.Printf("%s: setting CURSOR_LOCAL_AGENT_BASE_URL again: %v", cursorLocalName, err)
	}
}

func cursorLocal() *Agent {
	return &Agent{
		ID: CursorLocalID, Name: cursorLocalName, Icon: "cursor", Aliases: []string{"cursor-private-inference"}, NoNames: true,
		// its model picker lists the gateway's /models as its key is shown
		// them, which the row's Models button picks
		ListsModels: true,
		detect:      func() bool { return cursorLocalApp() != "" },
		Launch: func() string {
			app := cursorLocalApp()
			if app == "" {
				return ""
			}
			if uses, known := cursorLocalUses(false); known && !uses {
				return "" // nothing to start it with: it uses neither
			}
			return CursorLocalLaunch(app, gateway.URL())
		},
		Fields: []Field{{
			Key: "provider", Label: "provider", Wire: true,
			Get: func() string {
				if cursorLocalWired() {
					return magpieID
				}
				return ""
			},
			Set: func(v string) error { return cursorLocalOn(v != "") },
			Options: func(map[string]string) []Option {
				o := Option{Value: magpieID, Label: "magpie", Icon: "magpie"}
				if uses, known := cursorLocalUses(false); uses || !known {
					o.Note = "CURSOR_LOCAL_AGENT_BASE_URL and _API_KEY set for your user, which only this build reads (quit it and open it again)"
				}
				return []Option{o}
			},
		}, {
			// how hard its models reason, which neither its environment nor,
			// for most models, its app can say (#1003): the gateway asks
			// its requests for it (provider.AgentEffort)
			Key: "effort", Label: "effort",
			Get: func() string { return provider.AgentEffort(CursorLocalID) },
			Set: func(v string) error { return provider.SetAgentEffort(CursorLocalID, v) },
			Options: func(map[string]string) []Option {
				if !cursorLocalWired() {
					return nil
				}
				return pickedEfforts(CursorLocalID)
			},
		}},
		// 3.35.4 and later take no endpoint from them, and Cursor's server turns
		// away an account whose team has no Private Inference of Cursor's:
		// said on the row, connected or not, never worked round (#10521,
		// CyberBenQG on X). A version that can't be read is told it too,
		// since the words name the versions they are about; one the user's
		// own config sends to the gateway isn't. The row being read is when
		// an app that updated itself is seen first (cursorLocalCheck).
		Limit: func() string {
			if cursorLocalApp() == "" {
				return ""
			}
			cursorLocalCheck()
			if uses, _ := cursorLocalUses(false); uses {
				return ""
			}
			return string(noticeCursorLocalLimit)
		},
		Notice: func() string {
			if uses, known := cursorLocalUses(false); known && !uses {
				return string(noticeCursorLocalLimit)
			}
			return noticeCursorLocal.say("agent", cursorLocalName, "url", gateway.URL()+"/v1", "key", agentKey(CursorLocalID))
		},
	}
}

// pickedEfforts are the levels an agent's effort picked in magpie
// (provider.AgentEffort: Cursor Private Inference, Antigravity, agy) is picked
// among: the default, its requests going as it asks, then every level a
// model its list shows has (low, medium and high for models that reason
// with levels unknown). None when no model it lists reasons.
func pickedEfforts(agent string) []Option {
	shown, _ := provider.CatalogFor(agent)
	has, reasons := map[string]bool{}, false
	for _, e := range shown {
		reasons = reasons || e.Reasoning
		for _, l := range e.Efforts {
			has[l] = true
		}
	}
	levels := slices.DeleteFunc(slices.Clone(provider.MemberEfforts), func(l string) bool { return !has[l] })
	if len(levels) == 0 && reasons {
		levels = []string{"low", "medium", "high"}
	}
	if len(levels) == 0 {
		return nil
	}
	return append([]Option{{Value: ""}}, static(levels...)...)
}

// what Cursor Private Inference says after a change (notice.go)
var noticeCursorLocal = newNotice("{agent} reads magpie's gateway from CURSOR_LOCAL_AGENT_BASE_URL and CURSOR_LOCAL_AGENT_API_KEY, now set for your user: quit it (the app, not only its window) and open it again, as it keeps the model list it was first given until it quits. A base URL or API key set in its Open configuration or a model's settings comes first, so leave both empty (or set the base URL to {url} and the key to {key}).")

// what its row says of a version that takes no endpoint from the variables
var noticeCursorLocalLimit = newNotice("Cursor 3.35.4 and later no longer uses magpie's gateway; 3.34.23 still does.")
