package provider

// Which sign-in a saved Claude account's config directory came from. An
// account signed in to again while Claude Code still ran on its old sign-in
// had the run's end taken for the new one's (#11245): an old sign-in
// Anthropic refused, emptied in the directory, marked the new one expired,
// and an old one refreshed there replaced it. An emptied file has no tokens
// to tell by, so the directory says itself: magpie puts a mark beside the
// sign-in it puts there, and the saved login has the same one (DirMark). A
// sign-in anew has another mark and an emptied directory, so what an old run
// writes there afterwards has none, and is nobody's.

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
)

func claudeDirMarkPath(dir string) string { return filepath.Join(dir, ".magpie-sign-in") }

func newClaudeDirMark() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// readClaudeDirOf is what Claude Code keeps in saved Claude account l's own
// config directory (readClaudeDirErr), when it was made of the sign-in l
// has: one of another sign-in reads as none. A mark that can't be read is
// errClaudeDirUnread, unknown as an unread sign-in is.
func readClaudeDirOf(l savedLogin) (claudeCredentials, bool, error) {
	dir := claudeAccountDir(l.User)
	c, ok, err := readClaudeDirErr(dir)
	if err != nil || l.DirMark == "" {
		return c, ok, err
	}
	mark, err := readAccountFile(claudeDirMarkPath(dir))
	if err != nil && !os.IsNotExist(err) {
		return claudeCredentials{}, false, errClaudeDirUnread
	}
	if strings.TrimSpace(string(mark)) != l.DirMark {
		return claudeCredentials{}, false, nil
	}
	return c, ok, nil
}
