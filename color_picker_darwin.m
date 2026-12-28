#import "color_picker.h"
#import <QuartzCore/QuartzCore.h>
#include <math.h>
#include <string.h>
#include "_cgo_export.h"

const NSInteger SNPColorLoupeCols = 11;
const NSInteger SNPColorLoupeRows = 8;
const NSInteger SNPColorLoupeCenterCol = 5;
const NSInteger SNPColorLoupeCenterRow = 4;
const CGFloat SNPColorLoupeCellPoints = 12.0;
const CGFloat SNPColorLoupeWidth = 148.0;
const CGFloat SNPColorLoupeHeight = 152.0;
const CGFloat SNPColorLoupeOffset = 18.0;

static const CGFloat SNPColorLoupePadding = 6.0;
static const CGFloat SNPColorLoupeCornerRadius = 12.0;
static const CGFloat SNPColorLoupeGridWidth = 132.0;  // 11 * 12
static const CGFloat SNPColorLoupeGridHeight = 96.0;  // 8 * 12
static const CGFloat SNPColorLoupeEdgeFlipMargin = 10.0;
static const CGFloat SNPColorLoupeClampMargin = 8.0;

static NSString *SNPColorLocalized(NSString *english) {
    return [NSBundle.mainBundle localizedStringForKey:english value:english table:nil];
}

static CGColorSpaceRef SNPSharedSRGBColorSpace(void) {
    static CGColorSpaceRef space = NULL;
    static dispatch_once_t once;
    dispatch_once(&once, ^{
        space = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    });
    return space;
}

static NSColor *SNPSRGBColor(CGFloat r, CGFloat g, CGFloat b, CGFloat a) {
    return [NSColor colorWithSRGBRed:r / 255.0 green:g / 255.0 blue:b / 255.0 alpha:a];
}

CGColorRef SNPColorCreateSRGBCGColor(SNPColorRGBA rgba) {
    const CGFloat comps[4] = {rgba.r, rgba.g, rgba.b, rgba.a};
    return CGColorCreate(SNPSharedSRGBColorSpace(), comps);
}

NSColor *SNPColorNSColorFromRGBA(SNPColorRGBA rgba) {
    return [NSColor colorWithSRGBRed:rgba.r green:rgba.g blue:rgba.b alpha:rgba.a];
}

static CGFloat SNPLinearizeSRGBChannel(CGFloat c) {
    CGFloat clamped = fmax(0.0, fmin(1.0, c));
    return (clamped <= 0.04045) ? (clamped / 12.92) : pow((clamped + 0.055) / 1.055, 2.4);
}

CGFloat SNPColorRelativeLuminance(CGFloat r, CGFloat g, CGFloat b) {
    return 0.2126 * SNPLinearizeSRGBChannel(r) +
           0.7152 * SNPLinearizeSRGBChannel(g) +
           0.0722 * SNPLinearizeSRGBChannel(b);
}

CGFloat SNPColorContrastRatio(CGFloat l1, CGFloat l2) {
    CGFloat hi = fmax(l1, l2);
    CGFloat lo = fmin(l1, l2);
    return (hi + 0.05) / (lo + 0.05);
}

static void SNPHSLToSRGB(double hDeg, double s01, double l01, CGFloat *outR, CGFloat *outG, CGFloat *outB) {
    double h = fmod(hDeg, 360.0);
    if (h < 0.0) h += 360.0;
    double s = fmax(0.0, fmin(1.0, s01));
    double l = fmax(0.0, fmin(1.0, l01));

    double c = (1.0 - fabs(2.0 * l - 1.0)) * s;
    double x = c * (1.0 - fabs(fmod(h / 60.0, 2.0) - 1.0));
    double m = l - c * 0.5;
    double r1 = 0.0, g1 = 0.0, b1 = 0.0;
    if (h < 60.0)       { r1 = c; g1 = x; b1 = 0.0; }
    else if (h < 120.0) { r1 = x; g1 = c; b1 = 0.0; }
    else if (h < 180.0) { r1 = 0.0; g1 = c; b1 = x; }
    else if (h < 240.0) { r1 = 0.0; g1 = x; b1 = c; }
    else if (h < 300.0) { r1 = x; g1 = 0.0; b1 = c; }
    else                { r1 = c; g1 = 0.0; b1 = x; }

    if (outR) *outR = (CGFloat)fmax(0.0, fmin(1.0, r1 + m));
    if (outG) *outG = (CGFloat)fmax(0.0, fmin(1.0, g1 + m));
    if (outB) *outB = (CGFloat)fmax(0.0, fmin(1.0, b1 + m));
}

static SNPColorRGBA SNPEnsureInkContrast(double hDeg, double s01, double startL01,
                                         CGFloat surfaceLum, CGFloat minContrast) {
    double l = startL01;
    CGFloat r = 0.0, g = 0.0, b = 0.0;
    SNPHSLToSRGB(hDeg, s01, l, &r, &g, &b);
    while (SNPColorContrastRatio(surfaceLum, SNPColorRelativeLuminance(r, g, b)) < minContrast && l > 0.08) {
        l = fmax(0.08, l - 0.015);
        SNPHSLToSRGB(hDeg, s01, l, &r, &g, &b);
    }
    if (SNPColorContrastRatio(surfaceLum, SNPColorRelativeLuminance(r, g, b)) < minContrast) {
        return (SNPColorRGBA){21.0 / 255.0, 23.0 / 255.0, 34.0 / 255.0, 1.0};
    }
    return (SNPColorRGBA){r, g, b, 1.0};
}

SNPColorChromaticStyle SNPComputeColorChromaticStyle(SNPColorRGB rgb, BOOL highContrast) {
    double rn = rgb.r / 255.0;
    double gn = rgb.g / 255.0;
    double bn = rgb.b / 255.0;
    double maxVal = fmax(rn, fmax(gn, bn));
    double minVal = fmin(rn, fmin(gn, bn));
    double chroma = maxVal - minVal;
    double l = (maxVal + minVal) * 0.5;
    double s = 0.0;
    double h = 0.0;

    if (chroma > 0.0) {
        s = (l > 0.5) ? (chroma / (2.0 - maxVal - minVal)) : (chroma / (maxVal + minVal));
        if (maxVal == rn) {
            h = (gn - bn) / chroma + (gn < bn ? 6.0 : 0.0);
        } else if (maxVal == gn) {
            h = (bn - rn) / chroma + 2.0;
        } else {
            h = (rn - gn) / chroma + 4.0;
        }
        h *= 60.0;
    }

    // Catch pure white, near-white (#F4F5F8 where HSL s inflates despite tiny chroma), and pale cream.
    BOOL isNeutralLight = (l > 0.85) && (s < 0.14 || chroma < 0.12);
    BOOL isAchromatic = (s < 0.14 || chroma < 0.10);

    SNPColorChromaticStyle style;
    memset(&style, 0, sizeof(style));
    style.isNeutralLight = isNeutralLight;
    style.tintEnd = (SNPColorRGBA){1.0, 1.0, 1.0, 0.16};

    if (isNeutralLight) {
        style.tintHi = (SNPColorRGBA){148.0 / 255.0, 163.0 / 255.0, 184.0 / 255.0, 0.16};
        style.tintLo = (SNPColorRGBA){148.0 / 255.0, 163.0 / 255.0, 184.0 / 255.0, 0.05};
        style.border = (SNPColorRGBA){100.0 / 255.0, 116.0 / 255.0, 139.0 / 255.0, highContrast ? 0.58 : 0.30};
        style.glow   = (SNPColorRGBA){15.0 / 255.0,  23.0 / 255.0,  42.0 / 255.0,  0.18};
    } else {
        CGFloat hiAlpha = (l > 0.72) ? 0.24 : ((l < 0.12) ? 0.15 : 0.18);
        CGFloat loAlpha = (l > 0.72) ? 0.09 : ((l < 0.12) ? 0.05 : 0.06);
        CGFloat borderAlpha = (l > 0.72) ? 0.44 : 0.34;
        if (highContrast) borderAlpha = fmin(0.76, borderAlpha + 0.24);

        style.tintHi = (SNPColorRGBA){(CGFloat)rn, (CGFloat)gn, (CGFloat)bn, hiAlpha};
        style.tintLo = (SNPColorRGBA){(CGFloat)rn, (CGFloat)gn, (CGFloat)bn, loAlpha};

        CGFloat borderR = (CGFloat)rn, borderG = (CGFloat)gn, borderB = (CGFloat)bn;
        CGFloat glowR = (CGFloat)rn, glowG = (CGFloat)gn, glowB = (CGFloat)bn;
        CGFloat sampleLum = SNPColorRelativeLuminance((CGFloat)rn, (CGFloat)gn, (CGFloat)bn);
        if (sampleLum > 0.48) {
            // Preserve hue while deepening luminous colors (e.g. yellow/cyan/lime/pastel) by actual sRGB luminance
            // so border & shadow stay crisp on pure white backgrounds.
            double sat = fmax(s, 0.48);
            double borderL = l;
            while (SNPColorRelativeLuminance(borderR, borderG, borderB) > 0.42 && borderL > 0.14) {
                borderL = fmax(0.14, borderL - 0.02);
                SNPHSLToSRGB(h, sat, borderL, &borderR, &borderG, &borderB);
            }
            double glowL = borderL;
            glowR = borderR; glowG = borderG; glowB = borderB;
            while (SNPColorRelativeLuminance(glowR, glowG, glowB) > 0.36 && glowL > 0.14) {
                glowL = fmax(0.14, glowL - 0.02);
                SNPHSLToSRGB(h, sat, glowL, &glowR, &glowG, &glowB);
            }
        }
        style.border = (SNPColorRGBA){borderR, borderG, borderB, borderAlpha};
        style.glow   = (SNPColorRGBA){glowR, glowG, glowB, 0.28};
    }

    // Worst-case frosted surface behind bottom/right text: soft white frost (0.85) + tintLo over pure black desktop.
    CGFloat baseR = 0.85 * (252.0 / 255.0);
    CGFloat baseG = 0.85 * (253.0 / 255.0);
    CGFloat baseB = 0.85 * (255.0 / 255.0);
    CGFloat surfR = style.tintLo.r * style.tintLo.a + baseR * (1.0 - style.tintLo.a);
    CGFloat surfG = style.tintLo.g * style.tintLo.a + baseG * (1.0 - style.tintLo.a);
    CGFloat surfB = style.tintLo.b * style.tintLo.a + baseB * (1.0 - style.tintLo.a);
    CGFloat worstSurfaceLum = SNPColorRelativeLuminance(surfR, surfG, surfB);

    CGFloat minAccentContrast = highContrast ? 7.0 : 4.8;
    CGFloat minCheckContrast  = highContrast ? 7.0 : 4.6;

    if (isNeutralLight || isAchromatic) {
        // Brand indigo (#5145CD -> h=245, s=0.58, l=0.54) guarded for AA contrast; avoids red tint on gray/black.
        SNPColorRGBA brand = {81.0 / 255.0, 69.0 / 255.0, 205.0 / 255.0, 1.0};
        if (SNPColorContrastRatio(worstSurfaceLum, SNPColorRelativeLuminance(brand.r, brand.g, brand.b)) >= minAccentContrast) {
            style.accentInk = brand;
        } else {
            style.accentInk = SNPEnsureInkContrast(245.0, 0.58, 0.48, worstSurfaceLum, minAccentContrast);
        }
    } else {
        double accentL = fmin(36.0, fmax(24.0, round(l * 100.0 * 0.62))) / 100.0;
        double accentS = fmin(82.0, fmax(48.0, round(s * 100.0))) / 100.0;
        style.accentInk = SNPEnsureInkContrast(round(h), accentS, accentL, worstSurfaceLum, minAccentContrast);
    }

    // Success checkmark: vivid emerald anchored at #0E8A5F (h=159, s=0.82), contrast-guarded over frosted tint.
    style.checkInk = SNPEnsureInkContrast(159.0, 0.82, 0.30, worstSurfaceLum, minCheckContrast);
    return style;
}

