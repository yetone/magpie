package gateway

import (
	"time"

	"github.com/yetone/magpie/internal/provider"
)

func init() { provider.KeyHeld = keyHeldOf }

// keyHeldOf is whether a request passes the key k of p over now, whatever
// its model: it rests (a rest of one of its models alone is not the key's),
// or is at the usage or spend cap set on it. The rests are this process's,
// with those kept in rests.json: a `magpie sync` beside the magpie serving
// the gateway knows of no shorter one.
func keyHeldOf(p provider.Provider, k provider.KeyAccount, now time.Time) bool {
	loadRests()
	if _, ok := restOf(p.ID + "#" + provider.KeyID(k.Key)); ok {
		return true
	}
	return keyCapHeld(&p, k, "", now) != nil || spendHeld(&p, k, now) != nil
}
