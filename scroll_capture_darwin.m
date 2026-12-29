#import "scroll_capture.h"
#import "selection_markup.h"
#import "motion_darwin.h"
#import <ScreenCaptureKit/ScreenCaptureKit.h>

@interface SNPScrollPanel : NSPanel
@end
@implementation SNPScrollPanel
- (BOOL)canBecomeKeyWindow { return YES; }
@end

@interface SNPScrollSession : NSObject <SCStreamDelegate, SCStreamOutput>
@property (nonatomic, copy) void (^completion)(CGImageRef, BOOL, NSError *);
@property (atomic) BOOL stopped;
@property (atomic) BOOL previewVisible;
@property (atomic) NSUInteger previewGeneration;
@end

static SNPScrollSession *activeScroll;

static NSError *ScrollError(void) {
    return [NSError errorWithDomain:@"SnipTick.Scroll" code:1 userInfo:@{
        NSLocalizedDescriptionKey: NSLocalizedString(@"Couldn’t start scrolling capture.", nil)
    }];
}

static SNPScrollPanel *ScrollPanel(NSRect frame, NSScreen *screen) {
    SNPScrollPanel *panel = [[SNPScrollPanel alloc] initWithContentRect:frame
        styleMask:NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel
        backing:NSBackingStoreBuffered defer:NO screen:screen];
    panel.opaque = NO;
    panel.backgroundColor = NSColor.clearColor;
    panel.hasShadow = NO;
    panel.animationBehavior = NSWindowAnimationBehaviorNone;
    panel.hidesOnDeactivate = NO;
    panel.level = NSScreenSaverWindowLevel;
    panel.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces |
                                NSWindowCollectionBehaviorFullScreenAuxiliary |
                                NSWindowCollectionBehaviorIgnoresCycle;
    [panel setFrame:frame display:NO];
    return panel;
}

// Keep paper, viewport and Retina sampling at the same scale.
static const CGFloat PreviewTargetPaperWidth = 184;
static const CGFloat PreviewMinimumPaperWidth = 96;
static const CGFloat PreviewGutter = 17; // 5 pt inset plus the progress rail and its margins.

static CGSize ScrollPreviewPixelSize(CGFloat paperWidth, CGFloat maxStripHeight, CGFloat backingScale) {
    if (paperWidth <= 0 || maxStripHeight <= 0) return CGSizeZero;
    CGFloat scale = MAX(2.0, backingScale);
    return CGSizeMake(ceil(paperWidth * scale), ceil(maxStripHeight * scale));
}

// Work in the same top-left coordinate space as the selection editor. All
// passive feedback lives in a single click-through window excluded from capture.
static NSRect PreviewFrame(NSRect region, NSRect visible, NSRect controls, BOOL *inside) {
    const CGFloat gap = 10;
    const CGFloat margin = 4;
    const CGFloat targetWidth = PreviewTargetPaperWidth + PreviewGutter;
    const CGFloat minWidth = PreviewMinimumPaperWidth + PreviewGutter;
    CGFloat rightSpace = NSMaxX(visible) - margin - (NSMaxX(region) + gap);
    CGFloat leftSpace = (NSMinX(region) - gap) - (NSMinX(visible) + margin);
    CGFloat width = 0, x = 0;
    *inside = NO;
    if (rightSpace >= targetWidth) {
        width = targetWidth;
        x = NSMaxX(region) + gap;
    } else if (leftSpace >= targetWidth) {
        width = targetWidth;
        x = NSMinX(region) - gap - width;
    } else if (MAX(rightSpace, leftSpace) >= minWidth) {
        if (rightSpace >= leftSpace) {
            width = floor(rightSpace);
            x = NSMaxX(region) + gap;
        } else {
            width = floor(leftSpace);
            x = NSMinX(region) - gap - width;
        }
    } else {
        *inside = YES;
        CGFloat insideLeft = MAX(NSMinX(visible) + margin, NSMinX(region) + gap);
        CGFloat insideRight = MIN(NSMaxX(visible), NSMaxX(region)) - gap;
        CGFloat available = floor(insideRight - insideLeft);
        if (available < minWidth) return NSZeroRect;
        width = MIN(targetWidth, available);
        x = insideRight - width;
    }
    CGFloat top = MAX(NSMinY(region), NSMinY(visible) + margin);
    CGFloat bottom = MIN(NSMaxY(region), NSMaxY(visible) - margin);
    NSRect strip = NSMakeRect(x, top, width, bottom - top);
    if (NSIntersectsRect(strip, controls)) {
        if (NSMidY(controls) < NSMidY(region)) top = NSMaxY(controls) + gap;
        else bottom = NSMinY(controls) - gap;
    }
    if (bottom - top < 60 || x < NSMinX(visible)) return NSZeroRect;
    return NSMakeRect(x, top, width, bottom - top);
}

static NSColor *ScrollWarning(NSAppearance *appearance) {
    BOOL dark = [[appearance bestMatchFromAppearancesWithNames:@[NSAppearanceNameAqua, NSAppearanceNameDarkAqua]]
                 isEqualToString:NSAppearanceNameDarkAqua];
    return dark ? [NSColor colorWithSRGBRed:1 green:0.74 blue:0.36 alpha:1] :
                  [NSColor colorWithSRGBRed:0.68 green:0.29 blue:0.03 alpha:1];
}

@interface SNPScrollLabel : SNPMarkupFloatingSurfaceView
- (NSSize)update:(NSString *)text symbol:(NSString *)symbol color:(NSColor *)color warning:(BOOL)warning;
@end

@implementation SNPScrollLabel {
    NSTextField *_label;
    NSImageView *_symbol;
}
- (CGFloat)surfaceCornerRadius { return 7; }
- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    _symbol = [[NSImageView alloc] initWithFrame:NSZeroRect];
    _label = [NSTextField labelWithString:@""];
    _label.font = [NSFont monospacedDigitSystemFontOfSize:11 weight:NSFontWeightMedium];
    [self.surfaceView addSubview:_symbol];
    [self.surfaceView addSubview:_label];
    return self;
}
- (NSSize)update:(NSString *)text symbol:(NSString *)symbol color:(NSColor *)color warning:(BOOL)warning {
    _label.stringValue = text;
    _label.textColor = warning ? ScrollWarning(self.effectiveAppearance) : NSColor.labelColor;
    _symbol.image = [[NSImage imageWithSystemSymbolName:symbol accessibilityDescription:nil]
        imageWithSymbolConfiguration:[NSImageSymbolConfiguration configurationWithPointSize:
            [symbol isEqualToString:@"circle.fill"] ? 7 : 11 weight:NSFontWeightSemibold]];
    _symbol.contentTintColor = color;
    _symbol.frame = NSMakeRect(7, 5, 13, 14);
    NSSize size = _label.cell.cellSize;
    _label.frame = NSMakeRect(23, floor((24 - size.height) / 2), ceil(size.width) + 1, size.height);
    return NSMakeSize(NSMaxX(_label.frame) + 8, 24);
}
@end

