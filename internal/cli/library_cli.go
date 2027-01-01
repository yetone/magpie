package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/term"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/memory"
	"github.com/yetone/magpie/internal/skillscan"
	"github.com/yetone/magpie/internal/termsafe"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
)

const libraryUsage = `magpie library                     what the library gives each agent: instructions, MCP servers, skills
  magpie library sync                write it into the agents again (after one is installed, or edited by hand)
  magpie library check [--json]      what the check's local rules find in the library's skills, plugins, MCP servers, subagents
                                     and commands, and in the skills and MCP servers only the agents have
  magpie library check skill|plugin|mcp|subagent|command|found-skill|found-mcp|found-plugin <name> [--json]   every place found in that one
  magpie library instructions        print the shared instructions
  magpie library instructions set <file|->   replace them with a file's text (- for stdin)
  magpie library instructions agents <a,b…|none>   the agents that get them
  magpie library instructions take <agent>         take its file's edits into the library, for every agent
  magpie library instructions rewrite <agent>      write the library's text over them, each file kept aside first
  magpie library instructions extra [--json]   the agents that get instructions of their own besides them
  magpie library instructions extra <agent> [--json]   what that agent gets besides them
  magpie library instructions extra <agent> <text…>|--file <f>|-|none   set it ("" or none takes it out; a text
                                     with a word starting with - goes after --); agents reading one file share it
  magpie library instructions take-edits [on|off]   whether what an agent changes in its own file goes into the library by itself
  magpie library instructions memory [on|off]   whether memory's summary goes into the instructions too
  magpie library instructions memory why [on|off]   whether that summary gives each memory's why
  magpie library mcp add <name> <url | command args…> [agents=a,b…] [header=K=V…] [env=K=V…] [timeout=SECS] [call-timeout=SECS] [idle=SECS|never] [--local]
                                     header= is for a URL, env= for a command; the program's own words go after --
  magpie library mcp set <name> header=K=V | header-=K | env=K=V | env-=K | timeout=SECS | call-timeout=SECS | idle=SECS|never   change one setting of a server
                                     timeout= is how long an agent waits for the server to start, call-timeout= for one of its tools
                                     idle= is how long a server magpie runs (the router's, Codex's) is kept unused, never to keep it
  magpie library mcp show <name>     print the server as the library keeps it, as JSON
  magpie library mcp agents <name> <a,b…|none>
  magpie library mcp local <name> on|off   keep it to this computer: a sync or a backup never carries it, and one
                                     coming in neither takes it away nor puts another computer's in its place
  magpie library mcp here <name> <command args…> | off   start a synced server with this command on this computer alone,
                                     the others keeping the synced one (its name, agents and note still sync); off goes back to it
  magpie library mcp off|on <name>   take it from every agent, project and app, keeping its settings; on gives it back as it was
  magpie library mcp rm <name>
  magpie library mcp router on|off   give each agent one MCP server, magpie, in place of the library's (magpie runs them, once for every agent)
  magpie library mcp router <name> shared|direct   with the router on, share the server through it (the default) or keep it each
                                     agent's own entry, as with the router off: for one that reads its project from the folder it starts in
  magpie library mcp pin <name> <tool,tool…|none>   always give these tools of the server to the model, without a search first (none: search them all)
  magpie library skill agents <name> <a,b…|none>
  magpie library skill router on|off   give each agent one skill, magpie-skills, that lists the library's: it reads the one a task needs
  magpie library skill router-name <name>|--default   call that skill <name> in place of magpie-skills (lowercase letters,
                                     digits and hyphens), in every agent at once; --default for magpie-skills again
  magpie library skill router <name> routed|direct   with the router on, list the skill there (the default) or keep it each agent's own
  magpie library skill off-here <name>   turn it off on this computer only: a sync neither carries that nor turns it back on
  magpie library skill on-here <name>    …and on again here
  magpie library skill add-calls <name> [--seen <x>]  add the skills of its repository it calls that the library hasn't, for its
                                         agents; ones the skill check warns of are not added: the warnings are printed,
                                         with the --seen that adds them all the same
  magpie library skill hand-over <name…>|--all   move skills kept in ~/.agents/skills into the library's folder: the agents that read them
                                     there keep them, ticked, and you can turn each off
  magpie library skill hand-back <name>  …and back into ~/.agents/skills, where those agents read it whatever is ticked
  magpie library skill take-over <name…>|--new   bring skills found in the agents into the library, out of ~/.agents/skills too:
                                     each stays with the agents that had it
  magpie library skill rm <name> [--no-backup]   (skills are installed from the app's Library page)
                                     its folder goes to magpie's backups; --no-backup deletes it (a folder of yours it links to stays)
  magpie library skill rm --all [--yes] [--no-backup]   every skill out of the library and the agents (asks first; --yes doesn't)
  magpie library skill rm --gone [--yes] [--no-backup]  every skill an update found removed from its source (asks first; --yes doesn't)
  magpie library skill update [name] fetch a skill from GitHub again; with no name, every one from there
                                     (one changed here is left as it is; update it by name with --replace-edits;
                                     one whose update has new warnings waits, and says how to update it once you've read them)
  magpie library skill how link|copy [agent]   give skills as links to the library's or as copies: every agent's way, or one agent's
  magpie library skill how default <agent>     the agent goes the library's way again
  magpie library skill where agents|shared     skills go to the agents ticked, or also into ~/.agents/skills for every agent and tool that reads it
  magpie library skill auto-update on|off      fetch each skill from GitHub or git again by itself when it changes there (one changed here stays)
  magpie library skill skip-found <agent,…>|none   the agents whose own skills aren't listed or offered to take over (none: every agent's are)
  magpie library skill use-library <name> <agent>   an agent's own skill by that name is in the way: set it aside, link the library's
  magpie library skill keep-own <name> <agent>      …or keep the agent's, and take the agent off the library's
  magpie library skill own-way keep|library|ask     from now on, an agent's own skill by a library skill's name is kept (the library's
                                     not put over it, and unsaid), set aside for the library's, or asked about each time
  magpie library skill diff <name> <path>           what differs between the library's skill and an agent's own copy at <path>
  magpie library skill pick <name> library|<path>   the library's wins, or the agent's copy at <path> becomes the library's
                                     (the library's kept with the backups); every agent's own copy goes to the backups
  magpie library plugin [list]       the library's plugins (Library › Claude plugins): magpie library plugin help
  magpie library plugin import <folder | owner/repo | git address> [plugin…] [agents=a,b…|none]   put a source's plugins in the library, as Library › Claude plugins does
  magpie library plugin update|on|off|rm <plugin>, agents <plugin> a,b…|none   fetch it again, switch it, set its agents, remove it
  magpie library project …           a project folder's own skills (Library › Projects): magpie library project help
  magpie library native              what plugins Codex and Claude Code and packages Pi installed themselves declare (read only; the agent loads them)
  magpie library native copy <server> [agent]   one of their MCP servers into the library, to give to other agents (not one that works only inside its agent)
  magpie library rtk                 which agents run their shell commands through RTK (rtk-ai.app), to save tokens
  magpie library rtk on|off <agent>  switch it (on with RTK's own installer; off works with RTK gone)
  magpie library rtk install         install RTK (Homebrew, winget, or RTK's own script)
  magpie library rtk install <distro>  install RTK in a WSL distro, for the agents there (RTK's own script, run there)
  magpie library rtk upgrade         bring RTK up to its latest release, the way it was installed
  magpie library rtk path            put RTK on the PATH the agents get, when it isn't (their hooks run it by name)
`

