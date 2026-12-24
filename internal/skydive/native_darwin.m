//go:build darwin && cgo && !nogui

#import <Accelerate/Accelerate.h>
#import <AVFoundation/AVFoundation.h>
#import <ApplicationServices/ApplicationServices.h>
#import <AudioToolbox/AudioToolbox.h>
#import <Carbon/Carbon.h>
#import <Cocoa/Cocoa.h>
#import <NaturalLanguage/NaturalLanguage.h>
#import <QuartzCore/QuartzCore.h>
#import <ScreenCaptureKit/ScreenCaptureKit.h>
#import <VideoToolbox/VideoToolbox.h>
#include <stdatomic.h>
#include "native_darwin.h"

// Go's side (native_darwin.go)
extern void sdGoVideo(void *data, int len, int key, double at);
extern int sdGoWatched(void);
extern void sdGoFrame(void *px, int stride, int w, int h);
extern void sdGoAudio(void *data, int len, double at);
extern void sdGoLoud(double rms);
extern void sdGoPlayed(double rms);
extern void sdGoSpoken(int n);
extern void sdGoUser(int kind, double x, double y, int code, uint64_t flags);
extern void sdGoFailed(int what, char *why);
extern void sdGoClear(void);
extern void sdGoMoved(void);
extern void sdGoAway(void);

// every event the engine posts carries this, so the tap tells the user's
// own from it
static const int64_t kOurs = 0x534b5944;

static char *say(NSString *s) { return strdup(s.UTF8String ?: "failed"); }

static void onMain(void (^f)(void)) {
	if (NSThread.isMainThread) f();
	else dispatch_sync(dispatch_get_main_queue(), f);
}

#pragma mark app

void sdRunApp(void) {
	@autoreleasepool {
		[NSApplication sharedApplication];
		[NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
		[NSApp run];
	}
}

void sdStopApp(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		[NSApp stop:nil];
		// stop is seen after the next event
		[NSApp postEvent:[NSEvent otherEventWithType:NSEventTypeApplicationDefined location:NSZeroPoint modifierFlags:0 timestamp:0 windowNumber:0 context:nil subtype:0 data1:0 data2:0] atStart:YES];
	});
}

@interface SDWatch : NSObject
@end
@implementation SDWatch
- (void)away:(NSNotification *)n { sdGoAway(); }
- (void)moved:(NSNotification *)n { sdGoMoved(); }
@end

void sdWatch(void) {
	static SDWatch *w;
	w = [SDWatch new];
	[NSNotificationCenter.defaultCenter addObserver:w selector:@selector(moved:) name:NSApplicationDidChangeScreenParametersNotification object:nil];
	NSNotificationCenter *ws = NSWorkspace.sharedWorkspace.notificationCenter;
	for (NSNotificationName name in @[ NSWorkspaceWillSleepNotification, NSWorkspaceScreensDidSleepNotification, NSWorkspaceSessionDidResignActiveNotification ])
		[ws addObserver:w selector:@selector(away:) name:name object:nil];
	// an app that isn't in front gets these only when it asks for them at once
	[NSDistributedNotificationCenter.defaultCenter addObserver:w selector:@selector(away:) name:@"com.apple.screenIsLocked" object:nil suspensionBehavior:NSNotificationSuspensionBehaviorDeliverImmediately];
}

int sdPermission(int which, int ask) {
	switch (which) {
	case 0:
		if (CGPreflightScreenCaptureAccess()) return 1;
		return ask ? CGRequestScreenCaptureAccess() : 0;
	case 1:
		return AXIsProcessTrustedWithOptions((__bridge CFDictionaryRef)@{(__bridge id)kAXTrustedCheckOptionPrompt : ask ? @YES : @NO});
	case 2: {
		AVAuthorizationStatus s = [AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeAudio];
		if (s == AVAuthorizationStatusNotDetermined && ask) {
			dispatch_semaphore_t done = dispatch_semaphore_create(0);
			__block BOOL ok = NO;
			[AVCaptureDevice requestAccessForMediaType:AVMediaTypeAudio completionHandler:^(BOOL granted) {
				ok = granted;
				dispatch_semaphore_signal(done);
			}];
			dispatch_semaphore_wait(done, DISPATCH_TIME_FOREVER);
			return ok;
		}
		return s == AVAuthorizationStatusAuthorized ? 1 : s == AVAuthorizationStatusNotDetermined ? 2 : 0;
	}
	}
	return 0;
}

int sdDisplays(sdDisplay *out, int max) {
	CGDirectDisplayID list[16], *ids = list; // a block takes a pointer, not an array
	uint32_t n = 0;
	if (CGGetActiveDisplayList(16, ids, &n) != kCGErrorSuccess) return 0;
	__block int count = 0;
	onMain(^{
		NSMutableDictionary<NSNumber *, NSString *> *names = [NSMutableDictionary dictionary];
		for (NSScreen *s in NSScreen.screens) {
			NSNumber *id = s.deviceDescription[@"NSScreenNumber"];
			if (id) names[id] = s.localizedName;
		}
		for (uint32_t i = 0; i < n && count < max; i++) {
			CGRect b = CGDisplayBounds(ids[i]);
			sdDisplay *d = &out[count++];
			d->id = ids[i];
			d->x = b.origin.x; d->y = b.origin.y; d->w = b.size.width; d->h = b.size.height;
			d->main = CGDisplayIsMain(ids[i]);
			if (@available(macOS 14.0, *)) {
				CGDisplayModeRef m = CGDisplayCopyDisplayMode(ids[i]);
				if (m && CGDisplayModeGetWidth(m)) d->pixels = (double)CGDisplayModeGetPixelWidth(m) / CGDisplayModeGetWidth(m);
				if (m) CGDisplayModeRelease(m);
			}
			strlcpy(d->name, names[@(ids[i])].UTF8String ?: "", sizeof d->name);
		}
	});
	return count;
}

#pragma mark screen

static double unixNow(void) { return NSDate.date.timeIntervalSince1970; }

// unixAt is the wall-clock time of a moment on the host clock
static double unixAt(CMTime t) {
	return unixNow() - CMTimeGetSeconds(CMTimeSubtract(CMClockGetTime(CMClockGetHostTimeClock()), t));
}

// annexB is an encoded picture as the link sends it, nil for none; key says
// whether it can be read by itself
static NSData *annexB(CMSampleBufferRef buf, BOOL *key) {
	if (!buf || !CMSampleBufferDataIsReady(buf)) return nil;
	CFArrayRef att = CMSampleBufferGetSampleAttachmentsArray(buf, false);
	*key = YES;
	if (att && CFArrayGetCount(att))
		*key = !CFDictionaryContainsKey(CFArrayGetValueAtIndex(att, 0), kCMSampleAttachmentKey_NotSync);
	static const uint8_t start[4] = {0, 0, 0, 1};
	NSMutableData *out = [NSMutableData data];
	if (*key) {
		CMFormatDescriptionRef f = CMSampleBufferGetFormatDescription(buf);
		size_t n = 0;
		CMVideoFormatDescriptionGetH264ParameterSetAtIndex(f, 0, NULL, NULL, &n, NULL);
		for (size_t i = 0; i < n; i++) {
			const uint8_t *p; size_t len;
			if (CMVideoFormatDescriptionGetH264ParameterSetAtIndex(f, i, &p, &len, NULL, NULL) == noErr) {
				[out appendBytes:start length:4];
				[out appendBytes:p length:len];
			}
		}
	}
	CMBlockBufferRef block = CMSampleBufferGetDataBuffer(buf);
	size_t total = CMBlockBufferGetDataLength(block);
	NSMutableData *raw = [NSMutableData dataWithLength:total];
	if (CMBlockBufferCopyDataBytes(block, 0, total, raw.mutableBytes) != noErr) return nil;
	const uint8_t *p = raw.bytes;
	for (size_t at = 0; at + 4 <= total;) {
		uint32_t len = (uint32_t)p[at] << 24 | p[at + 1] << 16 | p[at + 2] << 8 | p[at + 3];
		at += 4;
		if (len > total - at) return nil;
		[out appendBytes:start length:4];
		[out appendBytes:p + at length:len];
		at += len;
	}
	return out;
}

static void encoded(void *ref, void *frame, OSStatus status, VTEncodeInfoFlags flags, CMSampleBufferRef buf) {
	if (status != noErr) return;
	@autoreleasepool {
		BOOL key = NO;
		NSData *out = annexB(buf, &key);
		if (out) sdGoVideo((void *)out.bytes, (int)out.length, key, unixAt(CMSampleBufferGetPresentationTimeStamp(buf)));
	}
}

// baseline is the kind of H.264 the offer names
static void baseline(VTCompressionSessionRef enc) {
	if (VTSessionSetProperty(enc, kVTCompressionPropertyKey_ProfileLevel, kVTProfileLevel_H264_ConstrainedBaseline_AutoLevel) != noErr)
		VTSessionSetProperty(enc, kVTCompressionPropertyKey_ProfileLevel, kVTProfileLevel_H264_Baseline_AutoLevel);
}

