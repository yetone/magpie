package tui

// The pages beside the agents: providers (keys, models, balances) and
// usage — what the app's Providers and Usage views do, in the terminal.
// Routing is in routing.go, sessions in sessions.go, the library in
// library.go.

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/fx"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

type page int

const (
	pageAgents page = iota
	pageProviders
	pageGroups
	pageUsage
	pageSessions
	pageLibrary
)

var pageNames = []string{"agents", "providers", "routing", "usage", "sessions", "library"}

// ask is a line to type: a key, a family, a group's name.
type ask struct {
	crumbs  []string
	hint    string
	problem string
	input   textinput.Model
	empty   bool // enter with nothing typed is an answer too
	onEnter func(string) tea.Cmd
}

// askMsg opens a line to type, from a step that comes before it.
type askMsg struct{ a ask }

// balanceMsg is what is left on each provider's key, by id.
type balanceMsg map[string]string

// ---- providers --------------------------------------------------------------

func (m *model) reloadProviders() {
	m.provs = provider.All()
	m.provsErr = provider.FileError()
	m.prow = clamp(m.prow, len(m.provs))
}

// balancesCmd asks every vendor it can what is left on its key.
func balancesCmd(ps []provider.Provider) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		out := balanceMsg{}
		var mu sync.Mutex
		var wg sync.WaitGroup
		for _, p := range ps {
			wg.Add(1)
			go func() {
				defer wg.Done()
				amount, ok, err := provider.Balance(ctx, p)
				if !ok {
					return
				}
				v := amount
				if err != nil {
					v = trf("balance: %s", err.Error())
					if r := []rune(v); len(r) > 60 {
						v = string(r[:60]) + "…"
					}
				}
				mu.Lock()
				out[p.ID] = v
				mu.Unlock()
			}()
		}
		wg.Wait()
		return out
	}
}

func (m model) updateProviders(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	n := len(m.provs)
	key := msg.String()
	if key != "d" {
		m.confirm = ""
	}
	switch key {
	case "j", "down":
		if n > 0 {
			m.prow = (m.prow + 1) % n
		}
		return m, nil
	case "k", "up":
		if n > 0 {
			m.prow = (m.prow + n - 1) % n
		}
		return m, nil
	case "a":
		m.openPresets()
		return m, nil
	case "b":
		m.flash, m.flashOK = tr("asking the vendors for balances…"), true
		return m, balancesCmd(m.provs)
	}
	if n == 0 {
		return m, nil
	}
	p := m.provs[m.prow]
	switch key {
	case "enter", " ":
		m.openProviderModels(p.ID)
	case "e":
		if p.Account != nil {
			m.flash, m.flashOK = trf("%s is a signed-in account: its key is the agent's sign-in", p.Name), false
			return m, nil
		}
		if p.IsVertex() {
			// its token is minted from the user's Google credentials
			m.flash, m.flashOK = trf("%s takes no key · magpie provider set %s credentials=… impersonate=… changes its Google credentials", p.Name, p.ID), false
			return m, nil
		}
		in := newInput(tr("the API key"))
		in.EchoMode = textinput.EchoPassword
		in.EchoCharacter = '•'
		m.openAsk(ask{crumbs: []string{tr("providers"), p.Name, tr("key")}, input: in,
			hint: trf("now %s · the key is kept in magpie's providers file", dash(provider.Mask(p.Key))),
			onEnter: func(v string) tea.Cmd {
				return saveProvider(p.ID, func(p *provider.Provider) { p.Key = v; provider.ForgetBalances() }, trf("%s key %s", p.Name, provider.Mask(v)))
			}})
	case "w":
		if p.IsVertex() {
			m.flash, m.flashOK = trf("%s is asked at your Google Cloud project · magpie provider set %s project=… location=… changes it", p.Name, p.ID), false
			return m, nil
		}
		pr := provider.Preset(p.Preset)
		if pr != nil && pr.Kind == provider.KindLocal {
			id, name := p.ID, p.Name
			now := provider.AddressOf(p.Chat, p.Responses, p.Anthropic)
			m.openAsk(localAddressAsk(*pr, []string{tr("providers"), name, tr("address")}, now, func(v string) tea.Cmd {
				q := p
				_ = q.AtAddress(v)
				// the address it opened with: URLs set apart (an Anthropic
				// URL on another host) aren't moved onto the first one's
				if at := provider.AddressOf(q.Chat, q.Responses, q.Anthropic); v == "" || at == now {
					return func() tea.Msg { return flashMsg{text: trf("%s address unchanged", name), ok: true} }
				}
				return saveProvider(id, func(p *provider.Provider) {
					_ = p.AtAddress(v)
					provider.ForgetBalances()
				}, trf("%s address %s", name, provider.AddressOf(q.Chat, q.Responses, q.Anthropic)))
			}))
			return m, nil
		}
		if pr == nil && p.Account == nil && len(customURLs(p)) > 0 {
			// a provider of the user's own: its base URLs, one by one
			// (luluxiu_1_4392 on Discord: on Linux, the TUI had no way to
			// change one)
			m.openAsk(customURLsAsk(p, customURLs(p), nil))
			return m, nil
		}
		if pr == nil || pr.Endpoint == "" {
			m.flash, m.flashOK = trf("%s is asked at its vendor's address · magpie provider set %s url=… changes a custom one's", p.Name, p.ID), false
			return m, nil
		}
		now := p.Chat
		if now == "" {
			now = p.Responses
		}
		if p.IsRemoteMagpie() {
			now = p.Anthropic // the address as typed, without /v1
		}
		id, name := p.ID, p.Name
		m.openAsk(endpointAsk(*pr, []string{tr("providers"), name, tr("address")}, now, func(v string) tea.Cmd {
			return saveProvider(id, func(p *provider.Provider) {
				p.Chat, p.Responses = v, v
				if p.IsRemoteMagpie() {
					p.Anthropic = "" // put again from the address typed
				}
				provider.ForgetBalances()
			}, trf("%s address %s", name, v))
		}))
	case "f":
		in := newInput(tr("a tag, e.g. relay"))
		in.SetValue(p.Family)
		m.openAsk(ask{crumbs: []string{tr("providers"), p.Name, tr("family")}, input: in, empty: true,
			hint: tr("agents can be shown only some families: magpie visible <agent> <family>"),
			onEnter: func(v string) tea.Cmd {
				return saveProvider(p.ID, func(p *provider.Provider) { p.Family = v }, trf("%s family %s", p.Name, dash(v)))
			}})
	case "g":
		if p.Account != nil {
			m.flash, m.flashOK = trf("%s is a signed-in account: quota groups are for a provider with an API key", p.Name), false
			return m, nil
		}
		m.openAsk(quotaGroupAsk(quotaGroupEditor{providerID: p.ID, step: quotaGroupNameStep}))
		return m, nil
	case "u":
		// listed, then all but those in a group, then groups only
		only, hide := p.HideGrouped && !p.Unlisted, !p.HideGrouped && !p.Unlisted
		what := tr("its models are listed")
		if only {
			what = tr("serves only through routing groups")
		} else if hide {
			what = tr("lists its models but for those a listed routing group has")
		}
		return m, saveProvider(p.ID, func(p *provider.Provider) { p.Unlisted, p.HideGrouped = only, hide }, p.Name+" "+what)
	case "l":
		m.openLimitRests(p)
	case "o":
		off := !p.Off
		what := tr("switched on")
		if off {
			what = tr("switched off: agents are given none of its models")
		}
		id := p.ID
		return m, reseatCmd(func() error { return provider.SetOff(id, off) }, p.Name+" "+what)
	case "t":
		m.flash, m.flashOK = trf("testing %s…", p.Name), true
		return m, testCmd(p)
	case "m":
		// the vendor's list asked again, as the app editor's Fetch models does
		m.flash, m.flashOK = trf("asking %s for its models…", p.Name), true
		return m, refetchCmd(p.ID)
	case "d":
		if m.confirm != "provider/"+p.ID {
			m.confirm = "provider/" + p.ID
			m.flash, m.flashOK = trf("press d again to remove %s", p.Name), false
			return m, nil
		}
		m.confirm = ""
		id := p.ID
		return m, reseatCmd(func() error { return provider.Delete(id) }, trf("removed %s", p.Name))
	}
	return m, nil
}

// limitRestName names what a provider's keys and accounts rest for
// (provider.LimitRests), in the app editor's words.
func limitRestName(v string) string {
	switch v {
	case provider.LimitRestQuota:
		return tr("Only out of quota")
	case provider.LimitRestNever:
		return tr("Never")
	}
	return tr("Out of quota or rate limited")
}

// openLimitRests picks what p's keys and accounts rest for, where the
// app's editor offers it.
func (m *model) openLimitRests(p provider.Provider) {
	if !p.TakesLimitRestOff() {
		m.flash, m.flashOK = trf("%s's limits are the vendor's own: it always rests for them", p.Name), false
		return
	}
	var items []agent.Option
	for _, v := range []string{provider.LimitRestBoth, provider.LimitRestQuota, provider.LimitRestNever} {
		note := limitRestName(v)
		if v == p.LimitRests() {
			note = "● " + tr("now") + " · " + note
		}
		items = append(items, agent.Option{Value: v, Note: note})
	}
	id, name := p.ID, p.Name
	m.pk = picker{
		crumbs: []string{tr("providers"), name, tr("rests")},
		input:  newInput(""),
		items:  items,
		onPick: func(v string) tea.Cmd {
			return func() tea.Msg {
				if err := provider.SetLimitRests(id, v); err != nil {
					return flashMsg{text: err.Error()}
				}
				return flashMsg{text: trf("%s rests: %s", name, limitRestName(v)), ok: true}
			}
		},
	}
	m.pk.refilter()
	m.mode = modePick
	m.back = modeList
}

type quotaGroupStep int

const (
	quotaGroupNameStep quotaGroupStep = iota
	quotaGroupUsedStep
	quotaGroupLimitStep
	quotaGroupAdvancedStep
	quotaGroupURLStep
	quotaGroupMethodStep
	quotaGroupResetStep
	quotaGroupPeriodStep
	quotaGroupExpiringStep
	quotaGroupExpiresStep
	quotaGroupModelsStep
	quotaGroupStatsStep
	quotaGroupAlertStep
	quotaGroupDoneStep
)

