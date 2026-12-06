package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/usage"
)

// The Gateway page lists what every key has used today, this month and in
// all (CorrectRoad on X), a key with no limit too, and from a key's
// action's answer as from the list.
func TestCallerKeysListSpendWithoutALimit(t *testing.T) {
	sandboxHome(t)
	budget.Forget()
	t.Cleanup(budget.Forget)
	mux := http.NewServeMux()
	callerKeyRoutes(mux)
	type row struct {
		ID    string           `json:"id"`
		Used  *budget.Status   `json:"used"`
		Spend *budget.Spending `json:"spend"`
	}
	var s struct {
		Keys []row `json:"keys"`
	}
	request := func(method, path, body string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		s.Keys = nil
		if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil {
			t.Fatal(err)
		}
	}
	request("POST", "/api/caller-keys/add-key", `{"name":"Laptop"}`)
	laptop := s.Keys[0].ID
	at := time.Now()
	for _, in := range []int{100, 20} {
		budget.Append(usage.Record{Time: at, Provider: "relay", Model: "m", Input: in, Output: 5, Status: 200, CallerKeyID: laptop})
	}
	request("GET", "/api/caller-keys", "")
	k := s.Keys[0]
	if k.Used != nil {
		t.Fatalf("a key with no limit has one: %+v", k.Used)
	}
	if k.Spend == nil || k.Spend.Total.Calls != 2 || k.Spend.Total.Tokens != 130 {
		t.Fatalf("spend = %+v", k.Spend)
	}
	// today's and this month's, unless the read came after midnight
	if day, _ := access.Window("day", time.Now()); !at.Before(day) && (k.Spend.Today.Tokens != 130 || k.Spend.Month.Calls != 2) {
		t.Fatalf("spend = %+v", k.Spend)
	}
	request("POST", "/api/caller-keys/rename-key", `{"key":"`+laptop+`","name":"Main"}`)
	if k := s.Keys[0]; k.Spend == nil || k.Spend.Total.Calls != 2 {
		t.Fatalf("after an action, spend = %+v", k.Spend)
	}
}