// whole encodes one picture by itself, nil for none
static NSData *whole(CVPixelBufferRef px) {
	int w = (int)CVPixelBufferGetWidth(px), h = (int)CVPixelBufferGetHeight(px);
	VTCompressionSessionRef enc = NULL;
	if (VTCompressionSessionCreate(NULL, w, h, kCMVideoCodecType_H264, NULL, NULL, NULL, NULL, NULL, &enc) != noErr) return nil;
	VTSessionSetProperty(enc, kVTCompressionPropertyKey_RealTime, kCFBooleanTrue);
	VTSessionSetProperty(enc, kVTCompressionPropertyKey_AllowFrameReordering, kCFBooleanFalse);
	baseline(enc);
	VTSessionSetProperty(enc, kVTCompressionPropertyKey_Quality, (__bridge CFTypeRef)@0.8);
	__block NSData *out = nil;
	NSDictionary *o = @{(__bridge id)kVTEncodeFrameOptionKey_ForceKeyFrame : @YES};
	OSStatus s = VTCompressionSessionEncodeFrameWithOutputHandler(enc, px, CMTimeMake(0, 1), kCMTimeInvalid, (__bridge CFDictionaryRef)o, NULL, ^(OSStatus status, VTEncodeInfoFlags flags, CMSampleBufferRef buf) {
		BOOL key = NO;
		NSData *d = status == noErr ? annexB(buf, &key) : nil;
		if (key) out = d;
	});
	if (s == noErr) VTCompressionSessionCompleteFrames(enc, kCMTimeInvalid); // until it was called
	VTCompressionSessionInvalidate(enc);
	CFRelease(enc);
	return out;
}

// The strip at the picture's right edge (strip.go) is put there here: the
// screen itself is taken as wide as the rest.

static CVPixelBufferRef canvas(int w, int h, OSType kind) {
	NSDictionary *a = @{(__bridge id)kCVPixelBufferIOSurfacePropertiesKey : @{}};
	CVPixelBufferRef px = NULL;
	return CVPixelBufferCreate(NULL, w, h, kind, (__bridge CFDictionaryRef)a, &px) == kCVReturnSuccess ? px : NULL;
}

// A colour in both kinds of picture: BGRA, and Y, Cb, Cr.
typedef struct {
	uint8_t bgra[4], y, c[2];
} sdColour;
static const sdColour kBlack = {{0, 0, 0, 255}, 16, {128, 128}};
static const sdColour kGrey = {{56, 56, 56, 255}, 64, {128, 128}};
static const sdColour kRed = {{48, 59, 255, 255}, 82, {110, 224}};

static BOOL isBGRA(CVPixelBufferRef px) { return CVPixelBufferGetPixelFormatType(px) == kCVPixelFormatType_32BGRA; }

// part is a part of a locked picture, of its plane i. x, y, w and h are even.
static vImage_Buffer part(CVPixelBufferRef px, int i, int x, int y, int w, int h) {
	if (isBGRA(px)) {
		size_t row = CVPixelBufferGetBytesPerRow(px);
		return (vImage_Buffer){(uint8_t *)CVPixelBufferGetBaseAddress(px) + y * row + x * 4, h, w, row};
	}
	size_t row = CVPixelBufferGetBytesPerRowOfPlane(px, i);
	uint8_t *p = CVPixelBufferGetBaseAddressOfPlane(px, i);
	if (i == 0) return (vImage_Buffer){p + y * row + x, h, w, row};
	return (vImage_Buffer){p + y / 2 * row + x, h / 2, w / 2, row};
}

static void fill(CVPixelBufferRef px, sdColour c, int x, int y, int w, int h) {
	x = MAX(x, 0); y = MAX(y, 0);
	w = MIN(w, (int)CVPixelBufferGetWidth(px) - x); h = MIN(h, (int)CVPixelBufferGetHeight(px) - y);
	if (w <= 0 || h <= 0) return;
	vImage_Buffer to = part(px, 0, x, y, w, h);
	if (isBGRA(px)) {
		vImageBufferFill_ARGB8888(&to, c.bgra, kvImageNoFlags);
		return;
	}
	for (vImagePixelCount r = 0; r < to.height; r++) memset((uint8_t *)to.data + r * to.rowBytes, c.y, to.width);
	to = part(px, 1, x, y, w, h);
	for (vImagePixelCount r = 0; r < to.height; r++) {
		uint8_t *p = (uint8_t *)to.data + r * to.rowBytes;
		for (vImagePixelCount i = 0; i < to.width; i++) { p[2 * i] = c.c[0]; p[2 * i + 1] = c.c[1]; }
	}
}

// put has a part of to be all of from.
static void put(CVPixelBufferRef from, CVPixelBufferRef to, int x, int y, int w, int h) {
	int fw = (int)CVPixelBufferGetWidth(from) & ~1, fh = (int)CVPixelBufferGetHeight(from) & ~1;
	if (CVPixelBufferLockBaseAddress(from, kCVPixelBufferLock_ReadOnly) != kCVReturnSuccess) return;
	for (int i = 0; i < (isBGRA(to) ? 1 : 2); i++) {
		vImage_Buffer a = part(from, i, 0, 0, fw, fh), b = part(to, i, x, y, w, h);
		if (isBGRA(to)) {
			vImageScale_ARGB8888(&a, &b, NULL, kvImageNoFlags);
		} else if (i == 0) {
			vImageScale_Planar8(&a, &b, NULL, kvImageNoFlags);
		} else {
			vImageScale_CbCr8(&a, &b, NULL, kvImageNoFlags);
		}
	}
	CVPixelBufferUnlockBaseAddress(from, kCVPixelBufferLock_ReadOnly);
}

// copy has a part of to be from, of the same size.
static void copy(CVPixelBufferRef from, CVPixelBufferRef to, int w, int h) {
	if (CVPixelBufferLockBaseAddress(from, kCVPixelBufferLock_ReadOnly) != kCVReturnSuccess) return;
	for (int i = 0; i < (isBGRA(to) ? 1 : 2); i++) {
		vImage_Buffer a = part(from, i, 0, 0, w, h), b = part(to, i, 0, 0, w, h);
		vImageCopyBuffer(&a, &b, isBGRA(to) ? 4 : i + 1, kvImageNoFlags);
	}
	CVPixelBufferUnlockBaseAddress(from, kCVPixelBufferLock_ReadOnly);
}

// beside makes the picture of that shape, NULL when it can't: shown is the
// screen, and small has the other displays, NULL for one not seen yet.
static CVPixelBufferRef beside(CVPixelBufferRef shown, sdShape s, CVPixelBufferRef *small) {
	int w = s.w - s.side;
	if ((int)CVPixelBufferGetWidth(shown) != w || (int)CVPixelBufferGetHeight(shown) != s.h) return NULL;
	CVPixelBufferRef out = canvas(s.w, s.h, CVPixelBufferGetPixelFormatType(shown));
	if (!out) return NULL;
	CVBufferPropagateAttachments(shown, out);
	if (CVPixelBufferLockBaseAddress(out, 0) != kCVReturnSuccess) {
		CVPixelBufferRelease(out);
		return NULL;
	}
	copy(shown, out, w, s.h);
	fill(out, kBlack, w, 0, s.side, s.h);
	for (int i = 0; i < s.n; i++) {
		sdThumb t = s.thumbs[i];
		if (t.on) fill(out, kRed, t.x - 2, t.y - 2, t.w + 4, t.h + 4);
		CVPixelBufferRef from = t.on ? shown : small[i];
		if (from) put(from, out, t.x, t.y, t.w, t.h);
		else fill(out, kGrey, t.x, t.y, t.w, t.h);
	}
	CVPixelBufferUnlockBaseAddress(out, 0);
	return out;
}

// readBack is a locked picture in BGRA, pixel by pixel as it is there: the
// system's own conversion smooths the colour over the thin lines, and on some
// Macs (a virtual one) more than on others.
static void readBack(CVPixelBufferRef px, int w, int h, uint8_t *to) {
	for (int y = 0; y < h; y++) {
		const uint8_t *l = part(px, 0, 0, y, w, 1).data;
		if (isBGRA(px)) {
			memcpy(to, l, 4 * w);
			to += 4 * w;
			continue;
		}
		const uint8_t *c = part(px, 1, 0, y, w, 2).data;
		for (int x = 0; x < w; x++, to += 4) {
			float v = 1.1644f * (l[x] - 16), cb = c[x & ~1] - 128, cr = c[x | 1] - 128; // BT.709
			float bgr[] = {v + 2.1124f * cb, v - 0.2132f * cb - 0.5329f * cr, v + 1.7927f * cr};
			for (int i = 0; i < 3; i++) to[i] = (uint8_t)MIN(MAX(bgr[i], 0), 255);
			to[3] = 255;
		}
	}
}

int sdStripTried(sdShape s, int bgra, uint8_t *to) {
	static const sdColour green = {{0, 255, 0, 255}, 173, {42, 26}}, blue = {{255, 0, 0, 255}, 32, {240, 118}};
	OSType kind = bgra ? kCVPixelFormatType_32BGRA : kCVPixelFormatType_420YpCbCr8BiPlanarVideoRange;
	CVPixelBufferRef shown = canvas(s.w - s.side, s.h, kind), small[16] = {NULL}, out = NULL;
	if (shown && CVPixelBufferLockBaseAddress(shown, 0) == kCVReturnSuccess) {
		fill(shown, green, 0, 0, s.w - s.side, s.h);
		CVPixelBufferUnlockBaseAddress(shown, 0);
		CVBufferSetAttachment(shown, kCVImageBufferYCbCrMatrixKey, kCVImageBufferYCbCrMatrix_ITU_R_709_2, kCVAttachmentMode_ShouldPropagate);
		for (int i = 0; i < s.n - 1; i++)
			if ((small[i] = canvas(320, 200, kind)) && CVPixelBufferLockBaseAddress(small[i], 0) == kCVReturnSuccess) {
				fill(small[i], blue, 0, 0, 320, 200);
				CVPixelBufferUnlockBaseAddress(small[i], 0);
			}
		out = beside(shown, s, small);
	}
	// what says how its colours are meant goes along
	CFTypeRef m = out ? CVBufferCopyAttachment(out, kCVImageBufferYCbCrMatrixKey, NULL) : NULL;
	int done = m && CFEqual(m, kCVImageBufferYCbCrMatrix_ITU_R_709_2) && CVPixelBufferLockBaseAddress(out, kCVPixelBufferLock_ReadOnly) == kCVReturnSuccess;
	if (m) CFRelease(m);
	if (done) {
		readBack(out, s.w, s.h, to);
		CVPixelBufferUnlockBaseAddress(out, kCVPixelBufferLock_ReadOnly);
	}
	for (int i = 0; i < s.n; i++) CVPixelBufferRelease(small[i]);
	CVPixelBufferRelease(shown);
	CVPixelBufferRelease(out);
	return done;
}

