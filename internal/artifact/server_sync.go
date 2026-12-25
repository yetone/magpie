package artifact

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/edit"
)

// Local-first server sync engine (runtime contract 0.2.110 `server` capability):
// keeps an artifact's ordered operation journal, materialized state, computed
// projections, collaborative text documents, and scoped file references in
// <artifact>/server.json and broadcasts sequence updates to live SSE clients.

const (
	serverFileName   = "server.json"
	maxServerTextLen = 256 << 10
	maxServerOpsCall = 200
	// the journal keeps its newest, so many and so large
	maxServerJournal      = 5000
	maxServerJournalBytes = 4 << 20
	// state, computed, texts and files together, as a shared copy holds
	// (site/live.js): each sync reads and writes them whole
	maxServerBytes = 8 << 20
)

// ServerTextOp describes an atomic text mutation (set or splice).
// When BaseSeq > 0 on a splice, the server transforms (Index, Delete) against
// intervening text ops on the same key with Seq > BaseSeq (Operational
// Transformation) so concurrent editors do not corrupt offsets.
type ServerTextOp struct {
	Set     *string `json:"set,omitempty"`
	Index   int     `json:"index,omitempty"`
	Delete  int     `json:"delete,omitempty"`
	Insert  string  `json:"insert,omitempty"`
	BaseSeq int64   `json:"baseSeq,omitempty"`
}

