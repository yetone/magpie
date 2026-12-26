// Package tui is magpie in the terminal: one row per agent, arrow keys to pick
// a field, enter to change it; and pages for providers and usage beside it
// (pages.go), routing groups (routing.go), sessions (sessions.go) and the
// library (library.go), 1–6 to go between them. In gateway mode
// (gatewaymode.Decide) the Agents page is left out.
package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/gatewaymode"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/profile"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/termsafe"
	"github.com/yetone/magpie/internal/uilang"
	"github.com/yetone/magpie/internal/usage"
)

// ---- styling ---------------------------------------------------------------

var (
	cAccent = lipgloss.AdaptiveColor{Light: "#4F46E5", Dark: "#A5B4FC"}
	cText   = lipgloss.AdaptiveColor{Light: "#1F2328", Dark: "#E6E6E6"}
	cMuted  = lipgloss.AdaptiveColor{Light: "#8B8F98", Dark: "#7C8290"}
	cFaint  = lipgloss.AdaptiveColor{Light: "#C4C7CE", Dark: "#4A4F5A"}
	cOK     = lipgloss.AdaptiveColor{Light: "#0F9D58", Dark: "#7EE2A8"}
	cBad    = lipgloss.AdaptiveColor{Light: "#D93025", Dark: "#FF8A80"}
	cPill   = lipgloss.AdaptiveColor{Light: "#EEF0FF", Dark: "#2C2E4A"}

	sTitle  = lipgloss.NewStyle().Bold(true).Foreground(cAccent)
	sCrumb  = lipgloss.NewStyle().Foreground(cMuted)
	sText   = lipgloss.NewStyle().Foreground(cText)
	sMuted  = lipgloss.NewStyle().Foreground(cMuted)
	sFaint  = lipgloss.NewStyle().Foreground(cFaint)
	sName   = lipgloss.NewStyle().Bold(true).Foreground(cText)
	sNameOn = lipgloss.NewStyle().Bold(true).Foreground(cAccent)
	sPill   = lipgloss.NewStyle().Foreground(cAccent).Background(cPill).Padding(0, 1)
	sValue  = lipgloss.NewStyle().Foreground(cText).Padding(0, 1)
	sOK     = lipgloss.NewStyle().Foreground(cOK)
	sBad    = lipgloss.NewStyle().Foreground(cBad)
	sKey    = lipgloss.NewStyle().Foreground(cText)
	sCursor = lipgloss.NewStyle().Foreground(cAccent).Bold(true)
)

const pad = "  "

// ---- model -----------------------------------------------------------------

type mode int

const (
	modeList mode = iota
	modePick
	modeProfiles
	modeName
	modeAsk
	modeGroup
)

type picker struct {
	crumbs []string
	input  textinput.Model
	items  []agent.Option
	// relist, on a picker of models, lists them again when an account's
	// list or the models.dev catalog arrives while it is open
	relist func() []agent.Option
	match  []int
	cursor int
	custom bool
	onPick func(string) tea.Cmd
	onDel  func(string) tea.Cmd
	// toggle, when set, is what enter does instead of onPick: it changes
	// the item and the list stays open, with its items anew.
	toggle func(string) (items []agent.Option, done string, ok bool)
	// read, on a list to read: enter only goes back, and isn't offered
	read bool
	// refetch, on a provider's models, asks its vendor for the list again
	// (ctrl+r): a free model list changes often (#2113)
	refetch func() tea.Cmd
	empty   string
}

type model struct {
	agents  []*agent.Agent
	hidden  int // agents from here on are hidden in the app: listed last, dimmed
	values  []map[string]string
	row     int
	col     int
	mode    mode
	pk      picker
	name    textinput.Model
	rename  string // the profile the name line renames, "" when it saves one
	flash   string
	flashOK bool
	w, h    int
	syncing bool

	// failover: what an agent going through magpie for account failover
	// alone, not connected, says of it (agent.FailoverSaid, #1385), or one
	// on magpie through another app's gateway (agent.ThroughSaid), or an
	// app whose menu's agent isn't on magpie (agent.MenuNotOnSaid)
	failover []string

	page      page
	gateway   bool // gateway mode: no Agents page
	back      mode // where esc goes from a picker or a line to type
	ask       ask
	confirm   string // what a second d removes
	provs     []provider.Provider
	provsErr  error // providers.json can't be read: said, not "none yet"
	prow      int
	bal       map[string]string
	asked     bool // balances were asked for
	groups    []provider.Group
	provOff   map[string]bool // providers switched off, read with the groups
	grow      int
	shown     int    // groups from here on were removed: listed last, to bring back
	gid       string // the group open
	gsel      int    // its member or rule picked: the members, then the rules
	period    usage.Period
	sum       usage.Summary
	direct    usage.Summary                // the agents' own calls, read from their session files
	unread    *usage.LogFault              // why the usage log couldn't be read for the two, nil when it could
	quotas    []provider.SubscriptionQuota // nil while the vendors are asked
	qasked    bool                         // quotas were asked for
	qaskedAt  time.Time                    // when they were last asked for (an asked read)
	qgen      int                          // the quotas load the page waits for
	qtries    int                          // that load's asks again while a read was under way
	qsentAt   time.Time                    // when the last load went out, asked or not
	qleft     bool                         // windows read as what is left, not what is used
	sstats    sessions.Stats               // the sessions' usage in the range picked
	srange    int                          // in sessRanges
	smodel    string                       // the model the sessions are narrowed to, "" for all
	sfolder   string                       // the folder, "" for all
	scost     bool                         // the chart shows cost, not tokens
	slist     []sessions.Session           // the latest sessions, the most recently active first
	ssel      int                          // the session picked among those shown
	sstat     bool                         // the page shows the range's stats, not its sessions
	lib       []libRow
	lrow      int
	libView   *library.View
	libAgents []library.AgentView
	libErr    string
	// what the check found in the rows, as last read, and which reading
	// of it is the one waited for
	libFound map[string]map[string]library.ScanSummary
	libAsk   int
}

