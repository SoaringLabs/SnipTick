#import <AppKit/AppKit.h>
#import <Carbon/Carbon.h>
#import <ImageIO/ImageIO.h>
#import <QuartzCore/QuartzCore.h>
#import <ScreenCaptureKit/ScreenCaptureKit.h>
#import <os/log.h>
#include <string.h>
#include "native.h"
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

static BOOL selecting;
static BOOL capturing;
static SNPSelectionMode selectionMode;
static SNPSelectionMode hoverMode;
static BOOL windowPressed;
static CGPoint windowPressPoint;
static const CGFloat regionDragThreshold = 3;
static CGWindowID settingsWindowID;
static uint64_t windowCatalogVersion;
static NSArray<NSDictionary *> *windowCatalog;
static NSArray<NSDictionary *> *frozenMenus;
static NSDictionary<NSNumber *, id> *frozenDisplays;
static NSMenu *trackingMenu;
static CGWindowID highlightedWindow;
static CGRect highlightedFrame;
static BOOL highlightedMenu;
static NSCursor *windowCursor;
static double selectionStarted;
static BOOL loggedFirstPaint;
static os_log_t timingLog;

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
@property BOOL showsModeGuide;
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
static void CaptureWindow(CGWindowID windowID, CGDirectDisplayID displayID);
static void SetSelectionMode(SNPSelectionMode mode);
static NSArray<NSDictionary *> *ReadWindowCatalog(NSArray<NSDictionary *> *menus);
static void HighlightWindowAt(CGPoint mouse);
static void ObserveMenuShortcuts(void);
static void FreezeMenuDisplays(double eventTime, SNPSelectionMode mode, uintptr_t settingsHandle,
                               NSArray<NSDictionary *> *menus, NSArray<NSScreen *> *screens);

@implementation SNPSelectionBadgeView
- (BOOL)isFlipped { return YES; }

- (CGFloat)preferredWidth {
    if (self.detail) return MAX(234, ceil(self.detail.size.width) + 24);
    return ceil(self.title.size.width) + 16;
}

