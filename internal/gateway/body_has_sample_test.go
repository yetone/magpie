package gateway

import (
	"bytes"
	"math/rand/v2"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// freshSamples empties the samples kept by address: by design a body
// given a freed body's place reads that body's sample, so one left by an
// earlier test (or -count round) at the place of this test's body would
// answer for it (#9944).
func freshSamples() {
	for i := range samples {
		samples[i].Store(nil)
	}
}

// A large body's needle stops at the byte the body holds least, as a
// sample of it counts, not at the one a fixed table calls rarest: here
// the table's 'v' is everywhere and '_' is not.
func TestRarestInGoesByTheBody(t *testing.T) {
	freshSamples()
	body := []byte(strings.Repeat(`{"text":"vivid evolving vv",`, 4000) + `"advisor_x"`)
	if rarestByte(`"advisor_`) != 3 {
		t.Fatalf("the table's pick moved: %d", rarestByte(`"advisor_`))
	}
	if k := rarestIn(body, `"advisor_`); `"advisor_`[k] != '_' {
		t.Errorf("rarestIn picked %q", `"advisor_`[k])
	}
	if got, want := bodyIndex(body, `"advisor_`), bytes.Index(body, []byte(`"advisor_`)); got != want {
		t.Errorf("bodyIndex = %d, want %d", got, want)
	}
	// a small body goes by the table
	if k := rarestIn(body[:2000], `"advisor_`); k != 3 {
		t.Errorf("a small body picked %d", k)
	}
}

// A part of a sampled body reads the body's sample: bodyHasValue looks
// again from past each key it finds, and a new sample for each look cost
// a 2 MB request 26 ms more than the stops it saved.
func TestPartOfASampledBodyIsNotSampledAgain(t *testing.T) {
	freshSamples()
	body := bytes.Repeat([]byte(`{"type":"text","text":"ok"},`), 10_000)
	s := sampleOf(body)
	for _, at := range []int{1, 1000, len(body) / 2, len(body) - sampledBody} {
		if sampleOf(body[at:]) != s || sampleOf(body[:len(body)-at]) != s {
			t.Fatalf("the part from %d was sampled again", at)
		}
	}
	other := bytes.Clone(body)
	if sampleOf(other) == s {
		t.Fatal("another body read this one's sample")
	}
	// body freed before other was made, other could take its place
	runtime.KeepAlive(body)
}

// Whatever a sample says, and a sample left from other bytes at the same
// place, bodyIndex finds what bytes.Index finds.
func TestSampledBodyIndexIsIndex(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	re := regexp.MustCompile(`"a[\t\n\f\r ]*:[\t\n\f\r ]*_`)
	alphas := [][]byte{[]byte(` "eta:,{}vXQ\_`), []byte(`vvvvvvvvva_"`), []byte(`__________"ad`)}
	for round := range 60 {
		alpha := alphas[round%len(alphas)]
		b := make([]byte, sampledBody+r.IntN(3*sampledBody))
		for i := range b {
			b[i] = alpha[r.IntN(len(alpha))]
		}
		for range 20 {
			var n string
			if r.IntN(2) == 0 {
				at := r.IntN(len(b) - 8)
				n = string(b[at : at+2+r.IntN(6)])
			} else {
				nb := make([]byte, 2+r.IntN(5))
				for i := range nb {
					nb[i] = alpha[r.IntN(len(alpha))]
				}
				n = string(nb)
			}
			if got, want := bodyIndex(b, n), bytes.Index(b, []byte(n)); got != want {
				t.Fatalf("round %d: bodyIndex(%q) = %v, want %v", round, n, got, want)
			}
		}
		// the same place, other bytes: the old sample misleads, no more
		sampleOf(b)
		other := alphas[(round+1)%len(alphas)]
		for i := range b {
			b[i] = other[r.IntN(len(other))]
		}
		n := `"ad_v`
		if got, want := bodyIndex(b, n), bytes.Index(b, []byte(n)); got != want {
			t.Fatalf("round %d, stale sample: bodyIndex(%q) = %v, want %v", round, n, got, want)
		}
		if got, want := bodyHasValue(b, `"a`, `_`), re.Match(b); got != want {
			t.Fatalf("round %d: bodyHasValue = %v, want %v", round, got, want)
		}
	}
}
