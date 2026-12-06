package library

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tidwall/jsonc"
)

func TestProjectCursorHookIsScoped(t *testing.T) {
	h, a, b := pluginProjects(t)
	global := filepath.Join(h, ".cursor/hooks.json")
	globalOwn := "{\n  \"version\": 1,\n  \"hooks\": {\"stop\": [{\"command\": \"echo global\"}]}\n}\n"
	write(t, global, globalOwn)
	project := filepath.Join(a, ".cursor/hooks.json")
	write(t, project, `{
  // the project's own hook
  "version": 1,
  "hooks": {"stop": [{"command": "echo mine"}]}
}
`)
	for _, hook := range []Hook{
		{Name: "bark", Event: "turn-end", Command: "echo project", Timeout: 12, Agents: []string{}},
		{Name: "fmt", Event: "after-tool", Matcher: "edit", Command: "echo formatted", Agents: []string{}},
		{Name: "native", Event: "cursor:afterFileEdit", Command: "echo edited", Agents: []string{}},
	} {
		ok(t)(SaveHook("", hook))
	}
	ok(t)(ProjectHooks(a, []string{"bark", "fmt", "native"}, []string{"cursor"}))
	if got := hooksOf(t, project, "stop"); !slices.Equal(got, []string{`{"command":"echo mine"}`, `{"command":"echo project","timeout":12}`}) {
		t.Errorf("project stop: %v", got)
	}
	if got := hooksOf(t, project, "postToolUse"); !slices.Equal(got, []string{`{"command":"echo formatted","matcher":"Write"}`}) {
		t.Errorf("project postToolUse: %v", got)
	}
	if got := hooksOf(t, project, "afterFileEdit"); !slices.Equal(got, []string{`{"command":"echo edited"}`}) {
		t.Errorf("project afterFileEdit: %v", got)
	}
	if got := read(t, global); got != globalOwn {
		t.Errorf("project assignment changed global hooks:\n%s", got)
	}
	gone(t, filepath.Join(b, ".cursor/hooks.json"))
	found := false
	for _, a := range View0(t).Agents {
		if a.ID == "cursor" {
			found = true
			if a.ProjectHooks != ".cursor/hooks.json" {
				t.Errorf("Cursor's project hooks are not offered: %+v", a)
			}
		}
	}
	if !found {
		t.Fatal("Cursor is missing from the Library view")
	}
	ok(t)(ProjectHooks(a, []string{"bark", "fmt", "native"}, []string{"cursor"}))
	if got := hooksOf(t, project, "stop"); len(got) != 2 {
		t.Errorf("repeated assignment duplicated the hook: %v", got)
	}
	ok(t)(ProjectHooks(a, []string{"bark", "fmt", "native"}, nil))
	if got := hooksOf(t, project, "stop"); !slices.Equal(got, []string{`{"command":"echo mine"}`}) {
		t.Errorf("withdrawal did not leave the user's hook alone: %v", got)
	}
	if got := read(t, project); strings.Contains(got, "echo formatted") || strings.Contains(got, "echo edited") || !strings.Contains(got, "// the project's own hook") {
		t.Errorf("withdrawal changed unrelated content or left hooks:\n%s", got)
	}
	if got := read(t, global); got != globalOwn {
		t.Errorf("withdrawal changed global hooks:\n%s", got)
	}
	ok(t)(HookAgents("bark", []string{"cursor"}))
	globalWithHook := read(t, global)
	ok(t)(ProjectHooks(a, []string{"bark"}, []string{"cursor"}))
	ok(t)(ProjectHooks(a, []string{"bark"}, nil))
	if got := read(t, global); got != globalWithHook || !strings.Contains(got, "echo project") {
		t.Errorf("project withdrawal removed the globally assigned hook:\n%s", got)
	}
}

func TestProjectCursorHookKeepsUsersChanges(t *testing.T) {
	for _, own := range []bool{true, false} {
		name := "edited"
		if own {
			name = "already there"
		}
		t.Run(name, func(t *testing.T) {
			_, a, _ := pluginProjects(t)
			project := filepath.Join(a, ".cursor/hooks.json")
			if own {
				write(t, project, `{"version":1,"hooks":{"stop":[{"command":"echo project"}]}}`)
			}
			ok(t)(SaveHook("", Hook{Name: "bark", Event: "turn-end", Command: "echo project", Agents: []string{}}))
			ok(t)(ProjectHooks(a, []string{"bark"}, []string{"cursor"}))
			if got := hooksOf(t, project, "stop"); len(got) != 1 {
				t.Fatalf("the user's hook was duplicated: %v", got)
			}
			want := `{"command":"echo project"}`
			if !own {
				write(t, project, strings.Replace(read(t, project), "echo project", "echo my edit", 1))
				want = `{"command":"echo my edit"}`
			}
			ok(t)(ProjectHooks(a, []string{"bark"}, nil))
			if got := hooksOf(t, project, "stop"); !slices.Equal(got, []string{want}) {
				t.Errorf("the user's entry did not survive withdrawal: %v", got)
			}
		})
	}
}

