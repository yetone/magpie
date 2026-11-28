package sessions

import (
	"os"
	"strconv"
	"time"
)

// stampSettled is how old a file's time must be for a later write to
// stamp a later one: Linux stamps a file from a clock a tick (a few
// milliseconds) coarse, so a page written over in place within a tick of
// the read before leaves the same time and size. filememo waits as long.
const stampSettled = 2 * time.Second

// stampNow is the clock sqliteStamp tells fresh by. Tests set it.
var stampNow = time.Now

// sqliteStamp is another app's SQLite database at path as its and its
// -wal's times and sizes tell it, and fresh when either was written
// within stampSettled: a write after a read made then, in the same tick
// and of the same size, leaves the same stamp, so what was read under a
// fresh stamp is read again, however old the stamp is by then. ok is
// false when the database isn't there.
func sqliteStamp(path string) (stamp string, fresh, ok bool) {
	now := stampNow()
	for _, p := range []string{path, path + "-wal"} {
		fi, err := os.Stat(p)
		if err != nil {
			if p == path {
				return "", false, false
			}
			stamp += "-;"
			continue
		}
		stamp += strconv.FormatInt(fi.ModTime().UnixNano(), 10) + ":" + strconv.FormatInt(fi.Size(), 10) + ";"
		if now.Sub(fi.ModTime()) < stampSettled {
			fresh = true
		}
	}
	return stamp, fresh, true
}
