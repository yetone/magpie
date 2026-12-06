package provider

import "testing"

// Showing the classifier the image is the user's say on where their images
// go: saved and kept by a save that changes something else, never carried
// by a shared group, and a group imported over the user's own keeps theirs.
func TestGroupClassifyImage(t *testing.T) {
	fastHome(t)
	shown := func() bool {
		t.Helper()
		g, _, ok := FindGroup(GroupPrefix + "work")
		if !ok {
			t.Fatal("no group work")
		}
		return g.ClassifyImage
	}
	g := Group{ID: "work", Name: "Work", Members: []string{"rl/claude-opus-5-5", "an/claude-sonnet-5"}, ClassifyImage: true}
	if err := SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	if !shown() {
		t.Fatal("not saved")
	}
	saved, _, _ := FindGroup(GroupPrefix + "work")
	saved.Routing = Rotate
	if err := SaveGroup(saved); err != nil {
		t.Fatal(err)
	}
	if !shown() {
		t.Fatal("lost by a routing change")
	}

	text, err := ShareGroup("work")
	if err != nil {
		t.Fatal(err)
	}
	sg, err := ReadShared(text)
	if err != nil || sg.Group.ClassifyImage {
		t.Fatalf("shared %v, %v", sg.Group.ClassifyImage, err)
	}
	// a text that says it anyway (written by hand, or by another magpie)
	sg.Group.ClassifyImage = true
	res, err := ImportShared(sg, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if got, _, _ := FindGroup(GroupPrefix + res.ID); got.ClassifyImage {
		t.Fatalf("imported %s shows the classifier the image", res.ID)
	}
	// over the user's own: theirs is kept, on and off
	for _, own := range []bool{true, false} {
		saved, _, _ = FindGroup(GroupPrefix + "work")
		saved.ClassifyImage = own
		if err := SaveGroup(saved); err != nil {
			t.Fatal(err)
		}
		sg.Group.ID, sg.Group.ClassifyImage = "work", !own
		if _, err := ImportShared(sg, nil, true); err != nil {
			t.Fatal(err)
		}
		if shown() != own {
			t.Fatalf("imported over, the user's %v became %v", own, shown())
		}
	}
}
