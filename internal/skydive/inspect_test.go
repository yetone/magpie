package skydive

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestInspectFor(t *testing.T) {
	for _, c := range []struct {
		w, h, pixels float64
		want         string // "" for none
	}{
		{1920, 1080, 1, "1920x1080"},
		{1512, 982, 2, "1920x1246"},
		{1080, 1920, 1, "1080x1920"},
		{3840, 2160, 1, "1920x1080"},
		{1366, 768, 1, ""}, // 1280 wide in the video
		{1024, 640, 1, ""},
		{1024, 640, 2, "1920x1200"},
		{1920, 1080, 0, ""}, // it can't be taken
	} {
		d := Display{Rect: Rect{-c.w, 10, c.w, c.h}, Pixels: c.pixels}
		f, ok := InspectFor(d, FrameFor(d.Rect))
		got := ""
		if ok {
			got = fmt.Sprintf("%dx%d", f.W, f.H)
		}
		if got != c.want || ok && f.Display != d.Rect {
			t.Errorf("%v by %v of %v pixels a point: %q, want %q", c.w, c.h, c.pixels, got, c.want)
		}
	}
}

// A picture to look at closer says that it is none of the video's.
func TestCloserPictureSaysSo(t *testing.T) {
	_, said := units(t, stime(time.UnixMilli(1766484000123), time.Hour, asStill))
	if got := int64(binary.BigEndian.Uint64(said[0][32:])); got != math.MinInt64 {
		t.Errorf("shown at %d", got)
	}
	_, said = units(t, stime(time.UnixMilli(1766484000123), time.Hour, -time.Second))
	if got := binary.BigEndian.Uint64(said[0][32:]); got != 0 {
		t.Errorf("one of the video's before the start: shown at %d", got)
	}
}

// closer is a session on a screen the video doesn't show all of, whose
// pictures are named by what is in them.
func closer(t *testing.T) *play {
	t.Helper()
	p := newPlay(t)
	p.wait = time.Hour
	p.box.takes(func(b []byte, key bool, _ time.Time) { p.Picture(b, key, p.clock()) })
	p.box.arrange(Display{ID: 1, Main: true, Rect: Rect{0, 0, 1920, 1080}, Pixels: 1}, Display{ID: 2, Rect: Rect{1920, 0, 1024, 640}, Pixels: 1})
	p.box.closer = func(f Frame) ([]byte, time.Time, error) {
		p.Picture([]byte("<while>"), true, p.clock())
		return fmt.Appendf(nil, "<%dx%d>", f.W, f.H), p.clock(), nil
	}
	p.Do(Order{Do: "start", Config: &Config{Display: 1}})
	p.until("offered", func() bool { return p.last("offer").Body != "" })
	p.Do(Order{Do: "answer", Status: 201, Body: `{"session":{"id":"s"},"transport":{"type":"webrtc","sdp":"v=0 answer"}}`})
	p.until("answered", p.wire.answered)
	p.wire.on.Message([]byte(`{"type":"session.created","session":{"id":"s"}}`))
	p.state(Ready)
	p.Do(Order{Do: "text", Text: "read it"})
	p.Picture([]byte("<a>"), true, p.clock())
	return p
}

func (b *box) wholes() int { defer b.lock()(); return b.keys }

func (p *play) shown() string { p.wire.mu.Lock(); defer p.wire.mu.Unlock(); return p.wire.video }

// has is the model saying that it has the picture of at.
func (p *play) has(at time.Time) {
	p.wire.on.Message(fmt.Appendf(nil, `{"type":"computer.inspect.started","event_id":"e","input_video_capture_ntp_ms":%f}`, unixMS(at)+ntpEpoch))
}

func (p *play) answeredYet(id string) bool {
	for _, v := range p.wire.all("computer.command.results") {
		for _, r := range v["results"].([]any) {
			if r.(map[string]any)["command_id"] == id {
				return true
			}
		}
	}
	return false
}

