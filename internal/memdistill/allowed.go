package memdistill

import (
	"log"
	"slices"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

// origins is where the sessions the gateway recorded came from, as last
// read: one left out is due again every run, and its turns needn't be
// read again until it goes on. A map set here is never written again.
var origins struct {
	sync.Mutex
	m map[string]origin
}

type origin struct {
	last time.Time
	o    sessions.GatewayOrigin
}

// allowed leaves out of ss the conversations other computers had through
// this gateway with a key that may not use Magpie Memory (#12244): what
// memory keeps is told to every agent here, and such a key was never
// given it. The key is asked now, not when the conversation was had, and
// a session left out is not marked read, so switching Memory on for its
// key has it read by the next run. A session another computer had a part
// in is left out whole. One of this computer's agents is read whatever
// key it used, and so is every session with a file of its agent's here.
//
// A turn says where it came from (GatewayTurn.From). One recorded before
// it did is judged by its calls in the usage log, and left for a later
// run when the log can't be read or has none.
func allowed(ss []sessions.Session) []sessions.Session {
	from := map[string]sessions.GatewayOrigin{}
	unsaid := map[usage.SessionRef]time.Time{}
	origins.Lock()
	known := origins.m
	origins.Unlock()
	kept := map[string]origin{}
	for _, s := range ss {
		if !s.Gateway {
			continue
		}
		k := key(s)
		was, ok := known[k]
		if !ok || !was.last.Equal(s.Last) {
			o, err := sessions.GatewayOriginOf(s.Agent, s.ID)
			if err != nil {
				log.Printf("memdistill: %s: where it came from can't be read now, tried again next run: %v", k, err)
				continue
			}
			was = origin{s.Last, o}
		}
		kept[k], from[k] = was, was.o
		if !was.o.Unsaid.IsZero() {
			unsaid[usage.SessionRef{Agent: s.Agent, ID: s.ID}] = was.o.Unsaid
		}
	}
	origins.Lock()
	origins.m = kept
	origins.Unlock()
	logged := usage.KeysFromElsewhere(unsaid)
	may := map[string]bool{}
	return slices.DeleteFunc(ss, func(s sessions.Session) bool {
		if !s.Gateway {
			return false
		}
		o, ok := from[key(s)]
		if !ok {
			return true
		}
		keys := o.Keys
		if !o.Unsaid.IsZero() {
			old, ok := logged[usage.SessionRef{Agent: s.Agent, ID: s.ID}]
			if !ok {
				return true
			}
			keys = slices.Concat(keys, old)
		}
		return slices.ContainsFunc(keys, func(id string) bool {
			if _, ok := may[id]; !ok {
				may[id] = access.MayRemember(id)
			}
			return !may[id]
		})
	})
}
