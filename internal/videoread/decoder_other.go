//go:build !darwin

package videoread

var systemDecoder = newFFmpeg
