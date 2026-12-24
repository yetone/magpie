package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// Two magpies: this one's Remote magpie provider "office" is the other,
// which serves the Cursor plugin through a routing group (Anotiaww on X:
// every turn 0% cached here, the whole input at the full price). What the
// plugin says of its own counts has to reach the first magpie's ledger as
// it reaches the second's: a turn books the same tokens on both, however
// the first asks.

// cursorTurn is a turn the plugin answers: its usage of each step, what the
// turn really cost, and how many of its calls count no cache.
type cursorTurn struct {
	name    string
	steps   []string
	want    booked
	unknown int
}

type booked struct{ in, read, write, out int }

// cursorTurns are two tool steps and the answer, as the Cursor plugin says
// them with its "Estimate tool steps" off (the default) and on, on its
// native path (the last step bills both before it) and its stateless one
// (each bills the one before); and Trae's reply, whose vendor counts no
// cache.
func cursorTurns() []cursorTurn {
	const (
		zero  = `"prompt_tokens":0,"completion_tokens":0,"total_tokens":0,"prompt_tokens_details":{"cached_tokens":0,"cache_write_tokens":0}`
		real3 = `"prompt_tokens":1400,"completion_tokens":70,"total_tokens":1470,"prompt_tokens_details":{"cached_tokens":1200,"cache_write_tokens":0}`
		def1  = `"magpie_deferred":{"prompt_tokens":1000,"completion_tokens":50,"cached_tokens":800,"cache_write_tokens":0}`
		def2  = `"magpie_deferred":{"prompt_tokens":1200,"completion_tokens":60,"cached_tokens":1000,"cache_write_tokens":0}`
		def12 = `"magpie_deferred":{"prompt_tokens":2200,"completion_tokens":110,"cached_tokens":1800,"cache_write_tokens":0}`
		pend  = `"magpie_native":{"accounting":"pending"}`
	)
	est := func(n string) string {
		return `"prompt_tokens":` + n + `,"completion_tokens":0,"total_tokens":` + n + `,"prompt_tokens_details":{"cached_tokens":0,"cache_write_tokens":0},"magpie_estimated":{"prompt_tokens":` + n + `,"completion_tokens":0}`
	}
	whole := booked{in: 600, read: 3000, out: 180}
	return []cursorTurn{
		{"native, estimates off", []string{zero + "," + pend, zero + "," + pend, real3 + "," + def12}, whole, 0},
		{"native, estimates on", []string{est("1100") + "," + pend, est("1300") + "," + pend, real3 + "," + def12}, whole, 0},
		{"stateless, estimates off", []string{zero, zero + "," + def1, real3 + "," + def2}, whole, 0},
		{"stateless, estimates on", []string{est("1100"), est("1300") + "," + def1, real3 + "," + def2}, whole, 0},
		{"no cache counted", []string{`"prompt_tokens":1717,"completion_tokens":2,"total_tokens":1719,"magpie_cache_unknown":true`}, booked{in: 1717, out: 2}, 1},
	}
}

// magpies is a chain of them: h answers for each, "office" the first's Remote
// magpie provider and "far" one that reaches the plugin through office.
type magpies struct {
	h    http.Handler
	pid  string // the plugin's provider
	step atomic.Value
	hop  atomic.Pointer[string] // the last reply one magpie gave the other
	// cut has the reply between them end before its usage
	cut atomic.Bool
	// head is what ask's client says of itself
	head map[string]string
	seen int // ledger rows read
}

type cursorStep struct {
	usage string
	last  bool
}

