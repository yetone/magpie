package provider

// Going on with a Codex task that stopped because its account was used up
// (AAAblwzw on X). With Provider.CodexContinue set, once magpie's own
// switch has moved Codex's sign-in off a used-up account (SwitchWhenSpent),
// a Codex CLI session that is attached to Codex's managed app-server
// (codex_daemon.go) and whose last turn ended on that account's usage
// limit goes on by itself: magpie restarts the app-server, which reads the
// new sign-in, the session reconnects to it on its own, and magpie starts
// one turn in that thread with the word the user picked ("继续"). The turn
// is the user's own Codex sending: it runs in Codex's app-server, with the
// thread's history, model and instructions, straight to OpenAI on the new
// account. magpie writes nothing into the request.
//
// What counts as stopped by the limit is what Codex itself wrote in the
// session's rollout: the last turn line is a task_complete whose error has
// codex_error_info "usage_limit_exceeded" (codex-rs 0.179, the 429
// usage_limit_reached reply). A turn the user stopped ends in
// turn_aborted, and any other error has another codex_error_info: neither
// is gone on with. Each stopped turn is gone on with at most once (the
// guard file), and a turn magpie started itself is never gone on with
// again, so an account that runs out under the new turn too doesn't loop.
//
// Only under Only switch Codex's sign-in (Provider.SwitchOnly), where
// Codex's requests go straight to OpenAI on the account it is signed in
// to: through the gateway, magpie moves a turn on to another account
// itself.
//
// It reaches the session through Codex's own control socket,
// CODEX_HOME/app-server-control/app-server-control.sock (JSON-RPC in
// WebSocket text frames over a Unix socket), as Codex's own daemon client
// does: it initializes as codex_app_server_daemon, a client name Codex
// keeps from setting the app-server's originator, then thread/loaded/list,
// thread/resume and turn/start. Only a thread the app-server has loaded
// is gone on with, so a session the app-server doesn't run (the Codex
// desktop app's, an editor's, `codex exec`, a TUI run without the daemon)
// never is: those have no shared app-server magpie can reach, and a
// headless `codex exec` has ended with its turn.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/yetone/magpie/internal/lastgood"
)

// CodexContinueWord is what magpie sends when the CLI turns the option on
// with no word of its own: the reporter's.
const CodexContinueWord = "继续"

// codexContinueEvery is how often a switch waiting to be gone on with is
// looked at; nothing is read while none waits.
var codexContinueEvery = 20 * time.Second

// codexContinueBefore is how long before magpie's switch a stopped turn
// may have ended: the switch comes on the next usage look after the
// account ran out (codexLookEvery), and a turn that stopped long before is
// one the user has seen and left.
const codexContinueBefore = 30 * time.Minute

// codexContinueFor is how long after the switch a stopped turn is still
// gone on with, while the app-server stays on the used-up account: a
// session left attached sends its next turn there and is stopped again.
const codexContinueFor = 6 * time.Hour

// codexContinueLoaded is how long magpie waits for the restarted
// app-server to have the stopped thread loaded again, and
// codexContinueSettle how long after that for the session to reconnect
// (the TUI retries after 0, 1, 2, 4 and then every 8 seconds), so the
// turn shows in it as it runs. Vars so tests can say.
var (
	codexContinueLoaded = time.Minute
	codexContinueSettle = 10 * time.Second
)

// codexContinueWait is a switch waiting to be gone on with: magpie moved
// Codex's sign-in from a used-up account to another at at.
type codexContinueWait struct {
	at       time.Time
	from, to string
}

var (
	codexContinueMu   sync.Mutex
	codexContinueNext codexContinueWait
	// codexContinuing keeps one go at a time
	codexContinuing sync.Mutex
)

// noteCodexContinue notes magpie's own switch of Codex's sign-in off from,
// used up, to to.
func noteCodexContinue(from, to string, at time.Time) {
	codexContinueMu.Lock()
	defer codexContinueMu.Unlock()
	codexContinueNext = codexContinueWait{at: at, from: from, to: to}
}

func codexContinuePending() codexContinueWait {
	codexContinueMu.Lock()
	defer codexContinueMu.Unlock()
	return codexContinueNext
}

// codexContinueDone forgets w, unless a newer switch came since.
func codexContinueDone(w codexContinueWait) {
	codexContinueMu.Lock()
	defer codexContinueMu.Unlock()
	if codexContinueNext == w {
		codexContinueNext = codexContinueWait{}
	}
}

