package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// restartTurnsEnv carries, to this test binary started again as a magpie
// of its own, the folder magpie keeps its files in, the turns to send and
// the fake vendor's address.
const restartTurnsEnv = "MAGPIE_TEST_RESTART_TURNS"

// With Privacy masking on, a conversation going on after magpie started
// again (an update) reaches the vendor with the bytes its earlier turns
// went with, so its prompt cache is read. What masking remembered of the
// texts it sent was in memory only: the first request after the restart
// masked the system prompt with a value a rule had found in a later turn's
// tool output, and the whole conversation was written to the cache again
// (unscientific-9 on Discord: after updating magpie, the conversation
// resumed read ~640 tokens from the cache). Each magpie here is a process
// of its own, this test binary started again, ended as the gateway ends;
// Claude Code's Messages and dsh's Chat Completions to a group.
func TestMaskedConversationKeepsItsPrefixAcrossARestart(t *testing.T) {
	if spec := os.Getenv(restartTurnsEnv); spec != "" {
		restartTurnsChild(t, spec)
		return
	}
	fresh(t)
	var mu sync.Mutex
	var bodies []map[string]json.RawMessage
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q map[string]json.RawMessage
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &q)
		if !strings.HasPrefix(r.URL.Path, "/side/") {
			mu.Lock()
			bodies = append(bodies, q)
			mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"m","type":"message","role":"assistant","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":2,"output_tokens":1}}`)
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Models: []string{"claude-opus-5-5"}, Anthropic: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	// another conversation, on a provider of its own: where a value
	// becomes known before this one begins
	if err := provider.Save(provider.Provider{ID: "side", Name: "Side", Key: "k", Models: []string{"claude-opus-5-5"}, Anthropic: up.URL + "/side/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "flash", Name: "flash", Members: []string{"relay/claude-opus-5-5"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	if err := settings.Save(settings.Settings{Redact: true, RedactPersonal: true}); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"messages", "chat"} {
		t.Run(kind, func(t *testing.T) {
			mu.Lock()
			bodies = nil
			mu.Unlock()
			// three turns, a secret found in the second's tool output; the
			// magpie ends, another starts, and the fourth turn goes
			runRestartChild(t, kind, "1,2,3")
			runRestartChild(t, kind, "4")
			mu.Lock()
			got := slices.Clone(bodies)
			mu.Unlock()
			if len(got) != 4 {
				t.Fatalf("%d requests upstream", len(got))
			}
			before, now := got[2], got[3]
			for _, k := range []string{"system", "tools"} {
				if string(before[k]) != string(now[k]) {
					t.Errorf("after the restart, %s changed:\n%s\nwas\n%s", k, now[k], before[k])
				}
			}
			var a, b []json.RawMessage
			json.Unmarshal(before["messages"], &a)
			json.Unmarshal(now["messages"], &b)
			if len(b) <= len(a) {
				t.Fatalf("turn 4 has %d messages, turn 3 had %d", len(b), len(a))
			}
			for j := 0; j < len(a)-1; j++ { // up to the one the cache mark was on
				if string(withoutCacheMark(a[j])) != string(withoutCacheMark(b[j])) {
					t.Errorf("after the restart, message %d changed:\n%s\nwas\n%s", j, b[j], a[j])
				}
			}
			if strings.Contains(string(now["messages"]), "DB_PASSWORD="+restartSecret) || strings.Contains(string(now["system"])+string(now["messages"]), restartKnown) {
				t.Errorf("a value went out where it was masked: %s %s", now["system"], now["messages"])
			}
		})
	}
}

// withoutCacheMark is a message without the cache_control the gateway puts
// on the last ones, which moves with the conversation's end.
func withoutCacheMark(m json.RawMessage) string {
	var v any
	if json.Unmarshal(m, &v) != nil {
		return string(m)
	}
	var strip func(any) any
	strip = func(x any) any {
		switch t := x.(type) {
		case map[string]any:
			delete(t, "cache_control")
			for k, e := range t {
				t[k] = strip(e)
			}
		case []any:
			for i, e := range t {
				t[i] = strip(e)
			}
		}
		return x
	}
	out, _ := json.Marshal(strip(v))
	return string(out)
}

const (
	restartSecret = "Wm6restartCc29qy"
	// known from another conversation before this one began
	restartKnown = "Xy7restartKnown42"
)

// runRestartChild starts this test binary again as a magpie of its own on
// the parent's files, which sends kind's conversation at the turns given
// (comma-separated, each the whole conversation up to it) and ends.
func runRestartChild(t *testing.T, kind, turns string) {
	t.Helper()
	cmd := proc.CommandContext(t.Context(), os.Args[0], "-test.run=^TestMaskedConversationKeepsItsPrefixAcrossARestart$", "-test.timeout=4m")
	cmd.Env = append(os.Environ(), restartTurnsEnv+"="+strings.Join([]string{os.Getenv("XDG_CONFIG_HOME"), kind, turns}, "|"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("magpie for turns %s: %v\n%s", turns, err, out)
	}
}

// restartTurnsChild is the magpie runRestartChild started: it serves, sends
// its turns through its handler and ends as the gateway ends.
func restartTurnsChild(t *testing.T, spec string) {
	parts := strings.SplitN(spec, "|", 3)
	if len(parts) != 3 {
		t.Fatalf("bad spec %q", spec)
	}
	t.Setenv("XDG_CONFIG_HOME", parts[0])
	t.Setenv("MAGPIE_ADDR", freeAddr(t))
	kind := parts[1]
	s := New()
	stop, done := listening(t, s)
	if strings.HasPrefix(parts[2], "1,") {
		// another conversation has the value a rule finds first
		if code, raw := postJSON(t, s, "/v1/messages", `{"model":"side/claude-opus-5-5","max_tokens":64,"messages":[{"role":"user","content":"DB_PASSWORD=`+restartKnown+`"}]}`); code != 200 {
			t.Fatalf("the other conversation: %d %s", code, raw)
		}
	}
	for _, n := range strings.Split(parts[2], ",") {
		i, err := strconv.Atoi(n)
		if err != nil {
			t.Fatal(err)
		}
		path, body := restartTurn(kind, i)
		if code, raw := postJSON(t, s, path, body); code != 200 {
			t.Fatalf("%s turn %d: %d %s", kind, i, code, raw)
		}
	}
	stop()
	if err := <-done; err != nil {
		t.Fatalf("the gateway ended with %v", err)
	}
}

// restartTurn is kind's conversation up to its turn n (1 and on): a tool
// reads the env file each turn, and the second turn's output has the
// secret the system prompt names as written.
func restartTurn(kind string, n int) (path, body string) {
	var turns []string
	for i := range n {
		out := "PORT=808" + strconv.Itoa(i)
		if i == 1 {
			out = "DB_PASSWORD=" + restartSecret // a rule finds it here first
		}
		switch kind {
		case "chat":
			id := fmt.Sprintf("call_%d", i)
			turns = append(turns, `,{"role":"assistant","content":"","tool_calls":[{"id":"`+id+`","type":"function","function":{"name":"bash","arguments":"{\"cmd\":\"cat .env\"}"}}]}`,
				`,{"role":"tool","tool_call_id":"`+id+`","content":"`+out+`"}`)
		default:
			id := fmt.Sprintf("toolu_%d", i)
			turns = append(turns, `,{"role":"assistant","content":[{"type":"tool_use","id":"`+id+`","name":"bash","input":{"cmd":"cat .env"}}]}`,
				`,{"role":"user","content":[{"type":"tool_result","tool_use_id":"`+id+`","content":"`+out+`"}]}`)
		}
	}
	if kind == "chat" {
		return "/v1/chat/completions", `{"model":"group/flash","messages":[{"role":"system","content":"You are dsh. Staging deploys with ` + restartSecret + `, production with ` + restartKnown + `."},` +
			`{"role":"user","content":"read the env file"}` + strings.Join(turns, "") + `],` +
			`"tools":[{"type":"function","function":{"name":"bash","description":"run","parameters":{"type":"object","properties":{"cmd":{"type":"string"}}}}}]}`
	}
	// in Claude Code's order: the system after the messages
	return "/v1/messages", `{"model":"relay/claude-opus-5-5","max_tokens":1024,` +
		`"messages":[{"role":"user","content":"read the env file"}` + strings.Join(turns, "") + `],` +
		`"system":"You are Claude. Staging deploys with ` + restartSecret + `, production with ` + restartKnown + `.",` +
		`"tools":[{"name":"bash","description":"run","input_schema":{"type":"object","properties":{"cmd":{"type":"string"}}}}]}`
}
