package catalog

import (
	"path/filepath"
	"testing"
)

// LiveShared is the chat models of the list, read once and shared; Live
// is a copy of them, so what a caller does to Live's list never reaches
// LiveShared's, with or without a model to leave out.
func TestLiveSharedIsLiveUncopied(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	for _, c := range []struct {
		name   string
		models []Model
		want   []string
	}{
		{"all chat", []Model{{ID: "a"}, {ID: "b"}}, []string{"a", "b"}},
		{"one draws", []Model{{ID: "a"}, {ID: "img", Draws: true}, {ID: "vid", Films: true}, {ID: "emb", Serves: "embeddings"}, {ID: "b"}}, []string{"a", "b"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := SaveLive("acct", "https://a/v1", c.models); err != nil {
				t.Fatal(err)
			}
			shared, at, ok := LiveShared("acct")
			if !ok || at.IsZero() {
				t.Fatalf("LiveShared not ok")
			}
			ids := func(ms []Model) (out []string) {
				for _, m := range ms {
					out = append(out, m.ID)
				}
				return out
			}
			if got := ids(shared); len(got) != len(c.want) || got[0] != c.want[0] || got[1] != c.want[1] {
				t.Fatalf("LiveShared = %v, want %v", got, c.want)
			}
			copied, _, _ := Live("acct")
			copied[0].Name = "changed"
			copied = append(copied, Model{ID: "added"})
			_ = copied
			again, _, _ := LiveShared("acct")
			if again[0].Name != "" || len(again) != len(c.want) {
				t.Fatalf("a change to Live's list reached LiveShared's: %+v", again)
			}
			// an append to the shared list is the caller's own
			grown := append(again, Model{ID: "grown"})
			if all, _ := LiveAll("acct"); len(all) > len(c.models) || &grown[0] == &again[0] {
				t.Fatalf("an append to LiveShared's list wrote into the one read")
			}
		})
	}
}
