package provider

// A plugin's accounts show their allowance as the built-ins' do: on the
// usage page, in the menu bar, beside each account, and to the gateway,
// which passes over one used up. The plugin tells it (auth.usage, see
// internal/plugin/host.js); a built-in moved onto its plugin keeps its
// card's name and icon.

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/plugin"
)

// movedCards are the names and icons the built-ins' usage cards have,
// and the sites their providers link to.
var movedCards = map[string]struct{ name, icon, site string }{
	"zed":             {"Zed", "zed", "https://zed.dev"},
	"qoder":           {"Qoder", "qoder", "https://qoder.com"},
	"factory":         {"Factory", "factory", "https://factory.ai"},
	MiMoID:            {"Xiaomi MiMo", "mimocode", "https://mimo-ai.xiaomimimo.com"},
	CommandCodePlanID: {"Command Code", "commandcode", cmdStudio},
	"kiro":            {"Kiro", "kiro-color", "https://kiro.dev"},
	"zcode":           {"ZCode", "zcode", "https://zcode.z.ai"},
	"workbuddy":       {"WorkBuddy", "workbuddy-color", "https://www.codebuddy.cn"},
	WorkBuddyAIID:     {"WorkBuddy AI", "workbuddy-color", "https://www.workbuddy.ai"},
	"cursor":          {"Cursor", "cursor", "https://cursor.com"},
	"grok":            {"Grok", "xai", "https://x.ai/cli"},
	"devin":           {"Devin", "devin", "https://devin.ai"},
}

// builtinHost is the API host the built-in id shows when it served itself,
// "" for those that show none (their requests go through their own code).
func builtinHost(id string) string {
	switch id {
	case "grok":
		return HostOf(GrokBase)
	case CommandCodePlanID:
		return HostOf(cmdAPI)
	case "factory":
		return HostOf(factoryAPI)
	case "zcode":
		return HostOf(ZCodeZaiBase)
	case "workbuddy":
		return HostOf(wbCN.api())
	case WorkBuddyAIID:
		return HostOf(wbAI.api())
	}
	return ""
}

// movedNames are the built-ins' provider names that aren't their card's.
var movedNames = map[string]string{CommandCodePlanID: "Command Code Plan"}

// pluginCard is the name and icon pp's usage cards show.
func pluginCard(pp plugin.Provider) (string, string) {
	if c, ok := movedCards[pp.ID]; ok && PluginServes(pp.ID) {
		return c.name, c.icon
	}
	name := pp.Name
	if name == "" {
		name = pp.ID
	}
	return name, PluginIcon(pp)
}

// pluginUsageLogins are the accounts of pp whose allowance can be asked:
// none of an Antigravity provider's (usageWithheld).
func pluginUsageLogins(pp plugin.Provider) []Login {
	if usageWithheld[pp.ID] {
		return nil
	}
	return pluginAskableLogins(pp)
}

// pluginAskableLogins are pp's accounts its plugin tells the allowance of.
func pluginAskableLogins(pp plugin.Provider) []Login {
	if !pp.Usage || !pp.SignedIn || movingNow(pp.ID) {
		return nil
	}
	return pluginLoginList(pp)
}

// usageWithheld are the plugin providers whose allowance magpie doesn't
// ask for: those that act only when asked (askedOnly), Antigravity's.
// Reading it is agy's /usage per account, about a dozen calls to Google,
// asked again every few minutes, and in agy-cli's case before agy 1.5.22
// through `agy -p`, the one way of running agy that Google can tell apart
// from its own TUI; developers said it puts the account at risk (xuanwo on
// X). No account row, routing or warm-up reads it on its own. "Switch
// agy's account automatically", which the user turns on, reads the account
// agy is on (agySwitchReading), a refresh of agy-cli's card or account row
// reads it once (agy_asked.go), and where agy has its own read-only
// `agy usage` (1.5.22), agy-cli's card reads the account agy is on every
// ten minutes (agy_auto_read.go).
var usageWithheld = askedOnly

