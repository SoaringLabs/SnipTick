#pragma once

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

// Shared sRGB accent tokens for MyGo widgets and the AppKit overlay.
#define SNP_ACCENT_LIGHT 0x5145CD
#define SNP_ACCENT_DARK 0xA5B4FC
#define SNP_MODIFIER_TAP_INTERVAL_MS 350

typedef enum {
    SNPSelectionModeRegion,
    SNPSelectionModeWindow,
    SNPSelectionModeAutomatic,
    SNPSelectionModeTranslate,
} SNPSelectionMode;

typedef enum {
    SNPClipboardSkipped,
    SNPClipboardCopied,
    SNPClipboardFailed,
} SNPClipboardResult;

typedef enum {
    SNPPreviewPositionBottomRight = 0,
    SNPPreviewPositionBottomLeft = 1,
    SNPPreviewPositionTopRight = 2,
    SNPPreviewPositionTopLeft = 3,
} SNPPreviewPosition;

void SNPPrepare(void);
char *SNPCopyLocalizedString(const char *english);
int SNPHasCaptureAccess(void);
void SNPRequestCaptureAccess(void);
void SNPOpenCaptureSettings(void);
void SNPBeginSelection(bool fromShortcut, SNPSelectionMode mode, uintptr_t settingsHandle, char copyKey);
int SNPRegisterShortcut(unsigned key, unsigned modifiers, bool doubleTap);
void SNPRecordShortcut(uintptr_t window, bool colorOnly, bool chordsOnly, bool translation);
void SNPStopRecording(void);
int SNPPreviewHeightLimit(unsigned displayID, int maximum);
void SNPPlacePreview(uintptr_t window, unsigned displayID, int width, int height, SNPPreviewPosition position);
unsigned SNPWindowDisplayID(uintptr_t handle);
int SNPCurrentTimeZoneOffsetSeconds(char *nameBuf, size_t nameBufSize);
int SNPShowLargePreview(const void *bytes, size_t size, unsigned displayID);
void SNPHideLargePreview(void);

typedef enum {
    SNPRecentActionIdle = 0,
    SNPRecentActionBusy = 1,
    SNPRecentActionSuccess = 2,
    SNPRecentActionError = 3,
} SNPRecentActionState;

typedef struct {
    const char *title;
    const char *specs;
    bool isLatest;
    bool canPrev;
    bool canNext;
    SNPRecentActionState copyState;
    const char *copyLabel;
    SNPRecentActionState saveState;
    const char *saveLabel;
    const char *toastText;
    bool toastError;
} SNPRecentLightboxState;

int SNPShowRecentLightbox(uintptr_t ownerWindow, const void *bytes, size_t size, const SNPRecentLightboxState *state);
void SNPUpdateRecentLightboxState(const SNPRecentLightboxState *state);
void SNPHideRecentLightbox(void);
SNPClipboardResult SNPWriteClipboard(const void *bytes, int size);
enum { SNPTextBilingual, SNPTextLatin, SNPTextAutomatic, SNPTextEnglish };
char *SNPCopyTranslationOCR(const void *bytes, size_t size, int mode, float *confidence, char **segments);
char *SNPCopyRecognizedRecentScreenshotText(const char *path, char **segments);
void *SNPCopyLocalRedactionRectsFromPNG(const void *bytes, size_t len, size_t *outCount, bool *outFailed);
void *SNPCopyOCRPNG(uintptr_t imagePtr, size_t *length);
long SNPScreenshotClipboardChangeCount(void);
SNPClipboardResult SNPWriteRecognizedScreenshotText(const char *text, long expectedChangeCount);
SNPClipboardResult SNPWriteTranslationText(const char *text, long expectedChangeCount);
void SNPOpenScreenshotInPreview(const char *path);
void SNPShareScreenshot(const char *path, uintptr_t handle, double x, double y, double width, double height);
void SNPPlayCaptureSound(void);
void SNPPlayPinSound(const void *bytes, size_t length, bool pinned);

#ifdef SNP_ENABLE_TEST_SUPPORT
typedef struct {
    uint32_t windowID;
    int layer;
    bool ownProcess;
} SNPWindowCatalogTestWindow;
uint32_t SNPTestFrontWindow(const SNPWindowCatalogTestWindow *windows, size_t count, uint32_t settingsID);

typedef struct {
    uint64_t timestamp;
    uint64_t flags;
    unsigned short key;
    bool interrupted;
    unsigned matchedModifier;
} SNPModifierTapTestEvent;
void SNPTestModifierTapEvents(SNPModifierTapTestEvent *events, size_t count);
bool SNPTestInputAgeInterruptsModifierTap(uint64_t startedAt, double now, double inputAge);

typedef struct {
    double left, top, right, bottom;
    double strokeFraction;
    uint32_t rgb;
    int shape;
} SNPMarkupTestOutline;
typedef struct {
    double left, top, right, bottom;
    int style;
} SNPRedactionTestMark;
typedef struct {
    const char *text;
    const char *fontFamily;
    double originX, originY;
    double fontSize;
    uint32_t rgb;
} SNPMarkupTestText;
void *SNPCopyMarkedPNG(const void *bytes, size_t len, const SNPMarkupTestOutline *outlines, size_t count, int *outLen);
void *SNPCopyComposedPNG(const void *bytes, size_t len,
                         const SNPMarkupTestOutline *outlines, size_t outlineCount,
                         const SNPRedactionTestMark *redactions, size_t redactionCount,
                         int *outLen);
