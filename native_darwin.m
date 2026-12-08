#import <AppKit/AppKit.h>
#import <Carbon/Carbon.h>
#import <ImageIO/ImageIO.h>
#import <IOKit/hidsystem/IOLLEvent.h>
#import <QuartzCore/QuartzCore.h>
#import <ScreenCaptureKit/ScreenCaptureKit.h>
#import <zlib.h>
#include <dlfcn.h>
#include <limits.h>
#include <stdlib.h>
#include <string.h>
#include "native.h"
#include "redaction.h"
#include "screenshot_text.h"
#include "selection_markup.h"
#include "_cgo_export.h"

static NSString *SNPLocalized(NSString *english) {
    return [NSBundle.mainBundle localizedStringForKey:english value:english table:nil];
}

char *SNPCopyLocalizedString(const char *english) {
    @autoreleasepool {
        NSString *translation = SNPLocalized([NSString stringWithUTF8String:english]);
        return strdup(translation.UTF8String);
    }
}

typedef struct {
    CGWindowID windowID;
    CGRect quartzBounds;
    CGRect appKitFrame;
    BOOL isMenu;
} SNPWindowEntry;

@interface SNPMarkupCapture : NSObject
@property (nonatomic) CGDirectDisplayID displayID;
@property (nonatomic, strong) id image;
@property (nonatomic, copy) NSString *error;
@end

@implementation SNPMarkupCapture
@end

@interface SNPWindowCatalog : NSObject {
@public
    SNPWindowEntry *entries;
    size_t count;
}
- (instancetype)initWithEntries:(SNPWindowEntry *)items count:(size_t)itemCount;
@end

@implementation SNPWindowCatalog
- (instancetype)initWithEntries:(SNPWindowEntry *)items count:(size_t)itemCount {
    self = [super init];
    if (!self) {
        free(items);
        return nil;
    }
    self->entries = items;
    self->count = itemCount;
    return self;
}

- (void)dealloc {
    free(entries);
}
@end

@interface SNPShareablePrefetch : NSObject
@property (nonatomic, strong) SCShareableContent *content;
@property (nonatomic, strong) NSError *error;
@property (nonatomic) BOOL done;
@property (nonatomic, strong) NSMutableArray<void (^)(SCShareableContent *, NSError *)> *waiters;
@end

@implementation SNPShareablePrefetch
@end

static BOOL selecting;
static BOOL capturing;
static SNPSelectionMode selectionMode;
static SNPSelectionMode hoverMode;
static BOOL windowPressed;
static CGPoint windowPressPoint;
static const CGFloat regionDragThreshold = 3;
static CGWindowID settingsWindowID;
static uint64_t windowCatalogVersion;
static SNPMarkupCapture *activeMarkupCapture;
static SNPWindowCatalog *windowCatalog;
static CGFloat cachedDesktopTop;
static SNPShareablePrefetch *activePrefetch;
static NSArray<NSDictionary *> *frozenMenus;
static NSDictionary<NSNumber *, id> *frozenDisplays;
static NSMenu *trackingMenu;
static CGWindowID highlightedWindow;
static CGRect highlightedFrame;
static BOOL highlightedMenu;
static NSCursor *windowCursor;
static NSSound *captureSound;

static BOOL SelectsWindows(void) {
    return selectionMode != SNPSelectionModeRegion;
}

static NSCursor *SelectionCursor(void) {
    if (hoverMode == SNPSelectionModeAutomatic) return NSCursor.arrowCursor;
    return SelectsWindows() ? windowCursor : NSCursor.crosshairCursor;
}

static NSNumber *DisplayID(NSScreen *screen) {
    return screen.deviceDescription[@"NSScreenNumber"];
}

static NSColor *SelectionAccent(NSAppearance *appearance) {
    NSString *match = [appearance bestMatchFromAppearancesWithNames:@[NSAppearanceNameAqua, NSAppearanceNameDarkAqua]];
    uint32_t rgb = [match isEqualToString:NSAppearanceNameDarkAqua] ? SNP_ACCENT_DARK : SNP_ACCENT_LIGHT;
    return [NSColor colorWithSRGBRed:((rgb >> 16) & 255) / 255.0
                              green:((rgb >> 8) & 255) / 255.0
                               blue:(rgb & 255) / 255.0 alpha:1];
}

@interface SNPSelectionView : NSView
@property BOOL dragging;
@property BOOL moving;
@property(nonatomic) BOOL showsModeGuide;
@property CGPoint anchor;
@property CGPoint pointer;
@property CGPoint moveStart;
@property CGRect moveRect;
@property CGRect selection;
- (void)updateOverlay;
- (void)setFrozenImage:(id)image;
@end

@interface SNPSelectionBadgeView : NSView
@property (nonatomic, strong) NSAttributedString *title;
@property (nonatomic, strong) NSAttributedString *detail;
- (CGFloat)preferredWidth;
@end

@interface SNPSelectionPanel : NSPanel
@end

@implementation SNPSelectionPanel
- (BOOL)canBecomeKeyWindow { return YES; }
- (BOOL)canBecomeMainWindow { return NO; }
@end

static NSMutableDictionary<NSNumber *, SNPSelectionPanel *> *panels;
static void FinishSelection(void);
static void FinishRegionSelection(NSScreen *screen, CGRect region);
static SNPMarkupCapture *BeginMarkupCapture(NSScreen *screen, CGRect selectionFrame);
static void CaptureWindow(CGWindowID windowID, SNPMarkupCapture *capture, SNPShareablePrefetch *prefetch);
static void SetSelectionMode(SNPSelectionMode mode);
static void SetSelectionModeWithCatalog(SNPSelectionMode mode, SNPWindowCatalog *preloadedCatalog);
static void PrefetchShareableContent(void);
static SNPWindowCatalog *ReadWindowCatalog(NSArray<NSDictionary *> *menus, CGFloat desktopTop, CGWindowID settingsID);
static void HighlightWindowAt(CGPoint mouse);
static void ObserveMenuShortcuts(void);
static void FreezeMenuDisplays(SNPSelectionMode mode, NSArray<NSDictionary *> *menus, NSArray<NSScreen *> *screens,
                               SNPWindowCatalog *initialCatalog);

static NSDictionary *GuideTitleAttributes(void) {
    static NSDictionary *attrs;
    static dispatch_once_t once;
    dispatch_once(&once, ^{
        attrs = @{
            NSFontAttributeName: [NSFont systemFontOfSize:13 weight:NSFontWeightSemibold],
            NSForegroundColorAttributeName: NSColor.whiteColor
        };
    });
    return attrs;
}

static NSDictionary *GuideDetailAttributes(void) {
    static NSDictionary *attrs;
    static dispatch_once_t once;
    dispatch_once(&once, ^{
        attrs = @{
            NSFontAttributeName: [NSFont systemFontOfSize:11],
            NSForegroundColorAttributeName: [NSColor colorWithWhite:0.88 alpha:1]
        };
    });
    return attrs;
}

static NSDictionary *SizeBadgeAttributes(void) {
    static NSDictionary *attrs;
    static dispatch_once_t once;
    dispatch_once(&once, ^{
        attrs = @{
            NSFontAttributeName: [NSFont monospacedDigitSystemFontOfSize:11 weight:NSFontWeightMedium],
            NSForegroundColorAttributeName: NSColor.whiteColor
        };
    });
    return attrs;
}

@implementation SNPSelectionBadgeView {
    NSSize _titleSize;
    NSSize _detailSize;
    CGFloat _preferredWidth;
}

- (BOOL)isFlipped { return YES; }

- (void)recomputeMetrics {
    _preferredWidth = _detail ? MAX(234, ceil(_detailSize.width) + 24) : ceil(_titleSize.width) + 16;
}

- (void)setTitle:(NSAttributedString *)title {
    _title = title;
    _titleSize = title ? title.size : NSZeroSize;
    [self recomputeMetrics];
}

- (void)setDetail:(NSAttributedString *)detail {
    _detail = detail;
    _detailSize = detail ? detail.size : NSZeroSize;
    [self recomputeMetrics];
}

- (CGFloat)preferredWidth {
    return _preferredWidth;
}

- (void)drawRect:(NSRect)dirtyRect {
    BOOL guide = _detail != nil;
    CGFloat radius = guide ? 9 : 6;
    [[NSColor colorWithWhite:0.09 alpha:(guide ? 0.94 : 0.92)] setFill];
    [[NSBezierPath bezierPathWithRoundedRect:self.bounds xRadius:radius yRadius:radius] fill];
    if (guide) {
        [_title drawAtPoint:NSMakePoint(round(NSMidX(self.bounds) - _titleSize.width / 2), 7)];
        [_detail drawAtPoint:NSMakePoint(round(NSMidX(self.bounds) - _detailSize.width / 2), 27)];
    } else {
        [_title drawAtPoint:NSMakePoint(8, (NSHeight(self.bounds) - _titleSize.height) / 2)];
    }
}
@end

@implementation SNPSelectionView {
    CALayer *_frozenBackground;
    NSView *_overlay;
    CALayer *_shade[4];
    CALayer *_windowTint;
    CALayer *_shadowOutline;
    CALayer *_accentOutline;
    SNPSelectionBadgeView *_guideBadge;
    SNPSelectionBadgeView *_sizeBadge;
    SNPSelectionMode _guideMode;
    CGColorRef _accentColor;
    CGColorRef _tintColor;
    long _lastPixelWidth;
    long _lastPixelHeight;
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    self.wantsLayer = YES;
    _lastPixelWidth = -1;
    _lastPixelHeight = -1;
    _frozenBackground = [CALayer layer];
    _frozenBackground.contentsGravity = kCAGravityResize;
    [self.layer addSublayer:_frozenBackground];

    // Keep the full-screen surfaces in the compositor. Only the small badges draw pixels.
    _overlay = [[NSView alloc] initWithFrame:self.bounds];
    _overlay.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    CALayer *overlayLayer = [CALayer layer];
    overlayLayer.masksToBounds = YES;
    _overlay.layer = overlayLayer;
    _overlay.wantsLayer = YES;
    [self addSubview:_overlay];
    CGColorRef shadeColor = [NSColor colorWithWhite:0 alpha:0.23].CGColor;
    for (NSUInteger i = 0; i < 4; i++) {
        _shade[i] = [CALayer layer];
        _shade[i].backgroundColor = shadeColor;
        [overlayLayer addSublayer:_shade[i]];
    }
    _windowTint = [CALayer layer];
    [overlayLayer addSublayer:_windowTint];
    _shadowOutline = [CALayer layer];
    _shadowOutline.borderColor = [NSColor colorWithWhite:0 alpha:0.55].CGColor;
    _shadowOutline.borderWidth = 2;
    [overlayLayer addSublayer:_shadowOutline];
    _accentOutline = [CALayer layer];
    [overlayLayer addSublayer:_accentOutline];

    _guideBadge = [[SNPSelectionBadgeView alloc] initWithFrame:NSZeroRect];
    [self addSubview:_guideBadge];
    _sizeBadge = [[SNPSelectionBadgeView alloc] initWithFrame:NSZeroRect];
    [self addSubview:_sizeBadge];
    [self refreshAccentColors];
    [self updateOverlay];
    return self;
}

- (void)dealloc {
    if (_accentColor) CGColorRelease(_accentColor);
    if (_tintColor) CGColorRelease(_tintColor);
}

- (void)refreshAccentColors {
    NSColor *accent = SelectionAccent(self.effectiveAppearance);
    CGColorRef nextAccent = CGColorRetain(accent.CGColor);
    CGColorRef nextTint = CGColorRetain([accent colorWithAlphaComponent:0.20].CGColor);
    if (_accentColor) CGColorRelease(_accentColor);
    if (_tintColor) CGColorRelease(_tintColor);
    _accentColor = nextAccent;
    _tintColor = nextTint;
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    _windowTint.backgroundColor = _tintColor;
    _accentOutline.borderColor = _accentColor;
    [CATransaction commit];
}

- (BOOL)isFlipped { return YES; }
- (BOOL)isOpaque { return NO; }
- (BOOL)acceptsFirstResponder { return YES; }
- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }
- (NSView *)hitTest:(NSPoint)point { return [super hitTest:point] ? self : nil; }

- (void)setShowsModeGuide:(BOOL)showsModeGuide {
    _showsModeGuide = showsModeGuide;
    if (showsModeGuide) _guideBadge.needsDisplay = YES;
}

- (void)setFrozenImage:(id)image {
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    _frozenBackground.frame = self.bounds;
    _frozenBackground.contents = image;
    [CATransaction commit];
}

- (void)setFrameSize:(NSSize)newSize {
    [super setFrameSize:newSize];
    if (_guideBadge) [self updateOverlay];
}

- (void)viewDidChangeEffectiveAppearance {
    [super viewDidChangeEffectiveAppearance];
    if (_guideBadge) {
        [self refreshAccentColors];
        [self updateOverlay];
    }
}

- (void)resetCursorRects {
    [super resetCursorRects];
    [self addCursorRect:self.bounds cursor:SelectionCursor()];
}

- (void)updateTrackingAreas {
    [super updateTrackingAreas];
    for (NSTrackingArea *area in self.trackingAreas) [self removeTrackingArea:area];
    NSTrackingAreaOptions options = NSTrackingMouseMoved | NSTrackingActiveAlways | NSTrackingInVisibleRect;
    [self addTrackingArea:[[NSTrackingArea alloc] initWithRect:NSZeroRect options:options owner:self userInfo:nil]];
}

- (void)mouseMoved:(NSEvent *)event {
    if (selecting && SelectsWindows() && !windowPressed) HighlightWindowAt(NSEvent.mouseLocation);
}

- (void)updateOverlay {
    [CATransaction begin];
    [CATransaction setDisableActions:YES];

    NSRect overlayBounds = _overlay.bounds;
    BOOL hasSelection = !CGRectIsEmpty(self.selection);
    BOOL windowMode = SelectsWindows();
    // Align the common edges of the four rectangles to the same backing pixels.
    CGRect selection = [_overlay convertRect:self.selection fromView:self];
    CGRect hole = CGRectIntersection(overlayBounds, [_overlay backingAlignedRect:selection options:NSAlignAllEdgesNearest]);
    if (CGRectIsEmpty(hole)) {
        _shade[0].frame = overlayBounds;
        for (NSUInteger i = 1; i < 4; i++) _shade[i].frame = CGRectZero;
    } else {
        CGFloat left = CGRectGetMinX(hole), right = CGRectGetMaxX(hole);
        CGFloat bottom = CGRectGetMinY(hole), top = CGRectGetMaxY(hole);
        CGFloat x = NSMinX(overlayBounds), y = NSMinY(overlayBounds);
        _shade[0].frame = CGRectMake(x, y, NSWidth(overlayBounds), bottom - y);
        _shade[1].frame = CGRectMake(x, top, NSWidth(overlayBounds), NSMaxY(overlayBounds) - top);
        _shade[2].frame = CGRectMake(x, bottom, left - x, CGRectGetHeight(hole));
        _shade[3].frame = CGRectMake(right, bottom, NSMaxX(overlayBounds) - right, CGRectGetHeight(hole));
    }

    _shadowOutline.hidden = !hasSelection;
    _accentOutline.hidden = !hasSelection;
    _windowTint.hidden = !hasSelection || !windowMode;
    if (hasSelection) {
        if (windowMode) _windowTint.frame = selection;
        _shadowOutline.frame = CGRectInset(selection, -1.5, -1.5);
        _accentOutline.borderWidth = windowMode ? 2 : 1;
        _accentOutline.frame = windowMode ? selection : CGRectInset(selection, -0.5, -0.5);
    }

    NSRect bounds = self.bounds;
    BOOL showGuide = self.showsModeGuide && !self.dragging;
    _guideBadge.hidden = !showGuide;
    if (showGuide) {
        if (!_guideBadge.title || _guideMode != selectionMode) {
            _guideMode = selectionMode;
            NSString *title;
            NSString *detail;
            switch (selectionMode) {
                case SNPSelectionModeAutomatic:
                    title = SNPLocalized(@"Screenshot");
                    detail = SNPLocalized(@"Click a window · Drag to select an area · Esc to cancel");
                    break;
                case SNPSelectionModeWindow:
                    title = SNPLocalized(@"Window Screenshot");
                    detail = SNPLocalized(@"Click a window · Space to switch modes · Esc to cancel");
                    break;
                case SNPSelectionModeRegion:
                    title = SNPLocalized(@"Area Screenshot");
                    detail = SNPLocalized(@"Drag to select an area · Space to switch modes · Esc to cancel");
                    break;
            }
            _guideBadge.title = [[NSAttributedString alloc] initWithString:title attributes:GuideTitleAttributes()];
            _guideBadge.detail = [[NSAttributedString alloc] initWithString:detail attributes:GuideDetailAttributes()];
            _guideBadge.needsDisplay = YES;
        }
        CGFloat width = _guideBadge.preferredWidth;
        NSRect guideFrame = NSMakeRect(round(NSMidX(bounds) - width / 2), NSMinY(bounds) + 56, width, 48);
        if (!NSEqualRects(_guideBadge.frame, guideFrame)) _guideBadge.frame = guideFrame;
    }

    BOOL showSize = hasSelection && !windowMode;
    _sizeBadge.hidden = !showSize;
    if (showSize) {
        CGRect pixels = [self convertRectToBacking:self.selection];
        long pixelWidth = lround(pixels.size.width);
        long pixelHeight = lround(pixels.size.height);
        if (!_sizeBadge.title || pixelWidth != _lastPixelWidth || pixelHeight != _lastPixelHeight) {
            _lastPixelWidth = pixelWidth;
            _lastPixelHeight = pixelHeight;
            NSString *label = [NSString stringWithFormat:@"%ld × %ld", pixelWidth, pixelHeight];
            _sizeBadge.title = [[NSAttributedString alloc] initWithString:label attributes:SizeBadgeAttributes()];
            _sizeBadge.needsDisplay = YES;
        }
        CGFloat width = _sizeBadge.preferredWidth;
        CGFloat x = MIN(MAX(6, CGRectGetMinX(self.selection)), NSMaxX(bounds) - width - 6);
        CGFloat y = CGRectGetMinY(self.selection) - 28;
        if (y < 6) y = MIN(NSMaxY(bounds) - 26, CGRectGetMaxY(self.selection) + 6);
        NSRect sizeFrame = NSMakeRect(x, y, width, 20);
        if (!NSEqualRects(_sizeBadge.frame, sizeFrame)) _sizeBadge.frame = sizeFrame;
    }
    [CATransaction commit];
}

