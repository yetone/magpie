package cli

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/termsafe"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
)

const libraryPluginUsage = `magpie library plugin [list] [--json]   the plugins in the library, and the agents each is given to
  magpie library plugin import <source> [plugin…] [agents=a,b…|none] [--seen <x>]   put a source's plugins in the library, as
                                     Library › Claude plugins does: <source> is a folder here (a plugin's, a Pi package's or a marketplace's),
                                     owner/repo, or a git address. A marketplace's plugins are named after it; with no
                                     agents= the plugin goes to every agent the Library shows, as the page does, and
                                     agents=none keeps it in the library for projects alone
                                     (magpie library project plugin on <dir> <plugin> gives it to one). One fetched
                                     that the plugin check warns of is not installed: the warnings are printed, with
                                     the --seen that installs it all the same
  magpie library plugin update <plugin> [--seen <x>]   fetch it again from its source (a folder's edits, a repository's
                                     new commits), as the page's Update does: its agents and on/off stay. One with new
                                     warnings of the plugin check is not updated: they are printed, with the --seen
                                     that updates it all the same
  magpie library plugin on|off <plugin>   give its parts to its agents again, or take them from every agent (kept in the library)
  magpie library plugin agents <plugin> a,b…|none   the agents it is given to
  magpie library plugin rm <plugin>       take it and every part of it out of the library and every agent
`

// libraryPluginCmd is magpie library plugin … (#7429): the Library's Claude
// plugins card from a terminal. import goes through library.InstallPlugins,
// the call the page's Install makes ("plugins/install").
func libraryPluginCmd(rest []string) error {
	usage := func() error { return fmt.Errorf("usage:\n  %s", libraryPluginUsage) }
	if slices.ContainsFunc(rest, func(a string) bool { return a == "-h" || a == "--help" || a == "help" }) {
		fmt.Print("  " + libraryPluginUsage)
		return nil
	}
	if len(rest) == 0 || rest[0] == "list" || rest[0] == "--json" {
		args := rest
		if len(args) > 0 && args[0] == "list" {
			args = args[1:]
		}
		switch {
		case len(args) == 0:
			return listLibraryPlugins(false)
		case len(args) == 1 && args[0] == "--json":
			return listLibraryPlugins(true)
		}
		return usage()
	}
	switch rest[0] {
	case "update", "on", "off", "agents", "rm", "remove":
		return libraryPluginChange(rest[0], rest[1:])
	}
	if rest[0] != "import" && rest[0] != "install" && rest[0] != "add" {
		return fmt.Errorf("no library plugin command %q\n  %s", rest[0], libraryPluginUsage)
	}
	args := rest[1:]
	if len(args) == 0 || strings.HasPrefix(args[0], "-") || strings.Contains(args[0], "=") && !strings.Contains(args[0], "://") {
		return usage()
	}
	source := pluginSource(args[0])
	// every word is checked before anything is fetched or written
	var names []string
	var agents []string
	given := false
	v, err := library.Read(nil)
	if err != nil {
		return err
	}
	seen, again := "", "magpie library plugin import "+quoteArg(args[0])
	for i := 1; i < len(args); i++ {
		a := args[i]
		if a == "--seen" {
			if i++; seen != "" || i == len(args) || strings.HasPrefix(args[i], "-") {
				return usage()
			}
			seen = args[i]
			continue
		}
		again += " " + quoteArg(a)
		if s, ok := strings.CutPrefix(a, "agents="); ok {
			if given {
				return usage()
			}
			if agents, err = libraryPluginAgents(v, s); err != nil {
				return err
			}
			given = true
			continue
		}
		if strings.HasPrefix(a, "-") || strings.Contains(a, "=") {
			return usage()
		}
		names = addOnce(names, a)
	}
	if !given {
		agents = shownLibraryAgents(v)
	}
	res, err := library.InstallPluginsSeen(source, names, agents, seen)
	var unseen *library.UnseenError
	if errors.As(err, &unseen) {
		heldInstall(unseen, "plugin check", again)
		return errors.New("nothing was installed")
	}
	if err != nil {
		return err
	}
	if len(res.Installed) == 0 {
		return errors.New("nothing was installed")
	}
	if v, err = library.Read(res.Problems); err != nil {
		return err
	}
	for _, n := range res.Installed {
		to := muted.Render(", given to no agent yet")
		var without, own []string
		for _, b := range v.Plugins {
			if b.Name == n {
				own = claudeOnlyLines(b.ClaudeOnly)
			}
			if b.Name == n && len(b.Agents) > 0 {
				var takes []string
				takes, without = pluginReach(v.PluginTakes(b))
				if len(takes) > 0 {
					to = " → " + strings.Join(takes, ", ")
				}
			}
		}
		fmt.Println(green.Render("✓"), n, "is in the library"+to)
		for _, s := range without {
			fmt.Println(amber.Render("!"), s)
		}
		for _, s := range own {
			fmt.Println(" ", s)
		}
		libraryPluginWarnings(n)
	}
	for _, p := range res.Skipped {
		fmt.Println(amber.Render("!"), p.Agent, muted.Render(p.What+":"), p.Error)
	}
	for _, p := range res.Problems {
		printProblem(p)
	}
	fmt.Println(muted.Render("  magpie library project plugin on <dir> " + res.Installed[0] + "  gives it to a project"))
	return nil
}

