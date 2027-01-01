package urlmemo

import (
	"fmt"
	"math/rand/v2"
	"net/url"
	"reflect"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

var samples = []string{
	"", " ", "https://api.minimaxi.com/v1", "https://API.MiniMax.io/anthropic",
	"http://127.0.0.1:3425/v1", "http://[::1]:8080", "localhost:3425",
	"https://user:pa%20ss@relay.example.com/v1?x=1#f", "::bad", "http://a b",
	"https://ark.cn-beijing.volces.com/api/v3", "https://ai-gateway.vercel.sh/v1",
	"%zz", "https://host/%e4%b8%ad", "mailto:a@b",
}

// Parse answers what url.Parse answers, the first time and every time
// after, past the memo's cap too.
func TestParseAsURLParse(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	all := append([]string(nil), samples...)
	for range 3 * memoCap {
		all = append(all, fmt.Sprintf("https://h%d.example.com:%d/v%d", r.IntN(3000), 1000+r.IntN(9), r.IntN(3)))
	}
	for round := range 3 {
		for _, raw := range all {
			got, gotErr := Parse(raw)
			want, wantErr := url.Parse(raw)
			if (gotErr == nil) != (wantErr == nil) {
				t.Fatalf("round %d: Parse(%q) error %v, url.Parse %v", round, raw, gotErr, wantErr)
			}
			if wantErr != nil {
				if gotErr.Error() != wantErr.Error() {
					t.Fatalf("round %d: Parse(%q) error %q, want %q", round, raw, gotErr, wantErr)
				}
				continue
			}
			if !reflect.DeepEqual(got, *want) {
				t.Fatalf("round %d: Parse(%q) = %#v, want %#v", round, raw, got, *want)
			}
		}
		memo.RLock()
		n := len(memo.of)
		memo.RUnlock()
		if n > memoCap {
			t.Fatalf("%d held, more than %d", n, memoCap)
		}
	}
}

// What a caller does to its URL is its own: the next Parse is as before.
func TestParseGivesACopy(t *testing.T) {
	u, _ := Parse("https://relay.example.com/v1")
	u.Host, u.Path = "other", "/changed"
	again, _ := Parse("https://relay.example.com/v1")
	if again.Host != "relay.example.com" || again.Path != "/v1" {
		t.Fatalf("held URL changed by a caller: %#v", again)
	}
}

// A URL asked for again is not parsed again: url.Parse made two
// allocations a base (the URL and its host), ~500 a Providers refresh.
func TestParseAgainMakesNothing(t *testing.T) {
	if raceOn {
		t.Skip("allocations differ under -race")
	}
	for _, raw := range []string{"https://api.minimaxi.com/v1", "http://127.0.0.1:3425/v1", "::bad"} {
		Parse(raw)
		if n := testenv.AllocsPerRun(100, func() { Parse(raw) }); n != 0 {
			t.Fatalf("Parse(%q) again: %v allocations, want none", raw, n)
		}
	}
}

func TestParseConcurrently(t *testing.T) {
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 3000 {
				raw := fmt.Sprintf("https://h%d.example.com/v1", (i*7+g)%1500)
				if u, err := Parse(raw); err != nil || u.Path != "/v1" {
					t.Errorf("Parse(%q) = %v, %v", raw, u, err)
					return
				}
			}
		}()
	}
	wg.Wait()
}
