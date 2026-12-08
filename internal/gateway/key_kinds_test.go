package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
)

// hanzai on Discord: an app given a gateway key found none of the
// subscription's image models. /v1/models lists chat models alone unless
// asked with ?kind= (listKinds), so a key its owner sets to list them
// (access.Key.Kinds) lists them as Cherry Studio is listed; and an image
// model is found by its own id at /v1/models/{id}, as a chat model is.
// Neither reaches a model the key may not use.
func TestGatewayKeyListsImageModelsWhenSet(t *testing.T) {
	grokSignedIn(t)
	newGrokMedia(t)
	keys, secrets := newCaller(t, "App", "Plain", "Elsewhere")
	if _, err := access.Update("kinds-key", access.Change{Key: keys[0].ID, Kinds: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := access.Update("kinds-key", access.Change{Key: keys[2].ID, Kinds: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := access.Update("models-key", access.Change{Key: keys[2].ID, Models: []string{"grok/grok-imagine-video"}}); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	listed := func(secret, query string) (chat, image, video []string) {
		r := httptest.NewRequest("GET", "/v1/models"+query, nil)
		r.Header.Set("Authorization", "Bearer "+secret)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var l struct{ Data []struct{ ID, Kind string } }
		if err := json.Unmarshal(w.Body.Bytes(), &l); err != nil {
			t.Fatal(w.Body.String())
		}
		for _, m := range l.Data {
			switch m.Kind {
			case "image":
				image = append(image, m.ID)
			case "video":
				video = append(video, m.ID)
			case "":
				chat = append(chat, m.ID)
			}
		}
		return chat, image, video
	}
	if chat, image, video := listed(secrets[0], ""); len(chat) == 0 || !slices.Contains(image, "grok/grok-imagine-image") || !slices.Contains(video, "grok/grok-imagine-video") {
		t.Errorf("a key set to list every kind is told chat %v, image %v, video %v", chat, image, video)
	}
	if chat, image, video := listed(secrets[1], ""); len(chat) == 0 || len(image) != 0 || len(video) != 0 {
		t.Errorf("a plain key is told chat %v, image %v, video %v", chat, image, video)
	}
	if _, image, video := listed(secrets[2], ""); len(image) != 0 || !slices.Equal(video, []string{"grok/grok-imagine-video"}) {
		t.Errorf("a key held to one video model is told image %v, video %v", image, video)
	}
	// ids pasted into a client one a line stay chat models
	r := httptest.NewRequest("GET", "/v1/models?format=text", nil)
	r.Header.Set("Authorization", "Bearer "+secrets[0])
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if b := w.Body.String(); w.Code != 200 || slices.Contains(strings.Split(b, "\n"), "grok/grok-imagine-image") {
		t.Errorf("?format=text: %d %q", w.Code, b)
	}

	one := func(secret, id string) (int, string) {
		r := httptest.NewRequest("GET", "/v1/models/"+id, nil)
		r.Header.Set("Authorization", "Bearer "+secret)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var m struct{ ID, Kind string }
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		return w.Code, m.Kind
	}
	for _, secret := range secrets[:2] {
		if code, kind := one(secret, "grok/grok-imagine-image"); code != 200 || kind != "image" {
			t.Errorf("an image model by its id: %d %q", code, kind)
		}
		if code, kind := one(secret, "grok/grok-imagine-video"); code != 200 || kind != "video" {
			t.Errorf("a video model by its id: %d %q", code, kind)
		}
	}
	if code, _ := one(secrets[2], "grok/grok-imagine-image"); code != 404 {
		t.Errorf("a key held to a video model found an image model: %d", code)
	}
	if code, kind := one(secrets[2], "grok/grok-imagine-video"); code != 200 || kind != "video" {
		t.Errorf("a key held to a video model, by its id: %d %q", code, kind)
	}
	if code, _ := one(secrets[1], "grok/no-such-image"); code != 404 {
		t.Errorf("an unknown model: %d", code)
	}
}
