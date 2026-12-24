package claudetui

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// historyLine is what is read of a line of Claude Code's history.jsonl, a
// message sent from its prompt: the session it was sent in, and the texts
// pasted into it, each kept in paste-cache under contentHash.
type historyLine struct {
	SessionID string `json:"sessionId"`
	Pasted    map[string]struct {
		ContentHash string `json:"contentHash"`
	} `json:"pastedContents"`
}

// openHistory opens history.jsonl; a test counts it.
var openHistory = os.Open

// keepPaste notes a text pasted as one paste, for dropPastes.
func (s *shim) keepPaste(text string) {
	s.pastesMu.Lock()
	defer s.pastesMu.Unlock()
	s.pastes = append(s.pastes, text)
}

// dropPastes removes what Claude Code kept of the texts this run pasted as
// one paste (the middle of a long message, typedSplit). It writes them to
// <config>/paste-cache/<hash of the text>.txt for its prompt's history, and
// clears them after 30 days, so a long request of the user's agents stayed
// on disk after its session was gone.
//
// The folder is the user's own Claude Code's too, and a file's name comes
// from its text alone, so one the user pasted as well is the same file. One
// is removed only when it was written since the run began, its text is a
// piece of what the run pasted, and the one line of history.jsonl that names
// it is of the run's session. That is read last, just before the removal,
// and a file written again meanwhile stays. So does every file when the
// history is written to while it is read, or anything there can't be read or
// parsed. history.jsonl itself is only read, and only by a run that pasted
// such a text and finds it kept.
//
// It is for after Claude Code has ended, which writes both as it ends. One
// in a WSL distro keeps them there, where they stay.
func (s *shim) dropPastes() {
	// held to the end: the helper exits after a second call returns
	s.pastesMu.Lock()
	defer s.pastesMu.Unlock()
	sent := s.pastes
	s.pastes = nil
	if len(sent) == 0 || s.wsl != nil {
		return
	}
	dir := filepath.Join(configDir(), "paste-cache")
	// a link is a folder of the user's elsewhere
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
		return
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for i := range sent {
		sent[i] = seenForm(sent[i])
	}
	kept := map[string]fs.FileInfo{} // by hash
	for _, f := range files {
		hash, ok := strings.CutSuffix(f.Name(), ".txt")
		if !ok || hash == "" || !f.Type().IsRegular() {
			continue
		}
		fi, err := f.Info()
		if err != nil || fi.ModTime().Before(s.began) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err != nil {
			continue
		}
		// as it is read: Claude Code composes a paste before it keeps it
		text := seenForm(string(b))
		if text != "" && slices.ContainsFunc(sent, func(t string) bool { return strings.Contains(t, text) }) {
			kept[hash] = fi
		}
	}
	if len(kept) == 0 {
		return
	}
	history := filepath.Join(configDir(), "history.jsonl")
	read, err := os.Stat(history)
	if err != nil {
		return
	}
	for _, hash := range namedOnceBy(history, s.sid, kept) {
		path := filepath.Join(dir, hash+".txt")
		if unchanged(os.Stat, history, read) && unchanged(os.Lstat, path, kept[hash]) {
			_ = os.Remove(path)
		}
	}
}

// unchanged reports whether stat finds the file at path as it was.
func unchanged(stat func(string) (fs.FileInfo, error), path string, was fs.FileInfo) bool {
	fi, err := stat(path)
	return err == nil && fi.Size() == was.Size() && fi.ModTime().Equal(was.ModTime())
}

// namedOnceBy is which of the hashes in kept one line of the history at path
// names, and it is a line of session sid. None when any line can't be read
// or parsed, the last one without its line end too, which another Claude
// Code may be writing.
func namedOnceBy(path, sid string, kept map[string]fs.FileInfo) (hashes []string) {
	f, err := openHistory(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	lines, ours := map[string]int{}, map[string]bool{}
	for r := bufio.NewReaderSize(f, 256<<10); ; {
		b, err := r.ReadBytes('\n')
		if err == io.EOF && len(b) == 0 {
			break
		}
		if err != nil || !json.Valid(b) {
			return nil
		}
		for hash := range kept {
			if !bytes.Contains(b, []byte(hash)) {
				continue
			}
			var l historyLine
			if json.Unmarshal(b, &l) != nil {
				return nil
			}
			lines[hash]++
			for _, p := range l.Pasted {
				ours[hash] = ours[hash] || l.SessionID == sid && p.ContentHash == hash
			}
		}
	}
	for hash := range kept {
		if lines[hash] == 1 && ours[hash] {
			hashes = append(hashes, hash)
		}
	}
	return hashes
}