@interface SNPScrollMap : NSView
@property (nonatomic, strong) NSImage *thumbnail;
@property (nonatomic) CGFloat viewportHeight;
@property (nonatomic) CGFloat capacity;
@property (nonatomic) BOOL lost;
@end

@implementation SNPScrollMap
- (void)drawRect:(NSRect)dirtyRect {
    NSColor *accent = self.lost ? NSColor.systemOrangeColor : SNPMarkupFrameAccent(self.effectiveAppearance);
    NSRect rail = NSMakeRect(NSWidth(self.bounds) - 8, 6, 3, NSHeight(self.bounds) - 12);
    [[NSColor.labelColor colorWithAlphaComponent:0.10] setFill];
    [[NSBezierPath bezierPathWithRoundedRect:rail xRadius:1.5 yRadius:1.5] fill];
    CGFloat used = MAX(3, round(rail.size.height * self.capacity));
    rail.origin.y += rail.size.height - used;
    rail.size.height = used;
    [[accent colorWithAlphaComponent:0.78] setFill];
    [[NSBezierPath bezierPathWithRoundedRect:rail xRadius:1.5 yRadius:1.5] fill];

    NSRect paper = NSMakeRect(5, 5, NSWidth(self.bounds) - PreviewGutter, NSHeight(self.bounds) - 10);
    [NSGraphicsContext saveGraphicsState];
    [[NSBezierPath bezierPathWithRoundedRect:paper xRadius:5 yRadius:5] addClip];
    [NSColor.textBackgroundColor setFill];
    NSRectFill(paper);
    CGFloat gap = self.lost ? MIN(34, floor(paper.size.height / 3)) : 0;
    if (self.thumbnail) {
        NSSize size = self.thumbnail.size;
        CGFloat h = round(size.height * NSWidth(paper) / size.width);
        NSRect image = NSMakeRect(NSMinX(paper), NSMinY(paper) + gap, NSWidth(paper), h);
        [self.thumbnail drawInRect:image];
        NSRect viewport = image;
        viewport.size.height = MIN(h, self.viewportHeight);
        viewport = NSInsetRect(NSIntersectionRect(viewport, paper), 0.75, 0.75);
        if (!NSIsEmptyRect(viewport)) {
            NSBezierPath *bracket = [NSBezierPath bezierPathWithRoundedRect:viewport xRadius:3 yRadius:3];
            [[accent colorWithAlphaComponent:0.09] setFill];
            [bracket fill];
            [accent setStroke];
            bracket.lineWidth = 1.5;
            [bracket stroke];
        }
        if (NSMaxY(image) > NSMaxY(paper) + 1) {
            NSGradient *fade = [[NSGradient alloc] initWithStartingColor:[NSColor.textBackgroundColor colorWithAlphaComponent:0]
                                                             endingColor:NSColor.textBackgroundColor];
            [fade drawInRect:NSMakeRect(NSMinX(paper), NSMaxY(paper)-18, NSWidth(paper), 18) angle:90];
        }
    }
    if (self.lost) {
        CGFloat seam = NSMinY(paper) + gap;
        NSRect warningArea = NSMakeRect(NSMinX(paper), NSMinY(paper), NSWidth(paper), gap + 18);
        [[NSColor.textBackgroundColor colorWithAlphaComponent:0.94] setFill];
        NSRectFill(warningArea);
        [[accent colorWithAlphaComponent:0.12] setFill];
        NSRectFill(warningArea);
        NSBezierPath *line = [NSBezierPath bezierPath];
        [line moveToPoint:NSMakePoint(NSMinX(paper), seam)];
        [line lineToPoint:NSMakePoint(NSMaxX(paper), seam)];
        [line setLineDash:(CGFloat[]){3, 2} count:2 phase:0];
        [accent setStroke];
        [line stroke];
        CGFloat fontSize = NSWidth(paper) >= 140 ? 9.5 : 8.5;
        NSDictionary *attrs = @{NSFontAttributeName:[NSFont systemFontOfSize:fontSize weight:NSFontWeightSemibold],
            NSForegroundColorAttributeName:ScrollWarning(self.effectiveAppearance)};
        NSString *anchor = NSLocalizedString(@"Last match", nil);
        NSString *missing = NSLocalizedString(@"Gap", nil);
        NSSize anchorSize = [anchor sizeWithAttributes:attrs];
        NSSize missingSize = [missing sizeWithAttributes:attrs];
        [anchor drawAtPoint:NSMakePoint(round(NSMidX(paper) - anchorSize.width / 2), seam + 3)
              withAttributes:attrs];
        [missing drawAtPoint:NSMakePoint(round(NSMidX(paper) - missingSize.width / 2),
                                         NSMinY(paper) + floor((gap - missingSize.height) / 2)) withAttributes:attrs];
    }
    [NSGraphicsContext restoreGraphicsState];
}
@end

@interface SNPScrollOverlay : NSView
- (void)presentPreview:(BOOL)visible;
- (void)animatePreviewTransform:(BOOL)opening context:(NSAnimationContext *)context;
@property (nonatomic, readonly) SNPMarkupFloatingSurfaceView *strip;
@property (nonatomic, readonly) SNPScrollMap *map;
@property (nonatomic, readonly) BOOL previewAvailable;
@property (nonatomic, readonly) CGFloat previewPaperWidth;
@property (nonatomic, readonly) CGFloat maximumStripHeight;
- (instancetype)initWithFrame:(NSRect)frame region:(NSRect)region visible:(NSRect)visible
                     controls:(NSRect)controls pixels:(NSSize)pixels;
- (void)showResult:(SNPScrollResult)result height:(size_t)height formatted:(NSString *)formatted capacity:(CGFloat)capacity;
@end

@implementation SNPScrollOverlay {
    NSRect _region, _visible, _controls;
    NSSize _pixels;
    NSView *_outline;
    SNPScrollLabel *_badge, *_cue;
    NSImageView *_wheel;
    BOOL _started, _previewExpanded;
    NSUInteger _previewMotionID;
}
- (BOOL)isFlipped { return YES; }

- (void)drawRect:(NSRect)dirtyRect {
    // The live app stays visible through the hole. AppKit draws the controls above this shade.
    NSBezierPath *shade = [NSBezierPath bezierPathWithRect:self.bounds];
    shade.windingRule = NSWindingRuleEvenOdd;
    [shade appendBezierPathWithRect:_region];
    [SNPSelectionShadeColor() setFill];
    [shade fill];
}

