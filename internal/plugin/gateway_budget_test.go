package plugin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestGatewayHookSlowRecallUsesConfiguredBudget (#5890, aboat0625-cpu): a
// recall that takes 12s, given 15s, gets its result, past the 10s chain
// and 11s RPC bounds every hook had; and its onResponse gets the same 15s.
func TestGatewayHookSlowRecallUsesConfiguredBudget(t *testing.T) {
	sandbox(t)
	output := filepath.Join(t.TempDir(), "captured")
	// The first request only starts the host, as in
	// TestGatewayHookDefaultBudgetStillCuts: the 16s RPC counted the host's
	// start too until #7379, and a start past 3s on a busy CI machine cut
	// the 12s hook (#8416).
	spec := gatewayFixture(t, `import fs from "node:fs";
let seen = 0;
export async function onRequest(body, ctx) {
  if (seen++ === 0) return body;
  await new Promise(resolve => setTimeout(resolve, 12000));
  ctx.report("ready", 12);
  return {...body, note: "recalled"};
}
export async function onResponse(reply, ctx) {
  await new Promise(resolve => setTimeout(resolve, 12000));
  if (ctx.signal.aborted) return;
  // written beside and renamed in: writeFileSync creates the file empty
  // before it writes, and the loop below read it then ("captured ", #6019)
  fs.writeFileSync(ctx.options.output + ".tmp", JSON.stringify(reply));
  fs.renameSync(ctx.options.output + ".tmp", ctx.options.output);
}`)
	if err := SetOptions(spec, map[string]any{"gatewayTimeoutMs": 15000, "output": output}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	if out := gatewayRequest(ctx, []byte(`{"note":"original"}`), GatewayContext{}); string(out) != `{"note":"original"}` {
		t.Fatalf("the warming request came back changed: %s", out)
	}
	run := GatewayBegin(ctx, []byte(`{"note":"original"}`), GatewayContext{})
	if run == nil || !strings.Contains(string(run.Body), `"recalled"`) {
		if run != nil {
			run.Close()
		}
		t.Fatal("slow recall was dropped despite its configured budget")
	}
	run.Finish(ctx, json.RawMessage(`{"answer":"done"}`), true, run.Body)
	for {
		if b, err := os.ReadFile(output); err == nil {
			if string(b) != `{"answer":"done"}` {
				t.Fatalf("captured %s", b)
			}
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal("a slow onResponse was cut before its configured budget")
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// TestGatewayHookDefaultBudgetStillCuts: without a longer timeout a slow
// hook is cut where it always was, by the host's own timer ("timeout", not
// the RPC's deadline, which would read "cancelled"): at the default second,
// and at 10s for the 10000 every host took. A first, quick request starts
// the host, so the start doesn't eat the second's margin.
func TestGatewayHookDefaultBudgetStillCuts(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts map[string]any
		most float64 // ms the hook may have taken: far over its bound, far under the 11s RPC's
	}{{"default", nil, 8000}, {"10000", map[string]any{"gatewayTimeoutMs": 10000}, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			sandbox(t)
			// The first request only starts the host: the RPC's 11s counted
			// the host's start too until #7379, and on a busy CI machine a
			// start past a second let it cut the 10000 hook first
			// ("cancelled", run 42819148533 on macOS). The second request is
			// the one measured.
			spec := gatewayFixture(t, `let seen = 0;
export async function onRequest(body) {
  if (seen++ === 0) return body;
  await new Promise(resolve => setTimeout(resolve, 12000));
  return {...body, note: "recalled"};
}`)
			if tc.opts != nil {
				if err := SetOptions(spec, tc.opts); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
			defer cancel()
			if out := gatewayRequest(ctx, []byte(`{"note":"original"}`), GatewayContext{}); string(out) != `{"note":"original"}` {
				t.Fatalf("the warming request came back changed: %s", out)
			}
			if out := gatewayRequest(ctx, []byte(`{"note":"original"}`), GatewayContext{}); string(out) != `{"note":"original"}` {
				t.Fatalf("a hook past its default budget was kept: %s", out)
			}
			state := GatewayStates(t.Context())[spec]
			if state.LastOutcome != "timeout" || tc.most > 0 && state.AvgMillis > tc.most {
				t.Fatalf("the hook wasn't cut by its own budget: %+v", state)
			}
		})
	}
}

// TestGatewayHookChainStillTenSeconds: hooks of 10000 or less share the
// chain's 10s as before. Two of 8000: the first takes 4s and is kept (4s
// to spare), the second takes 7s, inside its own 8s but past the ~6s the
// chain has left, so only the chain's 10s can cut it.
//
// The request is the host's first, and the first hook's module holds the
// host's start 3s, as a busy machine's start did (#7379): the chain's 10s
// count from when the host has it, so the start eats none of them, and the
// first hook's result is kept. When the RPC's wait counted the start too,
// it gave up at 11s, before the host's chain answered at 13s, and the
// request came back with neither hook's change.
func TestGatewayHookChainStillTenSeconds(t *testing.T) {
	sandbox(t)
	var specs []string
	for _, h := range []struct {
		name, load string
		ms         int
	}{{"first", "await new Promise(resolve => setTimeout(resolve, 3000));\n", 4000}, {"second", "", 7000}} {
		name := h.name
		spec := gatewayFixture(t, h.load+`export async function onRequest(body) {
  await new Promise(resolve => setTimeout(resolve, `+strconv.Itoa(h.ms)+`));
  return {...body, `+name+`: true};
}`)
		if err := SetOptions(spec, map[string]any{"gatewayTimeoutMs": 8000}); err != nil {
			t.Fatal(err)
		}
		specs = append(specs, spec)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	out := gatewayRequest(ctx, []byte(`{"note":"original"}`), GatewayContext{})
	if !strings.Contains(string(out), `"first":true`) || strings.Contains(string(out), `"second"`) {
		t.Fatalf("the chain's 10s changed: %s", out)
	}
	if state := GatewayStates(t.Context())[specs[1]]; state.LastOutcome != "timeout" {
		t.Fatalf("the second hook wasn't cut by the chain: %+v", state)
	}
}

// TestGatewayHookTimeoutClamps: a timeout over the most a hook may have is
// taken as that, not as the default second (the reporter's 130000 fell back
// to 1000 when 30000 was the most).
func TestGatewayHookTimeoutClamps(t *testing.T) {
	sandbox(t)
	spec := gatewayFixture(t, `export async function onRequest(body) {
  await new Promise(resolve => setTimeout(resolve, 1500));
  return {...body, note: "recalled"};
}`)
	if err := SetOptions(spec, map[string]any{"gatewayTimeoutMs": 1300000}); err != nil {
		t.Fatal(err)
	}
	if out := gatewayRequest(t.Context(), []byte(`{"note":"original"}`), GatewayContext{}); !strings.Contains(string(out), `"recalled"`) {
		t.Fatalf("an over-long timeout fell back to the default: %s", out)
	}
}

// TestGatewayHookLongBudgetCallerCancellation: a hook given 15s still
// stops at once when the caller goes.
func TestGatewayHookLongBudgetCallerCancellation(t *testing.T) {
	sandbox(t)
	started, stopped := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		close(stopped)
	}))
	defer srv.Close()
	spec := gatewayFixture(t, `export async function onRequest(body,ctx) { await fetch(`+string(mustJSON(t, srv.URL))+`,{signal:ctx.signal}); return {...body, note: "recalled"} }`)
	if err := SetOptions(spec, map[string]any{"gatewayTimeoutMs": 15000}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan []byte, 1)
	go func() { done <- gatewayRequest(ctx, []byte(`{"note":"original"}`), GatewayContext{}) }()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("hook never started")
	}
	cancel()
	// well under the 15s the hook was given
	select {
	case out := <-done:
		if string(out) != `{"note":"original"}` {
			t.Fatalf("cancel changed body: %s", out)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("caller cancellation waited for the hook's budget")
	}
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("caller cancellation did not stop the hook's HTTP")
	}
}

// TestGatewayBudgetMirrorsHost: gateway.go reckons the hooks' timeouts and
// the chain's budget as host.js does, and the RPC bound stays 11s for
// every budget a host had before.
func TestGatewayBudgetMirrorsHost(t *testing.T) {
	for v, want := range map[any]time.Duration{
		nil: time.Second, "15000": time.Second, 15000.5: time.Second, true: time.Second,
		float64(15000): 15 * time.Second, 15000: 15 * time.Second, float64(99): 100 * time.Millisecond,
		float64(-5): 100 * time.Millisecond, float64(45000): 45 * time.Second,
		float64(300000): 5 * time.Minute, float64(1300000): 5 * time.Minute, json.Number("2000"): 2 * time.Second,
	} {
		if got := gatewayTimeout(map[string]any{"gatewayTimeoutMs": v}, nil); got != want {
			t.Errorf("gatewayTimeout(%v) = %v, want %v", v, got, want)
		}
		// with none saved, the package's own value is taken the same way, up
		// to 30 s
		want = min(want, 30*time.Second)
		if got := gatewayTimeout(nil, map[string]any{"gatewayTimeoutMs": v}); got != want {
			t.Errorf("gatewayTimeout(nil, declared %v) = %v, want %v", v, got, want)
		}
	}
	// the user's value wins over the package's; one that isn't a whole
	// number leaves the package's in force, as host.js does
	declared := map[string]any{"gatewayTimeoutMs": float64(5000)}
	for saved, want := range map[any]time.Duration{float64(2000): 2 * time.Second, "2000": 5 * time.Second, nil: 5 * time.Second} {
		if got := gatewayTimeout(map[string]any{"gatewayTimeoutMs": saved}, declared); got != want {
			t.Errorf("gatewayTimeout(saved %v, declared 5000) = %v, want %v", saved, got, want)
		}
	}
	s := time.Second
	for _, tc := range []struct {
		each []time.Duration
		want time.Duration
	}{
		{nil, 2 * s}, {[]time.Duration{s}, 2 * s}, {[]time.Duration{5 * s, 5 * s, 5 * s}, 10 * s},
		{[]time.Duration{10 * s}, 10 * s}, {[]time.Duration{15 * s, s}, 15 * s}, {[]time.Duration{30 * s, 30 * s}, 30 * s},
		{[]time.Duration{300 * s, s}, 300 * s},
	} {
		if got := gatewayBudget(tc.each); got != tc.want {
			t.Errorf("gatewayBudget(%v) = %v, want %v", tc.each, got, tc.want)
		}
	}
	sandbox(t)
	spec := gatewayFixture(t, `export function onRequest(body){return body}`)
	if got := gatewayWait(); got != 11*s {
		t.Fatalf("default RPC bound %v, want 11s", got)
	}
	if err := SetOptions(spec, map[string]any{"gatewayTimeoutMs": 10000}); err != nil {
		t.Fatal(err)
	}
	if got := gatewayWait(); got != 11*s {
		t.Fatalf("RPC bound for 10000: %v, want 11s", got)
	}
	if err := SetOptions(spec, map[string]any{"gatewayTimeoutMs": 15000}); err != nil {
		t.Fatal(err)
	}
	if got := gatewayWait(); got != 16*s {
		t.Fatalf("RPC bound for 15000: %v, want 16s", got)
	}
	if err := SetOptions(spec, map[string]any{"gatewayTimeoutMs": 300000}); err != nil {
		t.Fatal(err)
	}
	if got := gatewayWait(); got != 301*s {
		t.Fatalf("RPC bound for 300000: %v, want 5m1s", got)
	}
}

// TestGatewayHookLongWait: a hook the user gives minutes has them, five at
// most (Yink88564391 on X), while a package that declares minutes has 30 s
// until the user saves a value. host.js's own functions are run here beside
// Go's, since a real wait past the old 30 s would hold the package's tests
// for as long.
func TestGatewayHookLongWait(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node on PATH")
	}
	src := string(hostJS)
	from := strings.Index(src, "const GATEWAY_HOOK_LEAST")
	to := strings.Index(src, "// declaredOptions is")
	budget := regexp.MustCompile(`(?m)^const gatewayBudget = .*$`).FindString(src)
	if from < 0 || to < from || budget == "" {
		t.Fatal("host.js's gatewayTimeout or gatewayBudget isn't where this test looks")
	}
	const ms = "gatewayTimeoutMs"
	for _, tc := range []struct {
		name           string
		saved, declare map[string]any
		want           time.Duration
	}{
		{"none", map[string]any{}, map[string]any{}, time.Second},
		{"saved 2 min", map[string]any{ms: 120000}, map[string]any{ms: 5000}, 2 * time.Minute},
		{"saved 5 min", map[string]any{ms: 300000}, map[string]any{}, 5 * time.Minute},
		{"saved 1 h", map[string]any{ms: 3600000}, map[string]any{}, 5 * time.Minute},
		{"declared 20 s", map[string]any{}, map[string]any{ms: 20000}, 20 * time.Second},
		{"declared 2 min", map[string]any{}, map[string]any{ms: 120000}, 30 * time.Second},
	} {
		if got := gatewayTimeout(tc.saved, tc.declare); got != tc.want {
			t.Errorf("%s: gateway.go has %v, want %v", tc.name, got, tc.want)
		}
		chain := max(2*time.Second, tc.want)
		if got := gatewayBudget([]time.Duration{gatewayTimeout(tc.saved, tc.declare)}); got != chain {
			t.Errorf("%s: gateway.go's chain has %v, want %v", tc.name, got, chain)
		}
		hook := string(mustJSON(t, map[string]any{"options": tc.saved, "declared": tc.declare}))
		out, err := exec.CommandContext(t.Context(), node, "-e", "const gatewayHooks = ["+hook+"]\n"+src[from:to]+budget+
			"\nconsole.log(gatewayTimeout(gatewayHooks[0]), gatewayBudget())").CombinedOutput()
		want := strconv.FormatInt(tc.want.Milliseconds(), 10) + " " + strconv.FormatInt(chain.Milliseconds(), 10)
		if err != nil || strings.TrimSpace(string(out)) != want {
			t.Errorf("%s: host.js has %s (%v), want %s", tc.name, out, err, want)
		}
	}
}

