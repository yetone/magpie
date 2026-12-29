package masking

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/gwmw"
	"github.com/yetone/magpie/internal/imgmask"
	"github.com/yetone/magpie/internal/pii"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
)

// reader is an image reader that reads one email at the image's top
// left, and counts its reads.
type reader struct{ reads atomic.Int32 }

func (*reader) Name() string { return "test" }
func (r *reader) Read(*image.RGBA) ([]imgmask.Line, error) {
	r.reads.Add(1)
	return []imgmask.Line{{
		{Text: "mail", Box: image.Rect(4, 4, 40, 24)},
		{Text: "li.wei@northwind-labs.io", Box: image.Rect(48, 4, 260, 24), Space: true},
	}}, nil
}

type textReader struct{ text string }

func (*textReader) Name() string { return "test" }
func (r *textReader) Read(*image.RGBA) ([]imgmask.Line, error) {
	return []imgmask.Line{{
		{Text: r.text, Box: image.Rect(4, 4, 280, 24)},
	}}, nil
}

// whitePNG is a white 300×40 PNG, as base64.
func whitePNG(t *testing.T) string {
	t.Helper()
	m := image.NewRGBA(image.Rect(0, 0, 300, 40))
	draw.Draw(m, m.Rect, image.White, image.Point{}, draw.Src)
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

// imageBody is a request with an Anthropic image, the same image again
// as an OpenAI data: URL, and a text with nothing in it.
func imageBody(data string) []byte {
	return []byte(`{"messages":[{"role":"user","content":[` +
		`{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + data + `"}},` +
		`{"type":"image_url","image_url":{"url":"data:image/png;base64,` + data + `"}},` +
		`{"type":"text","text":"what does this say?"}]}]}`)
}

func imageSettings(t *testing.T, st settings.Settings) {
	t.Helper()
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	st.Redact, st.RedactPersonal, st.RedactModelOff = true, true, true
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
}

// rigentei on X: masking was for text only, and an image went as it
// was. Now the values in an image's text are covered in it, in each
// place a protocol carries one, and told as masked in an image; an image
// sent twice is read once.
func TestImagesAreMasked(t *testing.T) {
	imageSettings(t, settings.Settings{})
	r := &reader{}
	t.Cleanup(imgmask.SetEngine(r))
	data := whitePNG(t)
	body := imageBody(data)
	out, hits := Masker{}.JSONHits(body)
	if strings.Contains(string(out), data) {
		t.Fatal("an image went as it came")
	}
	if !strings.Contains(string(out), "what does this say?") {
		t.Errorf("the text changed: %s", out)
	}
	var mail int
	for _, h := range hits {
		if h.Kind == "EMAIL" && h.Image && h.Action != gwmw.Unread {
			mail++
		}
	}
	if mail != 2 {
		t.Errorf("hits %+v", hits)
	}
	if n := r.reads.Load(); n != 1 {
		t.Errorf("one image read %d times", n)
	}
	if _, n := (Masker{}).JSON(body); n != 2 {
		t.Errorf("JSON counted %d masked", n)
	}
}

// With no reader on the computer an image goes as written and is told as
// unread, never as masked; with the strict choice the request is held
// back instead; with images turned off it goes as before, untold.
func TestUnreadImages(t *testing.T) {
	data := whitePNG(t)
	body := imageBody(data)
	t.Run("told", func(t *testing.T) {
		imageSettings(t, settings.Settings{})
		t.Cleanup(imgmask.SetEngine(nil))
		out, hits := Masker{}.JSONHits(body)
		if string(out) != string(body) {
			t.Errorf("the body changed: %s", out)
		}
		if len(hits) != 2 || hits[0].Action != gwmw.Unread || !hits[0].Image || hits[0].Kind != "IMAGE" {
			t.Errorf("hits %+v", hits)
		}
		if _, n := (Masker{}).JSON(body); n != 0 {
			t.Errorf("an unread image counted %d masked", n)
		}
	})
	t.Run("strict", func(t *testing.T) {
		imageSettings(t, settings.Settings{RedactImagesStrict: true})
		t.Cleanup(imgmask.SetEngine(nil))
		err := func() (err error) {
			defer func() {
				if p := recover(); p != nil {
					err = fmt.Errorf("%v", p)
				}
			}()
			Masker{}.JSONHits(body)
			return nil
		}()
		if err == nil || !strings.Contains(err.Error(), "image") {
			t.Errorf("held back: %v", err)
		}
		// a request with no image goes
		if _, hits := (Masker{}).JSONHits([]byte(`{"messages":[{"role":"user","content":"hi"}]}`)); len(hits) != 0 {
			t.Errorf("hits %+v", hits)
		}
	})
	t.Run("off", func(t *testing.T) {
		imageSettings(t, settings.Settings{RedactImagesOff: true, RedactImagesStrict: true})
		r := &reader{}
		t.Cleanup(imgmask.SetEngine(r))
		out, hits := Masker{}.JSONHits(body)
		if string(out) != string(body) || len(hits) != 0 || r.reads.Load() != 0 {
			t.Errorf("off: changed %v, hits %+v, reads %d", string(out) != string(body), hits, r.reads.Load())
		}
	})
}

// A value the user set to warn of in an image is told, and the image
// goes as it came.
func TestImageValueWarnedOf(t *testing.T) {
	imageSettings(t, settings.Settings{RedactActions: map[string]string{"EMAIL": "warn"}})
	t.Cleanup(imgmask.SetEngine(&reader{}))
	data := whitePNG(t)
	body := imageBody(data)
	out, hits := Masker{}.JSONHits(body)
	if string(out) != string(body) || len(hits) != 2 || hits[0].Action != "warn" || !hits[0].Image {
		t.Errorf("changed %v, hits %+v", string(out) != string(body), hits)
	}
}

// A rule pack runs on OCR text in images, as it does on text.
func TestImageRunsRulePacks(t *testing.T) {
	const value = "USCC1234567890AB"
	imageSettings(t, settings.Settings{})
	t.Setenv(fakeRuleVar, "1")
	t.Setenv(fakeRuleValue, value)
	t.Setenv(fakeRuleLabel, "USCC")
	dir := rulePackFixture(t, "rules-image-test")
	writePluginState(t, []plugin.Entry{{Spec: dir}})
	t.Cleanup(func() {
		os.Remove(plugin.ListPath())
		pii.RulePacks()
	})
	t.Cleanup(imgmask.SetEngine(&textReader{text: "ID " + value}))

	data := whitePNG(t)
	out, hits := Masker{}.JSONHits(imageBody(data))
	if strings.Contains(string(out), data) {
		t.Fatal("the rule pack's value in the image was not covered")
	}
	var found bool
	for _, h := range hits {
		if h.Kind == "USCC" && h.By == "plugin" && h.Image && h.Action != gwmw.Unread {
			found = true
		}
	}
	if !found {
		t.Fatalf("image hits %+v, want a plugin USCC", hits)
	}
}

// A rule pack panic in an image worker is returned to the request
// goroutine, where the gateway's existing fail-closed recovery handles it
// instead of the worker panicking and ending the process.
func TestImageRulePanicReturnsToRequest(t *testing.T) {
	const cat = "plugin:test:uscc"
	o := redact.Options{
		Personal: true, Kinds: map[string]bool{cat: true},
		PluginKinds: []redact.PluginKind{{Kind: "USCC", Cat: cat}},
		ExtraModels: []redact.PluginModel{{
			Kinds: map[string]redact.PluginKind{"USCC": {Kind: "USCC", Cat: cat}},
			Model: func([]string) [][]redact.Found { panic("rule pack failed") },
		}},
	}
	t.Cleanup(imgmask.SetEngine(&textReader{text: "USCC1234567890AB"}))
	var hits []gwmw.Hit
	var recovered any
	func() {
		defer func() { recovered = recover() }()
		images(t.Context(), imageBody(whitePNG(t)), o, settings.Settings{}, &hits)
	}()
	if recovered == nil || !strings.Contains(fmt.Sprint(recovered), "rule pack failed") {
		t.Fatalf("image worker panic reached caller as %v", recovered)
	}
}
