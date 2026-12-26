package masking

import (
	"testing"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/pii"
)

type countedModel struct {
	pii.Model
	id    string
	there bool
	looks int
}

func (m *countedModel) ID() string      { return m.id }
func (m *countedModel) Installed() bool { m.looks++; return m.there }

// A request makes its masking options more than once, and its masked
// session's key of the same: whether the model is on disk is looked at once
// for it, for each model, and again by the next request.
func TestModelLookedForOnceARequest(t *testing.T) {
	a, b := &countedModel{id: "a", there: true}, &countedModel{id: "b"}
	done := filememo.Hold()
	defer done()
	for range 3 {
		if !installed(a) {
			t.Fatal("a isn't there")
		}
	}
	if a.looks != 1 {
		t.Fatalf("looked %d times", a.looks)
	}
	if installed(b) {
		t.Fatal("b is taken for a")
	}
	a.there = false
	next := filememo.Hold()
	defer next()
	if installed(a) {
		t.Fatal("the next request goes by the model as it was")
	}
	a.there = true
	filememo.Again()
	if !installed(a) {
		t.Fatal("a model put there isn't seen at once")
	}
}
