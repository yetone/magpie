package artifact

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// A visitor's thread handed to an agent (docs/subsystems/artifacts.md,
// "Comments on a link"). What the agent makes of the page is a draft: edits
// to a version, kept in visitors.json beside the thread and never as a
// version, for a version runs in the viewer's browser and is read by the
// viewer's agents. It becomes one when the viewer, shown the difference,
// uses it (UseDraft), and goes to the link when they update that
// (UpdateLink).

// visitorRun is what became of a visitor's thread given to an agent.
type visitorRun struct {
	Run
	// Said is what the agent said at the end: for the viewer, never posted
	Said string `json:"said,omitempty"`
	// Edits are what it changed, in version Base
	Base  int        `json:"base,omitempty"`
	Edits []FileEdit `json:"edits,omitempty"`
}

// Draft is a visitorRun's outcome as the viewer's list has it.
type Draft struct {
	Said string `json:"said,omitempty"`
	// Changes is whether there is a change to look at
	Changes bool `json:"changes"`
}

// ErrDraftOld is a draft that isn't what the viewer was shown any more, or
// that the page has moved on from.
var ErrDraftOld = errors.New("the page changed since the change was made")

// visitorsNow is readVisitors with each run whose magpie is gone ended.
func visitorsNow(id string) (visitorsFile, error) {
	f, gone, err := sure(func() (visitorsFile, error) { return readVisitors(id) }, func(f visitorsFile) (gone map[string]string) {
		for tid, r := range f.Runs {
			if r != nil {
				gone = r.left(gone, id, tid)
			}
		}
		return gone
	})
	for tid := range gone {
		f.Runs[tid].Run = *f.Runs[tid].quit()
	}
	return f, err
}

// listed puts f's run on thread t into the viewer's list.
func (f *visitorsFile) listed(t *Thread) *Draft {
	r := f.Runs[t.ID]
	if r == nil {
		return nil
	}
	t.Run = r.Run.shown()
	if t.Run.State != "done" || r.Version > 0 {
		return nil
	}
	return &Draft{Said: r.Said, Changes: len(r.Edits) > 0}
}

// changeVisitorRun has fn change the run on visitor's thread tid.
func changeVisitorRun(id, tid string, fn func(*visitorsFile)) error {
	there := false
	err := changeVisitors(id, func(f *visitorsFile) bool {
		if there = threadAt(f.Threads, tid) >= 0; !there {
			return false
		}
		if f.Runs == nil {
			f.Runs = map[string]*visitorRun{}
		}
		fn(f)
		return true
	})
	if err == nil && !there {
		return notFound("thread")
	}
	return err
}

// SetVisitorRun records an agent's run on visitor's thread tid, in place of
// the one before and its draft; nil clears it.
func SetVisitorRun(id, tid string, r *Run) error {
	return changeVisitorRun(id, tid, func(f *visitorsFile) {
		if r == nil {
			delete(f.Runs, tid)
			return
		}
		v := &visitorRun{Run: *r}
		if r.unended() {
			v.By = me()
		}
		f.Runs[tid] = v
	})
}

// KeepDraft records that agent is done with visitor's thread tid: what it
// said, and its edits to version base, if it made any.
func KeepDraft(id, tid, agent, said string, base int, edits []FileEdit) error {
	return changeVisitorRun(id, tid, func(f *visitorsFile) {
		f.Runs[tid] = &visitorRun{Run: Run{Agent: agent, State: "done", At: time.Now().UTC()}, Said: visitorText(said, MaxCommentText), Base: base, Edits: edits}
	})
}

// Drafted is a draft made on the artifact's newest version.
type Drafted struct {
	// Version is that version; Files, what its files become, the page's
	// under Page
	Version int
	Files   map[string][]byte
	// Sum tells this change to this version from any other
	Sum string
}

