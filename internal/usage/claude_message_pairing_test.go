package usage

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// wcqqq1214 on X (#9098): Claude Code through magpie on Qoder's plugin
// (opencode-qoder-auth 0.2.90) had Split by Model show one model twice:
// MiniMax-M4, the gateway's calls by the name the reply was served under,
// and qoder/mmodel_latest, the same calls again as Claude Code's session
// files wrote them (Provider session-unknown), counted on top of the
// gateway's. Claude Code's lines on the gateway's translated path name no
// requestId, so a call was paired with the gateway's record only by its
// session, tokens, an end within 2 s and being the only such call, and
// what missed one of them was counted twice. Each record names the id of
// the reply the gateway sent (ResponseID), which is the message id
// Claude Code writes on every line of that reply: a call is paired by it.
//
// The lines are Claude Code 2.1.316's, as it wrote them through a fake
// Messages server in a sandbox (a line a block, each with the reply's
// whole usage and the time its block ended; requestedModel and the
// identity attachment with the model asked, message.model the one that
// answered), and its subagents' files under <session>/subagents.
func TestClaudeCallsPairedByMessageID(t *testing.T) {
	pageHome(t)
	now := holdClock(t, time.Date(2026, 12, 5, 12, 0, 0, 0, time.Local))
	const sid = "330315cf-f9d8-45b3-8cca-5c35b9427fcb"
	type call struct {
		file          string // "" for the session's own, else a subagent's id
		id, requested string
		served        string
		in, read, out int
		blocks        int
		gateway       time.Duration // the record's end from the call's last line; -1 for none
		note          string        // the record's Error, on a reply that went out whole
		beside        time.Duration // the last line's time from the call before's, 0 for a minute on
	}
	calls := []call{
		// paired as before: its end 300 ms before the line
		{"", "msg_0a1c9e7b5d3f41e2", "qoder/mmodel_latest", "MiniMax-M4", 1003, 20003, 53, 3, -300 * time.Millisecond, "", 0},
		// Claude Code, busy with its subagents, wrote the last line 3.4 s
		// after the gateway's write of it ended
		{"", "msg_6f2d8b4a0c9e47d1", "qoder/mmodel_latest", "MiniMax-M4", 1104, 21007, 412, 2, -3400 * time.Millisecond, "", 0},
		// the gateway noted a try before the one that answered
		{"", "msg_b3e57a9c1d0f4826", "qoder/mmodel_latest", "MiniMax-M4", 980, 22015, 77, 2, -200 * time.Millisecond, "upstream: stream ended early, tried again", 0},
		// two subagents given the same task: the same tokens, ending 400 ms
		// apart, so neither is the only call of its key
		{"a76fc11ece25eafc9", "msg_4c8e0b2f6a1d3957", "qoder/smodel", "Sonus", 2210, 0, 96, 2, -100 * time.Millisecond, "", 0},
		{"a9d3e5f7b1c2046e8", "msg_e7a1c3d5f9b20846", "qoder/smodel", "Sonus", 2210, 0, 96, 2, -100 * time.Millisecond, "", 400 * time.Millisecond},
		// a call straight to Anthropic, which the gateway never saw
		{"", "msg_01XyZ8kQm4Tn2Rb7Vw3Jc5Ld", "claude-opus-5-5", "claude-opus-5-5", 12, 30000, 40, 1, -1, "", 0},
	}
	project := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "-Users-me-proj")
	files := map[string][]string{}
	var recs []string
	var at time.Time
	for i, c := range calls {
		if c.beside != 0 {
			at = at.Add(c.beside)
		} else {
			at = now.Add(time.Duration(i-30) * time.Minute).UTC()
		}
		side, agent := "false", ""
		if c.file != "" {
			side, agent = "true", fmt.Sprintf(`"agentId":%q,`, c.file)
		}
		lines := []string{
			fmt.Sprintf(`{"parentUuid":null,"isSidechain":%s,%s"type":"user","message":{"role":"user","content":"read note.txt"},"uuid":"u%d","timestamp":%q,"userType":"external","entrypoint":"cli","cwd":"/Users/me/proj","sessionId":%q,"version":"2.1.316","gitBranch":"main"}`,
				side, agent, i, at.Add(-20*time.Second).Format(time.RFC3339Nano), sid),
			fmt.Sprintf(`{"parentUuid":"u%d","isSidechain":%s,%s"attachment":{"type":"model","identity":{"modelId":%q,"marketingName":null,"knowledgeCutoff":null},"text":"You are powered by the model %s."},"type":"attachment","uuid":"m%d","timestamp":%q,"userType":"external","entrypoint":"cli","cwd":"/Users/me/proj","sessionId":%q,"version":"2.1.316","gitBranch":"main"}`,
				i, side, agent, c.requested, c.requested, i, at.Add(-20*time.Second).Format(time.RFC3339Nano), sid),
		}
		kinds := []string{`{"type":"thinking","thinking":"hmm","signature":""}`, `{"type":"text","text":"ok"}`, `{"type":"tool_use","id":"toolu_%d","name":"Read","input":{"file_path":"/Users/me/proj/note.txt"}}`}
		for b := range c.blocks {
			// a line as each block ended, the reply's last at its end
			end := at.Add(time.Duration(b-c.blocks+1) * 3 * time.Second)
			content := kinds[b%len(kinds)]
			if strings.Contains(content, "%d") {
				content = fmt.Sprintf(content, i)
			}
			lines = append(lines, fmt.Sprintf(`{"parentUuid":"m%d","isSidechain":%s,%s"message":{"id":%q,"type":"message","role":"assistant","model":%q,"content":[%s],"stop_reason":"tool_use","stop_sequence":null,"usage":{"input_tokens":%d,"cache_creation_input_tokens":0,"cache_read_input_tokens":%d,"output_tokens":%d,"output_tokens_details":{"thinking_tokens":0},"server_tool_use":{"web_search_requests":0,"web_fetch_requests":0},"service_tier":"standard","cache_creation":{"ephemeral_1h_input_tokens":0,"ephemeral_5m_input_tokens":0},"inference_geo":"","iterations":[],"speed":"standard","fallback_credit":null},"stop_details":null},"apiBlockIndex":%d,"requestRef":"r%d","requestedModel":%q,"type":"assistant","uuid":"a%d-%d","timestamp":%q,"effort":"high","perTurnEffort":null,"session_id":%q,"userType":"external","entrypoint":"cli","cwd":"/Users/me/proj","sessionId":%q,"version":"2.1.316","gitBranch":"main"}`,
				i, side, agent, c.id, c.served, content, c.in, c.read, c.out, b, i, c.requested, i, b, end.Format(time.RFC3339Nano), sid, sid))
		}
		files[c.file] = append(files[c.file], lines...)
		if c.gateway == -1 {
			continue
		}
		model, _ := strings.CutPrefix(c.requested, "qoder/")
		end := at.Add(c.gateway)
		r := Record{Time: end.Add(-9120 * time.Millisecond), Millis: 9120, Agent: "claude", Provider: "qoder", Model: model, Requested: c.requested, Served: c.served, Status: 200, Error: c.note,
			Input: c.in, Output: c.out, CacheRead: c.read, Session: sid, NativeSession: sid, ResponseID: c.id, Endpoint: "/v1/messages"}
		j, _ := json.Marshal(r)
		recs = append(recs, string(j))
	}
	last := now.Add(-20 * time.Minute)
	for file, lines := range files {
		path := filepath.Join(project, sid+".jsonl")
		if file != "" {
			path = filepath.Join(project, sid, "subagents", "agent-"+file+".jsonl")
		}
		os.MkdirAll(filepath.Dir(path), 0o700)
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(path, last, last)
	}
	os.MkdirAll(filepath.Dir(Path()), 0o700)
	os.WriteFile(Path(), []byte(strings.Join(recs, "\n")+"\n"), 0o600)
	sessions.Reset()

	local := func(where string, rows []Row) {
		t.Helper()
		n := 0
		for _, r := range rows {
			if r.Source != "log" {
				continue
			}
			n++
			if r.Model != "claude-opus-5-5" {
				t.Errorf("%s: a call through magpie counted again from its session file: %s at %s", where, r.Model, r.Time.Format(time.TimeOnly))
			}
		}
		if n != 1 {
			t.Errorf("%s: %d session-file rows, want the one call straight to Anthropic", where, n)
		}
	}
	p := QueryPage(Today, Filter{}, 0, 100)
	if p.Total != 6 || p.Sum.Calls != 6 || p.Through.Calls != 5 || p.Direct.Calls != 1 {
		t.Errorf("Requests: %d rows, %d calls (%d through, %d direct), want the gateway's 5 and the one direct", p.Total, p.Sum.Calls, p.Through.Calls, p.Direct.Calls)
	}
	local("Requests", p.Rows)
	var models []string
	for _, s := range p.By["model"] {
		models = append(models, fmt.Sprintf("%s:%d", s.ID, s.Calls))
	}
	if strings.Contains(strings.Join(models, " "), "qoder/") {
		t.Errorf("Split by Model has a model twice, as the session file asked for it too: %v", models)
	}
	l := LedgerOf(Today, Filter{})
	if len(l.Rows) != 6 {
		t.Errorf("ledger: %d rows, want 6", len(l.Rows))
	}
	local("ledger", l.Rows)
	if d := Direct(Today); d.Totals.Calls != 1 {
		t.Errorf("Direct counts %d calls, want the one straight to Anthropic", d.Totals.Calls)
	}
}

