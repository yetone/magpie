package gateway

// A Skydive session that another model than ChatGPT's own works. Its
// client makes the same offer and speaks the same events; the gateway is
// the session's far end itself (bridge.Host), and has the model the offer
// names work the screen in turns (package driver).
//
// Each step is a Messages request of the client's own, sent through the
// gateway as it would send one: from where the offer arrived, with its
// headers. So whatever holds that client's requests holds every step —
// its key's models, limits and end, its masking, its routing — and each
// has its own row in Usage.
//
// It hears the user too, through a transcriber (skydive_voice.go).
//
// The model is shown still pictures, which the client takes when asked: a
// client says that it does in its offer (turn.StillsKey). One that sends a
// video alone is turned away, as nothing here reads one.

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	skybridge "github.com/yetone/magpie/internal/skydive/bridge"
	"github.com/yetone/magpie/internal/skydive/driver"
	"github.com/yetone/magpie/internal/skydive/memory"
	"github.com/yetone/magpie/internal/skydive/record"
	"github.com/yetone/magpie/internal/skydive/turn"
)

const (
	// skydivePath is an offer's, after /v1 or not and an agent's own path.
	skydivePath = "/realtime/sd"
	// skydiveChannel is the data channel a session speaks on.
	skydiveChannel = "skydive_v1"
	// skydiveStepMost is the most a step may answer, its thinking in it.
	skydiveStepMost = 8000
)

// offersSkydive: r is a Skydive session's offer.
func offersSkydive(r *http.Request) bool {
	return r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, skydivePath)
}

// skydiveSession is one a model of the gateway's works.
type skydiveSession struct {
	s     *skydiveRelays
	r     *http.Request // the offer; its context ends with the session
	stop  context.CancelFunc
	from  *socketOrigin
	ctx   context.Context // a step's, as the offer arrived with
	id    string
	model string // as the offer names it
	notes *skydiveNotes
	// speech is what is known of the languages the user speaks
	speech skydiveSpeech
	// ready is closed once what is below is there
	ready  chan struct{}
	bridge *skybridge.Bridge
	driver *driver.Driver
	// counted is until when the session's time was counted
	counted time.Time
	// steps are the driver's so far, and how long their parts took
	steps            int
	look, think, act time.Duration
}

// skydiveByModel answers an offer, body, that names a model other than
// ChatGPT's own.
func (s *Server) skydiveByModel(w http.ResponseWriter, r *http.Request, call *Call, named string, body []byte, turnAway func(int, string)) {
	call.Model = named
	p, model, grid, code, msg := s.skydiveWorker(w, r, named)
	if code != 0 {
		turnAway(code, msg)
		return
	}
	call.Provider = p.ID
	// whom what the user asks is told: a group's own are told of each
	// other's, as in one conversation
	vendor := p.ID
	if g, _, ok := provider.FindGroup(named); ok {
		vendor = g.ID
	}
	stills := false
	gjson.GetBytes(body, "session.computer."+turn.StillsKey+".types").ForEach(func(_, v gjson.Result) bool {
		stills = stills || v.Str == turn.StillType
		return !stills
	})
	if !stills {
		turnAway(http.StatusBadRequest, fmt.Sprintf("%s is shown still pictures of the screen, and this Skydive client sends only a video: use magpie's own client, or ChatGPT's sd-fast", named))
		return
	}
	from, _ := r.Context().Value(socketOriginKey{}).(*socketOrigin)
	if from == nil {
		turnAway(http.StatusInternalServerError, "magpie couldn't open the session: it doesn't know where the offer came in")
		return
	}
	at, reached := skydiveDoors(r)
	switch {
	case !reached:
		turnAway(http.StatusForbidden, "a Skydive session needs a client that reaches magpie directly: this one came through a tunnel or a proxy, which carries no WebRTC")
		return
	case skydiveMapped(r, at):
		turnAway(http.StatusForbidden, "a Skydive session needs a client that reaches magpie directly: this one came by an address that isn't this computer's own, as through a container's published port")
		return
	}

	t := &skydiveSession{s: &s.skydives, from: from, id: skydiveID(), model: named, speech: skydiveSpoken(body), ready: make(chan struct{}), counted: time.Now()}
	// it goes on after the offer is answered
	ctx, stop := context.WithCancel(context.WithoutCancel(r.Context()))
	steps, stopSteps := context.WithCancel(context.WithoutCancel(from.ctx))
	t.r, t.ctx, t.stop = r.WithContext(ctx), steps, func() { stop(); stopSteps() }
	// where requests are masked each step's own record has its words,
	// masked; none are kept here
	t.notes = &skydiveNotes{start: time.Now(), by: named, keep: !HidesRequestText() && !redactionWantedFor(r.Context())}

	bridge, sdp, err := skybridge.Host(gjson.GetBytes(body, "transport.sdp").String(), skybridge.Options{
		At: at.At, From: at.From, Message: t.message, Opened: t.opened, Live: t.goesOn, Look: skydiveLook, Ended: t.ended,
		Sound: t.voice(),
	})
	if err != nil {
		t.stop()
		st := http.StatusBadGateway
		if errors.Is(err, skybridge.ErrShape) {
			st = http.StatusBadRequest
		}
		turnAway(st, "magpie couldn't open the session: "+err.Error())
		return
	}
	t.bridge = bridge
	var past *memory.Tasks
	if SkydiveRemembers() {
		past = t.s.book.Tasks(vendor, skydiveWhose(r))
	}
	t.driver = driver.New(ctx, driver.Options{
		Context:  gjson.GetBytes(body, "session.context").String(),
		Platform: skydivePlatform(gjson.GetBytes(body, "session.computer.platform").Str),
		Grid:     grid, Model: t.ask, Tell: t.tell, Note: t.step, Memory: past, Keeps: SkydiveRemembers,
	})
	err = t.s.add(t, skydiveWhose(r))
	close(t.ready)
	if err != nil {
		t.Close()
		turnAway(skydiveRefusal(err), err.Error())
		return
	}

	if t.notes.keep {
		call.RequestBody, call.RequestTruncated = captureRequestBody([]byte(gjson.GetBytes(body, "session").Raw))
	}
	side := s.beginSide(r, call.Time, named, p.ID, nil)
	side.end(p, model, http.StatusCreated, nil, Usage{})
	call.Route, call.told = side.id(), t.notes
	call.Status, call.Millis = http.StatusCreated, time.Since(call.Time).Milliseconds()
	s.record(*call)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]any{
		"session":   map[string]any{"id": t.id, "model": named},
		"transport": map[string]any{"type": "webrtc", "sdp": sdp},
	})
}

