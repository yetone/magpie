#include <stdint.h>

typedef struct {
	uint32_t id;
	double x, y, w, h;
	int main;
	double pixels; // of its own to a point, 0 when sdCaptureInspect can't
	char name[128];
} sdDisplay;

void sdRunApp(void);
void sdStopApp(void);
void sdWatch(void);

// which: 0 screen recording, 1 accessibility, 2 microphone.
// 1 granted, 0 not, 2 not asked yet (the microphone only)
int sdPermission(int which, int ask);
int sdDisplays(sdDisplay *out, int max);

// a picture's shape: w by h, of which the side pixels at the right have each of
// the n displays small, the one that is on with a red line around it
typedef struct {
	uint32_t id;
	int x, y, w, h, on;
} sdThumb;
typedef struct {
	int w, h, side, n;
	sdThumb thumbs[16];
} sdShape;

char *sdCaptureStart(uint32_t display, sdShape shape, int fps, int bitrate, const uint32_t *hide, int hidden);
void sdCaptureStop(void);
void sdCaptureKeyframe(void);
void sdCaptureBitrate(int bitrate);
void sdCaptureHide(const uint32_t *hide, int hidden);
// the last picture as a JPEG, to be freed; NULL for none. at is when the
// screen was seen to be like that
void *sdCaptureStill(int *n, double *at);

// one picture of the display being taken, of that shape, by its own pixels: a whole
// one of H.264 (Annex B), to be freed; NULL for none, with why, to be freed too
void *sdCaptureInspect(sdShape shape, int *n, double *at, char **why);

// for the tests: a picture of that shape in BGRA, 4 * w * h bytes, made of a
// green screen and blue small ones, the last of which has none yet
int sdStripTried(sdShape shape, int bgra, uint8_t *out);

char *sdMicStart(void);
void sdMicStop(void);
// reads text aloud: sdGoPlayed says how loud it is as it goes out, sdGoSpoken
// that n is over, neither once sdHush has returned
char *sdSpeak(int n, const char *text);
void sdHush(void);

char *sdTapStart(void);
void sdTapStop(void);
void sdCursor(double *x, double *y);
void sdMouse(int type, double x, double y, int button, int clicks, uint64_t flags);
void sdScroll(double dx, double dy, uint64_t flags);
void sdKey(uint16_t code, int down, uint64_t flags, int modifier, const uint16_t *s, int n);
void sdType(const uint16_t *s, int n);
void sdLetGo(void);
int sdKeyFor(uint32_t ch, int *shift);
int sdCmdQ(uint16_t code);
int sdPlainKeyboard(int on);
int sdOverWindow(double x, double y, const uint32_t *ids, int n);
uint32_t sdWindowAt(double x, double y);

void sdTextSize(const char *text, const char *font, double size, int bold, double wrap, double *w, double *h);
void sdDraw(const char *json, double x, double y, double w, double h);
