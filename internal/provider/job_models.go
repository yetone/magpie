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
	// in is the page the setting is on, JobPick.In
	in []string
	at func(*settings.Settings) *string
	// off says no page shows the setting now, and nothing reads it
	off func(*settings.Settings) bool
}

// The pages the settings are on (JobPick.In).
var (
	inModels     = []string{"Settings", "Models"}
	inModelsMore = []string{"Settings", "Models", "Advanced"}
	inPrivacy    = []string{"Settings", "Privacy & Security"}
	// InAgents is where an agent's own are
	InAgents = []string{"Agents"}
)

// jobModels is every setting that names a model by its id. A provider's
// rename and a model's new id move them (mapJobModels), and a routing
// group one of them names, or its model's provider, isn't removed under it
// (InUse): one list, so a setting added to it is in all three.
// internal/agent's TestJobModelLabels holds an agent's name and label to
// the ones its card has.
var jobModels = []jobModel{
	{label: "Image recognition", in: inModels, at: func(s *settings.Settings) *string { return &s.Vision }},
	{label: "Translation", in: inModelsMore, at: func(s *settings.Settings) *string { return &s.Translate }},
	{label: "Image generation", in: inModels, at: func(s *settings.Settings) *string { return &s.ImageGen }},
	{label: "Video generation", in: inModels, at: func(s *settings.Settings) *string { return &s.VideoGen }},
	{label: "Speech to text", in: inModels, at: func(s *settings.Settings) *string { return &s.SpeechToText }},
	{label: "Text to speech", in: inModels, at: func(s *settings.Settings) *string { return &s.TextToSpeech }},
	{label: "Instead of masking, send to", in: inPrivacy, at: func(s *settings.Settings) *string { return &s.RedactRouteTo },
		off: func(s *settings.Settings) bool {
			return s.MaskingOff || !s.Redact && !s.RedactPersonal && len(s.RedactWords) == 0
		}},
	{agent: "codex", label: "Codex thread titles", in: InAgents, at: func(s *settings.Settings) *string { return &s.CodexTitles }},
	{agent: "codex", label: "Codex thread descriptions", in: InAgents, at: func(s *settings.Settings) *string { return &s.CodexDescriptions }},
	{agent: "codex", label: "Codex composer predictions", in: InAgents, at: func(s *settings.Settings) *string { return &s.CodexPredictions }},
	{agent: "codex", label: "Codex prompt suggestions", in: InAgents, at: func(s *settings.Settings) *string { return &s.CodexSuggestions }},
	{agent: "codex", label: "Codex small-model stand-in", in: InAgents, at: func(s *settings.Settings) *string { return &s.CodexSmallModel }},
	{agent: "codex", label: "Codex auto-review model", in: InAgents, at: func(s *settings.Settings) *string { return &s.CodexAutoReview }},
	{agent: "codex", label: "Codex image generation", in: InAgents, at: func(s *settings.Settings) *string { return &s.CodexImages }},
	{agent: "codex", label: "Codex subagent model", in: InAgents, at: func(s *settings.Settings) *string { return &s.CodexSubagentModel }},
	{agent: "codex", says: "Codex", label: "compaction model", in: InAgents, at: func(s *settings.Settings) *string { return &s.CodexCompactModel }},
	{agent: "agy", says: "Antigravity CLI", label: "subagent model", in: InAgents, at: func(s *settings.Settings) *string { return &s.AgySubagentModel }},
	{agent: "claude-desktop", says: "Claude Desktop", label: "subagent model", in: InAgents, at: func(s *settings.Settings) *string { return &s.DesktopSubagentModel }},
	{agent: "dsh", says: "DeepSeek Harness", label: "compaction model", in: InAgents, at: func(s *settings.Settings) *string { return &s.DshCompactModel }},
	{label: "Group drafting", in: inModelsMore, at: func(s *settings.Settings) *string { return &s.GroupDraft }},
}