type quotaGroupEditor struct {
	providerID string
	original   string
	group      provider.QuotaGroup
	step       quotaGroupStep
}

func quotaGroupAsk(e quotaGroupEditor) ask {
	in := newInput("")
	a := ask{input: in, empty: true}
	a.crumbs = []string{tr("providers"), tr("quota group")}
	switch e.step {
	case quotaGroupNameStep:
		a.crumbs = []string{tr("providers"), tr("quota group")}
		in.Placeholder = tr("a quota group's name")
		a.hint = tr("enter one you already have to change it, or a new name")
		a.empty = false
	case quotaGroupUsedStep:
		a.crumbs = append(a.crumbs, e.group.Name, tr("used"))
		in.Placeholder = tr("$data.month.used")
		in.SetValue(e.group.Used)
		a.hint = tr("a balance field or a share ending in %")
		a.empty = false
	case quotaGroupLimitStep:
		a.crumbs = append(a.crumbs, e.group.Name, tr("limit"))
		in.Placeholder = "100"
		in.SetValue(e.group.Limit)
		a.hint = tr("a field or a number; empty keeps no limit")
	case quotaGroupAdvancedStep:
		a.crumbs = append(a.crumbs, e.group.Name, tr("advanced"))
		in.Placeholder = tr("advanced fields? yes")
		a.hint = tr("its URL, method, reset, period, expiring credits, models, statistics-only flag and alert stay folded until yes is typed")
	case quotaGroupURLStep:
		a.crumbs = append(a.crumbs, e.group.Name, tr("URL"))
		in.Placeholder = tr("https://relay.example.com/month")
		in.SetValue(e.group.URL)
		a.hint = tr("empty reads the provider's Balance URL")
	case quotaGroupMethodStep:
		a.crumbs = append(a.crumbs, e.group.Name, tr("method"))
		in.Placeholder = tr("POST or GET")
		in.SetValue(e.group.Method)
		a.hint = tr("GET is the default")
	case quotaGroupResetStep:
		a.crumbs = append(a.crumbs, e.group.Name, tr("resets at"))
		in.Placeholder = tr("data.month.resets_at@")
		in.SetValue(e.group.Reset)
		a.hint = tr("a path in the reply; empty uses the period")
	case quotaGroupPeriodStep:
		a.crumbs = append(a.crumbs, e.group.Name, tr("renewal"))
		in.Placeholder = tr("day, week, month, or none")
		in.SetValue(e.group.Period)
		a.hint = tr("the period renews on this computer's clock")
	case quotaGroupExpiringStep:
		a.crumbs = append(a.crumbs, e.group.Name, tr("expiring"))
		in.Placeholder = tr("sum(data.batches.*.left)")
		in.SetValue(e.group.RunsOut)
		a.hint = tr("how much is lost unspent soon, in the limit's unit; empty for none")
	case quotaGroupExpiresStep:
		a.crumbs = append(a.crumbs, e.group.Name, tr("expires at"))
		in.Placeholder = tr("data.batches.*.expires_at")
		in.SetValue(e.group.RunsOutAt)
		a.hint = tr("a path in the reply; through a list, the soonest time ahead")
	case quotaGroupModelsStep:
		a.crumbs = append(a.crumbs, e.group.Name, tr("models"))
		in.Placeholder = tr("claude-opus-5-5,gpt-5.5")
		in.SetValue(strings.Join(e.group.Models, ","))
		a.hint = tr("comma-separated model ids; empty counts every model")
	case quotaGroupStatsStep:
		a.crumbs = append(a.crumbs, e.group.Name, tr("statistics only"))
		in.Placeholder = tr("statistics only? no")
		if e.group.StatsOnly {
			in.Placeholder = tr("statistics only? yes")
		}
		a.hint = tr("yes shows and keeps the group without stopping the key")
	case quotaGroupAlertStep:
		a.crumbs = append(a.crumbs, e.group.Name, tr("alert"))
		in.Placeholder = "80"
		if e.group.Alert > 0 {
			in.SetValue(strconv.Itoa(e.group.Alert))
		}
		a.hint = tr("a percentage from 0 to 100; empty follows Settings")
	}
	a.input = in
	a.onEnter = func(v string) tea.Cmd {
		next, err := quotaGroupAtStep(e, v)
		if err != nil {
			return func() tea.Msg {
				retry := quotaGroupAsk(e)
				retry.input.SetValue(v)
				retry.problem = err.Error()
				return askMsg{retry}
			}
		}
		if next.step == quotaGroupDoneStep {
			return quotaGroupSave(next)
		}
		return func() tea.Msg { return askMsg{quotaGroupAsk(next)} }
	}
	return a
}

func quotaGroupAtStep(e quotaGroupEditor, value string) (quotaGroupEditor, error) {
	switch e.step {
	case quotaGroupNameStep:
		p, err := provider.Find(e.providerID)
		if err != nil {
			return e, err
		}
		if i := slices.IndexFunc(p.QuotaGroups, func(g provider.QuotaGroup) bool {
			return strings.EqualFold(g.Name, value)
		}); i >= 0 {
			e.group = p.QuotaGroups[i]
			e.group.Models = slices.Clone(e.group.Models)
			e.original = p.QuotaGroups[i].Name
		} else if len(provider.NormalQuotaGroups(p.QuotaGroups)) >= provider.QuotaGroupsMax {
			return e, fmt.Errorf("%s", trf("a provider keeps at most %d quota groups", provider.QuotaGroupsMax))
		} else {
			e.group = provider.QuotaGroup{Name: value}
		}
		e.step = quotaGroupUsedStep
	case quotaGroupUsedStep:
		if strings.TrimSpace(value) == "" {
			return e, fmt.Errorf("%s", tr("Used needs a balance field or a share ending in %"))
		}
		e.group.Used = value
		e.step = quotaGroupLimitStep
	case quotaGroupLimitStep:
		e.group.Limit = value
		e.step = quotaGroupAdvancedStep
	case quotaGroupAdvancedStep:
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "", "no", "false", "off":
			e.step = quotaGroupDoneStep
		case "yes", "true", "on":
			e.step = quotaGroupURLStep
		default:
			return e, fmt.Errorf("%s", tr("type yes to open the folded fields, or enter to save"))
		}
	case quotaGroupURLStep:
		e.group.URL = strings.TrimSpace(value)
		e.step = quotaGroupMethodStep
	case quotaGroupMethodStep:
		switch strings.ToUpper(strings.TrimSpace(value)) {
		case "", "GET":
			e.group.Method = ""
		case "POST":
			e.group.Method = "POST"
		default:
			return e, fmt.Errorf("%s", tr("the method is GET or POST"))
		}
		e.step = quotaGroupResetStep
	case quotaGroupResetStep:
		e.group.Reset = strings.TrimSpace(value)
		e.step = quotaGroupPeriodStep
	case quotaGroupPeriodStep:
		switch period := strings.ToLower(strings.TrimSpace(value)); period {
		case "", "none":
			e.group.Period = ""
		case "day", "week", "month":
			e.group.Period = period
		default:
			return e, fmt.Errorf("%s", tr("the period is day, week, month, or none"))
		}
		e.step = quotaGroupExpiringStep
	case quotaGroupExpiringStep:
		e.group.RunsOut = strings.TrimSpace(value)
		e.step = quotaGroupExpiresStep
	case quotaGroupExpiresStep:
		e.group.RunsOutAt = strings.TrimSpace(value)
		if (e.group.RunsOut == "") != (e.group.RunsOutAt == "") {
			return e, fmt.Errorf("%s", tr("expiring needs both how much and when"))
		}
		e.step = quotaGroupModelsStep
	case quotaGroupModelsStep:
		e.group.Models = nil
		for id := range strings.SplitSeq(value, ",") {
			if id = strings.TrimSpace(id); id != "" && !slices.Contains(e.group.Models, id) {
				e.group.Models = append(e.group.Models, id)
			}
		}
		e.step = quotaGroupStatsStep
	case quotaGroupStatsStep:
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "":
		case "no", "false", "off":
			e.group.StatsOnly = false
		case "yes", "true", "on":
			e.group.StatsOnly = true
		default:
			return e, fmt.Errorf("%s", tr("statistics only is yes or no"))
		}
		e.step = quotaGroupAlertStep
	case quotaGroupAlertStep:
		value = strings.TrimSpace(value)
		if value == "" {
			e.group.Alert = 0
		} else {
			n, err := strconv.Atoi(value)
			if err != nil || n < 0 || n > 100 {
				return e, fmt.Errorf("%s", tr("the alert is a whole percentage from 0 to 100"))
			}
			e.group.Alert = n
		}
		e.step = quotaGroupDoneStep
	}
	return e, nil
}

func quotaGroupSave(e quotaGroupEditor) tea.Cmd {
	return func() tea.Msg {
		p, err := provider.Find(e.providerID)
		if err != nil {
			return flashMsg{text: err.Error()}
		}
		groups := provider.NormalQuotaGroups(p.QuotaGroups)
		if e.original == "" {
			if slices.ContainsFunc(groups, func(g provider.QuotaGroup) bool {
				return strings.EqualFold(g.Name, e.group.Name)
			}) {
				return flashMsg{text: trf("%s already exists · choose another quota group name", e.group.Name)}
			}
			if len(groups) >= provider.QuotaGroupsMax {
				return flashMsg{text: trf("a provider keeps at most %d quota groups; this one was not saved", provider.QuotaGroupsMax)}
			}
			groups = append(groups, e.group)
		} else {
			i := slices.IndexFunc(groups, func(g provider.QuotaGroup) bool {
				return strings.EqualFold(g.Name, e.original)
			})
			if i < 0 {
				return flashMsg{text: trf("%s changed while you were editing it; start again", e.original)}
			}
			groups[i] = e.group
		}
		p.QuotaGroups = groups
		if err := provider.Save(*p); err != nil {
			return flashMsg{text: err.Error()}
		}
		return flashMsg{text: trf("A quota group %s saved", e.group.Name), ok: true}
	}
}