type flashMsg struct {
	text string
	ok   bool
}

type syncedMsg struct{ err error }

// Run starts magpie in the terminal. ready is called once the model is
// made: making it asks agents' CLIs (claude auth status, up to seconds),
// and a signal then is the caller's to handle, as bubbletea starts
// listening only as the program runs.
func Run(ready func()) error {
	lang = speak(uilang.Pick(settings.Load().Lang, uilang.System))
	m := newModel()
	if ready != nil {
		ready()
	}
	ctx, stop := context.WithCancel(context.Background())
	// a reading made here while another magpie serves is told to that
	// one, where its rests are (gateway.ToldPath)
	gateway.TellOwner()
	wait := serveGateway(ctx)
	halt := func() { stop(); wait() }
	serving.Store(&halt)
	defer serving.Store(nil)
	p := tea.NewProgram(m, tea.WithAltScreen())
	stopLooking := lookForQuotas(p)
	_, err := p.Run()
	stopLooking()
	served := gw.here.Load()
	stop()
	wait()
	if served {
		fmt.Fprintln(os.Stderr, keepGateway(connected(m.agents)))
	}
	return err
}

func newModel() model {
	// in the order the app lists them, those hidden there last
	// an app magpie has no fields in (Cindy, which takes it by a link) has
	// nothing to pick here, nor one whose CLI is gone, its folder left
	// behind (#2177): nothing would read what is picked
	var set []*agent.Agent
	for _, a := range detectedAgents() {
		if len(a.Fields) > 0 && !a.CLIMissing() {
			set = append(set, a)
		}
	}
	s := settings.Load()
	shown, hidden := settings.Arrange(s, set, func(a *agent.Agent) string { return a.ID })
	m := model{agents: append(shown, hidden...), hidden: len(shown), period: usage.Week, srange: 1, qleft: s.QuotaLeft}
	// a gateway for other computers' agents (a server, a container) has
	// no Agents page, as magpie web's hasn't; it, and a computer whose
	// agents have nothing to pick here, open on the Providers page
	// (sppp on Discord: the terminal quit on a server with no agents)
	m.gateway = gatewayOn()
	if m.gateway || len(m.agents) == 0 {
		m.page, m.asked = pageProviders, true
	}
	// no model catalog yet: Init syncs it. Set here, as Init's receiver is
	// a copy the program never sees.
	m.syncing = catalog.Source() == ""
	m.reload()
	return m
}

// detectedAgents is agent.Detected; a test's own.
var detectedAgents = agent.Detected

// Gateway is `magpie tui --gateway`'s: gateway mode, unless Settings say
// otherwise (gatewaymode.Decide).
var Gateway atomic.Bool

// gatewayOn says whether the terminal is in gateway mode, decided as
// magpie web's page is; a test's own.
var gatewayOn = func() bool {
	on, _ := gatewaymode.Decide(Gateway.Load(), gatewaymode.ContainerApp, gatewaymode.AgentsHere)
	return on
}

func (m *model) reload() {
	m.values = make([]map[string]string, len(m.agents))
	m.failover = make([]string, len(m.agents))
	for i, a := range m.agents {
		m.values[i] = a.Values()
		m.failover[i] = a.FailoverSaid()
		if m.failover[i] == "" {
			m.failover[i] = a.ThroughSaid()
		}
		// Paseo's Claude Code not on magpie (agent.MenuNotOn, BoYanZh on Discord)
		if m.failover[i] == "" {
			m.failover[i] = agent.MenuNotOnSaid(a, m.agents)
		}
	}
	switch m.page {
	case pageProviders:
		m.reloadProviders()
	case pageGroups:
		m.reloadGroups()
		if _, ok := m.group(); !ok && m.mode == modeGroup {
			m.mode = modeList
		}
		if g, ok := m.group(); ok {
			m.gsel = clamp(m.gsel, len(g.Members)+len(g.Rules))
		}
	case pageUsage:
		m.reloadUsage()
	case pageSessions:
		m.reloadSessions()
	case pageLibrary:
		m.reloadLibrary()
	}
}

