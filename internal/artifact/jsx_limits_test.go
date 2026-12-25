package artifact

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Any number of a page's scripts asked for at once are compiled in jsxTurns'
// places: the rest wait, and leave with their request.
func TestCompilesTakeTurns(t *testing.T) {
	const bad = "const x: number = ;\nconst y = <div>;"
	_, first := TransformJSX(t.Context(), "bad.tsx", bad)
	if first == nil {
		t.Fatal("a script that isn't one compiled")
	}
	for range cap(jsxTurns) {
		jsxTurns <- struct{}{}
	}
	free := func() {
		for range cap(jsxTurns) {
			<-jsxTurns
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if code, err := TransformJSX(ctx, "wait.tsx", "export const waits = 1;"); err == nil {
		t.Errorf("compiled with every place taken: %q", code)
	}
	// one known not to compile takes no place
	if _, err := TransformJSX(t.Context(), "bad.tsx", bad); err == nil || err.Error() != first.Error() {
		t.Errorf("the bad script again: %v, want %v", err, first)
	}
	free()
	if _, err := TransformJSX(t.Context(), "wait.tsx", "export const waits = 1;"); err != nil {
		t.Errorf("after they are free: %v", err)
	}
	if len(jsxTurns) != 0 {
		t.Errorf("%d places still taken", len(jsxTurns))
	}
}

// A compile ends when whoever asked for it left.
func TestCompileEndsWithItsRequest(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if code, _, err := compileJSX(ctx, "gone.tsx", strings.Repeat("export const a = <b/>;\n", 200), []string{"typescript", "jsx"}); err == nil {
		t.Errorf("compiled %d bytes for a request that is gone", len(code))
	}
	const src = "export const later = 2;"
	if _, err := TransformJSX(ctx, "later.tsx", src); !errors.Is(err, context.Canceled) && err == nil {
		t.Errorf("a gone request: %v", err)
	}
	if _, err := TransformJSX(t.Context(), "later.tsx", src); err != nil {
		t.Errorf("a gone request's end was kept as the script's: %v", err)
	}
}

func TestCompiledCacheIsBounded(t *testing.T) {
	const one = 4 << 20
	for i := range 3 * jsxCacheBytes / one {
		jsxKeep(fmt.Sprint("bounded-", i), jsxResult{code: strings.Repeat("x", one)})
	}
	jsxKeep("bounded-0", jsxResult{code: "again"})
	jsxKeep("bounded-huge", jsxResult{code: strings.Repeat("x", jsxCacheOne+1)})
	jsxCacheMu.Lock()
	defer jsxCacheMu.Unlock()
	held := 0
	for k, r := range jsxCache {
		held += len(r.code)
		if strings.HasPrefix(k, "bounded-") {
			defer delete(jsxCache, k)
			jsxCacheHeld -= len(r.code)
		}
	}
	if held > jsxCacheBytes || held < one {
		t.Errorf("the cache holds %d bytes, at most %d", held, jsxCacheBytes)
	}
	if _, ok := jsxCache["bounded-huge"]; ok {
		t.Error("a script over jsxCacheOne is kept")
	}
	if r := jsxCache["bounded-0"]; r.code != "again" {
		t.Errorf("bounded-0 is %d bytes", len(r.code))
	}
}

// Text a component holds never ends the script it is wrapped in.
func TestWrappedComponentStaysInItsScript(t *testing.T) {
	src := `const said = ["</ScRiPt ><img src=x onerror=alert(1)>", "</script\n>", "<!-- <script>", '</SCRIPT/x>'];
export default function App() { return <p>{said.join("")}</p>; }`
	page, err := WrapStandaloneJSX(t.Context(), "App.tsx", src, "Said", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, code, ok := strings.Cut(string(page), "<script>\n")
	if !ok {
		t.Fatal("no inline script in the page")
	}
	code = strings.TrimSuffix(strings.TrimSpace(code), "</script>\n</body>\n</html>")
	if !strings.Contains(code, "onerror=alert(1)") {
		t.Fatalf("the component's text isn't there:\n%s", code)
	}
	if got := regexp.MustCompile(`(?i)</script|<!--`).FindAllString(code, -1); got != nil {
		t.Errorf("the component's text has %q in the page's script", got)
	}
}