// reseatCmd makes a change that may take models away from the agents on
// them, and says which it moved to others (agent.Reseat).
func reseatCmd(change func() error, done string) tea.Cmd {
	return movedCmd(func() ([]agent.Move, error) { return agent.Reseat(change) }, done)
}

func movedCmd(change func() ([]agent.Move, error), done string) tea.Cmd {
	return func() tea.Msg {
		moved, err := change()
		if err != nil {
			return flashMsg{text: err.Error()}
		}
		for _, mv := range moved {
			if mv.Error != "" {
				done += "; " + mv.String()
				continue
			}
			done += "; " + trf("moved %s", mv.String())
		}
		return flashMsg{text: done, ok: true}
	}
}

// saveProvider changes one provider and saves it.
func saveProvider(id string, change func(*provider.Provider), done string) tea.Cmd {
	return func() tea.Msg {
		p, err := provider.Find(id)
		if err != nil {
			return flashMsg{text: err.Error()}
		}
		change(p)
		if err := provider.Save(*p); err != nil {
			return flashMsg{text: err.Error()}
		}
		return flashMsg{text: done, ok: true}
	}
}

// refetchCmd asks the provider's vendor for its model list again and says
// how many it has and how many agents are offered, or why there is none:
// the app editor's Fetch models, which the TUI had no way to do (akic404 on
// Discord: a provider added here had 0 models and nothing to fetch them).
func refetchCmd(id string) tea.Cmd {
	return func() tea.Msg {
		p, err := provider.Find(id)
		if err != nil {
			return flashMsg{text: err.Error()}
		}
		if p.IsPlugin() {
			return flashMsg{text: trf("%s's models are what its plugin lists", p.Name)}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		before, had := p.ListedIDs()
		ctx, keys := provider.CountKeysRead(ctx)
		ms, dropped, err := p.Refetch(ctx)
		if h := provider.RemoteReachHint(*p, err); h != "" {
			// a Remote magpie not connected to: what to check there
			return flashMsg{text: p.Name + ": " + trf("no model list · %s · m asks again", h)}
		}
		if err != nil {
			return flashMsg{text: p.Name + ": " + fetchNote(err)}
		}
		text := p.Name + ": " + modelsNote(id, len(ms))
		// and how the list differs from the one before (chen on Discord)
		if q, err := provider.Find(id); err == nil {
			if c := listChangeNote(q.ListChangeSince(before, had)); c != "" {
				text += " · " + c
			}
		}
		if keys.Unread > 0 {
			// the others' lists are what was read (#9997)
			text += " · " + trf("%d of %d keys not read", keys.Unread, keys.Keys)
		}
		if len(dropped) > 0 {
			text += " · " + trf("gone from its list, so no longer picked: %s", strings.Join(dropped, ", "))
		}
		return flashMsg{text: text, ok: len(ms) > 0}
	}
}

// modelsNote says how many models the vendor's list had and how many of
// them agents are offered.
func modelsNote(id string, fetched int) string {
	text := trf("%d models from its list", fetched)
	if p, err := provider.Find(id); err == nil {
		text += " · " + trf("%d for agents (↵ picks)", len(p.Exposed()))
	}
	return text
}

// listChangeNote is how a fetched list differs from the one before it
// (provider.ListChange), as the app's Fetch models says it; nothing on a
// first fetch.
func listChangeNote(c *provider.ListChange) string {
	if c == nil {
		return ""
	}
	var parts []string
	switch n := len(c.Added); {
	case n == 1:
		parts = append(parts, tr("1 new model"))
	case n > 1:
		parts = append(parts, trf("%d new models", n))
	}
	switch n := len(c.Removed); {
	case n == 1:
		parts = append(parts, tr("1 fewer model"))
	case n > 1:
		parts = append(parts, trf("%d fewer models", n))
	}
	if len(parts) == 0 {
		return tr("same as last time")
	}
	return strings.Join(parts, " · ")
}

// fetchNote is why a model list wasn't had, short enough for the status
// line: the first URL's answer.
func fetchNote(err error) string {
	e, _, _ := strings.Cut(err.Error(), "; ")
	if r := []rune(e); len(r) > 140 {
		e = string(r[:140]) + "…"
	}
	return trf("no model list · %s · m asks again", strings.TrimPrefix(e, "no model list: "))
}

func testCmd(p provider.Provider) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var parts []string
		ok := true
		for _, r := range p.Test(ctx) {
			if r.OK {
				parts = append(parts, fmt.Sprintf("%s ✓ %d ms", r.Protocol, r.Millis))
				continue
			}
			ok = false
			e := r.Error
			if r.Status != 0 {
				e = fmt.Sprintf("%d %s", r.Status, r.Error)
			}
			if rs := []rune(e); len(rs) > 80 {
				e = string(rs[:80]) + "…"
			}
			parts = append(parts, fmt.Sprintf("%s ✗ %s", r.Protocol, e))
		}
		if len(parts) == 0 {
			return flashMsg{text: p.Name + ": " + tr("nothing to test")}
		}
		return flashMsg{text: p.Name + ": " + strings.Join(parts, " · "), ok: ok}
	}
}

// modelOptions are a provider's models, those agents are shown marked.
func modelOptions(id string) []agent.Option {
	p, err := provider.Find(id)
	if err != nil {
		return nil
	}
	on := map[string]bool{}
	for _, x := range p.Exposed() {
		on[x.ID] = true
	}
	var out []agent.Option
	seen := map[string]bool{}
	names := p.ModelNames()
	add := func(id, name string) {
		if seen[id] {
			return
		}
		seen[id] = true
		note := "○ " + tr("off")
		if on[id] {
			note = "● " + tr("on")
		}
		if n, ok := names[id]; ok {
			name = n // the user's (magpie model name)
		}
		if name != "" && name != id {
			note += " · " + name
		}
		out = append(out, agent.Option{Value: id, Note: note})
	}
	for _, x := range p.Exposed() {
		add(x.ID, x.Name)
	}
	for _, x := range p.Available() {
		add(x.ID, x.Name)
	}
	return out
}

// openProviderModels lists a provider's models; enter turns one on or off
// for agents, and the list stays open.
func (m *model) openProviderModels(id string) {
	p := m.provs[m.prow]
	m.pk = picker{
		crumbs: []string{tr("providers"), p.Name, tr("models")},
		input:  newInput(tr("filter models")),
		items:  modelOptions(id),
		relist: func() []agent.Option { return modelOptions(id) },
		empty:  tr("no models known yet · ctrl+r asks the vendor for them"),
		// the list asked again from here, where its models are looked at
		// (#2113), as m does on the providers list
		refetch: func() tea.Cmd { return refetchCmd(id) },
		toggle: func(model string) ([]agent.Option, string, bool) {
			p, err := provider.Find(id)
			if err != nil {
				return nil, err.Error(), false
			}
			ids := p.Picks()
			if !p.Picking() {
				for _, x := range p.Exposed() {
					ids = append(ids, x.ID)
				}
			}
			verb := "on"
			if i := slices.Index(ids, model); i >= 0 {
				if len(ids) == 1 {
					return nil, tr("one model has to stay on"), false
				}
				ids = slices.Delete(slices.Clone(ids), i, i+1)
				verb = "off"
			} else {
				ids = append(slices.Clone(ids), model)
				// one turned off here and on again that a ChatGPT
				// account's list doesn't have is still offered
				p.ByHand = append(p.ByHand, model)
			}
			p.Models = ids
			// a toggle is a pick made now: the last model listed since
			// turned off stays off (provider.SavePicks)
			if err := provider.SavePicks(*p); err != nil {
				return nil, err.Error(), false
			}
			items := modelOptions(id)
			if !slices.ContainsFunc(items, func(o agent.Option) bool { return o.Value == model }) {
				// a vendor whose list wasn't fetched knows only those on:
				// the one just turned off stays to be turned on again
				items = append(items, agent.Option{Value: model, Note: "○ " + tr("off")})
			}
			return items, model + " " + tr(verb), true
		},
	}
	m.pk.refilter()
	m.mode = modePick
}

// kindNote is what a preset is, beside its name in the add list: another
// computer's magpie is said to be one, not filed under the relays (Avalon
// on Discord didn't find it there).
func kindNote(k provider.Kind) string {
	if k == provider.KindRemote {
		return tr("another computer's magpie, shared on its network")
	}
	switch k {
	case provider.KindVendor:
		return tr("vendor")
	case provider.KindRelay:
		return tr("relay")
	case provider.KindLocal:
		return tr("local")
	case provider.KindPartner:
		return tr("partner")
	}
	return string(k)
}

// openPresets picks a vendor magpie knows, then asks for its key, or for
// Google Vertex AI the project it takes in place of one.
func (m *model) openPresets() {
	var items []agent.Option
	var shown []string
	for _, d := range provider.Partners() {
		items = append(items, agent.Option{Value: d.ID, Note: d.Name + " · " + tr("partner (sponsor)")})
		shown = append(shown, d.ID)
	}
	go func() {
		provider.CountPartner(provider.PartnerShown, shown...)
		provider.NoticePartners(shown...)
	}()
	for _, d := range provider.Presets() {
		items = append(items, agent.Option{Value: d.ID, Note: d.Name + " · " + kindNote(d.Kind)})
	}
	for _, c := range customAPIs {
		items = append(items, agent.Option{Value: c.id, Note: trf("your own · %s API, at its address", tr(c.name))})
	}
	m.pk = picker{
		crumbs: []string{tr("providers"), tr("add")},
		input:  newInput(tr("a vendor magpie knows, or custom for your own API")),
		items:  items,
		onPick: func(id string) tea.Cmd {
			if i := slices.IndexFunc(customAPIs, func(c customAPI) bool { return c.id == id }); i >= 0 {
				return func() tea.Msg { return askMsg{customURLAsk(customAPIs[i])} }
			}
			return func() tea.Msg {
				p, err := provider.FromPreset(id)
				if err != nil {
					return flashMsg{text: err.Error()}
				}
				if p.IsVertex() {
					return askMsg{vertexProjectAsk(p)}
				}
				// a vendor reached at the user's own address (a remote
				// magpie, Azure OpenAI) has none of the preset's: it is
				// asked for first, as the app's editor asks it
				if pr := provider.Preset(id); pr != nil && pr.Endpoint != "" {
					return askMsg{endpointAsk(*pr, []string{tr("providers"), tr("add"), p.Name, tr("address")}, "", func(addr string) tea.Cmd {
						return func() tea.Msg {
							p.Chat, p.Responses = addr, addr
							return askMsg{addKeyAsk(p)}
						}
					})}
				}
				// a local server can listen on another port, or be another
				// computer's: asked first, Enter alone keeping the preset's
				if pr := provider.Preset(id); pr != nil && pr.Kind == provider.KindLocal {
					return askMsg{localAddressAsk(*pr, []string{tr("providers"), tr("add"), p.Name, tr("address")}, "", func(addr string) tea.Cmd {
						return func() tea.Msg {
							_ = p.AtAddress(addr)
							return askMsg{addKeyAsk(p)}
						}
					})}
				}
				return askMsg{addKeyAsk(p)}
			}
		},
	}
	m.pk.refilter()
	m.mode = modePick
}