// goTo shows a page, as it is now.
func (m *model) goTo(p page) tea.Cmd {
	m.page, m.mode, m.confirm = p, modeList, ""
	m.reload()
	if p == pageProviders && !m.asked {
		m.asked = true
		return balancesCmd(m.provs)
	}
	if p == pageUsage {
		// opened: an asked read, or what is kept within quotasOpenGap of
		// the last ask (going to another page and back)
		return m.loadQuotas(!m.qasked || time.Since(m.qaskedAt) >= quotasOpenGap)
	}
	if p == pageLibrary {
		return m.checkLibrary()
	}
	return nil
}

func (m model) Init() tea.Cmd {
	// a signed-in account's list exists only at its vendor: asked for at
	// start, as the app does, or Cursor offered its fallback Auto alone
	// until m on the Providers page asked for it (#1789)
	cmds := []tea.Cmd{fetchModelsCmd}
	if m.syncing {
		cmds = append(cmds, syncCmd)
	}
	// opened on the Providers page: its balances asked for, as going to
	// it does (newModel marked them asked)
	if m.page == pageProviders {
		cmds = append(cmds, balancesCmd(m.provs))
	}
	if len(cmds) == 1 {
		return cmds[0]
	}
	return tea.Batch(cmds...)
}

// modelsMsg says FetchNew is done; missing, that an account is left
// without its list.
type modelsMsg struct{ missing bool }

func fetchModelsCmd() tea.Msg {
	return modelsMsg{missing: provider.FetchNewAtStart(20 * time.Second)}
}

// modelsRetry is how long the terminal waits to ask again for a list it
// couldn't get (the network not up yet at start, a vendor slow to answer),
// while it stays open: the app asks again each time its page is read.
var modelsRetry = time.Minute

// modelsChanged shows the models as they are now: the page, and a picker
// of models open meanwhile, its filter and the model on its cursor kept.
func (m *model) modelsChanged() {
	m.reload()
	if m.mode != modePick || m.pk.relist == nil {
		return
	}
	on, _ := m.pk.choice()
	m.pk.items = m.pk.relist()
	m.pk.refilter()
	for i, j := range m.pk.match {
		if m.pk.items[j].Value == on {
			m.pk.cursor = i
			break
		}
	}
}

func syncCmd() tea.Msg {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return syncedMsg{err: catalog.Sync(ctx)}
}

// ---- update ----------------------------------------------------------------

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		return m, nil
	case flashMsg:
		m.flash, m.flashOK = msg.text, msg.ok
		// and a picker of models open shows what was done to them (a list
		// fetched again from it)
		m.modelsChanged()
		if m.page == pageLibrary {
			return m, m.checkLibrary() // a skill may have come or changed
		}
		return m, nil
	case libFoundMsg:
		m.gotLibFound(msg)
		return m, nil
	case libReportMsg:
		m.openReport(msg)
		return m, nil
	case balanceMsg:
		m.bal = msg
		if m.flash == tr("asking the vendors for balances…") {
			m.flash = ""
		}
		return m, nil
	case quotaMsg:
		return m, m.gotQuotas(msg)
	case quotaTickMsg:
		return m, m.quotasDue()
	case cardActionMsg:
		m.flash, m.flashOK = msg.text, msg.ok
		// the card shows what the action did: read again (the plugin's
		// card was, after it ran)
		if m.page == pageUsage {
			return m, m.loadQuotas(false)
		}
		return m, nil
	case checkinMsg:
		m.flash, m.flashOK = msg.text, msg.ok
		// the accounts' lines say today's check-in now, with nothing asked
		if m.quotas != nil {
			m.quotas = provider.WithCheckins(m.quotas)
		}
		return m, nil
	case sessFilterMsg:
		m.ssel = 0
		if msg.folder {
			m.sfolder = msg.value
		} else {
			m.smodel = msg.value
		}
		return m, nil
	case askMsg:
		m.openAsk(msg.a)
		return m, nil
	case pickMsg:
		m.openMemberPicker(msg)
		return m, nil
	case probedMsg:
		m.flash = ""
		m.openProbe(msg.p)
		return m, nil
	case renamedMsg:
		if m.gid == msg.from {
			m.gid = msg.to
		}
		m.flash, m.flashOK = trf("group/%s is group/%s now", msg.from, msg.to), true
		m.reload()
		return m, nil
	case editedMsg:
		if msg.err != nil {
			m.flash, m.flashOK = msg.err.Error(), false
			return m, nil
		}
		return m, saveInstructions(msg.text)
	case modelsMsg:
		m.modelsChanged()
		if msg.missing {
			return m, tea.Tick(modelsRetry, func(time.Time) tea.Msg { return fetchModelsCmd() })
		}
		return m, nil
	case syncedMsg:
		m.syncing = false
		m.modelsChanged()
		if msg.err != nil {
			m.flash, m.flashOK = trf("catalog sync failed: %s", msg.err.Error()), false
		} else {
			m.flash, m.flashOK = tr("model catalog synced from models.dev"), true
		}
		return m, nil
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		switch m.mode {
		case modeList:
			if p, ok := m.pageKey(msg.String()); ok {
				m.flash = ""
				return m, m.goTo(p)
			}
			switch m.page {
			case pageProviders, pageGroups, pageUsage, pageSessions, pageLibrary:
				if s := msg.String(); s == "q" || s == "esc" {
					return m, tea.Quit
				}
				if msg.String() == "r" {
					m.reload()
					m.flash, m.flashOK = tr("reloaded"), true
					if m.page == pageLibrary {
						return m, m.checkLibrary()
					}
					if m.page == pageUsage {
						m.quotas = nil
						// every account read again, a saved Claude
						// account's /usage run too, as the app's
						// Refresh does (#5380)
						provider.AskEveryClaudeUsage()
						return m, m.loadQuotas(true)
					}
					return m, nil
				}
			}
			switch m.page {
			case pageProviders:
				m.flash = ""
				return m.updateProviders(msg)
			case pageGroups:
				m.flash = ""
				return m.updateGroups(msg)
			case pageUsage:
				return m.updateUsage(msg)
			case pageSessions:
				m.flash = ""
				return m.updateSessions(msg)
			case pageLibrary:
				m.flash = ""
				return m.updateLibrary(msg)
			}
			return m.updateList(msg)
		case modeAsk:
			return m.updateAsk(msg)
		case modeGroup:
			m.flash = ""
			return m.updateGroup(msg)
		case modePick, modeProfiles:
			return m.updatePicker(msg)
		case modeName:
			return m.updateName(msg)
		}
	}
	return m, nil
}