// ReadDraft is the draft on visitor's thread tid, as it changes the newest
// version now.
func ReadDraft(id, tid string) (*Drafted, error) {
	f, err := readVisitors(id)
	if err != nil {
		return nil, err
	}
	r := f.Runs[tid]
	if r == nil || r.State != "done" || len(r.Edits) == 0 {
		return nil, notFound("change")
	}
	page, files, n, err := ApplyEdits(id, 0, r.Edits)
	if errors.Is(err, ErrInvalid) || errors.Is(err, ErrNotFound) && !pageGone(id) {
		return nil, ErrDraftOld
	}
	if err != nil {
		return nil, err
	}
	d := &Drafted{Version: n, Files: files}
	if d.Files == nil {
		d.Files = map[string][]byte{}
	}
	if page != nil {
		d.Files[Page] = page
	}
	h := sha256.New()
	fmt.Fprintf(h, "%d\n", n)
	for _, name := range slices.Sorted(maps.Keys(d.Files)) {
		fmt.Fprintf(h, "%q %x\n", name, sha256.Sum256(d.Files[name]))
	}
	d.Sum = fmt.Sprintf("%x", h.Sum(nil))
	return d, nil
}

// draftMost is the most of a page an agent is given for a visitor's thread,
// in bytes.
const draftMost = 32 << 20

// DraftFiles are the files of the artifact's newest version, base, that an
// agent given a visitor's thread reads and changes: its text, the page under
// Page, by name. What an endpoint runs isn't among them: it is given the
// artifact's secrets, and never came from a page either (pageMayWrite).
func DraftFiles(id string) (a *Artifact, base int, files map[string]string, err error) {
	if a, err = Get(id); err != nil {
		return nil, 0, nil, err
	}
	v := a.Latest()
	kept := endpointHandlers(v.Capabilities)
	files = map[string]string{}
	left := int64(draftMost)
	for _, name := range append([]string{Page}, v.Files...) {
		if slices.ContainsFunc(kept, func(h string) bool { return strings.EqualFold(h, name) }) {
			continue
		}
		at := name
		if name == Page {
			at = ""
		}
		where, _, err := File(id, v.N, at)
		if err != nil {
			return nil, 0, nil, err
		}
		fi, err := os.Stat(where)
		if err != nil {
			return nil, 0, nil, err
		}
		if fi.Size() > min(MaxPage, left) {
			continue
		}
		b, err := os.ReadFile(where)
		if err != nil {
			return nil, 0, nil, err
		}
		if !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
			continue
		}
		files[name] = string(b)
		left -= fi.Size()
	}
	if _, ok := files[Page]; !ok {
		return nil, 0, nil, refuse(ErrTooLarge, errors.New("the page isn't text an agent can change"))
	}
	return a, v.N, files, nil
}

func pageGone(id string) bool {
	_, err := readMeta(id)
	return errors.Is(err, ErrNotFound)
}

// UseDraft makes a version of the draft on visitor's thread tid: the one the
// viewer was shown, by its sum, or none (ErrDraftOld). A link the artifact
// is shared at stays at the version it shows (Version.Asked).
func UseDraft(id, tid, sum string) (*Artifact, error) {
	d, err := ReadDraft(id, tid)
	if err != nil {
		return nil, err
	}
	if d.Sum != sum {
		return nil, ErrDraftOld
	}
	page := d.Files[Page]
	delete(d.Files, Page)
	a, err := PublishPage(Publish{ID: id, Base: d.Version, Page: page, Files: d.Files, Asked: true})
	if errors.Is(err, ErrConflict) {
		return nil, ErrDraftOld
	}
	if err != nil {
		return nil, err
	}
	n := a.Latest().N
	return a, changeVisitorRun(id, tid, func(f *visitorsFile) {
		if r := f.Runs[tid]; r != nil {
			f.Runs[tid] = &visitorRun{Run: Run{Agent: r.Agent, State: "done", At: r.At, Version: n}}
		}
	})
}

// ErrHeld is a shared link that isn't given the newest version by itself.
var ErrHeld = errors.New("a visitor's comment asked for a change that isn't on the link yet: only the user puts it there, in the page's viewer (Update link)")

// held is whether a link showing version n of a waits for the user to
// update it: a version since came from what a visitor asked for.
func held(a *Artifact, n int) bool {
	return slices.ContainsFunc(a.Versions, func(v Version) bool { return v.N > n && v.Asked })
}
