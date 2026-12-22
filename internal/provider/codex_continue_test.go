package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/yetone/magpie/internal/proc"
)

// Lines as Codex 0.179 wrote them in a sandbox, against a fake upstream
// answering 429 usage_limit_reached and then a user's Esc. Only the
// timestamps and ids are put in by the test.
const (
	ccStarted  = `{"timestamp":"%s","ordinal":1,"type":"event_msg","payload":{"type":"task_started","turn_attribution":{"turn_id":"%s","turn_trigger":"user","parent_turn_id":null,"initiating_agent_path":null,"root_turn_id":"%s"},"turn_id":"%s","root_turn_id":"%s","started_at":1797955382,"model_context_window":258400,"collaboration_mode_kind":"default"}}`
	ccSpent    = `{"timestamp":"%s","ordinal":15,"type":"event_msg","payload":{"type":"task_complete","root_turn_id":"%s","turn_id":"%s","last_agent_message":null,"error":{"message":"You’ve hit your usage limit. Upgrade to Pro (https://chatgpt.com/explore/pro), visit https://chatgpt.com/settings/usage to purchase more credits or try again at May 18th, 2033 11:33 AM.","codex_error_info":"usage_limit_exceeded"},"started_at":1797955382,"completed_at":1797955389,"duration_ms":6213}}`
	ccOther    = `{"timestamp":"%s","ordinal":15,"type":"event_msg","payload":{"type":"task_complete","root_turn_id":"%s","turn_id":"%s","last_agent_message":null,"error":{"message":"workspace routing discovery failed","codex_error_info":"other"},"started_at":1797955217,"completed_at":1797955230,"duration_ms":12860}}`
	ccAborted  = `{"timestamp":"%s","ordinal":34,"type":"event_msg","payload":{"type":"turn_aborted","root_turn_id":"%s","turn_id":"%s","reason":"interrupted","started_at":1797956561,"completed_at":1797956579,"duration_ms":17969}}`
	ccDone     = `{"timestamp":"%s","ordinal":27,"type":"event_msg","payload":{"type":"task_complete","root_turn_id":"%s","turn_id":"%s","last_agent_message":"continued fine","started_at":1797955471,"completed_at":1797955477,"duration_ms":6129,"time_to_first_token_ms":6123}}`
	ccResponse = `{"timestamp":"%s","ordinal":2,"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"turn_aborted task_complete usage_limit_exceeded"}]}}`
)

func ccTime(at time.Time) string { return at.UTC().Format("2006-01-02T15:04:05.000Z") }

// ccTurn is one turn's lines: started at at, ended by end (a format of
// timestamp, turn, turn) a few seconds later, or open when end is "".
func ccTurn(turn string, at time.Time, end string) string {
	s := fmt.Sprintf(ccStarted, ccTime(at), turn, turn, turn, turn) + "\n" + fmt.Sprintf(ccResponse, ccTime(at.Add(time.Second))) + "\n"
	if end != "" {
		s += fmt.Sprintf(end, ccTime(at.Add(5*time.Second)), turn, turn) + "\n"
	}
	return s
}

