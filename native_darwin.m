#import <AppKit/AppKit.h>
#import <Carbon/Carbon.h>
#import <ImageIO/ImageIO.h>
#import <QuartzCore/QuartzCore.h>
#import <ScreenCaptureKit/ScreenCaptureKit.h>
#import <os/log.h>
#include "native.h"
#include "_cgo_export.h"

static BOOL selecting;
static BOOL capturing;
static BOOL windowMode;
static CGWindowID settingsWindowID;
static uint64_t windowCatalogVersion;
static NSArray<NSDictionary *> *windowCatalog;
static CGWindowID highlightedWindow;
static CGRect highlightedFrame;
static NSCursor *windowCursor;
static double selectionStarted;
static BOOL loggedFirstPaint;
static os_log_t timingLog;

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
@end

@interface SNPSelectionPanel : NSPanel
@end

@implementation SNPSelectionPanel
- (BOOL)canBecomeKeyWindow { return YES; }
- (BOOL)canBecomeMainWindow { return NO; }
@end

static NSMutableDictionary<NSNumber *, SNPSelectionPanel *> *panels;
static void FinishSelection(void);
static void CaptureRegion(NSScreen *screen, CGRect region);
static void CaptureWindow(CGWindowID windowID, CGDirectDisplayID displayID);
static void SetWindowMode(BOOL enabled);
static void HighlightWindowAt(CGPoint mouse);

static void DrawModeGuide(NSRect bounds) {
    NSString *title = windowMode ? @"整窗截图" : @"区域截图";
    NSString *actions = windowMode ? @"点击窗口 · 空格切换模式 · Esc 取消"
                                   : @"拖动选择区域 · 空格切换模式 · Esc 取消";
    NSDictionary *titleStyle = @{
        NSFontAttributeName: [NSFont systemFontOfSize:13 weight:NSFontWeightSemibold],
        NSForegroundColorAttributeName: NSColor.whiteColor
    };
    NSDictionary *actionsStyle = @{
        NSFontAttributeName: [NSFont systemFontOfSize:11],
        NSForegroundColorAttributeName: [NSColor colorWithWhite:0.88 alpha:1]
    };
    NSSize titleSize = [title sizeWithAttributes:titleStyle];
    NSSize actionsSize = [actions sizeWithAttributes:actionsStyle];
    CGFloat width = MAX(234, ceil(actionsSize.width) + 24);
    NSRect box = NSMakeRect(round(NSMidX(bounds) - width / 2), NSMinY(bounds) + 56, width, 48);
    [[NSColor colorWithWhite:0.09 alpha:0.94] setFill];
    [[NSBezierPath bezierPathWithRoundedRect:box xRadius:9 yRadius:9] fill];
    [title drawAtPoint:NSMakePoint(round(NSMidX(box) - titleSize.width / 2), NSMinY(box) + 7)
        withAttributes:titleStyle];
    [actions drawAtPoint:NSMakePoint(round(NSMidX(box) - actionsSize.width / 2), NSMinY(box) + 27)
        withAttributes:actionsStyle];
}

@implementation SNPSelectionView
- (BOOL)isFlipped { return YES; }
- (BOOL)isOpaque { return NO; }
- (BOOL)acceptsFirstResponder { return YES; }
- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }

- (void)resetCursorRects {
    [super resetCursorRects];
    [self addCursorRect:self.bounds cursor:windowMode ? windowCursor : NSCursor.crosshairCursor];
}

- (void)updateTrackingAreas {
    [super updateTrackingAreas];
    for (NSTrackingArea *area in self.trackingAreas) [self removeTrackingArea:area];
    NSTrackingAreaOptions options = NSTrackingMouseMoved | NSTrackingActiveAlways | NSTrackingInVisibleRect;
    [self addTrackingArea:[[NSTrackingArea alloc] initWithRect:NSZeroRect options:options owner:self userInfo:nil]];
}

