package gui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/memdistill"
	"github.com/yetone/magpie/internal/memory"
	"github.com/yetone/magpie/internal/provider"
)

// tidyUp is a Chat vendor's fake for a tidy's model: refuse turns a
// request away ("" takes it), and thinks is what the model spends
// thinking on it, over its limit when it is cut.
type tidyUp struct {
	mu     sync.Mutex
	asked  []string // "max_tokens/reasoning_effort"
	tokens int64
	delay  time.Duration
	refuse func(limit int64, effort any) (int, string)
	thinks func(effort any) int64
}

func (u *tidyUp) take() ([]string, int64) {
	u.mu.Lock()
	defer u.mu.Unlock()
	a, n := u.asked, u.tokens
	u.asked, u.tokens = nil, 0
	return a, n
}

// serve is the fake as provider "mm"'s model glm-5.4 at levels, whose
// longest reply is output (0 unknown), and 240 memories to tidy, two
// requests of 120.
func (u *tidyUp) serve(t *testing.T, levels []string, output int) {
	t.Helper()
	sandboxHome(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		limit, _ := body["max_tokens"].(float64)
		effort := body["reasoning_effort"]
		u.mu.Lock()
		u.asked = append(u.asked, fmt.Sprintf("%.0f/%v", limit, effort))
		u.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if u.refuse != nil {
			if code, msg := u.refuse(int64(limit), effort); code != 0 {
				w.WriteHeader(code)
				io.WriteString(w, msg)
				return
			}
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(u.delay):
		}
		spent := min(int64(limit), u.thinks(effort)+578)
		u.mu.Lock()
		u.tokens += spent
		u.mu.Unlock()
		if spent == int64(limit) {
			io.WriteString(w, glmCutChat(spent))
			return
		}
		io.WriteString(w, chatReply(`{"merge":[],"stale":[{"id":"n1"}]}`, "stop"))
	}))
	t.Cleanup(up.Close)
	sideOffGateway(t, provider.Provider{ID: "mm", Name: "MM", Chat: up.URL + "/v1"}, up.URL+"/v1", levels)
	if output > 0 {
		if err := catalog.SaveLive("mm", up.URL+"/v1", []catalog.Model{{ID: "glm-5.4", Reasoning: true, Efforts: levels, Output: output}}); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Now().Add(-time.Hour)
	var ms []*memory.Memory
	for i := range 240 {
		ms = append(ms, &memory.Memory{ID: fmt.Sprintf("m_c%d", i), Text: fmt.Sprintf("Fact zq%dx holds", i), Kind: memory.Fact, Scope: memory.Global, Origin: memory.FromAgent, Status: memory.Active,
			Created: at, Updated: at, Sources: []memory.Source{{Agent: "codex", Session: fmt.Sprintf("c%d", i/20)}}})
	}
	if n, err := memory.Import(ms, nil); n != 240 || err != nil {
		t.Fatal(n, err)
	}
}

// tidy runs a tidy at level and gives what it asked and spent.
func (u *tidyUp) tidy(t *testing.T, level string) ([]string, int64, error) {
	t.Helper()
	if _, err := memdistill.SetEffort(level); err != nil {
		t.Fatal(err)
	}
	_, err := memdistill.Dream(context.Background(), "mm/glm-5.4", distillComplete)
	asked, tokens := u.take()
	return asked, tokens, err
}

// noneRefused is MiniMax's 400 for thinking off, over a list that has it.
func noneRefused(_ int64, effort any) (int, string) {
	if effort == "none" {
		return 400, `{"error":{"message":"Invalid reasoning_effort 'none': supported values are 'low', 'medium' and 'high'","type":"invalid_request_error","param":"reasoning_effort"}}`
	}
	return 0, ""
}

func always(n int64) func(any) int64 { return func(any) int64 { return n } }

// gzoldou's tidy (#10705): 120 memories a request, 14869 tokens of
// thinking at low and 578 of plan. Every request has the room for it from
// its first ask on and is answered once, at the default and at a level
// picked, thinking off taken, not known or refused. At 4096, then 8192,
// each was cut twice and the tidy failed.
func TestTidyOfManyNotesIsAskedOnce(t *testing.T) {
	for _, c := range []struct {
		name, level string
		levels      []string
		refuse      func(int64, any) (int, string)
		want        string
	}{
		{"default", "", []string{"low", "high", "max"}, nil, "[19200/<nil> 19200/<nil>]"},
		{"levels unknown", "", nil, nil, "[19200/<nil> 19200/<nil>]"},
		{"level low", "low", []string{"low", "high", "max"}, nil, "[19200/low 19200/low]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			u := &tidyUp{refuse: c.refuse, thinks: always(14869)}
			u.serve(t, c.levels, 0)
			asked, tokens, err := u.tidy(t, c.level)
			if st, _ := memdistill.Load(); err != nil || len(st.Changes) != 2 || st.DreamError != "" {
				t.Fatalf("%v %+v (asked %v)", err, st, asked)
			}
			if fmt.Sprint(asked) != c.want || tokens != 2*15447 {
				t.Fatalf("asked %v for %d tokens, want %s", asked, tokens, c.want)
			}
		})
	}
	t.Run("none refused", func(t *testing.T) {
		u := &tidyUp{refuse: noneRefused, thinks: always(14869)}
		u.serve(t, []string{"none", "low", "high"}, 0)
		asked, tokens, err := u.tidy(t, "")
		if err != nil || tokens != 2*15447 {
			t.Fatalf("%v, asked %v for %d tokens", err, asked, tokens)
		}
		for _, a := range asked {
			if !strings.HasPrefix(a, "19200/") {
				t.Fatalf("asked %v", asked)
			}
		}
	})
}

