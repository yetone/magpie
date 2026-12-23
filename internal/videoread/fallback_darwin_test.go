package videoread

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/proc"
)

// asFromFinder is the PATH an app opened from Finder has.
func asFromFinder(t *testing.T) { t.Setenv("PATH", "/usr/bin:/bin:/usr/sbin:/sbin") }

// What macOS reads never goes to ffmpeg; what it can't is read with the
// user's own, found where Homebrew puts it though the app's PATH hasn't
// that; and without both of its programs the error says what they would do.
func TestFFmpegReadsWhatMacOSCannot(t *testing.T) {
	asFromFinder(t)
	for _, dir := range proc.SystemDirs("/opt/homebrew/bin", "/usr/local/bin") {
		log := scripts(t, dir)
		if c := mustRead(t, clip(t, "even.mp4"), Ask{}, systemDecoders...); len(c.Frames) != 8 {
			t.Errorf("%d frames of a video macOS reads", len(c.Frames))
		}
		if b, _ := os.ReadFile(log); len(b) > 0 {
			t.Errorf("ffmpeg was run on a video macOS reads:\n%s", b)
		}
		for _, p := range []string{clip(t, "clip.webm"), recoded(t, "avc1", "zz01")} {
			c := mustRead(t, p, Ask{}, systemDecoders...)
			if len(c.Frames) != 2 || string(c.Frames[0].JPEG) != "jpeg\n" || len(c.WAV) != wavHeader+64000 || c.NoFFmpeg {
				t.Errorf("%s: %d frames, %d bytes of sound", filepath.Base(p), len(c.Frames), len(c.WAV))
			}
		}
		for _, name := range []string{"ffprobe", "ffmpeg"} {
			if err := os.Remove(filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
			_, err := Read(t.Context(), clip(t, "clip.webm"), Ask{})
			if err != errNoFFmpeg || !strings.HasPrefix(err.Error(), "macOS can't decode this kind of video (WebM, MKV") {
				t.Errorf("without %s: %v", name, err)
			}
		}
	}
}
