package pii

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strconv"
	"time"
)

// A file system stamps change times from its clock tick, so a rewrite
// within one tick can keep the same change time. Files changed within
// this window are fingerprinted by content instead.
const ruleStampSettle = time.Second

var errRuleChanged = errors.New("the rule files changed while they were being read")

// sameRuleInfo says two stats describe the same unchanged file.
func sameRuleInfo(a, b fs.FileInfo) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if a.Size() != b.Size() || !a.ModTime().Equal(b.ModTime()) || a.Mode() != b.Mode() {
		return false
	}
	if !ruleSameFile(a, b) {
		return false
	}
	ca, cb := ruleChangeTime(a), ruleChangeTime(b)
	return ca.IsZero() == cb.IsZero() && (ca.IsZero() || ca.Equal(cb))
}

// ruleFileRevision identifies a regular file's content for the live watch.
// A settled change time is enough without reading the bytes; a file without
// one, or changed in the current clock tick, is hashed so a same-size rewrite
// with a restored modification time still changes the stamp.
func ruleFileRevision(path string, info fs.FileInfo, now time.Time, limit int64) (string, int64, error) {
	if info == nil {
		return "", 0, nil
	}
	if change := ruleChangeTime(info); !change.IsZero() && change.Before(now.Add(-ruleStampSettle)) {
		return "c:" + strconv.FormatInt(change.UnixNano(), 10), 0, nil
	}
	if limit < 0 || info.Size() > limit {
		return "", 0, fmt.Errorf("the plugin has more than %d bytes of files to fingerprint", ruleBytesMax)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	start, err := f.Stat()
	if err != nil {
		return "", 0, err
	}
	start = ruleHandleInfo(f, start)
	if !sameRuleInfo(info, start) {
		return "", 0, errRuleChanged
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, limit+1))
	if err != nil {
		return "", 0, err
	}
	if n > limit {
		return "", 0, fmt.Errorf("the plugin has more than %d bytes of files to fingerprint", ruleBytesMax)
	}
	end, err := f.Stat()
	if err != nil {
		return "", 0, err
	}
	end = ruleHandleInfo(f, end)
	if !sameRuleInfo(start, end) {
		return "", 0, errRuleChanged
	}
	return "h:" + hex.EncodeToString(h.Sum(nil)), n, nil
}
