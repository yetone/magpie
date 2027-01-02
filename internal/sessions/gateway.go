package sessions

// Gateway conversations are a separate, opt-in local store, not native agent
// files or the usage ledger. IDs are hashed before they become path components.

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
)

const gatewayTurnMax = 1 << 20

// gatewaySessionMax is the default store limit (256 MiB), kept for quota tests.
// A session's own day file follows settings.GatewayKeepBytes() rather than
// staying capped at this default when the user raises or removes the limit.
const gatewaySessionMax = settings.GatewayKeepMBDefault << 20

// gatewayCutoff is the oldest a recorded turn may be at now, as the user
// set (settings.GatewayKeepDays); the zero time when they are kept for
// ever.
func gatewayCutoff(s settings.Settings, now time.Time) time.Time {
	keep, ok := s.GatewayKeep()
	if !ok {
		return time.Time{}
	}
	return now.Add(-keep)
}

// gatewayDayGone says whether a day's folder (its UTC date) is all
// before cutoff.
func gatewayDayGone(day string, cutoff time.Time) bool {
	if cutoff.IsZero() {
		return false
	}
	date, err := time.Parse(time.DateOnly, day)
	return err == nil && !date.Add(24*time.Hour).After(cutoff)
}

// gatewayDays are the day folders of root that may hold turns after
// cutoff, newest first.
func gatewayDays(root string, cutoff time.Time) ([]string, error) {
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var days []string
	for _, e := range entries {
		if _, err := time.Parse(time.DateOnly, e.Name()); err == nil && e.IsDir() && !gatewayDayGone(e.Name(), cutoff) {
			days = append(days, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(days)))
	return days, nil
}

var gatewayMu sync.Mutex
var gatewayGeneration uint64 = 1

// GatewayTurn is one captured client-facing exchange. Input may include replayed
// history; Output is only this request's reply. It is not a native session.
// Kind is what a call the agent made for itself is (a compaction, a title,
// a guardian review, a subagent's turn…), "" for a turn the user asked:
// recorded since the search of what the user typed (SearchGatewayTyped).
type GatewayTurn struct {
	Agent   string    `json:"agent"`
	Session string    `json:"session"`
	Time    time.Time `json:"time"`
	Model   string    `json:"model"`
	Status  int       `json:"status"`
	Kind    string    `json:"kind,omitempty"`
	Input   []Part    `json:"input"`
	Output  []Part    `json:"output"`
	Cut     bool      `json:"cut,omitempty"`
	// History counts non-system parts retained before the new question
	// when the input budget cut the replayed history short.
	History int `json:"history,omitempty"`
	// From is where the gateway judged the request to come from, FromHere
	// or FromElsewhere; "" in a turn recorded before #12244. Key is the id
	// of the gateway key it carried, "" for none.
	From string `json:"from,omitempty"`
	Key  string `json:"key,omitempty"`
}

// A turn's From: an agent on this computer, or one on another (another
// magpie's, a proxy's, or a client there that called this gateway).
const (
	FromHere      = "here"
	FromElsewhere = "elsewhere"
)

// GatewayOrigin is where the turns recorded of a session came from.
type GatewayOrigin struct {
	// Keys are the gateway keys the turns from another computer carried,
	// each once, "" for a turn with none
	Keys []string
	// Unsaid is the oldest turn that doesn't say where it came from
	// (recorded before GatewayTurn.From), zero when all do
	Unsaid time.Time
}

// GatewayOriginOf reads where every turn recorded of agent's session id
// came from, those past the retention and not yet swept too.
func GatewayOriginOf(agent, id string) (GatewayOrigin, error) {
	var o GatewayOrigin
	if agent == "" || id == "" {
		return o, errors.New("no such session")
	}
	gatewayMu.Lock()
	defer gatewayMu.Unlock()
	_, err := gatewayEach(agent, id, time.Time{}, func(turn GatewayTurn) bool {
		switch {
		case turn.From == FromHere:
		case turn.From != "":
			if !slices.Contains(o.Keys, turn.Key) {
				o.Keys = append(o.Keys, turn.Key)
			}
		case o.Unsaid.IsZero() || turn.Time.Before(o.Unsaid):
			o.Unsaid = turn.Time
		}
		return true
	})
	return o, err
}

func gatewayDir() string { return filepath.Join(settings.Dir(), "gateway-conversations") }

func gatewayIdentity(agent, id string) string {
	b, _ := json.Marshal([]string{agent, id})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// gatewayPartBudget is what each direction of a turn keeps, so history
// cannot crowd out the reply.
const gatewayPartBudget = 64 << 10

// gatewayAsked is where the request's own user text is: the text parts of
// the user message it ends on, the run of user parts at its end. A request
// that ends on a tool's result (a "tool" part) carries on a turn and asks
// nothing new: the question that started it was the end of the request
// before, and was kept there. Kept again here, with the history before it
// left out, the transcript couldn't tell it was history and showed it
// twice (choco9527, #6541).
func gatewayAsked(parts []Part) []int {
	var asked []int
	said := false
	for i := len(parts) - 1; i >= 0 && parts[i].Role == "user"; i-- {
		if parts[i].Kind == "text" {
			asked = append(asked, i)
			said = said || strings.TrimSpace(parts[i].Text) != ""
		}
	}
	if !said {
		return nil
	}
	return asked
}

// gatewayBound scrubs parts and keeps them within gatewayPartBudget, in
// their own order. With asked, the request's own user text is kept first
// and what is left goes to the rest in order: a system prompt and tool list
// over the budget would otherwise leave a short new question out, so it
// could be neither read nor searched (#6541). Every message is the end of
// the request sent right after it, so each is recorded at least once.
// Several asked parts over the budget share it evenly, smallest first, so a
// long reminder beside the question cannot take it all.
func gatewayBound(parts []Part, asked bool) ([]Part, bool) {
	out, cut, _ := gatewayBoundHistory(parts, asked)
	return out, cut
}

func gatewayBoundHistory(parts []Part, asked bool) ([]Part, bool, int) {
	const each = 128 // a part's own cost beside its text and name
	left := gatewayPartBudget
	cut := false
	kept := make([]bool, len(parts))
	out := make([]Part, len(parts))
	take := func(i, n int) {
		p := parts[i]
		p.Text = string(redact.ScrubJSON([]byte(p.Text)))
		p.Name = redact.Scrub(p.Name)
		n = max(n, 0)
		if len(p.Text) > n {
			for n > 0 && !utf8.ValidString(p.Text[:n]) {
				n--
			}
			p.Cut += utf8.RuneCountInString(p.Text[n:])
			p.Text = p.Text[:n]
			cut = true
		}
		left -= len(p.Text) + len(p.Name) + each
		kept[i], out[i] = true, p
	}
	start := 0
	if asked {
		idx := gatewayAsked(parts)
		// Locate the final user message before truncation can make two
		// separate questions look like one run of user parts.
		if len(idx) != 0 {
			start = idx[len(idx)-1]
			for start > 0 && parts[start-1].Role == "user" {
				start--
			}
		}
		size := func(i int) int { return len(parts[i].Text) + len(parts[i].Name) }
		slices.SortStableFunc(idx, func(a, b int) int { return size(a) - size(b) })
		for k, i := range idx {
			take(i, max(left, 0)/(len(idx)-k)-len(parts[i].Name)-each)
		}
	}
	for i := range parts {
		if kept[i] {
			continue
		}
		if left <= 0 {
			cut = true
			continue
		}
		take(i, left)
	}
	history := 0
	res := []Part{}
	for i, ok := range kept {
		// an asked part given no room at all is left out, not kept empty
		if ok && (out[i].Text != "" || parts[i].Text == "") {
			if cut && i < start && parts[i].Role != "system" {
				history++
			}
			res = append(res, out[i])
		}
	}
	return res, cut, history
}

// SaveGatewayTurn keeps a bounded, scrubbed exchange. Recording is checked again
// under the same lock as disable-and-clear, so in-flight requests cannot refill it.
func SaveGatewayTurn(turn GatewayTurn) error {
	return saveGatewayTurn(turn, GatewayRecordingGeneration())
}

// GatewayRecordingGeneration returns the current consent generation. A
// request captures it when recording starts and must present the same value
// when saving, so clearing and re-enabling recording cannot resurrect old data.
func GatewayRecordingGeneration() uint64 {
	gatewayMu.Lock()
	defer gatewayMu.Unlock()
	return gatewayGeneration
}

func SaveGatewayTurnGeneration(turn GatewayTurn, generation uint64) error {
	return saveGatewayTurn(turn, generation)
}

func saveGatewayTurn(turn GatewayTurn, generation uint64) error {
	gatewayMu.Lock()
	allowed := settings.Shared().GatewayConversations && generation == gatewayGeneration
	gatewayMu.Unlock()
	if !allowed || turn.Agent == "" || turn.Session == "" {
		return nil
	}
	if turn.Time.IsZero() {
		turn.Time = time.Now()
	}
	if cutoff := gatewayCutoff(settings.Shared(), time.Now()); turn.Time.Before(cutoff) {
		return nil
	}
	var cut bool
	turn.Input, cut, turn.History = gatewayBoundHistory(turn.Input, true)
	turn.Cut = turn.Cut || cut
	turn.Output, cut = gatewayBound(turn.Output, false)
	turn.Cut = turn.Cut || cut
	b, err := json.Marshal(turn)
	if err != nil {
		return err
	}
	if len(b) > gatewayTurnMax {
		return errors.New("gateway conversation exceeds storage limit")
	}
	gatewayMu.Lock()
	defer gatewayMu.Unlock()
	if generation != gatewayGeneration || !settings.Shared().GatewayConversations {
		return nil
	}
	dir := filepath.Join(gatewayDir(), turn.Time.UTC().Format(time.DateOnly), gatewayIdentity(turn.Agent, turn.Session))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// Append one bounded line; the cost is independent of other sessions and
	// of this session's earlier turns. Cleanup runs outside the request path.
	// Not O_APPEND: on Windows that opens the file for appending only, and
	// the truncate below, which drops a cut-off last line, is refused
	// ("Access is denied"), so every later turn of the session failed.
	// The line is written at the end found instead; gatewayMu keeps
	// another save from writing between.
	path := filepath.Join(dir, "turns.jsonl")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	end, err := gatewayCompleteSize(f, info.Size())
	if err != nil {
		return err
	}
	// no more than the store limit the user set; unlimited (-1) has no cap
	if most, ok := settings.Shared().GatewayKeepBytes(); ok && end+int64(len(b))+1 > most {
		return errors.New("gateway session exceeds storage limit")
	}
	// A process interrupted mid-append must not poison all later turns.
	if end != info.Size() {
		if err := f.Truncate(end); err != nil {
			return err
		}
	}
	_, err = f.WriteAt(append(b, '\n'), end)
	return errors.Join(err, f.Close())
}

// Ignore at most one unfinished turn; earlier complete lines remain intact.
func gatewayCompleteSize(f *os.File, size int64) (int64, error) {
	if size == 0 {
		return 0, nil
	}
	var last [1]byte
	if _, err := f.ReadAt(last[:], size-1); err != nil {
		return 0, err
	}
	if last[0] == '\n' {
		return size, nil
	}
	n := min(size, int64(gatewayTurnMax+1))
	tail := make([]byte, int(n))
	if _, err := f.ReadAt(tail, size-n); err != nil {
		return 0, err
	}
	if i := bytes.LastIndexByte(tail, '\n'); i >= 0 {
		return size - n + int64(i) + 1, nil
	}
	if n == size {
		return 0, nil
	}
	return 0, errors.New("unreadable gateway conversation")
}

// SetGatewayRecording changes only this machine's consent. Clear disables first.
func SetGatewayRecording(on, clear bool) error {
	gatewayMu.Lock()
	defer gatewayMu.Unlock()
	if clear || !on {
		gatewayGeneration++
	}
	if err := settings.SetGatewayConversations(on && !clear); err != nil {
		return err
	}
	if clear {
		// deleted sessions' text in magpie's trash is recorded text too
		return errors.Join(os.RemoveAll(gatewayDir()), clearGatewayTrash(nil))
	}
	return nil
}

// HasGatewayConversations says whether any gateway conversation text is kept,
// so the Sessions page offers to delete it only when there is something to
// delete. A folder that can't be read counts as holding some: the reader can
// still ask to clear it.
func HasGatewayConversations() bool {
	if paths, _ := gatewayTrashFiles(); len(paths) > 0 {
		return true
	}
	errFound := errors.New("found")
	err := filepath.WalkDir(gatewayDir(), func(_ string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			return errFound
		}
		return nil
	})
	return err != nil && !errors.Is(err, os.ErrNotExist)
}

// PruneGatewayConversations removes expired date buckets even while recording is
// off, and the oldest files while the store takes more than its limit, both
// as the user set them (settings.GatewayKeepDays, GatewayKeepMB): kept for
// ever, nothing expires, and with no limit nothing is removed for its size.
// Reads enforce the exact cutoff too, between periodic cleanup passes.
func PruneGatewayConversations(now time.Time) error {
	s := settings.Shared()
	cutoff := gatewayCutoff(s, now)
	limit, limited := s.GatewayKeepBytes()
	gatewayMu.Lock()
	root, generation := gatewayDir(), gatewayGeneration
	// a deleted session's text in magpie's trash expires as it would have
	trashErr := clearGatewayTrash(func(d string) bool { return gatewayDayGone(d, cutoff) })
	gatewayMu.Unlock()
	if trashErr != nil {
		return trashErr
	}
	type saved struct {
		path    string
		info    os.FileInfo
		expired bool
	}
	var files []saved
	var total int64
	// Walking and sorting never hold the lock needed by a response's save.
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		expired := gatewayDayGone(strings.Split(rel, string(filepath.Separator))[0], cutoff)
		files = append(files, saved{path, info, expired})
		total += info.Size()
		return nil
	})
	if err != nil {
		return err
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].expired != files[j].expired {
			return files[i].expired
		}
		return files[i].info.ModTime().Before(files[j].info.ModTime())
	})
	for _, f := range files {
		if !f.expired && (!limited || total <= limit) {
			continue
		}
		gatewayMu.Lock()
		if generation != gatewayGeneration || root != gatewayDir() {
			gatewayMu.Unlock()
			return nil
		}
		current, err := os.Stat(f.path)
		if err == nil && os.SameFile(current, f.info) && current.Size() == f.info.Size() && current.ModTime().Equal(f.info.ModTime()) {
			err = os.Remove(f.path)
			if err == nil {
				total -= f.info.Size()
				_ = os.Remove(filepath.Dir(f.path))
				_ = os.Remove(filepath.Dir(filepath.Dir(f.path)))
			}
		}
		gatewayMu.Unlock()
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// gatewayHistoryMatch reports whether kept is a prefix of previous, allowing
// the final retained history part to be a budget-truncated prefix of the full
// part recorded earlier.
func gatewayHistoryMatch(kept, previous []Part) bool {
	if len(kept) == 0 || len(kept) > len(previous) {
		return false
	}
	if !slices.Equal(kept[:len(kept)-1], previous[:len(kept)-1]) {
		return false
	}
	a, b := kept[len(kept)-1], previous[len(kept)-1]
	if a == b {
		return true
	}
	if a.Cut <= b.Cut || !strings.HasPrefix(b.Text, a.Text) {
		return false
	}
	a.Text, a.Cut = b.Text, b.Cut
	return a == b
}

// gatewayEach tells fn each turn recorded of agent's session id since
// cutoff, file by file newest day first, until fn returns false; cut when a
// file ended on a line not yet whole. gatewayMu is held.
func gatewayEach(agent, id string, cutoff time.Time, fn func(GatewayTurn) bool) (cut bool, err error) {
	return gatewayEachOrder(agent, id, cutoff, true, fn)
}

// gatewayEachOrder streams recorded turns for agent/id since cutoff either
// newest day first (newestFirst) or chronologically (oldest day first, with
// any legacy per-turn .json files merged in timestamp order with turns.jsonl).
// gatewayMu is held.
func gatewayEachOrder(agent, id string, cutoff time.Time, newestFirst bool, fn func(GatewayTurn) bool) (cut bool, err error) {
	days, err := gatewayDays(gatewayDir(), cutoff)
	if err != nil {
		return false, err
	}
	if !newestFirst {
		slices.Reverse(days)
	}
	more := true
	keep := func(turn GatewayTurn) {
		if more && turn.Agent == agent && turn.Session == id && !turn.Time.Before(cutoff) {
			more = fn(turn)
		}
	}
	ident := gatewayIdentity(agent, id)
	for _, day := range days {
		if !more {
			break
		}
		dir := filepath.Join(gatewayDir(), day, ident)
		entries, err := os.ReadDir(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return cut, err
		}
		var legacyPaths []string
		var jsonlPath string
		for _, e := range entries {
			if !e.Type().IsRegular() {
				continue
			}
			switch {
			case e.Name() == "turns.jsonl":
				jsonlPath = filepath.Join(dir, e.Name())
			case strings.HasSuffix(e.Name(), ".json"):
				legacyPaths = append(legacyPaths, filepath.Join(dir, e.Name()))
			}
		}
		var legacy []GatewayTurn
		for _, path := range legacyPaths {
			f, err := os.Open(path)
			if err != nil {
				return cut, err
			}
			data, err := io.ReadAll(io.LimitReader(f, gatewayTurnMax+1))
			f.Close()
			var turn GatewayTurn
			if err == nil && (len(data) > gatewayTurnMax || json.Unmarshal(data, &turn) != nil) {
				err = errors.New("unreadable gateway conversation")
			}
			if err != nil {
				return cut, err
			}
			if turn.Agent == agent && turn.Session == id && !turn.Time.Before(cutoff) {
				legacy = append(legacy, turn)
			}
		}
		if !newestFirst && len(legacy) > 1 {
			sort.SliceStable(legacy, func(i, j int) bool { return legacy[i].Time.Before(legacy[j].Time) })
		}
		li := 0
		if jsonlPath != "" {
			f, err := os.Open(jsonlPath)
			if err != nil {
				return cut, err
			}
			info, err := f.Stat()
			if err != nil {
				f.Close()
				return cut, err
			}
			end, err := gatewayCompleteSize(f, info.Size())
			if err != nil {
				f.Close()
				return cut, err
			}
			cut = cut || end != info.Size()
			scan := bufio.NewScanner(io.LimitReader(f, end))
			scan.Buffer(make([]byte, 64<<10), gatewayTurnMax+1)
			for more && scan.Scan() {
				var turn GatewayTurn
				if json.Unmarshal(scan.Bytes(), &turn) != nil {
					f.Close()
					return cut, errors.New("unreadable gateway conversation")
				}
				if !newestFirst {
					for more && li < len(legacy) && !turn.Time.Before(legacy[li].Time) {
						keep(legacy[li])
						li++
					}
				}
				keep(turn)
			}
			err = scan.Err()
			f.Close()
			if err != nil {
				return cut, err
			}
		}
		for more && li < len(legacy) {
			keep(legacy[li])
			li++
		}
	}
	return cut, nil
}

// readGatewayParts streams every part recorded of agent's session id in
// chronological order, deduplicating replayed history prefixes, until fn
// returns false. It does not drop older turns or cap total characters, so
// pagination, search, turn counting and Markdown export all read the whole
// recorded conversation.
func readGatewayParts(agent, id string, fn func(in bool, p Part) bool) (captured int, cut bool, err error) {
	if agent == "" || id == "" {
		return 0, false, errors.New("no such session")
	}
	cutoff := gatewayCutoff(settings.Shared(), time.Now())
	gatewayMu.Lock()
	defer gatewayMu.Unlock()
	var previous, system []Part
	fileCut, err := gatewayEachOrder(agent, id, cutoff, false, func(turn GatewayTurn) bool {
		captured++
		cut = cut || turn.Cut
		// Context is kept independently because it is repeated before every
		// request's conversation, rather than being a new conversational turn.
		var context, input []Part
		for _, p := range turn.Input {
			if p.Role == "system" {
				context = append(context, p)
			} else {
				input = append(input, p)
			}
		}
		if !slices.Equal(context, system) {
			for _, p := range context {
				if !fn(true, p) {
					return false
				}
			}
			system = context
		}
		fresh := input
		matched := false
		if len(previous) > 0 && len(input) >= len(previous) && slices.Equal(input[:len(previous)], previous) {
			fresh = input[len(previous):]
			matched = true
		} else if n := turn.History; n > 0 && n <= len(input) && gatewayHistoryMatch(input[:n], previous) {
			fresh = input[n:]
			matched = true
		}
		for _, p := range fresh {
			// a turn WorkBuddy (or Cursor) sends as its context and the
			// user's words in one block, as in its own files (wbTyped)
			parts := []Part{p}
			if p.Role == "user" && p.Kind == "text" && strings.HasPrefix(strings.TrimSpace(p.Text), "<") {
				if split, ok := wbSplit(p.Text); ok {
					parts = split
				}
			}
			for _, p := range parts {
				if !fn(true, p) {
					return false
				}
			}
		}
		for _, p := range turn.Output {
			if !fn(false, p) {
				return false
			}
		}
		if matched {
			previous = append(append(previous, fresh...), turn.Output...)
		} else {
			previous = append(slices.Clone(input), turn.Output...)
		}
		return true
	})
	return captured, cut || fileCut, err
}

// GatewayTranscript reads captured exchanges in chronological order. Remove
// only matching history prefixes, never equal text found elsewhere in a chat.
func GatewayTranscript(agent, id string) (Transcript, error) {
	return GatewayTranscriptAfter(agent, id, 0)
}

// GatewayTranscriptAfter is GatewayTranscript from the part after the
// first after it keeps, numbered as TranscriptAfter numbers a file's
// parts, and From says after: the rest of a session whose read stopped
// at transcriptMax. Tail says that read stopped there, so a read from
// Next gives more; Cut is also true when a recorded part or partial line
// was clipped on disk.
func GatewayTranscriptAfter(agent, id string, after int) (Transcript, error) {
	out := Transcript{Parts: []Part{}, Source: "gateway", From: max(0, after)}
	i := 0
	captured, cut, err := readGatewayParts(agent, id, func(in bool, p Part) bool {
		if _, ok := keep(p); !ok {
			return true
		}
		i++
		if i <= after {
			return true
		}
		if !out.add(in, p) {
			out.Tail = true
			return false
		}
		return true
	})
	out.Captured = captured
	out.Cut = out.Cut || cut
	return out, err
}

// GatewayTranscriptAt is TranscriptAt for a session magpie's gateway recorded,
// starting near the first part matching needle when it falls past transcriptMax.
func GatewayTranscriptAt(agent, id, needle string) (Transcript, error) {
	if needle == "" {
		return GatewayTranscript(agent, id)
	}
	at, saidAt, n, size, sizeAt, saidSize := -1, -1, 0, 0, 0, 0
	if _, _, err := readGatewayParts(agent, id, func(_ bool, p Part) bool {
		p, ok := keep(p)
		if !ok {
			return true
		}
		if searched(p) {
			if _, hit := hitIn(p, needle); hit {
				if at < 0 {
					at, sizeAt = n, size
				}
				if said(p) && saidAt < 0 {
					saidAt, saidSize = n, size
				}
			}
		}
		n++
		size += len(p.Text)
		return saidAt < 0
	}); err != nil {
		return Transcript{Parts: []Part{}, Source: "gateway"}, err
	}
	if saidAt >= 0 {
		at, sizeAt = saidAt, saidSize
	}
	if at < 0 || sizeAt < transcriptMax {
		return GatewayTranscript(agent, id)
	}
	return GatewayTranscriptAfter(agent, id, max(0, at-transcriptLead))
}

// GatewayTurnsOf counts user turns across the whole recorded gateway session,
// and those among the first before parts kept (mirroring TurnsOf).
func GatewayTurnsOf(agent, id string, before int) (all, inBefore int, err error) {
	i := 0
	_, _, err = readGatewayParts(agent, id, func(_ bool, p Part) bool {
		p, ok := keep(p)
		if !ok {
			return true
		}
		if turn(p) {
			all++
			if i < before {
				inBefore++
			}
		}
		i++
		return true
	})
	return all, inBefore, err
}

// GatewayCounted fills Turns and TurnsBefore when t holds only part of a
// recorded gateway session (it stopped at Tail or starts past From).
func GatewayCounted(agent, id string, t Transcript) (Transcript, error) {
	if !t.Tail && t.From <= 0 {
		return t, nil
	}
	all, before, err := GatewayTurnsOf(agent, id, t.From)
	if err != nil {
		return t, err
	}
	t.Turns, t.TurnsBefore = all, before
	return t, nil
}
