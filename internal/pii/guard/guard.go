// Package guard runs AstrLink Guard (QuantumNous/astrlink-guard,
// Apache-2.0), a token classifier for secrets and personal data in Chinese
// and English text: its int8 ONNX model (37 MB) read by onnx.go and run
// by bert.go on the CPU in Go, on an Apple silicon Mac by CoreML
// (coreml.go), or on Windows or Linux with an Intel NPU by Level Zero
// (npu.go), its tokenizer by tokenizer.go. Nothing is started.
package guard

import (
	"errors"
	"fmt"
	"iter"
	"math"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/yetone/magpie/internal/pii/guard/coreml"
	"github.com/yetone/magpie/internal/pii/guard/levelzero"
	"github.com/yetone/magpie/internal/shelf"
)

// labels are the model's BIO tags, by output index (its labels.json).
var labels = []string{"O",
	"B-email", "I-email", "B-phone", "I-phone", "B-account", "I-account",
	"B-payment_card", "I-payment_card", "B-ip_address", "I-ip_address",
	"B-url", "I-url", "B-common_secret", "I-common_secret",
	"B-private_address", "I-private_address", "B-private_date", "I-private_date",
	"B-private_person", "I-private_person"}

// Files are the model's files Load reads, in its folder.
var Files = []string{"model_int8.onnx", "model_int8.onnx_data", "tokenizer.json"}

// Model is the model, loaded.
type Model struct {
	tok *tokenizer
	net *net
	ml  *coreml.Model // nil where CoreML isn't, or couldn't be made
	// MLErr is why CoreML isn't used, on a Mac.
	MLErr error
	// mlFail is why CoreML's last read failed and bert.go read the window
	// instead; nil once one doesn't.
	mlFail atomic.Pointer[string]
	npu    *levelzero.Model // nil where no Intel NPU is, or it couldn't be opened
	hasNPU bool
	// NPUErr is why the Intel NPU isn't used, where one is present.
	NPUErr  error
	npuFail atomic.Pointer[string]
}

// HasNPU reports whether this computer has an Intel NPU the model tried to use.
func (m *Model) HasNPU() bool { return m.hasNPU }

// Backend is what reads the model now, as Settings › Privacy & Security names it:
// via "CoreML" on the device its compute plan puts most of the program
// on ("Neural Engine", "GPU" or "CPU"; "" where the plan can't be read),
// via "Level Zero" on an Intel NPU, or bert.go on the CPU (via ""), and
// then why not CoreML or the NPU where one is present: it
// couldn't be made, or its last read failed. Settings said "on the CPU"
// while CoreML read every window (yyhhyyyyyy on Discord, 10-27).
func (m *Model) Backend() (via, device string, err error) {
	if m.ml != nil {
		if e := m.mlFail.Load(); e != nil {
			return "", "CPU", errors.New(*e)
		}
		return "CoreML", m.ml.Device, nil
	}
	if m.npu != nil {
		if e := m.npuFail.Load(); e != nil {
			return "", "CPU", errors.New(*e)
		}
		return "Level Zero", m.npu.Device, nil
	}
	if coreml.Available {
		return "", "CPU", m.MLErr
	}
	if m.hasNPU {
		return "", "CPU", m.NPUErr
	}
	return "", "CPU", nil
}

// Span is what the model found: text[Start:End], a Label of its (email,
// phone, account, payment_card, ip_address, url, common_secret,
// private_address, private_date, private_person), and the least of its
// tokens' probabilities.
type Span struct {
	Start, End int
	Label      string
	Score      float64
}

// MinScore is the publisher's default threshold, under which masking
// drops a span unless the user set another (internal/masking).
const MinScore = 0.8

// Floor is the probability under which Find drops a span: the lowest
// threshold a user can set.
const Floor = 0.5

// window is how many tokens the model reads at once, besides <s> and
// </s>; a longer text is read in windows overlapping by overlap, each
// token labelled by the window it is furthest inside.
const (
	window  = maxPos - 2
	overlap = 128
)

// Load reads the model in dir.
func Load(dir string) (*Model, error) {
	tok, err := loadTokenizer(filepath.Join(dir, "tokenizer.json"), vocabSize)
	if err != nil {
		return nil, fmt.Errorf("tokenizer: %w", err)
	}
	nt, err := loadNet(filepath.Join(dir, "model_int8.onnx"))
	if err != nil {
		return nil, fmt.Errorf("model: %w", err)
	}
	if nt.labels != len(labels) {
		return nil, fmt.Errorf("model: %d labels, not %d", nt.labels, len(labels))
	}
	m := &Model{tok: tok, net: nt}
	m.ml, m.MLErr = openCoreML(dir, nt)
	if m.ml == nil {
		m.npu, m.hasNPU, m.NPUErr = openNPU(dir, nt)
		if m.npu != nil {
			if err := m.npuAgrees(); err != nil {
				m.npu.Close()
				m.npu, m.NPUErr = nil, err
			}
		}
	}
	return m, nil
}

