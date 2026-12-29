package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// batchOf is a JSON-RPC batch of n calls, call's with ids from 1.
func batchOf(n int, call func(id int) string) string {
	var b strings.Builder
	b.WriteByte('[')
	for i := range n {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(call(i + 1))
	}
	b.WriteByte(']')
	return b.String()
}

func toolCallAs(id int, name string, args map[string]any) string {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
	return string(b)
}

// TestMCPBatchsAnswersAreBounded: a batch's answers are held until its last
// call is done. Each call of one that asked 40 times for the same drawing
// had it whole: 5 KB asked for 213 MB.
func TestMCPBatchsAnswersAreBounded(t *testing.T) {
	s, _ := easeled(t)
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	t.Cleanup(s.imageStore.running.Wait)
	j, _ := finishedDrawing(t, s, 1, 4<<20)
	w := imagePost(s.Handler(), "127.0.0.1:5000", batchOf(40, func(id int) string {
		return toolCallAs(id, GenerationResultTool, map[string]any{"id": j.id})
	}))
	if w.Code != 200 {
		t.Fatalf("%d %.300s", w.Code, w.Body.String())
	}
	if n := w.Body.Len(); n > 90<<20 {
		t.Errorf("the answer is %d MB", n>>20)
	}
	var out []struct {
		ID     int
		Result *struct{ IsError bool }
		Error  *struct{ Message string }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || len(out) != 40 {
		t.Fatalf("%v: %d answers", err, len(out))
	}
	had := 0
	for i, a := range out {
		if a.ID != i+1 || (a.Result == nil) == (a.Error == nil) {
			t.Fatalf("answer %d: id %d, %v, %v", i, a.ID, a.Result, a.Error)
		}
		if a.Result != nil {
			had++
		}
	}
	if had < 5 {
		t.Errorf("only %d of the calls were answered", had)
	}
}

// TestMCPBatchOfVeryManyCalls: a batch of more calls than a client has a
// use for isn't run. 5,000 calls of 48 bytes had the tool list each.
func TestMCPBatchOfVeryManyCalls(t *testing.T) {
	s, _ := easeled(t)
	list := func(n int) *httptest.ResponseRecorder {
		return imagePost(s.Handler(), "127.0.0.1:5000", batchOf(n, func(id int) string {
			return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/list"}`, id)
		}))
	}
	if w := list(5000); w.Body.Len() > 1<<20 || w.Code != 400 {
		t.Errorf("%d, %d KB", w.Code, w.Body.Len()>>10)
	}
	var out []json.RawMessage
	if w := list(20); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out) != 20 {
		t.Errorf("a batch of 20: %d, %d answers", w.Code, len(out))
	}
}

// TestMCPBatchEndsWithItsClient: a batch whose client has gone runs no more
// of its calls. Each of the 50 drawings left was begun at once, and paid
// for, with no one to answer.
func TestMCPBatchEndsWithItsClient(t *testing.T) {
	s, _ := easeled(t)
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	asked, let := heldPainter(t, s)
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	r := httptest.NewRequest(http.MethodPost, ImageMCPPath, strings.NewReader(batchOf(50, func(id int) string {
		return toolCallAs(id, GenerateImageTool, map[string]any{"prompt": "a magpie", "model": "slow/gpt-image-1"})
	}))).WithContext(ctx)
	r.RemoteAddr, r.Host = "127.0.0.1:5000", "127.0.0.1:3425"
	r.Header.Set("Content-Type", "application/json")
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Handler().ServeHTTP(httptest.NewRecorder(), r)
	}()
	waitFor(t, "the first drawing", func() bool { return asked.Load() == 1 })
	leave()
	<-done
	let()
	s.imageStore.running.Wait()
	if n := asked.Load(); n != 1 {
		t.Errorf("%d drawings were asked for", n)
	}
}
