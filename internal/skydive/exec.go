package skydive

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// Desktop is what the executor acts on: the Mac's pointer and keyboard,
// and the drawings laid over its screen. Points are the desktop's.
type Desktop interface {
	Cursor() (x, y float64)
	// Move puts the pointer at x, y; button is the one held, "" for none
	Move(x, y float64, button string, mods Mod) error
	Button(button string, down bool, x, y float64, clicks int, mods Mod) error
	Scroll(dx, dy float64, mods Mod) error
	Key(k Key, down bool, mods Mod) error
	// Press presses k and lets it go, and the app gets the character text
	// from it, whatever the keyboard in use has there
	Press(k Key, mods Mod, text string) error
	// Type types text as it is, whatever the keyboard's layout
	Type(text string) error
	// Layout is a character's key on the keyboard in use, and whether it
	// takes Shift
	Layout(r rune) (code uint16, shift, ok bool)
	// CmdQ says a key is Q while Cmd is held: a layout can have its
	// letters elsewhere then, as "Dvorak – QWERTY ⌘" does
	CmdQ(code uint16) bool
	// Draw does a drawing command
	Draw(c Command, f Frame) error
	// ClearDrawings takes every drawing off the screen
	ClearDrawings()
}

// Speed is how fast the pointer goes, which doesn't change the model's.
type Speed string

const (
	Deliberate Speed = "deliberate"
	Balanced   Speed = "balanced"
	Fast       Speed = "fast"
)

// rate is the points a second the pointer moves at over 600 points; 0
// moves at once. The two are ChatGPT's own app's.
func (s Speed) rate() float64 {
	switch s {
	case Deliberate:
		return 2600
	case Fast:
		return 0
	}
	return 5200
}

// moveTime is how long the pointer takes over d points: longer for a
// longer way, but by its logarithm, as a hand does.
func moveTime(s Speed, d float64) time.Duration {
	r := s.rate()
	if r == 0 || d < 2 {
		return 0
	}
	const at = 600
	t := at / r * math.Log1p(d/60) / math.Log1p(at/60)
	return time.Duration(t * float64(time.Second))
}

// Executor does the model's commands one after another and says truthfully
// what came of each.
type Executor struct {
	Desk Desktop
	// Frame is the picture a command was decided on by, which was taken at
	// seen
	Frame func(seen time.Time) Frame
	Speed func() Speed
	// Allowed says why a command mustn't be done: the user has
	// taken over, the session is paused, a review is up
	Allowed func(u Update) error
	// Review shows the user what is about to be done and waits; an error
	// is the user's no
	Review func(ctx context.Context, c Command) error
	// Thumb is the display whose small picture is at a point of the picture
	// taken at seen, 0 for none there; in is false for one of the screen
	Thumb func(seen time.Time, x, y float64) (id uint32, in bool)
	// Turn shows the model that display
	Turn func(id uint32) error
	// Reach sees to it that what is done with the pointer at a point gets to
	// the app there, and says why it can't
	Reach func(ctx context.Context, x, y float64) error
	// Inspect shows the model the screen closer; nil when it can't be
	Inspect func(ctx context.Context, seen time.Time) error
	// Hangup ends the session, as the model asked
	Hangup func()

	now   func() time.Time
	sleep func(context.Context, time.Duration) error

	seen   time.Time // of the command being done
	beside bool      // that one was done in the strip, not on the desktop
	// when a command that was to take the pointer to a point last failed, and
	// with what code: "" once the pointer was taken to one after it
	missed   time.Time
	missedBy string

	mu     sync.Mutex
	aim    uint32 // the display whose small picture the model's pointer is on
	mods   Mod
	keys   []Key
	names  map[Key]string // what the model called those it holds
	button string
	clicks int
	click  struct {
		at     time.Time
		x, y   float64
		button string
	}
}

func (e *Executor) clock() time.Time {
	if e.now != nil {
		return e.now()
	}
	return time.Now()
}

