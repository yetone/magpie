package plugin

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"
)

// Update all says how far it has gone, in plugins, while it runs: the
// page fills its banner's bottom edge with it (chen on Discord, nine
// plugins and only "Updating…" to go on). Each plugin is begun with the
// ones before it counted done, and none runs once Update has returned.
func TestUpdateSaysHowFarItHasGone(t *testing.T) {
	offSandbox(t)
	writeList(t, `{"plugins":[{"spec":"opencode-a-auth"},{"spec":"opencode-b-auth"},{"spec":"opencode-c-auth"}]}`)
	var seen []string
	old := newestOf
	t.Cleanup(func() { newestOf = old })
	newestOf = func(_ context.Context, name string) string {
		done, total := UpdateProgress()
		seen = append(seen, fmt.Sprintf("%s %d/%d", name, done, total))
		return "" // npm not answering: each is installed again as its spec says
	}
	if done, total := UpdateProgress(); done != 0 || total != 0 {
		t.Fatalf("before Update: %d of %d, want 0 of 0", done, total)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	_ = Update(ctx) // what the fake bun installs is not what this is about
	want := []string{"opencode-a-auth 0/3", "opencode-b-auth 1/3", "opencode-c-auth 2/3"}
	if !reflect.DeepEqual(seen, want) {
		t.Fatalf("progress as each plugin began = %q, want %q", seen, want)
	}
	if done, total := UpdateProgress(); done != 0 || total != 0 {
		t.Fatalf("after Update: %d of %d, want 0 of 0", done, total)
	}
}
