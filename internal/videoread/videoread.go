// Package videoread takes still frames and sound out of a video file on
// this computer, for a model that sees pictures and hears sound but takes no
// video. macOS decodes with AVFoundation, through osascript, so a build
// without cgo reads the same, and with the user's own ffmpeg what that
// can't; Windows and Linux with ffmpeg alone. magpie carries no decoder of
// its own and installs none. The decoding is always another process's, held
// to a time and a memory limit, and ends with the caller's context: a video
// is a stranger's file, and a decoder is where one bites.
package videoread

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"time"
)

// What one read gives at most.
const (
	// MaxFrames is how many frames.
	MaxFrames = 32
	// MaxEdge is a frame's longer side, in pixels.
	MaxEdge = 768
	// MaxSound is how much sound, in seconds.
	MaxSound = 60.0
	// MaxBytes is the frames and the sound together, as the base64 they are
	// sent in: magpie's MCP router takes a message of 16 MB, and the agent
	// sends them again with every request of the conversation.
	MaxBytes = 8 << 20
	// MaxFPS is the highest rate that can be asked for.
	MaxFPS = 240.0

	soundRate = 16000 // samples a second, one channel of 16 bits
	pcmSecond = soundRate * 2
)

var (
	// timeLimit is how long one read may take, all its processes together:
	// under the two minutes an agent waits for magpie's image tools.
	timeLimit = 100 * time.Second
	// memoryLimit is how much one decoding process, with what it starts,
	// may hold.
	memoryLimit int64 = 2 << 30
	// maxPixels is the largest picture that is decoded: 8K video is half
	// of it, and what a decoder holds grows with it.
	maxPixels = 8192 * 8192
	// turns are the reads that may decode at once.
	turns = make(chan struct{}, 2)
)

// Ask is what is wanted of a video. A nil Start is its beginning, a nil End
// its end, and a nil FPS one frame a second, or fewer when that many would
// be over MaxFrames.
type Ask struct{ Start, End, FPS *float64 }

// Frame is one picture: a JPEG, and when in the video it comes on screen.
type Frame struct {
	At    float64
	JPEG  []byte
	Still float64 // the last time read after it that shows the same; 0 with none
}

// Clip is what was read.
type Clip struct {
	Duration      float64
	Width, Height int  // as shown, turned the way the video says
	HasSound      bool // the video has a sound track

	Asked     Range // what was asked for, its defaults filled in
	Got       Range // what Frames cover
	Frames    []Frame
	Missing   int     // times whose picture couldn't be decoded
	Repeated  int     // times that show what the frame before them does, and are left out
	Cut       Cut     // why Got is less than Asked
	WAV       []byte  // the sound from Got.From on, 16 kHz mono; nil without
	SoundTo   float64 // where WAV ends
	SoundCut  bool    // WAV ends before Got does, at MaxSound
	SoundLost string  // the sound couldn't be decoded, and why
	Washed    bool    // an HDR video whose colours couldn't be brought to SDR
	NoFFmpeg  bool    // ffmpeg might decode what is missing, and isn't installed
}

// Range is a stretch of a video, in seconds, and the frames taken of it a
// second.
type Range struct{ From, To, FPS float64 }

// Cut is the limit that ended a read early.
type Cut int

const (
	Whole Cut = iota
	CutFrames
	CutBytes
)

// info is what a decoder says of a video before anything is read of it.
type info struct {
	duration      float64
	width, height int
	sound         bool
	washed        bool
}

// decoder reads one opened video.
type decoder interface {
	probe(context.Context) (info, error)
	// frames are the pictures on screen at times, in their order, each
	// with the time it came on screen. One that can't be decoded has no JPEG.
	frames(ctx context.Context, times []float64) ([]Frame, error)
	// sound is up to length seconds of 16 kHz mono 16-bit samples, the
	// first of them the one at from.
	sound(ctx context.Context, from, length float64) ([]byte, error)
}

// maker makes a decoder for an opened video.
type maker = func(*source) (decoder, error)

// errKind is a decoder's answer to a container or a codec it can't read:
// another decoder may.
var errKind = errors.New("this kind of video can't be decoded")

// Read reads what ask asks for of the video at path, an absolute one.
func Read(ctx context.Context, path string, ask Ask) (*Clip, error) {
	return readWith(ctx, path, ask, systemDecoders...)
}

