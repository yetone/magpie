package redact

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// pngHead is the start of a PNG, as base64 (its signature and IHDR).
var pngHead = base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x10"))

// Each protocol's place for an image is found, in body order; one under a sealed part (a Gemini part with its thought
// signature) is left out, and a "data" that is no image's (a document's,
// a tool's argument named data) is not one.
func TestImagesInEachProtocol(t *testing.T) {
	url := "data:image/png;base64," + pngHead
	body := `{"messages":[` +
		// OpenAI chat
		`{"role":"user","content":[{"type":"image_url","image_url":{"url":"` + url + `"}}]},` +
		// Anthropic, an image and a PDF
		`{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/jpeg","data":"` + pngHead + `"}},` +
		`{"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"JVBERi0xLjQ="}}]},` +
		// a tool's argument named data, and a media_type that isn't beside one
		`{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"W","input":{"data":"` + pngHead + `","kind":"image/png"}}]}],` +
		// Responses
		`"input":[{"role":"user","content":[{"type":"input_image","image_url":"` + url + `"}]}],` +
		// Gemini, one part sealed
		`"contents":[{"parts":[{"inlineData":{"mimeType":"image/webp","data":"` + pngHead + `"}},` +
		`{"inline_data":{"mime_type":"image/png","data":"` + pngHead + `"},"thoughtSignature":"c2ln"}]}]}`
	if !json.Valid([]byte(body)) {
		t.Fatal("the fixture isn't JSON")
	}
	var got []string
	for _, im := range Images([]byte(body)) {
		got = append(got, fmt.Sprintf("%d %s", im.str[0], im.Type))
		if im.Data != pngHead {
			t.Errorf("the image at %d: data %q", im.str[0], im.Data)
		}
	}
	// where each one's string starts: the last byte of the text before it
	at := func(before string) int {
		if strings.Count(body, before) != 1 {
			t.Fatalf("%q isn't in the fixture once", before)
		}
		return strings.Index(body, before) + len(before) - 1
	}
	want := []string{
		fmt.Sprintf("%d image/png", at(`"image_url":{"url":"`)),
		fmt.Sprintf("%d image/jpeg", at(`"image/jpeg","data":"`)),
		fmt.Sprintf("%d image/png", at(`"image_url":"`)),
		fmt.Sprintf("%d image/webp", at(`"image/webp","data":"`)),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("images:\n got %q\nwant %q", got, want)
	}
}

// WithImages writes back only what changed: a data: URL's new type and
// data, an object's data and its media type beside it; the rest of the
// body is byte for byte as it came, and escapes in a string are written
// as JSON.
func TestWithImagesWritesOnlyTheChange(t *testing.T) {
	body := `{"a":{"url":"data:image/webp;base64,` + pngHead + `"} , "b":{"media_type":"image\/webp","data":"` + pngHead + `"},"c":{"mimeType":"image/png","data":"` + pngHead + `"},"text":"keep  me"}`
	imgs := Images([]byte(body))
	if len(imgs) != 3 {
		t.Fatalf("found %d images", len(imgs))
	}
	if same := WithImages([]byte(body), imgs); string(same) != body {
		t.Errorf("nothing changed, but the body did:\n%s", same)
	}
	imgs[0].Type, imgs[0].Data = "image/png", "QUJD"
	imgs[1].Type, imgs[1].Data = "image/png", "REVG"
	out := WithImages([]byte(body), imgs)
	want := `{"a":{"url":"data:image/png;base64,QUJD"} , "b":{"media_type":"image/png","data":"REVG"},"c":{"mimeType":"image/png","data":"` + pngHead + `"},"text":"keep  me"}`
	if string(out) != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
}

// A data: URL's parameters before base64 are kept when only its data
// changes.
func TestWithImagesKeepsAURLsParameters(t *testing.T) {
	body := `{"u":"data:image/png;name=shot.png;base64,` + pngHead + `"}`
	imgs := Images([]byte(body))
	if len(imgs) != 1 || imgs[0].Type != "image/png" {
		t.Fatalf("images %+v", imgs)
	}
	imgs[0].Data = "QUJD"
	if out := string(WithImages([]byte(body), imgs)); out != `{"u":"data:image/png;name=shot.png;base64,QUJD"}` {
		t.Errorf("got %s", out)
	}
}

