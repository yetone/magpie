package usage

import (
	"bytes"
	"cmp"
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
	"unique"
)

// MinRankTokens is the fewest output tokens a request has to write to count
// in the model speed ranking: a short reply is nearly all wait, and its
// speed and first token say little about the model. The ranking's tooltip
// says the same number.
const MinRankTokens = 100

// ModelSpeed is one model's place in the speed ranking: the median of its
// requests' output tokens a second after the first, and of the wait for the
// first token, over the requests that count. Median, so one stalled or one
// burst reply doesn't move it. Both are read off a histogram of 2% bins, so
// a median is within 1% of the exact one.
type ModelSpeed struct {
	Model string `json:"model"`
	// Asked is the router the requests asked for when Model is the model
	// it picked (Picked): each model a router answered with is a row of
	// its own, "auto → glm-5p3", as in the Usage page's Models list
	Asked string `json:"asked,omitempty"`
	// Requests are the requests that counted: answered, streamed and timed,
	// of MinRankTokens or more
	Requests int `json:"requests"`
	// Speed is the median tokens a second (Row.Decode's), over SpeedN
	// requests whose speed was measured; 0 for none
	Speed  float64 `json:"tps,omitempty"`
	SpeedN int     `json:"tps_n,omitempty"`
	// TTFT is the median ms to the first token, over Requests
	TTFT int64 `json:"ttft_ms,omitempty"`
	// Took is the median ms each request took in all (Row.Millis), its
	// first token's wait and the writing after it, over Requests
	// (Jiabubu on Discord: what a request costs in time, beside its
	// first token)
	Took int64 `json:"ms,omitempty"`
}

// speedHist counts values by the 2% bin they fall in, so a chunk of
// hundreds of thousands of requests is a few hundred numbers, and a page
// adds the chunks' up instead of sorting every request's. The bins are
// kept in order, 8 bytes each: a map of them took two to three times
// that, and every chunk's part keeps one for each model it ran (#2278).
// On disk it is the JSON object a map of bin to count was.
type speedHist []histCount

type histCount struct {
	bin uint16
	n   uint32
}

// inc counts n more values in bin b.
func (h *speedHist) inc(b uint16, n uint32) {
	i, ok := slices.BinarySearchFunc(*h, b, func(c histCount, b uint16) int { return cmp.Compare(c.bin, b) })
	if ok {
		(*h)[i].n += n
		return
	}
	*h = slices.Insert(*h, i, histCount{b, n})
}

func (h speedHist) MarshalJSON() ([]byte, error) {
	out := []byte{'{'}
	for i, c := range h {
		if i > 0 {
			out = append(out, ',')
		}
		out = append(out, '"')
		out = strconv.AppendUint(out, uint64(c.bin), 10)
		out = append(out, '"', ':')
		out = strconv.AppendUint(out, uint64(c.n), 10)
	}
	return append(out, '}'), nil
}

// UnmarshalJSON reads what MarshalJSON wrote straight into the bins: a
// map first took most of a page file's read (~13 MB for an 11 MB file),
// one for every cell's speeds. Anything else, a map's order or spaces,
// is read through the map.
func (h *speedHist) UnmarshalJSON(b []byte) error {
	if out, ok := readHist(b); ok {
		*h = out
		return nil
	}
	var m map[uint16]uint32
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	out := make(speedHist, 0, len(m))
	for bin, n := range m {
		out = append(out, histCount{bin, n})
	}
	slices.SortFunc(out, func(a, b histCount) int { return cmp.Compare(a.bin, b.bin) })
	*h = out
	return nil
}

// readHist is b as MarshalJSON writes it, bins rising, or false.
func readHist(b []byte) (speedHist, bool) {
	if len(b) < 2 || b[0] != '{' || b[len(b)-1] != '}' {
		return nil, false
	}
	out := make(speedHist, 0, bytes.Count(b, []byte{':'}))
	i, end := 1, len(b)-1
	digits := func(limit uint64) (uint64, bool) {
		at := i
		var v uint64
		for i < end && b[i] >= '0' && b[i] <= '9' {
			if v = v*10 + uint64(b[i]-'0'); v > limit {
				return 0, false
			}
			i++
		}
		return v, i > at && (b[at] != '0' || i-at == 1)
	}
	for i < end {
		if len(out) > 0 {
			if b[i] != ',' {
				return nil, false
			}
			i++
		}
		if i >= end || b[i] != '"' {
			return nil, false
		}
		i++
		bin, ok := digits(math.MaxUint16)
		if !ok || i+1 >= end || b[i] != '"' || b[i+1] != ':' {
			return nil, false
		}
		i += 2
		n, ok := digits(math.MaxUint32)
		if !ok || len(out) > 0 && out[len(out)-1].bin >= uint16(bin) {
			return nil, false
		}
		out = append(out, histCount{uint16(bin), uint32(n)})
	}
	return out, true
}

