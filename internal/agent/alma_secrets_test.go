package agent

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// Alma's secrets are listed, set and taken out through its API in the
// shapes its electron/server.ts routes take and answer (alviezhang on X):
// a set is given to its shells (env true), a value is never asked for, and
// an answer without the list is an error, never "none".
func TestAlmaSecretsAPI(t *testing.T) {
	var mu sync.Mutex
	var got []string
	var posted map[string]any
	answer := `{"secrets":[{"name":"GH_TOKEN","note":null,"env":true,"createdAt":"c","updatedAt":"2026-12-07T10:00:00.000Z","encrypted":true}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, r.Method+" "+r.URL.EscapedPath())
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/secrets":
			w.Write([]byte(answer))
		case r.Method == "POST" && r.URL.Path == "/api/secrets":
			json.NewDecoder(r.Body).Decode(&posted)
			w.Write([]byte(`{"secret":{"name":"HTTPS_PROXY","note":"n","env":true,"createdAt":"c","updatedAt":"2026-12-07T10:00:01.000Z","encrypted":true}}`))
		case r.Method == "DELETE" && r.URL.Path == "/api/secrets/HTTPS_PROXY":
			w.Write([]byte(`{"removed":true}`))
		case r.Method == "DELETE":
			w.WriteHeader(404)
			w.Write([]byte(`{"error":"No secret named X"}`))
		default:
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	old := almaAPI
	almaAPI = srv.URL
	defer func() { almaAPI = old }()

	list, err := AlmaSecrets()
	if err != nil || len(list) != 1 || list[0] != (AlmaSecret{Name: "GH_TOKEN", Env: true, UpdatedAt: "2026-12-07T10:00:00.000Z"}) {
		t.Fatalf("list: %+v %v", list, err)
	}
	s, err := AlmaSetSecret("HTTPS_PROXY", "http://127.0.0.1:7890", "n")
	if err != nil || s.UpdatedAt != "2026-12-07T10:00:01.000Z" {
		t.Fatalf("set: %+v %v", s, err)
	}
	if posted["name"] != "HTTPS_PROXY" || posted["value"] != "http://127.0.0.1:7890" || posted["env"] != true || posted["note"] != "n" {
		t.Errorf("posted %v", posted)
	}
	if err := AlmaDeleteSecret("HTTPS_PROXY"); err != nil {
		t.Error(err)
	}
	if err := AlmaDeleteSecret("X"); err != nil {
		t.Errorf("one already gone: %v", err)
	}
	if _, err := AlmaSetSecret("OTHER", "v", ""); err == nil {
		t.Error("Alma answering for another name was taken as set")
	}

	mu.Lock()
	answer = `<!doctype html><title>Alma</title>`
	mu.Unlock()
	if _, err := AlmaSecrets(); err == nil {
		t.Error("a page for an answer was read as no secrets")
	}
	mu.Lock()
	answer = `{"ok":true}`
	mu.Unlock()
	if _, err := AlmaSecrets(); err == nil || !strings.Contains(err.Error(), "without its secrets") {
		t.Errorf("an answer without the list: %v", err)
	}

	almaAPI = "http://127.0.0.1:1"
	if _, err := AlmaSecrets(); err != errAlmaDown {
		t.Errorf("Alma not running: %v", err)
	}
}

// Alma's SECRET_NAME_RE and its ALMA_ prefix.
func TestAlmaSecretName(t *testing.T) {
	for n, want := range map[string]bool{
		"HTTPS_PROXY": true, "A": true, "A1_B": true, strings.Repeat("A", 64): true,
		"http_proxy": false, "_A": false, "1A": false, "": false, "A-B": false,
		strings.Repeat("A", 65): false, "ALMA_X": false,
	} {
		if got := AlmaSecretName(n) == ""; got != want {
			t.Errorf("%q: %v, want %v", n, got, want)
		}
	}
}
