package videoread

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/yetone/magpie/internal/proc"
)

// ffmpeg decodes with the user's own ffmpeg and ffprobe. Both are told
// which demuxer reads the file and that they may open files only, and are
// given the one file by a name magpie made, so nothing in it has them open
// another or the network.
type ffmpeg struct {
	src             *source
	ffmpeg, ffprobe string
	video           int // the video stream's index in the file
	hdr             bool
	tones           bool // this ffmpeg's scale filter converts HDR
	held            int  // frames the decoder holds back to put them in order
}

func newFFmpeg(s *source) (decoder, error) {
	d := &ffmpeg{src: s, ffmpeg: proc.FindTool("ffmpeg"), ffprobe: proc.FindTool("ffprobe")}
	if d.ffmpeg == "" || d.ffprobe == "" {
		return nil, errNoFFmpeg
	}
	return d, nil
}

var errNoFFmpeg = errors.New("reading a video on this computer needs ffmpeg, and it isn't installed: install ffmpeg (with ffprobe), have it on the PATH, and try again")

// maxPackets is the most ffprobe may say: every packet of a day of 60 fps
// video is under it.
const maxPackets = 128 << 20

// input is the options both programs open the file with.
func (d *ffmpeg) input() []string {
	in := []string{"-v", "error", "-protocol_whitelist", "file", "-max_pixels", strconv.Itoa(maxPixels), "-f", d.src.kind.demuxer()}
	if d.src.kind.demuxer() == "mov" {
		in = append(in, "-enable_drefs", "0", "-use_absolute_path", "0")
	}
	return in
}

func (d *ffmpeg) probing(ctx context.Context, args ...string) ([]byte, error) {
	args = append(append(d.input(), args...), "-i", "file:"+d.src.path)
	return d.src.run(ctx, maxPackets, d.ffprobe, args...)
}

func (d *ffmpeg) probe(ctx context.Context) (info, error) {
	out, err := d.probing(ctx, "-show_entries", "format=duration:stream=index,codec_type,width,height,has_b_frames,color_transfer:stream_disposition=attached_pic:stream_side_data=rotation", "-of", "json")
	if err != nil {
		return info{}, err
	}
	var said struct {
		Format  struct{ Duration string }
		Streams []struct {
			Index         int
			Type          string `json:"codec_type"`
			Width, Height int
			Held          int    `json:"has_b_frames"`
			Transfer      string `json:"color_transfer"`
			Disposition   struct {
				Attached int `json:"attached_pic"`
			}
			Side []struct{ Rotation float64 } `json:"side_data_list"`
		}
	}
	if err := json.Unmarshal(out, &said); err != nil {
		return info{}, fmt.Errorf("ffprobe: %w", err)
	}
	v := info{}
	d.video = -1
	for _, s := range said.Streams {
		switch {
		case s.Type == "audio":
			v.sound = true
		case s.Type == "video" && d.video < 0 && s.Disposition.Attached == 0:
			d.video, d.held, v.width, v.height = s.Index, s.Held, s.Width, s.Height
			d.hdr = s.Transfer == "smpte2084" || s.Transfer == "arib-std-b67"
			for _, side := range s.Side {
				if math.Abs(math.Mod(side.Rotation, 180)) == 90 {
					v.width, v.height = v.height, v.width
				}
			}
		}
	}
	if d.video < 0 {
		return info{}, errNoVideo
	}
	if d.hdr {
		help, err := d.src.run(ctx, 1<<20, d.ffmpeg, "-hide_banner", "-h", "filter=scale")
		if err != nil {
			return info{}, err
		}
		d.tones = strings.Contains(string(help), "out_transfer")
		v.washed = !d.tones
	}
	if v.duration, err = strconv.ParseFloat(said.Format.Duration, 64); err != nil {
		// a WebM recorded in a browser doesn't say how long it is
		shots, err := d.packets(ctx, "")
		if err != nil {
			return info{}, err
		}
		if n := len(shots); n > 1 {
			v.duration = 2*shots[n-1].at - shots[n-2].at
		}
	}
	return v, nil
}

var errNoVideo = errors.New("there is no video in it")

