package browsermcp

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/mcprelay"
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
	b := &mcprelay.Bridge{Base: srv.URL, Path: "/x", Key: agent.ClientKeyAt, Ask: askWith(&http.Client{Timeout: time.Minute}), Out: &out}
	b.Header = func(func(name, value string)) {
		n++
		if n == 1 {
			panic("boom")
		}
	}
	in := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n"
	if err := mcprelay.Relay(strings.NewReader(in), b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"id":1`) || !strings.Contains(out.String(), "magpie: boom") {
		t.Fatalf("the faulted call was answered %q", out.String())
	}
	out.Reset()
	if err := mcprelay.Relay(strings.NewReader(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`+"\n"), b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"id":2`) || strings.Contains(out.String(), "error") {
		t.Fatalf("the next call was answered %q", out.String())
	}
}