func (e *Executor) wait(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	if e.sleep != nil {
		return e.sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// errInterrupted is a command given up because the user stopped it or took
// the Mac over.
var errInterrupted = &CommandError{Code: byUser, Message: "interrupted by the user"}

// Held are the modifiers the model holds down now.
func (e *Executor) Held() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.mods.Names()
}

// Down is every key and button the model holds down now, as it named them,
// the first held first.
func (e *Executor) Down() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []string
	for _, k := range e.keys {
		if n := e.names[k]; n != "" { // not one a shortcut is pressing
			out = append(out, n)
		}
	}
	if e.button != "" {
		out = append(out, "the "+e.button+" mouse button")
	}
	return out
}

// Holding says a key or button is held down for the model.
func (e *Executor) Holding() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.mods != 0 || len(e.keys) > 0 || e.button != ""
}

// Run does one command and returns when it is done. One for where the pointer
// is fails with the one that was to take it there: the model says both at
// once, and a click would land wherever the pointer happens to be.
func (e *Executor) Run(ctx context.Context, u Update) error {
	c := u.Command
	to := mouse(c) && (u.Err != nil || c.X != nil && c.Y != nil && !c.X.Relative && !c.Y.Relative)
	if mouse(c) && !to && e.missedBy != "" && u.Seen.Before(e.missed) {
		return fails(e.missedBy, "the pointer didn't get to where the command before it was to take it")
	}
	err := e.run(ctx, u)
	if to {
		e.missed, e.missedBy = e.clock(), ""
		if err != nil {
			e.missedBy = ResultOf("", 0, err).Code
		}
	}
	return err
}

func (e *Executor) run(ctx context.Context, u Update) error {
	if u.Err != nil {
		return u.Err
	}
	if err := ctx.Err(); err != nil {
		return errInterrupted
	}
	if e.Allowed != nil {
		if err := e.Allowed(u); err != nil {
			return err
		}
	}
	e.seen, e.beside = u.Seen, false
	done, err := e.inStrip(u.Command)
	if !done {
		err = e.do(ctx, u.Command)
	}
	if err != nil && ctx.Err() != nil {
		return errInterrupted
	}
	return err
}

// inStrip does a command that is about the small pictures of the displays, by
// which the model chooses the one it sees. The Mac's own pointer stays where
// it is. It says whether c was one, done or not.
func (e *Executor) inStrip(c Command) (bool, error) {
	if !mouse(c) {
		return false, nil
	}
	kind := c.Kind()
	id := e.aimed()
	in := id != 0
	if c.X != nil || c.Y != nil {
		if c.X == nil || c.Y == nil || c.X.Relative || c.Y.Relative {
			if !in {
				return false, nil
			}
			return true, fails("execution_failed", "the pointer is on a display's small picture: give a point")
		}
		if in = false; e.Thumb != nil {
			id, in = e.Thumb(e.seen, c.X.Value, c.Y.Value)
		}
	}
	if !in {
		e.aimAt(0)
		return false, nil
	}
	e.beside = true
	switch {
	case id == 0:
		return true, fails("execution_failed", "no display is there")
	case kind != "move" && kind != "click":
		return true, fails("execution_failed", "a display's small picture can only be clicked")
	case e.heldButton() != "":
		return true, fails("execution_failed", "a mouse button is held")
	case kind == "move":
		e.aimAt(id)
		return true, nil
	}
	e.aimAt(0)
	return true, e.Turn(id)
}

func (e *Executor) aimed() uint32 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.aim
}

func (e *Executor) aimAt(id uint32) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.aim = id
}

func fails(code, msg string) error { return &CommandError{Code: code, Message: msg} }

