package gui

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/fonts"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/skydive"
	"github.com/yetone/magpie/internal/skydive/live"
	"github.com/yetone/magpie/internal/skydive/memory"
	"github.com/yetone/magpie/internal/skydive/turn"
	"github.com/yetone/magpie/internal/uilang"
)

// Skydive in the app: a small window over everything, opened by a shortcut,
// where the user types or says what ChatGPT, or another model of theirs
// that sees images, should do on this Mac
// (assets/plugins/skydive/window.html), and its page in the main window
// (plugins/skydive), which has the switch and the choices. The session
// itself is internal/skydive's; this file is what both pages talk to, and
// the window itself is skydive_darwin.go's.
//
// Whoever reaches these routes has the model use this computer, so only the
// app's own windows are answered (skydiveDesk.from): never a browser, on
// this computer or another, nor a page of somebody else's shown in one of
// magpie's windows.

// skydiver is a host with a Skydive window: the Mac app's.
type skydiver interface {
	// ShowSkydive shows the window with the keyboard in it.
	ShowSkydive()
	HideSkydive()
	// FitSkydive makes the window as tall as its page, its top where it is.
	FitSkydive(height int)
	// YieldSkydive gives the keyboard back to the app the user was in.
	YieldSkydive()
	// BindSkydive binds the shortcut s in place of the one before, "" for
	// none, and says why it couldn't.
	BindSkydive(s string) error
	ShowMain(view string)
	OpenURL(url string) error
}

// skydivePanes are System Settings' panes for the system's permissions, by
// skydive.Permission. macOS asks for each once; after a no it is given there.
var skydivePanes = []string{
	skydive.ScreenRecording: "x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture",
	skydive.Accessibility:   "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility",
	skydive.Microphone:      "x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone",
}

// skydiveHeader is on every request of magpie's own pages. A page of
// another origin that sends it to magpie's port has to ask first, and is
// told no; at the app's own address appPageOnly's key keeps it out.
const skydiveHeader = "X-Magpie-Skydive"

// The floating window's name, and the page it shows.
const (
	skydiveWindow = "skydive"
	skydiveAsset  = "/plugins/skydive/window.html"
)

// skydivePoll is how long a page's read waits for something new.
const skydivePoll = 25 * time.Second

var (
	errSkydiveHere = errors.New("Skydive works in magpie's Mac app only")
	errSkydiveOff  = errors.New("Skydive is off")
)

// skydiveDesk is the one session of this app and the window beside it.
type skydiveDesk struct {
	available bool
	make      func() *skydive.Client
	most      func(skydive.View, bool) time.Duration // skydiveIdle
	saves     func() string                          // downloads

	own  func() bool  // live.Own
	old  func() bool  // live.OldGrants
	back func() error // live.GiveBack

	mu     sync.Mutex
	app    skydiver // the app it is in, once that is up (skydive_darwin.go)
	client *skydive.Client
	closed bool
	stop   context.CancelFunc
	asked  time.Time // when a page last asked for something
	shown  bool      // the window is on the screen
	typing bool      // and has the keyboard
	ids    []uint32  // it, as the system numbers it
	shades []uint32  // and the shadow under it
	bound  string    // the shortcut in force
	taken  string    // the one that couldn't be
	by     [2]string // the model chosen in ChatGPT's place and its name, once found
}

func newSkydiveDesk(available bool, make func() *skydive.Client) *skydiveDesk {
	return &skydiveDesk{available: available, make: make, most: skydiveIdle, saves: downloads,
		own: live.Own, old: live.OldGrants, back: live.GiveBack}
}

// theSkydive is the app's.
var theSkydive = newSkydiveDesk(skydive.Available, live.New)

// session is the client, made on its first use.
func (d *skydiveDesk) session() *skydive.Client {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.client == nil {
		d.client = d.make()
		d.client.Forgets = func() bool { return !gateway.SkydiveRemembers() }
		d.client.Through, d.client.Loud = skydiveThrough, skydiveLoud
		if !d.closed {
			ctx, stop := context.WithCancel(context.Background())
			d.stop = stop
			go d.keep(ctx, d.client)
		}
	}
	return d.client
}