// pages are the pages shown, in order: in gateway mode every one but
// Agents.
func (m model) pages() []page {
	var ps []page
	for i := range pageNames {
		if p := page(i); p != pageAgents || !m.gateway {
			ps = append(ps, p)
		}
	}
	return ps
}

// pagesKeys is the keys that go to the pages, for the hints: "1–6".
func (m model) pagesKeys() string { return fmt.Sprintf("1–%d", len(m.pages())) }

// pageKey is the page a key goes to: its number among the pages shown, or
// ] and [ for the next and the one before.
func (m model) pageKey(k string) (page, bool) {
	ps := m.pages()
	n := len(ps)
	at := max(0, slices.Index(ps, m.page))
	switch {
	case len(k) == 1 && k[0] >= '1' && int(k[0]-'1') < n:
		return ps[k[0]-'1'], true
	case k == "]":
		return ps[(at+1)%n], true
	case k == "[":
		return ps[(at+n-1)%n], true
	}
	return 0, false
}

func (m model) updateList(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.flash = ""
	// no agent to move to or change: a row's keys do nothing
	if len(m.agents) == 0 {
		switch msg.String() {
		case "j", "down", "k", "up", "l", "right", "tab", "h", "left", "shift+tab", "enter", " ":
			return m, nil
		}
	}
	switch msg.String() {
	case "q", "esc":
		return m, tea.Quit
	case "j", "down":
		m.row = (m.row + 1) % len(m.agents)
		m.col = 0
	case "k", "up":
		m.row = (m.row + len(m.agents) - 1) % len(m.agents)
		m.col = 0
	case "l", "right", "tab":
		m.col = (m.col + 1) % len(m.agents[m.row].Fields)
	case "h", "left", "shift+tab":
		n := len(m.agents[m.row].Fields)
		m.col = (m.col + n - 1) % n
	case "enter", " ":
		m.openFieldPicker()
	case "r":
		m.reload()
		m.flash, m.flashOK = tr("reloaded"), true
	case "S":
		if !m.syncing {
			m.syncing = true
			return m, syncCmd
		}
	case "s":
		m.mode, m.rename = modeName, ""
		m.name = newInput(tr("profile name"))
	case "p":
		m.openProfiles()
	}
	return m, nil
}

func (m *model) openFieldPicker() {
	a := m.agents[m.row]
	f := a.Fields[m.col]
	cur := m.values[m.row][f.Key]
	items := a.Picks(f, m.values[m.row])
	items = withCurrent(items, cur)
	set := f.Set
	// Codex's applies to moves a connected Codex, as on the Agents page
	if f.Rewire != nil {
		set = f.Rewire
	}
	label := a.Name + " · " + tr(f.Label)
	m.pk = picker{
		crumbs: []string{a.Name, tr(f.Label)},
		input:  newInput(tr("type to filter, or enter a custom value")),
		items:  items,
		relist: func() []agent.Option { return withCurrent(a.Picks(f, a.Values()), f.Get()) },
		custom: true,
		empty:  tr("no models known yet, type one"),
		onPick: func(v string) tea.Cmd {
			return func() tea.Msg {
				if err := set(v); err != nil {
					return flashMsg{text: err.Error()}
				}
				return flashMsg{text: label + " → " + v, ok: true}
			}
		},
	}
	// a field typed in (Codex's account name) has no list to wait for
	if f.Options == nil {
		m.pk.input = newInput(tr("type a value, then enter"))
		m.pk.empty = ""
	}
	m.pk.refilter()
	m.mode = modePick
	m.back = modeList
}

