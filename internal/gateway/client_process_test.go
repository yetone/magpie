package gateway

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/clientapp"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// processServer is the gateway served as magpie serves it, each
// connection noted (callerConn), naming the process that holds one by
// its pid: "App <pid>", or nothing for the pids in none.
func processServer(t *testing.T, none func(int) bool) (url string, looked func() []int) {
	t.Helper()
	var mu sync.Mutex
	var pids []int
	url = processServerOf(t, func(pid int) (clientapp.App, bool) {
		mu.Lock()
		pids = append(pids, pid)
		mu.Unlock()
		if none != nil && none(pid) {
			return clientapp.App{}, false
		}
		return clientapp.App{Name: fmt.Sprintf("App %d", pid)}, true
	})
	return url, func() []int {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(pids)
	}
}

// processServerOf is processServer naming a process with of. The hooks
// are set before the server starts: a handler reads them on a goroutine
// the server starts, and a caller in another process (curl) gives Go no
// order between a write after Start and that read (a race on CI, 61933dfb62).
func processServerOf(t *testing.T, of func(int) (clientapp.App, bool)) string {
	t.Helper()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`)
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "plan", Name: "Plan", Key: "upstream-secret", Chat: up.URL + "/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	oldConn, oldPid := appOfConn, appOfPid
	appOfConn = lookUpConn
	appOfPid = of
	t.Cleanup(func() { appOfConn, appOfPid = oldConn, oldPid })
	srv := httptest.NewUnstartedServer(New().Handler())
	srv.Config.ConnContext = callerConn
	srv.Start()
	t.Cleanup(srv.Close)
	return srv.URL
}

// curl runs curl, a process of its own, posting a chat request to each
// path given over one connection, with the headers given.
func curl(t *testing.T, url string, n int, hdr ...string) int {
	t.Helper()
	bin, err := exec.LookPath("curl")
	if err != nil {
		t.Skip("no curl to call from a process of its own")
	}
	args := []string{"-sS", "--noproxy", "*", "-w", "%{http_code} ", "-H", "Authorization: Bearer " + Token, "-H", "Content-Type: application/json", "--data", chatReq}
	for _, h := range hdr {
		args = append(args, "-H", h)
	}
	for range n {
		args = append(args, "-o", nullDev(), url+"/v1/chat/completions")
	}
	cmd := exec.Command(bin, args...)
	out, err := cmd.Output()
	if err != nil || strings.TrimSpace(string(out)) != strings.TrimSpace(strings.Repeat("200 ", n)) {
		t.Fatalf("curl: %v %s", err, out)
	}
	return cmd.Process.Pid
}

func nullDev() string {
	if runtime.GOOS == "windows" {
		return "NUL"
	}
	return "/dev/null"
}

func agents(since int) []string {
	var got []string
	for _, r := range usage.Load(time.Time{})[since:] {
		got = append(got, r.Agent)
	}
	return got
}

// TJHHHH on Discord: a local app that names itself nowhere in its
// requests is named by the app its process is part of, looked up once a
// connection.
func TestProcessNamesALocalCaller(t *testing.T) {
	fresh(t)
	url, looked := processServer(t, nil)

	pid := curl(t, url, 2) // curl's own User-Agent: a library's
	app := fmt.Sprintf("App-%d", pid)
	if got := agents(0); !slices.Equal(got, []string{app, app}) {
		t.Fatalf("recorded as %q, want %q twice", got, app)
	}
	if got := looked(); !slices.Equal(got, []int{pid}) {
		t.Errorf("looked up %v for two requests on one connection, want [%d] once", got, pid)
	}

	pid = curl(t, url, 1, "User-Agent:") // no User-Agent: "other"
	if got := agents(2); !slices.Equal(got, []string{fmt.Sprintf("App-%d", pid)}) {
		t.Errorf("a call with no User-Agent recorded as %q", got)
	}

	// what the request says of itself comes first: its own product's
	// name, a title
	curl(t, url, 1, "User-Agent: claude-cli/2.1.0 (external, cli)")
	curl(t, url, 1, "User-Agent:", "X-Title: Local Chat")
	if got := agents(3); !slices.Equal(got, []string{"claude-cli", "Local-Chat"}) {
		t.Errorf("recorded as %q, want [claude-cli Local-Chat]", got)
	}
	if n := len(looked()); n != 2 {
		t.Errorf("%d lookups; a call that names itself looks up no process", n)
	}
}

// A process magpie can't name leaves the call as it was; a library the
// user named in a setting keeps its name, so the setting goes on
// matching it.
func TestProcessLeavesWhatItCantName(t *testing.T) {
	fresh(t)
	url, _ := processServer(t, func(int) bool { return true })
	curl(t, url, 1)
	curl(t, url, 1, "User-Agent:")
	if got := agents(0); !slices.Equal(got, []string{"curl", "other"}) {
		t.Fatalf("recorded as %q, want [curl other]", got)
	}

	fresh(t)
	url, _ = processServer(t, nil)
	st := settings.Load()
	st.ClientAgents = map[string]string{"curl": "codex"}
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	curl(t, url, 1)
	if got := agents(0); !slices.Equal(got, []string{"curl"}) {
		t.Errorf("a library the user counts as an agent recorded as %q, want curl", got)
	}
}

func TestUserNames(t *testing.T) {
	fresh(t)
	if userNames("python-httpx") {
		t.Fatal("named with nothing set")
	}
	st := settings.Load()
	st.ClientLooks = map[string]settings.ClientLook{"Python-HTTPX": {Name: "My Script"}}
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	if !userNames("python-httpx") {
		t.Error("a look given to the library doesn't count")
	}
	fresh(t)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"plan/m1"}, Rules: []provider.Rule{
		{Use: "plan/m1", Where: []provider.Cond{{Field: "agent", Op: "is", Value: "claude-code, node"}}},
		{Use: "plan/m1", Agents: []string{"Go-http-client"}},
	}}); err != nil {
		t.Fatal(err)
	}
	if !userNames("node") || !userNames("go-http-client") || userNames("bun") {
		t.Errorf("a routing rule's agents: node %v, go-http-client %v, bun %v", userNames("node"), userNames("go-http-client"), userNames("bun"))
	}
}

type fakeConn struct {
	net.Conn
	local, remote net.Addr
}

func (c fakeConn) LocalAddr() net.Addr  { return c.local }
func (c fakeConn) RemoteAddr() net.Addr { return c.remote }

// Only a connection from this computer is noted: a LAN or a tunnel's
// caller is never looked up.
func TestCallerConnLoopbackOnly(t *testing.T) {
	tcp := func(s string) net.Addr { return net.TCPAddrFromAddrPort(netip.MustParseAddrPort(s)) }
	for remote, want := range map[string]bool{
		"127.0.0.1:50000":         true,
		"[::1]:50000":             true,
		"[::ffff:127.0.0.1]:5000": true,
		"192.168.1.20:50000":      false,
		"[fe80::1]:50000":         false,
	} {
		ctx := callerConn(context.Background(), fakeConn{local: tcp("127.0.0.1:3425"), remote: tcp(remote)})
		if _, got := ctx.Value(connCallerKey{}).(*connCaller); got != want {
			t.Errorf("%s noted %v, want %v", remote, got, want)
		}
	}
}