// CodexContinueOf is the word magpie sends to go on with a Codex task the
// used-up account stopped, "" when it doesn't (Provider.CodexContinue).
func CodexContinueOf() string {
	for _, p := range storedFile().Providers {
		if p.ID == "codex" {
			return strings.TrimSpace(p.CodexContinue)
		}
	}
	return ""
}

// codexContinueOn is the word to send, "" when magpie sends none: the
// option is off, or Only switch Codex's sign-in is, and Codex's requests
// don't go straight to OpenAI on the account it is signed in to.
func codexContinueOn() string {
	for _, p := range storedFile().Providers {
		if p.ID == "codex" && p.SwitchOnly {
			return strings.TrimSpace(p.CodexContinue)
		}
	}
	return ""
}

// SetCodexContinue has magpie go on with a Codex task the used-up account
// stopped, sending word, or not ("").
func SetCodexContinue(id, word string) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	if p.ID != "codex" || p.Account == nil || p.Account.Agent != "codex" {
		return fmt.Errorf("magpie goes on with no task of %s's", p.Name)
	}
	word = strings.TrimSpace(word)
	if len(word) > 200 || strings.ContainsAny(word, "\r\n") {
		return errors.New("the word to send is one short line")
	}
	p.CodexContinue = word
	return Save(*p)
}

// KeepCodexContinuing goes on with the Codex tasks a used-up account
// stopped (codexContinueStep), every codexContinueEvery till ctx ends.
func KeepCodexContinuing(ctx context.Context) {
	t := time.NewTicker(codexContinueEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			if codexContinuePending().at.IsZero() {
				continue
			}
			codexContinueStep(ctx, now)
		}
	}
}

// codexStoppedTurn is a Codex turn that ended on its account's usage
// limit: the thread, the turn and when.
type codexStoppedTurn struct {
	thread, turn string
	at           time.Time
	path         string
}

// codexContinueStep looks at the switch waiting, and goes on with the
// stopped turns there are, as the header says. It says how many turns it
// started.
func codexContinueStep(ctx context.Context, now time.Time) int {
	if !codexContinuing.TryLock() {
		return 0
	}
	defer codexContinuing.Unlock()
	w := codexContinuePending()
	if w.at.IsZero() {
		return 0
	}
	word := codexContinueOn()
	if word == "" || leftAlone("codex") {
		codexContinueDone(w)
		return 0
	}
	// the app-server still runs on an account magpie moved Codex off:
	// one restarted since, or none, has nothing of a used-up account's to
	// go on with
	stale := CodexDaemonStale()
	if stale == "" {
		codexContinueDone(w)
		return 0
	}
	if now.Sub(w.at) > codexContinueFor {
		codexContinueDone(w)
		return 0
	}
	home := codexHome()
	ps, err := listProcesses(ctx)
	if err != nil {
		return 0
	}
	pid := findCodexDaemon(ps, home)
	if pid == 0 {
		codexContinueDone(w)
		return 0
	}
	started, ok := daemonStarted(home, pid)
	if !ok {
		return 0
	}
	since := w.at.Add(-codexContinueBefore)
	if started.After(since) {
		since = started
	}
	g, ok := readCodexContinued()
	if !ok {
		return 0 // what was gone on with is unknown: nothing is
	}
	var turns []codexStoppedTurn
	for _, s := range codexStoppedTurns(home, since) {
		if !g.has(s.thread, s.turn) {
			turns = append(turns, s)
		}
	}
	// a session has to be attached for the turn to be seen, and no turn
	// may run on the app-server: its restart would wait on it, or cut it
	if len(turns) == 0 || codexClients(ps, home) == 0 || codexTurnOpen(home, now, started) {
		return 0
	}
	loaded, err := codexLoadedThreads(ctx, home)
	if err != nil {
		log.Printf("codex: going on with a task the used-up account stopped: %v", err)
		return 0
	}
	turns = slicesFilter(turns, func(s codexStoppedTurn) bool { return loaded[s.thread] })
	if len(turns) == 0 {
		return 0
	}
	// each stopped turn is gone on with once, whatever comes of it
	for _, s := range turns {
		g.Done[s.thread+"/"+s.turn] = now
	}
	if err := writeCodexContinued(g, now); err != nil {
		log.Printf("codex: going on with a task the used-up account stopped: %v", err)
		return 0
	}
	if err := RestartCodexDaemon(ctx); err != nil {
		log.Printf("codex: going on with a task the used-up account stopped: %v", err)
		codexContinueDone(w)
		return 0
	}
	codexContinueDone(w)
	n := 0
	for _, s := range turns {
		id, err := codexGoOn(ctx, home, s, word)
		if err != nil {
			log.Printf("codex: going on with thread %s, stopped at its account's usage limit: %v", s.thread, err)
			continue
		}
		log.Printf("codex: %s was used up and Codex is on %s now; sent %q in thread %s, whose task it stopped", stale, w.to, word, s.thread)
		if g, ok := readCodexContinued(); ok {
			g.Started[s.thread+"/"+id] = time.Now()
			_ = writeCodexContinued(g, time.Now())
		}
		n++
	}
	return n
}

