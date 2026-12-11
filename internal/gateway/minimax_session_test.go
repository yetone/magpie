package gateway

import (
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// zyh6036 on X: MiniMax Code Desktop, connected to magpie, showed no
// sessions. MiniMax Code names its session in X-Mavis-Session-Id, the id
// its own history folder is named by (sessions.minimaxFilesIn), so its
// calls are one session the Sessions page can match to that folder. The
// headers are those @minimax-ai/code 0.8.8 sent through magpie's entry,
// recorded by a fake upstream in a sandbox.
func TestMiniMaxCodeNamesItsSession(t *testing.T) {
	f := &fake{t: t, reply: anthropicReply()}
	setup(t, provider.Anthropic, f)
	const id = "mvs_3868aaa2dadc41d9b20b948cdc22fae4"
	code, body := postWith(t, "/v1/messages", `{"model":"m1","max_tokens":16,"messages":[{"role":"user","content":"Say hello in one word."}]}`, map[string]string{
		"User-Agent":              "minimax-code",
		"X-Mavis-Session-Id":      id,
		"X-Mavis-Agent-Id":        "main",
		"X-Mavis-Timezone-Offset": "-28800",
		"Anthropic-Version":       "2023-06-01",
	})
	if code != 200 {
		t.Fatalf("status %d: %s", code, body)
	}
	if rec := lastUsage(t); rec.Agent != "minimax-code" || rec.Session != id || rec.NativeSession != id {
		t.Fatalf("recorded as agent %q session %q native %q", rec.Agent, rec.Session, rec.NativeSession)
	}
}
