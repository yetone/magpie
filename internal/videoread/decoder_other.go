//go:build !darwin

package videoread

import "errors"

var systemDecoders = []maker{newFFmpeg}

var errNoFFmpeg = errors.New("reading a video on this computer needs ffmpeg, and it isn't installed: install ffmpeg (with ffprobe), have it on the PATH, and try again")
