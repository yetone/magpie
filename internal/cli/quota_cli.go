package cli

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/termsafe"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
)

const quotaUsage = `usage: magpie quota [<provider>…] [--json]
       magpie quota reset [<codex account>|<provider>[/<account>]] [--card <n>] [--yes]
       magpie quota auto-reset [<codex account>] [week|expiring] [on|off]
       magpie quota auto-reset lead [<minutes or hours, like 30m or 3h>|default]
       magpie quota auto-reset days [<least>-<most>, like 0-7|default]
       magpie quota auto-reset wait [<hours, like 24h>|off]
       magpie quota credits [<codex account>] [on|first|last|off]
       magpie quota alert [<percent>|off] [--balance <amount>|off]
       magpie quota wait <provider|account> [--timeout <duration>] [--quiet]
       magpie quota history [<provider|account>…] [--days <n>] [--json]
       magpie quota refresh <provider> [<account>] [--json]
       magpie quota action <provider>[/<account>] [<action>] [--yes]
  what is left of every subscription, plan and key magpie has: each window's use and
  when it starts again, and each key's balance, asked of the vendors now (or less than
  a minute ago). --json is for scripts and agents, each entry with lastServedAt, when it
  last answered through the gateway, and last: true on the latest; the gateway answers the same at
  GET http://127.0.0.1:3425/v1/magpie/quotas (on the port in Settings' Gateway address), and to another machine only while magpie is
  shared on the local network, with its key as the API key (Authorization: Bearer or x-api-key)
  With Skydive switched on in the app, a ChatGPT account's line has its Skydive allowance
  too, apart from its Codex windows, and --json has it under skydive: used is null, and
  the line says unknown, for what ChatGPT didn't tell. The gateway's answer leaves it out.
  A plugin's card that holds resets of its own (MiniMax's reset cards) says how many
  too; quota reset minimax-code[/<account>] uses the one that runs out first, asking
  first in the plugin's words (named or not when Codex isn't signed in).
  A Codex account that holds rate-limit resets says how many; quota reset spends one,
  starting the account's current windows again (the one Codex is signed in to unless
  named): the one that runs out first, or with --card n the nth to run out (2 the
  one after the soonest; one that never runs out comes last). It can't be undone, so
  it asks first, naming the reset; --yes doesn't. quota auto-reset on lets
  the account spend one by itself when its weekly window is used up and no other
  account can take a request, or before a request goes on its credits, one a week
  at most (the five hours running out never does), and spend the one about to expire half an hour before it does, if
  the account's windows have been used, so what they have left can be used until
  then and it isn't lost; at once when the account is held up until after then.
  week on|off or expiring on|off turns only one of those two times on or off, the
  other kept as it is: expiring on alone waits out a used-up week (the vendor may
  reset it) and still spends the reset about to expire.
  It is the account's standing setting, held resets or not; off stops it, and alone
  it says which accounts have it on. It is off until turned on.
  quota auto-reset lead 2h spends the one about to expire two hours before it does
  instead, for every account, from 15m to 24h; default puts back the half hour, and
  alone it says what is set. Earlier loses what the windows have left then.
  quota auto-reset days 0-7 lets a reset be spent by itself, at either time, only
  while it has at most 7 days left before it expires (counted from now, by the
  clock), and 3- only while it has at least 3; the soonest of those goes first,
  one that never expires only with no most. It is for every account, a reset spent
  by hand isn't held to it, default lets every one again, and alone it says what
  is set.
  quota auto-reset wait 24h spends no reset for a used-up week that renews within
  24 hours anyway: requests are refused, or go on the account's credits, until it
  does. A reset that runs out before the week renews is still spent, as it would
  be lost. It is for every account, from 1h to 168h, the one about to expire and
  one spent by hand aren't held to it, off (the default) spends one however soon
  the week renews, and alone it says what is set.
  quota credits off keeps a Codex account from spending its credits: once one of
  its windows is used up, by magpie's latest reading (refreshed about every
  minute), routing holds it as used up until that window renews and the request
  goes to the other accounts, groups and fallbacks, or is refused with why (with
  auto-reset on, its week used up and no one else left, it spends a reset first).
  on, the default, lets the vendor answer on its credits then, so the task goes
  on (with auto-reset's week on, a reset held is spent before the credits); last spends
  them too, but only after everything else: once a window is used up the account is
  tried after every other account, key and fallback that isn't on its credits, so a
  subscription, then an API key, then the credits. first spends them before moving
  on: while the account holds credits, routing keeps it where it was and Codex stays
  signed in to it, instead of going to an account with room. Alone it says which
  accounts don't spend theirs and which spend them first or last.
  quota alert 80 has the magpie app notify when any window of a subscription or plan
  reaches 80% used, once each time the window runs (not windows set aside, such as
  on-demand spending); --balance 5 when a balance falls to 5 or under, in its own
  currency or credits, once until topped up past it. off turns either off, and alone
  it says what is set. Both are off until set.
  quota wait codex returns once any Codex account magpie has on has allowance again
  (a window that stops it no longer used up), and an account's email or login, or
  <provider>/<account>, waits for that one alone: it reads the vendors itself, gateway
  running or not, again shortly after the soonest reset (every 1 to 10 minutes), and
  says on stderr what it waits for. For a script to go on with work it stopped:
  until codex exec …; do magpie quota wait codex || break; done. Exit 0 once there
  is allowance, 1 when --timeout (30m, 6h) passes first, 2 for a name it doesn't
  know, 130 on Ctrl+C.
  quota history is what magpie has read of each subscription's and plan's windows
  over time, kept 45 days (UTC times, a reading only when it changed, each window's
  runs apart by when they reset): the latest readings of each window, or with --json
  every one since --days days ago, as GET /v1/magpie/quotas/history?days=&provider=&user=
  answers. A provider, an account's email or login, or <provider>/<account> narrows it.
  A reading is kept at the time it was read: a Claude account's, which Claude Code
  tells only as it answers or runs /usage, isn't written again each time it is shown.
  quota refresh reads one card again, as its refresh button on the Usage page does:
  the provider's, or of the one account named (<provider>/<account> works too), and
  shows only it, --json with each card's readAt and error. A saved Claude account is
  read by running Claude Code's /usage in its own folder, which plain magpie quota
  never does. A card read less than 30 seconds ago isn't asked again: what was read
  then is shown.
  quota action lists the buttons a plugin's card names (▸ in magpie quota), and with
  one's id has the plugin run it for that account, as pressing it on the Usage page
  does: asking first when the plugin said to (--yes doesn't), then saying what came
  of it and the page to open, if the plugin gave one. Only you run one; magpie never
  does by itself.`

