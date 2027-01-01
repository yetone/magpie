package sessions

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// Qoder's and Qoder CN's own calls reach the usage ledger (eating_dream on
// X: Qoder's sessions were on the Sessions page and nowhere in Usage). The
// files in testdata/qoder-1.1.89 are lines as qodercli 1.1.89 writes them
// (its transcript writer, Xj and vUl, read from the npm bundle; the ids are
// made up): its own model is "auto", and a reply's usage has every count 0
// with what it cost in Qoder's credits, as QODER_EXPOSE_TOKEN_USAGE unset
// leaves it. A reply whose usage named no credits is written with none at
// all, and is no call here. The fixture in testdata/qoder, with counts, is
// what a model of the user's own writes.
func TestQoderCalls(t *testing.T) {
	home := setupAgents(t)
	copyTree(t, "testdata/qoder-1.1.89/qoder", filepath.Join(home, ".qoder"))
	copyTree(t, "testdata/qoder-1.1.89/qoder-cn", filepath.Join(home, ".qoder-cn"))
	const qoderAuto, qoderCNAuto = "5f0c9a3e-2b7d-4c1a-9e8f-3a6b1d2c4e51", "7a2e4c6b-8d1f-4a3e-b5c7-9e0d2f4a6b83"
	got := map[string][]Call{}
	for _, c := range Calls(time.Time{}) {
		if c.Agent == "qoder" || c.Agent == "qoder-cn" {
			got[c.Agent+" "+c.Session] = append(got[c.Agent+" "+c.Session], c)
		}
	}
	at := func(s string) time.Time {
		v, _ := time.Parse(time.RFC3339Nano, s)
		return v
	}
	for _, w := range []struct {
		key     string
		msgs    []string
		times   []string
		credits []float64
	}{
		// newest first
		{"qoder " + qoderAuto, []string{"msg_q2", "msg_q1"}, []string{"2026-11-15T08:12:09.330Z", "2026-11-15T08:12:05.871Z"}, []float64{0.18, 0.42}},
		{"qoder-cn " + qoderCNAuto, []string{"msg_c1"}, []string{"2026-11-15T09:00:03.250Z"}, []float64{1.5}},
	} {
		cs := got[w.key]
		if len(cs) != len(w.msgs) {
			t.Fatalf("%s: want %d calls, got %d: %+v", w.key, len(w.msgs), len(cs), cs)
		}
		for i, c := range cs {
			if c.Msg != w.msgs[i] || !c.Time.Equal(at(w.times[i])) || c.Model != "auto" || c.Tokens != (Tokens{}) || c.Credits == nil || *c.Credits != w.credits[i] {
				t.Fatalf("%s call %d: %+v (credits %v)", w.key, i, c, c.Credits)
			}
		}
	}
	// a model of the user's own, its counts written: Qoder's subagent's
	// reply is a call too
	var tokens Tokens
	for _, c := range got["qoder "+qoderID] {
		tokens.add(c.Tokens)
		if c.Model != "qwen3-coder-plus" || c.Credits != nil {
			t.Fatalf("qoder %s: %+v", qoderID, c)
		}
	}
	if want := (Tokens{Input: 45, Output: 30, CacheRead: 300}); tokens != want {
		t.Fatalf("qoder %s: tokens = %+v, want %+v (%+v)", qoderID, tokens, want, got["qoder "+qoderID])
	}
}

