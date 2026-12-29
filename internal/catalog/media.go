package catalog

// A model that draws, films, speaks or listens is priced by what it makes
// or hears, not by the token alone: OpenAI's whisper-1 by the minute of
// audio, tts-1 by the million characters read, xAI's grok-imagine-image by
// the image and grok-imagine-video by the second, gpt-image-2 by its text
// and image tokens. models.dev's v1 catalog has none of these prices (no
// whisper-1, tts-1 or gpt-image at OpenAI; xAI's media models with none),
// so those calls were counted at no cost at all (tmr11235 on X). Its v2
// catalog prices each part of a call by its unit, and Sync keeps those
// models beside the embedding and decision ones (v2models.go). They are
// read into prices of their own here and never added to the lists of
// models: the gateway serves them on their own routes.

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"time"
)

// v2MediaKinds are the kinds of model v2 prices by what they make or hear,
// as its type names them: the gateway's images, videos, transcriptions
// and speech.
var v2MediaKinds = []string{"image", "video", "transcription", "speech"}

// Units a part of a call is measured in (MediaUse): a million tokens is
// a part named without one.
const (
	UnitToken     = ""
	UnitImage     = "image"
	UnitSecond    = "second"
	UnitCharacter = "character"
)

// MediaPart names a part of a call as v2 prices it: the modality, its
// direction and the unit, "image.output:image" or "text.input" (tokens).
func MediaPart(modality, dir, unit string) string {
	k := modality + "." + dir
	if unit != "" {
		k += ":" + unit
	}
	return k
}

// MediaUse is what a call made or heard, by part (MediaPart): its images,
// seconds, characters or tokens, each as counted; and the resolution it
// was asked at and whether a video was asked with sound (nil when that
// isn't known), for a price that differs by them. A part the gateway
// couldn't count is left out, and a price that needs it is unknown.
type MediaUse struct {
	Of         map[string]float64
	Resolution string
	Sound      *bool
}

// Set counts n of a part.
func (u *MediaUse) Set(part string, n float64) {
	if u.Of == nil {
		u.Of = map[string]float64{}
	}
	u.Of[part] = n
}

// MediaPrice is a media model's price, part by part.
type MediaPrice struct {
	parts []mediaPart
}

type mediaPart struct {
	key   string  // MediaPart
	price float64 // USD a unit; a million of them for tokens and characters
	// the prices that differ by how the call was asked, in v2's order
	cases []mediaCase
}

// mediaCase is a part's price for a call asked at a resolution, with or
// without sound, or both: "" and nil are what it isn't about.
type mediaCase struct {
	res   string // in lower case ("720p", "2k")
	sound *bool  // v2's generate_audio
	price float64
}

// at is x's price for a call asked at res, with sound or without (nil: not
// known): the case that says the most of the call, of two that say as much
// the later one (Kling 3.0's 4K is one price, with its sound or without),
// else x's own. A case about what isn't known of the call is passed over.
func (x mediaPart) at(res string, sound *bool) float64 {
	price, most := x.price, 0
	for _, c := range x.cases {
		says := 0
		if c.res != "" {
			if c.res != res {
				continue
			}
			says++
		}
		if c.sound != nil {
			if sound == nil || *sound != *c.sound {
				continue
			}
			says++
		}
		if says >= most {
			price, most = c.price, says
		}
	}
	return price
}

// perUnit is how many of a unit a part's price is given for.
func perUnit(key string) float64 {
	if !strings.Contains(key, ":") || strings.HasSuffix(key, ":"+UnitCharacter) {
		return 1e6
	}
	return 1
}

// Cost is what a call costs: each part it is priced by at what it used.
// False when a part with a price wasn't counted, or is measured in a unit
// the gateway never counts (a megapixel), so the call is told unpriced
// rather than costed at less than it was. A part priced at nothing is
// free whatever was used.
func (p MediaPrice) Cost(use MediaUse) (float64, bool) {
	if len(p.parts) == 0 {
		return 0, false
	}
	res := strings.ToLower(strings.TrimSpace(use.Resolution))
	total := 0.0
	for _, x := range p.parts {
		price := x.at(res, use.Sound)
		n, counted := use.Of[x.key]
		if !counted {
			if price == 0 && len(x.cases) == 0 {
				continue
			}
			return 0, false
		}
		total += n * price / perUnit(x.key)
	}
	return total, true
}

// chiefParts are the parts a media model is chiefly billed by, the first
// one it has its own: an image or a video by what it makes, a
// transcription by the audio it hears, speech by the text it reads, else by
// the audio it makes. A price of the prompt beside it is small.
var chiefParts = []string{
	MediaPart("image", "output", UnitImage), MediaPart("image", "output", "megapixel"), MediaPart("image", "output", UnitToken),
	MediaPart("video", "output", UnitSecond), MediaPart("video", "output", UnitToken),
	MediaPart("audio", "input", UnitSecond), MediaPart("audio", "input", UnitToken),
	MediaPart("text", "input", UnitCharacter),
	MediaPart("audio", "output", UnitSecond), MediaPart("audio", "output", UnitToken),
	MediaPart("text", "input", UnitToken),
}

// Chief is the part of p a call is chiefly billed by (chiefParts) and its
// price: USD a unit, a million of them for tokens and characters, at no
// resolution named. False when it is priced by none of those.
func (p MediaPrice) Chief() (part string, price float64, ok bool) {
	for _, k := range chiefParts {
		for _, x := range p.parts {
			if x.key == k {
				return k, x.price, true
			}
		}
	}
	return "", 0, false
}