func (e *Executor) do(ctx context.Context, c Command) error {
	switch c.Kind() {
	case "move":
		x, y, err := e.point(c)
		if err != nil {
			return err
		}
		return e.glide(ctx, x, y, c.Speed)
	case "click":
		return e.doClick(ctx, c)
	case "drag":
		x, y, err := e.point(c)
		if err != nil {
			return err
		}
		if e.heldButton() == "" {
			if err := e.press(ctx, "left"); err != nil {
				return err
			}
			if err := e.wait(ctx, 40*time.Millisecond); err != nil {
				_ = e.letGo("left")
				return err
			}
			err := e.glideHeld(ctx, x, y, c.Speed)
			if up := e.letGo("left"); err == nil {
				err = up
			}
			return err
		}
		return e.glideHeld(ctx, x, y, c.Speed)
	case "hold":
		return e.hold(ctx, c)
	case "release":
		return e.release(c)
	case "press", "key":
		return e.tap(ctx, c)
	case "hotkey":
		ch, ok := hotkeyChord(c.Name, c.Keys)
		if !ok {
			return fails("unsupported_hotkey", "no shortcut "+c.Name)
		}
		return e.chord(ctx, ch)
	case "text", "type":
		if c.Text == "" {
			return nil
		}
		if e.Holding() {
			return fails("execution_failed", "release every key before text")
		}
		return e.typeText(ctx, c.Text)
	case "scroll":
		return e.scroll(ctx, c)
	case "sleep":
		return e.wait(ctx, sleepFor(c))
	case "wait":
		return nil
	case "inspect":
		if e.Inspect != nil {
			return e.Inspect(ctx, e.seen)
		}
	case "confirm":
		if strings.EqualFold(c.Action, "cancel") {
			return nil
		}
		if e.Review == nil {
			return nil
		}
		return e.Review(ctx, c)
	case "confirm.cancel":
		return nil
	case "stop":
		e.ReleaseAll()
		return nil
	case "hangup":
		e.ReleaseAll()
		if e.Hangup != nil {
			e.Hangup()
		}
		return nil
	case "clear", "annotations.clear":
		e.Desk.ClearDrawings()
		return nil
	}
	if e.Desk != nil && IsDrawing(c) {
		return e.Desk.Draw(c, e.Frame(e.seen))
	}
	return fails("unsupported_command", c.Type)
}

// sleepFor is how long a sleep lasts: 20 seconds at most, for the picture
// to go on being looked at.
func sleepFor(c Command) time.Duration {
	ms := 100.0
	if c.MS != nil {
		ms = *c.MS
	} else if c.Duration != nil {
		ms = *c.Duration
	}
	if math.IsNaN(ms) || ms < 0 {
		ms = 0
	}
	return time.Duration(math.Min(ms, 20000) * float64(time.Millisecond))
}

// point is where a command points on the desktop, the pointer's own place
// where it gives none.
func (e *Executor) point(c Command) (float64, float64, error) {
	f := e.Frame(e.seen)
	cx, cy := e.Desk.Cursor()
	if c.X == nil && c.Y == nil {
		return cx, cy, nil
	}
	if f.W == 0 {
		return 0, 0, fails("execution_failed", "no picture yet")
	}
	sx, sy := f.Scale()
	px, py := f.ToPicture(cx, cy)
	x, y := px, py
	rel := false
	if c.X != nil {
		if x = c.X.Value; c.X.Relative {
			x, rel = px+c.X.Value, true
		}
	}
	if c.Y != nil {
		if y = c.Y.Value; c.Y.Relative {
			y, rel = py+c.Y.Value, true
		}
	}
	if rel {
		gx, gy := f.Clamp(f.Display.X+x*sx, f.Display.Y+y*sy)
		return gx, gy, nil
	}
	gx, gy, ok := f.ToDesktop(x, y)
	if !ok {
		return 0, 0, fails("execution_failed", "the point is outside the picture")
	}
	return gx, gy, nil
}

func (e *Executor) heldButton() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.button
}

func (e *Executor) heldMods() Mod {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.mods
}

func (e *Executor) glideHeld(ctx context.Context, x, y float64, speed *float64) error {
	return e.glideFor(ctx, x, y, speed, 120*time.Millisecond)
}

func (e *Executor) glide(ctx context.Context, x, y float64, speed *float64) error {
	least := time.Duration(0)
	if e.heldButton() != "" {
		least = 120 * time.Millisecond // a drag an app can follow
	}
	return e.glideFor(ctx, x, y, speed, least)
}

