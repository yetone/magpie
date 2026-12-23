package sessions

import (
	"cmp"
	"database/sql"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/sqlitedb"
)

// Orca (orca.dev, github.com/stablyai/orca, read at v1.4.304) runs the
// user's own Codex, Claude Code and Antigravity CLI, but keeps its own
// record of every chat. The name the user sees is the record's conversationName in
// agent-session-domain.db, not the title the CLI wrote, so magpie reads it
// by the native session id (the generated adopted_native_id) and uses it as
// the session's name.
//
// A name the user gave in Orca (conversationNameSource "user"; a Claude
// /rename in Orca is saved so too) wins over every other. One Orca made
// itself wins over the title the CLI made, but not over a name the user
// gave the session in the CLI. Between two of Orca's records for one
// session the user's wins, then the newer updatedAt (milliseconds).

// orcaName is the name Orca gives a session, and whether the user gave it.
type orcaName struct {
	name string
	user bool
}

// over is the name a session goes by with Orca's name n beside custom, the
// one the user gave it in the CLI (or Codex's thread name): Orca's when the
// user gave it there, else custom, else Orca's.
func (n orcaName) over(custom string) string {
	if n.user && n.name != "" {
		return n.name
	}
	return cmp.Or(custom, n.name)
}

// orcaTitles are the names Orca gives the CLI sessions, by agent and native
// session id, read for the agents in mask.
var orcaTitles struct {
	sync.Mutex
	path  string
	stamp string
	at    time.Time
	mask  uint8 // the agents names were read for: orcaClaude, orcaCodex, orcaAgy
	asked uint8 // the agents the last look was for
	names map[string]map[string]orcaName
	// gen counts the times names changed: a kept listing made with
	// other names is made again
	gen   uint64
	scans int // how many times the store was read, for tests
}

const (
	orcaClaude = 1 << iota
	orcaCodex
	orcaAgy
)

// orcaProviders are the provider Orca's records name each agent's chats
// by, the agents being magpie's: Antigravity CLI's are "antigravity"
// (Orca's ANTIGRAVITY_AGY_LAUNCH_SPEC), the native id agy's
// conversation id.
var orcaProviders = []struct{ agent, provider string }{
	{"claude", "claude"},
	{"codex", "codex"},
	{"agy", "antigravity"},
}

// orcaTitlesHeld is how long the names read stand before the store is
// looked at again. Tests set it to 0.
var orcaTitlesHeld = 2 * time.Second

// OrcaTitleDBPath is where Orca keeps its chats' store: its Electron
// userData folder, appData's "orca" (the name in Orca's package.json, which
// has no productName; its CLI's getPlatformUserDataPath reads the same), so
// %APPDATA%\orca on Windows, ~/Library/Application Support/orca on macOS
// and $XDG_CONFIG_HOME/orca or ~/.config/orca elsewhere. "" when the home
// folder isn't known.
func OrcaTitleDBPath() string {
	data := orcaUserData()
	if data == "" {
		return ""
	}
	return appdir.Join(data, "agent-session-domain.db")
}

// orcaAppData is Electron's appData folder on goos, which Orca's userData
// is in.
func orcaAppData(goos, home string) string {
	switch goos {
	case "windows":
		if d := appdir.Getenv("APPDATA"); d != "" {
			return d
		}
		return filepath.Join(home, "AppData", "Roaming")
	case "darwin":
		return appdir.Join(appdir.Join(home, "Library"), "Application Support")
	default:
		if d := appdir.Getenv("XDG_CONFIG_HOME"); d != "" {
			return d
		}
		return appdir.Join(home, ".config")
	}
}

// orcaMask is the agents whose sessions magpie may read, of those Orca
// names: its store is read for no other.
func orcaMask() uint8 {
	var mask uint8
	r := currentReads()
	if r.Reads("claude") {
		mask |= orcaClaude
	}
	if r.Reads("codex") {
		mask |= orcaCodex
	}
	if r.Reads("agy") {
		mask |= orcaAgy
	}
	return mask
}

func orcaAgentBit(agent string) uint8 {
	switch agent {
	case "claude":
		return orcaClaude
	case "codex":
		return orcaCodex
	case "agy":
		return orcaAgy
	}
	return 0
}

// orcaTitlesFor are the names Orca gives the sessions keys (agent:id) name,
// those it has one for. A key of another agent, or of one magpie may not
// read, is not Orca's, and a store that can't be read leaves the names last
// read standing: unknown, not untitled.
func orcaTitlesFor(keys []string) map[string]orcaName {
	return orcaTitlesAt(OrcaTitleDBPath(), keys, orcaMask())
}

