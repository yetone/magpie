package provider

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fakeDrafter answers a draft with answers in turn, and keeps what it was
// asked.
type fakeDrafter struct {
	answers []string
	asked   []string
}

func (f *fakeDrafter) ask(_ context.Context, system, user string) (string, error) {
	f.asked = append(f.asked, user)
	if len(f.answers) == 0 {
		return "", errors.New("no more answers")
	}
	a := f.answers[0]
	f.answers = f.answers[1:]
	return a, nil
}

// A draft is the model's group as SaveGroup would keep it, with words
// around the JSON read past, and nothing saved: the user saves it.
func TestDraftGroupIsCheckedNotSaved(t *testing.T) {
	deepseekHome(t, "deepseek-v4-pro", "deepseek-v4-flash")
	if err := SaveGroup(Group{ID: "coding", Name: "写代码", Members: []string{"deepseek/deepseek-v4-pro"}}); err != nil {
		t.Fatal(err)
	}
	f := &fakeDrafter{answers: []string{"Here it is:\n```json\n" + `{
		"name": "写代码", "id": "Coding", "summary": "难的给 Pro，简单的给 Flash。",
		"members": ["deepseek/deepseek-v4-pro", "magpie/deepseek/deepseek-v4-flash"],
		"routing": "order",
		"rules": [{"use": "deepseek/deepseek-v4-flash", "intent": "a quick question"},
		          {"use": "deepseek/deepseek-v4-flash", "time": {"from": "09:00", "to": "18:00"}}],
		"classifier": "deepseek/deepseek-v4-flash",
		"roles": {"deepseek/deepseek-v4-pro": "难题", "openai/gpt-9": "nothing", "deepseek/deepseek-v4-flash": " "},
		"unmet": ["没有 Claude"]
	}` + "\n```\nDone."}}
	d, err := DraftGroup(context.Background(), DraftAsk{Text: "写代码用强的，简单问题用便宜的", Lang: "zh", Zone: "Asia/Shanghai"}, f.ask)
	if err != nil {
		t.Fatal(err)
	}
	g := d.Group
	if d.Tries != 1 || g.Name != "写代码 2" || g.ID != "coding-2" {
		t.Errorf("tries %d, name %q, id %q: want a name and id no group has", d.Tries, g.Name, g.ID)
	}
	if !slices.Equal(g.Members, []string{"deepseek/deepseek-v4-pro", "deepseek/deepseek-v4-flash"}) || g.Routing != Ordered {
		t.Errorf("group %+v", g)
	}
	if len(g.Rules) != 2 || g.Rules[1].Time == nil || g.Rules[1].Time.Zone != "Asia/Shanghai" {
		t.Errorf("rules %+v: want the user's zone on hours", g.Rules)
	}
	if len(d.Roles) != 1 || d.Roles["deepseek/deepseek-v4-pro"] != "难题" {
		t.Errorf("roles %v: want only a member's, with words", d.Roles)
	}
	if !slices.Equal(d.Unmet, []string{"没有 Claude"}) || d.Summary == "" {
		t.Errorf("draft %+v", d)
	}
	if slices.ContainsFunc(Groups(), func(o Group) bool { return o.ID == g.ID }) {
		t.Error("the draft was saved")
	}
	// the model is shown the user's models and groups, the zone and the ask
	for _, want := range []string{"deepseek/deepseek-v4-pro |", "group/coding (写代码)", "Asia/Shanghai", "Simplified Chinese", "写代码用强的"} {
		if !strings.Contains(f.asked[0], want) {
			t.Errorf("the prompt has no %q:\n%s", want, f.asked[0])
		}
	}
}

// An answer magpie refuses is sent back with why, and the next answer is
// the draft.
func TestDraftGroupAsksAgainWithWhy(t *testing.T) {
	deepseekHome(t, "deepseek-v4-pro", "deepseek-v4-flash")
	f := &fakeDrafter{answers: []string{
		`{"name": "Mine", "members": ["anthropic/claude-opus-5.5", "deepseek/deepseek-v4-pro"]}`,
		`{"name": "Mine", "members": ["deepseek/deepseek-v4-pro"], "rules": [{"use": "deepseek/deepseek-v4-pro", "intent": "hard work"}]}`,
		`not JSON at all`,
		`{"name": "Mine", "members": ["deepseek/deepseek-v4-pro", "deepseek/deepseek-v4-flash"], "routing": "rotate"}`,
	}}
	var steps []int
	ask := DraftAsk{Text: "Claude first, DeepSeek after", Step: func(try int) { steps = append(steps, try) }}
	_, err := DraftGroup(context.Background(), ask, f.ask)
	if err == nil || len(f.asked) != DraftTries {
		t.Fatalf("err %v after %d asks: want refused after %d", err, len(f.asked), DraftTries)
	}
	if !slices.Equal(steps, []int{1, 2, 3}) {
		t.Errorf("steps heard %v, want each ask as it starts", steps)
	}
	if !strings.Contains(f.asked[1], "magpie refused it: these are not ids from the list: anthropic/claude-opus-5.5") {
		t.Errorf("second ask doesn't say why:\n%s", f.asked[1])
	}
	if !strings.Contains(f.asked[2], "needs the group's classifier") {
		t.Errorf("third ask doesn't say CheckGroup's why:\n%s", f.asked[2])
	}
	if !strings.Contains(f.asked[2], "Your answer was:") {
		t.Errorf("third ask doesn't show the answer refused:\n%s", f.asked[2])
	}
	f.answers = []string{`{"name": "Mine", "members": ["deepseek/deepseek-v4-pro"], "routing": "sideways"}`, f.answers[0]}
	f.asked = nil
	if d, err := DraftGroup(context.Background(), ask, f.ask); err != nil || d.Tries != 2 || d.Group.Routing != Rotate {
		t.Fatalf("draft %+v, %v", d, err)
	}
	if !strings.Contains(f.asked[1], `"sideways" is not a routing`) {
		t.Errorf("second ask:\n%s", f.asked[1])
	}
}