CGPathRef SNPCreateAnimatableRoundedRectPath(CGRect rect, CGFloat radius) {
    CGMutablePathRef path = CGPathCreateMutable();
    CGFloat w = CGRectGetWidth(rect);
    CGFloat h = CGRectGetHeight(rect);
    if (w <= 0.0 || h <= 0.0) return path;
    CGFloat r = fmax(0.0, fmin(radius, fmin(w, h) * 0.5));
    const CGFloat k = 0.5522847498307936;
    CGFloat c = r * k;
    CGFloat minX = CGRectGetMinX(rect);
    CGFloat maxX = CGRectGetMaxX(rect);
    CGFloat minY = CGRectGetMinY(rect);
    CGFloat maxY = CGRectGetMaxY(rect);

    CGPathMoveToPoint(path, NULL, minX + r, minY);
    CGPathAddLineToPoint(path, NULL, maxX - r, minY);
    CGPathAddCurveToPoint(path, NULL, maxX - r + c, minY, maxX, minY + r - c, maxX, minY + r);
    CGPathAddLineToPoint(path, NULL, maxX, maxY - r);
    CGPathAddCurveToPoint(path, NULL, maxX, maxY - r + c, maxX - r + c, maxY, maxX - r, maxY);
    CGPathAddLineToPoint(path, NULL, minX + r, maxY);
    CGPathAddCurveToPoint(path, NULL, minX + r - c, maxY, minX, maxY - r + c, minX, maxY - r);
    CGPathAddLineToPoint(path, NULL, minX, minY + r);
    CGPathAddCurveToPoint(path, NULL, minX, minY + r - c, minX + r - c, minY, minX + r, minY);
    CGPathCloseSubpath(path);
    return path;
}

SNPColorFormat SNPColorFormatNext(SNPColorFormat format, BOOL reverse) {
    NSInteger count = 3;
    NSInteger current = (NSInteger)format;
    if (current < 0 || current >= count) current = 0;
    NSInteger next = reverse ? (current + count - 1) % count : (current + 1) % count;
    return (SNPColorFormat)next;
}

void SNPColorRGBToHSL(SNPColorRGB rgb, int *outH, int *outS, int *outL) {
    double rn = rgb.r / 255.0;
    double gn = rgb.g / 255.0;
    double bn = rgb.b / 255.0;
    double maxVal = fmax(rn, fmax(gn, bn));
    double minVal = fmin(rn, fmin(gn, bn));
    double h = 0.0;
    double s = 0.0;
    double l = (maxVal + minVal) * 0.5;

    if (maxVal != minVal) {
        double d = maxVal - minVal;
        s = (l > 0.5) ? (d / (2.0 - maxVal - minVal)) : (d / (maxVal + minVal));
        if (maxVal == rn) {
            h = (gn - bn) / d + (gn < bn ? 6.0 : 0.0);
        } else if (maxVal == gn) {
            h = (bn - rn) / d + 2.0;
        } else {
            h = (rn - gn) / d + 4.0;
        }
        h *= 60.0;
    }

    int hInt = (int)llround(h);
    if (hInt >= 360 || hInt < 0) hInt = ((hInt % 360) + 360) % 360;
    int sInt = (int)llround(s * 100.0);
    int lInt = (int)llround(l * 100.0);
    if (sInt < 0) sInt = 0;
    if (sInt > 100) sInt = 100;
    if (lInt < 0) lInt = 0;
    if (lInt > 100) lInt = 100;

    if (outH) *outH = hInt;
    if (outS) *outS = sInt;
    if (outL) *outL = lInt;
}

NSString *SNPColorFormatString(SNPColorRGB rgb, SNPColorFormat format) {
    switch (format) {
        case SNPColorFormatRGB:
            return [NSString stringWithFormat:@"rgb(%u, %u, %u)", rgb.r, rgb.g, rgb.b];
        case SNPColorFormatHSL: {
            int h = 0, s = 0, l = 0;
            SNPColorRGBToHSL(rgb, &h, &s, &l);
            return [NSString stringWithFormat:@"hsl(%d, %d%%, %d%%)", h, s, l];
        }
        case SNPColorFormatHEX:
        default:
            return [NSString stringWithFormat:@"#%02X%02X%02X", rgb.r, rgb.g, rgb.b];
    }
}

CGPoint SNPColorPixelPointForViewPoint(CGPoint viewPoint, CGSize viewSize, CGSize pixelSize) {
    if (!(viewSize.width > 0.0 && viewSize.height > 0.0 &&
          pixelSize.width > 0.0 && pixelSize.height > 0.0 &&
          isfinite(viewPoint.x) && isfinite(viewPoint.y))) {
        return CGPointZero;
    }
    CGFloat clampedX = MAX(0.0, MIN(viewSize.width, viewPoint.x));
    CGFloat clampedY = MAX(0.0, MIN(viewSize.height, viewPoint.y));
    CGFloat scaleX = pixelSize.width / viewSize.width;
    CGFloat scaleY = pixelSize.height / viewSize.height;
    NSInteger px = (NSInteger)floor(clampedX * scaleX);
    NSInteger py = (NSInteger)floor(clampedY * scaleY);
    NSInteger maxX = MAX(0, (NSInteger)llround(pixelSize.width) - 1);
    NSInteger maxY = MAX(0, (NSInteger)llround(pixelSize.height) - 1);
    px = MAX(0, MIN(maxX, px));
    py = MAX(0, MIN(maxY, py));
    return CGPointMake((CGFloat)px, (CGFloat)py);
}

CGRect SNPComputeColorLoupeFrame(CGRect bounds, CGPoint cursorPoint, CGSize loupeSize) {
    if (CGRectIsEmpty(bounds) || loupeSize.width <= 0.0 || loupeSize.height <= 0.0) {
        return CGRectZero;
    }

    CGFloat minX = CGRectGetMinX(bounds);
    CGFloat maxX = CGRectGetMaxX(bounds);
    CGFloat minY = CGRectGetMinY(bounds);
    CGFloat maxY = CGRectGetMaxY(bounds);

    CGFloat left = cursorPoint.x + SNPColorLoupeOffset;
    CGFloat top = cursorPoint.y + SNPColorLoupeOffset;

    if (left + loupeSize.width > maxX - SNPColorLoupeEdgeFlipMargin) {
        left = cursorPoint.x - loupeSize.width - SNPColorLoupeOffset;
    }
    if (top + loupeSize.height > maxY - SNPColorLoupeEdgeFlipMargin) {
        top = cursorPoint.y - loupeSize.height - SNPColorLoupeOffset;
    }

    CGFloat clampMinX = minX + SNPColorLoupeClampMargin;
    CGFloat clampMaxX = MAX(clampMinX, maxX - loupeSize.width - SNPColorLoupeClampMargin);
    CGFloat clampMinY = minY + SNPColorLoupeClampMargin;
    CGFloat clampMaxY = MAX(clampMinY, maxY - loupeSize.height - SNPColorLoupeClampMargin);

    left = MAX(clampMinX, MIN(clampMaxX, left));
    top = MAX(clampMinY, MIN(clampMaxY, top));
    return CGRectMake(round(left), round(top), loupeSize.width, loupeSize.height);
}

NSCursor *SNPColorCrosshairCursor(void) {
    static NSCursor *cursor = nil;
    static dispatch_once_t once;
    dispatch_once(&once, ^{
        NSImage *image = [NSImage imageWithSize:NSMakeSize(24.0, 24.0) flipped:YES drawingHandler:^BOOL(NSRect dstRect) {
            (void)dstRect;
            NSBezierPath *arms = [NSBezierPath bezierPath];
            arms.lineCapStyle = NSLineCapStyleRound;
            [arms moveToPoint:NSMakePoint(12.0, 2.0)];
            [arms lineToPoint:NSMakePoint(12.0, 8.5)];
            [arms moveToPoint:NSMakePoint(12.0, 15.5)];
            [arms lineToPoint:NSMakePoint(12.0, 22.0)];
            [arms moveToPoint:NSMakePoint(2.0, 12.0)];
            [arms lineToPoint:NSMakePoint(8.5, 12.0)];
            [arms moveToPoint:NSMakePoint(15.5, 12.0)];
            [arms lineToPoint:NSMakePoint(22.0, 12.0)];

            [SNPSRGBColor(17, 24, 39, 1.0) setStroke];
            arms.lineWidth = 2.8;
            [arms stroke];

            [NSColor.whiteColor setStroke];
            arms.lineWidth = 1.4;
            [arms stroke];

            NSBezierPath *dot = [NSBezierPath bezierPathWithOvalInRect:NSMakeRect(9.8, 9.8, 4.4, 4.4)];
            [NSColor.whiteColor setFill];
            [dot fill];
            [SNPSRGBColor(17, 24, 39, 1.0) setStroke];
            dot.lineWidth = 1.0;
            [dot stroke];
            return YES;
        }];
        cursor = [[NSCursor alloc] initWithImage:image hotSpot:NSMakePoint(12.0, 12.0)];
    });
    return cursor ?: NSCursor.crosshairCursor;
}

#ifdef SNP_ENABLE_TEST_SUPPORT
static SNPColorClipboardTestSink _Nullable colorClipboardTestSink = nil;
void SNPColorPickerSetClipboardTestSink(SNPColorClipboardTestSink _Nullable sink) {
    colorClipboardTestSink = [sink copy];
}
#endif

