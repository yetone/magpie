package update

// How often an update is downloaded by itself. magpie releases many times
// a day, and each download is the whole app (43 to 111 MB), so a check
// every half hour downloaded up to 48 of them a day, and one every six
// hours (the default) four: "一直更新我的流量都受不了" (xianhongtao on
// Discord). With downloads automatic, one is downloaded by itself at most
// once in FetchEvery, the newest out at that moment; a check in between
// only says one is out (the app's "found"), and a click on Check,
// Download update or Restart to update still downloads at once, as does
// an update marked urgent. The time of the last download is kept in a
// file, so a restart into the version just downloaded doesn't start the
// day over.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/appdir"
)

// FetchEvery is the least time between two downloads nobody clicked for.
const FetchEvery = 24 * time.Hour

type fetched struct {
	At time.Time `json:"at"`
}

var fetchedMu sync.Mutex

func fetchedFile() string { return filepath.Join(appdir.Config(), "update-fetched.json") }

// FetchedAt is when an update was last downloaded, zero for never or a
// note that can't be read (the next one is downloaded as before).
func FetchedAt() time.Time {
	fetchedMu.Lock()
	defer fetchedMu.Unlock()
	data, err := os.ReadFile(fetchedFile())
	if err != nil {
		return time.Time{}
	}
	var f fetched
	if json.Unmarshal(data, &f) != nil {
		return time.Time{}
	}
	return f.At
}

// NoteFetched keeps at as when an update was last downloaded.
func NoteFetched(at time.Time) {
	fetchedMu.Lock()
	defer fetchedMu.Unlock()
	data, err := json.Marshal(fetched{At: at})
	if err != nil {
		return
	}
	f := fetchedFile()
	if os.MkdirAll(filepath.Dir(f), 0o755) != nil {
		return
	}
	tmp := f + ".tmp"
	if os.WriteFile(tmp, data, 0o600) != nil {
		return
	}
	if os.Rename(tmp, f) != nil {
		os.Remove(tmp)
	}
}

// FetchOpen is whether a download nobody clicked for may start at now,
// the last one having been at last: FetchEvery has passed since, or the
// clock was set back past it (a note from the future would hold every
// download until then).
func FetchOpen(last, now time.Time) bool {
	return last.IsZero() || now.Sub(last) >= FetchEvery || now.Before(last)
}