// shot is one frame: when it comes on screen, and when ffmpeg says it does.
type shot struct{ at, said float64 }

// packets is the frames of an interval, as ffprobe takes one, in the order
// they come on screen. An AVI says only when each is decoded, one after
// another: as a list those are the times on screen, and ffmpeg gives a frame
// the time of the last one it had read when the frame came out.
func (d *ffmpeg) packets(ctx context.Context, interval string) ([]shot, error) {
	args := []string{"-select_streams", strconv.Itoa(d.video), "-show_entries", "packet=pts_time,dts_time,flags", "-of", "csv=p=0"}
	if interval != "" {
		args = append(args, "-read_intervals", interval)
	}
	out, err := d.probing(ctx, args...)
	if err != nil {
		return nil, err
	}
	var pts, dts []float64
	unsaid, late := false, 0
	for line := range strings.Lines(string(out)) {
		f := strings.Split(strings.TrimSpace(line), ",")
		if len(f) < 3 || strings.Contains(f[2], "D") {
			continue // an edit list leaves this one out
		}
		shown, noPTS := strconv.ParseFloat(f[0], 64)
		if noPTS == nil {
			pts = append(pts, shown)
		}
		if t, err := strconv.ParseFloat(f[1], 64); err == nil {
			dts = append(dts, t)
			if noPTS != nil {
				unsaid, late = true, d.held
			}
		}
	}
	if unsaid {
		pts = dts
	}
	slices.Sort(pts)
	shots := make([]shot, len(pts))
	for i, t := range pts {
		shots[i] = shot{t, t}
		if last := len(pts) - 1; i+late <= last {
			shots[i].said = pts[i+late]
		} else if last > 0 { // past the last one, it counts on
			shots[i].said = pts[last] + float64(i+late-last)*(pts[last]-pts[last-1])
		}
	}
	return shots, nil
}

const (
	// together is how far apart, in seconds, frames still are read in one
	// go; past it, starting again at the next one is quicker than decoding
	// all that is between.
	together = 5.0
	// fromStart is how near the beginning a read starts there: a video may
	// have nothing to seek to before its first frame.
	fromStart = 2.0
)

func (d *ffmpeg) frames(ctx context.Context, times []float64) ([]Frame, error) {
	var got []Frame
	for len(times) > 0 {
		n := 1
		for n < len(times) && times[n]-times[n-1] <= together {
			n++
		}
		some, err := d.stretch(ctx, times[:n], len(got))
		if err != nil {
			return nil, err
		}
		got, times = append(got, some...), times[n:]
	}
	return got, nil
}

// stretch reads the frames on screen at times, all near each other: the
// last to come on by each. Which those are is read off the file's own
// timestamps, so a video whose frames come unevenly gives the right ones.
func (d *ffmpeg) stretch(ctx context.Context, times []float64, done int) ([]Frame, error) {
	first, last := times[0], times[len(times)-1]
	// a second more: a frame is stored after the later one it is made from
	until := "%" + seconds(last+1)
	interval := until
	if first >= fromStart {
		interval = seconds(first) + until
	}
	shots, err := d.packets(ctx, interval)
	if (err != nil || len(shots) == 0 || shots[0].at > first) && interval != until {
		// no index to seek by: from the beginning, then
		shots, err = d.packets(ctx, until)
	}
	if err != nil {
		return nil, err
	}
	got := make([]Frame, len(times))
	if len(shots) == 0 {
		return got, nil
	}
	at := func(s shot, t float64) int { return cmp.Compare(s.at, t) }
	var picks []shot
	for i, t := range times {
		// the first frame past t, less one
		k, _ := slices.BinarySearchFunc(shots, t+timeSlack, at)
		s := shots[max(0, k-1)]
		got[i].At = s.at
		if len(picks) == 0 || picks[len(picks)-1] != s {
			picks = append(picks, s)
		}
	}
	files, err := d.stills(ctx, picks, fmt.Sprintf("f%d", done))
	if err != nil {
		return nil, err
	}
	for i := range got {
		k, _ := slices.BinarySearchFunc(picks, got[i].At, at)
		got[i].JPEG = files[k]
	}
	return got, nil
}

