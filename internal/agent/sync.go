package agent

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io"
	"log"
	"reflect"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"
	"weak"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"gopkg.in/yaml.v3"
)

// Most agents can't ask the gateway which models it has: magpie writes the
// catalog into a file of the agent's own (Pi's models.json, OpenCode's
// provider block, Codex's model catalog …) when a model is picked through
// magpie. That list was the catalog as it was then, so a provider added
// later never reached the agent, and one removed stayed listed. SyncCatalog
// rewrites each such list whenever the catalog may have changed.

var syncing struct {
	sync.Mutex
	running, again bool
	// stuck is the steps of a round (an agent's sync, by its id) that
	// hadn't ended syncStall after they started; later rounds go on
	// without them until they end
	stuck map[string]bool
}

// syncStall is how long a round waits on one step, an agent's sync, before
// it goes on to the next without it. A sync that never ended (a file
// another program holds, a wsl.exe or a plugin's host that doesn't
// answer) held the round, and every later round asked for while it ran
// waited behind it: the model lists of every agent, Claude Desktop's
// inferenceModels too, stayed as they were until magpie was restarted.
var syncStall = time.Minute

// syncAgents is the agents a round syncs: All, a var so a test can put
// one in it.
var syncAgents = All

// SyncCatalog brings every model list magpie wrote into an agent's files up
// to the catalog as it is now. It is what catalog.Changed is set to, so a
// provider saved or removed, or a vendor's list fetched anew, reaches the
// agents; one already running asks for another round rather than waiting.
// Errors are left for the picker: a file magpie can't write now is one the
// next change, or a pick, writes. A step that panics, or doesn't end
// (syncStall), is left behind and the round goes on, so one agent's sync
// never stops the others' for the rest of magpie's run.
func SyncCatalog() {
	syncing.Lock()
	if syncing.running {
		syncing.again = true
		syncing.Unlock()
		return
	}
	syncing.running = true
	syncing.Unlock()
	for {
		syncRound()
		syncing.Lock()
		if !syncing.again {
			syncing.running = false
			syncing.Unlock()
			return
		}
		syncing.again = false
		syncing.Unlock()
	}
}

// syncRound is one round of SyncCatalog.
func syncRound() {
	// what start-up left to be moved in the same files, first
	syncStep("moves", MakeMoves)
	syncStep("codex-twins", ConnectCodexTwins)
	// the catalog built once for every agent's lists, not for each
	// look-up of each (thousands at magpie's start, with 30 providers)
	release := provider.Hold()
	defer release()
	// and each agent's files looked at once a round, not each time one is
	// asked about (#1665: settings.json hundreds of times a round); a
	// write is made from what is on the disk (edit.Read)
	unhold := filememo.Hold()
	defer unhold()
	var renaming, found map[string]bool
	if syncStep("found-groups", func() { found = setToFoundGroups() }) {
		renaming = found
	}
	var agents, all []*Agent
	if syncStep("agents", func() { all = syncAgents() }) {
		agents = all
	}
	for _, a := range agents {
		syncStep(a.ID, func() {
			// a provider named magpie written by hand is the user's, its
			// model list too (handWired)
			if a.Sync != nil && !a.handWired() && (!a.ListOnly || a.Wired()) {
				_ = synced(a.Sync)
			}
			// a field magpie set to a found group's id before (autoref.go)
			if renaming[a.ID] {
				a.renameFoundGroups()
			}
		})
	}
	syncStep("codex-catalogs", syncOtherCodexCatalogs)
	syncStep("private-keys", func() { keepKeysPrivate(agents) })
}

// syncStep runs a round's step named name, unless it is still running from
// an earlier round, and is whether it ended: a panic is logged and ends
// it, and one still running after syncStall is left to end on its own,
// skipped by the rounds until it does.
func syncStep(name string, step func()) bool {
	syncing.Lock()
	if syncing.stuck[name] {
		syncing.Unlock()
		return false
	}
	syncing.Unlock()
	var ended bool // under syncing's lock
	done := make(chan struct{})
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("agents' model lists: %s: %v\n%s", name, r, debug.Stack())
			}
			syncing.Lock()
			ended = true
			if syncing.stuck[name] {
				delete(syncing.stuck, name)
				log.Printf("agents' model lists: %s ended", name)
			}
			syncing.Unlock()
			close(done)
		}()
		step()
	}()
	t := time.NewTimer(syncStall)
	defer t.Stop()
	select {
	case <-done:
		return true
	case <-t.C:
	}
	syncing.Lock()
	defer syncing.Unlock()
	if ended {
		return true
	}
	if syncing.stuck == nil {
		syncing.stuck = map[string]bool{}
	}
	syncing.stuck[name] = true
	log.Printf("agents' model lists: %s hasn't ended after %s; the other agents' go on without it", name, syncStall)
	return false
}