- (instancetype)initWithFrame:(NSRect)frame region:(NSRect)region visible:(NSRect)visible
                     controls:(NSRect)controls pixels:(NSSize)pixels {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    _region = region;
    _visible = visible;
    _controls = controls;
    _pixels = pixels;
    _outline = [[NSView alloc] initWithFrame:NSInsetRect(region, -1.5, -1.5)];
    _outline.wantsLayer = YES;
    _outline.layer.borderWidth = 1.5;
    _outline.layer.borderColor = SNPMarkupFrameAccent(self.effectiveAppearance).CGColor;
    _outline.layer.shadowRadius = 4;
    _outline.layer.shadowOpacity = 0.25;
    _outline.layer.shadowOffset = CGSizeZero;
    [self addSubview:_outline];
    BOOL inside = NO;
    NSRect preview = PreviewFrame(region, visible, controls, &inside);
    _maximumStripHeight = NSHeight(preview);
    _previewAvailable = !NSIsEmptyRect(preview);
    _previewPaperWidth = _previewAvailable ? MAX(1, NSWidth(preview) - PreviewGutter) : 0;
    preview.size.height = _previewAvailable
        ? MIN(_maximumStripHeight, 10 + MAX(18, round(_previewPaperWidth * pixels.height / pixels.width)))
        : 0;
    _strip = [[SNPMarkupFloatingSurfaceView alloc] initWithFrame:preview];
    _strip.hidden = inside || !_previewAvailable;
    _previewExpanded = !_strip.hidden;
    _strip.alphaValue = 0; // Wait for the first thumbnail, never flash an empty surface.
    _map = [[SNPScrollMap alloc] initWithFrame:_strip.bounds];
    _map.translatesAutoresizingMaskIntoConstraints = NO;
    _map.viewportHeight = _previewAvailable ? MAX(6, round(_previewPaperWidth * pixels.height / pixels.width)) : 0;
    [_strip.surfaceView addSubview:_map];
    [NSLayoutConstraint activateConstraints:@[
        [_map.leadingAnchor constraintEqualToAnchor:_strip.surfaceView.leadingAnchor],
        [_map.trailingAnchor constraintEqualToAnchor:_strip.surfaceView.trailingAnchor],
        [_map.topAnchor constraintEqualToAnchor:_strip.surfaceView.topAnchor],
        [_map.bottomAnchor constraintEqualToAnchor:_strip.surfaceView.bottomAnchor],
    ]];
    [self addSubview:_strip];
    _badge = [[SNPScrollLabel alloc] initWithFrame:NSZeroRect];
    _cue = [[SNPScrollLabel alloc] initWithFrame:NSZeroRect];
    _wheel = [[NSImageView alloc] initWithFrame:NSZeroRect];
    _wheel.image = [NSImage imageWithSystemSymbolName:@"computermouse" accessibilityDescription:nil];
    for (NSView *item in @[_badge, _cue, _wheel]) {
        item.hidden = YES;
        [self addSubview:item];
    }
    return self;
}

- (void)animatePreviewTransform:(BOOL)opening context:(NSAnimationContext *)context {
    CALayer *layer = _strip.layer;
    NSString *key = @"SnipTick.ScrollPreview";
    if (NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion) {
        [layer removeAnimationForKey:key];
        return;
    }
    CGFloat scale = opening ? SNPPanelScale : SNPPanelExitScale;
    CGFloat travel = opening ? SNPPanelTravel : SNPPanelExitTravel;
    CATransform3D compact = SNPTransform(layer, scale, CGPointMake(0, -travel));
    CATransform3D start = opening ? compact : CATransform3DIdentity;
    if ([layer animationForKey:key] && layer.presentationLayer) start = layer.presentationLayer.transform;
    if (opening) {
        [layer addAnimation:SNPSpring(start, SNPPanelEnter) forKey:key];
        return;
    }
    CABasicAnimation *motion = [CABasicAnimation animationWithKeyPath:@"transform"];
    motion.fromValue = [NSValue valueWithCATransform3D:start];
    motion.toValue = [NSValue valueWithCATransform3D:compact];
    motion.duration = context.duration;
    motion.timingFunction = context.timingFunction;
    [layer addAnimation:motion forKey:key];
}

- (void)presentPreview:(BOOL)visible {
    NSUInteger motionID = ++_previewMotionID;
    _previewExpanded = visible;
    if (visible) _strip.hidden = NO;
    if (!_map.thumbnail) {
        _strip.hidden = !visible;
        return;
    }
    [NSAnimationContext runAnimationGroup:^(NSAnimationContext *context) {
        SNPConfigurePanelFade(context, visible, NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion);
        [self animatePreviewTransform:visible context:context];
        self->_strip.animator.alphaValue = visible ? 1 : 0;
    } completionHandler:^{
        // A second click can reverse the fade before this completion runs.
        if (motionID == self->_previewMotionID && !visible) self->_strip.hidden = YES;
    }];
}

- (void)showResult:(SNPScrollResult)result height:(size_t)height formatted:(NSString *)formatted capacity:(CGFloat)capacity {
    BOOL lost = result == SNPScrollLost;
    BOOL warning = lost || result == SNPScrollLimit;
    NSColor *accent = warning ? NSColor.systemOrangeColor : SNPMarkupFrameAccent(self.effectiveAppearance);
    _outline.layer.borderColor = accent.CGColor;
    _outline.layer.shadowColor = accent.CGColor;
    if (_previewAvailable) {
        // Grow from the top edge until the latest rows need to scroll within the strip.
        CGFloat paper = MAX(18, round(_previewPaperWidth * height / _pixels.width));
        CGFloat stripHeight = MIN(_maximumStripHeight, 10 + paper + (lost ? 34 : 0));
        [_strip setFrameSize:NSMakeSize(NSWidth(_strip.frame), stripHeight)];
        _map.lost = lost;
        _map.capacity = capacity;
        _map.needsDisplay = YES;
    }
    NSString *badge = lost ? [NSString stringWithFormat:NSLocalizedString(@"Lost alignment · %@ px kept", nil), formatted]
        : [NSString stringWithFormat:@"%@  ·  %.0f × %@", warning ? NSLocalizedString(@"Length limit reached", nil)
                                                               : NSLocalizedString(@"Capturing", nil), _pixels.width, formatted];
    NSSize size = [_badge update:badge symbol:warning ? @"exclamationmark.triangle.fill" : @"circle.fill"
                         color:warning ? accent : NSColor.systemGreenColor warning:warning];
    CGRect avoid[] = {_controls, _strip.frame};
    _badge.frame = SNPComputeSizeBadgeFrame(self.bounds, _visible, _region, size, avoid, _previewExpanded ? 2 : 1, NULL);
    _badge.hidden = NSIsEmptyRect(_badge.frame);

    BOOL began = !_started && height > _pixels.height;
    _started |= began;
    if (began && !_cue.hidden && !warning && !NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion) {
        [NSAnimationContext runAnimationGroup:^(NSAnimationContext *context) {
            context.duration = 0.16;
            self->_cue.animator.alphaValue = 0;
            self->_wheel.animator.alphaValue = 0;
        } completionHandler:nil];
        return;
    }
    _cue.hidden = !lost && (_started || warning);
    _wheel.hidden = YES;
    if (_cue.hidden) return;
    _cue.alphaValue = 1;
    NSString *hint = lost ? NSLocalizedString(@"Scroll to the last match to reconnect", nil)
                          : NSLocalizedString(@"Scroll down inside the frame", nil);
    NSSize hintSize = [_cue update:hint symbol:lost ? @"arrow.up.and.down" : @"arrow.down" color:accent warning:lost];
    NSRect area = NSIntersectionRect(_region, _visible);
    CGFloat y = lost ? NSMinY(area) + 12 : NSMaxY(area) - hintSize.height - 12;
    NSRect target = NSMakeRect(round(NSMidX(area)-hintSize.width/2), y, hintSize.width, hintSize.height);
    if (NSIntersectsRect(target, _controls)) target.origin.y = NSMinY(_controls) - hintSize.height - 8;
    if (NSIntersectsRect(target, _badge.frame)) target.origin.y = NSMaxY(_badge.frame) + 8;
    _cue.hidden = !NSContainsRect(area, target) || NSIntersectsRect(target, _controls) ||
                  (_previewExpanded && NSIntersectsRect(target, _strip.frame));
    _cue.frame = target;
    if (!lost && !_cue.hidden && NSHeight(area) >= 120) {
        _wheel.frame = NSMakeRect(NSMaxX(area) - 32, round(NSMidY(area) - 13), 18, 26);
        _wheel.contentTintColor = accent;
        _wheel.hidden = NSIntersectsRect(_wheel.frame, _controls) ||
            (_previewExpanded && NSIntersectsRect(_wheel.frame, _strip.frame));
    }
}
@end

