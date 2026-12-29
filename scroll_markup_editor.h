// Included by selection_markup_darwin.m so the long-screenshot markup editor
// reuses native markup tools, style strips, popups, tooltips, and canvas rendering.

@interface SNPScrollMarkupPanel : NSPanel
@end

@implementation SNPScrollMarkupPanel
- (BOOL)canBecomeKeyWindow { return YES; }
- (BOOL)canBecomeMainWindow { return NO; }
@end

@interface SNPScrollMarkupRootView : SNPMarkupRootView
@property (nonatomic, copy) void (^onBackdropClick)(void);
@property (nonatomic, copy) void (^onBackdropRightClick)(void);
@end

@implementation SNPScrollMarkupRootView
- (void)mouseDown:(NSEvent *)event {
    (void)event;
    if (self.onBackdropClick) self.onBackdropClick();
}
- (void)rightMouseDown:(NSEvent *)event {
    (void)event;
    if (self.onBackdropRightClick) self.onBackdropRightClick();
}
@end

typedef struct {
    CGRect sizeBadgeFrame;
    CGRect zoomPillFrame;
    CGRect canvasFrame;
    CGRect minimapFrame;
    CGRect toolbarFrame;
    CGFloat fitScale;
    BOOL minimapAvailable;
} SNPScrollMarkupLayout;

static SNPScrollMarkupLayout SNPComputeScrollMarkupLayout(CGRect screenBounds,
                                                          CGRect visibleFlipped,
                                                          CGSize baseSize,
                                                          CGSize badgeSize,
                                                          CGSize zoomPillSize,
                                                          CGSize toolbarSize) {
    SNPScrollMarkupLayout layout;
    memset(&layout, 0, sizeof(layout));

    CGRect visible = CGRectIsEmpty(visibleFlipped) ? screenBounds : CGRectIntersection(screenBounds, visibleFlipped);
    if (CGRectIsEmpty(visible)) visible = screenBounds;

    const CGFloat padX = 20.0;
    const CGFloat padTop = 14.0;
    const CGFloat padBottom = 12.0;
    const CGFloat topRowH = MAX(24.0, MAX(ceil(badgeSize.height), ceil(zoomPillSize.height)));
    const CGFloat topRowGap = 8.0;
    const CGFloat toolbarGap = 10.0;
    const CGFloat stripReserve = SNPMarkupStyleStripGap + 32.0;
    const CGFloat minimapGap = 10.0;

    CGFloat availW = MAX(240.0, CGRectGetWidth(visible) - 2.0 * padX);
    CGFloat minimapW = (availW < 640.0) ? 108.0 : 134.0;
    layout.minimapAvailable = (availW >= minimapW + minimapGap + 320.0);
    // Keep the canvas anchored even when the navigation panel fades out.
    CGFloat minimapReserve = layout.minimapAvailable ? (minimapW + minimapGap) : 0.0;

    CGFloat maxCanvasW = MAX(240.0, availW - minimapReserve);
    CGFloat headerMinW = ceil(badgeSize.width) + ceil(zoomPillSize.width) + 12.0;
    CGFloat minCanvasW = MIN(maxCanvasW, MAX(headerMinW, MIN(ceil(toolbarSize.width), maxCanvasW)));

    CGFloat safeBaseW = MAX(1.0, baseSize.width);
    CGFloat safeBaseH = MAX(1.0, baseSize.height);
    CGFloat canvasW = floor(MAX(minCanvasW, MIN(maxCanvasW, ceil(safeBaseW) + 3.0)));
    CGFloat innerW = MAX(1.0, canvasW - 3.0);
    layout.fitScale = MIN(1.0, MAX(0.1, innerW / safeBaseW));

    CGFloat chromeH = (topRowH + topRowGap) + toolbarGap + ceil(toolbarSize.height) + stripReserve;
    CGFloat maxCanvasH = MAX(160.0, CGRectGetHeight(visible) - padTop - padBottom - chromeH);
    CGFloat idealCanvasH = ceil(safeBaseH * layout.fitScale) + 3.0;
    CGFloat canvasH = floor(MAX(MIN(maxCanvasH, 220.0), MIN(maxCanvasH, idealCanvasH)));

    CGFloat totalMiddleW = canvasW + minimapReserve;
    CGFloat totalStackH = chromeH + canvasH;
    CGFloat originX = round(CGRectGetMinX(visible) + MAX(padX, (CGRectGetWidth(visible) - totalMiddleW) * 0.5));
    CGFloat originY = round(CGRectGetMinY(visible) + MAX(padTop, (CGRectGetHeight(visible) - totalStackH) * 0.5));

    CGFloat canvasY = originY + topRowH + topRowGap;
    layout.canvasFrame = CGRectMake(originX, canvasY, canvasW, canvasH);

    CGFloat badgeW = ceil(badgeSize.width);
    CGFloat badgeH = ceil(badgeSize.height);
    layout.sizeBadgeFrame = CGRectMake(originX,
                                       round(originY + (topRowH - badgeH) * 0.5),
                                       badgeW,
                                       badgeH);

    CGFloat zoomW = ceil(zoomPillSize.width);
    CGFloat zoomH = ceil(zoomPillSize.height);
    layout.zoomPillFrame = CGRectMake(round(CGRectGetMaxX(layout.canvasFrame) - zoomW),
                                      round(originY + (topRowH - zoomH) * 0.5),
                                      zoomW,
                                      zoomH);

    if (layout.minimapAvailable) {
        layout.minimapFrame = CGRectMake(round(CGRectGetMaxX(layout.canvasFrame) + minimapGap),
                                         canvasY,
                                         minimapW,
                                         canvasH);
    } else {
        layout.minimapFrame = CGRectZero;
    }

    CGFloat tbW = ceil(toolbarSize.width);
    CGFloat tbH = ceil(toolbarSize.height);
    CGFloat minTbX = CGRectGetMinX(visible) + SNPMarkupScreenMargin;
    CGFloat maxTbX = MAX(minTbX, CGRectGetMaxX(visible) - SNPMarkupScreenMargin - tbW);
    CGFloat centeredTbX = round(originX + (totalMiddleW - tbW) * 0.5);
    layout.toolbarFrame = CGRectMake(MAX(minTbX, MIN(maxTbX, centeredTbX)),
                                     round(CGRectGetMaxY(layout.canvasFrame) + toolbarGap),
                                     tbW,
                                     tbH);
    return layout;
}

static CGImageRef SNPCreateScrollMinimapThumbnail(CGImageRef source,
                                                  CGFloat paperWidthPoints,
                                                  CGFloat backingScale) CF_RETURNS_RETAINED {
    if (!source) return NULL;
    size_t srcW = CGImageGetWidth(source);
    size_t srcH = CGImageGetHeight(source);
    if (srcW == 0 || srcH == 0) return NULL;

    CGFloat scale = MAX(2.0, backingScale);
    size_t maxW = (size_t)MAX(96.0, ceil(MAX(64.0, paperWidthPoints) * scale));
    const size_t maxH = 1600;

    double ratioW = (double)MIN(srcW, maxW) / (double)srcW;
    double ratioH = (double)MIN(srcH, maxH) / (double)srcH;
    double ratio = MIN(ratioW, ratioH);
    size_t dstW = MAX((size_t)1, (size_t)llround((double)srcW * ratio));
    size_t dstH = MAX((size_t)1, (size_t)llround((double)srcH * ratio));

    CGColorSpaceRef sRGB = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    if (!sRGB) return NULL;
    CGContextRef ctx = CGBitmapContextCreate(NULL, dstW, dstH, 8, dstW * 4, sRGB,
        (CGBitmapInfo)(kCGImageAlphaPremultipliedFirst | kCGBitmapByteOrder32Little));
    CGColorSpaceRelease(sRGB);
    if (!ctx) return NULL;

    CGContextSetBlendMode(ctx, kCGBlendModeCopy);
    CGContextSetInterpolationQuality(ctx, kCGInterpolationMedium);
    CGContextDrawImage(ctx, CGRectMake(0.0, 0.0, (CGFloat)dstW, (CGFloat)dstH), source);
    CGImageRef thumb = CGBitmapContextCreateImage(ctx);
    CGContextRelease(ctx);
    return thumb;
}

@interface SNPScrollZoomButton : SNPMarkupIconButton
@property (nonatomic, copy) NSString *labelText;
@property (nonatomic) BOOL secondaryInk;
@property (nonatomic) CGFloat preferredWidth;
@end

@implementation SNPScrollZoomButton

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    _preferredWidth = 22.0;
    self.buttonRole = SNPMarkupButtonRoleNeutral;
    self.colorOnlySelection = YES;
    return self;
}

- (NSSize)intrinsicContentSize {
    return NSMakeSize(_preferredWidth, 20.0);
}

- (void)setLabelText:(NSString *)labelText {
    NSString *next = [labelText copy] ?: @"";
    if ([_labelText isEqualToString:next]) return;
    _labelText = next;
    self.needsDisplay = YES;
}

- (void)setPreferredWidth:(CGFloat)preferredWidth {
    if (fabs(_preferredWidth - preferredWidth) < 0.01) return;
    _preferredWidth = preferredWidth;
    [self invalidateIntrinsicContentSize];
}

- (void)drawRect:(NSRect)dirtyRect {
    [super drawRect:dirtyRect];
    if (_labelText.length == 0) return;

    NSAppearance *appearance = self.effectiveAppearance;
    BOOL dark = SNPMarkupIsDarkAppearance(appearance);
    BOOL enabled = self.enabled;
    BOOL hovered = enabled && self.isHovered;
    BOOL pressed = enabled && self.isHighlighted;
    NSColor *ink = nil;
    SNPMarkupResolveControlVisuals(appearance,
                                   SNPMarkupButtonRoleNeutral,
                                   NO,
                                   enabled,
                                   hovered,
                                   pressed,
                                   NULL,
                                   NULL,
                                   NULL,
                                   &ink);
    if (enabled && _secondaryInk && !hovered && !pressed) {
        ink = dark ? [NSColor colorWithWhite:1.0 alpha:0.62] : [NSColor colorWithWhite:0.0 alpha:0.56];
    }
    if (!ink) {
        ink = NSColor.labelColor;
    }

    NSFont *font = [NSFont monospacedDigitSystemFontOfSize:11.0 weight:NSFontWeightMedium];
    NSDictionary *attrs = @{
        NSFontAttributeName: font,
        NSForegroundColorAttributeName: ink,
    };
    NSSize textSize = [_labelText sizeWithAttributes:attrs];
    NSRect rect = NSMakeRect(floor((NSWidth(self.bounds) - ceil(textSize.width)) * 0.5),
                             floor((NSHeight(self.bounds) - ceil(textSize.height)) * 0.5),
                             ceil(textSize.width) + 1.0,
                             ceil(textSize.height));
    [_labelText drawInRect:rect withAttributes:attrs];
}
@end

@interface SNPScrollZoomPillView : SNPMarkupFloatingSurfaceView
@property (nonatomic, readonly) SNPScrollZoomButton *zoomOutButton;
@property (nonatomic, readonly) SNPScrollZoomButton *zoomResetButton;
@property (nonatomic, readonly) SNPScrollZoomButton *zoomInButton;
@property (nonatomic, copy) void (^onHoverChange)(SNPMarkupIconButton *button, BOOL hovering);
- (void)updateForZoom:(CGFloat)zoom fitScale:(CGFloat)fitScale minZoom:(CGFloat)minZoom maxZoom:(CGFloat)maxZoom;
@end