BOOL SNPWriteColorTextToClipboard(NSString *text) {
    if (text.length == 0) return NO;
#ifdef SNP_ENABLE_TEST_SUPPORT
    if (colorClipboardTestSink) {
        return colorClipboardTestSink(text);
    }
#endif
    NSPasteboardItem *item = [[NSPasteboardItem alloc] init];
    if (![item setString:text forType:NSPasteboardTypeString]) return NO;
    NSPasteboard *board = NSPasteboard.generalPasteboard;
    if (SNPDeviceSyncCanSend((void *)text.UTF8String, [text lengthOfBytesUsingEncoding:NSUTF8StringEncoding], false)) {
        [board prepareForNewContentsWithOptions:NSPasteboardContentsCurrentHostOnly];
    } else {
        [board clearContents];
    }
    BOOL written = [board writeObjects:@[item]];
    if (written && text.UTF8String) {
        SNPColorCopiedToClipboard((char *)text.UTF8String);
    }
    return written;
}

@implementation SNPColorPickerSampler {
    CGImageRef _frozenImage;
    CGSize _pixelSize;
    uint8_t _patchRGBA[11 * 8 * 4];
    CGContextRef _patchContext;
    BOOL _hasLastSample;
    NSInteger _lastPx;
    NSInteger _lastPy;
    SNPColorRGB _lastCenterRGB;
}

- (instancetype)init {
    self = [super init];
    if (!self) return nil;
    _patchContext = CGBitmapContextCreate(
        _patchRGBA,
        (size_t)SNPColorLoupeCols,
        (size_t)SNPColorLoupeRows,
        8,
        (size_t)(SNPColorLoupeCols * 4),
        SNPSharedSRGBColorSpace(),
        (CGBitmapInfo)kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big
    );
    if (_patchContext) {
        CGContextSetInterpolationQuality(_patchContext, kCGInterpolationNone);
        CGContextSetBlendMode(_patchContext, kCGBlendModeCopy);
    }
    return self;
}

- (void)dealloc {
    if (_frozenImage) CGImageRelease(_frozenImage);
    if (_patchContext) CGContextRelease(_patchContext);
}

- (CGSize)pixelSize {
    return _pixelSize;
}

- (BOOL)hasImage {
    return _frozenImage != NULL && _pixelSize.width > 0.0 && _pixelSize.height > 0.0;
}

- (void)setFrozenImage:(nullable CGImageRef)image {
    if (_frozenImage == image) return;
    if (_frozenImage) {
        CGImageRelease(_frozenImage);
        _frozenImage = NULL;
    }
    _hasLastSample = NO;
    if (image) {
        size_t w = CGImageGetWidth(image);
        size_t h = CGImageGetHeight(image);
        if (w > 0 && h > 0) {
            _frozenImage = CGImageRetain(image);
            _pixelSize = CGSizeMake((CGFloat)w, (CGFloat)h);
            return;
        }
    }
    _pixelSize = CGSizeZero;
}

- (BOOL)samplePatchAtPixelX:(NSInteger)px
                     pixelY:(NSInteger)py
               outCenterRGB:(SNPColorRGB *)outRGB
                    outRGBA:(uint8_t * _Nullable)outRGBA {
    if (!_frozenImage || !_patchContext) return NO;
    NSInteger imgW = (NSInteger)CGImageGetWidth(_frozenImage);
    NSInteger imgH = (NSInteger)CGImageGetHeight(_frozenImage);
    if (imgW <= 0 || imgH <= 0) return NO;

    px = MAX(0, MIN(imgW - 1, px));
    py = MAX(0, MIN(imgH - 1, py));

    if (_hasLastSample && _lastPx == px && _lastPy == py) {
        if (outRGB) *outRGB = _lastCenterRGB;
        if (outRGBA) memcpy(outRGBA, _patchRGBA, sizeof(_patchRGBA));
        return YES;
    }

    NSInteger x0 = px - SNPColorLoupeCenterCol;
    NSInteger y0 = py - SNPColorLoupeCenterRow;
    NSInteger vx0 = MAX(0, x0);
    NSInteger vy0 = MAX(0, y0);
    NSInteger vx1 = MIN(imgW, x0 + SNPColorLoupeCols);
    NSInteger vy1 = MIN(imgH, y0 + SNPColorLoupeRows);
    NSInteger vw = vx1 - vx0;
    NSInteger vh = vy1 - vy0;

    CGImageRef sub = CGImageCreateWithImageInRect(_frozenImage, CGRectMake(vx0, vy0, vw, vh));
    if (!sub) return NO;
    NSInteger left = vx0 - x0, top = vy0 - y0;
    CGContextDrawImage(_patchContext, CGRectMake(left, SNPColorLoupeRows - top - vh, vw, vh), sub);
    CGImageRelease(sub);

    // Match the prototype by extending the nearest real pixel at screen edges.
    if (vw < SNPColorLoupeCols || vh < SNPColorLoupeRows) {
        for (NSInteger y = 0; y < SNPColorLoupeRows; y++) {
            NSInteger sy = MAX(top, MIN(y, top + vh - 1));
            for (NSInteger x = 0; x < SNPColorLoupeCols; x++) {
                NSInteger sx = MAX(left, MIN(x, left + vw - 1));
                if (x == sx && y == sy) continue;
                memcpy(_patchRGBA + (y * SNPColorLoupeCols + x) * 4,
                       _patchRGBA + (sy * SNPColorLoupeCols + sx) * 4, 4);
            }
        }
    }

    NSInteger centerIdx = (SNPColorLoupeCenterRow * SNPColorLoupeCols + SNPColorLoupeCenterCol) * 4;
    SNPColorRGB center = {
        .r = _patchRGBA[centerIdx + 0],
        .g = _patchRGBA[centerIdx + 1],
        .b = _patchRGBA[centerIdx + 2],
    };
    _lastPx = px;
    _lastPy = py;
    _lastCenterRGB = center;
    _hasLastSample = YES;

    if (outRGB) *outRGB = center;
    if (outRGBA) memcpy(outRGBA, _patchRGBA, sizeof(_patchRGBA));
    return YES;
}
@end

@implementation SNPColorCrosshairGuideView {
    CALayer *_hHalo;
    CALayer *_hLine;
    CALayer *_vHalo;
    CALayer *_vLine;
    CGPoint _cursorPoint;
    BOOL _hasPoint;
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    self.wantsLayer = YES;
    self.layer.masksToBounds = YES;
    [self setAccessibilityElement:NO];

    CGColorRef haloColor = SNPSRGBColor(255, 255, 255, 0.62).CGColor;
    CGColorRef lineColor = SNPSRGBColor(81, 69, 205, 0.78).CGColor;

    _hHalo = [CALayer layer];
    _hHalo.backgroundColor = haloColor;
    [self.layer addSublayer:_hHalo];

    _vHalo = [CALayer layer];
    _vHalo.backgroundColor = haloColor;
    [self.layer addSublayer:_vHalo];

    _hLine = [CALayer layer];
    _hLine.backgroundColor = lineColor;
    [self.layer addSublayer:_hLine];

    _vLine = [CALayer layer];
    _vLine.backgroundColor = lineColor;
    [self.layer addSublayer:_vLine];
    return self;
}

- (BOOL)isFlipped { return YES; }
- (NSView *)hitTest:(NSPoint)point { (void)point; return nil; }

- (void)layoutLines {
    if (!_hasPoint) return;
    CGFloat scale = (self.window && self.window.backingScaleFactor > 0.0) ? self.window.backingScaleFactor : 1.0;
    CGFloat w = NSWidth(self.bounds);
    CGFloat h = NSHeight(self.bounds);
    CGFloat x = round(_cursorPoint.x * scale) / scale;
    CGFloat y = round(_cursorPoint.y * scale) / scale;
    CGFloat px = 1.0 / scale;

    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    _hHalo.frame = CGRectMake(0.0, y - px, w, 1.0 + 2.0 * px);
    _hLine.frame = CGRectMake(0.0, y, w, 1.0);
    _vHalo.frame = CGRectMake(x - px, 0.0, 1.0 + 2.0 * px, h);
    _vLine.frame = CGRectMake(x, 0.0, 1.0, h);
    [CATransaction commit];
}

- (void)setFrameSize:(NSSize)newSize {
    [super setFrameSize:newSize];
    [self layoutLines];
}

- (void)viewDidChangeBackingProperties {
    [super viewDidChangeBackingProperties];
    [self layoutLines];
}

- (void)updateForCursorPoint:(CGPoint)point {
    _cursorPoint = point;
    _hasPoint = YES;
    [self layoutLines];
}
@end

@interface SNPColorLoupeGridView : NSView
- (void)updateWithPatchRGBA:(const uint8_t *)rgba;
@end

@implementation SNPColorLoupeGridView {
    uint8_t _rgba[11 * 8 * 4];
    BOOL _hasPixels;
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    self.wantsLayer = YES;
    [self setAccessibilityElement:NO];
    return self;
}

- (BOOL)isFlipped { return YES; }
- (BOOL)isOpaque { return YES; }
- (NSView *)hitTest:(NSPoint)point { (void)point; return nil; }

- (void)updateWithPatchRGBA:(const uint8_t *)rgba {
    if (!rgba) return;
    if (_hasPixels && memcmp(_rgba, rgba, sizeof(_rgba)) == 0) return;
    memcpy(_rgba, rgba, sizeof(_rgba));
    _hasPixels = YES;
    self.needsDisplay = YES;
}