- (void)mouseMoved:(NSEvent *)event {
    if (selecting && windowMode) HighlightWindowAt(NSEvent.mouseLocation);
}

- (void)drawRect:(NSRect)dirtyRect {
    if (selecting && !loggedFirstPaint) {
        loggedFirstPaint = YES;
        os_log(timingLog, "selection draw started %{public}.2f ms after trigger",
               (CACurrentMediaTime() - selectionStarted) * 1000);
    }

    NSBezierPath *shade = [NSBezierPath bezierPathWithRect:self.bounds];
    if (!CGRectIsEmpty(self.selection)) {
        [shade appendBezierPathWithRect:self.selection];
    }
    shade.windingRule = NSWindingRuleEvenOdd;
    [[NSColor colorWithWhite:0 alpha:0.23] setFill];
    [shade fill];

    if (CGRectIsEmpty(self.selection)) {
        if (self.showsModeGuide && !self.dragging) DrawModeGuide(self.bounds);
        return;
    }

    NSColor *accent = SelectionAccent(self.effectiveAppearance);
    if (windowMode) {
        [[accent colorWithAlphaComponent:0.20] setFill];
        NSRectFillUsingOperation(self.selection, NSCompositingOperationSourceOver);
    }

    [[NSColor colorWithWhite:0 alpha:0.55] setStroke];
    NSBezierPath *outline = [NSBezierPath bezierPathWithRect:CGRectInset(self.selection, -0.5, -0.5)];
    outline.lineWidth = 2;
    [outline stroke];
    [accent setStroke];
    CGFloat inset = windowMode ? 1 : 0;
    outline = [NSBezierPath bezierPathWithRect:CGRectInset(self.selection, inset, inset)];
    outline.lineWidth = windowMode ? 2 : 1;
    [outline stroke];
    if (windowMode) {
        if (self.showsModeGuide) DrawModeGuide(self.bounds);
        return;
    }

    CGRect pixels = [self convertRectToBacking:self.selection];
    NSString *label = [NSString stringWithFormat:@"%ld × %ld",
                       lround(pixels.size.width), lround(pixels.size.height)];
    NSDictionary *style = @{
        NSFontAttributeName: [NSFont monospacedDigitSystemFontOfSize:11 weight:NSFontWeightMedium],
        NSForegroundColorAttributeName: NSColor.whiteColor
    };
    NSSize size = [label sizeWithAttributes:style];
    CGFloat width = ceil(size.width) + 16;
    CGFloat x = MIN(MAX(6, CGRectGetMinX(self.selection)), CGRectGetMaxX(self.bounds) - width - 6);
    CGFloat y = CGRectGetMinY(self.selection) - 28;
    if (y < 6) y = MIN(CGRectGetMaxY(self.bounds) - 26, CGRectGetMaxY(self.selection) + 6);
    CGRect bubble = CGRectMake(x, y, width, 20);
    [[NSColor colorWithWhite:0.09 alpha:0.92] setFill];
    [[NSBezierPath bezierPathWithRoundedRect:bubble xRadius:6 yRadius:6] fill];
    [label drawAtPoint:CGPointMake(x + 8, y + (20 - size.height) / 2) withAttributes:style];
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
    if (windowMode) return;
    self.dragging = YES;
    self.moving = NO;
    self.pointer = [self pointForEvent:event];
    self.anchor = self.pointer;
    self.selection = CGRectZero;
    self.needsDisplay = YES;
}

- (void)mouseDragged:(NSEvent *)event {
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
    self.needsDisplay = YES;
}

