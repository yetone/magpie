package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/yetone/magpie/internal/edit"
)

// ZCode (4.1) keeps the model of each built-in subagent in
// v2/agents-state.json under its data folder, which it reads again as it
// starts each subagent (readSubagentState):
//
//	{"builtInModelDefaultsRevision": 1,
//	 "builtInModelSelectionOverrides": {"Explore": {"providerId": …, "modelId": …, "options": {"reasoningLevel": …}}},
//	 "builtInModelInheritParent": ["general-purpose"], …}
//
// Its schema takes an override for general-purpose and Explore alone, and
// an override wins over builtInModelInheritParent: ZCode takes the role
// out of that list as it sets one (setBuiltInModelOverride). A file whose
// builtInModelDefaultsRevision is missing or below 1 has its overrides
// emptied by ZCode's migration, so magpie writes the revision ZCode does
// where there is none.
const (
	zcodeOverrides = "builtInModelSelectionOverrides"
	zcodeInherit   = "builtInModelInheritParent"
	zcodeRevision  = "builtInModelDefaultsRevision"
	// zcodeStateRevision is the builtInModelDefaultsRevision ZCode 4.1
	// writes
	zcodeStateRevision = 1
)

var zcodeSubagentRoles = [...]string{"general-purpose", "Explore"}

// zcodeSubagentsWas is what the roles were before magpie set them, kept in
// the stash until the field is cleared.
type zcodeSubagentsWas struct {
	// Roles are the overrides each role had, raw; a role with none isn't
	// in it
	Roles map[string]json.RawMessage `json:"roles,omitempty"`
	// Overrides says builtInModelSelectionOverrides was there
	Overrides bool `json:"overrides,omitempty"`
	// Inherit are the roles that were in builtInModelInheritParent
	Inherit []string `json:"inherit,omitempty"`
}

// zcodeState is the part of agents-state.json the field reads.
type zcodeState struct {
	Revision  *float64                   `json:"builtInModelDefaultsRevision"`
	Overrides map[string]json.RawMessage `json:"builtInModelSelectionOverrides"`
	Inherit   []string                   `json:"builtInModelInheritParent"`
}

func zcodeStateOf(raw []byte) (zcodeState, error) {
	var st zcodeState
	if len(raw) == 0 {
		return st, nil
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return st, fmt.Errorf("ZCode's agents-state.json: %w", err)
	}
	if v, ok := doc[zcodeOverrides]; ok {
		if json.Unmarshal(v, &st.Overrides) != nil || st.Overrides == nil {
			return st, errors.New("ZCode's builtInModelSelectionOverrides is not an object")
		}
	}
	if v, ok := doc[zcodeInherit]; ok && json.Unmarshal(v, &st.Inherit) != nil {
		return st, errors.New("ZCode's builtInModelInheritParent is not a list of names")
	}
	if v, ok := doc[zcodeRevision]; ok {
		var n float64
		if json.Unmarshal(v, &n) == nil {
			st.Revision = &n
		}
	}
	return st, nil
}

// zcodeRoleOn is the model role is set to on magpie, "" for another
// provider's or none.
func zcodeRoleOn(raw json.RawMessage) string {
	var sel struct {
		Provider string `json:"providerId"`
		Model    string `json:"modelId"`
	}
	if json.Unmarshal(raw, &sel) != nil || sel.Provider != magpieID {
		return ""
	}
	return sel.Model
}

// zcodeSubagentModel is the one model both built-in subagents are set to
// on magpie, "" while either is on another or they differ.
func zcodeSubagentModel(path string) string {
	raw, err := edit.Read(path)
	if err != nil {
		return ""
	}
	st, err := zcodeStateOf(raw)
	if err != nil {
		return ""
	}
	var model string
	for i, role := range zcodeSubagentRoles {
		m := zcodeRoleOn(st.Overrides[role])
		if m == "" || i > 0 && m != model {
			return ""
		}
		model = m
	}
	return model
}