// customAPI is an API a provider of the user's own is asked on, as the
// app's custom provider editor names it, and magpie provider add's url=,
// responses=, anthropic= and gemini= set it.
type customAPI struct {
	id, name, example string
	set               func(p *provider.Provider, url string)
}

// customAPIs are what a custom provider is added as from the TUI, which
// had vendors magpie knows alone (hezz1891 on Discord: a server's TUI had
// no way to add one's own relay).
var customAPIs = []customAPI{
	{"custom-openai", "OpenAI compatible (Chat Completions)", "https://api.example.com/v1", func(p *provider.Provider, u string) { p.Chat = u }},
	{"custom-responses", "OpenAI Responses", "https://api.example.com/v1", func(p *provider.Provider, u string) { p.Responses = u }},
	{"custom-anthropic", "Anthropic compatible (Messages)", "https://api.example.com", func(p *provider.Provider, u string) { p.Anthropic = u }},
	{"custom-gemini", "Gemini compatible", "https://api.example.com/v1beta", func(p *provider.Provider, u string) { p.Gemini = u }},
}

// customURLAsk asks for the base URL of a provider of the user's own on
// api, then its name and its key, and adds it.
func customURLAsk(api customAPI) ask {
	return ask{crumbs: []string{tr("providers"), tr("add"), tr("custom"), tr("base URL")}, input: newInput(api.example),
		hint: tr(api.name) + " · " + trf("the base URL, e.g. %s", api.example), empty: true,
		onEnter: func(v string) tea.Cmd {
			return func() tea.Msg {
				u, err := url.Parse(v)
				if v == "" || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
					return flashMsg{text: trf("the base URL is an http:// or https:// address, e.g. %s", api.example)}
				}
				in := newInput(u.Hostname())
				return askMsg{ask{crumbs: []string{tr("providers"), tr("add"), tr("custom"), tr("name")}, input: in,
					hint: trf("its name in magpie · enter for %s", u.Hostname()), empty: true,
					onEnter: func(name string) tea.Cmd {
						return func() tea.Msg {
							if name == "" {
								name = u.Hostname()
							}
							p := provider.Provider{Name: name}
							api.set(&p, strings.TrimRight(v, "/"))
							return askMsg{addKeyAsk(p)}
						}
					}}}
			}
		}}
}

// customURLs are the APIs a provider of the user's own has a base URL
// for, in customAPIs' order.
func customURLs(p provider.Provider) []customAPI {
	var out []customAPI
	for _, c := range customAPIs {
		if customURLOf(p, c) != "" {
			out = append(out, c)
		}
	}
	return out
}

// customURLOf is p's base URL on api.
func customURLOf(p provider.Provider, api customAPI) string {
	switch api.id {
	case "custom-openai":
		return p.Chat
	case "custom-responses":
		return p.Responses
	case "custom-anthropic":
		return p.Anthropic
	}
	return p.Gemini
}

// customURLsAsk asks for each of p's base URLs in turn, the one it has
// now typed in, and saves those changed once all are answered: enter
// alone keeps one, as typed or emptied.
func customURLsAsk(p provider.Provider, apis []customAPI, typed []string) ask {
	api := apis[len(typed)]
	in := newInput(api.example)
	in.SetValue(customURLOf(p, api))
	return ask{crumbs: []string{tr("providers"), p.Name, tr("base URL")}, input: in, empty: true,
		hint: tr(api.name) + " · " + tr("enter keeps it"),
		onEnter: func(v string) tea.Cmd {
			return func() tea.Msg {
				if v != "" {
					u, err := url.Parse(v)
					if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
						return flashMsg{text: trf("the base URL is an http:// or https:// address, e.g. %s", api.example)}
					}
				}
				typed := append(slices.Clone(typed), strings.TrimRight(v, "/"))
				if len(typed) < len(apis) {
					return askMsg{customURLsAsk(p, apis, typed)}
				}
				var set []int
				var said []string
				for i, c := range apis {
					if typed[i] != "" && typed[i] != customURLOf(p, c) {
						set = append(set, i)
						said = append(said, typed[i])
					}
				}
				if len(set) == 0 {
					return flashMsg{text: trf("%s base URL unchanged", p.Name), ok: true}
				}
				return saveProvider(p.ID, func(q *provider.Provider) {
					for _, i := range set {
						apis[i].set(q, typed[i])
					}
					provider.ForgetBalances()
				}, trf("%s base URL %s", p.Name, strings.Join(said, " · ")))()
			}
		}}
}

// addKeyAsk asks for the key of p, a preset's provider, and adds it.
func addKeyAsk(p provider.Provider) ask {
	in := newInput(tr("the API key"))
	in.EchoMode = textinput.EchoPassword
	in.EchoCharacter = '•'
	hint := tr("the key is kept in magpie's providers file")
	if p.KeysURL != "" {
		hint = trf("keys: %s", p.KeysURL)
	}
	return ask{crumbs: []string{tr("providers"), tr("add"), p.Name}, input: in, hint: hint, empty: true,
		onEnter: func(key string) tea.Cmd {
			p.Key = key
			return addCmd(p)
		}}
}

// vertexProjectAsk asks for the Google Cloud project of p, a Google Vertex
// AI provider, and adds it there. It takes no key: its requests are signed
// with the user's Google credentials, whose file and service account are
// set from the CLI, as its location is. Nothing typed is said to be needed,
// as Save says it.
func vertexProjectAsk(p provider.Provider) ask {
	return ask{crumbs: []string{tr("providers"), tr("add"), p.Name, tr("project")}, input: newInput(tr("your Google Cloud project's id")), empty: true,
		hint: tr("no key: signed with gcloud's Application Default Credentials (gcloud auth application-default login)") + "\n" +
			trf("magpie provider set %s location=… credentials=… impersonate=… changes the rest", provider.FreeID(p.ID)),
		onEnter: func(project string) tea.Cmd {
			p.Vertex = &provider.Vertex{Project: project}
			return addCmd(p)
		}}
}

// addCmd adds p, a preset's provider, and says what came of asking its
// vendor for its models.
func addCmd(p provider.Provider) tea.Cmd {
	return func() tea.Msg {
		id, err := provider.Add(p)
		if err != nil {
			return flashMsg{text: err.Error()}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		saved, err := provider.Find(id)
		if err != nil {
			return flashMsg{text: err.Error()}
		}
		// the vendor's list, and what came of asking it: a list that
		// failed said so, not an "added" over 0 models (akic404 on
		// Discord)
		text := trf("added %s", saved.Name)
		ms, err := saved.Fetch(ctx)
		if err != nil && saved.DecideOnly() {
			// a System One API: its list isn't what it is for
			return flashMsg{text: text, ok: true}
		}
		if h := provider.RemoteReachHint(*saved, err); h != "" {
			// a Remote magpie not connected to: what to check on its
			// computer, not Go's words cut short (remote_reach.go)
			return flashMsg{text: text + " · " + h}
		}
		if err != nil {
			return flashMsg{text: text + " · " + fetchNote(err)}
		}
		if saved.IsRemoteMagpie() {
			// the user's own hub: its MCP servers, skills and prompts
			// come with it, as in the app (library.AddedRemote,
			// starballl on X)
			if _, shared := library.AddedRemote(ctx, id, true, true); shared {
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 2*provider.RemoteLibraryWait)
					defer cancel()
					_, _ = library.UseRemoteLibrary(ctx, id)
				}()
			}
		}
		return flashMsg{text: text + " · " + modelsNote(id, len(ms)), ok: len(ms) > 0}
	}
}

// endpointAsk asks for the address of a vendor reached at the user's own
// (pr.Endpoint is its example): a remote magpie's, as the other
// computer's magpie shows it in Settings → Network and sharing, under
// Share on local network.
// Nothing typed is said to be needed, as the app's editor says it.
func endpointAsk(pr provider.PresetDef, crumbs []string, now string, then func(string) tea.Cmd) ask {
	in := newInput(pr.Endpoint)
	in.SetValue(now)
	hint := pr.EndpointHint
	if hint == "" {
		hint = trf("the address it is reached at, e.g. %s", pr.Endpoint)
	}
	return ask{crumbs: crumbs, input: in, hint: hint, empty: true,
		onEnter: func(v string) tea.Cmd {
			if v == "" {
				need := pr.EndpointNeeded
				if need == "" {
					need = tr("Your resource's endpoint is needed")
				}
				return func() tea.Msg { return flashMsg{text: need} }
			}
			return then(v)
		}}
}

// localAddressAsk asks where a local server's preset (KindLocal) is
// reached, now being what it has; the preset's own address is the
// placeholder. Enter alone keeps it, and a refused address is said.
func localAddressAsk(pr provider.PresetDef, crumbs []string, now string, then func(string) tea.Cmd) ask {
	in := newInput(provider.AddressOf(pr.Chat, pr.Responses, pr.Anthropic))
	in.SetValue(now)
	return ask{crumbs: crumbs, input: in, empty: true,
		hint: tr("where the server listens: another port, or another computer's address"),
		onEnter: func(v string) tea.Cmd {
			if _, err := provider.AtAddress(pr, v); err != nil {
				return func() tea.Msg { return flashMsg{text: err.Error()} }
			}
			return then(v)
		}}
}

