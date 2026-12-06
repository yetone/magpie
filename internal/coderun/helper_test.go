package coderun

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// standIn makes the test binary, started as the helper, end the way
// MAGPIE_CODERUN_STAND_IN says instead of running the script.
const standIn = "MAGPIE_CODERUN_STAND_IN"

func TestMain(m *testing.M) {
	if Helping() {
		if how := os.Getenv(standIn); how != "" {
			var s start
			json.NewDecoder(os.Stdin).Decode(&s)
			// the heap watcher's os.Exit can land while Main is writing
			// the script's Done, after none or part of it
			if how == "half" {
				fmt.Print(`{"done":{"content":[{"ty`)
			}
			os.Exit(overHeap)
		}
		os.Exit(Main())
	}
	testenv.Main(m)
}

// A script the interpreter stops at its memory is being written back as
// Done when the heap watcher, over the same cap, ends the helper without
// a word of its own. The agent is still told memory, not that the runner
// quit (#8781, red on macOS CI under load).
func TestHelperEndedOverItsHeapSaysMemory(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	lim := Limits{Calls: 1, AtOnce: 1, Max: 1000, Heap: 64 << 20, Wait: 10 * time.Second}
	for _, how := range []string{"silent", "half"} {
		t.Run(how, func(t *testing.T) {
			t.Setenv(standIn, how)
			res := Run(context.Background(), exe, Script{Code: "return 1"}, lim, nil)
			b, _ := json.Marshal(res)
			if s := string(b); !strings.Contains(s, "more than 64 MB of memory") {
				t.Fatalf("got %s, want it to say memory", s)
			}
		})
	}
}