- (CGPoint)pointForEvent:(NSEvent *)event {
    CGPoint point = [self convertPoint:event.locationInWindow fromView:nil];
    return CGPointMake(MAX(0, MIN(self.bounds.size.width, point.x)),
                       MAX(0, MIN(self.bounds.size.height, point.y)));
}

- (void)mouseDown:(NSEvent *)event {
    if (!selecting) return;
    [self.window makeKeyWindow];
    [self.window makeFirstResponder:self];
    if (selectionMode == SNPSelectionModeWindow) return;
    self.pointer = [self pointForEvent:event];
    self.anchor = self.pointer;
    if (selectionMode == SNPSelectionModeAutomatic) {
        windowPressed = YES;
        windowPressPoint = [self.window convertPointToScreen:event.locationInWindow];
        HighlightWindowAt(windowPressPoint);
        return;
    }
    self.dragging = YES;
    self.moving = NO;
    self.selection = CGRectZero;
    [self updateOverlay];
}

- (void)mouseDragged:(NSEvent *)event {
    if (windowPressed) {
        // Measure before clamping to the display so a drag at its edge is still a drag.
        CGPoint point = [self.window convertPointToScreen:event.locationInWindow];
        if (hypot(point.x - windowPressPoint.x, point.y - windowPressPoint.y) < regionDragThreshold) return;
        self.dragging = YES;
        SetSelectionMode(SNPSelectionModeRegion);
    }
    if (!self.dragging) return;
    self.pointer = [self pointForEvent:event];
    if (self.moving) {
        CGFloat x = self.moveRect.origin.x + self.pointer.x - self.moveStart.x;
        CGFloat y = self.moveRect.origin.y + self.pointer.y - self.moveStart.y;
        self.selection = CGRectMake(MAX(0, MIN(self.bounds.size.width - self.moveRect.size.width, x)),
                                    MAX(0, MIN(self.bounds.size.height - self.moveRect.size.height, y)),
                                    self.moveRect.size.width, self.moveRect.size.height);
    } else {
        self.selection = CGRectMake(MIN(self.anchor.x, self.pointer.x),
                                    MIN(self.anchor.y, self.pointer.y),
                                    fabs(self.pointer.x - self.anchor.x),
                                    fabs(self.pointer.y - self.anchor.y));
    }
    [self updateOverlay];
}

- (void)mouseUp:(NSEvent *)event {
    if (!selecting) return;
    if (windowPressed || self.dragging) [self mouseDragged:event];
    if (SelectsWindows()) {
        if (selectionMode == SNPSelectionModeAutomatic && !windowPressed) return;
        CGPoint releasePoint = [self.window convertPointToScreen:event.locationInWindow];
        CGPoint targetPoint = windowPressed ? windowPressPoint : releasePoint;
        windowPressed = NO;
        // An immediate click can beat the background catalog. Dragging never waits for it.
        if (!windowCatalog) windowCatalog = ReadWindowCatalog(frozenMenus, cachedDesktopTop, settingsWindowID);
        HighlightWindowAt(targetPoint);
        if (highlightedMenu) {
            FinishRegionSelection(self.window.screen, self.selection);
        } else if (highlightedWindow != kCGNullWindowID) {
            CGWindowID target = highlightedWindow;
            SNPShareablePrefetch *prefetch = activePrefetch;
            SNPMarkupCapture *capture = BeginMarkupCapture(self.window.screen, highlightedFrame);
            if (capture) CaptureWindow(target, capture, prefetch);
        } else {
            HighlightWindowAt(releasePoint);
        }
        return;
    }
    if (!self.dragging) return;
    FinishRegionSelection(self.window.screen, self.selection);
}

- (void)rightMouseDown:(NSEvent *)event {
    if (!selecting) return;
    FinishSelection();
    SNPSelectionCancelled();
}

- (void)keyDown:(NSEvent *)event {
    if (event.keyCode == kVK_Escape) {
        [self rightMouseDown:event];
    } else if (event.keyCode == kVK_Space) {
        if (self.dragging) {
            if (!self.moving && !CGRectIsEmpty(self.selection)) {
                self.moving = YES;
                self.moveStart = self.pointer;
                self.moveRect = self.selection;
            }
        } else if (!event.isARepeat && selecting && !windowPressed) {
            SetSelectionMode(SelectsWindows() ? SNPSelectionModeRegion : hoverMode);
        }
    }
}

- (void)keyUp:(NSEvent *)event {
    if (event.keyCode != kVK_Space || !self.moving) return;
    // Continue resizing from the moved anchor, on the original side of the pointer.
    BOOL fromRight = self.anchor.x > self.moveStart.x;
    BOOL fromBottom = self.anchor.y > self.moveStart.y;
    self.anchor = CGPointMake(fromRight ? CGRectGetMaxX(self.selection) : CGRectGetMinX(self.selection),
                              fromBottom ? CGRectGetMaxY(self.selection) : CGRectGetMinY(self.selection));
    self.moving = NO;
}
@end

static void RefreshDesktopTop(void) {
    NSScreen *primary = NSScreen.screens.firstObject;
    if (primary) cachedDesktopTop = CGRectGetMaxY(primary.frame);
}

static void RebuildPanels(void) {
    SNPCancelMarkupEditor();
    if (selecting) {
        FinishSelection();
        SNPSelectionCancelled();
    }
    RefreshDesktopTop();
    NSMutableDictionary *updated = [NSMutableDictionary dictionary];
    for (NSScreen *screen in NSScreen.screens) {
        NSNumber *display = DisplayID(screen);
        if (!display) continue;
        SNPSelectionPanel *panel = panels[display];
        if (!panel) {
            panel = [[SNPSelectionPanel alloc] initWithContentRect:screen.frame
                                                       styleMask:NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel
                                                         backing:NSBackingStoreBuffered defer:NO screen:screen];
            panel.opaque = NO;
            panel.backgroundColor = NSColor.clearColor;
            panel.hasShadow = NO;
            panel.animationBehavior = NSWindowAnimationBehaviorNone;
            panel.hidesOnDeactivate = NO;
            panel.acceptsMouseMovedEvents = YES;
            panel.level = NSScreenSaverWindowLevel;
            panel.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces |
                                       NSWindowCollectionBehaviorFullScreenAuxiliary |
                                       NSWindowCollectionBehaviorStationary |
                                       NSWindowCollectionBehaviorIgnoresCycle;
            panel.contentView = [[SNPSelectionView alloc] initWithFrame:NSMakeRect(0, 0, screen.frame.size.width, screen.frame.size.height)];
        }
        [panel setFrame:screen.frame display:NO];
        updated[display] = panel;
    }
    panels = updated;
}

static NSSound *LoadCaptureSound(void) {
    // CoreAudio's screenshot sound is outside the directories searched by soundNamed:.
    NSString *soundPath = @"/System/Library/Components/CoreAudio.component/Contents/SharedSupport/SystemSounds/system/Screen Capture.aif";
    NSSound *sound = [[NSSound alloc] initWithContentsOfFile:soundPath byReference:NO];
    return sound ?: [NSSound soundNamed:@"Pop"];
}

void SNPPrepare(void) {
    // MyGo installs its default macOS menu before the ready callback.
    NSMenu *appMenu = NSApp.mainMenu.itemArray.firstObject.submenu;
    for (NSMenuItem *item in appMenu.itemArray) {
        if (item.action != @selector(orderFrontStandardAboutPanel:)) continue;
        [appMenu removeItem:item];
        if (appMenu.itemArray.firstObject.isSeparatorItem) [appMenu removeItemAtIndex:0];
        break;
    }

    ObserveMenuShortcuts();
    (void)NSCursor.crosshairCursor;
    NSImage *camera = [NSImage imageWithSystemSymbolName:@"camera.fill" accessibilityDescription:nil];
    if (camera) {
        camera.size = NSMakeSize(22, 22);
        windowCursor = [[NSCursor alloc] initWithImage:camera hotSpot:NSMakePoint(11, 11)];
    }
    if (!windowCursor) windowCursor = NSCursor.crosshairCursor;
    RebuildPanels();
    // Warm up the WindowServer window-list connection off the main thread so the
    // first screenshot shortcut avoids a ~70 ms cold IPC stall.
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_UTILITY, 0), ^{
        CFArrayRef warm = CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly |
                                                     kCGWindowListExcludeDesktopElements, kCGNullWindowID);
        if (warm) CFRelease(warm);
    });
    dispatch_async(dispatch_get_main_queue(), ^{
        if (!captureSound) captureSound = LoadCaptureSound();
    });
    [NSNotificationCenter.defaultCenter addObserverForName:NSApplicationDidChangeScreenParametersNotification
                                                     object:NSApp queue:nil usingBlock:^(NSNotification *note) {
        SNPHideLargePreview();
        RebuildPanels();
    }];
    [[[NSWorkspace sharedWorkspace] notificationCenter] addObserverForName:NSWorkspaceActiveSpaceDidChangeNotification
                                                                     object:nil queue:NSOperationQueue.mainQueue
                                                                 usingBlock:^(NSNotification *note) {
        SNPHideLargePreview();
        SNPCancelMarkupEditor();
        if (selecting) {
            FinishSelection();
            SNPSelectionCancelled();
        }
    }];
}

void SNPPlayCaptureSound(void) {
    if (!captureSound) captureSound = LoadCaptureSound();
    if (captureSound.isPlaying) [captureSound stop];
    [captureSound play];
}

int SNPHasCaptureAccess(void) { return CGPreflightScreenCaptureAccess(); }

void SNPRequestCaptureAccess(void) {
    // Let the privacy prompt run after the current MyGo input callback finishes.
    dispatch_async(dispatch_get_main_queue(), ^{ CGRequestScreenCaptureAccess(); });
}

void SNPOpenCaptureSettings(void) {
    NSURL *url = [NSURL URLWithString:@"x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture"];
    [NSWorkspace.sharedWorkspace openURL:url];
}

static CGRect WindowBounds(NSDictionary *window) {
    CGRect bounds;
    return CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)window[(id)kCGWindowBounds], &bounds)
        ? bounds : CGRectZero;
}

static SNPWindowCatalog *BuildWindowCatalog(NSArray<NSDictionary *> *windows, NSArray<NSDictionary *> *menus,
                                           CGFloat desktopTop, CGWindowID settingsID) {
    size_t capacity = menus.count + windows.count;
    SNPWindowEntry *entries = capacity ? malloc(sizeof(SNPWindowEntry) * capacity) : NULL;
    size_t count = 0;
    if (entries) {
        for (NSDictionary *menu in menus) {
            CGRect bounds = WindowBounds(menu);
            if (CGRectIsEmpty(bounds)) continue;
            entries[count++] = (SNPWindowEntry){
                .windowID = [menu[(id)kCGWindowNumber] unsignedIntValue],
                .quartzBounds = bounds,
                .appKitFrame = CGRectMake(bounds.origin.x, desktopTop - CGRectGetMaxY(bounds),
                                          bounds.size.width, bounds.size.height),
                .isMenu = YES,
            };
        }
        pid_t myPID = getpid();
        for (NSDictionary *window in windows) {
            CGWindowID windowID = [window[(id)kCGWindowNumber] unsignedIntValue];
            BOOL isSettings = settingsID != kCGNullWindowID && windowID == settingsID;
            if (([window[(id)kCGWindowOwnerPID] intValue] == myPID && !isSettings) ||
                [window[(id)kCGWindowLayer] intValue] != 0 ||
                [window[(id)kCGWindowAlpha] doubleValue] <= 0) continue;
            CGRect bounds = WindowBounds(window);
            if (bounds.size.width < 24 || bounds.size.height < 24) continue;
            entries[count++] = (SNPWindowEntry){
                .windowID = windowID,
                .quartzBounds = bounds,
                .appKitFrame = CGRectMake(bounds.origin.x, desktopTop - CGRectGetMaxY(bounds),
                                          bounds.size.width, bounds.size.height),
                .isMenu = NO,
            };
        }
    }
    return [[SNPWindowCatalog alloc] initWithEntries:entries count:count];
}

static SNPWindowCatalog *ReadWindowCatalog(NSArray<NSDictionary *> *menus, CGFloat desktopTop, CGWindowID settingsID) {
    NSArray *windows = CFBridgingRelease(CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly |
                                      kCGWindowListExcludeDesktopElements, kCGNullWindowID));
    return BuildWindowCatalog(windows, menus, desktopTop, settingsID);
}

#ifdef SNP_ENABLE_TEST_SUPPORT
uint32_t SNPTestFrontWindow(const SNPWindowCatalogTestWindow *windows, size_t count, uint32_t settingsID) {
    @autoreleasepool {
        NSMutableArray<NSDictionary *> *onScreen = [NSMutableArray arrayWithCapacity:count];
        id bounds = CFBridgingRelease(CGRectCreateDictionaryRepresentation(CGRectMake(0, 0, 640, 480)));
        for (size_t i = 0; i < count; i++) {
            [onScreen addObject:@{
                (id)kCGWindowNumber: @(windows[i].windowID),
                (id)kCGWindowOwnerPID: @(windows[i].ownProcess ? getpid() : 0),
                (id)kCGWindowLayer: @(windows[i].layer),
                (id)kCGWindowAlpha: @1,
                (id)kCGWindowBounds: bounds,
            }];
        }
        SNPWindowCatalog *catalog = BuildWindowCatalog(onScreen, nil, 800, settingsID);
        return catalog && catalog->count ? catalog->entries[0].windowID : kCGNullWindowID;
    }
}
#endif

static void PrefetchShareableContent(void) {
    if (!@available(macOS 14.0, *)) return;
    if (!selecting || activePrefetch || !CGPreflightScreenCaptureAccess()) return;
    SNPShareablePrefetch *prefetch = [[SNPShareablePrefetch alloc] init];
    prefetch.waiters = [NSMutableArray array];
    activePrefetch = prefetch;
    [SCShareableContent getShareableContentExcludingDesktopWindows:YES onScreenWindowsOnly:YES
        completionHandler:^(SCShareableContent *content, NSError *error) {
        dispatch_async(dispatch_get_main_queue(), ^{
            prefetch.content = content;
            prefetch.error = error;
            prefetch.done = YES;
            NSArray<void (^)(SCShareableContent *, NSError *)> *waiters = [prefetch.waiters copy];
            [prefetch.waiters removeAllObjects];
            for (void (^waiter)(SCShareableContent *, NSError *) in waiters) {
                waiter(content, error);
            }
        });
    }];
}

static void ShowSelection(SNPSelectionMode mode, SNPWindowCatalog *initialCatalog) {
    RefreshDesktopTop();
    hoverMode = mode == SNPSelectionModeAutomatic ? SNPSelectionModeAutomatic : SNPSelectionModeWindow;
    selecting = YES;
    CGPoint pointer = NSEvent.mouseLocation;
    NSArray<SNPSelectionPanel *> *visiblePanels = panels.allValues;
    SNPSelectionPanel *active = nil;
    for (SNPSelectionPanel *panel in visiblePanels) {
        if (CGRectContainsPoint(panel.frame, pointer)) active = panel;
    }
    if (!active) active = visiblePanels.firstObject;
    for (NSNumber *display in panels) {
        SNPSelectionPanel *panel = panels[display];
        SNPSelectionView *view = (SNPSelectionView *)panel.contentView;
        [view setFrozenImage:frozenDisplays[display]];
        view.dragging = NO;
        view.moving = NO;
        view.showsModeGuide = panel == active;
    }
    SetSelectionModeWithCatalog(mode, initialCatalog);
    for (SNPSelectionPanel *panel in visiblePanels) [panel orderFrontRegardless];
    [active makeKeyWindow];
    [active makeFirstResponder:active.contentView];
    if (SelectsWindows()) PrefetchShareableContent();
}