func (m *model) openProfiles() {
	ps, err := profile.Load()
	if err != nil {
		m.flash, m.flashOK = err.Error(), false
		return
	}
	var items []agent.Option
	detected := agent.Detected()
	for _, n := range profile.Names(ps) {
		note := profile.LongSummary(ps[n])
		if profile.InUse(ps[n], detected, nil) {
			note = strings.TrimSuffix(tr("in use")+" · "+note, " · ")
		}
		items = append(items, agent.Option{Value: n, Note: note})
	}
	m.pk = picker{
		crumbs: []string{tr("profiles")},
		input:  newInput(tr("filter profiles")),
		items:  items,
		empty:  tr("no profiles yet · press s in the list to save one"),
		onPick: func(n string) tea.Cmd {
			return func() tea.Msg {
				ps, err := profile.Load()
				if err != nil {
					return flashMsg{text: err.Error()}
				}
				a, err := profile.Apply(ps[n])
				if err != nil {
					return flashMsg{text: err.Error()}
				}
				text := trf("profile %s applied · %d change%s", n, a.Changed, plural(a.Changed))
				for _, line := range profile.Report(a) {
					text += " · " + line
				}
				return flashMsg{text: text, ok: a.Library == nil || len(library.Failed(a.Library.Problems)) == 0}
			}
		},
		onDel: func(n string) tea.Cmd {
			return func() tea.Msg {
				if err := profile.Delete(n); err != nil {
					return flashMsg{text: err.Error()}
				}
				return flashMsg{text: trf("profile %s deleted", n), ok: true}
			}
		},
	}
	m.pk.refilter()
	m.mode = modeProfiles
	m.back = modeList
}

func (m model) updatePicker(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = m.back
		m.reload()
		return m, nil
	case "down", "ctrl+n":
		if len(m.pk.match) > 0 {
			m.pk.cursor = (m.pk.cursor + 1) % len(m.pk.match)
		}
		return m, nil
	case "up", "ctrl+p":
		if len(m.pk.match) > 0 {
			m.pk.cursor = (m.pk.cursor + len(m.pk.match) - 1) % len(m.pk.match)
		}
		return m, nil
	case "ctrl+r":
		if m.pk.refetch != nil {
			m.flash, m.flashOK = tr("asking for the models again…"), true
			return m, m.pk.refetch()
		}
		return m, nil
	case "ctrl+e":
		// the profile picked, renamed on a line holding its name (#2721)
		if m.mode == modeProfiles && len(m.pk.match) > 0 {
			m.rename = m.pk.items[m.pk.match[m.pk.cursor]].Value
			m.name = newInput(tr("new name"))
			m.name.SetValue(m.rename)
			m.mode = modeName
		}
		return m, nil
	case "ctrl+d":
		if m.mode == modeProfiles && m.pk.onDel != nil && len(m.pk.match) > 0 {
			n := m.pk.items[m.pk.match[m.pk.cursor]].Value
			m.mode = modeList
			return m, m.pk.onDel(n)
		}
		return m, nil
	case "enter":
		v, ok := m.pk.choice()
		if !ok {
			return m, nil
		}
		if m.pk.toggle != nil {
			items, done, ok := m.pk.toggle(v)
			m.flash, m.flashOK = done, ok
			if ok {
				cur := m.pk.cursor
				m.pk.items = items
				m.pk.refilter()
				m.pk.cursor = clamp(cur, len(m.pk.match))
			}
			return m, nil
		}
		m.mode = m.back
		return m, m.pk.onPick(v)
	}
	var cmd tea.Cmd
	m.pk.input, cmd = m.pk.input.Update(msg)
	m.pk.refilter()
	return m, cmd
}

func (m model) updateName(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode, m.rename = modeList, ""
		return m, nil
	case "enter":
		n := strings.TrimSpace(m.name.Value())
		if n == "" {
			return m, nil
		}
		m.mode = modeList
		if old := m.rename; old != "" {
			m.rename = ""
			return m, func() tea.Msg {
				if err := profile.Rename(old, n); err != nil {
					return flashMsg{text: err.Error()}
				}
				return flashMsg{text: trf("profile %s renamed to %s", old, n), ok: true}
			}
		}
		return m, func() tea.Msg {
			p, err := profile.Snapshot()
			if err != nil {
				return flashMsg{text: err.Error()}
			}
			if err := profile.Save(n, p); err != nil {
				return flashMsg{text: err.Error()}
			}
			return flashMsg{text: trf("saved profile %s", n), ok: true}
		}
	}
	var cmd tea.Cmd
	m.name, cmd = m.name.Update(msg)
	return m, cmd
}