// skydiveWorker is the model asked is, what grid it places points on, and
// why it can't work a screen for r, code 0 when it can. Each step is held
// to the same and more; this says it before the user begins.
func (s *Server) skydiveWorker(w http.ResponseWriter, r *http.Request, asked string) (p provider.Provider, model string, grid, code int, msg string) {
	no := func(st int, why string) (provider.Provider, string, int, int, string) {
		return provider.Provider{}, "", 0, st, why
	}
	id := asked
	if gid, ok := keyGroupFor(r, id); ok {
		id = gid
	}
	if sid, ok := provider.AutoStandInFor(agentOf(r), id); ok {
		id = sid
	}
	p, model, ok := resolveServed(id)
	if !ok && provider.RelistForMissing(r.Context(), id) {
		p, model, ok = resolveServed(id)
	}
	for _, off := range []func(string) (string, bool){idOff, untickedOff} {
		if why, is := off(id); is {
			return no(http.StatusForbidden, toldOff(r, asked, why))
		}
	}
	if !ok {
		if off, isOff := provider.SwitchedOff(id); isOff && nameTold(r, id) {
			return no(http.StatusNotFound, switchedOff(r, off, asked))
		}
		if why, is := noChatGroupRefused(id); is && nameTold(r, id) {
			return no(http.StatusBadRequest, why)
		}
		return no(http.StatusNotFound, unknownModel(r, asked, ""))
	}
	if p.OnlyDecides(model) {
		return no(http.StatusBadRequest, decisionModelRefused(asked))
	}
	g, ms, isGroup := provider.FindGroup(id)
	who, held := keyHolds(r)
	if isGroup && !groupGiven(r, who, held, g, ms) || held && !isGroup && !modelAllowed(who, p, model) {
		return no(keyModelRefusal(w, who, asked))
	}
	if isGroup { // less a group in it bound to other gateway keys
		p, model, ms = openLead(r, p, model, ms)
	} else {
		ms = []provider.Member{{Provider: p, Model: model}}
	}
	// a provider kept to other agents (Provider.OnlyAgents) works no step of
	// r's; one its steps would fall back to may
	caller := access.Caller(r.Context())
	ms = slices.DeleteFunc(slices.Clone(ms), func(m provider.Member) bool {
		return caller.Bars(m.Provider.ID) && len(provider.Fallbacks(m.Provider)) == 0
	})
	if len(ms) == 0 {
		return no(http.StatusForbidden, cmp.Or(keptError(caller, id), keyAccountsError(caller, asked)))
	}
	if !slices.ContainsFunc(ms, func(m provider.Member) bool { return !s.skydiveBlind(m.Provider, m.Model) }) {
		return no(http.StatusBadRequest, fmt.Sprintf("%s takes no images, so it can't see the screen: pick a model that does", asked))
	}
	for _, m := range ms {
		// one grid for the group: a model that places points in pixels
		// takes one it is told of, the others know their own alone
		grid = max(grid, driver.GridOf(m.Model))
	}
	return p, model, grid, 0, ""
}

