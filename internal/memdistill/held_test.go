package memdistill

import (
	"context"
	"runtime"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// The transcript a session was read into is let go before the model is
// asked about it: a long session's parts run to transcriptMax characters,
// and were held through the whole model call (0.43 MB on average over 12
// real Claude Code sessions).
func TestTranscriptLetGoWhileAsking(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	sb.session("a", 2*time.Hour, "we release with make ship", "never use npm here, pnpm only")
	var freed atomic.Bool
	read = func(s sessions.Session) (sessions.Transcript, error) {
		parts := slices.Clone(sb.trs[s.ID].Parts)
		runtime.SetFinalizer(&parts[0], func(*sessions.Part) { freed.Store(true) })
		return sessions.Transcript{Parts: parts}, nil
	}
	asked := 0
	complete := func(ctx context.Context, model, effort, system, user string) (string, error) {
		asked++
		for end := time.Now().Add(5 * time.Second); !freed.Load() && time.Now().Before(end); {
			runtime.GC()
			time.Sleep(time.Millisecond)
		}
		if !freed.Load() {
			t.Error("the transcript was still held while the model was asked")
		}
		return sb.complete(ctx, model, effort, system, user)
	}
	if res, err := Run(context.Background(), "auto/m", complete); err != nil || res.Read != 1 || asked != 1 {
		t.Fatalf("read %+v, asked %d, %v", res, asked, err)
	}
}
