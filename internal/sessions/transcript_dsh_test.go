package sessions

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

// dshTalk are a DeepSeek Harness 0.3.0-rc.4 session's events (format v4),
// the shapes its session-format packages write, with made-up words: the
// instructions and runtime context it sends before a prompt, the prompt,
// a reply that thinks and calls a tool, the call run and its answer, the
// answer cut down later, and a compaction's summary.
var dshTalk = []string{
	`{"type":"session","version":4,"id":"` + dshP + `","createdAt":1790503200000,"cwd":"` + dshCwd + `","isSeeded":false,"delegationDepth":0}`,
	`{"type":"turn/start","seq":0,"time":1790503201000,"data":{"turn":1}}`,
	`{"type":"user/message","seq":1,"time":1790503201001,"data":{"id":"m-1","role":"user","content":[{"type":"text","text":"Instructions from AGENTS.md: be brief"}],"source":{"kind":"agent-instructions","form":"instructions"}},"surfaceOp":"append"}`,
	`{"type":"user/message","seq":2,"time":1790503201002,"data":{"id":"m-2","role":"user","content":[{"type":"text","text":"<b>make ship</b> is how we release"},{"type":"image","attachment":{"id":"a1","mimeType":"image/png"}}],"source":{"kind":"user"}},"surfaceOp":"append"}`,
	`{"type":"user/message","seq":3,"time":1790503201003,"data":{"id":"m-3","role":"user","content":[{"type":"text","text":"Today is a Tuesday"}],"source":{"kind":"runtime-context","form":"snapshot"}},"surfaceOp":"append"}`,
	`{"type":"assistant/message","seq":4,"time":1790503203000,"data":{"turn":1,"step":1,"message":{"id":"m-4","role":"assistant","content":[{"type":"reasoning","text":"look at the Makefile"},{"type":"text","text":"Reading it."},{"type":"tool-call","id":"call-1","name":"read","arguments":"{\"path\":\"Makefile\"}"}],"source":{"kind":"model","provider":"deepseek","model":"deepseek-v4-pro","replayState":{"response":{"responseModel":"deepseek-v4-pro-1201"}}}},"usage":{"inputTokens":100,"outputTokens":20}},"surfaceOp":"append"}`,
	`{"type":"tool/call","seq":5,"time":1790503203100,"data":{"turn":1,"step":1,"callId":"call-1","name":"read","arguments":"{\"path\":\"Makefile\"}"}}`,
	`{"type":"tool/result","seq":6,"time":1790503203200,"data":{"turn":1,"step":1,"message":{"id":"m-5","role":"tool","source":{"kind":"tool","callId":"call-1"},"toolCallId":"call-1","content":[{"type":"text","text":"ship: build upload"}]}},"surfaceOp":"append"}`,
	`{"type":"tool/call","seq":7,"time":1790503203300,"data":{"turn":1,"step":2,"callId":"call-2","name":"bash","arguments":"{\"command\":\"make ship\"}"}}`,
	`{"type":"tool/result","seq":8,"time":1790503204000,"data":{"turn":1,"step":2,"message":{"id":"m-5","role":"tool","source":{"kind":"tool","callId":"call-1"},"toolCallId":"call-1","content":[{"type":"text","text":"[output removed]"}]}},"surfaceOp":{"op":"replace","startSeq":6,"endSeq":6}}`,
	`{"type":"user/message","seq":9,"time":1790503205000,"data":{"id":"m-6","role":"user","content":[{"type":"text","text":"Summary: releases go out with make ship"}],"source":{"kind":"compact-checkpoint","form":"recall"}},"surfaceOp":{"op":"replace","startSeq":1,"endSeq":6}}`,
	`{"type":"user/message","seq":10,"time":1790503206000,"data":{"id":"m-7","role":"user","content":[{"type":"text","text":"never use npm here"}],"source":{"kind":"user"}},"surfaceOp":"append"}`,
	`{"type":"assistant/message","seq":11,"time":1790503207000,"data":{"turn":2,"step":1,"message":{"id":"m-8","role":"assistant","content":[{"type":"text","text":"Noted."}],"source":{"kind":"model","provider":"deepseek","model":"deepseek-v4-pro","replayState":"opaque"}}},"surfaceOp":"append"}`,
}

