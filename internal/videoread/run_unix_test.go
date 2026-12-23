//go:build !windows

package videoread

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// hung is a decoder whose process never ends by itself, and starts another
// that doesn't either.
type hung struct {
	*source
	pid string // where the second one's pid is written
}

func (h *hung) probe(ctx context.Context) (info, error) {
	_, err := h.run(ctx, 100, "/bin/sh", "-c", `sleep 300 & echo $! > "$1.new"; mv "$1.new" "$1"; wait`, "sh", h.pid)
	return info{}, err
}
func (h *hung) frames(context.Context, []float64) ([]Frame, error)      { return nil, nil }
func (h *hung) sound(context.Context, float64, float64) ([]byte, error) { return nil, nil }

func set[T any](t *testing.T, at *T, v T) {
	was := *at
	*at = v
	t.Cleanup(func() { *at = was })
}

// A decode ends with the request it is for, and at the time limit, and so
// does all it started.
func TestDecodingEnds(t *testing.T) {
	for _, how := range []string{"request", "time"} {
		t.Run(how, func(t *testing.T) {
			pid := filepath.Join(t.TempDir(), "pid")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			want := "context canceled"
			if how == "time" {
				set(t, &timeLimit, 2*time.Second)
				want = "took longer"
			}
			ended := make(chan error, 1)
			go func() {
				_, err := readWith(ctx, clip(t, "even.mp4"), Ask{}, func(s *source) (decoder, error) { return &hung{s, pid}, nil })
				ended <- err
			}()
			var b []byte
			for len(b) == 0 {
				select {
				case err := <-ended:
					t.Fatalf("ended before its process had started: %v", err)
				case <-time.After(10 * time.Millisecond):
					b, _ = os.ReadFile(pid)
				}
			}
			child, err := strconv.Atoi(strings.TrimSpace(string(b)))
			if err != nil {
				t.Fatal(err)
			}
			if how == "request" {
				cancel()
			}
			select {
			case err := <-ended:
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("ended with %v", err)
				}
			case <-time.After(time.Minute):
				t.Fatal("still decoding")
			}
			for end := time.Now().Add(time.Minute); syscall.Kill(child, 0) == nil; time.Sleep(10 * time.Millisecond) {
				if time.Now().After(end) {
					_ = syscall.Kill(child, syscall.SIGKILL)
					t.Fatal("what it started is still running")
				}
			}
		})
	}
}

