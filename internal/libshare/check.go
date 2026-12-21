package libshare

import "github.com/yetone/magpie/internal/skillscan"

// Check is the skill check of what a shared item tells an agent (gandli
// on X: "提示词安全检测"): a rule's body or a set's text, read with the
// text rules a skill's SKILL.md gets, before the user imports it. It reads
// what Fetch already got; nothing more is fetched or sent. Nil when
// nothing was found.
func (it Item) Check() *skillscan.Report {
	s := skillscan.New()
	switch {
	case it.Rule != nil:
		s.Add("rule.md", []byte(it.Rule.Body))
	case it.Instructions != nil:
		s.Add("instructions.md", []byte(it.Instructions.Text))
		for _, sub := range it.Instructions.Subs {
			s.Add(sub.Name, []byte(sub.Text))
		}
	default:
		return nil
	}
	r := s.Report()
	if len(r.Findings) == 0 {
		return nil
	}
	return r
}
