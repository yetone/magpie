package proc

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// peHeader is the start of a PE image with the given optional-header
// magic and subsystem.
func peHeader(magic, subsystem uint16) []byte {
	b := make([]byte, 0x200)
	b[0], b[1] = 'M', 'Z'
	binary.LittleEndian.PutUint32(b[0x3c:], 0x80)
	copy(b[0x80:], "PE\x00\x00")
	opt := 0x80 + 4 + 20
	binary.LittleEndian.PutUint16(b[opt:], magic)
	binary.LittleEndian.PutUint16(b[opt+68:], subsystem)
	return b
}

// Only a PE of the GUI subsystem is a window's program: a console one
// (a CLI, a shim) and anything that isn't a whole PE header are not.
func TestGuiPE(t *testing.T) {
	for name, c := range map[string]struct {
		b    []byte
		want bool
	}{
		"gui pe32+":     {peHeader(0x20b, 2), true},
		"gui pe32":      {peHeader(0x10b, 2), true},
		"console pe32+": {peHeader(0x20b, 3), false},
		"bad magic":     {peHeader(0x107, 2), false},
		"cut short":     {peHeader(0x20b, 2)[:0x90], false},
		"script":        {[]byte("#!/bin/sh\necho 1\n"), false},
		"empty":         {nil, false},
	} {
		if got := guiPE(c.b); got != c.want {
			t.Errorf("%s: guiPE = %v, want %v", name, got, c.want)
		}
	}
}

// A Windows .cmd/.bat shim that launches a GUI PE (e.g. dsh.cmd ->
// DeepSeek Harness.exe) without ELECTRON_RUN_AS_NODE=1 must be treated as
// a GUI app by guiExe and refused by ProbeContext; console shims and
// Electron CLI wrappers that set ELECTRON_RUN_AS_NODE=1 are allowed.
func TestGuiBatch(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "DeepSeek Harness.exe"), peHeader(0x20b, 2), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "node.exe"), peHeader(0x20b, 3), 0o755); err != nil {
		t.Fatal(err)
	}

	writeCmd := func(name, body string) string {
		p := filepath.Join(bin, name)
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}

	cases := map[string]struct {
		body string
		want bool
	}{
		"direct gui exe": {
			body: "@echo off\r\n\"%~dp0..\\DeepSeek Harness.exe\" %*\r\n",
			want: true,
		},
		"gui exe via var and start": {
			body: "@echo off\r\nset \"APP=%~dp0\\..\\DeepSeek Harness.exe\"\r\nstart \"\" \"%APP%\" %*\r\n",
			want: true,
		},
		"commented ELECTRON_RUN_AS_NODE still blocked": {
			body: "@echo off\r\nREM set ELECTRON_RUN_AS_NODE=1\r\n\"%~dp0..\\DeepSeek Harness.exe\" %*\r\n",
			want: true,
		},
		"electron run as node allowed": {
			body: "@echo off\r\nsetlocal\r\nset ELECTRON_RUN_AS_NODE=1\r\n\"%~dp0..\\DeepSeek Harness.exe\" \"%~dp0..\\resources\\app\\cli.js\" %*\r\n",
			want: false,
		},
		"quoted electron run as node allowed": {
			body: "@echo off\r\nset \"ELECTRON_RUN_AS_NODE=1\"\r\n\"%~dp0..\\DeepSeek Harness.exe\" %*\r\n",
			want: false,
		},
		"console exe allowed": {
			body: "@echo off\r\n\"%~dp0..\\node.exe\" \"%~dp0cli.js\" %*\r\n",
			want: false,
		},
		"commented gui exe allowed": {
			body: "@echo off\r\n:: \"%~dp0..\\DeepSeek Harness.exe\"\r\n\"%~dp0..\\node.exe\" %*\r\n",
			want: false,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			p := writeCmd("test.cmd", tc.body)
			if got := guiExe(p); got != tc.want {
				t.Fatalf("guiExe(%s) = %v, want %v", name, got, tc.want)
			}
		})
	}

	// ProbeContext rejects a GUI .cmd shim with errAppMain without running it.
	dsh := writeCmd("dsh.cmd", "@echo off\r\n\"%~dp0..\\DeepSeek Harness.exe\" %*\r\n")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := ProbeContext(ctx, dsh, "--version")
	if !errors.Is(cmd.Err, errAppMain) {
		t.Fatalf("ProbeContext(dsh.cmd).Err = %v, want errAppMain", cmd.Err)
	}
}