// glideFor moves the pointer to x, y in small steps, easing in and out.
func (e *Executor) glideFor(ctx context.Context, x, y float64, speed *float64, least time.Duration) error {
	x0, y0 := e.Desk.Cursor()
	d := math.Hypot(x-x0, y-y0)
	s := Balanced
	if e.Speed != nil {
		s = e.Speed()
	}
	dur := moveTime(s, d)
	if speed != nil && *speed >= 1 && !math.IsInf(*speed, 0) {
		dur = time.Duration(d / *speed * float64(time.Second))
	}
	dur = min(max(dur, least), 10*time.Second)
	const step = 8 * time.Millisecond
	n := int(dur / step)
	for i := 1; i < n; i++ {
		t := float64(i) / float64(n)
		t = t * t * (3 - 2*t)
		if err := e.move(ctx, x0+(x-x0)*t, y0+(y-y0)*t); err != nil {
			return err
		}
		if err := e.wait(ctx, step); err != nil {
			return err
		}
	}
	err := e.reach(ctx, x, y)
	if err == errInterrupted {
		return err
	}
	// there even when it isn't to do anything there: what comes next is
	// refused too, where from another place it would press what is at that
	return cmp.Or(e.move(ctx, x, y), err)
}

func (e *Executor) reach(ctx context.Context, x, y float64) error {
	if e.Reach == nil {
		return nil
	}
	return e.Reach(ctx, x, y)
}

// move puts the pointer there, with what is held. Like every key and button
// it is posted with mu held and only while the command goes on: ReleaseAll,
// called once the command is given up, comes before it or after it, never
// between, and nothing goes down behind it.
func (e *Executor) move(ctx context.Context, x, y float64) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	return e.Desk.Move(x, y, e.button, e.mods)
}

// press puts a mouse button down where the pointer is. A press soon after one
// at the same place counts up, for a double click.
func (e *Executor) press(ctx context.Context, button string) error {
	x, y := e.Desk.Cursor()
	if err := e.reach(ctx, x, y); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if e.button != "" {
		return fails("execution_failed", "a mouse button is already held")
	}
	now := e.clock()
	if e.click.button == button && now.Sub(e.click.at) < 500*time.Millisecond && math.Hypot(x-e.click.x, y-e.click.y) < 4 {
		e.clicks++
	} else {
		e.clicks = 1
	}
	e.click.at, e.click.x, e.click.y, e.click.button = now, x, y, button
	if err := e.Desk.Button(button, true, x, y, e.clicks, e.mods); err != nil {
		return err
	}
	e.button = button
	return nil
}

// letGo lets go of a mouse button, unless ReleaseAll has: the button may be
// the user's by now.
func (e *Executor) letGo(button string) error {
	x, y := e.Desk.Cursor()
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.button != button {
		return nil
	}
	e.button = ""
	return e.Desk.Button(button, false, x, y, e.clicks, e.mods)
}

func buttonNamed(s string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "left", "primary":
		return "left", true
	case "right", "secondary":
		return "right", true
	case "middle", "center", "wheel":
		return "middle", true
	}
	return "", false
}

func (e *Executor) doClick(ctx context.Context, c Command) error {
	button, ok := buttonNamed(c.Button)
	if !ok {
		return fails("execution_failed", "no mouse button "+c.Button)
	}
	if c.X != nil || c.Y != nil {
		x, y, err := e.point(c)
		if err != nil {
			return err
		}
		if err := e.glide(ctx, x, y, c.Speed); err != nil {
			return err
		}
		if err := e.wait(ctx, 15*time.Millisecond); err != nil {
			return err
		}
	}
	if err := e.press(ctx, button); err != nil {
		return err
	}
	// the button is let go whatever ends the wait
	werr := e.wait(ctx, 25*time.Millisecond)
	if err := e.letGo(button); err != nil {
		return err
	}
	return werr
}

