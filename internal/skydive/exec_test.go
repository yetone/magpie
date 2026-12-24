package skydive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"
	"time"
)

// desk is a Desktop that keeps what was done to it.
type desk struct {
	mu    sync.Mutex
	x, y  float64
	log   []string
	moves int
	down  map[string]bool
	// layout is the keyboard's, the US one for what it lacks
	layout map[rune]uint16
	cmdQ   uint16 // the key that is Q with Cmd held, where layout's isn't
	stuck  uint16 // a key that can't be pressed
	jammed bool   // no button can

	pressing func() // runs as something goes down
}

func (d *desk) add(f string, a ...any) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.log = append(d.log, fmt.Sprintf(f, a...))
	return nil
}

func (d *desk) take() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := strings.Join(d.log, " ")
	d.log = nil
	return s
}

func (d *desk) held() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.down)
}

func (d *desk) mark(what string, down bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.down == nil {
		d.down = map[string]bool{}
	}
	if down {
		d.down[what] = true
	} else {
		delete(d.down, what)
	}
}

func (d *desk) Cursor() (float64, float64) { d.mu.Lock(); defer d.mu.Unlock(); return d.x, d.y }
func (d *desk) Move(x, y float64, _ string, _ Mod) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.x, d.y = x, y
	d.moves++
	return nil
}
func (d *desk) Button(b string, down bool, x, y float64, clicks int, m Mod) error {
	if down && d.jammed {
		return errors.New("refused")
	}
	if down && d.pressing != nil {
		d.pressing()
	}
	d.mark(b, down)
	return d.add("%s%s%d@%.0f,%.0f%s", b, sign(down), clicks, x, y, strings.Join(m.Names(), ""))
}
func (d *desk) Scroll(dx, dy float64, _ Mod) error { return d.add("scroll%.0f,%.0f", dx, dy) }
func (d *desk) Key(k Key, down bool, m Mod) error {
	if down && d.stuck != 0 && k.Code == d.stuck {
		return errors.New("refused")
	}
	if down && d.pressing != nil {
		d.pressing()
	}
	d.mark(fmt.Sprint(k), down)
	return d.add("%d%s%s", k.Code, sign(down), strings.Join(m.Names(), ""))
}
func (d *desk) Press(k Key, m Mod, s string) error {
	return d.add("%d(%s)%s", k.Code, s, strings.Join(m.Names(), ""))
}
func (d *desk) Type(s string) error { return d.add("type(%s)", s) }
func (d *desk) Layout(r rune) (uint16, bool, bool) {
	c, ok := d.layout[r]
	return c, false, ok
}
func (d *desk) CmdQ(code uint16) bool         { return d.cmdQ != 0 && d.cmdQ == code }
func (d *desk) Draw(c Command, _ Frame) error { return d.add("draw(%s)", c.Kind()) }
func (d *desk) ClearDrawings()                { _ = d.add("cleared") }

func sign(down bool) string {
	if down {
		return "+"
	}
	return "-"
}

func command(t *testing.T, raw string) Update {
	t.Helper()
	c, err := ParseCommand(json.RawMessage(raw))
	return Update{ID: "c", Command: c, Err: err, Seen: time.Now()}
}

// executor is one whose waits take no time; its clock goes on by them.
func executor(d *desk) *Executor {
	now := time.Unix(1_800_000_000, 0)
	return &Executor{Desk: d, Frame: func(time.Time) Frame { return FrameFor(Rect{0, 0, 1920, 1080}) },
		now: func() time.Time { return now },
		sleep: func(ctx context.Context, w time.Duration) error {
			now = now.Add(w)
			return ctx.Err()
		}}
}

