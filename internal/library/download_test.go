package library

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// NiroD721 on X: a skill's install shows how far its download has come,
// and one stopped or broken partway leaves nothing behind, neither in the
// temp dir nor in the library's folder, and no skill an agent is given.

// dlRepo is a fake codeload whose answer each test picks, and a temp dir
// of the test's own, to see what a download leaves there.
func dlRepo(t *testing.T, answer func(w http.ResponseWriter, r *http.Request, body []byte)) (home, tmp string) {
	t.Helper()
	home = sandbox(t)
	tmp = t.TempDir()
	for _, k := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(k, tmp)
	}
	body := tarball(t, map[string]string{
		"skills/pdf/SKILL.md": "---\nname: pdf\ndescription: PDFs\n---\n",
		"skills/pdf/forms.md": strings.Repeat("forms ", 4096),
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { answer(w, r, body) }))
	t.Cleanup(srv.Close)
	old := tarballURL
	tarballURL = func(repo, ref string) string { return srv.URL + "/" + repo }
	t.Cleanup(func() { tarballURL = old })
	t.Cleanup(forgetProbes)
	return home, tmp
}

// nothingLeft fails when a download or an install left anything: a
// folder in the temp dir, the skill in the library or its folder, or a
// half-made one in staging.
func nothingLeft(t *testing.T, home, tmp string) {
	t.Helper()
	if left := leftDownloads(tmp); len(left) > 0 {
		t.Errorf("the temp dir kept %v", left)
	}
	if left := leftDownloads(downloadsDir()); len(left) > 0 {
		t.Errorf("the library's downloads kept %v", left)
	}
	if _, err := os.Stat(skillDir("pdf")); !os.IsNotExist(err) {
		t.Errorf("the library's folder has pdf: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude/skills/pdf")); !os.IsNotExist(err) {
		t.Errorf("Claude Code was given pdf: %v", err)
	}
	if l, err := load(); err != nil {
		t.Fatal(err)
	} else if l.skill("pdf") != nil {
		t.Error("the library lists pdf")
	}
	if es, _ := os.ReadDir(staging()); len(es) > 0 {
		t.Errorf("staging kept %d", len(es))
	}
}

