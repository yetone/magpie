package agent

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/settings"
)

// The two sides, as deskPlaces has them.
const (
	deskAnthropic = iota
	deskMagpie
)

// deskBox is a Mac with a Claude Desktop's two lists, both empty, magpie's
// switch on and no Desktop running. Its records are made of
// testdata/desktop-sessions: one session as two real lists of 20.12914.0
// have it, with its ids, paths, times and words replaced.
type deskBox struct {
	t     *testing.T
	p     deskPlaces
	k     *deskKeeper
	apart *bool               // the Separate app is on
	dirs  [2]string           // the folders of each side's list
	real  [2][]byte           // the session as each side has it
	open  func() (int, error) // the side Desktop is open on, -1 for none
	looks int                 // how often that was asked
}

func newDeskBox(t *testing.T) *deskBox {
	t.Helper()
	_, _, _, apart := isolatedSandbox(t)
	look, was, keeper, again := codexLook, deskOpen, desk, deskAgain
	deskAgain = 0
	codexLook = func(string) (fs.FileInfo, error) { return nil, fs.ErrNotExist }
	p, ok := deskPlacesHere()
	if !ok {
		t.Fatal("not offered on a Mac")
	}
	b := &deskBox{t: t, p: p, k: newDeskKeeper(), apart: apart, open: func() (int, error) { return -1, nil }}
	desk = b.k
	deskOpen = func() ([]string, error) {
		b.looks++
		side, err := b.open()
		if err != nil || side < 0 {
			return nil, err
		}
		return []string{b.p.sides[side].root}, nil
	}
	t.Cleanup(func() { codexLook, deskOpen, desk, deskAgain = look, was, keeper, again })
	for i, f := range []string{"claude.json", "claude-3p.json"} {
		var err error
		if b.real[i], err = os.ReadFile(filepath.Join("testdata", "desktop-sessions", f)); err != nil {
			t.Fatal(err)
		}
	}
	b.dirs[deskAnthropic] = filepath.Join(p.sides[deskAnthropic].root, deskStore, "account", "org")
	b.dirs[deskMagpie] = filepath.Join(p.sides[deskMagpie].root, deskStore, "install", "00000000-0000-4000-8000-000000000001")
	for _, d := range b.dirs {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		b.write(filepath.Join(d, "deleted_an-old-one"), "1")
	}
	b.turn(true)
	return b
}

func (b *deskBox) turn(on bool) {
	b.t.Helper()
	if err := settings.Edit(func(s *settings.Settings) error { s.DesktopSessions = on; return nil }); err != nil {
		b.t.Fatal(err)
	}
}

func (b *deskBox) write(path, s string) {
	b.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		b.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
		b.t.Fatal(err)
	}
}

func (b *deskBox) path(side int, id string) string {
	return filepath.Join(b.dirs[side], "local_"+id+".json")
}

// session writes session id in a side's list, as the real one is there but
// for a title set at one time on both and what set says (nil takes a field
// out), and its conversation.
func (b *deskBox) session(side int, id string, set map[string]any) {
	b.t.Helper()
	kv, del := []edit.KV{{Path: "sessionId", Value: "local_" + id}, {Path: "cliSessionId", Value: "talk-" + id}, {Path: "titleSetAtMs", Value: 1798000000000}}, []string{}
	for _, k := range slices.Sorted(maps.Keys(set)) {
		if set[k] == nil {
			del = append(del, k)
		} else {
			kv = append(kv, edit.KV{Path: k, Value: set[k]})
		}
	}
	out, err := edit.PatchJSON(b.real[side], kv, del)
	if err != nil {
		b.t.Fatal(err)
	}
	b.write(b.path(side, id), string(out))
	if talk := gjson.GetBytes(out, "cliSessionId").String(); talk != "" {
		b.talk(talk, `{"type":"user","message":{"role":"user","content":"Fix the login page"}}`)
	}
}

func (b *deskBox) talk(id string, lines ...string) {
	b.t.Helper()
	b.write(filepath.Join(b.p.projects[0], "-Users-me-app", id+".jsonl"), strings.Join(lines, "\n")+"\n")
}

// field is a field of a session as a side lists it, "" for none.
func (b *deskBox) field(side int, id, key string) string {
	b.t.Helper()
	raw, err := os.ReadFile(b.path(side, id))
	if err != nil {
		b.t.Fatal(err)
	}
	return gjson.GetBytes(raw, key).String()
}

func (b *deskBox) lists(side int, id string) bool {
	_, err := os.Stat(b.path(side, id))
	return err == nil
}

// round is a round that has to go through.
func (b *deskBox) round() (waiting bool) {
	b.t.Helper()
	waiting, err := b.k.round(context.Background(), b.p)
	if err != nil {
		b.t.Fatal(err)
	}
	return waiting
}

// tree is every file under a side's folder with its bytes, or both's.
func (b *deskBox) tree(sides ...int) map[string]string {
	out := map[string]string{}
	for _, i := range sides {
		filepath.WalkDir(b.p.sides[i].root, func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				raw, _ := os.ReadFile(path)
				out[path] = string(raw)
			}
			return nil
		})
	}
	return out
}

func (b *deskBox) same(was map[string]string, sides ...int) {
	b.t.Helper()
	now := b.tree(sides...)
	for path := range now {
		if _, ok := was[path]; !ok {
			b.t.Errorf("%s was written", path)
		}
	}
	for path, s := range was {
		if now[path] != s {
			b.t.Errorf("%s changed:\n%s\nfrom\n%s", path, now[path], s)
		}
	}
}

