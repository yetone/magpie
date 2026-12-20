package browsermcp

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A call that faults is answered with the fault, and the relay goes on
// to the next: it may run in magpie's own process (Serve), where a fault
// would end the app.
func TestRelayAnswersAFault(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"jsonrpc":"2.0","id":2,"result":{}}`))
	}))
	defer srv.Close()
	n := 0
	var out bytes.Buffer
	b := &bridge{base: srv.URL, path: "/x", client: &http.Client{Timeout: time.Minute}, out: &out}
	b.header = func(http.Header) {
		n++
		if n == 1 {
			panic("boom")
		}
	}
	in := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n"
	if err := relay(strings.NewReader(in), b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"id":1`) || !strings.Contains(out.String(), "magpie: boom") {
		t.Fatalf("the faulted call was answered %q", out.String())
	}
	out.Reset()
	if err := relay(strings.NewReader(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`+"\n"), b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"id":2`) || strings.Contains(out.String(), "error") {
		t.Fatalf("the next call was answered %q", out.String())
	}
}
