package library

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/skillscan"
)

// The plugin check (gandli on X): the skill check's rules, read over a
// plugin's own files on this computer. A Claude Code plugin in the library
// is skills, hooks, commands and servers an agent runs, read as a skill
// is. An OpenCode plugin (the Plugins page) is a package magpie's plugin
// host runs with the sign-ins it serves, read in skillscan's plugin mode;
// what installing it fetched into its node_modules is left out, as a
// skill's is. Nothing is downloaded to read, sent, or changed.

// scanPackageFolder checks an OpenCode plugin's package in root, or the
// one file a plugin is (./alias.middleware.js).
func scanPackageFolder(root string) *skillscan.Report {
	r := newRead(skillscan.NewPlugin())
	r.code = true
	if fi, err := os.Stat(root); err == nil && fi.Mode().IsRegular() {
		r.file(root, filepath.Base(root))
	} else {
		r.folder(root, "")
	}
	return r.report()
}

// memoScan is root's report, read again only when a file of it changed.
func memoScan(key, root string, read func(string) *skillscan.Report) *skillscan.Report {
	if !skillscan.On() {
		return offReport()
	}
	return scanMemo.get(key, folderStamp(root), func() *skillscan.Report { return read(root) })
}

// ScanPackage is the check of the OpenCode plugin's package in dir (the
// folder it was installed to, or the user's own folder or file). Of a
// plugin that is one file, that file is read, and not what it imports from
// beside it: the folder it is in may be the user's Downloads.
func ScanPackage(dir string) (*skillscan.Report, error) {
	root := realDir(dir)
	if fi, err := os.Stat(root); err != nil || !fi.IsDir() && !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("no plugin package at %s", dir)
	}
	return memoScan("package\x00"+root, root, scanPackageFolder), nil
}

// HoldPackage has an add of a plugin new here, made with the context it
// gives, read the plugin check over the package bun just fetched, with its
// install scripts off and before anything loads it, and hold it back
// (taken out again) when the check warns of more than the seen the user
// installed past: the Plugins page and magpie plugin add show what it
// found, and the add made again sends their count. Its report goes in
// *held.
func HoldPackage(ctx context.Context, seen int, held **skillscan.Report) context.Context {
	return plugin.WithHold(ctx, func(target string) error {
		rep, err := ScanPackage(target)
		if err != nil || rep.Warns() <= seen {
			// a package that can't be read is the add's to refuse
			return nil
		}
		*held = rep
		return fmt.Errorf("the plugin check found %d warnings", rep.Warns())
	})
}

// SummaryOf is what a row shows of a report.
func SummaryOf(r *skillscan.Report) ScanSummary {
	w := r.Warns()
	return ScanSummary{Warns: w, Notes: len(r.Findings) - w, Kinds: r.Kinds()}
}

// scanClaudePlugin is scanFolder for a Claude Code plugin's folder, whose
// scripts are often one large bundle.
// entry is what its marketplace says of it (pluginEntry).
func scanClaudePlugin(root, entry string) *skillscan.Report {
	return newRead(skillscan.New()).plugin(root, entry)
}

func scanLibraryPlugin(b *Plugin) *skillscan.Report {
	return memoScan("plugin\x00"+b.Name+"\x00"+b.Entry, realDir(pluginDir(b.Name)), func(root string) *skillscan.Report {
		return scanClaudePlugin(root, b.Entry)
	})
}

// ScanPlugin is the check of the library's Claude Code plugin by its
// name: the files it was installed with, and what its marketplace's entry
// gave it.
func ScanPlugin(name string) (*skillscan.Report, error) {
	if err := checkName("plugin", name); err != nil {
		return nil, err
	}
	if fi, err := os.Stat(realDir(pluginDir(name))); err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("no plugin called %s in the library", name)
	}
	l, err := load()
	if err != nil {
		return nil, err
	}
	b := l.plugin(name)
	if b == nil {
		b = &Plugin{Name: name}
	}
	return scanLibraryPlugin(b), nil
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
		if r := scanLibraryPlugin(b); len(r.Findings) > 0 {
			out[b.Name] = SummaryOf(r)
		}
	}
	return out, nil
}

// scanPluginCandidates checks each plugin p offers whose files are in
// the probe's folder; one fetched from another repository when it is
// installed (Remote) isn't here to read, and has a report only when what
// the marketplace itself says of it has something found.
//
// Any number of its entries can name one folder, which is read once.
func scanPluginCandidates(p *PluginProbe) {
	room := newScanRoom()
	said := func(entry string) *skillscan.Report {
		if entry == "" {
			return nil
		}
		return room.read(func(r *folderRead) *skillscan.Report { return r.entry(entry) })
	}
	folders := map[string]*skillscan.Report{}
	listed := 0
	for i, c := range p.Candidates {
		var rep *skillscan.Report
		if c.Remote {
			if rep = said(pluginEntry(c.over)); rep == nil || len(rep.Findings) == 0 {
				continue
			}
		} else if c.dir == "" {
			continue
		} else {
			dir := filepath.Clean(c.dir)
			had, ok := folders[dir]
			if !ok {
				if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
					had = room.read(func(r *folderRead) *skillscan.Report { return r.plugin(dir, "") })
				}
				folders[dir] = had
			}
			if had == nil {
				continue
			}
			rep = had.With(said(pluginEntry(c.over)))
		}
		if listed += len(rep.Findings); listed > scanListMost {
			rep = rep.First(scanListFew)
		}
		p.Candidates[i].Scan = rep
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