func TestExecutor(t *testing.T) {
	for _, c := range []struct{ name, raw, want, code string }{
		{"click", `{"type":"computer.click","x":640,"y":360}`, "left+1@960,540 left-1@960,540", ""},
		{"right click where it is", `{"type":"click","button":"right"}`, "right+1@100,100 right-1@100,100", ""},
		{"a point off the picture", `{"type":"click","x":5000,"y":1}`, "", "execution_failed"},
		{"an unknown button", `{"type":"click","button":"sixth"}`, "", "execution_failed"},
		{"drag", `{"type":"drag","x":0,"y":0}`, "left+1@100,100 left-1@0,0", ""},
		{"a key", `{"type":"press","key":"return"}`, "36+ 36-", ""},
		{"a character is text", `{"type":"press","character":"é"}`, "type(é)", ""},
		{"a shortcut", `{"type":"hotkey","name":"cmd+shift+4"}`, "55+cmd 56+cmdshift 21+cmdshift 21-cmdshift 56-cmd 55-", ""},
		{"a shortcut as a key", `{"type":"press","key":"cmd+c"}`, "55+cmd 8+cmd 8-cmd 55-", ""},
		{"a character with Shift", `{"type":"press","key":"cmd++"}`, "55+cmd 56+cmdshift 24+cmdshift 24-cmdshift 56-cmd 55-", ""},
		{"that alone", `{"type":"press","key":"?"}`, "56+shift 44+shift 44-shift 56-", ""},
		{"locking the Mac", `{"type":"hotkey","name":"ctrl+cmd+q"}`, "", "unsupported_hotkey"},
		{"logging out", `{"type":"hotkey","keys":["cmd","shift","q"]}`, "", "unsupported_hotkey"},
		{"no such key", `{"type":"press","key":"hyperspace"}`, "", "unsupported_key"},
		{"text", `{"type":"text","text":"hello wide world, again"}`, "type(hello wide world) type(, again)", ""},
		{"scroll", `{"type":"scroll","dx":0,"dy":200}`, "scroll0,100 scroll0,100 scroll0,100", ""},
		{"a line", `{"type":"line","x1":0,"y1":0,"x2":5,"y2":5}`, "draw(line)", ""},
		{"clear", `{"type":"clear"}`, "cleared", ""},
		{"nothing known", `{"type":"computer.teleport"}`, "", "unsupported_command"},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := &desk{x: 100, y: 100}
			err := executor(d).Run(context.Background(), command(t, c.raw))
			if got := d.take(); got != c.want || code(err) != c.code {
				t.Errorf("did %q (%v), want %q %q", got, err, c.want, c.code)
			}
			if d.held() != 0 {
				t.Errorf("still held: %v", d.down)
			}
		})
	}
}

// The model says where to go and what to do there in two commands, sent before
// it has heard of either.
func TestClickAfterTheMoveThatFailed(t *testing.T) {
	for _, c := range []struct{ name, move, code string }{
		{"off the picture", `{"type":"computer.move","x":5000,"y":1}`, "execution_failed"},
		{"not readable", `{"type":"computer.move","x":[1],"y":1}`, "invalid_command"},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := &desk{x: 100, y: 100}
			e := executor(d)
			at := e.clock()
			run := func(raw string, seen time.Time) string {
				u := command(t, raw)
				u.Seen = seen
				return code(e.Run(context.Background(), u))
			}
			before := at.Add(-time.Second)
			if got := run(c.move, before); got != c.code {
				t.Fatalf("the move: %q", got)
			}
			for _, raw := range []string{`{"type":"computer.click"}`, `{"type":"computer.scroll","dy":200}`, `{"type":"computer.hold","button":"left"}`,
				`{"type":"computer.move","x":{"relative":5},"y":{"relative":0}}`} {
				if got := run(raw, before); got != c.code {
					t.Errorf("%s: %q", raw, got)
				}
			}
			if got := d.take(); got != "" {
				t.Errorf("did %q", got)
			}
			// a key is not for where the pointer is
			if got := run(`{"type":"computer.press","key":"return"}`, before); got != "" || d.take() != "36+ 36-" {
				t.Errorf("a key: %q", got)
			}
			// the model has seen since where the pointer is
			if got := run(`{"type":"computer.click"}`, at.Add(time.Second)); got != "" || d.take() != "left+1@100,100 left-1@100,100" {
				t.Errorf("a click it saw the place of: %q", got)
			}
			// and one move that works is enough
			if got := run(`{"type":"computer.move","x":640,"y":360}`, before); got != "" {
				t.Fatalf("a good move: %q", got)
			}
			d.take()
			if got := run(`{"type":"computer.click"}`, before); got != "" || d.take() != "left+1@960,540 left-1@960,540" {
				t.Errorf("a click after it: %q", got)
			}
		})
	}
}

// The model zooms in by holding Cmd and pressing the character it wants.
func TestShiftedCharacterWithAModifierHeld(t *testing.T) {
	d := &desk{}
	e := executor(d)
	for _, c := range []struct{ raw, want string }{
		{`{"type":"computer.hold","key":"cmd"}`, "55+cmd"},
		{`{"type":"computer.press","character":"+"}`, "56+cmdshift 24+cmdshift 24-cmdshift 56-cmd"},
		{`{"type":"computer.press","character":"="}`, "24+cmd 24-cmd"},
		{`{"type":"computer.hold","key":"+"}`, "24+cmd"},
		{`{"type":"computer.release","key":"+"}`, "24-cmd"},
		{`{"type":"computer.release"}`, "55-"},
	} {
		if err := e.Run(context.Background(), command(t, c.raw)); err != nil {
			t.Fatalf("%s: %v", c.raw, err)
		}
		if got := d.take(); got != c.want {
			t.Errorf("%s did %q, want %q", c.raw, got, c.want)
		}
	}
	if d.held() != 0 {
		t.Errorf("still held: %v", d.down)
	}
}

