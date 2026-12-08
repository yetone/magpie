package gateway

import (
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A long request served through a group is parsed once for what its
// readers ask of it (a video in it, web search offered, its size against
// each member's window), where each of them parsed the whole conversation
// again.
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
	f := func(body []byte) {
		mu.Lock()
		seen[string(body)]++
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
}

// What parsedOf says of a body is what a parse of it says, in each
// protocol, remembered or not.
func TestParsedFactsAsParsed(t *testing.T) {
	pad := strings.Repeat("x", parsedMemoMin)
	bodies := []struct {
		proto provider.Protocol
		body  string
	}{
		{provider.Chat, `{"model":"m","messages":[{"role":"system","content":"<env>Working directory: /w/one</env>"},{"role":"user","content":[{"type":"text","text":"look"},{"type":"video_url","video_url":{"url":"https://x/v.mp4"}}]}],"pad":"` + pad + `"}`},
		{provider.Chat, `{"model":"m","messages":[{"role":"user","content":"see the video"},{"role":"assistant","content":"ok"},{"role":"user","content":"and now ` + pad + `"}],"web_search_options":{}}`},
		{provider.Anthropic, `{"model":"m","max_tokens":5,"system":"cwd: /w/two","tools":[{"type":"web_search_20250305","name":"web_search"}],"messages":[{"role":"user","content":"hello ` + pad + `"}]}`},
		{provider.Responses, `{"model":"m","tools":[{"type":"web_search"}],"input":[{"role":"user","content":[{"type":"input_text","text":"hi ` + pad + `"}]}]}`},
		{provider.Chat, `{"model":"m","messages":[` + pad + `]}`},
	}
	for i, c := range bodies {
		f := parsedOf(c.proto, []byte(c.body), true)
		if (i == 0) != f.video || (i >= 1 && i <= 3) != f.search || (i < 4) != f.ok {
			t.Fatalf("body %d: %+v", i, f)
		}
		want := parsedFacts{}
		if req, err := parse(c.proto, []byte(c.body)); err == nil {
			want = parsedFacts{ok: true, video: currentVideo(req), search: req.WebSearch, tokens: estimate(req), hooked: true, cwd: workDir(req), query: gatewayQuery(req)}
		}
		for round := range 2 {
			if got := parsedOf(c.proto, []byte(c.body), true); got != want {
				t.Fatalf("body %d, round %d: %+v, a parse says %+v", i, round, got, want)
			}
			if got, w := parsedOf(c.proto, []byte(c.body), false), want; got.ok != w.ok || got.video != w.video || got.search != w.search || got.tokens != w.tokens {
				t.Fatalf("body %d, round %d, unhooked: %+v, a parse says %+v", i, round, got, w)
			}
		}
	}
	// the same bytes read in another protocol are not taken for the first's
	b := []byte(bodies[2].body)
	if parsedOf(provider.Anthropic, b, false).search != true || parsedOf(provider.Gemini, b, false).search {
		t.Fatal("a body's facts were taken across protocols")
	}
}
