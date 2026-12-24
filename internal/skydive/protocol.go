// Package skydive is a client for ChatGPT's real-time desktop computer use
// (Skydive): it sends this Mac's screen, the user's words and the results
// of each action to the model over WebRTC, and does the clicks, keys and
// drawings the model answers with.
//
// The session is signalled through magpie's gateway (POST /realtime/sd),
// which picks the ChatGPT account and signs the request. The media and the
// data channel go through the gateway too, which is the far end this engine
// connects to (package bridge).
//
// The engine runs as a process of its own (Main), so a crash in the
// capture or the encoder never takes the gateway with it, stopping it is
// sure, and what it held is given back. What touches the screen, the
// microphone and the keyboard is the Mac's (native_darwin.m); the rest is
// plain Go and tested everywhere.
package skydive

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/skydive/turn"
)

const (
	// ChannelLabel is the data channel both sides speak over.
	ChannelLabel = "skydive_v1"
	// SignalPath is the gateway's route, the vendor's own path.
	SignalPath = "/realtime/sd"

	// ModelDefault and ModelFastest are the two model speeds. Fastest is
	// only given to some plans.
	ModelDefault = "sd-fast"
	ModelFastest = "sd-ultrafast"

	// MaxText is the most UTF-8 bytes one typed message may have.
	MaxText = 8192
	// MaxEvent is the most bytes one event may have.
	MaxEvent = 65536
	// MaxContext is the most bytes the session's context may have.
	MaxContext = 32768
)

const ntpEpoch = turn.Epoch

// Coord is one coordinate of a command, in pixels of the picture sent. A
// relative one counts from where the pointer is.
type Coord struct {
	Value    float64
	Relative bool
}

// UnmarshalJSON takes a number, {"absolute":n} or {"relative":n}.
func (c *Coord) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '{' {
		var o struct{ Absolute, Relative *float64 }
		if err := json.Unmarshal(b, &o); err != nil {
			return err
		}
		switch {
		case o.Absolute != nil && o.Relative == nil:
			*c = Coord{Value: *o.Absolute}
		case o.Relative != nil && o.Absolute == nil:
			*c = Coord{Value: *o.Relative, Relative: true}
		default:
			return fmt.Errorf("a coordinate is absolute or relative: %s", b)
		}
		return nil
	}
	var n float64
	if err := json.Unmarshal(b, &n); err != nil {
		return fmt.Errorf("a coordinate is a number: %s", b)
	}
	*c = Coord{Value: n}
	return nil
}

// Command is one action the model asks for. Raw keeps the whole of it, for
// the drawing commands, whose fields differ by kind.
type Command struct {
	Type      string   `json:"type"`
	X         *Coord   `json:"x"`
	Y         *Coord   `json:"y"`
	DX        *Coord   `json:"dx"`
	DY        *Coord   `json:"dy"`
	Button    string   `json:"button"`
	Key       string   `json:"key"`
	Keys      []string `json:"keys"`
	Name      string   `json:"name"`
	Character string   `json:"character"`
	Text      string   `json:"text"`
	Action    string   `json:"action"`
	MS        *float64 `json:"ms"`
	Duration  *float64 `json:"duration_ms"`
	Speed     *float64 `json:"speed"`
	Timestamp *float64 `json:"timestamp"`

	Raw json.RawMessage `json:"-"`
}

// Kind is the command's type without its "computer." prefix.
func (c Command) Kind() string { return strings.TrimPrefix(c.Type, "computer.") }

// ParseCommand reads one command. A command that is JSON but not one the
// engine can act on is still returned, with the reason as its error, so its
// failure is told to the model rather than dropped.
func ParseCommand(raw json.RawMessage) (Command, error) {
	c := Command{}
	if err := json.Unmarshal(raw, &c); err != nil {
		// a field of an unexpected shape: the type alone, so that the
		// failure names it
		var t struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal(raw, &t)
		return Command{Type: t.Type, Raw: raw}, &CommandError{Code: "invalid_command", Message: err.Error()}
	}
	c.Raw = raw
	if c.Type == "" {
		return c, &CommandError{Code: "invalid_command", Message: "a command without a type"}
	}
	switch c.Kind() {
	case "release", "hold":
		// a character's key can be held as one with a name can: ChatGPT's
		// model holds 1, W or A by "character"
		n := 0
		for _, s := range []string{c.Key, c.Character, c.Button} {
			if s != "" {
				n++
			}
		}
		if n > 1 {
			return c, &CommandError{Code: "ambiguous_key_change"}
		}
	case "press", "key":
		if c.Button != "" || c.Character != "" && (c.Key != "" || c.Name != "") {
			return c, &CommandError{Code: "ambiguous_key_command"}
		}
	case "hotkey":
		if c.Key != "" || c.Character != "" || c.Button != "" {
			return c, &CommandError{Code: "ambiguous_key_command"}
		}
		if c.Name == "" && len(c.Keys) == 1 {
			c.Name = c.Keys[0]
		}
		if strings.TrimSpace(c.Name) == "" && len(c.Keys) == 0 {
			return c, &CommandError{Code: "unsupported_hotkey"}
		}
	}
	return c, nil
}