// close ends the session as the app quits.
func (d *skydiveDesk) close() {
	d.mu.Lock()
	c, stop := d.client, d.stop
	d.closed, d.stop = true, nil
	d.mu.Unlock()
	if stop != nil {
		stop()
	}
	if c != nil {
		c.Close()
	}
}

// How long a session nobody uses goes on. The model is shown the screen all
// that while, and a session costs allowance, so one that waits is ended: the
// next thing typed starts another.
const (
	skydiveIdleHidden = time.Minute
	skydiveIdleShown  = 5 * time.Minute
	skydiveIdleVoice  = 10 * time.Minute // listening
	skydiveIdlePaused = 10 * time.Minute
)

// skydiveIdle is how long v may go on as it is, 0 for as long as it takes.
// With no session on it is how long the engine's process stays.
func skydiveIdle(v skydive.View, shown bool) time.Duration {
	switch {
	case !v.Live():
		return skydiveIdleHidden
	case v.State == skydive.Paused:
		return skydiveIdlePaused
	case v.State != skydive.Ready:
		return 0
	case v.Voice && !v.Muted:
		return skydiveIdleVoice
	case shown:
		return skydiveIdleShown
	}
	return skydiveIdleHidden
}

// keep ends a session that has waited its time, and the engine's process
// once there has been none for a while.
func (d *skydiveDesk) keep(ctx context.Context, c *skydive.Client) {
	type still struct {
		state, reason        string
		voice, muted, onview bool
	}
	var was still
	var since time.Time
	for ctx.Err() == nil {
		v := c.View()
		d.mu.Lock()
		shown, asked := d.shown, d.asked
		d.mu.Unlock()
		if now := (still{v.State, v.Reason, v.Voice, v.Muted, shown}); now != was {
			was, since = now, time.Now()
		}
		if asked.After(since) {
			since = asked
		}
		wait, over := ctx, context.CancelFunc(func() {})
		if most := d.most(v, shown); most > 0 {
			if left := most - time.Since(since); left > 0 {
				wait, over = context.WithTimeout(ctx, left)
			} else if v.Live() {
				_ = c.Do(skydive.Order{Do: "end", Reason: "idle"})
			} else {
				c.Close()
			}
		}
		c.Wait(wait, v.Seq)
		over()
	}
}

// window says how the Skydive window is now: its numbers, those of what is
// drawn under it, whether it is on the screen and whether it has the
// keyboard.
func (d *skydiveDesk) window(ids, shades []uint32, shown, typing bool) {
	d.mu.Lock()
	same := d.shown == shown && d.typing == typing && slices.Equal(d.ids, ids) && slices.Equal(d.shades, shades)
	came := typing && !d.typing
	d.shown, d.typing, d.ids, d.shades = shown, typing, slices.Clone(ids), slices.Clone(shades)
	c := d.client
	d.mu.Unlock()
	if !same && c != nil {
		_ = c.Do(skydive.Order{Do: "composer", IDs: ids, Shades: shades, On: typing})
		c.Touch()
	}
	if came {
		go d.ahead(settings.Load())
	}
}

// ahead has a session connected before one is asked for, as ChatGPT's own
// client does when its composer gets the keyboard: connecting takes seconds,
// and the words are usually typed by then. The engine shows it nothing until
// it is asked for, and ends it when it isn't. Another model needs none.
func (d *skydiveDesk) ahead(s settings.Settings) {
	if !d.available || !s.Skydive || s.SkydivePrefs.By != "" || len(skydiveAccounts()) == 0 {
		return
	}
	d.mu.Lock()
	d.asked = time.Now() // the engine stays for as long as it waits
	d.mu.Unlock()
	c := d.session()
	conf, _ := d.config(s, false)
	_ = c.Do(skydive.Order{Do: "ahead", Config: conf})
}

