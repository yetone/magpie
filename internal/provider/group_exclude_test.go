package provider

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

// blocking saves group pool of members and patterns ms with a blocklist.
func blocking(t *testing.T, id string, ms []string, out ...string) {
	t.Helper()
	g := Group{ID: id, Name: id, Exclude: out}
	for _, m := range ms {
		if IsPattern(m) {
			g.Match = append(g.Match, m)
		} else {
			g.Members = append(g.Members, m)
		}
	}
	if err := SaveGroup(g); err != nil {
		t.Fatal(err)
	}
}

// reached are the models group id asks, as "provider/model".
func reached(t *testing.T, id string) []string {
	t.Helper()
	_, ms, ok := FindGroup(GroupPrefix + id)
	if !ok {
		t.Fatalf("no group %q", id)
	}
	var out []string
	for _, m := range ms {
		out = append(out, m.Provider.ID+"/"+m.Model)
	}
	slices.Sort(out)
	return out
}

func blocked(t *testing.T, id string, want ...string) {
	t.Helper()
	if got := storedGroup(t, id).Exclude; !slices.Equal(got, want) {
		t.Errorf("%s keeps out %q, want %q", id, got, want)
	}
}

// A provider given another id, or a model another at its provider, stays
// out of the groups that kept it out.
func TestBlocklistFollowsARename(t *testing.T) {
	shareHome(t, serving("relay", "a", "b", "big-mini", "e"), serving("other", "c", "d"))
	blocking(t, "pool", []string{"*"}, "Relay/A", "relay/b", "relay/*-mini", "free:relay/*", "re:^relay/e$", "other/c", "re:/zz$", "*-nano")
	blocking(t, "all", []string{"other/d", "relay/a"}, "relay/*")
	if err := Rename("relay", "home"); err != nil {
		t.Fatal(err)
	}
	blocked(t, "pool", "home/A", "home/b", "home/*-mini", "free:home/*", "re:^home/e$", "other/c", "re:/zz$", "*-nano")
	blocked(t, "all", "home/*")
	if got := reached(t, "pool"); !slices.Equal(got, []string{"other/d"}) {
		t.Errorf("pool asks %v", got)
	}
	if got := reached(t, "all"); !slices.Equal(got, []string{"other/d"}) {
		t.Errorf("all asks %v", got)
	}

	blocking(t, "ids", []string{"*"}, "OTHER/D", "home/*")
	if _, changed, err := SetModelID("other/d", "mine"); err != nil || !changed {
		t.Fatal(changed, err)
	}
	blocked(t, "ids", "other/mine", "home/*")
	if got := reached(t, "ids"); !slices.Equal(got, []string{"other/c"}) {
		t.Errorf("ids asks %v", got)
	}
}

// Copies of a provider made one keep out what each did; copies kept out
// differently aren't made one, or the first's keys would be asked.
func TestBlocklistFollowsAFold(t *testing.T) {
	foldHome(t)
	saveAll(t, nvidiaCopy("nvidia", "NVIDIA #001", "nvapi-1"), nvidiaCopy("nvidia-2", "NVIDIA #002", "nvapi-2"),
		Provider{ID: "mistral", Name: "Mistral #0001", Key: "m1", Chat: "https://api.mistral.ai/v1", Models: []string{"mistral-large"}},
		Provider{ID: "mistral-2", Name: "Mistral #0002", Key: "m2", Chat: "https://api.mistral.ai/v1", Models: []string{"mistral-large"}})
	blocking(t, "pool", []string{"nvidia/deepseek-ai/deepseek-v4", "nvidia-2/deepseek-ai/deepseek-v4"},
		"nvidia/z-ai/glm-5.3", "nvidia-2/z-ai/glm-5.3", "free:nvidia/*", "free:nvidia-2/*", "mistral-2/*")
	if n, err := FoldCopies(); err != nil || n != 1 {
		t.Fatalf("folded %d: %v", n, err)
	}
	blocked(t, "pool", "nvidia/z-ai/glm-5.3", "free:nvidia/*", "mistral-2/*")
	if _, err := Find("mistral-2"); err != nil {
		t.Error("made one with a copy that isn't kept out:", err)
	}
}

func TestBlocklistFollowsAGroupsRename(t *testing.T) {
	shareHome(t, serving("work", "a", "b"))
	blocking(t, "inner", []string{"work/a"})
	blocking(t, "outer", []string{"group/inner", "work/b"}, "group/inner")
	if err := RenameGroup("inner", "within"); err != nil {
		t.Fatal(err)
	}
	blocked(t, "outer", "group/within")
	if got := reached(t, "outer"); !slices.Equal(got, []string{"work/b"}) {
		t.Errorf("outer asks %v", got)
	}
}

