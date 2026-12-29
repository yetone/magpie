//go:build darwin && cgo

#import <Foundation/Foundation.h>
#import <CoreGraphics/CoreGraphics.h>
#import <Vision/Vision.h>
#include <stdlib.h>
#include <string.h>

// unspaced says c starts a character of a script written without spaces
// between words, each a word of its own (imgmask.Words in Go is the same).
static BOOL unspaced(NSString *ch) {
    if (ch.length == 0) return NO;
    unichar c = [ch characterAtIndex:0];
    if (CFStringIsSurrogateHighCharacter(c) && ch.length > 1) {
        UTF32Char u = CFStringGetLongCharacterForSurrogatePair(c, [ch characterAtIndex:1]);
        return (u >= 0x20000 && u <= 0x3FFFF);
    }
    return (c >= 0x3040 && c <= 0x30FF) || (c >= 0x3400 && c <= 0x4DBF) || (c >= 0x4E00 && c <= 0x9FFF) ||
           (c >= 0xAC00 && c <= 0xD7AF) || (c >= 0x1100 && c <= 0x11FF) || (c >= 0x3130 && c <= 0x318F) ||
           (c >= 0xF900 && c <= 0xFAFF) || (c >= 0x31F0 && c <= 0x31FF) || (c >= 0xFF66 && c <= 0xFF9F);
}

static char *fail(char **err, NSString *msg) {
    if (err) *err = strdup(msg.UTF8String ?: "Vision failed");
    return NULL;
}

// magpieVisionRead reads the text in pix (premultiplied RGBA, w by h,
// stride bytes a row): JSON, a list of lines, each a list of words
// {t, s (a space before it), x, y, w, h (pixels from the top left), and
// l, m (from its line's first character to its last, along its top)}.
char *magpieVisionRead(const uint8_t *pix, int w, int h, int stride, char **err) {
    @autoreleasepool {
        CGColorSpaceRef cs = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
        // a copy: Vision may hold the image past this call, and pix is Go's
        CFDataRef bytes = CFDataCreate(NULL, pix, (CFIndex)stride * h);
        CGDataProviderRef dp = CGDataProviderCreateWithCFData(bytes);
        CFRelease(bytes);
        CGImageRef img = CGImageCreate(w, h, 8, 32, stride, cs, kCGImageAlphaPremultipliedLast | kCGBitmapByteOrderDefault, dp, NULL, false, kCGRenderingIntentDefault);
        CGDataProviderRelease(dp);
        CGColorSpaceRelease(cs);
        if (!img) return fail(err, @"the image couldn't be handed to Vision");

        VNRecognizeTextRequest *req = [[VNRecognizeTextRequest alloc] init];
        req.recognitionLevel = VNRequestTextRecognitionLevelAccurate;
        // a key, an address or a number is read as written, not as the
        // nearest word in a dictionary
        req.usesLanguageCorrection = NO;
        NSArray<NSString *> *want = @[@"en-US", @"zh-Hans"];
        NSError *e = nil;
        NSArray<NSString *> *have = [req supportedRecognitionLanguagesAndReturnError:&e];
        NSMutableArray<NSString *> *langs = [NSMutableArray array];
        for (NSString *l in want) if ([have containsObject:l]) [langs addObject:l];
        if (langs.count) req.recognitionLanguages = langs;
        req.minimumTextHeight = 0;

        VNImageRequestHandler *handler = [[VNImageRequestHandler alloc] initWithCGImage:img options:@{}];
        e = nil;
        BOOL ok = [handler performRequests:@[req] error:&e];
        CGImageRelease(img);
        if (!ok) return fail(err, e.localizedDescription ?: @"Vision failed");

        NSMutableArray *lines = [NSMutableArray array];
        for (VNRecognizedTextObservation *obs in req.results) {
            VNRecognizedText *t = [[obs topCandidates:1] firstObject];
            if (!t) continue;
            NSString *s = t.string;
            // the line's corners are those it has the way it is read, so its
            // top runs right to left in an image that is upside down
            double l = (obs.topRight.x - obs.topLeft.x) * w, m = (obs.topLeft.y - obs.topRight.y) * h;
            NSMutableArray *words = [NSMutableArray array];
            __block NSRange cur = NSMakeRange(NSNotFound, 0);
            __block BOOL space = NO, pendingSpace = NO;
            void (^flush)(void) = ^{
                if (cur.location == NSNotFound) return;
                NSError *be = nil;
                VNRectangleObservation *bo = [t boundingBoxForRange:cur error:&be];
                CGRect r = bo ? bo.boundingBox : obs.boundingBox;
                // normalized, from the bottom left
                double x = r.origin.x * w, y = (1.0 - r.origin.y - r.size.height) * h;
                [words addObject:@{@"t": [s substringWithRange:cur], @"s": @(space),
                                   @"x": @(x), @"y": @(y), @"w": @(r.size.width * w), @"h": @(r.size.height * h),
                                   @"l": @(l), @"m": @(m)}];
                cur = NSMakeRange(NSNotFound, 0);
                space = NO;
            };
            [s enumerateSubstringsInRange:NSMakeRange(0, s.length) options:NSStringEnumerationByComposedCharacterSequences
                               usingBlock:^(NSString *ch, NSRange r, NSRange er, BOOL *stop) {
                BOOL ws = [ch rangeOfCharacterFromSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]].location != NSNotFound;
                if (ws) {
                    flush();
                    pendingSpace = words.count > 0;
                    return;
                }
                if (unspaced(ch)) {
                    flush();
                    cur = r;
                    space = pendingSpace;
                    pendingSpace = NO;
                    flush();
                    return;
                }
                if (cur.location == NSNotFound) {
                    cur = r;
                    space = pendingSpace;
                    pendingSpace = NO;
                } else {
                    cur.length = NSMaxRange(r) - cur.location;
                }
            }];
            flush();
            if (words.count) [lines addObject:words];
        }
        NSData *json = [NSJSONSerialization dataWithJSONObject:lines options:0 error:&e];
        if (!json) return fail(err, e.localizedDescription ?: @"Vision's words couldn't be written");
        char *out = malloc(json.length + 1);
        memcpy(out, json.bytes, json.length);
        out[json.length] = 0;
        return out;
    }
}
