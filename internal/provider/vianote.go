package provider

import (
	"cmp"
	"strings"
)

// ViaMagpie ends the description an agent's model list gives each of
// magpie's models. It is how magpie tells the rows it wrote from the
// agent's own and the user's (Claude Code's modelPicker, Paseo's
// additionalModels), so it stays when the rest is cut (#8645).
const ViaMagpie = "via magpie"

// ViaNote is the description an agent's list gives e beside label, the
// name that list calls it (#8645, imty42): its provider's name, or a
// routing group's note on it (Entry.Note) or "routing group", unless
// the label says it already ("GLM-5 · Relay" under On, "relay/glm-5"
// under Model IDs as names), then ViaMagpie. A description that said the
// label over again ("codex/gpt-5.5 via magpie") said nothing.
func ViaNote(e Entry, label string, also ...string) string {
	if e.Group != "" {
		// the user's note on the group, where they wrote one
		return ViaNoteOf(label, "", cmp.Or(e.Note, "routing group"), also...)
	}
	if e.Provider == nil {
		return ViaNoteOf(label, "", "", also...)
	}
	// its vendor's name, not one the user gave it (Provider.Shown): Codex
	// writes a description into spawn_agent's, which goes to the vendor
	return ViaNoteOf(label, e.Provider.ID, e.Provider.Name, also...)
}

// ViaNoteOf is ViaNote by the provider's id and name; also goes after
// the name, each one that isn't "".
func ViaNoteOf(label, id, name string, also ...string) string {
	var parts []string
	if name != "" && label != name && !strings.Contains(label, " · "+name) && (id == "" || !strings.HasPrefix(label, id+"/")) {
		parts = append(parts, name)
	}
	for _, a := range also {
		if a != "" {
			parts = append(parts, a)
		}
	}
	return strings.Join(append(parts, ViaMagpie), " · ")
}