@implementation SNPScrollZoomPillView {
    NSStackView *_stack;
}

- (CGFloat)surfaceCornerRadius { return 7.0; }

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    [self setAccessibilityElement:NO];
    [self setAccessibilityRole:NSAccessibilityGroupRole];
    [self setAccessibilityLabel:SNPMarkupLocalized(@"Zoom Mode")];

    _zoomOutButton = [self makeZoomButtonWithText:@"−" width:22.0 hint:SNPMarkupLocalized(@"Zoom Out")];
    _zoomResetButton = [self makeZoomButtonWithText:SNPMarkupLocalized(@"Fit") width:44.0 hint:SNPMarkupLocalized(@"Fit to Width")];
    _zoomResetButton.secondaryInk = YES;
    _zoomInButton = [self makeZoomButtonWithText:@"+" width:22.0 hint:SNPMarkupLocalized(@"Zoom In")];

    _stack = [NSStackView stackViewWithViews:@[_zoomOutButton, _zoomResetButton, _zoomInButton]];
    _stack.translatesAutoresizingMaskIntoConstraints = NO;
    _stack.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    _stack.alignment = NSLayoutAttributeCenterY;
    _stack.spacing = 1.0;
    _stack.edgeInsets = NSEdgeInsetsMake(0.0, 3.0, 0.0, 3.0);
    [self.surfaceView addSubview:_stack];

    [NSLayoutConstraint activateConstraints:@[
        [_stack.leadingAnchor constraintEqualToAnchor:self.surfaceView.leadingAnchor],
        [_stack.trailingAnchor constraintEqualToAnchor:self.surfaceView.trailingAnchor],
        [_stack.topAnchor constraintEqualToAnchor:self.surfaceView.topAnchor constant:2.0],
        [_stack.bottomAnchor constraintEqualToAnchor:self.surfaceView.bottomAnchor constant:-2.0],
    ]];
    [self refreshAppearance];
    return self;
}

- (SNPScrollZoomButton *)makeZoomButtonWithText:(NSString *)text width:(CGFloat)width hint:(NSString *)hint {
    SNPScrollZoomButton *button = [[SNPScrollZoomButton alloc] initWithFrame:NSZeroRect];
    button.translatesAutoresizingMaskIntoConstraints = NO;
    button.labelText = text;
    button.preferredWidth = width;
    button.hint = hint;
    button.accessibilityLabel = hint;
    [button.heightAnchor constraintEqualToConstant:20.0].active = YES;
    __weak typeof(self) weakSelf = self;
    button.onHoverChange = ^(SNPMarkupIconButton *hovered, BOOL hovering) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (strongSelf && strongSelf.onHoverChange) strongSelf.onHoverChange(hovered, hovering);
    };
    return button;
}

- (void)updateForZoom:(CGFloat)zoom fitScale:(CGFloat)fitScale minZoom:(CGFloat)minZoom maxZoom:(CGFloat)maxZoom {
    BOOL atFit = fabs(zoom - fitScale) < 0.015;
    NSString *title = atFit ? SNPMarkupLocalized(@"Fit") : [NSString stringWithFormat:@"%.0f%%", zoom * 100.0];
    _zoomResetButton.labelText = title;
    _zoomResetButton.accessibilityValue = title;
    _zoomOutButton.enabled = zoom > minZoom + 0.005;
    _zoomInButton.enabled = zoom < maxZoom - 0.005;
    NSFont *font = [NSFont monospacedDigitSystemFontOfSize:11.0 weight:NSFontWeightMedium];
    NSSize sz = [title sizeWithAttributes:@{NSFontAttributeName: font}];
    _zoomResetButton.preferredWidth = MAX(42.0, ceil(sz.width) + 12.0);
    [self refreshAppearance];
}

- (void)refreshAppearance {
    NSAppearance *appearance = self.effectiveAppearance;
    [appearance performAsCurrentDrawingAppearance:^{
        [self refreshSurfaceAppearance];
        [_zoomOutButton refreshAppearance];
        [_zoomResetButton refreshAppearance];
        [_zoomInButton refreshAppearance];
    }];
}
@end

@interface SNPScrollMarkupClipView : NSClipView
@end

@implementation SNPScrollMarkupClipView
- (BOOL)isFlipped { return YES; }

- (NSRect)constrainBoundsRect:(NSRect)proposedBounds {
    NSRect constrained = [super constrainBoundsRect:proposedBounds];
    NSView *doc = self.documentView;
    if (!doc) return constrained;
    NSRect docFrame = doc.frame;
    if (NSWidth(constrained) > NSWidth(docFrame)) {
        constrained.origin.x = floor((NSWidth(docFrame) - NSWidth(constrained)) * 0.5);
    }
    if (NSHeight(constrained) > NSHeight(docFrame)) {
        constrained.origin.y = floor((NSHeight(docFrame) - NSHeight(constrained)) * 0.5);
    }
    return constrained;
}
@end

@interface SNPScrollCanvasFrameView : NSView
@property (nonatomic, readonly) NSScrollView *scrollView;
@property (nonatomic, readonly) SNPScrollMarkupClipView *clipView;
- (void)refreshAppearance;
- (void)setTopShadowVisible:(BOOL)topVisible bottomShadowVisible:(BOOL)bottomVisible;
@end

@implementation SNPScrollCanvasFrameView {
    CAGradientLayer *_topShadow;
    CAGradientLayer *_bottomShadow;
    BOOL _topShadowVisible;
    BOOL _bottomShadowVisible;
}

- (BOOL)isFlipped { return YES; }

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    self.wantsLayer = YES;
    self.layer.cornerRadius = 2.0;
    self.layer.borderWidth = 1.5;
    self.layer.masksToBounds = NO;

    _scrollView = [[NSScrollView alloc] initWithFrame:NSInsetRect(self.bounds, 1.5, 1.5)];
    _scrollView.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    _scrollView.drawsBackground = YES;
    _scrollView.borderType = NSNoBorder;
    _scrollView.hasVerticalScroller = YES;
    _scrollView.hasHorizontalScroller = YES;
    _scrollView.autohidesScrollers = YES;
    _scrollView.scrollerStyle = NSScrollerStyleOverlay;
    _scrollView.automaticallyAdjustsContentInsets = NO;
    _scrollView.allowsMagnification = YES;
    _scrollView.horizontalScrollElasticity = NSScrollElasticityAutomatic;
    _scrollView.verticalScrollElasticity = NSScrollElasticityAutomatic;
    _scrollView.wantsLayer = YES;
    _scrollView.layer.masksToBounds = YES;

    _clipView = [[SNPScrollMarkupClipView alloc] initWithFrame:_scrollView.contentView.frame];
    _clipView.drawsBackground = NO;
    _clipView.postsBoundsChangedNotifications = YES;
    _scrollView.contentView = _clipView;
    [self addSubview:_scrollView];

    _topShadow = [CAGradientLayer layer];
    _topShadow.opacity = 0.0;
    _topShadow.startPoint = CGPointMake(0.5, 0.0);
    _topShadow.endPoint = CGPointMake(0.5, 1.0);
    _topShadow.zPosition = 20.0;

    _bottomShadow = [CAGradientLayer layer];
    _bottomShadow.opacity = 0.0;
    _bottomShadow.startPoint = CGPointMake(0.5, 1.0);
    _bottomShadow.endPoint = CGPointMake(0.5, 0.0);
    _bottomShadow.zPosition = 20.0;

    [_scrollView.layer addSublayer:_topShadow];
    [_scrollView.layer addSublayer:_bottomShadow];

    [self refreshAppearance];
    return self;
}

- (void)layout {
    [super layout];
    _scrollView.frame = NSInsetRect(self.bounds, 1.5, 1.5);
    NSRect scrollBounds = _scrollView.bounds;
    const CGFloat shadowH = 16.0;
    BOOL flipped = _scrollView.layer.geometryFlipped;
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    CGPathRef shadowPath = CGPathCreateWithRoundedRect(self.bounds, 2.0, 2.0, NULL);
    self.layer.shadowPath = shadowPath;
    CGPathRelease(shadowPath);
    if (flipped) {
        _topShadow.frame = CGRectMake(0.0, 0.0, NSWidth(scrollBounds), shadowH);
        _bottomShadow.frame = CGRectMake(0.0, MAX(0.0, NSHeight(scrollBounds) - shadowH), NSWidth(scrollBounds), shadowH);
        _topShadow.startPoint = CGPointMake(0.5, 0.0);
        _topShadow.endPoint = CGPointMake(0.5, 1.0);
        _bottomShadow.startPoint = CGPointMake(0.5, 1.0);
        _bottomShadow.endPoint = CGPointMake(0.5, 0.0);
    } else {
        _topShadow.frame = CGRectMake(0.0, MAX(0.0, NSHeight(scrollBounds) - shadowH), NSWidth(scrollBounds), shadowH);
        _bottomShadow.frame = CGRectMake(0.0, 0.0, NSWidth(scrollBounds), shadowH);
        _topShadow.startPoint = CGPointMake(0.5, 1.0);
        _topShadow.endPoint = CGPointMake(0.5, 0.0);
        _bottomShadow.startPoint = CGPointMake(0.5, 0.0);
        _bottomShadow.endPoint = CGPointMake(0.5, 1.0);
    }
    [CATransaction commit];
}

- (void)setTopShadowVisible:(BOOL)topVisible bottomShadowVisible:(BOOL)bottomVisible {
    if (_topShadowVisible == topVisible && _bottomShadowVisible == bottomVisible) return;
    _topShadowVisible = topVisible;
    _bottomShadowVisible = bottomVisible;
    [CATransaction begin];
    [CATransaction setAnimationDuration:SNPReducedMotion() ? 0.0 : 0.14];
    _topShadow.opacity = topVisible ? 1.0 : 0.0;
    _bottomShadow.opacity = bottomVisible ? 1.0 : 0.0;
    [CATransaction commit];
}

- (void)refreshAppearance {
    NSAppearance *appearance = self.effectiveAppearance;
    [appearance performAsCurrentDrawingAppearance:^{
        BOOL dark = SNPMarkupIsDarkAppearance(appearance);
        self.layer.borderColor = SNPMarkupFrameAccent(appearance).CGColor;
        self.layer.shadowColor = NSColor.blackColor.CGColor;
        self.layer.shadowOpacity = dark ? 0.44f : 0.24f;
        self.layer.shadowRadius = dark ? 18.0 : 14.0;
        self.layer.shadowOffset = CGSizeMake(0.0, -6.0);
        _scrollView.backgroundColor = dark
            ? SNPMarkupColorFromRGB(0x181A22, 1.0)
            : SNPMarkupColorFromRGB(0xEEF2F7, 1.0);

        NSColor *edgeColor = [NSColor colorWithWhite:0.0 alpha:dark ? 0.28 : 0.12];
        NSColor *clear = [NSColor colorWithWhite:0.0 alpha:0.0];
        _topShadow.colors = @[(__bridge id)edgeColor.CGColor, (__bridge id)clear.CGColor];
        _bottomShadow.colors = @[(__bridge id)edgeColor.CGColor, (__bridge id)clear.CGColor];
    }];
}

- (void)viewDidChangeEffectiveAppearance {
    [super viewDidChangeEffectiveAppearance];
    [self refreshAppearance];
}
@end