// TestGatewayHookTakesTheDeclaredTimeout (plugins#2864): a package that
// declares magpie.options.gatewayTimeoutMs gets it while the user has saved
// none, as its options editor shows and its code assumes. Hindsight
// declares 5000 and recalls in 3–4s; the host cut it at the default second,
// so every recall was dropped. A value the user saved still wins.
func TestGatewayHookTakesTheDeclaredTimeout(t *testing.T) {
	for _, tc := range []struct {
		name  string
		saved map[string]any
		kept  bool
	}{{"declared", nil, true}, {"saved wins", map[string]any{"gatewayTimeoutMs": 1000}, false}} {
		t.Run(tc.name, func(t *testing.T) {
			sandbox(t)
			// the first request only starts the host, as in
			// TestGatewayHookDefaultBudgetStillCuts; the second is measured
			spec := gatewayFixture(t, `let seen = 0;
export async function onRequest(body) {
  if (seen++ === 0) return body;
  await new Promise(resolve => setTimeout(resolve, 2500));
  return {...body, note: "recalled"};
}`)
			if err := os.WriteFile(filepath.Join(spec, "package.json"), []byte(`{"magpie":{"hooks":"./request.js","options":{"gatewayTimeoutMs":6000}}}`), 0o644); err != nil {
				t.Fatal(err)
			}
			if tc.saved != nil {
				if err := SetOptions(spec, tc.saved); err != nil {
					t.Fatal(err)
				}
			}
			want := 6 * time.Second
			if !tc.kept {
				want = time.Second
			}
			if got := gatewayTimeout(Load().Plugins[0].Options, OptionsExample(spec)); got != want {
				t.Fatalf("gateway.go reckons %v, want %v", got, want)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
			defer cancel()
			if out := gatewayRequest(ctx, []byte(`{"note":"original"}`), GatewayContext{}); string(out) != `{"note":"original"}` {
				t.Fatalf("the warming request came back changed: %s", out)
			}
			out := gatewayRequest(ctx, []byte(`{"note":"original"}`), GatewayContext{})
			if got := strings.Contains(string(out), `"recalled"`); got != tc.kept {
				t.Fatalf("recall kept = %v, want %v: %s (%+v)", got, tc.kept, out, GatewayStates(t.Context())[spec])
			}
		})
	}
}
