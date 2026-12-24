package gateway

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/artifact"
)

// What the viewer is shown of a draft on a visitor's thread before it is
// used: the lines that change in each file, with nothing in them that
// doesn't show.

const (
	diffNear = 3    // the unchanged lines shown around a change
	diffLong = 400  // the characters past which a line has what is the same in both left out
	diffTail = 120  // what is shown of that on either side
	diffMost = 4000 // the most lines changed in a file, and
	diffText = 2 << 20
)

// draftFile is one file's change.
type draftFile struct {
	Name string `json:"name"`
	// Much: more changed than can be shown, so there are no Rows
	Much bool       `json:"much,omitempty"`
	Rows []draftRow `json:"rows,omitempty"`
}

// draftRow is a line of it: kept ("="), taken out ("-"), put in ("+"), or N
// kept ones left out ("…"). Before and After count the characters left out
// at a long line's ends, the same in both.
type draftRow struct {
	Kind   string `json:"k"`
	Text   string `json:"t,omitempty"`
	N      int    `json:"n,omitempty"`
	Before int    `json:"before,omitempty"`
	After  int    `json:"after,omitempty"`
}

// draftError is why a draft can't be shown or used, as the shell says it.
func draftError(err error) error {
	if errors.Is(err, artifact.ErrDraftOld) {
		return &artifact.CommentError{Code: "changed", Message: err.Error()}
	}
	return err
}

// draftChanges is the draft on visitor's thread tid beside the version it
// changes, with the sum that using it takes.
func draftChanges(id, tid string) (any, error) {
	d, err := artifact.ReadDraft(id, tid)
	if err != nil {
		return nil, draftError(err)
	}
	files := []draftFile{}
	for _, name := range slices.Sorted(maps.Keys(d.Files)) {
		at := name
		if name == artifact.Page {
			at = ""
		}
		where, _, err := artifact.File(id, d.Version, at)
		if err != nil {
			return nil, err
		}
		was, err := os.ReadFile(where)
		if err != nil {
			return nil, err
		}
		rows, ok := diffRows(string(was), string(d.Files[name]))
		if ok && len(rows) == 0 {
			continue
		}
		f := draftFile{Name: shownText(name), Much: !ok, Rows: rows}
		if name == artifact.Page {
			files = slices.Insert(files, 0, f)
			continue
		}
		files = append(files, f)
	}
	out := map[string]any{"version": d.Version, "files": files}
	// one that isn't shown whole can't be used (artifact.UseDraft)
	if !slices.ContainsFunc(files, func(f draftFile) bool { return f.Much }) {
		out["sum"] = d.Sum
	}
	return out, nil
}

// diffRows are the lines that change from was to now, or false when there
// are more than can be looked through.
func diffRows(was, now string) ([]draftRow, bool) {
	if was == now {
		return nil, true
	}
	if allCRLF(was) && allCRLF(now) {
		was, now = strings.ReplaceAll(was, "\r\n", "\n"), strings.ReplaceAll(now, "\r\n", "\n")
	}
	a, b := strings.Split(was, "\n"), strings.Split(now, "\n")
	ops, ok := myers(a, b, diffMost)
	if !ok {
		return nil, false
	}
	near := make([]bool, len(ops))
	for i, op := range ops {
		if op.kind != '=' {
			for j := max(0, i-diffNear); j <= min(len(ops)-1, i+diffNear); j++ {
				near[j] = true
			}
		}
	}
	var rows []draftRow
	size := 0
	add := func(r draftRow) {
		rows, size = append(rows, r), size+len(r.Text)
	}
	for i := 0; i < len(ops) && size <= diffText; {
		if ops[i].kind == '=' {
			n := i
			for n < len(ops) && ops[n].kind == '=' && !near[n] {
				n++
			}
			if n > i {
				add(draftRow{Kind: "…", N: n - i})
				i = n
				continue
			}
			add(diffLine("=", a[ops[i].ai], "", true))
			i++
			continue
		}
		var out, in []string
		for ; i < len(ops) && ops[i].kind != '='; i++ {
			if ops[i].kind == '-' {
				out = append(out, a[ops[i].ai])
			} else {
				in = append(in, b[ops[i].bi])
			}
		}
		for j, l := range out {
			other, paired := lineAt(in, j)
			add(diffLine("-", l, other, paired))
		}
		for j, l := range in {
			other, paired := lineAt(out, j)
			add(diffLine("+", l, other, paired))
		}
	}
	return rows, size <= diffText
}

func lineAt(ls []string, i int) (string, bool) {
	if i < len(ls) {
		return ls[i], true
	}
	return "", false
}

func allCRLF(s string) bool {
	n := strings.Count(s, "\n")
	return n > 0 && n == strings.Count(s, "\r\n")
}

// diffLine is line l of kind, beside the one it replaces or is replaced by.
// What a long one has in common with that at its ends is left out, and
// counted; all of a kept one is in common with itself.
func diffLine(kind, l, other string, paired bool) draftRow {
	r := draftRow{Kind: kind, Text: l}
	if paired && len(l) > diffLong {
		pre, suf := 0, 0
		if kind == "=" {
			suf = len(l) - diffTail
		} else {
			for pre < len(l) && pre < len(other) && l[pre] == other[pre] {
				pre++
			}
			for suf < len(l)-pre && suf < len(other)-pre && l[len(l)-1-suf] == other[len(other)-1-suf] {
				suf++
			}
			pre, suf = max(0, pre-diffTail), max(0, suf-diffTail)
		}
		for pre > 0 && !utf8.RuneStart(l[pre]) {
			pre--
		}
		for suf > 0 && !utf8.RuneStart(l[len(l)-suf]) {
			suf--
		}
		r.Text, r.Before, r.After = l[pre:len(l)-suf], utf8.RuneCountInString(l[:pre]), utf8.RuneCountInString(l[len(l)-suf:])
	}
	r.Text = shownText(r.Text)
	return r
}

// shownText is s with each character that shows as nothing, as a plain space
// or as an order for what is around it, named by its number. A mark shows on
// the letter before it (ガ and é written as two, ที่), three of them at most:
// more would reach over the lines around.
func shownText(s string) string {
	var b strings.Builder
	marks := 0 // that may come here
	for _, r := range s {
		switch {
		case marks > 0 && unicode.Is(unicode.M, r) && r <= 0xffff && !unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector):
			marks--
		case r != ' ' && r != '\t' && (blankWord(r) || unicode.In(r, unicode.Cc, unicode.Cf, unicode.Co, unicode.Zs)):
			marks = 0
			fmt.Fprintf(&b, "⟨U+%04X⟩", r)
			continue
		case unicode.IsLetter(r):
			marks = 3
		default:
			marks = 0
		}
		b.WriteRune(r)
	}
	return b.String()
}
