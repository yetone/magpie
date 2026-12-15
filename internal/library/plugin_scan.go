package library

import (
	"fmt"
	"os"

	"github.com/yetone/magpie/internal/skillscan"
)

// The plugin check (gandli on X): the skill check's rules, read over a
// plugin's own files on this computer. An OpenCode plugin (the Plugins
// page) is a package magpie's plugin host runs with the sign-ins it
// serves, read in skillscan's plugin mode; what installing it fetched
// into its node_modules is left out, as a skill's is. Nothing is
// downloaded to read, sent, or changed.

// scanPackageFolder checks an OpenCode plugin's package in root.
func scanPackageFolder(root string) *skillscan.Report {
	s := skillscan.NewPlugin()
	left, files := scanBytesMax, 0
	addFolder(s, root, "", &left, &files)
	return s.Report()
}

// memoScan is root's report, read again only when a file of it changed.
func memoScan(key, root string, read func(string) *skillscan.Report) *skillscan.Report {
	stamp := folderStamp(root)
	scanMemo.Lock()
	e, ok := scanMemo.m[key]
	scanMemo.Unlock()
	if ok && e.stamp == stamp {
		return e.report
	}
	r := read(root)
	scanMemo.Lock()
	scanMemo.m[key] = scanEntry{stamp, r}
	scanMemo.Unlock()
	return r
}

// ScanPackage is the check of the OpenCode plugin's package in dir (the
// folder it was installed to, or the user's own folder).
func ScanPackage(dir string) (*skillscan.Report, error) {
	root := realDir(dir)
	if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("no plugin package at %s", dir)
	}
	return memoScan("package\x00"+root, root, scanPackageFolder), nil
}

// SummaryOf is what a row shows of a report.
func SummaryOf(r *skillscan.Report) ScanSummary {
	w := r.Warns()
	return ScanSummary{Warns: w, Notes: len(r.Findings) - w, Kinds: r.Kinds()}
}
