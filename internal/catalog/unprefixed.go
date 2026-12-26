package catalog

import (
	"strings"
	"sync"
)

// Unprefixed is the model a provider's id is when the provider lists it
// without its maker's name in front, by what the provider's own catalogs
// (models.dev ids, first match wins) say of that very id: the spelling
// models.dev gives the model (Spelling), "" when nothing says so.
//
// Kimi Code lists Kimi K3.1 Pro as k3.1-pro and K3 as k3, whose entries
// models.dev gives the canonical_model_id moonshotai/kimi-k3.1-pro and
// moonshotai/kimi-k3; OpenCode Go and Devin serve them as kimi-k3.1-pro,
// so the group magpie found for the model left Kimi Code out (tmr11235 on
// X). A relay's minimax/m3.1-flash is MiniMax-M3.1-Flash the same way.
//
// Only a dropped prefix counts, never the canonical id alone: models.dev
// gives Kimi Code's k3.1-pro-highspeed the canonical kimi-k3.1-pro and
// k3-256k kimi-k3, which are other models (another speed, another
// window). So the id is the canonical's with a maker's name taken off the
// front — words of letters, "kimi-", "minimax-" — and nothing else: k3.1-pro
// is kimi-k3.1-pro, never kimi-k3.1 nor kimi-k3. An id that goes on past
// the canonical (k3.1-pro-highspeed past kimi-k3.1-pro) is that maker's
// name in front of the whole id, kimi-k3.1-pro-highspeed, only where
// models.dev knows a model by it; k3-256k, whose kimi-k3-256k it doesn't,
// stays its own.
func Unprefixed(catalogs []string, id string) string {
	if len(catalogs) == 0 || id == "" {
		return ""
	}
	c := load()
	k := SameModel(id)
	for _, pid := range catalogs {
		if s, ok := c.unprefixedOf(pid)[k]; ok {
			return s
		}
	}
	return ""
}

// unprefixedIndexes are what unprefixedOf made so far, by provider.
type unprefixedIndexes struct {
	sync.Mutex
	by map[string]map[string]string
}

// unprefixedOf is, for the models.dev provider pid, the spelling each of
// its models listed without a maker's prefix is (Unprefixed), by the
// model's SameModel id, built once a load.
func (c *loadedCatalog) unprefixedOf(pid string) map[string]string {
	c.unprefixedIndexes.Lock()
	defer c.unprefixedIndexes.Unlock()
	if x, ok := c.unprefixedIndexes.by[pid]; ok {
		return x
	}
	x := map[string]string{}
	for key, m := range c.mdev[pid].Models.all() {
		if _, _, ok := strings.Cut(m.Canonical, "/"); !ok {
			continue
		}
		b, canon := SameModel(key), SameModel(m.Canonical)
		if b == "" || b == canon {
			continue
		}
		if s := c.unprefixedAs(b, canon); s != "" {
			if was, ok := x[b]; !ok || s < was {
				x[b] = s
			}
		}
	}
	if c.unprefixedIndexes.by == nil {
		c.unprefixedIndexes.by = map[string]map[string]string{}
	}
	c.unprefixedIndexes.by[pid] = x
	return x
}

// unprefixedAs is the spelling of the model b (an id as SameModel gives
// it) is, given the one it is listed under, canon (also so given): canon
// itself when b is canon with a maker's name taken off the front, that name
// before b when b goes on past such a canon and models.dev knows a model by
// it, else "".
func (c *loadedCatalog) unprefixedAs(b, canon string) string {
	for i := 0; i < len(canon); i++ {
		if canon[i] != '-' {
			continue
		}
		maker, rest := canon[:i], canon[i+1:]
		if !lettersOnly(maker) {
			return "" // a version or a size is no maker's name, nor after one
		}
		switch {
		case b == rest:
			return c.spellingOr(canon)
		case strings.HasPrefix(b, rest+"-"):
			if s := c.normal[maker+"-"+b]; s != "" {
				return s
			}
		}
	}
	return ""
}

// spellingOr is models.dev's spelling of the model k (a SameModel id),
// else k.
func (c *loadedCatalog) spellingOr(k string) string {
	if s := c.normal[k]; s != "" {
		return s
	}
	return k
}

// lettersOnly is whether s is a maker's name: words of letters a-z
// joined by "-" ("kimi", "moonshot-kimi").
func lettersOnly(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; (c < 'a' || c > 'z') && c != '-' {
			return false
		}
	}
	return true
}
