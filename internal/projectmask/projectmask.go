// Package projectmask judges the project folders the user chose to send
// unmasked while masking is on (settings.UnmaskedProjects, #10565): whether
// a folder is one of them or in one, and what may be listed. The gateway
// asks which request names a folder at all (project_mask.go there).
//
// Every doubt is a no: a folder that isn't named whole, isn't on this
// computer or can't be looked at in time is in no project, and its request
// is masked as every other is.
package projectmask

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/unicode/norm"

	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/uncpath"
)

// Of is the folder of list that every one of dirs is, or is in: "" for none,
// where dirs is empty, and where they are in two of them, which are two
// projects. dirs are paths as a request gave them. All are followed to where
// they really are, so a link into a project counts and one out of it
// doesn't, and whole names are compared: /a/app is not /a/app2.
func Of(list []string, dirs ...string) string {
	if len(list) == 0 || len(dirs) == 0 {
		return ""
	}
	// asked for together and waited for together: however many of them are
	// on a drive that is gone, a request waits once
	ats, ins := begin(dirs), begin(list)
	till := time.Now().Add(patience)
	at := make([]place, len(dirs))
	for i, l := range ats {
		var ok bool
		if at[i], ok = l.wait(till); !ok {
			return ""
		}
	}
	for i, l := range ins {
		in, ok := l.wait(till)
		if !ok || slices.ContainsFunc(at, func(p place) bool { return !p.in(in) }) {
			continue
		}
		// what can't be listed doesn't count where it is written in
		// settings.json by hand
		if tooWide(in) == nil {
			return list[i]
		}
	}
	return ""
}

// Check is dir as it is listed, once it may be: a folder of this computer's
// that is no more than a project. The error says why not in words for the
// user.
func Check(dir string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		return "", errors.New("name a project folder")
	}
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("%s isn't a whole path: give the folder's path from the top of its drive", dir)
	}
	if why := uncpath.Refusal(dir); why != "" {
		return "", errors.New("magpie " + why)
	}
	dir = filepath.Clean(dir)
	at, ok := where(dir)
	if !ok {
		return "", fmt.Errorf("there is no folder %s on this computer", dir)
	}
	if err := tooWide(at); err != nil {
		return "", err
	}
	return dir, nil
}

// tooWide is why the folder at p is more than a project: a whole drive, or
// the home folder and what holds it, where every project and much else is.
func tooWide(p place) error {
	if len(p.names) == 0 {
		return errors.New("a whole drive can't go unmasked: choose a project's folder in it")
	}
	h, _ := os.UserHomeDir()
	home, ok := where(h)
	switch {
	case !ok:
		return errors.New("magpie can't find your home folder, so it can't tell a project from it")
	case !home.in(p):
		return nil
	case p.in(home):
		return errors.New("your home folder can't go unmasked: choose a project's folder in it")
	}
	return errors.New("your home folder is in that folder, so it can't go unmasked: choose a project's folder")
}

