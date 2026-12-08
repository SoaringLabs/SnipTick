#import "redaction.h"
#import "screenshot_text.h"
#include "native.h"
#include "_cgo_export.h"

#import <AppKit/AppKit.h>
#import <ImageIO/ImageIO.h>
#import <Vision/Vision.h>
#include <math.h>
#include <stdlib.h>
#include <string.h>

static const CGFloat SNPRedactionMaxCloudDimension = 1600.0;
static const uint32_t SNPRedactionSolidRGB = 0x181A20;

@implementation SNPRedactionMark

- (instancetype)initWithBounds:(CGRect)bounds
                         style:(SNPRedactionStyle)style
                        origin:(SNPRedactionOrigin)origin {
    self = [super init];
    if (!self) return nil;
    _bounds = bounds;
    _style = style;
    _origin = origin;
    return self;
}

- (id)copyWithZone:(NSZone *)zone {
    return [[SNPRedactionMark allocWithZone:zone] initWithBounds:_bounds style:_style origin:_origin];
}

@end

void SNPRetainCGImage(uintptr_t imagePtr) {
    if (!imagePtr) return;
    CGImageRetain((CGImageRef)(void *)imagePtr);
}

void SNPReleaseCGImage(uintptr_t imagePtr) {
    if (!imagePtr) return;
    CGImageRelease((CGImageRef)(void *)imagePtr);
}

static BOOL SNPRedactionRectIsValid(CGRect r) {
    return isfinite(r.origin.x) && isfinite(r.origin.y) &&
           isfinite(r.size.width) && isfinite(r.size.height) &&
           r.origin.x >= 0.0 && r.origin.y >= 0.0 &&
           r.size.width > 0.0 && r.size.height > 0.0 &&
           CGRectGetMaxX(r) <= 1.000001 && CGRectGetMaxY(r) <= 1.000001;
}

static CGRect SNPRedactionPixelRectTopLeft(CGRect normalizedBounds, CGSize imageSize) {
    CGFloat width = imageSize.width;
    CGFloat height = imageSize.height;
    CGFloat x0 = floor(CGRectGetMinX(normalizedBounds) * width);
    CGFloat x1 = ceil(CGRectGetMaxX(normalizedBounds) * width);
    CGFloat y0 = floor(CGRectGetMinY(normalizedBounds) * height);
    CGFloat y1 = ceil(CGRectGetMaxY(normalizedBounds) * height);

    x0 = MAX(0.0, MIN(width, x0));
    x1 = MAX(x0, MIN(width, x1));
    y0 = MAX(0.0, MIN(height, y0));
    y1 = MAX(y0, MIN(height, y1));
    return CGRectMake(x0, y0, x1 - x0, y1 - y0);
}

static CGImageRef SNPCopyMosaicTileForPixelRect(CGImageRef sourceImage, CGRect cropTopLeft) CF_RETURNS_RETAINED {
    if (!sourceImage) return NULL;
    CGFloat pw = CGRectGetWidth(cropTopLeft);
    CGFloat ph = CGRectGetHeight(cropTopLeft);
    if (!(pw > 0.0) || !(ph > 0.0)) return NULL;

    CGImageRef cropped = CGImageCreateWithImageInRect(sourceImage, cropTopLeft);
    if (!cropped) return NULL;

    CGFloat minDim = MIN(pw, ph);
    CGFloat block = MAX(8.0, MIN(24.0, round(minDim / 3.0)));
    if (minDim < 8.0) {
        block = MAX(2.0, minDim);
    }
    size_t cols = MAX((size_t)1, (size_t)ceil(pw / block));
    size_t rows = MAX((size_t)1, (size_t)ceil(ph / block));

    CGColorSpaceRef sRGB = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    CGColorSpaceRef space = CGImageGetColorSpace(sourceImage);
    if (!space || CGColorSpaceGetModel(space) != kCGColorSpaceModelRGB) {
        space = sRGB;
    }

    CGContextRef tileCtx = CGBitmapContextCreate(NULL, cols, rows, 8, cols * 4, space,
        (CGBitmapInfo)(kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big));
    if (sRGB) CGColorSpaceRelease(sRGB);
    if (!tileCtx) {
        CGImageRelease(cropped);
        return NULL;
    }

    CGContextSetBlendMode(tileCtx, kCGBlendModeCopy);
    CGContextSetInterpolationQuality(tileCtx, kCGInterpolationMedium);
    CGContextDrawImage(tileCtx, CGRectMake(0.0, 0.0, (CGFloat)cols, (CGFloat)rows), cropped);
    CGImageRelease(cropped);

    CGImageRef tile = CGBitmapContextCreateImage(tileCtx);
    CGContextRelease(tileCtx);
    return tile;
}

