package gateway

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/yetone/magpie/internal/access"
)

// A held key's event is taken apart to see what it names, which costs many
// times its bytes when it is all tiny values: past what a body may hold it
// ends the session, with that said and nothing of it sent; below, it goes on.
func TestRealtimeHeldKeysFrameOfManyValues(t *testing.T) {
	if inOwnProcess(t) {
		return
	}
	const many = 3 << 20 // a body holds 1<<19
	u, _, ts := rtServe(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	keys, secrets := newCaller(t, "Held")
	if _, err := access.Update("models-key", access.Change{Key: keys[0].ID, Models: []string{"oa/gpt-realtime"}}); err != nil {
		t.Fatal(err)
	}
	client, resp, err := rtDial(t, ts, "/v1/realtime?model=oa/gpt-realtime",
		http.Header{"X-Test-Remote": {"192.168.1.9:5000"}, "Authorization": {"Bearer " + secrets[0]}})
	if err != nil {
		t.Fatalf("%v %v", err, resp)
	}
	client.SetReadLimit(64 << 20)
	update := func(n int) string {
		return `{"type":"session.update","session":{` + manyOf(`"":0`, n) + `}}`
	}
	rtSend(t, client, websocket.MessageText, update(1000))
	rtRead(t, client)
	if n := framesHad(u); n != 1 {
		t.Fatalf("the vendor had %d frames of the one of a thousand values", n)
	}

	frame := update(many)
	held := mostHeld(func() {
		rtSend(t, client, websocket.MessageText, frame)
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_, _, err = client.Read(ctx)
	})
	t.Logf("%d MB of frame: %d MB held", len(frame)>>20, held>>20)
	if websocket.CloseStatus(err) != websocket.StatusPolicyViolation || !strings.Contains(err.Error(), "JSON values") {
		t.Errorf("the session ended with %v", err)
	}
	if n := framesHad(u); n != 1 {
		t.Errorf("the vendor had %d frames", n)
	}
	if most := uint64(128 << 20); held > most {
		t.Errorf("%d MB held for a frame of %d MB", held>>20, len(frame)>>20)
	}
}

func framesHad(u *rtUp) int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.frames)
}
