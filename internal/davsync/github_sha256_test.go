package davsync

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// GitHub's create-repository form offers "Choose hash algorithm", SHA-1 or
// SHA-256 (jack on Discord: SHA-256 "seems not supported"). A SHA-256
// repository names every blob by 64 hex digits of SHA-256, and the backup
// goes up, splits and reads back as in a SHA-1 one: the first write through
// the Contents API, every later one through the Git Data API.
func TestGitHubSHA256Repository(t *testing.T) {
	f := newGithubFixture(t)
	f.sha256 = true
	f.empty = true
	f.contentsLimit = 10 << 20
	g, err := newGitHub(githubConfig())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	first := []byte("the first sealed backup")
	v, err := g.put(ctx, first, "")
	if err != nil || v.ETag != githubSHA256(first) {
		t.Fatalf("the first backup: %+v %v", v, err)
	}
	// Every write after the first is a blob, a tree, a commit and a ref.
	second := []byte("a later sealed backup")
	if v, err = g.put(ctx, second, v.ETag); err != nil {
		t.Fatalf("a later backup in a SHA-256 repository: %v", err)
	}
	if v.ETag != githubSHA256(second) || !bytesEqual(f.objects[backupAt], second) {
		t.Fatalf("versioned by its SHA-256 blob name: %+v", v)
	}
	if b, got, err := g.get(ctx, version{}); err != nil || got != v || !bytesEqual(b, second) {
		t.Fatalf("reading it back: %q %+v %v", b, got, err)
	}
	if _, _, err := g.get(ctx, v); !errors.Is(err, errNotModified) {
		t.Fatalf("unchanged: %v", err)
	}
	if _, err := g.put(ctx, first, githubSHA(second)); !errors.Is(err, errChanged) {
		t.Fatalf("a version in the other format is another version: %v", err)
	}

	// Past the Contents API's limit, under one part.
	large := filled(15<<20, 5)
	if v, err = g.put(ctx, large, v.ETag); err != nil {
		t.Fatalf("a 15 MB backup: %v", err)
	}
	if b, got, err := g.get(ctx, version{}); err != nil || got != v || !bytesEqual(b, large) {
		t.Fatalf("reading the 15 MB backup back: size %d, %v", len(b), err)
	}

	// Past one part: the list names each part by its SHA-256 blob name.
	big := filled(githubPart+(5<<20), 6)
	before := f.writes
	if v, err = g.put(ctx, big, v.ETag); err != nil {
		t.Fatalf("a backup in parts: %v", err)
	}
	list := f.objects[backupAt]
	var m githubParts
	if err := json.Unmarshal(list, &m); err != nil || len(m.Parts) != 2 || f.parts() != 2 || f.writes != before+1 {
		t.Fatalf("one commit of two parts and their list: %s, commits %d", list, f.writes-before)
	}
	for i, p := range m.Parts {
		if p.SHA != githubSHA256(f.objects[partAt(i+1)]) {
			t.Fatalf("part %d is named %s, not its SHA-256 blob name", i+1, p.SHA)
		}
	}
	if v.ETag != githubSHA256(list) {
		t.Fatalf("versioned by the list's SHA-256 blob name: %+v", v)
	}
	if b, got, err := g.get(ctx, version{}); err != nil || got != v || !bytesEqual(b, big) {
		t.Fatalf("reading the backup in parts back: size %d, %v", len(b), err)
	}
	// Back to one file takes the parts away.
	if v, err = g.put(ctx, second, v.ETag); err != nil || f.parts() != 0 {
		t.Fatalf("back to one file: parts %d, %v", f.parts(), err)
	}

	// Usage files go the same way: write, list, read, write over, remove.
	name := "this-computer" + usageExt
	if err := g.write(ctx, name, []byte("usage one")); err != nil {
		t.Fatalf("a usage file: %v", err)
	}
	if err := g.write(ctx, name, []byte("usage two")); err != nil {
		t.Fatalf("a usage file written over: %v", err)
	}
	got, err := g.list(ctx)
	if err != nil || got[name] != githubSHA256([]byte("usage two")) {
		t.Fatalf("the usage list: %v %v", got, err)
	}
	if b, err := g.read(ctx, name); err != nil || string(b) != "usage two" {
		t.Fatalf("a usage file read back: %q %v", b, err)
	}
	if err := g.remove(ctx, name); err != nil {
		t.Fatalf("a usage file removed: %v", err)
	}
	if got, err := g.list(ctx); err != nil || len(got) != 0 {
		t.Fatalf("the usage list after removing: %v %v", got, err)
	}
}

