package usage

import (
	"bytes"
	"encoding/csv"
	"os"
	"slices"
	"testing"
	"time"
)

// MiPoNianYou on X: Codex's Persistent read "disabled" in magpie's
// requests, the word the Responses API has for it, as though reasoning were
// off. A level is named by the API it was said to: "disabled" on Responses
// is Persistent, as asked and as sent, and any other API's "disabled" stays.
func TestLevelsAreNamedByTheirAPI(t *testing.T) {
	for _, c := range []struct {
		name, agent, path string
		asked, sent       string // as the log has them
		wantAsked, want   string
	}{
		{"codex on a ChatGPT account", "codex", "/backend-api/codex/responses", "disabled", "disabled", "persistent", "persistent"},
		{"codex on a relay", "codex", "/v1/responses", "disabled", "persistent", "persistent", "persistent"},
		{"another agent, by name", "dsh", "/v1/responses", "persistent", "disabled", "persistent", "persistent"},
		{"chat sent on responses", "opencode", "/v1/chat/completions → /v1/responses", "persistent", "disabled", "persistent", "persistent"},
		{"a member without it", "codex", "/v1/responses → /v1/chat/completions", "disabled", "max", "persistent", "max"},
		{"read from codex's own files", "codex", "", "", "disabled", "", "persistent"},
		// a client's own word for no thinking
		{"chat's own", "opencode", "/v1/chat/completions", "disabled", "disabled", "disabled", "disabled"},
		{"chat's own, sent on responses", "opencode", "/v1/chat/completions → /v1/responses", "disabled", "", "disabled", ""},
		{"anthropic's", "claude", "/v1/messages", "disabled", "disabled", "disabled", "disabled"},
		{"another agent's files", "claude", "", "", "disabled", "", "disabled"},
		{"none is none", "codex", "/v1/responses", "none", "none", "none", "none"},
		{"any other level", "codex", "/v1/responses", "ultra", "max", "ultra", "max"},
	} {
		r := Record{Agent: c.agent, Endpoint: c.path, Effort: c.sent}
		if got := AskedLevel(r, c.asked); got != c.wantAsked {
			t.Errorf("%s: asked %q reads %q, want %q", c.name, c.asked, got, c.wantAsked)
		}
		if got := SentLevel(r); got != c.want {
			t.Errorf("%s: sent %q reads %q, want %q", c.name, c.sent, got, c.want)
		}
	}
}

// The file of requests names the level too, for a row of any age, and
// neither the log nor what the ledger keeps of it is written.
func TestCSVNamesPersistent(t *testing.T) {
	pageHome(t)
	settleLogClock(t)
	now := Clock()
	Append(Record{Time: now.Add(-2 * time.Minute), Agent: "opencode", Provider: "p", Model: "m", Effort: "disabled", Endpoint: "/v1/chat/completions", Status: 200})
	Append(Record{Time: now.Add(-time.Minute), Agent: "codex", Provider: "p", Model: "m", Effort: "disabled", Endpoint: "/v1/responses", Status: 200})
	log, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := WriteCSV(&b, NameLevels(LedgerOfAt(All, Filter{}, now).Rows)); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&b).ReadAll()
	if err != nil || len(rows) != 3 {
		t.Fatalf("%d lines: %v", len(rows), err)
	}
	agent, effort := slices.Index(rows[0], "agent"), slices.Index(rows[0], "effort")
	if agent < 0 || effort < 0 {
		t.Fatalf("header %q", rows[0])
	}
	want := map[string]string{"codex": "persistent", "opencode": "disabled"}
	for _, r := range rows[1:] {
		if r[effort] != want[r[agent]] {
			t.Errorf("%s's effort is %q, want %q", r[agent], r[effort], want[r[agent]])
		}
	}
	for _, r := range LedgerOfAt(All, Filter{}, now).Rows {
		if r.Effort != "disabled" {
			t.Errorf("the ledger's own %s row became %q", r.Agent, r.Effort)
		}
	}
	if after, err := os.ReadFile(Path()); err != nil || !bytes.Equal(log, after) {
		t.Errorf("the log was written (%v):\n%s", err, after)
	}
}

// A session's model list names Codex's Persistent, one entry where the log
// has the level under both words; another agent's "disabled" stays.
func TestViasNamePersistent(t *testing.T) {
	pageHome(t)
	settleLogClock(t)
	now := Clock()
	add := func(ago time.Duration, agent, effort string, in int) {
		Append(Record{Time: now.Add(-ago), Agent: agent, Session: "s", Provider: "p", Model: "m", Effort: effort, Input: in, Status: 200})
	}
	add(6*time.Minute, "codex", "high", 1)
	add(5*time.Minute, "codex", "high", 1)
	add(4*time.Minute, "codex", "disabled", 10)
	add(3*time.Minute, "codex", "persistent", 20)
	add(2*time.Minute, "codex", "disabled", 30)
	add(time.Minute, "opencode", "disabled", 5)
	for name, since := range map[string]time.Time{"ever": {}, "a while": now.Add(-330 * time.Second)} {
		got := Vias(since).Of("codex|s")
		if len(got) != 2 || got[0].Effort != "persistent" || got[0].Calls != 3 || got[0].Tokens != 60 || got[1].Effort != "high" {
			t.Errorf("since %s: %+v, want persistent's 3 calls of 60 tokens, then high", name, got)
		} else if last := now.Add(-2 * time.Minute); got[0].Last.Sub(last).Abs() > time.Second {
			t.Errorf("since %s: last at %v, want %v", name, got[0].Last, last)
		}
		if got := Vias(since).Of("opencode|s"); len(got) != 1 || got[0].Effort != "disabled" {
			t.Errorf("since %s: opencode's %+v, want its own word", name, got)
		}
	}
}
