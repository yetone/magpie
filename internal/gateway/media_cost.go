package gateway

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// mediaCost is what a media call answered cost, for its record's own cost
// (usage.Record.OwnCost): an image's, a video's, a transcription's or
// speech's, by what it made or heard (provider.MediaCost, tmr11235 on X).
// nil when no price is known or a part it is priced by wasn't counted:
// then its tokens are priced as before, and a call that counted none is
// told unpriced in Usage rather than costed at 0.
func mediaCost(p provider.Provider, model string, at time.Time, use catalog.MediaUse) *float64 {
	c, ok := p.MediaCost(settings.Ref(), model, at, use)
	if !ok {
		return nil
	}
	return &c
}

// mediaRetrieval is a retrieval priced by what it made or heard: speech
// by the characters it read, a transcription by the audio's length.
type mediaRetrieval interface {
	// mediaUse is what the call used, given its answer as the client got
	// it (nil when it was passed on as it came) and the tokens read of it
	mediaUse(answer []byte, in, out int) catalog.MediaUse
}

// mediaUse is a speech call's: the characters of the text it read aloud
// (tts-1's price is by the million), and the text and audio tokens an
// answer that counts them says (gpt-4o-mini-tts's).
func (sp *speechRequest) mediaUse(_ []byte, in, out int) catalog.MediaUse {
	var u catalog.MediaUse
	var text string
	if json.Unmarshal(sp.req["input"], &text) == nil {
		u.Set(catalog.MediaPart("text", "input", catalog.UnitCharacter), float64(utf8.RuneCountInString(text)))
	}
	if in+out > 0 {
		u.Set(catalog.MediaPart("text", "input", ""), float64(in))
		u.Set(catalog.MediaPart("audio", "output", ""), float64(out))
	}
	return u
}

// mediaUse is a transcription's: the audio's length an answer says
// (whisper's usage {"type": "duration", "seconds"}, or verbose_json's
// duration, as DashScope's and Volcengine's answers are put), and the
// tokens by part one priced by them says (gpt-4o-transcribe's usage
// {"type": "tokens"}). An answer asked as text, srt or vtt says neither.
func (a *audioForm) mediaUse(b []byte, _, _ int) catalog.MediaUse {
	var u catalog.MediaUse
	var res struct {
		Duration *float64 `json:"duration"`
		Usage    struct {
			Type    string   `json:"type"`
			Seconds *float64 `json:"seconds"`
			Input   int      `json:"input_tokens"`
			Output  int      `json:"output_tokens"`
			Details *struct {
				Text  int `json:"text_tokens"`
				Audio int `json:"audio_tokens"`
			} `json:"input_token_details"`
		} `json:"usage"`
	}
	if len(b) == 0 || json.Unmarshal(b, &res) != nil {
		return u
	}
	switch {
	case res.Usage.Seconds != nil && *res.Usage.Seconds >= 0:
		u.Set(catalog.MediaPart("audio", "input", catalog.UnitSecond), *res.Usage.Seconds)
	case res.Duration != nil && *res.Duration >= 0:
		u.Set(catalog.MediaPart("audio", "input", catalog.UnitSecond), *res.Duration)
	}
	if d := res.Usage.Details; d != nil {
		u.Set(catalog.MediaPart("text", "input", ""), float64(d.Text))
		u.Set(catalog.MediaPart("audio", "input", ""), float64(d.Audio))
		u.Set(catalog.MediaPart("text", "output", ""), float64(res.Usage.Output))
	}
	return u
}

// filmUse is what a video asked for uses: the seconds it was asked to run
// (unknown when the vendor picks), at the resolution its size names (a
// WIDTHxHEIGHT by its shorter side, as Grok is asked), and the images it
// was asked from. A video is priced as it is started: it is recorded then.
func filmUse(model string, f filming) catalog.MediaUse {
	var u catalog.MediaUse
	if n, err := strconv.Atoi(f.Seconds); err == nil && n > 0 {
		u.Set(catalog.MediaPart("video", "output", catalog.UnitSecond), float64(n))
	}
	u.Set(catalog.MediaPart("video", "input", catalog.UnitSecond), 0)
	images := len(f.References)
	for _, pic := range []*picture{f.Start, f.End} {
		if pic != nil {
			images++
		}
	}
	u.Set(catalog.MediaPart("image", "input", catalog.UnitImage), float64(images))
	if u.Resolution = videoResolution(model, f.Size); u.Resolution == "" {
		u.Resolution = strings.TrimSpace(f.Size)
	}
	u.Sound = f.sound()
	return u
}

// sound is whether the caller asked for a video with sound, by the name
// the vendors give that (Ark's generate_audio, DashScope's audio,
// WorkBuddy's enable_audio), nil when it left that to the vendor.
func (f filming) sound() *bool {
	for _, k := range []string{"generate_audio", "enable_audio", "audio"} {
		v, ok := f.Extra[k]
		if ok && f.Form {
			v = formValue(k, v, nil)
		}
		if b, is := v.(bool); is {
			return &b
		}
	}
	return nil
}

// filmedAs is what a video was asked of its vendor as, where magpie fills
// in what the caller left to the model's defaults: the zero filmedAs is a
// vendor asked in the caller's words alone, which filmUse reads.
type filmedAs struct {
	seconds    int
	resolution string
	sound      bool
}

// on is u, a video as the caller asked for it, as its vendor was asked.
func (a filmedAs) on(u catalog.MediaUse) catalog.MediaUse {
	if a.seconds > 0 {
		u.Set(catalog.MediaPart("video", "output", catalog.UnitSecond), float64(a.seconds))
		u.Resolution, u.Sound = a.resolution, &a.sound
	}
	return u
}