// skydiveBlind says p's model is known to take no images.
func (s *Server) skydiveBlind(p provider.Provider, model string) bool {
	if sees, ok := provider.ImageOverride(p.ID, model); ok {
		return !sees
	}
	var in *bool
	for _, m := range p.Available() {
		if m.ID == model {
			in = m.ImageInput
		}
	}
	return s.blindTo(p.ID, model, in)
}

func skydiveID() string {
	b := make([]byte, 12)
	rand.Read(b)
	return "sd_" + hex.EncodeToString(b)
}

// skydivePlatform is what a computer's system is called, "" for one the
// protocol doesn't name.
func skydivePlatform(p string) string {
	return map[string]string{"macos": "macOS", "windows": "Windows", "linux": "Linux"}[strings.ToLower(p)]
}

// opened has the client begin.
func (t *skydiveSession) opened(channel string) {
	<-t.ready
	if channel != skydiveChannel {
		return
	}
	b, _ := json.Marshal(map[string]any{"type": "session.created", "session": map[string]any{"id": t.id, "model": t.model}})
	_ = t.tell(b)
}

// tell gives the client an event.
func (t *skydiveSession) tell(msg []byte) error {
	t.notes.down(msg)
	return t.bridge.Say(skydiveChannel, msg)
}

// message takes one of the client's.
func (t *skydiveSession) message(m skybridge.Message) (on, back []byte) {
	<-t.ready
	if m.Channel != skydiveChannel {
		return nil, nil
	}
	t.notes.up(m.Data)
	if gjson.GetBytes(m.Data, "type").Str == "session.close" {
		_ = t.bridge.Say(skydiveChannel, []byte(`{"type":"session.closed","reason":"client_closed"}`))
		t.bridge.End("the client closed it")
		return nil, nil
	}
	t.driver.Hear(m.Data)
	return nil, nil
}

// goesOn is skydiveTry's, of a session whose every step is a request.
func (t *skydiveSession) goesOn() (last []byte, on bool) {
	<-t.ready
	if t.bridge.Came() {
		t.counted = skydiveCount(t.r, t.counted, false)
	}
	if redactionWantedFor(access.WithIdentity(t.r.Context(), skydiveNow(t.r))) {
		t.notes.forget() // as one that begins now has none
	}
	code, why := skydiveMay(t.r, true)
	if why == "" {
		return nil, true
	}
	t.notes.say("magpie ended it: " + why)
	return skydiveError(code, why), false
}

// skydiveSaid is a refusal in words that may name an account or a key, or
// give back what was asked: the record has only its code.
type skydiveSaid struct {
	code string
	said string
}

func (e skydiveSaid) Error() string { return e.said }

// step notes how one of the driver's went. The driver says so one at a
// time.
func (t *skydiveSession) step(st driver.Step) {
	t.steps++
	t.look, t.think, t.act = t.look+st.Look, t.think+st.Think, t.act+st.Act
	line := fmt.Sprintf("step %d: %.1fs to see the screen, %.1fs to think, %.1fs to act", st.N, st.Look.Seconds(), st.Think.Seconds(), st.Act.Seconds())
	if st.Err != nil {
		line += ": " + skydiveCut(st.Err.Error())
	}
	t.notes.say(line)
	SkydiveRecord.Add("gateway: step %d, %d ms to see the screen, %d ms to think, %d ms to act%s", st.N,
		st.Look.Milliseconds(), st.Think.Milliseconds(), st.Act.Milliseconds(), skydiveWhy(st.Err, t.model))
}

// skydiveWhy is how a step failed as the record has it: a vendor's words by
// their code alone, and the model without its name.
func skydiveWhy(err error, model string) string {
	var said skydiveSaid
	switch {
	case err == nil:
		return ""
	case errors.As(err, &said):
		return ": " + said.code
	}
	return record.Because("", strings.ReplaceAll(err.Error(), model, "the model"))
}

// Close ends the session, and returns once nothing of it is left.
func (t *skydiveSession) Close() {
	t.stop()
	t.bridge.Close()
}