// Switched off, as it is until the user turns it on, not a byte is written:
// not in Desktop's folders, by the loop or a Restart, nor in magpie's own.
func TestDesktopSessionsOff(t *testing.T) {
	b := newDeskBox(t)
	b.turn(false)
	b.session(deskAnthropic, "a", nil)
	b.session(deskMagpie, "m", map[string]any{"lastActivityAt": 1799000000000})
	was := b.tree(deskAnthropic, deskMagpie)
	b.k.step(context.Background())
	appQuitDone("claude-desktop")
	b.same(was, deskAnthropic, deskMagpie)
	if _, err := os.Stat(b.p.own); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("magpie made %s: %v", b.p.own, err)
	}
	if b.looks != 0 {
		t.Errorf("looked for Desktop %d times", b.looks)
	}
	if s, ok := DesktopSessionsHere(); !ok || s != (DesktopSessions{}) {
		t.Errorf("shown as %+v %v", s, ok)
	}
}

// A session one side lacks is added to it with the conversation as far as
// it is, where it came from and the limits it was under, and without what
// is that side's own: a model the other doesn't have among it.
func TestDesktopSessionsAdded(t *testing.T) {
	b := newDeskBox(t)
	b.session(deskAnthropic, "a", map[string]any{"memoryOff": true})
	b.session(deskMagpie, "m", nil)
	if b.round() {
		t.Error("something waits with Desktop closed")
	}
	for id, to := range map[string]int{"a": deskMagpie, "m": deskAnthropic} {
		path := b.path(to, id)
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := readDeskRecord(filepath.Base(path), raw); err != nil {
			t.Errorf("%s: %v", id, err)
		}
		if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
			t.Errorf("%s is %v, where Desktop's are its user's alone", id, fi.Mode().Perm())
		}
		for _, k := range []string{"recordKind", "title", "titleSetAtMs", "cwd", "createdAt", "lastActivityAt", "lastTurnEdgeAt", "completedTurns", "isArchived", "postTurnSummary", "lastAssistantUuid", "priorCliSessionIds", "rewindEdges", "spawnedFrom", "lineageDetached", "forkedFromSessionId"} {
			if got, want := b.field(to, id, k), b.field(1-to, id, k); got != want || want == "" {
				t.Errorf("%s: %s is %q, want %q", id, k, got, want)
			}
		}
		for _, k := range []string{"model", "effort", "permissionMode", "remoteMcpServersConfig", "promptAppendSnapshot", "lastFocusedAt", "folderPlace"} {
			if got := b.field(to, id, k); got != "" {
				t.Errorf("%s: %s came along: %s", id, k, got)
			}
		}
	}
	if b.field(deskMagpie, "a", "memoryOff") != "true" {
		t.Error("a session with memory off is added with it on")
	}
}

// Of a session both list, the side it was gone on with last gives the other
// how far it is. What is the other's own stays, and so does every byte of
// the record but the fields that changed.
func TestDesktopSessionsFollowTheLaterSide(t *testing.T) {
	b := newDeskBox(t)
	b.session(deskAnthropic, "s", nil)
	b.session(deskMagpie, "s", nil)
	b.round()
	b.session(deskAnthropic, "s", nil) // as Desktop writes it
	b.session(deskMagpie, "s", map[string]any{
		"lastActivityAt": 1799000000000, "lastTurnEdgeAt": 1799000000005, "completedTurns": 153, "lastAssistantUuid": "later",
		"cliSessionId": "talk-s2", "postTurnSummary": nil, "postTurnSummaryFor": nil, "turnWrapUp": map[string]any{"description": "Done."},
	})
	was, _ := os.ReadFile(b.path(deskAnthropic, "s"))
	later := b.tree(deskMagpie)
	b.round()
	b.same(later, deskMagpie)
	now, _ := os.ReadFile(b.path(deskAnthropic, "s"))
	carried := map[string]string{"lastActivityAt": "1799000000000", "lastTurnEdgeAt": "1799000000005", "completedTurns": "153", "lastAssistantUuid": "later", "cliSessionId": "talk-s2", "turnWrapUp.description": "Done.", "postTurnSummary": "", "postTurnSummaryFor": "", "priorCliSessionLeftAt": b.field(deskMagpie, "s", "priorCliSessionLeftAt")}
	for k, want := range carried {
		if got := gjson.GetBytes(now, k).String(); got != want {
			t.Errorf("%s is %q, want %q", k, got, want)
		}
	}
	// the conversation it had before is one of its earlier ones now
	if ids := gjson.GetBytes(now, "priorCliSessionIds").Array(); len(ids) != 5 || ids[4].String() != "talk-s" {
		t.Errorf("its earlier conversations are %v", ids)
	}
	// every other field as it was, in the order it was
	rest := func(raw []byte) (out []string) {
		gjson.ParseBytes(raw).ForEach(func(k, v gjson.Result) bool {
			if _, ok := carried[k.String()]; !ok && k.String() != "turnWrapUp" && k.String() != "priorCliSessionIds" {
				out = append(out, k.Raw+":"+v.Raw)
			}
			return true
		})
		return out
	}
	if a, b := rest(was), rest(now); !slices.Equal(a, b) {
		t.Errorf("the record's other fields changed:\n%s\nfrom\n%s", b, a)
	}
	if b.field(deskAnthropic, "s", "model") != "claude-opus-5-5" || b.field(deskAnthropic, "s", "permissionMode") != "acceptEdits" || b.field(deskAnthropic, "s", "effort") != "high" {
		t.Error("its model, effort or permission mode isn't its own")
	}
	if bytes := string(now); strings.Contains(bytes, "\n") || !strings.HasPrefix(bytes, "{") {
		t.Errorf("not on one line, as Desktop writes it: %s", bytes)
	}
}

