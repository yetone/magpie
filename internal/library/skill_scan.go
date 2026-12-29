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
	scanFilesMax = 2000     // files of one skill read, its images and the like aside
	scanBytesMax = 16 << 20 // bytes of one skill read
	scanWalkMax  = 4000     // files of an installed one looked at
)

// scanFolder checks the skill in root: every file the reader can open,
// and the head of every other one, which says whether it is a program.
// The folders installing it makes are left out, as the reader leaves
// them; hidden ones are read, since an agent can run what is in them.
func scanFolder(root string) *skillscan.Report {
	r := newRead(skillscan.New())
	r.folder(root, "")
	return r.report()
}

// scanFetched is scanFolder for one as its author gives it, before it is
// installed: the packages it comes with (node_modules, a venv) and its
// lock files are its author's then, not what installing it made.
func scanFetched(root string) *skillscan.Report {
	r := newRead(skillscan.New())
	r.fetched = true
	r.folder(root, "")
	return r.report()
}

// readHead is the first n bytes of the file, ended at a line's end when
// there is more: a text file too big to read whole is read as far as
// that, a program by its first bytes.
func readHead(p string, n int) []byte {
	b, more := headOf(p, n)
	if i := bytes.LastIndexByte(b, '\n'); more && i > 0 {
		b = b[:i]
	}
	return b
}

// headOf is the first n bytes of the file, and whether there is more.
func headOf(p string, n int) ([]byte, bool) {
	f, err := os.Open(p)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	b := make([]byte, n+1)
	got, _ := io.ReadFull(f, b)
	if got <= n {
		return b[:got], false
	}
	return b[:n], true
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
		if n++; n > scanWalkMax*2 {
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
	path := p.Candidates[i].Path
	r := scanFetched(filepath.Join(p.root, filepath.FromSlash(path)))
	showedOne(p.root, path)
	return r, nil
}

// scanCandidates is p with each skill it offers checked, for the picks.
func scanCandidates(p *Probe) *Probe {
	out := *p
	out.Candidates = slices.Clone(p.Candidates)
	room, listed := newScanRoom(), 0
	for i, c := range out.Candidates {
		rep := room.read(func(r *folderRead) *skillscan.Report {
			r.folder(filepath.Join(p.root, filepath.FromSlash(c.Path)), "")
			return r.report()
		})
		if listed += len(rep.Findings); listed > scanListMost {
			rep = rep.First(scanListFew)
		}
		out.Candidates[i].Scan = rep
	}
	return &out
}
