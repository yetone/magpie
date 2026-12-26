package provider

import (
	"context"
	"errors"
	"fmt"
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

// A model that thinks its whole reply away answers with nothing: what is
// said is that, and what helps, not that a group was refused (hhhhhhhhhhh
// on Discord).
func TestDraftGroupOfAnEmptyAnswerSaysSo(t *testing.T) {
	deepseekHome(t, "deepseek-v4-pro", "deepseek-v4-flash")
	for _, empty := range []string{"", " \n", "<think>big for code…</think>\n"} {
		f := &fakeDrafter{answers: []string{empty, empty, empty}}
		_, err := DraftGroup(context.Background(), DraftAsk{Text: "big for code"}, f.ask)
		if err == nil || !strings.Contains(err.Error(), "answered with nothing") || !strings.Contains(err.Error(), "less thinking") || strings.Contains(err.Error(), "refused") {
			t.Errorf("%q: %v", empty, err)
		}
		if len(f.asked) != DraftTries {
			t.Errorf("%q: %d asks, want %d", empty, len(f.asked), DraftTries)
		}
	}
	// words with no group in them are still a refused answer
	f := &fakeDrafter{answers: []string{"no", "", "I can't"}}
	if _, err := DraftGroup(context.Background(), DraftAsk{Text: "big for code"}, f.ask); err == nil || !strings.Contains(err.Error(), "no JSON object") {
		t.Errorf("words: %v", err)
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

// agentcompassHome is deepseekHome with a decision provider set up as
// AgentCompass's Mode B registers one: no conversation endpoint, its one
// model a routing group's classifier.
func agentcompassHome(t *testing.T) {
	t.Helper()
	deepseekHome(t, "deepseek-v4-pro", "deepseek-v4-flash")
	if err := Save(Provider{ID: "agentcompass", Name: "AgentCompass", Key: "k", Decide: "http://127.0.0.1:1/v1",
		Models: []string{"agentcompass-systemone"}}); err != nil {
		t.Fatal(err)
	}
}

// The user's decision models are offered as classifiers, apart from the
// models a group is made of (VantH_off on X: can Smart create use
// AgentCompass?): the model may name one as the classifier, never as a
// member, and the draft is a group CheckGroup takes.
func TestDraftGroupOffersDecisionClassifiers(t *testing.T) {
	agentcompassHome(t)
	const cl = "agentcompass/agentcompass-systemone"
	f := &fakeDrafter{answers: []string{
		`{"name": "By task", "members": ["deepseek/deepseek-v4-pro", "` + cl + `"]}`,
		`{"name": "By task", "summary": "AgentCompass judges each turn.", "members": ["deepseek/deepseek-v4-pro", "deepseek/deepseek-v4-flash"], "routing": "order",
		  "rules": [{"use": "deepseek/deepseek-v4-pro", "intent": "a hard task"}, {"use": "deepseek/deepseek-v4-flash", "intent": "an easy task"}],
		  "classifier": "` + cl + `"}`,
	}}
	d, err := DraftGroup(context.Background(), DraftAsk{Text: "按任务难度挑模型", Lang: "zh"}, f.ask)
	if err != nil {
		t.Fatal(err)
	}
	if d.Tries != 2 || !strings.Contains(f.asked[1], cl+" is a decision model: it may only be the classifier") {
		t.Errorf("tries %d: want a decision model as a member refused, with why:\n%s", d.Tries, f.asked[len(f.asked)-1])
	}
	if d.Group.Classifier != cl || slices.Contains(d.Group.Members, cl) {
		t.Errorf("group %+v: want the decision model as the classifier alone", d.Group)
	}
	// shown apart, as classifiers only, and never among the members
	prompt := f.asked[0]
	i := strings.Index(prompt, "Decision models")
	if i < 0 || !strings.Contains(prompt[i:], cl+" | agentcompass-systemone | AgentCompass") {
		t.Fatalf("the prompt offers no decision model:\n%s", prompt)
	}
	if strings.Contains(prompt[:i], cl) {
		t.Errorf("the decision model is offered as a member:\n%s", prompt)
	}
	if len(d.Unmet) != 0 {
		t.Errorf("unmet %v: AgentCompass is set up", d.Unmet)
	}
}

// A decision provider the user names that isn't set up here is said in
// unmet, in the user's language, when the model's answer leaves it out;
// the model is told so too. One that is set up is never said.
func TestDraftGroupSaysANamedDeciderIsMissing(t *testing.T) {
	deepseekHome(t, "deepseek-v4-pro", "deepseek-v4-flash")
	answer := `{"name": "By task", "members": ["deepseek/deepseek-v4-pro", "deepseek/deepseek-v4-flash"], "routing": "order",
		"rules": [{"use": "deepseek/deepseek-v4-flash", "intent": "an easy task"}], "classifier": "deepseek/deepseek-v4-flash"}`
	f := &fakeDrafter{answers: []string{answer}}
	d, err := DraftGroup(context.Background(), DraftAsk{Text: "用 AgentCompass 按难度分流", Lang: "zh"}, f.ask)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.asked[0], "AgentCompass") || !strings.Contains(f.asked[0], `say so in "unmet"`) {
		t.Errorf("the model isn't told AgentCompass isn't set up:\n%s", f.asked[0])
	}
	if len(d.Unmet) != 1 || !strings.Contains(d.Unmet[0], "AgentCompass") || !strings.Contains(d.Unmet[0], "分类") {
		t.Errorf("unmet %q: want AgentCompass said missing, in Chinese", d.Unmet)
	}
	// the model said it itself: not said twice
	f = &fakeDrafter{answers: []string{strings.Replace(answer, `"routing"`, `"unmet": ["没有装 agentcompass"], "routing"`, 1)}}
	if d, err = DraftGroup(context.Background(), DraftAsk{Text: "用 AgentCompass 按难度分流", Lang: "zh"}, f.ask); err != nil || len(d.Unmet) != 1 {
		t.Errorf("unmet %q, %v: want the model's line alone", d.Unmet, err)
	}
	// set up: nothing said, and nothing told
	agentcompassHome(t)
	f = &fakeDrafter{answers: []string{answer}}
	if d, err = DraftGroup(context.Background(), DraftAsk{Text: "用 AgentCompass 按难度分流", Lang: "zh"}, f.ask); err != nil || len(d.Unmet) != 0 {
		t.Errorf("unmet %q, %v: AgentCompass is set up", d.Unmet, err)
	}
	if strings.Contains(f.asked[0], `say so in "unmet"`) {
		t.Errorf("told a set-up decider is missing:\n%s", f.asked[0])
	}
}

// A decision model the user names is shown to the draft and allowed as
// its classifier past draftDecidersMost, and never said not to be set up
// (#9571, ManTouMT's test). Two providers named past the cap each keep one.
func TestDraftGroupKeepsNamedDeciderPastCap(t *testing.T) {
	deepseekHome(t, "deepseek-v4-pro", "deepseek-v4-flash")
	var ids []string
	for i := 1; i <= draftDecidersMost; i++ {
		ids = append(ids, fmt.Sprintf("rank-%02d", i))
	}
	for _, p := range []Provider{
		{ID: "aa-ranker", Name: "AA Ranker", Key: "k", Decide: "http://127.0.0.1:1/v1", Models: ids},
		{ID: "zz-ranker", Name: "ZZ Ranker", Key: "k", Decide: "http://127.0.0.1:1/v1", Models: []string{"judge"}},
	} {
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if all := OfferedDeciders(nil); len(all) <= draftDecidersMost || all[len(all)-1].ID != "zz-ranker/judge" {
		t.Fatalf("offered deciders %d, want zz-ranker/judge past %d", len(all), draftDecidersMost)
	}
	const cl = "zz-ranker/judge"
	answer := `{"name": "By task", "members": ["deepseek/deepseek-v4-pro", "deepseek/deepseek-v4-flash"], "routing": "order",
		"rules": [{"use": "deepseek/deepseek-v4-flash", "intent": "an easy task"}], "classifier": "` + cl + `"}`
	for _, text := range []string{"Use ZZ Ranker as the classifier", "Use AA Ranker or ZZ Ranker as the classifier", "用 zz-ranker 分流"} {
		f := &fakeDrafter{answers: []string{answer}}
		d, err := DraftGroup(context.Background(), DraftAsk{Text: text, Lang: "en"}, f.ask)
		if err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		if d.Group.Classifier != cl {
			t.Errorf("%q: classifier %q, want %q", text, d.Group.Classifier, cl)
		}
		if !strings.Contains(f.asked[0], cl) {
			t.Errorf("%q: the draft isn't shown %s:\n%s", text, cl, f.asked[0])
		}
		if len(d.Unmet) != 0 || strings.Contains(f.asked[0], `say so in "unmet"`) {
			t.Errorf("%q: unmet %q, or the draft told a set-up decider is missing", text, d.Unmet)
		}
	}
	// named by nobody: the first draftDecidersMost, as offered
	f := &fakeDrafter{answers: []string{strings.Replace(answer, cl, "aa-ranker/rank-01", 1)}}
	if _, err := DraftGroup(context.Background(), DraftAsk{Text: "split by difficulty", Lang: "en"}, f.ask); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(f.asked[0], cl) || !strings.Contains(f.asked[0], "aa-ranker/rank-20") {
		t.Errorf("unnamed: want the first %d offered:\n%s", draftDecidersMost, f.asked[0])
	}
}

// A limit of tokens told in words (IsaacInJoy on X) is a pause with an
// amount: in the hours named, or by the day in the user's zone.
func TestDraftGroupWithATokenLimit(t *testing.T) {
	deepseekHome(t, "deepseek-v4-pro", "deepseek-v4-flash")
	f := &fakeDrafter{answers: []string{`{"name": "Work", "id": "work", "summary": "s",
		"members": ["deepseek/deepseek-v4-pro", "deepseek/deepseek-v4-flash"], "routing": "order",
		"rules": [{"use": "deepseek/deepseek-v4-pro", "pause": true, "time": {"from": "08:30", "to": "17:30"}, "after": {"tokens": 100000000}},
		          {"use": "deepseek/deepseek-v4-flash", "pause": true, "after": {"tokens": 5000000}}]}`}}
	d, err := DraftGroup(context.Background(), DraftAsk{Text: "8:30到17:30限额1亿token", Lang: "zh", Zone: "Asia/Shanghai"}, f.ask)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, r := range d.Group.Rules {
		lines = append(lines, r.Line())
	}
	if want := []string{"pause=deepseek/deepseek-v4-pro after=100m time=08:30-17:30 tz=Asia/Shanghai", "pause=deepseek/deepseek-v4-flash after=5m tz=Asia/Shanghai"}; d.Tries != 1 || !slices.Equal(lines, want) {
		t.Errorf("%d tries, rules %q, want %q", d.Tries, lines, want)
	}
}
