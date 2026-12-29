//go:build !darwin && !windows

package imgmask

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os/exec"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/proc"
)

// platform is Tesseract, where it is installed: Linux has no reader of
// its own. With none on PATH images are unread.
func platform() Engine {
	path, err := exec.LookPath("tesseract")
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := proc.OutputOf(proc.CommandContext(ctx, path, "--list-langs"))
	if err != nil {
		return nil
	}
	var langs []string
	for _, l := range strings.Fields(string(out)) {
		if l == "eng" || l == "chi_sim" {
			langs = append(langs, l)
		}
	}
	if len(langs) == 0 {
		return nil
	}
	return tesseract{path, strings.Join(langs, "+")}
}

type tesseract struct{ path, langs string }

func (t tesseract) Name() string { return "Tesseract (" + t.langs + ")" }

// turnsCopies: see everyWay.
func (tesseract) turnsCopies() {}

// Read reads img as it is, and turned where that isn't sure. Tesseract read
// words 90% surely the way they run, and under 50% upside down; a key alone,
// in no language, 40% and 5%. It turns text that lies on its side itself, to
// where it would run down the image, so what runs up it is read upside down;
// and it reads the other less well than one turned for it (an address lost
// its first letters), so that is read again too.
func (t tesseract) Read(img *image.RGBA) ([]Line, error) {
	const enough, clear = 0.7, 0.2
	return everyWay(img, func(first reading) []Turn {
		switch {
		case !aside(first.lines):
			return []Turn{2}
		case 2*first.sure >= enough:
			return []Turn{1}
		}
		return []Turn{3, 1}
	}, enough, clear, func(m *image.RGBA) (reading, error) {
		tsv, err := t.tsv(m)
		if err != nil {
			return reading{}, err
		}
		lines, err := tsvLines(tsv)
		if err != nil {
			return reading{}, err
		}
		for _, l := range lines {
			if l.onItsSide() {
				for i := range l {
					l[i].Turn = 1
				}
			}
		}
		sure := tsvSure(tsv)
		if aside(lines) {
			sure /= 2
		}
		return reading{lines, sure}, nil
	})
}

// tsv is what Tesseract reads in img, each word where it stands there.
func (t tesseract) tsv(img *image.RGBA) ([]byte, error) {
	var in bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&in, img); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := proc.CommandContext(ctx, t.path, "stdin", "stdout", "-l", t.langs, "tsv")
	cmd.Stdin = &in
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := proc.OutputOf(cmd)
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, errors.New("tesseract: " + msg)
	}
	return out, nil
}

// tsvSure is how sure Tesseract was of the words in its TSV, 0 to 1: each
// counts for as much as it is long.
func tsvSure(tsv []byte) float64 {
	n, sum := 0, 0.0
	for row := range bytes.Lines(tsv) {
		f := bytes.SplitN(bytes.TrimSpace(row), []byte("\t"), 12)
		if len(f) < 12 || string(f[0]) != "5" {
			continue
		}
		if v, err := strconv.ParseFloat(string(f[10]), 64); err == nil {
			k := utf8.RuneCount(f[11])
			n, sum = n+k, sum+float64(k)*min(max(v, 0), 100)/100
		}
	}
	return sum / float64(max(n, 1))
}

// tsvLines are the lines in Tesseract's TSV: a row a word (level 5), its
// line told by its page, block, paragraph and line numbers.
func tsvLines(tsv []byte) ([]Line, error) {
	var lines []Line
	last := ""
	for i, row := range strings.Split(string(tsv), "\n") {
		f := strings.Split(strings.TrimRight(row, "\r"), "\t")
		if i == 0 || len(f) < 12 || f[0] != "5" {
			continue
		}
		n := make([]int, 10)
		for j := range n {
			v, err := strconv.Atoi(f[j])
			if err != nil {
				return nil, fmt.Errorf("tesseract: row %d: %w", i, err)
			}
			n[j] = v
		}
		text := strings.TrimSpace(strings.Join(f[11:], "\t"))
		if text == "" {
			continue
		}
		key := strings.Join(f[1:5], ".")
		if key != last || len(lines) == 0 {
			lines = append(lines, nil)
			last = key
		}
		l := &lines[len(lines)-1]
		*l = append(*l, Word{Text: text, Box: image.Rect(n[6], n[7], n[6]+n[8], n[7]+n[9]), Space: len(*l) > 0 && spaced((*l)[len(*l)-1].Text, text)})
	}
	return lines, nil
}
