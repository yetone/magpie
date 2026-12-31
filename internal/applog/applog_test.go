package applog

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/testenv"
)

func TestMain(m *testing.M) { os.Exit(testenv.RunIn(m, nil)) }

// opened is open for a test, closed with the runtime's copy of it let go
// after the test: Windows removes no folder with a file open in it.
func opened(t *testing.T, path string, limit int64) *file {
	t.Helper()
	w, err := open(path, limit)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
		w.Close()
	})
	return w
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// What the app logs goes to app.log in the system's logs folder, as well
// as to stderr: the app opened from the Finder had no terminal, and a
// user asked for its log had none (rayem1w on X).
func TestStartWritesTheLog(t *testing.T) {
	t.Cleanup(Stop)
	path, err := Start("0.1.test", "app")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(appdir.Logs(), Name); path != want || Current() != want {
		t.Fatalf("Start wrote %q (Current %q), want %q", path, Current(), want)
	}
	log.Println("gateway: a line the app logged")
	got := read(t, path)
	for _, want := range []string{"magpie 0.1.test started (app, pid", "this log: " + path, "gateway: a line the app logged"} {
		if !strings.Contains(got, want) {
			t.Errorf("the log has no %q:\n%s", want, got)
		}
	}
	if fi, err := os.Stat(path); err != nil {
		t.Fatal(err)
	} else if os.PathSeparator == '/' && fi.Mode().Perm() != 0o600 {
		t.Errorf("the log is %v, want 0600: it is the user's alone", fi.Mode().Perm())
	}

	// a second Start (the app opened again in this process) goes on in the
	// same file
	if _, err := Start("0.1.test", "panel"); err != nil {
		t.Fatal(err)
	}
	log.Println("after the second start")
	if got := read(t, path); !strings.Contains(got, "gateway: a line the app logged") || !strings.Contains(got, "after the second start") {
		t.Errorf("the second start lost a line:\n%s", got)
	}

	Stop()
	log.Println("after Stop")
	if Current() != "" || strings.Contains(read(t, path), "after Stop") {
		t.Errorf("after Stop the log is still written (Current %q)", Current())
	}
}

// The log goes to stderr as well, as before; a stderr that fails (the app
// opened from Explorer has none) never keeps a line from the file.
func TestStderrToo(t *testing.T) {
	dir := t.TempDir()
	w := opened(t, filepath.Join(dir, Name), Limit)
	var errOut bytes.Buffer
	l := log.New(io.MultiWriter(quiet{&errOut}, w), "", 0)
	l.Println("both")
	l2 := log.New(io.MultiWriter(quiet{failing{}}, w), "", 0)
	l2.Println("stderr gone")
	if !strings.Contains(errOut.String(), "both") {
		t.Errorf("stderr got %q", errOut.String())
	}
	if got := read(t, filepath.Join(dir, Name)); !strings.Contains(got, "both") || !strings.Contains(got, "stderr gone") {
		t.Errorf("the file got %q", got)
	}
}

type failing struct{}

func (failing) Write([]byte) (int, error) { return 0, os.ErrClosed }

// At its limit the log becomes app.old.log, over the one before, and a
// new one starts: two files at most, each about the limit.
func TestRotates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, Name)
	w := opened(t, path, 100)
	line := strings.Repeat("x", 39) + "\n" // 40 bytes
	for i := 0; i < 10; i++ {
		if n, err := w.Write([]byte(line)); err != nil || n != len(line) {
			t.Fatalf("write %d: %d, %v", i, n, err)
		}
	}
	for _, p := range []string{path, filepath.Join(dir, OldName)} {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatalf("%s: %v", filepath.Base(p), err)
		}
		if fi.Size() > 100 || fi.Size() == 0 {
			t.Errorf("%s is %d bytes, want 1..100", filepath.Base(p), fi.Size())
		}
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 2 {
		t.Errorf("the folder has %d files, want 2", len(ents))
	}
}

