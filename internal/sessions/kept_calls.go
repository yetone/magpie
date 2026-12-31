package sessions

import (
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/steady"
)

// The calls of session files that are no longer there. A call an agent made
// without magpie's gateway is counted only from the agent's own files, so a
// session deleted from the Sessions page (its files moved to the trash) took
// what it spent out of Usage with it (naibo303 on Discord: agy's numbers
// gone with its sessions). Delete keeps its calls' numbers here first, and
// every reader of the agents' calls reads them as one more source.
//
// Only numbers are kept: the agent, model, time, tokens, cost in credits,
// effort, the session and thread ids, the account a Codex rollout names,
// and the message, response and request ids that tell a call from another.
// No text, no folder and no file path (numbersOnly). The files stay on this
// computer: neither sync nor a backup carries the config folder's
// kept-calls/.
//
// kept-calls/<agent>/<YYYY-MM>.json holds an agent's calls of one month
// (UTC), so a read of the last 30 days opens two files an agent, and a file
// never holds more than a month: ~300 bytes a call, ~9 MB for a month of
// 1,000 calls a day. Nothing is pruned by age, since Usage's All shows
// every day; a call is kept once (keptKey), and dropped when its files come
// back (Restore).

// keptCallsDir is the folder the kept calls are in.
func keptCallsDir() string { return filepath.Join(settings.Dir(), "kept-calls") }

// keptAgent is an agent name that can name a folder.
var keptAgent = lazyre.New(`^[a-z0-9][a-z0-9-]{0,63}$`)

// keptMonth is a month file's name.
var keptMonth = lazyre.New(`^([0-9]{4})-([0-9]{2})\.json$`)

// keptDoc is a month file.
type keptDoc struct {
	Calls []keptCall `json:"calls"`
}

// keptCall is one kept call, and the trash entry whose files held it
// (Delete), so Restore takes it out again.
type keptCall struct {
	Trash string `json:"trash,omitempty"`
	Call
}

// keptValid is a month file that parses.
func keptValid(b []byte) bool { return lastgood.JSON(b) && lastgood.Into[keptDoc](b) }

// numbersOnly is c without what isn't a number or an id: an error's
// message, the folder, and where in its file it was.
func numbersOnly(c Call) Call {
	c.ErrorText, c.Cwd, c.File, c.From, c.To = "", "", "", 0, 0
	return c
}

// keptKey tells one call from another, the same call read again from a file
// moved elsewhere being the same: a Claude message id with its request id
// (two requests can share a message id, #9382), else the response id,
// else its session, time, model and tokens.
func keptKey(c *Call) string { return string(appendKeptKey(nil, c)) }

// appendKeptKey appends keptKey of c to b.
func appendKeptKey(b []byte, c *Call) []byte {
	b = append(b, c.Agent...)
	switch {
	case c.Msg != "":
		b = append(append(b, "\x00m\x00"...), c.Msg...)
		return append(append(b, 0), c.RequestID...)
	case c.ResponseID != "":
		return append(append(b, "\x00r\x00"...), c.ResponseID...)
	}
	b = append(append(b, "\x00s\x00"...), c.Session...)
	b = strconv.AppendInt(append(b, 0), c.Time.UnixNano(), 10)
	b = append(append(b, 0), c.Model...)
	sep := byte(0)
	for _, n := range [...]int{c.Input, c.Output, c.CacheRead, c.CacheWrite, c.Reasoning} {
		b = strconv.AppendInt(append(b, sep), int64(n), 10)
		sep = '/'
	}
	return b
}

// keptMonthOf is the month file c goes in.
func keptMonthOf(c *Call) string { return c.Time.UTC().Format("2006-01") }

// keptPath is the month file of agent's calls of month.
func keptPath(agent, month string) string {
	return filepath.Join(keptCallsDir(), agent, month+".json")
}

