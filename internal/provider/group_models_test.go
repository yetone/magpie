package provider

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// NG_shiyu on X: a group by pattern was a list of patterns on its page. A
// group shared now says which models they matched, by the names a public
// list has for them: Qoder's own gmodel as GLM-5.3. What only the user's
// relay calls a model stays here, and is counted; one the group names
// itself, in a weight, goes as it does there.
func TestPublicShareSaysWhatItsPatternsMatched(t *testing.T) {
	foundAsHome(t, Provider{ID: "myrelay", Name: "My Relay", Key: "sk-relay-secret", Chat: "http://127.0.0.1:1/v1",
		Models: []string{"GLM-5.2", "acme-vip/glm-5.4", "glm-5.4@1m", "acme-house-1", "acme-tuned", "glm-5.3-secret"}})
	if err := SaveGroup(Group{ID: "all", Name: "All", Members: []string{"qoder/gfmodel"}, Match: []string{"myrelay/*", "qoder/*"}, Routing: Weighted,
		Weights: map[string]int{"myrelay/acme-tuned": 3}, Placed: []string{"qoder/gmodel", "myrelay/acme-house-1", "myrelay/GLM-5.2"}}); err != nil {
		t.Fatal(err)
	}
	s, err := PublicShare("all")
	if err != nil {
		t.Fatal(err)
	}
	got := slices.Sorted(slices.Values(s.Models))
	if want := []string{"custom/acme-tuned", "custom/glm-5.2", "custom/glm-5.4", "qoder/glm-5.3"}; !slices.Equal(got, want) {
		t.Errorf("says it matched %v, want %v", got, want)
	}
	if s.Models[0] != "qoder/glm-5.3" {
		t.Errorf("not in the group's order: %v", s.Models)
	}
	// Ultimate, acme-house-1 and glm-5.3-secret; gfmodel is a member
	if s.Unnamed != 3 {
		t.Errorf("%d more, want 3 of %v", s.Unnamed, groupByID(t, "all").Matched)
	}
	raw, _ := json.Marshal(s)
	for _, leak := range []string{"myrelay", "My Relay", "sk-relay", "127.0.0.1", "acme-house", "acme-vip", "secret", "ltimate", "placed"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("carries %q: %s", leak, raw)
		}
	}
	// the rest of it is PublicGroup's, and says none
	p, err := PublicGroup("all")
	if err != nil || p.Models != nil || p.Unnamed != 0 {
		t.Fatalf("PublicGroup: %+v %v", p, err)
	}
	p.Group.Placed = nil
	a, _ := json.Marshal(p.Group)
	b, _ := json.Marshal(s.Group)
	if string(a) != string(b) {
		t.Errorf("the group itself differs:\n%s\n%s", a, b)
	}
	if text, err := ShareGroup("all"); err != nil || strings.Contains(text, "unnamed") || strings.Contains(text, `"models"`) {
		t.Errorf("the text to copy says them: %s %v", text, err)
	}
	// here every one of them is served, Qoder's by its public name too
	if here, of := SharedHere(s); here != 5 || of != 5 {
		t.Errorf("counts %d of %d of its own", here, of)
	}
}

// A group with no pattern says no models beside its members, and one whose
// patterns match more than SharedModelsMost counts the rest.
func TestPublicShareSaysSoManyModels(t *testing.T) {
	var ids []string
	weights := map[string]int{}
	for i := range SharedModelsMost + 7 {
		ids = append(ids, fmt.Sprintf("m%d", i))
		weights["mine/"+ids[i]] = 2
	}
	shareHome(t, Provider{ID: "mine", Name: "Mine", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: ids})
	for _, g := range []Group{{ID: "few", Name: "Few", Members: []string{"mine/m1"}}, {ID: "many", Name: "Many", Match: []string{"mine/*"}, Routing: Weighted, Weights: weights}} {
		if err := SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	if s, err := PublicShare("few"); err != nil || s.Models != nil || s.Unnamed != 0 {
		t.Errorf("a group with no pattern: %+v %v", s, err)
	}
	if s, err := PublicShare("many"); err != nil || len(s.Models) != SharedModelsMost || s.Unnamed != 7 {
		t.Errorf("says %d models and %d more, %v", len(s.Models), s.Unnamed, err)
	}
}

// A magpie from before the models were said (v0.1.7660) imports a share
// that says them as one that doesn't: the format is the one it knows, and
// what it reads of the text, these three, is unchanged.
func TestSharedModelsAndAnOlderMagpie(t *testing.T) {
	shareHome(t, Provider{ID: "mine", Name: "Mine", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"glm-5.3", "own"}})
	if err := SaveGroup(Group{ID: "all", Name: "All", Match: []string{"mine/*"}, Weights: map[string]int{"mine/own": 2}, Routing: Weighted}); err != nil {
		t.Fatal(err)
	}
	s, err := PublicShare("all")
	if err != nil || len(s.Models) == 0 {
		t.Fatalf("%+v %v", s, err)
	}
	raw, _ := json.Marshal(s)
	var old struct {
		Magpie  string          `json:"magpie"`
		Version int             `json:"version"`
		Group   json.RawMessage `json:"group"`
	}
	if err := json.Unmarshal(raw, &old); err != nil || old.Magpie != "routing-group" || old.Version != 1 {
		t.Fatalf("reads as %+v %v", old, err)
	}
	s.Models, s.Unnamed = nil, 0
	before, _ := json.Marshal(s)
	if after, _ := json.Marshal(old); string(after) != string(before) {
		t.Errorf("an older magpie reads\n%s\nwant\n%s", after, before)
	}
}