// A model that thinks until it is stopped (#8874) is stopped at the room
// the memories need, not at the most it can write (131072 here), two
// requests a night at most, and not again before the next night.
func TestTidyThatNeverAnswersIsBounded(t *testing.T) {
	for _, c := range []struct {
		name   string
		levels []string
		first  string // the first night, which finds out thinking off doesn't hold
		second string
	}{
		{"levels known", []string{"low", "high"}, "[19200/<nil> 19200/low 19200/low]", "[19200/low 19200/low]"},
		// asked at its least it would be sent the same words again
		{"levels unknown", nil, "[19200/<nil> 19200/<nil>]", "[19200/<nil> 19200/<nil>]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			u := &tidyUp{thinks: always(1 << 40)}
			u.serve(t, c.levels, 131072)
			for i, want := range []string{c.first, c.second} {
				asked, _, err := u.tidy(t, "")
				if err == nil || fmt.Sprint(asked) != want {
					t.Fatalf("night %d asked %v, want %s (%v)", i+1, asked, want, err)
				}
				st, _ := memdistill.Load()
				if !st.DreamSpent || st.DreamCut == nil || !st.Dreamt.IsZero() {
					t.Fatalf("night %d: %+v", i+1, st)
				}
			}
		})
	}
}

// At a level picked, a model that fills the room and answers with thinking
// off is given it once: the next request is asked at that level as it was
// before, and answered the same way.
func TestTidyRoomSpentAtALevelIsRemembered(t *testing.T) {
	u := &tidyUp{thinks: func(effort any) int64 {
		if effort != nil {
			return 1 << 40
		}
		return 0
	}}
	u.serve(t, glmLevels, 0)
	asked, _, err := u.tidy(t, "high")
	if err != nil || fmt.Sprint(asked) != "[19200/high 4096/<nil> 4096/high 4096/<nil>]" {
		t.Fatalf("asked %v, %v", asked, err)
	}
}

// The room is held to the most the model can write.
func TestTidyRoomIsHeldToTheModelsOutput(t *testing.T) {
	u := &tidyUp{thinks: always(100)}
	u.serve(t, []string{"low", "high"}, 8192)
	asked, _, err := u.tidy(t, "")
	if err != nil || fmt.Sprint(asked) != "[8192/<nil> 8192/<nil>]" {
		t.Fatalf("asked %v, %v", asked, err)
	}
}

// A vendor that turns the larger limit away with no figure to ask within
// is asked at the usual one, so a tidy it answered before it still does.
func TestTidyRoomRefusedIsAskedAtTheUsual(t *testing.T) {
	for name, r := range map[string]struct {
		code int
		says string
	}{
		"the field":   {400, `{"error":{"message":"max_tokens is too large","type":"invalid_request_error","param":"max_tokens"}}`},
		"the balance": {402, `{"error":{"message":"This request requires more credits, or fewer max_tokens. You requested up to 19200 tokens, but can only afford 5000.","code":402}}`},
	} {
		t.Run(name, func(t *testing.T) {
			u := &tidyUp{thinks: always(100), refuse: func(limit int64, _ any) (int, string) {
				if limit > 4096 {
					return r.code, r.says
				}
				return 0, ""
			}}
			u.serve(t, []string{"low", "high"}, 0)
			asked, _, err := u.tidy(t, "")
			if err != nil || len(asked) == 0 || asked[len(asked)-1] != "4096/<nil>" {
				t.Fatalf("asked %v, %v", asked, err)
			}
		})
	}
}

// A tidy's vendor has as much longer to answer as its reply may be: the
// one that took 15447 tokens took 105 of the 120 seconds a side call has.
// Other side calls wait as long as they did.
func TestTidyWaitFollowsItsRoom(t *testing.T) {
	for n, want := range map[int]time.Duration{0: 120 * time.Second, 320: 120 * time.Second, 8192: 120 * time.Second, 19200: 281 * time.Second} {
		if got := sideWaitFor(n); got != want {
			t.Errorf("room %d waits %v, want %v", n, got, want)
		}
	}
	old := sideWait
	sideWait = 2 * time.Second
	t.Cleanup(func() { sideWait = old })
	// past sideWait, and well inside a tidy's 5 seconds
	u := &tidyUp{thinks: always(14869), delay: 3 * time.Second}
	u.serve(t, []string{"low", "high"}, 0)
	if asked, _, err := u.tidy(t, ""); err != nil || len(asked) != 2 {
		t.Fatalf("asked %v, %v", asked, err)
	}
	if _, err := completeVia(served.Load(), context.Background(), "mm/glm-5.4", "", "s", "u"); err == nil || !strings.Contains(err.Error(), "no answer in 2s") {
		t.Fatalf("a side call that isn't a tidy's: %v", err)
	}
}
