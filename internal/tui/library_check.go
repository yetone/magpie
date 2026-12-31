package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/skillscan"
)

// The check of plugins and skills on the terminal's Library page (#11227):
// a row with warnings says what of, as the app's tag does, and c lists
// where. Local rules, which can be wrong: no row says it is safe.

var sWarn = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#B45309", Dark: "#F2B544"})

// libCheck is what the check reads of one kind of row.
type libCheck struct {
	all func() (map[string]library.ScanSummary, error)
	one func(string) (*skillscan.Report, error)
}

// libChecks are the rows' checks, by the kind magpie library check knows
// them by. Its others (plugin, subagent, command) have no row here.
var libChecks = map[string]libCheck{
	"skill":       {library.ScanSkills, library.ScanSkill},
	"mcp":         {library.ScanServers, library.ScanServer},
	"found-skill": {library.ScanFoundSkills, library.ScanFoundSkill},
	"found-mcp":   {library.ScanFoundServers, library.ScanFoundServer},
}

// checked is the kind and the name r is checked by; "" for a row that
// isn't.
func (r libRow) checked() (kind, key string) {
	switch r.kind {
	case "skill", "mcp", "found-skill", "found-mcp":
		return r.kind, r.name
	case "same-skill": // an agent's own, so by where it is
		return "found-skill", r.path
	}
	return "", ""
}

// libFoundMsg is what the check found, by kind and name; a kind whose
// check failed isn't in it.
type libFoundMsg struct {
	ask   int
	found map[string]map[string]library.ScanSummary
}

// checkLibrary reads what the rows stand for again, off the page: the
// first time it reads every file of every skill.
func (m *model) checkLibrary() tea.Cmd {
	m.libAsk++
	ask := m.libAsk
	return func() tea.Msg {
		found := map[string]map[string]library.ScanSummary{}
		for kind, c := range libChecks {
			if !skillscan.On() {
				found[kind] = nil // nothing is read, and nothing said
			} else if got, err := c.all(); err == nil {
				found[kind] = got
			}
		}
		return libFoundMsg{ask, found}
	}
}

func (m *model) gotLibFound(msg libFoundMsg) {
	if msg.ask != m.libAsk {
		return // the page was read again since
	}
	was := m.libFound
	m.libFound = msg.found
	for kind := range libChecks {
		if _, ok := msg.found[kind]; !ok {
			m.libFound[kind] = was[kind] // not known, so as it was
		}
	}
}

// warning is the tag of a row the check warns of, "" for the others.
func (m model) warning(r libRow) string {
	kind, key := r.checked()
	x := m.libFound[kind][key]
	if x.Warns == 0 || len(x.Kinds) == 0 {
		return ""
	}
	return checkWord(x.Kinds[0])
}

// checkWord is a kind of finding, in the app's words
// (plugins/library/skillcheck.js).
func checkWord(kind string) string {
	switch kind {
	case skillscan.Promo:
		return tr("ads or promotion")
	case skillscan.Telemetry:
		return tr("sends data out")
	case skillscan.Download:
		return tr("downloads and runs code")
	case skillscan.Credentials:
		return tr("reads credentials")
	case skillscan.Startup:
		return tr("runs again on its own")
	case skillscan.Overrides:
		return tr("drops rules or hides things")
	case skillscan.Guard:
		return tr("skips approval or edits agent settings")
	case skillscan.Mining:
		return tr("mines cryptocurrency")
	case skillscan.Packages:
		return tr("packages from another source")
	case skillscan.Hidden:
		return tr("hidden text")
	case skillscan.Network:
		return tr("uses the network")
	case skillscan.Program:
		return tr("program file")
	case skillscan.Secret:
		return tr("reads a secret")
	case skillscan.Unread:
		return tr("not fully checked")
	case "plain":
		return tr("not encrypted")
	case "unpinned":
		return tr("version not pinned")
	}
	return kind
}

// givenSecret is a place in a server's settings, where a secret is one it
// is given, not one it reads.
var givenSecret = lazyre.New(`^(.+: )?(env|headers)$`)

// libReportMsg is the check of one row, asked for with c.
type libReportMsg struct {
	name   string
	report *skillscan.Report
	err    error
}

func reportCmd(r libRow) tea.Cmd {
	kind, key := r.checked()
	c, ok := libChecks[kind]
	if !ok {
		return nil // the instructions and rtk aren't checked
	}
	return func() tea.Msg {
		rep, err := c.one(key)
		return libReportMsg{r.name, rep, err}
	}
}

// openReport lists what the check found in one row, its warnings first.
func (m *model) openReport(msg libReportMsg) {
	if m.page != pageLibrary || m.mode != modeList {
		return // the user went elsewhere meanwhile
	}
	if msg.err != nil {
		m.flash, m.flashOK = msg.err.Error(), false
		return
	}
	r := msg.report
	empty := tr("the check found nothing here. It goes by local rules, which can miss things")
	if r.Off {
		empty = tr("the check is off, so nothing was read. Settings › Privacy in the app turns it on")
	}
	var items []agent.Option
	for _, level := range []string{skillscan.Warn, skillscan.Note} {
		for _, f := range r.Findings {
			if f.Level != level {
				continue
			}
			word, at := checkWord(f.Kind), f.File
			if f.Kind == skillscan.Secret && givenSecret.MatchString(f.File) {
				word = tr("given a secret")
			}
			if f.Line > 0 {
				at += fmt.Sprintf(":%d", f.Line)
			}
			if f.Text != "" && f.Text != at {
				at += "  " + f.Text
			}
			if level == skillscan.Note {
				at = tr("of note") + " · " + at
			}
			items = append(items, agent.Option{Value: word, Note: at})
		}
	}
	if r.More > 0 {
		items = append(items, agent.Option{Value: trf("and %d more", r.More)})
	}
	wide := 0
	for _, it := range items {
		wide = max(wide, lipgloss.Width(it.Value))
	}
	for i := range items {
		items[i].Note = trunc(items[i].Note, max(24, m.w-wide-8))
	}
	m.pk = picker{
		crumbs: []string{tr("library"), tr("check"), strings.Join(strings.Fields(msg.name), " ")},
		input:  newInput(tr("filter what it found")),
		items:  items,
		empty:  empty,
		onPick: func(string) tea.Cmd { return nil },
		read:   true,
	}
	m.pk.refilter()
	m.mode = modePick
	m.back = modeList
}