const (
	histStep = 1.02
	// histZero is the bin of 1: values from ~0.0003 to ~10^8 have one
	histZero = 400
)

var histLog = math.Log(histStep)

func histBin(v float64) uint16 {
	b := math.Floor(math.Log(v)/histLog) + histZero
	return uint16(min(max(b, 0), math.MaxUint16))
}

// histValue is the middle of bin b.
func histValue(b uint16) float64 {
	return math.Exp((float64(b) - histZero + 0.5) * histLog)
}

func (h speedHist) total() (n int) {
	for _, c := range h {
		n += int(c.n)
	}
	return n
}

// median is the middle of the values counted, the mean of the two middle
// ones for an even count; 0 for none.
func (h speedHist) median() float64 {
	n := h.total()
	if n == 0 {
		return 0
	}
	lo, hi := (n-1)/2, n/2
	var got, seen int
	var sum float64
	for _, c := range h {
		next := seen + int(c.n)
		if lo >= seen && lo < next {
			sum += histValue(c.bin)
			got++
		}
		if hi >= seen && hi < next {
			sum += histValue(c.bin)
			got++
		}
		seen = next
	}
	return sum / float64(got)
}

// Rates are the speeds a Totals' replies wrote at, each its own, in
// histograms of 2% bins: Speed the measured ones' (Row.Decode), Floor the
// floors of those read from session files (Row.Floor). A sum's speed is
// their median, as a ranking's is (ModelSpeed), so it is the figure most
// of its rows show: tokens over summed time let a few replies held for
// minutes before their first token outweigh hundreds that streamed. A
// Rates is never changed once made, only replaced: a Totals is copied by
// value, and the copies share it.
type Rates struct {
	Speed speedHist `json:"s,omitempty"`
	Floor speedHist `json:"f,omitempty"`
}

// rateBin is the bin of n tokens over ms.
func rateBin(n int, ms int64) uint16 { return histBin(float64(n) * 1000 / float64(ms)) }

// plus is r and o counted together, a new Rates when both have any.
func (r *Rates) plus(o *Rates) *Rates {
	switch {
	case o == nil:
		return r
	case r == nil:
		return o
	}
	return &Rates{Speed: r.Speed.plus(o.Speed), Floor: r.Floor.plus(o.Floor)}
}

// withSpeed is r with one more measured speed, n tokens over ms.
func (r *Rates) withSpeed(n int, ms int64) *Rates {
	return r.plus(&Rates{Speed: speedHist{{rateBin(n, ms), 1}}})
}

// withFloor is r with one more floor, n tokens over ms.
func (r *Rates) withFloor(n int, ms int64) *Rates {
	return r.plus(&Rates{Floor: speedHist{{rateBin(n, ms), 1}}})
}

// ProviderSpeed is one model's place on one provider: its speed as
// ModelSpeed's, over that provider's requests, and how its tries there
// went. Facts only: a failed try may be the agent's request as much as
// the provider, and a reply naming another model may be a name the
// provider's list doesn't give.
type ProviderSpeed struct {
	ModelSpeed
	Provider string `json:"provider"`
	// Tries are the tries sent to the provider for the model, not
	// rejected before sending, a probe or canceled by the agent
	Tries int `json:"tries"`
	// Failed are those of Tries that failed, handed on to another
	// provider or not (Row.Failed, Row.HandedOn)
	Failed int `json:"failed,omitempty"`
	// Swapped are those of Tries whose reply named another model than
	// the one asked for (Row.Swapped)
	Swapped int `json:"swapped,omitempty"`
}

// modelHist is what one model's counted requests measured on one
// provider, and how its tries there went.
type modelHist struct {
	Requests int       `json:"n"`
	Speed    speedHist `json:"s,omitempty"`
	TTFT     speedHist `json:"t,omitempty"`
	Took     speedHist `json:"d,omitempty"`
	Tries    int       `json:"r,omitempty"`
	Failed   int       `json:"f,omitempty"`
	Swapped  int       `json:"w,omitempty"`
}

// speedRank collects the histograms of every model on every provider,
// keyed rankKey; a chunk keeps its own (chunkPart.speeds) and a page
// merges those of the chunks it reads.
type speedRank map[string]*modelHist

// rankKey is model and provider as one key of a speedRank.
func rankKey(model, provider string) string { return model + "\x00" + provider }