// soon counts the SyncCatalogSoon rounds not done yet. Not a WaitGroup:
// a save may start one while a command's end waits for them.
var soon struct {
	sync.Mutex
	n    int
	idle *sync.Cond
}

func init() {
	soon.idle = sync.NewCond(&soon.Mutex)
	// a round behind a test's last save lists the plugins' models and has
	// their accounts' usage read: a test's end waits for it before the
	// reads it began (#10390)
	plugin.OnSettle(SyncCatalogSettled)
}

// SyncCatalogSoon is SyncCatalog behind the caller, which is what
// catalog.Changed is set to: a group or a provider saved answers at once,
// and the agents' files follow a moment later. The sync builds every
// agent's lists and writes the ones that differ. On Windows a file another
// program holds open refuses the rename over it, and steady.Rename waits
// half a second on each such file before giving up; in WSL each file is
// read and written through wsl.exe and \\wsl.localhost. A save that waited
// on it took seconds now and then on Windows, while an agent was at work
// (CyberCaius on Discord: 路由组和供应商编辑保存有时候保存会卡很久). A sync
// already running takes the change in its next round, as SyncCatalog does.
func SyncCatalogSoon() {
	soon.Lock()
	soon.n++
	soon.Unlock()
	go func() {
		defer func() {
			soon.Lock()
			if soon.n--; soon.n == 0 {
				soon.idle.Broadcast()
			}
			soon.Unlock()
		}()
		SyncCatalog()
	}()
}

// SyncCatalogSettled waits for every SyncCatalogSoon round started so far:
// a command that saved something ends with the agents' files written.
func SyncCatalogSettled() {
	soon.Lock()
	for soon.n > 0 {
		soon.idle.Wait()
	}
	soon.Unlock()
}

// syncJSON rewrites the value at key of a JSON file, if the file has one
// there and it differs: an agent that watches its files isn't told of a
// change that isn't one.
func syncJSON(path, key string, value func() any) error {
	cur, ok := edit.GetJSON(path, key)
	if !ok {
		return nil
	}
	v := value()
	if sameJSON(cur, v) {
		return nil
	}
	return edit.SetJSON(path, edit.KV{Path: key, Value: v})
}

// theirsKept is value, magpie's provider block for the agent, with what
// else the block at key of the JSON file holds kept: a key magpie doesn't
// write there, at any depth, is the user's or another tool's (Pi's
// providers.magpie.compat.sendSessionAffinityHeaders, which
// pi-cache-optimizer adds, #1103) and stays. The keys named in whole (the
// model list) are magpie's alone, so a model gone from the catalog leaves
// the agent's list.
func theirsKept(path, key string, value func() any, whole ...string) func() any {
	return func() any {
		v := value()
		cur, ok := edit.GetJSON(path, key)
		if !ok {
			return v
		}
		var have, want map[string]json.RawMessage
		b, err := json.Marshal(v)
		if err != nil || json.Unmarshal([]byte(cur), &have) != nil || have == nil || json.Unmarshal(b, &want) != nil || want == nil {
			return v
		}
		return mergeTheirs(have, want, whole)
	}
}

// mergeTheirs is want with each key of have that want lacks, objects in
// both merged alike; a key named in whole is want's as it is.
func mergeTheirs(have, want map[string]json.RawMessage, whole []string) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(have)+len(want))
	for k, w := range want {
		out[k] = w
	}
	for k, h := range have {
		w, ok := want[k]
		if !ok {
			out[k] = h
			continue
		}
		if slices.Contains(whole, k) {
			continue
		}
		var hm, wm map[string]json.RawMessage
		if json.Unmarshal(h, &hm) != nil || hm == nil || json.Unmarshal(w, &wm) != nil || wm == nil {
			continue
		}
		if b, err := json.Marshal(mergeTheirs(hm, wm, nil)); err == nil {
			out[k] = b
		}
	}
	return out
}

// syncJSONInOrder is syncJSON for a block whose keys' order the agent reads
// (OpenCode lists a model's variants in theirs): one that says the same in
// another order is rewritten too, as an older magpie wrote the variants
// alphabetically (#713).
func syncJSONInOrder(path, key string, value func() any) error {
	cur, ok := edit.GetJSON(path, key)
	if !ok {
		return nil
	}
	v := value()
	if sameJSON(cur, v) && sameOrder(cur, v) {
		return nil
	}
	return edit.SetJSON(path, edit.KV{Path: key, Value: v})
}

// sameOrder reports whether raw JSON and what v marshals to read alike token
// by token, keys in the same order; whitespace and escapes aside.
func sameOrder(raw string, v any) bool {
	b, err := json.Marshal(v)
	if err != nil {
		return false
	}
	x, y := json.NewDecoder(strings.NewReader(raw)), json.NewDecoder(bytes.NewReader(b))
	x.UseNumber()
	y.UseNumber()
	for {
		a, errA := x.Token()
		c, errC := y.Token()
		if errA != nil || errC != nil {
			return errA == io.EOF && errC == io.EOF
		}
		if a != c {
			return false
		}
	}
}