// Close lets go of the CoreML program or the NPU graph the model reads
// on, at once and once, after a window being read on it: one read after
// is read on the CPU. Whoever loaded the model closes it when it lets the
// model go; nothing closes it on the garbage collector's say (#9335).
func (m *Model) Close() {
	if m.ml != nil {
		m.ml.Close()
	}
	if m.npu != nil {
		m.npu.Close()
	}
}

// logits are the network's scores for ids, from CoreML when it is there
// and the window is long enough to gain by it, else over procs goroutines
// (0: as many of cores as are free, holding them while it reads). They are
// in to when it is large enough.
func (m *Model) logits(ids []int, procs int, to []float32) []float32 {
	if m.ml != nil && len(ids) >= coremlMin {
		lg, err := coremlRead(m.ml, m.net, ids, to)
		switch {
		case err == nil:
			m.mlFail.Store(nil)
			return lg
		case !errors.Is(err, coreml.ErrClosed): // closed is let go, not failed
			e := err.Error()
			m.mlFail.Store(&e)
		}
	}
	if m.npu != nil && len(ids) >= npuMin {
		lg, err := npuRead(m.npu, m.net, ids, to)
		switch {
		case err == nil:
			m.npuFail.Store(nil)
			return lg
		case !errors.Is(err, levelzero.ErrClosed):
			e := err.Error()
			m.npuFail.Store(&e)
		}
	}
	if procs == 0 { // CoreML's reader: a core of cores, and all that are free
		procs = take(Cores())
		defer give(procs)
	}
	return m.net.logitsIn(to, ids, procs)
}

// Cores is how many cores the model reads on at most: half of them, and
// never more than 4. It reads beside the agents and everything else on
// the computer, and on all of them a long history unread kept every core
// busy for as long as requests came (xinvxueyuan and shensmart on Discord,
// 10-28: a 32-core Linux box spent 45 CPU seconds on each request).
func Cores() int { return max(1, min(4, runtime.GOMAXPROCS(0)/2)) }

// cores are the Cores() the model reads on, shared by every Find at once:
// a window read on the CPU holds one or more, so requests read side by
// side never take more than Cores() between them.
var cores = make(chan struct{}, Cores())

// take holds a core of cores, waiting for one, and up to want-1 more of
// those free now: how many it holds, to give back.
func take(want int) int {
	cores <- struct{}{}
	n := 1
	for n < want {
		select {
		case cores <- struct{}{}:
			n++
		default:
			return n
		}
	}
	return n
}

func give(n int) {
	for range n {
		<-cores
	}
}

// Find is what the model finds in text, at Floor, each span with its score.
// A text longer than a window is read a window at a time, overlapping.
// On the CPU those windows are read at once, one a core (of Cores()): a
// window's own matmuls split over the cores leave most of each idle in
// the steps between them (a 4-core server read a long prompt for minutes).
// Finds called at once share those cores (cores): a window takes one,
// waiting while others have them all, and splits its matmuls over as many
// more as are free, up to its share of them, so a lone short text is read
// on every core and several texts at once a core each.
func (m *Model) Find(text string) []Span {
	f := findings.Get()
	toks := f.enc.read(m.tok, text)
	if len(toks) == 0 {
		findings.Put(f)
		return nil
	}
	f.begin(len(toks))
	if m.ml != nil || m.npu != nil {
		for start := range windows(len(toks)) {
			f.lg = m.logits(f.window(toks[start:min(start+window, len(toks))]), 0, f.lg)
			f.take(f.lg, start)
		}
	} else {
		m.findCPU(f, toks)
	}
	spans := decode(toks, f.lab, f.prob)
	f.enc.rest()
	findings.Put(f)
	return spans
}

// windows are where the windows of n tokens start.
func windows(n int) iter.Seq[int] {
	return func(yield func(int) bool) {
		for start := 0; yield(start) && start+window < n; start += window - overlap {
		}
	}
}