// What comes after a turn has the time of the turn: its summary goes over
// by which side changed since both were the same.
func TestDesktopSessionsSummaryAfterTheTurn(t *testing.T) {
	b := newDeskBox(t)
	b.session(deskAnthropic, "s", nil)
	b.session(deskMagpie, "s", nil)
	b.round()
	at := b.field(deskMagpie, "s", "lastTurnEdgeAt")
	b.session(deskMagpie, "s", map[string]any{"postTurnSummary": map[string]any{"status_detail": "Merged."}, "postTurnSummaryFor": "u"})
	b.round()
	if got := b.field(deskAnthropic, "s", "postTurnSummary.status_detail"); got != "Merged." || b.field(deskAnthropic, "s", "lastTurnEdgeAt") != at {
		t.Errorf("the summary is %q", got)
	}
}

// A mark of a turn that failed goes once a later turn went well on the
// other side, and one of a turn after that stays. So does one whose session
// was only opened there since, which moves its last activity but is no turn.
func TestDesktopSessionsFailedTurn(t *testing.T) {
	const said = "You've hit your limit"
	for name, c := range map[string]struct {
		failed int
		other  map[string]any
		want   string
	}{
		"a later turn":                          {1798800000000, map[string]any{"lastActivityAt": 1799000000000, "lastTurnEdgeAt": 1799000000000}, ""},
		"a turn before it":                      {1799900000000, map[string]any{"lastActivityAt": 1799000000000, "lastTurnEdgeAt": 1799000000000}, said},
		"only opened since":                     {1798800000000, map[string]any{"lastActivityAt": 1799000000000}, said},
		"a later turn, with no time of its own": {1798800000000, map[string]any{"lastActivityAt": 1799000000000, "lastTurnEdgeAt": nil}, ""},
	} {
		b := newDeskBox(t)
		b.session(deskAnthropic, "s", map[string]any{"errorAt": c.failed, "error": said, "errorCategory": "usage_limit"})
		b.session(deskMagpie, "s", c.other)
		b.round()
		if got := b.field(deskAnthropic, "s", "error"); got != c.want {
			t.Errorf("%s: says %q, want %q", name, got, c.want)
		}
	}
}

// A title, an archive mark and a folder each go by the side that changed
// that one last, whichever the conversation was gone on with on.
func TestDesktopSessionsTitleArchiveFolder(t *testing.T) {
	type side = map[string]any
	for name, c := range map[string]struct {
		anthropic, magpie side // as each has it once both were the same
		key               string
		want              [2]string
	}{
		"renamed on magpie": {nil, side{"title": "Sign in", "titleSetAtMs": 1799000000000}, "title", [2]string{"Sign in", "Sign in"}},
		"renamed on both, last signed in": {side{"title": "Log in", "titleSetAtMs": 1799000000009}, side{"title": "Sign in", "titleSetAtMs": 1799000000000}, "title",
			[2]string{"Log in", "Log in"}},
		"renamed signed in, gone on with on magpie": {side{"title": "Log in", "titleSetAtMs": 1799000000000}, side{"lastActivityAt": 1799500000000}, "title", [2]string{"Log in", "Log in"}},
		"archived signed in, gone on with on magpie": {side{"isArchived": true, "archiveSetAtMs": 1799000000000}, side{"lastActivityAt": 1799500000000}, "isArchived",
			[2]string{"true", "true"}},
		"moved on magpie": {nil, side{"cwd": "/Users/me/app2"}, "cwd", [2]string{"/Users/me/app2", "/Users/me/app2"}},
		// nothing says which came last
		"moved on both": {side{"cwd": "/Users/me/app1"}, side{"cwd": "/Users/me/app2"}, "cwd", [2]string{"/Users/me/app1", "/Users/me/app2"}},
	} {
		t.Run(name, func(t *testing.T) {
			b := newDeskBox(t)
			b.session(deskAnthropic, "s", nil)
			b.session(deskMagpie, "s", nil)
			b.round()
			if c.anthropic != nil {
				b.session(deskAnthropic, "s", c.anthropic)
			}
			b.session(deskMagpie, "s", c.magpie)
			b.round()
			if got := [2]string{b.field(0, "s", c.key), b.field(1, "s", c.key)}; got != c.want {
				t.Errorf("%s is %q, want %q", c.key, got, c.want)
			}
			was := b.tree(0, 1)
			b.round()
			b.same(was, 0, 1)
		})
	}
}

// The side Desktop is open on isn't written, as it would write its own list
// back; what is for it waits until it is closed.
func TestDesktopSessionsOpenSideKept(t *testing.T) {
	b := newDeskBox(t)
	b.session(deskAnthropic, "a", nil)
	b.session(deskMagpie, "m", nil)
	b.open = func() (int, error) { return deskMagpie, nil }
	was := b.tree(deskMagpie)
	if !b.round() {
		t.Error("nothing waits for the open side")
	}
	b.same(was, deskMagpie)
	if !b.lists(deskAnthropic, "m") {
		t.Error("the closed side isn't brought up to date meanwhile")
	}
	b.open = func() (int, error) { return -1, nil }
	if b.round() || !b.lists(deskMagpie, "a") {
		t.Error("the other isn't either once it is closed")
	}
}

// Where it can't be told which side is open, neither is written.
func TestDesktopSessionsCantTellWhichIsOpen(t *testing.T) {
	b := newDeskBox(t)
	b.session(deskAnthropic, "a", nil)
	b.session(deskMagpie, "m", nil)
	b.open = func() (int, error) { return -1, errDeskOpen }
	was := b.tree(deskAnthropic, deskMagpie)
	if !b.round() {
		t.Error("nothing waits")
	}
	b.same(was, deskAnthropic, deskMagpie)
}