@interface SNPScrollMarkupMinimapContentView : NSView
@property (nonatomic) CGImageRef thumbnail;
@property (nonatomic, weak) SNPMarkupCanvasView *canvasView;
@property (nonatomic) CGFloat visibleFraction;
@property (nonatomic) CGFloat scrollRatio;
@property (nonatomic, readonly) BOOL draggingViewport;
@property (nonatomic, copy) void (^onScrollRatioChange)(CGFloat ratio);
@property (nonatomic, copy) void (^onScrollWheelEvent)(NSEvent *event);
- (CGRect)paperRect;
- (CGRect)paperImageRect;
- (CGRect)viewportRect;
@end

@implementation SNPScrollMarkupMinimapContentView {
    BOOL _hoveredPaper;
    BOOL _hoveredViewport;
    CGFloat _dragOffsetY;
    NSTrackingArea *_trackingArea;
}

- (BOOL)isFlipped { return YES; }
- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }

- (void)dealloc {
    if (_thumbnail) {
        CGImageRelease(_thumbnail);
        _thumbnail = NULL;
    }
}

- (void)setThumbnail:(CGImageRef)thumbnail {
    if (_thumbnail == thumbnail) return;
    if (_thumbnail) CGImageRelease(_thumbnail);
    _thumbnail = thumbnail ? CGImageRetain(thumbnail) : NULL;
    self.needsDisplay = YES;
}

- (CGRect)paperRect {
    const CGFloat pad = 5.0;
    const CGFloat railGutter = 12.0; // 5pt gap + 5pt rail + 2pt right inset
    CGFloat w = MAX(1.0, NSWidth(self.bounds) - pad - railGutter - pad);
    CGFloat h = MAX(1.0, NSHeight(self.bounds) - 2.0 * pad);
    return CGRectMake(pad, pad, w, h);
}

- (CGRect)railRect {
    const CGFloat pad = 7.0;
    const CGFloat railW = 5.0;
    return CGRectMake(NSWidth(self.bounds) - 6.0 - railW, pad, railW, MAX(1.0, NSHeight(self.bounds) - 2.0 * pad));
}

- (CGRect)paperImageRect {
    CGRect paper = [self paperRect];
    if (!_thumbnail) return paper;
    CGFloat imgW = (CGFloat)CGImageGetWidth(_thumbnail);
    CGFloat imgH = (CGFloat)CGImageGetHeight(_thumbnail);
    if (!(imgW > 0.0) || !(imgH > 0.0)) return paper;

    CGFloat paperW = CGRectGetWidth(paper);
    CGFloat paperH = CGRectGetHeight(paper);
    CGFloat scaledH = round(paperW * imgH / imgW);
    if (scaledH <= paperH) {
        return CGRectMake(CGRectGetMinX(paper), CGRectGetMinY(paper), paperW, MAX(1.0, scaledH));
    }
    CGFloat scaledW = MAX(24.0, MIN(paperW, round(paperH * imgW / imgH)));
    CGFloat x = CGRectGetMinX(paper) + floor((paperW - scaledW) * 0.5);
    return CGRectMake(x, CGRectGetMinY(paper), scaledW, paperH);
}

- (CGRect)viewportRect {
    CGRect imgRect = [self paperImageRect];
    if (CGRectIsEmpty(imgRect)) return CGRectZero;
    CGFloat frac = MAX(0.0, MIN(1.0, _visibleFraction));
    CGFloat ratio = MAX(0.0, MIN(1.0, _scrollRatio));
    CGFloat vpH = MAX(MIN(CGRectGetHeight(imgRect), 24.0), round(CGRectGetHeight(imgRect) * frac));
    CGFloat travel = MAX(0.0, CGRectGetHeight(imgRect) - vpH);
    CGFloat vpY = CGRectGetMinY(imgRect) + round(ratio * travel);
    return CGRectMake(CGRectGetMinX(imgRect) + 1.0, vpY, MAX(2.0, CGRectGetWidth(imgRect) - 2.0), vpH);
}

- (void)updateTrackingAreas {
    [super updateTrackingAreas];
    if (_trackingArea) [self removeTrackingArea:_trackingArea];
    NSTrackingAreaOptions opts = NSTrackingMouseEnteredAndExited |
                                 NSTrackingMouseMoved |
                                 NSTrackingActiveAlways |
                                 NSTrackingInVisibleRect;
    _trackingArea = [[NSTrackingArea alloc] initWithRect:NSZeroRect options:opts owner:self userInfo:nil];
    [self addTrackingArea:_trackingArea];
}

- (void)updateHoverAtPoint:(NSPoint)pt {
    BOOL inPaper = CGRectContainsPoint([self paperRect], pt);
    BOOL inVP = CGRectContainsPoint([self viewportRect], pt);
    if (_hoveredPaper != inPaper || _hoveredViewport != inVP) {
        _hoveredPaper = inPaper;
        _hoveredViewport = inVP;
        self.needsDisplay = YES;
    }
    if (_draggingViewport) {
        [NSCursor.closedHandCursor set];
    } else if (inVP) {
        [NSCursor.openHandCursor set];
    } else if (inPaper) {
        [NSCursor.pointingHandCursor set];
    } else {
        [NSCursor.arrowCursor set];
    }
}

- (void)mouseEntered:(NSEvent *)event {
    [self updateHoverAtPoint:[self convertPoint:event.locationInWindow fromView:nil]];
}

- (void)mouseMoved:(NSEvent *)event {
    [self updateHoverAtPoint:[self convertPoint:event.locationInWindow fromView:nil]];
}

- (void)mouseExited:(NSEvent *)event {
    (void)event;
    if (_hoveredPaper || _hoveredViewport) {
        _hoveredPaper = NO;
        _hoveredViewport = NO;
        self.needsDisplay = YES;
    }
    if (!_draggingViewport) [NSCursor.arrowCursor set];
}

- (void)scrubToPointY:(CGFloat)y {
    CGRect image = [self paperImageRect];
    CGFloat travel = CGRectGetHeight(image) - CGRectGetHeight([self viewportRect]);
    if (travel <= 0.0) return;
    CGFloat top = y - _dragOffsetY - CGRectGetMinY(image);
    _scrollRatio = MAX(0.0, MIN(1.0, top / travel));
    self.needsDisplay = YES;
    if (self.onScrollRatioChange) self.onScrollRatioChange(_scrollRatio);
}

- (void)mouseDown:(NSEvent *)event {
    NSPoint pt = [self convertPoint:event.locationInWindow fromView:nil];
    CGRect image = [self paperImageRect];
    if (!CGRectContainsPoint(image, pt) || _visibleFraction >= 1.0) return;
    _draggingViewport = YES;
    CGFloat y = pt.y - CGRectGetMinY(image);
    if (!CGRectContainsPoint([self viewportRect], pt)) {
        // Center on the document coordinate, independent of the enlarged drag handle.
        CGFloat fraction = y / CGRectGetHeight(image);
        CGFloat ratio = (fraction - _visibleFraction * 0.5) / (1.0 - _visibleFraction);
        _scrollRatio = MAX(0.0, MIN(1.0, ratio));
        self.needsDisplay = YES;
        if (self.onScrollRatioChange) self.onScrollRatioChange(_scrollRatio);
    }
    CGFloat travel = CGRectGetHeight(image) - CGRectGetHeight([self viewportRect]);
    _dragOffsetY = y - _scrollRatio * travel;
    [NSCursor.closedHandCursor set];
}

- (void)mouseDragged:(NSEvent *)event {
    if (!_draggingViewport) return;
    NSPoint pt = [self convertPoint:event.locationInWindow fromView:nil];
    [self scrubToPointY:pt.y];
    [NSCursor.closedHandCursor set];
}

- (void)mouseUp:(NSEvent *)event {
    if (!_draggingViewport) return;
    _draggingViewport = NO;
    self.needsDisplay = YES;
    [self updateHoverAtPoint:[self convertPoint:event.locationInWindow fromView:nil]];
}

- (void)scrollWheel:(NSEvent *)event {
    if (self.onScrollWheelEvent) {
        self.onScrollWheelEvent(event);
    } else {
        [super scrollWheel:event];
    }
}

- (void)drawRect:(NSRect)dirtyRect {
    (void)dirtyRect;
    CGContextRef ctx = NSGraphicsContext.currentContext.CGContext;
    if (!ctx) return;

    NSAppearance *appearance = self.effectiveAppearance;
    BOOL dark = SNPMarkupIsDarkAppearance(appearance);
    NSColor *accent = SNPMarkupFrameAccent(appearance);

    // 1. Paper surface with full-document proportional thumbnail and live annotations.
    CGRect paper = [self paperRect];
    [NSGraphicsContext saveGraphicsState];
    NSBezierPath *paperClip = [NSBezierPath bezierPathWithRoundedRect:paper xRadius:5.0 yRadius:5.0];
    [paperClip addClip];
    [(dark ? SNPMarkupColorFromRGB(0x1C1E26, 1.0) : NSColor.whiteColor) setFill];
    NSRectFill(paper);

    CGRect imgRect = [self paperImageRect];
    if (_thumbnail && !CGRectIsEmpty(imgRect)) {
        CGContextSaveGState(ctx);
        CGContextTranslateCTM(ctx, 0.0, CGRectGetMinY(imgRect) + CGRectGetMaxY(imgRect));
        CGContextScaleCTM(ctx, 1.0, -1.0);
        CGContextSetInterpolationQuality(ctx, kCGInterpolationHigh);
        CGContextDrawImage(ctx, imgRect, _thumbnail);
        CGContextRestoreGState(ctx);
    }

    if (_canvasView && !CGRectIsEmpty(imgRect)) {
        [_canvasView drawMinimapAnnotationsInContext:ctx rect:imgRect];
    }

    // 2. Draggable viewport bracket.
    CGRect vp = [self viewportRect];
    if (!CGRectIsEmpty(vp)) {
        CGRect strokeVP = CGRectInset(vp, 0.75, 0.75);
        NSBezierPath *bracket = [NSBezierPath bezierPathWithRoundedRect:strokeVP xRadius:3.5 yRadius:3.5];
        CGFloat fillAlpha = _draggingViewport ? (dark ? 0.24 : 0.22)
            : (_hoveredViewport ? (dark ? 0.19 : 0.15) : (dark ? 0.14 : 0.10));
        [[accent colorWithAlphaComponent:fillAlpha] setFill];
        [bracket fill];

        NSBezierPath *halo = [NSBezierPath bezierPathWithRoundedRect:CGRectInset(strokeVP, -0.75, -0.75) xRadius:4.0 yRadius:4.0];
        [(dark ? [NSColor colorWithWhite:0.0 alpha:0.35] : [NSColor colorWithWhite:1.0 alpha:0.55]) setStroke];
        halo.lineWidth = 1.0;
        [halo stroke];

        [accent setStroke];
        bracket.lineWidth = 1.5;
        [bracket stroke];
    }
    [NSGraphicsContext restoreGraphicsState];

    NSBezierPath *paperOutline = [NSBezierPath bezierPathWithRoundedRect:CGRectInset(paper, 0.25, 0.25) xRadius:5.0 yRadius:5.0];
    [(dark ? [NSColor colorWithWhite:1.0 alpha:0.12] : [NSColor colorWithWhite:0.0 alpha:0.10]) setStroke];
    paperOutline.lineWidth = 0.5;
    [paperOutline stroke];

    // 3. Slim right-side progress rail (no annotation ticks or count footer).
    CGRect rail = [self railRect];
    [(dark ? [NSColor colorWithWhite:1.0 alpha:0.14] : [NSColor colorWithWhite:0.0 alpha:0.10]) setFill];
    [[NSBezierPath bezierPathWithRoundedRect:rail xRadius:2.5 yRadius:2.5] fill];

    CGFloat frac = MAX(0.0, MIN(1.0, _visibleFraction));
    CGFloat ratio = MAX(0.0, MIN(1.0, _scrollRatio));
    CGFloat thumbH = MAX(MIN(CGRectGetHeight(rail), 20.0), round(CGRectGetHeight(rail) * frac));
    CGFloat thumbY = CGRectGetMinY(rail) + round(ratio * MAX(0.0, CGRectGetHeight(rail) - thumbH));
    CGRect thumb = CGRectMake(CGRectGetMinX(rail) + 1.0, thumbY, MAX(2.0, CGRectGetWidth(rail) - 2.0), thumbH);
    [[accent colorWithAlphaComponent:0.78] setFill];
    [[NSBezierPath bezierPathWithRoundedRect:thumb xRadius:1.5 yRadius:1.5] fill];
}
@end