// isKeptPath says whether p is a month file of kept calls.
func isKeptPath(p string) bool {
	return keptMonth.MatchString(filepath.Base(p)) && filepath.Dir(filepath.Dir(p)) == keptCallsDir()
}

// keptListed is one month file there.
type keptListed struct {
	path, agent string
	start, end  time.Time // the month it holds
	size        int64
	mod         time.Time
}

// keptMonthFiles are the month files there, of the agents whose files are read.
func keptMonthFiles() []keptListed {
	root := keptCallsDir()
	agents, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []keptListed
	for _, a := range agents {
		if !a.IsDir() || !keptAgent.MatchString(a.Name()) || !Reads(a.Name()) {
			continue
		}
		months, _ := os.ReadDir(filepath.Join(root, a.Name()))
		for _, m := range months {
			if !keptMonth.MatchString(m.Name()) || !m.Type().IsRegular() {
				continue
			}
			start, err := time.Parse("2006-01", strings.TrimSuffix(m.Name(), ".json"))
			if err != nil {
				continue
			}
			fi, err := m.Info()
			if err != nil {
				continue
			}
			out = append(out, keptListed{path: filepath.Join(root, a.Name(), m.Name()), agent: a.Name(),
				start: start, end: start.AddDate(0, 1, 0), size: fi.Size(), mod: fi.ModTime()})
		}
	}
	return out
}

// keptReads are the month files read, by path: what each held when its
// size and time were these. Guarded by keptMu.
var (
	keptMu    sync.Mutex
	keptReads = map[string]*keptRead{}
	// keptWrite holds one change of the files at a time in this magpie
	// (the lock file, across magpies)
	keptWrite sync.Mutex
)

type keptRead struct {
	size     int64
	mod      time.Time
	calls    []keptCall      // never written to: a change makes a new slice
	sessions map[string]bool // the sessions calls are of
}

func newKeptRead(size int64, mod time.Time, calls []keptCall) *keptRead {
	r := &keptRead{size: size, mod: mod, calls: calls, sessions: map[string]bool{}}
	for i := range calls {
		r.sessions[calls[i].Session] = true
	}
	return r
}

// keptLoad is what the month file at path holds. A file that doesn't parse
// gives its last good generation (lastgood's .bak), and nothing when that
// doesn't either: it is never read as empty and written over, as
// keptChange copies it aside first. A file that can't be read now gives
// what it held when it last could.
func keptLoad(path string) []keptCall {
	if r := keptLoadRead(path); r != nil {
		return r.calls
	}
	return nil
}

// keptLoadRead is keptLoad's read of path, nil for none.
func keptLoadRead(path string) *keptRead {
	fi, err := os.Stat(path)
	keptMu.Lock()
	r := keptReads[path]
	if errors.Is(err, fs.ErrNotExist) {
		delete(keptReads, path)
		keptMu.Unlock()
		return nil
	}
	keptMu.Unlock()
	if err != nil {
		return r
	}
	if r != nil && r.size == fi.Size() && r.mod.Equal(fi.ModTime()) {
		return r
	}
	doc, err := keptReadFile(path)
	if err != nil && !errors.Is(err, lastgood.ErrUnreadable) {
		return r
	}
	if err != nil {
		log.Printf("sessions: kept calls %s: %v; none of its calls are counted", path, err)
	}
	r = newKeptRead(fi.Size(), fi.ModTime(), doc.Calls)
	keptMu.Lock()
	keptReads[path] = r
	keptMu.Unlock()
	return r
}

// keptReadFile parses the month file at path, or its last good generation.
func keptReadFile(path string) (keptDoc, error) {
	var doc keptDoc
	b, err := lastgood.Read(path, keptValid)
	if err != nil {
		return doc, err
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return keptDoc{}, &lastgood.UnreadableError{Path: path, Err: err}
	}
	return doc, nil
}

