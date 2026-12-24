package gui

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
)

// A Disconnect that stopped part way, over a file its agent saved
// meanwhile, answers with the file and what it stopped at, for the page to
// say in the reader's language that it isn't done (#11288).
func TestFailSaysAChangeDidntFinish(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	settings, models := filepath.Join(home, ".pi", "agent", "settings.json"), filepath.Join(home, ".pi", "agent", "models.json")
	cause := &fs.PathError{Op: "open", Path: models, Err: errors.New("text file busy")}
	answer := func(err error) map[string]string {
		rw := httptest.NewRecorder()
		fail(rw, err)
		var out map[string]string
		if err := json.Unmarshal(rw.Body.Bytes(), &out); err != nil || rw.Code != 400 {
			t.Fatalf("answered %d (%v)", rw.Code, err)
		}
		return out
	}
	tidy := func(p string) string { return "~" + strings.TrimPrefix(p, home) }
	out := answer(fmt.Errorf("Pi: %w", &edit.LeftError{Path: settings, Cause: cause}))
	if out["code"] != "left" || out["said"] != leftSaid || out["file"] != tidy(settings) || out["detail"] != "open "+tidy(models)+": text file busy" {
		t.Errorf("answered %v", out)
	}
	// one that couldn't be put back has its own words
	if out := answer(&edit.LeftError{Path: settings, Cause: cause, Err: errors.New("disk full")}); out["said"] != "" || !strings.Contains(out["error"], "disk full") {
		t.Errorf("one that couldn't be put back answered %v", out)
	}

	words, err := os.ReadFile("assets/i18n.js")
	if err != nil {
		t.Fatal(err)
	}
	key, _ := json.Marshal(leftSaid)
	if n := strings.Count(string(words), string(key)+":"); n != 5 {
		t.Errorf("i18n.js has %s in %d languages, want zh, zh-TW, ja, de and ko", key, n)
	}
}