@interface SNPScrollMarkupMinimapView : SNPMarkupFloatingSurfaceView
@property (nonatomic, readonly) SNPScrollMarkupMinimapContentView *content;
@end

@implementation SNPScrollMarkupMinimapView

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    [self setAccessibilityElement:NO];
    [self setAccessibilityRole:NSAccessibilityGroupRole];
    [self setAccessibilityLabel:SNPMarkupLocalized(@"Long Screenshot Navigator")];

    _content = [[SNPScrollMarkupMinimapContentView alloc] initWithFrame:self.surfaceView.bounds];
    _content.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    [self.surfaceView addSubview:_content];
    [self refreshAppearance];
    return self;
}

- (void)refreshAppearance {
    [super refreshAppearance];
    _content.needsDisplay = YES;
}
@end

@interface SNPScrollMarkupController : NSObject <SNPMarkupCanvasHost>
- (instancetype)initWithScreen:(NSScreen *)screen
                         image:(CGImageRef)image
                 displayRegion:(CGRect)displayRegion
                    completion:(SNPMarkupCompletion)completion;
- (void)show;
- (void)confirm;
- (void)cancel;
- (void)receiveRedactionResultsForSession:(uint64_t)sessionID
                                   source:(SNPRedactionScanSource)source
                                    rects:(NSArray<NSValue *> *)rects
                                   failed:(BOOL)failed;
@end

static SNPScrollMarkupController *activeScrollMarkupController = nil;

@implementation SNPScrollMarkupController {
    NSScreen *_screen;
    CGImageRef _image;
    CGRect _displayRegion;
    CGFloat _pixelsPerPoint;
    CGSize _baseSize;
    SNPMarkupCompletion _completion;
    BOOL _finished;

    SNPScrollMarkupPanel *_panel;
    NSMutableArray<SNPScrollMarkupPanel *> *_otherPanels;
    SNPScrollMarkupRootView *_rootView;
    SNPSelectionSizeBadgeView *_sizeBadgeView;
    SNPScrollZoomPillView *_zoomPillView;
    SNPScrollCanvasFrameView *_canvasFrameView;
    SNPMarkupCanvasView *_canvasView;
    SNPScrollMarkupMinimapView *_minimapView;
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

    SNPScrollMarkupLayout _layout;
    BOOL _minimapOpen;
    NSUInteger _minimapMotionID;
    CGFloat _fitScale;
    BOOL _syncingScroll;
    id _eventMonitor;
    id _scrollObserver;
    id _accessibilityObserver;

    SNPMarkupRedactionSession *_scan;
}

- (instancetype)initWithScreen:(NSScreen *)screen
                         image:(CGImageRef)image
                 displayRegion:(CGRect)displayRegion
                    completion:(SNPMarkupCompletion)completion {
    self = [super init];
    if (!self) return nil;
    _screen = screen ?: NSScreen.mainScreen ?: NSScreen.screens.firstObject;
    _image = image ? CGImageRetain(image) : NULL;
    _displayRegion = displayRegion;
    _completion = [completion copy];
    _scan = [SNPMarkupRedactionSession new];
    _otherPanels = [NSMutableArray array];
    _minimapOpen = YES;

    CGFloat scale = (_screen && _screen.backingScaleFactor > 0.0) ? _screen.backingScaleFactor : 1.0;
    if (CGRectGetWidth(displayRegion) > 1.0 && _image && CGImageGetWidth(_image) > 0) {
        CGFloat inferred = (CGFloat)CGImageGetWidth(_image) / CGRectGetWidth(displayRegion);
        if (isfinite(inferred) && inferred >= 0.5 && inferred <= 4.0) {
            scale = inferred;
        }
    }
    _pixelsPerPoint = MAX(0.5, scale);
    CGFloat w = _image ? (CGFloat)CGImageGetWidth(_image) : 1.0;
    CGFloat h = _image ? (CGFloat)CGImageGetHeight(_image) : 1.0;
    _baseSize = CGSizeMake(MAX(1.0, w / _pixelsPerPoint), MAX(1.0, h / _pixelsPerPoint));
    return self;
}

