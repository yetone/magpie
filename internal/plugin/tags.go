package plugin

import (
	"strings"
	"sync"
)

// A plugin can change a model's tag while it runs (magpie.tag in host.js,
// Axel Burks on Discord: a tag that says what the vendor does now, pushed
// as the plugin learns it, as magpie.load is). What it pushes stands
// over the tag the model was listed with (Model.Tag) until it pushes
// again: a string, "" for no tag at all, or nothing (null), which gives
// the listed tag back.

// tagModels caps the models of one provider that keep a pushed tag, as
// host.js caps one call's; tagProviders caps the providers. A plugin
// pushing new ids every call can't grow either.
const (
	tagModels    = 1000
	tagProviders = 200
)

// tags are the pushed tags, by the plugin's provider id and then the
// model id lowercased. Nothing is saved, and a host that starts again
// starts with none (forgetTags): a tag is what the running plugin says.
var tags = struct {
	sync.Mutex
	m map[string]map[string]string
}{m: map[string]map[string]string{}}

// noteTags keeps a "tag" event's models: a tag (host.js has cleaned it,
// "" for none) or nil to drop the pushed one. A tag may name a model the
// provider doesn't list yet: it is kept by its id and shows once the
// model is listed. Models the event doesn't name keep theirs.
func noteTags(provider string, got map[string]*string) {
	if provider == "" || len(got) == 0 {
		return
	}
	tags.Lock()
	defer tags.Unlock()
	m := tags.m[provider]
	if m == nil {
		if len(tags.m) >= tagProviders {
			return
		}
		m = map[string]string{}
		tags.m[provider] = m
	}
	for id, v := range got {
		k := strings.ToLower(id)
		if k == "" {
			continue
		}
		if v == nil {
			delete(m, k)
			continue
		}
		if _, ok := m[k]; !ok && len(m) >= tagModels {
			continue
		}
		m[k] = *v
	}
	if len(m) == 0 {
		delete(tags.m, provider)
	}
}

// ModelTag is the tag the plugin last pushed for its provider's model (a
// model@size has its model's unless pushed itself), "" for none; ok is
// false when it pushed none, and the model's listed tag stands.
func ModelTag(provider, model string) (string, bool) {
	k := strings.ToLower(model)
	tags.Lock()
	defer tags.Unlock()
	m := tags.m[provider]
	t, ok := m[k]
	if i := strings.LastIndexByte(k, '@'); !ok && i > 0 {
		t, ok = m[k[:i]]
	}
	return t, ok
}

// ModelTags is every pushed tag, by plugin provider id and then the model
// id lowercased; nil when none is.
func ModelTags() map[string]map[string]string {
	tags.Lock()
	defer tags.Unlock()
	if len(tags.m) == 0 {
		return nil
	}
	out := make(map[string]map[string]string, len(tags.m))
	for p, m := range tags.m {
		c := make(map[string]string, len(m))
		for k, v := range m {
			c[k] = v
		}
		out[p] = c
	}
	return out
}

// forgetTags drops every pushed tag, as a host starts.
func forgetTags() {
	tags.Lock()
	tags.m = map[string]map[string]string{}
	tags.Unlock()
}

// ForgetTags is forgetTags for a test's cleanup.
func ForgetTags() { forgetTags() }

// NoteTagsForTest keeps tags as a "tag" event from provider's plugin does.
func NoteTagsForTest(provider string, got map[string]*string) { noteTags(provider, got) }
