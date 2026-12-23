package videoread

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

// systemDecoders are macOS's own, and the user's ffmpeg, when they have it,
// for what that can't read: WebM, MKV, and AV1 on most Macs.
var systemDecoders = []maker{newAVFoundation, newFFmpeg}

var errNoFFmpeg = errors.New("macOS can't decode this kind of video (WebM, MKV, and on most Macs AV1). read_video could read it with ffmpeg and ffprobe, and this Mac doesn't have both: install ffmpeg, or convert the video to an H.264 or HEVC MP4")

func newAVFoundation(s *source) (decoder, error) { return &avFoundation{src: s}, nil }

// avFoundation decodes with macOS's own AVFoundation, through osascript.
// The script is the same for every video: what differs goes to it as
// arguments, never in its text.
type avFoundation struct {
	src  *source
	mute bool // the file has a sound track that macOS doesn't list
}

// avScript answers in JSON. Its classes are looked up by name, since
// osascript's bridge doesn't bind AVFoundation's; an NSError is never read,
// since reading one that isn't there ends the process, and bytes are written
// as an NSData, since the bridge hands on a pointer to something else. The asset may open no
// file but its own (65535 is AVAssetReferenceRestrictionForbidAll), and the
// key that says what it holds is the one that works on a file with no name.
// A picture that can't be decoded comes back as a reference to nothing, which
// is as true as any other: its width is what tells.
//
// A frame is drawn into sRGB before it is a JPEG. AVFoundation brings an HDR
// frame to SDR but leaves it in BT.2020 with a profile that says so, and a
// model that reads the numbers and not the profile sees it washed out.
const avScript = `
ObjC.import('Foundation'); ObjC.import('AVFoundation'); ObjC.import('CoreMedia'); ObjC.import('AppKit');
const cls = (n) => $.NSClassFromString(n);
const secs = (t) => $.CMTimeGetSeconds(t);
const time = (s) => $.CMTimeMakeWithSeconds(s, 600000);
const shown = (track) => {
  const n = track.naturalSize, m = track.preferredTransform;
  return [Math.round(Math.abs(m.a * n.width + m.c * n.height)), Math.round(Math.abs(m.b * n.width + m.d * n.height))];
};
function run(argv) {
  const [what, path, mime, ...rest] = argv;
  const asset = cls('AVURLAsset').URLAssetWithURLOptions($.NSURL.fileURLWithPath(path),
    $({AVURLAssetOutOfBandMIMETypeKey: mime, AVURLAssetReferenceRestrictionsKey: 65535, AVURLAssetPreferPreciseDurationAndTimingKey: true}));
  const video = asset.tracksWithMediaType('vide'), audio = asset.tracksWithMediaType('soun');
  if (what === 'probe') {
    const out = {video: Number(video.count), audio: Number(audio.count)};
    if (out.video) {
      out.duration = secs(asset.duration);
      [out.width, out.height] = shown(video.objectAtIndex(0));
    }
    return JSON.stringify(out);
  }
  if (what === 'frames') {
    const [dir, edge, ...times] = rest;
    const range = video.objectAtIndex(0).timeRange;
    const start = secs(range.start), end = start + secs(range.duration);
    const from = cls('AVAssetImageGenerator').assetImageGeneratorWithAsset(asset);
    from.appliesPreferredTrackTransform = true;
    from.maximumSize = $.CGSizeMake(+edge, +edge);
    from.requestedTimeToleranceBefore = $.CMTimeMake(0, 1);
    from.requestedTimeToleranceAfter = $.CMTimeMake(0, 1);
    return JSON.stringify(times.map((t, i) => {
      const got = Ref();
      const img = from.copyCGImageAtTimeActualTimeError(time(Math.max(start, Math.min(+t, end - 0.001))), got, null);
      if (!Number($.CGImageGetWidth(img))) return {};
      const drawn = $.NSBitmapImageRep.alloc.initWithCGImage(img)
        .bitmapImageRepByConvertingToColorSpaceRenderingIntent($.NSColorSpace.sRGBColorSpace, 0);
      const jpeg = drawn.representationUsingTypeProperties(3, $({NSImageCompressionFactor: 0.7}));
      const file = 'f' + i + '.jpg';
      if (!jpeg.writeToFileAtomically(dir + '/' + file, false)) return {};
      return {at: secs(got[0]), file: file};
    }));
  }
  const [file, from, length] = rest;
  const reader = cls('AVAssetReader').assetReaderWithAssetError(asset, null);
  reader.timeRange = $.CMTimeRangeMake(time(+from), time(+length));
  const track = cls('AVAssetReaderTrackOutput').assetReaderTrackOutputWithTrackOutputSettings(audio.objectAtIndex(0), $({
    AVFormatIDKey: 0x6c70636d, AVSampleRateKey: 16000, AVNumberOfChannelsKey: 1, AVLinearPCMBitDepthKey: 16,
    AVLinearPCMIsFloatKey: false, AVLinearPCMIsBigEndianKey: false, AVLinearPCMIsNonInterleaved: false}));
  track.alwaysCopiesSampleData = false;
  reader.addOutput(track);
  if (!reader.startReading) return JSON.stringify({failed: true});
  $.NSFileManager.defaultManager.createFileAtPathContentsAttributes(file, $(), $());
  const out = $.NSFileHandle.fileHandleForWritingAtPath(file);
  let first = null;
  for (;;) {
    const some = track.copyNextSampleBuffer;
    if (Number(reader.status) !== 1) break;
    const block = $.CMSampleBufferGetDataBuffer(some), n = Number($.CMBlockBufferGetDataLength(block));
    if (!n) continue;
    if (first === null) first = secs($.CMSampleBufferGetPresentationTimeStamp(some));
    const bytes = $.NSMutableData.dataWithLength(n);
    if (Number($.CMBlockBufferCopyDataBytes(block, 0, n, bytes.mutableBytes)) !== 0) return JSON.stringify({failed: true});
    out.writeData(bytes);
  }
  out.closeFile;
  return JSON.stringify({failed: Number(reader.status) !== 2, first: first});
}
`