func chainMagpies(t *testing.T) *magpies {
	t.Helper()
	m := &magpies{}
	m.pid = besideFakePlugin(t, "cursor", true, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var q struct{ Stream bool }
		_ = json.Unmarshal(b, &q)
		s := m.step.Load().(cursorStep)
		call := `{"index":0,"id":"call_1","type":"function","function":{"name":"read","arguments":"{}"}}`
		said, end := `"content":null,"tool_calls":[`+call+`]`, "tool_calls"
		if s.last {
			said, end = `"content":"ok"`, "stop"
		}
		if !q.Stream {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"c","object":"chat.completion","model":"fake-1","choices":[{"index":0,"message":{"role":"assistant",`+said+`},"finish_reason":"`+end+`"}],"usage":{`+s.usage+`}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"id":"c","object":"chat.completion.chunk","model":"fake-1","choices":[{"index":0,"delta":{"role":"assistant",`+said+`}}]}`,
			`data: {"id":"c","object":"chat.completion.chunk","model":"fake-1","choices":[{"index":0,"delta":{},"finish_reason":"`+end+`"}],"usage":{`+s.usage+`}}`,
			`data: [DONE]`))
	}))
	if err := provider.SaveGroup(provider.Group{ID: "pool", Name: "Pool", Members: []string{m.pid + "/fake-1"}}); err != nil {
		t.Fatal(err)
	}
	m.h = New().Handler()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// one process plays every magpie: the one a request came from first is
		// named as another, or the third would take it as come back
		if r.Header.Get(provider.SelvesHeader) == catalog.Self() {
			r.Header.Set(provider.SelvesHeader, "far-magpie")
		}
		rec := httptest.NewRecorder()
		m.h.ServeHTTP(rec, r)
		body := rec.Body.String()
		m.hop.Store(&body)
		if i := strings.Index(body, "event: message_delta"); m.cut.Load() && i >= 0 {
			body = body[:i]
		}
		for k, v := range rec.Header() {
			w.Header()[k] = v
		}
		w.Header().Del("Content-Length")
		w.WriteHeader(rec.Code)
		io.WriteString(w, body)
	}))
	t.Cleanup(other.Close)
	for id, model := range map[string]string{"office": "group/pool", "far": "office/group/pool"} {
		if err := provider.Save(provider.Provider{ID: id, Name: id, Preset: provider.RemoteMagpiePreset, Key: "rk", Models: []string{model},
			Chat: other.URL + "/v1", Responses: other.URL + "/v1", Anthropic: other.URL}); err != nil {
			t.Fatal(err)
		}
	}
	return m
}

// marksPrompt is a prompt whose estimate is far from anything the plugin counts.
var marksPrompt = strings.Repeat("read the readme and say what it is ", 60)

// marksAsks are one request in each API a magpie asks another in: its
// path, and its body to be given the model and whether to stream.
var marksAsks = []struct{ name, path, body string }{
	{"chat", "/v1/chat/completions", `{"model":"%s","stream":%t,"tools":[{"type":"function","function":{"name":"read","parameters":{"type":"object"}}}],"messages":[{"role":"user","content":"` + marksPrompt + `"}]}`},
	{"responses", "/v1/responses", `{"model":"%s","stream":%t,"tools":[{"type":"function","name":"read","parameters":{"type":"object"}}],"input":"` + marksPrompt + `"}`},
	{"messages", "/v1/messages", `{"model":"%s","max_tokens":100,"stream":%t,"tools":[{"name":"read","input_schema":{"type":"object"}}],"messages":[{"role":"user","content":"` + marksPrompt + `"}]}`},
}

// ask posts body and gives the reply and the rows it added to the ledger,
// which must come to want.
func (m *magpies) ask(t *testing.T, path, body string, want int) (string, []usage.Record) {
	t.Helper()
	rec := httptest.NewRecorder()
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	for k, v := range m.head {
		r.Header.Set(k, v)
	}
	m.h.ServeHTTP(rec, r)
	if rec.Code != 200 {
		t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
	}
	var rows []usage.Record
	for until := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if rows = usage.Load(time.Time{}); len(rows) >= m.seen+want || time.Now().After(until) {
			break
		}
	}
	if len(rows) != m.seen+want {
		t.Fatalf("%s: %d rows in the ledger, want %d more than %d", path, len(rows), want, m.seen)
	}
	rows, m.seen = rows[m.seen:], len(rows)
	return rec.Body.String(), rows
}

func TestRemoteMagpieBooksWhatTheOtherBooks(t *testing.T) {
	m := chainMagpies(t)
	for _, via := range []struct {
		model string
		by    []string // who books each call
	}{
		{"office/group/pool", []string{"office", m.pid}},
		{"far/office/group/pool", []string{"far", "office", m.pid}},
	} {
		for _, turn := range cursorTurns() {
			for _, ask := range marksAsks {
				for _, stream := range []bool{true, false} {
					t.Run(fmt.Sprintf("%s/%s/%s/stream=%t", via.by[0], turn.name, ask.name, stream), func(t *testing.T) {
						sum, unknown := map[string]booked{}, map[string]int{}
						for i, u := range turn.steps {
							m.step.Store(cursorStep{u, i == len(turn.steps)-1})
							_, rows := m.ask(t, ask.path, fmt.Sprintf(ask.body, via.model, stream), len(via.by))
							for _, r := range rows {
								b := sum[r.Provider]
								sum[r.Provider] = booked{b.in + r.Input, b.read + r.CacheRead, b.write + r.CacheWrite, b.out + r.Output}
								if r.CacheUnknown {
									unknown[r.Provider]++
								}
							}
						}
						for _, by := range via.by {
							if sum[by] != turn.want || unknown[by] != turn.unknown {
								t.Errorf("%s booked %+v, %d with no cache counted; want %+v, %d", by, sum[by], unknown[by], turn.want, turn.unknown)
							}
						}
					})
				}
			}
		}
	}
}

// Between two magpies message_start tells no estimate of the prompt, which
// the first can't tell from a count; the first decides for its own client,
// Grok Build told one and Claude Code none, as the second does for its own,
// and a reply cut off before its usage books nothing.
func TestNoEstimateBetweenMagpies(t *testing.T) {
	m := chainMagpies(t)
	m.step.Store(cursorStep{cursorTurns()[0].steps[0], false})
	messages := marksAsks[2]
	for _, c := range []struct {
		name string
		head map[string]string
		told bool
	}{{"Grok Build", asGrokBuild, true}, {"Claude Code", ccAsSentHeaders, false}} {
		m.head = c.head
		told, _ := m.ask(t, messages.path, fmt.Sprintf(messages.body, "office/group/pool", true), 2)
		between, _ := startAndEnd(t, *m.hop.Load())
		wantCounts(t, "message_start between them", between, 0, 0, 0, 0)
		// asked with no other magpie between, the second decides the same
		direct, _ := m.ask(t, messages.path, fmt.Sprintf(messages.body, "group/pool", true), 1)
		for way, body := range map[string]string{"through both": told, "from the second": direct} {
			start, _ := startAndEnd(t, body)
			if n := start["input_tokens"].(float64); n >= 400 != c.told || n > 0 != c.told {
				t.Errorf("%s %s: message_start %v, want an estimate of its prompt: %t", c.name, way, start, c.told)
			}
		}
	}
	m.cut.Store(true)
	rec := httptest.NewRecorder()
	m.h.ServeHTTP(rec, httptest.NewRequest("POST", messages.path, strings.NewReader(fmt.Sprintf(messages.body, "office/group/pool", true))))
	for _, r := range usage.Load(time.Time{})[m.seen:] {
		if r.Input+r.CacheRead+r.CacheWrite+r.Output != 0 {
			t.Errorf("a cut reply booked %+v", r)
		}
	}
}

// The tool loop's notice is written here, no upstream asked: only a client
// that reads message_start alone is told an estimate with it either.
func TestToolLoopNoticeTellsNoEstimate(t *testing.T) {
	knowsGrok(t)
	gw := toolLoopOn(t, &countingVendor{})
	for _, c := range []struct {
		agent string
		told  bool
	}{{"xai-grok-build/2.0.14", true}, {"claude-cli/2.1", false}, {"magpie/v0.1.1", false}} {
		r, err := http.NewRequest("POST", gw+"/v1/messages", strings.NewReader(toolTurns(provider.Anthropic, toolLoopStops, codexRead, true)))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("User-Agent", c.agent)
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		start, _ := startAndEnd(t, string(b))
		if n := start["input_tokens"].(float64); n > 0 != c.told {
			t.Errorf("%s was told a prompt of %v, want one: %t", c.agent, n, c.told)
		}
	}
}

// A reply made in search rounds (searchReplyWith), magpie searching for a
// model that can't, tells another magpie the marks as any other does.
func TestSearchRoundsTellAMagpieTheMarks(t *testing.T) {
	m := chainMagpies(t)
	if err := provider.SetSearchAPI(newSearchAPIs(t).api("tavily", "tvly-k")); err != nil {
		t.Fatal(err)
	}
	// the plugin's upstream searches by itself, unless magpie is to
	st := settings.Load()
	st.SearchAll = true
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	m.step.Store(cursorStep{cursorTurns()[1].steps[0], true})
	for _, c := range []struct{ path, tool string }{
		{"/v1/messages", `{"type":"web_search_20250305","name":"web_search"}`},
		{"/v1/responses", `{"type":"web_search"}`},
	} {
		for _, stream := range []bool{true, false} {
			for _, agent := range []string{"magpie/v0.1.1", "claude-cli/2.1"} {
				r := httptest.NewRequest("POST", c.path, strings.NewReader(fmt.Sprintf(`{"model":"group/pool","max_tokens":100,"stream":%t,"tools":[%s],"messages":[{"role":"user","content":"hi"}],"input":"hi"}`, stream, c.tool)))
				r.Header.Set("User-Agent", agent)
				rec := httptest.NewRecorder()
				m.h.ServeHTTP(rec, r)
				if told := strings.Contains(rec.Body.String(), "magpie_estimated"); rec.Code != 200 || told != strings.HasPrefix(agent, "magpie/") {
					t.Errorf("%s, stream=%t, %s: %d, told the mark: %t: %s", c.path, stream, agent, rec.Code, told, rec.Body)
				}
			}
		}
	}
}

// A translated reply's marks go to another magpie alone: any other client
// gets the counts, and no field it doesn't know.
func TestMarksToldToMagpiesOnly(t *testing.T) {
	m := chainMagpies(t)
	turns := cursorTurns()
	for _, c := range []struct{ mark, usage string }{
		{"magpie_estimated", turns[1].steps[0]},
		{"magpie_cache_unknown", turns[4].steps[0]},
	} {
		m.step.Store(cursorStep{c.usage, true})
		for _, ask := range marksAsks[1:] {
			for _, stream := range []bool{true, false} {
				if told, _ := m.ask(t, ask.path, fmt.Sprintf(ask.body, "group/pool", stream), 1); strings.Contains(told, c.mark) {
					t.Errorf("%s, stream=%t: a plain client was told %s: %s", ask.name, stream, c.mark, told)
				}
				m.ask(t, ask.path, fmt.Sprintf(ask.body, "office/group/pool", stream), 2)
				if hop := *m.hop.Load(); !strings.Contains(hop, c.mark) {
					t.Errorf("%s, stream=%t: the other magpie wasn't told %s: %s", ask.name, stream, c.mark, hop)
				}
			}
		}
	}
}

// A relay that isn't a magpie can't take its own cost out of the ledger:
// its marks are not believed, and what it counts is booked whole.
func TestOrdinaryRelaysMarksNotBelieved(t *testing.T) {
	const (
		chatUsage = `"usage":{"prompt_tokens":1100,"completion_tokens":20,"total_tokens":1120,"magpie_estimated":{"prompt_tokens":1100,"completion_tokens":20},"magpie_cache_unknown":true}`
		respUsage = `"usage":{"input_tokens":1100,"output_tokens":20,"total_tokens":1120,"magpie_estimated":{"input_tokens":1100,"output_tokens":20},"magpie_cache_unknown":true}`
		msgUsage  = `"usage":{"input_tokens":1100,"output_tokens":20,"magpie_estimated":{"input_tokens":1100,"output_tokens":20},"magpie_cache_unknown":true}`
		respBody  = `{"id":"resp_1","object":"response","status":"completed","model":"m1","output":[{"type":"message","id":"msg_1","role":"assistant","status":"completed","content":[{"type":"output_text","text":"ok","annotations":[]}]}],` + respUsage + `}`
	)
	replies := map[provider.Protocol]map[bool]string{
		provider.Chat: {
			false: `{"id":"c","object":"chat.completion","model":"m1","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],` + chatUsage + `}`,
			true: sse(`data: {"id":"c","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{"role":"assistant","content":"ok"}}]}`,
				`data: {"id":"c","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],`+chatUsage+`}`, "data: [DONE]"),
		},
		provider.Responses: {
			false: respBody,
			true: sse(`data: {"type":"response.created","response":{"id":"resp_1","object":"response","status":"in_progress","model":"m1","output":[]}}`,
				`data: {"type":"response.output_item.added","output_index":0,"item":{"type":"message","id":"msg_1","role":"assistant","status":"in_progress","content":[]}}`,
				`data: {"type":"response.output_text.delta","output_index":0,"content_index":0,"item_id":"msg_1","delta":"ok"}`,
				`data: {"type":"response.output_item.done","output_index":0,"item":{"type":"message","id":"msg_1","role":"assistant","status":"completed","content":[{"type":"output_text","text":"ok","annotations":[]}]}}`,
				`data: {"type":"response.completed","response":`+respBody+`}`),
		},
		provider.Anthropic: {
			false: `{"id":"msg_1","type":"message","role":"assistant","model":"m1","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","stop_sequence":null,` + msgUsage + `}`,
			true:  strings.Replace(agyDrainedStream("USAGE"), `"usage":USAGE`, msgUsage, 1),
		},
	}
	for i, proto := range []provider.Protocol{provider.Chat, provider.Responses, provider.Anthropic} {
		for _, stream := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/stream=%t", marksAsks[i].name, stream), func(t *testing.T) {
				f := &fake{reply: replies[proto][stream]}
				if !stream {
					f.ctype = "application/json"
				}
				setup(t, proto, f)
				if code, body := post(t, marksAsks[i].path, fmt.Sprintf(marksAsks[i].body, "fake/m1", stream)); code != 200 {
					t.Fatalf("%d %s", code, body)
				}
				if r := lastRecord(t); r.Input != 1100 || r.Output != 20 || r.CacheUnknown {
					t.Errorf("booked %+v; want input 1100, output 20, its cache counted", r)
				}
			})
		}
	}
}

