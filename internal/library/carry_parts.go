package library

import "slices"

// A backup or a sync can leave the skills or the MCP servers out of the
// Library it carries (GenevaVelm7852 on X: one computer on Ubuntu and one
// on Windows 11, each with skills and servers of its own). A bundle that
// leaves one out says so in Without, and Put keeps this computer's: an
// empty list would read as "every one removed".
//
//   - PartSkills is the skills and their groups.
//   - PartMCP is the MCP servers and their icons.
//
// The rest of the Library (instructions, subagents, commands, rules,
// hooks, variables, plugins) goes as before.
const (
	PartSkills = "skills"
	PartMCP    = "mcp"
)

// Parts are the parts a bundle can leave out, in the order they are
// shown.
var Parts = []string{PartSkills, PartMCP}

// Leaves says whether the bundle leaves part out.
func (b *Bundle) Leaves(part string) bool {
	return b != nil && slices.Contains(b.Without, part)
}

// Leaving is a copy of b without parts, which says it leaves them out; b
// itself when there are none to leave. Unknown parts are ignored.
func (b *Bundle) Leaving(parts ...string) *Bundle {
	if b == nil {
		return nil
	}
	c := *b
	for _, p := range parts {
		switch p {
		case PartSkills:
			c.Skills, c.SkillGroups = []*CarriedSkill{}, nil
		case PartMCP:
			c.MCP, c.Icons = []*Server{}, nil
		default:
			continue
		}
		if !slices.Contains(c.Without, p) {
			c.Without = append(slices.Clone(c.Without), p)
		}
	}
	if len(c.Without) == len(b.Without) {
		return b
	}
	slices.Sort(c.Without)
	return &c
}

// With is a copy of b that carries part again from from, which has it: b
// itself when b carries it already or from leaves it out too.
func (b *Bundle) With(part string, from *Bundle) *Bundle {
	if b == nil || !b.Leaves(part) || from == nil || from.Leaves(part) {
		return b
	}
	c := *b
	c.Without = slices.DeleteFunc(slices.Clone(b.Without), func(p string) bool { return p == part })
	if len(c.Without) == 0 {
		c.Without = nil
	}
	switch part {
	case PartSkills:
		c.Skills, c.SkillGroups = from.Skills, from.SkillGroups
	case PartMCP:
		c.MCP, c.Icons = from.MCP, from.Icons
	}
	return &c
}

// Joined is a bundle that carries part as mine and theirs have it
// together: each of mine, and each of theirs whose name mine hasn't (a
// skill, a group, a server and its icon). A part turned back on after it
// was left out joins so: neither side's are lost to the other's newer
// library. Nil when either has no library, or leaves part out.
func Joined(part string, mine, theirs *Bundle) *Bundle {
	if mine == nil || theirs == nil || mine.Leaves(part) || theirs.Leaves(part) {
		return nil
	}
	j := &Bundle{}
	switch part {
	case PartSkills:
		j.Skills = slices.Clone(mine.Skills)
		for _, s := range theirs.Skills {
			if !slices.ContainsFunc(j.Skills, func(m *CarriedSkill) bool { return m.Name == s.Name }) {
				j.Skills = append(j.Skills, s)
			}
		}
		if mine.SkillGroups != nil || theirs.SkillGroups != nil {
			var gs []SkillGroup
			if mine.SkillGroups != nil {
				gs = slices.Clone(*mine.SkillGroups)
			}
			if theirs.SkillGroups != nil {
				for _, g := range *theirs.SkillGroups {
					if !slices.ContainsFunc(gs, func(m SkillGroup) bool { return m.Name == g.Name }) {
						gs = append(gs, g)
					}
				}
			}
			j.SkillGroups = &gs
		}
	case PartMCP:
		j.MCP = slices.Clone(mine.MCP)
		for _, s := range theirs.MCP {
			if !slices.ContainsFunc(j.MCP, func(m *Server) bool { return m.Name == s.Name }) {
				j.MCP = append(j.MCP, s)
			}
		}
		if mine.Icons != nil || theirs.Icons != nil {
			j.Icons = map[string]string{}
			for k, v := range theirs.Icons {
				j.Icons[k] = v
			}
			for k, v := range mine.Icons {
				j.Icons[k] = v
			}
		}
	default:
		return nil
	}
	return j
}