CGImageRef SNPCopyMosaicTileForNormalizedRect(CGImageRef sourceImage, CGRect normalizedBounds) {
    if (!sourceImage || !SNPRedactionRectIsValid(normalizedBounds)) return NULL;
    CGSize imageSize = CGSizeMake((CGFloat)CGImageGetWidth(sourceImage), (CGFloat)CGImageGetHeight(sourceImage));
    if (!(imageSize.width > 0.0) || !(imageSize.height > 0.0)) return NULL;
    CGRect cropTopLeft = SNPRedactionPixelRectTopLeft(normalizedBounds, imageSize);
    return SNPCopyMosaicTileForPixelRect(sourceImage, cropTopLeft);
}

CGRect SNPRedactionPixelAlignedBounds(CGImageRef sourceImage, CGRect normalizedBounds) {
    if (!sourceImage) return normalizedBounds;
    CGSize size = CGSizeMake(CGImageGetWidth(sourceImage), CGImageGetHeight(sourceImage));
    if (size.width <= 0.0 || size.height <= 0.0) return normalizedBounds;
    CGRect pixels = SNPRedactionPixelRectTopLeft(normalizedBounds, size);
    return CGRectMake(pixels.origin.x / size.width, pixels.origin.y / size.height,
                      pixels.size.width / size.width, pixels.size.height / size.height);
}

BOOL SNPDrawRedactionMarks(CGContextRef context,
                           CGImageRef sourceImage,
                           CGColorSpaceRef sRGB,
                           CGSize imageSize,
                           NSArray<SNPRedactionMark *> *marks) {
    if (!context || !sRGB || !(imageSize.width > 0.0) || !(imageSize.height > 0.0)) return NO;
    if (marks.count == 0) return YES;

    CGFloat solidComponents[] = {
        ((SNPRedactionSolidRGB >> 16) & 255) / 255.0,
        ((SNPRedactionSolidRGB >> 8) & 255) / 255.0,
        (SNPRedactionSolidRGB & 255) / 255.0,
        1.0,
    };
    CGColorRef solidColor = CGColorCreate(sRGB, solidComponents);
    if (!solidColor) return NO;

    BOOL ok = YES;
    for (SNPRedactionMark *mark in marks) {
        if (!SNPRedactionRectIsValid(mark.bounds)) {
            ok = NO;
            break;
        }
        CGRect cropTopLeft = SNPRedactionPixelRectTopLeft(mark.bounds, imageSize);
        if (CGRectIsEmpty(cropTopLeft)) {
            ok = NO;
            break;
        }
        // Unflipped CGBitmapContext uses bottom-left origin.
        CGRect drawBottomLeft = CGRectMake(
            CGRectGetMinX(cropTopLeft),
            imageSize.height - CGRectGetMaxY(cropTopLeft),
            CGRectGetWidth(cropTopLeft),
            CGRectGetHeight(cropTopLeft)
        );

        if (mark.style == SNPRedactionStyleSolid) {
            CGContextSaveGState(context);
            CGContextSetBlendMode(context, kCGBlendModeCopy);
            CGContextSetFillColorWithColor(context, solidColor);
            CGContextFillRect(context, drawBottomLeft);
            CGContextRestoreGState(context);
        } else {
            CGImageRef tile = SNPCopyMosaicTileForPixelRect(sourceImage, cropTopLeft);
            if (!tile) {
                ok = NO;
                break;
            }
            CGContextSaveGState(context);
            CGContextSetBlendMode(context, kCGBlendModeCopy);
            CGContextSetInterpolationQuality(context, kCGInterpolationNone);
            CGContextDrawImage(context, drawBottomLeft, tile);
            CGContextRestoreGState(context);
            CGImageRelease(tile);
        }
    }

    CGColorRelease(solidColor);
    return ok;
}

