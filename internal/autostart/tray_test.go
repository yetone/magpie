package autostart

import (
	"bytes"
	"debug/macho"
	"debug/pe"
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// fakePE writes a Windows program's headers as the linker does: a GUI
// program (the app, -H windowsgui) or a console one (magpie-cli.exe).
func fakePE(t *testing.T, path string, subsystem uint16) {
	t.Helper()
	var b bytes.Buffer
	dos := make([]byte, 64)
	copy(dos, "MZ")
	binary.LittleEndian.PutUint32(dos[0x3c:], 64)
	b.Write(dos)
	b.WriteString("PE\x00\x00")
	opt := pe.OptionalHeader64{Magic: 0x20b, Subsystem: subsystem, NumberOfRvaAndSizes: 16}
	binary.Write(&b, binary.LittleEndian, pe.FileHeader{
		Machine:              pe.IMAGE_FILE_MACHINE_AMD64,
		SizeOfOptionalHeader: uint16(binary.Size(opt)),
		Characteristics:      pe.IMAGE_FILE_EXECUTABLE_IMAGE,
	})
	binary.Write(&b, binary.LittleEndian, opt)
	writeFile(t, path, b.Bytes())
}

// machO is a Mac program's headers loading libs.
func machO(libs ...string) []byte {
	var cmds bytes.Buffer
	for _, l := range libs {
		name := append([]byte(l), 0)
		for (24+len(name))%8 != 0 {
			name = append(name, 0)
		}
		binary.Write(&cmds, binary.LittleEndian, macho.DylibCmd{Cmd: macho.LoadCmdDylib, Len: uint32(24 + len(name)), Name: 24})
		cmds.Write(name)
	}
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, macho.FileHeader{
		Magic: macho.Magic64, Cpu: macho.CpuArm64, Type: macho.TypeExec,
		Ncmd: uint32(len(libs)), Cmdsz: uint32(cmds.Len()),
	})
	b.Write(make([]byte, 4)) // the 64-bit header's reserved word
	b.Write(cmds.Bytes())
	return b.Bytes()
}

// fat is a universal Mac program holding one.
func fat(one []byte) []byte {
	var b bytes.Buffer
	binary.Write(&b, binary.BigEndian, []uint32{macho.MagicFat, 1, uint32(macho.CpuArm64), 0, 4096, uint32(len(one)), 12})
	b.Write(make([]byte, 4096-b.Len()))
	b.Write(one)
	return b.Bytes()
}

const (
	webKit = "/System/Library/Frameworks/WebKit.framework/Versions/A/WebKit"
	libSys = "/usr/lib/libSystem.B.dylib"
)

func writeFile(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o755); err != nil {
		t.Fatal(err)
	}
}

// Which build a program is, the app or the terminal build, is read from
// its headers; a file that is neither, or isn't there, is unknown.
func TestShowsTray(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	fakePE(t, at("magpie.exe"), pe.IMAGE_SUBSYSTEM_WINDOWS_GUI)
	fakePE(t, at("magpie-cli.exe"), pe.IMAGE_SUBSYSTEM_WINDOWS_CUI)
	writeFile(t, at("app"), machO(libSys, "/System/Library/Frameworks/Cocoa.framework/Versions/A/Cocoa", webKit))
	writeFile(t, at("cli"), machO(libSys))
	writeFile(t, at("universal"), fat(machO(libSys, webKit)))
	writeFile(t, at("wrapper"), []byte("#!/bin/sh\nexec /nix/store/x/magpie \"$@\"\n"))
	writeFile(t, at("short"), []byte("MZ"))
	for _, c := range []struct {
		name         string
		gui, isKnown bool
	}{
		{"magpie.exe", true, true},
		{"magpie-cli.exe", false, true},
		{"app", true, true},
		{"cli", false, true},
		{"universal", true, true},
		{"wrapper", false, false},
		{"short", false, false},
		{"missing", false, false},
	} {
		gui, known := showsTray(at(c.name))
		if gui != c.gui || known != c.isKnown {
			t.Errorf("showsTray(%s) = %v, %v; want %v, %v", c.name, gui, known, c.gui, c.isKnown)
		}
	}
}

// A real program's bytes, not only headers made here: the test itself is
// a console program on Windows and a Mac program loading no WebKit, as the
// terminal build is.
func TestShowsTrayReadsARealProgram(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	gui, known := showsTray(exe)
	switch runtime.GOOS {
	case "windows", "darwin":
		if gui || !known {
			t.Fatalf("showsTray(the test) = %v, %v; want false, true", gui, known)
		}
	default:
		if gui || known {
			t.Fatalf("showsTray(an ELF program) = %v, %v; want unknown", gui, known)
		}
	}
	if runtime.GOOS == "windows" {
		// Explorer is a GUI program, as the app is
		if gui, known := showsTray(filepath.Join(os.Getenv("SystemRoot"), "explorer.exe")); !gui || !known {
			t.Fatalf("showsTray(explorer.exe) = %v, %v; want true, true", gui, known)
		}
	}
}
