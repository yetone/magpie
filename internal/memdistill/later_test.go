package memdistill

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
	"github.com/yetone/magpie/internal/sessions"
)

// dshFile writes a DeepSeek Harness 0.3.0-rc.4 session of two turns, last
// used at, as it does: zstd frames, the header's and one a batch.
func dshFile(t *testing.T, home, id, first string, at time.Time) {
	t.Helper()
	dir := filepath.Join(home, "sessions", "--w-proj--", id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderCRC(true))
	if err != nil {
		t.Fatal(err)
	}
	defer enc.Close()
	ms := at.UnixMilli()
	said := func(seq int, kind, text string) string {
		return fmt.Sprintf(`{"type":"user/message","seq":%d,"time":%d,"data":{"id":"m%d","role":"user","content":[{"type":"text","text":%q}],"source":{"kind":%q}},"surfaceOp":"append"}`, seq, ms-10_000+int64(seq), seq, text, kind)
	}
	answer := func(seq int) string {
		return fmt.Sprintf(`{"type":"assistant/message","seq":%d,"time":%d,"data":{"turn":1,"step":1,"message":{"id":"m%d","role":"assistant","content":[{"type":"text","text":"Done."}],"source":{"kind":"model","provider":"deepseek","model":"deepseek-v4-pro"}},"usage":{"inputTokens":10,"outputTokens":2}},"surfaceOp":"append"}`, seq, ms-10_000+int64(seq), seq)
	}
	b := enc.EncodeAll(fmt.Appendf(nil, `{"type":"session","version":4,"id":%q,"createdAt":%d,"cwd":"/w/proj","isSeeded":false,"delegationDepth":0}`+"\n", id, ms-20_000), nil)
	for _, batch := range [][]string{
		{said(0, "agent-instructions", "be brief"), said(1, "user", first), said(2, "runtime-context", "it is Tuesday"), answer(3)},
		{said(4, "user", "never use npm here, pnpm only"), answer(5)},
	} {
		b = enc.EncodeAll([]byte(strings.Join(batch, "\n")+"\n"), b)
	}
	p := filepath.Join(dir, "session.v4.jsonl.zstd")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
}

// A DeepSeek Harness conversation, the CLI's or the Desktop app's, is read
// for memory like any other agent's (lcc580 on X, DSH Desktop 0.3.0-rc4).
// Before, dsh had no transcript, so due passed every one of its sessions
// over. Like any agent's, nothing of it is sent until learning is on.
func TestDshSessionsRead(t *testing.T) {
	sb := newSandbox(t)
	list, read = listed, transcriptOf
	sb.at = time.Now()
	home := t.TempDir()
	t.Setenv("DSH_HOME", home)
	dshFile(t, home, "session-00000000-0000-4000-8000-000000000001", "dsh: we release with make ship", sb.at.Add(-2*time.Hour))
	if res, err := ReadAll(context.Background(), "auto/m", sb.complete); err != nil || res.Read != 0 || len(sb.asked) != 0 {
		t.Fatalf("off, and read: %+v %v %q", res, err, sb.asked)
	}
	on(t, "")
	res, err := Run(context.Background(), "auto/m", sb.complete)
	if err != nil || res.Read != 1 || len(sb.asked) != 1 || sb.asked[0] != "auto/m User: dsh: we release with make ship" {
		t.Fatalf("%+v %v %q", res, err, sb.asked)
	}
}

// Someone who had learning on before magpie could read an agent's
// conversations isn't sent through all of them on the update: that agent
// starts as learning does when first switched on, with the last seven
// days, however far back was picked before, whether the hourly run or
// Read now reads. The other agents' go on as they were, and picking a
// range, or switching off and on, takes the older ones in.
func TestAgentReadableLaterStartsAWeekBack(t *testing.T) {
	month := 30 * 24 * time.Hour
	for _, days := range []int{0, 365, All} {
		for _, agent := range later {
			t.Run(fmt.Sprint(agent, days), func(t *testing.T) {
				sb := newSandbox(t)
				for i := range 40 {
					sb.session(fmt.Sprintf("old-%d", i), month+time.Duration(i)*time.Hour, "old one", "two").Agent = agent
				}
				sb.session("fresh", 3*24*time.Hour, "fresh one", "two").Agent = agent
				sb.session("codex-old", month, "codex one", "two")
				// as an older magpie left it: on for months, no From
				if _, err := change(func(s *State) {
					*s = State{On: true, Days: days, Since: since(days, sb.at.Add(-3*month)), Reads: reads}
				}); err != nil {
					t.Fatal(err)
				}
				for range 3 {
					if _, err := ReadAll(context.Background(), "auto/m", sb.complete); err != nil {
						t.Fatal(err)
					}
					if _, err := Run(context.Background(), "auto/m", sb.complete); err != nil {
						t.Fatal(err)
					}
					sb.at = sb.at.Add(time.Hour)
				}
				slices.Sort(sb.asked)
				if want := []string{"auto/m User: codex one", "auto/m User: fresh one"}; !slices.Equal(sb.asked, want) {
					t.Fatalf("sent %q, want %q", sb.asked, want)
				}
				if _, err := SetRange(All); err != nil {
					t.Fatal(err)
				}
				if res, err := ReadAll(context.Background(), "auto/m", sb.complete); err != nil || res.Read != 40 {
					t.Fatalf("All picked: %+v %v, want the 40 older", res, err)
				}
			})
		}
	}
}

// Switched on in this magpie, an agent of later is looked back on as far
// as every other.
func TestLaterAgentInANewStart(t *testing.T) {
	for _, agent := range later {
		sb := newSandbox(t)
		sb.session("a", 20*24*time.Hour, "a month's", "two").Agent = agent
		if _, err := SetRange(30); err != nil {
			t.Fatal(err)
		}
		on(t, "")
		if res, err := Run(context.Background(), "auto/m", sb.complete); err != nil || res.Read != 1 {
			t.Fatalf("%s: %+v %v", agent, res, err)
		}
	}
}

// Every agent whose conversations are read as text is one that was when
// learning got a start of its own for each new one, or is in later: one
// added to sessions.HasTranscript alone would have everybody's old
// sessions of it sent on the update.
func TestEveryReadableAgentHasAStart(t *testing.T) {
	first := strings.Fields("claude qoder qoder-cn codex pi raft cindy stepcode omp cursor opencode zcode kimi agy antigravity " +
		"openmausbot catpaw dim liveagent kirocrew workbuddy workbuddy-ai codebuddy hermes devin grok minimax-code")
	src, err := os.ReadFile(filepath.Join("..", "sessions", "transcript.go"))
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ := strings.Cut(string(src), "func HasTranscript(")
	body, _, _ = strings.Cut(body, "\n}\n")
	n := 0
	for i, a := range strings.Split(body, `"`) {
		if i%2 == 0 {
			continue
		}
		n++
		if !slices.Contains(first, a) && !slices.Contains(later, a) {
			t.Errorf("%s is read as text and has no start of its own: add it to later", a)
		}
	}
	if n < len(first) {
		t.Fatalf("only %d agents found in HasTranscript", n)
	}
	for _, a := range later {
		if !sessions.HasTranscript(a) {
			t.Errorf("%s is in later and is never read", a)
		}
	}
}
