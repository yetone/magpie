package gateway

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// benchOutput is what go test -bench prints for one run: the benchmark
// result lines' numbers and the package's elapsed time differ every run,
// though nothing else does.
func benchOutput(i int) string {
	return fmt.Sprintf("goos: linux\ngoarch: amd64\npkg: example.com/app\ncpu: Apple M1\nBenchmarkParse-8   	%6d	%9.3f ns/op	%7.2f MB/s	%8d B/op	%3d allocs/op\nBenchmarkScan-8     	%6d	%9.3f ns/op	%7.2f MB/s	%8d B/op	%3d allocs/op\nok  \texample.com/app\t%d.%d%ds\n", 900000+i, 123.4+float64(i), 5.1+float64(i)/9, 320+i%7, 2+i%3, 800000-i, 111.1+float64(i), 4.4+float64(i)/7, 320-i%7, 1+i%4, 3, i%10, i%10)
}

// The guard on the real tool-loop path: the same go test -bench command
// whose result differs only in the benchmark timing and allocation
// columns, and the package's elapsed seconds, is a loop.
func TestToolLoopStopsRepeatedBenchmark(t *testing.T) {
	var msgs []Message
	for i := range toolLoopStops + 1 {
		id := fmt.Sprintf("call_%d", i)
		msgs = append(msgs,
			Message{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: id, Name: "Bash", Args: json.RawMessage(`{"cmd":"go test -bench . ./..."}`)}}},
			Message{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: id, Text: benchOutput(i)}}})
	}
	if _, ok := toolLoopOf(msgs); !ok {
		t.Fatal(toolLoopStops+1, "turns of the same go test -bench command, their results differing only in timing, were let by as progress")
	}
}

// A control: a changed benchmark is still progress. The benchmarked code
// changed between the runs, so its name and the FAIL line differ; only
// the numbers' jitter is stripped, not what the runs found.
func TestToolLoopLetsChangedBenchmarkBy(t *testing.T) {
	var msgs []Message
	for i := range toolLoopStops + 1 {
		id := fmt.Sprintf("call_%d", i)
		out := benchOutput(i)
		if i%2 == 0 {
			out += fmt.Sprintf("BenchmarkParseSlow-8 \t%6d\t%9.3f ns/op\nFAIL\texample.com/app\t%d.%d%ds\n", 10+i, 900.0+float64(i), 5, i%10, i%10)
		} else {
			out += fmt.Sprintf("--- PASS: TestParse (%d.%ds)\nok  \texample.com/app/x\t%d.%d%ds\n", i, i%10, 8, i%10, i%10)
		}
		msgs = append(msgs,
			Message{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: id, Name: "Bash", Args: json.RawMessage(`{"cmd":"go test -bench . ./..."}`)}}},
			Message{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: id, Text: out}}})
	}
	if _, ok := toolLoopOf(msgs); ok {
		t.Fatal("a benchmark whose results truly changed was stopped as a loop")
	}
}

// The guard through the gateway's own handler, on the reporter's session:
// Codex running the same go test -bench command, each run's result
// differing only in the timing and allocation columns and the package's
// elapsed seconds. The looping turn is stopped before the vendor is asked.
func TestToolLoopStopsBenchmarkLoopThroughGateway(t *testing.T) {
	v := &countingVendor{}
	gw := toolLoopOn(t, v)
	turn := func(i int) (string, string) {
		return `{"cmd":"go test -bench . ./..."}`, benchOutput(i)
	}
	got := askAgent(t, gw+"/v1/responses", toolTurns(provider.Responses, toolLoopStops, turn, true))
	if !strings.Contains(got, "This turn was stopped") || !strings.Contains(got, "go test -bench . ./...") {
		t.Fatalf("the benchmark loop wasn't stopped in the agent's API:\n%s", got)
	}
	if n := v.asked.Load(); n != 0 {
		t.Fatalf("the vendor was asked %d times for a looping benchmark turn", n)
	}
}

// The control through the gateway: a benchmark run whose result really
// moved (a new benchmark line each turn) is progress and goes on.
func TestToolLoopLetsChangedBenchmarkThroughGateway(t *testing.T) {
	v := &countingVendor{}
	gw := toolLoopOn(t, v)
	turn := func(i int) (string, string) {
		return `{"cmd":"go test -bench . ./..."}`, fmt.Sprintf("%sBenchmarkCase%d-8\t100\t1.5 ns/op\n", benchOutput(i), i)
	}
	got := askAgent(t, gw+"/v1/responses", toolTurns(provider.Responses, toolLoopStops, turn, true))
	if strings.Contains(got, "This turn was stopped") || v.asked.Load() != 1 {
		t.Fatalf("a benchmark whose results moved was stopped (vendor asked %d):\n%s", v.asked.Load(), got)
	}
}

// steadyResult strips only what a benchmark run writes of itself: the
// iteration count and number-with-unit columns, and the package summary's
// elapsed time, CRLF or not, custom metrics and all; it keeps the
// benchmark's name and FAIL, and it leaves non-benchmark text alone,
// prose after the numbers and a plain TSV starting with ok included.
func TestSteadyResultBenchNoise(t *testing.T) {
	for _, c := range []struct {
		name string
		in   string
		want string
	}{
		{"columns", "BenchmarkParse-8  \t1000\t123.4 ns/op\t5.1 MB/s\t320 B/op\t2 allocs/op\nok  \tpkg/a\t3.427s\n",
			"BenchmarkParse-8 #\nok  \tpkg/a\t#\n"},
		{"custom metric after ns/op", "BenchmarkBody-8\t500\t10 ns/op\t7 MB/req\t320 B/op\t2 allocs/op\n",
			"BenchmarkBody-8 #\n"},
		{"custom unit", "BenchmarkSave-8\t500\t10 ns/op\t3 B/op-saved\t2 allocs/op\n",
			"BenchmarkSave-8 #\n"},
		{"crlf", "BenchmarkParse-8\t1000\t10 ns/op\r\nok  \tpkg/a\t3.427s\r\n",
			"BenchmarkParse-8 #\r\nok  \tpkg/a\t#\r\n"},
		{"fail keeps status", "BenchmarkParse-8\t1000\t10 ns/op\nFAIL\tpkg/a\t0.5s\n",
			"BenchmarkParse-8 #\nFAIL\tpkg/a\t#\n"},
		{"prose after the numbers", "BenchmarkX 1 10 ns/op still running\n", "BenchmarkX 1 10 ns/op still running\n"},
		{"longer unit prefix", "BenchmarkX 1 10 ns/operations\n", "BenchmarkX 1 10 ns/operations\n"},
		{"tsv starting with ok", "ok\tjob\t1s\nok\tjob\t9s\n", "ok\tjob\t1s\nok\tjob\t9s\n"},
		{"rate string", "ok  \tjob\t1s/op\n", "ok  \tjob\t1s/op\n"},
		{"source with ns/op", "line := \"10 ns/op\"\n", "line := \"10 ns/op\"\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := steadyResult(c.in); got != c.want {
				t.Fatalf("steadyResult(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}
