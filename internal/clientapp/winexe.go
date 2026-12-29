package clientapp

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

// lnkTarget is the file a Windows shortcut (.lnk, MS-SHLLINK) points at:
// its LinkInfo's local path, in Unicode when the shortcut has it. "" for
// a shortcut without one (an installer's advertised shortcut) or bytes
// that aren't a shortcut.
func lnkTarget(b []byte) string {
	if len(b) < 0x4C || binary.LittleEndian.Uint32(b) != 0x4C {
		return ""
	}
	flags := binary.LittleEndian.Uint32(b[0x14:])
	at := 0x4C
	if flags&1 != 0 { // HasLinkTargetIDList
		if at+2 > len(b) {
			return ""
		}
		at += 2 + int(binary.LittleEndian.Uint16(b[at:]))
	}
	if flags&2 == 0 || at+0x1C > len(b) { // no LinkInfo
		return ""
	}
	info := b[at:]
	size := int(binary.LittleEndian.Uint32(info))
	head := int(binary.LittleEndian.Uint32(info[4:]))
	if size > len(info) || size < 0x1C || binary.LittleEndian.Uint32(info[8:])&1 == 0 { // VolumeIDAndLocalBasePath
		return ""
	}
	info = info[:size]
	if head >= 0x24 && size >= 0x24 { // a file may say a header longer than what it holds
		if p := utf16z(info, int(binary.LittleEndian.Uint32(info[0x1C:]))); p != "" {
			return p + utf16z(info, int(binary.LittleEndian.Uint32(info[0x20:])))
		}
	}
	return ansiz(info, int(binary.LittleEndian.Uint32(info[0x10:]))) + ansiz(info, int(binary.LittleEndian.Uint32(info[0x18:])))
}

func ansiz(b []byte, at int) string {
	if at <= 0 || at >= len(b) {
		return ""
	}
	s := b[at:]
	if i := bytes.IndexByte(s, 0); i >= 0 {
		s = s[:i]
	}
	return string(s)
}

func utf16z(b []byte, at int) string {
	if at <= 0 || at >= len(b) {
		return ""
	}
	var u []uint16
	for i := at; i+1 < len(b); i += 2 {
		c := binary.LittleEndian.Uint16(b[i:])
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return string(utf16.Decode(u))
}

// startMenu is the Start menu shortcuts under roots (the user's own
// Programs folder first, then everyone's) by the program each points at,
// lower-cased, to the shortcut's name: what the Start menu shows the app
// as. The first shortcut to a program is kept.
func startMenu(roots []string) map[string]string {
	out := map[string]string{}
	for _, root := range roots {
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.EqualFold(filepath.Ext(p), ".lnk") {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil || len(b) > 64<<10 {
				return nil
			}
			if t := strings.ToLower(lnkTarget(b)); t != "" && out[t] == "" {
				out[t] = strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
			}
			return nil
		})
	}
	return out
}

// exeApp is the app a Windows program names in its version information:
// its FileDescription, else its ProductName (en-US's first, else the
// first language's), and its first icon as an .ico.
func exeApp(exe string) (App, bool) {
	f, err := os.Open(exe)
	if err != nil {
		return App{}, false
	}
	defer f.Close()
	rs, err := winres.LoadFromEXE(f)
	if err != nil {
		return App{}, false
	}
	var a App
	var infos [][]byte
	rs.WalkType(winres.RT_VERSION, func(_ winres.Identifier, _ uint16, data []byte) bool {
		infos = append(infos, data)
		return true
	})
	a.Name = versionName(infos)
	rs.WalkType(winres.RT_GROUP_ICON, func(id winres.Identifier, _ uint16, _ []byte) bool {
		if icon, err := rs.GetIcon(id); err == nil {
			var b bytes.Buffer
			if icon.SaveICO(&b) == nil && b.Len() <= maxIcon {
				a.Icon = b.Bytes()
			}
		}
		return false
	})
	return a, a.Name != ""
}

// versionName is the app's name in a program's VS_VERSIONINFOs (one a
// language, or one with a table a language).
func versionName(infos [][]byte) string {
	tables := map[string]map[string]string{}
	for _, data := range infos {
		vi, err := version.FromBytes(data)
		if err != nil {
			continue
		}
		j, err := json.Marshal(vi)
		if err != nil {
			continue
		}
		var v struct {
			Info map[string]map[string]string `json:"info"`
		}
		if json.Unmarshal(j, &v) != nil {
			continue
		}
		for l, t := range v.Info {
			if tables[l] == nil {
				tables[l] = t
			}
		}
	}
	langs := make([]string, 0, len(tables))
	for l := range tables {
		langs = append(langs, l)
	}
	slices.SortFunc(langs, func(a, b string) int {
		switch {
		case a == b:
			return 0
		case a == "0409":
			return -1
		case b == "0409":
			return 1
		}
		return strings.Compare(a, b)
	})
	for _, key := range []string{"FileDescription", "ProductName"} {
		for _, l := range langs {
			if n := strings.TrimSpace(tables[l][key]); n != "" {
				return n
			}
		}
	}
	return ""
}
