package settingsapi

import (
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Settings › Models › Routing's Fallback models (GoldenLoaf12h on X): a
// model or routing group magpie routes to is saved, in order; one it
// doesn't is refused and nothing is written; a save of another row keeps
// the list, and an empty list clears it.
func TestFallbackCheckedAndKept(t *testing.T) {
	home(t)
	videoModel(t)
	if err := provider.SaveGroup(provider.Group{ID: "backup", Name: "Backup", Members: []string{"studio/chat-1"}}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`["studio/nope"]`, `["nowhere/m"]`, `["group/none"]`, `["chat-1"]`} {
		if _, _, err := Apply([]byte(`{"fallback":`+bad+`}`), false); err == nil {
			t.Errorf("%s was taken as a fallback", bad)
		}
		if got := settings.Load().Fallback; len(got) != 0 {
			t.Fatalf("%s: saved %v after a refusal", bad, got)
		}
	}
	if _, _, err := Apply([]byte(`{"fallback":["group/backup"," studio/chat-1 ","group/backup"]}`), false); err != nil {
		t.Fatal(err)
	}
	want := []string{"group/backup", "studio/chat-1"}
	if got := settings.Load().Fallback; !slices.Equal(got, want) {
		t.Fatalf("saved %v, want %v", got, want)
	}
	if _, _, err := Apply([]byte(`{"theme":"dark"}`), false); err != nil {
		t.Fatal(err)
	}
	if got := settings.Load().Fallback; !slices.Equal(got, want) {
		t.Fatalf("after another row's save: %v", got)
	}
	if _, _, err := Apply([]byte(`{"fallback":[]}`), false); err != nil {
		t.Fatal(err)
	}
	if got := settings.Load().Fallback; len(got) != 0 {
		t.Fatalf("after clearing: %v", got)
	}
}
