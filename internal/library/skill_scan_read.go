package library

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/skillscan"
)

// folderRead is one check's reading of the files it covers. It has caps,
// and what they leave out is said (skillscan.Unread): a skill's packages,
// its files past the cap or a script's second megabyte are installed as
// the rest is, and code put there went past the check without a word.
type folderRead struct {
	s     *skillscan.Scanner
	left  int // bytes it may still read
	files int // files read so far
	// fetched: the folder is as its author gives it (scanFetched)
	fetched bool
	// code: a plugin's or a server's code, whose bundles are often larger
	// than the caps: what wasn't read is a note
	code bool
	// had is a folder whose files are known already: one that is the same
	// there is left out
	had    string
	unread []skillscan.Finding
}

func newRead(s *skillscan.Scanner) *folderRead {
	return &folderRead{s: s, left: scanBytesMax}
}

// report says what wasn't read, after what was found in the rest, and is
// what was found.
func (r *folderRead) report() *skillscan.Report {
	r.s.Put(r.unread...)
	r.unread = nil
	return r.s.Report()
}

// folder reads root's files, each called by prefix and its place in root:
// SKILL.md, then what an agent could run or be told by, then the data.
func (r *folderRead) folder(root, prefix string) {
	if r.s.Off() {
		return
	}
	var list, packages []string
	past := "" // the first file of an installed one's not looked at
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root {
			return nil
		}
		name := d.Name()
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if SkipInSkill(name) || installedDirs[name] {
				// what a copy of the skill leaves out isn't installed
				if r.fetched && !skipSkillEntry(name, true) {
					packages = append(packages, rel)
				}
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || SkipInSkill(name) || fromInstall(name, false, !r.fetched) {
			return nil
		}
		if !r.fetched && len(list) >= scanWalkMax {
			past = rel
			return filepath.SkipAll
		}
		list = append(list, rel)
		return nil
	})
	rank := func(rel string) int {
		switch {
		case rel == "SKILL.md":
			return 0
		case skillscan.Follows(rel):
			return 1
		}
		return 2
	}
	slices.SortStableFunc(list, func(a, b string) int {
		if ra, rb := rank(a), rank(b); ra != rb {
			return ra - rb
		}
		return strings.Compare(a, b)
	})
	for _, rel := range packages {
		n, sum := r.sizeOf(filepath.Join(root, filepath.FromSlash(rel)))
		r.miss(prefix+rel+"/", skillscan.Warn, size(n), sum)
	}
	if past != "" {
		n, sum := r.sizeOf(filepath.Join(root, filepath.FromSlash(past)))
		level := skillscan.Warn
		if r.code {
			level = skillscan.Note
		}
		r.miss(prefix+past, level, size(n), sum)
	}
	for _, rel := range list {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if r.had != "" {
			if same, _ := sameFile(p, filepath.Join(r.had, filepath.FromSlash(rel))); same {
				continue
			}
		}
		r.file(p, prefix+rel)
	}
}

// file reads the file at p, called rel, as far as the caps let it.
func (r *folderRead) file(p, rel string) {
	if r.s.Off() {
		return
	}
	head, _ := headOf(p, 8<<10)
	if skillscan.IsData(rel, head) {
		return
	}
	if skillscan.IsProgram(head) {
		r.s.Add(rel, head)
		return
	}
	all := int64(len(head))
	if fi, err := os.Stat(p); err == nil {
		all = fi.Size()
	}
	level := skillscan.Warn
	if r.code || !skillscan.Follows(rel) {
		level = skillscan.Note
	}
	if r.files >= scanFilesMax || r.left <= 0 {
		_, sum := r.sizeOf(p)
		r.miss(rel, level, size(all), sum)
		return
	}
	b := readHead(p, min(skillFileMax, r.left))
	r.left -= len(b)
	r.files++
	r.s.Add(rel, b)
	if int64(len(b)) < all {
		_, sum := r.sizeOf(p)
		r.miss(rel, level, size(int64(len(b)))+" / "+size(all), sum)
	}
}

func (r *folderRead) miss(rel, level, much, sum string) {
	r.unread = append(r.unread, skillscan.NotRead(rel, level, much, sum))
}

// sizeOf is how much is in the file or folder p and, for a scan of two
// versions (NewAll), what its content is known by.
func (r *folderRead) sizeOf(p string) (int64, string) {
	total, h := int64(0), sha256.New()
	filepath.WalkDir(p, func(f string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if fi, err := d.Info(); err == nil && d.Type().IsRegular() {
			total += fi.Size()
		}
		if !r.s.All() {
			return nil
		}
		rel, _ := filepath.Rel(p, f)
		fmt.Fprintf(h, "%q %v\n", filepath.ToSlash(rel), d.Type())
		if !d.Type().IsRegular() {
			t, _ := os.Readlink(f)
			fmt.Fprintf(h, "%q\n", t)
			return nil
		}
		one := sha256.New()
		if in, err := os.Open(f); err == nil {
			io.Copy(one, in)
			in.Close()
		}
		h.Write(one.Sum(nil))
		return nil
	})
	if !r.s.All() {
		return total, ""
	}
	return total, hex.EncodeToString(h.Sum(nil))
}