- (void)dealloc {
    [_tooltipDelay invalidate];
    if (_eventMonitor) {
        [NSEvent removeMonitor:_eventMonitor];
        _eventMonitor = nil;
    }
    if (_scrollObserver) {
        [NSNotificationCenter.defaultCenter removeObserver:_scrollObserver];
        _scrollObserver = nil;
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

- (SNPScrollMarkupPanel *)makeOverlayPanelWithFrame:(NSRect)frame screen:(NSScreen *)screen {
    SNPScrollMarkupPanel *panel = [[SNPScrollMarkupPanel alloc] initWithContentRect:frame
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

- (BOOL)isAttachedPanel:(NSWindow *)window {
    if (!window || _finished) return NO;
    if (window == _panel) return YES;
    for (SNPScrollMarkupPanel *other in _otherPanels) {
        if (window == other) return YES;
    }
    return NO;
}

- (void)computeScreenBounds:(CGRect *)outScreenBounds visibleFlipped:(CGRect *)outVisibleFlipped {
    CGRect pf = _panel.frame;
    CGRect vf = (_screen && CGRectIntersectsRect(_screen.frame, pf)) ? CGRectIntersection(_screen.visibleFrame, pf) : pf;
    if (CGRectIsEmpty(vf)) vf = pf;
    *outVisibleFlipped = CGRectMake(
        CGRectGetMinX(vf) - CGRectGetMinX(pf),
        CGRectGetMaxY(pf) - CGRectGetMaxY(vf),
        CGRectGetWidth(vf),
        CGRectGetHeight(vf)
    );
    *outScreenBounds = CGRectMake(0.0, 0.0, CGRectGetWidth(pf), CGRectGetHeight(pf));
}

- (void)show {
    NSRect screenFrame = _screen ? _screen.frame : NSMakeRect(0, 0, 1280, 800);
    _panel = [self makeOverlayPanelWithFrame:screenFrame screen:_screen];

    NSRect localBounds = NSMakeRect(0.0, 0.0, NSWidth(screenFrame), NSHeight(screenFrame));
    _rootView = [[SNPScrollMarkupRootView alloc] initWithFrame:localBounds];
    _rootView.wantsLayer = YES;
    _rootView.layer.backgroundColor = SNPSelectionShadeColor().CGColor;
    _rootView.accessibilityLabel = SNPMarkupLocalized(@"Long Screenshot Markup");

    __weak typeof(self) weakSelf = self;
    void (^cancelIfEmpty)(void) = ^{ [weakSelf cancelOnRightClickIfEmpty]; };
    _rootView.onBackdropClick = ^{
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || strongSelf->_finished) return;
        [strongSelf dismissOpenTextPopups];
        if (strongSelf->_canvasView.isEditingText) {
            [strongSelf->_canvasView commitActiveTextEditing];
        }
        [strongSelf->_panel makeFirstResponder:strongSelf->_canvasView];
    };
    _rootView.onBackdropRightClick = cancelIfEmpty;
    void (^hoverTrack)(SNPMarkupIconButton *, BOOL) = ^(SNPMarkupIconButton *button, BOOL hovering) {
        [weakSelf trackTooltipForButton:button hovering:hovering];
    };

    _sizeBadgeView = [[SNPSelectionSizeBadgeView alloc] initWithFrame:NSZeroRect];
    [_sizeBadgeView updatePixelWidth:(NSInteger)CGImageGetWidth(_image) height:(NSInteger)CGImageGetHeight(_image)];
    [_rootView addSubview:_sizeBadgeView];

    _zoomPillView = [[SNPScrollZoomPillView alloc] initWithFrame:NSZeroRect];
    _zoomPillView.onHoverChange = hoverTrack;
    _zoomPillView.onRightClick = cancelIfEmpty;
    _zoomPillView.zoomOutButton.target = self;
    _zoomPillView.zoomOutButton.action = @selector(zoomOutAction:);
    _zoomPillView.zoomResetButton.target = self;
    _zoomPillView.zoomResetButton.action = @selector(zoomResetAction:);
    _zoomPillView.zoomInButton.target = self;
    _zoomPillView.zoomInButton.action = @selector(zoomInAction:);
    [_rootView addSubview:_zoomPillView];

    _canvasFrameView = [[SNPScrollCanvasFrameView alloc] initWithFrame:NSZeroRect];
    [_rootView addSubview:_canvasFrameView];

    _canvasView = [[SNPMarkupCanvasView alloc] initWithFrame:NSMakeRect(0.0, 0.0, _baseSize.width, _baseSize.height)];
    _canvasView.scrollMarkupMode = YES;
    _canvasView.controller = self;
    _canvasView.imageRect = CGRectMake(0.0, 0.0, _baseSize.width, _baseSize.height);
    [_canvasView setSourceImage:_image];
    _canvasFrameView.scrollView.documentView = _canvasView;

    _minimapView = [[SNPScrollMarkupMinimapView alloc] initWithFrame:NSZeroRect];
    _minimapView.onRightClick = cancelIfEmpty;
    _minimapView.content.canvasView = _canvasView;
    _minimapView.content.onScrollRatioChange = ^(CGFloat ratio) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || strongSelf->_finished) return;
        [strongSelf dismissOpenTextPopups];
        if (strongSelf->_canvasView.isEditingText) {
            [strongSelf->_canvasView commitActiveTextEditing];
        }
        [strongSelf scrollToRatio:ratio];
    };
    _minimapView.content.onScrollWheelEvent = ^(NSEvent *event) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (strongSelf && !strongSelf->_finished) {
            [strongSelf->_canvasFrameView.scrollView scrollWheel:event];
        }
    };
    CGImageRef thumb = SNPCreateScrollMinimapThumbnail(_image, 134.0, _screen ? _screen.backingScaleFactor : 2.0);
    if (thumb) {
        _minimapView.content.thumbnail = thumb;
        CGImageRelease(thumb);
    }
    [_rootView addSubview:_minimapView];

    _toolbarView = [[SNPMarkupToolbarView alloc] initWithFrame:NSZeroRect scrollMarkupMode:YES];
    _toolbarView.onRightClick = cancelIfEmpty;
    _toolbarView.onHoverChange = hoverTrack;
    _toolbarView.rectangleButton.target = self;
    _toolbarView.rectangleButton.action = @selector(toggleRectangleTool:);
    _toolbarView.circleButton.target = self;
    _toolbarView.circleButton.action = @selector(toggleCircleTool:);
    _toolbarView.lineButton.target = self;
    _toolbarView.lineButton.action = @selector(toggleLineTool:);
    _toolbarView.penButton.target = self;
    _toolbarView.penButton.action = @selector(togglePenTool:);
    _toolbarView.redactButton.target = self;
    _toolbarView.redactButton.action = @selector(toggleRedactTool:);
    _toolbarView.textButton.target = self;
    _toolbarView.textButton.action = @selector(toggleTextTool:);
    _toolbarView.undoButton.target = self;
    _toolbarView.undoButton.action = @selector(undoMarkupAction:);
    _toolbarView.panButton.target = self;
    _toolbarView.panButton.action = @selector(selectPanTool:);
    _toolbarView.minimapButton.target = self;
    _toolbarView.minimapButton.action = @selector(toggleMinimapAction:);
    _toolbarView.recognizeTextButton.target = self;
    _toolbarView.recognizeTextButton.action = @selector(recognizeTextAction:);
    _toolbarView.cancelButton.target = self;
    _toolbarView.cancelButton.action = @selector(cancelAction:);
    _toolbarView.confirmButton.target = self;
    _toolbarView.confirmButton.action = @selector(confirmAction:);
    [_toolbarView setFrameSize:_toolbarView.fittingSize];
    [_rootView addSubview:_toolbarView];

    _styleStripView = [[SNPMarkupStyleStripView alloc] initWithFrame:NSZeroRect];
    _styleStripView.hidden = YES;
    _styleStripView.onRightClick = cancelIfEmpty;
    _styleStripView.onHoverChange = hoverTrack;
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
        [strongSelf->_minimapView.content setNeedsDisplay:YES];
    };
    _styleStripView.onSelectColorRGB = ^(uint32_t rgb) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || strongSelf->_finished) return;
        strongSelf->_canvasView.strokeColorRGB = rgb;
        [strongSelf saveActiveToolStyle];
        [strongSelf->_minimapView.content setNeedsDisplay:YES];
    };
    [_styleStripView setFrameSize:_styleStripView.fittingSize];
    [_rootView addSubview:_styleStripView];

    _redactionStripView = [[SNPMarkupRedactionStripView alloc] initWithFrame:NSZeroRect];
    _redactionStripView.hidden = YES;
    _redactionStripView.onRightClick = cancelIfEmpty;
    _redactionStripView.onHoverChange = hoverTrack;
    _redactionStripView.onSelectStyle = ^(SNPRedactionStyle style) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || strongSelf->_finished) return;
        [strongSelf->_canvasView applyRedactionStyleChoice:style];
        [strongSelf->_minimapView.content setNeedsDisplay:YES];
    };
    _redactionStripView.onToggleAuto = ^{
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || strongSelf->_finished) return;
        [strongSelf->_canvasView toggleAutoRedactions];
    };
    _redactionStripView.onRemoveSelected = ^{
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || strongSelf->_finished) return;
        [strongSelf->_canvasView deleteSelectedRedaction];
        [strongSelf->_panel makeFirstResponder:strongSelf->_canvasView];
    };
    [_redactionStripView setFrameSize:_redactionStripView.fittingSize];
    [_rootView addSubview:_redactionStripView];

    _textStyleStripView = [[SNPMarkupTextStyleStripView alloc] initWithFrame:NSZeroRect];
    _textStyleStripView.hidden = YES;
    _textStyleStripView.onRightClick = cancelIfEmpty;
    _textStyleStripView.onHoverChange = hoverTrack;
    _textStyleStripView.onToggleFontPicker = ^{ [weakSelf toggleFontPicker]; };
    _textStyleStripView.onToggleFontSizePopup = ^{ [weakSelf toggleFontSizePopup]; };
    _textStyleStripView.onSelectColorRGB = ^(uint32_t rgb) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || strongSelf->_finished) return;
        [strongSelf closeTextPopups];
        [strongSelf->_canvasView applyTextColorChoice:rgb];
        [strongSelf refreshTextStyleStrip];
        [strongSelf->_minimapView.content setNeedsDisplay:YES];
    };
    [_textStyleStripView setFrameSize:_textStyleStripView.fittingSize];
    [_rootView addSubview:_textStyleStripView];

    _fontSizePopupView = [[SNPMarkupFontSizePopupView alloc] initWithFrame:NSZeroRect];
    _fontSizePopupView.hidden = YES;
    _fontSizePopupView.onSelectSize = ^(CGFloat size) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || strongSelf->_finished) return;
        [strongSelf->_canvasView applyTextFontSizeChoice:size];
        [strongSelf closeTextPopups];
        [strongSelf refreshTextStyleStrip];
        [strongSelf->_minimapView.content setNeedsDisplay:YES];
    };
    [_rootView addSubview:_fontSizePopupView];

    _fontPickerView = [[SNPMarkupFontPickerView alloc] initWithFrame:NSZeroRect];
    _fontPickerView.hidden = YES;
    _fontPickerView.onSelectFontFamily = ^(NSString *familyName) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || strongSelf->_finished) return;
        [strongSelf->_canvasView applyTextFontFamilyChoice:familyName];
        [strongSelf closeTextPopups];
        [strongSelf refreshTextStyleStrip];
        [strongSelf->_minimapView.content setNeedsDisplay:YES];
    };
    [_rootView addSubview:_fontPickerView];

    for (NSScreen *other in NSScreen.screens) {
        if (_screen && NSIntersectsRect(other.frame, _screen.frame)) continue;
        SNPScrollMarkupPanel *shadePanel = [self makeOverlayPanelWithFrame:other.frame screen:other];
        SNPMarkupDimView *dim = [[SNPMarkupDimView alloc] initWithFrame:NSMakeRect(0, 0, NSWidth(other.frame), NSHeight(other.frame))
                                                            frozenImage:nil];
        dim.controller = self;
        shadePanel.contentView = dim;
        shadePanel.initialFirstResponder = dim;
        [_otherPanels addObject:shadePanel];
    }

    _panel.contentView = _rootView;
    _panel.initialFirstResponder = _canvasView;

    [self layoutInitialWorkspace];
    [self scrollToTop];
    [self syncScrollChrome];

    _scrollObserver = [NSNotificationCenter.defaultCenter addObserverForName:NSViewBoundsDidChangeNotification
                                                                      object:_canvasFrameView.clipView
                                                                       queue:NSOperationQueue.mainQueue
                                                                  usingBlock:^(NSNotification *note) {
        (void)note;
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || strongSelf->_finished) return;
        [strongSelf syncScrollChrome];
    }];

    NSEventMask monitorMask = NSEventMaskKeyDown | NSEventMaskKeyUp | NSEventMaskMagnify | NSEventMaskScrollWheel;
    _eventMonitor = [NSEvent addLocalMonitorForEventsMatchingMask:monitorMask handler:^NSEvent *(NSEvent *event) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || strongSelf->_finished) return event;
        NSWindow *targetWindow = event.window ?: NSApp.keyWindow;
        if (![strongSelf isAttachedPanel:targetWindow]) return event;
        if (event.type == NSEventTypeKeyDown) {
            return [strongSelf handleKeyEvent:event] ? nil : event;
        }
        if (event.type == NSEventTypeKeyUp) {
            if (event.keyCode == kVK_Space && strongSelf->_canvasView.spacePanning) {
                strongSelf->_canvasView.spacePanning = NO;
                [strongSelf->_panel invalidateCursorRectsForView:strongSelf->_canvasView];
                return nil;
            }
            return event;
        }
        if (event.type == NSEventTypeMagnify) {
            return [strongSelf handleMagnifyEvent:event] ? nil : event;
        }
        if (event.type == NSEventTypeScrollWheel) {
            return [strongSelf handleScrollWheelZoomEvent:event] ? nil : event;
        }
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
        [strongSelf refreshAllAppearances];
    }];

    [self refreshAllAppearances];
    for (SNPScrollMarkupPanel *other in _otherPanels) [other orderFrontRegardless];
    [_panel orderFrontRegardless];
    [_panel makeKeyWindow];
    [_panel makeFirstResponder:_canvasView];
    [_panel invalidateCursorRectsForView:_canvasView];
    [_panel invalidateCursorRectsForView:_toolbarView];
    [NSCursor.arrowCursor set];
}

- (void)refreshAllAppearances {
    [_sizeBadgeView refreshAppearance];
    [_zoomPillView refreshAppearance];
    [_canvasFrameView refreshAppearance];
    [_minimapView refreshAppearance];
    [_toolbarView refreshAppearance];
    [_styleStripView refreshAppearance];
    [_redactionStripView refreshAppearance];
    [_textStyleStripView refreshAppearance];
    [_fontSizePopupView refreshAppearance];
    [_fontPickerView refreshAppearance];
    [_tooltipView refreshAppearance];
    _canvasView.needsDisplay = YES;
}

- (CGFloat)minZoomForFit:(CGFloat)fit {
    return MAX(0.25, MIN(fit * 0.5, 0.5));
}

- (CGFloat)maxZoomForFit:(CGFloat)fit {
    return MAX(2.0, fit * 2.0);
}

- (void)layoutInitialWorkspace {
    CGRect screenBounds = CGRectZero, visibleFlipped = CGRectZero;
    [self computeScreenBounds:&screenBounds visibleFlipped:&visibleFlipped];

    NSScrollView *scroll = _canvasFrameView.scrollView;

    NSSize badgeSize = [_sizeBadgeView updatePixelWidth:(NSInteger)CGImageGetWidth(_image)
                                                 height:(NSInteger)CGImageGetHeight(_image)];
    [_zoomPillView layoutSubtreeIfNeeded];
    NSSize zoomSize = _zoomPillView.fittingSize;
    zoomSize = NSMakeSize(MAX(96.0, ceil(zoomSize.width)), 24.0);
    NSSize toolbarSize = _toolbarView.fittingSize;
    toolbarSize = NSMakeSize(ceil(toolbarSize.width), ceil(toolbarSize.height));

    _layout = SNPComputeScrollMarkupLayout(screenBounds,
                                           visibleFlipped,
                                           _baseSize,
                                           badgeSize,
                                           zoomSize,
                                           toolbarSize);
    _fitScale = _layout.fitScale;

    _sizeBadgeView.frame = _layout.sizeBadgeFrame;
    [_sizeBadgeView layoutSubtreeIfNeeded];

    _zoomPillView.frame = _layout.zoomPillFrame;
    [_zoomPillView layoutSubtreeIfNeeded];

    _canvasFrameView.frame = _layout.canvasFrame;
    [_canvasFrameView layoutSubtreeIfNeeded];

    BOOL showMinimap = !CGRectIsEmpty(_layout.minimapFrame);
    _minimapView.hidden = !showMinimap;
    if (showMinimap) {
        _minimapView.frame = _layout.minimapFrame;
        [_minimapView layoutSubtreeIfNeeded];
    }
    _toolbarView.minimapButton.enabled = _layout.minimapAvailable;
    [_toolbarView setMinimapVisible:showMinimap];

    _toolbarView.frame = _layout.toolbarFrame;
    [_toolbarView layoutSubtreeIfNeeded];

    CGFloat minZ = [self minZoomForFit:_fitScale];
    CGFloat maxZ = [self maxZoomForFit:_fitScale];
    scroll.minMagnification = minZ;
    scroll.maxMagnification = maxZ;

    _syncingScroll = YES;
    scroll.magnification = _fitScale;
    [scroll tile];
    _syncingScroll = NO;

    [self updateZoomPillAndFrame];
    [self layoutSecondaryStripsWithScreenBounds:screenBounds visibleFlipped:visibleFlipped];
    [self updateKeyLoop];
    [self syncScrollChrome];
}

