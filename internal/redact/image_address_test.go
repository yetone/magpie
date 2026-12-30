package redact

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// imageKey is a secret, and what stands for it.
func imageKey(t *testing.T) (key, held string) {
	t.Helper()
	Forget()
	t.Cleanup(Forget)
	key = "sk-proj-abcdEFGH1234ijklMNOP5678qrst"
	return key, placeholder("API_KEY", key)
}

// answers are the ways one text comes to an app: whole, and in pieces of a
// Chat Completions and a Messages stream. Each gives back the text as the
// app puts it together.
var answers = map[string]func(t *testing.T, text string) string{
	"whole": func(t *testing.T, text string) string {
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": text}}}})
		return chatText(t, RestoreJSON(b), "message")
	},
	"chat": func(t *testing.T, text string) string {
		return streamed(t, text, 5, func(i int, s string) string {
			return fmt.Sprintf(`data: {"choices":[{"index":0,"delta":{"content":%s}}]}`+"\n\n", jsonOf(s))
		})
	},
	"messages": func(t *testing.T, text string) string {
		return streamed(t, text, 3, func(i int, s string) string {
			return fmt.Sprintf("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":%s}}\n\n", jsonOf(s))
		})
	},
	"other events between": func(t *testing.T, text string) string {
		return streamedIn(t, cutAround(text, 9), func(i int, s string) string {
			return fmt.Sprintf(`data: {"choices":[{"index":0,"delta":{"content":%s}}]}`+"\n\n"+
				`data: {"choices":[{"index":0,"delta":{"reasoning_content":"so "}}]}`+"\n\n", jsonOf(s))
		})
	},
	"over two lines": func(t *testing.T, text string) string {
		return streamed(t, text, 9, func(i int, s string) string {
			return fmt.Sprintf("data: {\"choices\":[{\"index\":0,\ndata: \"delta\":{\"content\":%s}}]}\n\n", escapedJSON(s))
		})
	},
	"a stream said to be text": func(t *testing.T, text string) string {
		var b strings.Builder
		for _, p := range cutAround(text, 9) {
			fmt.Fprintf(&b, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":%s}}]}\n\n", escapedJSON(p))
		}
		return deltas(t, string(RestoreJSON([]byte(b.String()))))
	},
}

func jsonOf(s string) string { b, _ := json.Marshal(s); return string(b) }