// ---- picker logic ----------------------------------------------------------

func newInput(placeholder string) textinput.Model {
	ti := textinput.New()
	ti.Placeholder = placeholder
	ti.Prompt = ""
	ti.PlaceholderStyle = sFaint
	ti.TextStyle = sText
	ti.Cursor.Style = sCursor
	ti.CharLimit = 200
	ti.Focus()
	return ti
}

// withCurrent makes sure the current value is offered first, deduplicated.
func withCurrent(items []agent.Option, cur string) []agent.Option {
	seen := map[string]bool{}
	var out []agent.Option
	if cur != "" {
		seen[cur] = true
		note := tr("current")
		for _, it := range items {
			if it.Value == cur && it.Note != "" {
				note = it.Note + " · " + tr("current")
			}
		}
		out = append(out, agent.Option{Value: cur, Note: note})
	}
	for _, it := range items {
		if seen[it.Value] {
			continue
		}
		seen[it.Value] = true
		out = append(out, it)
	}
	return out
}

type scored struct {
	idx, score int
}

func (p *picker) refilter() {
	q := strings.ToLower(strings.TrimSpace(p.input.Value()))
	p.match = p.match[:0]
	if q == "" {
		for i := range p.items {
			p.match = append(p.match, i)
		}
		p.cursor = clamp(p.cursor, len(p.match))
		return
	}
	var hits []scored
	for i, it := range p.items {
		if s, ok := score(strings.ToLower(it.Value), strings.ToLower(it.Note), q); ok {
			hits = append(hits, scored{i, s})
		}
	}
	sort.SliceStable(hits, func(a, b int) bool { return hits[a].score < hits[b].score })
	for _, h := range hits {
		p.match = append(p.match, h.idx)
	}
	p.cursor = 0
}

// score ranks prefix < substring < subsequence < note match; lower is better.
// A query of several words matches when each word does, in the value or
// the note: "mistral glm" finds magpie/mistral/zai-glm-5-3, whose id has
// no space for the whole query to match (#9274).
func score(value, note, q string) (int, bool) {
	if s, ok := scoreWord(value, note, q); ok {
		return s, true
	}
	words := strings.Fields(q)
	if len(words) < 2 {
		return 0, false
	}
	total := 0
	for _, w := range words {
		s, ok := scoreWord(value, note, w)
		if !ok {
			return 0, false
		}
		total += s
	}
	// below every whole-query match of the same kind
	return 3000 + total, true
}

// scoreWord is score for a query taken whole.
func scoreWord(value, note, q string) (int, bool) {
	if strings.HasPrefix(value, q) {
		return 0, true
	}
	if i := strings.Index(value, q); i >= 0 {
		return 1 + i, true
	}
	if subseq(value, q) {
		return 1000, true
	}
	if strings.Contains(note, q) {
		return 2000, true
	}
	return 0, false
}

func subseq(s, q string) bool {
	j := 0
	for i := 0; i < len(s) && j < len(q); i++ {
		if s[i] == q[j] {
			j++
		}
	}
	return j == len(q)
}

func (p *picker) choice() (string, bool) {
	if len(p.match) > 0 {
		return p.items[p.match[p.cursor]].Value, true
	}
	if v := strings.TrimSpace(p.input.Value()); p.custom && v != "" {
		return v, true
	}
	return "", false
}

func clamp(i, n int) int {
	if n == 0 {
		return 0
	}
	if i >= n {
		return n - 1
	}
	if i < 0 {
		return 0
	}
	return i
}

// plural is an English plural's "s"; a language without one (Chinese)
// gets none.
func plural(n int) string {
	if n == 1 || lang != "en" {
		return ""
	}
	return "s"
}

// ---- view ------------------------------------------------------------------