// A shortcut denied by itself is denied in parts too: the modifiers held
// first, then the key.
func TestDeniedInParts(t *testing.T) {
	for _, layout := range []map[rune]uint16{nil, {'q': 0, 'a': 12}} { // US, AZERTY
		deniedInParts(t, &desk{layout: layout})
	}
}

func deniedInParts(t *testing.T, d *desk) {
	e := executor(d)
	for _, raw := range []string{`{"type":"hold","key":"cmd"}`, `{"type":"hold","key":"ctrl"}`} {
		if err := e.Run(context.Background(), command(t, raw)); err != nil {
			t.Fatal(err)
		}
	}
	d.take()
	for _, raw := range []string{`{"type":"press","key":"q"}`, `{"type":"press","character":"q"}`, `{"type":"hold","key":"q"}`, `{"type":"hold","character":"q"}`} {
		if err := e.Run(context.Background(), command(t, raw)); code(err) != "unsupported_hotkey" {
			t.Errorf("%s: %v, %q", raw, err, d.take())
		}
	}
}

// "Dvorak – QWERTY ⌘" has ' on the key that is Q while Cmd is held: asked
// for by the character it types, that key logs out all the same.
func TestDeniedWhereCmdMovesTheLetters(t *testing.T) {
	dvorak := func() *desk { return &desk{layout: map[rune]uint16{'q': 7, '\'': 12, 'a': 0}, cmdQ: 12} }
	for _, raw := range []string{
		`{"type":"hotkey","name":"cmd+shift+'"}`,
		`{"type":"hotkey","name":"ctrl+cmd+'"}`,
		`{"type":"hotkey","keys":["cmd","shift","option","'"]}`,
		`{"type":"press","key":"cmd+shift+'"}`,
		`{"type":"hotkey","name":"cmd+shift+q"}`,
	} {
		d := dvorak()
		if err := executor(d).Run(context.Background(), command(t, raw)); code(err) != "unsupported_hotkey" || d.take() != "" {
			t.Errorf("%s: %v", raw, err)
		}
	}
	d := dvorak()
	e := executor(d)
	for _, raw := range []string{`{"type":"hold","key":"cmd"}`, `{"type":"hold","key":"shift"}`} {
		if err := e.Run(context.Background(), command(t, raw)); err != nil {
			t.Fatal(err)
		}
	}
	d.take()
	for _, raw := range []string{`{"type":"press","key":"'"}`, `{"type":"press","character":"'"}`, `{"type":"hold","key":"'"}`} {
		if err := e.Run(context.Background(), command(t, raw)); code(err) != "unsupported_hotkey" || d.take() != "" {
			t.Errorf("held in parts, %s: %v", raw, err)
		}
	}
	// the other keys are pressed as before
	d = dvorak()
	if err := executor(d).Run(context.Background(), command(t, `{"type":"hotkey","name":"cmd+shift+a"}`)); err != nil || !strings.Contains(d.take(), "0+cmdshift") {
		t.Errorf("cmd+shift+a: %v", err)
	}
}

func TestHeldKeys(t *testing.T) {
	d := &desk{x: 10, y: 10}
	e := executor(d)
	run := func(raw string) error { return e.Run(context.Background(), command(t, raw)) }
	if err := run(`{"type":"hold","key":"shift"}`); err != nil {
		t.Fatal(err)
	}
	if err := run(`{"type":"hold","button":"left"}`); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(e.Held()); got != "[shift]" || !e.Holding() {
		t.Errorf("held %s", got)
	}
	if err := run(`{"type":"text","text":"x"}`); code(err) != "execution_failed" {
		t.Errorf("text while keys are held: %v", err)
	}
	if err := run(`{"type":"click"}`); code(err) != "execution_failed" {
		t.Errorf("a click while the button is held: %v", err)
	}
	if err := run(`{"type":"release"}`); err != nil || e.Holding() || d.held() != 0 {
		t.Errorf("after release: %v, held %v", err, d.down)
	}
	if err := run(`{"type":"release","key":"cmd"}`); err != nil {
		t.Errorf("letting go of what isn't held: %v", err)
	}
}

