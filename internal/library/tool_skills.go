package library

import (
	"path/filepath"

	"github.com/yetone/magpie/internal/plugin"
)

func init() { plugin.ToolSkills = toolSkills }

// toolSkills are the skills agent is given (givenSkills), as a tool of a
// plugin that asks for plugin.SkillsRead is told of them on its ctx: name,
// description and source, and the SKILL.md the host reads for its
// ctx.readSkill. Read only for such a plugin's call; nothing is written.
// A skill whose SKILL.md can't be read is left out, as the hub leaves it.
func toolSkills(agent string) ([]plugin.ToolSkill, error) {
	mu.Lock()
	l, err := load()
	mu.Unlock()
	if err != nil {
		return nil, err
	}
	var out []plugin.ToolSkill
	for _, s := range l.givenSkills(agent) {
		dir := realDir(skillDir(s.Name))
		m, ok := readMeta(dir)
		if !ok {
			continue
		}
		out = append(out, plugin.ToolSkill{
			Name:        s.Name,
			Description: m.Description,
			Source:      s.Source.String(),
			Manual:      m.Manual,
			File:        filepath.Join(dir, "SKILL.md"),
		})
	}
	return out, nil
}
