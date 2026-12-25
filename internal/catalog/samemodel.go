package catalog

import (
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
	"unsafe"

	"github.com/yetone/magpie/internal/lazyre"
)

// SameModel is a model's name as vendors agree on it: lowercase, without
// the vendor's own prefix ("anthropic/claude-sonnet-5" is claude-sonnet-5,
// "accounts/fireworks/models/…" too), with a version's dot as Anthropic
// writes it ("claude-opus-5.5" is claude-opus-5-5, and so is Fireworks'
// "p" for the dot, "deepseek-v4p1"), a run of spaces, "_" and "-" as one
// "-" (a relay that lists its display name as the id, "GPT-6 Sol", is
// gpt-6-sol: Chill on Discord), and without the snapshot
// date some add: "claude-opus-5-5-20260801", Vertex's "…@20260801", and
// Volcengine Ark's six digits ("deepseek-v4-1-flash-260910" is
// deepseek-v4-1-flash, #583). Anything else stays: a variant after ":"
// (":batch"), -flash, -thinking, and a four-digit release (qwen's -2507,
// kimi-k2-0905) that is a model of its own. So does OpenAI's dashed date
// ("gpt-4o-2024-08-06"): a pinned snapshot apart from the alias that
// moves, and an id that has had a group of its own (auto-gpt-4o-2024-08-06)
// agents and saved groups name. An id spelt with spaces merges with its
// dashed spelling, whose group id (Slug's) it had already.
//
// The provider package groups models by it, and the catalog finds a model
// models.dev lists under another spelling by it (normalFor).
func SameModel(id string) string {
	k, _ := sameModelDated(id)
	return k
}

// sameModelDated is SameModel with the snapshot date it took off the id,
// "" for none: deepseek-v4-1-flash-261214 is deepseek-v4-1-flash and
// 261214 (Release reads it).
func sameModelDated(id string) (string, string) {
	if !spelledAnew(id) {
		return sameModelOf(id)
	}
	s := &sameShards[sameShardIndex(id)]
	s.mu.RLock()
	e, ok := s.of[id]
	s.mu.RUnlock()
	if ok {
		return e.k, e.date
	}
	k, date := sameModelOf(id)
	// TryLock avoids a writer-preferring sync.RWMutex convoy (#10938): if
	// another goroutine is already writing this shard, return the computed
	// answer immediately instead of queuing behind Lock() and blocking RLock().
	if s.mu.TryLock() {
		if s.of == nil {
			// room for sameShardCap at once was 25 KB a shard, most of it
			// for ids no catalog has
			s.of = map[string]sameModelMemo{}
		}
		if _, exists := s.of[id]; !exists {
			if len(s.of) >= sameShardCap {
				delete(s.of, s.ring[s.hand])
			}
			kept := id + k + date // one string kept, not three
			key, rest := kept[:len(id)], kept[len(id):]
			s.ring[s.hand] = key
			s.hand = (s.hand + 1) % sameShardCap
			s.of[key] = sameModelMemo{rest[:len(k)], rest[len(k):]}
		}
		s.mu.Unlock()
	}
	return k, date
}

// sameShards holds SameModel's answer for ids it spells anew (gpt-5.4 is
// gpt-5-4, GPT-6 Sol gpt-6-sol): the catalog's lookups ask it of a model
// once for each thing they look up (its window, reply limit, images,
// maker, release), and each answer was a copy of the id, ~15% of a
// Providers refresh's allocations. An id it answers with a part of itself
// (most) isn't held.
//
// Sharded (64 × 256 = 16,384 entries, ~4 KB ring buffer per shard so shards
// never share a cache line) with O(1) FIFO ring eviction and non-blocking
// TryLock writes, replacing the earlier single-lock 2048-entry full-map wipe
// that thrashed and formed writer-preferring RWMutex convoys on multi-provider
// catalogs with >2,048 spelledAnew() model IDs (#10938).
const (
	sameShardCount = 64
	sameShardCap   = 256
	sameMemoCap    = sameShardCount * sameShardCap
)

type sameModelMemo struct{ k, date string }

type sameModelShard struct {
	mu   sync.RWMutex
	of   map[string]sameModelMemo
	ring [sameShardCap]string
	hand int
}

var sameShards [sameShardCount]sameModelShard

// sameShardIndex hashes id with FNV-1a without allocating.
func sameShardIndex(id string) int {
	var h uint32 = 2166136261
	for i := 0; i < len(id); i++ {
		h ^= uint32(id[i])
		h *= 16777619
	}
	return int(h & (sameShardCount - 1))
}

func sameMemoLen() int {
	total := 0
	for i := range sameShards {
		s := &sameShards[i]
		s.mu.RLock()
		total += len(s.of)
		s.mu.RUnlock()
	}
	return total
}

