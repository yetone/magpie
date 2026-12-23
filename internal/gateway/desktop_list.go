package gateway

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// A model the user picks for one of Claude Desktop's tiers is, for the
// Code tab's Claude Code, a model it doesn't know: it runs it with its
// generic prompt, not the one it has for the Claude model of that tier
// (moer2831 on Discord: 通用提示词和对应模型提示词差距挺大的). Desktop
// 4.29 and later take behavesAs, the Claude model whose prompt profile,
// capability and effort defaults apply, only from the inferenceModels list
// of a profile (models.list in its app.asar, 4.4212: z3t hands Claude Code
// modelPicker.options with each entry's behavesAs; the gateway's
// behaves_as feeds Desktop's own effort profile only). A list there
// replaces the gateway's /v1/models in Desktop's menu, so the list magpie
// writes is the whole of what /v1/models gives Desktop, in its order, by
// its ids, each with what Desktop would have read off the row: its
// display_name as labelOverride, supports1m for a window of 1M and up (and
// prefer1m for a model listed by its 1M id alone), the tier of a pick.
// Older builds take the entries' names and drop the rest (2.7032's entry
// is a zod object, which strips unknown keys).
//
// An entry has no field for a description. Desktop takes one from the
// /v1/models row whose id is the entry's name, letter for letter (Wcs in
// its app.asar, 19.39161.7), and while no name in the list is a bare tier
// word it reads /v1/models only when the profile's modelDiscoveryEnabled
// says to (adminListObviatesDiscovery). So magpie's profile says to
// wherever it has magpie's list (agent.desktopSyncModels), and the rows
// listed by a "[1m]" id, which the list names without it, are there by
// that name too (desktopNamedRows). Without the first every model lost
// its note, its window and its provider once a tier was picked; without
// the second those listed by "[1m]" did (lixiaoshuang15 on X).

// desktopBehavesAs is the newest Claude model of each tier as Claude Code
// 2.1.321 knows them (its latest_per_family; Fable 5.2 has a prompt bundle
// of its own there). The Desktop catalog that build carries (v4371,
// 2026-11-09) still ends the fable tier at Fable 5.1, and a Claude Code
// older than 2.1.321 doesn't know Fable 5.2, so on one the fable tier runs
// with the generic prompt until it updates.
var desktopBehavesAs = map[string]string{
	"opus":   "claude-opus-5-5",
	"sonnet": "claude-sonnet-5-5",
	"haiku":  "claude-haiku-5-5",
	"fable":  "claude-fable-5-2",
}

// DesktopBehavesAs is the Claude model each picked tier's model runs as in
// Desktop's Code tab, by the id Desktop hands Claude Code (DesktopID); one
// Claude Code knows as a Claude model by that id has its own already
// (desktopRunsAs). A tier's own id for a model picked for two
// (desktopTierAlias) has none: Desktop hands Claude Code behavesAs from
// inferenceModels alone, and that id is listed in /v1/models only
// (DesktopTierRows). ok is false when the picks can't be read.
func DesktopBehavesAs() (as map[string]string, ok bool) {
	picked, ok := desktopTiersKnown()
	if !ok {
		return nil, false
	}
	tierOf := desktopTierOf(picked)
	shown, _ := provider.CatalogFor("claude-desktop")
	as = map[string]string{}
	for _, e := range shown {
		if t := tierOf[e.ID]; t != "" {
			if b := desktopRunsAs(e, DesktopID(e), t); b != "" {
				as[DesktopID(e)] = b
			}
		}
	}
	return as, true
}

// DesktopTierAliases are, by a picked model's catalog id, the ids Claude
// Desktop is shown it by for the tiers it is picked for after the first
// (desktopTierAlias): nil when no model is picked for two, or the picks
// can't be read.
func DesktopTierAliases() map[string][]string {
	picked, ok := desktopTiersKnown()
	if !ok {
		return nil
	}
	more := desktopSharedTiers(picked)
	if len(more) == 0 {
		return nil
	}
	out := map[string][]string{}
	shown, _ := provider.CatalogFor("claude-desktop")
	for _, e := range shown {
		for _, t := range more[e.ID] {
			out[e.ID] = append(out[e.ID], desktopTierAlias(e, t))
		}
	}
	return out
}