// UsageWithheld says magpie asks plugin provider id for no account's
// usage (usageWithheld), so the editor says so in place of a reading.
func UsageWithheld(id string) bool { return usageWithheld[id] }

// UsageWithheldCard is the name a usageWithheld provider's usage card had,
// by the card's provider id (PluginID): the menu bar keeps a card ticked
// before magpie stopped reading it, and says why it has no figure
// (plugins#1761) rather than leaving it out without a word.
func UsageWithheldCard(cardProvider string) (string, bool) {
	for _, pp := range plugin.Cached() {
		if usageWithheld[pp.ID] && PluginID(pp.ID) == cardProvider {
			name, _ := pluginCard(pp)
			return name, true
		}
	}
	return "", false
}

// UsageUnread is why `magpie accounts` shows no allowance for agent's
// accounts, "" when magpie reads it: an Antigravity provider's is
// withheld (usageWithheld), and the retired Antigravity built-in's
// accounts, with no plugin of their own, serve nothing and are read by
// nothing. Without it a row's "windows": [] read as a reading that
// failed, and Switch by itself as one that could never fire (#1762).
func UsageUnread(agent string) string {
	if pp, ok := pluginOfAgent(agent); ok {
		if !usageWithheld[pp.ID] {
			return ""
		}
		why := "usage not read: asking Google for it every few minutes puts the account at risk"
		switch pp.ID {
		case agyCLIID:
			// the account agy is on by itself where agy has `agy usage`
			// (agy_auto_read.go); each account when the user asks
			// (agy_asked.go)
			why = "usage read when you ask (magpie quota refresh agy-cli [<account>]), and for the account agy is on every 10 minutes with agy " + agyUsageCmdMin + " or later"
		case agyTUIID:
			// read when the user asks, each account (agyTUICardFetches)
			why = "usage read only when you ask: magpie quota refresh agy-tui <account>"
		}
		if pp.ID == agySwitcher() && agyAutoSwitching() {
			why += "; Switch by itself reads the account agy is on, and app.log says why it didn't switch"
		}
		return why
	}
	if agent == "antigravity" && BuiltinRetired(agent) {
		return "retired: these sign-ins serve nothing and aren't read; agy's accounts are agy-cli's (magpie accounts agy-cli)"
	}
	return ""
}

// agySwitchReadKey marks a context as Switch automatically's own reading
// of agy-cli's accounts (nextAgyLogin): the one read usageWithheld lets by.
type agySwitchReadKey struct{}

// agySwitchReading is ctx as Switch automatically's reading.
func agySwitchReading(ctx context.Context) context.Context {
	return context.WithValue(ctx, agySwitchReadKey{}, true)
}

// isAgySwitchReading says ctx is agySwitchReading's.
func isAgySwitchReading(ctx context.Context) bool {
	on, _ := ctx.Value(agySwitchReadKey{}).(bool)
	return on
}

// agyAutoReadKey marks a context as magpie's own ten-minute reading of the
// account agy is on (agyAutoReading), where an agy-cli that knows
// usageCmdOnly checks the agy it runs itself. Switch automatically uses
// agySwitchReadKey alone, so its reads stay on printOnly without
// usageCmdOnly.
type agyAutoReadKey struct{}

// agyAutoReadCtx is ctx as agyAutoReading's own usageCmdOnly read.
func agyAutoReadCtx(ctx context.Context) context.Context {
	return context.WithValue(ctx, agyAutoReadKey{}, true)
}

// isAgyAutoReadCtx says ctx is agyAutoReadCtx's.
func isAgyAutoReadCtx(ctx context.Context) bool {
	on, _ := ctx.Value(agyAutoReadKey{}).(bool)
	return on
}

// errUsageWithheld is a usageWithheld provider's reading asked for anyway.
const errUsageWithheld = "magpie doesn't read this provider's usage"

// signInGone is a plugin's usage saying the account's sign-in is gone.
var signInGone = lazyre.New(`(?i)sign-in has (expired|lapsed)|sign in again`)

