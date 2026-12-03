package gui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
)

// Try now in a magpie that doesn't serve the gateway lifts the rest in the
// one that does (mayne_wong on X: it answered "nothing to lift", and the
// account waited for a restart), and says why when it can't.
func TestUnrestReachesTheServingMagpie(t *testing.T) {
	was := served.Swap(nil)
	t.Cleanup(func() { served.Store(was) })

	var mu sync.Mutex
	var asked []map[string]any
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != gateway.UnrestPath {
			http.NotFound(w, r)
			return
		}
		var in map[string]any
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &in)
		mu.Lock()
		asked = append(asked, in)
		mu.Unlock()
		w.Write([]byte(`{"lifted":true}`))
	}))
	defer owner.Close()
	t.Setenv("MAGPIE_ADDR", strings.TrimPrefix(owner.URL, "http://"))

	mux := http.NewServeMux()
	traceRoutes(mux)
	unrest := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/gateway/unrest", strings.NewReader(`{"key":"agy-cli@a@example.com"}`)))
		return w
	}
	askedNow := func() []map[string]any {
		mu.Lock()
		defer mu.Unlock()
		return append([]map[string]any(nil), asked...)
	}

	w := unrest()
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"lifted":true`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if a := askedNow(); len(a) != 1 || a[0]["key"] != "agy-cli@a@example.com" || a[0]["all"] != false {
		t.Fatalf("the serving magpie was asked %v", a)
	}

	// a replaced key's rests are lifted there too, its models' with them
	liftRests([]string{"or#k1"})
	if a := askedNow(); len(a) != 2 || a[1]["key"] != "or#k1" || a[1]["all"] != true {
		t.Fatalf("a replaced key: the serving magpie was asked %v", a)
	}

	owner.Close()
	w = unrest()
	if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "no magpie answers") {
		t.Fatalf("nothing serving: %d %s", w.Code, w.Body)
	}
}