// CommandError is why a command wasn't done, by the code the model is told.
type CommandError struct {
	Code    string
	Message string
}

func (e *CommandError) Error() string {
	if e.Message == "" {
		return e.Code
	}
	return e.Code + ": " + e.Message
}

// Update is one command of a batch.
type Update struct {
	ID string
	// Seen is when the picture the model acted on was captured, zero when
	// it had none.
	Seen time.Time
	// Got is when it came.
	Got     time.Time
	Command Command
	// Err is why the command can't be done as it was sent.
	Err error
	// Preview is a command still being written (op begin, delta) or taken
	// back (cancel, cancelled): shown, never done.
	Preview bool
	Op      string
}

// Event is one the vendor sent.
type Event struct {
	Type     string
	Raw      json.RawMessage
	Batch    int64
	Updates  []Update
	Code     string // of an error
	Message  string
	Label    string // of computer.label.updated
	Text     string // of what was heard
	SafetyID string // of computer.safety.*
	Outcome  string // of computer.safety.finished
	Why      string // of computer.safety.finished: the check's own words
	Reason   string // of session.closed
	Session  string // of session.created
	// Seen is when the picture of computer.inspect.started was taken.
	Seen time.Time
}

// ParseEvent reads an event from the data channel. Every kind the engine
// doesn't know comes back with its type and Raw only.
func ParseEvent(raw []byte) (Event, error) {
	var v struct {
		Type    string `json:"type"`
		Batch   int64  `json:"batch_seq"`
		Updates []struct {
			Op      string          `json:"op"`
			ID      string          `json:"command_id"`
			NTP     float64         `json:"input_video_capture_ntp_ms"`
			Command json.RawMessage `json:"command"`
		} `json:"updates"`
		Error   json.RawMessage `json:"error"`
		Code    json.RawMessage `json:"code"`
		Message json.RawMessage `json:"message"`
		Label   json.RawMessage `json:"label"`
		Text    json.RawMessage `json:"text"`
		NTP     float64         `json:"input_video_capture_ntp_ms"`
		CheckID string          `json:"check_id"`
		Outcome json.RawMessage `json:"outcome"`
		Explain json.RawMessage `json:"explanation"`
		Status  json.RawMessage `json:"status"`
		Reason  json.RawMessage `json:"reason"`
		Session json.RawMessage `json:"session"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return Event{}, err
	}
	e := Event{Type: v.Type, Raw: append(json.RawMessage(nil), raw...), Batch: v.Batch, SafetyID: v.CheckID, Reason: str(v.Reason)}
	switch v.Type {
	case "computer.commands":
		for _, u := range v.Updates {
			out := Update{ID: u.ID, Op: u.Op, Seen: FromNTP(u.NTP)}
			switch u.Op {
			case "", "ready":
			case "begin", "delta", "cancel", "cancelled":
				out.Preview = true
			default:
				continue // an op of a later protocol is not a go-ahead
			}
			if len(u.Command) > 0 {
				out.Command, out.Err = ParseCommand(u.Command)
			} else if !out.Preview {
				out.Err = &CommandError{Code: "invalid_command", Message: "no command"}
			}
			e.Updates = append(e.Updates, out)
		}
	case "error":
		body := struct {
			Code    json.RawMessage `json:"code"`
			Message json.RawMessage `json:"message"`
		}{v.Code, v.Message}
		if len(v.Error) > 0 {
			if json.Unmarshal(v.Error, &body) != nil {
				body.Message = v.Error
			}
		}
		e.Code, e.Message = str(body.Code), str(body.Message)
	case "computer.inspect.started":
		e.Seen = FromNTP(v.NTP)
	case "computer.label.updated":
		if e.Label = str(v.Label); e.Label == "" {
			e.Label = str(v.Text)
		}
	case turn.HeardEvent:
		e.Text = str(v.Text)
	case turn.UnheardEvent:
		e.Message = str(v.Message)
	case "computer.safety.finished":
		if e.Outcome = str(v.Outcome); e.Outcome == "" {
			e.Outcome = str(v.Status)
		}
		// "Action: …\nReason: …": the user knows what they asked for
		e.Why = str(v.Explain)
		if _, why, ok := strings.Cut(e.Why, "Reason:"); ok {
			e.Why = why
		}
		e.Why = strings.TrimSpace(e.Why)
	case "session.created":
		var s struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(v.Session, &s)
		e.Session = s.ID
	}
	return e, nil
}

// str is a JSON string's value, "" for anything else.
func str(b json.RawMessage) string {
	var s string
	if len(b) > 0 && b[0] == '"' {
		_ = json.Unmarshal(b, &s)
	}
	return s
}

// FromNTP is the time ms milliseconds after NTP's epoch, zero for none.
func FromNTP(ms float64) time.Time { return turn.FromNTP(ms) }

func unixMS(t time.Time) float64 { return float64(t.UnixMicro()) / 1000 }

// newID is a random UUID.
func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	h := hex.EncodeToString(b[:])
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// Why a command that could have been done wasn't: the user stepped in, called
// it off when asked, or the screen isn't any more what it was decided by.
const (
	byUser   = "user_input"
	byReview = "review_cancelled"
	tooOld   = "stale_context"
	noDetail = "no_more_detail"
)

// Result is what came of one command.
type Result struct {
	ID     string `json:"command_id"`
	Status string `json:"status"`
	// At is when it was done, in seconds of the clock the pictures tell
	// their moments by, and there for one that was.
	At   float64 `json:"timestamp,omitempty"`
	Code string  `json:"code,omitempty"`
}

// ResultOf is the result of command id, over with err when the computer had
// been awake for at. The model goes on differently after one that couldn't be
// done than after one the user came before.
func ResultOf(id string, at time.Duration, err error) Result {
	if err == nil {
		return Result{ID: id, Status: "succeeded", At: at.Seconds()}
	}
	r := Result{ID: id, Status: "failed", Code: "execution_failed"}
	if ce, ok := err.(*CommandError); ok && ce.Code != "" {
		r.Code = ce.Code
	}
	switch r.Code {
	case byUser, byReview:
		r.Status = "interrupted"
	case tooOld, noDetail:
		r.Status = "skipped"
	}
	return r
}

// userScopes are what the user may be at, by UserKind: a click may change
// anything.
var userScopes = [...]string{UserMoved: "pointer", UserClicked: "all", UserTyped: "keyboard"}

// atHand is since when the user has been at something without a break, and
// when they last were, in time awake.
type atHand struct{ since, last time.Duration }

// NackEvent tells the model that the user is using the computer. at has what
// they are at by UserKind, zero for nothing.
func NackEvent(at [len(userScopes)]atHand, held []string) []byte {
	var lines []string
	for k, h := range at {
		if h.last > 0 {
			lines = append(lines, fmt.Sprintf("NACK user-input scope=%s since=%.6f latest=%.6f", userScopes[k], h.since.Seconds(), h.last.Seconds()))
		}
	}
	if held == nil {
		held = []string{}
	}
	return event("computer.input.nack", map[string]any{"nack": strings.Join(lines, "\n"), "held_modifiers": held})
}

// ResultsEvent tells the model what came of its commands and which
// modifiers are still held down.
func ResultsEvent(results []Result, held []string) []byte {
	if held == nil {
		held = []string{}
	}
	return event("computer.command.results", map[string]any{"results": results, "held_modifiers": held})
}

// TextEvent is a message the user typed, cut to what one may hold.
func TextEvent(text string) []byte {
	return event("input.text.append", map[string]any{
		"submission_id": newID(),
		"text":          CutText(text, MaxText),
		"source":        "typed",
	})
}

// CloseEvent ends the session.
func CloseEvent() []byte { return event("session.close", nil) }

func event(typ string, fields map[string]any) []byte {
	out := map[string]any{"type": typ, "event_id": newID()}
	for k, v := range fields {
		out[k] = v
	}
	b, _ := json.Marshal(out)
	return b
}

// CutText is s in at most n bytes, never cutting a character in two.
func CutText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// Offer is what a session is asked for with.
type Offer struct {
	Model   string
	Context string
	Drawing []string
	Hotkeys []string
	Keys    []string
	SDP     string
	// Inspect says that the screen can be shown closer.
	Inspect bool
	// Speech is told to a model of the user's others.
	Speech turn.Speech
}

// Body is the signalling request's.
func (o Offer) Body() []byte {
	list := func(s []string) []string {
		if s == nil {
			return []string{}
		}
		return s
	}
	model := o.Model
	if model == "" {
		model = ModelDefault
	}
	computer := map[string]any{
		"platform":           "macos",
		"reasoning_effort":   "xhigh", // as its own app asks
		"command_extensions": []string{"hangup"},
		"drawing":            map[string]any{"supported": list(o.Drawing)},
		"previews":           []string{},
		"timing":             map[string]any{"sleep_mode": "relative", "client_monotonic": true, "client_action_freshness": true},
		"keyboard":           map[string]any{"keys": list(o.Keys), "symbolic_hotkeys": list(o.Hotkeys)},
	}
	// only for a model of the user's others: ChatGPT is told of nothing its
	// own client doesn't tell it
	if turn.ByStills(model) {
		computer[turn.StillsKey] = map[string]any{"types": []string{turn.StillType}}
	}
	if o.Inspect {
		computer["inspect"] = true
	}
	session := map[string]any{"type": "skydive", "model": model, "computer": computer}
	if turn.ByStills(model) && (o.Speech.Language != "" || len(o.Speech.Known) > 0) {
		session[turn.SpeechKey] = o.Speech
	}
	if c := CutText(strings.TrimSpace(o.Context), MaxContext); c != "" {
		session["context"] = c
	}
	b, _ := json.Marshal(map[string]any{"session": session, "transport": map[string]any{"type": "webrtc", "sdp": o.SDP}})
	return b
}

// Answer is what the vendor answers an Offer with.
type Answer struct {
	Session struct {
		ID string `json:"id"`
	} `json:"session"`
	Transport struct {
		Type string `json:"type"`
		SDP  string `json:"sdp"`
	} `json:"transport"`
}