@class SDScreen;

// SDSmall takes another display for the strip, now and then.
API_AVAILABLE(macos(12.3))
@interface SDSmall : NSObject <SCStreamOutput, SCStreamDelegate> {
@public
	__weak SDScreen *of;
	int i; // which of the shape's
	SCDisplay *display;
	SCStream *stream;
}
@end

API_AVAILABLE(macos(12.3))
@interface SDScreen : NSObject <SCStreamOutput, SCStreamDelegate> {
@public
	dispatch_queue_t q;
	SCStream *stream;
	SCDisplay *display;
	SCContentFilter *filter; // what is taken of it now
	NSSet *hides; // the windows that aren't
	VTCompressionSessionRef enc;
	CVPixelBufferRef last; // what is sent
	sdShape shape;
	CVPixelBufferRef shown; // of last, what is of the display itself; NULL without a strip
	CVPixelBufferRef small[16]; // the other displays
	NSMutableArray<SDSmall *> *smalls;
	dispatch_source_t still;
	CMTime sent;
	int fps;
	_Atomic(int) wantKey;
	_Atomic(int) fate; // 0 being started, 1 running, 2 given up
	id<NSObject> awake;
	BOOL stopped;
}
@end

@implementation SDScreen

- (void)dealloc {
	if (enc) { VTCompressionSessionInvalidate(enc); CFRelease(enc); }
	CVPixelBufferRelease(last);
	CVPixelBufferRelease(shown);
	for (int i = 0; i < 16; i++) CVPixelBufferRelease(small[i]);
}

- (NSString *)openEncoder:(int)bitrate {
	OSStatus s = VTCompressionSessionCreate(NULL, shape.w, shape.h, kCMVideoCodecType_H264, NULL, NULL, NULL, encoded, NULL, &enc);
	if (s != noErr) return [NSString stringWithFormat:@"the video encoder didn't open (%d)", (int)s];
	VTSessionSetProperty(enc, kVTCompressionPropertyKey_RealTime, kCFBooleanTrue);
	VTSessionSetProperty(enc, kVTCompressionPropertyKey_AllowFrameReordering, kCFBooleanFalse);
	baseline(enc);
	VTSessionSetProperty(enc, kVTCompressionPropertyKey_ExpectedFrameRate, (__bridge CFTypeRef)@(fps));
	VTSessionSetProperty(enc, kVTCompressionPropertyKey_MaxKeyFrameIntervalDuration, (__bridge CFTypeRef)@10);
	VTSessionSetProperty(enc, kVTCompressionPropertyKey_MaxFrameDelayCount, (__bridge CFTypeRef)@0);
	[self setBitrate:bitrate];
	VTCompressionSessionPrepareToEncodeFrames(enc);
	return nil;
}

- (void)setBitrate:(int)bitrate {
	VTSessionSetProperty(enc, kVTCompressionPropertyKey_AverageBitRate, (__bridge CFTypeRef)@(bitrate));
	// bytes in a second: a sudden change of the whole screen isn't a burst
	// the link can't take
	VTSessionSetProperty(enc, kVTCompressionPropertyKey_DataRateLimits, (__bridge CFTypeRef) @[ @(bitrate / 8 * 2), @1 ]);
}

- (void)encode:(CVPixelBufferRef)px at:(CMTime)t {
	if (stopped) return;
	if (CMTIME_IS_VALID(sent) && CMTimeCompare(t, sent) <= 0) return;
	if (enc && !sdGoWatched()) return;
	sent = t;
	if (!enc) { // pictures are asked for one by one: that there is one is told
		if (atomic_exchange(&wantKey, 0)) sdGoVideo(NULL, 0, 1, unixAt(t));
		return;
	}
	NSDictionary *o = atomic_exchange(&wantKey, 0) ? @{(__bridge id)kVTEncodeFrameOptionKey_ForceKeyFrame : @YES} : nil;
	VTCompressionSessionEncodeFrame(enc, px, t, kCMTimeInvalid, (__bridge CFDictionaryRef)o, NULL, NULL);
}

- (void)stream:(SCStream *)s didOutputSampleBuffer:(CMSampleBufferRef)buf ofType:(SCStreamOutputType)type {
	if (type != SCStreamOutputTypeScreen || !CMSampleBufferIsValid(buf)) return;
	CVPixelBufferRef px = CMSampleBufferGetImageBuffer(buf);
	if (!px) return; // nothing changed
	NSArray *att = (__bridge NSArray *)CMSampleBufferGetSampleAttachmentsArray(buf, false);
	NSNumber *status = [att.firstObject objectForKey:SCStreamFrameInfoStatus];
	if (status && status.integerValue != SCFrameStatusComplete && status.integerValue != SCFrameStatusStarted) return;
	if (shape.side) {
		CVPixelBufferRetain(px);
		CVPixelBufferRelease(shown);
		shown = px;
		if (![self compose]) return;
	} else {
		CVPixelBufferRetain(px);
		CVPixelBufferRelease(last);
		last = px;
	}
	CMTime at = CMSampleBufferGetPresentationTimeStamp(buf);
	if (!enc && !stopped && CVPixelBufferLockBaseAddress(px, kCVPixelBufferLock_ReadOnly) == kCVReturnSuccess) {
		sdGoFrame(CVPixelBufferGetBaseAddress(px), (int)CVPixelBufferGetBytesPerRow(px), (int)CVPixelBufferGetWidth(px), (int)CVPixelBufferGetHeight(px));
		CVPixelBufferUnlockBaseAddress(px, kCVPixelBufferLock_ReadOnly);
	}
	[self encode:last at:at];
}

- (BOOL)compose {
	CVPixelBufferRef px = shown ? beside(shown, shape, small) : NULL;
	if (!px) return NO;
	CVPixelBufferRelease(last);
	last = px;
	return YES;
}

// seen has another display be as px has it, NULL for not seen any more.
- (void)seen:(CVPixelBufferRef)px of:(int)i {
	if (stopped) return;
	CVPixelBufferRetain(px);
	CVPixelBufferRelease(small[i]);
	small[i] = px;
	[self compose];
}

- (NSData *)jpeg {
	CGImageRef img = NULL;
	if (!last || VTCreateCGImageFromCVPixelBuffer(last, NULL, &img) != noErr || !img) return nil;
	NSBitmapImageRep *rep = [[NSBitmapImageRep alloc] initWithCGImage:img];
	CGImageRelease(img);
	return [rep representationUsingType:NSBitmapImageFileTypeJPEG properties:@{NSImageCompressionFactor : @0.85}];
}

- (void)stream:(SCStream *)s didStopWithError:(NSError *)e {
	dispatch_async(q, ^{
		if (!self->stopped) sdGoFailed(0, (char *)e.localizedDescription.UTF8String);
	});
}

// a still screen sends nothing by itself: the last picture is sent again,
// so the model knows how things are now, and a loss is made good
- (void)startStill {
	still = dispatch_source_create(DISPATCH_SOURCE_TYPE_TIMER, 0, 0, q);
	dispatch_source_set_timer(still, dispatch_time(DISPATCH_TIME_NOW, 0), 100 * NSEC_PER_MSEC, 20 * NSEC_PER_MSEC);
	__weak SDScreen *me = self;
	dispatch_source_set_event_handler(still, ^{
		SDScreen *s = me;
		if (!s || !s->last) return;
		CMTime now = CMClockGetTime(CMClockGetHostTimeClock());
		if (atomic_load(&s->wantKey) || CMTimeGetSeconds(CMTimeSubtract(now, s->sent)) > .2) [s encode:s->last at:now];
	});
	dispatch_resume(still);
}

@end

@implementation SDSmall
- (void)stream:(SCStream *)s didOutputSampleBuffer:(CMSampleBufferRef)buf ofType:(SCStreamOutputType)type {
	CVPixelBufferRef px = CMSampleBufferIsValid(buf) ? CMSampleBufferGetImageBuffer(buf) : NULL;
	if (px && type == SCStreamOutputTypeScreen) [of seen:px of:i];
}
- (void)stream:(SCStream *)s didStopWithError:(NSError *)e {
	SDScreen *o = of;
	if (o) dispatch_async(o->q, ^{ [o seen:NULL of:self->i]; });
}
@end

static id screen; // the SDScreen running, touched under screenLock
static NSLock *screenLock;

__attribute__((constructor)) static void initLock(void) { screenLock = [NSLock new]; }

static _Atomic uint32_t inkID; // the window the drawings are on, once there is one

// The model sees what it has drawn, and nothing else of ours.
API_AVAILABLE(macos(12.3))
static SCContentFilter *filterFor(SCShareableContent *c, SCDisplay *d, NSSet<NSNumber *> *hide) {
	NSMutableArray *out = [NSMutableArray array];
	pid_t me = getpid();
	uint32_t ink = atomic_load(&inkID);
	for (SCWindow *w in c.windows)
		if ([hide containsObject:@(w.windowID)] || (w.owningApplication.processID == me && w.windowID != ink)) [out addObject:w];
	return [[SCContentFilter alloc] initWithDisplay:d excludingWindows:out];
}