func (m model) View() string {
	var body string
	var footer string
	switch m.mode {
	case modeList:
		switch m.page {
		case pageProviders:
			body = m.viewProviders()
			footer = hints("↑↓", "provider", "↵", "models", "e", "key", "w", "address", "g", "quota groups", "a", "add", "f", "family", "u", "agents' lists", "l", "rests", "o", "on/off", "m", "fetch models", "t", "test", "b", "balances", "d", "remove", m.pagesKeys(), "pages")
		case pageGroups:
			body = m.viewGroups()
			footer = hints("↑↓", "group", "↵", "open", "n", "new", "o", "routing", "d", "remove", "u", "bring back", m.pagesKeys(), "pages", "q", "quit")
		case pageLibrary:
			body = m.viewLibrary()
			footer = hints("↑↓", "item", "↵", "agents", "a", "add", "e", "edit", "u", "update skill", "c", "check", "i", "bring in", "d", "remove", "s", "sync", "r", "reload", m.pagesKeys(), "pages", "q", "quit")
		case pageSessions:
			body = m.viewSessions()
			if m.sstat {
				footer = hints("←→", "range", "M", "model", "f", "folder", "x", "clear", "c", "tokens / cost", "s", "sessions", "r", "reload", m.pagesKeys(), "pages", "q", "quit")
			} else {
				footer = hints("↑↓", "session", "↵", "resume", "←→", "range", "M", "model", "f", "folder", "x", "clear", "s", "stats", "r", "reload", m.pagesKeys(), "pages", "q", "quit")
			}
		case pageUsage:
			body = m.viewUsage()
			if hasCardActions(m.quotas) {
				footer = hints("←→", "period", "t w m A", "today · 7 days · 30 days · all", "u", "used / left", "c", "daily check-in", "a", "card actions", "r", "reload", m.pagesKeys(), "pages", "q", "quit")
			} else {
				footer = hints("←→", "period", "t w m A", "today · 7 days · 30 days · all", "u", "used / left", "c", "daily check-in", "r", "reload", m.pagesKeys(), "pages", "q", "quit")
			}
		default:
			body = m.viewList()
			if len(m.agents) == 0 {
				footer = hints(m.pagesKeys(), "pages", "q", "quit")
				break
			}
			footer = hints("↑↓", "agent", "←→", "field", "↵", "change", "s", "save profile", "p", "profiles", m.pagesKeys(), "pages", "q", "quit")
		}
	case modePick, modeProfiles:
		body = m.viewPicker()
		switch {
		case m.mode == modeProfiles:
			footer = hints("↑↓", "move", "↵", "apply", "ctrl+e", "rename", "ctrl+d", "delete", "esc", "back")
		case m.pk.refetch != nil:
			footer = hints("↑↓", "move", "↵", "on / off", "ctrl+r", "fetch models again", "esc", "back")
		case m.pk.toggle != nil:
			footer = hints("↑↓", "move", "↵", "on / off", "esc", "back")
		case m.pk.read:
			footer = hints("↑↓", "move", "esc", "back")
		default:
			footer = hints("↑↓", "move", "↵", "select", "esc", "back")
		}
	case modeAsk:
		body = m.viewAsk()
		footer = hints("↵", "save", "esc", "cancel")
	case modeGroup:
		body = m.viewGroup()
		// two lines: there is more to do to a group than one holds
		footer = hints("↑↓", "model / rule", "J K", "move", "a", "add model", "n", "new rule", "↵", "edit rule", "d", "take out", "esc", "back") + "\n" +
			pad + hints("E", "effort", "F", "fast", "c", "classifier", "o", "routing", "s", "stays", "x", "context", "l", "levels", "f", "family", "N", "note", "R", "rename")
	case modeName:
		body = m.viewName()
		footer = hints("↵", "save", "esc", "cancel")
		if m.rename != "" {
			footer = hints("↵", "rename", "esc", "cancel")
		}
	}

	status := ""
	switch {
	case m.flash != "" && m.flashOK:
		status = sOK.Render("✓ ") + sText.Render(m.flash)
	case m.flash != "":
		status = sBad.Render("✗ ") + sText.Render(m.flash)
	case m.syncing:
		status = sMuted.Render("… " + tr("syncing model catalog"))
	default:
		status = gatewayStatus()
	}

	lines := strings.Count(body, "\n") + 1
	fill := m.h - lines - 3 - strings.Count(footer, "\n")
	if fill < 1 {
		fill = 1
	}
	// a vendor's or relay's words drawn into it (a check-in message, an
	// error) never drive the terminal: only the styles' own sequences stay
	return termsafe.Frame(body + strings.Repeat("\n", fill) + pad + status + "\n" + pad + footer + "\n")
}

func (m model) header(crumbs ...string) string {
	s := pad + sTitle.Render("◉ magpie")
	if len(crumbs) == 0 {
		// the pages, this one marked
		s += "  "
		for i, p := range m.pages() {
			label := fmt.Sprintf("%d %s", i+1, tr(pageNames[p]))
			if p == m.page {
				s += sPill.Render(label) + " "
			} else {
				s += sMuted.Render(" "+label+" ") + " "
			}
		}
		return strings.TrimRight(s, " ")
	}
	for _, c := range crumbs {
		s += sCrumb.Render(" › ") + sText.Render(c)
	}
	return s
}