// Typed is a folder as a person types one, with ~ their home folder.
func Typed(raw string) (string, error) {
	if raw != "~" && !strings.HasPrefix(raw, "~/") && !(os.PathSeparator == '\\' && strings.HasPrefix(raw, `~\`)) {
		return raw, nil
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", errors.New("magpie can't tell where your home folder is")
	}
	return filepath.Join(home, raw[1:]), nil
}

// Add lists dir, and is its path as listed; already is whether the list had
// that folder, by this path or another.
func Add(dir string) (listed string, already bool, err error) {
	if dir, err = Check(dir); err != nil {
		return "", false, err
	}
	// the folders are looked at before the settings are held, which every
	// request reads
	s, err := settings.LoadChecked()
	if err != nil {
		return "", false, err
	}
	if was := same(s.UnmaskedProjects, dir); was != "" {
		return was, true, nil
	}
	err = settings.Edit(func(s *settings.Settings) error {
		if already = slices.Contains(s.UnmaskedProjects, dir); !already {
			s.UnmaskedProjects = append(slices.Clone(s.UnmaskedProjects), dir)
		}
		return nil
	})
	return dir, already, err
}

// Remove takes dir off the list, which may be gone from the disk since it
// was listed, and is what the list had: "" when it hadn't dir.
func Remove(dir string) (string, error) {
	s, err := settings.LoadChecked()
	if err != nil {
		return "", err
	}
	was := dir
	if !slices.Contains(s.UnmaskedProjects, was) {
		if was = filepath.Clean(dir); !slices.Contains(s.UnmaskedProjects, was) {
			if was = same(s.UnmaskedProjects, dir); was == "" {
				return "", nil
			}
		}
	}
	return was, settings.Edit(func(s *settings.Settings) error {
		s.UnmaskedProjects = slices.DeleteFunc(slices.Clone(s.UnmaskedProjects), func(l string) bool { return l == was })
		return nil
	})
}

// same is the folder of list that is dir itself, by whatever path.
func same(list []string, dir string) string {
	at, ok := where(dir)
	if !ok {
		return ""
	}
	for _, l := range list {
		if in, ok := where(l); ok && len(in.names) == len(at.names) && at.in(in) {
			return l
		}
	}
	return ""
}

// place is where a folder really is: its drive (or share) and the names
// from there down.
type place struct {
	drive string
	names []string
}

func placeOf(real string) place {
	drive := filepath.VolumeName(real)
	names := strings.FieldsFunc(real[len(drive):], func(r rune) bool { return r < 0x80 && os.IsPathSeparator(uint8(r)) })
	return place{drive, names}
}

// top is the path of p's first n names.
func (p place) top(n int) string {
	return p.drive + string(filepath.Separator) + strings.Join(p.names[:n], string(filepath.Separator))
}

// in is whether p is q or in it. Names that differ in their case, or in how
// an accent is written, are one name where the file system says it is one
// folder: it is asked, not guessed.
func (p place) in(q place) bool {
	n := len(q.names)
	if len(p.names) < n || !strings.EqualFold(p.drive, q.drive) {
		return false
	}
	exact := true
	for i, name := range q.names {
		if p.names[i] == name {
			continue
		}
		if exact = false; !strings.EqualFold(norm.NFC.String(p.names[i]), norm.NFC.String(name)) {
			return false
		}
	}
	return exact || oneFolder(p.top(n), q.top(n))
}

func oneFolder(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

// How long a folder is waited for, and how many that didn't answer are
// waited for at once.
var (
	patience = time.Second
	maxLate  = 16
)

type look struct {
	done chan struct{}
	late bool // not answered in time: nobody waits for it again
	at   place
	ok   bool
}

var (
	looksMu sync.Mutex
	looks   = map[string]*look{}
)

// where is the place of the folder dir names: false for a path that isn't
// whole, that uncpath refuses, and that is no folder here. A folder on a
// drive that stopped answering (a network one gone) is none after a second,
// and at once from then on until it answers: a request is masked, never
// held, and one goroutine waits however many ask.
func where(dir string) (place, bool) {
	return begin([]string{dir})[0].wait(time.Now().Add(patience))
}

// begin starts the look at each of dirs, nil for one not looked at.
func begin(dirs []string) []*look {
	out := make([]*look, len(dirs))
	looksMu.Lock()
	defer looksMu.Unlock()
	late := 0
	for _, l := range looks {
		if l.late {
			late++
		}
	}
	for i, dir := range dirs {
		if !filepath.IsAbs(dir) || strings.ContainsRune(dir, 0) || uncpath.Refusal(dir) != "" {
			continue
		}
		l := looks[dir]
		switch {
		case l != nil && l.late, l == nil && late >= maxLate:
			continue
		case l == nil:
			l = &look{done: make(chan struct{})}
			looks[dir] = l
			go func() {
				l.at, l.ok = resolve(dir)
				looksMu.Lock()
				delete(looks, dir)
				looksMu.Unlock()
				close(l.done)
			}()
		}
		out[i] = l
	}
	return out
}

// wait is what l found, once it has or it is till.
func (l *look) wait(till time.Time) (place, bool) {
	if l == nil {
		return place{}, false
	}
	select {
	case <-l.done: // found, whatever the time is
		return l.at, l.ok
	default:
	}
	t := time.NewTimer(time.Until(till))
	defer t.Stop()
	select {
	case <-l.done:
		return l.at, l.ok
	case <-t.C:
		looksMu.Lock()
		l.late = true
		looksMu.Unlock()
		return place{}, false
	}
}

// resolve reads the disk; a test holds it.
var resolve = func(dir string) (place, bool) {
	// not cleaned first: "link/.." is the folder above where the link goes
	real, err := proc.RealPath(dir)
	if err != nil || !filepath.IsAbs(real) {
		return place{}, false
	}
	if fi, err := os.Stat(real); err != nil || !fi.IsDir() {
		return place{}, false
	}
	return placeOf(real), true
}
