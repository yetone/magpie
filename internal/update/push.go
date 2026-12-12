package update

// An update pushed from another magpie (KaCli on Discord: "本机网络质量好
// 但是上游网络不太行…从本地推给远程一个升级包"). A magpie whose own link
// to GitHub is good downloads the release file a Remote magpie installs
// from, for that computer's system, and sends it there with the release's
// signed checksum list, its signature and the GitHub build attestation
// bundles it found.
//
// The magpie that takes it trusts the sender no more than a mirror
// (mirror.go): it checks what comes as it checks a download from the
// feed. The signature over the checksum list must hold against the key
// built in (signed.go), whatever MAGPIE_UPDATE_FEED says, as there is no
// feed of the user's own here to excuse an unsigned release; the file
// must be named in that list, be the one this magpie installs from, and
// hash to the signed checksum; the version must be newer than the one it
// runs; bundles sent must attest the signed checksum (attest.go), and none
// sent is the attestation unknown, as GitHub's not answering is. On macOS
// the app must still be signed by the team that signed the one installed
// (Stage). Nothing in the push is fetched again from the network.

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
)

// PushPath is where a magpie takes an update pushed to it: GET says what
// it runs and which file it installs from, POST takes a release and that
// file (gateway's update_push.go).
const PushPath = "/v1/magpie/update-push"

// PushMetaMax bounds the release part of a push; PushFileMax its file,
// as upstreamMax bounds one fetched from another magpie.
const (
	PushMetaMax = 4 << 20
	PushFileMax = upstreamMax
)

// PushMeta is the release a push sends ahead of its file: the feed's
// signed checksum list and its signature as they came, and the
// attestation bundles found for the file.
type PushMeta struct {
	Version string            `json:"version"`
	Asset   string            `json:"asset"`
	Sums    string            `json:"sums"`
	Sig     string            `json:"sig"`
	Bundles []json.RawMessage `json:"bundles,omitempty"`
}

// PushedRelease is m as a magpie that runs own, and installs from the
// file want, takes it: the release with the one file, its checksum from
// the signed list. Anything that doesn't hold is the error, which says
// why, and nothing is installed.
func PushedRelease(m PushMeta, own, want string) (*Release, error) {
	switch {
	case !Released(own):
		return nil, errors.New("this magpie was built from source, so it doesn't take a release")
	case want == "":
		return nil, errors.New("this magpie can't replace itself where it runs")
	case m.Asset != want:
		return nil, fmt.Errorf("the file pushed is %q, and this magpie installs from %s", m.Asset, want)
	case !Released(m.Version):
		return nil, fmt.Errorf("%q is not a release", m.Version)
	case !Newer(m.Version, own):
		return nil, fmt.Errorf("%s is not newer than %s, which this magpie runs", m.Version, own)
	case strings.TrimSpace(m.Sums) == "" || strings.TrimSpace(m.Sig) == "":
		return nil, fmt.Errorf("release %s came without its signed checksums; not installed", m.Version)
	}
	rel := &Release{Version: m.Version, Assets: map[string]Asset{m.Asset: {}}, Signed: &Signed{Sums: m.Sums, Sig: m.Sig}}
	if err := rel.verify(); err != nil {
		return nil, err
	}
	a, ok := rel.Assets[m.Asset]
	if !ok || a.SHA256 == "" {
		return nil, fmt.Errorf("release %s's signed checksums don't name %s; not installed", m.Version, m.Asset)
	}
	if a.attest {
		if len(m.Bundles) == 0 {
			log.Printf("update: %s %s came pushed without its GitHub build attestation; its ed25519-signed checksum held", m.Asset, m.Version)
		} else {
			sum, _ := hex.DecodeString(a.SHA256)
			if err := verifyAny(m.Bundles, sum); err != nil {
				return nil, fmt.Errorf("%s: %w: %v; not installed", m.Asset, errUnattested, err)
			}
		}
	}
	a.attest = false // checked here: download asks nothing more of the network
	rel.Assets[m.Asset] = a
	return rel, nil
}

// pushDir is the cache folder pushed files are kept in while they are
// put in, and a file downloaded to push is kept in for the next push.
func pushDir() (string, error) {
	cache, err := stageCache()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cache, "update-push")
	return dir, os.MkdirAll(dir, 0o700)
}

