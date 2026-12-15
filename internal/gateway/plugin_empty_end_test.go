package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A plugin's model whose turn only reasoned and then stopped (#7446:
// catpaw 0.2.2's longcat-2.5, paom-x and takomitkm, through WorkBuddy
// on Chat and zcode on Messages) is an empty reply on the plugin's path
// too: the group's member on another provider answers, in the same
// stream, and the plugin's provider rests for nothing. With its usage
// counted, translated for a Messages agent, the plugin is asked once
// more in place first (7a2d0b6879's chatThoughtEmpty, emptyRetries);
// with none counted, the hold tells the empty end itself (eventEmptyEnd).
func TestPluginReasonedThenStoppedGoesToTheNextMember(t *testing.T) {
	var plugin, other atomic.Int32
	var served atomic.Value
	pid := besideFake(t, "fakeco", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		plugin.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, served.Load().(string))
	}))
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		other.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, chatFromB)
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "other", Name: "Other", Models: []string{"m"}, Chat: up.URL + "/v1", Key: "k"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{Name: "Mixed", Members: []string{pid + "/fake-1", "other/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	for _, x := range []struct {
		path, body, reply string
		asked             int32
	}{
		{"/v1/chat/completions", `{"model":"group/mixed","stream":true,"messages":[{"role":"user","content":"hi"}]}`, longcatThought, 1},
		{"/v1/messages", `{"model":"group/mixed","max_tokens":100,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, longcatThought, 2},
		{"/v1/chat/completions", `{"model":"group/mixed","stream":true,"messages":[{"role":"user","content":"hi"}]}`, longcatThoughtUncounted, 1},
		{"/v1/messages", `{"model":"group/mixed","max_tokens":100,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, longcatThoughtUncounted, 1},
	} {
		served.Store(x.reply)
		plugin.Store(0)
		other.Store(0)
		status, got := sendTo(s, x.path, x.body)
		if status != http.StatusOK || !strings.Contains(got, "from b") || strings.Contains(got, "an empty reply") {
			t.Fatalf("%s: status %d: %s", x.path, status, got)
		}
		if plugin.Load() != x.asked || other.Load() != 1 {
			t.Fatalf("%s: the plugin was asked %d times, the other provider %d; want %d and 1", x.path, plugin.Load(), other.Load(), x.asked)
		}
		route := lastRoute(s)
		if len(route.Tries) != 2 || route.Tries[0].Fail != failOther || route.Tries[0].Rest != nil ||
			!strings.Contains(route.Tries[0].Error, emptyReply) || route.Tries[1].Status != http.StatusOK {
			t.Fatalf("%s: tries: %+v", x.path, route.Tries)
		}
	}
}
