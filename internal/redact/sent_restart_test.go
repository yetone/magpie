package redact

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// restartRedact is magpie started again on the files under dir: nothing
// masked or sent is in memory, the key and what was sent are read from
// disk, as the gateway sets them (SetKeyPath, SetSentPath).
func restartRedact(t *testing.T, dir string) {
	t.Helper()
	FlushSent() // as the gateway ends
	Forget()
	mu.Lock()
	keyOf, keyPath = nil, filepath.Join(dir, "redact.key")
	mu.Unlock()
	SetSentPath("")
	SetSentPath(filepath.Join(dir, "redact-sent"))
}

// A conversation going on after magpie started again (an update) goes
// with its earlier turns' bytes, so the vendor's cache of it is read:
// a value a rule found in a later turn's tool output stays as written in
// the system prompt that went with it, and a value known from another
// conversation stays masked where it went masked. In memory only, the
// first request after an update masked every earlier text afresh
// (unscientific-9 on Discord: ~640 tokens read from the cache). Each
// protocol's body shape: Messages, Chat Completions, Responses, Gemini.
func TestSentMaskingOutlivesARestart(t *testing.T) {
	dir := t.TempDir()
	mu.Lock()
	oldKey, oldPath := keyOf, keyPath
	mu.Unlock()
	t.Cleanup(func() {
		FlushSent()
		SetSentPath("")
		Forget()
		mu.Lock()
		keyOf, keyPath = oldKey, oldPath
		mu.Unlock()
	})
	restartRedact(t, dir)
	const secret = "Wm6cacheCc29qy"
	// known from another conversation before this one began
	const other = "Xy7knownAcross42"
	sys := "You are an agent. Staging deploys with " + secret + " for now, production with " + other + "."
	shapes := []struct {
		name string
		body func(outs []string) string
	}{
		{"messages", func(outs []string) string {
			var m []string
			for i, o := range outs {
				m = append(m, `{"role":"assistant","content":[{"type":"tool_use","id":"t`+string(rune('a'+i))+`","name":"bash","input":{"cmd":"cat .env"}}]}`,
					`{"role":"user","content":[{"type":"tool_result","tool_use_id":"t`+string(rune('a'+i))+`","content":"`+o+`"}]}`)
			}
			// Claude Code's order: the system after the messages
			return `{"model":"m","messages":[{"role":"user","content":"read it"},` + strings.Join(m, ",") + `],"system":"` + sys + `"}`
		}},
		{"chat", func(outs []string) string {
			var m []string
			for i, o := range outs {
				m = append(m, `{"role":"tool","tool_call_id":"c`+string(rune('a'+i))+`","content":"`+o+`"}`)
			}
			return `{"model":"m","messages":[{"role":"system","content":"` + sys + `"},{"role":"user","content":"read it"},` + strings.Join(m, ",") + `]}`
		}},
		{"responses", func(outs []string) string {
			var m []string
			for i, o := range outs {
				m = append(m, `{"type":"function_call_output","call_id":"c`+string(rune('a'+i))+`","output":"`+o+`"}`)
			}
			return `{"model":"m","instructions":"` + sys + `","input":[{"role":"user","content":[{"type":"input_text","text":"read it"}]},` + strings.Join(m, ",") + `]}`
		}},
		{"gemini", func(outs []string) string {
			var m []string
			for _, o := range outs {
				m = append(m, `{"role":"user","parts":[{"functionResponse":{"name":"bash","response":{"output":"`+o+`"}}}]}`)
			}
			return `{"systemInstruction":{"parts":[{"text":"` + sys + `"}]},"contents":[{"role":"user","parts":[{"text":"read it"}]},` + strings.Join(m, ",") + `]}`
		}},
	}
	for _, c := range shapes {
		o := Options{Secrets: true, Personal: true, Route: "relay-" + c.name}
		MaskJSON([]byte(`{"messages":[{"role":"user","content":"DB_PASSWORD=`+other+`"}]}`), Options{Secrets: true, Personal: true, Route: "elsewhere"})
		outs := []string{"PORT=8080", "DB_PASSWORD=" + secret, "PORT=8081"}
		MaskJSON([]byte(c.body(outs[:1])), o)
		MaskJSON([]byte(c.body(outs[:2])), o)
		last, _ := MaskJSON([]byte(c.body(outs)), o)
		if strings.Contains(string(last), other) {
			t.Fatalf("%s: a value known before went out: %s", c.name, last)
		}
		restartRedact(t, dir)
		now, _ := MaskJSON([]byte(c.body(append(outs, "PORT=1"))), o)
		if c.name == "messages" {
			// the system last: all of it but the new turn goes as it went
			i := strings.Index(string(last), `],"system"`)
			j := strings.Index(string(now), `],"system"`)
			if i < 0 || j < 0 || string(last[i:]) != string(now[j:]) || !strings.HasPrefix(string(now), string(last[:i])) {
				t.Errorf("%s: after the restart the conversation changed:\n%s\nwas\n%s", c.name, now, last)
			}
		} else {
			// everything up to the third turn's tool output goes as it went
			cut := strings.LastIndex(string(last), "PORT=8081")
			if cut < 0 || len(now) < cut || string(now[:cut]) != string(last[:cut]) {
				t.Errorf("%s: after the restart the prefix changed:\n%s\nwas\n%s", c.name, now, last)
			}
		}
		if strings.Count(string(now), "DB_PASSWORD="+secret) != 0 || strings.Contains(string(now), other) {
			t.Errorf("%s: a value went out where it was masked: %s", c.name, now)
		}
		restartRedact(t, dir)
	}

	// what is on disk holds nothing of a value
	b, err := os.ReadFile(filepath.Join(dir, "redact-sent"))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{secret, other, "Staging", "relay"} {
		if strings.Contains(string(b), v) {
			t.Errorf("redact-sent holds %q", v)
		}
	}
}

