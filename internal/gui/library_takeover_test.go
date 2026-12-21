package gui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/library"
)

// A Take over of a project's own skill turned down (jasonidae on X) says
// why in the reader's language: the reply names an i18n.js key the
// window's words have in every language, with the {name} it fills.
func TestTakeOverRefusedIsSaid(t *testing.T) {
	words, err := os.ReadFile("assets/i18n.js")
	if err != nil {
		t.Fatal(err)
	}
	if len(library.TakeOverSaid) == 0 {
		t.Fatal("no reasons")
	}
	for _, said := range library.TakeOverSaid {
		rec := httptest.NewRecorder()
		fail(rec, fmt.Errorf("library: %w", &library.TakeOverRefused{Said: said, Name: "mine"}))
		var out map[string]string
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if rec.Code != http.StatusBadRequest || out["code"] != "take_over" || out["said"] != said || out["name"] != "mine" || !strings.Contains(out["error"], "mine") {
			t.Errorf("%q: %d %s", said, rec.Code, rec.Body)
		}
		key, _ := json.Marshal(said)
		if n := strings.Count(string(words), string(key)+":"); n != 5 || !strings.Contains(said, "{name}") {
			t.Errorf("%q is in %d languages (want zh, zh-TW, ja, de and ko), or says no {name}", said, n)
		}
	}
}
