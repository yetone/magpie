package usageapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// A member of a Remote magpie's group with no name of its own is a custom
// provider on the Routing page, or has its preset's name; the others, and
// all else that magpie said, are as it said it.
func TestStagePlanNamesNoAddress(t *testing.T) {
	plan := StagePlan(json.RawMessage(`{"id":"r","ref":"group/r","name":"R","routing":"order","rests":true,"later":{"a":[1,"b"]},
		"subs":[{"id":"s","name":"S","routing":"rotate","in":"r"}],"members":[
		{"provider":"10-0-0-5","name":"10.0.0.5","model":"m","kind":"provider","n":1,"ready":0,"resting":1,"rest":{"why":"rate","until":"2026-12-25T10:00:00Z"}},
		{"provider":"zoe-llm-org","name":"zoe-llm.org","model":"m","kind":"provider","n":1,"ready":1},
		{"provider":"zoe-llm-org-2","name":"zoe-llm.org","model":"m","kind":"provider","n":1,"ready":1},
		{"provider":"192-168-1-20-3000","name":"Attic","model":"m","kind":"provider","n":1,"ready":1},
		{"provider":"nas","name":"http://nas.zoe.example:11434","preset":"ollama","model":"m","kind":"provider","n":1,"ready":1},
		{"provider":"zai","name":"Z.ai","preset":"zai","model":"glm","kind":"provider","n":1,"ready":1,"new":true},
		{"provider":"relay","name":"My relay 2.0","model":"m","kind":"key","via":["s"],"n":2,"ready":2}]}`))
	testenv.EachString(t, plan, func(at, s string) {
		for _, no := range []string{"10.0.0", "10-0-0", "192-168", "zoe", "nas"} {
			if strings.Contains(s, no) {
				t.Errorf("%q at %s: %s", no, at, s)
			}
		}
	})
	var got struct {
		Later   json.RawMessage
		Rests   bool
		Subs    []map[string]any
		Members []map[string]any
	}
	if err := json.Unmarshal(plan, &got); err != nil || !got.Rests || string(got.Later) != `{"a":[1,"b"]}` || len(got.Subs) != 1 || len(got.Members) != 7 {
		t.Fatalf("%v %s", err, plan)
	}
	ids := map[any]bool{}
	for i, want := range []string{"Custom provider", "Custom provider", "Custom provider", "Custom provider", "Ollama", "Z.ai", "My relay 2.0"} {
		m := got.Members[i]
		ids[m["provider"]] = true
		if m["name"] != want || (m["custom"] == true) != (i < 5) || strings.HasPrefix(m["provider"].(string), "custom-") != (i < 5) {
			t.Errorf("member %d is %v, want %s", i, m, want)
		}
	}
	if len(ids) != 7 || got.Members[0]["rest"].(map[string]any)["why"] != "rate" || got.Members[5]["new"] != true || got.Members[6]["n"] != 2.0 {
		t.Errorf("the members: %s", plan)
	}
	for _, s := range []string{``, `null`, `[]`, `{"members":{}}`, `{"members":["http://10.0.0.5"]}`} {
		if p := StagePlan(json.RawMessage(s)); strings.Contains(string(p), "10.0.0.5") {
			t.Errorf("%s: %s", s, p)
		}
	}
}