void SNPBeginSelection(bool fromShortcut, SNPSelectionMode mode, uintptr_t settingsHandle) {
    if (selecting || capturing || panels.count == 0) {
        SNPSelectionCancelled();
        return;
    }

    // Resolve Settings before the shortcut path takes its first window snapshot.
    NSWindow *settingsWindow = (__bridge NSWindow *)(void *)settingsHandle;
    NSInteger number = settingsWindow.windowNumber;
    settingsWindowID = number > 0 ? (CGWindowID)number : kCGNullWindowID;

    if (fromShortcut) {
        RefreshDesktopTop();
        NSArray *windows = CFBridgingRelease(CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly |
                                            kCGWindowListExcludeDesktopElements, kCGNullWindowID));
        NSMutableArray<NSDictionary *> *menus = [NSMutableArray array];
        NSMutableOrderedSet<NSScreen *> *screens = [NSMutableOrderedSet orderedSet];
        NSArray<NSScreen *> *activeScreens = nil;
        CGRect *displayBounds = NULL;
        for (NSDictionary *window in windows) {
            if ([window[(id)kCGWindowLayer] intValue] != NSPopUpMenuWindowLevel ||
                [window[(id)kCGWindowAlpha] doubleValue] <= 0) continue;
            CGRect bounds = WindowBounds(window);
            if (CGRectIsEmpty(bounds)) continue;
            [menus addObject:window];
            if (!activeScreens) {
                activeScreens = NSScreen.screens;
                displayBounds = activeScreens.count ? malloc(sizeof(CGRect) * activeScreens.count) : NULL;
                for (NSUInteger i = 0; i < activeScreens.count && displayBounds; i++) {
                    displayBounds[i] = CGDisplayBounds(DisplayID(activeScreens[i]).unsignedIntValue);
                }
            }
            for (NSUInteger i = 0; i < activeScreens.count && displayBounds; i++) {
                if (CGRectIntersectsRect(bounds, displayBounds[i])) {
                    [screens addObject:activeScreens[i]];
                }
            }
        }
        free(displayBounds);
        if (trackingMenu && !screens.count) {
            // AppKit can begin tracking before the menu window appears in the window list.
            if (!activeScreens) activeScreens = NSScreen.screens;
            CGPoint pointer = NSEvent.mouseLocation;
            for (NSScreen *screen in activeScreens) {
                if (CGRectContainsPoint(screen.frame, pointer)) {
                    [screens addObject:screen];
                    break;
                }
            }
            if (!screens.count && NSScreen.mainScreen) [screens addObject:NSScreen.mainScreen];
        }
        SNPWindowCatalog *initialCatalog = BuildWindowCatalog(windows, menus, cachedDesktopTop, settingsWindowID);
        if (screens.count) {
            FreezeMenuDisplays(mode, menus, screens.array, initialCatalog);
            return;
        }
        ShowSelection(mode, initialCatalog);
        return;
    }
    ShowSelection(mode, nil);
}

static void ResetSelectionState(void) {
    selecting = NO;
    selectionMode = SNPSelectionModeRegion;
    windowPressed = NO;
    windowCatalogVersion++;
    windowCatalog = nil;
    activePrefetch = nil;
    frozenMenus = nil;
    frozenDisplays = nil;
    highlightedWindow = kCGNullWindowID;
}

static void FinishSelection(void) {
    ResetSelectionState();
    for (NSNumber *display in panels) {
        SNPSelectionPanel *panel = panels[display];
        [panel orderOut:nil];
        [(SNPSelectionView *)panel.contentView setFrozenImage:nil];
    }
    [CATransaction flush];
    [NSCursor.arrowCursor set];
}

static BOOL LookupWindowAt(CGPoint mouse, CGWindowID *outWindow, CGRect *outFrame, BOOL *outIsMenu) {
    *outWindow = kCGNullWindowID;
    *outFrame = CGRectZero;
    *outIsMenu = NO;
    if (!windowCatalog || windowCatalog->count == 0) return NO;
    CGPoint quartzPoint = CGPointMake(mouse.x, cachedDesktopTop - mouse.y);
    const SNPWindowEntry *entries = windowCatalog->entries;
    size_t count = windowCatalog->count;
    for (size_t i = 0; i < count; i++) {
        if (!CGRectContainsPoint(entries[i].quartzBounds, quartzPoint)) continue;
        *outWindow = entries[i].windowID;
        *outFrame = entries[i].appKitFrame;
        *outIsMenu = entries[i].isMenu;
        return YES;
    }
    return NO;
}

static CGRect PanelSelectionForFrame(CGRect frame, CGRect panelFrame) {
    if (CGRectIsEmpty(frame) || !CGRectIntersectsRect(frame, panelFrame)) return CGRectZero;
    return CGRectMake(CGRectGetMinX(frame) - CGRectGetMinX(panelFrame),
                      CGRectGetMaxY(panelFrame) - CGRectGetMaxY(frame),
                      frame.size.width, frame.size.height);
}

static void HighlightWindowAt(CGPoint mouse) {
    if (!windowCatalog) return;
    CGWindowID candidate = kCGNullWindowID;
    CGRect frame = CGRectZero;
    BOOL isMenu = NO;
    LookupWindowAt(mouse, &candidate, &frame, &isMenu);
    if (highlightedWindow == candidate && CGRectEqualToRect(highlightedFrame, frame)) return;
    highlightedWindow = candidate;
    highlightedFrame = frame;
    highlightedMenu = isMenu;

    for (NSNumber *display in panels) {
        SNPSelectionPanel *panel = panels[display];
        SNPSelectionView *view = (SNPSelectionView *)panel.contentView;
        CGRect nextSelection = PanelSelectionForFrame(frame, panel.frame);
        if (!CGRectEqualToRect(view.selection, nextSelection)) {
            view.selection = nextSelection;
            [view updateOverlay];
        }
    }
}

static void SetSelectionModeWithCatalog(SNPSelectionMode mode, SNPWindowCatalog *preloadedCatalog) {
    selectionMode = mode;
    windowPressed = NO;
    uint64_t version = ++windowCatalogVersion;
    windowCatalog = SelectsWindows() ? preloadedCatalog : nil;
    highlightedWindow = kCGNullWindowID;
    highlightedFrame = CGRectZero;
    highlightedMenu = NO;
    if (SelectsWindows() && windowCatalog) {
        LookupWindowAt(NSEvent.mouseLocation, &highlightedWindow, &highlightedFrame, &highlightedMenu);
    }
    for (NSNumber *display in panels) {
        SNPSelectionPanel *panel = panels[display];
        SNPSelectionView *view = (SNPSelectionView *)panel.contentView;
        view.selection = PanelSelectionForFrame(highlightedFrame, panel.frame);
        [view updateOverlay];
        [panel invalidateCursorRectsForView:view];
    }
    [SelectionCursor() set];
    if (!SelectsWindows()) return;
    if (windowCatalog) return;

    // CGWindowList is in front-to-back order. Read it only in window mode
    // and off the main queue so the first selection frame stays fast.
    NSArray<NSDictionary *> *menus = frozenMenus;
    CGFloat desktopTop = cachedDesktopTop;
    CGWindowID settingsID = settingsWindowID;
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INTERACTIVE, 0), ^{
        SNPWindowCatalog *eligible = ReadWindowCatalog(menus, desktopTop, settingsID);
        dispatch_async(dispatch_get_main_queue(), ^{
            if (!selecting || version != windowCatalogVersion || windowCatalog) return;
            windowCatalog = eligible;
            HighlightWindowAt(windowPressed ? windowPressPoint : NSEvent.mouseLocation);
        });
    });
}

static void SetSelectionMode(SNPSelectionMode mode) {
    SetSelectionModeWithCatalog(mode, nil);
    if (SelectsWindows()) PrefetchShareableContent();
}

static int WritePNGDataToClipboard(NSData *png) {
    if (png.length == 0) return 0;
    NSPasteboardItem *item = [[NSPasteboardItem alloc] init];
    if (![item setData:png forType:NSPasteboardTypePNG]) return 0;
    NSPasteboard *board = NSPasteboard.generalPasteboard;
    [board clearContents];
    return [board writeObjects:@[item]] ? 1 : 0;
}

static void AppendBE32(NSMutableData *data, uint32_t value) {
    uint8_t bytes[4] = {
        (uint8_t)((value >> 24) & 0xFF),
        (uint8_t)((value >> 16) & 0xFF),
        (uint8_t)((value >> 8) & 0xFF),
        (uint8_t)(value & 0xFF),
    };
    [data appendBytes:bytes length:4];
}

static void AppendPNGChunk(NSMutableData *data, const char type[4], const void *payload, uint32_t length) {
    AppendBE32(data, length);
    [data appendBytes:type length:4];
    if (length > 0) [data appendBytes:payload length:length];
    uLong crc = crc32(0L, Z_NULL, 0);
    crc = crc32(crc, (const Bytef *)type, 4);
    if (length > 0) crc = crc32(crc, (const Bytef *)payload, length);
    AppendBE32(data, (uint32_t)crc);
}

static NSData *ImageIOPNGData(CGImageRef image) {
    NSMutableData *data = [NSMutableData data];
    CGImageDestinationRef writer = CGImageDestinationCreateWithData((__bridge CFMutableDataRef)data,
                                                                     CFSTR("public.png"), 1, NULL);
    if (!writer) return nil;
    CGImageDestinationAddImage(writer, image, NULL);
    BOOL ok = CGImageDestinationFinalize(writer);
    CFRelease(writer);
    return ok ? data : nil;
}

typedef struct {
    int rOff, gOff, bOff, aOff;
    BOOL isOpaque;
    BOOL isPremultiplied;
} SNPPixelLayout;

static BOOL Resolve32BitPixelLayout(CGBitmapInfo bitmapInfo, SNPPixelLayout *out) {
    if (bitmapInfo & kCGBitmapFloatComponents) return NO;
    CGBitmapInfo order = bitmapInfo & kCGBitmapByteOrderMask;
    CGImageAlphaInfo alpha = bitmapInfo & kCGBitmapAlphaInfoMask;
    if (order == kCGBitmapByteOrder32Little) {
        switch (alpha) {
            case kCGImageAlphaNoneSkipFirst:
                *out = (SNPPixelLayout){2, 1, 0, -1, YES, NO}; return YES;
            case kCGImageAlphaPremultipliedFirst:
                *out = (SNPPixelLayout){2, 1, 0, 3, NO, YES}; return YES;
            case kCGImageAlphaFirst:
                *out = (SNPPixelLayout){2, 1, 0, 3, NO, NO}; return YES;
            case kCGImageAlphaNoneSkipLast:
                *out = (SNPPixelLayout){3, 2, 1, -1, YES, NO}; return YES;
            case kCGImageAlphaPremultipliedLast:
                *out = (SNPPixelLayout){3, 2, 1, 0, NO, YES}; return YES;
            case kCGImageAlphaLast:
                *out = (SNPPixelLayout){3, 2, 1, 0, NO, NO}; return YES;
            default:
                return NO;
        }
    }
    if (order == kCGBitmapByteOrder32Big || order == kCGBitmapByteOrderDefault) {
        switch (alpha) {
            case kCGImageAlphaNoneSkipLast:
                *out = (SNPPixelLayout){0, 1, 2, -1, YES, NO}; return YES;
            case kCGImageAlphaPremultipliedLast:
                *out = (SNPPixelLayout){0, 1, 2, 3, NO, YES}; return YES;
            case kCGImageAlphaLast:
                *out = (SNPPixelLayout){0, 1, 2, 3, NO, NO}; return YES;
            case kCGImageAlphaNoneSkipFirst:
                *out = (SNPPixelLayout){1, 2, 3, -1, YES, NO}; return YES;
            case kCGImageAlphaPremultipliedFirst:
                *out = (SNPPixelLayout){1, 2, 3, 0, NO, YES}; return YES;
            case kCGImageAlphaFirst:
                *out = (SNPPixelLayout){1, 2, 3, 0, NO, NO}; return YES;
            default:
                return NO;
        }
    }
    return NO;
}

typedef struct {
    uint8_t *buf;
    size_t len;
    uLong adler;
    size_t rawLen;
    BOOL ok;
} SNPPNGStripe;