- (void)mouseUp:(NSEvent *)event {
    if (!selecting) return;
    if (windowMode) {
        HighlightWindowAt([self.window convertPointToScreen:event.locationInWindow]);
        if (highlightedWindow != kCGNullWindowID) {
            CGWindowID target = highlightedWindow;
            CGDirectDisplayID displayID = DisplayID(self.window.screen).unsignedIntValue;
            FinishSelection();
            CaptureWindow(target, displayID);
        }
        return;
    }
    if (!self.dragging) return;
    [self mouseDragged:event];
    CGRect region = self.selection;
    NSScreen *screen = self.window.screen;
    FinishSelection();
    if (region.size.width >= 2 && region.size.height >= 2 && screen) {
        CaptureRegion(screen, region);
    } else {
        SNPSelectionCancelled();
    }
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
        } else if (!event.isARepeat && selecting) {
            SetWindowMode(!windowMode);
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

void SNPBeginSelection(double eventTime, int startInWindowMode, uintptr_t settingsHandle) {
    if (selecting || capturing || panels.count == 0) {
        SNPSelectionCancelled();
        return;
    }

    selectionStarted = eventTime > 0 ? eventTime : CACurrentMediaTime();
    loggedFirstPaint = NO;
    windowMode = NO;
    selecting = YES;
    NSWindow *settingsWindow = (__bridge NSWindow *)(void *)settingsHandle;
    NSInteger number = settingsWindow.windowNumber;
    settingsWindowID = number > 0 ? (CGWindowID)number : kCGNullWindowID;

    CGPoint pointer = NSEvent.mouseLocation;
    SNPSelectionPanel *active = nil;
    for (SNPSelectionPanel *panel in panels.allValues) {
        SNPSelectionView *view = (SNPSelectionView *)panel.contentView;
        view.selection = CGRectZero;
        view.dragging = NO;
        view.moving = NO;
        view.showsModeGuide = NO;
        view.needsDisplay = YES;
        [panel orderFrontRegardless];
        if (CGRectContainsPoint(panel.frame, pointer)) active = panel;
    }
    if (!active) active = panels.allValues.firstObject;
    ((SNPSelectionView *)active.contentView).showsModeGuide = YES;
    [active makeKeyWindow];
    [active makeFirstResponder:active.contentView];
    [NSCursor.crosshairCursor set];
    os_log(timingLog, "selection windows ordered %{public}.2f ms after trigger",
           (CACurrentMediaTime() - selectionStarted) * 1000);
    if (startInWindowMode) SetWindowMode(YES);
}

static void FinishSelection(void) {
    selecting = NO;
    windowMode = NO;
    windowCatalogVersion++;
    windowCatalog = nil;
    highlightedWindow = kCGNullWindowID;
    for (SNPSelectionPanel *panel in panels.allValues) {
        [panel orderOut:nil];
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
    for (NSDictionary *window in windowCatalog) {
        CGRect bounds;
        if (!CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)window[(id)kCGWindowBounds], &bounds) ||
            !CGRectContainsPoint(bounds, quartzPoint)) continue;
        candidate = [window[(id)kCGWindowNumber] unsignedIntValue];
        frame = CGRectMake(bounds.origin.x, desktopTop - CGRectGetMaxY(bounds), bounds.size.width, bounds.size.height);
        break;
    }
    if (highlightedWindow == candidate && CGRectEqualToRect(highlightedFrame, frame)) return;
    highlightedWindow = candidate;
    highlightedFrame = frame;

    for (SNPSelectionPanel *panel in panels.allValues) {
        SNPSelectionView *view = (SNPSelectionView *)panel.contentView;
        view.selection = CGRectIntersectsRect(frame, panel.frame)
            ? CGRectMake(CGRectGetMinX(frame) - CGRectGetMinX(panel.frame),
                         CGRectGetMaxY(panel.frame) - CGRectGetMaxY(frame), frame.size.width, frame.size.height)
            : CGRectZero;
        view.needsDisplay = YES;
    }
}

