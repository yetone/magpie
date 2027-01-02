package agent

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/lazyre"
)

// Claude Desktop lists its Code tab's sessions once per userData: those
// made signed in with Anthropic in Claude, those made on magpie in
// Claude-3p. A list is a folder of small records, one a session
// (claude-code-sessions/<account>/<organization>/local_<id>.json). The
// conversations themselves are Claude Code's transcripts in
// ~/.claude/projects, the same files for both. So each time Desktop goes on
// or off magpie, the sessions of the other side leave its sidebar (lambdua
// on X, #12126), and its own import only copies them one way, once, under
// new ids.
//
// With settings.DesktopSessions on, magpie keeps the two lists the same
// while it serves (claudedesktop_sessions_run.go has when, this file what).
// A session one list lacks is added to it. Of one both have, the side that
// changed last gives the other how far the conversation is, and its title,
// folder and archive mark. All else a record holds, its model, effort and
// permission mode among it, stays as its own side has it. Nothing but these
// records is written: no transcript, sign-in, group or pin. A deleted
// session isn't added back where it was deleted, and stays on the other
// side.
//
// The list is Desktop's private format, so magpie writes nothing at all in a
// round that finds a record it doesn't understand, or can't read.

// deskStore is the folder in a userData that holds the lists.
const deskStore = "claude-code-sessions"

// deskRecordMost is the largest record Desktop reads itself.
const deskRecordMost = 10 << 20

// deskKind is the type Desktop gives a field of a record.
type deskKind byte

const (
	deskIsText deskKind = iota
	deskIsNumber
	deskIsBool
	deskIsArray
	deskIsObject
	deskIsAny // more than one, and nothing here reads it
)

func (k deskKind) holds(v gjson.Result) bool {
	switch k {
	case deskIsText:
		return v.Type == gjson.String
	case deskIsNumber:
		return v.Type == gjson.Number
	case deskIsBool:
		return v.IsBool()
	case deskIsArray:
		return v.IsArray()
	case deskIsObject:
		return v.IsObject()
	}
	return true
}

// deskProgress is how far a conversation is: what Desktop changes as a turn
// runs, and what /clear and a rewind change. lastTurnEdgeAt is the time the
// sidebar shows and sorts by.
var deskProgress = map[string]deskKind{
	"lastActivityAt":            deskIsNumber,
	"lastTurnEdgeAt":            deskIsNumber,
	"completedTurns":            deskIsNumber,
	"cliSessionId":              deskIsText,
	"unarchivedCliSessionId":    deskIsText,
	"preClearCliSessionId":      deskIsText,
	"historyOnlyCliSessionId":   deskIsText,
	"priorCliSessionLeftAt":     deskIsObject,
	"clearHistory":              deskIsObject,
	"lastAssistantUuid":         deskIsText,
	"lastAssistantCliSessionId": deskIsText,
	"latestUserFrameAt":         deskIsNumber,
	"postTurnSummary":           deskIsObject,
	"postTurnSummaryFor":        deskIsText,
	"turnWrapUp":                deskIsObject,
	"rewindEdges":               deskIsArray,
	"transcriptCuts":            deskIsObject,
	"writtenBranches":           deskIsArray,
	"prs":                       deskIsArray,
}

// deskPrior are the ids a session's conversation had before /clear, kept
// from both sides.
const deskPrior = "priorCliSessionIds"

// deskCleared are those of deskProgress whose absence is news too: a later
// turn takes them out.
var deskCleared = []string{"postTurnSummary", "postTurnSummaryFor", "turnWrapUp", "unarchivedCliSessionId", "preClearCliSessionId", "lastAssistantCliSessionId"}

// deskStale are the marks of a turn that failed or was cut short, each
// list's first its time. They stay on the side it happened on (a used-up
// limit there says nothing of the other), until a later turn on either
// makes them old, as Desktop itself clears them.
var deskStale = [][]string{
	{"errorAt", "error", "errorCategory", "errorCode", "errorConfigFile", "tccFolderKind", "stoppedUntilPersonSends"},
	{"interruptedByQuitAt", "interruptedUnseenResume", "interruptedAwaitingPerson"},
}

