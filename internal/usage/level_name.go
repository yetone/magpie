package usage

import (
	"maps"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// wirePersistent is the Responses API's word for Codex's Persistent
// (provider/persistent.go), which a call sent there on a ChatGPT account, or
// asked for in the API's own words, is recorded with. A level shown by it
// read as reasoning switched off (MiPoNianYou on X). Chat Completions' and
// Anthropic's "disabled" is a client's own word for something else, or for
// nothing, so which API a level was said to decides, not the word.
const wirePersistent = "disabled"

// AskedLevel is effort, the reasoning r's request asked for (its
// Extra.AskedEffort), by the name the user knows the level by: Persistent
// for the Responses API's "disabled", any other as it is. The log keeps the
// API's words; the pages, the feed and the scripts are told these, for a
// call of any age.
func AskedLevel(r Record, effort string) string {
	from, _, _ := strings.Cut(r.Endpoint, " → ")
	return levelName(r, from, effort)
}

// SentLevel is AskedLevel of the reasoning r went out with, by the API it
// went out on.
func SentLevel(r Record) string {
	to := r.Endpoint
	if _, sent, ok := strings.Cut(to, " → "); ok {
		to = sent
	}
	return levelName(r, to, r.Effort)
}

// levelName names effort as said on the API at path; a call with no path is
// one read from its agent's own files, and Codex asks on Responses alone.
func levelName(r Record, path, effort string) string {
	if strings.EqualFold(effort, wirePersistent) &&
		(strings.Contains(path, "/responses") || path == "" && r.Agent == "codex") {
		return provider.PersistentEffort
	}
	return effort
}

// NameLevels gives rows, which are the caller's to write, their SentLevel:
// for a file of them (WriteCSV), whose rows no page names.
func NameLevels(rows []Row) []Row {
	for i := range rows {
		rows[i].Effort = SentLevel(rows[i].Record)
	}
	return rows
}

// namedVias is lists with the levels of Codex's sessions by their names, as
// AskedLevel has them: a call carries no API here, and Codex asks on
// Responses alone. One provider's model asked at the same level under both
// words, on a ChatGPT account and through a group, is one entry. lists
// itself is not written.
func namedVias(lists *viaLists) *viaLists {
	out := lists
	for k, vs := range lists.m {
		wire := func(v Via) bool { return strings.EqualFold(v.Effort, wirePersistent) }
		if !strings.HasPrefix(k, "codex|") || !slices.ContainsFunc(vs, wire) {
			continue
		}
		named := make([]Via, 0, len(vs))
		for _, v := range vs {
			if wire(v) {
				v.Effort = provider.PersistentEffort
			}
			i := slices.IndexFunc(named, func(o Via) bool {
				return o.Provider == v.Provider && o.Model == v.Model && o.Effort == v.Effort
			})
			if i < 0 {
				named = append(named, v)
				continue
			}
			o := &named[i]
			o.Calls, o.Tokens = o.Calls+v.Calls, o.Tokens+v.Tokens
			o.Credits, o.Credited = o.Credits+v.Credits, o.Credited+v.Credited
			if v.Last.After(o.Last) {
				o.Last = v.Last
			}
		}
		slices.SortStableFunc(named, func(a, b Via) int { return b.Calls - a.Calls })
		if out == lists {
			out = &viaLists{m: maps.Clone(lists.m), first: lists.first}
		}
		out.m[k] = named
	}
	return out
}
