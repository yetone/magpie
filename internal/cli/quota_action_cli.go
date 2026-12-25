package cli

import (
	"context"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
)

// the cards read and the action pressed (a test's stand-ins say them)
var (
	// each named as the user named its account (Alias)
	quotaActionCards = func(ctx context.Context) []provider.SubscriptionQuota {
		return provider.Named(provider.SubscriptionUsage(ctx))
	}
	quotaActionRun = provider.RunPluginAction
)

// quotaActionCmd: magpie quota action <provider>[/<account>] [<action>]
// [--yes] — a button a plugin's usage card names, pressed from a
// terminal: alone it lists the card's actions, and with one's id the
// plugin runs it (asking first when the plugin said to).
func quotaActionCmd(args []string) error {
	yes := false
	var names []string
	for _, a := range args {
		switch a {
		case "--yes", "-y":
			yes = true
		case "help", "-h", "--help":
			fmt.Println(quotaUsage)
			return nil
		default:
			if strings.HasPrefix(a, "-") {
				return fmt.Errorf("magpie quota action doesn't know %s", a)
			}
			names = append(names, a)
		}
	}
	if len(names) == 0 || len(names) > 2 {
		return fmt.Errorf("usage: magpie quota action <provider>[/<account>] [<action>] [--yes]")
	}
	id, user, _ := strings.Cut(names[0], "/")
	if p, err := provider.Find(id); err == nil {
		id = p.ID
	}
	ctx, cancel := context.WithTimeout(provider.Together(provider.Asked(context.Background())), 30*time.Second)
	defer cancel()
	var cards []provider.SubscriptionQuota
	for _, q := range quotaActionCards(ctx) {
		if strings.EqualFold(q.Provider, id) && (user == "" || strings.EqualFold(q.User, user) || q.Alias != "" && strings.EqualFold(q.Alias, user)) && len(q.Actions) > 0 {
			cards = append(cards, q)
		}
	}
	switch {
	case len(cards) == 0:
		return fmt.Errorf("no card of %s has actions · a plugin's card names them (auth.usage's actions)", names[0])
	case len(cards) > 1:
		var us []string
		for _, q := range cards {
			us = append(us, id+"/"+q.User)
		}
		return fmt.Errorf("%s has %d cards with actions: name one, %s", id, len(cards), strings.Join(us, " or "))
	}
	q := cards[0]
	who := q.Name
	if q.User != "" {
		who += " · " + q.Shown() // by the name the user gave it
	}
	if len(names) == 1 {
		fmt.Println(who)
		for _, a := range q.Actions {
			fmt.Printf("  %-20s %s\n", a.ID, a.Label)
		}
		fmt.Println(faint.Render("  magpie quota action " + id + "/" + q.User + " <action> runs one"))
		return nil
	}
	var act *plugin.UsageAction
	for i := range q.Actions {
		if q.Actions[i].ID == names[1] {
			act = &q.Actions[i]
		}
	}
	if act == nil {
		return fmt.Errorf("%s has no action %s · magpie quota action %s lists them", who, names[1], names[0])
	}
	return pressCardAction(q, who, act, yes)
}

// pressCardAction runs a card's action once the user has said so, when
// the plugin asks first (--yes doesn't ask), and says what came of it.
func pressCardAction(q provider.SubscriptionQuota, who string, act *plugin.UsageAction, yes bool) error {
	if act.Confirm != "" && !yes {
		fmt.Printf("%s: %s [y/N] ", who, act.Confirm)
		line, _ := stdin().ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			return fmt.Errorf("nothing done")
		}
	}
	r, err := quotaActionRun(context.Background(), q.Provider, q.User, act.ID)
	if err != nil {
		return fmt.Errorf("%s: %s: %w", who, act.Label, err)
	}
	msg := r.Message
	if msg == "" {
		msg = "done"
	}
	fmt.Println(green.Render("✓"), who+":", act.Label+":", msg)
	if r.URL != "" {
		fmt.Println("  open", r.URL)
	}
	return nil
}

// actionsCell names a plugin card's actions, for magpie quota.
func actionsCell(as []plugin.UsageAction) string {
	var ls []string
	for _, a := range as {
		ls = append(ls, a.Label)
	}
	return muted.Render("▸ " + strings.Join(ls, " · "))
}
