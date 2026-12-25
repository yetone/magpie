//go:build darwin && !cgo

package imgmask

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// platform is macOS's own reader, Vision's text recognition, for a build
// with no cgo (magpie's command-line build): asked through the system's
// JavaScript for Automation, which reaches Vision by its Objective-C
// bridge. Each image is a run of osascript, the image in a file of its
// own that is gone when it ends.
func platform() Engine { return jxa{} }

type jxa struct{}

func (jxa) Name() string { return "Vision" }

// jxaScript reads the image at argv[0] (argv[1] by argv[2] pixels) and
// prints its lines as JSON, each a list of words {t, s (a space before
// it), x, y, w, h (pixels from the top left)}: as vision_darwin.m does.
const jxaScript = `
ObjC.import('Foundation');
ObjC.import('Vision');
function unspaced(c) {
  const u = c.codePointAt(0);
  return (u >= 0x3040 && u <= 0x30FF) || (u >= 0x3400 && u <= 0x4DBF) || (u >= 0x4E00 && u <= 0x9FFF) ||
    (u >= 0xAC00 && u <= 0xD7AF) || (u >= 0x1100 && u <= 0x11FF) || (u >= 0x3130 && u <= 0x318F) ||
    (u >= 0xF900 && u <= 0xFAFF) || (u >= 0x31F0 && u <= 0x31FF) || (u >= 0xFF66 && u <= 0xFF9F) ||
    (u >= 0x20000 && u <= 0x3FFFF);
}
function run(argv) {
  const W = Number(argv[1]), H = Number(argv[2]);
  const req = $.VNRecognizeTextRequest.alloc.init;
  req.recognitionLevel = 0; // accurate
  req.usesLanguageCorrection = false;
  const have = ObjC.deepUnwrap(req.supportedRecognitionLanguagesAndReturnError(null)) || [];
  const langs = ['en-US', 'zh-Hans'].filter(l => have.indexOf(l) >= 0);
  if (langs.length) req.recognitionLanguages = $(langs);
  const h = $.VNImageRequestHandler.alloc.initWithURLOptions($.NSURL.fileURLWithPath(argv[0]), $({}));
  const err = Ref();
  if (!h.performRequestsError($([req]), err)) {
    throw new Error('Vision failed');
  }
  const res = req.results;
  const lines = [];
  for (let i = 0; i < res.count; i++) {
    const obs = res.objectAtIndex(i);
    const cand = obs.topCandidates(1);
    if (cand.count === 0) continue;
    const t = cand.objectAtIndex(0);
    const s = t.string.js;
    const words = [];
    let start = -1, space = false, pending = false;
    const flush = (end) => {
      if (start < 0) return;
      const bo = t.boundingBoxForRangeError($.NSMakeRange(start, end - start), null);
      const r = (bo && !bo.isNil()) ? bo.boundingBox : obs.boundingBox;
      words.push({t: s.slice(start, end), s: space, x: r.origin.x * W, y: (1 - r.origin.y - r.size.height) * H, w: r.size.width * W, h: r.size.height * H});
      start = -1; space = false;
    };
    for (let j = 0; j < s.length; ) {
      const c = String.fromCodePoint(s.codePointAt(j));
      const n = c.length;
      if (/\s/.test(c)) { flush(j); pending = words.length > 0; }
      else if (unspaced(c)) { flush(j); start = j; space = pending; pending = false; flush(j + n); }
      else if (start < 0) { start = j; space = pending; pending = false; }
      j += n;
    }
    flush(s.length);
    if (words.length) lines.push(words);
  }
  return JSON.stringify(lines);
}
`

func (jxa) Read(img *image.RGBA) ([]Line, error) {
	f, err := os.CreateTemp("", "magpie-ocr-*.png")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(f, img); err != nil {
		f.Close()
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := proc.CommandContext(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e", jxaScript, f.Name(), strconv.Itoa(img.Rect.Dx()), strconv.Itoa(img.Rect.Dy()))
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := proc.OutputOf(cmd)
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, errors.New("osascript: " + msg)
	}
	var got [][]struct {
		T          string
		S          bool
		X, Y, W, H float64
	}
	if err := json.Unmarshal(out, &got); err != nil {
		return nil, fmt.Errorf("osascript: %w", err)
	}
	var lines []Line
	for _, l := range got {
		var line Line
		for _, w := range l {
			if w.T == "" {
				continue
			}
			line = append(line, Word{Text: w.T, Space: w.S, Box: image.Rect(int(math.Floor(w.X)), int(math.Floor(w.Y)), int(math.Ceil(w.X+w.W)), int(math.Ceil(w.Y+w.H)))})
		}
		if len(line) > 0 {
			lines = append(lines, line)
		}
	}
	return lines, nil
}