// Closed is looked at as each record is written: Desktop opened on a side in
// the middle of a round has the rest of it left alone.
func TestDesktopSessionsLookedAtForEachWrite(t *testing.T) {
	b := newDeskBox(t)
	for _, id := range []string{"1", "2", "3", "4"} {
		b.session(deskMagpie, id, nil)
	}
	b.open = func() (int, error) {
		// once for the side, then once a record: open before the third
		if b.looks > 3 {
			return deskAnthropic, nil
		}
		return deskMagpie, nil
	}
	if !b.round() {
		t.Error("the rest doesn't wait")
	}
	var got []string
	for _, id := range []string{"1", "2", "3", "4"} {
		if b.lists(deskAnthropic, id) {
			got = append(got, id)
		}
	}
	if !slices.Equal(got, []string{"1", "2"}) {
		t.Errorf("wrote %v with Desktop open before the third", got)
	}
	if led, err := readDeskLedger(b.p.ledger()); err != nil || len(led.Wrote) != 2 {
		t.Errorf("the ledger has %d written (%v), want the 2 that were", len(led.Wrote), err)
	}
}

// A record written by anything else since it was read isn't written over:
// the next round has it as it is then.
func TestDesktopSessionsWrittenMeanwhile(t *testing.T) {
	b := newDeskBox(t)
	b.session(deskAnthropic, "s", nil)
	b.session(deskMagpie, "s", map[string]any{"lastActivityAt": 1799000000000})
	b.open = func() (int, error) {
		if b.looks == 2 { // the look before the write
			b.session(deskAnthropic, "s", map[string]any{"title": "Meanwhile", "titleSetAtMs": 1799000000000})
		}
		return -1, nil
	}
	if !b.round() {
		t.Error("nothing is left for the next round")
	}
	if b.field(deskAnthropic, "s", "title") != "Meanwhile" || b.field(deskAnthropic, "s", "lastActivityAt") == "1799000000000" {
		t.Error("written over")
	}
	b.round()
	if b.field(deskMagpie, "s", "title") != "Meanwhile" || b.field(deskAnthropic, "s", "lastActivityAt") != "1799000000000" {
		t.Error("not the same after the next round")
	}
}

// What a write replaces is kept and noted before the write, so a magpie that
// ends in the middle of a round leaves nothing that can't be taken back.
func TestDesktopSessionsNotedBeforeWritten(t *testing.T) {
	b := newDeskBox(t)
	for _, id := range []string{"1", "2"} {
		b.session(deskAnthropic, id, nil)
		b.session(deskMagpie, id, map[string]any{"lastActivityAt": 1799000000000})
	}
	b.session(deskMagpie, "3", nil)
	was, seen := b.tree(deskAnthropic), 0
	b.open = func() (int, error) {
		led, err := readDeskLedger(b.p.ledger())
		if err != nil {
			t.Fatal(err)
		}
		for path, now := range b.tree(deskAnthropic) {
			if before, there := was[path]; now != before {
				w, ok := led.Wrote["anthropic/"+strings.TrimPrefix(path, b.p.sides[deskAnthropic].root+"/")]
				kept, _ := os.ReadFile(filepath.Join(b.p.own, w.Kept))
				if !ok || there && string(kept) != before {
					t.Errorf("%s was written with nothing to take it back by", path)
				}
				seen++
			}
		}
		return deskMagpie, nil
	}
	if b.round(); seen != 3 { // the first before the second look, and both before the third
		t.Errorf("saw %d written records", seen)
	}
}

// A record or folder magpie can't go by stops the whole round before its
// first write, on either side: it is never taken for a session, or a list,
// that isn't there. The row says where, until it is well again.
func TestDesktopSessionsStopAtTheUnexpected(t *testing.T) {
	bad := func(text string) func(*deskBox) string {
		return func(b *deskBox) string {
			b.write(b.path(deskAnthropic, "bad"), text)
			return b.path(deskAnthropic, "bad")
		}
	}
	field := func(k string, v any) func(*deskBox) string {
		return func(b *deskBox) string {
			b.session(deskMagpie, "bad", map[string]any{k: v})
			return b.path(deskMagpie, "bad")
		}
	}
	for name, spoil := range map[string]func(*deskBox) string{
		"cut off":             bad(`{"sessionId":"local_bad","title":"Log`),
		"empty":               bad(""),
		"zeroes":              bad("\x00\x00\x00\x00"),
		"a list":              bad(`[]`),
		"another's":           bad(`{"sessionId":"local_other","createdAt":1,"lastActivityAt":1,"cwd":"/a"}`),
		"a time in words":     field("lastActivityAt", "2027-01-02T00:00:00Z"),
		"a title of parts":    field("title", []string{"Login"}),
		"another archive":     field("isArchived", "yes"),
		"a folder of parts":   field("cwd", map[string]any{"path": "/Users/me/app"}),
		"no time":             field("lastActivityAt", nil),
		"another kind":        field("recordKind", "cowork"),
		"Cowork's":            field("processName", "vm"),
		"a conversation's id": field("cliSessionId", "../../settings"),
		"half written": func(b *deskBox) string {
			b.write(b.path(deskAnthropic, "bad")+".tmp", "{}")
			return b.path(deskAnthropic, "bad") + ".tmp"
		},
		"a folder that can't be read": func(b *deskBox) string {
			if os.Getuid() == 0 {
				b.t.Skip("root reads any folder")
			}
			dir := b.dirs[deskMagpie]
			os.Chmod(dir, 0)
			b.t.Cleanup(func() { os.Chmod(dir, 0o700) })
			return dir
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := newDeskBox(t)
			b.session(deskAnthropic, "a", nil)
			b.session(deskMagpie, "m", nil)
			at := spoil(b)
			was := b.tree(deskAnthropic, deskMagpie)
			b.k.step(context.Background())
			b.same(was, deskAnthropic, deskMagpie)
			home, _ := os.UserHomeDir()
			want := filepath.Join("~", strings.TrimPrefix(at, home))
			if s, _ := DesktopSessionsHere(); s.Stopped != want {
				t.Errorf("says it stopped at %q, want %q", s.Stopped, want)
			}
			// well again, it goes on by itself
			os.Chmod(b.dirs[deskMagpie], 0o700)
			if !strings.HasSuffix(at, deskStore) && at != b.dirs[deskMagpie] {
				os.Remove(at)
			}
			b.k.step(context.Background())
			if s, _ := DesktopSessionsHere(); s.Stopped != "" || !b.lists(deskAnthropic, "m") || !b.lists(deskMagpie, "a") {
				t.Errorf("still stopped: %+v", s)
			}
		})
	}
}

