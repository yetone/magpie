//go:build darwin && cgo && !nogui

package gui

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework Carbon
#import <Cocoa/Cocoa.h>
#import <Carbon/Carbon.h>
#import <objc/runtime.h>
#include <stdlib.h>

extern void magpieDesktopHotKeyFired(uint32_t hkID);

// -- Workspaces & transparency --------------------------------------------

static void mpDesktopSetAllWorkspaces(void *win, int on) {
	if (!win) return;
	NSWindow *w = (NSWindow *)win;
	NSWindowCollectionBehavior flags = NSWindowCollectionBehaviorCanJoinAllSpaces | NSWindowCollectionBehaviorFullScreenAuxiliary;
	if (on) w.collectionBehavior |= flags;
	else w.collectionBehavior &= ~flags;
}

static void mpDesktopSetTransparent(void *win, int on) {
	if (!win) return;
	NSWindow *w = (NSWindow *)win;
	if (on) {
		w.opaque = NO;
		w.backgroundColor = [NSColor clearColor];
		w.hasShadow = YES;
	} else {
		w.opaque = YES;
		w.backgroundColor = [NSColor windowBackgroundColor];
	}
}

static void mpDesktopSetOpacity(void *win, double opacity) {
	if (!win) return;
	((NSWindow *)win).alphaValue = (CGFloat)opacity;
}

static void mpDesktopToBack(void *win) {
	if (win) [(NSWindow *)win orderBack:nil];
}

// -- Draggable regions (CSS app-region: drag / no-drag) -------------------

typedef struct {
	double x, y, w, h;
	int draggable;
} mpDragRect;

@interface MagpieDragTracker : NSObject {
@public
	NSWindow *win;
	mpDragRect *rects;
	int count;
	id monitor;
}
@end

@implementation MagpieDragTracker
- (void)install {
	if (monitor != nil) return;
	__block MagpieDragTracker *weakSelf = self;
	monitor = [NSEvent addLocalMonitorForEventsMatchingMask:NSEventMaskLeftMouseDown handler:^NSEvent *(NSEvent *ev) {
		if (!weakSelf || weakSelf->win == nil || ev.window != weakSelf->win || weakSelf->count <= 0) return ev;
		if (ev.clickCount != 1) return ev;
		NSView *cv = weakSelf->win.contentView;
		if (!cv) return ev;
		NSPoint pt = [cv convertPoint:ev.locationInWindow fromView:nil];
		double px = pt.x;
		double py = cv.isFlipped ? pt.y : (NSHeight(cv.bounds) - pt.y);
		int inDrag = 0;
		for (int i = 0; i < weakSelf->count; i++) {
			mpDragRect r = weakSelf->rects[i];
			if (px >= r.x && px <= r.x + r.w && py >= r.y && py <= r.y + r.h) {
				if (!r.draggable) return ev; // no-drag wins
				inDrag = 1;
			}
		}
		if (inDrag) {
			[weakSelf->win performWindowDragWithEvent:ev];
			return nil;
		}
		return ev;
	}];
}
- (void)clear {
	if (monitor != nil) {
		[NSEvent removeMonitor:monitor];
		monitor = nil;
	}
	if (rects) {
		free(rects);
		rects = NULL;
	}
	count = 0;
	win = nil;
}
- (void)dealloc {
	[self clear];
	[super dealloc];
}
@end

static char mpDragTrackerKey;

static void mpDesktopSetDragRegions(void *win, const mpDragRect *rects, int count) {
	if (!win) return;
	NSWindow *w = (NSWindow *)win;
	MagpieDragTracker *t = objc_getAssociatedObject(w, &mpDragTrackerKey);
	if (count <= 0) {
		if (t != nil) {
			[t clear];
			objc_setAssociatedObject(w, &mpDragTrackerKey, nil, OBJC_ASSOCIATION_RETAIN_NONATOMIC);
		}
		return;
	}
	if (t == nil) {
		t = [[MagpieDragTracker alloc] init];
		t->win = w;
		objc_setAssociatedObject(w, &mpDragTrackerKey, t, OBJC_ASSOCIATION_RETAIN_NONATOMIC);
		[t release];
		[t install];
	}
	if (t->rects) free(t->rects);
	t->rects = (mpDragRect *)malloc(sizeof(mpDragRect) * (size_t)count);
	if (t->rects) {
		memcpy(t->rects, rects, sizeof(mpDragRect) * (size_t)count);
		t->count = count;
	} else {
		t->count = 0;
	}
}

