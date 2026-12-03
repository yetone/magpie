package memory

import (
	"fmt"
	"time"
)

// Importing another memory tool's memories (internal/claudemem): many at
// once, each with an id its importer makes from the record it was read
// from, so the same record imported again is the same memory.

// An import is the user's own doing: they picked the store and clicked
// Import, so what it brings is in use (Active) at once, not To review
// one by one (ApocalypseYun on X: 18,750 of claude-mem's waited there).

// Waiting is an imported candidate: what an import added To review
// before imports went in use (cab9c8ae2 to this change). KeepImports puts
// it in use at start; until then Prune leaves it where it is.
func Waiting(m *Memory) bool { return m.Origin == FromImported && m.Status == Candidate }

// Untouched is an imported memory the user hasn't changed since: a tidy
// shows it to a model in a capped sweep over the nights, since an import
// can be thousands of them, a hundred and more requests (memdistill's
// sweep). One the user edited, kept or set aside is tidied like any other.
func Untouched(m *Memory) bool { return m.Origin == FromImported && m.Edited.IsZero() }

// KeepImports puts in use every import still waiting under To review
// (Waiting), as magpie and not the user: one kept so is still Untouched.
// It returns how many. Like Import it goes importChunk at a time, since
// each memory is a file written and synced (18,750 took minutes), and a
// search or a save waits for a chunk, not for all of them.
func KeepImports() (int, error) {
	kept, left := 0, -1
	for {
		n := 0
		err := change(func(f *file) error {
			var wait []*Memory
			for _, m := range f.Memories {
				if Waiting(m) && !f.broken[m.ID] {
					wait = append(wait, m)
				}
			}
			if len(wait) == 0 {
				return errSkip
			}
			// each chunk leaves fewer: one the user changed by hand since
			// it was read isn't written over, and stays To review
			if left >= 0 && len(wait) >= left {
				return fmt.Errorf("memory: %d imported memories couldn't be put in use", len(wait))
			}
			left = len(wait)
			for _, m := range wait[:min(len(wait), importChunk)] {
				m.Status = Active
				n++
			}
			return nil
		})
		if err == errSkip {
			return kept, nil
		}
		if err != nil {
			return kept, err
		}
		kept += n
		between(kept)
	}
}

// Importable is how many of ms Import would add now.
func Importable(ms []*Memory) (int, error) {
	f, err := view()
	if err != nil {
		return 0, err
	}
	return len(newOnes(f, ms)), nil
}

// Import adds the memories of ms that aren't here yet, in use, and notes
// the projects of the ones added. One isn't added when a memory with its id
// is here or was deleted (Removed), or the same text is in its scope in
// any state, or it isn't a valid memory. It returns how many were added.
//
// They are added importChunk at a time, each a change of its own, so a
// search or a save waits for one chunk, not for the whole of an import of
// thousands (a minute for 18,000). One cut off part way is finished by
// importing again: what is here is skipped.
func Import(ms []*Memory, projects []*Project) (int, error) {
	added, left := 0, -1
	for {
		n := 0
		err := change(func(f *file) error {
			add := newOnes(f, ms)
			if len(add) == 0 {
				return errSkip
			}
			// each chunk leaves fewer: one that didn't was never written
			if left >= 0 && len(add) >= left {
				return fmt.Errorf("memory: %d imported memories weren't written", len(add))
			}
			left = len(add)
			add = add[:min(len(add), importChunk)]
			scopes := map[string]bool{}
			for _, m := range add {
				f.Memories = append(f.Memories, m)
				f.tally().created(FromImported)
				scopes[m.Scope] = true
			}
			for _, p := range projects {
				if scopes[ScopeOf(p)] {
					notePro(f, p)
				}
			}
			n = len(add)
			return nil
		})
		if err == errSkip {
			return added, nil
		}
		if err != nil {
			return added, err
		}
		added += n
		between(added)
	}
}

// importChunk is how many memories Import adds in one change.
var importChunk = 500

// between is called after each chunk, the lock let go; a test's counts them.
var between = func(added int) {}

// newOnes are the memories of ms that Import adds to f.
func newOnes(f *file, ms []*Memory) []*Memory {
	ids := make(map[string]bool, len(f.Memories))
	texts := make(map[string]bool, len(f.Memories))
	for _, m := range f.Memories {
		ids[m.ID] = true
		texts[m.Scope+"\x00"+norm(m.Text)] = true
	}
	var out []*Memory
	t := now()
	for _, m := range ms {
		if m == nil || !validID(m.ID) || ids[m.ID] || f.broken[m.ID] || !f.Removed[m.ID].IsZero() || check(m) != nil {
			continue
		}
		k := m.Scope + "\x00" + norm(m.Text)
		if texts[k] {
			continue
		}
		ids[m.ID], texts[k] = true, true
		c := *m
		c.Origin, c.Status, c.Edited = FromImported, Active, time.Time{}
		if c.Created.IsZero() {
			c.Created = t
		}
		// as it was then: the list puts it among the others by when it
		// was saved
		c.Updated = c.Created
		out = append(out, &c)
	}
	return out
}
