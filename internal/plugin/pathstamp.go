package plugin

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// A plugin added by its path (a file or folder of the user's own, as a
// plugin's author has it while writing it) is loaded by the host as it
// was when the host started. An edit to it went unseen until magpie was
// quit and opened again (yansheng1003 on X: "每次改了需要重新magpie"), so
// what the host loaded is looked at as plugins.json is (checkList): once
// its files change, the host is started again with them, as the
// middleware already is (middleware.stamp).

// pathsEvery is how often the path plugins' files are looked at: checkList
// runs on every call to a plugin, and a folder is walked.
var pathsEvery = time.Second

// pathsMax bounds the files looked at in one plugin's folder: a path
// plugin pointed at a large tree is seen changing in its first files only.
const pathsMax = 2000

var pathsSeen struct {
	sync.Mutex
	at    time.Time
	list  string // plugins.json's stamp the paths were found under
	files int    // hostFiles.gen they were found under
	stamp string
	parts map[string]string // each plugin's part of stamp, by spec
}

// hostFiles are, for each plugin added by its path, the files of its
// folder the last host to load it loaded as modules (Loaded.Files): the
// plugin's code. Only they, and its package.json, are looked at for an
// edit. Its folder holds more than its code: a plugin writes its own
// files there as it runs (the data its panel reads, a cache), and when
// every file was looked at, such a write started the host again, which
// ran the plugin, which wrote it again, every few seconds for hours,
// every other plugin started again with it (lzyleo on Discord). A plugin
// not loaded yet, or one that didn't load, has every file looked at.
var hostFiles struct {
	sync.Mutex
	of  map[string][]string
	gen int
}

// forgetFiles forgets what every host loaded (hostFiles).
func forgetFiles() {
	hostFiles.Lock()
	if len(hostFiles.of) > 0 {
		hostFiles.of = nil
		hostFiles.gen++
	}
	hostFiles.Unlock()
}

// seenStamp is what the host loaded the plugins from: plugins.json and
// what is installed (listStamp), and the files of the plugins added by
// their path.
func seenStamp() string { s, _ := seenStampParts(); return s }

// seenStampHeld is seenStamp with plugins.json and what is installed looked
// at once a request (listStampHeld).
func seenStampHeld() string {
	ls := listStampHeld()
	ps, _ := pathsStampPartsAt(ls)
	return ls + "|" + ps
}

// seenStampParts is seenStamp and each path plugin's part of it.
func seenStampParts() (string, map[string]string) {
	// plugins.json and bun's files are looked at once for both halves:
	// each was four stats, and every request a plugin serves (get) and
	// every list of the plugins (Cached) asks for this
	ls := listStamp()
	ps, parts := pathsStampPartsAt(ls)
	return ls + "|" + ps, parts
}

// pathsStamp is the files of every plugin on in plugins.json that was
// added by its path: their names, times and sizes. Walked at most once a
// pathsEvery, unless plugins.json or what the host loaded changed since.
func pathsStamp() string { s, _ := pathsStampPartsAt(listStamp()); return s }

// pathsStampPartsAt is pathsStamp and each path plugin's part of it, with
// plugins.json's stamp, ls, read already.
func pathsStampPartsAt(ls string) (string, map[string]string) {
	hostFiles.Lock()
	gen := hostFiles.gen
	own := maps.Clone(hostFiles.of)
	hostFiles.Unlock()
	pathsSeen.Lock()
	defer pathsSeen.Unlock()
	if pathsSeen.list == ls && pathsSeen.files == gen && time.Since(pathsSeen.at) < pathsEvery {
		return pathsSeen.stamp, pathsSeen.parts
	}
	var b strings.Builder
	parts := map[string]string{}
	for _, e := range list().Plugins {
		if e.Off || !IsPath(e.Spec) {
			continue
		}
		// a plugin with a read that doesn't come back (onPath), the walk
		// or any other, stamps as held beside its last walk: the host
		// leaves it out while it is, and starts again with it once it can
		// be read
		root := Target(e.Spec)
		files, err := onPath(root, "walk", func() (string, error) {
			var w strings.Builder
			if fs, ok := own[e.Spec]; ok {
				stampFiles(&w, root, fs)
			} else {
				stampPath(&w, root)
			}
			return w.String(), nil
		})
		var part strings.Builder
		if err != nil || Held(root) != "" {
			fmt.Fprintf(&part, "%s\x00held\n", root)
		}
		part.WriteString(files)
		parts[e.Spec] = part.String()
		b.WriteString(part.String())
	}
	pathsSeen.at, pathsSeen.list, pathsSeen.files, pathsSeen.stamp, pathsSeen.parts = time.Now(), ls, gen, b.String(), parts
	return pathsSeen.stamp, pathsSeen.parts
}