// listError is provider.Provider.ListError; tests stand in for it.
var listError = func(p provider.Provider) string { return p.ListError() }

// signedOut is Provider.SignedOut, for a test to stand in for.
var signedOut = func(p provider.Provider) bool { return p.SignedOut() }

func (m model) viewProviders() string {
	var b strings.Builder
	b.WriteString(m.header())
	b.WriteString("\n\n")
	if m.provsErr != nil {
		b.WriteString(pad + "  " + sBad.Render("! "+m.provsErr.Error()) + "\n\n")
	}
	if len(m.provs) == 0 {
		if m.provsErr == nil {
			b.WriteString(pad + "  " + sMuted.Render(tr("no providers yet · a adds one")))
		}
		return b.String()
	}
	type row struct{ name, id, key, models, note, warn string }
	var rows []row
	var w [4]int
	for _, p := range m.provs {
		r := row{name: p.Shown(), id: p.ID}
		switch {
		case p.Off:
			r.key = "○ " + tr("switched off")
		case p.Account != nil && signedOut(p):
			// every account in use refused, as magpie providers says it
			r.key = "○ " + trf("%s is signed out", p.AccountShown(p.Account.User))
		case p.Account != nil:
			r.key = "● " + p.AccountShown(p.Account.User)
		case p.IsVertex() && !p.Ready():
			r.key = "○ " + tr("needs a project")
		case p.IsVertex():
			// no key: a token minted from the user's Google credentials,
			// as magpie providers says it
			r.key = "● " + tr("Google credentials")
			if p.Vertex != nil && p.Vertex.Impersonate != "" {
				r.key += " " + trf("as %s", p.Vertex.Impersonate)
			}
		case p.Key != "":
			r.key = "● " + provider.KeyShown(p.KeyName, p.Key)
		case p.Ready():
			r.key = "● " + tr("no key needed")
		default:
			r.key = "○ " + tr("no key")
		}
		r.models = trf("%d models", len(p.Exposed()))
		var notes []string
		if p.Off {
			// how to switch it on again, as magpie providers says it
			notes = append(notes, tr("o switches it on"))
		}
		if v, ok := m.bal[p.ID]; ok {
			notes = append(notes, v)
		}
		if p.Family != "" {
			notes = append(notes, trf("family %s", p.Family))
		}
		if p.Unlisted {
			notes = append(notes, tr("groups only"))
		} else if p.HideGrouped {
			notes = append(notes, tr("grouped ones hidden"))
		}
		if v := p.LimitRests(); v != provider.LimitRestBoth {
			notes = append(notes, trf("rests: %s", limitRestName(v)))
		}
		r.note = strings.Join(notes, " · ")
		// a plugin's account showing its defaults alone says why, as the
		// app's editor does (gnayiab on X: Cursor in WSL's TUI had Auto
		// alone and nothing said)
		if e := listError(p); e != "" {
			r.warn = trf("couldn't list its models: %s", e)
		}
		for i, s := range []string{r.name, r.id, r.key, r.models} {
			w[i] = max(w[i], lipgloss.Width(s))
		}
		rows = append(rows, r)
	}
	visible := max(3, m.h-7)
	start := 0
	if m.prow >= visible {
		start = m.prow - visible + 1
	}
	for i := start; i < min(len(rows), start+visible); i++ {
		r := rows[i]
		marker, name := "  ", sName.Render(padRight(r.name, w[0]))
		if i == m.prow {
			marker, name = sCursor.Render("▸ "), sNameOn.Render(padRight(r.name, w[0]))
		}
		key := sMuted.Render(padRight(r.key, w[2]))
		if strings.HasPrefix(r.key, "○") {
			key = sBad.Render(padRight(r.key, w[2]))
		}
		line := pad + marker + name + "  " + sFaint.Render(padRight(r.id, w[1])) + "  " + key + "  " + sText.Render(padRight(r.models, w[3])) + "  " + sMuted.Render(r.note)
		if r.warn != "" {
			if r.note != "" {
				line += sMuted.Render(" · ")
			}
			line += sBad.Render(r.warn)
		}
		b.WriteString(line + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// ---- usage ------------------------------------------------------------------

var periods = []usage.Period{usage.Today, usage.Week, usage.Month, usage.All}

var periodNames = map[usage.Period]string{usage.Today: "today", usage.Week: "7 days", usage.Month: "30 days", usage.All: "all time"}

// quotaMsg is what is left of every subscription, plan bought with a key
// and key balance, as the app's Usage page shows them. reading is that a
// read of the accounts' usage was still under way, so qs may be the stale
// copy it replaces; gen is the load it answers (model.qgen).
type quotaMsg struct {
	qs      []provider.SubscriptionQuota
	reading bool
	gen     int
}

// The Usage page reads as the app's does (loadQuotas in app.js): opening
// it is asking (an asked read, Claude Code's /usage run) unless the last
// ask was within quotasOpenGap, and an answer given while a read is under
// way is asked for again every quotasAgain, quotasTries times at most,
// until the new one has landed (#959). The terminal asked only once a
// session, so the page kept what it first read till r was pressed
// (sean_80289 on Discord).
var (
	quotasOpenGap = 30 * time.Second
	quotasAgain   = 1500 * time.Millisecond
)

const quotasTries = 20

// readQuotas is every card, and whether a read is still under way; a var
// so tests can stand in for the vendors.
var readQuotas = func(asked bool) ([]provider.SubscriptionQuota, bool) {
	ctx := context.Background()
	if asked {
		provider.AskClaudeUsage() // the page opened, or r pressed
		ctx = provider.Asked(ctx)
	}
	// the page is up, and asks again while a read is under way
	provider.UsageSeen()
	ctx, cancel := context.WithTimeout(provider.InParts(ctx), 12*time.Second)
	defer cancel()
	// a WorkBuddy (China) account's line says how its daily check-in went,
	// as its card in the app does
	qs := provider.InProviderOrder(provider.WithCheckins(provider.Quotas(ctx)))
	return qs, provider.SubscriptionUsageReading()
}

func quotasCmd(asked bool, gen int) tea.Cmd {
	return func() tea.Msg {
		qs, reading := readQuotas(asked)
		return quotaMsg{qs: usageShown(qs, settings.Load()), reading: reading, gen: gen}
	}
}

// loadQuotas starts a read of the cards, asked or not, which stands in
// for any read before it still on its way.
func (m *model) loadQuotas(asked bool) tea.Cmd {
	if asked {
		m.qaskedAt = time.Now()
	}
	m.qsentAt = time.Now()
	m.qasked = true
	m.qgen++
	m.qtries = 0
	return quotasCmd(asked, m.qgen)
}

// gotQuotas takes a read's answer, and asks again while the read it was
// given under is still on its way and the page is up.
func (m *model) gotQuotas(msg quotaMsg) tea.Cmd {
	if msg.gen != m.qgen {
		return nil // a load since stands in for it
	}
	m.quotas = msg.qs
	if !msg.reading || m.page != pageUsage || m.qtries >= quotasTries {
		return nil
	}
	m.qtries++
	gen := m.qgen
	return tea.Tick(quotasAgain, func(time.Time) tea.Msg { return quotasCmd(false, gen)() })
}

// While the Usage page is up its cards are read again, unasked, once
// quotasEvery has passed since the last read went out, as the app's
// Routing and Providers read theirs while in sight (quotasInSight in
// app.js; JNDliuliuM on X): the page kept what it read when opened until
// r was pressed. An unasked read asks each vendor at most once a minute
// (the caches in internal/provider), and none with allowances read only
// when asked (#1518). Run looks whether one is due every quotasLook
// (lookForQuotas).
var (
	quotasEvery = time.Minute
	quotasLook  = 15 * time.Second
)

// quotaTickMsg is lookForQuotas' look.
type quotaTickMsg struct{}

// lookForQuotas sends the program a quotaTickMsg every quotasLook until
// the func it gives back is called (once).
func lookForQuotas(p *tea.Program) func() {
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(quotasLook)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				p.Send(quotaTickMsg{})
			}
		}
	}()
	return func() { close(done) }
}

// quotasDue reads the cards again when the Usage page is up and the last
// read went out quotasEvery ago; nil otherwise.
func (m *model) quotasDue() tea.Cmd {
	if m.page != pageUsage || !m.qasked || time.Since(m.qsentAt) < quotasEvery {
		return nil
	}
	return m.loadQuotas(false)
}

// checkinMsg is what came of c, WorkBuddy's daily check-in pressed now.
type checkinMsg struct {
	text string
	ok   bool
}

// The check-in; vars so tests can stand in for WorkBuddy and Trae CN.
var (
	checkinHere  = provider.CheckInWorkBuddy
	hasWorkBuddy = provider.HasWorkBuddy
	checkinTrae  = provider.CheckInTrae
	hasTrae      = provider.HasTrae
	checkinMM    = provider.CheckInMiniMax
	hasMiniMax   = provider.HasMiniMax
	checkinQd    = provider.CheckInQoder
	hasQoder     = provider.HasQoder
	checkinPl    = func(ctx context.Context) []provider.WorkBuddyCheckin { return provider.CheckInPlugins(ctx) }
	hasPlugin    = provider.HasPluginCheckin
)

