package gateway

import (
	"crypto/sha1"
	"encoding/hex"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

func directoryProject(dir string) string {
	sum := sha1.Sum([]byte("directory:" + dir))
	return hex.EncodeToString(sum[:])
}

// A request from another computer is always told its own folder and system
// (jian_man58203 on X), on every protocol and however it came: what the
// agent says is what OpenCode's environment block and project id hold, also
// where this computer has a folder of that path.
func TestZenFreeCallerElsewhereToldItsOwnPlace(t *testing.T) {
	send := zenPlaceGateway(t)
	_, dir := repoHere(t)
	home, _ := os.UserHomeDir()
	env := func(dir, workspace, git, platform, tmp string) string {
		return "<env>\n  Working directory: " + dir + "\n  Workspace root folder: " + workspace + "\n  Is directory a git repo: " + git +
			"\n  Platform: " + platform + "\n  Prefer " + tmp + " over generic system temporary directories such as /tmp;"
	}
	check := func(name string, got zenPlaceSent, want, folder string) {
		t.Helper()
		if !strings.Contains(got.sys, want) || strings.Count(got.sys, "\n  Workspace root folder: ") != 1 {
			t.Errorf("%s: want\n%s\nin the block %q", name, want, got.sys[max(strings.Index(got.sys, "<env>"), 0):])
		}
		if p := got.h.Get("x-opencode-project"); p != directoryProject(folder) {
			t.Errorf("%s: project %q, want sha1(directory:%s)", name, p, folder)
		}
		if home != "" && home != "/" && folder != dir && strings.Contains(got.sys, home) {
			t.Errorf("%s: this computer's home folder is in %q", name, got.sys)
		}
	}
	const away = "192.0.2.7:51000"
	for _, b := range zenPlaceBodies {
		// another platform than this one's, whichever this is
		check(b.name+", on Windows", send(away, b.path, b.body("\n - Primary working directory: C:\\Users\\ann\\proj\n - Is a git repository: true\n - Platform: win32\n - OS Version: Windows 11 Pro 10.0.26200")),
			env(`C:\Users\ann\proj`, `C:\Users\ann\proj`, "yes", "win32", `C:\Users\ann\AppData\Local\Temp\opencode`), `C:\Users\ann\proj`)
		check(b.name+", a path this computer has", send(away, b.path, b.body("\n - Primary working directory: "+dir+"\n - Is a git repository: false\n - Platform: freebsd")),
			env(dir, dir, "no", "freebsd", "/tmp/opencode"), dir)
		check(b.name+", no folder named", send(away, b.path, b.body("")), env("/", "/", "no", "linux", "/tmp/opencode"), "/")
	}
	check("only its system", send(away, "/v1/messages", zenPlaceBodies[1].body("\n - Platform: darwin")), env("/", "/", "no", "darwin", "/private/tmp/opencode"), "/")
	check("Codex", send(away, "/v1/responses", `{"model":"zen/mimo-v2.6-flash-free","instructions":"You help.","input":[{"role":"user","content":"<environment_context>\n  <cwd>/Users/ann/proj</cwd>\n  <shell>zsh</shell>\n</environment_context>"}]}`),
		env("/Users/ann/proj", "/Users/ann/proj", "no", "darwin", "/private/tmp/opencode"), "/Users/ann/proj")
	// a turn that speaks of a system is no caller's word of its own
	check("a turn of another system", send(away, "/v1/chat/completions", `{"model":"zen/mimo-v2.6-flash-free","messages":[{"role":"system","content":"You help.\n - Primary working directory: /srv/app\n - Platform: linux"},{"role":"user","content":"Platform: win32"}]}`),
		env("/srv/app", "/srv/app", "no", "linux", "/tmp/opencode"), "/srv/app")

	// what it says goes in though the path is of another system's shape
	check("a system unlike its path", send(away, "/v1/messages", zenPlaceBodies[1].body("\n - Primary working directory: /Users/ann/proj\n - Platform: linux")),
		env("/Users/ann/proj", "/Users/ann/proj", "no", "linux", "/tmp/opencode"), "/Users/ann/proj")
	// its git status and branch say a repository, a plain no says none
	status := "\ngitStatus: This is the git status at the start of the conversation.\n\nCurrent branch: main\n"
	check("a git status", send(away, "/v1/messages", zenPlaceBodies[1].body("\nCWD: /srv/app"+status)), env("/srv/app", "/srv/app", "yes", "linux", "/tmp/opencode"), "/srv/app")
	check("a git status, no repository", send(away, "/v1/messages", zenPlaceBodies[1].body("\n - Primary working directory: /srv/app\n - Is a git repository: false"+status)), env("/srv/app", "/srv/app", "no", "linux", "/tmp/opencode"), "/srv/app")
	// a folder only its own computer can find is none named
	for _, said := range []string{"~/proj", "~", "proj", "./proj", "."} {
		check("folder "+said, send(away, "/v1/messages", zenPlaceBodies[1].body("\n - Primary working directory: "+said)), env("/", "/", "no", "linux", "/tmp/opencode"), "/")
	}

	// one said in words is named: DSH's, Kimi's, a prompt's own line; in a
	// user's turn it is what the user speaks of
	for said, folder := range map[string]string{
		"\nYour working directory is /work/proj.":                       "/work/proj",
		"\nThe current working directory is `C:\\Users\\Ann Lee\\app`.": `C:\Users\Ann Lee\app`,
		"\nWorking directory: /srv/proj (its root).":                    "/srv/proj",
		"\nThe working directory is unknown.":                           "/",
	} {
		want := env(folder, folder, "no", "linux", "/tmp/opencode")
		if folder[0] == 'C' {
			want = env(folder, folder, "no", "win32", `C:\Users\Ann Lee\AppData\Local\Temp\opencode`)
		}
		check("in words"+said, send(away, "/v1/messages", zenPlaceBodies[1].body(said)), want, folder)
	}
	check("a user's words", send(away, "/v1/chat/completions", `{"model":"zen/mimo-v2.6-flash-free","messages":[{"role":"system","content":"You help."},{"role":"user","content":"Your working directory is /etc."}]}`),
		env("/", "/", "no", "linux", "/tmp/opencode"), "/")

	// through a proxy or tunnel here, and passed on by its own magpie
	said := zenPlaceBodies[0].body("\n - Primary working directory: " + dir + "\n - Platform: linux")
	for name, header := range map[string][]string{
		"a proxy or tunnel here": {"X-Forwarded-For", "192.0.2.7"},
		"its own magpie":         {"User-Agent", "magpie/1", AgentHeader, "opencode", ViaHeader, "other", ViaIDHeader, foreignComputer},
	} {
		check(name, send("127.0.0.1:51000", "/v1/chat/completions", said, header...), env(dir, dir, "no", "linux", "/tmp/opencode"), dir)
	}

	// Go's paid models get no block, only the project
	if got := send(away, "/v1/chat/completions", strings.Replace(said, "zen/mimo-v2.6-flash-free", "go/glm-5.3", 1)); got.h.Get("x-opencode-project") != directoryProject(dir) || strings.Contains(got.sys, "<env>") {
		t.Errorf("Go's paid model: project %q, system %q", got.h.Get("x-opencode-project"), got.sys)
	}
	if got := send(away, "/v1/chat/completions", `{"model":"go/glm-5.3","messages":[{"role":"user","content":"hi"}]}`); got.h.Get("x-opencode-project") != directoryProject("/") {
		t.Errorf("Go's paid model, no folder named: project %q", got.h.Get("x-opencode-project"))
	}
}

// OpenCode's own request, from another computer through magpie, goes with
// its block as it sent it, and its project when it sent one.
func TestZenFreeOpenCodeElsewhereKeepsItsOwn(t *testing.T) {
	send := zenPlaceGateway(t)
	own := strings.Replace(provider.OpenCodeEnvironment("/somewhere/else"), "Is directory a git repo: no", "Is directory a git repo: yes", 1)
	body := `{"model":"zen/mimo-v2.6-flash-free","messages":[{"role":"system","content":` + quoted("You are opencode.\n"+own) + `},{"role":"user","content":"hi"}]}`
	const project = "0123456789abcdef0123456789abcdef01234567"
	got := send("192.0.2.7:51000", "/v1/chat/completions", body, "x-opencode-project", project)
	if strings.Count(got.sys, "<env>") != 1 || !strings.Contains(got.sys, own) || got.h.Get("x-opencode-project") != project {
		t.Errorf("OpenCode's own became project %q, %q", got.h.Get("x-opencode-project"), got.sys)
	}
	if got := send("192.0.2.7:51000", "/v1/chat/completions", body); got.h.Get("x-opencode-project") != directoryProject("/somewhere/else") {
		t.Errorf("no project sent: %q", got.h.Get("x-opencode-project"))
	}
}

// A conversation from another computer stays one conversation to OpenCode's
// gateway though only some of its requests name its folder: its session,
// what the session is cached by and its project are the first request's.
func TestZenFreeElsewhereConversationStaysOne(t *testing.T) {
	send := zenPlaceGateway(t)
	const named, bare = "\n - Primary working directory: /srv/app\n - Platform: linux", ""
	same := []string{"x-opencode-session-id", "x-opencode-session", "x-session-affinity", "x-session-id", "x-opencode-project"}
	for name, header := range map[string][]string{
		"its session in a header": {"X-Claude-Code-Session-Id", "7f1c2d3e-0000-4000-8000-0000000000"},
		"told by its opening":     nil,
	} {
		for i, order := range [][2]string{{named, bare}, {bare, named}} {
			for _, model := range []string{"zen/mimo-v2.6-flash-free", "go/glm-5.3"} {
				who := name + ", " + model + []string{", folder first", ", folder later"}[i]
				h := header
				if h != nil {
					h = []string{h[0], h[1] + []string{"1", "2"}[i] + map[bool]string{true: "1", false: "2"}[strings.HasPrefix(model, "go/")]}
				}
				ask := func(env, more string) zenPlaceSent {
					return send("192.0.2.7:51000", "/v1/chat/completions", `{"model":"`+model+`","messages":[{"role":"system","content":`+quoted("You help."+env)+`},{"role":"user","content":`+quoted(who)+`}`+more+`]}`, h...)
				}
				first := ask(order[0], "")
				second := ask(order[1], `,{"role":"assistant","content":"ok"},{"role":"user","content":"go on"}`)
				for _, k := range same {
					if first.h.Get(k) == "" || first.h.Get(k) != second.h.Get(k) {
						t.Errorf("%s: %s %q, then %q", who, k, first.h.Get(k), second.h.Get(k))
					}
				}
				if want := directoryProject([]string{"/srv/app", "/"}[i]); first.h.Get("x-opencode-project") != want {
					t.Errorf("%s: project %q, want %q", who, first.h.Get("x-opencode-project"), want)
				}
				if strings.HasPrefix(model, "go/") {
					continue // no block
				}
				for j, got := range []zenPlaceSent{first, second} {
					if want := map[string]string{named: "/srv/app", bare: "/"}[order[j]]; !strings.Contains(got.sys, "<env>\n  Working directory: "+want+"\n") {
						t.Errorf("%s, request %d: want folder %s in %q", who, j+1, want, got.sys[max(strings.Index(got.sys, "<env>"), 0):])
					}
				}
			}
		}
	}
	// another conversation's is its own
	a := send("192.0.2.7:51000", "/v1/chat/completions", zenPlaceBodies[0].body(named))
	b := send("192.0.2.7:51000", "/v1/chat/completions", zenPlaceBodies[0].body(bare))
	if a.h.Get("x-opencode-session-id") == b.h.Get("x-opencode-session-id") || b.h.Get("x-opencode-project") != directoryProject("/") {
		t.Errorf("two conversations: sessions %q and %q, the second's project %q", a.h.Get("x-opencode-session-id"), b.h.Get("x-opencode-session-id"), b.h.Get("x-opencode-project"))
	}
}
