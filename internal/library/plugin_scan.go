package library

import (
	"fmt"
	"os"

	"github.com/yetone/magpie/internal/skillscan"
)

// The plugin check (gandli on X): the skill check's rules, read over a
// plugin's own files on this computer. A Claude Code plugin in the library
// is skills, hooks, commands and servers an agent runs, read as a skill
// is. An OpenCode plugin (the Plugins page) is a package magpie's plugin
// host runs with the sign-ins it serves, read in skillscan's plugin mode;
// what installing it fetched into its node_modules is left out, as a
// skill's is. Nothing is downloaded to read, sent, or changed.

// scanPackageFolder checks an OpenCode plugin's package in root.
func scanPackageFolder(root string) *skillscan.Report {
	s := skillscan.NewPlugin()
	left, files := scanBytesMax, 0
	addFolder(s, root, "", &left, &files)
	return s.Report()
}

// memoScan is root's report, read again only when a file of it changed.
func memoScan(key, root string, read func(string) *skillscan.Report) *skillscan.Report {
	if !skillscan.On() {
		return offReport()
	}
	stamp := folderStamp(root)
	scanMemo.Lock()
	e, ok := scanMemo.m[key]
	scanMemo.Unlock()
	if ok && e.stamp == stamp && !e.report.Off {
		return e.report
	}
	r := read(root)
	if !r.Off { // turned off mid-read: nothing to keep
		scanMemo.Lock()
		scanMemo.m[key] = scanEntry{stamp, r}
		scanMemo.Unlock()
	}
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

func scanLibraryPlugin(name string) *skillscan.Report {
	return memoScan("plugin\x00"+name, realDir(pluginDir(name)), scanFolder)
}

// ScanPlugin is the check of the library's Claude Code plugin by its
// name: the files it was installed with.
func ScanPlugin(name string) (*skillscan.Report, error) {
	if err := checkName("plugin", name); err != nil {
		return nil, err
	}
	if fi, err := os.Stat(realDir(pluginDir(name))); err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("no plugin called %s in the library", name)
	}
	return scanLibraryPlugin(name), nil
}

// ScanPlugins is every library plugin's check, by name: the ones with
// nothing found are left out.
func ScanPlugins() (map[string]ScanSummary, error) {
	l, err := load()
	if err != nil {
		return nil, err
	}
	out := map[string]ScanSummary{}
	for _, b := range l.Plugins {
		if checkName("plugin", b.Name) != nil {
			continue
		}
		if fi, err := os.Stat(realDir(pluginDir(b.Name))); err != nil || !fi.IsDir() {
			continue
		}
		if r := scanLibraryPlugin(b.Name); len(r.Findings) > 0 {
			out[b.Name] = SummaryOf(r)
		}
	}
	return out, nil
}

// scanPluginCandidates checks each plugin p offers whose files are in
// the probe's folder; one fetched from another repository when it is
// installed (Remote) isn't here to read.
func scanPluginCandidates(p *PluginProbe) {
	for i, c := range p.Candidates {
		if c.dir == "" || c.Remote {
			continue
		}
		if fi, err := os.Stat(c.dir); err == nil && fi.IsDir() {
			p.Candidates[i].Scan = scanFolder(c.dir)
		}
	}
}

// scanPackage is the plugin check of a Pi package where Pi installed it on
// this computer (gandli on X): code Pi runs as the OpenCode plugin host
// runs a plugin's, read in plugin mode, nil when it has no warning. Pi's
// `pi install` fetches and lists a package in one step, so the check is
// of what is installed. A Pi in WSL isn't read.
func (p piPlace) scanPackage(pk PiPackage) *skillscan.Report {
	if p.root != "" {
		return nil
	}
	d := p.packageDir(pk)
	if d == "" {
		return nil
	}
	if r := memoScan("pi\x00"+d, d, scanPackageFolder); r.Warns() > 0 {
		return r
	}
	return nil
}