// checkinCmd presses WorkBuddy's daily check-in (签到) now for every
// WorkBuddy (China) account signed in here not in yet today, all at once,
// as the app's Usage card's "Check in now" and magpie accounts checkin do:
// the built-in's or the plugin's (akic404 on Discord: the TUI had no way
// to); and Trae CN's (每日签到) for each Trae CN account (#694), and
// MiniMax Code's for each MiniMax Code account (#811), and Qoder's daily
// credits for each Qoder account, and each plugin's own check-in
// (auth.checkin) for its accounts. It says
// how each account stands: the credits and streak, in
// already today, or why not. A shared magpie's accounts are checked in
// on that magpie, from its own app, TUI or CLI.
func checkinCmd() tea.Msg {
	// Check in all's: what the user left out of it stays out (#9907)
	ctx, cancel := context.WithTimeout(provider.ForCheckinAll(context.Background()), 2*time.Minute)
	defer cancel()
	var parts []string
	failed := 0
	if hasWorkBuddy() {
		for _, r := range checkinHere(ctx) {
			if r.Outcome == provider.CheckinFailed {
				failed++
			}
			parts = append(parts, checkinWords(r))
		}
	}
	if hasTrae() {
		for _, r := range checkinTrae(ctx) {
			if r.Outcome == provider.CheckinFailed {
				failed++
			}
			parts = append(parts, checkinWords(r))
		}
	}
	if hasMiniMax() {
		for _, r := range checkinMM(ctx) {
			if r.Outcome == provider.CheckinFailed {
				failed++
			}
			parts = append(parts, checkinWords(r))
		}
	}
	if hasQoder() {
		for _, r := range checkinQd(ctx) {
			if r.Outcome == provider.CheckinFailed {
				failed++
			}
			parts = append(parts, checkinWords(r))
		}
	}
	if hasPlugin() {
		for _, r := range checkinPl(ctx) {
			if r.Outcome == provider.CheckinFailed {
				failed++
			}
			parts = append(parts, checkinWords(r))
		}
	}
	if len(parts) == 0 {
		return checkinMsg{text: tr("no WorkBuddy (China), Trae CN, MiniMax Code, Qoder or check-in plugin account is signed in · only they have the daily check-in")}
	}
	return checkinMsg{text: strings.Join(parts, "; "), ok: failed == 0}
}

// checkinWords is how an account's check-in stands, in a few words.
func checkinWords(r provider.WorkBuddyCheckin) string {
	who := cmp.Or(r.Name, r.User) // by the name the user gave it
	switch {
	case r.By == "trae" && who == "":
		who = "Trae CN"
	case r.By == "trae":
		who = "Trae CN " + who
	case r.By == "minimax" && who == "":
		who = "MiniMax Code"
	case r.By == "minimax":
		who = "MiniMax Code " + who
	case r.By == "qoder" && who == "":
		who = "Qoder"
	case r.By == "qoder":
		who = "Qoder " + who
	case r.Vendor != "":
		who = strings.TrimSpace(r.Vendor + " " + who)
	case who == "":
		who = "WorkBuddy"
	}
	switch r.Outcome {
	case provider.CheckinDone, provider.CheckinInactive, provider.CheckinIneligible:
		if r.Again {
			// maybe the vendor's day before (#3326)
			return who + ": " + againWords(r) + checkinWhy(r)
		}
	}
	switch r.Outcome {
	case provider.CheckinClaimed, provider.CheckinDone:
		s := trf("%s checked in today", who)
		if r.Credit > 0 {
			s += fmt.Sprintf(" +%g", r.Credit)
		}
		if r.Streak > 0 {
			s += " · " + trf("a %d-day streak", r.Streak)
		}
		if r.Outcome == provider.CheckinDone || !r.Asked {
			s += " · " + tr("already")
		}
		return s
	case provider.CheckinIneligible:
		return trf("%s isn't eligible for the check-in", who) + checkinWhy(r)
	case provider.CheckinInactive:
		return who + ": " + tr("no check-in event now") + checkinWhy(r)
	case provider.CheckinCaptcha:
		// a plugin's message says where to answer it, in place of
		// magpie's "in its own app" (plugins#2220); a relay's follows it
		if pluginSaysWhere(r) {
			return trf("%s asks for a captcha", who) + checkinWhy(r)
		}
		return trf("%s asks for a captcha: check in in its own app", who) + checkinWhy(r)
	case provider.CheckinOwnApp:
		return who + ": " + ownAppWords(r)
	case provider.CheckinActionRequired:
		// to finish on the vendor's page, in the plugin's words (#9960)
		return trf("%s needs your action", who) + checkinWhy(r)
	}
	msg := r.Msg
	if msg == "" {
		msg = tr("no answer")
	}
	return trf("%s couldn't check in: %s", who, msg)
}

// checkinWhy is why an inactive or ineligible check-in had nothing to
// claim, in the vendor's or plugin's own words, set after its label: a
// bare "no check-in event now" left the user guessing (plugins#304). A
// captcha's says where to answer it (plugins#2220), an action_required's
// what the user is to do on the vendor's page (#9960).
func checkinWhy(r provider.WorkBuddyCheckin) string {
	switch r.Outcome {
	case provider.CheckinInactive, provider.CheckinIneligible, provider.CheckinCaptcha, provider.CheckinActionRequired:
		if m := strings.TrimSpace(r.Msg); m != "" {
			return " · " + m
		}
	}
	return ""
}

// againWords is a provisional answer (WorkBuddyCheckin.Again) in words:
// it may be the vendor's day before, so magpie asks again later (#3326).
func againWords(r provider.WorkBuddyCheckin) string {
	switch r.Outcome {
	case provider.CheckinDone:
		return tr("says already checked in · its day may not have turned, magpie asks again later")
	case provider.CheckinIneligible:
		return tr("not eligible now · magpie asks again later")
	}
	return tr("no check-in event now · magpie asks again later")
}

// ownAppName is the vendor whose own app alone gets r's check-in credits.
func ownAppName(r provider.WorkBuddyCheckin) string {
	switch {
	case r.By == "trae":
		return "Trae CN"
	case r.Vendor != "":
		return r.Vendor
	case r.By == "":
		return "WorkBuddy"
	}
	return tr("the vendor")
}

// ownAppWords says a check-in the vendor pays only to its own app is to
// be done in that app. Trae CN's (9074, #808) says what is known: Trae CN
// refused it; that only its app is paid isn't so (#1920).
func ownAppWords(r provider.WorkBuddyCheckin) string {
	if r.By == "trae" {
		return tr(provider.TraeRefusedWords)
	}
	name := ownAppName(r)
	return trf("%[1]s only gives check-in credits to its own app; check in in the %[1]s app", name)
}

// pluginSaysWhere is a captcha whose plugin said where to answer it:
// raccoon's daily claim names its client, its web page and the day's
// deadline (plugins#2220). A relay's words are the site's refusal.
func pluginSaysWhere(r provider.WorkBuddyCheckin) bool {
	return r.Outcome == provider.CheckinCaptcha && strings.HasPrefix(r.By, "plugin:") && strings.TrimSpace(r.Msg) != ""
}

// whyHint points an inactive or ineligible check-in's line to c when its
// answer says why: c asks again and says the reason.
func whyHint(r provider.WorkBuddyCheckin) string {
	if checkinWhy(r) == "" {
		return ""
	}
	return " · " + tr("c says why")
}

// checkinCell is a WorkBuddy (China) or Trae CN account's check-in on its
// line: today's
// done, with the credits, or not yet; empty for an account without one.
// signInEndCell is a Claude account's "sign-in ends in N days", or "sign-in
// ran out", as its card in the app says it: within a week of the end
// (SignInEnds); "" otherwise, and on a card that tells an error already.
func signInEndCell(q provider.SubscriptionQuota, now time.Time) string {
	if q.SignInEnds == nil || q.Error != "" {
		return ""
	}
	switch n := provider.SignInEndDays(*q.SignInEnds, now); n {
	case 0:
		return sBad.Render(tr("sign-in ran out"))
	case 1:
		return sBad.Render(tr("sign-in ends in 1 day"))
	default:
		return sBad.Render(trf("sign-in ends in %d days", n))
	}
}

func checkinCell(q provider.SubscriptionQuota, now time.Time) string {
	if !q.Checkins {
		return ""
	}
	r := q.Checkin
	if r == nil || r.Day != provider.CheckinDay(now) {
		return sMuted.Render(tr("签到 not yet today · c"))
	}
	if r.Again && r.Outcome == provider.CheckinDone {
		// "already in" that may be the vendor's day before (#3326)
		return sMuted.Render(tr("签到 said already · asked again later · c"))
	}
	switch r.Outcome {
	case provider.CheckinClaimed, provider.CheckinDone:
		s := sOK.Render("签到 ✓")
		if r.Credit > 0 {
			s += sText.Render(fmt.Sprintf(" +%g", r.Credit))
		}
		if r.Streak > 0 {
			s += sFaint.Render(" · " + trf("%d-day streak", r.Streak))
		}
		return s
	// the reason is long (plugins#304): the line points to c, whose
	// answer says it (checkinWords)
	case provider.CheckinIneligible:
		return sMuted.Render(tr("签到 not eligible") + whyHint(*r))
	case provider.CheckinInactive:
		return sMuted.Render(tr("签到 no event now") + whyHint(*r))
	case provider.CheckinCaptcha:
		if pluginSaysWhere(*r) {
			// where, in the plugin's words, is long: c says it
			return sMuted.Render(tr("签到 needs a captcha") + whyHint(*r))
		}
		return sMuted.Render(tr("签到 needs a captcha · check in in its app"))
	case provider.CheckinActionRequired:
		// what to do is long: c says it, and asks again once done
		return sMuted.Render(tr("签到 needs your action") + whyHint(*r))
	case provider.CheckinOwnApp:
		if r.By == "trae" {
			return sMuted.Render(tr("签到 refused by Trae CN (9074) · check in in its app"))
		}
		return sMuted.Render(trf("签到 only in %s's own app · check in there", ownAppName(*r)))
	}
	return sBad.Render(tr("签到 failed")) + sMuted.Render(" · "+tr("c tries again"))
}

