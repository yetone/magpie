package skydive

import (
	"cmp"
	"context"
	"math"
	"time"
)

// The video is small enough to follow a screen by, and small text is lost in
// it. The model asks to see such a screen closer (computer.inspect): it is
// sent one picture of it as large as it is worth, on its own, and the video
// waits until the model says it has that one. What it then decides on by that
// picture is given in that picture's pixels, not the video's, even when it
// comes seconds later: each command names its picture by when it was taken.

const (
	// inspectSide is the longest side such a picture has.
	inspectSide = 1920
	// inspectWait is how long the model has to say that it has it.
	inspectWait = 3 * time.Second
	// inspectKept is how many of them commands may still be decided on by.
	inspectKept = 8
)

// errNoCloser is why the model isn't sent one.
var errNoCloser = fails(noDetail, "the video shows all there is")

// InspectFor is the picture sent of d when the model asks to see it closer
// than in was, the video's: as large as inspectSide and d's own pixels let it
// be, the displays at its side as much larger. There is none when the video
// shows about as much already.
func InspectFor(d Display, was Frame) (Frame, bool) {
	beside := float64(was.Side) / float64(was.wide())
	scale := math.Min(d.Pixels, inspectSide/math.Max(d.W*(1+beside), d.H))
	side := func(v float64) int { return int(math.Round(v*scale/2)) * 2 } // colours are by twos
	f := Frame{H: side(d.H), Side: side(d.W * beside), Display: d.Rect}
	f.W = side(d.W) + f.Side
	return f, max(f.wide(), f.H)*10 >= max(was.wide(), was.H)*11
}

// closeUp is one of those pictures.
type closeUp struct {
	Frame
	// from is when it was taken and to when the first picture after it was,
	// in milliseconds as commands name them, 0 while it is the newest.
	from, to int64
	pic      []byte
	at       time.Time
	saw      chan struct{} // closed when the model has it
	seen     bool
	over     bool // the video goes on
}

// inspect sends the model one picture of the screen closer and waits until it
// has it. The model may ask again before it has seen the one it asked for,
// deciding on seen, a picture from before that: it is answered by it, and
// ChatGPT says nothing of another.
func (e *Engine) inspect(ctx context.Context, seen time.Time) error {
	e.mu.Lock()
	session, was, want := e.ctx, e.shot, e.cfg.Display
	if n := len(e.closeUps); n > 0 {
		// of this display: what was decided on before a change of it is stale
		if c := e.closeUps[n-1]; c.seen && seen.UnixMilli() < c.from {
			e.mu.Unlock()
			return nil
		}
	}
	e.mu.Unlock()
	if s, ok := e.toSee(want, was.ID); !ok || !s.same(was) {
		return fails(tooOld, "the display is changing")
	}
	f, more := InspectFor(was.Display, was.frame)
	if !more {
		return errNoCloser
	}
	c := &closeUp{Frame: f, saw: make(chan struct{})}
	e.mu.Lock()
	if e.ctx != session || e.gone == nil {
		e.mu.Unlock()
		return errInterrupted
	}
	// from before it is taken, so that no picture taken after it is sent
	// ahead of it
	e.closer = c
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		on := e.ctx == session && e.gone != nil
		if c.over = true; on {
			e.dark = true // until a whole one: the last sent was of another size
		}
		e.mu.Unlock()
		if on {
			e.Host.Keyframe()
		}
	}()
	pic, at, err := e.Host.Inspect(f, was.thumbs(f))
	if err != nil {
		return fails("execution_failed", err.Error())
	}
	now, view := e.awake(), e.sview()
	e.mu.Lock()
	if ctx.Err() != nil || !e.watched() { // paused, maybe: it isn't shown this
		e.mu.Unlock()
		return errInterrupted
	}
	c.pic, c.at, c.from = timed(pic, at, now-e.clock().Sub(at), asStill, view), at, at.UnixMilli()
	e.closeUps = append(e.closeUps, c)
	if n := len(e.closeUps); n > inspectKept {
		e.closeUps = append([]*closeUp(nil), e.closeUps[n-inspectKept:]...)
	}
	link := e.link
	e.mu.Unlock()
	if link == nil || !link.Video(c.pic, at) {
		return fails("execution_failed", "not connected")
	}
	select {
	case <-c.saw:
		return nil
	case <-ctx.Done():
		return errInterrupted
	case <-time.After(cmp.Or(e.wait, inspectWait)):
		return fails("inspection_timeout", "the model didn't say it has the picture")
	}
}

// inspected is the model saying that it has a picture taken at at, or later
// than that.
func (e *Engine) inspected(at time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if c := e.closer; c != nil && !c.seen && c.from != 0 && at.UnixMilli() >= c.from {
		c.seen = true
		close(c.saw)
	}
}

// whole is a picture that can be read by itself being asked for, as after a
// loss: the one the model is to see closer again, while it is waited for.
func (e *Engine) whole() {
	e.mu.Lock()
	c, link := e.closer, e.link
	again := c != nil && !c.over && c.pic != nil
	e.mu.Unlock()
	if again && link != nil {
		link.Video(c.pic, c.at)
		return
	}
	e.Host.Keyframe()
}

// frameAt is the picture that was the newest at at, which is when the one a
// command names was taken.
func (e *Engine) frameAt(at time.Time) Frame {
	e.mu.Lock()
	defer e.mu.Unlock()
	ms := at.UnixMilli()
	for _, c := range e.closeUps {
		if ms >= c.from && (c.to == 0 || ms < c.to) {
			return c.Frame
		}
	}
	return e.shot.frame
}