- (void)drawRect:(NSRect)dirtyRect {
    (void)dirtyRect;
    CGContextRef ctx = NSGraphicsContext.currentContext.CGContext;
    if (!ctx) return;

    CGColorSpaceRef sRGB = SNPSharedSRGBColorSpace();
    CGContextSetFillColorSpace(ctx, sRGB);
    CGContextSetStrokeColorSpace(ctx, sRGB);

    if (!_hasPixels) {
        const CGFloat bg[4] = {0x0F / 255.0, 0x10 / 255.0, 0x15 / 255.0, 1.0};
        CGContextSetFillColor(ctx, bg);
        CGContextFillRect(ctx, self.bounds);
        return;
    }

    const CGFloat cell = SNPColorLoupeCellPoints;
    double sumLum = 0.0;
    for (NSInteger ry = 0; ry < SNPColorLoupeRows; ry++) {
        for (NSInteger rx = 0; rx < SNPColorLoupeCols; rx++) {
            NSInteger idx = (ry * SNPColorLoupeCols + rx) * 4;
            uint8_t r = _rgba[idx + 0];
            uint8_t g = _rgba[idx + 1];
            uint8_t b = _rgba[idx + 2];
            sumLum += 0.299 * r + 0.587 * g + 0.114 * b;
            const CGFloat comps[4] = {
                r / 255.0,
                g / 255.0,
                b / 255.0,
                1.0,
            };
            CGContextSetFillColor(ctx, comps);
            CGContextFillRect(ctx, CGRectMake(rx * cell, ry * cell, cell, cell));
        }
    }

    // Crisp pixel grid lines aligned to backing pixels (adaptive dark/light hairline for bright patches).
    CGFloat scale = (self.window && self.window.backingScaleFactor > 0.0) ? self.window.backingScaleFactor : 2.0;
    CGFloat hair = 1.0 / scale;
    CGFloat halfHair = hair * 0.5;
    double avgLum = sumLum / (double)(SNPColorLoupeCols * SNPColorLoupeRows * 255.0);
    const CGFloat darkGridCol[4]  = {15.0 / 255.0, 23.0 / 255.0, 42.0 / 255.0, 0.12};
    const CGFloat lightGridCol[4] = {1.0, 1.0, 1.0, 0.17};
    CGContextSetStrokeColor(ctx, avgLum > 0.78 ? darkGridCol : lightGridCol);
    CGContextSetLineWidth(ctx, hair);
    CGContextBeginPath(ctx);
    for (NSInteger x = 1; x < SNPColorLoupeCols; x++) {
        CGFloat pos = x * cell + halfHair;
        CGContextMoveToPoint(ctx, pos, 0.0);
        CGContextAddLineToPoint(ctx, pos, SNPColorLoupeGridHeight);
    }
    for (NSInteger y = 1; y < SNPColorLoupeRows; y++) {
        CGFloat pos = y * cell + halfHair;
        CGContextMoveToPoint(ctx, 0.0, pos);
        CGContextAddLineToPoint(ctx, SNPColorLoupeGridWidth, pos);
    }
    CGContextStrokePath(ctx);

    // Center pixel double-contrast reticle.
    CGFloat cx = SNPColorLoupeCenterCol * cell;
    CGFloat cy = SNPColorLoupeCenterRow * cell;
    const CGFloat darkStroke[4] = {15.0 / 255.0, 23.0 / 255.0, 42.0 / 255.0, 0.85};
    CGContextSetStrokeColor(ctx, darkStroke);
    CGContextSetLineWidth(ctx, 2.5);
    CGContextStrokeRect(ctx, CGRectMake(cx + 0.5, cy + 0.5, cell - 1.0, cell - 1.0));

    const CGFloat whiteStroke[4] = {1.0, 1.0, 1.0, 1.0};
    CGContextSetStrokeColor(ctx, whiteStroke);
    CGContextSetLineWidth(ctx, 1.3);
    CGContextStrokeRect(ctx, CGRectMake(cx + 1.0, cy + 1.0, cell - 2.0, cell - 2.0));
}
@end

@interface SNPColorFlippedContainerView : NSView
@end

@implementation SNPColorFlippedContainerView
- (BOOL)isFlipped { return YES; }
- (NSView *)hitTest:(NSPoint)point { (void)point; return nil; }
@end

@interface SNPColorGradientView : NSView
@property (nonatomic, readonly) CAGradientLayer *gradientLayer;
@end

@implementation SNPColorGradientView
- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    self.wantsLayer = YES;
    [self setAccessibilityElement:NO];
    return self;
}
- (CALayer *)makeBackingLayer {
    CAGradientLayer *layer = [CAGradientLayer layer];
    layer.actions = @{
        @"colors": NSNull.null,
        @"locations": NSNull.null,
        @"startPoint": NSNull.null,
        @"endPoint": NSNull.null,
        @"bounds": NSNull.null,
        @"position": NSNull.null,
    };
    return layer;
}
- (CAGradientLayer *)gradientLayer {
    return (CAGradientLayer *)self.layer;
}
- (NSView *)hitTest:(NSPoint)point { (void)point; return nil; }
@end

static BOOL SNPColorAppearanceIsDark(NSAppearance * _Nullable appearance) {
    if (!appearance) return NO;
    NSAppearanceName best = [appearance bestMatchFromAppearancesWithNames:@[NSAppearanceNameAqua, NSAppearanceNameDarkAqua]];
    return [best isEqualToString:NSAppearanceNameDarkAqua];
}

@implementation SNPColorLoupeView {
    NSView *_ambientShadowView;
    NSVisualEffectView *_surfaceView;
    NSView *_baseFrostView;
    SNPColorGradientView *_chromaticGradientView;
    NSView *_innerHighlightView;
    SNPColorFlippedContainerView *_contentView;
    SNPColorFlippedContainerView *_gridOuterFrame;
    NSView *_gridWrap;
    SNPColorLoupeGridView *_gridView;
    NSView *_tagPill;
    NSTextField *_tagLabel;
    SNPColorFlippedContainerView *_swatchRing;
    NSView *_swatchView;
    NSTextField *_valueLabel;
    NSTextField *_coordsLabel;
    NSTextField *_hintLabel;

    SNPColorRGB _centerRGB;
    SNPColorRGB _lastStyledRGB;
    BOOL _hasAppliedRGB;
    SNPColorChromaticStyle _chromaticStyle;
    SNPColorFormat _colorFormat;
    NSInteger _pixelX;
    NSInteger _pixelY;
    NSString *_formattedValue;
    NSString *_coordinateText;
    NSString *_tagText;
    NSString *_hintText;
}

- (instancetype)initWithFrame:(NSRect)frame {
    NSRect fixedFrame = NSMakeRect(NSMinX(frame), NSMinY(frame), SNPColorLoupeWidth, SNPColorLoupeHeight);
    self = [super initWithFrame:fixedFrame];
    if (!self) return nil;
    self.wantsLayer = YES;
    self.layer.masksToBounds = NO;
    self.layer.actions = @{
        @"shadowColor": NSNull.null,
        @"shadowOpacity": NSNull.null,
        @"shadowRadius": NSNull.null,
        @"shadowOffset": NSNull.null,
        @"shadowPath": NSNull.null,
    };
    [self setAccessibilityElement:NO];

    _centerRGB = (SNPColorRGB){81, 69, 205};
    _formattedValue = @"";
    _coordinateText = @"";
    _tagText = SNPColorLocalized(@"12× Zoom");

    // Subtle neutral grounding shadow behind the frosted shell so edges stay defined on light & dark backgrounds.
    _ambientShadowView = [[NSView alloc] initWithFrame:self.bounds];
    _ambientShadowView.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    _ambientShadowView.wantsLayer = YES;
    _ambientShadowView.layer.masksToBounds = NO;
    _ambientShadowView.layer.actions = @{
        @"shadowColor": NSNull.null,
        @"shadowOpacity": NSNull.null,
        @"shadowPath": NSNull.null,
    };
    [_ambientShadowView setAccessibilityElement:NO];
    [self addSubview:_ambientShadowView];

    // Adaptive Chromatic Frost shell (Scheme 3: 随色轻璃).
    _surfaceView = [[NSVisualEffectView alloc] initWithFrame:self.bounds];
    _surfaceView.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    _surfaceView.appearance = [NSAppearance appearanceNamed:NSAppearanceNameAqua];
    _surfaceView.material = NSVisualEffectMaterialPopover;
    _surfaceView.blendingMode = NSVisualEffectBlendingModeBehindWindow;
    _surfaceView.state = NSVisualEffectStateActive;
    _surfaceView.wantsLayer = YES;
    _surfaceView.layer.cornerRadius = SNPColorLoupeCornerRadius;
    _surfaceView.layer.cornerCurve = kCACornerCurveContinuous;
    _surfaceView.layer.masksToBounds = YES;
    _surfaceView.layer.actions = @{
        @"borderColor": NSNull.null,
        @"borderWidth": NSNull.null,
    };
    [self addSubview:_surfaceView];

    _baseFrostView = [[NSView alloc] initWithFrame:_surfaceView.bounds];
    _baseFrostView.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    _baseFrostView.wantsLayer = YES;
    _baseFrostView.layer.actions = @{@"backgroundColor": NSNull.null};
    [_baseFrostView setAccessibilityElement:NO];
    [_surfaceView addSubview:_baseFrostView];

    // 152deg diagonal chromatic frost gradient (top-left -> bottom-right in non-flipped AppKit layer coords).
    _chromaticGradientView = [[SNPColorGradientView alloc] initWithFrame:_surfaceView.bounds];
    _chromaticGradientView.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    CAGradientLayer *grad = _chromaticGradientView.gradientLayer;
    grad.locations = @[@0.0, @0.56, @1.0];
    grad.startPoint = CGPointMake(0.26, 1.0);
    grad.endPoint = CGPointMake(0.74, 0.0);
    [_surfaceView addSubview:_chromaticGradientView];

    // Crisp inner glass rim (matches inset 0 1px 0 rgba(255,255,255,0.94) sheen on light & dark backdrops).
    _innerHighlightView = [[NSView alloc] initWithFrame:NSInsetRect(_surfaceView.bounds, 1.0, 1.0)];
    _innerHighlightView.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    _innerHighlightView.wantsLayer = YES;
    _innerHighlightView.layer.cornerRadius = SNPColorLoupeCornerRadius - 1.0;
    _innerHighlightView.layer.cornerCurve = kCACornerCurveContinuous;
    _innerHighlightView.layer.borderWidth = 1.0;
    _innerHighlightView.layer.borderColor = SNPSRGBColor(255, 255, 255, 0.78).CGColor;
    [_innerHighlightView setAccessibilityElement:NO];
    [_surfaceView addSubview:_innerHighlightView];

    _contentView = [[SNPColorFlippedContainerView alloc] initWithFrame:_surfaceView.bounds];
    _contentView.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    [_surfaceView addSubview:_contentView];

    // Strict neutral isolation frame around the pixel grid: 1pt neutral outer hairline + 1pt pure white buffer.
    _gridOuterFrame = [[SNPColorFlippedContainerView alloc] initWithFrame:NSMakeRect(SNPColorLoupePadding, SNPColorLoupePadding,
                                                                                     SNPColorLoupeGridWidth + 4.0,
                                                                                     SNPColorLoupeGridHeight + 4.0)];
    _gridOuterFrame.wantsLayer = YES;
    _gridOuterFrame.layer.cornerRadius = 8.0;
    _gridOuterFrame.layer.cornerCurve = kCACornerCurveContinuous;
    _gridOuterFrame.layer.masksToBounds = YES;
    _gridOuterFrame.layer.backgroundColor = SNPSRGBColor(255, 255, 255, 1.0).CGColor;
    _gridOuterFrame.layer.borderColor = SNPSRGBColor(15, 23, 42, 0.14).CGColor;
    _gridOuterFrame.layer.borderWidth = 1.0;
    [_contentView addSubview:_gridOuterFrame];

    // Grid wrapper: 134 x 98 (1pt pure white isolation ring around 132 x 96 untinted sRGB pixel grid).
    _gridWrap = [[SNPColorFlippedContainerView alloc] initWithFrame:NSMakeRect(1.0, 1.0,
                                                                               SNPColorLoupeGridWidth + 2.0,
                                                                               SNPColorLoupeGridHeight + 2.0)];
    _gridWrap.wantsLayer = YES;
    _gridWrap.layer.cornerRadius = 7.0;
    _gridWrap.layer.cornerCurve = kCACornerCurveContinuous;
    _gridWrap.layer.masksToBounds = YES;
    _gridWrap.layer.backgroundColor = SNPSRGBColor(18, 20, 28, 1.0).CGColor;
    _gridWrap.layer.borderColor = SNPSRGBColor(255, 255, 255, 1.0).CGColor;
    _gridWrap.layer.borderWidth = 1.0;
    [_gridOuterFrame addSubview:_gridWrap];

    _gridView = [[SNPColorLoupeGridView alloc] initWithFrame:NSMakeRect(1.0, 1.0, SNPColorLoupeGridWidth, SNPColorLoupeGridHeight)];
    [_gridWrap addSubview:_gridView];

    // Top-left 12x Zoom pill inside grid wrap.
    _tagLabel = [NSTextField labelWithString:_tagText];
    _tagLabel.font = [NSFont systemFontOfSize:9.5 weight:NSFontWeightSemibold];
    _tagLabel.textColor = SNPSRGBColor(255, 255, 255, 0.94);
    _tagLabel.lineBreakMode = NSLineBreakByClipping;
    [_tagLabel setAccessibilityElement:NO];
    NSSize tagSize = _tagLabel.intrinsicContentSize;
    CGFloat pillW = ceil(tagSize.width) + 10.0;
    CGFloat pillH = ceil(tagSize.height) + 3.0;
    _tagPill = [[SNPColorFlippedContainerView alloc] initWithFrame:NSMakeRect(5.0, 5.0, pillW, pillH)];
    _tagPill.wantsLayer = YES;
    _tagPill.layer.cornerRadius = 4.0;
    _tagPill.layer.cornerCurve = kCACornerCurveContinuous;
    _tagPill.layer.backgroundColor = SNPSRGBColor(15, 16, 22, 0.76).CGColor;
    _tagPill.layer.borderColor = SNPSRGBColor(255, 255, 255, 0.18).CGColor;
    _tagPill.layer.borderWidth = 0.5;
    // Center the visible glyphs: the leading “1” has extra side bearing,
    // and the label reserves space below the baseline for descenders.
    _tagLabel.frame = NSMakeRect(4.0, ceil((pillH - ceil(tagSize.height)) * 0.5),
                                 ceil(tagSize.width), ceil(tagSize.height));
    [_tagPill addSubview:_tagLabel];
    [_gridWrap addSubview:_tagPill];

    // Row 1: Neutral-isolated swatch (19x19 pure white ring -> 15x15 pure sRGB swatch) + deep ink value.
    CGFloat row1Y = NSMaxY(_gridOuterFrame.frame) + 5.0;
    _swatchRing = [[SNPColorFlippedContainerView alloc] initWithFrame:NSMakeRect(SNPColorLoupePadding, row1Y - 1.0, 19.0, 19.0)];
    _swatchRing.wantsLayer = YES;
    _swatchRing.layer.cornerRadius = 5.5;
    _swatchRing.layer.cornerCurve = kCACornerCurveContinuous;
    _swatchRing.layer.backgroundColor = SNPSRGBColor(255, 255, 255, 1.0).CGColor;
    _swatchRing.layer.borderColor = SNPSRGBColor(15, 23, 42, 0.14).CGColor;
    _swatchRing.layer.borderWidth = 0.75;
    [_contentView addSubview:_swatchRing];

    _swatchView = [[NSView alloc] initWithFrame:NSMakeRect(2.0, 2.0, 15.0, 15.0)];
    _swatchView.wantsLayer = YES;
    _swatchView.layer.cornerRadius = 4.0;
    _swatchView.layer.cornerCurve = kCACornerCurveContinuous;
    _swatchView.layer.borderColor = SNPSRGBColor(15, 23, 42, 0.16).CGColor;
    _swatchView.layer.borderWidth = 1.0;
    _swatchView.layer.actions = @{@"backgroundColor": NSNull.null};
    [_swatchView setAccessibilityElement:NO];
    [_swatchRing addSubview:_swatchView];

    CGFloat valueX = NSMaxX(_swatchRing.frame) + 5.0;
    CGFloat valueW = SNPColorLoupeWidth - SNPColorLoupePadding - valueX;
    _valueLabel = [NSTextField labelWithString:@""];
    _valueLabel.font = [NSFont monospacedSystemFontOfSize:11.5 weight:NSFontWeightSemibold];
    _valueLabel.textColor = SNPSRGBColor(21, 23, 34, 1.0);
    _valueLabel.alignment = NSTextAlignmentLeft;
    _valueLabel.lineBreakMode = NSLineBreakByTruncatingTail;
    _valueLabel.frame = NSMakeRect(valueX, row1Y, valueW, 17.0);
    [_valueLabel setAccessibilityElement:NO];
    [_contentView addSubview:_valueLabel];

    // Row 2: Coordinates (left, deep slate ink) + dynamic contrast-guarded copy hint (right).
    _coordsLabel = [NSTextField labelWithString:@""];
    _coordsLabel.font = [NSFont monospacedSystemFontOfSize:10.0 weight:NSFontWeightRegular];
    _coordsLabel.textColor = SNPSRGBColor(77, 82, 102, 1.0);
    _coordsLabel.alignment = NSTextAlignmentLeft;
    _coordsLabel.lineBreakMode = NSLineBreakByClipping;
    [_coordsLabel setAccessibilityElement:NO];
    [_contentView addSubview:_coordsLabel];

    _hintLabel = [NSTextField labelWithString:@""];
    _hintLabel.font = [NSFont systemFontOfSize:10.0 weight:NSFontWeightSemibold];
    _hintLabel.textColor = SNPSRGBColor(81, 69, 205, 1.0);
    _hintLabel.alignment = NSTextAlignmentRight;
    _hintLabel.lineBreakMode = NSLineBreakByClipping;
    [_hintLabel setAccessibilityElement:NO];
    [_contentView addSubview:_hintLabel];

    [self setCopyKey:@"C"];
    [self updateShadowPaths];
    [self refreshAppearance];
    return self;
}

