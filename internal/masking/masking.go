// Package masking is Settings → Privacy & Security's masking as the gateway's masker
// (gwmw.Masker): secrets, personal data and the user's own words go to a
// vendor as placeholders (internal/redact), and come back as they were.
// It reads the settings on each call. plugins/redact serves it.
package masking

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/gwmw"
	"github.com/yetone/magpie/internal/imgmask"
	"github.com/yetone/magpie/internal/pii"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
)

// Masker masks as the settings say, read on each call.
type Masker struct{}

// Wanted says settings st ask for anything to be masked.
func Wanted(st settings.Settings) bool { return WantedIn(&st) }

// WantedIn is Wanted of settings read in place (settings.Ref), st as Live
// has it: each request asks a few times over.
func WantedIn(st *settings.Settings) bool {
	return !st.MaskingOff && (st.Redact || st.RedactPersonal || len(st.RedactWords) > 0)
}

// Live is st as masking reads it: with masking turned off as a whole
// (settings.MaskingOff; hgk0x on X) nothing under it masks, the user's
// own words neither, though settings keep every choice for when it is on
// again. Everything that decides whether and how a request is masked
// reads st through it: Wanted, optionsCtx (the rules, the local model,
// the plugins' rule packs, images, tool arguments) and Fingerprint.
func Live(st settings.Settings) settings.Settings {
	if st.MaskingOff {
		st.Redact, st.RedactPersonal, st.RedactWords = false, false, nil
	}
	return st
}

func options() redact.Options { return optionsCtx(context.Background()) }

// routeKey holds where a request masked on ctx may go (WithRoute).
type routeKey struct{}

// WithRoute is ctx for masking a request that may go only to route (the
// providers its model, the model's fallbacks or a routing group's members
// are served by): a text sent on it before goes as it went there
// (redact.Options.Route).
func WithRoute(ctx context.Context, route string) context.Context {
	return context.WithValue(ctx, routeKey{}, route)
}

// WithNoImages is ctx for a body that says "image/" nowhere, as it is or
// as image\/: the caller has looked, and it isn't looked through again for
// the images it carries (redact.Images looks for the same).
func WithNoImages(ctx context.Context) context.Context {
	return context.WithValue(ctx, noImagesKey{}, true)
}

type noImagesKey struct{}

type forcedKey struct{}

// WithForced is ctx for masking a request a gateway key holds to masking
// (access.RedactOn) whatever the settings say: where they mask nothing it
// is masked for secrets and personal data by the defaults.
func WithForced(ctx context.Context) context.Context {
	return context.WithValue(ctx, forcedKey{}, true)
}

type unreadKey struct{}

// WithUnread is ctx for masking a request whose texts the local model
// didn't read in time are counted, and what counts them: the texts the
// rules masked alone, which a request with the model on is told by
// (plugins#1749). Nothing about how it is masked changes.
func WithUnread(ctx context.Context) (context.Context, func() int) {
	n := new(atomic.Int64)
	return context.WithValue(ctx, unreadKey{}, n), func() int { return int(n.Load()) }
}

// optionsCtx is options with the model's wait ending with ctx, for the
// route ctx has (WithRoute).
// modelThere is whether the model masking asks is on disk, looked at once a
// request: its options are made more than once, and the masked session's key
// is made of the same (Fingerprint), each time a stat of every file of it.
var modelThere filememo.Once[bool]

func installed(m pii.Model) bool {
	return modelThere.Get(m.ID()+" "+pii.Root(), m.Installed)
}

func optionsCtx(ctx context.Context) redact.Options {
	st := settings.Shared()
	forced, _ := ctx.Value(forcedKey{}).(bool)
	if forced {
		// a key or an agent held to masking masks as the choices under
		// the switch say, with masking turned off as a whole too
		st.MaskingOff = false
	}
	st = Live(st)
	if forced && !Wanted(st) {
		st.Redact, st.RedactPersonal = true, true
	}
	return optionsOf(ctx, st)
}