- (void)drawRect:(NSRect)dirtyRect {
    BOOL guide = self.detail != nil;
    if (guide && selecting && !loggedFirstPaint) {
        loggedFirstPaint = YES;
        os_log(timingLog, "selection draw started %{public}.2f ms after trigger",
               (CACurrentMediaTime() - selectionStarted) * 1000);
    }
    CGFloat radius = guide ? 9 : 6;
    [[NSColor colorWithWhite:0.09 alpha:(guide ? 0.94 : 0.92)] setFill];
    [[NSBezierPath bezierPathWithRoundedRect:self.bounds xRadius:radius yRadius:radius] fill];
    NSSize titleSize = self.title.size;
    if (guide) {
        [self.title drawAtPoint:NSMakePoint(round(NSMidX(self.bounds) - titleSize.width / 2), 7)];
        [self.detail drawAtPoint:NSMakePoint(round(NSMidX(self.bounds) - self.detail.size.width / 2), 27)];
    } else {
        [self.title drawAtPoint:NSMakePoint(8, (NSHeight(self.bounds) - titleSize.height) / 2)];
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
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    self.wantsLayer = YES;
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
    [self updateOverlay];
    return self;
}

- (BOOL)isFlipped { return YES; }
- (BOOL)isOpaque { return NO; }
- (BOOL)acceptsFirstResponder { return YES; }
- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }
- (NSView *)hitTest:(NSPoint)point { return [super hitTest:point] ? self : nil; }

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
    if (_guideBadge) [self updateOverlay];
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
        NSColor *accent = SelectionAccent(self.effectiveAppearance);
        _windowTint.backgroundColor = [accent colorWithAlphaComponent:0.20].CGColor;
        _windowTint.frame = selection;
        _shadowOutline.frame = CGRectInset(selection, -1.5, -1.5);
        _accentOutline.borderWidth = windowMode ? 2 : 1;
        _accentOutline.borderColor = accent.CGColor;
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
            _guideBadge.title = [[NSAttributedString alloc] initWithString:title
                attributes:@{
                    NSFontAttributeName: [NSFont systemFontOfSize:13 weight:NSFontWeightSemibold],
                    NSForegroundColorAttributeName: NSColor.whiteColor
                }];
            _guideBadge.detail = [[NSAttributedString alloc] initWithString:detail
                attributes:@{
                    NSFontAttributeName: [NSFont systemFontOfSize:11],
                    NSForegroundColorAttributeName: [NSColor colorWithWhite:0.88 alpha:1]
                }];
            _guideBadge.needsDisplay = YES;
        }
        CGFloat width = _guideBadge.preferredWidth;
        _guideBadge.frame = NSMakeRect(round(NSMidX(bounds) - width / 2), NSMinY(bounds) + 56, width, 48);
        if (!loggedFirstPaint) _guideBadge.needsDisplay = YES;
    }

    BOOL showSize = hasSelection && !windowMode;
    _sizeBadge.hidden = !showSize;
    if (showSize) {
        CGRect pixels = [self convertRectToBacking:self.selection];
        NSString *label = [NSString stringWithFormat:@"%ld × %ld",
                           lround(pixels.size.width), lround(pixels.size.height)];
        if (![_sizeBadge.title.string isEqualToString:label]) {
            _sizeBadge.title = [[NSAttributedString alloc] initWithString:label attributes:@{
                NSFontAttributeName: [NSFont monospacedDigitSystemFontOfSize:11 weight:NSFontWeightMedium],
                NSForegroundColorAttributeName: NSColor.whiteColor
            }];
            _sizeBadge.needsDisplay = YES;
        }
        CGFloat width = _sizeBadge.preferredWidth;
        CGFloat x = MIN(MAX(6, CGRectGetMinX(self.selection)), NSMaxX(bounds) - width - 6);
        CGFloat y = CGRectGetMinY(self.selection) - 28;
        if (y < 6) y = MIN(NSMaxY(bounds) - 26, CGRectGetMaxY(self.selection) + 6);
        _sizeBadge.frame = CGRectMake(x, y, width, 20);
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
        if (!windowCatalog) windowCatalog = ReadWindowCatalog(frozenMenus);
        HighlightWindowAt(targetPoint);
        if (highlightedMenu) {
            FinishRegionSelection(self.window.screen, self.selection);
        } else if (highlightedWindow != kCGNullWindowID) {
            CGWindowID target = highlightedWindow;
            CGDirectDisplayID displayID = DisplayID(self.window.screen).unsignedIntValue;
            FinishSelection();
            CaptureWindow(target, displayID);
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

static void RebuildPanels(void) {
    if (selecting) {
        FinishSelection();
        SNPSelectionCancelled();
    }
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

void SNPPrepare(void) {
    // MyGo installs its default macOS menu before the ready callback.
    NSMenu *appMenu = NSApp.mainMenu.itemArray.firstObject.submenu;
    for (NSMenuItem *item in appMenu.itemArray) {
        if (item.action != @selector(orderFrontStandardAboutPanel:)) continue;
        [appMenu removeItem:item];
        if (appMenu.itemArray.firstObject.isSeparatorItem) [appMenu removeItemAtIndex:0];
        break;
    }

    timingLog = os_log_create("dev.sniptick.mac", "capture");
    ObserveMenuShortcuts();
    (void)NSCursor.crosshairCursor;
    NSImage *camera = [NSImage imageWithSystemSymbolName:@"camera.fill" accessibilityDescription:nil];
    if (camera) {
        camera.size = NSMakeSize(22, 22);
        windowCursor = [[NSCursor alloc] initWithImage:camera hotSpot:NSMakePoint(11, 11)];
    }
    if (!windowCursor) windowCursor = NSCursor.crosshairCursor;
    RebuildPanels();
    [NSNotificationCenter.defaultCenter addObserverForName:NSApplicationDidChangeScreenParametersNotification
                                                     object:NSApp queue:nil usingBlock:^(NSNotification *note) {
        RebuildPanels();
    }];
    [[[NSWorkspace sharedWorkspace] notificationCenter] addObserverForName:NSWorkspaceActiveSpaceDidChangeNotification
                                                                     object:nil queue:NSOperationQueue.mainQueue
                                                                 usingBlock:^(NSNotification *note) {
        if (selecting) {
            FinishSelection();
            SNPSelectionCancelled();
        }
    }];
}

void SNPPlayCaptureSound(void) {
    static NSSound *sound;
    if (!sound) sound = [NSSound soundNamed:@"Pop"];
    if (sound.isPlaying) [sound stop];
    [sound play];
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

static void ShowSelection(double eventTime, SNPSelectionMode mode, uintptr_t settingsHandle) {
    selectionStarted = eventTime > 0 ? eventTime : CACurrentMediaTime();
    loggedFirstPaint = NO;
    hoverMode = mode == SNPSelectionModeAutomatic ? SNPSelectionModeAutomatic : SNPSelectionModeWindow;
    selecting = YES;
    NSWindow *settingsWindow = (__bridge NSWindow *)(void *)settingsHandle;
    NSInteger number = settingsWindow.windowNumber;
    settingsWindowID = number > 0 ? (CGWindowID)number : kCGNullWindowID;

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
    SetSelectionMode(mode);
    for (SNPSelectionPanel *panel in visiblePanels) [panel orderFrontRegardless];
    [active makeKeyWindow];
    [active makeFirstResponder:active.contentView];
    os_log(timingLog, "selection windows ordered %{public}.2f ms after trigger",
           (CACurrentMediaTime() - selectionStarted) * 1000);
}

static CGRect WindowBounds(NSDictionary *window) {
    CGRect bounds;
    return CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)window[(id)kCGWindowBounds], &bounds)
        ? bounds : CGRectZero;
}

void SNPBeginSelection(double eventTime, SNPSelectionMode mode, uintptr_t settingsHandle) {
    if (selecting || capturing || panels.count == 0) {
        SNPSelectionCancelled();
        return;
    }

    if (eventTime > 0) {
        NSArray *windows = CFBridgingRelease(CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly |
                                            kCGWindowListExcludeDesktopElements, kCGNullWindowID));
        NSMutableArray<NSDictionary *> *menus = [NSMutableArray array];
        NSMutableOrderedSet<NSScreen *> *screens = [NSMutableOrderedSet orderedSet];
        NSArray<NSScreen *> *activeScreens = NSScreen.screens;
        for (NSDictionary *window in windows) {
            if ([window[(id)kCGWindowLayer] intValue] != NSPopUpMenuWindowLevel ||
                [window[(id)kCGWindowAlpha] doubleValue] <= 0) continue;
            CGRect bounds = WindowBounds(window);
            if (CGRectIsEmpty(bounds)) continue;
            [menus addObject:window];
            for (NSScreen *screen in activeScreens) {
                if (CGRectIntersectsRect(bounds, CGDisplayBounds(DisplayID(screen).unsignedIntValue))) {
                    [screens addObject:screen];
                }
            }
        }
        if (trackingMenu && !screens.count) {
            // AppKit can begin tracking before the menu window appears in the window list.
            CGPoint pointer = NSEvent.mouseLocation;
            for (NSScreen *screen in activeScreens) {
                if (CGRectContainsPoint(screen.frame, pointer)) {
                    [screens addObject:screen];
                    break;
                }
            }
            if (!screens.count && NSScreen.mainScreen) [screens addObject:NSScreen.mainScreen];
        }
        if (screens.count) {
            FreezeMenuDisplays(eventTime, mode, settingsHandle, menus, screens.array);
            return;
        }
    }
    ShowSelection(eventTime, mode, settingsHandle);
}

static void FinishSelection(void) {
    selecting = NO;
    selectionMode = SNPSelectionModeRegion;
    windowPressed = NO;
    windowCatalogVersion++;
    windowCatalog = nil;
    frozenMenus = nil;
    frozenDisplays = nil;
    highlightedWindow = kCGNullWindowID;
    for (SNPSelectionPanel *panel in panels.allValues) {
        [panel orderOut:nil];
        [(SNPSelectionView *)panel.contentView setFrozenImage:nil];
    }
    [NSCursor.arrowCursor set];
}

static void HighlightWindowAt(CGPoint mouse) {
    NSScreen *primary = NSScreen.screens.firstObject;
    if (!primary) return;
    CGFloat desktopTop = CGRectGetMaxY(primary.frame);
    CGPoint quartzPoint = CGPointMake(mouse.x, desktopTop - mouse.y);
    CGWindowID candidate = kCGNullWindowID;
    CGRect frame = CGRectZero;
    BOOL isMenu = NO;
    for (NSDictionary *window in windowCatalog) {
        CGRect bounds = WindowBounds(window);
        if (!CGRectContainsPoint(bounds, quartzPoint)) continue;
        candidate = [window[(id)kCGWindowNumber] unsignedIntValue];
        frame = CGRectMake(bounds.origin.x, desktopTop - CGRectGetMaxY(bounds), bounds.size.width, bounds.size.height);
        isMenu = [window[(id)kCGWindowLayer] intValue] == NSPopUpMenuWindowLevel;
        break;
    }
    if (highlightedWindow == candidate && CGRectEqualToRect(highlightedFrame, frame)) return;
    highlightedWindow = candidate;
    highlightedFrame = frame;
    highlightedMenu = isMenu;

    for (SNPSelectionPanel *panel in panels.allValues) {
        SNPSelectionView *view = (SNPSelectionView *)panel.contentView;
        view.selection = CGRectIntersectsRect(frame, panel.frame)
            ? CGRectMake(CGRectGetMinX(frame) - CGRectGetMinX(panel.frame),
                         CGRectGetMaxY(panel.frame) - CGRectGetMaxY(frame), frame.size.width, frame.size.height)
            : CGRectZero;
        [view updateOverlay];
    }
}

static NSArray<NSDictionary *> *ReadWindowCatalog(NSArray<NSDictionary *> *menus) {
    NSArray *windows = CFBridgingRelease(CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly |
                                      kCGWindowListExcludeDesktopElements, kCGNullWindowID));
    NSMutableArray<NSDictionary *> *eligible = menus ? [menus mutableCopy] : [NSMutableArray array];
    for (NSDictionary *window in windows) {
        if ([window[(id)kCGWindowOwnerPID] intValue] == getpid() ||
            [window[(id)kCGWindowLayer] intValue] != 0 ||
            [window[(id)kCGWindowAlpha] doubleValue] <= 0) continue;
        CGRect bounds = WindowBounds(window);
        if (bounds.size.width >= 24 && bounds.size.height >= 24) [eligible addObject:window];
    }
    return eligible;
}

