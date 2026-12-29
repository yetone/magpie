package provider

import "strings"

// A group of one kind is the models of one API other than chat (an
// embedding, rerank, speech, transcription or video model) that more than
// one provider serves under exactly the same id (#5339, XYenon on
// Discord). Unlike a chat model's found group (autoGroups) it is in no
// list of groups: agents, gateway keys and Routing offer chat models, and
// these are none. It is made when its API's route is asked for one, by its
// id there (KindGroup).

// kindPrefix starts a group of one kind's id: "auto-embedding:<model>".
// A chat model's found group is "auto-" and a slug, which has no ":", so
// the two never name the same group.
const kindPrefix = "auto-"

// KindGroupID is the id of the group of the API kind's model: its exact
// id, as the providers list it.
func KindGroupID(kind, model string) string {
	return kindPrefix + kind + ":" + model
}

// kindModelOf is the model a group of kind's ref names: "group/" and
// KindGroupID's id, or the model's own id. ok is false for a group ref of
// another kind or of no kind.
func kindModelOf(kind, ref string) (string, bool) {
	ref = strings.TrimSpace(ref)
	gid, isGroup := GroupIDOf(ref)
	if !isGroup {
		return ref, ref != ""
	}
	model, ok := strings.CutPrefix(gid, kindPrefix+kind+":")
	return model, ok && model != ""
}

// KindGroup is the group of the API kind's model ref names, with its
// members ready now: each open provider that has serves say serves the model
// under exactly that id, in the order the providers were added, none switched
// off, none marked Unlisted, none with the model unticked in its editor, and
// none the user disabled the model on (#1867). ref is the group's id
// ("group/auto-embedding:embed-1") or the model's own ("embed-1", which the
// route asks for: GroupFor by route). A model only unlisted or unticked
// providers serve is a group of those, but for its bare name when an open
// provider with its chat models switched off (ServesNone) serves it: that
// one isn't a member, and the name is its.
func KindGroup(kind, ref string, serves func(p Provider, model string) bool) (Group, []Member, bool) {
	model, ok := kindModelOf(kind, ref)
	if !ok {
		return Group{}, nil, false
	}
	g := Group{ID: KindGroupID(kind, model), Name: model, Auto: true}
	var open, hidden []Member
	elsewhere := false
	for _, p := range All() {
		if !p.On() || p.DecideOnly() || !serves(p, model) {
			continue
		}
		if _, off := ModelDisabled(&p, model); off {
			continue
		}
		shut := p.Unlisted || kindModelHidden(p, kind, model)
		if p.ServesNone() {
			elsewhere = elsewhere || !shut
			continue
		}
		id := p.ID + "/" + model
		m := Member{ID: id, Path: []string{id}, Provider: p, Model: model}
		if shut {
			hidden = append(hidden, m)
			continue
		}
		open = append(open, m)
	}
	ms := open
	if len(ms) == 0 && (IsGroupRef(ref) || !elsewhere) {
		ms = hidden
	}
	for _, m := range ms {
		g.Members = append(g.Members, m.ID)
	}
	return g, ms, len(ms) > 0
}

func kindModelHidden(p Provider, kind, model string) bool {
	if kind == KindVideo {
		return p.VideomakerHidden(model)
	}
	return p.APIModelHidden(model)
}
