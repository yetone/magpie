package library

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/skillscan"
	"github.com/yetone/magpie/internal/termsafe"
)

// What is installed from the internet is what the user was shown (#11227).
// The lists of a repository's skills, plugins and subagents say what the
// check found in each, and the install that follows takes the same
// download. Other installs took what nobody had read: a plugin of the
// Claude market, one a marketplace keeps in another repository (its list
// reads only the marketplace's entry), one named in a terminal, and
// anything picked from a list left open past probeLife, whose download was
// made again. So an install reads what it fetched, and one that warns of
// something the user wasn't shown is refused with nothing written, until
// it is asked for with those warnings seen.
//
// A folder on this computer is the user's own: it is installed as it is,
// and its warnings are said on its row.

// UnseenError is an install refused for the warnings of what it fetched
// that the user wasn't shown. Nothing was written.
type UnseenError struct {
	Held []HeldUpdate
}

// Seen is what the install is asked for with once they were shown.
func (e *UnseenError) Seen() string {
	var all []string
	for _, h := range e.Held {
		all = append(all, h.Seen)
	}
	return strings.Join(all, ",")
}

func (e *UnseenError) Error() string {
	var names []string
	n := 0
	for _, h := range e.Held {
		names = append(names, oneLine(h.Name))
		n += len(h.Report.Findings) + h.Report.More
	}
	at := ""
	if h := e.Held[0]; len(h.Report.Findings) > 0 {
		f := h.Report.Findings[0]
		if at = oneLine(f.File); f.Line > 0 {
			at += fmt.Sprintf(":%d", f.Line)
		}
	}
	if n == 1 {
		return fmt.Sprintf("%s isn't installed: the safety check has a warning of it that wasn't shown yet (%s)", names[0], at)
	}
	return fmt.Sprintf("nothing is installed: the safety check has %d warnings that weren't shown yet, of %s (first %s)", n, strings.Join(names, ", "), at)
}

// oneLine is a name its repository chose as one line fit for a terminal.
func oneLine(s string) string {
	return strings.Join(strings.Fields(termsafe.Text(s)), " ")
}

// unseen gathers what an install would bring that the user wasn't shown.
type unseen struct {
	seen map[string]bool
	held []HeldUpdate
}

// newUnseen is the check of an install asked for with seen, the Seen of
// each warning shown before, by comma.
func newUnseen(seen string) *unseen {
	u := &unseen{seen: map[string]bool{}}
	for _, s := range strings.Split(seen, ",") {
		if s = strings.TrimSpace(s); s != "" {
			u.seen[s] = true
		}
	}
	return u
}

// take reads one the install would write: now is all the check says of it,
// had what the user knows of it already, nil for nothing.
func (u *unseen) take(name string, had, now *skillscan.Report) {
	if had == nil {
		had = &skillscan.Report{}
	}
	if h := freshUpdate(name, had, now); h != nil && !u.seen[h.Seen] {
		u.held = append(u.held, *h)
	}
}

func (u *unseen) err() error {
	if len(u.held) == 0 {
		return nil
	}
	return &UnseenError{Held: u.held}
}

// showedAll notes, on the kept download at root, that its list was given
// to the user with the check of each one in it; showedOne, that the check
// of the one at path was. While the check is off nothing is shown.
func showedAll(root string) { noteShown(root, func(e *probeEntry) { e.shown = true }) }

func showedOne(root, path string) {
	noteShown(root, func(e *probeEntry) {
		if e.read == nil {
			e.read = map[string]bool{}
		}
		e.read[path] = true
	})
}

func noteShown(root string, note func(*probeEntry)) {
	if !skillscan.On() {
		return
	}
	probes.Lock()
	defer probes.Unlock()
	for _, e := range probes.m {
		if e.p.root == root {
			note(e)
		}
	}
}

// wasShown is whether the user was given the check of the one at path of
// this very download. One made again, once the list's own was removed
// (probeLife), was shown to no one.
func wasShown(root, path string) bool {
	probes.Lock()
	defer probes.Unlock()
	for _, e := range probes.m {
		if e.p.root == root && (e.shown || path != "" && e.read[path]) {
			return true
		}
	}
	return false
}

// skillsUnseen is the refusal of the skills at paths of p for the warnings
// the user wasn't shown, nil to install them. One the library has already
// from there is left as it is by the install, so it isn't read.
func skillsUnseen(p *Probe, paths []string, seen string) error {
	if !skillscan.On() || !p.src.remote() {
		return nil
	}
	l, err := loadLocked()
	if err != nil {
		return err
	}
	u := newUnseen(seen)
	for _, c := range p.Candidates {
		if !slices.Contains(paths, c.Path) || wasShown(p.root, c.Path) {
			continue
		}
		from := filepath.Join(p.root, filepath.FromSlash(c.Path))
		if l.hadSkill(p.src, c, from) == nil {
			u.take(c.Name, nil, scanWhole(from, ""))
		}
	}
	return u.err()
}

// pluginUnseen reads a plugin fetched into dir for a first install. shown
// is whether the user was given the list it was picked from with its check:
// of a plugin in another repository, that is what the marketplace says of
// it, and the plugin itself was read by no one. What the library's own from
// there, installed again, warns of already is no news either.
func (u *unseen) pluginUnseen(input, name, dir, entry string, remote, shown bool) error {
	if !skillscan.On() || shown && !remote {
		return nil
	}
	l, err := loadLocked()
	if err != nil {
		return err
	}
	var had *skillscan.Report
	if b := l.plugin(name); b != nil && b.Source == input && !b.Pending {
		had = scanPluginWhole(realDir(pluginDir(name)), "", b.Entry)
	} else if shown && entry != "" {
		s := skillscan.NewAll()
		s.Add(marketRead, []byte(entry))
		had = s.Report()
	}
	u.take(name, had, scanPluginWhole(dir, "", entry))
	return nil
}

// subagentsUnseen is skillsUnseen of the subagents picked from p, which an
// import adds, or puts in the place of the text the library has.
func subagentsUnseen(p *SubagentProbe, picked []SubagentCandidate, seen string) error {
	if !skillscan.On() || !p.src.remote() || wasShown(p.root, "") {
		return nil
	}
	l, err := loadLocked()
	if err != nil {
		return err
	}
	q := *p
	q.Candidates = slices.Clone(picked)
	l.markSubagents(&q)
	whole := func(s *Subagent) *skillscan.Report {
		r := skillscan.NewAll()
		r.Add(s.Name+".md", ownSubagentFile(s))
		return r.Report()
	}
	u := newUnseen(seen)
	for _, c := range q.Candidates {
		name := c.Name
		if c.As != "" {
			name = c.As
		}
		switch c.State {
		case "have", "edited": // left as they are
		case "update":
			u.take(name, whole(l.subagent(name)), whole(c.s))
		default:
			u.take(name, nil, whole(c.s))
		}
	}
	return u.err()
}