// quotaCmd: magpie quota [<provider>…] [--json]
func quotaCmd(args []string) error {
	// what a reading here finds (a refresh, a reset spent) is told to the
	// magpie serving the gateway, where the account's rests are, before
	// the command ends (gateway.ToldPath)
	gateway.TellOwner()
	defer gateway.ToldOwner(10 * time.Second)
	if len(args) > 1 && args[1] == "reset" {
		return quotaResetCmd(args[2:])
	}
	if len(args) > 1 && args[1] == "auto-reset" {
		return quotaAutoResetCmd(args[2:])
	}
	if len(args) > 1 && args[1] == "credits" {
		return quotaCreditsCmd(args[2:])
	}
	if len(args) > 1 && args[1] == "alert" {
		return quotaAlertCmd(args[2:])
	}
	if len(args) > 1 && args[1] == "wait" {
		return quotaWaitCmd(args[2:])
	}
	if len(args) > 1 && args[1] == "history" {
		return quotaHistoryCmd(args[2:])
	}
	if len(args) > 1 && args[1] == "refresh" {
		return quotaRefreshCmd(args[2:])
	}
	if len(args) > 1 && args[1] == "action" {
		return quotaActionCmd(args[2:])
	}
	asJSON := false
	var only []string
	for _, a := range args[1:] {
		switch a {
		case "--json", "-j":
			asJSON = true
		case "help", "-h", "--help":
			fmt.Println(quotaUsage)
			return nil
		default:
			only = append(only, strings.ToLower(a))
		}
	}
	// magpie quota is the user asking: read even when allowances are read
	// only when asked (#1518), and all at once: nothing shows until the last
	// has answered
	ctx, cancel := context.WithTimeout(provider.Together(provider.Asked(context.Background())), 15*time.Second)
	defer cancel()
	qs := []provider.Quota{}
	provider.AskClaudeUsage()
	for _, q := range provider.QuotaReport(ctx, time.Now()) {
		if len(only) == 0 || quotaMatches(q, only) {
			qs = append(qs, q)
		}
	}
	qs, err := withUntold(qs, only)
	if err != nil {
		return err
	}
	if len(qs) == 0 && !asJSON {
		if len(only) > 0 {
			return fmt.Errorf("no subscription, plan or key balance of %s", strings.Join(only, ", "))
		}
		fmt.Println(muted.Render("nothing to tell ·"), "a signed-in subscription, a coding plan or a key whose vendor tells its balance shows up here")
		return nil
	}
	return tellQuotas(qs, asJSON)
}

// quotaCard is a card as magpie quota tells it: what the gateway answers
// at /v1/magpie/quotas, and of a ChatGPT account signed in here its Skydive
// allowance, a key of its own while Skydive is on (#11412).
type quotaCard struct {
	provider.Quota
	Skydive *provider.SkydiveUsage `json:"skydive,omitempty"`
}

// tellQuotas prints qs, the ChatGPT accounts' Skydive allowance read
// beside them: after Codex's, which the cards hold.
func tellQuotas(qs []provider.Quota, asJSON bool) error {
	ctx, cancel := context.WithTimeout(provider.Together(provider.Asked(context.Background())), 10*time.Second)
	defer cancel()
	sky := skydiveOf(ctx, qs)
	if !asJSON {
		printQuotas(qs, sky)
		return nil
	}
	cards := make([]quotaCard, len(qs))
	for i, q := range qs {
		cards[i] = quotaCard{q, sky[skydiveUser(q)]}
	}
	b, _ := json.MarshalIndent(cards, "", "  ")
	fmt.Println(string(b))
	return nil
}

// skydiveUser is the ChatGPT account signed in on this computer whose card
// q is, "" for any other card.
func skydiveUser(q provider.Quota) string {
	if q.Provider != "codex" || q.From != "" {
		return ""
	}
	return strings.ToLower(q.User)
}

func skydiveOf(ctx context.Context, qs []provider.Quota) map[string]*provider.SkydiveUsage {
	var users []string
	for _, q := range qs {
		if u := skydiveUser(q); u != "" {
			users = append(users, u)
		}
	}
	left, _ := provider.SkydiveLeft(ctx, users)
	m := map[string]*provider.SkydiveUsage{}
	for i, u := range left {
		m[strings.ToLower(u.User)] = &left[i]
	}
	return m
}

// skydiveCell is an account's Skydive allowance in its line, after its
// Codex windows: "Skydive 7d 38% ↻3d4h Jan 5 14:13".
func skydiveCell(u *provider.SkydiveUsage, now time.Time) string {
	cell := muted.Render("Skydive")
	if len(u.Windows) == 0 {
		return cell + " unknown"
	}
	for i, w := range u.Windows {
		if i > 0 {
			cell += " "
		}
		span := quotaSpan{Name: w.Name, ResetsAt: w.ResetsAt}
		if w.Used != nil {
			span.Used = *w.Used
		} else {
			span.Text, span.Display = true, "unknown"
		}
		cell += " " + quotaCell(span, now)
		if w.Trial {
			cell += muted.Render(" trial")
		}
	}
	return cell
}