func TestProjectCursorPluginHookLifecycle(t *testing.T) {
	h, a, b := pluginProjects(t)
	project := filepath.Join(a, ".cursor/hooks.json")
	ok(t)(ProjectPlugin(a, "acme-kit", []string{"cursor"}))
	var doc struct {
		Version int                          `json:"version"`
		Hooks   map[string][]json.RawMessage `json:"hooks"`
	}
	if raw := read(t, project); json.Unmarshal([]byte(raw), &doc) != nil || doc.Version != 1 {
		t.Fatalf("generated Cursor hooks file is invalid:\n%s", raw)
	}
	if got := hooksOf(t, project, "stop"); !slices.Equal(got, []string{`{"command":"echo done"}`}) {
		t.Errorf("plugin stop: %v", got)
	}
	if got := hooksOf(t, project, "postToolUse"); len(got) != 1 || !strings.Contains(got[0], `"matcher":"Shell"`) || !strings.Contains(got[0], "lint.sh") {
		t.Errorf("plugin postToolUse: %v", got)
	}
	if len(doc.Hooks) != 2 {
		t.Errorf("Cursor got an unsupported plugin event: %+v", doc.Hooks)
	}
	gone(t, filepath.Join(h, ".cursor/hooks.json"))
	gone(t, filepath.Join(b, ".cursor/hooks.json"))
	ok(t)(ProjectPlugin(a, "acme-kit", nil))
	if got := hooksOf(t, project, "stop"); len(got) != 0 {
		t.Errorf("plugin stop stayed after withdrawal: %v", got)
	}
	if got := hooksOf(t, project, "postToolUse"); len(got) != 0 {
		t.Errorf("plugin postToolUse stayed after withdrawal: %v", got)
	}
	if p := loadT(t).project(a); p == nil || len(p.HookRecs) != 0 {
		t.Errorf("project hook ownership records stayed: %+v", p)
	}
	gone(t, project)
}

func TestProjectCursorHookKeepsUsersMetadata(t *testing.T) {
	for _, c := range []struct{ name, metadata string }{
		{"version", `"version":2`},
		{"extra field", `"version":1,"note":"my setting"`},
		{"comment only", `"version":1 /* my note */`},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, a, _ := pluginProjects(t)
			project := filepath.Join(a, ".cursor/hooks.json")
			ok(t)(SaveHook("", Hook{Name: "bark", Event: "turn-end", Command: "echo project", Agents: []string{}}))
			ok(t)(ProjectHooks(a, []string{"bark"}, []string{"cursor"}))
			write(t, project, "{"+c.metadata+`,"hooks":{"stop":[{"command":"echo project"}]}}`)
			ok(t)(ProjectHooks(a, []string{"bark"}, nil))
			got := read(t, project)
			if canonical(jsonc.ToJSON([]byte(got))) != canonical(jsonc.ToJSON([]byte("{"+c.metadata+"}"))) {
				t.Errorf("the user's metadata did not survive withdrawal: %s", got)
			}
			if strings.Contains(c.metadata, "/* my note */") && !strings.Contains(got, "/* my note */") {
				t.Errorf("the user's comment did not survive withdrawal: %s", got)
			}
		})
	}
}

func TestProjectCursorHookUnreadableFileStays(t *testing.T) {
	_, a, _ := pluginProjects(t)
	project := filepath.Join(a, ".cursor/hooks.json")
	bad := `{"version":1,"hooks":{"stop":[ oops`
	write(t, project, bad)
	ok(t)(SaveHook("", Hook{Name: "bark", Event: "turn-end", Command: "echo project", Agents: []string{}}))
	res, err := ProjectHooks(a, []string{"bark"}, []string{"cursor"})
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, project); got != bad {
		t.Errorf("the unreadable project hooks file changed:\n%s", got)
	}
	if !slices.ContainsFunc(res.Problems, func(p Problem) bool { return p.Agent == a && p.What == "project:hook:bark" }) {
		t.Errorf("the unreadable project hooks file was not reported: %+v", res.Problems)
	}
	if p := loadT(t).project(a); p == nil || len(p.HookRecs) != 0 {
		t.Errorf("the unreadable file was recorded as written: %+v", p)
	}
}
