package sessions

import (
	"bufio"
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"hash"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// TitleApplication is an actual name write, not just a chat's current name.
// Keeping old writes lets an association survive a later manual rename.
type TitleApplication struct {
	Digest  string
	Updated time.Time
}
type titleRecipient struct {
	ID      string
	Updated time.Time
}

var codexTitles struct {
	sync.Mutex
	path         string
	size, offset int64
	modified     time.Time
	file         os.FileInfo
	names        map[string]string
	last         map[string]TitleApplication
	recipients   map[string][]titleRecipient
	writes       int
	overflow     bool
}

const titleApplicationLimit = 100000

func codexTitleIndexPath() string { return filepath.Join(CodexDir(), "session_index.jsonl") }
func collapseTitleSpaces(s string) string {
	n := len(s)
	if n == 0 {
		return ""
	}
	if s[0] > ' ' && s[n-1] > ' ' {
		clean := true
		prevSpace := false
		for i := range n {
			c := s[i]
			if c >= 0x80 || c < ' ' {
				clean = false
				break
			}
			if c == ' ' {
				if prevSpace {
					clean = false
					break
				}
				prevSpace = true
			} else {
				prevSpace = false
			}
		}
		if clean {
			return s
		}
	}
	return strings.Join(strings.Fields(s), " ")
}

func parseFastRFC3339(b []byte) (time.Time, bool) {
	if len(b) < 20 || b[4] != '-' || b[7] != '-' || b[10] != 'T' || b[13] != ':' || b[16] != ':' || b[len(b)-1] != 'Z' {
		return time.Time{}, false
	}
	d2 := func(i int) (int, bool) {
		a, c := b[i]-'0', b[i+1]-'0'
		if a > 9 || c > 9 {
			return 0, false
		}
		return int(a)*10 + int(c), true
	}
	y1, ok1 := d2(0)
	y2, ok2 := d2(2)
	mon, ok3 := d2(5)
	day, ok4 := d2(8)
	hr, ok5 := d2(11)
	mn, ok6 := d2(14)
	sc, ok7 := d2(17)
	if !(ok1 && ok2 && ok3 && ok4 && ok5 && ok6 && ok7) {
		return time.Time{}, false
	}
	if mon < 1 || mon > 12 || day < 1 || day > 31 || hr > 23 || mn > 59 || sc > 59 {
		return time.Time{}, false
	}
	var nsec int
	if len(b) > 20 {
		if b[19] != '.' || len(b) == 21 || len(b) > 30 {
			return time.Time{}, false
		}
		scale := 100_000_000
		for i := 20; i < len(b)-1; i++ {
			c := b[i] - '0'
			if c > 9 {
				return time.Time{}, false
			}
			nsec += int(c) * scale
			scale /= 10
		}
	}
	year := y1*100 + y2
	t := time.Date(year, time.Month(mon), day, hr, mn, sc, nsec, time.UTC)
	if t.Year() != year || int(t.Month()) != mon || t.Day() != day {
		return time.Time{}, false
	}
	return t, true
}

func parseCodexTitleRow(b []byte) (id, name string, updated time.Time, ok bool) {
	i := skipCCSpace(b, 0)
	if i >= len(b) || b[i] != '{' {
		return "", "", time.Time{}, false
	}
	i = skipCCSpace(b, i+1)
	if i < len(b) && b[i] == '}' {
		return "", "", time.Time{}, skipCCSpace(b, i+1) == len(b)
	}
	var updatedRaw []byte
	var updatedStr string
	hasUpdated := false
	for {
		key, next, kok := scanPlainJSONKey(b, i)
		if !kok {
			return "", "", time.Time{}, false
		}
		i = skipCCSpace(b, next)
		if i >= len(b) || b[i] != ':' {
			return "", "", time.Time{}, false
		}
		i = skipCCSpace(b, i+1)
		switch string(key) {
		case "id":
			i, kok = parseStrictJSONString(b, i, false, &id)
		case "thread_name":
			i, kok = parseStrictJSONString(b, i, false, &name)
		case "updated_at":
			if i+4 <= len(b) && string(b[i:i+4]) == "null" {
				i += 4
				hasUpdated = false
				updatedRaw = nil
				updatedStr = ""
				kok = true
			} else if i < len(b) && b[i] == '"' {
				if end := bytes.IndexByte(b[i+1:], '"'); end >= 0 && bytes.IndexByte(b[i+1:i+1+end], '\\') < 0 {
					updatedRaw = b[i+1 : i+1+end]
					updatedStr = ""
					hasUpdated = true
					i += end + 2
					kok = true
				} else {
					updatedRaw = nil
					i, kok = parseStrictJSONString(b, i, false, &updatedStr)
					hasUpdated = true
				}
			} else {
				kok = false
			}
		default:
			if eqFoldASCIIStr(key, "id") || eqFoldASCIIStr(key, "thread_name") || eqFoldASCIIStr(key, "updated_at") {
				return "", "", time.Time{}, false
			}
			i, kok = skipStrictJSONVal(b, i, 1)
		}
		if !kok {
			return "", "", time.Time{}, false
		}
		i = skipCCSpace(b, i)
		if i >= len(b) {
			return "", "", time.Time{}, false
		}
		if b[i] == ',' {
			i = skipCCSpace(b, i+1)
			continue
		}
		if b[i] == '}' {
			if skipCCSpace(b, i+1) != len(b) {
				return "", "", time.Time{}, false
			}
			break
		}
		return "", "", time.Time{}, false
	}
	if hasUpdated {
		if updatedRaw != nil {
			if t, tok := parseFastRFC3339(updatedRaw); tok {
				return id, name, t, true
			}
			updatedStr = string(updatedRaw)
		}
		t, err := time.Parse(time.RFC3339, updatedStr)
		if err != nil {
			return "", "", time.Time{}, false
		}
		updated = t
	}
	return id, name, updated, true
}

func CodexTitleDigest(name string) string {
	name = collapseTitleSpaces(name)
	if name == "" {
		return ""
	}
	return codexFingerprint("title", name)
}

// codexTitleOf is CodexTitles of one id at a time, for a pass that
// assembles every session (pricer): the index is looked at on the first
// ask only. A stat of it for each Codex session was ~60ms of a start's
// stats (#3493).
func codexTitleOf() func(id string) string {
	var path string
	var asked, loaded bool
	return func(id string) string {
		codexTitles.Lock()
		defer codexTitles.Unlock()
		// again only when another index was read since, in between
		if !asked || loaded && codexTitles.path != path {
			asked, path = true, codexTitleIndexPath()
			loaded = loadCodexTitles(path)
		}
		if !loaded {
			return ""
		}
		return codexTitles.names[id]
	}
}

// CodexTitles reads only the append-only name index. It caches unchanged
// files and reads newly appended complete lines from the previous offset.
func CodexTitles(ids []string) map[string]string {
	if !Reads("codex") {
		return map[string]string{}
	}
	return codexTitlesAt(codexTitleIndexPath(), ids)
}

// CodexNames are the names Codex threads go by, of those that have one in
// Codex's index or Orca's store: the name the user gave a thread in Orca,
// else Codex's thread name, else the one Orca made (orcaName.over). Like
// CodexTitles, it reads no session file: the Routing page asks on every
// trace.
func CodexNames(ids []string) map[string]string {
	out := CodexTitles(ids)
	keys := make([]string, 0, len(ids))
	for _, id := range ids {
		if id != "" {
			keys = append(keys, "codex:"+id)
		}
	}
	for k, n := range orcaTitlesFor(keys) {
		id := strings.TrimPrefix(k, "codex:")
		out[id] = n.over(out[id])
	}
	return out
}

func codexTitlesAt(path string, ids []string) map[string]string {
	out := make(map[string]string)
	if len(ids) == 0 {
		return out
	}
	codexTitles.Lock()
	defer codexTitles.Unlock()
	if !loadCodexTitles(path) {
		return out
	}
	for _, id := range ids {
		if name := codexTitles.names[id]; name != "" {
			out[id] = name
		}
	}
	return out
}

// CodexTitleRecipients includes chats whose requests never crossed Magpie.
// They still count as conflicting recipients of a generated title.
func CodexTitleRecipients(digests []string) map[string][]TitleApplication {
	out := map[string][]TitleApplication{}
	if len(digests) == 0 || !Reads("codex") {
		return out
	}
	codexTitles.Lock()
	defer codexTitles.Unlock()
	if !loadCodexTitles(codexTitleIndexPath()) || codexTitles.overflow {
		return out
	}
	for _, digest := range digests {
		for _, recipient := range codexTitles.recipients[digest] {
			out[recipient.ID] = append(out[recipient.ID], TitleApplication{digest, recipient.Updated})
		}
	}
	return out
}

// Caller holds codexTitles. Truncation, replacement or same-size rewriting
// rebuilds the cache; an incomplete last line waits for the next append.
func loadCodexTitles(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if codexTitles.path == path && codexTitles.size == info.Size() && codexTitles.modified.Equal(info.ModTime()) {
		return true
	}
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	appendOnly := codexTitles.path == path && codexTitles.file != nil && os.SameFile(codexTitles.file, info) && info.Size() > codexTitles.size
	if !appendOnly {
		hint := min(max(int(info.Size()/120), 16), titleApplicationLimit)
		codexTitles.offset = 0
		codexTitles.names = make(map[string]string, hint)
		// only renames from the last 31 days go in these two, often a
		// fifth of the chats or less: sized for every chat they held
		// ~5 MB of empty room for 16k chats
		codexTitles.last = make(map[string]TitleApplication)
		codexTitles.recipients = make(map[string][]titleRecipient)
		codexTitles.writes, codexTitles.overflow = 0, false
	}
	if _, err := file.Seek(codexTitles.offset, 0); err != nil {
		return false
	}
	scan := bufio.NewScanner(file)
	scan.Buffer(make([]byte, 4096), 1<<20)
	offset := codexTitles.offset
	scan.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			offset += int64(i + 1)
			return i + 1, data[:i], nil
		}
		return 0, nil, nil // never commit an unterminated row
	})
	cutoff := time.Now().AddDate(0, 0, -31)
	var fpHash hash.Hash
	fpChecked := false
	for scan.Scan() {
		line := scan.Bytes()
		id, rawName, updated, ok := parseCodexTitleRow(line)
		if !ok {
			var row struct {
				ID      string    `json:"id"`
				Name    string    `json:"thread_name"`
				Updated time.Time `json:"updated_at"`
			}
			if json.Unmarshal(line, &row) != nil {
				continue
			}
			id, rawName, updated = row.ID, row.Name, row.Updated
		}
		if id == "" {
			continue
		}
		name := collapseTitleSpaces(rawName)
		if name == "" {
			continue
		}
		short := name
		if len(name) > 200 {
			chars := []rune(name)
			if len(chars) > 200 {
				short = string(chars[:200])
			}
		}
		codexTitles.names[id] = short
		if updated.Before(cutoff) || codexTitles.overflow {
			continue
		}
		if !fpChecked {
			fpChecked = true
			if key := codexTitleKey(); len(key) > 0 {
				fpHash = hmac.New(sha256.New, key)
			}
		}
		a := TitleApplication{codexFingerprintWithHash(fpHash, "title", name), updated}
		prev, seen := codexTitles.last[id]
		if seen && prev == a {
			continue
		}
		if codexTitles.writes >= titleApplicationLimit {
			codexTitles.overflow = true
			codexTitles.last = nil
			codexTitles.recipients = nil
			continue
		}
		codexTitles.last[id] = a
		codexTitles.recipients[a.Digest] = append(codexTitles.recipients[a.Digest], titleRecipient{id, a.Updated})
		codexTitles.writes++
	}
	if scan.Err() != nil {
		codexTitles.path = ""
		return false
	}
	codexTitles.path, codexTitles.size, codexTitles.modified, codexTitles.file, codexTitles.offset = path, info.Size(), info.ModTime(), info, offset
	return true
}