// What doesn't read as models are is left out, and the group is imported.
func TestReadSharedModels(t *testing.T) {
	long := "a/" + strings.Repeat("x", 300)
	for _, c := range []struct {
		say     string
		models  []string
		unnamed int
	}{
		{``, nil, 0},
		{`,"models":["a/x","b/y/z"],"unnamed":3`, []string{"a/x", "b/y/z"}, 3},
		{`,"models":["a/x","a/x","x","a/*","a/b c","a/\u001b[31m","` + long + `"],"unnamed":-3`, []string{"a/x"}, 0},
		{`,"models":"a/x","unnamed":"3"`, nil, 0},
		{`,"models":[1,"a/x"],"unnamed":1.5`, nil, 0},
		{`,"models":{"a":1},"unnamed":null`, nil, 0},
	} {
		s, err := ReadShared(`{"magpie":"routing-group","version":1,"group":{"name":"G","match":["a/*"]}` + c.say + `}`)
		if err != nil || s.Group.Name != "G" || !slices.Equal(s.Models, c.models) || s.Unnamed != c.unnamed {
			t.Errorf("%s: %q %d %+v %v", c.say, s.Models, s.Unnamed, s.Group, err)
		}
	}
}

// Which of the sharer's models one here is: whose it is says nothing, and
// neither do its case, its punctuation, a maker's name in front, a date or
// a context window behind (@1m). A version, a word of its own and a vendor's code
// name do.
func TestSharedModelIsTheSame(t *testing.T) {
	for _, c := range []struct {
		shared, here string
		same         bool
	}{
		{"theirs/deepseek-v4", "deepseek-v4", true},
		{"bailian-token-plan/qwen4-max", "Qwen4-Max", true},
		{"openrouter/deepseek/deepseek-v4", "deepseek-v4", true},
		{"theirs/deepseek-v4", "deepseek/deepseek-v4", true},
		{"theirs/glm-5.3", "glm-5-3", true},
		{"theirs/glm-5.3", "zhipu/GLM_5.3", true},
		{"theirs/deepseek-v4.1-flash", "deepseek-v4.1-flash@1m", true},
		{"theirs/deepseek-v4.1-flash", "deepseek-v4-1-flash-261017", true},
		{"theirs/glm-5.3", "glm-5.2", false},
		{"theirs/glm-5.3", "glm-5", false},
		{"theirs/glm-5.3", "glm-5.3-flash", false},
		{"theirs/qwen4-max", "qwen4-max-preview", false},
		{"theirs/minimax-m4", "minimax-m4-highspeed", false},
		{"theirs/qwen4-max", "qmodel_latest", false},
		{"openrouter/deepseek/deepseek-v4", "deepseek", false},
	} {
		shareHome(t, Provider{ID: "mine", Name: "Mine", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{c.here}})
		want := 0
		if c.same {
			want = 1
		}
		// as a member, and as what a pattern matched
		for _, s := range []SharedGroup{{Group: Group{Members: []string{c.shared}}}, {Group: Group{Match: []string{"theirs/*"}}, Models: []string{c.shared}}} {
			if here, of := SharedHere(s); here != want || of != 1 {
				t.Errorf("%s with %s here: %d of %d, want %d", c.shared, c.here, here, of, want)
			}
		}
	}
}