func slicesFilter[T any](s []T, keep func(T) bool) []T {
	out := s[:0]
	for _, v := range s {
		if keep(v) {
			out = append(out, v)
		}
	}
	return out
}

// codexGoOn sends word as a new turn in s's thread, once the restarted
// app-server has it loaded again and the session has had time to
// reconnect, and only while the stopped turn is still the thread's last:
// one the user started since is theirs. It answers the new turn's id.
func codexGoOn(ctx context.Context, home string, s codexStoppedTurn, word string) (string, error) {
	deadline := time.Now().Add(codexContinueLoaded)
	for {
		loaded, err := codexLoadedThreads(ctx, home)
		if err == nil && loaded[s.thread] {
			break
		}
		if time.Now().After(deadline) {
			if err == nil {
				err = errors.New("the restarted app-server didn't load it again")
			}
			return "", err
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(time.Second):
		}
	}
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-time.After(codexContinueSettle):
	}
	if last, ok := codexLastTurn(s.path); !ok || last.turn != s.turn {
		return "", errors.New("a turn came after the one stopped")
	}
	ctl, err := dialCodexControl(ctx, home)
	if err != nil {
		return "", err
	}
	defer ctl.close()
	var r struct {
		Thread struct {
			Status struct {
				Type string `json:"type"`
			} `json:"status"`
		} `json:"thread"`
	}
	if err := ctl.call(ctx, "thread/resume", map[string]any{"threadId": s.thread, "excludeTurns": true}, &r); err != nil {
		return "", err
	}
	if r.Thread.Status.Type != "idle" {
		return "", fmt.Errorf("the thread is %s, not idle", r.Thread.Status.Type)
	}
	var t struct {
		Turn struct {
			ID string `json:"id"`
		} `json:"turn"`
	}
	in := []any{map[string]any{"type": "text", "text": word}}
	if err := ctl.call(ctx, "turn/start", map[string]any{"threadId": s.thread, "input": in}, &t); err != nil {
		return "", err
	}
	return t.Turn.ID, nil
}

// codexStoppedTurns are the Codex sessions under home whose last turn
// ended at since or later on the account's usage limit.
func codexStoppedTurns(home string, since time.Time) []codexStoppedTurn {
	var out []codexStoppedTurn
	_ = filepath.WalkDir(filepath.Join(home, "sessions"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		info, err := sessionFileInfo(path)
		if err != nil || info.ModTime().Before(since) {
			return nil
		}
		if s, ok := codexLastTurn(path); ok && s.stopped && !s.at.Before(since) {
			out = append(out, codexStoppedTurn{thread: s.thread, turn: s.turn, at: s.at, path: path})
		}
		return nil
	})
	return out
}

// codexTurnLine is the last line of a session file that starts or ends a
// turn, as codexLastTurn reads it.
type codexTurnLine struct {
	thread, turn string
	at           time.Time
	// stopped: a task_complete whose error is the usage limit
	stopped bool
}

// codexUsageLimit is codex_error_info for a turn the account's usage limit
// stopped (codex-rs protocol CodexErrorInfo::UsageLimitExceeded).
var codexUsageLimit = []byte(`"usage_limit_exceeded"`)

// codexTurnLineMax is the longest turn line codexLastTurn reads whole: a
// task_complete carries the turn's last message, which a stopped turn has
// none of.
const codexTurnLineMax = 1 << 20