// A game wants 1 kept down, 2 pressed and then an arrow, all with 1 still
// down. ChatGPT's model holds and presses such a key by its character.
func TestHeldCharacter(t *testing.T) {
	d := &desk{}
	e := executor(d)
	for _, c := range []struct{ raw, want, held string }{
		{`{"type":"computer.hold","character":"1"}`, "18+", "[1]"},
		{`{"type":"computer.press","character":"2"}`, "19(2)", "[1]"},
		{`{"type":"computer.press","key":"left"}`, "123+ 123-", "[1]"},
		{`{"type":"computer.hold","character":"W"}`, "13+", "[1 w]"},
		{`{"type":"computer.release","character":"1"}`, "18-", "[w]"},
		{`{"type":"computer.press","character":"1"}`, "18(1)", "[w]"},
		{`{"type":"computer.hold","button":"left"}`, "left+1@0,0", "[w the left mouse button]"},
		{`{"type":"computer.release"}`, "left-1@0,0 13-", "[]"},
	} {
		if err := e.Run(t.Context(), command(t, c.raw)); err != nil {
			t.Fatalf("%s: %v", c.raw, err)
		}
		if got := d.take(); got != c.want {
			t.Errorf("%s did %q, want %q", c.raw, got, c.want)
		}
		if got := fmt.Sprint(e.Down()); got != c.held {
			t.Errorf("after %s it holds %s, want %s", c.raw, got, c.held)
		}
	}
	if err := e.Run(t.Context(), command(t, `{"type":"computer.hold","character":"é"}`)); code(err) != "unsupported_key" || e.Holding() {
		t.Errorf("holding what no key has: %v", err)
	}
}

// Pressing a key that is held would let it go, so it is refused and stays
// down.
func TestPressedWhileHeld(t *testing.T) {
	d := &desk{}
	e := executor(d)
	if err := e.Run(t.Context(), command(t, `{"type":"hold","key":"a"}`)); err != nil {
		t.Fatal(err)
	}
	d.take()
	for _, raw := range []string{`{"type":"press","key":"a"}`, `{"type":"press","character":"a"}`, `{"type":"press","character":"A"}`, `{"type":"press","key":"cmd+a"}`} {
		err := e.Run(t.Context(), command(t, raw))
		if code(err) != "execution_failed" || !strings.Contains(err.Error(), "held already") {
			t.Errorf("%s: %v", raw, err)
		}
		if got := d.take(); got != "" || d.held() != 1 {
			t.Errorf("%s did %q, %d held", raw, got, d.held())
		}
	}
}

// A character is pressed on its own key, with the character on it: a game
// goes by the key and a text field by the character.
func TestCharacterIsItsKey(t *testing.T) {
	for _, c := range []struct {
		char, want string
		layout     map[rune]uint16
	}{
		{"a", "0(a)", nil},
		{"a", "12(a)", map[rune]uint16{'a': 12}}, // AZERTY
		{"A", "0(A)shift", nil},
		{"!", "18(!)shift", nil},
		{" ", "49( )", nil},
		{"é", "type(é)", nil},
		{"你", "type(你)", nil},
		{"ab", "type(ab)", nil},
	} {
		d := &desk{layout: c.layout}
		if err := executor(d).Run(t.Context(), command(t, fmt.Sprintf(`{"type":"press","character":%q}`, c.char))); err != nil {
			t.Errorf("%s: %v", c.char, err)
		}
		if got := d.take(); got != c.want {
			t.Errorf("%s did %q, want %q", c.char, got, c.want)
		}
	}
}

// A tab and a new line are pressed as their keys, on a keyboard that says
// which keys give them, as a Mac's does. Set as text on an event a tab had
// none, and reading its first unit ended magpie.
func TestTabAndNewLineAreKeys(t *testing.T) {
	for _, c := range []struct{ char, want string }{
		{"\t", "48+ 48-"}, {"\r", "36+ 36-"}, {"\n", "36+ 36-"}, {"\r\n", "36+ 36-"},
	} {
		d := &desk{layout: map[rune]uint16{'\t': 48, '\r': 36}}
		if err := executor(d).Run(t.Context(), command(t, fmt.Sprintf(`{"type":"press","character":%q}`, c.char))); err != nil {
			t.Errorf("%q: %v", c.char, err)
		}
		if got := d.take(); got != c.want {
			t.Errorf("%q did %q, want %q", c.char, got, c.want)
		}
	}
}