// JobPick is a job and the model the user picked for it, in the words the
// page has for the setting.
type JobPick struct {
	// Agent is the name of the agent whose job it is, "" for magpie's own
	// and where Label has the name
	Agent string `json:"agent,omitempty"`
	// Label is what the page calls the setting (an i18n key)
	Label string `json:"label"`
	// In is the page the setting is on, as the way there reads: Settings,
	// Models (i18n keys)
	In []string `json:"in,omitempty"`
	// Ref is the model, as it was written
	Ref string `json:"-"`
	// agent is jobModel's
	agent string
}

// String is the setting and the way to it: Settings › Models › Image
// recognition.
func (p JobPick) String() string {
	name := p.Label
	if p.Agent != "" {
		name = p.Agent + " " + name
	}
	return strings.Join(append(slices.Clone(p.In), name), " › ")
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
			out = append(out, JobPick{Agent: j.says, Label: j.label, In: j.in, Ref: ref, agent: j.agent})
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

// InUse is why a routing group or a provider can't be removed: a job is on
// it, or on one of its models, and would be left naming what is gone
// (QingLong-C, #11568; #11601). What the job goes to instead is the user's
// to say, so it stays until they have.
type InUse struct{ Of []Used }

// Used is a routing group or a provider, and the jobs on it.
type Used struct {
	ID     string    `json:"id"`
	Name   string    `json:"name"`
	Places []JobPick `json:"places"`
}

func (e *InUse) Error() string {
	var out []string
	for _, u := range e.Of {
		var at []string
		for _, p := range u.Places {
			at = append(at, p.String())
		}
		out = append(out, fmt.Sprintf("%s is used by %s: pick another model there first", u.Name, strings.Join(at, ", ")))
	}
	return strings.Join(out, "; ")
}

// jobsOn is every job whose model is one of a thing's, by the id of the
// thing that of answers for the model ("" for none asked about).
func jobsOn(of func(ref string) string) (map[string][]JobPick, error) {
	picks, err := jobPicks()
	if err != nil {
		return nil, fmt.Errorf("can't tell whether a setting is on it: %w", err)
	}
	at := map[string][]JobPick{}
	for _, p := range picks {
		id := of(strings.TrimPrefix(strings.TrimSpace(p.Ref), "magpie/"))
		if id == "" || p.agent != "" && AgentHere != nil && !AgentHere(p.agent) {
			continue
		}
		at[id] = append(at[id], p)
	}
	return at, nil
}

// groupsInUse is an *InUse when a job is on one of the groups ids, by its
// id, one it had before, its listed name or auto/<model>, at any effort;
// nil when none is.
func groupsInUse(ids []string) error {
	all := groupsIn(providerEntries())
	at, err := jobsOn(func(ref string) string {
		if name, _, _, ok := splitGroupRef(CanonicalRef(ThroughSelf(ref))); ok {
			if g, ok := routedGroupOf(all, name); ok && slices.Contains(ids, g.ID) {
				return g.ID
			}
		}
		return ""
	})
	if err != nil {
		return err
	}
	e := &InUse{}
	for _, id := range ids {
		if len(at[id]) > 0 {
			g, _ := groupOf(all, id)
			e.Of = append(e.Of, Used{ID: id, Name: g.Name, Places: at[id]})
		}
	}
	if len(e.Of) == 0 {
		return nil
	}
	return e
}

// providerInUse is an *InUse when a job is on a model of provider id's, by
// the id it has or one it had before; nil when none is, or there is no
// such provider.
func providerInUse(id string) error {
	all := sharedAll()
	i := slices.IndexFunc(all, func(p Provider) bool { return p.ID == id })
	if i < 0 {
		return nil
	}
	at, err := jobsOn(func(ref string) string {
		// a Remote magpie that is this magpie goes with the picks written
		// through it, and so does the provider they reach
		for _, r := range []string{ref, ThroughSelf(ref)} {
			pid, _, ok := strings.Cut(r, "/")
			if ok && pid+"/" != GroupPrefix && pid+"/" != AutoPrefix {
				if p := lookIn(all, pid); p != nil && p.ID == id {
					return id
				}
			}
		}
		return ""
	})
	if err != nil || len(at[id]) == 0 {
		return err
	}
	return &InUse{Of: []Used{{ID: id, Name: all[i].Name, Places: at[id]}}}
}