// DesktopInferenceModels is the inferenceModels list magpie gives Claude
// Desktop's profile: nil while no model it lists is picked for a tier and
// no two rows read alike there (desktopNamesClash), when Desktop finds
// magpie's models on its own (/v1/models). ok is false
// when the picks can't be read: whatever is written stays. A model picked
// for two tiers is tagged here with the first only; the later tiers are
// given it through /v1/models (DesktopTierRows), as every entry here is a
// row of Desktop's model menu, which the list replaces (yanghonghang on X:
// "Gemini 4 Hydrogen · haiku" in the menu beside Gemini 4 Hydrogen).
//
// Its source is the one Desktop's GET /v1/models is listed from:
// provider.CatalogFor("claude-desktop") made into Desktop's rows by
// desktopModels, so an id here is one the gateway serves as it is built.
// The written list is that as it was at the write: magpie writes it again
// on a catalog.Changed (agent.SyncCatalog), as Desktop starts and when
// Desktop asks for a model of it that the gateway no longer serves
// (DesktopListCheck), and Desktop reads it only as it starts. A model
// asked for from an older list is refused with why (menuStale), never
// answered by another (fishstar on Discord).
func DesktopInferenceModels() (list []map[string]any, ok bool) {
	picked, ok := desktopTiersKnown()
	if !ok {
		return nil, false
	}
	tierOf := desktopTierOf(picked)
	shown, _ := provider.CatalogFor("claude-desktop")
	rows := desktopModels(shown, true, true)
	tagged := false
	for i, m := range rows {
		e := shown[i]
		id, _ := m["id"].(string)
		name, long := strings.CutSuffix(id, "[1m]")
		// Desktop names an entry by its labelOverride, else its
		// catalog's name, else the discovered row's, else the id itself
		// (pzn, ngn in its app.asar, 4.4212), so where it reads no
		// /v1/models (modelDiscoveryEnabled the user's false) every
		// mythos-magpie-<n> read as that id (chengming0v0 on Discord).
		// Each entry is labelled as /v1/models labels its row, a
		// catalog-named Claude model too, whose provider only the
		// row's description says (desktopSaidBy).
		entry := map[string]any{"name": name, "labelOverride": m["display_name"]}
		if long {
			entry["supports1m"], entry["prefer1m"] = true, true
		} else if e.Context >= desktop1M {
			entry["supports1m"] = true
		}
		if t := tierOf[e.ID]; t != "" {
			tagged = true
			entry["anthropicFamilyTier"], entry["isFamilyDefault"] = t, true
			if b := desktopRunsAs(e, name, t); b != "" {
				entry["behavesAs"] = b
			}
		}
		list = append(list, entry)
	}
	if !tagged && !desktopNamesClash(rows) {
		return nil, true
	}
	return list, true
}

// desktopNamesClash says two of rows are ones Claude Desktop names after
// the same model of its own catalog (desktopCatalogNamed), so its menu
// reads them alike whatever their display_name says, and Desktop 5.11492
// tells them apart by the part of their ids that differs, "Opus 5.5
// (…5226054409.anthropic.claude-opu…)" (onkashiko on X: agy-cli's and
// another provider's claude-opus-5-5). Only an entry's labelOverride comes
// before the catalog's name, and Desktop leaves such an entry's label as
// it is (xVn in its app.asar, 5.11492: keep), so while two clash the list
// is written for each row's display_name ("Opus 5.5 · agy-cli"), as while
// a tier is picked. The ids stay as they are.
func desktopNamesClash(rows []map[string]any) bool {
	seen := map[string]bool{}
	for _, m := range rows {
		id, _ := m["id"].(string)
		c := desktopCatalogNamed(id)
		if c == "" {
			continue
		}
		if seen[c] {
			return true
		}
		seen[c] = true
	}
	return false
}