// zcodeSetSubagents sets both built-in subagents to magpie's model, or,
// for "", puts back what they were before magpie set them. A role the
// user moved to a model of their own in ZCode since is theirs and left
// as it is; the options (reasoning level) a role was given meanwhile stay.
func zcodeSetSubagents(path, model string) error {
	key := "zcode.subagents:" + path
	stashMu.Lock()
	defer stashMu.Unlock()
	m, err := stashLoadChecked()
	if err != nil {
		return err
	}
	backup, saved := m[key]
	if !saved && model == "" && zcodeSubagentModel(path) == "" {
		return nil
	}
	raw, err := edit.Read(path)
	if err != nil {
		return err
	}
	st, err := zcodeStateOf(raw)
	if err != nil {
		return err
	}
	var was zcodeSubagentsWas
	if saved {
		if err := json.Unmarshal([]byte(backup), &was); err != nil {
			return fmt.Errorf("the stash's ZCode subagents: %w", err)
		}
	} else if model != "" {
		was.Overrides = st.Overrides != nil
		for _, role := range zcodeSubagentRoles {
			if v, ok := st.Overrides[role]; ok {
				if was.Roles == nil {
					was.Roles = map[string]json.RawMessage{}
				}
				was.Roles[role] = v
			}
			if slices.Contains(st.Inherit, role) {
				was.Inherit = append(was.Inherit, role)
			}
		}
	}
	var set []edit.KV
	var del []string
	inherit := slices.Clone(st.Inherit)
	if model != "" {
		for _, role := range zcodeSubagentRoles {
			set = append(set, edit.KV{Path: zcodeOverrides + "." + role + ".providerId", Value: magpieID},
				edit.KV{Path: zcodeOverrides + "." + role + ".modelId", Value: model})
			inherit = slices.DeleteFunc(inherit, func(s string) bool { return s == role })
		}
		if st.Revision == nil || *st.Revision < zcodeStateRevision {
			set = append(set, edit.KV{Path: zcodeRevision, Value: zcodeStateRevision})
		}
	} else {
		left := len(st.Overrides)
		for _, role := range zcodeSubagentRoles {
			cur, ok := st.Overrides[role]
			if !ok || zcodeRoleOn(cur) == "" {
				continue // none, or one the user picked in ZCode since
			}
			// in ZCode's list of roles that follow the parent's model
			// before, it is again
			if slices.Contains(was.Inherit, role) && !slices.Contains(inherit, role) {
				inherit = append(inherit, role)
			}
			prior, had := was.Roles[role]
			var fields, original map[string]json.RawMessage
			if had && json.Unmarshal(prior, &original) == nil && original != nil && json.Unmarshal(cur, &fields) == nil && fields != nil {
				for _, k := range []string{"providerId", "modelId"} {
					if v, ok := original[k]; ok {
						fields[k] = v
					} else {
						delete(fields, k)
					}
				}
				set = append(set, edit.KV{Path: zcodeOverrides + "." + role, Value: fields})
				continue
			}
			if had {
				set = append(set, edit.KV{Path: zcodeOverrides + "." + role, Value: prior})
				continue
			}
			// it had no override of its own: one with options alone isn't
			// one ZCode takes, so it goes whole
			del = append(del, zcodeOverrides+"."+role)
			left--
		}
		if !was.Overrides && left == 0 && st.Overrides != nil {
			del = append(del, zcodeOverrides)
		}
	}
	if !slices.Equal(inherit, st.Inherit) {
		set = append(set, edit.KV{Path: zcodeInherit, Value: inherit})
	}
	out, err := edit.PatchJSON(raw, set, del)
	if err != nil {
		return err
	}
	if !saved && model != "" {
		b, err := json.Marshal(was)
		if err != nil {
			return err
		}
		m[key] = string(b)
		if err := stashWrite(m); err != nil {
			return err
		}
	}
	if len(set) > 0 || len(del) > 0 {
		if err := edit.WriteAtomic(path, out); err != nil {
			return err
		}
	}
	if model == "" && saved {
		delete(m, key)
		return stashWrite(m)
	}
	return nil
}