// A message id two calls name on either side pairs none of them, and what is
// already paired stays: the calls are added to the caller's pairs.
func TestMessageIDOfTwoCallsPairsNone(t *testing.T) {
	at := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	gateway, local := &rowChunk{}, &rowChunk{}
	gateway.Source.Key, local.Source.Key = "gateway", "local"
	serve := func(id string) int {
		n := len(gateway.Rows)
		gateway.add(Row{Record: Record{Time: at, Agent: "claude", Model: "m", ResponseID: id, Status: 200}}, "", int64(n), false)
		return n
	}
	tell := func(id string) int {
		n := len(local.Rows)
		local.add(Row{Record: Record{Time: at, Agent: "claude", Model: "m"}}, id, int64(n), false)
		return n
	}
	first, firstTold := serve("msg_first"), tell("")
	serve("msg_served_twice")
	serve("msg_served_twice")
	tell("msg_served_twice")
	serve("msg_told_twice")
	tell("msg_told_twice")
	tell("msg_told_twice")
	once, onceTold := serve("msg_once"), tell("msg_once")
	serve("msg_told_by_none")
	ref := func(c *rowChunk, i int) rowRef { return rowRef{c, i} }
	pairs := map[rowRef]rowRef{ref(gateway, first): ref(local, firstTold)}
	got := withMessagePairs([]*rowChunk{gateway}, []*rowChunk{local}, refSet{}, pairs)
	want := map[rowRef]rowRef{
		ref(gateway, first): ref(local, firstTold),
		ref(gateway, once):  ref(local, onceTold),
	}
	if !maps.Equal(got, want) {
		t.Errorf("%d pairs, want %d: %v", len(got), len(want), got)
	}
	if got := withMessagePairs([]*rowChunk{gateway}, []*rowChunk{local}, refSet{}, nil); len(got) != 1 {
		t.Errorf("%d pairs of none before, want 1", len(got))
	}
}