static void SNPDrawFallbackMosaicPreview(CGContextRef context, CGRect rect) {
    CGContextSaveGState(context);
    CGContextClipToRect(context, rect);
    [[NSColor colorWithSRGBRed:0.78 green:0.80 blue:0.85 alpha:1.0] setFill];
    CGContextFillRect(context, rect);
    const CGFloat cell = 8.0;
    NSColor *darkCell = [NSColor colorWithSRGBRed:0.56 green:0.59 blue:0.66 alpha:0.65];
    NSColor *lightCell = [NSColor colorWithSRGBRed:0.92 green:0.94 blue:0.97 alpha:0.55];
    CGFloat minX = CGRectGetMinX(rect), maxX = CGRectGetMaxX(rect);
    CGFloat minY = CGRectGetMinY(rect), maxY = CGRectGetMaxY(rect);
    NSInteger row = 0;
    for (CGFloat y = minY; y < maxY; y += cell, row++) {
        NSInteger col = 0;
        for (CGFloat x = minX; x < maxX; x += cell, col++) {
            [((row + col) % 2 == 0 ? darkCell : lightCell) setFill];
            CGContextFillRect(context, CGRectMake(x, y, cell, cell));
        }
    }
    CGContextRestoreGState(context);
}

void SNPDrawRedactionPreview(CGContextRef context,
                             CGImageRef cachedMosaicTile,
                             CGRect viewRect,
                             SNPRedactionStyle style,
                             SNPRedactionOrigin origin,
                             CGFloat wipeProgress,
                             BOOL fadeOnly,
                             BOOL selected,
                             BOOL darkAppearance) {
    if (!context || CGRectIsEmpty(viewRect)) return;
    CGFloat progress = MAX(0.0, MIN(1.0, wipeProgress));
    if (progress <= 0.0) return;

    CGContextSaveGState(context);

    CGRect activeRect = viewRect;
    if (fadeOnly) {
        CGContextSetAlpha(context, progress);
    } else if (progress < 1.0) {
        activeRect = CGRectMake(CGRectGetMinX(viewRect),
                                CGRectGetMinY(viewRect),
                                CGRectGetWidth(viewRect) * progress,
                                CGRectGetHeight(viewRect));
        CGContextClipToRect(context, activeRect);
    }

    if (style == SNPRedactionStyleSolid) {
        NSColor *solid = [NSColor colorWithSRGBRed:((SNPRedactionSolidRGB >> 16) & 255) / 255.0
                                             green:((SNPRedactionSolidRGB >> 8) & 255) / 255.0
                                              blue:(SNPRedactionSolidRGB & 255) / 255.0
                                             alpha:1.0];
        CGContextSetFillColorWithColor(context, solid.CGColor);
        CGContextFillRect(context, viewRect);
    } else if (cachedMosaicTile) {
        // SNPMarkupCanvasView is flipped (top-left origin); unflip locally so
        // CGContextDrawImage renders the mosaic tile right-side-up.
        CGContextSaveGState(context);
        if (!fadeOnly || progress >= 1.0) CGContextSetBlendMode(context, kCGBlendModeCopy);
        CGContextTranslateCTM(context, 0.0, CGRectGetMinY(viewRect) + CGRectGetMaxY(viewRect));
        CGContextScaleCTM(context, 1.0, -1.0);
        CGContextSetInterpolationQuality(context, kCGInterpolationNone);
        CGContextDrawImage(context, viewRect, cachedMosaicTile);
        CGContextRestoreGState(context);
    } else {
        SNPDrawFallbackMosaicPreview(context, viewRect);
    }

    // Subtle leading light sheen during the left-to-right auto wipe.
    if (!fadeOnly && progress < 1.0) {
        CGFloat sheenWidth = MIN(14.0, CGRectGetWidth(activeRect));
        if (sheenWidth > 1.0) {
            CGFloat sheenX = CGRectGetMaxX(activeRect) - sheenWidth;
            uint32_t accentRGB = darkAppearance ? SNP_ACCENT_DARK : SNP_ACCENT_LIGHT;
            CGFloat ar = ((accentRGB >> 16) & 255) / 255.0;
            CGFloat ag = ((accentRGB >> 8) & 255) / 255.0;
            CGFloat ab = (accentRGB & 255) / 255.0;
            NSColor *sheen = [NSColor colorWithSRGBRed:ar green:ag blue:ab alpha:0.32 * (1.0 - progress * 0.6)];
            CGContextSetFillColorWithColor(context, sheen.CGColor);
            CGContextFillRect(context, CGRectMake(sheenX, CGRectGetMinY(viewRect), sheenWidth, CGRectGetHeight(viewRect)));
        }
    }

    // Subtle inset hairline so masks remain discoverable against matching backgrounds.
    NSColor *subtleBorder;
    if (origin == SNPRedactionOriginCloud) {
        uint32_t accentRGB = darkAppearance ? SNP_ACCENT_DARK : SNP_ACCENT_LIGHT;
        subtleBorder = [NSColor colorWithSRGBRed:((accentRGB >> 16) & 255) / 255.0
                                           green:((accentRGB >> 8) & 255) / 255.0
                                            blue:(accentRGB & 255) / 255.0
                                           alpha:0.32];
    } else {
        subtleBorder = darkAppearance
            ? [NSColor colorWithWhite:1.0 alpha:0.18]
            : [NSColor colorWithWhite:0.0 alpha:0.16];
    }
    CGContextSetStrokeColorWithColor(context, subtleBorder.CGColor);
    CGContextSetLineWidth(context, 1.0);
    CGContextStrokeRect(context, CGRectInset(viewRect, 0.5, 0.5));

    CGContextRestoreGState(context);

    // Selection ring and resize handles (drawn unclipped outside wipe clip).
    if (selected) {
        uint32_t accentRGB = darkAppearance ? SNP_ACCENT_DARK : SNP_ACCENT_LIGHT;
        NSColor *accent = [NSColor colorWithSRGBRed:((accentRGB >> 16) & 255) / 255.0
                                              green:((accentRGB >> 8) & 255) / 255.0
                                               blue:(accentRGB & 255) / 255.0
                                              alpha:1.0];
        CGContextSaveGState(context);
        CGContextSetStrokeColorWithColor(context, [NSColor colorWithWhite:1.0 alpha:0.9].CGColor);
        CGContextSetLineWidth(context, 2.5);
        CGContextStrokeRect(context, CGRectInset(viewRect, -0.5, -0.5));

        CGContextSetStrokeColorWithColor(context, accent.CGColor);
        CGContextSetLineWidth(context, 1.5);
        CGContextStrokeRect(context, CGRectInset(viewRect, -0.5, -0.5));

        CGFloat minX = CGRectGetMinX(viewRect), midX = CGRectGetMidX(viewRect), maxX = CGRectGetMaxX(viewRect);
        CGFloat minY = CGRectGetMinY(viewRect), midY = CGRectGetMidY(viewRect), maxY = CGRectGetMaxY(viewRect);
        CGPoint handles[8] = {
            CGPointMake(minX, minY), CGPointMake(midX, minY), CGPointMake(maxX, minY),
            CGPointMake(minX, midY),                          CGPointMake(maxX, midY),
            CGPointMake(minX, maxY), CGPointMake(midX, maxY), CGPointMake(maxX, maxY),
        };
        const CGFloat handleSize = 6.0;
        for (int i = 0; i < 8; i++) {
            CGRect hr = CGRectMake(handles[i].x - handleSize * 0.5,
                                   handles[i].y - handleSize * 0.5,
                                   handleSize, handleSize);
            CGContextSetFillColorWithColor(context, NSColor.whiteColor.CGColor);
            CGContextFillRect(context, hr);
            CGContextSetStrokeColorWithColor(context, accent.CGColor);
            CGContextSetLineWidth(context, 1.25);
            CGContextStrokeRect(context, hr);
        }
        CGContextRestoreGState(context);
    }
}