// libraryCmd is magpie library …: the instructions, MCP servers and skills
// magpie keeps once and writes into every agent.
func libraryCmd(args []string) error {
	if len(args) < 2 {
		return libraryStatus()
	}
	var (
		res      *library.Result
		err      error
		unused   string // a server just added that no agent is given
		assigned bool
	)
	switch sub, rest := args[1], args[2:]; sub {
	case "sync":
		res, err = library.Sync()
	case "check":
		return checkCmd(rest)
	case "instructions":
		if len(rest) == 0 {
			v, err := library.ReadInstructions()
			if err != nil {
				return err
			}
			fmt.Print(v.Shared)
			if v.Shared != "" && !strings.HasSuffix(v.Shared, "\n") {
				fmt.Println()
			}
			return nil
		}
		switch rest[0] {
		case "extra":
			return instrExtraCmd(rest[1:])
		case "memory":
			return instrMemoryCmd(rest[1:])
		case "take-edits":
			return instrTakeEditsCmd(rest[1:])
		}
		switch {
		case rest[0] == "set" && len(rest) == 2:
			var b []byte
			if rest[1] == "-" {
				b, err = io.ReadAll(os.Stdin)
			} else {
				b, err = os.ReadFile(rest[1])
			}
			if err != nil {
				return err
			}
			text := string(b)
			res, err = library.SaveInstructions(library.InstructionsChange{Shared: &text})
		case rest[0] == "agents" && len(rest) == 2:
			var as []string
			if as, err = libraryAgents(rest[1], "instructions"); err == nil {
				res, err = library.SaveInstructions(library.InstructionsChange{Agents: as})
			}
		case (rest[0] == "take" || rest[0] == "rewrite") && len(rest) == 2:
			var as []string
			if as, err = libraryAgents(rest[1], "instructions"); err == nil && len(as) == 0 {
				err = fmt.Errorf("name an agent: magpie library instructions %s <agent>", rest[0])
			} else if err == nil {
				c := library.InstructionsChange{Take: as}
				if rest[0] == "rewrite" {
					c = library.InstructionsChange{Rewrite: as}
				}
				res, err = library.SaveInstructions(c)
			}
		default:
			return fmt.Errorf("usage:\n  %s", libraryUsage)
		}
	case "mcp":
		switch {
		case len(rest) >= 3 && rest[0] == "add" && !strings.HasPrefix(rest[1], "-"):
			var cmd, agents []string
			var o library.ServerOpts
			if cmd, o, err = library.SplitServerWords(rest[2:]); err != nil {
				return err
			}
			for _, v := range o.Agents {
				var as []string
				if as, err = libraryAgents(v, "mcp"); err != nil {
					return err
				}
				agents = append(agents, as...)
			}
			var s library.Server
			if s, err = library.ServerOf(rest[1], cmd); err != nil {
				return err
			}
			if o.HasAgent {
				s.Agents = agents
			}
			if err = o.Apply(&s); err != nil {
				return err
			}
			res, err = library.SaveServer("", s)
			if len(s.Agents) == 0 {
				unused = s.Name
			}
		case len(rest) >= 3 && rest[0] == "set" && !strings.HasPrefix(rest[1], "-"):
			// header, env, timeouts and idle of a server in the library, one at a time (#6111)
			var cmd []string
			var o library.ServerOpts
			if cmd, o, err = library.SplitServerWords(rest[2:]); err != nil {
				return err
			}
			if len(cmd) > 0 || o.HasAgent || o.Local != nil {
				return fmt.Errorf("set takes header=K=V, env=K=V, header-=K, env-=K, timeout=SECS, call-timeout=SECS and idle=SECS|never, not %q", strings.Join(cmd, " "))
			}
			res, err = library.SetServer(rest[1], o)
		case len(rest) == 2 && rest[0] == "show" && !strings.HasPrefix(rest[1], "-"):
			v, rerr := library.Read(nil)
			if rerr != nil {
				return rerr
			}
			for _, s := range v.Servers {
				if s.Name == rest[1] {
					b, _ := json.MarshalIndent(s.Server, "", "  ")
					fmt.Println(string(b))
					return nil
				}
			}
			return fmt.Errorf("no server called %s", rest[1])
		case len(rest) == 3 && rest[0] == "agents":
			var as []string
			if as, err = libraryAgents(rest[2], "mcp"); err == nil {
				res, err = library.ServerAgents(rest[1], as)
				assigned = err == nil
			}
		case len(rest) == 3 && rest[0] == "local" && (rest[2] == "on" || rest[2] == "off") && !strings.HasPrefix(rest[1], "-"):
			if res, err = library.ServerLocal(rest[1], rest[2] == "on"); err == nil && len(res.Changed) == 0 && len(res.Problems) == 0 {
				if rest[2] == "on" {
					fmt.Println(green.Render("✓"), rest[1], "is kept to this computer: a sync or a backup never carries it")
				} else {
					fmt.Println(green.Render("✓"), rest[1], "goes with the library again at the next sync")
				}
				return nil
			}
		case len(rest) >= 3 && rest[0] == "here" && !strings.HasPrefix(rest[1], "-"):
			// this computer's own command for a synced server (#3836, #6426)
			cmd := rest[2:]
			if len(cmd) > 0 && cmd[0] == "--" {
				cmd = cmd[1:]
			}
			if len(rest) == 3 && rest[2] == "off" {
				cmd = nil
			} else if len(cmd) == 0 {
				return fmt.Errorf("usage:\n  %s", libraryUsage)
			}
			if res, err = library.ServerHere(rest[1], cmd); err == nil && len(res.Changed) == 0 && len(res.Problems) == 0 {
				if cmd == nil {
					fmt.Println(green.Render("✓"), rest[1], "runs the synced command here again")
				} else {
					fmt.Println(green.Render("✓"), rest[1], "runs", strings.Join(cmd, " "), "on this computer; your other computers keep the synced command")
				}
				return nil
			}
		case len(rest) == 2 && (rest[0] == "on" || rest[0] == "off") && !strings.HasPrefix(rest[1], "-"):
			// off for everyone, kept with its settings; on again as it was
			res, err = library.ServerOn(rest[1], rest[0] == "on")
		case len(rest) == 2 && rest[0] == "rm":
			res, err = library.RemoveServer(rest[1])
		case len(rest) == 2 && (rest[0] == "router" || rest[0] == "hub") && (rest[1] == "on" || rest[1] == "off"):
			res, err = library.SetMCPHub(rest[1] == "on")
		case len(rest) == 3 && (rest[0] == "router" || rest[0] == "hub") && (rest[2] == "shared" || rest[2] == "direct") && !strings.HasPrefix(rest[1], "-"):
			// a server out of the hub, each agent's own entry (#4382)
			res, err = library.ServerHub(rest[1], rest[2] == "direct")
		case len(rest) == 3 && rest[0] == "pin" && !strings.HasPrefix(rest[1], "-") && !strings.HasPrefix(rest[2], "-"):
			// the tools always given to the model (nuzar_0 on X)
			var tools []string
			if rest[2] != "none" {
				tools = splitList(rest[2])
			}
			res, err = library.ServerShownTools(rest[1], tools)
		default:
			return fmt.Errorf("usage:\n  %s", libraryUsage)
		}
	case "skill", "skills":
		switch {
		case len(rest) == 3 && rest[0] == "agents":
			var as []string
			if as, err = libraryAgents(rest[2], "skills"); err == nil {
				res, err = library.SkillAgents(rest[1], as)
				assigned = err == nil
			}
		case len(rest) >= 2 && rest[0] == "rm" && slices.Contains(rest[1:], "--gone"):
			if res, err = removeGoneSkills(rest[1:]); res == nil && err == nil {
				return nil
			}
		case len(rest) >= 2 && rest[0] == "rm" && slices.Contains(rest[1:], "--all"):
			if res, err = removeEverySkill(rest[1:]); res == nil && err == nil {
				return nil
			}
		case len(rest) == 2 && rest[0] == "router" && (rest[1] == "on" || rest[1] == "off"):
			res, err = library.SetSkillRouter(rest[1] == "on")
		case len(rest) == 2 && rest[0] == "router-name" && (rest[1] == "--default" || !strings.HasPrefix(rest[1], "-")):
			name := rest[1]
			if name == "--default" {
				name = ""
			}
			res, err = library.SetSkillRouterName(name)
		case len(rest) == 3 && rest[0] == "router" && (rest[2] == "routed" || rest[2] == "direct") && !strings.HasPrefix(rest[1], "-"):
			res, err = library.SkillRouterHow(rest[1], rest[2] == "direct")
		case len(rest) == 2 && (rest[0] == "off-here" || rest[0] == "on-here") && !strings.HasPrefix(rest[1], "-"):
			res, err = library.SkillHere(rest[1], rest[0] == "on-here")
		case len(rest) >= 2 && rest[0] == "add-calls" && !strings.HasPrefix(rest[1], "-"):
			// the skills of its repository it calls (seeridia on X)
			replace, seen, ok := skillUpdateFlags(rest[2:])
			if !ok || replace {
				return fmt.Errorf("usage:\n  %s", libraryUsage)
			}
			var unseen *library.UnseenError
			if res, err = library.AddSkillCallsSeen(context.Background(), rest[1], seen); errors.As(err, &unseen) {
				heldInstall(unseen, "skill check", "magpie library skill add-calls "+quoteArg(rest[1]))
				return errors.New("nothing was added")
			}
		case len(rest) >= 2 && rest[0] == "hand-over":
			if res, err = handOverSkills(rest[1:]); res == nil && err == nil {
				return nil
			}
		case len(rest) >= 2 && rest[0] == "take-over":
			if res, err = takeOverSkills(rest[1:]); res == nil && err == nil {
				return nil
			}
		case len(rest) == 2 && rest[0] == "hand-back" && !strings.HasPrefix(rest[1], "-"):
			if res, err = library.HandBackSkill(rest[1]); err == nil {
				fmt.Println(green.Render("✓"), rest[1], "is back in", filepath.Join("~", ".agents", "skills", rest[1]))
			}
		case (len(rest) == 2 || len(rest) == 3 && rest[2] == "--no-backup") && rest[0] == "rm" && !strings.HasPrefix(rest[1], "-"):
			res, err = library.RemoveSkillsHow([]string{rest[1]}, len(rest) == 2)
		case len(rest) == 3 && rest[0] == "use-library":
			res, err = library.UseLibrarySkill(rest[1], rest[2])
		case len(rest) == 3 && rest[0] == "keep-own":
			res, err = library.KeepAgentSkill(rest[1], rest[2])
		case len(rest) == 2 && rest[0] == "own-way":
			res, err = library.SetSkillOwnWay(rest[1])
		case len(rest) == 3 && rest[0] == "pick":
			from := ""
			if rest[2] != "library" {
				from = copyPath(rest[2])
			}
			res, err = library.PickSkillCopy(rest[1], from)
		case len(rest) == 3 && rest[0] == "diff":
			return printSkillDiff(rest[1], copyPath(rest[2]))
		case len(rest) >= 2 && rest[0] == "update" && !strings.HasPrefix(rest[1], "-"):
			// a skill changed here is updated only when asked to be, its
			// changed version kept with the backups (#1449); one whose
			// update has new warnings once they were read (Hexguu on X)
			replace, seen, ok := skillUpdateFlags(rest[2:])
			if !ok {
				return fmt.Errorf("usage:\n  %s", libraryUsage)
			}
			var edited *library.EditedError
			var gone *library.GoneError
			var warned *library.WarnedError
			if res, err = library.UpdateSkillSeen(rest[1], replace, seen); err == nil {
				fmt.Println(green.Render("✓"), rest[1], "is up to date")
			} else if errors.As(err, &warned) {
				heldUpdate(warned.HeldUpdate, replace)
				return fmt.Errorf("%s isn't updated", rest[1])
			} else if errors.As(err, &edited) {
				err = fmt.Errorf("%w\n  magpie library skill update %s --replace-edits  takes the fetched one in its place, keeping yours with the backups", err, rest[1])
			} else if errors.As(err, &gone) {
				// removed there: said, with how to take it out; it's kept till then
				fmt.Println(amber.Render("!"), err)
				fmt.Println(muted.Render("  magpie library skill rm " + rest[1] + "  takes it out (its folder goes to the backups)"))
				return nil
			}
		case len(rest) == 1 && rest[0] == "update":
			// and the skills a folder taken whole added since (vizmoe42 on X)
			if res, err = library.UpdateSkills(); err == nil && len(res.Installed) > 0 {
				fmt.Println(green.Render("✓"), "added from their repositories:", strings.Join(res.Installed, ", "))
			}
		case (len(rest) == 2 || len(rest) == 3) && rest[0] == "how":
			how, agent := rest[1], ""
			if len(rest) == 3 {
				agent = rest[2]
			}
			if how == "default" {
				if agent == "" {
					return fmt.Errorf("usage:\n  %s", libraryUsage)
				}
				how = ""
			}
			res, err = library.SetSkillHow(agent, how)
		case len(rest) == 2 && rest[0] == "where" && (rest[1] == library.SkillsInAgents || rest[1] == library.SkillsInShared):
			res, err = library.SetSkillsWhere(rest[1])
		case len(rest) == 2 && rest[0] == "auto-update" && (rest[1] == "on" || rest[1] == "off"):
			res, err = library.SetAutoUpdateSkills(rest[1] == "on")
		case len(rest) == 2 && rest[0] == "skip-found" && !strings.HasPrefix(rest[1], "-"):
			// agents whose skills aren't looked for (windy on Discord)
			var ids []string
			if rest[1] != "none" {
				for _, q := range strings.Split(rest[1], ",") {
					id, err := library.Takes(strings.TrimSpace(q), "skills")
					if err != nil {
						return err
					}
					ids = append(ids, id)
				}
			}
			if err := library.SetFoundSkip(ids); err != nil {
				return err
			}
			if len(ids) == 0 {
				fmt.Println(green.Render("✓"), "skills are looked for in every agent")
			} else {
				fmt.Println(green.Render("✓"), "skills aren't looked for in:", strings.Join(ids, ", "))
			}
			return nil
		default:
			return fmt.Errorf("usage:\n  %s", libraryUsage)
		}
	case "native":
		return libraryNativeCmd(rest)
	case "rtk":
		return rtkCmd(rest)
	case "project", "projects":
		return libraryProjectCmd(rest)
	case "plugin", "plugins":
		return libraryPluginCmd(rest)
	case "help", "-h", "--help":
		fmt.Print("  " + libraryUsage)
		return nil
	default:
		return fmt.Errorf("no library command %q\n  %s", sub, libraryUsage)
	}
	if err != nil {
		return err
	}
	if unused != "" && len(res.Changed) == 0 && len(res.Problems) == 0 {
		// a server added with no agents= is given to none, which isn't
		// every agent having it already
		fmt.Println(green.Render("✓"), unused, "is in the library, given to no agent yet")
		fmt.Println(muted.Render("  magpie library mcp agents " + unused + " <a,b…> gives it to them"))
		return nil
	}
	printLibraryResult(res, assigned)
	return nil
}

