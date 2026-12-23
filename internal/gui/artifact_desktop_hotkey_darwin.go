//go:build darwin && cgo && !nogui

package gui

/*
#include <stdint.h>
*/
import "C"

import (
	"sync"
	"unsafe"

	"github.com/yetone/magpie/internal/gateway"
)

type macHotKeyEntry struct {
	artID    string
	accel    string
	handleID string
	ref      unsafe.Pointer
	emit     gateway.DesktopEventSink
}

var (
	macHotKeysMu   sync.Mutex
	macHotKeysNext uint32 = 1
	macHotKeys            = map[uint32]*macHotKeyEntry{}
)

func allocMacHotKeyID() uint32 {
	macHotKeysMu.Lock()
	defer macHotKeysMu.Unlock()
	id := macHotKeysNext
	macHotKeysNext++
	return id
}

func storeMacHotKey(id uint32, e *macHotKeyEntry) {
	macHotKeysMu.Lock()
	macHotKeys[id] = e
	macHotKeysMu.Unlock()
}

func takeMacHotKeyRefs(artID, accel string) []unsafe.Pointer {
	var refs []unsafe.Pointer
	macHotKeysMu.Lock()
	for id, e := range macHotKeys {
		if e.artID == artID && e.accel == accel {
			refs = append(refs, e.ref)
			delete(macHotKeys, id)
		}
	}
	macHotKeysMu.Unlock()
	return refs
}

func takeAllMacHotKeyRefs(artID string) []unsafe.Pointer {
	var refs []unsafe.Pointer
	macHotKeysMu.Lock()
	for id, e := range macHotKeys {
		if e.artID == artID {
			refs = append(refs, e.ref)
			delete(macHotKeys, id)
		}
	}
	macHotKeysMu.Unlock()
	return refs
}

//export magpieDesktopHotKeyFired
func magpieDesktopHotKeyFired(hkID C.uint32_t) {
	macHotKeysMu.Lock()
	e := macHotKeys[uint32(hkID)]
	var handleID string
	var emit gateway.DesktopEventSink
	if e != nil {
		handleID, emit = e.handleID, e.emit
	}
	macHotKeysMu.Unlock()
	if emit != nil && handleID != "" {
		go emit(handleID, "pressed", map[string]any{})
	}
}