static void SetSelectionMode(SNPSelectionMode mode) {
    selectionMode = mode;
    windowPressed = NO;
    uint64_t version = ++windowCatalogVersion;
    windowCatalog = nil;
    highlightedWindow = kCGNullWindowID;
    highlightedFrame = CGRectZero;
    highlightedMenu = NO;
    for (SNPSelectionPanel *panel in panels.allValues) {
        SNPSelectionView *view = (SNPSelectionView *)panel.contentView;
        view.selection = CGRectZero;
        [view updateOverlay];
        [panel invalidateCursorRectsForView:view];
    }
    [SelectionCursor() set];
    if (!SelectsWindows()) return;

    // CGWindowList is in front-to-back order. Read it only in window mode
    // and off the main queue so the first selection frame stays fast.
    NSArray<NSDictionary *> *menus = frozenMenus;
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INTERACTIVE, 0), ^{
        NSArray<NSDictionary *> *eligible = ReadWindowCatalog(menus);
        dispatch_async(dispatch_get_main_queue(), ^{
            if (!selecting || version != windowCatalogVersion || windowCatalog) return;
            windowCatalog = eligible;
            HighlightWindowAt(windowPressed ? windowPressPoint : NSEvent.mouseLocation);
        });
    });
}

static NSData *PNGData(CGImageRef image) {
    NSMutableData *data = [NSMutableData data];
    CGImageDestinationRef writer = CGImageDestinationCreateWithData((__bridge CFMutableDataRef)data,
                                                                     CFSTR("public.png"), 1, NULL);
    if (!writer) return nil;
    CGImageDestinationAddImage(writer, image, NULL);
    BOOL ok = CGImageDestinationFinalize(writer);
    CFRelease(writer);
    return ok ? data : nil;
}

