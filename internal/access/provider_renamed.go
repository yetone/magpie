package access

import (
	"errors"

	"github.com/yetone/magpie/internal/provider"
)

// A key held to a provider's models or accounts is held to them under the
// id the provider has now (#8934): a renamed or folded provider's
// "<provider>/<model>", "<provider>/*", its aliases' models, its
// accounts ("<provider>/<ref>", "<provider>/!<ref>"), its limits' models
// and account, and the account groups' accounts move with it. Left on the
// old id, the key's models refused the provider, and its accounts, naming
// no provider there is, let every account of the new id through
// (AllowsAccount).
func init() { provider.OnRename(MoveProvider) }

// MoveProvider gives every key, limit and account group that names the
// provider from to instead. A pattern ("re:…") is the user's own and is
// left as written.
func MoveProvider(from, to string) error {
	mu.Lock()
	defer mu.Unlock()
	ref := func(x string) string { return provider.MovedRef(x, from, to, false) }
	list := func(p *[]string) bool {
		out, ok := provider.MoveList(*p, ref)
		if ok {
			*p = out
		}
		return ok
	}
	limit := func(l *Limit) bool {
		moved := list(&l.Models)
		if n := ref(l.Account); n != l.Account {
			l.Account, moved = n, true
		}
		return moved
	}
	var errs []error
	keys, err := load()
	if err != nil {
		errs = append(errs, err)
	} else {
		changed := false
		for i := range keys {
			k := &keys[i]
			for _, p := range []*[]string{&k.Models, &k.Accounts} {
				if list(p) {
					changed = true
				}
			}
			for a, m := range k.Aliases {
				if n := ref(m); n != m {
					k.Aliases[a], changed = n, true
				}
			}
			if k.Limit != nil && limit(k.Limit) {
				changed = true
			}
			for j := range k.More {
				if limit(&k.More[j]) {
					changed = true
				}
			}
		}
		if changed {
			errs = append(errs, save(keys))
		}
	}
	gs, err := loadGroups()
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	changed := false
	for i := range gs {
		if list(&gs[i].Accounts) {
			changed = true
		}
	}
	if changed {
		errs = append(errs, saveGroups(gs))
	}
	return errors.Join(errs...)
}
