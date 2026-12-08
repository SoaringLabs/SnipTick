#pragma once

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

typedef enum {
    SNPRedactionStyleMosaic = 0,
    SNPRedactionStyleSolid = 1,
} SNPRedactionStyle;

typedef enum {
    SNPRedactionOriginLocal = 0,
    SNPRedactionOriginCloud = 1,
    SNPRedactionOriginManual = 2,
} SNPRedactionOrigin;

typedef enum {
    SNPRedactionScanSourceLocal = 0,
    SNPRedactionScanSourceCloud = 1,
} SNPRedactionScanSource;

typedef struct {
    double left;
    double top;
    double right;
    double bottom;
    int origin;
} SNPRedactionRect;

typedef struct {
    int start;
    int length;
} SNPSensitiveUTF16Span;

void SNPRetainCGImage(uintptr_t imagePtr);
void SNPReleaseCGImage(uintptr_t imagePtr);
SNPRedactionRect *SNPCopyLocalRedactionRects(uintptr_t imagePtr, size_t *outCount, bool *outFailed);
void *SNPCopyCloudRedactionPNG(uintptr_t imagePtr, size_t *outLen);
void SNPDeliverRedactionResults(uint64_t sessionID, int source, const SNPRedactionRect *rects, size_t count, bool failed);

#ifdef __OBJC__
#import <AppKit/AppKit.h>
#import <CoreGraphics/CoreGraphics.h>

@interface SNPRedactionMark : NSObject <NSCopying>
@property (nonatomic, readonly) CGRect bounds; // Unit coordinates in [0, 1] with a top-left origin.
@property (nonatomic, readonly) SNPRedactionStyle style;
@property (nonatomic, readonly) SNPRedactionOrigin origin;
- (instancetype)initWithBounds:(CGRect)bounds
                         style:(SNPRedactionStyle)style
                        origin:(SNPRedactionOrigin)origin;
@end

BOOL SNPDrawRedactionMarks(CGContextRef context,
                           CGImageRef sourceImage,
                           CGColorSpaceRef sRGB,
                           CGSize imageSize,
                           NSArray<SNPRedactionMark *> *marks);

CGImageRef SNPCopyMosaicTileForNormalizedRect(CGImageRef sourceImage,
                                              CGRect normalizedBounds) CF_RETURNS_RETAINED;

CGRect SNPRedactionPixelAlignedBounds(CGImageRef sourceImage, CGRect normalizedBounds);

void SNPDrawRedactionPreview(CGContextRef context,
                             CGImageRef cachedMosaicTile,
                             CGRect viewRect,
                             SNPRedactionStyle style,
                             SNPRedactionOrigin origin,
                             CGFloat wipeProgress,
                             BOOL fadeOnly,
                             BOOL selected,
                             BOOL darkAppearance);

void SNPReceiveRedactionResultsOnMain(uint64_t sessionID,
                                      SNPRedactionScanSource source,
                                      NSArray<NSValue *> *normalizedRects,
                                      BOOL failed);
#endif