static NSSet *idSet(const uint32_t *ids, int n) {
	NSMutableSet *s = [NSMutableSet set];
	for (int i = 0; i < n; i++) [s addObject:@(ids[i])];
	return s;
}

API_AVAILABLE(macos(12.3))
static SCStreamConfiguration *config(int w, int h, int fps, BOOL video) {
	SCStreamConfiguration *cfg = [SCStreamConfiguration new];
	cfg.width = w;
	cfg.height = h;
	cfg.minimumFrameInterval = CMTimeMake(1, fps);
	cfg.pixelFormat = kCVPixelFormatType_420YpCbCr8BiPlanarVideoRange;
	if (!video) { // small text keeps its colours
		cfg.pixelFormat = kCVPixelFormatType_32BGRA;
		cfg.colorSpaceName = kCGColorSpaceSRGB;
	}
	cfg.showsCursor = YES;
	cfg.queueDepth = 5;
	// the picture fills its size exactly, or every click is off by the bars
	if (@available(macOS 14.0, *)) cfg.preservesAspectRatio = NO;
	return cfg;
}

// takeSmall begins to take the other displays for the strip. One that can't be
// had stays grey there.
API_AVAILABLE(macos(12.3))
static void takeSmall(SDScreen *me, SCShareableContent *c, BOOL video) {
	for (int i = 0; i < me->shape.n; i++) {
		sdThumb t = me->shape.thumbs[i];
		if (t.on) continue;
		for (SCDisplay *d in c.displays) {
			if (d.displayID != t.id) continue;
			SDSmall *s = [SDSmall new];
			s->of = me;
			s->i = i;
			s->display = d;
			// twice as large, for the picture taken closer
			s->stream = [[SCStream alloc] initWithFilter:filterFor(c, d, me->hides) configuration:config(2 * t.w, 2 * t.h, 1, video) delegate:s];
			if (![s->stream addStreamOutput:s type:SCStreamOutputTypeScreen sampleHandlerQueue:me->q error:nil]) continue;
			[me->smalls addObject:s];
			[s->stream startCaptureWithCompletionHandler:^(NSError *e) {
				if (!e) dispatch_async(me->q, ^{
					if (me->stopped) [s->stream stopCaptureWithCompletionHandler:^(NSError *e) {}];
				});
			}];
		}
	}
}

char *sdCaptureStart(uint32_t display, sdShape shape, int fps, int bitrate, const uint32_t *hide, int hidden) {
	sdCaptureStop();
	if (@available(macOS 12.3, *)) {
		NSSet *hides = idSet(hide, hidden);
		__block NSString *why = nil;
		dispatch_semaphore_t done = dispatch_semaphore_create(0);
		SDScreen *me = [SDScreen new];
		me->shape = shape; me->fps = fps;
		me->smalls = [NSMutableArray array];
		me->sent = kCMTimeInvalid;
		atomic_store(&me->wantKey, 1);
		me->q = dispatch_queue_create("skydive.screen", DISPATCH_QUEUE_SERIAL);
		if (bitrate > 0 && (why = [me openEncoder:bitrate])) return say(why);
		[SCShareableContent getShareableContentExcludingDesktopWindows:NO onScreenWindowsOnly:NO completionHandler:^(SCShareableContent *c, NSError *e) {
			if (atomic_load(&me->fate) == 2) return;
			for (SCDisplay *d in c.displays)
				if (d.displayID == display) me->display = d;
			if (!me->display) {
				why = e.localizedDescription ?: @"the display is gone";
				dispatch_semaphore_signal(done);
				return;
			}
			me->hides = hides;
			me->filter = filterFor(c, me->display, hides);
			me->stream = [[SCStream alloc] initWithFilter:me->filter
			                                 configuration:config(shape.w - shape.side, shape.h, fps, bitrate > 0)
			                                      delegate:me];
			NSError *add = nil;
			if (![me->stream addStreamOutput:me type:SCStreamOutputTypeScreen sampleHandlerQueue:me->q error:&add]) {
				why = add.localizedDescription ?: @"no screen output";
				dispatch_semaphore_signal(done);
				return;
			}
			[me->stream startCaptureWithCompletionHandler:^(NSError *e) {
				if (e) {
					why = e.localizedDescription;
				} else if (atomic_exchange(&me->fate, 1) == 2) {
					// given up meanwhile: nobody else would stop it
					[me->stream stopCaptureWithCompletionHandler:^(NSError *e) {}];
					return;
				} else {
					dispatch_async(me->q, ^{ if (!me->stopped) takeSmall(me, c, bitrate > 0); });
				}
				dispatch_semaphore_signal(done);
			}];
		}];
		int waiting = 0;
		if (dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 4 * NSEC_PER_SEC)) && atomic_compare_exchange_strong(&me->fate, &waiting, 2)) {
			dispatch_async(me->q, ^{ me->stopped = YES; });
			return say(@"the screen didn't answer in 4 seconds");
		}
		if (why) return say(why);
		[me startStill];
		// the screen going to sleep would end the session in the middle of a
		// long task
		me->awake = [NSProcessInfo.processInfo beginActivityWithOptions:NSActivityUserInitiated | NSActivityIdleDisplaySleepDisabled reason:@"Skydive"];
		[screenLock lock];
		screen = me;
		[screenLock unlock];
		return NULL;
	}
	return say(@"needs macOS 12.3 or later");
}

static id current(void) {
	[screenLock lock];
	id s = screen;
	[screenLock unlock];
	return s;
}

void sdCaptureStop(void) {
	[screenLock lock];
	id was = screen;
	screen = nil;
	[screenLock unlock];
	if (!was) return;
	if (@available(macOS 12.3, *)) {
		SDScreen *s = was;
		dispatch_sync(s->q, ^{
			s->stopped = YES;
			if (s->still) dispatch_source_cancel(s->still);
			for (SDSmall *o in s->smalls) [o->stream stopCaptureWithCompletionHandler:^(NSError *e) { (void)o; }];
		});
		if (s->awake) [NSProcessInfo.processInfo endActivity:s->awake];
		[s->stream stopCaptureWithCompletionHandler:^(NSError *e) { (void)s; }];
	}
}

void sdCaptureKeyframe(void) {
	if (@available(macOS 12.3, *)) {
		SDScreen *s = current();
		if (!s) return;
		atomic_store(&s->wantKey, 1);
		// at once after a time without any: what the user typed waits for it
		dispatch_async(s->q, ^{
			if (!s->enc || !s->last || !atomic_load(&s->wantKey)) return;
			CMTime now = CMClockGetTime(CMClockGetHostTimeClock());
			if (!CMTIME_IS_VALID(s->sent) || CMTimeGetSeconds(CMTimeSubtract(now, s->sent)) > .1) [s encode:s->last at:now];
		});
	}
}

void sdCaptureBitrate(int bitrate) {
	if (@available(macOS 12.3, *)) {
		SDScreen *s = current();
		if (s) dispatch_async(s->q, ^{ if (!s->stopped && s->enc) [s setBitrate:bitrate]; });
	}
}

void *sdCaptureStill(int *n, double *at) {
	__block NSData *d = nil;
	if (@available(macOS 12.3, *)) {
		SDScreen *s = current();
		if (s) dispatch_sync(s->q, ^{
			*at = unixNow();
			@autoreleasepool { d = [s jpeg]; }
		});
	}
	if (!d.length) return NULL;
	void *out = malloc(d.length);
	if (!out) return NULL;
	memcpy(out, d.bytes, d.length);
	*n = (int)d.length;
	return out;
}

void *sdCaptureInspect(sdShape shape, int *n, double *at, char **why) {
	NSString *no = @"needs macOS 14 or later";
	if (@available(macOS 14.0, *)) @autoreleasepool {
		SDScreen *s = current();
		__block SCContentFilter *f = nil;
		if (s) dispatch_sync(s->q, ^{ if (!s->stopped) f = s->filter; });
		if (!f) {
			*why = say(@"the screen isn't being taken");
			return NULL;
		}
		SCStreamConfiguration *cfg = config(shape.w - shape.side, shape.h, 1, YES);
		cfg.captureResolution = SCCaptureResolutionBest;
		__block NSData *pic = nil;
		__block NSString *err = nil;
		__block double when = 0;
		dispatch_semaphore_t done = dispatch_semaphore_create(0);
		[SCScreenshotManager captureSampleBufferWithFilter:f configuration:cfg completionHandler:^(CMSampleBufferRef buf, NSError *e) {
			CVPixelBufferRef px = buf ? CMSampleBufferGetImageBuffer(buf) : NULL;
			double now = unixNow();
			if (px) {
				CMTime t = CMSampleBufferGetPresentationTimeStamp(buf);
				double seen = CMTIME_IS_NUMERIC(t) ? unixAt(t) : 0;
				when = seen > now - 2 && seen <= now ? seen : now;
				__block CVPixelBufferRef all = NULL;
				if (shape.side) dispatch_sync(s->q, ^{ all = beside(px, shape, s->small); });
				if (all || !shape.side) pic = whole(all ?: px);
				CVPixelBufferRelease(all);
			}
			if (!pic.length) err = e.localizedDescription ?: @"the screen gave no picture";
			dispatch_semaphore_signal(done);
		}];
		if (dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 2 * NSEC_PER_SEC))) {
			*why = say(@"the screen didn't answer in 2 seconds");
			return NULL;
		}
		void *out = pic.length ? malloc(pic.length) : NULL;
		if (out) {
			memcpy(out, pic.bytes, pic.length);
			*n = (int)pic.length;
			*at = when;
			return out;
		}
		no = err ?: @"no room for the picture";
	}
	*why = say(no);
	return NULL;
}