// rankedModel is the model a row is ranked under: its own, or for a
// router's call the router and the model it picked (Picked), "auto →
// glm-5p3", which speedOf tells apart again (shisheng00 on X: Fireworks
// Nexus's auto was one row of the table whichever model answered).
func rankedModel(model, served string) string {
	if p := Picked(model, served); p != "" {
		return strings.ToLower(model) + pickedArrow + strings.ToLower(p)
	}
	return strings.ToLower(model)
}

// rankOf is the model and provider of a rankKey.
func rankOf(k string) (model, provider string) {
	model, provider, _ = strings.Cut(k, "\x00")
	return model, provider
}

func (s speedRank) of(key string) *modelHist {
	m := s[key]
	if m == nil {
		m = &modelHist{}
		// unique's copy, so a chunk's part holds none of the chunk's strings
		s[unique.Make(key).Value()] = m
	}
	return m
}

// add counts r's try on its provider, when it is not rejected or canceled;
// and its speed when it is fair to rank by: not a try handed on to
// another, not failed, its first token timed, and it wrote MinRankTokens
// or more.
func (s speedRank) add(r *Row) {
	if r.IsRejected() || r.Canceled() {
		return
	}
	m := s.of(rankKey(rankedModel(r.Model, r.Served), r.Provider))
	m.Tries++
	switch {
	case r.HandedOn || r.Failed():
		m.Failed++
		return
	case r.Swapped:
		m.Swapped++
	}
	if r.TTFT <= 0 || r.Output < MinRankTokens {
		return
	}
	m.Requests++
	m.TTFT.inc(histBin(float64(r.TTFT)), 1)
	if r.Millis > 0 {
		m.Took.inc(histBin(float64(r.Millis)), 1)
	}
	if n, w := r.Decode(); w > 0 && n >= MinRankTokens {
		m.Speed.inc(histBin(float64(n)*1000/float64(w)), 1)
	}
}

// merge adds o's counts to s's.
func (s speedRank) merge(o speedRank) {
	for k, x := range o {
		m := s.of(k)
		m.Requests += x.Requests
		m.Tries += x.Tries
		m.Failed += x.Failed
		m.Swapped += x.Swapped
		m.Speed = m.Speed.plus(x.Speed)
		m.TTFT = m.TTFT.plus(x.TTFT)
		m.Took = m.Took.plus(x.Took)
	}
}

// plus is h with o's counts added, both in order, merged in one pass.
func (h speedHist) plus(o speedHist) speedHist {
	switch {
	case len(o) == 0:
		return h
	case len(h) == 0:
		return slices.Clone(o)
	}
	out := make(speedHist, 0, len(h)+len(o))
	i, j := 0, 0
	for i < len(h) && j < len(o) {
		switch a, b := h[i], o[j]; {
		case a.bin < b.bin:
			out = append(out, a)
			i++
		case a.bin > b.bin:
			out = append(out, b)
			j++
		default:
			out = append(out, histCount{a.bin, a.n + b.n})
			i++
			j++
		}
	}
	out = append(append(out, h[i:]...), o[j:]...)
	return slices.Clip(out)
}

// add counts o's values in h too, in place, growing h as append does: h
// is its holder's alone, shared with nothing. A sum built over many cells
// counts into one histogram this way; plus makes a new one each time,
// which a Rates needs, since it is shared once made.
func (h *speedHist) add(o speedHist) {
	if len(o) == 0 {
		return
	}
	a := *h
	if len(a) == 0 {
		*h = append(a, o...)
		return
	}
	extra, i := 0, 0
	for _, c := range o {
		for i < len(a) && a[i].bin < c.bin {
			i++
		}
		if i == len(a) || a[i].bin != c.bin {
			extra++
		}
	}
	if extra == 0 {
		i = 0
		for _, c := range o {
			for a[i].bin < c.bin {
				i++
			}
			a[i].n += c.n
		}
		return
	}
	n := len(a)
	a = slices.Grow(a, extra)[:n+extra]
	// from the back, so each value moves once and none is read after it
	// is written over
	i, j := n-1, len(o)-1
	for k := len(a) - 1; j >= 0; k-- {
		switch {
		case i >= 0 && a[i].bin > o[j].bin:
			a[k] = a[i]
			i--
		case i >= 0 && a[i].bin == o[j].bin:
			a[k] = histCount{a[i].bin, a[i].n + o[j].n}
			i--
			j--
		default:
			a[k] = o[j]
			j--
		}
	}
	*h = a
}