// keptChange changes the month file at path: change is given what it
// holds and gives what it is to hold, or false to leave it. A file there
// that doesn't parse, with no good last generation either, is copied
// aside (lastgood.Keep) before it is written over; one that can't be read
// for another reason stops the change. Called with keptWrite held.
func keptChange(path string, change func([]keptCall) ([]keptCall, bool)) error {
	doc, err := keptReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, lastgood.ErrUnreadable) {
		return err
	}
	calls, ok := change(doc.Calls)
	if !ok {
		return nil
	}
	if len(calls) == 0 {
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			return nil
		}
	}
	b, err := json.Marshal(keptDoc{Calls: calls})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := lastgood.Keep(path, keptValid, 0o600); err != nil {
		return err
	}
	if err := steady.WriteFile(path, b, 0o600); err != nil {
		return err
	}
	if fi, err := os.Stat(path); err == nil {
		keptMu.Lock()
		keptReads[path] = newKeptRead(fi.Size(), fi.ModTime(), calls)
		keptMu.Unlock()
	}
	return nil
}

// keptLock takes this magpie's and every other magpie's hold on the
// month files, for a change of them (kept_marks.go follows each).
func keptLock() func() {
	keptWrite.Lock()
	unlock, _ := filelock.Lock(filepath.Join(keptCallsDir(), ".lock"), filelock.Wait)
	keptChanging()
	return func() {
		keptChanged()
		unlock()
		keptWrite.Unlock()
	}
}

// keepCallNumbers keeps calls' numbers, each tagged with trash (the trash entry
// that holds their files, "" for none). A call kept already stays as it
// is. It gives the month files written, as "<agent>/<month>".
func keepCallNumbers(calls []Call, trash string) ([]string, error) {
	by := map[string][]Call{}
	for _, c := range calls {
		if !keptAgent.MatchString(c.Agent) {
			continue
		}
		k := c.Agent + "/" + keptMonthOf(&c)
		by[k] = append(by[k], numbersOnly(c))
	}
	if len(by) == 0 {
		return nil, nil
	}
	months := make([]string, 0, len(by))
	for k := range by {
		months = append(months, k)
	}
	slices.Sort(months)
	defer keptLock()()
	var wrote []string
	for _, k := range months {
		agent, month, _ := strings.Cut(k, "/")
		err := keptChange(keptPath(agent, month), func(had []keptCall) ([]keptCall, bool) {
			// a call kept already isn't kept twice, but two calls alike
			// (no id, the same time and tokens) are two
			there := make(map[string]int, len(had))
			for i := range had {
				there[keptKey(&had[i].Call)]++
			}
			seen := map[string]int{}
			out := slices.Clip(had)
			for _, c := range by[k] {
				key := keptKey(&c)
				if seen[key]++; seen[key] > there[key] {
					out = append(out, keptCall{Trash: trash, Call: c})
				}
			}
			return out, len(out) > len(had)
		})
		if err != nil {
			return wrote, err
		}
		wrote = append(wrote, k)
	}
	return wrote, nil
}

// unkeepTrash takes out the calls kept with trash's tag, from the month
// files named ("<agent>/<month>", as keepCallNumbers gives them).
func unkeepTrash(trash string, months []string) error {
	if trash == "" || len(months) == 0 {
		return nil
	}
	defer keptLock()()
	var errs []error
	for _, k := range months {
		agent, month, ok := strings.Cut(k, "/")
		if !ok || !keptAgent.MatchString(agent) || !keptMonth.MatchString(month+".json") {
			continue
		}
		errs = append(errs, keptChange(keptPath(agent, month), func(had []keptCall) ([]keptCall, bool) {
			out := slices.DeleteFunc(slices.Clone(had), func(c keptCall) bool { return c.Trash == trash })
			return out, len(out) < len(had)
		}))
	}
	return errors.Join(errs...)
}

// keptCallsOf are the kept calls of agent ("" for every agent's) since,
// of the agents whose files are read.
func keptCallsOf(since time.Time, agent string) []Call {
	var out []Call
	for _, f := range keptMonthFiles() {
		if agent != "" && f.agent != agent || !since.IsZero() && !f.end.After(since) {
			continue
		}
		for _, c := range keptLoad(f.path) {
			if c.Agent == f.agent && (since.IsZero() || !c.Time.Before(since)) {
				out = append(out, c.Call)
			}
		}
	}
	return out
}

