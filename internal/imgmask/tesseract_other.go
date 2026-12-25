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

func (t tesseract) Read(img *image.RGBA) ([]Line, error) {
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
	return tsvLines(out)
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