// removeEverySkill is magpie library skill rm --all [--yes] (#449): every
// skill out of the library, each as rm takes one. It asks first on a
// terminal; with no terminal to ask on, only --yes takes them. A library
// with no skills is said, and answers a nil result.
func removeEverySkill(args []string) (*library.Result, error) {
	yes, keep := false, true
	for _, a := range args {
		switch a {
		case "--all":
		case "--no-backup":
			keep = false
		case "--yes", "-y":
			yes = true
		default:
			return nil, fmt.Errorf("usage:\n  %s", libraryUsage)
		}
	}
	v, err := library.Read(nil)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, s := range v.Skills {
		names = append(names, s.Name)
	}
	if len(names) == 0 {
		fmt.Println(green.Render("✓"), "the library has no skills")
		return nil, nil
	}
	if !yes {
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			return nil, fmt.Errorf("this removes all %s; run it with --yes to do so without being asked", plural(len(names), "skill"))
		}
		where := "Folders magpie keeps go to its backups"
		if !keep {
			where = "Folders magpie keeps are deleted, with no backup"
		}
		fmt.Printf("Remove all %s (%s) from the library and every agent? %s; folders of your own are only unlinked. [y/N] ",
			plural(len(names), "skill"), strings.Join(names, ", "), where)
		line, _ := stdin().ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			return nil, fmt.Errorf("nothing removed")
		}
	}
	res, err := library.RemoveSkillsHow(names, keep)
	if err != nil {
		return nil, err
	}
	gone := 0
	for _, n := range names {
		if !slices.ContainsFunc(res.Unremoved, func(p library.Problem) bool { return p.What == "skill:"+n }) {
			gone++
		}
	}
	fmt.Println(green.Render("✓"), plural(gone, "skill"), "removed")
	return res, nil
}