// A file cut short or not one of ours is not read: what it held is
// unknown, and the texts are masked as with nothing remembered.
func TestSentFileCutShortIsNotRead(t *testing.T) {
	m := map[sentKey][]span{{1}: {{start: 3, end: 9, kind: "SECRET", by: ByRule}}, {2}: nil}
	b := encodeSent(m)
	got, err := decodeSpans(b)
	if err != nil || len(got) != 2 || len(got[sentKey{1}]) != 1 || got[sentKey{1}][0].kind != "SECRET" {
		t.Fatalf("whole: %v %v", got, err)
	}
	for n := len(sentMagic); n < len(b); n++ {
		if got, err := decodeSpans(b[:n]); err == nil {
			t.Fatalf("cut at %d of %d read as %v", n, len(b), got)
		}
	}
	if _, err := decodeSpans(append(b, 0)); err == nil {
		t.Error("a file with more after it was read")
	}
	if _, err := decodeSpans([]byte("{}")); err == nil {
		t.Error("another file was read")
	}
}

// A change of where what was sent is kept stops the save waiting for the
// old place, and writes nothing there after. Left armed, the timer an
// earlier test's gateway set fired inside a later test and wrote
// redact-sent into a folder that test's cleanup was removing (#9474,
// #9506; the stack named sentChanged.func1 -> FlushSent). What was
// waiting goes with the next write, to the new place.
func TestSentPathChangeStopsTheOldSave(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	mu.Lock()
	oldKey, oldPath := keyOf, keyPath
	mu.Unlock()
	t.Cleanup(func() {
		FlushSent()
		SetSentPath("")
		Forget()
		mu.Lock()
		keyOf, keyPath = oldKey, oldPath
		mu.Unlock()
	})
	restartRedact(t, a)
	MaskJSON([]byte(`{"messages":[{"role":"user","content":"DB_PASSWORD=Wm6cacheCc29qy"}]}`), Options{Secrets: true, Personal: true, Route: "a"})
	sentFile.Lock()
	armed := sentFile.timer != nil
	sentFile.Unlock()
	if !armed {
		t.Fatal("masking armed no save")
	}

	SetSentPath(filepath.Join(b, "redact-sent"))
	sentFile.Lock()
	armed = sentFile.timer != nil
	sentFile.Unlock()
	if armed {
		t.Error("the old path's save is still armed after the path changed")
	}
	if _, err := os.Stat(filepath.Join(a, "redact-sent")); err == nil {
		t.Error("a's file was written after the path left it")
	}
	FlushSent()
	if _, err := os.Stat(filepath.Join(b, "redact-sent")); err != nil {
		t.Errorf("what was waiting never reached the new path: %v", err)
	}
}

// A save whose timer has fired, and which waits for a write under way as
// the path changes, writes nothing to the new path: stopping its timer
// doesn't reach it any more. The new path here is a later test's folder,
// or the config folder of a gateway that has saved nothing yet.
func TestSentPathChangeDropsASaveThatFired(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	mu.Lock()
	oldKey, oldPath := keyOf, keyPath
	mu.Unlock()
	t.Cleanup(func() {
		FlushSent()
		SetSentPath("")
		Forget()
		mu.Lock()
		keyOf, keyPath = oldKey, oldPath
		mu.Unlock()
	})
	restartRedact(t, a)
	MaskJSON([]byte(`{"messages":[{"role":"user","content":"DB_PASSWORD=Wm6cacheCc29qy"}]}`), Options{Secrets: true, Personal: true, Route: "a"})

	// a write under way: the change of path waits for it first, then the
	// timer that fires, and a mutex lets its waiters in in that order
	sentSaving.Lock()
	moved := make(chan struct{})
	go func() { SetSentPath(filepath.Join(b, "redact-sent")); close(moved) }()
	untilStacks(t, "the change of path to wait", func(s string) bool {
		return strings.Contains(s, "redact.SetSentPath(") && strings.Contains(s, "[sync.Mutex.Lock")
	}, true)
	sentFile.Lock()
	if sentFile.timer == nil {
		sentFile.Unlock()
		sentSaving.Unlock()
		t.Fatal("masking armed no save")
	}
	sentFile.timer.Reset(0)
	sentFile.Unlock()
	saving := func(s string) bool { return strings.Contains(s, "redact.sentChanged.func") }
	untilStacks(t, "the save to wait", func(s string) bool { return saving(s) && strings.Contains(s, "[sync.Mutex.Lock") }, true)
	sentSaving.Unlock()
	<-moved
	untilStacks(t, "the save to end", saving, false)
	if _, err := os.Stat(filepath.Join(b, "redact-sent")); err == nil {
		t.Error("the old path's save wrote to the new path")
	}
	FlushSent()
	if _, err := os.Stat(filepath.Join(b, "redact-sent")); err != nil {
		t.Errorf("what was waiting never reached the new path: %v", err)
	}
}

// untilStacks waits until a goroutine whose stack is one is there, or,
// with there false, until none is.
func untilStacks(t *testing.T, what string, one func(string) bool, there bool) {
	t.Helper()
	buf := make([]byte, 1<<20)
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(time.Millisecond) {
		all := strings.Split(string(buf[:runtime.Stack(buf, true)]), "\n\n")
		if slices.ContainsFunc(all, one) == there {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("waited 20s for %s", what)
		}
	}
}