// printQuotas is magpie quota's table: a line for each card, the keys found
// to read one account's balance on one, "+2 keys" beside the first's name.
func printQuotas(qs []provider.Quota, sky map[string]*provider.SkydiveUsage) {
	qs, more := provider.FoldSharedReport(qs)
	titles := make([]string, len(qs))
	width := 0
	for i, q := range qs {
		titles[i] = quotaTitle(q)
		if n := more[i]; n > 0 {
			keys := "keys"
			if n == 1 {
				keys = "key"
			}
			titles[i] += fmt.Sprintf(" +%d %s", n, keys)
		}
		width = max(width, len([]rune(titles[i])))
	}
	now := time.Now() // one instant for every window's reset time
	for i, q := range qs {
		line := fmt.Sprintf("%-*s  %s", width, titles[i], muted.Render(fmt.Sprintf("%-12s", q.Kind)))
		for _, w := range q.Windows {
			line += "  " + quotaCell(w, now)
		}
		if u := sky[skydiveUser(q)]; u != nil {
			line += "  " + skydiveCell(u, now)
		}
		if q.Balance != "" {
			line += "  " + balanceCell(q.Balance, q.Provider, q.User)
			if len(q.BalanceSplit) > 0 {
				// what it is made of: DeepSeek's granted credit apart
				line += muted.Render(" (" + provider.SplitWords(q.BalanceSplit) + ")")
			}
		}
		if q.Resets != nil {
			line += "  " + resetsCell(q.Resets, q.Provider, q.User)
		}
		if len(q.Actions) > 0 {
			line += "  " + actionsCell(q.Actions)
		}
		if q.Error != "" {
			line += "  " + muted.Render(termsafe.Text(q.Error))
		}
		line += quotaReadingCell(q.AsOf, q.ReadAt, q.Windows)
		// a vendor's or plugin's words (a plan, a window's name or text,
		// a balance) can't drive the terminal; magpie's colours stay
		fmt.Println(termsafe.Frame(line))
	}
	fmt.Println(faint.Render("  % is how much of a window is used · ↻ when it starts again · --json for scripts, or GET /v1/magpie/quotas on the gateway"))
}

// balanceCell is what an account holds in a line: "1.2K credits left",
// and "· not spent" for a Codex account set not to spend its credits.
func balanceCell(balance, id, user string) string {
	cell := bold.Render(balance) + muted.Render(" left")
	if id == "codex" && user != "" && !provider.CodexCredits(user) {
		cell += muted.Render(" · not spent")
	}
	return cell
}

// resetsCell is a Codex account's rate-limit resets in a line: "↺ 2
// resets until Oct 3 14:30", no date when they don't run out, and "· auto"
// when one is spent by itself once the week is used up.
func resetsCell(r *provider.ResetCredits, agent, user string) string {
	cell := "↺ " + r.Words()
	if r.Until != nil {
		cell += muted.Render(" until " + provider.ResetClock(*r.Until, time.Now()))
	}
	if agent == "codex" {
		if auto := provider.AutoResetWords(user); auto != "" {
			cell += muted.Render(" · " + auto)
		}
	}
	return cell
}

// quotaResetCmd: magpie quota reset [<codex account>|<provider>[/<account>]]
// [--card <n>] [--yes] — spends one of the account's rate-limit resets,
// once the user has said so: the one that runs out first, or the nth to
// run out. A plugin's card with a reset of its own (its action "reset",
// MiniMax's 重置卡) is used through its plugin: named by its provider, or
// on its own when Codex isn't signed in.
func quotaResetCmd(args []string) error {
	yes, user, card := false, "", 0
	for i := 0; i < len(args); i++ {
		switch a := args[i]; a {
		case "--yes", "-y":
			yes = true
		case "--card":
			if i+1 >= len(args) {
				return fmt.Errorf("--card takes which reset, 1 for the one that runs out first")
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 1 {
				return fmt.Errorf("--card takes which reset, 1 for the one that runs out first, not %q", args[i])
			}
			card = n
		case "help", "-h", "--help":
			fmt.Println(quotaUsage)
			return nil
		default:
			if strings.HasPrefix(a, "-") {
				return fmt.Errorf("magpie quota reset doesn't know %s", a)
			}
			if user != "" {
				return fmt.Errorf("one account at a time: %s or %s", user, a)
			}
			user = a
		}
	}
	ctx, cancel := context.WithTimeout(provider.Asked(context.Background()), 20*time.Second)
	defer cancel()
	cards := quotaActionCards(ctx)
	if q, act, err := pluginResetCard(cards, user); err != nil {
		return err
	} else if act != nil {
		if card > 0 {
			return fmt.Errorf("--card is for Codex's resets; %s uses the one that runs out first", q.Name)
		}
		who := q.Name
		if q.User != "" {
			who += " · " + q.Shown()
		}
		return pressCardAction(q, who, act, yes)
	}
	// what the account holds, and whose it is when none was named
	var held *provider.SubscriptionQuota
	for _, q := range cards {
		if q.Provider == "codex" && (user == "" || strings.EqualFold(q.User, user)) {
			held = &q
			break
		}
	}
	if held == nil {
		if user != "" {
			return fmt.Errorf("no ChatGPT account %s", user)
		}
		return fmt.Errorf("Codex isn't signed in")
	}
	who := "the ChatGPT account"
	if held.User != "" {
		who = shownAccount("codex", held.User)
	}
	if held.Resets == nil && held.Error == "" {
		return fmt.Errorf("%s holds no rate-limit reset", who)
	}
	// the one chosen, by its place among them, soonest first
	credit := ""
	var chosen *provider.ResetCard
	if card > 0 {
		if held.Resets == nil || len(held.Resets.Each) == 0 || held.Resets.Each[0].ID == "" {
			return fmt.Errorf("couldn't read %s's resets one by one, so none was used", who)
		}
		if card > len(held.Resets.Each) {
			return fmt.Errorf("%s has %s, not a %s", who, plural(len(held.Resets.Each), "reset"), ordinal(card))
		}
		chosen = &held.Resets.Each[card-1]
		credit = chosen.ID
	}
	if !yes {
		n := "one of its resets"
		if held.Resets != nil {
			n = "one of its " + plural(held.Resets.Count, "reset")
		}
		switch {
		case chosen != nil && chosen.Until != nil:
			n += " (reset " + strconv.Itoa(card) + ", which runs out " + provider.ResetClock(*chosen.Until, time.Now()) + ")"
		case chosen != nil:
			n += " (reset " + strconv.Itoa(card) + ", which never runs out)"
		case held.Resets != nil && held.Resets.Until != nil:
			n += " (the one that runs out first, " + provider.ResetClock(*held.Resets.Until, time.Now()) + ")"
		}
		fmt.Printf("Spend %s on %s, starting its current windows again? It can't be undone. [y/N] ", n, who)
		line, _ := stdin().ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			return fmt.Errorf("nothing spent")
		}
	}
	out, err := provider.UseCodexResetCard(ctx, held.User, credit)
	if err != nil {
		return err
	}
	if out.Code != "reset" {
		return fmt.Errorf("%s: %s", who, out.Text())
	}
	fmt.Println(green.Render("✓"), who+":", out.Text())
	return nil
}

