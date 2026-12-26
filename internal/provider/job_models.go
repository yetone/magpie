package provider

import (
	"fmt"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/settings"
)

// jobModel is one model picked for a job: magpie's own (Image recognition,
// Translation) or an agent's that the gateway does for it (Codex's
// compaction).
type jobModel struct {
	// agent is the id of the agent whose job it is, "" for magpie's own:
	// its pick counts only while the agent is here (AgentHere), as no page
	// shows it otherwise
	agent string
	// says is the agent's name, where the label doesn't have it already
	says string
	// label is the setting as the page names it, an i18n key
	label string
	at    func(*settings.Settings) *string
	// off says no page shows the setting now, and nothing reads it
	off func(*settings.Settings) bool
}

// jobModels is every setting that names a model by its id. A provider's
// rename and a model's new id move them (mapJobModels), and a routing
// group one of them names isn't removed under it (GroupInUse): one list,
// so a setting added to it is in both. internal/agent's TestJobModelLabels
// holds an agent's name and label to the ones its card has.
var jobModels = []jobModel{
	{label: "Image recognition", at: func(s *settings.Settings) *string { return &s.Vision }},
	{label: "Translation", at: func(s *settings.Settings) *string { return &s.Translate }},
	{label: "Image generation", at: func(s *settings.Settings) *string { return &s.ImageGen }},
	{label: "Video generation", at: func(s *settings.Settings) *string { return &s.VideoGen }},
	{label: "Speech to text", at: func(s *settings.Settings) *string { return &s.SpeechToText }},
	{label: "Text to speech", at: func(s *settings.Settings) *string { return &s.TextToSpeech }},
	{label: "Instead of masking, send to", at: func(s *settings.Settings) *string { return &s.RedactRouteTo },
		off: func(s *settings.Settings) bool {
			return s.MaskingOff || !s.Redact && !s.RedactPersonal && len(s.RedactWords) == 0
		}},
	{agent: "codex", label: "Codex thread titles", at: func(s *settings.Settings) *string { return &s.CodexTitles }},
	{agent: "codex", label: "Codex thread descriptions", at: func(s *settings.Settings) *string { return &s.CodexDescriptions }},
	{agent: "codex", label: "Codex composer predictions", at: func(s *settings.Settings) *string { return &s.CodexPredictions }},
	{agent: "codex", label: "Codex prompt suggestions", at: func(s *settings.Settings) *string { return &s.CodexSuggestions }},
	{agent: "codex", label: "Codex auto-review model", at: func(s *settings.Settings) *string { return &s.CodexAutoReview }},
	{agent: "codex", label: "Codex image generation", at: func(s *settings.Settings) *string { return &s.CodexImages }},
	{agent: "codex", label: "Codex subagent model", at: func(s *settings.Settings) *string { return &s.CodexSubagentModel }},
	{agent: "codex", says: "Codex", label: "compaction model", at: func(s *settings.Settings) *string { return &s.CodexCompactModel }},
	{agent: "agy", says: "Antigravity CLI", label: "subagent model", at: func(s *settings.Settings) *string { return &s.AgySubagentModel }},
	{agent: "claude-desktop", says: "Claude Desktop", label: "subagent model", at: func(s *settings.Settings) *string { return &s.DesktopSubagentModel }},
	{agent: "dsh", says: "DeepSeek Harness", label: "compaction model", at: func(s *settings.Settings) *string { return &s.DshCompactModel }},
	{label: "Group drafting", at: func(s *settings.Settings) *string { return &s.GroupDraft }},
}

// JobPick is a job and the model the user picked for it, in the words the
// page has for the setting.
type JobPick struct {
	// Agent is the name of the agent whose job it is, "" for magpie's own
	// and where Label has the name
	Agent string `json:"agent,omitempty"`
	// Label is what the page calls the setting (an i18n key)
	Label string `json:"label"`
	// Ref is the model, as it was written
	Ref string `json:"-"`
	// agent is jobModel's
	agent string
}

func (p JobPick) String() string {
	if p.Agent == "" {
		return p.Label
	}
	return p.Agent + " " + p.Label
}

var jobPickHooks []func() ([]JobPick, error)

// OnJobPicks has f asked for the jobs' models kept outside the settings:
// the model memories are learned with, Codex's own [memories]. Registered
// in an init. One that can't be read is an error, never none.
func OnJobPicks(f func() ([]JobPick, error)) { jobPickHooks = append(jobPickHooks, f) }

// AgentHere, set by internal/agent, says whether an agent of that id is on
// this computer.
var AgentHere func(id string) bool

// jobPicks is every job with a model picked for it, the settings' in the
// order of jobModels. A file that can't be read is an error: what it names
// is unknown then, not nothing.
func jobPicks() ([]JobPick, error) {
	s, err := settings.LoadChecked()
	if err != nil {
		return nil, err
	}
	var out []JobPick
	for _, j := range jobModels {
		if ref := *j.at(&s); ref != "" && (j.off == nil || !j.off(&s)) {
			out = append(out, JobPick{Agent: j.says, Label: j.label, Ref: ref, agent: j.agent})
		}
	}
	for _, f := range jobPickHooks {
		more, err := f()
		if err != nil {
			return nil, err
		}
		out = append(out, more...)
	}
	return out, nil
}

// GroupInUse is why routing groups can't be removed: a job is on each of
// them, and would be left naming a group that is gone (QingLong-C,
// #11568). What the job goes to instead is the user's to say, so the group
// stays until they have.
type GroupInUse struct{ Groups []GroupUse }

// GroupUse is a routing group and the jobs on it.
type GroupUse struct {
	ID     string    `json:"id"`
	Name   string    `json:"name"`
	Places []JobPick `json:"places"`
}

func (e *GroupInUse) Error() string {
	var out []string
	for _, g := range e.Groups {
		var at []string
		for _, p := range g.Places {
			at = append(at, p.String())
		}
		out = append(out, fmt.Sprintf("%s is used by %s: pick another model there first", g.Name, strings.Join(at, ", ")))
	}
	return strings.Join(out, "; ")
}

// groupsInUse is a *GroupInUse when a job is on one of the groups ids, by
// its id, one it had before, its listed name or auto/<model>, at any
// effort; nil when none is.
func groupsInUse(ids []string) error {
	picks, err := jobPicks()
	if err != nil {
		return fmt.Errorf("can't tell whether a setting is on the group: %w", err)
	}
	all := groupsIn(providerEntries())
	at := map[string][]JobPick{}
	for _, p := range picks {
		name, _, _, ok := splitGroupRef(CanonicalRef(ThroughSelf(strings.TrimPrefix(strings.TrimSpace(p.Ref), "magpie/"))))
		if !ok {
			continue
		}
		g, ok := routedGroupOf(all, name)
		if !ok || !slices.Contains(ids, g.ID) || p.agent != "" && AgentHere != nil && !AgentHere(p.agent) {
			continue
		}
		at[g.ID] = append(at[g.ID], p)
	}
	e := &GroupInUse{}
	for _, id := range ids {
		if len(at[id]) > 0 {
			g, _ := groupOf(all, id)
			e.Groups = append(e.Groups, GroupUse{ID: id, Name: g.Name, Places: at[id]})
		}
	}
	if len(e.Groups) == 0 {
		return nil
	}
	return e
}
