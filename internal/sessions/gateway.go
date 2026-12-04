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
const gatewayReadMax = 128

// gatewaySessionMax is the most one session's turns of a day take, and
// the largest such file read back, whatever the store may hold.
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
type GatewayTurn struct {
	Agent   string    `json:"agent"`
	Session string    `json:"session"`
	Time    time.Time `json:"time"`
	Model   string    `json:"model"`
	Status  int       `json:"status"`
	Input   []Part    `json:"input"`
	Output  []Part    `json:"output"`
	Cut     bool      `json:"cut,omitempty"`
}

func gatewayDir() string { return filepath.Join(settings.Dir(), "gateway-conversations") }

func gatewayIdentity(agent, id string) string {
	b, _ := json.Marshal([]string{agent, id})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// SaveGatewayTurn keeps a bounded, scrubbed exchange. Recording is checked again
// under the same lock as disable-and-clear, so in-flight requests cannot refill it.
func SaveGatewayTurn(turn GatewayTurn) error {
	return saveGatewayTurn(turn, GatewayRecordingGeneration(), redact.Options{Secrets: true})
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
	return saveGatewayTurn(turn, generation, redact.Options{Secrets: true})
}

// SaveGatewayTurnGenerationWith is SaveGatewayTurnGeneration with what o
// covers taken out of the kept text: every secret, and the user's masking
// rules where the request's own key has them on.
func SaveGatewayTurnGenerationWith(turn GatewayTurn, generation uint64, o redact.Options) error {
	return saveGatewayTurn(turn, generation, o)
}

func saveGatewayTurn(turn GatewayTurn, generation uint64, o redact.Options) error {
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
	bound := func(parts []Part) []Part {
		left := 64 << 10 // Each direction gets its own budget; history cannot crowd out the reply.
		out := []Part{}
		for _, p := range parts {
			if left <= 0 {
				turn.Cut = true
				break
			}
			p.Text = string(redact.ScrubJSONWith([]byte(p.Text), o))
			p.Name = redact.ScrubWith(p.Name, o)
			if len(p.Text) > min(left, 64<<10) {
				n := min(left, 64<<10)
				for n > 0 && !utf8.ValidString(p.Text[:n]) {
					n--
				}
				p.Cut += utf8.RuneCountInString(p.Text[n:])
				p.Text = p.Text[:n]
				turn.Cut = true
			}
			left -= len(p.Text) + len(p.Name) + 128
			out = append(out, p)
		}
		return out
	}
	turn.Input = bound(turn.Input)
	turn.Output = bound(turn.Output)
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
	// and no more than the whole store may take, when that is less
	most := int64(gatewaySessionMax)
	if store, ok := settings.Shared().GatewayKeepBytes(); ok {
		most = min(most, store)
	}
	if end+int64(len(b))+1 > most {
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

// GatewayTranscript reads recent captured exchanges. Only a full matching
// previous history prefix is removed, never equal text found elsewhere in a chat.
func GatewayTranscript(agent, id string) (Transcript, error) {
	out := Transcript{Parts: []Part{}, Source: "gateway"}
	if agent == "" || id == "" {
		return out, errors.New("no such session")
	}
	now := time.Now()
	cutoff := gatewayCutoff(settings.Shared(), now)
	gatewayMu.Lock()
	defer gatewayMu.Unlock()
	days, err := gatewayDays(gatewayDir(), cutoff)
	if err != nil {
		return out, err
	}
	var paths []string
	for _, day := range days {
		dir := filepath.Join(gatewayDir(), day, gatewayIdentity(agent, id))
		entries, err := os.ReadDir(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return out, err
		}
		for _, e := range entries {
			if e.Type().IsRegular() && (strings.HasSuffix(e.Name(), ".json") || e.Name() == "turns.jsonl") {
				paths = append(paths, filepath.Join(dir, e.Name()))
			}
		}
	}
	var turns []GatewayTurn
	keep := func(turn GatewayTurn) {
		if turn.Agent != agent || turn.Session != id || turn.Time.Before(cutoff) {
			return
		}
		turns = append(turns, turn)
		if len(turns) > gatewayReadMax*2 {
			sort.SliceStable(turns, func(i, j int) bool { return turns[i].Time.Before(turns[j].Time) })
			turns = slices.Clone(turns[len(turns)-gatewayReadMax:])
			out.Cut = true
		}
	}
	for _, path := range paths {
		f, err := os.Open(path)
		if err != nil {
			return out, err
		}
		if strings.HasSuffix(path, ".jsonl") {
			var info os.FileInfo
			info, err = f.Stat()
			if err != nil {
				f.Close()
				return out, err
			}
			if info.Size() > gatewaySessionMax {
				f.Close()
				return out, errors.New("gateway session exceeds storage limit")
			}
			var end int64
			end, err = gatewayCompleteSize(f, info.Size())
			if err != nil {
				f.Close()
				return out, err
			}
			out.Cut = out.Cut || end != info.Size()
			scan := bufio.NewScanner(io.LimitReader(f, end))
			scan.Buffer(make([]byte, 64<<10), gatewayTurnMax+1)
			for scan.Scan() {
				var turn GatewayTurn
				if json.Unmarshal(scan.Bytes(), &turn) != nil {
					f.Close()
					return out, errors.New("unreadable gateway conversation")
				}
				keep(turn)
			}
			err = scan.Err()
		} else {
			// Read the original per-turn files until their retention expires.
			var data []byte
			data, err = io.ReadAll(io.LimitReader(f, gatewayTurnMax+1))
			var turn GatewayTurn
			if err == nil && (len(data) > gatewayTurnMax || json.Unmarshal(data, &turn) != nil) {
				err = errors.New("unreadable gateway conversation")
			}
			if err == nil {
				keep(turn)
			}
		}
		f.Close()
		if err != nil {
			return out, err
		}
	}
	sort.SliceStable(turns, func(i, j int) bool { return turns[i].Time.Before(turns[j].Time) })
	if len(turns) > gatewayReadMax {
		turns = turns[len(turns)-gatewayReadMax:]
		out.Cut = true
	}
	var previous, system []Part
	for _, turn := range turns {
		out.Captured++
		out.Cut = out.Cut || turn.Cut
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
				if !out.add(true, p) {
					return out, nil
				}
			}
			system = context
		}
		fresh := input
		if len(previous) > 0 && len(input) >= len(previous) && slices.Equal(input[:len(previous)], previous) {
			fresh = input[len(previous):]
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
				if !out.add(true, p) {
					return out, nil
				}
			}
		}
		for _, p := range turn.Output {
			if !out.add(false, p) {
				return out, nil
			}
		}
		previous = append(slices.Clone(input), turn.Output...)
	}
	return out, nil
}
