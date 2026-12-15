package sessions

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// gatewayIndexReads counts the walks of the recording store's day folders
// (gatewayWhere), for the tests: a listing makes one, not one a session.
var gatewayIndexReads atomic.Int64

// GatewayIndexReads is how many times the recording store's day folders
// were walked to index them, for the tests.
func GatewayIndexReads() int64 { return gatewayIndexReads.Load() }

// GatewayRecords is what magpie recorded of the gateway's sessions,
// indexed once, when first asked, for one listing: each session's title
// and the size of what is kept of it. The Sessions page asked
// GatewayTitle once a row, and each call walked every day folder of the
// store again; with ~12,000 sessions over weeks of days that was most of
// a request (choco9527 on Discord). The size of only the rows a page
// shows is read, not a walk of every file kept.
type GatewayRecords struct {
	root   string
	cutoff time.Time
	none   bool
	once   sync.Once
	// where: each identity's day folders, every day kept (expired ones not
	// pruned yet too, which a size counts and a title doesn't), oldest
	// first
	where map[string][]string
}

// ReadGatewayRecords is the recording store as it is now; nothing is read
// until a title or size is asked.
func ReadGatewayRecords() *GatewayRecords {
	r := &GatewayRecords{root: gatewayDir(), cutoff: gatewayCutoff(settings.Shared(), time.Now())}
	if _, err := os.Stat(r.root); err != nil {
		r.none = true
	}
	return r
}

func (r *GatewayRecords) index() map[string][]string {
	r.once.Do(func() { r.where = gatewayWhere(r.root, time.Time{}) })
	return r.where
}

// Title is GatewayTitle, from the index.
func (r *GatewayRecords) Title(agent, id string) string {
	if r.none || agent == "" || id == "" {
		return ""
	}
	days := r.index()[gatewayIdentity(agent, id)]
	if !r.cutoff.IsZero() {
		kept := days[:0:0]
		for _, d := range days {
			if !gatewayDayGone(d, r.cutoff) {
				kept = append(kept, d)
			}
		}
		days = kept
	}
	return gatewayTitleIn(r.root, days, agent, id)
}

// Size is what conversation text magpie keeps of a session, in bytes: every
// file kept of it, on every day.
func (r *GatewayRecords) Size(agent, id string) int64 {
	if r.none || agent == "" || id == "" {
		return 0
	}
	ident := gatewayIdentity(agent, id)
	var n int64
	for _, day := range r.index()[ident] {
		filepath.WalkDir(filepath.Join(r.root, day, ident), func(p string, d os.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return nil
			}
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
			return nil
		})
	}
	return n
}