// mediaPriceOf is a v2 media model's price, false when it has none: no
// cost at all, or a part without a price.
func mediaPriceOf(m v2Model) (MediaPrice, bool) {
	if m.Cost == nil || len(m.Cost.all) == 0 {
		return MediaPrice{}, false
	}
	var p MediaPrice
	for modality, io := range m.Cost.all {
		for dir, part := range map[string]*v2Part{"input": io.Input, "output": io.Output} {
			if part == nil {
				continue
			}
			if part.Price == nil || *part.Price < 0 {
				return MediaPrice{}, false
			}
			unit, scale := part.Unit, 1.0
			if unit == "minute" {
				unit, scale = UnitSecond, 1.0/60
			}
			x := mediaPart{key: MediaPart(modality, dir, unit), price: *part.Price * scale}
			for _, o := range part.Overrides {
				if c, ok := o.mediaCase(); ok && o.Price != nil && *o.Price >= 0 {
					c.price = *o.Price * scale
					x.cases = append(x.cases, c)
				}
			}
			p.parts = append(p.parts, x)
		}
	}
	return p, true
}

// mediaCase is the resolution an override holds at, and whether with sound
// or without, when it is about nothing else: one about more (Kling's
// motion-control mode, a length) is no price of a call that isn't known to
// be so.
func (o v2Override) mediaCase() (mediaCase, bool) {
	var c mediaCase
	for k, raw := range o.When {
		switch k {
		case "resolution":
			var is struct {
				Equals string `json:"equals"`
			}
			if json.Unmarshal(raw, &is) != nil || is.Equals == "" {
				return mediaCase{}, false
			}
			c.res = strings.ToLower(is.Equals)
		case "generate_audio":
			var is struct {
				Equals *bool `json:"equals"`
			}
			if json.Unmarshal(raw, &is) != nil || is.Equals == nil {
				return mediaCase{}, false
			}
			c.sound = is.Equals
		default:
			return mediaCase{}, false
		}
	}
	return c, len(o.When) > 0
}

// mediaIndex is the media models' prices by provider and id, and the
// maker's own id of each (canonical_id, "openai/whisper-large-v3"), by the
// id hosts list it under.
type mediaIndex struct {
	prices map[string]map[string]MediaPrice
	makers map[string]string // a bare id in lower case → maker/model
}

// mediaOf is v2's media models' prices.
func mediaOf(v2 map[string]v2Provider) mediaIndex {
	idx := mediaIndex{prices: map[string]map[string]MediaPrice{}, makers: map[string]string{}}
	for pid, p := range v2 {
		for id, m := range p.Models {
			if !isMediaKind(m.Type) {
				continue
			}
			if c := strings.TrimSpace(m.Canonical); strings.Contains(c, "/") {
				if _, ok := idx.makers[strings.ToLower(bareID(id))]; !ok {
					idx.makers[strings.ToLower(bareID(id))] = c
				}
			}
			pr, ok := mediaPriceOf(m)
			if !ok {
				continue
			}
			if idx.prices[pid] == nil {
				idx.prices[pid] = map[string]MediaPrice{}
			}
			idx.prices[pid][id] = pr
		}
	}
	return idx
}

func isMediaKind(t string) bool {
	for _, k := range v2MediaKinds {
		if t == k {
			return true
		}
	}
	return false
}

// MediaPricedBy is the price of a media model (an image, video, speech
// or transcription one) at the first of providers (models.dev ids) that
// prices it, by its own id, then its id without a path or case; else its
// maker's own price (the provider canonical_id names: Groq's
// whisper-large-v3 is OpenAI's). False when none prices it.
func MediaPricedBy(providers []string, id string) (MediaPrice, bool) {
	idx := load().media
	if pr, ok := idx.at(providers, id); ok {
		return pr, true
	}
	c := idx.makers[strings.ToLower(bareID(id))]
	if maker, model, ok := strings.Cut(c, "/"); ok {
		return idx.at([]string{maker}, model)
	}
	return MediaPrice{}, false
}

func (idx mediaIndex) at(providers []string, id string) (MediaPrice, bool) {
	for _, pid := range providers {
		if pr, ok := idx.prices[pid][id]; ok {
			return pr, true
		}
	}
	b := strings.ToLower(bareID(id))
	for _, pid := range providers {
		for mid, pr := range idx.prices[pid] {
			if strings.ToLower(bareID(mid)) == b {
				return pr, true
			}
		}
	}
	return MediaPrice{}, false
}

// v2Media is whether the v2 file kept has the media models, so a file
// kept before magpie read them is fetched again at once (v2Missing). It
// is read once a change of the file.
var v2Media struct {
	sync.Mutex
	mod  time.Time
	size int64
	has  bool
}

func v2HasMedia(st os.FileInfo) bool {
	v2Media.Lock()
	defer v2Media.Unlock()
	if st.ModTime().Equal(v2Media.mod) && st.Size() == v2Media.size {
		return v2Media.has
	}
	b, err := os.ReadFile(V2Path())
	if err != nil {
		return true // unknown: the next day's Sync fetches it
	}
	v2Media.mod, v2Media.size = st.ModTime(), st.Size()
	v2Media.has = bytes.Contains(b, []byte(`"type":"transcription"`)) || bytes.Contains(b, []byte(`"type": "transcription"`))
	return v2Media.has
}
