package provider

// An account's name of the user's own (#1515, aindijrncom): a team's GLM
// seats are told apart by who holds each, while the vendor names a seat
// by a masked email (31****36@qq.com) or not at all. The name is kept in
// providers.json beside the account's other settings (AccountNames), by
// the account's name in lower case; the vendor's or plugin's sign-in is
// never written to. It is shown wherever the account is: the Usage page,
// the menu bar, magpie accounts, magpie quota and /v1/magpie/quotas
// (SubscriptionQuota.Alias, Quota.Alias), the Usage page's Accounts and
// the request log's Account filter, a gateway key's accounts, and the
// Routing page (which reads accountNames from /api/providers).

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/lazyre"
)

// MaxAccountName bounds an account's name, in characters.
const MaxAccountName = 64

// cleanAccountName is a name as it is kept: spaces trimmed and run
// together, no control characters; "" for none.
func cleanAccountName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// normalAccountNames is m as it is kept: keys in lower case, names
// cleaned, accounts with none left out; nil for none.
func normalAccountNames(m map[string]string) map[string]string {
	var out map[string]string
	for u, v := range m {
		u, v = accountKey(u), cleanAccountName(v)
		if u == "" || v == "" || utf8.RuneCountInString(v) > MaxAccountName {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[u] = v
	}
	return out
}

// AccountName is the name the user gave the account user of p, "" when
// none. As with AccountCap, an account made afresh beside the agent's own
// reads it from providers.json.
func (p *Provider) AccountName(user string) string {
	names := p.AccountNames
	if names == nil {
		if s, ok := storedPicks(p.ID); ok {
			names = s.AccountNames
		}
	}
	return names[accountKey(user)]
}

// AccountByName is the one of users, accounts of the subscription id, that
// the user named ref (AccountNameOf, compared without case), "" when none
// is: an alias picks an account wherever its email does (#4532). It is an
// error when the name is two accounts', or another account's email or
// name as magpie lists it, which would then pick one of them by guess.
func AccountByName(id string, users []string, ref string) (string, error) {
	ref = cleanAccountName(ref)
	if ref == "" {
		return "", nil
	}
	var named []string
	for _, u := range users {
		if strings.EqualFold(AccountNameOf(id, u), ref) {
			named = append(named, u)
		}
	}
	switch len(named) {
	case 0:
		return "", nil
	case 1:
	default:
		return "", fmt.Errorf("%q is the name of %d accounts, %q: name one by its email, or give them names apart (magpie accounts alias)", ref, len(named), named)
	}
	for _, u := range users {
		email, _, _ := strings.Cut(u, " · ")
		if !strings.EqualFold(u, named[0]) && (strings.EqualFold(u, ref) || strings.EqualFold(strings.TrimSpace(email), ref)) {
			return "", fmt.Errorf("%q is the name of %s and the email of %s: name it by its email, or give %s another name (magpie accounts alias)", ref, named[0], u, named[0])
		}
	}
	return named[0], nil
}

// AccountNameOf is the name the user gave the account user of the
// subscription id, "" when none.
func AccountNameOf(id, user string) string {
	if user == "" {
		return ""
	}
	if s, ok := storedPicks(id); ok {
		return s.AccountNames[accountKey(user)]
	}
	return ""
}

// AccountShown is how the account user of p is shown: by the name the
// user gave it, else by the name its plugin's usage gives it (PluginUserOf),
// else as its vendor names it. Records and lists keep the vendor's name,
// the key the user's name is kept by, and look this up as they are shown,
// so a rename reaches what came before it too
// (magpie-community/plugins#310: a renamed Kiro account read by its old
// name on the requests after).
func (p *Provider) AccountShown(user string) string {
	if n := p.AccountName(user); n != "" {
		return n
	}
	return cmp.Or(p.PluginUser(user), user)
}

// PluginUser is PluginUserOf the account user of p, "" for a provider no
// plugin gives.
func (p *Provider) PluginUser(user string) string {
	if !p.IsPlugin() {
		return ""
	}
	return usageUser(p.Account.plugin.ID, user)
}

// AccountShownOf is AccountShown for the account user of the provider id.
func AccountShownOf(id, user string) string { return cmp.Or(AccountLabelOf(id, user), user) }

// AccountLabelOf is the name the account user of id goes by besides
// user itself: the user's own (AccountNameOf), else its plugin's
// (PluginUserOf); "" for none. id is a provider's or "plugin:<id>", as
// logins name a plugin's accounts.
func AccountLabelOf(id, user string) string {
	id = labelProvider(id)
	return cmp.Or(AccountNameOf(id, user), PluginUserOf(id, user))
}

// labelProvider is the provider id behind id, a provider's or
// "plugin:<id>" as logins name a plugin's accounts.
func labelProvider(id string) string {
	if p, ok := strings.CutPrefix(id, "plugin:"); ok {
		return PluginID(p)
	}
	return id
}

// AccountAlerted is AccountShownOf the account user of id as a notification
// says it, since one can go to an outside service too (Bark, Telegram …): a
// phone number that is the name of an account the user gave none is cut to
// its first three digits and last two, "138…00", with more shown where
// another account of id would read the same (shortPhone). The user's own
// name, a key's, an e-mail address and any other name are as they are
// shown.
func AccountAlerted(id, user string) string {
	id = labelProvider(id)
	shown := AccountShownOf(id, user)
	if AccountNameOf(id, user) != "" {
		return shown
	}
	if _, _, ok := phoneNamed(shown); !ok {
		return shown
	}
	var others []string
	if p := lookIn(sharedAll(), id); p != nil {
		if p.Account == nil {
			return shown // a key, by the name the user gave it
		}
		for _, u := range p.AccountRefs() {
			if AccountNameOf(id, u) == "" {
				others = append(others, AccountShownOf(id, u))
			}
		}
	}
	return shortPhone(shown, others)
}

// phoneName is a name that is a phone number, with what a plugin puts
// after one: the account's team, or a number telling two apart. A number
// alone is one only as a Chinese mobile's: an account's id is digits too.
var phoneName = lazyre.New(`^((?:(?:\+|00)?86[ -]?)?1[3-9]\d(?:[ -]?\d{4}){2}|\+\d[\d() .-]{5,18}\d|(?:\(\d{3}\) ?|\d{3}[ .-])\d{3}[ .-]\d{4})(\s.*)?$`)

// phoneNamed is the digits of the phone number name is, a Chinese one's
// without the country's code, and what follows it.
func phoneNamed(name string) (digits, rest string, ok bool) {
	m := phoneName.FindStringSubmatch(strings.TrimSpace(name))
	if m == nil {
		return "", "", false
	}
	digits = notDigit.ReplaceAllString(m[1], "")
	if d := strings.TrimPrefix(digits, "00"); len(d) == 13 && strings.HasPrefix(d, "86") {
		digits = d[2:]
	}
	return digits, m[2], true
}

// shortPhone is name, a phone number (phoneNamed), with its first three
// digits and last two shown, and as many more as tell it from each of
// others: the last ones first, never all. One of others with the same
// digits is the same number, which no digits tell apart.
func shortPhone(name string, others []string) string {
	d, rest, ok := phoneNamed(name)
	if !ok {
		return name
	}
	cut := func(d, rest string, head, tail int) string {
		if len(d) <= head+tail {
			return ""
		}
		return d[:head] + "…" + d[len(d)-tail:] + rest
	}
	for n := 5; n < len(d); n++ {
		for tail := n - 3; tail >= 2; tail-- {
			s := cut(d, rest, n-tail, tail)
			if !slices.ContainsFunc(others, func(o string) bool {
				od, orest, ok := phoneNamed(o)
				return ok && od != d && cut(od, orest, n-tail, tail) == s
			}) {
				return s
			}
		}
	}
	return cut(d, rest, 3, 2)
}

// PluginUserOf is the name a plugin's usage gives its account user
// (usage().user, a masked phone) where that isn't user itself, "" for
// none or one not read. A plugin's accountId is the account's key in
// magpie (its own name, proxy and gateway key are kept by it), so
// codearts keeps an IAM id there, iam::<domain>:user:<name>, and tells
// the phone only in usage (#4416). It is shown, never kept: what was read
// this run, else the last reading quotas.json has, so a read that fails
// or hasn't been made yet shows what was known, or user, never nothing.
func PluginUserOf(id, user string) string {
	pp, ok := pluginOfAgent(id)
	if !ok {
		return ""
	}
	return usageUser(pp.ID, user)
}

// usageUser is PluginUserOf of the plugin's provider pid.
func usageUser(pid, user string) string {
	key := strings.ToLower(strings.TrimSpace(user))
	if key == "" {
		return ""
	}
	other := func(u string) string {
		if u = strings.TrimSpace(u); strings.EqualFold(u, key) {
			return ""
		}
		return u
	}
	loginUsageCache.Lock()
	e := loginUsageCache.m["plugin:"+pid+"/"+key]
	loginUsageCache.Unlock()
	if u := other(e.q.User); u != "" {
		return u
	}
	c := &lastQuotas
	c.Lock()
	defer c.Unlock()
	c.load()
	return other(c.m[PluginID(pid)+"/"+key].Q.User)
}

// SetAccountName names the account ref of the subscription id; "" takes
// the name off.
func SetAccountName(id, ref, name string) error {
	name = cleanAccountName(name)
	if n := utf8.RuneCountInString(name); n > MaxAccountName {
		return fmt.Errorf("an account's name is at most %d characters, not %d", MaxAccountName, n)
	}
	p, err := Find(id)
	if err != nil {
		return err
	}
	if p.Account == nil {
		return fmt.Errorf("%s has keys, not signed-in accounts; a key is named in its own row", p.Name)
	}
	r, ok := p.accountRef(ref)
	if !ok {
		return fmt.Errorf("%s has no account %q", p.Name, ref)
	}
	k := accountKey(r)
	if p.AccountNames[k] == name {
		return nil
	}
	names := map[string]string{}
	for u, v := range p.AccountNames {
		names[u] = v
	}
	if name == "" {
		delete(names, k)
	} else {
		names[k] = name
	}
	p.AccountNames = names
	return Save(*p)
}

// withAccountNames is qs with each account's name of the user's own on
// its card, else the name of the key plan it stands for (Seat), as
// Alias; Named when Alias is the user's own name; and which ChatGPT seats
// tell one workspace's credits (setCreditsPools). qs is not changed: it
// is a cache's.
func withAccountNames(qs []SubscriptionQuota) []SubscriptionQuota {
	out := withKeyNames(qs)
	for i, q := range out {
		if q.From == "" {
			own := AccountNameOf(labelProvider(q.Provider), q.User)
			q.Alias, q.Named = AccountAlias(q.Provider, q.User, q.Seat), own != ""
		}
		out[i] = q
	}
	setCreditsPools(out)
	return out
}

// withKeyNames is a copy of qs with each subscription's card under the
// name the user gave it (displayNames), and each key's card (Key) named as
// the key is now (KeyShownOf): a card keeps the name its key had when it was
// read, and a rename shows on the next card served, not the next read.
// The kept cards are left as they were read.
func withKeyNames(qs []SubscriptionQuota) []SubscriptionQuota {
	out := slices.Clone(qs)
	names := displayNames()
	for i, q := range out {
		if q.Key != "" && q.From == "" {
			out[i].User = KeyShownOf(q.Provider, q.Key, q.User)
		}
		if n := names[labelProvider(q.Provider)]; n != "" && q.From == "" {
			out[i].Name = n
		}
	}
	return out
}

// Named is qs with each account's name on its card, as withAccountNames
// gives it: for cards read outside the Usage page's (LoginUsage's, a
// check-in's), so every card names an account the same way.
func Named(qs []SubscriptionQuota) []SubscriptionQuota { return withAccountNames(qs) }

// AccountAlias is the name a card or row of the account user of id goes
// by besides user (its Alias): the user's own, else its plugin's
// (AccountLabelOf), else seat, the key plan it stands in for.
func AccountAlias(id, user, seat string) string {
	return cmp.Or(AccountLabelOf(id, user), seat)
}

// NamedBy is Named of cards kept by account, as LoginUsage keeps them.
func NamedBy(m map[string]SubscriptionQuota) map[string]SubscriptionQuota {
	for k, q := range m {
		m[k] = withAccountNames([]SubscriptionQuota{q})[0]
	}
	return m
}

// Shown is how the card's account is shown: its name (Alias, set by
// withAccountNames), else as its vendor names it.
func (q SubscriptionQuota) Shown() string { return cmp.Or(q.Alias, q.User) }