// removeGoneSkills is magpie library skill rm --gone: every skill an
// update or a check found its source without, asked about first, naming
// the ones changed here.
func removeGoneSkills(args []string) (*library.Result, error) {
	yes, keep := false, true
	for _, a := range args {
		switch a {
		case "--gone":
		case "--no-backup":
			keep = false
		case "--yes", "-y":
			yes = true
		default:
			return nil, fmt.Errorf("usage:\n  %s", libraryUsage)
		}
	}
	v, err := library.Read(nil)
	if err != nil {
		return nil, err
	}
	var names, shown []string
	for _, s := range v.Skills {
		if s.Gone == "" {
			continue
		}
		names = append(names, s.Name)
		if s.Edited {
			shown = append(shown, s.Name+" (changed here)")
		} else {
			shown = append(shown, s.Name)
		}
	}
	if len(names) == 0 {
		fmt.Println(green.Render("✓"), "no skill is removed from its source", muted.Render("(magpie library skill update finds them)"))
		return nil, nil
	}
	if !yes {
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			return nil, fmt.Errorf("this removes %s removed from their source; run it with --yes to do so without being asked", plural(len(names), "skill"))
		}
		where := "The library's folders go to magpie's backups."
		if !keep {
			where = "The library's folders are deleted, with no backup."
		}
		fmt.Printf("Remove %s removed from their source (%s) from the library and every agent? %s [y/N] ",
			plural(len(names), "skill"), strings.Join(shown, ", "), where)
		line, _ := stdin().ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			return nil, fmt.Errorf("nothing removed")
		}
	}
	res, err := library.RemoveGoneSkillsHow(names, keep)
	if err != nil {
		return nil, err
	}
	n := 0
	for _, name := range names {
		if !slices.ContainsFunc(res.Unremoved, func(p library.Problem) bool { return p.What == "skill:"+name }) {
			n++
		}
	}
	fmt.Println(green.Render("✓"), plural(n, "skill"), "removed")
	return res, nil
}

// agentList is a comma list of agents; none (or nothing) is no agent.
func agentList(s string) []string {
	out := []string{}
	for _, a := range strings.Split(s, ",") {
		if a = strings.TrimSpace(a); a != "" && a != "none" {
			out = append(out, a)
		}
	}
	return out
}

// libraryAgents is agentList with each agent's id, refused when the library
// has no place in it for kind.
func libraryAgents(s, kind string) ([]string, error) {
	out := []string{}
	for _, a := range agentList(s) {
		id, err := library.Takes(a, kind)
		if err != nil {
			return nil, err
		}
		// one in a stopped WSL distro is recorded, and written there once
		// the distro runs: asking would start it (#3896)
		if d := library.AsleepIn(id); d != "" {
			fmt.Fprintln(os.Stderr, amber.Render("!"), muted.Render("WSL "+d+" isn't running: "+id+" is recorded, and magpie writes it there once it sees the distro running"))
		}
		out = append(out, id)
	}
	return out, nil
}

func printLibraryResult(res *library.Result, assigned bool) {
	if assigned && len(res.Changed) == 0 && len(library.Failed(res.Problems)) == 0 {
		fmt.Println(green.Render("✓"), "agent selection saved in the library")
	} else if len(res.Changed) == 0 {
		fmt.Println(green.Render("✓"), "every agent already has it")
	} else {
		fmt.Println(green.Render("✓"), "written into", strings.Join(res.Changed, ", "))
	}
	for _, p := range res.Problems {
		printProblem(p)
		if n, ok := strings.CutPrefix(p.What, "skill:"); ok && p.Own {
			fmt.Println(muted.Render("  use the library's (the agent's kept aside): magpie library skill use-library " + n + " " + p.Agent))
			fmt.Println(muted.Render("  or keep the agent's:                       magpie library skill keep-own " + n + " " + p.Agent))
		}
	}
	if len(res.Updated) > 0 {
		fmt.Println(green.Render("✓"), "up to date:", strings.Join(res.Updated, ", "))
	}
	for _, p := range res.Unupdated {
		fmt.Println(amber.Render("!"), strings.TrimPrefix(p.What, "skill:"), muted.Render("not updated:"), p.Error)
	}
	for _, h := range res.Warned {
		heldUpdate(h, false)
	}
	if len(res.Gone) > 0 {
		fmt.Println(amber.Render("!"), "removed from their source:", strings.Join(res.Gone, ", "))
		fmt.Println(muted.Render("  kept here till you take them out: magpie library skill rm --gone"))
	}
	for _, p := range res.Unremoved {
		fmt.Println(amber.Render("!"), strings.TrimPrefix(p.What, "skill:"), muted.Render("not removed:"), p.Error)
	}
	for _, m := range res.Missing {
		fmt.Println(amber.Render("!"), "the library no longer has", m)
	}
	if res.Backup != "" {
		fmt.Println(muted.Render("  what was there before is kept in " + res.Backup))
	}
}

