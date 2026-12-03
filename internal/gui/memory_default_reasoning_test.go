package gui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/memdistill"
	"github.com/yetone/magpie/internal/memory"
	"github.com/yetone/magpie/internal/provider"
)

func TestRetryAfterUnknownLength(t *testing.T) {
	for _, c := range []struct {
		name          string
		stopReason    string
		text          string
		unknownLevels bool
		attempt       int
		want          int
	}{
		{"unknown stops empty", "max_tokens", "", true, 0, distillRetryReplyLimit},
		{"unknown stops with whitespace", "max_tokens", " \n\t", true, 0, distillRetryReplyLimit},
		{"unknown answered", "max_tokens", "plan", true, 0, 0},
		{"unknown did not reach the limit", "end_turn", "", true, 0, 0},
		{"levels known", "max_tokens", "", false, 0, 0},
		{"already retried", "max_tokens", "", true, 1, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := retryAfterUnknownLength(c.stopReason, c.text, c.unknownLevels, c.attempt); got != c.want {
				t.Fatalf("got %d, want %d", got, c.want)
			}
		})
	}
}

// A nightly tidy with no picked effort must leave an answer after thinking
// (#6731). The loopback Chat consumer spends 4142 tokens on default
// reasoning, as in the report, before it can return the tidy plan.
func TestDreamDefaultReasoningThroughGateway(t *testing.T) {
	for _, tc := range []struct {
		name, wantEffort string
		levels           []string
		wantLimit        int64
		wantAttempts     int
	}{
		{"can disable", "none", []string{"none", "low", "high"}, 4096, 1},
		{"cannot disable", "low", []string{"low", "high"}, 8192, 1},
		{"high only", "high", []string{"high"}, 28096, 1},
		{"levels unknown", "", nil, 8192, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			t.Setenv("XDG_CACHE_HOME", t.TempDir())
			// the catalog is the process's, loaded once: one an earlier
			// test left loaded (a DeepSeek list) gave deepseek-v4.1-flash
			// its line's levels, so "levels unknown" asked low (#8705)
			catalog.Reset()
			t.Cleanup(catalog.Reset)
			var mu sync.Mutex
			var sent []byte
			attempts := 0
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				mu.Lock()
				attempts++
				sent = append([]byte(nil), body...)
				mu.Unlock()
				q := gjson.ParseBytes(body)
				effort := q.Get("reasoning_effort").String()
				if effort != "" && !slices.Contains(tc.levels, effort) {
					w.WriteHeader(http.StatusBadRequest)
					io.WriteString(w, `{"error":{"message":"unsupported reasoning effort"}}`)
					return
				}
				limit := q.Get("max_tokens").Int()
				if limit == 0 {
					limit = q.Get("max_completion_tokens").Int()
				}
				text, finish, reasoning := `{"stale":[{"id":"n1"}]}`, "stop", "thoughts"
				if effort == "none" {
					reasoning = ""
				} else if limit <= 4142 {
					text, finish = "", "length"
				}
				usage := map[string]any{"prompt_tokens": 100, "completion_tokens": 4096, "completion_tokens_details": map[string]any{"reasoning_tokens": 4096}}
				if q.Get("stream").Bool() {
					w.Header().Set("Content-Type", "text/event-stream")
					delta, _ := json.Marshal(map[string]any{"id": "c1", "object": "chat.completion.chunk", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"role": "assistant", "content": text, "reasoning_content": reasoning}, "finish_reason": nil}}})
					done, _ := json.Marshal(map[string]any{"id": "c1", "object": "chat.completion.chunk", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": finish}}, "usage": usage})
					fmt.Fprintf(w, "data: %s\n\ndata: %s\n\ndata: [DONE]\n\n", delta, done)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(map[string]any{"id": "c1", "object": "chat.completion", "choices": []any{map[string]any{"index": 0, "message": map[string]any{"role": "assistant", "content": text, "reasoning_content": reasoning}, "finish_reason": finish}}, "usage": usage})
			}))
			t.Cleanup(up.Close)
			const model = "deepseek-v4.1-flash"
			if err := provider.Save(provider.Provider{ID: "dt", Name: "DT", Chat: up.URL + "/v1", Models: []string{model}, Key: "k"}); err != nil {
				t.Fatal(err)
			}
			if err := catalog.SaveLive("dt", up.URL+"/v1", []catalog.Model{{ID: model, Reasoning: true, Efforts: tc.levels}}); err != nil {
				t.Fatal(err)
			}
			prev := served.Swap(gateway.New())
			t.Cleanup(func() { served.Store(prev) })
			// from one conversation, so the tidy shows them together
			for _, text := range []string{"An old inferred fact", "Another inferred fact"} {
				kind, scope, status := memory.Fact, memory.Global, memory.Candidate
				src := &memory.Source{Agent: "codex", Session: "s1"}
				if _, _, err := memory.Save(memory.Input{Text: &text, Kind: &kind, Scope: &scope, Status: &status}, memory.FromInferred, src, nil); err != nil {
					t.Fatal(err)
				}
			}
			changes, err := memdistill.Dream(context.Background(), "dt/"+model, distillComplete)
			if err != nil || len(changes) != 1 {
				t.Fatalf("default-reasoning tidy failed: changes=%v error=%v", changes, err)
			}
			st, err := memdistill.Load()
			if err != nil || st.Dreamt.IsZero() || st.DreamError != "" || st.Effort != "" {
				t.Fatalf("tidy did not finish with the user's effort unset: %+v %v", st, err)
			}
			mu.Lock()
			got := append([]byte(nil), sent...)
			gotAttempts := attempts
			mu.Unlock()
			q := gjson.ParseBytes(got)
			if q.Get("reasoning_effort").String() != tc.wantEffort || q.Get("max_tokens").Int() != tc.wantLimit {
				t.Fatalf("memory did not fit default reasoning and leave answer room: %s", got)
			}
			if gotAttempts != tc.wantAttempts {
				t.Fatalf("memory made %d attempts, want %d", gotAttempts, tc.wantAttempts)
			}
		})
	}
}
