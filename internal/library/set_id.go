package library

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A set's id names the file its text is kept in, instruction-sets/<id>.md
// (setPath), and nothing else: unlike a server's or a skill's name it is
// written into no agent's file. So any id that is a plain file name on
// every system a sync carries it to is one, a space included. A library
// whose set was called "deepseek v3" read and wrote it here, and a WebDAV
// sync bringing it into another computer refused the whole library over
// the skills' rule, letters, digits, - and _ only (gandli on X).
const maxSetID = 200 // bytes: with ".md", inside every file system's 255

// setIDOK reports whether id can be a set's id: not empty, not a
// path, no character Windows keeps out of a file name, no space or dot at
// either end (Windows drops them, so two ids would name one file), no
// leading dot (a hidden file, or ..) and none of Windows' device names.
func setIDOK(id string) bool {
	if id == "" || len(id) > maxSetID || !utf8.ValidString(id) || strings.TrimFunc(id, unicode.IsSpace) != id ||
		strings.HasPrefix(id, ".") || strings.HasSuffix(id, ".") {
		return false
	}
	for _, r := range id {
		if unicode.IsControl(r) || strings.ContainsRune(`/\:*?"<>|`, r) {
			return false
		}
	}
	return !winDevice(id)
}

// winDevice is whether name, as a file's name before its extension, is
// one Windows keeps for a device: CON, NUL, COM1 and the like.
func winDevice(name string) bool {
	base, _, _ := strings.Cut(name, ".")
	switch base = strings.ToUpper(strings.TrimRight(base, " ")); base {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	return len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '0' && base[3] <= '9'
}

func checkSet(id string) error {
	if !setIDOK(id) {
		return fmt.Errorf("set name %q: it names the set's file, so it can't have / \\ : * ? \" < > | or start or end with a space or a dot", id)
	}
	return nil
}

// fixSetID is id as a set's id can be: id itself when it is one, else
// the same with every character no file name can have turned into -, the
// ends trimmed and cut to maxSetID. The same id always gives the same
// one, so a library synced from a computer that keeps the first finds
// the set it took in the time before.
func fixSetID(id string) string {
	if setIDOK(id) {
		return id
	}
	var b strings.Builder
	for _, r := range strings.ToValidUTF8(id, "-") {
		if unicode.IsControl(r) || strings.ContainsRune(`/\:*?"<>|`, r) {
			r = '-'
		}
		b.WriteRune(r)
	}
	s := b.String()
	for len(s) > maxSetID-8 { // room for withSetIDs' -2
		_, n := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-n]
	}
	s = strings.TrimFunc(s, func(r rune) bool { return unicode.IsSpace(r) || r == '.' })
	if s == "" || s == defaultSet || winDevice(s) {
		s = "set-" + s
	}
	return s
}

// withSetIDs is b with every set's id one a set can have (fixSetID), its
// text and the set on following it: one set's id never stops a sync or a
// restore taking in the rest. b itself is left as it is; when every id
// is one already, b is what comes back.
func (b *Bundle) withSetIDs() *Bundle {
	if b == nil || !slices.ContainsFunc(b.Instructions.Sets, func(s InstrSet) bool { return s.ID != defaultSet && !setIDOK(s.ID) }) {
		return b
	}
	c := *b
	c.Instructions.Sets = make([]InstrSet, 0, len(b.Instructions.Sets))
	c.Texts = maps.Clone(b.Texts)
	c.Subs = maps.Clone(b.Subs)
	used := map[string]bool{defaultSet: true}
	for _, s := range b.Instructions.Sets {
		if setIDOK(s.ID) {
			used[s.ID] = true
		}
	}
	moved := map[string]string{}
	for _, s := range b.Instructions.Sets {
		if s.ID == defaultSet || setIDOK(s.ID) {
			c.Instructions.Sets = append(c.Instructions.Sets, s)
			continue
		}
		to, ok := moved[s.ID]
		if !ok {
			base := fixSetID(s.ID)
			to = base
			for i := 2; used[to]; i++ {
				to = base + "-" + strconv.Itoa(i)
			}
			used[to] = true
			moved[s.ID] = to
			if text, ok := b.Texts[s.ID]; ok {
				delete(c.Texts, s.ID)
				c.Texts[to] = text
			}
			if subs, ok := b.Subs[s.ID]; ok {
				delete(c.Subs, s.ID)
				c.Subs[to] = subs
			}
		}
		s.ID = to
		c.Instructions.Sets = append(c.Instructions.Sets, s)
	}
	if to, ok := moved[b.Instructions.Active]; ok {
		c.Instructions.Active = to
	}
	return &c
}