static NSData *ThumbnailData(CGImageRef image) {
    size_t width = CGImageGetWidth(image);
    size_t height = CGImageGetHeight(image);
    double scale = MIN(1.0, MIN(560.0 / width, 300.0 / height));
    CGColorSpaceRef space = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    CGContextRef ctx = CGBitmapContextCreate(NULL, MAX(1, lround(width * scale)),
                                             MAX(1, lround(height * scale)), 8, 0, space,
                                             (CGBitmapInfo)kCGImageAlphaPremultipliedLast);
    CGColorSpaceRelease(space);
    if (!ctx) return nil;
    CGContextSetInterpolationQuality(ctx, kCGInterpolationHigh);
    CGContextDrawImage(ctx, CGRectMake(0, 0, CGBitmapContextGetWidth(ctx), CGBitmapContextGetHeight(ctx)), image);
    CGImageRef thumbnail = CGBitmapContextCreateImage(ctx);
    CGContextRelease(ctx);
    if (!thumbnail) return nil;
    NSData *data = PNGData(thumbnail);
    CGImageRelease(thumbnail);
    return data;
}

static void ReturnCapture(NSData *png, NSData *thumbnail, size_t width, size_t height,
                          CGDirectDisplayID displayID, NSString *error) {
    dispatch_async(dispatch_get_main_queue(), ^{
        capturing = NO;
        SNPSelectionFinished((void *)png.bytes, (int)png.length,
                             (void *)thumbnail.bytes, (int)thumbnail.length,
                             (int)width, (int)height, displayID, (char *)error.UTF8String);
    });
}