// deskGroup is a part of a record that changes without a turn, so the time
// of the last one can't tell which side changed it last.
type deskGroup struct {
	name   string
	fields map[string]deskKind
	at     string // the field with the time of its last change, "" for none
}

var deskGroups = []deskGroup{
	{"title", map[string]deskKind{"title": deskIsText, "titleSource": deskIsText, "titleTurn": deskIsNumber, "titleSetAtMs": deskIsNumber, "previousTitles": deskIsArray}, "titleSetAtMs"},
	{"archived", map[string]deskKind{"isArchived": deskIsBool, "archiveSetAtMs": deskIsNumber}, "archiveSetAtMs"},
	{"folder", map[string]deskKind{"cwd": deskIsText, "originCwd": deskIsText}, ""},
}

// deskTurn is deskProgress as a group, for what of it changes with no newer
// time: the summary of a turn comes after the turn.
var deskTurn = deskGroup{name: "turn", fields: deskProgress}

// deskBorn goes with a session only as it is added: what it is, where it
// came from, and the limits it was under, which it keeps. Desktop takes the
// same along when it moves a session to another account's list (20.12914.0).
// Its model, effort and permission mode aren't among them: as in a record
// Desktop's own import makes, the side's defaults hold.
var deskBorn = map[string]deskKind{
	"recordKind": deskIsText, "sessionId": deskIsText, "createdAt": deskIsNumber,
	"spawnedFrom": deskIsObject, "forkedFromSessionId": deskIsText, "forkedAtMessageUuid": deskIsText,
	"lineageDetached": deskIsBool, "lineageDetachedBy": deskIsText,
	"agent": deskIsText, "memoryOff": deskIsBool, "toolsHeldUntilAnswer": deskIsBool, "toolsHeldFor": deskIsText,
	"withheldConnectorHosts": deskIsArray, "connectorsLeftOut": deskIsBool, "earlierToolsUnknown": deskIsBool,
	"earlierToolsNamed": deskIsArray, "earlierToolsMarkRequired": deskIsBool, "gmailDownloadCalled": deskIsBool,
	"cliSessionIdsLeftSinceAnswer": deskIsArray, "firstMessageFromElsewhere": deskIsAny, "outsideTextSinceAnswer": deskIsAny,
	"quoteMayBeUnreported": deskIsAny, "remoteClientLimits": deskIsAny,
}

// deskElsewhere name a session that isn't this computer's conversation
// alone: on another host or in the cloud, a scheduled task's run, one
// started from a phone, one still being imported. Each stays on its side.
var deskElsewhere = []string{"sshConfig", "wslConfig", "remoteTarget", "glacier", "movedToCloud", "cloudSessionId", "scheduledTaskId", "remoteControlSpawn", "dispatchParentId", "dispatchParentOrigin", "stagedTranscriptPath"}

// deskImported marks a copy Desktop's own import made of a session, under
// another id and with the time the first one was made.
const deskImported = "importedFrom"

// deskTypes is every field magpie reads, and its type. A record has dozens
// more, others in each release of Desktop: those are left as they are, and
// one magpie never heard of is no fault.
var deskTypes = func() map[string]deskKind {
	all := map[string]deskKind{deskPrior: deskIsArray, deskImported: deskIsText, "errorAt": deskIsNumber, "interruptedByQuitAt": deskIsNumber, "priorErrorMark": deskIsObject}
	maps.Copy(all, deskProgress)
	maps.Copy(all, deskBorn)
	for _, g := range deskGroups {
		maps.Copy(all, g.fields)
	}
	return all
}()

// deskID is what Desktop takes for a conversation's id, which is the
// transcript's file name.
var deskID = lazyre.New(`^[A-Za-z0-9_-]+$`)

// deskRecord is one session in a list.
type deskRecord struct {
	name string // its file's name
	sum  string // the digest of the file's bytes
	f    map[string]json.RawMessage
	away bool              // deskElsewhere
	held map[string]string // what deskGroup.of made of it
}

