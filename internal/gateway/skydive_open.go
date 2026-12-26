package gateway

// A Skydive session the gateway is each side's other end of
// (internal/skydive/bridge): ChatGPT is asked with the gateway's own offer
// and the client is given the gateway's own answer. So the gateway notes
// what was typed and what the model did (skydiveNotes), and masks the
// words that go out as it does a chat's. The picture and the sound are
// passed on as they are, never kept and never masked.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/gwmw"
	"github.com/yetone/magpie/internal/lazyre"
	skybridge "github.com/yetone/magpie/internal/skydive/bridge"
	"github.com/yetone/magpie/internal/skydive/memory"
	skyrelay "github.com/yetone/magpie/internal/skydive/relay"
)

const (
	// skydiveDeaf is how long another computer whose packets didn't reach
	// the gateway is held to be out of its reach: its sessions are carried
	// sealed, with OpenAI's own addresses named beside the gateway's.
	skydiveDeaf = 24 * time.Hour
	// skydivePlainMost is the longest name one of a client's results may
	// give without its being masked
	skydivePlainMost = 64
)

// skydiveNoShow is how long a client is waited for before it is taken that
// its packets don't reach the gateway: well before one would try again.
var skydiveNoShow = 6 * time.Second

// skydiveRefused is a session the gateway opens for nobody, and the status
// it is refused with.
type skydiveRefused struct {
	status int
	error
}

// skydiveRefusal is the status err is answered with.
func skydiveRefusal(err error) int {
	if no := (skydiveRefused{}); errors.As(err, &no) {
		return no.status
	}
	return http.StatusBadGateway
}

// skydiveTry is one session on one account: asked for, and then going on.
type skydiveTry struct {
	s     *skydiveRelays
	r     *http.Request // whose context ends with the session
	stop  context.CancelFunc
	side  *sideRoute
	c     candidate
	notes *skydiveNotes
	mask  gwmw.Masker     // nil: nothing is masked, for as long as that is so (skydiveMasks)
	mctx  context.Context // what mask is asked with
	// offer is what ChatGPT is asked with
	offer []byte
	// bridge is the gateway's two ends, nil for a session carried sealed
	bridge *skybridge.Bridge
	away   func() bool // stops the wait for a client that never comes
	// memory is what ChatGPT has kept of the session here, nil when its
	// client keeps that
	memory *memory.Session
	// timed is the time its key is held to, nil for none
	timed *access.SkydiveTime
	// counted is until when the session's time was counted
	counted time.Time
}

// begin readies a session on c's account for r's client, whose offer is
// body. An error is a skydiveRefused: ChatGPT isn't asked.
func (s *skydiveRelays) begin(r *http.Request, side *sideRoute, c candidate, body []byte) (*skydiveTry, error) {
	// it goes on after the offer is answered, and masks what is typed then
	ctx, stop := context.WithCancel(context.WithoutCancel(r.Context()))
	asking := context.AfterFunc(r.Context(), stop)
	defer asking()
	t := &skydiveTry{s: s, r: r.WithContext(ctx), stop: stop, side: side, c: c, offer: body, mctx: ctx,
		notes: &skydiveNotes{start: time.Now(), keep: !HidesRequestText()}}
	if err := t.ready(); err != nil {
		stop()
		return nil, err
	}
	return t, nil
}

func (t *skydiveTry) ready() error {
	if !t.c.unmasked() {
		var err error
		if t.mctx, t.mask, err = maskingFor(t.mctx); err != nil {
			return skydiveRefused{maskStatus(err), err}
		}
	}
	var err error
	if t.timed, err = access.SkydiveLeft(access.Caller(t.r.Context())); err != nil {
		return skydiveRefused{http.StatusServiceUnavailable, err}
	}
	at, reached := skydiveDoors(t.r)
	why := ""
	switch {
	case !reached:
		why = "its client came through a tunnel or a proxy, which carries no WebRTC"
	case skydiveMapped(t.r, at):
		why = "its client reaches the gateway by an address that isn't this computer's own, as through a container's published port"
	case t.mask == nil && t.timed == nil && t.s.isDeaf(skydiveClient(t.r)):
		why = "its client's packets didn't reach the gateway the last time"
	default:
		err := t.open(at)
		if err == nil || !errors.Is(err, skybridge.ErrShape) {
			return err
		}
		why = err.Error()
	}
	if t.mask != nil {
		return skydiveRefused{http.StatusForbidden, fmt.Errorf("magpie is set to mask what goes to ChatGPT, and can't read this session to do it: %s", why)}
	}
	if t.timed != nil {
		return skydiveRefused{http.StatusForbidden, fmt.Errorf("the gateway key %q has %s a day, and magpie can't count this session's: %s", t.timed.Key, skydiveMinutes(t.timed.Minutes), why)}
	}
	log.Printf("skydive: the gateway can't read a session on %s: %s", t.c.label(), why)
	return nil
}