// unasked ends the session connected ahead, if there is one: what it was
// offered with is no longer so.
func (d *skydiveDesk) unasked() {
	d.mu.Lock()
	c := d.client
	d.mu.Unlock()
	if c != nil {
		_ = c.Do(skydive.Order{Do: "unasked"})
	}
}

// config is a session as the user's choices have it, and whether the
// keyboard is in the window now.
func (d *skydiveDesk) config(s settings.Settings, voice bool) (*skydive.Config, bool) {
	p := s.SkydivePrefs
	c := &skydive.Config{Model: skydive.ModelDefault, Speed: skydiveSpeed(p), Display: p.Display, Voice: voice,
		Instructions: p.Instructions, Folder: p.Folder, SeeComposer: p.SeeComposer}
	switch {
	case p.By != "":
		c.Model, c.Speech = p.By, skydiveSpeech(s)
	case p.Model == "fastest":
		c.Model = skydive.ModelFastest
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	c.Composer, c.Shades = slices.Clone(d.ids), slices.Clone(d.shades)
	return c, d.typing
}

// systemLangs are the languages the user has the system in (uilang.Systems).
var systemLangs = uilang.Systems

// skydiveSpeech is the language the user chose to be heard in, else the ones
// they use: magpie's, if they picked it, and the system's.
func skydiveSpeech(s settings.Settings) (l turn.Speech) {
	if l.Language = s.SkydivePrefs.Language; l.Language != "" {
		return l
	}
	if s.Lang != "" && s.Lang != "system" {
		l.Known = append(l.Known, s.Lang)
	}
	l.Known = append(l.Known, systemLangs()...)
	return l
}

func skydiveSpeed(p settings.SkydivePrefs) skydive.Speed {
	if p.Speed == "" {
		return skydive.Balanced
	}
	return skydive.Speed(p.Speed)
}

// skydiveAsk is what a page asks for.
type skydiveAsk struct {
	Do     string `json:"do"`
	Text   string `json:"text"`
	On     bool   `json:"on"`
	Which  int    `json:"which"`
	Height int    `json:"height"`
	Stay   bool   `json:"stay"` // words half written: the keyboard stays
}

// do does what a page asks for. Words, spoken or typed, start a session when
// none is on.
func (d *skydiveDesk) do(host skydiver, a skydiveAsk) error {
	d.mu.Lock()
	d.asked = time.Now()
	d.mu.Unlock()
	switch a.Do {
	case "hide":
		host.HideSkydive()
		return nil
	case "fit":
		host.FitSkydive(a.Height)
		return nil
	case "page": // Skydive's own in the main window
		host.ShowMain("skydive")
		return nil
	case "pane":
		if a.Which < 0 || a.Which >= len(skydivePanes) {
			return errors.New("no such permission")
		}
		return host.OpenURL(skydivePanes[a.Which])
	case "giveback": // what macOS allowed magpie itself, before the engine was its own app
		return d.back()
	case "status", "ask":
		// the displays and the system's permissions, which the page shows
		// before Skydive is turned on
		c := d.session()
		if v := c.View(); a.Do == "status" && !v.Live() && skydiveLacks(v) {
			c.Close() // a process reads Screen Recording once: ask a new one
		}
		return c.Do(skydive.Order{Do: a.Do, Which: a.Which})
	}
	s := settings.Load()
	if !s.Skydive {
		return errSkydiveOff
	}
	c := d.session()
	o := skydive.Order{Do: a.Do, On: a.On}
	switch a.Do {
	case "ahead": // words are being typed
		d.ahead(s)
		return nil
	case "show":
		host.ShowSkydive()
		return nil
	case "text":
		if o.Text = strings.TrimSpace(a.Text); o.Text == "" {
			return nil
		}
		if len(o.Text) > skydive.MaxText {
			return errors.New("This is too long for one message")
		}
	case "voice", "mute", "stop", "resume", "approve", "reject", "clear", "end":
	default:
		return errors.New("no such thing to do: " + a.Do)
	}
	live := c.View().Live()
	if !live {
		if a.Do != "text" && (a.Do != "voice" || !a.On) {
			return nil // about a session that is over
		}
		conf, typing := d.config(s, a.Do == "voice")
		if err := c.Do(skydive.Order{Do: "start", Config: conf}); err != nil {
			return err
		}
		_ = c.Do(skydive.Order{Do: "composer", IDs: conf.Composer, Shades: conf.Shades, On: typing})
	}
	// a session just started for voice listens as it is
	if a.Do != "voice" || live {
		if err := c.Do(o); err != nil {
			return err
		}
	}
	if a.Do == "text" && gateway.SkydiveRemembers() {
		if err := memory.AddTyped(o.Text, time.Now()); err != nil {
			log.Println("skydive: the words typed aren't kept:", err)
		}
	}
	// The model types into the app in front, not into this window, which a
	// click on one of its buttons gave the keyboard. After a stop the user
	// says what to do instead.
	if !a.Stay && a.Do != "stop" && a.Do != "end" {
		host.YieldSkydive()
	}
	return nil
}

// skydiveLacks says a session can't start for want of a permission.
func skydiveLacks(v skydive.View) bool {
	return len(v.Grants) > int(skydive.Accessibility) &&
		(v.Grants[skydive.ScreenRecording] != skydive.Granted || v.Grants[skydive.Accessibility] != skydive.Granted)
}

// turn turns Skydive on or off, its shortcut and a session with it.
func (d *skydiveDesk) turn(host skydiver, on bool) error {
	if err := settings.SetSkydive(on); err != nil {
		return err
	}
	if on {
		d.bind(host, settings.Load().SkydivePrefs)
	} else {
		d.unbind(host)
		host.HideSkydive()
		d.session().Close()
	}
	d.session().Touch()
	return nil
}

// follow brings the shortcut, the window and the session to Skydive's
// switch where it wasn't turned on its page (turn): the plugin removed, here
// or by `magpie plugin builtin off skydive`, or settings from elsewhere. It
// goes by the switch as it is now, which its page may have turned since.
func (d *skydiveDesk) follow() {
	d.mu.Lock()
	host, c := d.app, d.client
	bound := d.bound != "" || d.taken != ""
	d.mu.Unlock()
	if host == nil {
		return
	}
	s := settings.Load()
	switch {
	case !s.Skydive:
		d.unbind(host)
		host.HideSkydive()
		if c != nil {
			c.Close()
			c.Touch()
		}
	case !bound:
		_ = d.bind(host, s.SkydivePrefs)
		if c != nil {
			c.Touch()
		}
	}
}

// choose saves the user's choices; what can change in a session that is on
// changes in it, the rest is the next one's.
func (d *skydiveDesk) choose(host skydiver, p settings.SkydivePrefs) error {
	p.Instructions, p.Folder = strings.TrimSpace(p.Instructions), strings.TrimSpace(p.Folder)
	if p.Speed == string(skydive.Balanced) {
		p.Speed = ""
	}
	if err := p.Check(); err != nil {
		return err
	}
	if provider.SkydiveModel(p.By) {
		return errors.New("ChatGPT's own model isn't named here")
	}
	if p.Shortcut != "" && p.Shortcut != settings.SkydiveNoShortcut {
		key, err := panelShortcut(p.Shortcut, runtime.GOOS)
		if err != nil {
			return err
		}
		p.Shortcut = key
	}
	s := settings.Load()
	was := s.SkydivePrefs
	p.KnowsAll = p.KnowsAll || p.Display != was.Display
	if p.Shortcut != was.Shortcut && s.Skydive {
		if key := skydiveKey(p.Shortcut); key != "" && key == s.PanelShortcut {
			return errors.New("The quick panel already uses this shortcut")
		}
		if err := d.bind(host, p); err != nil {
			d.bind(host, was)
			return err
		}
	}
	if err := settings.SetSkydivePrefs(p); err != nil {
		if p.Shortcut != was.Shortcut && s.Skydive {
			d.bind(host, was)
		}
		return err
	}
	c := d.session()
	if c.View().Live() {
		if p.Speed != was.Speed {
			_ = c.Do(skydive.Order{Do: "speed", Speed: skydiveSpeed(p)})
		}
		if p.Display != was.Display {
			_ = c.Do(skydive.Order{Do: "display", ID: p.Display})
		}
	} else if was.KnowsAll = p.KnowsAll; p != was {
		d.unasked()
	}
	c.Touch()
	return nil
}

// skydiveThrough has the Skydive window let the pointer through to what is
// under it, or take it again; the Mac app sets it.
var skydiveThrough = func(on bool) {}

// skydiveLoud has the Skydive window show how loud the user is heard, 0 to 1;
// the Mac app sets it.
var skydiveLoud = func(level float64) {}

// skydiveDress has what is behind the Skydive window's page follow the theme
// the user picks; skydive_darwin.go sets it.
var skydiveDress = func() {}

// skydiveKeyHeld says the system itself uses the shortcut; the Mac app sets
// it.
var skydiveKeyHeld = func(string) bool { return false }

// skydiveKey is the shortcut a choice stands for, "" for none. The usual one
// is Control and Space, which a Mac with two input sources switches them by:
// there it is with Shift.
func skydiveKey(choice string) string {
	switch choice {
	case settings.SkydiveNoShortcut:
		return ""
	case "":
		if skydiveKeyHeld("Ctrl+Space") {
			return "Ctrl+Shift+Space"
		}
		return "Ctrl+Space"
	}
	return choice
}

// bind puts p's shortcut in force; one that can't be is kept to be said.
func (d *skydiveDesk) bind(host skydiver, p settings.SkydivePrefs) error {
	key := skydiveKey(p.Shortcut)
	err := host.BindSkydive(key)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.bound, d.taken = key, ""
	if err != nil {
		d.bound, d.taken = "", key
	}
	return err
}

func (d *skydiveDesk) unbind(host skydiver) {
	_ = host.BindSkydive("")
	d.mu.Lock()
	defer d.mu.Unlock()
	d.bound, d.taken = "", ""
}

// skydiveJSON is what both pages draw.
type skydiveJSON struct {
	Available bool                   `json:"available"`
	On        bool                   `json:"on"`
	Shown     bool                   `json:"shown"`
	Shortcut  string                 `json:"shortcut"`
	Taken     string                 `json:"shortcutTaken,omitempty"`
	Prefs     *settings.SkydivePrefs `json:"prefs,omitempty"`
	View      *skydive.View          `json:"view,omitempty"`
	// ByName is what the model of Prefs.By is called.
	ByName string `json:"byName,omitempty"`
	// ReadsPictures: masking covers the text in a picture of the screen
	// given to that model, as in every image a request carries. ChatGPT's
	// own model is sent a video, which nothing masks.
	ReadsPictures bool `json:"readsPictures,omitempty"`
	// Accounts are the ChatGPT accounts a session can be opened on.
	Accounts []skydiveAccount `json:"accounts,omitempty"`
	// Kept: there is something remembered of earlier sessions. WordsOff:
	// the gateway keeps no request's words (gateway.HidesRequestText),
	// these among them.
	Kept     bool `json:"kept,omitempty"`
	WordsOff bool `json:"wordsOff,omitempty"`
	// Look is how the user has magpie look, which the window follows while
	// it is up.
	Look *skydiveLook `json:"look,omitempty"`
	// Own: macOS allows the engine by a name of its own, "magpie Skydive".
	// Old: magpie itself still has the permissions from before that.
	Own bool `json:"own,omitempty"`
	Old bool `json:"old,omitempty"`
}

// skydiveLook is what the Skydive window takes of Settings › Appearance. Key
// changes with the stylesheet that draws the accent and the contrast
// (lookKey), which the window then reads again.
type skydiveLook struct {
	Theme        string      `json:"theme"`
	Key          string      `json:"key"`
	Still        bool        `json:"still"`
	Lang         string      `json:"lang"`
	UIFont       *fonts.Face `json:"uiFont,omitempty"`
	FallbackFont string      `json:"fallbackFont,omitempty"`
}

func lookOf(s settings.Settings) *skydiveLook {
	return &skydiveLook{Theme: s.Theme, Key: lookKey(s), Still: s.ReduceMotion, Lang: s.Lang, UIFont: s.UIFont, FallbackFont: s.FallbackFont}
}

// looked tells the window, if it is made, that Settings changed from cur to
// in: its read waits for something of the session.
func (d *skydiveDesk) looked(in, cur settings.Settings) {
	if in.Skydive != cur.Skydive {
		d.follow()
	}
	if reflect.DeepEqual(lookOf(in), lookOf(cur)) {
		return
	}
	if in.Theme != cur.Theme {
		skydiveDress()
	}
	d.mu.Lock()
	c := d.client
	d.mu.Unlock()
	if c != nil {
		c.Touch()
	}
}

// skydiveAccount is one of them. ID is what SkydivePrefs.Account keeps;
// Name is what the user calls it, User where they gave it no name.
type skydiveAccount struct {
	ID   string `json:"id"`
	User string `json:"user"`
	Name string `json:"name"`
	Plan string `json:"plan,omitempty"`
}

// skydiveAccounts are the ChatGPT accounts signed in, those Codex passes
// over too: one chosen by name is asked whether Codex uses it or not. One
// that has to be signed in again is left out.
func skydiveAccounts() (out []skydiveAccount) {
	for _, l := range provider.Logins("codex") {
		if l.Lapsed == "" {
			out = append(out, skydiveAccount{ID: provider.LoginID("codex", l.User), User: l.User, Name: provider.AccountShownOf("codex", l.User), Plan: l.Plan})
		}
	}
	return out
}

// skydiveModels are the user's models that can work the screen: those that
// see images, the newest first.
func skydiveModels() []modelRef {
	out := []modelRef{}
	for _, e := range provider.NewestFirst(provider.Served()) {
		if m, ok := sightRef(e); ok {
			out = append(out, m)
		}
	}
	return out
}

// named is what the model id is called: its own name, else its id with no
// provider. A state is drawn with each step of a session, so one found is
// kept.
func (d *skydiveDesk) named(id string) string {
	if id == "" {
		return ""
	}
	d.mu.Lock()
	by := d.by
	d.mu.Unlock()
	if by[0] == id {
		return by[1]
	}
	e, ok := provider.ServedEntryOf(id)
	if !ok && strings.HasPrefix(id, provider.GroupPrefix) {
		e, ok = provider.EntryOf(id)
	}
	if !ok || e.Name == "" {
		return id[strings.Index(id, "/")+1:]
	}
	d.mu.Lock()
	d.by = [2]string{id, e.Name}
	d.mu.Unlock()
	return e.Name
}

func (d *skydiveDesk) state(v skydive.View) skydiveJSON {
	s, accounts := settings.Load(), skydiveAccounts()
	name := d.named(s.SkydivePrefs.By)
	reads := name != "" && !s.RedactImagesOff && readerNow() != ""
	own, old := d.own(), d.old()
	d.mu.Lock()
	defer d.mu.Unlock()
	return skydiveJSON{Available: true, On: s.Skydive, Shown: d.shown, Shortcut: d.bound, Taken: d.taken, Prefs: &s.SkydivePrefs, ByName: name, ReadsPictures: reads, View: &v, Accounts: accounts, Kept: memory.Kept(), WordsOff: gateway.HidesRequestText(), Look: lookOf(s), Own: own, Old: old}
}

// here is the app behind the page's windows, or nil where Skydive doesn't
// work: a build with no engine, another system, a browser's tab.
func (d *skydiveDesk) here(w Windows) skydiver {
	host, ok := w.(skydiver)
	if !d.available || !ok || isWeb(w) {
		return nil
	}
	return host
}

// from is the host whose own window sent r, nil for anybody else.
func (d *skydiveDesk) from(w Windows, r *http.Request) skydiver {
	host := d.here(w)
	at := windowOrigin(r)
	if host == nil || at == nil {
		return nil
	}
	if o := r.Header.Get("Origin"); o != "" && !strings.EqualFold(o, at.String()) {
		return nil
	}
	if r.Header.Get(skydiveHeader) == "" {
		return nil
	}
	return host
}

func (d *skydiveDesk) routes(mux *http.ServeMux, w Windows) {
	mux.HandleFunc("GET /api/skydive", func(rw http.ResponseWriter, r *http.Request) {
		if d.from(w, r) == nil {
			writeJSON(rw, skydiveJSON{}) // the page says where it works
			return
		}
		c := d.session()
		v := c.View()
		if seen, err := strconv.ParseInt(r.URL.Query().Get("seen"), 10, 64); err == nil {
			ctx, over := context.WithTimeout(r.Context(), skydivePoll)
			v = c.Wait(ctx, seen)
			over()
		}
		writeJSON(rw, d.state(v))
	})
	// asked once as a page opens, not with each state: the list is built of
	// every provider's
	mux.HandleFunc("GET /api/skydive/models", func(rw http.ResponseWriter, r *http.Request) {
		if d.from(w, r) == nil {
			fail(rw, errSkydiveHere)
			return
		}
		writeJSON(rw, map[string]any{"models": skydiveModels()})
	})
	// asked as the user goes back through them
	mux.HandleFunc("GET /api/skydive/typed", func(rw http.ResponseWriter, r *http.Request) {
		if d.from(w, r) == nil {
			fail(rw, errSkydiveHere)
			return
		}
		l := []string{}
		if gateway.SkydiveRemembers() {
			l = append(l, memory.Typed(time.Now())...)
		}
		writeJSON(rw, map[string]any{"typed": l})
	})
	ask := func(do func(host skydiver, body []byte) error) http.HandlerFunc {
		return func(rw http.ResponseWriter, r *http.Request) {
			host := d.from(w, r)
			if host == nil {
				fail(rw, errSkydiveHere)
				return
			}
			body, err := io.ReadAll(http.MaxBytesReader(rw, r.Body, 1<<20))
			if err == nil {
				err = do(host, body)
			}
			if err != nil {
				fail(rw, err)
				return
			}
			writeJSON(rw, d.state(d.session().View()))
		}
	}
	mux.HandleFunc("POST /api/skydive/on", ask(func(host skydiver, body []byte) error {
		var in struct{ On bool }
		if err := json.Unmarshal(body, &in); err != nil {
			return err
		}
		return d.turn(host, in.On)
	}))
	// the choices sent, the others as they are; "chooseFolder" asks for the
	// folder in the system's picker
	mux.HandleFunc("POST /api/skydive/prefs", ask(func(host skydiver, body []byte) error {
		p := settings.Load().SkydivePrefs
		var in struct{ ChooseFolder bool }
		if err := errors.Join(json.Unmarshal(body, &p), json.Unmarshal(body, &in)); err != nil {
			return err
		}
		if in.ChooseFolder {
			dir, err := w.ChooseFolder("Choose where Skydive saves files")
			if err != nil || dir == "" {
				return err
			}
			p.Folder = dir
		}
		return d.choose(host, p)
	}))
	mux.HandleFunc("POST /api/skydive/forget", ask(func(skydiver, []byte) error {
		defer d.unasked()
		return memory.Forget()
	}))
	d.reportRoute(mux, w)
	mux.HandleFunc("POST /api/skydive/do", ask(func(host skydiver, body []byte) error {
		var in skydiveAsk
		if err := json.Unmarshal(body, &in); err != nil {
			return err
		}
		return d.do(host, in)
	}))
}
