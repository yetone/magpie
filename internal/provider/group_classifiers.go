package provider

import (
	"fmt"
	"slices"
	"strings"
)

// Classifiers are the models (or groups) the group asks which intent a
// turn is, in order: Classifier, then ClassifierMore. The next is asked
// only when the one before couldn't answer. None when Classifier is "".
func (g Group) Classifiers() []string {
	if g.Classifier == "" {
		return nil
	}
	return append([]string{g.Classifier}, g.ClassifierMore...)
}

// SetClassifiers has the group ask list, in order, each once and none
// empty: the first is Classifier, the rest ClassifierMore. A list of one
// leaves ClassifierMore nil, so a group of one classifier saves as it
// always has.
func (g *Group) SetClassifiers(list []string) {
	var out []string
	for _, c := range list {
		if c = strings.TrimSpace(c); c != "" && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	g.Classifier, g.ClassifierMore = "", nil
	if len(out) > 0 {
		g.Classifier = out[0]
	}
	if len(out) > 1 {
		g.ClassifierMore = out[1:]
	}
}

// MapClassifiers has each of the group's classifiers go by what f makes
// of it: renamed, cleaned or taken out ("").
func (g *Group) MapClassifiers(f func(string) string) {
	list := g.Classifiers()
	if list == nil {
		list = slices.Clone(g.ClassifierMore) // a hand-edited file with no first
	}
	for i, c := range list {
		list[i] = f(c)
	}
	g.SetClassifiers(list)
}

// ClassifiesWith reports whether ref is one of the group's classifiers.
func (g Group) ClassifiesWith(ref string) bool {
	return ref != "" && (g.Classifier == ref || slices.Contains(g.ClassifierMore, ref))
}

// cleanClassifier is a classifier ref as SaveGroup keeps it: trimmed,
// without a leading "magpie/".
func cleanClassifier(c string) string {
	return strings.TrimPrefix(strings.TrimSpace(c), "magpie/")
}

// wasClassifiers are the cleaned classifiers the stored group id already
// has, for SaveGroup to keep after their provider or group is switched off.
func wasClassifiers(gs []Group, id string) []string {
	i := slices.IndexFunc(gs, func(g Group) bool { return g.ID == id && !g.Hidden })
	if i < 0 {
		return nil
	}
	stored := gs[i].own()
	stored.MapClassifiers(cleanClassifier)
	return stored.Classifiers()
}

// classifierWhy is why this magpie can't ask cl which intent a turn is,
// nil when it can: a model it serves (Resolve), or a group of the user's
// switched on. SaveGroup refuses a new classifier that can't be asked
// (while letting a saved group keep one it already had after its provider
// or group was switched off), and an import (planShared) leaves such a one
// out before it gets there.
func classifierWhy(cl string) error {
	if gid, ok := strings.CutPrefix(cl, GroupPrefix); ok {
		if c, ok := groupOf(groupsIn(providerEntries()), gid); !ok {
			return fmt.Errorf("magpie has no group %q to classify with", gid)
		} else if c.Disabled {
			return fmt.Errorf("%s is switched off: switch it on to classify with it", c.Name)
		}
	} else if _, _, ok := Resolve(cl); !ok {
		return fmt.Errorf("magpie knows no model %q to classify with", cl)
	}
	return nil
}