// ccSession writes a rollout for thread under home, its file's time at.
func ccSession(t *testing.T, home, thread, body string, at time.Time) string {
	t.Helper()
	p := filepath.Join(home, "sessions", "2026", "12", "23", "rollout-2026-12-23T00-02-53-"+thread+".jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	meta := `{"timestamp":"` + ccTime(at.Add(-time.Hour)) + `","type":"session_meta","payload":{"id":"` + thread + `"}}` + "\n"
	if err := os.WriteFile(p, []byte(meta+body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCodexLastTurn(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 22, 16, 3, 2, 0, time.UTC)
	th := "01a29e7d-c83b-7040-a867-5aa73291454d"
	tu := "01a29e7d-ee01-7382-82f8-f0d0e5a95a47"
	for _, c := range []struct {
		name, body  string
		ok, stopped bool
	}{
		{"usage limit", ccTurn(tu, at, ccSpent), true, true},
		{"the user's Esc", ccTurn(tu, at, ccAborted), true, false},
		{"another error", ccTurn(tu, at, ccOther), true, false},
		{"done", ccTurn(tu, at, ccDone), true, false},
		{"still running", ccTurn(tu, at, ""), true, false},
		{"gone on with since", ccTurn("01a29e7c-0000-7000-8000-000000000001", at.Add(-time.Hour), ccSpent) + ccTurn(tu, at, ccDone), true, false},
		{"no turn", fmt.Sprintf(ccResponse, ccTime(at)) + "\n", false, false},
	} {
		p := filepath.Join(dir, c.name, "rollout-2026-12-23T00-02-53-"+th+".jsonl")
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(c.body), 0o600)
		l, ok := codexLastTurn(p)
		if ok != c.ok || l.stopped != c.stopped {
			t.Errorf("%s: ok %v stopped %v, want %v %v", c.name, ok, l.stopped, c.ok, c.stopped)
		}
		if ok && (l.thread != th || l.turn != tu) {
			t.Errorf("%s: thread %q turn %q", c.name, l.thread, l.turn)
		}
	}
	// the turn's end is the file's last line, not ended yet
	p := filepath.Join(dir, "unended", "rollout-2026-12-23T00-02-53-"+th+".jsonl")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte(strings.TrimSuffix(ccTurn(tu, at, ccSpent), "\n")), 0o600)
	if l, ok := codexLastTurn(p); !ok || !l.stopped {
		t.Errorf("a last line with no newline: %+v %v", l, ok)
	}
	// a name that isn't a rollout's has no thread
	q := filepath.Join(dir, "notes.jsonl")
	os.WriteFile(q, []byte(ccTurn(tu, at, ccSpent)), 0o600)
	if _, ok := codexLastTurn(q); ok {
		t.Error("a file not named rollout-…-<thread> read as a session")
	}
}

// ccServer stands in for Codex's app-server on its control socket.
type ccServer struct {
	mu      sync.Mutex
	loaded  []string
	status  string
	starts  []map[string]any
	clients []string
	// onStart, when set, runs with the thread and new turn's ids
	onStart func(thread, turn string)
	n       int
}

func (s *ccServer) serve(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx := r.Context()
	for {
		_, m, err := c.Read(ctx)
		if err != nil {
			return
		}
		var req struct {
			ID     *int           `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		json.Unmarshal(m, &req)
		if req.ID == nil {
			continue
		}
		// a notification first, as the app-server sends them between
		note, _ := json.Marshal(map[string]any{"method": "thread/status/changed", "params": map[string]any{}})
		c.Write(ctx, websocket.MessageText, note)
		var result any
		var after func()
		s.mu.Lock()
		switch req.Method {
		case "initialize":
			info, _ := req.Params["clientInfo"].(map[string]any)
			name, _ := info["name"].(string)
			s.clients = append(s.clients, name)
			result = map[string]any{"userAgent": "codex_app_server_daemon/0.179.0"}
		case "thread/loaded/list":
			result = map[string]any{"data": s.loaded, "nextCursor": nil}
		case "thread/resume":
			result = map[string]any{"thread": map[string]any{"id": req.Params["threadId"], "status": map[string]any{"type": s.status}}}
		case "turn/start":
			s.n++
			id := fmt.Sprintf("01a29e7f-491a-7653-adc7-%012d", s.n)
			s.starts = append(s.starts, req.Params)
			if f := s.onStart; f != nil {
				th, _ := req.Params["threadId"].(string)
				after = func() { f(th, id) }
			}
			result = map[string]any{"turn": map[string]any{"id": id, "status": "inProgress", "items": []any{}}}
		default:
			result = map[string]any{}
		}
		s.mu.Unlock()
		if after != nil {
			after()
		}
		b, _ := json.Marshal(map[string]any{"id": *req.ID, "result": result})
		if c.Write(ctx, websocket.MessageText, b) != nil {
			return
		}
	}
}

func (s *ccServer) started() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]map[string]any(nil), s.starts...)
}

// ccRig is a Codex set up to be gone on with: signed in under Only switch
// Codex's sign-in with the option on, its app-server (pid 50) running
// since two hours, one session attached, and the control socket served
// by srv at a short path the long one links to, as Codex's is.
type ccRig struct {
	home    string
	srv     *ccServer
	clients *int
	out     string
}

func newCCRig(t *testing.T) *ccRig {
	t.Helper()
	signIn(t)
	t.Setenv("CODEX_HOME", "")
	home := codexHome()
	r := &ccRig{home: home, srv: &ccServer{status: "idle"}, clients: new(int)}
	*r.clients = 1
	oldList, oldHome, oldVer := listProcesses, processCodexHome, codexControlVersion
	oldLoaded, oldSettle := codexContinueLoaded, codexContinueSettle
	t.Cleanup(func() {
		listProcesses, processCodexHome, codexControlVersion = oldList, oldHome, oldVer
		codexContinueLoaded, codexContinueSettle = oldLoaded, oldSettle
		DismissCodexDaemon()
		codexContinueDone(codexContinuePending())
		codexApp.Lock()
		codexApp.switched, codexApp.spent, codexApp.auto = false, false, false
		codexApp.Unlock()
	})
	codexContinueLoaded, codexContinueSettle = 3*time.Second, 0
	codexControlVersion = func() string { return "0.179.0" }
	processCodexHome = func(int) (string, bool) { return "", false }
	listProcesses = func(context.Context) ([]proc.Process, error) {
		ps := []proc.Process{{PID: 50, Args: home + "/packages/app-server-daemon/releases/0.179.0-aarch64-apple-darwin/bin/codex app-server --listen unix:// --analytics-default-enabled --managed-daemon"}}
		for i := range *r.clients {
			ps = append(ps, proc.Process{PID: 100 + i, Args: "codex"})
		}
		return ps, nil
	}
	r.out = fakeCodex(t, 0)
	writeDaemonPID(t, home, "50", time.Now().Add(-2*time.Hour))

	short, err := os.MkdirTemp("", "cc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(short) })
	ln, err := net.Listen("unix", filepath.Join(short, "s"))
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: http.HandlerFunc(r.srv.serve)}
	go hs.Serve(ln)
	t.Cleanup(func() { hs.Close() })
	sock := codexControlSocket(home)
	os.MkdirAll(filepath.Dir(sock), 0o700)
	if err := os.Symlink(filepath.Join(short, "s"), sock); err != nil {
		t.Fatal(err)
	}

	if err := SetSwitchOnly("codex", true); err != nil {
		t.Fatal(err)
	}
	if err := SetCodexContinue("codex", CodexContinueWord); err != nil {
		t.Fatal(err)
	}
	return r
}

// switched is magpie's switch off a used-up a@x to b@x, a minute ago.
func (r *ccRig) switched() {
	noteCodexSwitch("a@x", "b@x")
	noteCodexContinue("a@x", "b@x", time.Now().Add(-time.Minute))
}

func (r *ccRig) restarted() bool {
	b, _ := os.ReadFile(r.out + ".args")
	return strings.TrimSpace(string(b)) == "app-server daemon restart"
}

// AAAblwzw on X: a Codex task stopped because the account ran out goes on
// by itself once magpie has switched Codex to another: the app-server is
// restarted onto the new sign-in and "继续" is sent once in that thread,
// as a turn of the user's own Codex.
func TestCodexContinuedAfterTheUsedUpSwitch(t *testing.T) {
	r := newCCRig(t)
	th := "01a29e7d-c83b-7040-a867-5aa73291454d"
	tu := "01a29e7d-ee01-7382-82f8-f0d0e5a95a47"
	stop := time.Now().Add(-5 * time.Minute)
	path := ccSession(t, r.home, th, ccTurn(tu, stop, ccSpent), stop.Add(5*time.Second))
	r.srv.loaded = []string{th}
	// magpie's turn runs into the limit too: the new account is used up
	r.srv.onStart = func(thread, turn string) {
		f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
		f.WriteString(ccTurn(turn, time.Now(), ccSpent))
		f.Close()
	}
	r.switched()

	if n := codexContinueStep(context.Background(), time.Now()); n != 1 {
		t.Fatalf("went on with %d turns, want 1", n)
	}
	if !r.restarted() {
		t.Fatal("the app-server wasn't restarted onto the new sign-in")
	}
	st := r.srv.started()
	if len(st) != 1 {
		t.Fatalf("turns started: %v", st)
	}
	in, _ := json.Marshal(st[0])
	if want := `{"input":[{"text":"继续","type":"text"}],"threadId":"` + th + `"}`; string(in) != want {
		t.Fatalf("turn/start %s, want %s", in, want)
	}
	for _, c := range r.srv.clients {
		if c != "codex_app_server_daemon" {
			t.Fatalf("connected as %q: that name sets the app-server's originator", c)
		}
	}
	if CodexDaemonStale() != "" {
		t.Fatal("the restarted app-server is still counted on the used-up account")
	}

	// the same stop, looked at again, isn't gone on with again
	os.Remove(r.out + ".args")
	r.switched()
	if n := codexContinueStep(context.Background(), time.Now()); n != 0 || r.restarted() {
		t.Fatalf("went on again: %d, restarted %v", n, r.restarted())
	}
	if len(r.srv.started()) != 1 {
		t.Fatalf("sent again: %v", r.srv.started())
	}
	// nor is magpie's own turn that the next account stopped
	if l, ok := codexLastTurn(path); !ok || !l.stopped || l.turn == tu {
		t.Fatalf("magpie's turn isn't the last, stopped: %+v %v", l, ok)
	}
	g, _ := readCodexContinued()
	if len(g.Started) != 1 || len(g.Done) != 1 {
		t.Fatalf("kept %+v", g)
	}
}

// A user's own stop, any other error, a task that finished or one still
// running: none is gone on with, and the app-server is left alone.
func TestCodexNotContinued(t *testing.T) {
	th := "01a29e7d-c83b-7040-a867-5aa73291454d"
	tu := "01a29e7d-ee01-7382-82f8-f0d0e5a95a47"
	for _, c := range []struct {
		name string
		end  string
		set  func(*ccRig)
	}{
		{"the user's Esc", ccAborted, nil},
		{"another error", ccOther, nil},
		{"done", ccDone, nil},
		{"option off", ccSpent, func(r *ccRig) { SetCodexContinue("codex", "") }},
		{"through the gateway", ccSpent, func(r *ccRig) { SetSwitchOnly("codex", false) }},
		{"no session attached", ccSpent, func(r *ccRig) { *r.clients = 0 }},
		{"the app-server hasn't the thread", ccSpent, func(r *ccRig) { r.srv.loaded = nil }},
		{"the app-server restarted since", ccSpent, func(r *ccRig) { DismissCodexDaemon() }},
		{"stopped before the app-server started", ccSpent, func(r *ccRig) {
			writeDaemonPID(t, r.home, "50", time.Now().Add(-time.Minute))
		}},
		{"stopped over half an hour before the switch", ccSpent, func(r *ccRig) {
			noteCodexContinue("a@x", "b@x", time.Now().Add(30*time.Minute))
		}},
		{"switched over six hours ago", ccSpent, func(r *ccRig) {
			noteCodexContinue("a@x", "b@x", time.Now().Add(-7*time.Hour))
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newCCRig(t)
			stop := time.Now().Add(-5 * time.Minute)
			ccSession(t, r.home, th, ccTurn(tu, stop, c.end), stop.Add(5*time.Second))
			r.srv.loaded = []string{th}
			r.switched()
			if c.set != nil {
				c.set(r)
			}
			if n := codexContinueStep(context.Background(), time.Now()); n != 0 {
				t.Fatalf("went on with %d", n)
			}
			if r.restarted() || len(r.srv.started()) != 0 {
				t.Fatalf("restarted %v, sent %v", r.restarted(), r.srv.started())
			}
		})
	}
}

// A turn that runs in another session stops the restart: it would cut
// that turn, or wait on it.
func TestCodexContinueWaitsOnATurnRunning(t *testing.T) {
	r := newCCRig(t)
	th := "01a29e7d-c83b-7040-a867-5aa73291454d"
	stop := time.Now().Add(-5 * time.Minute)
	ccSession(t, r.home, th, ccTurn("01a29e7d-ee01-7382-82f8-f0d0e5a95a47", stop, ccSpent), stop.Add(5*time.Second))
	other := "01a29e7b-431b-7a61-b11c-e0473bdee006"
	ccSession(t, r.home, other, ccTurn("01a29e7b-67b5-7af1-9c72-f999f2075c1d", time.Now().Add(-10*time.Second), ""), time.Now())
	r.srv.loaded = []string{th, other}
	r.switched()
	if n := codexContinueStep(context.Background(), time.Now()); n != 0 || r.restarted() {
		t.Fatalf("went on with %d while a turn ran", n)
	}
	// still waiting, it goes on once that turn ends
	if codexContinuePending().at.IsZero() {
		t.Fatal("the switch was forgotten while a turn ran")
	}
	ccSession(t, r.home, other, ccTurn("01a29e7b-67b5-7af1-9c72-f999f2075c1d", time.Now().Add(-10*time.Second), ccDone), time.Now())
	if n := codexContinueStep(context.Background(), time.Now()); n != 1 {
		t.Fatalf("went on with %d after the turn ended", n)
	}
}

// What was gone on with, unreadable, is unknown: nothing is sent.
func TestCodexContinueGuardUnreadable(t *testing.T) {
	r := newCCRig(t)
	th := "01a29e7d-c83b-7040-a867-5aa73291454d"
	stop := time.Now().Add(-5 * time.Minute)
	ccSession(t, r.home, th, ccTurn("01a29e7d-ee01-7382-82f8-f0d0e5a95a47", stop, ccSpent), stop.Add(5*time.Second))
	r.srv.loaded = []string{th}
	os.MkdirAll(filepath.Dir(codexContinuedPath()), 0o700)
	os.WriteFile(codexContinuedPath(), []byte(`{"done":{"x`), 0o600)
	r.switched()
	if n := codexContinueStep(context.Background(), time.Now()); n != 0 || r.restarted() {
		t.Fatalf("went on with %d past an unreadable record", n)
	}
}

func TestSetCodexContinue(t *testing.T) {
	signIn(t)
	if err := SetCodexContinue("codex", "  继续  "); err != nil {
		t.Fatal(err)
	}
	if got := CodexContinueOf(); got != "继续" {
		t.Fatalf("got %q", got)
	}
	// it is sent only under Only switch Codex's sign-in
	if codexContinueOn() != "" {
		t.Fatal("on while Codex's requests go through the gateway")
	}
	if err := SetSwitchOnly("codex", true); err != nil {
		t.Fatal(err)
	}
	if codexContinueOn() != "继续" {
		t.Fatal("off under Only switch Codex's sign-in")
	}
	for _, bad := range []string{"a\nb", strings.Repeat("x", 201)} {
		if SetCodexContinue("codex", bad) == nil {
			t.Fatalf("took %q", bad)
		}
	}
	if CodexContinueOf() != "继续" {
		t.Fatal("a refused word was kept")
	}
	if SetCodexContinue("claude", "继续") == nil {
		t.Fatal("took one for Claude Code")
	}
	if err := SetCodexContinue("codex", ""); err != nil || CodexContinueOf() != "" {
		t.Fatalf("off: %v %q", err, CodexContinueOf())
	}
}
