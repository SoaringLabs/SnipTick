#pragma once

#include <stdint.h>

void SNPPrepare(void);
void SNPShowAbout(void);
int SNPHasCaptureAccess(void);
void SNPRequestCaptureAccess(void);
void SNPOpenCaptureSettings(void);
void SNPBeginSelection(double eventTime, int windowMode);
int SNPRegisterShortcut(unsigned key, unsigned modifiers);
void SNPRecordShortcut(uintptr_t window);
void SNPStopRecording(void);
int SNPPreviewHeightLimit(unsigned displayID, int maximum);
void SNPPlacePreview(uintptr_t window, unsigned displayID, int width, int height);
int SNPWriteClipboard(const void *bytes, int size);
void SNPPlayCaptureSound(void);
