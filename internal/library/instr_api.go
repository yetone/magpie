package library

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"

	"github.com/yetone/magpie/internal/edit"
)

// The management API's read and save of the instructions (the gui
// package's admin_library.go). They are the page's own, but for the texts
// kept in a file of the user's rather than in one of the library's: a set
// linked to one (InstrSet.File), and a text of the library's folder that
// is a link there itself (library/instructions.md linked in from a
// dotfiles repository). Those are managed in magpie, by its page, its CLI
// and its TUI: here a set of them is listed by its name and its switches,
// Managed, and a change that names it is refused before anything is
// written.

// errManaged is a change of a text managed in magpie.
var errManaged = errors.New("it is kept in a file of the user's, so it is managed in magpie, not through the management API")

// ReadInstructionsAPI is ReadInstructions as the management API tells it.
func ReadInstructionsAPI() (*InstructionsView, error) {
	return readInstructions(true)
}

// SaveInstructionsAPI is SaveInstructions as the management API takes it.
func SaveInstructionsAPI(c InstructionsChange) (*Result, error) {
	return saveInstructions(c, true)
}

// usersFile is whether the library's own place p for a text leads to a
// file of the user's: a link, a file with another name (a hard link), or
// one below a folder that is linked out of the library's.
func usersFile(p string) bool {
	return edit.IsLink(p) || edit.IsHardLink(p) || !within(realBelow(p), realBelow(Dir()))
}

// managed is whether a text of the set id, its main one or a sub-rule's,
// is kept in a file of the user's. The set needn't be there yet: its place
// is judged all the same. The folder of its sub-rules counts once it is
// there: one with none, in a sets' folder that is linked elsewhere, has
// its text in the library still, and a sub-rule new to it is judged by
// its own place (apiTakes).
func (l *Library) managed(id string) bool {
	if s := l.instrSet(id); s != nil {
		if s.File != "" || slices.ContainsFunc(s.Subs, func(n string) bool { return usersFile(subPath(id, n)) }) {
			return true
		}
	}
	if usersFile(setPath(id)) {
		return true
	}
	_, err := os.Lstat(subDir(id))
	return !errors.Is(err, fs.ErrNotExist) && usersFile(subDir(id))
}

// extraShown is what the agent gets besides, as the page shows it: left
// out for the management API when it is kept in a file of the user's.
func (l *Library) extraShown(agent string) string {
	p := extraPath(agent)
	if l.api && usersFile(p) {
		return ""
	}
	return readText(p)
}

// apiTakes is nil when c changes no text managed in magpie and no set of
// one: not its text or sub-rules, its name, its switch or its agents, and
// not by switching another on alone or giving an agent another.
func (l *Library) apiTakes(c InstructionsChange) error {
	if c.Create != nil && c.Create.File != "" {
		return errors.New("a set is linked to a file in magpie, not through the management API: add one with a text of its own")
	}
	if c.TakeEdits != nil {
		return errors.New("whether the agents' own edits are taken into the library by themselves is set in magpie, not through the management API")
	}
	refuse := func(id string) error {
		if !l.managed(id) {
			return nil
		}
		name := id
		if s := l.instrSet(id); s != nil && s.Name != "" {
			name = s.Name
		}
		return fmt.Errorf("the set %q: %w", name, errManaged)
	}
	var ids []string
	for id, text := range c.Texts {
		if text != nil {
			ids = append(ids, id)
		}
	}
	for id, on := range c.On {
		// as it is already: a script that sends back what it was told
		if s := l.instrSet(id); (s != nil && s.On) == on {
			continue
		}
		ids = append(ids, id)
	}
	ids = slices.AppendSeq(ids, maps.Keys(c.SetAgents))
	ids = slices.AppendSeq(ids, maps.Keys(c.SubTexts))
	ids = slices.AppendSeq(ids, maps.Values(c.Join))
	if c.Create != nil {
		ids = append(ids, c.Create.ID)
	}
	if c.Rename != nil {
		ids = append(ids, c.Rename.ID)
	}
	if c.Remove != "" {
		ids = append(ids, c.Remove)
	}
	if c.SubLock != nil {
		ids = append(ids, c.SubLock.Set)
	}
	if c.SubOrder != nil {
		ids = append(ids, c.SubOrder.Set)
	}
	for _, x := range []*SubChange{c.SubAdd, c.SubMove, c.SubRemove} {
		if x != nil {
			ids = append(ids, x.Set)
		}
	}
	if c.Shared != nil {
		ids = append(ids, l.sharedSet())
	}
	for _, o := range l.onSets() {
		if c.Activate != "" { // the others go off
			ids = append(ids, o.ID)
		}
		for a, to := range c.Join { // the agent leaves the others
			if o.ID != to && o.gives(a) {
				ids = append(ids, o.ID)
			}
		}
	}
	if c.Activate != "" {
		ids = append(ids, c.Activate)
	}
	slices.Sort(ids)
	for _, id := range slices.Compact(ids) {
		if id == "" || id != defaultSet && !setIDOK(id) {
			continue // no set's: refused by its own check, or not there
		}
		if err := refuse(id); err != nil {
			return err
		}
	}
	// a new sub-rule's own place
	for _, x := range []*SubChange{c.SubAdd, c.SubMove} {
		if x == nil || !l.hasSet(x.Set) {
			continue
		}
		name := x.Name
		if x == c.SubMove {
			name = x.To
		}
		if n, err := checkSubName(name); err == nil && usersFile(subPath(x.Set, n)) {
			return fmt.Errorf("sub-rule %q: %w", n, errManaged)
		}
	}
	for _, a := range slices.Sorted(maps.Keys(c.Extra)) {
		if c.Extra[a] != nil && checkAgent(a) == nil && usersFile(extraPath(a)) {
			return fmt.Errorf("what %s gets besides: %w", a, errManaged)
		}
	}
	return nil
}
