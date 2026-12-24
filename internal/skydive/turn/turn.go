// Package turn is what magpie adds to Skydive's protocol for a model that
// works in turns: it is given one picture of the screen, thinks, and
// answers with commands, where ChatGPT's own desktop models watch a video
// and act as they see.
//
// Everything else of a session is the same for both: the offer, the data
// channel, the commands and their results. A client that can give still
// pictures says so in its offer (StillsKey), and is then asked for each
// over the data channel (Request), which it answers with the picture in
// parts (Still), since one event has a limit.
//
// The engine is one end of it and the gateway the other, so this package is
// plain Go and imports neither.
package turn

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/lazyre"
)

const (
	// StillsKey is the member of an offer's session.computer that says the
	// client gives still pictures.
	StillsKey = "stills"
	// StillType is what a picture is.
	StillType = "image/jpeg"

	// RequestEvent asks the client for a picture, StillEvent is a part of
	// one, and FinishedEvent says the model has done what it was asked.
	RequestEvent  = "computer.still.request"
	StillEvent    = "computer.still"
	FinishedEvent = "computer.turn.finished"

	// HeardEvent gives the client the words of something the user said
	// aloud, which a session worked in turns has written down, and
	// UnheardEvent why it couldn't be. Spoken is the source of an
	// input.text.append whose text was said, not typed.
	HeardEvent   = "input.audio.transcribed"
	UnheardEvent = "input.audio.failed"
	Spoken       = "spoken"

	// SpeechKey is the member of an offer's session that says what the user
	// speaks, as a Speech, for the model that writes it down.
	SpeechKey = "speech"

	// StopText is what the client sends when the user presses Stop, and
	// GoOnText when they press Resume and say nothing else. A model that
	// watches a video reads them like anything the user says; one that works
	// in turns is held back by them without being asked.
	StopText = "Stop. Do nothing more until I say so."
	GoOnText = "Go on."

	// The codes of a picture that wasn't given.
	Paused  = "paused"         // the user holds the session
	Busy    = "busy"           // another is being taken
	Failure = "capture_failed" // the screen gave none

	// Epoch is the milliseconds between NTP's epoch (1900) and Unix's.
	Epoch = 2208988800000

	// partBytes is how much of a picture one event has: base64 makes it a
	// third longer, and an event has at most 65536 bytes.
	partBytes = 45000
	// MaxStill is the most bytes a picture may have.
	MaxStill = 8 << 20
)

// Speech is what a client knows of the languages its user speaks, as tags
// (zh, en-US).
type Speech struct {
	Language string   `json:"language,omitempty"` // the one they chose
	Known    []string `json:"known,omitempty"`    // else the ones they use their Mac in
}

// ByStills says model is one that works in turns, seeing still pictures:
// any but ChatGPT's own desktop models (sd-…), "" being the usual one of
// those.
func ByStills(model string) bool { return model != "" && !strings.HasPrefix(model, "sd-") }

var (
	// Bold is a pair of marks: the ** of 2**8 and of **kwargs is what is
	// written.
	bold  = lazyre.New(`(^|[^0-9A-Za-z*])\*\*([^\s*](?:[^*\n]*[^\s*])?)\*\*`)
	ticks = lazyre.New("`+([^`\n]+)`+")
	heads = lazyre.New(`(?m:^[ \t]*#{1,6}[ \t]+)`)
)

// Plain is a model's words as a window shows them that knows no Markdown:
// many a model marks what matters in its answer.
func Plain(s string) string {
	s = bold.ReplaceAllString(s, "$1$2")
	s = ticks.ReplaceAllString(s, "$1")
	return strings.TrimSpace(heads.ReplaceAllString(s, ""))
}

// Request asks for one picture. The client takes it once the screen has
// been the same for Quiet since the request, or after Most whatever moves:
// what a click opens is there by then, and a video doesn't hold it up.
type Request struct {
	ID          string
	Quiet, Most time.Duration
}

// The longest a client is asked to wait for a screen that keeps still.
const maxMost = 10 * time.Second

type requestJSON struct {
	Type  string `json:"type"`
	Event string `json:"event_id"`
	ID    string `json:"still_id"`
	Quiet int64  `json:"quiet_ms"`
	Most  int64  `json:"most_ms"`
}

// JSON is the request's event.
func (r Request) JSON() []byte {
	b, _ := json.Marshal(requestJSON{RequestEvent, "ask_" + r.ID, r.ID, r.Quiet.Milliseconds(), r.Most.Milliseconds()})
	return b
}

// ParseRequest reads a RequestEvent. Waits no client would want are cut.
func ParseRequest(b []byte) (Request, error) {
	var v requestJSON
	if err := json.Unmarshal(b, &v); err != nil {
		return Request{}, err
	}
	if v.Type != RequestEvent || v.ID == "" || len(v.ID) > 100 {
		return Request{}, errors.New("not a request for a picture")
	}
	most := min(max(time.Duration(v.Most)*time.Millisecond, 0), maxMost)
	return Request{ID: v.ID, Quiet: min(max(time.Duration(v.Quiet)*time.Millisecond, 0), most), Most: most}, nil
}