func TestInspect(t *testing.T) {
	p := closer(t)
	if b := p.last("offer").Body; !strings.Contains(b, `"inspect":true`) || !strings.Contains(b, "Screen 1280×720, inspect 1920×1080.") {
		t.Errorf("offered %s", b)
	}
	p.pass(time.Second)
	id := p.model(`{"type":"computer.inspect"}`)[0]
	p.until("shown closer", func() bool { return strings.Contains(p.shown(), "<1920x1080>") })
	at := p.clock()
	p.pass(100 * time.Millisecond)
	p.Picture([]byte("<b>"), false, p.clock())
	p.Picture([]byte("<c>"), true, p.clock())
	if got := p.shown(); got != "<a><1920x1080>" {
		t.Errorf("sent %s", got)
	}
	// lost on the way: it is what is asked for again
	p.wire.on.Keyframe()
	if got := p.shown(); got != "<a><1920x1080><1920x1080>" {
		t.Errorf("sent %s after a loss", got)
	}
	p.has(at.Add(-time.Second)) // of a picture before
	time.Sleep(30 * time.Millisecond)
	if p.answeredYet(id) {
		t.Fatal("told that it has it, which it hasn't")
	}
	p.box.takes(nil) // so the test says when the next one comes
	n := p.box.wholes()
	p.has(at)
	p.has(at)
	if got := p.result(id); got != "succeeded" {
		t.Fatalf("came to %s", got)
	}
	// the video goes on with a whole picture
	if p.box.wholes() != n+1 {
		t.Error("no whole picture was asked for")
	}
	p.wire.on.Keyframe()
	p.Picture([]byte("<d>"), false, p.clock())
	p.pass(100 * time.Millisecond)
	next := p.clock()
	p.Picture([]byte("<e>"), true, next)
	p.pass(100 * time.Millisecond)
	p.Picture([]byte("<f>"), false, p.clock())
	if got := p.shown(); got != "<a><1920x1080><1920x1080><e><f>" {
		t.Errorf("sent %s", got)
	}
	// each command lands by the picture it was decided on, however late
	p.pass(time.Second)
	for _, c := range []struct {
		seen time.Time
		want string
	}{
		{at.Add(-time.Second), "960,540"}, // by the video, before
		{at, "640,360"},
		{next.Add(-time.Millisecond), "640,360"},
		{next, "960,540"},
	} {
		if x, y, ok := p.frameAt(c.seen).ToDesktop(640, 360); !ok || fmt.Sprintf("%.0f,%.0f", x, y) != c.want {
			t.Errorf("640,360 by the picture of %v after it is %v,%v, want %s", c.seen.Sub(at), x, y, c.want)
		}
	}
	now := p.clock()
	p.mu.Lock()
	p.at = at
	p.mu.Unlock()
	ids := p.model(`{"type":"computer.move","x":1900,"y":1000}`) // outside the video's
	p.mu.Lock()
	p.at = now
	p.mu.Unlock()
	if got := p.result(ids[0]); got != "succeeded" {
		t.Errorf("a point only the closer picture has: %s", got)
	}
	p.has(at) // said twice, or late
}

// It is told from the video's by its time, and sent as it was taken.
func TestInspectIsTimed(t *testing.T) {
	p := closer(t)
	p.box.closer = func(Frame) ([]byte, time.Time, error) {
		return slices.Concat(sps, pps, idr), p.clock().Add(-40 * time.Millisecond), nil
	}
	p.model(`{"type":"computer.inspect"}`)
	p.until("shown closer", func() bool { return p.shown() != "<a>" })
	_, said := units(t, []byte(strings.TrimPrefix(p.shown(), "<a>")))
	want := stime(p.clock().Add(-40*time.Millisecond), 0, asStill)
	_, like := units(t, want)
	if len(said) != 1 || !bytes.Equal(said[0][16:24], like[0][16:24]) || !bytes.Equal(said[0][32:], like[0][32:]) {
		t.Errorf("% x, want % x with another uptime", said, like)
	}
}