func (r *deskRecord) text(k string) string    { return gjson.ParseBytes(r.f[k]).String() }
func (r *deskRecord) number(k string) float64 { return gjson.ParseBytes(r.f[k]).Float() }

// turnAt is when the session's last turn began or ended. Its last activity
// is that only in a record without one: opening an old session moves it too,
// as Desktop gives its model the newer one (20.12914.0).
func (r *deskRecord) turnAt() float64 {
	if at := r.number("lastTurnEdgeAt"); at > 0 {
		return at
	}
	return r.number("lastActivityAt")
}

func deskSum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// readDeskRecord is the record name holds, an error when it isn't one as
// magpie knows them: Desktop's own checks (a JSON object of its name, a
// Code session's) and the type of each field magpie reads.
func readDeskRecord(name string, b []byte) (*deskRecord, error) {
	if len(b) > deskRecordMost {
		return nil, errors.New("it is larger than Claude Desktop reads")
	}
	top := gjson.ParseBytes(b)
	if !json.Valid(b) || !top.IsObject() {
		return nil, errors.New("it isn't a JSON object")
	}
	r := &deskRecord{name: name, sum: deskSum(b), f: map[string]json.RawMessage{}}
	var err error
	top.ForEach(func(k, v gjson.Result) bool {
		key := k.String()
		if v.Type == gjson.Null {
			delete(r.f, key) // as good as not there, to Desktop too
			return true
		}
		if want, ok := deskTypes[key]; ok && !want.holds(v) {
			err = fmt.Errorf("its %s is of another type", key)
			return false
		}
		switch _, known := deskTypes[key]; {
		case key == "processName" || key == "sourceSessionDir":
			err = fmt.Errorf("it has a %s, as no Code session does", key)
			return false
		case known:
			r.f[key] = json.RawMessage(strings.Clone(v.Raw))
		case slices.Contains(deskElsewhere, key) && v.Type != gjson.False && v.Raw != `""`:
			r.away = true
		}
		return true
	})
	switch {
	case err != nil:
		return nil, err
	case r.text("sessionId")+".json" != name:
		return nil, errors.New("it isn't of the session its name says")
	case r.f["recordKind"] != nil && r.text("recordKind") != "ccd":
		return nil, errors.New("it is of another kind of session")
	case r.f["lastActivityAt"] == nil || r.f["createdAt"] == nil || r.text("cwd") == "":
		return nil, errors.New("it has no time or no folder")
	case r.f["cliSessionId"] != nil && !deskID.MatchString(r.text("cliSessionId")):
		return nil, errors.New("its cliSessionId is of another form")
	}
	return r, nil
}

// deskList is the sessions one side lists.
type deskList struct {
	dir  string // the folder of the account and organization it was last used with, "" for none yet
	recs map[string]*deskRecord
	gone map[string]bool // the names deleted there
}

// org is the organization whose list it is.
func (l *deskList) org() string { return filepath.Base(l.dir) }

// deskUnread is why a round stopped: the file or folder at path isn't
// something magpie can go by.
type deskUnread struct {
	path string
	err  error
}

func (e *deskUnread) Error() string { return e.path + ": " + e.err.Error() }
func (e *deskUnread) Unwrap() error { return e.err }

// deskFolders are the folders in dir, none when dir isn't there.
func deskFolders(dir string) ([]string, error) {
	ents, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, &deskUnread{dir, err}
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out, nil
}

