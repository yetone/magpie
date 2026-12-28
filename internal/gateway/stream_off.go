package gateway

// A provider whose replies are asked whole (provider.StreamOff,
// Jacknam23118929 on X): a relay's Gemini API answered generateContent
// in 8.7s and left streamGenerateContent hanging with nothing, so every
// request through magpie, which asks a Gemini API streamed, hung. Such a
// provider is asked for one whole body on every route (forwardOnce, which
// relays and translations alike go through): Gemini's generateContent,
// "stream": false on the other APIs. A whole 2xx reply to what was asked
// streamed comes back as the stream it stands for, built by the same
// whole-to-events code a held try's whole reply takes (whole_stream.go),
// so whatever reads it, a relayed agent's stream or a translation's
// decoder, reads the stream it asked for.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// askedWhole is the path and body that ask to for the reply the request
// asked streamed, whole; whole says the request was asked streamed and
// changed.
func askedWhole(to provider.Protocol, path string, body []byte) (string, []byte, bool) {
	if to == provider.Gemini {
		at, q, _ := strings.Cut(path, "?")
		head, ok := strings.CutSuffix(at, ":streamGenerateContent")
		if !ok {
			return path, body, false
		}
		at = head + ":generateContent"
		if v, err := url.ParseQuery(q); err == nil {
			// alt=sse asks the stream's framing
			v.Del("alt")
			if s := v.Encode(); s != "" {
				at += "?" + s
			}
		}
		return at, body, true
	}
	r := topGet(body, "stream")
	if !r.Bool() || r.Index <= 0 {
		return path, body, false
	}
	// in place, every other byte as it was
	b := make([]byte, 0, len(body)+1)
	b = append(b, body[:r.Index]...)
	b = append(b, "false"...)
	b = append(b, body[r.Index+len(r.Raw):]...)
	if to == provider.Chat {
		// OpenAI refuses stream_options on a request not streamed; taken
		// out in place, as withoutFields would write every object of the
		// body again with its keys sorted (a tool's schema too)
		b = withoutTopMember(b, "stream_options")
	}
	return path, b, true
}

// wholeMost is the longest reply magpie holds whole: one made a stream, one
// that came as a JSON body, a stream gathered into one. A vendor that never
// stops sending is given up on there.
var wholeMost int64 = 256 << 20

// errWholeTooLong is what reading such a reply past wholeMost fails with.
var errWholeTooLong error = tooLongError(fmt.Sprintf("the provider's reply is over %d MB, more "+tooLongToHold, wholeMost>>20))

// A tooLongError says why a reply, or an event of one, was given up on for
// its length: it is no lost connection, and the reply isn't gone on with.
type tooLongError string

func (e tooLongError) Error() string { return string(e) }

// pastHolding reports whether reading a reply failed for its length.
func pastHolding(err error) bool {
	var e tooLongError
	return errors.As(err, &e)
}

// tooLongToHold ends what magpie says of a reply, or an event of one, that
// it gave up on for its length. The same one isn't asked again for it
// (passing).
const tooLongToHold = "than magpie holds"

// heldWhole reads a reply that is held until its end, wholeMost of it at
// most. Every stage it passes keeps a copy of its own (the try's hold, the
// filters, the sniffer), so the bound stands where it is read.
func heldWhole(r io.Reader) *wholeReader { return &wholeReader{r: r} }

type wholeReader struct {
	r io.Reader
	n int64
}

func (w *wholeReader) Read(b []byte) (int, error) {
	if w.n > wholeMost {
		return 0, errWholeTooLong
	}
	n, err := w.r.Read(b)
	if w.n += int64(n); w.n > wholeMost {
		return 0, errWholeTooLong
	}
	return n, err
}

// told is why reading the reply failed with err. A stream cut at the bound
// ends within an event, and a decoder tells of the half event, not of the
// bound.
func (w *wholeReader) told(err error) error {
	if err != nil && w.n > wholeMost {
		return errWholeTooLong
	}
	return err
}