// pluginResetCard is the plugin card whose reset quota reset uses, and
// that action: the card of the provider named (with its account, when
// more than one has a reset), or with none named, the only card with a
// reset when no Codex account is signed in. A nil action is Codex's turn.
func pluginResetCard(cards []provider.SubscriptionQuota, name string) (provider.SubscriptionQuota, *plugin.UsageAction, error) {
	id, user, _ := strings.Cut(name, "/")
	hasReset := func(q provider.SubscriptionQuota) *plugin.UsageAction {
		for i := range q.Actions {
			if q.Actions[i].ID == "reset" {
				return &q.Actions[i]
			}
		}
		return nil
	}
	var theirs, with []provider.SubscriptionQuota
	for _, q := range cards {
		switch {
		case name == "" && q.Provider == "codex":
			return q, nil, nil
		case name == "" && hasReset(q) != nil:
			with = append(with, q)
		case name != "" && q.Provider != "codex" && strings.EqualFold(q.Provider, id) &&
			(user == "" || strings.EqualFold(q.User, user) || q.Alias != "" && strings.EqualFold(q.Alias, user)):
			theirs = append(theirs, q)
			if hasReset(q) != nil {
				with = append(with, q)
			}
		}
	}
	if name != "" && len(theirs) == 0 {
		// a Codex account, or nothing of that name: Codex's own words say which
		return provider.SubscriptionQuota{}, nil, nil
	}
	switch {
	case len(with) == 1:
		return with[0], hasReset(with[0]), nil
	case len(with) > 1:
		var us []string
		for _, q := range with {
			us = append(us, q.Provider+"/"+q.User)
		}
		return provider.SubscriptionQuota{}, nil, fmt.Errorf("%d accounts hold resets: name one, %s", len(with), strings.Join(us, " or "))
	case name != "":
		return provider.SubscriptionQuota{}, nil, fmt.Errorf("%s holds no reset to use", name)
	}
	return provider.SubscriptionQuota{}, nil, nil
}

// ordinal is n as "1st", "2nd", "3rd", "4th".
func ordinal(n int) string {
	suffix := "th"
	if n%100 < 11 || n%100 > 13 {
		switch n % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}
	return strconv.Itoa(n) + suffix
}

