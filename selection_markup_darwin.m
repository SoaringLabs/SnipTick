#import "selection_markup.h"

#import <AppKit/AppKit.h>
#import <Carbon/Carbon.h>
#import <QuartzCore/QuartzCore.h>
#include <math.h>

static const uint32_t SNPMarkupAccentLightRGB = 0x5145CD;
static const uint32_t SNPMarkupAccentDarkRGB = 0xA5B4FC;
static const uint32_t SNPMarkupPrimaryButtonDarkRGB = 0x5B52D6;

static const CGFloat SNPMarkupRedR = 235.0 / 255.0;
static const CGFloat SNPMarkupRedG = 55.0 / 255.0;
static const CGFloat SNPMarkupRedB = 65.0 / 255.0;
static const CGFloat SNPMarkupStrokeRatio = 0.0125;
static const CGFloat SNPMarkupMinDragPoints = 2.0;

static const CGFloat SNPMarkupToolbarGap = 10.0;
static const CGFloat SNPMarkupScreenMargin = 12.0;
static const CGFloat SNPMarkupInsideMargin = 16.0;
static const CGFloat SNPMarkupToolbarCornerRadius = 11.0;

static NSString *SNPMarkupLocalized(NSString *english) {
    return [NSBundle.mainBundle localizedStringForKey:english value:english table:nil];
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

static NSColor *SNPMarkupFrameAccent(NSAppearance *appearance) {
    uint32_t rgb = SNPMarkupIsDarkAppearance(appearance) ? SNPMarkupAccentDarkRGB : SNPMarkupAccentLightRGB;
    return SNPMarkupColorFromRGB(rgb, 1.0);
}

static NSColor *SNPMarkupPrimaryButtonBezelColor(NSAppearance *appearance) {
    uint32_t rgb = SNPMarkupIsDarkAppearance(appearance) ? SNPMarkupPrimaryButtonDarkRGB : SNPMarkupAccentLightRGB;
    return SNPMarkupColorFromRGB(rgb, 1.0);
}

static NSColor *SNPMarkupOutlineRedColor(void) {
    return [NSColor colorWithSRGBRed:SNPMarkupRedR green:SNPMarkupRedG blue:SNPMarkupRedB alpha:1.0];
}

static NSColor *SNPMarkupActiveToolBezelColor(NSAppearance *appearance) {
    if (SNPMarkupIsDarkAppearance(appearance)) {
        return [NSColor colorWithSRGBRed:224.0 / 255.0 green:52.0 / 255.0 blue:62.0 / 255.0 alpha:1.0];
    }
    return [NSColor colorWithSRGBRed:215.0 / 255.0 green:42.0 / 255.0 blue:52.0 / 255.0 alpha:1.0];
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

// Compute the displayed image frame in flipped (top-left origin) target-screen coordinates.
static CGRect SNPMarkupComputeImageRect(NSScreen *screen, CGRect selectionFrame, CGImageRef image) {
    CGRect screenFrame = screen.frame;
    CGFloat sw = CGRectGetWidth(screenFrame);
    CGFloat sh = CGRectGetHeight(screenFrame);
    CGFloat pw = (CGFloat)CGImageGetWidth(image);
    CGFloat ph = (CGFloat)CGImageGetHeight(image);
    CGFloat imgAspect = pw / ph;
    CGFloat scale = screen.backingScaleFactor > 0.0 ? screen.backingScaleFactor : 1.0;

    BOOL validSelection = SNPMarkupRectIsFinite(selectionFrame) &&
                          selectionFrame.size.width > 0.5 &&
                          selectionFrame.size.height > 0.5;

    if (validSelection) {
        CGRect localFlipped = CGRectMake(
            CGRectGetMinX(selectionFrame) - CGRectGetMinX(screenFrame),
            CGRectGetMaxY(screenFrame) - CGRectGetMaxY(selectionFrame),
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
            CGFloat frameAspect = w / h;
            CGFloat maxAspect = MAX(frameAspect, imgAspect);
            if (maxAspect > 0.0 && fabs(frameAspect - imgAspect) / maxAspect > 0.05) {
                placed = SNPMarkupFitAspectInRect(placed, imgAspect);
            }
            return placed;
        }

        // Window is partially offscreen or spans displays: preserve aspect ratio on the target screen.
        CGFloat baseW = CGRectGetWidth(localFlipped);
        CGFloat baseH = CGRectGetHeight(localFlipped);
        CGFloat frameAspect = baseW / baseH;
        CGFloat maxAspect = MAX(frameAspect, imgAspect);
        if (maxAspect > 0.0 && fabs(frameAspect - imgAspect) / maxAspect > 0.05) {
            baseW = pw / scale;
            baseH = ph / scale;
        } else {
            // Keep natural window width/height while locking aspect to the full image.
            baseW = baseH * imgAspect;
        }

        if (baseW <= sw && baseH <= sh) {
            CGFloat margin = (baseW <= sw - 24.0 && baseH <= sh - 24.0) ? 12.0 : 0.0;
            CGFloat x = MAX(margin, MIN(sw - margin - baseW, CGRectGetMinX(localFlipped)));
            CGFloat y = MAX(margin, MIN(sh - margin - baseH, CGRectGetMinY(localFlipped)));
            return CGRectMake(round(x), round(y), baseW, baseH);
        }

        CGFloat margin = MIN(16.0, MIN(sw, sh) * 0.05);
        CGRect safeBounds = CGRectMake(margin, margin, MAX(1.0, sw - margin * 2.0), MAX(1.0, sh - margin * 2.0));
        CGRect fitted = SNPMarkupFitAspectInRect(safeBounds, imgAspect);
        return CGRectMake(round(fitted.origin.x), round(fitted.origin.y), fitted.size.width, fitted.size.height);
    }

    // Fallback when selectionFrame is empty or invalid: center at natural scale, fitting into screen.
    CGFloat naturalW = pw / scale;
    CGFloat naturalH = ph / scale;
    if (naturalW <= sw && naturalH <= sh) {
        return CGRectMake(round((sw - naturalW) * 0.5), round((sh - naturalH) * 0.5), naturalW, naturalH);
    }
    CGFloat margin = MIN(16.0, MIN(sw, sh) * 0.05);
    CGRect safeBounds = CGRectMake(margin, margin, MAX(1.0, sw - margin * 2.0), MAX(1.0, sh - margin * 2.0));
    CGRect fitted = SNPMarkupFitAspectInRect(safeBounds, imgAspect);
    return CGRectMake(round(fitted.origin.x), round(fitted.origin.y), fitted.size.width, fitted.size.height);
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

static CGFloat SNPMarkupStrokeWidthForRect(CGRect imageRect, CGRect markupRect) {
    CGFloat shorterSide = MIN(CGRectGetWidth(imageRect), CGRectGetHeight(imageRect));
    CGFloat stroke = MAX(1.0, shorterSide * SNPMarkupStrokeRatio);
    CGFloat maxStroke = MIN(CGRectGetWidth(markupRect), CGRectGetHeight(markupRect)) * 0.5;
    return MIN(stroke, maxStroke);
}

static BOOL SNPMarkupIsCommandCopyEvent(NSEvent *event) {
    NSEventModifierFlags relevant = event.modifierFlags &
        (NSEventModifierFlagCommand | NSEventModifierFlagOption | NSEventModifierFlagControl | NSEventModifierFlagShift);
    if (relevant != NSEventModifierFlagCommand) return NO;
    NSString *chars = event.charactersIgnoringModifiers.lowercaseString;
    if ([chars isEqualToString:@"c"]) return YES;
    return event.keyCode == kVK_ANSI_C && (chars.length == 0 || [chars characterAtIndex:0] > 127);
}

static BOOL SNPMarkupIsReturnEvent(NSEvent *event) {
    if (event.keyCode != kVK_Return && event.keyCode != kVK_ANSI_KeypadEnter) return NO;
    NSEventModifierFlags blocked = event.modifierFlags &
        (NSEventModifierFlagCommand | NSEventModifierFlagOption | NSEventModifierFlagControl);
    return blocked == 0;
}

@class SNPMarkupController;

@interface SNPMarkupButton : NSButton
@property (nonatomic, copy) void (^onRightClick)(void);
@end

@implementation SNPMarkupButton
- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }

- (void)rightMouseDown:(NSEvent *)event {
    if (self.onRightClick) {
        self.onRightClick();
        return;
    }
    [super rightMouseDown:event];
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

    CGColorRef shadeColor = [NSColor colorWithWhite:0 alpha:0.28].CGColor;
    for (NSUInteger i = 0; i < 4; i++) {
        _shade[i] = [CALayer layer];
        _shade[i].backgroundColor = shadeColor;
        [root addSublayer:_shade[i]];
    }

    _imageLayer = [CALayer layer];
    _imageLayer.contentsGravity = kCAGravityResize;
    _imageLayer.minificationFilter = kCAFilterTrilinear;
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

- (void)configureWithImage:(CGImageRef)image imageRectInParent:(CGRect)imageRect parentView:(NSView *)parentView scale:(CGFloat)scale {
    _imageRect = [self convertRect:imageRect fromView:parentView];
    CGFloat contentsScale = scale > 0.0 ? scale : 1.0;
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    self.layer.contentsScale = contentsScale;
    _imageLayer.contentsScale = contentsScale;
    _imageLayer.contents = (__bridge id)image;
    [self layoutLayers];
    [CATransaction commit];
}

- (void)clearImage {
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    _imageLayer.contents = nil;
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

@interface SNPMarkupToolbarView : NSView
@property (nonatomic, readonly) SNPMarkupButton *rectangleButton;
@property (nonatomic, readonly) SNPMarkupButton *clearButton;
@property (nonatomic, readonly) SNPMarkupButton *cancelButton;
@property (nonatomic, readonly) SNPMarkupButton *confirmButton;
@property (nonatomic, copy) void (^onRightClick)(void);
- (void)updateForRectangleToolActive:(BOOL)active hasRectangle:(BOOL)hasRect;
- (void)refreshAppearance;
@end

@implementation SNPMarkupToolbarView {
    NSVisualEffectView *_surfaceView;
    NSView *_opaqueBackdrop;
    NSStackView *_stack;
    NSBox *_separator;
    BOOL _rectangleActive;
    BOOL _hasRectangle;
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    self.wantsLayer = YES;
    self.layer.masksToBounds = NO;
    [self setAccessibilityElement:NO];
    [self setAccessibilityRole:NSAccessibilityToolbarRole];
    [self setAccessibilityLabel:SNPMarkupLocalized(@"Markup Toolbar")];

    _surfaceView = [[NSVisualEffectView alloc] initWithFrame:NSZeroRect];
    _surfaceView.translatesAutoresizingMaskIntoConstraints = NO;
    _surfaceView.material = NSVisualEffectMaterialPopover;
    _surfaceView.blendingMode = NSVisualEffectBlendingModeWithinWindow;
    _surfaceView.state = NSVisualEffectStateActive;
    _surfaceView.wantsLayer = YES;
    _surfaceView.layer.cornerRadius = SNPMarkupToolbarCornerRadius;
    _surfaceView.layer.masksToBounds = YES;
    _surfaceView.layer.borderWidth = 1.0;
    [self addSubview:_surfaceView];

    _opaqueBackdrop = [[NSView alloc] initWithFrame:NSZeroRect];
    _opaqueBackdrop.translatesAutoresizingMaskIntoConstraints = NO;
    _opaqueBackdrop.wantsLayer = YES;
    _opaqueBackdrop.hidden = YES;
    [_surfaceView addSubview:_opaqueBackdrop];

    NSImageSymbolConfiguration *symbolConfig =
        [NSImageSymbolConfiguration configurationWithPointSize:12.5 weight:NSFontWeightMedium];

    _rectangleButton = [self makeButtonWithTitle:SNPMarkupLocalized(@"Rectangle")
                                      symbolName:@"rectangle"
                                    symbolConfig:symbolConfig
                                      buttonType:NSButtonTypePushOnPushOff];
    _rectangleButton.accessibilityLabel = SNPMarkupLocalized(@"Rectangle");

    _clearButton = [self makeButtonWithTitle:SNPMarkupLocalized(@"Clear")
                                  symbolName:@"xmark.circle"
                                symbolConfig:symbolConfig
                                  buttonType:NSButtonTypeMomentaryPushIn];
    _clearButton.toolTip = SNPMarkupLocalized(@"Clear Rectangle");
    _clearButton.accessibilityLabel = SNPMarkupLocalized(@"Clear Rectangle");
    _clearButton.hidden = YES;

    _separator = [[NSBox alloc] initWithFrame:NSZeroRect];
    _separator.boxType = NSBoxSeparator;
    _separator.translatesAutoresizingMaskIntoConstraints = NO;
    [_separator.widthAnchor constraintEqualToConstant:1.0].active = YES;
    [_separator.heightAnchor constraintEqualToConstant:18.0].active = YES;

    _cancelButton = [self makeButtonWithTitle:SNPMarkupLocalized(@"Cancel")
                                   symbolName:nil
                                 symbolConfig:symbolConfig
                                   buttonType:NSButtonTypeMomentaryPushIn];
    _cancelButton.toolTip = SNPMarkupLocalized(@"Cancel Screenshot");
    _cancelButton.accessibilityLabel = SNPMarkupLocalized(@"Cancel");

    _confirmButton = [self makeButtonWithTitle:SNPMarkupLocalized(@"Copy")
                                    symbolName:@"doc.on.doc"
                                  symbolConfig:symbolConfig
                                    buttonType:NSButtonTypeMomentaryPushIn];
    _confirmButton.keyEquivalent = @"\r";
    _confirmButton.toolTip = SNPMarkupLocalized(@"Copy Screenshot");
    _confirmButton.accessibilityLabel = SNPMarkupLocalized(@"Copy");

    _stack = [NSStackView stackViewWithViews:@[_rectangleButton, _clearButton, _separator, _cancelButton, _confirmButton]];
    _stack.translatesAutoresizingMaskIntoConstraints = NO;
    _stack.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    _stack.alignment = NSLayoutAttributeCenterY;
    _stack.spacing = 6.0;
    _stack.detachesHiddenViews = YES;
    _stack.edgeInsets = NSEdgeInsetsMake(6.0, 8.0, 6.0, 8.0);
    [_surfaceView addSubview:_stack];

    [NSLayoutConstraint activateConstraints:@[
        [_surfaceView.leadingAnchor constraintEqualToAnchor:self.leadingAnchor],
        [_surfaceView.trailingAnchor constraintEqualToAnchor:self.trailingAnchor],
        [_surfaceView.topAnchor constraintEqualToAnchor:self.topAnchor],
        [_surfaceView.bottomAnchor constraintEqualToAnchor:self.bottomAnchor],

        [_opaqueBackdrop.leadingAnchor constraintEqualToAnchor:_surfaceView.leadingAnchor],
        [_opaqueBackdrop.trailingAnchor constraintEqualToAnchor:_surfaceView.trailingAnchor],
        [_opaqueBackdrop.topAnchor constraintEqualToAnchor:_surfaceView.topAnchor],
        [_opaqueBackdrop.bottomAnchor constraintEqualToAnchor:_surfaceView.bottomAnchor],

        [_stack.leadingAnchor constraintEqualToAnchor:_surfaceView.leadingAnchor],
        [_stack.trailingAnchor constraintEqualToAnchor:_surfaceView.trailingAnchor],
        [_stack.topAnchor constraintEqualToAnchor:_surfaceView.topAnchor],
        [_stack.bottomAnchor constraintEqualToAnchor:_surfaceView.bottomAnchor],
    ]];

    [self updateForRectangleToolActive:NO hasRectangle:NO];
    return self;
}

- (SNPMarkupButton *)makeButtonWithTitle:(NSString *)title
                              symbolName:(NSString *)symbolName
                            symbolConfig:(NSImageSymbolConfiguration *)symbolConfig
                              buttonType:(NSButtonType)buttonType {
    SNPMarkupButton *button = [[SNPMarkupButton alloc] initWithFrame:NSZeroRect];
    button.translatesAutoresizingMaskIntoConstraints = NO;
    button.bezelStyle = NSBezelStylePush;
    button.controlSize = NSControlSizeRegular;
    [button setButtonType:buttonType];
    button.title = title;
    button.font = [NSFont systemFontOfSize:12.5 weight:NSFontWeightMedium];
    if (symbolName) {
        NSImage *symbol = [NSImage imageWithSystemSymbolName:symbolName accessibilityDescription:nil];
        if (symbol) {
            button.image = [symbol imageWithSymbolConfiguration:symbolConfig] ?: symbol;
            button.imagePosition = NSImageLeading;
            button.imageHugsTitle = YES;
        }
    }
    __weak typeof(self) weakSelf = self;
    button.onRightClick = ^{
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (strongSelf && strongSelf.onRightClick) strongSelf.onRightClick();
    };
    return button;
}

- (NSAttributedString *)attributedTitle:(NSString *)title color:(NSColor *)color {
    NSMutableParagraphStyle *paragraph = [[NSMutableParagraphStyle alloc] init];
    paragraph.alignment = NSTextAlignmentCenter;
    paragraph.lineBreakMode = NSLineBreakByClipping;
    return [[NSAttributedString alloc] initWithString:title attributes:@{
        NSFontAttributeName: [NSFont systemFontOfSize:12.5 weight:NSFontWeightMedium],
        NSForegroundColorAttributeName: color,
        NSParagraphStyleAttributeName: paragraph,
    }];
}

- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }

- (void)resetCursorRects {
    [super resetCursorRects];
    [self addCursorRect:self.bounds cursor:NSCursor.arrowCursor];
}

// Consume clicks on the toolbar surface so they never start drawing behind the toolbar.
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

- (void)updateForRectangleToolActive:(BOOL)active hasRectangle:(BOOL)hasRect {
    _rectangleActive = active;
    _hasRectangle = hasRect;
    _rectangleButton.state = active ? NSControlStateValueOn : NSControlStateValueOff;
    if (active) {
        _rectangleButton.toolTip = SNPMarkupLocalized(@"Stop Drawing Rectangle");
    } else if (hasRect) {
        _rectangleButton.toolTip = SNPMarkupLocalized(@"Redraw Rectangle");
    } else {
        _rectangleButton.toolTip = SNPMarkupLocalized(@"Draw Rectangle");
    }
    _clearButton.hidden = !hasRect;
    [self refreshAppearance];
}

- (void)refreshAppearance {
    NSAppearance *appearance = self.effectiveAppearance;
    BOOL dark = SNPMarkupIsDarkAppearance(appearance);
    BOOL reduceTransparency = NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceTransparency;
    BOOL highContrast = NSWorkspace.sharedWorkspace.accessibilityDisplayShouldIncreaseContrast;

    _opaqueBackdrop.hidden = !reduceTransparency;
    _surfaceView.state = reduceTransparency ? NSVisualEffectStateInactive : NSVisualEffectStateActive;

    [appearance performAsCurrentDrawingAppearance:^{
        if (reduceTransparency) {
            _opaqueBackdrop.layer.backgroundColor = NSColor.windowBackgroundColor.CGColor;
        }
        NSColor *borderColor;
        if (highContrast) {
            borderColor = [NSColor.labelColor colorWithAlphaComponent:0.45];
        } else if (dark) {
            borderColor = [NSColor colorWithWhite:1.0 alpha:0.18];
        } else {
            borderColor = [NSColor colorWithWhite:0.0 alpha:0.12];
        }
        _surfaceView.layer.borderColor = borderColor.CGColor;
        _surfaceView.layer.borderWidth = highContrast ? 1.5 : 1.0;

        self.layer.shadowColor = NSColor.blackColor.CGColor;
        self.layer.shadowOpacity = dark ? 0.45f : 0.22f;
        self.layer.shadowRadius = 12.0;
        self.layer.shadowOffset = CGSizeMake(0.0, -4.0);

        NSString *rectTitle = SNPMarkupLocalized(@"Rectangle");
        if (_rectangleActive) {
            _rectangleButton.bezelColor = SNPMarkupActiveToolBezelColor(appearance);
            _rectangleButton.contentTintColor = NSColor.whiteColor;
            _rectangleButton.attributedTitle = [self attributedTitle:rectTitle color:NSColor.whiteColor];
        } else {
            _rectangleButton.bezelColor = nil;
            _rectangleButton.contentTintColor = _hasRectangle ? SNPMarkupOutlineRedColor() : nil;
            _rectangleButton.attributedTitle = [self attributedTitle:rectTitle color:NSColor.labelColor];
        }

        NSString *copyTitle = SNPMarkupLocalized(@"Copy");
        _confirmButton.bezelColor = SNPMarkupPrimaryButtonBezelColor(appearance);
        _confirmButton.contentTintColor = NSColor.whiteColor;
        _confirmButton.attributedTitle = [self attributedTitle:copyTitle color:NSColor.whiteColor];
    }];
}

- (void)viewDidChangeEffectiveAppearance {
    [super viewDidChangeEffectiveAppearance];
    [self refreshAppearance];
}
@end

@interface SNPMarkupCanvasView : NSView
@property (nonatomic) CGRect imageRect;
@property (nonatomic) BOOL rectangleToolActive;
@property (nonatomic, readonly) BOOL hasCommittedRectangle;
@property (nonatomic, readonly) CGRect normalizedRectangle;
@property (nonatomic, weak) SNPMarkupController *controller;
- (void)clearRectangle;
- (CGRect)effectiveNormalizedRectangleForConfirm;
@end

@interface SNPMarkupDimView : NSView
@property (nonatomic, weak) SNPMarkupController *controller;
@end

@interface SNPMarkupPanel : NSPanel
@property (nonatomic, weak) SNPMarkupController *controller;
@end

@interface SNPMarkupController : NSObject
- (instancetype)initWithScreen:(NSScreen *)screen
                selectionFrame:(CGRect)selectionFrame
                         image:(CGImageRef)image
                    completion:(SNPMarkupCompletion)completion;
- (void)show;
- (void)confirm;
- (void)cancel;
- (void)focusPrimaryPanel;
- (void)markupStateDidChange;
- (BOOL)handleKeyEvent:(NSEvent *)event;
@end

@implementation SNPMarkupCanvasView {
    BOOL _dragging;
    BOOL _hasDraft;
    CGPoint _dragAnchor;
    CGPoint _dragCurrent;
    BOOL _hasCommitted;
    CGRect _committedNormalized;
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    [self setAccessibilityElement:YES];
    [self setAccessibilityRole:NSAccessibilityGroupRole];
    [self setAccessibilityLabel:SNPMarkupLocalized(@"Draw Rectangle on Screenshot")];
    return self;
}

- (BOOL)isFlipped { return YES; }
- (BOOL)isOpaque { return NO; }
- (BOOL)acceptsFirstResponder { return YES; }
- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }
- (BOOL)hasCommittedRectangle { return _hasCommitted; }
- (CGRect)normalizedRectangle { return _hasCommitted ? _committedNormalized : CGRectZero; }

- (void)setRectangleToolActive:(BOOL)rectangleToolActive {
    if (_rectangleToolActive == rectangleToolActive) return;
    _rectangleToolActive = rectangleToolActive;
    if (!rectangleToolActive && _dragging) {
        _dragging = NO;
        _hasDraft = NO;
        self.needsDisplay = YES;
    }
    [self.window invalidateCursorRectsForView:self];
}

- (void)clearRectangle {
    _dragging = NO;
    _hasDraft = NO;
    _hasCommitted = NO;
    _committedNormalized = CGRectZero;
    self.needsDisplay = YES;
}

- (void)resetCursorRects {
    [super resetCursorRects];
    [self addCursorRect:self.bounds cursor:NSCursor.arrowCursor];
    if (_rectangleToolActive && !CGRectIsEmpty(_imageRect)) {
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
    return CGRectMake(
        MIN(_dragAnchor.x, _dragCurrent.x),
        MIN(_dragAnchor.y, _dragCurrent.y),
        fabs(_dragCurrent.x - _dragAnchor.x),
        fabs(_dragCurrent.y - _dragAnchor.y)
    );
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

- (CGRect)effectiveNormalizedRectangleForConfirm {
    if (_dragging && _hasDraft) {
        CGRect draft = [self currentDraftViewRect];
        if ([self viewRectMeetsMinSize:draft]) {
            return [self normalizeViewRect:draft];
        }
    }
    return _hasCommitted ? _committedNormalized : CGRectZero;
}

- (void)drawRect:(NSRect)dirtyRect {
    CGRect activeViewRect = CGRectZero;
    if (_dragging && _hasDraft) {
        activeViewRect = [self currentDraftViewRect];
    } else if (_hasCommitted) {
        activeViewRect = [self viewRectFromNormalized:_committedNormalized];
    }
    if (CGRectIsEmpty(activeViewRect) || CGRectIsEmpty(_imageRect)) return;

    CGContextRef ctx = NSGraphicsContext.currentContext.CGContext;
    if (!ctx) return;
    CGContextSaveGState(ctx);
    CGContextClipToRect(ctx, _imageRect);

    CGFloat stroke = SNPMarkupStrokeWidthForRect(_imageRect, activeViewRect);
    if (stroke > 0.0) {
        CGFloat x = CGRectGetMinX(activeViewRect);
        CGFloat y = CGRectGetMinY(activeViewRect);
        CGFloat w = CGRectGetWidth(activeViewRect);
        CGFloat h = CGRectGetHeight(activeViewRect);
        CGRect border[4] = {
            CGRectMake(x, y, w, stroke),
            CGRectMake(x, y + h - stroke, w, stroke),
            CGRectMake(x, y, stroke, h),
            CGRectMake(x + w - stroke, y, stroke, h),
        };
        CGContextSetFillColorWithColor(ctx, SNPMarkupOutlineRedColor().CGColor);
        CGContextFillRects(ctx, border, 4);
    }
    CGContextRestoreGState(ctx);
}

- (void)mouseDown:(NSEvent *)event {
    [self.window makeKeyWindow];
    [self.window makeFirstResponder:self];
    if (!_rectangleToolActive) return;
    CGPoint point = [self convertPoint:event.locationInWindow fromView:nil];
    if (!CGRectContainsPoint(_imageRect, point)) return;
    _dragging = YES;
    _hasDraft = NO;
    _dragAnchor = [self clampPointToImage:point];
    _dragCurrent = _dragAnchor;
}

- (void)mouseDragged:(NSEvent *)event {
    if (!_dragging) return;
    CGPoint point = [self convertPoint:event.locationInWindow fromView:nil];
    _dragCurrent = [self clampPointToImage:point];
    CGRect draft = [self currentDraftViewRect];
    _hasDraft = CGRectGetWidth(draft) > 0.0 || CGRectGetHeight(draft) > 0.0;
    self.needsDisplay = YES;
}

- (void)mouseUp:(NSEvent *)event {
    if (!_dragging) return;
    CGPoint point = [self convertPoint:event.locationInWindow fromView:nil];
    _dragCurrent = [self clampPointToImage:point];
    CGRect draft = [self currentDraftViewRect];
    BOOL changed = NO;
    if ([self viewRectMeetsMinSize:draft]) {
        CGRect normalized = [self normalizeViewRect:draft];
        if (!CGRectIsEmpty(normalized)) {
            _committedNormalized = normalized;
            _hasCommitted = YES;
            changed = YES;
        }
    }
    _dragging = NO;
    _hasDraft = NO;
    self.needsDisplay = YES;
    if (changed) {
        [self.controller markupStateDidChange];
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

@implementation SNPMarkupDimView
- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    self.wantsLayer = YES;
    self.layer.backgroundColor = [NSColor colorWithWhite:0 alpha:0.28].CGColor;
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

@implementation SNPMarkupPanel
- (BOOL)canBecomeKeyWindow { return YES; }
- (BOOL)canBecomeMainWindow { return NO; }

- (BOOL)performKeyEquivalent:(NSEvent *)event {
    if (event.type == NSEventTypeKeyDown && [self.controller handleKeyEvent:event]) {
        return YES;
    }
    return [super performKeyEquivalent:event];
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

@implementation SNPMarkupController {
    NSScreen *_screen;
    CGRect _selectionFrame;
    CGImageRef _image;
    SNPMarkupCompletion _completion;
    BOOL _finished;

    SNPMarkupPanel *_panel;
    NSMutableArray<SNPMarkupPanel *> *_dimPanels;
    SNPMarkupBackdropView *_backdropView;
    SNPMarkupCanvasView *_canvasView;
    SNPMarkupToolbarView *_toolbarView;
    CGRect _imageRect;
    id _accessibilityObserver;
}

- (instancetype)initWithScreen:(NSScreen *)screen
                selectionFrame:(CGRect)selectionFrame
                         image:(CGImageRef)image
                    completion:(SNPMarkupCompletion)completion {
    self = [super init];
    if (!self) return nil;
    _screen = screen;
    _selectionFrame = selectionFrame;
    _image = CGImageRetain(image);
    _completion = [completion copy];
    _dimPanels = [NSMutableArray array];
    return self;
}

- (void)dealloc {
    if (_accessibilityObserver) {
        [NSWorkspace.sharedWorkspace.notificationCenter removeObserver:_accessibilityObserver];
        _accessibilityObserver = nil;
    }
    if (_image) {
        CGImageRelease(_image);
        _image = NULL;
    }
}

- (SNPMarkupPanel *)createOverlayPanelForScreen:(NSScreen *)screen {
    SNPMarkupPanel *panel = [[SNPMarkupPanel alloc]
        initWithContentRect:screen.frame
                  styleMask:NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel
                    backing:NSBackingStoreBuffered
                      defer:NO
                     screen:screen];
    panel.controller = self;
    panel.releasedWhenClosed = NO;
    panel.opaque = NO;
    panel.backgroundColor = NSColor.clearColor;
    panel.hasShadow = NO;
    panel.animationBehavior = NSWindowAnimationBehaviorNone;
    panel.hidesOnDeactivate = NO;
    panel.becomesKeyOnlyIfNeeded = NO;
    panel.acceptsMouseMovedEvents = YES;
    panel.level = NSScreenSaverWindowLevel;
    panel.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces |
                               NSWindowCollectionBehaviorFullScreenAuxiliary |
                               NSWindowCollectionBehaviorStationary |
                               NSWindowCollectionBehaviorIgnoresCycle;
    panel.title = SNPMarkupLocalized(@"Screenshot Markup");
    [panel setFrame:screen.frame display:NO];
    return panel;
}

- (void)show {
    CGRect screenFrame = _screen.frame;
    NSRect localBounds = NSMakeRect(0, 0, CGRectGetWidth(screenFrame), CGRectGetHeight(screenFrame));
    _imageRect = SNPMarkupComputeImageRect(_screen, _selectionFrame, _image);

    _panel = [self createOverlayPanelForScreen:_screen];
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
    _toolbarView.rectangleButton.target = self;
    _toolbarView.rectangleButton.action = @selector(toggleRectangleTool:);
    _toolbarView.clearButton.target = self;
    _toolbarView.clearButton.action = @selector(clearRectangleAction:);
    _toolbarView.cancelButton.target = self;
    _toolbarView.cancelButton.action = @selector(cancelAction:);
    _toolbarView.confirmButton.target = self;
    _toolbarView.confirmButton.action = @selector(confirmAction:);
    // Keep the toolbar as a sibling above the canvas so canvas accessibility never hides toolbar buttons.
    [rootView addSubview:_toolbarView];

    _panel.contentView = rootView;
    _panel.initialFirstResponder = _canvasView;
    [_backdropView configureWithImage:_image
                    imageRectInParent:_imageRect
                           parentView:_canvasView
                                scale:_screen.backingScaleFactor];
    [_toolbarView refreshAppearance];
    [self layoutToolbarAndKeyLoop];

    // Dim any secondary screens so the captured image stays the clear focal point.
    NSNumber *targetDisplay = _screen.deviceDescription[@"NSScreenNumber"];
    for (NSScreen *other in NSScreen.screens) {
        NSNumber *otherDisplay = other.deviceDescription[@"NSScreenNumber"];
        if (other == _screen || (targetDisplay && otherDisplay && [targetDisplay isEqualToNumber:otherDisplay])) {
            continue;
        }
        SNPMarkupPanel *dimPanel = [self createOverlayPanelForScreen:other];
        SNPMarkupDimView *dimView = [[SNPMarkupDimView alloc] initWithFrame:NSMakeRect(0, 0, NSWidth(other.frame), NSHeight(other.frame))];
        dimView.controller = self;
        dimPanel.contentView = dimView;
        [_dimPanels addObject:dimPanel];
    }

    _accessibilityObserver = [NSWorkspace.sharedWorkspace.notificationCenter
        addObserverForName:NSWorkspaceAccessibilityDisplayOptionsDidChangeNotification
                    object:nil
                     queue:NSOperationQueue.mainQueue
                usingBlock:^(NSNotification *note) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || strongSelf->_finished) return;
        [strongSelf->_backdropView refreshAppearance];
        [strongSelf->_toolbarView refreshAppearance];
    }];

    for (SNPMarkupPanel *dimPanel in _dimPanels) {
        [dimPanel orderFrontRegardless];
    }
    [_panel orderFrontRegardless];
    [_panel makeKeyWindow];
    [_panel makeFirstResponder:_canvasView];
    [_panel invalidateCursorRectsForView:_canvasView];
    [_panel invalidateCursorRectsForView:_toolbarView];
}

- (void)layoutToolbarAndKeyLoop {
    [_toolbarView layoutSubtreeIfNeeded];
    NSSize size = _toolbarView.fittingSize;
    size.width = ceil(MAX(1.0, size.width));
    size.height = ceil(MAX(1.0, size.height));

    CGRect sf = _screen.frame;
    CGRect vf = _screen.visibleFrame;
    CGRect visibleFlipped = CGRectMake(
        CGRectGetMinX(vf) - CGRectGetMinX(sf),
        CGRectGetMaxY(sf) - CGRectGetMaxY(vf),
        CGRectGetWidth(vf),
        CGRectGetHeight(vf)
    );
    CGRect screenBounds = CGRectMake(0, 0, CGRectGetWidth(sf), CGRectGetHeight(sf));
    CGPoint origin = SNPMarkupComputeToolbarOrigin(screenBounds, visibleFlipped, _imageRect, size);
    _toolbarView.frame = NSMakeRect(origin.x, origin.y, size.width, size.height);

    // Keep native keyboard Tab navigation clean across visible toolbar buttons.
    if (_canvasView.hasCommittedRectangle) {
        _canvasView.nextKeyView = _toolbarView.rectangleButton;
        _toolbarView.rectangleButton.nextKeyView = _toolbarView.clearButton;
        _toolbarView.clearButton.nextKeyView = _toolbarView.cancelButton;
        _toolbarView.cancelButton.nextKeyView = _toolbarView.confirmButton;
        _toolbarView.confirmButton.nextKeyView = _canvasView;
    } else {
        _canvasView.nextKeyView = _toolbarView.rectangleButton;
        _toolbarView.rectangleButton.nextKeyView = _toolbarView.cancelButton;
        _toolbarView.cancelButton.nextKeyView = _toolbarView.confirmButton;
        _toolbarView.confirmButton.nextKeyView = _canvasView;
    }
    [_panel invalidateCursorRectsForView:_canvasView];
    [_panel invalidateCursorRectsForView:_toolbarView];
}

- (void)focusPrimaryPanel {
    if (_finished || !_panel) return;
    [_panel makeKeyWindow];
}

- (void)toggleRectangleTool:(id)sender {
    _canvasView.rectangleToolActive = !_canvasView.rectangleToolActive;
    [_toolbarView updateForRectangleToolActive:_canvasView.rectangleToolActive
                                  hasRectangle:_canvasView.hasCommittedRectangle];
    [self layoutToolbarAndKeyLoop];
}

- (void)clearRectangleAction:(id)sender {
    BOOL clearWasFocused = (_panel.firstResponder == _toolbarView.clearButton);
    [_canvasView clearRectangle];
    [_toolbarView updateForRectangleToolActive:_canvasView.rectangleToolActive
                                  hasRectangle:NO];
    [self layoutToolbarAndKeyLoop];
    if (clearWasFocused) {
        [_panel makeFirstResponder:_toolbarView.rectangleButton];
    }
}

- (void)cancelAction:(id)sender {
    [self cancel];
}

- (void)confirmAction:(id)sender {
    [self confirm];
}

- (void)markupStateDidChange {
    [_toolbarView updateForRectangleToolActive:_canvasView.rectangleToolActive
                                  hasRectangle:_canvasView.hasCommittedRectangle];
    [self layoutToolbarAndKeyLoop];
}

- (BOOL)handleKeyEvent:(NSEvent *)event {
    if (_finished || !event) return NO;
    if (event.keyCode == kVK_Escape) {
        [self cancel];
        return YES;
    }
    if (SNPMarkupIsCommandCopyEvent(event) || SNPMarkupIsReturnEvent(event)) {
        [self confirm];
        return YES;
    }
    return NO;
}

- (void)disposeOverlay {
    if (_accessibilityObserver) {
        [NSWorkspace.sharedWorkspace.notificationCenter removeObserver:_accessibilityObserver];
        _accessibilityObserver = nil;
    }
    [_backdropView clearImage];
    if (_image) {
        CGImageRelease(_image);
        _image = NULL;
    }
    for (SNPMarkupPanel *dimPanel in _dimPanels) {
        dimPanel.controller = nil;
        [dimPanel orderOut:nil];
        [dimPanel close];
    }
    [_dimPanels removeAllObjects];
    if (_panel) {
        _panel.controller = nil;
        [_panel orderOut:nil];
        [_panel close];
        _panel = nil;
    }
    _backdropView = nil;
    _canvasView = nil;
    _toolbarView = nil;
    [CATransaction flush];
    [NSCursor.arrowCursor set];
}

- (void)finishConfirmed:(BOOL)confirmed rectangle:(CGRect)rect {
    if (_finished) return;
    _finished = YES;

    SNPMarkupCompletion completion = _completion;
    _completion = nil;
    [self disposeOverlay];
    if (activeMarkupController == self) {
        activeMarkupController = nil;
    }

    if (completion) {
        completion(confirmed, confirmed ? rect : CGRectZero);
    }
}

- (void)confirm {
    CGRect rect = [_canvasView effectiveNormalizedRectangleForConfirm];
    [self finishConfirmed:YES rectangle:rect];
}

- (void)cancel {
    [self finishConfirmed:NO rectangle:CGRectZero];
}
@end

static NSScreen *SNPMarkupResolveTargetScreen(NSScreen *screen, CGRect selectionFrame) {
    if (screen && !CGRectIsEmpty(screen.frame)) return screen;
    if (SNPMarkupRectIsFinite(selectionFrame) && !CGRectIsEmpty(selectionFrame)) {
        CGPoint center = CGPointMake(CGRectGetMidX(selectionFrame), CGRectGetMidY(selectionFrame));
        for (NSScreen *candidate in NSScreen.screens) {
            if (CGRectContainsPoint(candidate.frame, center)) return candidate;
        }
        for (NSScreen *candidate in NSScreen.screens) {
            if (CGRectIntersectsRect(candidate.frame, selectionFrame)) return candidate;
        }
    }
    NSScreen *fallback = NSScreen.mainScreen ?: NSScreen.screens.firstObject;
    return (fallback && !CGRectIsEmpty(fallback.frame)) ? fallback : nil;
}

BOOL SNPShowMarkupEditor(NSScreen *screen, CGRect selectionFrame, CGImageRef image, SNPMarkupCompletion completion) {
    if (!NSThread.isMainThread) return NO;
    if (!image || CGImageGetWidth(image) == 0 || CGImageGetHeight(image) == 0 || !completion) {
        return NO;
    }
    NSScreen *targetScreen = SNPMarkupResolveTargetScreen(screen, selectionFrame);
    if (!targetScreen) return NO;

    if (activeMarkupController) {
        SNPCancelMarkupEditor();
    }

    SNPMarkupController *controller = [[SNPMarkupController alloc] initWithScreen:targetScreen
                                                                   selectionFrame:selectionFrame
                                                                            image:image
                                                                       completion:completion];
    if (!controller) return NO;
    activeMarkupController = controller;
    [controller show];
    return YES;
}

void SNPCancelMarkupEditor(void) {
    if (!NSThread.isMainThread) return;
    SNPMarkupController *controller = activeMarkupController;
    if (!controller) return;
    [controller cancel];
}