// withKept adds to live, the calls read from the agents' files since, the
// kept ones of agent ("" for all) since that none of them is: one with the
// same message id or keptKey. live is sorted again as callsFor sorts it.
func withKept(live []Call, since time.Time, agent string) []Call {
	kept := keptCallsOf(since, agent)
	if len(kept) == 0 {
		return live
	}
	out, again := mergeKept(live, kept)
	keptDrop(again, 0)
	return out
}

// mergeKept returns the combined calls and the kept ones found live again.
func mergeKept(live, kept []Call) ([]Call, []Call) {
	// only the live calls of a session some kept call is of can be one
	sessions := map[[2]string]bool{}
	for i := range kept {
		sessions[[2]string{kept[i].Agent, kept[i].Session}] = true
	}
	// a live call alike takes out every kept call alike: its file is back
	// (moved, put back). One for one would take one more out on each read,
	// so what is counted would shrink read by read.
	// msgs holds only the live calls of a message some kept call is of:
	// has asks of a message only its own calls, in their order. Every
	// live call's was a map of the period's every message, ~164MB made
	// on an All page's first read on a test Mac's history.
	keptMsgs := map[string]struct{}{}
	for i := range kept {
		if kept[i].Msg != "" {
			keptMsgs[kept[i].Msg] = struct{}{}
		}
	}
	msgs, keys := newMsgCalls(), map[string]bool{}
	for i := range live {
		c := &live[i]
		if _, ok := keptMsgs[c.Msg]; ok && c.Msg != "" {
			msgs.seen(c)
		}
		if sessions[[2]string{c.Agent, c.Session}] {
			keys[keptKey(c)] = true
		}
	}
	n := len(live)
	var again []Call // kept, and read from a live file too
	kmsgs := newMsgCalls()
	for i := range kept {
		c := &kept[i]
		if c.Msg != "" && msgs.has(c) || keys[keptKey(c)] {
			again = append(again, *c)
			continue
		}
		if c.Msg != "" && kmsgs.seen(c) {
			continue
		}
		live = append(live, *c)
	}
	if len(live) > n {
		sortCalls(live)
	}
	return live, again
}

// keptSessions are the sessions of the kept calls, by agent.
func keptSessions() map[string]map[string]bool { return keptSessionsIn(keptMonthFiles()) }

// keptSessionsIn is keptSessions of the month files listed.
func keptSessionsIn(months []keptListed) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for _, f := range months {
		r := keptLoadRead(f.path)
		if r == nil || len(r.sessions) == 0 {
			continue
		}
		if out[f.agent] == nil {
			out[f.agent] = map[string]bool{}
		}
		for s := range r.sessions {
			out[f.agent][s] = true
		}
	}
	return out
}

// keptDrop takes out the kept calls that are one of calls (keptKey): calls
// read from a live file again. A month file none of them is in is left
// unread and unwritten. It gives the month files' stamp (keptStamp) as it
// left them, and whether what it took out is all that changed since they
// were at stamp.
func keptDrop(calls []Call, stamp uint64) (left uint64, only bool) {
	by := map[string]map[string]bool{}
	for i := range calls {
		c := &calls[i]
		if !keptAgent.MatchString(c.Agent) {
			continue
		}
		p := keptPath(c.Agent, keptMonthOf(c))
		if by[p] == nil {
			by[p] = map[string]bool{}
		}
		by[p][keptKey(c)] = true
	}
	var some []string
	for p, keys := range by {
		for _, c := range keptLoad(p) {
			if keys[keptKey(&c.Call)] {
				some = append(some, p)
				break
			}
		}
	}
	if len(some) == 0 {
		return stamp, keptNow() == stamp
	}
	slices.Sort(some)
	defer keptLock()()
	only = keptNow() == stamp
	for _, p := range some {
		keys := by[p]
		err := keptChange(p, func(had []keptCall) ([]keptCall, bool) {
			out := slices.DeleteFunc(slices.Clone(had), func(c keptCall) bool { return keys[keptKey(&c.Call)] })
			return out, len(out) < len(had)
		})
		if err != nil {
			log.Printf("sessions: kept calls read again from their files stay in %s: %v", p, err)
			only = false
		}
	}
	return keptChanged(), only
}