// A field magpie never heard of is no fault, and stays where it is:
// Desktop adds some in each release.
func TestDesktopSessionsUnknownFieldKept(t *testing.T) {
	b := newDeskBox(t)
	b.session(deskAnthropic, "s", map[string]any{"fieldOfNextYear": map[string]any{"a": 1}})
	b.session(deskMagpie, "s", map[string]any{"lastActivityAt": 1799000000000, "otherOfNextYear": "x"})
	b.round()
	if b.field(deskAnthropic, "s", "lastActivityAt") != "1799000000000" || b.field(deskAnthropic, "s", "fieldOfNextYear.a") != "1" || b.field(deskAnthropic, "s", "otherOfNextYear") != "" {
		t.Error("the record isn't brought up to date with its own fields kept")
	}
}

// A deleted session isn't brought back where it was deleted, also once
// Desktop's own mark of that is gone, and the other side keeps it.
func TestDesktopSessionsDeletedStaysDeleted(t *testing.T) {
	b := newDeskBox(t)
	b.session(deskAnthropic, "s", nil)
	b.session(deskMagpie, "s", nil)
	b.round()
	mark := filepath.Join(b.dirs[deskMagpie], "deleted_s")
	os.Remove(b.path(deskMagpie, "s"))
	b.write(mark, "1799000000000")
	for _, left := range []bool{true, false} {
		if !left {
			os.Remove(mark)
		}
		b.session(deskAnthropic, "s", map[string]any{"lastActivityAt": 1799000000000})
		b.round()
		if b.lists(deskMagpie, "s") || !b.lists(deskAnthropic, "s") {
			t.Errorf("with the mark there %v: back where it was deleted, or gone from the other", left)
		}
	}
	// deleted before the two were ever the same
	b.session(deskAnthropic, "n", nil)
	b.write(filepath.Join(b.dirs[deskMagpie], "deleted_n"), "1")
	if b.round(); b.lists(deskMagpie, "n") {
		t.Error("added back")
	}
}

// What Desktop's own import would refuse or ask about first isn't added, nor
// a session that isn't this computer's conversation alone.
func TestDesktopSessionsLeftOut(t *testing.T) {
	const reply = `{"type":"assistant","requestId":"%","message":{"id":"msg_01","content":[{"type":"text","text":"Done."}]}}`
	owned := func(org string) string {
		return `{"type":"session-owner","sessionId":"x","accountUuid":"a","organizationUuid":` + org + `}`
	}
	for name, c := range map[string]struct {
		side  int // the one that has it
		set   map[string]any
		talk  []string
		added bool
	}{
		"plain": {side: deskAnthropic, added: true},
		"owned by a work organization, for magpie":         {side: deskAnthropic, talk: []string{owned(`"org"`)}},
		"owned by another organization, for the signed in": {side: deskMagpie, talk: []string{owned(`"other"`)}},
		"owned by the one signed in":                       {side: deskMagpie, talk: []string{owned(`"ORG"`)}, added: true},
		"owned by no organization":                         {side: deskAnthropic, talk: []string{owned("null")}, added: true},
		"replies from Bedrock":                             {side: deskMagpie, talk: []string{`{"type":"assistant","message":{"id":"msg_bdrk_01","content":[]}}`}},
		"a tool's call from Vertex":                        {side: deskMagpie, talk: []string{`{"type":"assistant","message":{"id":"msg_01","content":[{"type":"tool_use","id":"toolu_vrtx_01"}]}}`}},
		"a request to another cloud":                       {side: deskMagpie, talk: []string{strings.Replace(reply, "%", "bolt-inf-01", 1)}},
		"routed to Foundry":                                {side: deskMagpie, talk: []string{`{"type":"api-request-route","provider":"foundry"}`}},
		"a hybrid organization's":                          {side: deskMagpie, talk: []string{`{"type":"hybrid-organization","organizationUuid":"o"}`}},
		"talk of all that": {side: deskMagpie, added: true, talk: []string{strings.Replace(reply, "%", "req_01", 1),
			`{"type":"user","message":{"role":"user","content":"is msg_bdrk_01 Bedrock's? and {\"type\":\"session-owner\",\"organizationUuid\":\"other\"}?"}}`}},
		"a long reply from Bedrock": {side: deskMagpie, talk: []string{`{"type":"assistant","message":{"id":"msg_bdrk_01","content":[{"type":"text","text":"` + strings.Repeat("x", 3<<20) + `"}]}}`}},
		"a mark past a long line":   {side: deskMagpie, talk: []string{`{"type":"user","message":{"content":"` + strings.Repeat("x", 3<<20) + `"}}`, `{"type":"assistant","message":{"id":"msg_bdrk_01"}}`}},
		"on another host":           {side: deskAnthropic, set: map[string]any{"sshConfig": map[string]any{"host": "box"}}},
		"a scheduled task's run":    {side: deskAnthropic, set: map[string]any{"scheduledTaskId": "daily"}},
		"never begun":               {side: deskAnthropic, set: map[string]any{"cliSessionId": nil}},
	} {
		t.Run(name, func(t *testing.T) {
			b := newDeskBox(t)
			b.session(c.side, "s", c.set)
			if c.talk != nil {
				b.talk("talk-s", c.talk...)
			}
			b.round()
			if got := b.lists(1-c.side, "s"); got != c.added {
				t.Errorf("added %v, want %v", got, c.added)
			}
		})
	}
	t.Run("its conversation gone", func(t *testing.T) {
		b := newDeskBox(t)
		b.session(deskAnthropic, "s", nil)
		os.RemoveAll(b.p.projects[0])
		if b.round(); b.lists(deskMagpie, "s") {
			t.Error("added with nothing to go on with")
		}
	})
	t.Run("its conversation in another folder", func(t *testing.T) {
		b := newDeskBox(t)
		b.session(deskAnthropic, "s", map[string]any{"cwd": "/Users/me/moved"})
		if b.round(); !b.lists(deskMagpie, "s") {
			t.Error("not found there")
		}
	})
}