// ended is told once the session is over.
func (t *skydiveSession) ended(st skybridge.Stats) {
	<-t.ready
	defer t.s.gone(t) // last: who ends every session waits for the rest of this
	t.stop()
	t.driver.Close()
	if st.Client {
		skydiveCount(t.r, t.counted, true)
		t.s.heard(skydiveClient(t.r), true)
	}
	t.notes.say("ended: " + st.Why)
	line := fmt.Sprintf("a session worked by %s ended after %s: %s", t.model, st.For.Round(time.Second), st.Why)
	switch {
	case !st.Client:
		line += "; its client sent nothing to the gateway; if it is on another computer, a firewall may hold its UDP"
	case t.steps > 0:
		n := float64(t.steps)
		line += fmt.Sprintf("; %s; %d steps, each %.1fs to see the screen, %.1fs to think and %.1fs to act", t.notes.done(),
			t.steps, t.look.Seconds()/n, t.think.Seconds()/n, t.act.Seconds()/n)
	default:
		line += "; " + t.notes.done()
	}
	log.Printf("skydive: %s", line)
	skydiveRecorded("another model", false, st, t.notes.done())
}

// ask asks the model for a step.
func (t *skydiveSession) ask(ctx context.Context, a driver.Ask) (driver.Reply, error) {
	// a key that is no more isn't one to the gateway: on this computer the
	// step would be served as a request without one
	if code, why := skydiveMay(t.r, true); why != "" {
		return driver.Reply{}, skydiveSaid{code, why}
	}
	q := &Request{Model: t.model, System: a.System, MaxTokens: skydiveStepMost, Effort: "low", Messages: []Message{{Role: "user", Parts: []Part{
		{Kind: Text, Text: a.Before},
		{Kind: Image, MediaType: turn.StillType, Data: base64.StdEncoding.EncodeToString(a.Picture)},
		{Kind: Text, Text: a.After},
	}}}}
	for _, u := range a.Tools {
		q.Tools = append(q.Tools, Tool{Name: u.Name, Description: u.Description, Schema: u.Schema})
	}
	// ctx is the driver's: the step's own ends with it
	in, stop := context.WithCancel(t.ctx)
	defer stop()
	defer context.AfterFunc(ctx, stop)()
	w := httptest.NewRecorder()
	t.from.via.ServeHTTP(w, t.request(in, "/v1/messages", "application/json", buildAnthropic(q, t.model)))
	if err := context.Cause(ctx); err != nil {
		return driver.Reply{}, err
	}
	var out struct {
		Content []struct {
			Type  string          `json:"type"`
			Text  string          `json:"text"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		} `json:"content"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
		StopReason string `json:"stop_reason"`
	}
	err := json.Unmarshal(w.Body.Bytes(), &out)
	switch {
	case out.Error != nil && out.Error.Message != "":
		return driver.Reply{}, skydiveSaid{fmt.Sprint("HTTP ", w.Code), out.Error.Message}
	case w.Code >= 300 || out.Error != nil:
		return driver.Reply{}, fmt.Errorf("%s answered with an error: %d %s", t.model, w.Code, http.StatusText(w.Code))
	case err != nil:
		return driver.Reply{}, fmt.Errorf("%s answered with what magpie can't read: %w", t.model, err)
	}
	var got driver.Reply
	for _, c := range out.Content {
		switch c.Type {
		case "text":
			got.Text += c.Text
		case "tool_use":
			got.Calls = append(got.Calls, driver.Call{Name: c.Name, Args: c.Input})
		}
	}
	if out.StopReason == "max_tokens" && len(got.Calls) > 0 {
		// the last was cut short: what it says may not be what was meant
		got.Calls = got.Calls[:len(got.Calls)-1]
	}
	return got, nil
}

// request is one the session makes of the gateway, a step's to /v1/messages:
// from where the offer came, with what it said of itself.
func (t *skydiveSession) request(ctx context.Context, path, ctype string, body []byte) *http.Request {
	r := t.from.req.Clone(ctx)
	for k := range r.Header {
		switch ck := http.CanonicalHeaderKey(k); {
		case hopHeader(ck), ck == "Content-Type", ck == "Content-Encoding", ck == "Accept", ck == "Accept-Encoding":
			delete(r.Header, k)
		}
	}
	r.Header.Set("Content-Type", ctype)
	r.Header.Set("Accept", "application/json")
	r.Header.Set("Content-Length", strconv.Itoa(len(body)))
	if sessionOf(r.Header) == "" {
		r.Header.Set(SessionHeader, t.id) // its steps are one conversation
	}
	u := *r.URL
	u.Path, u.RawPath = strings.TrimSuffix(strings.TrimSuffix(u.Path, skydivePath), "/v1")+path, ""
	r.URL, r.RequestURI = &u, ""
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.GetBody = nil
	r.ContentLength, r.TransferEncoding = int64(len(body)), nil
	return r
}
