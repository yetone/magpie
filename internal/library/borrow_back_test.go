package library

import (
	"slices"
	"testing"
)

// Blues on Discord: a skill taken from a Remote magpie and removed here
// stays out, through every read after, not only the next; the only way
// to have it back was the switch turned off and on. TakenOut says what
// was removed, and BringBack has the next read take it in again.
func TestBorrowedRemovedStaysOutTillBroughtBack(t *testing.T) {
	remote := remoteLibrary(t)
	sandbox(t)
	if _, err := SetBorrow("office", true); err != nil {
		t.Fatal(err)
	}
	if _, err := Borrow("office", "Office", remote); err != nil {
		t.Fatal(err)
	}
	if _, err := RemoveSkill("pdf"); err != nil {
		t.Fatal(err)
	}
	sid := setID("office", "work")
	if _, err := change(func(l *Library) error {
		l.Instructions.Sets = slices.DeleteFunc(l.Instructions.Sets, func(s InstrSet) bool { return s.ID == sid })
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// the remote changes twice; each change is read whole
	for i, v := range []string{"v2", "v3"} {
		for _, s := range remote.Skills {
			s.Files["SKILL.md"] = []byte("---\nname: " + s.Name + "\ndescription: " + v + "\n---\n")
		}
		r, err := Borrow("office", "Office", remote)
		if err != nil {
			t.Fatal(err)
		}
		if got := names(mustLoad(t)); !slices.Equal(got, []string{"notes"}) {
			t.Fatalf("read %d: a skill the user removed came back: %v", i+1, got)
		}
		if mustLoad(t).hasSet(sid) {
			t.Fatalf("read %d: a set the user removed came back", i+1)
		}
		if slices.Contains(r.Kept, "skill:pdf") || slices.Contains(r.Kept, "set:"+sid) {
			t.Fatalf("read %d: a removed one is said to be kept as the user's: %v", i+1, r.Kept)
		}
	}
	if skills, sets := TakenOut("office"); !slices.Equal(skills, []string{"pdf"}) || sets != 1 {
		t.Fatalf("taken out: %v, %d sets", skills, sets)
	}

	n, err := BringBack("office")
	if err != nil || n != 2 {
		t.Fatalf("brought back %d: %v", n, err)
	}
	if seenBorrow("office") != "" {
		t.Fatal("the next read would be an unchanged 304")
	}
	if _, err := Borrow("office", "Office", remote); err != nil {
		t.Fatal(err)
	}
	l := mustLoad(t)
	if got := names(l); !slices.Equal(got, []string{"notes", "pdf"}) || !l.hasSet(sid) {
		t.Fatalf("not back: %v, set %v", got, l.hasSet(sid))
	}
	if skills, sets := TakenOut("office"); len(skills) != 0 || sets != 0 {
		t.Fatalf("still taken out: %v, %d sets", skills, sets)
	}
	// brought back, it is the remote's again: switched off, it goes
	if _, err := SetBorrow("office", false); err != nil {
		t.Fatal(err)
	}
	if got := names(mustLoad(t)); len(got) != 0 {
		t.Fatalf("left after switching off: %v", got)
	}
}

// A skill the user removed and then made their own by the same name is
// theirs: not listed as taken out, and BringBack leaves it.
func TestBroughtBackLeavesTheUsersNamesake(t *testing.T) {
	remote := remoteLibrary(t)
	h := sandbox(t)
	if _, err := SetBorrow("office", true); err != nil {
		t.Fatal(err)
	}
	if _, err := Borrow("office", "Office", remote); err != nil {
		t.Fatal(err)
	}
	if _, err := RemoveSkill("pdf"); err != nil {
		t.Fatal(err)
	}
	skill(t, h+"/mine/pdf", "pdf", "My PDFs")
	if _, err := InstallSkills(h+"/mine", []string{"pdf"}, []string{"claude"}); err != nil {
		t.Fatal(err)
	}
	mine := borrowedText(t, "pdf")
	if skills, _ := TakenOut("office"); len(skills) != 0 {
		t.Fatalf("the user's own pdf listed as taken out: %v", skills)
	}
	if _, err := BringBack("office"); err != nil {
		t.Fatal(err)
	}
	if _, err := Borrow("office", "Office", remote); err != nil {
		t.Fatal(err)
	}
	if borrowedText(t, "pdf") != mine {
		t.Fatalf("the user's own pdf was written over: %q", borrowedText(t, "pdf"))
	}
}