// desktopCatalogNamed is the Claude model of Desktop's catalog that it
// names a row of id by, as it reads ids (IC in its app.asar: lowercased,
// "[1m]" and a Bedrock-style "<profile>.anthropic." prefix and a date taken
// off), or "" for an id it names by display_name.
func desktopCatalogNamed(id string) string {
	m := strings.ToLower(strings.TrimSuffix(id, "[1m]"))
	if _, rest, ok := strings.Cut(m, desktopClaudeInfix); ok {
		m = rest
	}
	m = desktopDated.ReplaceAllString(m, "")
	if desktopClaude.MatchString(m) {
		return m
	}
	return ""
}

// DesktopListApplied says the configuration Claude Desktop applies on this
// computer lists models of its own (inferenceModels), magpie's list or the
// user's (agent.DesktopListApplied). nil, it doesn't.
var DesktopListApplied func() bool

// desktopNamedRows are the /v1/models rows, after rows (desktopModels),
// that Claude Desktop finds a listed model's description by while the
// profile it applies has a list (DesktopListApplied). Desktop takes the
// "[1m]" off a listed name (iS in its app.asar, 19.39161.7) and looks the
// row up by what is left (Wcs), so a model listed by its "[1m]" id had no
// row there, and its note, its window and its provider were on no line of
// the menu (lixiaoshuang15 on X). Each is its model's row by that name,
// with no tier: Desktop pins a tier from a tagged row by the row's id
// (shortnameIdentityOverrides), which stays the "[1m]" one's. None shows
// in the menu, which is the list. With no list the menu is these rows, and
// Desktop makes one of a plain id beside its "[1m]" one into a 200K entry
// and a 1M entry (Nwr, uDr), so there are none then.
func desktopNamedRows(rows []map[string]any) []map[string]any {
	if f := DesktopListApplied; f == nil || !f() {
		return nil
	}
	var out []map[string]any
	for _, m := range rows {
		id, _ := m["id"].(string)
		name, long := strings.CutSuffix(id, "[1m]")
		if !long {
			continue
		}
		r := maps.Clone(m)
		r["id"] = name
		delete(r, "anthropic_family_tier")
		delete(r, "is_family_default")
		out = append(out, r)
	}
	return out
}

// DesktopTierRows are the /v1/models rows, after rows (desktopModels of
// shown), that give Desktop's Code tab a model picked for two tiers for the
// later ones (desktopSharedTiers): the model's row under its tier's id
// (desktopTierAlias), tagged with that tier. Desktop keys its tiers by
// model id and reads one tier off a row, so the model's own row can't
// carry the second. Its Code tab pins a tier from a discovered row tagged
// with it (shortnameIdentityOverrides in its app.asar, 2.7032 and 4.23118)
// and one from inferenceModels over that, while its menu is the list alone
// (gXn, 4.23118: the discovered rows only name and describe the list's
// entries), so the later tier gets its model and no row of its own in the
// menu while inferenceModels is written.
func DesktopTierRows(shown []provider.Entry, rows []map[string]any) []map[string]any {
	picked, ok := desktopTiersKnown()
	if !ok {
		return nil
	}
	more := desktopSharedTiers(picked)
	var out []map[string]any
	for i, e := range shown {
		if i >= len(rows) {
			break
		}
		for _, t := range more[e.ID] {
			r := maps.Clone(rows[i])
			r["id"] = desktopTierAlias(e, t)
			r["display_name"] = fmt.Sprint(rows[i]["display_name"]) + " · " + t
			r["anthropic_family_tier"], r["is_family_default"] = t, true
			if strings.HasSuffix(fmt.Sprint(rows[i]["id"]), "[1m]") {
				r["supports_1m"] = true
			}
			out = append(out, r)
		}
	}
	return out
}

