#pragma once

#include <stddef.h>
#include <stdint.h>

// Shared sRGB accent tokens for MyGo widgets and the AppKit overlay.
#define SNP_ACCENT_LIGHT 0x5145CD
#define SNP_ACCENT_DARK 0xA5B4FC

typedef enum {
    SNPSelectionModeRegion,
    SNPSelectionModeWindow,
    SNPSelectionModeAutomatic,
} SNPSelectionMode;

void SNPPrepare(void);
char *SNPCopyLocalizedString(const char *english);
int SNPHasCaptureAccess(void);
void SNPRequestCaptureAccess(void);
void SNPOpenCaptureSettings(void);
void SNPBeginSelection(double eventTime, SNPSelectionMode mode, uintptr_t settingsHandle);
int SNPRegisterShortcut(unsigned key, unsigned modifiers);
void SNPRecordShortcut(uintptr_t window);
void SNPStopRecording(void);
int SNPPreviewHeightLimit(unsigned displayID, int maximum);
void SNPPlacePreview(uintptr_t window, unsigned displayID, int width, int height);
int SNPWriteClipboard(const void *bytes, int size);
int64_t SNPClipboardChangeCount(void);
int SNPWriteClipboardIfUnchanged(const void *bytes, int size, int64_t changeCount);
void *SNPCopyMarkedPNG(const void *bytes, size_t len, double left, double top, double right, double bottom,
                       double strokeRatio, uint32_t color, int *outLen);
void SNPPlayCaptureSound(void);
void *SNPCopyTestPNG(int kind, int width, int height, size_t *outLen);
void *SNPCopyTestThumbnailRGBA(int width, int height, int *outWidth, int *outHeight, size_t *outLen);
int SNPVerifyImageIODecodesPNG(const void *bytes, size_t len, int wantWidth, int wantHeight);