func opened(t *testing.T) *source {
	t.Helper()
	s, err := open(clip(t, "even.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.close)
	if err := s.ready(t.Context()); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestDecodingHoldsOnlySoMuch(t *testing.T) {
	set(t, &memoryLimit, 40<<20)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	// one read fills its buffer, so it holds too much at once on a busy machine too
	_, err := opened(t).run(ctx, 100, "/bin/dd", "if=/dev/zero", "of=/dev/null", "bs=120000000")
	if err == nil || !strings.Contains(err.Error(), "more than 40 MB of memory") {
		t.Errorf("ended with %v", err)
	}
}

func TestDecoderSaysOnlySoMuch(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	if _, err := opened(t).run(ctx, 1000, "/bin/sh", "-c", "exec yes"); err == nil || !strings.Contains(err.Error(), "more than was expected") {
		t.Errorf("ended with %v", err)
	}
}

// Two decode at once; a third waits, and stops waiting when its request
// ends.
func TestOnlySoManyDecodeAtOnce(t *testing.T) {
	for range 2 {
		turns <- struct{}{}
		defer func() { <-turns }()
	}
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(100*time.Millisecond, cancel)
	_, err := readWith(ctx, clip(t, "even.mp4"), Ask{}, func(*source) (decoder, error) {
		t.Error("one more was decoded")
		return &fake{}, nil
	})
	if err != context.Canceled {
		t.Errorf("ended with %v", err)
	}
}

// A pipe has no end to wait for and a device no size: neither is a file, and
// opening one doesn't hang.
func TestNotARegularFile(t *testing.T) {
	pipe := filepath.Join(t.TempDir(), "video.mp4")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{pipe, "/dev/zero"} {
		ended := make(chan error, 1)
		go func() {
			_, err := Read(t.Context(), p, Ask{})
			ended <- err
		}()
		select {
		case err := <-ended:
			if err == nil || !strings.Contains(err.Error(), "regular file") {
				t.Errorf("%s: %v", p, err)
			}
		case <-time.After(time.Minute):
			t.Fatalf("%s: still being opened", p)
		}
	}
}

// scripts puts an ffmpeg and an ffprobe in dir that write down what they are
// asked, and answer that any video is two pictures and two seconds of sound.
// Like the real one, this ffmpeg fails when its sound's file is there already.
func scripts(t *testing.T, dir string) (log string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	log = filepath.Join(t.TempDir(), "log")
	for name, says := range map[string]string{
		"ffprobe": `case "$*" in *packet=*) printf '0.0,0.0,K__\n1.0,1.0,___\n';; *) echo '{"streams":[{"index":0,"codec_type":"video","width":2,"height":2},{"index":1,"codec_type":"audio"}],"format":{"duration":"2.0"}}';; esac`,
		"ffmpeg":  `for last; do :; done; case "$last" in *%d.jpg) for i in 1 2; do echo jpeg > "${last%%%d.jpg}$i.jpg"; done;; *) [ ! -e "$last" ] && head -c 64000 /dev/zero > "$last";; esac`,
	} {
		body := "#!/bin/sh\n{ echo \"" + name + "\"; for a; do printf '%s\\n' \"$a\"; done; echo; } >> '" + log + "'\n" + says + "\n"
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Remove(p) }) // dir may be one every test looks in
	}
	return log
}

// macOS leaves the sound it had written when it gives up partway: ffmpeg's
// goes beside it.
func TestSoundBesideWhatMacOSLeft(t *testing.T) {
	dir := t.TempDir()
	scripts(t, dir)
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	src := opened(t)
	if err := os.WriteFile(filepath.Join(src.dir, "sound"), []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	d, err := newFFmpeg(src)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := d.sound(t.Context(), 0, 2); err != nil || len(got) != 64000 {
		t.Errorf("%d bytes of sound: %v", len(got), err)
	}
}

// An AVI says when a frame is decoded, not when it comes on screen, and
// ffmpeg gives each frame the time of the last one read when it came out: two
// frames late where the decoder holds back two. The frames asked for are the
// ones on screen at those times, and say those times.
func TestAVIFramesKeepTheirTimes(t *testing.T) {
	dir := t.TempDir()
	log := scripts(t, dir)
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	probe := `#!/bin/sh
case "$*" in *packet=*) for i in 0 1 2 3 4 5 6 7 8 9; do echo "N/A,0.$i,___"; done;; *) echo '{"streams":[{"index":0,"codec_type":"video","width":2,"height":2,"has_b_frames":2}],"format":{"duration":"1.0"}}';; esac
`
	if err := os.WriteFile(filepath.Join(dir, "ffprobe"), []byte(probe), 0o700); err != nil {
		t.Fatal(err)
	}
	c := mustRead(t, clip(t, "even.mp4"), Ask{Start: num(0), End: num(1), FPS: num(2)}, newFFmpeg)
	if len(c.Frames) != 2 || c.Frames[0].At != 0 || c.Frames[1].At != 0.5 {
		t.Errorf("frames %v, want the ones at 0 and 0.5", c.Frames)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if want := "select='between(t,0.199700,0.200300)+between(t,0.699700,0.700300)'"; !strings.Contains(string(b), want) {
		t.Errorf("ffmpeg wasn't asked for %s:\n%s", want, b)
	}
}

// ffmpeg is told what it reads and that it may open files only: every run
// over the video says so, and names it by what was opened, not by its path.
func TestFFmpegIsHeldToTheFile(t *testing.T) {
	dir := t.TempDir()
	log := scripts(t, dir)
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	for name, demuxer := range map[string]string{"even.mp4": "mov", "clip.webm": "matroska"} {
		if err := os.WriteFile(log, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		c := mustRead(t, clip(t, name), Ask{}, newFFmpeg)
		if len(c.Frames) != 2 || len(c.WAV) != wavHeader+64000 {
			t.Errorf("%d frames and %d bytes of sound", len(c.Frames), len(c.WAV))
		}
		b, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		runs := strings.Split(strings.TrimSpace(string(b)), "\n\n")
		if len(runs) != 4 {
			t.Fatalf("%d runs, want a probe, its packets, the frames and the sound:\n%s", len(runs), b)
		}
		for _, run := range runs {
			before, input, ok := strings.Cut(run, "\n-i\nfile:/")
			if !ok || !strings.Contains(before, "\n-f\n"+demuxer+"\n") && !strings.HasSuffix(before, "\n-f\n"+demuxer) || !strings.Contains(before, "\n-protocol_whitelist\nfile\n") {
				t.Errorf("run without its demuxer or protocol:\n%s", run)
			}
			if demuxer == "mov" && !strings.Contains(before, "\n-enable_drefs\n0") {
				t.Errorf("run that may follow a reference to another file:\n%s", run)
			}
			if input, _, _ := strings.Cut(input, "\n"); strings.HasSuffix(input, name) {
				t.Errorf("run on the path, not on what was opened: %s", input)
			}
		}
	}
}

func TestWithoutFFmpeg(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		t.Fatalf("still found: %s", p)
	}
	_, err := readWith(t.Context(), clip(t, "even.mp4"), Ask{}, newFFmpeg)
	if err != errNoFFmpeg || !strings.Contains(err.Error(), "install ffmpeg") {
		t.Errorf("ended with %v", err)
	}
}