// -- Screen cursor location -----------------------------------------------

static void mpDesktopCursorPoint(int *outX, int *outY) {
	@autoreleasepool {
		NSPoint loc = [NSEvent mouseLocation];
		CGFloat primaryH = 0;
		NSArray<NSScreen *> *screens = [NSScreen screens];
		if (screens.count > 0) {
			primaryH = screens[0].frame.size.height;
		}
		*outX = (int)llround(loc.x);
		*outY = (int)llround(primaryH > 0 ? (primaryH - loc.y) : loc.y);
	}
}

// -- Dock badge & icon ----------------------------------------------------

static void mpDesktopSetDockBadge(const char *label) {
	@autoreleasepool {
		NSString *s = (label && label[0] != '\0') ? [NSString stringWithUTF8String:label] : @"";
		[[NSApp dockTile] setBadgeLabel:s];
		[[NSApp dockTile] display];
	}
}

static void mpDesktopSetDockIcon(const void *bytes, int length) {
	@autoreleasepool {
		if (!bytes || length <= 0) {
			[NSApp setApplicationIconImage:nil];
			return;
		}
		NSData *data = [NSData dataWithBytes:bytes length:(NSUInteger)length];
		NSImage *img = [[NSImage alloc] initWithData:data];
		if (img != nil) {
			[NSApp setApplicationIconImage:img];
			[img release];
		}
	}
}

// -- Native popup NSMenu --------------------------------------------------

@interface MagpiePopupMenuTarget : NSObject {
@public
	NSInteger picked;
}
- (void)onItem:(NSMenuItem *)sender;
@end

@implementation MagpiePopupMenuTarget
- (void)onItem:(NSMenuItem *)sender {
	picked = sender.tag;
}
@end

// the popup menu that is open, and which one it is
static NSMenu *mpOpenMenu = nil;
static uint32_t mpOpenMenuID = 0;

static void mpDesktopClosePopupMenu(uint32_t menuID) {
	if (mpOpenMenu != nil && mpOpenMenuID == menuID) [mpOpenMenu cancelTracking];
}

static int mpDesktopPopupMenu(uint32_t menuID, const char *jsonStr) {
	if (!jsonStr) return -1;
	@autoreleasepool {
		NSData *d = [NSData dataWithBytes:jsonStr length:strlen(jsonStr)];
		id parsed = [NSJSONSerialization JSONObjectWithData:d options:0 error:nil];
		if (![parsed isKindOfClass:[NSArray class]]) return -1;
		MagpiePopupMenuTarget *target = [[MagpiePopupMenuTarget alloc] init];
		target->picked = -1;

		NSMenu * (^build)(NSArray *) = nil;
		__block NSMenu * (^weakBuild)(NSArray *);
		build = ^NSMenu *(NSArray *arr) {
			NSMenu *m = [[[NSMenu alloc] initWithTitle:@""] autorelease];
			m.autoenablesItems = NO;
			for (id obj in arr) {
				if (![obj isKindOfClass:[NSDictionary class]]) continue;
				NSDictionary *it = (NSDictionary *)obj;
				NSString *typ = [it[@"type"] isKindOfClass:[NSString class]] ? it[@"type"] : @"";
				if ([typ isEqualToString:@"separator"]) {
					[m addItem:[NSMenuItem separatorItem]];
					continue;
				}
				NSString *label = [it[@"label"] isKindOfClass:[NSString class]] ? it[@"label"] : @"";
				NSMenuItem *mi = [[[NSMenuItem alloc] initWithTitle:label action:@selector(onItem:) keyEquivalent:@""] autorelease];
				mi.target = target;
				mi.tag = [it[@"tag"] isKindOfClass:[NSNumber class]] ? [it[@"tag"] integerValue] : -1;
				if ([it[@"enabled"] isKindOfClass:[NSNumber class]]) {
					mi.enabled = [it[@"enabled"] boolValue];
				}
				if ([it[@"checked"] isKindOfClass:[NSNumber class]] && [it[@"checked"] boolValue]) {
					mi.state = NSControlStateValueOn;
				}
				if ([it[@"submenu"] isKindOfClass:[NSArray class]]) {
					NSMenu *sub = weakBuild(it[@"submenu"]);
					[m setSubmenu:sub forItem:mi];
					mi.action = NULL;
				}
				[m addItem:mi];
			}
			return m;
		};
		weakBuild = build;

		NSMenu *root = build((NSArray *)parsed);
		mpOpenMenu = root;
		mpOpenMenuID = menuID;
		[root popUpMenuPositioningItem:nil atLocation:[NSEvent mouseLocation] inView:nil];
		mpOpenMenu = nil;
		int result = (int)target->picked;
		[target release];
		return result;
	}
}