// A change to a draft shows the model the draft, keeps its id, and may
// keep its members.
func TestDraftGroupChangesADraft(t *testing.T) {
	deepseekHome(t, "deepseek-v4-pro", "deepseek-v4-flash")
	before := Group{ID: "mine", Name: "Mine", Members: []string{"deepseek/deepseek-v4-pro"}}
	f := &fakeDrafter{answers: []string{`{"name": "Mine", "id": "other", "members": ["deepseek/deepseek-v4-pro", "deepseek/deepseek-v4-flash"]}`}}
	d, err := DraftGroup(context.Background(), DraftAsk{Text: "add a cheap fallback", Before: &before}, f.ask)
	if err != nil {
		t.Fatal(err)
	}
	if d.Group.ID != "mine" || len(d.Group.Members) != 2 {
		t.Errorf("draft %+v", d.Group)
	}
	if !strings.Contains(f.asked[0], `"members":["deepseek/deepseek-v4-pro"]`) || !strings.Contains(f.asked[0], "add a cheap fallback") {
		t.Errorf("prompt:\n%s", f.asked[0])
	}
}

// Smart edit: a change to a saved group keeps its id and name (no "2"),
// and the group is not offered, or taken, as its own member.
func TestDraftGroupChangesASavedGroup(t *testing.T) {
	deepseekHome(t, "deepseek-v4-pro", "deepseek-v4-flash")
	for _, g := range []Group{
		{ID: "mine", Name: "Mine", Members: []string{"deepseek/deepseek-v4-pro"}},
		{ID: "other", Name: "Other", Members: []string{"deepseek/deepseek-v4-flash"}},
	} {
		if err := SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	before := Group{ID: "mine", Name: "Mine", Members: []string{"deepseek/deepseek-v4-pro"}}
	f := &fakeDrafter{answers: []string{
		`{"name": "Mine", "members": ["deepseek/deepseek-v4-pro", "group/mine"]}`,
		`{"name": "Mine", "members": ["deepseek/deepseek-v4-flash", "group/other"]}`,
	}}
	d, err := DraftGroup(context.Background(), DraftAsk{Text: "cheaper", Before: &before}, f.ask)
	if err != nil {
		t.Fatal(err)
	}
	if d.Tries != 2 || !strings.Contains(f.asked[1], "these are not ids from the list: group/mine") {
		t.Errorf("tries %d: want the group as its own member refused:\n%s", d.Tries, f.asked[len(f.asked)-1])
	}
	if d.Group.ID != "mine" || d.Group.Name != "Mine" || !slices.Equal(d.Group.Members, []string{"deepseek/deepseek-v4-flash", "group/other"}) {
		t.Errorf("draft %+v: want the saved group's id and name", d.Group)
	}
	if strings.Contains(f.asked[0], "group/mine (Mine)") || !strings.Contains(f.asked[0], "group/other (Other)") {
		t.Errorf("the groups offered as members:\n%s", f.asked[0])
	}
	if !strings.Contains(f.asked[0], "The group as it is now:") {
		t.Errorf("prompt:\n%s", f.asked[0])
	}
}

func TestDraftGroupNeedsWordsAndModels(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	f := &fakeDrafter{}
	if _, err := DraftGroup(context.Background(), DraftAsk{Text: "  "}, f.ask); err == nil {
		t.Error("no words: want an error")
	}
	if _, err := DraftGroup(context.Background(), DraftAsk{Text: "anything"}, f.ask); !errors.Is(err, ErrDraftNoModels) {
		t.Errorf("no models: %v", err)
	}
	if len(f.asked) != 0 {
		t.Error("the model was asked")
	}
}

// A router's hundreds of models are cut to its strongest and those the
// user's words name.
func TestDraftModelsCutARouter(t *testing.T) {
	var ms []rated
	for i := range 300 {
		ms = append(ms, tm("router", "model-"+strings.Repeat("x", i%7)+string(rune('a'+i%26))+strings.Repeat("y", i/26), 1, false, ""))
	}
	ms = append(ms, tm("router", "kimi-k3", 1, false, ""))
	got := cutDraftModels(ms, "use Kimi for long context")
	if len(got) > draftMost || len(got) < draftPerProvider {
		t.Fatalf("%d models", len(got))
	}
	if !slices.ContainsFunc(got, func(m rated) bool { return m.e.Model == "kimi-k3" }) {
		t.Error("the model the user named was cut")
	}
}