// filterAgain leaves out of the pictures what is to be left out by now.
API_AVAILABLE(macos(12.3))
static void filterAgain(SDScreen *s) {
	[SCShareableContent getShareableContentExcludingDesktopWindows:NO onScreenWindowsOnly:NO completionHandler:^(SCShareableContent *c, NSError *e) {
		if (!c) return;
		dispatch_async(s->q, ^{
			SCContentFilter *f = s->filter = filterFor(c, s->display, s->hides);
			[s->stream updateContentFilter:f completionHandler:^(NSError *e) {}];
			for (SDSmall *o in s->smalls) [o->stream updateContentFilter:filterFor(c, o->display, s->hides) completionHandler:^(NSError *e) {}];
		});
	}];
}

void sdCaptureHide(const uint32_t *hide, int hidden) {
	if (@available(macOS 12.3, *)) {
		SDScreen *s = current();
		if (!s) return;
		NSSet *hides = idSet(hide, hidden);
		dispatch_async(s->q, ^{ s->hides = hides; });
		filterAgain(s);
	}
}

#pragma mark microphone

@interface SDMic : NSObject {
@public
	AVAudioEngine *engine;
	AVAudioConverter *toPCM, *toOpus;
	AVAudioFormat *pcm;
	NSMutableData *fifo;
	dispatch_queue_t q;
	id changed;
}
@end

@implementation SDMic
- (NSString *)start {
	q = dispatch_queue_create("skydive.mic", DISPATCH_QUEUE_SERIAL);
	fifo = [NSMutableData data];
	engine = [AVAudioEngine new];
	AVAudioInputNode *in = engine.inputNode;
	pcm = [[AVAudioFormat alloc] initWithCommonFormat:AVAudioPCMFormatFloat32 sampleRate:48000 channels:1 interleaved:NO];
	AudioStreamBasicDescription d = {0};
	d.mSampleRate = 48000;
	d.mFormatID = kAudioFormatOpus;
	d.mFramesPerPacket = 960;
	d.mChannelsPerFrame = 1;
	AVAudioFormat *opus = [[AVAudioFormat alloc] initWithStreamDescription:&d];
	toOpus = [[AVAudioConverter alloc] initFromFormat:pcm toFormat:opus];
	if (!toOpus) return @"no Opus encoder";
	toOpus.bitRate = 32000;
	AVAudioFormat *f = [in outputFormatForBus:0];
	if (f.sampleRate == 0 || f.channelCount == 0) return @"no microphone";
	__weak SDMic *me = self;
	[in installTapOnBus:0 bufferSize:960 format:f block:^(AVAudioPCMBuffer *b, AVAudioTime *t) {
		SDMic *m = me;
		if (!m) return;
		double at = unixAt(CMClockMakeHostTimeFromSystemUnits(t.hostTime));
		dispatch_async(m->q, ^{ [m take:b at:at]; });
	}];
	NSError *e = nil;
	[engine prepare];
	if (![engine startAndReturnError:&e]) return e.localizedDescription ?: @"the microphone didn't start";
	changed = [NSNotificationCenter.defaultCenter addObserverForName:AVAudioEngineConfigurationChangeNotification object:engine queue:nil usingBlock:^(NSNotification *n) {
		sdGoFailed(1, "the microphone changed");
	}];
	return nil;
}

- (void)take:(AVAudioPCMBuffer *)b at:(double)at {
	if (!toPCM || ![toPCM.inputFormat isEqual:b.format]) {
		toPCM = [[AVAudioConverter alloc] initFromFormat:b.format toFormat:pcm];
		// the first channel alone: the others of a processed or many-channel
		// input aren't more of the voice
		if (b.format.channelCount > 1) toPCM.channelMap = @[ @0 ];
	}
	AVAudioFrameCount room = (AVAudioFrameCount)(b.frameLength * 48000 / b.format.sampleRate) + 64;
	AVAudioPCMBuffer *out = [[AVAudioPCMBuffer alloc] initWithPCMFormat:pcm frameCapacity:room];
	__block BOOL given = NO;
	NSError *e = nil;
	[toPCM convertToBuffer:out error:&e withInputFromBlock:^AVAudioBuffer *(AVAudioPacketCount n, AVAudioConverterInputStatus *s) {
		*s = given ? AVAudioConverterInputStatus_NoDataNow : AVAudioConverterInputStatus_HaveData;
		AVAudioBuffer *r = given ? nil : b;
		given = YES;
		return r;
	}];
	if (e || !out.frameLength) return;
	float rms = 0;
	vDSP_rmsqv(out.floatChannelData[0], 1, &rms, out.frameLength);
	sdGoLoud(rms);
	double head = at - fifo.length / 4 / 48000.0; // when the oldest sample held was heard
	[fifo appendBytes:out.floatChannelData[0] length:out.frameLength * 4];
	const NSUInteger packet = 960 * 4;
	while (fifo.length >= packet) {
		AVAudioPCMBuffer *in = [[AVAudioPCMBuffer alloc] initWithPCMFormat:pcm frameCapacity:960];
		in.frameLength = 960;
		memcpy(in.floatChannelData[0], fifo.bytes, packet);
		[fifo replaceBytesInRange:NSMakeRange(0, packet) withBytes:NULL length:0];
		AVAudioCompressedBuffer *c = [[AVAudioCompressedBuffer alloc] initWithFormat:toOpus.outputFormat packetCapacity:1 maximumPacketSize:1500];
		__block BOOL fed = NO;
		[toOpus convertToBuffer:c error:&e withInputFromBlock:^AVAudioBuffer *(AVAudioPacketCount n, AVAudioConverterInputStatus *s) {
			*s = fed ? AVAudioConverterInputStatus_NoDataNow : AVAudioConverterInputStatus_HaveData;
			AVAudioBuffer *r = fed ? nil : in;
			fed = YES;
			return r;
		}];
		if (c.byteLength) sdGoAudio(c.data, (int)c.byteLength, head);
		head += .02;
	}
}

- (void)stop {
	if (changed) [NSNotificationCenter.defaultCenter removeObserver:changed];
	[engine.inputNode removeTapOnBus:0];
	[engine stop];
	dispatch_sync(q, ^{});
}
@end

static SDMic *mic;

char *sdMicStart(void) {
	sdMicStop();
	SDMic *m = [SDMic new];
	NSString *why = nil;
	@try {
		why = [m start];
	} @catch (NSException *x) {
		why = x.reason;
	}
	if (why) return say(why);
	mic = m;
	return NULL;
}

void sdMicStop(void) {
	SDMic *m = mic;
	mic = nil;
	[m stop];
}

#pragma mark reading aloud

// voiceFor is the best voice there is for what text is written in.
static AVSpeechSynthesisVoice *voiceFor(NSString *text) {
	NSArray<NSString *> *own = NSLocale.preferredLanguages;
	NLLanguageRecognizer *r = [NLLanguageRecognizer new];
	NSMutableDictionary<NLLanguage, NSNumber *> *likely = [NSMutableDictionary dictionary];
	for (NSString *l in own) { // a few words are as likely one as another
		NSString *code = [l hasPrefix:@"zh-Hant"] || [l hasPrefix:@"zh-TW"] || [l hasPrefix:@"zh-HK"] ? @"zh-Hant"
			: [l hasPrefix:@"zh"] ? @"zh-Hans" : [l componentsSeparatedByString:@"-"].firstObject;
		likely[code] = @1;
	}
	r.languageHints = likely;
	[r processString:text];
	NSString *lang = r.dominantLanguage;
	if (!lang || [lang isEqualToString:NLLanguageUndetermined]) lang = own.firstObject ?: @"en-US";
	if ([lang isEqualToString:@"zh-Hans"]) lang = @"zh-CN";
	if ([lang isEqualToString:@"zh-Hant"]) lang = @"zh-TW";
	NSString *base = [lang componentsSeparatedByString:@"-"].firstObject;
	for (NSString *l in own) // en-GB for one who has that
		if (![base isEqualToString:@"zh"] && [[l componentsSeparatedByString:@"-"].firstObject isEqualToString:base]) {
			lang = l;
			break;
		}
	AVSpeechSynthesisVoice *best = [AVSpeechSynthesisVoice voiceWithLanguage:lang] ?: [AVSpeechSynthesisVoice voiceWithLanguage:base];
	for (AVSpeechSynthesisVoice *v in AVSpeechSynthesisVoice.speechVoices)
		if (best && [v.language isEqualToString:best.language] && v.quality > best.quality) best = v;
	return best;
}

// SDReader plays what the synthesizer makes itself, to know how loud it is.
@interface SDReader : NSObject {
@public
	int n;
	AVSpeechSynthesizer *synth;
	AVAudioEngine *engine;
	AVAudioPlayerNode *player;
	AVAudioFormat *format;
	dispatch_queue_t q; // all below, and the engine
	int waiting;        // pieces not played yet
	BOOL made, over;    // there are no more; it was told, or stopped
	id changed;
}
@end

@implementation SDReader
- (void)end { // on q
	if (over) return;
	over = YES;
	sdGoSpoken(n);
	[self quiet];
}

- (void)quiet {
	if (changed) [NSNotificationCenter.defaultCenter removeObserver:changed];
	changed = nil;
	if (!engine) return;
	[engine.mainMixerNode removeTapOnBus:0];
	[player stop];
	[engine stop];
	engine = nil;
}