// codexLastTurn reads the last line of the session file at path that
// starts or ends a turn. ok is false when there is none or it can't be
// read whole.
func codexLastTurn(path string) (codexTurnLine, bool) {
	var l codexTurnLine
	thread := sessionThreadOf(path)
	if thread == "" {
		return l, false
	}
	f, err := os.Open(path)
	if err != nil {
		return l, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return l, false
	}
	over := int64(len(sessionTurnEnds[0]))
	buf := make([]byte, min(info.Size(), sessionTurnTail+over))
	at := int64(-1)
	for end := info.Size(); end > 0 && at < 0; {
		from := max(end-sessionTurnTail, 0)
		b := buf[:min(end+over, info.Size())-from]
		if _, err := f.ReadAt(b, from); err != nil && !errors.Is(err, io.EOF) {
			return l, false
		}
		i := lastSessionMark(f, from, b, sessionTurnStarted)
		for _, m := range sessionTurnEnds {
			i = max(i, lastSessionMark(f, from, b, m))
		}
		if i >= 0 {
			at = from + int64(i)
		}
		end = from
	}
	if at < 0 {
		return l, false
	}
	line, ok := sessionLineAt(f, at, info.Size())
	if !ok {
		return l, false
	}
	var e struct {
		Timestamp time.Time `json:"timestamp"`
		Type      string    `json:"type"`
		Payload   struct {
			Type           string `json:"type"`
			TurnID         string `json:"turn_id"`
			TurnAttributed struct {
				TurnID string `json:"turn_id"`
			} `json:"turn_attribution"`
			Error *struct {
				Info json.RawMessage `json:"codex_error_info"`
			} `json:"error"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &e) != nil || e.Type != "event_msg" || e.Timestamp.IsZero() {
		return l, false
	}
	l.thread, l.at, l.turn = thread, e.Timestamp, e.Payload.TurnID
	if l.turn == "" {
		l.turn = e.Payload.TurnAttributed.TurnID
	}
	l.stopped = e.Payload.Type == "task_complete" && e.Payload.Error != nil && bytes.Equal(bytes.TrimSpace(e.Payload.Error.Info), codexUsageLimit)
	return l, l.turn != ""
}

// sessionLineAt is the whole line of f holding offset off, at most
// codexTurnLineMax long; size is f's.
func sessionLineAt(f *os.File, off, size int64) ([]byte, bool) {
	const before = 512 // isSessionTurnEvent found the line's start within it
	from := max(off-before, 0)
	b := make([]byte, min(size-from, before+codexTurnLineMax))
	n, err := f.ReadAt(b, from)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, false
	}
	b = b[:n]
	i := int(off - from)
	start := bytes.LastIndexByte(b[:i], '\n') + 1
	end := bytes.IndexByte(b[i:], '\n')
	if end < 0 {
		if from+int64(n) < size {
			return nil, false // longer than it reads
		}
		end = len(b) - i // the file's last line, not ended yet
	}
	return b[start : i+end], true
}

// sessionThreadOf is the thread id in a Codex session file's name,
// rollout-<time>-<id>.jsonl.
func sessionThreadOf(path string) string {
	name := strings.TrimSuffix(filepath.Base(path), ".jsonl")
	if !strings.HasPrefix(name, "rollout-") || len(name) < 36 {
		return ""
	}
	id := name[len(name)-36:]
	if strings.Count(id, "-") != 4 {
		return ""
	}
	return id
}

// codexContinued is what magpie has gone on with: each stopped turn
// (Done) and each turn it started (Started), "<thread>/<turn>", when.
type codexContinued struct {
	Done    map[string]time.Time `json:"done"`
	Started map[string]time.Time `json:"started"`
}

// has says the turn was gone on with already, or magpie started it.
func (g codexContinued) has(thread, turn string) bool {
	k := thread + "/" + turn
	_, done := g.Done[k]
	_, own := g.Started[k]
	return done || own
}

// codexContinuedKeep is how long codexContinued keeps a turn.
const codexContinuedKeep = 7 * 24 * time.Hour

var codexContinuedMu sync.Mutex

func codexContinuedPath() string {
	return filepath.Join(filepath.Dir(Path()), "codex-continued.json")
}

// readCodexContinued reads what was gone on with; ok is false when the
// file is there and can't be read, which means unknown.
func readCodexContinued() (codexContinued, bool) {
	codexContinuedMu.Lock()
	defer codexContinuedMu.Unlock()
	g := codexContinued{Done: map[string]time.Time{}, Started: map[string]time.Time{}}
	b, err := os.ReadFile(codexContinuedPath())
	if errors.Is(err, fs.ErrNotExist) {
		return g, true
	}
	if err != nil || json.Unmarshal(b, &g) != nil {
		return g, false
	}
	if g.Done == nil {
		g.Done = map[string]time.Time{}
	}
	if g.Started == nil {
		g.Started = map[string]time.Time{}
	}
	return g, true
}

// writeCodexContinued keeps g, less what is older than codexContinuedKeep.
func writeCodexContinued(g codexContinued, now time.Time) error {
	codexContinuedMu.Lock()
	defer codexContinuedMu.Unlock()
	for _, m := range []map[string]time.Time{g.Done, g.Started} {
		for k, at := range m {
			if now.Sub(at) > codexContinuedKeep {
				delete(m, k)
			}
		}
	}
	b, err := json.MarshalIndent(g, "", "  ")
	if err != nil {
		return err
	}
	if err := lastgood.KeepUnparsed(codexContinuedPath(), lastgood.Into[codexContinued]); err != nil {
		return err
	}
	return writePrivate(codexContinuedPath(), append(b, '\n'))
}

// codexLoadedThreads is the threads home's app-server has loaded
// (thread/loaded/list).
func codexLoadedThreads(ctx context.Context, home string) (map[string]bool, error) {
	ctl, err := dialCodexControl(ctx, home)
	if err != nil {
		return nil, err
	}
	defer ctl.close()
	loaded := map[string]bool{}
	cursor := ""
	for range 20 {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		var r struct {
			Data       []string `json:"data"`
			NextCursor string   `json:"nextCursor"`
		}
		if err := ctl.call(ctx, "thread/loaded/list", params, &r); err != nil {
			return nil, err
		}
		for _, id := range r.Data {
			loaded[id] = true
		}
		if cursor = r.NextCursor; cursor == "" {
			break
		}
	}
	return loaded, nil
}

// codexControlSocket is home's app-server control socket.
func codexControlSocket(home string) string {
	return filepath.Join(home, "app-server-control", "app-server-control.sock")
}

// codexControl is a connection to Codex's app-server control socket.
type codexControl struct {
	c  *websocket.Conn
	id int
}

// codexControlTimeout bounds each connection's dial and calls.
const codexControlTimeout = 30 * time.Second

// dialCodexControl connects to home's app-server and initializes the
// connection as Codex's own daemon client does (app-server-daemon's
// client.rs): codex_app_server_daemon is one of the names Codex keeps
// from setting its originator and user agent (initialize_processor.rs).
// The socket's path can be longer than a Unix socket's name may be; it is
// a link to a short one, which is dialled then, as Codex's codex_uds
// does.
func dialCodexControl(ctx context.Context, home string) (*codexControl, error) {
	sock := codexControlSocket(home)
	if _, err := os.Lstat(sock); err != nil {
		return nil, fmt.Errorf("Codex's app-server has no control socket: %w", err)
	}
	dial := func(path string) (*websocket.Conn, error) {
		hc := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", path)
		}}}
		c, _, err := websocket.Dial(ctx, "ws://localhost/", &websocket.DialOptions{HTTPClient: hc})
		return c, err
	}
	c, err := dial(sock)
	if err != nil {
		if real, rerr := filepath.EvalSymlinks(sock); rerr == nil && real != sock {
			c, err = dial(real)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("reaching Codex's app-server: %w", err)
	}
	c.SetReadLimit(64 << 20)
	ctl := &codexControl{c: c}
	info := map[string]any{"name": "codex_app_server_daemon", "title": "Codex App Server Daemon", "version": codexControlVersion()}
	if err := ctl.call(ctx, "initialize", map[string]any{"clientInfo": info}, nil); err != nil {
		ctl.close()
		return nil, err
	}
	if err := ctl.send(ctx, map[string]any{"method": "initialized"}); err != nil {
		ctl.close()
		return nil, err
	}
	return ctl, nil
}

// codexControlVersion is the installed Codex's version, as its own daemon
// client says it (its own package version), "0.0.0" when unknown.
var codexControlVersion = func() string {
	if exe := codexExecutable(); exe != "" {
		if v := claudeSemverRE.FindString(codexCLIVersion(exe)); v != "" {
			return v
		}
	}
	return "0.0.0"
}

func (ctl *codexControl) close() { _ = ctl.c.Close(websocket.StatusNormalClosure, "") }

func (ctl *codexControl) send(ctx context.Context, m any) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, codexControlTimeout)
	defer cancel()
	return ctl.c.Write(ctx, websocket.MessageText, b)
}

// call sends method and reads till its answer, passing over the
// notifications the app-server sends between.
func (ctl *codexControl) call(ctx context.Context, method string, params, out any) error {
	ctl.id++
	id := ctl.id
	if err := ctl.send(ctx, map[string]any{"id": id, "method": method, "params": params}); err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	ctx, cancel := context.WithTimeout(ctx, codexControlTimeout)
	defer cancel()
	for {
		_, m, err := ctl.c.Read(ctx)
		if err != nil {
			return fmt.Errorf("%s: %w", method, err)
		}
		var r struct {
			ID     *int            `json:"id"`
			Method string          `json:"method"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(m, &r) != nil || r.ID == nil || *r.ID != id || r.Method != "" {
			continue // a notification, or a request of the app-server's
		}
		if r.Error != nil {
			return fmt.Errorf("%s: %s", method, r.Error.Message)
		}
		if out == nil {
			return nil
		}
		return json.Unmarshal(r.Result, out)
	}
}
