package sessions

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/kirocrew"
)

// Crew saves its own conversation even when the backend writes no
// session magpie can read. The config and the sessions share a home.
func kiroCrewDir() string {
	home, _ := os.UserHomeDir()
	return kirocrew.Home(home, appdir.Getenv, runtime.GOOS)
}

func kiroCrewSessions() string { return filepath.Join(kiroCrewDir(), "sessions") }

// The desktop manager counts files before assembling their rows. Keep
// only whether a Crew file contains a conversation, never the text.
var kiroCrewDialogue listMemo[bool]

// Crew restores mtime on rewrites. Reuse the cross-platform change
// stamp used for Codex copies. On a coarse clock a second write can
// land on the same tick, so use the bytes until that stamp settles.
func kiroCrewRevision(path string, info os.FileInfo, now time.Time) (string, error) {
	if settledCodexStamp(info, now) {
		return strconv.FormatInt(codexChangeTime(info).UnixNano(), 10), nil
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func kiroCrewFiles() []file {
	if !Reads("kirocrew") {
		return nil
	}
	dir := kiroCrewSessions()
	var out []file
	dialogue := kiroCrewDialogue.round()
	defer dialogue.done()
	now := time.Now()
	for _, e := range readDirectory(dir) {
		id, ok := kirocrew.SessionID(e.Name())
		if !ok || !e.Type().IsRegular() {
			continue
		}
		path := filepath.Join(dir, e.Name())
		info, err := codexDiscoveryStat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		rev, err := kiroCrewRevision(path, info, now)
		if err != nil {
			continue
		}
		yes, _ := dialogue.get(path+"\x00"+rev, info.Size(), info.ModTime(), func() (bool, bool) {
			var found bool
			_, err := readKiroCrew(path, nil, func(kirocrew.Message) bool {
				found = true
				return false
			})
			return found, err == nil
		})
		if yes {
			out = append(out, file{agent: "kirocrew", key: "kirocrew:" + id, path: path,
				size: info.Size(), mod: modOf(info.ModTime()), main: true, readOnly: true,
				more: &fileMore{rev: rev}})
		}
	}
	return out
}

// readKiroCrew applies the same selection to the counts, transcript and
// search. An incomplete last line waits for Crew to finish writing it.
func readKiroCrew(path string, keep func([]byte) bool, add func(kirocrew.Message) bool) (kirocrew.Header, error) {
	var header kirocrew.Header
	var dialogue kirocrew.Dialogue
	first := true
	_, err := scanAt(path, 0, nil, func(b []byte, _, _ int64) bool {
		if first {
			first = false
			var ok bool
			header, ok = kirocrew.ParseHeader(b)
			return ok
		}
		if keep != nil && !keep(b) {
			return true
		}
		m, ok := dialogue.ParseMessage(b)
		return !ok || add(m)
	})
	return header, err
}

// Crew rewrites the header and can replace earlier turns. Read a changed
// file whole. Its credits aren't token counts or dollar amounts.
func parseKiroCrew(f file) *state {
	s := &state{Size: f.size, Mod: f.mod.UnixNano()}
	var firstReply string
	h, err := readKiroCrew(f.path, nil, func(m kirocrew.Message) bool {
		s.saw(m.At, true)
		d := s.day(dateOf(m.At))
		if m.Role == "user" {
			d.Prompts++
			if m.Carry {
				s.own().CrewHasPrompt = true
			}
			if s.Title == "" {
				s.Title = title(m.Text)
			}
		} else {
			d.Replies++
			if s.Title == "" && firstReply == "" {
				firstReply = title(m.Text)
			}
			if m.Model != "" {
				s.Models.at(m.Model)
			}
		}
		return true
	})
	if err != nil || h.Type == "" {
		// A tightened or unreadable header invalidates the previous title too.
		return &state{}
	}
	s.Cwd = h.LocalProject()
	s.own().DBRevision = f.m().rev
	// Crew may have cleared a named conversation since the listing.
	if len(s.Days) == 0 {
		return s
	}
	if s.Title == "" {
		s.Title = firstReply
	}
	s.own().Named = title(h.Title)
	s.saw(h.Created.Time(), false)
	s.saw(h.Updated.Time(), false)
	if model := strings.TrimSpace(h.Model); len(s.Models) == 0 && model != "" {
		s.Models.at(model)
	}
	return s
}

// Read the source on every click, including retries after a folder
// pick. Validate privacy and authorship before looking up any copy.
// Fingerprint the very rows read here, not a second open of the file.
func kiroCrewCarryItems(path string, key *carryKey) (kirocrew.Header, []carryItem, error) {
	var items []carryItem
	hash := sha256.New()
	h, err := readKiroCrew(path, func(b []byte) bool {
		hash.Write(b)
		hash.Write([]byte{'\n'})
		return true
	}, func(m kirocrew.Message) bool {
		if m.Carry {
			items = append(items, carryItem{Kind: m.Role, Text: m.Text, Time: m.At})
		}
		return true
	})
	if err != nil {
		return h, nil, err
	}
	if h.Type == "" {
		return h, nil, ErrNotRead
	}
	if len(items) == 0 {
		return h, nil, errors.New("no confirmed human prompt in this Kiro Crew session")
	}
	key.crew = [sha256.Size]byte(hash.Sum(nil))
	return h, items, nil
}

func kiroCrewTranscript(path string, keep func([]byte) bool, add func(bool, Part) bool) error {
	_, err := readKiroCrew(path, keep, func(m kirocrew.Message) bool {
		p := textPart(m.Role, m.Text)
		p.Model = m.Model
		return add(m.Role == "user", p)
	})
	return err
}
