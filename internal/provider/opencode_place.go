package provider

import (
	"container/list"
	"crypto/sha1"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/lazyre"
)

var (
	// a drive's or a share's; every other absolute path starts with /
	windowsPath = lazyre.New(`^(?:[A-Za-z]:[\\/]|\\\\)`)
	windowsHome = lazyre.New(`(?i)^[a-z]:[\\/]Users[\\/][^\\/]+`)
	macPath     = lazyre.New(`^/(?:Users|Volumes|private)/`)
)

// OpenCodePlace is where an agent on another computer works, as far as it
// says: its folder, whether that is in a git repository ("yes", "no") and
// its system (SystemSaid), each "" when it doesn't say. A request from
// another computer is always told its own folder and system: nothing of it
// is looked up on this one.
//
// OpenCode names all of them in every request (OpenCodeEnvironment), so
// what the agent leaves out is said as OpenCode says it where it knows no
// more: the top of the disk for a folder, "no" for a repository, the system
// the folder's path is of (Linux for any that isn't Windows' or a Mac's),
// and that system's own temporary folder. A folder said from ~, or from
// one not said, is none said: only the agent's computer knows where it is.
type OpenCodePlace struct{ Dir, Git, System string }

// platform is the system as Node names it, which OpenCode says.
func (at OpenCodePlace) platform() string {
	switch {
	case at.System != "":
		return at.System
	case windowsPath.MatchString(at.Dir):
		return "win32"
	case macPath.MatchString(at.Dir):
		return "darwin"
	}
	return "linux"
}

func (at OpenCodePlace) dir() string {
	switch {
	case strings.HasPrefix(at.Dir, "/"), windowsPath.MatchString(at.Dir):
		return at.Dir
	case at.platform() == "win32":
		return `C:\`
	}
	return "/"
}

// temp is OpenCode's folder in the system's temporary one: on Windows the
// user's when the folder is under theirs.
func (at OpenCodePlace) temp() string {
	switch at.platform() {
	case "darwin":
		return "/private/tmp/opencode"
	case "win32":
		if m := windowsHome.FindString(at.Dir); m != "" {
			return strings.ReplaceAll(m, "/", `\`) + `\AppData\Local\Temp\opencode`
		}
		return `C:\Windows\Temp\opencode`
	}
	return "/tmp/opencode"
}

// environment is OpenCodeEnvironment for it.
func (at OpenCodePlace) environment() string {
	git := "no"
	if at.Git == "yes" {
		git = "yes"
	}
	return openCodeEnvironment(at.dir(), at.dir(), git, at.platform(), at.temp())
}

// project is OpenCodeProject for it: the folder's, as a repository's
// remote isn't said.
func (at OpenCodePlace) project() string {
	sum := sha1.Sum([]byte("directory:" + at.dir()))
	return hex.EncodeToString(sum[:])
}

// OpenCodePromptAt is OpenCodePrompt for an agent on another computer.
func (p *Provider) OpenCodePromptAt(model string, at OpenCodePlace, now time.Time) string {
	return p.openCodePrompt(model, at.environment(), now)
}

// OpenCodeClientAt is OpenCodeClient for an agent on another computer. A
// session's project is the one its first request had, as OpenCode's is: an
// agent may name its folder in some of a conversation's requests only.
func OpenCodeClientAt(h http.Header, session, parent string, at OpenCodePlace) {
	openCodeClient(h, session, parent, at.project())
	h.Set("x-opencode-project", openCodeProjectKept(h.Get("x-session-affinity"), h.Get("x-opencode-project")))
}

// openCodeProjects is the project of each session asked for an agent on
// another computer, the last openCodeKeep sessions'. A child session's is
// its parent's.
var openCodeProjects = struct {
	sync.Mutex
	of    map[string]*list.Element // session → its element in order
	order *list.List               // of openCodeKept (seed: session, id: project)
}{of: map[string]*list.Element{}, order: list.New()}

// openCodeProjectKept is session's project: project the first time.
func openCodeProjectKept(session, project string) string {
	openCodeProjects.Lock()
	defer openCodeProjects.Unlock()
	if e, ok := openCodeProjects.of[session]; ok {
		openCodeProjects.order.MoveToBack(e)
		return e.Value.(openCodeKept).id
	}
	if openCodeProjects.order.Len() >= openCodeKeep {
		oldest := openCodeProjects.order.Front()
		openCodeProjects.order.Remove(oldest)
		delete(openCodeProjects.of, oldest.Value.(openCodeKept).seed)
	}
	openCodeProjects.of[session] = openCodeProjects.order.PushBack(openCodeKept{session, project})
	return project
}