// libraryPluginChange is update, on, off, agents and rm (#6137): the
// plugin card's Update, switch, agents and Remove, through the calls the
// page makes (plugins/update, plugins/on, plugins/agents, plugins/remove).
func libraryPluginChange(cmd string, args []string) error {
	usage := func() error { return fmt.Errorf("usage:\n  %s", libraryPluginUsage) }
	want, seen := 1, ""
	if cmd == "agents" {
		want = 2
	}
	if cmd == "update" && len(args) > 1 {
		var replace, ok bool
		if replace, seen, ok = skillUpdateFlags(args[1:]); !ok || replace {
			return usage()
		}
		args = args[:1]
	}
	if len(args) != want || slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "-") }) {
		return usage()
	}
	name := args[0]
	v, err := library.Read(nil)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(v.Plugins, func(b library.PluginView) bool { return b.Name == name })
	if at < 0 {
		return fmt.Errorf("no plugin called %s in the library (magpie library plugin list)", name)
	}
	had := v.Plugins[at].ClaudeOnly
	var own []library.ClaudePart // what an update brought
	var res *library.Result
	var done string
	reach := cmd == "on" // say who it doesn't reach
	switch cmd {
	case "update":
		res, err = library.UpdatePluginSeen(name, seen)
		var warned *library.WarnedError
		if errors.As(err, &warned) {
			heldPluginUpdate(warned.HeldUpdate)
			return fmt.Errorf("%s isn't updated", name)
		}
		done = "updated"
	case "on", "off":
		res, err = library.PluginOn(name, cmd == "on")
		done = "turned " + cmd
	case "agents":
		var agents []string
		if agents, err = libraryPluginAgents(v, args[1]); err != nil {
			return err
		}
		res, err = library.PluginAgents(name, agents)
		done = "given to no agent"
		if len(agents) > 0 {
			done = "given to " + strings.Join(agents, ", ")
		}
		reach = true
	default:
		res, err = library.RemovePlugin(name)
		done = "taken out of the library"
	}
	if err != nil {
		return err
	}
	if cmd == "update" && slices.Contains(res.Current, name) {
		// fetched again with the files it had
		done = "already up to date"
	} else if cmd == "update" {
		if v, err = library.Read(res.Problems); err == nil {
			for _, b := range v.Plugins {
				if b.Name != name {
					continue
				}
				if b.Version != "" {
					done += " to " + b.Version
				}
				own = slices.DeleteFunc(slices.Clone(b.ClaudeOnly), func(p library.ClaudePart) bool { return slices.Contains(had, p) })
			}
		}
	}
	fmt.Println(green.Render("✓"), name, done)
	for _, s := range claudeOnlyLines(own) {
		fmt.Println(" ", s)
	}
	if cmd == "update" && !slices.Contains(res.Current, name) {
		libraryPluginWarnings(name)
	}
	if reach {
		if v, err = library.Read(res.Problems); err == nil {
			for _, b := range v.Plugins {
				if b.Name == name {
					_, without := pluginReach(v.PluginTakes(b))
					for _, s := range without {
						fmt.Println(amber.Render("!"), s)
					}
				}
			}
		}
	}
	for _, p := range res.Skipped {
		fmt.Println(amber.Render("!"), p.Agent, muted.Render(p.What+":"), p.Error)
	}
	for _, p := range res.Problems {
		printProblem(p)
	}
	return nil
}