static NSData *FastPNGData(CGImageRef image) {
    size_t width = CGImageGetWidth(image);
    size_t height = CGImageGetHeight(image);
    if (width == 0 || height == 0 || width > 32768 || height > 32768) return nil;
    if (CGImageGetBitsPerComponent(image) != 8 || CGImageGetBitsPerPixel(image) != 32 ||
        CGImageGetDecode(image) != NULL) return nil;

    CGColorSpaceRef colorSpace = CGImageGetColorSpace(image);
    if (colorSpace && CGColorSpaceGetModel(colorSpace) != kCGColorSpaceModelRGB) return nil;

    SNPPixelLayout layout;
    if (!Resolve32BitPixelLayout(CGImageGetBitmapInfo(image), &layout)) return nil;

    size_t srcBpr = CGImageGetBytesPerRow(image);
    if (srcBpr < width * 4) return nil;
    CGDataProviderRef provider = CGImageGetDataProvider(image);
    if (!provider) return nil;
    CFDataRef rawData = CGDataProviderCopyData(provider);
    if (!rawData) return nil;
    size_t requiredBytes = (height - 1) * srcBpr + width * 4;
    if ((size_t)CFDataGetLength(rawData) < requiredBytes) {
        CFRelease(rawData);
        return nil;
    }

    const uint8_t *base = CFDataGetBytePtr(rawData);
    size_t bpp = layout.isOpaque ? 3 : 4;
    size_t rowBytes = 1 + width * bpp;
    size_t stripes = 1;
    if (width * height >= 128 * 1024 && height >= 64) {
        NSUInteger cores = NSProcessInfo.processInfo.activeProcessorCount;
        size_t maxStripes = MIN((size_t)8, MAX((size_t)1, (size_t)cores));
        stripes = MIN(maxStripes, MAX((size_t)1, height / 64));
    }

    SNPPNGStripe *outs = calloc(stripes, sizeof(SNPPNGStripe));
    if (!outs) {
        CFRelease(rawData);
        return nil;
    }

    BOOL fastBGRAOpaque = layout.isOpaque && layout.rOff == 2 && layout.gOff == 1 && layout.bOff == 0;
    BOOL fastBGRAPremul = !layout.isOpaque && layout.isPremultiplied &&
                          layout.rOff == 2 && layout.gOff == 1 && layout.bOff == 0 && layout.aOff == 3;

    void (^encodeStripe)(size_t) = ^(size_t s) {
        size_t y0 = (height * s) / stripes;
        size_t y1 = (height * (s + 1)) / stripes;
        size_t rows = y1 - y0;
        size_t rawLen = rowBytes * rows;
        if (rawLen > (size_t)UINT32_MAX) return;
        uint8_t *filtered = malloc(rawLen);
        if (!filtered) return;

        if (fastBGRAOpaque) {
            for (size_t i = 0; i < rows; i++) {
                const uint8_t *src = base + (y0 + i) * srcBpr;
                uint8_t *f = filtered + i * rowBytes;
                f[0] = 1; // Sub filter
                uint8_t *dst = f + 1;
                uint8_t pr = 0, pg = 0, pb = 0;
                for (size_t x = 0; x < width; x++) {
                    uint8_t b = src[0], g = src[1], r = src[2];
                    dst[0] = (uint8_t)(r - pr);
                    dst[1] = (uint8_t)(g - pg);
                    dst[2] = (uint8_t)(b - pb);
                    pr = r; pg = g; pb = b;
                    src += 4;
                    dst += 3;
                }
            }
        } else if (fastBGRAPremul) {
            for (size_t i = 0; i < rows; i++) {
                const uint8_t *src = base + (y0 + i) * srcBpr;
                uint8_t *f = filtered + i * rowBytes;
                f[0] = 1; // Sub filter
                uint8_t *dst = f + 1;
                uint8_t pr = 0, pg = 0, pb = 0, pa = 0;
                for (size_t x = 0; x < width; x++) {
                    uint8_t b = src[0], g = src[1], r = src[2], a = src[3];
                    if (a == 0) {
                        r = 0; g = 0; b = 0;
                    } else if (a < 255) {
                        uint32_t half = a >> 1;
                        r = (uint8_t)MIN(255u, ((uint32_t)r * 255u + half) / a);
                        g = (uint8_t)MIN(255u, ((uint32_t)g * 255u + half) / a);
                        b = (uint8_t)MIN(255u, ((uint32_t)b * 255u + half) / a);
                    }
                    dst[0] = (uint8_t)(r - pr);
                    dst[1] = (uint8_t)(g - pg);
                    dst[2] = (uint8_t)(b - pb);
                    dst[3] = (uint8_t)(a - pa);
                    pr = r; pg = g; pb = b; pa = a;
                    src += 4;
                    dst += 4;
                }
            }
        } else if (layout.isOpaque) {
            for (size_t i = 0; i < rows; i++) {
                const uint8_t *src = base + (y0 + i) * srcBpr;
                uint8_t *f = filtered + i * rowBytes;
                f[0] = 1;
                uint8_t *dst = f + 1;
                uint8_t pr = 0, pg = 0, pb = 0;
                for (size_t x = 0; x < width; x++) {
                    uint8_t r = src[layout.rOff], g = src[layout.gOff], b = src[layout.bOff];
                    dst[0] = (uint8_t)(r - pr);
                    dst[1] = (uint8_t)(g - pg);
                    dst[2] = (uint8_t)(b - pb);
                    pr = r; pg = g; pb = b;
                    src += 4;
                    dst += 3;
                }
            }
        } else {
            for (size_t i = 0; i < rows; i++) {
                const uint8_t *src = base + (y0 + i) * srcBpr;
                uint8_t *f = filtered + i * rowBytes;
                f[0] = 1;
                uint8_t *dst = f + 1;
                uint8_t pr = 0, pg = 0, pb = 0, pa = 0;
                for (size_t x = 0; x < width; x++) {
                    uint8_t r = src[layout.rOff], g = src[layout.gOff], b = src[layout.bOff], a = src[layout.aOff];
                    if (layout.isPremultiplied) {
                        if (a == 0) {
                            r = 0; g = 0; b = 0;
                        } else if (a < 255) {
                            uint32_t half = a >> 1;
                            r = (uint8_t)MIN(255u, ((uint32_t)r * 255u + half) / a);
                            g = (uint8_t)MIN(255u, ((uint32_t)g * 255u + half) / a);
                            b = (uint8_t)MIN(255u, ((uint32_t)b * 255u + half) / a);
                        }
                    }
                    dst[0] = (uint8_t)(r - pr);
                    dst[1] = (uint8_t)(g - pg);
                    dst[2] = (uint8_t)(b - pb);
                    dst[3] = (uint8_t)(a - pa);
                    pr = r; pg = g; pb = b; pa = a;
                    src += 4;
                    dst += 4;
                }
            }
        }

        uLong adler = adler32(1L, filtered, (uInt)rawLen);
        z_stream zs;
        memset(&zs, 0, sizeof(zs));
        if (deflateInit2(&zs, 2, Z_DEFLATED, -15, 8, Z_DEFAULT_STRATEGY) != Z_OK) {
            free(filtered);
            return;
        }
        uLong bound = deflateBound(&zs, (uLong)rawLen) + 16;
        uint8_t *comp = malloc(bound);
        if (!comp) {
            deflateEnd(&zs);
            free(filtered);
            return;
        }
        zs.next_in = filtered;
        zs.avail_in = (uInt)rawLen;
        zs.next_out = comp;
        zs.avail_out = (uInt)bound;
        BOOL isLast = (s == stripes - 1);
        int zret = deflate(&zs, isLast ? Z_FINISH : Z_SYNC_FLUSH);
        BOOL ok = (isLast ? (zret == Z_STREAM_END) : (zret == Z_OK)) && zs.avail_in == 0;
        size_t compLen = zs.total_out;
        deflateEnd(&zs);
        free(filtered);
        if (!ok) {
            free(comp);
            return;
        }
        outs[s] = (SNPPNGStripe){comp, compLen, adler, rawLen, YES};
    };

    if (stripes == 1) {
        encodeStripe(0);
    } else {
        dispatch_apply(stripes, dispatch_get_global_queue(QOS_CLASS_USER_INTERACTIVE, 0), encodeStripe);
    }
    CFRelease(rawData);

    BOOL allOK = YES;
    size_t idatLen = 2 + 4; // zlib header + Adler-32 trailer
    uLong totalAdler = 1L;
    for (size_t s = 0; s < stripes; s++) {
        if (!outs[s].ok) {
            allOK = NO;
            break;
        }
        idatLen += outs[s].len;
        totalAdler = adler32_combine(totalAdler, outs[s].adler, (z_off_t)outs[s].rawLen);
    }
    if (!allOK || idatLen > (size_t)UINT32_MAX) {
        for (size_t s = 0; s < stripes; s++) free(outs[s].buf);
        free(outs);
        return nil;
    }

    NSMutableData *png = [NSMutableData dataWithCapacity:idatLen + 256];
    static const uint8_t signature[8] = {137, 80, 78, 71, 13, 10, 26, 10};
    [png appendBytes:signature length:8];
    uint8_t ihdr[13] = {
        (uint8_t)((width >> 24) & 0xFF), (uint8_t)((width >> 16) & 0xFF),
        (uint8_t)((width >> 8) & 0xFF), (uint8_t)(width & 0xFF),
        (uint8_t)((height >> 24) & 0xFF), (uint8_t)((height >> 16) & 0xFF),
        (uint8_t)((height >> 8) & 0xFF), (uint8_t)(height & 0xFF),
        8, (uint8_t)(layout.isOpaque ? 2 : 6), 0, 0, 0
    };
    AppendPNGChunk(png, "IHDR", ihdr, 13);

    if (colorSpace) {
        CFStringRef csName = CGColorSpaceGetName(colorSpace);
        if (csName && CFEqual(csName, kCGColorSpaceSRGB)) {
            uint8_t intent = 0;
            AppendPNGChunk(png, "sRGB", &intent, 1);
        } else {
            CFDataRef icc = CGColorSpaceCopyICCData(colorSpace);
            if (icc) {
                CFIndex iccLen = CFDataGetLength(icc);
                if (iccLen > 0 && iccLen < 4 * 1024 * 1024) {
                    uLongf zLen = compressBound((uLong)iccLen);
                    static const char profileName[] = "ICC Profile";
                    size_t headerLen = sizeof(profileName) + 1; // name + NUL + compression method 0
                    uint8_t *iccp = malloc(headerLen + zLen);
                    if (iccp) {
                        memcpy(iccp, profileName, sizeof(profileName));
                        iccp[sizeof(profileName)] = 0;
                        if (compress2(iccp + headerLen, &zLen, CFDataGetBytePtr(icc), (uLong)iccLen, 6) == Z_OK) {
                            AppendPNGChunk(png, "iCCP", iccp, (uint32_t)(headerLen + zLen));
                        }
                        free(iccp);
                    }
                }
                CFRelease(icc);
            }
        }
    }

    AppendBE32(png, (uint32_t)idatLen);
    [png appendBytes:"IDAT" length:4];
    uLong idatCRC = crc32(0L, Z_NULL, 0);
    idatCRC = crc32(idatCRC, (const Bytef *)"IDAT", 4);
    // Standard zlib header for deflate, 32K window, fast compression (0x785E % 31 == 0).
    static const uint8_t zlibHeader[2] = {0x78, 0x5E};
    [png appendBytes:zlibHeader length:2];
    idatCRC = crc32(idatCRC, zlibHeader, 2);
    for (size_t s = 0; s < stripes; s++) {
        [png appendBytes:outs[s].buf length:outs[s].len];
        idatCRC = crc32(idatCRC, outs[s].buf, (uInt)outs[s].len);
        free(outs[s].buf);
    }
    free(outs);
    uint8_t adlerBytes[4] = {
        (uint8_t)((totalAdler >> 24) & 0xFF),
        (uint8_t)((totalAdler >> 16) & 0xFF),
        (uint8_t)((totalAdler >> 8) & 0xFF),
        (uint8_t)(totalAdler & 0xFF),
    };
    [png appendBytes:adlerBytes length:4];
    idatCRC = crc32(idatCRC, adlerBytes, 4);
    AppendBE32(png, (uint32_t)idatCRC);
    AppendPNGChunk(png, "IEND", NULL, 0);
    return png;
}

static NSData *PNGData(CGImageRef image) {
    NSData *fast = FastPNGData(image);
    return fast ?: ImageIOPNGData(image);
}

static BOOL DrawMarkupOutline(CGContextRef context, CGColorSpaceRef sRGB, CGSize imageSize,
                              CGFloat pixelsPerPoint, SNPMarkupOutline *outline) {
    if (!isfinite(outline.strokeWidth) || outline.strokeWidth <= 0) return NO;

    // The editor uses top-left coordinates; Quartz draws from the lower-left.
    CGRect bounds = outline.bounds;
    CGFloat x = floor(CGRectGetMinX(bounds) * imageSize.width);
    CGFloat y = imageSize.height - ceil(CGRectGetMaxY(bounds) * imageSize.height);
    CGFloat w = ceil(CGRectGetMaxX(bounds) * imageSize.width) - x;
    CGFloat h = imageSize.height - floor(CGRectGetMinY(bounds) * imageSize.height) - y;
    CGFloat stroke = MIN(ceil(MIN(w, h) / 2), MAX(1, round(pixelsPerPoint * outline.strokeWidth)));
    uint32_t rgb = outline.rgb;
    CGFloat components[] = {
        ((rgb >> 16) & 255) / 255.0,
        ((rgb >> 8) & 255) / 255.0,
        (rgb & 255) / 255.0,
        1,
    };
    CGColorRef ink = CGColorCreate(sRGB, components);
    if (!ink) return NO;
    CGContextSetFillColorWithColor(context, ink);
    CGColorRelease(ink);

    if (outline.shape == SNPMarkupShapeEllipse) {
        CGRect outer = CGRectMake(x, y, w, h);
        CGContextAddEllipseInRect(context, outer);
        CGRect inner = CGRectInset(outer, stroke, stroke);
        if (!CGRectIsEmpty(inner)) CGContextAddEllipseInRect(context, inner);
        CGContextEOFillPath(context);
    } else {
        CGRect border[] = {
            CGRectMake(x, y, w, stroke), CGRectMake(x, y+h-stroke, w, stroke),
            CGRectMake(x, y, stroke, h), CGRectMake(x+w-stroke, y, stroke, h),
        };
        CGContextFillRects(context, border, sizeof(border) / sizeof(border[0]));
    }
    return YES;
}

static CGImageRef CopyImageWithMarkupAndRedactions(CGImageRef original,
                                                   NSArray<SNPMarkupOutline *> *outlines,
                                                   NSArray<SNPRedactionMark *> *redactions,
                                                   CGFloat imageShortSide) {
    if (outlines.count > 0 && (!isfinite(imageShortSide) || imageShortSide <= 0)) return NULL;
    size_t width = CGImageGetWidth(original);
    size_t height = CGImageGetHeight(original);
    CGColorSpaceRef sRGB = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    if (!sRGB) return NULL;
    CGColorSpaceRef space = CGImageGetColorSpace(original);
    if (!space || CGColorSpaceGetModel(space) != kCGColorSpaceModelRGB) space = sRGB;
    size_t depth = CGImageGetBitsPerComponent(original) > 8 ? 16 : 8;
    CGContextRef context = CGBitmapContextCreate(NULL, width, height, depth, 0, space,
        (CGBitmapInfo)(kCGImageAlphaPremultipliedLast | (depth == 16 ? kCGBitmapByteOrder16Host : kCGBitmapByteOrder32Big)));
    if (!context) {
        CGColorSpaceRelease(sRGB);
        return NULL;
    }

    CGContextSetBlendMode(context, kCGBlendModeCopy);
    CGContextDrawImage(context, CGRectMake(0, 0, width, height), original);
    CGContextSetBlendMode(context, kCGBlendModeNormal);

    CGSize imageSize = CGSizeMake(width, height);
    if (outlines.count > 0) {
        CGFloat pixelsPerPoint = MIN(width, height) / imageShortSide;
        for (SNPMarkupOutline *outline in outlines) {
            if (!DrawMarkupOutline(context, sRGB, imageSize, pixelsPerPoint, outline)) {
                CGContextRelease(context);
                CGColorSpaceRelease(sRGB);
                return NULL;
            }
        }
    }

    if (redactions.count > 0 && !SNPDrawRedactionMarks(context, original, sRGB, imageSize, redactions)) {
        CGContextRelease(context);
        CGColorSpaceRelease(sRGB);
        return NULL;
    }

    CGImageRef marked = CGBitmapContextCreateImage(context);
    CGContextRelease(context);
    CGColorSpaceRelease(sRGB);
    return marked;
}

#ifdef SNP_ENABLE_TEST_SUPPORT
void *SNPCopyComposedPNG(const void *bytes, size_t len,
                         const SNPMarkupTestOutline *outlines, size_t outlineCount,
                         const SNPRedactionTestMark *redactions, size_t redactionCount,
                         int *outLen) {
    *outLen = 0;
    @autoreleasepool {
        NSData *sourceData = [NSData dataWithBytesNoCopy:(void *)bytes length:len freeWhenDone:NO];
        CGImageSourceRef source = CGImageSourceCreateWithData((__bridge CFDataRef)sourceData, NULL);
        if (!source) return NULL;
        CGImageRef original = CGImageSourceCreateImageAtIndex(source, 0, NULL);
        CFRelease(source);
        if (!original) return NULL;

        NSMutableArray<SNPMarkupOutline *> *marks = [NSMutableArray arrayWithCapacity:outlineCount];
        for (size_t i = 0; i < outlineCount; i++) {
            SNPMarkupTestOutline mark = outlines[i];
            [marks addObject:[[SNPMarkupOutline alloc]
                initWithBounds:CGRectMake(mark.left, mark.top, mark.right-mark.left, mark.bottom-mark.top)
                   strokeWidth:mark.strokeFraction
                           rgb:mark.rgb
                         shape:mark.shape]];
        }
        NSMutableArray<SNPRedactionMark *> *redactionMarks = [NSMutableArray arrayWithCapacity:redactionCount];
        for (size_t i = 0; i < redactionCount; i++) {
            SNPRedactionTestMark rm = redactions[i];
            [redactionMarks addObject:[[SNPRedactionMark alloc]
                initWithBounds:CGRectMake(rm.left, rm.top, rm.right - rm.left, rm.bottom - rm.top)
                         style:(SNPRedactionStyle)rm.style
                        origin:SNPRedactionOriginManual]];
        }
        CGImageRef composed = CopyImageWithMarkupAndRedactions(original, marks, redactionMarks, 1);
        CGImageRelease(original);
        if (!composed) return NULL;
        NSData *png = PNGData(composed);
        CGImageRelease(composed);
        if (!png.length || png.length > INT_MAX) return NULL;
        void *result = malloc(png.length);
        if (!result) return NULL;
        memcpy(result, png.bytes, png.length);
        *outLen = (int)png.length;
        return result;
    }
}

void *SNPCopyMarkedPNG(const void *bytes, size_t len, const SNPMarkupTestOutline *outlines, size_t count, int *outLen) {
    return SNPCopyComposedPNG(bytes, len, outlines, count, NULL, 0, outLen);
}

void *SNPCopyLocalRedactionRectsFromPNG(const void *bytes, size_t len, size_t *outCount, bool *outFailed) {
    if (outCount) *outCount = 0;
    if (outFailed) *outFailed = false;
    if (!bytes || len == 0) {
        if (outFailed) *outFailed = true;
        return NULL;
    }
    @autoreleasepool {
        NSData *sourceData = [NSData dataWithBytesNoCopy:(void *)bytes length:len freeWhenDone:NO];
        CGImageSourceRef source = CGImageSourceCreateWithData((__bridge CFDataRef)sourceData, NULL);
        if (!source) {
            if (outFailed) *outFailed = true;
            return NULL;
        }
        CGImageRef img = CGImageSourceCreateImageAtIndex(source, 0, NULL);
        CFRelease(source);
        if (!img) {
            if (outFailed) *outFailed = true;
            return NULL;
        }
        SNPRedactionRect *rects = SNPCopyLocalRedactionRects((uintptr_t)img, outCount, outFailed);
        CGImageRelease(img);
        return rects;
    }
}

void *SNPCopyTestCloudPNGFromPNG(const void *bytes, size_t len, size_t *outLen) {
    if (outLen) *outLen = 0;
    if (!bytes || len == 0) return NULL;
    @autoreleasepool {
        NSData *sourceData = [NSData dataWithBytesNoCopy:(void *)bytes length:len freeWhenDone:NO];
        CGImageSourceRef source = CGImageSourceCreateWithData((__bridge CFDataRef)sourceData, NULL);
        if (!source) return NULL;
        CGImageRef img = CGImageSourceCreateImageAtIndex(source, 0, NULL);
        CFRelease(source);
        if (!img) return NULL;
        void *png = SNPCopyCloudRedactionPNG((uintptr_t)img, outLen);
        CGImageRelease(img);
        return png;
    }
}
#endif

static NSData *ThumbnailRGBA(CGImageRef image, int *outWidth, int *outHeight) {
    size_t width = CGImageGetWidth(image);
    size_t height = CGImageGetHeight(image);
    if (width == 0 || height == 0) return nil;
    // Match the 312 × 164 pt preview stage at 2× without PNG round-tripping.
    double scale = MIN(1.0, MIN(624.0 / width, 328.0 / height));
    size_t thumbW = MAX((size_t)1, (size_t)lround(width * scale));
    size_t thumbH = MAX((size_t)1, (size_t)lround(height * scale));
    size_t stride = thumbW * 4;
    NSMutableData *pixels = [NSMutableData dataWithLength:stride * thumbH];
    if (!pixels) return nil;
    CGColorSpaceRef space = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    CGContextRef ctx = CGBitmapContextCreate(pixels.mutableBytes, thumbW, thumbH, 8, stride, space,
                                             (CGBitmapInfo)(kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big));
    CGColorSpaceRelease(space);
    if (!ctx) return nil;
    CGContextSetInterpolationQuality(ctx, kCGInterpolationMedium);
    CGContextDrawImage(ctx, CGRectMake(0, 0, thumbW, thumbH), image);
    CGContextRelease(ctx);
    *outWidth = (int)thumbW;
    *outHeight = (int)thumbH;
    return pixels;
}