// source is a video opened and judged: every process that decodes it opens
// this file and no other, whatever path comes to name meanwhile.
type source struct {
	file  *os.File
	path  string // names file for as long as it is open
	inher bool   // path is a descriptor the process has to be given
	kind  Kind
	dir   string // a folder of this read's own, gone with it
}

func readWith(ctx context.Context, path string, ask Ask, decoders ...maker) (*Clip, error) {
	if err := ask.check(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeoutCause(ctx, timeLimit, errTime)
	defer cancel()
	src, err := open(path)
	if err != nil {
		return nil, err
	}
	defer src.close()
	select {
	case turns <- struct{}{}:
		defer func() { <-turns }()
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
	if err := src.ready(ctx); err != nil {
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
		return nil, err
	}
	c, err := readFirst(ctx, src, ask, decoders)
	if err != nil && ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	if err != nil && !src.stillAt(path) {
		return nil, errReplaced
	}
	return c, err
}

// readFirst reads src with the first of decoders that decodes all that was
// asked for. The next is tried on a kind of video the one before it can't
// read, and for pictures or sound it couldn't decode; what it gives is taken
// when it lacks less and nothing the other had. All are held to the one ctx.
func readFirst(ctx context.Context, src *source, ask Ask, decoders []maker) (*Clip, error) {
	var best *Clip
	var why error
	for _, decode := range decoders {
		var c *Clip
		d, err := decode(src)
		if err == nil {
			c, err = read(ctx, d, ask)
		}
		switch {
		case err == nil && (best == nil || c.lacksLess(best)):
			best = c
		case best == nil:
			why = err
		case errors.Is(err, errNoFFmpeg):
			best.NoFFmpeg = true
		}
		if best == nil && !errors.Is(err, errKind) || best != nil && best.whole() || ctx.Err() != nil {
			break
		}
	}
	if best == nil {
		return nil, why
	}
	return best, nil
}

// whole is whether all that was read could be decoded.
func (c *Clip) whole() bool { return c.Missing == 0 && c.SoundLost == "" }

func (c *Clip) lacksLess(than *Clip) bool {
	mute, was := c.SoundLost != "", than.SoundLost != ""
	return c.Missing <= than.Missing && (was || !mute) && (c.Missing < than.Missing || was && !mute)
}

var errReplaced = errors.New("another file took its place while it was being read: try again")

var errTime = fmt.Errorf("decoding took longer than %.0f seconds and was stopped: ask for a shorter range or fewer frames", timeLimit.Seconds())

// check refuses an ask no video could answer.
func (a Ask) check() error {
	switch {
	case a.Start != nil && *a.Start < 0:
		return errors.New("start is in seconds from the beginning of the video: it can't be negative")
	case a.End != nil && *a.End <= at(a.Start, 0):
		return errors.New("end has to be after start")
	case a.FPS != nil && (*a.FPS <= 0 || *a.FPS > MaxFPS):
		return fmt.Errorf("fps has to be over 0 and at most %.0f", MaxFPS)
	}
	return nil
}

func at(v *float64, or float64) float64 {
	if v == nil {
		return or
	}
	return *v
}

func read(ctx context.Context, d decoder, ask Ask) (*Clip, error) {
	v, err := d.probe(ctx)
	if err != nil {
		return nil, err
	}
	if v.width*v.height > maxPixels {
		return nil, fmt.Errorf("its picture is %dx%d: videos up to %d pixels are read", v.width, v.height, maxPixels)
	}
	if !(v.duration > 0) || math.IsInf(v.duration, 0) {
		return nil, errors.New("it has no length: it may be cut off or still being written")
	}
	if at(ask.Start, 0) >= v.duration {
		return nil, fmt.Errorf("start is past the end: the video is %.3f seconds long", v.duration)
	}
	asked, times, cut := plan(ask, v.duration)
	c := &Clip{Duration: v.duration, Width: v.width, Height: v.height, HasSound: v.sound, Asked: asked, Got: asked, Cut: cut, Washed: v.washed}
	if cut != Whole {
		c.Got.To = asked.From + float64(len(times))/asked.FPS
	}
	frames, err := d.frames(ctx, times)
	if err != nil {
		return nil, err
	}
	var pcm []byte
	if v.sound {
		if pcm, err = d.sound(ctx, asked.From, min(c.Got.To-asked.From, MaxSound)); err != nil {
			if ctx.Err() != nil {
				return nil, err
			}
			c.SoundLost, pcm = err.Error(), nil
		}
	}
	c.fit(times, frames, pcm)
	if len(c.Frames) == 0 {
		return nil, errors.New("none of its pictures could be decoded")
	}
	return c, nil
}

// plan is the range ask means in a video of duration, the times to take its
// frames at, and whether MaxFrames cut it. A rate that was asked for is
// kept and the range is cut; with none, the frames are spread over the
// range, so a first look at a long video shows all of it.
func plan(ask Ask, duration float64) (Range, []float64, Cut) {
	r := Range{From: at(ask.Start, 0), To: min(at(ask.End, duration), duration)}
	span := r.To - r.From
	r.FPS = min(1, MaxFrames/span)
	if ask.FPS != nil {
		r.FPS = *ask.FPS
	}
	// a hair less, so 20 s at 1 a second is 20 frames and not a 21st that
	// rounding let in
	n := max(1, int(math.Ceil(span*r.FPS-1e-6)))
	cut := Whole
	if n > MaxFrames {
		n, cut = MaxFrames, CutFrames
	}
	times := make([]float64, n)
	for i := range times {
		times[i] = r.From + float64(i)/r.FPS
	}
	return r, times, cut
}

// fit keeps the frames from the first on, and the sound beside them, that
// are within MaxBytes, and says where that ended. A frame that shows what
// the last one kept does is not kept: that one is told it was still there.
// It is compared with the one kept and not with the one before it, so what
// changes slowly is seen once it has changed enough.
func (c *Clip) fit(times []float64, frames []Frame, pcm []byte) {
	sound := func(to float64) int { // bytes of pcm up to to
		return min(len(pcm), int((to-c.Got.From)*soundRate)*2)
	}
	size, last := 0, []plane(nil)
	for i, f := range frames {
		until := c.Got.To
		if i+1 < len(times) {
			until = times[i+1]
		}
		n, same := len(c.Frames), false
		var now []plane
		if f.JPEG != nil {
			now = planes(f.JPEG)
			// after one that couldn't be decoded, nobody knows
			same = n > 0 && (f.At == c.Frames[n-1].At || still(last, now))
		}
		if f.JPEG != nil && !same {
			size += base64.StdEncoding.EncodedLen(len(f.JPEG))
		}
		if wav := base64.StdEncoding.EncodedLen(wavHeader + sound(until)); i > 0 && size+wav > MaxBytes {
			c.Cut, c.Got.To = CutBytes, times[i]
			break
		}
		switch {
		case f.JPEG == nil:
			c.Missing++
			last = nil
		case same:
			c.Repeated++
			c.Frames[n-1].Still = times[i]
		default:
			c.Frames, last = append(c.Frames, f), now
		}
	}
	if pcm = pcm[:sound(c.Got.To)]; len(pcm) > 0 {
		c.WAV = wav(pcm)
		c.SoundTo = c.Got.From + float64(len(pcm))/pcmSecond
		c.SoundCut = c.Got.To-c.Got.From > MaxSound
	}
}

const wavHeader = 44

// wav is pcm as a WAV file.
func wav(pcm []byte) []byte {
	b := make([]byte, 0, wavHeader+len(pcm))
	b = append(b, "RIFF"...)
	b = binary.LittleEndian.AppendUint32(b, uint32(wavHeader-8+len(pcm)))
	b = append(b, "WAVEfmt "...)
	b = binary.LittleEndian.AppendUint32(b, 16)
	b = binary.LittleEndian.AppendUint16(b, 1) // PCM
	b = binary.LittleEndian.AppendUint16(b, 1) // one channel
	b = binary.LittleEndian.AppendUint32(b, soundRate)
	b = binary.LittleEndian.AppendUint32(b, pcmSecond)
	b = binary.LittleEndian.AppendUint16(b, 2)  // bytes a sample
	b = binary.LittleEndian.AppendUint16(b, 16) // bits a sample
	b = append(b, "data"...)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(pcm)))
	return append(b, pcm...)
}
