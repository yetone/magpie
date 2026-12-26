package provider

import (
	"strings"
	"time"

	"github.com/yetone/magpie/internal/catalog"
)

// A model its vendor has said the last day of. OpenAI ends every model of
// its text-to-speech API on 2027-01-06 and all but one of its
// speech-to-text API's on 2027-02-26 (#11242): magpie's Automatic passes
// over one from that day, and Settings › Models says the day beside one
// the user picked.
//
// The day is the one OpenAI's own list of models gives (shutdown_date,
// catalog.LiveEnds), else openAIEnds'. Both are read for OpenAI's own API
// alone: Azure OpenAI keeps its own days for the same names, and a relay
// may go on serving them.

// modelEnd is the day a vendor stops serving a model (2006-01-02, UTC),
// and the model of the same key that may take its place before then:
// one that does the same at a price no higher.
type modelEnd struct{ on, next string }

// openAIEnds are the days OpenAI's deprecations page gives for the models
// magpie's Settings pick from other than chat models, and those a page's
// call speaks with, for a list with no shutdown_date:
// https://developers.openai.com/api/docs/deprecations (read 2026-12-23).
//
// next is by https://developers.openai.com/api/docs/pricing, read the same
// day: gpt-transcribe is $0.0045 a minute, whisper-1, gpt-4o-transcribe
// and gpt-4o-transcribe-diarize $0.006, gpt-4o-mini-transcribe $0.003, so
// the last waits for its day.
var openAIEnds = map[string]modelEnd{
	"tts-1":                             {on: SpeechEndsOn},
	"tts-1-hd":                          {on: SpeechEndsOn},
	"gpt-4o-mini-tts":                   {on: SpeechEndsOn},
	"gpt-4o-mini-tts-2025-03-20":        {on: SpeechEndsOn},
	"gpt-4o-mini-tts-2025-12-15":        {on: SpeechEndsOn},
	"gpt-4o-mini-transcribe-2025-03-20": {on: "2027-01-20"},
	"gpt-image-2":                       {on: "2027-02-10"},
	"gpt-image-2-2026-04-21":            {on: "2027-02-10"},
	"whisper-1":                         {on: "2027-02-26", next: "gpt-transcribe"},
	"gpt-4o-transcribe":                 {on: "2027-02-26", next: "gpt-transcribe"},
	"gpt-4o-transcribe-diarize":         {on: "2027-02-26", next: "gpt-transcribe"},
	"gpt-4o-mini-transcribe":            {on: "2027-02-26"},
	"gpt-4o-mini-transcribe-2025-12-15": {on: "2027-02-26"},

	"gpt-4o-realtime-preview-2024-10-01":      {on: "2025-10-10"},
	"gpt-4o-realtime-preview":                 {on: "2026-05-07"},
	"gpt-4o-realtime-preview-2024-12-17":      {on: "2026-05-07"},
	"gpt-4o-realtime-preview-2025-06-03":      {on: "2026-05-07"},
	"gpt-4o-mini-realtime-preview":            {on: "2026-05-07"},
	"gpt-4o-mini-realtime-preview-2024-12-17": {on: "2026-05-07"},
	"gpt-realtime-mini-2025-10-06":            {on: "2026-07-23"},
	"gpt-realtime":                            {on: "2027-01-20"},
	"gpt-realtime-2025-08-28":                 {on: "2027-01-20"},
	"gpt-realtime-mini":                       {on: "2027-01-20"},
	"gpt-realtime-mini-2025-12-15":            {on: "2027-01-20"},
	"gpt-realtime-2":                          {on: "2027-06-01"},
}

// SpeechEndsOn is the day OpenAI's text-to-speech API is left with no
// model at all.
const SpeechEndsOn = "2027-01-06"

// endClock is the time a model's last day is judged at.
var endClock = time.Now

// EndClockForTest holds endClock at the time now gives, until restore.
func EndClockForTest(now func() time.Time) (restore func()) {
	was := endClock
	endClock = now
	return func() { endClock = was }
}

// EndToday is the day a model's end is judged by: today in UTC, wherever
// the user is, as a vendor's day is no local one.
func EndToday() string { return endClock().UTC().Format(time.DateOnly) }

// OpenAIs is whether p is asked at OpenAI's own API.
func (p *Provider) OpenAIs() bool { return OpenAIHost(HostOf(p.OpenAIBase())) }

// ModelEnds is the day (2006-01-02, UTC) p's vendor stops serving model,
// "" when none is known.
func (p *Provider) ModelEnds(model string) string {
	if !p.OpenAIs() {
		return ""
	}
	if on := catalog.LiveEnds(p.ID, model); on != "" {
		return on
	}
	return openAIEnds[strings.ToLower(model)].on
}

// ModelNext is p's model that may take model's place before its last day
// (modelEnd.next), "" for none.
func (p *Provider) ModelNext(model string) string {
	if !p.OpenAIs() {
		return ""
	}
	return openAIEnds[strings.ToLower(model)].next
}

// ModelEndedBy is whether p's vendor no longer serves model on day
// (2006-01-02): its last day has come, or the vendor answered that the
// model is retired (Retire) and hasn't listed it since. A list read after
// the answer that still has the model takes it back, unlike Retired's,
// which a chat model stays out of the lists by.
func (p *Provider) ModelEndedBy(model, day string) bool {
	if on := p.ModelEnds(model); on != "" && on <= day {
		return true
	}
	at, ok := retiredAt(p.ID, model)
	return ok && !catalog.LiveListedSince(p.ID, model, at)
}

// ModelEnded is ModelEndedBy today.
func (p *Provider) ModelEnded(model string) bool { return p.ModelEndedBy(model, EndToday()) }
