package pii

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/redact"
)

// Eight agents, each at a million tokens: 3,400 texts and pieces of texts a
// conversation (measured: 27,320 in eight of 3.5 MB). Every ten minutes
// redact asks about all of each again (cleanFor), one conversation after
// another. Every model's cache holds them all: nothing is read twice, and
// what is found in each text is what a first reading finds. With room for
// 20,000 the texts asked about were always the ones just dropped, and a
// Bounded request went without the finds of all but one chunk of them.
func TestEightLongConversationsFitTheCache(t *testing.T) {
	ext := newExternalModel("x", "histories", externalLaunch{})
	for name, max := range map[string]int{"privacy filter": pf.cache.max, "astrlink guard": guardBackend.cache.max, "external": ext.backend.cache.max} {
		t.Run(name, func(t *testing.T) {
			r := newReader(t, guardChunk)
			r.cache = newLRU(max)
			var talks [8][]string
			for c := range talks {
				for i := range 3400 {
					s := fmt.Sprintf("part %d of what agent %d said", i, c)
					if i%50 == 7 {
						s += " to Alice"
					}
					talks[c] = append(talks[c], s)
				}
			}
			var first [8][][]redact.Found
			for c, texts := range talks {
				got, err := r.find(context.Background(), texts)
				if err != nil {
					t.Fatal(err)
				}
				first[c] = got
			}
			fresh, _ := r.classify(talks[3])
			if !slices.EqualFunc(first[3], fresh, slices.Equal) {
				t.Fatal("what is kept is not what the model finds")
			}
			r.mu.Lock()
			r.asked = nil
			r.mu.Unlock()
			for walk := range 2 {
				for c, texts := range talks {
					got, err := r.find(Bounded(context.Background()), texts)
					r.readers.Wait()
					if err != nil {
						t.Fatal(err)
					}
					if !slices.EqualFunc(got, first[c], slices.Equal) {
						t.Errorf("walk %d, agent %d: not the finds of the first reading", walk+2, c)
					}
				}
			}
			if n, reads := r.bytes(); reads > 0 {
				t.Errorf("%d texts (%d bytes) read a second time", reads, n)
			}
		})
	}
}
