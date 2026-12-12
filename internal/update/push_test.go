package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pushCache points the cache pushes are kept in at a folder of the test's.
func pushCache(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	old := stageCache
	stageCache = func() (string, error) { return dir, nil }
	t.Cleanup(func() { stageCache = old })
	return dir
}

// pushOf is the release part a magpie pushing rel's file name sends.
func pushOf(rel *Release, name string) PushMeta {
	return PushMeta{Version: rel.Version, Asset: name, Sums: rel.Signed.Sums, Sig: rel.Signed.Sig}
}

// A signed release newer than the one running, its file the one this
// magpie installs from, is taken; the file's bytes are checked as they
// come, and putting it in reads the pushed copy, never the network.
func TestPushTaken(t *testing.T) {
	pushCache(t)
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { asked++ }))
	defer srv.Close()
	rel := signedRelease(t, "0.1.6300", map[string]string{"magpie-cli-linux-amd64": "new program", "magpie-darwin-arm64.zip": "zip"})
	rel, err := PushedRelease(pushOf(rel, "magpie-cli-linux-amd64"), "0.1.6200", "magpie-cli-linux-amd64")
	if err != nil {
		t.Fatal(err)
	}
	if len(rel.Assets) != 1 || rel.Assets["magpie-cli-linux-amd64"].SHA256 == "" {
		t.Fatalf("assets %+v", rel.Assets)
	}
	path, err := ReceivePushed(strings.NewReader("new program"), rel, "magpie-cli-linux-amd64")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	a := rel.Assets["magpie-cli-linux-amd64"]
	a.URL = srv.URL + "/magpie-cli-linux-amd64"
	out := filepath.Join(t.TempDir(), "magpie.new")
	if err := download(WithPushed(context.Background(), rel, "magpie-cli-linux-amd64", path), a, out); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(out); string(b) != "new program" || asked != 0 {
		t.Fatalf("put in %q, network asked %d times", b, asked)
	}
}

// The signature over the checksum list is what a push rests on: a list
// signed by any other key, a signature changed by one byte, or none at
// all is refused, with MAGPIE_UPDATE_FEED set too, which lifts the need
// for a signature from a feed of one's own but never from a push.
func TestPushNeedsTheSignature(t *testing.T) {
	pushCache(t)
	rel := signedRelease(t, "0.1.6300", map[string]string{"magpie-cli-linux-amd64": "new program"})
	good := pushOf(rel, "magpie-cli-linux-amd64")

	// the sender's own list, for bytes of its own, signed with its own key
	evil := sha256.Sum256([]byte("evil program"))
	sums := hex.EncodeToString(evil[:]) + "  magpie-cli-linux-amd64\n"
	_, priv, _ := ed25519.GenerateKey(nil)
	forged := good
	forged.Sums, forged.Sig = sums, base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte("magpie release 0.1.6300\n"+sums)))

	sig, _ := base64.StdEncoding.DecodeString(good.Sig)
	sig[3] ^= 1
	flipped := good
	flipped.Sig = base64.StdEncoding.EncodeToString(sig)

	// the good signature over a list with the file's checksum swapped
	swapped := good
	swapped.Sums = sums

	unsigned := good
	unsigned.Sig = ""

	for _, feed := range []string{"", "http://127.0.0.1:1/feed"} {
		t.Setenv("MAGPIE_UPDATE_FEED", feed)
		for name, m := range map[string]PushMeta{"another key": forged, "a byte changed": flipped, "a checksum swapped": swapped, "unsigned": unsigned} {
			got, err := PushedRelease(m, "0.1.6200", "magpie-cli-linux-amd64")
			if err == nil {
				t.Errorf("feed %q, %s: taken, %+v", feed, name, got.Assets)
				continue
			}
			want := "signature"
			if name == "unsigned" {
				want = "without its signed checksums"
			}
			if !strings.Contains(err.Error(), want) {
				t.Errorf("feed %q, %s: refused for %v, not the signature", feed, name, err)
			}
		}
	}
	// and the forged list's own bytes go nowhere through the good release
	rel2, err := PushedRelease(good, "0.1.6200", "magpie-cli-linux-amd64")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReceivePushed(strings.NewReader("evil program"), rel2, "magpie-cli-linux-amd64"); err == nil || !strings.Contains(err.Error(), "SHA-256 differs") {
		t.Fatalf("got %v", err)
	}
}

// A push is refused when it is no update: the same or an older version,
// a build from source here, another system's file, or a file the signed
// list doesn't name.
func TestPushRefusedWhenNoUpdate(t *testing.T) {
	pushCache(t)
	rel := signedRelease(t, "0.1.6300", map[string]string{"magpie-cli-linux-amd64": "new program", "magpie-cli-linux-arm64": "arm"})
	m := pushOf(rel, "magpie-cli-linux-amd64")
	notNamed := m
	notNamed.Asset = "magpie-cli-freebsd-amd64"
	for name, c := range map[string]struct {
		m         PushMeta
		own, want string
		says      string
	}{
		"same":       {m, "0.1.6300", "magpie-cli-linux-amd64", "not newer"},
		"older":      {m, "0.1.6301", "magpie-cli-linux-amd64", "not newer"},
		"source":     {m, "0.1.6200-3-gabcdef0", "magpie-cli-linux-amd64", "source"},
		"other arch": {m, "0.1.6200", "magpie-cli-linux-arm64", "installs from magpie-cli-linux-arm64"},
		"can't":      {m, "0.1.6200", "", "can't replace itself"},
		"not named":  {notNamed, "0.1.6200", "magpie-cli-freebsd-amd64", "don't name"},
	} {
		if _, err := PushedRelease(c.m, c.own, c.want); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: got %v, want it to say %q", name, err, c.says)
		}
	}
}