// pluginSource is what the page's field would be given for a source typed
// here: a folder or file relative to the one you're in is made whole, as the
// page takes only a whole path for a folder (anything else is an address).
// One starting . or .. is a folder even when it isn't there, so it is never
// fetched as owner/repo.
func pluginSource(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || filepath.IsAbs(s) || strings.HasPrefix(s, "~") || strings.Contains(s, "://") || strings.HasPrefix(s, "git@") {
		return s
	}
	dotted := s == "." || s == ".." || strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../") ||
		strings.HasPrefix(s, `.\`) || strings.HasPrefix(s, `..\`)
	if _, err := os.Stat(s); err != nil && !dotted {
		return s
	}
	if abs, err := filepath.Abs(s); err == nil {
		return abs
	}
	return s
}

// shownLibraryAgents is who the page's Install gives a plugin to unless
// changed: every agent the Library shows (not gone, not unseen, not hidden,
// with the agent it covers or every app it is here for, #10798), less those
// only ever picked (an Orca bot, #11377).
func shownLibraryAgents(v *library.View) []string {
	hidden := settings.Load().AgentsHidden
	out := []string{}
	for _, a := range v.Agents {
		if !a.Gone && !a.Unseen && !a.PickOnly && !a.HiddenIn(hidden) {
			out = append(out, a.ID)
		}
	}
	return out
}

// libraryPluginAgents is a comma list of agents the Library knows, by id or
// name; none (or nothing) is no agent.
func libraryPluginAgents(v *library.View, s string) ([]string, error) {
	out := []string{}
	for _, a := range agentList(s) {
		i := slices.IndexFunc(v.Agents, func(x library.AgentView) bool {
			return strings.EqualFold(x.ID, a) || strings.EqualFold(x.Name, a)
		})
		if i < 0 {
			return nil, fmt.Errorf("the library gives nothing to an agent called %s", a)
		}
		out = addOnce(out, v.Agents[i].ID)
	}
	return out, nil
}

// pluginReach is a plugin's agents in words: those that take a part of it,
// and a line for each reason others, or they, are left without some.
func pluginReach(ts []library.PluginTake) (takes, without []string) {
	var whys []string
	who := map[string][]string{}
	for _, t := range ts {
		if t.Any {
			takes = append(takes, t.Agent)
		}
		for _, g := range t.Gaps {
			what := g.Kind + "s"
			if !t.Any {
				what = "anything"
			}
			why := "not given " + what + ": " + g.Why
			if !slices.Contains(whys, why) {
				whys = append(whys, why)
			}
			who[why] = append(who[why], t.Agent)
		}
	}
	for _, w := range whys {
		without = append(without, strings.Join(who[w], ", ")+" "+w)
	}
	return takes, without
}

// claudeOnlyLines are the parts of a plugin only Claude Code runs, each with
// its command. A command of several lines stays under its own.
func claudeOnlyLines(ps []library.ClaudePart) []string {
	var out []string
	for _, p := range ps {
		s := p.Kind + " " + p.Name
		if p.Runs != "" {
			s += ": " + p.Runs
		}
		out = append(out, muted.Render("only in Claude Code:")+" "+strings.ReplaceAll(termsafe.Text(s), "\n", "\n        "))
	}
	return out
}

func listLibraryPlugins(asJSON bool) error {
	v, err := library.Read(nil)
	if err != nil {
		return err
	}
	type item struct {
		Name       string   `json:"name"`
		Version    string   `json:"version,omitempty"`
		Source     string   `json:"source,omitempty"`
		On         bool     `json:"on"`
		Agents     []string `json:"agents"`
		Skills     []string `json:"skills,omitempty"`
		MCP        []string `json:"mcp,omitempty"`
		Hooks      []string `json:"hooks,omitempty"`
		Subagents  []string `json:"subagents,omitempty"`
		Extensions []string `json:"extensions,omitempty"`
		// Takes is what each of Agents takes of it
		Takes []library.PluginTake `json:"takes,omitempty"`
		// ClaudeOnly is what Claude Code alone runs of it
		ClaudeOnly []library.ClaudePart `json:"claudeOnly,omitempty"`
	}
	items := []item{}
	for _, b := range v.Plugins {
		ag := b.Agents
		if ag == nil {
			ag = []string{}
		}
		items = append(items, item{b.Name, b.Version, b.Source, !b.Off, ag, b.Skills, b.MCP, b.Hooks, b.Subagents, b.Extensions, v.PluginTakes(b), b.ClaudeOnly})
	}
	slices.SortFunc(items, func(a, b item) int { return strings.Compare(a.Name, b.Name) })
	if asJSON {
		return printJSON(map[string]any{"plugins": items})
	}
	fmt.Println(bold.Render("Plugins"))
	if len(items) == 0 {
		fmt.Println(" ", muted.Render("none yet · magpie library plugin import <folder | owner/repo | git address>"))
	}
	for _, it := range items {
		who := muted.Render("no agent")
		takes, without := pluginReach(it.Takes)
		switch {
		case !it.On:
			who = muted.Render("off")
		case len(takes) > 0:
			who = strings.Join(takes, ", ")
		}
		var parts []string
		for _, p := range []struct {
			n    int
			what string
		}{{len(it.Skills), "skill"}, {len(it.MCP), "MCP server"}, {len(it.Hooks), "hook"}, {len(it.Subagents), "subagent"}, {len(it.Extensions), "Pi extension"}} {
			if p.n == 1 {
				parts = append(parts, "1 "+p.what)
			} else if p.n > 1 {
				parts = append(parts, fmt.Sprintf("%d %ss", p.n, p.what))
			}
		}
		fmt.Printf("  %s %s → %s\n", bold.Render(it.Name), muted.Render(strings.Join(parts, ", ")), who)
		if it.Source != "" {
			fmt.Println("   ", muted.Render(it.Source))
		}
		for _, s := range without {
			fmt.Println("   ", muted.Render(s))
		}
		for _, s := range claudeOnlyLines(it.ClaudeOnly) {
			fmt.Println("   ", s)
		}
	}
	return nil
}