// findCPU has f take toks' windows, read at once.
func (m *Model) findCPU(f *finding, toks []token) {
	starts := slices.Collect(windows(len(toks)))
	at := min(Cores(), len(starts))
	var mu sync.Mutex // f's, while the windows are read
	var next atomic.Int32
	var wg sync.WaitGroup
	var c carried
	for range at {
		wg.Go(func() {
			defer c.catch()
			for w := int(next.Add(1)) - 1; w < len(starts); w = int(next.Add(1)) - 1 {
				func() {
					procs := take(max(1, Cores()/at))
					defer give(procs)
					sc := scoreds.Get()
					defer scoreds.Put(sc)
					sc.ids = appendWindow(sc.ids[:0], toks[starts[w]:min(starts[w]+window, len(toks))])
					sc.lg = m.net.logitsIn(sc.lg, sc.ids, procs)
					mu.Lock()
					defer mu.Unlock()
					f.take(sc.lg, starts[w])
				}()
			}
		})
	}
	wg.Wait()
	c.rethrow()
}

// scored is a window's ids and what the CPU scored them, a goroutine's.
type scored struct {
	ids []int
	lg  []float32
}

var scoreds = shelf.Of[scored]{New: func() *scored { return new(scored) }}

// finding is what a Find works in. Made for each, it was ~200 bytes for
// each byte of the text, and half of all a busy magpie allocated.
type finding struct {
	enc encoding
	ids []int
	lg  []float32
	// each token's label, its probability, and how far the token was from
	// the nearer edge of the window they were read in, -1 before any
	lab    []int
	prob   []float64
	margin []int
}

// findings keeps them between Finds, as many as there were at once.
var findings = shelf.Of[finding]{New: func() *finding { return new(finding) }}

// begin readies f for the windows of n tokens.
func (f *finding) begin(n int) {
	f.lab, f.prob, f.margin = grown(f.lab, n), grown(f.prob, n), grown(f.margin, n)
	for i := range f.margin {
		f.margin[i] = -1
	}
}

// window is the ids of toks, a window's, good until the next window.
func (f *finding) window(toks []token) []int {
	f.ids = appendWindow(f.ids[:0], toks)
	return f.ids
}

// appendWindow is ids with those of toks, a window's, between <s> and
// </s>.
func appendWindow(ids []int, toks []token) []int {
	ids = append(ids, 0)
	for _, t := range toks {
		ids = append(ids, t.id)
	}
	return append(ids, 2)
}

// take reads the scores lg of the window that starts at start: its tokens
// keep the label of the window they are farthest from an edge of.
func (f *finding) take(lg []float32, start int) {
	k := len(labels)
	n := min(window, len(f.lab)-start)
	for i := range n {
		j := start + i
		mg := min(i, n-1-i)
		if mg <= f.margin[j] {
			continue
		}
		row := lg[(i+1)*k : (i+2)*k]
		best, mx := 0, row[0]
		for c, v := range row {
			if v > mx {
				best, mx = c, v
			}
		}
		var sum float64
		for _, v := range row {
			sum += math.Exp(float64(v - mx))
		}
		f.margin[j], f.lab[j], f.prob[j] = mg, best, 1/sum
	}
}

// carried is the first panic in the goroutines a read starts, panicked
// again by rethrow on the goroutine that waited for them, where Find's
// caller can recover it: a panic left on a goroutine of its own ends the
// whole process (#4553 ended magpie on Windows).
type carried struct{ p atomic.Pointer[any] }

// catch is deferred by each goroutine.
func (c *carried) catch() {
	if r := recover(); r != nil {
		c.p.CompareAndSwap(nil, &r)
	}
}

// rethrow is called once they have all ended.
func (c *carried) rethrow() {
	if p := c.p.Load(); p != nil {
		panic(*p)
	}
}

// decode reads the tokens' BIO tags (lab, by index into labels) into
// spans: a B tag, or an I tag of another kind than the span before it,
// starts one; an I tag of the same kind extends it; O ends it. A span's
// score is its least token's, and those under Floor are dropped.
// Tokens of no text (a lone "▁") neither start nor end a span.
func decode(toks []token, lab []int, prob []float64) []Span {
	var spans []Span
	cur := -1
	for j, t := range toks {
		if t.start == t.end {
			continue
		}
		tag := labels[lab[j]]
		if tag == "O" {
			cur = -1
			continue
		}
		kind := tag[2:]
		if tag[0] == 'B' || cur < 0 || spans[cur].Label != kind {
			spans = append(spans, Span{t.start, t.end, kind, prob[j]})
			cur = len(spans) - 1
			continue
		}
		spans[cur].End = t.end
		spans[cur].Score = min(spans[cur].Score, prob[j])
	}
	out := spans[:0]
	for _, s := range spans {
		if s.Score >= Floor {
			out = append(out, s)
		}
	}
	return out
}