// A key that couldn't be pressed isn't held after: what is typed next goes.
func TestKeyRefused(t *testing.T) {
	d := &desk{stuck: 8}
	e := executor(d)
	if err := e.Run(t.Context(), command(t, `{"type":"computer.hotkey","name":"copy"}`)); err == nil {
		t.Fatal("a refused key went")
	}
	if e.Holding() || d.held() != 0 {
		t.Fatalf("still held: %v, %d down", e.Holding(), d.held())
	}
	d.take()
	if err := e.Run(t.Context(), command(t, `{"type":"computer.type","text":"on"}`)); err != nil || d.take() != "type(on)" {
		t.Errorf("the text after it: %v", err)
	}
	d.jammed = true
	if err := e.Run(t.Context(), command(t, `{"type":"computer.click"}`)); err == nil || e.Holding() {
		t.Fatalf("a refused click: %v, still held %v", err, e.Holding())
	}
	d.jammed = false
	if err := e.Run(t.Context(), command(t, `{"type":"computer.click"}`)); err != nil {
		t.Errorf("the click after it: %v", err)
	}
}

func TestDoubleClick(t *testing.T) {
	d := &desk{x: 100, y: 100}
	e := executor(d)
	for range 2 {
		if err := e.Run(context.Background(), command(t, `{"type":"click"}`)); err != nil {
			t.Fatal(err)
		}
	}
	if got := d.take(); !strings.Contains(got, "left+2@") {
		t.Errorf("two quick clicks: %s", got)
	}
	_ = e.sleep(context.Background(), time.Second)
	_ = e.Run(context.Background(), command(t, `{"type":"click"}`))
	if got := d.take(); !strings.Contains(got, "left+1@") {
		t.Errorf("a click a second later: %s", got)
	}
}

// Stopped in the middle, a click lets the button go and says it wasn't
// done.
func TestStoppedMidway(t *testing.T) {
	for _, raw := range []string{`{"type":"click"}`, `{"type":"drag","x":1000,"y":600}`, `{"type":"hotkey","name":"copy"}`, `{"type":"sleep","ms":5000}`} {
		d := &desk{x: 100, y: 100}
		e := executor(d)
		ctx, stop := context.WithCancel(context.Background())
		e.sleep = func(ctx context.Context, _ time.Duration) error { stop(); return ctx.Err() }
		if err := e.Run(ctx, command(t, raw)); code(err) != "user_input" {
			t.Errorf("%s: %v", raw, err)
		}
		if d.held() != 0 {
			t.Errorf("%s left held: %v", raw, d.down)
		}
	}
}

// A key or a button that goes down as everything is let go comes up again:
// the letting go is wholly before it, and then it isn't pressed, or after.
func TestLetGoAsItIsPressed(t *testing.T) {
	for _, raw := range []string{`{"type":"hold","key":"cmd"}`, `{"type":"click"}`, `{"type":"drag","x":1000,"y":600}`, `{"type":"hotkey","name":"copy"}`} {
		d := &desk{x: 100, y: 100}
		e := executor(d)
		ctx, stop := context.WithCancel(context.Background())
		gone := make(chan struct{})
		var once sync.Once
		d.pressing = func() {
			once.Do(func() {
				go func() { stop(); _ = e.ReleaseAll(); close(gone) }()
				select {
				case <-gone:
				case <-time.After(20 * time.Millisecond):
				}
			})
		}
		_ = e.Run(ctx, command(t, raw))
		<-gone
		if d.held() != 0 {
			t.Errorf("%s left held: %v", raw, d.down)
		}
	}
}

func TestMoveTime(t *testing.T) {
	near, far := moveTime(Balanced, 100), moveTime(Balanced, 1500)
	if near <= 0 || far <= near || far > time.Second {
		t.Errorf("100 points %v, 1500 points %v", near, far)
	}
	if got := moveTime(Deliberate, 600).Seconds(); math.Abs(got-600./2600) > .01 {
		t.Errorf("deliberate over 600 points: %.3fs", got)
	}
	if got := moveTime(Balanced, 600).Seconds(); math.Abs(got-600./5200) > .01 {
		t.Errorf("balanced over 600 points: %.3fs", got)
	}
	if moveTime(Fast, 1500) != 0 {
		t.Error("fast isn't at once")
	}
	// the model's own speed for one move wins
	d := &desk{}
	e := executor(d)
	at := e.now()
	if err := e.Run(context.Background(), command(t, `{"type":"move","x":1280,"y":0,"speed":1000}`)); err != nil {
		t.Fatal(err)
	}
	if took := e.now().Sub(at); took < 1800*time.Millisecond || took > 2*time.Second {
		t.Errorf("1919 points at 1000 a second took %v", took)
	}
}