- (void)setCopyKey:(NSString *)key {
    _hintText = [NSString stringWithFormat:SNPColorLocalized(@"%@ to copy"), key];
    _hintLabel.stringValue = _hintText;
    CGFloat row2Y = NSMaxY(_swatchRing.frame) + 3.0;
    NSSize hintSize = _hintLabel.intrinsicContentSize;
    CGFloat hintW = ceil(hintSize.width) + 2.0;
    CGFloat contentRight = SNPColorLoupeWidth - SNPColorLoupePadding;
    _hintLabel.frame = NSMakeRect(contentRight - hintW, row2Y, hintW, 14.0);
    _coordsLabel.frame = NSMakeRect(SNPColorLoupePadding, row2Y, MAX(0.0, contentRight - hintW - SNPColorLoupePadding - 4.0), 14.0);
}

- (NSView *)hitTest:(NSPoint)point { (void)point; return nil; }

- (SNPColorRGB)centerRGB { return _centerRGB; }
- (SNPColorChromaticStyle)chromaticStyle { return _chromaticStyle; }
- (SNPColorFormat)colorFormat { return _colorFormat; }
- (NSInteger)pixelX { return _pixelX; }
- (NSInteger)pixelY { return _pixelY; }
- (NSString *)formattedValue { return _formattedValue; }
- (NSString *)coordinateText { return _coordinateText; }
- (NSString *)tagText { return _tagText; }
- (NSString *)hintText { return _hintText; }

- (void)updateShadowPaths {
    if (!CGRectIsEmpty(self.bounds)) {
        CGPathRef shadowPath = CGPathCreateWithRoundedRect(self.bounds, SNPColorLoupeCornerRadius, SNPColorLoupeCornerRadius, NULL);
        [CATransaction begin];
        [CATransaction setDisableActions:YES];
        self.layer.shadowPath = shadowPath;
        _ambientShadowView.layer.shadowPath = shadowPath;
        [CATransaction commit];
        CGPathRelease(shadowPath);
    }
}

- (void)layout {
    [super layout];
    [self updateShadowPaths];
}

- (void)viewDidChangeEffectiveAppearance {
    [super viewDidChangeEffectiveAppearance];
    [self refreshAppearance];
}

- (void)applyChromaticStyleForRGB:(SNPColorRGB)rgb force:(BOOL)force {
    if (!force && _hasAppliedRGB &&
        _lastStyledRGB.r == rgb.r && _lastStyledRGB.g == rgb.g && _lastStyledRGB.b == rgb.b) {
        return;
    }

    BOOL highContrast = NSWorkspace.sharedWorkspace.accessibilityDisplayShouldIncreaseContrast;
    SNPColorChromaticStyle style = SNPComputeColorChromaticStyle(rgb, highContrast);
    _chromaticStyle = style;
    _lastStyledRGB = rgb;
    _hasAppliedRGB = YES;

    CGColorRef swatchColor = SNPColorCreateSRGBCGColor((SNPColorRGBA){rgb.r / 255.0, rgb.g / 255.0, rgb.b / 255.0, 1.0});
    CGColorRef tintHi = SNPColorCreateSRGBCGColor(style.tintHi);
    CGColorRef tintLo = SNPColorCreateSRGBCGColor(style.tintLo);
    CGColorRef tintEnd = SNPColorCreateSRGBCGColor(style.tintEnd);
    CGColorRef borderColor = SNPColorCreateSRGBCGColor(style.border);
    CGColorRef glowColor = SNPColorCreateSRGBCGColor((SNPColorRGBA){style.glow.r, style.glow.g, style.glow.b, 1.0});

    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    _swatchView.layer.backgroundColor = swatchColor;
    _chromaticGradientView.gradientLayer.colors = @[
        (__bridge id)tintHi,
        (__bridge id)tintLo,
        (__bridge id)tintEnd,
    ];
    _surfaceView.layer.borderColor = borderColor;
    self.layer.shadowColor = glowColor;
    self.layer.shadowOpacity = (float)style.glow.a;
    [CATransaction commit];

    if (swatchColor) CGColorRelease(swatchColor);
    if (tintHi) CGColorRelease(tintHi);
    if (tintLo) CGColorRelease(tintLo);
    if (tintEnd) CGColorRelease(tintEnd);
    if (borderColor) CGColorRelease(borderColor);
    if (glowColor) CGColorRelease(glowColor);

    _hintLabel.textColor = SNPColorNSColorFromRGBA(style.accentInk);
}