// optionsOf is the masking st asks for, with the model's wait ending with
// ctx, for the route ctx has.
func optionsOf(ctx context.Context, st settings.Settings) redact.Options {
	o := redact.Options{Secrets: st.Redact, Personal: st.RedactPersonal, Kinds: st.RedactKinds, Words: st.RedactWords, WordsAnyCase: st.RedactWordsAnyCase, WordsWhole: st.RedactWordsWhole, Rules: st.RedactRules,
		Actions: st.RedactActions, Allow: st.RedactAllow, Shape: st.RedactShape}
	o.Route, _ = ctx.Value(routeKey{}).(string)
	o.Unread = new(atomic.Bool)
	ctx = pii.TellUnread(ctx, o.Unread)
	var gens []string
	if (st.Redact || st.RedactPersonal) && ModelWanted(st) {
		// until the model is on disk the rules mask alone, and nothing is
		// held back for a download (it is started here); a plugin's model
		// whose plugin is off or whose files are gone is the same, with
		// nothing to download (Settings → Privacy & Security says so).
		// With RedactModelStrict a request is held back in each of these
		// instead: until the model is there, and until it has read it all
		m := picked(st)
		if installed(m) {
			least := pii.Threshold(st.RedactModelScore, m)
			o.MinScore = least
			if st.RedactModelStrict {
				o.Model = wholeModel(ctx, m, "the local model", holdsBack, func() float64 { return least })
			} else {
				o.Model = model(ctx, m, least, st.RedactModel)
			}
			gens = append(gens, m.Generation())
			o.NamesByModel = m.ID() == pii.AstrLinkGuard
		} else {
			if m.ManagesWeights() {
				fetch(m, st.RedactModel)
			}
			if st.RedactModelStrict {
				o.Model = absentModel
			}
		}
	}
	// every pack names its kinds, even while personal data or the pack is
	// off: a known value of one isn't taken for a secret's and masked
	for _, p := range pii.RulePacks() {
		kinds := pluginKinds(p)
		for _, c := range p.Categories {
			pk := kinds[c.Label]
			o.PluginKinds = append(o.PluginKinds, pk)
			if !p.Off && o.CatOn == nil {
				o.CatOn = map[string]bool{}
			}
			if !p.Off {
				o.CatOn[c.ID] = c.On
			}
		}
		if !st.RedactPersonal || !p.Covers(st.RedactKinds) {
			continue
		}
		o.ExtraModels = append(o.ExtraModels, redact.PluginModel{Model: ruleModel(ctx, p.Model()), Kinds: kinds})
		gens = append(gens, p.Generation())
	}
	slices.Sort(gens)
	o.ModelGeneration = strings.Join(gens, "+")
	return o
}

func pluginKinds(p *pii.RulePack) map[string]redact.PluginKind {
	kinds := make(map[string]redact.PluginKind, len(p.Categories))
	for _, c := range p.Categories {
		kinds[c.Label] = redact.PluginKind{Kind: c.Label, Cat: c.ID, Off: p.Off}
	}
	return kinds
}

func addRulePackModels(ctx context.Context, o *redact.Options, st settings.Settings) {
	for _, p := range pii.RulePacks() {
		if !p.Covers(st.RedactKinds) {
			continue
		}
		o.ExtraModels = append(o.ExtraModels, redact.PluginModel{Model: ruleModel(ctx, p.Model()), Kinds: pluginKinds(p)})
	}
}

// ModelWanted says st has masking ask the local model: the user turned it
// on, or left it as it is, on by default. One who had a model downloaded,
// or picked, with it off before it was on by default had turned it off.
func ModelWanted(st settings.Settings) bool {
	switch {
	case st.RedactModel:
		return true
	case st.RedactModelOff:
		return false
	case st.RedactModelAuto:
		return true
	}
	return st.RedactModelName == "" && !onDisk()
}

// onDisk says a local model is downloaded; a var for tests.
var onDisk = pii.ManagedModelInstalled

// fetched is when fetch last started each model's download, by id, so a
// failed one is tried again an hour later rather than on every request.
var fetched = struct {
	sync.Mutex
	at map[string]time.Time
}{at: map[string]time.Time{}}

// fetch downloads m, the model masking would ask but isn't on disk, and
// warms it once it is; the model on by default (on is false: the user
// didn't turn it on) is saved as the default's (UseDefaultRedactModel),
// unless the user picked or turned it off in between. Never in a test,
// which stays off the network (a test swaps it). A var for tests.
var fetch = func(m pii.Model, on bool) {
	if !m.Supported() || testing.Testing() {
		return
	}
	fetched.Lock()
	t, ok := fetched.at[m.ID()]
	if ok && time.Since(t) < time.Hour {
		fetched.Unlock()
		return
	}
	fetched.at[m.ID()] = time.Now()
	fetched.Unlock()
	m.Download(func() {
		if on {
			m.Warm()
		} else if ok, err := settings.UseDefaultRedactModel(m.ID()); ok && err == nil {
			m.Warm()
		}
	})
}