@implementation SNPScrollSession {
    SNPScrollPanel *_border, *_controls;
    NSMutableArray<SNPScrollPanel *> *_otherShades;
    SNPScrollToolbar *_toolbar;
    SNPScrollOverlay *_overlay;
    NSNumberFormatter *_formatter;
    size_t _displayedHeight;
    SNPScrollResult _displayedResult;
    // Fixed before the stream starts. Preview work uses the same queue as stitching.
    size_t _previewWidth;
    size_t _previewRows;
    BOOL _previewScheduled, _hasSampledPreview;
    BOOL _awaitingPreview; // main thread only
    SCStream *_stream;
    dispatch_queue_t _samples;
    SNPScrollStitcher *_stitcher;
    id _accessibilityObserver;
    BOOL _ready;
    BOOL _atLimit; // sample queue only
}

- (void)startOnScreen:(NSScreen *)screen region:(CGRect)region pixels:(CGSize)pixels {
    _samples = dispatch_queue_create("SnipTick.ScrollCapture", DISPATCH_QUEUE_SERIAL);
    _stitcher = [SNPScrollStitcher new];
    NSRect frame = screen.frame;
    NSRect visible = NSOffsetRect(screen.visibleFrame, -NSMinX(frame), -NSMinY(frame));
    visible.origin.y = NSHeight(frame) - NSMaxY(visible);
    _formatter = [NSNumberFormatter new];
    _formatter.numberStyle = NSNumberFormatterDecimalStyle;
    _toolbar = [[SNPScrollToolbar alloc] initWithFrame:NSZeroRect];
    NSSize size = _toolbar.fittingSize;
    size = NSMakeSize(ceil(size.width), ceil(size.height));
    [_toolbar setFrameSize:size];
    NSRect bounds = (NSRect){NSZeroPoint, frame.size};
    NSPoint pos = SNPMarkupComputeToolbarOrigin(bounds, visible, region, size);
    _border = ScrollPanel(frame, screen);
    _border.ignoresMouseEvents = YES;
    _overlay = [[SNPScrollOverlay alloc] initWithFrame:bounds region:region visible:visible
                                           controls:(NSRect){pos, size} pixels:pixels];
    _border.contentView = _overlay;
    CGSize previewPixels = ScrollPreviewPixelSize(_overlay.previewPaperWidth,
                                                  _overlay.maximumStripHeight,
                                                  screen.backingScaleFactor);
    _previewWidth = (size_t)previewPixels.width;
    _previewRows = (size_t)previewPixels.height;
    // Keep the frosted card, border, and drop shadow in the passive fullscreen overlay
    // so it shares SNPMarkupToolbarView's exact rendering path while keeping the active panel tight.
    _toolbar.surfaceBackdropView.frame = (NSRect){pos, size};
    [_overlay addSubview:_toolbar.surfaceBackdropView];
    [_toolbar.surfaceBackdropView layoutSubtreeIfNeeded];
    // Match the selection editor on additional displays without consuming mouse events.
    _otherShades = [NSMutableArray array];
    for (NSScreen *other in NSScreen.screens) {
        if (NSIntersectsRect(other.frame, frame)) continue;
        SNPScrollPanel *shade = ScrollPanel(other.frame, other);
        shade.ignoresMouseEvents = YES;
        shade.backgroundColor = SNPSelectionShadeColor();
        [_otherShades addObject:shade];
    }

    NSRect toolbarScreen = NSMakeRect(NSMinX(frame) + pos.x, NSMaxY(frame) - pos.y - size.height,
                                      size.width, size.height);
    _controls = ScrollPanel(toolbarScreen, screen);
    _controls.contentView = _toolbar;
    [_toolbar layoutSubtreeIfNeeded];
    [_toolbar refreshAppearance];
    _toolbar.annotateButton.target = self;
    _toolbar.annotateButton.action = @selector(annotate:);
    _toolbar.cancelButton.target = self;
    _toolbar.cancelButton.action = @selector(cancel:);
    _toolbar.confirmButton.target = self;
    _toolbar.confirmButton.action = @selector(confirm:);
    _toolbar.previewButton.target = self;
    _toolbar.previewButton.action = @selector(togglePreview:);
    _toolbar.previewButton.enabled = _overlay.previewAvailable;
    self.previewVisible = !_overlay.strip.hidden;
    _awaitingPreview = self.previewVisible;
    [_toolbar setPreviewVisible:self.previewVisible];
    [_toolbar showStatus:NSLocalizedString(@"Preparing Screenshot…", nil) height:nil warning:NO];
    // Prepare both backing stores before ordering any of the live panels.
    [_border displayIfNeeded];
    [_controls displayIfNeeded];
    for (SNPScrollPanel *shade in _otherShades) [shade orderFrontRegardless];
    [_border orderFrontRegardless];
    [_controls orderFrontRegardless];
    [_controls orderWindow:NSWindowAbove relativeTo:_border.windowNumber];
    [_controls makeKeyWindow];

    __weak typeof(self) weakSelf = self;
    _accessibilityObserver = [NSWorkspace.sharedWorkspace.notificationCenter
        addObserverForName:NSWorkspaceAccessibilityDisplayOptionsDidChangeNotification
                    object:nil
                     queue:NSOperationQueue.mainQueue
                usingBlock:^(NSNotification *note) {
                    SNPScrollSession *session = weakSelf;
                    if (!session || session.stopped) return;
                    [session->_toolbar refreshAppearance];
                    [session->_overlay.strip refreshAppearance];
                }];

    CGDirectDisplayID displayID = [screen.deviceDescription[@"NSScreenNumber"] unsignedIntValue];
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 8*NSEC_PER_SEC), dispatch_get_main_queue(), ^{
        SNPScrollSession *session = weakSelf;
        if (session && !session->_ready) [session end:NO error:ScrollError()];
    });
    [SCShareableContent getShareableContentExcludingDesktopWindows:NO onScreenWindowsOnly:NO
        completionHandler:^(SCShareableContent *content, NSError *error) {
            dispatch_async(dispatch_get_main_queue(), ^{
                SNPScrollSession *session = weakSelf;
                if (!session || session.stopped) return;
                SCDisplay *display = nil;
                for (SCDisplay *candidate in content.displays) {
                    if (candidate.displayID == displayID) display = candidate;
                }
                if (error || !display) {
                    [session end:NO error:error ?: ScrollError()];
                    return;
                }
                // A menu-bar app may be absent from content.applications. Filter
                // our two panels by window ID and preserve any visible Settings.
                NSMutableArray<SCWindow *> *overlays = [NSMutableArray array];
                for (SCWindow *window in content.windows) {
                    if (window.windowID == session->_controls.windowNumber ||
                        window.windowID == session->_border.windowNumber) [overlays addObject:window];
                }
                if (overlays.count != 2) {
                    [session end:NO error:ScrollError()];
                    return;
                }
                SCContentFilter *filter = [[SCContentFilter alloc] initWithDisplay:display excludingWindows:overlays];
                [session startStream:filter region:region pixels:pixels];
            });
        }];
}

