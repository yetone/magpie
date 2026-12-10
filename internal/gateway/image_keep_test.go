package gateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"hash/maphash"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
)

// dsBigPNG is a picture's base64 of about n bytes, unlike any other of
// the same n by its tag.
func dsBigPNG(n int, tag string) string {
	raw := make([]byte, n/4*3)
	copy(raw, "\x89PNG\r\n\x1a\n"+tag)
	for i := 8 + len(tag); i < len(raw); i++ {
		raw[i] = byte(i * 7)
	}
	return base64.StdEncoding.EncodeToString(raw)
}

// A conversation of pictures sent to DeepSeek by file id (#5407) grows
// past what the views keep of a body; its pictures and text still show
// in the Routing card, from memory and from the archive, and its turns
// on the Sessions page (matrix0487 on Discord).
func TestFileIDConversationStillShows(t *testing.T) {
	for _, api := range []string{"chat", "responses", "anthropic"} {
		t.Run(api, func(t *testing.T) {
			s, u := dsSetup(t)
			if err := sessions.SetGatewayRecording(true, false); err != nil {
				t.Fatal(err)
			}
			// three pictures, the body over promptBodyMax: within what
			// DeepSeek takes by file id, not inline
			imgs := []string{dsBigPNG(12<<20, "a"), dsBigPNG(12<<20, "b"), dsBigPNG(12<<20, "c")}
			path, upPath, body := dsBody(api, "deepseek/deepseek-flash", imgs[0])
			_, _, one := dsBody(api, "deepseek/deepseek-flash", "IMG")
			for _, im := range imgs[1:] {
				// the same turn with the next picture too
				body = strings.Replace(body, `"what is it"}`, `"what is it"}`+between(one, im), 1)
			}
			if len(body) <= promptBodyMax || len(body) <= conversationBodyMax {
				t.Fatalf("body only %d", len(body))
			}
			rec := httptest.NewRecorder()
			req := httptest.NewRequest("POST", path, strings.NewReader(body))
			req.Header.Set(SessionHeader, "pics-1")
			req.Header.Set("User-Agent", "opencode/1.0")
			s.Handler().ServeHTTP(rec, req)
			if rec.Code != 200 {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			if got := u.last(upPath); strings.Contains(got, imgs[1][:64]) || !strings.Contains(got, "file") {
				t.Fatalf("not sent by file id: %.300s", got)
			}
			rs := s.Trace(context.Background(), 0, 0).Routes
			if len(rs) == 0 {
				t.Fatal("no route")
			}
			id := rs[0].ID
			var pt PromptText
			for range 200 { // the prompt is read beside the request
				var ok bool
				if pt, ok = s.PromptText(id, PartFiles, true); ok {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			picturesDrawn(t, "memory", pt, imgs)
			chat, ok := s.PromptText(id, PartChat, true)
			if b, _ := json.Marshal(chat); !ok || !strings.Contains(string(b), "what is it") {
				t.Errorf("memory: no text: %v %.300s", ok, b)
			}
			from := map[string]provider.Protocol{"chat": provider.Chat, "responses": provider.Responses, "anthropic": provider.Anthropic}[api]
			arch, ok := ArchivedPromptText(from, []byte(body), id+1000, PartFiles, true, 0)
			if !ok {
				t.Fatal("archive: not read")
			}
			picturesDrawn(t, "archive", arch, imgs)
			tr, err := sessions.GatewayTranscript("opencode", "pics-1")
			if err != nil {
				t.Fatal(err)
			}
			b, _ := json.Marshal(tr)
			if !strings.Contains(string(b), "what is it") || strings.Count(string(b), "[image]") != 3 || strings.Contains(string(b), imgs[0][:64]) {
				t.Errorf("sessions: %.600s", b)
			}
		})
	}
}

// between is what one's single turn holds after its text: the picture's
// block, put in again with im, comma first.
func between(one, im string) string {
	_, rest, _ := strings.Cut(one, `"what is it"}`)
	block, _, _ := strings.Cut(rest, `]}]`)
	return strings.Replace(block, "IMG", im, 1)
}

func picturesDrawn(t *testing.T, from string, pt PromptText, imgs []string) {
	t.Helper()
	var srcs []string
	for _, it := range pt.Items {
		for _, pc := range it.Pieces {
			if pc.Src != "" {
				srcs = append(srcs, pc.Src)
			}
		}
	}
	if len(srcs) != len(imgs) {
		t.Fatalf("%s: %d pictures drawn, want %d", from, len(srcs), len(imgs))
	}
	for _, im := range imgs {
		found := false
		for _, s := range srcs {
			found = found || s == "data:image/png;base64,"+im
		}
		if !found {
			t.Errorf("%s: picture %.20s… not drawn", from, im[8:])
		}
	}
}

// leanImages swaps only a picture's base64, and keeps a body without one
// as it is.
func TestLeanImages(t *testing.T) {
	big := dsBigPNG(4<<10, "x")
	plain := `{"messages":[{"role":"user","content":"` + strings.Repeat("hello ", 400) + `"}]}`
	if got, kept := leanImages([]byte(plain), true); string(got) != plain || kept != nil {
		t.Errorf("plain changed, or %v kept", kept)
	}
	sig := strings.Repeat("QUJD", 600) // base64, not a picture
	esc := `data:image/png;base64,` + big[:20] + `\/` + big[22:]
	in := `{"a":"data:image/png;base64,` + big + `","b":{"type":"base64","data":"` + big + `"},"s":"` + sig + `","e":"` + esc + `","small":"data:image/png;base64,iVBORw0KGgo="}`
	lean, kept := leanImages([]byte(in), true)
	defer letGoImages(kept)
	got := string(lean)
	if len(kept) != 2 || kept[0] != kept[1] {
		t.Errorf("held %v, want the one picture twice", kept)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(got), &v); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	a, _ := v["a"].(string)
	ref, ok := strings.CutPrefix(a, "data:image/png;base64,"+imageRef)
	if !ok {
		t.Fatalf("a: %.80s", a)
	}
	if b64, ok := keptImageOf(ref); !ok || b64 != big {
		t.Errorf("a not kept")
	}
	if d := v["b"].(map[string]any)["data"]; d != imageRef+ref {
		t.Errorf("b: %.80v, want the same ref", d)
	}
	if v["s"] != sig || v["e"] != strings.ReplaceAll(esc, `\/`, "/") || v["small"] != "data:image/png;base64,iVBORw0KGgo=" {
		t.Errorf("swapped what isn't a picture's base64: %.300s", got)
	}
	if dataImage("data:image/png;base64,"+imageRef+"999999") != "" {
		t.Error("a gone ref drawn")
	}
}

// keptImagesHolding is how many kept pictures there are, and the bytes
// they take.
func keptImagesHolding() (n, size int) {
	keptImages.Lock()
	defer keptImages.Unlock()
	return keptImages.lru.Len(), keptImages.size
}

// imageBody is a Chat request whose turns each carry one of imgs.
func imageBody(imgs ...string) []byte {
	turns := []string{`{"role":"user","content":"hi"}`}
	for _, im := range imgs {
		turns = append(turns, `{"role":"user","content":[{"type":"text","text":"look"},{"type":"image_url","image_url":{"url":"data:image/png;base64,`+im+`"}}]}`)
	}
	return []byte(`{"model":"m","messages":[` + strings.Join(turns, ",") + `]}`)
}

// A picture is kept while a kept body names it, and goes with the last
// such body: past promptBodies, when Show request content goes off, or
// when the archived body naming it is replaced. It used to stay until
// keptImagesMax (128 MB) pushed it out, in memory and never shown again.
func TestKeptImagesGoWithTheirBodies(t *testing.T) {
	n0, size0 := keptImagesHolding()
	a, b, c := dsBigPNG(64<<10, "gone-a"), dsBigPNG(64<<10, "gone-b"), dsBigPNG(64<<10, "gone-c")
	kept := func(im string) bool {
		keptImages.Lock()
		defer keptImages.Unlock()
		e, ok := keptImages.bySum[maphash.Bytes(keptSeed, []byte(im))]
		return ok && e.Value.(*keptImage).same([]byte(im))
	}

	var tr trace
	tr.keepBody(1, provider.Chat, imageBody(a), false)
	// the conversation goes on: each request sends a again, then b
	tr.keepBody(2, provider.Chat, imageBody(a, b), false)
	if !kept(a) || !kept(b) {
		t.Fatal("a picture of a kept body isn't kept")
	}
	if n, _ := keptImagesHolding(); n != n0+2 {
		t.Fatalf("%d pictures, want %d: one picture sent twice is kept once", n, n0+2)
	}
	// a reader holds what it reads, should the body go meanwhile
	kb, done, ok := tr.keptBodyOf(1)
	if !ok || len(kb.images) != 1 {
		t.Fatalf("body 1: %v %v", ok, kb.images)
	}
	// a new conversation, of b alone: bodies 1 and 2 go
	for id := int64(3); id <= promptBodies+2; id++ {
		tr.keepBody(id, provider.Chat, imageBody(b), false)
	}
	if _, _, ok := tr.keptBodyOf(2); ok {
		t.Fatal("body 2 still kept")
	}
	if !kept(a) {
		t.Fatal("a went while a reader held it")
	}
	done()
	if kept(a) {
		t.Error("a outlived every body naming it")
	}
	if !kept(b) {
		t.Error("b went while kept bodies name it")
	}

	// the archived body's pictures go when another is read
	arch, adone, ok := archivedMasked(900, imageBody(c))
	if !ok || !strings.Contains(string(arch), imageRef) {
		t.Fatalf("archive: %v %.200s", ok, arch)
	}
	adone()
	if !kept(c) {
		t.Fatal("c went with the archived body still last read")
	}
	if _, adone, ok = archivedMasked(901, imageBody(b)); !ok {
		t.Fatal("archive 901 not read")
	}
	adone()
	if kept(c) {
		t.Error("c outlived the archived body naming it")
	}

	// Show request content off: every body goes, its pictures with it
	tr.dropBodies()
	if !kept(b) {
		t.Fatal("b went while the last archived body names it")
	}
	if _, adone, ok = archivedMasked(902, imageBody()); !ok {
		t.Fatal("archive 902 not read")
	}
	adone()
	if kept(b) {
		t.Error("b kept with no body naming it")
	}
	if n, size := keptImagesHolding(); n != n0 || size != size0 {
		t.Errorf("%d pictures, %d bytes kept; %d, %d before", n, size, n0, size0)
	}
}
