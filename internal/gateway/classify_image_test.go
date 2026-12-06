package gateway

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// halfClear is a w by h PNG, clear on its left half and red on its right,
// as base64.
func halfClear(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := w / 2; x < w; x++ {
			img.Set(x, y, color.NRGBA{R: 255, A: 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

// thumbImage reads a thumbnail's data URL back: a JPEG, decoded.
func thumbImage(t *testing.T, url string) image.Image {
	t.Helper()
	b64, ok := strings.CutPrefix(url, "data:image/jpeg;base64,")
	if !ok {
		t.Fatalf("not a JPEG data URL: %.60q", url)
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// The image a classifier is shown is made small as Switchyard's judge has
// it: 384 px on its long side, never made larger, a JPEG on white where it
// was clear. One that can't be read, or whose header asks for more than an
// image may hold, gives none.
func TestClassifyThumb(t *testing.T) {
	big := classifyThumb("image/png", halfClear(t, 1600, 800))
	img := thumbImage(t, big)
	if b := img.Bounds(); b.Dx() != 384 || b.Dy() != 192 {
		t.Fatalf("size %v", b)
	}
	if r, g, b, _ := img.At(40, 96).RGBA(); r>>8 < 240 || g>>8 < 240 || b>>8 < 240 {
		t.Fatalf("the clear half is not white: %d %d %d", r>>8, g>>8, b>>8)
	}
	if r, g, _, _ := img.At(340, 96).RGBA(); r>>8 < 200 || g>>8 > 60 {
		t.Fatalf("the red half: %d %d", r>>8, g>>8)
	}
	if len(big) > 40<<10 {
		t.Fatalf("%d bytes", len(big))
	}
	small := thumbImage(t, classifyThumb("image/png", halfClear(t, 120, 300)))
	if b := small.Bounds(); b.Dx() != 120 || b.Dy() != 300 {
		t.Fatalf("a small image resized: %v", b)
	}
	// a PNG header asking for 100000 by 100000 pixels, and no pixels
	bomb := halfClear(t, 2, 2)
	raw, _ := base64.StdEncoding.DecodeString(bomb)
	copy(raw[16:24], []byte{0, 1, 0x86, 0xa0, 0, 1, 0x86, 0xa0})
	binary.BigEndian.PutUint32(raw[29:33], crc32.ChecksumIEEE(raw[12:29])) // the header still reads
	if cfg, err := png.DecodeConfig(bytes.NewReader(raw)); err != nil || cfg.Width != 100000 {
		t.Fatalf("the bomb's header: %+v %v", cfg, err)
	}
	for name, data := range map[string]string{
		"not base64": "%%%",
		"not image":  base64.StdEncoding.EncodeToString([]byte("hello, world")),
		"bomb":       base64.StdEncoding.EncodeToString(raw),
		"empty":      "",
	} {
		if got := classifyThumb("image/png", data); got != "" {
			t.Errorf("%s: %.60q", name, got)
		}
	}
}

// A classifier shown the image is asked with the text and then the image,
// at low detail, and told it is shown; with none it is asked in text, told
// the image is not shown, as before.
func TestClassifyBodyShowsTheThumb(t *testing.T) {
	thumb := classifyThumb("image/png", halfClear(t, 800, 400))
	for _, c := range []struct {
		prev before
		said string
	}{
		{before{Images: 1, Thumb: thumb}, "comes with an image, shown after this text, made small"},
		{before{Images: 3, Thumb: thumb}, "comes with 3 images; the first is shown after this text, made small"},
		{before{Images: 1}, "comes with an image, not shown here"},
	} {
		for name, b := range map[string][]byte{
			"intent": classifyBody("m", "", []string{"x", "y"}, c.prev, "what's wrong here"),
			"effort": effortBody("m", "", c.prev, "what's wrong here"),
		} {
			var asked struct {
				Messages []struct {
					Role    string          `json:"role"`
					Content json.RawMessage `json:"content"`
				} `json:"messages"`
			}
			if err := json.Unmarshal(b, &asked); err != nil || len(asked.Messages) != 2 {
				t.Fatalf("%s: %v %s", name, err, b)
			}
			q := asked.Messages[1].Content
			if c.prev.Thumb == "" {
				var text string
				if json.Unmarshal(q, &text) != nil || !strings.Contains(text, c.said) {
					t.Errorf("%s, no thumb: %s", name, q)
				}
				continue
			}
			var parts []struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				ImageURL struct {
					URL    string `json:"url"`
					Detail string `json:"detail"`
				} `json:"image_url"`
			}
			if err := json.Unmarshal(q, &parts); err != nil || len(parts) != 2 {
				t.Fatalf("%s: %v %s", name, err, q)
			}
			if parts[0].Type != "text" || !strings.Contains(parts[0].Text, c.said) || !strings.Contains(parts[0].Text, "<message>\nwhat's wrong here") {
				t.Errorf("%s: text %q", name, parts[0].Text)
			}
			if parts[1].Type != "image_url" || parts[1].ImageURL.URL != thumb || parts[1].ImageURL.Detail != "low" {
				t.Errorf("%s: image %+v", name, parts[1])
			}
		}
	}
}

// The thumbnail is part of the question: an answer kept for one image is
// not reused for another with the same words.
func TestClassifyKeyCoversTheThumb(t *testing.T) {
	resetClassified(t)
	n := 0
	ask := func(_ access.Identity, _ string, intents []string, _ before, _ bool, _ string) (verdict, error) {
		n++
		return verdict{Intent: intents[0], Said: "1"}, nil
	}
	a := classifyThumb("image/png", halfClear(t, 400, 200))
	b := classifyThumb("image/png", halfClear(t, 200, 400))
	for i, c := range []struct {
		thumb  string
		asks   int
		cached bool
	}{{a, 1, false}, {a, 1, true}, {b, 2, false}, {"", 3, false}} {
		_, cached, err := classify(ask, access.Identity{}, t.Name(), []string{"x", "y"}, before{Images: 1, Thumb: c.thumb}, false, "what's wrong here")
		if err != nil || cached != c.cached || n != c.asks {
			t.Fatalf("%d: cached %v, %d asks, %v", i, cached, n, err)
		}
	}
}

// Through the gateway: a group that shows its classifier the image sends
// the first image of the user's message, made small, to a classifier that
// takes images, and never the image as the agent sent it. A classifier
// that takes none, or a group that doesn't show it (the default), is told
// how many images there are and sent none.
func TestClassifierShownTheMessagesImage(t *testing.T) {
	s, _, _, c := intented(t, provider.Rule{Use: "b/big", Intent: "a screenshot to read"})
	first, second := halfClear(t, 1200, 600), halfClear(t, 300, 900)
	body := func(words string) string {
		img := func(c string) string {
			return `{"type":"image_url","image_url":{"url":"data:image/png;base64,` + c + `"}}`
		}
		return `{"model":"group/r","messages":[{"role":"user","content":[{"type":"text","text":"` + words + `"},` + img(first) + `,` + img(second) + `]}]}`
	}
	type part struct {
		Type     string `json:"type"`
		ImageURL struct {
			URL    string `json:"url"`
			Detail string `json:"detail"`
		} `json:"image_url"`
	}
	question := func() json.RawMessage {
		t.Helper()
		var asked struct {
			Messages []struct {
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		if err := json.Unmarshal([]byte(c.last()), &asked); err != nil || len(asked.Messages) != 2 {
			t.Fatalf("asked %v %.300s", err, c.last())
		}
		return asked.Messages[1].Content
	}
	sees := func(v bool) {
		t.Helper()
		if err := provider.SetModelImage("c/cls", &v); err != nil {
			t.Fatal(err)
		}
	}
	show := func(on bool) {
		t.Helper()
		g, _, _ := provider.FindGroup("group/r")
		g.ClassifyImage = on
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
		if g, _, _ = provider.FindGroup("group/r"); g.ClassifyImage != on {
			t.Fatalf("saved %v", g.ClassifyImage)
		}
	}
	c.set("1", 0)

	// shown, to a classifier that sees
	show(true)
	sees(true)
	_, r := postOK(t, s, "s1", body("what's wrong in this screenshot"))
	if r.Rule == nil || r.Rule.Classified == nil || r.Rule.Classified.Intent != "a screenshot to read" {
		t.Fatalf("not routed by the answer: %+v", r.Rule)
	}
	var parts []part
	if err := json.Unmarshal(question(), &parts); err != nil || len(parts) != 2 || parts[1].Type != "image_url" {
		t.Fatalf("asked without the image: %v %.300s", err, question())
	}
	if want := classifyThumb("image/png", first); parts[1].ImageURL.URL != want || parts[1].ImageURL.Detail != "low" {
		t.Fatalf("not the first image made small: %.80q %q", parts[1].ImageURL.URL, parts[1].ImageURL.Detail)
	}
	if b := thumbImage(t, parts[1].ImageURL.URL).Bounds(); b.Dx() != 384 {
		t.Fatalf("size %v", b)
	}
	if last := c.last(); strings.Contains(last, first[:200]) || strings.Contains(last, second[:200]) || !strings.Contains(last, "comes with 2 images; the first is shown") {
		t.Fatalf("asked %.400s", last)
	}

	// shown, to a classifier that takes no images: the count alone
	sees(false)
	postOK(t, s, "s2", body("is this layout broken"))
	if q := question(); q[0] != '"' || strings.Contains(string(q), "base64") || !strings.Contains(string(q), "comes with 2 images, not shown here") {
		t.Fatalf("a blind classifier asked %.300s", q)
	}

	// not shown (the default), to a classifier that sees
	show(false)
	sees(true)
	postOK(t, s, "s3", body("does this chart look right"))
	if q := question(); q[0] != '"' || strings.Contains(string(q), "base64") || !strings.Contains(string(q), "comes with 2 images, not shown here") {
		t.Fatalf("a group that doesn't show it asked %.300s", q)
	}
}