- (BOOL)open:(AVAudioFormat *)f { // on q
	format = [[AVAudioFormat alloc] initWithCommonFormat:AVAudioPCMFormatFloat32 sampleRate:f.sampleRate channels:1 interleaved:NO];
	AVAudioEngine *e = [AVAudioEngine new];
	player = [AVAudioPlayerNode new];
	[e attachNode:player];
	[e connect:player to:e.mainMixerNode format:format];
	__weak SDReader *me = self;
	[e.mainMixerNode installTapOnBus:0 bufferSize:2048 format:nil block:^(AVAudioPCMBuffer *b, AVAudioTime *t) {
		if (!b.floatChannelData || !b.frameLength) return;
		float rms = 0;
		vDSP_rmsqv(b.floatChannelData[0], 1, &rms, b.frameLength);
		SDReader *r = me;
		if (r) dispatch_async(r->q, ^{ if (!r->over) sdGoPlayed(rms); });
	}];
	engine = e;
	NSError *why = nil;
	if (![e startAndReturnError:&why]) return NO;
	changed = [NSNotificationCenter.defaultCenter addObserverForName:AVAudioEngineConfigurationChangeNotification object:e queue:nil usingBlock:^(NSNotification *x) {
		SDReader *r = me;
		if (r) dispatch_async(r->q, ^{ [r end]; }); // the speakers are others
	}];
	[player play];
	return YES;
}

- (void)take:(AVAudioPCMBuffer *)b { // on q
	if (over) return;
	if (!b.frameLength) {
		made = YES;
		if (!waiting) [self end];
		return;
	}
	if (!engine && ![self open:b.format]) return [self end];
	AVAudioPCMBuffer *out = [[AVAudioPCMBuffer alloc] initWithPCMFormat:format frameCapacity:b.frameLength];
	out.frameLength = b.frameLength;
	float *to = out.floatChannelData[0];
	AVAudioFrameCount len = b.frameLength;
	NSUInteger step = b.stride;
	if (b.floatChannelData)
		for (AVAudioFrameCount i = 0; i < len; i++) to[i] = b.floatChannelData[0][i * step];
	else if (b.int16ChannelData)
		for (AVAudioFrameCount i = 0; i < len; i++) to[i] = b.int16ChannelData[0][i * step] / 32768.f;
	else if (b.int32ChannelData)
		for (AVAudioFrameCount i = 0; i < len; i++) to[i] = b.int32ChannelData[0][i * step] / 2147483648.f;
	else return;
	waiting++;
	__weak SDReader *me = self;
	[player scheduleBuffer:out atTime:nil options:0 completionCallbackType:AVAudioPlayerNodeCompletionDataPlayedBack completionHandler:^(AVAudioPlayerNodeCompletionCallbackType t) {
		SDReader *r = me;
		if (r) dispatch_async(r->q, ^{
			if (--r->waiting == 0 && r->made) [r end];
		});
	}];
}
@end

static SDReader *reader;

char *sdSpeak(int n, const char *text) {
	sdHush();
	@autoreleasepool {
		NSString *s = [NSString stringWithUTF8String:text];
		AVSpeechSynthesisVoice *v = voiceFor(s ?: @"");
		if (!s || !v) return say(@"no voice for it");
		SDReader *r = [SDReader new];
		r->n = n;
		r->q = dispatch_queue_create("skydive.reader", DISPATCH_QUEUE_SERIAL);
		reader = r;
		AVSpeechUtterance *u = [AVSpeechUtterance speechUtteranceWithString:s];
		u.voice = v;
		dispatch_async(dispatch_get_main_queue(), ^{
			r->synth = [AVSpeechSynthesizer new];
			__weak SDReader *me = r;
			[r->synth writeUtterance:u toBufferCallback:^(AVAudioBuffer *b) {
				SDReader *r = me;
				if (r && [b isKindOfClass:AVAudioPCMBuffer.class]) dispatch_async(r->q, ^{ [r take:(AVAudioPCMBuffer *)b]; });
			}];
		});
	}
	return NULL;
}

void sdHush(void) {
	SDReader *r = reader;
	reader = nil;
	if (!r) return;
	dispatch_sync(r->q, ^{
		r->over = YES;
		[r quiet];
	});
	dispatch_async(dispatch_get_main_queue(), ^{ [r->synth stopSpeakingAtBoundary:AVSpeechBoundaryImmediate]; });
}

#pragma mark the user's own input

static CFMachPortRef tap;
static CFRunLoopRef tapLoop;
static dispatch_semaphore_t tapGone; // its thread has ended

static CGEventRef tapped(CGEventTapProxy p, CGEventType type, CGEventRef e, void *ref) {
	if (type == kCGEventTapDisabledByTimeout || type == kCGEventTapDisabledByUserInput) {
		if (tap) CGEventTapEnable(tap, true);
		return e;
	}
	if (CGEventGetIntegerValueField(e, kCGEventSourceUserData) == kOurs) return e;
	CGPoint at = CGEventGetLocation(e);
	uint64_t flags = CGEventGetFlags(e);
	switch (type) {
	case kCGEventMouseMoved:
	case kCGEventLeftMouseDragged:
	case kCGEventRightMouseDragged:
	case kCGEventOtherMouseDragged: {
		// a nudged desk isn't the user taking over
		static double moved;
		static CGEventTimestamp since;
		CGEventTimestamp now = CGEventGetTimestamp(e);
		if (now - since > 150 * NSEC_PER_MSEC) { since = now; moved = 0; }
		moved += fabs(CGEventGetDoubleValueField(e, kCGMouseEventDeltaX)) + fabs(CGEventGetDoubleValueField(e, kCGMouseEventDeltaY));
		if (moved < 4) return e;
		sdGoUser(type == kCGEventMouseMoved ? 0 : 2, at.x, at.y, 0, flags);
		break;
	}
	case kCGEventScrollWheel: sdGoUser(1, at.x, at.y, 0, flags); break;
	case kCGEventKeyDown: sdGoUser(3, at.x, at.y, (int)CGEventGetIntegerValueField(e, kCGKeyboardEventKeycode), flags); break;
	case kCGEventLeftMouseUp:
	case kCGEventRightMouseUp:
	case kCGEventOtherMouseUp: sdGoUser(4, at.x, at.y, 0, flags); break;
	default: sdGoUser(2, at.x, at.y, 0, flags);
	}
	return e;
}

// While a password is typed, or Terminal's Secure Keyboard Entry is on, macOS
// keeps every key from the tap. Cmd+Shift+Period is a hot key then, which it
// still hears; only then, for a hot key is kept from the app in front, and
// the model's own press of it would count as the user's.
static EventHotKeyRef stopKey;
static dispatch_source_t secureWatch;

static OSStatus stopPressed(EventHandlerCallRef next, EventRef e, void *ref) {
	sdGoUser(3, 0, 0, kVK_ANSI_Period, kCGEventFlagMaskCommand | kCGEventFlagMaskShift);
	return noErr;
}

// on the main thread
static void stopKeySet(BOOL on) {
	if (on == (stopKey != NULL)) return;
	if (on) {
		static dispatch_once_t once;
		dispatch_once(&once, ^{
			EventTypeSpec pressed = {kEventClassKeyboard, kEventHotKeyPressed};
			InstallApplicationEventHandler(stopPressed, 1, &pressed, NULL, NULL);
		});
		RegisterEventHotKey(kVK_ANSI_Period, cmdKey | shiftKey, (EventHotKeyID){(OSType)kOurs, 1}, GetApplicationEventTarget(), 0, &stopKey);
	} else {
		UnregisterEventHotKey(stopKey);
		stopKey = NULL;
	}
}

static void watchSecure(BOOL on) {
	dispatch_async(dispatch_get_main_queue(), ^{
		if (secureWatch) dispatch_source_cancel(secureWatch);
		secureWatch = nil;
		if (!on) {
			stopKeySet(NO);
			return;
		}
		secureWatch = dispatch_source_create(DISPATCH_SOURCE_TYPE_TIMER, 0, 0, dispatch_get_main_queue());
		dispatch_source_set_timer(secureWatch, DISPATCH_TIME_NOW, NSEC_PER_SEC / 2, NSEC_PER_SEC / 10);
		dispatch_source_set_event_handler(secureWatch, ^{ stopKeySet(IsSecureEventInputEnabled()); });
		dispatch_resume(secureWatch);
	});
}

char *sdTapStart(void) {
	if (tap) return NULL;
	CGEventMask mask = CGEventMaskBit(kCGEventMouseMoved) | CGEventMaskBit(kCGEventLeftMouseDragged) | CGEventMaskBit(kCGEventRightMouseDragged) |
		CGEventMaskBit(kCGEventOtherMouseDragged) | CGEventMaskBit(kCGEventScrollWheel) | CGEventMaskBit(kCGEventKeyDown) |
		CGEventMaskBit(kCGEventLeftMouseDown) | CGEventMaskBit(kCGEventRightMouseDown) | CGEventMaskBit(kCGEventOtherMouseDown) |
		CGEventMaskBit(kCGEventLeftMouseUp) | CGEventMaskBit(kCGEventRightMouseUp) | CGEventMaskBit(kCGEventOtherMouseUp);
	CFMachPortRef t = CGEventTapCreate(kCGSessionEventTap, kCGTailAppendEventTap, kCGEventTapOptionListenOnly, mask, tapped, NULL);
	if (!t) return say(@"no leave to see the keyboard and mouse (Accessibility)");
	tap = t;
	dispatch_semaphore_t up = dispatch_semaphore_create(0), gone = dispatch_semaphore_create(0);
	tapGone = gone;
	NSThread *th = [[NSThread alloc] initWithBlock:^{
		CFRunLoopSourceRef src = CFMachPortCreateRunLoopSource(NULL, t, 0);
		// kept past its thread, whose loop ends by itself once the port is
		// invalid
		tapLoop = (CFRunLoopRef)CFRetain(CFRunLoopGetCurrent());
		CFRunLoopAddSource(tapLoop, src, kCFRunLoopCommonModes);
		CFRelease(src);
		dispatch_semaphore_signal(up);
		CFRunLoopRun();
		dispatch_semaphore_signal(gone);
	}];
	th.qualityOfService = NSQualityOfServiceUserInteractive;
	[th start];
	dispatch_semaphore_wait(up, DISPATCH_TIME_FOREVER);
	watchSecure(YES);
	return NULL;
}