func (d *avFoundation) script(ctx context.Context, into any, what string, args ...string) error {
	args = append([]string{"-l", "JavaScript", "-e", avScript, what, d.src.path, d.src.kind.mime()}, args...)
	out, err := d.src.run(ctx, 1<<20, "/usr/bin/osascript", args...)
	if err != nil {
		return err
	}
	return json.Unmarshal(out, into)
}

func (d *avFoundation) probe(ctx context.Context) (info, error) {
	var said struct {
		Video, Audio  int
		Duration      float64
		Width, Height int
	}
	if err := d.script(ctx, &said, "probe"); err != nil {
		return info{}, err
	}
	// macOS lists no track whose codec it doesn't know (MP3 or DTS in an
	// MP4), nor any of a file it can't open: the file says what it has
	video, sound := d.src.tracks()
	if said.Video == 0 {
		if k := d.src.kind; video || k == matroska || k == avi {
			return info{}, errKind
		}
		return info{}, errNoVideo
	}
	d.mute = said.Audio == 0 && sound
	return info{duration: said.Duration, width: said.Width, height: said.Height, sound: said.Audio > 0 || sound}, nil
}

var errMacSound = errors.New("macOS can't decode its sound track")

func (d *avFoundation) frames(ctx context.Context, times []float64) ([]Frame, error) {
	args := []string{d.src.dir, strconv.Itoa(MaxEdge)}
	for _, t := range times {
		args = append(args, seconds(t))
	}
	var said []struct {
		At   float64
		File string
	}
	if err := d.script(ctx, &said, "frames", args...); err != nil {
		return nil, err
	}
	if len(said) != len(times) {
		return nil, fmt.Errorf("%d frames were asked for and %d answered", len(times), len(said))
	}
	got, some := make([]Frame, len(said)), false
	for i, f := range said {
		if f.File == "" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(d.src.dir, filepath.Base(f.File)))
		if err != nil {
			return nil, err
		}
		got[i], some = Frame{At: f.At, JPEG: b}, true
	}
	if !some {
		return nil, errKind
	}
	return got, nil
}

func (d *avFoundation) sound(ctx context.Context, from, length float64) ([]byte, error) {
	if d.mute {
		return nil, errMacSound
	}
	to := filepath.Join(d.src.dir, "sound")
	var said struct {
		Failed bool
		First  *float64
	}
	if err := d.script(ctx, &said, "sound", to, seconds(from), seconds(length)); err != nil {
		return nil, err
	}
	if said.Failed {
		return nil, errMacSound
	}
	pcm, err := os.ReadFile(to)
	if err != nil || said.First == nil {
		return nil, err
	}
	return inRange(pcm, *said.First-from, length), nil
}

// inRange is pcm, which starts late seconds into a range of length seconds,
// as the range's own sound: as late in it, and no longer than it. macOS
// fills in the silence before a sound track that starts late (seen on macOS
// 26 and 27), and says when what it gives starts, so that is what is gone by.
func inRange(pcm []byte, late, length float64) []byte {
	if n := int(late*soundRate) * 2; n < 0 {
		pcm = pcm[min(-n, len(pcm)):]
	} else {
		pcm = append(make([]byte, n), pcm...)
	}
	return pcm[:min(len(pcm), int(length*soundRate)*2)]
}
