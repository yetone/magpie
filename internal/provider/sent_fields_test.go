package provider

import (
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// What encoding/json makes of each body, as the readers did before they
// read it once themselves.
func decodedModel(body []byte) string {
	var v struct {
		Model string `json:"model"`
	}
	json.Unmarshal(body, &v)
	return v.Model
}

func decodedKey(body []byte) (string, string) {
	var v struct {
		Key  string `json:"prompt_cache_key"`
		Meta struct {
			Install string `json:"x-codex-installation-id"`
		} `json:"client_metadata"`
	}
	json.Unmarshal(body, &v)
	return v.Key, v.Meta.Install
}

// sentBodies are bodies agents send, and ones where a reader of its own
// could differ from encoding/json: a name in another case or with an
// escape, a field given twice, null, of another type, and bodies that
// aren't JSON or go on after it.
var sentBodies = []string{
	``, ` `, `null`, `true`, `"model"`, `[]`, `[{"model":"m"}]`, `{}`, ` { } `, `{`, `}`, `not json`,
	`{"model":"m"}`, "\t{ \"model\" :\r\n \"m\" }\n", `{"model":"m"} x`, `{"model":"m"}{}`, `{"model":"m",}`,
	`{"model":"m"`, `{"model":"m","messages":[}`, `{"model":"m","n":01}`, `{"model":"m","s":"` + "\x01" + `"}`,
	`{"model":"a","model":"b"}`, `{"model":"a","MODEL":"b"}`, `{"MODEL":"a","model":"b"}`, `{"Model":"a"}`,
	`{"model":"a","model":null}`, `{"model":"a","model":7}`, `{"model":{"model":"b"}}`, `{"model":["a"]}`,
	`{"\u006dodel":"a"}`, `{"mode\u006C":"a"}`, `{"mode\\l":"a"}`, `{"models":"a","mode":"b"}`,
	`{"model":"a\"b\\\u00e9\ud83d\ude00\ud800"}`, "{\"model\":\"\xff\xfe\"}", "{\"mod\xffel\":\"a\"}", `{"model":"模型/é"}`,
	`{"metadata":{"model":"no"},"x":[{"model":"no"}],"model":"m"}`, "\xef\xbb\xbf" + `{"model":"m"}`,
	`{"prompt_cache_key":"k"}`, `{"Prompt_Cache_Key":"k","prompt_cache_key":null}`, "{\"prompt_cache_\u212aey\":\"k\"}",
	`{"prompt_cache_key":"k","client_metadata":{"x-codex-installation-id":"i"}}`,
	`{"prompt_cache_key":"k","client_metadata":{"x-codex-installation-id":"i"},"client_metadata":{}}`,
	`{"prompt_cache_key":"k","client_metadata":{"x-codex-installation-id":3,"X-Codex-Installation-ID":"i"}}`,
	`{"prompt_cache_key":"k","client_metadata":["i"]}`, `{"prompt_cache_key":"k","client_metadata":null}`,
	`{"prompt_cache_key":1,"client_metadata":"i"}`, `{"prompt_cache_key":"k","client_metadata":{"a":[1,{"b":{}}]}}`,
	`{"messages":[]}`, `{"messages":null}`, `{"messages":{}}`, `{"messages":"hi"}`, `{"messages":[null]}`,
	`{"messages":["hi"]}`, `{"messages":[{"role":"user"},"hi"]}`, `{"messages":[{"role":"user"},{}]}`,
	`{"messages":[{"role":"user"},{"role":null}]}`, `{"messages":[{"role":3}]}`, `{"messages":[{"role":"user","type":3}]}`,
	`{"messages":[{"role":3},{"role":"user"}]}`, `{"input":[{"role":3},{"role":"user"}]}`,
	`{"messages":[{"role":"user"}],"messages":[]}`, `{"messages":[{"role":"user"}],"messages":[{}]}`,
	`{"messages":[{"role":"system","ROLE":"user"}]}`, `{"messages":[{"role":"user","content":null}]}`,
	`{"messages":[{"role":"user","content":[]}]}`, `{"messages":[{"role":"user","content":"a","content":[{"type":"tool_result"}]}]}`,
	`{"messages":[{"role":"user","content":[{"type":"tool_result"},{"type":"tool_result"}]}]}`,
	`{"messages":[{"role":"user","content":[{"type":"tool_result"},{"type":"text"}]}]}`,
	`{"messages":[{"role":"user","content":[{"type":3}]}]}`, `{"messages":[{"role":"assistant","content":[{"type":"tool_result"}]}]}`,
	`{"messages":[{"role":"tool"}],"input":"hi"}`, `{"messages":[],"input":"hi"}`, `{"me\u0073sages":[{"role":"tool"}]}`,
	`{"input":"hi"}`, `{"input":""}`, `{"input":null}`, `{"input":{}}`, `{"input":7}`, `{"input":[]}`, `{"input":["hi"]}`,
	`{"input":"hi","input":[{"role":"assistant"}]}`, `{"input":[{"role":"assistant"}],"input":"hi"}`,
	`{"input":[{"role":"user"},{"type":"function_call_output"}]}`, `{"input":[{"type":"user_input"}]}`,
	`{"input":[{"type":3,"role":"user"}]}`, `{"input":[{"type":"user_input","role":"model"}]}`,
	`{"input":[{"role":"user"},null]}`, `{"input":[{"role":"user"}]} x`, `{"input":[{"role":"user"}`,
	`{"a":` + strings.Repeat("[", 1500) + strings.Repeat("]", 1500) + `,"model":"deep","prompt_cache_key":"k","input":"hi"}`,
	`{"a":` + strings.Repeat("[", 10001) + strings.Repeat("]", 10001) + `,"model":"deep","prompt_cache_key":"k","input":"hi"}`,
}

func sameAsDecoded(t *testing.T, body []byte) {
	t.Helper()
	show := func() string { return string(body[:min(len(body), 120)]) }
	if got, want := bodyModel(body), decodedModel(body); got != want {
		t.Errorf("bodyModel(%s) = %q, encoding/json reads %q", show(), got, want)
	}
	key, install := cacheKey(body)
	if k, i := decodedKey(body); key != k || install != i {
		t.Errorf("cacheKey(%s) = %q %q, encoding/json reads %q %q", show(), key, install, k, i)
	}
	if got, want := lastRole(body), lastRoleDecoded(body); got != want {
		t.Errorf("lastRole(%s) = %q, encoding/json reads %q", show(), got, want)
	}
}

// The model, the cache key and the last message's role read off a body are
// what encoding/json reads.
func TestSentFieldsAsDecoded(t *testing.T) {
	for _, body := range sentBodies {
		sameAsDecoded(t, []byte(body))
	}
}

func FuzzSentFields(f *testing.F) {
	for _, body := range sentBodies {
		if len(body) < 1000 {
			f.Add([]byte(body))
		}
	}
	f.Fuzz(func(t *testing.T, body []byte) { sameAsDecoded(t, body) })
}

// longSent is a long conversation as an agent sends it: n messages under
// key, each with a tool's result of some kilobytes.
func longSent(key string, n int) []byte {
	var b strings.Builder
	b.WriteString(`{"model":"vendor/m","prompt_cache_key":"k","client_metadata":{"x-codex-installation-id":"i"},"` + key + `":[`)
	for i := range n {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`{"type":"message","role":"user","content":[{"type":"text","text":"` + strings.Repeat(`func main() {\n\tprintln(\"a line\")\n}\n`, 100) + `"}]}`)
	}
	b.WriteString(`]}`)
	return []byte(b.String())
}