static VNRecognizedTextObservation *SNPValueToRightOfLabel(
    VNRecognizedTextObservation *label, NSArray<VNRecognizedTextObservation *> *observations) {
    CGRect labelBox = label.boundingBox;
    VNRecognizedTextObservation *closest = nil;
    CGFloat nearestGap = 0.65;
    for (VNRecognizedTextObservation *candidate in observations) {
        CGRect valueBox = candidate.boundingBox;
        CGFloat gap = CGRectGetMinX(valueBox) - CGRectGetMaxX(labelBox);
        CGFloat rowTolerance = 0.45 * MAX(CGRectGetHeight(labelBox), CGRectGetHeight(valueBox));
        if (gap < 0 || gap >= nearestGap ||
            fabs(CGRectGetMidY(valueBox) - CGRectGetMidY(labelBox)) > rowTolerance) {
            continue;
        }
        nearestGap = gap;
        closest = candidate;
    }
    return closest;
}

SNPRedactionRect *SNPCopyLocalRedactionRects(uintptr_t imagePtr, size_t *outCount, bool *outFailed) {
    if (outCount) *outCount = 0;
    if (outFailed) *outFailed = false;
    CGImageRef image = (CGImageRef)(void *)imagePtr;
    if (!image || CGImageGetWidth(image) == 0 || CGImageGetHeight(image) == 0) {
        if (outFailed) *outFailed = true;
        return NULL;
    }

    @autoreleasepool {
        VNRecognizeTextRequest *request = SNPCreateBilingualTextRecognitionRequest();
        VNImageRequestHandler *handler = [[VNImageRequestHandler alloc] initWithCGImage:image options:@{}];
        NSError *error = nil;
        if (![handler performRequests:@[request] error:&error]) {
            NSLog(@"Local redaction OCR failed: %@", error.localizedDescription);
            if (outFailed) *outFailed = true;
            return NULL;
        }

        size_t cap = 16;
        size_t count = 0;
        SNPRedactionRect *results = malloc(sizeof(SNPRedactionRect) * cap);
        if (!results) {
            if (outFailed) *outFailed = true;
            return NULL;
        }

        NSArray<VNRecognizedTextObservation *> *observations = request.results;
        for (VNRecognizedTextObservation *obs in observations) {
            VNRecognizedText *top = [obs topCandidates:1].firstObject;
            NSString *text = top.string;
            if (text.length == 0) continue;

            VNRecognizedTextObservation *valueObservation = nil;
            int fieldKind = SNPSensitiveFieldKind((char *)text.UTF8String);
            if (fieldKind != 0) {
                valueObservation = SNPValueToRightOfLabel(obs, observations);
                VNRecognizedText *right = [valueObservation topCandidates:1].firstObject;
                if (right.string.length > 0 && SNPIsSensitiveFieldValue(fieldKind, (char *)right.string.UTF8String)) {
                    top = right;
                    text = right.string;
                } else {
                    valueObservation = nil;
                }
            }

            size_t spanCount = 0;
            SNPSensitiveUTF16Span fieldSpan = {0, (int)text.length};
            SNPSensitiveUTF16Span *allocatedSpans = NULL;
            const SNPSensitiveUTF16Span *spans = NULL;
            if (valueObservation) {
                spanCount = 1;
                spans = &fieldSpan;
            } else {
                allocatedSpans = SNPFindSensitiveUTF16Spans((char *)text.UTF8String, &spanCount);
                spans = allocatedSpans;
            }

            for (size_t i = 0; i < spanCount; i++) {
                NSInteger start = spans[i].start;
                NSInteger length = spans[i].length;
                if (start < 0 || length <= 0 || (NSUInteger)(start + length) > text.length) continue;

                NSRange range = NSMakeRange((NSUInteger)start, (NSUInteger)length);
                NSError *boxErr = nil;
                VNRectangleObservation *boxObs = [top boundingBoxForRange:range error:&boxErr];
                CGRect visionBox = (boxObs && !CGRectIsEmpty(boxObs.boundingBox))
                    ? boxObs.boundingBox : (valueObservation ?: obs).boundingBox;
                if (CGRectIsEmpty(visionBox)) continue;

                // Vision normalized coordinates have bottom-left origin; convert to top-left [0, 1].
                double left = visionBox.origin.x;
                double right = visionBox.origin.x + visionBox.size.width;
                double topY = 1.0 - (visionBox.origin.y + visionBox.size.height);
                double bottomY = 1.0 - visionBox.origin.y;

                // Small safety margin so glyph ascenders/descenders and edges are completely covered.
                double h = bottomY - topY;
                double padX = fmax(0.003, fmin(0.012, h * 0.18));
                double padY = fmax(0.0025, fmin(0.010, h * 0.16));
                left = fmax(0.0, fmin(1.0, left - padX));
                right = fmax(0.0, fmin(1.0, right + padX));
                topY = fmax(0.0, fmin(1.0, topY - padY));
                bottomY = fmax(0.0, fmin(1.0, bottomY + padY));
                if (!(right > left) || !(bottomY > topY)) continue;

                if (count == cap) {
                    size_t nextCap = cap * 2;
                    SNPRedactionRect *grown = realloc(results, sizeof(SNPRedactionRect) * nextCap);
                    if (!grown) {
                        free(allocatedSpans);
                        free(results);
                        if (outFailed) *outFailed = true;
                        return NULL;
                    }
                    results = grown;
                    cap = nextCap;
                }
                results[count++] = (SNPRedactionRect){
                    .left = left,
                    .top = topY,
                    .right = right,
                    .bottom = bottomY,
                    .origin = SNPRedactionOriginLocal,
                };
            }
            free(allocatedSpans);
        }

        if (count == 0) {
            free(results);
            return NULL;
        }
        if (outCount) *outCount = count;
        return results;
    }
}

