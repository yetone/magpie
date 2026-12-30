package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/update"
)

// `magpie update` from the app on a Mac whose macOS newer versions don't run
// on: it has the latest for that macOS, and which version needs what.
func TestUpdateSaysTheMacIsTooOld(t *testing.T) {
	groupsHome(t)
	was, wasLatest := version, updateLatest
	t.Cleanup(func() { version, updateLatest = was, wasLatest })
	version = "0.1.8049"
	updateLatest = func(context.Context) (*update.Release, error) {
		return &update.Release{Version: "0.1.8049", Held: &update.Held{Version: "0.1.8200", Needs: "13", Have: "12.7.6"}}, nil
	}
	out, err := stdoutOf(t, func() error { return updateCmd([]string{"update"}) })
	if err != nil || !strings.Contains(out, "0.1.8049") || !strings.Contains(out, "is the latest for macOS 12.7.6 (0.1.8200 needs macOS 13 or newer)") {
		t.Fatalf("%v %q", err, out)
	}
	updateLatest = func(context.Context) (*update.Release, error) { return &update.Release{Version: "0.1.8049"}, nil }
	out, err = stdoutOf(t, func() error { return updateCmd([]string{"update"}) })
	if err != nil || strings.Contains(out, "macOS") {
		t.Fatalf("nothing passed over: %v %q", err, out)
	}
}
