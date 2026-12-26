package cli

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/skillscan"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
)

// checkOf is what the check reads of one kind, under the name a terminal
// gives it.
type checkOf struct {
	kind string
	what string // of several, for the list
	one  func(string) (*skillscan.Report, error)
	all  func() (map[string]library.ScanSummary, error)
}

// libraryChecks are the tags the Library page has on its rows, in the
// page's order: the library's own first, then what only the agents have.
var libraryChecks = []checkOf{
	{"skill", "skills", library.ScanSkill, library.ScanSkills},
	{"plugin", "plugins", library.ScanPlugin, library.ScanPlugins},
	{"mcp", "MCP servers", library.ScanServer, library.ScanServers},
	{"subagent", "subagents", library.ScanSubagent, library.ScanSubagents},
	{"command", "commands", library.ScanCommand, library.ScanCommands},
	{"found-skill", "skills outside the library", library.ScanFoundSkill, library.ScanFoundSkills},
	{"found-mcp", "MCP servers outside the library", library.ScanFoundServer, library.ScanFoundServers},
	{"found-plugin", "plugins installed in the agents themselves", library.ScanFoundPlugin, library.ScanFoundPlugins},
}

var errCheckUsage = errors.New("usage: magpie library check [--json]\n       magpie library check skill|plugin|mcp|subagent|command|found-skill|found-mcp|found-plugin <name> [--json]")

// checkCmd is magpie library check: what the check's local rules find in
// what the agents run or read (#11227). It changes nothing. Rows with
// nothing found aren't listed, and none is said to be safe.
func checkCmd(args []string) error {
	asJSON := false
	args = slices.DeleteFunc(slices.Clone(args), func(a string) bool {
		if a == "--json" {
			asJSON = true
		}
		return a == "--json"
	})
	if slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "-") }) {
		return errCheckUsage
	}
	switch len(args) {
	case 0:
		return checkAll(asJSON)
	case 2:
		i := slices.IndexFunc(libraryChecks, func(c checkOf) bool { return c.kind == args[0] })
		if i < 0 {
			return errCheckUsage
		}
		return checkOne(libraryChecks[i], args[1], asJSON)
	}
	return errCheckUsage
}

func checkAll(asJSON bool) error {
	found := map[string]map[string]library.ScanSummary{}
	if skillscan.On() {
		for _, c := range libraryChecks {
			m, err := c.all()
			if err != nil {
				return fmt.Errorf("the check of the %s: %w", c.what, err)
			}
			found[c.kind] = m
		}
	}
	if asJSON {
		return printCheckJSON(struct {
			Off   bool                                      `json:"off,omitempty"`
			Found map[string]map[string]library.ScanSummary `json:"found"`
		}{!skillscan.On(), found})
	}
	if !skillscan.On() {
		sayCheckOff()
		return nil
	}
	any := false
	for _, c := range libraryChecks {
		m := found[c.kind]
		if len(m) == 0 {
			continue
		}
		any = true
		names := make([]string, 0, len(m))
		for n := range m {
			names = append(names, n)
		}
		// the ones with warnings first
		slices.SortFunc(names, func(a, b string) int {
			if x := m[b].Warns - m[a].Warns; x != 0 {
				return x
			}
			return strings.Compare(a, b)
		})
		fmt.Println(c.what)
		for _, n := range names {
			s, mark := m[n], muted.Render("·")
			if s.Warns > 0 {
				mark = amber.Render("!")
			}
			fmt.Println(" ", mark, oneLine(n), muted.Render(counted(s)+": "+strings.Join(s.Kinds, ", ")))
			fmt.Println(muted.Render("      magpie library check " + c.kind + " " + quoteArg(oneLine(n))))
		}
	}
	if !any {
		fmt.Println("The check found nothing in the library, or in the agents' own skills, MCP servers and plugins.")
	}
	fmt.Println(muted.Render("Local rules, which can miss things and can be wrong. Nothing was sent or changed."))
	return nil
}

func checkOne(c checkOf, name string, asJSON bool) error {
	r, err := c.one(name)
	if err != nil {
		return err
	}
	if asJSON {
		return printCheckJSON(r)
	}
	if r.Off {
		sayCheckOff()
		return nil
	}
	if len(r.Findings) == 0 {
		fmt.Println("The check found nothing in " + oneLine(name) + ".")
		fmt.Println(muted.Render("Local rules, which can miss things."))
		return nil
	}
	for _, lv := range []struct{ level, head string }{{skillscan.Warn, "warnings"}, {skillscan.Note, "notes"}} {
		head := false
		for _, f := range r.Findings {
			if f.Level != lv.level {
				continue
			}
			if !head {
				head = true
				fmt.Println(lv.head)
			}
			fmt.Println(" ", f.Kind)
			printFinding(f)
		}
	}
	if r.More > 0 {
		fmt.Println(muted.Render(fmt.Sprintf("  and %d more", r.More)))
	}
	return nil
}

// counted is "2 warnings, 1 note".
func counted(s library.ScanSummary) string {
	var out []string
	for _, x := range []struct {
		n    int
		word string
	}{{s.Warns, "warning"}, {s.Notes, "note"}} {
		switch {
		case x.n == 1:
			out = append(out, "1 "+x.word)
		case x.n > 1:
			out = append(out, fmt.Sprintf("%d %ss", x.n, x.word))
		}
	}
	return strings.Join(out, ", ")
}

func sayCheckOff() {
	fmt.Println("The check is off, so nothing was read. Settings › Privacy turns it on: Check plugins and skills before use.")
}

func printCheckJSON(v any) error {
	e := json.NewEncoder(os.Stdout)
	e.SetIndent("", "  ")
	return e.Encode(v)
}
