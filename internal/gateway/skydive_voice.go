package gateway

// The voice of a session another model works. ChatGPT's own takes the sound
// itself; any other model takes words. The client sends the same sound
// either way, over the same connection, and the gateway has it written
// down: cut where the user pauses (package ear), each piece goes to the
// speech-to-text model that a request naming none is served by (Settings ›
// Models › Speech). It is a request of the client's own, as each step is, so
// its key's limits hold it and it has its row in Usage. The words then go
// where typed ones do, and are masked as those are.
//
// With no such model, or none the key may use, the answer takes no sound
// (a=inactive), which tells the client that nobody would hear it.
//
// Of the sound nothing is kept. Of a refusal the record has only the code.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"sync"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/jsonread"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/skydive/ear"
	"github.com/yetone/magpie/internal/skydive/turn"
)

// skydiveHears is whether what is said in a session of r's can be written
// down for it. Each piece is held to the same and more.
func skydiveHears(r *http.Request) bool {
	id, ok := audioModel(catalog.ServesTranscription)
	if !ok {
		return false
	}
	p, model, ok := resolveServed(id)
	if !ok {
		return false
	}
	who, held := keyHolds(r)
	if g, ms, is := provider.FindGroup(id); is {
		return groupGiven(r, who, held, g, ms)
	}
	return (!held || modelAllowed(who, p, model)) && !access.Caller(r.Context()).Bars(p.ID)
}

// voice is what the bridge gives the client's sound to, nil when nothing
// here can write it down.
func (t *skydiveSession) voice() func(seq uint16, at uint32, opus []byte) {
	if !skydiveHears(t.r) {
		return nil
	}
	// made once something is said: many a session is only typed to
	made := sync.OnceValue(func() *ear.Ear {
		e, err := ear.New(ear.Options{Context: t.ctx, Words: t.words, Heard: t.heard, Failed: t.unheard})
		if err != nil {
			go func() {
				defer contained("what is said to Skydive")
				t.unheard(err)
			}()
			return nil
		}
		return e // it ends with t.ctx
	})
	return func(seq uint16, at uint32, opus []byte) {
		if e := made(); e != nil {
			e.Packet(seq, at, opus)
		}
	}
}

// wordsIn asks what is said in a WAV file, in a language or, with "", in the
// one it is heard to be in (skydive_speech.go).
func (t *skydiveSession) wordsIn(ctx context.Context, wav []byte, language string) (string, error) {
	if code, why := skydiveMay(t.r, true); why != "" {
		return "", skydiveSaid{code, why}
	}
	var form bytes.Buffer
	mw := multipart.NewWriter(&form)
	mw.WriteField("response_format", "json")
	if language != "" {
		mw.WriteField("language", language)
	}
	part, _ := mw.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="file"; filename="speech.wav"`}, "Content-Type": {"audio/wav"}})
	part.Write(wav)
	mw.Close()
	w := httptest.NewRecorder()
	t.from.via.ServeHTTP(w, t.request(ctx, "/v1/audio/transcriptions", mw.FormDataContentType(), form.Bytes()))
	if err := context.Cause(ctx); err != nil {
		return "", err
	}
	body := w.Body.Bytes()
	if e := gjson.GetBytes(body, "error"); w.Code >= 300 || e.Exists() {
		said := e.Get("message").Str
		if said == "" {
			said = strings.TrimSpace(fmt.Sprintf("the transcription model answered %d %s", w.Code, http.StatusText(w.Code)))
		}
		return "", skydiveSaid{fmt.Sprint("HTTP ", w.Code), said}
	}
	text := gjson.GetBytes(body, "text")
	if !jsonread.ValidBytes(body) || text.Type != gjson.String {
		return "", errors.New("the transcription model answered with what magpie can't read")
	}
	return text.Str, nil
}

// heard has the model told what the user said, as if they had typed it, and
// the client what was understood.
func (t *skydiveSession) heard(text string) {
	<-t.ready
	text = skydiveCut(text)
	b, _ := json.Marshal(map[string]any{"type": "input.text.append", "text": text, "source": turn.Spoken})
	t.notes.up(b)
	t.driver.Hear(b)
	b, _ = json.Marshal(map[string]any{"type": turn.HeardEvent, "text": text})
	_ = t.tell(b)
}

// unheard tells the client why what was said reaches no one. The session
// goes on: the user can type.
func (t *skydiveSession) unheard(err error) {
	<-t.ready
	why := "failed"
	if said := (skydiveSaid{}); errors.As(err, &said) {
		why = said.code
	}
	t.notes.say("what was said wasn't written down: " + why)
	SkydiveRecord.Add("gateway: what was said wasn't written down: %s", why)
	b, _ := json.Marshal(map[string]any{"type": turn.UnheardEvent, "message": skydiveCut(err.Error())})
	_ = t.tell(b)
}