// A body in order is read by the reader's own pass, never by encoding/json
// after it: that one makes its decoder for each, and lastRole's copied every
// message, where the pass makes the strings it gives alone.
func TestSentFieldsReadOnce(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates")
	}
	for _, key := range []string{"messages", "input"} {
		few, many := longSent(key, 2), longSent(key, 300)
		for name, read := range map[string]func([]byte){
			"bodyModel": func(b []byte) { bodyModel(b) },
			"cacheKey":  func(b []byte) { cacheKey(b) },
		} {
			a, b := testenv.AllocsPerRun(5, func() { read(few) }), testenv.AllocsPerRun(5, func() { read(many) })
			if a != b || b > 4 {
				t.Errorf("%s of %s: %.0f allocations for 2 messages, %.0f for 300", name, key, a, b)
			}
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		role := lastRole(many)
		runtime.ReadMemStats(&after)
		if took := after.TotalAlloc - before.TotalAlloc; role != "user" || took > uint64(len(many))/4 {
			t.Errorf("lastRole of %s = %q with %d bytes allocated for a body of %d", key, role, took, len(many))
		}
	}
}

func BenchmarkSentFields(b *testing.B) {
	body := longSent("messages", 220)
	for name, read := range map[string]func([]byte){
		"model":         func(b []byte) { bodyModel(b) },
		"model-decoded": func(b []byte) { decodedModel(b) },
		"key":           func(b []byte) { cacheKey(b) },
		"key-decoded":   func(b []byte) { decodedKey(b) },
		"role":          func(b []byte) { lastRole(b) },
		"role-decoded":  func(b []byte) { lastRoleDecoded(b) },
	} {
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(len(body)))
			b.ReportAllocs()
			for b.Loop() {
				read(body)
			}
		})
	}
}