// Qoder and Qoder CN write Claude Code's usage field names, but their
// input_tokens already includes cached input (OpenAI prompt_tokens
// semantics). Both Calls and List subtract cached reads and normalized cache
// writes, clamp at 0 when cached exceeds input_tokens, and leave Claude Code
// and Claude Desktop unchanged.
func TestQoderInclusiveInputTokens(t *testing.T) {
	at := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	asstLine := func(ts time.Time, uuid, id, model, sid, entrypoint, usage string, fast bool) string {
		head := fmt.Sprintf(`"id":%q,"type":"message","role":"assistant","model":%q`, id, model)
		if fast {
			head = fmt.Sprintf(`"model":%q,"id":%q,"type":"message","role":"assistant"`, model, id)
		}
		return fmt.Sprintf(`{"type":"assistant","uuid":%q,"timestamp":%q,"sessionId":%q,"cwd":"/work/q","entrypoint":%q,"message":{%s,"content":[{"type":"text","text":"ok"}],"usage":{%s}}}`,
			uuid, ts.Format(time.RFC3339Nano), sid, entrypoint, head, usage)
	}
	userLine := func(ts time.Time, uuid, sid, entrypoint string) string {
		return fmt.Sprintf(`{"type":"user","uuid":%q,"timestamp":%q,"sessionId":%q,"cwd":"/work/q","entrypoint":%q,"message":{"role":"user","content":"Check"}}`,
			uuid, ts.Format(time.RFC3339Nano), sid, entrypoint)
	}

	const (
		u1 = `"input_tokens":33445,"output_tokens":824,"cache_read_input_tokens":33152,"cache_creation_input_tokens":0`
		u2 = `"input_tokens":35200,"output_tokens":600,"cache_read_input_tokens":34000,"cache_creation_input_tokens":500,"cache_creation":{"ephemeral_5m_input_tokens":200,"ephemeral_1h_input_tokens":400}`
		u3 = `"input_tokens":40,"output_tokens":25,"cache_read_input_tokens":300,"cache_creation_input_tokens":0`
	)

	for _, agent := range []string{"qoder", "qoder-cn"} {
		for _, fast := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/fast=%v", agent, fast), func(t *testing.T) {
				setupCalls(t)
				sid := "22222222-aaaa-4bbb-8ccc-000000000001"
				path := filepath.Join(QoderDir(agent), "projects", "-work-q", sid+".jsonl")
				writeLines(t, path,
					userLine(at, "u1", sid, "cli"),
					asstLine(at.Add(time.Second), "a1", "m1", "glm-5", sid, "cli", u1, fast),
					asstLine(at.Add(2*time.Second), "a2", "m2", "glm-5", sid, "cli", u2, fast),
					asstLine(at.Add(3*time.Second), "a3", "m3", "glm-5", sid, "cli", u3, fast),
				)

				wantCalls := map[string]Tokens{
					"m1": {Input: 293, Output: 824, CacheRead: 33152},
					"m2": {Input: 600, Output: 600, CacheRead: 34000, CacheWrite: 600, CacheWrite1h: 400},
					"m3": {Input: 0, Output: 25, CacheRead: 300},
				}
				gotCalls := map[string]Tokens{}
				for _, c := range Calls(time.Time{}) {
					if c.Agent == agent && c.Session == sid {
						gotCalls[c.Msg] = c.Tokens
					}
				}
				if len(gotCalls) != len(wantCalls) {
					t.Fatalf("Calls: got %d calls (%+v), want %d", len(gotCalls), gotCalls, len(wantCalls))
				}
				for id, want := range wantCalls {
					if got := gotCalls[id]; got != want {
						t.Errorf("Calls[%s] = %+v, want %+v", id, got, want)
					}
				}

				wantTotal := Tokens{Input: 893, Output: 1449, CacheRead: 67452, CacheWrite: 600, CacheWrite1h: 400}
				s := find(t, List(0), agent, sid)
				if s.Tokens != wantTotal {
					t.Fatalf("List Tokens = %+v, want %+v", s.Tokens, wantTotal)
				}
			})
		}
	}

	// Claude Code and Claude Desktop keep exclusive input_tokens unchanged.
	for _, tc := range []struct {
		name, agent, entrypoint string
	}{
		{"claude", "claude", "cli"},
		{"claude-desktop", "claude-desktop", "claude-desktop"},
	} {
		for _, fast := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/fast=%v", tc.name, fast), func(t *testing.T) {
				d := setupCalls(t)
				sid := "33333333-aaaa-4bbb-8ccc-000000000001"
				path := filepath.Join(d.claude, "projects", "-work-q", sid+".jsonl")
				writeLines(t, path,
					userLine(at, "u1", sid, tc.entrypoint),
					asstLine(at.Add(time.Second), "a1", "cm1", "claude-sonnet-4-6", sid, tc.entrypoint, u1, fast),
					asstLine(at.Add(2*time.Second), "a2", "cm2", "claude-sonnet-4-6", sid, tc.entrypoint, u2, fast),
				)

				wantCalls := map[string]Tokens{
					"cm1": {Input: 33445, Output: 824, CacheRead: 33152},
					"cm2": {Input: 35200, Output: 600, CacheRead: 34000, CacheWrite: 600, CacheWrite1h: 400},
				}
				gotCalls := map[string]Tokens{}
				for _, c := range Calls(time.Time{}) {
					if c.Agent == tc.agent && c.Session == sid {
						gotCalls[c.Msg] = c.Tokens
					}
				}
				if len(gotCalls) != len(wantCalls) {
					t.Fatalf("Calls: got %d calls (%+v), want %d", len(gotCalls), gotCalls, len(wantCalls))
				}
				for id, want := range wantCalls {
					if got := gotCalls[id]; got != want {
						t.Errorf("Calls[%s] = %+v, want %+v", id, got, want)
					}
				}

				wantTotal := Tokens{Input: 68645, Output: 1424, CacheRead: 67152, CacheWrite: 600, CacheWrite1h: 400}
				s := find(t, List(0), "claude", sid)
				if s.Tokens != wantTotal {
					t.Fatalf("List Tokens = %+v, want %+v", s.Tokens, wantTotal)
				}
			})
		}
	}
}

// A count that isn't a number loses only itself, not the reply's line.
func TestQoderCreditsOfAnotherType(t *testing.T) {
	var l ccCall
	if err := ccDecode([]byte(`{"type":"assistant","timestamp":"2026-11-15T08:12:05.871Z","message":{"id":"m","model":"auto","content":[],"usage":{"input_tokens":3,"credits":"0.4"}}}`), &l); err != nil {
		t.Fatal(err)
	}
	if l.Message.Usage == nil || l.Message.Usage.Input != 3 || l.Message.Usage.Credits.Set {
		t.Fatalf("%+v", l.Message.Usage)
	}
}