void *SNPCopyCloudRedactionPNG(uintptr_t imagePtr, size_t *outLen) {
    if (outLen) *outLen = 0;
    CGImageRef image = (CGImageRef)(void *)imagePtr;
    if (!image) return NULL;

    @autoreleasepool {
        size_t width = CGImageGetWidth(image);
        size_t height = CGImageGetHeight(image);
        if (width == 0 || height == 0) return NULL;

        CGImageRef encodeSource = CGImageRetain(image);
        size_t longest = MAX(width, height);
        if ((CGFloat)longest > SNPRedactionMaxCloudDimension) {
            double scale = SNPRedactionMaxCloudDimension / (double)longest;
            size_t dstW = MAX((size_t)1, (size_t)llround(width * scale));
            size_t dstH = MAX((size_t)1, (size_t)llround(height * scale));
            CGColorSpaceRef sRGB = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
            CGContextRef ctx = CGBitmapContextCreate(NULL, dstW, dstH, 8, dstW * 4, sRGB,
                (CGBitmapInfo)(kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big));
            if (sRGB) CGColorSpaceRelease(sRGB);
            if (ctx) {
                CGContextSetInterpolationQuality(ctx, kCGInterpolationMedium);
                CGContextSetBlendMode(ctx, kCGBlendModeCopy);
                CGContextDrawImage(ctx, CGRectMake(0, 0, (CGFloat)dstW, (CGFloat)dstH), image);
                CGImageRef scaled = CGBitmapContextCreateImage(ctx);
                CGContextRelease(ctx);
                if (scaled) {
                    CGImageRelease(encodeSource);
                    encodeSource = scaled;
                }
            }
        }

        NSMutableData *data = [NSMutableData data];
        CGImageDestinationRef writer = CGImageDestinationCreateWithData(
            (__bridge CFMutableDataRef)data, CFSTR("public.png"), 1, NULL);
        BOOL ok = NO;
        if (writer) {
            CGImageDestinationAddImage(writer, encodeSource, NULL);
            ok = CGImageDestinationFinalize(writer);
            CFRelease(writer);
        }
        CGImageRelease(encodeSource);
        if (!ok || data.length == 0) return NULL;

        void *copy = malloc(data.length);
        if (!copy) return NULL;
        memcpy(copy, data.bytes, data.length);
        if (outLen) *outLen = data.length;
        return copy;
    }
}

void SNPDeliverRedactionResults(uint64_t sessionID, int source, const SNPRedactionRect *rects, size_t count, bool failed) {
    @autoreleasepool {
        NSMutableArray<NSValue *> *values = [NSMutableArray arrayWithCapacity:count];
        for (size_t i = 0; i < count; i++) {
            CGRect r = CGRectMake(rects[i].left,
                                  rects[i].top,
                                  rects[i].right - rects[i].left,
                                  rects[i].bottom - rects[i].top);
            if (SNPRedactionRectIsValid(r)) {
                [values addObject:[NSValue valueWithRect:r]];
            }
        }
        NSArray<NSValue *> *snapshot = [values copy];
        dispatch_async(dispatch_get_main_queue(), ^{
            SNPReceiveRedactionResultsOnMain(sessionID, (SNPRedactionScanSource)source, snapshot, failed ? YES : NO);
        });
    }
}
