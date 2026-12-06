package gateway

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A message that says the last reply failed is told to the smart
// template's classifier as the hard kind, asked in words or of a decision
// model, only when it chooses between the template's two intents by
// magpie's own instructions and a reply came before.
func TestClassifierToldACorrectionIsHard(t *testing.T) {
	ladder := []string{provider.IntentHard, provider.IntentEasy}
	reply := before{User: "make the build pass", Reply: "Done, the build passes now."}
	const chatSays = "is of kind 1, even when it is short"
	chat := func(intents []string, prev before) string {
		var req struct {
			Messages []struct{ Content string } `json:"messages"`
		}
		if err := json.Unmarshal(classifyBody("m", "", intents, prev, "还是不行"), &req); err != nil || len(req.Messages) != 2 {
			t.Fatalf("%v", err)
		}
		return req.Messages[1].Content
	}
	jev := func(intents []string, prev before) (string, string) {
		var got struct {
			Questions map[string]struct {
				Instructions string `json:"instructions"`
			} `json:"questions"`
		}
		if err := json.Unmarshal(jevBody("jev-latest", intents, nil, prev, false, "还是不行"), &got); err != nil {
			t.Fatal(err)
		}
		return got.Questions["intent"].Instructions, got.Questions["level"].Instructions
	}
	jevSays := `is "` + provider.IntentHard + `"`

	if s := chat(ladder, reply); !strings.Contains(s, chatSays) || !strings.Contains(s, "didn't work") {
		t.Errorf("ladder, asked in words: %s", s)
	}
	// hard listed second: its own number
	if s := chat([]string{provider.IntentEasy, provider.IntentHard}, reply); !strings.Contains(s, "is of kind 2, even when it is short") {
		t.Errorf("hard second: %s", s)
	}
	// after a turn of its kind, the correction still outweighs carrying on
	prev := reply
	prev.Intent = provider.IntentEasy
	if s := chat(ladder, prev); !strings.Contains(s, chatSays) || !strings.Contains(s, "was of kind 2") {
		t.Errorf("after an easy turn: %s", s)
	}
	if in, lv := jev(ladder, reply); !strings.Contains(in, jevSays) || !strings.Contains(lv, jevSays) {
		t.Errorf("ladder, decision model: %q %q", in, lv)
	}

	for name, c := range map[string]struct {
		intents []string
		prev    before
	}{
		"no reply before":       {ladder, before{User: "make the build pass"}},
		"nothing before":        {ladder, before{}},
		"the group's own words": {ladder, before{User: reply.User, Reply: reply.Reply, Prompt: "Sort by language."}},
		"a user's own intents":  {[]string{"coding", "a question"}, reply},
		"the hard one alone":    {[]string{provider.IntentHard, "a question"}, reply},
	} {
		if s := chat(c.intents, c.prev); strings.Contains(s, "didn't work") {
			t.Errorf("%s, asked in words: %s", name, s)
		}
		if in, lv := jev(c.intents, c.prev); strings.Contains(in, "didn't work") || strings.Contains(lv, "didn't work") {
			t.Errorf("%s, decision model: %q %q", name, in, lv)
		}
	}
}

// The words added name neither magpie nor any vendor: they go to the
// classifier's vendor.
func TestCorrectionAskNamesNoOne(t *testing.T) {
	reply := before{User: "u", Reply: "r"}
	b := strings.ToLower(string(classifyBody("m", "", []string{provider.IntentHard, provider.IntentEasy}, reply, "x")) +
		string(jevBody("jev", []string{provider.IntentHard, provider.IntentEasy}, nil, reply, false, "x")))
	for _, w := range []string{"magpie", "claude", "openai", "codex", "anthropic"} {
		if strings.Contains(b, w) {
			t.Errorf("names %q", w)
		}
	}
}