// picked is the local model st has masking use; a var for tests. One
// that is Privacy Filter only because no model was picked (pii.Choose)
// starts AstrLink Guard's download, the default, and is moved onto it
// once that is done.
var picked = func(st settings.Settings) pii.Model {
	id := pii.Choose(st.RedactModelName, true)
	if st.RedactModelName == "" && id == pii.PrivacyFilter {
		toGuard()
	}
	return pii.Of(id)
}

// guardTried is when toGuard last started a download, so a failed one is
// tried again an hour later rather than on every request.
var guardTried atomic.Int64

// toGuard downloads AstrLink Guard, then saves it as the pick, unless the
// user picked a model in between, and lets Privacy Filter go.
func toGuard() {
	now := time.Now().Unix()
	if t := guardTried.Load(); t != 0 && now-t < 3600 || !guardTried.CompareAndSwap(t, now) {
		return
	}
	g := pii.Of(pii.AstrLinkGuard)
	g.Download(func() {
		if settings.Ref().RedactModelName == "" && settings.UseRedactModel(pii.AstrLinkGuard) == nil {
			pii.Of(pii.PrivacyFilter).Stop()
			g.Warm()
		}
	})
}

// defaultWait is how long a request waits for the local model on by
// default (not turned on by the user): its turn, its loading, its reading.
// Past it the rules mask alone. AstrLink Guard reads on the CPU, a long
// history it hasn't seen takes minutes there, and a few requests at a
// time are read, on 4 cores at most between them (pii's guardTurn):
// unbounded, every request queued behind the first (shensmart on
// Discord, 10-28: Codex's requests sat masking once the default's
// download finished). What the model read meanwhile is kept, so the next
// request finds it. A var for tests.
var defaultWait = 2 * time.Second

// strictWait is how long a request waits for the local model the user
// turned on. Past it, what the model has read of the request is masked
// with its finds and the rest by the rules alone, and the request goes:
// nothing is sent as written that the rules would mask. Unbounded, a
// burst of requests with text the model hadn't read (new tool results, a
// resumed conversation, subagents at once) queued behind each other a
// 12 KB chunk at a time, AstrLink Guard reading about 6 KB a second on 8
// cores of a Linux CPU, and each request that stopped waiting was held
// back whole: xRayySummers on X saw waits of 1.2s to 290s in one minute
// and "masking failed, so nothing was sent" for each request it ended.
// What the model reads meanwhile is kept, so the next turn, which sends
// the same history, finds it. A var for tests.
var strictWait = 15 * time.Second

// behind is when a request last ran out its strictWait with text of its
// own the model hadn't read (0: none since one was read in full). The
// model is behind then, on a CPU too slow for what the agents send, and
// every request waited all of strictWait for it: on Windows, with
// AstrLink Guard turned on, each request sat 15s, one after another
// (vsoullai on X, #4856). For behindAge after, or until a request is read
// in full, a request waits defaultWait, as the model on by default does:
// what it read is masked with its finds and the rest by the rules, so
// nothing the rules mask goes as written, and what it reads meanwhile is
// kept for the next turn.
var behind atomic.Int64

const behindAge = time.Minute

// waitFor is how long a request waits for the model: strictWait when the
// user turned it on, unless it is behind.
func waitFor(strict bool) time.Duration {
	if !strict {
		return defaultWait
	}
	if t := behind.Load(); t != 0 && time.Since(time.Unix(0, t)) < behindAge {
		return min(defaultWait, strictWait)
	}
	return strictWait
}

