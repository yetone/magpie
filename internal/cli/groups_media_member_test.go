package cli

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// A group of embedding models, which /v1/embeddings answers with, read
// "not served" and "no member ready" in `magpie groups` and `magpie group
// <id>`, as its members were drawn on the Routing page (小八 on Discord):
// both asked the chat lists alone. A model on no list still isn't served.
func TestGroupsMemberOfAnotherAPIIsServed(t *testing.T) {
	groupsHome(t)
	p := provider.Provider{ID: "moark", Name: "Moark", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"text"}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(p.ID, p.Chat, []catalog.Model{{ID: "text"}, {ID: "emb-a", Serves: catalog.ServesEmbedding}}); err != nil {
		t.Fatal(err)
	}
	show := func(member string) string {
		t.Helper()
		if err := provider.SaveGroup(provider.Group{ID: "vectors", Name: "Vectors", Members: []string{member}}); err != nil {
			t.Fatal(err)
		}
		all, err := stdoutOf(t, groups)
		if err != nil {
			t.Fatal(err)
		}
		one, err := stdoutOf(t, func() error { return groupCmd([]string{"group", "vectors"}) })
		if err != nil {
			t.Fatal(err)
		}
		return all + one
	}
	if out := show("moark/emb-a"); strings.Contains(out, "not served") || strings.Contains(out, "no member ready") || !strings.Contains(out, "emb-a") {
		t.Errorf("an embedding model its provider serves:\n%s", out)
	}
	if out := show("moark/nothing-here"); !strings.Contains(out, "not served") || !strings.Contains(out, "no member ready") {
		t.Errorf("a model on no list reads as served:\n%s", out)
	}
}
