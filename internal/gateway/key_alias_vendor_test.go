package gateway

import (
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/access"
)

// A key names a found group the way its vendor does, with a slash in the
// name (randymjones on X: anthropic/claude-opus-5.5, not
// auto/claude-opus-5.5). The model picker gives a found group by the id
// magpie keeps it by, group/auto-<slug>, while /v1/models lists it as
// auto/<model>: the name stands in the list where the group was, by
// either id, and a request by it reaches the group. A name spelt like
// one of the user's own providers' models wins for that key alone.
func TestGatewayKeyNamesAFoundGroupLikeItsVendor(t *testing.T) {
	for _, target := range []string{"group/auto-glm-5-3", "auto/glm-5.3"} {
		t.Run(target, func(t *testing.T) {
			fresh(t)
			serveOn(t, "a", "ka", []string{"glm-5.3", "x"}, &keyed{})
			serveOn(t, "b", "kb", []string{"glm-5.3"}, &keyed{})
			keys, secrets := newCaller(t, "Named", "Plain")
			if _, err := access.Update("aliases-key", access.Change{Key: keys[0].ID, Aliases: map[string]string{"zhipu/glm-5.3": target}}); err != nil {
				t.Fatal(err)
			}
			s := New()
			h := s.Handler()
			ids := keyListedIDs(t, h, secrets[0], "/v1/models")
			if !slices.Contains(ids, "zhipu/glm-5.3") || slices.Contains(ids, "auto/glm-5.3") || slices.Contains(ids, "group/auto-glm-5-3") {
				t.Fatalf("lists %v", ids)
			}
			if ids := keyListedIDs(t, h, secrets[1], "/v1/models"); slices.Contains(ids, "zhipu/glm-5.3") || !slices.Contains(ids, "auto/glm-5.3") {
				t.Fatalf("another key lists %v", ids)
			}
			if w := keyDo(h, secrets[0], "GET", "/v1/models/zhipu/glm-5.3", ""); w.Code != 200 {
				t.Fatalf("one model: %d %s", w.Code, w.Body.String())
			}
			w := keyDo(h, secrets[0], "POST", "/v1/chat/completions", `{"model":"zhipu/glm-5.3","messages":[{"role":"user","content":"hi"}]}`)
			if w.Code != 200 {
				t.Fatalf("by name: %d %s", w.Code, w.Body.String())
			}
			if r := s.trace.routes[len(s.trace.routes)-1]; r.Group == nil || r.Group.ID != "auto-glm-5-3" {
				t.Fatalf("not routed as the found group: %+v", r)
			}
			if w := keyDo(h, secrets[1], "POST", "/v1/chat/completions", `{"model":"zhipu/glm-5.3","messages":[{"role":"user","content":"hi"}]}`); w.Code == 200 {
				t.Fatalf("another key reached the name: %s", w.Body.String())
			}
			// a name spelt as a provider's model: the key's name wins for
			// that key, the provider's model for every other
			if _, err := access.Update("aliases-key", access.Change{Key: keys[0].ID, Aliases: map[string]string{"zhipu/glm-5.3": target, "a/x": target}}); err != nil {
				t.Fatal(err)
			}
			if w := keyDo(h, secrets[0], "POST", "/v1/chat/completions", `{"model":"a/x","messages":[{"role":"user","content":"hi"}]}`); w.Code != 200 {
				t.Fatalf("a/x by name: %d %s", w.Code, w.Body.String())
			} else if r := s.trace.routes[len(s.trace.routes)-1]; r.Group == nil || r.Group.ID != "auto-glm-5-3" {
				t.Fatalf("a/x by name went to %+v", r)
			}
			if w := keyDo(h, secrets[1], "POST", "/v1/chat/completions", `{"model":"a/x","messages":[{"role":"user","content":"hi"}]}`); w.Code != 200 {
				t.Fatalf("a/x for another key: %d %s", w.Code, w.Body.String())
			} else if r := s.trace.routes[len(s.trace.routes)-1]; r.Group != nil {
				t.Fatalf("a/x for another key went to a group: %+v", r)
			}
		})
	}
}