static void EncodeCapture(CGImageRef image, NSError *error, CGDirectDisplayID displayID) {
    if (!image || error) {
        ReturnCapture(nil, nil, 0, 0, displayID, error.localizedDescription ?: SNPLocalized(@"The system didn’t return a screenshot."));
        return;
    }
    // Also keep fully transparent pixels intact in whole-window PNGs.
    NSData *png = PNGData(image);
    NSData *thumbnail = png ? ThumbnailData(image) : nil;
    ReturnCapture(png, thumbnail, CGImageGetWidth(image), CGImageGetHeight(image), displayID,
                  png ? nil : SNPLocalized(@"Couldn’t create a PNG screenshot."));
}

static void TakeScreenshot(SCContentFilter *filter, SCStreamConfiguration *config, CGDirectDisplayID displayID) {
    [SCScreenshotManager captureImageWithFilter:filter configuration:config
        completionHandler:^(CGImageRef image, NSError *error) {
        EncodeCapture(image, error, displayID);
    }];
}

static NSError *DisplayCaptureError(NSString *message) {
    return [NSError errorWithDomain:@"dev.sniptick.mac.capture" code:1
                           userInfo:@{NSLocalizedDescriptionKey: message}];
}

static void CaptureDisplayRegion(NSScreen *screen, CGRect region, BOOL preserveMenus,
                                 void (^completion)(CGImageRef, NSError *)) {
    CGDirectDisplayID displayID = DisplayID(screen).unsignedIntValue;
    if (@available(macOS 15.2, *)) {
        // Capture the composited desktop so menus, system borders and shadows survive.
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

    CGRect displayFrame = screen.frame;
    CGWindowID visibleSettingsCandidate = settingsWindowID;
    [SCShareableContent getShareableContentExcludingDesktopWindows:NO onScreenWindowsOnly:NO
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
        filter.includeMenuBar = YES;
        CGFloat scale = filter.pointPixelScale;
        if (scale <= 0) {
            completion(NULL, DisplayCaptureError(SNPLocalized(@"Couldn’t read the display’s pixel scale.")));
            return;
        }
        CGRect displayBounds = CGRectMake(0, 0, displayFrame.size.width, displayFrame.size.height);
        CGRect pixelRegion = CGRectIntegral(CGRectApplyAffineTransform(region, CGAffineTransformMakeScale(scale, scale)));
        pixelRegion = CGRectIntersection(pixelRegion, CGRectIntegral(CGRectApplyAffineTransform(displayBounds, CGAffineTransformMakeScale(scale, scale))));
        if (CGRectIsEmpty(pixelRegion)) {
            completion(NULL, DisplayCaptureError(SNPLocalized(@"The selected display disconnected or the selection is empty.")));
            return;
        }
        SCStreamConfiguration *config = [[SCStreamConfiguration alloc] init];
        config.sourceRect = CGRectApplyAffineTransform(pixelRegion, CGAffineTransformMakeScale(1 / scale, 1 / scale));
        config.width = (size_t)pixelRegion.size.width;
        config.height = (size_t)pixelRegion.size.height;
        config.showsCursor = NO;
        config.colorSpaceName = kCGColorSpaceSRGB;

        [SCScreenshotManager captureImageWithFilter:filter configuration:config completionHandler:completion];
    }];
}

