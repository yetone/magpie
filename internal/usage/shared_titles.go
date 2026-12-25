package usage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filememo"
)

// The titles of the other computers' sessions, where they share them
// (davsync's titles_share.go): kept beside that computer's days, as
// OthersDir()/<id>/titles, and gone with them (DropAllShared). They name
// that computer's requests on the Usage page.

// SharedTitles is one computer's session titles as it shares them, masked:
// by "agent:session", as its calls name the session.
type SharedTitles struct {
	Computer string            `json:"computer"`
	Titles   map[string]string `json:"titles"`
}

// what is taken of another computer's file at most
const (
	sharedTitleLen = 200
	sharedTitleKey = 512
)

func titlesFile(computer string) string { return filepath.Join(OthersDir(), computer, "titles") }

// KeepSharedTitles keeps another computer's titles here, over the ones kept
// before.
func KeepSharedTitles(t SharedTitles) error {
	if !validID(t.Computer) {
		return os.ErrInvalid
	}
	kept := SharedTitles{Computer: t.Computer, Titles: make(map[string]string, len(t.Titles))}
	for k, v := range t.Titles {
		if v = oneLine(v); v != "" && len(k) <= sharedTitleKey {
			kept.Titles[k] = v
		}
	}
	b, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	f := titlesFile(t.Computer)
	if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
		return err
	}
	if err := edit.WriteAtomic(f, b); err != nil {
		return err
	}
	return os.Chmod(f, 0o600)
}

func oneLine(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, "")))
	if utf8.RuneCountInString(s) > sharedTitleLen {
		s = string([]rune(s)[:sharedTitleLen]) + "…"
	}
	return s
}

// SharedTitlesKept are the computers whose titles are kept here.
func SharedTitlesKept() []string {
	var out []string
	cs, _ := os.ReadDir(OthersDir())
	for _, c := range cs {
		if _, err := os.Lstat(titlesFile(c.Name())); err == nil && validID(c.Name()) {
			out = append(out, c.Name())
		}
	}
	return out
}

// DropSharedTitles lets another computer's titles go.
func DropSharedTitles(computer string) error {
	if !validID(computer) {
		return nil
	}
	if err := os.Remove(titlesFile(computer)); err != nil && !os.IsNotExist(err) {
		return err
	}
	if latestDay(computer) == "" {
		os.Remove(filepath.Join(OthersDir(), computer)) // empty, or it stays
	}
	return nil
}

// SharedTitlesOf are the titles another computer shares, by "agent:session"
// as its calls name the session; none when it shares none or they can't be
// read. They are the kept ones: not to be written to.
func SharedTitlesOf(computer string) map[string]string {
	if !validID(computer) {
		return nil
	}
	ts, err := filememo.Read("shared-titles", titlesFile(computer), func(b []byte) (map[string]string, error) {
		var t SharedTitles
		err := json.Unmarshal(b, &t)
		return t.Titles, err
	})
	if err != nil {
		return nil
	}
	return ts
}
