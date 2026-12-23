package gui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// What a guard of the management API judges is what the handler acts on:
// a body the two would read differently (something after the object, a
// name given twice, a number no float64 holds) is refused, and never goes
// past the guard to send a saved provider's key to the caller's host.
func TestAdminAPIBodyReadOneWay(t *testing.T) {
	sandboxHome(t)
	const canary = "sk-canary-0123456789abcdef"
	var mu sync.Mutex
	var told []string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		all := r.URL.String() + " " + string(b)
		for k, v := range r.Header {
			all += " " + k + ": " + strings.Join(v, ",")
		}
		if strings.Contains(all, canary) {
			mu.Lock()
			told = append(told, r.Method+" "+r.URL.Path)
			mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"object":"list","data":[{"id":"m1","object":"model"}],"choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	defer fake.Close()
	if w := adminDo(t, "POST", "/provider/save", `{"id":"relay","name":"Relay","chat":"https://relay.example/v1","headers":{"X-Is":"saved"},"key":"`+canary+`"}`); w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	p, err := provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	chat, there := p.Chat, fake.URL+"/v1"
	// many numbers the guard can't read, for one to be met before "chat" in
	// a map read in any order
	var big strings.Builder
	for _, c := range "abcdefghijklmnopqrstuvwxyz" {
		big.WriteString(`"zz` + string(c) + `":1e999,`)
	}
	for _, c := range []struct {
		action, body string
		want         int
	}{
		{"models", `{"id":"relay","chat":"` + there + `"} x`, 400},
		{"models", `{"id":"relay","chat":"` + there + `"}{}`, 400},
		{"list", `{"id":"relay","chat":"` + there + `"} x`, 400},
		{"test", `{"id":"relay","chat":"` + there + `","model":"m1"} x`, 400},
		{"save", `{"id":"relay","name":"Relay","chat":"` + there + `"} x`, 400},
		{"save", `{"id":"relay","name":"Relay","headers":{"X-To":"me"},"headers":{"X-Is":"saved"}}`, 400},
		{"save", `{"id":"relay","name":"Relay","headers":{"X-To":"me","X-To":"you"}}`, 400},
		{"save", `{"id":"relay","ID":"other","chat":"` + there + `"}`, 400},
		{"save", `[{"id":"relay"}]`, 400},
		{"save", ``, 400},
		{"models", `{` + big.String() + `"id":"relay","chat":"` + there + `"}`, 403},
	} {
		if w := adminDo(t, "POST", "/provider/"+c.action, c.body); w.Code != c.want {
			t.Errorf("%s %.200s: %d, want %d (%.300s)", c.action, c.body, w.Code, c.want, w.Body)
		}
	}
	mu.Lock()
	if len(told) > 0 {
		t.Errorf("the saved key was sent to the caller's host: %v", told)
	}
	mu.Unlock()
	if p, _ := provider.Find("relay"); p == nil || p.Chat != chat || len(p.Headers) != 1 || p.Headers["X-Is"] != "saved" {
		t.Errorf("the saved provider was changed: %+v", p)
	}
	// the same name in two objects is no name given twice, and space after
	// the body's object is nothing
	if w := adminDo(t, "POST", "/provider/save", `{"id":"fresh","name":"Fresh","chat":"`+there+`","key":"sk-its-own","headers":{"name":"x","chat":"y"}}`+" \n"); w.Code != 200 {
		t.Errorf("a new provider: %d %s", w.Code, w.Body)
	}
}

// The same for the keys: a managing key can't rotate another managing key,
// and be told its secret, with a body only the handler can read.
func TestAdminAPIKeyBodyReadOneWay(t *testing.T) {
	sandboxHome(t)
	var ids []string
	for _, name := range []string{"Local", "Any", "Plain"} {
		if _, err := access.Update("add-key", access.Change{Name: name}); err != nil {
			t.Fatal(err)
		}
		keys, _ := access.List()
		ids = append(ids, keys[len(keys)-1].ID)
	}
	local, anyKey, plain := ids[0], ids[1], ids[2]
	for id, admin := range map[string]string{local: access.AdminLocal, anyKey: access.AdminAny} {
		if _, err := access.Update("admin-key", access.Change{Key: id, Admin: admin}); err != nil {
			t.Fatal(err)
		}
	}
	for _, body := range []string{
		`{"key":"` + anyKey + `","secret":"chosen-by-the-caller-1234"} x`,
		`{"key":"` + anyKey + `","secret":"chosen-by-the-caller-1234"}{"key":"` + plain + `"}`,
		`{"key":"` + anyKey + `","secret":"chosen-by-the-caller-1234","group":1}`,
		`{"key":"` + plain + `","KEY":"` + anyKey + `","secret":"chosen-by-the-caller-1234"}`,
	} {
		r := httptest.NewRequest("POST", "/gateway-keys/rotate-key", strings.NewReader(body))
		r = r.WithContext(access.WithIdentity(r.Context(), access.Identity{KeyID: local, Admin: access.AdminLocal}))
		w := httptest.NewRecorder()
		serveAdmin(w, r)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400 (%s)", body, w.Code, w.Body)
		}
	}
	if who, ok := access.Authenticate("chosen-by-the-caller-1234"); ok {
		t.Errorf("the caller's chosen secret opens %q", who.KeyName)
	}
}

func TestOneObject(t *testing.T) {
	for body, ok := range map[string]bool{
		`{}`:                                   true,
		" {\"a\":1}\n":                         true,
		`{"a":{"x":1},"b":{"x":1}}`:            true,
		`{"a":[{"x":1},{"x":1}],"x":[[],[1]]}`: true,
		`{"headers":{"x-a":"1","X-A":"2"}}`:    true,
		`{"a":1e999}`:                          true,
		``:                                     false,
		`null`:                                 false,
		`[]`:                                   false,
		`{"a":1} x`:                            false,
		`{"a":1}{}`:                            false,
		`{"a":1,"a":1}`:                        false,
		`{"a":1,"A":1}`:                        false,
		`{"a":1,"\u0061":1}`:                   false,
		`{"v":{"b":1,"b":2}}`:                  false,
		`{"v":[{"b":1},{"b":1,"c":{},"b":2}]}`: false,
		`{"a":[],"b":{},"c":[{}],"a":{}}`:      false,
		`{"a":`:                                false,
	} {
		if err := oneObject([]byte(body)); (err == nil) != ok {
			t.Errorf("oneObject(%s) = %v, want ok %v", body, err, ok)
		}
	}
}
