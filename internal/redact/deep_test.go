package redact

import (
	"runtime/debug"
	"strings"
	"testing"
	"time"
)

// A body or a reply nested deeper than any reader of JSON goes into ends
// nothing: a walk that followed it down would overflow the stack, which
// ends the whole process and can't be recovered from. It is no JSON then,
// so it is masked, scrubbed and put back as text.
func TestDeepJSONEndsNothing(t *testing.T) {
	// the default, 1 GB, takes 30 MB of "[" to overflow; this is as good
	was := debug.SetMaxStack(16 << 20)
	defer debug.SetMaxStack(was)
	const n = 400_000
	secret := "sk-ant-api03-" + strings.Repeat("Ab3x", 20)
	held, hits := Mask("key "+secret, Options{Secrets: true})
	if hits != 1 || strings.Contains(held, secret) {
		t.Fatalf("nothing masked in %q", held)
	}
	for name, open := range map[string]string{"array": "[", "object": `{"a":`, "content": `{"content":[`} {
		deep := strings.Repeat(open, n)
		body := deep + `"key ` + secret + `"`
		t.Run(name, func(t *testing.T) {
			got, hits := MaskJSON([]byte(body), Options{Secrets: true})
			if hits == 0 || strings.Contains(string(got), secret) {
				t.Errorf("a deep body went on unmasked, %d hits", hits)
			}
			if strings.Contains(string(ScrubJSON([]byte(body))), secret) {
				t.Error("a deep body was kept with its key")
			}
			if got := Images([]byte(deep + `"data:image/png;base64,iVBORw0KGgo="`)); len(got) > 0 {
				t.Errorf("%d images read in what is no JSON", len(got))
			}
			reply := deep + `"` + held + `"`
			if got := RestoreJSON([]byte(reply)); !strings.HasSuffix(string(got), `"key `+secret+`"`) {
				t.Errorf("a deep reply's value wasn't put back: …%q", got[len(got)-min(len(got), 60):])
			}
			if got := answerOf("application/json", reply, false); !strings.HasSuffix(got, `"key `+secret+`"`) {
				t.Errorf("a deep answer's value wasn't put back: …%q", got[len(got)-min(len(got), 60):])
			}
			if got := answerOf("text/event-stream", "data: "+reply+"\n\ndata: {\"text\":\""+held+"\"}\n\n", false); !strings.HasSuffix(got, "\"key "+secret+"\"}\n\n") {
				t.Errorf("the event after a deep one didn't get its value: …%q", got[len(got)-min(len(got), 80):])
			}
		})
	}
}

// What is nested deep, though no deeper than JSON is read, is walked as
// any body is: its strings are masked and put back one by one.
func TestDeepJSONStillWalked(t *testing.T) {
	const n = maxScanDepth - 2
	secret := "sk-ant-api03-" + strings.Repeat("Cd4y", 20)
	body := strings.Repeat("[", n) + `"key ` + secret + `"` + strings.Repeat("]", n)
	got, hits := MaskJSON([]byte(body), Options{Secrets: true})
	if hits == 0 || strings.Contains(string(got), secret) {
		t.Fatalf("not masked, %d hits", hits)
	}
	if back := RestoreJSON(got); string(back) != body {
		t.Errorf("not put back: %d bytes of %d", len(back), len(body))
	}
}

// How long a body takes to mask goes by its length, not by how deep what
// is in it sits: each object was read once for every one above it, so
// these took seconds each.
func TestDeepJSONTakesNoTime(t *testing.T) {
	const n = maxScanDepth/2 - 10
	most := 500 * time.Millisecond
	if raceOn {
		most = 10 * time.Second // a quarter of a second on a quiet machine
	}
	in := `{"type":"tool_use","input":{"to":"alice@nightjar.io"}},[0` + strings.Repeat(",0", 100_000) + `]`
	for name, c := range map[string][2]string{
		"alone":          {`{"k":[`, `]}`},
		"before another": {`{"k":[`, `],"b":{"c":[]}}`},
		"after another":  {`{"b":{"c":[]},"k":[`, `]}`},
	} {
		body := []byte(`{"messages":[` + strings.Repeat(c[0], n) + in + strings.Repeat(c[1], n) + `]}`)
		took := most
		for try := 0; try < 3 && took >= most; try++ {
			Forget()
			at := time.Now()
			got, hits := MaskJSON(body, Options{Personal: true})
			took = time.Since(at)
			if hits == 0 || strings.Contains(string(got), "alice@nightjar.io") {
				t.Fatalf("%s: the address wasn't masked", name)
			}
		}
		if took >= most {
			t.Errorf("%s: %d KB took %v to mask", name, len(body)>>10, took)
		} else {
			t.Logf("%s: %d KB in %v", name, len(body)>>10, took)
		}
	}
}
