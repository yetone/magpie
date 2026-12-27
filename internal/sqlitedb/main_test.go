package sqlitedb

import (
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// setLooks are the looks the tests' opens set: none runs until a test runs
// it, so none depends on the clock.
var setLooks struct {
	sync.Mutex
	gaps []time.Duration
	runs []func()
}

func TestMain(m *testing.M) {
	afterFunc = func(d time.Duration, f func()) {
		setLooks.Lock()
		defer setLooks.Unlock()
		setLooks.gaps = append(setLooks.gaps, d)
		setLooks.runs = append(setLooks.runs, f)
	}
	testenv.Main(m)
}

// nextLook takes the one look that is set, and says how far off it was; nil
// when none is.
func nextLook(t *testing.T) (time.Duration, func()) {
	t.Helper()
	setLooks.Lock()
	defer setLooks.Unlock()
	if len(setLooks.runs) > 1 {
		t.Fatalf("%d looks are set at once: %v", len(setLooks.runs), setLooks.gaps)
	}
	if len(setLooks.runs) == 0 {
		return 0, nil
	}
	gap, run := setLooks.gaps[0], setLooks.runs[0]
	setLooks.gaps, setLooks.runs = nil, nil
	return gap, run
}