// quotaAutoResetCmd: magpie quota auto-reset [<codex account>] [week|expiring]
// [on|off] — whether the account spends a reset by itself once its week is
// used up, before one expires, or both (#2078).
func quotaAutoResetCmd(args []string) error {
	if len(args) > 0 && strings.EqualFold(args[0], "lead") {
		return quotaResetLeadCmd(args[1:])
	}
	if len(args) > 0 && strings.EqualFold(args[0], "days") {
		return quotaResetDaysCmd(args[1:])
	}
	if len(args) > 0 && strings.EqualFold(args[0], "wait") {
		return quotaResetWaitCmd(args[1:])
	}
	user, when, set, on := "", "", false, false
	for _, a := range args {
		switch strings.ToLower(a) {
		case "on", "off":
			set, on = true, strings.EqualFold(a, "on")
		case provider.ResetCaseWeek, provider.ResetCaseExpiring:
			when = strings.ToLower(a)
		case "help", "-h", "--help":
			fmt.Println(quotaUsage)
			return nil
		default:
			if user != "" {
				return fmt.Errorf("one account at a time: %s or %s", user, a)
			}
			user = a
		}
	}
	if when != "" && !set {
		return fmt.Errorf("say on or off: magpie quota auto-reset <account> %s on", when)
	}
	if !set && user == "" {
		// the accounts there are: one removed isn't listed, its switch
		// still saved or not (visamzh on X)
		there := provider.Logins("codex")
		on := slices.DeleteFunc(slices.Clone(settings.Load().CodexAutoReset), func(u string) bool {
			return !slices.ContainsFunc(there, func(l provider.Login) bool { return strings.EqualFold(l.User, u) })
		})
		if len(on) == 0 {
			fmt.Println(muted.Render("no ChatGPT account uses a reset by itself ·"), "magpie quota auto-reset <account> on")
			return nil
		}
		for _, u := range on {
			fmt.Println(green.Render("●"), shownAccount("codex", u), muted.Render(autoResetSay(u)))
		}
		return nil
	}
	user, err := codexAccountNamed(user)
	if err != nil {
		return err
	}
	who := shownAccount("codex", user) // by the name the user gave it
	if !set {
		fmt.Println(who, autoResetSay(user))
		printResetsUsed(user)
		return nil
	}
	if when != "" {
		err = provider.SetCodexAutoResetCase(user, when, on)
	} else {
		err = provider.SetCodexAutoReset(user, on)
	}
	if err != nil {
		return err
	}
	switch week, expiring := provider.CodexAutoResetWhen(user); {
	case week && expiring:
		fmt.Println(green.Render("✓"), who+":", "uses a reset by itself once its week is used up and no other account can answer, or before its credits are spent, one a week at most, and the one about to expire "+leadWords(settings.Load().ResetLead())+" before it does, or at once when held up past then")
	case week:
		fmt.Println(green.Render("✓"), who+":", "uses a reset by itself once its week is used up and no other account can answer, or before its credits are spent, one a week at most; one about to expire is left to run out")
	case expiring:
		fmt.Println(green.Render("✓"), who+":", "uses the reset about to expire "+leadWords(settings.Load().ResetLead())+" before it does, or at once when held up past then; a week used up is waited out")
	default:
		fmt.Println(green.Render("✓"), who+":", "no longer uses a reset by itself")
	}
	return nil
}

// quotaResetLeadCmd: magpie quota auto-reset lead [<duration>|default] —
// how long before a reset about to expire unused it is spent, for every
// account with expiring on (the owner, 10-30).
func quotaResetLeadCmd(args []string) error {
	switch {
	case len(args) > 1:
		return fmt.Errorf("one lead at a time, like: magpie quota auto-reset lead 2h")
	case len(args) == 0:
		s := settings.Load()
		say := "used " + leadWords(s.ResetLead()) + " before it expires"
		if s.CodexResetLead == 0 {
			say += " (the default)"
		}
		fmt.Println("a reset about to expire unused is", say)
		return nil
	}
	a := strings.ToLower(strings.TrimSpace(args[0]))
	minutes := 0
	switch a {
	case "help", "-h", "--help":
		fmt.Println(quotaUsage)
		return nil
	case "default", "0":
	default:
		d, err := time.ParseDuration(a)
		if err != nil {
			n, nerr := strconv.Atoi(a)
			if nerr != nil {
				return fmt.Errorf("a lead looks like 30m or 3h, or default, not %q", args[0])
			}
			d = time.Duration(n) * time.Minute
		}
		if d%time.Minute != 0 {
			return fmt.Errorf("a lead is whole minutes, not %v", d)
		}
		minutes = int(d / time.Minute)
		if minutes <= 0 {
			return fmt.Errorf("a lead is from %dm to %dh, not %q", settings.CodexResetLeadLeast, settings.CodexResetLeadMost/60, args[0])
		}
	}
	if err := provider.SetCodexResetLead(minutes); err != nil {
		return err
	}
	fmt.Println(green.Render("✓"), "a reset about to expire unused is used", leadWords(settings.Load().ResetLead()), "before it does, for every account with auto-reset's expiring on")
	return nil
}

// quotaResetWaitCmd: magpie quota auto-reset wait [<hours>|off] — how
// near its renewal a used-up week is waited for instead of spending a
// reset, for every account (Steve055s on X).
func quotaResetWaitCmd(args []string) error {
	switch {
	case len(args) > 1:
		return fmt.Errorf("one wait at a time, like: magpie quota auto-reset wait 24h")
	case len(args) == 0:
		fmt.Println(resetWaitWords())
		return nil
	}
	a := strings.ToLower(strings.TrimSpace(args[0]))
	hours := 0
	switch a {
	case "help", "-h", "--help":
		fmt.Println(quotaUsage)
		return nil
	case "off", "default", "0", "never":
	default:
		d, err := time.ParseDuration(a)
		if err != nil {
			n, nerr := strconv.Atoi(a)
			if nerr != nil {
				return fmt.Errorf("a wait looks like 24h, or off, not %q", args[0])
			}
			d = time.Duration(n) * time.Hour
		}
		if d%time.Hour != 0 || d <= 0 || d > settings.CodexResetWaitMost*time.Hour {
			return fmt.Errorf("a wait is whole hours from 1h to %dh, or off, not %q", settings.CodexResetWaitMost, args[0])
		}
		hours = int(d / time.Hour)
	}
	if err := provider.SetCodexResetWait(hours); err != nil {
		return err
	}
	fmt.Println(green.Render("✓"), resetWaitWords()+", for every account with auto-reset's week on")
	return nil
}

// resetWaitWords says how near its renewal a used-up week is waited for.
func resetWaitWords() string {
	if h := settings.Load().ResetWait() / time.Hour; h > 0 {
		return fmt.Sprintf("no reset is used by itself for a used-up week that renews within %dh, unless it would expire by then", h)
	}
	return "a reset is used by itself for a used-up week however soon it renews (the default)"
}