#ifdef SNP_ENABLE_TEST_SUPPORT
static CGImageRef CreateTestCGImage(int kind, size_t w, size_t h) {
    if (kind == 2) {
        // Cropped sub-image sharing parent's CGDataProvider with non-zero offset and row padding.
        CGColorSpaceRef cs = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
        CGContextRef ctx = CGBitmapContextCreate(NULL, 200, 200, 8, 200 * 4, cs,
                                                 kCGImageAlphaNoneSkipFirst | kCGBitmapByteOrder32Little);
        CGColorSpaceRelease(cs);
        if (!ctx) return NULL;
        CGContextSetRGBFillColor(ctx, 1, 0, 0, 1);
        CGContextFillRect(ctx, CGRectMake(0, 0, 200, 200));
        // Top-left (50, 60, 40, 30) maps to bottom-left y = 200 - 60 - 30 = 110.
        CGContextSetRGBFillColor(ctx, 0, 0.5, 1, 1);
        CGContextFillRect(ctx, CGRectMake(50, 110, 40, 30));
        CGImageRef full = CGBitmapContextCreateImage(ctx);
        CGContextRelease(ctx);
        if (!full) return NULL;
        CGImageRef cropped = CGImageCreateWithImageInRect(full, CGRectMake(50, 60, 40, 30));
        CGImageRelease(full);
        return cropped;
    }
    if (kind == 3) {
        // Grayscale image to verify ImageIO fallback.
        CGColorSpaceRef cs = CGColorSpaceCreateWithName(kCGColorSpaceGenericGrayGamma2_2);
        CGContextRef ctx = CGBitmapContextCreate(NULL, w, h, 8, w, cs, (CGBitmapInfo)kCGImageAlphaNone);
        CGColorSpaceRelease(cs);
        if (!ctx) return NULL;
        uint8_t *buf = (uint8_t *)CGBitmapContextGetData(ctx);
        for (size_t i = 0; i < w * h; i++) buf[i] = (uint8_t)(i & 0xFF);
        CGImageRef img = CGBitmapContextCreateImage(ctx);
        CGContextRelease(ctx);
        return img;
    }
    BOOL premul = (kind == 1);
    CGColorSpaceRef cs = CGColorSpaceCreateWithName(premul ? kCGColorSpaceDisplayP3 : kCGColorSpaceSRGB);
    CGBitmapInfo info = (premul ? kCGImageAlphaPremultipliedFirst : kCGImageAlphaNoneSkipFirst) | kCGBitmapByteOrder32Little;
    CGContextRef ctx = CGBitmapContextCreate(NULL, w, h, 8, w * 4, cs, info);
    CGColorSpaceRelease(cs);
    if (!ctx) return NULL;
    uint8_t *buf = (uint8_t *)CGBitmapContextGetData(ctx);
    for (size_t y = 0; y < h; y++) {
        uint8_t *row = buf + y * w * 4;
        for (size_t x = 0; x < w; x++) {
            uint8_t r = (uint8_t)((x * 3 + y * 5) & 0xFF);
            uint8_t g = (uint8_t)((x * 7 + y * 2) & 0xFF);
            uint8_t b = (uint8_t)((x * 11 + y * 13) & 0xFF);
            uint8_t a = 255;
            if (premul) {
                if (x < 4 && y < 4) {
                    a = 0; r = g = b = 0;
                } else if (x < 8 && y < 8) {
                    a = 128; r = 200; g = 100; b = 50;
                }
                row[x * 4 + 0] = (uint8_t)((b * a + 127) / 255);
                row[x * 4 + 1] = (uint8_t)((g * a + 127) / 255);
                row[x * 4 + 2] = (uint8_t)((r * a + 127) / 255);
                row[x * 4 + 3] = a;
            } else {
                row[x * 4 + 0] = b;
                row[x * 4 + 1] = g;
                row[x * 4 + 2] = r;
                row[x * 4 + 3] = 255;
            }
        }
    }
    CGImageRef img = CGBitmapContextCreateImage(ctx);
    CGContextRelease(ctx);
    return img;
}

void *SNPCopyTestPNG(int kind, int width, int height, size_t *outLen) {
    if (outLen) *outLen = 0;
    @autoreleasepool {
        CGImageRef img = CreateTestCGImage(kind, (size_t)MAX(0, width), (size_t)MAX(0, height));
        if (!img) return NULL;
        NSData *png = PNGData(img);
        CGImageRelease(img);
        if (png.length == 0) return NULL;
        void *copy = malloc(png.length);
        if (!copy) return NULL;
        memcpy(copy, png.bytes, png.length);
        if (outLen) *outLen = png.length;
        return copy;
    }
}

void *SNPCopyTestThumbnailRGBA(int width, int height, int *outWidth, int *outHeight, size_t *outLen) {
    if (outWidth) *outWidth = 0;
    if (outHeight) *outHeight = 0;
    if (outLen) *outLen = 0;
    @autoreleasepool {
        CGImageRef img = CreateTestCGImage(0, (size_t)MAX(0, width), (size_t)MAX(0, height));
        if (!img) return NULL;
        int w = 0, h = 0;
        NSData *pixels = ThumbnailRGBA(img, &w, &h);
        CGImageRelease(img);
        if (pixels.length == 0) return NULL;
        void *copy = malloc(pixels.length);
        if (!copy) return NULL;
        memcpy(copy, pixels.bytes, pixels.length);
        if (outWidth) *outWidth = w;
        if (outHeight) *outHeight = h;
        if (outLen) *outLen = pixels.length;
        return copy;
    }
}

int SNPVerifyImageIODecodesPNG(const void *bytes, size_t len, int wantWidth, int wantHeight) {
    if (!bytes || len == 0) return 0;
    CFDataRef data = CFDataCreate(NULL, (const UInt8 *)bytes, (CFIndex)len);
    if (!data) return 0;
    CGImageSourceRef src = CGImageSourceCreateWithData(data, NULL);
    CFRelease(data);
    if (!src) return 0;
    CGImageRef img = CGImageSourceCreateImageAtIndex(src, 0, NULL);
    CFRelease(src);
    if (!img) return 0;
    int ok = (int)CGImageGetWidth(img) == wantWidth && (int)CGImageGetHeight(img) == wantHeight;
    CGImageRelease(img);
    return ok;
}
#endif

static void ReturnCapture(NSData *png, NSData *thumbnail, int thumbW, int thumbH,
                          size_t width, size_t height, CGDirectDisplayID displayID,
                          NSInteger clipboardChangeCount, NSString *error) {
    dispatch_async(dispatch_get_main_queue(), ^{
        capturing = NO;
        // If the user copied something else during encoding, leave that newer content in place.
        SNPClipboardResult clipboardResult = SNPClipboardSkipped;
        if (!error && png.length > 0 && NSPasteboard.generalPasteboard.changeCount == clipboardChangeCount) {
            clipboardResult = WritePNGDataToClipboard(png) ? SNPClipboardCopied : SNPClipboardFailed;
        }
        SNPSelectionFinished((void *)png.bytes, (int)png.length,
                             (void *)thumbnail.bytes, thumbW, thumbH,
                             (int)width, (int)height, displayID, clipboardResult, (char *)error.UTF8String);
    });
}

static void EncodeCapture(CGImageRef image,
                          NSArray<SNPMarkupOutline *> *outlines,
                          NSArray<SNPRedactionMark *> *redactions,
                          CGFloat imageShortSide,
                          CGDirectDisplayID displayID) {
    NSInteger clipboardChangeCount = NSPasteboard.generalPasteboard.changeCount;
    CGImageRetain(image);
    dispatch_queue_t queue = dispatch_get_global_queue(QOS_CLASS_USER_INTERACTIVE, 0);
    dispatch_async(queue, ^{
        CGImageRef output = image;
        if (outlines.count || redactions.count) {
            output = CopyImageWithMarkupAndRedactions(image, outlines, redactions, imageShortSide);
            CGImageRelease(image);
            if (!output) {
                ReturnCapture(nil, nil, 0, 0, 0, 0, displayID, 0, SNPLocalized(@"Couldn’t create a PNG screenshot."));
                return;
            }
        }
        __block NSData *thumbnail = nil;
        __block int thumbW = 0, thumbH = 0;
        dispatch_group_t group = dispatch_group_create();
        dispatch_group_async(group, queue, ^{
            thumbnail = ThumbnailRGBA(output, &thumbW, &thumbH);
        });
        NSData *png = PNGData(output);
        dispatch_group_wait(group, DISPATCH_TIME_FOREVER);
        size_t width = CGImageGetWidth(output);
        size_t height = CGImageGetHeight(output);
        CGImageRelease(output);
        ReturnCapture(png, png ? thumbnail : nil, thumbW, thumbH,
                      width, height, displayID, clipboardChangeCount,
                      png ? nil : SNPLocalized(@"Couldn’t create a PNG screenshot."));
    });
}

static SNPMarkupCapture *BeginMarkupCapture(NSScreen *screen, CGRect selectionFrame) {
    NSNumber *display = screen ? DisplayID(screen) : nil;
    SNPSelectionPanel *panel = display ? panels[display] : nil;
    if (!panel) {
        FinishSelection();
        SNPSelectionCancelled();
        return nil;
    }

    SNPMarkupCapture *capture = [SNPMarkupCapture new];
    capture.displayID = display.unsignedIntValue;
    activeMarkupCapture = capture;
    capturing = YES;
    ResetSelectionState();

    NSMutableArray<NSPanel *> *otherPanels = [NSMutableArray array];
    NSMutableArray<SNPSelectionView *> *selectionViews = [NSMutableArray array];
    for (SNPSelectionPanel *candidate in panels.allValues) {
        [selectionViews addObject:(SNPSelectionView *)candidate.contentView];
        if (candidate != panel) [otherPanels addObject:candidate];
    }
    // Swap the contents of the visible panels synchronously. The capture source is supplied separately.
    if (!SNPShowMarkupEditor(panel, otherPanels, selectionFrame, ^(SNPMarkupAction action,
                                                                   NSArray<SNPMarkupOutline *> *outlines,
                                                                   NSArray<SNPRedactionMark *> *redactions,
                                                                   CGFloat imageShortSide) {
        if (activeMarkupCapture != capture) return;
        activeMarkupCapture = nil;
        if (action == SNPMarkupActionRecognizeText && capture.image) {
            if (outlines.count > 0 || redactions.count > 0) {
                CGImageRef sourceImage = (__bridge CGImageRef)capture.image;
                CGImageRetain(sourceImage);
                dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INTERACTIVE, 0), ^{
                    CGImageRef flattened = CopyImageWithMarkupAndRedactions(sourceImage, outlines, redactions, imageShortSide);
                    CGImageRelease(sourceImage);
                    dispatch_async(dispatch_get_main_queue(), ^{
                        if (!flattened) {
                            ReturnCapture(nil, nil, 0, 0, 0, 0, capture.displayID, 0,
                                          SNPLocalized(@"Couldn’t create a PNG screenshot."));
                            return;
                        }
                        capturing = NO;
                        SNPSelectionCompletedForText();
                        SNPShowScreenshotTextWindow(flattened, screen);
                        CGImageRelease(flattened);
                    });
                });
            } else {
                // AppKit is still handling the mouse event on the selection panel.
                // Let it finish moving focus before presenting the text window.
                dispatch_async(dispatch_get_main_queue(), ^{
                    capturing = NO;
                    SNPSelectionCompletedForText();
                    SNPShowScreenshotTextWindow((__bridge CGImageRef)capture.image, screen);
                });
            }
        } else if (action == SNPMarkupActionCopyImage && capture.image) {
            EncodeCapture((__bridge CGImageRef)capture.image, outlines, redactions, imageShortSide, capture.displayID);
        } else if (capture.error) {
            ReturnCapture(nil, nil, 0, 0, 0, 0, capture.displayID, 0, capture.error);
        } else {
            capturing = NO;
            SNPSelectionCancelled();
        }
    })) {
        activeMarkupCapture = nil;
        capturing = NO;
        FinishSelection();
        SNPSelectionCancelled();
        return nil;
    }
    for (SNPSelectionView *view in selectionViews) [view setFrozenImage:nil];
    return capture;
}

static void SupplyMarkupCapture(SNPMarkupCapture *capture, CGImageRef image, NSString *error) {
    id snapshot = (__bridge id)image;
    void (^deliver)(void) = ^{
        if (activeMarkupCapture != capture) return;
        if (!snapshot || error) {
            capture.error = error ?: SNPLocalized(@"The system didn’t return a screenshot.");
            SNPCancelMarkupEditor();
            return;
        }
        capture.image = snapshot;
        SNPSetMarkupImage((__bridge CGImageRef)snapshot);
    };
    if (NSThread.isMainThread) deliver();
    else dispatch_async(dispatch_get_main_queue(), deliver);
}

static NSError *DisplayCaptureError(NSString *message) {
    return [NSError errorWithDomain:@"dev.sniptick.mac.capture" code:1
                           userInfo:@{NSLocalizedDescriptionKey: message}];
}

static CGImageRef CreateVenturaCapture(CGRect bounds, CFArrayRef windowIDs, CGWindowImageOption options) CF_RETURNS_RETAINED {
    // This Quartz API is available on Ventura. Recent SDKs mark it obsolete,
    // so resolve it at runtime on the legacy capture path only.
    typedef CGImageRef (*CaptureFunction)(CGRect, CFArrayRef, CGWindowImageOption);
    CaptureFunction capture = (CaptureFunction)dlsym(RTLD_DEFAULT, "CGWindowListCreateImageFromArray");
    return capture && CFArrayGetCount(windowIDs) > 0 ? capture(bounds, windowIDs, options) : NULL;
}

static void CaptureVenturaRegion(CGDirectDisplayID displayID, CGRect region, BOOL preserveMenus,
                                 CGWindowID visibleSettings,
                                 void (^completion)(CGImageRef, NSError *)) {
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INTERACTIVE, 0), ^{
        CGRect display = CGDisplayBounds(displayID);
        CGRect displayLocalBounds = CGRectMake(0, 0, CGRectGetWidth(display), CGRectGetHeight(display));
        CGRect captureRegion = CGRectIntersection(CGRectIntegral(region), displayLocalBounds);
        if (!CGDisplayIsOnline(displayID) || CGRectIsEmpty(captureRegion)) {
            completion(NULL, DisplayCaptureError(SNPLocalized(@"The selected display disconnected or the selection is empty.")));
            return;
        }

        NSArray<NSDictionary *> *windows = CFBridgingRelease(CGWindowListCopyWindowInfo(
            kCGWindowListOptionOnScreenOnly, kCGNullWindowID));
        // Quartz expects raw window IDs, in front-to-back order.
        CFMutableArrayRef windowIDs = CFArrayCreateMutable(kCFAllocatorDefault, 0, NULL);
        pid_t pid = getpid();
        for (NSDictionary *window in windows) {
            CGWindowID windowID = [window[(id)kCGWindowNumber] unsignedIntValue];
            if (windowID == kCGNullWindowID) continue;
            if (!preserveMenus && [window[(id)kCGWindowOwnerPID] intValue] == pid && windowID != visibleSettings) continue;
            CFArrayAppendValue(windowIDs, (const void *)(uintptr_t)windowID);
        }
        CGRect bounds = CGRectOffset(captureRegion, CGRectGetMinX(display), CGRectGetMinY(display));
        CGImageRef image = CreateVenturaCapture(bounds, windowIDs, kCGWindowImageBestResolution);
        CFRelease(windowIDs);
        if (image && !CGRectEqualToRect(captureRegion, region)) {
            CGRect localRegion = CGRectOffset(region, -CGRectGetMinX(captureRegion), -CGRectGetMinY(captureRegion));
            CGAffineTransform toPixels = CGAffineTransformMakeScale(CGImageGetWidth(image) / CGRectGetWidth(captureRegion),
                                                                   CGImageGetHeight(image) / CGRectGetHeight(captureRegion));
            CGImageRef cropped = CGImageCreateWithImageInRect(image, CGRectIntegral(CGRectApplyAffineTransform(localRegion, toPixels)));
            CGImageRelease(image);
            image = cropped;
        }
        completion(image, image ? nil : DisplayCaptureError(SNPLocalized(@"The system didn’t return a screenshot.")));
        if (image) CGImageRelease(image);
    });
}

static void CaptureVenturaWindow(CGWindowID windowID, SNPMarkupCapture *capture) {
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INTERACTIVE, 0), ^{
        CFArrayRef windowIDs = CGWindowListCreate(kCGWindowListOptionIncludingWindow, windowID);
        CGImageRef image = windowIDs ? CreateVenturaCapture(CGRectNull, windowIDs,
            kCGWindowImageBoundsIgnoreFraming | kCGWindowImageBestResolution) : NULL;
        if (windowIDs) CFRelease(windowIDs);
        // Quartz can return an empty placeholder if the window closed during capture.
        BOOL hasWindow = image && CGImageGetWidth(image) > 1 && CGImageGetHeight(image) > 1;
        SupplyMarkupCapture(capture, hasWindow ? image : NULL,
                            hasWindow ? nil : SNPLocalized(@"The selected window closed or couldn’t be captured."));
        if (image) CGImageRelease(image);
    });
}