// A session Desktop's own import copied to magpie is in both lists already,
// under two ids: neither is doubled.
func TestDesktopSessionsImportedNotDoubled(t *testing.T) {
	b := newDeskBox(t)
	b.session(deskAnthropic, "a", nil)
	b.session(deskMagpie, "copy", map[string]any{"importedFrom": "local-1p-code"})
	was := b.tree(deskAnthropic, deskMagpie)
	b.round()
	b.same(was, deskAnthropic, deskMagpie)
	// one imported from the terminal has no other
	b.session(deskAnthropic, "cli", map[string]any{"importedFrom": "terminal-cli", "createdAt": 1796115600001})
	if b.round(); !b.lists(deskMagpie, "cli") {
		t.Error("one imported from the terminal isn't added")
	}
}

// Of several Anthropic accounts only the one Desktop used last is kept the
// same.
func TestDesktopSessionsLastAccountOnly(t *testing.T) {
	b := newDeskBox(t)
	last := b.dirs[deskAnthropic]
	b.dirs[deskAnthropic] = filepath.Join(b.p.sides[deskAnthropic].root, deskStore, "before", "org0")
	b.session(deskAnthropic, "old", nil)
	then := time.Now().Add(-24 * time.Hour)
	os.Chtimes(b.path(deskAnthropic, "old"), then, then)
	was := b.tree(deskAnthropic)
	b.dirs[deskAnthropic] = last
	b.session(deskMagpie, "m", nil)
	b.round()
	if b.lists(deskMagpie, "old") || !b.lists(deskAnthropic, "m") {
		t.Error("not the account used last, or not it alone")
	}
	if old := b.tree(deskAnthropic); len(old) != len(was)+1 {
		t.Errorf("the other account's list was written: %d files, had %d", len(old), len(was))
	}
	// back on the first one, it is that one's list, and what magpie's has of
	// the meantime isn't taken for deleted there
	b.dirs[deskAnthropic] = filepath.Join(b.p.sides[deskAnthropic].root, deskStore, "before", "org0")
	b.session(deskAnthropic, "new", nil)
	soon := time.Now().Add(time.Minute)
	os.Chtimes(b.path(deskAnthropic, "new"), soon, soon)
	b.round()
	if !b.lists(deskMagpie, "old") || !b.lists(deskAnthropic, "m") {
		t.Error("not the same as the account's used last now")
	}
}

// With the Separate app on, nothing is kept the same, and the row says so.
func TestDesktopSessionsSeparateApp(t *testing.T) {
	b := newDeskBox(t)
	b.session(deskAnthropic, "a", nil)
	*b.apart = true
	was := b.tree(deskAnthropic, deskMagpie)
	b.k.step(context.Background())
	appQuitDone("claude-desktop")
	b.same(was, deskAnthropic, deskMagpie)
	if s, ok := DesktopSessionsHere(); !ok || !s.On || !s.Apart {
		t.Errorf("shown as %+v", s)
	}
}

// Where an organization manages Desktop it isn't offered, and does nothing
// if it was on.
func TestDesktopSessionsNotForAManagedDesktop(t *testing.T) {
	for _, at := range []string{"/Library/Managed Preferences/com.anthropic.claudefordesktop.plist", "/Library/Managed Preferences/" + osUser() + "/com.anthropic.claudefordesktop.plist"} {
		b := newDeskBox(t)
		b.session(deskAnthropic, "a", nil)
		codexLook = func(f string) (fs.FileInfo, error) {
			if f == at {
				return nil, nil
			}
			return nil, fs.ErrNotExist
		}
		was := b.tree(deskAnthropic, deskMagpie)
		b.k.step(context.Background())
		b.same(was, deskAnthropic, deskMagpie)
		if _, ok := DesktopSessionsHere(); ok {
			t.Error("offered with", at)
		}
		if err := SetDesktopSessions(true); !errors.Is(err, ErrDesktopSessionsOS) {
			t.Error("turned on:", err)
		}
	}
}

