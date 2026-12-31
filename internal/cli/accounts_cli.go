package cli

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/claudecode"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/termsafe"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
)

// accountsCmd: `magpie accounts [agent] [--json]`, `magpie accounts add <agent>`,
// `magpie accounts switch|forget <agent> <email>`, `magpie accounts switch <claude|codex> next`,
// `magpie accounts project <gemini|antigravity> <email> <project>`,
// `magpie accounts alias <agent> <email> [<name>|--clear]`
// `magpie accounts switch-only <codex|claude|agy-cli|agy-tui> [on|off]`
// `magpie accounts auto-switch <codex|claude|agy-cli|agy-tui> [on|off]`, and
// soonest or in-order for codex and claude
// `magpie accounts auto-continue codex [on|off|<word>]`
// `magpie accounts signin <workbuddy|workbuddy-ai> [switch|forget <name>]`
// — the subscriptions magpie remembers, how much of each one's allowance is
// used, and switching the agent between them.
func accountsCmd(args []string) error {
	if len(args) > 1 && args[1] == "discovery" {
		return accountsDiscoveryCmd(args[2:])
	}
	const usage = "usage: magpie accounts [claude|codex|grok|copilot|gemini|antigravity|zed|factory|mimo|<plugin>] [--json] | magpie accounts add <claude|codex|gemini|antigravity|zed|factory|mimo|<plugin>> | magpie accounts add copilot [--host <name>.ghe.com] | magpie accounts import <codex|claude|antigravity|factory|<plugin>> <file>... [--yes] | magpie accounts import codex <file>... --access-only [--yes] | magpie accounts access-only codex <email> [on|off] | magpie accounts pi [<email>|next|off|auto [on|off]|pool [all|<email>...]] | magpie accounts refresh [--json] | magpie accounts checkin [--json] | magpie accounts switch|forget <claude|codex|gemini|antigravity|zed|factory|mimo|<plugin>> <email> | magpie accounts switch <claude|codex> next | magpie accounts switch|forget copilot <login>[@<name>.ghe.com] [--host <name>.ghe.com] | magpie accounts project <gemini|antigravity> <email> <gcp-project-id> | magpie accounts alias <agent|<plugin>> <email> [<name>|--clear] | magpie accounts switch-only <codex|claude|agy-cli|agy-tui> [on|off] | magpie accounts auto-switch <codex|claude|agy-cli|agy-tui> [on|off] | magpie accounts auto-continue codex [on|off|<word>] | magpie accounts apart claude [on|off] | magpie accounts signin <workbuddy|workbuddy-ai> [switch|forget <name>]"
	agentID := func(s string) (string, error) {
		switch strings.ToLower(s) {
		case "claude", "cc":
			return "claude", nil
		case "codex":
			return "codex", nil
		case "gemini", "gemini-cli":
			return "gemini", nil
		case "antigravity", "ag":
			return "antigravity", nil
		case "zed":
			return "zed", nil
		case "factory", "droid":
			return "factory", nil
		case "mimo", "mimo-app", "xiaomi-mimo":
			return provider.MiMoID, nil
		case "copilot":
			return "copilot", nil
		}
		// a plugin's subscription, by its provider's id or name, as a built-in's
		if pp, err := pluginProvider(context.Background(), s); err == nil {
			return provider.PluginID(pp.ID), nil
		}
		return "", fmt.Errorf("%q: only Claude Code, ChatGPT (codex), Copilot, Gemini CLI, Antigravity, Zed, Factory, Xiaomi MiMo and plugins' accounts can be added and switched\n%s", s, usage)
	}
	if len(args) > 1 && args[1] == "project" {
		if len(args) != 5 {
			return fmt.Errorf("%s", usage)
		}
		if err := notFlag(args[4], "a project id"); err != nil {
			return err
		}
		id, err := agentID(args[2])
		if err != nil {
			return err
		}
		if err := provider.SetGoogleProject(id, args[3], args[4]); err != nil {
			return err
		}
		if strings.TrimSpace(args[4]) == "" {
			fmt.Println(green.Render("✓"), args[3], "no longer names a Google Cloud project")
		} else {
			fmt.Println(green.Render("✓"), args[3], "now uses Google Cloud project", args[4])
		}
		return nil
	}
	if len(args) > 1 && args[1] == "alias" {
		// a name of the user's own for an account (#1515): magpie's,
		// never written to the vendor's or plugin's sign-in
		if len(args) < 4 {
			return fmt.Errorf("%s", usage)
		}
		if !(len(args) == 5 && args[4] == "--clear") {
			for _, w := range args[4:] {
				if err := notFlag(w, "a name"); err != nil {
					return err
				}
			}
		}
		id, err := agentID(args[2])
		if err != nil {
			return err
		}
		user, err := accountNamed(id, args[3])
		if err != nil {
			return err
		}
		name := strings.Join(args[4:], " ")
		if name == "--clear" {
			name = ""
		}
		if len(args) == 4 {
			// no name: say what it is
			if a := provider.AccountNameOf(id, user); a != "" {
				fmt.Println(a)
			} else if s := provider.SeatNameOf(id, user); s != "" {
				fmt.Println(s, muted.Render("· the key plan this account stands in for; name it: magpie accounts alias "+args[2]+" "+args[3]+" <name>"))
			} else {
				fmt.Println(muted.Render(user + " has no name of its own · name it: magpie accounts alias " + args[2] + " " + args[3] + " <name>"))
			}
			return nil
		}
		if err := provider.SetAccountName(id, user, name); err != nil {
			return err
		}
		if name = provider.AccountNameOf(id, user); name == "" {
			fmt.Println(green.Render("✓"), user, "no longer has a name of its own")
		} else {
			fmt.Println(green.Render("✓"), user, "is now named", name)
		}
		return nil
	}
	if len(args) > 1 && args[1] == "switch-only" {
		return switchOnlyCmd(args[2:])
	}
	if len(args) > 1 && args[1] == "auto-switch" {
		return autoSwitchCmd(args[2:])
	}
	if len(args) > 1 && args[1] == "auto-continue" {
		return autoContinueCmd(args[2:])
	}
	if len(args) > 1 && args[1] == "apart" {
		return apartCmd(args[2:])
	}
	if len(args) > 1 && args[1] == "signin" {
		return appSignInCmd(args[2:])
	}
	if len(args) > 1 && args[1] == "import" {
		return importAccounts(args[2:])
	}
	if len(args) > 1 && args[1] == "export" {
		return exportAccounts(args[2:])
	}
	if len(args) > 1 && args[1] == "access-only" {
		return accessOnlyCmd(args[2:])
	}
	if len(args) > 1 && args[1] == "pi" {
		return piLoginCmd(args[2:])
	}
	if len(args) > 1 && args[1] == "refresh" {
		return refreshAccounts(len(args) > 2 && args[2] == "--json")
	}
	if len(args) > 1 && args[1] == "checkin" {
		return checkinWorkBuddy(len(args) > 2 && args[2] == "--json")
	}
	if len(args) > 1 && args[1] == "add" {
		// a Copilot account by GitHub's device code, on github.com or an
		// enterprise's <name>.ghe.com (#723)
		if len(args) >= 3 && strings.EqualFold(args[2], "copilot") {
			var host string
			switch {
			case len(args) == 5 && args[3] == "--host":
				host = args[4]
			case len(args) == 4 && strings.HasPrefix(args[3], "--host="):
				host = strings.TrimPrefix(args[3], "--host=")
			case len(args) != 3:
				return fmt.Errorf("usage: magpie accounts add copilot [--host <name>.ghe.com]")
			}
			h, err := provider.CopilotHost(host)
			if err != nil {
				return err
			}
			if h != "" {
				return addAccount("copilot:" + h)
			}
			return addAccount("copilot")
		}
		if len(args) != 3 {
			return fmt.Errorf("%s", usage)
		}
		id, err := agentID(args[2])
		if err != nil {
			return err
		}
		return addAccount(id)
	}
	if len(args) > 1 && (args[1] == "switch" || args[1] == "forget") {
		// a Copilot account's host, for a login on more than one (#1220)
		host, hasHost := "", false
		for i := 2; i < len(args); i++ {
			if v, ok := strings.CutPrefix(args[i], "--host="); ok {
				host, hasHost = v, true
				args = slices.Delete(slices.Clone(args), i, i+1)
				break
			}
			if args[i] == "--host" && i+1 < len(args) {
				host, hasHost = args[i+1], true
				args = slices.Delete(slices.Clone(args), i, i+2)
				break
			}
		}
		if len(args) != 4 {
			return fmt.Errorf("%s", usage)
		}
		id, err := agentID(args[2])
		if err != nil {
			return err
		}
		if id == "antigravity" && args[1] == "switch" {
			if id, err = antigravitySwitched(); err != nil {
				return err
			}
		}
		if hasHost {
			if id != "copilot" {
				return fmt.Errorf("--host names a Copilot account's host\n%s", usage)
			}
			h, err := provider.CopilotHost(host)
			if err != nil {
				return err
			}
			login, _, _ := strings.Cut(args[3], "@")
			args[3] = provider.CopilotAccountName(login, h)
		}
		over := false
		if args[1] == "switch" && strings.EqualFold(args[3], "next") {
			// the next account in order with room, or the one with the most
			// room left when every one is past its line
			if args[3], over, err = provider.NextInOrder(context.Background(), id); err != nil {
				return err
			}
		} else if args[3], err = accountNamed(id, args[3]); err != nil {
			return err
		}
		who := shownAccount(id, args[3]) // by the name the user gave it
		if over {
			fmt.Println(muted.Render("every other account is past its line; " + who + " has the most room left"))
		}
		if args[1] == "forget" {
			moved, err := agent.Reseat(func() error { return provider.ForgetLogin(id, args[3]) })
			if err != nil {
				return err
			}
			fmt.Println(green.Render("✓"), "forgot", who)
			printMoved(moved)
			return nil
		}
		if err := provider.SwitchLogin(id, args[3]); err != nil {
			return err
		}
		provider.NoteReordered(id)
		// first now, so first for requests through magpie too: Smart
		// would keep them on the account renewing soonest (dugujie62)
		if moved, err := provider.MadeFirst(id); err != nil {
			return err
		} else if moved {
			fmt.Println(muted.Render("routing for " + id + " is now In order, so requests through magpie go to " + who + " first"))
		}
		if p, err := provider.Find(id); err == nil && p.SwitchOnly && switchesAgy(id) {
			fmt.Println(green.Render("✓"), "agy is now signed in as", who, muted.Render("· the Antigravity app takes it when it starts again"))
			return nil
		}
		if _, plug := provider.PluginOf(id); plug || id == "gemini" || id == "antigravity" || id == "copilot" {
			fmt.Println(green.Render("✓"), "magpie now uses", who, "for", id)
			if switchesAgy(id) {
				// magpie's order only: agy and the app keep their sign-in (#1762)
				pp, _ := provider.PluginOf(id)
				fmt.Println(" ", muted.Render("agy and the Antigravity app stay signed in as they are; to switch them too: magpie accounts switch-only "+pp.ID+" on"))
			}
			if sw := agySwitcher(); id == "antigravity" {
				if _, agy := provider.PluginOf(provider.PluginID(sw)); agy {
					// the withdrawn plugin's accounts: agy's are agy-cli's, or
					// agy-tui's
					fmt.Println(" ", muted.Render("agy keeps its own account; switch it with: magpie accounts switch "+sw+" <email>"))
				}
			}
			return nil
		}
		if id == "codex" && provider.CodexNoAccount != nil && provider.CodexNoAccount() {
			// Codex's provider takes no ChatGPT account: nothing running
			// goes by it, and nothing needs a restart
			fmt.Println(green.Render("✓"), id, "is now signed in as", who, muted.Render("· Codex's provider takes no ChatGPT account, so nothing needs restarting"))
			return nil
		}
		fmt.Println(green.Render("✓"), id, "is now signed in as", who, muted.Render("· sessions already running keep their account until restarted"))
		if id == "codex" {
			if was := provider.CodexDaemonStale(); was != "" {
				fmt.Println(" ", "Codex's background service is still signed in as", shownAccount(id, was)+"; restart it to use", who+":", provider.CodexDaemonRestart)
				fmt.Println(" ", muted.Render("running Codex sessions will be interrupted"))
			}
			if was := provider.CodexAppStale(); was != "" {
				fmt.Println(" ", "The Codex app is still signed in as", shownAccount(id, was)+", and shows its limits; quit it and open it again to use", who)
			}
		}
		return nil
	}
	which, asJSON := "", false
	for _, a := range args[1:] {
		switch strings.ToLower(a) {
		case "--json":
			asJSON = true
		case "grok", "copilot":
			which = strings.ToLower(a)
		default:
			id, err := agentID(a)
			if err != nil {
				return err
			}
			which = id
		}
	}
	ls := provider.Logins(which)
	rows := accountRows(ls, time.Now())
	agyLine := agySignInLine(which, rows)
	if asJSON {
		b, _ := json.MarshalIndent(rows, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	if len(ls) == 0 {
		if agyLine != "" {
			fmt.Println(agyLine)
		}
		fmt.Println(muted.Render("no accounts yet ·"), "add one: magpie accounts add <claude|codex|gemini|antigravity>")
		return nil
	}
	// an account named by the user, or for the key plan it stands in
	// for, by that name first (#1515)
	who := func(r accountRow) string {
		if r.Alias != "" {
			return r.Alias + " · " + r.User
		}
		return r.User
	}
	width := 0
	for _, r := range rows {
		width = max(width, lipgloss.Width(who(r)))
	}
	now := time.Now() // one instant for every window's reset time
	for _, r := range rows {
		mark := "  "
		switch {
		case r.Active:
			mark = green.Render("● ")
		case r.On:
			mark = muted.Render("○ ")
		}
		plan := ""
		if r.Plan != "" {
			plan = " · " + r.Plan
		}
		line := fmt.Sprintf("%s%-7s %s %s", mark, r.Agent, pad(who(r), width), muted.Render(fmt.Sprintf("%-8s", plan)))
		for _, w := range r.Windows {
			line += "  " + quotaCell(w, now)
		}
		if r.Balance != "" {
			line += "  " + balanceCell(r.Balance, r.Agent, r.User)
		}
		if r.Resets != nil {
			line += "  " + resetsCell(r.Resets, r.Agent, r.User)
		}
		if r.Lapsed != "" {
			line += "  " + muted.Render(r.Lapsed)
		} else if r.Error != "" {
			line += "  " + muted.Render(termsafe.Text(r.Error))
		}
		line += quotaReadingCell(r.AsOf, r.ReadAt, r.Windows)
		// a vendor's or plugin's words (a plan, a window's name or text,
		// a balance) can't drive the terminal; magpie's colours stay
		fmt.Println(termsafe.Frame(line))
	}
	if agyLine != "" {
		fmt.Println(agyLine)
	}
	fmt.Println(faint.Render("  ● signed in · ○ takes over when it runs out · add one: magpie accounts add <agent> · switch: magpie accounts switch <agent> <email>"))
	return nil
}

// switchesAgy is whether id is a plugin whose accounts agy's own sign-in can
// be switched to: agy-cli's or agy-tui's.
func switchesAgy(id string) bool {
	return id == provider.PluginID(provider.AgyCLIID) || id == provider.PluginID(provider.AgyTUIID)
}

// agySwitcher is the plugin whose accounts agy's sign-in is switched to:
// the one with Only switch agy's sign-in on, agy-cli with neither.
func agySwitcher() string {
	if s := provider.AgySwitcher(); s != "" {
		return s
	}
	return provider.AgyCLIID
}

// agySignInLine is, for Antigravity's accounts and those of the plugin that
// switches agy's sign-in (agySwitcher), the account
// agy and the Antigravity app are really signed in to (agyOn), and rows
// marked as it: magpie's list says only what magpie last did, and agy can
// have been signed in to another account since, outside magpie (#1762).
// The retired built-in's list serves nothing, so none of it is marked
// signed in. "" when there is nothing to say: Only switch agy's sign-in
// off, or the list's first is the one agy is on.
func agySignInLine(which string, rows []accountRow) string {
	agy := provider.PluginID(agySwitcher())
	retired := false
	if which == "antigravity" {
		id, err := provider.AntigravitySwitchesAs()
		retired = err != nil || id != "antigravity"
	}
	if which != agy && !retired {
		return ""
	}
	on, where, err := agyOn()
	if err != nil {
		return "  " + muted.Render(fmt.Sprintf("magpie couldn't read which account agy is signed in to (%s: %v)", where, err))
	}
	first := ""
	for i := range rows {
		email, _, _ := strings.Cut(rows[i].User, " · ")
		if rows[i].Active && first == "" {
			first = rows[i].User
		}
		if on != "" && which == agy {
			rows[i].Active = strings.EqualFold(strings.TrimSpace(email), on)
		} else if retired {
			rows[i].Active = false
		}
	}
	switch {
	case on == "":
		return ""
	case which == agy && first != "" && !strings.EqualFold(first, on):
		return "  " + bold.Render("!") + fmt.Sprintf(" agy and the Antigravity app are signed in to %s (%s), not %s: signed in outside magpie", shownAccount(agy, on), where, shownAccount(agy, first))
	case which == agy:
		return ""
	}
	return "  " + muted.Render(fmt.Sprintf("agy and the Antigravity app are signed in to %s (%s) · switch it: magpie accounts switch %s <email>", shownAccount(agy, on), where, agySwitcher()))
}

// antigravitySwitched is the subscription `magpie accounts switch
// antigravity` switches (provider.AntigravitySwitchesAs): agy-cli's, or
// agy-tui's, once the built-in is retired, whose list nothing reads (#1762),
// said so, so that an account is looked for, and refused, among that one's.
func antigravitySwitched() (string, error) {
	id, err := provider.AntigravitySwitchesAs()
	if err != nil || id == "antigravity" {
		return id, err
	}
	sw := agySwitcher()
	fmt.Println(muted.Render("Antigravity's accounts are " + sw + "'s: switching agy's sign-in (magpie accounts switch " + sw + " <email>)"))
	return id, nil
}

// agyOn is provider.AgyOn; tests stand in for agy's keyring.
var agyOn = provider.AgyOn

// accountRow is one account and its allowance, as `magpie accounts` shows it.
type accountRow struct {
	Agent   string      `json:"agent"`
	User    string      `json:"user"`
	Plan    string      `json:"plan,omitempty"`
	Active  bool        `json:"active"` // the agent is signed in to it
	On      bool        `json:"on"`     // in use: the active one, or next in line
	Windows []quotaSpan `json:"windows"`
	Error   string      `json:"error,omitempty"`
	Lapsed  string      `json:"lapsed,omitempty"` // its sign-in has to be made again
	AsOf    *time.Time  `json:"asOf,omitempty"`   // last reading when it couldn't be read now
	ReadAt  *time.Time  `json:"readAt,omitempty"` // when what is shown was read, when known
	// Resets are a Codex account's rate-limit resets, when it holds any.
	Resets *provider.ResetCredits `json:"resets,omitempty"`
	// Balance is what the account holds beside its windows, a ChatGPT
	// account's credits, when the vendor tells it.
	Balance string `json:"balance,omitempty"`
	// Alias is the account's name of the user's own, else Seat: the name
	// of the key plan whose card this account's stands in for (#1515).
	Alias string `json:"alias,omitempty"`
	Seat  string `json:"seat,omitempty"`
}

type quotaSpan = provider.QuotaSpan

// accountRows asks each agent's accounts for their allowance at once, all
// of them together: nothing shows until the last has answered. What was
// asked less than a minute ago comes from magpie's cache.
func accountRows(ls []provider.Login, now time.Time) []accountRow {
	// the user asking, read even when allowances are read only when asked
	ctx, cancel := context.WithTimeout(provider.Together(provider.Asked(context.Background())), 15*time.Second)
	defer cancel()
	usage := map[string]map[string]provider.SubscriptionQuota{}
	seen := map[string]bool{}
	provider.AskClaudeUsage()
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, l := range ls {
		if seen[l.Agent] {
			continue
		}
		seen[l.Agent] = true
		wg.Add(1)
		go func(agent string) {
			defer wg.Done()
			u := provider.LoginUsageShown(ctx, agent)
			mu.Lock()
			usage[agent] = u
			mu.Unlock()
		}(l.Agent)
	}
	wg.Wait()
	rows := []accountRow{}
	for _, l := range ls {
		r := accountRow{Agent: l.Agent, User: l.User, Plan: l.Plan, Active: l.Active, On: l.On, Windows: []quotaSpan{}, Lapsed: l.Lapsed}
		r.Seat = provider.SeatNameOf(l.Agent, l.User)
		r.Alias = provider.AccountAlias(l.Agent, l.User, r.Seat)
		read := false
		for user, q := range usage[l.Agent] {
			if !strings.EqualFold(user, l.User) {
				continue
			}
			read = true
			// a Claude or Codex account's plan as its reading says, as the
			// GUI names it: Codex's sign-in says the plan it was signed in
			// on, not one upgraded since (CoderMaurice on X); a ChatGPT API
			// account's reading is its Codex twin's, the plan's now too
			// (tmr11235 on X)
			if r.Plan == "" || q.Plan != "" && q.Error == "" && (l.Agent == "claude" || l.Agent == "codex" || l.Agent == provider.ChatGPTAPIID) {
				r.Plan = cmp.Or(q.Plan, r.Plan)
			}
			r.Error, r.Resets, r.AsOf, r.ReadAt, r.Balance = q.Error, q.Resets, q.AsOf, q.ReadAt, q.Balance
			if provider.UsageNotAsked(q) || q.Error == provider.ErrUsageNotOn {
				// agy-cli's or agy-tui's, read when asked: how to ask (agy_asked.go)
				r.Error = provider.UsageUnread(l.Agent)
			}
			// a pool's own windows stand in for the models' drawing on it,
			// as the usage page shows them
			for _, w := range provider.PooledWindows(q.Windows) {
				s := quotaSpan{Name: w.Name, Used: w.Used, Remaining: max(0, 100-w.Used), ResetsAt: w.ResetsAt, NotReadSince: w.NotReadSince, Display: w.Display, Text: w.Text, Pool: w.Pool, Unit: w.Unit, Balance: w.Balance, BalanceText: w.BalanceText}
				if s.ResetsAt == nil && w.ResetSecs > 0 {
					t := now.Add(time.Duration(w.ResetSecs) * time.Second)
					s.ResetsAt = &t
				}
				r.Windows = append(r.Windows, s)
			}
		}
		if !read {
			// no reading, as no one is asked for: say why (#1762)
			r.Error = provider.UsageUnread(l.Agent)
		}
		rows = append(rows, r)
	}
	return rows
}

// quotaCell is one window in a line as of now: "5h 42% ↻2h13m 14:13".
func quotaCell(w quotaSpan, now time.Time) string {
	name := strings.NewReplacer(" hours", "h", " hour", "h", " days", "d", " day", "d", " · ", " ").Replace(w.Name)
	if w.Unlimited {
		// no cap is not 0% of one: a remote magpie's gateway key held to
		// no limit (#1547) read "Limit 0%"
		return name + " unlimited"
	}
	if w.NotReadSince != nil {
		// started again since the reading kept for it: unknown, not 0%
		// (plugins#1923)
		return name + " " + muted.Render("reset "+w.NotReadSince.Local().Format("Jan 2 15:04")+", not read since")
	}
	cell := fmt.Sprintf("%s %.0f%%", name, w.Used)
	if w.Balance != nil {
		// a wallet tells what is left, never a share (#3950)
		cell = name + " " + provider.WalletText(*w.Balance, w.Unit, w.BalanceText)
	} else if w.Text {
		// a row of text alone has no share to tell
		cell = name + " " + w.Display
	} else if c := (provider.QuotaWindow{Display: w.Display, Amount: w.Amount, Limit: w.Limit, Unit: w.Unit}).Count(false); c != "" {
		// the window's own count, as the card says it: a ChatGPT seat's
		// spend limit "12.34 / 100 USD" (#8431)
		cell += " (" + c + ")"
	}
	if w.ResetsAt != nil {
		if !w.ResetsAt.After(now) {
			cell += muted.Render(" · reset time passed " + w.ResetsAt.Local().Format("Jan 2 15:04"))
		} else {
			cell += muted.Render(" ↻" + untilShort(w.ResetsAt.Sub(now)) + " " + provider.ResetClock(*w.ResetsAt, now))
		}
	}
	return cell
}

// quotaReadingCell says when a line was read: "as of … (cached)" for a
// reading kept in place of one that failed, "read 12m ago" for one a
// cache handed back (a Claude account's waits for Claude Code to tell it
// again), nothing for one just read.
func quotaReadingCell(at, readAt *time.Time, ws []quotaSpan) string {
	if at == nil {
		if readAt != nil && time.Since(*readAt) >= 2*time.Minute {
			return "  " + muted.Render("read "+ago(*readAt))
		}
		return ""
	}
	cell := "  " + muted.Render("as of "+at.Local().Format("Jan 2 15:04")+" (cached)")
	if slices.ContainsFunc(ws, func(w quotaSpan) bool {
		return w.NotReadSince != nil || w.ResetsAt != nil && !w.ResetsAt.After(time.Now())
	}) {
		cell += muted.Render(" · expired window; current allowance unknown")
	}
	return cell
}

// untilShort is a time left as "45m", "2h13m" or "3d4h".
func untilShort(d time.Duration) string {
	switch {
	case d <= 0:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh%dm", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%dd%dh", int(d.Hours())/24, int(d.Hours())%24)
}

// signInRisks are what is said before a sign-in to a subscription whose
// vendor may suspend an account used from another agent, as the window's
// risk step says it.
var signInRisks = map[string]string{"antigravity": provider.AntigravityRisk, "agy-cli": provider.AntigravityRisk, "agy-tui": provider.AntigravityRisk,
	"claude": provider.ClaudeRisk, "workbuddy": provider.WorkBuddyRisk, "workbuddy-ai": provider.WorkBuddyRisk,
	"zcode": provider.ZCodeRisk}

// askRisk says id's risk, if it has one, and asks before signing in: magpie's
// own for a subscription it warns about, else the one a plugin's package
// declares for its provider (provider.PluginSignInRisk, #9171), which can
// add a warning but never take magpie's away.
func askRisk(id string) error {
	risk := signInRisks[id]
	if risk == "" {
		risk = provider.PluginSignInRisk(id)
	}
	if risk == "" {
		return nil
	}
	fmt.Println(bold.Render("!"), risk)
	fmt.Print("Sign in anyway? [y/N] ")
	var yes string
	fmt.Scanln(&yes)
	if !strings.EqualFold(strings.TrimSpace(yes), "y") && !strings.EqualFold(strings.TrimSpace(yes), "yes") {
		return fmt.Errorf("sign-in canceled")
	}
	return nil
}

// agyTUI adds agy-tui's plugin and signs in to it; tests stand in for it.
var agyTUI = struct {
	installed func() bool
	add       func(ctx context.Context) error
	login     func(ctx context.Context, id, method string) error
}{
	installed: func() bool {
		for _, e := range plugin.Load().Plugins {
			if plugin.Name(e.Spec) == provider.AgyTUIPackage {
				return true
			}
		}
		return false
	},
	add: func(ctx context.Context) error {
		if !plugin.HasBun() {
			fmt.Println(muted.Render("Downloading Bun " + plugin.BunInUse() + ", which plugins run on…"))
		}
		if _, err := addChecked(ctx, provider.AgyTUIPackage, false); err != nil {
			return err
		}
		provider.HandOver(ctx, false)
		return nil
	},
	login: pluginLogin,
}

// addAntigravity signs in to Antigravity through agy-tui's plugin, the
// only one magpie suggests for it now that the built-in and the plugin
// before are withdrawn and agy-cli isn't on npm (the owner, 12-11: 只建议
// 用 agy-tui), adding the plugin first when it isn't here (#7828: the
// account card sent a personal Google account here, and the sign-in looked
// for a plugin of the old id). agy-cli's accounts are left as they are.
func addAntigravity(ctx context.Context) error {
	if !agyTUI.installed() {
		fmt.Println(muted.Render("Adding " + provider.AgyTUIPackage + ", which Antigravity is signed in to through…"))
		if err := agyTUI.add(ctx); err != nil {
			return fmt.Errorf("adding %s: %w", provider.AgyTUIPackage, err)
		}
	}
	return agyTUI.login(ctx, provider.AgyTUIID, "")
}

// addAccount signs in to one more subscription in the browser, the way the
// window's "Add account" does.
func addAccount(agentID string) error {
	if err := askRisk(agentID); err != nil {
		return err
	}
	if agentID == "antigravity" {
		return addAntigravity(context.Background())
	}
	if _, plug := provider.PluginOf(agentID); plug || provider.PluginServes(agentID) {
		return pluginLogin(context.Background(), agentID, "")
	}
	if p, _ := claudeCode.downloaded(); agentID == "claude" && runtime.GOOS != "windows" && claudeCode.own() == "" && p == "" && !claudecode.DownloadOff() {
		// a server or container: the sign-in runs Claude Code, which it
		// has none of; downloading it is offered, and asked (Jorben).
		// Not on Windows, where one in WSL may be the one signed in with.
		fmt.Println(amber.Render("!"), "Claude Code isn't installed here: magpie signs in to Claude, and answers its requests, through it")
		if err := installClaudeCode(false); err != nil {
			return err
		}
	}
	st, err := provider.StartSignIn(agentID)
	if err != nil {
		return err
	}
	if st.State == "installing" {
		fmt.Printf("Installing %s, which %s is used through…\n", st.Installing, agentID)
		for st.State == "installing" {
			time.Sleep(500 * time.Millisecond)
			st, _ = provider.SignInStatus(st.ID)
		}
		if st.State != "waiting" {
			return fmt.Errorf("sign-in didn't finish: %s", st.Error)
		}
	}
	linkOnly := settings.Shared().SignInLinkOnly
	if linkOnly {
		// the user keeps sign-in pages to a browser of their own
		fmt.Println("Open this link in the browser you sign in with:")
	} else {
		fmt.Println("Finish signing in in your browser. If it didn't open, go to:")
	}
	fmt.Println(faint.Render(st.URL))
	if st.Code != "" {
		fmt.Println("and confirm the code", st.Code)
	}
	if !linkOnly {
		openInBrowser(st.URL)
	}
	ctx, stop := interruptContext()
	defer stop()
	if st.PasteCallback || st.PasteCode {
		switch {
		case st.PasteCode:
			fmt.Println("Paste the code the page shows here and press Enter:")
		case st.CallbackBlocked == "reserved":
			// the port ChatGPT comes back to can't be had (#1782)
			fmt.Println(amber.Render("!"), fmt.Sprintf("Windows keeps port %d, where the sign-in comes back, for Hyper-V, WSL or Docker, so the page the browser ends on won't load. Paste its whole address here and press Enter:", st.CallbackPort))
		case st.CallbackBlocked != "":
			fmt.Println(amber.Render("!"), fmt.Sprintf("Another program has port %d, where the sign-in comes back, so the page the browser ends on won't finish it. Paste its whole address here and press Enter:", st.CallbackPort))
		default:
			fmt.Println("If the page the browser ends on won't load (magpie on a server or in Docker), paste its whole address here and press Enter:")
		}
		id := st.ID
		go func() {
			lines := bufio.NewScanner(os.Stdin)
			for lines.Scan() {
				if current, ok := provider.SignInStatus(id); !ok || current.State != "waiting" {
					return
				}
				if err := provider.SubmitSignInCallback(id, lines.Text()); err != nil {
					fmt.Println(err)
					continue
				}
				return
			}
		}()
	}
	st, err = provider.WaitSignIn(ctx, st.ID)
	if err != nil {
		return err
	}
	switch st.State {
	case "done":
		defer sayStillOff(agentID)
		who := shownAccount(agentID, st.User) // the hint keeps the account, as typed
		if st.Again {
			fmt.Println(green.Render("✓"), who, "is already listed — its sign-in was renewed")
		} else if st.Using {
			fmt.Println(green.Render("✓"), agentID, "is signed in as", who)
		} else if strings.HasPrefix(agentID, "copilot") {
			fmt.Println(green.Render("✓"), "added", who, muted.Render("· with the other Copilot accounts in magpie's window"))
		} else {
			fmt.Println(green.Render("✓"), "added", who, muted.Render("· use it: magpie accounts switch "+agentID+" "+st.User))
		}
		return nil
	case "failed":
		return fmt.Errorf("sign-in didn't finish: %s", st.Error)
	}
	return fmt.Errorf("sign-in canceled")
}

// importUsage is how `magpie accounts import` is run.
const importUsage = "usage: magpie accounts import <codex|claude|antigravity|factory|<plugin>> <file>... [--yes] | magpie accounts import codex <file>... --access-only [--yes] | magpie accounts import <codex|claude> <file>... [--proxy <proxy>] [--email <email> --workspace <workspace>] [--yes]"

// importAccounts: `magpie accounts import <agent> <file>... [--yes]` brings
// in accounts from other tools' files, as the window's "Import accounts from
// a file…" does (#1453): Codex's auth.json, codexbar's config.json, and
// Cockpit Tools', CLIProxyAPI's and Sub2API's exports for ChatGPT; Claude
// Code's .credentials.json, claude-swap's export (cswap --export) and
// CLIProxyAPI's for Claude; Antigravity Cockpit's, Antigravity Manager's
// and CLIProxyAPI's for Antigravity (Factory's API keys go to its plugin,
// with accounts add factory). The files are only
// read. What importing does to the tool the file came from is said first,
// and nothing is imported until that is agreed to (--yes agrees).
func importAccounts(args []string) error {
	yes, accessOnly := false, false
	var rest []string
	// --proxy: this import's alone (xjdata on X); --email and
	// --workspace: the one account it may update
	var proxy, email, workspace *string
	for i := 0; i < len(args); i++ {
		a := args[i]
		flag, val, inline := strings.Cut(a, "=")
		var to **string
		switch flag {
		case "--proxy":
			to = &proxy
		case "--email":
			to = &email
		case "--workspace":
			to = &workspace
		}
		if to != nil {
			if !inline {
				if i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") {
					return fmt.Errorf("%s needs a value\n%s", flag, importUsage)
				}
				i++
				val = args[i]
			}
			*to = &val
			continue
		}
		switch a {
		case "--yes", "-y":
			yes = true
		case "--access-only":
			accessOnly = true
		default:
			rest = append(rest, a)
		}
	}
	if len(rest) < 2 {
		return fmt.Errorf("%s", importUsage)
	}
	var target *provider.ImportTarget
	if email != nil || workspace != nil {
		if email == nil || workspace == nil {
			return fmt.Errorf("--email and --workspace name the account to update together\n%s", importUsage)
		}
		target = &provider.ImportTarget{Email: *email, Workspace: *workspace}
	}
	var id string
	switch strings.ToLower(rest[0]) {
	case "codex", "chatgpt":
		id = "codex"
	case "claude", "cc":
		id = "claude"
	case "antigravity", "ag":
		id = "antigravity"
	case "factory", "droid":
		return fmt.Errorf("Factory runs on its plugin now: add the key with magpie accounts add factory")
	default:
		// a plugin's subscription whose plugin reads such files itself
		// (auth.import): WorkBuddy's sign-in file (marchen_cc on X)
		if provider.PluginImportable(rest[0]) {
			id = rest[0]
			break
		}
		return fmt.Errorf("%q: accounts can be imported for codex, claude, antigravity, factory and plugins that take a file\n%s", rest[0], importUsage)
	}
	if accessOnly && id != "codex" {
		return fmt.Errorf("only ChatGPT accounts can be kept access token only\n%s", importUsage)
	}
	if (proxy != nil || target != nil) && id != "codex" && id != "claude" {
		return fmt.Errorf("--proxy, --email and --workspace are for codex and claude only\n%s", importUsage)
	}
	paths := rest[1:]
	files := make([]string, len(paths))
	for i, p := range paths {
		// a file that can't be read stops the import: what it holds isn't
		// known, so it isn't taken for a file with nothing in it
		st, err := os.Stat(p)
		if err != nil {
			return err
		}
		if st.Size() > 4<<20 {
			return fmt.Errorf("%s is too big to be an export", p)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		files[i] = string(b)
	}
	var say []string
	switch {
	case accessOnly:
		say = []string{"Each account is kept with the access token the file has, and magpie never renews its sign-in: the tool it came from (Codex CLI on another computer, codexbar, CLIProxyAPI) stays signed in.",
			"When its access token runs out (about ten days after that sign-in was last renewed), magpie stops using the account until it is imported again.",
			"The files are only read, never changed."}
	case id == "codex":
		say = []string{"Each account's sign-in is refreshed with ChatGPT before it is added, as signing in does.",
			"That spends the file's sign-in: the tool it came from (Codex CLI on another computer, codexbar, Cockpit Tools, CLIProxyAPI) is signed out of that account and has to sign in again. From then on the account is magpie's.",
			"The files are only read, never changed. An account magpie holds already is left as it is."}
	case id == "claude":
		say = []string{provider.ClaudeRisk,
			"Each account is kept as the file has it. Claude Code renews its sign-in the first time it uses it, and the file's copy then stops working: the tool it came from has to sign in again.",
			"The files are only read, never changed."}
	case id == "antigravity":
		say = []string{provider.AntigravityRisk, "Each account's sign-in is refreshed with Google before it is added."}
	default:
		if pp, ok := provider.PluginOf(id); ok && pp.ImportFrom != "" {
			say = []string{pp.ImportFrom}
		}
		if id == "agy-cli" {
			say = append([]string{provider.AntigravityRisk}, say...)
		}
	}
	for _, s := range say {
		fmt.Println(bold.Render("!"), s)
	}
	if !yes {
		fmt.Print("Import? [y/N] ")
		var answer string
		fmt.Scanln(&answer)
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
			return fmt.Errorf("import canceled")
		}
	}
	ctx, stop := interruptContext()
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	var res []provider.ImportedAccount
	var err error
	switch id {
	case "codex", "claude":
		res, err = provider.ImportLoginsWith(ctx, id, files, provider.ImportOptions{AccessOnly: accessOnly, Proxy: proxy, Target: target})
	case "antigravity":
		res, err = provider.ImportGoogleAccounts(ctx, id, files)
	default:
		res, err = provider.ImportPluginFiles(ctx, id, files)
	}
	if err != nil {
		if len(paths) == 1 {
			return fmt.Errorf("%s: %w", paths[0], err)
		}
		return err
	}
	took := 0
	for _, r := range res {
		who := shownAccount(id, r.User)
		if r.File > 0 && r.File <= len(paths) {
			who = paths[r.File-1]
		}
		switch r.Status {
		case "added":
			took++
			plan := ""
			if r.Plan != "" {
				plan = " · " + r.Plan
			}
			fmt.Println(green.Render("✓"), "added", who+plan)
		case "updated":
			took++
			fmt.Println(green.Render("✓"), who, muted.Render("· in magpie already, now with this sign-in"))
		case "exists":
			took++
			why := "in magpie already with this sign-in, left as it is"
			if r.Error != "" {
				why = r.Error
			}
			fmt.Println(muted.Render("="), who, muted.Render("· "+why))
		default:
			fmt.Println(bold.Render("✗"), who+":", termsafe.Text(r.Error))
		}
	}
	if took == 0 {
		return fmt.Errorf("nothing imported")
	}
	fmt.Println(faint.Render("  see them: magpie accounts " + id))
	return nil
}

// exportUsage is how `magpie accounts export` is run.
const exportUsage = "usage: magpie accounts export <codex|claude> [<email>...] [--format sub2api|cliproxyapi] [--to <folder>] [--yes]"

// exportAccounts: `magpie accounts export`, the accounts as a file magpie,
// Sub2API or CLIProxyAPI imports. The file is written 0600 into a folder
// (the current one unless --to), never over a file there; its tokens are
// never printed.
func exportAccounts(args []string) error {
	yes, format, to := false, provider.ExportSub2API, "."
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--yes" || a == "-y":
			yes = true
		case a == "--format" || a == "--to":
			if i+1 >= len(args) {
				return fmt.Errorf("%s needs a value\n%s", a, exportUsage)
			}
			i++
			if a == "--to" {
				to = args[i]
			} else {
				format = strings.ToLower(args[i])
			}
		case strings.HasPrefix(a, "--format="):
			format = strings.ToLower(strings.TrimPrefix(a, "--format="))
		case strings.HasPrefix(a, "--to="):
			to = strings.TrimPrefix(a, "--to=")
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("%s: no such flag\n%s", a, exportUsage)
		default:
			rest = append(rest, a)
		}
	}
	if format == "cpa" || format == "cliproxy" {
		format = provider.ExportCLIProxy
	}
	if len(rest) < 1 {
		return fmt.Errorf("%s", exportUsage)
	}
	var id string
	switch strings.ToLower(rest[0]) {
	case "codex", "chatgpt":
		id = "codex"
	case "claude", "cc":
		id = "claude"
	default:
		return fmt.Errorf("%q: accounts can be exported for codex and claude\n%s", rest[0], exportUsage)
	}
	if format != provider.ExportSub2API && format != provider.ExportCLIProxy {
		return fmt.Errorf("%q: the format is sub2api or cliproxyapi\n%s", format, exportUsage)
	}
	// the names are the accounts', as the other account commands take them
	var users []string
	for _, u := range rest[1:] {
		user, err := accountNamed(id, u)
		if err != nil {
			return err
		}
		users = append(users, user)
	}
	fmt.Println(bold.Render("!"), provider.ExportRisk)
	if !yes {
		fmt.Print("Export? [y/N] ")
		var answer string
		fmt.Scanln(&answer)
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
			return fmt.Errorf("export canceled")
		}
	}
	res, err := provider.ExportLogins(id, format, users)
	for _, s := range res.Skipped {
		fmt.Println(bold.Render("✗"), shownAccount(id, s.User)+":", s.Error)
	}
	if err != nil {
		return err
	}
	paths, err := provider.WriteExport(res, to)
	for _, p := range paths {
		fmt.Println(green.Render("✓"), "wrote", p, muted.Render("(readable by you only)"))
	}
	if err != nil {
		return err
	}
	shown := make([]string, len(res.Accounts))
	for i, a := range res.Accounts {
		shown[i] = shownAccount(id, a)
	}
	fmt.Println(faint.Render(fmt.Sprintf("  %d account(s): %s", len(res.Accounts), strings.Join(shown, ", "))))
	return nil
}