// quotaResetDaysCmd: magpie quota auto-reset days [<least>-<most>|default]
// — the days a reset may have left before it expires to be spent by
// itself, for every account (shangyuan0818 on X); either side empty is no
// bound.
func quotaResetDaysCmd(args []string) error {
	switch {
	case len(args) > 1:
		return fmt.Errorf("one range at a time, like: magpie quota auto-reset days 0-7")
	case len(args) == 0:
		fmt.Println("a reset is used by itself", resetDaysWords())
		return nil
	}
	a := strings.ToLower(strings.TrimSpace(args[0]))
	least, most := 0, 0
	switch a {
	case "help", "-h", "--help":
		fmt.Println(quotaUsage)
		return nil
	case "default", "any", "0", "0-", "-", "0-0":
	default:
		lo, hi, ok := strings.Cut(a, "-")
		var err error
		if !ok {
			return fmt.Errorf("days look like 0-7, 3- or -7 (the least and most days left), or default, not %q", args[0])
		}
		if least, err = daysBound(lo); err == nil {
			most, err = daysBound(hi)
		}
		if err != nil {
			return fmt.Errorf("days look like 0-7, 3- or -7, whole days from 0 to %d, not %q", settings.CodexResetDaysLimit, args[0])
		}
	}
	if err := provider.SetCodexResetDays(least, most); err != nil {
		return err
	}
	fmt.Println(green.Render("✓"), "a reset is used by itself", resetDaysWords()+", for every account with auto-reset on")
	return nil
}

// daysBound reads one side of a days range: empty is 0, no bound.
func daysBound(s string) (int, error) {
	if s == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("not whole days: %q", s)
	}
	return n, nil
}

// resetDaysWords says which resets are used by themselves, by days left.
func resetDaysWords() string {
	s := settings.Load()
	switch least, most := s.CodexResetDaysLeast, s.CodexResetDaysMost; {
	case least == 0 && most == 0:
		return "whatever days it has left (the default)"
	case most == 0:
		return "only with at least " + plural(least, "day") + " left before it expires"
	case least == 0:
		return "only with at most " + plural(most, "day") + " left before it expires"
	default:
		return fmt.Sprintf("only with %d to %d days left before it expires", least, most)
	}
}

// leadWords says a lead as 30m or 3h.
func leadWords(d time.Duration) string {
	if d%time.Hour == 0 {
		return strconv.Itoa(int(d/time.Hour)) + "h"
	}
	if d > time.Hour {
		return strconv.Itoa(int(d/time.Hour)) + "h" + strconv.Itoa(int(d%time.Hour/time.Minute)) + "m"
	}
	return strconv.Itoa(int(d/time.Minute)) + "m"
}

// autoResetSay says when user spends a reset by itself.
func autoResetSay(user string) string {
	switch week, expiring := provider.CodexAutoResetWhen(user); {
	case week && expiring:
		return "uses a reset by itself when its week runs out, or before one expires"
	case week:
		return "uses a reset by itself when its week runs out"
	case expiring:
		return "uses a reset by itself before one expires"
	}
	return "uses its resets only when told to"
}

// printResetsUsed lists the resets of user's magpie spent, newest first,
// and why: so a reset gone from the account can be told apart from one it
// ran out of or the user spent elsewhere.
func printResetsUsed(user string) {
	used := provider.ResetsUsed(user)
	if len(used) == 0 {
		fmt.Println(muted.Render("magpie hasn't used any of its resets in the last 90 days"))
		return
	}
	for _, u := range used {
		fmt.Println(muted.Render("↺"), u.At.Local().Format("2006-01-02 15:04"), muted.Render(resetUsedWhy(u.Why)))
	}
}

// resetUsedWhy says why magpie used a reset, as ResetUse.Why has it.
func resetUsedWhy(why string) string {
	switch why {
	case provider.ResetUsedWeek:
		return "used by itself: its week was used up and no other account could answer"
	case provider.ResetUsedExpiring:
		return "used by itself: it was about to run out unused"
	}
	return "used by hand"
}

// quotaCreditsCmd: magpie quota credits [<codex account>] [on|first|last|off]
// — whether the account spends its credits once its allowance is used
// up, with first before moving to another account, and with last only
// after everything else.
func quotaCreditsCmd(args []string) error {
	user, mode := "", ""
	for _, a := range args {
		switch strings.ToLower(a) {
		case provider.CreditsOn, provider.CreditsFirst, provider.CreditsLast, provider.CreditsOff:
			mode = strings.ToLower(a)
		case "help", "-h", "--help":
			fmt.Println(quotaUsage)
			return nil
		default:
			if user != "" {
				return fmt.Errorf("one account at a time: %s or %s", user, a)
			}
			user = a
		}
	}
	if mode == "" && user == "" {
		s := settings.Load()
		off, first, last := s.CodexNoCredits, s.CodexCreditsFirst, s.CodexCreditsLast
		if len(off) == 0 && len(first) == 0 && len(last) == 0 {
			fmt.Println(muted.Render("every ChatGPT account spends its credits once its allowance is used up ·"), "magpie quota credits <account> first|last|off")
			return nil
		}
		for _, u := range off {
			fmt.Println(muted.Render("○"), shownAccount("codex", u), muted.Render("doesn't spend its credits: held once magpie reads a window used up"))
		}
		for _, u := range first {
			if provider.CodexCreditsFirst(u) {
				fmt.Println(muted.Render("◑"), shownAccount("codex", u), muted.Render("spends its credits before moving to another account"))
			}
		}
		for _, u := range last {
			if provider.CodexCreditsLast(u) {
				fmt.Println(muted.Render("◐"), shownAccount("codex", u), muted.Render("spends its credits only after every other account, key and fallback"))
			}
		}
		return nil
	}
	user, err := codexAccountNamed(user)
	if err != nil {
		return err
	}
	who := shownAccount("codex", user) // by the name the user gave it
	if mode == "" {
		switch provider.CodexCreditsMode(user) {
		case provider.CreditsOn:
			fmt.Println(who, "spends its credits once its allowance is used up")
		case provider.CreditsFirst:
			fmt.Println(who, "spends its credits once its allowance is used up, before moving to another account")
		case provider.CreditsLast:
			fmt.Println(who, "spends its credits once its allowance is used up, only after every other account, key and fallback")
		default:
			fmt.Println(who, "doesn't spend its credits: once magpie reads a window used up it is held till it renews")
		}
		return nil
	}
	if err := provider.SetCodexCreditsMode(user, mode); err != nil {
		return err
	}
	switch mode {
	case provider.CreditsOn:
		fmt.Println(green.Render("✓"), who+":", "spends its credits once its allowance is used up, so a task goes on")
	case provider.CreditsFirst:
		fmt.Println(green.Render("✓"), who+":", "spends its credits before moving to another account: routing and Codex's sign-in stay on it while it holds credits")
	case provider.CreditsLast:
		fmt.Println(green.Render("✓"), who+":", "spends its credits once its allowance is used up, but only after every other account, key and fallback that isn't on its credits")
	default:
		fmt.Println(green.Render("✓"), who+":", "no longer spends its credits: once magpie reads a window used up, requests go to the other accounts till it renews")
	}
	return nil
}

