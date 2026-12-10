#import "selection_markup.h"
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

static const CGFloat SNPMarkupShadeOpacity = 0.23;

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

static const CGFloat SNPMarkupMinDragPoints = 2.0;

static const CGFloat SNPMarkupToolbarGap = 8.0;
static const CGFloat SNPMarkupStyleStripGap = 6.0;
static NSString *const SNPMarkupStyleStripOpeningKey = @"styleStripOpening";
static NSString *const SNPMarkupTooltipOpeningKey = @"tooltipOpening";
static const CGFloat SNPMarkupScreenMargin = 12.0;
static const CGFloat SNPMarkupInsideMargin = 16.0;
static const CGFloat SNPMarkupToolbarCornerRadius = 9.0;
static const CGFloat SNPMarkupToolbarEdgeInsetX = 5.0;
static const CGFloat SNPMarkupButtonSize = 30.0;
static const CGFloat SNPMarkupSwatchSize = 24.0;
static const CGFloat SNPMarkupButtonCornerRadius = 6.0;

static NSString *SNPMarkupLocalized(NSString *english) {
    return [NSBundle.mainBundle localizedStringForKey:english value:english table:nil];
}

static void SNPMarkupAnimateOpening(CALayer *layer, CGPoint offset, NSString *key) {
    [layer removeAnimationForKey:key];
    if (NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion) return;

    const CFTimeInterval duration = 0.15;
    CABasicAnimation *fade = [CABasicAnimation animationWithKeyPath:@"opacity"];
    fade.fromValue = @0.0;
    fade.toValue = @1.0;
    fade.duration = duration;

    CABasicAnimation *move = [CABasicAnimation animationWithKeyPath:@"position"];
    move.additive = YES;
    move.fromValue = [NSValue valueWithPoint:offset];
    move.toValue = [NSValue valueWithPoint:NSZeroPoint];
    move.duration = duration;

    CAAnimationGroup *opening = [CAAnimationGroup animation];
    opening.animations = @[fade, move];
    opening.duration = duration;
    opening.timingFunction = [CAMediaTimingFunction functionWithName:kCAMediaTimingFunctionEaseOut];
    [layer addAnimation:opening forKey:key];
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

static NSColor *SNPMarkupFrameAccent(NSAppearance *appearance) {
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
// Priority: below selection -> above selection -> inside near a safe edge (fullscreen/tall).
static CGPoint SNPMarkupComputeToolbarOrigin(CGRect screenBounds, CGRect visibleFlipped,
                                             CGRect imageRect, CGSize toolbarSize) {
    CGFloat sw = CGRectGetWidth(screenBounds);
    CGFloat sh = CGRectGetHeight(screenBounds);
    CGFloat tw = toolbarSize.width;
    CGFloat th = toolbarSize.height;

    CGFloat marginX = MIN(SNPMarkupScreenMargin, MAX(0.0, (sw - tw) * 0.5));
    CGFloat minX = marginX;
    CGFloat maxX = MAX(minX, sw - marginX - tw);
    CGFloat preferredX = round(CGRectGetMidX(imageRect) - tw * 0.5);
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

static BOOL SNPMarkupIsCommandKey(NSEvent *event, NSString *key, unsigned short keyCode) {
    NSEventModifierFlags relevant = event.modifierFlags &
        (NSEventModifierFlagCommand | NSEventModifierFlagOption | NSEventModifierFlagControl | NSEventModifierFlagShift);
    if (relevant != NSEventModifierFlagCommand) return NO;
    NSString *chars = event.charactersIgnoringModifiers.lowercaseString;
    if ([chars isEqualToString:key]) return YES;
    return event.keyCode == keyCode && (chars.length == 0 || [chars characterAtIndex:0] > 127);
}

static BOOL SNPMarkupIsReturnEvent(NSEvent *event) {
    if (event.keyCode != kVK_Return && event.keyCode != kVK_ANSI_KeypadEnter) return NO;
    NSEventModifierFlags blocked = event.modifierFlags &
        (NSEventModifierFlagCommand | NSEventModifierFlagOption | NSEventModifierFlagControl);
    return blocked == 0;
}

typedef NS_ENUM(NSInteger, SNPMarkupTool) {
    SNPMarkupToolNone = 0,
    SNPMarkupToolRectangle,
    SNPMarkupToolCircle,
    SNPMarkupToolRedact,
};

typedef struct {
    CGFloat strokeWidth;
    uint32_t rgb;
} SNPMarkupStyle;

static NSString *SNPMarkupStyleKey(SNPMarkupTool tool) {
    switch (tool) {
        case SNPMarkupToolRectangle: return @"SnipTickRectangleMarkupStyle";
        case SNPMarkupToolCircle: return @"SnipTickCircleMarkupStyle";
        case SNPMarkupToolRedact: return nil;
        case SNPMarkupToolNone: return nil;
    }
    return nil;
}

static SNPMarkupStyle SNPMarkupSavedStyle(SNPMarkupTool tool) {
    SNPMarkupStyle style = { SNPMarkupDefaultStrokeWidth, SNPMarkupDefaultColorRGB };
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

static SNPRedactionStyle SNPMarkupSavedRedactionStyle(void) {
    NSNumber *saved = [NSUserDefaults.standardUserDefaults objectForKey:SNPMarkupRedactionStyleKey];
    return [saved isEqual:@(SNPRedactionStyleSolid)] ? SNPRedactionStyleSolid : SNPRedactionStyleMosaic;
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
    if (!enabled) _hovered = NO;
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
    _accentSelected = accentSelected;
    [self refreshAppearance];
}

- (void)setPendingEmphasis:(BOOL)pendingEmphasis {
    if (_pendingEmphasis == pendingEmphasis) return;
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
        if (pressed) {
            fill = SNPMarkupAccentColor(appearance, dark ? 0.34 : 0.26);
            border = SNPMarkupAccentColor(appearance, highContrast ? 0.65 : (dark ? 0.42 : 0.36));
            ink = SNPMarkupAccentPressedInkColor(appearance);
        } else if (hovered) {
            fill = SNPMarkupAccentColor(appearance, dark ? 0.25 : 0.19);
            border = SNPMarkupAccentColor(appearance, highContrast ? 0.58 : (dark ? 0.36 : 0.30));
            ink = SNPMarkupAccentColor(appearance, 1.0);
        } else {
            fill = SNPMarkupAccentColor(appearance, dark ? 0.16 : 0.12);
            border = SNPMarkupAccentColor(appearance, highContrast ? 0.50 : (dark ? 0.26 : 0.22));
            ink = SNPMarkupAccentColor(appearance, 1.0);
        }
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

@interface SNPMarkupBackdropView : NSView
- (void)setDisplayImage:(CGImageRef)image;
- (void)configureWithImage:(CGImageRef)image imageRectInParent:(CGRect)imageRect parentView:(NSView *)parentView scale:(CGFloat)scale;
- (void)refreshAppearance;
- (void)clearImage;
@end

@implementation SNPMarkupBackdropView {
    CALayer *_displayLayer;
    CALayer *_shade[4];
    CALayer *_imageLayer;
    CALayer *_shadowOutline;
    CALayer *_accentOutline;
    CGRect _imageRect;
    CGColorRef _accentColor;
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    CALayer *root = [CALayer layer];
    root.masksToBounds = YES;
    self.layer = root;
    self.wantsLayer = YES;

    _displayLayer = [CALayer layer];
    _displayLayer.contentsGravity = kCAGravityResize;
    [root addSublayer:_displayLayer];

    CGColorRef shadeColor = [NSColor colorWithWhite:0 alpha:SNPMarkupShadeOpacity].CGColor;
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
    _imageLayer.contents = (__bridge id)image;
    _imageLayer.hidden = (image == NULL);
    [self layoutLayers];
    [CATransaction commit];
}

- (void)setDisplayImage:(CGImageRef)image {
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    _displayLayer.contents = (__bridge id)image;
    [CATransaction commit];
}

- (void)clearImage {
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    _imageLayer.contents = nil;
    _displayLayer.contents = nil;
    _imageLayer.hidden = YES;
    [CATransaction commit];
}

- (void)layoutLayers {
    NSRect bounds = self.bounds;
    _displayLayer.frame = bounds;
    CGRect hole = CGRectIntersection(bounds, [self backingAlignedRect:_imageRect options:NSAlignAllEdgesNearest]);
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

@interface SNPMarkupFloatingSurfaceView : NSView
@property (nonatomic, readonly) NSView *surfaceView;
@property (nonatomic, copy) void (^onRightClick)(void);
- (NSView *)makeSeparatorViewWithHeight:(CGFloat)height;
- (NSColor *)separatorColorForAppearance:(NSAppearance *)appearance;
- (void)refreshSurfaceAppearance;
- (void)refreshAppearance;
@end

@implementation SNPMarkupFloatingSurfaceView {
    NSVisualEffectView *_surfaceView;
    NSView *_opaqueBackdrop;
    NSView *_surfaceTintView;
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    self.wantsLayer = YES;
    self.layer.masksToBounds = NO;

    _surfaceView = [[NSVisualEffectView alloc] initWithFrame:NSZeroRect];
    _surfaceView.translatesAutoresizingMaskIntoConstraints = NO;
    _surfaceView.material = NSVisualEffectMaterialPopover;
    _surfaceView.blendingMode = NSVisualEffectBlendingModeBehindWindow;
    _surfaceView.state = NSVisualEffectStateActive;
    _surfaceView.wantsLayer = YES;
    _surfaceView.layer.cornerRadius = SNPMarkupToolbarCornerRadius;
    _surfaceView.layer.cornerCurve = kCACornerCurveContinuous;
    _surfaceView.layer.masksToBounds = YES;
    _surfaceView.layer.borderWidth = 1.0;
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
        CGPathRef shadowPath = CGPathCreateWithRoundedRect(self.bounds,
                                                           SNPMarkupToolbarCornerRadius,
                                                           SNPMarkupToolbarCornerRadius,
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

typedef NS_ENUM(NSInteger, SNPRedactionStatusTone) {
    SNPRedactionStatusToneNeutral,
    SNPRedactionStatusToneScanning,
    SNPRedactionStatusToneWarning,
};

static NSString *const SNPRedactionDotPulseKey = @"redactionDotPulse";

@interface SNPMarkupToolbarView : SNPMarkupFloatingSurfaceView
@property (nonatomic, readonly) SNPMarkupIconButton *rectangleButton;
@property (nonatomic, readonly) SNPMarkupIconButton *circleButton;
@property (nonatomic, readonly) SNPMarkupIconButton *redactButton;
@property (nonatomic, readonly) SNPMarkupIconButton *undoButton;
@property (nonatomic, readonly) SNPMarkupIconButton *recognizeTextButton;
@property (nonatomic, readonly) SNPMarkupIconButton *cancelButton;
@property (nonatomic, readonly) SNPMarkupIconButton *confirmButton;
@property (nonatomic, copy) void (^onHoverChange)(SNPMarkupIconButton *button, BOOL hovering);
- (void)updateForActiveTool:(SNPMarkupTool)activeTool hasMarkup:(BOOL)hasMarkup;
- (void)setRedactionStatusText:(NSString *)text tone:(SNPRedactionStatusTone)tone;
- (void)setPendingAction:(SNPMarkupAction)action;
@end

@implementation SNPMarkupToolbarView {
    NSStackView *_stack;
    NSView *_separator;
    CALayer *_redactStatusDot;
    NSString *_redactStatusText;
    SNPRedactionStatusTone _redactStatusTone;
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    [self setAccessibilityElement:NO];
    [self setAccessibilityRole:NSAccessibilityToolbarRole];
    [self setAccessibilityLabel:SNPMarkupLocalized(@"Markup Toolbar")];

    NSImageSymbolConfiguration *toolConfig =
        [NSImageSymbolConfiguration configurationWithPointSize:14.0 weight:NSFontWeightMedium];
    NSImageSymbolConfiguration *actionConfig =
        [NSImageSymbolConfiguration configurationWithPointSize:13.5 weight:NSFontWeightMedium];
    NSImageSymbolConfiguration *confirmConfig =
        [NSImageSymbolConfiguration configurationWithPointSize:13.5 weight:NSFontWeightSemibold];

    _rectangleButton = [self makeIconButtonWithSymbolName:@"rectangle"
                                             symbolConfig:toolConfig
                                               buttonType:NSButtonTypePushOnPushOff
                                                     role:SNPMarkupButtonRoleToggleAccent];
    _rectangleButton.accessibilityLabel = SNPMarkupLocalized(@"Rectangle");

    _circleButton = [self makeIconButtonWithSymbolName:@"circle"
                                          symbolConfig:toolConfig
                                            buttonType:NSButtonTypePushOnPushOff
                                                  role:SNPMarkupButtonRoleToggleAccent];
    _circleButton.accessibilityLabel = SNPMarkupLocalized(@"Circle");

    _redactButton = [self makeIconButtonWithSymbolName:@"eye.slash"
                                          symbolConfig:toolConfig
                                            buttonType:NSButtonTypePushOnPushOff
                                                  role:SNPMarkupButtonRoleToggleAccent];
    _redactButton.accessibilityLabel = SNPMarkupLocalized(@"Redact");
    _redactButton.wantsLayer = YES;
    _redactStatusDot = [CALayer layer];
    _redactStatusDot.cornerRadius = 2.5;
    _redactStatusDot.hidden = YES;
    [_redactButton.layer addSublayer:_redactStatusDot];

    _undoButton = [self makeIconButtonWithSymbolName:@"arrow.uturn.backward"
                                         symbolConfig:toolConfig
                                           buttonType:NSButtonTypeMomentaryPushIn
                                                 role:SNPMarkupButtonRoleNeutral];
    _undoButton.hint = SNPMarkupLocalized(@"Undo Last Markup");
    _undoButton.accessibilityLabel = SNPMarkupLocalized(@"Undo Last Markup");

    _separator = [self makeSeparatorViewWithHeight:16.0];

    _recognizeTextButton = [self makeIconButtonWithSymbolName:@"text.viewfinder"
                                               symbolConfig:actionConfig
                                                 buttonType:NSButtonTypeMomentaryPushIn
                                                       role:SNPMarkupButtonRoleNeutral];
    _recognizeTextButton.hint = SNPMarkupLocalized(@"Recognize Text");
    _recognizeTextButton.accessibilityLabel = SNPMarkupLocalized(@"Recognize Text");

    _cancelButton = [self makeIconButtonWithSymbolName:@"xmark"
                                          symbolConfig:actionConfig
                                            buttonType:NSButtonTypeMomentaryPushIn
                                                  role:SNPMarkupButtonRoleNeutral];
    _cancelButton.hint = SNPMarkupLocalized(@"Cancel Screenshot");
    _cancelButton.accessibilityLabel = SNPMarkupLocalized(@"Cancel");

    _confirmButton = [self makeIconButtonWithSymbolName:@"checkmark"
                                           symbolConfig:confirmConfig
                                             buttonType:NSButtonTypeMomentaryPushIn
                                                   role:SNPMarkupButtonRolePrimaryAccent];
    _confirmButton.hint = SNPMarkupLocalized(@"Copy Screenshot");
    _confirmButton.accessibilityLabel = SNPMarkupLocalized(@"Copy");

    _stack = [NSStackView stackViewWithViews:@[
        _rectangleButton, _circleButton, _redactButton, _undoButton, _separator, _recognizeTextButton, _cancelButton, _confirmButton,
    ]];
    _stack.translatesAutoresizingMaskIntoConstraints = NO;
    _stack.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    _stack.alignment = NSLayoutAttributeCenterY;
    _stack.spacing = 3.0;
    _stack.detachesHiddenViews = NO;
    _stack.edgeInsets = NSEdgeInsetsMake(4.0, SNPMarkupToolbarEdgeInsetX, 4.0, SNPMarkupToolbarEdgeInsetX);
    [_stack setCustomSpacing:5.0 afterView:_undoButton];
    [_stack setCustomSpacing:5.0 afterView:_separator];
    [self.surfaceView addSubview:_stack];

    [NSLayoutConstraint activateConstraints:@[
        [_stack.leadingAnchor constraintEqualToAnchor:self.surfaceView.leadingAnchor],
        [_stack.trailingAnchor constraintEqualToAnchor:self.surfaceView.trailingAnchor],
        [_stack.topAnchor constraintEqualToAnchor:self.surfaceView.topAnchor],
        [_stack.bottomAnchor constraintEqualToAnchor:self.surfaceView.bottomAnchor],
    ]];

    [self updateForActiveTool:SNPMarkupToolNone hasMarkup:NO];
    return self;
}

- (SNPMarkupIconButton *)makeIconButtonWithSymbolName:(NSString *)symbolName
                                         symbolConfig:(NSImageSymbolConfiguration *)symbolConfig
                                           buttonType:(NSButtonType)buttonType
                                                 role:(SNPMarkupButtonRole)role {
    SNPMarkupIconButton *button = [[SNPMarkupIconButton alloc] initWithFrame:NSZeroRect];
    button.translatesAutoresizingMaskIntoConstraints = NO;
    [button setButtonType:buttonType];
    button.buttonRole = role;

    NSImage *symbol = symbolName.length ? [NSImage imageWithSystemSymbolName:symbolName accessibilityDescription:nil] : nil;
    if (symbol) {
        NSImage *configured = [symbol imageWithSymbolConfiguration:symbolConfig] ?: symbol;
        configured.template = YES;
        button.image = configured;
    }

    [NSLayoutConstraint activateConstraints:@[
        [button.widthAnchor constraintEqualToConstant:SNPMarkupButtonSize],
        [button.heightAnchor constraintEqualToConstant:SNPMarkupButtonSize],
    ]];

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

    BOOL circleActive = (activeTool == SNPMarkupToolCircle);
    _circleButton.state = circleActive ? NSControlStateValueOn : NSControlStateValueOff;
    _circleButton.accentSelected = circleActive;
    _circleButton.hint = SNPMarkupLocalized(circleActive ? @"Stop Drawing Circle" : @"Draw Circle");

    BOOL redactActive = (activeTool == SNPMarkupToolRedact);
    _redactButton.state = redactActive ? NSControlStateValueOn : NSControlStateValueOff;
    _redactButton.accentSelected = redactActive;
    [self updateRedactionHint];

    // Keep the Undo button in its fixed slot.
    _undoButton.enabled = hasMarkup;
    [self refreshAppearance];
}

- (void)setPendingAction:(SNPMarkupAction)action {
    _recognizeTextButton.pendingEmphasis = action == SNPMarkupActionRecognizeText;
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
        [_circleButton refreshAppearance];
        [_redactButton refreshAppearance];
        [self refreshRedactionDotForAppearance:appearance];
        [_undoButton refreshAppearance];
        [_recognizeTextButton refreshAppearance];
        [_cancelButton refreshAppearance];
        [_confirmButton refreshAppearance];
    }];
}
@end

@interface SNPMarkupStyleStripView : SNPMarkupFloatingSurfaceView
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
    return [_widthButtons arrayByAddingObjectsFromArray:_colorButtons];
}

- (void)updateForActiveTool:(SNPMarkupTool)activeTool {
    if (activeTool == SNPMarkupToolCircle) {
        [self setAccessibilityLabel:SNPMarkupLocalized(@"Circle Style")];
    } else if (activeTool == SNPMarkupToolRectangle) {
        [self setAccessibilityLabel:SNPMarkupLocalized(@"Rectangle Style")];
    } else {
        [self setAccessibilityLabel:SNPMarkupLocalized(@"Markup Style")];
    }
}

- (void)syncSelectionStates {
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

@interface SNPMarkupRedactionStripView : SNPMarkupFloatingSurfaceView
@property (nonatomic) SNPRedactionStyle selectedStyle;
@property (nonatomic, copy) void (^onSelectStyle)(SNPRedactionStyle style);
@property (nonatomic, copy) void (^onToggleAuto)(void);
@property (nonatomic, copy) void (^onRemoveSelected)(void);
@property (nonatomic, copy) void (^onHoverChange)(SNPMarkupIconButton *button, BOOL hovering);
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

- (SNPMarkupIconButton *)makeStripIconButtonWithImage:(NSImage *)image
                                           buttonType:(NSButtonType)buttonType
                                                 role:(SNPMarkupButtonRole)role
                                               action:(SEL)action {
    SNPMarkupIconButton *button = [[SNPMarkupIconButton alloc] initWithFrame:NSZeroRect];
    button.translatesAutoresizingMaskIntoConstraints = NO;
    button.buttonSideLength = SNPMarkupSwatchSize;
    [button setButtonType:buttonType];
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

static const CFTimeInterval SNPRedactionWipeDuration = 0.18;
static const CFTimeInterval SNPRedactionFadeDuration = 0.10;
static const CGFloat SNPRedactionHandleHitRadius = 6.5;
static const NSUInteger SNPMarkupMaxUndoEntries = 100;

typedef NS_ENUM(NSInteger, SNPRedactionDragMode) {
    SNPRedactionDragNone = 0,
    SNPRedactionDragDraw,
    SNPRedactionDragMove,
    SNPRedactionDragResize,
};

typedef NS_OPTIONS(NSUInteger, SNPRedactionResizeEdges) {
    SNPRedactionResizeNone   = 0,
    SNPRedactionResizeLeft   = 1 << 0,
    SNPRedactionResizeRight  = 1 << 1,
    SNPRedactionResizeTop    = 1 << 2,
    SNPRedactionResizeBottom = 1 << 3,
};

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

@interface SNPMarkupUndoSnapshot : NSObject
@property (nonatomic, copy) NSArray<SNPMarkupOutline *> *outlines;
@property (nonatomic, copy) NSArray<SNPCanvasRedactionItem *> *redactions;
@property (nonatomic, copy) NSArray<NSValue *> *suppressedZones;
@property (nonatomic, copy) NSArray<SNPCanvasRedactionItem *> *clearedAutoRedactions;
@property (nonatomic) uint64_t selectedRedactionID;
@property (nonatomic) BOOL isAutoBatch;
@property (nonatomic, copy) NSArray<NSValue *> *autoBatchRects;
@end

@implementation SNPMarkupUndoSnapshot
@end

@interface SNPMarkupCanvasView : NSView
@property (nonatomic) CGRect imageRect;
@property (nonatomic) SNPMarkupTool activeTool;
@property (nonatomic) CGFloat strokeWidth;
@property (nonatomic) uint32_t strokeColorRGB;
@property (nonatomic) SNPRedactionStyle redactionStyle;
@property (nonatomic, readonly) BOOL hasCommittedMarkup;
@property (nonatomic, readonly) BOOL hasSelectedRedaction;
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
- (NSUInteger)applyAutoRedactions:(NSArray<NSValue *> *)normalizedRects fromSource:(SNPRedactionScanSource)source;
- (void)stopWipeAnimation;
- (NSArray<SNPMarkupOutline *> *)outlinesForConfirmation;
- (NSArray<SNPRedactionMark *> *)redactionsForConfirmation;
@end

@interface SNPMarkupDimView : NSView
@property (nonatomic, weak) SNPMarkupController *controller;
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
                       regionSelection:(BOOL)regionSelection
                            completion:(SNPMarkupCompletion)completion;
- (void)show;
- (void)setImage:(CGImageRef)image;
- (BOOL)canMoveSelection;
- (void)beginSelectionMove;
- (void)moveSelectionToRect:(CGRect)rect;
- (void)endSelectionMove;
- (void)confirm;
- (void)cancel;
- (void)focusPrimaryPanel;
- (void)markupStateDidChange;
- (void)redactionSelectionDidChange;
- (BOOL)handleKeyEvent:(NSEvent *)event;
- (void)receiveRedactionResultsForSession:(uint64_t)sessionID
                                   source:(SNPRedactionScanSource)source
                                    rects:(NSArray<NSValue *> *)rects
                                   failed:(BOOL)failed;
@end

@implementation SNPMarkupCanvasView {
    BOOL _movingSelection;
    CGPoint _selectionDragAnchor;
    CGRect _selectionDragRect;
    BOOL _dragging;
    BOOL _hasDraft;
    BOOL _draftConstrained;
    SNPMarkupShape _draftShape;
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
    SNPRedactionResizeEdges _resizeEdges;
    CGRect _dragOriginalBounds;
    SNPRedactionOrigin _dragOriginalOrigin;
    CGPoint _dragStartPoint;
    BOOL _dragModified;
    NSTimer *_wipeTimer;
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    _strokeWidth = SNPMarkupDefaultStrokeWidth;
    _strokeColorRGB = SNPMarkupDefaultColorRGB;
    _redactionStyle = SNPMarkupSavedRedactionStyle();
    _outlines = [NSMutableArray array];
    _redactions = [NSMutableArray array];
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
    if (_activeTool == SNPMarkupToolCircle) {
        [self setAccessibilityLabel:SNPMarkupLocalized(@"Draw Circle on Screenshot")];
    } else if (_activeTool == SNPMarkupToolRectangle) {
        [self setAccessibilityLabel:SNPMarkupLocalized(@"Draw Rectangle on Screenshot")];
    } else if (_activeTool == SNPMarkupToolRedact) {
        [self setAccessibilityLabel:SNPMarkupLocalized(@"Redact Screenshot")];
    } else {
        [self setAccessibilityLabel:SNPMarkupLocalized(@"Screenshot Markup")];
    }
}

- (void)setStrokeWidth:(CGFloat)strokeWidth {
    if (!(strokeWidth > 0.0) || !isfinite(strokeWidth)) return;
    if (fabs(_strokeWidth - strokeWidth) < 0.001) return;
    _strokeWidth = strokeWidth;
    [self restyleLastMarkup];
    self.needsDisplay = YES;
}

- (void)setStrokeColorRGB:(uint32_t)strokeColorRGB {
    uint32_t masked = strokeColorRGB & 0xFFFFFFu;
    if (_strokeColorRGB == masked) return;
    _strokeColorRGB = masked;
    [self restyleLastMarkup];
    self.needsDisplay = YES;
}

- (BOOL)isFlipped { return YES; }
- (BOOL)isOpaque { return NO; }
- (BOOL)acceptsFirstResponder { return YES; }
- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }
- (BOOL)hasCommittedMarkup { return _undoStack.count > 0 || _outlines.count > 0 || _redactions.count > 0; }
- (BOOL)hasSelectedRedaction { return [self selectedRedactionItem] != nil; }
- (BOOL)autoRedactionsCleared { return _clearedAutoRedactions.count > 0; }
- (BOOL)hasDeferredAutoRedactions { return _deferredAutoBatches.count > 0; }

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
    snap.suppressedZones = [_suppressedZones copy];
    snap.clearedAutoRedactions = _clearedAutoRedactions;
    snap.selectedRedactionID = _selectedRedactionID;
    snap.isAutoBatch = isAutoBatch;
    snap.autoBatchRects = [batchRects copy];
    [_undoStack addObject:snap];
    if (_undoStack.count > SNPMarkupMaxUndoEntries) {
        [_undoStack removeObjectAtIndex:0];
    }
}

- (void)restyleLastMarkup {
    // Style controls can still adjust the outline just drawn with the active tool.
    if (!_stylesLastMarkup || _dragging) return;
    SNPMarkupOutline *last = _outlines.lastObject;
    if (!last) return;
    _outlines[_outlines.count - 1] = [[SNPMarkupOutline alloc] initWithBounds:last.bounds
                                                              strokeWidth:_strokeWidth
                                                                      rgb:_strokeColorRGB
                                                                     shape:last.shape];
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
    self.needsDisplay = YES;
    [self.window invalidateCursorRectsForView:self];
}

- (void)setActiveTool:(SNPMarkupTool)activeTool {
    if (_activeTool == activeTool) return;
    _activeTool = activeTool;
    _stylesLastMarkup = NO;
    if (_dragging || _redactionDragMode != SNPRedactionDragNone) {
        [self cancelActiveDrag];
    }
    if (activeTool != SNPMarkupToolRedact && _selectedRedactionID != 0) {
        _selectedRedactionID = 0;
        self.needsDisplay = YES;
    }
    [self updateAccessibilityLabel];
    [self.window invalidateCursorRectsForView:self];
}

- (void)cancelActiveDrag {
    if (_redactionDragMode == SNPRedactionDragMove || _redactionDragMode == SNPRedactionDragResize) {
        SNPCanvasRedactionItem *item = [self selectedRedactionItem];
        if (item) {
            item.bounds = _dragOriginalBounds;
        }
    }
    _dragging = NO;
    _hasDraft = NO;
    _draftConstrained = NO;
    _redactionDragMode = SNPRedactionDragNone;
    _resizeEdges = SNPRedactionResizeNone;
    _dragModified = NO;
    self.needsDisplay = YES;
    [self applyDeferredAutoRedactions];
}

- (void)undoLastMarkup {
    if (_dragging || _redactionDragMode != SNPRedactionDragNone) {
        [self cancelActiveDrag];
        return;
    }
    if (_undoStack.count > 0) {
        SNPMarkupUndoSnapshot *snap = _undoStack.lastObject;
        [_undoStack removeLastObject];
        [_outlines setArray:snap.outlines ?: @[]];
        [_redactions setArray:snap.redactions ?: @[]];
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
        _stylesLastMarkup = NO;
        [self stopWipeAnimation];
        self.needsDisplay = YES;
        [self.window invalidateCursorRectsForView:self];
        return;
    }
    if (_outlines.count > 0) {
        [_outlines removeLastObject];
        _stylesLastMarkup = NO;
        self.needsDisplay = YES;
    }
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

- (void)resetCursorRects {
    [super resetCursorRects];
    [self addCursorRect:self.bounds cursor:NSCursor.arrowCursor];
    if (_activeTool == SNPMarkupToolNone && [self.controller canMoveSelection]) {
        [self addCursorRect:_imageRect cursor:NSCursor.openHandCursor];
    }
    if (_activeTool != SNPMarkupToolNone && !CGRectIsEmpty(_imageRect)) {
        [self addCursorRect:_imageRect cursor:NSCursor.crosshairCursor];
        if (_activeTool == SNPMarkupToolRedact) {
            for (SNPCanvasRedactionItem *item in _redactions) {
                CGRect vr = [self viewRectFromNormalized:item.bounds];
                if (!CGRectIsEmpty(vr)) {
                    [self addCursorRect:vr cursor:NSCursor.openHandCursor];
                }
            }
        }
    }
}

- (CGPoint)clampPointToImage:(CGPoint)point {
    return CGPointMake(
        MAX(CGRectGetMinX(_imageRect), MIN(CGRectGetMaxX(_imageRect), point.x)),
        MAX(CGRectGetMinY(_imageRect), MIN(CGRectGetMaxY(_imageRect), point.y))
    );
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

- (SNPRedactionResizeEdges)hitTestResizeHandleForRect:(CGRect)vr atPoint:(CGPoint)point {
    CGFloat minX = CGRectGetMinX(vr), midX = CGRectGetMidX(vr), maxX = CGRectGetMaxX(vr);
    CGFloat minY = CGRectGetMinY(vr), midY = CGRectGetMidY(vr), maxY = CGRectGetMaxY(vr);
    struct {
        CGPoint center;
        SNPRedactionResizeEdges edges;
    } handles[8] = {
        { CGPointMake(minX, minY), SNPRedactionResizeLeft | SNPRedactionResizeTop },
        { CGPointMake(maxX, minY), SNPRedactionResizeRight | SNPRedactionResizeTop },
        { CGPointMake(minX, maxY), SNPRedactionResizeLeft | SNPRedactionResizeBottom },
        { CGPointMake(maxX, maxY), SNPRedactionResizeRight | SNPRedactionResizeBottom },
        { CGPointMake(midX, minY), SNPRedactionResizeTop },
        { CGPointMake(midX, maxY), SNPRedactionResizeBottom },
        { CGPointMake(minX, midY), SNPRedactionResizeLeft },
        { CGPointMake(maxX, midY), SNPRedactionResizeRight },
    };
    CGFloat bestDist = SNPRedactionHandleHitRadius;
    SNPRedactionResizeEdges best = SNPRedactionResizeNone;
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
    for (SNPMarkupOutline *outline in _outlines) {
        SNPMarkupDrawOutline(context, [self viewRectFromNormalized:outline.bounds],
                             outline.strokeWidth, outline.rgb, outline.shape);
    }
    if (_dragging && _hasDraft && _activeTool != SNPMarkupToolRedact) {
        SNPMarkupDrawOutline(context, [self currentDraftViewRect], _strokeWidth, _strokeColorRGB, _draftShape);
    }

    // 2. Redactions drawn atop regular annotation pixels.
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

    BOOL selected = !clearing && _activeTool == SNPMarkupToolRedact && item.itemID == _selectedRedactionID;
    SNPDrawRedactionPreview(context, item.cachedMosaicTile, rect, item.style, item.origin,
                            progress, item.wipeFadeOnly, selected, dark);
}

- (void)mouseDown:(NSEvent *)event {
    [self.window makeKeyWindow];
    [self.window makeFirstResponder:self];
    CGPoint point = [self convertPoint:event.locationInWindow fromView:nil];
    if (_activeTool == SNPMarkupToolNone) {
        if (CGRectContainsPoint(_imageRect, point) && [self.controller canMoveSelection]) {
            _movingSelection = YES;
            _selectionDragAnchor = point;
            _selectionDragRect = _imageRect;
            [self.controller beginSelectionMove];
            [NSCursor.closedHandCursor set];
        }
        return;
    }

    if (_activeTool == SNPMarkupToolRedact) {
        // 1. Check resize handles of currently selected redaction first (handles extend slightly past edges).
        SNPCanvasRedactionItem *selected = [self selectedRedactionItem];
        if (selected) {
            CGRect selVR = [self viewRectFromNormalized:selected.bounds];
            SNPRedactionResizeEdges edges = [self hitTestResizeHandleForRect:selVR atPoint:point];
            if (edges != SNPRedactionResizeNone) {
                _redactionDragMode = SNPRedactionDragResize;
                _resizeEdges = edges;
                _dragOriginalBounds = selected.bounds;
                _dragOriginalOrigin = selected.origin;
                _dragStartPoint = [self clampPointToImage:point];
                _dragModified = NO;
                return;
            }
        }

        if (!CGRectContainsPoint(_imageRect, point)) {
            if (_selectedRedactionID != 0) {
                _selectedRedactionID = 0;
                self.needsDisplay = YES;
                [self.controller redactionSelectionDidChange];
            }
            return;
        }

        // 2. Check existing redaction regions (select & move).
        SNPCanvasRedactionItem *hit = [self hitTestRedactionAtPoint:point];
        if (hit) {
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
            return;
        }

        // 3. Empty canvas area -> deselect and immediately start manual redaction drag.
        if (_selectedRedactionID != 0) {
            _selectedRedactionID = 0;
            [self.controller redactionSelectionDidChange];
        }
        _redactionDragMode = SNPRedactionDragDraw;
        _hasDraft = NO;
        _draftShape = SNPMarkupShapeRectangle;
        _draftConstrained = NO;
        _dragAnchor = [self clampPointToImage:point];
        _dragCurrent = _dragAnchor;
        self.needsDisplay = YES;
        return;
    }

    if (!CGRectContainsPoint(_imageRect, point)) return;
    _dragging = YES;
    _hasDraft = NO;
    _draftShape = (_activeTool == SNPMarkupToolCircle) ? SNPMarkupShapeEllipse : SNPMarkupShapeRectangle;
    _draftConstrained = (event.modifierFlags & NSEventModifierFlagShift) != 0;
    _dragAnchor = [self clampPointToImage:point];
    _dragCurrent = _dragAnchor;
}

- (void)mouseDragged:(NSEvent *)event {
    if (_movingSelection) {
        CGPoint point = [self convertPoint:event.locationInWindow fromView:nil];
        [self.controller moveSelectionToRect:CGRectOffset(_selectionDragRect,
            point.x - _selectionDragAnchor.x, point.y - _selectionDragAnchor.y)];
        [NSCursor.closedHandCursor set];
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
            if (_resizeEdges & SNPRedactionResizeLeft) {
                left = MAX(0.0, MIN(right - minW, left + dx));
            }
            if (_resizeEdges & SNPRedactionResizeRight) {
                right = MIN(1.0, MAX(left + minW, right + dx));
            }
            if (_resizeEdges & SNPRedactionResizeTop) {
                top = MAX(0.0, MIN(bottom - minH, top + dy));
            }
            if (_resizeEdges & SNPRedactionResizeBottom) {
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
    _dragCurrent = [self clampPointToImage:point];
    _draftConstrained = (event.modifierFlags & NSEventModifierFlagShift) != 0;
    CGRect draft = [self currentDraftViewRect];
    _hasDraft = CGRectGetWidth(draft) > 0.0 || CGRectGetHeight(draft) > 0.0;
    self.needsDisplay = YES;
}

- (void)flagsChanged:(NSEvent *)event {
    if (_dragging && _draftShape == SNPMarkupShapeEllipse) {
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

- (void)mouseUp:(NSEvent *)event {
    if (_movingSelection) {
        [self mouseDragged:event];
        _movingSelection = NO;
        [self.controller endSelectionMove];
        [self.window invalidateCursorRectsForView:self];
        [NSCursor.openHandCursor set];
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
            }
            return;
        }

        BOOL modified = _dragModified;
        SNPCanvasRedactionItem *item = [self selectedRedactionItem];
        CGRect finalBounds = item ? item.bounds : CGRectZero;
        _redactionDragMode = SNPRedactionDragNone;
        _resizeEdges = SNPRedactionResizeNone;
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
        }
        [self applyDeferredAutoRedactions];
        return;
    }

    if (!_dragging) return;
    CGPoint point = [self convertPoint:event.locationInWindow fromView:nil];
    _dragCurrent = [self clampPointToImage:point];
    _draftConstrained = (event.modifierFlags & NSEventModifierFlagShift) != 0;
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
    if (outline) [self.controller markupStateDidChange];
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

@implementation SNPMarkupDimView
- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    self.wantsLayer = YES;
    self.layer.backgroundColor = [NSColor colorWithWhite:0 alpha:SNPMarkupShadeOpacity].CGColor;
    return self;
}

- (BOOL)isOpaque { return NO; }
- (BOOL)acceptsFirstResponder { return YES; }
- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }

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

@implementation SNPMarkupController {
    NSPanel *_selectionPanel;
    NSArray<NSPanel *> *_otherPanels;
    CGRect _selectionFrame;
    CGImageRef _image;
    CGImageRef _displayImage;
    BOOL _regionSelection;
    BOOL _selectionLocked;
    BOOL _selectionMoving;
    SNPMarkupCompletion _completion;
    BOOL _finished;
    SNPMarkupAction _pendingAction;
    NSArray<SNPMarkupOutline *> *_pendingOutlines;
    NSArray<SNPRedactionMark *> *_pendingRedactions;

    SNPMarkupSavedPanel *_savedSelectionPanel;
    NSMutableArray<SNPMarkupSavedPanel *> *_savedOtherPanels;
    SNPMarkupBackdropView *_backdropView;
    SNPMarkupCanvasView *_canvasView;
    SNPMarkupToolbarView *_toolbarView;
    SNPMarkupStyleStripView *_styleStripView;
    SNPMarkupRedactionStripView *_redactionStripView;
    SNPMarkupTooltipView *_tooltipView;
    __weak SNPMarkupIconButton *_tooltipButton;
    NSTimer *_tooltipDelay;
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
                       regionSelection:(BOOL)regionSelection
                            completion:(SNPMarkupCompletion)completion {
    self = [super init];
    if (!self) return nil;
    _selectionPanel = selectionPanel;
    _otherPanels = [otherPanels copy] ?: @[];
    _selectionFrame = selectionFrame;
    _regionSelection = regionSelection;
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
    if (_displayImage) CGImageRelease(_displayImage);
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

    _toolbarView = [[SNPMarkupToolbarView alloc] initWithFrame:NSZeroRect];
    __weak typeof(self) weakSelf = self;
    _toolbarView.onRightClick = ^{
        __strong typeof(weakSelf) strongSelf = weakSelf;
        [strongSelf cancel];
    };
    _toolbarView.onHoverChange = ^(SNPMarkupIconButton *button, BOOL hovering) {
        [weakSelf trackTooltipForButton:button hovering:hovering];
    };
    _toolbarView.rectangleButton.target = self;
    _toolbarView.rectangleButton.action = @selector(toggleRectangleTool:);
    _toolbarView.circleButton.target = self;
    _toolbarView.circleButton.action = @selector(toggleCircleTool:);
    _toolbarView.redactButton.target = self;
    _toolbarView.redactButton.action = @selector(toggleRedactTool:);
    _toolbarView.undoButton.target = self;
    _toolbarView.undoButton.action = @selector(undoMarkupAction:);
    _toolbarView.recognizeTextButton.target = self;
    _toolbarView.recognizeTextButton.action = @selector(recognizeTextAction:);
    _toolbarView.cancelButton.target = self;
    _toolbarView.cancelButton.action = @selector(cancelAction:);
    _toolbarView.confirmButton.target = self;
    _toolbarView.confirmButton.action = @selector(confirmAction:);
    // Keep the toolbar as a sibling above the canvas so canvas accessibility never hides toolbar buttons.
    [rootView addSubview:_toolbarView];

    _styleStripView = [[SNPMarkupStyleStripView alloc] initWithFrame:NSZeroRect];
    _styleStripView.hidden = YES;
    _styleStripView.onRightClick = ^{
        __strong typeof(weakSelf) strongSelf = weakSelf;
        [strongSelf cancel];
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
    [rootView addSubview:_redactionStripView];

    [CATransaction begin];
    [CATransaction setDisableActions:YES];

    // Swap content views in-place without ordering out or replacing the shared panels.
    _selectionPanel.contentView = rootView;
    _selectionPanel.initialFirstResponder = _canvasView;
    [_backdropView configureWithImage:NULL
                    imageRectInParent:_imageRect
                           parentView:_canvasView
                                scale:scale];
    [_toolbarView refreshAppearance];
    [_styleStripView refreshAppearance];
    [_redactionStripView refreshAppearance];
    [self layoutToolbarAndKeyLoop];

    for (SNPMarkupSavedPanel *saved in _savedOtherPanels) {
        CGRect otherFrame = saved.panel.frame;
        SNPMarkupDimView *dimView = [[SNPMarkupDimView alloc]
            initWithFrame:NSMakeRect(0.0, 0.0, CGRectGetWidth(otherFrame), CGRectGetHeight(otherFrame))];
        dimView.controller = self;
        saved.panel.contentView = dimView;
        saved.panel.initialFirstResponder = dimView;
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
        [strongSelf->_backdropView refreshAppearance];
        [strongSelf->_toolbarView refreshAppearance];
        [strongSelf->_styleStripView refreshAppearance];
        [strongSelf->_redactionStripView refreshAppearance];
        [strongSelf->_tooltipView refreshAppearance];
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
    if (_finished || _selectionMoving || _redactionStarted || !_redactionRequested || !_image) return;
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

- (void)setImage:(CGImageRef)image {
    if (_finished || !image || CGImageGetWidth(image) == 0 || CGImageGetHeight(image) == 0) {
        return;
    }
    if (_regionSelection) {
        CGImageRef retained = CGImageRetain(image);
        if (_displayImage) CGImageRelease(_displayImage);
        _displayImage = retained;
        [_backdropView setDisplayImage:_displayImage];
        [self updateRegionImage];
    } else {
        [self setSelectedImage:image];
    }
}

- (BOOL)canMoveSelection {
    return _regionSelection && !_finished && !_selectionLocked &&
           !_canvasView.hasCommittedMarkup && _pendingAction == SNPMarkupActionCancel;
}

- (void)beginSelectionMove {
    _selectionMoving = YES;
    // Results from the previous crop must not add masks to the new crop.
    [self cancelRedactionSession];
    _redactionStarted = NO;
    [self hideTooltip];
}

- (void)moveSelectionToRect:(CGRect)rect {
    if (![self canMoveSelection] || !SNPMarkupRectIsFinite(rect)) return;
    CGRect bounds = _canvasView.bounds;
    CGFloat sx = _displayImage ? CGImageGetWidth(_displayImage) / CGRectGetWidth(bounds) : [self backingScale];
    CGFloat sy = _displayImage ? CGImageGetHeight(_displayImage) / CGRectGetHeight(bounds) : [self backingScale];
    // Keep the original size and snap the origin to capture pixels, including on Retina displays.
    rect.size = _imageRect.size;
    rect.origin.x = MAX(0.0, MIN(CGRectGetWidth(bounds) - rect.size.width, round(rect.origin.x * sx) / sx));
    rect.origin.y = MAX(0.0, MIN(CGRectGetHeight(bounds) - rect.size.height, round(rect.origin.y * sy) / sy));
    if (CGRectEqualToRect(rect, _imageRect)) return;
    _imageRect = rect;
    CGRect panelFrame = _selectionPanel.frame;
    _selectionFrame = CGRectMake(CGRectGetMinX(panelFrame) + rect.origin.x,
                                CGRectGetMaxY(panelFrame) - CGRectGetMaxY(rect),
                                rect.size.width, rect.size.height);

    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    _canvasView.imageRect = rect;
    [self updateRegionImage];
    [_backdropView configureWithImage:_image imageRectInParent:rect
                         parentView:_canvasView scale:[self backingScale]];
    [self layoutToolbarAndKeyLoop];
    [CATransaction commit];
}

- (void)endSelectionMove {
    _selectionMoving = NO;
    [self startRedactionScanIfNeeded];
}

- (void)updateRegionImage {
    if (!_displayImage) return;
    CGRect bounds = _canvasView.bounds;
    CGFloat sx = CGImageGetWidth(_displayImage) / CGRectGetWidth(bounds);
    CGFloat sy = CGImageGetHeight(_displayImage) / CGRectGetHeight(bounds);
    CGRect pixels = CGRectMake(round(_imageRect.origin.x * sx), round(_imageRect.origin.y * sy),
                               round(_imageRect.size.width * sx), round(_imageRect.size.height * sy));
    CGImageRef crop = CGImageCreateWithImageInRect(_displayImage, pixels);
    if (!crop) {
        [self cancel];
        return;
    }
    [self setSelectedImage:crop];
    CGImageRelease(crop);
}

- (void)setSelectedImage:(CGImageRef)image {
    CGImageRef retained = CGImageRetain(image);
    if (_image) CGImageRelease(_image);
    _image = retained;

    if (_pendingAction != SNPMarkupActionCancel) {
        [self finishWithAction:_pendingAction
                      outlines:_pendingOutlines ?: @[]
                    redactions:_pendingRedactions ?: @[]];
        return;
    }

    CGRect panelFrame = _selectionPanel.frame;
    CGFloat scale = [self backingScale];
    CGRect nextImageRect = SNPMarkupComputeImageRect(panelFrame, scale, _selectionFrame, _image);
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
    }
    [CATransaction commit];

    if (_redactionRequested && !_redactionStarted) {
        [self startRedactionScanIfNeeded];
    }
}

- (SNPMarkupIconButton *)activeToolButton {
    if (_canvasView.activeTool == SNPMarkupToolCircle) return _toolbarView.circleButton;
    if (_canvasView.activeTool == SNPMarkupToolRectangle) return _toolbarView.rectangleButton;
    if (_canvasView.activeTool == SNPMarkupToolRedact) return _toolbarView.redactButton;
    return nil;
}

- (SNPMarkupFloatingSurfaceView *)activeSecondaryStrip {
    if (_canvasView.activeTool == SNPMarkupToolRedact) return _redactionStripView;
    if (_canvasView.activeTool == SNPMarkupToolRectangle || _canvasView.activeTool == SNPMarkupToolCircle) {
        return _styleStripView;
    }
    return nil;
}

- (void)updateKeyLoop {
    NSMutableArray<NSView *> *loop = [NSMutableArray array];
    BOOL styleVisible = (_styleStripView && !_styleStripView.hidden);
    BOOL redactVisible = (_redactionStripView && !_redactionStripView.hidden);
    [loop addObject:_canvasView];
    [loop addObject:_toolbarView.rectangleButton];
    if (styleVisible && _canvasView.activeTool == SNPMarkupToolRectangle) {
        [loop addObjectsFromArray:[_styleStripView focusableControls]];
    }
    [loop addObject:_toolbarView.circleButton];
    if (styleVisible && _canvasView.activeTool == SNPMarkupToolCircle) {
        [loop addObjectsFromArray:[_styleStripView focusableControls]];
    }
    [loop addObject:_toolbarView.redactButton];
    if (redactVisible && _canvasView.activeTool == SNPMarkupToolRedact) {
        [loop addObjectsFromArray:[_redactionStripView focusableControls]];
    }
    if (_canvasView.hasCommittedMarkup) {
        [loop addObject:_toolbarView.undoButton];
    } else {
        _toolbarView.undoButton.nextKeyView = _toolbarView.recognizeTextButton;
    }
    [loop addObject:_toolbarView.recognizeTextButton];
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
    [strip layoutSubtreeIfNeeded];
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
    SNPMarkupIconButton *anchorButton = [self activeToolButton];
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

- (void)layoutToolbarAndKeyLoop {
    [_toolbarView layoutSubtreeIfNeeded];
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
    [self updateKeyLoop];
    [_selectionPanel invalidateCursorRectsForView:_canvasView];
    [_selectionPanel invalidateCursorRectsForView:_toolbarView];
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

- (void)animateSecondaryStripOpening:(SNPMarkupFloatingSurfaceView *)stripView {
    if (!stripView || NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion) return;

    CGRect toolbar = _toolbarView.frame;
    CGRect strip = stripView.frame;
    CALayer *layer = stripView.layer;
    const CGFloat travel = 4.0;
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

    SNPMarkupAnimateOpening(layer, offset, SNPMarkupStyleStripOpeningKey);
}

- (void)hideTooltip {
    [_tooltipDelay invalidate];
    _tooltipDelay = nil;
    _tooltipButton = nil;
    [_tooltipView.layer removeAnimationForKey:SNPMarkupTooltipOpeningKey];
    _tooltipView.hidden = YES;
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
    BOOL preferBelow = _redactionStripView &&
                       [button isDescendantOf:_redactionStripView] &&
                       CGRectGetMinY(_redactionStripView.frame) >= CGRectGetMaxY(_toolbarView.frame) - 1.0;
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

    BOOL nextIsShape = (nextTool == SNPMarkupToolRectangle || nextTool == SNPMarkupToolCircle);
    BOOL nextIsRedact = (nextTool == SNPMarkupToolRedact);
    BOOL prevHadStrip = (previousTool != SNPMarkupToolNone);

    BOOL focusInStrip = NO;
    if (nextTool == SNPMarkupToolNone && [_selectionPanel.firstResponder isKindOfClass:[NSView class]]) {
        NSView *fr = (NSView *)_selectionPanel.firstResponder;
        focusInStrip = (_styleStripView && [fr isDescendantOf:_styleStripView]) ||
                       (_redactionStripView && [fr isDescendantOf:_redactionStripView]);
    }

    _canvasView.activeTool = nextTool;
    [self refreshPendingPayload];
    [_toolbarView updateForActiveTool:nextTool
                            hasMarkup:_canvasView.hasCommittedMarkup];
    [_styleStripView updateForActiveTool:nextTool];

    [_styleStripView.layer removeAnimationForKey:SNPMarkupStyleStripOpeningKey];
    [_redactionStripView.layer removeAnimationForKey:SNPMarkupStyleStripOpeningKey];
    if (!nextIsRedact && _tooltipButton && [_tooltipButton isDescendantOf:_redactionStripView]) {
        [self hideTooltip];
    }
    _styleStripView.hidden = !nextIsShape;
    _redactionStripView.hidden = !nextIsRedact;

    CGRect screenBounds = CGRectZero;
    CGRect visibleFlipped = CGRectZero;
    [self computeScreenBounds:&screenBounds visibleFlipped:&visibleFlipped];

    if (nextIsShape) {
        // Changing tools clears the canvas's restyle target before we load the saved style.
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
    } else if (focusInStrip) {
        NSView *fallbackButton = _toolbarView.rectangleButton;
        if (previousTool == SNPMarkupToolCircle) fallbackButton = _toolbarView.circleButton;
        else if (previousTool == SNPMarkupToolRedact) fallbackButton = _toolbarView.redactButton;
        [_selectionPanel makeFirstResponder:fallbackButton];
    }

    [self updateKeyLoop];
    [_selectionPanel invalidateCursorRectsForView:_canvasView];
    [_selectionPanel invalidateCursorRectsForView:_styleStripView];
    [_selectionPanel invalidateCursorRectsForView:_redactionStripView];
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

- (void)undoMarkupAction:(id)sender {
    (void)sender;
    if (_finished) return;
    BOOL undoWasFocused = (_selectionPanel.firstResponder == _toolbarView.undoButton);
    [_canvasView undoLastMarkup];
    [self markupStateDidChange];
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

- (void)recognizeTextAction:(id)sender {
    (void)sender;
    [self commitAction:SNPMarkupActionRecognizeText
              outlines:[_canvasView outlinesForConfirmation]
            redactions:[_canvasView redactionsForConfirmation]];
}

- (void)refreshPendingPayload {
    if (_pendingAction == SNPMarkupActionCopyImage || _pendingAction == SNPMarkupActionRecognizeText) {
        _pendingOutlines = [_canvasView outlinesForConfirmation];
        _pendingRedactions = [_canvasView redactionsForConfirmation];
    }
}

- (void)redactionSelectionDidChange {
    if (_finished) return;
    [self refreshRedactionStrip];
}

- (void)markupStateDidChange {
    if (_finished) return;
    if (_canvasView.hasCommittedMarkup) _selectionLocked = YES;
    [_selectionPanel invalidateCursorRectsForView:_canvasView];
    [self refreshPendingPayload];
    [_toolbarView updateForActiveTool:_canvasView.activeTool hasMarkup:_canvasView.hasCommittedMarkup];
    [self refreshRedactionStrip];
    [self updateKeyLoop];
}

- (BOOL)handleKeyEvent:(NSEvent *)event {
    if (_finished || !event) return NO;
    if (event.keyCode == kVK_Escape) {
        [self cancel];
        return YES;
    }
    if ((event.keyCode == kVK_Delete || event.keyCode == kVK_ForwardDelete) &&
        _canvasView.activeTool == SNPMarkupToolRedact && _canvasView.hasSelectedRedaction) {
        NSEventModifierFlags blocked = event.modifierFlags &
            (NSEventModifierFlagCommand | NSEventModifierFlagOption | NSEventModifierFlagControl);
        if (blocked == 0) {
            [_canvasView deleteSelectedRedaction];
            return YES;
        }
    }
    if (SNPMarkupIsCommandKey(event, @"z", kVK_ANSI_Z)) {
        [self undoMarkupAction:nil];
        return YES;
    }
    if (SNPMarkupIsCommandKey(event, @"c", kVK_ANSI_C) || SNPMarkupIsReturnEvent(event)) {
        [self confirm];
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

- (void)disposeOverlay {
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
    [_backdropView clearImage];
    if (_image) {
        CGImageRelease(_image);
        _image = NULL;
    }
    if (_displayImage) {
        CGImageRelease(_displayImage);
        _displayImage = NULL;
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
    for (SNPMarkupSavedPanel *saved in _savedOtherPanels) {
        saved.panel.contentView = saved.previousContentView;
        saved.panel.initialFirstResponder = saved.previousInitialFirstResponder;
    }
    if (_savedSelectionPanel.panel) {
        _savedSelectionPanel.panel.contentView = _savedSelectionPanel.previousContentView;
        _savedSelectionPanel.panel.initialFirstResponder = _savedSelectionPanel.previousInitialFirstResponder;
    }
    [CATransaction commit];

    [_savedOtherPanels removeAllObjects];
    _savedSelectionPanel = nil;
    _selectionPanel = nil;
    _otherPanels = nil;
    _backdropView = nil;
    _canvasView = nil;
    _toolbarView = nil;
    _styleStripView = nil;
    _redactionStripView = nil;
    [CATransaction flush];
    [NSCursor.arrowCursor set];
}

- (void)finishWithAction:(SNPMarkupAction)action
                outlines:(NSArray<SNPMarkupOutline *> *)outlines
              redactions:(NSArray<SNPRedactionMark *> *)redactions {
    if (_finished) return;
    _finished = YES;
    _pendingOutlines = nil;
    _pendingRedactions = nil;

    CGFloat imageShortSide = MIN(CGRectGetWidth(_imageRect), CGRectGetHeight(_imageRect));
    SNPMarkupCompletion completion = _completion;
    _completion = nil;
    // Keep the final crop alive while disposing the overlay and delivering it to the caller.
    id snapshot = (__bridge id)_image;
    [self disposeOverlay];
    if (activeMarkupController == self) {
        activeMarkupController = nil;
    }

    if (completion) {
        completion(action, (__bridge CGImageRef)snapshot, outlines ?: @[], redactions ?: @[], imageShortSide);
    }
}

- (void)confirm {
    [self commitAction:SNPMarkupActionCopyImage
              outlines:[_canvasView outlinesForConfirmation]
            redactions:[_canvasView redactionsForConfirmation]];
}

- (void)commitAction:(SNPMarkupAction)action
            outlines:(NSArray<SNPMarkupOutline *> *)outlines
          redactions:(NSArray<SNPRedactionMark *> *)redactions {
    if (_finished) return;
    if (!_image) {
        _pendingAction = action;
        _pendingOutlines = outlines;
        _pendingRedactions = redactions;
        [_toolbarView setPendingAction:action];
        if (action == SNPMarkupActionRecognizeText) {
            [self showTooltipText:SNPMarkupLocalized(@"Preparing Screenshot…") forButton:_toolbarView.recognizeTextButton];
        }
        return;
    }
    [self finishWithAction:action outlines:outlines redactions:redactions];
}

- (void)cancel {
    [self finishWithAction:SNPMarkupActionCancel outlines:@[] redactions:@[]];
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

BOOL SNPShowMarkupEditor(NSPanel *selectionPanel, NSArray<NSPanel *> *otherPanels, CGRect selectionFrame, BOOL regionSelection, SNPMarkupCompletion completion) {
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
                                                                          regionSelection:regionSelection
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