// orcaTitlesAt are the names in the store at path for the keys of the
// agents in mask.
func orcaTitlesAt(path string, keys []string, mask uint8) map[string]orcaName {
	out := map[string]orcaName{}
	var asked uint8
	for _, k := range keys {
		agent, _, _ := strings.Cut(k, ":")
		asked |= orcaAgentBit(agent)
	}
	if path == "" || asked&mask == 0 {
		return out
	}
	orcaTitles.Lock()
	defer orcaTitles.Unlock()
	ensureOrcaTitles(path, mask)
	for _, k := range keys {
		agent, id, ok := strings.Cut(k, ":")
		if !ok || orcaAgentBit(agent)&mask == 0 {
			continue
		}
		if n := orcaTitles.names[agent][id]; n.name != "" {
			out[k] = n
		}
	}
	return out
}

// orcaTitle is the name Orca gives the CLI session id of agent, none when
// it has none or magpie may not read agent's sessions. The store is read
// at most once in orcaTitlesHeld, and again only when it or its log
// changed.
func orcaTitle(agent, id string) orcaName {
	return orcaTitleOf()(agent, id)
}

// orcaTitleOf is orcaTitle for a pass that assembles every session
// (codexTitleOf): the agents magpie may read and the store are looked at on
// the first ask only, and every session is named from the names as they were
// then. Asked of each session, the agents alone were three reads of
// settings.json for it: with 18k sessions, 54k stats and most of the CPU
// each refresh of the Usage page took.
func orcaTitleOf() func(agent, id string) orcaName {
	var asked bool
	var mask uint8
	var names map[string]map[string]orcaName
	return func(agent, id string) orcaName {
		bit := orcaAgentBit(agent)
		if bit == 0 || id == "" {
			return orcaName{}
		}
		if !asked {
			asked, mask = true, orcaMask()
			names = orcaNamesOf(mask)
		}
		if mask&bit == 0 {
			return orcaName{}
		}
		return names[agent][id]
	}
}

// orcaNamesOf are Orca's names of mask's agents, by agent and native id.
// The map is shared, and never written: names read again are another map
// (setOrcaNames).
func orcaNamesOf(mask uint8) map[string]map[string]orcaName {
	path := OrcaTitleDBPath()
	if mask == 0 || path == "" {
		return nil
	}
	orcaTitles.Lock()
	defer orcaTitles.Unlock()
	ensureOrcaTitles(path, mask)
	return orcaTitles.names
}

// orcaNamesGen is the generation of Orca's names as they are now: a kept
// listing or range made at another one has other names in it.
func orcaNamesGen() uint64 {
	mask := orcaMask()
	orcaTitles.Lock()
	defer orcaTitles.Unlock()
	ensureOrcaTitles(OrcaTitleDBPath(), mask)
	return orcaTitles.gen
}

// ensureOrcaTitles reads the store when the names are old, or were read
// for other agents. The caller holds orcaTitles.
func ensureOrcaTitles(path string, mask uint8) {
	if orcaTitles.names == nil || time.Since(orcaTitles.at) >= orcaTitlesHeld ||
		orcaTitles.path != path || orcaTitles.asked != mask {
		scanOrcaTitles(path, mask)
	}
}

// setOrcaNames makes names the names, a new generation when they differ.
// The caller holds orcaTitles.
func setOrcaNames(names map[string]map[string]orcaName) {
	if !maps.EqualFunc(names, orcaTitles.names, maps.Equal) || orcaTitles.names == nil {
		orcaTitles.gen++
	}
	orcaTitles.names = names
}

// scanOrcaTitles reads the names again when the store or its log changed,
// or magpie may read other agents than when they were read; the caller
// holds orcaTitles. A store that can't be read leaves the names last read
// standing (unknown, not untitled), but for an agent magpie may no longer
// read. A store that is gone takes its names with it. Only the agents in
// mask are read: one store holds both Claude Code's and Codex's chats, and
// one the user didn't allow is not read.
func scanOrcaTitles(path string, mask uint8) {
	defer func() { orcaTitles.at = time.Now() }()
	if orcaTitles.path != path {
		// another store's names are not this one's, even before this one
		// can be read
		setOrcaNames(map[string]map[string]orcaName{})
		orcaTitles.stamp, orcaTitles.path = "", path
	}
	orcaTitles.asked = mask
	if orcaTitles.names == nil {
		setOrcaNames(map[string]map[string]orcaName{})
	}
	if dropped := orcaTitles.mask &^ mask; dropped != 0 {
		kept := maps.Clone(orcaTitles.names)
		for agent := range kept {
			if orcaAgentBit(agent)&mask == 0 {
				delete(kept, agent)
			}
		}
		setOrcaNames(kept)
		orcaTitles.mask &= mask
	}
	if mask == 0 {
		orcaTitles.stamp = ""
		return
	}
	main, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		setOrcaNames(map[string]map[string]orcaName{})
		orcaTitles.stamp, orcaTitles.mask = "", mask
		return
	} else if err != nil {
		return
	}
	stamp := main.ModTime().String() + "|" + strconv.FormatInt(main.Size(), 10)
	if wal, err := os.Stat(path + "-wal"); err == nil {
		stamp += "|" + wal.ModTime().String() + "|" + strconv.FormatInt(wal.Size(), 10)
	}
	if orcaTitles.names != nil && stamp == orcaTitles.stamp && orcaTitles.mask == mask {
		return
	}
	names, ok := readOrcaTitles(path, mask)
	if !ok {
		return
	}
	setOrcaNames(names)
	orcaTitles.stamp, orcaTitles.mask = stamp, mask
}

