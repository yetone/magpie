package usageapi

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// StagePlan is a Remote magpie's routing group (provider.RemotePlan) as
// the Routing page draws it: a member with no name of its own is called
// what it is and marked custom, as RemoteDays names a call's provider.
// The rest stays as that magpie said it. nil for one that can't be read,
// which the page draws as a leaf.
func StagePlan(plan json.RawMessage) json.RawMessage {
	var p map[string]json.RawMessage
	var members []map[string]any
	if json.Unmarshal(plan, &p) != nil {
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(p["members"]))
	d.UseNumber()
	if d.Decode(&members) != nil {
		return nil
	}
	for _, m := range members {
		id, _ := m["provider"].(string)
		name, _ := m["name"].(string)
		preset, _ := m["preset"].(string)
		if usage.SaysAddress(id) || usage.SaysAddress(name) || preset == "" && siteNamed(id, name) {
			m["provider"], m["name"] = customFace(id, preset)
			m["custom"] = true
		}
	}
	b, err := json.Marshal(members)
	if err != nil {
		return nil
	}
	p["members"] = b
	if b, err = json.Marshal(p); err != nil {
		return nil
	}
	return b
}

// siteNamed: a provider's name is its site's, and its id the one made of
// it (zoe-llm.org, zoe-llm-org).
func siteNamed(id, name string) bool {
	return strings.Contains(name, ".") && !strings.ContainsAny(name, " \t") && (id == provider.Slug(name) || strings.HasPrefix(id, provider.Slug(name)+"-"))
}