// desktopTierOf is the tier each picked model is tagged with: a model
// picked for two, the first (desktopModels); desktopSharedTiers has the
// rest.
func desktopTierOf(picked map[string]string) map[string]string {
	tierOf := map[string]string{}
	for _, t := range DesktopTierNames {
		if id := picked[t]; id != "" && tierOf[id] == "" {
			tierOf[id] = t
		}
	}
	return tierOf
}

// desktopSharedTiers are, by a picked model's catalog id, the tiers it is
// picked for after the first (desktopTierOf). Desktop keys inferenceModels
// by name and reads one tier off an entry (FPn in its app.asar, 4.23118:
// the entry of a tier's anthropicFamilyTier names its
// ANTHROPIC_DEFAULT_<TIER>_MODEL), so a model picked for sonnet and haiku
// left haiku with no model at all: Claude Code in the Code tab got an
// empty ANTHROPIC_DEFAULT_HAIKU_MODEL and ran its small tasks, WebFetch's
// page summaries among them, on the session's model (copilot's
// claude-opus-5.5, 94–244 s each, where the haiku pick answers in seconds).
// Each such tier gets an entry of its own (desktopTierAlias).
func desktopSharedTiers(picked map[string]string) map[string][]string {
	tierOf := desktopTierOf(picked)
	more := map[string][]string{}
	for _, t := range DesktopTierNames {
		if id := picked[t]; id != "" && tierOf[id] != t {
			more[id] = append(more[id], t)
		}
	}
	return more
}

// desktopTierKey is what the number of e's id for tier t is made of
// (desktopTierAlias), which aliased reads back.
func desktopTierKey(id, t string) string { return id + "\x00" + t }

// desktopTierAlias is the id Claude Desktop is shown e by for a tier it is
// picked for after the first (desktopSharedTiers): its own id's form
// (claudeLooking) under a number of its own, so Desktop keeps the two
// entries apart and Claude Code knows a Claude model by either, which
// aliased reads back to e and the gateway serves as the pick. A model
// listed by its own id has no number to change, and is listed for the
// tier as anthropic/magpie-<number>, which runs as e (desktopRunsAs).
func desktopTierAlias(e provider.Entry, t string) string {
	n := aliasNumber(desktopTierKey(e.ID, t))
	id := claudeLooking(e)
	if rest, ok := strings.CutPrefix(id, "magpie-"); ok {
		if i := strings.Index(rest, desktopClaudeInfix); i > 0 {
			return "magpie-" + n + rest[i:]
		}
	}
	if strings.HasPrefix(id, desktopEffortAlias) {
		return desktopEffortAlias + n
	}
	return desktopAlias + n
}

// desktopTiersKnown is DesktopTiers, ok false when the file is there and
// can't be read or parsed: no picks is something else than unknown picks.
func desktopTiersKnown() (map[string]string, bool) {
	out := map[string]string{}
	b, err := os.ReadFile(desktopTiersPath())
	switch {
	case errors.Is(err, os.ErrNotExist):
		return out, true
	case err != nil:
		return nil, false
	}
	if json.Unmarshal(b, &out) != nil {
		return nil, false
	}
	return out, true
}

// desktopRunsAs is the behavesAs of e, picked for tier t, listed by id:
// none when Claude Code knows a Claude model by that id on its own, else
// the Claude model e is, else t's newest. A routing group led by a Claude
// model is shown by its mythos-magpie-<n> (claudeLooking), which Claude
// Code doesn't know, so it is given the group's model, as a model listed
// by anthropic/magpie-<n> is.
func desktopRunsAs(e provider.Entry, id, t string) string {
	m := claudeModel(e)
	if m == "" {
		return desktopBehavesAs[t]
	}
	if strings.HasPrefix(id, desktopEffortAlias) || strings.HasPrefix(id, desktopAlias) {
		return m
	}
	return ""
}
