package gateway

import (
	"encoding/json"
	"math/rand/v2"
	"testing"
	"time"
)

// TestSavedStickAsJSONWritesIt: a conversation goes into affinity.json
// byte for byte as json.Marshal writes its savedStick: every field set
// or left out, strings json escapes (HTML, control, invalid UTF-8,
// U+2028), times in zones and at a nanosecond; a year json can't write
// is an error, as json's is.
func TestSavedStickAsJSONWritesIt(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 11))
	strs := []string{"", "a", "claude-opus-5-5", "agy-tui@someone@example.com", `"q" \ /`, "<b>&</b>", "\x00\x1f\t\n\r\b\f", "é 中文", "\xff\xfe bad", "  ", "provider-3/acct-9"}
	zones := []*time.Location{time.UTC, time.FixedZone("", 8*3600), time.FixedZone("X", -(3*3600 + 30*60)), time.Local}
	str := func() string {
		if rng.IntN(3) == 0 {
			return ""
		}
		return strs[rng.IntN(len(strs))] + strs[rng.IntN(len(strs))]
	}
	num := func() int {
		switch rng.IntN(4) {
		case 0:
			return 0
		case 1:
			return -rng.IntN(1000)
		}
		return rng.IntN(1 << 40)
	}
	when := func() time.Time {
		if rng.IntN(4) == 0 {
			return time.Time{}
		}
		t := time.Unix(rng.Int64N(4e9), rng.Int64N(1e9)).In(zones[rng.IntN(len(zones))])
		if rng.IntN(3) == 0 {
			t = t.Truncate(time.Second)
		}
		if rng.IntN(5) == 0 {
			t = time.Now() // with a monotonic reading
		}
		return t
	}
	var b []byte
	for range 20000 {
		st := stick{rest: str(), who: str(), model: str(), effort: str(), turn: num(), at: when(), cacheRead: num(), cacheWrite: num(),
			hour: hourCache{tokens: num(), at: when()}, stoodIn: rng.IntN(2) == 0, probed: rng.IntN(2) == 0, pin: str(), turnFor: time.Duration(num()), summed: rng.Uint64N(3) * rng.Uint64(), moved: rng.IntN(2) == 0}
		sv := savedStick{st.rest, st.who, st.model, st.effort, st.turn, st.at, st.cacheRead, st.cacheWrite, st.hour.tokens, st.hour.at, st.stoodIn, st.pin, st.probed, st.turnFor, st.summed, st.moved}
		want, err := json.Marshal(&sv)
		if err != nil {
			t.Fatal(err)
		}
		b, err = appendSavedStick(b[:0], &st)
		if err != nil || string(b) != string(want) {
			t.Fatalf("written as %s (%v), json writes %s", b, err, want)
		}
	}
	for _, st := range []stick{{at: time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)}, {at: time.Now(), hour: hourCache{at: time.Date(-1, 1, 1, 0, 0, 0, 0, time.UTC)}}} {
		sv := savedStick{At: st.at, CacheHourAt: st.hour.at}
		if _, err := json.Marshal(&sv); err == nil {
			t.Fatalf("json writes %v", st.at)
		}
		if _, err := appendSavedStick(nil, &st); err == nil {
			t.Fatalf("a time json can't write, %v %v, written", st.at, st.hour.at)
		}
	}
}
