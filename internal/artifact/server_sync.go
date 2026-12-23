package artifact

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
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
	maxServerJournal = 5000
	maxServerTextLen = 256 << 10
	maxServerOpsCall = 200
)

// ServerTextOp describes an atomic text mutation (set or splice).
type ServerTextOp struct {
	Set    *string `json:"set,omitempty"`
	Index  int     `json:"index,omitempty"`
	Delete int     `json:"delete,omitempty"`
	Insert string  `json:"insert,omitempty"`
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

func writeServerUnlocked(id string, s *ServerSnapshot) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return edit.WriteAtomic(serverStatePath(id), b)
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
	defer lock()()
	s, err := readServerUnlocked(id, cfg.Scope)
	if err != nil {
		return nil, err
	}
	out := &ServerSnapshot{
		Scope:    s.Scope,
		Seq:      s.Seq,
		State:    maps.Clone(s.State),
		Computed: maps.Clone(s.Computed),
		Texts:    maps.Clone(s.Texts),
		Files:    maps.Clone(s.Files),
		Journal:  []ServerOp{},
	}
	for _, op := range s.Journal {
		if op.Seq > sinceSeq {
			out.Journal = append(out.Journal, op)
		}
	}
	return out, nil
}

func applyServerTextOp(cur string, op *ServerTextOp) (string, error) {
	if op == nil {
		return cur, nil
	}
	if op.Set != nil {
		if len(*op.Set) > maxServerTextLen {
			return "", fmt.Errorf("text exceeds %d bytes", maxServerTextLen)
		}
		return *op.Set, nil
	}
	runes := []rune(cur)
	idx := min(max(op.Index, 0), len(runes))
	del := min(max(op.Delete, 0), len(runes)-idx)
	next := string(runes[:idx]) + op.Insert + string(runes[idx+del:])
	if len(next) > maxServerTextLen {
		return "", fmt.Errorf("text exceeds %d bytes", maxServerTextLen)
	}
	return next, nil
}

func runServerReducer(ctx context.Context, a *Artifact, version int, entry string, state map[string]any, applied []ServerOp) (map[string]any, map[string]any, error) {
	var scriptSrc string
	candidates := []string{"_server.js", "server.js"}
	if entry != "" {
		candidates = append([]string{entry}, candidates...)
	}
	for _, c := range candidates {
		p, _, err := File(a.ID, version, c)
		if err != nil {
			continue
		}
		b, rerr := os.ReadFile(p)
		if rerr == nil {
			scriptSrc = string(b)
			break
		}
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

// SyncServerOps applies a batch of idempotent client operations and returns the
// updated snapshot (with journal entries after sinceSeq).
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

	defer lock()()
	s, err := readServerUnlocked(id, cfg.Scope)
	if err != nil {
		return nil, err
	}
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
			next, terr := applyServerTextOp(s.Texts[op.Key], op.TextOp)
			if terr != nil {
				return nil, terr
			}
			s.Texts[op.Key] = next
		case "custom":
			// Handled by optional _server.js reducer below
		default:
			return nil, fmt.Errorf("invalid_argument: unknown op kind %q", op.Kind)
		}
		s.Journal = append(s.Journal, op)
		seenIDs[op.ID] = true
		applied = append(applied, op)
	}
	if len(s.Journal) > maxServerJournal {
		s.Journal = s.Journal[len(s.Journal)-maxServerJournal:]
	}

	if len(applied) > 0 {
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
		if err := writeServerUnlocked(id, s); err != nil {
			return nil, err
		}
		notifyServer(id, s.Seq)
	}

	out := &ServerSnapshot{
		Scope:    s.Scope,
		Seq:      s.Seq,
		State:    maps.Clone(s.State),
		Computed: maps.Clone(s.Computed),
		Texts:    maps.Clone(s.Texts),
		Files:    maps.Clone(s.Files),
		Journal:  []ServerOp{},
	}
	for _, op := range s.Journal {
		if op.Seq > sinceSeq {
			out.Journal = append(out.Journal, op)
		}
	}
	return out, nil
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
