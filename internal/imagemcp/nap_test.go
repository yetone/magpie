package imagemcp

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
)

// ask has s handle one message and gives back what it answered.
func ask(t *testing.T, s *server, out *strings.Builder, line string) string {
	t.Helper()
	out.Reset()
	if err := s.serve(strings.NewReader(line + "\n")); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(30 * time.Second); s.busy.Load() != 0; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("still busy")
		}
	}
	return out.String()
}

// What a server knew before a nap it knows after one: whose calls it
// makes, where images go, what was made by which id, and no id twice.
func TestNapKeepsWhatTheServerKnows(t *testing.T) {
	t.Setenv("MAGPIE_GATEWAY", "http://127.0.0.1:1")
	var out strings.Builder
	s := newServer(&out, "/work")
	ask(t, s, &out, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"capabilities":{"roots":{}},"clientInfo":{"name":"Some Agent","version":"2"}}}`)
	s.nextCall = 3
	made := s.start(tool, func(j *job) (string, error) { j.model = "p/m"; return "Saved /work/a.png", nil })
	failed := s.start(videoTool, func(*job) (string, error) { return "", errors.New("") })
	<-made.done
	<-failed.done
	for s.busy.Load() != 0 {
		time.Sleep(time.Millisecond)
	}
	text, ok := s.Keep()
	if !ok || strings.ContainsRune(text, 0) {
		t.Fatalf("keeps %q, %v", text, ok)
	}

	woken := newServer(&out, "")
	woken.Restore(text)
	if woken.agent != s.agent || !strings.HasPrefix(woken.agent, "Some-Agent/2 ") || !woken.roots || woken.wd != "/work" || woken.nextCall != 3 {
		t.Errorf("woke as %q, roots %v, in %q, %d asked", woken.agent, woken.roots, woken.wd, woken.nextCall)
	}
	result := func(id string) string {
		return ask(t, woken, &out, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"`+resultTool+`","arguments":{"id":"`+id+`"}}}`)
	}
	if got := result(made.id); !strings.Contains(got, "Saved /work/a.png") || strings.Contains(got, "isError") {
		t.Errorf("what was made: %s", got)
	}
	if got := result(failed.id); !strings.Contains(got, `"isError":true`) {
		t.Errorf("what failed: %s", got)
	}
	if j := woken.jobs[made.id]; j.model != "p/m" || j.tool != tool || !j.started.Equal(made.started) {
		t.Errorf("the job is %+v", j)
	}
	next := woken.start(tool, func(*job) (string, error) { return "", nil })
	<-next.done
	if next.id == made.id || next.id == failed.id {
		t.Errorf("the id %s again", next.id)
	}
	// and once more: a nap after a nap loses nothing
	if again, _ := woken.Keep(); !strings.Contains(again, made.id) {
		t.Errorf("the second nap keeps %q", again)
	}
}

func TestNoNapWhileAnythingIsUnderWay(t *testing.T) {
	var out strings.Builder
	s := newServer(&out, "")
	if _, ok := s.Keep(); !ok {
		t.Fatal("an idle server stays up")
	}
	hold := make(chan struct{})
	j := s.start(tool, func(*job) (string, error) { <-hold; return strings.Repeat("x", keptMost), nil })
	if _, ok := s.Keep(); ok {
		t.Error("it naps while an image is being made")
	}
	close(hold)
	<-j.done
	for s.busy.Load() != 0 {
		time.Sleep(time.Millisecond)
	}
	if _, ok := s.Keep(); ok {
		t.Error("it naps with more to keep than goes along")
	}

	// a call waiting for the agent's roots
	r, w := io.Pipe()
	asked := make(chan string, 9)
	s = newServer(lines(asked), t.TempDir())
	up := httptest.NewServer(http.NotFoundHandler()) // no picture, and not the computer's own magpie (#12153)
	defer up.Close()
	s.gateway = up.URL
	done := make(chan error, 1)
	go func() { done <- s.serve(r) }()
	io.WriteString(w, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"capabilities":{"roots":{}}}}`+"\n")
	<-asked
	io.WriteString(w, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"`+tool+`","arguments":{"prompt":"a","path":"b.png"}}}`+"\n")
	if q := <-asked; !strings.Contains(q, "roots/list") {
		t.Fatalf("it asked %s", q)
	}
	if _, ok := s.Keep(); ok {
		t.Error("it naps while a call waits for the roots")
	}
	io.WriteString(w, `{"jsonrpc":"2.0","id":"magpie-roots-1","result":{"roots":[]}}`+"\n")
	w.Close()
	<-done
	for s.busy.Load() != 0 { // the call itself, and its report
		time.Sleep(time.Millisecond)
	}
}

// The report of a call is on its way for a moment after the answer: a nap
// then would lose it.
func TestNoNapBeforeItReported(t *testing.T) {
	came, hold := make(chan struct{}), make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(came)
		<-hold
	}))
	defer up.Close()
	s := newServer(io.Discard, "")
	s.gateway = up.URL
	s.report(gateway.MCPCalled{})
	<-came
	_, naps := s.Keep()
	close(hold)
	s.running.Wait()
	if naps {
		t.Error("it naps with a report on its way")
	}
	for s.busy.Load() != 0 {
		time.Sleep(time.Millisecond)
	}
	if _, ok := s.Keep(); !ok {
		t.Error("it stays up once all is reported")
	}
}

type lines chan string

func (l lines) Write(b []byte) (int, error) { l <- string(b); return len(b), nil }

func TestRestoreLeavesWhatItCantRead(t *testing.T) {
	s := newServer(io.Discard, "/work")
	want := s.agent
	for _, text := range []string{"", "{", `{"agent":1}`, `[]`} {
		if s.Restore(text); s.agent != want || s.wd != "/work" {
			t.Errorf("%q: %q in %q", text, s.agent, s.wd)
		}
	}
	// a note of a later magpie, with more in it
	s.Restore(`{"agent":"a","dir":"/b","more":{"x":1}}`)
	if s.agent != "a" || s.wd != "/b" {
		t.Errorf("%q in %q", s.agent, s.wd)
	}
	var k kept
	if text, _ := s.Keep(); json.Unmarshal([]byte(text), &k) != nil || k.Agent != "a" {
		t.Errorf("keeps %q", text)
	}
}