// Text with no image in it, or that isn't JSON, has none, and a data:
// URL that isn't base64 isn't one.
func TestImagesNone(t *testing.T) {
	for _, b := range []string{
		`{"messages":[{"role":"user","content":"see image/png"}]}`,
		`not json image/png`,
		`{"u":"data:image/svg+xml;utf8,<svg/>"}`,
		`{"u":"data:text/plain;base64,` + pngHead + `"}`,
		`{"x":{"media_type":"text/plain","data":"` + pngHead + `"}}`,
	} {
		if got := Images([]byte(b)); len(got) != 0 {
			t.Errorf("%s: %+v", b, got)
		}
	}
}

func TestImageFormat(t *testing.T) {
	enc := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	for data, want := range map[string]string{
		pngHead:                             "png",
		enc("\xff\xd8\xff\xe0\x00\x10JFIF"): "jpeg",
		enc("GIF89a\x01\x00\x01\x00"):       "gif",
		enc("RIFF\x00\x00\x00\x00WEBPVP8 "): "webp",
		enc("%PDF-1.4"):                     "",
		"":                                  "",
		"!!!":                               "",
		// a line break after every character
		strings.Join(strings.SplitAfterN(pngHead, "", -1), "\n"): "png",
	} {
		if got := ImageFormat(data); got != want {
			t.Errorf("ImageFormat(%.20q) = %q, want %q", data, got, want)
		}
	}
}

// Places are where in a text each value masking would mask is, with the
// hit it would tell, and nothing of them is remembered as a placeholder
// the answer could put back.
func TestPlaces(t *testing.T) {
	text := "mail zoe.lin@kelvarn.io\nkey sk-proj-Da7aPr3f1xQm9Wt4Ry2Lk8Vn ok"
	ps := Places(text, Options{Secrets: true, Personal: true})
	got := map[string]string{}
	for _, p := range ps {
		got[p.Hit.Kind] = text[p.Start:p.End]
		if p.Hit.Placeholder == "" {
			t.Errorf("%s: no placeholder", p.Hit.Kind)
		}
		if v, ok := Value(p.Hit.Placeholder); ok {
			t.Errorf("%s's placeholder was remembered as %q", p.Hit.Kind, v)
		}
	}
	if got["EMAIL"] != "zoe.lin@kelvarn.io" || got["API_KEY"] != "sk-proj-Da7aPr3f1xQm9Wt4Ry2Lk8Vn" {
		t.Errorf("places %q", got)
	}
	// warned of: told, at its place
	ps = Places(text, Options{Personal: true, Actions: map[string]string{"EMAIL": Warn}})
	if len(ps) != 1 || ps[0].Hit.Action != Warn || text[ps[0].Start:ps[0].End] != "zoe.lin@kelvarn.io" {
		t.Errorf("warned: %+v", ps)
	}
}

// Text read from an image runs the started rule packs, while the local
// model is still left out. Drawn remembers the values for Restore; Places
// does not.
func TestDrawnRunsRulePacksWithoutLocalModel(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	const value = "USCC1234567890AB"
	const cat = "plugin:test:uscc"
	modelCalls := 0
	o := Options{
		Personal: true, Kinds: map[string]bool{cat: true},
		PluginKinds: []PluginKind{{Kind: "USCC", Cat: cat}},
		Model: func(texts []string) [][]Found {
			modelCalls++
			return make([][]Found, len(texts))
		},
		ExtraModels: []PluginModel{pluginFinds("USCC", "USCC", cat, value, 0.9, nil)},
	}
	ps := Drawn("id "+value, o)
	if modelCalls != 0 {
		t.Fatalf("the local model was asked for image text %d times", modelCalls)
	}
	if len(ps) != 1 || ps[0].Hit.Kind != "USCC" || ps[0].Hit.By != ByPlugin || ps[0].Hit.Action != "" {
		t.Fatalf("Drawn places %+v", ps)
	}
	if got, ok := Value(ps[0].Hit.Placeholder); !ok || got != value {
		t.Fatalf("Drawn did not remember %q behind %q: %q, %v", value, ps[0].Hit.Placeholder, got, ok)
	}

	Forget()
	ps = Places("again "+value, o)
	if modelCalls != 0 || len(ps) != 1 || ps[0].Hit.Kind != "USCC" || ps[0].Hit.By != ByPlugin {
		t.Fatalf("Places %+v, model calls %d", ps, modelCalls)
	}
	if got, ok := Value(ps[0].Hit.Placeholder); ok {
		t.Fatalf("Places remembered %q as %q", ps[0].Hit.Placeholder, got)
	}
}
