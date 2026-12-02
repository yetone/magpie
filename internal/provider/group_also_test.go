package provider

import "testing"

// A media group keeps a Select none provider's member when the route says
// that model belongs there, while a chat group still drops the provider.
func TestFindGroupAlsoKeepsSelectNoneMediaMembers(t *testing.T) {
	for _, kind := range []string{"embedding", "rerank", "speech", "transcription", "image", "video"} {
		t.Run(kind, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("USERPROFILE", t.TempDir())
			t.Setenv("XDG_CONFIG_HOME", "")

			pid, model := "watch-"+kind, kind+"-1"
			if err := Save(Provider{ID: pid, Name: pid, Chat: "https://" + pid + ".example.invalid/v1", Key: "key", NoModels: true}); err != nil {
				t.Fatal(err)
			}
			gid := "media-" + kind
			if err := SaveGroup(Group{ID: gid, Name: gid, Members: []string{pid + "/" + model}, Routing: Ordered}); err != nil {
				t.Fatal(err)
			}
			also := func(p Provider, got string) bool {
				return p.ID == pid && got == model
			}
			if _, ms, ok := FindGroupAlso(GroupPrefix+gid, also); !ok || len(ms) != 1 || ms[0].Provider.ID != pid || ms[0].Model != model {
				t.Fatalf("media group: ok %v members %+v", ok, ms)
			}
			if _, ms, _ := FindGroup(GroupPrefix + gid); len(ms) != 0 {
				t.Fatalf("chat group kept Select none: %+v", ms)
			}
		})
	}
}