- (void)startStream:(SCContentFilter *)filter region:(CGRect)region pixels:(CGSize)pixels {
    SCStreamConfiguration *config = [SCStreamConfiguration new];
    config.sourceRect = region;
    config.width = (size_t)pixels.width;
    config.height = (size_t)pixels.height;
    config.minimumFrameInterval = CMTimeMake(1, 15);
    config.showsCursor = NO;
    config.pixelFormat = kCVPixelFormatType_32BGRA;
    config.colorSpaceName = kCGColorSpaceSRGB;
    SCStream *stream = [[SCStream alloc] initWithFilter:filter configuration:config delegate:self];
    NSError *error = nil;
    if (![stream addStreamOutput:self type:SCStreamOutputTypeScreen sampleHandlerQueue:_samples error:&error]) {
        [self end:NO error:error ?: ScrollError()];
        return;
    }
    _stream = stream;
    [stream startCaptureWithCompletionHandler:^(NSError *startError) {
        dispatch_async(dispatch_get_main_queue(), ^{
            if (startError) [self end:NO error:startError];
            else if (self.stopped) [stream stopCaptureWithCompletionHandler:nil];
        });
    }];
}

- (void)stream:(SCStream *)stream didStopWithError:(NSError *)error {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (stream == self->_stream) [self end:NO error:error ?: ScrollError()];
    });
}

- (void)togglePreview:(id)sender {
    if (self.stopped || !_overlay.previewAvailable) return;
    self.previewVisible = !self.previewVisible;
    NSUInteger generation = ++self.previewGeneration;
    [_toolbar setPreviewVisible:self.previewVisible];
    _awaitingPreview = self.previewVisible;
    if (self.previewVisible) {
        // Do not reveal the previous tail, even for the first animation frame.
        dispatch_async(_samples, ^{ [self samplePreview:generation]; });
    } else {
        [_overlay presentPreview:NO];
        [self refreshOverlay];
    }
}

- (void)refreshOverlay {
    if (_ready) {
        [_overlay showResult:_displayedResult height:_displayedHeight formatted:[_formatter stringFromNumber:@(_displayedHeight)]
                   capacity:_overlay.map.capacity];
    }
}

- (void)displayPreview:(NSImage *)thumbnail generation:(NSUInteger)generation {
    if (self.stopped || !self.previewVisible || generation != self.previewGeneration) return;
    _overlay.map.thumbnail = thumbnail;
    _overlay.map.needsDisplay = YES;
    if (_awaitingPreview) {
        _awaitingPreview = NO;
        [_overlay presentPreview:YES];
        [self refreshOverlay];
    }
}

- (void)samplePreview:(NSUInteger)generation {
    if (self.stopped || !self.previewVisible || generation != self.previewGeneration) return;
    @autoreleasepool {
        CGImageRef image = [_stitcher copyPreviewWithWidth:_previewWidth maxHeight:_previewRows];
        if (!image) return;
        _hasSampledPreview = YES;
        dispatch_async(dispatch_get_main_queue(), ^{
            [self displayPreview:[[NSImage alloc] initWithCGImage:image size:NSZeroSize] generation:generation];
            CGImageRelease(image);
        });
    }
}

// Coalesce bursts, but let reopening sample the latest tail immediately.
- (void)schedulePreview {
    if (!self.previewVisible || !_previewWidth || !_previewRows || _previewScheduled) return;
    _previewScheduled = YES;
    dispatch_time_t when = _hasSampledPreview ? dispatch_time(DISPATCH_TIME_NOW, NSEC_PER_SEC / 8) : DISPATCH_TIME_NOW;
    dispatch_after(when, _samples, ^{
        self->_previewScheduled = NO;
        [self samplePreview:self.previewGeneration];
    });
}

- (void)stream:(SCStream *)stream didOutputSampleBuffer:(CMSampleBufferRef)sample
        ofType:(SCStreamOutputType)type {
    @autoreleasepool {
        if (self.stopped || _atLimit || type != SCStreamOutputTypeScreen || !CMSampleBufferIsValid(sample)) return;
        NSArray *attachments = (__bridge NSArray *)CMSampleBufferGetSampleAttachmentsArray(sample, false);
        NSNumber *status = attachments.firstObject[SCStreamFrameInfoStatus];
        CVPixelBufferRef buffer = CMSampleBufferGetImageBuffer(sample);
        // A valid initial pixel buffer can arrive without frame-status metadata.
        // Ignore explicit idle/blank/suspended events, including during sleep.
        if (status && status.integerValue != SCFrameStatusComplete &&
            status.integerValue != SCFrameStatusStarted) return;
        if (!buffer || CVPixelBufferGetPixelFormatType(buffer) != kCVPixelFormatType_32BGRA ||
            CVPixelBufferLockBaseAddress(buffer, kCVPixelBufferLock_ReadOnly) != kCVReturnSuccess) return;
        SNPScrollResult result = [_stitcher appendBGRA:CVPixelBufferGetBaseAddress(buffer)
            width:CVPixelBufferGetWidth(buffer) height:CVPixelBufferGetHeight(buffer)
            stride:CVPixelBufferGetBytesPerRow(buffer)];
        CVPixelBufferUnlockBaseAddress(buffer, kCVPixelBufferLock_ReadOnly);
        size_t height = _stitcher.height;
        _atLimit = result == SNPScrollLimit;
        if (result == SNPScrollAdded) [self schedulePreview];
        CGFloat capacity = _atLimit ? 1 : (CGFloat)height / MAX(1, _stitcher.maximumHeight);
        dispatch_async(dispatch_get_main_queue(), ^{
            if (self.stopped) return;
            if (result == SNPScrollError) {
                [self end:NO error:ScrollError()];
                return;
            }
            if (self->_ready && self->_displayedHeight == height && self->_displayedResult == result) return;
            self->_ready = YES;
            self->_displayedHeight = height;
            self->_displayedResult = result;
            NSString *message = NSLocalizedString(@"Stitching", nil);
            if (result == SNPScrollLost) message = NSLocalizedString(@"Return to last match", nil);
            if (result == SNPScrollLimit) {
                message = NSLocalizedString(@"Length limit reached", nil);
                [self->_stream stopCaptureWithCompletionHandler:nil];
                self->_stream = nil;
            }
            NSString *formatted = [self->_formatter stringFromNumber:@(height)];
            [self->_toolbar showStatus:message height:formatted warning:result == SNPScrollLost || result == SNPScrollLimit];
            [self->_overlay showResult:result height:height formatted:formatted capacity:capacity];
        });
    }
}

