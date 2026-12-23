package library

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/skillscan"
)

// The skill check (狮子座 on Discord): what a skill's files tell an agent
// to do that its user would want to know before installing or keeping it.
// It reads the files on this computer only; nothing is sent anywhere, and
// nothing in the skill is changed. The page shows the findings where the
// user decides: the library's skill, the picks a source offers, and a
// market skill before it is added.

const (
	scanFilesMax = 400      // files of one skill read
	scanBytesMax = 16 << 20 // bytes of one skill read
)

// scanFolder checks the skill in root: every file the reader can open,
// and the head of every other one, which says whether it is a program.
// The folders installing it makes are left out, as the reader leaves
// them; hidden ones are read, since an agent can run what is in them.
func scanFolder(root string) *skillscan.Report {
	s := skillscan.New()
	left, files := scanBytesMax, 0
	addFolder(s, root, "", &left, &files)
	return s.Report()
}

// addFolder reads root's files into s, each by prefix and its place in
// root, as long as left (bytes) and files (read so far) are in the caps.
func addFolder(s *skillscan.Scanner, root, prefix string, left, files *int) {
	if s.Off() {
		return
	}
	var list []string
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if SkipInSkill(name) || installedDirs[name] {
				return filepath.SkipDir
			}
			return nil
		}
		if *files+len(list) >= scanFilesMax {
			return filepath.SkipAll
		}
		if !d.Type().IsRegular() || SkipInSkill(name) || fromInstall(name, false, true) {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		list = append(list, filepath.ToSlash(rel))
		return nil
	})
	slices.SortStableFunc(list, func(a, b string) int {
		if (a == "SKILL.md") != (b == "SKILL.md") {
			if a == "SKILL.md" {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	})
	for _, rel := range list {
		b := readHead(filepath.Join(root, filepath.FromSlash(rel)), min(skillFileMax, max(*left, 64)))
		*left -= len(b)
		*files++
		s.Add(prefix+rel, b)
	}
}

// readHead is the first n bytes of the file, ended at a line's end when
// there is more: a text file too big to read whole is read as far as
// that, a program by its first bytes.
func readHead(p string, n int) []byte {
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	b := make([]byte, n+1)
	got, _ := io.ReadFull(f, b)
	if got <= n {
		return b[:got]
	}
	b = b[:n]
	if i := bytes.LastIndexByte(b, '\n'); i > 0 {
		b = b[:i]
	}
	return b
}

// scanMemo keeps each skill's and plugin's report while its files are as
// they were: the Skills tab asks for all of them each time it is drawn.
var scanMemo reports

// reports are the checks' reports by key, each kept while its stamp is
// as it was.
type reports struct {
	mu   sync.Mutex
	m    map[string]scanEntry
	busy map[string]chan struct{} // the keys being read now, closed after
}

type scanEntry struct {
	stamp  string
	report *skillscan.Report
}

// get is key's report as of stamp: the one kept, else read's. A page
// opened again asks again while the first check of many skills runs, so
// one already being read is waited for, not read a second time beside it.
func (c *reports) get(key, stamp string, read func() *skillscan.Report) *skillscan.Report {
	c.mu.Lock()
	for {
		if e, ok := c.m[key]; ok && e.stamp == stamp && !e.report.Off {
			c.mu.Unlock()
			return e.report
		}
		other := c.busy[key]
		if other == nil {
			break
		}
		c.mu.Unlock()
		<-other
		c.mu.Lock()
	}
	done := make(chan struct{})
	if c.busy == nil {
		c.busy = map[string]chan struct{}{}
	}
	c.busy[key] = done
	c.mu.Unlock()
	var r *skillscan.Report
	defer func() {
		c.mu.Lock()
		if r != nil && !r.Off { // turned off mid-read: nothing to keep
			if c.m == nil {
				c.m = map[string]scanEntry{}
			}
			c.m[key] = scanEntry{stamp, r}
		}
		delete(c.busy, key)
		c.mu.Unlock()
		close(done)
	}()
	r = read()
	return r
}

// folderStamp is what changes when a file of the folder does: each one's
// place, size and time.
func folderStamp(root string) string {
	var b strings.Builder
	n := 0
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && p != root && (SkipInSkill(d.Name()) || installedDirs[d.Name()]) {
			return filepath.SkipDir
		}
		if n++; n > scanFilesMax*2 {
			return filepath.SkipAll
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		b.WriteString(p)
		b.WriteByte(0)
		b.WriteString(strconv.FormatInt(fi.Size(), 10))
		b.WriteByte(0)
		b.WriteString(strconv.FormatInt(fi.ModTime().UnixNano(), 10))
		b.WriteByte('\n')
		return nil
	})
	return b.String()
}

func scanLibrarySkill(name string) *skillscan.Report {
	return memoScan(name, realDir(skillDir(name)), scanFolder)
}

// offReport is a check's report while the user has it off (gandli on
// X): nothing read, nothing found, and nothing kept to stand for the
// check when it is on again.
func offReport() *skillscan.Report {
	return skillscan.New().Report()
}

// ScanSkill is the check of the library's skill by its name.
func ScanSkill(name string) (*skillscan.Report, error) {
	if err := checkName("skill", name); err != nil {
		return nil, err
	}
	if fi, err := os.Stat(realDir(skillDir(name))); err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("no skill called %s in the library", name)
	}
	return scanLibrarySkill(name), nil
}

// ScanSummary is what the Skills tab shows of a skill's check: whether it
// has warnings, and of what kinds.
type ScanSummary struct {
	Warns int      `json:"warns"`
	Notes int      `json:"notes"`
	Kinds []string `json:"kinds"`
}

// ScanSkills is every library skill's check, by name: the ones with
// nothing found are left out.
func ScanSkills() (map[string]ScanSummary, error) {
	l, err := load()
	if err != nil {
		return nil, err
	}
	out := map[string]ScanSummary{}
	for _, s := range l.Skills {
		if checkName("skill", s.Name) != nil {
			continue
		}
		if fi, err := os.Stat(realDir(skillDir(s.Name))); err != nil || !fi.IsDir() {
			continue
		}
		r := scanLibrarySkill(s.Name)
		if len(r.Findings) == 0 {
			continue
		}
		w := r.Warns()
		out[s.Name] = ScanSummary{Warns: w, Notes: len(r.Findings) - w, Kinds: r.Kinds()}
	}
	return out, nil
}

// ScanMarketSkill is the check of a market skill before it is added: its
// files are downloaded as installing it would (and kept for the install),
// and read here.
func ScanMarketSkill(source, id string) (*skillscan.Report, error) {
	return ScanMarketSkillCtx(context.Background(), source, id)
}

// ScanMarketSkillCtx is ScanMarketSkill whose download ctx stops.
func ScanMarketSkillCtx(ctx context.Context, source, id string) (*skillscan.Report, error) {
	if !skillscan.On() {
		return offReport(), nil
	}
	p, i, err := marketSkillCandidate(ctx, source, id)
	if err != nil {
		return nil, err
	}
	return scanFolder(filepath.Join(p.root, filepath.FromSlash(p.Candidates[i].Path))), nil
}

// scanCandidates is p with each skill it offers checked, for the picks.
func scanCandidates(p *Probe) *Probe {
	out := *p
	out.Candidates = slices.Clone(p.Candidates)
	for i, c := range out.Candidates {
		out.Candidates[i].Scan = scanFolder(filepath.Join(p.root, filepath.FromSlash(c.Path)))
	}
	return &out
}