// codexAccountNamed is the Codex account user names, the one Codex is
// signed in to when "".
func codexAccountNamed(user string) (string, error) {
	if user == "" {
		live, ok := provider.CodexSignedIn()
		if !ok {
			return "", fmt.Errorf("Codex isn't signed in: name the account")
		}
		return live, nil
	}
	// or by the name the user gave it (magpie accounts alias)
	ls := provider.Logins("codex")
	users := make([]string, len(ls))
	for i, l := range ls {
		users[i] = l.User
	}
	if u, err := provider.AccountByName("codex", users, user); err != nil || u != "" {
		return u, err
	}
	if !slices.ContainsFunc(ls, func(l provider.Login) bool { return strings.EqualFold(l.User, user) }) {
		if live, ok := provider.CodexSignedIn(); !ok || !strings.EqualFold(live, user) {
			return "", fmt.Errorf("no ChatGPT account %s", user)
		}
	}
	return user, nil
}

// quotaAlertCmd: magpie quota alert [<percent>|off] [--balance <amount>|off]
// — the usage alerts Settings sets (#368), the notifications the app shows.
func quotaAlertCmd(args []string) error {
	s := settings.Load()
	changed := false
	for i := 0; i < len(args); i++ {
		a := strings.ToLower(strings.TrimSpace(args[i]))
		switch {
		case a == "help" || a == "-h" || a == "--help":
			fmt.Println(quotaUsage)
			return nil
		case a == "--balance" || strings.HasPrefix(a, "--balance="):
			v, ok := strings.CutPrefix(a, "--balance=")
			if !ok {
				if i+1 >= len(args) {
					return fmt.Errorf("--balance needs an amount, or off")
				}
				i++
				v = strings.ToLower(strings.TrimSpace(args[i]))
			}
			if v == "off" {
				s.BalanceAlert = 0
			} else {
				n, err := strconv.ParseFloat(v, 64)
				if err != nil || n <= 0 {
					return fmt.Errorf("a balance alert is at an amount over 0, or off, not %q", v)
				}
				s.BalanceAlert = n
			}
			changed = true
		case a == "off":
			s.UsageAlert = 0
			changed = true
		default:
			n, err := strconv.Atoi(strings.TrimSuffix(a, "%"))
			if err != nil || n < 1 || n > 100 {
				return fmt.Errorf("a usage alert is at a percentage from 1 to 100, or off, not %q", args[i])
			}
			s.UsageAlert = n
			changed = true
		}
	}
	if changed {
		if err := settings.Save(s); err != nil {
			return err
		}
		fmt.Print(green.Render("✓") + " ")
	}
	if s.UsageAlert > 0 {
		fmt.Printf("notifies when a window reaches %d%% used, once each time it runs", s.UsageAlert)
	} else {
		fmt.Print("no usage alert")
	}
	if s.BalanceAlert > 0 {
		fmt.Printf("; and when a balance falls to %s or under, once until topped up\n", strconv.FormatFloat(s.BalanceAlert, 'f', -1, 64))
	} else {
		fmt.Println("; no balance alert")
	}
	if s.UsageAlert > 0 || s.BalanceAlert > 0 {
		fmt.Println(muted.Render("  the notifications come from the magpie app, while it runs"))
	}
	return nil
}

// quotaTitle is a quota's line head: its provider, plan and account.
func quotaTitle(q provider.Quota) string {
	t := q.Provider
	if q.Plan != "" {
		t += " · " + q.Plan
	}
	if s := provider.PlanTerm(q.Until, q.Renew); s != "" {
		t += " · " + s
	}
	// a Claude account's sign-in that ends within a week, or has ended
	// (DIYgod on X), as its row in the app says it
	if q.SignInEnds != nil && q.Error == "" {
		switch n := provider.SignInEndDays(*q.SignInEnds, time.Now()); n {
		case 0:
			t += " · sign-in ran out"
		case 1:
			t += " · sign-in ends in 1 day"
		default:
			t += " · sign-in ends in " + strconv.Itoa(n) + " days"
		}
	}
	switch {
	case q.Alias != "" && q.User != "":
		t += " · " + q.Alias + " (" + q.User + ")"
	case q.Alias != "":
		t += " · " + q.Alias
	case q.User != "":
		t += " · " + q.User
	}
	return t
}