// spelledAnew is whether sameModelOf may answer id with a new string, not
// a part of id: an upper-case letter, a gap modelGaps rewrites, or a
// version's dot. It only decides whether the answer is held; a wrong
// guess costs a copy, never a different answer.
func spelledAnew(id string) bool {
	for i := 0; i < len(id); i++ {
		if c := id[i]; c >= 'A' && c <= 'Z' || c >= 0x80 {
			return true
		}
	}
	k := strings.TrimSpace(id)
	if i := strings.LastIndex(k, "/"); i >= 0 {
		k = k[i+1:]
	}
	return !singleDashes(k) || versionDot(k, 1) > 0
}

// sameModelOf is sameModelDated, worked out.
func sameModelOf(id string) (string, string) {
	k := strings.ToLower(strings.TrimSpace(id))
	if i := strings.LastIndex(k, "/"); i >= 0 {
		k = k[i+1:]
	}
	// most ids have no gap but single dashes and no version dot: the
	// Providers page asks this of every model of every list, and each was
	// copied twice and matched against modelGaps all the same
	if !singleDashes(k) {
		k = modelGaps.ReplaceAllString(k, "-")
	}
	k = strings.Trim(k, "-")
	if i := versionDot(k, 1); i > 0 {
		b := []byte(k)
		for ; i+1 < len(b); i++ {
			if (b[i] == '.' || b[i] == 'p') && digit(b[i-1]) && digit(b[i+1]) {
				b[i] = '-'
			}
		}
		// b is never written again: one copy, not two
		k = unsafe.String(&b[0], len(b))
	}
	if i := strings.LastIndexAny(k, "-@"); i > 0 && snapshotDate(k[i+1:]) {
		return k[:i], k[i+1:]
	}
	return k, ""
}

// snapshotDate is whether s is the date a vendor dates a snapshot of a
// model by: YYYYMMDD from 2000 on, or Ark's YYMMDD from 2023 on, with a
// month and a day that are one.
func snapshotDate(s string) bool {
	if strings.Trim(s, "0123456789") != "" {
		return false
	}
	switch {
	case len(s) == 8 && strings.HasPrefix(s, "20"):
		return true
	case len(s) == 6:
		yy, mm, dd := atoi2(s[0:2]), atoi2(s[2:4]), atoi2(s[4:6])
		return yy >= 23 && yy <= 39 && mm >= 1 && mm <= 12 && dd >= 1 && dd <= 31
	}
	return false
}

// undated is a SameModel name without OpenAI's dashed snapshot date, and
// whether it had one: gpt-6-1-sol-2026-09-29 is gpt-6-1-sol. Only a day
// that is one, from 2000 on, counts: -2026-13-01, -2026-02-31, -2026-09
// and -09-2025 are no date. SameModel keeps this date (a pinned snapshot
// whose group agents may name); the catalog's lookups drop it last
// (normalFor), so a snapshot it doesn't list has its model's window.
func undated(k string) (string, bool) {
	const n = len("-2006-01-02")
	if len(k) <= n || k[len(k)-n] != '-' || !strings.HasPrefix(k[len(k)-n+1:], "20") {
		return "", false
	}
	if _, err := time.Parse("2006-01-02", k[len(k)-n+1:]); err != nil {
		return "", false
	}
	return k[:len(k)-n], true
}

// modelGaps are what SameModel spells as one "-": a run of spaces (a
// no-break one too), "_" and "-".
var modelGaps = lazyre.New(`[\s\p{Zs}_-]+`)

// singleDashes is whether modelGaps leaves k as it is: no gap in it but
// single "-"s.
//
// Read a byte at a time: of ASCII, only " " is a space separator, and
// unicode.Is for every letter of every id was 4% of a Providers poll.
func singleDashes(k string) bool {
	for i := 0; i < len(k); {
		c := k[i]
		if c >= utf8.RuneSelf {
			r, n := utf8.DecodeRuneInString(k[i:])
			if unicode.Is(unicode.Zs, r) {
				return false
			}
			i += n
			continue
		}
		switch c {
		case '_', ' ', '\t', '\n', '\f', '\r':
			return false
		case '-':
			if i+1 < len(k) && k[i+1] == '-' {
				return false
			}
		}
		i++
	}
	return true
}

// versionDot is the first index from i of a version's dot (or "p") in k,
// between two digits, 0 with none.
func versionDot(k string, i int) int {
	for ; i+1 < len(k); i++ {
		if (k[i] == '.' || k[i] == 'p') && digit(k[i-1]) && digit(k[i+1]) {
			return i
		}
	}
	return 0
}

func atoi2(s string) int { return int(s[0]-'0')*10 + int(s[1]-'0') }

func digit(c byte) bool { return c >= '0' && c <= '9' }