func (e *Executor) hold(ctx context.Context, c Command) error {
	if name := cmp.Or(c.Key, c.Character); name != "" {
		k, ok := KeyNamed(name, e.Desk.Layout)
		if !ok {
			return fails("unsupported_key", name)
		}
		if err := e.keyDown(ctx, k.bare()); err != nil {
			return err
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.names == nil {
			e.names = map[Key]string{}
		}
		e.names[k.bare()] = strings.ToLower(name)
		return nil
	}
	button, ok := buttonNamed(c.Button)
	if !ok {
		return fails("execution_failed", "no mouse button "+c.Button)
	}
	if c.X != nil || c.Y != nil {
		x, y, err := e.point(c)
		if err != nil {
			return err
		}
		if err := e.glide(ctx, x, y, c.Speed); err != nil {
			return err
		}
	}
	return e.press(ctx, button)
}

func (e *Executor) release(c Command) error {
	name := cmp.Or(c.Key, c.Character)
	switch {
	case name != "":
		k, ok := KeyNamed(name, e.Desk.Layout)
		if !ok {
			return fails("unsupported_key", name)
		}
		return e.keyUp(k.bare())
	case c.Button != "":
		button, ok := buttonNamed(c.Button)
		if !ok {
			return fails("execution_failed", "no mouse button "+c.Button)
		}
		return e.letGo(button)
	}
	return e.ReleaseAll()
}

var errDenied = &CommandError{Code: "unsupported_hotkey", Message: "this shortcut locks or logs out the Mac"}

// denied says the engine never presses the key with those modifiers. The
// shortcut follows the letter, wherever the keyboard in use has it.
func (e *Executor) denied(mods Mod, k Key) bool {
	if k.Mod != 0 || !slices.Contains(deniedQ, mods&^ModFn) {
		return false
	}
	if q, ok := KeyNamed("q", e.Desk.Layout); ok && q.Code == k.Code {
		return true
	}
	return e.Desk.CmdQ(k.Code)
}

func (e *Executor) keyDown(ctx context.Context, k Key) error {
	// however it was put together: held in parts, or a chord on top of
	// modifiers held
	if e.denied(e.heldMods(), k) {
		return errDenied
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if slices.Contains(e.keys, k) {
		return nil
	}
	// one that didn't go down isn't kept as held: no text could follow
	if err := e.Desk.Key(k, true, e.mods|k.Mod); err != nil {
		return err
	}
	e.keys = append(e.keys, k)
	e.mods |= k.Mod
	return nil
}

func (e *Executor) keyUp(k Key) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	i := slices.Index(e.keys, k)
	if i < 0 {
		return nil
	}
	e.keys = slices.Delete(e.keys, i, i+1)
	delete(e.names, k)
	e.mods &^= k.Mod
	return e.Desk.Key(k, false, e.mods)
}

// ReleaseAll lets go of every key and button the model holds, the last
// first. It is done on every stop and pause.
func (e *Executor) ReleaseAll() error { return e.LetGo(onBoth) }

// LetGo lets go of what the model holds of h, the last first.
func (e *Executor) LetGo(h Hands) error {
	var first error
	if b := e.heldButton(); b != "" && h&OnMouse != 0 {
		first = e.letGo(b)
	}
	for h&OnKeys != 0 {
		e.mu.Lock()
		if len(e.keys) == 0 {
			e.mods = 0
			e.mu.Unlock()
			break
		}
		k := e.keys[len(e.keys)-1]
		e.mu.Unlock()
		if err := e.keyUp(k); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func (e *Executor) tap(ctx context.Context, c Command) error {
	name := c.Key
	if name == "" {
		name = c.Name
	}
	if c.Character != "" {
		// with a modifier held a character is part of a shortcut
		if e.heldMods()&^ModShift == 0 {
			return e.character(ctx, c.Character)
		}
		name = c.Character
	}
	if name == "" {
		return fails("unsupported_key", "no key")
	}
	if strings.Contains(name, "+") && len(name) > 1 {
		if ch, ok := hotkeyChord(name, nil); ok {
			return e.chord(ctx, ch)
		}
	}
	return e.chord(ctx, chord{key: name})
}

// character presses the key s is on, which gives the app s: a text field
// takes the character, and a game the key. One no key has is typed as text.
func (e *Executor) character(ctx context.Context, s string) error {
	// a tab and a new line are what their keys do, no text to set on an event
	switch s {
	case "\t":
		return e.chord(ctx, chord{key: "tab"})
	case "\r", "\n", "\r\n":
		return e.chord(ctx, chord{key: "return"})
	}
	r, size := utf8.DecodeRuneInString(s)
	k, ok := KeyNamed(s, e.Desk.Layout)
	if !ok || size != len(s) {
		return e.Desk.Type(s)
	}
	mods := e.heldMods()
	if k.Shift || unicode.IsUpper(r) {
		mods |= ModShift
	}
	if k = k.bare(); e.isHeld(k) {
		return heldAlready(s)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return e.Desk.Press(k, mods, s)
}

func (e *Executor) isHeld(k Key) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Contains(e.keys, k)
}

// heldAlready is why a key the model holds isn't pressed: that would let it
// go.
func heldAlready(name string) error {
	return fails("execution_failed", name+" is held already: release it before pressing it")
}

// chord presses a key with its modifiers and lets them go again, on top of
// those already held.
func (e *Executor) chord(ctx context.Context, c chord) error {
	k, ok := KeyNamed(c.key, e.Desk.Layout)
	if !ok {
		return fails("unsupported_key", c.key)
	}
	if k.Shift {
		k, c.mods = k.bare(), c.mods|ModShift
	}
	held := e.heldMods()
	if e.denied(held|c.mods, k) { // before a modifier goes down
		return errDenied
	}
	if e.isHeld(k) {
		return heldAlready(c.key)
	}
	var down []Key
	up := func() {
		for i := len(down) - 1; i >= 0; i-- {
			_ = e.keyUp(down[i])
		}
	}
	for _, m := range modNames {
		if c.mods&m.mod != 0 && held&m.mod == 0 {
			mk := Key{Code: m.code, Mod: m.mod}
			if err := e.keyDown(ctx, mk); err != nil {
				up()
				return err
			}
			down = append(down, mk)
		}
	}
	defer up()
	if err := e.keyDown(ctx, k); err != nil {
		return err
	}
	werr := e.wait(ctx, pressed)
	if err := e.keyUp(k); err != nil {
		return err
	}
	return werr
}

// typeText types in runs short enough to be stopped between.
func (e *Executor) typeText(ctx context.Context, s string) error {
	const run = 16
	rs := []rune(s)
	for len(rs) > 0 {
		n := min(run, len(rs))
		if err := e.Desk.Type(string(rs[:n])); err != nil {
			return err
		}
		rs = rs[n:]
		if err := e.wait(ctx, 12*time.Millisecond); err != nil {
			return err
		}
	}
	return nil
}

// scroll turns the wheel by picture pixels, over the point given.
func (e *Executor) scroll(ctx context.Context, c Command) error {
	if c.X != nil || c.Y != nil {
		x, y, err := e.point(c)
		if err != nil {
			return err
		}
		if err := e.glide(ctx, x, y, c.Speed); err != nil {
			return err
		}
	}
	x, y := e.Desk.Cursor()
	if err := e.reach(ctx, x, y); err != nil {
		return err
	}
	sx, sy := e.Frame(e.seen).Scale()
	var dx, dy float64
	if c.DX != nil {
		dx = c.DX.Value * sx
	}
	if c.DY != nil {
		dy = c.DY.Value * sy
	}
	// in steps, as a wheel turns, so a page that loads as it goes follows
	const most = 120.0
	n := int(math.Ceil(math.Max(math.Abs(dx), math.Abs(dy)) / most))
	n = min(max(n, 1), 60)
	for i := 0; i < n; i++ {
		if err := e.Desk.Scroll(dx/float64(n), dy/float64(n), e.heldMods()); err != nil {
			return err
		}
		if i < n-1 {
			if err := e.wait(ctx, 12*time.Millisecond); err != nil {
				return err
			}
		}
	}
	return nil
}