// ReceivePushed writes r, the file of rel pushed to this magpie, to a
// file of its own in magpie's cache, hashing it as it comes. Bytes that
// aren't the signed checksum's, or more than PushFileMax of them, are
// thrown away and the error says so. The caller removes the file.
func ReceivePushed(r io.Reader, rel *Release, asset string) (string, error) {
	a, ok := rel.Assets[asset]
	if !ok || a.SHA256 == "" {
		return "", fmt.Errorf("release %s has no %s", rel.Version, asset)
	}
	dir, err := pushDir()
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, "in-*-"+asset)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(r, PushFileMax+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	switch {
	case err != nil:
		err = fmt.Errorf("%s didn't all arrive: %w", asset, err)
	case n > PushFileMax:
		err = fmt.Errorf("%s pushed is larger than any release's file; not installed", asset)
	case hex.EncodeToString(h.Sum(nil)) != strings.ToLower(a.SHA256):
		err = fmt.Errorf("%s pushed isn't the file release %s signed (its SHA-256 differs); not installed", asset, rel.Version)
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

type pushedKey struct{}

type pushedFile struct{ sum, path string }

// WithPushed has Stage and StageBinary under ctx take rel's file asset
// from path, pushed to this magpie (ReceivePushed), and nothing from the
// network: a file they ask for that isn't it is an error.
func WithPushed(ctx context.Context, rel *Release, asset, path string) context.Context {
	return context.WithValue(ctx, pushedKey{}, pushedFile{sum: rel.Assets[asset].SHA256, path: path})
}

// takePushed is download of a, when ctx carries a pushed file: a copy of
// it at path, hashed again against a's signed checksum.
func takePushed(ctx context.Context, p pushedFile, a Asset, path string) error {
	if p.sum == "" || !strings.EqualFold(a.SHA256, p.sum) {
		return fmt.Errorf("the update pushed isn't %s, and nothing else is downloaded for it", filepath.Base(path))
	}
	if err := clearFile(path); err != nil {
		return err
	}
	in, err := os.Open(p.path)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	step(ctx, StepVerify)
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, h), in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && hex.EncodeToString(h.Sum(nil)) != strings.ToLower(a.SHA256) {
		err = fmt.Errorf("%s pushed changed on disk before it was put in; not installed", filepath.Base(path))
	}
	if err != nil {
		os.Remove(path)
		return err
	}
	return nil
}

// ForPush readies rel's file asset to push to another magpie: the
// release part to send ahead of it, and the file, which is this magpie's
// own copy when it has one with the signed checksum (Offered), else a
// download kept in the cache for the next push. The file's attestation
// is checked here as for an update of this magpie's own, and its bundles
// go with it; none found (GitHub not answering) sends none, and an
// attestation that fails stops the push.
func ForPush(ctx context.Context, rel *Release, asset string) (PushMeta, string, error) {
	a, ok := rel.Assets[asset]
	switch {
	case rel.Signed == nil:
		return PushMeta{}, "", fmt.Errorf("release %s isn't signed, so it isn't pushed", rel.Version)
	case !ok || a.SHA256 == "":
		return PushMeta{}, "", fmt.Errorf("release %s has no %s", rel.Version, asset)
	}
	meta := PushMeta{Version: rel.Version, Asset: asset, Sums: rel.Signed.Sums, Sig: rel.Signed.Sig}
	if a.attest {
		raws, err := attestedBundles(ctx, a)
		var u errUnknown
		switch {
		case errors.As(err, &u):
			log.Printf("update: %s goes pushed without its GitHub build attestation (%v); its ed25519-signed checksum holds", asset, u.err)
		case err != nil:
			return PushMeta{}, "", fmt.Errorf("%s: %w; not pushed", asset, err)
		}
		meta.Bundles = raws
	}
	if p := Offered(a.SHA256); p != "" {
		return meta, p, nil
	}
	dir, err := pushDir()
	if err != nil {
		return PushMeta{}, "", err
	}
	path := filepath.Join(dir, "out-"+asset)
	if fileHash(path) == strings.ToLower(a.SHA256) {
		return meta, path, nil
	}
	b := a
	b.attest = false // checked above
	if err := download(ctx, b, path); err != nil {
		return PushMeta{}, "", err
	}
	return meta, path, nil
}