static void CaptureSonomaDisplayRegion(NSScreen *screen, CGRect region, BOOL preserveMenus,
                                       void (^completion)(CGImageRef, NSError *)) API_AVAILABLE(macos(14.0));

static void CaptureSonomaDisplayRegion(NSScreen *screen, CGRect region, BOOL preserveMenus,
                                       void (^completion)(CGImageRef, NSError *)) {
    CGDirectDisplayID displayID = DisplayID(screen).unsignedIntValue;
    if (preserveMenus) {
        if (@available(macOS 15.2, *)) {
            // Freeze menus before the selection panels are visible, using the composited desktop.
            CGRect display = CGDisplayBounds(displayID);
            CGFloat scale = screen.backingScaleFactor;
            CGAffineTransform toPixels = CGAffineTransformMakeScale(scale, scale);
            CGRect bounds = CGRectMake(0, 0, CGRectGetWidth(display), CGRectGetHeight(display));
            CGRect pixels = CGRectIntersection(CGRectIntegral(CGRectApplyAffineTransform(region, toPixels)),
                                               CGRectIntegral(CGRectApplyAffineTransform(bounds, toPixels)));
            if (CGRectIsEmpty(pixels)) {
                completion(NULL, DisplayCaptureError(SNPLocalized(@"The selected display disconnected or the selection is empty.")));
                return;
            }
            CGRect rect = CGRectApplyAffineTransform(pixels, CGAffineTransformMakeScale(1 / scale, 1 / scale));
            rect = CGRectOffset(rect, CGRectGetMinX(display), CGRectGetMinY(display));
            [SCScreenshotManager captureImageInRect:rect completionHandler:completion];
            return;
        }
    }

    CGWindowID visibleSettingsCandidate = settingsWindowID;
    [SCShareableContent getShareableContentExcludingDesktopWindows:NO onScreenWindowsOnly:YES
        completionHandler:^(SCShareableContent *content, NSError *error) {
        if (error) {
            completion(NULL, error);
            return;
        }

        SCDisplay *display = nil;
        for (SCDisplay *candidate in content.displays) {
            if (candidate.displayID == displayID) {
                display = candidate;
                break;
            }
        }
        if (!display) {
            completion(NULL, DisplayCaptureError(SNPLocalized(@"The selected display disconnected.")));
            return;
        }

        NSMutableArray<SCRunningApplication *> *excluded = [NSMutableArray array];
        NSArray<SCWindow *> *exceptions = @[];
        if (!preserveMenus) {
            pid_t pid = getpid();
            for (SCRunningApplication *app in content.applications) {
                if (app.processID == pid) [excluded addObject:app];
            }
            // Keep capture UI out of the image, but include a visible Settings window.
            if (visibleSettingsCandidate != kCGNullWindowID) {
                for (SCWindow *window in content.windows) {
                    if (window.windowID != visibleSettingsCandidate || window.owningApplication.processID != pid ||
                        !window.isOnScreen) continue;
                    exceptions = @[window];
                    break;
                }
            }
        }
        SCContentFilter *filter = [[SCContentFilter alloc] initWithDisplay:display
                                                     excludingApplications:excluded exceptingWindows:exceptions];
        if (@available(macOS 14.2, *)) filter.includeMenuBar = YES;
        CGFloat scale = filter.pointPixelScale;
        if (scale <= 0) {
            completion(NULL, DisplayCaptureError(SNPLocalized(@"Couldn’t read the display’s pixel scale.")));
            return;
        }
        // ScreenCaptureKit resamples regions with fractional point edges even when
        // they align to backing pixels. Grab whole points and crop the extra pixels.
        CGRect captureRegion = CGRectIntegral(region);
        long width = lround(CGRectGetWidth(captureRegion) * scale);
        long height = lround(CGRectGetHeight(captureRegion) * scale);
        if (width <= 0 || height <= 0) {
            completion(NULL, DisplayCaptureError(SNPLocalized(@"The selected display disconnected or the selection is empty.")));
            return;
        }
        void (^finish)(CGImageRef, NSError *) = completion;
        if (!CGRectEqualToRect(captureRegion, region)) {
            CGRect localRegion = CGRectOffset(region, -CGRectGetMinX(captureRegion), -CGRectGetMinY(captureRegion));
            CGRect crop = CGRectIntegral(CGRectApplyAffineTransform(localRegion, CGAffineTransformMakeScale(scale, scale)));
            finish = ^(CGImageRef image, NSError *captureError) {
                CGImageRef cropped = image && !captureError ? CGImageCreateWithImageInRect(image, crop) : NULL;
                completion(cropped, captureError);
                if (cropped) CGImageRelease(cropped);
            };
        }

#if __MAC_OS_X_VERSION_MAX_ALLOWED >= 260000
        if (@available(macOS 26.0, *)) {
            // The stream screenshot omits native window framing even with ignoreShadowsDisplay disabled.
            SCScreenshotConfiguration *config = [[SCScreenshotConfiguration alloc] init];
            config.sourceRect = captureRegion;
            config.width = width;
            config.height = height;
            config.showsCursor = NO;
            config.ignoreShadows = NO;
            [SCScreenshotManager captureScreenshotWithFilter:filter configuration:config
                completionHandler:^(SCScreenshotOutput *output, NSError *captureError) {
                    finish(output.sdrImage, captureError);
                }];
            return;
        }
#endif

        SCStreamConfiguration *config = [[SCStreamConfiguration alloc] init];
        config.sourceRect = captureRegion;
        config.width = (size_t)width;
        config.height = (size_t)height;
        config.showsCursor = NO;
        config.colorSpaceName = kCGColorSpaceSRGB;
        [SCScreenshotManager captureImageWithFilter:filter configuration:config completionHandler:finish];
    }];
}

static void CaptureDisplayRegion(NSScreen *screen, CGRect region, BOOL preserveMenus,
                                 void (^completion)(CGImageRef, NSError *)) {
    if (@available(macOS 14.0, *)) {
        CaptureSonomaDisplayRegion(screen, region, preserveMenus, completion);
    } else {
        CaptureVenturaRegion(DisplayID(screen).unsignedIntValue, region, preserveMenus, settingsWindowID, completion);
    }
}

static void FreezeMenuDisplays(SNPSelectionMode mode, NSArray<NSDictionary *> *menus, NSArray<NSScreen *> *screens,
                               SNPWindowCatalog *initialCatalog) {
    capturing = YES;
    NSMenu *menu = trackingMenu;
    NSDictionary *initialPanels = panels;
    dispatch_group_t pending = dispatch_group_create();
    NSMutableDictionary<NSNumber *, id> *images = [NSMutableDictionary dictionary];
    __block NSError *firstError = nil;
    for (NSScreen *screen in screens) {
        NSNumber *display = DisplayID(screen);
        CGRect bounds = CGRectMake(0, 0, NSWidth(screen.frame), NSHeight(screen.frame));
        dispatch_group_enter(pending);
        CaptureDisplayRegion(screen, bounds, YES, ^(CGImageRef image, NSError *error) {
            @synchronized (images) {
                if (image && !error) {
                    images[display] = (__bridge id)image;
                } else if (!firstError) {
                    firstError = error ?: DisplayCaptureError(SNPLocalized(@"Couldn’t preserve the open menu."));
                }
            }
            dispatch_group_leave(pending);
        });
    }

    dispatch_group_notify(pending, dispatch_get_global_queue(QOS_CLASS_USER_INTERACTIVE, 0), ^{
        CFRunLoopRef loop = CFRunLoopGetMain();
        NSArray *modes = @[NSDefaultRunLoopMode, NSEventTrackingRunLoopMode];
        CFRunLoopPerformBlock(loop, (__bridge CFArrayRef)modes, ^{
            if (panels != initialPanels) {
                capturing = NO;
                SNPSelectionCancelled();
                return;
            }
            if (firstError) {
                ReturnCapture(nil, nil, 0, 0, 0, 0, DisplayID(screens.firstObject).unsignedIntValue, 0, firstError.localizedDescription);
                return;
            }

            // The image is ready before the selection takes focus and ends menu tracking.
            if (menu && menu == trackingMenu) [menu cancelTrackingWithoutAnimation];
            CFRunLoopPerformBlock(loop, kCFRunLoopDefaultMode, ^{
                capturing = NO;
                frozenMenus = [menus copy];
                frozenDisplays = [images copy];
                ShowSelection(mode, initialCatalog);
            });
        });
        CFRunLoopWakeUp(loop);
    });
}

static void FinishRegionSelection(NSScreen *screen, CGRect region) {
    NSNumber *display = screen ? DisplayID(screen) : nil;
    if (!display) {
        FinishSelection();
        SNPSelectionCancelled();
        return;
    }
    CGRect displayFrame = screen.frame;
    CGFloat screenWidth = CGRectGetWidth(displayFrame);
    CGFloat screenHeight = CGRectGetHeight(displayFrame);
    region = CGRectIntersection(region, CGRectMake(0, 0, screenWidth, screenHeight));
    if (CGRectIsEmpty(region) || region.size.width < 2 || region.size.height < 2) {
        FinishSelection();
        SNPSelectionCancelled();
        return;
    }
    id frozenImage = frozenDisplays[display];
    CGFloat scale = screen.backingScaleFactor;
    CGFloat pixelWidth = frozenImage ? CGImageGetWidth((__bridge CGImageRef)frozenImage) : round(screenWidth * scale);
    CGFloat pixelHeight = frozenImage ? CGImageGetHeight((__bridge CGImageRef)frozenImage) : round(screenHeight * scale);
    CGAffineTransform toPixels = CGAffineTransformMakeScale(pixelWidth / screenWidth, pixelHeight / screenHeight);
    CGRect pixels = CGRectIntersection(CGRectIntegral(CGRectApplyAffineTransform(region, toPixels)),
                                       CGRectMake(0, 0, pixelWidth, pixelHeight));
    // Show the same area that gets captured, including the pixels at fractional selection edges.
    region = CGRectApplyAffineTransform(pixels, CGAffineTransformInvert(toPixels));
    CGRect screenFrame = CGRectOffset(region, CGRectGetMinX(displayFrame), 0);
    screenFrame.origin.y = CGRectGetMaxY(displayFrame) - CGRectGetMaxY(region);
    SNPMarkupCapture *capture = BeginMarkupCapture(screen, screenFrame);
    if (!capture) return;
    if (frozenImage) {
        CGImageRef selection = CGImageCreateWithImageInRect((__bridge CGImageRef)frozenImage, pixels);
        SupplyMarkupCapture(capture, selection, nil);
        if (selection) CGImageRelease(selection);
        return;
    }
    // Give the toolbar a frame to appear. The display filter excludes these visible panels.
    dispatch_async(dispatch_get_main_queue(), ^{
        if (activeMarkupCapture != capture) return;
        CaptureDisplayRegion(screen, region, NO, ^(CGImageRef image, NSError *error) {
            SupplyMarkupCapture(capture, image, error.localizedDescription);
        });
    });
}

static void CaptureWindowFromContent(CGWindowID windowID, SNPMarkupCapture *capture,
                                     SCShareableContent *content, NSError *error, BOOL allowRetry) API_AVAILABLE(macos(14.0));

static void CaptureWindowFromContent(CGWindowID windowID, SNPMarkupCapture *capture,
                                     SCShareableContent *content, NSError *error, BOOL allowRetry) {
    if (activeMarkupCapture != capture) return;
    if (!error && content) {
        SCWindow *target = nil;
        for (SCWindow *window in content.windows) {
            if (window.windowID == windowID) {
                target = window;
                break;
            }
        }
        if (target) {
            SCContentFilter *filter = [[SCContentFilter alloc] initWithDesktopIndependentWindow:target];
            CGSize size = filter.contentRect.size;
            CGFloat scale = filter.pointPixelScale;
            if (size.width <= 0 || size.height <= 0 || scale <= 0) {
                SupplyMarkupCapture(capture, NULL, SNPLocalized(@"Couldn’t read the selected window’s pixel dimensions."));
                return;
            }
            SCStreamConfiguration *config = [[SCStreamConfiguration alloc] init];
            config.width = (size_t)ceil(size.width * scale);
            config.height = (size_t)ceil(size.height * scale);
            config.showsCursor = NO;
            config.ignoreShadowsSingleWindow = YES;
            config.ignoreGlobalClipSingleWindow = YES;
            config.colorSpaceName = kCGColorSpaceSRGB;
            [SCScreenshotManager captureImageWithFilter:filter configuration:config
                completionHandler:^(CGImageRef image, NSError *captureError) {
                SupplyMarkupCapture(capture, image, captureError.localizedDescription);
            }];
            return;
        }
    }
    if (allowRetry) {
        [SCShareableContent getShareableContentExcludingDesktopWindows:YES onScreenWindowsOnly:YES
            completionHandler:^(SCShareableContent *fresh, NSError *freshError) {
            dispatch_async(dispatch_get_main_queue(), ^{
                CaptureWindowFromContent(windowID, capture, fresh, freshError, NO);
            });
        }];
        return;
    }
    SupplyMarkupCapture(capture, NULL,
                        error.localizedDescription ?: SNPLocalized(@"The selected window closed or couldn’t be captured."));
}

static void CaptureSonomaWindow(CGWindowID windowID, SNPMarkupCapture *capture,
                                SNPShareablePrefetch *prefetch) API_AVAILABLE(macos(14.0));

static void CaptureSonomaWindow(CGWindowID windowID, SNPMarkupCapture *capture, SNPShareablePrefetch *prefetch) {
    if (prefetch) {
        if (prefetch.done) {
            CaptureWindowFromContent(windowID, capture, prefetch.content, prefetch.error, YES);
        } else {
            [prefetch.waiters addObject:^(SCShareableContent *content, NSError *error) {
                CaptureWindowFromContent(windowID, capture, content, error, YES);
            }];
        }
        return;
    }
    [SCShareableContent getShareableContentExcludingDesktopWindows:YES onScreenWindowsOnly:YES
        completionHandler:^(SCShareableContent *content, NSError *error) {
        dispatch_async(dispatch_get_main_queue(), ^{
            CaptureWindowFromContent(windowID, capture, content, error, NO);
        });
    }];
}

static void CaptureWindow(CGWindowID windowID, SNPMarkupCapture *capture, SNPShareablePrefetch *prefetch) {
    if (@available(macOS 14.0, *)) {
        CaptureSonomaWindow(windowID, capture, prefetch);
    } else {
        CaptureVenturaWindow(windowID, capture);
    }
}

static EventHotKeyRef shortcut;
static EventHandlerRef shortcutHandler;
static unsigned currentKey;
static unsigned currentModifiers;
static UInt32 currentShortcutID;
static id recordingMonitor;
static id menuKeyMonitor;
static CFRunLoopObserverRef menuKeyObserver;

typedef enum {
    ModifierTapIdle,
    ModifierTapFirstDown,
    ModifierTapFirstUp,
    ModifierTapSecondDown,
} ModifierTapPhase;

typedef struct {
    ModifierTapPhase phase;
    unsigned short key;
    unsigned modifier;
    uint64_t changedAt;
    uint64_t startedAt;
} ModifierTapState;

static const struct {
    unsigned short key;
    CGEventFlags flag;
    CGEventFlags side;
    unsigned modifier;
} modifierKeys[] = {
    {kVK_Shift,        kCGEventFlagMaskShift,     NX_DEVICELSHIFTKEYMASK, shiftKey},
    {kVK_RightShift,   kCGEventFlagMaskShift,     NX_DEVICERSHIFTKEYMASK, shiftKey},
    {kVK_Control,      kCGEventFlagMaskControl,   NX_DEVICELCTLKEYMASK,   controlKey},
    {kVK_RightControl, kCGEventFlagMaskControl,   NX_DEVICERCTLKEYMASK,   controlKey},
    {kVK_Option,       kCGEventFlagMaskAlternate, NX_DEVICELALTKEYMASK,   optionKey},
    {kVK_RightOption,  kCGEventFlagMaskAlternate, NX_DEVICERALTKEYMASK,   optionKey},
    {kVK_Command,      kCGEventFlagMaskCommand,   NX_DEVICELCMDKEYMASK,   cmdKey},
    {kVK_RightCommand, kCGEventFlagMaskCommand,   NX_DEVICERCMDKEYMASK,   cmdKey},
};

