package catalog

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/lazyre"
)

// How capable a model is, from how it did against the others.
//
// Dynamic routing took a model's ability from its maker's price, and price
// says what a model costs: Claude Haiku 5.5 at $0.50 went under Haiku 4.5
// at $5, and gpt-4o at $10 stood beside Claude Opus 5.5. Arena (LMArena)
// publishes its leaderboards as a dataset under CC BY 4.0. site/scores.mjs
// makes one table of them, each model scored for code, for chat and overall
// on the scale of Arena's board of real agent sessions, and says how each
// score was come by.
//
// The table ships with magpie (bundled/scores.json) and usemagpie.ai serves
// a newer one, made once a day, which Sync fetches beside the catalog. The
// newer of the two by Arena's own date answers. A model neither has isn't
// scored: Ability says so, and who asks falls back on what it can tell.
//
// To refresh the shipped table:
//
//go:generate node ../../site/scores-cli.mjs bundled/scores.json

//go:embed bundled/scores.json
var shippedScores []byte

// shippedScoresOn is whether the shipped table answers: off in a test
// binary, as bundledOn, so a test's scores are those it wrote.
var shippedScoresOn = !testing.Testing()

// scoresURL is where Sync fetches the table, "" in a test binary.
var scoresURL = func() string {
	if testing.Testing() {
		return ""
	}
	return "https://usemagpie.ai/api/scores"
}()

// scoresEvery is how old the kept table is before Sync asks for another: a
// Claude account's list has the catalog fetched every 45 minutes (Asked),
// and Arena publishes once a day at most.
const scoresEvery = 20 * time.Hour

// ScoresPath is where Sync keeps the table, beside the catalog.
func ScoresPath() string { return filepath.Join(filepath.Dir(CachePath()), "scores.json") }

// modelScore is a model's scores on Arena's agent scale, 0 for none.
type modelScore struct {
	// By is the board the scores were carried over from: "" for the agent
	// board itself, "webdev", or "text", which tells agent work roughly.
	By      string  `json:"by,omitempty"`
	Overall float64 `json:"overall"`
	Code    float64 `json:"code"`
	Chat    float64 `json:"chat"`
}

type scoreFile struct {
	Published string                `json:"published"`
	Models    map[string]modelScore `json:"models"`
}

// scoreTable is a scoreFile by SameModel's name, with the score the best
// models have now.
type scoreTable struct {
	published string
	models    map[string]modelScore
	top       modelScore
}

const (
	// scoresLeast is the fewest models a table has: fewer is an answer cut
	// short.
	scoresLeast = 100
	// scoresTop is how many models the top is the mean of: one that runs
	// away from the rest doesn't move everyone else down a tier.
	scoresTop = 5
	// scoreSpan is how far under the top a model counts for nothing: twice
	// what lies between today's best and those of a year and a half ago.
	scoreSpan = 900.0
)

// readScores reads a table, or says why it isn't one.
func readScores(b []byte) (*scoreTable, error) {
	var f scoreFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("model scores: %w", err)
	}
	if _, err := time.Parse(time.DateOnly, f.Published); err != nil {
		return nil, fmt.Errorf("model scores: published %q", f.Published)
	}
	if len(f.Models) < scoresLeast {
		return nil, fmt.Errorf("model scores: %d models", len(f.Models))
	}
	t := &scoreTable{published: f.Published, models: make(map[string]modelScore, len(f.Models))}
	var overall, code, chat []float64
	for name, s := range f.Models {
		k := SameModel(strings.TrimPrefix(strings.ToLower(name), "nvidia-"))
		if had, ok := t.models[k]; !ok || surer(s, had) {
			t.models[k] = s
		}
		if s.By == "" {
			overall, code, chat = append(overall, s.Overall), append(code, s.Code), append(chat, s.Chat)
		}
	}
	if len(overall) < scoresTop {
		return nil, fmt.Errorf("model scores: %d from the agent board", len(overall))
	}
	t.top = modelScore{Overall: meanOfBest(overall), Code: meanOfBest(code), Chat: meanOfBest(chat)}
	return t, nil
}

// surer is whether a's scores stand rather than b's, for two snapshots of
// one model: the better board's, then the higher.
func surer(a, b modelScore) bool {
	rank := func(s modelScore) int { return slices.Index([]string{"text", "webdev", ""}, s.By) }
	return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a.Overall, b.Overall)) > 0
}

