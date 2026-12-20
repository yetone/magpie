// Package ramuse says what this magpie holds in memory and where: its own
// process, the window's web processes, the plugin host and whatever else
// it started, each as the system's activity monitor counts it, and its own
// Go heap by the part of magpie that allocated it. Settings › About shows
// it, and `magpie heap` prints it; it is read on a click, never on a poll.
package ramuse

import (
	"math"
	"os"
	"runtime"
	"runtime/metrics"
	"sort"
	"strings"

	"github.com/yetone/magpie/internal/proc"
)

// A Part is memory held in one place. Kind is "app" (magpie's own
// process, with any other magpie it started), "window" (the processes the
// window's web view draws in), "plugins" (the plugin host and what it
// started), "other" (another program magpie started, by Name) or "rest"
// (the others together, past the biggest). In Uses, Kind is "pkg": the
// heap allocated by magpie's package Name, or "rest".
type Part struct {
	Kind  string `json:"kind"`
	Name  string `json:"name,omitempty"`
	Bytes int64  `json:"bytes"`
	Count int    `json:"count,omitempty"` // processes, when more than one
}

// Use is a reading. Total is the processes' sum; Heap is magpie's Go
// heap objects, Uses that heap split by package, biggest first.
type Use struct {
	Total int64  `json:"total"`
	Parts []Part `json:"parts"`
	Heap  int64  `json:"heap"`
	Uses  []Part `json:"uses,omitempty"`
}

// shownOthers is how many other programs are named; the rest are summed.
const shownOthers = 5

// Read reads it all: the processes, and the heap by package.
func Read() (Use, error) {
	u, err := Processes()
	if err != nil {
		return u, err
	}
	u.Uses = HeapByPackage()
	return u, nil
}

// Processes reads the processes and the heap's size, without the heap's
// split, which walks every sampled allocation.
func Processes() (Use, error) {
	rows, err := proc.AppMemory(os.Getpid())
	if err != nil {
		return Use{}, err
	}
	u := Use{Parts: group(rows, os.Getpid()), Heap: heapObjects()}
	for _, p := range u.Parts {
		u.Total += p.Bytes
	}
	return u, nil
}

// kindOf is the kind a process is by its own name alone, "" for none.
func kindOf(name string) string {
	n := strings.TrimSuffix(strings.ToLower(name), ".exe")
	switch {
	// macOS' com.apple.WebKit.WebContent, .Networking and .GPU;
	// WebKitGTK's WebKitWebProcess and the others (comm keeps 15
	// bytes); WebView2's msedgewebview2
	case strings.HasPrefix(n, "com.apple.webkit."), strings.HasPrefix(n, "webkit"), n == "msedgewebview2":
		return "window"
	case n == "magpie-bun", n == "bun":
		return "plugins"
	}
	return ""
}

// group sums rows by kind. A process takes the kind of the nearest of it
// and its parents up to root that has one, so what a plugin starts counts
// with the plugins; another magpie (a helper magpie started) counts with
// the app.
func group(rows []proc.Held, root int) []Part {
	byPID := make(map[int]proc.Held, len(rows))
	for _, r := range rows {
		byPID[r.PID] = r
	}
	self := ""
	if r, ok := byPID[root]; ok {
		self = r.Name
	}
	kindFor := func(r proc.Held) (string, string) {
		for p, hops := r, 0; hops < len(rows); hops++ {
			if p.PID == root {
				break
			}
			if k := kindOf(p.Name); k != "" {
				return k, ""
			}
			up, ok := byPID[p.PPID]
			if !ok {
				break
			}
			p = up
		}
		if r.PID == root || (self != "" && r.Name == self) {
			return "app", ""
		}
		return "other", strings.TrimSuffix(r.Name, ".exe")
	}
	sums := map[[2]string]*Part{}
	for _, r := range rows {
		k, name := kindFor(r)
		key := [2]string{k, name}
		p := sums[key]
		if p == nil {
			p = &Part{Kind: k, Name: name}
			sums[key] = p
		}
		p.Bytes += r.Bytes
		p.Count++
	}
	var out, others []Part
	for _, k := range []string{"app", "window", "plugins"} {
		if p := sums[[2]string{k, ""}]; p != nil {
			out = append(out, *p)
		}
	}
	for key, p := range sums {
		if key[0] == "other" {
			others = append(others, *p)
		}
	}
	sort.Slice(others, func(i, j int) bool {
		if others[i].Bytes != others[j].Bytes {
			return others[i].Bytes > others[j].Bytes
		}
		return others[i].Name < others[j].Name
	})
	if len(others) > shownOthers {
		rest := Part{Kind: "rest"}
		for _, p := range others[shownOthers:] {
			rest.Bytes += p.Bytes
			rest.Count += p.Count
		}
		others = append(others[:shownOthers], rest)
	}
	out = append(out, others...)
	for i := range out {
		if out[i].Count == 1 {
			out[i].Count = 0
		}
	}
	return out
}

