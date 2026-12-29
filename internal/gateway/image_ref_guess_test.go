package gateway

import (
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A picture a kept body names stands in it as a ref, and a request may
// write such a ref itself as its picture's base64. One that guesses at ids
// names no picture another request sent: a group's classifier isn't shown
// it, and the request isn't counted by its size.
func TestARequestNamesNoOthersPicture(t *testing.T) {
	s, _, _, c := intented(t, provider.Rule{Use: "b/big", Intent: "a screenshot to read"})
	g, _, _ := provider.FindGroup("group/r")
	g.ClassifyImage = true
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	sees := true
	if err := provider.SetModelImage("c/cls", &sees); err != nil {
		t.Fatal(err)
	}
	c.set("1", 0)
	body := func(words, b64 string) string {
		return `{"model":"group/r","messages":[{"role":"user","content":[{"type":"text","text":"` + words +
			`"},{"type":"image_url","image_url":{"url":"data:image/png;base64,` + b64 + `"}}]}]}`
	}
	postOK(t, s, "s1", body("what's wrong in this screenshot", halfClear(t, 1200, 600)))
	if !strings.Contains(c.last(), "data:image/jpeg;base64,") {
		t.Fatalf("the classifier isn't shown the sender's own picture: %.300s", c.last())
	}
	keptImages.Lock()
	kept := len(keptImages.byID)
	keptImages.Unlock()
	if kept == 0 {
		t.Fatal("no picture is kept: nothing to guess at")
	}
	for id := range 100_000 {
		ref := strconv.Itoa(id)
		if _, found := keptImageOf(ref); !found {
			continue
		}
		w, h, _ := inlineImageSize([]byte(`{"url":"data:image/png;base64,` + imageRef + ref + `"}`))
		postOK(t, s, "s2", body("and what does this one say", imageRef+ref))
		t.Fatalf("picture %s guessed: counted as %dx%d, shown to the classifier: %v", ref, w, h,
			strings.Contains(c.last(), "data:image/jpeg;base64,"))
	}
}