func (m model) updateUsage(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	i := slices.Index(periods, m.period)
	switch msg.String() {
	case "u":
		// the choice is Settings' QuotaLeft, which the app and the menu bar
		// read too: u turns it for them as well (#122)
		m.qleft = !m.qleft
		s := settings.Load()
		s.QuotaLeft = m.qleft
		if err := settings.Save(s); err != nil {
			m.flash, m.flashOK = err.Error(), false
		}
		return m, nil
	case "c":
		// WorkBuddy's daily check-in, as the app's "Check in now"
		m.flash, m.flashOK = tr("checking in…"), true
		return m, checkinCmd
	case "a":
		// the buttons a plugin's cards name, as on the app's cards
		if !hasCardActions(m.quotas) {
			m.flash, m.flashOK = tr("no card names an action · a plugin's card can"), true
			return m, nil
		}
		m.openCardActions()
		return m, nil
	case "l", "right":
		m.period = periods[(i+1)%len(periods)]
	case "h", "left":
		m.period = periods[(i+len(periods)-1)%len(periods)]
	case "t":
		m.period = usage.Today
	case "w":
		m.period = usage.Week
	case "m":
		m.period = usage.Month
	case "A":
		m.period = usage.All
	default:
		return m, nil
	}
	m.reloadUsage()
	return m, nil
}

// reloadUsage reads the period's calls again.
func (m *model) reloadUsage() {
	m.sum, m.direct = usage.Summaries(m.period)
	m.unread = usage.LogUnread()
}

func fmtTokens(n int) string {
	switch {
	case n >= 1_000_000_000:
		return fmt.Sprintf("%.2fB", float64(n)/1e9)
	case n >= 10_000_000:
		return fmt.Sprintf("%.0fM", float64(n)/1e6)
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 100_000:
		return fmt.Sprintf("%.0fK", float64(n)/1e3)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", float64(n)/1e3)
	}
	return fmt.Sprint(n)
}

// costCurrency is Settings' currency choice and the CNY-per-USD rate to
// show costs at when one is in yuan (internal/fx), with, for the choice
// "provider", the providers that sell in yuan, refreshed at most once a
// second so a page redrawn on every keypress doesn't reread the settings
// file or touch the rate's own cache for each row fmtCost renders.
var (
	costMu      sync.Mutex
	costAt      time.Time
	costSet     settings.Settings
	costRateVal float64
	costYuan    map[string]bool
)

func costCurrency() (settings.Settings, float64, map[string]bool) {
	costMu.Lock()
	defer costMu.Unlock()
	if time.Since(costAt) < time.Second {
		return costSet, costRateVal, costYuan
	}
	costSet = settings.Load()
	costRateVal, costYuan = 0, nil
	if costSet.Currency == settings.CurrencyByProvider {
		costYuan = provider.YuanPricedSet()
	}
	if costSet.Currency != "usd" && costSet.Currency != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		costRateVal = fx.Get(ctx).CNYPerUSD
		cancel()
	}
	costAt = time.Now()
	return costSet, costRateVal, costYuan
}

// fmtCost is a sum of several providers' costs, in the currency Settings
// shows a total in.
func fmtCost(t usage.Totals) string { return fmtCostOf(t, "") }

// fmtCostOf is one provider's cost, in the currency Settings shows it in
// (its own, with the choice "provider"); "" is a sum of several.
func fmtCostOf(t usage.Totals, providerID string) string {
	if t.Cost == 0 && t.Unpriced > 0 {
		return tr("no price")
	}
	st, rate, yuan := costCurrency()
	cncy := st.TotalCostIn()
	if providerID != "" && providerID != usage.UnknownProvider {
		cncy = st.CostIn(yuan[providerID])
	}
	s := usage.FormatCost(t.Cost, cncy, rate)
	if t.Unpriced > 0 {
		s += "+"
	}
	return "≈" + s
}

// credits is " · " and what the credited calls cost in their plans'
// credits, as the replies said (#2512); "" when none said.
func credits(t usage.Totals) string {
	if c := usage.FormatCredits(t); c != "" {
		return " · " + c
	}
	return ""
}

// speedText is how fast a sum's replies wrote, as the app's Usage page
// says it (ledGroupSpeed): "125 tok/s · 1 timed reply", a floor of those
// read from session files "≥100 tok/s · 30 replies", both with the larger
// count first (usage.Totals.SpeedParts); "" when it tells no speed.
func speedText(t usage.Totals) string {
	var says []string
	for _, p := range t.SpeedParts() {
		s := trf("%s tok/s", p.Rounded())
		if p.Floor {
			s = "≥" + s
		}
		k := usage.Grouped(int64(p.N))
		switch {
		case p.N == 0:
		case p.Floor && p.N == 1:
			s += " · " + trf("%s reply", k)
		case p.Floor:
			s += " · " + trf("%s replies", k)
		case p.N == 1:
			s += " · " + trf("%s timed reply", k)
		default:
			s += " · " + trf("%s timed replies", k)
		}
		says = append(says, s)
	}
	if len(says) == 2 {
		return trf("%s; %s", says[0], says[1])
	}
	return strings.Join(says, "")
}

// fitSpeed is line with a speed after it, cut to what is left of width
// so it never wraps (the cut words are the last: the other speed, then the
// count); line alone when there is no speed or no room for one.
func fitSpeed(line, speed string, width int) string {
	if speed == "" {
		return line
	}
	left := width - lipgloss.Width(line) - 2
	if width <= 0 {
		left = lipgloss.Width(speed)
	}
	if left < 8 {
		return strings.TrimRight(line, " ") // and the gap padded for it
	}
	return line + "  " + sFaint.Render(trunc(speed, left))
}

var bars = []rune(" ▁▂▃▄▅▆▇█")

func (m model) viewUsage() string {
	s := m.sum
	var b strings.Builder
	b.WriteString(m.header())
	b.WriteString("\n\n")
	var tabs []string
	for _, p := range periods {
		if p == s.Period {
			tabs = append(tabs, sPill.Render(tr(periodNames[p])))
		} else {
			tabs = append(tabs, sMuted.Render(" "+tr(periodNames[p])+" "))
		}
	}
	b.WriteString(pad + "  " + strings.Join(tabs, " ") + "\n\n")
	ql := quotaLines(m.quotas, m.qasked, m.qleft, m.w-len(pad)-2, time.Now())
	for _, l := range ql {
		b.WriteString(pad + "  " + l + "\n")
	}
	if len(ql) > 0 {
		b.WriteString("\n")
	}
	d := m.direct
	if m.unread != nil {
		// calls may be missing, not none made (#11204)
		b.WriteString(pad + "  " + sBad.Render("! "+trf("couldn't read %s, so calls may be missing here", m.unread.Where())) + "\n\n")
	}
	if s.Calls == 0 && d.Calls == 0 && m.unread != nil {
		return strings.TrimRight(b.String(), "\n")
	}
	if s.Calls == 0 && d.Calls == 0 {
		b.WriteString(pad + "  " + sMuted.Render(tr("no calls in this time · route an agent through magpie and its usage shows up here")))
		return b.String()
	}
	names := map[string]string{}
	for _, a := range agent.All() {
		names[a.ID] = a.Name
	}
	room := max(2, (m.h-16-len(ql))/2)
	if s.Calls > 0 && d.Calls > 0 {
		room = max(2, room/2)
	}
	if s.Calls > 0 {
		m.usageBlock(&b, s, room, names)
	} else if m.unread == nil {
		b.WriteString(pad + "  " + sMuted.Render(tr("no calls through magpie in this time")) + "\n\n")
	}
	// the calls the agents made on their own, as the app's Requests tab
	// counts them beside the gateway's (Kumo31 on Discord)
	if d.Calls > 0 {
		b.WriteString(pad + "  " + sFaint.Render(tr("not through magpie · the agents' own requests, read from their session files")) + "\n")
		m.usageBlock(&b, d, room, names)
	}
	return strings.TrimRight(b.String(), "\n")
}

// usageBlock is one summary's totals, timeline and agents' and models'
// tables, the gateway's or the agents' own calls.
func (m model) usageBlock(b *strings.Builder, s usage.Summary, room int, names map[string]string) {
	line := sName.Render(trf("%s tokens", fmtTokens(s.Tokens()))) + sMuted.Render(" · "+trf("%d call%s", s.Calls, plural(s.Calls))+" · ") + sOK.Render(fmtCost(s.Totals))
	if s.Unpriced > 0 { // calls with no known price, not in the cost (#1856)
		line += sMuted.Render(" " + trf("(%d call%s unpriced)", s.Unpriced, plural(s.Unpriced)))
	}
	line += sMuted.Render(credits(s.Totals))
	if s.Errors > 0 {
		line += sMuted.Render(" · ") + sBad.Render(trf("%d error%s", s.Errors, plural(s.Errors)))
	}
	if s.Retried > 0 { // answered after a try that failed first, not an error
		line += sMuted.Render(" · " + trf("%d answered on a retry", s.Retried))
	}
	b.WriteString(pad + "  " + line + "\n")
	tokens := pad + "  " + sMuted.Render(trf("in %s  out %s  cache read %s  cache write %s  reasoning %s", fmtTokens(s.Input), fmtTokens(s.Output), fmtTokens(s.CacheRead), fmtTokens(s.CacheWrite), fmtTokens(s.Reasoning)))
	// how fast the replies wrote, as the app's Usage page says it (an X
	// user asked for it here)
	b.WriteString(fitSpeed(tokens, speedText(s.Totals), m.w) + "\n\n")

	// the timeline, one bar a bucket
	top := 0
	for _, p := range s.Series {
		top = max(top, p.Tokens())
	}
	if top > 0 && len(s.Series) > 0 {
		var sb strings.Builder
		for _, p := range s.Series {
			i := 0
			if p.Tokens() > 0 {
				i = max(1, p.Tokens()*(len(bars)-1)/top)
			}
			sb.WriteRune(bars[i])
		}
		first, last := s.Series[0].Label, s.Series[len(s.Series)-1].Label
		b.WriteString(pad + "  " + sCursor.Render(sb.String()) + "  " + sFaint.Render(first+" – "+last) + "\n\n")
	}

	table := func(head string, gs []usage.Group, name func(usage.Group) string) {
		b.WriteString(pad + "  " + sFaint.Render(head) + "\n")
		w, cw := 0, 0
		for i, g := range gs {
			w = max(w, lipgloss.Width(name(g)))
			if i < room { // the cost column, so the speeds after it line up
				cw = max(cw, lipgloss.Width(fmtCostOf(g.Totals, g.Provider)+credits(g.Totals)))
			}
		}
		for i, g := range gs {
			if i == room {
				b.WriteString(pad + "  " + sFaint.Render(trf("and %d more · magpie usage", len(gs)-room)) + "\n")
				break
			}
			share := fmt.Sprintf("%3.0f%%", 100*float64(g.Tokens())/float64(max(1, s.Tokens())))
			cost, cr := fmtCostOf(g.Totals, g.Provider), credits(g.Totals)
			row := pad + "  " + sText.Render(padRight(name(g), w)) + "  " + sMuted.Render(share) + "  " + sText.Render(padRight(fmtTokens(g.Tokens()), 7)) + "  " + sFaint.Render(padRight(trf("%d call%s", g.Calls, plural(g.Calls)), 10)) + "  " + sOK.Render(cost) + sMuted.Render(cr)
			sp := speedText(g.Totals)
			if sp != "" {
				row += strings.Repeat(" ", max(0, cw-lipgloss.Width(cost+cr)))
			}
			b.WriteString(fitSpeed(row, sp, m.w) + "\n")
		}
		b.WriteString("\n")
	}
	table(tr("agents"), s.Agents, func(g usage.Group) string {
		if n := names[g.ID]; n != "" {
			return n
		}
		return g.ID
	})
	table(tr("models"), s.Models, func(g usage.Group) string {
		if g.Provider == usage.UnknownProvider {
			return g.PickedName() // a session file's call whose provider isn't known
		}
		return g.ID
	})
}