// sameJSON reports whether raw JSON says what v marshals to.
func sameJSON(raw string, v any) bool {
	b, err := json.Marshal(v)
	if err != nil {
		return false
	}
	var x, y any
	if json.Unmarshal([]byte(raw), &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

// yamlKept is value laid over the mapping at key in a YAML file, as
// theirsKept does for JSON: a key magpie doesn't write stays as the user, or
// the app itself, left it, and mappings in both are merged alike. The keys
// named in own are magpie's: its value, or none when it writes none (#2030's
// siblings: Hermes writes default_model into magpie's entry itself, and a
// whole rewrite dropped it).
func yamlKept(path, key string, value any, own ...string) any {
	raw, err := edit.Read(path)
	if err != nil || raw == nil {
		return value
	}
	var doc any
	if yaml.Unmarshal(raw, &doc) != nil {
		return value
	}
	for _, k := range strings.Split(key, ".") {
		m, _ := doc.(map[string]any)
		if doc = m[k]; doc == nil {
			return value
		}
	}
	have, ok := doc.(map[string]any)
	if !ok {
		return value
	}
	var want map[string]any
	b, err := yaml.Marshal(value)
	if err != nil || yaml.Unmarshal(b, &want) != nil || want == nil {
		return value
	}
	return mergeKept(have, want, own)
}

// mergeKept is want with each key of have that want lacks, mappings in both
// merged alike; a key named in own is want's, or gone. have and want are
// decoded JSON or YAML.
func mergeKept(have, want map[string]any, own []string) map[string]any {
	out := make(map[string]any, len(have)+len(want))
	for k, w := range want {
		out[k] = w
	}
	for k, h := range have {
		if slices.Contains(own, k) {
			// magpie's key for the gateway, where the user put a key of
			// the gateway's own instead: theirs stays (keyHolds)
			if hs, ok := h.(string); ok {
				if ws, ok := want[k].(string); ok && hs != ws && keyHolds(hs, ws) {
					out[k] = hs
				}
			}
			continue
		}
		w, ok := want[k]
		if !ok {
			out[k] = h
			continue
		}
		hm, hok := h.(map[string]any)
		wm, wok := w.(map[string]any)
		if hok && wok {
			out[k] = mergeKept(hm, wm, nil)
		}
	}
	return out
}

// syncYAML is syncJSON for a YAML file: one of the place's, or its text in
// memory while a change to it is made (place.once).
//
// A round that finds the file as magpie would write it parsed the whole
// file and what it would write again to say so: with omp's models.yml of
// every model magpie serves (165 KB), 12 MB and 28 ms a round. The file's
// parse is now kept with the file (filememo), and a round that finds the
// same parse and the same value as the last one that read alike skips the
// compare: 4 MB.
func syncYAML(p place, path, key string, value func() any) error {
	d, err := edit.ReadNow("sync yaml", path, parseYAMLDoc)
	if err != nil || !d.ok {
		return nil
	}
	doc := d.v
	for _, k := range strings.Split(key, ".") {
		m, _ := doc.(map[string]any)
		if doc = m[k]; doc == nil {
			return nil
		}
	}
	v := value()
	b, err := yaml.Marshal(v)
	if err != nil {
		return err
	}
	seen := yamlSeen{weak.Make(d), sha256.Sum256(b)}
	at := p.real(path) + "\x00" + key
	yamlAlike.Lock()
	same := yamlAlike.m[at] == seen
	yamlAlike.Unlock()
	if same {
		return nil
	}
	var want any
	if yaml.Unmarshal(b, &want) == nil && reflect.DeepEqual(doc, want) {
		yamlAlike.Lock()
		if yamlAlike.m == nil {
			yamlAlike.m = map[string]yamlSeen{}
		}
		yamlAlike.m[at] = seen
		yamlAlike.Unlock()
		return nil
	}
	return edit.SetYAML(path, edit.KV{Path: key, Value: v})
}

// yamlDoc is a YAML file as syncYAML reads it, kept with the file and
// shared, so read only. ok is false for a file that isn't YAML.
type yamlDoc struct {
	v  any
	ok bool
}

func parseYAMLDoc(b []byte) (*yamlDoc, error) {
	var v any
	if yaml.Unmarshal(edit.TrimBOM(b), &v) != nil {
		return &yamlDoc{}, nil
	}
	return &yamlDoc{v: v, ok: true}, nil
}

// yamlAlike is, per file and key, the parse of the file and the sum of what
// magpie would write there the last time a round found them alike. The
// parse is held weakly: a parse filememo let go of is never the one read
// next, and isn't kept for this.
var yamlAlike struct {
	sync.Mutex
	m map[string]yamlSeen
}

type yamlSeen struct {
	doc weak.Pointer[yamlDoc]
	sum [sha256.Size]byte
}