// model is the local model m (internal/pii) as redact's Model, keeping
// what it is at least min sure of, waited for until ctx ends or the wait
// runs out (with settings.RedactModelStrict, wholeModel is asked instead):
// defaultWait for the model on by default, strictWait for one
// the user turned on (strict) unless it is behind (waitFor), from the
// call. A wait that runs out, or a ctx that ends, keeps what the model
// had read of the texts by then (a pii.Partial), and the rules mask the
// rest alone. A model that fails
// (didn't load, isn't on disk, held back after a failure) panics where
// the user turned it on, and the request is held back (gwmw.Safely)
// rather than sent with only the rules' masking: the user asked for the
// model's, and it is broken, not busy. On by default, it finds nothing
// then: the rules mask alone.
func model(ctx context.Context, m pii.Model, min float64, strict bool) redact.Model {
	return func(texts []string) [][]redact.Found {
		wait := waitFor(strict)
		call := ctx
		if !strict {
			// what is new in it first, a backlog a little a request
			call = pii.Bounded(call)
		}
		call, cancel := context.WithTimeout(call, wait)
		defer cancel()
		got, err := find(call, m, texts)
		if err != nil {
			pii.SayUnread(ctx)
		}
		var p *pii.Partial
		switch {
		case errors.As(err, &p):
			notePartial(p, wait)
			if n, _ := call.Value(unreadKey{}).(*atomic.Int64); n != nil && p.Missing > 0 {
				n.Add(int64(p.Missing))
			}
			if strict && p.Missing > 0 && errors.Is(p.Err, context.DeadlineExceeded) {
				// its own text wasn't read in time (not only a backlog
				// sent before, nor a client that went away)
				behind.Store(time.Now().UnixNano())
			}
			if len(got) != len(texts) {
				got = make([][]redact.Found, len(texts))
			}
		case err != nil && strict:
			panic(err)
		case err != nil:
			return make([][]redact.Found, len(texts))
		default:
			if strict {
				behind.Store(0)
			}
		}
		return modelFound(got, min)
	}
}

// ruleModel is a rule pack's launcher as redact's Model: every call gets
// its own wait, and any failure, timeout or incomplete answer panics so
// the request is held back instead of sent masked by the built-in rules
// alone. Unlike the local model, being behind does not shorten its wait
// or let a partial answer through.
func ruleModel(ctx context.Context, m pii.Model) redact.Model {
	return wholeModel(ctx, m, "the rule pack", "", m.MinScore)
}

// wholeModel is m, called name in what it panics with, asked for all of
// the texts or nothing: see ruleModel. hint ends what it says of a text
// the model had no time for.
func wholeModel(ctx context.Context, m pii.Model, name, hint string, min func() float64) redact.Model {
	return func(texts []string) [][]redact.Found {
		wait := strictWait
		call, cancel := context.WithTimeout(pii.Full(ctx), wait)
		defer cancel()
		got, err := find(call, m, texts)
		if err != nil {
			var p *pii.Partial
			if errors.As(err, &p) {
				panic(fmt.Errorf("%s didn't finish reading %d of %d texts in %s: %w%s", name, p.Missing, p.Of, wait, p.Err, hint))
			}
			panic(err)
		}
		if len(got) != len(texts) {
			panic(fmt.Errorf("%s returned %d results for %d texts", name, len(got), len(texts)))
		}
		return modelFound(got, min())
	}
}

// holdsBack is what a request held back for a text the local model had no
// time for is told (settings.RedactModelStrict): what the model read is
// kept, so the same request again waits for less.
const holdsBack = ". What it has read is kept, so send the request again, or turn off holding it back in Settings › Privacy & Security › Advanced"

// absentModel is the local model where it isn't on this computer (not
// downloaded yet, or its plugin is off) and the user holds back what it
// hasn't read (settings.RedactModelStrict): any text to read holds the
// request back.
func absentModel(texts []string) [][]redact.Found {
	panic(errors.New("the local model isn't ready on this computer, and Settings › Privacy & Security › Advanced holds a request back until it has read it"))
}

func modelFound(got [][]redact.Found, min float64) [][]redact.Found {
	out := make([][]redact.Found, len(got))
	for i, fs := range got {
		for _, f := range fs {
			if redact.AtLeast(f.Score, min) {
				out[i] = append(out[i], f)
			}
		}
	}
	return out
}

// partialLogged is when notePartial last wrote to the log, so a burst of
// requests past their wait writes one line.
var partialLogged atomic.Int64

// notePartial logs, at most once a minute, that a request went with the
// model's finds for only part of it.
func notePartial(p *pii.Partial, wait time.Duration) {
	if p.Missing == 0 {
		return
	}
	now := time.Now().Unix()
	if t := partialLogged.Load(); t != 0 && now-t < 60 || !partialLogged.CompareAndSwap(t, now) {
		return
	}
	log.Printf("masking: the local model read %d of a request's %d texts in %s (%v); the rules masked the rest alone, and the model keeps reading for the next request", p.Of-p.Missing, p.Of, wait, p.Err)
}

// handBack is how long find waits, once ctx ends, for m to answer with
// what it knew by then (internal/pii's backend does at once, from its
// cache) before giving up on it.
const handBack = 100 * time.Millisecond