func quotaMatches(q provider.Quota, only []string) bool {
	for _, o := range only {
		if strings.EqualFold(q.Provider, o) || strings.EqualFold(q.Name, o) || strings.EqualFold(q.Kind, o) || (q.Alias != "" && strings.EqualFold(q.Alias, o)) {
			return true
		}
		// a remote magpie's card: by the remote ("office", or its name)
		// or by the provider there ("codex" is office/codex too)
		if rid, there, ok := strings.Cut(q.Provider, "/"); ok && q.From != "" &&
			(strings.EqualFold(rid, o) || strings.EqualFold(q.From, o) || strings.EqualFold(there, o)) {
			return true
		}
	}
	return false
}

// withUntold adds a line for each provider named that told nothing, saying
// why, rather than leaving it out as if it weren't there; a name that is no
// provider at all is an error.
func withUntold(qs []provider.Quota, only []string) ([]provider.Quota, error) {
	for _, o := range only {
		if o == "subscription" || o == "plan" || o == "balance" || slices.ContainsFunc(qs, func(q provider.Quota) bool { return quotaMatches(q, []string{o}) }) {
			continue
		}
		p, err := provider.Find(o)
		if err != nil {
			return nil, err
		}
		qs = append(qs, untold(*p))
	}
	return qs, nil
}

// untold is the card of p, named to `magpie quota`, that no reading gave.
// A subscription's account (p.Account) has nothing read of it yet, which
// is never a key with no balance endpoint: agy-cli's card, gone while its
// read was still under way, was called "kind: balance" (#9061).
func untold(p provider.Provider) provider.Quota {
	if p.Account != nil {
		why := provider.UsageUnread(p.Account.UsageAgent())
		if why == "" {
			why = "no reading of it yet · magpie quota refresh " + p.ID + " reads it"
		}
		return provider.Quota{Provider: p.ID, Name: p.Name, Kind: "subscription", Windows: []provider.QuotaSpan{}, Error: why}
	}
	return provider.Quota{Provider: p.ID, Name: p.Name, Kind: "balance", Windows: []provider.QuotaSpan{},
		Error: "not configured · no balance endpoint known for it; set Balance URL and Balance field in its editor"}
}

// quotaHistoryCmd: magpie quota history [<provider|account>…] [--days <n>] [--json]
func quotaHistoryCmd(args []string) error {
	asJSON, days, daysSeen := false, "", false
	var only []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--json" || a == "-j":
			asJSON = true
		case a == "--days" && i+1 < len(args):
			i++
			days, daysSeen = args[i], true
		case strings.HasPrefix(a, "--days="):
			days, daysSeen = strings.TrimPrefix(a, "--days="), true
		case a == "help" || a == "-h" || a == "--help":
			fmt.Println(quotaUsage)
			return nil
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("unknown flag %s\n%s", a, quotaUsage)
		default:
			only = append(only, strings.ToLower(a))
		}
	}
	// an empty --days= is a mistake, not the default window (#10030)
	if daysSeen {
		if n, err := strconv.ParseFloat(days, 64); err != nil || n <= 0 {
			return fmt.Errorf("--days takes a number of days, such as 1 or 7, not %q", days)
		}
	}
	now := time.Now()
	hs := []provider.QuotaHistory{}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	all := provider.QuotaHistories(provider.QuotaHistorySince(days, now), "", "")
	// and each remote magpie's, as it keeps them (office/codex)
	all = append(all, provider.RemoteQuotaHistories(ctx, days)...)
	for _, h := range all {
		rid, there, _ := strings.Cut(h.Provider, "/")
		if len(only) == 0 || slices.ContainsFunc(only, func(o string) bool {
			return o == h.Provider || o == h.User || o == h.Provider+"/"+h.User || there != "" && (o == rid || o == there || o == there+"/"+h.User)
		}) {
			hs = append(hs, h)
		}
	}
	if asJSON {
		b, _ := json.MarshalIndent(hs, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	if len(hs) == 0 {
		if len(only) > 0 {
			return fmt.Errorf("no readings kept of %s", strings.Join(only, ", "))
		}
		fmt.Println(muted.Render("nothing kept yet ·"), "a subscription's or plan's windows are kept here as magpie reads them")
		return nil
	}
	for _, h := range hs {
		title := h.Provider
		if h.User != "" {
			title += " · " + shownAccount(h.Provider, h.User)
		}
		fmt.Println(bold.Render(title))
		for _, l := range h.Lines {
			fmt.Println("  " + l.Name + "  " + quotaPointsCell(l.Points, 8))
		}
	}
	fmt.Println(faint.Render("  % is how much was left · ↻ a new run of the window · --json for every reading, or GET /v1/magpie/quotas/history on the gateway"))
	return nil
}

// quotaPointsCell is a window's last n readings, oldest first: "Oct 4
// 09:12 80% · 10:40 61% · ↻ 14:02 100%", a day only where it changes.
func quotaPointsCell(pts []provider.QuotaPoint, n int) string {
	if len(pts) > n {
		pts = pts[len(pts)-n:]
	}
	cells := []string{}
	day := ""
	for i, p := range pts {
		at := p.At.Local()
		cell := ""
		if i > 0 && quotaNewRun(pts[i-1], p) {
			cell = "↻ "
		}
		if d := at.Format("Jan 2"); d != day {
			day = d
			cell += muted.Render(d+" ") + at.Format("15:04")
		} else {
			cell += at.Format("15:04")
		}
		cells = append(cells, cell+" "+bold.Render(strconv.FormatFloat(p.Left, 'f', -1, 64)+"%"))
	}
	return strings.Join(cells, muted.Render(" · "))
}

// quotaNewRun is whether b is in a run of its window after a's: it resets
// at another time, or has more left with no reset to go by.
func quotaNewRun(a, b provider.QuotaPoint) bool {
	if a.ResetsAt != nil && b.ResetsAt != nil {
		d := b.ResetsAt.Sub(*a.ResetsAt)
		return d > 10*time.Minute || d < -10*time.Minute
	}
	return b.Left > a.Left+5
}
