package gateway

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/gwmw"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// smallItems is a request of from with n small messages, a tool's output
// near the end holding a placeholder.
func smallItems(from provider.Protocol, n int) []byte {
	var b strings.Builder
	b.WriteString(map[provider.Protocol]string{
		provider.Anthropic: `{"model":"m","system":"S","messages":[`,
		provider.Chat:      `{"model":"m","messages":[`,
		provider.Responses: `{"model":"m","instructions":"I","input":[`,
		provider.Gemini:    `{"systemInstruction":{"parts":[{"text":"S"}]},"contents":[`,
	}[from])
	for i := range n {
		said := fmt.Sprintf("line %d", i)
		if i == n-2 {
			said = "at {{HOSTNAME_abcdefgh}}"
		}
		if i > 0 {
			b.WriteString(",")
		}
		switch from {
		case provider.Anthropic:
			fmt.Fprintf(&b, `{"role":"user","content":[{"type":"tool_result","tool_use_id":"t","content":"%s"}]}`, said)
		case provider.Chat:
			fmt.Fprintf(&b, `{"role":"tool","tool_call_id":"t","content":"%s"}`, said)
		case provider.Responses:
			fmt.Fprintf(&b, `{"type":"function_call_output","call_id":"t","output":"%s"}`, said)
		case provider.Gemini:
			fmt.Fprintf(&b, `{"role":"user","parts":[{"functionResponse":{"name":"f","response":{"r":"%s"}}}]}`, said)
		}
	}
	b.WriteString("]}")
	return []byte(b.String())
}

// Telling a conversation of thousands of small messages takes the one copy
// of the body the note goes into: its list isn't split into a value per
// message to find the one with the placeholder, which came to more than the
// body itself.
func TestPlaceholderNoteSplitsNoList(t *testing.T) {
	for _, from := range []provider.Protocol{provider.Anthropic, provider.Chat, provider.Responses, provider.Gemini} {
		t.Run(string(from), func(t *testing.T) {
			body := smallItems(from, 4000)
			release := holdBodyScoped(body, nil)
			if release == nil {
				t.Fatal("not held")
			}
			defer release()
			if out := withPlaceholderNote(from, body); bytes.Count(out, []byte(placeholderNote)) != 1 {
				t.Fatalf("no note in a %d-byte body", len(body))
			}
			if raceOn {
				return
			}
			if per := bytesAllocated(func() { withPlaceholderNote(from, body) }); per > uint64(len(body))*5/4 {
				t.Fatalf("a note on a %d-byte body allocated %d bytes", len(body), per)
			}
		})
	}
}

// Where each masked value first lies is found in one reading of the body.
// Each was searched for from the top: with 200 values, 200 readings.
func TestSnipsOfManyValues(t *testing.T) {
	var b strings.Builder
	var hits []gwmw.Hit
	want := map[string]string{}
	b.WriteString(`{"messages":[{"role":"user","content":"{{ not one }} {{NAME_ab12cd34}}"}`)
	for i := range 120 {
		ph := fmt.Sprintf("{{HOST_%c%caaaaaa}}", 'a'+i%26, 'a'+i/26)
		hits = append(hits, gwmw.Hit{Placeholder: ph})
		// said twice, and shown where it was said first, after a brace of
		// the agent's own
		fmt.Fprintf(&b, `,{"role":"user","content":"first %d {%s}"}`, i, ph)
		want[ph] = fmt.Sprintf("first %d {%s}", i, ph)
	}
	for _, x := range hits {
		fmt.Fprintf(&b, `,{"role":"user","content":"again %s"}`, x.Placeholder)
	}
	// a key's own look, which is no placeholder in braces, is found too
	hits = append(hits, gwmw.Hit{Placeholder: "sk-ant-lookalike"}, gwmw.Hit{Placeholder: "{{GONE_abcdefgh}}"})
	b.WriteString(`,{"role":"user","content":"key sk-ant-lookalike"}]}`)
	want["sk-ant-lookalike"] = "key sk-ant-lookalike"
	sent := b.String()

	got := map[string]string{}
	for _, s := range snipsOf(sent, hits) {
		for ph := range want {
			if strings.Contains(fmt.Sprint(s), ph) {
				got[ph] = fmt.Sprint(s)
			}
		}
	}
	for ph, said := range want {
		if !strings.Contains(got[ph], said) {
			t.Fatalf("%s is shown in %q, want %q", ph, got[ph], said)
		}
	}
	places := firstPlaces(sent, hits)
	for _, x := range hits[:120] {
		if at := strings.Index(sent, x.Placeholder); places[x.Placeholder] != at {
			t.Fatalf("%s at %d, want %d", x.Placeholder, places[x.Placeholder], at)
		}
	}
	if at, ok := places["{{GONE_abcdefgh}}"]; !ok || at != -1 {
		t.Fatalf("a value that isn't there: %d %v", at, ok)
	}
}

// A masked request's body, and the one with the note in it, are the
// request's own like the body as it came: what one reader finds of them the
// next is told, while the request is served and no longer. Neither was
// held, so each of a dozen readers checked and split the conversation again.
func TestMaskedBodiesHeld(t *testing.T) {
	const key = "sk-proj-abcdEFGH1234ijklMNOP5678qrst"
	held := func(f func(b []byte) bool) (n int) {
		if l := heldBodies.list.Load(); l != nil {
			for _, b := range *l {
				if f(b) {
					n++
				}
			}
		}
		return n
	}
	// the gateway's own copies, still with the model as the agent named it
	mine := func(b []byte) bool {
		return bytes.Contains(b, []byte(`"fake/held1"`)) && bytes.Contains(b, []byte("{{API_KEY_"))
	}
	told := func(b []byte) bool { return mine(b) && bytes.Contains(b, []byte(placeholderNote)) }
	var fail atomic.Bool
	var masked, noted atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		n := held(told)
		noted.Store(int32(n))
		masked.Store(int32(held(mine) - n))
		w.Header().Set("Content-Type", "application/json")
		if fail.Swap(false) {
			w.WriteHeader(500)
			io.WriteString(w, `{"type":"error","error":{"type":"api_error","message":"down"}}`)
			return
		}
		io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"held1","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":1}}`)
	}))
	defer up.Close()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Models: []string{"held1"}, Anthropic: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := settings.Save(settings.Settings{Redact: true}); err != nil {
		t.Fatal(err)
	}
	req := `{"model":"fake/held1","max_tokens":10,"system":[{"type":"text","text":"Be brief."}],"messages":[{"role":"user","content":"` +
		strings.Repeat("a long prompt ", 6000) + `"},{"role":"assistant","content":"ok"},{"role":"user","content":"my key is ` + key + `"}]}`
	for _, again := range []bool{false, true} {
		fail.Store(again) // the second time it is told once more, for a second try
		if code, body := post(t, "/v1/messages", req); code != 200 {
			t.Fatalf("%d %s", code, body)
		}
		if masked.Load() != 1 || noted.Load() != 1 {
			t.Fatalf("a second try %v: %d masked and %d told bodies held while the vendor was asked, want 1 and 1", again, masked.Load(), noted.Load())
		}
		if n := held(mine); n != 0 {
			t.Fatalf("a second try %v: %d bodies still held after the request", again, n)
		}
	}
}
