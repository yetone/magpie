package library

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
)

// Alma's provider goes through bili's prefix over its API, on a running
// Alma, with nothing to restart (JohnWangggg on Discord).
func TestBiliAlmaThroughPrefix(t *testing.T) {
	h := sandbox(t)
	f := newFakeBili(t, h)
	for _, d := range []string{"Library/Application Support/alma", ".config/alma", "AppData/Roaming/alma"} {
		write(t, filepath.Join(h, filepath.FromSlash(d), "x"), "")
	}
	t.Setenv("AppData", filepath.Join(h, "AppData", "Roaming"))
	gw := gateway.URL() + "/v1"
	at, refuse := gw, error(nil)
	var sets []string
	wasURL, wasThrough := almaURL, almaThrough
	almaURL = func(a *agent.Agent) string {
		if a.ID != "alma" {
			t.Errorf("asked of %s", a.ID)
		}
		return at
	}
	almaThrough = func(a *agent.Agent, prefix string) error {
		if refuse != nil {
			return refuse
		}
		sets = append(sets, prefix)
		at = prefix + gw
		return nil
	}
	serving, served, stopped := false, 0, 0
	wasServe, wasStop, wasServing := biliServe, biliStop, biliServing
	biliServe = func(string) error { served++; serving = true; return nil }
	biliStop = func() { stopped++; serving = false }
	biliServing = func() bool { return serving }
	t.Cleanup(func() {
		almaURL, almaThrough = wasURL, wasThrough
		biliServe, biliStop, biliServing = wasServe, wasStop, wasServing
	})

	if on, ok := biliOnFor(t)["alma"]; !ok || on {
		t.Fatalf("Alma offered %v, on %v", ok, on)
	}
	v, err := SetBili("alma", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Restart) != 0 || v.Backup != "" {
		t.Fatalf("Alma takes it while it runs, and its settings are no file: restart %v, backup %q", v.Restart, v.Backup)
	}
	if at != "http://127.0.0.1:8787/bili/"+gw || !biliOnFor(t)["alma"] {
		t.Fatalf("on: %q, %v", at, biliOnFor(t))
	}
	if _, err := SetBili("alma", false); err != nil {
		t.Fatal(err)
	}
	if at != gw || biliOnFor(t)["alma"] {
		t.Fatalf("off: %q, %v", at, biliOnFor(t))
	}
	if strings.Join(sets, "|") != "http://127.0.0.1:8787/bili/|" || served != 1 || stopped != 1 ||
		len(filter(f.runs, "plugin install", "plugin remove")) != 0 {
		t.Fatalf("sets %q, served %d, stopped %d, bili ran %v", sets, served, stopped, f.runs)
	}
	// Alma closed, or not on magpie: its words, and still off
	refuse = errors.New("Alma isn't running")
	if _, err := SetBili("alma", true); err == nil || !strings.Contains(err.Error(), "Alma isn't running") {
		t.Fatalf("closed: %v", err)
	}
	if biliOnFor(t)["alma"] {
		t.Fatal("on after a refusal")
	}
}

// The two are Alma's own functions outside a test.
func TestBiliAlmaLaneIsAlmas(t *testing.T) {
	if err := almaThrough(&agent.Agent{ID: "kigi"}, biliPrefix); err == nil || err.Error() != "not Alma" {
		t.Fatalf("almaThrough: %v", err)
	}
	if got := almaURL(&agent.Agent{ID: "kigi"}); got != "" {
		t.Fatalf("almaURL of another agent: %q", got)
	}
}