func libraryStatus() error {
	v, err := library.Read(nil)
	if err != nil {
		return err
	}
	on := func(ids []string) string {
		if len(ids) == 0 {
			return muted.Render("no agent")
		}
		return strings.Join(ids, ", ")
	}
	// a skill's or server's agents as the page lists them (windy on
	// Discord): those here, and one not installed here only while it still
	// holds that kind, to be taken out. A tick for an agent that isn't
	// here is kept in the library for the day it is, and not listed.
	listed := map[string]library.AgentView{}
	for _, a := range v.Agents {
		listed[a.ID] = a
	}
	here := func(ids []string, holds func(library.AgentView) string) []string {
		out := []string{}
		for _, id := range ids {
			a, ok := listed[id]
			switch {
			case !ok:
			case !a.Gone:
				out = append(out, id)
			case holds(a) != "":
				out = append(out, id+muted.Render(" (not installed here)"))
			}
		}
		return out
	}
	skillsOf := func(a library.AgentView) string { return a.Skills }
	mcpOf := func(a library.AgentView) string { return a.MCP }
	fmt.Println(bold.Render("Instructions"))
	var to []string
	for _, a := range v.Instructions.Agents {
		if a.On {
			to = append(to, a.Agent)
		}
	}
	if strings.TrimSpace(v.Instructions.Shared) == "" {
		fmt.Println(" ", muted.Render("none yet · magpie library instructions set <file>"))
	} else {
		fmt.Printf("  %d lines → %s\n", strings.Count(strings.TrimRight(v.Instructions.Shared, "\n"), "\n")+1, on(to))
	}
	for _, a := range v.Instructions.Agents {
		if a.Edited {
			fmt.Println(" ", amber.Render("!"), a.Agent, muted.Render("magpie's part was edited in "+a.Path))
		}
	}
	fmt.Println(bold.Render("MCP servers"))
	if len(v.Servers) == 0 {
		fmt.Println(" ", muted.Render("none yet"))
	}
	for _, s := range v.Servers {
		what := s.URL
		if s.Command != "" {
			what = strings.TrimSpace(s.Command + " " + strings.Join(s.Args, " "))
		}
		fmt.Printf("  %s %s → %s\n", bold.Render(s.Name), muted.Render(what), on(here(s.Agents, mcpOf)))
		if s.Local {
			fmt.Println("   ", muted.Render("not synced: a sync never carries it to your other computers · magpie library mcp local "+s.Name+" off"))
		}
		if sh := s.Shared; sh != nil {
			fmt.Println("   ", muted.Render("this computer's own command; the others run "+strings.TrimSpace(sh.Command+" "+strings.Join(sh.Args, " "))+" · magpie library mcp here "+s.Name+" off"))
		}
		if s.Hub == library.HubDirect {
			fmt.Println("   ", muted.Render("direct: each agent's own entry, never through the hub · magpie library mcp hub "+s.Name+" shared"))
		}
		for a, e := range s.Problems {
			fmt.Println("   ", amber.Render("!"), a, muted.Render(e))
		}
	}
	if v.MCPHub {
		var given []string
		keep := map[string][]string{}
		for _, a := range v.Agents {
			switch a.Hub {
			case "":
			case "on":
				given = append(given, a.ID)
			default:
				keep[a.Hub] = append(keep[a.Hub], a.ID)
			}
		}
		fmt.Printf("  %s → %s\n", bold.Render("magpie")+muted.Render(" (one server in place of these, at "+v.HubPath+"<agent>)"), on(given))
		for _, why := range []string{"no-remote", "commands", "taken", "own"} {
			if len(keep[why]) == 0 {
				continue
			}
			say := map[string]string{
				"no-remote": "keeps each server's own entry, so its servers stay when it leaves magpie's gateway",
				"commands":  "runs only servers it starts as a command, so it keeps each server's own entry",
				"taken":     "a library server is called magpie, so each agent keeps each server's own entry",
				"own":       "has an MCP server called magpie of its own, so it keeps each server's own entry",
			}[why]
			fmt.Println("   ", amber.Render("!"), strings.Join(keep[why], ", "), muted.Render(say))
		}
	}
	var found, own []string
	for _, f := range v.FoundServers {
		if f.Own {
			own = append(own, f.Server.Name+muted.Render(" ("+strings.Join(f.Server.Agents, ", ")+"'s own)"))
		} else {
			found = append(found, f.Server.Name+muted.Render(" ("+strings.Join(f.Server.Agents, ", ")+")"))
		}
	}
	if len(found) > 0 {
		fmt.Println(" ", muted.Render("in your agents, not in the library:"), strings.Join(found, ", "))
	}
	if len(own) > 0 {
		fmt.Println(" ", muted.Render("added by the agent itself, left as they are:"), strings.Join(own, ", "))
	}
	fmt.Println(bold.Render("Skills"))
	if len(v.Skills) == 0 {
		fmt.Println(" ", muted.Render("none yet"))
	}
	for _, s := range v.Skills {
		fmt.Printf("  %s → %s\n", bold.Render(s.Name), on(here(s.Agents, skillsOf)))
		if s.Missing {
			fmt.Println("   ", amber.Render("!"), muted.Render("its folder is gone"))
		}
		if s.Gone != "" {
			fmt.Println("   ", amber.Render("!"), muted.Render("removed from "+s.Source+" · magpie library skill rm --gone"))
		}
		if s.OffHere {
			fmt.Println("   ", muted.Render("off on this computer · magpie library skill on-here "+s.Name))
		}
		missing, ungiven, agents := library.CallsApart(s.Calls)
		if len(missing) > 0 {
			fmt.Println("   ", muted.Render("calls "+strings.Join(missing, ", ")+", not in the library yet · magpie library skill add-calls "+s.Name))
		}
		if len(ungiven) > 0 {
			fmt.Println("   ", muted.Render("calls "+strings.Join(ungiven, ", ")+", not given to "+strings.Join(agents, ", ")))
		}
	}
	fmt.Println(muted.Render("  kept in " + v.Dir + " · magpie library help"))
	return nil
}