// -- Carbon global hotkeys ------------------------------------------------

static EventHandlerRef mpHotKeyHandler = NULL;

static OSStatus mpCarbonHotKeyCB(EventHandlerCallRef nextHandler, EventRef theEvent, void *userData) {
	EventHotKeyID hkID;
	if (GetEventParameter(theEvent, kEventParamDirectObject, typeEventHotKeyID, NULL, sizeof(hkID), NULL, &hkID) == noErr) {
		magpieDesktopHotKeyFired(hkID.id);
	}
	return noErr;
}

static void mpEnsureHotKeyHandler(void) {
	if (mpHotKeyHandler != NULL) return;
	EventTypeSpec eventType;
	eventType.eventClass = kEventClassKeyboard;
	eventType.eventKind = kEventHotKeyPressed;
	InstallApplicationEventHandler(&mpCarbonHotKeyCB, 1, &eventType, NULL, &mpHotKeyHandler);
}

static void *mpRegisterHotKey(uint32_t hkID, uint32_t keyCode, uint32_t mods) {
	mpEnsureHotKeyHandler();
	EventHotKeyID idStruct;
	idStruct.signature = 'MGPA';
	idStruct.id = hkID;
	EventHotKeyRef ref = NULL;
	OSStatus status = RegisterEventHotKey(keyCode, mods, idStruct, GetApplicationEventTarget(), 0, &ref);
	if (status != noErr) return NULL;
	return (void *)ref;
}

static void mpUnregisterHotKey(void *ref) {
	if (ref != NULL) {
		UnregisterEventHotKey((EventHotKeyRef)ref);
	}
}
*/
import "C"

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/yetone/magpie/internal/gateway"
)

func setArtifactWindowAllWorkspaces(win unsafe.Pointer, on bool) {
	if win == nil {
		return
	}
	flag := C.int(0)
	if on {
		flag = 1
	}
	C.mpDesktopSetAllWorkspaces(win, flag)
}

func setArtifactWindowTransparent(win unsafe.Pointer, on bool) {
	if win == nil {
		return
	}
	flag := C.int(0)
	if on {
		flag = 1
	}
	C.mpDesktopSetTransparent(win, flag)
}

func setArtifactWindowOpacity(win unsafe.Pointer, opacity float64) {
	if win == nil {
		return
	}
	if opacity < 0.05 {
		opacity = 0.05
	}
	if opacity > 1 {
		opacity = 1
	}
	C.mpDesktopSetOpacity(win, C.double(opacity))
}

func artifactWindowToBack(win unsafe.Pointer) { C.mpDesktopToBack(win) }

func setArtifactWindowDragRegions(win unsafe.Pointer, regs []map[string]any) {
	if win == nil {
		return
	}
	if len(regs) == 0 {
		C.mpDesktopSetDragRegions(win, nil, 0)
		return
	}
	cregs := make([]C.mpDragRect, 0, len(regs))
	for _, r := range regs {
		x, _ := r["x"].(float64)
		y, _ := r["y"].(float64)
		w, _ := r["width"].(float64)
		h, _ := r["height"].(float64)
		dr, _ := r["draggable"].(bool)
		if w <= 0 || h <= 0 {
			continue
		}
		dflag := C.int(0)
		if dr {
			dflag = 1
		}
		cregs = append(cregs, C.mpDragRect{
			x: C.double(x), y: C.double(y), w: C.double(w), h: C.double(h), draggable: dflag,
		})
	}
	if len(cregs) == 0 {
		C.mpDesktopSetDragRegions(win, nil, 0)
		return
	}
	C.mpDesktopSetDragRegions(win, &cregs[0], C.int(len(cregs)))
}

func clearArtifactWindowDragRegions(win unsafe.Pointer) {
	if win != nil {
		C.mpDesktopSetDragRegions(win, nil, 0)
	}
}

