package clientapp

import (
	"bytes"
	"encoding/binary"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"unicode/utf16"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

// lnk is a shortcut to target as MS-SHLLINK lays one out: a header, an
// ID list (skipped by the reader), and a LinkInfo with the local path in
// ANSI and, when unicode, in UTF-16 too. The ANSI path is what Explorer
// writes when the path has no character outside the code page.
func lnk(ansi, unicode string, idList bool) []byte {
	var b bytes.Buffer
	le := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	flags := uint32(2)
	if idList {
		flags |= 1
	}
	le(uint32(0x4C))
	b.Write(make([]byte, 16)) // CLSID
	le(flags)
	b.Write(make([]byte, 0x4C-0x18))
	if idList {
		le(uint16(6))
		b.Write([]byte{4, 0, 'x', 'y', 0, 0})
	}
	head := uint32(0x1C)
	if unicode != "" {
		head = 0x24
	}
	vol := []byte{0x10, 0, 0, 0, 3, 0, 0, 0, 0, 0, 0, 0, 0x10, 0, 0, 0}
	basePath := append([]byte(ansi), 0)
	suffix := []byte{0}
	var uni []byte
	if unicode != "" {
		for _, c := range utf16.Encode([]rune(unicode)) {
			uni = binary.LittleEndian.AppendUint16(uni, c)
		}
		uni = append(uni, 0, 0, 0, 0) // the path's end, then an empty suffix
	}
	volAt := head
	baseAt := volAt + uint32(len(vol))
	suffixAt := baseAt + uint32(len(basePath))
	uniAt := suffixAt + uint32(len(suffix))
	size := uniAt + uint32(len(uni))
	le(size)
	le(head)
	le(uint32(1)) // VolumeIDAndLocalBasePath
	le(volAt)
	le(baseAt)
	le(uint32(0)) // no network path
	le(suffixAt)
	if unicode != "" {
		le(uniAt)
		le(uniAt + uint32(len(uni)) - 2)
	}
	b.Write(vol)
	b.Write(basePath)
	b.Write(suffix)
	b.Write(uni)
	b.Write([]byte{0, 0, 0, 0}) // no extra data
	return b.Bytes()
}

func TestLnkTarget(t *testing.T) {
	for _, c := range []struct {
		b    []byte
		want string
	}{
		{lnk(`C:\Program Files\Cherry Studio\Cherry Studio.exe`, "", true), `C:\Program Files\Cherry Studio\Cherry Studio.exe`},
		{lnk(`C:\Program Files\Cherry Studio\Cherry Studio.exe`, "", false), `C:\Program Files\Cherry Studio\Cherry Studio.exe`},
		{lnk(`C:\Users\a\AppData\Local\Programs\????\app.exe`, `C:\Users\a\AppData\Local\Programs\聊天盒子\app.exe`, true), `C:\Users\a\AppData\Local\Programs\聊天盒子\app.exe`},
		{[]byte("not a shortcut at all, but long enough to have a header's worth of bytes in it.............."), ""},
		{nil, ""},
	} {
		if got := lnkTarget(c.b); got != c.want {
			t.Errorf("lnkTarget = %q, want %q", got, c.want)
		}
	}
	// a shortcut with no LinkInfo (an installer's advertised one)
	b := lnk(`C:\x.exe`, "", false)
	binary.LittleEndian.PutUint32(b[0x14:], 0)
	if got := lnkTarget(b); got != "" {
		t.Errorf("a shortcut with no LinkInfo: %q", got)
	}
	// cut short anywhere, it names nothing it can't read and never panics
	full := lnk(`C:\Program Files\A\a.exe`, `C:\Program Files\A\a.exe`, true)
	for i := range full {
		lnkTarget(full[:i])
	}
	// nor does one whose LinkInfo says it is shorter than its own header:
	// every call of an app named by its shortcut would have ended there
	at := bytes.Index(full, []byte{0x24, 0, 0, 0}) - 4
	for size := range uint32(0x30) {
		b := bytes.Clone(full)
		binary.LittleEndian.PutUint32(b[at:], size)
		lnkTarget(b)
	}
}

func TestStartMenu(t *testing.T) {
	user, all := t.TempDir(), t.TempDir()
	exe := `C:\Program Files\Cherry Studio\Cherry Studio.exe`
	write(t, filepath.Join(user, "Cherry Studio", "Cherry Studio.lnk"), string(lnk(exe, "", true)))
	write(t, filepath.Join(all, "Cherry.lnk"), string(lnk(exe, "", true)))
	write(t, filepath.Join(all, "Tools", "Chatbox.LNK"), string(lnk(`C:\Apps\chatbox.exe`, "", false)))
	write(t, filepath.Join(all, "readme.txt"), "x")
	m := startMenu([]string{user, all, filepath.Join(all, "gone")})
	if m[`c:\program files\cherry studio\cherry studio.exe`] != "Cherry Studio" || m[`c:\apps\chatbox.exe`] != "Chatbox" || len(m) != 2 {
		t.Errorf("startMenu = %q", m)
	}
}

// pe is a Windows program with the version information and icon given,
// written by winres into one of Go's own test programs.
func pe(t *testing.T, vi *version.Info, icon bool) string {
	t.Helper()
	src, err := os.ReadFile(filepath.Join(runtime.GOROOT(), "src", "debug", "pe", "testdata", "gcc-amd64-mingw-exec"))
	if err != nil {
		t.Fatalf("Go's PE test program: %v", err)
	}
	rs := &winres.ResourceSet{}
	if vi != nil {
		rs.SetVersionInfo(*vi)
	}
	if icon {
		img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
		ic, err := winres.NewIconFromImages([]image.Image{img})
		if err != nil {
			t.Fatal(err)
		}
		if err := rs.SetIcon(winres.Name("APP"), ic); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if err := rs.WriteToEXE(&out, bytes.NewReader(src)); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "app.exe")
	if err := os.WriteFile(p, out.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestExeApp(t *testing.T) {
	vi := &version.Info{}
	vi.Set(0x0404, version.FileDescription, "櫻桃工作室") // zh-TW, before en-US by number
	vi.Set(0x0409, version.FileDescription, "Cherry Studio")
	vi.Set(0x0409, version.ProductName, "Cherry Studio Suite")
	a, ok := exeApp(pe(t, vi, true))
	if !ok || a.Name != "Cherry Studio" {
		t.Errorf("exeApp = %q, %v; want en-US's FileDescription", a.Name, ok)
	}
	if _, err := winres.LoadICO(bytes.NewReader(a.Icon)); err != nil {
		t.Errorf("icon: %v; want an .ico", err)
	}

	vi = &version.Info{}
	vi.Set(0x0804, version.ProductName, "聊天盒子")
	if a, ok := exeApp(pe(t, vi, false)); !ok || a.Name != "聊天盒子" || a.Icon != nil {
		t.Errorf("ProductName only: %q, %v, icon %d bytes", a.Name, ok, len(a.Icon))
	}

	if a, ok := exeApp(pe(t, nil, true)); ok {
		t.Errorf("a program with no version information named %q", a.Name)
	}
	if _, ok := exeApp(filepath.Join(t.TempDir(), "gone.exe")); ok {
		t.Error("a program that isn't there named an app")
	}
}
