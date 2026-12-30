package update

// A release whose magpie.app this Mac's macOS is too old for. Go drops a
// macOS now and then, and the app with it, while an update only looked at
// the version: a Mac left on that macOS would have installed an app that
// doesn't start there, with no magpie left to go back with. So a release
// says the least macOS its app runs on and the last version for an older
// one, and such a Mac is handed that version instead, with Held saying what
// was passed over and why.
//
// It is said in SHA256SUMS, as a comment line, so the signature covers it
// and a magpie or a sha256sum that doesn't know the line passes over it. A
// line that isn't there or can't be read, or a Mac that doesn't say its
// version, changes nothing: the release is taken as ever, and Stage has
// one more look, at the app it unpacked.

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/lazyre"
)

// Held is a release passed over: this Mac's macOS is older than its app
// needs.
type Held struct {
	Version string `json:"version"` // the release passed over
	Needs   string `json:"needs"`   // the least macOS its app runs on, "13"
	Have    string `json:"have"`    // this Mac's, "12.7.6"
}

func (h *Held) Error() string {
	return "magpie " + h.Version + " needs macOS " + h.Needs + " or newer, and this Mac has " + h.Have
}

// macOSLine is the line of SHA256SUMS. The release workflow
// (yetone/magpie-releases) writes it, and site/worker.js reads it too.
var macOSLine = lazyre.New(`(?m)^# magpie\.app needs macOS (\d+(?:\.\d+)*) or newer; the last for an older macOS is (\d+\.\d+\.\d+)\r?$`)

// heldBy is version passed over on a Mac of macOS have. Info.plist's 13.0
// is said as macOS 13.
func heldBy(version, needs, have string) *Held {
	return &Held{Version: version, Needs: strings.TrimSuffix(needs, ".0"), Have: have}
}

// needsMacOS is the least macOS rel's app runs on and the last version for
// an older one, both "" when rel doesn't say.
func (rel *Release) needsMacOS() (least, last string) {
	if rel.Signed == nil {
		return "", ""
	}
	m := macOSLine.FindStringSubmatch(rel.Signed.Sums)
	if m == nil {
		return "", ""
	}
	return m[1], m[2]
}

// thisMacOS is this Mac's macOS, "" when it doesn't say and on any other
// system. A var for tests.
var thisMacOS = macOSVersion

// appMacOS is thisMacOS where magpie.app is what an update replaces, ""
// anywhere else: the terminal's magpie runs on its own systems. A var for
// tests.
var appMacOS = func() string {
	if Bundle() == "" {
		return ""
	}
	return thisMacOS()
}

// olderMacOS is whether macOS have is older than needs, part by part, a
// part left out counting as 0. A version it can't read is not older. Nor
// is 10.16: a Mac asked in compatibility mode says that for any macOS
// since 11.
func olderMacOS(have, needs string) bool {
	x, y := macOSParts(have), macOSParts(needs)
	if x == nil || y == nil || x[0] == 10 && len(x) > 1 && x[1] == 16 {
		return false
	}
	for i := range max(len(x), len(y)) {
		a, b := 0, 0
		if i < len(x) {
			a = x[i]
		}
		if i < len(y) {
			b = y[i]
		}
		if a != b {
			return a < b
		}
	}
	return false
}

// macOSParts is v's numbers, nil when it isn't numbers with dots.
func macOSParts(v string) []int {
	var out []int
	for _, p := range strings.Split(strings.TrimSpace(v), ".") {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil
		}
		out = append(out, n)
	}
	return out
}

// mostOlder is how many releases latestAt steps back at most, each the last
// for the macOS before the one the release after it needs.
const mostOlder = 5

// latestAt is channel's release ("" every version) this computer can run,
// from feed or GitHub (newestAt).
func latestAt(ctx context.Context, feed, lang, channel string) (*Release, error) {
	rel, err := newestAt(ctx,
		func(ctx context.Context) (*Release, error) { return latestFrom(ctx, feed, lang) },
		func(ctx context.Context) (*Release, error) { return githubLatest(ctx, lang, channel) })
	if err != nil {
		return nil, err
	}
	have := appMacOS()
	var held *Held
	for n := 1; ; n++ {
		needs, last := rel.needsMacOS()
		if !olderMacOS(have, needs) {
			rel.Held = held
			return rel, nil
		}
		if held == nil {
			held = heldBy(rel.Version, needs, have)
		}
		if n > mostOlder {
			return nil, held
		}
		rel, err = newestAt(ctx,
			func(ctx context.Context) (*Release, error) {
				old, err := latestFrom(ctx, withQuery(feed, "older", strconv.Itoa(n)), lang)
				if err == nil && old.Version != last {
					return nil, fmt.Errorf("update feed: asked for %s, answered %s", last, old.Version)
				}
				return old, err
			},
			func(ctx context.Context) (*Release, error) { return githubRelease(ctx, lang, "v"+last) })
		if err != nil {
			return nil, fmt.Errorf("%w; the last for an older macOS is %s: %w", held, last, err)
		}
	}
}

// withQuery is feed with key set to value.
func withQuery(feed, key, value string) string {
	u, err := url.Parse(feed)
	if err != nil {
		return feed
	}
	q := u.Query()
	q.Set(key, value)
	u.RawQuery = q.Encode()
	return u.String()
}

// minSystemKey finds the least macOS an app's Info.plist names.
var minSystemKey = lazyre.New(`<key>LSMinimumSystemVersion</key>\s*<string>([^<]+)</string>`)

// appHeld is why app, version's just unpacked, isn't put in: its own
// Info.plist asks for a newer macOS than this Mac has. nil when it runs
// here, and when either can't be read.
func appHeld(app, version string) *Held {
	b, err := os.ReadFile(filepath.Join(app, "Contents", "Info.plist"))
	if err != nil {
		return nil
	}
	m := minSystemKey.FindSubmatch(b)
	if m == nil {
		return nil
	}
	have, needs := thisMacOS(), strings.TrimSpace(html.UnescapeString(string(m[1])))
	if !olderMacOS(have, needs) {
		return nil
	}
	return heldBy(version, needs, have)
}

var heldMu sync.Mutex

// heldFile is this computer's own note, never synced.
func heldFile() string { return filepath.Join(appdir.Config(), "update-held-macos") }

// SayHeld is whether the user is still to be told that this Mac gets no
// newer version, and notes that they are: once for each macOS magpie comes
// to need, not for every release. One that can't be noted isn't said, or it
// would be said at every check.
func SayHeld(h *Held) bool {
	heldMu.Lock()
	defer heldMu.Unlock()
	f := heldFile()
	if b, err := os.ReadFile(f); err == nil && strings.TrimSpace(string(b)) == h.Needs {
		return false
	}
	if os.MkdirAll(filepath.Dir(f), 0o755) != nil {
		return false
	}
	return os.WriteFile(f, []byte(h.Needs+"\n"), 0o600) == nil
}
