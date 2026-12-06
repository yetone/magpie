package gui

import (
	"encoding/json"
	"io/fs"
	"reflect"
	"strings"
	"testing"

	"github.com/MoeForge/moejs"
)

// Exercise the shipped card renderer without a browser or a listening server
func TestManualPickUnavailable(t *testing.T) {
	raw, err := fs.ReadFile(staticFS(), "plugins/routing/client.js")
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	start := strings.Index(source, "  function pickRow(g) {")
	end := strings.Index(source, "\n  function groupEditor(g) {")
	if start < 0 || end <= start {
		t.Fatal("manual card renderer not found")
	}
	// the save spreads the group as it is (savedOf), taken as shipped
	so := strings.Index(source, "  const savedOf = (g) =>")
	if so < 0 {
		t.Fatal("savedOf not found")
	}
	savedOf := source[so : so+strings.Index(source[so:], "\n")]
	module, err := moejs.Compile("manual-pick", `
const calls = [];
function el(tag, className, text = "") {
  return { tag, className, text, children: [], dataset: {}, attrs: {},
    setAttribute(k, v) { this.attrs[k] = v; },
    append(...nodes) { this.children.push(...nodes); } };
}
const t = (s, args = {}) => s.replace(/\{(\w+)\}/g, (_, k) => args[k]);
const memberIcon = () => el("span", "ic");
const memberName = id => id;
const memberLabel = (g, id) => id;
const memberNote = () => "";
const speedIn = () => "";
const freeIn = () => false;
const offWords = () => "provider switched off";
// as client.js's: an image or video member, in a group with a chat member
const makesOf = (id, g) => g.memberInfo.find((x) => x.id === id)?.makes || "";
const skipsChat = (members, id, g) => !!makesOf(id, g) && members.some((x) => !makesOf(x, g));
const skipsChatWords = () => "a chat sent to this group goes on past it";
const namedOf = g => g.members;
const groupAction = (action, body) => calls.push({ action, body });
`+savedOf+`
`+source[start:end]+`
export function render(g) {
  const before = JSON.stringify(g), row = pickRow(g);
  row.children[0].onclick({ stopPropagation() {} });
  const selectedCalls = calls.length;
  row.children[1].onclick({ stopPropagation() {} });
  return {
    unchanged: before === JSON.stringify(g), selectedCalls, calls,
    buttons: row.children.map(b => ({
      classes: b.className, checked: b.attrs["aria-checked"], title: b.title,
      label: b.children.filter(c => c.className === "rt-pick-unavailable").map(c => c.text).join("")
    }))
  };
}`)
	if err != nil {
		t.Fatal(err)
	}
	hook, err := module.Hook("render")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		info  string
		off   bool
		why   string
		label string
	}{
		{"missing model", `[{"id":"relay/old","ready":false}]`, true, "No provider serves relay/old now", "no provider serves it now"},
		// its note says switched off; the label would say it twice
		{"provider off", `[{"id":"relay/old","ready":false,"providerOff":true}]`, true, "provider switched off", ""},
		{"available", `[{"id":"relay/old","ready":true}]`, false, "", ""},
		// an image model a chat goes on past (Sun QAQ on Discord)
		{"image member", `[{"id":"relay/old","ready":true,"makes":"image"},{"id":"relay/current","ready":true}]`, true, "a chat sent to this group goes on past it", "chats skip it"},
		{"no readiness data", `[]`, false, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt := moejs.NewRuntime(moejs.Options{})
			if err := rt.Load(module); err != nil {
				t.Fatal(err)
			}
			arg, err := rt.ParseJSONString(`{"id":"manual","name":"Manual","members":["relay/old","relay/current"],"routing":"manual","pick":"relay/old","picked":"relay/old","memberInfo":` + tc.info + `}`)
			if err != nil {
				t.Fatal(err)
			}
			result, err := rt.Call(hook, arg)
			if err != nil {
				t.Fatal(err)
			}
			var got struct {
				Unchanged     bool `json:"unchanged"`
				SelectedCalls int  `json:"selectedCalls"`
				Buttons       []struct{ Classes, Checked, Title, Label string }
				Calls         []struct {
					Action string
					Body   struct {
						Pick    string
						Members []string
					}
				}
			}
			if err := rt.Unmarshal(result, &got); err != nil {
				t.Fatal(err)
			}
			if len(got.Buttons) != 2 {
				t.Fatalf("buttons: %+v", got.Buttons)
			}
			old, current := got.Buttons[0], got.Buttons[1]
			if old.Checked != "true" || current.Checked != "false" || !got.Unchanged || got.SelectedCalls != 0 {
				t.Errorf("saved selection changed: %+v", got)
			}
			if tc.off {
				if old.Label != tc.label || !strings.Contains(old.Classes, " off") || !strings.Contains(old.Title, tc.why) {
					t.Errorf("unavailable selected member lacks a visible explanation: %+v", old)
				}
			} else if old.Label != "" || strings.Contains(old.Classes, " off") {
				t.Errorf("available member marked unavailable: %+v", old)
			}
			if !strings.Contains(old.Title, "Every request goes to relay/old") || current.Label != "" {
				t.Errorf("selection or available label: %+v", got.Buttons)
			}
			if len(got.Calls) != 1 || got.Calls[0].Action != "save" || got.Calls[0].Body.Pick != "relay/current" || !reflect.DeepEqual(got.Calls[0].Body.Members, []string{"relay/old", "relay/current"}) {
				b, _ := json.Marshal(got.Calls)
				t.Errorf("replacement did not retain members: %s", b)
			}
		})
	}
}
