package library

import (
	"fmt"

	"github.com/yetone/magpie/internal/skillscan"
)

// The skill check of the prompts magpie hands an agent as text, a
// subagent's and a slash command's (gandli on X: "提示词安全检测"): each
// read with the skill's text rules, as the file the agent is given says
// it, so a finding's line is that file's. A subagent from a repository
// and a command found in an agent are read before they are imported,
// from what was found; nothing is fetched to read them.

// scanText is the skill check of one prompt's file.
func scanText(rel string, b []byte) *skillscan.Report {
	s := skillscan.New()
	s.Add(rel, b)
	return s.Report()
}

func scanSubagent(s *Subagent) *skillscan.Report {
	return scanText(s.Name+".md", ownSubagentFile(s))
}

// commandFile is c as a Markdown command file says it: its description
// in front matter, then its prompt.
func commandFile(c *Command) []byte {
	if c.Description == "" {
		return []byte(c.Prompt)
	}
	return frontmatter([][2]string{{"description", yamlStr(c.Description)}}, c.Prompt)
}

func scanCommand(c *Command) *skillscan.Report {
	return scanText(c.Name+".md", commandFile(c))
}

// ScanSubagent is a library subagent's check, by its name.
func ScanSubagent(name string) (*skillscan.Report, error) {
	l, err := load()
	if err != nil {
		return nil, err
	}
	s := l.subagent(name)
	if s == nil {
		return nil, fmt.Errorf("no subagent called %s in the library", name)
	}
	return scanSubagent(s), nil
}

// ScanSubagents is every library subagent's check, by name: the ones
// with nothing found are left out.
func ScanSubagents() (map[string]ScanSummary, error) {
	l, err := load()
	if err != nil {
		return nil, err
	}
	out := map[string]ScanSummary{}
	for _, s := range l.Subagents {
		if r := scanSubagent(s); len(r.Findings) > 0 {
			out[s.Name] = SummaryOf(r)
		}
	}
	return out, nil
}

// ScanCommand is a library slash command's check, by its name.
func ScanCommand(name string) (*skillscan.Report, error) {
	l, err := load()
	if err != nil {
		return nil, err
	}
	c := l.command(name)
	if c == nil {
		return nil, fmt.Errorf("no slash command called /%s in the library", name)
	}
	return scanCommand(c), nil
}

// ScanCommands is every library slash command's check, by name: the
// ones with nothing found are left out.
func ScanCommands() (map[string]ScanSummary, error) {
	l, err := load()
	if err != nil {
		return nil, err
	}
	out := map[string]ScanSummary{}
	for _, c := range l.Commands {
		if r := scanCommand(c); len(r.Findings) > 0 {
			out[c.Name] = SummaryOf(r)
		}
	}
	return out, nil
}

// scanSubagentCandidates checks each subagent found, before it is
// imported: the file magpie would keep it in.
func scanSubagentCandidates(p *SubagentProbe) {
	for i, c := range p.Candidates {
		if c.s == nil {
			continue
		}
		if r := scanSubagent(c.s); len(r.Findings) > 0 {
			p.Candidates[i].Scan = r
		}
	}
}

// scanCommandCandidates checks each slash command found in an agent,
// before it is imported.
func scanCommandCandidates(p *CommandProbe) {
	for i, c := range p.Candidates {
		if r := scanCommand(&Command{Name: c.Name, Description: c.Description, Prompt: c.Prompt}); len(r.Findings) > 0 {
			p.Candidates[i].Scan = r
		}
	}
}