// ServerFileMeta records a file stored under the server capability.
type ServerFileMeta struct {
	Name        string    `json:"name"`
	ContentType string    `json:"contentType"`
	Size        int64     `json:"size"`
	AssetID     string    `json:"assetId,omitempty"`
	Text        string    `json:"text,omitempty"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// ServerOp is one idempotent operation appended to the artifact's journal.
type ServerOp struct {
	Seq    int64         `json:"seq"`
	ID     string        `json:"id"`
	Kind   string        `json:"kind"` // "set" | "delete" | "merge" | "text" | "custom"
	Key    string        `json:"key,omitempty"`
	Value  any           `json:"value,omitempty"`
	TextOp *ServerTextOp `json:"textOp,omitempty"`
	By     string        `json:"by,omitempty"`
	At     time.Time     `json:"at"`
}

// ServerSnapshot is the persisted and synced server state of one artifact.
type ServerSnapshot struct {
	Scope    string                    `json:"scope"`
	Seq      int64                     `json:"seq"`
	Journal  []ServerOp                `json:"journal"`
	State    map[string]any            `json:"state"`
	Computed map[string]any            `json:"computed"`
	Texts    map[string]string         `json:"texts"`
	Files    map[string]ServerFileMeta `json:"files"`
}

var (
	serverWatchMu sync.Mutex
	serverWatch   = map[string]map[chan int64]struct{}{}
)

// WatchServer subscribes to sequence updates for artifact id.
func WatchServer(id string) (<-chan int64, func()) {
	ch := make(chan int64, 8)
	serverWatchMu.Lock()
	if serverWatch[id] == nil {
		serverWatch[id] = map[chan int64]struct{}{}
	}
	serverWatch[id][ch] = struct{}{}
	serverWatchMu.Unlock()
	return ch, func() {
		serverWatchMu.Lock()
		if m := serverWatch[id]; m != nil {
			delete(m, ch)
			if len(m) == 0 {
				delete(serverWatch, id)
			}
		}
		serverWatchMu.Unlock()
	}
}

func notifyServer(id string, seq int64) {
	serverWatchMu.Lock()
	for ch := range serverWatch[id] {
		select {
		case ch <- seq:
		default:
		}
	}
	serverWatchMu.Unlock()
}

func serverStatePath(id string) string { return filepath.Join(folder(id), serverFileName) }

func emptyServerSnapshot(scope string) *ServerSnapshot {
	if scope == "" {
		scope = "artifact"
	}
	return &ServerSnapshot{
		Scope:    scope,
		Journal:  []ServerOp{},
		State:    map[string]any{},
		Computed: map[string]any{},
		Texts:    map[string]string{},
		Files:    map[string]ServerFileMeta{},
	}
}

func readServerUnlocked(id, scope string) (*ServerSnapshot, error) {
	b, err := os.ReadFile(serverStatePath(id))
	if errors.Is(err, fs.ErrNotExist) {
		return emptyServerSnapshot(scope), nil
	}
	if err != nil {
		return nil, err
	}
	s := emptyServerSnapshot(scope)
	if err := json.Unmarshal(b, s); err != nil {
		return nil, fmt.Errorf("%s: %w", serverStatePath(id), err)
	}
	if scope != "" {
		s.Scope = scope
	}
	if s.Journal == nil {
		s.Journal = []ServerOp{}
	}
	if s.State == nil {
		s.State = map[string]any{}
	}
	if s.Computed == nil {
		s.Computed = map[string]any{}
	}
	if s.Texts == nil {
		s.Texts = map[string]string{}
	}
	if s.Files == nil {
		s.Files = map[string]ServerFileMeta{}
	}
	return s, nil
}

// readServer is readServerUnlocked under the store's lock.
func readServer(id, scope string) (*ServerSnapshot, error) {
	defer lock()()
	return readServerUnlocked(id, scope)
}

// held is what s takes of maxServerBytes.
func (s *ServerSnapshot) held() (int, error) {
	n := 0
	for _, part := range []any{s.State, s.Computed, s.Texts, s.Files} {
		b, err := json.Marshal(part)
		if err != nil {
			return 0, err
		}
		n += len(b)
	}
	return n, nil
}

// trimJournal drops the oldest ops over what the journal keeps.
func (s *ServerSnapshot) trimJournal() error {
	first, size := max(0, len(s.Journal)-maxServerJournal), 0
	for i := len(s.Journal) - 1; i >= first; i-- {
		b, err := json.Marshal(s.Journal[i])
		if err != nil {
			return err
		}
		if size += len(b); size > maxServerJournalBytes {
			first = i + 1
		}
	}
	s.Journal = s.Journal[first:]
	return nil
}

// writeServerUnlocked saves s, unless it holds more than an artifact's
// server state may and more than it did: one made smaller is saved,
// however large it was.
func writeServerUnlocked(id string, s *ServerSnapshot) error {
	n, err := s.held()
	if err != nil {
		return err
	}
	if n > maxServerBytes {
		before, err := readServerUnlocked(id, s.Scope)
		if err != nil {
			return err
		}
		if was, err := before.held(); err != nil || n > was {
			return quota("the page's server state would hold over %d MiB, the most it may", maxServerBytes>>20)
		}
	}
	if err := s.trimJournal(); err != nil {
		return err
	}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return edit.WriteAtomic(serverStatePath(id), b)
}

// clearServerUnlocked empties artifact id's server state. Its seq goes on
// from where it was, so an open page takes the empty state as the newer one
// and a sync that is running applies its ops to it.
func clearServerUnlocked(id string) error {
	if _, err := os.Stat(serverStatePath(id)); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	s := emptyServerSnapshot("")
	was, err := readServerUnlocked(id, "")
	if err == nil {
		s.Scope, s.Seq = was.Scope, was.Seq+1
	}
	// one that can't be read is written over: clearing is the way out of it
	if err := writeServerUnlocked(id, s); err != nil {
		return err
	}
	notifyServer(id, s.Seq)
	return nil
}

// serverBytes is the size of artifact id's server state on disk, 0 with
// nothing in it. The file isn't read: the list of artifacts asks for each.
func serverBytes(id string) int64 {
	fi, err := os.Stat(serverStatePath(id))
	if err != nil {
		return 0
	}
	empty, err := json.Marshal(emptyServerSnapshot("artifact"))
	if err != nil || fi.Size() <= int64(len(empty)+len("9223372036854775807")) {
		return 0
	}
	return fi.Size()
}

// writeServerOver saves s if what is saved is still at seq was, the one s
// was made from, and reports whether it did.
func writeServerOver(id string, was int64, s *ServerSnapshot) (bool, error) {
	defer lock()()
	// deleted meanwhile, its folder isn't made again
	if _, err := Get(id); err != nil {
		return false, err
	}
	now, err := readServerUnlocked(id, s.Scope)
	if err != nil {
		return false, err
	}
	if now.Seq != was {
		return false, nil
	}
	return true, writeServerUnlocked(id, s)
}

func serverScopeOf(a *Artifact, version int) (*ServerConfig, error) {
	v := a.Version(version)
	if v == nil {
		return nil, ErrNotFound
	}
	if !v.Capabilities.Has("server") {
		return nil, errors.New("not_granted: this version does not declare server")
	}
	return ParseServerConfig(v.Capabilities["server"])
}

// GetServerState returns the artifact's server snapshot, optionally filtering
// the journal to ops after sinceSeq.
func GetServerState(id string, version int, sinceSeq int64) (*ServerSnapshot, error) {
	a, err := Get(id)
	if err != nil {
		return nil, err
	}
	cfg, err := serverScopeOf(a, version)
	if err != nil {
		return nil, err
	}
	s, err := readServer(id, cfg.Scope)
	if err != nil {
		return nil, err
	}
	return s.since(sinceSeq), nil
}

// transformServerTextOp transforms a concurrent splice op against all prior
// journaled text ops on the same key whose Seq > op.BaseSeq.
func transformServerTextOp(op *ServerTextOp, journal []ServerOp, key string) *ServerTextOp {
	if op == nil || op.Set != nil || op.BaseSeq <= 0 {
		return op
	}
	idx := max(op.Index, 0)
	del := max(op.Delete, 0)
	for _, prev := range journal {
		if prev.Seq <= op.BaseSeq || prev.Kind != "text" || prev.Key != key || prev.TextOp == nil {
			continue
		}
		pt := prev.TextOp
		if pt.Set != nil {
			// A full replacement intervened; clamp index safely on apply.
			continue
		}
		pIdx := max(pt.Index, 0)
		pDel := max(pt.Delete, 0)
		pIns := len([]rune(pt.Insert))
		pEnd := pIdx + pDel
		myEnd := idx + del

		if pEnd <= idx {
			// Intervening edit finished completely before our start.
			idx += pIns - pDel
		} else if pIdx >= myEnd {
			// Intervening edit started at or after our end; no shift.
		} else if pIdx <= idx && pEnd >= myEnd {
			// Intervening delete fully covered our range.
			idx = pIdx + pIns
			del = 0
		} else if pIdx < idx {
			// Intervening delete overlapped our start.
			overlap := pEnd - idx
			del = max(0, del-overlap)
			idx = pIdx + pIns
		} else {
			// Intervening edit started inside our deletion range [idx, myEnd).
			overlap := min(myEnd, pEnd) - pIdx
			del = max(0, del-overlap)
		}
	}
	return &ServerTextOp{
		Index:   max(idx, 0),
		Delete:  max(del, 0),
		Insert:  op.Insert,
		BaseSeq: op.BaseSeq,
	}
}

func applyServerTextOp(cur string, op *ServerTextOp) (string, error) {
	if op == nil {
		return cur, nil
	}
	if op.Set != nil {
		if len(*op.Set) > maxServerTextLen {
			return "", quota("a text is at most %d KiB", maxServerTextLen>>10)
		}
		return *op.Set, nil
	}
	runes := []rune(cur)
	idx := min(max(op.Index, 0), len(runes))
	del := min(max(op.Delete, 0), len(runes)-idx)
	next := string(runes[:idx]) + op.Insert + string(runes[idx+del:])
	if len(next) > maxServerTextLen {
		return "", quota("a text is at most %d KiB", maxServerTextLen>>10)
	}
	return next, nil
}

// serverReducers is the files the server capability may run, the first that
// is there: ServerConfig.Entry, then the usual names.
func serverReducers(entry string) []string {
	if entry == "" {
		return serverNames["server"]
	}
	return append([]string{entry}, serverNames["server"]...)
}

func runServerReducer(ctx context.Context, a *Artifact, version int, entry string, state map[string]any, applied []ServerOp) (map[string]any, map[string]any, error) {
	var scriptSrc string
	for _, c := range serverReducers(entry) {
		p, _, err := File(a.ID, version, c)
		if err != nil {
			continue
		}
		src, rerr := readHandler(p)
		if rerr != nil {
			return state, nil, rerr
		}
		scriptSrc = src
		break
	}
	if scriptSrc == "" {
		return state, nil, nil
	}
	stJSON, _ := json.Marshal(state)
	opsJSON, _ := json.Marshal(applied)
	driver := fmt.Sprintf(`
const module = { exports: {} };
const exports = module.exports;
%s;
(async () => {
  const mod = globalThis.__epExport || module.exports.default || module.exports;
  let st = %s;
  const ops = %s;
  let computed = null;
  const reduce = typeof mod === "function" ? mod : (mod && typeof mod.reduce === "function" ? mod.reduce : null);
  if (reduce) {
    for (const op of ops) {
      const next = await reduce(st, op);
      if (next && typeof next === "object" && !Array.isArray(next)) {
        if (next.state && typeof next.state === "object" && !Array.isArray(next.state) && next.computed && typeof next.computed === "object") {
          st = next.state;
          computed = next.computed;
        } else {
          st = next;
        }
      }
    }
  }
  if (mod && typeof mod.compute === "function") {
    const c = await mod.compute(st);
    if (c && typeof c === "object" && !Array.isArray(c)) computed = c;
  }
  return { state: st, computed };
})().then(__epResolve, (e) => __epReject(e && e.message ? e.message : String(e)));
`, normalizeHandlerModule(scriptSrc), string(stJSON), string(opsJSON))

	raw, _, err := runMoeJSAsync(ctx, driver, nil)
	if err != nil {
		return state, nil, err
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return state, nil, nil
	}
	nextState := state
	if sm, ok := m["state"].(map[string]any); ok {
		nextState = sm
	}
	var computed map[string]any
	if cm, ok := m["computed"].(map[string]any); ok {
		computed = cm
	}
	return nextState, computed, nil
}

// applyServerOps applies incoming to s, but for the ones it has already,
// and returns those it applied.
func applyServerOps(s *ServerSnapshot, incoming []ServerOp, who Viewer) ([]ServerOp, error) {
	seenIDs := map[string]bool{}
	for _, op := range s.Journal {
		if op.ID != "" {
			seenIDs[op.ID] = true
		}
	}

	var applied []ServerOp
	now := time.Now().UTC().Truncate(time.Millisecond)
	for i, op := range incoming {
		if op.ID != "" && seenIDs[op.ID] {
			continue // idempotent retry
		}
		if op.ID == "" {
			op.ID = fmt.Sprintf("op-%d-%d", now.UnixMilli(), i)
		}
		s.Seq++
		op.Seq = s.Seq
		op.By = who.ID
		op.At = now
		switch op.Kind {
		case "", "set":
			op.Kind = "set"
			if op.Key != "" {
				s.State[op.Key] = op.Value
			}
		case "delete":
			if op.Key != "" {
				delete(s.State, op.Key)
			}
		case "merge":
			if m, ok := op.Value.(map[string]any); ok {
				for k, val := range m {
					if val == nil {
						delete(s.State, k)
					} else {
						s.State[k] = val
					}
				}
			}
		case "text":
			if op.Key == "" {
				return nil, errors.New("invalid_argument: text op requires key")
			}
			effOp := transformServerTextOp(op.TextOp, s.Journal, op.Key)
			op.TextOp = effOp
			next, terr := applyServerTextOp(s.Texts[op.Key], effOp)
			if terr != nil {
				return nil, terr
			}
			s.Texts[op.Key] = next
		case "custom":
			// Handled by the optional _server.js reducer
		default:
			return nil, fmt.Errorf("invalid_argument: unknown op kind %q", op.Kind)
		}
		s.Journal = append(s.Journal, op)
		seenIDs[op.ID] = true
		applied = append(applied, op)
	}
	return applied, nil
}

// since is s as an answer: its journal only after seq.
func (s *ServerSnapshot) since(seq int64) *ServerSnapshot {
	out := *s
	out.Journal = []ServerOp{}
	for _, op := range s.Journal {
		if op.Seq > seq {
			out.Journal = append(out.Journal, op)
		}
	}
	return &out
}

// serverTurns has the artifacts whose ops are being applied, each with a
// place its next sync waits for.
var (
	serverTurnsMu sync.Mutex
	serverTurns   = map[string]*serverTurn{}
)

type serverTurn struct {
	place chan struct{}
	n     int // syncs that hold or wait for it
}

// takeServerTurn waits until no other sync of id's is running, or ctx ends.
func takeServerTurn(ctx context.Context, id string) (func(), error) {
	serverTurnsMu.Lock()
	t := serverTurns[id]
	if t == nil {
		t = &serverTurn{place: make(chan struct{}, 1)}
		serverTurns[id] = t
	}
	t.n++
	serverTurnsMu.Unlock()
	leave := func() {
		serverTurnsMu.Lock()
		if t.n--; t.n == 0 {
			delete(serverTurns, id)
		}
		serverTurnsMu.Unlock()
	}
	select {
	case t.place <- struct{}{}:
		return func() { <-t.place; leave() }, nil
	case <-ctx.Done():
		leave()
		return nil, ctx.Err()
	}
}

// SyncServerOps applies a batch of idempotent client operations and returns the
// updated snapshot (with journal entries after sinceSeq).
//
// The page's reducer runs without the store's lock, which every other
// artifact waits for: syncs of one artifact go one after another, and what
// else changed its server state meanwhile (a file put, its data cleared)
// makes the ops apply again to the state as it is then.
func SyncServerOps(ctx context.Context, id string, version int, sinceSeq int64, incoming []ServerOp, who Viewer) (*ServerSnapshot, error) {
	if len(incoming) > maxServerOpsCall {
		return nil, fmt.Errorf("invalid_argument: at most %d ops per sync", maxServerOpsCall)
	}
	a, err := Get(id)
	if err != nil {
		return nil, err
	}
	cfg, err := serverScopeOf(a, version)
	if err != nil {
		return nil, err
	}
	v := a.Version(version)
	done, err := takeServerTurn(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("unavailable: %w", err)
	}
	defer done()

	for range 5 {
		s, err := readServer(id, cfg.Scope)
		if err != nil {
			return nil, err
		}
		was := s.Seq
		applied, err := applyServerOps(s, incoming, who)
		if err != nil {
			return nil, err
		}
		if len(applied) == 0 {
			return s.since(sinceSeq), nil
		}
		nextState, computed, rerr := runServerReducer(ctx, a, v.N, cfg.Entry, s.State, applied)
		if rerr != nil {
			return nil, fmt.Errorf("reducer_error: %w", rerr)
		}
		s.State = nextState
		if computed != nil {
			s.Computed = computed
		} else {
			// Default built-in computed metrics
			s.Computed["count"] = len(s.State)
			s.Computed["keys"] = len(s.State)
			s.Computed["seq"] = s.Seq
			s.Computed["textCount"] = len(s.Texts)
		}
		ok, err := writeServerOver(id, was, s)
		if err != nil {
			return nil, err
		}
		if ok {
			notifyServer(id, s.Seq)
			return s.since(sinceSeq), nil
		}
	}
	return nil, errors.New("unavailable: the page's server state kept changing; try again")
}

// PutServerFile stores or replaces a named file inside the artifact's server state.
func PutServerFile(id string, version int, name, contentType, text string) (ServerFileMeta, error) {
	a, err := Get(id)
	if err != nil {
		return ServerFileMeta{}, err
	}
	cfg, err := serverScopeOf(a, version)
	if err != nil {
		return ServerFileMeta{}, err
	}
	clean, err := CleanPath(name)
	if err != nil {
		return ServerFileMeta{}, err
	}
	if len(text) > maxServerTextLen {
		return ServerFileMeta{}, fmt.Errorf("too_large: server file inline text is at most %d bytes", maxServerTextLen)
	}
	if contentType == "" {
		contentType = "text/plain"
	}
	defer lock()()
	s, err := readServerUnlocked(id, cfg.Scope)
	if err != nil {
		return ServerFileMeta{}, err
	}
	s.Seq++
	meta := ServerFileMeta{
		Name:        clean,
		ContentType: contentType,
		Size:        int64(len(text)),
		Text:        text,
		UpdatedAt:   time.Now().UTC().Truncate(time.Millisecond),
	}
	s.Files[clean] = meta
	if err := writeServerUnlocked(id, s); err != nil {
		return ServerFileMeta{}, err
	}
	notifyServer(id, s.Seq)
	return meta, nil
}

// DeleteServerFile deletes a named file from the artifact's server state.
func DeleteServerFile(id string, version int, name string) (bool, error) {
	a, err := Get(id)
	if err != nil {
		return false, err
	}
	cfg, err := serverScopeOf(a, version)
	if err != nil {
		return false, err
	}
	clean, err := CleanPath(name)
	if err != nil {
		return false, err
	}
	defer lock()()
	s, err := readServerUnlocked(id, cfg.Scope)
	if err != nil {
		return false, err
	}
	if _, ok := s.Files[clean]; !ok {
		return false, nil
	}
	delete(s.Files, clean)
	s.Seq++
	if err := writeServerUnlocked(id, s); err != nil {
		return false, err
	}
	notifyServer(id, s.Seq)
	return true, nil
}
