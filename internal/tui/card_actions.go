package tui

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
)

// A plugin's usage card can name buttons of its own (auth.usage's
// actions), which the plugin runs on the user's click. On the Usage page
// a lists them, ↵ asks first when the plugin said to, and the plugin runs
// it; the line says what came of it and the page to open, and the cards
// are read again.

// runCardAction is provider.RunPluginAction; a var so tests can stand in
// for the plugin.
var runCardAction = provider.RunPluginAction

// cardActionMsg is what came of a card action.
type cardActionMsg struct {
	text string
	ok   bool
}

// hasCardActions is whether a card on the page names an action.
func hasCardActions(qs []provider.SubscriptionQuota) bool {
	for _, q := range qs {
		if len(q.Actions) > 0 {
			return true
		}
	}
	return false
}

// openCardActions lists every action the cards name.
func (m *model) openCardActions() {
	type pick struct {
		q provider.SubscriptionQuota
		i int
	}
	picks := map[string]pick{}
	var items []agent.Option
	for _, q := range m.quotas {
		for i, a := range q.Actions {
			v := q.Provider + "/" + q.User + "/" + a.ID
			picks[v] = pick{q, i}
			who := q.Name
			if q.User != "" {
				who += " · " + q.Shown() // by the name the user gave it
			}
			items = append(items, agent.Option{Value: v, Note: a.Label + " · " + who})
		}
	}
	m.pk = picker{
		crumbs: []string{tr("usage"), tr("card actions")},
		input:  newInput(tr("an action a plugin's card names")),
		items:  items,
		onPick: func(v string) tea.Cmd {
			p, ok := picks[v]
			if !ok {
				return nil
			}
			q, a := p.q, p.q.Actions[p.i]
			run := func() tea.Msg { return cardActionCmd(q, a.ID, a.Label) }
			if a.Confirm == "" {
				return run
			}
			return func() tea.Msg {
				return askMsg{ask{crumbs: []string{tr("usage"), a.Label}, input: newInput("y"),
					hint: a.Confirm + "\n" + tr("y and ↵ to go on"),
					onEnter: func(line string) tea.Cmd {
						if s := strings.ToLower(strings.TrimSpace(line)); s != "y" && s != "yes" {
							return func() tea.Msg { return flashMsg{text: tr("nothing done"), ok: true} }
						}
						return run
					}}}
			}
		},
	}
	m.pk.refilter()
	m.mode = modePick
	m.back = modeList
}

// cardActionCmd has the plugin run the card's action id.
func cardActionCmd(q provider.SubscriptionQuota, id, label string) tea.Msg {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	r, err := runCardAction(ctx, q.Provider, q.User, id)
	who := q.Name
	if q.User != "" {
		who += " · " + q.Shown()
	}
	if err != nil {
		return cardActionMsg{text: who + ": " + label + ": " + err.Error()}
	}
	text := who + ": " + label + ": " + r.Message
	if r.Message == "" {
		text = who + ": " + label + ": " + tr("done")
	}
	if r.URL != "" {
		text += " · " + trf("open %s", r.URL)
	}
	return cardActionMsg{text: text, ok: true}
}