// readDeskList reads the list under root, a userData: the one of the
// account and organization used last there, by the newest file in it. What
// can't be read or understood is an error, never a session that isn't there.
// known is a record read before and not changed since, nil for none.
func readDeskList(root string, known func(path string, fi fs.FileInfo) *deskRecord) (*deskList, error) {
	l := &deskList{recs: map[string]*deskRecord{}, gone: map[string]bool{}}
	accounts, err := deskFolders(filepath.Join(root, deskStore))
	if err != nil {
		return nil, err
	}
	var newest time.Time
	var ents []fs.DirEntry
	for _, a := range accounts {
		orgs, err := deskFolders(a)
		if err != nil {
			return nil, err
		}
		for _, o := range orgs {
			es, err := os.ReadDir(o)
			if err != nil {
				return nil, &deskUnread{o, err}
			}
			at, used := time.Time{}, false
			for _, e := range es {
				n := e.Name()
				if !strings.HasPrefix(n, "local_") && !strings.HasPrefix(n, "deleted_") {
					continue
				}
				fi, err := e.Info()
				if errors.Is(err, fs.ErrNotExist) {
					continue // renamed over since the listing
				}
				if err != nil {
					return nil, &deskUnread{filepath.Join(o, n), err}
				}
				if used = true; fi.ModTime().After(at) {
					at = fi.ModTime()
				}
			}
			if used && (l.dir == "" || at.After(newest)) {
				l.dir, newest, ents = o, at, es
			}
		}
	}
	temps := map[string]bool{}
	for _, e := range ents {
		n, path := e.Name(), filepath.Join(l.dir, e.Name())
		switch {
		case strings.HasPrefix(n, "deleted_"):
			l.gone["local_"+strings.TrimPrefix(n, "deleted_")+".json"] = true
		case strings.HasPrefix(n, "local_") && strings.HasSuffix(n, ".json.tmp"):
			temps[strings.TrimSuffix(n, ".tmp")] = true
		case strings.HasPrefix(n, "local_") && strings.HasSuffix(n, ".json"):
			fi, err := os.Stat(path)
			if errors.Is(err, fs.ErrNotExist) {
				continue // deleted since the listing
			}
			if err != nil {
				return nil, &deskUnread{path, err}
			}
			if known != nil {
				if r := known(path, fi); r != nil {
					l.recs[n] = r
					continue
				}
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return nil, &deskUnread{path, err}
			}
			r, err := readDeskRecord(n, b)
			if err != nil {
				return nil, &deskUnread{path, err}
			}
			l.recs[n] = r
		}
	}
	for n := range temps {
		// Desktop's own half of a write it didn't finish, which it takes
		// for the record at its next start
		if l.recs[n] == nil {
			return nil, &deskUnread{filepath.Join(l.dir, n+".tmp"), errors.New("it is a record Claude Desktop hasn't finished writing")}
		}
	}
	return l, nil
}

// of is a digest of what r has in the group, the same for the same values
// however they are written.
func (g deskGroup) of(r *deskRecord) string {
	if d, ok := r.held[g.name]; ok {
		return d
	}
	vals := map[string]any{}
	for k := range g.fields {
		var v any
		if raw, ok := r.f[k]; ok && json.Unmarshal(raw, &v) == nil && v != "" && v != false {
			vals[k] = v
		}
	}
	b, _ := json.Marshal(vals) // its keys sorted
	if r.held == nil {
		r.held = map[string]string{}
	}
	r.held[g.name] = deskSum(b)[:16]
	return r.held[g.name]
}

// changed says from's side changed the group after to's did. agreed is what
// both had when they were last the same, "" when they never were: a side
// that still has it didn't change it. With both changed, the later one by
// Desktop's own time of it counts, and without such times neither does:
// each keeps its own.
func (g deskGroup) changed(from, to *deskRecord, agreed string) bool {
	f, t := g.of(from), g.of(to)
	switch {
	case f == t:
		return false
	case agreed != "" && t == agreed:
		return true
	case agreed != "" && f == agreed:
		return false
	}
	return g.at != "" && from.number(g.at) > to.number(g.at)
}

// deskFurther says the conversation is further on from's side: by the time
// of its last message, then of its last turn, and with both alike by which
// side changed since they were last the same.
func deskFurther(from, to *deskRecord, agreed string) bool {
	for _, k := range []string{"lastActivityAt", "lastTurnEdgeAt"} {
		if f, t := from.number(k), to.number(k); f != t {
			return f > t
		}
	}
	return deskTurn.changed(from, to, agreed)
}