- (void)updateZoomPillAndFrame {
    NSScrollView *scroll = _canvasFrameView.scrollView;
    [_zoomPillView updateForZoom:scroll.magnification
                        fitScale:_fitScale
                         minZoom:scroll.minMagnification
                         maxZoom:scroll.maxMagnification];
    [_zoomPillView layoutSubtreeIfNeeded];
    NSSize zoomSize = _zoomPillView.fittingSize;
    CGFloat w = MAX(92.0, ceil(zoomSize.width));
    _zoomPillView.frame = NSMakeRect(round(CGRectGetMaxX(_layout.canvasFrame) - w),
                                     NSMinY(_layout.zoomPillFrame),
                                     w,
                                     NSHeight(_layout.zoomPillFrame));
    [_zoomPillView layoutSubtreeIfNeeded];
}

- (void)scrollToTop {
    SNPScrollMarkupClipView *clip = _canvasFrameView.clipView;
    NSRect bounds = clip.bounds;
    bounds.origin.y = 0.0;
    [clip scrollToPoint:[clip constrainBoundsRect:bounds].origin];
    [_canvasFrameView.scrollView reflectScrolledClipView:clip];
}

- (CGFloat)currentScrollRatio {
    SNPScrollMarkupClipView *clip = _canvasFrameView.clipView;
    CGFloat maxScrollY = MAX(0.0, _baseSize.height - NSHeight(clip.bounds));
    if (maxScrollY <= 0.5) return 0.0;
    return MAX(0.0, MIN(1.0, clip.bounds.origin.y / maxScrollY));
}

- (void)scrollToRatio:(CGFloat)ratio {
    SNPScrollMarkupClipView *clip = _canvasFrameView.clipView;
    CGFloat maxScrollY = MAX(0.0, _baseSize.height - NSHeight(clip.bounds));
    NSRect bounds = clip.bounds;
    bounds.origin.y = round(MAX(0.0, MIN(1.0, ratio)) * maxScrollY);
    _syncingScroll = YES;
    [clip scrollToPoint:[clip constrainBoundsRect:bounds].origin];
    [_canvasFrameView.scrollView reflectScrolledClipView:clip];
    _syncingScroll = NO;
    [self syncScrollChrome];
}

- (void)syncScrollChrome {
    if (_finished || _syncingScroll) return;
    SNPScrollMarkupClipView *clip = _canvasFrameView.clipView;
    CGFloat docH = MAX(1.0, _baseSize.height);
    CGFloat visH = NSHeight(clip.bounds);
    CGFloat maxScrollY = MAX(0.0, docH - visH);
    CGFloat scrollY = MAX(0.0, MIN(maxScrollY, clip.bounds.origin.y));
    CGFloat ratio = (maxScrollY > 0.5) ? (scrollY / maxScrollY) : 0.0;
    CGFloat visibleFrac = MIN(1.0, visH / docH);

    [_canvasFrameView setTopShadowVisible:(maxScrollY > 2.0 && scrollY > 4.0)
                      bottomShadowVisible:(maxScrollY > 2.0 && scrollY < maxScrollY - 4.0)];

    if (!_minimapView.content.draggingViewport) {
        _minimapView.content.visibleFraction = visibleFrac;
        _minimapView.content.scrollRatio = ratio;
        _minimapView.content.needsDisplay = YES;
    } else {
        _minimapView.content.visibleFraction = visibleFrac;
    }
}

- (void)setZoom:(CGFloat)targetZoom centeredAtWindowPoint:(NSPoint)windowPoint useAnchor:(BOOL)useAnchor {
    NSScrollView *scroll = _canvasFrameView.scrollView;
    SNPScrollMarkupClipView *clip = _canvasFrameView.clipView;
    CGFloat clamped = MAX(scroll.minMagnification, MIN(scroll.maxMagnification, targetZoom));
    CGFloat prevRatio = [self currentScrollRatio];

    _syncingScroll = YES;
    if (useAnchor) {
        NSPoint anchor = [clip convertPoint:windowPoint fromView:nil];
        [scroll setMagnification:clamped centeredAtPoint:anchor];
    } else {
        scroll.magnification = clamped;
        CGFloat maxScrollY = MAX(0.0, _baseSize.height - NSHeight(clip.bounds));
        NSRect bounds = clip.bounds;
        bounds.origin.y = round(prevRatio * maxScrollY);
        [clip scrollToPoint:[clip constrainBoundsRect:bounds].origin];
    }
    [scroll reflectScrolledClipView:clip];
    _syncingScroll = NO;

    [self updateZoomPillAndFrame];
    [self syncScrollChrome];
}

- (void)zoomInAction:(id)sender {
    (void)sender;
    CGFloat current = _canvasFrameView.scrollView.magnification;
    CGFloat next = floor((current + 0.001) / 0.25 + 1.0) * 0.25;
    if (next - current < 0.08) next += 0.25;
    [self setZoom:next centeredAtWindowPoint:NSZeroPoint useAnchor:NO];
}

- (void)zoomOutAction:(id)sender {
    (void)sender;
    CGFloat current = _canvasFrameView.scrollView.magnification;
    CGFloat next = ceil((current - 0.001) / 0.25 - 1.0) * 0.25;
    if (current - next < 0.08) next -= 0.25;
    [self setZoom:next centeredAtWindowPoint:NSZeroPoint useAnchor:NO];
}

- (void)zoomResetAction:(id)sender {
    (void)sender;
    [self setZoom:_fitScale centeredAtWindowPoint:NSZeroPoint useAnchor:NO];
}

- (BOOL)handleMagnifyEvent:(NSEvent *)event {
    if (!event || !_canvasFrameView) return NO;
    NSPoint pt = [_canvasFrameView convertPoint:event.locationInWindow fromView:nil];
    if (!NSPointInRect(pt, _canvasFrameView.bounds)) return NO;
    CGFloat next = _canvasFrameView.scrollView.magnification * MAX(0.1, 1.0 + event.magnification);
    [self setZoom:next centeredAtWindowPoint:event.locationInWindow useAnchor:YES];
    return YES;
}

- (BOOL)handleScrollWheelZoomEvent:(NSEvent *)event {
    if (!event || !(event.modifierFlags & NSEventModifierFlagCommand)) return NO;
    NSPoint pt = [_canvasFrameView convertPoint:event.locationInWindow fromView:nil];
    if (!NSPointInRect(pt, _canvasFrameView.bounds)) return NO;
    if (event.scrollingDeltaY == 0.0) return YES;
    CGFloat rate = event.hasPreciseScrollingDeltas ? 0.008 : 0.12;
    CGFloat next = _canvasFrameView.scrollView.magnification * exp(event.scrollingDeltaY * rate);
    [self setZoom:next centeredAtWindowPoint:event.locationInWindow useAnchor:YES];
    return YES;
}

- (void)layoutSecondaryStrip:(SNPMarkupFloatingSurfaceView *)strip
                screenBounds:(CGRect)screenBounds
              visibleFlipped:(CGRect)visibleFlipped {
    if (!strip) return;
    NSSize size = strip.fittingSize;
    size.width = ceil(MAX(1.0, size.width));
    size.height = ceil(MAX(1.0, size.height));
    CGRect visible = CGRectIsEmpty(visibleFlipped) ? screenBounds : CGRectIntersection(screenBounds, visibleFlipped);
    if (CGRectIsEmpty(visible)) visible = screenBounds;
    CGFloat minX = CGRectGetMinX(visible) + SNPMarkupScreenMargin;
    CGFloat maxX = MAX(minX, CGRectGetMaxX(visible) - SNPMarkupScreenMargin - size.width);
    CGFloat x = MAX(minX, MIN(maxX, round(CGRectGetMidX(_toolbarView.frame) - size.width * 0.5)));
    CGFloat belowY = round(CGRectGetMaxY(_toolbarView.frame) + SNPMarkupStyleStripGap);
    CGFloat maxY = CGRectGetMaxY(visible) - SNPMarkupScreenMargin - size.height;
    CGFloat y = (belowY <= maxY + 1.0)
        ? belowY
        : MAX(CGRectGetMinY(visible) + SNPMarkupScreenMargin, round(CGRectGetMinY(_toolbarView.frame) - SNPMarkupStyleStripGap - size.height));
    strip.frame = NSMakeRect(x, y, size.width, size.height);
    [strip layoutSubtreeIfNeeded];
    [_panel invalidateCursorRectsForView:strip];
}

- (void)layoutSecondaryStripsWithScreenBounds:(CGRect)screenBounds visibleFlipped:(CGRect)visibleFlipped {
    [self layoutSecondaryStrip:_styleStripView screenBounds:screenBounds visibleFlipped:visibleFlipped];
    [self layoutSecondaryStrip:_redactionStripView screenBounds:screenBounds visibleFlipped:visibleFlipped];
    [self layoutSecondaryStrip:_textStyleStripView screenBounds:screenBounds visibleFlipped:visibleFlipped];
    [self layoutOpenTextPopupsWithScreenBounds:screenBounds visibleFlipped:visibleFlipped];
}

- (void)layoutOpenTextPopupsWithScreenBounds:(CGRect)screenBounds visibleFlipped:(CGRect)visibleFlipped {
    if (_fontPickerView && !_fontPickerView.hidden) {
        [_textStyleStripView layoutSubtreeIfNeeded];
        CGRect familyAnchor = [_rootView convertRect:_textStyleStripView.familyButton.bounds fromView:_textStyleStripView.familyButton];
        CGRect pickerFrame = SNPMarkupComputeFontPickerFrame(screenBounds,
                                                             visibleFlipped,
                                                             _layout.canvasFrame,
                                                             _textStyleStripView.frame,
                                                             familyAnchor,
                                                             [_fontPickerView preferredPopupSize]);
        _fontPickerView.frame = pickerFrame;
        [_fontPickerView layoutSubtreeIfNeeded];
    }
    if (_fontSizePopupView && !_fontSizePopupView.hidden) {
        [_textStyleStripView layoutSubtreeIfNeeded];
        CGRect sizeAnchor = [_rootView convertRect:_textStyleStripView.sizeButton.bounds fromView:_textStyleStripView.sizeButton];
        CGSize sz = [_fontSizePopupView preferredPopupSize];
        CGRect visible = CGRectIsEmpty(visibleFlipped) ? screenBounds : CGRectIntersection(screenBounds, visibleFlipped);
        if (CGRectIsEmpty(visible)) visible = screenBounds;
        CGFloat minX = CGRectGetMinX(visible) + SNPMarkupScreenMargin;
        CGFloat maxX = MAX(minX, CGRectGetMaxX(visible) - SNPMarkupScreenMargin - sz.width);
        CGFloat x = MAX(minX, MIN(maxX, round(CGRectGetMinX(sizeAnchor))));
        CGFloat aboveY = round(CGRectGetMinY(_textStyleStripView.frame) - SNPMarkupStyleStripGap - sz.height);
        CGFloat belowY = round(CGRectGetMaxY(_textStyleStripView.frame) + SNPMarkupStyleStripGap);
        CGFloat y = (belowY + sz.height <= CGRectGetMaxY(visible) - SNPMarkupScreenMargin) ? belowY : MAX(CGRectGetMinY(visible) + SNPMarkupScreenMargin, aboveY);
        _fontSizePopupView.frame = NSMakeRect(x, y, sz.width, sz.height);
        [_fontSizePopupView layoutSubtreeIfNeeded];
    }
}