// timeSlack is how far off a timestamp may be written: Matroska's are whole
// milliseconds.
const timeSlack = 0.0006

// stills decodes the frames, each as a JPEG, nil for one that can't be.
func (d *ffmpeg) stills(ctx context.Context, shots []shot, name string) ([][]byte, error) {
	pick := make([]string, len(shots))
	for i, s := range shots {
		pick[i] = fmt.Sprintf("between(t,%s,%s)", seconds(s.said-timeSlack/2), seconds(s.said+timeSlack/2))
	}
	side := strconv.Itoa(MaxEdge)
	small := "min(1," + side + "/max(iw*sar,ih))"
	// JPEG's colours are BT.601's, whatever the video's are
	scale := "scale=w='max(2,trunc(iw*sar*" + small + "/2)*2)':h='max(2,trunc(ih*" + small + "/2)*2)':out_color_matrix=bt601:out_range=pc"
	if d.tones {
		scale += ":out_primaries=bt709:out_transfer=bt709"
	}
	filter := strings.Join([]string{
		"trim=end=" + seconds(shots[len(shots)-1].said+0.5), // or it decodes to the end of the video
		"select='" + strings.Join(pick, "+") + "'",
		"setpts=N/TB", // one a second, as -r has them: none dropped or doubled
		scale, "setsar=1", "format=yuvj420p",
	}, ",")
	args := append([]string{"-nostdin", "-hide_banner", "-threads", "4"}, d.input()...)
	if shots[0].at >= fromStart {
		args = append(args, "-seek_timestamp", "1", "-noaccurate_seek", "-ss", seconds(shots[0].at))
	}
	args = append(args, "-copyts", "-i", "file:"+d.src.path,
		"-map", "0:"+strconv.Itoa(d.video), "-an", "-sn", "-dn", "-vf", filter, "-r", "1", "-frames:v", strconv.Itoa(len(shots)),
		"-c:v", "mjpeg", "-q:v", "4", "-f", "image2", filepath.Join(d.src.dir, name+"-%d.jpg"))
	_, err := d.src.run(ctx, 1<<20, d.ffmpeg, args...)
	if err != nil && ctx.Err() != nil {
		return nil, err
	}
	files := make([][]byte, 0, len(shots))
	for i := range shots {
		b, e := os.ReadFile(filepath.Join(d.src.dir, fmt.Sprintf("%s-%d.jpg", name, i+1)))
		if e != nil {
			break
		}
		files = append(files, b)
	}
	switch {
	case len(files) == len(shots):
		return files, nil
	case len(shots) == 1:
		return [][]byte{nil}, err
	}
	// one of them is broken, and which isn't said: each by itself, then
	files = files[:0]
	for i, s := range shots {
		one, err := d.stills(ctx, []shot{s}, fmt.Sprintf("%s-%d", name, i))
		if err != nil && ctx.Err() != nil {
			return nil, err
		}
		files = append(files, one[0])
	}
	return files, nil
}

func (d *ffmpeg) sound(ctx context.Context, from, length float64) ([]byte, error) {
	args := append([]string{"-nostdin", "-hide_banner"}, d.input()...)
	args = append(args, "-seek_timestamp", "1")
	if from > 0 {
		args = append(args, "-ss", seconds(from))
	}
	to := filepath.Join(d.src.dir, "sound")
	args = append(args, "-i", "file:"+d.src.path, "-map", "0:a:0", "-vn", "-sn", "-dn", "-t", seconds(length),
		// sound that starts late in the range starts as late in what is given
		"-af", "aresample="+strconv.Itoa(soundRate)+":async=1:first_pts=0",
		"-ac", "1", "-ar", strconv.Itoa(soundRate), "-c:a", "pcm_s16le", "-f", "s16le", to)
	if _, err := d.src.run(ctx, 1<<20, d.ffmpeg, args...); err != nil {
		return nil, err
	}
	return os.ReadFile(to)
}

func seconds(t float64) string { return strconv.FormatFloat(max(0, t), 'f', 6, 64) }