// deskChange is one record to write.
type deskChange struct {
	name string
	have *deskRecord // as the list has it now, nil for one it lacks
	from *deskRecord
	set  []edit.KV
	del  []string
}

// bytes is the record as it is to be: b, the one there, with the fields
// that change written and every other byte as it was, or a new one.
func (c *deskChange) bytes(b []byte) ([]byte, error) {
	if c.have != nil {
		return edit.PatchJSON(b, c.set, c.del)
	}
	all := map[string]any{}
	for _, kv := range c.set {
		all[kv.Path] = kv.Value
	}
	return json.Marshal(all)
}

// deskUpdate is what of from's record to's side lacks, nil when nothing.
// agreed is, by group, what both last had.
func deskUpdate(from, to *deskRecord, agreed map[string]string) *deskChange {
	c := &deskChange{name: to.name, have: to, from: from}
	put := func(k string) {
		switch v, ok := from.f[k]; {
		case ok && !desktopSameJSON(v, to.f[k]):
			c.set = append(c.set, edit.KV{Path: k, Value: v})
		case !ok && to.f[k] != nil:
			c.del = append(c.del, k)
		}
	}
	if at := from.turnAt(); deskFurther(from, to, agreed[deskTurn.name]) {
		for _, k := range slices.Sorted(maps.Keys(deskProgress)) {
			if from.f[k] != nil || slices.Contains(deskCleared, k) {
				put(k)
			}
		}
		if prior := deskPriorIDs(from, to); len(prior) > 0 {
			if v, _ := json.Marshal(prior); !desktopSameJSON(v, to.f[deskPrior]) {
				c.set = append(c.set, edit.KV{Path: deskPrior, Value: json.RawMessage(v)})
			}
		}
		for _, marks := range deskStale {
			if t := to.f[marks[0]]; t != nil && to.number(marks[0]) < at {
				c.del = append(c.del, marks...)
			}
		}
		if t := gjson.GetBytes(to.f["priorErrorMark"], "at"); t.Exists() && t.Float() < at {
			c.del = append(c.del, "priorErrorMark")
		}
	}
	for _, g := range deskGroups {
		if g.changed(from, to, agreed[g.name]) {
			for _, k := range slices.Sorted(maps.Keys(g.fields)) {
				put(k)
			}
		}
	}
	if len(c.set)+len(c.del) == 0 {
		return nil
	}
	return c
}

// deskPriorIDs are the earlier conversations of a session as either side
// knows them, to's own before this one when it is another.
func deskPriorIDs(from, to *deskRecord) []string {
	var out []string
	now := from.text("cliSessionId")
	add := func(id string) {
		if id != "" && id != now && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	for _, r := range []*deskRecord{to, from} {
		for _, id := range gjson.ParseBytes(r.f[deskPrior]).Array() {
			add(id.String())
		}
	}
	add(to.text("cliSessionId"))
	return out
}

// deskNew is the record that lists from's session on the other side.
func deskNew(from *deskRecord, now time.Time) *deskChange {
	c := &deskChange{name: from.name, from: from}
	for _, k := range slices.Sorted(maps.Keys(from.f)) {
		_, progress := deskProgress[k]
		_, born := deskBorn[k]
		if progress || born || k == deskPrior || slices.ContainsFunc(deskGroups, func(g deskGroup) bool { _, ok := g.fields[k]; return ok }) {
			c.set = append(c.set, edit.KV{Path: k, Value: from.f[k]})
		}
	}
	if from.f["recordKind"] == nil {
		c.set = append(c.set, edit.KV{Path: "recordKind", Value: "ccd"})
	}
	c.set = append(c.set, edit.KV{Path: "indexedAt", Value: now.UnixMilli()})
	return c
}

// deskPlan is what to lacks of from, by name. agreed is the ledger's of the
// two, and free says a session's conversation is on this computer and may
// be listed on the side of organization org (deskTied).
func deskPlan(from, to *deskList, agreed deskAgreed, free func(r *deskRecord, org string) (bool, error), now time.Time) ([]*deskChange, error) {
	if from.dir == "" || to.dir == "" {
		return nil, nil // never used there: no list to write, or none to read
	}
	made := map[float64]*deskRecord{}
	for _, r := range to.recs {
		made[r.number("createdAt")] = r
	}
	var out []*deskChange
	for _, name := range slices.Sorted(maps.Keys(from.recs)) {
		r := from.recs[name]
		if to.gone[name] || r.away || r.f["cliSessionId"] == nil {
			continue
		}
		if have := to.recs[name]; have != nil {
			if c := deskUpdate(r, have, agreed[name]); c != nil {
				out = append(out, c)
			}
			continue
		}
		if agreed[name] != nil {
			continue // it was there, and was deleted since
		}
		// Desktop's own import copied this one there, or this is the copy of
		// one there: each list has one of the two, and both would double it
		if twin := made[r.number("createdAt")]; twin != nil && (r.f[deskImported] != nil || twin.f[deskImported] != nil) {
			continue
		}
		ok, err := free(r, to.org())
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, deskNew(r, now))
		}
	}
	return out, nil
}

