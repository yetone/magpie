package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/lastgood"
)

// scoresOf is a table as usemagpie.ai serves it: models, and enough others
// far below them to be one.
func scoresOf(t *testing.T, published string, models map[string]modelScore) []byte {
	t.Helper()
	f := scoreFile{Published: published, Models: map[string]modelScore{}}
	for i := range scoresLeast {
		f.Models[fmt.Sprintf("Filler %d", i)] = modelScore{By: "text", Overall: 300, Code: 300, Chat: 300}
	}
	for n, s := range models {
		f.Models[n] = s
	}
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func same(v float64) modelScore { return modelScore{Overall: v, Code: v, Chat: v} }

// withBest adds five models at 1400, so the top is 1400.
func withBest(models map[string]modelScore) map[string]modelScore {
	for i := range scoresTop {
		models[fmt.Sprintf("Best %d", i)] = same(1400)
	}
	return models
}

func keepScoresFile(t *testing.T, b []byte) {
	t.Helper()
	if err := writeWhole(ScoresPath(), b, time.Time{}); err != nil {
		t.Fatal(err)
	}
	dropScores()
	t.Cleanup(dropScores)
}

func scoresHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CACHE_HOME", home+"/cache")
	t.Setenv("LOCALAPPDATA", home+"/local")
	Reset()
	t.Cleanup(Reset)
}

func TestAbility(t *testing.T) {
	scoresHome(t)
	if _, ok := Ability("claude-haiku-5-5"); ok {
		t.Fatal("scored with no table")
	}
	keepScoresFile(t, scoresOf(t, "2026-12-29", withBest(map[string]modelScore{
		"Claude Haiku 5.5":       {Overall: 1130, Code: 1156, Chat: 1064},
		"Claude Haiku 4.5":       {By: "webdev", Overall: 809, Code: 812, Chat: 774},
		"GPT-4o":                 {By: "text", Overall: 654, Code: 501, Chat: 611},
		"GPT-5.4":                {By: "webdev", Overall: 945, Code: 954, Chat: 912},
		"DeepSeek-V4-Flash":      same(1068),
		"Gemini 3.1 Pro Preview": same(968),
		"nvidia-Nemotron-9":      same(900),
		"Way Ahead":              {By: "text", Overall: 2000, Code: 2000, Chat: 2000},
	})))
	for id, code := range map[string]float64{
		"claude-haiku-5-5":           1156,
		"anthropic/claude-haiku-5.5": 1156,
		"claude-haiku-4-5-20251001":  812,
		"gpt-4o-2024-11-20":          501,
		"gpt-5.4":                    954,
		"deepseek-v4-flash-free":     1068,
		"deepseek-v4-flash-0731":     1068,
		"gemini-3.1-pro":             968,
		"gemini-3.1-pro-preview":     968,
		"nvidia/nemotron-9":          900,
		"best-0":                     1400,
		"way-ahead":                  1400, // never over the best
	} {
		a, ok := Ability(id)
		if want := 1 - (1400-code)/scoreSpan; !ok || abs(a.Code-want) > 1e-9 {
			t.Errorf("Ability(%s).Code = %v, %v; want %v", id, a.Code, ok, want)
		}
	}
	if a, _ := Ability("claude-haiku-5-5"); !(a.Code > a.Overall && a.Overall > a.Chat) || a.Rough {
		t.Errorf("haiku 5.5 = %+v, want its three scores apart", a)
	}
	if a, _ := Ability("gpt-4o"); !a.Rough {
		t.Error("gpt-4o came from the text board and isn't marked rough")
	}
	// another model, not a serving of one that was scored
	for _, id := range []string{"gpt-5.4-pro", "gpt-5.4-image-2", "claude-haiku-6", "text-embedding-3-large", ""} {
		if a, ok := Ability(id); ok {
			t.Errorf("Ability(%q) = %+v, want none", id, a)
		}
	}
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// The newer of the kept and the shipped table answers, and a file that can't
// be read leaves its last good copy, or the shipped one.
func TestScoresNewerTableAnswers(t *testing.T) {
	scoresHome(t)
	was, wasOn := shippedScores, shippedScoresOn
	t.Cleanup(func() { shippedScores, shippedScoresOn = was, wasOn; dropScores() })
	at := func(v float64, published string) []byte {
		return scoresOf(t, published, withBest(map[string]modelScore{"M": same(v)}))
	}
	expect := func(what string, v float64) {
		t.Helper()
		a, ok := Ability("m")
		if want := 1 - (1400-v)/scoreSpan; !ok || abs(a.Overall-want) > 1e-9 {
			t.Errorf("%s: M = %v, %v; want %v", what, a.Overall, ok, want)
		}
	}
	shippedScores, shippedScoresOn = at(1000, "2026-12-01"), true
	dropScores()
	expect("shipped alone", 1000)
	keepScoresFile(t, at(1100, "2026-12-20"))
	expect("kept is newer", 1100)
	keepScoresFile(t, at(900, "2026-11-20"))
	expect("magpie updated since the last fetch", 1000)
	if err := os.WriteFile(lastgood.Bak(ScoresPath()), at(1200, "2026-12-25"), 0o600); err != nil {
		t.Fatal(err)
	}
	keepScoresFile(t, []byte(`{"published": "2026-12-26", "mod`))
	expect("the last good copy", 1200)
	os.Remove(lastgood.Bak(ScoresPath()))
	dropScores()
	expect("shipped again", 1000)
}

func TestSyncScores(t *testing.T) {
	scoresHome(t)
	asked := 0
	answer := scoresOf(t, "2026-12-29", withBest(map[string]modelScore{"M": same(1000)}))
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		w.WriteHeader(status)
		w.Write(answer)
	}))
	defer srv.Close()
	was := scoresURL
	scoresURL = srv.URL
	t.Cleanup(func() { scoresURL = was })
	old := func() {
		t.Helper()
		at := time.Now().Add(-scoresEvery - time.Minute)
		if err := os.Chtimes(ScoresPath(), at, at); err != nil {
			t.Fatal(err)
		}
	}
	overall := func() float64 { a, _ := Ability("m"); return a.Overall }

	if err := syncScores(context.Background()); err != nil || asked != 1 {
		t.Fatalf("first fetch: %v, asked %d", err, asked)
	}
	first := overall()
	if first == 0 {
		t.Fatal("the fetched table isn't answering")
	}
	if err := syncScores(context.Background()); err != nil || asked != 1 {
		t.Fatalf("a table of today was asked for again: %v, asked %d", err, asked)
	}
	// An error page and a table cut short both leave the one before.
	for _, bad := range []struct {
		status int
		body   []byte
	}{{503, []byte(`{"error":"no model scores yet"}`)}, {200, []byte("<html>")}, {200, []byte(`{"published":"2026-12-30","models":{}}`)}} {
		old()
		status, answer = bad.status, bad.body
		if err := syncScores(context.Background()); err == nil {
			t.Errorf("%d %s was taken", bad.status, bad.body)
		}
		dropScores()
		if overall() != first {
			t.Errorf("after %s: M = %v, want %v", bad.body, overall(), first)
		}
	}
	status, answer = 200, scoresOf(t, "2026-12-30", withBest(map[string]modelScore{"M": same(1200)}))
	if err := syncScores(context.Background()); err != nil || overall() <= first {
		t.Errorf("a day later: %v, M = %v, want more than %v", err, overall(), first)
	}
	// The same table again counts as asked.
	old()
	asked = 0
	for range 2 {
		if err := syncScores(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if asked != 1 {
		t.Errorf("an unchanged table was asked for %d times", asked)
	}
}

// A sync that can't reach models.dev still brings the scores.
func TestSyncBringsScoresWithModelsDevDown(t *testing.T) {
	scoresHome(t)
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer down.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(scoresOf(t, "2026-12-29", withBest(map[string]modelScore{"M": same(1000)})))
	}))
	defer srv.Close()
	was, wasDev := scoresURL, modelsDevURL
	scoresURL, modelsDevURL = srv.URL, down.URL
	t.Cleanup(func() { scoresURL, modelsDevURL = was, wasDev })
	if err := Sync(context.Background()); err == nil {
		t.Fatal("models.dev was down and Sync said it wasn't")
	}
	if _, ok := Ability("m"); !ok {
		t.Error("the scores weren't fetched")
	}
}