func (m model) viewList() string {
	nameW := 0
	for _, a := range m.agents {
		nameW = max(nameW, lipgloss.Width(a.Name))
	}
	var b strings.Builder
	b.WriteString(m.header())
	b.WriteString("\n\n")
	if len(m.agents) == 0 {
		b.WriteString(pad + "  " + sMuted.Render(tr("no agents on this computer · agents on other computers connect through Remote magpie or magpie agent config")))
		return b.String()
	}
	// the rows around the one picked, as many as fit — a machine with more
	// agents than the terminal has rows would otherwise scroll the highlight
	// off and freeze the page, as the library page did (#2220)
	visible := max(3, m.h-7)
	start := 0
	if m.row >= visible {
		start = m.row - visible + 1
	}
	end := min(len(m.agents), start+visible)
	for i := start; i < end; i++ {
		a := m.agents[i]
		sel := i == m.row
		marker := "  "
		name := sName.Render(padRight(a.Name, nameW))
		if i >= m.hidden {
			name = sFaint.Render(padRight(a.Name, nameW))
		}
		if sel {
			marker = sCursor.Render("▸ ")
			name = sNameOn.Render(padRight(a.Name, nameW))
		}
		line := pad + marker + name + "  "
		for j, f := range a.Fields {
			v := m.values[i][f.Key]
			if v == "" && f.Quiet && !(sel && j == m.col) {
				continue
			}
			var cell string
			switch {
			case sel && j == m.col:
				cell = sPill.Render(dash(v))
			case v == "":
				cell = sFaint.Render(" — ")
			default:
				cell = sValue.Render(v)
			}
			if j > 0 || f.Label != "model" {
				line += sMuted.Render(" " + tr(f.Label))
			}
			line += cell + " "
		}
		if i < len(m.failover) && m.failover[i] != "" {
			line += sMuted.Render(" · " + m.failover[i])
		}
		if sel {
			p := tilde(a.Path)
			if room := m.w - lipgloss.Width(line) - lipgloss.Width(p) - 2; room > 0 {
				line += strings.Repeat(" ", room) + sFaint.Render(p)
			}
		}
		b.WriteString(line)
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func (m model) viewPicker() string {
	p := m.pk
	var b strings.Builder
	b.WriteString(m.header(p.crumbs...))
	b.WriteString("\n\n")
	b.WriteString(pad + sCursor.Render("❯ ") + p.input.View())
	b.WriteString("\n\n")

	if len(p.match) == 0 {
		if v, ok := p.choice(); ok {
			b.WriteString(pad + "  " + sMuted.Render(trf("↵ use %s as a custom value", sText.Render(v))))
		} else if len(p.items) == 0 {
			b.WriteString(pad + "  " + sMuted.Render(p.empty))
		} else {
			b.WriteString(pad + "  " + sMuted.Render(tr("no match")))
		}
		return b.String()
	}

	valW := 0
	for _, i := range p.match {
		valW = max(valW, lipgloss.Width(p.items[i].Value))
	}
	valW = min(valW, max(24, m.w/2))

	visible := max(3, m.h-8)
	start := 0
	if p.cursor >= visible {
		start = p.cursor - visible + 1
	}
	end := min(len(p.match), start+visible)
	for k := start; k < end; k++ {
		it := p.items[p.match[k]]
		marker, val := "  ", sText.Render(padRight(it.Value, valW))
		if k == p.cursor {
			marker, val = sCursor.Render("▸ "), sNameOn.Render(padRight(it.Value, valW))
		}
		line := pad + marker + val
		if it.Note != "" {
			line += "  " + sMuted.Render(it.Note)
		}
		b.WriteString(line)
		if k < end-1 {
			b.WriteString("\n")
		}
	}
	if end < len(p.match) || start > 0 {
		b.WriteString("\n" + pad + "  " + sFaint.Render(fmt.Sprintf("%d–%d of %d", start+1, end, len(p.match))))
	}
	return b.String()
}

func (m model) viewName() string {
	var b strings.Builder
	if m.rename != "" {
		b.WriteString(m.header(tr("rename profile")) + "\n\n" + pad + sCursor.Render("❯ ") + m.name.View() + "\n\n")
		b.WriteString(pad + "  " + sMuted.Render(trf("renames %s · the settings it holds stay as they are", m.rename)))
		return b.String()
	}
	b.WriteString(m.header(tr("save profile")))
	b.WriteString("\n\n")
	b.WriteString(pad + sCursor.Render("❯ ") + m.name.View())
	b.WriteString("\n\n")
	b.WriteString(pad + "  " + sMuted.Render(tr("snapshots every agent's current settings")))
	b.WriteString("\n\n")
	snap, _ := profile.Snapshot()
	for _, k := range sortedKeys(snap.Fields) {
		b.WriteString(pad + "  " + sFaint.Render(padRight(k, 18)) + sText.Render(snap.Fields[k]) + "\n")
	}
	if snap.Library != nil {
		b.WriteString(pad + "  " + sFaint.Render(padRight(tr("library"), 18)) + sText.Render(strings.TrimPrefix(snap.Library.Summary(), "library: ")) + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func hints(kv ...string) string {
	var parts []string
	for i := 0; i+1 < len(kv); i += 2 {
		parts = append(parts, sKey.Render(kv[i])+" "+sMuted.Render(tr(kv[i+1])))
	}
	return strings.Join(parts, sFaint.Render("  ·  "))
}

func padRight(s string, w int) string {
	if n := w - lipgloss.Width(s); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}

func dash(v string) string {
	if v == "" {
		return "—"
	}
	return v
}

func tilde(p string) string {
	if home, err := os.UserHomeDir(); err == nil {
		if rel, err := filepath.Rel(home, p); err == nil && !strings.HasPrefix(rel, "..") {
			return "~" + string(filepath.Separator) + rel
		}
	}
	return p
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