// deskTranscriptPath is where Claude Code keeps the conversation of a
// session in its own folder, under projects: the folder's path with a "-"
// for all but its letters and digits.
func deskTranscriptPath(projects string, r *deskRecord) string {
	dir := strings.Map(func(c rune) rune {
		if c < 128 && (c >= '0' && c <= '9' || c|0x20 >= 'a' && c|0x20 <= 'z') {
			return c
		}
		return '-'
	}, r.text("cwd"))
	return filepath.Join(projects, dir, r.text("cliSessionId")+".jsonl")
}

// deskLineMost is the longest line of a transcript Desktop itself reads for
// this; a longer one leaves the session unjudged, and so not added.
const deskLineMost = 16 << 20

// deskMarks are what a line of a transcript holds when it may say what
// deskTied asks: text in a message can too, so each is then parsed.
var deskMarks = [][]byte{[]byte(`"session-owner"`), []byte(`"hybrid-organization"`), []byte(`"foundry"`), []byte("_bdrk_"), []byte("_vrtx_"), []byte("bolt-inf-")}

// deskTied says the conversation at path is one that Desktop's own import
// refuses, or asks about first, for the side of organization org: one a
// work organization's sign-in owns (a session-owner line that names another
// organization; for magpie's side that is any, its own being no one's), or
// one with replies from Bedrock, Vertex or another cloud, whose signatures
// no other takes.
func deskTied(ctx context.Context, path, org string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	in := bufio.NewReaderSize(f, 1<<20)
	var long []byte
	for ctx.Err() == nil {
		line, err := in.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			for long = append(long[:0], line...); errors.Is(err, bufio.ErrBufferFull); {
				if line, err = in.ReadSlice('\n'); len(long)+len(line) > deskLineMost {
					return true, nil
				}
				long = append(long, line...)
			}
			line = long
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return false, err
		}
		if slices.ContainsFunc(deskMarks, func(m []byte) bool { return bytes.Contains(line, m) }) && deskTiedLine(line, org) {
			return true, nil
		}
		if err != nil {
			return false, nil
		}
	}
	return false, ctx.Err()
}

func deskTiedLine(line []byte, org string) bool {
	l := gjson.ParseBytes(line)
	switch l.Get("type").String() {
	case "session-owner":
		o := l.Get("organizationUuid")
		return o.Type == gjson.String && !strings.EqualFold(o.String(), org)
	case "hybrid-organization":
		return true
	case "api-request-route":
		return l.Get("provider").String() == "foundry"
	}
	ids := []string{l.Get("requestId").String(), l.Get("message.id").String()}
	l.Get("message.content").ForEach(func(_, part gjson.Result) bool {
		ids = append(ids, part.Get("id").String(), part.Get("tool_use_id").String())
		return true
	})
	return slices.ContainsFunc(ids, func(id string) bool {
		return strings.Contains(id, "_bdrk_") || strings.Contains(id, "_vrtx_") || strings.HasPrefix(id, "bolt-inf-")
	})
}