- (void)annotate:(id)sender {
    (void)sender;
    if (_ready) [self endWithFinish:YES annotate:YES error:nil];
}

- (void)confirm:(id)sender {
    (void)sender;
    if (_ready) [self endWithFinish:YES annotate:NO error:nil];
}

- (void)cancel:(id)sender {
    (void)sender;
    [self endWithFinish:NO annotate:NO error:nil];
}

- (void)end:(BOOL)finish error:(NSError *)error {
    [self endWithFinish:finish annotate:NO error:error];
}

- (void)endWithFinish:(BOOL)finish annotate:(BOOL)annotate error:(NSError *)error {
    if (self.stopped) return;
    self.stopped = YES;
    if (_accessibilityObserver) {
        [NSWorkspace.sharedWorkspace.notificationCenter removeObserver:_accessibilityObserver];
        _accessibilityObserver = nil;
    }
    void (^completion)(CGImageRef, BOOL, NSError *) = self.completion;
    self.completion = nil;
    [_stream stopCaptureWithCompletionHandler:nil];
    _stream = nil;
    _controls.ignoresMouseEvents = YES;
    void (^dismiss)(void) = ^{
        [self->_controls orderOut:nil];
        [self->_border orderOut:nil];
        for (SNPScrollPanel *shade in self->_otherShades) [shade orderOut:nil];
        activeScroll = nil;
        [self completeCapture:finish annotate:annotate error:error completion:completion];
    };
    // Transitioning directly into the long-screenshot editor keeps the screen shaded without fade flicker.
    if (annotate || !_overlay.map.thumbnail || _overlay.strip.hidden || error) {
        dismiss();
        return;
    }
    // Fade the passive panel as a unit so the preview and its shadow leave together.
    [NSAnimationContext runAnimationGroup:^(NSAnimationContext *context) {
        SNPConfigurePanelFade(context, NO, NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion);
        [self->_overlay animatePreviewTransform:NO context:context];
        self->_controls.animator.alphaValue = 0;
        self->_border.animator.alphaValue = 0;
        for (SNPScrollPanel *shade in self->_otherShades) shade.animator.alphaValue = 0;
    } completionHandler:dismiss];
}

- (void)completeCapture:(BOOL)finish annotate:(BOOL)annotate error:(NSError *)error
             completion:(void (^)(CGImageRef, BOOL, NSError *))completion {
    if (!completion) return;
    if (finish) {
        // Finish behind any in-flight frame without blocking the AppKit event loop.
        dispatch_async(_samples, ^{
            CGImageRef image = [self->_stitcher takeImage];
            dispatch_async(dispatch_get_main_queue(), ^{
                completion(image, annotate && image != NULL, image ? nil : ScrollError());
                if (image) CGImageRelease(image);
            });
        });
    } else {
        completion(NULL, NO, error);
    }
}
#ifdef SNP_ENABLE_TEST_SUPPORT
- (BOOL)testReopeningPreview:(SNPScrollOverlay *)overlay {
    _overlay = overlay;
    _samples = dispatch_queue_create("SnipTick.TestPreview", DISPATCH_QUEUE_SERIAL);
    self.previewVisible = YES;
    NSImage *original = overlay.map.thumbnail;
    [self togglePreview:nil];
    [self togglePreview:nil];
    NSUInteger previous = self.previewGeneration;
    [self togglePreview:nil];
    [self togglePreview:nil];
    // Inject completions in reverse order, without starting ScreenCaptureKit.
    NSImage *stale = [[NSImage alloc] initWithSize:NSMakeSize(20, 30)];
    NSImage *latest = [[NSImage alloc] initWithSize:NSMakeSize(20, 40)];
    [self displayPreview:stale generation:previous];
    if (overlay.map.thumbnail != original || overlay.strip.alphaValue != 0) return NO;
    [self displayPreview:latest generation:self.previewGeneration];
    [self displayPreview:stale generation:previous];
    return overlay.map.thumbnail == latest && !overlay.strip.hidden && overlay.strip.alphaValue == 1;
}
- (BOOL)testCompletionRouting {
    _samples = dispatch_queue_create("SnipTick.TestCompletion", DISPATCH_QUEUE_SERIAL);
    _stitcher = [SNPScrollStitcher new];
    uint32_t pixels[64][64];
    for (int y = 0; y < 64; y++) {
        for (int x = 0; x < 64; x++) pixels[y][x] = 0xff224466u;
    }
    if ([_stitcher appendBGRA:(const uint8_t *)pixels width:64 height:64 stride:256] != SNPScrollAdded) return NO;
    _ready = YES;

    __block BOOL called = NO;
    __block BOOL gotAnnotate = NO;
    __block size_t gotH = 0;
    self.completion = ^(CGImageRef img, BOOL annotate, NSError *err) {
        (void)err;
        called = YES;
        gotAnnotate = annotate;
        gotH = img ? CGImageGetHeight(img) : 0;
    };
    [self annotate:nil];
    NSDate *deadline = [NSDate dateWithTimeIntervalSinceNow:1.0];
    while (!called && [deadline timeIntervalSinceNow] > 0) {
        [NSRunLoop.mainRunLoop runMode:NSDefaultRunLoopMode beforeDate:[NSDate dateWithTimeIntervalSinceNow:0.01]];
    }
    if (!called || !gotAnnotate || gotH != 64) return NO;

    SNPScrollSession *direct = [SNPScrollSession new];
    direct->_samples = dispatch_queue_create("SnipTick.TestCompletionDirect", DISPATCH_QUEUE_SERIAL);
    direct->_stitcher = [SNPScrollStitcher new];
    if ([direct->_stitcher appendBGRA:(const uint8_t *)pixels width:64 height:64 stride:256] != SNPScrollAdded) return NO;
    direct->_ready = YES;
    called = NO;
    gotAnnotate = YES;
    gotH = 0;
    direct.completion = ^(CGImageRef img, BOOL annotate, NSError *err) {
        (void)err;
        called = YES;
        gotAnnotate = annotate;
        gotH = img ? CGImageGetHeight(img) : 0;
    };
    [direct confirm:nil];
    deadline = [NSDate dateWithTimeIntervalSinceNow:1.0];
    while (!called && [deadline timeIntervalSinceNow] > 0) {
        [NSRunLoop.mainRunLoop runMode:NSDefaultRunLoopMode beforeDate:[NSDate dateWithTimeIntervalSinceNow:0.01]];
    }
    return called && !gotAnnotate && gotH == 64;
}
#endif

