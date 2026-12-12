// delta makes a release's patches from the release before it, and the
// manifest that lists them (internal/update/delta), into the release's
// files. magpie-releases' publish job runs it before SHA256SUMS is
// written, so the patches and the manifest are signed with the rest.
//
//	go run ./build/delta -version 0.1.2 -from 0.1.1 -base <0.1.1's files> -dist <0.1.2's files>
//
// Every file an update installs gets a patch: the apps, the CLIs, and
// each Mac app's zip, whose patch is between the two apps' Trees. Each
// is made by zstd -19 --long --patch-from (the zstd command; Go's zstd
// encoder makes patches eight times larger) and decoded again here with
// the decoder magpie uses before it is listed: a patch that doesn't make
// its file exactly is an error, as is a file of either release missing.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math/bits"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/update/delta"
)

func main() {
	version := flag.String("version", "", "the release the patches go to")
	from := flag.String("from", "", "the release they come from")
	base := flag.String("base", "", "folder of the release before's files")
	dist := flag.String("dist", "", "folder of the release's files, where the patches go")
	jobs := flag.Int("jobs", 4, "patches made at once")
	level := flag.Int("level", 19, "zstd level")
	flag.Parse()
	if *version == "" || *from == "" || *base == "" || *dist == "" {
		flag.Usage()
		os.Exit(2)
	}
	start := time.Now()
	m, err := make1(*version, *from, *base, *dist, *jobs, *level)
	if err != nil {
		fmt.Fprintln(os.Stderr, "delta:", err)
		os.Exit(1)
	}
	var whole, small int64
	for _, p := range m.Patches {
		fi, _ := os.Stat(filepath.Join(*dist, p.Asset))
		if fi != nil {
			whole += fi.Size()
		}
		small += p.Size
		fmt.Printf("%s: %d bytes in place of %d\n", p.File, p.Size, sizeOf(fi))
	}
	fmt.Printf("%d patches from %s, %d bytes in place of %d, in %s\n", len(m.Patches), *from, small, whole, time.Since(start).Round(time.Second))
}

func sizeOf(fi os.FileInfo) int64 {
	if fi == nil {
		return 0
	}
	return fi.Size()
}

// updated says whether name is a file an update installs: a Mac app's zip,
// a desktop app or a CLI (not the dmgs, which only a person opens).
func updated(name string) bool {
	if strings.HasPrefix(name, "magpie-darwin-") {
		return strings.HasSuffix(name, ".zip") && strings.Count(name, ".") == 1
	}
	program := !strings.Contains(name, ".") || strings.HasSuffix(name, ".exe") && strings.Count(name, ".") == 1
	return program && (strings.HasPrefix(name, "magpie-cli-") || strings.HasPrefix(name, "magpie-linux-") || strings.HasPrefix(name, "magpie-windows-"))
}

func make1(version, from, base, dist string, jobs, level int) (*delta.Manifest, error) {
	es, err := os.ReadDir(dist)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range es {
		if e.Type().IsRegular() && updated(e.Name()) {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("%s holds no file an update installs", dist)
	}
	sort.Strings(names)
	for _, n := range names {
		if _, err := os.Stat(filepath.Join(base, n)); err != nil {
			return nil, fmt.Errorf("%s has no %s: %w", from, n, err)
		}
	}
	tmp, err := os.MkdirTemp("", "delta-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)

	m := &delta.Manifest{Version: version, Patches: make([]delta.Patch, len(names))}
	errs := make([]error, len(names))
	sem := make(chan struct{}, max(jobs, 1))
	var wg sync.WaitGroup
	for i, n := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			m.Patches[i], errs[i] = patch(n, from, filepath.Join(base, n), filepath.Join(dist, n), dist, filepath.Join(tmp, n), level)
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	return m, os.WriteFile(filepath.Join(dist, delta.ManifestName), append(b, '\n'), 0o644)
}

// patch makes the patch from oldFile to newFile in dist; scratch is a
// name of its own for the Trees a zip's patch goes between.
func patch(name, from, oldFile, newFile, dist, scratch string, level int) (delta.Patch, error) {
	p := delta.Patch{Asset: name, From: from, File: delta.FileName(name, from)}
	oldIn, newIn := oldFile, newFile
	if strings.HasSuffix(name, ".zip") {
		p.Tree = true
		oldIn, newIn = scratch+".old", scratch+".new"
		for in, zip := range map[string]string{oldIn: oldFile, newIn: newFile} {
			t, err := delta.TreeOfZip(zip)
			if err != nil {
				return p, fmt.Errorf("%s: %w", zip, err)
			}
			if err := os.WriteFile(in, t, 0o644); err != nil {
				return p, err
			}
		}
	}
	old, err := os.ReadFile(oldIn)
	if err != nil {
		return p, err
	}
	nw, err := os.ReadFile(newIn)
	if err != nil {
		return p, err
	}
	p.Base, p.Target = sum(old), sum(nw)
	out := filepath.Join(dist, p.File)
	// the window holds the whole of the larger file, as the decoder will
	window := max(27, bits.Len64(uint64(max(len(old), len(nw)))))
	if 1<<window > delta.MaxWindow {
		return p, fmt.Errorf("%s is too large for a patch", name)
	}
	cmd := proc.Command("zstd", "-q", "-f", fmt.Sprintf("-%d", level), fmt.Sprintf("--long=%d", window), "-T1",
		"--patch-from="+oldIn, newIn, "-o", out)
	if b, err := cmd.CombinedOutput(); err != nil {
		return p, fmt.Errorf("zstd %s: %v: %s", name, err, b)
	}
	// decoded again as magpie will, before it is listed
	pb, err := os.ReadFile(out)
	if err != nil {
		return p, err
	}
	var got bytes.Buffer
	got.Grow(len(nw))
	if err := delta.Apply(old, bytes.NewReader(pb), &got); err != nil {
		return p, fmt.Errorf("%s doesn't decode: %w", p.File, err)
	}
	if sum(got.Bytes()) != p.Target {
		return p, fmt.Errorf("%s doesn't make %s", p.File, name)
	}
	if p.Tree {
		// and unpacks to the app the zip holds
		d, err := os.MkdirTemp(filepath.Dir(scratch), "app-")
		if err != nil {
			return p, err
		}
		defer os.RemoveAll(d)
		app := filepath.Join(d, "magpie.app")
		if err := delta.Unpack(bytes.NewReader(got.Bytes()), app); err != nil {
			return p, fmt.Errorf("%s doesn't unpack: %w", p.File, err)
		}
		t, err := delta.TreeOf(app)
		if err != nil {
			return p, err
		}
		if sum(t) != p.Target {
			return p, fmt.Errorf("%s unpacks to another app", p.File)
		}
	}
	p.Size = int64(len(pb))
	return p, nil
}

func sum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}