void sdTapStop(void) {
	if (!tap) return;
	watchSecure(NO);
	CGEventTapEnable(tap, false);
	CFRunLoopStop(tapLoop);
	// tapped may be telling the engine of an event, which waits for nobody
	dispatch_semaphore_wait(tapGone, dispatch_time(DISPATCH_TIME_NOW, NSEC_PER_SEC));
	CFMachPortInvalidate(tap);
	CFRelease(tapLoop);
	CFRelease(tap);
	tapLoop = NULL;
	tap = NULL;
}

int sdOverWindow(double x, double y, const uint32_t *ids, int n) {
	if (!n) return 0;
	int over = 0;
	@autoreleasepool {
		const void *v[16];
		CFIndex c = 0;
		for (int i = 0; i < n && c < 16; i++) v[c++] = (const void *)(uintptr_t)ids[i];
		CFArrayRef want = CFArrayCreate(NULL, v, c, NULL);
		NSArray *info = CFBridgingRelease(CGWindowListCreateDescriptionFromArray(want));
		CFRelease(want);
		for (NSDictionary *w in info) {
			CGRect r;
			if ([w[(__bridge id)kCGWindowIsOnscreen] boolValue] && CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)w[(__bridge id)kCGWindowBounds], &r) &&
				CGRectContainsPoint(r, CGPointMake(x, y))) over = 1;
		}
	}
	return over;
}

// The window a click at x, y goes to, any app's, or 0. One that lets the
// mouse through is passed over, and so is what is transparent of one.
uint32_t sdWindowAt(double x, double y) {
	@autoreleasepool {
		CGFloat h = CGDisplayBounds(CGMainDisplayID()).size.height;
		NSInteger n = [NSWindow windowNumberAtPoint:NSMakePoint(x, h - y) belowWindowWithWindowNumber:0];
		return n > 0 ? (uint32_t)n : 0;
	}
}

#pragma mark pointer and keyboard

static CGEventSourceRef source(void) {
	static CGEventSourceRef s;
	static dispatch_once_t once;
	dispatch_once(&once, ^{
		s = CGEventSourceCreate(kCGEventSourceStateHIDSystemState);
		CGEventSourceSetUserData(s, kOurs);
		CGEventSourceSetLocalEventsSuppressionInterval(s, 0);
	});
	return s;
}

static void post(CGEventRef e) {
	if (!e) return;
	CGEventSetIntegerValueField(e, kCGEventSourceUserData, kOurs);
	CGEventPost(kCGHIDEventTap, e);
	CFRelease(e);
}

void sdCursor(double *x, double *y) {
	CGEventRef e = CGEventCreate(NULL);
	CGPoint p = CGEventGetLocation(e);
	CFRelease(e);
	*x = p.x;
	*y = p.y;
}

// type 0 moves, 1 presses, 2 lets go; button -1 is none, 0 left, 1 right,
// 2 middle
void sdMouse(int type, double x, double y, int button, int clicks, uint64_t flags) {
	static const CGEventType drag[3] = {kCGEventLeftMouseDragged, kCGEventRightMouseDragged, kCGEventOtherMouseDragged};
	static const CGEventType down[3] = {kCGEventLeftMouseDown, kCGEventRightMouseDown, kCGEventOtherMouseDown};
	static const CGEventType up[3] = {kCGEventLeftMouseUp, kCGEventRightMouseUp, kCGEventOtherMouseUp};
	int b = button < 0 ? 0 : button;
	CGEventType t = type == 1 ? down[b] : type == 2 ? up[b] : button < 0 ? kCGEventMouseMoved : drag[b];
	CGEventRef e = CGEventCreateMouseEvent(source(), t, CGPointMake(x, y), (CGMouseButton)b);
	if (!e) return;
	if (type == 0) {
		double cx, cy;
		sdCursor(&cx, &cy);
		CGEventSetIntegerValueField(e, kCGMouseEventDeltaX, (int64_t)(x - cx));
		CGEventSetIntegerValueField(e, kCGMouseEventDeltaY, (int64_t)(y - cy));
	} else {
		CGEventSetIntegerValueField(e, kCGMouseEventClickState, clicks);
	}
	CGEventSetFlags(e, flags);
	post(e);
}

void sdScroll(double dx, double dy, uint64_t flags) {
	// the wheel's sign is the other way round: up is positive
	CGEventRef e = CGEventCreateScrollWheelEvent(source(), kCGScrollEventUnitPixel, 2, (int32_t)lround(-dy), (int32_t)lround(-dx));
	if (!e) return;
	CGEventSetFlags(e, flags);
	post(e);
}

// s, of n, is the character the key gives, whatever the keyboard in use has
// there; n 0 leaves it to that
void sdKey(uint16_t code, int down, uint64_t flags, int modifier, const uint16_t *s, int n) {
	CGEventRef e = CGEventCreateKeyboardEvent(source(), code, down);
	if (!e) return;
	if (modifier) CGEventSetType(e, kCGEventFlagsChanged);
	if (n) CGEventKeyboardSetUnicodeString(e, n, s);
	CGEventSetFlags(e, flags | (modifier ? 0 : CGEventGetFlags(e) & (kCGEventFlagMaskNumericPad | kCGEventFlagMaskSecondaryFn)));
	post(e);
}

// What a process holds down stays down when it dies, and macOS doesn't say
// whose it is: a key the user is holding just then comes up too.
void sdLetGo(void) {
	double x, y;
	sdCursor(&x, &y);
	for (int b = 0; b < 3; b++)
		if (CGEventSourceButtonState(kCGEventSourceStateHIDSystemState, b)) sdMouse(2, x, y, b, 1, 0);
	for (int k = 0; k < 128; k++)
		if (k != kVK_CapsLock && CGEventSourceKeyState(kCGEventSourceStateHIDSystemState, k)) sdKey(k, 0, 0, k >= kVK_RightCommand && k <= kVK_Function, NULL, 0);
}

void sdType(const uint16_t *s, int n) {
	for (int down = 1; down >= 0; down--) {
		CGEventRef e = CGEventCreateKeyboardEvent(source(), 0, down);
		if (!e) return;
		CGEventSetFlags(e, 0);
		CGEventKeyboardSetUnicodeString(e, n, s);
		post(e);
	}
}

// the one character a key gives with those of Carbon's modifiers, 0 for none
static UniChar typed(const UCKeyboardLayout *l, uint16_t code, UInt32 mods) {
	UInt32 dead = 0;
	UniChar out[4];
	UniCharCount n = 0;
	OSStatus st = UCKeyTranslate(l, code, kUCKeyActionDown, mods >> 8, LMGetKbdType(), kUCKeyTranslateNoDeadKeysMask, &dead, 4, &n, out);
	return st == noErr && n == 1 ? out[0] : 0;
}

// whether a shortcut with Cmd reads the key as Q
static int cmdQ(const UCKeyboardLayout *l, uint16_t code) {
	UniChar bare = typed(l, code, cmdKey), shifted = typed(l, code, cmdKey | shiftKey);
	return bare == 'q' || bare == 'Q' || shifted == 'q' || shifted == 'Q';
}

int sdCmdQ(uint16_t code) {
	__block int is = 0;
	onMain(^{
		TISInputSourceRef src = TISCopyCurrentKeyboardLayoutInputSource();
		if (!src) return;
		CFDataRef data = TISGetInputSourceProperty(src, kTISPropertyUnicodeKeyLayoutData);
		if (data) is = cmdQ((const UCKeyboardLayout *)CFDataGetBytePtr(data), code);
		CFRelease(src);
	});
	return is;
}

// the key a character is on, and whether with Shift: without comes first
int sdKeyFor(uint32_t ch, int *shift) {
	__block int found = -1, with = 0;
	onMain(^{
		TISInputSourceRef src = TISCopyCurrentKeyboardLayoutInputSource();
		if (!src) return;
		CFDataRef data = TISGetInputSourceProperty(src, kTISPropertyUnicodeKeyLayoutData);
		if (data) {
			const UCKeyboardLayout *l = (const UCKeyboardLayout *)CFDataGetBytePtr(data);
			for (int i = 0; i < 256 && found < 0; i++) {
				uint16_t code = i % 128;
				if (code >= 65 && code <= 92 && code != 0) continue; // the keypad's
				if (ch && typed(l, code, i < 128 ? 0 : shiftKey) == ch) {
					found = code;
					with = i >= 128;
				}
			}
		}
		CFRelease(src);
	});
	*shift = with;
	return found;
}

// while text is typed no input method composes with it: the keyboard is
// the plain one, and the user's own is put back after; whether it was switched
int sdPlainKeyboard(int on) {
	static TISInputSourceRef was;
	__block int did = 0;
	onMain(^{
		if (on) {
			if (was) return;
			TISInputSourceRef now = TISCopyCurrentKeyboardInputSource();
			CFStringRef type = now ? TISGetInputSourceProperty(now, kTISPropertyInputSourceType) : NULL;
			if (!type || CFEqual(type, kTISTypeKeyboardLayout)) {
				if (now) CFRelease(now);
				return;
			}
			TISInputSourceRef plain = TISCopyCurrentASCIICapableKeyboardLayoutInputSource();
			if (plain && TISSelectInputSource(plain) == noErr) {
				was = now;
				did = 1;
			} else CFRelease(now);
			if (plain) CFRelease(plain);
		} else if (was) {
			TISSelectInputSource(was);
			CFRelease(was);
			was = NULL;
			did = 1;
		}
	});
	return did;
}