func TestInspectFails(t *testing.T) {
	t.Run("no answer", func(t *testing.T) {
		p := closer(t)
		p.wait = 30 * time.Millisecond
		if got := p.result(p.model(`{"type":"computer.inspect"}`)[0]); got != "inspection_timeout" {
			t.Errorf("came to %s", got)
		}
		p.Picture([]byte("<b>"), true, p.clock())
		if got := p.shown(); got != "<a><1920x1080><b>" {
			t.Errorf("sent %s", got)
		}
	})
	t.Run("not taken", func(t *testing.T) {
		p := closer(t)
		p.box.closer = func(Frame) ([]byte, time.Time, error) { return nil, time.Time{}, errors.New("no picture") }
		if got := p.result(p.model(`{"type":"computer.inspect"}`)[0]); got != "execution_failed" {
			t.Errorf("came to %s", got)
		}
		p.Picture([]byte("<b>"), true, p.clock())
		if got := p.shown(); got != "<a><b>" {
			t.Errorf("sent %s", got)
		}
	})
	t.Run("nothing more to see", func(t *testing.T) {
		p := closer(t)
		p.Do(Order{Do: "display", ID: 2})
		p.until("on the other display", func() bool { return p.frameAt(p.clock()).Display.X == 1920 })
		p.pass(time.Second)
		if got := p.result(p.model(`{"type":"computer.inspect"}`)[0]); got != "no_more_detail" {
			t.Errorf("came to %s", got)
		}
	})
	t.Run("can't be taken", func(t *testing.T) {
		p := started(t, Config{})
		if b := p.last("offer").Body; strings.Contains(b, "inspect") {
			t.Errorf("offered %s", b)
		}
	})
	t.Run("a model that is shown no video", func(t *testing.T) {
		p := newPlay(t)
		p.box.arrange(Display{ID: 1, Main: true, Rect: Rect{0, 0, 1920, 1080}, Pixels: 1})
		p.Do(Order{Do: "start", Config: &Config{Model: "claude/some-model"}})
		p.until("offered", func() bool { return p.last("offer").Body != "" })
		if b := p.last("offer").Body; strings.Contains(b, "inspect") {
			t.Errorf("offered %s", b)
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.exec.Inspect != nil {
			t.Error("it may ask for one")
		}
	})
}

// The user pausing isn't kept waiting, and what was being taken isn't sent.
func TestInspectPaused(t *testing.T) {
	p := closer(t)
	id := p.model(`{"type":"computer.inspect"}`)[0]
	p.until("shown closer", func() bool { return strings.Contains(p.shown(), "<1920x1080>") })
	p.Do(Order{Do: "pause"})
	p.state(Paused)
	if got := p.result(id); got != "user_input" {
		t.Errorf("came to %s", got)
	}

	p = closer(t)
	p.box.closer = func(Frame) ([]byte, time.Time, error) {
		p.Do(Order{Do: "pause"})
		return []byte("<closer>"), p.clock(), nil
	}
	id = p.model(`{"type":"computer.inspect"}`)[0]
	p.state(Paused)
	if got := p.result(id); got != "user_input" {
		t.Errorf("came to %s", got)
	}
	if got := p.shown(); got != "<a>" {
		t.Errorf("sent %s, the last of it after the pause", got)
	}
}

// Looking touches nothing, so it needn't wait for the user's own hand.
func TestInspectAtTheUsersHand(t *testing.T) {
	p := closer(t)
	p.Input(UserInput{Kind: UserClicked})
	p.pass(time.Millisecond)
	id := p.model(`{"type":"computer.inspect"}`)[0]
	p.until("shown closer", func() bool { return strings.Contains(p.shown(), "<1920x1080>") })
	p.has(p.clock())
	if got := p.result(id); got != "succeeded" {
		t.Errorf("came to %s", got)
	}
}

// Another display's pictures aren't read by the size of this one's.
func TestInspectThenOtherDisplay(t *testing.T) {
	p := closer(t)
	id := p.model(`{"type":"computer.inspect"}`)[0]
	p.until("shown closer", func() bool { return strings.Contains(p.shown(), "<1920x1080>") })
	p.Do(Order{Do: "display", ID: 2})
	if got := p.result(id); got == "succeeded" {
		t.Errorf("came to %s", got)
	}
	p.Arranged() // waits for the change to be over
	p.pass(time.Second)
	p.Picture([]byte("<b>"), true, p.clock())
	if got := p.frameAt(p.clock()); got.W != 1024 || got.Display.X != 1920 {
		t.Errorf("read by one of %dx%d", got.W, got.H)
	}
	if got := p.shown(); got != "<a><1920x1080><b>" {
		t.Errorf("sent %s", got)
	}
}

// A session doesn't wait for a picture the one before was taking.
func TestInspectOutlivesItsSession(t *testing.T) {
	p := closer(t)
	taking, free := make(chan struct{}), make(chan struct{})
	p.box.closer = func(Frame) ([]byte, time.Time, error) { close(taking); <-free; return []byte("<old>"), p.clock(), nil }
	defer close(free)
	p.model(`{"type":"computer.inspect"}`)
	<-taking
	p.end("", nil)
	p.wire.mu.Lock()
	p.wire.up = false
	p.wire.mu.Unlock()
	p.Do(Order{Do: "start", Config: &Config{Display: 1, Voice: true}})
	p.until("offered again", func() bool { return p.count("offer") == 2 })
	p.Do(Order{Do: "answer", Status: 201, Body: `{"session":{"id":"s2"},"transport":{"type":"webrtc","sdp":"v=0 answer"}}`})
	p.until("answered", p.wire.answered)
	p.wire.on.Message([]byte(`{"type":"session.created","session":{"id":"s2"}}`))
	p.state(Ready)
	p.Picture([]byte("<b>"), true, p.clock())
	if got := p.shown(); got != "<a><b>" {
		t.Errorf("sent %s", got)
	}
}

func TestInspectOften(t *testing.T) {
	p := closer(t)
	p.box.closer = func(Frame) ([]byte, time.Time, error) { return []byte("<c>"), p.clock(), nil }
	var first, last time.Time
	for i := range inspectKept + 3 {
		p.pass(time.Second)
		last = p.clock()
		if i == 0 {
			first = last
		}
		id := p.model(`{"type":"computer.inspect"}`)[0]
		p.until("shown", func() bool { return strings.Count(p.shown(), "<c>") > i })
		p.pass(time.Millisecond)
		p.has(last)
		if got := p.result(id); got != "succeeded" {
			t.Fatalf("%d came to %s", i, got)
		}
	}
	if len(p.closeUps) != inspectKept || p.frameAt(last).W != 1920 || p.frameAt(first).W != 1280 {
		t.Errorf("%d kept, the last read as %d wide, the first as %d", len(p.closeUps), p.frameAt(last).W, p.frameAt(first).W)
	}
}

// inspects is the model asking to see the screen closer, having decided so on
// the picture of seen.
func (p *play) inspects(seen time.Time) string {
	p.seq++
	id, on := fmt.Sprintf("c%d", p.seq), ""
	if !seen.IsZero() {
		on = fmt.Sprintf(`"input_video_capture_ntp_ms":%f,`, unixMS(seen)+ntpEpoch)
	}
	p.wire.on.Message(fmt.Appendf(nil, `{"type":"computer.commands","batch_seq":1,"updates":[{"op":"ready","command_id":%q,%s"command":{"type":"computer.inspect"}}]}`, id, on))
	return id
}

// The model may ask again before it has seen the one it asked for: that one
// answers both, as ChatGPT says nothing of another.
func TestInspectAskedTwice(t *testing.T) {
	// asked is one having been asked for, on the picture of before, and
	// shown, of at.
	asked := func(t *testing.T) (p *play, before, at time.Time, first string) {
		p = closer(t)
		p.box.closer = func(Frame) ([]byte, time.Time, error) { return []byte("<c>"), p.clock(), nil }
		p.pass(time.Second)
		before = p.clock()
		p.pass(100 * time.Millisecond)
		first = p.inspects(before)
		p.closes(1)
		at = p.clock()
		p.pass(100 * time.Millisecond)
		return p, before, at, first
	}
	came := func(t *testing.T, p *play, id, want string) {
		t.Helper()
		if got := p.result(id); got != want {
			t.Fatalf("%s came to %s, not %s", id, got, want)
		}
	}
	t.Run("before it saw it", func(t *testing.T) {
		p, before, at, first := asked(t)
		second := p.inspects(before)
		p.has(at)
		came(t, p, first, "succeeded")
		came(t, p, second, "succeeded")
		p.closes(1)
	})
	// a new one answers any other
	for name, on := range map[string]func(at time.Time) time.Time{
		"having seen it":   func(at time.Time) time.Time { return at },
		"on none it names": func(time.Time) time.Time { return time.Time{} },
	} {
		t.Run(name, func(t *testing.T) {
			p, _, at, first := asked(t)
			p.has(at)
			came(t, p, first, "succeeded")
			second := p.inspects(on(at))
			p.closes(2)
			p.has(p.clock())
			came(t, p, second, "succeeded")
		})
	}
	t.Run("it never had the first", func(t *testing.T) {
		p := closer(t)
		p.wait = 30 * time.Millisecond
		p.pass(time.Second)
		before := p.clock()
		p.pass(100 * time.Millisecond)
		came(t, p, p.inspects(before), "inspection_timeout")
		came(t, p, p.inspects(before), "inspection_timeout")
	})
	t.Run("on another display since", func(t *testing.T) {
		p, before, at, first := asked(t)
		p.has(at)
		came(t, p, first, "succeeded")
		p.Do(Order{Do: "display", ID: 2})
		p.Arranged() // waits for the change to be over
		if got := p.result(p.inspects(before)); got == "succeeded" {
			t.Error("answered by the first one's")
		}
	})
}

// closes waits for the nth closer picture to be the last sent.
func (p *play) closes(n int) {
	p.Helper()
	p.until("shown", func() bool { return strings.Count(p.shown(), "<c>") == n })
}