// heapObjects is the Go heap's objects, live and not yet swept, as the
// runtime counts it without stopping the world.
func heapObjects() int64 {
	s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(s)
	if s[0].Value.Kind() != metrics.KindUint64 {
		return 0
	}
	return int64(s[0].Value.Uint64())
}

// modulePrefix is where magpie's own packages are.
const modulePrefix = "github.com/yetone/magpie/internal/"

// helpers are magpie's packages that do a small job for the others: an
// allocation made in one counts for the package that called it.
var helpers = map[string]bool{
	"appdir": true, "capre": true, "dayzone": true, "dirent": true, "filelock": true,
	"filememo": true, "lastgood": true, "lazyre": true, "libc": true, "steady": true,
	"termsafe": true, "urlmemo": true, "zstdidle": true,
}

// shownPackages is how many packages are named; the rest are summed.
const shownPackages = 6

// HeapByPackage splits the heap in use, as of the last collection, by the
// magpie package that allocated it: the innermost of magpie's frames on
// each sampled allocation's stack that is no helper's. One no magpie frame
// made (the runtime's, net/http's own) counts in "rest". Sampled sizes are
// scaled up as go tool pprof scales them.
func HeapByPackage() []Part {
	var recs []runtime.MemProfileRecord
	n, _ := runtime.MemProfile(nil, false)
	for {
		recs = make([]runtime.MemProfileRecord, n+64)
		var ok bool
		if n, ok = runtime.MemProfile(recs, false); ok {
			recs = recs[:n]
			break
		}
	}
	rate := float64(runtime.MemProfileRate)
	pkgOf := map[uintptr]string{}
	sums := map[string]float64{}
	for i := range recs {
		r := &recs[i]
		b, c := float64(r.InUseBytes()), float64(r.InUseObjects())
		if b <= 0 || c <= 0 {
			continue
		}
		if rate > 1 {
			b /= 1 - math.Exp(-(b/c)/rate)
		}
		sums[ownerOf(r.Stack(), pkgOf)] += b
	}
	var out []Part
	rest := Part{Kind: "rest"}
	for name, b := range sums {
		if name == "" {
			rest.Bytes += int64(b)
			continue
		}
		out = append(out, Part{Kind: "pkg", Name: name, Bytes: int64(b)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Bytes != out[j].Bytes {
			return out[i].Bytes > out[j].Bytes
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > shownPackages {
		for _, p := range out[shownPackages:] {
			rest.Bytes += p.Bytes
		}
		out = out[:shownPackages]
	}
	if rest.Bytes > 0 {
		out = append(out, rest)
	}
	return out
}

// ownerOf is the package a stack's allocation counts for, "" for none;
// seen keeps each frame's answer for the stacks after.
func ownerOf(stack []uintptr, seen map[uintptr]string) string {
	helper := ""
	for _, pc := range stack {
		pkg, ok := seen[pc]
		if !ok {
			pkg = pkgOfPC(pc)
			seen[pc] = pkg
		}
		switch {
		case pkg == "":
		case helpers[pkg]:
			if helper == "" {
				helper = pkg
			}
		default:
			return pkg
		}
	}
	return helper
}

// pkgOfPC is the magpie package of the function at pc, "" when it is
// none of magpie's (inlined frames count for the function they were
// inlined into, which is enough to tell a package).
func pkgOfPC(pc uintptr) string {
	f := runtime.FuncForPC(pc - 1)
	if f == nil {
		return ""
	}
	return pkgOfFunc(f.Name())
}

// pkgOfFunc is the magpie package of a function's full name:
// github.com/yetone/magpie/internal/sessions.(*reader).state is
// "sessions", and internal/plugin/host.x is "plugin/host". magpie's
// package paths have no dot, so the path ends at the first one.
func pkgOfFunc(fn string) string {
	rest, ok := strings.CutPrefix(fn, modulePrefix)
	if !ok {
		return ""
	}
	if i := strings.IndexByte(rest, '.'); i >= 0 {
		rest = rest[:i]
	}
	return rest
}
