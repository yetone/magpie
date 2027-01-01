package usage

import (
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// readBack is r as the ledger reads it back: from a chunk as written, priced
// into a block, and packed to its archive and out again.
func readBack(t *testing.T, r Record) []Row {
	t.Helper()
	made := func() *rowChunk {
		var chunk rowChunk
		for i := 0; i < 80; i++ {
			chunk.add(Row{Record: r}, "", int64(i), false)
		}
		return &chunk
	}
	b := newBlockPricer(provider.Renames{}, nil, func(Record) *catalog.Price { return nil })
	defer b.release()
	raw := made()
	return []Row{raw.row(0), b.block(raw).row(0), b.block(made().pack()).row(0)}
}

// A call whose vendor counted no cache (a plugin's magpie_cache_unknown:
// Kiro tells only credits) is read back from the ledger as one, so its
// CacheRead of 0 is never read as a miss (#3464). A vendor that counted a
// miss stays one, and a Kiro call kept before its plugin said so is read
// as uncounted: Kiro never counted its cache.
func TestCacheUnknownKeptInTheLedger(t *testing.T) {
	at := time.Now()
	for _, c := range []struct {
		name string
		r    Record
		want bool
	}{
		{"said so", Record{Time: at, Provider: "zcode", Model: "glm-5", Input: 148000, Output: 19, CacheUnknown: true, Status: 200}, true},
		{"a counted miss", Record{Time: at, Provider: "anthropic", Model: "claude-sonnet-4-5", Input: 148000, Output: 19, Status: 200}, false},
		{"Kiro, kept before", Record{Time: at, Provider: "kiro", Model: "claude-sonnet-4.5", Input: 148000, Output: 19, Status: 200}, true},
		{"Kiro's plugin id, kept before", Record{Time: at, Provider: "kiro-plugin", Model: "claude-sonnet-4.5", Input: 148000, Output: 19, Status: 200}, true},
		{"Kiro with cache counted", Record{Time: at, Provider: "kiro", Model: "claude-sonnet-4.5", Input: 1000, CacheRead: 9000, Output: 19, Status: 200}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			for i, row := range readBack(t, c.r) {
				if row.CacheUnknown != c.want {
					t.Fatalf("read %d: cache unknown %v, want %v", i, row.CacheUnknown, c.want)
				}
			}
		})
	}
}

// A hit rate leaves out the prompt of calls whose vendor counted no cache:
// a mixed ledger isn't diluted by them, and one of only those has none,
// where it read 0% (zeewell on X, #3464).
func TestHitRateLeavesUncountedOut(t *testing.T) {
	at := time.Now()
	counted := Record{Time: at, Provider: "anthropic", Model: "claude-sonnet-4-5", Input: 500, CacheRead: 9000, CacheWrite: 500, Output: 10, Status: 200}
	kiro := Record{Time: at, Provider: "kiro", Model: "claude-sonnet-4.5", Input: 148000, Output: 19, CacheUnknown: true, Status: 200}
	// kept before the plugin said so: Kiro never counts its cache
	kiroBefore := Record{Time: at, Provider: "kiro-plugin", Model: "claude-sonnet-4.5", Input: 90000, Output: 19, Status: 200}
	for _, c := range []struct {
		name  string
		rs    []Record
		rate  float64
		known bool
		calls int
	}{
		{"mixed", []Record{counted, kiro, kiro, kiroBefore}, 0.9, true, 3},
		{"only uncounted", []Record{kiro, kiroBefore}, 0, false, 2},
		{"only counted", []Record{counted}, 0.9, true, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			var byRecord, byRow Totals
			for _, r := range c.rs {
				byRecord.add(r, nil)
				byRow.addRow(Row{Record: r})
			}
			for _, tot := range []Totals{byRecord, byRow} {
				rate, known := tot.HitRate()
				if known != c.known || rate != c.rate || tot.CacheUnknownCalls != c.calls {
					t.Fatalf("hit rate %v (%v), %d left out; want %v (%v), %d: %+v", rate, known, tot.CacheUnknownCalls, c.rate, c.known, c.calls, tot)
				}
			}
		})
	}
}

