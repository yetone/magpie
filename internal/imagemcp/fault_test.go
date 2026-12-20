package imagemcp

import (
	"strings"
	"testing"
)

// A drawing that faults ends with the fault as its error: the server, and
// the app it may run in (Serve), go on.
func TestJobFaultIsItsError(t *testing.T) {
	s := &server{agent: "x", pending: map[string]chan rpc{}}
	j := s.start("generate_image", func(*job) (string, error) { panic("boom") })
	<-j.done
	if j.err == nil || !strings.Contains(j.err.Error(), "magpie: boom") {
		t.Fatalf("the job ended with %v", j.err)
	}
	s.running.Wait()
}
