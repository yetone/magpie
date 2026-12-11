package sessions

import (
	"path/filepath"
	"testing"
	"time"
)

// #1605 (LukeZ1988): MiniMax Code's calls reach the usage ledger. The
// sessions are @minimax-ai/code 0.6.8's own, written in a sandbox against a
// fake Anthropic upstream: one session with a single call through magpie's
// entry, one with two through magpie's entry and then one on a relay of the
// user's own (custom_provider:relay, model m2). The calls through magpie are
// the gateway's to count; the relay's is MiniMax Code's own, read here.
func TestMiniMaxCodeCalls(t *testing.T) {
	for _, viaEnv := range []bool{false, true} {
		name := "~/.minimax"
		if viaEnv {
			name = "MINIMAX_DATA_DIR"
		}
		t.Run(name, func(t *testing.T) {
			claude, _ := setup(t)
			dir := filepath.Join(filepath.Dir(claude), "home", ".minimax")
			if viaEnv {
				dir = filepath.Join(filepath.Dir(claude), "elsewhere")
				t.Setenv("MINIMAX_DATA_DIR", dir)
			}
			copyTree(t, "testdata/minimax", dir)
			var got []Call
			for _, c := range Calls(time.Time{}) {
				if c.Agent == "minimax-code" {
					got = append(got, c)
				}
			}
			if len(got) != 1 {
				t.Fatalf("want MiniMax Code's one call on its own relay, got %d: %+v", len(got), got)
			}
			c := got[0]
			if c.Model != "m2" || c.Upstream != "custom_provider:relay" {
				t.Errorf("model %q upstream %q", c.Model, c.Upstream)
			}
			if c.Session != "mvs_82c610ef258f4350b76250bda12cacb5" {
				t.Errorf("session %q", c.Session)
			}
			if want := (Tokens{Input: 123, Output: 7, CacheRead: 50, CacheWrite: 20}); c.Tokens != want {
				t.Errorf("tokens %+v, want %+v", c.Tokens, want)
			}
			if !c.Time.Equal(time.UnixMilli(1791717506102)) {
				t.Errorf("time %v", c.Time)
			}
			if c.Msg == "" {
				t.Error("no message id to count the reply once by")
			}
		})
	}
}

// A compaction (0.8.8) saves the history it replaces in snapshots/ and
// starts messages.jsonl again at the summary: the relay session in
// testdata/minimax-compacted made one call before its compaction, kept
// only in the snapshot, and one after. Both are counted, once each; the
// session through magpie's entry is the gateway's to count.
func TestMiniMaxCodeCallsInSnapshots(t *testing.T) {
	claude, _ := setup(t)
	copyTree(t, "testdata/minimax-compacted", filepath.Join(filepath.Dir(claude), "home", ".minimax"))
	var got []Call
	for _, c := range Calls(time.Time{}) {
		if c.Agent == "minimax-code" {
			got = append(got, c)
		}
	}
	if len(got) != 2 {
		t.Fatalf("want the relay session's 2 calls, got %d: %+v", len(got), got)
	}
	for _, c := range got {
		if c.Session != "mvs_779ef98f59d14f6b845e467a32f98cd9" || c.Upstream != "custom_provider:relay" || c.Model != "r1" {
			t.Errorf("call %+v", c)
		}
	}
	if got[0].Time.Equal(got[1].Time) {
		t.Errorf("one call counted twice: %+v", got)
	}
}