// waitFor waits until the job's state says ok, or fails.
func waitFor(t *testing.T, job string, ok func(DownloadState) bool) DownloadState {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		if st, on := Download(job); on && ok(st) {
			return st
		}
		if time.Now().After(deadline) {
			st, on := Download(job)
			t.Fatalf("job %s never got there: %+v (on: %v)", job, st, on)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A download that stalls halfway is stopped by Cancel: the request ends,
// what had come is removed, and nothing is installed. Its bar filled as
// far as the bytes that had come, out of the length GitHub said.
func TestDownloadCancelledWhileStalled(t *testing.T) {
	release := make(chan struct{})
	home, tmp := dlRepo(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		w.Write(body[:len(body)/2])
		w.(http.Flusher).Flush()
		select { // the line goes quiet
		case <-release:
		case <-r.Context().Done():
		}
	})
	t.Cleanup(func() { close(release) }) // before the server closes

	ctx, done := WithDownload(context.Background(), "stall")
	defer done()
	errc := make(chan error, 1)
	go func() {
		_, err := InstallMarketSkillCtx(ctx, "owner/stall", "pdf", []string{"claude"})
		errc <- err
	}()
	st := waitFor(t, "stall", func(st DownloadState) bool { return st.Phase == "download" && st.Got > 0 })
	if st.Total <= 0 || st.Got >= st.Total {
		t.Errorf("progress %+v: want a known total and part of it", st)
	}
	CancelDownload("stall")
	select {
	case err := <-errc:
		if !errors.Is(err, ErrCancelled) {
			t.Fatalf("got %v, want cancelled", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Cancel didn't stop the download")
	}
	nothingLeft(t, home, tmp)
}

// A download whose line breaks partway fails in plain words, keeps
// nothing, and the same install tried again goes in whole.
func TestDownloadFailsMidBodyThenRetry(t *testing.T) {
	var broken atomic.Bool
	broken.Store(true)
	home, tmp := dlRepo(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		if !broken.Load() {
			w.Write(body)
			return
		}
		conn, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		fmt.Fprintf(buf, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n", len(body))
		buf.Write(body[:len(body)/2])
		buf.Flush()
		conn.Close()
	})
	ctx, done := WithDownload(context.Background(), "broken")
	_, err := InstallMarketSkillCtx(ctx, "owner/broken", "pdf", []string{"claude"})
	done()
	if err == nil || !strings.Contains(err.Error(), "stopped partway") || !strings.Contains(err.Error(), "try again") {
		t.Fatalf("got %v, want the download said to have stopped partway", err)
	}
	nothingLeft(t, home, tmp)
	if _, on := Download("broken"); on {
		t.Error("the job outlived its request")
	}

	broken.Store(false)
	ctx, done = WithDownload(context.Background(), "again")
	defer done()
	r, err := InstallMarketSkillCtx(ctx, "owner/broken", "pdf", []string{"claude"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Installed) != 1 || r.Installed[0] != "pdf" {
		t.Fatalf("installed %v", r.Installed)
	}
	if s := read(t, filepath.Join(home, ".claude/skills/pdf/forms.md")); s != strings.Repeat("forms ", 4096) {
		t.Errorf("forms.md is %d bytes", len(s))
	}
	if es, _ := os.ReadDir(staging()); len(es) > 0 {
		t.Errorf("staging kept %d", len(es))
	}
}

// A repository GitHub doesn't have fails as before, and leaves nothing.
func TestDownloadNotFound(t *testing.T) {
	home, tmp := dlRepo(t, func(w http.ResponseWriter, r *http.Request, body []byte) { http.NotFound(w, r) })
	ctx, done := WithDownload(context.Background(), "gone")
	defer done()
	_, err := InstallMarketSkillCtx(ctx, "owner/gone", "pdf", []string{"claude"})
	if err == nil || !strings.Contains(err.Error(), "GitHub has no repository owner/gone") {
		t.Fatalf("got %v", err)
	}
	nothingLeft(t, home, tmp)
}

// A Cancel that reaches the server before its install does stops it as
// it starts, and GitHub isn't asked.
func TestDownloadCancelledBeforeItStarts(t *testing.T) {
	var asked atomic.Int32
	home, tmp := dlRepo(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		asked.Add(1)
		w.Write(body)
	})
	CancelDownload("early")
	ctx, done := WithDownload(context.Background(), "early")
	defer done()
	if _, err := ProbeSkillsCtx(ctx, "owner/early"); !errors.Is(err, ErrCancelled) {
		t.Fatalf("got %v, want cancelled", err)
	}
	if n := asked.Load(); n != 0 {
		t.Errorf("GitHub was asked %d times", n)
	}
	nothingLeft(t, home, tmp)
}

// Cancel after the files came, before the library's change: nothing is
// installed. The change itself, once begun, isn't stopped halfway.
func TestDownloadCancelledBeforeInstalling(t *testing.T) {
	home, tmp := dlRepo(t, func(w http.ResponseWriter, r *http.Request, body []byte) { w.Write(body) })
	if _, err := ProbeSkills("owner/late"); err != nil { // the files kept for the install
		t.Fatal(err)
	}
	ctx, done := WithDownload(context.Background(), "late")
	defer done()
	CancelDownload("late")
	if _, err := InstallMarketSkillCtx(ctx, "owner/late", "pdf", []string{"claude"}); !errors.Is(err, ErrCancelled) {
		t.Fatalf("got %v, want cancelled", err)
	}
	forgetProbes()
	nothingLeft(t, home, tmp)

	// begun, the change goes on: a Cancel then is too late to stop it
	ctx2, done2 := WithDownload(context.Background(), "begun")
	defer done2()
	if !dlInstalling(ctx2) {
		t.Fatal("not installing")
	}
	CancelDownload("begun")
	if ctx2.Err() != nil {
		t.Error("a Cancel stopped an install under way")
	}
}

// An install a magpie quit in the middle of leaves its half in staging,
// never in the library's folder: the next install clears it.
func TestHalfInstallStaysOutOfTheLibrary(t *testing.T) {
	home, _ := dlRepo(t, func(w http.ResponseWriter, r *http.Request, body []byte) { w.Write(body) })
	half := filepath.Join(staging(), "pdf")
	write(t, filepath.Join(half, "SKILL.md"), "---\nname: pdf\n---\n")
	ok(t)(InstallMarketSkill("owner/whole", "pdf", []string{"claude"}))
	if _, err := os.Stat(half); !os.IsNotExist(err) {
		t.Errorf("the half install is still there: %v", err)
	}
	if s := read(t, filepath.Join(home, ".claude/skills/pdf/forms.md")); len(s) != len(strings.Repeat("forms ", 4096)) {
		t.Errorf("forms.md is %d bytes", len(s))
	}
}