// A Restart brings both lists up to date between Desktop's quit and open,
// whichever side it opens on then.
func TestDesktopSessionsBetweenQuitAndOpen(t *testing.T) {
	b := newDeskBox(t)
	b.session(deskAnthropic, "a", nil)
	b.session(deskMagpie, "m", nil)
	appQuitDone("claude-desktop")
	if !b.lists(deskAnthropic, "m") || !b.lists(deskMagpie, "a") {
		t.Error("a side lacks the other's")
	}
}

// The loop reads the lists again only once one changed, or a side its
// changes wait for closed.
func TestDesktopSessionsLoop(t *testing.T) {
	b := newDeskBox(t)
	ctx := context.Background()
	side := deskMagpie
	b.open = func() (int, error) { return side, nil }
	b.session(deskAnthropic, "a", nil)
	for range 3 {
		b.k.step(ctx)
	}
	if b.lists(deskMagpie, "a") || !b.k.waiting {
		t.Fatal("the open side was written")
	}
	// settled: a look asks for the open side and no more
	was := b.looks
	if b.k.step(ctx); b.looks != was+1 {
		t.Errorf("a look with nothing changed asked for Desktop %d times", b.looks-was)
	}
	side = -1
	if b.k.step(ctx); !b.lists(deskMagpie, "a") {
		t.Error("not written once it closed")
	}
	b.session(deskMagpie, "m", nil)
	if b.k.step(ctx); !b.lists(deskAnthropic, "m") {
		t.Error("a new session isn't seen")
	}
}

// Undo takes back what magpie wrote: what it added goes and what it changed
// is again what it was, byte for byte. A session changed since is the
// user's. It turns the switch off, and waits for Desktop to be closed.
func TestDesktopSessionsUndo(t *testing.T) {
	b := newDeskBox(t)
	ctx := context.Background()
	for _, id := range []string{"s", "since"} {
		b.session(deskAnthropic, id, nil)
		b.session(deskMagpie, id, map[string]any{"lastActivityAt": 1799000000000})
	}
	b.session(deskMagpie, "m", nil)
	b.session(deskMagpie, "gone-on-with", nil)
	was := b.tree(deskAnthropic, deskMagpie)
	b.round()
	// Desktop wrote these after magpie did
	for _, id := range []string{"since", "gone-on-with"} {
		b.session(deskAnthropic, id, map[string]any{"lastActivityAt": 1799500000000})
		was[b.path(deskAnthropic, id)] = b.tree(deskAnthropic)[b.path(deskAnthropic, id)]
	}
	b.open = func() (int, error) { return deskMagpie, nil }
	if _, err := UndoDesktopSessions(ctx); !errors.Is(err, ErrDesktopSessionsOpen) {
		t.Fatal("undone with Desktop open:", err)
	}
	if s, _ := DesktopSessionsHere(); !s.On || !s.Undo {
		t.Errorf("refused, it shows as %+v", s)
	}
	b.open = func() (int, error) { return -1, nil }
	n, err := UndoDesktopSessions(ctx)
	if err != nil || n != 2 {
		t.Errorf("took back %d: %v", n, err)
	}
	b.same(was, deskAnthropic, deskMagpie)
	if s, _ := DesktopSessionsHere(); s.On {
		t.Error("still on")
	}
	if left, _ := filepath.Glob(filepath.Join(b.p.own, "*.json")); len(left) != 0 {
		t.Errorf("left %v", left)
	}
	if n, err := UndoDesktopSessions(ctx); n != 0 || err != nil {
		t.Errorf("a second time: %d %v", n, err)
	}
}

// An Undo cut short, its magpie ended after any of the records, leaves it
// off, and turned on again all of it works: what was taken back is listed on
// both sides again, not taken for deleted, and every record's backup is
// still there for the next Undo.
func TestDesktopSessionsUndoCutShort(t *testing.T) {
	const both, records = 2, 3 // looks at both sides first, then one a record
	for done := range records {
		t.Run(fmt.Sprintf("after %d of %d", done, records), func(t *testing.T) {
			b := newDeskBox(t)
			ctx := context.Background()
			b.session(deskAnthropic, "s", nil)
			b.session(deskMagpie, "s", map[string]any{"lastActivityAt": 1799000000000})
			b.session(deskMagpie, "m", nil)
			b.session(deskAnthropic, "a", nil)
			was := b.tree(deskAnthropic, deskMagpie)
			b.round()
			b.looks = 0
			b.open = func() (int, error) {
				if b.looks > both+done {
					panic("ended")
				}
				return -1, nil
			}
			func() {
				defer func() {
					if recover() == nil {
						t.Error("not cut short")
					}
				}()
				UndoDesktopSessions(ctx)
			}()
			if settings.Ref().DesktopSessions {
				t.Error("still on")
			}
			b.open = func() (int, error) { return -1, nil }
			b.k = newDeskKeeper()
			desk = b.k
			b.turn(true)
			b.round()
			if !b.lists(deskAnthropic, "m") || !b.lists(deskMagpie, "a") || b.field(deskAnthropic, "s", "lastActivityAt") != "1799000000000" {
				t.Error("turned on again, the lists aren't the same")
			}
			if n, err := UndoDesktopSessions(ctx); n != records || err != nil {
				t.Errorf("took back %d: %v", n, err)
			}
			b.same(was, deskAnthropic, deskMagpie)
			if left, _ := filepath.Glob(filepath.Join(b.p.own, "*.json")); len(left) != 0 {
				t.Errorf("left %v", left)
			}
		})
	}
}