// keptSources are the month files as call sources, read by ReadCallSource.
func keptSources() []CallSource {
	fs := keptMonthFiles()
	out := make([]CallSource, 0, len(fs))
	for _, f := range fs {
		if r := keptLoadRead(f.path); r != nil && len(r.calls) == 0 {
			continue // every call taken out again (read again, restored)
		}
		out = append(out, CallSource{Path: f.path, Key: "kept:" + f.agent, Agent: f.agent, Size: f.size, Modified: f.mod})
	}
	return out
}

// readKeptSource is the calls of a month file listed by keptSources.
func readKeptSource(s CallSource) []Call {
	cs := keptLoad(s.Path)
	out := make([]Call, 0, len(cs))
	for _, c := range cs {
		if c.Agent == s.Agent {
			out = append(out, c.Call)
		}
	}
	return out
}

// forgetKeptReads lets go of the month files read: another HOME's.
func forgetKeptReads() {
	keptMu.Lock()
	keptReads = map[string]*keptRead{}
	keptMu.Unlock()
}

// sortCalls sorts cs newest first, as callsFor gives them.
func sortCalls(out []Call) {
	if len(out) < 2 {
		return
	}
	i := 1
	for i < len(out) && callBefore(&out[i-1], &out[i]) <= 0 {
		i++
	}
	if i == len(out) {
		return // in order already, as a stable sort would leave it
	}
	if len(out) > math.MaxInt32 {
		sort.SliceStable(out, func(i, j int) bool { return callBefore(&out[i], &out[j]) < 0 })
		return
	}
	// sort.SliceStable moved the ~380-byte calls themselves, by
	// reflection, many times over: 1.08 s for a test Mac's 1.2M calls of
	// a cold All read, files read oldest first and the calls wanted
	// newest first. A 16-byte key of each call's time and place is sorted
	// instead (30 ms), its place breaking the last tie as a stable sort's
	// order would, and each call is then moved once.
	type key struct {
		sec      int64
		nsec, at int32
	}
	keys := make([]key, len(out))
	for i := range out {
		keys[i] = key{out[i].Time.Unix(), int32(out[i].Time.Nanosecond()), int32(i)}
	}
	order := func(a, b key) int {
		if a.sec != b.sec {
			return cmp.Compare(b.sec, a.sec)
		}
		if a.nsec != b.nsec {
			return cmp.Compare(b.nsec, a.nsec)
		}
		if c := callBefore(&out[a.at], &out[b.at]); c != 0 {
			return c
		}
		return cmp.Compare(a.at, b.at)
	}
	slices.SortFunc(keys, order)
	// keys[i].at is the call that goes to i: each cycle is followed once
	for i := range keys {
		if keys[i].at < 0 || int(keys[i].at) == i {
			continue
		}
		held, j := out[i], i
		for {
			k := int(keys[j].at)
			keys[j].at = -1
			if k == i {
				out[j] = held
				break
			}
			out[j] = out[k]
			j = k
		}
	}
}

// callBefore is sortCalls' order of two calls: the later first, and of
// one time the greater File, then the greater To.
func callBefore(a, b *Call) int {
	if !a.Time.Equal(b.Time) {
		if a.Time.After(b.Time) {
			return -1
		}
		return 1
	}
	if a.File != b.File {
		return -cmp.Compare(a.File, b.File)
	}
	return -cmp.Compare(a.To, b.To)
}