static void SetWindowMode(BOOL enabled) {
    windowMode = enabled;
    uint64_t version = ++windowCatalogVersion;
    windowCatalog = nil;
    highlightedWindow = kCGNullWindowID;
    highlightedFrame = CGRectZero;
    for (SNPSelectionPanel *panel in panels.allValues) {
        SNPSelectionView *view = (SNPSelectionView *)panel.contentView;
        view.selection = CGRectZero;
        view.needsDisplay = YES;
        [panel invalidateCursorRectsForView:view];
    }
    [(enabled ? windowCursor : NSCursor.crosshairCursor) set];
    if (!enabled) return;

    // CGWindowList is in front-to-back order. Read it only in window mode
    // and off the main queue so the first selection frame stays fast.
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INTERACTIVE, 0), ^{
        NSArray *windows = CFBridgingRelease(CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly |
                                          kCGWindowListExcludeDesktopElements, kCGNullWindowID));
        NSMutableArray<NSDictionary *> *eligible = [NSMutableArray array];
        for (NSDictionary *window in windows) {
            if ([window[(id)kCGWindowOwnerPID] intValue] == getpid() ||
                [window[(id)kCGWindowLayer] intValue] != 0 ||
                [window[(id)kCGWindowAlpha] doubleValue] <= 0) continue;
            CGRect bounds;
            if (CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)window[(id)kCGWindowBounds], &bounds) &&
                bounds.size.width >= 24 && bounds.size.height >= 24) [eligible addObject:window];
        }
        dispatch_async(dispatch_get_main_queue(), ^{
            if (!selecting || !windowMode || version != windowCatalogVersion) return;
            windowCatalog = eligible;
            HighlightWindowAt(NSEvent.mouseLocation);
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
        ReturnCapture(nil, nil, 0, 0, displayID, error.localizedDescription ?: @"系统未返回截图。");
        return;
    }
    // Also keep fully transparent pixels intact in whole-window PNGs.
    NSData *png = PNGData(image);
    NSData *thumbnail = png ? ThumbnailData(image) : nil;
    ReturnCapture(png, thumbnail, CGImageGetWidth(image), CGImageGetHeight(image), displayID,
                  png ? nil : @"无法生成 PNG 截图。");
}

static void TakeScreenshot(SCContentFilter *filter, SCStreamConfiguration *config, CGDirectDisplayID displayID) {
    [SCScreenshotManager captureImageWithFilter:filter configuration:config
        completionHandler:^(CGImageRef image, NSError *error) {
        EncodeCapture(image, error, displayID);
    }];
}