// Another magpie that rotated the log already (an update's new process
// beside the old) leaves this one to open the new file, not to rotate it
// again over the old one.
func TestRotatedByAnother(t *testing.T) {
	if os.PathSeparator == '\\' {
		t.Skip("Windows moves no file another process has open")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, Name)
	w := opened(t, path, 100)
	w.Write([]byte(strings.Repeat("a", 80) + "\n"))
	// the other process: closes nothing of ours, moves the file and starts
	// its own
	if err := os.Rename(path, filepath.Join(dir, OldName)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("other\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.Write([]byte(strings.Repeat("b", 40) + "\n"))
	if got := read(t, filepath.Join(dir, OldName)); strings.Contains(got, "other") || strings.Contains(got, "b") {
		t.Errorf("app.old.log was rotated over: %q", got)
	}
	if got := read(t, path); !strings.HasPrefix(got, "other\n") || !strings.Contains(got, "bbbb") {
		t.Errorf("app.log %q, want the other's line, then ours", got)
	}
}

// What looks like a key or token is masked in the log, its first
// characters kept; the rest of the line is as written.
func TestScrub(t *testing.T) {
	for in, want := range map[string]string{
		"Authorization: Bearer abcdefghijklmnop1234":                                  "Authorization: Bearer …",
		"GET https://x.example/v1/models?key=AIzaSyAbc123&alt=sse":                    "GET https://x.example/v1/models?key=…&alt=sse",
		"refresh https://auth.example/t?refresh_token=rt.abcdef done":                 "refresh https://auth.example/t?refresh_token=… done",
		"upstream said: invalid key sk-ant-api03-abcdefghijklmnopqrstuv":              "upstream said: invalid key sk-ant-…",
		"key sk-proj-abcdefghijklmnopqrstuvwx refused":                                "key sk-proj-… refused",
		"google AIzaSyA1234567890abcdefghijklmnopq":                                   "google AIza…",
		"github gho_abcdefghijklmnopqrstuvwxyz0123 expired":                           "github gho_… expired",
		"jwt eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N": "jwt eyJ…",
		"gateway: claude/claude-sonnet-4-5 200 in 1.2s (codex, 3 tries)":              "gateway: claude/claude-sonnet-4-5 200 in 1.2s (codex, 3 tries)",
		"provider: sk-short is not a key":                                             "provider: sk-short is not a key",
	} {
		if got := string(scrub([]byte(in))); got != want {
			t.Errorf("scrub(%q) = %q, want %q", in, got, want)
		}
	}
}

// hexOf is n hex digits made from seed, a key's random part that no file
// has written down.
func hexOf(seed string, n int) string {
	var b strings.Builder
	for i := 0; b.Len() < n; i++ {
		sum := sha256.Sum256([]byte(seed + string(rune('a'+i))))
		b.WriteString(hex.EncodeToString(sum[:]))
	}
	return b.String()[:n]
}

// A vendor's error or a failed download names a link with its signature, a
// proxy with its password, or the key it was sent. Each is masked: people
// paste this log into public issues.
func TestScrubLinksAndFields(t *testing.T) {
	v := hexOf("value", 40)
	for in, want := range map[string]string{
		"image at https://b.s3.example/a.png?X-Amz-Credential=" + v + "&X-Amz-Expires=600&X-Amz-Signature=" + v + " is answered by its URL": "image at https://b.s3.example/a.png?X-Amz-Credential=…&X-Amz-Expires=600&X-Amz-Signature=… is answered by its URL",
		"https://b.oss.example/a.png?OSSAccessKeyId=id1&x-oss-security-token=" + v + "&Signature=" + v:                                      "https://b.oss.example/a.png?OSSAccessKeyId=id1&x-oss-security-token=…&Signature=…",
		"https://a.example/cb#access_token=" + v + "&state=1":                                                                               "https://a.example/cb#access_token=…&state=1",
		"https://a.example/cb?client_secret=" + v:                                                                                           "https://a.example/cb?client_secret=…",
		`parse "socks5://me:p@ss` + v + `@10.0.0.2:1080": invalid`:                                                                          `parse "socks5://me:…@10.0.0.2:1080": invalid`,
		"redis://:hunter2@cache.example:6379/0":                                                                                             "redis://:…@cache.example:6379/0",
		`upstream said {"api_key":"` + v + `","model":"m"}`:                                                                                 `upstream said {"api_key":"…","model":"m"}`,
		`upstream said "{\"refresh_token\":\"` + v + `\"}"`:                                                                                 `upstream said "{\"refresh_token\":\"…\"}"`,
		"X-Api-Key: " + v: "X-Api-Key: …",
		`upstream said "no\nrefresh_token: ` + v + `"`:                                    `upstream said "no\nrefresh_token: …"`,
		"Post https://discord.com/api/webhooks/123456789012345678/" + v + v + ": timeout": "Post https://discord.com/api/webhooks/123456789012345678/" + v[:4] + "…: timeout",
		"Post https://api.telegram.org/bot1234567890:AA" + v[:33] + "/sendMessage: EOF":   "Post https://api.telegram.org/bot1234…/sendMessage: EOF",
		"-----BEGIN PRIVATE KEY-----\n" + v + "\n" + v + "\n-----END PRIVATE KEY-----":    "-----BEGIN PRIVATE KEY-----…",
		"-----BEGIN RSA PRIVATE KEY-----\n" + v + "\n" + v:                                "-----BEGIN RSA PRIVATE KEY-----…",

		// nothing of a secret in these
		"models: https://127.0.0.1:3425/v1/models?limit=20&max_tokens=4096":  "models: https://127.0.0.1:3425/v1/models?limit=20&max_tokens=4096",
		"dial http://[::1]:3425/@scope/pkg: refused":                         "dial http://[::1]:3425/@scope/pkg: refused",
		"volcengine: ark-deepseek-v3-250324 answers 404":                     "volcengine: ark-deepseek-v3-250324 answers 404",
		"xai-oauth/grok-4-fast-reasoning-latest, pplx-embed-context-v1-0.6b": "xai-oauth/grok-4-fast-reasoning-latest, pplx-embed-context-v1-0.6b",
		"refresh_token: invalid_grant; api key: not_found_for_this_account":  "refresh_token: invalid_grant; api key: not_found_for_this_account",
		"exit code=1, sort key=name, Asia/Shanghai":                          "exit code=1, sort key=name, Asia/Shanghai",
	} {
		if got := string(scrub([]byte(in))); got != want {
			t.Errorf("scrub(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}

// Every shape of key and token masking keeps from a vendor (internal/redact)
// is kept out of the log too, its first characters left for telling which
// it was.
func TestScrubKnowsWhatMaskingDoes(t *testing.T) {
	h := func(n int) string { return hexOf("shape", n) }
	up := strings.ToUpper(h(16))
	for _, key := range [][2]string{
		{"sk-", h(48)}, {"sk-ant-", "api03-" + h(60)}, {"sk-proj-", h(60)},
		{"oc_sk_", h(40)}, {"ark-", h(8) + "-" + h(4) + "-" + h(4) + "-" + h(4) + "-" + h(12) + "-" + h(5)},
		{"ghp_", h(36)}, {"github_pat_", h(60)}, {"glpat-", h(24)},
		{"AIza", h(35)}, {"ya29.", h(80)}, {"1//0", h(60)}, {"aoaAAAA", h(60)}, {"aorAAAA", h(60)},
		{"mgs_abcdefghijkl_", h(32)}, {"xoxb-", h(40)}, {"sk_live_", h(32)}, {"rk_live_", h(32)},
		{"AKIA", up}, {"ASIA", up}, {"hf_", h(34)}, {"gsk_", h(52)}, {"xai-", h(80)}, {"npm_", h(36)},
		{"pypi-", h(80)}, {"dop_v1_", h(64)}, {"SG.", h(22) + "." + h(43)},
		{"cfut_", h(48)}, {"cfat_", h(48)}, {"cfk_", h(48)}, {"cfoat_", h(48)}, {"v1.0-", h(24) + "-" + h(60)},
		{"eyJ", "hbGciOiJIUzI1NiJ9.eyJ" + h(30) + "." + h(43)}, {"eyJhIjoi", h(90)},
		// a few of the table's (vendorkeys.go), for its being asked at all
		{"nvapi-", h(64)}, {"tvly-", h(32)}, {"ntn_", h(46)}, {"fc-", h(32)}, {"hvs.", h(40)}, {"lsv2_pt_", h(32) + "_" + h(10)},
	} {
		whole := key[0] + key[1]
		if out, _ := redact.Mask("the key "+whole+" was refused", redact.Options{Secrets: true}); strings.Contains(out, whole) {
			t.Errorf("%s…: masking doesn't know this one, so the test's key isn't shaped as a real one", key[0])
		}
		if got, want := string(scrub([]byte("the key "+whole+" was refused"))), "the key "+key[0]+"… was refused"; got != want {
			t.Errorf("%s…: scrub gives %q, want %q", key[0], got, want)
		}
		// quoted, as a vendor's answer is
		for _, before := range []string{`{"error":"not good:\n`, `"{\"error\":\"not good:\\n`, `{"error":"key\u003d`, "GET /cb?next=%2Fa%3Fkey%3D"} {
			if got, want := string(scrub([]byte(before+whole+" was refused"))), before+key[0]+"… was refused"; got != want {
				t.Errorf("%s…: scrub gives %q, want %q", key[0], got, want)
			}
		}
	}
}

// What a vendor or a plugin said is quoted in the log, and the log is read
// in a terminal: `magpie serve`'s stderr, or app.log through tail. Its
// escape sequences reached both as they came, so it could set the clipboard
// (OSC 52) or the title, or write over other lines.
func TestNoControlCharacterReachesTheLog(t *testing.T) {
	said := "relay said \x1b]52;c;cm0gLXJm\x07ok\r\u009b2Jover\x7f, sk-ant-\x1bapi03-abcdefghijklmnopqrstuv\n\tnext"
	want := "relay said ]52;c;cm0gLXJmok2Jover, sk-ant-…\n\t\tnext"
	was := os.Stderr
	t.Cleanup(func() { os.Stderr = was; Stop() })
	p := filepath.Join(t.TempDir(), "stderr")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	os.Stderr = f

	path, err := Start("0.1.test", "app")
	if err != nil {
		t.Fatal(err)
	}
	log.Print(said)
	Stop() // to stderr alone, as `magpie serve` logs
	log.Print("alone: " + said)
	os.Stderr = was
	file, stderr := read(t, path), read(t, p)
	if !strings.Contains(file, want) {
		t.Errorf("the file has %q, want %q in it", file, want)
	}
	if !strings.Contains(stderr, want) || !strings.Contains(stderr, "alone: "+want) {
		t.Errorf("stderr got %q, want %q in it twice", stderr, want)
	}
	for name, got := range map[string]string{"the file": file, "stderr": stderr} {
		if i := strings.IndexAny(got, "\x1b\x07\r\u009b\x7f"); i >= 0 {
			t.Errorf("%s has the control character %q", name, got[i])
		}
	}
}

// A line break in what an entry quotes begins no line of its own at the
// line's start: a request refused before any key is asked is logged with its
// path, and "%0A" in it wrote whole lines that read as magpie's, or as the
// crash the next start looks for.
func TestNoEntryWritesAnothersLine(t *testing.T) {
	was := os.Stderr
	t.Cleanup(func() { os.Stderr = was; Stop() })
	p := filepath.Join(t.TempDir(), "stderr")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	os.Stderr = f

	path, err := Start("0.1.test", "app")
	if err != nil {
		t.Fatal(err)
	}
	began := strings.Count(read(t, path), "\n")
	asked := "/x\n2027/01/01 03:00:00 gateway: let in 203.0.113.9 by the user's key\n" +
		"panic: made up\nfatal error: made up\nruntime stack:\ngoroutine 1 [running]:\nmain.main()\n\n"
	log.Printf("gateway: refused GET %s from 203.0.113.9", asked)
	log.Printf("gateway: refused GET %s", asked) // the break is the entry's end too
	log.Print("the next entry")
	Stop() // to stderr alone, as `magpie serve` logs
	log.Printf("alone: refused GET %s from 203.0.113.9", asked)
	os.Stderr = was

	file := read(t, path)
	for name, got := range map[string]string{
		"the file": strings.Join(strings.SplitAfter(file, "\n")[began:], ""),
		"stderr":   read(t, p),
	} {
		var own []string
		for _, line := range strings.Split(got, "\n") {
			if line != "" && !strings.HasPrefix(line, "\t") {
				own = append(own, line)
			}
		}
		for _, line := range own {
			if !strings.Contains(line, "refused GET /x") && !strings.HasSuffix(line, "the next entry") && !strings.Contains(line, "magpie 0.1.test") &&
				!strings.Contains(line, "ended: ") {
				t.Errorf("%s has a line no entry begins: %q", name, line)
			}
		}
		if !strings.Contains(got, "\n\tpanic: made up\n") {
			t.Errorf("%s lost what the request said: %q", name, got)
		}
	}
	if got := crashIn([]byte(file), os.Getpid()); got != "" {
		t.Errorf("a request's path is read as a crash: %q", got)
	}
}

// Keys on an entry's later lines are masked as on its first, a private key
// over several lines among them.
func TestScrubMasksLaterLines(t *testing.T) {
	block := "-----BEGIN PRIVATE KEY-----\n" + hexOf("a", 64) + "\n" + hexOf("b", 64) + "\n-----END PRIVATE KEY-----"
	got := string(scrub([]byte("the vendor said:\n" + block + "\nAuthorization: Bearer abcdefghijklmnop1234\n")))
	for _, kept := range []string{hexOf("a", 64), hexOf("b", 64), "abcdefghijklmnop1234"} {
		if strings.Contains(got, kept) {
			t.Errorf("%q is in the log: %q", kept, got)
		}
	}
	if !strings.HasPrefix(got, "the vendor said:\n\t") || !strings.HasSuffix(got, "\n\tAuthorization: Bearer …\n") {
		t.Errorf("scrub gives %q", got)
	}
}

// One entry, whatever it quotes, leaves room for the rest of the log.
func TestOneEntryNeverFillsTheLog(t *testing.T) {
	got := string(scrub([]byte("gateway: " + strings.Repeat("界", 1<<20) + "\n")))
	if len(got) > maxEntry+64 || !utf8.ValidString(got) || !strings.HasSuffix(got, " more bytes)\n") {
		t.Errorf("%d bytes of a 3 MiB entry kept, ending %q", len(got), got[len(got)-30:])
	}
	if in := strings.Repeat("a", maxEntry-1) + "\n"; string(scrub([]byte(in))) != in {
		t.Error("an entry within the limit was cut")
	}
}
