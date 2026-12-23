#import "selection_markup.h"
#import "motion_darwin.h"
#import "redaction.h"
#include "_cgo_export.h"

#import <AppKit/AppKit.h>
#import <Carbon/Carbon.h>
#import <QuartzCore/QuartzCore.h>
#include <math.h>
#include <stdlib.h>

static const uint32_t SNPMarkupAccentLightRGB = 0x5145CD;
static const uint32_t SNPMarkupAccentDarkRGB = 0xA5B4FC;
static const uint32_t SNPMarkupAccentPressedLightRGB = 0x4338B8;
static const uint32_t SNPMarkupAccentPressedDarkRGB = 0xC7D2FE;

static const CGFloat SNPMarkupWidthPresets[] = { 1.0, 2.0, 4.0 };
static const NSUInteger SNPMarkupWidthPresetCount = sizeof(SNPMarkupWidthPresets) / sizeof(SNPMarkupWidthPresets[0]);
static const CGFloat SNPMarkupDefaultStrokeWidth = 1.0;

static NSString *const SNPMarkupWidthLabelKeys[] = {
    @"Thin Stroke",
    @"Medium Stroke",
    @"Thick Stroke",
};

typedef struct {
    uint32_t rgb;
    NSString * __unsafe_unretained labelKey;
} SNPMarkupColorPreset;

static const uint32_t SNPMarkupDefaultColorRGB = 0xEB3741;
static const SNPMarkupColorPreset SNPMarkupColorPresets[] = {
    { 0xEB3741, @"Red" },
    { 0x2488E8, @"Blue" },
    { 0x28A662, @"Green" },
    { 0xF4B52C, @"Amber" },
    { 0x20232A, @"Black" },
    { 0xFFFFFF, @"White" },
};
static const NSUInteger SNPMarkupColorPresetCount = sizeof(SNPMarkupColorPresets) / sizeof(SNPMarkupColorPresets[0]);

static const SNPMarkupColorPreset SNPMarkupTextColorPresets[] = {
    { 0x20232A, @"Black" },
    { 0x5145CD, @"Indigo" },
    { 0xEB3741, @"Red" },
    { 0x2488E8, @"Blue" },
    { 0x28A662, @"Green" },
    { 0xF4B52C, @"Amber" },
    { 0xFFFFFF, @"White" },
};
static const NSUInteger SNPMarkupTextColorPresetCount = sizeof(SNPMarkupTextColorPresets) / sizeof(SNPMarkupTextColorPresets[0]);

static const CGFloat SNPMarkupMinDragPoints = 2.0;

static const CGFloat SNPMarkupToolbarGap = 8.0;
static const CGFloat SNPMarkupStyleStripGap = 6.0;
static NSString *const SNPMarkupStyleStripOpeningKey = @"styleStripOpening";
static NSString *const SNPMarkupTooltipOpeningKey = @"tooltipOpening";
static const CGFloat SNPMarkupScreenMargin = 12.0;
static const CGFloat SNPMarkupInsideMargin = 16.0;
static const CGFloat SNPMarkupToolbarCornerRadius = 9.0;
static const CGFloat SNPMarkupToolbarEdgeInsetX = 5.0;
static const CGFloat SNPMarkupToolbarVerticalInset = 4.0;
static const CGFloat SNPMarkupToolbarButtonSpacing = 3.0;
static const CGFloat SNPMarkupToolbarDividerSpacing = 5.0;
static const CGFloat SNPMarkupButtonSize = 30.0;
static const CGFloat SNPMarkupToolbarStandardWidth =
    2.0 * SNPMarkupToolbarEdgeInsetX +
    12.0 * SNPMarkupButtonSize +
    9.0 * SNPMarkupToolbarButtonSpacing +
    2.0 * (2.0 * SNPMarkupToolbarDividerSpacing + 1.0);
static const CGFloat SNPMarkupSwatchSize = 24.0;
static const CGFloat SNPMarkupButtonCornerRadius = 6.0;

static NSString *SNPMarkupLocalized(NSString *english) {
    return [NSBundle.mainBundle localizedStringForKey:english value:english table:nil];
}

static void SNPMarkupAnimateOpening(CALayer *layer, CGPoint offset, NSString *key) {
    SNPAppear(layer, key, offset, SNPPanelEnter);
}

static void SNPButtonPress(CALayer *layer, BOOL down) {
    if (!layer) return;
    [layer removeAnimationForKey:@"motion.select"];
    NSString *key = @"motion.press";
    if (SNPReducedMotion()) {
        [layer removeAnimationForKey:key];
        return;
    }
    CATransform3D from = layer.presentationLayer ? layer.presentationLayer.transform : layer.transform;
    if (!down) {
        [layer addAnimation:SNPSpring(from, SNPButtonRelease) forKey:key];
        return;
    }
    CABasicAnimation *press = [CABasicAnimation animationWithKeyPath:@"transform"];
    press.fromValue = [NSValue valueWithCATransform3D:from];
    CGFloat dy = layer.superlayer.geometryFlipped ? 0.8 : -0.8;
    press.toValue = [NSValue valueWithCATransform3D:SNPTransform(layer, SNPPressScale, CGPointMake(0, dy))];
    press.duration = SNPPressMS / 1000.0;
    press.timingFunction = [CAMediaTimingFunction functionWithControlPoints:0.3 :0 :0.6 :1];
    press.fillMode = kCAFillModeForwards;
    press.removedOnCompletion = NO;
    [layer addAnimation:press forKey:key];
}

static void SNPStopMotion(CALayer *layer) {
    for (NSString *key in layer.animationKeys) {
        if ([key hasPrefix:@"motion."] || [key isEqual:SNPMarkupStyleStripOpeningKey] ||
            [key isEqual:SNPMarkupTooltipOpeningKey]) [layer removeAnimationForKey:key];
    }
    for (CALayer *child in layer.sublayers) SNPStopMotion(child);
}

static BOOL SNPMarkupIsDarkAppearance(NSAppearance *appearance) {
    NSAppearance *effective = appearance ?: NSApp.effectiveAppearance;
    NSString *match = [effective bestMatchFromAppearancesWithNames:@[NSAppearanceNameAqua, NSAppearanceNameDarkAqua]];
    return [match isEqualToString:NSAppearanceNameDarkAqua];
}

static NSColor *SNPMarkupColorFromRGB(uint32_t rgb, CGFloat alpha) {
    return [NSColor colorWithSRGBRed:((rgb >> 16) & 255) / 255.0
                               green:((rgb >> 8) & 255) / 255.0
                                blue:(rgb & 255) / 255.0
                               alpha:alpha];
}

static NSColor *SNPMarkupAccentColor(NSAppearance *appearance, CGFloat alpha) {
    uint32_t rgb = SNPMarkupIsDarkAppearance(appearance) ? SNPMarkupAccentDarkRGB : SNPMarkupAccentLightRGB;
    return SNPMarkupColorFromRGB(rgb, alpha);
}

static NSColor *SNPMarkupAccentPressedInkColor(NSAppearance *appearance) {
    uint32_t rgb = SNPMarkupIsDarkAppearance(appearance) ? SNPMarkupAccentPressedDarkRGB : SNPMarkupAccentPressedLightRGB;
    return SNPMarkupColorFromRGB(rgb, 1.0);
}

NSColor *SNPMarkupFrameAccent(NSAppearance *appearance) {
    return SNPMarkupAccentColor(appearance, 1.0);
}

static CGFloat SNPMarkupRelativeLuminance(uint32_t rgb) {
    CGFloat r = ((rgb >> 16) & 255) / 255.0;
    CGFloat g = ((rgb >> 8) & 255) / 255.0;
    CGFloat b = (rgb & 255) / 255.0;
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

static BOOL SNPMarkupRectIsFinite(CGRect rect) {
    return isfinite(rect.origin.x) && isfinite(rect.origin.y) &&
           isfinite(rect.size.width) && isfinite(rect.size.height);
}

static CGRect SNPMarkupFitAspectInRect(CGRect bounds, CGFloat aspect) {
    CGFloat bw = MAX(1.0, CGRectGetWidth(bounds));
    CGFloat bh = MAX(1.0, CGRectGetHeight(bounds));
    if (!(aspect > 0.0) || !isfinite(aspect)) {
        return bounds;
    }
    CGFloat w = bw;
    CGFloat h = w / aspect;
    if (h > bh) {
        h = bh;
        w = h * aspect;
    }
    w = MAX(1.0, MIN(bw, w));
    h = MAX(1.0, MIN(bh, h));
    return CGRectMake(CGRectGetMinX(bounds) + (bw - w) * 0.5,
                      CGRectGetMinY(bounds) + (bh - h) * 0.5,
                      w, h);
}

// Compute the displayed image frame in flipped (top-left origin) panel-local coordinates.
// Works both before capture completes (image == NULL) and after SNPSetMarkupImage arrives.
// On ordinary on-screen regions, keeps the exact original selection frame so the image arrives
// without movement or toolbar shift. Offscreen or oversized windows preserve aspect ratio fit.
static CGRect SNPMarkupComputeImageRect(CGRect panelFrame, CGFloat scale, CGRect selectionFrame, CGImageRef image) {
    CGFloat sw = CGRectGetWidth(panelFrame);
    CGFloat sh = CGRectGetHeight(panelFrame);
    if (!(sw > 0.0) || !(sh > 0.0)) return CGRectZero;

    CGFloat backingScale = (scale > 0.0 && isfinite(scale)) ? scale : 1.0;
    BOOL hasImage = (image != NULL && CGImageGetWidth(image) > 0 && CGImageGetHeight(image) > 0);
    CGFloat pw = hasImage ? (CGFloat)CGImageGetWidth(image) : 0.0;
    CGFloat ph = hasImage ? (CGFloat)CGImageGetHeight(image) : 0.0;
    CGFloat imgAspect = hasImage ? (pw / ph) : 0.0;

    BOOL validSelection = SNPMarkupRectIsFinite(selectionFrame) &&
                          selectionFrame.size.width > 0.5 &&
                          selectionFrame.size.height > 0.5;

    if (validSelection) {
        CGRect localFlipped = CGRectMake(
            CGRectGetMinX(selectionFrame) - CGRectGetMinX(panelFrame),
            CGRectGetMaxY(panelFrame) - CGRectGetMaxY(selectionFrame),
            CGRectGetWidth(selectionFrame),
            CGRectGetHeight(selectionFrame)
        );
        BOOL fitsOnScreen = CGRectGetMinX(localFlipped) >= -1.0 &&
                            CGRectGetMinY(localFlipped) >= -1.0 &&
                            CGRectGetMaxX(localFlipped) <= sw + 1.0 &&
                            CGRectGetMaxY(localFlipped) <= sh + 1.0;
        if (fitsOnScreen) {
            CGFloat w = MIN(sw, CGRectGetWidth(localFlipped));
            CGFloat h = MIN(sh, CGRectGetHeight(localFlipped));
            CGFloat x = MAX(0.0, MIN(sw - w, CGRectGetMinX(localFlipped)));
            CGFloat y = MAX(0.0, MIN(sh - h, CGRectGetMinY(localFlipped)));
            CGRect placed = CGRectMake(x, y, w, h);
            if (hasImage) {
                CGFloat frameAspect = w / h;
                CGFloat maxAspect = MAX(frameAspect, imgAspect);
                if (maxAspect > 0.0 && fabs(frameAspect - imgAspect) / maxAspect > 0.05) {
                    placed = SNPMarkupFitAspectInRect(placed, imgAspect);
                }
            }
            return placed;
        }

        // Window is partially offscreen or spans displays: preserve aspect ratio on the target screen.
        CGFloat baseW = CGRectGetWidth(localFlipped);
        CGFloat baseH = CGRectGetHeight(localFlipped);
        CGFloat targetAspect = baseW / baseH;
        if (hasImage) {
            CGFloat frameAspect = baseW / baseH;
            CGFloat maxAspect = MAX(frameAspect, imgAspect);
            targetAspect = imgAspect;
            if (maxAspect > 0.0 && fabs(frameAspect - imgAspect) / maxAspect > 0.05) {
                baseW = pw / backingScale;
                baseH = ph / backingScale;
            } else {
                // Keep natural window height while locking aspect to the full image.
                baseW = baseH * imgAspect;
            }
        }

        if (baseW <= sw && baseH <= sh) {
            CGFloat margin = (baseW <= sw - 24.0 && baseH <= sh - 24.0) ? 12.0 : 0.0;
            CGFloat x = MAX(margin, MIN(sw - margin - baseW, CGRectGetMinX(localFlipped)));
            CGFloat y = MAX(margin, MIN(sh - margin - baseH, CGRectGetMinY(localFlipped)));
            return CGRectMake(round(x), round(y), baseW, baseH);
        }

        CGFloat margin = MIN(16.0, MIN(sw, sh) * 0.05);
        CGRect safeBounds = CGRectMake(margin, margin, MAX(1.0, sw - margin * 2.0), MAX(1.0, sh - margin * 2.0));
        CGRect fitted = SNPMarkupFitAspectInRect(safeBounds, targetAspect);
        return CGRectMake(round(fitted.origin.x), round(fitted.origin.y), fitted.size.width, fitted.size.height);
    }

    // Fallback when selectionFrame is empty or invalid.
    if (hasImage) {
        CGFloat naturalW = pw / backingScale;
        CGFloat naturalH = ph / backingScale;
        if (naturalW <= sw && naturalH <= sh) {
            return CGRectMake(round((sw - naturalW) * 0.5), round((sh - naturalH) * 0.5), naturalW, naturalH);
        }
        CGFloat margin = MIN(16.0, MIN(sw, sh) * 0.05);
        CGRect safeBounds = CGRectMake(margin, margin, MAX(1.0, sw - margin * 2.0), MAX(1.0, sh - margin * 2.0));
        CGRect fitted = SNPMarkupFitAspectInRect(safeBounds, imgAspect);
        return CGRectMake(round(fitted.origin.x), round(fitted.origin.y), fitted.size.width, fitted.size.height);
    }

    return CGRectMake(0.0, 0.0, sw, sh);
}

// Compute floating toolbar origin in flipped (top-left origin) target-screen coordinates.
// Right-align to the selection. Prefer below, then above, then inside near the bottom.
CGPoint SNPMarkupComputeToolbarOrigin(CGRect screenBounds, CGRect visibleFlipped,
                                      CGRect imageRect, CGSize toolbarSize) {
    CGFloat sh = CGRectGetHeight(screenBounds);
    CGFloat tw = toolbarSize.width;
    CGFloat th = toolbarSize.height;

    CGRect horizontalBounds = CGRectGetWidth(visibleFlipped) >= tw ? visibleFlipped : screenBounds;
    CGFloat marginX = MIN(SNPMarkupScreenMargin, MAX(0.0, (CGRectGetWidth(horizontalBounds) - tw) * 0.5));
    CGFloat minX = CGRectGetMinX(horizontalBounds) + marginX;
    CGFloat maxX = MAX(minX, CGRectGetMaxX(horizontalBounds) - marginX - tw);
    CGFloat preferredX = round(CGRectGetMaxX(imageRect) - tw);
    CGFloat x = MAX(minX, MIN(maxX, preferredX));

    CGFloat topInset = MAX(SNPMarkupScreenMargin, CGRectGetMinY(visibleFlipped));
    CGFloat safeTop = MIN(topInset, MAX(0.0, sh - th));
    CGFloat safeBottom = MAX(safeTop + th, sh - SNPMarkupScreenMargin);
    CGFloat maxY = MAX(safeTop, safeBottom - th);

    CGFloat belowY = round(CGRectGetMaxY(imageRect) + SNPMarkupToolbarGap);
    if (belowY + th <= safeBottom && belowY >= safeTop) {
        return CGPointMake(x, belowY);
    }

    CGFloat aboveY = round(CGRectGetMinY(imageRect) - SNPMarkupToolbarGap - th);
    if (aboveY >= safeTop && aboveY + th <= safeBottom) {
        return CGPointMake(x, aboveY);
    }

    // Fullscreen or tall capture touching both top and bottom: place inside near a safe bottom edge.
    CGFloat visibleBottom = CGRectGetMaxY(visibleFlipped);
    CGFloat targetBottom = CGRectGetMaxY(imageRect) - SNPMarkupInsideMargin;
    if (visibleBottom > CGRectGetMinY(imageRect) + SNPMarkupInsideMargin + th &&
        visibleBottom - SNPMarkupInsideMargin < targetBottom) {
        targetBottom = visibleBottom - SNPMarkupInsideMargin;
    }
    CGFloat insideY = round(targetBottom - th);
    CGFloat minInsideY = MAX(safeTop, CGRectGetMinY(imageRect) + SNPMarkupScreenMargin);
    if (insideY < minInsideY) {
        insideY = minInsideY;
    }
    CGFloat y = MAX(safeTop, MIN(maxY, insideY));
    return CGPointMake(x, y);
}

static const CGFloat SNPSizeBadgeGap = 8.0;
static const CGFloat SNPSizeBadgeInsideInset = 8.0;
static const CGFloat SNPSizeBadgeScreenMargin = 8.0;
static const CGFloat SNPSizeBadgeAvoidPadding = 4.0;
static const CGFloat SNPSizeBadgeCornerRadius = 6.0;
static const CGFloat SNPSizeBadgeHeight = 22.0;
static const CGFloat SNPSizeBadgeHorizontalInset = 8.0;

CGRect SNPSelectionPixelRectForRegion(CGRect region,
                                      CGSize viewSize,
                                      CGSize sourcePixelSize,
                                      CGFloat fallbackScale) {
    if (viewSize.width <= 0.0 || viewSize.height <= 0.0 ||
        !isfinite(viewSize.width) || !isfinite(viewSize.height) ||
        CGRectIsNull(region) || CGRectIsEmpty(region) || !SNPMarkupRectIsFinite(region)) {
        return CGRectZero;
    }
    CGRect clipped = CGRectIntersection(region, CGRectMake(0.0, 0.0, viewSize.width, viewSize.height));
    if (CGRectIsNull(clipped) || CGRectIsEmpty(clipped)) {
        return CGRectZero;
    }
    CGFloat pixelWidth = sourcePixelSize.width;
    CGFloat pixelHeight = sourcePixelSize.height;
    if (!(pixelWidth > 0.0 && pixelHeight > 0.0 && isfinite(pixelWidth) && isfinite(pixelHeight))) {
        CGFloat scale = (fallbackScale > 0.0 && isfinite(fallbackScale)) ? fallbackScale : 1.0;
        pixelWidth = round(viewSize.width * scale);
        pixelHeight = round(viewSize.height * scale);
    }
    CGAffineTransform toPixels = CGAffineTransformMakeScale(pixelWidth / viewSize.width,
                                                            pixelHeight / viewSize.height);
    CGRect pixels = CGRectIntersection(CGRectIntegral(CGRectApplyAffineTransform(clipped, toPixels)),
                                       CGRectMake(0.0, 0.0, pixelWidth, pixelHeight));
    return CGRectIsNull(pixels) ? CGRectZero : pixels;
}

static BOOL SNPSizeBadgeConflicts(CGRect candidate, const CGRect *avoidRects, NSUInteger avoidCount) {
    if (!avoidRects || avoidCount == 0) return NO;
    for (NSUInteger i = 0; i < avoidCount; i++) {
        CGRect avoid = avoidRects[i];
        if (CGRectIsNull(avoid) || CGRectIsEmpty(avoid) || !SNPMarkupRectIsFinite(avoid)) continue;
        if (CGRectIntersectsRect(candidate, CGRectInset(avoid, -SNPSizeBadgeAvoidPadding, -SNPSizeBadgeAvoidPadding))) {
            return YES;
        }
    }
    return NO;
}

CGRect SNPComputeSizeBadgeFrame(CGRect screenBounds,
                                CGRect visibleFlipped,
                                CGRect selectionRect,
                                CGSize badgeSize,
                                const CGRect *avoidRects,
                                NSUInteger avoidCount,
                                BOOL *outInsideSelection) {
    if (outInsideSelection) *outInsideSelection = NO;
    CGFloat sw = CGRectGetWidth(screenBounds);
    CGFloat sh = CGRectGetHeight(screenBounds);
    CGFloat bw = ceil(MAX(1.0, badgeSize.width));
    CGFloat bh = ceil(MAX(1.0, badgeSize.height));
    if (!(sw > 0.0) || !(sh > 0.0) || CGRectIsNull(selectionRect) || CGRectIsEmpty(selectionRect) ||
        !SNPMarkupRectIsFinite(selectionRect)) {
        return CGRectZero;
    }

    CGRect sel = CGRectIntersection(selectionRect, screenBounds);
    if (CGRectIsNull(sel) || CGRectIsEmpty(sel)) {
        return CGRectZero;
    }

    CGRect visible = (CGRectIsNull(visibleFlipped) || CGRectIsEmpty(visibleFlipped))
        ? screenBounds
        : CGRectIntersection(screenBounds, visibleFlipped);
    if (CGRectIsNull(visible) || CGRectIsEmpty(visible)) visible = screenBounds;

    CGRect horizontalBounds = (CGRectGetWidth(visible) >= bw) ? visible : screenBounds;
    CGFloat marginX = MIN(SNPSizeBadgeScreenMargin, MAX(0.0, (CGRectGetWidth(horizontalBounds) - bw) * 0.5));
    CGFloat minX = CGRectGetMinX(horizontalBounds) + marginX;
    CGFloat maxX = MAX(minX, CGRectGetMaxX(horizontalBounds) - marginX - bw);

    CGFloat topInset = MAX(SNPSizeBadgeScreenMargin, CGRectGetMinY(visible));
    CGFloat minY = MIN(topInset, MAX(CGRectGetMinY(screenBounds), CGRectGetMaxY(screenBounds) - bh));
    CGFloat maxY = MAX(minY, CGRectGetMaxY(screenBounds) - SNPSizeBadgeScreenMargin - bh);

    // 1. Preferred: outside above the top-left corner of the selection.
    {
        CGFloat x = MAX(minX, MIN(maxX, round(CGRectGetMinX(sel))));
        CGFloat y = round(CGRectGetMinY(sel) - SNPSizeBadgeGap - bh);
        CGRect candidate = CGRectMake(x, y, bw, bh);
        if (y >= minY && y <= maxY && !SNPSizeBadgeConflicts(candidate, avoidRects, avoidCount)) {
            return candidate;
        }
    }

    // 2. Second choice: inside the top-left corner (minimal visual jump near menu bar/notch,
    //    fullscreen selections, or when the toolbar flips above a narrow selection).
    {
        CGFloat insideLeft = MAX(CGRectGetMinX(sel), CGRectGetMinX(visible)) + SNPSizeBadgeInsideInset;
        CGFloat insideTop = MAX(CGRectGetMinY(sel), CGRectGetMinY(visible)) + SNPSizeBadgeInsideInset;
        CGFloat x = MAX(minX, MIN(maxX, round(insideLeft)));
        CGFloat y = MAX(minY, MIN(maxY, round(insideTop)));
        CGRect candidate = CGRectMake(x, y, bw, bh);
        BOOL fitsInside = CGRectGetMinX(candidate) >= CGRectGetMinX(sel) + SNPSizeBadgeInsideInset - 0.5 &&
                          CGRectGetMaxX(candidate) <= CGRectGetMaxX(sel) - SNPSizeBadgeInsideInset + 0.5 &&
                          CGRectGetMinY(candidate) >= CGRectGetMinY(sel) + SNPSizeBadgeInsideInset - 0.5 &&
                          CGRectGetMaxY(candidate) <= CGRectGetMaxY(sel) - SNPSizeBadgeInsideInset + 0.5;
        if (fitsInside && !SNPSizeBadgeConflicts(candidate, avoidRects, avoidCount)) {
            if (outInsideSelection) *outInsideSelection = YES;
            return candidate;
        }
    }

    // 3. Third choice: outside below the bottom-left corner (small selections touching the top edge).
    {
        CGFloat x = MAX(minX, MIN(maxX, round(CGRectGetMinX(sel))));
        CGFloat y = round(CGRectGetMaxY(sel) + SNPSizeBadgeGap);
        CGRect candidate = CGRectMake(x, y, bw, bh);
        if (y >= minY && y <= maxY && !SNPSizeBadgeConflicts(candidate, avoidRects, avoidCount)) {
            return candidate;
        }
    }

    // 4. Fourth choice: beside the top-right or top-left edge (avoids a toolbar directly below a tiny selection).
    {
        CGFloat y = MAX(minY, MIN(maxY, round(CGRectGetMinY(sel))));
        CGFloat rightX = round(CGRectGetMaxX(sel) + SNPSizeBadgeGap);
        CGRect rightCandidate = CGRectMake(rightX, y, bw, bh);
        if (rightX >= minX && rightX <= maxX && !SNPSizeBadgeConflicts(rightCandidate, avoidRects, avoidCount)) {
            return rightCandidate;
        }
        CGFloat leftX = round(CGRectGetMinX(sel) - SNPSizeBadgeGap - bw);
        CGRect leftCandidate = CGRectMake(leftX, y, bw, bh);
        if (leftX >= minX && leftX <= maxX && !SNPSizeBadgeConflicts(leftCandidate, avoidRects, avoidCount)) {
            return leftCandidate;
        }
    }

    // 5. Clamped fallback inside/near top-left.
    CGFloat fallbackX = MAX(minX, MIN(maxX, round(CGRectGetMinX(sel) + SNPSizeBadgeInsideInset)));
    CGFloat fallbackY = MAX(minY, MIN(maxY, round(CGRectGetMinY(sel) + SNPSizeBadgeInsideInset)));
    CGRect fallback = CGRectMake(fallbackX, fallbackY, bw, bh);
    if (outInsideSelection) {
        *outInsideSelection = CGRectIntersectsRect(fallback, sel);
    }
    return fallback;
}

// Compute secondary style strip origin in flipped (top-left origin) target-screen coordinates.
// Keeps the primary toolbar fixed; prefers just below and leading-aligned to the active tool control,
// falling back to adjacent above or beside positions when near screen edges.
static CGPoint SNPMarkupComputeStyleStripOrigin(CGRect screenBounds, CGRect visibleFlipped,
                                                CGRect imageRect, CGRect primaryFrame,
                                                CGRect anchorFrame, CGSize stripSize) {
    CGFloat sw = CGRectGetWidth(screenBounds);
    CGFloat sh = CGRectGetHeight(screenBounds);
    CGFloat w = stripSize.width;
    CGFloat h = stripSize.height;

    CGFloat marginX = MIN(SNPMarkupScreenMargin, MAX(0.0, (sw - w) * 0.5));
    CGFloat minX = marginX;
    CGFloat maxX = MAX(minX, sw - marginX - w);
    CGFloat preferredX = (!CGRectIsEmpty(anchorFrame) && SNPMarkupRectIsFinite(anchorFrame))
        ? round(CGRectGetMinX(anchorFrame) - SNPMarkupToolbarEdgeInsetX)
        : round(CGRectGetMinX(primaryFrame));
    CGFloat x = MAX(minX, MIN(maxX, preferredX));

    CGFloat topInset = MAX(SNPMarkupScreenMargin, CGRectGetMinY(visibleFlipped));
    CGFloat safeTop = MIN(topInset, MAX(0.0, sh - h));
    CGFloat safeBottom = MAX(safeTop + h, sh - SNPMarkupScreenMargin);
    CGFloat maxY = MAX(safeTop, safeBottom - h);

    CGFloat belowY = round(CGRectGetMaxY(primaryFrame) + SNPMarkupStyleStripGap);
    CGFloat aboveY = round(CGRectGetMinY(primaryFrame) - SNPMarkupStyleStripGap - h);
    BOOL belowFits = (belowY + h <= safeBottom && belowY >= safeTop);
    BOOL aboveFits = (aboveY >= safeTop && aboveY + h <= safeBottom);

    // When the primary toolbar was pushed above the selection (near bottom edge), placing the strip
    // above the primary toolbar keeps it clear of the selection area; otherwise prefer below first.
    BOOL primaryAboveSelection = (!CGRectIsEmpty(imageRect) &&
                                  CGRectGetMaxY(primaryFrame) <= CGRectGetMinY(imageRect) + 1.0);
    if (primaryAboveSelection) {
        if (aboveFits) return CGPointMake(x, aboveY);
        if (belowFits) return CGPointMake(x, belowY);
    } else {
        if (belowFits) return CGPointMake(x, belowY);
        if (aboveFits) return CGPointMake(x, aboveY);
    }

    // Alternate safe position beside the primary toolbar if vertical space is constrained.
    CGFloat sideY = MAX(safeTop, MIN(maxY, round(CGRectGetMidY(primaryFrame) - h * 0.5)));
    CGFloat rightX = round(CGRectGetMaxX(primaryFrame) + SNPMarkupStyleStripGap);
    if (rightX + w <= sw - marginX) {
        return CGPointMake(rightX, sideY);
    }
    CGFloat leftX = round(CGRectGetMinX(primaryFrame) - SNPMarkupStyleStripGap - w);
    if (leftX >= marginX) {
        return CGPointMake(leftX, sideY);
    }

    return CGPointMake(x, MAX(safeTop, MIN(maxY, belowY)));
}

static CGRect SNPMarkupComputeDraftViewRect(CGPoint anchor,
                                            CGPoint current,
                                            CGRect imageRect,
                                            SNPMarkupShape shape,
                                            BOOL constrainCircle) {
    if (CGRectIsEmpty(imageRect)) return CGRectZero;

    CGFloat minX = CGRectGetMinX(imageRect);
    CGFloat maxX = CGRectGetMaxX(imageRect);
    CGFloat minY = CGRectGetMinY(imageRect);
    CGFloat maxY = CGRectGetMaxY(imageRect);

    CGFloat ax = MAX(minX, MIN(maxX, anchor.x));
    CGFloat ay = MAX(minY, MIN(maxY, anchor.y));
    CGFloat cx = MAX(minX, MIN(maxX, current.x));
    CGFloat cy = MAX(minY, MIN(maxY, current.y));

    if (shape != SNPMarkupShapeEllipse || !constrainCircle) {
        return CGRectMake(MIN(ax, cx), MIN(ay, cy), fabs(cx - ax), fabs(cy - ay));
    }

    CGFloat dx = cx - ax;
    CGFloat dy = cy - ay;
    CGFloat desiredSide = MAX(fabs(dx), fabs(dy));
    if (!(desiredSide > 0.0)) {
        return CGRectMake(ax, ay, 0.0, 0.0);
    }

    CGFloat signX = (dx < 0.0) ? -1.0 : ((dx > 0.0) ? 1.0 : ((maxX - ax > 0.0) ? 1.0 : -1.0));
    CGFloat signY = (dy < 0.0) ? -1.0 : ((dy > 0.0) ? 1.0 : ((maxY - ay > 0.0) ? 1.0 : -1.0));

    CGFloat availX = MAX(0.0, (signX > 0.0) ? (maxX - ax) : (ax - minX));
    CGFloat availY = MAX(0.0, (signY > 0.0) ? (maxY - ay) : (ay - minY));
    CGFloat side = MIN(desiredSide, MIN(availX, availY));
    if (!(side > 0.0)) {
        return CGRectMake(ax, ay, 0.0, 0.0);
    }

    CGFloat x = (signX > 0.0) ? ax : MAX(minX, ax - side);
    CGFloat y = (signY > 0.0) ? ay : MAX(minY, ay - side);
    return CGRectMake(x, y, side, side);
}

static CGFloat SNPMarkupStrokeWidthForRect(CGFloat strokeWidthPoints, CGRect markupRect) {
    if (!(strokeWidthPoints > 0.0) || !isfinite(strokeWidthPoints)) return 0.0;
    CGFloat maxStroke = MIN(CGRectGetWidth(markupRect), CGRectGetHeight(markupRect)) * 0.5;
    if (!(maxStroke > 0.0) || !isfinite(maxStroke)) return 0.0;
    return MIN(strokeWidthPoints, maxStroke);
}

@implementation SNPMarkupOutline

- (instancetype)initWithBounds:(CGRect)bounds
                    strokeWidth:(CGFloat)strokeWidth
                            rgb:(uint32_t)rgb
                          shape:(SNPMarkupShape)shape {
    self = [super init];
    if (!self) return nil;
    _bounds = bounds;
    _strokeWidth = strokeWidth;
    _rgb = rgb;
    _shape = shape;
    return self;
}

@end

static CGPoint SNPPathPoint(NSValue *value, CGRect rect) {
    CGPoint p = value.pointValue;
    return CGPointMake(rect.origin.x + p.x * rect.size.width, rect.origin.y + p.y * rect.size.height);
}

static CGFloat SNPPointDistance(CGPoint a, CGPoint b) {
    return hypot(a.x - b.x, a.y - b.y);
}

typedef NS_ENUM(NSInteger, SNPLineDrag) {
    SNPLineDragNew, SNPLineDragStart, SNPLineDragEnd, SNPLineDragBody
};

static CGRect SNPNormalizedPointBounds(NSArray<NSValue *> *points) {
    if (points.count == 0) return CGRectZero;
    CGPoint first = points.firstObject.pointValue;
    CGFloat minX = first.x, maxX = first.x;
    CGFloat minY = first.y, maxY = first.y;
    for (NSUInteger i = 1; i < points.count; i++) {
        CGPoint p = points[i].pointValue;
        if (p.x < minX) minX = p.x;
        if (p.x > maxX) maxX = p.x;
        if (p.y < minY) minY = p.y;
        if (p.y > maxY) maxY = p.y;
    }
    return CGRectMake(minX, minY, maxX - minX, maxY - minY);
}

@implementation SNPMarkupPath {
    CGRect _hitCacheRect;
    CGPathRef _cachedPath;
    CGPathRef _cachedHitPath;
#ifdef SNP_ENABLE_TEST_SUPPORT
    NSUInteger _hitCacheBuildCount;
#endif
}

- (instancetype)initWithPoints:(NSArray<NSValue *> *)points width:(CGFloat)width rgb:(uint32_t)rgb shape:(SNPMarkupShape)shape {
    NSArray<NSValue *> *copied = [points copy] ?: @[];
    self = [super initWithBounds:SNPNormalizedPointBounds(copied) strokeWidth:width rgb:rgb shape:shape];
    if (self) _points = copied;
    return self;
}

- (void)clearHitCache {
    if (_cachedPath) {
        CGPathRelease(_cachedPath);
        _cachedPath = NULL;
    }
    if (_cachedHitPath) {
        CGPathRelease(_cachedHitPath);
        _cachedHitPath = NULL;
    }
    _hitCacheRect = CGRectZero;
}

- (void)dealloc {
    [self clearHitCache];
}

#ifdef SNP_ENABLE_TEST_SUPPORT
- (NSUInteger)snpTestHitCacheBuildCount {
    return _hitCacheBuildCount;
}
#endif

- (CGPathRef)newPathInRect:(CGRect)rect scale:(CGFloat)scale {
    if (_points.count < 2) return NULL;
    CGMutablePathRef path = CGPathCreateMutable();
    if (!path) return NULL;
    CGPoint a = SNPPathPoint(_points.firstObject, rect), b = SNPPathPoint(_points.lastObject, rect);
    if (self.shape == SNPMarkupShapeArrow || self.shape == SNPMarkupShapeDoubleArrow) {
        CGFloat w = self.strokeWidth * scale;
        // Work along the local x axis. Shrink both heads together on short arrows.
        BOOL two = self.shape == SNPMarkupShapeDoubleArrow;
        CGFloat length = SNPPointDistance(a, b);
        CGFloat head = MIN(10*scale + 4*w, length * (two ? 0.4 : 0.68));
        CGFloat wing = head * 0.46, neck = MIN(w, wing * 0.45);
        CGFloat tail = neck * 0.23;
        CGAffineTransform transform = CGAffineTransformMakeTranslation(a.x, a.y);
        transform = CGAffineTransformRotate(transform, atan2(b.y-a.y, b.x-a.x));
        CGPathMoveToPoint(path, &transform, 0, 0);
        if (two) {
            CGPathAddLineToPoint(path, &transform, head, -wing);
            CGPathAddLineToPoint(path, &transform, head*0.76, -neck);
            CGPathAddQuadCurveToPoint(path, &transform, length/2, -tail, length-head*0.76, -neck);
        } else {
            CGPathAddLineToPoint(path, &transform, 0, -tail);
            CGPathAddLineToPoint(path, &transform, length-head*0.76, -neck);
        }
        CGPathAddLineToPoint(path, &transform, length-head, -wing);
        CGPathAddLineToPoint(path, &transform, length, 0);
        CGPathAddLineToPoint(path, &transform, length-head, wing);
        CGPathAddLineToPoint(path, &transform, length-head*0.76, neck);
        if (two) {
            CGPathAddQuadCurveToPoint(path, &transform, length/2, tail, head*0.76, neck);
            CGPathAddLineToPoint(path, &transform, head, wing);
        } else {
            CGPathAddLineToPoint(path, &transform, 0, tail);
        }
        CGPathCloseSubpath(path);
        return path;
    }
    CGPathMoveToPoint(path, NULL, a.x, a.y);
    for (NSUInteger i = 1; i + 1 < _points.count; i++) {
        CGPoint p = SNPPathPoint(_points[i], rect), q = SNPPathPoint(_points[i+1], rect);
        CGPathAddQuadCurveToPoint(path, NULL, p.x, p.y, (p.x+q.x)/2, (p.y+q.y)/2);
    }
    CGPathAddLineToPoint(path, NULL, b.x, b.y);
    return path;
}

- (BOOL)hitTestPoint:(CGPoint)p inRect:(CGRect)rect dragMode:(SNPLineDrag *)mode {
    if (_points.count < 2 || CGRectIsEmpty(rect) || !SNPMarkupRectIsFinite(rect)) return NO;
    if ((_cachedPath || _cachedHitPath) && !CGRectEqualToRect(_hitCacheRect, rect)) {
        [self clearHitCache];
    }
    BOOL isArrow = (self.shape == SNPMarkupShapeArrow || self.shape == SNPMarkupShapeDoubleArrow);
    CGFloat stroke = (isfinite(self.strokeWidth) && self.strokeWidth > 0.0) ? self.strokeWidth : 0.0;
    CGFloat halfHit = stroke * 0.5 + 5.0;
    CGFloat maxWing = isArrow ? (10.0 + 4.0 * stroke) * 0.46 : 0.0;
    CGFloat margin = MAX(9.0, maxWing + halfHit) + 1.0;
    CGRect norm = self.bounds;
    CGRect hitBounds = CGRectMake(
        rect.origin.x + norm.origin.x * rect.size.width - margin,
        rect.origin.y + norm.origin.y * rect.size.height - margin,
        norm.size.width * rect.size.width + 2.0 * margin,
        norm.size.height * rect.size.height + 2.0 * margin
    );
    if (!CGRectContainsPoint(hitBounds, p)) return NO;

    if (self.shape != SNPMarkupShapePen) {
        CGFloat da = SNPPointDistance(p, SNPPathPoint(_points.firstObject, rect));
        CGFloat db = SNPPointDistance(p, SNPPathPoint(_points.lastObject, rect));
        if (MIN(da, db) <= 9.0) {
            if (mode) *mode = da < db ? SNPLineDragStart : SNPLineDragEnd;
            return YES;
        }
    }

    if (!CGRectEqualToRect(_hitCacheRect, rect)) {
        [self clearHitCache];
        _hitCacheRect = rect;
#ifdef SNP_ENABLE_TEST_SUPPORT
        _hitCacheBuildCount++;
#endif
        CGPathRef curve = [self newPathInRect:rect scale:1.0];
        if (curve) {
            _cachedHitPath = CGPathCreateCopyByStrokingPath(curve, NULL, stroke + 10.0,
                                                            kCGLineCapRound, kCGLineJoinRound, 0);
            if (isArrow) {
                _cachedPath = curve;
            } else {
                CGPathRelease(curve);
            }
        }
    }

    BOOL hit = _cachedHitPath && CGPathContainsPoint(_cachedHitPath, NULL, p, false);
    if (!hit && isArrow && _cachedPath) {
        hit = CGPathContainsPoint(_cachedPath, NULL, p, false);
    }
    if (hit && mode) *mode = SNPLineDragBody;
    return hit;
}

- (void)drawInContext:(CGContextRef)c imageRect:(CGRect)rect scale:(CGFloat)scale {
    if (_points.count < 2) return;
    CGFloat w = self.strokeWidth * scale;
    NSColor *ink = [NSColor colorWithSRGBRed:((self.rgb >> 16) & 255)/255.0
                                      green:((self.rgb >> 8) & 255)/255.0
                                       blue:(self.rgb & 255)/255.0 alpha:1];
    CGContextSaveGState(c);
    CGContextSetFillColorWithColor(c, ink.CGColor);
    CGContextSetStrokeColorWithColor(c, ink.CGColor);
    CGContextSetLineWidth(c, w);
    CGContextSetLineCap(c, kCGLineCapRound);
    CGContextSetLineJoin(c, kCGLineJoinRound);
    CGPathRef curve = [self newPathInRect:rect scale:scale];
    if (curve) {
        CGContextAddPath(c, curve);
        CGPathRelease(curve);
        if (self.shape == SNPMarkupShapePen || self.shape == SNPMarkupShapeLine) CGContextStrokePath(c);
        else CGContextFillPath(c);
    }
    CGContextRestoreGState(c);
}
@end

static NSString *const SNPLineTypeKey = @"SnipTickLineType";
static SNPMarkupShape SNPSavedLineType(void) {
    NSInteger type = [NSUserDefaults.standardUserDefaults integerForKey:SNPLineTypeKey];
    return type >= SNPMarkupShapeLine && type <= SNPMarkupShapeDoubleArrow ? type : SNPMarkupShapeArrow;
}

static NSString *SNPLineSymbol(SNPMarkupShape type) {
    if (type == SNPMarkupShapeLine) return @"line.diagonal";
    if (type == SNPMarkupShapeDoubleArrow) return @"arrow.up.right.and.arrow.down.left";
    return @"arrow.up.right";
}

typedef NS_ENUM(NSInteger, SNPMarkupTool) {
    SNPMarkupToolNone = 0,
    SNPMarkupToolRectangle,
    SNPMarkupToolCircle,
    SNPMarkupToolRedact,
    SNPMarkupToolText,
    SNPMarkupToolLine,
    SNPMarkupToolPen,
};

typedef struct {
    CGFloat strokeWidth;
    uint32_t rgb;
} SNPMarkupStyle;

static NSString *SNPMarkupStyleKey(SNPMarkupTool tool) {
    switch (tool) {
        case SNPMarkupToolRectangle: return @"SnipTickRectangleMarkupStyle";
        case SNPMarkupToolLine: return @"SnipTickLineMarkupStyle";
        case SNPMarkupToolPen: return @"SnipTickPenMarkupStyle";
        case SNPMarkupToolCircle: return @"SnipTickCircleMarkupStyle";
        case SNPMarkupToolRedact: return nil;
        case SNPMarkupToolText: return nil;
        case SNPMarkupToolNone: return nil;
    }
    return nil;
}

static SNPMarkupStyle SNPMarkupSavedStyle(SNPMarkupTool tool) {
    SNPMarkupStyle style = { SNPMarkupDefaultStrokeWidth, SNPMarkupDefaultColorRGB };
    if (tool == SNPMarkupToolLine || tool == SNPMarkupToolPen) style.strokeWidth = 2;
    NSDictionary *saved = [NSUserDefaults.standardUserDefaults dictionaryForKey:SNPMarkupStyleKey(tool)];
    for (NSUInteger i = 0; i < SNPMarkupWidthPresetCount; i++) {
        if ([@(SNPMarkupWidthPresets[i]) isEqual:saved[@"strokeWidth"]]) {
            style.strokeWidth = SNPMarkupWidthPresets[i];
            break;
        }
    }
    for (NSUInteger i = 0; i < SNPMarkupColorPresetCount; i++) {
        if ([@(SNPMarkupColorPresets[i].rgb) isEqual:saved[@"rgb"]]) {
            style.rgb = SNPMarkupColorPresets[i].rgb;
            break;
        }
    }
    return style;
}

static NSString *const SNPMarkupRedactionStyleKey = @"SnipTickRedactionStyle";
static NSString *const SNPMarkupTextStyleKey = @"SnipTickTextMarkupStyle";

static SNPRedactionStyle SNPMarkupSavedRedactionStyle(void) {
    NSNumber *saved = [NSUserDefaults.standardUserDefaults objectForKey:SNPMarkupRedactionStyleKey];
    return [saved isEqual:@(SNPRedactionStyleSolid)] ? SNPRedactionStyleSolid : SNPRedactionStyleMosaic;
}

static void SNPMarkupLoadSavedTextStyle(NSString * __autoreleasing *outFontFamily,
                                        CGFloat *outFontSize,
                                        uint32_t *outRGB) {
    NSString *family = @"";
    CGFloat fontSize = SNPMarkupDefaultTextFontSize;
    uint32_t rgb = SNPMarkupDefaultTextColorRGB;

    NSDictionary *saved = [NSUserDefaults.standardUserDefaults dictionaryForKey:SNPMarkupTextStyleKey];
    if ([saved isKindOfClass:[NSDictionary class]]) {
        id savedFamily = saved[@"fontFamily"];
        if ([savedFamily isKindOfClass:[NSString class]] && ((NSString *)savedFamily).length > 0) {
            NSArray<NSString *> *installed = SNPMarkupAvailableLocalFontFamilies();
            if ([installed containsObject:(NSString *)savedFamily]) {
                family = (NSString *)savedFamily;
            }
        }
        id savedSize = saved[@"fontSize"];
        if ([savedSize isKindOfClass:[NSNumber class]]) {
            CGFloat candidate = ((NSNumber *)savedSize).doubleValue;
            for (NSNumber *preset in SNPMarkupTextFontSizePresets()) {
                if (fabs(preset.doubleValue - candidate) < 0.01) {
                    fontSize = preset.doubleValue;
                    break;
                }
            }
        }
        id savedRGB = saved[@"rgb"];
        if ([savedRGB isKindOfClass:[NSNumber class]]) {
            uint32_t candidate = ((NSNumber *)savedRGB).unsignedIntValue & 0xFFFFFFu;
            for (NSUInteger i = 0; i < SNPMarkupTextColorPresetCount; i++) {
                if (SNPMarkupTextColorPresets[i].rgb == candidate) {
                    rgb = candidate;
                    break;
                }
            }
        }
    }

    if (outFontFamily) *outFontFamily = family;
    if (outFontSize) *outFontSize = fontSize;
    if (outRGB) *outRGB = rgb;
}

static void SNPMarkupSaveTextStyle(NSString *fontFamily, CGFloat fontSize, uint32_t rgb) {
    [NSUserDefaults.standardUserDefaults setObject:@{
        @"fontFamily": fontFamily ?: @"",
        @"fontSize": @(fontSize),
        @"rgb": @(rgb & 0xFFFFFFu),
    } forKey:SNPMarkupTextStyleKey];
}

typedef NS_ENUM(NSInteger, SNPMarkupButtonRole) {
    SNPMarkupButtonRoleNeutral,
    SNPMarkupButtonRoleToggleAccent,
    SNPMarkupButtonRolePrimaryAccent,
};

@class SNPMarkupController;
@class SNPMarkupIconButton;

@interface SNPMarkupIconButtonCell : NSButtonCell
@end

@interface SNPMarkupIconButton : NSButton
@property (nonatomic) SNPMarkupButtonRole buttonRole;
@property (nonatomic) CGFloat buttonSideLength;
@property (nonatomic) BOOL accentSelected;
@property (nonatomic) BOOL colorOnlySelection;
@property (nonatomic) BOOL pendingEmphasis;
@property (nonatomic, readonly) BOOL isHovered;
@property (nonatomic, copy) void (^onRightClick)(void);
@property (nonatomic, copy) NSString *hint;
@property (nonatomic, copy) void (^onHoverChange)(SNPMarkupIconButton *button, BOOL hovering);
- (void)refreshAppearance;
@end

@implementation SNPMarkupIconButtonCell
- (void)setHighlighted:(BOOL)flag {
    if (self.highlighted == flag) return;
    [super setHighlighted:flag];
    NSView *view = self.controlView;
    if ([view isKindOfClass:[SNPMarkupIconButton class]]) {
        [(SNPMarkupIconButton *)view refreshAppearance];
        if (view.window) SNPButtonPress(view.layer, flag);
    } else {
        view.needsDisplay = YES;
    }
}
@end

@implementation SNPMarkupIconButton {
    BOOL _hovered;
    NSTrackingArea *_hoverTrackingArea;
    NSColor *_pillFillColor;
    NSColor *_pillBorderColor;
    CGFloat _pillBorderWidth;
}

+ (Class)cellClass {
    return [SNPMarkupIconButtonCell class];
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    self.wantsLayer = YES;
    _buttonSideLength = SNPMarkupButtonSize;
    self.bordered = NO;
    self.title = @"";
    self.imagePosition = NSImageOnly;
    self.imageScaling = NSImageScaleNone;
    self.refusesFirstResponder = NO;
    self.focusRingType = NSFocusRingTypeExterior;

    NSButtonCell *buttonCell = (NSButtonCell *)self.cell;
    buttonCell.highlightsBy = 0;
    buttonCell.showsStateBy = 0;
    buttonCell.imageDimsWhenDisabled = NO;

    [self refreshAppearance];
    return self;
}

- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }
- (BOOL)isHovered { return _hovered; }

- (NSEdgeInsets)alignmentRectInsets {
    return NSEdgeInsetsZero;
}

- (NSSize)intrinsicContentSize {
    return NSMakeSize(_buttonSideLength, _buttonSideLength);
}

- (void)setButtonSideLength:(CGFloat)buttonSideLength {
    if (fabs(_buttonSideLength - buttonSideLength) < 0.001) return;
    _buttonSideLength = buttonSideLength;
    [self invalidateIntrinsicContentSize];
}

- (void)setEnabled:(BOOL)enabled {
    [super setEnabled:enabled];
    if (!enabled) {
        _hovered = NO;
        [self.layer removeAnimationForKey:@"motion.press"];
    }
    [self refreshAppearance];
}

- (void)setHidden:(BOOL)hidden {
    [super setHidden:hidden];
    if (hidden) {
        if (self.onHoverChange) self.onHoverChange(self, NO);
        if (_hovered) {
            _hovered = NO;
            [self refreshAppearance];
        }
    }
}

- (void)setButtonRole:(SNPMarkupButtonRole)buttonRole {
    if (_buttonRole == buttonRole) return;
    _buttonRole = buttonRole;
    [self refreshAppearance];
}

- (void)setAccentSelected:(BOOL)accentSelected {
    if (_accentSelected == accentSelected) return;
    // Color-only buttons keep their independent press feedback when the selection changes.
    if (!_colorOnlySelection && self.window && !self.hidden && _buttonRole == SNPMarkupButtonRoleToggleAccent) {
        [self.layer removeAnimationForKey:@"motion.press"];
        [self.layer removeAnimationForKey:@"motion.deselect"];
        if (accentSelected) {
            if (!SNPReducedMotion()) {
                [self.layer addAnimation:SNPSpring(SNPTransform(self.layer, SNPToolSelect.scale, CGPointZero), SNPToolSelect)
                                  forKey:@"motion.select"];
            }
        } else {
            [self.layer removeAnimationForKey:@"motion.select"];
            CATransition *fade = [CATransition animation];
            fade.type = kCATransitionFade;
            fade.duration = SNPReducedMotion() ? SNPReducedMS / 1000.0 : 0.14;
            [self.layer addAnimation:fade forKey:@"motion.deselect"];
            if (!SNPReducedMotion()) {
                CAKeyframeAnimation *release = [CAKeyframeAnimation animationWithKeyPath:@"transform.scale"];
                CALayer *live = self.layer.presentationLayer;
                release.values = @[@(live ? live.transform.m11 : 1), @(SNPToolSelect.scale), @1];
                release.duration = fade.duration;
                release.calculationMode = kCAAnimationCubic;
                [self.layer addAnimation:release forKey:@"motion.select"];
            }
        }
    }
    _accentSelected = accentSelected;
    [self refreshAppearance];
}

- (void)setPendingEmphasis:(BOOL)pendingEmphasis {
    if (_pendingEmphasis == pendingEmphasis) return;
    if (pendingEmphasis && !SNPReducedMotion()) {
        CAKeyframeAnimation *pulse = [CAKeyframeAnimation animationWithKeyPath:@"transform.scale"];
        pulse.values = @[@0.9, @1.04, @1];
        pulse.duration = 0.24;
        [self.layer addAnimation:pulse forKey:@"motion.pending"];
    }
    _pendingEmphasis = pendingEmphasis;
    [self refreshAppearance];
}

- (void)setHint:(NSString *)hint {
    _hint = [hint copy];
    self.accessibilityHelp = hint;
}

- (void)updateTrackingAreas {
    [super updateTrackingAreas];
    if (_hoverTrackingArea) [self removeTrackingArea:_hoverTrackingArea];
    NSTrackingAreaOptions options = NSTrackingMouseEnteredAndExited |
                                    NSTrackingActiveAlways |
                                    NSTrackingInVisibleRect;
    _hoverTrackingArea = [[NSTrackingArea alloc] initWithRect:NSZeroRect options:options owner:self userInfo:nil];
    [self addTrackingArea:_hoverTrackingArea];
}

- (void)mouseEntered:(NSEvent *)event {
    if (self.onHoverChange) self.onHoverChange(self, YES);
    if (!self.enabled) return;
    _hovered = YES;
    [self refreshAppearance];
}

- (void)mouseExited:(NSEvent *)event {
    if (self.onHoverChange) self.onHoverChange(self, NO);
    if (!_hovered) return;
    _hovered = NO;
    [self refreshAppearance];
}

- (void)mouseDown:(NSEvent *)event {
    if (self.onHoverChange) self.onHoverChange(self, NO);
    [super mouseDown:event];
}

- (void)rightMouseDown:(NSEvent *)event {
    if (self.onRightClick) {
        self.onRightClick();
        return;
    }
    [super rightMouseDown:event];
}

- (void)drawFocusRingMask {
    NSRect ringRect = NSInsetRect(self.bounds, 1.0, 1.0);
    [[NSBezierPath bezierPathWithRoundedRect:ringRect
                                     xRadius:SNPMarkupButtonCornerRadius
                                     yRadius:SNPMarkupButtonCornerRadius] fill];
}

- (NSRect)focusRingMaskBounds {
    return self.bounds;
}

static void SNPMarkupResolveControlVisuals(NSAppearance *appearance,
                                           SNPMarkupButtonRole role,
                                           BOOL selected,
                                           BOOL enabled,
                                           BOOL hovered,
                                           BOOL pressed,
                                           NSColor * __autoreleasing *outFill,
                                           NSColor * __autoreleasing *outBorder,
                                           CGFloat *outBorderWidth,
                                           NSColor * __autoreleasing *outInk) {
    BOOL dark = SNPMarkupIsDarkAppearance(appearance);
    BOOL highContrast = NSWorkspace.sharedWorkspace.accessibilityDisplayShouldIncreaseContrast;

    NSColor *fill = nil;
    NSColor *border = nil;
    CGFloat borderWidth = highContrast ? 1.25 : 1.0;
    NSColor *ink = nil;

    if (!enabled) {
        ink = dark ? [NSColor colorWithWhite:1.0 alpha:0.26] : [NSColor colorWithWhite:0.0 alpha:0.25];
    } else if (role == SNPMarkupButtonRolePrimaryAccent) {
        fill = SNPMarkupFrameAccent(appearance);
        if (pressed || hovered) {
            fill = [fill blendedColorWithFraction:pressed ? 0.19 : 0.09
                                         ofColor:dark ? NSColor.whiteColor : NSColor.blackColor];
        }
        ink = dark ? SNPMarkupColorFromRGB(0x171334, 1) : NSColor.whiteColor;
        border = [ink colorWithAlphaComponent:highContrast ? 0.65 : 0.12];
    } else if (role == SNPMarkupButtonRoleToggleAccent && selected) {
        if (pressed) {
            fill = SNPMarkupAccentColor(appearance, dark ? 0.34 : 0.26);
            border = SNPMarkupAccentColor(appearance, highContrast ? 0.65 : (dark ? 0.42 : 0.36));
            ink = SNPMarkupAccentPressedInkColor(appearance);
        } else if (hovered) {
            fill = SNPMarkupAccentColor(appearance, dark ? 0.26 : 0.20);
            border = SNPMarkupAccentColor(appearance, highContrast ? 0.58 : (dark ? 0.36 : 0.32));
            ink = SNPMarkupAccentColor(appearance, 1.0);
        } else {
            fill = SNPMarkupAccentColor(appearance, dark ? 0.20 : 0.14);
            border = SNPMarkupAccentColor(appearance, highContrast ? 0.55 : (dark ? 0.32 : 0.26));
            ink = SNPMarkupAccentColor(appearance, 1.0);
        }
    } else {
        if (pressed) {
            fill = dark ? [NSColor colorWithWhite:1.0 alpha:0.18] : [NSColor colorWithWhite:0.0 alpha:0.12];
            ink = dark ? [NSColor colorWithWhite:1.0 alpha:0.98] : [NSColor colorWithWhite:0.0 alpha:0.95];
        } else if (hovered) {
            fill = dark ? [NSColor colorWithWhite:1.0 alpha:0.10] : [NSColor colorWithWhite:0.0 alpha:0.06];
            ink = dark ? [NSColor colorWithWhite:1.0 alpha:0.95] : [NSColor colorWithWhite:0.0 alpha:0.90];
        } else {
            ink = dark ? [NSColor colorWithWhite:1.0 alpha:0.84] : [NSColor colorWithWhite:0.0 alpha:0.76];
        }
        if (highContrast && (hovered || pressed)) {
            border = dark ? [NSColor colorWithWhite:1.0 alpha:0.35] : [NSColor colorWithWhite:0.0 alpha:0.30];
        }
    }

    if (outFill) *outFill = fill;
    if (outBorder) *outBorder = border;
    if (outBorderWidth) *outBorderWidth = borderWidth;
    if (outInk) *outInk = ink;
}

- (void)refreshAppearance {
    BOOL enabled = self.enabled;
    BOOL pressed = enabled && (self.isHighlighted || _pendingEmphasis);
    BOOL hovered = enabled && _hovered;

    NSColor *fill = nil;
    NSColor *border = nil;
    CGFloat borderWidth = 1.0;
    NSColor *ink = nil;
    SNPMarkupResolveControlVisuals(self.effectiveAppearance,
                                   _buttonRole,
                                   _accentSelected,
                                   enabled,
                                   hovered,
                                   pressed,
                                   &fill,
                                   &border,
                                   &borderWidth,
                                   &ink);

    _pillFillColor = fill;
    _pillBorderColor = border;
    _pillBorderWidth = borderWidth;
    self.contentTintColor = ink;
    self.needsDisplay = YES;
}

- (void)drawRect:(NSRect)dirtyRect {
    if (_pillFillColor || _pillBorderColor) {
        NSRect pillRect = NSInsetRect(self.bounds, 0.5, 0.5);
        NSBezierPath *path = [NSBezierPath bezierPathWithRoundedRect:pillRect
                                                             xRadius:SNPMarkupButtonCornerRadius
                                                             yRadius:SNPMarkupButtonCornerRadius];
        if (_pillFillColor) {
            [_pillFillColor setFill];
            [path fill];
        }
        if (_pillBorderColor) {
            [_pillBorderColor setStroke];
            path.lineWidth = _pillBorderWidth;
            [path stroke];
        }
    }
    [super drawRect:dirtyRect];
}

- (void)viewDidChangeEffectiveAppearance {
    [super viewDidChangeEffectiveAppearance];
    [self refreshAppearance];
}
@end

typedef NS_ENUM(NSInteger, SNPMarkupSwatchKind) {
    SNPMarkupSwatchKindThickness,
    SNPMarkupSwatchKindColor,
};

@interface SNPMarkupSwatchButton : SNPMarkupIconButton
@property (nonatomic) SNPMarkupSwatchKind swatchKind;
@property (nonatomic) CGFloat strokeWidth;
@property (nonatomic) uint32_t swatchRGB;
@property (nonatomic) BOOL swatchSelected;
@end

@implementation SNPMarkupSwatchButton

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    [self setButtonType:NSButtonTypePushOnPushOff];
    return self;
}

- (NSSize)intrinsicContentSize {
    return NSMakeSize(SNPMarkupSwatchSize, SNPMarkupSwatchSize);
}

- (void)setSwatchKind:(SNPMarkupSwatchKind)swatchKind {
    if (_swatchKind == swatchKind) return;
    _swatchKind = swatchKind;
    self.needsDisplay = YES;
}

- (void)setStrokeWidth:(CGFloat)strokeWidth {
    if (fabs(_strokeWidth - strokeWidth) < 0.001) return;
    _strokeWidth = strokeWidth;
    self.needsDisplay = YES;
}

- (void)setSwatchRGB:(uint32_t)swatchRGB {
    uint32_t masked = swatchRGB & 0xFFFFFFu;
    if (_swatchRGB == masked) return;
    _swatchRGB = masked;
    self.needsDisplay = YES;
}

- (void)setSwatchSelected:(BOOL)swatchSelected {
    NSControlStateValue targetState = swatchSelected ? NSControlStateValueOn : NSControlStateValueOff;
    if (_swatchSelected == swatchSelected && self.state == targetState) return;
    _swatchSelected = swatchSelected;
    self.state = targetState;
    self.needsDisplay = YES;
}

- (void)refreshAppearance {
    self.needsDisplay = YES;
}

- (CGFloat)thicknessDotDiameter {
    if (_strokeWidth <= 1.25) return 4.5;
    if (_strokeWidth <= 2.5) return 7.5;
    return 11.0;
}

- (void)drawRect:(NSRect)dirtyRect {
    (void)dirtyRect;
    NSAppearance *appearance = self.effectiveAppearance;
    BOOL dark = SNPMarkupIsDarkAppearance(appearance);
    BOOL highContrast = NSWorkspace.sharedWorkspace.accessibilityDisplayShouldIncreaseContrast;
    BOOL enabled = self.enabled;
    BOOL pressed = enabled && self.isHighlighted;
    BOOL hovered = enabled && self.isHovered;
    NSRect bounds = self.bounds;
    NSRect pillRect = NSInsetRect(bounds, 0.5, 0.5);

    if (_swatchKind == SNPMarkupSwatchKindThickness) {
        NSColor *fill = nil;
        NSColor *border = nil;
        CGFloat borderWidth = highContrast ? 1.25 : 1.0;
        NSColor *dotColor = nil;

        if (_swatchSelected) {
            if (pressed) {
                fill = SNPMarkupAccentColor(appearance, dark ? 0.34 : 0.26);
                border = SNPMarkupAccentColor(appearance, highContrast ? 0.65 : (dark ? 0.42 : 0.36));
                dotColor = SNPMarkupAccentPressedInkColor(appearance);
            } else if (hovered) {
                fill = SNPMarkupAccentColor(appearance, dark ? 0.26 : 0.20);
                border = SNPMarkupAccentColor(appearance, highContrast ? 0.58 : (dark ? 0.36 : 0.32));
                dotColor = SNPMarkupAccentColor(appearance, 1.0);
            } else {
                fill = SNPMarkupAccentColor(appearance, dark ? 0.20 : 0.14);
                border = SNPMarkupAccentColor(appearance, highContrast ? 0.55 : (dark ? 0.32 : 0.26));
                dotColor = SNPMarkupAccentColor(appearance, 1.0);
            }
        } else {
            if (pressed) {
                fill = dark ? [NSColor colorWithWhite:1.0 alpha:0.18] : [NSColor colorWithWhite:0.0 alpha:0.12];
                dotColor = dark ? [NSColor colorWithWhite:1.0 alpha:0.98] : [NSColor colorWithWhite:0.0 alpha:0.95];
            } else if (hovered) {
                fill = dark ? [NSColor colorWithWhite:1.0 alpha:0.10] : [NSColor colorWithWhite:0.0 alpha:0.06];
                dotColor = dark ? [NSColor colorWithWhite:1.0 alpha:0.94] : [NSColor colorWithWhite:0.0 alpha:0.88];
            } else {
                dotColor = dark ? [NSColor colorWithWhite:1.0 alpha:0.80] : [NSColor colorWithWhite:0.0 alpha:0.72];
            }
            if (highContrast && (hovered || pressed)) {
                border = dark ? [NSColor colorWithWhite:1.0 alpha:0.35] : [NSColor colorWithWhite:0.0 alpha:0.30];
            }
        }

        if (fill || border) {
            NSBezierPath *pill = [NSBezierPath bezierPathWithRoundedRect:pillRect
                                                                 xRadius:SNPMarkupButtonCornerRadius
                                                                 yRadius:SNPMarkupButtonCornerRadius];
            if (fill) {
                [fill setFill];
                [pill fill];
            }
            if (border) {
                [border setStroke];
                pill.lineWidth = borderWidth;
                [pill stroke];
            }
        }

        CGFloat diameter = [self thicknessDotDiameter];
        NSRect dotRect = NSMakeRect(NSMidX(bounds) - diameter * 0.5,
                                    NSMidY(bounds) - diameter * 0.5,
                                    diameter, diameter);
        [dotColor setFill];
        [[NSBezierPath bezierPathWithOvalInRect:dotRect] fill];
        return;
    }

    // Color swatch
    if (!_swatchSelected && (hovered || pressed)) {
        NSColor *fill = pressed
            ? (dark ? [NSColor colorWithWhite:1.0 alpha:0.18] : [NSColor colorWithWhite:0.0 alpha:0.12])
            : (dark ? [NSColor colorWithWhite:1.0 alpha:0.10] : [NSColor colorWithWhite:0.0 alpha:0.06]);
        NSBezierPath *pill = [NSBezierPath bezierPathWithRoundedRect:pillRect
                                                             xRadius:SNPMarkupButtonCornerRadius
                                                             yRadius:SNPMarkupButtonCornerRadius];
        [fill setFill];
        [pill fill];
        if (highContrast) {
            NSColor *border = dark ? [NSColor colorWithWhite:1.0 alpha:0.35] : [NSColor colorWithWhite:0.0 alpha:0.30];
            [border setStroke];
            pill.lineWidth = 1.25;
            [pill stroke];
        }
    } else if (_swatchSelected && pressed) {
        NSColor *fill = SNPMarkupAccentColor(appearance, dark ? 0.22 : 0.16);
        NSBezierPath *pill = [NSBezierPath bezierPathWithRoundedRect:pillRect
                                                             xRadius:SNPMarkupButtonCornerRadius
                                                             yRadius:SNPMarkupButtonCornerRadius];
        [fill setFill];
        [pill fill];
    }

    if (_swatchSelected) {
        CGFloat ringWidth = highContrast ? 2.0 : 1.75;
        NSRect ringRect = NSInsetRect(bounds, 2.0, 2.0);
        NSBezierPath *ring = [NSBezierPath bezierPathWithOvalInRect:ringRect];
        ring.lineWidth = ringWidth;
        NSColor *ringColor = pressed ? SNPMarkupAccentPressedInkColor(appearance) : SNPMarkupAccentColor(appearance, 1.0);
        [ringColor setStroke];
        [ring stroke];
    }

    CGFloat dotDiameter = 14.0;
    NSRect dotRect = NSMakeRect(NSMidX(bounds) - dotDiameter * 0.5,
                                NSMidY(bounds) - dotDiameter * 0.5,
                                dotDiameter, dotDiameter);
    [SNPMarkupColorFromRGB(_swatchRGB, 1.0) setFill];
    [[NSBezierPath bezierPathWithOvalInRect:dotRect] fill];

    CGFloat lum = SNPMarkupRelativeLuminance(_swatchRGB);
    NSColor *swatchBorder = nil;
    if (dark) {
        if (lum < 0.20) {
            swatchBorder = [NSColor colorWithWhite:1.0 alpha:(highContrast ? 0.65 : 0.42)];
        } else {
            swatchBorder = [NSColor colorWithWhite:1.0 alpha:(highContrast ? 0.36 : 0.16)];
        }
    } else {
        if (lum > 0.85) {
            swatchBorder = [NSColor colorWithWhite:0.0 alpha:(highContrast ? 0.55 : 0.30)];
        } else if (lum > 0.65) {
            swatchBorder = [NSColor colorWithWhite:0.0 alpha:(highContrast ? 0.40 : 0.18)];
        } else {
            swatchBorder = [NSColor colorWithWhite:0.0 alpha:(highContrast ? 0.32 : 0.12)];
        }
    }
    NSBezierPath *dotBorder = [NSBezierPath bezierPathWithOvalInRect:NSInsetRect(dotRect, 0.5, 0.5)];
    dotBorder.lineWidth = 1.0;
    [swatchBorder setStroke];
    [dotBorder stroke];
}
@end

@interface SNPMarkupRootView : NSView
@end

@implementation SNPMarkupRootView
- (BOOL)isFlipped { return YES; }
- (BOOL)isOpaque { return NO; }
@end

typedef NS_OPTIONS(NSUInteger, SNPMarkupResizeEdges) {
    SNPMarkupResizeNone   = 0,
    SNPMarkupResizeLeft   = 1 << 0,
    SNPMarkupResizeRight  = 1 << 1,
    SNPMarkupResizeTop    = 1 << 2,
    SNPMarkupResizeBottom = 1 << 3,
};

static const CGFloat SNPRegionHandleOutset = 2.0;
static const CGFloat SNPRegionHandleThickness = 4.0;
static const CGFloat SNPRegionHandleHighContrastThickness = 4.4;
static const CGFloat SNPRegionHandleActiveThickness = 4.6;
static const CGFloat SNPRegionHandleHighContrastActiveThickness = 4.8;
static const CGFloat SNPRegionHandleCoreWidth = 2.2;
static const CGFloat SNPRegionHandleActiveCoreWidth = 2.6;
static const CGFloat SNPRegionHandleCornerArmLength = 12.0;
static const CGFloat SNPRegionHandleCornerMinArmLength = 1.5;
static const CGFloat SNPRegionHandleCornerShrinkThreshold = 24.0;
static const CGFloat SNPRegionHandleMidLength = 18.0;
static const CGFloat SNPRegionHandleMidMinSpan = 48.0;
static const CGFloat SNPRegionEdgeHighlightThickness = 2.5;
static const CGFloat SNPRegionEdgeHighlightActiveThickness = 3.0;
static const float   SNPRegionHandleDimmedOpacity = 0.28f;
static NSString *const SNPRegionGripHoverAnimation = @"SnipTickRegionGripHover";
static NSString *const SNPRegionEdgeHoverAnimation = @"SnipTickRegionEdgeHover";

static const SNPMarkupResizeEdges SNPRegionEdgeFlags[] = {
    SNPMarkupResizeLeft, SNPMarkupResizeRight, SNPMarkupResizeTop, SNPMarkupResizeBottom,
};

static const SNPMarkupResizeEdges SNPRegionCornerFlags[] = {
    SNPMarkupResizeTop | SNPMarkupResizeLeft,
    SNPMarkupResizeTop | SNPMarkupResizeRight,
    SNPMarkupResizeBottom | SNPMarkupResizeLeft,
    SNPMarkupResizeBottom | SNPMarkupResizeRight,
};

static CGPathRef SNPCreateRegionCornerPath(NSUInteger cornerIndex, CGFloat armX, CGFloat armY) {
    CGMutablePathRef path = CGPathCreateMutable();
    switch (cornerIndex) {
        case 0: // Top-Left in unflipped coords: elbow at (0, armY)
            CGPathMoveToPoint(path, NULL, 0.0, 0.0);
            CGPathAddLineToPoint(path, NULL, 0.0, armY);
            CGPathAddLineToPoint(path, NULL, armX, armY);
            break;
        case 1: // Top-Right in unflipped coords: elbow at (armX, armY)
            CGPathMoveToPoint(path, NULL, 0.0, armY);
            CGPathAddLineToPoint(path, NULL, armX, armY);
            CGPathAddLineToPoint(path, NULL, armX, 0.0);
            break;
        case 2: // Bottom-Left in unflipped coords: elbow at (0, 0)
            CGPathMoveToPoint(path, NULL, 0.0, armY);
            CGPathAddLineToPoint(path, NULL, 0.0, 0.0);
            CGPathAddLineToPoint(path, NULL, armX, 0.0);
            break;
        default: // Bottom-Right in unflipped coords: elbow at (armX, 0)
            CGPathMoveToPoint(path, NULL, 0.0, 0.0);
            CGPathAddLineToPoint(path, NULL, armX, 0.0);
            CGPathAddLineToPoint(path, NULL, armX, armY);
            break;
    }
    return path;
}

@interface SNPRegionHandlesLayer ()
- (void)setHighlightedEdges:(SNPMarkupResizeEdges)edges dragging:(BOOL)dragging;
@end

@implementation SNPRegionHandlesLayer {
    CALayer *_edgeHighlights[4];     // Left, right, top, bottom.
    CALayer *_edgeHandles[4];
    CAShapeLayer *_cornerHandles[4]; // Top left, top right, bottom left, bottom right.
    CAShapeLayer *_cornerHandleCores[4];
    CGRect _selectionRect;
    CGRect _viewport;
    NSAppearance *_appearance;
    CGColorRef _accentColor;
    CGColorRef _accentActiveColor;
    BOOL _highContrast;
    SNPMarkupResizeEdges _regionHighlightedEdges;
    BOOL _regionDragging;
    CGSize _cachedCornerArmSize;
}

- (instancetype)init {
    self = [super init];
    if (!self) return nil;
    self.hidden = YES;

    CGColorRef blackShadow = NSColor.blackColor.CGColor;
    CGColorRef whiteCore = [NSColor colorWithWhite:1.0 alpha:0.98].CGColor;

    for (NSUInteger i = 0; i < 4; i++) {
        CALayer *highlight = [CALayer layer];
        highlight.hidden = YES;
        highlight.cornerRadius = 0.5;
        highlight.shadowColor = blackShadow;
        highlight.shadowOffset = CGSizeZero;
        highlight.shadowRadius = 2.0;
        [self addSublayer:highlight];
        _edgeHighlights[i] = highlight;
    }

    for (NSUInteger i = 0; i < 4; i++) {
        CAShapeLayer *outer = [CAShapeLayer layer];
        outer.hidden = YES;
        outer.fillColor = nil;
        outer.lineCap = kCALineCapRound;
        outer.lineJoin = kCALineJoinRound;
        outer.masksToBounds = NO;
        outer.shadowColor = blackShadow;
        outer.shadowOffset = CGSizeMake(0.0, -0.5);
        outer.shadowRadius = 2.0;

        CAShapeLayer *core = [CAShapeLayer layer];
        core.fillColor = nil;
        core.strokeColor = whiteCore;
        core.lineCap = kCALineCapRound;
        core.lineJoin = kCALineJoinRound;
        core.masksToBounds = NO;
        [outer addSublayer:core];

        [self addSublayer:outer];
        _cornerHandles[i] = outer;
        _cornerHandleCores[i] = core;
    }

    for (NSUInteger i = 0; i < 4; i++) {
        CALayer *capsule = [CALayer layer];
        capsule.hidden = YES;
        capsule.backgroundColor = whiteCore;
        capsule.shadowColor = blackShadow;
        capsule.shadowOffset = CGSizeMake(0.0, -0.5);
        capsule.shadowRadius = 2.0;
        [self addSublayer:capsule];
        _edgeHandles[i] = capsule;
    }

    return self;
}

- (void)dealloc {
    if (_accentColor) CGColorRelease(_accentColor);
    if (_accentActiveColor) CGColorRelease(_accentActiveColor);
}

- (void)updateForSelectionRect:(CGRect)rect appearance:(NSAppearance *)appearance scale:(CGFloat)scale {
    BOOL appearanceChanged = _appearance != appearance || !_accentColor;
    BOOL highContrast = NSWorkspace.sharedWorkspace.accessibilityDisplayShouldIncreaseContrast;
    if (CGRectEqualToRect(_selectionRect, rect) && CGRectEqualToRect(_viewport, self.bounds) &&
        !appearanceChanged && _highContrast == highContrast && self.contentsScale == scale) {
        return;
    }

    _selectionRect = rect;
    _viewport = self.bounds;
    _highContrast = highContrast;
    if (appearanceChanged) {
        _appearance = appearance;
        CGColorRef accent = CGColorRetain(SNPMarkupFrameAccent(appearance).CGColor);
        CGColorRef active = CGColorRetain(SNPMarkupAccentPressedInkColor(appearance).CGColor);
        if (_accentColor) CGColorRelease(_accentColor);
        if (_accentActiveColor) CGColorRelease(_accentActiveColor);
        _accentColor = accent;
        _accentActiveColor = active;
    }

    if (self.contentsScale != scale) {
        self.contentsScale = scale;
        for (NSUInteger i = 0; i < 4; i++) {
            _edgeHighlights[i].contentsScale = scale;
            _cornerHandles[i].contentsScale = scale;
            _cornerHandleCores[i].contentsScale = scale;
            _edgeHandles[i].contentsScale = scale;
        }
    }
    [self layoutRegionHandles];
}

- (void)setHighlightedEdges:(SNPMarkupResizeEdges)edges dragging:(BOOL)dragging {
    if (_regionHighlightedEdges == edges && _regionDragging == dragging) return;
    SNPMarkupResizeEdges previous = _regionHighlightedEdges;
    BOOL wasDragging = _regionDragging;
    _regionHighlightedEdges = edges;
    _regionDragging = dragging;
    [self layoutRegionHandles];

    BOOL animateHover = !self.hidden && !dragging && !wasDragging &&
        !NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion;
    for (NSUInteger i = 0; i < 4; i++) {
        // Leave any shared edge's fade intact when moving between an edge and its corner.
        if (!(edges & SNPRegionEdgeFlags[i]) || !animateHover) {
            [_edgeHighlights[i] removeAnimationForKey:SNPRegionEdgeHoverAnimation];
        } else if (!(previous & SNPRegionEdgeFlags[i])) {
            CABasicAnimation *fade = [CABasicAnimation animationWithKeyPath:@"opacity"];
            fade.fromValue = @0.0;
            fade.toValue = @1.0;
            fade.duration = 0.12;
            fade.timingFunction = [CAMediaTimingFunction functionWithName:kCAMediaTimingFunctionEaseOut];
            [_edgeHighlights[i] addAnimation:fade forKey:SNPRegionEdgeHoverAnimation];
        }

        [_cornerHandles[i] removeAnimationForKey:SNPRegionGripHoverAnimation];
        [_edgeHandles[i] removeAnimationForKey:SNPRegionGripHoverAnimation];
        if (!animateHover || edges == previous) continue;

        CALayer *grip = nil;
        if (edges == SNPRegionCornerFlags[i]) grip = _cornerHandles[i];
        else if (edges == SNPRegionEdgeFlags[i]) grip = _edgeHandles[i];
        if (!grip || grip.hidden) continue;

        CAKeyframeAnimation *bounce = [CAKeyframeAnimation animationWithKeyPath:@"transform.scale"];
        bounce.values = @[@0.9, @1.035, @1.0];
        bounce.keyTimes = @[@0.0, @0.65, @1.0];
        bounce.duration = 0.15;
        bounce.timingFunctions = @[
            [CAMediaTimingFunction functionWithName:kCAMediaTimingFunctionEaseOut],
            [CAMediaTimingFunction functionWithName:kCAMediaTimingFunctionEaseInEaseOut],
        ];
        [grip addAnimation:bounce forKey:SNPRegionGripHoverAnimation];
    }
}

- (void)layoutRegionHandles {
    if (CGRectIsEmpty(_selectionRect)) {
        self.hidden = YES;
        for (NSUInteger i = 0; i < 4; i++) {
            _edgeHighlights[i].hidden = YES;
            _cornerHandles[i].hidden = YES;
            _edgeHandles[i].hidden = YES;
        }
        return;
    }

    self.hidden = NO;
    BOOL dark = SNPMarkupIsDarkAppearance(_appearance);
    BOOL highContrast = _highContrast;
    CGFloat left = CGRectGetMinX(_selectionRect);
    CGFloat right = CGRectGetMaxX(_selectionRect);
    CGFloat bottom = CGRectGetMinY(_selectionRect);
    CGFloat top = CGRectGetMaxY(_selectionRect);
    CGFloat width = CGRectGetWidth(_selectionRect);
    CGFloat height = CGRectGetHeight(_selectionRect);
    CGFloat midX = CGRectGetMidX(_selectionRect);
    CGFloat midY = CGRectGetMidY(_selectionRect);
    // Bring the grips into view where the selection meets a display edge.
    CGRect bounds = self.bounds;
    CGFloat insetX = MIN(1.0, width / 5.0), insetY = MIN(1.0, height / 5.0);
    CGFloat leftGrip = MAX(left - SNPRegionHandleOutset, CGRectGetMinX(bounds) + insetX);
    CGFloat rightGrip = MIN(right + SNPRegionHandleOutset, CGRectGetMaxX(bounds) - insetX);
    CGFloat topGrip = MIN(top + SNPRegionHandleOutset, CGRectGetMaxY(bounds) - insetY);
    CGFloat bottomGrip = MAX(bottom - SNPRegionHandleOutset, CGRectGetMinY(bounds) + insetY);

    SNPMarkupResizeEdges hl = _regionHighlightedEdges;
    BOOL dragging = _regionDragging;
    BOOL isCornerTarget = ((hl & (SNPMarkupResizeLeft | SNPMarkupResizeRight)) != 0) &&
                          ((hl & (SNPMarkupResizeTop | SNPMarkupResizeBottom)) != 0);
    BOOL isEdgeTarget = (hl != SNPMarkupResizeNone) && !isCornerTarget;

    // 1. Edge highlight bars along hovered/dragged side(s).
    CGFloat inward = highContrast ? 1.0 : 0.5;
    CGFloat barThick = (dragging || highContrast) ? SNPRegionEdgeHighlightActiveThickness : SNPRegionEdgeHighlightThickness;
    CGFloat outward = barThick - inward;
    CGFloat extLeft = (hl & SNPMarkupResizeLeft) ? outward : inward;
    CGFloat extRight = (hl & SNPMarkupResizeRight) ? outward : inward;
    CGFloat extTop = (hl & SNPMarkupResizeTop) ? outward : inward;
    CGFloat extBottom = (hl & SNPMarkupResizeBottom) ? outward : inward;

    const CGRect edgeHighlightFrames[4] = {
        CGRectMake(left - outward, bottom - extBottom, barThick, height + extBottom + extTop),
        CGRectMake(right - inward, bottom - extBottom, barThick, height + extBottom + extTop),
        CGRectMake(left - extLeft, top - inward, width + extLeft + extRight, barThick),
        CGRectMake(left - extLeft, bottom - outward, width + extLeft + extRight, barThick),
    };
    CGColorRef edgeHighlightColor = dragging ? _accentActiveColor : _accentColor;
    float edgeHighlightShadow = dark ? 0.52f : 0.35f;
    for (NSUInteger i = 0; i < 4; i++) {
        BOOL active = (hl & SNPRegionEdgeFlags[i]) != 0;
        _edgeHighlights[i].hidden = !active;
        if (active) {
            _edgeHighlights[i].frame = edgeHighlightFrames[i];
            _edgeHighlights[i].backgroundColor = edgeHighlightColor;
            _edgeHighlights[i].shadowOpacity = edgeHighlightShadow;
        }
    }

    // 2. Four short L-shaped corner brackets outside the frame, shortened below 24pt.
    CGFloat armX = (width < SNPRegionHandleCornerShrinkThreshold)
        ? MAX(SNPRegionHandleCornerMinArmLength, MIN(SNPRegionHandleCornerArmLength, width * 0.5 - 0.5))
        : SNPRegionHandleCornerArmLength;
    CGFloat armY = (height < SNPRegionHandleCornerShrinkThreshold)
        ? MAX(SNPRegionHandleCornerMinArmLength, MIN(SNPRegionHandleCornerArmLength, height * 0.5 - 0.5))
        : SNPRegionHandleCornerArmLength;
    BOOL rebuildPaths = fabs(armX - _cachedCornerArmSize.width) > 0.001 ||
                        fabs(armY - _cachedCornerArmSize.height) > 0.001;
    if (rebuildPaths) {
        _cachedCornerArmSize = CGSizeMake(armX, armY);
    }

    const CGRect cornerFrames[4] = {
        CGRectMake(leftGrip, topGrip - armY, armX, armY),
        CGRectMake(rightGrip - armX, topGrip - armY, armX, armY),
        CGRectMake(leftGrip, bottomGrip, armX, armY),
        CGRectMake(rightGrip - armX, bottomGrip, armX, armY),
    };
    CGFloat restingThickness = highContrast ? SNPRegionHandleHighContrastThickness : SNPRegionHandleThickness;
    CGFloat activeThickness = highContrast ? SNPRegionHandleHighContrastActiveThickness : SNPRegionHandleActiveThickness;

    for (NSUInteger i = 0; i < 4; i++) {
        CAShapeLayer *outer = _cornerHandles[i];
        CAShapeLayer *core = _cornerHandleCores[i];
        BOOL active = isCornerTarget && (hl == SNPRegionCornerFlags[i]);
        outer.hidden = NO;
        outer.frame = cornerFrames[i];
        core.frame = outer.bounds;
        if (rebuildPaths) {
            CGPathRef path = SNPCreateRegionCornerPath(i, armX, armY);
            outer.path = path;
            core.path = path;
            CGPathRelease(path);
        }
        outer.lineWidth = active ? activeThickness : restingThickness;
        core.lineWidth = active ? SNPRegionHandleActiveCoreWidth : SNPRegionHandleCoreWidth;
        outer.strokeColor = (active && dragging) ? _accentActiveColor : _accentColor;
        outer.opacity = dragging ? (active ? 1.0f : SNPRegionHandleDimmedOpacity) : 1.0f;
        outer.shadowOpacity = active ? 0.55f : 0.42f;
    }

    // 3. Four short mid-edge capsules, omitted on edges shorter than 48pt.
    BOOL showVerticalMid = (height >= SNPRegionHandleMidMinSpan);
    BOOL showHorizontalMid = (width >= SNPRegionHandleMidMinSpan);
    const BOOL showMid[4] = { showVerticalMid, showVerticalMid, showHorizontalMid, showHorizontalMid };

    for (NSUInteger i = 0; i < 4; i++) {
        CALayer *capsule = _edgeHandles[i];
        if (!showMid[i]) {
            capsule.hidden = YES;
            continue;
        }
        BOOL active = isEdgeTarget && (hl == SNPRegionEdgeFlags[i]);
        CGFloat thick = active ? activeThickness : restingThickness;
        CGFloat halfThick = thick * 0.5;
        CGFloat halfLen = SNPRegionHandleMidLength * 0.5;
        CGRect frame;
        switch (i) {
            case 0: // Left
                frame = CGRectMake(leftGrip - halfThick, midY - halfLen, thick, SNPRegionHandleMidLength);
                break;
            case 1: // Right
                frame = CGRectMake(rightGrip - halfThick, midY - halfLen, thick, SNPRegionHandleMidLength);
                break;
            case 2: // Top
                frame = CGRectMake(midX - halfLen, topGrip - halfThick, SNPRegionHandleMidLength, thick);
                break;
            default: // Bottom
                frame = CGRectMake(midX - halfLen, bottomGrip - halfThick, SNPRegionHandleMidLength, thick);
                break;
        }
        capsule.hidden = NO;
        capsule.frame = frame;
        capsule.cornerRadius = halfThick;
        capsule.borderWidth = active ? 1.0 : (highContrast ? 1.0 : 0.8);
        capsule.borderColor = (active && dragging) ? _accentActiveColor : _accentColor;
        capsule.opacity = dragging ? (active ? 1.0f : SNPRegionHandleDimmedOpacity) : 1.0f;
        capsule.shadowOpacity = active ? 0.55f : 0.42f;
    }
}

@end

@interface SNPMarkupBackdropView : NSView
- (void)setFrozenImage:(id)image;
- (void)configureWithImage:(CGImageRef)image imageRectInParent:(CGRect)imageRect parentView:(NSView *)parentView scale:(CGFloat)scale;
- (void)setRegionHandlesVisible:(BOOL)visible
               highlightedEdges:(SNPMarkupResizeEdges)highlightedEdges
                       dragging:(BOOL)dragging;
- (void)refreshAppearance;
- (void)clearImage;
@end

@implementation SNPMarkupBackdropView {
    CALayer *_frozenLayer;
    CALayer *_shade[4];
    CALayer *_imageLayer;
    CALayer *_shadowOutline;
    CALayer *_accentOutline;
    SNPRegionHandlesLayer *_regionHandles;
    CGRect _imageRect;
    CGColorRef _accentColor;
    BOOL _regionHandlesVisible;
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    CALayer *root = [CALayer layer];
    root.masksToBounds = YES;
    self.layer = root;
    self.wantsLayer = YES;

    CGColorRef shadeColor = SNPSelectionShadeColor().CGColor;
    for (NSUInteger i = 0; i < 4; i++) {
        _shade[i] = [CALayer layer];
        _shade[i].backgroundColor = shadeColor;
        [root addSublayer:_shade[i]];
    }

    _imageLayer = [CALayer layer];
    _imageLayer.contentsGravity = kCAGravityResize;
    _imageLayer.minificationFilter = kCAFilterTrilinear;
    _imageLayer.hidden = YES;
    [root addSublayer:_imageLayer];

    _shadowOutline = [CALayer layer];
    _shadowOutline.borderColor = [NSColor colorWithWhite:0 alpha:0.55].CGColor;
    _shadowOutline.borderWidth = 2.0;
    [root addSublayer:_shadowOutline];

    _accentOutline = [CALayer layer];
    [root addSublayer:_accentOutline];

    _regionHandles = [SNPRegionHandlesLayer layer];
    [root addSublayer:_regionHandles];

    [self refreshAppearance];
    return self;
}

- (void)dealloc {
    if (_accentColor) CGColorRelease(_accentColor);
}

- (BOOL)isFlipped { return NO; }
- (BOOL)isOpaque { return NO; }
- (NSView *)hitTest:(NSPoint)point { return nil; }

- (void)setFrameSize:(NSSize)newSize {
    [super setFrameSize:newSize];
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    [self layoutLayers];
    [CATransaction commit];
}

- (void)configureWithImage:(CGImageRef)image imageRectInParent:(CGRect)imageRect parentView:(NSView *)parentView scale:(CGFloat)scale {
    _imageRect = [self convertRect:imageRect fromView:parentView];
    CGFloat contentsScale = scale > 0.0 ? scale : 1.0;
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    self.layer.contentsScale = contentsScale;
    _imageLayer.contentsScale = contentsScale;
    _imageLayer.contents = _frozenLayer.contents ? nil : (__bridge id)image;
    _imageLayer.hidden = (_imageLayer.contents == nil);
    [self layoutLayers];
    [CATransaction commit];
}

- (void)setRegionHandlesVisible:(BOOL)visible
               highlightedEdges:(SNPMarkupResizeEdges)highlightedEdges
                       dragging:(BOOL)dragging {
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    _regionHandlesVisible = visible;
    [self layoutRegionHandles];
    [_regionHandles setHighlightedEdges:(visible ? highlightedEdges : SNPMarkupResizeNone)
                               dragging:visible && dragging];
    [CATransaction commit];
}

- (void)setFrozenImage:(id)image {
    if (!image) return;
    _frozenLayer = [CALayer layer];
    _frozenLayer.frame = self.bounds;
    _frozenLayer.contentsGravity = kCAGravityResize;
    _frozenLayer.contents = image;
    [self.layer insertSublayer:_frozenLayer atIndex:0];
}

- (void)clearImage {
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    _frozenLayer.contents = nil;
    _imageLayer.contents = nil;
    _imageLayer.hidden = YES;
    [self setRegionHandlesVisible:NO highlightedEdges:SNPMarkupResizeNone dragging:NO];
    [CATransaction commit];
}

- (void)layoutRegionHandles {
    _regionHandles.frame = self.bounds;
    [_regionHandles updateForSelectionRect:(_regionHandlesVisible ? _imageRect : CGRectZero)
                               appearance:self.effectiveAppearance
                                    scale:self.layer.contentsScale];
}

- (void)layoutLayers {
    NSRect bounds = self.bounds;
    _frozenLayer.frame = bounds;
    CGRect alignedRect = _frozenLayer.contents ? _imageRect : [self backingAlignedRect:_imageRect options:NSAlignAllEdgesNearest];
    CGRect hole = CGRectIntersection(bounds, alignedRect);
    if (CGRectIsEmpty(hole)) {
        _shade[0].frame = bounds;
        for (NSUInteger i = 1; i < 4; i++) _shade[i].frame = CGRectZero;
    } else {
        CGFloat left = CGRectGetMinX(hole), right = CGRectGetMaxX(hole);
        CGFloat bottom = CGRectGetMinY(hole), top = CGRectGetMaxY(hole);
        CGFloat x = NSMinX(bounds), y = NSMinY(bounds);
        _shade[0].frame = CGRectMake(x, y, NSWidth(bounds), bottom - y);
        _shade[1].frame = CGRectMake(x, top, NSWidth(bounds), NSMaxY(bounds) - top);
        _shade[2].frame = CGRectMake(x, bottom, left - x, CGRectGetHeight(hole));
        _shade[3].frame = CGRectMake(right, bottom, NSMaxX(bounds) - right, CGRectGetHeight(hole));
    }

    _imageLayer.frame = _imageRect;
    BOOL highContrast = NSWorkspace.sharedWorkspace.accessibilityDisplayShouldIncreaseContrast;
    _shadowOutline.frame = CGRectInset(_imageRect, -1.5, -1.5);
    _accentOutline.borderWidth = highContrast ? 2.0 : 1.0;
    _accentOutline.frame = CGRectInset(_imageRect, highContrast ? -1.0 : -0.5, highContrast ? -1.0 : -0.5);
    [self layoutRegionHandles];
}

- (void)refreshAppearance {
    NSColor *accent = SNPMarkupFrameAccent(self.effectiveAppearance);
    CGColorRef next = CGColorRetain(accent.CGColor);
    if (_accentColor) CGColorRelease(_accentColor);
    _accentColor = next;
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    _accentOutline.borderColor = _accentColor;
    [self layoutLayers];
    [CATransaction commit];
}

- (void)viewDidChangeEffectiveAppearance {
    [super viewDidChangeEffectiveAppearance];
    [self refreshAppearance];
}
@end

@interface SNPMarkupFloatingSurfaceView ()
@property (nonatomic, copy) void (^onRightClick)(void);
- (CGFloat)surfaceCornerRadius;
- (NSView *)makeSeparatorViewWithHeight:(CGFloat)height;
- (NSColor *)separatorColorForAppearance:(NSAppearance *)appearance;
- (void)refreshSurfaceAppearance;
@end

@implementation SNPMarkupFloatingSurfaceView {
    NSVisualEffectView *_surfaceView;
    NSView *_opaqueBackdrop;
    NSView *_surfaceTintView;
}

- (CGFloat)surfaceCornerRadius {
    return SNPMarkupToolbarCornerRadius;
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    self.wantsLayer = YES;
    self.layer.masksToBounds = NO;

    CGFloat cornerRadius = [self surfaceCornerRadius];
    _surfaceView = [[NSVisualEffectView alloc] initWithFrame:NSZeroRect];
    _surfaceView.translatesAutoresizingMaskIntoConstraints = NO;
    _surfaceView.material = NSVisualEffectMaterialPopover;
    _surfaceView.blendingMode = NSVisualEffectBlendingModeBehindWindow;
    _surfaceView.state = NSVisualEffectStateActive;
    _surfaceView.wantsLayer = YES;
    _surfaceView.layer.cornerRadius = cornerRadius;
    _surfaceView.layer.cornerCurve = kCACornerCurveContinuous;
    _surfaceView.layer.masksToBounds = YES;
    [self addSubview:_surfaceView];

    _opaqueBackdrop = [[NSView alloc] initWithFrame:NSZeroRect];
    _opaqueBackdrop.translatesAutoresizingMaskIntoConstraints = NO;
    _opaqueBackdrop.wantsLayer = YES;
    _opaqueBackdrop.hidden = YES;
    [_surfaceView addSubview:_opaqueBackdrop];

    _surfaceTintView = [[NSView alloc] initWithFrame:NSZeroRect];
    _surfaceTintView.translatesAutoresizingMaskIntoConstraints = NO;
    _surfaceTintView.wantsLayer = YES;
    [_surfaceView addSubview:_surfaceTintView];

    [NSLayoutConstraint activateConstraints:@[
        [_surfaceView.leadingAnchor constraintEqualToAnchor:self.leadingAnchor],
        [_surfaceView.trailingAnchor constraintEqualToAnchor:self.trailingAnchor],
        [_surfaceView.topAnchor constraintEqualToAnchor:self.topAnchor],
        [_surfaceView.bottomAnchor constraintEqualToAnchor:self.bottomAnchor],

        [_opaqueBackdrop.leadingAnchor constraintEqualToAnchor:_surfaceView.leadingAnchor],
        [_opaqueBackdrop.trailingAnchor constraintEqualToAnchor:_surfaceView.trailingAnchor],
        [_opaqueBackdrop.topAnchor constraintEqualToAnchor:_surfaceView.topAnchor],
        [_opaqueBackdrop.bottomAnchor constraintEqualToAnchor:_surfaceView.bottomAnchor],

        [_surfaceTintView.leadingAnchor constraintEqualToAnchor:_surfaceView.leadingAnchor],
        [_surfaceTintView.trailingAnchor constraintEqualToAnchor:_surfaceView.trailingAnchor],
        [_surfaceTintView.topAnchor constraintEqualToAnchor:_surfaceView.topAnchor],
        [_surfaceTintView.bottomAnchor constraintEqualToAnchor:_surfaceView.bottomAnchor],
    ]];
    // A new window may already match the effective appearance, so AppKit
    // need not send an appearance change before the first draw.
    [self refreshSurfaceAppearance];
    return self;
}

- (NSView *)surfaceView {
    return _surfaceView;
}

- (NSView *)makeSeparatorViewWithHeight:(CGFloat)height {
    NSView *separator = [[NSView alloc] initWithFrame:NSZeroRect];
    separator.translatesAutoresizingMaskIntoConstraints = NO;
    separator.wantsLayer = YES;
    [separator.widthAnchor constraintEqualToConstant:1.0].active = YES;
    [separator.heightAnchor constraintEqualToConstant:height].active = YES;
    return separator;
}

- (NSColor *)separatorColorForAppearance:(NSAppearance *)appearance {
    BOOL dark = SNPMarkupIsDarkAppearance(appearance);
    BOOL highContrast = NSWorkspace.sharedWorkspace.accessibilityDisplayShouldIncreaseContrast;
    if (highContrast) {
        return [NSColor.labelColor colorWithAlphaComponent:0.35];
    }
    return dark ? [NSColor colorWithWhite:1.0 alpha:0.14] : [NSColor colorWithWhite:0.0 alpha:0.11];
}

- (void)layout {
    [super layout];
    if (!CGRectIsEmpty(self.bounds)) {
        CGFloat cornerRadius = [self surfaceCornerRadius];
        CGPathRef shadowPath = CGPathCreateWithRoundedRect(self.bounds,
                                                           cornerRadius,
                                                           cornerRadius,
                                                           NULL);
        self.layer.shadowPath = shadowPath;
        CGPathRelease(shadowPath);
    }
}

- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }

- (void)resetCursorRects {
    [super resetCursorRects];
    [self addCursorRect:self.bounds cursor:NSCursor.arrowCursor];
}

// Consume clicks on the floating surface so they never start drawing behind it.
- (void)mouseDown:(NSEvent *)event {
    [self.window makeKeyWindow];
}

- (void)mouseDragged:(NSEvent *)event {}
- (void)mouseUp:(NSEvent *)event {}

- (void)rightMouseDown:(NSEvent *)event {
    if (self.onRightClick) {
        self.onRightClick();
        return;
    }
    [super rightMouseDown:event];
}

- (void)refreshSurfaceAppearance {
    NSAppearance *appearance = self.effectiveAppearance;
    BOOL dark = SNPMarkupIsDarkAppearance(appearance);
    BOOL reduceTransparency = NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceTransparency;
    BOOL highContrast = NSWorkspace.sharedWorkspace.accessibilityDisplayShouldIncreaseContrast;

    _opaqueBackdrop.hidden = !reduceTransparency;
    _surfaceTintView.hidden = reduceTransparency;
    _surfaceView.state = reduceTransparency ? NSVisualEffectStateInactive : NSVisualEffectStateActive;

    if (reduceTransparency) {
        NSColor *opaqueBg = dark ? SNPMarkupColorFromRGB(0x26272B, 1.0) : SNPMarkupColorFromRGB(0xF8F8FA, 1.0);
        _opaqueBackdrop.layer.backgroundColor = opaqueBg.CGColor;
    } else {
        NSColor *veil = dark ? SNPMarkupColorFromRGB(0x1E1F24, 0.56) : [NSColor colorWithWhite:1.0 alpha:0.64];
        _surfaceTintView.layer.backgroundColor = veil.CGColor;
    }

    NSColor *borderColor;
    if (highContrast) {
        borderColor = [NSColor.labelColor colorWithAlphaComponent:0.45];
    } else if (dark) {
        borderColor = [NSColor colorWithWhite:1.0 alpha:0.15];
    } else {
        borderColor = [NSColor colorWithWhite:0.0 alpha:0.10];
    }
    _surfaceView.layer.borderColor = borderColor.CGColor;
    _surfaceView.layer.borderWidth = highContrast ? 1.5 : 1.0;

    self.layer.shadowColor = NSColor.blackColor.CGColor;
    self.layer.shadowOpacity = dark ? 0.42f : 0.16f;
    self.layer.shadowRadius = dark ? 12.0 : 10.0;
    self.layer.shadowOffset = CGSizeMake(0.0, dark ? -4.0 : -3.0);
}

- (void)refreshAppearance {
    NSAppearance *appearance = self.effectiveAppearance;
    [appearance performAsCurrentDrawingAppearance:^{
        [self refreshSurfaceAppearance];
    }];
}

- (void)viewDidChangeEffectiveAppearance {
    [super viewDidChangeEffectiveAppearance];
    [self refreshAppearance];
}
@end

static const CGFloat SNPMarkupTooltipHorizontalInset = 8.0;

@interface SNPMarkupTooltipView : SNPMarkupFloatingSurfaceView
- (NSSize)setText:(NSString *)text;
@end

@implementation SNPMarkupTooltipView {
    NSTextField *_label;
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    [self setAccessibilityElement:NO];
    _label = [NSTextField labelWithString:@""];
    _label.font = [NSFont systemFontOfSize:12 weight:NSFontWeightMedium];
    _label.alignment = NSTextAlignmentCenter;
    _label.lineBreakMode = NSLineBreakByTruncatingTail;
    [_label setAccessibilityElement:NO];
    [self.surfaceView addSubview:_label];
    return self;
}

- (NSSize)setText:(NSString *)text {
    _label.stringValue = text;
    // The cell's drawing size includes horizontal space that intrinsicContentSize can omit.
    CGFloat width = ceil(_label.cell.cellSize.width) + 2 * SNPMarkupTooltipHorizontalInset;
    return NSMakeSize(width, 26);
}

- (void)layout {
    [super layout];
    NSRect bounds = self.surfaceView.bounds;
    CGFloat height = _label.intrinsicContentSize.height;
    CGFloat inset = SNPMarkupTooltipHorizontalInset;
    _label.frame = NSMakeRect(inset, floor((NSHeight(bounds) - height) / 2), MAX(0, NSWidth(bounds) - 2 * inset), height);
}

- (NSView *)hitTest:(NSPoint)point { return nil; }
@end

@implementation SNPSelectionSizeBadgeView {
    NSTextField *_label;
    NSInteger _pixelWidth;
    NSInteger _pixelHeight;
    NSString *_displayText;
    NSSize _cachedSize;
    BOOL _hasMetrics;
}

- (CGFloat)surfaceCornerRadius {
    return SNPSizeBadgeCornerRadius;
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    [self setAccessibilityElement:NO];
    _pixelWidth = -1;
    _pixelHeight = -1;
    _displayText = @"";
    _label = [NSTextField labelWithString:@""];
    _label.font = [NSFont monospacedDigitSystemFontOfSize:11.0 weight:NSFontWeightMedium];
    _label.alignment = NSTextAlignmentCenter;
    _label.lineBreakMode = NSLineBreakByClipping;
    [_label setAccessibilityElement:NO];
    [self.surfaceView addSubview:_label];
    [self refreshAppearance];
    return self;
}

- (NSInteger)pixelWidth {
    return _pixelWidth;
}

- (NSInteger)pixelHeight {
    return _pixelHeight;
}

- (NSString *)displayText {
    return _displayText;
}

- (void)rebuildAttributedText {
    if (_pixelWidth <= 0 || _pixelHeight <= 0) {
        _displayText = @"";
        _label.stringValue = @"";
        _cachedSize = NSZeroSize;
        _hasMetrics = NO;
        return;
    }

    NSFont *font = [NSFont monospacedDigitSystemFontOfSize:11.0 weight:NSFontWeightMedium];
    NSString *widthStr = [NSString stringWithFormat:@"%ld", (long)_pixelWidth];
    NSString *sepStr = @" \u00D7 ";
    NSString *heightStr = [NSString stringWithFormat:@"%ld", (long)_pixelHeight];
    _displayText = [NSString stringWithFormat:@"%@%@%@", widthStr, sepStr, heightStr];

    BOOL highContrast = NSWorkspace.sharedWorkspace.accessibilityDisplayShouldIncreaseContrast;
    NSAppearance *appearance = self.effectiveAppearance ?: NSApp.effectiveAppearance;
    __block NSAttributedString *attributed = nil;
    [appearance performAsCurrentDrawingAppearance:^{
        NSColor *primaryColor = NSColor.labelColor;
        NSColor *sepColor = highContrast ? primaryColor : NSColor.secondaryLabelColor;
        NSMutableAttributedString *s = [[NSMutableAttributedString alloc] init];
        NSDictionary *numAttrs = @{
            NSFontAttributeName: font,
            NSForegroundColorAttributeName: primaryColor,
        };
        NSDictionary *sepAttrs = @{
            NSFontAttributeName: font,
            NSForegroundColorAttributeName: sepColor,
        };
        [s appendAttributedString:[[NSAttributedString alloc] initWithString:widthStr attributes:numAttrs]];
        [s appendAttributedString:[[NSAttributedString alloc] initWithString:sepStr attributes:sepAttrs]];
        [s appendAttributedString:[[NSAttributedString alloc] initWithString:heightStr attributes:numAttrs]];
        attributed = s;
    }];

    _label.attributedStringValue = attributed;
    CGFloat measured = MAX(attributed.size.width, _label.cell.cellSize.width);
    CGFloat width = ceil(measured) + 2.0 * SNPSizeBadgeHorizontalInset;
    _cachedSize = NSMakeSize(width, SNPSizeBadgeHeight);
    _hasMetrics = YES;
    self.needsLayout = YES;
}

- (NSSize)updatePixelWidth:(NSInteger)width height:(NSInteger)height {
    if (width != _pixelWidth || height != _pixelHeight || !_hasMetrics) {
        _pixelWidth = width;
        _pixelHeight = height;
        [self rebuildAttributedText];
    }
    return _cachedSize;
}

- (void)refreshAppearance {
    [super refreshAppearance];
    if (_pixelWidth > 0 && _pixelHeight > 0) {
        [self rebuildAttributedText];
    }
}

- (void)layout {
    [super layout];
    NSRect bounds = self.surfaceView.bounds;
    CGFloat height = ceil(_label.intrinsicContentSize.height);
    CGFloat inset = SNPSizeBadgeHorizontalInset;
    _label.frame = NSMakeRect(inset, floor((NSHeight(bounds) - height) / 2.0),
                              MAX(0.0, NSWidth(bounds) - 2.0 * inset), height);
}

// Keep cursor handling on the underlying selection/canvas view.
- (void)resetCursorRects {}
- (NSView *)hitTest:(NSPoint)point { return nil; }
@end

typedef NS_ENUM(NSInteger, SNPRedactionStatusTone) {
    SNPRedactionStatusToneNeutral,
    SNPRedactionStatusToneScanning,
    SNPRedactionStatusToneWarning,
};

static NSString *const SNPRedactionDotPulseKey = @"redactionDotPulse";

static NSImage *SNPToolbarSourceImage(NSString *symbolName) {
    NSImage *symbol = [NSImage imageWithSystemSymbolName:symbolName accessibilityDescription:nil];
    if (!symbol && [symbolName isEqualToString:@"translate"]) {
        symbol = [NSImage imageWithSystemSymbolName:@"character.bubble" accessibilityDescription:nil];
    }
    NSImageSymbolConfiguration *config =
        [NSImageSymbolConfiguration configurationWithPointSize:15 weight:NSFontWeightRegular];
    if (!symbol) return nil;
    NSImage *glyph = [symbol imageWithSymbolConfiguration:config] ?: symbol;
    // NSButtonCell clips tall symbols on a 1x secondary display. Give the
    // cell a fixed template canvas and draw the SF Symbol at its native size.
    NSImage *image = [NSImage imageWithSize:NSMakeSize(24, 24) flipped:NO drawingHandler:^BOOL(NSRect rect) {
        NSSize size = glyph.size;
        NSRect target = NSMakeRect(floor((24 - size.width) / 2), floor((24 - size.height) / 2),
                                   size.width, size.height);
        [glyph drawInRect:target fromRect:NSZeroRect operation:NSCompositingOperationSourceOver fraction:1];
        return YES;
    }];
    image.template = YES;
    return image;
}

// SF Symbols share a type size, but include different amounts of vertical padding.
// Measure the ink once at high resolution, then fit it proportionally at the optical size.
static NSBitmapImageRep *SNPToolbarBitmap(NSImage *image, NSInteger scale) {
    NSInteger pixels = 24 * scale;
    NSBitmapImageRep *rep = [[NSBitmapImageRep alloc] initWithBitmapDataPlanes:NULL
        pixelsWide:pixels pixelsHigh:pixels bitsPerSample:8 samplesPerPixel:4
        hasAlpha:YES isPlanar:NO colorSpaceName:NSDeviceRGBColorSpace bytesPerRow:0 bitsPerPixel:0];
    rep.size = NSMakeSize(24, 24);
    [NSGraphicsContext saveGraphicsState];
    NSGraphicsContext.currentContext = [NSGraphicsContext graphicsContextWithBitmapImageRep:rep];
    [image drawInRect:NSMakeRect(0, 0, 24, 24) fromRect:NSZeroRect operation:NSCompositingOperationSourceOver fraction:1];
    [NSGraphicsContext restoreGraphicsState];
    return rep;
}

static CGRect SNPToolbarInkBounds(NSBitmapImageRep *rep) {
    NSInteger left = rep.pixelsWide, top = rep.pixelsHigh, right = -1, bottom = -1;
    for (NSInteger y = 0; y < rep.pixelsHigh; y++) {
        const unsigned char *row = rep.bitmapData + y * rep.bytesPerRow;
        for (NSInteger x = 0; x < rep.pixelsWide; x++) {
            if (row[4 * x + 3] < 26) continue; // Exclude antialiasing below 10% opacity.
            left = MIN(left, x);
            right = MAX(right, x);
            top = MIN(top, y);
            bottom = MAX(bottom, y);
        }
    }
    if (right < left) return CGRectZero;
    return CGRectMake(left, top, right - left + 1, bottom - top + 1);
}

// Filled shapes and diagonal strokes look larger at the same measured height.
// Use the same optical sizes for shared actions in both capture modes.
static CGFloat SNPToolbarSymbolHeight(NSString *symbolName) {
    if ([symbolName isEqualToString:@"checkerboard.rectangle"] || [symbolName isEqualToString:@"xmark"]) return 12;
    if ([symbolName isEqualToString:@"rectangle"] || [symbolName isEqualToString:@"checkmark"]) return 13;
    if ([symbolName isEqualToString:@"arrow.up.right"]) return 13;
    if ([symbolName isEqualToString:@"circle"]) return 15;
    return 14;
}

static NSImage *SNPMarkupSymbolImage(NSString *symbolName, CGFloat height) {
    // The toolbar is built on the main thread from a fixed set of symbols.
    static NSMutableDictionary<NSString *, NSImage *> *cache;
    if (!cache) cache = [NSMutableDictionary dictionary];
    NSString *key = [NSString stringWithFormat:@"%@-%g", symbolName, height];
    NSImage *image = cache[key];
    if (image) return image;

    NSImage *original = SNPToolbarSourceImage(symbolName);
    if (!original) return nil;
    NSBitmapImageRep *rep = SNPToolbarBitmap(original, 8);
    CGRect ink = SNPToolbarInkBounds(rep);
    if (CGRectIsEmpty(ink)) return original;
    CGImageRef cropped = CGImageCreateWithImageInRect(rep.CGImage, ink);
    if (!cropped) return original;
    NSSize size = NSMakeSize(height * ink.size.width / ink.size.height, height);
    NSImage *glyph = [[NSImage alloc] initWithCGImage:cropped size:size];
    CGImageRelease(cropped);
    image = [NSImage imageWithSize:original.size flipped:NO drawingHandler:^BOOL(NSRect rect) {
        NSRect target = NSMakeRect(NSMidX(rect) - size.width / 2, NSMidY(rect) - size.height / 2, size.width, size.height);
        [NSGraphicsContext saveGraphicsState];
        NSGraphicsContext.currentContext.imageInterpolation = NSImageInterpolationHigh;
        [glyph drawInRect:target fromRect:NSZeroRect operation:NSCompositingOperationSourceOver fraction:1];
        [NSGraphicsContext restoreGraphicsState];
        return YES;
    }];
    image.template = YES;
    cache[key] = image;
    return image;
}

static NSImage *SNPMarkupToolbarImage(NSString *symbolName) {
    return SNPMarkupSymbolImage(symbolName, SNPToolbarSymbolHeight(symbolName));
}

static SNPMarkupIconButton *SNPToolbarButton(NSString *symbolName, NSButtonType buttonType, SNPMarkupButtonRole role) {
    SNPMarkupIconButton *button = [[SNPMarkupIconButton alloc] initWithFrame:NSZeroRect];
    button.translatesAutoresizingMaskIntoConstraints = NO;
    [button setButtonType:buttonType];
    button.buttonRole = role;

    button.image = SNPMarkupToolbarImage(symbolName);

    [button.widthAnchor constraintEqualToConstant:SNPMarkupButtonSize].active = YES;
    [button.heightAnchor constraintEqualToConstant:SNPMarkupButtonSize].active = YES;

    return button;
}

// Both modes pin the same action group to the selection’s right edge.
static NSStackView *SNPInstallToolbar(NSView *surface, NSArray<NSView *> *views, NSArray<NSView *> *dividers) {
    NSStackView *stack = [NSStackView stackViewWithViews:views];
    stack.translatesAutoresizingMaskIntoConstraints = NO;
    stack.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    stack.alignment = NSLayoutAttributeCenterY;
    stack.spacing = SNPMarkupToolbarButtonSpacing;
    stack.detachesHiddenViews = NO;
    stack.edgeInsets = NSEdgeInsetsMake(0, SNPMarkupToolbarEdgeInsetX, 0, SNPMarkupToolbarEdgeInsetX);
    for (NSView *divider in dividers) {
        NSUInteger index = [views indexOfObjectIdenticalTo:divider];
        [stack setCustomSpacing:SNPMarkupToolbarDividerSpacing afterView:views[index - 1]];
        [stack setCustomSpacing:SNPMarkupToolbarDividerSpacing afterView:divider];
    }
    [surface addSubview:stack];
    [NSLayoutConstraint activateConstraints:@[
        [stack.leadingAnchor constraintEqualToAnchor:surface.leadingAnchor],
        [stack.trailingAnchor constraintEqualToAnchor:surface.trailingAnchor],
        [stack.topAnchor constraintEqualToAnchor:surface.topAnchor constant:SNPMarkupToolbarVerticalInset],
        [stack.bottomAnchor constraintEqualToAnchor:surface.bottomAnchor constant:-SNPMarkupToolbarVerticalInset],
    ]];
    return stack;
}

@interface SNPMarkupToolbarView : SNPMarkupFloatingSurfaceView
- (instancetype)initWithFrame:(NSRect)frame showsScrollButton:(BOOL)showsScrollButton;
@property (nonatomic, readonly) SNPMarkupIconButton *rectangleButton;
@property (nonatomic, readonly) SNPMarkupIconButton *circleButton;
@property (nonatomic, readonly) SNPMarkupIconButton *lineButton;
@property (nonatomic, readonly) SNPMarkupIconButton *penButton;
@property (nonatomic, readonly) SNPMarkupIconButton *redactButton;
@property (nonatomic, readonly) SNPMarkupIconButton *textButton;
@property (nonatomic, readonly) SNPMarkupIconButton *undoButton;
@property (nonatomic, readonly) SNPMarkupIconButton *recognizeTextButton;
@property (nonatomic, readonly) SNPMarkupIconButton *translateButton;
@property (nonatomic, readonly) SNPMarkupIconButton *scrollButton;
@property (nonatomic, readonly) SNPMarkupIconButton *cancelButton;
@property (nonatomic, readonly) SNPMarkupIconButton *confirmButton;
@property (nonatomic, copy) void (^onHoverChange)(SNPMarkupIconButton *button, BOOL hovering);
- (void)updateForActiveTool:(SNPMarkupTool)activeTool hasMarkup:(BOOL)hasMarkup;
- (void)setRedactionStatusText:(NSString *)text tone:(SNPRedactionStatusTone)tone;
- (void)setPendingAction:(SNPMarkupAction)action;
@end

@implementation SNPMarkupToolbarView {
    NSStackView *_stack;
    NSView *_actionSeparator;
    NSView *_separator;
    CALayer *_redactStatusDot;
    NSString *_redactStatusText;
    SNPRedactionStatusTone _redactStatusTone;
}

- (instancetype)initWithFrame:(NSRect)frame showsScrollButton:(BOOL)showsScrollButton {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    [self setAccessibilityElement:NO];
    [self setAccessibilityRole:NSAccessibilityToolbarRole];
    [self setAccessibilityLabel:SNPMarkupLocalized(@"Markup Toolbar")];

    _rectangleButton = [self makeButtonWithSymbol:@"rectangle" type:NSButtonTypePushOnPushOff role:SNPMarkupButtonRoleToggleAccent];
    _rectangleButton.accessibilityLabel = SNPMarkupLocalized(@"Rectangle");

    _circleButton = [self makeButtonWithSymbol:@"circle" type:NSButtonTypePushOnPushOff role:SNPMarkupButtonRoleToggleAccent];
    _circleButton.accessibilityLabel = SNPMarkupLocalized(@"Circle");

    _lineButton = [self makeButtonWithSymbol:SNPLineSymbol(SNPMarkupShapeArrow) type:NSButtonTypePushOnPushOff role:SNPMarkupButtonRoleToggleAccent];
    _lineButton.accessibilityLabel = SNPMarkupLocalized(@"Line or Arrow");
    _lineButton.hint = _lineButton.accessibilityLabel;
    _penButton = [self makeButtonWithSymbol:@"scribble" type:NSButtonTypePushOnPushOff role:SNPMarkupButtonRoleToggleAccent];
    _penButton.accessibilityLabel = SNPMarkupLocalized(@"Freehand Pen");
    _penButton.hint = _penButton.accessibilityLabel;
    _redactButton = [self makeButtonWithSymbol:@"checkerboard.rectangle" type:NSButtonTypePushOnPushOff role:SNPMarkupButtonRoleToggleAccent];
    _redactButton.accessibilityLabel = SNPMarkupLocalized(@"Redact");
    _redactButton.wantsLayer = YES;
    _redactStatusDot = [CALayer layer];
    _redactStatusDot.cornerRadius = 2.5;
    _redactStatusDot.hidden = YES;
    [_redactButton.layer addSublayer:_redactStatusDot];

    _textButton = [self makeButtonWithSymbol:@"t.square" type:NSButtonTypePushOnPushOff role:SNPMarkupButtonRoleToggleAccent];
    _textButton.accessibilityLabel = SNPMarkupLocalized(@"Text");

    _undoButton = [self makeButtonWithSymbol:@"arrow.uturn.backward" type:NSButtonTypeMomentaryPushIn role:SNPMarkupButtonRoleNeutral];
    _undoButton.hint = SNPMarkupLocalized(@"Undo Last Markup");
    _undoButton.accessibilityLabel = SNPMarkupLocalized(@"Undo Last Markup");

    _separator = [self makeSeparatorViewWithHeight:16.0];

    _recognizeTextButton = [self makeButtonWithSymbol:@"text.viewfinder" type:NSButtonTypeMomentaryPushIn role:SNPMarkupButtonRoleNeutral];
    _recognizeTextButton.hint = SNPMarkupLocalized(@"Recognize Text");
    _recognizeTextButton.accessibilityLabel = SNPMarkupLocalized(@"Recognize Text");
    _translateButton = [self makeButtonWithSymbol:@"translate" type:NSButtonTypeMomentaryPushIn role:SNPMarkupButtonRoleNeutral];
    _translateButton.hint = SNPMarkupLocalized(@"Translate Text");
    _translateButton.accessibilityLabel = SNPMarkupLocalized(@"Translate Text");

    _actionSeparator = [self makeSeparatorViewWithHeight:16.0];
    _scrollButton = [self makeButtonWithSymbol:@"arrow.up.and.down.square" type:NSButtonTypeMomentaryPushIn role:SNPMarkupButtonRoleNeutral];
    _scrollButton.hint = SNPMarkupLocalized(@"Scrolling Screenshot");
    _scrollButton.accessibilityLabel = _scrollButton.hint;
    _scrollButton.enabled = NO;

    _cancelButton = [self makeButtonWithSymbol:@"xmark" type:NSButtonTypeMomentaryPushIn role:SNPMarkupButtonRoleNeutral];
    _cancelButton.hint = SNPMarkupLocalized(@"Cancel Screenshot");
    _cancelButton.accessibilityLabel = SNPMarkupLocalized(@"Cancel");

    _confirmButton = [self makeButtonWithSymbol:@"checkmark" type:NSButtonTypeMomentaryPushIn role:SNPMarkupButtonRolePrimaryAccent];
    _confirmButton.hint = SNPMarkupLocalized(@"Copy Screenshot");
    _confirmButton.accessibilityLabel = SNPMarkupLocalized(@"Copy");

    // Omit unsupported actions before computing the stack's divider spacing and fitting size.
    _scrollButton.hidden = !showsScrollButton;
    NSMutableArray<NSView *> *items = [@[
        _rectangleButton, _circleButton, _lineButton, _penButton, _redactButton, _textButton, _undoButton,
        _separator, _recognizeTextButton, _translateButton,
    ] mutableCopy];
    if (showsScrollButton) [items addObject:_scrollButton];
    [items addObjectsFromArray:@[_actionSeparator, _cancelButton, _confirmButton]];
    _stack = SNPInstallToolbar(self.surfaceView, items, @[_separator, _actionSeparator]);

    [self updateForActiveTool:SNPMarkupToolNone hasMarkup:NO];
    return self;
}

- (SNPMarkupIconButton *)makeButtonWithSymbol:(NSString *)symbolName
                                      type:(NSButtonType)buttonType
                                      role:(SNPMarkupButtonRole)role {
    SNPMarkupIconButton *button = SNPToolbarButton(symbolName, buttonType, role);
    button.colorOnlySelection = YES;
    __weak typeof(self) weakSelf = self;
    button.onRightClick = ^{
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (strongSelf && strongSelf.onRightClick) strongSelf.onRightClick();
    };
    button.onHoverChange = ^(SNPMarkupIconButton *hoveredButton, BOOL hovering) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (strongSelf.onHoverChange) strongSelf.onHoverChange(hoveredButton, hovering);
    };
    return button;
}

- (void)updateForActiveTool:(SNPMarkupTool)activeTool hasMarkup:(BOOL)hasMarkup {
    BOOL rectangleActive = (activeTool == SNPMarkupToolRectangle);
    _rectangleButton.state = rectangleActive ? NSControlStateValueOn : NSControlStateValueOff;
    _rectangleButton.accentSelected = rectangleActive;
    _rectangleButton.hint = SNPMarkupLocalized(rectangleActive ? @"Stop Drawing Rectangle" : @"Draw Rectangle");

    _lineButton.accentSelected = activeTool == SNPMarkupToolLine;
    _lineButton.state = _lineButton.accentSelected ? NSControlStateValueOn : NSControlStateValueOff;
    _penButton.accentSelected = activeTool == SNPMarkupToolPen;
    _penButton.state = _penButton.accentSelected ? NSControlStateValueOn : NSControlStateValueOff;
    BOOL circleActive = (activeTool == SNPMarkupToolCircle);
    _circleButton.state = circleActive ? NSControlStateValueOn : NSControlStateValueOff;
    _circleButton.accentSelected = circleActive;
    _circleButton.hint = SNPMarkupLocalized(circleActive ? @"Stop Drawing Circle" : @"Draw Circle");

    BOOL redactActive = (activeTool == SNPMarkupToolRedact);
    _redactButton.state = redactActive ? NSControlStateValueOn : NSControlStateValueOff;
    _redactButton.accentSelected = redactActive;
    [self updateRedactionHint];

    BOOL textActive = (activeTool == SNPMarkupToolText);
    _textButton.state = textActive ? NSControlStateValueOn : NSControlStateValueOff;
    _textButton.accentSelected = textActive;
    _textButton.hint = SNPMarkupLocalized(textActive ? @"Stop Adding Text" : @"Add Text");

    // Keep the Undo button in its fixed slot.
    _undoButton.enabled = hasMarkup;
    [self refreshAppearance];
}

- (void)setPendingAction:(SNPMarkupAction)action {
    _recognizeTextButton.pendingEmphasis = action == SNPMarkupActionRecognizeText;
    _translateButton.pendingEmphasis = action == SNPMarkupActionTranslateText;
    _confirmButton.pendingEmphasis = action == SNPMarkupActionCopyImage;
}

- (void)setRedactionStatusText:(NSString *)text tone:(SNPRedactionStatusTone)tone {
    _redactStatusText = [text copy];
    _redactStatusTone = tone;
    [self updateRedactionHint];
    [self refreshRedactionDotForAppearance:self.effectiveAppearance];
}

- (void)updateRedactionHint {
    NSString *label = SNPMarkupLocalized(_redactButton.accentSelected ? @"Stop Redacting" : @"Redact");
    _redactButton.hint = _redactStatusText.length
        ? [NSString stringWithFormat:@"%@ · %@", label, _redactStatusText]
        : label;
}

- (void)refreshRedactionDotForAppearance:(NSAppearance *)appearance {
    BOOL scanning = _redactStatusTone == SNPRedactionStatusToneScanning;
    BOOL warning = _redactStatusTone == SNPRedactionStatusToneWarning;
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    _redactStatusDot.frame = CGRectMake(SNPMarkupButtonSize - 8.0,
                                        _redactButton.layer.geometryFlipped ? 3.0 : SNPMarkupButtonSize - 8.0,
                                        5.0, 5.0);
    _redactStatusDot.hidden = !scanning && !warning;
    _redactStatusDot.backgroundColor = scanning
        ? SNPMarkupAccentColor(appearance, 1.0).CGColor
        : SNPMarkupColorFromRGB(SNPMarkupIsDarkAppearance(appearance) ? 0xFBBF24 : 0xB45309, 1.0).CGColor;
    [CATransaction commit];

    if (scanning && !NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion) {
        if (![_redactStatusDot animationForKey:SNPRedactionDotPulseKey]) {
            CABasicAnimation *pulse = [CABasicAnimation animationWithKeyPath:@"opacity"];
            pulse.fromValue = @1.0;
            pulse.toValue = @0.38;
            pulse.duration = 0.65;
            pulse.autoreverses = YES;
            pulse.repeatCount = HUGE_VALF;
            [_redactStatusDot addAnimation:pulse forKey:SNPRedactionDotPulseKey];
        }
    } else {
        [_redactStatusDot removeAnimationForKey:SNPRedactionDotPulseKey];
    }
}

- (void)refreshAppearance {
    NSAppearance *appearance = self.effectiveAppearance;
    [appearance performAsCurrentDrawingAppearance:^{
        [self refreshSurfaceAppearance];
        _separator.layer.backgroundColor = [self separatorColorForAppearance:appearance].CGColor;
        [_rectangleButton refreshAppearance];
        [_lineButton refreshAppearance];
        [_penButton refreshAppearance];
        [_circleButton refreshAppearance];
        [_redactButton refreshAppearance];
        [self refreshRedactionDotForAppearance:appearance];
        [_textButton refreshAppearance];
        [_undoButton refreshAppearance];
        _actionSeparator.layer.backgroundColor = _separator.layer.backgroundColor;
        [_recognizeTextButton refreshAppearance];
        [_scrollButton refreshAppearance];
        [_cancelButton refreshAppearance];
        [_confirmButton refreshAppearance];
    }];
}
@end

@interface SNPScrollIndicatorView : NSImageView
@end

@implementation SNPScrollIndicatorView
- (NSEdgeInsets)alignmentRectInsets { return NSEdgeInsetsZero; }
@end

@implementation SNPScrollToolbar {
    NSView *_statusCluster;
    NSImageView *_indicator;
    NSTextField *_statusLabel;
    NSView *_spacer;
    NSView *_divider;
    NSString *_statusText;
    NSString *_heightText;
    BOOL _warning;
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    self.wantsLayer = YES;
    self.accessibilityRole = NSAccessibilityToolbarRole;
    self.accessibilityLabel = SNPMarkupLocalized(@"Scrolling Screenshot");

    // Render the frosted surface, border, and drop shadow through the exact same
    // SNPMarkupFloatingSurfaceView path as SNPMarkupToolbarView inside the passive overlay.
    _surfaceBackdropView = [[SNPMarkupFloatingSurfaceView alloc] initWithFrame:frame];
    [_surfaceBackdropView setAccessibilityElement:NO];

    _statusCluster = [[NSView alloc] initWithFrame:NSZeroRect];
    _statusCluster.translatesAutoresizingMaskIntoConstraints = NO;

    _indicator = [[SNPScrollIndicatorView alloc] initWithFrame:NSZeroRect];
    _indicator.translatesAutoresizingMaskIntoConstraints = NO;
    _indicator.imageScaling = NSImageScaleNone;
    _indicator.imageAlignment = NSImageAlignCenter;
    [_indicator setAccessibilityElement:NO];
    [_statusCluster addSubview:_indicator];

    _statusLabel = [NSTextField labelWithString:@""];
    _statusLabel.translatesAutoresizingMaskIntoConstraints = NO;
    _statusLabel.lineBreakMode = NSLineBreakByTruncatingTail;
    _statusLabel.maximumNumberOfLines = 1;
    [_statusLabel setContentHuggingPriority:NSLayoutPriorityDefaultHigh forOrientation:NSLayoutConstraintOrientationHorizontal];
    [_statusLabel setContentCompressionResistancePriority:NSLayoutPriorityDefaultLow forOrientation:NSLayoutConstraintOrientationHorizontal];
    [_statusCluster addSubview:_statusLabel];

    [NSLayoutConstraint activateConstraints:@[
        [_statusCluster.heightAnchor constraintEqualToConstant:SNPMarkupButtonSize],
        [_indicator.leadingAnchor constraintEqualToAnchor:_statusCluster.leadingAnchor constant:3.0],
        [_indicator.centerYAnchor constraintEqualToAnchor:_statusCluster.centerYAnchor],
        [_indicator.widthAnchor constraintEqualToConstant:14.0],
        [_indicator.heightAnchor constraintEqualToConstant:14.0],
        [_statusLabel.leadingAnchor constraintEqualToAnchor:_indicator.trailingAnchor constant:3.0],
        [_statusLabel.trailingAnchor constraintEqualToAnchor:_statusCluster.trailingAnchor],
        [_statusLabel.centerYAnchor constraintEqualToAnchor:_statusCluster.centerYAnchor],
    ]];

    _spacer = [[NSView alloc] initWithFrame:NSZeroRect];
    _spacer.translatesAutoresizingMaskIntoConstraints = NO;
    [_spacer.widthAnchor constraintGreaterThanOrEqualToConstant:5.0].active = YES;
    [_spacer setContentHuggingPriority:1.0 forOrientation:NSLayoutConstraintOrientationHorizontal];
    [_spacer setContentCompressionResistancePriority:NSLayoutPriorityRequired forOrientation:NSLayoutConstraintOrientationHorizontal];

    _previewButton = SNPToolbarButton(@"sidebar.right", NSButtonTypePushOnPushOff, SNPMarkupButtonRoleToggleAccent);
    _cancelButton = SNPToolbarButton(@"xmark", NSButtonTypeMomentaryPushIn, SNPMarkupButtonRoleNeutral);
    _confirmButton = SNPToolbarButton(@"checkmark", NSButtonTypeMomentaryPushIn, SNPMarkupButtonRolePrimaryAccent);
    _previewButton.toolTip = SNPMarkupLocalized(@"Toggle Long Screenshot Preview");
    _cancelButton.toolTip = SNPMarkupLocalized(@"Cancel Screenshot");
    _confirmButton.toolTip = SNPMarkupLocalized(@"Finish Scrolling Screenshot");
    for (SNPMarkupIconButton *button in @[(SNPMarkupIconButton *)_previewButton,
                                          (SNPMarkupIconButton *)_cancelButton,
                                          (SNPMarkupIconButton *)_confirmButton]) {
        button.hint = button.toolTip;
        button.accessibilityLabel = button.toolTip;
    }
    _confirmButton.keyEquivalent = @"\r";
    _cancelButton.keyEquivalent = @"\e";
    _cancelButton.keyEquivalentModifierMask = 0;
    _confirmButton.keyEquivalentModifierMask = 0;
    _confirmButton.enabled = NO;

    _divider = [_surfaceBackdropView makeSeparatorViewWithHeight:16.0];
    NSStackView *stack = SNPInstallToolbar(self, @[
        _statusCluster, _spacer, _previewButton, _divider, _cancelButton, _confirmButton,
    ], @[_divider]);
    [stack setCustomSpacing:0.0 afterView:_statusCluster];
    [stack setCustomSpacing:0.0 afterView:_spacer];
    [self.widthAnchor constraintEqualToConstant:SNPMarkupToolbarStandardWidth].active = YES;

    [self refreshAppearance];
    return self;
}

- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }

- (void)resetCursorRects {
    [super resetCursorRects];
    [self addCursorRect:self.bounds cursor:NSCursor.arrowCursor];
}

// Consume clicks on non-button toolbar areas so they never leak to the target app.
- (void)mouseDown:(NSEvent *)event {
    [self.window makeKeyWindow];
}

- (void)mouseDragged:(NSEvent *)event {}
- (void)mouseUp:(NSEvent *)event {}

- (void)setAppearance:(NSAppearance *)appearance {
    [super setAppearance:appearance];
    _surfaceBackdropView.appearance = appearance;
}

- (void)layout {
    [super layout];
    if (!_surfaceBackdropView.superview && !CGRectIsEmpty(self.bounds)) {
        _surfaceBackdropView.frame = self.bounds;
        [_surfaceBackdropView layoutSubtreeIfNeeded];
    }
}

- (void)updateStatusPresentationForAppearance:(NSAppearance *)appearance {
    BOOL dark = SNPMarkupIsDarkAppearance(appearance);
    BOOL highContrast = NSWorkspace.sharedWorkspace.accessibilityDisplayShouldIncreaseContrast;
    BOOL ready = _heightText.length > 0;
    NSColor *warningColor = SNPMarkupColorFromRGB(dark ? 0xFBBF24 : 0xB45309, 1.0);

    NSImageSymbolConfiguration *iconConfig =
        [NSImageSymbolConfiguration configurationWithPointSize:_warning ? 11.0 : 7.0
                                                        weight:_warning ? NSFontWeightSemibold : NSFontWeightMedium];
    _indicator.image = [[NSImage imageWithSystemSymbolName:_warning ? @"exclamationmark.triangle.fill" : @"circle.fill"
                                  accessibilityDescription:nil] imageWithSymbolConfiguration:iconConfig];
    _indicator.contentTintColor = _warning ? warningColor :
        (ready ? NSColor.systemGreenColor : NSColor.secondaryLabelColor);

    NSFont *statusFont = [NSFont systemFontOfSize:11.0 weight:NSFontWeightMedium];
    NSFont *heightFont = [NSFont monospacedDigitSystemFontOfSize:11.0 weight:NSFontWeightMedium];
    NSColor *statusColor = _warning ? warningColor : NSColor.labelColor;
    NSColor *sepColor = highContrast ? NSColor.labelColor : NSColor.tertiaryLabelColor;
    NSColor *heightColor = highContrast ? NSColor.labelColor : NSColor.secondaryLabelColor;

    NSMutableAttributedString *text = [[NSMutableAttributedString alloc] init];
    if (_statusText.length > 0) {
        [text appendAttributedString:[[NSAttributedString alloc] initWithString:_statusText
                                                                     attributes:@{
            NSFontAttributeName: statusFont,
            NSForegroundColorAttributeName: statusColor,
        }]];
    }
    if (ready) {
        if (text.length > 0) {
            [text appendAttributedString:[[NSAttributedString alloc] initWithString:@"\u2009\u00B7\u2009"
                                                                         attributes:@{
                NSFontAttributeName: statusFont,
                NSForegroundColorAttributeName: sepColor,
            }]];
        }
        [text appendAttributedString:[[NSAttributedString alloc] initWithString:[_heightText stringByAppendingString:@" px"]
                                                                     attributes:@{
            NSFontAttributeName: heightFont,
            NSForegroundColorAttributeName: heightColor,
        }]];
    }
    _statusLabel.attributedStringValue = text;
}

- (void)refreshAppearance {
    if (_surfaceBackdropView.appearance != self.appearance) {
        _surfaceBackdropView.appearance = self.appearance;
    }
    [_surfaceBackdropView refreshAppearance];
    NSAppearance *appearance = self.effectiveAppearance;
    [appearance performAsCurrentDrawingAppearance:^{
        _divider.layer.backgroundColor = [_surfaceBackdropView separatorColorForAppearance:appearance].CGColor;
        [self updateStatusPresentationForAppearance:appearance];
        [(SNPMarkupIconButton *)_previewButton refreshAppearance];
        [(SNPMarkupIconButton *)_cancelButton refreshAppearance];
        [(SNPMarkupIconButton *)_confirmButton refreshAppearance];
    }];
}

- (void)viewDidChangeEffectiveAppearance {
    [super viewDidChangeEffectiveAppearance];
    [self refreshAppearance];
}

- (void)setPreviewVisible:(BOOL)visible {
    _previewButton.state = visible ? NSControlStateValueOn : NSControlStateValueOff;
    ((SNPMarkupIconButton *)_previewButton).accentSelected = visible;
}

- (void)showStatus:(NSString *)status height:(NSString *)height warning:(BOOL)warning {
    _statusText = [status copy];
    _heightText = [height copy];
    _warning = warning;
    _confirmButton.enabled = height.length > 0;
    NSAppearance *appearance = self.effectiveAppearance;
    [appearance performAsCurrentDrawingAppearance:^{
        [self updateStatusPresentationForAppearance:appearance];
    }];
}

#ifdef SNP_ENABLE_TEST_SUPPORT
- (NSTextField *)statusLabel { return _statusLabel; }
- (NSImageView *)indicatorView { return _indicator; }
- (NSView *)dividerView { return _divider; }
#endif
@end

@interface SNPMarkupIconStripView : SNPMarkupFloatingSurfaceView
@property (nonatomic, copy) void (^onHoverChange)(SNPMarkupIconButton *button, BOOL hovering);
- (SNPMarkupIconButton *)makeStripIconButtonWithImage:(NSImage *)image
                                           buttonType:(NSButtonType)buttonType
                                                 role:(SNPMarkupButtonRole)role
                                               action:(SEL)action;
@end

@implementation SNPMarkupIconStripView
- (SNPMarkupIconButton *)makeStripIconButtonWithImage:(NSImage *)image
                                           buttonType:(NSButtonType)buttonType
                                                 role:(SNPMarkupButtonRole)role
                                               action:(SEL)action {
    SNPMarkupIconButton *button = [[SNPMarkupIconButton alloc] initWithFrame:NSZeroRect];
    button.translatesAutoresizingMaskIntoConstraints = NO;
    button.buttonSideLength = SNPMarkupSwatchSize;
    [button setButtonType:buttonType];
    button.colorOnlySelection = YES;
    button.buttonRole = role;
    button.image = image;
    button.target = self;
    button.action = action;

    [NSLayoutConstraint activateConstraints:@[
        [button.widthAnchor constraintEqualToConstant:SNPMarkupSwatchSize],
        [button.heightAnchor constraintEqualToConstant:SNPMarkupSwatchSize],
    ]];

    __weak typeof(self) weakSelf = self;
    button.onRightClick = ^{
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (strongSelf && strongSelf.onRightClick) strongSelf.onRightClick();
    };
    button.onHoverChange = ^(SNPMarkupIconButton *hoveredButton, BOOL hovering) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (strongSelf && strongSelf.onHoverChange) strongSelf.onHoverChange(hoveredButton, hovering);
    };
    return button;
}

@end

@interface SNPMarkupStyleStripView : SNPMarkupIconStripView
@property (nonatomic, readonly) NSArray<SNPMarkupIconButton *> *lineButtons;
@property (nonatomic) SNPMarkupShape selectedLineType;
@property (nonatomic, copy) void (^onSelectLineType)(SNPMarkupShape type);
@property (nonatomic, readonly) NSArray<SNPMarkupSwatchButton *> *widthButtons;
@property (nonatomic, readonly) NSArray<SNPMarkupSwatchButton *> *colorButtons;
@property (nonatomic) CGFloat selectedStrokeWidth;
@property (nonatomic) uint32_t selectedColorRGB;
@property (nonatomic, copy) void (^onSelectStrokeWidth)(CGFloat width);
@property (nonatomic, copy) void (^onSelectColorRGB)(uint32_t rgb);
- (NSArray<NSView *> *)focusableControls;
- (void)updateForActiveTool:(SNPMarkupTool)activeTool;
@end

@implementation SNPMarkupStyleStripView {
    NSStackView *_lineGroup;
    NSView *_lineSeparator;
    NSStackView *_stack;
    NSView *_separator;
    NSArray<SNPMarkupSwatchButton *> *_widthButtons;
    NSArray<SNPMarkupSwatchButton *> *_colorButtons;
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    [self setAccessibilityElement:NO];
    [self setAccessibilityRole:NSAccessibilityGroupRole];
    [self setAccessibilityLabel:SNPMarkupLocalized(@"Markup Style")];

    _selectedStrokeWidth = SNPMarkupDefaultStrokeWidth;
    _selectedColorRGB = SNPMarkupDefaultColorRGB;

    NSMutableArray<SNPMarkupSwatchButton *> *widths = [NSMutableArray arrayWithCapacity:SNPMarkupWidthPresetCount];
    NSMutableArray<NSView *> *arranged = [NSMutableArray arrayWithCapacity:SNPMarkupWidthPresetCount + 1 + SNPMarkupColorPresetCount];

    __weak typeof(self) weakSelf = self;
    for (NSUInteger i = 0; i < SNPMarkupWidthPresetCount; i++) {
        SNPMarkupSwatchButton *button = [self makeSwatchButton];
        button.swatchKind = SNPMarkupSwatchKindThickness;
        button.strokeWidth = SNPMarkupWidthPresets[i];
        button.tag = (NSInteger)i;
        NSString *label = SNPMarkupLocalized(SNPMarkupWidthLabelKeys[i]);
        button.toolTip = label;
        button.accessibilityLabel = label;
        button.target = self;
        button.action = @selector(handleWidthButton:);
        button.onRightClick = ^{
            __strong typeof(weakSelf) strongSelf = weakSelf;
            if (strongSelf && strongSelf.onRightClick) strongSelf.onRightClick();
        };
        [widths addObject:button];
        [arranged addObject:button];
    }
    _widthButtons = [widths copy];
    NSArray *labels = @[SNPMarkupLocalized(@"Straight Line"), SNPMarkupLocalized(@"Single Arrow"), SNPMarkupLocalized(@"Double Arrow")];
    NSMutableArray *lines = [NSMutableArray array];
    for (NSUInteger i = 0; i < labels.count; i++) {
        SNPMarkupShape type = SNPMarkupShapeLine + i;
        SNPMarkupIconButton *button = [self makeStripIconButtonWithImage:SNPMarkupSymbolImage(SNPLineSymbol(type), 13)
                                                             buttonType:NSButtonTypePushOnPushOff
                                                                   role:SNPMarkupButtonRoleToggleAccent
                                                                 action:@selector(handleLineButton:)];
        button.tag = type;
        button.accessibilityLabel = labels[i];
        button.hint = labels[i];
        [lines addObject:button];
    }
    _lineButtons = [lines copy];
    _selectedLineType = SNPSavedLineType();
    _lineSeparator = [self makeSeparatorViewWithHeight:14.0];
    _lineGroup = [NSStackView stackViewWithViews:_lineButtons];
    [_lineGroup addArrangedSubview:_lineSeparator];
    _lineGroup.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    _lineGroup.alignment = NSLayoutAttributeCenterY;
    _lineGroup.spacing = 2;
    [_lineGroup setCustomSpacing:5 afterView:_lineButtons.lastObject];

    _separator = [self makeSeparatorViewWithHeight:14.0];
    [arranged addObject:_separator];

    NSMutableArray<SNPMarkupSwatchButton *> *colors = [NSMutableArray arrayWithCapacity:SNPMarkupColorPresetCount];
    for (NSUInteger i = 0; i < SNPMarkupColorPresetCount; i++) {
        SNPMarkupSwatchButton *button = [self makeSwatchButton];
        button.swatchKind = SNPMarkupSwatchKindColor;
        button.swatchRGB = SNPMarkupColorPresets[i].rgb;
        button.tag = (NSInteger)i;
        NSString *label = SNPMarkupLocalized(SNPMarkupColorPresets[i].labelKey);
        button.toolTip = label;
        button.accessibilityLabel = label;
        button.target = self;
        button.action = @selector(handleColorButton:);
        button.onRightClick = ^{
            __strong typeof(weakSelf) strongSelf = weakSelf;
            if (strongSelf && strongSelf.onRightClick) strongSelf.onRightClick();
        };
        [colors addObject:button];
        [arranged addObject:button];
    }
    _colorButtons = [colors copy];

    _stack = [NSStackView stackViewWithViews:arranged];
    _stack.translatesAutoresizingMaskIntoConstraints = NO;
    _stack.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    _stack.alignment = NSLayoutAttributeCenterY;
    _stack.spacing = 2.0;
    _stack.detachesHiddenViews = NO;
    _stack.edgeInsets = NSEdgeInsetsMake(4.0, SNPMarkupToolbarEdgeInsetX, 4.0, SNPMarkupToolbarEdgeInsetX);
    if (_widthButtons.lastObject) {
        [_stack setCustomSpacing:5.0 afterView:_widthButtons.lastObject];
    }
    [_stack setCustomSpacing:5.0 afterView:_separator];
    [self.surfaceView addSubview:_stack];

    [NSLayoutConstraint activateConstraints:@[
        [_stack.leadingAnchor constraintEqualToAnchor:self.surfaceView.leadingAnchor],
        [_stack.trailingAnchor constraintEqualToAnchor:self.surfaceView.trailingAnchor],
        [_stack.topAnchor constraintEqualToAnchor:self.surfaceView.topAnchor],
        [_stack.bottomAnchor constraintEqualToAnchor:self.surfaceView.bottomAnchor],
    ]];

    [self syncSelectionStates];
    [self refreshAppearance];
    return self;
}

- (SNPMarkupSwatchButton *)makeSwatchButton {
    SNPMarkupSwatchButton *button = [[SNPMarkupSwatchButton alloc] initWithFrame:NSZeroRect];
    button.translatesAutoresizingMaskIntoConstraints = NO;
    [NSLayoutConstraint activateConstraints:@[
        [button.widthAnchor constraintEqualToConstant:SNPMarkupSwatchSize],
        [button.heightAnchor constraintEqualToConstant:SNPMarkupSwatchSize],
    ]];
    return button;
}

- (NSArray<NSView *> *)focusableControls {
    NSArray *controls = [_widthButtons arrayByAddingObjectsFromArray:_colorButtons];
    return _lineGroup.superview ? [_lineButtons arrayByAddingObjectsFromArray:controls] : controls;
}

- (void)updateForActiveTool:(SNPMarkupTool)activeTool {
    if (activeTool == SNPMarkupToolLine && !_lineGroup.superview) {
        [_stack insertArrangedSubview:_lineGroup atIndex:0];
        [_stack setCustomSpacing:5 afterView:_lineGroup];
    } else if (activeTool != SNPMarkupToolLine && _lineGroup.superview) {
        [_stack removeArrangedSubview:_lineGroup];
        [_lineGroup removeFromSuperview];
    }
    if (activeTool == SNPMarkupToolCircle) {
        [self setAccessibilityLabel:SNPMarkupLocalized(@"Circle Style")];
    } else if (activeTool == SNPMarkupToolRectangle) {
        [self setAccessibilityLabel:SNPMarkupLocalized(@"Rectangle Style")];
    } else {
        [self setAccessibilityLabel:SNPMarkupLocalized(@"Markup Style")];
    }
}

- (void)setSelectedLineType:(SNPMarkupShape)type {
    _selectedLineType = type;
    [self syncSelectionStates];
}

- (void)handleLineButton:(SNPMarkupIconButton *)sender {
    self.selectedLineType = sender.tag;
    if (self.onSelectLineType) self.onSelectLineType(_selectedLineType);
}

- (void)syncSelectionStates {
    for (SNPMarkupIconButton *button in _lineButtons) {
        BOOL selected = button.tag == _selectedLineType;
        button.state = selected ? NSControlStateValueOn : NSControlStateValueOff;
        button.accentSelected = selected;
    }
    for (SNPMarkupSwatchButton *button in _widthButtons) {
        button.swatchSelected = (fabs(button.strokeWidth - _selectedStrokeWidth) < 0.001);
    }
    for (SNPMarkupSwatchButton *button in _colorButtons) {
        button.swatchSelected = (button.swatchRGB == _selectedColorRGB);
    }
}

- (void)setSelectedStrokeWidth:(CGFloat)selectedStrokeWidth {
    _selectedStrokeWidth = selectedStrokeWidth;
    [self syncSelectionStates];
}

- (void)setSelectedColorRGB:(uint32_t)selectedColorRGB {
    _selectedColorRGB = selectedColorRGB & 0xFFFFFFu;
    [self syncSelectionStates];
}

- (void)handleWidthButton:(SNPMarkupSwatchButton *)sender {
    if (![sender isKindOfClass:[SNPMarkupSwatchButton class]]) return;
    _selectedStrokeWidth = sender.strokeWidth;
    [self syncSelectionStates];
    if (self.onSelectStrokeWidth) {
        self.onSelectStrokeWidth(_selectedStrokeWidth);
    }
}

- (void)handleColorButton:(SNPMarkupSwatchButton *)sender {
    if (![sender isKindOfClass:[SNPMarkupSwatchButton class]]) return;
    _selectedColorRGB = sender.swatchRGB;
    [self syncSelectionStates];
    if (self.onSelectColorRGB) {
        self.onSelectColorRGB(_selectedColorRGB);
    }
}

- (void)refreshAppearance {
    NSAppearance *appearance = self.effectiveAppearance;
    [appearance performAsCurrentDrawingAppearance:^{
        [self refreshSurfaceAppearance];
        _separator.layer.backgroundColor = [self separatorColorForAppearance:appearance].CGColor;
        _lineSeparator.layer.backgroundColor = _separator.layer.backgroundColor;
        for (SNPMarkupIconButton *button in _lineButtons) [button refreshAppearance];
        for (SNPMarkupSwatchButton *button in _widthButtons) {
            [button refreshAppearance];
        }
        for (SNPMarkupSwatchButton *button in _colorButtons) {
            [button refreshAppearance];
        }
    }];
}
@end

static NSImage *SNPMarkupMosaicGlyphImage(void) {
    NSImage *image = [NSImage imageWithSize:NSMakeSize(14.0, 14.0)
                                    flipped:YES
                             drawingHandler:^BOOL(NSRect dstRect) {
        (void)dstRect;
        const CGFloat origin = 1.0;
        const CGFloat side = 12.0;
        const CGFloat cell = side / 3.0;
        NSRect outerRect = NSMakeRect(origin, origin, side, side);
        NSBezierPath *clipPath = [NSBezierPath bezierPathWithRoundedRect:outerRect
                                                                 xRadius:2.4
                                                                 yRadius:2.4];

        [NSGraphicsContext saveGraphicsState];
        [clipPath addClip];
        [[[NSColor blackColor] colorWithAlphaComponent:0.92] setFill];
        for (int row = 0; row < 3; row++) {
            for (int col = 0; col < 3; col++) {
                if ((row + col) % 2 == 0) {
                    NSRect cellRect = NSMakeRect(origin + col * cell, origin + row * cell, cell, cell);
                    NSRectFillUsingOperation(cellRect, NSCompositingOperationSourceOver);
                }
            }
        }
        [NSGraphicsContext restoreGraphicsState];

        NSBezierPath *border = [NSBezierPath bezierPathWithRoundedRect:NSInsetRect(outerRect, 0.55, 0.55)
                                                               xRadius:1.9
                                                               yRadius:1.9];
        border.lineWidth = 1.1;
        [[NSColor blackColor] setStroke];
        [border stroke];
        return YES;
    }];
    image.template = YES;
    return image;
}

static NSImage *SNPMarkupSolidGlyphImage(void) {
    NSImage *image = [NSImage imageWithSize:NSMakeSize(14.0, 14.0)
                                    flipped:YES
                             drawingHandler:^BOOL(NSRect dstRect) {
        (void)dstRect;
        NSRect rect = NSMakeRect(1.0, 1.0, 12.0, 12.0);
        NSBezierPath *path = [NSBezierPath bezierPathWithRoundedRect:rect
                                                             xRadius:2.4
                                                             yRadius:2.4];
        [[NSColor blackColor] setFill];
        [path fill];
        return YES;
    }];
    image.template = YES;
    return image;
}

static NSBezierPath *SNPMarkupSparklePath(CGPoint center, CGFloat radius) {
    CGFloat near = radius * 0.14;
    CGFloat mid = radius * 0.36;
    NSBezierPath *path = [NSBezierPath bezierPath];
    [path moveToPoint:NSMakePoint(center.x, center.y - radius)];
    [path curveToPoint:NSMakePoint(center.x + radius, center.y)
         controlPoint1:NSMakePoint(center.x + near, center.y - mid)
         controlPoint2:NSMakePoint(center.x + mid, center.y - near)];
    [path curveToPoint:NSMakePoint(center.x, center.y + radius)
         controlPoint1:NSMakePoint(center.x + mid, center.y + near)
         controlPoint2:NSMakePoint(center.x + near, center.y + mid)];
    [path curveToPoint:NSMakePoint(center.x - radius, center.y)
         controlPoint1:NSMakePoint(center.x - near, center.y + mid)
         controlPoint2:NSMakePoint(center.x - mid, center.y + near)];
    [path curveToPoint:NSMakePoint(center.x, center.y - radius)
         controlPoint1:NSMakePoint(center.x - mid, center.y - near)
         controlPoint2:NSMakePoint(center.x - near, center.y - mid)];
    [path closePath];
    return path;
}

static NSImage *SNPMarkupClearAutoGlyphImage(void) {
    NSImage *image = [NSImage imageWithSize:NSMakeSize(14.0, 14.0)
                                    flipped:YES
                             drawingHandler:^BOOL(NSRect dstRect) {
        (void)dstRect;
        [[NSColor blackColor] setFill];
        [SNPMarkupSparklePath(CGPointMake(6.2, 7.6), 5.3) fill];
        [SNPMarkupSparklePath(CGPointMake(11.0, 3.0), 2.3) fill];

        // Clear a narrow gap behind the diagonal slash to match macOS SF Symbol *.slash glyphs.
        [NSGraphicsContext saveGraphicsState];
        CGContextRef ctx = NSGraphicsContext.currentContext.CGContext;
        if (ctx) {
            CGContextSetBlendMode(ctx, kCGBlendModeClear);
        }
        NSBezierPath *cutout = [NSBezierPath bezierPath];
        cutout.lineWidth = 2.65;
        cutout.lineCapStyle = NSLineCapStyleRound;
        [cutout moveToPoint:NSMakePoint(1.2, 1.2)];
        [cutout lineToPoint:NSMakePoint(12.8, 12.8)];
        [[NSColor blackColor] setStroke];
        [cutout stroke];
        [NSGraphicsContext restoreGraphicsState];

        NSBezierPath *slash = [NSBezierPath bezierPath];
        slash.lineWidth = 1.25;
        slash.lineCapStyle = NSLineCapStyleRound;
        [slash moveToPoint:NSMakePoint(1.8, 1.8)];
        [slash lineToPoint:NSMakePoint(12.2, 12.2)];
        [[NSColor blackColor] setStroke];
        [slash stroke];
        return YES;
    }];
    image.template = YES;
    return image;
}

@interface SNPMarkupRedactionStripView : SNPMarkupIconStripView
@property (nonatomic) SNPRedactionStyle selectedStyle;
@property (nonatomic, copy) void (^onSelectStyle)(SNPRedactionStyle style);
@property (nonatomic, copy) void (^onToggleAuto)(void);
@property (nonatomic, copy) void (^onRemoveSelected)(void);
- (void)updateWithAutoCount:(NSUInteger)autoCount
                autoCleared:(BOOL)autoCleared
                hasSelected:(BOOL)hasSelected;
- (NSArray<NSView *> *)focusableControls;
@end

@implementation SNPMarkupRedactionStripView {
    NSStackView *_stack;
    NSView *_separator;
    SNPMarkupIconButton *_mosaicButton;
    SNPMarkupIconButton *_solidButton;
    SNPMarkupIconButton *_removeButton;
    SNPMarkupIconButton *_toggleAutoButton;
    NSImage *_clearAutoImage;
    NSImage *_restoreAutoImage;
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    [self setAccessibilityElement:NO];
    [self setAccessibilityRole:NSAccessibilityGroupRole];
    [self setAccessibilityLabel:SNPMarkupLocalized(@"Redaction Options")];

    _selectedStyle = SNPRedactionStyleMosaic;

    NSString *mosaicTitle = SNPMarkupLocalized(@"Mosaic");
    _mosaicButton = [self makeStripIconButtonWithImage:SNPMarkupMosaicGlyphImage()
                                            buttonType:NSButtonTypePushOnPushOff
                                                  role:SNPMarkupButtonRoleToggleAccent
                                                action:@selector(handleMosaic:)];
    _mosaicButton.accessibilityLabel = mosaicTitle;
    _mosaicButton.hint = mosaicTitle;

    NSString *solidTitle = SNPMarkupLocalized(@"Solid");
    _solidButton = [self makeStripIconButtonWithImage:SNPMarkupSolidGlyphImage()
                                           buttonType:NSButtonTypePushOnPushOff
                                                 role:SNPMarkupButtonRoleToggleAccent
                                               action:@selector(handleSolid:)];
    _solidButton.accessibilityLabel = solidTitle;
    _solidButton.hint = solidTitle;

    _separator = [self makeSeparatorViewWithHeight:14.0];

    NSImageSymbolConfiguration *stripActionConfig =
        [NSImageSymbolConfiguration configurationWithPointSize:12.0 weight:NSFontWeightMedium];
    NSImage *removeSymbol = [NSImage imageWithSystemSymbolName:@"trash" accessibilityDescription:nil];
    NSImage *removeImage = removeSymbol ? ([removeSymbol imageWithSymbolConfiguration:stripActionConfig] ?: removeSymbol) : nil;
    removeImage.template = YES;

    NSString *removeLabel = SNPMarkupLocalized(@"Remove Selected Redaction");
    _removeButton = [self makeStripIconButtonWithImage:removeImage
                                            buttonType:NSButtonTypeMomentaryPushIn
                                                  role:SNPMarkupButtonRoleNeutral
                                                action:@selector(handleRemoveSelected:)];
    _removeButton.accessibilityLabel = removeLabel;
    _removeButton.hint = removeLabel;
    _removeButton.hidden = YES;

    _clearAutoImage = SNPMarkupClearAutoGlyphImage();
    NSImage *restoreSymbol = [NSImage imageWithSystemSymbolName:@"sparkles" accessibilityDescription:nil];
    _restoreAutoImage = [restoreSymbol imageWithSymbolConfiguration:stripActionConfig] ?: restoreSymbol;
    _toggleAutoButton = [self makeStripIconButtonWithImage:_clearAutoImage
                                               buttonType:NSButtonTypeMomentaryPushIn
                                                     role:SNPMarkupButtonRoleNeutral
                                                   action:@selector(handleToggleAuto:)];
    [self updateAutoButtonWithCount:0 cleared:NO];

    _stack = [NSStackView stackViewWithViews:@[
        _mosaicButton, _solidButton, _separator, _removeButton, _toggleAutoButton,
    ]];
    _stack.translatesAutoresizingMaskIntoConstraints = NO;
    _stack.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    _stack.alignment = NSLayoutAttributeCenterY;
    _stack.spacing = 2.0;
    _stack.detachesHiddenViews = YES;
    _stack.edgeInsets = NSEdgeInsetsMake(4.0, SNPMarkupToolbarEdgeInsetX, 4.0, SNPMarkupToolbarEdgeInsetX);
    [_stack setCustomSpacing:5.0 afterView:_solidButton];
    [_stack setCustomSpacing:5.0 afterView:_separator];
    [self.surfaceView addSubview:_stack];

    [NSLayoutConstraint activateConstraints:@[
        [_stack.leadingAnchor constraintEqualToAnchor:self.surfaceView.leadingAnchor],
        [_stack.trailingAnchor constraintEqualToAnchor:self.surfaceView.trailingAnchor],
        [_stack.topAnchor constraintEqualToAnchor:self.surfaceView.topAnchor],
        [_stack.bottomAnchor constraintEqualToAnchor:self.surfaceView.bottomAnchor],
    ]];

    [self syncStyleSelection];
    [self refreshAppearance];
    return self;
}

- (void)syncStyleSelection {
    BOOL mosaic = (_selectedStyle == SNPRedactionStyleMosaic);
    _mosaicButton.state = mosaic ? NSControlStateValueOn : NSControlStateValueOff;
    _mosaicButton.accentSelected = mosaic;

    BOOL solid = (_selectedStyle == SNPRedactionStyleSolid);
    _solidButton.state = solid ? NSControlStateValueOn : NSControlStateValueOff;
    _solidButton.accentSelected = solid;
}

- (void)setSelectedStyle:(SNPRedactionStyle)selectedStyle {
    _selectedStyle = selectedStyle;
    [self syncStyleSelection];
}

- (void)updateWithAutoCount:(NSUInteger)autoCount
                autoCleared:(BOOL)autoCleared
                hasSelected:(BOOL)hasSelected {
    _removeButton.hidden = !hasSelected;
    [self updateAutoButtonWithCount:autoCount cleared:autoCleared];
    [self refreshAppearance];
}

- (void)updateAutoButtonWithCount:(NSUInteger)autoCount cleared:(BOOL)cleared {
    NSImage *image = cleared ? (_restoreAutoImage ?: _clearAutoImage) : _clearAutoImage;
    if (_toggleAutoButton.image != image) _toggleAutoButton.image = image;
    NSString *label = SNPMarkupLocalized(cleared ? @"Restore Automatic Redactions" : @"Clear Automatic Redactions");
    _toggleAutoButton.accessibilityLabel = label;
    _toggleAutoButton.hint = label;
    if (!cleared) _toggleAutoButton.accessibilityHelp = SNPMarkupLocalized(@"Keep manual redactions only");
    _toggleAutoButton.enabled = cleared || autoCount > 0;
}

- (NSArray<NSView *> *)focusableControls {
    NSMutableArray<NSView *> *controls = [NSMutableArray arrayWithObjects:_mosaicButton, _solidButton, nil];
    if (!_removeButton.hidden) {
        [controls addObject:_removeButton];
    }
    if (_toggleAutoButton.enabled) {
        [controls addObject:_toggleAutoButton];
    }
    return controls;
}

- (void)handleMosaic:(id)sender {
    (void)sender;
    _selectedStyle = SNPRedactionStyleMosaic;
    [self syncStyleSelection];
    if (self.onSelectStyle) self.onSelectStyle(SNPRedactionStyleMosaic);
}

- (void)handleSolid:(id)sender {
    (void)sender;
    _selectedStyle = SNPRedactionStyleSolid;
    [self syncStyleSelection];
    if (self.onSelectStyle) self.onSelectStyle(SNPRedactionStyleSolid);
}

- (void)handleToggleAuto:(id)sender {
    (void)sender;
    if (self.onToggleAuto) self.onToggleAuto();
}

- (void)handleRemoveSelected:(id)sender {
    (void)sender;
    if (self.onRemoveSelected) self.onRemoveSelected();
}

- (void)refreshAppearance {
    NSAppearance *appearance = self.effectiveAppearance;
    [appearance performAsCurrentDrawingAppearance:^{
        [self refreshSurfaceAppearance];
        _separator.layer.backgroundColor = [self separatorColorForAppearance:appearance].CGColor;
        [_mosaicButton refreshAppearance];
        [_solidButton refreshAppearance];
        [_removeButton refreshAppearance];
        [_toggleAutoButton refreshAppearance];
    }];
}
@end

@interface SNPMarkupCompactMenuButton : SNPMarkupIconButton
@property (nonatomic, copy) NSString *displayTitle;
@property (nonatomic) CGFloat preferredWidth;
@end

@implementation SNPMarkupCompactMenuButton {
    NSImage *_chevronImage;
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    _preferredWidth = 96.0;
    self.buttonRole = SNPMarkupButtonRoleToggleAccent;
    self.colorOnlySelection = YES;
    NSImageSymbolConfiguration *cfg =
        [NSImageSymbolConfiguration configurationWithPointSize:9.0 weight:NSFontWeightSemibold];
    NSImage *symbol = [NSImage imageWithSystemSymbolName:@"chevron.down" accessibilityDescription:nil];
    _chevronImage = symbol ? ([symbol imageWithSymbolConfiguration:cfg] ?: symbol) : nil;
    _chevronImage.template = YES;
    return self;
}

- (NSSize)intrinsicContentSize {
    return NSMakeSize(_preferredWidth, SNPMarkupSwatchSize);
}

- (void)setDisplayTitle:(NSString *)displayTitle {
    NSString *next = [displayTitle copy] ?: @"";
    if ([_displayTitle isEqualToString:next]) return;
    _displayTitle = next;
    self.accessibilityValue = next;
    self.needsDisplay = YES;
}

- (void)setPreferredWidth:(CGFloat)preferredWidth {
    if (fabs(_preferredWidth - preferredWidth) < 0.01) return;
    _preferredWidth = preferredWidth;
    [self invalidateIntrinsicContentSize];
}

- (void)drawRect:(NSRect)dirtyRect {
    [super drawRect:dirtyRect];

    NSAppearance *appearance = self.effectiveAppearance;
    BOOL dark = SNPMarkupIsDarkAppearance(appearance);
    BOOL enabled = self.enabled;
    BOOL pressed = enabled && self.isHighlighted;
    BOOL hovered = enabled && self.isHovered;

    NSColor *ink = nil;
    SNPMarkupResolveControlVisuals(appearance,
                                   self.buttonRole,
                                   self.accentSelected,
                                   enabled,
                                   hovered,
                                   pressed,
                                   NULL,
                                   NULL,
                                   NULL,
                                   &ink);
    if (!ink) {
        ink = dark ? [NSColor colorWithWhite:1.0 alpha:0.86] : [NSColor colorWithWhite:0.0 alpha:0.80];
    }

    NSRect bounds = self.bounds;
    const CGFloat padLeft = 7.0;
    const CGFloat padRight = 6.0;
    const CGFloat chevronW = 9.0;
    const CGFloat chevronGap = 4.0;
    CGFloat textMaxW = MAX(8.0, NSWidth(bounds) - padLeft - padRight - chevronW - chevronGap);

    NSMutableParagraphStyle *para = [[NSMutableParagraphStyle alloc] init];
    para.lineBreakMode = NSLineBreakByTruncatingTail;
    para.alignment = NSTextAlignmentLeft;
    NSFont *font = [NSFont systemFontOfSize:11.5 weight:NSFontWeightMedium];
    NSDictionary *attrs = @{
        NSFontAttributeName: font,
        NSForegroundColorAttributeName: ink,
        NSParagraphStyleAttributeName: para,
    };
    NSSize textSize = [_displayTitle sizeWithAttributes:attrs];
    CGFloat textH = ceil(textSize.height);
    NSRect textRect = NSMakeRect(padLeft,
                                 floor((NSHeight(bounds) - textH) * 0.5),
                                 textMaxW,
                                 textH);
    [_displayTitle drawInRect:textRect withAttributes:attrs];

    if (_chevronImage) {
        NSSize imgSize = _chevronImage.size;
        CGFloat drawW = MIN(chevronW, imgSize.width);
        CGFloat drawH = MIN(chevronW, imgSize.height);
        NSRect iconRect = NSMakeRect(NSWidth(bounds) - padRight - drawW,
                                     floor((NSHeight(bounds) - drawH) * 0.5),
                                     drawW,
                                     drawH);
        NSColor *chevronTint = [ink colorWithAlphaComponent:self.accentSelected ? 0.95 : 0.65];
        NSImage *tinted = [_chevronImage copy];
        [tinted lockFocus];
        [chevronTint set];
        NSRectFillUsingOperation(NSMakeRect(0, 0, tinted.size.width, tinted.size.height), NSCompositingOperationSourceAtop);
        [tinted unlockFocus];
        [tinted drawInRect:iconRect fromRect:NSZeroRect operation:NSCompositingOperationSourceOver fraction:1.0];
    }
}
@end

@interface SNPMarkupTextStyleStripView : SNPMarkupFloatingSurfaceView
@property (nonatomic, readonly) SNPMarkupCompactMenuButton *familyButton;
@property (nonatomic, readonly) SNPMarkupCompactMenuButton *sizeButton;
@property (nonatomic, readonly) NSArray<SNPMarkupSwatchButton *> *colorButtons;
@property (nonatomic, copy) NSString *selectedFontFamily;
@property (nonatomic) CGFloat selectedFontSize;
@property (nonatomic) uint32_t selectedColorRGB;
@property (nonatomic) BOOL fontPickerOpen;
@property (nonatomic) BOOL fontSizePopupOpen;
@property (nonatomic, copy) void (^onToggleFontPicker)(void);
@property (nonatomic, copy) void (^onToggleFontSizePopup)(void);
@property (nonatomic, copy) void (^onSelectColorRGB)(uint32_t rgb);
@property (nonatomic, copy) void (^onHoverChange)(SNPMarkupIconButton *button, BOOL hovering);
- (NSArray<NSView *> *)focusableControls;
@end

@implementation SNPMarkupTextStyleStripView {
    NSStackView *_stack;
    NSView *_firstSeparator;
    NSView *_secondSeparator;
    SNPMarkupCompactMenuButton *_familyButton;
    SNPMarkupCompactMenuButton *_sizeButton;
    NSArray<SNPMarkupSwatchButton *> *_colorButtons;
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    [self setAccessibilityElement:NO];
    [self setAccessibilityRole:NSAccessibilityGroupRole];
    [self setAccessibilityLabel:SNPMarkupLocalized(@"Text Style")];

    _selectedFontFamily = @"";
    _selectedFontSize = SNPMarkupDefaultTextFontSize;
    _selectedColorRGB = SNPMarkupDefaultTextColorRGB;

    __weak typeof(self) weakSelf = self;

    _familyButton = [[SNPMarkupCompactMenuButton alloc] initWithFrame:NSZeroRect];
    _familyButton.translatesAutoresizingMaskIntoConstraints = NO;
    _familyButton.preferredWidth = 104.0;
    _familyButton.displayTitle = SNPMarkupDisplayNameForFontFamily(_selectedFontFamily);
    _familyButton.accessibilityLabel = SNPMarkupLocalized(@"Font Family");
    _familyButton.hint = SNPMarkupLocalized(@"Font Family");
    _familyButton.target = self;
    _familyButton.action = @selector(handleFamilyButton:);
    _familyButton.onRightClick = ^{
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (strongSelf && strongSelf.onRightClick) strongSelf.onRightClick();
    };
    _familyButton.onHoverChange = ^(SNPMarkupIconButton *hovered, BOOL hovering) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (strongSelf && strongSelf.onHoverChange) strongSelf.onHoverChange(hovered, hovering);
    };
    [NSLayoutConstraint activateConstraints:@[
        [_familyButton.widthAnchor constraintEqualToConstant:104.0],
        [_familyButton.heightAnchor constraintEqualToConstant:SNPMarkupSwatchSize],
    ]];

    _firstSeparator = [self makeSeparatorViewWithHeight:14.0];

    _sizeButton = [[SNPMarkupCompactMenuButton alloc] initWithFrame:NSZeroRect];
    _sizeButton.translatesAutoresizingMaskIntoConstraints = NO;
    _sizeButton.preferredWidth = 56.0;
    _sizeButton.displayTitle = [NSString stringWithFormat:@"%.0f pt", _selectedFontSize];
    _sizeButton.accessibilityLabel = SNPMarkupLocalized(@"Font Size");
    _sizeButton.hint = SNPMarkupLocalized(@"Font Size");
    _sizeButton.target = self;
    _sizeButton.action = @selector(handleSizeButton:);
    _sizeButton.onRightClick = ^{
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (strongSelf && strongSelf.onRightClick) strongSelf.onRightClick();
    };
    _sizeButton.onHoverChange = ^(SNPMarkupIconButton *hovered, BOOL hovering) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (strongSelf && strongSelf.onHoverChange) strongSelf.onHoverChange(hovered, hovering);
    };
    [NSLayoutConstraint activateConstraints:@[
        [_sizeButton.widthAnchor constraintEqualToConstant:56.0],
        [_sizeButton.heightAnchor constraintEqualToConstant:SNPMarkupSwatchSize],
    ]];

    _secondSeparator = [self makeSeparatorViewWithHeight:14.0];

    NSMutableArray<NSView *> *arranged = [NSMutableArray arrayWithObjects:
        _familyButton, _firstSeparator, _sizeButton, _secondSeparator, nil];
    NSMutableArray<SNPMarkupSwatchButton *> *colors = [NSMutableArray arrayWithCapacity:SNPMarkupTextColorPresetCount];
    for (NSUInteger i = 0; i < SNPMarkupTextColorPresetCount; i++) {
        SNPMarkupSwatchButton *button = [[SNPMarkupSwatchButton alloc] initWithFrame:NSZeroRect];
        button.translatesAutoresizingMaskIntoConstraints = NO;
        button.swatchKind = SNPMarkupSwatchKindColor;
        button.swatchRGB = SNPMarkupTextColorPresets[i].rgb;
        button.tag = (NSInteger)i;
        NSString *label = SNPMarkupLocalized(SNPMarkupTextColorPresets[i].labelKey);
        button.toolTip = label;
        button.accessibilityLabel = label;
        button.target = self;
        button.action = @selector(handleColorButton:);
        button.onRightClick = ^{
            __strong typeof(weakSelf) strongSelf = weakSelf;
            if (strongSelf && strongSelf.onRightClick) strongSelf.onRightClick();
        };
        [NSLayoutConstraint activateConstraints:@[
            [button.widthAnchor constraintEqualToConstant:SNPMarkupSwatchSize],
            [button.heightAnchor constraintEqualToConstant:SNPMarkupSwatchSize],
        ]];
        [colors addObject:button];
        [arranged addObject:button];
    }
    _colorButtons = [colors copy];

    _stack = [NSStackView stackViewWithViews:arranged];
    _stack.translatesAutoresizingMaskIntoConstraints = NO;
    _stack.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    _stack.alignment = NSLayoutAttributeCenterY;
    _stack.spacing = 2.0;
    _stack.detachesHiddenViews = NO;
    _stack.edgeInsets = NSEdgeInsetsMake(4.0, SNPMarkupToolbarEdgeInsetX, 4.0, SNPMarkupToolbarEdgeInsetX);
    [_stack setCustomSpacing:5.0 afterView:_familyButton];
    [_stack setCustomSpacing:5.0 afterView:_firstSeparator];
    [_stack setCustomSpacing:5.0 afterView:_sizeButton];
    [_stack setCustomSpacing:5.0 afterView:_secondSeparator];
    [self.surfaceView addSubview:_stack];

    [NSLayoutConstraint activateConstraints:@[
        [_stack.leadingAnchor constraintEqualToAnchor:self.surfaceView.leadingAnchor],
        [_stack.trailingAnchor constraintEqualToAnchor:self.surfaceView.trailingAnchor],
        [_stack.topAnchor constraintEqualToAnchor:self.surfaceView.topAnchor],
        [_stack.bottomAnchor constraintEqualToAnchor:self.surfaceView.bottomAnchor],
    ]];

    [self syncSelectionStates];
    [self refreshAppearance];
    return self;
}

- (SNPMarkupCompactMenuButton *)familyButton { return _familyButton; }
- (SNPMarkupCompactMenuButton *)sizeButton { return _sizeButton; }
- (NSArray<SNPMarkupSwatchButton *> *)colorButtons { return _colorButtons; }

- (NSArray<NSView *> *)focusableControls {
    NSMutableArray<NSView *> *controls = [NSMutableArray arrayWithObjects:_familyButton, _sizeButton, nil];
    [controls addObjectsFromArray:_colorButtons];
    return controls;
}

- (void)syncSelectionStates {
    _familyButton.displayTitle = SNPMarkupDisplayNameForFontFamily(_selectedFontFamily);
    _familyButton.accentSelected = _fontPickerOpen;
    _sizeButton.displayTitle = [NSString stringWithFormat:@"%.0f pt", _selectedFontSize];
    _sizeButton.accentSelected = _fontSizePopupOpen;
    for (SNPMarkupSwatchButton *button in _colorButtons) {
        button.swatchSelected = (button.swatchRGB == _selectedColorRGB);
    }
}

- (void)setSelectedFontFamily:(NSString *)selectedFontFamily {
    _selectedFontFamily = [selectedFontFamily copy] ?: @"";
    [self syncSelectionStates];
}

- (void)setSelectedFontSize:(CGFloat)selectedFontSize {
    _selectedFontSize = selectedFontSize;
    [self syncSelectionStates];
}

- (void)setSelectedColorRGB:(uint32_t)selectedColorRGB {
    _selectedColorRGB = selectedColorRGB & 0xFFFFFFu;
    [self syncSelectionStates];
}

- (void)setFontPickerOpen:(BOOL)fontPickerOpen {
    if (_fontPickerOpen == fontPickerOpen) return;
    _fontPickerOpen = fontPickerOpen;
    [self syncSelectionStates];
}

- (void)setFontSizePopupOpen:(BOOL)fontSizePopupOpen {
    if (_fontSizePopupOpen == fontSizePopupOpen) return;
    _fontSizePopupOpen = fontSizePopupOpen;
    [self syncSelectionStates];
}

- (void)handleFamilyButton:(id)sender {
    (void)sender;
    if (self.onToggleFontPicker) self.onToggleFontPicker();
}

- (void)handleSizeButton:(id)sender {
    (void)sender;
    if (self.onToggleFontSizePopup) self.onToggleFontSizePopup();
}

- (void)handleColorButton:(SNPMarkupSwatchButton *)sender {
    if (![sender isKindOfClass:[SNPMarkupSwatchButton class]]) return;
    _selectedColorRGB = sender.swatchRGB;
    [self syncSelectionStates];
    if (self.onSelectColorRGB) self.onSelectColorRGB(_selectedColorRGB);
}

- (void)refreshAppearance {
    NSAppearance *appearance = self.effectiveAppearance;
    [appearance performAsCurrentDrawingAppearance:^{
        [self refreshSurfaceAppearance];
        CGColorRef sepColor = [self separatorColorForAppearance:appearance].CGColor;
        _firstSeparator.layer.backgroundColor = sepColor;
        _secondSeparator.layer.backgroundColor = sepColor;
        [_familyButton refreshAppearance];
        [_sizeButton refreshAppearance];
        for (SNPMarkupSwatchButton *button in _colorButtons) {
            [button refreshAppearance];
        }
    }];
}
@end

@interface SNPMarkupFontSizeListView : NSView
@property (nonatomic, copy) NSArray<NSNumber *> *sizes;
@property (nonatomic) CGFloat selectedSize;
@property (nonatomic) NSInteger highlightedIndex;
@property (nonatomic, copy) void (^onSelectSize)(CGFloat size);
- (void)moveHighlightBy:(NSInteger)delta;
- (void)confirmHighlighted;
@end

@implementation SNPMarkupFontSizeListView {
    NSTrackingArea *_trackingArea;
}

static const CGFloat SNPMarkupSizeRowHeight = 25.0;
static const CGFloat SNPMarkupSizeListPadY = 4.0;

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    _sizes = SNPMarkupTextFontSizePresets();
    _selectedSize = SNPMarkupDefaultTextFontSize;
    _highlightedIndex = -1;
    return self;
}

- (BOOL)isFlipped { return YES; }
- (BOOL)isOpaque { return NO; }
- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }

- (CGFloat)contentHeight {
    return _sizes.count * SNPMarkupSizeRowHeight + SNPMarkupSizeListPadY * 2.0;
}

- (void)updateTrackingAreas {
    [super updateTrackingAreas];
    if (_trackingArea) [self removeTrackingArea:_trackingArea];
    _trackingArea = [[NSTrackingArea alloc] initWithRect:NSZeroRect
                                                 options:(NSTrackingMouseEnteredAndExited |
                                                          NSTrackingMouseMoved |
                                                          NSTrackingActiveAlways |
                                                          NSTrackingInVisibleRect)
                                                   owner:self
                                                userInfo:nil];
    [self addTrackingArea:_trackingArea];
}

- (NSInteger)rowIndexAtPoint:(NSPoint)point {
    CGFloat y = point.y - SNPMarkupSizeListPadY;
    if (y < 0.0) return -1;
    NSInteger idx = (NSInteger)floor(y / SNPMarkupSizeRowHeight);
    if (idx < 0 || (NSUInteger)idx >= _sizes.count) return -1;
    return idx;
}

- (void)mouseMoved:(NSEvent *)event {
    NSPoint pt = [self convertPoint:event.locationInWindow fromView:nil];
    NSInteger idx = [self rowIndexAtPoint:pt];
    if (idx != _highlightedIndex) {
        _highlightedIndex = idx;
        self.needsDisplay = YES;
    }
}

- (void)mouseExited:(NSEvent *)event {
    (void)event;
    if (_highlightedIndex != -1) {
        _highlightedIndex = -1;
        self.needsDisplay = YES;
    }
}

- (void)mouseDown:(NSEvent *)event {
    NSPoint pt = [self convertPoint:event.locationInWindow fromView:nil];
    NSInteger idx = [self rowIndexAtPoint:pt];
    if (idx >= 0 && (NSUInteger)idx < _sizes.count) {
        CGFloat chosen = _sizes[(NSUInteger)idx].doubleValue;
        _selectedSize = chosen;
        self.needsDisplay = YES;
        if (self.onSelectSize) self.onSelectSize(chosen);
    }
}

- (void)moveHighlightBy:(NSInteger)delta {
    if (_sizes.count == 0) return;
    NSInteger current = _highlightedIndex;
    if (current < 0) {
        for (NSUInteger i = 0; i < _sizes.count; i++) {
            if (fabs(_sizes[i].doubleValue - _selectedSize) < 0.01) {
                current = (NSInteger)i;
                break;
            }
        }
    }
    NSInteger next = current < 0 ? 0 : (current + delta);
    next = MAX(0, MIN((NSInteger)_sizes.count - 1, next));
    _highlightedIndex = next;
    NSRect rowRect = NSMakeRect(0.0, SNPMarkupSizeListPadY + next * SNPMarkupSizeRowHeight, NSWidth(self.bounds), SNPMarkupSizeRowHeight);
    [self scrollRectToVisible:rowRect];
    self.needsDisplay = YES;
}

- (void)confirmHighlighted {
    if (_highlightedIndex >= 0 && (NSUInteger)_highlightedIndex < _sizes.count) {
        CGFloat chosen = _sizes[(NSUInteger)_highlightedIndex].doubleValue;
        if (self.onSelectSize) self.onSelectSize(chosen);
    }
}

- (void)drawRect:(NSRect)dirtyRect {
    NSAppearance *appearance = self.effectiveAppearance;
    BOOL dark = SNPMarkupIsDarkAppearance(appearance);
    NSFont *labelFont = [NSFont monospacedDigitSystemFontOfSize:12.0 weight:NSFontWeightMedium];
    NSColor *normalInk = dark ? [NSColor colorWithWhite:1.0 alpha:0.88] : [NSColor colorWithWhite:0.0 alpha:0.84];
    NSColor *hoverFill = dark ? [NSColor colorWithWhite:1.0 alpha:0.10] : [NSColor colorWithWhite:0.0 alpha:0.06];
    NSColor *selectedFill = SNPMarkupAccentColor(appearance, dark ? 0.20 : 0.12);
    NSColor *accentInk = SNPMarkupAccentColor(appearance, 1.0);

    for (NSUInteger i = 0; i < _sizes.count; i++) {
        NSRect rowRect = NSMakeRect(4.0, SNPMarkupSizeListPadY + i * SNPMarkupSizeRowHeight,
                                    MAX(1.0, NSWidth(self.bounds) - 8.0), SNPMarkupSizeRowHeight);
        if (!NSIntersectsRect(rowRect, dirtyRect)) continue;

        CGFloat val = _sizes[i].doubleValue;
        BOOL isSelected = fabs(val - _selectedSize) < 0.01;
        BOOL isHighlighted = ((NSInteger)i == _highlightedIndex);

        if (isSelected || isHighlighted) {
            NSColor *fill = isSelected ? selectedFill : hoverFill;
            [fill setFill];
            [[NSBezierPath bezierPathWithRoundedRect:rowRect xRadius:5.0 yRadius:5.0] fill];
        }

        NSString *text = [NSString stringWithFormat:@"%.0f pt", val];
        NSDictionary *attrs = @{
            NSFontAttributeName: labelFont,
            NSForegroundColorAttributeName: isSelected ? accentInk : normalInk,
        };
        NSSize ts = [text sizeWithAttributes:attrs];
        [text drawAtPoint:NSMakePoint(NSMinX(rowRect) + 8.0,
                                      NSMinY(rowRect) + floor((NSHeight(rowRect) - ts.height) * 0.5))
           withAttributes:attrs];

        if (isSelected) {
            NSDictionary *checkAttrs = @{
                NSFontAttributeName: [NSFont systemFontOfSize:11.0 weight:NSFontWeightSemibold],
                NSForegroundColorAttributeName: accentInk,
            };
            NSString *check = @"✓";
            NSSize cs = [check sizeWithAttributes:checkAttrs];
            [check drawAtPoint:NSMakePoint(NSMaxX(rowRect) - cs.width - 7.0,
                                           NSMinY(rowRect) + floor((NSHeight(rowRect) - cs.height) * 0.5))
                withAttributes:checkAttrs];
        }
    }
}
@end

@interface SNPMarkupFontSizePopupView : SNPMarkupFloatingSurfaceView
@property (nonatomic) CGFloat selectedSize;
@property (nonatomic, copy) void (^onSelectSize)(CGFloat size);
- (CGSize)preferredPopupSize;
- (void)prepareForPresentationWithSelectedSize:(CGFloat)size;
- (void)moveHighlightBy:(NSInteger)delta;
- (void)confirmHighlighted;
@end

@implementation SNPMarkupFontSizePopupView {
    NSScrollView *_scrollView;
    SNPMarkupFontSizeListView *_listView;
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;

    _scrollView = [[NSScrollView alloc] initWithFrame:NSZeroRect];
    _scrollView.drawsBackground = NO;
    _scrollView.borderType = NSNoBorder;
    _scrollView.hasVerticalScroller = YES;
    _scrollView.autohidesScrollers = YES;
    _scrollView.scrollerStyle = NSScrollerStyleOverlay;

    _listView = [[SNPMarkupFontSizeListView alloc] initWithFrame:NSMakeRect(0, 0, 84.0, 220.0)];
    __weak typeof(self) weakSelf = self;
    _listView.onSelectSize = ^(CGFloat size) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (strongSelf && strongSelf.onSelectSize) strongSelf.onSelectSize(size);
    };
    _scrollView.documentView = _listView;
    [self.surfaceView addSubview:_scrollView];

    [self refreshAppearance];
    return self;
}

- (CGSize)preferredPopupSize {
    CGFloat contentH = [_listView contentHeight];
    return CGSizeMake(86.0, MIN(220.0, contentH));
}

- (void)layout {
    [super layout];
    NSRect bounds = self.surfaceView.bounds;
    _scrollView.frame = bounds;
    CGFloat contentH = MAX(NSHeight(bounds), [_listView contentHeight]);
    _listView.frame = NSMakeRect(0.0, 0.0, NSWidth(bounds), contentH);
}

- (void)setSelectedSize:(CGFloat)selectedSize {
    _selectedSize = selectedSize;
    _listView.selectedSize = selectedSize;
    _listView.needsDisplay = YES;
}

- (void)prepareForPresentationWithSelectedSize:(CGFloat)size {
    _selectedSize = size;
    _listView.selectedSize = size;
    _listView.highlightedIndex = -1;
    [self layoutSubtreeIfNeeded];
    NSArray<NSNumber *> *sizes = _listView.sizes;
    for (NSUInteger i = 0; i < sizes.count; i++) {
        if (fabs(sizes[i].doubleValue - size) < 0.01) {
            NSRect r = NSMakeRect(0.0, SNPMarkupSizeListPadY + i * SNPMarkupSizeRowHeight,
                                  NSWidth(_listView.bounds), SNPMarkupSizeRowHeight);
            [_listView scrollRectToVisible:r];
            break;
        }
    }
    _listView.needsDisplay = YES;
}

- (void)moveHighlightBy:(NSInteger)delta {
    [_listView moveHighlightBy:delta];
}

- (void)confirmHighlighted {
    [_listView confirmHighlighted];
}

- (void)refreshAppearance {
    [super refreshAppearance];
    _listView.needsDisplay = YES;
}
@end

@interface SNPMarkupFontSearchField : NSTextField
@end

@implementation SNPMarkupFontSearchField
- (BOOL)performKeyEquivalent:(NSEvent *)event {
    NSText *editor = self.currentEditor;
    if (!event || !editor || self.window.firstResponder != editor) {
        return [super performKeyEquivalent:event];
    }
    if ([editor isKindOfClass:[NSTextView class]] && [(NSTextView *)editor hasMarkedText]) {
        return NO;
    }
    NSEventModifierFlags relevant = event.modifierFlags &
        (NSEventModifierFlagCommand | NSEventModifierFlagOption | NSEventModifierFlagControl | NSEventModifierFlagShift);
    NSString *chars = event.charactersIgnoringModifiers.lowercaseString;
    if (relevant == NSEventModifierFlagCommand) {
        if ([chars isEqualToString:@"a"] || event.keyCode == kVK_ANSI_A) {
            [editor selectAll:nil];
            return YES;
        }
        if ([chars isEqualToString:@"c"] || event.keyCode == kVK_ANSI_C) {
            [editor copy:nil];
            return YES;
        }
        if ([chars isEqualToString:@"x"] || event.keyCode == kVK_ANSI_X) {
            [editor cut:nil];
            return YES;
        }
        if ([chars isEqualToString:@"v"] || event.keyCode == kVK_ANSI_V) {
            [editor paste:nil];
            return YES;
        }
        if ([chars isEqualToString:@"z"] || event.keyCode == kVK_ANSI_Z) {
            [editor.undoManager undo];
            return YES;
        }
    } else if (relevant == (NSEventModifierFlagCommand | NSEventModifierFlagShift)) {
        if ([chars isEqualToString:@"z"] || event.keyCode == kVK_ANSI_Z) {
            [editor.undoManager redo];
            return YES;
        }
    }
    return [super performKeyEquivalent:event];
}
@end

typedef NS_ENUM(NSInteger, SNPMarkupFontRowKind) {
    SNPMarkupFontRowHeader = 0,
    SNPMarkupFontRowItem,
    SNPMarkupFontRowEmpty,
};

@interface SNPMarkupFontRow : NSObject
@property (nonatomic) SNPMarkupFontRowKind kind;
@property (nonatomic, copy) NSString *title;
@property (nonatomic, copy) NSString *familyName; // Empty string for System Font.
@end

@implementation SNPMarkupFontRow
@end

@interface SNPMarkupFontListView : NSView
@property (nonatomic, copy) NSArray<SNPMarkupFontRow *> *rows;
@property (nonatomic, copy) NSString *selectedFamily;
@property (nonatomic) NSInteger highlightedIndex;
@property (nonatomic, copy) void (^onSelectFamily)(NSString *familyName);
- (CGFloat)contentHeight;
- (void)moveHighlightBy:(NSInteger)delta;
- (void)confirmHighlighted;
- (void)scrollToSelectedRow;
@end

@implementation SNPMarkupFontListView {
    NSTrackingArea *_trackingArea;
    NSMutableArray<NSNumber *> *_rowOffsets;
    CGFloat _contentHeight;
}

static const CGFloat SNPMarkupFontHeaderHeight = 22.0;
static const CGFloat SNPMarkupFontItemHeight = 27.0;
static const CGFloat SNPMarkupFontEmptyHeight = 44.0;
static const CGFloat SNPMarkupFontListPadY = 4.0;

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    _rows = @[];
    _selectedFamily = @"";
    _highlightedIndex = -1;
    _rowOffsets = [NSMutableArray array];
    _contentHeight = SNPMarkupFontListPadY * 2.0;
    return self;
}

- (BOOL)isFlipped { return YES; }
- (BOOL)isOpaque { return NO; }
- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }

- (CGFloat)heightForRow:(SNPMarkupFontRow *)row {
    switch (row.kind) {
        case SNPMarkupFontRowHeader: return SNPMarkupFontHeaderHeight;
        case SNPMarkupFontRowEmpty: return SNPMarkupFontEmptyHeight;
        case SNPMarkupFontRowItem: return SNPMarkupFontItemHeight;
    }
    return SNPMarkupFontItemHeight;
}

- (void)setRows:(NSArray<SNPMarkupFontRow *> *)rows {
    _rows = [rows copy] ?: @[];
    [_rowOffsets removeAllObjects];
    CGFloat y = SNPMarkupFontListPadY;
    for (SNPMarkupFontRow *row in _rows) {
        [_rowOffsets addObject:@(y)];
        y += [self heightForRow:row];
    }
    _contentHeight = y + SNPMarkupFontListPadY;
    _highlightedIndex = -1;
    for (NSUInteger i = 0; i < _rows.count; i++) {
        if (_rows[i].kind == SNPMarkupFontRowItem) {
            if ([_rows[i].familyName isEqualToString:(_selectedFamily ?: @"")]) {
                _highlightedIndex = (NSInteger)i;
                break;
            }
            if (_highlightedIndex < 0) _highlightedIndex = (NSInteger)i;
        }
    }
    self.needsDisplay = YES;
}

- (CGFloat)contentHeight {
    return _contentHeight;
}

- (void)updateTrackingAreas {
    [super updateTrackingAreas];
    if (_trackingArea) [self removeTrackingArea:_trackingArea];
    _trackingArea = [[NSTrackingArea alloc] initWithRect:NSZeroRect
                                                 options:(NSTrackingMouseEnteredAndExited |
                                                          NSTrackingMouseMoved |
                                                          NSTrackingActiveAlways |
                                                          NSTrackingInVisibleRect)
                                                   owner:self
                                                userInfo:nil];
    [self addTrackingArea:_trackingArea];
}

- (NSInteger)selectableRowAtPoint:(NSPoint)point {
    for (NSUInteger i = 0; i < _rows.count; i++) {
        CGFloat y = _rowOffsets[i].doubleValue;
        CGFloat h = [self heightForRow:_rows[i]];
        if (point.y >= y && point.y < y + h) {
            return _rows[i].kind == SNPMarkupFontRowItem ? (NSInteger)i : -1;
        }
    }
    return -1;
}

- (void)mouseMoved:(NSEvent *)event {
    NSPoint pt = [self convertPoint:event.locationInWindow fromView:nil];
    NSInteger idx = [self selectableRowAtPoint:pt];
    if (idx != _highlightedIndex) {
        _highlightedIndex = idx;
        self.needsDisplay = YES;
    }
}

- (void)mouseExited:(NSEvent *)event {
    (void)event;
    if (_highlightedIndex != -1) {
        _highlightedIndex = -1;
        self.needsDisplay = YES;
    }
}

- (void)mouseDown:(NSEvent *)event {
    NSPoint pt = [self convertPoint:event.locationInWindow fromView:nil];
    NSInteger idx = [self selectableRowAtPoint:pt];
    if (idx >= 0 && (NSUInteger)idx < _rows.count) {
        NSString *family = _rows[(NSUInteger)idx].familyName ?: @"";
        _selectedFamily = family;
        self.needsDisplay = YES;
        if (self.onSelectFamily) self.onSelectFamily(family);
    }
}

- (void)moveHighlightBy:(NSInteger)delta {
    if (_rows.count == 0 || delta == 0) return;
    NSInteger step = delta > 0 ? 1 : -1;
    NSInteger start = _highlightedIndex;
    if (start < 0 || (NSUInteger)start >= _rows.count) {
        start = step > 0 ? -1 : (NSInteger)_rows.count;
    }
    for (NSInteger idx = start + step; idx >= 0 && (NSUInteger)idx < _rows.count; idx += step) {
        if (_rows[(NSUInteger)idx].kind == SNPMarkupFontRowItem) {
            _highlightedIndex = idx;
            CGFloat y = _rowOffsets[(NSUInteger)idx].doubleValue;
            CGFloat h = [self heightForRow:_rows[(NSUInteger)idx]];
            [self scrollRectToVisible:NSMakeRect(0.0, y, NSWidth(self.bounds), h)];
            self.needsDisplay = YES;
            return;
        }
    }
}

- (void)confirmHighlighted {
    if (_highlightedIndex >= 0 && (NSUInteger)_highlightedIndex < _rows.count) {
        SNPMarkupFontRow *row = _rows[(NSUInteger)_highlightedIndex];
        if (row.kind == SNPMarkupFontRowItem && self.onSelectFamily) {
            self.onSelectFamily(row.familyName ?: @"");
            return;
        }
    }
    for (SNPMarkupFontRow *row in _rows) {
        if (row.kind == SNPMarkupFontRowItem) {
            if (self.onSelectFamily) self.onSelectFamily(row.familyName ?: @"");
            return;
        }
    }
}

- (void)scrollToSelectedRow {
    for (NSUInteger i = 0; i < _rows.count; i++) {
        if (_rows[i].kind == SNPMarkupFontRowItem &&
            [_rows[i].familyName isEqualToString:(_selectedFamily ?: @"")]) {
            CGFloat y = _rowOffsets[i].doubleValue;
            CGFloat h = [self heightForRow:_rows[i]];
            [self scrollRectToVisible:NSMakeRect(0.0, MAX(0.0, y - 24.0), NSWidth(self.bounds), h + 48.0)];
            return;
        }
    }
    [self scrollPoint:NSZeroPoint];
}

- (void)drawRect:(NSRect)dirtyRect {
    NSAppearance *appearance = self.effectiveAppearance;
    BOOL dark = SNPMarkupIsDarkAppearance(appearance);
    NSFont *headerFont = [NSFont systemFontOfSize:10.5 weight:NSFontWeightSemibold];
    NSFont *itemFont = [NSFont systemFontOfSize:12.0 weight:NSFontWeightRegular];
    NSFont *itemSelectedFont = [NSFont systemFontOfSize:12.0 weight:NSFontWeightMedium];
    NSFont *checkFont = [NSFont systemFontOfSize:11.0 weight:NSFontWeightSemibold];

    NSColor *headerInk = dark ? [NSColor colorWithWhite:1.0 alpha:0.46] : [NSColor colorWithWhite:0.0 alpha:0.44];
    NSColor *normalInk = dark ? [NSColor colorWithWhite:1.0 alpha:0.88] : [NSColor colorWithWhite:0.0 alpha:0.84];
    NSColor *sampleInk = dark ? [NSColor colorWithWhite:1.0 alpha:0.44] : [NSColor colorWithWhite:0.0 alpha:0.40];
    NSColor *hoverFill = dark ? [NSColor colorWithWhite:1.0 alpha:0.10] : [NSColor colorWithWhite:0.0 alpha:0.06];
    NSColor *selectedFill = SNPMarkupAccentColor(appearance, dark ? 0.20 : 0.12);
    NSColor *accentInk = SNPMarkupAccentColor(appearance, 1.0);

    NSMutableParagraphStyle *tailStyle = [[NSMutableParagraphStyle alloc] init];
    tailStyle.lineBreakMode = NSLineBreakByTruncatingTail;
    tailStyle.alignment = NSTextAlignmentLeft;

    CGFloat boundsW = NSWidth(self.bounds);
    for (NSUInteger i = 0; i < _rows.count; i++) {
        SNPMarkupFontRow *row = _rows[i];
        CGFloat y = _rowOffsets[i].doubleValue;
        CGFloat h = [self heightForRow:row];
        NSRect fullRect = NSMakeRect(0.0, y, boundsW, h);
        if (!NSIntersectsRect(fullRect, dirtyRect)) continue;

        if (row.kind == SNPMarkupFontRowHeader) {
            NSDictionary *attrs = @{
                NSFontAttributeName: headerFont,
                NSForegroundColorAttributeName: headerInk,
            };
            NSSize ts = [row.title sizeWithAttributes:attrs];
            [row.title drawAtPoint:NSMakePoint(12.0, y + floor((h - ts.height) * 0.5) + 1.0)
                    withAttributes:attrs];
            continue;
        }

        if (row.kind == SNPMarkupFontRowEmpty) {
            NSMutableParagraphStyle *center = [[NSMutableParagraphStyle alloc] init];
            center.alignment = NSTextAlignmentCenter;
            NSDictionary *attrs = @{
                NSFontAttributeName: itemFont,
                NSForegroundColorAttributeName: headerInk,
                NSParagraphStyleAttributeName: center,
            };
            NSSize ts = [row.title sizeWithAttributes:attrs];
            [row.title drawInRect:NSMakeRect(12.0, y + floor((h - ts.height) * 0.5), MAX(1.0, boundsW - 24.0), ts.height)
                   withAttributes:attrs];
            continue;
        }

        NSRect pillRect = NSMakeRect(6.0, y + 1.0, MAX(1.0, boundsW - 12.0), h - 2.0);
        BOOL isSelected = [row.familyName isEqualToString:(_selectedFamily ?: @"")];
        BOOL isHighlighted = ((NSInteger)i == _highlightedIndex);

        if (isSelected || isHighlighted) {
            NSColor *fill = isSelected ? selectedFill : hoverFill;
            [fill setFill];
            [[NSBezierPath bezierPathWithRoundedRect:pillRect xRadius:6.0 yRadius:6.0] fill];
        }

        CGFloat rightEdge = NSMaxX(pillRect) - 8.0;
        if (isSelected) {
            NSDictionary *checkAttrs = @{
                NSFontAttributeName: checkFont,
                NSForegroundColorAttributeName: accentInk,
            };
            NSString *check = @"✓";
            NSSize cs = [check sizeWithAttributes:checkAttrs];
            [check drawAtPoint:NSMakePoint(rightEdge - cs.width,
                                           NSMinY(pillRect) + floor((NSHeight(pillRect) - cs.height) * 0.5))
                withAttributes:checkAttrs];
            rightEdge -= (cs.width + 6.0);
        }

        NSFont *previewFont = SNPMarkupResolveTextFont(row.familyName, 11.5);
        NSDictionary *sampleAttrs = @{
            NSFontAttributeName: previewFont,
            NSForegroundColorAttributeName: isSelected ? [accentInk colorWithAlphaComponent:0.85] : sampleInk,
        };
        NSString *sample = @"Aa";
        NSSize ss = [sample sizeWithAttributes:sampleAttrs];
        CGFloat sampleW = MIN(26.0, ceil(ss.width));
        [sample drawInRect:NSMakeRect(rightEdge - sampleW,
                                      NSMinY(pillRect) + floor((NSHeight(pillRect) - ss.height) * 0.5),
                                      sampleW,
                                      ss.height)
            withAttributes:sampleAttrs];
        rightEdge -= (sampleW + 6.0);

        NSDictionary *titleAttrs = @{
            NSFontAttributeName: isSelected ? itemSelectedFont : itemFont,
            NSForegroundColorAttributeName: isSelected ? accentInk : normalInk,
            NSParagraphStyleAttributeName: tailStyle,
        };
        NSSize ts = [row.title sizeWithAttributes:titleAttrs];
        CGFloat titleX = NSMinX(pillRect) + 8.0;
        CGFloat titleW = MAX(10.0, rightEdge - titleX);
        [row.title drawInRect:NSMakeRect(titleX,
                                         NSMinY(pillRect) + floor((NSHeight(pillRect) - ts.height) * 0.5),
                                         titleW,
                                         ts.height)
               withAttributes:titleAttrs];
    }
}
@end

@interface SNPMarkupFontPickerView : SNPMarkupFloatingSurfaceView <NSTextFieldDelegate>
@property (nonatomic, readonly) SNPMarkupFontSearchField *searchField;
@property (nonatomic, copy) void (^onSelectFontFamily)(NSString *familyName);
- (CGSize)preferredPopupSize;
- (void)prepareForPresentationWithSelectedFamily:(NSString *)selectedFamily;
- (BOOL)hasSearchMarkedText;
- (void)moveHighlightBy:(NSInteger)delta;
- (void)confirmHighlighted;
@end

@implementation SNPMarkupFontPickerView {
    NSView *_searchBox;
    NSImageView *_searchIconView;
    SNPMarkupFontSearchField *_searchField;
    NSButton *_clearButton;
    NSView *_divider;
    NSScrollView *_scrollView;
    SNPMarkupFontListView *_listView;
    NSArray<NSString *> *_allFamilies;
    NSArray<NSString *> *_recentFamilies;
    NSString *_selectedFamily;
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    [self setAccessibilityElement:NO];
    [self setAccessibilityRole:NSAccessibilityGroupRole];
    [self setAccessibilityLabel:SNPMarkupLocalized(@"Font Family")];

    _searchBox = [[NSView alloc] initWithFrame:NSZeroRect];
    _searchBox.wantsLayer = YES;
    _searchBox.layer.cornerRadius = 6.0;
    _searchBox.layer.borderWidth = 1.0;
    [self.surfaceView addSubview:_searchBox];

    NSImageSymbolConfiguration *iconCfg =
        [NSImageSymbolConfiguration configurationWithPointSize:11.0 weight:NSFontWeightMedium];
    NSImage *searchImg = [NSImage imageWithSystemSymbolName:@"magnifyingglass" accessibilityDescription:nil];
    searchImg = searchImg ? ([searchImg imageWithSymbolConfiguration:iconCfg] ?: searchImg) : nil;
    searchImg.template = YES;
    _searchIconView = [[NSImageView alloc] initWithFrame:NSZeroRect];
    _searchIconView.image = searchImg;
    [_searchBox addSubview:_searchIconView];

    _searchField = [[SNPMarkupFontSearchField alloc] initWithFrame:NSZeroRect];
    _searchField.bordered = NO;
    _searchField.bezeled = NO;
    _searchField.drawsBackground = NO;
    _searchField.focusRingType = NSFocusRingTypeNone;
    _searchField.font = [NSFont systemFontOfSize:12.0 weight:NSFontWeightRegular];
    _searchField.placeholderString = SNPMarkupLocalized(@"Search local fonts");
    _searchField.accessibilityLabel = SNPMarkupLocalized(@"Search local fonts");
    _searchField.lineBreakMode = NSLineBreakByClipping;
    _searchField.usesSingleLineMode = YES;
    _searchField.delegate = self;
    [_searchBox addSubview:_searchField];

    NSImage *clearImg = [NSImage imageWithSystemSymbolName:@"xmark.circle.fill" accessibilityDescription:nil];
    clearImg = clearImg ? ([clearImg imageWithSymbolConfiguration:iconCfg] ?: clearImg) : nil;
    clearImg.template = YES;
    _clearButton = [[NSButton alloc] initWithFrame:NSZeroRect];
    _clearButton.bordered = NO;
    _clearButton.image = clearImg;
    _clearButton.imagePosition = NSImageOnly;
    _clearButton.title = @"";
    _clearButton.target = self;
    _clearButton.action = @selector(handleClearSearch:);
    _clearButton.hidden = YES;
    [_searchBox addSubview:_clearButton];

    _divider = [[NSView alloc] initWithFrame:NSZeroRect];
    _divider.wantsLayer = YES;
    [self.surfaceView addSubview:_divider];

    _scrollView = [[NSScrollView alloc] initWithFrame:NSZeroRect];
    _scrollView.drawsBackground = NO;
    _scrollView.borderType = NSNoBorder;
    _scrollView.hasVerticalScroller = YES;
    _scrollView.autohidesScrollers = YES;
    _scrollView.scrollerStyle = NSScrollerStyleOverlay;

    _listView = [[SNPMarkupFontListView alloc] initWithFrame:NSMakeRect(0.0, 0.0, 236.0, 240.0)];
    __weak typeof(self) weakSelf = self;
    _listView.onSelectFamily = ^(NSString *familyName) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (strongSelf && strongSelf.onSelectFontFamily) {
            strongSelf.onSelectFontFamily(familyName);
        }
    };
    _scrollView.documentView = _listView;
    [self.surfaceView addSubview:_scrollView];

    [self refreshAppearance];
    return self;
}

- (SNPMarkupFontSearchField *)searchField { return _searchField; }

- (CGSize)preferredPopupSize {
    return CGSizeMake(236.0, 288.0);
}

- (void)layout {
    [super layout];
    NSRect bounds = self.surfaceView.bounds;
    CGFloat w = NSWidth(bounds);
    CGFloat h = NSHeight(bounds);
    const CGFloat pad = 8.0;
    const CGFloat searchH = 26.0;

    // surfaceView is non-flipped (Y-up).
    CGFloat searchY = h - pad - searchH;
    _searchBox.frame = NSMakeRect(pad, searchY, MAX(20.0, w - pad * 2.0), searchH);
    _searchIconView.frame = NSMakeRect(7.0, floor((searchH - 13.0) * 0.5), 13.0, 13.0);

    CGFloat clearSize = 15.0;
    _clearButton.frame = NSMakeRect(NSWidth(_searchBox.bounds) - clearSize - 5.0,
                                    floor((searchH - clearSize) * 0.5),
                                    clearSize,
                                    clearSize);

    CGFloat fieldRight = _clearButton.hidden ? (NSWidth(_searchBox.bounds) - 6.0) : (NSMinX(_clearButton.frame) - 3.0);
    CGFloat fieldH = 17.0;
    _searchField.frame = NSMakeRect(24.0, floor((searchH - fieldH) * 0.5), MAX(10.0, fieldRight - 24.0), fieldH);

    CGFloat dividerY = searchY - 7.0;
    _divider.frame = NSMakeRect(0.0, dividerY, w, 1.0);

    CGFloat scrollH = MAX(10.0, dividerY);
    _scrollView.frame = NSMakeRect(0.0, 0.0, w, scrollH);
    CGFloat contentH = MAX(scrollH, [_listView contentHeight]);
    _listView.frame = NSMakeRect(0.0, 0.0, w, contentH);
}

- (void)prepareForPresentationWithSelectedFamily:(NSString *)selectedFamily {
    if (!_allFamilies) {
        _allFamilies = SNPMarkupAvailableLocalFontFamilies();
    }
    _recentFamilies = SNPMarkupRecentTextFontFamilies();
    _selectedFamily = [selectedFamily copy] ?: @"";
    _searchField.stringValue = @"";
    _clearButton.hidden = YES;
    _listView.selectedFamily = _selectedFamily;
    [self rebuildRowsForQuery:@""];
    [self layoutSubtreeIfNeeded];
    [_listView scrollToSelectedRow];
}

- (void)rebuildRowsForQuery:(NSString *)rawQuery {
    NSString *query = [rawQuery stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceAndNewlineCharacterSet];
    _clearButton.hidden = (rawQuery.length == 0);

    NSMutableArray<SNPMarkupFontRow *> *rows = [NSMutableArray array];
    NSString *sysName = SNPMarkupDisplayNameForFontFamily(@"");

    if (query.length == 0) {
        SNPMarkupFontRow *sysRow = [[SNPMarkupFontRow alloc] init];
        sysRow.kind = SNPMarkupFontRowItem;
        sysRow.title = sysName;
        sysRow.familyName = @"";
        [rows addObject:sysRow];

        if (_recentFamilies.count > 0) {
            SNPMarkupFontRow *recentHeader = [[SNPMarkupFontRow alloc] init];
            recentHeader.kind = SNPMarkupFontRowHeader;
            recentHeader.title = SNPMarkupLocalized(@"Recently Used");
            [rows addObject:recentHeader];

            for (NSString *family in _recentFamilies) {
                SNPMarkupFontRow *row = [[SNPMarkupFontRow alloc] init];
                row.kind = SNPMarkupFontRowItem;
                row.title = SNPMarkupDisplayNameForFontFamily(family);
                row.familyName = family;
                [rows addObject:row];
            }
        }

        SNPMarkupFontRow *allHeader = [[SNPMarkupFontRow alloc] init];
        allHeader.kind = SNPMarkupFontRowHeader;
        allHeader.title = SNPMarkupLocalized(@"All Fonts");
        [rows addObject:allHeader];

        for (NSString *family in _allFamilies) {
            SNPMarkupFontRow *row = [[SNPMarkupFontRow alloc] init];
            row.kind = SNPMarkupFontRowItem;
            row.title = SNPMarkupDisplayNameForFontFamily(family);
            row.familyName = family;
            [rows addObject:row];
        }
    } else {
        NSStringCompareOptions opts = NSCaseInsensitiveSearch | NSDiacriticInsensitiveSearch;
        if ([sysName rangeOfString:query options:opts].location != NSNotFound ||
            [@"System Font" rangeOfString:query options:opts].location != NSNotFound) {
            SNPMarkupFontRow *sysRow = [[SNPMarkupFontRow alloc] init];
            sysRow.kind = SNPMarkupFontRowItem;
            sysRow.title = sysName;
            sysRow.familyName = @"";
            [rows addObject:sysRow];
        }

        for (NSString *family in _allFamilies) {
            NSString *displayName = SNPMarkupDisplayNameForFontFamily(family);
            if ([family rangeOfString:query options:opts].location != NSNotFound ||
                [displayName rangeOfString:query options:opts].location != NSNotFound) {
                SNPMarkupFontRow *row = [[SNPMarkupFontRow alloc] init];
                row.kind = SNPMarkupFontRowItem;
                row.title = displayName;
                row.familyName = family;
                [rows addObject:row];
            }
        }

        if (rows.count == 0) {
            SNPMarkupFontRow *emptyRow = [[SNPMarkupFontRow alloc] init];
            emptyRow.kind = SNPMarkupFontRowEmpty;
            emptyRow.title = SNPMarkupLocalized(@"No Matching Fonts");
            [rows addObject:emptyRow];
        }
    }

    _listView.rows = rows;
    CGFloat contentH = MAX(NSHeight(_scrollView.bounds), [_listView contentHeight]);
    _listView.frame = NSMakeRect(0.0, 0.0, NSWidth(_scrollView.bounds), contentH);
    [_listView scrollPoint:NSZeroPoint];
    [self setNeedsLayout:YES];
}

- (void)controlTextDidChange:(NSNotification *)notification {
    (void)notification;
    [self rebuildRowsForQuery:_searchField.stringValue];
}

- (void)handleClearSearch:(id)sender {
    (void)sender;
    _searchField.stringValue = @"";
    [self rebuildRowsForQuery:@""];
    [self.window makeFirstResponder:_searchField];
}

- (BOOL)hasSearchMarkedText {
    NSText *editor = _searchField.currentEditor;
    if ([editor isKindOfClass:[NSTextView class]]) {
        return [(NSTextView *)editor hasMarkedText];
    }
    return NO;
}

- (void)moveHighlightBy:(NSInteger)delta {
    [_listView moveHighlightBy:delta];
}

- (void)confirmHighlighted {
    [_listView confirmHighlighted];
}

- (void)refreshAppearance {
    NSAppearance *appearance = self.effectiveAppearance;
    [appearance performAsCurrentDrawingAppearance:^{
        [self refreshSurfaceAppearance];
        BOOL dark = SNPMarkupIsDarkAppearance(appearance);
        _searchBox.layer.backgroundColor = (dark ? [NSColor colorWithWhite:1.0 alpha:0.08] : [NSColor colorWithWhite:0.0 alpha:0.045]).CGColor;
        _searchBox.layer.borderColor = (dark ? [NSColor colorWithWhite:1.0 alpha:0.12] : [NSColor colorWithWhite:0.0 alpha:0.09]).CGColor;
        _searchIconView.contentTintColor = dark ? [NSColor colorWithWhite:1.0 alpha:0.50] : [NSColor colorWithWhite:0.0 alpha:0.45];
        _clearButton.contentTintColor = dark ? [NSColor colorWithWhite:1.0 alpha:0.48] : [NSColor colorWithWhite:0.0 alpha:0.42];
        _searchField.textColor = dark ? [NSColor colorWithWhite:1.0 alpha:0.92] : [NSColor colorWithWhite:0.0 alpha:0.88];
        _divider.layer.backgroundColor = [self separatorColorForAppearance:appearance].CGColor;
        _listView.needsDisplay = YES;
    }];
}
@end

static const CFTimeInterval SNPRedactionWipeDuration = 0.18;
static const CFTimeInterval SNPRedactionFadeDuration = 0.10;
static const CGFloat SNPMarkupHandleHitRadius = 6.5;
static const CGFloat SNPOutlineGripOffset = 8;
static const NSUInteger SNPMarkupMaxUndoEntries = 100;

typedef NS_ENUM(NSInteger, SNPRedactionDragMode) {
    SNPRedactionDragNone = 0,
    SNPRedactionDragDraw,
    SNPRedactionDragMove,
    SNPRedactionDragResize,
};

typedef struct {
    CGRect rect;
    SNPMarkupResizeEdges edges;
} SNPRegionDragZone;

static void SNPRegionDragZones(CGRect rect, SNPRegionDragZone zones[9]) {
    const CGFloat edgeOutset = 5.0;
    // Preserve a center grab area even when the selection is only a few points wide.
    CGFloat insetX = MIN(4.0, CGRectGetWidth(rect) / 4.0);
    CGFloat insetY = MIN(4.0, CGRectGetHeight(rect) / 4.0);
    CGFloat x[] = { CGRectGetMinX(rect) - edgeOutset, CGRectGetMinX(rect) + insetX,
                    CGRectGetMaxX(rect) - insetX, CGRectGetMaxX(rect) + edgeOutset };
    CGFloat y[] = { CGRectGetMinY(rect) - edgeOutset, CGRectGetMinY(rect) + insetY,
                    CGRectGetMaxY(rect) - insetY, CGRectGetMaxY(rect) + edgeOutset };
    SNPMarkupResizeEdges horizontal[] = { SNPMarkupResizeLeft, SNPMarkupResizeNone, SNPMarkupResizeRight };
    SNPMarkupResizeEdges vertical[] = { SNPMarkupResizeTop, SNPMarkupResizeNone, SNPMarkupResizeBottom };
    for (NSUInteger row = 0; row < 3; row++) {
        for (NSUInteger column = 0; column < 3; column++) {
            zones[row * 3 + column] = (SNPRegionDragZone){
                CGRectMake(x[column], y[row], x[column + 1] - x[column], y[row + 1] - y[row]),
                horizontal[column] | vertical[row],
            };
        }
    }
}

static BOOL SNPRegionDragAtPoint(CGRect rect, CGPoint point, SNPMarkupResizeEdges *edges) {
    SNPRegionDragZone zones[9];
    SNPRegionDragZones(rect, zones);
    for (NSUInteger i = 0; i < 9; i++) {
        if (CGRectContainsPoint(zones[i].rect, point)) {
            *edges = zones[i].edges;
            return YES;
        }
    }
    return NO;
}

static NSCursor *SNPRegionDragCursor(SNPMarkupResizeEdges edges, BOOL dragging) {
    if (edges == SNPMarkupResizeNone) return dragging ? NSCursor.closedHandCursor : NSCursor.openHandCursor;
#if __MAC_OS_X_VERSION_MAX_ALLOWED >= 150000
    if (@available(macOS 15.0, *)) {
        NSCursorFrameResizePosition position = 0;
        if (edges & SNPMarkupResizeLeft) position |= NSCursorFrameResizePositionLeft;
        if (edges & SNPMarkupResizeRight) position |= NSCursorFrameResizePositionRight;
        if (edges & SNPMarkupResizeTop) position |= NSCursorFrameResizePositionTop;
        if (edges & SNPMarkupResizeBottom) position |= NSCursorFrameResizePositionBottom;
        return [NSCursor frameResizeCursorFromPosition:position inDirections:NSCursorFrameResizeDirectionsAll];
    }
#endif
    BOOL horizontal = (edges & (SNPMarkupResizeLeft | SNPMarkupResizeRight)) != 0;
    BOOL vertical = (edges & (SNPMarkupResizeTop | SNPMarkupResizeBottom)) != 0;
    if (horizontal && vertical) return NSCursor.crosshairCursor;
    return horizontal ? NSCursor.resizeLeftRightCursor : NSCursor.resizeUpDownCursor;
}

@interface SNPCanvasRedactionItem : NSObject <NSCopying>
@property (nonatomic) uint64_t itemID;
@property (nonatomic) CGRect bounds; // Normalized top-left [0, 1].
@property (nonatomic) SNPRedactionStyle style;
@property (nonatomic) SNPRedactionOrigin origin;
@property (nonatomic) CFTimeInterval wipeStartTime;
@property (nonatomic) CGFloat wipeStartProgress;
@property (nonatomic) BOOL wipeFadeOnly;
@property (nonatomic) CGImageRef cachedMosaicTile;
- (CGFloat)wipeProgressAtTime:(CFTimeInterval)now clearing:(BOOL)clearing;
- (void)invalidateMosaicCache;
@end

@implementation SNPCanvasRedactionItem

- (void)dealloc {
    if (_cachedMosaicTile) {
        CGImageRelease(_cachedMosaicTile);
        _cachedMosaicTile = NULL;
    }
}

- (void)setBounds:(CGRect)bounds {
    if (CGRectEqualToRect(_bounds, bounds)) return;
    _bounds = bounds;
    [self invalidateMosaicCache];
}

- (void)setCachedMosaicTile:(CGImageRef)cachedMosaicTile {
    if (_cachedMosaicTile == cachedMosaicTile) return;
    if (_cachedMosaicTile) CGImageRelease(_cachedMosaicTile);
    _cachedMosaicTile = cachedMosaicTile ? CGImageRetain(cachedMosaicTile) : NULL;
}

- (void)invalidateMosaicCache {
    if (_cachedMosaicTile) {
        CGImageRelease(_cachedMosaicTile);
        _cachedMosaicTile = NULL;
    }
}

- (CGFloat)wipeProgressAtTime:(CFTimeInterval)now clearing:(BOOL)clearing {
    if (_wipeStartTime <= 0.0) return clearing ? 0.0 : 1.0;

    CFTimeInterval duration = _wipeFadeOnly ? SNPRedactionFadeDuration : SNPRedactionWipeDuration;
    CGFloat t = (CGFloat)MAX(0.0, MIN(1.0, (now - _wipeStartTime) / duration));
    if (clearing) return _wipeStartProgress * (1.0 - t * t * t);

    CGFloat progress = _wipeFadeOnly ? t : 1.0 - pow(1.0 - t, 3.0);
    return _wipeStartProgress + (1.0 - _wipeStartProgress) * progress;
}

- (id)copyWithZone:(NSZone *)zone {
    SNPCanvasRedactionItem *copy = [[SNPCanvasRedactionItem allocWithZone:zone] init];
    copy->_itemID = _itemID;
    copy->_bounds = _bounds;
    copy->_style = _style;
    copy->_origin = _origin;
    copy->_wipeStartTime = 0.0;
    copy->_wipeFadeOnly = NO;
    copy->_cachedMosaicTile = NULL;
    return copy;
}

@end

@interface SNPCanvasTextItem : NSObject <NSCopying>
@property (nonatomic) uint64_t itemID;
@property (nonatomic, copy) NSString *text;
@property (nonatomic) CGPoint normalizedOrigin; // Normalized top-left [0, 1].
@property (nonatomic, copy) NSString *fontFamily;
@property (nonatomic) CGFloat fontSize;
@property (nonatomic) uint32_t rgb;
@end

@implementation SNPCanvasTextItem

- (id)copyWithZone:(NSZone *)zone {
    SNPCanvasTextItem *copy = [[SNPCanvasTextItem allocWithZone:zone] init];
    copy->_itemID = _itemID;
    copy->_text = [_text copy] ?: @"";
    copy->_normalizedOrigin = _normalizedOrigin;
    copy->_fontFamily = [_fontFamily copy] ?: @"";
    copy->_fontSize = _fontSize;
    copy->_rgb = _rgb;
    return copy;
}

@end

@interface SNPMarkupUndoSnapshot : NSObject
@property (nonatomic, copy) NSArray<SNPMarkupOutline *> *outlines;
@property (nonatomic, copy) NSArray<SNPCanvasRedactionItem *> *redactions;
@property (nonatomic, copy) NSArray<SNPCanvasTextItem *> *textItems;
@property (nonatomic, copy) NSArray<NSValue *> *suppressedZones;
@property (nonatomic, copy) NSArray<SNPCanvasRedactionItem *> *clearedAutoRedactions;
@property (nonatomic) uint64_t selectedRedactionID;
@property (nonatomic) uint64_t selectedTextID;
@property (nonatomic) BOOL isAutoBatch;
@property (nonatomic, copy) NSArray<NSValue *> *autoBatchRects;
@end

@implementation SNPMarkupUndoSnapshot
@end

@interface SNPMarkupCanvasView : NSView
@property (nonatomic) SNPMarkupShape lineType;
- (BOOL)deleteSelectedOutline;
@property (nonatomic) CGRect imageRect;
@property (nonatomic) SNPMarkupTool activeTool;
@property (nonatomic) CGFloat strokeWidth;
@property (nonatomic) uint32_t strokeColorRGB;
@property (nonatomic) SNPRedactionStyle redactionStyle;
@property (nonatomic, copy) NSString *textFontFamily;
@property (nonatomic) CGFloat textFontSize;
@property (nonatomic) uint32_t textColorRGB;
@property (nonatomic, readonly) BOOL hasCommittedMarkup;
@property (nonatomic, readonly) BOOL hasVisibleMarkup;
@property (nonatomic, readonly) BOOL hasSelectedRedaction;
@property (nonatomic, readonly) BOOL isEditingText;
@property (nonatomic, readonly) BOOL isInteractingWithMarkup;
@property (nonatomic, readonly) BOOL hasSelectedText;
@property (nonatomic, readonly) BOOL activeTextHasMarkedText;
@property (nonatomic, readonly) NSUInteger autoRedactionCount;
@property (nonatomic, readonly) NSUInteger manualRedactionCount;
@property (nonatomic, readonly) BOOL autoRedactionsCleared;
@property (nonatomic, readonly) BOOL hasDeferredAutoRedactions;
@property (nonatomic, weak) SNPMarkupController *controller;
- (void)setSourceImage:(CGImageRef)image;
- (void)undoLastMarkup;
- (void)applyRedactionStyleChoice:(SNPRedactionStyle)style;
- (void)toggleAutoRedactions;
- (void)deleteSelectedRedaction;
- (void)commitActiveTextEditing;
- (void)cancelActiveTextEditing;
- (void)clearTextSelection;
- (void)deleteSelectedText;
- (void)applyTextFontFamilyChoice:(NSString *)fontFamily;
- (void)applyTextFontSizeChoice:(CGFloat)fontSize;
- (void)applyTextColorChoice:(uint32_t)rgb;
- (NSString *)currentDisplayTextFontFamily;
- (CGFloat)currentDisplayTextFontSize;
- (uint32_t)currentDisplayTextColorRGB;
- (NSUInteger)applyAutoRedactions:(NSArray<NSValue *> *)normalizedRects fromSource:(SNPRedactionScanSource)source;
- (void)stopWipeAnimation;
- (SNPMarkupResizeEdges)refreshRegionHover;
- (void)clearRegionHover;
- (NSArray<SNPMarkupOutline *> *)outlinesForConfirmation;
- (NSArray<SNPRedactionMark *> *)redactionsForConfirmation;
- (NSArray<SNPMarkupTextAnnotation *> *)textAnnotationsForConfirmation;
@end

@interface SNPMarkupDimView : NSView
#ifdef SNP_ENABLE_TEST_SUPPORT
@property (nonatomic, strong) NSNumber *testPressedButtons;
#endif
@property (nonatomic, weak) SNPMarkupController *controller;
- (instancetype)initWithFrame:(NSRect)frame frozenImage:(id)image;
@end

@interface SNPMarkupSavedPanel : NSObject
@property (nonatomic, strong) NSPanel *panel;
@property (nonatomic, strong) NSView *previousContentView;
@property (nonatomic, weak) NSView *previousInitialFirstResponder;
@end

@implementation SNPMarkupSavedPanel
@end

@interface SNPMarkupController : NSObject
- (instancetype)initWithSelectionPanel:(NSPanel *)selectionPanel
                           otherPanels:(NSArray<NSPanel *> *)otherPanels
                        selectionFrame:(CGRect)selectionFrame
                     frozenPanelImages:(NSDictionary<NSNumber *, id> *)frozenPanelImages
                            completion:(SNPMarkupCompletion)completion;
- (void)show;
- (void)setImage:(CGImageRef)image;
- (BOOL)canAdjustRegion;
- (BOOL)dragRegionByOffset:(CGPoint)offset edges:(SNPMarkupResizeEdges)edges
               activeEdges:(SNPMarkupResizeEdges *)activeEdges;
- (void)endRegionDrag;
- (void)updateRegionHoverEdges:(SNPMarkupResizeEdges)edges;
- (void)syncRegionHandles;
- (void)syncSizeBadgeVisibility;
- (void)confirm;
- (void)cancel;
- (void)focusPrimaryPanel;
- (void)setActiveTool:(SNPMarkupTool)tool;
- (void)markupStateDidChange;
- (void)redactionSelectionDidChange;
- (void)textSelectionDidChange;
- (BOOL)dismissOpenTextPopups;
- (BOOL)handleKeyEvent:(NSEvent *)event;
- (void)receiveRedactionResultsForSession:(uint64_t)sessionID
                                   source:(SNPRedactionScanSource)source
                                    rects:(NSArray<NSValue *> *)rects
                                   failed:(BOOL)failed;
@end

@implementation SNPMarkupCanvasView {
    BOOL _regionDragArmed;
    CGPoint _regionDragAnchor;
    SNPMarkupResizeEdges _regionResizeEdges;
    SNPMarkupResizeEdges _regionHoverEdges;
    BOOL _hasPointerLocation;
    CGPoint _lastPointerLocation;
    NSTrackingArea *_regionHoverTrackingArea;
    BOOL _dragging;
    BOOL _hasDraft;
    BOOL _draftConstrained;
    SNPMarkupShape _draftShape;
    SNPMarkupOutline *_selectedOutline;
    SNPLineDrag _lineDrag;
    SNPMarkupResizeEdges _outlineEdges;
    NSMutableArray<NSValue *> *_penPoints;
    CGPoint _dragAnchor;
    CGPoint _dragCurrent;
    NSMutableArray<SNPMarkupOutline *> *_outlines;
    BOOL _stylesLastMarkup;

    CGImageRef _sourceImage;
    NSMutableArray<SNPCanvasRedactionItem *> *_redactions;
    NSMutableArray<NSValue *> *_suppressedZones;
    NSMutableArray<NSValue *> *_undoneAutoZones;
    NSMutableArray<dispatch_block_t> *_deferredAutoBatches;
    NSMutableArray<SNPMarkupUndoSnapshot *> *_undoStack;
    NSArray<SNPCanvasRedactionItem *> *_clearedAutoRedactions;
    NSArray<SNPCanvasRedactionItem *> *_clearingAutoRedactions; // Preview only, until the reverse wipe ends.
    uint64_t _nextRedactionID;
    uint64_t _selectedRedactionID;
    SNPRedactionDragMode _redactionDragMode;
    SNPMarkupResizeEdges _resizeEdges;
    CGRect _dragOriginalBounds;
    SNPRedactionOrigin _dragOriginalOrigin;
    CGPoint _dragStartPoint;
    BOOL _dragModified;
    NSTimer *_wipeTimer;

    NSMutableArray<SNPCanvasTextItem *> *_textItems;
    uint64_t _nextTextID;
    uint64_t _selectedTextID;
    uint64_t _editingTextID;
    BOOL _editingIsNewText;
    NSString *_editingOriginalText;
    CGPoint _editingOrigin;
    SNPMarkupTextEditorView *_textEditor;
    BOOL _textDragging;
    BOOL _textDragMoved;
    CGPoint _textDragStartPoint;
    CGPoint _textDragOriginalOrigin;
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    _strokeWidth = SNPMarkupDefaultStrokeWidth;
    _strokeColorRGB = SNPMarkupDefaultColorRGB;
    _redactionStyle = SNPMarkupSavedRedactionStyle();
    NSString *savedFamily = @"";
    CGFloat savedSize = SNPMarkupDefaultTextFontSize;
    uint32_t savedRGB = SNPMarkupDefaultTextColorRGB;
    SNPMarkupLoadSavedTextStyle(&savedFamily, &savedSize, &savedRGB);
    _textFontFamily = [savedFamily copy] ?: @"";
    _textFontSize = savedSize;
    _textColorRGB = savedRGB;
    _lineType = SNPSavedLineType();
    _outlines = [NSMutableArray array];
    _redactions = [NSMutableArray array];
    _textItems = [NSMutableArray array];
    _suppressedZones = [NSMutableArray array];
    _undoneAutoZones = [NSMutableArray array];
    _deferredAutoBatches = [NSMutableArray array];
    _undoStack = [NSMutableArray array];
    _draftShape = SNPMarkupShapeRectangle;
    [self setAccessibilityElement:YES];
    [self setAccessibilityRole:NSAccessibilityGroupRole];
    [self updateAccessibilityLabel];
    return self;
}

- (void)dealloc {
    [_wipeTimer invalidate];
    _wipeTimer = nil;
    if (_sourceImage) {
        CGImageRelease(_sourceImage);
        _sourceImage = NULL;
    }
}

- (void)setSourceImage:(CGImageRef)image {
    if (_sourceImage == image) return;
    CGImageRef retained = image ? CGImageRetain(image) : NULL;
    if (_sourceImage) CGImageRelease(_sourceImage);
    _sourceImage = retained;
    for (SNPCanvasRedactionItem *item in _redactions) {
        [item invalidateMosaicCache];
    }
    for (SNPCanvasRedactionItem *item in _clearingAutoRedactions) {
        [item invalidateMosaicCache];
    }
    self.needsDisplay = YES;
}

- (void)stopWipeAnimation {
    [_wipeTimer invalidate];
    _wipeTimer = nil;
    _clearingAutoRedactions = nil;
}

- (void)updateAccessibilityLabel {
    if (_activeTool == SNPMarkupToolLine || _activeTool == SNPMarkupToolPen) {
        [self setAccessibilityLabel:SNPMarkupLocalized(_activeTool == SNPMarkupToolLine ? @"Line or Arrow" : @"Freehand Pen")];
    } else if (_activeTool == SNPMarkupToolCircle) {
        [self setAccessibilityLabel:SNPMarkupLocalized(@"Draw Circle on Screenshot")];
    } else if (_activeTool == SNPMarkupToolRectangle) {
        [self setAccessibilityLabel:SNPMarkupLocalized(@"Draw Rectangle on Screenshot")];
    } else if (_activeTool == SNPMarkupToolRedact) {
        [self setAccessibilityLabel:SNPMarkupLocalized(@"Redact Screenshot")];
    } else if (_activeTool == SNPMarkupToolText) {
        [self setAccessibilityLabel:SNPMarkupLocalized(@"Add Text on Screenshot")];
    } else {
        [self setAccessibilityLabel:SNPMarkupLocalized(@"Screenshot Markup")];
    }
}

- (void)setStrokeWidth:(CGFloat)strokeWidth {
    if (!(strokeWidth > 0.0) || !isfinite(strokeWidth)) return;
    if (fabs(_strokeWidth - strokeWidth) < 0.001) return;
    _strokeWidth = strokeWidth;
    [self restyleSelectedMarkup];
    self.needsDisplay = YES;
}

- (void)setStrokeColorRGB:(uint32_t)strokeColorRGB {
    uint32_t masked = strokeColorRGB & 0xFFFFFFu;
    if (_strokeColorRGB == masked) return;
    _strokeColorRGB = masked;
    [self restyleSelectedMarkup];
    self.needsDisplay = YES;
}

- (BOOL)isFlipped { return YES; }
- (BOOL)isOpaque { return NO; }
- (BOOL)acceptsFirstResponder { return YES; }
- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }
- (BOOL)hasCommittedMarkup { return _undoStack.count > 0 || self.hasVisibleMarkup; }
- (BOOL)hasVisibleMarkup { return _outlines.count > 0 || _redactions.count > 0 || _textItems.count > 0; }

- (void)resetHistoryForChangedRegion {
    // Undo entries and rejected redaction regions all refer to the previous crop.
    [_undoStack removeAllObjects];
    [_suppressedZones removeAllObjects];
    [_undoneAutoZones removeAllObjects];
    [_deferredAutoBatches removeAllObjects];
    _clearedAutoRedactions = nil;
    [self stopWipeAnimation];
}

- (BOOL)hasSelectedRedaction { return [self selectedRedactionItem] != nil; }
- (BOOL)isEditingText { return _editingTextID != 0; }
- (BOOL)isInteractingWithMarkup {
    return _dragging || _redactionDragMode != SNPRedactionDragNone || _textDragging || _editingTextID != 0;
}
- (BOOL)hasSelectedText { return [self selectedTextItem] != nil; }
- (BOOL)activeTextHasMarkedText { return _editingTextID != 0 && _textEditor != nil && _textEditor.hasMarkedText; }
- (BOOL)autoRedactionsCleared { return _clearedAutoRedactions.count > 0; }
- (BOOL)hasDeferredAutoRedactions { return _deferredAutoBatches.count > 0; }

- (SNPCanvasTextItem *)selectedTextItem {
    if (_selectedTextID == 0) return nil;
    for (SNPCanvasTextItem *item in _textItems) {
        if (item.itemID == _selectedTextID) return item;
    }
    return nil;
}

- (SNPCanvasTextItem *)textItemWithID:(uint64_t)itemID {
    if (itemID == 0) return nil;
    for (SNPCanvasTextItem *item in _textItems) {
        if (item.itemID == itemID) return item;
    }
    return nil;
}

- (NSArray<SNPCanvasTextItem *> *)copyTextItemsArray {
    NSMutableArray<SNPCanvasTextItem *> *copies = [NSMutableArray arrayWithCapacity:_textItems.count];
    for (SNPCanvasTextItem *item in _textItems) {
        [copies addObject:[item copy]];
    }
    return copies;
}

- (NSUInteger)autoRedactionCount {
    NSUInteger count = 0;
    for (SNPCanvasRedactionItem *item in _redactions) {
        if (item.origin != SNPRedactionOriginManual) count++;
    }
    return count;
}

- (NSUInteger)manualRedactionCount {
    NSUInteger count = 0;
    for (SNPCanvasRedactionItem *item in _redactions) {
        if (item.origin == SNPRedactionOriginManual) count++;
    }
    return count;
}

- (SNPCanvasRedactionItem *)selectedRedactionItem {
    if (_selectedRedactionID == 0) return nil;
    for (SNPCanvasRedactionItem *item in _redactions) {
        if (item.itemID == _selectedRedactionID) return item;
    }
    return nil;
}

- (NSArray<SNPCanvasRedactionItem *> *)copyRedactionsArray {
    NSMutableArray<SNPCanvasRedactionItem *> *copies = [NSMutableArray arrayWithCapacity:_redactions.count];
    for (SNPCanvasRedactionItem *item in _redactions) {
        [copies addObject:[item copy]];
    }
    return copies;
}

- (void)pushUndoSnapshotWithIsAutoBatch:(BOOL)isAutoBatch autoBatchRects:(NSArray<NSValue *> *)batchRects {
    SNPMarkupUndoSnapshot *snap = [[SNPMarkupUndoSnapshot alloc] init];
    snap.outlines = [_outlines copy];
    snap.redactions = [self copyRedactionsArray];
    snap.textItems = [self copyTextItemsArray];
    snap.suppressedZones = [_suppressedZones copy];
    snap.clearedAutoRedactions = _clearedAutoRedactions;
    snap.selectedRedactionID = _selectedRedactionID;
    snap.selectedTextID = _selectedTextID;
    snap.isAutoBatch = isAutoBatch;
    snap.autoBatchRects = [batchRects copy];
    [_undoStack addObject:snap];
    if (_undoStack.count > SNPMarkupMaxUndoEntries) {
        [_undoStack removeObjectAtIndex:0];
    }
}

- (void)setLineType:(SNPMarkupShape)type {
    if (_lineType == type) return;
    _lineType = type;
    if (_activeTool == SNPMarkupToolLine) [self restyleSelectedMarkup];
    self.needsDisplay = YES;
}

- (SNPMarkupPath *)selectedLine {
    return [_selectedOutline isKindOfClass:SNPMarkupPath.class] && _selectedOutline.shape != SNPMarkupShapePen
        ? (SNPMarkupPath *)_selectedOutline : nil;
}

- (BOOL)deleteSelectedOutline {
    if (!_selectedOutline || _dragging) return NO;
    [self pushUndoSnapshotWithIsAutoBatch:NO autoBatchRects:nil];
    [_outlines removeObjectIdenticalTo:_selectedOutline];
    _selectedOutline = nil;
    self.needsDisplay = YES;
    [self.controller markupStateDidChange];
    return YES;
}

- (void)restyleSelectedMarkup {
    if (_dragging) return;
    SNPMarkupOutline *mark = _selectedOutline ?: (_stylesLastMarkup ? _outlines.lastObject : nil);
    if (!mark) return;
    NSUInteger index = [_outlines indexOfObjectIdenticalTo:mark];
    if (index == NSNotFound) return;
    [self pushUndoSnapshotWithIsAutoBatch:NO autoBatchRects:nil];
    if ([mark isKindOfClass:SNPMarkupPath.class]) {
        _outlines[index] = [[SNPMarkupPath alloc] initWithPoints:((SNPMarkupPath *)mark).points
                                                         width:_strokeWidth rgb:_strokeColorRGB
                                                         shape:mark.shape == SNPMarkupShapePen ? mark.shape : _lineType];
    } else {
        _outlines[index] = [[SNPMarkupOutline alloc] initWithBounds:mark.bounds strokeWidth:_strokeWidth
                                                               rgb:_strokeColorRGB shape:mark.shape];
    }
    if (_selectedOutline) _selectedOutline = _outlines[index];
}

- (void)setImageRect:(CGRect)imageRect {
    if (CGRectEqualToRect(_imageRect, imageRect)) return;
    CGRect oldRect = _imageRect;
    _imageRect = imageRect;
    if (_dragging && !CGRectIsEmpty(oldRect) && !CGRectIsEmpty(imageRect)) {
        CGFloat ow = CGRectGetWidth(oldRect), oh = CGRectGetHeight(oldRect);
        CGFloat nw = CGRectGetWidth(imageRect), nh = CGRectGetHeight(imageRect);
        if (ow > 0.0 && oh > 0.0 && nw > 0.0 && nh > 0.0) {
            _dragAnchor = CGPointMake(
                CGRectGetMinX(imageRect) + ((_dragAnchor.x - CGRectGetMinX(oldRect)) / ow) * nw,
                CGRectGetMinY(imageRect) + ((_dragAnchor.y - CGRectGetMinY(oldRect)) / oh) * nh
            );
            _dragCurrent = CGPointMake(
                CGRectGetMinX(imageRect) + ((_dragCurrent.x - CGRectGetMinX(oldRect)) / ow) * nw,
                CGRectGetMinY(imageRect) + ((_dragCurrent.y - CGRectGetMinY(oldRect)) / oh) * nh
            );
        }
    }
    if (_editingTextID != 0) {
        [self layoutActiveTextEditor];
    }
    self.needsDisplay = YES;
    [self.window invalidateCursorRectsForView:self];
}

- (void)setActiveTool:(SNPMarkupTool)activeTool {
    if (_activeTool == activeTool) return;
    if (_editingTextID != 0) {
        [self commitActiveTextEditing];
    }
    _activeTool = activeTool;
    if (_selectedOutline) self.needsDisplay = YES;
    _selectedOutline = nil;
    _stylesLastMarkup = NO;
    if (_dragging || _redactionDragMode != SNPRedactionDragNone || _textDragging) {
        [self cancelActiveDrag];
    }
    if (activeTool != SNPMarkupToolRedact && _selectedRedactionID != 0) {
        _selectedRedactionID = 0;
        self.needsDisplay = YES;
    }
    if (activeTool != SNPMarkupToolText && _selectedTextID != 0) {
        _selectedTextID = 0;
        self.needsDisplay = YES;
    }
    [self updateAccessibilityLabel];
    [self.window invalidateCursorRectsForView:self];
    [self.controller syncRegionHandles];
}

- (void)cancelActiveDrag {
    if (_redactionDragMode == SNPRedactionDragMove || _redactionDragMode == SNPRedactionDragResize) {
        SNPCanvasRedactionItem *item = [self selectedRedactionItem];
        if (item) {
            item.bounds = _dragOriginalBounds;
        }
    }
    if (_textDragging) {
        SNPCanvasTextItem *item = [self selectedTextItem];
        if (item) {
            item.normalizedOrigin = _textDragOriginalOrigin;
        }
    }
    _dragging = NO;
    _penPoints = nil;
    _outlineEdges = SNPMarkupResizeNone;
    _hasDraft = NO;
    _draftConstrained = NO;
    _redactionDragMode = SNPRedactionDragNone;
    _resizeEdges = SNPMarkupResizeNone;
    _dragModified = NO;
    _textDragging = NO;
    _textDragMoved = NO;
    self.needsDisplay = YES;
    [self applyDeferredAutoRedactions];
    [self.controller syncSizeBadgeVisibility];
}

- (void)undoLastMarkup {
    if (_editingTextID != 0) {
        [self commitActiveTextEditing];
    }
    if (_dragging || _redactionDragMode != SNPRedactionDragNone || _textDragging) {
        [self cancelActiveDrag];
        return;
    }
    if (_undoStack.count > 0) {
        SNPMarkupUndoSnapshot *snap = _undoStack.lastObject;
        [_undoStack removeLastObject];
        _selectedOutline = nil;
        [_outlines setArray:snap.outlines ?: @[]];
        [_redactions setArray:snap.redactions ?: @[]];
        [_textItems setArray:snap.textItems ?: @[]];
        [_suppressedZones setArray:snap.suppressedZones ?: @[]];
        // Keep rejected scan batches for the whole capture, even after older edits are undone.
        if (snap.isAutoBatch && snap.autoBatchRects.count > 0) {
            [_undoneAutoZones addObjectsFromArray:snap.autoBatchRects];
        }
        _clearedAutoRedactions = snap.clearedAutoRedactions;
        _selectedRedactionID = _activeTool == SNPMarkupToolRedact ? snap.selectedRedactionID : 0;
        if (![self selectedRedactionItem]) {
            _selectedRedactionID = 0;
        }
        _selectedTextID = (_activeTool == SNPMarkupToolText || _activeTool == SNPMarkupToolNone) ? snap.selectedTextID : 0;
        if (![self selectedTextItem]) {
            _selectedTextID = 0;
        }
        _stylesLastMarkup = NO;
        [self stopWipeAnimation];
        self.needsDisplay = YES;
        [self.window invalidateCursorRectsForView:self];
        [self.controller textSelectionDidChange];
        return;
    }
    if (_outlines.count > 0) {
        _selectedOutline = nil;
        [_outlines removeLastObject];
        _stylesLastMarkup = NO;
        self.needsDisplay = YES;
        [self.controller syncRegionHandles];
    }
}

- (NSString *)currentDisplayTextFontFamily {
    if (_editingTextID != 0) {
        if (!_editingIsNewText) {
            SNPCanvasTextItem *item = [self textItemWithID:_editingTextID];
            if (item) return item.fontFamily ?: @"";
        }
        return _textFontFamily ?: @"";
    }
    SNPCanvasTextItem *selected = [self selectedTextItem];
    return selected ? (selected.fontFamily ?: @"") : (_textFontFamily ?: @"");
}

- (CGFloat)currentDisplayTextFontSize {
    if (_editingTextID != 0) {
        if (!_editingIsNewText) {
            SNPCanvasTextItem *item = [self textItemWithID:_editingTextID];
            if (item) return item.fontSize;
        }
        return _textFontSize;
    }
    SNPCanvasTextItem *selected = [self selectedTextItem];
    return selected ? selected.fontSize : _textFontSize;
}

- (uint32_t)currentDisplayTextColorRGB {
    if (_editingTextID != 0) {
        if (!_editingIsNewText) {
            SNPCanvasTextItem *item = [self textItemWithID:_editingTextID];
            if (item) return item.rgb;
        }
        return _textColorRGB;
    }
    SNPCanvasTextItem *selected = [self selectedTextItem];
    return selected ? selected.rgb : _textColorRGB;
}

- (CGPoint)viewPointFromNormalizedPoint:(CGPoint)norm {
    return CGPointMake(
        CGRectGetMinX(_imageRect) + norm.x * CGRectGetWidth(_imageRect),
        CGRectGetMinY(_imageRect) + norm.y * CGRectGetHeight(_imageRect)
    );
}

- (CGRect)viewRectForTextItem:(SNPCanvasTextItem *)item {
    if (!item || CGRectIsEmpty(_imageRect)) return CGRectZero;
    CGPoint origin = [self viewPointFromNormalizedPoint:item.normalizedOrigin];
    CGFloat availW = MAX(1.0, CGRectGetMaxX(_imageRect) - origin.x);
    CGSize sz = SNPMarkupMeasureTextSize(item.text, item.fontFamily, item.fontSize, availW);
    return CGRectMake(origin.x, origin.y, sz.width, sz.height);
}

- (SNPCanvasTextItem *)hitTestTextItemAtPoint:(CGPoint)point {
    for (NSInteger i = (NSInteger)_textItems.count - 1; i >= 0; i--) {
        SNPCanvasTextItem *item = _textItems[(NSUInteger)i];
        if (item.itemID == _editingTextID) continue;
        CGRect vr = [self viewRectForTextItem:item];
        if (CGRectIsEmpty(vr)) continue;
        CGRect hitRect = CGRectInset(vr, -5.0, -3.0);
        if (CGRectContainsPoint(hitRect, point)) {
            return item;
        }
    }
    return nil;
}

- (void)ensureTextEditor {
    if (_textEditor) return;
    _textEditor = [[SNPMarkupTextEditorView alloc] initWithFrame:NSZeroRect];
    _textEditor.hidden = YES;
    __weak typeof(self) weakSelf = self;
    _textEditor.onTextDidChange = ^{
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || strongSelf->_editingTextID == 0) return;
        [strongSelf layoutActiveTextEditor];
        strongSelf.needsDisplay = YES;
    };
    _textEditor.onCommitRequest = ^{
        __strong typeof(weakSelf) strongSelf = weakSelf;
        [strongSelf commitActiveTextEditing];
    };
    _textEditor.onCancelRequest = ^{
        __strong typeof(weakSelf) strongSelf = weakSelf;
        [strongSelf cancelActiveTextEditing];
    };
    [self addSubview:_textEditor];
}

- (void)layoutActiveTextEditor {
    if (_editingTextID == 0 || !_textEditor || CGRectIsEmpty(_imageRect)) return;
    CGPoint origin = [self viewPointFromNormalizedPoint:_editingOrigin];
    CGFloat availW = MAX(1.0, CGRectGetMaxX(_imageRect) - origin.x);
    CGFloat availH = MAX(1.0, CGRectGetMaxY(_imageRect) - origin.y);
    NSTextContainer *container = _textEditor.textContainer;
    NSLayoutManager *layout = _textEditor.layoutManager;

    // Size the active editor from the shared TextKit layout used for glyphs, caret, selection,
    // committed canvas drawing, and flattened export.
    container.containerSize = NSMakeSize(availW, CGFLOAT_MAX);
    CGSize used = SNPMarkupLayoutUsedSize(layout, container, _textEditor.font, [self currentDisplayTextFontSize]);
    _textEditor.frame = NSMakeRect(origin.x, origin.y,
                                   MIN(availW, used.width), MIN(availH, MAX(1.0, used.height)));
}

- (void)beginNewTextEditingAtViewPoint:(CGPoint)point {
    if (CGRectIsEmpty(_imageRect)) return;
    [self ensureTextEditor];

    CGFloat iw = CGRectGetWidth(_imageRect);
    CGFloat ih = CGRectGetHeight(_imageRect);
    if (!(iw > 0.0) || !(ih > 0.0)) return;

    CGSize oneLine = SNPMarkupMeasureTextSize(@"", _textFontFamily, _textFontSize, iw);
    CGFloat minBoxW = MIN(iw, MAX(48.0, ceil(_textFontSize * 1.5)));
    CGFloat x = MAX(CGRectGetMinX(_imageRect), MIN(CGRectGetMaxX(_imageRect) - minBoxW, point.x));
    CGFloat y = MAX(CGRectGetMinY(_imageRect), MIN(CGRectGetMaxY(_imageRect) - oneLine.height, point.y - floor(oneLine.height * 0.45)));
    y = MAX(CGRectGetMinY(_imageRect), y);

    _editingTextID = ++_nextTextID;
    _editingIsNewText = YES;
    _editingOriginalText = @"";
    _editingOrigin = CGPointMake((x - CGRectGetMinX(_imageRect)) / iw,
                                 (y - CGRectGetMinY(_imageRect)) / ih);
    _selectedTextID = 0;

    _textEditor.string = @"";
    [_textEditor.undoManager removeAllActions];
    [_textEditor applyFontFamily:_textFontFamily fontSize:_textFontSize rgb:_textColorRGB];
    [self layoutActiveTextEditor];
    _textEditor.hidden = NO;
    [self.window makeKeyWindow];
    [self.window makeFirstResponder:_textEditor];
    self.needsDisplay = YES;
    [self.window invalidateCursorRectsForView:self];
    [self.controller textSelectionDidChange];
}

- (void)beginEditingExistingTextItem:(SNPCanvasTextItem *)item {
    if (!item || CGRectIsEmpty(_imageRect)) return;
    [self ensureTextEditor];

    _editingTextID = item.itemID;
    _editingIsNewText = NO;
    _editingOriginalText = [item.text copy] ?: @"";
    _editingOrigin = item.normalizedOrigin;
    _selectedTextID = item.itemID;
    _textFontFamily = item.fontFamily ?: @"";
    _textFontSize = item.fontSize;
    _textColorRGB = item.rgb;

    _textEditor.string = _editingOriginalText;
    [_textEditor.undoManager removeAllActions];
    [_textEditor applyFontFamily:item.fontFamily fontSize:item.fontSize rgb:item.rgb];
    [self layoutActiveTextEditor];
    _textEditor.hidden = NO;
    _textEditor.selectedRange = NSMakeRange(_textEditor.string.length, 0);
    [self.window makeKeyWindow];
    [self.window makeFirstResponder:_textEditor];
    self.needsDisplay = YES;
    [self.window invalidateCursorRectsForView:self];
    [self.controller textSelectionDidChange];
}

- (BOOL)activeEditorIsEmpty {
    if (_editingTextID == 0 || !_textEditor) return YES;
    NSString *trimmed = [_textEditor.string stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceAndNewlineCharacterSet];
    return trimmed.length == 0;
}

- (void)commitActiveTextEditing {
    if (_editingTextID == 0 || !_textEditor) return;
    if (_textEditor.hasMarkedText) {
        [_textEditor unmarkText];
    }

    NSString *raw = [_textEditor.string copy] ?: @"";
    NSString *trimmed = [raw stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceAndNewlineCharacterSet];
    BOOL hasContent = trimmed.length > 0;
    BOOL editorWasFocused = (self.window.firstResponder == _textEditor);
    BOOL didMutate = NO;

    uint64_t editID = _editingTextID;
    BOOL isNew = _editingIsNewText;
    NSString *origText = _editingOriginalText ?: @"";
    CGPoint origin = _editingOrigin;

    _editingTextID = 0;
    _editingIsNewText = NO;
    _editingOriginalText = nil;
    _textEditor.hidden = YES;

    if (isNew) {
        if (hasContent) {
            [self pushUndoSnapshotWithIsAutoBatch:NO autoBatchRects:nil];
            SNPCanvasTextItem *item = [[SNPCanvasTextItem alloc] init];
            item.itemID = editID;
            item.text = raw;
            item.normalizedOrigin = origin;
            item.fontFamily = _textFontFamily ?: @"";
            item.fontSize = _textFontSize;
            item.rgb = _textColorRGB;
            [_textItems addObject:item];
            _selectedTextID = item.itemID;
            _stylesLastMarkup = NO;
            didMutate = YES;
        }
    } else {
        SNPCanvasTextItem *existing = [self textItemWithID:editID];
        if (existing) {
            if (!hasContent) {
                [self pushUndoSnapshotWithIsAutoBatch:NO autoBatchRects:nil];
                [_textItems removeObjectIdenticalTo:existing];
                _selectedTextID = 0;
                _stylesLastMarkup = NO;
                didMutate = YES;
            } else if (![raw isEqualToString:origText]) {
                [self pushUndoSnapshotWithIsAutoBatch:NO autoBatchRects:nil];
                existing.text = raw;
                _selectedTextID = existing.itemID;
                _stylesLastMarkup = NO;
                didMutate = YES;
            } else {
                _selectedTextID = existing.itemID;
            }
        }
    }

    if (editorWasFocused) {
        [self.window makeFirstResponder:self];
    }
    self.needsDisplay = YES;
    [self.window invalidateCursorRectsForView:self];
    if (didMutate) {
        [self.controller markupStateDidChange];
    }
    [self.controller textSelectionDidChange];
}

- (void)cancelActiveTextEditing {
    if (_editingTextID == 0 || !_textEditor) return;
    BOOL editorWasFocused = (self.window.firstResponder == _textEditor);
    BOOL isNew = _editingIsNewText;
    uint64_t editID = _editingTextID;

    _editingTextID = 0;
    _editingIsNewText = NO;
    _editingOriginalText = nil;
    _textEditor.hidden = YES;

    if (isNew) {
        _selectedTextID = 0;
    } else {
        _selectedTextID = [self textItemWithID:editID] ? editID : 0;
    }

    if (editorWasFocused) {
        [self.window makeFirstResponder:self];
    }
    self.needsDisplay = YES;
    [self.window invalidateCursorRectsForView:self];
    [self.controller textSelectionDidChange];
}

- (void)clearTextSelection {
    if (_editingTextID != 0) {
        [self commitActiveTextEditing];
    }
    if (_selectedTextID != 0) {
        _selectedTextID = 0;
        self.needsDisplay = YES;
        [self.window invalidateCursorRectsForView:self];
        [self.controller textSelectionDidChange];
    }
}

- (void)deleteSelectedText {
    if (_editingTextID != 0) return;
    SNPCanvasTextItem *selected = [self selectedTextItem];
    if (!selected) return;

    [self pushUndoSnapshotWithIsAutoBatch:NO autoBatchRects:nil];
    [_textItems removeObjectIdenticalTo:selected];
    _selectedTextID = 0;
    _stylesLastMarkup = NO;
    self.needsDisplay = YES;
    [self.window invalidateCursorRectsForView:self];
    [self.controller markupStateDidChange];
    [self.controller textSelectionDidChange];
}

- (void)applyTextFontFamilyChoice:(NSString *)fontFamily {
    NSString *normalized = fontFamily ?: @"";
    _textFontFamily = [normalized copy];
    SNPMarkupSaveTextStyle(_textFontFamily, _textFontSize, _textColorRGB);
    if (normalized.length > 0) {
        SNPMarkupRecordRecentTextFontFamily(normalized);
    }

    if (_editingTextID != 0) {
        if (!_editingIsNewText) {
            SNPCanvasTextItem *item = [self textItemWithID:_editingTextID];
            if (item && ![item.fontFamily isEqualToString:normalized]) {
                [self pushUndoSnapshotWithIsAutoBatch:NO autoBatchRects:nil];
                item.fontFamily = normalized;
                [self.controller markupStateDidChange];
            }
        }
        [_textEditor applyFontFamily:_textFontFamily
                            fontSize:[self currentDisplayTextFontSize]
                                 rgb:[self currentDisplayTextColorRGB]];
        [self layoutActiveTextEditor];
        self.needsDisplay = YES;
        return;
    }

    SNPCanvasTextItem *selected = [self selectedTextItem];
    if (selected && ![selected.fontFamily isEqualToString:normalized]) {
        [self pushUndoSnapshotWithIsAutoBatch:NO autoBatchRects:nil];
        selected.fontFamily = normalized;
        _stylesLastMarkup = NO;
        self.needsDisplay = YES;
        [self.controller markupStateDidChange];
    }
}

- (void)applyTextFontSizeChoice:(CGFloat)fontSize {
    if (!isfinite(fontSize) || fontSize <= 0.0) return;
    _textFontSize = fontSize;
    SNPMarkupSaveTextStyle(_textFontFamily, _textFontSize, _textColorRGB);

    if (_editingTextID != 0) {
        if (!_editingIsNewText) {
            SNPCanvasTextItem *item = [self textItemWithID:_editingTextID];
            if (item && fabs(item.fontSize - fontSize) >= 0.01) {
                [self pushUndoSnapshotWithIsAutoBatch:NO autoBatchRects:nil];
                item.fontSize = fontSize;
                [self.controller markupStateDidChange];
            }
        }
        [_textEditor applyFontFamily:[self currentDisplayTextFontFamily]
                            fontSize:fontSize
                                 rgb:[self currentDisplayTextColorRGB]];
        [self layoutActiveTextEditor];
        self.needsDisplay = YES;
        return;
    }

    SNPCanvasTextItem *selected = [self selectedTextItem];
    if (selected && fabs(selected.fontSize - fontSize) >= 0.01) {
        [self pushUndoSnapshotWithIsAutoBatch:NO autoBatchRects:nil];
        selected.fontSize = fontSize;
        _stylesLastMarkup = NO;
        self.needsDisplay = YES;
        [self.controller markupStateDidChange];
    }
}

- (void)applyTextColorChoice:(uint32_t)rgb {
    uint32_t masked = rgb & 0xFFFFFFu;
    _textColorRGB = masked;
    SNPMarkupSaveTextStyle(_textFontFamily, _textFontSize, _textColorRGB);

    if (_editingTextID != 0) {
        if (!_editingIsNewText) {
            SNPCanvasTextItem *item = [self textItemWithID:_editingTextID];
            if (item && item.rgb != masked) {
                [self pushUndoSnapshotWithIsAutoBatch:NO autoBatchRects:nil];
                item.rgb = masked;
                [self.controller markupStateDidChange];
            }
        }
        [_textEditor applyFontFamily:[self currentDisplayTextFontFamily]
                            fontSize:[self currentDisplayTextFontSize]
                                 rgb:masked];
        self.needsDisplay = YES;
        return;
    }

    SNPCanvasTextItem *selected = [self selectedTextItem];
    if (selected && selected.rgb != masked) {
        [self pushUndoSnapshotWithIsAutoBatch:NO autoBatchRects:nil];
        selected.rgb = masked;
        _stylesLastMarkup = NO;
        self.needsDisplay = YES;
        [self.controller markupStateDidChange];
    }
}

- (NSArray<SNPMarkupTextAnnotation *> *)textAnnotationsForConfirmation {
    NSMutableArray<SNPMarkupTextAnnotation *> *result = [NSMutableArray arrayWithCapacity:_textItems.count + 1];
    for (SNPCanvasTextItem *item in _textItems) {
        NSString *text = item.text;
        if (item.itemID == _editingTextID && _textEditor) {
            text = _textEditor.string ?: @"";
        }
        if ([text stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceAndNewlineCharacterSet].length == 0) {
            continue;
        }
        [result addObject:[[SNPMarkupTextAnnotation alloc] initWithText:text
                                                                 origin:item.normalizedOrigin
                                                             fontFamily:item.fontFamily
                                                               fontSize:item.fontSize
                                                                    rgb:item.rgb]];
    }
    if (_editingTextID != 0 && _editingIsNewText && _textEditor) {
        NSString *live = _textEditor.string ?: @"";
        if ([live stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceAndNewlineCharacterSet].length > 0) {
            [result addObject:[[SNPMarkupTextAnnotation alloc] initWithText:live
                                                                     origin:_editingOrigin
                                                                 fontFamily:_textFontFamily
                                                                   fontSize:_textFontSize
                                                                        rgb:_textColorRGB]];
        }
    }
    return result;
}

- (void)applyRedactionStyleChoice:(SNPRedactionStyle)style {
    _redactionStyle = style;
    [NSUserDefaults.standardUserDefaults setObject:@(style) forKey:SNPMarkupRedactionStyleKey];
    SNPCanvasRedactionItem *selected = [self selectedRedactionItem];
    if (selected) {
        if (selected.style != style) {
            [self pushUndoSnapshotWithIsAutoBatch:NO autoBatchRects:nil];
            selected.style = style;
            [selected invalidateMosaicCache];
            _stylesLastMarkup = NO;
            self.needsDisplay = YES;
            [self.controller markupStateDidChange];
        }
        return;
    }
    BOOL anyChanged = NO;
    for (SNPCanvasRedactionItem *item in _redactions) {
        if (item.style != style) {
            anyChanged = YES;
            break;
        }
    }
    if (anyChanged) {
        [self pushUndoSnapshotWithIsAutoBatch:NO autoBatchRects:nil];
        for (SNPCanvasRedactionItem *item in _redactions) {
            item.style = style;
            [item invalidateMosaicCache];
        }
        _stylesLastMarkup = NO;
        self.needsDisplay = YES;
        [self.controller markupStateDidChange];
    }
}

- (void)toggleAutoRedactions {
    BOOL restoring = self.autoRedactionsCleared;
    if (!restoring && self.autoRedactionCount == 0) return;

    BOOL animate = !NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion;
    CFTimeInterval now = CACurrentMediaTime();
    [self pushUndoSnapshotWithIsAutoBatch:NO autoBatchRects:nil];
    if (restoring) {
        // Undo snapshots share the cleared items. Restore editable copies beneath manual marks.
        NSArray<SNPCanvasRedactionItem *> *restored =
            [[NSArray alloc] initWithArray:_clearedAutoRedactions copyItems:YES];
        if (animate) {
            for (NSUInteger i = 0; i < restored.count; i++) {
                SNPCanvasRedactionItem *item = restored[i];
                SNPCanvasRedactionItem *clearing = _clearingAutoRedactions[i];
                item.wipeStartProgress = [clearing wipeProgressAtTime:now clearing:YES];
                item.wipeStartTime = now;
            }
        }
        NSIndexSet *indexes = [NSIndexSet indexSetWithIndexesInRange:NSMakeRange(0, restored.count)];
        [_redactions insertObjects:restored atIndexes:indexes];
        _clearedAutoRedactions = nil;
        _clearingAutoRedactions = nil;
    } else {
        NSMutableArray<SNPCanvasRedactionItem *> *cleared = [NSMutableArray array];
        NSMutableArray<SNPCanvasRedactionItem *> *preview = animate ? [NSMutableArray array] : nil;
        NSMutableArray<SNPCanvasRedactionItem *> *kept = [NSMutableArray array];
        for (SNPCanvasRedactionItem *item in _redactions) {
            if (item.origin == SNPRedactionOriginManual) {
                [kept addObject:item];
            } else {
                [cleared addObject:[item copy]];
                if (animate) {
                    item.wipeStartProgress = [item wipeProgressAtTime:now clearing:NO];
                    item.wipeStartTime = now;
                    item.wipeFadeOnly = NO;
                    [preview addObject:item];
                }
                if (item.itemID == _selectedRedactionID) _selectedRedactionID = 0;
            }
        }
        [_redactions setArray:kept];
        _clearedAutoRedactions = [cleared copy];
        _clearingAutoRedactions = [preview copy];
    }
    if (animate) [self ensureWipeTimer];
    else [self stopWipeAnimation];
    _stylesLastMarkup = NO;
    self.needsDisplay = YES;
    [self.window invalidateCursorRectsForView:self];
    [self.controller markupStateDidChange];
}

- (void)deleteSelectedRedaction {
    SNPCanvasRedactionItem *selected = [self selectedRedactionItem];
    if (!selected) return;

    [self pushUndoSnapshotWithIsAutoBatch:NO autoBatchRects:nil];
    [_suppressedZones addObject:[NSValue valueWithRect:selected.bounds]];
    [_redactions removeObject:selected];
    _selectedRedactionID = 0;
    _stylesLastMarkup = NO;
    self.needsDisplay = YES;
    [self.window invalidateCursorRectsForView:self];
    [self.controller markupStateDidChange];
}

- (NSUInteger)applyAutoRedactions:(NSArray<NSValue *> *)normalizedRects fromSource:(SNPRedactionScanSource)source {
    if (normalizedRects.count == 0 || self.autoRedactionsCleared) return 0;

    if (_redactionDragMode == SNPRedactionDragMove || _redactionDragMode == SNPRedactionDragResize) {
        // Filter and snapshot against committed geometry after the pointer is released.
        __weak typeof(self) weakSelf = self;
        [_deferredAutoBatches addObject:^{
            [weakSelf applyAutoRedactions:normalizedRects fromSource:source];
        }];
        return 0;
    }

    SNPRedactionOrigin origin = (source == SNPRedactionScanSourceCloud)
        ? SNPRedactionOriginCloud
        : SNPRedactionOriginLocal;

    SNPRedactionRect *incoming = malloc(sizeof(SNPRedactionRect) * normalizedRects.count);
    if (!incoming) return 0;
    size_t inCount = 0;
    for (NSValue *val in normalizedRects) {
        CGRect r = val.rectValue;
        if (r.size.width <= 0.0 || r.size.height <= 0.0) continue;
        incoming[inCount++] = (SNPRedactionRect){
            .left = CGRectGetMinX(r),
            .top = CGRectGetMinY(r),
            .right = CGRectGetMaxX(r),
            .bottom = CGRectGetMaxY(r),
            .origin = (int)origin,
        };
    }
    if (inCount == 0) {
        free(incoming);
        return 0;
    }

    size_t existCount = _redactions.count;
    SNPRedactionRect *existing = existCount ? malloc(sizeof(SNPRedactionRect) * existCount) : NULL;
    for (size_t i = 0; i < existCount && existing; i++) {
        SNPCanvasRedactionItem *item = _redactions[i];
        existing[i] = (SNPRedactionRect){
            .left = CGRectGetMinX(item.bounds),
            .top = CGRectGetMinY(item.bounds),
            .right = CGRectGetMaxX(item.bounds),
            .bottom = CGRectGetMaxY(item.bounds),
            .origin = (int)item.origin,
        };
    }

    NSArray<NSValue *> *suppressedZones = [_suppressedZones arrayByAddingObjectsFromArray:_undoneAutoZones];
    size_t supCount = suppressedZones.count;
    SNPRedactionRect *suppressed = supCount ? malloc(sizeof(SNPRedactionRect) * supCount) : NULL;
    for (size_t i = 0; i < supCount && suppressed; i++) {
        CGRect r = suppressedZones[i].rectValue;
        suppressed[i] = (SNPRedactionRect){
            .left = CGRectGetMinX(r),
            .top = CGRectGetMinY(r),
            .right = CGRectGetMaxX(r),
            .bottom = CGRectGetMaxY(r),
            .origin = (int)SNPRedactionOriginManual,
        };
    }

    size_t outCount = 0;
    SNPRedactionRect *filtered = SNPFilterRedactionRects(
        incoming, inCount,
        existing, existCount,
        suppressed, supCount,
        false,
        &outCount
    );
    free(incoming);
    free(existing);
    free(suppressed);

    if (!filtered || outCount == 0) {
        free(filtered);
        return 0;
    }

    NSMutableArray<NSValue *> *batchRects = [NSMutableArray arrayWithCapacity:outCount];
    for (size_t i = 0; i < outCount; i++) {
        CGRect bounds = CGRectMake(filtered[i].left,
                                   filtered[i].top,
                                   filtered[i].right - filtered[i].left,
                                   filtered[i].bottom - filtered[i].top);
        [batchRects addObject:[NSValue valueWithRect:bounds]];
    }
    free(filtered);

    [self pushUndoSnapshotWithIsAutoBatch:YES autoBatchRects:batchRects];
    BOOL reduceMotion = NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion;
    CFTimeInterval now = CACurrentMediaTime();
    NSUInteger insertionIndex = 0;
    for (SNPCanvasRedactionItem *item in _redactions) {
        if (item.origin == SNPRedactionOriginManual) break;
        insertionIndex++;
    }
    for (NSValue *val in batchRects) {
        SNPCanvasRedactionItem *item = [[SNPCanvasRedactionItem alloc] init];
        item.itemID = ++_nextRedactionID;
        item.bounds = val.rectValue;
        item.style = _redactionStyle;
        item.origin = origin;
        item.wipeStartTime = now;
        item.wipeFadeOnly = reduceMotion;
        [_redactions insertObject:item atIndex:insertionIndex++];
    }

    _stylesLastMarkup = NO;
    [self ensureWipeTimer];
    self.needsDisplay = YES;
    [self.window invalidateCursorRectsForView:self];
    [self.controller markupStateDidChange];
    return batchRects.count;
}

- (void)applyDeferredAutoRedactions {
    NSArray<dispatch_block_t> *batches = [_deferredAutoBatches copy];
    [_deferredAutoBatches removeAllObjects];
    for (dispatch_block_t batch in batches) batch();
    if (batches.count) [self.controller redactionSelectionDidChange];
}

- (void)ensureWipeTimer {
    if (_wipeTimer) return;
    __weak typeof(self) weakSelf = self;
    _wipeTimer = [NSTimer scheduledTimerWithTimeInterval:(1.0 / 60.0) repeats:YES block:^(NSTimer *timer) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf) {
            [timer invalidate];
            return;
        }
        CFTimeInterval now = CACurrentMediaTime();
        if (strongSelf->_clearingAutoRedactions.count &&
            now - strongSelf->_clearingAutoRedactions.firstObject.wipeStartTime >= SNPRedactionWipeDuration) {
            strongSelf->_clearingAutoRedactions = nil;
        }
        BOOL anyActive = strongSelf->_clearingAutoRedactions.count > 0;
        for (SNPCanvasRedactionItem *item in strongSelf->_redactions) {
            if (item.wipeStartTime > 0.0) {
                CFTimeInterval dur = item.wipeFadeOnly ? SNPRedactionFadeDuration : SNPRedactionWipeDuration;
                if (now - item.wipeStartTime >= dur) {
                    item.wipeStartTime = 0.0;
                } else {
                    anyActive = YES;
                }
            }
        }
        strongSelf.needsDisplay = YES;
        if (!anyActive) {
            [strongSelf stopWipeAnimation];
        }
    }];
}

- (void)updateTrackingAreas {
    [super updateTrackingAreas];
    if (_regionHoverTrackingArea) {
        [self removeTrackingArea:_regionHoverTrackingArea];
        _regionHoverTrackingArea = nil;
    }
    NSTrackingAreaOptions options = NSTrackingMouseEnteredAndExited |
                                    NSTrackingMouseMoved | NSTrackingCursorUpdate |
                                    NSTrackingActiveAlways |
                                    NSTrackingInVisibleRect;
    _regionHoverTrackingArea = [[NSTrackingArea alloc] initWithRect:NSZeroRect
                                                            options:options
                                                              owner:self
                                                           userInfo:nil];
    [self addTrackingArea:_regionHoverTrackingArea];
}

- (SNPMarkupResizeEdges)regionHoverEdgesAtPoint:(CGPoint)point {
    if (![self.controller canAdjustRegion] || CGRectIsEmpty(_imageRect)) return SNPMarkupResizeNone;
    if (!CGRectContainsPoint(self.bounds, point)) return SNPMarkupResizeNone;
    NSArray<NSView *> *siblings = self.superview.subviews;
    NSUInteger selfIdx = [siblings indexOfObjectIdenticalTo:self];
    if (selfIdx != NSNotFound) {
        NSPoint superPoint = [self.superview convertPoint:point fromView:self];
        for (NSUInteger i = selfIdx + 1; i < siblings.count; i++) {
            NSView *sibling = siblings[i];
            if (!sibling.hidden && CGRectContainsPoint(sibling.frame, superPoint)) {
                return SNPMarkupResizeNone;
            }
        }
    }
    SNPMarkupResizeEdges edges = SNPMarkupResizeNone;
    if (!SNPRegionDragAtPoint(_imageRect, point, &edges)) {
        return SNPMarkupResizeNone;
    }
    return edges;
}

- (void)updateRegionHoverAtPoint:(CGPoint)point force:(BOOL)force {
    _hasPointerLocation = YES;
    _lastPointerLocation = point;
    if (_regionDragArmed) return;
    SNPMarkupResizeEdges next = [self regionHoverEdgesAtPoint:point];
    if (!force && next == _regionHoverEdges) return;
    _regionHoverEdges = next;
    [self.controller updateRegionHoverEdges:next];
}

- (SNPMarkupResizeEdges)refreshRegionHover {
    if (![self.controller canAdjustRegion]) {
        _regionHoverEdges = SNPMarkupResizeNone;
        return SNPMarkupResizeNone;
    }
    CGPoint point;
    if (self.window.isKeyWindow) {
        NSPoint windowPoint = [self.window convertPointFromScreen:NSEvent.mouseLocation];
        point = [self convertPoint:windowPoint fromView:nil];
    } else if (_hasPointerLocation) {
        point = _lastPointerLocation;
    } else {
        _regionHoverEdges = SNPMarkupResizeNone;
        return SNPMarkupResizeNone;
    }
    _regionHoverEdges = [self regionHoverEdgesAtPoint:point];
    return _regionHoverEdges;
}

- (void)clearRegionHover {
    _regionHoverEdges = SNPMarkupResizeNone;
}

- (NSCursor *)canvasCursorAtPoint:(CGPoint)point {
    if (_outlineEdges) return SNPRegionDragCursor([self activeOutlineEdges], YES);
    if (_redactionDragMode == SNPRedactionDragResize) return SNPRegionDragCursor(_resizeEdges, YES);
    if (_textDragging || _redactionDragMode == SNPRedactionDragMove || (_dragging && _selectedOutline))
        return NSCursor.closedHandCursor;

    BOOL inside = CGRectContainsPoint(_imageRect, point);
    if (!_dragging && _redactionDragMode == SNPRedactionDragNone) {
        SNPMarkupResizeEdges grip = [self outlineHandleAtPoint:point];
        if (grip) return SNPRegionDragCursor(grip, NO);
        if ([self selectedEndpointAtPoint:point] != SNPLineDragNew) return NSCursor.openHandCursor;
        SNPCanvasRedactionItem *selected = [self selectedRedactionItem];
        if (selected) {
            SNPMarkupResizeEdges edges = [self hitTestResizeHandleForRect:[self viewRectFromNormalized:selected.bounds]
                                                                  atPoint:point];
            if (edges != SNPMarkupResizeNone) return SNPRegionDragCursor(edges, NO);
        }
        if ((inside && [self hitTestRedactionAtPoint:point]) || [self hitTestTextItemAtPoint:point] ||
            (inside && [self outlineAtPoint:point dragMode:NULL])) return NSCursor.openHandCursor;
    }
    SNPMarkupResizeEdges edges;
    if ([self.controller canAdjustRegion] && SNPRegionDragAtPoint(_imageRect, point, &edges))
        return SNPRegionDragCursor(edges, NO);
    if (!inside || _activeTool == SNPMarkupToolNone) return NSCursor.arrowCursor;
    return _activeTool == SNPMarkupToolText ? NSCursor.IBeamCursor : NSCursor.crosshairCursor;
}

- (NSView *)hitTestViewAtWindowPoint:(NSPoint)windowPoint {
    NSView *content = self.window.contentView;
    if (!content) return nil;
    NSPoint contentPoint = content.superview
        ? [content.superview convertPoint:windowPoint fromView:nil]
        : windowPoint;
    return [content hitTest:contentPoint];
}

- (void)updateCanvasCursorAtPoint:(CGPoint)point {
    if (!self.window || _regionDragArmed) return;
    // The tracking area also covers the floating toolbar and the inline text editor.
    NSPoint windowPoint = [self convertPoint:point toView:nil];
    if ([self hitTestViewAtWindowPoint:windowPoint] != self) return;
    [[self canvasCursorAtPoint:point] set];
}

- (void)cursorUpdate:(NSEvent *)event {
    [self updateCanvasCursorAtPoint:[self convertPoint:event.locationInWindow fromView:nil]];
}

- (void)mouseEntered:(NSEvent *)event {
    [self mouseMoved:event];
}

- (void)mouseMoved:(NSEvent *)event {
    CGPoint point = [self convertPoint:event.locationInWindow fromView:nil];
    [self updateRegionHoverAtPoint:point force:NO];
    [self updateCanvasCursorAtPoint:point];
}

- (void)mouseExited:(NSEvent *)event {
    _hasPointerLocation = NO;
    if (_regionHoverEdges != SNPMarkupResizeNone) {
        _regionHoverEdges = SNPMarkupResizeNone;
        [self.controller updateRegionHoverEdges:SNPMarkupResizeNone];
    }
    if (_regionDragArmed || _dragging || _textDragging || _redactionDragMode != SNPRedactionDragNone) return;
    NSView *hit = (self.window && event) ? [self hitTestViewAtWindowPoint:event.locationInWindow] : nil;
    if (!hit || hit == self) {
        [NSCursor.arrowCursor set];
    }
}

- (void)resetCursorRects {
    [super resetCursorRects];
    if (self.window.isKeyWindow)
        [self updateCanvasCursorAtPoint:[self convertPoint:self.window.mouseLocationOutsideOfEventStream fromView:nil]];
}

- (CGPoint)clampPointToImage:(CGPoint)point {
    return CGPointMake(
        MAX(CGRectGetMinX(_imageRect), MIN(CGRectGetMaxX(_imageRect), point.x)),
        MAX(CGRectGetMinY(_imageRect), MIN(CGRectGetMaxY(_imageRect), point.y))
    );
}

- (NSValue *)unitPoint:(CGPoint)p {
    return [NSValue valueWithPoint:CGPointMake((p.x-_imageRect.origin.x)/_imageRect.size.width,
                                              (p.y-_imageRect.origin.y)/_imageRect.size.height)];
}

- (CGRect)extentOfOutline:(SNPMarkupOutline *)mark {
    return mark ? mark.bounds : CGRectZero;
}

- (SNPLineDrag)selectedEndpointAtPoint:(CGPoint)p {
    SNPMarkupPath *line = self.selectedLine;
    if (!line) return SNPLineDragNew;
    CGFloat a = SNPPointDistance(p, SNPPathPoint(line.points.firstObject, _imageRect));
    CGFloat b = SNPPointDistance(p, SNPPathPoint(line.points.lastObject, _imageRect));
    if (MIN(a,b) > 9) return SNPLineDragNew;
    return a < b ? SNPLineDragStart : SNPLineDragEnd;
}

- (SNPMarkupOutline *)outlineAtPoint:(CGPoint)p dragMode:(SNPLineDrag *)mode {
    for (SNPMarkupOutline *mark in _outlines.reverseObjectEnumerator) {
        SNPLineDrag drag = SNPLineDragBody;
        if ([mark isKindOfClass:SNPMarkupPath.class]) {
            if (![(SNPMarkupPath *)mark hitTestPoint:p inRect:_imageRect dragMode:&drag]) continue;
        } else {
            CGRect rect = [self viewRectFromNormalized:mark.bounds];
            CGFloat inset = SNPMarkupStrokeWidthForRect(mark.strokeWidth, rect) + 4;
            CGRect outer = CGRectInset(rect, -4, -4), inner = CGRectInset(rect, inset, inset);
            BOOL oval = mark.shape == SNPMarkupShapeEllipse;
            if (!(oval ? [[NSBezierPath bezierPathWithOvalInRect:outer] containsPoint:p] : CGRectContainsPoint(outer, p))) continue;
            if (!CGRectIsEmpty(inner) && (oval ? [[NSBezierPath bezierPathWithOvalInRect:inner] containsPoint:p] : CGRectContainsPoint(inner, p))) continue;
        }
        if (mode) *mode = drag;
        return mark;
    }
    return nil;
}

- (BOOL)beginOutlineEditAt:(CGPoint)p {
    SNPMarkupOutline *mark = [self outlineAtPoint:p dragMode:&_lineDrag];
    if (!mark) return NO;
    SNPMarkupTool tool = SNPMarkupToolLine;
    if (mark.shape == SNPMarkupShapeRectangle) tool = SNPMarkupToolRectangle;
    else if (mark.shape == SNPMarkupShapeEllipse) tool = SNPMarkupToolCircle;
    else if (mark.shape == SNPMarkupShapePen) tool = SNPMarkupToolPen;
    // Activate the strip first: changing tools loads defaults and clears the previous selection.
    if (self.controller) [self.controller setActiveTool:tool];
    else self.activeTool = tool;
    _selectedOutline = mark;
    if (tool == SNPMarkupToolLine) _lineType = mark.shape;
    _strokeWidth = mark.strokeWidth;
    _strokeColorRGB = mark.rgb;
    _dragging = YES;
    _dragAnchor = _dragCurrent = p;
    self.needsDisplay = YES;
    [self.controller markupStateDidChange];
    return YES;
}

// The handle sits outside the ink. On crossing, place that padding on the new side.
static BOOL SNPResizeShapeAxis(CGFloat *origin, CGFloat *size, BOOL fromMin, CGFloat delta, CGFloat length) {
    // A perfectly horizontal or vertical stroke has no samples to scale on its flat axis.
    if (*size == 0 || delta == 0 || length <= 0) return fromMin;
    CGFloat anchor = fromMin ? *origin + *size : *origin;
    CGFloat padding = SNPOutlineGripOffset / length;
    CGFloat grip = (fromMin ? *origin - padding : *origin + *size + padding) + delta;
    CGFloat minimum = MIN(*size, SNPMarkupMinDragPoints / length);
    BOOL negative = grip < anchor || (grip == anchor && fromMin);
    if (anchor < minimum) negative = NO;
    else if (1 - anchor < minimum) negative = YES;
    CGFloat distance = negative ? anchor - grip : grip - anchor;
    CGFloat span = MAX(minimum, distance - padding);
    *size = MIN(span, negative ? anchor : 1 - anchor);
    *origin = negative ? anchor - *size : anchor;
    return negative;
}

- (CGRect)resizeOutlineBounds:(CGRect)bounds resolvedEdges:(SNPMarkupResizeEdges *)resolved {
    SNPMarkupResizeEdges edges = SNPMarkupResizeNone;
    if (_outlineEdges & (SNPMarkupResizeLeft | SNPMarkupResizeRight)) {
        CGFloat width = _imageRect.size.width;
        BOOL left = SNPResizeShapeAxis(&bounds.origin.x, &bounds.size.width, _outlineEdges & SNPMarkupResizeLeft,
                                       (_dragCurrent.x - _dragAnchor.x) / width, width);
        edges |= left ? SNPMarkupResizeLeft : SNPMarkupResizeRight;
    }
    if (_outlineEdges & (SNPMarkupResizeTop | SNPMarkupResizeBottom)) {
        CGFloat height = _imageRect.size.height;
        BOOL top = SNPResizeShapeAxis(&bounds.origin.y, &bounds.size.height, _outlineEdges & SNPMarkupResizeTop,
                                      (_dragCurrent.y - _dragAnchor.y) / height, height);
        edges |= top ? SNPMarkupResizeTop : SNPMarkupResizeBottom;
    }
    if (resolved) *resolved = edges;
    return bounds;
}

- (SNPMarkupResizeEdges)activeOutlineEdges {
    SNPMarkupResizeEdges edges = _outlineEdges;
    if (edges && !CGRectIsEmpty(_imageRect))
        [self resizeOutlineBounds:[self extentOfOutline:_selectedOutline] resolvedEdges:&edges];
    return edges;
}

// Every frame starts from the original geometry, including the pointer offset from the grip.
- (SNPMarkupOutline *)transformedOutline {
    SNPMarkupOutline *mark = _selectedOutline;
    CGRect src = [self extentOfOutline:mark];
    CGFloat dx = (_dragCurrent.x - _dragAnchor.x) / _imageRect.size.width;
    CGFloat dy = (_dragCurrent.y - _dragAnchor.y) / _imageRect.size.height;
    CGRect dst;
    SNPMarkupResizeEdges resolved = _outlineEdges;
    if (_outlineEdges) {
        dst = [self resizeOutlineBounds:src resolvedEdges:&resolved];
    } else {
        dx = MAX(-CGRectGetMinX(src), MIN(dx, 1 - CGRectGetMaxX(src)));
        dy = MAX(-CGRectGetMinY(src), MIN(dy, 1 - CGRectGetMaxY(src)));
        dst = CGRectOffset(src, dx, dy);
    }
    if (CGRectEqualToRect(src, dst)) return nil;
    if (![mark isKindOfClass:SNPMarkupPath.class])
        return [[SNPMarkupOutline alloc] initWithBounds:dst strokeWidth:mark.strokeWidth rgb:mark.rgb shape:mark.shape];
    CGFloat sx = src.size.width > 0 ? dst.size.width / src.size.width : 1;
    CGFloat sy = src.size.height > 0 ? dst.size.height / src.size.height : 1;
    // A crossed grip reverses sample coordinates, not the order of the stroke.
    SNPMarkupResizeEdges changed = resolved ^ _outlineEdges;
    BOOL flipX = (changed & SNPMarkupResizeLeft) != 0;
    BOOL flipY = (changed & SNPMarkupResizeTop) != 0;
    NSMutableArray *points = [NSMutableArray array];
    for (NSValue *value in ((SNPMarkupPath *)mark).points) {
        CGPoint p = value.pointValue;
        CGFloat x = dst.origin.x + (flipX ? CGRectGetMaxX(src) - p.x : p.x - src.origin.x) * sx;
        CGFloat y = dst.origin.y + (flipY ? CGRectGetMaxY(src) - p.y : p.y - src.origin.y) * sy;
        [points addObject:[NSValue valueWithPoint:CGPointMake(x, y)]];
    }
    return [[SNPMarkupPath alloc] initWithPoints:points width:mark.strokeWidth rgb:mark.rgb shape:mark.shape];
}

- (SNPMarkupOutline *)outlineEditOrPathDraft {
    if (!_dragging || CGRectIsEmpty(_imageRect)) return nil;
    if (_selectedOutline && _lineDrag == SNPLineDragBody)
        return SNPPointDistance(_dragAnchor, _dragCurrent) >= 2 ? [self transformedOutline] : nil;
    if (!_selectedOutline && _activeTool == SNPMarkupToolPen) {
        if (_penPoints.count < 2) return nil;
        return [[SNPMarkupPath alloc] initWithPoints:_penPoints width:_strokeWidth rgb:_strokeColorRGB shape:SNPMarkupShapePen];
    }
    if ((!_selectedOutline && _activeTool != SNPMarkupToolLine) || SNPPointDistance(_dragAnchor,_dragCurrent) < SNPMarkupMinDragPoints) return nil;
    CGPoint a = _dragAnchor, b = _dragCurrent;
    CGFloat dx = b.x-a.x, dy = b.y-a.y;
    if (_selectedOutline) {
        a = SNPPathPoint(self.selectedLine.points.firstObject, _imageRect);
        b = SNPPathPoint(self.selectedLine.points.lastObject, _imageRect);
        if (_lineDrag == SNPLineDragStart) {
            CGPoint tmp = a; a = b; b = tmp;
        }
        b = [self clampPointToImage:CGPointMake(b.x+dx, b.y+dy)];
    }
    if (_draftConstrained && _lineDrag != SNPLineDragBody) {
        CGFloat angle = round(atan2(b.y-a.y,b.x-a.x)/M_PI_4)*M_PI_4;
        CGFloat length = SNPPointDistance(a,b);
        dx = cos(angle)*length; dy = sin(angle)*length;
        CGPoint limit = [self clampPointToImage:CGPointMake(a.x+dx,a.y+dy)];
        CGFloat ratio = MIN(fabs(dx)<0.001 ? 1 : (limit.x-a.x)/dx, fabs(dy)<0.001 ? 1 : (limit.y-a.y)/dy);
        b = CGPointMake(a.x+dx*ratio,a.y+dy*ratio);
    }
    if (SNPPointDistance(a,b) < SNPMarkupMinDragPoints) return nil;
    if (_lineDrag == SNPLineDragStart) { CGPoint tmp = a; a = b; b = tmp; }
    return [[SNPMarkupPath alloc] initWithPoints:@[[self unitPoint:a], [self unitPoint:b]]
                                         width:_selectedOutline ? _selectedOutline.strokeWidth : _strokeWidth
                                           rgb:_selectedOutline ? _selectedOutline.rgb : _strokeColorRGB
                                         shape:_selectedOutline ? _selectedOutline.shape : _lineType];
}

- (void)samplePen {
    if (SNPPointDistance(SNPPathPoint(_penPoints.lastObject,_imageRect),_dragCurrent) >= 0.75)
        [_penPoints addObject:[self unitPoint:_dragCurrent]];
}

- (CGRect)currentDraftViewRect {
    return SNPMarkupComputeDraftViewRect(_dragAnchor, _dragCurrent, _imageRect, _draftShape, _draftConstrained);
}

- (BOOL)viewRectMeetsMinSize:(CGRect)rect {
    CGFloat iw = CGRectGetWidth(_imageRect);
    CGFloat ih = CGRectGetHeight(_imageRect);
    if (iw <= 0.0 || ih <= 0.0) return NO;
    CGFloat minW = MIN(SNPMarkupMinDragPoints, iw);
    CGFloat minH = MIN(SNPMarkupMinDragPoints, ih);
    return CGRectGetWidth(rect) >= minW && CGRectGetHeight(rect) >= minH &&
           CGRectGetWidth(rect) > 0.0 && CGRectGetHeight(rect) > 0.0;
}

- (CGRect)normalizeViewRect:(CGRect)rect {
    CGFloat iw = CGRectGetWidth(_imageRect);
    CGFloat ih = CGRectGetHeight(_imageRect);
    if (iw <= 0.0 || ih <= 0.0) return CGRectZero;
    CGFloat nx = MAX(0.0, MIN(1.0, (CGRectGetMinX(rect) - CGRectGetMinX(_imageRect)) / iw));
    CGFloat ny = MAX(0.0, MIN(1.0, (CGRectGetMinY(rect) - CGRectGetMinY(_imageRect)) / ih));
    CGFloat nw = MAX(0.0, MIN(1.0 - nx, CGRectGetWidth(rect) / iw));
    CGFloat nh = MAX(0.0, MIN(1.0 - ny, CGRectGetHeight(rect) / ih));
    if (nw <= 0.0 || nh <= 0.0) return CGRectZero;
    return CGRectMake(nx, ny, nw, nh);
}

- (CGRect)viewRectFromNormalized:(CGRect)norm {
    return CGRectMake(
        CGRectGetMinX(_imageRect) + norm.origin.x * CGRectGetWidth(_imageRect),
        CGRectGetMinY(_imageRect) + norm.origin.y * CGRectGetHeight(_imageRect),
        norm.size.width * CGRectGetWidth(_imageRect),
        norm.size.height * CGRectGetHeight(_imageRect)
    );
}

- (SNPMarkupOutline *)draftOutline {
    CGRect draft = [self currentDraftViewRect];
    if (![self viewRectMeetsMinSize:draft]) return nil;
    CGRect bounds = [self normalizeViewRect:draft];
    if (CGRectIsEmpty(bounds)) return nil;
    return [[SNPMarkupOutline alloc] initWithBounds:bounds
                                       strokeWidth:_strokeWidth
                                               rgb:_strokeColorRGB
                                              shape:_draftShape];
}

- (SNPRedactionMark *)draftRedactionMark {
    CGRect draft = [self currentDraftViewRect];
    if (![self viewRectMeetsMinSize:draft]) return nil;
    CGRect bounds = [self normalizeViewRect:draft];
    if (CGRectIsEmpty(bounds)) return nil;
    return [[SNPRedactionMark alloc] initWithBounds:bounds
                                              style:_redactionStyle
                                             origin:SNPRedactionOriginManual];
}

- (NSArray<SNPMarkupOutline *> *)outlinesForConfirmation {
    if (_selectedOutline || _activeTool == SNPMarkupToolLine || _activeTool == SNPMarkupToolPen) {
        SNPMarkupOutline *draft = [self outlineEditOrPathDraft];
        if (!draft) return [_outlines copy];
        if (!_selectedOutline) return [_outlines arrayByAddingObject:draft];
        NSMutableArray *result = [_outlines mutableCopy];
        result[[_outlines indexOfObjectIdenticalTo:_selectedOutline]] = draft;
        return result;
    }
    SNPMarkupOutline *draft = (_dragging && _hasDraft && _activeTool != SNPMarkupToolRedact) ? [self draftOutline] : nil;
    return draft ? [_outlines arrayByAddingObject:draft] : [_outlines copy];
}

// Always returns the full effective redaction bounds (ignoring wipe animation progress)
// so confirming mid-wipe includes the complete mask.
- (NSArray<SNPRedactionMark *> *)redactionsForConfirmation {
    NSMutableArray<SNPRedactionMark *> *marks = [NSMutableArray arrayWithCapacity:_redactions.count + 1];
    for (SNPCanvasRedactionItem *item in _redactions) {
        [marks addObject:[[SNPRedactionMark alloc] initWithBounds:item.bounds
                                                            style:item.style
                                                           origin:item.origin]];
    }
    if (_redactionDragMode == SNPRedactionDragDraw && _hasDraft) {
        SNPRedactionMark *draft = [self draftRedactionMark];
        if (draft) [marks addObject:draft];
    }
    return marks;
}

typedef struct {
    CGPoint center;
    SNPMarkupResizeEdges edges;
} SNPBoxGrip;

static void SNPBoxGrips(CGRect rect, SNPBoxGrip grips[8]) {
    CGFloat x = CGRectGetMinX(rect), y = CGRectGetMinY(rect);
    CGFloat right = CGRectGetMaxX(rect), bottom = CGRectGetMaxY(rect);
    CGFloat midX = CGRectGetMidX(rect), midY = CGRectGetMidY(rect);
    grips[0] = (SNPBoxGrip){{x,y}, SNPMarkupResizeLeft | SNPMarkupResizeTop};
    grips[1] = (SNPBoxGrip){{right,y}, SNPMarkupResizeRight | SNPMarkupResizeTop};
    grips[2] = (SNPBoxGrip){{x,bottom}, SNPMarkupResizeLeft | SNPMarkupResizeBottom};
    grips[3] = (SNPBoxGrip){{right,bottom}, SNPMarkupResizeRight | SNPMarkupResizeBottom};
    grips[4] = (SNPBoxGrip){{midX,y}, SNPMarkupResizeTop};
    grips[5] = (SNPBoxGrip){{midX,bottom}, SNPMarkupResizeBottom};
    grips[6] = (SNPBoxGrip){{x,midY}, SNPMarkupResizeLeft};
    grips[7] = (SNPBoxGrip){{right,midY}, SNPMarkupResizeRight};
}

- (CGRect)outlineBox:(SNPMarkupOutline *)mark {
    CGRect rect = [self viewRectFromNormalized:[self extentOfOutline:mark]];
    return CGRectInset(rect, -SNPOutlineGripOffset, -SNPOutlineGripOffset);
}

- (SNPMarkupResizeEdges)outlineHandleAtPoint:(CGPoint)point {
    if (!_selectedOutline || self.selectedLine) return SNPMarkupResizeNone;
    return [self hitTestResizeHandleForRect:[self outlineBox:_selectedOutline] atPoint:point];
}

- (SNPMarkupResizeEdges)hitTestResizeHandleForRect:(CGRect)vr atPoint:(CGPoint)point {
    SNPBoxGrip handles[8];
    SNPBoxGrips(vr, handles);
    CGFloat bestDist = SNPMarkupHandleHitRadius;
    SNPMarkupResizeEdges best = SNPMarkupResizeNone;
    for (int i = 0; i < 8; i++) {
        CGFloat d = hypot(point.x - handles[i].center.x, point.y - handles[i].center.y);
        if (d <= bestDist) {
            bestDist = d;
            best = handles[i].edges;
        }
    }
    return best;
}

- (SNPCanvasRedactionItem *)hitTestRedactionAtPoint:(CGPoint)point {
    for (NSInteger i = (NSInteger)_redactions.count - 1; i >= 0; i--) {
        SNPCanvasRedactionItem *item = _redactions[(NSUInteger)i];
        CGRect vr = [self viewRectFromNormalized:item.bounds];
        if (CGRectContainsPoint(vr, point)) {
            return item;
        }
    }
    return nil;
}

static void SNPMarkupDrawOutline(CGContextRef context, CGRect rect, CGFloat strokeWidth, uint32_t rgb, SNPMarkupShape shape) {
    CGFloat stroke = SNPMarkupStrokeWidthForRect(strokeWidth, rect);
    if (stroke <= 0.0) return;
    CGContextSetFillColorWithColor(context, SNPMarkupColorFromRGB(rgb, 1.0).CGColor);
    if (shape == SNPMarkupShapeEllipse) {
        CGContextSetAllowsAntialiasing(context, true);
        CGContextSetShouldAntialias(context, true);
        CGContextBeginPath(context);
        CGContextAddEllipseInRect(context, rect);
        CGRect inner = CGRectInset(rect, stroke, stroke);
        if (!CGRectIsEmpty(inner)) CGContextAddEllipseInRect(context, inner);
        CGContextEOFillPath(context);
    } else {
        CGFloat x = CGRectGetMinX(rect);
        CGFloat y = CGRectGetMinY(rect);
        CGFloat w = CGRectGetWidth(rect);
        CGFloat h = CGRectGetHeight(rect);
        CGRect border[] = {
            CGRectMake(x, y, w, stroke),
            CGRectMake(x, y+h-stroke, w, stroke),
            CGRectMake(x, y, stroke, h),
            CGRectMake(x+w-stroke, y, stroke, h),
        };
        CGContextFillRects(context, border, sizeof(border) / sizeof(border[0]));
    }
}

- (void)drawRect:(NSRect)dirtyRect {
    (void)dirtyRect;
    if (CGRectIsEmpty(_imageRect)) return;
    CGContextRef context = NSGraphicsContext.currentContext.CGContext;
    if (!context) return;

    BOOL dark = SNPMarkupIsDarkAppearance(self.effectiveAppearance);
    CFTimeInterval now = CACurrentMediaTime();

    CGContextSaveGState(context);
    CGContextClipToRect(context, _imageRect);

    // 1. Regular outlines first.
    SNPMarkupOutline *path = [self outlineEditOrPathDraft];
    for (SNPMarkupOutline *original in _outlines) {
        SNPMarkupOutline *outline = (original == _selectedOutline && path) ? path : original;
        if ([outline isKindOfClass:SNPMarkupPath.class]) {
            [(SNPMarkupPath *)outline drawInContext:context imageRect:_imageRect scale:1];
        } else {
            SNPMarkupDrawOutline(context, [self viewRectFromNormalized:outline.bounds],
                                 outline.strokeWidth, outline.rgb, outline.shape);
        }
    }
    if (path && !_selectedOutline) [(SNPMarkupPath *)path drawInContext:context imageRect:_imageRect scale:1];
    if (!_selectedOutline && _dragging && _hasDraft && (_activeTool == SNPMarkupToolRectangle || _activeTool == SNPMarkupToolCircle)) {
        SNPMarkupDrawOutline(context, [self currentDraftViewRect], _strokeWidth, _strokeColorRGB, _draftShape);
    }

    // 2. Committed text annotations (clipped identically to final flattened export).
    CGRect selectedTextOutlineRect = CGRectZero;
    for (SNPCanvasTextItem *item in _textItems) {
        if (item.itemID == _editingTextID) continue;
        CGRect vr = [self viewRectForTextItem:item];
        if (CGRectIsEmpty(vr)) continue;
        CGFloat availW = MAX(1.0, CGRectGetMaxX(_imageRect) - CGRectGetMinX(vr));
        CGRect drawRect = CGRectMake(CGRectGetMinX(vr), CGRectGetMinY(vr), availW, CGRectGetHeight(vr));
        SNPMarkupDrawTextInFlippedContext(context, item.text, item.fontFamily, item.fontSize, item.rgb, drawRect);
        if (item.itemID == _selectedTextID && _editingTextID == 0) {
            CGRect clipped = CGRectIntersection(vr, _imageRect);
            selectedTextOutlineRect = CGRectIsEmpty(clipped) ? vr : clipped;
        }
    }

    // 3. Redactions drawn atop regular annotation pixels to preserve privacy.
    for (SNPCanvasRedactionItem *item in _clearingAutoRedactions) {
        [self drawRedaction:item context:context time:now clearing:YES dark:dark];
    }
    for (SNPCanvasRedactionItem *item in _redactions) {
        [self drawRedaction:item context:context time:now clearing:NO dark:dark];
    }

    if (_redactionDragMode == SNPRedactionDragDraw && _hasDraft) {
        CGRect draftVR = [self currentDraftViewRect];
        if (!CGRectIsEmpty(draftVR)) {
            CGImageRef draftTile = NULL;
            if (_redactionStyle == SNPRedactionStyleMosaic && _sourceImage) {
                CGRect norm = [self normalizeViewRect:draftVR];
                if (!CGRectIsEmpty(norm)) {
                    draftTile = SNPCopyMosaicTileForNormalizedRect(_sourceImage, norm);
                }
            }
            SNPDrawRedactionPreview(context,
                                    draftTile,
                                    draftVR,
                                    _redactionStyle,
                                    SNPRedactionOriginManual,
                                    1.0,
                                    NO,
                                    NO,
                                    dark);
            if (draftTile) CGImageRelease(draftTile);
        }
    }

    CGContextRestoreGState(context);

    // Selection chrome is drawn only in the editor, outside the image clip.
    if (_selectedOutline) {
        SNPMarkupOutline *mark = path ?: _selectedOutline;
        SNPBoxGrip grips[8] = {0};
        NSColor *accent = SNPMarkupAccentColor(self.effectiveAppearance, 1);
        BOOL line = self.selectedLine != nil;
        if (line) {
            NSArray<NSValue *> *points = ((SNPMarkupPath *)mark).points;
            grips[0].center = SNPPathPoint(points.firstObject, _imageRect);
            grips[1].center = SNPPathPoint(points.lastObject, _imageRect);
        } else {
            CGRect box = [self outlineBox:mark];
            SNPBoxGrips(box, grips);
            NSBezierPath *frame = [NSBezierPath bezierPathWithRect:box];
            frame.lineWidth = 3;
            [[NSColor colorWithWhite:1 alpha:0.8] setStroke];
            [frame stroke];
            frame.lineWidth = 1;
            [accent setStroke];
            [frame stroke];
        }
        for (int i = 0; i < (line ? 2 : 8); i++) {
            CGPoint p = grips[i].center;
            NSRect rect = NSMakeRect(p.x - 3.5, p.y - 3.5, 7, 7);
            NSBezierPath *grip = [NSBezierPath bezierPathWithRoundedRect:rect xRadius:1 yRadius:1];
            [NSColor.whiteColor setFill];
            [grip fill];
            [accent setStroke];
            grip.lineWidth = 1.5;
            [grip stroke];
        }
    }
    CGRect selectionFrame = CGRectZero;
    if (_editingTextID != 0 && _textEditor && !_textEditor.hidden) {
        selectionFrame = [self convertRect:[_textEditor focusOutlineRect] fromView:_textEditor];
    } else if (!CGRectIsEmpty(selectedTextOutlineRect)) {
        selectionFrame = selectedTextOutlineRect;
    }
    if (!CGRectIsEmpty(selectionFrame)) {
        CGRect box = CGRectInset(selectionFrame, -4.0, -3.0);
        BOOL highContrast = NSWorkspace.sharedWorkspace.accessibilityDisplayShouldIncreaseContrast;
        NSColor *borderColor = SNPMarkupAccentColor(self.effectiveAppearance, _editingTextID != 0 ? 0.90 : 0.85);
        NSBezierPath *outline = [NSBezierPath bezierPathWithRoundedRect:box xRadius:4.0 yRadius:4.0];
        outline.lineWidth = highContrast ? 1.5 : 1.0;
        [borderColor setStroke];
        [outline stroke];
    }
}

- (void)drawRedaction:(SNPCanvasRedactionItem *)item
             context:(CGContextRef)context
                time:(CFTimeInterval)now
            clearing:(BOOL)clearing
                dark:(BOOL)dark {
    CGRect rect = [self viewRectFromNormalized:SNPRedactionPixelAlignedBounds(_sourceImage, item.bounds)];
    if (CGRectIsEmpty(rect)) return;

    CGFloat progress = [item wipeProgressAtTime:now clearing:clearing];
    if (progress <= 0.0) return;
    if (item.style == SNPRedactionStyleMosaic && !item.cachedMosaicTile && _sourceImage) {
        CGImageRef tile = SNPCopyMosaicTileForNormalizedRect(_sourceImage, item.bounds);
        if (tile) {
            item.cachedMosaicTile = tile;
            CGImageRelease(tile);
        }
    }

    BOOL selected = !clearing && item.itemID == _selectedRedactionID;
    SNPDrawRedactionPreview(context, item.cachedMosaicTile, rect, item.style, item.origin,
                            progress, item.wipeFadeOnly, selected, dark);
}

- (void)beginCanvasInteraction:(NSEvent *)event {
    [self.window makeKeyWindow];
    if ([self.controller dismissOpenTextPopups]) {
        [self.window makeFirstResponder:self];
        return;
    }

    CGPoint point = [self convertPoint:event.locationInWindow fromView:nil];
    _hasPointerLocation = YES;
    _lastPointerLocation = point;

    // Commit text before hit testing so the same click can pick another annotation.
    BOOL editing = _editingTextID != 0;
    BOOL committedText = editing && ![self activeEditorIsEmpty];
    if (editing) [self commitActiveTextEditing];
    [self.window makeFirstResponder:self];

    _outlineEdges = [self outlineHandleAtPoint:point];
    SNPLineDrag endpoint = [self selectedEndpointAtPoint:point];
    if (_outlineEdges || endpoint != SNPLineDragNew) {
        _dragging = YES;
        _lineDrag = _outlineEdges ? SNPLineDragBody : endpoint;
        _dragAnchor = _dragCurrent = point;
        [self.controller syncSizeBadgeVisibility];
        return;
    }
    if (_selectedOutline) self.needsDisplay = YES;
    _selectedOutline = nil;
    _stylesLastMarkup = NO;
    BOOL inside = CGRectContainsPoint(_imageRect, point);
    SNPCanvasRedactionItem *mask = inside ? [self hitTestRedactionAtPoint:point] : nil;
    SNPCanvasRedactionItem *selected = [self selectedRedactionItem];
    SNPMarkupResizeEdges edges = selected ? [self hitTestResizeHandleForRect:[self viewRectFromNormalized:selected.bounds]
                                                                     atPoint:point] : SNPMarkupResizeNone;
    if (!mask && edges == SNPMarkupResizeNone) {
        if (_selectedRedactionID) {
            _selectedRedactionID = 0;
            self.needsDisplay = YES;
            [self.controller redactionSelectionDidChange];
        }
        SNPCanvasTextItem *hit = [self hitTestTextItemAtPoint:point];
        if (hit) {
            if (self.controller) [self.controller setActiveTool:SNPMarkupToolText];
            else self.activeTool = SNPMarkupToolText;
            BOOL selectionChanged = (_selectedTextID != hit.itemID);
            _selectedTextID = hit.itemID;
            self.needsDisplay = YES;
            if (selectionChanged) {
                [self.controller textSelectionDidChange];
            }
            if (event.clickCount >= 2) {
                _textDragging = NO;
                _textDragMoved = NO;
                [self beginEditingExistingTextItem:hit];
            } else {
                _textDragging = YES;
                _textDragMoved = NO;
                _textDragStartPoint = point;
                _textDragOriginalOrigin = hit.normalizedOrigin;
                [self.controller syncSizeBadgeVisibility];
            }
            return;
        }

        if (inside && [self beginOutlineEditAt:point]) {
            [self clearTextSelection];
            return;
        }
        if (committedText && inside) return;
        [self clearTextSelection];
        if (_activeTool == SNPMarkupToolNone) {
            if ([self.controller canAdjustRegion] && SNPRegionDragAtPoint(_imageRect, point, &_regionResizeEdges)) {
                _regionDragArmed = YES;
                _regionDragAnchor = point;
            }
            return;
        }

        if (_activeTool == SNPMarkupToolText) {
            if (inside) [self beginNewTextEditingAtViewPoint:point];
            return;
        }
    }

    if (mask || edges != SNPMarkupResizeNone || _activeTool == SNPMarkupToolRedact) {
        [self clearTextSelection];
        if (edges != SNPMarkupResizeNone) {
            _redactionDragMode = SNPRedactionDragResize;
            _resizeEdges = edges;
            _dragOriginalBounds = selected.bounds;
            _dragOriginalOrigin = selected.origin;
            _dragStartPoint = [self clampPointToImage:point];
            _dragModified = NO;
            [self.controller syncSizeBadgeVisibility];
            return;
        }
        if (!inside) return;
        SNPCanvasRedactionItem *hit = mask;
        if (hit) {
            if (self.controller) [self.controller setActiveTool:SNPMarkupToolRedact];
            else self.activeTool = SNPMarkupToolRedact;
            BOOL selectionChanged = (_selectedRedactionID != hit.itemID);
            _selectedRedactionID = hit.itemID;
            _redactionDragMode = SNPRedactionDragMove;
            _dragOriginalBounds = hit.bounds;
            _dragOriginalOrigin = hit.origin;
            _dragStartPoint = [self clampPointToImage:point];
            _dragModified = NO;
            self.needsDisplay = YES;
            if (selectionChanged) {
                [self.controller redactionSelectionDidChange];
            }
            [self.controller syncSizeBadgeVisibility];
            return;
        }

        _redactionDragMode = SNPRedactionDragDraw;
        _hasDraft = NO;
        _draftShape = SNPMarkupShapeRectangle;
        _draftConstrained = NO;
        _dragAnchor = [self clampPointToImage:point];
        _dragCurrent = _dragAnchor;
        self.needsDisplay = YES;
        [self.controller syncSizeBadgeVisibility];
        return;
    }

    if (!CGRectContainsPoint(_imageRect, point)) return;
    _dragging = YES;
    _hasDraft = NO;
    _draftShape = (_activeTool == SNPMarkupToolCircle) ? SNPMarkupShapeEllipse : SNPMarkupShapeRectangle;
    _draftConstrained = (event.modifierFlags & NSEventModifierFlagShift) != 0;
    _dragAnchor = [self clampPointToImage:point];
    _dragCurrent = _dragAnchor;
    _lineDrag = SNPLineDragNew;
    if (_activeTool == SNPMarkupToolPen) _penPoints = [NSMutableArray arrayWithObject:[self unitPoint:_dragAnchor]];
    [self.controller syncSizeBadgeVisibility];
}

- (void)mouseDragged:(NSEvent *)event {
    if (_regionDragArmed) {
        CGPoint point = [self convertPoint:event.locationInWindow fromView:nil];
        _hasPointerLocation = YES;
        _lastPointerLocation = point;
        CGPoint offset = CGPointMake(point.x - _regionDragAnchor.x, point.y - _regionDragAnchor.y);
        SNPMarkupResizeEdges activeEdges;
        if ([self.controller dragRegionByOffset:offset edges:_regionResizeEdges activeEdges:&activeEdges]) {
            [SNPRegionDragCursor(activeEdges, YES) set];
        }
        return;
    }
    if (_textDragging) {
        SNPCanvasTextItem *item = [self selectedTextItem];
        if (!item || CGRectIsEmpty(_imageRect)) return;
        CGFloat iw = CGRectGetWidth(_imageRect);
        CGFloat ih = CGRectGetHeight(_imageRect);
        if (!(iw > 0.0) || !(ih > 0.0)) return;

        CGPoint point = [self convertPoint:event.locationInWindow fromView:nil];
        CGFloat dxPt = point.x - _textDragStartPoint.x;
        CGFloat dyPt = point.y - _textDragStartPoint.y;
        if (!_textDragMoved && hypot(dxPt, dyPt) < 2.0) return;
        if (!_textDragMoved) {
            _textDragMoved = YES;
            [self.window invalidateCursorRectsForView:self];
        }

        CGRect vr = [self viewRectForTextItem:item];
        CGFloat normW = MIN(1.0, CGRectGetWidth(vr) / iw);
        CGFloat normH = MIN(1.0, CGRectGetHeight(vr) / ih);
        CGFloat maxNX = MAX(0.0, 1.0 - normW);
        CGFloat maxNY = MAX(0.0, 1.0 - normH);
        CGFloat nx = MAX(0.0, MIN(maxNX, _textDragOriginalOrigin.x + dxPt / iw));
        CGFloat ny = MAX(0.0, MIN(maxNY, _textDragOriginalOrigin.y + dyPt / ih));
        item.normalizedOrigin = CGPointMake(nx, ny);
        self.needsDisplay = YES;
        return;
    }

    if (_redactionDragMode != SNPRedactionDragNone) {
        CGPoint point = [self clampPointToImage:[self convertPoint:event.locationInWindow fromView:nil]];
        if (_redactionDragMode == SNPRedactionDragDraw) {
            _dragCurrent = point;
            CGRect draft = [self currentDraftViewRect];
            _hasDraft = CGRectGetWidth(draft) > 0.0 || CGRectGetHeight(draft) > 0.0;
            self.needsDisplay = YES;
            return;
        }

        SNPCanvasRedactionItem *item = [self selectedRedactionItem];
        if (!item || CGRectIsEmpty(_imageRect)) return;
        CGFloat iw = CGRectGetWidth(_imageRect);
        CGFloat ih = CGRectGetHeight(_imageRect);
        if (!(iw > 0.0) || !(ih > 0.0)) return;

        CGFloat dxPt = point.x - _dragStartPoint.x;
        CGFloat dyPt = point.y - _dragStartPoint.y;
        if (!_dragModified && hypot(dxPt, dyPt) < 1.5) return;
        _dragModified = YES;

        CGFloat dx = dxPt / iw;
        CGFloat dy = dyPt / ih;
        CGRect orig = _dragOriginalBounds;

        if (_redactionDragMode == SNPRedactionDragMove) {
            CGFloat nx = MAX(0.0, MIN(1.0 - orig.size.width, orig.origin.x + dx));
            CGFloat ny = MAX(0.0, MIN(1.0 - orig.size.height, orig.origin.y + dy));
            item.bounds = CGRectMake(nx, ny, orig.size.width, orig.size.height);
            item.wipeStartTime = 0.0;
        } else if (_redactionDragMode == SNPRedactionDragResize) {
            CGFloat minW = MIN(0.5, MAX(SNPMarkupMinDragPoints / iw, 0.004));
            CGFloat minH = MIN(0.5, MAX(SNPMarkupMinDragPoints / ih, 0.004));
            CGFloat left = CGRectGetMinX(orig);
            CGFloat right = CGRectGetMaxX(orig);
            CGFloat top = CGRectGetMinY(orig);
            CGFloat bottom = CGRectGetMaxY(orig);
            if (_resizeEdges & SNPMarkupResizeLeft) {
                left = MAX(0.0, MIN(right - minW, left + dx));
            }
            if (_resizeEdges & SNPMarkupResizeRight) {
                right = MIN(1.0, MAX(left + minW, right + dx));
            }
            if (_resizeEdges & SNPMarkupResizeTop) {
                top = MAX(0.0, MIN(bottom - minH, top + dy));
            }
            if (_resizeEdges & SNPMarkupResizeBottom) {
                bottom = MIN(1.0, MAX(top + minH, bottom + dy));
            }
            item.bounds = CGRectMake(left, top, right - left, bottom - top);
            item.wipeStartTime = 0.0;
        }
        self.needsDisplay = YES;
        return;
    }

    if (!_dragging) return;
    CGPoint point = [self convertPoint:event.locationInWindow fromView:nil];
    _dragCurrent = _selectedOutline ? point : [self clampPointToImage:point];
    _draftConstrained = (event.modifierFlags & NSEventModifierFlagShift) != 0;
    if (_outlineEdges) [SNPRegionDragCursor([self activeOutlineEdges], YES) set];
    if (!_selectedOutline && _activeTool == SNPMarkupToolPen) [self samplePen];
    CGRect draft = [self currentDraftViewRect];
    _hasDraft = CGRectGetWidth(draft) > 0.0 || CGRectGetHeight(draft) > 0.0;
    self.needsDisplay = YES;
}

- (void)flagsChanged:(NSEvent *)event {
    if (_dragging && (_draftShape == SNPMarkupShapeEllipse || _activeTool == SNPMarkupToolLine)) {
        BOOL constrained = (event.modifierFlags & NSEventModifierFlagShift) != 0;
        if (_draftConstrained != constrained) {
            _draftConstrained = constrained;
            CGRect draft = [self currentDraftViewRect];
            _hasDraft = CGRectGetWidth(draft) > 0.0 || CGRectGetHeight(draft) > 0.0;
            self.needsDisplay = YES;
        }
    }
    [super flagsChanged:event];
}

- (void)endCanvasInteraction:(NSEvent *)event {
    if (_regionDragArmed) {
        [self mouseDragged:event];
        _regionDragArmed = NO;
        CGPoint point = [self convertPoint:event.locationInWindow fromView:nil];
        _hasPointerLocation = YES;
        _lastPointerLocation = point;
        [self.controller endRegionDrag];
        [self.window invalidateCursorRectsForView:self];
        [self updateRegionHoverAtPoint:point force:YES];
        return;
    }
    if (_textDragging) {
        BOOL moved = _textDragMoved;
        SNPCanvasTextItem *item = [self selectedTextItem];
        CGPoint finalOrigin = item ? item.normalizedOrigin : CGPointZero;
        _textDragging = NO;
        _textDragMoved = NO;

        if (moved && item && !CGPointEqualToPoint(finalOrigin, _textDragOriginalOrigin)) {
            item.normalizedOrigin = _textDragOriginalOrigin;
            [self pushUndoSnapshotWithIsAutoBatch:NO autoBatchRects:nil];
            item.normalizedOrigin = finalOrigin;
            _stylesLastMarkup = NO;
            self.needsDisplay = YES;
            [self.window invalidateCursorRectsForView:self];
            [self.controller markupStateDidChange];
        } else {
            [self.window invalidateCursorRectsForView:self];
            [self.controller syncSizeBadgeVisibility];
        }
        return;
    }

    if (_redactionDragMode != SNPRedactionDragNone) {
        SNPRedactionDragMode mode = _redactionDragMode;
        if (mode == SNPRedactionDragDraw) {
            CGPoint point = [self clampPointToImage:[self convertPoint:event.locationInWindow fromView:nil]];
            _dragCurrent = point;
            SNPRedactionMark *draft = [self draftRedactionMark];
            _redactionDragMode = SNPRedactionDragNone;
            _hasDraft = NO;
            if (draft) {
                [self pushUndoSnapshotWithIsAutoBatch:NO autoBatchRects:nil];
                SNPCanvasRedactionItem *item = [[SNPCanvasRedactionItem alloc] init];
                item.itemID = ++_nextRedactionID;
                item.bounds = draft.bounds;
                item.style = _redactionStyle;
                item.origin = SNPRedactionOriginManual;
                item.wipeStartTime = 0.0; // Manual masks apply immediately.
                [_redactions addObject:item];
                _stylesLastMarkup = NO;
                self.needsDisplay = YES;
                [self.window invalidateCursorRectsForView:self];
                [self.controller markupStateDidChange];
            } else {
                self.needsDisplay = YES;
                [self.controller syncSizeBadgeVisibility];
            }
            return;
        }

        BOOL modified = _dragModified;
        SNPCanvasRedactionItem *item = [self selectedRedactionItem];
        CGRect finalBounds = item ? item.bounds : CGRectZero;
        _redactionDragMode = SNPRedactionDragNone;
        _resizeEdges = SNPMarkupResizeNone;
        _dragModified = NO;

        if (modified && item && !CGRectEqualToRect(finalBounds, _dragOriginalBounds)) {
            // Snapshot pre-drag state before committing the edited manual region.
            item.bounds = _dragOriginalBounds;
            item.origin = _dragOriginalOrigin;
            [self pushUndoSnapshotWithIsAutoBatch:NO autoBatchRects:nil];

            item.bounds = finalBounds;
            // A late suggestion must neither restore the old bounds nor cover the user's edit.
            [_suppressedZones addObject:[NSValue valueWithRect:_dragOriginalBounds]];
            item.origin = SNPRedactionOriginManual;
            [_redactions removeObjectIdenticalTo:item];
            [_redactions addObject:item];
            _stylesLastMarkup = NO;
            self.needsDisplay = YES;
            [self.window invalidateCursorRectsForView:self];
            [self.controller markupStateDidChange];
        } else {
            [self.controller syncSizeBadgeVisibility];
        }
        [self applyDeferredAutoRedactions];
        return;
    }

    if (!_dragging) return;
    CGPoint point = [self convertPoint:event.locationInWindow fromView:nil];
    _dragCurrent = _selectedOutline ? point : [self clampPointToImage:point];
    _draftConstrained = (event.modifierFlags & NSEventModifierFlagShift) != 0;
    if (_selectedOutline || _activeTool == SNPMarkupToolLine || _activeTool == SNPMarkupToolPen) {
        if (!_selectedOutline && _activeTool == SNPMarkupToolPen) [self samplePen];
        SNPMarkupOutline *path = [self outlineEditOrPathDraft];
        if (path) {
            [self pushUndoSnapshotWithIsAutoBatch:NO autoBatchRects:nil];
            BOOL wasSelected = _selectedOutline != nil;
            if (wasSelected) _outlines[[_outlines indexOfObjectIdenticalTo:_selectedOutline]] = path;
            else [_outlines addObject:path];
            _selectedOutline = (wasSelected || _activeTool == SNPMarkupToolLine) ? path : nil;
            _stylesLastMarkup = (!wasSelected && _activeTool == SNPMarkupToolPen);
        }
        [self cancelActiveDrag];
        [self.controller markupStateDidChange];
        return;
    }
    SNPMarkupOutline *outline = [self draftOutline];
    if (outline) {
        [self pushUndoSnapshotWithIsAutoBatch:NO autoBatchRects:nil];
        [_outlines addObject:outline];
        _stylesLastMarkup = YES;
    }
    _dragging = NO;
    _hasDraft = NO;
    _draftConstrained = NO;
    self.needsDisplay = YES;
    if (outline) {
        [self.controller markupStateDidChange];
    } else {
        [self.controller syncSizeBadgeVisibility];
    }
}

- (void)mouseDown:(NSEvent *)event {
    [self beginCanvasInteraction:event];
    [self updateCanvasCursorAtPoint:[self convertPoint:event.locationInWindow fromView:nil]];
}

- (void)mouseUp:(NSEvent *)event {
    BOOL wasDragging = _dragging || _textDragging || _redactionDragMode != SNPRedactionDragNone || _regionDragArmed;
    [self endCanvasInteraction:event];
    if (!self.window) return;
    NSPoint windowPoint = event.locationInWindow;
    NSView *hit = [self hitTestViewAtWindowPoint:windowPoint];
    if (hit == self) {
        [[self canvasCursorAtPoint:[self convertPoint:windowPoint fromView:nil]] set];
    } else if (wasDragging) {
        if (_textEditor && !_textEditor.hidden && (hit == _textEditor || [hit isDescendantOf:_textEditor])) {
            [NSCursor.IBeamCursor set];
        } else {
            [NSCursor.arrowCursor set];
        }
    }
}

- (void)rightMouseDown:(NSEvent *)event {
    [self.controller cancel];
}

- (void)keyDown:(NSEvent *)event {
    if ([self.controller handleKeyEvent:event]) return;
    [super keyDown:event];
}

- (void)cancelOperation:(id)sender {
    [self.controller cancel];
}
@end

@implementation SNPMarkupDimView {
    NSTrackingArea *_cursorTrackingArea;
}
- (instancetype)initWithFrame:(NSRect)frame frozenImage:(id)image {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    self.wantsLayer = YES;
    CALayer *shade = self.layer;
    if (image) {
        self.layer.contents = image;
        self.layer.contentsGravity = kCAGravityResize;
        shade = [CALayer layer];
        shade.frame = self.bounds;
        shade.autoresizingMask = kCALayerWidthSizable | kCALayerHeightSizable;
        [self.layer addSublayer:shade];
    }
    shade.backgroundColor = SNPSelectionShadeColor().CGColor;
    return self;
}

- (BOOL)isOpaque { return NO; }
- (BOOL)acceptsFirstResponder { return YES; }
- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }

- (void)updateTrackingAreas {
    [super updateTrackingAreas];
    if (_cursorTrackingArea) {
        [self removeTrackingArea:_cursorTrackingArea];
        _cursorTrackingArea = nil;
    }
    NSTrackingAreaOptions options = NSTrackingMouseEnteredAndExited |
                                    NSTrackingCursorUpdate |
                                    NSTrackingActiveAlways |
                                    NSTrackingInVisibleRect;
    _cursorTrackingArea = [[NSTrackingArea alloc] initWithRect:NSZeroRect
                                                       options:options
                                                         owner:self
                                                      userInfo:nil];
    [self addTrackingArea:_cursorTrackingArea];
}

- (void)resetCursorRects {
    [super resetCursorRects];
    [self addCursorRect:self.bounds cursor:NSCursor.arrowCursor];
}

- (void)resetCursorUnlessDragging {
    NSUInteger buttons = NSEvent.pressedMouseButtons;
#ifdef SNP_ENABLE_TEST_SUPPORT
    if (_testPressedButtons) buttons = _testPressedButtons.unsignedIntegerValue;
#endif
    if (buttons == 0) [NSCursor.arrowCursor set];
}

- (void)mouseEntered:(NSEvent *)event {
    [self resetCursorUnlessDragging];
}

- (void)cursorUpdate:(NSEvent *)event {
    [self resetCursorUnlessDragging];
}

- (void)mouseDown:(NSEvent *)event {
    // Absorb clicks on secondary dimmed displays and keep keyboard focus on the editor panel.
    [self.controller focusPrimaryPanel];
}

- (void)rightMouseDown:(NSEvent *)event {
    [self.controller cancel];
}

- (void)keyDown:(NSEvent *)event {
    if ([self.controller handleKeyEvent:event]) return;
    [super keyDown:event];
}

- (void)cancelOperation:(id)sender {
    [self.controller cancel];
}
@end

static SNPMarkupController *activeMarkupController;
static uint64_t nextRedactionSessionID = 0;

static NSScreen *SNPMarkupResolveScreenForPanel(NSPanel *panel) {
    if (!panel) return nil;
    if (panel.screen && !CGRectIsEmpty(panel.screen.frame)) return panel.screen;
    CGRect panelFrame = panel.frame;
    if (SNPMarkupRectIsFinite(panelFrame) && !CGRectIsEmpty(panelFrame)) {
        CGPoint center = CGPointMake(CGRectGetMidX(panelFrame), CGRectGetMidY(panelFrame));
        for (NSScreen *candidate in NSScreen.screens) {
            if (CGRectContainsPoint(candidate.frame, center)) return candidate;
        }
        for (NSScreen *candidate in NSScreen.screens) {
            if (CGRectIntersectsRect(candidate.frame, panelFrame)) return candidate;
        }
    }
    return NSScreen.mainScreen ?: NSScreen.screens.firstObject;
}

typedef NS_ENUM(NSInteger, SNPMarkupKeyAction) {
    SNPMarkupKeyPassThrough = 0,
    SNPMarkupKeyConfirmScreenshot,
    SNPMarkupKeyCancelScreenshot,
    SNPMarkupKeyUndoMarkup,
    SNPMarkupKeyDeleteSelectedRedaction,
    SNPMarkupKeyDeleteSelectedText,
    SNPMarkupKeyCommitText,
    SNPMarkupKeyCancelText,
    SNPMarkupKeyCloseFontPicker,
    SNPMarkupKeyFontPickerMoveUp,
    SNPMarkupKeyFontPickerMoveDown,
    SNPMarkupKeyFontPickerConfirm,
    SNPMarkupKeyCloseSizePopup,
    SNPMarkupKeySizePopupMoveUp,
    SNPMarkupKeySizePopupMoveDown,
    SNPMarkupKeySizePopupConfirm,
    SNPMarkupKeyTranslateScreenshot,
};

static BOOL SNPMarkupKeyMatchesCommand(unsigned short keyCode,
                                       NSEventModifierFlags modifiers,
                                       NSString *charsLower,
                                       NSString *targetChar,
                                       unsigned short targetKeyCode) {
    NSEventModifierFlags relevant = modifiers &
        (NSEventModifierFlagCommand | NSEventModifierFlagOption | NSEventModifierFlagControl | NSEventModifierFlagShift);
    if (relevant != NSEventModifierFlagCommand) return NO;
    if ([charsLower isEqualToString:targetChar]) return YES;
    return keyCode == targetKeyCode && (charsLower.length == 0 || [charsLower characterAtIndex:0] > 127);
}

static SNPMarkupKeyAction SNPMarkupResolveKeyAction(unsigned short keyCode,
                                                    NSEventModifierFlags modifiers,
                                                    NSString *charsLower,
                                                    BOOL editingText,
                                                    BOOL textHasMarkedText,
                                                    BOOL fontPickerOpen,
                                                    BOOL fontSearchHasMarkedText,
                                                    BOOL sizePopupOpen,
                                                    BOOL hasSelectedText,
                                                    BOOL redactActiveWithSelection) {
    if (fontPickerOpen) {
        if (fontSearchHasMarkedText) return SNPMarkupKeyPassThrough;
        if (keyCode == kVK_Escape) return SNPMarkupKeyCloseFontPicker;
        if (keyCode == kVK_UpArrow) return SNPMarkupKeyFontPickerMoveUp;
        if (keyCode == kVK_DownArrow) return SNPMarkupKeyFontPickerMoveDown;
        if (keyCode == kVK_Return || keyCode == kVK_ANSI_KeypadEnter) return SNPMarkupKeyFontPickerConfirm;
        return SNPMarkupKeyPassThrough;
    }

    if (sizePopupOpen) {
        if (keyCode == kVK_Escape) return SNPMarkupKeyCloseSizePopup;
        if (keyCode == kVK_UpArrow) return SNPMarkupKeySizePopupMoveUp;
        if (keyCode == kVK_DownArrow) return SNPMarkupKeySizePopupMoveDown;
        if (keyCode == kVK_Return || keyCode == kVK_ANSI_KeypadEnter) return SNPMarkupKeySizePopupConfirm;
        return SNPMarkupKeyPassThrough;
    }

    if (editingText) {
        if (textHasMarkedText) return SNPMarkupKeyPassThrough;
        if (keyCode == kVK_Escape) return SNPMarkupKeyCancelText;
        if (keyCode == kVK_Return || keyCode == kVK_ANSI_KeypadEnter) {
            if ((modifiers & (NSEventModifierFlagShift | NSEventModifierFlagOption)) != 0) {
                return SNPMarkupKeyPassThrough;
            }
            if ((modifiers & NSEventModifierFlagControl) == 0) {
                return SNPMarkupKeyCommitText;
            }
        }
        return SNPMarkupKeyPassThrough;
    }

    if (keyCode == kVK_Escape) {
        return SNPMarkupKeyCancelScreenshot;
    }
    if (keyCode == kVK_Delete || keyCode == kVK_ForwardDelete) {
        NSEventModifierFlags blocked = modifiers &
            (NSEventModifierFlagCommand | NSEventModifierFlagOption | NSEventModifierFlagControl);
        if (blocked == 0) {
            if (hasSelectedText) return SNPMarkupKeyDeleteSelectedText;
            if (redactActiveWithSelection) return SNPMarkupKeyDeleteSelectedRedaction;
        }
    }
    if (SNPMarkupKeyMatchesCommand(keyCode, modifiers, charsLower, @"z", kVK_ANSI_Z)) {
        return SNPMarkupKeyUndoMarkup;
    }
    if (SNPMarkupKeyMatchesCommand(keyCode, modifiers, charsLower, @"c", kVK_ANSI_C)) {
        return SNPMarkupKeyConfirmScreenshot;
    }
    if (SNPMarkupKeyMatchesCommand(keyCode, modifiers, charsLower, @"t", kVK_ANSI_T)) {
        return SNPMarkupKeyTranslateScreenshot;
    }
    if (keyCode == kVK_Return || keyCode == kVK_ANSI_KeypadEnter) {
        NSEventModifierFlags blocked = modifiers &
            (NSEventModifierFlagCommand | NSEventModifierFlagOption | NSEventModifierFlagControl);
        if (blocked == 0) {
            return SNPMarkupKeyConfirmScreenshot;
        }
    }
    return SNPMarkupKeyPassThrough;
}

@implementation SNPMarkupController {
    NSPanel *_selectionPanel;
    NSArray<NSPanel *> *_otherPanels;
    CGRect _selectionFrame;
    NSDictionary<NSNumber *, id> *_frozenPanelImages;
    CGSize _regionPixelScale;
    CGRect _regionPixels;
    BOOL _regionDragging;
    SNPMarkupResizeEdges _regionDragEdges;
    CGImageRef _image;
    SNPMarkupCompletion _completion;
    BOOL _finished;
    SNPMarkupAction _pendingAction;
    NSArray<SNPMarkupOutline *> *_pendingOutlines;
    NSArray<SNPRedactionMark *> *_pendingRedactions;
    NSArray<SNPMarkupTextAnnotation *> *_pendingTextAnnotations;

    SNPMarkupSavedPanel *_savedSelectionPanel;
    NSMutableArray<SNPMarkupSavedPanel *> *_savedOtherPanels;
    SNPMarkupBackdropView *_backdropView;
    SNPMarkupCanvasView *_canvasView;
    SNPSelectionSizeBadgeView *_sizeBadgeView;
    BOOL _sizeBadgeInsideSelection;
    SNPMarkupToolbarView *_toolbarView;
    SNPMarkupStyleStripView *_styleStripView;
    SNPMarkupRedactionStripView *_redactionStripView;
    SNPMarkupTextStyleStripView *_textStyleStripView;
    SNPMarkupFontSizePopupView *_fontSizePopupView;
    SNPMarkupFontPickerView *_fontPickerView;
    SNPMarkupTooltipView *_tooltipView;
    __weak SNPMarkupIconButton *_tooltipButton;
    NSTimer *_tooltipDelay;
    __weak CALayer *_departingStrip;
    __weak NSView *_departingSource;
    CGRect _imageRect;
    id _keyMonitor;
    id _accessibilityObserver;

    uint64_t _redactionSessionID;
    BOOL _redactionRequested;
    BOOL _redactionStarted;
    BOOL _localScanning;
    BOOL _cloudScanning;
    BOOL _localFailed;
    BOOL _cloudFailed;
}

- (instancetype)initWithSelectionPanel:(NSPanel *)selectionPanel
                           otherPanels:(NSArray<NSPanel *> *)otherPanels
                        selectionFrame:(CGRect)selectionFrame
                     frozenPanelImages:(NSDictionary<NSNumber *, id> *)frozenPanelImages
                            completion:(SNPMarkupCompletion)completion {
    self = [super init];
    if (!self) return nil;
    _selectionPanel = selectionPanel;
    _otherPanels = [otherPanels copy] ?: @[];
    _selectionFrame = selectionFrame;
    _frozenPanelImages = [frozenPanelImages copy];
    _completion = [completion copy];
    _savedOtherPanels = [NSMutableArray array];
    return self;
}

- (void)dealloc {
    if (_redactionSessionID != 0) {
        SNPCancelRedactionScan(_redactionSessionID);
        _redactionSessionID = 0;
    }
    [_tooltipDelay invalidate];
    if (_keyMonitor) {
        [NSEvent removeMonitor:_keyMonitor];
        _keyMonitor = nil;
    }
    if (_accessibilityObserver) {
        [NSWorkspace.sharedWorkspace.notificationCenter removeObserver:_accessibilityObserver];
        _accessibilityObserver = nil;
    }
    if (_image) {
        CGImageRelease(_image);
        _image = NULL;
    }
}

- (CGFloat)backingScale {
    if (_selectionPanel.backingScaleFactor > 0.0) return _selectionPanel.backingScaleFactor;
    NSScreen *screen = SNPMarkupResolveScreenForPanel(_selectionPanel);
    if (screen.backingScaleFactor > 0.0) return screen.backingScaleFactor;
    return 1.0;
}

- (BOOL)isAttachedPanel:(NSWindow *)window {
    if (!window || _finished) return NO;
    if (window == _selectionPanel) return YES;
    for (SNPMarkupSavedPanel *saved in _savedOtherPanels) {
        if (window == saved.panel) return YES;
    }
    return NO;
}

- (SNPMarkupSavedPanel *)captureStateForPanel:(NSPanel *)panel {
    SNPMarkupSavedPanel *saved = [[SNPMarkupSavedPanel alloc] init];
    saved.panel = panel;
    saved.previousContentView = panel.contentView;
    saved.previousInitialFirstResponder = panel.initialFirstResponder;
    return saved;
}

- (void)show {
    CGRect panelFrame = _selectionPanel.frame;
    NSRect localBounds = NSMakeRect(0.0, 0.0, CGRectGetWidth(panelFrame), CGRectGetHeight(panelFrame));
    CGFloat scale = [self backingScale];
    _imageRect = SNPMarkupComputeImageRect(panelFrame, scale, _selectionFrame, NULL);
    id frozenImage = _frozenPanelImages[@(_selectionPanel.windowNumber)];
    CGImageRef regionSource = (__bridge CGImageRef)frozenImage;
    if (regionSource) {
        _regionPixelScale = CGSizeMake(CGImageGetWidth(regionSource) / NSWidth(localBounds),
                                       CGImageGetHeight(regionSource) / NSHeight(localBounds));
        _regionPixels = [self regionPixelsForRect:_imageRect];
    }

    _savedSelectionPanel = [self captureStateForPanel:_selectionPanel];

    NSMutableSet<NSPanel *> *seen = [NSMutableSet setWithObject:_selectionPanel];
    for (NSPanel *other in _otherPanels) {
        if (![other isKindOfClass:[NSPanel class]] || [seen containsObject:other]) continue;
        [seen addObject:other];
        [_savedOtherPanels addObject:[self captureStateForPanel:other]];
    }

    SNPMarkupRootView *rootView = [[SNPMarkupRootView alloc] initWithFrame:localBounds];

    _backdropView = [[SNPMarkupBackdropView alloc] initWithFrame:localBounds];
    _backdropView.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    [rootView addSubview:_backdropView];

    _canvasView = [[SNPMarkupCanvasView alloc] initWithFrame:localBounds];
    _canvasView.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    _canvasView.controller = self;
    _canvasView.imageRect = _imageRect;
    [rootView addSubview:_canvasView];

    _sizeBadgeView = [[SNPSelectionSizeBadgeView alloc] initWithFrame:NSZeroRect];
    _sizeBadgeView.hidden = YES;
    [rootView addSubview:_sizeBadgeView];

    _toolbarView = [[SNPMarkupToolbarView alloc] initWithFrame:NSZeroRect showsScrollButton:regionSource != NULL];
    __weak typeof(self) weakSelf = self;
    _toolbarView.onRightClick = ^{
        __strong typeof(weakSelf) strongSelf = weakSelf;
        [strongSelf cancel];
    };
    _toolbarView.onHoverChange = ^(SNPMarkupIconButton *button, BOOL hovering) {
        [weakSelf trackTooltipForButton:button hovering:hovering];
    };
    _toolbarView.lineButton.target = self;
    _toolbarView.lineButton.action = @selector(toggleLineTool:);
    _toolbarView.penButton.target = self;
    _toolbarView.penButton.action = @selector(togglePenTool:);
    _toolbarView.rectangleButton.target = self;
    _toolbarView.rectangleButton.action = @selector(toggleRectangleTool:);
    _toolbarView.circleButton.target = self;
    _toolbarView.circleButton.action = @selector(toggleCircleTool:);
    _toolbarView.redactButton.target = self;
    _toolbarView.redactButton.action = @selector(toggleRedactTool:);
    _toolbarView.textButton.target = self;
    _toolbarView.textButton.action = @selector(toggleTextTool:);
    _toolbarView.undoButton.target = self;
    _toolbarView.undoButton.action = @selector(undoMarkupAction:);
    _toolbarView.recognizeTextButton.target = self;
    _toolbarView.recognizeTextButton.action = @selector(recognizeTextAction:);
    _toolbarView.translateButton.target = self;
    _toolbarView.translateButton.action = @selector(translateTextAction:);
    _toolbarView.scrollButton.target = self;
    _toolbarView.scrollButton.action = @selector(scrollCaptureAction:);
    _toolbarView.cancelButton.target = self;
    _toolbarView.cancelButton.action = @selector(cancelAction:);
    _toolbarView.confirmButton.target = self;
    _toolbarView.confirmButton.action = @selector(confirmAction:);
    // Keep the toolbar as a sibling above the canvas so canvas accessibility never hides toolbar buttons.
    [_toolbarView setFrameSize:_toolbarView.fittingSize];
    [rootView addSubview:_toolbarView];

    _styleStripView = [[SNPMarkupStyleStripView alloc] initWithFrame:NSZeroRect];
    _styleStripView.hidden = YES;
    _styleStripView.onRightClick = ^{
        __strong typeof(weakSelf) strongSelf = weakSelf;
        [strongSelf cancel];
    };
    _styleStripView.onHoverChange = ^(SNPMarkupIconButton *button, BOOL hovering) {
        [weakSelf trackTooltipForButton:button hovering:hovering];
    };
    _styleStripView.onSelectLineType = ^(SNPMarkupShape type) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || strongSelf->_finished || strongSelf->_canvasView.activeTool != SNPMarkupToolLine) return;
        strongSelf->_canvasView.lineType = type;
        [NSUserDefaults.standardUserDefaults setInteger:type forKey:SNPLineTypeKey];
        [strongSelf markupStateDidChange];
    };
    _styleStripView.onSelectStrokeWidth = ^(CGFloat width) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || strongSelf->_finished) return;
        strongSelf->_canvasView.strokeWidth = width;
        [strongSelf saveActiveToolStyle];
        [strongSelf refreshPendingPayload];
    };
    _styleStripView.onSelectColorRGB = ^(uint32_t rgb) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || strongSelf->_finished) return;
        strongSelf->_canvasView.strokeColorRGB = rgb;
        [strongSelf saveActiveToolStyle];
        [strongSelf refreshPendingPayload];
    };
    [_styleStripView setFrameSize:_styleStripView.fittingSize];
    [rootView addSubview:_styleStripView];

    _redactionStripView = [[SNPMarkupRedactionStripView alloc] initWithFrame:NSZeroRect];
    _redactionStripView.hidden = YES;
    _redactionStripView.onRightClick = ^{
        __strong typeof(weakSelf) strongSelf = weakSelf;
        [strongSelf cancel];
    };
    _redactionStripView.onHoverChange = ^(SNPMarkupIconButton *button, BOOL hovering) {
        [weakSelf trackTooltipForButton:button hovering:hovering];
    };
    _redactionStripView.onSelectStyle = ^(SNPRedactionStyle style) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || strongSelf->_finished) return;
        [strongSelf->_canvasView applyRedactionStyleChoice:style];
        [strongSelf refreshPendingPayload];
    };
    _redactionStripView.onToggleAuto = ^{
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || strongSelf->_finished) return;
        [strongSelf->_canvasView toggleAutoRedactions];
    };
    _redactionStripView.onRemoveSelected = ^{
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || strongSelf->_finished) return;
        BOOL stripWasFocused = [strongSelf->_selectionPanel.firstResponder isKindOfClass:[NSView class]] &&
                               [(NSView *)strongSelf->_selectionPanel.firstResponder isDescendantOf:strongSelf->_redactionStripView];
        [strongSelf->_canvasView deleteSelectedRedaction];
        [strongSelf refreshPendingPayload];
        if (stripWasFocused) {
            [strongSelf->_selectionPanel makeFirstResponder:strongSelf->_canvasView];
        }
    };
    [_redactionStripView setFrameSize:_redactionStripView.fittingSize];
    [rootView addSubview:_redactionStripView];

    _textStyleStripView = [[SNPMarkupTextStyleStripView alloc] initWithFrame:NSZeroRect];
    _textStyleStripView.hidden = YES;
    _textStyleStripView.onRightClick = ^{
        __strong typeof(weakSelf) strongSelf = weakSelf;
        [strongSelf cancel];
    };
    _textStyleStripView.onHoverChange = ^(SNPMarkupIconButton *button, BOOL hovering) {
        [weakSelf trackTooltipForButton:button hovering:hovering];
    };
    _textStyleStripView.onToggleFontPicker = ^{
        __strong typeof(weakSelf) strongSelf = weakSelf;
        [strongSelf toggleFontPicker];
    };
    _textStyleStripView.onToggleFontSizePopup = ^{
        __strong typeof(weakSelf) strongSelf = weakSelf;
        [strongSelf toggleFontSizePopup];
    };
    _textStyleStripView.onSelectColorRGB = ^(uint32_t rgb) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || strongSelf->_finished) return;
        [strongSelf closeTextPopups];
        [strongSelf->_canvasView applyTextColorChoice:rgb];
        [strongSelf refreshTextStyleStrip];
        [strongSelf refreshPendingPayload];
    };
    [_textStyleStripView setFrameSize:_textStyleStripView.fittingSize];
    [rootView addSubview:_textStyleStripView];

    _fontSizePopupView = [[SNPMarkupFontSizePopupView alloc] initWithFrame:NSZeroRect];
    _fontSizePopupView.hidden = YES;
    _fontSizePopupView.onSelectSize = ^(CGFloat size) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || strongSelf->_finished) return;
        [strongSelf->_canvasView applyTextFontSizeChoice:size];
        [strongSelf closeTextPopups];
        [strongSelf refreshTextStyleStrip];
        [strongSelf refreshPendingPayload];
    };
    [rootView addSubview:_fontSizePopupView];

    _fontPickerView = [[SNPMarkupFontPickerView alloc] initWithFrame:NSZeroRect];
    _fontPickerView.hidden = YES;
    _fontPickerView.onSelectFontFamily = ^(NSString *familyName) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || strongSelf->_finished) return;
        [strongSelf->_canvasView applyTextFontFamilyChoice:familyName];
        [strongSelf closeTextPopups];
        [strongSelf refreshTextStyleStrip];
        [strongSelf refreshPendingPayload];
    };
    [rootView addSubview:_fontPickerView];

    [CATransaction begin];
    [CATransaction setDisableActions:YES];

    // Swap content views in-place without ordering out or replacing the shared panels.
    _selectionPanel.contentView = rootView;
    _selectionPanel.initialFirstResponder = _canvasView;
    [_backdropView setFrozenImage:frozenImage];
    [_backdropView configureWithImage:NULL
                    imageRectInParent:_imageRect
                           parentView:_canvasView
                                scale:scale];
    [_sizeBadgeView refreshAppearance];
    [_toolbarView refreshAppearance];
    [_styleStripView refreshAppearance];
    [_redactionStripView refreshAppearance];
    [_textStyleStripView refreshAppearance];
    [_fontSizePopupView refreshAppearance];
    [_fontPickerView refreshAppearance];
    [self layoutToolbarAndKeyLoop];
    CGFloat dy = CGRectGetMidY(_toolbarView.frame) < CGRectGetMidY(_imageRect) ? 9 : -9;
    if (!_toolbarView.layer.superlayer.geometryFlipped) dy = -dy;
    SNPAppear(_toolbarView.layer, @"motion.toolbar", CGPointMake(0, dy), SNPToolbarEnter);
    SNPAppear(_sizeBadgeView.layer, @"motion.selection", CGPointZero, SNPSelectionEnter);

    for (SNPMarkupSavedPanel *saved in _savedOtherPanels) {
        CGRect otherFrame = saved.panel.frame;
        SNPMarkupDimView *dimView = [[SNPMarkupDimView alloc]
            initWithFrame:NSMakeRect(0.0, 0.0, CGRectGetWidth(otherFrame), CGRectGetHeight(otherFrame))
            frozenImage:_frozenPanelImages[@(saved.panel.windowNumber)]];
        dimView.controller = self;
        saved.panel.contentView = dimView;
        saved.panel.initialFirstResponder = dimView;
        [saved.panel invalidateCursorRectsForView:dimView];
    }

    [CATransaction commit];

    _keyMonitor = [NSEvent addLocalMonitorForEventsMatchingMask:NSEventMaskKeyDown
                                                        handler:^NSEvent *(NSEvent *event) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || strongSelf->_finished) return event;
        NSWindow *targetWindow = event.window ?: NSApp.keyWindow;
        if (![strongSelf isAttachedPanel:targetWindow]) return event;
        if ([strongSelf handleKeyEvent:event]) return nil;
        return event;
    }];

    _accessibilityObserver = [NSWorkspace.sharedWorkspace.notificationCenter
        addObserverForName:NSWorkspaceAccessibilityDisplayOptionsDidChangeNotification
                    object:nil
                     queue:NSOperationQueue.mainQueue
                usingBlock:^(NSNotification *note) {
        (void)note;
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || strongSelf->_finished) return;
        if (SNPReducedMotion()) SNPStopMotion(strongSelf->_toolbarView.superview.layer);
        [strongSelf->_backdropView refreshAppearance];
        [strongSelf->_sizeBadgeView refreshAppearance];
        [strongSelf->_toolbarView refreshAppearance];
        [strongSelf->_styleStripView refreshAppearance];
        [strongSelf->_redactionStripView refreshAppearance];
        [strongSelf->_textStyleStripView refreshAppearance];
        [strongSelf->_fontSizePopupView refreshAppearance];
        [strongSelf->_fontPickerView refreshAppearance];
        [strongSelf->_tooltipView refreshAppearance];
        CGRect sb = CGRectZero, vf = CGRectZero;
        [strongSelf computeScreenBounds:&sb visibleFlipped:&vf];
        [strongSelf layoutSizeBadgeWithScreenBounds:sb visibleFlipped:vf];
        strongSelf->_canvasView.needsDisplay = YES;
    }];

    for (SNPMarkupSavedPanel *saved in _savedOtherPanels) {
        if (!saved.panel.isVisible) {
            [saved.panel orderFrontRegardless];
        }
    }
    if (!_selectionPanel.isVisible) {
        [_selectionPanel orderFrontRegardless];
    }
    [_selectionPanel makeKeyWindow];
    [_selectionPanel makeFirstResponder:_canvasView];
    [_selectionPanel invalidateCursorRectsForView:_canvasView];
    [_selectionPanel invalidateCursorRectsForView:_toolbarView];
    [NSCursor.arrowCursor set];
}

- (void)startRedactionScanIfNeeded {
    if (_finished || _regionDragging || _redactionStarted || !_redactionRequested || !_image) return;
    _redactionStarted = YES;
    _redactionSessionID = ++nextRedactionSessionID;
    _localScanning = YES;
    _localFailed = NO;
    _cloudFailed = NO;
    BOOL cloudStarted = SNPStartRedactionScan(_redactionSessionID, (uintptr_t)_image) ? YES : NO;
    _cloudScanning = cloudStarted;
    [self refreshRedactionStrip];
}

- (void)receiveRedactionResultsForSession:(uint64_t)sessionID
                                   source:(SNPRedactionScanSource)source
                                    rects:(NSArray<NSValue *> *)rects
                                   failed:(BOOL)failed {
    if (_finished || sessionID == 0 || sessionID != _redactionSessionID) return;
    if (source == SNPRedactionScanSourceLocal) {
        _localScanning = NO;
        if (failed) _localFailed = YES;
    } else {
        _cloudScanning = NO;
        if (failed) _cloudFailed = YES;
    }
    if (!failed && rects.count > 0) {
        [_canvasView applyAutoRedactions:rects fromSource:source];
    }
    [self refreshRedactionStrip];
}

- (BOOL)canAdjustRegion {
    return _image && _regionPixelScale.width > 0 && !_finished && _pendingAction == SNPMarkupActionCancel &&
           _canvasView.activeTool == SNPMarkupToolNone && !_canvasView.hasVisibleMarkup && !_canvasView.isEditingText;
}

- (CGRect)regionPixelsForRect:(CGRect)rect {
    return CGRectMake(round(rect.origin.x * _regionPixelScale.width), round(rect.origin.y * _regionPixelScale.height),
                      round(rect.size.width * _regionPixelScale.width), round(rect.size.height * _regionPixelScale.height));
}

- (void)updateRegionHoverEdges:(SNPMarkupResizeEdges)edges {
    if (_finished || !_backdropView || _regionDragging) return;
    BOOL canAdjust = [self canAdjustRegion];
    [_backdropView setRegionHandlesVisible:canAdjust
                          highlightedEdges:(canAdjust ? edges : SNPMarkupResizeNone)
                                  dragging:NO];
}

- (void)syncRegionHandles {
    if (_finished || !_backdropView) return;
    BOOL canAdjust = [self canAdjustRegion];
    BOOL largeEnough = _regionPixels.size.width >= 64 && _regionPixels.size.height >= 64;
    _toolbarView.scrollButton.enabled = canAdjust && !_regionDragging && largeEnough;
    _toolbarView.scrollButton.hint = !largeEnough ? SNPMarkupLocalized(@"Select a larger area to scroll") :
        !canAdjust ? SNPMarkupLocalized(@"Start scrolling before adding markup") :
        SNPMarkupLocalized(@"Scrolling Screenshot");
    if (!canAdjust) {
        [_canvasView clearRegionHover];
        [_backdropView setRegionHandlesVisible:NO
                              highlightedEdges:SNPMarkupResizeNone
                                      dragging:NO];
        return;
    }
    if (_regionDragging) {
        [_backdropView setRegionHandlesVisible:YES
                              highlightedEdges:_regionDragEdges
                                      dragging:YES];
        return;
    }
    SNPMarkupResizeEdges hoverEdges = [_canvasView refreshRegionHover];
    [_backdropView setRegionHandlesVisible:YES
                          highlightedEdges:hoverEdges
                                  dragging:NO];
}

static CGFloat SNPResizeRegionAxis(CGFloat anchor, CGFloat requested, CGFloat limit, CGFloat minimum,
                                   CGFloat *origin, CGFloat *extent) {
    CGFloat moving = MAX(0, MIN(limit, requested));
    *extent = MAX(minimum, fabs(moving - anchor));
    // Center the minimum span around the crossing so the selection never disappears or jumps.
    *origin = MAX(0, MIN(limit - *extent, round((moving + anchor - *extent) * 0.5)));
    return moving - anchor;
}

- (BOOL)dragRegionByOffset:(CGPoint)offset edges:(SNPMarkupResizeEdges)edges
               activeEdges:(SNPMarkupResizeEdges *)activeEdges {
    if (![self canAdjustRegion]) return NO;
    if (!_regionDragging && hypot(offset.x, offset.y) < SNPMarkupMinDragPoints) return NO;

    CGImageRef source = (__bridge CGImageRef)_frozenPanelImages[@(_selectionPanel.windowNumber)];
    CGFloat displayWidth = CGImageGetWidth(source), displayHeight = CGImageGetHeight(source);
    CGFloat dx = round(offset.x * _regionPixelScale.width), dy = round(offset.y * _regionPixelScale.height);
    CGRect pixels = _regionPixels;
    SNPMarkupResizeEdges resolvedEdges = SNPMarkupResizeNone;
    if (edges == SNPMarkupResizeNone) {
        pixels.origin.x = MAX(0, MIN(displayWidth - pixels.size.width, pixels.origin.x + dx));
        pixels.origin.y = MAX(0, MIN(displayHeight - pixels.size.height, pixels.origin.y + dy));
    } else {
        // Offsets stay relative to the original drag. The opposite edge remains the anchor after a crossing.
        SNPMarkupResizeEdges previous = _regionDragging ? _regionDragEdges : edges;
        SNPMarkupResizeEdges horizontal = SNPMarkupResizeLeft | SNPMarkupResizeRight;
        SNPMarkupResizeEdges vertical = SNPMarkupResizeTop | SNPMarkupResizeBottom;
        if (edges & horizontal) {
            BOOL fromLeft = (edges & SNPMarkupResizeLeft) != 0;
            CGFloat left = CGRectGetMinX(pixels), right = CGRectGetMaxX(pixels);
            CGFloat minimum = MIN(pixels.size.width, ceil(SNPMarkupMinDragPoints * _regionPixelScale.width));
            CGFloat side = SNPResizeRegionAxis(fromLeft ? right : left, (fromLeft ? left : right) + dx,
                                               displayWidth, minimum, &pixels.origin.x, &pixels.size.width);
            resolvedEdges |= side == 0 ? (previous & horizontal) : (side < 0 ? SNPMarkupResizeLeft : SNPMarkupResizeRight);
        }
        if (edges & vertical) {
            BOOL fromTop = (edges & SNPMarkupResizeTop) != 0;
            CGFloat top = CGRectGetMinY(pixels), bottom = CGRectGetMaxY(pixels);
            CGFloat minimum = MIN(pixels.size.height, ceil(SNPMarkupMinDragPoints * _regionPixelScale.height));
            CGFloat side = SNPResizeRegionAxis(fromTop ? bottom : top, (fromTop ? top : bottom) + dy,
                                               displayHeight, minimum, &pixels.origin.y, &pixels.size.height);
            resolvedEdges |= side == 0 ? (previous & vertical) : (side < 0 ? SNPMarkupResizeTop : SNPMarkupResizeBottom);
        }
    }
    *activeEdges = resolvedEdges;
    if (CGRectEqualToRect(pixels, [self regionPixelsForRect:_imageRect])) {
        if (_regionDragging && _regionDragEdges != resolvedEdges) {
            _regionDragEdges = resolvedEdges;
            [self syncRegionHandles];
        }
        return _regionDragging;
    }

    _regionDragEdges = resolvedEdges;
    if (!_regionDragging) {
        _regionDragging = YES;
        [_toolbarView.layer removeAnimationForKey:@"motion.toolbar"];
        [_sizeBadgeView.layer removeAnimationForKey:@"motion.selection"];
        [_canvasView stopWipeAnimation];
        [self hideTooltip];
        // The old scan cannot apply marks while the preview shows a different crop.
        [self cancelRedactionSession];
        _redactionStarted = NO;
    }
    CGRect rect = CGRectMake(pixels.origin.x / _regionPixelScale.width, pixels.origin.y / _regionPixelScale.height,
                             pixels.size.width / _regionPixelScale.width, pixels.size.height / _regionPixelScale.height);
    _imageRect = rect;

    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    _canvasView.imageRect = rect;
    [_backdropView configureWithImage:NULL imageRectInParent:rect parentView:_canvasView scale:[self backingScale]];
    [_backdropView setRegionHandlesVisible:YES highlightedEdges:_regionDragEdges dragging:YES];
    [self layoutToolbarAndKeyLoop];
    [CATransaction commit];
    return YES;
}

- (void)commitRegionDrag {
    if (!_regionDragging) return;
    CGRect pixels = [self regionPixelsForRect:_imageRect];
    if (!CGRectEqualToRect(pixels, _regionPixels)) {
        CGImageRef source = (__bridge CGImageRef)_frozenPanelImages[@(_selectionPanel.windowNumber)];
        CGImageRef crop = SNPCopyDetachedRegionImage(source, pixels);
        if (!crop) {
            [self cancel];
            return;
        }
        _regionPixels = pixels;
        [_canvasView resetHistoryForChangedRegion];
        [self setImage:crop];
        CGImageRelease(crop);
        [self markupStateDidChange];
    }
    _regionDragging = NO;
    _regionDragEdges = SNPMarkupResizeNone;
}

- (void)endRegionDrag {
    if (!_regionDragging) return;
    [self commitRegionDrag];
    [self syncRegionHandles];
    [self startRedactionScanIfNeeded];
}

- (void)setImage:(CGImageRef)image {
    if (_finished || !image || CGImageGetWidth(image) == 0 || CGImageGetHeight(image) == 0) {
        return;
    }
    CGImageRef retained = CGImageRetain(image);
    if (_image) CGImageRelease(_image);
    _image = retained;

    if (_pendingAction != SNPMarkupActionCancel) {
        [self finishWithAction:_pendingAction
                      outlines:_pendingOutlines ?: @[]
                    redactions:_pendingRedactions ?: @[]
               textAnnotations:_pendingTextAnnotations ?: @[]];
        return;
    }

    CGRect panelFrame = _selectionPanel.frame;
    CGFloat scale = [self backingScale];
    CGRect nextImageRect = _regionPixelScale.width > 0 ? _imageRect :
        SNPMarkupComputeImageRect(panelFrame, scale, _selectionFrame, _image);
    BOOL rectChanged = !CGRectEqualToRect(nextImageRect, _imageRect);

    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    if (rectChanged) {
        _imageRect = nextImageRect;
        _canvasView.imageRect = _imageRect;
    }
    [_canvasView setSourceImage:_image];
    [_backdropView configureWithImage:_image
                    imageRectInParent:_imageRect
                           parentView:_canvasView
                                scale:scale];
    if (rectChanged) {
        [self layoutToolbarAndKeyLoop];
    } else {
        CGRect sb = CGRectZero, vf = CGRectZero;
        [self computeScreenBounds:&sb visibleFlipped:&vf];
        [self layoutSizeBadgeWithScreenBounds:sb visibleFlipped:vf];
    }
    [self syncRegionHandles];
    [CATransaction commit];

    if (_regionPixelScale.width > 0) [_selectionPanel invalidateCursorRectsForView:_canvasView];
    if (_redactionRequested && !_redactionStarted) {
        [self startRedactionScanIfNeeded];
    }
}

- (SNPMarkupIconButton *)activeToolButton {
    if (_canvasView.activeTool == SNPMarkupToolLine) return _toolbarView.lineButton;
    if (_canvasView.activeTool == SNPMarkupToolPen) return _toolbarView.penButton;
    if (_canvasView.activeTool == SNPMarkupToolCircle) return _toolbarView.circleButton;
    if (_canvasView.activeTool == SNPMarkupToolRectangle) return _toolbarView.rectangleButton;
    if (_canvasView.activeTool == SNPMarkupToolRedact) return _toolbarView.redactButton;
    if (_canvasView.activeTool == SNPMarkupToolText) return _toolbarView.textButton;
    return nil;
}

- (SNPMarkupFloatingSurfaceView *)activeSecondaryStrip {
    if (_canvasView.activeTool == SNPMarkupToolRedact) return _redactionStripView;
    if (_textStyleStripView && !_textStyleStripView.hidden) return _textStyleStripView;
    if (SNPMarkupStyleKey(_canvasView.activeTool) != nil) {
        return _styleStripView;
    }
    return nil;
}

- (void)updateKeyLoop {
    NSMutableArray<NSView *> *loop = [NSMutableArray array];
    BOOL styleVisible = (_styleStripView && !_styleStripView.hidden);
    BOOL redactVisible = (_redactionStripView && !_redactionStripView.hidden);
    BOOL textStyleVisible = (_textStyleStripView && !_textStyleStripView.hidden);
    [loop addObject:_canvasView];
    [loop addObject:_toolbarView.rectangleButton];
    if (styleVisible && _canvasView.activeTool == SNPMarkupToolRectangle) {
        [loop addObjectsFromArray:[_styleStripView focusableControls]];
    }
    [loop addObject:_toolbarView.circleButton];
    if (styleVisible && _canvasView.activeTool == SNPMarkupToolCircle) {
        [loop addObjectsFromArray:[_styleStripView focusableControls]];
    }
    [loop addObject:_toolbarView.lineButton];
    if (styleVisible && _canvasView.activeTool == SNPMarkupToolLine) {
        [loop addObjectsFromArray:[_styleStripView focusableControls]];
    }
    [loop addObject:_toolbarView.penButton];
    if (styleVisible && _canvasView.activeTool == SNPMarkupToolPen) {
        [loop addObjectsFromArray:[_styleStripView focusableControls]];
    }
    [loop addObject:_toolbarView.redactButton];
    if (redactVisible && _canvasView.activeTool == SNPMarkupToolRedact) {
        [loop addObjectsFromArray:[_redactionStripView focusableControls]];
    }
    [loop addObject:_toolbarView.textButton];
    if (textStyleVisible) {
        [loop addObjectsFromArray:[_textStyleStripView focusableControls]];
    }
    if (_canvasView.hasCommittedMarkup) {
        [loop addObject:_toolbarView.undoButton];
    } else {
        _toolbarView.undoButton.nextKeyView = _toolbarView.recognizeTextButton;
    }
    [loop addObject:_toolbarView.recognizeTextButton];
    [loop addObject:_toolbarView.translateButton];
    if (!_toolbarView.scrollButton.hidden) [loop addObject:_toolbarView.scrollButton];
    [loop addObject:_toolbarView.cancelButton];
    [loop addObject:_toolbarView.confirmButton];

    for (NSUInteger i = 0; i < loop.count; i++) {
        loop[i].nextKeyView = loop[(i + 1) % loop.count];
    }
}

- (void)computeScreenBounds:(CGRect *)outScreenBounds visibleFlipped:(CGRect *)outVisibleFlipped {
    CGRect pf = _selectionPanel.frame;
    NSScreen *screen = SNPMarkupResolveScreenForPanel(_selectionPanel);
    CGRect vf = (screen && CGRectIntersectsRect(screen.frame, pf)) ? CGRectIntersection(screen.visibleFrame, pf) : pf;
    if (CGRectIsEmpty(vf)) vf = pf;

    *outVisibleFlipped = CGRectMake(
        CGRectGetMinX(vf) - CGRectGetMinX(pf),
        CGRectGetMaxY(pf) - CGRectGetMaxY(vf),
        CGRectGetWidth(vf),
        CGRectGetHeight(vf)
    );
    *outScreenBounds = CGRectMake(0.0, 0.0, CGRectGetWidth(pf), CGRectGetHeight(pf));
}

- (void)layoutSecondaryStrip:(SNPMarkupFloatingSurfaceView *)strip
                screenBounds:(CGRect)screenBounds
              visibleFlipped:(CGRect)visibleFlipped {
    if (!strip) return;
    NSSize size = strip.fittingSize;
    size.width = ceil(MAX(1.0, size.width));
    size.height = ceil(MAX(1.0, size.height));
    CGFloat screenWidth = CGRectGetWidth(screenBounds);
    CGFloat maxWidth = screenWidth - 2.0 * SNPMarkupScreenMargin;
    if (maxWidth > 1.0 && size.width > maxWidth) {
        size.width = floor(maxWidth);
    } else if (screenWidth > 1.0 && size.width > screenWidth) {
        size.width = floor(screenWidth);
    }

    CGRect anchorFrame = CGRectZero;
    SNPMarkupIconButton *anchorButton = (strip == _textStyleStripView) ? _toolbarView.textButton : [self activeToolButton];
    if (anchorButton && _toolbarView.superview) {
        [_toolbarView layoutSubtreeIfNeeded];
        anchorFrame = [_toolbarView.superview convertRect:anchorButton.bounds fromView:anchorButton];
    }

    CGPoint origin = SNPMarkupComputeStyleStripOrigin(screenBounds, visibleFlipped, _imageRect,
                                                      _toolbarView.frame, anchorFrame, size);
    strip.frame = NSMakeRect(origin.x, origin.y, size.width, size.height);
    [strip layoutSubtreeIfNeeded];
    [_selectionPanel invalidateCursorRectsForView:strip];
}

- (void)currentSizeBadgePixels:(NSInteger *)outWidth height:(NSInteger *)outHeight {
    NSInteger width = 0;
    NSInteger height = 0;
    if (_regionDragging && _regionPixelScale.width > 0.0) {
        CGRect pixels = [self regionPixelsForRect:_imageRect];
        width = (NSInteger)llround(CGRectGetWidth(pixels));
        height = (NSInteger)llround(CGRectGetHeight(pixels));
    } else if (_image != NULL) {
        width = (NSInteger)CGImageGetWidth(_image);
        height = (NSInteger)CGImageGetHeight(_image);
    } else if (_regionPixelScale.width > 0.0) {
        width = (NSInteger)llround(CGRectGetWidth(_regionPixels));
        height = (NSInteger)llround(CGRectGetHeight(_regionPixels));
    } else if (SNPMarkupRectIsFinite(_selectionFrame) && !CGRectIsEmpty(_selectionFrame)) {
        CGFloat scale = [self backingScale];
        width = (NSInteger)ceil(CGRectGetWidth(_selectionFrame) * scale);
        height = (NSInteger)ceil(CGRectGetHeight(_selectionFrame) * scale);
    }
    if (outWidth) *outWidth = width;
    if (outHeight) *outHeight = height;
}

- (void)syncSizeBadgeVisibility {
    if (_finished || !_sizeBadgeView) return;
    BOOL hasSize = (_sizeBadgeView.pixelWidth > 0 && _sizeBadgeView.pixelHeight > 0 &&
                    !CGRectIsEmpty(_sizeBadgeView.frame));
    BOOL hideForMarkup = _sizeBadgeInsideSelection && _canvasView.isInteractingWithMarkup;
    BOOL overlapsPopup = NO;
    if (hasSize) {
        CGRect frame = _sizeBadgeView.frame;
        if (_fontPickerView && !_fontPickerView.hidden && CGRectIntersectsRect(frame, _fontPickerView.frame)) {
            overlapsPopup = YES;
        }
        if (_fontSizePopupView && !_fontSizePopupView.hidden && CGRectIntersectsRect(frame, _fontSizePopupView.frame)) {
            overlapsPopup = YES;
        }
        if (_tooltipView && !_tooltipView.hidden && CGRectIntersectsRect(frame, _tooltipView.frame)) {
            overlapsPopup = YES;
        }
    }
    _sizeBadgeView.hidden = !hasSize || hideForMarkup || overlapsPopup;
}

- (void)layoutSizeBadgeWithScreenBounds:(CGRect)screenBounds visibleFlipped:(CGRect)visibleFlipped {
    if (_finished || !_sizeBadgeView) return;
    NSInteger width = 0, height = 0;
    [self currentSizeBadgePixels:&width height:&height];
    if (width <= 0 || height <= 0 || CGRectIsEmpty(_imageRect)) {
        _sizeBadgeInsideSelection = NO;
        _sizeBadgeView.hidden = YES;
        return;
    }

    NSSize badgeSize = [_sizeBadgeView updatePixelWidth:width height:height];
    CGRect avoidRects[4];
    NSUInteger avoidCount = 0;
    if (_toolbarView && !_toolbarView.hidden && !CGRectIsEmpty(_toolbarView.frame)) {
        avoidRects[avoidCount++] = _toolbarView.frame;
    }
    if (_styleStripView && !_styleStripView.hidden && !CGRectIsEmpty(_styleStripView.frame)) {
        avoidRects[avoidCount++] = _styleStripView.frame;
    }
    if (_redactionStripView && !_redactionStripView.hidden && !CGRectIsEmpty(_redactionStripView.frame)) {
        avoidRects[avoidCount++] = _redactionStripView.frame;
    }
    if (_textStyleStripView && !_textStyleStripView.hidden && !CGRectIsEmpty(_textStyleStripView.frame)) {
        avoidRects[avoidCount++] = _textStyleStripView.frame;
    }

    CGRect badgeFrame = SNPComputeSizeBadgeFrame(screenBounds, visibleFlipped, _imageRect, badgeSize,
                                                 avoidRects, avoidCount, &_sizeBadgeInsideSelection);
    if (CGRectIsEmpty(badgeFrame)) {
        _sizeBadgeInsideSelection = NO;
        _sizeBadgeView.hidden = YES;
        return;
    }
    if (!NSEqualRects(_sizeBadgeView.frame, badgeFrame)) {
        _sizeBadgeView.frame = badgeFrame;
        [_sizeBadgeView layoutSubtreeIfNeeded];
    }
    [self syncSizeBadgeVisibility];
}

- (void)layoutToolbarAndKeyLoop {
    NSSize size = _toolbarView.fittingSize;
    size.width = ceil(MAX(1.0, size.width));
    size.height = ceil(MAX(1.0, size.height));

    CGRect screenBounds = CGRectZero;
    CGRect visibleFlipped = CGRectZero;
    [self computeScreenBounds:&screenBounds visibleFlipped:&visibleFlipped];
    CGPoint origin = SNPMarkupComputeToolbarOrigin(screenBounds, visibleFlipped, _imageRect, size);
    _toolbarView.frame = NSMakeRect(origin.x, origin.y, size.width, size.height);
    [_toolbarView layoutSubtreeIfNeeded];

    [self layoutSecondaryStrip:_styleStripView screenBounds:screenBounds visibleFlipped:visibleFlipped];
    [self layoutSecondaryStrip:_redactionStripView screenBounds:screenBounds visibleFlipped:visibleFlipped];
    [self layoutSecondaryStrip:_textStyleStripView screenBounds:screenBounds visibleFlipped:visibleFlipped];
    [self layoutOpenTextPopupsWithScreenBounds:screenBounds visibleFlipped:visibleFlipped];
    [self layoutSizeBadgeWithScreenBounds:screenBounds visibleFlipped:visibleFlipped];
    [self updateKeyLoop];
    [_selectionPanel invalidateCursorRectsForView:_canvasView];
    [_selectionPanel invalidateCursorRectsForView:_toolbarView];
}

- (void)layoutOpenTextPopupsWithScreenBounds:(CGRect)screenBounds visibleFlipped:(CGRect)visibleFlipped {
    NSView *root = _toolbarView.superview;
    if (!root) return;

    if (_fontPickerView && !_fontPickerView.hidden) {
        [_textStyleStripView layoutSubtreeIfNeeded];
        CGRect familyAnchor = [root convertRect:_textStyleStripView.familyButton.bounds fromView:_textStyleStripView.familyButton];
        CGRect pickerFrame = SNPMarkupComputeFontPickerFrame(screenBounds,
                                                             visibleFlipped,
                                                             _imageRect,
                                                             _textStyleStripView.frame,
                                                             familyAnchor,
                                                             [_fontPickerView preferredPopupSize]);
        _fontPickerView.frame = pickerFrame;
        [_fontPickerView layoutSubtreeIfNeeded];
    }

    if (_fontSizePopupView && !_fontSizePopupView.hidden) {
        [_textStyleStripView layoutSubtreeIfNeeded];
        CGRect sizeAnchor = [root convertRect:_textStyleStripView.sizeButton.bounds fromView:_textStyleStripView.sizeButton];
        CGSize sz = [_fontSizePopupView preferredPopupSize];
        CGRect visible = CGRectIsEmpty(visibleFlipped) ? screenBounds : CGRectIntersection(screenBounds, visibleFlipped);
        if (CGRectIsEmpty(visible)) visible = screenBounds;
        CGFloat minX = CGRectGetMinX(visible) + SNPMarkupScreenMargin;
        CGFloat maxX = MAX(minX, CGRectGetMaxX(visible) - SNPMarkupScreenMargin - sz.width);
        CGFloat minY = CGRectGetMinY(visible) + SNPMarkupScreenMargin;
        CGFloat maxY = MAX(minY, CGRectGetMaxY(visible) - SNPMarkupScreenMargin - sz.height);
        CGFloat x = MAX(minX, MIN(maxX, round(CGRectGetMinX(sizeAnchor))));
        CGFloat belowY = round(CGRectGetMaxY(_textStyleStripView.frame) + SNPMarkupStyleStripGap);
        CGFloat aboveY = round(CGRectGetMinY(_textStyleStripView.frame) - SNPMarkupStyleStripGap - sz.height);
        BOOL stripAboveSelection = (!CGRectIsEmpty(_imageRect) &&
                                    CGRectGetMaxY(_textStyleStripView.frame) <= CGRectGetMinY(_imageRect) + 1.0);
        CGFloat y = belowY;
        if (stripAboveSelection && aboveY >= minY) {
            y = aboveY;
        } else if (belowY + sz.height <= CGRectGetMaxY(visible) - SNPMarkupScreenMargin) {
            y = belowY;
        } else if (aboveY >= minY) {
            y = aboveY;
        } else {
            y = MAX(minY, MIN(maxY, belowY));
        }
        _fontSizePopupView.frame = NSMakeRect(x, y, sz.width, sz.height);
        [_fontSizePopupView layoutSubtreeIfNeeded];
    }
}

- (void)closeTextPopups {
    BOOL pickerWasOpen = (_fontPickerView && !_fontPickerView.hidden);
    BOOL sizeWasOpen = (_fontSizePopupView && !_fontSizePopupView.hidden);
    if (!pickerWasOpen && !sizeWasOpen) return;

    if (!_finished) [self retireStrip:pickerWasOpen ? (NSView *)_fontPickerView : _fontSizePopupView];
    BOOL focusWasInPicker = NO;
    if (pickerWasOpen && [_selectionPanel.firstResponder isKindOfClass:[NSView class]]) {
        focusWasInPicker = [(NSView *)_selectionPanel.firstResponder isDescendantOf:_fontPickerView];
    }
    _fontPickerView.hidden = YES;
    _fontSizePopupView.hidden = YES;
    _textStyleStripView.fontPickerOpen = NO;
    _textStyleStripView.fontSizePopupOpen = NO;
    if (focusWasInPicker) {
        [_selectionPanel makeFirstResponder:_canvasView];
    }
    [self syncSizeBadgeVisibility];
}

- (BOOL)dismissOpenTextPopups {
    BOOL anyOpen = (_fontPickerView && !_fontPickerView.hidden) || (_fontSizePopupView && !_fontSizePopupView.hidden);
    if (!anyOpen) return NO;
    [self closeTextPopups];
    return YES;
}

- (void)toggleFontPicker {
    if (_finished || !_fontPickerView) return;
    if (!_fontPickerView.hidden) {
        [self closeTextPopups];
        return;
    }
    [self hideTooltip];
    _fontSizePopupView.hidden = YES;
    _textStyleStripView.fontSizePopupOpen = NO;

    // Commit any active inline text edit so entered text is never dropped when focusing the font search field.
    if (_canvasView.isEditingText) {
        [_canvasView commitActiveTextEditing];
    }

    [_fontPickerView prepareForPresentationWithSelectedFamily:[_canvasView currentDisplayTextFontFamily]];
    _fontPickerView.hidden = NO;
    _textStyleStripView.fontPickerOpen = YES;
    CGRect screenBounds = CGRectZero;
    CGRect visibleFlipped = CGRectZero;
    [self computeScreenBounds:&screenBounds visibleFlipped:&visibleFlipped];
    [self layoutOpenTextPopupsWithScreenBounds:screenBounds visibleFlipped:visibleFlipped];
    [_fontPickerView refreshAppearance];
    [self animateSecondaryStripOpening:_fontPickerView];
    [self syncSizeBadgeVisibility];
    [_selectionPanel makeKeyWindow];
    [_selectionPanel makeFirstResponder:_fontPickerView.searchField];
}

- (void)toggleFontSizePopup {
    if (_finished || !_fontSizePopupView) return;
    if (!_fontSizePopupView.hidden) {
        [self closeTextPopups];
        return;
    }
    [self hideTooltip];
    _fontPickerView.hidden = YES;
    _textStyleStripView.fontPickerOpen = NO;

    [_fontSizePopupView prepareForPresentationWithSelectedSize:[_canvasView currentDisplayTextFontSize]];
    _fontSizePopupView.hidden = NO;
    _textStyleStripView.fontSizePopupOpen = YES;
    CGRect screenBounds = CGRectZero;
    CGRect visibleFlipped = CGRectZero;
    [self computeScreenBounds:&screenBounds visibleFlipped:&visibleFlipped];
    [self layoutOpenTextPopupsWithScreenBounds:screenBounds visibleFlipped:visibleFlipped];
    [_fontSizePopupView refreshAppearance];
    [self animateSecondaryStripOpening:_fontSizePopupView];
    [self syncSizeBadgeVisibility];
}

- (void)refreshTextStyleStrip {
    if (_finished || !_textStyleStripView) return;
    if (_canvasView.activeTool != SNPMarkupToolText && !_canvasView.hasSelectedText) {
        [self closeTextPopups];
        if (!_textStyleStripView.hidden) {
            if (_tooltipButton && [_tooltipButton isDescendantOf:_textStyleStripView]) {
                [self hideTooltip];
            }
            [self retireStrip:_textStyleStripView];
            _textStyleStripView.hidden = YES;
            CGRect sb = CGRectZero, vf = CGRectZero;
            [self computeScreenBounds:&sb visibleFlipped:&vf];
            [self layoutSizeBadgeWithScreenBounds:sb visibleFlipped:vf];
            [self updateKeyLoop];
        }
        [self syncSizeBadgeVisibility];
        return;
    }

    BOOL wasHidden = _textStyleStripView.hidden;
    _textStyleStripView.selectedFontFamily = [_canvasView currentDisplayTextFontFamily];
    _textStyleStripView.selectedFontSize = [_canvasView currentDisplayTextFontSize];
    _textStyleStripView.selectedColorRGB = [_canvasView currentDisplayTextColorRGB];
    _textStyleStripView.hidden = NO;

    CGRect screenBounds = CGRectZero;
    CGRect visibleFlipped = CGRectZero;
    [self computeScreenBounds:&screenBounds visibleFlipped:&visibleFlipped];
    [self layoutSecondaryStrip:_textStyleStripView screenBounds:screenBounds visibleFlipped:visibleFlipped];
    [_textStyleStripView refreshAppearance];
    if (wasHidden) {
        [self animateSecondaryStripOpening:_textStyleStripView];
    }
    [self layoutOpenTextPopupsWithScreenBounds:screenBounds visibleFlipped:visibleFlipped];
    [self layoutSizeBadgeWithScreenBounds:screenBounds visibleFlipped:visibleFlipped];
    [self updateKeyLoop];
}

- (void)refreshRedactionStrip {
    if (_finished || !_redactionStripView) return;
    NSUInteger autoCount = _canvasView.autoRedactionCount;
    NSUInteger manualCount = _canvasView.manualRedactionCount;
    BOOL hasSelected = _canvasView.hasSelectedRedaction;
    BOOL autoCleared = _canvasView.autoRedactionsCleared;
    BOOL scanning = _localScanning || _cloudScanning || _canvasView.hasDeferredAutoRedactions ||
                    (_redactionRequested && !_redactionStarted);

    NSString *statusText = nil;
    SNPRedactionStatusTone tone = SNPRedactionStatusToneNeutral;

    if (autoCleared) {
        statusText = SNPMarkupLocalized(@"Auto cleared");
    } else if (scanning) {
        tone = SNPRedactionStatusToneScanning;
        if (autoCount > 0) {
            statusText = [NSString stringWithFormat:SNPMarkupLocalized(@"Auto %d · Scanning…"), (int)autoCount];
        } else {
            statusText = SNPMarkupLocalized(@"Scanning…");
        }
    } else if (_cloudFailed) {
        tone = SNPRedactionStatusToneWarning;
        if (autoCount > 0) {
            statusText = [NSString stringWithFormat:SNPMarkupLocalized(@"Auto %d · Cloud unavailable"), (int)autoCount];
        } else {
            statusText = SNPMarkupLocalized(@"Cloud unavailable");
        }
    } else if (_localFailed) {
        tone = SNPRedactionStatusToneWarning;
        statusText = SNPMarkupLocalized(@"Detection unavailable");
    } else if (autoCount > 0 && manualCount > 0) {
        statusText = [NSString stringWithFormat:SNPMarkupLocalized(@"Auto %d · Manual %d"), (int)autoCount, (int)manualCount];
    } else if (autoCount > 0) {
        statusText = [NSString stringWithFormat:SNPMarkupLocalized(@"Auto %d"), (int)autoCount];
    } else if (manualCount > 0) {
        statusText = [NSString stringWithFormat:SNPMarkupLocalized(@"Manual %d"), (int)manualCount];
    } else if (_redactionStarted) {
        statusText = SNPMarkupLocalized(@"No redactions suggested");
    }

    SNPMarkupIconButton *redactButton = _toolbarView.redactButton;
    NSString *previousHint = redactButton.hint;
    [_toolbarView setRedactionStatusText:statusText tone:tone];
    if (_tooltipButton == redactButton && _tooltipView && !_tooltipView.hidden &&
        ![previousHint isEqualToString:redactButton.hint]) {
        [self showTooltipText:redactButton.hint forButton:redactButton];
    }

    SNPCanvasRedactionItem *selected = [_canvasView selectedRedactionItem];
    _redactionStripView.selectedStyle = selected ? selected.style : _canvasView.redactionStyle;
    [_redactionStripView updateWithAutoCount:autoCount autoCleared:autoCleared hasSelected:hasSelected];

    if (!_redactionStripView.hidden) {
        CGRect screenBounds = CGRectZero;
        CGRect visibleFlipped = CGRectZero;
        [self computeScreenBounds:&screenBounds visibleFlipped:&visibleFlipped];
        [self layoutSecondaryStrip:_redactionStripView screenBounds:screenBounds visibleFlipped:visibleFlipped];
        [self layoutSizeBadgeWithScreenBounds:screenBounds visibleFlipped:visibleFlipped];
        [self updateKeyLoop];
        if (_tooltipButton && [_tooltipButton isDescendantOf:_redactionStripView]) {
            if (_tooltipButton.hidden || !_tooltipButton.window) {
                [self hideTooltip];
            } else if (_tooltipView && !_tooltipView.hidden) {
                NSPoint point = [_tooltipButton.window convertPointFromScreen:NSEvent.mouseLocation];
                if (!NSPointInRect([_tooltipButton convertPoint:point fromView:nil], _tooltipButton.bounds)) {
                    [self hideTooltip];
                }
            }
        }
    }
}

- (void)focusPrimaryPanel {
    if (_finished || !_selectionPanel) return;
    [_selectionPanel makeKeyWindow];
}

- (void)saveActiveToolStyle {
    NSString *key = SNPMarkupStyleKey(_canvasView.activeTool);
    if (!key) return;
    [NSUserDefaults.standardUserDefaults setObject:@{
        @"strokeWidth": @(_canvasView.strokeWidth),
        @"rgb": @(_canvasView.strokeColorRGB),
    } forKey:key];
}

- (CGPoint)stripOffset:(NSView *)stripView travel:(CGFloat)travel {
    BOOL fontMenu = stripView == _fontPickerView || stripView == _fontSizePopupView;
    CGRect toolbar = fontMenu ? _textStyleStripView.frame : _toolbarView.frame;
    CGRect strip = stripView.frame;
    CALayer *layer = stripView.layer;
    CGPoint offset = CGPointZero;
    if (CGRectGetMinY(strip) >= CGRectGetMaxY(toolbar)) {
        offset.y = -travel;
    } else if (CGRectGetMaxY(strip) <= CGRectGetMinY(toolbar)) {
        offset.y = travel;
    } else if (CGRectGetMinX(strip) >= CGRectGetMaxX(toolbar)) {
        offset.x = -travel;
    } else if (CGRectGetMaxX(strip) <= CGRectGetMinX(toolbar)) {
        offset.x = travel;
    }
    // The layout uses flipped view coordinates, while position uses the parent layer.
    if (!layer.superlayer.geometryFlipped) offset.y = -offset.y;

    return offset;
}

// Remove the live controls from keyboard and pointer routing immediately.
// Only the small strip is cached, never the screenshot or the full overlay.
- (void)retireStrip:(NSView *)strip {
    [_departingStrip removeFromSuperlayer];
    _departingStrip = nil;
    if (!strip || strip.hidden || !strip.window || NSIsEmptyRect(strip.bounds)) return;
    NSBitmapImageRep *bitmap = [strip bitmapImageRepForCachingDisplayInRect:strip.bounds];
    if (!bitmap) return;
    [strip cacheDisplayInRect:strip.bounds toBitmapImageRep:bitmap];
    CALayer *ghost = [CALayer layer];
    ghost.contents = (__bridge id)bitmap.CGImage;
    ghost.frame = strip.layer.frame;
    ghost.cornerRadius = SNPMarkupToolbarCornerRadius;
    ghost.masksToBounds = YES;
    _departingStrip = ghost;
    _departingSource = strip;
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    [strip.layer.superlayer addSublayer:ghost];
    [CATransaction setCompletionBlock:^{ [ghost removeFromSuperlayer]; }];
    SNPDisappearFrom(ghost, @"motion.stripExit", [self stripOffset:strip travel:SNPPanelExitTravel],
                     SNPPanelExitScale, SNPPanelCloseMS, strip.layer.presentationLayer);
    [strip.layer removeAnimationForKey:SNPMarkupStyleStripOpeningKey];
    ghost.opacity = 0;
    [CATransaction commit];
}

- (void)animateSecondaryStripOpening:(SNPMarkupFloatingSurfaceView *)stripView {
    CALayer *from = _departingSource == stripView ? _departingStrip.presentationLayer : nil;
    [_departingStrip removeFromSuperlayer];
    _departingStrip = nil;
    _departingSource = nil;
    if (!stripView) return;
    CALayer *layer = stripView.layer;
    CGPoint offset = [self stripOffset:stripView travel:SNPPanelTravel];
    SNPAppearFrom(layer, SNPMarkupStyleStripOpeningKey, offset, SNPPanelEnter, from);
}

- (void)hideTooltip {
    [_tooltipDelay invalidate];
    _tooltipDelay = nil;
    _tooltipButton = nil;
    [_tooltipView.layer removeAnimationForKey:SNPMarkupTooltipOpeningKey];
    _tooltipView.hidden = YES;
    [self syncSizeBadgeVisibility];
}

- (void)showTooltipText:(NSString *)text forButton:(SNPMarkupIconButton *)button {
    NSView *root = _toolbarView.superview;
    if (_finished || !root || !text.length) return;
    BOOL opening = !_tooltipView || _tooltipView.hidden;
    if (!_tooltipView) {
        _tooltipView = [[SNPMarkupTooltipView alloc] initWithFrame:NSZeroRect];
        [root addSubview:_tooltipView];
    }

    NSRect screenBounds, visible;
    [self computeScreenBounds:&screenBounds visibleFlipped:&visible];
    visible = NSInsetRect(NSIntersectionRect(visible, screenBounds), 6, 6);
    NSSize size = [_tooltipView setText:text];
    size.width = MIN(size.width, NSWidth(visible));
    NSRect anchor = [root convertRect:button.bounds fromView:button];
    const CGFloat gap = 8.0;
    BOOL preferBelow = (_redactionStripView &&
                        [button isDescendantOf:_redactionStripView] &&
                        CGRectGetMinY(_redactionStripView.frame) >= CGRectGetMaxY(_toolbarView.frame) - 1.0) ||
                       (_textStyleStripView &&
                        [button isDescendantOf:_textStyleStripView] &&
                        CGRectGetMinY(_textStyleStripView.frame) >= CGRectGetMaxY(_toolbarView.frame) - 1.0);
    BOOL canPlaceAbove = NSMinY(anchor) - gap - size.height >= NSMinY(visible);
    BOOL canPlaceBelow = NSMaxY(anchor) + gap + size.height <= NSMaxY(visible);
    BOOL above = preferBelow ? (!canPlaceBelow && canPlaceAbove) : canPlaceAbove;
    CGFloat left = MAX(NSMinX(visible), MIN(NSMidX(anchor) - size.width / 2, NSMaxX(visible) - size.width));
    CGFloat top = above ? NSMinY(anchor) - gap - size.height : NSMaxY(anchor) + gap;
    top = MAX(NSMinY(visible), MIN(top, NSMaxY(visible) - size.height));
    _tooltipView.frame = NSMakeRect(round(left), round(top), size.width, size.height);
    _tooltipView.hidden = NO;
    [_tooltipView refreshAppearance];
    [_tooltipView layoutSubtreeIfNeeded];
    [self syncSizeBadgeVisibility];
    if (opening) {
        CALayer *layer = _tooltipView.layer;
        CGFloat travel = above ? 4.0 : -4.0;
        if (!layer.superlayer.geometryFlipped) travel = -travel;
        SNPMarkupAnimateOpening(layer, CGPointMake(0, travel), SNPMarkupTooltipOpeningKey);
    }
}

- (void)trackTooltipForButton:(SNPMarkupIconButton *)button hovering:(BOOL)hovering {
    if (!hovering && _tooltipButton != button) return;
    [self hideTooltip];
    if (_finished || !hovering || !button.hint.length) return;

    _tooltipButton = button;
    __weak typeof(self) weakSelf = self;
    _tooltipDelay = [NSTimer scheduledTimerWithTimeInterval:0.28 repeats:NO block:^(NSTimer *timer) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || timer != strongSelf->_tooltipDelay) return;
        strongSelf->_tooltipDelay = nil;
        SNPMarkupIconButton *anchor = strongSelf->_tooltipButton;
        NSWindow *window = anchor.window;
        if (!window) return;
        NSPoint point = [window convertPointFromScreen:NSEvent.mouseLocation];
        if (!NSPointInRect([anchor convertPoint:point fromView:nil], anchor.bounds)) return;
        [strongSelf showTooltipText:anchor.hint forButton:anchor];
    }];
}

- (void)setActiveTool:(SNPMarkupTool)nextTool {
    if (_finished) return;
    SNPMarkupTool previousTool = _canvasView.activeTool;
    if (previousTool == nextTool) return;

    [self closeTextPopups];
    BOOL nextIsShape = SNPMarkupStyleKey(nextTool) != nil;
    BOOL nextIsRedact = (nextTool == SNPMarkupToolRedact);
    BOOL nextIsText = (nextTool == SNPMarkupToolText);
    SNPMarkupFloatingSurfaceView *previousStrip = [self activeSecondaryStrip];
    BOOL prevHadStrip = previousStrip != nil;
    if (nextTool == SNPMarkupToolNone && previousStrip) [self retireStrip:previousStrip];

    BOOL focusInStrip = NO;
    if (nextTool == SNPMarkupToolNone && [_selectionPanel.firstResponder isKindOfClass:[NSView class]]) {
        NSView *fr = (NSView *)_selectionPanel.firstResponder;
        focusInStrip = (_styleStripView && [fr isDescendantOf:_styleStripView]) ||
                       (_redactionStripView && [fr isDescendantOf:_redactionStripView]) ||
                       (_textStyleStripView && [fr isDescendantOf:_textStyleStripView]);
    }

    _canvasView.activeTool = nextTool;
    [self refreshPendingPayload];
    [_toolbarView updateForActiveTool:nextTool
                            hasMarkup:_canvasView.hasCommittedMarkup];
    if (previousTool == SNPMarkupToolLine && [_tooltipButton isDescendantOf:_styleStripView]) [self hideTooltip];
    [_styleStripView updateForActiveTool:nextTool];

    [_styleStripView.layer removeAnimationForKey:SNPMarkupStyleStripOpeningKey];
    [_redactionStripView.layer removeAnimationForKey:SNPMarkupStyleStripOpeningKey];
    [_textStyleStripView.layer removeAnimationForKey:SNPMarkupStyleStripOpeningKey];
    if (!nextIsRedact && _tooltipButton && [_tooltipButton isDescendantOf:_redactionStripView]) {
        [self hideTooltip];
    }
    if (!nextIsText && _tooltipButton && [_tooltipButton isDescendantOf:_textStyleStripView]) {
        [self hideTooltip];
    }
    _styleStripView.hidden = !nextIsShape;
    _redactionStripView.hidden = !nextIsRedact;
    if (!nextIsText) _textStyleStripView.hidden = YES;

    CGRect screenBounds = CGRectZero;
    CGRect visibleFlipped = CGRectZero;
    [self computeScreenBounds:&screenBounds visibleFlipped:&visibleFlipped];

    if (nextIsShape) {
        // Changing tools clears the canvas's restyle target before we load the saved style.
        if (nextTool == SNPMarkupToolLine) {
            _canvasView.lineType = SNPSavedLineType();
            [self syncOutlineStyle];
        }
        SNPMarkupStyle style = SNPMarkupSavedStyle(nextTool);
        _canvasView.strokeWidth = style.strokeWidth;
        _canvasView.strokeColorRGB = style.rgb;
        _styleStripView.selectedStrokeWidth = style.strokeWidth;
        _styleStripView.selectedColorRGB = style.rgb;
        [self layoutSecondaryStrip:_styleStripView screenBounds:screenBounds visibleFlipped:visibleFlipped];
        [_styleStripView refreshAppearance];
        if (!prevHadStrip) [self animateSecondaryStripOpening:_styleStripView];
    } else if (nextIsRedact) {
        if (!_redactionRequested) {
            _redactionRequested = YES;
            [self startRedactionScanIfNeeded];
        }
        [self refreshRedactionStrip];
        [self layoutSecondaryStrip:_redactionStripView screenBounds:screenBounds visibleFlipped:visibleFlipped];
        if (!prevHadStrip) [self animateSecondaryStripOpening:_redactionStripView];
    } else if (nextIsText) {
        [self refreshTextStyleStrip];
    } else if (focusInStrip) {
        NSView *fallbackButton = _toolbarView.rectangleButton;
        if (previousTool == SNPMarkupToolCircle) fallbackButton = _toolbarView.circleButton;
        else if (previousTool == SNPMarkupToolLine) fallbackButton = _toolbarView.lineButton;
        else if (previousTool == SNPMarkupToolPen) fallbackButton = _toolbarView.penButton;
        else if (previousTool == SNPMarkupToolRedact) fallbackButton = _toolbarView.redactButton;
        else if (previousTool == SNPMarkupToolText) fallbackButton = _toolbarView.textButton;
        [_selectionPanel makeFirstResponder:fallbackButton];
    }

    [self layoutSizeBadgeWithScreenBounds:screenBounds visibleFlipped:visibleFlipped];
    [self updateKeyLoop];
    [self syncRegionHandles];
    [_selectionPanel invalidateCursorRectsForView:_canvasView];
    [_selectionPanel invalidateCursorRectsForView:_styleStripView];
    [_selectionPanel invalidateCursorRectsForView:_redactionStripView];
    [_selectionPanel invalidateCursorRectsForView:_textStyleStripView];
}

- (void)syncOutlineStyle {
    _styleStripView.selectedLineType = _canvasView.lineType;
    _styleStripView.selectedStrokeWidth = _canvasView.strokeWidth;
    _styleStripView.selectedColorRGB = _canvasView.strokeColorRGB;
}

- (void)toggleLineTool:(id)sender {
    [self setActiveTool:_canvasView.activeTool == SNPMarkupToolLine ? SNPMarkupToolNone : SNPMarkupToolLine];
}

- (void)togglePenTool:(id)sender {
    [self setActiveTool:_canvasView.activeTool == SNPMarkupToolPen ? SNPMarkupToolNone : SNPMarkupToolPen];
}

- (void)toggleRectangleTool:(id)sender {
    (void)sender;
    if (_finished) return;
    SNPMarkupTool nextTool = (_canvasView.activeTool == SNPMarkupToolRectangle)
        ? SNPMarkupToolNone
        : SNPMarkupToolRectangle;
    [self setActiveTool:nextTool];
}

- (void)toggleCircleTool:(id)sender {
    (void)sender;
    if (_finished) return;
    SNPMarkupTool nextTool = (_canvasView.activeTool == SNPMarkupToolCircle)
        ? SNPMarkupToolNone
        : SNPMarkupToolCircle;
    [self setActiveTool:nextTool];
}

- (void)toggleRedactTool:(id)sender {
    (void)sender;
    if (_finished) return;
    SNPMarkupTool nextTool = (_canvasView.activeTool == SNPMarkupToolRedact)
        ? SNPMarkupToolNone
        : SNPMarkupToolRedact;
    [self setActiveTool:nextTool];
}

- (void)toggleTextTool:(id)sender {
    (void)sender;
    if (_finished) return;
    SNPMarkupTool nextTool = (_canvasView.activeTool == SNPMarkupToolText)
        ? SNPMarkupToolNone
        : SNPMarkupToolText;
    [self setActiveTool:nextTool];
}

- (void)undoMarkupAction:(id)sender {
    (void)sender;
    if (_finished) return;
    [self closeTextPopups];
    BOOL undoWasFocused = (_selectionPanel.firstResponder == _toolbarView.undoButton);
    BOOL hadMarkup = _canvasView.hasCommittedMarkup;
    [_canvasView undoLastMarkup];
    [self markupStateDidChange];
    if (hadMarkup && !SNPReducedMotion()) {
        CABasicAnimation *turn = [CABasicAnimation animationWithKeyPath:@"transform.rotation.z"];
        turn.fromValue = @(-22 * M_PI / 180);
        turn.toValue = @0;
        turn.duration = 0.24;
        turn.timingFunction = [CAMediaTimingFunction functionWithControlPoints:0.22 :1 :0.36 :1];
        [_toolbarView.undoButton.layer addAnimation:turn forKey:@"motion.undo"];
    }
    if (undoWasFocused && !_canvasView.hasCommittedMarkup) {
        [_selectionPanel makeFirstResponder:([self activeToolButton] ?: _toolbarView.rectangleButton)];
    }
}

- (void)cancelAction:(id)sender {
    (void)sender;
    [self cancel];
}

- (void)confirmAction:(id)sender {
    (void)sender;
    [self confirm];
}

- (void)scrollCaptureAction:(id)sender {
    if (!_toolbarView.scrollButton.enabled || ![self canAdjustRegion] || _regionDragging) return;
    // The completion installs the live shade synchronously. Commit both window
    // changes together so the unshaded desktop never gets its own frame.
    [NSAnimationContext runAnimationGroup:^(NSAnimationContext *context) {
        context.duration = 0;
        [self finishWithAction:SNPMarkupActionScroll outlines:@[] redactions:@[] textAnnotations:@[]];
    } completionHandler:nil];
}

- (void)recognizeTextAction:(id)sender {
    (void)sender;
    [self closeTextPopups];
    [_canvasView commitActiveTextEditing];
    [self commitAction:SNPMarkupActionRecognizeText
              outlines:[_canvasView outlinesForConfirmation]
            redactions:[_canvasView redactionsForConfirmation]
       textAnnotations:[_canvasView textAnnotationsForConfirmation]];
}

- (void)translateTextAction:(id)sender {
    (void)sender;
    [self closeTextPopups];
    [_canvasView commitActiveTextEditing];
    [self commitAction:SNPMarkupActionTranslateText
              outlines:[_canvasView outlinesForConfirmation]
            redactions:[_canvasView redactionsForConfirmation]
       textAnnotations:[_canvasView textAnnotationsForConfirmation]];
}

- (void)refreshPendingPayload {
    if (_pendingAction == SNPMarkupActionCopyImage ||
        _pendingAction == SNPMarkupActionRecognizeText || _pendingAction == SNPMarkupActionTranslateText) {
        _pendingOutlines = [_canvasView outlinesForConfirmation];
        _pendingRedactions = [_canvasView redactionsForConfirmation];
        _pendingTextAnnotations = [_canvasView textAnnotationsForConfirmation];
    }
}

- (void)redactionSelectionDidChange {
    if (_finished) return;
    [self refreshRedactionStrip];
}

- (void)textSelectionDidChange {
    if (_finished) return;
    [self refreshTextStyleStrip];
    [self syncRegionHandles];
    [self syncSizeBadgeVisibility];
}

- (void)markupStateDidChange {
    if (_finished) return;
    [_selectionPanel invalidateCursorRectsForView:_canvasView];
    if (SNPMarkupStyleKey(_canvasView.activeTool)) [self syncOutlineStyle];
    [self refreshPendingPayload];
    [_toolbarView updateForActiveTool:_canvasView.activeTool hasMarkup:_canvasView.hasCommittedMarkup];
    [self refreshRedactionStrip];
    [self refreshTextStyleStrip];
    [self updateKeyLoop];
    [self syncRegionHandles];
    [self syncSizeBadgeVisibility];
}

- (BOOL)handleKeyEvent:(NSEvent *)event {
    if (_finished || !event) return NO;
    if ((event.keyCode == kVK_Delete || event.keyCode == kVK_ForwardDelete) &&
        !(event.modifierFlags & (NSEventModifierFlagCommand | NSEventModifierFlagControl | NSEventModifierFlagOption)) &&
        [_canvasView deleteSelectedOutline]) return YES;
    BOOL fontPickerOpen = (_fontPickerView && !_fontPickerView.hidden);
    BOOL fontSearchMarked = fontPickerOpen && [_fontPickerView hasSearchMarkedText];
    BOOL sizePopupOpen = (_fontSizePopupView && !_fontSizePopupView.hidden);
    BOOL editingText = _canvasView.isEditingText;
    BOOL textMarked = editingText && _canvasView.activeTextHasMarkedText;
    BOOL hasSelectedText = !editingText && _canvasView.hasSelectedText;
    BOOL redactSelected = _canvasView.hasSelectedRedaction;

    NSString *charsLower = event.charactersIgnoringModifiers.lowercaseString ?: @"";
    SNPMarkupKeyAction action = SNPMarkupResolveKeyAction(event.keyCode,
                                                          event.modifierFlags,
                                                          charsLower,
                                                          editingText,
                                                          textMarked,
                                                          fontPickerOpen,
                                                          fontSearchMarked,
                                                          sizePopupOpen,
                                                          hasSelectedText,
                                                          redactSelected);
    switch (action) {
        case SNPMarkupKeyPassThrough:
            return NO;
        case SNPMarkupKeyConfirmScreenshot:
            [self confirm];
            return YES;
        case SNPMarkupKeyCancelScreenshot:
            [self cancel];
            return YES;
        case SNPMarkupKeyUndoMarkup:
            if (!_regionDragging) [self undoMarkupAction:nil];
            return YES;
        case SNPMarkupKeyDeleteSelectedRedaction:
            [_canvasView deleteSelectedRedaction];
            return YES;
        case SNPMarkupKeyDeleteSelectedText:
            [_canvasView deleteSelectedText];
            return YES;
        case SNPMarkupKeyCommitText:
            [_canvasView commitActiveTextEditing];
            return YES;
        case SNPMarkupKeyCancelText:
            [_canvasView cancelActiveTextEditing];
            return YES;
        case SNPMarkupKeyCloseFontPicker:
            [self closeTextPopups];
            return YES;
        case SNPMarkupKeyFontPickerMoveUp:
            [_fontPickerView moveHighlightBy:-1];
            return YES;
        case SNPMarkupKeyFontPickerMoveDown:
            [_fontPickerView moveHighlightBy:1];
            return YES;
        case SNPMarkupKeyFontPickerConfirm:
            [_fontPickerView confirmHighlighted];
            return YES;
        case SNPMarkupKeyCloseSizePopup:
            [self closeTextPopups];
            return YES;
        case SNPMarkupKeySizePopupMoveUp:
            [_fontSizePopupView moveHighlightBy:-1];
            return YES;
        case SNPMarkupKeySizePopupMoveDown:
            [_fontSizePopupView moveHighlightBy:1];
            return YES;
        case SNPMarkupKeySizePopupConfirm:
            [_fontSizePopupView confirmHighlighted];
            return YES;
        case SNPMarkupKeyTranslateScreenshot:
            [self translateTextAction:nil];
            return YES;
    }
    return NO;
}

- (void)cancelRedactionSession {
    if (_redactionSessionID != 0) {
        uint64_t sid = _redactionSessionID;
        _redactionSessionID = 0;
        SNPCancelRedactionScan(sid);
    }
    _localScanning = NO;
    _cloudScanning = NO;
}

- (void)disposeOverlayForAction:(SNPMarkupAction)action {
    [self cancelRedactionSession];
    [_canvasView stopWipeAnimation];
    [_canvasView setSourceImage:NULL];
    [self hideTooltip];
    _tooltipView = nil;
    if (_keyMonitor) {
        [NSEvent removeMonitor:_keyMonitor];
        _keyMonitor = nil;
    }
    if (_accessibilityObserver) {
        [NSWorkspace.sharedWorkspace.notificationCenter removeObserver:_accessibilityObserver];
        _accessibilityObserver = nil;
    }
    if (_image) {
        CGImageRelease(_image);
        _image = NULL;
    }

    // Order out shared panels before restoring their original selection views.
    for (SNPMarkupSavedPanel *saved in _savedOtherPanels) {
        [saved.panel orderOut:nil];
    }
    if (_savedSelectionPanel.panel) {
        [_savedSelectionPanel.panel orderOut:nil];
    }

    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    [_backdropView clearImage];
    for (SNPMarkupSavedPanel *saved in _savedOtherPanels) {
        if (_frozenPanelImages) saved.panel.contentView.layer.contents = nil;
        saved.panel.contentView = saved.previousContentView;
        saved.panel.initialFirstResponder = saved.previousInitialFirstResponder;
    }
    if (_savedSelectionPanel.panel) {
        _savedSelectionPanel.panel.contentView = _savedSelectionPanel.previousContentView;
        _savedSelectionPanel.panel.initialFirstResponder = _savedSelectionPanel.previousInitialFirstResponder;
    }
    [CATransaction commit];

    [_savedOtherPanels removeAllObjects];
    _frozenPanelImages = nil;
    _savedSelectionPanel = nil;
    _selectionPanel = nil;
    _otherPanels = nil;
    _backdropView = nil;
    _canvasView = nil;
    _toolbarView = nil;
    _styleStripView = nil;
    _redactionStripView = nil;
    _textStyleStripView = nil;
    _fontSizePopupView = nil;
    _fontPickerView = nil;
    if (action != SNPMarkupActionScroll) [CATransaction flush];
    [NSCursor.arrowCursor set];
}

- (void)finishWithAction:(SNPMarkupAction)action
                outlines:(NSArray<SNPMarkupOutline *> *)outlines
              redactions:(NSArray<SNPRedactionMark *> *)redactions
         textAnnotations:(NSArray<SNPMarkupTextAnnotation *> *)textAnnotations {
    if (_finished) return;
    _finished = YES;
    _pendingOutlines = nil;
    _pendingRedactions = nil;
    _pendingTextAnnotations = nil;

    CGFloat imageShortSide = MIN(CGRectGetWidth(_imageRect), CGRectGetHeight(_imageRect));
    SNPMarkupCompletion completion = _completion;
    _completion = nil;
    id snapshot = action == SNPMarkupActionCancel ? nil : (__bridge id)_image;
    [self disposeOverlayForAction:action];
    if (activeMarkupController == self) {
        activeMarkupController = nil;
    }

    if (completion) {
        completion(action, (__bridge CGImageRef)snapshot, outlines ?: @[], redactions ?: @[], textAnnotations ?: @[],
                   imageShortSide, _imageRect);
    }
}

- (void)confirm {
    [self closeTextPopups];
    [_canvasView commitActiveTextEditing];
    [self commitAction:SNPMarkupActionCopyImage
              outlines:[_canvasView outlinesForConfirmation]
            redactions:[_canvasView redactionsForConfirmation]
       textAnnotations:[_canvasView textAnnotationsForConfirmation]];
}

- (void)commitAction:(SNPMarkupAction)action
            outlines:(NSArray<SNPMarkupOutline *> *)outlines
          redactions:(NSArray<SNPRedactionMark *> *)redactions
     textAnnotations:(NSArray<SNPMarkupTextAnnotation *> *)textAnnotations {
    [self commitRegionDrag];
    if (_finished) return;
    if (!_image) {
        _pendingAction = action;
        _pendingOutlines = outlines;
        _pendingRedactions = redactions;
        _pendingTextAnnotations = textAnnotations;
        [self syncRegionHandles];
        [_toolbarView setPendingAction:action];
        if (action == SNPMarkupActionRecognizeText) {
            [self showTooltipText:SNPMarkupLocalized(@"Preparing Screenshot…") forButton:_toolbarView.recognizeTextButton];
        } else if (action == SNPMarkupActionTranslateText) {
            [self showTooltipText:SNPMarkupLocalized(@"Preparing Screenshot…") forButton:_toolbarView.translateButton];
        }
        return;
    }
    [self finishWithAction:action outlines:outlines redactions:redactions textAnnotations:textAnnotations];
}

- (void)cancel {
    [self closeTextPopups];
    [self finishWithAction:SNPMarkupActionCancel outlines:@[] redactions:@[] textAnnotations:@[]];
}
@end

void SNPReceiveRedactionResultsOnMain(uint64_t sessionID,
                                      SNPRedactionScanSource source,
                                      NSArray<NSValue *> *normalizedRects,
                                      BOOL failed) {
    if (!NSThread.isMainThread) return;
    SNPMarkupController *controller = activeMarkupController;
    if (!controller) return;
    [controller receiveRedactionResultsForSession:sessionID
                                           source:source
                                            rects:normalizedRects ?: @[]
                                           failed:failed];
}

BOOL SNPShowMarkupEditor(NSPanel *selectionPanel, NSArray<NSPanel *> *otherPanels, CGRect selectionFrame,
                         NSDictionary<NSNumber *, id> *frozenPanelImages, SNPMarkupCompletion completion) {
    if (!NSThread.isMainThread) return NO;
    if (!selectionPanel || ![selectionPanel isKindOfClass:[NSPanel class]] || CGRectIsEmpty(selectionPanel.frame) || !completion) {
        return NO;
    }

    if (activeMarkupController) {
        SNPCancelMarkupEditor();
    }

    SNPMarkupController *controller = [[SNPMarkupController alloc] initWithSelectionPanel:selectionPanel
                                                                              otherPanels:otherPanels
                                                                           selectionFrame:selectionFrame
                                                                        frozenPanelImages:frozenPanelImages
                                                                               completion:completion];
    if (!controller) return NO;
    activeMarkupController = controller;
    [controller show];
    return YES;
}

void SNPSetMarkupImage(CGImageRef image) {
    if (!NSThread.isMainThread) return;
    if (!image || CGImageGetWidth(image) == 0 || CGImageGetHeight(image) == 0) return;
    SNPMarkupController *controller = activeMarkupController;
    if (!controller) return;
    [controller setImage:image];
}

void SNPCancelMarkupEditor(void) {
    if (!NSThread.isMainThread) return;
    SNPMarkupController *controller = activeMarkupController;
    if (!controller) return;
    [controller cancel];
}

#ifdef SNP_ENABLE_TEST_SUPPORT
#include <stdio.h>

void SNPTestMarkupToolbarOrigin(double screenW, double screenH,
                                double visibleX, double visibleY, double visibleW, double visibleH,
                                double selectionX, double selectionY, double selectionW, double selectionH,
                                double toolbarW, double toolbarH, double *outX, double *outY) {
    CGPoint origin = SNPMarkupComputeToolbarOrigin(CGRectMake(0, 0, screenW, screenH),
                                                   CGRectMake(visibleX, visibleY, visibleW, visibleH),
                                                   CGRectMake(selectionX, selectionY, selectionW, selectionH),
                                                   CGSizeMake(toolbarW, toolbarH));
    *outX = origin.x;
    *outY = origin.y;
}

bool SNPTestSizeBadgeFrame(double screenW, double screenH,
                           double visibleX, double visibleY, double visibleW, double visibleH,
                           double selectionX, double selectionY, double selectionW, double selectionH,
                           double badgeW, double badgeH,
                           double avoidX, double avoidY, double avoidW, double avoidH,
                           double *outX, double *outY, double *outW, double *outH, bool *outInside) {
    CGRect avoid = CGRectMake(avoidX, avoidY, avoidW, avoidH);
    const CGRect *avoidPtr = (!CGRectIsEmpty(avoid)) ? &avoid : NULL;
    NSUInteger avoidCount = avoidPtr ? 1 : 0;
    BOOL inside = NO;
    CGRect frame = SNPComputeSizeBadgeFrame(CGRectMake(0, 0, screenW, screenH),
                                            CGRectMake(visibleX, visibleY, visibleW, visibleH),
                                            CGRectMake(selectionX, selectionY, selectionW, selectionH),
                                            CGSizeMake(badgeW, badgeH),
                                            avoidPtr, avoidCount, &inside);
    if (CGRectIsEmpty(frame)) return false;
    *outX = CGRectGetMinX(frame);
    *outY = CGRectGetMinY(frame);
    *outW = CGRectGetWidth(frame);
    *outH = CGRectGetHeight(frame);
    *outInside = inside ? true : false;
    return true;
}

@interface SNPMarkupCanvasView (SNPTestHelpers)
- (void)snpTestAppendOutline:(SNPMarkupOutline *)outline;
- (void)snpTestSelectTextAtIndex:(NSUInteger)idx;
- (void)snpTestBeginReEditSelectedText;
@end

@implementation SNPMarkupCanvasView (SNPTestHelpers)
- (void)snpTestAppendOutline:(SNPMarkupOutline *)outline {
    [self pushUndoSnapshotWithIsAutoBatch:NO autoBatchRects:nil];
    [_outlines addObject:outline];
    [self.controller markupStateDidChange];
}
- (void)snpTestSelectTextAtIndex:(NSUInteger)idx {
    if (idx < _textItems.count) {
        _selectedTextID = _textItems[idx].itemID;
    }
}
- (void)snpTestBeginReEditSelectedText {
    SNPCanvasTextItem *item = [self selectedTextItem];
    if (item) [self beginEditingExistingTextItem:item];
}
@end

static int SNPTestFail(char *errBuf, size_t errBufSize, const char *msg) {
    if (errBuf && errBufSize > 0) {
        snprintf(errBuf, errBufSize, "%s", msg);
    }
    return 1;
}

@interface SNPMarkupBackdropView (SNPRegionHandleTest)
- (SNPRegionHandlesLayer *)snpTestRegionHandles;
@end

@implementation SNPMarkupBackdropView (SNPRegionHandleTest)
- (SNPRegionHandlesLayer *)snpTestRegionHandles {
    return _regionHandles;
}
@end

@interface SNPRegionHandlesLayer (SNPRegionHandleTest)
- (CAShapeLayer *)snpTestCornerHandleAtIndex:(NSUInteger)index;
- (CALayer *)snpTestEdgeHandleAtIndex:(NSUInteger)index;
- (CALayer *)snpTestEdgeHighlightAtIndex:(NSUInteger)index;
- (CGSize)snpTestCornerArmSize;
- (BOOL)snpTestAllRegionHintsHidden;
@end

@implementation SNPRegionHandlesLayer (SNPRegionHandleTest)
- (CAShapeLayer *)snpTestCornerHandleAtIndex:(NSUInteger)index {
    return index < 4 ? _cornerHandles[index] : nil;
}
- (CALayer *)snpTestEdgeHandleAtIndex:(NSUInteger)index {
    return index < 4 ? _edgeHandles[index] : nil;
}
- (CALayer *)snpTestEdgeHighlightAtIndex:(NSUInteger)index {
    return index < 4 ? _edgeHighlights[index] : nil;
}
- (CGSize)snpTestCornerArmSize {
    return _cachedCornerArmSize;
}
- (BOOL)snpTestAllRegionHintsHidden {
    for (NSUInteger i = 0; i < 4; i++) {
        if (!_cornerHandles[i].hidden || !_edgeHandles[i].hidden || !_edgeHighlights[i].hidden) {
            return NO;
        }
    }
    return YES;
}
@end

@interface SNPMarkupController (SNPRegionMoveTest)
- (void)snpTestSetRedactionSession:(uint64_t)sessionID;
- (void)snpTestSetActiveTool:(SNPMarkupTool)tool;
@end

@implementation SNPMarkupController (SNPRegionMoveTest)
- (void)snpTestSetRedactionSession:(uint64_t)sessionID {
    _redactionSessionID = sessionID;
    _redactionStarted = YES;
}
- (void)snpTestSetActiveTool:(SNPMarkupTool)tool {
    [self setActiveTool:tool];
}
@end

@interface SNPTestRegionPanel : NSPanel
@end

@implementation SNPTestRegionPanel
- (BOOL)isVisible { return YES; }
- (void)orderFrontRegardless {}
- (void)makeKeyWindow {}
@end

static NSEvent *SNPTestRegionMouse(NSEventType type, SNPMarkupCanvasView *canvas, NSPoint point) {
    return [NSEvent mouseEventWithType:type
                            location:[canvas convertPoint:point toView:nil]
                       modifierFlags:0 timestamp:0 windowNumber:canvas.window.windowNumber
                             context:nil eventNumber:0 clickCount:1 pressure:1];
}

static BOOL SNPTestBackdropShowsOnlyHighlights(SNPRegionHandlesLayer *handles, SNPMarkupResizeEdges expected) {
    const SNPMarkupResizeEdges flags[4] = {
        SNPMarkupResizeLeft, SNPMarkupResizeRight, SNPMarkupResizeTop, SNPMarkupResizeBottom
    };
    for (NSUInteger i = 0; i < 4; i++) {
        BOOL wantVisible = (expected & flags[i]) != 0;
        if ([handles snpTestEdgeHighlightAtIndex:i].hidden == wantVisible) return NO;
    }
    return YES;
}

static BOOL SNPTestBackdropAllCornersVisible(SNPRegionHandlesLayer *handles, BOOL requireFullOpacity) {
    for (NSUInteger i = 0; i < 4; i++) {
        CAShapeLayer *corner = [handles snpTestCornerHandleAtIndex:i];
        if (!corner || corner.hidden) return NO;
        if (requireFullOpacity && fabs(corner.opacity - 1.0f) > 0.01f) return NO;
    }
    return YES;
}

static BOOL SNPTestBackdropMidHandlesVisible(SNPRegionHandlesLayer *handles, BOOL verticalVisible, BOOL horizontalVisible) {
    return [handles snpTestEdgeHandleAtIndex:0].hidden == !verticalVisible &&
           [handles snpTestEdgeHandleAtIndex:1].hidden == !verticalVisible &&
           [handles snpTestEdgeHandleAtIndex:2].hidden == !horizontalVisible &&
           [handles snpTestEdgeHandleAtIndex:3].hidden == !horizontalVisible;
}

int SNPTestMarkupRegionMove(char *errBuf, size_t errBufSize) {
    if (!SNPTestInitialRegionHandles()) {
        return SNPTestFail(errBuf, errBufSize, "resize grips did not follow initial region dragging");
    }
    SNPTestRegionPanel *panel = [[SNPTestRegionPanel alloc] initWithContentRect:CGRectMake(0, 0, 400, 300)
        styleMask:NSWindowStyleMaskBorderless backing:NSBackingStoreBuffered defer:NO];
    SNPTestRegionPanel *other = [[SNPTestRegionPanel alloc] initWithContentRect:CGRectMake(400, 0, 400, 300)
        styleMask:NSWindowStyleMaskBorderless backing:NSBackingStoreBuffered defer:NO];
    CGColorSpaceRef space = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    CGContextRef context = CGBitmapContextCreate(NULL, 800, 600, 8, 0, space, (CGBitmapInfo)kCGImageAlphaPremultipliedLast);
    CGContextSetRGBFillColor(context, 1, 0, 0, 1);
    CGContextFillRect(context, CGRectMake(0, 0, 400, 600));
    CGContextSetRGBFillColor(context, 0, 0, 1, 1);
    CGContextFillRect(context, CGRectMake(400, 0, 400, 600));
    id frozen = CFBridgingRelease(CGBitmapContextCreateImage(context));
    CGContextRelease(context);
    CGColorSpaceRelease(space);

    __block id output;
    __block SNPMarkupAction outputAction;
    NSDictionary *images = @{@(panel.windowNumber): frozen, @(other.windowNumber): frozen};
    CGRect selection = CGRectMake(20, 240, 40, 30);
    if (!SNPShowMarkupEditor(panel, @[other], selection, images,
                             ^(SNPMarkupAction action, CGImageRef image, NSArray *outlines,
                               NSArray *redactions, NSArray *texts, CGFloat imageShortSide, CGRect region) {
        outputAction = action;
        output = (__bridge id)image;
    })) return SNPTestFail(errBuf, errBufSize, "could not open the region editor");

    @try {
        SNPMarkupController *controller = activeMarkupController;
        SNPMarkupBackdropView *backdrop = (SNPMarkupBackdropView *)panel.contentView.subviews.firstObject;
        SNPRegionHandlesLayer *handles = [backdrop snpTestRegionHandles];
        SNPMarkupCanvasView *canvas = panel.contentView.subviews[1];
        CALayer *frozenLayer = backdrop.layer.sublayers.firstObject;
        CALayer *otherFrozenLayer = other.contentView.layer;
        if (frozenLayer.contents != frozen || otherFrozenLayer.contents != frozen) {
            return SNPTestFail(errBuf, errBufSize, "the frozen frame must remain visible on both displays");
        }
        if ([controller canAdjustRegion] || ![handles snpTestAllRegionHintsHidden]) {
            return SNPTestFail(errBuf, errBufSize, "resize hints must stay hidden before image arrives");
        }

        CGImageRef crop = SNPCopyDetachedRegionImage((__bridge CGImageRef)frozen, CGRectMake(40, 60, 80, 60));
        SNPSetMarkupImage(crop);
        CGImageRelease(crop);

        // Initial 40x30 selection: adjustable, corners visible (full-length arms), mid-edge capsules hidden (<48pt).
        if (![controller canAdjustRegion] || !SNPTestBackdropAllCornersVisible(handles, YES) ||
            !SNPTestBackdropMidHandlesVisible(handles, NO, NO) ||
            !SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeNone)) {
            return SNPTestFail(errBuf, errBufSize, "adjustable 40x30 region did not show expected resting handles");
        }
        CGSize initialArms = [handles snpTestCornerArmSize];
        if (fabs(initialArms.width - SNPRegionHandleCornerArmLength) > 0.01 || fabs(initialArms.height - SNPRegionHandleCornerArmLength) > 0.01) {
            return SNPTestFail(errBuf, errBufSize, "40x30 selection should use full-length corner arms");
        }

        // Hover coordinate-flip check: canvas top (y=29) maps to backdrop MaxY (~270); bottom (y=61) maps to MinY (~240).
        [canvas mouseMoved:SNPTestRegionMouse(NSEventTypeMouseMoved, canvas, NSMakePoint(40, 29))];
        if (!SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeTop) ||
            CGRectGetMidY([handles snpTestEdgeHighlightAtIndex:2].frame) < 268.0) {
            return SNPTestFail(errBuf, errBufSize, "hovering top edge did not highlight top bar at unflipped MaxY");
        }
        if (!NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion &&
            ![[handles snpTestEdgeHighlightAtIndex:2] animationForKey:SNPRegionEdgeHoverAnimation]) {
            return SNPTestFail(errBuf, errBufSize, "hovering a new edge did not fade in its highlight");
        }
        [canvas mouseMoved:SNPTestRegionMouse(NSEventTypeMouseMoved, canvas, NSMakePoint(19, 29))];
        if (!SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeTop | SNPMarkupResizeLeft) ||
            [handles snpTestCornerHandleAtIndex:0].lineWidth <= SNPRegionHandleThickness ||
            CGRectGetMaxY([handles snpTestCornerHandleAtIndex:0].frame) < 271.0) {
            return SNPTestFail(errBuf, errBufSize, "hovering top-left corner did not highlight both adjacent edges and corner");
        }
        if (!NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion &&
            ![[handles snpTestCornerHandleAtIndex:0] animationForKey:SNPRegionGripHoverAnimation]) {
            return SNPTestFail(errBuf, errBufSize, "hovering a corner did not animate its grip");
        }
        [canvas mouseMoved:SNPTestRegionMouse(NSEventTypeMouseMoved, canvas, NSMakePoint(40, 61))];
        if (!SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeBottom) ||
            CGRectGetMidY([handles snpTestEdgeHighlightAtIndex:3].frame) > 242.0) {
            return SNPTestFail(errBuf, errBufSize, "hovering bottom edge did not highlight bottom bar at unflipped MinY");
        }
        [canvas mouseMoved:SNPTestRegionMouse(NSEventTypeMouseMoved, canvas, NSMakePoint(40, 45))];
        if (!SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeNone)) {
            return SNPTestFail(errBuf, errBufSize, "hovering center move zone should not highlight resize edges");
        }
        [canvas mouseMoved:SNPTestRegionMouse(NSEventTypeMouseMoved, canvas, NSMakePoint(40, 29))];
        NSEvent *exitEvent = [NSEvent enterExitEventWithType:NSEventTypeMouseExited
                                                    location:[canvas convertPoint:NSMakePoint(40, 29) toView:nil]
                                               modifierFlags:0 timestamp:0 windowNumber:canvas.window.windowNumber
                                                     context:nil eventNumber:0 trackingNumber:0 userData:NULL];
        [canvas mouseExited:exitEvent];
        if (!SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeNone)) {
            return SNPTestFail(errBuf, errBufSize, "mouseExited did not clear edge hover highlight");
        }

        // Active tool hides all handles/highlights; exiting tool restores handles + hover.
        [canvas mouseMoved:SNPTestRegionMouse(NSEventTypeMouseMoved, canvas, NSMakePoint(40, 29))];
        [controller snpTestSetActiveTool:SNPMarkupToolRectangle];
        if ([controller canAdjustRegion] || ![handles snpTestAllRegionHintsHidden]) {
            return SNPTestFail(errBuf, errBufSize, "active tool did not hide resize handles and highlights");
        }
        [controller snpTestSetActiveTool:SNPMarkupToolNone];
        if (![controller canAdjustRegion] || !SNPTestBackdropAllCornersVisible(handles, YES) ||
            !SNPTestBackdropMidHandlesVisible(handles, NO, NO) ||
            !SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeTop)) {
            return SNPTestFail(errBuf, errBufSize, "exiting tool did not restore resize handles and hover state");
        }

        uint64_t scanID = ++nextRedactionSessionID;
        [controller snpTestSetRedactionSession:scanID];
        NSPoint start = NSMakePoint(30, 40);
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, start)];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, start)];
        if (!CGRectEqualToRect(canvas.imageRect, CGRectMake(20, 30, 40, 30))) {
            return SNPTestFail(errBuf, errBufSize, "single click moved the region");
        }

        [canvas snpTestAppendOutline:[[SNPMarkupOutline alloc] initWithBounds:CGRectMake(0, 0, 0.5, 0.5)
            strokeWidth:2 rgb:0x5145CD shape:SNPMarkupShapeRectangle]];
        if ([controller canAdjustRegion] || ![handles snpTestAllRegionHintsHidden]) {
            return SNPTestFail(errBuf, errBufSize, "outline did not lock the region and hide resize handles");
        }
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(59, 45))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(100, 45))];
        if (!CGRectEqualToRect(canvas.imageRect, CGRectMake(20, 30, 40, 30))) {
            return SNPTestFail(errBuf, errBufSize, "a marked region resized from its edge");
        }
        [canvas undoLastMarkup];
        if (!SNPTestBackdropAllCornersVisible(handles, YES) || !SNPTestBackdropMidHandlesVisible(handles, NO, NO)) {
            return SNPTestFail(errBuf, errBufSize, "undoing outline did not restore resize handles");
        }
        NSArray *results = @[[NSValue valueWithRect:CGRectMake(0.2, 0.2, 0.4, 0.4)]];
        SNPReceiveRedactionResultsOnMain(scanID, SNPRedactionScanSourceLocal, results, NO);
        if ([controller canAdjustRegion] || ![handles snpTestAllRegionHintsHidden]) {
            return SNPTestFail(errBuf, errBufSize, "single click invalidated active redaction, or the mask failed to lock the region and hide handles");
        }
        [canvas undoLastMarkup];
        if (![controller canAdjustRegion] || !SNPTestBackdropAllCornersVisible(handles, YES) ||
            !SNPTestBackdropMidHandlesVisible(handles, NO, NO)) {
            return SNPTestFail(errBuf, errBufSize, "undoing all marks did not unlock the region and restore resize handles");
        }

        CGRect original = canvas.imageRect;
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(40, 60))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(40, 30))];
        if (!CGRectEqualToRect(canvas.imageRect, CGRectMake(20, 29, 40, 2))) {
            return SNPTestFail(errBuf, errBufSize, "crossing dropped the minimum span or jumped away from the anchor");
        }
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(40, 17))];
        CGRect above = CGRectMake(20, 17, 40, 13);
        if (!CGRectEqualToRect(canvas.imageRect, above) ||
            !SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeTop)) {
            return SNPTestFail(errBuf, errBufSize, "dragging past the top did not flip the active edge");
        }
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(40, 17))];
        if (!CGRectEqualToRect(canvas.imageRect, above)) {
            return SNPTestFail(errBuf, errBufSize, "releasing a crossed edge reverted its crop");
        }
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(40, 17))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(40, 60))];
        if (!CGRectEqualToRect(canvas.imageRect, original)) {
            return SNPTestFail(errBuf, errBufSize, "dragging past the bottom did not restore the original crop");
        }

        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(20, 45))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(83, 45))];
        if (!CGRectEqualToRect(canvas.imageRect, CGRectMake(60, 30, 23, 30)) ||
            !SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeRight)) {
            return SNPTestFail(errBuf, errBufSize, "left edge did not cross the right edge");
        }
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(20, 45))];
        if (!CGRectEqualToRect(canvas.imageRect, original) ||
            !SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeLeft)) {
            return SNPTestFail(errBuf, errBufSize, "dragging back during the same gesture lost the original edge");
        }
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(20, 45))];

        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(60, 60))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(10, 15))];
        if (!CGRectEqualToRect(canvas.imageRect, CGRectMake(10, 15, 10, 15)) ||
            !SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeTop | SNPMarkupResizeLeft) ||
            [handles snpTestCornerArmSize].width >= SNPRegionHandleCornerArmLength) {
            return SNPTestFail(errBuf, errBufSize, "a corner drag did not flip both axes and fit grips to the narrow crop");
        }
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(60, 60))];
        if (!CGRectEqualToRect(canvas.imageRect, original)) {
            return SNPTestFail(errBuf, errBufSize, "a corner drag could not return across both axes");
        }

        NSPoint destination = NSMakePoint(410, 70);
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, start)];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, destination)];
        if (!SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeNone) ||
            [handles snpTestCornerHandleAtIndex:0].opacity >= 0.5f) {
            return SNPTestFail(errBuf, errBufSize, "moving the region should dim resize handles without edge highlights");
        }
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, destination)];
        if (!CGRectEqualToRect(canvas.imageRect, CGRectMake(360, 60, 40, 30)) || frozenLayer.contents != frozen) {
            return SNPTestFail(errBuf, errBufSize, "drag must move the fixed-size region within the frozen display");
        }
        if (!SNPTestBackdropAllCornersVisible(handles, YES) || !SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeNone)) {
            return SNPTestFail(errBuf, errBufSize, "releasing move drag outside panel did not restore resting handle emphasis");
        }

        if (CGRectGetMaxX([handles snpTestCornerHandleAtIndex:1].frame) >= CGRectGetMaxX(backdrop.bounds)) {
            return SNPTestFail(errBuf, errBufSize, "right corner grip was clipped at the display edge");
        }

        const struct {
            CGPoint start;
            CGPoint end;
            CGRect expected;
            SNPMarkupResizeEdges dragEdges;
            SNPMarkupResizeEdges postHoverEdges;
            BOOL expectVerticalMid;
            BOOL expectHorizontalMid;
            BOOL expectShortHorizArm;
            const char *failure;
        } adjustments[] = {
            { {360, 75}, {350.5, 75}, {{350.5, 60}, {49.5, 30}},
              SNPMarkupResizeLeft, SNPMarkupResizeLeft, NO, YES, NO, "left edge did not resize" },
            { {399.5, 75}, {382.5, 75}, {{350.5, 60}, {32.5, 30}},
              SNPMarkupResizeRight, SNPMarkupResizeRight, NO, NO, NO, "right edge did not resize" },
            { {366, 60}, {366, 52.5}, {{350.5, 52.5}, {32.5, 37.5}},
              SNPMarkupResizeTop, SNPMarkupResizeTop, NO, NO, NO, "top edge did not resize" },
            { {366, 90}, {366, 104}, {{350.5, 52.5}, {32.5, 51.5}},
              SNPMarkupResizeBottom, SNPMarkupResizeBottom, YES, NO, NO, "bottom edge did not resize" },
            { {349.5, 51.5}, {344.5, -10}, {{345.5, 0}, {37.5, 104}},
              SNPMarkupResizeTop | SNPMarkupResizeLeft, SNPMarkupResizeNone, YES, NO, NO, "corner did not resize both axes or clamp to display" },
        };
        for (NSUInteger i = 0; i < sizeof(adjustments) / sizeof(adjustments[0]); i++) {
            [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, adjustments[i].start)];
            [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, adjustments[i].end)];
            if (!SNPTestBackdropShowsOnlyHighlights(handles, adjustments[i].dragEdges)) {
                return SNPTestFail(errBuf, errBufSize, "dragging did not highlight active edge(s)/corner");
            }
            BOOL isTopLeftCornerDrag = adjustments[i].dragEdges == (SNPMarkupResizeTop | SNPMarkupResizeLeft);
            if (isTopLeftCornerDrag) {
                if (fabs([handles snpTestCornerHandleAtIndex:0].opacity - 1.0f) > 0.01f ||
                    [handles snpTestCornerHandleAtIndex:1].opacity >= 0.5f ||
                    [handles snpTestCornerHandleAtIndex:2].opacity >= 0.5f ||
                    [handles snpTestCornerHandleAtIndex:3].opacity >= 0.5f) {
                    return SNPTestFail(errBuf, errBufSize, "corner drag did not emphasize active corner and dim others");
                }
            } else {
                if ([handles snpTestCornerHandleAtIndex:0].opacity >= 0.5f) {
                    return SNPTestFail(errBuf, errBufSize, "edge drag did not dim non-active corner handles");
                }
            }
            [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, adjustments[i].end)];
            if (!CGRectEqualToRect(canvas.imageRect, adjustments[i].expected)) {
                return SNPTestFail(errBuf, errBufSize, adjustments[i].failure);
            }
            if (!SNPTestBackdropAllCornersVisible(handles, YES) ||
                !SNPTestBackdropShowsOnlyHighlights(handles, adjustments[i].postHoverEdges) ||
                !SNPTestBackdropMidHandlesVisible(handles, adjustments[i].expectVerticalMid, adjustments[i].expectHorizontalMid)) {
                return SNPTestFail(errBuf, errBufSize, "post-drag handle visibility or hover restoration did not match resized rect");
            }
            CGRect unflippedRect = [backdrop convertRect:canvas.imageRect fromView:canvas];
            CGFloat maxOutset = SNPRegionHandleOutset + SNPRegionHandleHighContrastActiveThickness / 2.0 + 0.01;
            CGRect maxAllowedBounds = CGRectInset(unflippedRect, -maxOutset, -maxOutset);
            for (NSUInteger h = 0; h < 4; h++) {
                CAShapeLayer *corner = [handles snpTestCornerHandleAtIndex:h];
                CGRect cornerInk = CGRectInset(corner.frame, -corner.lineWidth * 0.5, -corner.lineWidth * 0.5);
                if (!CGRectContainsRect(maxAllowedBounds, cornerInk)) {
                    return SNPTestFail(errBuf, errBufSize, "corner handle protruded past the resize hit band");
                }
                CALayer *mid = [handles snpTestEdgeHandleAtIndex:h];
                if (!mid.hidden && !CGRectContainsRect(maxAllowedBounds, mid.frame)) {
                    return SNPTestFail(errBuf, errBufSize, "mid-edge handle protruded past the resize hit band");
                }
            }
            CGSize armSize = [handles snpTestCornerArmSize];
            BOOL isShortHoriz = armSize.width < SNPRegionHandleCornerArmLength - 0.1;
            if (isShortHoriz != adjustments[i].expectShortHorizArm || fabs(armSize.height - SNPRegionHandleCornerArmLength) > 0.01) {
                return SNPTestFail(errBuf, errBufSize, "corner arm shortening rule did not match resized dimensions");
            }
        }

        SNPReceiveRedactionResultsOnMain(scanID, SNPRedactionScanSourceCloud, results, NO);
        if (canvas.hasVisibleMarkup) {
            return SNPTestFail(errBuf, errBufSize, "a scan for the old crop applied marks after the region moved");
        }
        [controller confirm];
        if (frozenLayer.contents || otherFrozenLayer.contents) {
            return SNPTestFail(errBuf, errBufSize, "frozen layers still retain display images after confirmation");
        }
        if (![handles snpTestAllRegionHintsHidden]) {
            return SNPTestFail(errBuf, errBufSize, "resize hints were not hidden after confirmation");
        }
        CGImageRef finalCrop = (__bridge CGImageRef)output;
        if (outputAction != SNPMarkupActionCopyImage || !finalCrop ||
            CGImageGetWidth(finalCrop) != 75 || CGImageGetHeight(finalCrop) != 208 ||
            CGImageGetBytesPerRow(finalCrop) >= CGImageGetBytesPerRow((__bridge CGImageRef)frozen)) {
            return SNPTestFail(errBuf, errBufSize, "confirmation did not deliver the expected crop size");
        }
        NSData *pixels = CFBridgingRelease(CGDataProviderCopyData(CGImageGetDataProvider(finalCrop)));
        const uint8_t *rgba = pixels.bytes;
        if (pixels.length < 4 || rgba[0] != 0 || rgba[2] != 255) {
            return SNPTestFail(errBuf, errBufSize, "confirmation returned pixels from the old crop");
        }

        // Window/menu capture (no frozen images) must never show resize handles or hover highlights.
        if (!SNPShowMarkupEditor(panel, @[other], selection, nil,
                                 ^(SNPMarkupAction action, CGImageRef image, NSArray *outlines,
                                   NSArray *redactions, NSArray *texts, CGFloat imageShortSide, CGRect region) {
            outputAction = action;
            output = (__bridge id)image;
        })) {
            return SNPTestFail(errBuf, errBufSize, "could not open non-adjustable window/menu editor");
        }
        SNPSetMarkupImage(finalCrop);
        SNPMarkupToolbarView *windowToolbar = panel.contentView.subviews[3];
        if (windowToolbar.undoButton.nextKeyView != windowToolbar.recognizeTextButton) {
            return SNPTestFail(errBuf, errBufSize, "undo must lead directly to text recognition");
        }
        if (!windowToolbar.scrollButton.hidden) {
            return SNPTestFail(errBuf, errBufSize, "a window capture must not offer region scrolling");
        }
        [windowToolbar layoutSubtreeIfNeeded];
        CGFloat expectedWidth = SNPMarkupToolbarStandardWidth - SNPMarkupButtonSize - SNPMarkupToolbarButtonSpacing;
        CGFloat gap = NSMinX(windowToolbar.cancelButton.frame) - NSMaxX(windowToolbar.translateButton.frame);
        if (NSWidth(windowToolbar.frame) != expectedWidth || gap != 2 * SNPMarkupToolbarDividerSpacing + 1) {
            return SNPTestFail(errBuf, errBufSize, "window toolbar reserved space for the hidden scroll button");
        }
        SNPMarkupBackdropView *windowBackdrop = (SNPMarkupBackdropView *)panel.contentView.subviews.firstObject;
        SNPMarkupCanvasView *windowCanvas = panel.contentView.subviews[1];
        [windowCanvas mouseMoved:SNPTestRegionMouse(NSEventTypeMouseMoved, windowCanvas, NSMakePoint(40, 29))];
        if ([activeMarkupController canAdjustRegion] || ![[windowBackdrop snpTestRegionHandles] snpTestAllRegionHintsHidden]) {
            return SNPTestFail(errBuf, errBufSize, "window/menu capture must keep resize handles and highlights hidden");
        }
        if (![windowToolbar.confirmButton sendAction:windowToolbar.confirmButton.action to:windowToolbar.confirmButton.target] ||
            outputAction != SNPMarkupActionCopyImage || !output ||
            CGImageGetWidth((__bridge CGImageRef)output) != 75 || CGImageGetHeight((__bridge CGImageRef)output) != 208) {
            return SNPTestFail(errBuf, errBufSize, "copy action did not deliver the full screenshot");
        }
        return 0;
    } @finally {
        SNPCancelMarkupEditor();
    }
}

int SNPTestMarkupSizeBadge(char *errBuf, size_t errBufSize) {
    if (!SNPTestSelectionSizeBadge()) {
        return SNPTestFail(errBuf, errBufSize, "phase 1 selection size badge checks failed");
    }

    SNPTestRegionPanel *panel = [[SNPTestRegionPanel alloc] initWithContentRect:CGRectMake(0, 0, 400, 300)
        styleMask:NSWindowStyleMaskBorderless backing:NSBackingStoreBuffered defer:NO];
    CGColorSpaceRef space = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    CGContextRef context = CGBitmapContextCreate(NULL, 800, 600, 8, 0, space, (CGBitmapInfo)kCGImageAlphaPremultipliedLast);
    CGContextSetRGBFillColor(context, 0.2, 0.3, 0.4, 1);
    CGContextFillRect(context, CGRectMake(0, 0, 800, 600));
    id frozen = CFBridgingRelease(CGBitmapContextCreateImage(context));
    CGContextRelease(context);
    CGColorSpaceRelease(space);

    // 1. Mid-screen manual selection: badge stays outside above top-left, updates live on resize,
    //    and stays visible even while a markup tool is active/dragging.
    NSDictionary *images = @{@(panel.windowNumber): frozen};
    CGRect selection = CGRectMake(60, 120, 100, 80); // flipped y = 300 - (120 + 80) = 100, pixels = 200x160
    __block CGRect scrolledRegion = CGRectZero;
    if (!SNPShowMarkupEditor(panel, @[], selection, images,
                             ^(SNPMarkupAction action, CGImageRef image, NSArray *outlines,
                               NSArray *redactions, NSArray *texts, CGFloat imageShortSide, CGRect region) {
        if (action == SNPMarkupActionScroll && image && CGImageGetWidth(image) == 250 &&
            CGImageGetHeight(image) == 160 && !outlines.count && !redactions.count && !texts.count) {
            scrolledRegion = region;
        }
    })) {
        return SNPTestFail(errBuf, errBufSize, "could not open markup editor for size badge test");
    }

    @try {
        SNPMarkupController *controller = activeMarkupController;
        SNPMarkupCanvasView *canvas = panel.contentView.subviews[1];
        SNPMarkupToolbarView *toolbar = panel.contentView.subviews[3];
        CAAnimation *entrance = [toolbar.layer animationForKey:@"motion.toolbar"];
        if (!entrance || fabs(entrance.duration - (SNPReducedMotion() ? 0.12 : 0.4)) > 0.001 ||
            !CATransform3DIsIdentity(toolbar.layer.transform)) {
            return SNPTestFail(errBuf, errBufSize, "toolbar entrance changed final geometry or timing");
        }
        if (toolbar.scrollButton.hidden || toolbar.scrollButton.enabled) {
            return SNPTestFail(errBuf, errBufSize, "scroll must wait for the region image");
        }
        SNPSelectionSizeBadgeView *badge = (SNPSelectionSizeBadgeView *)panel.contentView.subviews[2];
        if (![badge isKindOfClass:SNPSelectionSizeBadgeView.class]) {
            return SNPTestFail(errBuf, errBufSize, "size badge subview missing in markup editor");
        }
        if (badge.hidden || ![badge.displayText isEqualToString:@"200 \u00D7 160"]) {
            return SNPTestFail(errBuf, errBufSize, "initial phase 2 badge did not show 200 x 160 before image arrived");
        }
        if (CGRectGetMaxY(badge.frame) > CGRectGetMinY(canvas.imageRect)) {
            return SNPTestFail(errBuf, errBufSize, "mid-screen badge should sit outside above the selection");
        }

        CGImageRef crop = SNPCopyDetachedRegionImage((__bridge CGImageRef)frozen, CGRectMake(120, 200, 200, 160));
        SNPSetMarkupImage(crop);
        CGImageRelease(crop);
        if (badge.hidden || ![badge.displayText isEqualToString:@"200 \u00D7 160"]) {
            return SNPTestFail(errBuf, errBufSize, "phase 2 badge did not preserve 200 x 160 after image arrived");
        }

        // Resize right edge +25pt (+50px) and verify live update during drag and after mouseUp.
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(160, 140))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(185, 140))];
        if (badge.hidden || ![badge.displayText isEqualToString:@"250 \u00D7 160"]) {
            return SNPTestFail(errBuf, errBufSize, "badge did not update live to 250 x 160 while resizing");
        }
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(185, 140))];
        if (badge.hidden || ![badge.displayText isEqualToString:@"250 \u00D7 160"]) {
            return SNPTestFail(errBuf, errBufSize, "badge did not keep 250 x 160 after committing resize");
        }

        if (!toolbar.scrollButton.enabled) {
            return SNPTestFail(errBuf, errBufSize, "resized region should allow scrolling");
        }
        if ([toolbar.layer animationForKey:@"motion.toolbar"]) {
            return SNPTestFail(errBuf, errBufSize, "drag must stop toolbar motion");
        }
        [toolbar.rectangleButton.cell setHighlighted:YES];
        CAAnimation *press = [toolbar.rectangleButton.layer animationForKey:@"motion.press"];
        [toolbar.rectangleButton.cell setHighlighted:NO];
        CAAnimation *releaseMotion = [toolbar.rectangleButton.layer animationForKey:@"motion.press"];
        if (SNPReducedMotion() ? (press || releaseMotion) :
            (!press || !releaseMotion || fabs(press.duration - 0.1) > 0.001 || fabs(releaseMotion.duration - 0.32) > 0.001)) {
            return SNPTestFail(errBuf, errBufSize, "button press/release did not honor motion policy");
        }
        [toolbar updateForActiveTool:SNPMarkupToolRectangle hasMarkup:NO];
        [toolbar updateForActiveTool:SNPMarkupToolCircle hasMarkup:NO];
        if (toolbar.rectangleButton.accentSelected || !toolbar.circleButton.accentSelected ||
            [toolbar.rectangleButton.layer animationForKey:@"motion.select"] ||
            [toolbar.rectangleButton.layer animationForKey:@"motion.deselect"] ||
            [toolbar.circleButton.layer animationForKey:@"motion.select"] ||
            [toolbar.circleButton.layer animationForKey:@"motion.deselect"]) {
            return SNPTestFail(errBuf, errBufSize, "primary tool switching must change color without animating either icon");
        }
        // Outside badge remains visible while dragging a rectangle annotation.
        [controller snpTestSetActiveTool:SNPMarkupToolRectangle];
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(80, 120))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(140, 160))];
        if (badge.hidden) {
            return SNPTestFail(errBuf, errBufSize, "outside size badge should stay visible while drawing markup");
        }
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(140, 160))];
        SNPMarkupOutline *original = canvas.outlinesForConfirmation.lastObject;
        [controller snpTestSetActiveTool:SNPMarkupToolPen];
        NSPoint border = NSMakePoint(110, 120);
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, border)];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, border)];
        SNPMarkupStyleStripView *style = (id)[controller activeSecondaryStrip];
        if (!original || ![style isKindOfClass:SNPMarkupStyleStripView.class] || style.hidden ||
            !toolbar.rectangleButton.accentSelected || style.selectedStrokeWidth != original.strokeWidth ||
            style.selectedColorRGB != original.rgb || canvas.outlinesForConfirmation.lastObject != original) {
            return SNPTestFail(errBuf, errBufSize, "selecting a shape must reopen its style strip without editing it");
        }
        [controller snpTestSetActiveTool:SNPMarkupToolNone];
        [controller scrollCaptureAction:nil];
        if (toolbar.scrollButton.enabled || activeMarkupController != controller) {
            return SNPTestFail(errBuf, errBufSize, "scroll must not discard annotations");
        }
        [controller undoMarkupAction:nil];
        [controller scrollCaptureAction:nil];
        if (activeMarkupController || !CGRectEqualToRect(scrolledRegion, CGRectMake(60, 100, 125, 80))) {
            return SNPTestFail(errBuf, errBufSize, "scroll must use the final region in top-left display coordinates");
        }
    } @finally {
        SNPCancelMarkupEditor();
    }

    // 2. Fullscreen selection forces badge inside top-left: stays visible at rest, hides during markup drag,
    //    and reappears when drag ends.
    CGRect fullscreen = CGRectMake(0, 0, 400, 300);
    if (!SNPShowMarkupEditor(panel, @[], fullscreen, images,
                             ^(SNPMarkupAction action, CGImageRef image, NSArray *outlines,
                               NSArray *redactions, NSArray *texts, CGFloat imageShortSide, CGRect region) {
        (void)action; (void)image; (void)outlines; (void)redactions; (void)texts; (void)imageShortSide;
    })) {
        return SNPTestFail(errBuf, errBufSize, "could not open fullscreen markup editor for size badge test");
    }

    @try {
        SNPMarkupController *controller = activeMarkupController;
        SNPMarkupCanvasView *canvas = panel.contentView.subviews[1];
        SNPSelectionSizeBadgeView *badge = (SNPSelectionSizeBadgeView *)panel.contentView.subviews[2];
        CGImageRef crop = SNPCopyDetachedRegionImage((__bridge CGImageRef)frozen, CGRectMake(0, 0, 800, 600));
        SNPSetMarkupImage(crop);
        CGImageRelease(crop);

        if (badge.hidden || ![badge.displayText isEqualToString:@"800 \u00D7 600"]) {
            return SNPTestFail(errBuf, errBufSize, "fullscreen badge did not show 800 x 600");
        }
        if (!CGRectContainsRect(canvas.imageRect, badge.frame)) {
            return SNPTestFail(errBuf, errBufSize, "fullscreen badge should fall back inside the selection");
        }

        [controller snpTestSetActiveTool:SNPMarkupToolRectangle];
        if (badge.hidden) {
            return SNPTestFail(errBuf, errBufSize, "fullscreen badge should stay visible before drawing begins");
        }
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(40, 40))];
        if (!badge.hidden) {
            return SNPTestFail(errBuf, errBufSize, "inside-selection badge did not hide while drawing markup");
        }
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(120, 120))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(120, 120))];
        if (badge.hidden) {
            return SNPTestFail(errBuf, errBufSize, "inside-selection badge did not reappear after drawing ended");
        }
        return 0;
    } @finally {
        SNPCancelMarkupEditor();
    }
}

@interface SNPTestKeyWindow : NSWindow
@end

@implementation SNPTestKeyWindow
- (BOOL)canBecomeKeyWindow { return YES; }
@end

typedef struct {
    BOOL valid;
    int minX;
    int maxX;
    int minY;
    int maxY;
    int pixelCount;
} SNPTestPixelBounds;

static SNPTestPixelBounds SNPTestEmptyPixelBounds(void) {
    SNPTestPixelBounds b = { NO, INT_MAX, -1, INT_MAX, -1, 0 };
    return b;
}

static void SNPTestIncludePixel(SNPTestPixelBounds *b, int x, int y) {
    b->valid = YES;
    if (x < b->minX) b->minX = x;
    if (x > b->maxX) b->maxX = x;
    if (y < b->minY) b->minY = y;
    if (y > b->maxY) b->maxY = y;
    b->pixelCount++;
}

static NSBitmapImageRep *SNPTestRenderViewToWhiteBitmap(NSView *view, NSSize size) {
    NSInteger w = (NSInteger)ceil(size.width);
    NSInteger h = (NSInteger)ceil(size.height);
    NSBitmapImageRep *rep = [[NSBitmapImageRep alloc] initWithBitmapDataPlanes:NULL
                                                                    pixelsWide:w
                                                                    pixelsHigh:h
                                                                 bitsPerSample:8
                                                               samplesPerPixel:4
                                                                      hasAlpha:YES
                                                                      isPlanar:NO
                                                                colorSpaceName:NSCalibratedRGBColorSpace
                                                                   bytesPerRow:0
                                                                  bitsPerPixel:0];
    rep.size = NSMakeSize(w, h);
    NSGraphicsContext *ctx = [NSGraphicsContext graphicsContextWithBitmapImageRep:rep];
    [NSGraphicsContext saveGraphicsState];
    [NSGraphicsContext setCurrentContext:ctx];
    [[NSColor whiteColor] setFill];
    NSRectFill(NSMakeRect(0, 0, w, h));
    [NSGraphicsContext restoreGraphicsState];
    [view cacheDisplayInRect:NSMakeRect(0, 0, w, h) toBitmapImageRep:rep];
    return rep;
}

static NSBitmapImageRep *SNPTestRenderEditorAtCanvasOrigin(SNPMarkupTextEditorView *editor, NSSize canvasSize) {
    NSInteger w = (NSInteger)ceil(canvasSize.width);
    NSInteger h = (NSInteger)ceil(canvasSize.height);
    NSBitmapImageRep *rep = [[NSBitmapImageRep alloc] initWithBitmapDataPlanes:NULL
                                                                    pixelsWide:w
                                                                    pixelsHigh:h
                                                                 bitsPerSample:8
                                                               samplesPerPixel:4
                                                                      hasAlpha:YES
                                                                      isPlanar:NO
                                                                colorSpaceName:NSCalibratedRGBColorSpace
                                                                   bytesPerRow:0
                                                                  bitsPerPixel:0];
    rep.size = NSMakeSize(w, h);
    NSGraphicsContext *ctx = [NSGraphicsContext graphicsContextWithBitmapImageRep:rep];
    [NSGraphicsContext saveGraphicsState];
    [NSGraphicsContext setCurrentContext:ctx];
    [[NSColor whiteColor] setFill];
    NSRectFill(NSMakeRect(0, 0, w, h));
    [NSGraphicsContext restoreGraphicsState];

    NSRect frame = editor.frame;
    NSBitmapImageRep *editorRep = SNPTestRenderViewToWhiteBitmap(editor, frame.size);
    [NSGraphicsContext saveGraphicsState];
    [NSGraphicsContext setCurrentContext:ctx];
    // Draw editorRep into flipped top-left position inside unflipped bitmap context.
    NSRect dst = NSMakeRect(NSMinX(frame), (CGFloat)h - NSMaxY(frame), NSWidth(frame), NSHeight(frame));
    [editorRep drawInRect:dst];
    [NSGraphicsContext restoreGraphicsState];
    return rep;
}

static void SNPTestMeasureActiveCanvasPixels(NSBitmapImageRep *fullRep,
                                             NSBitmapImageRep *editorOnlyRep,
                                             SNPTestPixelBounds *outBorder,
                                             SNPTestPixelBounds *outSelection,
                                             SNPTestPixelBounds *outInk) {
    SNPTestPixelBounds border = SNPTestEmptyPixelBounds();
    SNPTestPixelBounds sel = SNPTestEmptyPixelBounds();
    SNPTestPixelBounds ink = SNPTestEmptyPixelBounds();
    NSInteger w = fullRep.pixelsWide;
    NSInteger h = fullRep.pixelsHigh;
    const uint8_t *fullData = fullRep.bitmapData;
    const uint8_t *edData = editorOnlyRep.bitmapData;
    NSInteger fullBpr = fullRep.bytesPerRow;
    NSInteger edBpr = editorOnlyRep.bytesPerRow;
    for (NSInteger y = 0; y < h; y++) {
        const uint8_t *fpRow = fullData + y * fullBpr;
        const uint8_t *epRow = edData + y * edBpr;
        for (NSInteger x = 0; x < w; x++) {
            const uint8_t *fp = fpRow + x * 4;
            const uint8_t *ep = epRow + x * 4;
            int dr = abs((int)fp[0] - (int)ep[0]);
            int dg = abs((int)fp[1] - (int)ep[1]);
            int db = abs((int)fp[2] - (int)ep[2]);
            if (dr > 12 || dg > 12 || db > 12) {
                SNPTestIncludePixel(&border, (int)x, (int)y);
            }
            int er = ep[0], eg = ep[1], eb = ep[2];
            BOOL isWhite = (er > 246 && eg > 246 && eb > 246);
            BOOL isRedInk = (er > 165 && (er - eg) > 55 && (er - eb) > 45);
            if (isRedInk) {
                SNPTestIncludePixel(&ink, (int)x, (int)y);
            } else if (!isWhite) {
                // Any non-white, non-red-ink pixel painted by NSTextView during selectAll is selection highlight
                // (ignoring faint pink antialiased edge pixels of red ink on white).
                BOOL isPinkAntiAlias = (er >= eg + 8 && er >= eb + 8 && er > 180);
                if (!isPinkAntiAlias) {
                    SNPTestIncludePixel(&sel, (int)x, (int)y);
                }
            }
        }
    }
    if (outBorder) *outBorder = border;
    if (outSelection) *outSelection = sel;
    if (outInk) *outInk = ink;
}

static void SNPTestMeasureCommittedCanvasPixels(NSBitmapImageRep *rep,
                                                SNPTestPixelBounds *outBorder,
                                                SNPTestPixelBounds *outInk) {
    SNPTestPixelBounds border = SNPTestEmptyPixelBounds();
    SNPTestPixelBounds ink = SNPTestEmptyPixelBounds();
    NSInteger w = rep.pixelsWide;
    NSInteger h = rep.pixelsHigh;
    const uint8_t *data = rep.bitmapData;
    NSInteger bpr = rep.bytesPerRow;
    for (NSInteger y = 0; y < h; y++) {
        const uint8_t *row = data + y * bpr;
        for (NSInteger x = 0; x < w; x++) {
            const uint8_t *p = row + x * 4;
            int r = p[0], g = p[1], b = p[2];
            if (r > 246 && g > 246 && b > 246) continue;
            BOOL isRedInk = (r > 165 && (r - g) > 55 && (r - b) > 45);
            BOOL isIndigoBorder = (b > r + 15 && b > g + 15);
            if (isRedInk) {
                SNPTestIncludePixel(&ink, (int)x, (int)y);
            } else if (isIndigoBorder) {
                SNPTestIncludePixel(&border, (int)x, (int)y);
            }
        }
    }
    if (outBorder) *outBorder = border;
    if (outInk) *outInk = ink;
}

static int SNPTestTextPresentationGeometry(char *errBuf, size_t errBufSize) {
    NSSize canvasSize = NSMakeSize(760.0, 420.0);
    SNPTestKeyWindow *win = [[SNPTestKeyWindow alloc] initWithContentRect:NSMakeRect(-2400.0, -2400.0, canvasSize.width, canvasSize.height)
                                                                styleMask:NSWindowStyleMaskBorderless
                                                                  backing:NSBackingStoreBuffered
                                                                    defer:NO];
    win.appearance = [NSAppearance appearanceNamed:NSAppearanceNameAqua];
    SNPMarkupCanvasView *canvas = [[SNPMarkupCanvasView alloc] initWithFrame:NSMakeRect(0, 0, canvasSize.width, canvasSize.height)];
    canvas.appearance = win.appearance;
    canvas.imageRect = CGRectMake(30.0, 30.0, 700.0, 360.0);
    win.contentView = canvas;
    canvas.activeTool = SNPMarkupToolText;

    NSMutableArray<NSString *> *families = [NSMutableArray arrayWithObject:@""];
    NSArray<NSString *> *available = NSFontManager.sharedFontManager.availableFontFamilies;
    if ([available containsObject:@"Hiragino Sans"]) {
        [families addObject:@"Hiragino Sans"];
    }
    if ([available containsObject:@"PingFang SC"]) {
        [families addObject:@"PingFang SC"];
    }

    NSArray<NSNumber *> *sizes = @[@24.0, @72.0];
    NSArray<NSString *> *samples = @[@"啊舒服 12412", @"啊舒服撒发", @"Hello 世界\n第二行 gyp"];

    for (NSString *family in families) {
        for (NSNumber *sizeNum in sizes) {
            CGFloat fontSize = sizeNum.doubleValue;
            for (NSString *sample in samples) {
                [canvas applyTextFontFamilyChoice:family];
                [canvas applyTextFontSizeChoice:fontSize];
                [canvas applyTextColorChoice:0xEB3741];
                [canvas beginNewTextEditingAtViewPoint:CGPointMake(80.0, 120.0)];

                SNPMarkupTextEditorView *editor = nil;
                for (NSView *sub in canvas.subviews) {
                    if ([sub isKindOfClass:[SNPMarkupTextEditorView class]]) {
                        editor = (SNPMarkupTextEditorView *)sub;
                        break;
                    }
                }
                if (!editor) return SNPTestFail(errBuf, errBufSize, "text editor missing during geometry test");

                // Use a deterministic high-contrast blue selection color in offscreen non-active window
                // while still exercising NSTextView's native selection layout and painting pipeline.
                editor.selectedTextAttributes = @{
                    NSBackgroundColorAttributeName: [NSColor colorWithSRGBRed:0.40 green:0.70 blue:0.98 alpha:1.0],
                    NSForegroundColorAttributeName: [NSColor colorWithSRGBRed:0xEB / 255.0 green:0x37 / 255.0 blue:0x41 / 255.0 alpha:1.0],
                };
                // 1. Active edit (unselected, caret at end): verify caret & glyph containment.
                editor.string = sample;
                [editor didChangeText];
                [win makeFirstResponder:editor];
                editor.selectedRange = NSMakeRange(editor.string.length, 0);

                NSBitmapImageRep *unselectedFullRep = SNPTestRenderViewToWhiteBitmap(canvas, canvasSize);
                NSBitmapImageRep *unselectedEdRep = SNPTestRenderEditorAtCanvasOrigin(editor, canvasSize);
                SNPTestPixelBounds unselBorder, unselSel, unselInk;
                SNPTestMeasureActiveCanvasPixels(unselectedFullRep, unselectedEdRep, &unselBorder, &unselSel, &unselInk);
                (void)unselSel;

                // 2. Active edit (Select All): exercise native TextKit selection painting under border.
                [editor selectAll:nil];

                NSBitmapImageRep *fullRep = SNPTestRenderViewToWhiteBitmap(canvas, canvasSize);
                NSBitmapImageRep *edRep = SNPTestRenderEditorAtCanvasOrigin(editor, canvasSize);
                SNPTestPixelBounds border, sel, editInk;
                SNPTestMeasureActiveCanvasPixels(fullRep, edRep, &border, &sel, &editInk);

                const char *famName = family.length ? family.UTF8String : "System";
                const char *txtName = [sample stringByReplacingOccurrencesOfString:@"\n" withString:@"\\n"].UTF8String;

                if (!unselBorder.valid || !unselInk.valid || !border.valid || !sel.valid || !editInk.valid) {
                    char msg[256];
                    snprintf(msg, sizeof(msg), "missing rendered pixels for %s %.0f '%s' (uB=%d uI=%d border=%d sel=%d ink=%d)",
                             famName, fontSize, txtName, unselBorder.valid, unselInk.valid, border.valid, sel.valid, editInk.valid);
                    return SNPTestFail(errBuf, errBufSize, msg);
                }
                if (abs(editInk.minY - unselInk.minY) > 1 || abs(editInk.maxY - unselInk.maxY) > 1 ||
                    abs(editInk.minX - unselInk.minX) > 1 || abs(editInk.maxX - unselInk.maxX) > 1 ||
                    abs(border.minY - unselBorder.minY) > 1 || abs(border.maxY - unselBorder.maxY) > 1) {
                    char msg[256];
                    snprintf(msg, sizeof(msg),
                             "text or outline shifted when toggling select-all for %s %.0f '%s'",
                             famName, fontSize, txtName);
                    return SNPTestFail(errBuf, errBufSize, msg);
                }
                if (sel.minY <= border.minY || sel.maxY >= border.maxY ||
                    sel.minX <= border.minX || sel.maxX >= border.maxX) {
                    char msg[256];
                    snprintf(msg, sizeof(msg),
                             "selection highlight [%d..%d, %d..%d] escapes focus border [%d..%d, %d..%d] for %s %.0f '%s'",
                             sel.minX, sel.maxX, sel.minY, sel.maxY,
                             border.minX, border.maxX, border.minY, border.maxY,
                             famName, fontSize, txtName);
                    return SNPTestFail(errBuf, errBufSize, msg);
                }
                int topSelGap = sel.minY - border.minY;
                int botSelGap = border.maxY - sel.maxY;
                if (abs(topSelGap - botSelGap) > 2) {
                    char msg[256];
                    snprintf(msg, sizeof(msg),
                             "asymmetric selection-to-border vertical padding (top=%d bot=%d) for %s %.0f '%s'",
                             topSelGap, botSelGap, famName, fontSize, txtName);
                    return SNPTestFail(errBuf, errBufSize, msg);
                }
                if (editInk.minY < border.minY + 1 || editInk.maxY > border.maxY - 1) {
                    char msg[256];
                    snprintf(msg, sizeof(msg),
                             "glyph ink [%d..%d] touches/escapes focus border [%d..%d] for %s %.0f '%s'",
                             editInk.minY, editInk.maxY, border.minY, border.maxY,
                             famName, fontSize, txtName);
                    return SNPTestFail(errBuf, errBufSize, msg);
                }
                // Single-line mixed CJK+digits should sit intuitively centered inside the selection highlight and border.
                if ([sample isEqualToString:@"啊舒服 12412"]) {
                    int topInkGap = editInk.minY - border.minY;
                    int botInkGap = border.maxY - editInk.maxY;
                    int maxSkew = MAX(4, (int)ceil((border.maxY - border.minY) * 0.12));
                    if (abs(topInkGap - botInkGap) > maxSkew) {
                        char msg[256];
                        snprintf(msg, sizeof(msg),
                                 "glyphs poorly centered inside border (top=%d bot=%d, maxSkew=%d) for %s %.0f '%s'",
                                 topInkGap, botInkGap, maxSkew, famName, fontSize, txtName);
                        return SNPTestFail(errBuf, errBufSize, msg);
                    }
                }

                // Verify native caret / line fragment geometry (start & end) agrees with outline and stays contained.
                NSLayoutManager *lm = editor.layoutManager;
                [lm ensureLayoutForTextContainer:editor.textContainer];
                NSRange allGlyphs = [lm glyphRangeForTextContainer:editor.textContainer];
                NSRect startCaretRect = [lm boundingRectForGlyphRange:NSMakeRange(0, 1) inTextContainer:editor.textContainer];
                NSRect endCaretRect = [lm boundingRectForGlyphRange:NSMakeRange(NSMaxRange(allGlyphs) - 1, 1) inTextContainer:editor.textContainer];
                NSRect startCaretCanvas = [canvas convertRect:startCaretRect fromView:editor];
                NSRect endCaretCanvas = [canvas convertRect:endCaretRect fromView:editor];
                NSRect outlineInCanvas = [canvas convertRect:[editor focusOutlineRect] fromView:editor];
                if (NSMinY(startCaretCanvas) < NSMinY(outlineInCanvas) - 0.5 ||
                    NSMaxY(startCaretCanvas) > NSMaxY(outlineInCanvas) + 0.5 ||
                    NSMinY(endCaretCanvas) < NSMinY(outlineInCanvas) - 0.5 ||
                    NSMaxY(endCaretCanvas) > NSMaxY(outlineInCanvas) + 0.5) {
                    char msg[256];
                    snprintf(msg, sizeof(msg),
                             "caret/line rect [%.1f..%.1f]/[%.1f..%.1f] disagrees with focus outline [%.1f..%.1f] for %s %.0f '%s'",
                             NSMinY(startCaretCanvas), NSMaxY(startCaretCanvas),
                             NSMinY(endCaretCanvas), NSMaxY(endCaretCanvas),
                             NSMinY(outlineInCanvas), NSMaxY(outlineInCanvas),
                             famName, fontSize, txtName);
                    return SNPTestFail(errBuf, errBufSize, msg);
                }

                // Commit with Return and verify zero visible text jump & outline jump!
                [canvas commitActiveTextEditing];
                NSBitmapImageRep *commitRep = SNPTestRenderViewToWhiteBitmap(canvas, canvasSize);
                SNPTestPixelBounds commitBorder, commitInk;
                SNPTestMeasureCommittedCanvasPixels(commitRep, &commitBorder, &commitInk);
                if (!commitBorder.valid || !commitInk.valid) {
                    char msg[256];
                    snprintf(msg, sizeof(msg), "committed render missing pixels for %s %.0f '%s'",
                             famName, fontSize, txtName);
                    return SNPTestFail(errBuf, errBufSize, msg);
                }
                if (abs(commitInk.minY - editInk.minY) > 1 || abs(commitInk.maxY - editInk.maxY) > 1 ||
                    abs(commitInk.minX - editInk.minX) > 1 || abs(commitInk.maxX - editInk.maxX) > 1) {
                    char msg[256];
                    snprintf(msg, sizeof(msg),
                             "text jumped on commit: edit=[%d..%d, %d..%d] commit=[%d..%d, %d..%d] for %s %.0f '%s'",
                             editInk.minX, editInk.maxX, editInk.minY, editInk.maxY,
                             commitInk.minX, commitInk.maxX, commitInk.minY, commitInk.maxY,
                             famName, fontSize, txtName);
                    return SNPTestFail(errBuf, errBufSize, msg);
                }
                if (abs(commitBorder.minY - border.minY) > 1 || abs(commitBorder.maxY - border.maxY) > 1 ||
                    abs(commitBorder.minX - border.minX) > 1 || abs(commitBorder.maxX - border.maxX) > 1) {
                    char msg[256];
                    snprintf(msg, sizeof(msg),
                             "outline jumped on commit: edit=[%d..%d, %d..%d] commit=[%d..%d, %d..%d] for %s %.0f '%s'",
                             border.minX, border.maxX, border.minY, border.maxY,
                             commitBorder.minX, commitBorder.maxX, commitBorder.minY, commitBorder.maxY,
                             famName, fontSize, txtName);
                    return SNPTestFail(errBuf, errBufSize, msg);
                }

                // Verify flattened 2x Retina export aligns with committed canvas overlay.
                NSArray<SNPMarkupTextAnnotation *> *annotations = [canvas textAnnotationsForConfirmation];
                if (annotations.count != 1) {
                    return SNPTestFail(errBuf, errBufSize, "expected 1 committed annotation during geometry test");
                }
                size_t expW = (size_t)(CGRectGetWidth(canvas.imageRect) * 2.0);
                size_t expH = (size_t)(CGRectGetHeight(canvas.imageRect) * 2.0);
                CGColorSpaceRef sRGB = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
                CGContextRef expCtx = CGBitmapContextCreate(NULL, expW, expH, 8, 0, sRGB,
                                                            kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big);
                CGContextSetRGBFillColor(expCtx, 1.0, 1.0, 1.0, 1.0);
                CGContextFillRect(expCtx, CGRectMake(0, 0, expW, expH));
                BOOL drewExport = SNPDrawMarkupTextAnnotations(expCtx, sRGB, CGSizeMake(expW, expH), 2.0, annotations);
                CGColorSpaceRelease(sRGB);
                if (!drewExport) {
                    CGContextRelease(expCtx);
                    return SNPTestFail(errBuf, errBufSize, "SNPDrawMarkupTextAnnotations failed during geometry test");
                }
                const uint8_t *expData = CGBitmapContextGetData(expCtx);
                size_t expBpr = CGBitmapContextGetBytesPerRow(expCtx);
                SNPTestPixelBounds expInk = SNPTestEmptyPixelBounds();
                for (size_t y = 0; y < expH; y++) {
                    const uint8_t *row = expData + y * expBpr;
                    for (size_t x = 0; x < expW; x++) {
                        const uint8_t *p = row + x * 4;
                        if (p[0] > 165 && ((int)p[0] - (int)p[1]) > 55 && ((int)p[0] - (int)p[2]) > 45) {
                            SNPTestIncludePixel(&expInk, (int)x, (int)y);
                        }
                    }
                }
                CGContextRelease(expCtx);
                if (!expInk.valid) {
                    return SNPTestFail(errBuf, errBufSize, "flattened export produced no red ink pixels");
                }
                // Convert 2x export coords back to canvas point coords (+imageRect.origin).
                double expMinX = expInk.minX / 2.0 + CGRectGetMinX(canvas.imageRect);
                double expMaxX = expInk.maxX / 2.0 + CGRectGetMinX(canvas.imageRect);
                double expMinY = expInk.minY / 2.0 + CGRectGetMinY(canvas.imageRect);
                double expMaxY = expInk.maxY / 2.0 + CGRectGetMinY(canvas.imageRect);
                if (fabs(expMinY - commitInk.minY) > 1.5 || fabs(expMaxY - commitInk.maxY) > 1.5 ||
                    fabs(expMinX - commitInk.minX) > 1.5 || fabs(expMaxX - commitInk.maxX) > 1.5) {
                    char msg[256];
                    snprintf(msg, sizeof(msg),
                             "export misaligned with committed overlay: exp=[%.1f..%.1f, %.1f..%.1f] commit=[%d..%d, %d..%d] for %s %.0f '%s'",
                             expMinX, expMaxX, expMinY, expMaxY,
                             commitInk.minX, commitInk.maxX, commitInk.minY, commitInk.maxY,
                             famName, fontSize, txtName);
                    return SNPTestFail(errBuf, errBufSize, msg);
                }

                // Re-enter edit mode on the committed annotation and verify zero jump.
                [canvas snpTestBeginReEditSelectedText];
                NSBitmapImageRep *reeditFullRep = SNPTestRenderViewToWhiteBitmap(canvas, canvasSize);
                NSBitmapImageRep *reeditEdRep = SNPTestRenderEditorAtCanvasOrigin(editor, canvasSize);
                SNPTestPixelBounds reeditBorder, reeditSel, reeditInk;
                SNPTestMeasureActiveCanvasPixels(reeditFullRep, reeditEdRep, &reeditBorder, &reeditSel, &reeditInk);
                (void)reeditSel;
                if (!reeditBorder.valid || !reeditInk.valid ||
                    abs(reeditInk.minY - commitInk.minY) > 1 || abs(reeditInk.maxY - commitInk.maxY) > 1 ||
                    abs(reeditBorder.minY - commitBorder.minY) > 1 || abs(reeditBorder.maxY - commitBorder.maxY) > 1) {
                    char msg[256];
                    snprintf(msg, sizeof(msg),
                             "re-edit shifted text or outline for %s %.0f '%s'",
                             famName, fontSize, txtName);
                    return SNPTestFail(errBuf, errBufSize, msg);
                }
                [canvas cancelActiveTextEditing];
                [canvas deleteSelectedText];
            }
        }
    }

    // Trailing newline must stay horizontally snug (never exploding to full image width) while expanding height for line 2.
    [canvas applyTextFontFamilyChoice:[available containsObject:@"Hiragino Sans"] ? @"Hiragino Sans" : @""];
    [canvas applyTextFontSizeChoice:72.0];
    [canvas applyTextColorChoice:0xEB3741];
    [canvas beginNewTextEditingAtViewPoint:CGPointMake(80.0, 120.0)];
    SNPMarkupTextEditorView *editor = nil;
    for (NSView *sub in canvas.subviews) {
        if ([sub isKindOfClass:[SNPMarkupTextEditorView class]]) {
            editor = (SNPMarkupTextEditorView *)sub;
            break;
        }
    }
    editor.string = @"啊舒服";
    [editor didChangeText];
    CGFloat singleLineW = NSWidth(editor.frame);
    CGFloat singleLineH = NSHeight(editor.frame);
    editor.string = @"啊舒服\n";
    [editor didChangeText];
    if (NSWidth(editor.frame) > singleLineW + 4.0) {
        char msg[256];
        snprintf(msg, sizeof(msg), "trailing newline exploded editor width from %.1f to %.1f", singleLineW, NSWidth(editor.frame));
        return SNPTestFail(errBuf, errBufSize, msg);
    }
    if (NSHeight(editor.frame) < singleLineH * 1.8) {
        char msg[256];
        snprintf(msg, sizeof(msg), "trailing newline failed to grow editor height (single=%.1f trailing=%.1f)", singleLineH, NSHeight(editor.frame));
        return SNPTestFail(errBuf, errBufSize, msg);
    }
    // IME marked text must also stay contained inside focus outline.
    [editor setMarkedText:@"ashufu" selectedRange:NSMakeRange(6, 0) replacementRange:NSMakeRange(NSNotFound, 0)];
    [editor.layoutManager ensureLayoutForTextContainer:editor.textContainer];
    NSRect imeRect = [editor.layoutManager boundingRectForGlyphRange:[editor.layoutManager glyphRangeForTextContainer:editor.textContainer]
                                                     inTextContainer:editor.textContainer];
    NSRect imeOutline = [editor focusOutlineRect];
    if (NSMinY(imeRect) < NSMinY(imeOutline) - 0.5 || NSMaxY(imeRect) > NSMaxY(imeOutline) + 0.5) {
        return SNPTestFail(errBuf, errBufSize, "IME marked text rect escapes focus outline");
    }
    [editor unmarkText];
    [canvas cancelActiveTextEditing];

    // Clipping near bottom-right corner must keep editor bounds inside imageRect and match committed outline.
    [canvas applyTextFontFamilyChoice:[available containsObject:@"Hiragino Sans"] ? @"Hiragino Sans" : @""];
    [canvas applyTextFontSizeChoice:72.0];
    [canvas applyTextColorChoice:0xEB3741];
    [canvas beginNewTextEditingAtViewPoint:CGPointMake(CGRectGetMaxX(canvas.imageRect) - 100.0,
                                                       CGRectGetMaxY(canvas.imageRect) - 40.0)];
    editor.string = @"裁剪\n第二行\n第三行";
    [editor didChangeText];
    NSRect clippedEditFrame = editor.frame;
    if (NSMaxX(clippedEditFrame) > CGRectGetMaxX(canvas.imageRect) + 0.5 ||
        NSMaxY(clippedEditFrame) > CGRectGetMaxY(canvas.imageRect) + 0.5) {
        return SNPTestFail(errBuf, errBufSize, "clipped active text editor overflowed imageRect");
    }
    [canvas commitActiveTextEditing];
    [canvas deleteSelectedText];

    [NSUserDefaults.standardUserDefaults removeObjectForKey:SNPMarkupTextStyleKey];
    [NSUserDefaults.standardUserDefaults removeObjectForKey:@"SnipTickRecentTextFontFamilies"];
    return 0;
}

static int SNPTestPathMarkup(char *errBuf, size_t errBufSize) {
    SNPMarkupCanvasView *canvas = [[SNPMarkupCanvasView alloc] initWithFrame:NSMakeRect(0,0,300,200)];
    canvas.imageRect = CGRectMake(10,10,200,100);
    canvas.activeTool = SNPMarkupToolLine;
    canvas.lineType = SNPMarkupShapeArrow;
    void (^drag)(NSPoint, NSPoint) = ^(NSPoint start, NSPoint end) {
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, start)];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, end)];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, end)];
    };
    drag(NSMakePoint(190,40), NSMakePoint(30,40));
    SNPMarkupPath *first = (id)canvas.outlinesForConfirmation.lastObject;
    if (first.shape != SNPMarkupShapeArrow || first.points.firstObject.pointValue.x != 0.9 ||
        first.points.lastObject.pointValue.x != 0.1)
        return SNPTestFail(errBuf, errBufSize, "horizontal arrow lost direction");
    // The endpoint hit area extends beyond the visible square.
    drag(NSMakePoint(30,47), NSMakePoint(30,87));
    SNPMarkupPath *edited = (id)canvas.outlinesForConfirmation.lastObject;
    if (canvas.outlinesForConfirmation.count != 1 || edited.points.lastObject.pointValue.y != 0.7)
        return SNPTestFail(errBuf, errBufSize, "tip drag must preserve grab offset");
    [canvas undoLastMarkup];
    if (canvas.outlinesForConfirmation.lastObject != first)
        return SNPTestFail(errBuf, errBufSize, "endpoint undo did not restore original path");
    drag(NSMakePoint(110,40), NSMakePoint(110,60));
    canvas.lineType = SNPMarkupShapeDoubleArrow;
    SNPMarkupPath *moved = (id)canvas.outlinesForConfirmation.lastObject;
    if (moved.shape != SNPMarkupShapeDoubleArrow || moved.points.firstObject.pointValue.y != 0.5 ||
        moved.points.lastObject.pointValue.y != 0.5 || ![canvas deleteSelectedOutline] || canvas.hasVisibleMarkup)
        return SNPTestFail(errBuf, errBufSize, "move, restyle or delete arrow failed");
    [canvas undoLastMarkup];
    canvas.activeTool = SNPMarkupToolPen;
    [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown,canvas,NSMakePoint(20,20))];
    [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged,canvas,NSMakePoint(50,70))];
    [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp,canvas,NSMakePoint(90,20))];
    SNPMarkupPath *pen = (id)canvas.outlinesForConfirmation.lastObject;
    if (pen.shape != SNPMarkupShapePen || pen.points.count != 3)
        return SNPTestFail(errBuf, errBufSize, "freehand stroke lost samples");
    canvas.activeTool = SNPMarkupToolNone;
    if ([canvas canvasCursorAtPoint:NSMakePoint(20,20)] != NSCursor.openHandCursor ||
        [canvas canvasCursorAtPoint:NSMakePoint(120,60)] != NSCursor.openHandCursor ||
        [canvas canvasCursorAtPoint:NSMakePoint(120,95)] != NSCursor.arrowCursor ||
        [canvas deleteSelectedOutline])
        return SNPTestFail(errBuf, errBufSize, "path hover must indicate movability without selecting");
    drag(NSMakePoint(20,20), NSMakePoint(20,20));
    NSPoint corner = NSMakePoint(12,12);
    [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, corner)];
    [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(168,12))];
    SNPMarkupPath *flipped = (id)canvas.outlinesForConfirmation.lastObject;
    if ([canvas activeOutlineEdges] != (SNPMarkupResizeRight | SNPMarkupResizeTop) ||
        fabs(flipped.points.firstObject.pointValue.x - 0.75) > 0.0001 ||
        fabs(flipped.points[1].pointValue.x - 0.60) > 0.0001 ||
        fabs(flipped.points.lastObject.pointValue.x - 0.40) > 0.0001)
        return SNPTestFail(errBuf, errBufSize, "pen samples must mirror horizontally across the fixed edge");
    [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, corner)];
    if (canvas.outlinesForConfirmation.lastObject != pen)
        return SNPTestFail(errBuf, errBufSize, "dragging back must restore the original pen samples");
    [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(168,103))];
    flipped = (id)canvas.outlinesForConfirmation.lastObject;
    if (flipped.strokeWidth != pen.strokeWidth || flipped.rgb != pen.rgb ||
        fabs(flipped.points.firstObject.pointValue.y - 0.85) > 0.0001 ||
        fabs(flipped.points[1].pointValue.y - 0.60) > 0.0001 ||
        fabs(flipped.points[1].pointValue.x - 0.60) > 0.0001)
        return SNPTestFail(errBuf, errBufSize, "corner crossing must mirror both axes and preserve pen style");
    [canvas undoLastMarkup];
    if (canvas.outlinesForConfirmation.lastObject != pen)
        return SNPTestFail(errBuf, errBufSize, "reverse pen resize must undo in one step");
    drag(NSMakePoint(20,20), NSMakePoint(20,20));
    drag(NSMakePoint(98,78), NSMakePoint(168,103));
    SNPMarkupPath *scaled = (id)canvas.outlinesForConfirmation.lastObject;
    if (canvas.activeTool != SNPMarkupToolPen || scaled.points.count != 3 ||
        scaled.strokeWidth != pen.strokeWidth || scaled.rgb != pen.rgb ||
        fabs(scaled.points[1].pointValue.x - 0.35) > 0.0001 ||
        fabs(scaled.points[1].pointValue.y - 0.85) > 0.0001)
        return SNPTestFail(errBuf, errBufSize, "pen scaling must transform each sample and preserve ink");
    canvas.strokeColorRGB = pen.rgb ^ 0xffffff;
    SNPMarkupPath *recolored = (id)canvas.outlinesForConfirmation.lastObject;
    if (recolored.rgb == pen.rgb || ![recolored.points isEqual:scaled.points])
        return SNPTestFail(errBuf, errBufSize, "restyling a pen stroke must preserve its points");
    [canvas undoLastMarkup];
    [canvas undoLastMarkup];
    if (canvas.outlinesForConfirmation.lastObject != pen)
        return SNPTestFail(errBuf, errBufSize, "resize and color must undo separately");
    drag(NSMakePoint(20,20), NSMakePoint(209,109));
    SNPMarkupPath *shifted = (id)canvas.outlinesForConfirmation.lastObject;
    if (shifted.points.count != 3 || fabs(shifted.points.lastObject.pointValue.x - 1) > 0.0001 ||
        fabs(shifted.points[1].pointValue.y - 1) > 0.0001 ||
        fabs(shifted.points.firstObject.pointValue.x - 0.65) > 0.0001)
        return SNPTestFail(errBuf, errBufSize, "freehand drag must clamp the whole stroke");
    if (![canvas deleteSelectedOutline] || canvas.outlinesForConfirmation.lastObject != moved)
        return SNPTestFail(errBuf, errBufSize, "delete must affect only the selected stroke");
    [canvas undoLastMarkup];
    if (canvas.outlinesForConfirmation.lastObject != shifted)
        return SNPTestFail(errBuf, errBufSize, "undo delete must restore moved stroke");
    [canvas undoLastMarkup];
    if (canvas.outlinesForConfirmation.lastObject != pen)
        return SNPTestFail(errBuf, errBufSize, "undo drag must restore every sample");
    [canvas undoLastMarkup];
    if (canvas.outlinesForConfirmation.count != 1 || canvas.outlinesForConfirmation.lastObject != moved)
        return SNPTestFail(errBuf, errBufSize, "undo must remove exactly one freehand stroke");
    for (NSNumber *tool in @[@(SNPMarkupToolRectangle), @(SNPMarkupToolCircle)]) {
        canvas.activeTool = tool.integerValue;
        drag(NSMakePoint(30,20), NSMakePoint(150,90));
        SNPMarkupOutline *shape = canvas.outlinesForConfirmation.lastObject;
        canvas.activeTool = SNPMarkupToolPen;
        if ([canvas canvasCursorAtPoint:NSMakePoint(90,20)] != NSCursor.openHandCursor ||
            [canvas canvasCursorAtPoint:NSMakePoint(90,40)] != NSCursor.crosshairCursor)
            return SNPTestFail(errBuf, errBufSize, "only the visible outline should offer a grab cursor");
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(90,20))];
        if ([canvas canvasCursorAtPoint:NSMakePoint(110,30)] != NSCursor.closedHandCursor)
            return SNPTestFail(errBuf, errBufSize, "grabbed outline should keep a closed hand");
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(110,30))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(110,30))];
        if ([canvas canvasCursorAtPoint:NSMakePoint(110,30)] != NSCursor.openHandCursor)
            return SNPTestFail(errBuf, errBufSize, "release must restore hover cursor");
        SNPMarkupOutline *translated = canvas.outlinesForConfirmation.lastObject;
        if (canvas.outlinesForConfirmation.count != 2 || translated.shape != shape.shape ||
            !CGSizeEqualToSize(translated.bounds.size, shape.bounds.size) ||
            fabs(translated.bounds.origin.x - 0.2) > 0.0001 || fabs(translated.bounds.origin.y - 0.2) > 0.0001)
            return SNPTestFail(errBuf, errBufSize, "cross-tool outline drag must preserve size");
        if (canvas.activeTool != tool.integerValue || canvas.strokeWidth != translated.strokeWidth ||
            canvas.strokeColorRGB != translated.rgb)
            return SNPTestFail(errBuf, errBufSize, "selection must restore the shape tool and ink");
        SNPBoxGrip grips[8];
        SNPBoxGrips([canvas outlineBox:translated], grips);
        for (int g = 0; g < 8; g++) {
            if ([canvas outlineHandleAtPoint:grips[g].center] != grips[g].edges)
                return SNPTestFail(errBuf, errBufSize, "selection grip hit test must match drawing");
        }
        // Cross one axis, then both, then drag back without releasing the corner.
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, grips[3].center)];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(22,88))];
        if ([canvas activeOutlineEdges] != (SNPMarkupResizeLeft | SNPMarkupResizeBottom))
            return SNPTestFail(errBuf, errBufSize, "corner cursor must flip after crossing one axis");
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(22,12))];
        CGRect reversed = canvas.outlinesForConfirmation.lastObject.bounds;
        if ([canvas activeOutlineEdges] != (SNPMarkupResizeLeft | SNPMarkupResizeTop) ||
            fabs(reversed.origin.x - 0.1) > 0.0001 || fabs(reversed.origin.y - 0.1) > 0.0001 ||
            fabs(CGRectGetMaxX(reversed) - 0.2) > 0.0001 || fabs(CGRectGetMaxY(reversed) - 0.2) > 0.0001)
            return SNPTestFail(errBuf, errBufSize, "reverse corner drag must preserve the opposite anchor");
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, grips[3].center)];
        if (canvas.outlinesForConfirmation.lastObject != translated)
            return SNPTestFail(errBuf, errBufSize, "returning to the starting grip must preserve original geometry");
        drag(grips[7].center, NSMakePoint(250, 25));
        SNPMarkupOutline *wider = canvas.outlinesForConfirmation.lastObject;
        if (fabs(CGRectGetMaxX(wider.bounds) - 1) > 0.0001 ||
            fabs(wider.bounds.size.height - translated.bounds.size.height) > 0.0001 ||
            !CGPointEqualToPoint(wider.bounds.origin, translated.bounds.origin))
            return SNPTestFail(errBuf, errBufSize, "edge resize must clamp width without changing height");
        drag(NSMakePoint(42,22), NSMakePoint(62,32));
        SNPMarkupOutline *smaller = canvas.outlinesForConfirmation.lastObject;
        if (fabs(smaller.bounds.origin.x - 0.3) > 0.0001 || fabs(smaller.bounds.origin.y - 0.3) > 0.0001 ||
            fabs(CGRectGetMaxX(smaller.bounds) - 1) > 0.0001 || fabs(CGRectGetMaxY(smaller.bounds) - 0.9) > 0.0001)
            return SNPTestFail(errBuf, errBufSize, "corner resize must anchor the opposite corner");
        canvas.strokeWidth = smaller.strokeWidth + 1;
        if (canvas.outlinesForConfirmation.lastObject.strokeWidth != smaller.strokeWidth + 1 ||
            canvas.outlinesForConfirmation.firstObject != moved)
            return SNPTestFail(errBuf, errBufSize, "width must affect only the selected shape");
        [canvas undoLastMarkup];
        [canvas undoLastMarkup];
        [canvas undoLastMarkup];
        if (canvas.outlinesForConfirmation.lastObject != translated)
            return SNPTestFail(errBuf, errBufSize, "undo must restore shape geometry and ink");
        drag(NSMakePoint(110,30), NSMakePoint(110,30));
        drag(grips[6].center, NSMakePoint(198,65));
        CGRect crossed = canvas.outlinesForConfirmation.lastObject.bounds;
        if (fabs(crossed.origin.x - 0.8) > 0.0001 || fabs(crossed.size.width - 0.1) > 0.0001 ||
            crossed.origin.y != translated.bounds.origin.y || crossed.size.height != translated.bounds.size.height)
            return SNPTestFail(errBuf, errBufSize, "left grip must resize beyond the right edge");
        [canvas undoLastMarkup];
        if (canvas.outlinesForConfirmation.lastObject != translated)
            return SNPTestFail(errBuf, errBufSize, "a reverse resize must undo in a single step");
        canvas.activeTool = SNPMarkupToolNone;
        drag(NSMakePoint(110,30), NSMakePoint(110,30));
        drag(NSMakePoint(110,80), NSMakePoint(110,80));
        if ([canvas deleteSelectedOutline])
            return SNPTestFail(errBuf, errBufSize, "empty interior must deselect");
        drag(NSMakePoint(110,30), NSMakePoint(110,30));
        if (![canvas deleteSelectedOutline] || canvas.outlinesForConfirmation.lastObject != moved)
            return SNPTestFail(errBuf, errBufSize, "click and delete must preserve underlying arrow");
    }
    SNPMarkupStyleStripView *strip = [[SNPMarkupStyleStripView alloc] initWithFrame:NSZeroRect];
    [strip updateForActiveTool:SNPMarkupToolLine];
    for (NSInteger i = 0; i < 3; i++) {
        SNPMarkupIconButton *choice = strip.lineButtons[i];
        [choice sendAction:choice.action to:choice.target];
        for (SNPMarkupIconButton *button in strip.lineButtons) {
            if (!button.colorOnlySelection)
                return SNPTestFail(errBuf, errBufSize, "line type switching must not scale the icons");
            BOOL selected = button == choice;
            if (button.accentSelected != selected || (button.state == NSControlStateValueOn) != selected ||
                button.buttonRole != SNPMarkupButtonRoleToggleAccent || ![strip.focusableControls containsObject:button])
                return SNPTestFail(errBuf, errBufSize, "line type must use exclusive accent selection");
        }
        NSImage *icon = choice.image;
        if (!icon) return SNPTestFail(errBuf, errBufSize, "missing line icon");
        CGRect ink = SNPToolbarInkBounds(SNPToolbarBitmap(icon, 2));
        if (ink.size.width != 26 || ink.size.height != 26)
            return SNPTestFail(errBuf, errBufSize, "line style icons must measure 13 pt at 2x");
    }
    [strip updateForActiveTool:SNPMarkupToolPen];
    if ([strip.focusableControls containsObject:strip.lineButtons.firstObject]) return SNPTestFail(errBuf, errBufSize, "line styles visible for pen");
    SNPMarkupRedactionStripView *redaction = [[SNPMarkupRedactionStripView alloc] initWithFrame:NSZeroRect];
    SNPMarkupTextStyleStripView *text = [[SNPMarkupTextStyleStripView alloc] initWithFrame:NSZeroRect];
    NSUInteger toggles = 0;
    for (NSView *view in [redaction.focusableControls arrayByAddingObjectsFromArray:text.focusableControls]) {
        if (![view isKindOfClass:SNPMarkupIconButton.class]) continue;
        SNPMarkupIconButton *button = (SNPMarkupIconButton *)view;
        if (button.buttonRole != SNPMarkupButtonRoleToggleAccent) continue;
        if (!button.colorOnlySelection)
            return SNPTestFail(errBuf, errBufSize, "redaction and text selection must not scale buttons");
        toggles++;
    }
    if (toggles != 4) return SNPTestFail(errBuf, errBufSize, "expected mosaic, solid, font and size buttons");
    return 0;
}

static BOOL SNPTestExportPixelIsColor(const uint8_t *rgba, size_t bpr, size_t width, size_t height,
                                      int x, int y, uint8_t r, uint8_t g, uint8_t b, int tol) {
    if (x < 0 || y < 0 || (size_t)x >= width || (size_t)y >= height) return NO;
    const uint8_t *px = rgba + (size_t)y * bpr + (size_t)x * 4;
    return abs((int)px[0] - (int)r) <= tol &&
           abs((int)px[1] - (int)g) <= tol &&
           abs((int)px[2] - (int)b) <= tol;
}

static int SNPTestMarkupReviewRegressions(char *errBuf, size_t errBufSize) {
    // 1. Four-edge flush reverse resize must stay pinned at minimum without bouncing outward or flipping.
    {
        SNPMarkupCanvasView *canvas = [[SNPMarkupCanvasView alloc] initWithFrame:NSMakeRect(0, 0, 300, 200)];
        canvas.imageRect = CGRectMake(10, 10, 200, 100);
        void (^drag)(NSPoint, NSPoint) = ^(NSPoint s, NSPoint e) {
            [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, s)];
            [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, e)];
            [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, e)];
        };
        const CGFloat minW = SNPMarkupMinDragPoints / 200.0;
        const CGFloat minH = SNPMarkupMinDragPoints / 100.0;
        struct {
            NSPoint a, b, pick, target;
            int gripIndex;
            SNPMarkupResizeEdges wantEdges;
            CGRect wantBounds;
            const char *label;
        } cases[4] = {
            // Left flush: pull right grip far left past x=0.
            { NSMakePoint(10, 30), NSMakePoint(90, 70), NSMakePoint(50, 30), NSMakePoint(-80, 50),
              7, SNPMarkupResizeRight, CGRectMake(0.0, 0.2, minW, 0.4), "left-edge flush reverse resize bounced" },
            // Right flush: pull left grip far right past x=1.
            { NSMakePoint(130, 30), NSMakePoint(210, 70), NSMakePoint(170, 30), NSMakePoint(320, 50),
              6, SNPMarkupResizeLeft, CGRectMake(1.0 - minW, 0.2, minW, 0.4), "right-edge flush reverse resize bounced" },
            // Top flush: pull bottom grip far up past y=0.
            { NSMakePoint(50, 10), NSMakePoint(130, 50), NSMakePoint(90, 10), NSMakePoint(90, -80),
              5, SNPMarkupResizeBottom, CGRectMake(0.2, 0.0, 0.4, minH), "top-edge flush reverse resize bounced" },
            // Bottom flush: pull top grip far down past y=1.
            { NSMakePoint(50, 70), NSMakePoint(130, 110), NSMakePoint(90, 70), NSMakePoint(90, 220),
              4, SNPMarkupResizeTop, CGRectMake(0.2, 1.0 - minH, 0.4, minH), "bottom-edge flush reverse resize bounced" },
        };
        for (int i = 0; i < 4; i++) {
            canvas.activeTool = SNPMarkupToolRectangle;
            drag(cases[i].a, cases[i].b);
            drag(cases[i].pick, cases[i].pick);
            SNPBoxGrip grips[8];
            SNPBoxGrips([canvas outlineBox:canvas.outlinesForConfirmation.lastObject], grips);
            [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, grips[cases[i].gripIndex].center)];
            [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, cases[i].target)];
            CGRect live = canvas.outlinesForConfirmation.lastObject.bounds;
            if ([canvas activeOutlineEdges] != cases[i].wantEdges ||
                fabs(live.origin.x - cases[i].wantBounds.origin.x) > 0.0001 ||
                fabs(live.origin.y - cases[i].wantBounds.origin.y) > 0.0001 ||
                fabs(live.size.width - cases[i].wantBounds.size.width) > 0.0001 ||
                fabs(live.size.height - cases[i].wantBounds.size.height) > 0.0001) {
                return SNPTestFail(errBuf, errBufSize, cases[i].label);
            }
            [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, cases[i].target)];
            CGRect committed = canvas.outlinesForConfirmation.lastObject.bounds;
            if (fabs(committed.origin.x - cases[i].wantBounds.origin.x) > 0.0001 ||
                fabs(committed.origin.y - cases[i].wantBounds.origin.y) > 0.0001 ||
                fabs(committed.size.width - cases[i].wantBounds.size.width) > 0.0001 ||
                fabs(committed.size.height - cases[i].wantBounds.size.height) > 0.0001) {
                return SNPTestFail(errBuf, errBufSize, cases[i].label);
            }
            if (![canvas deleteSelectedOutline]) {
                return SNPTestFail(errBuf, errBufSize, "edge flush test shape should remain selected");
            }
        }
        // Pen stroke flush on left edge must clamp without bouncing or mirroring sample order.
        canvas.activeTool = SNPMarkupToolPen;
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(10, 30))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(50, 70))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(90, 40))];
        drag(NSMakePoint(10, 30), NSMakePoint(10, 30));
        SNPBoxGrip penGrips[8];
        SNPBoxGrips([canvas outlineBox:canvas.outlinesForConfirmation.lastObject], penGrips);
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, penGrips[7].center)];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(-80, 50))];
        SNPMarkupPath *clampedPen = (id)canvas.outlinesForConfirmation.lastObject;
        if ([canvas activeOutlineEdges] != SNPMarkupResizeRight ||
            fabs(clampedPen.points[0].pointValue.x - 0.0) > 0.0001 ||
            fabs(clampedPen.points[1].pointValue.x - minW * 0.5) > 0.0001 ||
            fabs(clampedPen.points[2].pointValue.x - minW) > 0.0001) {
            return SNPTestFail(errBuf, errBufSize, "edge-flush pen reverse drag bounced or flipped samples");
        }
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(-80, 50))];
    }

    // 2. Dragging body from expanded hit zone must reach all image edges cleanly.
    {
        SNPMarkupCanvasView *canvas = [[SNPMarkupCanvasView alloc] initWithFrame:NSMakeRect(0, 0, 300, 200)];
        canvas.imageRect = CGRectMake(10, 10, 200, 100);
        void (^drag)(NSPoint, NSPoint) = ^(NSPoint s, NSPoint e) {
            [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, s)];
            [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, e)];
            [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, e)];
        };
        canvas.activeTool = SNPMarkupToolRectangle;
        drag(NSMakePoint(20, 15), NSMakePoint(80, 45)); // norm [0.05, 0.05, 0.3, 0.3]
        // Grab inside the 4pt expanded hit zone to the left and above the rectangle.
        drag(NSMakePoint(17, 12), NSMakePoint(-20, -20));
        SNPMarkupOutline *topLeft = canvas.outlinesForConfirmation.lastObject;
        if (fabs(topLeft.bounds.origin.x - 0.0) > 0.0001 || fabs(topLeft.bounds.origin.y - 0.0) > 0.0001 ||
            fabs(topLeft.bounds.size.width - 0.3) > 0.0001 || fabs(topLeft.bounds.size.height - 0.3) > 0.0001) {
            return SNPTestFail(errBuf, errBufSize, "dragging rectangle from expanded hit zone failed to reach top-left edge");
        }
        // Now grab from the expanded bottom-right hit zone and drag flush to bottom-right edge.
        drag(NSMakePoint(73, 43), NSMakePoint(260, 160));
        SNPMarkupOutline *botRight = canvas.outlinesForConfirmation.lastObject;
        if (fabs(CGRectGetMaxX(botRight.bounds) - 1.0) > 0.0001 || fabs(CGRectGetMaxY(botRight.bounds) - 1.0) > 0.0001 ||
            fabs(botRight.bounds.size.width - 0.3) > 0.0001 || fabs(botRight.bounds.size.height - 0.3) > 0.0001) {
            return SNPTestFail(errBuf, errBufSize, "dragging rectangle from expanded hit zone failed to reach bottom-right edge");
        }
        // Freehand pen stroke grabbed from its expanded stroked hit zone must also reach (0, 0).
        canvas.activeTool = SNPMarkupToolPen;
        canvas.strokeWidth = 2.0;
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(20, 20))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(60, 40))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(80, 25))];
        drag(NSMakePoint(16, 16), NSMakePoint(-20, -20));
        SNPMarkupPath *penFlush = (id)canvas.outlinesForConfirmation.lastObject;
        if (fabs(penFlush.points[0].pointValue.x - 0.0) > 0.0001 ||
            fabs(penFlush.points[0].pointValue.y - 0.0) > 0.0001 ||
            fabs(penFlush.points[1].pointValue.x - 0.2) > 0.0001 ||
            fabs(penFlush.points[1].pointValue.y - 0.2) > 0.0001) {
            return SNPTestFail(errBuf, errBufSize, "dragging pen stroke from expanded hit zone failed to reach edge");
        }
    }

    // 3. Perfectly horizontal and vertical freehand strokes: hover, move, flat-axis no-op, active-axis mirror.
    {
        SNPMarkupCanvasView *canvas = [[SNPMarkupCanvasView alloc] initWithFrame:NSMakeRect(0, 0, 300, 200)];
        canvas.imageRect = CGRectMake(10, 10, 200, 100);
        void (^drag)(NSPoint, NSPoint) = ^(NSPoint s, NSPoint e) {
            [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, s)];
            [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, e)];
            [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, e)];
        };
        canvas.activeTool = SNPMarkupToolPen;
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(30, 50))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(70, 50))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(110, 50))];
        if ([canvas canvasCursorAtPoint:NSMakePoint(70, 50)] != NSCursor.openHandCursor) {
            return SNPTestFail(errBuf, errBufSize, "horizontal pen stroke did not hit on hover");
        }
        drag(NSMakePoint(70, 50), NSMakePoint(90, 70));
        SNPMarkupPath *hMoved = (id)canvas.outlinesForConfirmation.lastObject;
        if (fabs(hMoved.points[0].pointValue.x - 0.2) > 0.0001 ||
            fabs(hMoved.points[2].pointValue.x - 0.6) > 0.0001 ||
            fabs(hMoved.points[1].pointValue.y - 0.6) > 0.0001) {
            return SNPTestFail(errBuf, errBufSize, "horizontal pen stroke did not translate cleanly");
        }
        SNPBoxGrip hGrips[8];
        SNPBoxGrips([canvas outlineBox:hMoved], hGrips);
        drag(hGrips[4].center, NSMakePoint(hGrips[4].center.x, hGrips[4].center.y + 20));
        if (canvas.outlinesForConfirmation.lastObject != hMoved) {
            return SNPTestFail(errBuf, errBufSize, "flat vertical drag on horizontal pen stroke must be a no-op");
        }
        drag(hGrips[6].center, NSMakePoint(178, 70));
        SNPMarkupPath *hFlipped = (id)canvas.outlinesForConfirmation.lastObject;
        if (fabs(hFlipped.points[0].pointValue.x - 0.8) > 0.0001 ||
            fabs(hFlipped.points[1].pointValue.x - 0.7) > 0.0001 ||
            fabs(hFlipped.points[2].pointValue.x - 0.6) > 0.0001 ||
            fabs(hFlipped.points[0].pointValue.y - 0.6) > 0.0001) {
            return SNPTestFail(errBuf, errBufSize, "horizontal pen stroke failed to mirror along X");
        }

        // Vertical pen stroke.
        canvas.activeTool = SNPMarkupToolNone;
        canvas.activeTool = SNPMarkupToolPen;
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(110, 20))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(110, 50))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(110, 80))];
        if ([canvas canvasCursorAtPoint:NSMakePoint(110, 50)] != NSCursor.openHandCursor) {
            return SNPTestFail(errBuf, errBufSize, "vertical pen stroke did not hit on hover");
        }
        drag(NSMakePoint(110, 50), NSMakePoint(130, 60));
        SNPMarkupPath *vMoved = (id)canvas.outlinesForConfirmation.lastObject;
        if (fabs(vMoved.points[0].pointValue.x - 0.6) > 0.0001 ||
            fabs(vMoved.points[0].pointValue.y - 0.2) > 0.0001 ||
            fabs(vMoved.points[2].pointValue.y - 0.8) > 0.0001) {
            return SNPTestFail(errBuf, errBufSize, "vertical pen stroke did not translate cleanly");
        }
        SNPBoxGrip vGrips[8];
        SNPBoxGrips([canvas outlineBox:vMoved], vGrips);
        drag(vGrips[7].center, NSMakePoint(vGrips[7].center.x + 20, vGrips[7].center.y));
        if (canvas.outlinesForConfirmation.lastObject != vMoved) {
            return SNPTestFail(errBuf, errBufSize, "flat horizontal drag on vertical pen stroke must be a no-op");
        }
        drag(vGrips[5].center, NSMakePoint(130, 12));
        SNPMarkupPath *vFlipped = (id)canvas.outlinesForConfirmation.lastObject;
        if (fabs(vFlipped.points[0].pointValue.y - 0.2) > 0.0001 ||
            fabs(vFlipped.points[1].pointValue.y - 0.15) > 0.0001 ||
            fabs(vFlipped.points[2].pointValue.y - 0.1) > 0.0001 ||
            fabs(vFlipped.points[0].pointValue.x - 0.6) > 0.0001) {
            return SNPTestFail(errBuf, errBufSize, "vertical pen stroke failed to mirror along Y");
        }
    }

    // 4. Pen immediate restyle via _stylesLastMarkup without auto-showing selection handles.
    {
        SNPMarkupCanvasView *canvas = [[SNPMarkupCanvasView alloc] initWithFrame:NSMakeRect(0, 0, 300, 200)];
        canvas.imageRect = CGRectMake(10, 10, 200, 100);
        canvas.activeTool = SNPMarkupToolPen;
        canvas.strokeWidth = 2.0;
        canvas.strokeColorRGB = 0xEB3741;
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(20, 20))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(50, 60))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(80, 30))];
        SNPMarkupPath *drawn = (id)canvas.outlinesForConfirmation.lastObject;
        if (!drawn || [canvas outlineHandleAtPoint:NSMakePoint(12, 12)] != SNPMarkupResizeNone ||
            [canvas deleteSelectedOutline]) {
            return SNPTestFail(errBuf, errBufSize, "fresh pen stroke must not auto-select handles");
        }
        canvas.strokeColorRGB = 0x2488E8;
        canvas.strokeWidth = 4.0;
        SNPMarkupPath *restyled = (id)canvas.outlinesForConfirmation.lastObject;
        if (restyled.shape != SNPMarkupShapePen || restyled.rgb != 0x2488E8 ||
            fabs(restyled.strokeWidth - 4.0) > 0.001 || ![restyled.points isEqual:drawn.points] ||
            [canvas deleteSelectedOutline]) {
            return SNPTestFail(errBuf, errBufSize, "fresh pen stroke must restyle immediately without showing handles");
        }
        [canvas undoLastMarkup];
        [canvas undoLastMarkup];
        if (canvas.outlinesForConfirmation.lastObject != drawn) {
            return SNPTestFail(errBuf, errBufSize, "immediate pen restyles must undo back to original stroke");
        }
        // Continuous second stroke + immediate restyle affects only the second stroke.
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(100, 20))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(140, 60))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(170, 30))];
        canvas.strokeColorRGB = 0x28A662;
        NSArray<SNPMarkupOutline *> *both = canvas.outlinesForConfirmation;
        if (both.count != 2 || both[0].rgb != 0xEB3741 || both[1].rgb != 0x28A662) {
            return SNPTestFail(errBuf, errBufSize, "immediate restyle after second pen stroke must affect only the latest stroke");
        }
    }

    // 5. Path bounding-box pre-filter, hit cache reuse, arrow wings/endpoints, imageRect invalidation, and NULL safety.
    {
        SNPMarkupCanvasView *canvas = [[SNPMarkupCanvasView alloc] initWithFrame:NSMakeRect(0, 0, 500, 300)];
        canvas.imageRect = CGRectMake(10, 10, 200, 100);
        NSMutableArray<NSValue *> *dense = [NSMutableArray arrayWithCapacity:200];
        for (int i = 0; i < 200; i++) {
            CGFloat t = (CGFloat)i / 199.0;
            [dense addObject:[NSValue valueWithPoint:CGPointMake(0.1 + t * 0.3, 0.25 + sin(t * M_PI * 2.0) * 0.1)]];
        }
        SNPMarkupPath *longPen = [[SNPMarkupPath alloc] initWithPoints:dense width:2.0 rgb:0xEB3741 shape:SNPMarkupShapePen];
        [canvas snpTestAppendOutline:longPen];
        if ([canvas outlineAtPoint:NSMakePoint(180, 90) dragMode:NULL] != nil ||
            longPen.snpTestHitCacheBuildCount != 0) {
            return SNPTestFail(errBuf, errBufSize, "hover outside path bounds must skip building stroked hit path");
        }
        if ([canvas outlineAtPoint:NSMakePoint(30, 35) dragMode:NULL] != longPen ||
            [canvas outlineAtPoint:NSMakePoint(60, 35) dragMode:NULL] != longPen ||
            [canvas outlineAtPoint:NSMakePoint(60, 15) dragMode:NULL] != nil ||
            longPen.snpTestHitCacheBuildCount != 1) {
            return SNPTestFail(errBuf, errBufSize, "repeated hover inside path bounds must reuse cached hit path");
        }
        canvas.imageRect = CGRectMake(20, 20, 400, 200);
        if ([canvas outlineAtPoint:NSMakePoint(60, 70) dragMode:NULL] != longPen ||
            [canvas outlineAtPoint:NSMakePoint(120, 70) dragMode:NULL] != longPen ||
            longPen.snpTestHitCacheBuildCount != 2) {
            return SNPTestFail(errBuf, errBufSize, "changing imageRect must invalidate and rebuild cached hit path once");
        }
        // Thick arrow wings (protruding past strokeWidth/2 + 5) and both endpoints must still hit cleanly.
        canvas.imageRect = CGRectMake(10, 10, 200, 100);
        SNPMarkupPath *arrow = [[SNPMarkupPath alloc] initWithPoints:@[
            [NSValue valueWithPoint:CGPointMake(0.1, 0.4)],
            [NSValue valueWithPoint:CGPointMake(0.9, 0.4)],
        ] width:4.0 rgb:0xEB3741 shape:SNPMarkupShapeArrow];
        [canvas snpTestAppendOutline:arrow];
        SNPLineDrag dragMode = SNPLineDragNew;
        // Centerline y=50, tip x=190, head=26 -> wing tip at (164, 38.04); y=36 is 14pt from centerline.
        if ([canvas outlineAtPoint:NSMakePoint(164, 36) dragMode:&dragMode] != arrow || dragMode != SNPLineDragBody) {
            return SNPTestFail(errBuf, errBufSize, "thick arrow wing must pass pre-filter and hit as body");
        }
        if ([canvas outlineAtPoint:NSMakePoint(30, 58) dragMode:&dragMode] != arrow || dragMode != SNPLineDragStart ||
            [canvas outlineAtPoint:NSMakePoint(190, 58) dragMode:&dragMode] != arrow || dragMode != SNPLineDragEnd) {
            return SNPTestFail(errBuf, errBufSize, "arrow endpoints must hit start/end drag modes");
        }
        // Degenerate paths must not crash.
        SNPMarkupPath *empty = [[SNPMarkupPath alloc] initWithPoints:@[] width:2 rgb:0xEB3741 shape:SNPMarkupShapePen];
        SNPMarkupPath *single = [[SNPMarkupPath alloc] initWithPoints:@[[NSValue valueWithPoint:CGPointMake(0.5, 0.5)]]
                                                                width:2 rgb:0xEB3741 shape:SNPMarkupShapePen];
        SNPMarkupPath *zeroLen = [[SNPMarkupPath alloc] initWithPoints:@[
            [NSValue valueWithPoint:CGPointMake(0.5, 0.5)],
            [NSValue valueWithPoint:CGPointMake(0.5, 0.5)],
        ] width:2 rgb:0xEB3741 shape:SNPMarkupShapeArrow];
        if ([empty hitTestPoint:CGPointMake(110, 60) inRect:canvas.imageRect dragMode:NULL] ||
            [single hitTestPoint:CGPointMake(110, 60) inRect:canvas.imageRect dragMode:NULL]) {
            return SNPTestFail(errBuf, errBufSize, "degenerate paths with <2 points must never hit");
        }
        (void)[zeroLen hitTestPoint:CGPointMake(110, 60) inRect:canvas.imageRect dragMode:NULL];
    }

    // 6. Cross-tool text and redaction selection/drag + undo without a controller.
    {
        SNPMarkupCanvasView *canvas = [[SNPMarkupCanvasView alloc] initWithFrame:NSMakeRect(0, 0, 300, 200)];
        canvas.imageRect = CGRectMake(10, 10, 200, 100);
        void (^drag)(NSPoint, NSPoint) = ^(NSPoint s, NSPoint e) {
            [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, s)];
            [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, e)];
            [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, e)];
        };
        canvas.activeTool = SNPMarkupToolText;
        [canvas beginNewTextEditingAtViewPoint:CGPointMake(30, 25)];
        SNPMarkupTextEditorView *editor = nil;
        for (NSView *sub in canvas.subviews) {
            if ([sub isKindOfClass:SNPMarkupTextEditorView.class]) { editor = (SNPMarkupTextEditorView *)sub; break; }
        }
        if (!editor) return SNPTestFail(errBuf, errBufSize, "cross-tool test missing inline text editor");
        editor.string = @"Cross";
        [canvas commitActiveTextEditing];
        CGPoint origText = canvas.textAnnotationsForConfirmation.firstObject.origin;

        canvas.activeTool = SNPMarkupToolRedact;
        drag(NSMakePoint(130, 50), NSMakePoint(190, 95));
        CGRect origRedact = canvas.redactionsForConfirmation.firstObject.bounds;

        // From Rectangle tool (no controller), dragging text must switch tool to Text and undo cleanly.
        canvas.activeTool = SNPMarkupToolRectangle;
        drag(NSMakePoint(38, 34), NSMakePoint(78, 44));
        CGPoint movedText = canvas.textAnnotationsForConfirmation.firstObject.origin;
        if (canvas.activeTool != SNPMarkupToolText ||
            fabs(movedText.x - (origText.x + 0.2)) > 0.01 || fabs(movedText.y - (origText.y + 0.1)) > 0.01) {
            return SNPTestFail(errBuf, errBufSize, "cross-tool text drag without controller must switch to Text tool and move text");
        }
        [canvas undoLastMarkup];
        CGPoint undoneText = canvas.textAnnotationsForConfirmation.firstObject.origin;
        if (fabs(undoneText.x - origText.x) > 0.001 || fabs(undoneText.y - origText.y) > 0.001) {
            return SNPTestFail(errBuf, errBufSize, "undo after cross-tool text drag did not restore origin");
        }

        // From Pen tool (no controller), dragging redaction must switch tool to Redact and undo cleanly.
        canvas.activeTool = SNPMarkupToolPen;
        drag(NSMakePoint(160, 72), NSMakePoint(140, 62));
        CGRect movedRedact = canvas.redactionsForConfirmation.firstObject.bounds;
        if (canvas.activeTool != SNPMarkupToolRedact ||
            fabs(movedRedact.origin.x - (origRedact.origin.x - 0.1)) > 0.01 ||
            fabs(movedRedact.origin.y - (origRedact.origin.y - 0.1)) > 0.01) {
            return SNPTestFail(errBuf, errBufSize, "cross-tool redaction drag without controller must switch to Redact tool and move mask");
        }
        [canvas undoLastMarkup];
        CGRect undoneRedact = canvas.redactionsForConfirmation.firstObject.bounds;
        if (fabs(undoneRedact.origin.x - origRedact.origin.x) > 0.001 ||
            fabs(undoneRedact.origin.y - origRedact.origin.y) > 0.001) {
            return SNPTestFail(errBuf, errBufSize, "undo after cross-tool redaction drag did not restore bounds");
        }
    }

    // 7. Multi-screen cursor cleanup, toolbar/text-editor cursor preservation, and selected-outline + mirrored-pen export pixel verification.
    SNPTestRegionPanel *primaryPanel = [[SNPTestRegionPanel alloc] initWithContentRect:CGRectMake(0, 0, 400, 300)
        styleMask:NSWindowStyleMaskBorderless backing:NSBackingStoreBuffered defer:NO];
    SNPTestRegionPanel *secondaryPanel = [[SNPTestRegionPanel alloc] initWithContentRect:CGRectMake(400, 0, 400, 300)
        styleMask:NSWindowStyleMaskBorderless backing:NSBackingStoreBuffered defer:NO];
    CGColorSpaceRef space = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    CGContextRef bgCtx = CGBitmapContextCreate(NULL, 400, 200, 8, 0, space, (CGBitmapInfo)kCGImageAlphaPremultipliedLast);
    CGContextSetRGBFillColor(bgCtx, 1, 1, 1, 1);
    CGContextFillRect(bgCtx, CGRectMake(0, 0, 400, 200));
    CGImageRef whiteCrop = CGBitmapContextCreateImage(bgCtx);
    CGContextRelease(bgCtx);

    __block CGImageRef exported = NULL;
    __block SNPMarkupAction confirmedAction = SNPMarkupActionCancel;
    CGRect selection = CGRectMake(50, 50, 200, 100); // flipped imageRect = {50, 150, 200, 100}
    if (!SNPShowMarkupEditor(primaryPanel, @[secondaryPanel], selection, nil,
                             ^(SNPMarkupAction action, CGImageRef image, NSArray<SNPMarkupOutline *> *outlines,
                               NSArray<SNPRedactionMark *> *redactions, NSArray<SNPMarkupTextAnnotation *> *texts,
                               CGFloat imageShortSide, CGRect region) {
        (void)redactions; (void)texts; (void)region;
        confirmedAction = action;
        if (image && outlines.count == 2) exported = SNPTestCopyMarkupPNGRoundTrip(image, outlines, imageShortSide);
    })) {
        CGImageRelease(whiteCrop);
        CGColorSpaceRelease(space);
        return SNPTestFail(errBuf, errBufSize, "could not open multi-screen markup editor");
    }

    @try {
        SNPMarkupController *controller = activeMarkupController;
        SNPMarkupCanvasView *canvas = primaryPanel.contentView.subviews[1];
        SNPMarkupToolbarView *toolbar = primaryPanel.contentView.subviews[3];
        SNPMarkupDimView *dimView = (SNPMarkupDimView *)secondaryPanel.contentView;
        SNPSetMarkupImage(whiteCrop);

        // Cursor must not be stolen over toolbar or inline text editor, and must reset on leaving canvas / entering secondary display.
        [controller snpTestSetActiveTool:SNPMarkupToolPen];
        [canvas mouseMoved:SNPTestRegionMouse(NSEventTypeMouseMoved, canvas, NSMakePoint(150, 200))];
        if (NSCursor.currentCursor != NSCursor.crosshairCursor) {
            return SNPTestFail(errBuf, errBufSize, "hovering canvas with pen tool must set crosshair cursor");
        }
        NSPoint toolbarMid = [canvas convertPoint:NSMakePoint(NSMidX(toolbar.bounds), NSMidY(toolbar.bounds)) fromView:toolbar];
        [NSCursor.arrowCursor set];
        NSEvent *toolbarCursorEv = [NSEvent enterExitEventWithType:NSEventTypeCursorUpdate
                                                          location:[canvas convertPoint:toolbarMid toView:nil]
                                                     modifierFlags:0 timestamp:0 windowNumber:primaryPanel.windowNumber
                                                           context:nil eventNumber:0 trackingNumber:0 userData:NULL];
        [canvas mouseMoved:SNPTestRegionMouse(NSEventTypeMouseMoved, canvas, toolbarMid)];
        [canvas cursorUpdate:toolbarCursorEv];
        if (NSCursor.currentCursor != NSCursor.arrowCursor) {
            return SNPTestFail(errBuf, errBufSize, "canvas stole cursor over floating toolbar");
        }

        [controller snpTestSetActiveTool:SNPMarkupToolText];
        [canvas beginNewTextEditingAtViewPoint:CGPointMake(90, 180)];
        SNPMarkupTextEditorView *editor = nil;
        for (NSView *sub in canvas.subviews) {
            if ([sub isKindOfClass:SNPMarkupTextEditorView.class]) { editor = (SNPMarkupTextEditorView *)sub; break; }
        }
        if (!editor || editor.hidden) {
            return SNPTestFail(errBuf, errBufSize, "inline text editor failed to open for cursor test");
        }
        NSPoint editorMid = [canvas convertPoint:NSMakePoint(NSMidX(editor.bounds), NSMidY(editor.bounds)) fromView:editor];
        [NSCursor.IBeamCursor set];
        NSEvent *editorCursorEv = [NSEvent enterExitEventWithType:NSEventTypeCursorUpdate
                                                         location:[canvas convertPoint:editorMid toView:nil]
                                                    modifierFlags:0 timestamp:0 windowNumber:primaryPanel.windowNumber
                                                          context:nil eventNumber:0 trackingNumber:0 userData:NULL];
        [canvas mouseMoved:SNPTestRegionMouse(NSEventTypeMouseMoved, canvas, editorMid)];
        [canvas cursorUpdate:editorCursorEv];
        NSEvent *exitOverEditor = [NSEvent enterExitEventWithType:NSEventTypeMouseExited
                                                         location:[canvas convertPoint:editorMid toView:nil]
                                                    modifierFlags:0 timestamp:0 windowNumber:primaryPanel.windowNumber
                                                          context:nil eventNumber:0 trackingNumber:0 userData:NULL];
        [canvas mouseExited:exitOverEditor];
        if (NSCursor.currentCursor != NSCursor.IBeamCursor) {
            return SNPTestFail(errBuf, errBufSize, "canvas stole I-beam cursor from active inline text editor");
        }
        [canvas cancelActiveTextEditing];

        [controller snpTestSetActiveTool:SNPMarkupToolPen];
        [NSCursor.crosshairCursor set];
        NSEvent *exitOutside = [NSEvent enterExitEventWithType:NSEventTypeMouseExited
                                                      location:NSMakePoint(-20, -20)
                                                 modifierFlags:0 timestamp:0 windowNumber:primaryPanel.windowNumber
                                                       context:nil eventNumber:0 trackingNumber:0 userData:NULL];
        [canvas mouseExited:exitOutside];
        if (NSCursor.currentCursor != NSCursor.arrowCursor) {
            return SNPTestFail(errBuf, errBufSize, "leaving canvas left a stale cursor");
        }
        [NSCursor.openHandCursor set];
        NSEvent *enterDim = [NSEvent enterExitEventWithType:NSEventTypeMouseEntered
                                                   location:NSMakePoint(50, 50)
                                              modifierFlags:0 timestamp:0 windowNumber:secondaryPanel.windowNumber
                                                    context:nil eventNumber:0 trackingNumber:0 userData:NULL];
        // Synthetic tracking events do not change the physical mouse button state.
        dimView.testPressedButtons = @1;
        [dimView mouseEntered:enterDim];
        if (NSCursor.currentCursor != NSCursor.openHandCursor) {
            return SNPTestFail(errBuf, errBufSize, "secondary screen changed the cursor during a drag");
        }
        dimView.testPressedButtons = @0;
        [dimView mouseEntered:enterDim];
        if (NSCursor.currentCursor != NSCursor.arrowCursor) {
            return SNPTestFail(errBuf, errBufSize, "entering secondary screen dim view did not reset cursor to arrow");
        }
        [NSCursor.closedHandCursor set];
        NSEvent *dimCursorEv = [NSEvent enterExitEventWithType:NSEventTypeCursorUpdate
                                                      location:NSMakePoint(50, 50)
                                                 modifierFlags:0 timestamp:0 windowNumber:secondaryPanel.windowNumber
                                                       context:nil eventNumber:0 trackingNumber:0 userData:NULL];
        [dimView cursorUpdate:dimCursorEv];
        if (NSCursor.currentCursor != NSCursor.arrowCursor) {
            return SNPTestFail(errBuf, errBufSize, "secondary screen dim view cursorUpdate did not reset cursor to arrow");
        }

        // Draw non-overlapping rectangle + asymmetric pen stroke, mirror the pen stroke, keep it SELECTED, and confirm.
        [controller snpTestSetActiveTool:SNPMarkupToolRectangle];
        canvas.strokeWidth = 2.0;
        canvas.strokeColorRGB = 0xEB3741;
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(60, 220))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(90, 240))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(90, 240))];

        [controller snpTestSetActiveTool:SNPMarkupToolPen];
        canvas.strokeWidth = 3.0;
        canvas.strokeColorRGB = 0xEB3741;
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(70, 160))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(80, 210))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(130, 170))];
        // Select and horizontally mirror pen across its right edge (x = 130 -> norm 0.40).
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(70, 160))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(70, 160))];
        SNPBoxGrip beforeGrips[8];
        SNPBoxGrips([canvas outlineBox:canvas.outlinesForConfirmation.lastObject], beforeGrips);
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, beforeGrips[6].center)];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(198, 185))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(198, 185))];
        SNPBoxGrip mirroredGrips[8];
        SNPBoxGrips([canvas outlineBox:canvas.outlinesForConfirmation.lastObject], mirroredGrips);
        if ([canvas outlineHandleAtPoint:mirroredGrips[0].center] == SNPMarkupResizeNone) {
            return SNPTestFail(errBuf, errBufSize, "mirrored pen stroke should remain selected before confirm");
        }
        CGRect imageRect = canvas.imageRect;

        [controller confirm];
        // Inspect the actual composited PNG after decoding at its original Retina resolution.
        const size_t ew = 400, eh = 200;
        if (confirmedAction != SNPMarkupActionCopyImage || !exported ||
            CGImageGetWidth(exported) != ew || CGImageGetHeight(exported) != eh) {
            return SNPTestFail(errBuf, errBufSize, "selected markup PNG round trip failed");
        }
        CGContextRef expCtx = CGBitmapContextCreate(NULL, ew, eh, 8, ew * 4, space,
                                                    (CGBitmapInfo)kCGImageAlphaPremultipliedLast);
        if (!expCtx) return SNPTestFail(errBuf, errBufSize, "could not allocate export pixel buffer");
        CGContextDrawImage(expCtx, CGRectMake(0, 0, ew, eh), exported);
        const uint8_t *rgba = CGBitmapContextGetData(expCtx);
        size_t bpr = CGBitmapContextGetBytesPerRow(expCtx);
        // Mirrored pen quadratic Bézier passes through start (280, 20), curve midpoint B(0.5) = (252, 85),
        // join midpoint (210, 80), and end (160, 40); all must have red ink.
        // Note: CGBitmapContext backing memory row 0 is top of image (y=0 in flipped coordinates)!
        BOOL okMirrored = SNPTestExportPixelIsColor(rgba, bpr, ew, eh, 280, 20, 0xEB, 0x37, 0x41, 20) &&
                          SNPTestExportPixelIsColor(rgba, bpr, ew, eh, 252, 85, 0xEB, 0x37, 0x41, 20) &&
                          SNPTestExportPixelIsColor(rgba, bpr, ew, eh, 210, 80, 0xEB, 0x37, 0x41, 20) &&
                          SNPTestExportPixelIsColor(rgba, bpr, ew, eh, 160, 40, 0xEB, 0x37, 0x41, 20);
        // Original un-mirrored pen points (40, 20), (68, 85), and (110, 80) must remain pure white.
        BOOL okOldClean = SNPTestExportPixelIsColor(rgba, bpr, ew, eh, 40, 20, 255, 255, 255, 0) &&
                          SNPTestExportPixelIsColor(rgba, bpr, ew, eh, 68, 85, 255, 255, 255, 0) &&
                          SNPTestExportPixelIsColor(rgba, bpr, ew, eh, 110, 80, 255, 255, 255, 0);
        // All 8 selection grips and mid-frame border segments of the selected mirrored pen must be pure white.
        BOOL okNoGrips = YES;
        for (int g = 0; g < 8; g++) {
            int gx = (int)llround((mirroredGrips[g].center.x - imageRect.origin.x) * 2.0);
            int gy = (int)llround((mirroredGrips[g].center.y - imageRect.origin.y) * 2.0);
            if (!SNPTestExportPixelIsColor(rgba, bpr, ew, eh, gx, gy, 255, 255, 255, 0)) {
                okNoGrips = NO;
                break;
            }
        }
        int frameMidX = (int)llround((((mirroredGrips[0].center.x + mirroredGrips[4].center.x) * 0.5) - imageRect.origin.x) * 2.0);
        int frameMidY = (int)llround((mirroredGrips[0].center.y - imageRect.origin.y) * 2.0);
        if (!SNPTestExportPixelIsColor(rgba, bpr, ew, eh, frameMidX, frameMidY, 255, 255, 255, 0)) {
            okNoGrips = NO;
        }
        // Rectangle border at (50, 141) must be red.
        BOOL okRect = SNPTestExportPixelIsColor(rgba, bpr, ew, eh, 50, 141, 0xEB, 0x37, 0x41, 20);
        CGContextRelease(expCtx);
        if (!okMirrored || !okOldClean || !okNoGrips || !okRect) {
            char detail[160];
            snprintf(detail, sizeof(detail),
                     "selected mirrored pen export pixel mismatch (mirrored=%d oldClean=%d noGrips=%d rect=%d)",
                     okMirrored, okOldClean, okNoGrips, okRect);
            return SNPTestFail(errBuf, errBufSize, detail);
        }
    } @finally {
        SNPCancelMarkupEditor();
        [primaryPanel close];
        [secondaryPanel close];
        if (exported) CGImageRelease(exported);
        CGImageRelease(whiteCrop);
        CGColorSpaceRelease(space);
    }
    return 0;
}

int SNPTestTextMarkupInteractions(char *errBuf, size_t errBufSize) {
    @autoreleasepool {
        NSString *const recentKey = @"SnipTickRecentTextFontFamilies";
        id savedStyle = [NSUserDefaults.standardUserDefaults objectForKey:SNPMarkupTextStyleKey];
        id savedRecent = [NSUserDefaults.standardUserDefaults objectForKey:recentKey];
        [NSUserDefaults.standardUserDefaults removeObjectForKey:SNPMarkupTextStyleKey];
        [NSUserDefaults.standardUserDefaults removeObjectForKey:recentKey];
        @try {
            int pathRC = SNPTestPathMarkup(errBuf, errBufSize);
            if (pathRC != 0) return pathRC;
            int reviewRC = SNPTestMarkupReviewRegressions(errBuf, errBufSize);
            if (reviewRC != 0) return reviewRC;
            int geoRC = SNPTestTextPresentationGeometry(errBuf, errBufSize);
            if (geoRC != 0) return geoRC;
            // 1. Key routing during CJK IME composition (inline text & font picker search).
            if (SNPMarkupResolveKeyAction(kVK_Return, 0, @"\r", YES, YES, NO, NO, NO, NO, NO) != SNPMarkupKeyPassThrough) {
                return SNPTestFail(errBuf, errBufSize, "Return during IME composition must pass through");
            }
            if (SNPMarkupResolveKeyAction(kVK_Escape, 0, @"", YES, YES, NO, NO, NO, NO, NO) != SNPMarkupKeyPassThrough) {
                return SNPTestFail(errBuf, errBufSize, "Escape during IME composition must pass through");
            }
            if (SNPMarkupResolveKeyAction(kVK_ANSI_C, NSEventModifierFlagCommand, @"c", YES, YES, NO, NO, NO, NO, NO) != SNPMarkupKeyPassThrough) {
                return SNPTestFail(errBuf, errBufSize, "Cmd+C during IME composition must pass through");
            }
            if (SNPMarkupResolveKeyAction(kVK_Return, 0, @"\r", NO, NO, YES, YES, NO, NO, NO) != SNPMarkupKeyPassThrough) {
                return SNPTestFail(errBuf, errBufSize, "Return during font search IME composition must pass through");
            }
            if (SNPMarkupResolveKeyAction(kVK_Escape, 0, @"", NO, NO, YES, YES, NO, NO, NO) != SNPMarkupKeyPassThrough) {
                return SNPTestFail(errBuf, errBufSize, "Escape during font search IME composition must pass through");
            }

            // 2. Key routing while editing text (not composing).
            if (SNPMarkupResolveKeyAction(kVK_Return, 0, @"\r", YES, NO, NO, NO, NO, NO, NO) != SNPMarkupKeyCommitText) {
                return SNPTestFail(errBuf, errBufSize, "Return while editing text must commit text, not copy screenshot");
            }
            if (SNPMarkupResolveKeyAction(kVK_Return, NSEventModifierFlagShift, @"\r", YES, NO, NO, NO, NO, NO, NO) != SNPMarkupKeyPassThrough) {
                return SNPTestFail(errBuf, errBufSize, "Shift+Return while editing text must insert newline");
            }
            if (SNPMarkupResolveKeyAction(kVK_Escape, 0, @"", YES, NO, NO, NO, NO, NO, NO) != SNPMarkupKeyCancelText) {
                return SNPTestFail(errBuf, errBufSize, "Escape while editing text must cancel text edit, not cancel screenshot");
            }
            if (SNPMarkupResolveKeyAction(kVK_ANSI_C, NSEventModifierFlagCommand, @"c", YES, NO, NO, NO, NO, NO, NO) != SNPMarkupKeyPassThrough) {
                return SNPTestFail(errBuf, errBufSize, "Cmd+C while editing text must not trigger screenshot copy");
            }
            if (SNPMarkupResolveKeyAction(kVK_ANSI_Z, NSEventModifierFlagCommand, @"z", YES, NO, NO, NO, NO, NO, NO) != SNPMarkupKeyPassThrough) {
                return SNPTestFail(errBuf, errBufSize, "Cmd+Z while editing text must not trigger screenshot undo");
            }

            // 3. Key routing while font picker or size popup is open (not composing).
            if (SNPMarkupResolveKeyAction(kVK_Escape, 0, @"", NO, NO, YES, NO, NO, YES, NO) != SNPMarkupKeyCloseFontPicker) {
                return SNPTestFail(errBuf, errBufSize, "Escape with font picker open must close picker, not cancel screenshot");
            }
            if (SNPMarkupResolveKeyAction(kVK_Return, 0, @"\r", NO, NO, YES, NO, NO, YES, NO) != SNPMarkupKeyFontPickerConfirm) {
                return SNPTestFail(errBuf, errBufSize, "Return with font picker open must confirm font, not copy screenshot");
            }
            if (SNPMarkupResolveKeyAction(kVK_Escape, 0, @"", NO, NO, NO, NO, YES, YES, NO) != SNPMarkupKeyCloseSizePopup) {
                return SNPTestFail(errBuf, errBufSize, "Escape with size popup open must close popup");
            }

            // 4. Key routing when NOT editing (quick copy, cancel, Delete selected text, chronological Undo).
            if (SNPMarkupResolveKeyAction(kVK_Return, 0, @"\r", NO, NO, NO, NO, NO, YES, NO) != SNPMarkupKeyConfirmScreenshot) {
                return SNPTestFail(errBuf, errBufSize, "Return when not editing must keep quick copy screenshot");
            }
            if (SNPMarkupResolveKeyAction(kVK_ANSI_C, NSEventModifierFlagCommand, @"c", NO, NO, NO, NO, NO, YES, NO) != SNPMarkupKeyConfirmScreenshot) {
                return SNPTestFail(errBuf, errBufSize, "Cmd+C when not editing must keep quick copy screenshot");
            }
            if (SNPMarkupResolveKeyAction(kVK_Delete, 0, @"", NO, NO, NO, NO, NO, YES, NO) != SNPMarkupKeyDeleteSelectedText) {
                return SNPTestFail(errBuf, errBufSize, "Delete with selected text must delete selected text");
            }
            if (SNPMarkupResolveKeyAction(kVK_Escape, 0, @"", NO, NO, NO, NO, NO, YES, NO) != SNPMarkupKeyCancelScreenshot) {
                return SNPTestFail(errBuf, errBufSize, "Escape when not editing must cancel screenshot");
            }
            if (SNPMarkupResolveKeyAction(kVK_ANSI_Z, NSEventModifierFlagCommand, @"z", NO, NO, NO, NO, NO, YES, NO) != SNPMarkupKeyUndoMarkup) {
                return SNPTestFail(errBuf, errBufSize, "Cmd+Z when not editing must undo markup");
            }
            if (SNPMarkupResolveKeyAction(kVK_ANSI_T, NSEventModifierFlagCommand, @"t", NO, NO, NO, NO, NO, YES, NO) != SNPMarkupKeyTranslateScreenshot) {
                return SNPTestFail(errBuf, errBufSize, "Cmd+T when not editing must trigger screenshot translation");
            }
            if (SNPMarkupResolveKeyAction(kVK_ANSI_T, NSEventModifierFlagCommand, @"t", YES, NO, NO, NO, NO, NO, NO) != SNPMarkupKeyPassThrough) {
                return SNPTestFail(errBuf, errBufSize, "Cmd+T while editing text must not exit markup");
            }
            if (SNPMarkupResolveKeyAction(kVK_ANSI_T, NSEventModifierFlagCommand, @"t", NO, NO, YES, NO, NO, NO, NO) != SNPMarkupKeyPassThrough) {
                return SNPTestFail(errBuf, errBufSize, "Cmd+T while font picker is open must pass through");
            }

            // 5. Toolbar groups: annotation, capture modes, exit and copy.
            SNPMarkupToolbarView *toolbar = [[SNPMarkupToolbarView alloc] initWithFrame:NSMakeRect(0, 0, 400, 44) showsScrollButton:YES];
            NSStackView *stack = nil;
            for (NSView *sub in toolbar.surfaceView.subviews) {
                if ([sub isKindOfClass:[NSStackView class]]) {
                    stack = (NSStackView *)sub;
                    break;
                }
            }
            if (!stack) return SNPTestFail(errBuf, errBufSize, "toolbar stack missing");
            NSArray<NSView *> *arranged = stack.arrangedSubviews;
            if (arranged.count != 14) return SNPTestFail(errBuf, errBufSize, "unexpected toolbar button count");
            if (arranged[0] != toolbar.rectangleButton ||
                arranged[1] != toolbar.circleButton ||
                arranged[2] != toolbar.lineButton ||
                arranged[3] != toolbar.penButton ||
                arranged[4] != toolbar.redactButton ||
                arranged[5] != toolbar.textButton ||
                arranged[6] != toolbar.undoButton ||
                arranged[8] != toolbar.recognizeTextButton ||
                arranged[9] != toolbar.translateButton ||
                arranged[10] != toolbar.scrollButton ||
                arranged[12] != toolbar.cancelButton ||
                arranged[13] != toolbar.confirmButton) {
                return SNPTestFail(errBuf, errBufSize, "toolbar icon order mismatch");
            }

            if (toolbar.lineButton.image != SNPMarkupToolbarImage(@"arrow.up.right"))
                return SNPTestFail(errBuf, errBufSize, "line tool must always show the single arrow");
            if (!toolbar.scrollButton.image ||
                toolbar.scrollButton.accentSelected || !toolbar.scrollButton.hint.length)
                return SNPTestFail(errBuf, errBufSize, "scroll entry must be a neutral icon with a tooltip");

            SNPScrollToolbar *scrollBar = [[SNPScrollToolbar alloc] initWithFrame:NSZeroRect];
            for (NSView *bar in @[toolbar, scrollBar]) {
                [bar setFrameSize:bar.fittingSize];
                [bar layoutSubtreeIfNeeded];
            }
            NSArray *scrollActions = @[scrollBar.previewButton, scrollBar.cancelButton, scrollBar.confirmButton];
            for (NSView *view in [arranged arrayByAddingObjectsFromArray:scrollActions]) {
                if (![view isKindOfClass:SNPMarkupIconButton.class]) continue;
                NSImage *icon = ((SNPMarkupIconButton *)view).image;
                if (!icon.isTemplate || !NSEqualSizes(icon.size, NSMakeSize(24, 24)))
                    return SNPTestFail(errBuf, errBufSize, "toolbar needs a template symbol that fits its button");
                NSInteger height = 14;
                if (view == toolbar.rectangleButton || view == toolbar.confirmButton || view == scrollBar.confirmButton) height = 13;
                if (view == toolbar.circleButton) height = 15;
                if (view == toolbar.lineButton) height = 13;
                if (view == toolbar.redactButton || view == toolbar.cancelButton || view == scrollBar.cancelButton) height = 12;
                for (NSInteger scale = 1; scale <= 2; scale++) {
                    // Odd point heights straddle pixel boundaries when centered at 1x.
                    NSInteger tolerance = (height * scale) % 2;
                    CGRect ink = SNPToolbarInkBounds(SNPToolbarBitmap(icon, scale));
                    if (fabs(ink.size.height - height * scale) > tolerance || CGRectGetMidY(ink) != 12 * scale ||
                        fabs(CGRectGetMidX(ink) - 12 * scale) > 1) {
                        return SNPTestFail(errBuf, errBufSize, "toolbar symbol must be centered at its optical height at 1x and 2x");
                    }
                }
            }
            if (!NSEqualSizes(toolbar.frame.size, scrollBar.frame.size))
                return SNPTestFail(errBuf, errBufSize, "toolbar size changed on entering scroll capture");
            CGRect testScreen = CGRectMake(0, 0, 1440, 900);
            CGRect testRegion = CGRectMake(240, 140, 560, 380);
            CGPoint outerOrigin = SNPMarkupComputeToolbarOrigin(testScreen, testScreen, testRegion, toolbar.frame.size);
            CGPoint scrollOrigin = SNPMarkupComputeToolbarOrigin(testScreen, testScreen, testRegion, scrollBar.frame.size);
            if (!CGPointEqualToPoint(outerOrigin, scrollOrigin))
                return SNPTestFail(errBuf, errBufSize, "toolbar origin shifted on entering scroll capture");
            NSView *outerActionDivider = arranged[11];
            for (NSArray<NSView *> *pair in @[@[toolbar.scrollButton, scrollBar.previewButton],
                                              @[outerActionDivider, scrollBar.dividerView],
                                              @[toolbar.cancelButton, scrollBar.cancelButton],
                                              @[toolbar.confirmButton, scrollBar.confirmButton]]) {
                NSRect outer = [pair[0] convertRect:pair[0].bounds toView:toolbar];
                NSRect inner = [pair[1] convertRect:pair[1].bounds toView:scrollBar];
                if (!NSEqualRects(outer, inner))
                    return SNPTestFail(errBuf, errBufSize, "toolbar right group geometry drifted on entering scroll capture");
            }
            NSArray<NSArray *> *statusCases = @[
                @[@"Preparing Screenshot\u2026", @"", @NO],
                @[@"Stitching", @"950", @NO],
                @[@"Return to last match", @"1,110", @YES],
                @[@"Length limit reached", @"16,383", @YES],
                @[@"正在准备截图\u2026", @"", @NO],
                @[@"正在拼接", @"950", @NO],
                @[@"请滚回上次衔接处", @"1,110", @YES],
                @[@"已达到长度上限", @"16,383", @YES],
            ];
            for (NSArray *item in statusCases) {
                NSString *st = item[0];
                NSString *ht = ((NSString *)item[1]).length ? item[1] : nil;
                BOOL warn = [item[2] boolValue];
                [scrollBar showStatus:st height:ht warning:warn];
                [scrollBar layoutSubtreeIfNeeded];
                if (!NSEqualSizes(scrollBar.fittingSize, toolbar.frame.size))
                    return SNPTestFail(errBuf, errBufSize, "scroll toolbar size drifted across localized status");
                NSRect labelRect = [scrollBar.statusLabel convertRect:scrollBar.statusLabel.bounds toView:scrollBar];
                NSRect previewRect = [scrollBar.previewButton convertRect:scrollBar.previewButton.bounds toView:scrollBar];
                if (ceil(scrollBar.statusLabel.cell.cellSize.width) > NSWidth(labelRect) + 0.5)
                    return SNPTestFail(errBuf, errBufSize, "scroll toolbar status truncated in localized state");
                if (NSMaxX(labelRect) + 4.5 > NSMinX(previewRect))
                    return SNPTestFail(errBuf, errBufSize, "scroll toolbar status collided with preview button");
            }

            // 6. Canvas defaults, inline text commit on tool switch, re-edit + cancel revert, style update, delete, and chronological undo.
            SNPMarkupCanvasView *canvas = [[SNPMarkupCanvasView alloc] initWithFrame:NSMakeRect(0, 0, 600, 400)];
            if (canvas.textFontFamily.length != 0 ||
                fabs(canvas.textFontSize - 24.0) > 0.01 ||
                canvas.textColorRGB != 0x20232A) {
                return SNPTestFail(errBuf, errBufSize, "unexpected default text style");
            }
            canvas.imageRect = CGRectMake(50, 50, 500, 300);
            canvas.activeTool = SNPMarkupToolText;

            // Place first text and commit via tool switch (must NOT drop entered text).
            [canvas beginNewTextEditingAtViewPoint:CGPointMake(120, 120)];
            if (!canvas.isEditingText) return SNPTestFail(errBuf, errBufSize, "canvas failed to enter inline text editing");
            SNPMarkupTextEditorView *editor = nil;
            for (NSView *sub in canvas.subviews) {
                if ([sub isKindOfClass:[SNPMarkupTextEditorView class]]) {
                    editor = (SNPMarkupTextEditorView *)sub;
                    break;
                }
            }
            if (!editor) return SNPTestFail(errBuf, errBufSize, "inline text editor subview missing");
            // A large CJK-only line uses the fallback font's native line metrics.
            // Keep the visible edit outline snug around that line and its caret.
            [canvas applyTextFontSizeChoice:72.0];
            editor.string = @"啊舒服撒发";
            [editor didChangeText];
            [editor.layoutManager ensureLayoutForTextContainer:editor.textContainer];
            NSRect inkLayout = [editor.layoutManager usedRectForTextContainer:editor.textContainer];
            if (NSHeight(inkLayout) <= 0.0 ||
                fabs(NSHeight(editor.frame) - NSMaxY(inkLayout)) > 2.0 ||
                NSWidth(editor.frame) - NSMaxX(inkLayout) > 4.0) {
                return SNPTestFail(errBuf, errBufSize, "editor outline has asymmetric slack around a CJK line");
            }
            if ([NSFontManager.sharedFontManager.availableFontFamilies containsObject:@"Hiragino Sans"]) {
                [editor applyFontFamily:@"Hiragino Sans" fontSize:72.0 rgb:0x20232A];
                editor.string = @"啊舒服 12";
                [editor didChangeText];
                NSRect outline = [editor focusOutlineRect];
                if (!NSEqualRects(outline, editor.bounds)) {
                    return SNPTestFail(errBuf, errBufSize, "focus outline diverged from authoritative editor layout bounds");
                }
                if (NSHeight(editor.bounds) > 76.0) {
                    return SNPTestFail(errBuf, errBufSize, "Hiragino Sans single line still inflated by trailing font leading");
                }
            }
            [canvas applyTextFontSizeChoice:24.0];
            editor.string = @"Hello 世界";
            canvas.activeTool = SNPMarkupToolRectangle; // Switch tools while typing!
            if (canvas.isEditingText) return SNPTestFail(errBuf, errBufSize, "tool switch did not close inline text editing");
            NSArray<SNPMarkupTextAnnotation *> *afterSwitch = [canvas textAnnotationsForConfirmation];
            if (afterSwitch.count != 1 || ![afterSwitch[0].text isEqualToString:@"Hello 世界"]) {
                return SNPTestFail(errBuf, errBufSize, "tool switch dropped entered text");
            }

            // Re-edit first text and cancel via Esc -> must preserve original text without dropping it.
            canvas.activeTool = SNPMarkupToolText;
            [canvas snpTestSelectTextAtIndex:0];
            [canvas snpTestBeginReEditSelectedText];
            editor.string = @"Draft Unsaved";
            [canvas cancelActiveTextEditing];
            NSArray<SNPMarkupTextAnnotation *> *afterCancelEdit = [canvas textAnnotationsForConfirmation];
            if (afterCancelEdit.count != 1 || ![afterCancelEdit[0].text isEqualToString:@"Hello 世界"]) {
                return SNPTestFail(errBuf, errBufSize, "canceling re-edit did not restore original text");
            }

            // Add an outline after the text annotation, then add a second text annotation.
            SNPMarkupOutline *rect = [[SNPMarkupOutline alloc] initWithBounds:CGRectMake(0.1, 0.1, 0.3, 0.3)
                                                                  strokeWidth:2.0
                                                                          rgb:0xEB3741
                                                                        shape:SNPMarkupShapeRectangle];
            [canvas snpTestAppendOutline:rect];

            canvas.activeTool = SNPMarkupToolText;
            [canvas beginNewTextEditingAtViewPoint:CGPointMake(200, 200)];
            editor.string = @"Second Label";
            [canvas commitActiveTextEditing];
            if ([canvas textAnnotationsForConfirmation].count != 2 || [canvas outlinesForConfirmation].count != 1) {
                return SNPTestFail(errBuf, errBufSize, "expected 2 text annotations and 1 outline");
            }

            // Style update in place on selected second text annotation.
            [canvas applyTextFontSizeChoice:36.0];
            [canvas applyTextColorChoice:0xEB3741];
            NSArray<SNPMarkupTextAnnotation *> *styled = [canvas textAnnotationsForConfirmation];
            if (styled.count != 2 || fabs(styled[1].fontSize - 36.0) > 0.01 || styled[1].rgb != 0xEB3741) {
                return SNPTestFail(errBuf, errBufSize, "style update did not apply in place to selected text");
            }

            // Delete selected text annotation, then verify chronological undo restores in reverse order.
            [canvas deleteSelectedText];
            if ([canvas textAnnotationsForConfirmation].count != 1) {
                return SNPTestFail(errBuf, errBufSize, "deleteSelectedText failed to remove selected text");
            }
            [canvas undoLastMarkup]; // Undo Delete -> restores 2nd text
            if ([canvas textAnnotationsForConfirmation].count != 2) {
                return SNPTestFail(errBuf, errBufSize, "undo after delete did not restore text");
            }
            [canvas undoLastMarkup]; // Undo Color change
            [canvas undoLastMarkup]; // Undo Size change
            [canvas undoLastMarkup]; // Undo 2nd text creation
            if ([canvas textAnnotationsForConfirmation].count != 1 || [canvas outlinesForConfirmation].count != 1) {
                return SNPTestFail(errBuf, errBufSize, "chronological undo failed to remove 2nd text while keeping outline");
            }
            [canvas undoLastMarkup]; // Undo outline creation
            if ([canvas textAnnotationsForConfirmation].count != 1 || [canvas outlinesForConfirmation].count != 0) {
                return SNPTestFail(errBuf, errBufSize, "chronological undo failed to remove outline while keeping 1st text");
            }
            [canvas undoLastMarkup]; // Undo 1st text creation
            if ([canvas textAnnotationsForConfirmation].count != 0 || canvas.hasCommittedMarkup) {
                return SNPTestFail(errBuf, errBufSize, "chronological undo failed to clear 1st text");
            }

            // 7. Local font catalog & bounded recent font list.
            NSArray<NSString *> *families = SNPMarkupAvailableLocalFontFamilies();
            if (families.count == 0) {
                return SNPTestFail(errBuf, errBufSize, "no local font families enumerated");
            }
            for (NSString *fam in families) {
                if ([fam hasPrefix:@"."]) {
                    return SNPTestFail(errBuf, errBufSize, "internal dot-prefixed font leaked into local font catalog");
                }
            }
            if (SNPMarkupRecentTextFontFamilies().count != 0) {
                return SNPTestFail(errBuf, errBufSize, "expected empty recent fonts initially");
            }
            NSUInteger toRecord = MIN(families.count, SNPMarkupMaxRecentTextFonts + 3);
            for (NSUInteger i = 0; i < toRecord; i++) {
                SNPMarkupRecordRecentTextFontFamily(families[i]);
            }
            NSArray<NSString *> *recent = SNPMarkupRecentTextFontFamilies();
            if (recent.count > SNPMarkupMaxRecentTextFonts || recent.count == 0) {
                return SNPTestFail(errBuf, errBufSize, "recent fonts list not bounded properly");
            }
            if (toRecord > 0 && ![recent.firstObject isEqualToString:families[toRecord - 1]]) {
                return SNPTestFail(errBuf, errBufSize, "recent fonts list not in MRU order");
            }

            return 0;
        } @finally {
            if (savedStyle) [NSUserDefaults.standardUserDefaults setObject:savedStyle forKey:SNPMarkupTextStyleKey];
            else [NSUserDefaults.standardUserDefaults removeObjectForKey:SNPMarkupTextStyleKey];
            if (savedRecent) [NSUserDefaults.standardUserDefaults setObject:savedRecent forKey:recentKey];
            else [NSUserDefaults.standardUserDefaults removeObjectForKey:recentKey];
        }
    }
}
#endif
