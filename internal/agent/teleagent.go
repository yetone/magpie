package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tidwall/jsonc"
	"github.com/yetone/magpie/internal/edit"
)

// TeleAgent keeps one OpenCode-shaped config for each account under users.
// Every account shares teleagent's model list and gateway key, while its row,
// applied values, stash and Library choices use the full teleagent#uid id.
const teleAgentID = "teleagent"

// teleAgentStash is what an account's config said before magpie took it over.
// Before is the original enabled_providers length, where magpie was appended.
type teleAgentStash struct {
	Provider    string `json:"provider,omitempty"`
	ProviderHad bool   `json:"providerHad,omitempty"`
	EnabledHad  bool   `json:"enabledHad,omitempty"`
	Before      int    `json:"before"`
	Added       bool   `json:"added,omitempty"`
}

func teleAgentAgents(home string) []*Agent {
	return teleAgentAgentsAt(home, filepath.Join(home, ".config"))
}

func teleAgentAgentsAt(home, cfg string) []*Agent {
	root := filepath.Join(cfg, "TeleAgent", "users")
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []*Agent
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		uid := entry.Name()
		path := teleAgentConfigPathAt(cfg, uid)
		if !isFile(path) {
			continue
		}
		dir := filepath.Dir(path)
		id := teleAgentID + "#" + uid
		a := openCodeOn(here(home), path, teleAgentID, "TeleAgent · "+uid, "generic", "", dir, "", nil)
		a.ID = id
		a.Description = "Multi-account AI agent with per-user JSONC configuration."
		teleAgentWrap(a)
		out = append(out, a)
	}
	return out
}

// teleAgentWrap adds TeleAgent's enabled_providers and original-provider
// ownership to the ordinary OpenCode wiring. No catalog or disconnect path is
// duplicated: every model set and catalog sync still goes through openCodeOn.
func teleAgentWrap(a *Agent) {
	for i := range a.Fields {
		set := a.Fields[i].Set
		a.Fields[i].Set = func(v string) error {
			if ref, ok := strings.CutPrefix(v, magpieID+"/"); ok && isMagpie(ref) {
				if err := teleAgentEnsure(a); err != nil {
					return err
				}
				return set(v)
			}
			f := pluggedFile{a.Path, "json"}
			before, had := f.raw(openCodeV1Key)
			_, managed, err := teleAgentSaved(a)
			if err != nil {
				return err
			}
			if err := set(v); err != nil {
				return err
			}
			if teleAgentOnMagpie(a) {
				return nil
			}
			if managed {
				return teleAgentRestore(a)
			}
			// openCodeOn takes a provider out on a default model. With no
			// takeover of ours, that provider is the user's and stays.
			if v == "" && had {
				return f.set([]edit.KV{{Path: openCodeV1Key, Value: f.back(before)}})
			}
			return nil
		}
	}
	sync := a.Sync
	a.Sync = func() error {
		_, managed, err := teleAgentSaved(a)
		if err != nil {
			return err
		}
		if managed {
			if err := teleAgentEnsure(a); err != nil {
				return err
			}
		}
		return sync()
	}
	a.Unwire = func() error { return teleAgentRestore(a) }
	atomic(a, a.Path)
}

func teleAgentOnMagpie(a *Agent) bool {
	for _, f := range a.Fields {
		if (f.Key == "model" || f.Key == "small") && usesMagpie(f.Get()) {
			return true
		}
	}
	return false
}

func teleAgentKey(a *Agent) string { return a.ID + ".teleagent" }

func teleAgentSaved(a *Agent) (teleAgentStash, bool, error) {
	var st teleAgentStash
	raw := stashShared()[teleAgentKey(a)]
	if raw == "" {
		return st, false, nil
	}
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return st, true, fmt.Errorf("read TeleAgent's saved wiring: %w", err)
	}
	return st, true, nil
}