// find is m.Find, given up when ctx ends even where m doesn't stop for
// it (a read of its cache from disk, a load): m is given handBack to
// answer with what it had read, then it is a pii.Partial with nothing
// read, and m finishes on its own.
func find(ctx context.Context, m pii.Model, texts []string) ([][]redact.Found, error) {
	type res struct {
		got [][]redact.Found
		err error
	}
	ch := make(chan res, 1)
	go func() {
		// a panic in the model is this request's error: on a goroutine
		// of its own it would end magpie (#4553)
		defer func() {
			if r := recover(); r != nil {
				log.Printf("masking: the local model panicked: %v\n%s", r, debug.Stack())
				ch <- res{nil, fmt.Errorf("the local masking model failed reading this request (%v)", r)}
			}
		}()
		got, err := m.Find(ctx, texts)
		ch <- res{got, err}
	}()
	select {
	case r := <-ch:
		return r.got, r.err
	case <-ctx.Done():
	}
	t := time.NewTimer(handBack)
	defer t.Stop()
	select {
	case r := <-ch:
		return r.got, r.err
	case <-t.C:
		return nil, &pii.Partial{Missing: len(texts), Of: len(texts), Err: ctx.Err()}
	}
}

// ModelOn says Settings → Privacy & Security's local model masks requests, as the
// user turned it on: only then is a request held back for a model that
// fails, and waited for it strictWait (model's strict).
func ModelOn() bool { return settings.Ref().RedactModel }

// ModelBusy says what the local model is doing that a request may wait
// on, for the error of one that waited too long: "" when nothing.
func ModelBusy() string {
	st := settings.Shared()
	return busy(picked(st).Now())
}

func busy(st pii.Status) string {
	var what string
	switch {
	case st.Loading:
		what = "it is still loading"
	case st.Running:
		what = "it is masking another request"
	default:
		return ""
	}
	if st.Waiting > 0 {
		what += fmt.Sprintf(", with %d more waiting for it", st.Waiting)
	}
	return what
}

func (Masker) JSON(body []byte) ([]byte, int) {
	o := options()
	if !o.Secrets && !o.Personal && len(o.Words) == 0 {
		return body, 0
	}
	var hits []gwmw.Hit
	body = images(context.Background(), body, o, settings.Shared(), &hits)
	out, n := redact.MaskJSON(body, o)
	for _, h := range hits {
		if h.Action != "warn" && h.Action != gwmw.Unread {
			n++
		}
	}
	return out, n
}

func (Masker) Text(s string) (string, int) { return redact.Mask(s, options()) }

// JSONHits is JSON, with what it masked (gwmw.Teller).
func (m Masker) JSONHits(body []byte) ([]byte, []gwmw.Hit) {
	return m.JSONHitsContext(context.Background(), body)
}

// JSONHitsContext is JSONHits, its wait for the model ending with ctx
// (gwmw.ContextTeller).
func (Masker) JSONHitsContext(ctx context.Context, body []byte) ([]byte, []gwmw.Hit) {
	o := optionsCtx(ctx)
	if !o.Secrets && !o.Personal && len(o.Words) == 0 {
		return body, nil
	}
	var hits []gwmw.Hit
	if ctx.Value(noImagesKey{}) == nil {
		body = images(ctx, body, o, settings.Shared(), &hits)
	}
	o.Seen = told(&hits)
	out, _ := redact.MaskJSON(body, o)
	return out, hits
}

// coveredMost is how much larger a request's images may get by being
// covered: each is written again, a JPEG at quality 92 whatever it came at
// and a WebP as a PNG, several times its size for one packed hard. Past it
// the request is held back: a value was found in them, so they don't go as
// written. A var for tests.
var coveredMost int64 = 256 << 20

