package videoread

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/proc"
)

// The sound given starts where the range does, whether what macOS decoded
// starts later than it or before it, and is no longer than it.
func TestSoundStartsWithItsRange(t *testing.T) {
	const sample = 1.0 / soundRate
	pcm := []byte{1, 1, 2, 2, 3, 3}
	for _, x := range []struct {
		late, length float64
		want         []byte
	}{
		{0, 1, pcm},
		{2 * sample, 1, []byte{0, 0, 0, 0, 1, 1, 2, 2, 3, 3}},
		{-sample, 1, []byte{2, 2, 3, 3}},
		{-9 * sample, 1, []byte{}},
		{sample, 3 * sample, []byte{0, 0, 1, 1, 2, 2}},
	} {
		if got := inRange(pcm, x.late, x.length); !slices.Equal(got, x.want) {
			t.Errorf("%v late in %v: %v, want %v", x.late, x.length, got, x.want)
		}
	}
}

// Pictures in a codec macOS doesn't know, in a file it opens, are a kind of
// video it can't decode, not a fault in magpie's script; and an AVI of which
// it lists no track isn't a file with no video in it.
func TestPicturesMacOSCannotDecode(t *testing.T) {
	avi := filepath.Join(t.TempDir(), "clip.avi")
	if err := os.WriteFile(avi, []byte("RIFF\x00\x10\x00\x00AVI LIST"+strings.Repeat("\x00", 1000)), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{recoded(t, "avc1", "zz01"), avi} {
		if _, err := readWith(t.Context(), p, Ask{}, newAVFoundation); err != errKind {
			t.Errorf("%s: ended with %v", filepath.Base(p), err)
		}
	}
}

// Sound in a codec macOS doesn't know, whether it lists that track or not,
// is said to be there; ffmpeg reads it where there is one.
func TestSoundMacOSCannotDecode(t *testing.T) {
	asFromFinder(t)
	paths := []string{recoded(t, "mp4a", "zz01"), asMP3(t)}
	for _, p := range paths {
		c := mustRead(t, p, Ask{}, systemDecoders...)
		if len(c.Frames) != 8 || !c.HasSound || c.WAV != nil || c.SoundLost != errMacSound.Error() || !c.NoFFmpeg {
			t.Errorf("%s: %d frames, sound %v, lost %q, ffmpeg said missing: %v", filepath.Base(p), len(c.Frames), c.HasSound, c.SoundLost, c.NoFFmpeg)
		}
	}
	scripts(t, proc.SystemDirs("/opt/homebrew/bin")[0])
	for _, p := range paths {
		if c := mustRead(t, p, Ask{}, systemDecoders...); len(c.WAV) != wavHeader+64000 || c.SoundLost != "" || c.NoFFmpeg {
			t.Errorf("%s: %d bytes of sound, lost %q", filepath.Base(p), len(c.WAV), c.SoundLost)
		}
	}
}

// asMP3 is even.mp4 saying that its sound is MP3, of which macOS lists no
// track in an MP4.
func asMP3(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(clip(t, "even.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	for i := strings.Index(string(b), "esds"); i > 0 && i < len(b)-1; i++ {
		if b[i] == 0x40 && b[i+1] == 0x15 { // AAC, a sound stream
			b[i] = 0x6b
			p := filepath.Join(t.TempDir(), "mp3.mp4")
			if err := os.WriteFile(p, b, 0o600); err != nil {
				t.Fatal(err)
			}
			return p
		}
	}
	t.Fatal("even.mp4 has no AAC")
	return ""
}
