package provider

import (
	"slices"
	"strings"
)

// A group's blocklist (Group.Exclude) names providers and models as its
// members do, so whatever renames, merges or shares those does the same to
// it, or a model the user kept out is asked again under its new name. It
// holds however a model is reached: through a group in the group, or by an
// id its provider had before.

// excludeScope cuts blocklist item x before the provider it begins with and
// after it: "free:relay/*" is "free:", "relay" and "*". The provider is in
// lower case, as its id is, since an item is matched in any. ok is false
// for one that names no provider first ("*-mini", "re:.*haiku.*").
func excludeScope(x string) (head, pid, tail string, ok bool) {
	rest := strings.TrimSpace(strings.TrimPrefix(x, FreePrefix))
	if re, is := strings.CutPrefix(rest, RegexpPrefix); is {
		rest = strings.TrimPrefix(re, "^")
	}
	pid, tail, ok = strings.Cut(rest, "/")
	pid = strings.ToLower(pid)
	if !ok || pid == "" || Slug(pid) != pid {
		return "", "", "", false
	}
	return strings.TrimSuffix(x, rest), pid, tail, true
}

// excludeRef is blocklist item x with the model or the provider it names as
// to has it, to being what a member is mapped by; x itself when to leaves
// it, or it names no provider.
func excludeRef(x string, to func(string) string) string {
	if now := to(x); now != x {
		return now
	}
	head, pid, tail, ok := excludeScope(x)
	if !ok {
		return x
	}
	ref := pid + "/" + tail
	if head != "" {
		ref = pid + "/*" // to reads no "free:" and no expression
	}
	now := to(ref)
	if now == ref {
		return x
	}
	if head == "" {
		return now
	}
	pid, _, _ = strings.Cut(now, "/")
	return head + pid + "/" + tail
}

// excludesHere is list, a shared group's blocklist, as this magpie has it:
// a model as the one taken for it here (here, instead), a pattern over a
// provider that isn't here as the one that stands in for it (plans). had is
// the blocklist of the user's group it replaces: an item of that one shared
// under this name (publicMember) is that item, so a group's own share read
// back over it keeps out what it did. Any other stays as written.
func excludesHere(list []string, plans []PlanPattern, here map[string]string, instead func(string) string, had []string) []string {
	var out []string
	for _, x := range list {
		var now []string
		_, pid, _, scoped := excludeScope(x)
		if !IsPattern(x) {
			if to := here[x]; to != "" {
				now = append(now, to)
			} else if to := instead(x); to != "" {
				now = append(now, to)
			}
		} else if scoped {
			for _, p := range plans {
				from, _, ok := patternScope(p.Shared)
				to, _, known := patternScope(p.Here)
				if ok && known && from == pid && to != from {
					now = append(now, excludeRef(x, func(ref string) string { return renamedRef(ref, from, to) }))
				}
			}
		}
		if scoped {
			if p, err := Find(pid); err != nil || p.ID != pid {
				for _, own := range had {
					if own != x && publicMember(own) == x {
						now = append(now, own)
					}
				}
			}
		}
		if len(now) == 0 {
			now = []string{x}
		}
		for _, x := range now {
			if !slices.Contains(out, x) {
				out = append(out, x)
			}
		}
	}
	return out
}

// blocklists are those of the groups a member is reached through, its own
// group's among them (excludeMatcher).
type blocklists []func(Entry) bool

// with is b and g's. A manual group has none: its pick is the user's own.
func (b blocklists) with(g Group) blocklists {
	if g.Routing == Manual {
		return b
	}
	if out := excludeMatcher(g.Exclude); out != nil {
		return append(slices.Clip(b), out)
	}
	return b
}

// hold is whether one of them keeps e out, by its own id or as ref, what
// the group it is a member of calls it.
func (b blocklists) hold(e Entry, ref string) bool {
	as := e
	as.ID = ref
	return slices.ContainsFunc(b, func(out func(Entry) bool) bool { return out(e) || out(as) })
}
