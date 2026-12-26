package gateway

import (
	"github.com/yetone/magpie/internal/provider"
)

// An upstream on Anthropic's Messages API counts input_tokens as the part
// of the prompt that was neither read from the cache nor written to it,
// and a reply's whole prompt is input plus cache read plus cache write
// (Usage.prompt). A relay that serves another vendor's model behind a
// Messages endpoint can copy OpenAI's prompt_tokens, which takes the
// cache in, into input_tokens and the cached tokens into
// cache_read_input_tokens beside it. Booked as Anthropic counts, such a
// reply's cache was counted twice: once inside its input, at the input's
// price, and again as read (@LaooooooSong on X, OpenKodo's Messages
// endpoint and deepseek-v4.1-flash-1017: 336 Claude Code calls booked as
// 13M input beside 12.9M read, $2.29, where OpenKodo counts 13M of prompt
// with 12.7M of it cached and charges $0.35).
//
// The reply alone can't tell the two counts apart, but the request can:
// magpie knows about how long the prompt it sent was (estimate). A reply
// whose input is at least its cache, the cache most of it, and whose input
// alone is about the prompt magpie sent, took its cache in: input plus the
// cache would be close to twice the prompt. Its input is then what the
// cache leaves (cacheTakenOut). An upstream that ever answers with less
// input than cache counts as Anthropic does (an input that holds its cache
// is never less than it), and its model's replies are taken as told from
// then on (cacheApart), so a vendor that counts the Anthropic way is left
// alone after its first warm reply, whatever the estimate says.

// cacheMost is how much of a reply's input its cache must be, as a share
// (3/4), before the input is asked whether it holds it: below it the two
// readings are too close for an estimate from sizes to tell apart, and
// counting the cache twice costs the least.
const cacheMostNum, cacheMostDen = 3, 4

// estimateSlack is how far over the input the estimate may be, as a share
// (6/5), and the input still be the whole prompt. Read the other way, an
// input that holds no cache would need an estimate under 6/5 / 7/4 ≈ 0.69
// of the real prompt to be taken for one, where estimate's chars/4 is
// 0.75 to 1 of it for code and prose.
const estimateSlackNum, estimateSlackDen = 6, 5

// cacheTakenOut is u with what was read from the cache and written to it
// taken out of its input, when u is an Anthropic-wire reply whose input
// held them (see above), est the prompt's estimated tokens; u as it was
// otherwise.
func cacheTakenOut(u Usage, est int) (Usage, bool) {
	c := u.CacheRead + u.CacheWrite
	if c <= 0 || u.Input < c || est <= 0 {
		return u, false
	}
	if c*cacheMostDen < u.Input*cacheMostNum {
		return u, false
	}
	if est*estimateSlackDen > u.Input*estimateSlackNum {
		return u, false
	}
	u.Input -= c
	return u, true
}

// cacheApart says an Anthropic-wire reply counted its input apart from
// its cache, as Anthropic does: less input than cache, which an input
// holding the cache can never be.
func cacheApart(u Usage) bool {
	c := u.CacheRead + u.CacheWrite
	return c > 0 && u.Input < c
}

// promptEstimate is estimate's tokens for body, a request in proto, with
// each image at imageTokens (estimate reads no image's bytes); 0 when it
// can't be read, or carries a file, whose tokens no size says.
func promptEstimate(proto provider.Protocol, body []byte) int {
	req, err := parseIn(proto, body, false)
	if err != nil || req == nil {
		return 0
	}
	n, whole := estimateWithImages(req)
	if !whole {
		return 0
	}
	return n
}

// estimateWithImages is estimate's tokens for req with each image at
// imageTokens, and whether that is all of it: false for a request that
// carries a file or audio, whose tokens no size says, left out of n.
func estimateWithImages(req *Request) (n int, whole bool) {
	images := 0
	whole = true
	for _, m := range req.Messages {
		for _, p := range m.Parts {
			switch p.Kind {
			case File:
				whole = false
			case Image:
				images++
			}
			for _, im := range p.Images {
				if im.Kind == File {
					whole = false
					continue
				}
				images++
			}
			if len(p.Audio) > 0 {
				whole = false
			}
		}
	}
	return estimate(req) + images*imageTokens, whole
}

// countsApart says whether p's model has counted its cache apart from its
// input before: cacheOnce then changes none of its answers.
//
// id is the provider's ID, not the provider: a try asks it from a func kept
// past the try, and the whole provider, some 3 KB, was moved to the heap
// for that at every one.
func (s *Server) countsApart(id, model string) bool {
	_, apart := s.cacheApart.Load(id + "\x00" + model)
	return apart
}

// cacheOnce books an answer from p's model on the Anthropic wire with its
// cache counted once (cacheTakenOut). An answer that counted it apart
// marks the model as one that does (cacheApart), and is never changed.
func (s *Server) cacheOnce(p provider.Provider, model string, from provider.Protocol, body []byte, u Usage) Usage {
	if cacheApart(u) {
		s.cacheApart.Store(p.ID+"\x00"+model, true)
		return u
	}
	if s.countsApart(p.ID, model) {
		return u
	}
	c := u.CacheRead + u.CacheWrite
	// the cheap checks first: most replies of a vendor that counts the
	// Anthropic way leave here, and the request is never parsed
	if c <= 0 || u.Input < c || c*cacheMostDen < u.Input*cacheMostNum {
		return u
	}
	out, _ := cacheTakenOut(u, promptEstimate(from, body))
	return out
}