// openInBrowser opens url in the user's browser. It is a variable so the
// tests can have it go nowhere without starting a program (noBrowser).
var openInBrowser = openURLInBrowser

// appLink hands an app's import link over once something here opens it
// (agent.OpenAppLink); tests stand in for the system's answer.
var appLink = agent.OpenAppLink

func openURLInBrowser(url string) {
	// the link is printed beside it, to open by hand when this fails (#2043)
	if err := proc.OpenBrowser(url); err != nil {
		fmt.Fprintln(os.Stderr, "magpie couldn't open the browser:", err)
	}
}

// refreshAccounts: `magpie accounts refresh` renews the sign-in of every
// saved ChatGPT account, and every saved Claude account, on or off (Claude
// Code's /usage run in its own directory), the agent isn't signed in to
// now — what the gateway does every eight days, for a magpie that isn't
// left running (cron, launchd). A sign-in the vendor refuses is marked as
// needing a new one.
func refreshAccounts(asJSON bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	rs := provider.RenewLogins(ctx, 0)
	if asJSON {
		b, _ := json.MarshalIndent(rs, "", "  ")
		fmt.Println(string(b))
	}
	failed := 0
	for _, r := range rs {
		if r.Err != "" {
			failed++
		}
		if asJSON {
			continue
		}
		switch {
		case r.Renewed:
			fmt.Println(green.Render("✓"), r.Agent, shownAccount(r.Agent, r.User), muted.Render("renewed"))
		default:
			fmt.Println(muted.Render("✗"), r.Agent, shownAccount(r.Agent, r.User), muted.Render(termsafe.Text(r.Err)))
		}
	}
	if !asJSON && len(rs) == 0 {
		fmt.Println(muted.Render("no saved Claude or ChatGPT accounts besides the ones the agents are signed in to"))
	}
	if !asJSON {
		for _, a := range []string{"claude", "codex"} {
			for _, l := range provider.Logins(a) {
				if l.Active {
					fmt.Println(muted.Render("·"), a, shownAccount(a, l.User), muted.Render("signed in now · "+a+" renews it itself"))
				}
			}
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d accounts couldn't be renewed", failed, len(rs))
	}
	return nil
}

// checkinWorkBuddy: `magpie accounts checkin` — WorkBuddy's daily check-in
// (签到) for each WorkBuddy (China) account not in yet today, and Trae CN's
// (每日签到) for each Trae CN account, and MiniMax Code's for each MiniMax
// Code account, and Qoder's daily credits for each Qoder account, and each
// plugin's own check-in (auth.checkin) for its accounts, now, and how each
// stands. The
// settings do it on their own once a day.
func checkinWorkBuddy(asJSON bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	// what the user left out of Check in all stays out (#9907)
	rs := checkinAll(provider.ForCheckinAll(ctx))
	if rs == nil {
		rs = []provider.WorkBuddyCheckin{}
	}
	if asJSON {
		b, _ := json.MarshalIndent(rs, "", "  ")
		fmt.Println(string(b))
	}
	failed := 0
	for _, r := range rs {
		if r.Outcome == provider.CheckinFailed {
			failed++
		}
		if asJSON {
			continue
		}
		if r.Name != "" {
			r.User = r.Name + " (" + r.User + ")" // by the name the user gave it
		}
		switch r.By {
		case "trae":
			r.User = "Trae CN " + r.User
		case "minimax":
			r.User = "MiniMax Code " + r.User
		case "qoder":
			r.User = "Qoder " + r.User
		default:
			if r.Vendor != "" {
				r.User = strings.TrimSpace(r.Vendor + " " + r.User)
			}
		}
		// an answer that may be the vendor's day before: asked again
		// later (#3326)
		later := ""
		if r.Again {
			later = " · magpie asks again later"
			if r.Outcome == provider.CheckinDone {
				fmt.Println(muted.Render("·"), r.User, muted.Render("says already checked in · its day may not have turned"+later))
				continue
			}
		}
		switch r.Outcome {
		case provider.CheckinClaimed, provider.CheckinDone:
			line := fmt.Sprint(green.Render("✓"), " ", r.User, " checked in today")
			if r.Credit > 0 {
				line += fmt.Sprintf(" +%g", r.Credit)
			}
			if r.Streak > 0 {
				line += muted.Render(fmt.Sprintf(" · a %d-day streak", r.Streak))
			}
			if r.Outcome == provider.CheckinDone || !r.Asked {
				line += muted.Render(" · already")
			}
			fmt.Println(line)
		// why, in the vendor's or plugin's words, beside the label: a bare
		// "no check-in event now" left the user guessing (plugins#304)
		case provider.CheckinIneligible:
			fmt.Println(muted.Render("·"), r.User, muted.Render("not eligible for the check-in"+checkinWhy(r.Msg)+later))
		case provider.CheckinInactive:
			fmt.Println(muted.Render("·"), r.User, muted.Render("no check-in event now"+checkinWhy(r.Msg)+later))
		case provider.CheckinCaptcha:
			fmt.Println(muted.Render("·"), r.User, muted.Render(captchaWords(r)))
		case provider.CheckinActionRequired:
			// something to claim only the user can finish on the vendor's
			// page; what and where in the plugin's words (#9960)
			fmt.Println(muted.Render("·"), r.User, muted.Render("needs your action"+checkinWhy(r.Msg)))
		case provider.CheckinOwnApp:
			// Trae CN's 9074 (#808): Trae CN refused the claim (#1920);
			// WorkBuddy's check-in answered 401 while the sign-in works
			if r.By == "trae" {
				fmt.Println(muted.Render("·"), r.User, muted.Render(provider.TraeRefusedWords))
				break
			}
			name := r.Vendor
			if r.By == "" {
				name = "WorkBuddy"
			}
			fmt.Println(muted.Render("·"), r.User, muted.Render(name+" only gives check-in credits to its own app; check in in the "+name+" app"))
		default:
			fmt.Println(muted.Render("✗"), r.User, muted.Render(termsafe.Text(r.Msg)))
		}
	}
	if !asJSON && len(rs) == 0 {
		fmt.Println(muted.Render("no WorkBuddy (China), Trae CN, MiniMax Code or Qoder account is signed in"))
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d accounts couldn't check in", failed, len(rs))
	}
	return nil
}

// checkinAll checks in every account that has a daily check-in: the
// built-ins' and each plugin's; a test's seam.
var checkinAll = func(ctx context.Context) []provider.WorkBuddyCheckin {
	rs := append(provider.CheckInWorkBuddy(ctx), provider.CheckInTrae(ctx)...)
	rs = append(rs, provider.CheckInMiniMax(ctx)...)
	rs = append(rs, provider.CheckInQoder(ctx)...)
	return append(rs, provider.CheckInPlugins(ctx)...)
}

// captchaWords is a captcha the vendor asks for. A plugin's message says
// where to answer it and stands for "in its own app" (plugins#2220:
// raccoon names its client, its web page and the day's deadline); a
// relay's is the site's refusal and follows the sentence.
func captchaWords(r provider.WorkBuddyCheckin) string {
	where := ": check in in its own app"
	if strings.HasPrefix(r.By, "plugin:") && checkinWhy(r.Msg) != "" {
		where = ""
	}
	return "asks for a captcha" + where + checkinWhy(r.Msg)
}

// checkinWhy is why a check-in had nothing to claim, in the vendor's or
// plugin's own words, set after its label (plugins#304); empty without.
func checkinWhy(msg string) string {
	if msg = strings.TrimSpace(termsafe.Text(msg)); msg != "" {
		return " · " + msg
	}
	return ""
}

// accountNamed is the saved account of agent that user names: its name as
// magpie lists it ("a@b.com · Team"), the email alone when only one of the
// agent's accounts has it, or the name the user gave it (alias), when that
// is one account's and no other's email (provider.AccountByName).
func accountNamed(agent, user string) (string, error) {
	user = strings.TrimSpace(user)
	if agent == "copilot" {
		// "mona@github.com" is github.com's mona, named "mona"
		if login, host, ok := strings.Cut(user, "@"); ok {
			if h, err := provider.CopilotHost(host); err == nil {
				user = provider.CopilotAccountName(login, h)
			}
		}
	}
	ls := provider.Logins(agent)
	users := make([]string, 0, len(ls))
	for _, l := range ls {
		users = append(users, l.User)
	}
	if u, err := provider.AccountByName(agent, users, user); err != nil || u != "" {
		return u, err
	}
	var names, same []string
	for _, l := range ls {
		if strings.EqualFold(l.User, user) {
			return l.User, nil
		}
		names = append(names, l.User)
		if email, _, _ := strings.Cut(l.User, " · "); strings.EqualFold(strings.TrimSpace(email), user) {
			same = append(same, l.User)
		} else if login, _, _ := strings.Cut(l.User, "@"); agent == "copilot" && strings.EqualFold(login, user) {
			// a Copilot login alone names its one account on an
			// enterprise's host (#1220)
			same = append(same, l.User)
		}
	}
	switch {
	case len(same) == 1:
		return same[0], nil
	case len(same) > 1 && agent == "copilot":
		return "", fmt.Errorf("copilot has %d accounts of %s: %q — name one in full (<login>@<name>.ghe.com) or add --host <name>.ghe.com", len(same), user, same)
	case len(same) > 1:
		return "", fmt.Errorf("%s has %d accounts of %s: %q — name one in full", agent, len(same), user, same)
	case len(names) == 0:
		return "", fmt.Errorf("no saved %s accounts · add one: magpie accounts add %s", agent, agent)
	}
	return "", fmt.Errorf("no saved %s account %q · its accounts: %q", agent, user, names)
}

// shownAccount is the account user of id (an agent's or a provider's) as
// a message names it: by the name the user gave it, the account itself
// beside it, as a command takes either ("work (a@b.com)"); user alone
// when it has none (quentin_hsu on X).
func shownAccount(id, user string) string {
	if n := provider.AccountLabelOf(id, user); n != "" && n != user {
		return n + " (" + user + ")"
	}
	return user
}

// accessOnlyCmd is `magpie accounts access-only codex <email> [on|off]`:
// a saved ChatGPT account kept access token only (EastonXvii on X), so
// magpie never renews its sign-in and another computer signed in to it
// stays signed in. With no on or off it says which it is.
func accessOnlyCmd(args []string) error {
	const usage = "usage: magpie accounts access-only codex <email> [on|off]"
	if len(args) < 2 || len(args) > 3 || !strings.EqualFold(args[0], "codex") {
		return fmt.Errorf("%s", usage)
	}
	user, err := accountNamed("codex", args[1])
	if err != nil {
		return err
	}
	if len(args) == 2 {
		for _, l := range provider.Logins("codex") {
			if l.User == user {
				if l.AccessOnly {
					fmt.Println("on · magpie uses its access token and never renews its sign-in")
				} else {
					fmt.Println("off · magpie renews its sign-in as it runs out")
				}
				return nil
			}
		}
		return fmt.Errorf("no saved codex account %q", user)
	}
	var on bool
	switch strings.ToLower(args[2]) {
	case "on":
		on = true
	case "off":
	default:
		return fmt.Errorf("%s", usage)
	}
	if err := provider.SetLoginAccessOnly("codex", user, on); err != nil {
		return err
	}
	who := shownAccount("codex", user)
	if on {
		fmt.Println(green.Render("✓"), who, "is kept access token only: magpie never renews its sign-in, and stops using it once its access token runs out")
	} else {
		fmt.Println(green.Render("✓"), "magpie renews", who+"'s sign-in again; the place it came from is signed out of it at the next renewal")
	}
	return nil
}

// piLoginCmd is `magpie accounts pi [<email>|next|off|auto [on|off]|pool [all|<email>...]]`:
// manages Pi's own ChatGPT login, automatic rotation when spent, and optional
// candidate pool (ErEbus on Discord).
func piLoginCmd(args []string) error {
	const usage = "usage: magpie accounts pi [<email>|next|off|auto [on|off]|pool [all|<email>...]]"
	cur, here := provider.PiLogin()
	if !here {
		return fmt.Errorf("Pi isn't set up on this computer")
	}
	if len(args) == 0 {
		if cur == "" {
			fmt.Println("Pi uses none of magpie's ChatGPT accounts")
		} else {
			fmt.Println(shownAccount("codex", cur))
		}
		if provider.PiAutoSwitchOn() {
			if pool := provider.PiPool(); len(pool) > 0 {
				shown := make([]string, len(pool))
				for i, u := range pool {
					shown[i] = shownAccount("codex", u)
				}
				fmt.Println("auto-switch: on · pool:", strings.Join(shown, ", "))
			} else {
				fmt.Println("auto-switch: on · pool: all available")
			}
		}
		return nil
	}
	switch strings.ToLower(args[0]) {
	case "auto":
		if len(args) > 2 {
			return fmt.Errorf("usage: magpie accounts pi auto [on|off]")
		}
		if len(args) == 1 {
			if provider.PiAutoSwitchOn() {
				fmt.Println("on")
			} else {
				fmt.Println("off")
			}
			return nil
		}
		var on bool
		switch strings.ToLower(args[1]) {
		case "on":
			on = true
		case "off":
			on = false
		default:
			return fmt.Errorf("usage: magpie accounts pi auto [on|off]")
		}
		if err := provider.SetPiAutoSwitch("codex", on); err != nil {
			return err
		}
		if on {
			fmt.Println(green.Render("✓"), "Pi's ChatGPT account now rotates automatically when spent")
		} else {
			fmt.Println(green.Render("✓"), "Pi's ChatGPT account automatic rotation is off")
		}
		return nil
	case "pool":
		if len(args) == 1 {
			if pool := provider.PiPool(); len(pool) > 0 {
				for _, u := range pool {
					fmt.Println(shownAccount("codex", u))
				}
			} else {
				fmt.Println("all available")
			}
			return nil
		}
		if len(args) == 2 && strings.EqualFold(args[1], "all") {
			if err := provider.SetPiPool("codex", nil); err != nil {
				return err
			}
			fmt.Println(green.Render("✓"), "Pi candidate pool reset to all available ChatGPT accounts")
			return nil
		}
		var users []string
		for _, raw := range args[1:] {
			u, err := accountNamed("codex", raw)
			if err != nil {
				return err
			}
			users = append(users, u)
		}
		if err := provider.SetPiPool("codex", users); err != nil {
			return err
		}
		fmt.Println(green.Render("✓"), "Pi candidate pool set to", strings.Join(users, ", "))
		return nil
	case "next":
		if len(args) > 1 {
			return fmt.Errorf("%s", usage)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		to, over, err := provider.NextPiInOrder(ctx)
		if err != nil {
			return err
		}
		if err := provider.SetPiLogin(to, true); err != nil {
			return err
		}
		note := "; Pi renews it, and Codex isn't switched to it meanwhile"
		if over {
			note = " (every candidate is past its line; picked the one with the most room)" + note
		}
		fmt.Println(green.Render("✓"), "Pi is signed in to", shownAccount("codex", to)+note)
		return nil
	case "off":
		if len(args) > 1 {
			return fmt.Errorf("%s", usage)
		}
		if cur == "" {
			return nil
		}
		if err := provider.SetPiLogin(cur, false); err != nil {
			return err
		}
		fmt.Println(green.Render("✓"), "Pi is signed out of", shownAccount("codex", cur))
		return nil
	}
	if len(args) > 1 {
		return fmt.Errorf("%s", usage)
	}
	user, err := accountNamed("codex", args[0])
	if err != nil {
		return err
	}
	if err := provider.SetPiLogin(user, true); err != nil {
		return err
	}
	fmt.Println(green.Render("✓"), "Pi is signed in to", shownAccount("codex", user)+"; Pi renews it, and Codex isn't switched to it meanwhile")
	return nil
}

// apartCmd is `magpie accounts apart claude [on|off]`: the Claude accounts
// kept apart from Claude Code's own sign-in, each in a directory of
// magpie's, ~/.claude never read, written or switched (#9811). With no on
// or off it says which it is.
func apartCmd(args []string) error {
	const usage = "usage: magpie accounts apart claude [on|off]"
	if len(args) < 1 || len(args) > 2 || strings.ToLower(args[0]) != "claude" {
		return fmt.Errorf("%s", usage)
	}
	if len(args) == 1 {
		if provider.ClaudeIsolated() {
			fmt.Println("on · every Claude account is magpie's own; Claude Code's sign-in on this computer is never read or switched")
		} else {
			fmt.Println("off · magpie reads Claude Code's sign-in and can switch it")
		}
		return nil
	}
	var on bool
	switch strings.ToLower(args[1]) {
	case "on":
		on = true
	case "off":
	default:
		return fmt.Errorf("%s", usage)
	}
	if err := provider.SetClaudeIsolated("claude", on); err != nil {
		return err
	}
	agent.SyncCatalog()
	if on {
		fmt.Println(green.Render("✓"), "every Claude account is magpie's own now; Claude Code's sign-in on this computer is left alone. The account it is signed in to needs signing in again in magpie: magpie accounts add claude")
	} else {
		fmt.Println(green.Render("✓"), "magpie reads Claude Code's sign-in again; the accounts signed in meanwhile stay")
	}
	return nil
}

// switchOnlyCmd is `magpie accounts switch-only <codex|claude|agy-cli|agy-tui> [on|off]`:
// magpie only switches the agent's own sign-in to the next account with
// room. Codex's requests are then never sent through the gateway for
// account failover (#1907); Claude's accounts serve no request through the
// gateway (provider.KeptToAgent, myduso on Discord), nor do agy-cli's;
// agy-tui's go on serving, as Codex's do, and one of agy-cli and agy-tui
// switches agy at a time. With no on or off it says which it is.
func switchOnlyCmd(args []string) error {
	const usage = "usage: magpie accounts switch-only <codex|claude|agy-cli|agy-tui> [on|off]"
	if len(args) < 1 || len(args) > 2 {
		return fmt.Errorf("%s", usage)
	}
	id := strings.ToLower(args[0])
	if id != "codex" && id != "claude" && id != "agy-cli" && id != "agy-tui" {
		return fmt.Errorf("%s", usage)
	}
	if len(args) == 1 {
		on := provider.SwitchOnly(id)
		switch {
		case id == "agy-cli" && on:
			fmt.Println("on · picking an Antigravity CLI account signs agy and the Antigravity app in to it; magpie serves no requests on these accounts")
		case id == "agy-tui" && on:
			fmt.Println("on · picking an Antigravity (agy TUI) account signs agy and the Antigravity app in to it; magpie goes on serving requests on these accounts")
		case id == "agy-tui":
			fmt.Println("off · picking an Antigravity (agy TUI) account only says which one magpie uses first; agy keeps the account it signed in to")
		case id == "agy-cli":
			fmt.Println("off · magpie serves requests on the Antigravity CLI accounts that are on; agy keeps the account it signed in to")
		case id == "codex" && on:
			fmt.Println("on · magpie only switches Codex's sign-in; its requests go straight to OpenAI")
		case id == "codex":
			fmt.Println("off · while Codex is connected, its requests go through magpie to fail over between its accounts")
		case on:
			fmt.Println("on · magpie only switches Claude Code's sign-in; it serves no requests on the Claude accounts")
		default:
			fmt.Println("off · magpie serves requests on the Claude accounts that are on")
		}
		return nil
	}
	var on bool
	switch strings.ToLower(args[1]) {
	case "on":
		on = true
	case "off":
	default:
		return fmt.Errorf("%s", usage)
	}
	if err := provider.SetSwitchOnly(id, on); err != nil {
		return err
	}
	// the agents' configs and model lists follow now, not at the next start
	agent.SyncCatalog()
	switch {
	case id == "agy-cli" && on:
		fmt.Println(green.Render("✓"), "picking an Antigravity CLI account (magpie accounts switch agy-cli <email>) now signs agy and the Antigravity app in to it, once both have quit; magpie serves no requests on these accounts. To have magpie switch when one runs low: magpie accounts auto-switch agy-cli on")
	case id == "agy-tui" && on:
		fmt.Println(green.Render("✓"), "picking an Antigravity (agy TUI) account (magpie accounts switch agy-tui <email>) now signs agy and the Antigravity app in to it, once both have quit; magpie goes on serving requests on these accounts. agy-cli's switch-only is off while this is on. To have magpie switch when one runs low: magpie accounts auto-switch agy-tui on")
	case id == "agy-tui":
		fmt.Println(green.Render("✓"), "picking an Antigravity (agy TUI) account only says which one magpie uses first again; agy stays on the account it is signed in to")
	case id == "agy-cli":
		fmt.Println(green.Render("✓"), "magpie serves requests on the Antigravity CLI accounts that are on again; agy stays on the account it is signed in to")
	case id == "codex" && on:
		fmt.Println(green.Render("✓"), "magpie only switches Codex's sign-in to an account with room; its requests go straight to OpenAI. A Codex app or session already open stays on its account until it is opened again.")
	case id == "codex":
		fmt.Println(green.Render("✓"), "while Codex is connected, its requests go through magpie to fail over between its accounts again")
	case on:
		fmt.Println(green.Render("✓"), "magpie only switches Claude Code's sign-in to an account with room; it serves no requests on the Claude accounts. A Claude Code session already open stays on its account until it is started again.")
	default:
		fmt.Println(green.Render("✓"), "magpie serves requests on the Claude accounts that are on again")
	}
	return nil
}

// autoSwitchCmd is `magpie accounts auto-switch <codex|claude|agy-cli|agy-tui>
// [on|off]`: with switch-only on, magpie signs the agent in to the next
// account with room by itself when the one it is on runs low. Off, the
// agent's account changes only when the user picks one. agy's is off by
// default (#1908); Codex's and Claude Code's are on till turned off
// (#8542, xiaoyumuxi on Discord). For those two, soonest turns it on and
// has it take the account whose weekly allowance resets soonest, in-order
// the next in the list again (provider.SetSwitchNext, nidhogg1024 on X).
// With nothing after the agent it says which it is.
func autoSwitchCmd(args []string) error {
	const usage = "usage: magpie accounts auto-switch <codex|claude> [on|off|soonest|in-order] | magpie accounts auto-switch <agy-cli|agy-tui> [on|off]"
	if len(args) < 1 || len(args) > 2 {
		return fmt.Errorf("%s", usage)
	}
	id := strings.ToLower(args[0])
	if id != "codex" && id != "claude" && id != "agy-cli" && id != "agy-tui" {
		return fmt.Errorf("%s", usage)
	}
	name := map[string]string{"codex": "Codex", "claude": "Claude Code", "agy-cli": "agy", "agy-tui": "agy"}[id]
	agy := name == "agy"
	if len(args) == 1 {
		p, err := provider.Find(id)
		switch {
		case err != nil:
			return err
		case !p.SwitchOnly && !agy:
			fmt.Printf("off · magpie switches %s's sign-in by itself only with switch-only on (magpie accounts switch-only %s on)\n", name, id)
		case p.AutoSwitchOn() && p.SwitchOnly && agy:
			fmt.Println("on · when the account agy is on runs low, magpie signs agy in to the next account with room, once agy and the Antigravity app have quit")
		case p.AutoSwitchOn() && p.SwitchOnly && p.SwitchNext == provider.SwitchSoonest:
			fmt.Printf("on · when the account %s is on runs low, magpie signs it in to the account with room whose weekly allowance resets soonest\n", name)
		case p.AutoSwitchOn() && p.SwitchOnly:
			fmt.Printf("on · when the account %s is on runs low, magpie signs it in to the next account with room\n", name)
		default:
			fmt.Printf("off · %s's account changes only when you pick one (magpie accounts switch %s <email>)\n", name, id)
		}
		return nil
	}
	var on bool
	switch strings.ToLower(args[1]) {
	case "on":
		on = true
	case "off":
	case provider.SwitchSoonest, "in-order":
		if agy {
			return fmt.Errorf("%s", usage)
		}
		next := ""
		if strings.ToLower(args[1]) == provider.SwitchSoonest {
			next = provider.SwitchSoonest
		}
		if err := provider.SetSwitchNext(id, next); err != nil {
			return err
		}
		on = true
	default:
		return fmt.Errorf("%s", usage)
	}
	if err := provider.SetAutoSwitch(id, on); err != nil {
		return err
	}
	soonest := false
	if p, err := provider.Find(id); err == nil {
		soonest = p.SwitchNext == provider.SwitchSoonest
	}
	switch {
	case on && agy:
		of := "Antigravity CLI"
		if id == "agy-tui" {
			of = "Antigravity (agy TUI)"
		}
		fmt.Println(green.Render("✓"), "when the account agy is on runs low, magpie signs agy in to the next "+of+" account with room; while agy or the Antigravity app runs, it waits until they have quit")
	case on && soonest:
		fmt.Println(green.Render("✓"), "when the account "+name+" is on runs low, magpie signs it in to the account with room whose weekly allowance resets soonest")
	case on:
		fmt.Println(green.Render("✓"), "when the account "+name+" is on runs low, magpie signs it in to the next account with room")
	default:
		fmt.Println(green.Render("✓"), name+"'s account changes only when you pick one (magpie accounts switch "+id+" <email>)")
	}
	return nil
}

// autoContinueCmd is `magpie accounts auto-continue codex [on|off|<word>]`:
// once magpie has switched Codex off an account that was used up, a Codex
// session whose task stopped there gets one turn of <word> ("继续" for
// on), so the task goes on (provider.Provider.CodexContinue, AAAblwzw on
// X). With nothing after codex it says which it is.
func autoContinueCmd(args []string) error {
	const usage = "usage: magpie accounts auto-continue codex [on|off|<word>]"
	if len(args) < 1 || len(args) > 2 || strings.ToLower(args[0]) != "codex" {
		return fmt.Errorf("%s", usage)
	}
	only := "magpie goes on with a Codex task only with switch-only on (magpie accounts switch-only codex on), where it switches Codex's own sign-in"
	switchOnly := func() bool {
		p, err := provider.Find("codex")
		return err == nil && p.SwitchOnly
	}
	if len(args) == 1 {
		switch w := provider.CodexContinueOf(); {
		case w == "":
			fmt.Println("off · a Codex task the used-up account stopped waits for you")
		case !switchOnly():
			fmt.Println("off ·", only)
		default:
			fmt.Printf("on · when magpie switches Codex off an account that was used up, a Codex session whose task stopped there is sent %q\n", w)
		}
		return nil
	}
	word := strings.TrimSpace(args[1])
	switch strings.ToLower(word) {
	case "on":
		word = provider.CodexContinueWord
	case "off":
		word = ""
	case "":
		return fmt.Errorf("%s", usage)
	default:
		if strings.HasPrefix(word, "-") {
			return fmt.Errorf("%s", usage) // a flag, never the word to send
		}
	}
	if err := provider.SetCodexContinue("codex", word); err != nil {
		return err
	}
	if word == "" {
		fmt.Println(green.Render("✓"), "a Codex task the used-up account stopped waits for you")
	} else {
		fmt.Println(green.Render("✓"), fmt.Sprintf("when magpie switches Codex off an account that was used up, a Codex session whose task stopped there is sent %q", word))
		if !switchOnly() {
			fmt.Println(only)
		}
	}
	return nil
}

// appSignInCmd is `magpie accounts signin <workbuddy|workbuddy-ai>
// [switch|forget <name>]`: the accounts the app has been signed in to,
// which magpie keeps, and signing the app in to one of them again
// (provider.SwitchAppSignIn); no request goes through magpie.
func appSignInCmd(args []string) error {
	const usage = "usage: magpie accounts signin <workbuddy|workbuddy-ai> [switch|forget <name>]"
	if len(args) != 1 && len(args) != 3 {
		return fmt.Errorf("%s", usage)
	}
	id := strings.ToLower(args[0])
	if id != "workbuddy" && id != "workbuddy-ai" {
		return fmt.Errorf("%s", usage)
	}
	name := map[string]string{"workbuddy": "WorkBuddy", "workbuddy-ai": "WorkBuddy AI"}[id]
	if len(args) == 1 {
		ls := provider.AppSignIns(id)
		if len(ls) == 0 {
			fmt.Printf("magpie keeps no %s sign-in yet: sign in to %s, and each account it is signed in to is kept\n", name, name)
			return nil
		}
		for _, l := range ls {
			mark := "  "
			if l.Active {
				mark = green.Render("✓") + " "
			}
			note := ""
			if l.Lapsed {
				note = "  (sign-in required)"
			}
			fmt.Printf("%s%s%s\n", mark, l.User, note)
		}
		return nil
	}
	switch strings.ToLower(args[1]) {
	case "switch":
		if err := provider.SwitchAppSignIn(id, args[2]); err != nil {
			return err
		}
		fmt.Println(green.Render("✓"), name, "is now signed in as", args[2]+"; magpie serves no requests on it")
	case "forget":
		if err := provider.ForgetAppSignIn(id, args[2]); err != nil {
			return err
		}
		fmt.Println(green.Render("✓"), "magpie no longer keeps", args[2])
	default:
		return fmt.Errorf("%s", usage)
	}
	return nil
}
