//go:build cgo

package netproxy

/*
#cgo LDFLAGS: -framework SystemConfiguration -framework CoreFoundation

#include <stdlib.h>
#include <string.h>
#include <SystemConfiguration/SystemConfiguration.h>

// magpie_proxies is the system's proxies as an XML property list, to be
// freed; NULL when they couldn't be read. A Mac with none set, or no
// network, has a dictionary without them. The store is opened for each
// read: one kept would be dead once configd was started again.
static char *magpie_proxies(size_t *n) {
	SCDynamicStoreRef store = SCDynamicStoreCreate(NULL, CFSTR("magpie"), NULL, NULL);
	if (store == NULL) return NULL;
	CFDictionaryRef d = SCDynamicStoreCopyProxies(store);
	if (d == NULL && SCError() == kSCStatusNoKey) d = CFDictionaryCreate(NULL, NULL, NULL, 0, NULL, NULL);
	CFRelease(store);
	if (d == NULL) return NULL;
	CFDataRef xml = CFPropertyListCreateData(NULL, d, kCFPropertyListXMLFormat_v1_0, 0, NULL);
	CFRelease(d);
	if (xml == NULL) return NULL;
	*n = (size_t)CFDataGetLength(xml);
	char *out = malloc(*n + 1);
	if (out != NULL) memcpy(out, CFDataGetBytePtr(xml), *n);
	CFRelease(xml);
	return out;
}
*/
import "C"

import "unsafe"

// system reads what System Settings → Network → Proxies says: the
// dictionary `scutil --proxy` prints, asked for in magpie itself. Running
// scutil for it, up to every noneKeep under load, forked magpie each time,
// and on macOS a fork makes the next garbage collection fault in every
// page it marks (proc.RunOf says how).
func system() (Proxy, bool) {
	xml, ok := askOnce(proxiesXML, toolWait)
	if !ok {
		return Proxy{}, false
	}
	return parseProxies(xml)
}

func proxiesXML() ([]byte, bool) {
	var n C.size_t
	p := C.magpie_proxies(&n)
	if p == nil {
		return nil, false
	}
	defer C.free(unsafe.Pointer(p))
	return C.GoBytes(unsafe.Pointer(p), C.int(n)), true
}
