package cli

import (
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

// magpie plugin update says how many plugins it left alone because they
// are turned off (swang20201 on X), and nothing more when every one is on.
// sayUpdated is what the command prints before the list: the command
// itself then starts the plugin host, which would download Bun.
func TestPluginUpdateSaysWhatIsOff(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	on, off := plugin.Entry{Spec: "opencode-a-auth"}, plugin.Entry{Spec: "opencode-b-auth", Off: true}
	for _, tc := range []struct {
		name string
		es   []plugin.Entry
		want string
	}{
		{"all on", []plugin.Entry{on, on}, "✓ plugins updated\n"},
		{"one off", []plugin.Entry{on, off}, "✓ plugins updated\n  1 is off and stays at its version\n"},
		{"two off", []plugin.Entry{off, on, off}, "✓ plugins updated\n  2 are off and stay at their versions\n"},
		{"every one off", []plugin.Entry{off, off}, "nothing to update: every plugin is off\n"},
		{"none", nil, "✓ plugins updated\n"},
	} {
		out, err := stdoutOf(t, func() error { sayUpdated(tc.es); return nil })
		if err != nil {
			t.Fatal(err)
		}
		if out != tc.want {
			t.Errorf("%s: said %q, want %q", tc.name, out, tc.want)
		}
	}
}
