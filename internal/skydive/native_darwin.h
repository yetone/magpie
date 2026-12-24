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

char *sdCaptureStart(uint32_t display, int w, int h, int fps, int bitrate, const uint32_t *hide, int hidden);
void sdCaptureStop(void);
void sdCaptureKeyframe(void);
void sdCaptureBitrate(int bitrate);
void sdCaptureHide(const uint32_t *hide, int hidden);
// the last picture as a JPEG, to be freed; NULL for none. at is when the
// screen was seen to be like that
void *sdCaptureStill(int *n, double *at);

// one picture of the display being taken, w by h, by its own pixels: a whole
// one of H.264 (Annex B), to be freed; NULL for none, with why, to be freed too
void *sdCaptureInspect(int w, int h, int *n, double *at, char **why);

char *sdMicStart(void);
void sdMicStop(void);

char *sdTapStart(void);
void sdTapStop(void);
void sdCursor(double *x, double *y);
void sdMouse(int type, double x, double y, int button, int clicks, uint64_t flags);
void sdScroll(double dx, double dy, uint64_t flags);
void sdKey(uint16_t code, int down, uint64_t flags, int modifier);
void sdType(const uint16_t *s, int n);
void sdLetGo(void);
int sdKeyFor(uint32_t ch, int *shift);
int sdCmdQ(uint16_t code);
void sdPlainKeyboard(int on);
int sdOverWindow(double x, double y, const uint32_t *ids, int n);

void sdTextSize(const char *text, const char *font, double size, int bold, double wrap, double *w, double *h);
void sdDraw(const char *json, double x, double y, double w, double h);
