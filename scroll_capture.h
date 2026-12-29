#pragma once

#include <stdint.h>

#ifdef __OBJC__
#import <AppKit/AppKit.h>

// Region is display-local, in points measured from the top left.
void SNPBeginScrollCapture(NSScreen *screen, CGRect region, CGSize pixels,
                           void (^completion)(CGImageRef image, BOOL annotate, NSError *error));
void SNPCancelScrollCapture(void);

typedef NS_ENUM(NSInteger, SNPScrollResult) {
    SNPScrollAdded,
    SNPScrollStill,
    SNPScrollLost,
    SNPScrollLimit,
    SNPScrollError,
};

// Confined to the stream's serial sample queue. No borrowed pixels survive append.
@interface SNPScrollStitcher : NSObject
@property (nonatomic, readonly) size_t height;
- (SNPScrollResult)appendBGRA:(const uint8_t *)pixels width:(size_t)width
                       height:(size_t)height stride:(size_t)stride;
// An independent, bounded thumbnail of the newest rows. The original
// remains writable on the sample queue until takeImage transfers ownership.
- (CGImageRef)copyPreviewWithWidth:(size_t)width maxHeight:(size_t)maxHeight CF_RETURNS_RETAINED;
@property (nonatomic, readonly) size_t maximumHeight;
- (CGImageRef)takeImage CF_RETURNS_RETAINED;
@end
#endif

#ifdef SNP_ENABLE_TEST_SUPPORT
int SNPTestScrollPresentation(void);
int SNPTestScrollStitch(const uint8_t *frames, int count, int width, int height, int stride,
                        int *heights, uint8_t *output, int capacity);
#endif