func meanOfBest(vs []float64) float64 {
	slices.SortFunc(vs, func(a, b float64) int { return cmp.Compare(b, a) })
	sum := 0.0
	for _, v := range vs[:scoresTop] {
		sum += v
	}
	return sum / scoresTop
}

// scoresNow is the table that answers, nil until it is read. scoresMu is
// held to read one and to drop it, so a table read before a fetch isn't
// kept after it.
var (
	scoresNow atomic.Pointer[scoreTable]
	scoresMu  sync.Mutex
)

// dropScores has the next ask read the table again.
func dropScores() {
	scoresMu.Lock()
	scoresNow.Store(nil)
	scoresMu.Unlock()
}

// scores is the newer of the kept and the shipped table, read once until
// Reset or a fetch that changed it. An empty one answers when neither can
// be read.
func scores() *scoreTable {
	if t := scoresNow.Load(); t != nil {
		return t
	}
	scoresMu.Lock()
	defer scoresMu.Unlock()
	if t := scoresNow.Load(); t != nil {
		return t
	}
	best := &scoreTable{}
	take := func(b []byte, err error) bool {
		if err != nil {
			return false
		}
		t, err := readScores(b)
		if err != nil {
			return false
		}
		if t.published > best.published {
			best = t
		}
		return true
	}
	if !take(os.ReadFile(ScoresPath())) {
		take(os.ReadFile(lastgood.Bak(ScoresPath())))
	}
	if shippedScoresOn {
		take(shippedScores, nil)
	}
	scoresNow.Store(best)
	return best
}

// ModelAbility is how a model stands to the best there are: 1 is level with
// them, 0 is scoreSpan or more under. The best move up as newer models
// come, so a model that was among them slips down with no change here.
type ModelAbility struct {
	Overall, Code, Chat float64
	// Rough marks a model scored from people's votes on chat answers alone,
	// which order models by agent work only roughly.
	Rough bool
}

// Ability is what Arena's leaderboards say a model can do, by any id a
// vendor lists it under, and whether they have it.
func Ability(id string) (ModelAbility, bool) {
	t := scores()
	if len(t.models) == 0 {
		return ModelAbility{}, false
	}
	s, ok := lookupBy(load(), bareID(id), t.find, true)
	if !ok {
		return ModelAbility{}, false
	}
	overall := cmp.Or(s.Overall, s.Code, s.Chat)
	of := func(v, top float64) float64 {
		return min(1, max(0, 1-(top-v)/scoreSpan))
	}
	return ModelAbility{
		Overall: of(overall, t.top.Overall),
		Code:    of(cmp.Or(s.Code, overall), t.top.Code),
		Chat:    of(cmp.Or(s.Chat, overall), t.top.Chat),
		Rough:   s.By == "text",
	}, true
}

// servedAs is what a vendor puts after a model's name to say how it serves
// it (free, faster) or which release it is: the model is the one before it.
var servedAs = lazyre.New(`-(free|highspeed|ultraspeed|20\d\d-\d\d-\d\d|\d\d-\d\d|\d{4})$`)

// find is a bare id's scores: its own, else those of the preview it was or
// the release it became, else those of the model it is a serving of.
func (t *scoreTable) find(b string) (modelScore, bool) {
	for k := SameModel(b); ; {
		if s, ok := t.models[k]; ok {
			return s, true
		}
		if s, ok := t.models[strings.TrimSuffix(k, "-preview")]; ok {
			return s, true
		}
		if s, ok := t.models[k+"-preview"]; ok {
			return s, true
		}
		base := servedAs.ReplaceAllString(k, "")
		if base == k {
			return modelScore{}, false
		}
		k = base
	}
}

// syncScores fetches the table into ScoresPath when the one there is a day
// old. A fetch that fails, or an answer that isn't a table, keeps it.
func syncScores(ctx context.Context) error {
	if scoresURL == "" {
		return nil
	}
	if st, err := os.Stat(ScoresPath()); err == nil && time.Since(st.ModTime()) < scoresEvery {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	changed, err := servedFile{
		name: "model scores", url: scoresURL, path: ScoresPath(),
		holds: func(p string) bool {
			b, err := os.ReadFile(p)
			if err == nil {
				_, err = readScores(b)
			}
			return err == nil
		},
	}.fetch(ctx)
	if changed {
		dropScores()
	}
	return err
}

// syncScoresAside is syncScores for Sync, which it never fails: the scores
// kept, or shipped, go on answering.
func syncScoresAside(ctx context.Context) {
	if err := syncScores(ctx); err != nil {
		log.Println("catalog:", err)
	}
}
