package gui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Creating a provider (custom or preset) with a single API key keeps the
// optional keyName entered beside it; pasting multiple keys or leaving the
// key blank drops keyName, and editing the provider later without changing
// the key preserves the saved keyName (marovole on X).
func TestProviderSaveKeyName(t *testing.T) {
	sandboxHome(t)

	mux := http.NewServeMux()
	providerRoutes(mux, nil)

	post := func(path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("POST %s: %d %s", path, w.Code, w.Body.String())
		}
		return w
	}

	// 1. Custom provider with first-key note.
	post("/api/provider/save", `{"id":"relay","name":"Relay","chat":"http://127.0.0.1:1/v1","key":"sk-first","keyName":"  Personal  ","models":["m1"],"new":true}`)
	p, err := provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	if p.KeyName != "Personal" {
		t.Fatalf("custom keyName = %q, want Personal", p.KeyName)
	}

	// Editing the provider without changing the key keeps its KeyName.
	post("/api/provider/save", `{"id":"relay","from":"relay","name":"Relay 2","chat":"http://127.0.0.1:1/v1","models":["m1"]}`)
	p, err = provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	if p.KeyName != "Personal" {
		t.Fatalf("edited custom keyName = %q, want Personal", p.KeyName)
	}

	// 2. Preset provider (FromPreset branch) with first-key note.
	post("/api/provider/save", `{"preset":"deepseek","key":"sk-ds","keyName":"Team","new":true}`)
	ds, err := provider.Find("deepseek")
	if err != nil {
		t.Fatal(err)
	}
	if ds.KeyName != "Team" {
		t.Fatalf("preset keyName = %q, want Team", ds.KeyName)
	}

	// 3. Multiple pasted keys ignore keyName.
	post("/api/provider/save", `{"id":"bulk","name":"Bulk","chat":"http://127.0.0.1:2/v1","key":"sk-a, sk-b","keyName":"Ignored","models":["m1"],"new":true}`)
	b, err := provider.Find("bulk")
	if err != nil {
		t.Fatal(err)
	}
	if b.KeyName != "" {
		t.Fatalf("bulk keyName = %q, want empty", b.KeyName)
	}

	// 4. providersJSON exposes the saved first-key name in keyList.
	st := providersState()
	raw, _ := json.Marshal(st)
	if !bytes.Contains(raw, []byte(`"Personal"`)) || !bytes.Contains(raw, []byte(`"Team"`)) {
		t.Fatalf("providersState missing saved key names: %s", raw)
	}
}
