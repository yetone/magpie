package gateway

import (
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// A user-made group keeps the media model of a provider set to Select none
// when that model's own route serves it. The same provider still stays out
// of a chat group.
func TestMediaGroupsKeepSelectNoneMembers(t *testing.T) {
	fresh(t)
	type mediaCase struct {
		name, kind, model string
	}
	cases := []mediaCase{
		{"embedding", catalog.ServesEmbedding, "embed-1"},
		{"rerank", catalog.ServesRerank, "rerank-1"},
		{"speech", catalog.ServesSpeech, "speech-1"},
		{"transcription", catalog.ServesTranscription, "transcribe-1"},
		{"image", provider.KindImage, "image-1"},
		{"video", provider.KindVideo, "video-1"},
	}
	for _, c := range cases {
		pid := "watch-" + c.name
		p := provider.Provider{ID: pid, Name: pid, Chat: "https://" + pid + ".example.invalid/v1", Key: "key", NoModels: true}
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		m := catalog.Model{ID: c.model}
		switch c.name {
		case "image":
			m.Draws = true
		case "video":
			m.Films = true
		default:
			m.Serves = c.kind
		}
		if err := catalog.SaveLive(pid, p.Chat, []catalog.Model{m}); err != nil {
			t.Fatal(err)
		}
		gid := "media-" + c.name
		if err := provider.SaveGroup(provider.Group{ID: gid, Name: gid, Members: []string{pid + "/" + c.model}, Routing: provider.Ordered}); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{ID: "media-unknown", Name: "media-unknown", Members: []string{"watch-embedding/not-an-embedding"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}

	for _, c := range cases {
		ref := "group/media-" + c.name
		var ms []provider.Member
		var ok bool
		if c.name == "image" {
			_, ms, ok = drawingMembers(ref)
		} else {
			_, ms, ok = mediaMembers(ref, c.kind)
		}
		if !ok || len(ms) != 1 || ms[0].Provider.ID != "watch-"+c.name || ms[0].Model != c.model {
			t.Errorf("%s group: ok %v members %+v", c.name, ok, ms)
		}
		if _, chat, _ := provider.FindGroup(ref); len(chat) != 0 {
			t.Errorf("%s chat group kept Select none: %+v", c.name, chat)
		}
	}
	if _, ms, _ := mediaMembers("group/media-unknown", catalog.ServesEmbedding); len(ms) != 0 {
		t.Errorf("an unserved id joined an embedding group: %+v", ms)
	}
}