static unsigned UpdateModifierTap(ModifierTapState *state, unsigned short key,
                                  CGEventFlags flags, uint64_t now) {
    static const uint64_t maxInterval = SNP_MODIFIER_TAP_INTERVAL_MS * NSEC_PER_MSEC;
    const CGEventFlags active = flags & (kCGEventFlagMaskShift | kCGEventFlagMaskControl |
                                         kCGEventFlagMaskAlternate | kCGEventFlagMaskCommand |
                                         kCGEventFlagMaskSecondaryFn);
    const CGEventFlags sides = flags & (NX_DEVICELSHIFTKEYMASK | NX_DEVICERSHIFTKEYMASK |
                                        NX_DEVICELCTLKEYMASK | NX_DEVICERCTLKEYMASK |
                                        NX_DEVICELALTKEYMASK | NX_DEVICERALTKEYMASK |
                                        NX_DEVICELCMDKEYMASK | NX_DEVICERCMDKEYMASK);

    for (size_t i = 0; i < sizeof(modifierKeys) / sizeof(modifierKeys[0]); i++) {
        if (key != modifierKeys[i].key) continue;
        BOOL sameKeyInTime = key == state->key && now - state->changedAt <= maxInterval;
        if (active == modifierKeys[i].flag && (!sides || sides == modifierKeys[i].side)) {
            // A duplicate down without a release cannot count as a tap.
            if (state->phase == ModifierTapFirstDown || state->phase == ModifierTapSecondDown) break;
            ModifierTapPhase phase = state->phase == ModifierTapFirstUp && sameKeyInTime
                ? ModifierTapSecondDown : ModifierTapFirstDown;
            uint64_t startedAt = phase == ModifierTapFirstDown ? now : state->startedAt;
            *state = (ModifierTapState){phase, key, modifierKeys[i].modifier, now, startedAt};
            return 0;
        }
        if (!active && sameKeyInTime) {
            if (state->phase == ModifierTapFirstDown) {
                state->phase = ModifierTapFirstUp;
                state->changedAt = now;
                return 0;
            }
            if (state->phase == ModifierTapSecondDown) {
                *state = (ModifierTapState){0};
                return modifierKeys[i].modifier;
            }
        }
        break;
    }
    *state = (ModifierTapState){0};
    return 0;
}

#ifdef SNP_ENABLE_TEST_SUPPORT
void SNPTestModifierTapEvents(SNPModifierTapTestEvent *events, size_t count) {
    ModifierTapState state = {0};
    for (size_t i = 0; i < count; i++) {
        SNPModifierTapTestEvent *event = &events[i];
        if (event->interrupted) {
            state = (ModifierTapState){0};
        } else {
            event->matchedModifier = UpdateModifierTap(&state, event->key, event->flags, event->timestamp);
        }
    }
}
#endif

static EventHandlerRef modifierShortcutHandler;
static id modifierShortcutLocalMonitor;
static ModifierTapState globalModifierTap;
static bool modifierTapInBackground;
static uint64_t modifierTapInputCount;
static const CGEventType otherModifierInput[] = {kCGEventKeyDown, kCGEventKeyUp,
    kCGEventLeftMouseDown, kCGEventRightMouseDown, kCGEventOtherMouseDown, kCGEventScrollWheel};

static bool InputAgeInterruptsModifierTap(uint64_t startedAt, EventTime now, CFTimeInterval inputAge) {
    EventTime elapsed = now - (EventTime)startedAt / NSEC_PER_SEC;
    return elapsed < 0 || !(inputAge > elapsed);
}

#ifdef SNP_ENABLE_TEST_SUPPORT
bool SNPTestInputAgeInterruptsModifierTap(uint64_t startedAt, double now, double inputAge) {
    return InputAgeInterruptsModifierTap(startedAt, now, inputAge);
}
#endif

static uint64_t CountOtherModifierInput(void) {
    uint64_t count = 0;
    for (size_t i = 0; i < sizeof(otherModifierInput) / sizeof(otherModifierInput[0]); i++) {
        count += CGEventSourceCounterForEventType(kCGEventSourceStateCombinedSessionState, otherModifierInput[i]);
    }
    return count;
}

static bool OtherInputSinceModifierTap(uint64_t startedAt) {
    // The background monitor receives modifier events only. Quartz activity
    // timestamps let us reject chords without receiving ordinary keystrokes.
    EventTime now = GetCurrentEventTime();
    for (size_t i = 0; i < sizeof(otherModifierInput) / sizeof(otherModifierInput[0]); i++) {
        CFTimeInterval age = CGEventSourceSecondsSinceLastEventType(kCGEventSourceStateCombinedSessionState,
                                                                  otherModifierInput[i]);
        if (InputAgeInterruptsModifierTap(startedAt, now, age)) return true;
    }
    return false;
}

static void ObserveShortcutModifier(CGKeyCode key, CGEventFlags flags, uint64_t timestamp, bool background) {
    if (recordingMonitor || selecting || capturing) {
        globalModifierTap = (ModifierTapState){0};
        return;
    }
    if (modifierTapInBackground != background) globalModifierTap = (ModifierTapState){0};
    modifierTapInBackground = background;
    if (background) {
        uint64_t inputCount = CountOtherModifierInput();
        if (inputCount != modifierTapInputCount) globalModifierTap = (ModifierTapState){0};
        modifierTapInputCount = inputCount;
    }
    uint64_t startedAt = globalModifierTap.startedAt;
    unsigned matched = UpdateModifierTap(&globalModifierTap, key, flags, timestamp);
    if (matched != currentModifiers || (background && OtherInputSinceModifierTap(startedAt))) return;

    UInt32 id = currentShortcutID;
    dispatch_async(dispatch_get_main_queue(), ^{
        if (modifierShortcutHandler && id == currentShortcutID && !recordingMonitor && !selecting && !capturing)
            SNPShortcutPressed();
    });
}

static OSStatus HandleBackgroundModifierShortcut(EventHandlerCallRef next, EventRef event, void *context) {
    CGEventRef quartzEvent = CopyEventCGEvent(event);
    if (!quartzEvent) return eventNotHandledErr;
    // Posted events can be missing from the aggregate activity measurements.
    // Keep them from contributing to a background double tap.
    if (CGEventGetIntegerValueField(quartzEvent, kCGEventSourceUnixProcessID) == 0) {
        CGKeyCode key = (CGKeyCode)CGEventGetIntegerValueField(quartzEvent, kCGKeyboardEventKeycode);
        ObserveShortcutModifier(key, CGEventGetFlags(quartzEvent), CGEventGetTimestamp(quartzEvent), true);
    } else {
        globalModifierTap = (ModifierTapState){0};
    }
    CFRelease(quartzEvent);
    return eventNotHandledErr;
}

static void StopModifierShortcut(void) {
    if (!modifierShortcutHandler) return;
    RemoveEventHandler(modifierShortcutHandler);
    modifierShortcutHandler = NULL;
    [NSEvent removeMonitor:modifierShortcutLocalMonitor];
    modifierShortcutLocalMonitor = nil;
    globalModifierTap = (ModifierTapState){0};
}

static OSStatus RegisterModifierShortcut(unsigned modifiers) {
    if (modifiers != shiftKey && modifiers != controlKey && modifiers != optionKey && modifiers != cmdKey)
        return paramErr;
    if (!modifierShortcutHandler) {
        EventTypeSpec type = {kEventClassKeyboard, kEventRawKeyModifiersChanged};
        EventHandlerRef handler = NULL;
        OSStatus status = InstallEventHandler(GetEventMonitorTarget(), HandleBackgroundModifierShortcut,
                                              1, &type, NULL, &handler);
        if (status != noErr) return status;
        if (shortcut) {
            status = UnregisterEventHotKey(shortcut);
            if (status != noErr) {
                RemoveEventHandler(handler);
                return status;
            }
            shortcut = NULL;
        }
        modifierShortcutHandler = handler;
        NSEventMask localEvents = NSEventMaskFlagsChanged | NSEventMaskKeyDown | NSEventMaskKeyUp |
                                  NSEventMaskLeftMouseDown | NSEventMaskRightMouseDown |
                                  NSEventMaskOtherMouseDown | NSEventMaskScrollWheel;
        modifierShortcutLocalMonitor = [NSEvent addLocalMonitorForEventsMatchingMask:localEvents
            handler:^NSEvent *(NSEvent *event) {
                if (event.type == NSEventTypeFlagsChanged) {
                    ObserveShortcutModifier(event.keyCode, (CGEventFlags)event.modifierFlags,
                                            (uint64_t)(event.timestamp * NSEC_PER_SEC), false);
                } else {
                    globalModifierTap = (ModifierTapState){0};
                }
                return event;
            }];
    }
    currentShortcutID++;
    currentKey = 0;
    currentModifiers = modifiers;
    globalModifierTap = (ModifierTapState){0};
    return noErr;
}

static unsigned ShortcutModifiers(NSEvent *event) {
    NSEventModifierFlags flags = event.modifierFlags;
    unsigned mods = 0;
    if (flags & NSEventModifierFlagControl) mods |= controlKey;
    if (flags & NSEventModifierFlagOption) mods |= optionKey;
    if (flags & NSEventModifierFlagShift) mods |= shiftKey;
    if (flags & NSEventModifierFlagCommand) mods |= cmdKey;
    return mods;
}

static OSStatus HandleShortcut(EventHandlerCallRef next, EventRef event, void *context) {
    EventHotKeyID keyID;
    if (GetEventParameter(event, kEventParamDirectObject, typeEventHotKeyID,
                          NULL, sizeof(keyID), NULL, &keyID) != noErr ||
        !shortcut || keyID.signature != 'SnTk' || keyID.id != currentShortcutID) return eventNotHandledErr;
    if (selecting || capturing) return noErr;
    if (recordingMonitor) {
        SNPStopRecording();
        SNPShortcutRecorded(currentKey, currentModifiers, false, NULL);
    } else {
        SNPShortcutPressed();
    }
    return noErr;
}

int SNPRegisterShortcut(unsigned key, unsigned modifiers, bool doubleTap) {
    if (doubleTap) return RegisterModifierShortcut(modifiers);
    if (shortcut && currentKey == key && currentModifiers == modifiers) return noErr;
    if (!shortcutHandler) {
        EventTypeSpec type = {kEventClassKeyboard, kEventHotKeyPressed};
        OSStatus status = InstallEventHandler(GetApplicationEventTarget(), HandleShortcut, 1, &type, NULL, &shortcutHandler);
        if (status != noErr) return status;
    }
    EventHotKeyRef replacement = NULL;
    EventHotKeyID id = {'SnTk', currentShortcutID + 1};
    OSStatus status = RegisterEventHotKey(key, modifiers, id, GetApplicationEventTarget(), kEventHotKeyExclusive, &replacement);
    if (status != noErr) return status;
    if (shortcut) {
        status = UnregisterEventHotKey(shortcut);
        if (status != noErr) {
            UnregisterEventHotKey(replacement);
            return status;
        }
    }
    StopModifierShortcut();
    shortcut = replacement;
    currentShortcutID = id.id;
    currentKey = key;
    currentModifiers = modifiers;
    return noErr;
}

static BOOL MatchesMenuShortcut(NSEvent *event) {
    return trackingMenu && !modifierShortcutHandler && event.type == NSEventTypeKeyDown &&
           event.keyCode == currentKey && ShortcutModifiers(event) == currentModifiers;
}

static void CaptureFromMenuShortcut(NSEvent *event) {
    if (event.isARepeat || selecting || capturing) return;

    SNPShortcutPressed();
}

static void ObserveMenuShortcuts(void) {
    CFRunLoopRef loop = CFRunLoopGetMain();
    CFRunLoopMode menuMode = (__bridge CFRunLoopMode)NSEventTrackingRunLoopMode;
    menuKeyObserver = CFRunLoopObserverCreateWithHandler(NULL, kCFRunLoopBeforeSources, true, 0,
                                                       ^(CFRunLoopObserverRef observer, CFRunLoopActivity activity) {
        // Menus can consume key events inside their tracking loop before local monitors see them.
        // Leave other events in the queue so that AppKit handles them in order.
        NSEvent *event = [NSApp nextEventMatchingMask:NSEventMaskAny untilDate:nil
                                              inMode:NSEventTrackingRunLoopMode dequeue:NO];
        if (!MatchesMenuShortcut(event)) return;
        event = [NSApp nextEventMatchingMask:NSEventMaskAny untilDate:nil
                                      inMode:NSEventTrackingRunLoopMode dequeue:YES];
        CaptureFromMenuShortcut(event);
    });

    NSNotificationCenter *center = NSNotificationCenter.defaultCenter;
    [center addObserverForName:NSMenuDidBeginTrackingNotification object:nil queue:nil
                    usingBlock:^(NSNotification *note) {
        // A registered Carbon hotkey intercepts the key press while AppKit tracks a menu.
        // Suspend it so the menu's run loop receives the original key event.
        if (trackingMenu || !shortcut || UnregisterEventHotKey(shortcut) != noErr) return;
        shortcut = NULL;
        trackingMenu = note.object;
        CFRunLoopAddObserver(loop, menuKeyObserver, menuMode);
        menuKeyMonitor = [NSEvent addLocalMonitorForEventsMatchingMask:NSEventMaskKeyDown
                                                             handler:^NSEvent *(NSEvent *event) {
            if (!MatchesMenuShortcut(event)) return event;
            CaptureFromMenuShortcut(event);
            return nil;
        }];
    }];
    [center addObserverForName:NSMenuDidEndTrackingNotification object:nil queue:nil
                    usingBlock:^(NSNotification *note) {
        if (note.object != trackingMenu) return;
        trackingMenu = nil;
        CFRunLoopRemoveObserver(loop, menuKeyObserver, menuMode);
        [NSEvent removeMonitor:menuKeyMonitor];
        menuKeyMonitor = nil;
        if (modifierShortcutHandler) return;
        OSStatus status = SNPRegisterShortcut(currentKey, currentModifiers, false);
        if (status != noErr) SNPShortcutRestoreFailed(status);
    }];
}

void SNPStopRecording(void) {
    if (!recordingMonitor) return;
    [NSEvent removeMonitor:recordingMonitor];
    recordingMonitor = nil;
    globalModifierTap = (ModifierTapState){0};
}

void SNPRecordShortcut(uintptr_t handle) {
    SNPStopRecording();
    globalModifierTap = (ModifierTapState){0};
    NSWindow *window = (__bridge NSWindow *)(void *)handle;
    __block ModifierTapState modifierTap = {0};
    NSEventMask mask = NSEventMaskKeyDown | NSEventMaskKeyUp | NSEventMaskFlagsChanged |
                       NSEventMaskLeftMouseDown | NSEventMaskRightMouseDown | NSEventMaskOtherMouseDown |
                       NSEventMaskScrollWheel;
    recordingMonitor = [NSEvent addLocalMonitorForEventsMatchingMask:mask handler:^NSEvent *(NSEvent *event) {
        if (NSApp.keyWindow != window) return event;
        if (event.type == NSEventTypeFlagsChanged) {
            unsigned modifier = UpdateModifierTap(&modifierTap, event.keyCode, (CGEventFlags)event.modifierFlags,
                                                  (uint64_t)(event.timestamp * NSEC_PER_SEC));
            if (modifier) {
                SNPStopRecording();
                SNPShortcutRecorded(0, modifier, true, NULL);
            } else {
                bool awaitingTap = modifierTap.phase == ModifierTapFirstUp || modifierTap.phase == ModifierTapSecondDown;
                SNPShortcutRecordingChanged(ShortcutModifiers(event), awaitingTap ? modifierTap.modifier : 0);
            }
            return event;
        }
        bool interruptedTap = modifierTap.phase != ModifierTapIdle;
        modifierTap = (ModifierTapState){0};
        if (interruptedTap) SNPShortcutRecordingChanged(ShortcutModifiers(event), 0);
        if (event.type != NSEventTypeKeyDown) return event;
        if (event.isARepeat) return nil;
        unsigned mods = ShortcutModifiers(event);
        if (event.keyCode == kVK_Escape && !mods) {
            SNPStopRecording();
            SNPShortcutRecordCancelled();
            return nil;
        }

        if (!mods) {
            SNPShortcutRecordInvalid();
            return nil;
        }

        NSString *key = nil;
        switch (event.keyCode) {
            case kVK_Escape: key = @"⎋"; break;
            case kVK_Space: key = @"Space"; break;
            case kVK_Return: case kVK_ANSI_KeypadEnter: key = @"↩"; break;
            case kVK_Tab: key = @"⇥"; break;
            case kVK_Delete: key = @"⌫"; break;
            case kVK_ForwardDelete: key = @"⌦"; break;
            case kVK_LeftArrow: key = @"←"; break;
            case kVK_RightArrow: key = @"→"; break;
            case kVK_UpArrow: key = @"↑"; break;
            case kVK_DownArrow: key = @"↓"; break;
            case kVK_Home: key = @"↖"; break;
            case kVK_End: key = @"↘"; break;
            case kVK_PageUp: key = @"⇞"; break;
            case kVK_PageDown: key = @"⇟"; break;
            default: {
                NSString *characters = event.charactersIgnoringModifiers;
                if (characters.length == 1) {
                    unichar ch = [characters characterAtIndex:0];
                    if (ch >= NSF1FunctionKey && ch <= NSF20FunctionKey) {
                        key = [NSString stringWithFormat:@"F%d", ch - NSF1FunctionKey + 1];
                    } else if (ch >= 0x20 && !(ch >= 0xF700 && ch < 0xF900)) {
                        // Remove Shift as well as Option so a key such as Shift-4 is named 4.
                        key = [event charactersByApplyingModifiers:0].uppercaseString;
                        if (key.length == 0) key = characters.uppercaseString;
                    }
                }
            }
        }

        if (!key.length) {
            SNPShortcutRecordInvalid();
            return nil;
        }
        SNPStopRecording();
        SNPShortcutRecorded(event.keyCode, mods, false, (char *)key.UTF8String);
        return nil;
    }];
}

static NSScreen *PreviewScreen(CGDirectDisplayID displayID) {
    for (NSScreen *screen in NSScreen.screens) {
        if (DisplayID(screen).unsignedIntValue == displayID) return screen;
    }
    return NSScreen.mainScreen ?: NSScreen.screens.firstObject;
}