// rtkCmd is magpie library rtk …: RTK's hook in each agent.
func rtkCmd(args []string) error {
	var v *library.RTKView
	switch {
	case len(args) == 0:
		v = library.ReadRTK()
	case len(args) == 1 && args[0] == "install":
		fmt.Println(muted.Render("installing rtk…"))
		var err error
		if v, err = library.InstallRTK(); err != nil {
			return err
		}
	case len(args) == 2 && args[0] == "install":
		fmt.Println(muted.Render("installing rtk in WSL " + args[1] + "…"))
		var err error
		if v, err = library.InstallRTKIn(args[1]); err != nil {
			return err
		}
	case len(args) == 1 && args[0] == "path":
		var err error
		if v, err = library.PathRTK(); err != nil {
			return err
		}
	case len(args) == 1 && args[0] == "upgrade":
		fmt.Println(muted.Render("upgrading rtk…"))
		var err error
		if v, err = library.UpgradeRTK(); err != nil {
			return err
		}
	case len(args) == 2 && (args[0] == "on" || args[0] == "off"):
		id, err := library.RTKTakes(args[1])
		if err != nil {
			return err
		}
		if v, err = library.SetRTK(id, args[0] == "on"); err != nil {
			return err
		}
	default:
		return fmt.Errorf("usage:\n  %s", libraryUsage)
	}
	if v.Path == "" {
		fmt.Println(amber.Render("!"), "rtk isn't installed —", v.URL)
		if v.Install != "" {
			fmt.Println(muted.Render("  magpie library rtk install runs: " + v.Install))
		}
	} else {
		fmt.Println(bold.Render("RTK"), muted.Render(v.Version+" · "+v.Path))
		v.CheckLatest()
		switch {
		case v.Note != "":
			fmt.Println(amber.Render("  " + v.Note))
		case v.Waiting != "":
			fmt.Println(amber.Render("  RTK "+v.Latest+" is out · waiting for "+v.Waiting), muted.Render("— "+v.Waiting+" has "+v.WaitingHas+" so far, and usually has a release within a few days"))
		case v.Latest != "" && v.Version != "" && library.RTKNewer(v.Latest, v.Version):
			up := "update it the way it was installed"
			switch {
			case v.Upgrade != "":
				up = "magpie library rtk upgrade runs: " + v.Upgrade
			case v.NoUpgrade == "cargo":
				up = "it was installed with cargo, but magpie can't find cargo: install Rust from https://rustup.rs, or run " + v.Manual
			}
			fmt.Println(amber.Render("  RTK "+v.Latest+" is out"), muted.Render("— "+up))
		case len(args) == 1 && args[0] == "upgrade":
			fmt.Println(green.Render("  up to date"))
		}
		if v.OffPath {
			fmt.Println(amber.Render("  rtk isn't on your PATH"), muted.Render("— the agents' hooks run it by name, so RTK does nothing for them"))
			switch {
			case v.PathDir == "":
				fmt.Println(muted.Render("  add " + filepath.Dir(v.Path) + " to PATH in your shell profile"))
			case v.PathLink:
				fmt.Println(muted.Render("  magpie library rtk path links it into " + v.PathDir))
			default:
				fmt.Println(muted.Render("  magpie library rtk path adds " + v.PathDir + " to your user PATH"))
			}
		}
		switch g := v.Gain; {
		case g != nil:
			fmt.Printf("  %d tokens saved over %d commands (%.0f%% on average)\n", g.Saved, g.Commands, g.Pct)
		case v.GainErr != "":
			fmt.Println(amber.Render("  what rtk saved isn't known:"), muted.Render(v.GainErr))
		}
		switch v.CodexSandbox {
		case "elevated":
			fmt.Println(muted.Render("  Codex runs its commands in its Windows sandbox as its own account, so what RTK saves there isn't counted"))
		case "unelevated":
			fmt.Println(muted.Render("  Codex runs its commands in its Windows sandbox, which can't write RTK's history, so what RTK saves there isn't counted"))
		}
	}
	// an agent in WSL runs its distro's rtk
	wslRTK := map[string]library.RTKDistro{}
	for _, d := range v.WSL {
		wslRTK[d.Name] = d
		switch {
		case d.Asleep:
			fmt.Println(muted.Render("  WSL " + d.Name + " isn't running: its agents are left as they are, and magpie doesn't start it"))
		case d.Path == "" && d.Install != "":
			fmt.Println(amber.Render("  rtk isn't installed in WSL "+d.Name), muted.Render("— magpie library rtk install "+d.Name+" runs there: "+d.Install))
		case d.Path == "":
			fmt.Println(amber.Render("  magpie couldn't look for rtk in WSL " + d.Name))
		case d.OffPath:
			fmt.Println(bold.Render("  WSL "+d.Name), muted.Render(d.Version+" · "+d.Path))
			fmt.Println(amber.Render("  rtk isn't on the PATH of WSL "+d.Name+"'s shells"), muted.Render("— add "+d.Path[:strings.LastIndex(d.Path, "/")]+" to PATH in your shell profile there"))
		default:
			fmt.Println(bold.Render("  WSL "+d.Name), muted.Render(d.Version+" · "+d.Path))
		}
	}
	for _, a := range v.Agents {
		mark := muted.Render("off")
		note := ""
		if a.NoHook {
			mark, note = muted.Render(" – "), muted.Render(" — "+a.Blocked)
		}
		path, offPath := v.Path, v.OffPath
		if a.WSL != "" {
			path, offPath = wslRTK[a.WSL].Path, wslRTK[a.WSL].OffPath
		}
		if a.Asleep {
			mark, note = muted.Render(" ? "), muted.Render(" — WSL "+a.WSL+" isn't running")
		}
		if a.On {
			mark = green.Render("on ")
			if path == "" {
				mark, note = amber.Render("on "), muted.Render(" — its hook calls rtk, which isn't installed: install it, or switch this off")
			} else if offPath {
				mark, note = amber.Render("on "), muted.Render(" — its hook can't find rtk on PATH, so it does nothing")
			}
		}
		fmt.Println(" ", mark, a.Name+note)
	}
	if len(v.Agents) == 0 {
		fmt.Println(" ", muted.Render("none of the agents here is one RTK has a hook for"))
	}
	if len(v.Restart) > 0 {
		fmt.Println(muted.Render("  restart " + strings.Join(v.Restart, ", ") + " for it to take effect"))
	}
	if v.Backup != "" {
		fmt.Println(muted.Render("  what was there before is kept in " + v.Backup))
	}
	return nil
}

// takeOverSkills is magpie library skill take-over: the skills named, or
// with --new every one found in the agents that the Library page offers
// to take over, brought into the library's folder. Each taken over is
// said, and where it went.
func takeOverSkills(args []string) (*library.Result, error) {
	names := args
	if slices.Contains(args, "--new") {
		if len(args) != 1 {
			return nil, fmt.Errorf("usage:\n  %s", libraryUsage)
		}
		var err error
		if names, err = library.NewFoundSkills(); err != nil {
			return nil, err
		}
		if len(names) == 0 {
			fmt.Println(muted.Render("No new skill in the agents to take over."))
			return nil, nil
		}
	} else if slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "-") }) {
		return nil, fmt.Errorf("usage:\n  %s", libraryUsage)
	}
	res, err := library.TakeOverSkills(names)
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		if slices.ContainsFunc(res.Unimported, func(p library.Problem) bool { return p.What == "skill:"+n }) {
			continue
		}
		fmt.Println(green.Render("✓"), n, "is in the library:", library.SkillPath(n))
		skillWarnings(n)
	}
	for _, p := range res.Unimported {
		fmt.Println(amber.Render("!"), strings.TrimPrefix(p.What, "skill:"), "stays where it was:", p.Error)
	}
	return res, nil
}

// skillWarnings says what the skill check warns of in the library's skill
// called name, as the page's tag does (Hexguu on X): where, and the words.
func skillWarnings(name string) { checkWarnings(library.ScanSkill(name)) }

// libraryPluginWarnings is skillWarnings of the library's plugin called
// name: its skills, commands, hooks and servers are read as a skill's
// files are.
func libraryPluginWarnings(name string) { checkWarnings(library.ScanPlugin(name)) }

func checkWarnings(r *skillscan.Report, err error) {
	if err != nil || r.Warns() == 0 {
		return
	}
	fmt.Println(" ", amber.Render("!"), "the skill check warns of its files (local rules, which can be wrong); look before an agent uses it:")
	printWarnings(r)
}

// skillUpdateFlags reads what follows the name in magpie library skill update.
func skillUpdateFlags(args []string) (replace bool, seen string, ok bool) {
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--replace-edits":
			replace = true
		case args[i] == "--seen" && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-"):
			i++
			seen = args[i]
		default:
			return false, "", false
		}
	}
	return replace, seen, true
}

// heldUpdate says an update that waits for its new warnings to be read:
// what they are, and how it is made then.
func heldUpdate(h library.HeldUpdate, replace bool) {
	if h.ID != "" {
		// a new one of a folder taken whole, which the page offers
		fmt.Println(amber.Render("!"), h.Name, muted.Render("not added:"), "it is new in its repository and the skill check warns of its files (local rules, which can be wrong):")
		printWarnings(h.Report)
		return
	}
	again := "magpie library skill update " + quoteArg(h.Name)
	if replace {
		again += " --replace-edits"
	}
	printHeld(h, "skill check", again)
}

// heldPluginUpdate is heldUpdate for a plugin's.
func heldPluginUpdate(h library.HeldUpdate) {
	printHeld(h, "plugin check", "magpie library plugin update "+quoteArg(h.Name))
}

func printHeld(h library.HeldUpdate, check, again string) {
	fmt.Println(amber.Render("!"), h.Name, muted.Render("not updated:"), "the update has warnings of the "+check+" that the version here doesn't (local rules, which can be wrong):")
	printEveryWarning(h.Report)
	fmt.Println(muted.Render("  " + again + " --seen " + h.Seen + "  updates it all the same"))
}

// heldInstall says an install that waits for the warnings of what it
// fetched to be read, which no list showed.
func heldInstall(e *library.UnseenError, check, again string) {
	for _, h := range e.Held {
		fmt.Println(amber.Render("!"), h.Name, muted.Render("not installed:"), "the "+check+" warns of its files (local rules, which can be wrong); look before it is installed:")
		printEveryWarning(h.Report)
	}
	fmt.Println(muted.Render("  " + again + " --seen " + e.Seen() + "  installs it all the same"))
}

