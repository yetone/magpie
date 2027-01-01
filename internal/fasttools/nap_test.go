package fasttools

import (
	"encoding/json"
	"io"
	"testing"
	"time"
)

// answers hands over what the server writes, a line at a time.
type answers chan string

func (a answers) Write(b []byte) (int, error) { a <- string(b); return len(b), nil }

// The server may nap between calls, never with one under way: its answer
// would be lost.
func TestNoNapDuringACall(t *testing.T) {
	r, w := io.Pipe()
	said := make(answers)
	s := &server{enc: json.NewEncoder(said)}
	done := make(chan error, 1)
	go func() { done <- s.serve(r) }()
	if _, ok := s.Keep(); !ok {
		t.Error("it stays up though nothing was asked")
	}
	// the answer waits for its reader, so the call is under way until then
	io.WriteString(w, `{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n")
	io.WriteString(w, "\n") // the line before it has been taken up
	if _, ok := s.Keep(); ok {
		t.Error("it naps with a call under way")
	}
	<-said
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(time.Millisecond) {
		if _, ok := s.Keep(); ok {
			break
		}
		if time.Now().After(end) {
			t.Fatal("it stays up after the answer")
		}
	}
	w.Close()
	if err := <-done; err != nil {
		t.Error(err)
	}
}
