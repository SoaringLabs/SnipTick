#import "selection_markup.h"

#import <AppKit/AppKit.h>
#import <Carbon/Carbon.h>
#import <QuartzCore/QuartzCore.h>
#include <math.h>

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
};

typedef struct {
    CGFloat strokeWidth;
    uint32_t rgb;
} SNPMarkupStyle;

static NSString *SNPMarkupStyleKey(SNPMarkupTool tool) {
    switch (tool) {
        case SNPMarkupToolRectangle: return @"SnipTickRectangleMarkupStyle";
        case SNPMarkupToolCircle: return @"SnipTickCircleMarkupStyle";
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
    return NSMakeSize(SNPMarkupButtonSize, SNPMarkupButtonSize);
}

- (void)setEnabled:(BOOL)enabled {
    [super setEnabled:enabled];
    if (!enabled) _hovered = NO;
    [self refreshAppearance];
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

- (void)refreshAppearance {
    NSAppearance *appearance = self.effectiveAppearance;
    BOOL dark = SNPMarkupIsDarkAppearance(appearance);
    BOOL highContrast = NSWorkspace.sharedWorkspace.accessibilityDisplayShouldIncreaseContrast;
    BOOL enabled = self.enabled;
    BOOL pressed = enabled && (self.isHighlighted || _pendingEmphasis);
    BOOL hovered = enabled && _hovered;

    NSColor *fill = nil;
    NSColor *border = nil;
    CGFloat borderWidth = highContrast ? 1.25 : 1.0;
    NSColor *ink = nil;

    if (!enabled) {
        ink = dark ? [NSColor colorWithWhite:1.0 alpha:0.26] : [NSColor colorWithWhite:0.0 alpha:0.25];
    } else if (_buttonRole == SNPMarkupButtonRolePrimaryAccent) {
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
    } else if (_buttonRole == SNPMarkupButtonRoleToggleAccent && _accentSelected) {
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
- (void)configureWithImage:(CGImageRef)image imageRectInParent:(CGRect)imageRect parentView:(NSView *)parentView scale:(CGFloat)scale;
- (void)refreshAppearance;
- (void)clearImage;
@end

@implementation SNPMarkupBackdropView {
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

- (void)clearImage {
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    _imageLayer.contents = nil;
    _imageLayer.hidden = YES;
    [CATransaction commit];
}

- (void)layoutLayers {
    NSRect bounds = self.bounds;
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
    NSSize size = _label.intrinsicContentSize;
    return NSMakeSize(ceil(size.width) + 18, 26);
}

- (void)layout {
    [super layout];
    NSRect bounds = self.surfaceView.bounds;
    CGFloat height = _label.intrinsicContentSize.height;
    _label.frame = NSMakeRect(8, floor((NSHeight(bounds) - height) / 2), MAX(0, NSWidth(bounds) - 16), height);
}

- (NSView *)hitTest:(NSPoint)point { return nil; }
@end

@interface SNPMarkupToolbarView : SNPMarkupFloatingSurfaceView
@property (nonatomic, readonly) SNPMarkupIconButton *rectangleButton;
@property (nonatomic, readonly) SNPMarkupIconButton *circleButton;
@property (nonatomic, readonly) SNPMarkupIconButton *undoButton;
@property (nonatomic, readonly) SNPMarkupIconButton *recognizeTextButton;
@property (nonatomic, readonly) SNPMarkupIconButton *cancelButton;
@property (nonatomic, readonly) SNPMarkupIconButton *confirmButton;
@property (nonatomic, copy) void (^onHoverChange)(SNPMarkupIconButton *button, BOOL hovering);
- (void)updateForActiveTool:(SNPMarkupTool)activeTool hasMarkup:(BOOL)hasMarkup;
- (void)setPendingAction:(SNPMarkupAction)action;
@end

@implementation SNPMarkupToolbarView {
    NSStackView *_stack;
    NSView *_separator;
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
        _rectangleButton, _circleButton, _undoButton, _separator, _recognizeTextButton, _cancelButton, _confirmButton,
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

    NSImage *symbol = [NSImage imageWithSystemSymbolName:symbolName accessibilityDescription:nil];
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

    // Keep the Undo button in its fixed slot.
    _undoButton.enabled = hasMarkup;
    [self refreshAppearance];
}

- (void)setPendingAction:(SNPMarkupAction)action {
    _recognizeTextButton.pendingEmphasis = action == SNPMarkupActionRecognizeText;
    _confirmButton.pendingEmphasis = action == SNPMarkupActionCopyImage;
}

- (void)refreshAppearance {
    NSAppearance *appearance = self.effectiveAppearance;
    [appearance performAsCurrentDrawingAppearance:^{
        [self refreshSurfaceAppearance];
        _separator.layer.backgroundColor = [self separatorColorForAppearance:appearance].CGColor;
        [_rectangleButton refreshAppearance];
        [_circleButton refreshAppearance];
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

@interface SNPMarkupCanvasView : NSView
@property (nonatomic) CGRect imageRect;
@property (nonatomic) SNPMarkupTool activeTool;
@property (nonatomic) CGFloat strokeWidth;
@property (nonatomic) uint32_t strokeColorRGB;
@property (nonatomic, readonly) BOOL hasCommittedMarkup;
@property (nonatomic, weak) SNPMarkupController *controller;
- (void)undoLastMarkup;
- (NSArray<SNPMarkupOutline *> *)outlinesForConfirmation;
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
                            completion:(SNPMarkupCompletion)completion;
- (void)show;
- (void)setImage:(CGImageRef)image;
- (void)confirm;
- (void)cancel;
- (void)focusPrimaryPanel;
- (void)markupStateDidChange;
- (BOOL)handleKeyEvent:(NSEvent *)event;
@end

@implementation SNPMarkupCanvasView {
    BOOL _dragging;
    BOOL _hasDraft;
    BOOL _draftConstrained;
    SNPMarkupShape _draftShape;
    CGPoint _dragAnchor;
    CGPoint _dragCurrent;
    NSMutableArray<SNPMarkupOutline *> *_outlines;
    BOOL _stylesLastMarkup;
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    _strokeWidth = SNPMarkupDefaultStrokeWidth;
    _strokeColorRGB = SNPMarkupDefaultColorRGB;
    _outlines = [NSMutableArray array];
    _draftShape = SNPMarkupShapeRectangle;
    [self setAccessibilityElement:YES];
    [self setAccessibilityRole:NSAccessibilityGroupRole];
    [self updateAccessibilityLabel];
    return self;
}

- (void)updateAccessibilityLabel {
    if (_activeTool == SNPMarkupToolCircle) {
        [self setAccessibilityLabel:SNPMarkupLocalized(@"Draw Circle on Screenshot")];
    } else if (_activeTool == SNPMarkupToolRectangle) {
        [self setAccessibilityLabel:SNPMarkupLocalized(@"Draw Rectangle on Screenshot")];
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
- (BOOL)hasCommittedMarkup { return _outlines.count > 0; }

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
    if (_dragging) {
        _dragging = NO;
        _hasDraft = NO;
        _draftConstrained = NO;
        self.needsDisplay = YES;
    }
    [self updateAccessibilityLabel];
    [self.window invalidateCursorRectsForView:self];
}

- (void)undoLastMarkup {
    if (_dragging) {
        _dragging = NO;
        _hasDraft = NO;
        _draftConstrained = NO;
    } else if (_outlines.count) {
        [_outlines removeLastObject];
        _stylesLastMarkup = NO;
    }
    self.needsDisplay = YES;
}

- (void)resetCursorRects {
    [super resetCursorRects];
    [self addCursorRect:self.bounds cursor:NSCursor.arrowCursor];
    if (_activeTool != SNPMarkupToolNone && !CGRectIsEmpty(_imageRect)) {
        [self addCursorRect:_imageRect cursor:NSCursor.crosshairCursor];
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

- (NSArray<SNPMarkupOutline *> *)outlinesForConfirmation {
    SNPMarkupOutline *draft = (_dragging && _hasDraft) ? [self draftOutline] : nil;
    return draft ? [_outlines arrayByAddingObject:draft] : [_outlines copy];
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

    CGContextSaveGState(context);
    CGContextClipToRect(context, _imageRect);
    for (SNPMarkupOutline *outline in _outlines) {
        SNPMarkupDrawOutline(context, [self viewRectFromNormalized:outline.bounds],
                             outline.strokeWidth, outline.rgb, outline.shape);
    }
    if (_dragging && _hasDraft) {
        SNPMarkupDrawOutline(context, [self currentDraftViewRect], _strokeWidth, _strokeColorRGB, _draftShape);
    }
    CGContextRestoreGState(context);
}

- (void)mouseDown:(NSEvent *)event {
    [self.window makeKeyWindow];
    [self.window makeFirstResponder:self];
    if (_activeTool == SNPMarkupToolNone) return;
    CGPoint point = [self convertPoint:event.locationInWindow fromView:nil];
    if (!CGRectContainsPoint(_imageRect, point)) return;
    _dragging = YES;
    _hasDraft = NO;
    _draftShape = (_activeTool == SNPMarkupToolCircle) ? SNPMarkupShapeEllipse : SNPMarkupShapeRectangle;
    _draftConstrained = (event.modifierFlags & NSEventModifierFlagShift) != 0;
    _dragAnchor = [self clampPointToImage:point];
    _dragCurrent = _dragAnchor;
}

- (void)mouseDragged:(NSEvent *)event {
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
    if (!_dragging) return;
    CGPoint point = [self convertPoint:event.locationInWindow fromView:nil];
    _dragCurrent = [self clampPointToImage:point];
    _draftConstrained = (event.modifierFlags & NSEventModifierFlagShift) != 0;
    SNPMarkupOutline *outline = [self draftOutline];
    if (outline) {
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
    SNPMarkupCompletion _completion;
    BOOL _finished;
    SNPMarkupAction _pendingAction;
    NSArray<SNPMarkupOutline *> *_pendingOutlines;

    SNPMarkupSavedPanel *_savedSelectionPanel;
    NSMutableArray<SNPMarkupSavedPanel *> *_savedOtherPanels;
    SNPMarkupBackdropView *_backdropView;
    SNPMarkupCanvasView *_canvasView;
    SNPMarkupToolbarView *_toolbarView;
    SNPMarkupStyleStripView *_styleStripView;
    SNPMarkupTooltipView *_tooltipView;
    __weak SNPMarkupIconButton *_tooltipButton;
    NSTimer *_tooltipDelay;
    CGRect _imageRect;
    id _keyMonitor;
    id _accessibilityObserver;
}

- (instancetype)initWithSelectionPanel:(NSPanel *)selectionPanel
                           otherPanels:(NSArray<NSPanel *> *)otherPanels
                        selectionFrame:(CGRect)selectionFrame
                            completion:(SNPMarkupCompletion)completion {
    self = [super init];
    if (!self) return nil;
    _selectionPanel = selectionPanel;
    _otherPanels = [otherPanels copy] ?: @[];
    _selectionFrame = selectionFrame;
    _completion = [completion copy];
    _savedOtherPanels = [NSMutableArray array];
    return self;
}

- (void)dealloc {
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
        [strongSelf refreshPendingOutlines];
    };
    _styleStripView.onSelectColorRGB = ^(uint32_t rgb) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || strongSelf->_finished) return;
        strongSelf->_canvasView.strokeColorRGB = rgb;
        [strongSelf saveActiveToolStyle];
        [strongSelf refreshPendingOutlines];
    };
    [rootView addSubview:_styleStripView];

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

- (void)setImage:(CGImageRef)image {
    if (_finished || !image || CGImageGetWidth(image) == 0 || CGImageGetHeight(image) == 0) {
        return;
    }
    CGImageRef retained = CGImageRetain(image);
    if (_image) CGImageRelease(_image);
    _image = retained;

    if (_pendingAction != SNPMarkupActionCancel) {
        [self finishWithAction:_pendingAction outlines:_pendingOutlines ?: @[]];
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
    [_backdropView configureWithImage:_image
                    imageRectInParent:_imageRect
                           parentView:_canvasView
                                scale:scale];
    if (rectChanged) {
        [self layoutToolbarAndKeyLoop];
    }
    [CATransaction commit];
}

- (SNPMarkupIconButton *)activeToolButton {
    if (_canvasView.activeTool == SNPMarkupToolCircle) return _toolbarView.circleButton;
    if (_canvasView.activeTool == SNPMarkupToolRectangle) return _toolbarView.rectangleButton;
    return nil;
}

- (void)updateKeyLoop {
    NSMutableArray<NSView *> *loop = [NSMutableArray array];
    BOOL styleVisible = (_styleStripView && !_styleStripView.hidden);
    [loop addObject:_canvasView];
    [loop addObject:_toolbarView.rectangleButton];
    if (styleVisible && _canvasView.activeTool == SNPMarkupToolRectangle) {
        [loop addObjectsFromArray:[_styleStripView focusableControls]];
    }
    [loop addObject:_toolbarView.circleButton];
    if (styleVisible && _canvasView.activeTool == SNPMarkupToolCircle) {
        [loop addObjectsFromArray:[_styleStripView focusableControls]];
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

- (void)layoutStyleStripWithScreenBounds:(CGRect)screenBounds visibleFlipped:(CGRect)visibleFlipped {
    if (!_styleStripView) return;
    [_styleStripView layoutSubtreeIfNeeded];
    NSSize size = _styleStripView.fittingSize;
    size.width = ceil(MAX(1.0, size.width));
    size.height = ceil(MAX(1.0, size.height));

    CGRect anchorFrame = CGRectZero;
    SNPMarkupIconButton *anchorButton = [self activeToolButton];
    if (anchorButton && _toolbarView.superview) {
        [_toolbarView layoutSubtreeIfNeeded];
        anchorFrame = [_toolbarView.superview convertRect:anchorButton.bounds fromView:anchorButton];
    }

    CGPoint origin = SNPMarkupComputeStyleStripOrigin(screenBounds, visibleFlipped, _imageRect,
                                                      _toolbarView.frame, anchorFrame, size);
    _styleStripView.frame = NSMakeRect(origin.x, origin.y, size.width, size.height);
    [_styleStripView layoutSubtreeIfNeeded];
    [_selectionPanel invalidateCursorRectsForView:_styleStripView];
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

    [self layoutStyleStripWithScreenBounds:screenBounds visibleFlipped:visibleFlipped];
    [self updateKeyLoop];
    [_selectionPanel invalidateCursorRectsForView:_canvasView];
    [_selectionPanel invalidateCursorRectsForView:_toolbarView];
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

- (void)animateStyleStripOpening {
    if (NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion) return;

    CGRect toolbar = _toolbarView.frame;
    CGRect strip = _styleStripView.frame;
    CALayer *layer = _styleStripView.layer;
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
    BOOL above = NSMinY(anchor) - gap - size.height >= NSMinY(visible);
    CGFloat left = MAX(NSMinX(visible), MIN(NSMidX(anchor) - size.width / 2, NSMaxX(visible) - size.width));
    CGFloat top = above ? NSMinY(anchor) - gap - size.height : NSMaxY(anchor) + gap;
    top = MAX(NSMinY(visible), MIN(top, NSMaxY(visible) - size.height));
    _tooltipView.frame = NSMakeRect(round(left), round(top), size.width, size.height);
    _tooltipView.hidden = NO;
    [_tooltipView refreshAppearance];
    [_tooltipView layoutSubtreeIfNeeded];
    CALayer *layer = _tooltipView.layer;
    CGFloat travel = above ? 4.0 : -4.0;
    if (!layer.superlayer.geometryFlipped) travel = -travel;
    SNPMarkupAnimateOpening(layer, CGPointMake(0, travel), SNPMarkupTooltipOpeningKey);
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

    BOOL nextActive = (nextTool != SNPMarkupToolNone);
    _canvasView.activeTool = nextTool;
    [self refreshPendingOutlines];
    [_toolbarView updateForActiveTool:nextTool
                            hasMarkup:_canvasView.hasCommittedMarkup];
    [_styleStripView updateForActiveTool:nextTool];

    BOOL focusInStyleStrip = NO;
    if (!nextActive && _styleStripView && [_selectionPanel.firstResponder isKindOfClass:[NSView class]]) {
        focusInStyleStrip = [(NSView *)_selectionPanel.firstResponder isDescendantOf:_styleStripView];
    }

    [_styleStripView.layer removeAnimationForKey:SNPMarkupStyleStripOpeningKey];
    _styleStripView.hidden = !nextActive;
    if (nextActive) {
        // Changing tools clears the canvas's restyle target before we load the saved style.
        SNPMarkupStyle style = SNPMarkupSavedStyle(nextTool);
        _canvasView.strokeWidth = style.strokeWidth;
        _canvasView.strokeColorRGB = style.rgb;
        _styleStripView.selectedStrokeWidth = style.strokeWidth;
        _styleStripView.selectedColorRGB = style.rgb;
        CGRect screenBounds = CGRectZero;
        CGRect visibleFlipped = CGRectZero;
        [self computeScreenBounds:&screenBounds visibleFlipped:&visibleFlipped];
        [self layoutStyleStripWithScreenBounds:screenBounds visibleFlipped:visibleFlipped];
        [_styleStripView refreshAppearance];
        if (previousTool == SNPMarkupToolNone) [self animateStyleStripOpening];
    } else if (focusInStyleStrip) {
        NSView *fallbackButton = (previousTool == SNPMarkupToolCircle)
            ? _toolbarView.circleButton
            : _toolbarView.rectangleButton;
        [_selectionPanel makeFirstResponder:fallbackButton];
    }

    [self updateKeyLoop];
    [_selectionPanel invalidateCursorRectsForView:_canvasView];
    [_selectionPanel invalidateCursorRectsForView:_styleStripView];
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
    [self commitAction:SNPMarkupActionRecognizeText outlines:@[]];
}

- (void)refreshPendingOutlines {
    if (_pendingOutlines) _pendingOutlines = [_canvasView outlinesForConfirmation];
}

- (void)markupStateDidChange {
    if (_finished) return;
    [self refreshPendingOutlines];
    [_toolbarView updateForActiveTool:_canvasView.activeTool hasMarkup:_canvasView.hasCommittedMarkup];
    [self updateKeyLoop];
}

- (BOOL)handleKeyEvent:(NSEvent *)event {
    if (_finished || !event) return NO;
    if (event.keyCode == kVK_Escape) {
        [self cancel];
        return YES;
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

- (void)disposeOverlay {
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
    [CATransaction flush];
    [NSCursor.arrowCursor set];
}

- (void)finishWithAction:(SNPMarkupAction)action outlines:(NSArray<SNPMarkupOutline *> *)outlines {
    if (_finished) return;
    _finished = YES;
    _pendingOutlines = nil;

    CGFloat imageShortSide = MIN(CGRectGetWidth(_imageRect), CGRectGetHeight(_imageRect));
    SNPMarkupCompletion completion = _completion;
    _completion = nil;
    [self disposeOverlay];
    if (activeMarkupController == self) {
        activeMarkupController = nil;
    }

    if (completion) {
        completion(action, outlines, imageShortSide);
    }
}

- (void)confirm {
    [self commitAction:SNPMarkupActionCopyImage outlines:[_canvasView outlinesForConfirmation]];
}

- (void)commitAction:(SNPMarkupAction)action outlines:(NSArray<SNPMarkupOutline *> *)outlines {
    if (_finished) return;
    if (!_image) {
        _pendingAction = action;
        _pendingOutlines = action == SNPMarkupActionCopyImage ? outlines : nil;
        [_toolbarView setPendingAction:action];
        if (action == SNPMarkupActionRecognizeText) {
            [self showTooltipText:SNPMarkupLocalized(@"Preparing Screenshot…") forButton:_toolbarView.recognizeTextButton];
        }
        return;
    }
    [self finishWithAction:action outlines:outlines];
}

- (void)cancel {
    [self finishWithAction:SNPMarkupActionCancel outlines:@[]];
}
@end

BOOL SNPShowMarkupEditor(NSPanel *selectionPanel, NSArray<NSPanel *> *otherPanels, CGRect selectionFrame, SNPMarkupCompletion completion) {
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