- (void)refreshAppearance {
    BOOL reduceTransparency = NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceTransparency;
    BOOL highContrast = NSWorkspace.sharedWorkspace.accessibilityDisplayShouldIncreaseContrast;
    BOOL dark = SNPColorAppearanceIsDark(self.effectiveAppearance);

    _surfaceView.state = reduceTransparency ? NSVisualEffectStateInactive : NSVisualEffectStateActive;

    CGFloat frostAlpha = reduceTransparency ? 0.96 : (dark ? 0.88 : 0.85);
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    _baseFrostView.layer.backgroundColor = SNPSRGBColor(252, 253, 255, frostAlpha).CGColor;
    _surfaceView.layer.borderWidth = highContrast ? 1.5 : 1.0;
    _innerHighlightView.layer.borderColor = SNPSRGBColor(255, 255, 255, dark ? 0.86 : 0.78).CGColor;

    _ambientShadowView.layer.shadowColor = SNPSRGBColor(15, 23, 42, 1.0).CGColor;
    _ambientShadowView.layer.shadowOpacity = dark ? 0.28f : 0.14f;
    _ambientShadowView.layer.shadowRadius = dark ? 8.0 : 5.0;
    _ambientShadowView.layer.shadowOffset = CGSizeMake(0.0, -2.0);

    self.layer.shadowRadius = 15.0;
    self.layer.shadowOffset = CGSizeMake(0.0, -6.0);
    [CATransaction commit];

    _valueLabel.textColor = SNPSRGBColor(21, 23, 34, 1.0);
    _coordsLabel.textColor = highContrast ? SNPSRGBColor(46, 50, 66, 1.0) : SNPSRGBColor(77, 82, 102, 1.0);

    [self applyChromaticStyleForRGB:_centerRGB force:YES];
}

- (void)updateValueFontForText:(NSString *)text availableWidth:(CGFloat)availWidth {
    // Prefer 11.5pt Semibold; shrink smoothly for long RGB/HSL values so nothing truncates.
    static const CGFloat sizes[] = {11.5, 10.5, 9.8, 9.2};
    NSFont *chosen = [NSFont monospacedSystemFontOfSize:9.2 weight:NSFontWeightSemibold];
    for (size_t i = 0; i < sizeof(sizes) / sizeof(sizes[0]); i++) {
        NSFont *candidate = [NSFont monospacedSystemFontOfSize:sizes[i] weight:NSFontWeightSemibold];
        CGFloat width = ceil([text sizeWithAttributes:@{NSFontAttributeName: candidate}].width);
        if (width <= availWidth) {
            chosen = candidate;
            break;
        }
    }
    _valueLabel.font = chosen;
    CGFloat row1Y = NSMaxY(_gridOuterFrame.frame) + 5.0;
    CGFloat textH = ceil(_valueLabel.intrinsicContentSize.height);
    CGFloat valueX = NSMaxX(_swatchRing.frame) + 5.0;
    _valueLabel.frame = NSMakeRect(valueX, row1Y + floor((17.0 - textH) * 0.5), availWidth, textH);
}

- (void)updateWithPatchRGBA:(const uint8_t *)rgba
                  centerRGB:(SNPColorRGB)rgb
                     pixelX:(NSInteger)px
                     pixelY:(NSInteger)py
                     format:(SNPColorFormat)format {
    _centerRGB = rgb;
    _pixelX = px;
    _pixelY = py;
    _colorFormat = format;

    [_gridView updateWithPatchRGBA:rgba];
    [self applyChromaticStyleForRGB:rgb force:NO];

    NSString *formatted = SNPColorFormatString(rgb, format);
    if (![_formattedValue isEqualToString:formatted]) {
        _formattedValue = [formatted copy];
        _valueLabel.stringValue = _formattedValue;
        CGFloat valueX = NSMaxX(_swatchRing.frame) + 5.0;
        CGFloat valueW = SNPColorLoupeWidth - SNPColorLoupePadding - valueX;
        [self updateValueFontForText:_formattedValue availableWidth:valueW];
    }

    NSString *coords = [NSString stringWithFormat:@"%ld, %ld", (long)px, (long)py];
    if (![_coordinateText isEqualToString:coords]) {
        _coordinateText = [coords copy];
        _coordsLabel.stringValue = _coordinateText;
    }
}
@end

#ifdef SNP_ENABLE_TEST_SUPPORT
#include <stdarg.h>
#include <stdio.h>
#include <time.h>

static int SNPColorTestFail(char *errBuf, size_t errBufSize, const char *fmt, ...) {
    if (errBuf && errBufSize > 0) {
        va_list ap;
        va_start(ap, fmt);
        vsnprintf(errBuf, errBufSize, fmt, ap);
        va_end(ap);
    }
    return 1;
}

static CGImageRef SNPCreateTestSolidImage(size_t width, size_t height, CGColorSpaceRef colorSpace,
                                          uint8_t r, uint8_t g, uint8_t b) CF_RETURNS_RETAINED {
    size_t bpr = width * 4;
    uint8_t *pixels = malloc(bpr * height);
    if (!pixels) return NULL;
    for (size_t i = 0; i < width * height; i++) {
        pixels[i * 4 + 0] = r;
        pixels[i * 4 + 1] = g;
        pixels[i * 4 + 2] = b;
        pixels[i * 4 + 3] = 255;
    }
    CGContextRef ctx = CGBitmapContextCreate(pixels, width, height, 8, bpr, colorSpace,
                                             (CGBitmapInfo)kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big);
    CGImageRef image = ctx ? CGBitmapContextCreateImage(ctx) : NULL;
    if (ctx) CGContextRelease(ctx);
    free(pixels);
    return image;
}

static CGImageRef SNPCreateTestPatternSRGBImage(size_t width, size_t height) CF_RETURNS_RETAINED {
    size_t bpr = width * 4;
    uint8_t *pixels = malloc(bpr * height);
    if (!pixels) return NULL;
    for (size_t y = 0; y < height; y++) {
        for (size_t x = 0; x < width; x++) {
            size_t idx = (y * width + x) * 4;
            pixels[idx + 0] = (uint8_t)((x * 7 + 13) & 255);
            pixels[idx + 1] = (uint8_t)((y * 11 + 29) & 255);
            pixels[idx + 2] = (uint8_t)(((x + y) * 5 + 41) & 255);
            pixels[idx + 3] = 255;
        }
    }
    CGColorSpaceRef sRGB = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    CGContextRef ctx = CGBitmapContextCreate(pixels, width, height, 8, bpr, sRGB,
                                             (CGBitmapInfo)kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big);
    CGImageRef image = ctx ? CGBitmapContextCreateImage(ctx) : NULL;
    if (ctx) CGContextRelease(ctx);
    CGColorSpaceRelease(sRGB);
    free(pixels);
    return image;
}

int SNPTestColorPickerFormattingAndGeometry(char *errBuf, size_t errBufSize) {
    @autoreleasepool {
        // 1. Format checks across HEX, RGB, HSL.
        struct {
            SNPColorRGB rgb;
            const char *hex;
            const char *rgbStr;
            const char *hslStr;
        } cases[] = {
            {{0, 0, 0}, "#000000", "rgb(0, 0, 0)", "hsl(0, 0%, 0%)"},
            {{255, 255, 255}, "#FFFFFF", "rgb(255, 255, 255)", "hsl(0, 0%, 100%)"},
            {{249, 115, 22}, "#F97316", "rgb(249, 115, 22)", "hsl(25, 95%, 53%)"},
            {{81, 69, 205}, "#5145CD", "rgb(81, 69, 205)", "hsl(245, 58%, 54%)"},
            {{128, 128, 128}, "#808080", "rgb(128, 128, 128)", "hsl(0, 0%, 50%)"},
            {{255, 0, 1}, "#FF0001", "rgb(255, 0, 1)", "hsl(0, 100%, 50%)"},
        };
        for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
            NSString *hex = SNPColorFormatString(cases[i].rgb, SNPColorFormatHEX);
            if (![hex isEqualToString:@(cases[i].hex)]) {
                return SNPColorTestFail(errBuf, errBufSize, "case %zu HEX = %s, want %s", i, hex.UTF8String, cases[i].hex);
            }
            NSString *rgbStr = SNPColorFormatString(cases[i].rgb, SNPColorFormatRGB);
            if (![rgbStr isEqualToString:@(cases[i].rgbStr)]) {
                return SNPColorTestFail(errBuf, errBufSize, "case %zu RGB = %s, want %s", i, rgbStr.UTF8String, cases[i].rgbStr);
            }
            NSString *hslStr = SNPColorFormatString(cases[i].rgb, SNPColorFormatHSL);
            if (![hslStr isEqualToString:@(cases[i].hslStr)]) {
                return SNPColorTestFail(errBuf, errBufSize, "case %zu HSL = %s, want %s", i, hslStr.UTF8String, cases[i].hslStr);
            }
        }

        // 2. Tab forward and Shift+Tab reverse cycles.
        if (SNPColorFormatNext(SNPColorFormatHEX, NO) != SNPColorFormatRGB ||
            SNPColorFormatNext(SNPColorFormatRGB, NO) != SNPColorFormatHSL ||
            SNPColorFormatNext(SNPColorFormatHSL, NO) != SNPColorFormatHEX) {
            return SNPColorTestFail(errBuf, errBufSize, "forward Tab format cycle mismatch");
        }
        if (SNPColorFormatNext(SNPColorFormatHEX, YES) != SNPColorFormatHSL ||
            SNPColorFormatNext(SNPColorFormatHSL, YES) != SNPColorFormatRGB ||
            SNPColorFormatNext(SNPColorFormatRGB, YES) != SNPColorFormatHEX) {
            return SNPColorTestFail(errBuf, errBufSize, "reverse Shift+Tab format cycle mismatch");
        }

        // 3. View point -> backing pixel mapping on 1x and Retina 2x.
        CGPoint p1x = SNPColorPixelPointForViewPoint(CGPointMake(123.7, 45.2), CGSizeMake(400, 300), CGSizeMake(400, 300));
        if ((NSInteger)p1x.x != 123 || (NSInteger)p1x.y != 45) {
            return SNPColorTestFail(errBuf, errBufSize, "1x pixel mapping got (%.0f, %.0f), want (123, 45)", p1x.x, p1x.y);
        }
        CGPoint p2xA = SNPColorPixelPointForViewPoint(CGPointMake(10.2, 20.1), CGSizeMake(400, 300), CGSizeMake(800, 600));
        CGPoint p2xB = SNPColorPixelPointForViewPoint(CGPointMake(10.6, 20.6), CGSizeMake(400, 300), CGSizeMake(800, 600));
        if ((NSInteger)p2xA.x != 20 || (NSInteger)p2xA.y != 40 || (NSInteger)p2xB.x != 21 || (NSInteger)p2xB.y != 41) {
            return SNPColorTestFail(errBuf, errBufSize, "2x Retina sub-point mapping mismatch");
        }
        CGPoint pMax = SNPColorPixelPointForViewPoint(CGPointMake(400.0, 300.0), CGSizeMake(400, 300), CGSizeMake(800, 600));
        if ((NSInteger)pMax.x != 799 || (NSInteger)pMax.y != 599) {
            return SNPColorTestFail(errBuf, errBufSize, "max boundary clamp got (%.0f, %.0f), want (799, 599)", pMax.x, pMax.y);
        }

        // 4. Edge-avoidance placement.
        CGRect screen = CGRectMake(0, 0, 1440, 900);
        CGSize loupe = CGSizeMake(SNPColorLoupeWidth, SNPColorLoupeHeight);

        CGRect center = SNPComputeColorLoupeFrame(screen, CGPointMake(500, 400), loupe);
        if (!CGRectEqualToRect(center, CGRectMake(518, 418, 148, 152))) {
            return SNPColorTestFail(errBuf, errBufSize, "center placement got (%.0f, %.0f)", center.origin.x, center.origin.y);
        }
        CGRect rightEdge = SNPComputeColorLoupeFrame(screen, CGPointMake(1350, 400), loupe);
        if (CGRectGetMaxX(rightEdge) >= 1350 || !CGRectContainsRect(screen, rightEdge)) {
            return SNPColorTestFail(errBuf, errBufSize, "right edge did not flip left: (%.0f, %.0f)", rightEdge.origin.x, rightEdge.origin.y);
        }
        CGRect bottomEdge = SNPComputeColorLoupeFrame(screen, CGPointMake(500, 820), loupe);
        if (CGRectGetMaxY(bottomEdge) >= 820 || !CGRectContainsRect(screen, bottomEdge)) {
            return SNPColorTestFail(errBuf, errBufSize, "bottom edge did not flip up: (%.0f, %.0f)", bottomEdge.origin.x, bottomEdge.origin.y);
        }
        CGRect cornerBR = SNPComputeColorLoupeFrame(screen, CGPointMake(1439, 899), loupe);
        if (CGRectGetMaxX(cornerBR) >= 1439 || CGRectGetMaxY(cornerBR) >= 899 || !CGRectContainsRect(screen, cornerBR)) {
            return SNPColorTestFail(errBuf, errBufSize, "bottom-right corner did not flip both axes");
        }
        CGRect cornerTL = SNPComputeColorLoupeFrame(screen, CGPointMake(0, 0), loupe);
        if (!CGRectContainsRect(screen, cornerTL) || CGRectContainsPoint(cornerTL, CGPointMake(0, 0))) {
            return SNPColorTestFail(errBuf, errBufSize, "top-left corner placement invalid");
        }
        return 0;
    }
}