// Bundles sent with a push must attest the signed checksum: real bundles
// of another release's checksum are refused. None sent is the attestation
// unknown, as GitHub's not answering is, and the signed checksum holds.
func TestPushBundlesChecked(t *testing.T) {
	pushCache(t)
	rel := signedRelease(t, "0.1.6300", map[string]string{"magpie-cli-linux-amd64": "new program"})
	var api struct {
		Attestations []struct {
			Bundle json.RawMessage `json:"bundle"`
		} `json:"attestations"`
	}
	if err := json.Unmarshal(attestFixture(t), &api); err != nil || len(api.Attestations) == 0 {
		t.Fatalf("fixture: %v", err)
	}
	m := pushOf(rel, "magpie-cli-linux-amd64")
	for _, a := range api.Attestations {
		m.Bundles = append(m.Bundles, a.Bundle)
	}
	_, err := PushedRelease(m, "0.1.6200", "magpie-cli-linux-amd64")
	if !errors.Is(err, errUnattested) {
		t.Fatalf("bundles of other bytes: got %v", err)
	}
	m.Bundles = nil
	got, err := PushedRelease(m, "0.1.6200", "magpie-cli-linux-amd64")
	if err != nil {
		t.Fatal(err)
	}
	if got.Assets["magpie-cli-linux-amd64"].attest {
		t.Fatal("download would ask the network for the attestation")
	}
}

// A file Stage or StageBinary asks for that isn't the one pushed is an
// error, never a download.
func TestPushedTakesNoOtherFile(t *testing.T) {
	pushCache(t)
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { asked++ }))
	defer srv.Close()
	rel := signedRelease(t, "0.1.6300", map[string]string{"magpie-cli-linux-amd64": "new program", "magpie-darwin-arm64.zip": "zip"})
	full := *rel
	full.Assets = map[string]Asset{}
	for k, v := range rel.Assets {
		full.Assets[k] = v
	}
	rel, err := PushedRelease(pushOf(rel, "magpie-cli-linux-amd64"), "0.1.6200", "magpie-cli-linux-amd64")
	if err != nil {
		t.Fatal(err)
	}
	path, err := ReceivePushed(strings.NewReader("new program"), rel, "magpie-cli-linux-amd64")
	if err != nil {
		t.Fatal(err)
	}
	other := full.Assets["magpie-darwin-arm64.zip"]
	other.URL = srv.URL + "/zip"
	err = download(WithPushed(context.Background(), rel, "magpie-cli-linux-amd64", path), other, filepath.Join(t.TempDir(), "x.zip"))
	if err == nil || asked != 0 {
		t.Fatalf("got %v, network asked %d times", err, asked)
	}
	// and a pushed copy changed on disk before it is put in is refused
	os.WriteFile(path, []byte("changed"), 0o644)
	if err := download(WithPushed(context.Background(), rel, "magpie-cli-linux-amd64", path), rel.Assets["magpie-cli-linux-amd64"], filepath.Join(t.TempDir(), "y")); err == nil {
		t.Fatal("a changed copy was put in")
	}
}

// ForPush sends the feed's signed list and signature as they came, and
// this magpie's own copy of the file when it has one; an unsigned
// release isn't pushed.
func TestForPushSendsTheSignedList(t *testing.T) {
	pushCache(t)
	rel := signedRelease(t, "0.1.6300", map[string]string{"magpie-cli-linux-amd64": "new program"})
	t.Setenv("MAGPIE_UPDATE_FEED", "http://127.0.0.1:1/feed") // no attestation asked
	own := filepath.Join(t.TempDir(), "magpie")
	os.WriteFile(own, []byte("new program"), 0o755)
	old := offerable
	offerable = func() []string { return []string{own} }
	t.Cleanup(func() { offerable = old })
	m, path, err := ForPush(context.Background(), rel, "magpie-cli-linux-amd64")
	if err != nil {
		t.Fatal(err)
	}
	if path != own || m.Sums != rel.Signed.Sums || m.Sig != rel.Signed.Sig || m.Version != "0.1.6300" {
		t.Fatalf("got %+v %s", m, path)
	}
	// what a magpie on 0.1.6200 makes of it
	t.Setenv("MAGPIE_UPDATE_FEED", "")
	got, err := PushedRelease(m, "0.1.6200", "magpie-cli-linux-amd64")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if _, err := ReceivePushed(bytes.NewReader(b), got, "magpie-cli-linux-amd64"); err != nil {
		t.Fatal(err)
	}
	unsigned := *rel
	unsigned.Signed = nil
	if _, _, err := ForPush(context.Background(), &unsigned, "magpie-cli-linux-amd64"); err == nil {
		t.Fatal("an unsigned release was pushed")
	}
}