// images is body with the text masking finds in each image it carries
// covered (imgmask), and each value found added to hits, Image set: a
// value covered in an image has its placeholder drawn in its box, kept
// for the replies as a text one's is, so where the answer names it the
// value comes back (rigentei on X). An image whose text couldn't be read is told
// as Unread, and goes as written; with st.RedactImagesStrict the request
// is held back instead (a panic, which the gateway's Safely makes an
// error). With st.RedactImagesOff images go as written, unread and
// untold, as before there was this. Once ctx, the request's, ends its
// images aren't read any further, and the request is held back.
func images(ctx context.Context, body []byte, o redact.Options, st settings.Settings, hits *[]gwmw.Hit) []byte {
	if st.RedactImagesOff {
		return body
	}
	imgs := redact.Images(body)
	if len(imgs) == 0 {
		return body
	}
	// each image once, however many times the body has it (a screenshot
	// a conversation sends again on each turn), read side by side
	results := map[string]*imgmask.Result{}
	var wg sync.WaitGroup
	var grown atomic.Int64
	var panicMu sync.Mutex
	var imgPanic any
	imgPanicked := false
	for _, im := range imgs {
		if _, ok := results[im.Data]; ok {
			continue
		}
		r := new(imgmask.Result)
		results[im.Data] = r
		wg.Go(func() {
			completed := false
			defer func() {
				if completed {
					return
				}
				v := recover()
				panicMu.Lock()
				if !imgPanicked {
					imgPanicked, imgPanic = true, v
				}
				panicMu.Unlock()
			}()
			if grown.Load() <= coveredMost {
				*r = imgmask.MaskContext(ctx, im.Type, im.Data, o)
			}
			if more := len(r.Data) - len(im.Data); more > 0 && grown.Add(int64(more)) > coveredMost {
				r.Data = "" // held back below
			}
			completed = true
		})
	}
	wg.Wait()
	if imgPanicked {
		panic(imgPanic)
	}
	if grown.Load() > coveredMost {
		panic(fmt.Errorf("its images came to over %d MB more with what was found in them covered", coveredMost>>20))
	}
	var unread error
	for i, im := range imgs {
		r := results[im.Data]
		if r.Unread != nil {
			if err := ctx.Err(); err != nil && errors.Is(r.Unread, err) {
				panic(fmt.Errorf("the request ended before its images were read: %w", err))
			}
			unread = r.Unread
			*hits = append(*hits, gwmw.Hit{Kind: "IMAGE", Action: gwmw.Unread, Image: true})
			continue
		}
		for _, h := range r.Hits {
			*hits = append(*hits, gwmw.Hit{Kind: h.Kind, By: h.By, Placeholder: h.Placeholder, Action: h.Action, Head: h.Head, Len: h.Len, Image: true})
		}
		imgs[i].Type, imgs[i].Data = r.Type, r.Data
	}
	if unread != nil && st.RedactImagesStrict {
		panic(fmt.Errorf("an image's text couldn't be read (%v), and Settings › Privacy & Security holds a request back for that", unread))
	}
	return redact.WithImages(body, imgs)
}

// TextHits is Text, with what it masked.
func (m Masker) TextHits(s string) (string, []gwmw.Hit) {
	return m.TextHitsContext(context.Background(), s)
}

// TextHitsContext is TextHits, its wait for the model ending with ctx.
func (Masker) TextHitsContext(ctx context.Context, s string) (string, []gwmw.Hit) {
	o := optionsCtx(ctx)
	var hits []gwmw.Hit
	o.Seen = told(&hits)
	out, _ := redact.Mask(s, o)
	return out, hits
}

func (Masker) Value(p string) (string, bool) { return redact.Value(p) }

// told adds each value found to hits, with its hint: the value itself
// stays in redact's memory, or, sent as written, nowhere.
func told(hits *[]gwmw.Hit) func(redact.Hit) {
	return func(h redact.Hit) {
		*hits = append(*hits, gwmw.Hit{Kind: h.Kind, By: h.By, Placeholder: h.Placeholder, Action: h.Action, Head: h.Head, Len: h.Len})
	}
}

// Preview is s as the settings would send it, and what was found in it,
// with nothing remembered: no placeholder is kept for the replies, and
// none of its values is masked again later as one seen before. With
// masking off it is as masking would be turned on (Off says so), so the
// user can try it first.
func Preview(s string) (out string, hits []gwmw.Hit, off bool) {
	o := options()
	if !o.Secrets && !o.Personal && len(o.Words) == 0 {
		o.Secrets, o.Personal, off = true, true, true
	}
	if o.Personal && len(o.ExtraModels) == 0 {
		// masking was off when options() ran, so the rule packs weren't
		// asked for: preview masking turned on shows them too.
		addRulePackModels(context.Background(), &o, settings.Shared())
	}
	o.Seen = told(&hits)
	out = redact.Preview(s, o)
	return out, hits, off
}

func (Masker) Restore(s string, escaped bool) string { return redact.Restore(s, escaped) }

// Frames is Restore for a socket's messages (gwmw.Framer).
func (Masker) Frames() func(msg []byte) []byte { return redact.Frames() }

func (Masker) Writer(w http.ResponseWriter) (http.ResponseWriter, func()) {
	rw := redact.NewWriter(w)
	return rw, rw.Finish
}

var (
	_ gwmw.Teller        = Masker{}
	_ gwmw.ContextTeller = Masker{}
	_ gwmw.Framer        = Masker{}
)