@end

void SNPBeginScrollCapture(NSScreen *screen, CGRect region, CGSize pixels,
                           void (^completion)(CGImageRef, BOOL, NSError *)) {
    activeScroll = [SNPScrollSession new];
    activeScroll.completion = completion;
    [activeScroll startOnScreen:screen region:region pixels:pixels];
}

void SNPCancelScrollCapture(void) {
    [activeScroll cancel:nil];
}

#ifdef SNP_ENABLE_TEST_SUPPORT
int SNPTestScrollPresentation(void) {
    NSRect screen = NSMakeRect(0, 0, 900, 600);
    NSRect region = NSMakeRect(100, 60, 480, 360);
    SNPScrollToolbar *bar = [[SNPScrollToolbar alloc] initWithFrame:NSZeroRect];
    [bar setFrameSize:bar.fittingSize];
    [bar showStatus:@"Stitching" height:@"1,234" warning:NO];
    [bar layoutSubtreeIfNeeded];
    if (NSWidth(bar.frame) != 419 || NSHeight(bar.frame) != 38) return 11;
    // Interactive toolbar view must remain transparent (no backdrop/border/shadow in the tight panel).
    if (bar.layer.shadowOpacity != 0 || bar.layer.borderWidth != 0 || bar.layer.backgroundColor != NULL) return 13;
    for (NSView *sub in bar.subviews) {
        if ([sub isKindOfClass:[NSVisualEffectView class]]) return 14;
    }
    SNPMarkupFloatingSurfaceView *backdrop = bar.surfaceBackdropView;
    SNPMarkupFloatingSurfaceView *sharedSurface = [[SNPMarkupFloatingSurfaceView alloc] initWithFrame:bar.frame];
    for (NSAppearanceName name in @[NSAppearanceNameAqua, NSAppearanceNameDarkAqua]) {
        bar.appearance = [NSAppearance appearanceNamed:name];
        [bar refreshAppearance];
        [bar layoutSubtreeIfNeeded];
        sharedSurface.appearance = bar.appearance;
        [sharedSurface refreshAppearance];
        [sharedSurface layoutSubtreeIfNeeded];
        if (!NSEqualSizes(backdrop.frame.size, bar.frame.size) ||
            backdrop.surfaceView.layer.borderWidth != sharedSurface.surfaceView.layer.borderWidth ||
            !CGColorEqualToColor(backdrop.surfaceView.layer.borderColor, sharedSurface.surfaceView.layer.borderColor) ||
            backdrop.surfaceView.layer.cornerRadius != sharedSurface.surfaceView.layer.cornerRadius ||
            backdrop.layer.masksToBounds ||
            backdrop.layer.shadowOpacity != sharedSurface.layer.shadowOpacity ||
            backdrop.layer.shadowRadius != sharedSurface.layer.shadowRadius ||
            !CGSizeEqualToSize(backdrop.layer.shadowOffset, sharedSurface.layer.shadowOffset) ||
            !backdrop.layer.shadowPath) return 13;
    }
    for (NSButton *button in @[bar.previewButton, bar.cancelButton, bar.confirmButton]) {
        if (!NSEqualSizes(button.frame.size, NSMakeSize(30, 30)) ||
            NSMidY([button convertRect:button.bounds toView:bar]) != 19 ||
            !button.toolTip.length || !button.accessibilityLabel.length) return 12;
    }
    if (NSHeight(bar.annotateButton.frame) != 30 ||
        NSWidth(bar.annotateButton.frame) < 44 ||
        NSMidY([bar.annotateButton convertRect:bar.annotateButton.bounds toView:bar]) != 19 ||
        !bar.annotateButton.toolTip.length || !bar.annotateButton.accessibilityLabel.length) return 24;
    if (![bar.cancelButton.keyEquivalent isEqualToString:@"\e"] ||
        ![bar.confirmButton.keyEquivalent isEqualToString:@"\r"]) return 15;
    [bar setPreviewVisible:YES];
    if (bar.previewButton.state != NSControlStateValueOn) return 16;
    [bar setPreviewVisible:NO];
    if (bar.previewButton.state != NSControlStateValueOff) return 16;
    // Verify Chinese and English statuses keep paired status+height with no truncation or button drift.
    CGFloat baselinePreviewX = -1, baselineDivX = -1, baselineAnnotateX = -1;
    for (NSArray *item in @[@[@"Preparing Screenshot\u2026", @"", @NO],
                            @[@"Stitching", @"950", @NO],
                            @[@"Return to last match", @"1,110", @YES],
                            @[@"Length limit reached", @"16,383", @YES],
                            @[@"正在准备截图\u2026", @"", @NO],
                            @[@"正在拼接", @"950", @NO],
                            @[@"请滚回上次衔接处", @"1,110", @YES],
                            @[@"已达到长度上限", @"16,383", @YES]]) {
        NSString *st = item[0];
        NSString *ht = ((NSString *)item[1]).length ? item[1] : nil;
        [bar showStatus:st height:ht warning:[item[2] boolValue]];
        [bar layoutSubtreeIfNeeded];
        if (bar.confirmButton.enabled != (ht != nil)) return 20;
        if (bar.annotateButton.enabled != (ht != nil)) return 25;
        NSRect indRect = [bar.indicatorView convertRect:bar.indicatorView.bounds toView:bar];
        NSRect labelRect = [bar.statusLabel convertRect:bar.statusLabel.bounds toView:bar];
        NSRect previewRect = [bar.previewButton convertRect:bar.previewButton.bounds toView:bar];
        NSRect divRect = [bar.dividerView convertRect:bar.dividerView.bounds toView:bar];
        NSRect annotateRect = [bar.annotateButton convertRect:bar.annotateButton.bounds toView:bar];
        NSRect cancelRect = [bar.cancelButton convertRect:bar.cancelButton.bounds toView:bar];
        NSRect confirmRect = [bar.confirmButton convertRect:bar.confirmButton.bounds toView:bar];
        if (NSMidY(indRect) != 19 || fabs(NSMidY(labelRect) - 19) > 1.0 || NSMidY(divRect) != 19) return 21;
        if (NSMinX(labelRect) - NSMaxX(indRect) > 5.0 ||
            ceil(bar.statusLabel.cell.cellSize.width) > NSWidth(labelRect) + 0.5 ||
            NSMaxX(labelRect) + 4.5 > NSMinX(previewRect)) return 22;
        if (NSMaxX(previewRect) >= NSMinX(divRect) ||
            NSMaxX(divRect) >= NSMinX(annotateRect) ||
            NSMaxX(annotateRect) >= NSMinX(cancelRect) ||
            NSMaxX(cancelRect) >= NSMinX(confirmRect)) return 23;
        if (baselinePreviewX < 0) {
            baselinePreviewX = NSMinX(previewRect);
            baselineDivX = NSMinX(divRect);
            baselineAnnotateX = NSMinX(annotateRect);
        } else if (NSMinX(previewRect) != baselinePreviewX ||
                   NSMinX(divRect) != baselineDivX ||
                   NSMinX(annotateRect) != baselineAnnotateX) {
            return 23;
        }
    }
    NSRect controls = NSMakeRect(NSMaxX(region) - NSWidth(bar.frame), 428, NSWidth(bar.frame), NSHeight(bar.frame));
    NSRect toolbarScreen = NSMakeRect(NSMinX(controls), NSHeight(screen) - NSMaxY(controls),
                                      NSWidth(controls), NSHeight(controls));
    SNPScrollPanel *panel = ScrollPanel(toolbarScreen, nil);
    if (panel.hasShadow || panel.opaque || !NSEqualRects(panel.frame, toolbarScreen)) return 17;

    BOOL inside = NO;
    NSRect strip = PreviewFrame(region, screen, controls, &inside);
    if (inside || NSMinX(strip) <= NSMaxX(region) || NSWidth(strip) != PreviewTargetPaperWidth + PreviewGutter) return 1;
    NSRect right = NSMakeRect(400, 60, 480, 360);
    strip = PreviewFrame(right, screen, controls, &inside);
    if (inside || NSMaxX(strip) >= NSMinX(right) || NSWidth(strip) != PreviewTargetPaperWidth + PreviewGutter) return 2;
    NSRect tight = NSMakeRect(100, 60, 620, 360);
    strip = PreviewFrame(tight, screen, controls, &inside);
    if (inside || NSMinX(strip) <= NSMaxX(tight) || NSWidth(strip) != 166) return 18;
    NSRect internalControls = NSMakeRect(884 - NSWidth(bar.frame), 544, NSWidth(bar.frame), NSHeight(bar.frame));
    strip = PreviewFrame(screen, screen, internalControls, &inside);
    if (!inside || NSIsEmptyRect(strip) || NSWidth(strip) != PreviewTargetPaperWidth + PreviewGutter ||
        NSIntersectsRect(strip, internalControls)) return 3;

    CGSize retinaPixels = ScrollPreviewPixelSize(PreviewTargetPaperWidth, 360, 2.0);
    CGSize narrowedPixels = ScrollPreviewPixelSize(149, 360, 1.0);
    if (retinaPixels.width != 368 || retinaPixels.height != 720 ||
        narrowedPixels.width != 298 || narrowedPixels.height != 720) return 19;

    SNPScrollStitcher *stitcher = [SNPScrollStitcher new];
    uint32_t pixels[96][64];
    for (int y = 0; y < 96; y++) {
        for (int x = 0; x < 64; x++) pixels[y][x] = 0xff000000u | (y << 16) | (x << 8) | y;
    }
    for (int start = 0; start <= 32; start += 32) {
        if ([stitcher appendBGRA:(const uint8_t *)pixels[start] width:64 height:64 stride:256] != SNPScrollAdded) return 4;
    }
    CGImageRef preview = [stitcher copyPreviewWithWidth:64 maxHeight:40];
    CGImageRef full = [stitcher takeImage];
    BOOL correct = preview && CGImageGetWidth(preview) == 64 && CGImageGetHeight(preview) == 40 &&
        full && CGImageGetHeight(full) == 96;
    CGImageRelease(full);
    if (correct) {
        NSData *data = CFBridgingRelease(CGDataProviderCopyData(CGImageGetDataProvider(preview)));
        const uint8_t *bytes = data.bytes;
        correct = bytes[0] == 56 && bytes[39 * CGImageGetBytesPerRow(preview)] == 95;
    }
    CGImageRelease(preview);
    if (!correct) return 5;

    SNPScrollOverlay *overlay = [[SNPScrollOverlay alloc] initWithFrame:screen region:region
        visible:screen controls:controls pixels:region.size];
    // Render the overlay alone to verify that neither live pixels nor corners are double-shaded.
    NSBitmapImageRep *bitmap = [overlay bitmapImageRepForCachingDisplayInRect:screen];
    [overlay cacheDisplayInRect:screen toBitmapImageRep:bitmap];
    if (!bitmap || [[bitmap colorAtX:bitmap.pixelsWide / 3 y:bitmap.pixelsHigh / 2] alphaComponent] != 0) return 40;
    NSInteger w = bitmap.pixelsWide, h = bitmap.pixelsHigh;
    NSPoint samples[] = {{5, 5}, {w/2, 5}, {5, h/2}, {w-5, h/2}, {w/2, h-5}};
    for (NSUInteger i = 0; i < sizeof(samples)/sizeof(samples[0]); i++) {
        NSPoint point = samples[i];
        CGFloat alpha = [[bitmap colorAtX:point.x y:point.y] alphaComponent];
        if (fabs(alpha - 0.23) > 0.005) return 41;
    }
    if (overlay.strip.alphaValue != 0) return 42;
    [overlay presentPreview:NO];
    if (!overlay.strip.hidden) return 43;
    [overlay presentPreview:YES];
    if (overlay.strip.alphaValue != 0) return 44;
    overlay.map.thumbnail = [[NSImage alloc] initWithSize:NSMakeSize(20, 20)];
    [overlay presentPreview:YES];
    [overlay presentPreview:NO];
    [overlay presentPreview:YES];
    if (overlay.strip.hidden || overlay.strip.alphaValue != 1) return 45;
    if (![[SNPScrollSession new] testReopeningPreview:overlay]) return 47;
    if (![[SNPScrollSession new] testCompletionRouting]) return 48;
    [NSAnimationContext beginGrouping];
    NSAnimationContext *motion = NSAnimationContext.currentContext;
    SNPConfigurePanelFade(motion, YES, NO);
    BOOL timing = motion.duration == 0.32;
    SNPConfigurePanelFade(motion, NO, NO);
    timing &= motion.duration == 0.17;
    SNPConfigurePanelFade(motion, YES, YES);
    timing &= motion.duration == 0.12;
    [NSAnimationContext endGrouping];
    if (!timing) return 46;
    if (!overlay.previewAvailable || overlay.strip.hidden ||
        overlay.previewPaperWidth != PreviewTargetPaperWidth ||
        overlay.map.viewportHeight != round(PreviewTargetPaperWidth * NSHeight(region) / NSWidth(region))) return 6;
    [overlay showResult:SNPScrollLost height:560 formatted:@"560" capacity:0.1];
    if (!overlay.map.lost) return 7;
    CGFloat warningHeight = NSHeight(overlay.strip.frame);
    [overlay showResult:SNPScrollAdded height:600 formatted:@"600" capacity:0.12];
    if (overlay.map.lost || NSHeight(overlay.strip.frame) >= warningHeight) return 8;
    if (NSHeight(overlay.strip.frame) != 10 + round(PreviewTargetPaperWidth * 600 / NSWidth(region))) return 9;
    [overlay showResult:SNPScrollAdded height:16383 formatted:@"16,383" capacity:1];
    if (NSHeight(overlay.strip.frame) != overlay.maximumStripHeight) return 10;
    return 0;
}
#endif