int SNPTestColorPickerSamplingSRGBAndPerformance(char *errBuf, size_t errBufSize) {
    @autoreleasepool {
        // 1. Bit-exact sRGB pattern sampling (interior + all 4 corners + edge extension).
        const size_t w = 64, h = 48;
        CGImageRef pattern = SNPCreateTestPatternSRGBImage(w, h);
        if (!pattern) return SNPColorTestFail(errBuf, errBufSize, "failed to create test sRGB pattern image");

        SNPColorPickerSampler *sampler = [[SNPColorPickerSampler alloc] init];
        [sampler setFrozenImage:pattern];
        uint8_t patch[11 * 8 * 4];
        SNPColorRGB center = {0, 0, 0};

        NSInteger samplePoints[][2] = {{20, 18}, {0, 0}, {63, 0}, {0, 47}, {63, 47}};
        for (size_t i = 0; i < sizeof(samplePoints) / sizeof(samplePoints[0]); i++) {
            NSInteger px = samplePoints[i][0];
            NSInteger py = samplePoints[i][1];
            if (![sampler samplePatchAtPixelX:px pixelY:py outCenterRGB:&center outRGBA:patch]) {
                CGImageRelease(pattern);
                return SNPColorTestFail(errBuf, errBufSize, "sample failed at (%ld, %ld)", (long)px, (long)py);
            }
            uint8_t wantR = (uint8_t)((px * 7 + 13) & 255);
            uint8_t wantG = (uint8_t)((py * 11 + 29) & 255);
            uint8_t wantB = (uint8_t)(((px + py) * 5 + 41) & 255);
            if (center.r != wantR || center.g != wantG || center.b != wantB) {
                CGImageRelease(pattern);
                return SNPColorTestFail(errBuf, errBufSize, "center pixel (%ld,%ld) got (%u,%u,%u), want (%u,%u,%u)",
                                        (long)px, (long)py, center.r, center.g, center.b, wantR, wantG, wantB);
            }
            // Verify every cell in the 11x8 patch.
            for (NSInteger ry = 0; ry < SNPColorLoupeRows; ry++) {
                for (NSInteger rx = 0; rx < SNPColorLoupeCols; rx++) {
                    NSInteger sx = px + (rx - SNPColorLoupeCenterCol);
                    NSInteger sy = py + (ry - SNPColorLoupeCenterRow);
                    NSInteger idx = (ry * SNPColorLoupeCols + rx) * 4;
                    sx = MAX(0, MIN((NSInteger)w - 1, sx));
                    sy = MAX(0, MIN((NSInteger)h - 1, sy));
                    uint8_t er = (uint8_t)((sx * 7 + 13) & 255);
                    uint8_t eg = (uint8_t)((sy * 11 + 29) & 255);
                    uint8_t eb = (uint8_t)(((sx + sy) * 5 + 41) & 255);
                    if (patch[idx + 0] != er || patch[idx + 1] != eg || patch[idx + 2] != eb) {
                        CGImageRelease(pattern);
                        return SNPColorTestFail(errBuf, errBufSize, "neighbor cell (%ld,%ld) mismatch at (%ld,%ld)",
                                                (long)rx, (long)ry, (long)sx, (long)sy);
                    }
                }
            }
        }
        CGImageRelease(pattern);

        // 2. Display P3 -> sRGB color management check.
        CGColorSpaceRef p3 = CGColorSpaceCreateWithName(kCGColorSpaceDisplayP3);
        CGImageRef p3Img = SNPCreateTestSolidImage(24, 24, p3, 51, 217, 77); // Display P3 (0.20, 0.85, 0.30)
        CGColorSpaceRelease(p3);
        if (!p3Img) return SNPColorTestFail(errBuf, errBufSize, "failed to create Display P3 image");

        // Compute ColorSync reference sRGB conversion for comparison.
        uint8_t refPixel[4] = {0, 0, 0, 0};
        CGColorSpaceRef sRGB = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
        CGContextRef refCtx = CGBitmapContextCreate(refPixel, 1, 1, 8, 4, sRGB,
                                                    (CGBitmapInfo)kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big);
        CGContextDrawImage(refCtx, CGRectMake(0, 0, 1, 1), p3Img);
        CGContextRelease(refCtx);
        CGColorSpaceRelease(sRGB);

        [sampler setFrozenImage:p3Img];
        SNPColorRGB p3Sampled = {0, 0, 0};
        if (![sampler samplePatchAtPixelX:12 pixelY:12 outCenterRGB:&p3Sampled outRGBA:NULL]) {
            CGImageRelease(p3Img);
            return SNPColorTestFail(errBuf, errBufSize, "failed sampling Display P3 image");
        }
        CGImageRelease(p3Img);

        // Verify Display P3 actually transformed into sRGB (distinct from raw P3 bytes 51,217,77) and matches ColorSync.
        if (p3Sampled.r == 51 && p3Sampled.g == 217 && p3Sampled.b == 77) {
            return SNPColorTestFail(errBuf, errBufSize, "Display P3 pixel was not converted to sRGB");
        }
        if (p3Sampled.r != refPixel[0] || p3Sampled.g != refPixel[1] || p3Sampled.b != refPixel[2]) {
            return SNPColorTestFail(errBuf, errBufSize, "Display P3->sRGB got (%u,%u,%u), want (%u,%u,%u)",
                                    p3Sampled.r, p3Sampled.g, p3Sampled.b, refPixel[0], refPixel[1], refPixel[2]);
        }

        // 3. Performance on full Retina 2880x1800 frozen display image (1,000 samples).
        CGColorSpaceRef perfSRGB = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
        CGImageRef retinaImg = SNPCreateTestSolidImage(2880, 1800, perfSRGB, 249, 115, 22);
        CGColorSpaceRelease(perfSRGB);
        if (!retinaImg) return SNPColorTestFail(errBuf, errBufSize, "failed to create Retina performance test image");

        [sampler setFrozenImage:retinaImg];
        uint64_t t0 = clock_gettime_nsec_np(CLOCK_UPTIME_RAW);
        for (NSInteger i = 0; i < 1000; i++) {
            NSInteger sx = (i * 97) % 2880;
            NSInteger sy = (i * 53) % 1800;
            if (![sampler samplePatchAtPixelX:sx pixelY:sy outCenterRGB:&center outRGBA:patch]) {
                CGImageRelease(retinaImg);
                return SNPColorTestFail(errBuf, errBufSize, "perf sample failed at iteration %ld", (long)i);
            }
        }
        uint64_t elapsedNs = clock_gettime_nsec_np(CLOCK_UPTIME_RAW) - t0;
        CGImageRelease(retinaImg);
        // Budget: < 1000 ms for 1,000 samples (< 1 ms/sample even on loaded CI).
        if (elapsedNs > 1000ULL * 1000ULL * 1000ULL) {
            return SNPColorTestFail(errBuf, errBufSize, "1000 Retina samples took %.2f ms (too slow)",
                                    (double)elapsedNs / 1e6);
        }
        return 0;
    }
}

static BOOL SNPCGColorMatchesSRGB(CGColorRef color, CGFloat r, CGFloat g, CGFloat b, CGFloat a, CGFloat tol) {
    if (!color) return NO;
    CGColorRef srgb = CGColorCreateCopyByMatchingToColorSpace(SNPSharedSRGBColorSpace(), kCGRenderingIntentDefault, color, NULL);
    CGColorRef check = srgb ?: color;
    const CGFloat *c = CGColorGetComponents(check);
    size_t n = CGColorGetNumberOfComponents(check);
    BOOL ok = (n >= 4 &&
               fabs(c[0] - r) <= tol &&
               fabs(c[1] - g) <= tol &&
               fabs(c[2] - b) <= tol &&
               fabs(c[3] - a) <= tol);
    if (srgb) CGColorRelease(srgb);
    return ok;
}

static CGFloat SNPWorstFrostedSurfaceLuminance(SNPColorChromaticStyle style) {
    CGFloat baseR = 0.85 * (252.0 / 255.0);
    CGFloat baseG = 0.85 * (253.0 / 255.0);
    CGFloat baseB = 0.85 * (255.0 / 255.0);
    CGFloat surfR = style.tintLo.r * style.tintLo.a + baseR * (1.0 - style.tintLo.a);
    CGFloat surfG = style.tintLo.g * style.tintLo.a + baseG * (1.0 - style.tintLo.a);
    CGFloat surfB = style.tintLo.b * style.tintLo.a + baseB * (1.0 - style.tintLo.a);
    return SNPColorRelativeLuminance(surfR, surfG, surfB);
}

