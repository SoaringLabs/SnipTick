#pragma once

#import <AppKit/AppKit.h>
#import <Vision/Vision.h>

VNRecognizeTextRequest *SNPCreateBilingualTextRecognitionRequest(void);
NSString *SNPRecognizeScreenshotImage(CGImageRef image);
void SNPShowScreenshotTextWindow(CGImageRef image, NSScreen *screen);
