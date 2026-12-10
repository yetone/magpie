package gateway

import (
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// forgetParsed empties parsedMemo, for a read that finds nothing kept.
func forgetParsed(t testing.TB) {
	parsedMemo.Lock()
	parsedMemo.ring, parsedMemo.next = [16]parsedEntry{}, 0
	parsedMemo.Unlock()
	t.Cleanup(func() {
		parsedMemo.Lock()
		parsedMemo.ring, parsedMemo.next = [16]parsedEntry{}, 0
		parsedMemo.Unlock()
	})
}

// A long request served through a group is parsed whole once for what
// its readers ask of it (a video in it, web search offered, its size
// against each member's window), where each of them parsed the whole
// conversation again; a reader that needs no size reads it for facts
// only, once at most.
func TestRequestParsedOnceForItsReaders(t *testing.T) {
	fresh(t)
	small := &scripted{replies: []reply{{200, "", chatOK}}}
	big := &scripted{replies: []reply{{200, "", chatOK}}}
	roomyMember(t, "small", 32000, small)
	roomyMember(t, "big", 1000000, big)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"small/m", "big/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	var mu sync.Mutex
	seen := map[string]int{}
	facts := map[string]int{}
	f := func(body []byte, sized bool) {
		mu.Lock()
		if sized {
			seen[string(body)]++
		} else {
			facts[string(body)]++
		}
		mu.Unlock()
	}
	parsedRead.Store(&f)
	t.Cleanup(func() { parsedRead.Store(nil) })
	body := longChatConversation(120)
	for i := range 2 {
		if code, out := postAs(t, s, "", body); code != 200 {
			t.Fatalf("%d %s", code, out)
		}
		// the small member was left out: the size was read
		if small.n != 0 || big.n != i+1 {
			t.Fatalf("small %d, big %d", small.n, big.n)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) == 0 {
		t.Fatal("no body parsed for its readers")
	}
	for b, n := range seen {
		if n != 1 {
			t.Fatalf("a body of %d bytes parsed %d times over two requests", len(b), n)
		}
	}
	for b, n := range facts {
		if n > 1 {
			t.Fatalf("a body of %d bytes parsed for facts %d times over two requests", len(b), n)
		}
	}
}

// What parsedOf says of a body is what a parse of it says, in each
// protocol, remembered or not, and whichever reader asked first: the
// video, search and hooks readers read a parse for facts, which leaves
// the assistant's words and the tools' outputs out.
func TestParsedFactsAsParsed(t *testing.T) {
	pad := strings.Repeat("x", parsedMemoMin)
	said := `line one\nline \"two\" caf\u00e9 \u6f22\u5b57 ` + pad
	bodies := []struct {
		proto provider.Protocol
		body  string
		video bool
	}{
		{provider.Chat, `{"model":"m","messages":[{"role":"system","content":"<env>Working directory: /w/one</env>"},{"role":"user","content":[{"type":"text","text":"look"},{"type":"video_url","video_url":{"url":"https://x/v.mp4"}}]}],"pad":"` + pad + `"}`, true},
		{provider.Chat, `{"model":"m","messages":[{"role":"user","content":"see the video"},{"role":"assistant","content":"ok"},{"role":"user","content":"and now ` + pad + `"}],"web_search_options":{}}`, false},
		{provider.Anthropic, `{"model":"m","max_tokens":5,"system":"cwd: /w/two","tools":[{"type":"web_search_20250305","name":"web_search"}],"messages":[{"role":"user","content":"hello ` + pad + `"}]}`, false},
		{provider.Responses, `{"model":"m","tools":[{"type":"web_search"}],"input":[{"role":"user","content":[{"type":"input_text","text":"hi ` + pad + `"}]}]}`, false},
		{provider.Chat, `{"model":"m","messages":[` + pad + `]}`, false},
		// a video in each shape a reader takes one in
		{provider.Chat, `{"model":"m","messages":[{"role":"user","content":[{"type":"file","file":{"file_data":"data:video/webm;base64,AAAA","filename":"a.webm"}},{"type":"text","text":"` + said + `"}]}]}`, true},
		{provider.Anthropic, `{"model":"m","max_tokens":5,"messages":[{"role":"user","content":[{"type":"video","source":{"type":"base64","media_type":"video/mp4","data":"AAAA"}},{"type":"text","text":"` + said + `"}]}]}`, true},
		{provider.Anthropic, `{"model":"m","max_tokens":5,"messages":[{"role":"user","content":[{"type":"video","source":{"type":"url","url":"https://x/clip.mov"}},{"type":"text","text":"` + said + `"}]}]}`, true},
		{provider.Responses, `{"model":"m","input":[{"role":"user","content":[{"type":"input_file","filename":"clip.mp4","file_data":"data:video/mp4;base64,AAAA"},{"type":"input_text","text":"` + said + `"}]}]}`, true},
		{provider.Responses, `{"model":"m","input":[{"role":"user","content":[{"type":"input_file","file_url":"https://x/a.MP4?x=1"},{"type":"input_text","text":"` + said + `"}]}]}`, true},
		{provider.Gemini, `{"contents":[{"role":"user","parts":[{"inlineData":{"mimeType":"video/mp4","data":"AAAA"}},{"text":"` + said + `"}]}]}`, true},
		// a video in an earlier turn is not the one asked about now
		{provider.Chat, `{"model":"m","messages":[{"role":"user","content":[{"type":"video_url","video_url":{"url":"https://x/v.mp4"}}]},{"role":"assistant","content":"seen"},{"role":"user","content":"` + said + `"}]}`, false},
		{provider.Anthropic, `{"model":"m","max_tokens":5,"messages":[{"role":"user","content":[{"type":"video","source":{"type":"base64","media_type":"video/mp4","data":"AAAA"}}]},{"role":"assistant","content":"seen"},{"role":"user","content":"` + said + `"}]}`, false},
		// tools' calls and outputs, and a folder named in a turn
		{provider.Chat, `{"model":"m","messages":[{"role":"user","content":"<environment_context><cwd>/w/three</cwd></environment_context>"},{"role":"assistant","content":null,"tool_calls":[{"id":"c1","type":"function","function":{"name":"read","arguments":"{\"p\":1}"}}]},{"role":"tool","tool_call_id":"c1","content":"` + said + `"},{"role":"user","content":"` + said + `"}]}`, false},
		{provider.Anthropic, `{"model":"m","max_tokens":5,"system":[{"type":"text","text":"Primary working directory: /w/four"}],"messages":[{"role":"user","content":"` + said + `"},{"role":"assistant","content":[{"type":"text","text":"ok"},{"type":"tool_use","id":"t1","name":"read","input":{"p":1}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"` + said + `"}]}]}`, false},
		{provider.Responses, `{"model":"m","instructions":"cwd: /w/five","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context><cwd>/w/five</cwd></environment_context>"}]},{"type":"message","role":"user","content":[{"type":"input_text","text":"` + said + `"}]},{"type":"function_call","call_id":"c1","name":"read","arguments":"{}"},{"type":"function_call_output","call_id":"c1","output":"` + said + `"}],"tools":[{"type":"web_search_preview"}]}`, false},
	}
	for _, proto := range []provider.Protocol{provider.Chat, provider.Anthropic, provider.Responses} {
		bodies = append(bodies, struct {
			proto provider.Protocol
			body  string
			video bool
		}{proto, string(largeConversation(proto, "m", 4000)), false}, struct {
			proto provider.Protocol
			body  string
			video bool
		}{proto, string(imageConversation(proto, "m", 3)), false})
	}
	bodies = append(bodies, struct {
		proto provider.Protocol
		body  string
		video bool
	}{provider.Chat, longChatConversation(40), false})
	for i, c := range bodies {
		body := []byte(c.body)
		want := parsedFacts{}
		if req, err := parse(c.proto, body); err == nil {
			want = parsedFacts{ok: true, video: currentVideo(req), search: req.WebSearch, tokens: estimate(req), sized: true, hooked: true, cwd: workDir(req), query: gatewayQuery(req)}
		}
		if want.video != c.video || (i >= 1 && i <= 3 || i == 15) != want.search || (i != 4) != want.ok {
			t.Fatalf("body %d: a parse says %+v", i, want)
		}
		// each reader first, nothing kept
		for _, ask := range [][2]bool{{false, false}, {true, false}, {false, true}, {true, true}} {
			forgetParsed(t)
			got := parsedOf(c.proto, body, ask[0], ask[1])
			if got.ok != want.ok || got.video != want.video || got.search != want.search {
				t.Fatalf("body %d, asked %v: %+v, a parse says %+v", i, ask, got, want)
			}
			if ask[0] && (got.cwd != want.cwd || got.query != want.query) {
				t.Fatalf("body %d, asked %v: cwd %q query %.40q, a parse says %q %.40q", i, ask, got.cwd, got.query, want.cwd, want.query)
			}
			if ask[1] && got.tokens != want.tokens {
				t.Fatalf("body %d, asked %v: %d tokens, a parse says %d", i, ask, got.tokens, want.tokens)
			}
			// then all of it, as kept and as read again
			for round := range 2 {
				if got := parsedOf(c.proto, body, true, true); got != want {
					t.Fatalf("body %d, asked %v then all, round %d: %+v, a parse says %+v", i, ask, round, got, want)
				}
			}
			if got := parsedOf(c.proto, body, false, false); got.ok != want.ok || got.video != want.video || got.search != want.search {
				t.Fatalf("body %d, asked %v, then facts: %+v, a parse says %+v", i, ask, got, want)
			}
		}
	}
	// the same bytes read in another protocol are not taken for the first's
	b := []byte(bodies[2].body)
	if parsedOf(provider.Anthropic, b, false, false).search != true || parsedOf(provider.Gemini, b, false, false).search {
		t.Fatal("a body's facts were taken across protocols")
	}
}

// The video, search and hooks readers read a long conversation's facts
// without copying it: a parse of it whole decoded every message and tool
// output into strings of their own.
func TestFactsReadersCopyNoConversation(t *testing.T) {
	for _, proto := range []provider.Protocol{provider.Chat, provider.Anthropic, provider.Responses} {
		body := largeConversation(proto, "m", 40000)
		var facts, all uint64
		for _, sized := range []bool{false, true} {
			got := allocBytes(func() { readParsed(proto, body, true, sized) })
			if sized {
				all = got
			} else {
				facts = got
			}
		}
		if facts > all/2 {
			t.Fatalf("%s: a %d-byte body's facts allocated %d bytes (whole: %d)", proto, len(body), facts, all)
		}
	}
}

// allocBytes is what f allocates, in bytes, the least of three runs.
func allocBytes(f func()) uint64 {
	var least uint64
	for i := range 3 {
		var a, b runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&a)
		f()
		runtime.ReadMemStats(&b)
		if n := b.TotalAlloc - a.TotalAlloc; i == 0 || n < least {
			least = n
		}
	}
	return least
}

func BenchmarkParsedFacts(b *testing.B) {
	for _, proto := range []provider.Protocol{provider.Chat, provider.Anthropic, provider.Responses} {
		body := largeConversation(proto, "m", 40000)
		for _, c := range []struct {
			name  string
			sized bool
		}{{"facts", false}, {"whole", true}} {
			b.Run(string(proto)+"/"+c.name, func(b *testing.B) {
				b.ReportAllocs()
				b.SetBytes(int64(len(body)))
				for b.Loop() {
					readParsed(proto, body, true, c.sized)
				}
			})
		}
	}
}
