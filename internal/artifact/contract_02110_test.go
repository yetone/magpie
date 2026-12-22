package artifact

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

func TestContract02110CapabilitiesAndConfigs(t *testing.T) {
	// All 32 contract 0.2.110 capability names parse cleanly; permissions stays refused.
	all := map[string]any{}
	for _, name := range capabilityNames {
		if name == "mcp" {
			all[name] = map[string]any{"servers": []any{map[string]any{"server": "gh", "tools": []string{"get"}}}}
		} else {
			all[name] = map[string]any{}
		}
	}
	raw, _ := json.Marshal(all)
	caps, err := ParseCapabilities(raw)
	if err != nil {
		t.Fatalf("all 32 caps: %v", err)
	}
	if len(caps) != 32 {
		t.Fatalf("got %d caps, want 32", len(caps))
	}
	if _, err := ParseCapabilities(json.RawMessage(`{"permissions":{}}`)); err == nil {
		t.Fatal("permissions should remain refused")
	}

	// sample.webSearch variants
	for _, tc := range []struct {
		raw  string
		ok   bool
		want int
		err  bool
	}{
		{`{}`, false, 0, false},
		{`{"webSearch":false}`, false, 0, false},
		{`{"webSearch":true}`, true, 5, false},
		{`{"webSearch":{}}`, true, 5, false},
		{`{"webSearch":{"maxSearches":12}}`, true, 12, false},
		{`{"webSearch":{"maxSearches":0}}`, false, 0, true},
		{`{"webSearch":{"maxSearches":21}}`, false, 0, true},
		{`{"webSearch":"yes"}`, false, 0, true},
	} {
		c, err := ParseCapabilities(json.RawMessage(`{"sample":` + tc.raw + `}`))
		if (err != nil) != tc.err {
			t.Errorf("sample %s: err=%v wantErr=%v", tc.raw, err, tc.err)
			continue
		}
		if err != nil {
			continue
		}
		gotOK, gotMax := c.SampleWebSearch()
		if gotOK != tc.ok || gotMax != tc.want {
			t.Errorf("sample %s: got (%v,%d) want (%v,%d)", tc.raw, gotOK, gotMax, tc.ok, tc.want)
		}
	}

	// artifact.search & kind
	c, err := ParseCapabilities(json.RawMessage(`{"artifact":{"search":true,"kind":"live_doc"}}`))
	if err != nil || !c.ArtifactSearch() {
		t.Fatalf("artifact search: %v %v", c, err)
	}
	if _, err := ParseCapabilities(json.RawMessage(`{"artifact":{"kind":"bad\x00"}}`)); err == nil {
		t.Fatal("control char in kind should fail")
	}

	// room.followView
	c, err = ParseCapabilities(json.RawMessage(`{"room":{"followView":true,"topics":{"move":"interact"}}}`))
	if err != nil {
		t.Fatalf("room followView: %v", err)
	}
	rc, err := ParseRoomConfig(c["room"])
	if err != nil || !rc.FollowView {
		t.Fatalf("room config: %+v %v", rc, err)
	}
}

func TestContractVersionAndTheme(t *testing.T) {
	dir := t.TempDir()
	was := Dir
	Dir = func() string { return dir }
	t.Cleanup(func() { CloseDBs(); Dir = was })

	a, err := PublishPage(Publish{Page: []byte("<!doctype html><title>T</title><p>1"), Contract: "0.2.110"})
	if err != nil {
		t.Fatal(err)
	}
	if a.Latest().Contract != "0.2.110" {
		t.Fatalf("contract=%q", a.Latest().Contract)
	}
	b, err := PublishPage(Publish{ID: a.ID, Page: []byte("<!doctype html><title>T</title><p>2"), Base: 1})
	if err != nil {
		t.Fatal(err)
	}
	if b.Latest().Contract != "0.2.110" {
		t.Fatalf("carried contract=%q", b.Latest().Contract)
	}
	rt, err := PageRuntime(b, 0, "/a/"+b.ID+"/_api")
	if err != nil || rt.Contract != "0.2.110" {
		t.Fatalf("runtime: %+v %v", rt, err)
	}

	dark, _ := ShellPage(ShellConfig{Title: "T", Theme: "dark"})
	if !strings.Contains(string(dark), `<html data-theme="dark">`) {
		t.Fatalf("dark shell missing data-theme: %.120s", dark)
	}
	sys, _ := ShellPage(ShellConfig{Title: "T", Theme: "system"})
	if !strings.HasPrefix(string(sys), `<!doctype html><html>`) {
		t.Fatalf("system shell should omit data-theme on <html>: %.120s", sys)
	}
}

func TestCommentEditAndImages(t *testing.T) {
	dir := t.TempDir()
	was := Dir
	Dir = func() string { return dir }
	t.Cleanup(func() { CloseDBs(); Dir = was })

	a, err := PublishPage(Publish{Page: []byte("<!doctype html><title>C</title><p>hi")})
	if err != nil {
		t.Fatal(err)
	}
	pngBytes, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
	imgID, err := SaveCommentImage(a.ID, pngBytes, "image/png")
	if err != nil || !ValidCommentImageID(imgID) {
		t.Fatalf("SaveCommentImage: %q %v", imgID, err)
	}
	if _, err := SaveCommentImage(a.ID, []byte("<html>nope</html>"), "image/png"); err == nil {
		t.Fatal("spoofed PNG should fail")
	}
	p, ct, err := CommentImageFile(a.ID, imgID)
	if err != nil || ct != "image/png" || p == "" {
		t.Fatalf("CommentImageFile: %q %q %v", p, ct, err)
	}

	th, err := StartThread(a.ID, NewThread{Author: "u_me", Text: "First", Version: 1, Images: []string{imgID}})
	if err != nil || len(th.Comments[0].Images) != 1 || th.Comments[0].Images[0] != imgID {
		t.Fatalf("StartThread with image: %+v %v", th, err)
	}
	// Edit own comment
	edited, err := EditComment(a.ID, th.ID, th.Comments[0].ID, "u_me", "Updated")
	if err != nil || edited.Text != "Updated" || edited.Edited == nil {
		t.Fatalf("EditComment: %+v %v", edited, err)
	}
	// Another author cannot edit
	if _, err := EditComment(a.ID, th.ID, th.Comments[0].ID, "u_other", "Hacked"); err == nil {
		t.Fatal("wrong author edit should fail")
	}
	// Agent comment cannot be edited
	agReply, err := Reply(a.ID, th.ID, "agent:claude", "claude", "Done", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := EditComment(a.ID, th.ID, agReply.ID, "agent:claude", "Altered"); err == nil {
		t.Fatal("agent comment edit should fail")
	}
}