void *SNPCopyComposedPNGWithText(const void *bytes, size_t len,
                                 double imageShortSide,
                                 const SNPMarkupTestOutline *outlines, size_t outlineCount,
                                 const SNPRedactionTestMark *redactions, size_t redactionCount,
                                 const SNPMarkupTestText *texts, size_t textCount,
                                 int *outLen);
void SNPTestMarkupToolbarOrigin(double screenW, double screenH,
                                double visibleX, double visibleY, double visibleW, double visibleH,
                                double selectionX, double selectionY, double selectionW, double selectionH,
                                double toolbarW, double toolbarH, double *outX, double *outY);
bool SNPTestFontPickerPlacement(double screenW, double screenH,
                                double selX, double selY, double selW, double selH,
                                double stripX, double stripY, double stripW, double stripH,
                                double anchorX, double anchorY, double anchorW, double anchorH,
                                double popupW, double popupH,
                                double *outX, double *outY, double *outW, double *outH);
int SNPTestTextMarkupInteractions(char *errBuf, size_t errBufSize);
int SNPTestMarkupRegionMove(char *errBuf, size_t errBufSize);
int SNPTestMarkupCompositionCOW(char *errBuf, size_t errBufSize);
bool SNPTestSizeBadgeFrame(double screenW, double screenH,
                           double visibleX, double visibleY, double visibleW, double visibleH,
                           double selectionX, double selectionY, double selectionW, double selectionH,
                           double badgeW, double badgeH,
                           double avoidX, double avoidY, double avoidW, double avoidH,
                           double *outX, double *outY, double *outW, double *outH, bool *outInside);
int SNPTestMarkupSizeBadge(char *errBuf, size_t errBufSize);
void *SNPCopyTestCloudPNGFromPNG(const void *bytes, size_t len, size_t *outLen);
void *SNPCopyTestPNG(int kind, int width, int height, size_t *outLen);
void *SNPCopyCustomTestPNG(const void *pixels, size_t pixelLen,
                           int width, int height, int bytesPerRow,
                           uint32_t bitmapInfo, int colorSpaceKind,
                           int cropX, int cropY, int cropW, int cropH,
                           bool allowImageIOFallback, size_t *outLen);
void *SNPCopyTestThumbnailRGBA(int width, int height, int *outWidth, int *outHeight, size_t *outLen);
int SNPVerifyImageIODecodesPNG(const void *bytes, size_t len, int wantWidth, int wantHeight);

typedef struct {
    uint64_t prePhysBytes;
    uint64_t peakPhysBytes;
    uint64_t postPhysBytes;
    uint64_t mallocMaxInUseBytes;
    uint64_t mallocAllocatedAfterBytes;
    uint64_t mallocInUseAfterBytes;
    uint64_t totalNanos;
    uint64_t minIterNanos;
    uint64_t maxIterNanos;
    size_t pngBytes;
    bool verified;
} SNPPNGBenchmarkResult;

bool SNPBenchmarkPNGEncode(int pattern, int width, int height, int iterations, bool withMarkupRect, SNPPNGBenchmarkResult *out);
int SNPTestColorPickerFormattingAndGeometry(char *errBuf, size_t errBufSize);
int SNPTestColorPickerSamplingSRGBAndPerformance(char *errBuf, size_t errBufSize);
int SNPTestColorPickerChromaticStyle(char *errBuf, size_t errBufSize);
int SNPTestColorPickerSelectionInteractions(char *errBuf, size_t errBufSize);
bool SNPTestViewerFileDrag(const char *path, const void *bytes, size_t count);
int SNPTestPinGeometry(void);
void SNPTestPreviewFrame(double areaX, double areaY, double areaW, double areaH,
                         int width, int height, SNPPreviewPosition position,
                         double *outX, double *outY, double *outW, double *outH);
#endif

int SNPSetTranslationShortcut(unsigned key, unsigned modifiers);
int SNPSetPinShortcut(unsigned key, unsigned modifiers);
bool SNPHasHiddenPins(void);
void SNPInterruptPinGestures(void);
void SNPRefitPins(void);
void SNPAttachPin(uintptr_t handle, unsigned display, SNPPreviewPosition corner, int sourceY,
                  uintptr_t sourceWindow, int imageWidth, int imageHeight, int stageHeight);
void SNPClosePin(uintptr_t handle);
void SNPDetachPin(uintptr_t handle);
void SNPReturnPin(uintptr_t handle, unsigned display, SNPPreviewPosition corner);
void SNPSetPinVisible(uintptr_t handle, bool visible, bool immediate);
void SNPResetPin(uintptr_t handle);
void *SNPPinPixels(const void *bytes, size_t length, int maxPixelSize, int *width, int *height);

char *SNPTranslationLanguage(const char *text);
void SNPConfigureTranslationWindow(uintptr_t handle, double padX, double padTop, double padBottom);
void SNPDetachTranslationWindow(uintptr_t handle);
void SNPTranslationPointer(double *x, double *y);
void SNPGetTranslationScreenVisibleFrame(unsigned displayID,
                                         double anchorX, double anchorY, double anchorW, double anchorH,
                                         double *outX, double *outY, double *outW, double *outH);
void SNPGetWindowScreenFrame(uintptr_t handle, double *outX, double *outY, double *outW, double *outH);
void SNPSetWindowScreenFrame(uintptr_t handle, double x, double y, double width, double height);