- (void)closeTextPopups {
    BOOL pickerWasOpen = (_fontPickerView && !_fontPickerView.hidden);
    BOOL sizeWasOpen = (_fontSizePopupView && !_fontSizePopupView.hidden);
    if (!pickerWasOpen && !sizeWasOpen) return;
    BOOL focusWasInPicker = pickerWasOpen && [_panel.firstResponder isKindOfClass:[NSView class]] &&
                            [(NSView *)_panel.firstResponder isDescendantOf:_fontPickerView];
    _fontPickerView.hidden = YES;
    _fontSizePopupView.hidden = YES;
    _textStyleStripView.fontPickerOpen = NO;
    _textStyleStripView.fontSizePopupOpen = NO;
    if (focusWasInPicker) [_panel makeFirstResponder:_canvasView];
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
    if (_canvasView.isEditingText) [_canvasView commitActiveTextEditing];
    [_fontPickerView prepareForPresentationWithSelectedFamily:[_canvasView currentDisplayTextFontFamily]];
    _fontPickerView.hidden = NO;
    _textStyleStripView.fontPickerOpen = YES;
    CGRect sb = CGRectZero, vf = CGRectZero;
    [self computeScreenBounds:&sb visibleFlipped:&vf];
    [self layoutOpenTextPopupsWithScreenBounds:sb visibleFlipped:vf];
    [_fontPickerView refreshAppearance];
    [_panel makeKeyWindow];
    [_panel makeFirstResponder:_fontPickerView.searchField];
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
    CGRect sb = CGRectZero, vf = CGRectZero;
    [self computeScreenBounds:&sb visibleFlipped:&vf];
    [self layoutOpenTextPopupsWithScreenBounds:sb visibleFlipped:vf];
    [_fontSizePopupView refreshAppearance];
}

- (void)hideTooltip {
    [_tooltipDelay invalidate];
    _tooltipDelay = nil;
    _tooltipButton = nil;
    [_tooltipView.layer removeAnimationForKey:SNPMarkupTooltipOpeningKey];
    _tooltipView.hidden = YES;
}