static void CaptureRegion(NSScreen *screen, CGRect region) {
    capturing = YES;
    CGDirectDisplayID displayID = DisplayID(screen).unsignedIntValue;
    if (@available(macOS 15.2, *)) {
        // Capture the composited desktop so system borders and shadows survive.
        CGRect display = CGDisplayBounds(displayID);
        CGFloat scale = screen.backingScaleFactor;
        CGAffineTransform toPixels = CGAffineTransformMakeScale(scale, scale);
        CGRect bounds = CGRectMake(0, 0, CGRectGetWidth(display), CGRectGetHeight(display));
        CGRect pixels = CGRectIntersection(CGRectIntegral(CGRectApplyAffineTransform(region, toPixels)),
                                           CGRectIntegral(CGRectApplyAffineTransform(bounds, toPixels)));
        if (CGRectIsEmpty(pixels)) {
            ReturnCapture(nil, nil, 0, 0, displayID, @"选区所在的显示器已断开或选区为空。");
            return;
        }
        CGRect rect = CGRectApplyAffineTransform(pixels, CGAffineTransformMakeScale(1 / scale, 1 / scale));
        rect = CGRectOffset(rect, CGRectGetMinX(display), CGRectGetMinY(display));
        // Let the current mouse event finish ordering the selection panels out.
        dispatch_async(dispatch_get_main_queue(), ^{
            [SCScreenshotManager captureImageInRect:rect completionHandler:^(CGImageRef image, NSError *error) {
                EncodeCapture(image, error, displayID);
            }];
        });
        return;
    }

    CGRect displayFrame = screen.frame;
    CGWindowID visibleSettingsCandidate = settingsWindowID;
    [SCShareableContent getShareableContentExcludingDesktopWindows:NO onScreenWindowsOnly:NO
        completionHandler:^(SCShareableContent *content, NSError *error) {
        if (error) {
            ReturnCapture(nil, nil, 0, 0, displayID, error.localizedDescription);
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
            ReturnCapture(nil, nil, 0, 0, displayID, @"选区所在的显示器已断开。");
            return;
        }

        NSMutableArray<SCRunningApplication *> *excluded = [NSMutableArray array];
        pid_t pid = getpid();
        for (SCRunningApplication *app in content.applications) {
            if (app.processID == pid) [excluded addObject:app];
        }
        // Keep capture UI out of the image, but include a visible Settings window.
        NSArray<SCWindow *> *exceptions = @[];
        if (visibleSettingsCandidate != kCGNullWindowID) {
            for (SCWindow *window in content.windows) {
                if (window.windowID != visibleSettingsCandidate || window.owningApplication.processID != pid ||
                    !window.isOnScreen) continue;
                exceptions = @[window];
                break;
            }
        }
        SCContentFilter *filter = [[SCContentFilter alloc] initWithDisplay:display
                                                     excludingApplications:excluded exceptingWindows:exceptions];
        filter.includeMenuBar = YES;
        CGFloat scale = filter.pointPixelScale;
        if (scale <= 0) {
            ReturnCapture(nil, nil, 0, 0, displayID, @"无法读取显示器的像素比例。");
            return;
        }
        CGRect displayBounds = CGRectMake(0, 0, displayFrame.size.width, displayFrame.size.height);
        CGRect pixelRegion = CGRectIntegral(CGRectApplyAffineTransform(region, CGAffineTransformMakeScale(scale, scale)));
        pixelRegion = CGRectIntersection(pixelRegion, CGRectIntegral(CGRectApplyAffineTransform(displayBounds, CGAffineTransformMakeScale(scale, scale))));
        SCStreamConfiguration *config = [[SCStreamConfiguration alloc] init];
        config.sourceRect = CGRectApplyAffineTransform(pixelRegion, CGAffineTransformMakeScale(1 / scale, 1 / scale));
        config.width = (size_t)pixelRegion.size.width;
        config.height = (size_t)pixelRegion.size.height;
        config.showsCursor = NO;
        config.colorSpaceName = kCGColorSpaceSRGB;

        TakeScreenshot(filter, config, displayID);
    }];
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
            ReturnCapture(nil, nil, 0, 0, displayID, @"选中的窗口已关闭或无法截图。");
            return;
        }
        SCContentFilter *filter = [[SCContentFilter alloc] initWithDesktopIndependentWindow:target];
        CGSize size = filter.contentRect.size;
        CGFloat scale = filter.pointPixelScale;
        if (size.width <= 0 || size.height <= 0 || scale <= 0) {
            ReturnCapture(nil, nil, 0, 0, displayID, @"无法读取选中窗口的像素尺寸。");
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

static OSStatus HandleShortcut(EventHandlerCallRef next, EventRef event, void *context) {
    EventHotKeyID keyID;
    if (GetEventParameter(event, kEventParamDirectObject, typeEventHotKeyID,
                          NULL, sizeof(keyID), NULL, &keyID) != noErr ||
        keyID.signature != 'SnTk' || keyID.id != currentShortcutID) return eventNotHandledErr;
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

        NSEventModifierFlags flags = event.modifierFlags;
        unsigned mods = 0;
        if (flags & NSEventModifierFlagControl) mods |= controlKey;
        if (flags & NSEventModifierFlagOption) mods |= optionKey;
        if (flags & NSEventModifierFlagShift) mods |= shiftKey;
        if (flags & NSEventModifierFlagCommand) mods |= cmdKey;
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