// ownRates are the Rates a page's builder made for the sums it holds,
// each held by one sum alone while it is built: their counts go in in
// place. Rates.plus makes a new Rates for every cell a sum adds, copying
// the sum's histograms each time (~40% of what a warm Usage page
// allocated). Once the sums are built, nothing counts into them again,
// and they are Rates as any other, never changed.
type ownRates map[*Rates]bool

// plus counts d in t, as t.plus(d) does.
func (o ownRates) plus(t, d *Totals) {
	r, dr := t.Rates, d.Rates
	if r == nil || dr == nil {
		t.plus(d) // takes d's Rates as they are, or keeps t's
		return
	}
	if !o[r] {
		r = &Rates{Speed: slices.Clone(r.Speed), Floor: slices.Clone(r.Floor)}
		o[r] = true
	}
	t.Rates = nil
	t.plus(d)
	t.Rates = r
	r.Speed.add(dr.Speed)
	r.Floor.add(dr.Floor)
}

// done lets go of the room the Rates grew into, past a quarter.
func (o ownRates) done() {
	for r := range o {
		if cap(r.Speed) > len(r.Speed)+len(r.Speed)/4 {
			r.Speed = slices.Clone(r.Speed)
		}
		if cap(r.Floor) > len(r.Floor)+len(r.Floor)/4 {
			r.Floor = slices.Clone(r.Floor)
		}
	}
}

// clip lets go of the room s's histograms grew into: a chunk's part
// keeps them for as long as the chunk is read.
func (s speedRank) clip() {
	for _, m := range s {
		m.Speed, m.TTFT, m.Took = slices.Clip(m.Speed), slices.Clip(m.TTFT), slices.Clip(m.Took)
	}
}

// speedOf is m's medians as model's ModelSpeed, model as rankedModel
// gives it.
func (m *modelHist) speedOf(model string) ModelSpeed {
	var asked string
	if a, p, ok := strings.Cut(model, pickedArrow); ok && a != "" && p != "" {
		asked, model = a, p
	}
	return ModelSpeed{
		Model: model, Asked: asked, Requests: m.Requests, SpeedN: m.Speed.total(),
		TTFT: int64(m.TTFT.median() + 0.5), Took: int64(m.Took.median() + 0.5), Speed: m.Speed.median(),
	}
}

// ranked is the model m's requests were ranked under (rankedModel).
func (m ModelSpeed) ranked() string {
	if m.Asked != "" {
		return m.Asked + pickedArrow + m.Model
	}
	return m.Model
}

// result is the ranking of models, every provider's requests together,
// the fastest first; models whose speed wasn't measured follow, the one
// with more requests first. A model with no request that counted isn't
// in it.
func (s speedRank) result() []ModelSpeed {
	byModel := speedRank{}
	for k, x := range s {
		if x.Requests == 0 {
			continue
		}
		model, _ := rankOf(k)
		byModel.merge(speedRank{model: x})
	}
	out := make([]ModelSpeed, 0, len(byModel))
	for model, m := range byModel {
		out = append(out, m.speedOf(model))
	}
	slices.SortFunc(out, fasterFirst)
	return out
}

// providers is each model on each provider it was tried on, a model's
// fastest provider first, and the models in the order of result.
func (s speedRank) providers() []ProviderSpeed {
	out := make([]ProviderSpeed, 0, len(s))
	for k, m := range s {
		model, prov := rankOf(k)
		out = append(out, ProviderSpeed{ModelSpeed: m.speedOf(model), Provider: prov, Tries: m.Tries, Failed: m.Failed, Swapped: m.Swapped})
	}
	place := map[string]int{}
	for i, m := range s.result() {
		place[m.ranked()] = i + 1
	}
	slices.SortFunc(out, func(a, b ProviderSpeed) int {
		pa, pb := place[a.ranked()], place[b.ranked()]
		switch {
		case pa != pb:
			// models without a counted request last
			if pa == 0 || pb != 0 && pa > pb {
				return 1
			}
			return -1
		case a.ranked() != b.ranked():
			return strings.Compare(a.ranked(), b.ranked())
		}
		if c := fasterFirst(a.ModelSpeed, b.ModelSpeed); c != 0 {
			return c
		}
		if a.Tries != b.Tries {
			return b.Tries - a.Tries
		}
		return strings.Compare(a.Provider, b.Provider)
	})
	return out
}

// fasterFirst orders a ranking: the fastest first, then the one with
// more requests, then by name.
func fasterFirst(a, b ModelSpeed) int {
	switch {
	case a.Speed != b.Speed:
		if a.Speed > b.Speed {
			return -1
		}
		return 1
	case a.Requests != b.Requests:
		return b.Requests - a.Requests
	}
	return strings.Compare(a.ranked(), b.ranked())
}