// open puts the gateway between the client and ChatGPT, at the addresses
// the client reaches.
func (t *skydiveTry) open(at skyrelay.Options) error {
	var offered string
	if v := gjson.GetBytes(t.offer, "transport.sdp"); v.Type == gjson.String {
		offered = v.Str
	}
	o := skybridge.Options{At: at.At, From: at.From, Message: t.message, Look: skydiveLook, Live: t.goesOn}
	for _, a := range ownAddrs() {
		if a.Is4() && a.IsPrivate() { // a public one is the user's own to tell
			o.Own = append(o.Own, a)
		}
	}
	var proxied bool
	o.NoUDP, proxied, o.Dial = skydiveGoesOut(t.r, t.c)
	o.Ended = func(st skybridge.Stats) { t.ended(proxied, st) }
	b, sdp, err := skybridge.Open(offered, o)
	if errors.Is(err, skybridge.ErrShape) {
		return err
	}
	if err != nil {
		return skydiveRefused{http.StatusBadGateway, fmt.Errorf("magpie couldn't open the session on its side: %w", err)}
	}
	t.bridge = b
	offer, err := skydiveMember(t.offer, "transport", func(v []byte) ([]byte, error) {
		return skydiveMember(v, "sdp", func([]byte) ([]byte, error) { return json.Marshal(sdp) })
	})
	if err == nil && t.mask != nil {
		offer, err = t.maskOffer(offer)
	}
	if err == nil {
		offer, err = t.remember(offer)
	}
	if err != nil {
		b.Close()
		return skydiveRefused{maskStatus(err), err}
	}
	if err := t.s.add(t, skydiveWhose(t.r)); err != nil {
		b.Close()
		return err
	}
	t.offer = offer
	return nil
}

// answer gives the client's answer for body, ChatGPT's to the offer.
func (t *skydiveTry) answer(body []byte) ([]byte, error) {
	if t.bridge == nil {
		defer t.stop()
		return t.s.carry(t.r, &t.c, body)
	}
	if a := skydiveClient(t.r); a.IsValid() {
		wait := time.AfterFunc(skydiveNoShow, func() {
			if !t.bridge.Came() {
				t.s.heard(a, false)
			}
		})
		t.away = wait.Stop
	}
	t.counted = time.Now()
	got, err := skydiveAnswered(body, t.bridge.Answer)
	if err != nil {
		t.drop()
		return nil, fmt.Errorf("magpie couldn't open the session on its side: %w", err)
	}
	if t.mask != nil {
		got = []byte(t.mask.Restore(string(got), true))
	}
	return got, nil
}

// Close ends the session, and returns once nothing of it is left.
func (t *skydiveTry) Close() {
	t.stop()
	t.bridge.Close()
}

// drop lets go of a session ChatGPT didn't take.
func (t *skydiveTry) drop() {
	if t.bridge == nil {
		t.stop()
		return
	}
	if t.away != nil {
		t.away()
	}
	t.Close()
	t.s.gone(t)
}

// ended is told once a session that went on is over.
func (t *skydiveTry) ended(proxied bool, st skybridge.Stats) {
	defer t.s.gone(t) // last: who ends every session waits for the rest of this
	t.stop()
	if t.away != nil {
		t.away()
	}
	if st.Client {
		t.count(true)
		t.s.heard(skydiveClient(t.r), true)
	}
	t.notes.say("ended: " + st.Why)
	via := skyrelay.Stats{Why: st.Why, For: st.For, Out: st.Out, In: st.In, Via: st.Via, FarError: st.FarError}
	if !st.Client {
		via.Out = 0
	}
	line := skydiveCarried(t.c.label(), proxied, via)
	if st.Client {
		line += "; " + t.notes.done()
	}
	log.Printf("skydive: %s", line)
	skydiveRecorded("ChatGPT", proxied, st, t.notes.done())
}