// teleAgentEnabled reads enabled_providers strictly. A missing file or key is
// known to be absent; an unreadable file, invalid JSONC, null or a non-list is
// an error, never an empty configuration to write over.
func teleAgentEnabled(path string) (items []string, present bool, err error) {
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	if !edit.ValidJSONC(raw) {
		return nil, false, fmt.Errorf("%s isn't valid JSONC", path)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(jsonc.ToJSON(raw), &doc); err != nil || doc == nil {
		return nil, false, fmt.Errorf("%s isn't a JSONC object", path)
	}
	value, ok := doc["enabled_providers"]
	if !ok {
		return nil, false, nil
	}
	if err := json.Unmarshal(value, &items); err != nil || items == nil {
		return nil, false, fmt.Errorf("%s: enabled_providers isn't a list of names", path)
	}
	return items, true, nil
}

// teleAgentEnsure takes an account over once. It keeps the original provider
// and enabled-list state, retains every current list member and appends magpie
// only when it isn't already there.
// teleAgentEnsure takes an account over once. An absent enabled_providers key
// means every provider is allowed and is left absent. Only an existing list is
// extended, with its original membership and ownership retained for Disconnect.
func teleAgentEnsure(a *Agent) error {
	st, found, err := teleAgentSaved(a)
	if err != nil {
		return err
	}
	items, present, err := teleAgentEnabled(a.Path)
	if err != nil {
		return err
	}
	f := pluggedFile{a.Path, "json"}
	if found {
		if !present || slices.Contains(items, magpieID) {
			return nil
		}
		if !st.EnabledHad && !st.Added {
			// The user added a restrictive list during this takeover. Remember
			// that our Sync appended magpie before writing it.
			st.Added = true
			raw, _ := json.Marshal(st)
			if err := stashSave(map[string]string{teleAgentKey(a): string(raw)}); err != nil {
				return err
			}
		}
		items = append(items, magpieID)
		return f.set([]edit.KV{{Path: "enabled_providers", Value: items}})
	}

	st.Provider, st.ProviderHad = f.raw(openCodeV1Key)
	st.EnabledHad = present
	st.Before = len(items)
	st.Added = present && !slices.Contains(items, magpieID)
	raw, _ := json.Marshal(st)
	// The previous values must be durable before the first config write.
	if err := stashSave(map[string]string{teleAgentKey(a): string(raw)}); err != nil {
		return err
	}
	if !st.Added {
		return nil
	}
	items = append(items, magpieID)
	return f.set([]edit.KV{{Path: "enabled_providers", Value: items}})
}

// teleAgentRestore puts back the provider as its raw JSON and removes only the
// magpie entry this takeover appended. Members the user added since stay, as
// does an originally present magpie. An originally absent key goes only when
// nothing else is left; an originally empty one stays an empty array.
func teleAgentRestore(a *Agent) error {
	st, found, err := teleAgentSaved(a)
	if err != nil || !found {
		return err
	}
	items, present, err := teleAgentEnabled(a.Path)
	if err != nil {
		return err
	}
	f := pluggedFile{a.Path, "json"}
	if st.Added {
		current := slices.Clone(items)
		at := -1
		if st.Before >= 0 && st.Before < len(items) && items[st.Before] == magpieID {
			at = st.Before
		} else {
			at = slices.Index(items, magpieID)
		}
		if at >= 0 {
			items = slices.Delete(items, at, at+1)
		}
		switch {
		case !st.EnabledHad && len(items) == 0:
			if present {
				if err := f.del([]string{"enabled_providers"}); err != nil {
					return err
				}
			}
		case !slices.Equal(current, items) || !present:
			if err := f.set([]edit.KV{{Path: "enabled_providers", Value: items}}); err != nil {
				return err
			}
		}
	}
	if st.ProviderHad {
		if err := f.set([]edit.KV{{Path: openCodeV1Key, Value: f.back(st.Provider)}}); err != nil {
			return err
		}
	} else if err := f.del([]string{openCodeV1Key}); err != nil {
		return err
	}
	forget(teleAgentKey(a))
	return nil
}

// teleAgentConfigPath is an account's config under the given home.
func teleAgentConfigPath(home, uid string) string {
	return teleAgentConfigPathAt(filepath.Join(home, ".config"), uid)
}

func teleAgentConfigPathAt(cfg, uid string) string {
	return filepath.Join(cfg, "TeleAgent", "users", uid, "TeleAgent.jsonc")
}
