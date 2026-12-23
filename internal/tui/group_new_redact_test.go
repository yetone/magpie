package tui

import (
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// A group made in the TUI (n, a name, its first model) starts Always
// masked with settings.RedactNewGroups on (bxgz233 on X), and a model
// added to one there is changes nothing of its masking.
func TestNewGroupStartsMasked(t *testing.T) {
	home(t)
	if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "ka", Models: []string{"m", "n"}, Chat: "http://127.0.0.1:1/v1"}); err != nil {
		t.Fatal(err)
	}
	pick := func(p pickMsg, id string) {
		t.Helper()
		m := model{page: pageGroups}
		m.openMemberPicker(p)
		if f, ok := m.pk.onPick(id)().(flashMsg); !ok || !f.ok {
			t.Fatalf("picking %s: %+v", id, f)
		}
	}
	redact := func(id string) string {
		t.Helper()
		g, _, ok := provider.FindGroup(provider.GroupPrefix + id)
		if !ok {
			t.Fatalf("no group %s", id)
		}
		return g.Redact
	}
	pick(pickMsg{newGroup: "Before"}, "a/m")
	st := settings.Load()
	st.RedactNewGroups = true
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	pick(pickMsg{newGroup: "Fresh"}, "a/m")
	pick(pickMsg{group: "before"}, "a/n")
	if got := redact("fresh"); got != provider.RedactOn {
		t.Errorf("a new group's masking = %q, want %q", got, provider.RedactOn)
	}
	if got := redact("before"); got != "" {
		t.Errorf("a model added to a group there was changed its masking to %q", got)
	}
}