static void FreezeMenuDisplays(double eventTime, SNPSelectionMode mode, uintptr_t settingsHandle,
                               NSArray<NSDictionary *> *menus, NSArray<NSScreen *> *screens) {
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
                ReturnCapture(nil, nil, 0, 0, DisplayID(screens.firstObject).unsignedIntValue, firstError.localizedDescription);
                return;
            }

            // The image is ready before the selection takes focus and ends menu tracking.
            if (menu && menu == trackingMenu) [menu cancelTrackingWithoutAnimation];
            CFRunLoopPerformBlock(loop, kCFRunLoopDefaultMode, ^{
                capturing = NO;
                frozenMenus = [menus copy];
                frozenDisplays = [images copy];
                ShowSelection(eventTime, mode, settingsHandle);
            });
        });
        CFRunLoopWakeUp(loop);
    });
}

static void FinishRegionSelection(NSScreen *screen, CGRect region) {
    NSNumber *display = screen ? DisplayID(screen) : nil;
    id frozenImage = display ? frozenDisplays[display] : nil;
    FinishSelection();
    if (!display || region.size.width < 2 || region.size.height < 2) {
        SNPSelectionCancelled();
        return;
    }
    capturing = YES;
    CGDirectDisplayID displayID = display.unsignedIntValue;
    if (frozenImage) {
        NSSize screenSize = screen.frame.size;
        dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INTERACTIVE, 0), ^{
            CGImageRef original = (__bridge CGImageRef)frozenImage;
            CGAffineTransform scale = CGAffineTransformMakeScale(CGImageGetWidth(original) / screenSize.width,
                                                                 CGImageGetHeight(original) / screenSize.height);
            CGImageRef selection = CGImageCreateWithImageInRect(original, CGRectIntegral(CGRectApplyAffineTransform(region, scale)));
            EncodeCapture(selection, nil, displayID);
            if (selection) CGImageRelease(selection);
        });
        return;
    }
    // Let the mouse event finish ordering the selection panels out before reading live pixels.
    dispatch_async(dispatch_get_main_queue(), ^{
        CaptureDisplayRegion(screen, region, NO, ^(CGImageRef image, NSError *error) {
            EncodeCapture(image, error, displayID);
        });
    });
}

static void CaptureWindow(CGWindowID windowID, CGDirectDisplayID displayID) {
    capturing = YES;
    [SCShareableContent getShareableContentExcludingDesktopWindows:YES onScreenWindowsOnly:NO
        completionHandler:^(SCShareableContent *content, NSError *error) {
        if (error) {
            ReturnCapture(nil, nil, 0, 0, displayID, error.localizedDescription);
            return;
        }
        SCWindow *target = nil;
        for (SCWindow *window in content.windows) {
            if (window.windowID == windowID) {
                target = window;
                break;
            }
        }
        if (!target) {
            ReturnCapture(nil, nil, 0, 0, displayID, SNPLocalized(@"The selected window closed or couldn’t be captured."));
            return;
        }
        SCContentFilter *filter = [[SCContentFilter alloc] initWithDesktopIndependentWindow:target];
        CGSize size = filter.contentRect.size;
        CGFloat scale = filter.pointPixelScale;
        if (size.width <= 0 || size.height <= 0 || scale <= 0) {
            ReturnCapture(nil, nil, 0, 0, displayID, SNPLocalized(@"Couldn’t read the selected window’s pixel dimensions."));
            return;
        }
        SCStreamConfiguration *config = [[SCStreamConfiguration alloc] init];
        config.width = (size_t)ceil(size.width * scale);
        config.height = (size_t)ceil(size.height * scale);
        config.showsCursor = NO;
        config.ignoreShadowsSingleWindow = YES;
        config.ignoreGlobalClipSingleWindow = YES;
        config.colorSpaceName = kCGColorSpaceSRGB;
        TakeScreenshot(filter, config, displayID);
    }];
}