// stampFiles writes the files the host loaded of the plugin at root to b,
// with its package.json, which says what is loaded: a file gone is a
// change too.
func stampFiles(b *strings.Builder, root string, files []string) {
	b.WriteString("loaded;")
	if st, err := os.Stat(root); err == nil && st.IsDir() {
		files = append([]string{filepath.Join(root, "package.json")}, files...)
	}
	for _, p := range files {
		fi, err := os.Stat(p)
		if err != nil {
			fmt.Fprint(b, p, ":gone;")
			continue
		}
		fmt.Fprint(b, p, ":", fi.ModTime().UnixNano(), ":", fi.Size(), ";")
	}
}

// noteFiles keeps the files each path plugin's host loaded (hostFiles),
// from the plugins a host just loaded (init's answer). The host was
// started at since, from the plugins as before stamped them. When what
// is looked at changes, so does the stamp, though nothing was edited:
// the stamp magpie has seen is then taken anew, as long as nothing else
// changed (plugins.json, what is installed, the other path plugins) and
// none of the files the host loaded was written since it started, so an
// edit made while it loaded still starts it again.
func noteFiles(ls []Loaded, before string, beforeParts map[string]string, since time.Time) {
	moved := map[string]bool{}
	hostFiles.Lock()
	for _, l := range ls {
		if !IsPath(l.Spec) {
			continue
		}
		was, known := hostFiles.of[l.Spec]
		if l.Error != "" || len(l.Files) == 0 {
			if known {
				delete(hostFiles.of, l.Spec)
				moved[l.Spec] = true
			}
			continue
		}
		if !known || !slices.Equal(was, l.Files) {
			if hostFiles.of == nil {
				hostFiles.of = map[string][]string{}
			}
			hostFiles.of[l.Spec] = slices.Clone(l.Files)
			moved[l.Spec] = true
		}
	}
	if len(moved) > 0 {
		hostFiles.gen++
	}
	hostFiles.Unlock()
	if len(moved) == 0 || before == "" {
		return
	}
	for _, l := range ls {
		if !moved[l.Spec] {
			continue
		}
		fs := l.Files
		if st, err := os.Stat(Target(l.Spec)); err == nil && st.IsDir() {
			fs = append([]string{filepath.Join(Target(l.Spec), "package.json")}, fs...)
		}
		for _, f := range fs {
			if fi, err := os.Stat(f); err == nil && !fi.ModTime().Before(since) {
				return
			}
		}
		if len(l.Files) == 0 {
			return // every file is looked at again: one written meanwhile can't be told from an edit
		}
	}
	now, nowParts := seenStampParts()
	beforeList, _, _ := strings.Cut(before, "|")
	nowList, _, _ := strings.Cut(now, "|")
	if beforeList != nowList || len(beforeParts) != len(nowParts) {
		return
	}
	for spec, p := range nowParts {
		if w, ok := beforeParts[spec]; !ok || !moved[spec] && w != p {
			return
		}
	}
	listSeen.Lock()
	if listSeen.set && listSeen.stamp == before {
		listSeen.stamp = now
	}
	listSeen.Unlock()
}

// stampPath writes root's files to b: root itself when it is a file, else
// what is under it, its dependencies (node_modules) and hidden folders
// (.git) left out.
func stampPath(b *strings.Builder, root string) {
	n := 0
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable: as it is, nothing to compare
		}
		if d.IsDir() {
			if p != root && (d.Name() == "node_modules" || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if n++; n > pathsMax {
			return filepath.SkipAll
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if target, err := os.Readlink(p); err == nil {
				fmt.Fprintf(b, "%s->%s;", p, target)
			}
			if t, err := os.Stat(p); err == nil {
				fi = t
			}
		}
		fmt.Fprint(b, p, ":", fi.ModTime().UnixNano(), ":", fi.Size(), ";")
		return nil
	})
}