// readsLessTimed are the plugins that ask their vendor for less on a read
// magpie makes by itself (plugin.AccountUsageTimed). Only they are told
// which reads those are: a refresh reads their accounts again though one
// was read by itself within the minute (cachedLoginReading), and another
// plugin's vendor would be asked twice for the same.
var readsLessTimed = map[string]bool{"workbuddy": true, "workbuddy-ai": true}

// ownTimedRead is whether a read of l made with ctx is magpie's own, of a
// plugin in readsLessTimed: the user didn't ask for it (Asked).
func ownTimedRead(ctx context.Context, l Login) bool {
	id, ok := strings.CutPrefix(l.Agent, "plugin:")
	return ok && readsLessTimed[id] && !wasAsked(ctx)
}

// pluginLoginQuota is the allowance of one of a plugin provider's
// accounts, l.Agent being "plugin:" and its id.
func pluginLoginQuota(ctx context.Context, l Login) SubscriptionQuota {
	pp, ok := pluginOfAgent(l.Agent)
	name, icon := pluginCard(pp)
	q := SubscriptionQuota{Provider: PluginID(pp.ID), Name: name, Icon: icon, Plan: l.Plan, User: l.User, Windows: []QuotaWindow{}}
	if WalletPastPlan(pp.ID) {
		q.Wallet = pp.ID
	}
	if !ok {
		q.Error = "no such plugin provider"
		return q
	}
	// asked through the account's own proxy, whoever called: loginQuota
	// sets it for its own reads, and a refresh of agy-tui's or agy-cli's
	// card (agyTUICardFetches, agyAskedCard) and Switch automatically's
	// read come here with the provider's alone (#10413)
	ctx = ViaLogin(ctx, PluginID(pp.ID), l.User)
	asked := readWhenAsked(pp.ID) && isAgyAsked(ctx)
	autoOnly := pp.ID == agyCLIID && isAgyAutoReadCtx(ctx)
	if usageWithheld[pp.ID] && !isAgySwitchReading(ctx) && !autoOnly && !asked {
		q.Error = errUsageWithheld
		return q
	}
	key := ""
	for _, x := range pluginLogins(pp) {
		if strings.EqualFold(x.User, l.User) {
			key = x.acct.Key
		}
	}
	if key == "" {
		q.Error = "not signed in"
		return q
	}
	// a read of agy's usage, the user's or magpie's own (Switch
	// automatically's, agy_auto_read.go's), runs agy's own /usage alone
	// (`agy usage` on agy 1.5.22 and later, `agy -p /usage` before;
	// agy_asked.go), never agy acp or agy's TUI; an agy-cli too old to be
	// asked so isn't asked
	printOnly := pp.ID == agyCLIID && (asked || isAgySwitchReading(ctx) || autoOnly)
	if printOnly && agyPluginOld(pp) {
		q.Error = errAgyPluginOld
		return q
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	began := pluginSignInAt()
	read := plugin.AccountUsage
	switch {
	case asked:
		// the user's refresh: agy-cli may let agy renew an ended sign-in,
		// which Switch automatically's reading never does (plugins#1923);
		// agy-tui reads with `agy usage` in the account's home either way
		read = plugin.AccountUsageAsked
	case autoOnly:
		read = plugin.AccountUsageCmdOnly
	case printOnly:
		read = plugin.AccountUsagePrintOnly
	case ownTimedRead(ctx, l):
		read = plugin.AccountUsageTimed
	}
	u, err := read(ctx, pp.ID, key)
	if err != nil {
		q.Error = err.Error()
		return q
	}
	if u.NotRead {
		q.notRead = true
		return q
	}
	// the plugin says what the read means for the sign-in, as a built-in's
	// usage read marked the account or left it; one that doesn't say has
	// an error to sign in again mark it and a clean read clear it. What a
	// request was answered while it read is newer, and stands.
	switch {
	case u.SignIn == "expired":
		notePluginLapseSince(pp, key, http.StatusUnauthorized, began)
	case u.SignIn == "renewed":
		notePluginLapseSince(pp, key, http.StatusOK, began)
	case u.SignIn == "kept":
	case signInGone.MatchString(u.Error):
		notePluginLapseSince(pp, key, http.StatusUnauthorized, began)
	case u.Error == "":
		notePluginLapseSince(pp, key, http.StatusOK, began)
	}
	keepPluginPlan(pp, key, u.Plan)
	if len(u.Actions) > 0 && u.User != "" {
		notePluginCardKey(PluginID(pp.ID), u.User, key)
	}
	// a wallet's spend counted, for a cap to hold it (#5770)
	q = namedModelWindows(quotaOfPlugin(q, u), pp.Models)
	q = spareFreeModels(scopePluginWindows(pp.ID, q), pp.Models)
	return withWalletSpend(q, l.User, time.Now())
}

// scopePluginWindows scopes the windows a plugin tells without models
// to what they hold back. Cline's plugin tells ClinePass's 5 hours,
// Weekly and Month that way, and they hold back cline-pass/ models only,
// never a cline-free/ one or what the account's credits pay for (#7911).
// The scope is a Model, not a matches func as the built-in key's
// (clinePassOnly), because keepLast writes a Model down and keeps no
// window it can't, so a reading that failed keeps the bar.
func scopePluginWindows(providerID string, q SubscriptionQuota) SubscriptionQuota {
	if providerID != "cline" {
		return q
	}
	for i, w := range q.Windows {
		if w.Model == "" && w.Family == "" && w.Pool == "" && w.matches == nil && !w.Text && !w.Aside {
			q.Windows[i].Model = clinePassPrefix
		}
	}
	return q
}

// spareFreeModels has each window that says no models leave out the ones
// the plugin marks free, which cost the plan's allowance nothing
// (plugin.Model.Free). WorkBuddy's, Qoder's and Devin's plugins say so
// themselves (notModels); Command Code's and CatPaw's mark the models
// alone, so a window at the account's usage cap, or used up, held the free
// ones with the rest (ApocalypseYun on X). A window still counts model "",
// the account. notModels and not a matches func alone, as keepLast writes
// the list down. Where every model is free the window can only be about
// those, and holds them as before.
func spareFreeModels(q SubscriptionQuota, models []plugin.Model) SubscriptionQuota {
	var free []string
	for _, m := range models {
		if m.Free {
			free = append(free, m.ID)
		}
	}
	if len(free) == 0 || len(free) == len(models) {
		return q
	}
	for i, w := range q.Windows {
		if w.Model == "" && w.Family == "" && w.Pool == "" && w.matches == nil && !w.Text && !w.Aside {
			q.Windows[i].matches, q.Windows[i].models, q.Windows[i].notModels = windowMatches(nil, free)
		}
	}
	return q
}

// namedModelWindows scopes each window that says no models but is named
// by a model the provider serves to that model alone. Google AI Studio
// limits each model's day on its own, and its plugin
// (magpie-gemini-web's ai-studio) tells a model's cooldown as a window
// named after it, full till the cooldown ends, with no model said. Read
// as the whole account's, gemini-4-hydrogen's 429 held the account
// from every model till the reset (WangYeruo on X), while argon still
// answered. A window named otherwise ("所有模型", "5 hours") is the
// whole account's, as before.
func namedModelWindows(q SubscriptionQuota, models []plugin.Model) SubscriptionQuota {
	if len(models) == 0 {
		return q
	}
	for i, w := range q.Windows {
		if w.Model != "" || w.matches != nil || w.Family != "" || w.Pool != "" || w.Text || w.Aside {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(w.Name))
		if name == "" {
			continue
		}
		for _, m := range models {
			if strings.ToLower(m.ID) == name {
				q.Windows[i].matches, q.Windows[i].models = idSetOf([]string{name}).has, []string{name}
				break
			}
		}
	}
	return q
}

// quotaOfPlugin fills q with what the plugin told.
func quotaOfPlugin(q SubscriptionQuota, u plugin.Usage) SubscriptionQuota {
	if k := quotaKind(u.Kind, ""); k != "" {
		q.Kind = k
	}
	if u.Plan != "" {
		q.Plan = u.Plan
	}
	if u.User != "" {
		q.User = u.User
	}
	q.Balance, q.Renew, q.Error = u.Balance, u.Renew, u.Error
	q.PluginError = u.Error != ""
	if t, err := time.Parse(time.RFC3339, u.Until); err == nil {
		q.Until = &t
	}
	q.Actions = u.Actions
	if r := u.Resets; r != nil {
		q.Resets = &ResetCredits{Count: r.Count, ByWindow: r.ByWindow, FiveHour: r.FiveHour, Weekly: r.Weekly, Team: r.Team}
		if t, err := time.Parse(time.RFC3339, r.Until); err == nil {
			q.Resets.Until = &t
		}
		for _, e := range r.Each {
			c := ResetCard{Window: e.Window, ID: e.ID}
			if t, err := time.Parse(time.RFC3339, e.Until); err == nil {
				c.Until = &t
			}
			q.Resets.Each = append(q.Resets.Each, c)
		}
		sortResetCards(q.Resets.Each)
	}
	for _, x := range u.Windows {
		w := QuotaWindow{Name: x.Name, ResetSecs: x.ResetSecs, Display: x.Display,
			Amount: x.Amount, Limit: x.Limit, Unit: x.Unit,
			Span: time.Duration(x.Span * float64(time.Second)), Model: strings.ToLower(x.Model), Aside: x.Aside,
			Pool: x.Pool, Family: x.Family}
		if x.Balance != nil {
			// a wallet's balance: a reading, though it tells no share (#3950)
			b := *x.Balance
			w.Balance = &b
			// told in the plugin's words, the figure still a reading
			// (#9532)
			w.BalanceText = x.BalanceText
		}
		if x.Marker != nil {
			// a line on the meter, display only (#9314)
			m := max(0, min(100, *x.Marker))
			w.Marker = &m
		}
		used := x.Used
		if used == nil && x.Limit > 0 && x.Amount > 0 && x.Balance == nil {
			// the plugin told the window's count and not its share: the share
			// is the count's. Before, such a window was text alone and an
			// account with no other was unknown to routing (plugins#468). An
			// amount of 0 is what a count left out reads as, so it says
			// nothing yet.
			u := x.Amount / x.Limit * 100
			used = &u
		}
		if used != nil {
			w.Used = *used
		} else if x.Aside {
			// a window set aside that says no share: its Used is 0 for want
			// of one said, not a reading at 0, which quota history drew as
			// a flat 100% left line (#4825)
			w.noShare = true
		} else if x.Balance == nil {
			// the plugin didn't say how much of it is used: its text is all
			// there is, and routing has no share to count (#3650)
			w.Text, w.Aside = true, true
		}
		// a row set aside with text and nothing counted is that text: a
		// window that counts nothing yet says 0 with a count, or with no
		// text, and one that stops the account is a reading at 0
		w.Text = w.Text || x.Aside && x.Display != "" && (used == nil || *used == 0) && x.Amount == 0 && x.Limit == 0 && x.Balance == nil
		if x.Credits && used != nil && !w.Text {
			// the account goes on past it on credits it holds: routed as
			// used, with the account on its credits (Allowance.OnCredits);
			// aside only for a magpie that doesn't know it
			w.Aside, w.Credits = false, true
		}
		if t, err := time.Parse(time.RFC3339, x.ResetsAt); err == nil {
			w.ResetsAt = &t
		}
		// when the window began, in the vendor's words: a subscription's
		// month has no length its name or span tells (plugins#2849). One
		// that isn't before the reset says nothing.
		if t, err := time.Parse(time.RFC3339, x.StartsAt); err == nil && (w.ResetsAt == nil || t.Before(*w.ResetsAt)) {
			w.StartsAt = &t
		}
		if t, err := time.Parse(time.RFC3339, x.RunsOutAt); err == nil {
			w.RunsOutAt, w.RunsOut = &t, x.RunsOut
		}
		w.Outlasts = max(0, x.Outlasts)
		w.Free = x.Free
		w.matches, w.models, w.notModels = windowMatches(x.Models, x.NotModels)
		q.Windows = append(q.Windows, w)
	}
	return q
}

// windowMatches is how a plugin's window that lists models (or the
// models it doesn't count) matches a model, with the list it went by:
// nil and none when it lists neither.
func windowMatches(models, notModels []string) (func(string) bool, []string, []string) {
	if set := idSetOf(models); set != nil {
		return set.has, slices.Clone(models), nil
	}
	if set := idSetOf(notModels); set != nil {
		return func(model string) bool { return !set.has(model) }, nil, slices.Clone(notModels)
	}
	return nil, nil, nil
}

// idSet is the models a plugin's window lists (models or notModels), in
// lower case. A plugin that offers a model at its context sizes lists it by
// those (Cursor's grok-4.7@256k, grok-4.7@500k), while the model is still
// asked for by its bare id (grok-4.7, picked before the list had sizes,
// which the plugin runs at its default size): that is the same model, on
// the same allowance. So a bare id is in the set when one of its @sizes
// is, and an @size when its bare id is (Will on Discord). Any other suffix
// (ZCode's -Trial) names a model of its own, and one @size doesn't stand
// for another.
type idSet struct {
	ids  map[string]bool
	bare map[string]bool // the bare id of each listed id@size
}

func idSetOf(list []string) *idSet {
	if len(list) == 0 {
		return nil
	}
	s := &idSet{ids: map[string]bool{}, bare: map[string]bool{}}
	for _, id := range list {
		id = strings.ToLower(id)
		s.ids[id] = true
		if b, ok := bareID(id); ok {
			s.bare[b] = true
		}
	}
	return s
}

func (s *idSet) has(model string) bool {
	model = strings.ToLower(model)
	if s.ids[model] {
		return true
	}
	if b, ok := bareID(model); ok {
		return s.ids[b]
	}
	return s.bare[model]
}

// bareID is id without the @size a plugin names a context size with
// (grok-4.7@256k → grok-4.7), and whether it had one.
func bareID(id string) (string, bool) {
	i := strings.LastIndexByte(id, '@')
	if i <= 0 {
		return id, false
	}
	return id[:i], true
}

// pluginUsageFetches are a card's fetch for each plugin account that
// tells its allowance, but those placed already where their built-in's
// cards were.
func pluginUsageFetches(via func(string) context.Context, hidden, placed map[string]bool) []cardFetch {
	var out []cardFetch
	for _, pp := range plugin.Cached() {
		id := PluginID(pp.ID)
		if hidden[id] || placed[pp.ID] {
			continue
		}
		ls := pluginUsageLogins(pp)
		if len(ls) == 0 {
			continue
		}
		out = append(out, perLogin(via(id), ls, pluginCardFace(pp))...)
	}
	return out
}

// pluginUsageFetchesOf are the cards of the plugin provider id.
func pluginUsageFetchesOf(via func(string) context.Context, id string) []cardFetch {
	for _, pp := range plugin.Cached() {
		if pp.ID == id {
			return perLogin(via(id), pluginUsageLogins(pp), pluginCardFace(pp))
		}
	}
	return nil
}

// UsageAgent is the agent an account's allowance is asked for by
// (LoginUsage, Allowances): a plugin's accounts by their provider's.
func (a *Account) UsageAgent() string {
	if a.plugin != nil {
		return "plugin:" + a.plugin.ID
	}
	return a.Agent
}

// PluginAllowanceForTest is the allowance a plugin's usage answer gives
// routing, for the gateway's tests.
func PluginAllowanceForTest(usage []byte, now time.Time) Allowance {
	var u plugin.Usage
	if json.Unmarshal(usage, &u) != nil {
		return nil
	}
	return allowanceOf(aheadWindows(quotaOfPlugin(SubscriptionQuota{}, u), "", now, false), now)
}