// message is what goes on of one of the data channel's, and what the one
// that sent it is told. What is noted is what ChatGPT had or said, so a
// value masked is not in it.
func (t *skydiveTry) message(m skybridge.Message) (on, back []byte) {
	if !m.Up {
		if back, ok := t.remembered(m.Data, m.Stream); ok {
			return nil, back
		}
		t.notes.down(m.Data)
		if t.mask != nil {
			return []byte(t.mask.Restore(string(m.Data), true)), nil
		}
		return m.Data, nil
	}
	on, err := t.maskMessage(m.Data)
	if err != nil {
		t.notes.say("a message was held back: " + err.Error())
		return nil, skydiveError("held_back", err.Error())
	}
	t.notes.up(on)
	return on, nil
}

// maskMessage is msg, the client's, as it goes to ChatGPT.
func (t *skydiveTry) maskMessage(msg []byte) ([]byte, error) {
	if skydivePlain(msg) {
		return msg, nil
	}
	if t.mask == nil {
		if why := skydiveMasks(t.r, t.c); why != "" { // goesOn is about to end it
			return nil, errors.New(why)
		}
		return msg, nil
	}
	if !json.Valid(msg) {
		return nil, errors.New("magpie can't read this message to mask it, so it wasn't sent")
	}
	out, hits, err := t.maskWords(msg)
	if err != nil {
		return nil, err
	}
	t.masked(hits, out)
	return out, nil
}

// maskWords is v, a JSON value of any kind, masked. The masker takes what
// it is given for a request to a model, whose own "text", "tools" or
// "reasoning", when an object, is a setting that goes as written. Nothing
// here is one, so v is given it further in, as the text of a message is,
// whatever it is called: a context that was an object, not a string, went
// to ChatGPT with the user's secrets in it.
func (t *skydiveTry) maskWords(v []byte) ([]byte, maskHits, error) {
	const before, after = `{"said":{"text":`, `}}`
	out, hits, err := maskJSONHits(t.mctx, t.mask, slices.Concat([]byte(before), v, []byte(after)))
	if err != nil {
		return nil, maskHits{}, err
	}
	if hits.n == 0 {
		return v, hits, nil
	}
	for range 2 {
		in := bodyMembers(out)
		if len(in) != 1 {
			return nil, maskHits{}, errors.New("magpie couldn't mask this session, so it wasn't sent to ChatGPT")
		}
		out = in[0].val
	}
	return out, hits, nil
}

// maskOffer is an offer, its description the gateway's own by now, with
// what the user wrote in it masked: all of its session but the names of
// its kind and its model, and the list of what the computer can do, and
// whatever else is beside the session or the description, since that goes
// to ChatGPT as well.
func (t *skydiveTry) maskOffer(offer []byte) ([]byte, error) {
	offer, err := skydiveMember(offer, "session", func(v []byte) ([]byte, error) {
		return t.maskBut(v, "type", "model", "computer")
	})
	if err != nil {
		return nil, err
	}
	offer, err = skydiveMember(offer, "transport", func(v []byte) ([]byte, error) {
		return t.maskBut(v, "type", "sdp")
	})
	if err != nil {
		return nil, err
	}
	return t.maskBut(offer, "session", "transport")
}

// maskBut is obj, an object of an offer's, with each member masked but
// those called one of plain.
func (t *skydiveTry) maskBut(obj []byte, plain ...string) ([]byte, error) {
	ms := bodyMembers(obj)
	var all maskHits
	for i, m := range ms {
		var key string
		if json.Unmarshal(m.key, &key) == nil && slices.Contains(plain, key) {
			continue
		}
		out, hits, err := t.maskWords(m.val)
		if err != nil {
			return nil, err
		}
		ms[i].val = out
		all.add(hits)
	}
	out := objectOf(ms)
	t.masked(all, out)
	return out, nil
}

// masked records what was masked in sent.
func (t *skydiveTry) masked(h maskHits, sent []byte) {
	noteRulesAlone(t.r, h)
	t.side.masked(noteMasked(t.r, "skydive", h, sentOf(h, sent), t.side.id(), t.c.p.ID, t.c.model))
}

// skydiveAtHand is what a client says of the user's using the computer
// themselves: what they are at, and since when.
var skydiveAtHand = lazyre.New(`^(\n?NACK user-input scope=[a-z]{1,16} since=\d{1,12}\.\d{6} latest=\d{1,12}\.\d{6}){1,8}$`)

