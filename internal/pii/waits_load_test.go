package pii

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/redact"
)

// A CPU's model, as AstrLink Guard reads on one: each text in windows of
// win bytes, every window holding one of the model's cores for per, the
// windows of one text on as many cores as are free and those of texts
// read at once sharing them (guard.Find's take). MoChou's 4-core server
// has two such cores (guard.Cores), and the container sat at 140-200%
// CPU while the model read.
type cpuModel struct {
	cores chan struct{}
	win   int
	per   time.Duration
	read  atomic.Int64 // bytes
}

func newCPUModel(cores, win int, per time.Duration) *cpuModel {
	return &cpuModel{cores: make(chan struct{}, cores), win: win, per: per}
}

func (m *cpuModel) classify(texts []string) ([][]redact.Found, error) {
	out := make([][]redact.Found, len(texts))
	for i, s := range texts {
		m.read.Add(int64(len(s)))
		windows := max(1, (len(s)+m.win-1)/m.win)
		var next atomic.Int32
		var wg sync.WaitGroup
		for range min(cap(m.cores), windows) {
			wg.Go(func() {
				for int(next.Add(1)) <= windows {
					m.cores <- struct{}{}
					time.Sleep(m.per)
					<-m.cores
				}
			})
		}
		wg.Wait()
		for at := 0; ; {
			j := strings.Index(s[at:], "Alice")
			if j < 0 {
				break
			}
			out[i] = append(out[i], redact.Found{Start: at + j, End: at + j + 5, Label: "private_person", Score: 0.9})
			at += j + 5
		}
	}
	return out, nil
}

// cpuBackend is a backend reading on m, its turn as wide as m's cores.
func cpuBackend(t testing.TB, m *cpuModel) *backend {
	dir := t.TempDir()
	b := &backend{turn: make(chan struct{}, cap(m.cores)), waiting: new(atomic.Int32), cache: newLRU(20000), disk: new(diskState),
		path:     func() string { return filepath.Join(dir, "found.bin") },
		heldBack: func() error { return nil },
		chunk:    guardChunk,
		classify: m.classify,
	}
	t.Cleanup(func() {
		b.readers.Wait()
		b.disk.mu.Lock()
		if b.disk.timer != nil && b.disk.timer.Stop() {
			b.disk.saves.Done()
		}
		b.disk.timer = nil
		b.disk.mu.Unlock()
		b.disk.saves.Wait()
	})
	return b
}

// turnTexts are what an agent's turn adds to its request: the
// assistant's words, a tool call's arguments and the tool's result, of
// sizes like a coding agent's.
func turnTexts(rng *rand.Rand, session string, turn int) []string {
	out := []string{
		varied(fmt.Sprintf("%s %d Alice said", session, turn), 100+rng.IntN(700)),
		varied(fmt.Sprintf("%s %d args", session, turn), 60+rng.IntN(300)),
	}
	// a file read, a command's output, a search: MoChou's requests
	// grew by tens of KB a turn (166 KB to 2.3 MB, 92 to 742 texts)
	size := 200 + rng.IntN(1800)
	switch p := rng.IntN(20); {
	case p >= 15:
		size = 12<<10 + rng.IntN(48<<10)
	case p >= 8:
		size = 2<<10 + rng.IntN(10<<10)
	}
	out = append(out, varied(fmt.Sprintf("%s %d result", session, turn), size))
	if rng.IntN(3) == 0 {
		out = append(out, varied(fmt.Sprintf("%s %d user", session, turn), 40+rng.IntN(200)))
	}
	return out
}

type waitRecord struct {
	took time.Duration
	err  error
}

// session runs an agent's requests one after another, each its history
// and a new turn, a reply's time apart: what masking's model is asked
// (internal/masking), each request on a route of its own, which pii
// doesn't see. It starts with past turns of the session, read before.
func session(ctx context.Context, b *backend, rng *rand.Rand, name string, past, turns int, wait time.Duration, bounded bool, gap time.Duration, rec chan<- waitRecord) {
	var hist []string
	for i := range past {
		hist = append(hist, turnTexts(rng, name+" past", i)...)
	}
	b.findWith(context.Background(), hist, b.classify)
	for i := range turns {
		if ctx.Err() != nil {
			return
		}
		hist = append(hist, turnTexts(rng, name, i)...)
		call := ctx
		if bounded {
			call = Bounded(call)
		}
		call, cancel := context.WithTimeout(call, wait)
		began := time.Now()
		_, err := b.findWith(call, slices.Clone(hist), b.classify)
		took := time.Since(began)
		cancel()
		rec <- waitRecord{took, err}
		time.Sleep(gap)
	}
}

func pct(ds []time.Duration, p float64) time.Duration {
	s := slices.Clone(ds)
	slices.Sort(s)
	return s[min(len(s)-1, int(float64(len(s))*p))]
}

// runSessions runs n sessions at once on a fresh backend, and gives
// each request's wait.
func runSessions(t *testing.T, n, past, turns int, wait time.Duration, bounded bool, seed uint64) []waitRecord {
	m := newCPUModel(2, 1400, 400*time.Millisecond)
	b := cpuBackend(t, m)
	// the model's speed is known once it has read a chunk (learn)
	b.findWith(context.Background(), []string{varied("warm", 4000)}, b.classify)
	rec := make(chan waitRecord, n*turns)
	var wg sync.WaitGroup
	for s := range n {
		rng := rand.New(rand.NewPCG(seed, uint64(s)))
		wg.Go(func() {
			session(context.Background(), b, rng, fmt.Sprintf("s%d", s), past, turns, wait, bounded, 600*time.Millisecond, rec)
		})
	}
	wg.Wait()
	close(rec)
	var out []waitRecord
	for r := range rec {
		out = append(out, r)
	}
	return out
}

func summary(rs []waitRecord, wait time.Duration) string {
	var ds []time.Duration
	kinds := map[string]int{}
	out := 0
	for _, r := range rs {
		ds = append(ds, r.took)
		if r.took >= wait-10*time.Millisecond {
			out++
		}
		k := "read whole"
		switch {
		case r.err == nil:
		case errors.Is(r.err, errWontFit):
			k = "no time for some"
		case errors.Is(r.err, afterSent):
			k = "backlog left"
		default:
			k = "waited out"
		}
		kinds[k]++
	}
	return fmt.Sprintf("%d requests, p50 %v p90 %v max %v, %d to the bound; %v", len(rs),
		pct(ds, 0.5).Round(time.Millisecond), pct(ds, 0.9).Round(time.Millisecond), slices.Max(ds).Round(time.Millisecond), out, kinds)
}

// MAGPIE_WAITS_BENCH=1: MoChou's load on a fake CPU model of about
// 7 KB a second (10 to 100 texts a second, by their sizes), two
// sessions at once of a few hundred texts each, masking's default wait
// and the strict one.
func TestWaitsBench(t *testing.T) {
	if os.Getenv("MAGPIE_WAITS_BENCH") == "" {
		t.Skip("MAGPIE_WAITS_BENCH=1 runs it")
	}
	rs := runSessions(t, 2, 80, 25, 2*time.Second, true, 1)
	t.Logf("default 2s: %s", summary(rs, 2*time.Second))
	rs = runSessions(t, 2, 80, 8, 15*time.Second, false, 2)
	t.Logf("strict 15s: %s", summary(rs, 15*time.Second))
}