// printEveryWarning is each warning found: a --seen takes them all.
func printEveryWarning(r *skillscan.Report) {
	for _, f := range r.Findings {
		printFinding(f)
	}
	if r.More > 0 {
		fmt.Println(muted.Render(fmt.Sprintf("    and %d more", r.More)))
	}
}

// printWarnings is a check's first warnings: where, and the words.
func printWarnings(r *skillscan.Report) {
	const shown = 3
	n := 0
	for _, f := range r.Findings {
		if f.Level != skillscan.Warn {
			continue
		}
		if n++; n <= shown {
			printFinding(f)
		}
	}
	if n > shown {
		fmt.Println(muted.Render(fmt.Sprintf("    and %d more", n-shown)))
	}
}

func printFinding(f skillscan.Finding) {
	at := f.File
	if f.Line > 0 {
		at += fmt.Sprintf(":%d", f.Line)
	}
	// the words and the file's name are a stranger's: no escape in them
	// reaches the terminal, where it could wipe this very line
	fmt.Println(muted.Render("    " + termsafe.Text(strings.ReplaceAll(at, "\n", " ")+"  "+f.Text)))
}

// handOverSkills is magpie library skill hand-over: the skills named, or
// with --all every one the library keeps in ~/.agents/skills, moved into
// the library's folder. Each moved is said, and where it went.
func handOverSkills(args []string) (*library.Result, error) {
	names := args
	if slices.Contains(args, "--all") {
		if len(args) != 1 {
			return nil, fmt.Errorf("usage:\n  %s", libraryUsage)
		}
		var err error
		if names, err = library.SharedSkills(); err != nil {
			return nil, err
		}
		if len(names) == 0 {
			fmt.Println(muted.Render("No skill of the library's is kept in ~/.agents/skills."))
			return nil, nil
		}
	} else if slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "-") }) {
		return nil, fmt.Errorf("usage:\n  %s", libraryUsage)
	}
	res, err := library.HandOverSkills(names)
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		if slices.ContainsFunc(res.Unmoved, func(p library.Problem) bool { return p.What == "skill:"+n }) {
			continue
		}
		fmt.Println(green.Render("✓"), n, "is in the library's folder:", library.SkillPath(n))
	}
	for _, p := range res.Unmoved {
		fmt.Println(amber.Render("!"), strings.TrimPrefix(p.What, "skill:"), "stays where it was:", p.Error)
	}
	return res, nil
}

// copyPath is an agent's copy's path as the library lists it: absolute,
// "~/" the home folder.
func copyPath(p string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		if h, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(h, rest)
		}
	}
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

// printSkillDiff prints what differs between the library's skill and an
// agent's own copy of it, file by file (#9872): "-" the library's, "+"
// the copy's.
func printSkillDiff(name, path string) error {
	ds, err := library.SkillCopyDiff(name, path)
	if err != nil {
		return err
	}
	if len(ds) == 0 {
		fmt.Println(green.Render("✓"), "the same files")
		return nil
	}
	for _, d := range ds {
		fmt.Println(muted.Render("── " + d.Path))
		if d.Binary {
			fmt.Println("  (not text: the two differ)")
			continue
		}
		for _, l := range d.Lines {
			switch l.Op {
			case "-":
				fmt.Println(amber.Render("- " + l.Text))
			case "+":
				fmt.Println(green.Render("+ " + l.Text))
			case "…":
				fmt.Println(muted.Render("  …"))
			default:
				fmt.Println("  " + l.Text)
			}
		}
		if d.Cut {
			fmt.Println(muted.Render("  … (too long to show whole)"))
		}
	}
	return nil
}

func libraryUsageErr() error { return fmt.Errorf("usage:\n  %s", libraryUsage) }

// instrExtraCmd is magpie library instructions extra …: what one agent
// gets besides the shared instructions, listed, shown, set or taken out.
// Agents reading one file (Same) are one row, and the text is kept for
// the row's agent, whose part the file holds.
func instrExtraCmd(args []string) error {
	// --json, before a "--" that ends the options, asks for JSON, and only
	// a form that changes nothing takes it
	end := slices.Index(args, "--")
	if end < 0 {
		end = len(args)
	}
	head := slices.DeleteFunc(slices.Clone(args[:end]), func(a string) bool { return a == "--json" })
	asJSON := len(head) < end
	args = append(head, args[end:]...)
	if asJSON && len(args) > 1 {
		return errors.New("--json goes only with what shows them (instructions extra --json, instructions extra <agent> --json): nothing was changed")
	}
	if len(args) > 0 && strings.HasPrefix(args[0], "-") {
		return libraryUsageErr()
	}
	v, err := library.ReadInstructions()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		return listInstrExtra(v, asJSON)
	}
	row, err := instrRow(v, args[0])
	if err != nil {
		return err
	}
	if len(args) == 1 {
		if asJSON {
			e := json.NewEncoder(os.Stdout)
			e.SetIndent("", "  ")
			return e.Encode(extraJSON(row))
		}
		if row.Extra == "" {
			fmt.Println(muted.Render("Nothing for " + row.Agent + " besides the shared instructions · magpie library instructions extra " + row.Agent + " <text…>"))
			return nil
		}
		fmt.Println(bold.Render(row.Name), muted.Render(row.Path))
		if !row.On {
			fmt.Println(amber.Render("!"), muted.Render("not switched on for instructions, so not written into its file · magpie library instructions agents …"))
		}
		fmt.Println(row.Extra)
		return nil
	}
	text, err := instrTextArg(args[1:], true, libraryUsageErr)
	if err != nil {
		return err
	}
	// a twin's own text is taken out with this one set only when it is
	// the same text, or the row stood in with it and is emptied; one that
	// differs refuses the change (library's twinExtrasToDrop). Said so
	// when what went had held something else.
	had := map[string]string{}
	for _, s := range row.Same {
		had[s] = library.ExtraText(s)
	}
	res, err := library.SaveInstructions(library.InstructionsChange{Extra: map[string]*string{row.Agent: &text}})
	if err != nil {
		return err
	}
	for _, s := range row.Same {
		if x := had[s]; x != "" && x != strings.TrimSpace(text) && library.ExtraText(s) == "" {
			fmt.Println(amber.Render("!"), muted.Render(s+" reads the same file and its own text, which the row showed, was taken out with it (kept in the backup)"))
		}
	}
	if !strings.EqualFold(args[0], row.Agent) && slices.ContainsFunc(row.Same, func(s string) bool { return strings.EqualFold(s, args[0]) }) {
		fmt.Println(muted.Render(args[0] + " reads the file of " + row.Agent + " (" + row.Path + "): it was kept for " + row.Agent + ", the file's owner, and both read it"))
	}
	if strings.TrimSpace(text) == "" {
		fmt.Println(green.Render("✓"), row.Agent, "gets nothing besides the shared instructions now")
	} else {
		fmt.Println(green.Render("✓"), row.Agent, "gets this besides the shared instructions")
	}
	if !row.On {
		fmt.Println(amber.Render("!"), row.Agent, "isn't switched on for instructions, so nothing is written into its file till it is:")
		fmt.Println(muted.Render("  magpie library instructions agents <a,b…>  (the agents on now, and " + row.Agent + ")"))
	}
	return printInstrResult(res)
}

