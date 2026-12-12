package update

// An update downloads a patch in place of the whole file when the release
// has one from the file this magpie has (gandli on X: each update took the
// whole installer). A release lists its patches in delta.ManifestName, one
// per file from the release before it (internal/update/delta); a patch
// applies to a file whose SHA-256 is the one listed, so only a magpie that
// runs that release's file as it came takes it: the program's own bytes on
// Windows and Linux, the app's files on a Mac. Over ~4.4 MB in place of
// 115 MB between two releases in a row.
//
// Nothing is trusted more for it. The manifest and the patch are files of
// the release, so their bytes are checked against its ed25519-signed
// SHA256SUMS and their GitHub build attestation as every file's are
// (download). What a patch makes is checked against the signed checksum
// of the file it stands for, or, for a Mac's app, against the manifest's
// checksum of the app's Tree, and the app then goes through the same
// signature and team check as one from the zip (Stage). A patch that
// can't be had, doesn't apply or makes anything else is dropped, and the
// whole file is downloaded as before.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/yetone/magpie/internal/update/delta"
)

// errNoPatch is a release with no patch from the file this magpie has.
var errNoPatch = errors.New("no patch from this version")

// patchFor is the patch in rel that makes asset out of a file whose
// SHA-256 is base, downloaded into dir: its path, and what the manifest
// says of it. The caller removes the file.
func patchFor(ctx context.Context, rel *Release, asset, base, dir string) (string, delta.Patch, error) {
	if _, ok := ctx.Value(pushedKey{}).(pushedFile); ok {
		// a pushed update is the whole file, and nothing else is fetched
		return "", delta.Patch{}, errNoPatch
	}
	ma, ok := rel.Assets[delta.ManifestName]
	if !ok {
		return "", delta.Patch{}, errNoPatch
	}
	if _, ok := rel.Assets[asset]; !ok {
		return "", delta.Patch{}, errNoPatch
	}
	mp := filepath.Join(dir, delta.ManifestName)
	// the manifest's few hundred bytes say nothing of how far the update is
	quiet := context.WithValue(ctx, progressKey{}, func(int64, int64) {})
	if err := download(quiet, ma, mp); err != nil {
		return "", delta.Patch{}, err
	}
	b, err := os.ReadFile(mp)
	os.Remove(mp)
	if err != nil {
		return "", delta.Patch{}, err
	}
	var m delta.Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return "", delta.Patch{}, fmt.Errorf("%s: %w", delta.ManifestName, err)
	}
	if m.Version != rel.Version {
		return "", delta.Patch{}, fmt.Errorf("%s is for %s, not %s", delta.ManifestName, m.Version, rel.Version)
	}
	p, ok := m.Find(asset, base)
	if !ok {
		return "", delta.Patch{}, errNoPatch
	}
	pa, ok := rel.Assets[p.File]
	if !ok || filepath.Base(p.File) != p.File {
		return "", delta.Patch{}, fmt.Errorf("the release has no %s", p.File)
	}
	path := filepath.Join(dir, p.File)
	if err := download(ctx, pa, path); err != nil {
		return "", delta.Patch{}, err
	}
	return path, p, nil
}

// patchTo makes, at path, what the patch at patch makes out of base,
// and checks its SHA-256 is want. Nothing is left at path when it fails.
func patchTo(ctx context.Context, base []byte, patch, path, want string) error {
	step(ctx, StepVerify)
	in, err := os.Open(patch)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	h := sha256.New()
	err = delta.Apply(base, in, io.MultiWriter(out, h))
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), want) {
		err = errors.New("what the patch made does not match its checksum")
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

// patchedBinary makes rel's file name at path out of exe and a patch,
// and says whether it did; when it didn't, nothing is left at path, and
// the reason is logged unless there was no patch to take.
func patchedBinary(ctx context.Context, rel *Release, name, exe, path string) bool {
	if rel == nil {
		return false
	}
	a := rel.Assets[name]
	if a.SHA256 == "" {
		return false
	}
	base, err := os.ReadFile(exe)
	if err != nil {
		return false
	}
	sum := sha256.Sum256(base)
	patch, _, err := patchFor(ctx, rel, name, hex.EncodeToString(sum[:]), filepath.Dir(path))
	if err == nil {
		defer os.Remove(patch)
		err = patchTo(ctx, base, patch, path, a.SHA256)
	}
	return patched(name, rel.Version, err)
}

// patchedApp unpacks rel's app into out/magpie.app out of the bundle
// installed and a patch of its Tree, and says whether it did; when it
// didn't, nothing is left at out.
func patchedApp(ctx context.Context, rel *Release, bundle, out string) bool {
	if rel == nil || bundle == "" {
		return false
	}
	name := AppAsset()
	base, err := delta.TreeOf(bundle)
	if err != nil {
		return false
	}
	sum := sha256.Sum256(base)
	dir := filepath.Dir(out)
	patch, p, err := patchFor(ctx, rel, name, hex.EncodeToString(sum[:]), dir)
	if err == nil {
		defer os.Remove(patch)
		tree := filepath.Join(dir, "tree")
		defer os.Remove(tree)
		err = patchTo(ctx, base, patch, tree, p.Target)
		if err == nil {
			step(ctx, StepUnpack)
			err = unpackTree(tree, out)
		}
	}
	if err != nil {
		os.RemoveAll(out)
	}
	return patched(name, rel.Version, err)
}

func unpackTree(tree, out string) error {
	f, err := os.Open(tree)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	return delta.Unpack(f, filepath.Join(out, "magpie.app"))
}

// patched says whether err is nil, logging why a patch that was there
// wasn't taken.
func patched(name, version string, err error) bool {
	if err == nil {
		log.Printf("update: %s %s made from a patch", name, version)
		return true
	}
	if !errors.Is(err, errNoPatch) {
		log.Printf("update: %s %s: the patch wasn't taken (%v); downloading the whole file", name, version, err)
	}
	return false
}