// skydivePlain says msg is what came of the model's commands, or that the
// user is at the computer, and nothing else, which has none of the user's
// words in it: these come many times a second, and aren't masked.
func skydivePlain(msg []byte) bool {
	name := func(s string) bool {
		return len(s) <= skydivePlainMost && strings.Trim(s, "abcdefghijklmnopqrstuvwxyz_") == ""
	}
	if bytes.Contains(msg, []byte(`"computer.input.nack"`)) {
		var m struct {
			Type string   `json:"type"`
			ID   string   `json:"event_id"`
			Nack string   `json:"nack"`
			Held []string `json:"held_modifiers"`
		}
		return onlyJSON(msg, &m) && m.Type == "computer.input.nack" && skydiveAtHand.MatchString(m.Nack) &&
			!slices.ContainsFunc(m.Held, func(s string) bool { return !name(s) })
	}
	if !bytes.Contains(msg, []byte(`"computer.command.results"`)) {
		return false
	}
	var m struct {
		Type    string `json:"type"`
		ID      string `json:"event_id"`
		Results []struct {
			ID     string  `json:"command_id"`
			Status string  `json:"status"`
			At     float64 `json:"timestamp"`
			Code   string  `json:"code"`
		} `json:"results"`
		Held []string `json:"held_modifiers"`
	}
	if !onlyJSON(msg, &m) || m.Type != "computer.command.results" {
		return false
	}
	for _, r := range m.Results {
		if !name(r.Status) || !name(r.Code) {
			return false
		}
	}
	return !slices.ContainsFunc(m.Held, func(s string) bool { return !name(s) })
}

// onlyJSON reads msg into v, and says it is one object with nothing in it v
// has no place for.
func onlyJSON(msg []byte, v any) bool {
	d := json.NewDecoder(bytes.NewReader(msg))
	d.DisallowUnknownFields()
	return d.Decode(v) == nil && len(bytes.TrimSpace(msg[d.InputOffset():])) == 0
}

// asked is the offer's session, for the pages that show a call's bodies:
// how the two ends reach each other says nothing.
func (t *skydiveTry) asked() (string, bool) {
	return captureRequestBody([]byte(gjson.GetBytes(t.offer, "session").Raw))
}

// skydiveMember is obj, a JSON object, with each member called name as f
// makes it, and the others as they came, in their order.
func skydiveMember(obj []byte, name string, f func([]byte) ([]byte, error)) ([]byte, error) {
	ms := bodyMembers(obj)
	for i, m := range ms {
		var key string
		if json.Unmarshal(m.key, &key) != nil || key != name {
			continue
		}
		v, err := f(m.val)
		if err != nil {
			return nil, err
		}
		ms[i].val = v
	}
	return objectOf(ms), nil
}

// skydiveClient is the other computer r came from, the zero Addr for this
// one.
func skydiveClient(r *http.Request) netip.Addr {
	if FromThisComputer(r) {
		return netip.Addr{}
	}
	at, _ := netip.ParseAddrPort(r.RemoteAddr)
	return at.Addr().Unmap()
}

// skydiveMapped says r's client asked for the gateway at an address other
// than the one, at's, its request came in at: what is between them passes
// on the port it asked at and no other.
func skydiveMapped(r *http.Request, at skyrelay.Options) bool {
	if FromThisComputer(r) || len(at.At) == 0 {
		return false
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	a, err := netip.ParseAddr(strings.Trim(host, "[]"))
	return err == nil && a.Unmap().WithZone("") != at.At[0].WithZone("")
}

// heard notes whether a's packets reach the gateway.
func (s *skydiveRelays) heard(a netip.Addr, reached bool) {
	if !a.IsValid() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.deaf, a)
	if reached {
		return
	}
	now := time.Now()
	for k, until := range s.deaf {
		if now.After(until) {
			delete(s.deaf, k)
		}
	}
	if s.deaf == nil {
		s.deaf = map[netip.Addr]time.Time{}
	}
	s.deaf[a] = now.Add(skydiveDeaf)
}

func (s *skydiveRelays) isDeaf(a netip.Addr) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return a.IsValid() && time.Now().Before(s.deaf[a])
}

// withTold is c with what its session said so far as its reply.
func (c Call) withTold() Call {
	if c.told != nil {
		c.ResponseBody, c.ResponseTruncated = c.told.Text()
	}
	return c
}
