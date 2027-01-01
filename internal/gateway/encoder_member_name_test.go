package gateway

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// passedWriter keeps what an encoder writes on its way to the memberWriter.
type passedWriter struct {
	http.ResponseWriter
	got bytes.Buffer
}

func (p *passedWriter) Write(b []byte) (int, error) {
	p.got.Write(b)
	return p.ResponseWriter.Write(b)
}

func (p *passedWriter) Flush() { p.ResponseWriter.(http.Flusher).Flush() }

// memberNameCases are the names a memberWriter puts in a reply's events:
// the member's id, a group asked for, a name to escape, and none (the try
// went out under the name asked for, no try is known yet, or a reply it
// passes as it is: an encoded one).
var memberNameCases = []struct {
	name         string
	naming       replyNaming
	asked        string
	member, wire string
	renames      bool
	encoded      bool
}{
	{"member", nameMember, "fast", "z/glm-5", "glm-5", true, false},
	{"asked group", nameAsked, "fast", "z/glm-5", "glm-5", true, false},
	{"asked escaped", nameAsked, "a\"b\\c\u2028é", "z/glm-5", "glm-5", true, false},
	{"same as wire", nameAsked, "glm-5", "z/glm-5", "glm-5", false, false},
	{"no try yet", nameMember, "fast", "", "", false, false},
	{"encoded", nameMember, "fast", "z/glm-5", "glm-5", false, true},
}

// encodeThroughMember writes a translated reply in proto through a
// memberWriter, the encoder naming its model as the writer would when own:
// the client's bytes, and the bytes that reached the memberWriter.
func encodeThroughMember(proto provider.Protocol, c int, own bool) (client, passed string) {
	nc := memberNameCases[c]
	rec := httptest.NewRecorder()
	mw := &memberWriter{w: rec, naming: nc.naming, asked: nc.asked, paths: memberPathsOf(proto)}
	if nc.member != "" {
		mw.setMember(nc.member, nc.wire)
	}
	if nc.encoded {
		rec.Header().Set("Content-Encoding", "br")
	}
	pw := &passedWriter{ResponseWriter: mw}
	sw := newSSEWriter(pw)
	if own {
		sw.member = mw
	}
	enc := encoder(proto, sw, &Request{Model: "glm-5"})
	enc.event(Event{Kind: KStart, MsgID: "m1", Model: "glm-5"})
	enc.event(Event{Kind: KThink, Text: "Let me see."})
	for _, s := range []string{"Hello", ", 世界", " \"quoted\"\n", ""} {
		enc.event(Event{Kind: KText, Text: s})
	}
	enc.event(Event{Kind: KToolStart, ID: "call_1", Name: "read"})
	enc.event(Event{Kind: KToolArgs, Text: `{"path":`})
	enc.event(Event{Kind: KToolArgs, Text: `"a.go"}`})
	enc.event(Event{Kind: KStop, Stop: "tool"})
	enc.event(Event{Kind: KUsage, Usage: Usage{Input: 12, Output: 34}})
	enc.finish()
	mw.finish()
	return rec.Body.String(), pw.got.String()
}

var replyIDs = regexp.MustCompile(`"(id|responseId|created)":("[^"]*"|[0-9]+)`)

// TestEncoderNamesAsMemberWriter: a Chat or Gemini encoder writing above a
// memberWriter names its model as the writer would, so the client gets the
// same bytes and the writer passes every event on as it came, copying
// none. Each event of these two protocols names the model, and the writer
// renamed each one in a copy of it.
func TestEncoderNamesAsMemberWriter(t *testing.T) {
	for _, proto := range []provider.Protocol{provider.Chat, provider.Gemini} {
		for c, nc := range memberNameCases {
			was, wasPassed := encodeThroughMember(proto, c, false)
			now, nowPassed := encodeThroughMember(proto, c, true)
			if got, want := replyIDs.ReplaceAllString(now, "ID"), replyIDs.ReplaceAllString(was, "ID"); got != want {
				t.Errorf("%s %s: the client got\n%s\nwas\n%s", proto, nc.name, got, want)
			}
			if nowPassed != now {
				a, b := strings.Split(nowPassed, "\n"), strings.Split(now, "\n")
				for i := range min(len(a), len(b)) {
					if a[i] != b[i] {
						t.Errorf("%s %s: the memberWriter changed what the encoder wrote:\n%s\nto\n%s", proto, nc.name, a[i], b[i])
						break
					}
				}
			}
			if renamed := wasPassed != was; renamed != nc.renames {
				t.Fatalf("%s %s: renamed %v, want %v: the case tests nothing", proto, nc.name, renamed, nc.renames)
			}
			if nc.renames && (strings.Contains(now, `"model":"glm-5"`) || strings.Contains(now, `"modelVersion":"glm-5"`)) {
				t.Errorf("%s %s: the vendor's name is still in\n%s", proto, nc.name, now)
			}
		}
	}
}

// TestEncoderNamedDeltaCopiesNothing: a text delta of a Chat reply that
// names a member allocates nothing when the encoder names it, its line
// written in the encoder's own array; the memberWriter's copy to rename
// it is gone, and is the one allocation left when it renames.
func TestEncoderNamedDeltaCopiesNothing(t *testing.T) {
	for _, own := range []bool{false, true} {
		rec := httptest.NewRecorder()
		mw := &memberWriter{w: rec, naming: nameMember, asked: "fast", paths: memberPathsOf(provider.Chat)}
		mw.setMember("z/glm-5", "glm-5")
		sw := newSSEWriter(mw)
		if own {
			sw.member = mw
		}
		enc := &chatEncoder{w: sw, model: "glm-5"}
		enc.event(Event{Kind: KStart, MsgID: "m1", Model: "glm-5"})
		enc.event(Event{Kind: KText, Text: "warm"})
		ev := Event{Kind: KText, Text: "a piece of the reply"}
		n := testenv.AllocsPerRun(200, func() {
			rec.Body.Reset()
			enc.event(ev)
		})
		if !strings.Contains(rec.Body.String(), `"model":"z/glm-5"`) {
			t.Fatalf("own %v: not named: %s", own, rec.Body.String())
		}
		if want := map[bool]float64{false: 1, true: 0}[own]; n != want && !raceOn {
			t.Errorf("own %v: %.0f allocations a delta, want %.0f", own, n, want)
		}
	}
}