#pragma mark drawings

@interface SDClear : NSButton
@end
@implementation SDClear
- (BOOL)acceptsFirstMouse:(NSEvent *)e { return YES; }
- (void)press { sdGoClear(); }
@end

static NSWindow *sheet, *closer;
static CALayer *art; // the shapes, counted from the upper left

static NSWindow *plainWindow(NSRect r, BOOL clicks) {
	NSPanel *w = [[NSPanel alloc] initWithContentRect:r styleMask:NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel backing:NSBackingStoreBuffered defer:NO];
	w.opaque = NO;
	w.backgroundColor = NSColor.clearColor;
	w.hasShadow = NO;
	w.ignoresMouseEvents = !clicks;
	w.level = NSScreenSaverWindowLevel;
	w.hidesOnDeactivate = NO;
	w.releasedWhenClosed = NO;
	w.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces | NSWindowCollectionBehaviorFullScreenAuxiliary | NSWindowCollectionBehaviorStationary;
	return w;
}

static CGColorRef colour(NSArray *c) {
	if (![c isKindOfClass:NSArray.class] || c.count != 4) return NULL;
	return [NSColor colorWithSRGBRed:[c[0] doubleValue] green:[c[1] doubleValue] blue:[c[2] doubleValue] alpha:[c[3] doubleValue]].CGColor;
}

static NSAttributedString *words(NSString *text, NSString *name, CGFloat size, BOOL bold, NSColor *c) {
	NSFont *font = name.length ? [NSFont fontWithName:name size:size] : nil;
	if (!font) font = [NSFont systemFontOfSize:size weight:bold ? NSFontWeightBold : NSFontWeightMedium];
	return [[NSAttributedString alloc] initWithString:text ?: @"" attributes:@{NSFontAttributeName : font, NSForegroundColorAttributeName : c}];
}

static CGSize wordsSize(NSAttributedString *t, CGFloat wrap) {
	CGRect r = [t boundingRectWithSize:CGSizeMake(wrap > 0 ? wrap : 420, 20000) options:NSStringDrawingUsesLineFragmentOrigin];
	return CGSizeMake(ceil(r.size.width) + 2, ceil(r.size.height) + 2);
}

void sdTextSize(const char *text, const char *font, double size, int bold, double wrap, double *w, double *h) {
	@autoreleasepool {
		CGSize s = wordsSize(words(@(text), @(font), size, bold, NSColor.blackColor), wrap);
		*w = s.width;
		*h = s.height;
	}
}

static CALayer *layerFor(NSDictionary *s, CGRect *box, CGFloat scale) {
	NSString *kind = s[@"kind"];
	NSArray *pts = s[@"points"];
	if (![pts isKindOfClass:NSArray.class] || !pts.count) return nil;
	CGPoint (^at)(NSUInteger) = ^(NSUInteger i) { return CGPointMake([pts[i][0] doubleValue], [pts[i][1] doubleValue]); };
	CGPoint p = at(0);
	if ([kind isEqual:@"text"]) {
		CGFloat size = [s[@"size"] doubleValue] ?: 16;
		NSAttributedString *t = words(s[@"text"], s[@"font"], size, [s[@"bold"] boolValue], [NSColor colorWithCGColor:colour(s[@"stroke"]) ?: NSColor.redColor.CGColor]);
		CGSize r = wordsSize(t, [s[@"wrap"] doubleValue]);
		CATextLayer *l = [CATextLayer layer];
		l.string = t;
		l.wrapped = YES;
		l.contentsScale = scale;
		l.frame = CGRectMake(p.x + 8, p.y + 5, r.width, r.height);
		// words over any picture are read on a plain ground
		CALayer *back = [CALayer layer];
		back.frame = CGRectMake(p.x, p.y, l.frame.size.width + 16, l.frame.size.height + 10);
		if ([s[@"bare"] boolValue]) {
			l.frame = CGRectMake(p.x, p.y, l.frame.size.width, l.frame.size.height);
			// light words get a dark rim and dark ones a light one
			NSArray *c = s[@"stroke"];
			CGFloat light = .3 * [c[0] doubleValue] + .59 * [c[1] doubleValue] + .11 * [c[2] doubleValue];
			l.shadowColor = (light > .5 ? NSColor.blackColor : NSColor.whiteColor).CGColor;
			l.shadowOpacity = 1;
			l.shadowRadius = 1.5;
			l.shadowOffset = CGSizeZero;
			*box = CGRectInset(l.frame, -4, -4);
			return l;
		}
		back.backgroundColor = [NSColor colorWithWhite:.1 alpha:.82].CGColor;
		back.cornerRadius = 7;
		l.frame = CGRectOffset(l.frame, -p.x, -p.y);
		[back addSublayer:l];
		*box = back.frame;
		return back;
	}
	CGMutablePathRef path = CGPathCreateMutable();
	if ([kind isEqual:@"circle"] || [kind isEqual:@"arc"]) {
		CGFloat r = [s[@"radius"] doubleValue], a = [s[@"start"] doubleValue] * M_PI / 180, b = [s[@"end"] doubleValue] * M_PI / 180;
		if ([kind isEqual:@"circle"]) CGPathAddEllipseInRect(path, NULL, CGRectMake(p.x - r, p.y - r, 2 * r, 2 * r));
		else CGPathAddArc(path, NULL, p.x, p.y, r, a, b, b < a);
	} else if ([kind isEqual:@"rect"] || [kind isEqual:@"platter"]) {
		CGPoint q = at(1);
		CGRect r = CGRectStandardize(CGRectMake(p.x, p.y, q.x - p.x, q.y - p.y));
		CGFloat c = MIN([s[@"radius"] doubleValue], MIN(r.size.width, r.size.height) / 2);
		CGPathAddRoundedRect(path, NULL, r, c, c);
	} else {
		CGPathMoveToPoint(path, NULL, p.x, p.y);
		for (NSUInteger i = 1; i < pts.count; i++) CGPathAddLineToPoint(path, NULL, at(i).x, at(i).y);
		if (pts.count == 1) CGPathAddLineToPoint(path, NULL, p.x + .1, p.y);
	}
	CAShapeLayer *l = [CAShapeLayer layer];
	l.path = path;
	l.lineWidth = [s[@"width"] doubleValue] ?: 4;
	l.lineCap = kCALineCapRound;
	l.lineJoin = kCALineJoinRound;
	l.strokeColor = colour(s[@"stroke"]);
	l.fillColor = colour(s[@"fill"]);
	*box = CGPathGetBoundingBox(path);
	CGPathRelease(path);
	return l;
}

// sdDraw shows the shapes json lists over the display at x, y, and nothing
// for an empty list. The way to clear them is over their upper left corner.
void sdDraw(const char *json, double x, double y, double w, double h) {
	NSData *d = [NSData dataWithBytes:json length:strlen(json)];
	NSArray *shapes = [NSJSONSerialization JSONObjectWithData:d options:0 error:nil];
	dispatch_async(dispatch_get_main_queue(), ^{
		if (![shapes isKindOfClass:NSArray.class] || !shapes.count) {
			[sheet orderOut:nil];
			[closer orderOut:nil];
			return;
		}
		// AppKit counts up from the main display's lower left
		CGFloat top = NSMaxY(NSScreen.screens.firstObject.frame);
		NSRect r = NSMakeRect(x, top - y - h, w, h);
		BOOL first = !sheet;
		if (first) {
			sheet = plainWindow(r, NO);
			NSView *v = [NSView new];
			v.layer = [CALayer layer];
			v.wantsLayer = YES;
			sheet.contentView = v;
			// AppKit sets the view's own layer the way the view counts, so the
			// turn is a layer of ours
			art = [CALayer layer];
			art.geometryFlipped = YES;
			[v.layer addSublayer:art];
			closer = plainWindow(NSMakeRect(0, 0, 24, 24), YES);
			SDClear *b = [SDClear buttonWithImage:[NSImage imageWithSystemSymbolName:@"xmark.circle.fill" accessibilityDescription:@"Clear drawings"] target:nil action:@selector(press)];
			b.target = b;
			b.bordered = NO;
			b.imageScaling = NSImageScaleProportionallyUpOrDown;
			b.frame = NSMakeRect(0, 0, 24, 24);
			closer.contentView = b;
		}
		[sheet setFrame:r display:NO];
		[CATransaction begin];
		CATransaction.disableActions = YES;
		art.frame = CGRectMake(0, 0, w, h);
		art.sublayers = nil;
		CGRect all = CGRectNull;
		for (NSDictionary *s in shapes) {
			CGRect box = CGRectNull;
			CALayer *l = [s isKindOfClass:NSDictionary.class] ? layerFor(s, &box, sheet.backingScaleFactor) : nil;
			if (!l) continue;
			[art addSublayer:l];
			all = CGRectUnion(all, box);
		}
		[CATransaction commit];
		[sheet orderFrontRegardless];
		if (CGRectIsNull(all)) return;
		CGFloat cx = MAX(0, MIN(all.origin.x - 28, w - 24)), cy = MAX(0, MIN(all.origin.y - 28, h - 24));
		[closer setFrameOrigin:NSMakePoint(x + cx, top - y - cy - 24)];
		[closer orderFrontRegardless];
		if (!first) return;
		// a window that came after the pictures began is in them until told
		atomic_store(&inkID, (uint32_t)sheet.windowNumber);
		if (@available(macOS 12.3, *)) {
			SDScreen *s = current();
			if (s) filterAgain(s);
		}
	});
}