// An embedding, a reranking, a decision, a picture, a video or a
// transcription has no prompt cache at any vendor, so its prompt is left
// out of a hit rate, the calls recorded before this too: 2,517 embeddings,
// 1,481 rerankings and 763 decisions took 95.82% of the conversations to
// 93.87% (7up6666 on X, #12099). A conversation that missed stays a miss,
// and so does Jev Router, a chat model.
func TestHitRateLeavesUncachedKindsOut(t *testing.T) {
	at := time.Now()
	call := func(provider, model, operation string) Record {
		return Record{Time: at, Provider: provider, Model: model, Operation: operation, Input: 40000, Output: 3, Status: 200}
	}
	chat := Record{Time: at, Provider: "anthropic", Model: "claude-sonnet-4-5", Input: 500, CacheRead: 9000, CacheWrite: 500, Output: 10, Status: 200}
	for _, c := range []struct {
		name string
		r    Record
		out  bool
	}{
		{"embedding", call("siliconflow", "BAAI/bge-m3", "embeddings"), true},
		{"rerank", call("siliconflow", "BAAI/bge-reranker-v2-m3", "rerank"), true},
		{"decision at /decisions", call("jina", "some-classifier", "decisions"), true},
		{"image or video", call("openai", "gpt-image-2", "generate_content"), true},
		{"transcription", call("openai", "gpt-4o-transcribe", "transcriptions"), true},
		{"translation", call("openai", "whisper-1", "translations"), true},
		{"speech", call("openai", "gpt-4o-mini-tts", "speech"), true},
		{"Jev", call("typesafe", "jev-1.13", ""), true},
		{"Jev by its bare name", call("typesafe", "Jev", ""), true},
		{"Jev at OpenRouter", call("openrouter", "typesafe/jev-1.13:free", ""), true},
		{"Clef", call("cloudflare", "@cf/cloudflare/clef", ""), true},
		{"Clef, a version", call("cloudflare", "@cf/cloudflare/clef-1-mini", ""), true},

		{"a chat's miss", call("anthropic", "claude-sonnet-4-5", ""), false},
		{"Jev Router", call("openrouter", "typesafe/jev-router", ""), false},
		{"Jev Router, a variant", call("openrouter", "typesafe/jev-router:nitro", ""), false},
		{"a model with jev in its name", call("relay", "rejev-7b", ""), false},
		{"a model with clef in its name", call("relay", "clefable-7b", ""), false},
		{"a tool's run", call("openai", "gpt-5.5", "execute_tool"), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			for i, row := range readBack(t, c.r) {
				if row.CacheUnknown != c.out {
					t.Fatalf("read %d: cache unknown %v, want %v", i, row.CacheUnknown, c.out)
				}
			}
			var byRecord, byRow, alone Totals
			for _, r := range []Record{chat, c.r} {
				byRecord.add(r, nil)
				byRow.addRow(Row{Record: r})
			}
			want, left := 0.9, 1
			if !c.out {
				want, left = 9000.0/50000, 0
			}
			for _, tot := range []Totals{byRecord, byRow} {
				if rate, known := tot.HitRate(); !known || rate != want || tot.CacheUnknownCalls != left || tot.Input != 40500 || tot.Calls != 2 {
					t.Fatalf("hit rate %v (%v), %d left out; want %v, %d: %+v", rate, known, tot.CacheUnknownCalls, want, left, tot)
				}
			}
			// its own row: no rate, not 0%
			alone.add(c.r, nil)
			if rate, known := alone.HitRate(); known == c.out {
				t.Fatalf("alone: %v (%v)", rate, known)
			}
		})
	}

	// one that did count a cache keeps its rate
	cached := call("relay", "text-embedding-4", "embeddings")
	cached.CacheRead = 40000
	for i, row := range readBack(t, cached) {
		if row.CacheUnknown {
			t.Fatalf("read %d: a counted cache was dropped", i)
		}
	}
	var tot Totals
	tot.add(cached, nil)
	if rate, known := tot.HitRate(); !known || rate != 0.5 {
		t.Fatalf("counted: %v (%v)", rate, known)
	}
}