int SNPPreviewHeightLimit(unsigned displayID, int maximum) {
    NSScreen *screen = PreviewScreen(displayID);
    if (!screen) return maximum;
    CGFloat height = screen.visibleFrame.size.height;
    int available = (int)floor(height) - 32;
    int proportional = MAX(256, (int)floor(height * 0.68));
    return MAX(1, MIN(maximum, MIN(available, proportional)));
}

void SNPPlacePreview(uintptr_t handle, unsigned displayID, int width, int height) {
    NSWindow *window = (__bridge NSWindow *)(void *)handle;
    NSScreen *screen = PreviewScreen(displayID);
    if (!window || !screen) return;
    CGRect area = screen.visibleFrame;
    CGPoint origin = CGPointMake(MAX(CGRectGetMinX(area), CGRectGetMaxX(area) - width - 2),
                                 CGRectGetMinY(area) + 2);
    NSRect frame = NSMakeRect(origin.x, origin.y, width, height);
    if (!CGRectEqualToRect(window.frame, frame)) [window setFrame:frame display:NO];
}

static const CGFloat SNPLargePreviewMaxZoom = 8;
static const CGFloat SNPLargePreviewZoomStep = 1.25;
static const CGFloat SNPLargePreviewDragThreshold = 4;

@interface SNPPreviewClipView : NSClipView
- (BOOL)canPan;
@end

@implementation SNPPreviewClipView
- (NSRect)constrainBoundsRect:(NSRect)proposedBounds {
    NSRect constrained = [super constrainBoundsRect:proposedBounds];
    if (!self.documentView) return constrained;
    NSRect document = self.documentView.frame;
    if (constrained.size.width > document.size.width) {
        constrained.origin.x = NSMidX(document) - constrained.size.width / 2;
    }
    if (constrained.size.height > document.size.height) {
        constrained.origin.y = NSMidY(document) - constrained.size.height / 2;
    }
    return constrained;
}

- (BOOL)canPan {
    NSSize image = self.documentView.frame.size;
    NSSize viewport = self.bounds.size;
    return image.width > viewport.width + 0.01 || image.height > viewport.height + 0.01;
}

- (void)resetCursorRects {
    [super resetCursorRects];
    if ([self canPan]) {
        NSRect visibleImage = NSIntersectionRect(self.visibleRect, self.documentView.frame);
        if (!NSIsEmptyRect(visibleImage)) [self addCursorRect:visibleImage cursor:NSCursor.openHandCursor];
    }
}
@end

@interface SNPLargePreviewPanel : NSPanel
@property (nonatomic, strong) NSScrollView *scrollView;
@property (nonatomic, strong) SNPPreviewClipView *zoomClip;
@property (nonatomic, strong) NSView *zoomToolbar;
@property (nonatomic, strong) NSButton *zoomOutButton;
@property (nonatomic, strong) NSButton *zoomValueButton;
@property (nonatomic, strong) NSButton *zoomInButton;
@property (nonatomic) NSPoint pointerOrigin;
@property (nonatomic) NSPoint lastDragPoint;
@property (nonatomic) BOOL trackingPointer;
@property (nonatomic) BOOL pressedImage;
@property (nonatomic) BOOL pointerMoved;
- (void)installImage:(NSImage *)image;
@end

static SNPLargePreviewPanel *largePreviewPanel;

@implementation SNPLargePreviewPanel
- (BOOL)canBecomeKeyWindow { return YES; }
- (BOOL)canBecomeMainWindow { return NO; }

- (NSPoint)viewportCenter {
    NSRect bounds = self.zoomClip.bounds;
    return [self.zoomClip convertPoint:NSMakePoint(NSMidX(bounds), NSMidY(bounds)) toView:nil];
}

- (BOOL)isAtFit {
    return self.scrollView.magnification <= self.scrollView.minMagnification + 0.0001;
}

- (CGFloat)inspectionZoom {
    return self.scrollView.minMagnification < 0.9999 ? 1 : 2;
}

- (void)setZoom:(CGFloat)zoom atWindowPoint:(NSPoint)point {
    NSScrollView *scroll = self.scrollView;
    CGFloat target = MIN(scroll.maxMagnification, MAX(scroll.minMagnification, zoom));
    NSPoint anchor = [self.zoomClip convertPoint:point fromView:nil];
    [scroll setMagnification:target centeredAtPoint:anchor];
    [self invalidateCursorRectsForView:self.zoomClip];

    CGFloat current = scroll.magnification;
    self.zoomOutButton.enabled = ![self isAtFit];
    self.zoomInButton.enabled = current < scroll.maxMagnification - 0.0001;
    NSString *percentage = current < 0.1 ? [NSString stringWithFormat:@"%.1f%%", current * 100]
                                         : [NSString stringWithFormat:@"%.0f%%", current * 100];
    NSString *action = @"Fit to Window";
    if ([self isAtFit]) action = [self inspectionZoom] == 1 ? @"Actual Pixels" : @"Zoom to 200%";
    action = SNPLocalized(action);
    self.zoomValueButton.title = percentage;
    self.zoomValueButton.toolTip = action;
    self.zoomValueButton.accessibilityLabel = [NSString stringWithFormat:@"%@, %@", percentage, action];
}

- (void)toggleFitAtPoint:(NSPoint)point {
    CGFloat zoom = [self isAtFit] ? [self inspectionZoom] : self.scrollView.minMagnification;
    [self setZoom:zoom atWindowPoint:point];
}

- (void)toggleFit:(id)sender { [self toggleFitAtPoint:[self viewportCenter]]; }
- (void)zoomIn:(id)sender {
    [self setZoom:self.scrollView.magnification * SNPLargePreviewZoomStep atWindowPoint:[self viewportCenter]];
}
- (void)zoomOut:(id)sender {
    [self setZoom:self.scrollView.magnification / SNPLargePreviewZoomStep atWindowPoint:[self viewportCenter]];
}

- (BOOL)point:(NSPoint)point isInsideView:(NSView *)view {
    return NSPointInRect([view convertPoint:point fromView:nil], view.bounds);
}

- (BOOL)isOverImage:(NSPoint)point {
    return [self point:point isInsideView:self.zoomClip] &&
           [self point:point isInsideView:self.scrollView.documentView];
}

- (BOOL)handlePreviewKey:(NSEvent *)event {
    if (event.keyCode == kVK_Escape || event.keyCode == kVK_Space) {
        SNPHideLargePreview();
        return YES;
    }
    if (event.modifierFlags & (NSEventModifierFlagControl | NSEventModifierFlagOption)) return NO;
    NSString *key = event.charactersIgnoringModifiers;
    if ([key isEqualToString:@"+"] || [key isEqualToString:@"="]) {
        [self zoomIn:nil];
    } else if ([key isEqualToString:@"-"] || [key isEqualToString:@"−"]) {
        [self zoomOut:nil];
    } else if ([key isEqualToString:@"0"]) {
        [self setZoom:self.scrollView.minMagnification atWindowPoint:[self viewportCenter]];
    } else if ([key isEqualToString:@"1"]) {
        [self setZoom:1 atWindowPoint:[self viewportCenter]];
    } else {
        return NO;
    }
    return YES;
}

- (BOOL)handlePreviewPointer:(NSEvent *)event {
    NSPoint point = event.locationInWindow;
    if (event.type == NSEventTypeLeftMouseDown) {
        if ([self point:point isInsideView:self.zoomToolbar]) return NO;
        self.trackingPointer = YES;
        self.pressedImage = [self isOverImage:point];
        self.pointerMoved = NO;
        self.pointerOrigin = self.lastDragPoint = point;
        return YES;
    }
    if (!self.trackingPointer) return NO;

    CGFloat distance = hypot(point.x - self.pointerOrigin.x, point.y - self.pointerOrigin.y);
    self.pointerMoved |= distance >= SNPLargePreviewDragThreshold;
    if (event.type == NSEventTypeLeftMouseDragged) {
        if (self.pointerMoved && self.pressedImage && [self.zoomClip canPan]) {
            SNPPreviewClipView *clip = self.zoomClip;
            NSPoint previous = [clip convertPoint:self.lastDragPoint fromView:nil];
            NSPoint current = [clip convertPoint:point fromView:nil];
            NSRect bounds = NSOffsetRect(clip.bounds, previous.x - current.x, previous.y - current.y);
            [clip scrollToPoint:[clip constrainBoundsRect:bounds].origin];
            [self.scrollView reflectScrolledClipView:clip];
            self.lastDragPoint = point;
            [NSCursor.closedHandCursor set];
        }
        return YES;
    }

    self.trackingPointer = NO;
    BOOL overImage = [self isOverImage:point];
    if (self.pointerMoved) {
        [(overImage && [self.zoomClip canPan] ? NSCursor.openHandCursor : NSCursor.arrowCursor) set];
    } else if (self.pressedImage) {
        if (overImage && event.clickCount == 2) [self toggleFitAtPoint:point];
    } else if (!overImage && ![self point:point isInsideView:self.zoomToolbar]) {
        SNPHideLargePreview();
    }
    return YES;
}

- (BOOL)handlePreviewGesture:(NSEvent *)event {
    NSPoint point = event.locationInWindow;
    if (![self point:point isInsideView:self.zoomClip]) return NO;
    CGFloat zoom = self.scrollView.magnification;
    switch (event.type) {
        case NSEventTypeMagnify:
            zoom *= MAX(0.05, 1 + event.magnification);
            break;
        case NSEventTypeSmartMagnify:
            if (self.trackingPointer) self.pointerMoved = YES;
            [self toggleFitAtPoint:point];
            return YES;
        case NSEventTypeScrollWheel: {
            if (event.hasPreciseScrollingDeltas && !(event.modifierFlags & NSEventModifierFlagCommand)) return NO;
            if (event.momentumPhase != NSEventPhaseNone || event.scrollingDeltaY == 0) return YES;
            CGFloat rate = event.hasPreciseScrollingDeltas ? 0.012 : 0.15;
            zoom *= exp(event.scrollingDeltaY * rate);
            break;
        }
        default:
            return NO;
    }
    if (self.trackingPointer) self.pointerMoved = YES;
    [self setZoom:zoom atWindowPoint:point];
    return YES;
}

- (void)sendEvent:(NSEvent *)event {
    switch (event.type) {
        case NSEventTypeKeyDown:
            if ([self handlePreviewKey:event]) return;
            break;
        case NSEventTypeLeftMouseDown:
        case NSEventTypeLeftMouseDragged:
        case NSEventTypeLeftMouseUp:
            if ([self handlePreviewPointer:event]) return;
            break;
        case NSEventTypeMagnify:
        case NSEventTypeSmartMagnify:
        case NSEventTypeScrollWheel:
            if ([self handlePreviewGesture:event]) return;
            break;
        default:
            break;
    }
    [super sendEvent:event];
}

- (NSButton *)toolbarButton:(NSString *)title label:(NSString *)label action:(SEL)action frame:(NSRect)frame {
    NSButton *button = [NSButton buttonWithTitle:title target:self action:action];
    button.frame = frame;
    button.bordered = NO;
    button.font = [NSFont monospacedDigitSystemFontOfSize:13 weight:NSFontWeightMedium];
    button.contentTintColor = NSColor.whiteColor;
    button.accessibilityLabel = label;
    button.toolTip = label;
    [self.zoomToolbar addSubview:button];
    return button;
}

- (void)installZoomToolbar {
    const CGFloat width = 144, height = 30, buttonWidth = 36;
    NSRect content = self.contentView.bounds;
    NSVisualEffectView *toolbar = [[NSVisualEffectView alloc]
        initWithFrame:NSMakeRect(NSMidX(content) - width / 2, 14, width, height)];
    toolbar.material = NSVisualEffectMaterialHUDWindow;
    toolbar.blendingMode = NSVisualEffectBlendingModeWithinWindow;
    toolbar.state = NSVisualEffectStateActive;
    toolbar.appearance = [NSAppearance appearanceNamed:NSAppearanceNameDarkAqua];
    toolbar.wantsLayer = YES;
    toolbar.layer.cornerRadius = height / 2;
    toolbar.layer.masksToBounds = YES;
    toolbar.layer.borderWidth = 1;
    toolbar.layer.borderColor = [NSColor colorWithWhite:1 alpha:0.18].CGColor;
    self.zoomToolbar = toolbar;
    [self.contentView addSubview:toolbar];

    self.zoomOutButton = [self toolbarButton:@"−" label:SNPLocalized(@"Zoom Out") action:@selector(zoomOut:)
                                       frame:NSMakeRect(0, 0, buttonWidth, height)];
    self.zoomValueButton = [self toolbarButton:@"" label:SNPLocalized(@"Actual Pixels") action:@selector(toggleFit:)
                                         frame:NSMakeRect(buttonWidth, 0, width - 2 * buttonWidth, height)];
    self.zoomInButton = [self toolbarButton:@"+" label:SNPLocalized(@"Zoom In") action:@selector(zoomIn:)
                                      frame:NSMakeRect(width - buttonWidth, 0, buttonWidth, height)];
}

- (void)installImage:(NSImage *)image {
    NSRect content = self.contentView.bounds;
    CGFloat inset = MIN(36, MIN(content.size.width, content.size.height) / 8);
    NSRect viewport = NSInsetRect(content, inset, inset);
    CGFloat bottomReserve = MIN(MAX(0, 54 - inset), viewport.size.height / 4);
    viewport.origin.y += bottomReserve;
    viewport.size.height -= bottomReserve;

    NSScrollView *scroll = [[NSScrollView alloc] initWithFrame:viewport];
    self.scrollView = scroll;
    self.zoomClip = [[SNPPreviewClipView alloc] initWithFrame:scroll.contentView.frame];
    self.zoomClip.drawsBackground = NO;
    scroll.contentView = self.zoomClip;
    scroll.drawsBackground = NO;
    scroll.automaticallyAdjustsContentInsets = NO;
    scroll.horizontalScrollElasticity = NSScrollElasticityNone;
    scroll.verticalScrollElasticity = NSScrollElasticityNone;
    scroll.allowsMagnification = YES;
    scroll.maxMagnification = SNPLargePreviewMaxZoom;

    NSSize size = image.size;
    NSImageView *view = [[NSImageView alloc] initWithFrame:NSMakeRect(0, 0, size.width, size.height)];
    view.image = image;
    view.imageScaling = NSImageScaleProportionallyUpOrDown;
    view.accessibilityLabel = SNPLocalized(@"Screenshot");
    scroll.documentView = view;
    [self.contentView addSubview:scroll];
    [scroll tile];
    [self installZoomToolbar];

    NSSize visible = self.zoomClip.bounds.size;
    CGFloat fit = MIN(1, MIN(visible.width / size.width, visible.height / size.height));
    scroll.minMagnification = fit;
    [self setZoom:fit atWindowPoint:[self viewportCenter]];
}

- (void)resignKeyWindow {
    [super resignKeyWindow];
    if (largePreviewPanel == self) SNPHideLargePreview();
}
@end

int SNPShowLargePreview(const void *bytes, size_t size, unsigned displayID) {
    NSScreen *screen = PreviewScreen(displayID);
    if (!screen || !bytes || !size || largePreviewPanel) return 0;
    NSImage *image = [[NSImage alloc] initWithData:[NSData dataWithBytes:bytes length:size]];
    NSImageRep *representation = image.representations.firstObject;
    if (representation.pixelsWide <= 0 || representation.pixelsHigh <= 0) return 0;
    CGFloat displayScale = screen.backingScaleFactor;
    // At 100%, each source pixel has one backing pixel on the preview display.
    image.size = NSMakeSize(representation.pixelsWide / displayScale, representation.pixelsHigh / displayScale);

    NSRect frame = screen.visibleFrame;
    SNPLargePreviewPanel *panel = [[SNPLargePreviewPanel alloc]
        initWithContentRect:frame
        styleMask:NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel
        backing:NSBackingStoreBuffered defer:NO screen:screen];
    [panel setFrame:frame display:NO];
    panel.title = SNPLocalized(@"SnipTick Screenshot Preview");
    panel.opaque = NO;
    panel.backgroundColor = [NSColor colorWithWhite:0 alpha:0.76];
    panel.hasShadow = NO;
    panel.animationBehavior = NSWindowAnimationBehaviorNone;
    panel.level = NSModalPanelWindowLevel;
    panel.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces |
                               NSWindowCollectionBehaviorFullScreenAuxiliary |
                               NSWindowCollectionBehaviorIgnoresCycle;

    [panel installImage:image];

    largePreviewPanel = panel;
    [panel orderFrontRegardless];
    [panel makeKeyWindow];
    return largePreviewPanel == panel;
}

void SNPHideLargePreview(void) {
    SNPLargePreviewPanel *panel = largePreviewPanel;
    if (!panel) return;
    largePreviewPanel = nil;
    [panel orderOut:nil];
    SNPLargePreviewClosed();
}

SNPClipboardResult SNPWriteClipboard(const void *bytes, int size) {
    if (!bytes || size <= 0) return SNPClipboardFailed;
    return WritePNGDataToClipboard([NSData dataWithBytes:bytes length:(NSUInteger)size])
        ? SNPClipboardCopied : SNPClipboardFailed;
}
