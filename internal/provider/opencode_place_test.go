package provider

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A request from another computer is always told its own folder and system
// (jian_man58203 on X): OpenCode's environment block and project id for an
// agent on another computer hold what it says, and what it leaves out is
// said as OpenCode says it where it knows no more.
func TestOpenCodePlaceIsTheCallers(t *testing.T) {
	c := loadOpenCodeChat(t)
	block := func(dir, git, platform, tmp string) string {
		s := strings.ReplaceAll(c.Environment, "/Users/yetone/runs/zencap244/home/work", dir)
		s = strings.Replace(s, "git repo: no", "git repo: "+git, 1)
		s = strings.Replace(s, "Platform: darwin", "Platform: "+platform, 1)
		return strings.Replace(s, "/private/tmp/opencode", tmp, 1)
	}
	// a repository here, of the same path: not the caller's
	here := filepath.Join(t.TempDir(), "proj")
	if err := os.MkdirAll(filepath.Join(here, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(here, ".git", "config"), []byte("[remote \"origin\"]\n\turl = https://example.test/a/b.git\n"), 0o644)
	sub := filepath.Join(here, "src")
	os.MkdirAll(sub, 0o755)

	const mac, win = "/private/tmp/opencode", `C:\Users\ann\AppData\Local\Temp\opencode`
	for _, x := range []struct {
		name                    string
		at                      OpenCodePlace
		dir, git, platform, tmp string
	}{
		{"all said", OpenCodePlace{"/srv/app", "yes", "linux"}, "/srv/app", "yes", "linux", "/tmp/opencode"},
		{"not in a repository", OpenCodePlace{"/srv/app", "no", "linux"}, "/srv/app", "no", "linux", "/tmp/opencode"},
		{"a Mac", OpenCodePlace{"/Users/ann/app", "", ""}, "/Users/ann/app", "no", "darwin", mac},
		{"a Mac's other disk", OpenCodePlace{"/Volumes/Disk/app", "", ""}, "/Volumes/Disk/app", "no", "darwin", mac},
		{"a Mac, said", OpenCodePlace{"/opt/app", "", "darwin"}, "/opt/app", "no", "darwin", mac},
		{"Linux", OpenCodePlace{"/home/ann/app", "", ""}, "/home/ann/app", "no", "linux", "/tmp/opencode"},
		{"Windows", OpenCodePlace{`C:\Users\ann\app`, "", ""}, `C:\Users\ann\app`, "no", "win32", win},
		{"Windows, as pi writes it", OpenCodePlace{"C:/Users/ann/app", "", ""}, "C:/Users/ann/app", "no", "win32", win},
		{"Windows, not the user's", OpenCodePlace{`D:\app`, "yes", "win32"}, `D:\app`, "yes", "win32", `C:\Windows\Temp\opencode`},
		{"Windows, a share", OpenCodePlace{`\\nas\app`, "", ""}, `\\nas\app`, "no", "win32", `C:\Windows\Temp\opencode`},
		{"a system of its own", OpenCodePlace{"/usr/home/ann", "", "freebsd"}, "/usr/home/ann", "no", "freebsd", "/tmp/opencode"},
		{"nothing said", OpenCodePlace{}, "/", "no", "linux", "/tmp/opencode"},
		{"Linux, root's", OpenCodePlace{"/root/app", "", ""}, "/root/app", "no", "linux", "/tmp/opencode"},
		{"WSL", OpenCodePlace{"/mnt/c/Users/ann/app", "", ""}, "/mnt/c/Users/ann/app", "no", "linux", "/tmp/opencode"},
		{"a system unlike its path", OpenCodePlace{"/Users/ann/app", "", "linux"}, "/Users/ann/app", "no", "linux", "/tmp/opencode"},
		{"Windows, a path in its Linux", OpenCodePlace{"/home/ann/app", "", "win32"}, "/home/ann/app", "no", "win32", `C:\Windows\Temp\opencode`},
		{"the top", OpenCodePlace{"/", "", "win32"}, "/", "no", "win32", `C:\Windows\Temp\opencode`},
		{"under its home", OpenCodePlace{"~/app", "", ""}, "/", "no", "linux", "/tmp/opencode"},
		{"its home, a Mac", OpenCodePlace{"~", "", "darwin"}, "/", "no", "darwin", mac},
		{"relative", OpenCodePlace{"app", "", ""}, "/", "no", "linux", "/tmp/opencode"},
		{"relative, Windows", OpenCodePlace{`app\src`, "", "win32"}, `C:\`, "no", "win32", `C:\Windows\Temp\opencode`},
		{"only its system, a Mac", OpenCodePlace{System: "darwin"}, "/", "no", "darwin", mac},
		{"only its system, Windows", OpenCodePlace{System: "win32"}, `C:\`, "no", "win32", `C:\Windows\Temp\opencode`},
		{"a path that is a repository here", OpenCodePlace{sub, "no", "linux"}, sub, "no", "linux", "/tmp/opencode"},
	} {
		want := block(x.dir, x.git, x.platform, x.tmp)
		if got := x.at.environment(); got != want {
			t.Errorf("%s: block\n%s\nwant\n%s", x.name, got, want)
		}
		h := http.Header{}
		OpenCodeClientAt(h, "place "+x.name, "", x.at)
		if got := h.Get("x-opencode-project"); got != sha1Hex("directory:"+x.dir) {
			t.Errorf("%s: project %q, want sha1(directory:%s)", x.name, got, x.dir)
		}
		// everything else as for an agent here
		own := http.Header{}
		OpenCodeClient(own, "place "+x.name, "", "")
		for k := range own {
			switch k {
			case "X-Opencode-Project", "B3", "Traceparent": // a span each
				continue
			}
			if h.Get(k) != own.Get(k) {
				t.Errorf("%s: %s %q, want %q", x.name, k, h.Get(k), own.Get(k))
			}
		}
		if len(h) != len(own) {
			t.Errorf("%s: headers %v, want those of %v", x.name, h, own)
		}
		day := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
		p := Provider{ID: "zen", Chat: "https://opencode.ai/zen/v1"}
		if got, want := p.OpenCodePromptAt("m-free", x.at, day), strings.Replace(p.OpenCodePrompt("m-free", "", day), OpenCodeEnvironment(""), want, 1); got != want {
			t.Errorf("%s: prompt\n%s\nwant\n%s", x.name, got, want)
		}
	}
}

// A session's project is the first its requests had, and a subagent's is
// its conversation's; an agent here is asked as it was, each request's own.
func TestOpenCodeProjectStaysTheSessions(t *testing.T) {
	ask := func(session, parent, dir string) string {
		h := http.Header{}
		OpenCodeClientAt(h, session, parent, OpenCodePlace{Dir: dir})
		return h.Get("x-opencode-project")
	}
	app, top := sha1Hex("directory:/srv/app"), sha1Hex("directory:/")
	for i, x := range []struct{ session, parent, dir, want string }{
		{"stays 1", "", "/srv/app", app},
		{"stays 1", "", "", app},
		{"stays 1", "", "/srv/other", app},
		{"stays 1's agent", "stays 1", "", app},
		{"stays 2", "", "", top},
		{"stays 2", "", "/srv/app", top},
		{"stays 3's agent", "stays 3", "/srv/app", app},
		{"stays 3", "", "", app},
	} {
		if got := ask(x.session, x.parent, x.dir); got != x.want {
			t.Errorf("%d: %+v: project %q", i, x, got)
		}
	}
	h := http.Header{}
	OpenCodeClient(h, "stays 1", "", "/srv/here")
	if got := h.Get("x-opencode-project"); got != OpenCodeProject("/srv/here") {
		t.Errorf("an agent here: project %q", got)
	}
	for i := range openCodeKeep + 1 {
		openCodeProjectKept("many "+strconv.Itoa(i), "p")
	}
	openCodeProjects.Lock()
	n, m := openCodeProjects.order.Len(), len(openCodeProjects.of)
	openCodeProjects.Unlock()
	if n != openCodeKeep || m != n {
		t.Errorf("%d projects of %d sessions kept", n, m)
	}
}

func TestBranchSaid(t *testing.T) {
	for text, want := range map[string]bool{
		"": false,
		"gitStatus: This is the git status at the start of the conversation.\n\nCurrent branch: main": true,
		" - Current branch: main": true,
		"Git branch: fix/x":       true,
		"Current branch:\n":       false,
		"Run a git status command to see the current branch: it matters": false,
		"The gitStatus: line is Claude Code's":                           false,
	} {
		if got := BranchSaid(text); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
}

func TestSystemSaid(t *testing.T) {
	for text, want := range map[string]string{
		"": "",
		" - Primary working directory: /x\n - Platform: darwin\n - Shell: zsh\n - OS Version: Darwin 25.2.0": "darwin",
		"<env>\n  Working directory: /x\n  Platform: linux\n</env>":                                          "linux",
		" - Platform: win32\n - Shell: PowerShell\n - OS Version: Windows 11 Pro 10.0.26200":                 "win32",
		" - Platform: freebsd":                                               "freebsd",
		"OS Version: macos\nShell: /bin/zsh":                                 "darwin",
		"* OS Version: Linux 6.6.87.2-microsoft-standard-WSL2":               "linux",
		"Operating System: Windows 11":                                       "win32",
		"OS: Ubuntu 24.04":                                                   "linux",
		"- Platform: Windows builds are made on the box\n - Platform: linux": "linux",
		" - Platform: linux\n- Platform: Windows builds are made on the box": "linux",
		" - Platform: darwin\n - Platform: linux":                            "linux", // the last said
		"Platform: any": "",
		"The platform: darwin is what we support, Operating System: Linux too, ok?": "",
	} {
		if got := SystemSaid(text); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}