// orcaTitleName is one name of Orca's, as its own store keeps it: the
// unrenderable runs in it one space, the blank names none, and the long
// ones cut at 200 UTF-16 code units (its normalizeAgentSessionConversationName).
func orcaTitleName(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	space := false
	for _, r := range s {
		switch {
		case unicode.IsSpace(r), unicode.IsControl(r), unicode.Is(unicode.Zl, r), unicode.Is(unicode.Zp, r),
			r == '\uFEFF', unicode.Is(unicode.Cf, r) && r != '\u200C' && r != '\u200D':
			space = b.Len() > 0
		default:
			if space {
				b.WriteByte(' ')
				space = false
			}
			b.WriteRune(r)
		}
	}
	name := strings.TrimSpace(b.String())
	if name == "" || strings.Trim(name, " \u200C\u200D") == "" {
		return ""
	}
	return cutOrcaTitleName(name)
}

// cutOrcaTitleName is the name cut at 200 UTF-16 code units, as Orca cuts
// it, without the dangle its cut may leave.
func cutOrcaTitleName(s string) string {
	const most = 200
	units := 0
	for i, r := range s {
		n := 1
		if r > 0xFFFF {
			n = 2
		}
		if units+n > most {
			s = s[:i]
			break
		}
		units += n
	}
	return strings.TrimRightFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || r == '\u200C' || r == '\u200D'
	})
}

// readOrcaTitles are the names in the store at path, by agent and native
// session id, of the agents in mask. The store's generated
// adopted_native_id is the last provider handle's native id, so a record
// is found by the Claude Code session id, Codex thread id or agy
// conversation id the client sent. A chat the user forgot in Orca (a journal.forgotten-chat: key in
// agent_session_store_meta) is left out, as Orca's own reader of the store
// leaves it out. A store without Orca's records yet names none. False when
// the store can't be read: the names last read stand then, which is
// unknown, not untitled.
func readOrcaTitles(path string, mask uint8) (map[string]map[string]orcaName, bool) {
	db, done, err := sqlitedb.OpenReadOnly(path, sqlitedb.WALState(path))
	if err != nil {
		return nil, false
	}
	defer done()
	orcaTitles.scans++
	tables := map[string]bool{}
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name IN ('agent_session_records', 'agent_session_store_meta')`)
	if err != nil {
		return nil, false
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return nil, false
		}
		tables[name] = true
	}
	if err := rows.Close(); err != nil || rows.Err() != nil {
		return nil, false
	}
	out := make(map[string]map[string]orcaName, 2)
	if !tables["agent_session_records"] {
		return out, true
	}
	var args []any
	agentOf := map[string]string{}
	for _, p := range orcaProviders {
		if orcaAgentBit(p.agent)&mask != 0 {
			args = append(args, p.provider)
			agentOf[p.provider] = p.agent
		}
	}
	forgotten := ""
	if tables["agent_session_store_meta"] {
		forgotten = `AND NOT EXISTS (SELECT 1 FROM agent_session_store_meta AS m WHERE m.key = 'journal.forgotten-chat:' || r.session_id)`
	}
	rows, err = db.Query(`SELECT json_extract(r.record_json, '$.provider'), r.adopted_native_id,
		json_extract(r.record_json, '$.conversationName'), json_extract(r.record_json, '$.conversationNameSource'),
		CAST(json_extract(r.record_json, '$.updatedAt') AS INTEGER)
		FROM agent_session_records AS r
		WHERE r.adopted_native_id IS NOT NULL
		  AND json_extract(r.record_json, '$.provider') IN (?`+strings.Repeat(",?", len(args)-1)+`)
		  `+forgotten+`
		ORDER BY r.rowid`, args...)
	if err != nil {
		return nil, false
	}
	defer rows.Close()
	type candidate struct {
		orcaName
		updated int64
	}
	type key struct{ agent, native string }
	found := map[key]candidate{}
	for rows.Next() {
		var provider, native, name, source sql.NullString
		var updated sql.NullInt64
		if err := rows.Scan(&provider, &native, &name, &source, &updated); err != nil {
			return nil, false
		}
		agent := agentOf[provider.String]
		if orcaAgentBit(agent)&mask == 0 || native.String == "" {
			continue
		}
		n := orcaTitleName(name.String)
		if n == "" {
			continue
		}
		k := key{agent, native.String}
		c := candidate{orcaName{name: n, user: source.String == "user"}, updated.Int64}
		old, seen := found[k]
		if !seen || c.user && !old.user || c.user == old.user && c.updated >= old.updated {
			found[k] = c
		}
	}
	if rows.Err() != nil {
		return nil, false
	}
	for k, c := range found {
		if out[k.agent] == nil {
			out[k.agent] = make(map[string]orcaName)
		}
		out[k.agent][k.native] = c.orcaName
	}
	return out, true
}