// quotaLines is the accounts' allowances, a line each as the app's cards
// are: the subscriptions' and plans' windows as small meters — how much is
// used, or left, with the vendor's own count before it where it gives one
// — and the keys' balances, the keys of one account on one line; nil when
// there is nothing to tell.
func quotaLines(qs []provider.SubscriptionQuota, asked, left bool, width int, now time.Time) []string {
	if qs == nil {
		if !asked {
			return nil
		}
		return []string{sFaint.Render(tr("accounts")), sMuted.Render(tr("asking the vendors what is left…"))}
	}
	if len(qs) == 0 {
		return nil
	}
	qs, more := provider.FoldShared(qs)
	title := func(i int) (plain, styled string) {
		q := qs[i]
		plain, styled = q.Name, sName.Render(q.Name)
		if q.Plan != "" {
			plain += " · " + q.Plan
			styled += sMuted.Render(" · " + q.Plan)
		}
		if t := provider.PlanTerm(q.Until, q.Renew); t != "" {
			plain += " · " + t
			styled += sFaint.Render(" · " + t)
		}
		// as the app's card names it: the user's own name, the plugin's, else the account (#4416)
		if who := q.Shown(); who != "" {
			plain += " · " + who
			styled += sFaint.Render(" · " + who)
		}
		if n := more[i]; n > 0 {
			keys := " " + trf("+%d keys", n)
			if n == 1 {
				keys = " " + trf("+%d key", n)
			}
			plain += keys
			styled += sFaint.Render(keys)
		}
		return
	}
	tw := 0
	for i := range qs {
		p, _ := title(i)
		tw = max(tw, lipgloss.Width(p))
	}
	tw = min(tw, 44)
	head := tr("accounts · % is how much is used")
	if left {
		head = tr("accounts · % is how much is left")
	}
	out := []string{sFaint.Render(head)}
	for i, q := range qs {
		p, t := title(i)
		if lipgloss.Width(p) > tw {
			t = sName.Render(trunc(p, tw))
		}
		line := padRight(t, tw)
		// a WorkBuddy (China) account's check-in, after whatever else
		ci := checkinCell(q, now)
		if ci != "" {
			ci = "   " + ci
		}
		// a Claude account's sign-in that ends within a week (DIYgod on X)
		if s := signInEndCell(q, now); s != "" {
			ci = "   " + s + ci
		}
		// and the buttons a plugin's card names, a lists them
		if len(q.Actions) > 0 {
			var ls []string
			for _, a := range q.Actions {
				ls = append(ls, a.Label)
			}
			ci += "   " + sFaint.Render("▸ "+strings.Join(ls, " · "))
		}
		switch {
		case q.Balance != "" && len(q.Windows) == 0:
			c := sText.Render(q.Balance) + sMuted.Render(" "+tr("left"))
			if len(q.BalanceSplit) > 0 {
				// what it is made of: DeepSeek's granted credit apart
				c += sFaint.Render(" (" + provider.SplitWords(q.BalanceSplit) + ")")
			}
			out = append(out, line+"  "+c+ci)
			continue
		case q.Error != "":
			out = append(out, line+"  "+sMuted.Render(trunc(q.Error, max(20, width-tw-2-lipgloss.Width(ci))))+ci)
			continue
		case len(q.Windows) == 0:
			out = append(out, line+"  "+sMuted.Render(tr("no usage reported"))+ci)
			continue
		}
		// the windows follow the name, those that don't fit on lines below
		// it, then the credits a ChatGPT account holds beside them and a
		// Codex account's resets
		var cells []string
		for _, w := range provider.PooledWindows(q.Windows) {
			cells = append(cells, quotaCell(w, left, now))
		}
		// one a window already tells (a quota group's left) only once
		if q.Balance != "" && !provider.BalanceRepeated(q) {
			c := sText.Render(q.Balance) + sMuted.Render(" "+tr("left"))
			if q.Provider == "codex" && q.User != "" && !provider.CodexCredits(q.User) {
				c += sFaint.Render(" · " + tr("not spent")) // held once a window is used up
			}
			cells = append(cells, c)
		}
		if ci != "" {
			cells = append(cells, ci[3:])
		}
		if r := q.Resets; r != nil {
			c := sText.Render("↺ " + r.Words())
			if r.Until != nil {
				c += sFaint.Render(" " + trf("until %s", provider.ResetClock(*r.Until, now)))
			}
			if q.Provider == "codex" {
				if auto := provider.AutoResetWords(q.User); auto != "" {
					c += sFaint.Render(" · " + auto) // spent by itself: its week used up, before one expires, or both
				}
			}
			cells = append(cells, c)
		}
		at := tw
		for _, c := range cells {
			cw := lipgloss.Width(c)
			if at > tw && width > 0 && at+3+cw > width {
				out = append(out, line)
				line, at = strings.Repeat(" ", tw), tw
			}
			line += "   " + c
			at += 3 + cw
		}
		out = append(out, line)
	}
	return out
}

// quotaCell is one window: its name, a meter, how much is used or left,
// and when it starts again: on the clock, and how long until then.
func quotaCell(w provider.QuotaWindow, left bool, now time.Time) string {
	if w.Unlimited {
		return sMuted.Render(w.Name) + " " + sText.Render(tr("Unlimited"))
	}
	if w.NotReadSince != nil {
		// started again since the reading kept for it: what it holds is
		// unknown, so no meter and no share (plugins#1923)
		return sMuted.Render(w.Name) + " " + sFaint.Render(trf("reset %s, not read since", provider.ResetClock(*w.NotReadSince, now)))
	}
	used := int(math.Round(math.Max(0, math.Min(100, w.Used))))
	n, word := used, tr("used")
	if left {
		n, word = 100-used, tr("left")
	}
	const cells = 8
	on := (n*cells + 50) / 100
	if n > 0 {
		on = max(1, on)
	}
	fill := sCursor
	if used >= 90 {
		fill = sBad
	}
	pct := fmt.Sprintf("%d%% %s", n, word)
	if c := w.Count(left); c != "" {
		pct = c + " · " + pct
	}
	c := sMuted.Render(w.Name) + " " + fill.Render(strings.Repeat("█", on)) + sFaint.Render(strings.Repeat("░", cells-on)) + " " + sText.Render(pct)
	if w.Balance != nil {
		// a wallet tells what is left, never a share (#3950): its used 0
		// read "0% used" (#9605)
		c = sMuted.Render(w.Name) + " " + sText.Render(provider.WalletText(*w.Balance, w.Unit, w.BalanceText))
	} else if w.Text {
		// a row of text alone: no meter, no share to tell
		c = sMuted.Render(w.Name) + " " + sText.Render(w.Display)
	}
	var at time.Time
	if w.ResetsAt != nil {
		at = *w.ResetsAt
	} else if w.ResetSecs > 0 {
		at = now.Add(time.Duration(w.ResetSecs) * time.Second)
	}
	if !at.IsZero() {
		c += sFaint.Render(" ↻ " + provider.ResetClock(at, now) + " (" + until(at.Sub(now)) + ")")
	}
	return c
}

// until is how long until then, roughly: 40m, 5h, 3d.
func until(d time.Duration) string {
	mins := max(1, int(math.Round(d.Minutes())))
	h := int(math.Round(float64(mins) / 60))
	switch {
	case mins < 60:
		return trf("%dm", mins)
	case h < 48:
		return trf("%dh", h)
	}
	return trf("%dd", int(math.Round(float64(h)/24)))
}

// ---- a line to type ---------------------------------------------------------

func (m *model) openAsk(a ask) {
	m.ask = a
	m.mode = modeAsk
	m.back = modeList
}

func (m model) updateAsk(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = m.back
		return m, nil
	case "enter":
		v := strings.TrimSpace(m.ask.input.Value())
		if v == "" && !m.ask.empty {
			return m, nil
		}
		m.mode = m.back
		return m, m.ask.onEnter(v)
	}
	m.ask.problem = ""
	var cmd tea.Cmd
	m.ask.input, cmd = m.ask.input.Update(msg)
	return m, cmd
}

func (m model) viewAsk() string {
	var b strings.Builder
	b.WriteString(m.header(m.ask.crumbs...))
	b.WriteString("\n\n")
	b.WriteString(pad + sCursor.Render("❯ ") + m.ask.input.View())
	if m.ask.problem != "" {
		b.WriteString("\n\n" + pad + "  " + sBad.Render("! "+m.ask.problem))
	}
	if m.ask.hint != "" {
		b.WriteString("\n")
		for _, line := range strings.Split(m.ask.hint, "\n") {
			b.WriteString("\n" + pad + "  " + sMuted.Render(line))
		}
	}
	return b.String()
}