// Nor are the ChatGPT backend's, whose replies are relayed on a path of
// their own.
func TestChatGPTBackendsMarksNotBelieved(t *testing.T) {
	setup(t, provider.Chat, &fake{t: t})
	chatgpt(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"r1"}}`,
			`data: {"type":"response.completed","response":{"id":"r1","usage":{"input_tokens":1100,"output_tokens":20,"magpie_estimated":{"input_tokens":1100,"output_tokens":20},"magpie_cache_unknown":true}}}`))
	})
	s := New()
	if rec := codexPostTo(s, `{"model":"gpt-5.5","stream":true,"input":"hi"}`); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if r := lastRecord(t); r.Input != 1100 || r.Output != 20 || r.CacheUnknown {
		t.Errorf("booked %+v; want input 1100, output 20, its cache counted", r)
	}
	if u := s.Recent()[0].Usage; u.billed().Input != 1100 || u.cacheNotCounted() {
		t.Errorf("the call counts %+v; want input 1100, its cache counted", u)
	}
}

// What one magpie tells another reads back as it was, in each API: agy-cli
// estimates a window it read from the cache.
func TestMarksReadBackAsTold(t *testing.T) {
	want := Usage{Input: 30, Output: 7, CacheRead: 1000, CacheWrite: 50, cacheUnknown: true,
		Estimated: &Usage{Input: 10, Output: 2, CacheRead: 900, CacheWrite: 40},
		Deferred:  &Usage{Input: 5, Output: 3, CacheRead: 60, CacheWrite: 4}}
	told := want
	told.marked = true
	var chat cUsage
	var resp rUsage
	var msgs aUsage
	for _, c := range []struct{ told, read any }{{told.chat(), &chat}, {told.responses(), &resp}, {told.anthropic(), &msgs}} {
		b, err := json.Marshal(c.told)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, c.read); err != nil {
			t.Fatal(err)
		}
	}
	for name, got := range map[string]Usage{"chat": chat.usage(), "responses": resp.usage(), "messages": msgs.usage()} {
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s read back %+v (estimated %+v, deferred %+v)", name, got, got.Estimated, got.Deferred)
		}
	}
	// and told to nobody else
	for _, c := range []any{want.chat(), want.responses(), want.anthropic()} {
		if b, _ := json.Marshal(c); strings.Contains(string(b), "magpie_estimated") || strings.Contains(string(b), "magpie_cache_unknown") {
			t.Errorf("told %s", b)
		}
	}
}

// believeMarks has every provider's marks believed for the test, whose
// plain provider "fake" stands for a plugin.
func believeMarks(t *testing.T) {
	t.Helper()
	was := takesMarks
	t.Cleanup(func() { takesMarks = was })
	takesMarks = func(provider.Provider) bool { return true }
}
