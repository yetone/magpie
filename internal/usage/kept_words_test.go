package usage

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
)

// A plugin's own call that failed says why in the vendor's words, which can
// quote what the conversation said: its row asks what the gateway's do
// (#12086), and is still a failure.
func TestPluginCallsWordsAsk(t *testing.T) {
	was := provider.KeptWords.Load()
	t.Cleanup(func() { provider.KeptWords.Store(was) })
	provider.KeptWords.Store(nil)
	call := plugin.OwnCall{Kind: KindKeepalive, Model: "m", Status: 400, Error: "'zebra-quartz' is not allowed"}
	if r := pluginCall("devin", "", call); r.Error != call.Error {
		t.Errorf("nobody asked to leave it out, and the row says %q", r.Error)
	}
	left := func(string) string { return "left out" }
	provider.KeptWords.Store(&left)
	if r := pluginCall("devin", "", call); strings.Contains(r.Error, "zebra") || !r.Failed() {
		t.Errorf("the row says %q, failed %v", r.Error, r.Failed())
	}
}