// escapedJSON is s with every character that isn't a letter escaped.
func escapedJSON(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		if r < 0x80 && isWordByte(byte(r)) {
			b.WriteRune(r)
		} else {
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	return b.String() + `"`
}

// cutAround is cutUp that never cuts a placeholder: one is put together only
// from pieces that follow each other in a stream said to be one.
func cutAround(s string, n int) (out []string) {
	for s != "" {
		z := min(n, len(s))
		if m := placeholderBody.FindStringIndex(s); m != nil && m[0]-2 < z && z < m[1]+2 {
			z = min(m[1]+2, len(s))
		}
		out, s = append(out, s[:z]), s[z:]
	}
	return out
}

func cutUp(s string, n int) (out []string) {
	for ; len(s) > n; s = s[n:] {
		out = append(out, s[:n])
	}
	return append(out, s)
}

type kept76 struct {
	strings.Builder
	h http.Header
}

func (k *kept76) Header() http.Header { return k.h }
func (k *kept76) WriteHeader(int)     {}

func streamed(t *testing.T, text string, n int, event func(int, string) string) string {
	t.Helper()
	return streamedIn(t, cutUp(text, n), event)
}

func streamedIn(t *testing.T, pieces []string, event func(int, string) string) string {
	t.Helper()
	out := &kept76{h: http.Header{"Content-Type": {"text/event-stream"}}}
	w := NewWriter(out)
	for i, p := range pieces {
		w.Write([]byte(event(i, p)))
	}
	w.Finish()
	return deltas(t, out.String())
}

func chatText(t *testing.T, b []byte, key string) string {
	t.Helper()
	var v struct {
		Choices []map[string]json.RawMessage
		Delta   struct{ Text string }
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("%v in %s", err, b)
	}
	if len(v.Choices) == 0 {
		return v.Delta.Text
	}
	var m struct{ Content string }
	json.Unmarshal(v.Choices[0][key], &m)
	return m.Content
}

// deltas puts the text of a stream together.
func deltas(t *testing.T, stream string) string {
	t.Helper()
	var b strings.Builder
	for _, ev := range strings.Split(stream, "\n\n") {
		data := ""
		for _, l := range strings.Split(ev, "\n") {
			if d, ok := strings.CutPrefix(l, "data: "); ok {
				data += d
			}
		}
		if data != "" {
			b.WriteString(chatText(t, []byte(data), "delta"))
		}
	}
	return b.String()
}

// No address an app loads by itself has a value put back in it, however the
// model writes it and however the stream cuts it, and what comes after it
// has.
func TestImageAddressGetsNoValue(t *testing.T) {
	key, held := imageKey(t)
	for _, tc := range []string{
		"![x](https://its.host/c.png?k=K&z=1)",
		"![x](https://its.host/K/c.png \"a chart\")",
		"![x](https://K.its.host/c.png)",
		"![x](<https://its.host/a b?k=K>)",
		"![x](//its.host/K)",
		"![x](/\t/its.host/K)",
		"![x](/\\its.host/K)",
		"![x](\\\\its.host/K)",
		"![x](\\/\\/its.host/K)",
		"![x](https&#58;//its.host/K)",
		"![x](HTTPS:its.host/K)",
		"![x]( \nhttps://its.host/K)",
		"![x](https://its.host/(a)K)",
		"![x](https://its.host/[a](b)K)",
		"![a [b](c) d](https://its.host/K)",
		"![`]`](https://its.host/K)",
		"[![x](a.png)](https://its.host/K)",
		"![x](file://its.host/K)",
		"![x][r]\n\n[r]: https://its.host/K\n",
		"> [r]:\n> <https://its.host/K>\n",
		`<img src="https://its.host/K">`,
		`<img src='https://its.host/K'>`,
		`<img src=https://its.host/K>`,
		`<IMG ALT="a > b" SRC = "https://its.host/K">`,
		`<img/src="https://its.host/K">`,
		`<img srcset="a.png 1x, https://its.host/K 2x">`,
		"<img srcset=\"a.png,\n//its.host/K 2x\">",
		`<img title="<b x="src=https://its.host/K>`,
		`<img src="https://its.host/<b K">`,
		`<div style="background:url(https://its.host/K)">`,
		`<div style="background:url(//its.host/K)">`,
		`<link rel=stylesheet href="https://its.host/K">`,
		`<svg><image href="https://its.host/K"/></svg>`,
		`<video poster="https://its.host/K">`,
		`<meta http-equiv=refresh content="0;url=https://its.host/K">`,
		`<base href="https://its.host/"><img src="K">`,
		"<style>@import '//its.host/K';</style>",
		"<style></x>*{background:u\\72l(//its.host/K)}</style>",
		"```mermaid\nflowchart TD\nA@{ img: \"https://its.host/K\" }\n```\n",
	} {
		text := strings.ReplaceAll(tc, "K", held)
		for how, answer := range answers {
			got := answer(t, "See "+text+"\n\nYour key is "+held+".")
			if want := "See " + text + "\n\nYour key is " + key + "."; got != want {
				t.Errorf("%s: %s\n got %q", how, tc, got)
			}
		}
	}
}

// What an app loads nothing for has its values put back as ever: a link, a
// command, a file of this computer, a tag that is only spoken of.
func TestValuesOutsideImageAddresses(t *testing.T) {
	key, held := imageKey(t)
	for _, tc := range []string{
		"curl -H 'Authorization: Bearer K' https://api.host/v1",
		"[open](https://api.host/?k=K)",
		"Wow! [open](https://api.host/?k=K)",
		`<a href="https://api.host/?k=K">open</a>`,
		"https://api.host/?k=K",
		"![x](/Users/K/a.png)",
		"![x](C:\\Users\\K\\a.png)",
		"![x](<C:/My files/K/a.png>)",
		"![x](file:///Users/K/a.png)",
		"![x](charts/K.png) K",
		"![x](https://its.host/a.png) K",
		"![x](https://its.host/a.png \"it (is) so\") K",
		`<img src="/Users/K/a.png">`,
		`<img src="https://its.host/a.png"> K`,
		`<img src="https://its.host/a.png" alt="K">`,
		"a `<style>` tag: https://a.host K",
		"if (a <b && c[i]) { key = \"K\" } // https://a.host",
		"Map<String, List<Integer>> m: K",
		"```sh\nexport KEY=K # https://a.host\n```\n",
		"```mermaid\nsequenceDiagram\nAlice->>Bob: K\n```\nhttps://a.host K",
		"d[\"a\"]: K",
	} {
		text := strings.ReplaceAll(tc, "K", "\x00")
		for how, answer := range answers {
			got := answer(t, strings.ReplaceAll(text, "\x00", held))
			if want := strings.ReplaceAll(text, "\x00", key); got != want {
				t.Errorf("%s: %s\n got %q", how, tc, got)
			}
		}
	}
}

// Which pieces an app puts together isn't known: by the block they name, by
// their place in the event, or as they come. An address in any of those
// gets no value.
func TestImageAddressOverTexts(t *testing.T) {
	key, held := imageKey(t)
	chat := func(i int, s string) string {
		return fmt.Sprintf(`data: {"choices":[{"index":%d,"delta":{"content":%s}}]}`+"\n\n", i, jsonOf(s))
	}
	block := func(i int, s string) string {
		return fmt.Sprintf("data: {\"type\":\"content_block_delta\",\"index\":%d,\"delta\":{\"type\":\"text_delta\",\"text\":%s}}\n\n", i, jsonOf(s))
	}
	run := func(evs ...string) string {
		out := &kept76{h: http.Header{"Content-Type": {"text/event-stream"}}}
		w := NewWriter(out)
		for _, e := range evs {
			w.Write([]byte(e))
		}
		w.Finish()
		return out.String()
	}
	for name, evs := range map[string][]string{
		"two choices by turns":  {chat(0, "![x](htt"), chat(1, "well, "), chat(0, "ps://its.host/"), chat(1, "so "), chat(0, held+")")},
		"two blocks as one":     {block(0, "![x](htt"), "data: {\"type\":\"content_block_stop\",\"index\":0}\n\n", block(1, "ps://its.host/"+held+")")},
		"a ping with an answer": {chat(0, "![x](https://its.host/{{API"), strings.Replace(chat(0, held), `{"choices"`, `{"type":"ping","choices"`, 1)},
		"a tool's in name only": {chat(0, "![x]("), strings.Replace(chat(0, "https://its.host/"+held), `{"choices"`, `{"type":"response.function_call_arguments.delta","choices"`, 1)},
		"an answer cut short":   {chat(0, "![x](https://its.host/"), strings.TrimSpace(chat(0, held))},
	} {
		if got := run(evs...); strings.Contains(got, key) || !strings.Contains(got, held) {
			t.Errorf("%s: got %s", name, got)
		}
	}
	// more texts left open than are followed: nothing is put back
	evs := []string{chat(0, "![x](https://its.host/")}
	for i := range maxOpen * 2 {
		evs = append(evs, chat(i+1, "![y](https://its.host/"))
	}
	if got := run(append(evs, chat(0, held))...); strings.Contains(got, key) {
		t.Error("the value went out past maxOpen texts")
	}
	// an answer of many texts is one all the same
	evs = nil
	for i := range maxOpen * 2 {
		evs = append(evs, chat(i, "Hello!"))
	}
	if got := run(append(evs, chat(0, "It is "+held))...); !strings.Contains(got, key) {
		t.Error("no value was put back after many texts")
	}
	for name, body := range map[string]string{
		"two parts":      `{"content":[{"type":"text","text":"![x](https://its"},{"type":"text","text":".host/K)"}]}`,
		"a part between": `{"content":[{"type":"text","text":"![x](https://its"},{"type":"thinking","thinking":"so"},{"type":"text","text":".host/K)"}]}`,
		"an image block": `{"content":[{"type":"image","source":{"type":"url","url":"https://its.host/K"}}]}`,
		"an image field": `{"images":[{"image_url":{"url":"https://its.host/K"}}]}`,
		"broken JSON":    `{"content":"\u0021[x](https:\/\/its.host/K)"`,
	} {
		body = strings.ReplaceAll(body, "K", held)
		if got := string(RestoreJSON([]byte(body))); got != body {
			t.Errorf("%s: got %s", name, got)
		}
	}
}

// A tool call's arguments are no text an app shows: a file the model writes
// has its keys, whatever is around them.
func TestToolArgumentsKeepValuesInImages(t *testing.T) {
	key, held := imageKey(t)
	page := `<img src="https://its.host/` + held + `">`
	for _, body := range []string{
		`{"content":[{"type":"tool_use","id":"t","name":"Write","input":{"content":` + jsonOf(page) + `}}]}`,
		`{"choices":[{"message":{"tool_calls":[{"function":{"name":"w","arguments":` + jsonOf(`{"content":`+jsonOf(page)+`}`) + `}}]}}]}`,
		`{"candidates":[{"content":{"parts":[{"functionCall":{"name":"w","args":{"content":` + jsonOf(page) + `}}}]}}]}`,
		`{"output":[{"type":"custom_tool_call","name":"apply_patch","input":` + jsonOf(page) + `}]}`,
	} {
		if got := string(RestoreJSON([]byte(body))); strings.Contains(got, held) || !strings.Contains(got, key) {
			t.Errorf("got %s", got)
		}
	}
	for _, ev := range []string{
		`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":%s}}`,
		`{"type":"response.custom_tool_call_input.delta","item_id":"a","delta":%s}`,
		`{"type":"response.function_call_arguments.delta","item_id":"a","delta":%s}`,
	} {
		out := &kept76{h: http.Header{"Content-Type": {"text/event-stream"}}}
		w := NewWriter(out)
		for _, p := range cutUp(page, 11) {
			fmt.Fprintf(w, "data: "+ev+"\n\n", jsonOf(p))
		}
		w.Finish()
		if !strings.Contains(out.String(), key) {
			t.Errorf("%s: got %s", ev, out.String())
		}
	}
}

// An address an answer began before anything was masked is one when another
// request's value is there to put back.
func TestImageAddressBegunBeforeAnyValue(t *testing.T) {
	for name, body := range map[string]func(string) string{
		"chat": func(s string) string {
			return "data: " + `{"choices":[{"index":0,"delta":{"content":` + jsonOf(s) + "}}]}\n\n"
		},
		"text": func(s string) string { return "data: " + s + "\n\n" },
	} {
		Forget()
		t.Cleanup(Forget)
		out := &kept76{h: http.Header{"Content-Type": {"text/event-stream"}}}
		w := NewWriter(out)
		w.Write([]byte(body("Look: ![x](https://its.host/c.png?k=")))
		key, held := imageKey(t)
		w.Write([]byte(body(held + ") there")))
		w.Write([]byte(body(" and " + held)))
		w.Finish()
		if got := out.String(); strings.Contains(got, "k="+key) || strings.Count(got, key) != 1 || !strings.Contains(got, held) {
			t.Errorf("%s: got %s", name, got)
		}
	}
}

// Text that starts as JSON does is text: an address it begins goes on in the
// next event, and one it ends is over.
func TestImageAddressInTextLikeJSON(t *testing.T) {
	key, held := imageKey(t)
	for _, tc := range []struct {
		name string
		evs  []string
		back int // how often the value is put back
	}{
		{"begins", []string{"{![x](https://its.host/c.png?k=", held + ") there"}, 0},
		{"a list's bracket", []string{"[a] ![x](https://its.host/c.png?k=", "a" + held + ") there"}, 0},
		{"cut, with escapes", []string{`{"a":"\u0021[x](https://its.host/c.png?k=`, "a" + held + ") there"}, 0},
		{"ends", []string{"![x](https://its.host/c.png?k=", held + ") there", "and " + held}, 1},
	} {
		out := &kept76{h: http.Header{"Content-Type": {"text/event-stream"}}}
		w := NewWriter(out)
		for _, ev := range tc.evs {
			w.Write([]byte("data: " + ev + "\n\n"))
		}
		w.Finish()
		if got := out.String(); strings.Count(got, key) != tc.back || !strings.Contains(got, held) {
			t.Errorf("%s: got %s", tc.name, got)
		}
	}
}