// However long a session goes on, one backup of its record is kept, the one
// Desktop wrote; and none once Desktop has written it again.
func TestDesktopSessionsOneBackupEach(t *testing.T) {
	b := newDeskBox(t)
	kept := func() (out []string) {
		all, _ := filepath.Glob(filepath.Join(b.p.own, "*local_*"))
		for _, f := range all {
			raw, _ := os.ReadFile(f)
			out = append(out, string(raw))
		}
		return out
	}
	b.session(deskAnthropic, "s", nil)
	first := b.tree(deskAnthropic)[b.path(deskAnthropic, "s")]
	for i := range 20 {
		b.session(deskMagpie, "s", map[string]any{"lastActivityAt": 1799000000000 + i})
		b.round()
		if got := kept(); len(got) != 1 || got[0] != first {
			t.Fatalf("after %d writes: %d backups, %v the record Desktop had", i+1, len(got), len(got) > 0 && got[0] == first)
		}
	}
	b.session(deskAnthropic, "s", map[string]any{"lastActivityAt": 1799500000000})
	b.open = func() (int, error) { return deskMagpie, nil }
	b.round()
	if got := kept(); len(got) != 0 {
		t.Errorf("%d backups of a record Desktop has written since", len(got))
	}
	if fi, err := os.Stat(b.p.own); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("the backups' folder is %v, %v", fi.Mode().Perm(), err)
	}
}

// A ledger that can't be read says nothing of what magpie wrote, so nothing
// more is written.
func TestDesktopSessionsLedgerUnread(t *testing.T) {
	b := newDeskBox(t)
	b.session(deskMagpie, "m", nil)
	b.write(b.p.ledger(), "{")
	was := b.tree(deskAnthropic, deskMagpie)
	if _, err := b.k.round(context.Background(), b.p); err == nil {
		t.Error("went on")
	}
	b.same(was, deskAnthropic, deskMagpie)
	if s, _ := DesktopSessionsHere(); s.Stopped == "" {
		t.Error("says nothing")
	}
}

// What runs of Claude Desktop 20.12914.0 on a Mac, its long flags cut: the
// main process names no folder, its helpers do.
func deskRuns(dir string) []proc.Program {
	run := func(pid, parent int, name, args string) proc.Program {
		return proc.Program{Kin: proc.Kin{PID: pid, PPID: parent, Args: args}, Name: name}
	}
	const app = "/Applications/Claude.app/Contents/"
	return []proc.Program{
		run(68411, 1, "Claude", app+"MacOS/Claude"),
		run(68414, 68411, "Claude Helper", app+"Frameworks/Claude Helper.app/Contents/MacOS/Claude Helper --type=gpu-process --gpu-recent-crash-count=0 --user-data-dir="+dir+" --gpu-preferences=WAAAAAAAAAAgAQAE --shared-files"),
		run(68452, 68411, "Claude Helper (R", app+"Frameworks/Claude Helper (Renderer).app/Contents/MacOS/Claude Helper (Renderer) --type=renderer --user-data-dir="+dir+" --standard-schemes=cowork-artifact,cowork-file"),
	}
}

func TestDesktopOpenOn(t *testing.T) {
	const as, app = "/Users/me/Library/Application Support/", "/Applications/Claude.app/Contents/MacOS/Claude"
	one := func(pid, parent int, args string) proc.Program {
		return proc.Program{Kin: proc.Kin{PID: pid, PPID: parent, Args: args}, Name: "Claude"}
	}
	signedIn, opened := deskRuns(as+"Claude"), deskRuns(as+"Claude")
	opened[0].Args = "./Claude /Users/me/notes.txt"
	twin := one(70001, 1, "/Users/me/Applications/Claude Magpie.app/Contents/Helpers/Claude.app/Contents/MacOS/Claude --user-data-dir="+as+"Claude-Magpie-3p")
	started := one(70002, 1, app)
	for name, c := range map[string]struct {
		ps   []proc.Program
		want []string
		err  error
	}{
		"none":                                {},
		"signed in":                           {ps: signedIn, want: []string{as + "Claude"}},
		"on magpie":                           {ps: deskRuns(as + "Claude-3p"), want: []string{as + "Claude-3p"}},
		"just started":                        {ps: signedIn[:1], err: errDeskOpen},
		"started another way":                 {ps: opened, want: []string{as + "Claude"}},
		"beside Claude Magpie":                {ps: append(slices.Clone(signedIn), twin), want: []string{as + "Claude", as + "Claude-Magpie-3p"}},
		"Claude Magpie alone":                 {ps: []proc.Program{twin}, want: []string{as + "Claude-Magpie-3p"}},
		"Claude Magpie, and one just started": {ps: []proc.Program{twin, started}, err: errDeskOpen},
		"an extension's server on its executable": {ps: append(slices.Clone(signedIn), one(68600, 68411, app+" "+as+"Claude/Claude Extensions/x/server/index.js")), want: []string{as + "Claude"}},
		"an app of another name":                  {ps: []proc.Program{{Kin: proc.Kin{PID: 1, PPID: 1, Args: "/Applications/Claude Usage.app/Contents/MacOS/Claude Usage"}, Name: "Claude Usage"}}},
	} {
		got, err := deskOpenIn(c.ps)
		if !slices.Equal(got, c.want) || !errors.Is(err, c.err) {
			t.Errorf("%s: %q, %v; want %q, %v", name, got, err, c.want, c.err)
		}
	}
	// a side by another way to its folder
	dir := t.TempDir()
	root, link := filepath.Join(dir, "Claude"), filepath.Join(dir, "link")
	os.Mkdir(root, 0o700)
	os.Symlink(root, link)
	if s := (deskSide{root: root}); !s.openIn([]string{link}) || s.openIn([]string{dir}) || s.openIn(nil) {
		t.Error("the same folder isn't known by a link to it, or another is taken for it")
	}
}