func nativeCursorScreenPoint() (int, int, bool) {
	var x, y C.int
	application.InvokeSync(func() {
		C.mpDesktopCursorPoint(&x, &y)
	})
	return int(x), int(y), true
}

func nativeSetDockBadge(badge string) error {
	application.InvokeAsync(func() {
		cs := C.CString(badge)
		defer C.free(unsafe.Pointer(cs))
		C.mpDesktopSetDockBadge(cs)
	})
	return nil
}

func nativeSetDockIcon(pngBytes []byte) error {
	cp := append([]byte(nil), pngBytes...)
	application.InvokeAsync(func() {
		if len(cp) == 0 {
			C.mpDesktopSetDockIcon(nil, 0)
			return
		}
		C.mpDesktopSetDockIcon(unsafe.Pointer(&cp[0]), C.int(len(cp)))
	})
	return nil
}

var popupMenuID atomic.Uint32

func nativePopupMenu(ctx context.Context, handleID string, items []map[string]any, emit gateway.DesktopEventSink) error {
	var clickIDs []string
	var annotate func(list []map[string]any) []map[string]any
	annotate = func(list []map[string]any) []map[string]any {
		out := make([]map[string]any, 0, len(list))
		for _, it := range list {
			cp := map[string]any{}
			if t, _ := it["type"].(string); t != "" {
				cp["type"] = t
			}
			if l, _ := it["label"].(string); l != "" {
				cp["label"] = l
			}
			if en, ok := it["enabled"].(bool); ok {
				cp["enabled"] = en
			}
			if ch, ok := it["checked"].(bool); ok {
				cp["checked"] = ch
			}
			if cid, _ := it["click"].(string); cid != "" {
				cp["tag"] = len(clickIDs)
				clickIDs = append(clickIDs, cid)
			}
			if rawSub, ok := it["submenu"].([]any); ok {
				var subMaps []map[string]any
				for _, s := range rawSub {
					if m, ok := s.(map[string]any); ok {
						subMaps = append(subMaps, m)
					}
				}
				cp["submenu"] = annotate(subMaps)
			}
			out = append(out, cp)
		}
		return out
	}
	payload, err := json.Marshal(annotate(items))
	if err != nil {
		return err
	}
	picked := -1
	id := popupMenuID.Add(1)
	// the run loop goes on turning while a menu is open, so this reaches it
	stop := context.AfterFunc(ctx, func() {
		application.InvokeAsync(func() { C.mpDesktopClosePopupMenu(C.uint32_t(id)) })
	})
	defer stop()
	application.InvokeSync(func() {
		if ctx.Err() != nil {
			return
		}
		cs := C.CString(string(payload))
		defer C.free(unsafe.Pointer(cs))
		picked = int(C.mpDesktopPopupMenu(C.uint32_t(id), cs))
	})
	if picked >= 0 && picked < len(clickIDs) && emit != nil {
		emit(handleID, "click", map[string]any{"item": clickIDs[picked]})
	}
	return nil
}

func nativeRegisterShortcut(artID, handleID, accelerator string, emit gateway.DesktopEventSink) bool {
	keyCode, mods, ok := parseMacAccelerator(accelerator)
	if !ok {
		return false
	}
	nativeUnregisterShortcut(artID, accelerator)
	id := allocMacHotKeyID()

	var ref unsafe.Pointer
	application.InvokeSync(func() {
		ref = C.mpRegisterHotKey(C.uint32_t(id), C.uint32_t(keyCode), C.uint32_t(mods))
	})
	if ref == nil {
		return false
	}
	storeMacHotKey(id, &macHotKeyEntry{artID: artID, accel: accelerator, handleID: handleID, ref: ref, emit: emit})
	return true
}

func nativeUnregisterShortcut(artID, accelerator string) {
	refs := takeMacHotKeyRefs(artID, accelerator)
	if len(refs) == 0 {
		return
	}
	application.InvokeAsync(func() {
		for _, ref := range refs {
			C.mpUnregisterHotKey(ref)
		}
	})
}

func nativeUnregisterAllShortcuts(artID string) {
	refs := takeAllMacHotKeyRefs(artID)
	if len(refs) == 0 {
		return
	}
	application.InvokeAsync(func() {
		for _, ref := range refs {
			C.mpUnregisterHotKey(ref)
		}
	})
}