static EventHotKeyRef shortcut;
static EventHandlerRef shortcutHandler;
static unsigned currentKey;
static unsigned currentModifiers;
static UInt32 currentShortcutID;
static id recordingMonitor;
static id menuKeyMonitor;
static CFRunLoopObserverRef menuKeyObserver;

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
        SNPShortcutRecorded(currentKey, currentModifiers, NULL);
    } else {
        double trigger = CACurrentMediaTime() - MAX(0, GetCurrentEventTime() - GetEventTime(event));
        SNPShortcutPressed(trigger);
    }
    return noErr;
}

int SNPRegisterShortcut(unsigned key, unsigned modifiers) {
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
    if (shortcut) UnregisterEventHotKey(shortcut);
    shortcut = replacement;
    currentShortcutID = id.id;
    currentKey = key;
    currentModifiers = modifiers;
    return noErr;
}

static BOOL MatchesMenuShortcut(NSEvent *event) {
    return trackingMenu && event.type == NSEventTypeKeyDown &&
           event.keyCode == currentKey && ShortcutModifiers(event) == currentModifiers;
}

static void CaptureFromMenuShortcut(NSEvent *event) {
    if (event.isARepeat || selecting || capturing) return;

    double trigger = CACurrentMediaTime() - MAX(0, NSProcessInfo.processInfo.systemUptime - event.timestamp);
    SNPShortcutPressed(trigger);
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
        OSStatus status = SNPRegisterShortcut(currentKey, currentModifiers);
        if (status != noErr) SNPShortcutRestoreFailed(status);
    }];
}

void SNPStopRecording(void) {
    if (!recordingMonitor) return;
    [NSEvent removeMonitor:recordingMonitor];
    recordingMonitor = nil;
}

void SNPRecordShortcut(uintptr_t handle) {
    SNPStopRecording();
    NSWindow *window = (__bridge NSWindow *)(void *)handle;
    recordingMonitor = [NSEvent addLocalMonitorForEventsMatchingMask:NSEventMaskKeyDown handler:^NSEvent *(NSEvent *event) {
        if (event.window != window) return event;
        if (event.isARepeat) return nil;
        if (event.keyCode == kVK_Escape) {
            SNPStopRecording();
            SNPShortcutRecordCancelled();
            return nil;
        }

        unsigned mods = ShortcutModifiers(event);
        if (!(mods & (cmdKey | controlKey | optionKey))) {
            SNPShortcutRecordInvalid();
            return nil;
        }

        NSString *key = nil;
        switch (event.keyCode) {
            case kVK_Space: key = @"Space"; break;
            case kVK_Return: case kVK_ANSI_KeypadEnter: key = @"↩"; break;
            case kVK_Tab: key = @"⇥"; break;
            case kVK_Delete: key = @"⌫"; break;
            case kVK_ForwardDelete: key = @"⌦"; break;
            case kVK_LeftArrow: key = @"←"; break;
            case kVK_RightArrow: key = @"→"; break;
            case kVK_UpArrow: key = @"↑"; break;
            case kVK_DownArrow: key = @"↓"; break;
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
        SNPShortcutRecorded(event.keyCode, mods, (char *)key.UTF8String);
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
    return MAX(1, MIN(maximum, (int)floor(screen.visibleFrame.size.height) - 32));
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

int SNPWriteClipboard(const void *bytes, int size) {
    if (!bytes || size <= 0) return 0;
    NSPasteboardItem *item = [[NSPasteboardItem alloc] init];
    if (![item setData:[NSData dataWithBytes:bytes length:(NSUInteger)size] forType:NSPasteboardTypePNG]) return 0;
    NSPasteboard *board = NSPasteboard.generalPasteboard;
    [board clearContents];
    return [board writeObjects:@[item]];
}