// What a group keeps out it keeps out of a group in it too, however many
// down, and by the name a member's provider has now.
func TestBlocklistHoldsInAGroupInTheGroup(t *testing.T) {
	shareHome(t, serving("work", "a", "b"), serving("far", "a", "b"))
	blocking(t, "deep", []string{"far/a", "work/b", "far/b"})
	blocking(t, "inner", []string{"work/a", "work/b", "group/deep"}, "far/b")
	if err := SaveGroup(Group{ID: "picked", Name: "Picked", Routing: Manual, Members: []string{"work/a", "work/b"}, Pick: "work/a"}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		out  []string
		want []string
	}{
		{nil, []string{"far/a", "work/a", "work/b"}},
		{[]string{"work/*"}, []string{"far/a"}},
		{[]string{"WORK/a"}, []string{"far/a", "work/b"}},
		{[]string{"group/deep"}, []string{"work/a", "work/b"}},
		{[]string{"group/inner", "re:^far/"}, []string{"work/a"}},
		{[]string{"free:work/*"}, []string{"far/a", "work/a", "work/b"}}, // none of them is free
	} {
		blocking(t, "outer", []string{"group/inner", "group/picked"}, c.out...)
		if got := slices.Compact(reached(t, "outer")); !slices.Equal(got, c.want) {
			t.Errorf("without %q it asks %v, want %v", c.out, got, c.want)
		}
	}
	// the group in it asks what it did
	if got := slices.Compact(reached(t, "inner")); !slices.Equal(got, []string{"far/a", "work/a", "work/b"}) {
		t.Errorf("inner asks %v", got)
	}
}

// A group shared in public names its blocklist's providers as it names its
// members', and no account.
func TestBlocklistInAPublicShare(t *testing.T) {
	shareHome(t, serving("acme-internal", "a", "b", "c"), serving("other", "d"))
	blocking(t, "pool", []string{"acme-internal/c"}, "acme-internal/a", "acme-internal/b*", "free:acme-internal/*", "re:^acme-internal/x")
	s, err := PublicGroup("pool")
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(s); strings.Contains(string(raw), "acme-internal") {
		t.Errorf("names the user's provider: %s", raw)
	}
	if want := []string{"custom/a", "custom/b*", "free:custom/*", "re:^custom/x"}; !slices.Equal(s.Group.Exclude, want) {
		t.Errorf("keeps out %q, want %q", s.Group.Exclude, want)
	}

	// read back over the group it is of, what it kept out stays out
	blocking(t, "pool", []string{"acme-internal/c", "other/d"}, "acme-internal/a", "acme-internal/b*")
	if s, err = PublicGroup("pool"); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportShared(s, nil, true); err != nil {
		t.Fatal(err)
	}
	blocked(t, "pool", "acme-internal/a", "acme-internal/b*")

	g := Group{Members: []string{"other/d"}, Exclude: []string{WithMemberAccount("other/d", "me@example.com"), "other/e"}}
	withoutMemberAccounts(&g)
	if !slices.Equal(g.Exclude, []string{"other/e"}) {
		t.Errorf("an account in a share: %q", g.Exclude)
	}
}

// A shared group keeps out here what it does there: of the provider taken
// for one that isn't here too, and one that can't be read is refused rather
// than added without its blocklist.
func TestBlocklistOfAnImportedGroup(t *testing.T) {
	shareHome(t, serving("work", "a", "b", "c"))
	s := standIn("custom/*", "a", "b", "c")
	s.Group.Exclude = []string{"custom/b", "custom/c*", "re:^custom/zz", "elsewhere/*"}
	res, err := ImportShared(s, WithPatterns(s, nil, nil, false), false)
	if err != nil {
		t.Fatal(err)
	}
	blocked(t, res.ID, "work/b", "work/c*", "re:^work/zz", "elsewhere/*")
	if got := reached(t, res.ID); !slices.Equal(got, []string{"work/a"}) {
		t.Errorf("asks %v", got)
	}

	s = standIn("work/*")
	s.Group.Exclude = []string{"work/b", "re:[unclosed"}
	var se *ShareError
	if res, err := ImportShared(s, nil, false); !errors.As(err, &se) || se.Why != "unreadable" {
		t.Errorf("added %+v without its blocklist: %v", res, err)
	}
}