- (void)showTooltipText:(NSString *)text forButton:(SNPMarkupIconButton *)button {
    if (_finished || !_rootView || !text.length) return;
    BOOL opening = !_tooltipView || _tooltipView.hidden;
    if (!_tooltipView) {
        _tooltipView = [[SNPMarkupTooltipView alloc] initWithFrame:NSZeroRect];
        [_rootView addSubview:_tooltipView];
    }
    CGRect screenBounds = CGRectZero, visible = CGRectZero;
    [self computeScreenBounds:&screenBounds visibleFlipped:&visible];
    visible = NSInsetRect(NSIntersectionRect(visible, screenBounds), 6.0, 6.0);
    NSSize size = [_tooltipView setText:text];
    size.width = MIN(size.width, NSWidth(visible));
    NSRect anchor = [_rootView convertRect:button.bounds fromView:button];
    const CGFloat gap = 8.0;
    BOOL canPlaceAbove = NSMinY(anchor) - gap - size.height >= NSMinY(visible);
    BOOL canPlaceBelow = NSMaxY(anchor) + gap + size.height <= NSMaxY(visible);
    BOOL preferBelow = [button isDescendantOf:_zoomPillView];
    BOOL above = preferBelow ? (!canPlaceBelow && canPlaceAbove) : canPlaceAbove;
    CGFloat left = MAX(NSMinX(visible), MIN(NSMidX(anchor) - size.width * 0.5, NSMaxX(visible) - size.width));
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
        SNPMarkupAnimateOpening(layer, CGPointMake(0.0, travel), SNPMarkupTooltipOpeningKey);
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

- (void)startRedactionScanIfNeeded {
    if (_finished) return;
    if ([_scan startIfNeeded:_image]) [self refreshRedactionStrip];
}

- (void)receiveRedactionResultsForSession:(uint64_t)sessionID
                                   source:(SNPRedactionScanSource)source
                                    rects:(NSArray<NSValue *> *)rects
                                   failed:(BOOL)failed {
    if (_finished || ![_scan acceptSession:sessionID source:source failed:failed]) return;
    if (!failed && rects.count > 0) {
        [_canvasView applyAutoRedactions:rects fromSource:source];
        _minimapView.content.needsDisplay = YES;
    }
    [self refreshRedactionStrip];
}

- (void)refreshRedactionStrip {
    if (_finished || !_redactionStripView) return;
    SNPMarkupIconButton *redactButton = _toolbarView.redactButton;
    NSString *previousHint = redactButton.hint;
    [_scan updateToolbar:_toolbarView strip:_redactionStripView canvas:_canvasView];
    if (_tooltipButton == redactButton && _tooltipView && !_tooltipView.hidden &&
        ![previousHint isEqualToString:redactButton.hint]) {
        [self showTooltipText:redactButton.hint forButton:redactButton];
    }

    if (!_redactionStripView.hidden) {
        CGRect sb = CGRectZero, vf = CGRectZero;
        [self computeScreenBounds:&sb visibleFlipped:&vf];
        [self layoutSecondaryStrip:_redactionStripView screenBounds:sb visibleFlipped:vf];
        [self updateKeyLoop];
    }
}

- (void)refreshTextStyleStrip {
    if (_finished || !_textStyleStripView) return;
    if (_canvasView.activeTool != SNPMarkupToolText && !_canvasView.hasSelectedText) {
        [self closeTextPopups];
        if (!_textStyleStripView.hidden) {
            _textStyleStripView.hidden = YES;
            [self updateKeyLoop];
        }
        return;
    }
    _textStyleStripView.selectedFontFamily = [_canvasView currentDisplayTextFontFamily];
    _textStyleStripView.selectedFontSize = [_canvasView currentDisplayTextFontSize];
    _textStyleStripView.selectedColorRGB = [_canvasView currentDisplayTextColorRGB];
    _textStyleStripView.hidden = NO;
    CGRect sb = CGRectZero, vf = CGRectZero;
    [self computeScreenBounds:&sb visibleFlipped:&vf];
    [self layoutSecondaryStrip:_textStyleStripView screenBounds:sb visibleFlipped:vf];
    [_textStyleStripView refreshAppearance];
    [self layoutOpenTextPopupsWithScreenBounds:sb visibleFlipped:vf];
    [self updateKeyLoop];
}

- (void)saveActiveToolStyle {
    NSString *key = SNPMarkupStyleKey(_canvasView.activeTool);
    if (!key) return;
    [NSUserDefaults.standardUserDefaults setObject:@{
        @"strokeWidth": @(_canvasView.strokeWidth),
        @"rgb": @(_canvasView.strokeColorRGB),
    } forKey:key];
}

- (void)syncOutlineStyle {
    _styleStripView.selectedLineType = _canvasView.lineType;
    _styleStripView.selectedStrokeWidth = _canvasView.strokeWidth;
    _styleStripView.selectedColorRGB = _canvasView.strokeColorRGB;
}

- (void)setActiveTool:(SNPMarkupTool)nextTool {
    if (_finished) return;
    SNPMarkupTool previousTool = _canvasView.activeTool;
    if (previousTool == nextTool) return;

    [self closeTextPopups];
    BOOL nextIsShape = SNPMarkupStyleKey(nextTool) != nil;
    BOOL nextIsRedact = (nextTool == SNPMarkupToolRedact);
    BOOL nextIsText = (nextTool == SNPMarkupToolText);

    _canvasView.activeTool = nextTool;
    [_toolbarView updateForActiveTool:nextTool hasMarkup:_canvasView.hasCommittedMarkup];
    [_styleStripView updateForActiveTool:nextTool];

    _styleStripView.hidden = !nextIsShape;
    _redactionStripView.hidden = !nextIsRedact;
    if (!nextIsText) _textStyleStripView.hidden = YES;

    CGRect sb = CGRectZero, vf = CGRectZero;
    [self computeScreenBounds:&sb visibleFlipped:&vf];

    if (nextIsShape) {
        if (nextTool == SNPMarkupToolLine) {
            _canvasView.lineType = SNPSavedLineType();
            [self syncOutlineStyle];
        }
        SNPMarkupStyle style = SNPMarkupSavedStyle(nextTool);
        _canvasView.strokeWidth = style.strokeWidth;
        _canvasView.strokeColorRGB = style.rgb;
        _styleStripView.selectedStrokeWidth = style.strokeWidth;
        _styleStripView.selectedColorRGB = style.rgb;
        [self layoutSecondaryStrip:_styleStripView screenBounds:sb visibleFlipped:vf];
        [_styleStripView refreshAppearance];
    } else if (nextIsRedact) {
        if (!_scan.requested) {
            _scan.requested = YES;
            [self startRedactionScanIfNeeded];
        }
        [self refreshRedactionStrip];
        [self layoutSecondaryStrip:_redactionStripView screenBounds:sb visibleFlipped:vf];
    } else if (nextIsText) {
        [self refreshTextStyleStrip];
    }

    [self updateKeyLoop];
    [_panel invalidateCursorRectsForView:_canvasView];
}

- (void)updateKeyLoop {
    NSMutableArray<NSView *> *loop = [NSMutableArray array];
    [loop addObject:_canvasView];
    [loop addObject:_toolbarView.rectangleButton];
    [loop addObject:_toolbarView.circleButton];
    [loop addObject:_toolbarView.lineButton];
    [loop addObject:_toolbarView.penButton];
    [loop addObject:_toolbarView.redactButton];
    [loop addObject:_toolbarView.textButton];
    if (_canvasView.hasCommittedMarkup) [loop addObject:_toolbarView.undoButton];
    [loop addObject:_toolbarView.panButton];
    if (_toolbarView.minimapButton.enabled) [loop addObject:_toolbarView.minimapButton];
    [loop addObject:_toolbarView.recognizeTextButton];
    [loop addObject:_toolbarView.cancelButton];
    [loop addObject:_toolbarView.confirmButton];
    for (NSUInteger i = 0; i < loop.count; i++) {
        loop[i].nextKeyView = loop[(i + 1) % loop.count];
    }
}

#pragma mark - Toolbar Actions

- (void)toggleRectangleTool:(id)sender {
    (void)sender;
    [self setActiveTool:_canvasView.activeTool == SNPMarkupToolRectangle ? SNPMarkupToolNone : SNPMarkupToolRectangle];
}

- (void)toggleCircleTool:(id)sender {
    (void)sender;
    [self setActiveTool:_canvasView.activeTool == SNPMarkupToolCircle ? SNPMarkupToolNone : SNPMarkupToolCircle];
}

- (void)toggleLineTool:(id)sender {
    (void)sender;
    [self setActiveTool:_canvasView.activeTool == SNPMarkupToolLine ? SNPMarkupToolNone : SNPMarkupToolLine];
}

- (void)togglePenTool:(id)sender {
    (void)sender;
    [self setActiveTool:_canvasView.activeTool == SNPMarkupToolPen ? SNPMarkupToolNone : SNPMarkupToolPen];
}

- (void)toggleRedactTool:(id)sender {
    (void)sender;
    [self setActiveTool:_canvasView.activeTool == SNPMarkupToolRedact ? SNPMarkupToolNone : SNPMarkupToolRedact];
}

- (void)toggleTextTool:(id)sender {
    (void)sender;
    [self setActiveTool:_canvasView.activeTool == SNPMarkupToolText ? SNPMarkupToolNone : SNPMarkupToolText];
}

- (void)selectPanTool:(id)sender {
    (void)sender;
    [self setActiveTool:SNPMarkupToolNone];
}

- (void)toggleMinimapAction:(id)sender {
    (void)sender;
    if (_finished || !_layout.minimapAvailable) return;
    BOOL opening = !_minimapOpen;
    _minimapOpen = opening;
    [_toolbarView setMinimapVisible:opening];
    NSUInteger motionID = ++_minimapMotionID;
    if (opening) _minimapView.hidden = NO;
    [NSAnimationContext runAnimationGroup:^(NSAnimationContext *context) {
        SNPConfigurePanelFade(context, opening, SNPReducedMotion());
        self->_minimapView.animator.alphaValue = opening ? 1.0 : 0.0;
    } completionHandler:^{
        // A rapid reopen must not be hidden by the previous fade-out.
        if (!opening && motionID == self->_minimapMotionID) self->_minimapView.hidden = YES;
    }];
}

- (void)undoMarkupAction:(id)sender {
    (void)sender;
    if (_finished) return;
    [self closeTextPopups];
    [_canvasView undoLastMarkup];
    [self markupStateDidChange];
}

- (void)recognizeTextAction:(id)sender {
    (void)sender;
    [self closeTextPopups];
    [_canvasView commitActiveTextEditing];
    [self finishWithAction:SNPMarkupActionRecognizeText
                  outlines:[_canvasView outlinesForConfirmation]
                redactions:[_canvasView redactionsForConfirmation]
           textAnnotations:[_canvasView textAnnotationsForConfirmation]];
}

- (void)cancelAction:(id)sender {
    (void)sender;
    [self cancel];
}

- (void)confirmAction:(id)sender {
    (void)sender;
    [self confirm];
}

#pragma mark - SNPMarkupCanvasHost

- (void)focusPrimaryPanel {
    if (_finished || !_panel) return;
    [_panel makeKeyWindow];
}

- (void)redactionSelectionDidChange {
    if (_finished) return;
    [self refreshRedactionStrip];
    _minimapView.content.needsDisplay = YES;
}

- (void)textSelectionDidChange {
    if (_finished) return;
    [self refreshTextStyleStrip];
    _minimapView.content.needsDisplay = YES;
}

- (void)markupStateDidChange {
    if (_finished) return;
    [_panel invalidateCursorRectsForView:_canvasView];
    if (SNPMarkupStyleKey(_canvasView.activeTool)) [self syncOutlineStyle];
    [_toolbarView updateForActiveTool:_canvasView.activeTool hasMarkup:_canvasView.hasCommittedMarkup];
    [self refreshRedactionStrip];
    [self refreshTextStyleStrip];
    [self updateKeyLoop];
    _minimapView.content.needsDisplay = YES;
}

- (void)scrollByDeltaY:(CGFloat)deltaY {
    SNPScrollMarkupClipView *clip = _canvasFrameView.clipView;
    NSRect bounds = NSOffsetRect(clip.bounds, 0.0, deltaY);
    [clip scrollToPoint:[clip constrainBoundsRect:bounds].origin];
    [_canvasFrameView.scrollView reflectScrolledClipView:clip];
    [self syncScrollChrome];
}

- (BOOL)handleKeyEvent:(NSEvent *)event {
    if (_finished || !event) return NO;
    BOOL fontPickerOpen = (_fontPickerView && !_fontPickerView.hidden);
    BOOL sizePopupOpen = (_fontSizePopupView && !_fontSizePopupView.hidden);
    BOOL editingText = _canvasView.isEditingText;

    NSEventModifierFlags mods = event.modifierFlags & NSEventModifierFlagDeviceIndependentFlagsMask;
    BOOL hasCmd = (mods & NSEventModifierFlagCommand) != 0;
    BOOL hasOtherMod = (mods & (NSEventModifierFlagCommand | NSEventModifierFlagControl | NSEventModifierFlagOption)) != 0;

    if (!editingText && !fontPickerOpen && !sizePopupOpen) {
        if (event.keyCode == kVK_Space && !hasOtherMod) {
            if (!_canvasView.spacePanning) {
                _canvasView.spacePanning = YES;
                [_panel invalidateCursorRectsForView:_canvasView];
            }
            return YES;
        }
        if ((event.keyCode == kVK_Delete || event.keyCode == kVK_ForwardDelete) && !hasOtherMod &&
            [_canvasView deleteSelectedOutline]) {
            return YES;
        }
        NSString *raw = event.charactersIgnoringModifiers ?: @"";
        NSString *lower = raw.lowercaseString;
        if (hasCmd && !(mods & (NSEventModifierFlagControl | NSEventModifierFlagOption))) {
            if ([raw isEqualToString:@"+"] || [raw isEqualToString:@"="]) {
                [self zoomInAction:nil];
                return YES;
            }
            if ([raw isEqualToString:@"-"] || [raw isEqualToString:@"−"]) {
                [self zoomOutAction:nil];
                return YES;
            }
            if ([raw isEqualToString:@"0"]) {
                [self zoomResetAction:nil];
                return YES;
            }
        }
        if (!hasOtherMod) {
            if ([lower isEqualToString:@"1"]) { [self setActiveTool:SNPMarkupToolRectangle]; return YES; }
            if ([lower isEqualToString:@"2"]) { [self setActiveTool:SNPMarkupToolCircle]; return YES; }
            if ([lower isEqualToString:@"3"]) { [self setActiveTool:SNPMarkupToolLine]; return YES; }
            if ([lower isEqualToString:@"4"]) { [self setActiveTool:SNPMarkupToolPen]; return YES; }
            if ([lower isEqualToString:@"5"]) { [self setActiveTool:SNPMarkupToolRedact]; return YES; }
            if ([lower isEqualToString:@"6"]) { [self setActiveTool:SNPMarkupToolText]; return YES; }
            if ([lower isEqualToString:@"v"]) { [self setActiveTool:SNPMarkupToolNone]; return YES; }
            if ([lower isEqualToString:@"m"]) { [self toggleMinimapAction:nil]; return YES; }
            CGFloat pageStep = MAX(80.0, NSHeight(_canvasFrameView.clipView.bounds) * 0.85);
            if (event.keyCode == kVK_PageDown) { [self scrollByDeltaY:pageStep]; return YES; }
            if (event.keyCode == kVK_PageUp) { [self scrollByDeltaY:-pageStep]; return YES; }
            if (event.keyCode == kVK_DownArrow) { [self scrollByDeltaY:48.0]; return YES; }
            if (event.keyCode == kVK_UpArrow) { [self scrollByDeltaY:-48.0]; return YES; }
            if (event.keyCode == kVK_Home) { [self scrollToRatio:0.0]; return YES; }
            if (event.keyCode == kVK_End) { [self scrollToRatio:1.0]; return YES; }
        }
    }

    return SNPDispatchMarkupKey(event, self, _canvasView, _fontPickerView, _fontSizePopupView, nil);
}

- (void)disposeOverlay {
    [_scan cancel];
    [_canvasView stopWipeAnimation];
    [_canvasView setSourceImage:NULL];
    [self hideTooltip];
    _tooltipView = nil;
    if (_eventMonitor) {
        [NSEvent removeMonitor:_eventMonitor];
        _eventMonitor = nil;
    }
    if (_scrollObserver) {
        [NSNotificationCenter.defaultCenter removeObserver:_scrollObserver];
        _scrollObserver = nil;
    }
    if (_accessibilityObserver) {
        [NSWorkspace.sharedWorkspace.notificationCenter removeObserver:_accessibilityObserver];
        _accessibilityObserver = nil;
    }
    for (SNPScrollMarkupPanel *other in _otherPanels) {
        [other orderOut:nil];
    }
    [_otherPanels removeAllObjects];
    [_panel orderOut:nil];
    _panel = nil;
    _minimapView.content.thumbnail = NULL;
    _minimapView.content.canvasView = nil;
    _minimapView = nil;
    _canvasView = nil;
    _canvasFrameView = nil;
    _toolbarView = nil;
    _styleStripView = nil;
    _redactionStripView = nil;
    _textStyleStripView = nil;
    _fontSizePopupView = nil;
    _fontPickerView = nil;
    _rootView = nil;
    if (_image) {
        CGImageRelease(_image);
        _image = NULL;
    }
    [CATransaction flush];
    [NSCursor.arrowCursor set];
}

- (void)finishWithAction:(SNPMarkupAction)action
                outlines:(NSArray<SNPMarkupOutline *> *)outlines
              redactions:(NSArray<SNPRedactionMark *> *)redactions
         textAnnotations:(NSArray<SNPMarkupTextAnnotation *> *)textAnnotations {
    if (_finished) return;
    _finished = YES;

    CGFloat imageShortSide = MIN(_baseSize.width, _baseSize.height);
    SNPMarkupCompletion completion = _completion;
    _completion = nil;
    id snapshot = (action == SNPMarkupActionCancel) ? nil : (__bridge id)_image;
    [self disposeOverlay];
    if (activeScrollMarkupController == self) {
        activeScrollMarkupController = nil;
    }
    if (completion) {
        completion(action, (__bridge CGImageRef)snapshot, outlines ?: @[], redactions ?: @[], textAnnotations ?: @[],
                   imageShortSide, _displayRegion);
    }
}

- (void)confirm {
    [self closeTextPopups];
    [_canvasView commitActiveTextEditing];
    [self finishWithAction:SNPMarkupActionCopyImage
                  outlines:[_canvasView outlinesForConfirmation]
                redactions:[_canvasView redactionsForConfirmation]
           textAnnotations:[_canvasView textAnnotationsForConfirmation]];
}

- (void)cancelOnRightClickIfEmpty {
    if (_canvasView.hasVisibleMarkup || ![_canvasView activeEditorIsEmpty] ||
        _canvasView.activeTextHasMarkedText || _canvasView.hasMarkupDrag) return;
    [self cancel];
}

- (void)cancel {
    [self closeTextPopups];
    [self finishWithAction:SNPMarkupActionCancel outlines:@[] redactions:@[] textAnnotations:@[]];
}

#ifdef SNP_ENABLE_TEST_SUPPORT
- (SNPScrollMarkupLayout)testLayout { return _layout; }
- (SNPSelectionSizeBadgeView *)testSizeBadgeView { return _sizeBadgeView; }
- (SNPScrollZoomPillView *)testZoomPillView { return _zoomPillView; }
- (SNPScrollCanvasFrameView *)testCanvasFrameView { return _canvasFrameView; }
- (SNPMarkupCanvasView *)testCanvasView { return _canvasView; }
- (SNPScrollMarkupMinimapView *)testMinimapView { return _minimapView; }
- (SNPMarkupToolbarView *)testToolbarView { return _toolbarView; }
- (SNPMarkupStyleStripView *)testStyleStripView { return _styleStripView; }
- (SNPMarkupRedactionStripView *)testRedactionStripView { return _redactionStripView; }
- (SNPMarkupTextStyleStripView *)testTextStyleStripView { return _textStyleStripView; }
- (BOOL)testMinimapOpen { return _minimapOpen; }
- (CGFloat)testPixelsPerPoint { return _pixelsPerPoint; }
- (CGSize)testBaseSize { return _baseSize; }
#endif
@end
