package autostart

import (
	"debug/macho"
	"debug/pe"
	"encoding/binary"
	"io"
	"os"
	"strings"
)

// showsTray reads whether the program at path is a magpie with a GUI, which
// opens the tray when started with Arg, from the file's own headers: never
// run, only read. The Windows app is linked as a GUI program (make
// release-windows, -H windowsgui) and magpie-cli.exe as a console one; the
// Mac app links WebKit, and magpie-cli-darwin, built without cgo, links no
// framework at all. known is false when the file can't be read or is
// neither (a launcher script, a link that leads nowhere): a failed read
// says nothing either way.
func showsTray(path string) (gui, known bool) {
	f, err := os.Open(path)
	if err != nil {
		return false, false
	}
	defer f.Close()
	var magic [4]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil {
		return false, false
	}
	switch {
	case magic[0] == 'M' && magic[1] == 'Z':
		p, err := pe.NewFile(f)
		if err != nil {
			return false, false
		}
		defer p.Close()
		var sub uint16
		switch h := p.OptionalHeader.(type) {
		case *pe.OptionalHeader64:
			sub = h.Subsystem
		case *pe.OptionalHeader32:
			sub = h.Subsystem
		default:
			return false, false
		}
		return sub == pe.IMAGE_SUBSYSTEM_WINDOWS_GUI, true
	case binary.BigEndian.Uint32(magic[:]) == macho.MagicFat:
		ff, err := macho.NewFatFile(f)
		if err != nil {
			return false, false
		}
		defer ff.Close()
		for _, a := range ff.Arches {
			if gui, known := linksWebKit(a.File); known {
				return gui, true
			}
		}
		return false, false
	default:
		switch binary.LittleEndian.Uint32(magic[:]) {
		case macho.Magic32, macho.Magic64:
			m, err := macho.NewFile(f)
			if err != nil {
				return false, false
			}
			defer m.Close()
			return linksWebKit(m)
		}
	}
	return false, false
}

// linksWebKit: a Mac program that loads WebKit, as the app's window does.
func linksWebKit(m *macho.File) (gui, known bool) {
	libs, err := m.ImportedLibraries()
	if err != nil {
		return false, false
	}
	for _, l := range libs {
		if strings.Contains(l, "/WebKit.framework/") {
			return true, true
		}
	}
	return false, true
}