// Still is a picture of the screen, or the reason there is none (Code).
type Still struct {
	ID            string
	Width, Height int
	Type          string
	At            time.Time // when the screen was like this
	Held          []string  // the keys and buttons the model holds down
	Data          []byte

	Code, Message string
}

type stillJSON struct {
	Type   string     `json:"type"`
	Event  string     `json:"event_id"`
	ID     string     `json:"still_id"`
	Seq    int        `json:"seq"`
	Parts  int        `json:"parts"`
	Width  int        `json:"width,omitempty"`
	Height int        `json:"height,omitempty"`
	Media  string     `json:"media_type,omitempty"`
	At     float64    `json:"capture_ntp_ms,omitempty"`
	Held   []string   `json:"held,omitempty"`
	Data   []byte     `json:"data,omitempty"`
	Error  *errorJSON `json:"error,omitempty"`
}

type errorJSON struct {
	Code    string `json:"code"`
	Message string `json:"message,omitempty"`
}

// Events is the picture as the events that carry it.
func (s Still) Events() [][]byte {
	parts := max(1, (len(s.Data)+partBytes-1)/partBytes)
	out := make([][]byte, 0, parts)
	for i := range parts {
		v := stillJSON{Type: StillEvent, Event: fmt.Sprintf("%s_%d", s.ID, i), ID: s.ID, Seq: i, Parts: parts}
		if s.Code != "" {
			v.Error = &errorJSON{s.Code, s.Message}
			b, _ := json.Marshal(v)
			return [][]byte{b}
		}
		if i == 0 {
			v.Width, v.Height, v.Media, v.At, v.Held = s.Width, s.Height, s.Type, NTP(s.At), s.Held
		}
		v.Data = s.Data[i*partBytes : min(len(s.Data), (i+1)*partBytes)]
		b, _ := json.Marshal(v)
		out = append(out, b)
	}
	return out
}

// Joiner puts the parts of a picture together. The channel keeps their
// order.
type Joiner struct {
	s     Still
	next  int
	parts int
}

// Add takes one StillEvent. It gives the picture back with its last part,
// and nil before.
func (j *Joiner) Add(b []byte) (*Still, error) {
	var v stillJSON
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, err
	}
	if v.Type != StillEvent || v.ID == "" {
		return nil, errors.New("not a picture")
	}
	if v.Error != nil {
		*j = Joiner{}
		return &Still{ID: v.ID, Code: orElse(v.Error.Code, Failure), Message: v.Error.Message}, nil
	}
	if v.Seq == 0 {
		if v.Parts < 1 || v.Parts > MaxStill/partBytes+1 || v.Width < 1 || v.Height < 1 {
			*j = Joiner{}
			return nil, fmt.Errorf("a picture of %d parts, %d by %d", v.Parts, v.Width, v.Height)
		}
		*j = Joiner{s: Still{ID: v.ID, Width: v.Width, Height: v.Height, Type: orElse(v.Media, StillType), At: FromNTP(v.At), Held: v.Held}, parts: v.Parts}
	} else if v.ID != j.s.ID || v.Seq != j.next {
		return nil, fmt.Errorf("part %d of picture %q, after %d of %q", v.Seq, v.ID, j.next-1, j.s.ID)
	}
	if len(j.s.Data)+len(v.Data) > MaxStill {
		*j = Joiner{}
		return nil, errors.New("the picture is too big")
	}
	j.s.Data = append(j.s.Data, v.Data...)
	if j.next++; j.next < j.parts {
		return nil, nil
	}
	s := j.s
	*j = Joiner{}
	if len(s.Data) == 0 {
		return nil, errors.New("an empty picture")
	}
	return &s, nil
}

// Finished is the event that says the model has done what it was asked, or
// waits for the user: say is its words to them.
func Finished(id, say string) []byte {
	b, _ := json.Marshal(map[string]string{"type": FinishedEvent, "event_id": id, "text": say})
	return b
}

// ParseFinished is what a FinishedEvent says.
func ParseFinished(b []byte) string {
	var v struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(b, &v)
	return v.Text
}

// Hears says an answer takes the user's voice: its first sound is one the far
// end receives.
func Hears(sdp string) bool {
	in, way := false, ""
	takes := func() bool { return in && way != "inactive" && way != "sendonly" }
	for line := range strings.Lines(sdp) {
		switch line = strings.TrimSpace(line); {
		case strings.HasPrefix(line, "m="):
			if in {
				return takes()
			}
			if in = strings.HasPrefix(line, "m=audio "); in && strings.HasPrefix(line, "m=audio 0 ") {
				return false // refused
			}
		case in && (line == "a=recvonly" || line == "a=sendrecv" || line == "a=inactive" || line == "a=sendonly"):
			way = line[2:]
		}
	}
	return takes()
}

// NTP is t in the milliseconds since 1900 that the protocol's capture times
// are in, and FromNTP the time of one, zero for none.
func NTP(t time.Time) float64 { return float64(t.UnixMicro())/1000 + Epoch }

func FromNTP(ms float64) time.Time {
	if ms <= Epoch {
		return time.Time{}
	}
	return time.UnixMicro(int64((ms - Epoch) * 1000))
}

func orElse(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
