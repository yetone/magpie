package beat

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// The loops that run in a magpie nobody is using wait for the beat. One
// with a ticker of its own wakes the computer at moments no other loop
// shares, on battery too, all day.
func TestRestingLoopsKeepTheBeat(t *testing.T) {
	for _, c := range []struct{ file, loop string }{
		{"agent/claudedesktop_sessions_run.go", "KeepDesktopSessions"},
		{"agent/claudescience.go", "KeepClaudeScience"},
		{"agent/codex_daemon.go", "KeepCodexDaemonCurrent"},
		{"agent/cursorlocal.go", "KeepCursorLocalEnv"},
		{"agent/dsh.go", "keepDshWired"},
		{"agent/openmausbot.go", "keepOMBListed"},
		{"agent/telemetry_all.go", "KeepTelemetryAllOff"},
		{"artifact/endpoints_schedule.go", "KeepEndpointSchedules"},
		{"artifact/lanserve.go", "KeepLAN"},
		{"awake/awake.go", "Keep"},
		{"gateway/codex_desktop.go", "KeepCodexDeskFresh"},
		{"gateway/follow_listen.go", "followSavedAddr"},
		{"gateway/hub_mcp.go", "keepHubPruned"},
		{"gui/backend.go", "watchGateway"},
		{"gui/settings_follow.go", "keepSettingsFollowed"},
		{"gui/update_beside.go", "followReplaced"},
		{"middleware/points.go", "Serve"},
		{"otlp/otel_sessions.go", "watchSessions"},
		{"plugin/store.go", "KeepNoticing"},
		{"pluginrt/config.go", "KeepFresh"},
		{"provider/autolist.go", "KeepListsFresh"},
		{"provider/codex_app_server.go", "KeepCodexAppOnItsProvider"},
		{"provider/follow.go", "FollowEdits"},
		{"provider/login_off_until.go", "KeepTimedOffWoken"},
	} {
		f, err := parser.ParseFile(token.NewFileSet(), "../"+c.file, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		found, keeps := false, false
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Name.Name != c.loop || fn.Body == nil {
				continue
			}
			found = true
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				switch pkg, _ := sel.X.(*ast.Ident); {
				case pkg == nil:
				case pkg.Name == "beat" && sel.Sel.Name == "Next":
					keeps = true
				case pkg.Name == "time" && (sel.Sel.Name == "NewTicker" || sel.Sel.Name == "Tick"):
					t.Errorf("%s: %s has a ticker of its own (time.%s); wait for beat.Next", c.file, c.loop, sel.Sel.Name)
				}
				return true
			})
		}
		if !found {
			t.Errorf("%s has no %s any more; name the loop that took its place", c.file, c.loop)
		} else if !keeps {
			t.Errorf("%s: %s doesn't wait for beat.Next", c.file, c.loop)
		}
	}
}