// The shipped table is whole, and orders the models price got wrong.
func TestShippedScores(t *testing.T) {
	scoresHome(t)
	shippedScoresOn = true
	t.Cleanup(func() { shippedScoresOn = false; dropScores() })
	dropScores()
	if n := len(scores().models); n < 300 {
		t.Fatalf("%d models shipped", n)
	}
	if !strings.Contains(string(shippedScores), "CC BY 4.0") {
		t.Error("the shipped table doesn't carry its licence")
	}
	of := func(id string) float64 {
		a, ok := Ability(id)
		if !ok {
			t.Fatalf("%s isn't in the shipped table", id)
		}
		return a.Overall
	}
	for _, c := range [][2]string{ // better, worse: the worse is the dearer
		{"claude-haiku-5-5", "claude-haiku-4-5"},
		{"gpt-6-luna", "gpt-4o"},
		{"deepseek-v4-flash", "gpt-4.1"},
		{"claude-haiku-5-5", "claude-opus-4-5"},
	} {
		if a, b := of(c[0]), of(c[1]); a <= b {
			t.Errorf("%s %.2f, %s %.2f: want the first above", c[0], a, c[1], b)
		}
	}
}

func BenchmarkAbility(b *testing.B) {
	shippedScoresOn = true
	defer func() { shippedScoresOn = false; dropScores() }()
	dropScores()
	ids := []string{"claude-haiku-5-5", "anthropic/claude-haiku-4.5", "gpt-4o-2024-11-20", "some-model-nobody-scored-0731"}
	for i := 0; b.Loop(); i++ {
		Ability(ids[i%len(ids)])
	}
}
