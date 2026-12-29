package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/davsync"
)

// Settings' choice of how much of this computer's usage the server keeps
// answers with the setup as it is after it, and one it doesn't offer changes
// nothing (#8034).
func TestDavsyncUsageDays(t *testing.T) {
	sandboxHome(t)
	mux := http.NewServeMux()
	backupRoutes(mux, folderOnly{})
	post := func(body string) (int, map[string]any) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/davsync/usage-days", strings.NewReader(body)))
		var v map[string]any
		json.Unmarshal(w.Body.Bytes(), &v)
		return w.Code, v
	}
	if code, _ := post(`{"days":-1}`); code == http.StatusOK {
		t.Fatal("days were set with sync off")
	}
	if err := davsync.Configure(davsync.Config{URL: "https://dav.example.invalid/dav/", Passphrase: "fixture-passphrase", Keys: true, Usage: true}); err != nil {
		t.Fatal(err)
	}
	for _, days := range []struct {
		body string
		want float64
	}{{`{"days":-1}`, -1}, {`{"days":365}`, 365}, {`{"days":90}`, 90}} {
		if code, v := post(days.body); code != http.StatusOK || v["usageDays"] != days.want || v["usage"] != true {
			t.Fatalf("%s: %d %v", days.body, code, v)
		}
	}
	for _, body := range []string{`{"days":30}`, `{"days":0}`, `{}`, `{"days":"all"}`} {
		if code, _ := post(body); code == http.StatusOK {
			t.Fatalf("%s was taken", body)
		}
	}
	if n := davsync.Status().UsageDays; n != 90 {
		t.Fatalf("a refused choice left %d days", n)
	}
}

// Settings' choice of how big a version of an Artifacts page may be to sync
// answers with the setup as it is after it, stays when the setup's form is
// saved again, and one it doesn't offer changes nothing.
func TestDavsyncPageSize(t *testing.T) {
	sandboxHome(t)
	mux := http.NewServeMux()
	backupRoutes(mux, folderOnly{})
	post := func(body string) (int, map[string]any) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/davsync/page-size", strings.NewReader(body)))
		var v map[string]any
		json.Unmarshal(w.Body.Bytes(), &v)
		return w.Code, v
	}
	if code, _ := post(`{"mb":128}`); code == http.StatusOK {
		t.Fatal("a size was set with sync off")
	}
	c := davsync.Config{URL: "https://dav.example.invalid/dav/", Passphrase: "fixture-passphrase", Keys: true, Pages: true}
	if err := davsync.Configure(c); err != nil {
		t.Fatal(err)
	}
	if n := davsync.Status().PageMB; n != 32 {
		t.Fatalf("%d MB from the start", n)
	}
	for _, size := range []struct {
		body string
		want float64
	}{{`{"mb":1024}`, 1024}, {`{"mb":32}`, 32}, {`{"mb":512}`, 512}} {
		if code, v := post(size.body); code != http.StatusOK || v["artifactMB"] != size.want || v["artifacts"] != true {
			t.Fatalf("%s: %d %v", size.body, code, v)
		}
	}
	for _, body := range []string{`{"mb":33}`, `{"mb":0}`, `{}`, `{"mb":"all"}`} {
		if code, _ := post(body); code == http.StatusOK {
			t.Fatalf("%s was taken", body)
		}
	}
	if err := davsync.Configure(c); err != nil {
		t.Fatal(err)
	}
	if n := davsync.Status().PageMB; n != 512 {
		t.Fatalf("a refused choice or the form left %d MB", n)
	}
}