int SNPTestColorPickerChromaticStyle(char *errBuf, size_t errBufSize) {
    @autoreleasepool {
        // 1. Neutral-light detection (including #F4F5F8 where raw HSL s > 0.14 despite tiny chroma).
        SNPColorRGB neutralLights[] = {{255, 255, 255}, {244, 245, 248}, {255, 253, 231}};
        for (size_t i = 0; i < sizeof(neutralLights) / sizeof(neutralLights[0]); i++) {
            SNPColorChromaticStyle s = SNPComputeColorChromaticStyle(neutralLights[i], NO);
            if (!s.isNeutralLight) {
                return SNPColorTestFail(errBuf, errBufSize, "neutral light case %zu (%u,%u,%u) was not detected",
                                        i, neutralLights[i].r, neutralLights[i].g, neutralLights[i].b);
            }
            if (fabs(s.border.r - 100.0 / 255.0) > 0.02 || s.border.a < 0.25) {
                return SNPColorTestFail(errBuf, errBufSize, "neutral light case %zu did not use slate border fallback", i);
            }
            if (!(s.accentInk.b > s.accentInk.r && s.accentInk.b > s.accentInk.g)) {
                return SNPColorTestFail(errBuf, errBufSize, "neutral light case %zu accentInk not indigo-tinted", i);
            }
        }

        // 2. Achromatic dark & gray must not turn red (hue=0 bug check).
        SNPColorRGB achromatics[] = {{0, 0, 0}, {24, 24, 27}, {128, 128, 128}};
        for (size_t i = 0; i < sizeof(achromatics) / sizeof(achromatics[0]); i++) {
            SNPColorChromaticStyle s = SNPComputeColorChromaticStyle(achromatics[i], NO);
            if (s.isNeutralLight) {
                return SNPColorTestFail(errBuf, errBufSize, "achromatic dark/mid case %zu marked neutral light", i);
            }
            if (!(s.accentInk.b > s.accentInk.r)) {
                return SNPColorTestFail(errBuf, errBufSize, "achromatic case %zu accentInk shifted red (r=%.2f b=%.2f)",
                                        i, s.accentInk.r, s.accentInk.b);
            }
        }

        // 3. Contrast guarantee across representative + extreme colors + 360deg hue sweep (normal & high contrast).
        SNPColorRGB samples[] = {
            {81, 69, 205}, {242, 100, 48}, {16, 185, 129}, {245, 197, 66}, {244, 245, 248},
            {0, 0, 0}, {255, 255, 255}, {255, 255, 0}, {0, 255, 0}, {0, 255, 255},
            {255, 0, 255}, {255, 0, 0}, {0, 0, 255}, {167, 243, 208}, {254, 240, 138},
        };
        for (int hc = 0; hc <= 1; hc++) {
            CGFloat minAccent = hc ? 7.0 : 4.5;
            CGFloat minCheck = hc ? 7.0 : 4.5;
            for (size_t i = 0; i < sizeof(samples) / sizeof(samples[0]); i++) {
                SNPColorChromaticStyle s = SNPComputeColorChromaticStyle(samples[i], hc != 0);
                CGFloat surfLum = SNPWorstFrostedSurfaceLuminance(s);
                CGFloat accentCR = SNPColorContrastRatio(surfLum, SNPColorRelativeLuminance(s.accentInk.r, s.accentInk.g, s.accentInk.b));
                CGFloat checkCR = SNPColorContrastRatio(surfLum, SNPColorRelativeLuminance(s.checkInk.r, s.checkInk.g, s.checkInk.b));
                if (accentCR < minAccent) {
                    return SNPColorTestFail(errBuf, errBufSize, "sample %zu (hc=%d) accent contrast %.2f < %.1f",
                                            i, hc, accentCR, minAccent);
                }
                if (checkCR < minCheck) {
                    return SNPColorTestFail(errBuf, errBufSize, "sample %zu (hc=%d) check contrast %.2f < %.1f",
                                            i, hc, checkCR, minCheck);
                }
            }
            // Full 360-degree sweep every 15 degrees at light/mid/vivid lightness.
            const double lightnesses[] = {0.20, 0.50, 0.80};
            for (int deg = 0; deg < 360; deg += 15) {
                for (size_t li = 0; li < 3; li++) {
                    CGFloat rr = 0, gg = 0, bb = 0;
                    SNPHSLToSRGB((double)deg, 0.90, lightnesses[li], &rr, &gg, &bb);
                    SNPColorRGB rgb = {(uint8_t)llround(rr * 255.0), (uint8_t)llround(gg * 255.0), (uint8_t)llround(bb * 255.0)};
                    SNPColorChromaticStyle s = SNPComputeColorChromaticStyle(rgb, hc != 0);
                    CGFloat surfLum = SNPWorstFrostedSurfaceLuminance(s);
                    CGFloat accentCR = SNPColorContrastRatio(surfLum, SNPColorRelativeLuminance(s.accentInk.r, s.accentInk.g, s.accentInk.b));
                    CGFloat checkCR = SNPColorContrastRatio(surfLum, SNPColorRelativeLuminance(s.checkInk.r, s.checkInk.g, s.checkInk.b));
                    if (accentCR < minAccent || checkCR < minCheck) {
                        return SNPColorTestFail(errBuf, errBufSize, "hue %d l=%.2f (hc=%d) contrast accent=%.2f check=%.2f",
                                                deg, lightnesses[li], hc, accentCR, checkCR);
                    }
                }
            }
        }

        // 4. Luminous saturated yellow deepens border & shadow so edges remain visible on pure white.
        SNPColorChromaticStyle yellow = SNPComputeColorChromaticStyle((SNPColorRGB){255, 255, 0}, NO);
        if (SNPColorRelativeLuminance(yellow.border.r, yellow.border.g, yellow.border.b) > 0.65 ||
            SNPColorRelativeLuminance(yellow.glow.r, yellow.glow.g, yellow.glow.b) > 0.60) {
            return SNPColorTestFail(errBuf, errBufSize, "pure yellow border/glow not deepened for white backdrop");
        }

        // 5. Native SNPColorLoupeView hierarchy: Aqua popover frost, gradient with disabled implicit actions,
        //    neutral-isolated untinted swatch, and 1,000-update live style performance.
        SNPColorLoupeView *loupe = [[SNPColorLoupeView alloc] initWithFrame:NSMakeRect(0, 0, SNPColorLoupeWidth, SNPColorLoupeHeight)];
        if (!loupe.layer.shadowPath) {
            return SNPColorTestFail(errBuf, errBufSize, "loupe shadowPath not initialized");
        }
        NSVisualEffectView *surface = nil;
        for (NSView *sub in loupe.subviews) {
            if ([sub isKindOfClass:NSVisualEffectView.class]) surface = (NSVisualEffectView *)sub;
        }
        if (!surface || surface.material != NSVisualEffectMaterialPopover ||
            ![surface.appearance.name isEqualToString:NSAppearanceNameAqua]) {
            return SNPColorTestFail(errBuf, errBufSize, "loupe surface is not Aqua Popover frosted glass");
        }
        SNPColorGradientView *gradView = nil;
        SNPColorFlippedContainerView *content = nil;
        for (NSView *sub in surface.subviews) {
            if ([sub isKindOfClass:SNPColorGradientView.class]) gradView = (SNPColorGradientView *)sub;
            if ([sub isKindOfClass:SNPColorFlippedContainerView.class]) content = (SNPColorFlippedContainerView *)sub;
        }
        if (!gradView || ![gradView.layer isKindOfClass:CAGradientLayer.class] ||
            gradView.gradientLayer.actions[@"colors"] != NSNull.null) {
            return SNPColorTestFail(errBuf, errBufSize, "loupe gradient layer missing or implicit actions not disabled");
        }
        if (!content) {
            return SNPColorTestFail(errBuf, errBufSize, "loupe content view missing");
        }

        // Verify swatch isolation ring (#FFFFFF) and untinted sRGB swatch color on vivid sample (#F26430).
        uint8_t patch[11 * 8 * 4];
        for (size_t i = 0; i < 11 * 8; i++) {
            patch[i * 4 + 0] = 242; patch[i * 4 + 1] = 100; patch[i * 4 + 2] = 48; patch[i * 4 + 3] = 255;
        }
        SNPColorRGB coral = {242, 100, 48};
        [loupe updateWithPatchRGBA:patch centerRGB:coral pixelX:946 pixelY:518 format:SNPColorFormatHEX];
        NSView *swatchRing = nil;
        for (NSView *sub in content.subviews) {
            if (fabs(NSWidth(sub.frame) - 19.0) < 0.5 && fabs(NSHeight(sub.frame) - 19.0) < 0.5) {
                swatchRing = sub;
                break;
            }
        }
        if (!swatchRing || swatchRing.subviews.count != 1) {
            return SNPColorTestFail(errBuf, errBufSize, "loupe neutral swatch isolation ring missing");
        }
        if (!SNPCGColorMatchesSRGB(swatchRing.layer.backgroundColor, 1.0, 1.0, 1.0, 1.0, 0.01)) {
            return SNPColorTestFail(errBuf, errBufSize, "loupe swatch isolation ring is not pure neutral white");
        }
        NSView *swatch = swatchRing.subviews.firstObject;
        if (!SNPCGColorMatchesSRGB(swatch.layer.backgroundColor, 242.0 / 255.0, 100.0 / 255.0, 48.0 / 255.0, 1.0, 0.01)) {
            return SNPColorTestFail(errBuf, errBufSize, "loupe swatch color was tinted or mismatched sRGB");
        }
        if (gradView.gradientLayer.colors.count != 3 ||
            !SNPCGColorMatchesSRGB((__bridge CGColorRef)gradView.gradientLayer.colors[0],
                                   loupe.chromaticStyle.tintHi.r, loupe.chromaticStyle.tintHi.g,
                                   loupe.chromaticStyle.tintHi.b, loupe.chromaticStyle.tintHi.a, 0.01)) {
            return SNPColorTestFail(errBuf, errBufSize, "loupe gradient top stop did not track sampled chromatic style");
        }

        // 6. Performance: 1,000 live RGB-changing updates on SNPColorLoupeView (< 500 ms budget).
        uint64_t t0 = clock_gettime_nsec_np(CLOCK_UPTIME_RAW);
        for (NSInteger i = 0; i < 1000; i++) {
            SNPColorRGB c = {(uint8_t)((i * 37) & 255), (uint8_t)((i * 73) & 255), (uint8_t)((i * 113) & 255)};
            [loupe updateWithPatchRGBA:patch centerRGB:c pixelX:i pixelY:i format:SNPColorFormatHEX];
        }
        uint64_t elapsedNs = clock_gettime_nsec_np(CLOCK_UPTIME_RAW) - t0;
        if (elapsedNs > 500ULL * 1000ULL * 1000ULL) {
            return SNPColorTestFail(errBuf, errBufSize, "1000 chromatic loupe updates took %.2f ms (too slow)",
                                    (double)elapsedNs / 1e6);
        }
        return 0;
    }
}
#endif
