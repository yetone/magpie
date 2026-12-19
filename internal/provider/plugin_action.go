package provider

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

// A plugin's usage card can name buttons of its own (auth.usage's
// actions: the vendor's banked resets used, its top-up page opened),
// which the plugin runs on the user's click (auth.action). magpie runs
// none by itself and has no vendor's action in it: it hands the click to
// the plugin, says what came of it, opens the https page the plugin
// gives, and reads the card again.

// pluginCardKeys is the sign-in key of each plugin card that named
// actions, by its provider and the user it shows, which the plugin may
// say differently from the sign-in's name (quotaOfPlugin).
var pluginCardKeys struct {
	sync.Mutex
	m map[string]string
}

func notePluginCardKey(card, user, key string) {
	c := &pluginCardKeys
	c.Lock()
	defer c.Unlock()
	if c.m == nil {
		c.m = map[string]string{}
	}
	c.m[card+"\x00"+strings.ToLower(user)] = key
}

// errNoCardAction is a card with no such action, or no plugin behind it.
var errNoCardAction = errors.New("this card has no such action")

// RunPluginAction runs the action id of provider's card for account user
// (the card's provider and user, as the Usage page has them), as the
// plugin does it, and reads the card again. It is the user's click:
// nothing in magpie calls it on its own.
func RunPluginAction(ctx context.Context, provider, user, id string) (plugin.ActionResult, error) {
	pp, key, login, ok := pluginCardAccount(provider, user)
	if !ok {
		return plugin.ActionResult{}, errNoCardAction
	}
	if !pp.Actions {
		return plugin.ActionResult{}, errNoCardAction
	}
	// through the account's own proxy, else its provider's, as its
	// requests and its card's reading go (ViaLogin), never the global one
	// past them: accounts given proxies of their own are kept off one
	// address (chen on Discord)
	actx, cancel := context.WithTimeout(ViaLogin(ctx, provider, login), 2*time.Minute)
	r, err := pluginAccountAction(actx, pp.ID, key, id)
	cancel()
	// what it did shows on the card: read it again, whatever came of it
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	RefreshUsage(rctx, provider, user)
	cancel()
	return r, err
}

// pluginAccountAction runs a card's action in the plugin; tests replace
// it.
var pluginAccountAction = plugin.AccountAction

// pluginCardAccount is the plugin provider and sign-in key of the card
// of provider for user, and the name the accounts list has for that
// sign-in, which its proxy is kept by (AccountProxies): the card's user,
// unless the plugin says the account differently on its card.
func pluginCardAccount(provider, user string) (plugin.Provider, string, string, bool) {
	for _, pp := range plugin.Cached() {
		if PluginID(pp.ID) != provider {
			continue
		}
		ls := pluginLogins(pp)
		for _, l := range ls {
			if strings.EqualFold(l.User, user) {
				return pp, l.acct.Key, l.User, true
			}
		}
		c := &pluginCardKeys
		c.Lock()
		key, ok := c.m[provider+"\x00"+strings.ToLower(user)]
		c.Unlock()
		if ok {
			login := user
			for _, l := range ls {
				if l.acct.Key == key {
					login = l.User
					break
				}
			}
			return pp, key, login, true
		}
	}
	return plugin.Provider{}, "", "", false
}