// The reporter's case end to end: a setup syncs through a SHA-256
// repository, another computer joins, and a change made on it comes back.
func TestGitHubSHA256Sync(t *testing.T) {
	f := newGithubFixture(t)
	f.sha256 = true
	ctx := context.Background()
	c := githubConfig()
	a, b := newComputer(t), newComputer(t)
	a.use(t)
	if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "fixture-provider-key"}); err != nil {
		t.Fatal(err)
	}
	if err := Configure(c); err != nil {
		t.Fatal(err)
	}
	if err := Now(ctx); err != nil {
		t.Fatalf("the first sync to a SHA-256 repository: %v", err)
	}
	b.use(t)
	if err := Configure(c); err != nil {
		t.Fatal(err)
	}
	if err := Now(ctx); err != nil || !slices.Equal(ids(), []string{"deepseek=fixture-provider-key"}) {
		t.Fatalf("the second computer joins: %v, providers %v", err, ids())
	}
	if err := provider.Save(provider.Provider{ID: "kimi", Name: "Kimi", Chat: "https://api.moonshot.cn/v1", Key: "fixture-second-key"}); err != nil {
		t.Fatal(err)
	}
	if err := Now(ctx); err != nil {
		t.Fatalf("the second computer's change: %v", err)
	}
	a.use(t)
	if err := Now(ctx); err != nil || len(ids()) != 2 {
		t.Fatalf("the first computer receives the second's change: %v, %v", err, ids())
	}
}

// Where GitHub doesn't answer GET /hash-algorithm, the branch's head names
// the format by its length; a rate limit there, or a head that is no git
// name, writes nothing.
func TestGitHubObjectFormatFromHead(t *testing.T) {
	for _, sha256 := range []bool{false, true} {
		t.Run(map[bool]string{false: "sha1", true: "sha256"}[sha256], func(t *testing.T) {
			f := newGithubFixture(t)
			f.sha256 = sha256
			f.hashAlgorithmStatus = http.StatusNotFound
			g, err := newGitHub(githubConfig())
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			v, err := g.put(ctx, []byte("one"), "")
			if err == nil {
				v, err = g.put(ctx, []byte("two"), v.ETag)
			}
			if err != nil || v.ETag != f.sha([]byte("two")) {
				t.Fatalf("the head's length gives the format: %+v %v", v, err)
			}
			if !slices.Contains(f.requests, "GET /repos/alice/private/hash-algorithm") {
				t.Fatal("the repository's hash algorithm was never asked")
			}
		})
	}

	t.Run("rate limited", func(t *testing.T) {
		f := newGithubFixture(t)
		f.hashAlgorithmStatus = http.StatusTooManyRequests
		g, err := newGitHub(githubConfig())
		if err != nil {
			t.Fatal(err)
		}
		var limit *rateLimited
		if _, err := g.put(context.Background(), []byte("one"), ""); !errors.As(err, &limit) || f.writes != 0 {
			t.Fatalf("a rate limit on the hash algorithm: %v, writes %d", err, f.writes)
		}
	})

	t.Run("unknown", func(t *testing.T) {
		f := newGithubFixture(t)
		f.hashAlgorithmStatus = http.StatusNotFound
		f.heads["main"] = "not-a-commit"
		g, err := newGitHub(githubConfig())
		if err != nil {
			t.Fatal(err)
		}
		_, err = g.put(context.Background(), []byte("one"), "")
		if err == nil || !strings.Contains(err.Error(), "which hash") || f.writes != 0 || len(f.blobs) != 0 {
			t.Fatalf("an unknown format must write nothing: %v, writes %d, blobs %d", err, f.writes, len(f.blobs))
		}
	})
}

// A list of parts names them in its repository's one format: 40 hex
// digits or 64, never a mix, never something else.
func TestGitHubPartsListFormats(t *testing.T) {
	list := func(shas ...string) []byte {
		m := githubParts{Format: "magpie-backup", Version: 2, Split: githubSplit}
		for _, s := range shas {
			m.Parts = append(m.Parts, githubPartRef{s, 10})
			m.Size += 10
		}
		b, _ := json.Marshal(m)
		return b
	}
	one, two := []byte("part one"), []byte("part two")
	for _, tc := range []struct {
		name string
		b    []byte
		ok   bool
	}{
		{"SHA-1", list(githubSHA(one), githubSHA(two)), true},
		{"SHA-256", list(githubSHA256(one), githubSHA256(two)), true},
		{"mixed", list(githubSHA(one), githubSHA256(two)), false},
		{"not hex", list(strings.Repeat("z", 64), githubSHA256(two)), false},
		{"other length", list(githubSHA(one)[:32], githubSHA(two)[:32]), false},
	} {
		m, err := parseParts(tc.b)
		if tc.ok != (err == nil && m != nil) {
			t.Fatalf("%s: %+v %v", tc.name, m, err)
		}
	}
}