// streamedWhole is res, a whole reply in to's shape to a request asked
// streamed, as to's stream. A refusal, a reply that streams anyway and a
// body that is no such reply go on as they came; one longer than wholeMost
// fails.
func streamedWhole(to provider.Protocol, res *http.Response) *http.Response {
	if res == nil || res.StatusCode < 200 || res.StatusCode > 299 || res.Body == nil {
		return res
	}
	if strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		return res
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, wholeMost+1))
	res.Body.Close()
	if int64(len(b)) > wholeMost {
		res.Body = io.NopCloser(errReader{errWholeTooLong})
		return res
	}
	if err != nil {
		// what was read, and the failure, as the reader would have met it
		res.Body = io.NopCloser(io.MultiReader(bytes.NewReader(b), errReader{err}))
		return res
	}
	t := bytes.TrimLeft(b, " \t\r\n")
	var events []wholeEvent
	if !eventsStart(t) {
		if to == provider.Gemini {
			events = geminiWholeEvents(t)
		} else {
			events = wholeEvents(to, t)
		}
	}
	if events == nil {
		res.Body = io.NopCloser(bytes.NewReader(b))
		return res
	}
	var out bytes.Buffer
	for _, e := range events {
		out.Write(sseBytes(e.name, e.data))
	}
	res.Body = io.NopCloser(&out)
	res.Header.Set("Content-Type", "text/event-stream")
	res.Header.Del("Content-Length")
	res.ContentLength = -1
	return res
}

// geminiWholeEvents streams a GenerateContentResponse: a Gemini stream's
// every chunk is one, so the whole reply is one data event, on one line
// (Google's API writes it indented). A relay that answers with the chunks
// of a stream in a JSON array gives one event each.
func geminiWholeEvents(b []byte) []wholeEvent {
	if len(b) == 0 {
		return nil
	}
	var parts []json.RawMessage
	switch b[0] {
	case '{':
		parts = []json.RawMessage{b}
	case '[':
		if json.Unmarshal(b, &parts) != nil || len(parts) == 0 {
			return nil
		}
	default:
		return nil
	}
	events := make([]wholeEvent, 0, len(parts))
	for _, p := range parts {
		var line bytes.Buffer
		if json.Compact(&line, p) != nil || line.Len() == 0 || line.Bytes()[0] != '{' {
			return nil
		}
		events = append(events, wholeEvent{data: json.RawMessage(line.Bytes())})
	}
	return events
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

// A provider the user added themselves, of a key, is asked whole for a
// reply its client asked whole too (wholeAsAsked), on a translation as
// on a relay: zhuzhuzacx on X, an OpenAI-compatible relay of their own
// behind magpie answered stream:false whole, while the stream a
// translation asked of it ended with nothing, its own upstream having
// ended without [DONE] or a finish_reason. magpie read that as an empty
// reply and asked again for ~44s before the 502, so every client that
// sent stream:false failed through magpie and worked straight at the
// relay. A translation asked its upstream streamed whatever the client
// asked; a whole reply now comes back as the stream it stands for
// (streamedWhole), which the translation's decoder reads as before.
//
// A preset vendor's and a signed-in account's or a plugin's are asked as
// before, streamed: their clients stream, and nothing reported them. So is
// a backend that turned a whole ask away for its model (stream_refused.go)
// and DashScope, whose thinking models answer only streamed. A provider
// the user set to stream off is asked whole already (AsksWhole).

// wholeAsAsked says a translation whose client asked for one body asks p
// on to for one body too.
func wholeAsAsked(p provider.Provider, to provider.Protocol) bool {
	return (to == provider.Chat || to == provider.Responses || to == provider.Anthropic) &&
		p.TakesStreamOff() && !p.AsksWhole() && !p.AsksStreamOnly() && p.VendorPreset() == "" && !dashScope(p)
}