const dshTalkSaid = `user/context: Instructions from AGENTS.md: be brief
user/text: <b>make ship</b> is how we release
user/image: [image]
user/context: Today is a Tuesday
assistant/thinking: look at the Makefile (deepseek-v4-pro-1201)
assistant/text: Reading it. (deepseek-v4-pro-1201)
assistant/tool_use read: { "path": "Makefile" } (deepseek-v4-pro-1201)
tool/tool_result read: ship: build upload
assistant/tool_use bash: { "command": "make ship" }
user/context: Summary: releases go out with make ship
user/text: never use npm here
assistant/text: Noted. (deepseek-v4-pro)
`

// spokenAs is a conversation a line a part.
func spokenAs(ps []Part) string {
	var b strings.Builder
	for _, p := range ps {
		b.WriteString(p.Role + "/" + p.Kind)
		if p.Name != "" {
			b.WriteString(" " + p.Name)
		}
		b.WriteString(": " + strings.Join(strings.Fields(p.Text), " "))
		if p.Model != "" {
			b.WriteString(" (" + p.Model + ")")
		}
		if p.By != "" {
			b.WriteString(" by " + p.By)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// dshBatches packs a session as dsh does: the header in a frame of its
// own, then a frame for every n events.
func dshBatches(t *testing.T, n int, lines ...string) (file []byte, ends []int) {
	t.Helper()
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderCRC(true))
	if err != nil {
		t.Fatal(err)
	}
	defer enc.Close()
	file = enc.EncodeAll([]byte(lines[0]+"\n"), nil)
	ends = append(ends, len(file))
	for rest := lines[1:]; len(rest) > 0; {
		k := min(n, len(rest))
		file = enc.EncodeAll([]byte(strings.Join(rest[:k], "\n")+"\n"), file)
		ends, rest = append(ends, len(file)), rest[k:]
	}
	return file, ends
}

func dshRead(t *testing.T, name string, b []byte) ([]Part, error) {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	var out []Part
	err := dshTranscript(p, nil, func(_ bool, p Part) bool { out = append(out, p); return true })
	return out, err
}

// A DeepSeek Harness session is read as a conversation, the CLI's and the
// Desktop app's, packed (session.v4.jsonl.zstd, 0.3.0-rc.4) or not
// (lcc580 on X). What dsh puts in itself is context, never the user's
// words; a call is shown once; what a later event replaces isn't said
// again.
func TestDshTranscript(t *testing.T) {
	home := dshManageSetup(t)
	packedFile, _ := dshBatches(t, 3, dshTalk...)
	dir := filepath.Join(home, "sessions", dshProjD, dshP)
	os.WriteFile(filepath.Join(dir, "session.v4.jsonl.zstd"), packedFile, 0o600)
	ageDsh(home)
	Reset()
	found := false
	for _, s := range List(100) {
		if s.Agent != "dsh" || s.ID != dshP {
			continue
		}
		found = true
		if !s.Transcript {
			t.Fatal("a dsh session is not marked readable")
		}
		tr, err := TranscriptOf(s)
		if err != nil {
			t.Fatal(err)
		}
		if got := spokenAs(tr.Parts); got != dshTalkSaid {
			t.Fatalf("read as\n%s\nwant\n%s", got, dshTalkSaid)
		}
		hit, ok, err := SearchSession(t.Context(), s, NeedleOf("never use npm"))
		if err != nil || !ok || hit.Kind != "text" || !strings.EqualFold(hit.Match, "never use npm") {
			t.Fatalf("searched: %+v %v %v", hit, ok, err)
		}
	}
	if !found {
		t.Fatal("the dsh session isn't listed")
	}
	plain, err := dshRead(t, "session.v4.jsonl", []byte(strings.Join(dshTalk, "\n")+"\n"))
	if got := spokenAs(plain); err != nil || got != dshTalkSaid {
		t.Fatalf("not packed: %v\n%s", err, got)
	}
}

// Up to format v3 a tool's answer is a user's message whose block is a
// tool-result, naming the call itself.
func TestDshTranscriptOldToolResult(t *testing.T) {
	b, _ := dshBatches(t, 2,
		strings.Replace(dshTalk[0], `"version":4`, `"version":3`, 1),
		dshTalk[5],
		`{"type":"tool/result","seq":6,"time":1790503203200,"data":{"turn":1,"step":1,"message":{"id":"m-5","role":"user","source":{"kind":"tool","callId":"call-1"},"content":[{"type":"tool-result","toolCallId":"call-1","content":[{"type":"text","text":"ship: build upload"},{"type":"image","attachment":{}}],"isError":false}]}},"surfaceOp":"append"}`)
	ps, err := dshRead(t, "session.v3.jsonl.zstd", b)
	if err != nil || len(ps) != 4 || ps[3].Role != "tool" || ps[3].Name != "read" || ps[3].Text != "ship: build upload\n[image]" {
		t.Fatalf("%v %+v", err, ps)
	}
}

// What another agent, a chat channel or a reader of a shared session
// wrote is not the user's: memory reads such a part as someone else's
// (#9006), so none of it becomes a rule of the user's.
func TestDshTranscriptOthersWords(t *testing.T) {
	msg := func(source string) string {
		return `{"type":"user/message","seq":1,"time":1790503201001,"data":{"id":"m","role":"user","content":[{"type":"text","text":"w"}],"source":` + source + `},"surfaceOp":"append"}`
	}
	b, _ := dshBatches(t, 9, dshTalk[0],
		msg(`{"kind":"agent-message","form":"relay","senderSessionId":"s"}`),
		msg(`{"kind":"team-message","form":"relay"}`),
		msg(`{"kind":"im","form":"relay"}`),
		msg(`{"kind":"user","principal":{"kind":"share-viewer","shareId":"x","actor":{"subjectId":"y"}}}`),
		msg(`{"kind":"schedule","form":"notice"}`),
		msg(`{"kind":"a-kind-added-later"}`),
		msg(`{"kind":"user"}`))
	ps, err := dshRead(t, "session.v4.jsonl.zstd", b)
	want := "user/text: w by agent-message\nuser/text: w by team-message\nuser/text: w by im\nuser/text: w by share-viewer\nuser/context: w\nuser/context: w\nuser/text: w\n"
	if got := spokenAs(ps); err != nil || got != want {
		t.Fatalf("%v\n%s\nwant\n%s", err, got, want)
	}
}

// dsh adds a frame a batch, so a session being written can end anywhere
// inside its last frame: what the frames before it say is read, at every
// length it is cut to.
func TestDshTranscriptHalfWrittenFrame(t *testing.T) {
	b, ends := dshBatches(t, 6, dshTalk...)
	whole := ends[len(ends)-2]
	before, err := dshRead(t, "session.v4.jsonl.zstd", b[:whole])
	if err != nil || len(before) < 5 {
		t.Fatalf("%v, %d parts", err, len(before))
	}
	for n := whole; n < len(b); n++ {
		got, err := dshRead(t, "session.v4.jsonl.zstd", b[:n])
		if err != nil || len(got) < len(before) || spokenAs(got[:len(before)]) != spokenAs(before) {
			t.Fatalf("cut at %d of %d: %v, %d parts, want the %d before it", n, len(b), err, len(got), len(before))
		}
	}
	if _, err := dshRead(t, "session.v4.jsonl.zstd", []byte("not zstd at all")); err == nil {
		t.Fatal("a file that isn't zstd read as an empty conversation")
	}
	if err := dshTranscript(filepath.Join(t.TempDir(), "session.v4.jsonl.zstd"), nil, func(bool, Part) bool { return true }); !os.IsNotExist(err) {
		t.Fatalf("a file that is gone: %v", err)
	}
}

// A few packed bytes can stand for a line of any length: one over maxLine
// is passed over, and what is round it is read.
func TestDshTranscriptHugeLine(t *testing.T) {
	big := strings.Replace(dshTalk[3], "make ship", strings.Repeat("x", maxLine+1), 1)
	b, _ := dshBatches(t, 1, dshTalk[0], big, dshTalk[11])
	if len(b) > 1<<20 {
		t.Fatalf("the packed file is %s bytes, not a small one", strconv.Itoa(len(b)))
	}
	ps, err := dshRead(t, "session.v4.jsonl.zstd", b)
	if got := spokenAs(ps); err != nil || got != "user/text: never use npm here\n" {
		t.Fatalf("%v %d parts: %.200s", err, len(ps), got)
	}
}