// instrTextArg reads the text argument(s) of instructions extra: a plain
// phrase, -- followed by a non-empty phrase (so a word starting with - isn't
// mistaken for a switch), --file <f>, - (stdin), "" or (when allowNone) none.
// Bare "--" and unknown switches are refused so nothing is written or cleared
// by mistake.
func instrTextArg(rest []string, allowNone bool, usage func() error) (string, error) {
	if len(rest) == 0 {
		return "", usage()
	}
	dash := func(a string) bool { return strings.HasPrefix(a, "-") }
	switch {
	case rest[0] == "--":
		if len(rest) == 1 {
			return "", errors.New("give the text after -- (or use \"\" or none to take it out): nothing was changed")
		}
		return strings.Join(rest[1:], " "), nil
	case len(rest) == 1 && rest[0] == "-":
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			return "", err
		}
		return string(b), nil
	case len(rest) == 2 && rest[0] == "--file":
		b, err := os.ReadFile(rest[1])
		if err != nil {
			return "", err
		}
		return string(b), nil
	case len(rest) == 1 && (rest[0] == "" || allowNone && rest[0] == "none"):
		return "", nil
	case slices.ContainsFunc(rest, func(a string) bool { return a == "--help" || a == "-h" }):
		return "", usage()
	case slices.ContainsFunc(rest, dash):
		return "", fmt.Errorf("%s isn't an option here: a text with a word starting with - goes after --, or in --file <f> or - (standard input); nothing was changed", rest[slices.IndexFunc(rest, dash)])
	default:
		return strings.Join(rest, " "), nil
	}
}

// printProblem prints one thing a change couldn't give an agent: a write
// that failed with a !, and one the agent can't take by what it is
// (library.Problem.Unfit, as Claude Desktop off magpie's gateway and a
// remote server) muted, as a note and not a failure (WaiooT on X)
func printProblem(p library.Problem) {
	if p.Unfit {
		fmt.Println(muted.Render("·"), p.Agent, muted.Render(p.What+": "+p.Error))
		return
	}
	fmt.Println(amber.Render("!"), p.Agent, muted.Render(p.What+":"), p.Error)
}

// printInstrResult prints what was written and what wasn't, and is an
// error when anything wasn't: a project or agent left as it was is not
// done, and a script told it succeeded would go on as if it were.
func printInstrResult(res *library.Result) error {
	if res == nil {
		return nil
	}
	if len(res.Changed) > 0 {
		fmt.Println(green.Render("✓"), "written into", strings.Join(res.Changed, ", "))
	}
	var names []string
	for _, p := range res.Problems {
		printProblem(p)
		if !p.Unfit && !slices.Contains(names, p.Agent) {
			names = append(names, p.Agent)
		}
	}
	if len(names) == 0 {
		return nil
	}
	return fmt.Errorf("not written everywhere: %s left as they were (see above)", strings.Join(names, ", "))
}

// instrRow is the Instructions page's row of the agent named a: its own
// row, or one it shares a file in (Same), by id, or by name through
// library.Takes. An agent with no row is refused: nothing is written.
func instrRow(v *library.InstructionsView, a string) (library.AgentInstructions, error) {
	find := func(id string) (library.AgentInstructions, bool) {
		for _, r := range v.Agents {
			if strings.EqualFold(r.Agent, id) || slices.ContainsFunc(r.Same, func(s string) bool { return strings.EqualFold(s, id) }) {
				return r, true
			}
		}
		return library.AgentInstructions{}, false
	}
	if r, ok := find(a); ok {
		return r, nil
	}
	if id, err := library.Takes(a, "instructions"); err == nil {
		if r, ok := find(id); ok {
			return r, nil
		}
	}
	return library.AgentInstructions{}, fmt.Errorf("magpie writes no instructions file for %s here (magpie library instructions extra lists the agents that have one): nothing was changed", a)
}

func extraJSON(r library.AgentInstructions) map[string]any {
	same := r.Same
	if same == nil {
		same = []string{}
	}
	return map[string]any{"agent": r.Agent, "name": r.Name, "same": same, "on": r.On, "path": r.Path, "text": r.Extra}
}

// listInstrExtra prints the rows that get something besides the shared
// instructions.
func listInstrExtra(v *library.InstructionsView, asJSON bool) error {
	out := []map[string]any{}
	var rows []library.AgentInstructions
	for _, r := range v.Agents {
		if r.Extra != "" {
			rows = append(rows, r)
			out = append(out, extraJSON(r))
		}
	}
	if asJSON {
		e := json.NewEncoder(os.Stdout)
		e.SetIndent("", "  ")
		return e.Encode(out)
	}
	if len(rows) == 0 {
		fmt.Println(muted.Render("No agent gets anything besides the shared instructions · magpie library instructions extra <agent> <text…>"))
		return nil
	}
	for _, r := range rows {
		on := green.Render("on")
		if !r.On {
			on = amber.Render("off")
		}
		ids := r.Agent
		if len(r.Same) > 0 {
			ids += " (with " + strings.Join(r.Same, ", ") + ")"
		}
		fmt.Println(bold.Render(ids), on, muted.Render(r.Path))
		fmt.Println(" ", strings.ReplaceAll(r.Extra, "\n", "\n  "))
	}
	return nil
}

// instrTakeEditsCmd is magpie library instructions take-edits …: whether
// what an agent changes in its own file goes into the library by itself, as
// the switch under the Instructions page's Advanced.
func instrTakeEditsCmd(args []string) error {
	if len(args) > 1 || len(args) == 1 && args[0] != "on" && args[0] != "off" {
		return libraryUsageErr()
	}
	const what = "agents' own edits taken into the library automatically:"
	if len(args) == 0 {
		on, err := library.TakesInstrEdits()
		if err != nil {
			return err
		}
		fmt.Println(what, onOff(on))
		return nil
	}
	on := args[0] == "on"
	res, err := library.SetTakeInstrEdits(on)
	if err != nil {
		return err
	}
	fmt.Println(green.Render("✓"), what, onOff(on))
	return printInstrResult(res)
}

// instrMemoryCmd is magpie library instructions memory …: whether
// memory's summary goes into the instructions, and whether it gives each
// memory's why, as the Memory page's switches (POST /api/memory/digest).
func instrMemoryCmd(args []string) error {
	why := len(args) > 0 && args[0] == "why"
	if why {
		args = args[1:]
	}
	if len(args) > 1 || len(args) == 1 && args[0] != "on" && args[0] != "off" {
		return libraryUsageErr()
	}
	if len(args) == 0 {
		on, agents, err := library.MemoryInInstructions()
		if err != nil {
			return err
		}
		omit, err := memory.DigestOmitWhy()
		if err != nil {
			return err
		}
		if why {
			fmt.Println("each memory's why:", onOff(!omit))
			return nil
		}
		fmt.Println("memory's summary in the instructions:", onOff(on))
		if len(agents) == 0 {
			fmt.Println(muted.Render("  no agent is switched on for instructions · magpie library instructions agents <a,b…>"))
		} else {
			fmt.Println(muted.Render("  for " + strings.Join(agents, ", ")))
		}
		fmt.Println(muted.Render("  each memory's why: " + onOff(!omit)))
		return nil
	}
	on := args[0] == "on"
	var res *library.Result
	var err error
	if why {
		res, err = library.SetMemoryDigestOmitWhy(!on)
	} else {
		res, err = library.SetMemoryInInstructions(on)
		if err == nil && on {
			// the summary the agents get is the one last published: one
			// never published yet is published now
			var r2 *library.Result
			if r2, err = library.PublishMemory(false); r2 != nil {
				res = mergeResults(res, r2)
			}
		}
	}
	if err != nil {
		return err
	}
	if why {
		fmt.Println(green.Render("✓"), "each memory's why:", onOff(on))
	} else {
		fmt.Println(green.Render("✓"), "memory's summary in the instructions:", onOff(on))
	}
	return printInstrResult(res)
}

func mergeResults(a, b *library.Result) *library.Result {
	if a == nil {
		return b
	}
	for _, c := range b.Changed {
		if !slices.Contains(a.Changed, c) {
			a.Changed = append(a.Changed, c)
		}
	}
	a.Problems = append(a.Problems, b.Problems...)
	return a
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}
