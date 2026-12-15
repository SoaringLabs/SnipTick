#import <AppKit/AppKit.h>
#import <ImageIO/ImageIO.h>
#import "motion_darwin.h"
#include "native.h"
#include "_cgo_export.h"

void SNPPlayPinSound(const void *bytes, size_t length, bool pinned) {
    static NSSound *sounds[2];
    if (!sounds[pinned]) {
        NSData *data = [NSData dataWithBytes:bytes length:length];
        sounds[pinned] = [[NSSound alloc] initWithData:data];
    }
    NSSound *sound = sounds[pinned];
    if (sound.isPlaying) [sound stop];
    [sound play];
}

// Keep the compressed PNG in Go. ImageIO only creates a display-sized bitmap.
void *SNPPinPixels(const void *bytes, size_t length, int limit, int *width, int *height) {
    @autoreleasepool {
        if (!bytes || !length || limit <= 0)
            return NULL;
        NSData *data = [NSData dataWithBytesNoCopy:(void *)bytes length:length freeWhenDone:NO];
        CGImageSourceRef src = CGImageSourceCreateWithData((__bridge CFDataRef)data, NULL);
        if (!src)
            return NULL;
        NSDictionary *opts = @{
            (__bridge NSString *)kCGImageSourceCreateThumbnailFromImageAlways : @YES,
            (__bridge NSString *)kCGImageSourceThumbnailMaxPixelSize : @(limit)
        };
        CGImageRef image = CGImageSourceCreateThumbnailAtIndex(src, 0, (__bridge CFDictionaryRef)opts);
        CFRelease(src);
        if (!image)
            return NULL;
        size_t w = CGImageGetWidth(image), h = CGImageGetHeight(image);
        CGColorSpaceRef space = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
        void *pixels = calloc(h, w * 4);
        CGContextRef ctx =
            pixels ? CGBitmapContextCreate(pixels, w, h, 8, w * 4, space,
                                           (CGBitmapInfo)(kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big))
                   : NULL;
        CGColorSpaceRelease(space);
        if (ctx) {
            CGContextDrawImage(ctx, CGRectMake(0, 0, w, h), image);
            CGContextRelease(ctx);
            *width = (int)w;
            *height = (int)h;
        } else {
            free(pixels);
            pixels = NULL;
        }
        CGImageRelease(image);
        return pixels;
    }
}

static const CGFloat Footer = 41, CardWidth = 328, Gap = 10;
static NSScreen *PinScreen(unsigned display) {
    for (NSScreen *s in NSScreen.screens)
        if ([s.deviceDescription[@"NSScreenNumber"] unsignedIntValue] == display)
            return s;
    return NSScreen.mainScreen ?: NSScreen.screens.firstObject;
}
// Keep fractional geometry between input events. Only apply rounds to screen points.
static NSSize PinSizeInArea(NSSize size, NSRect area) {
    if (NSWidth(area) <= 0 || NSHeight(area) <= Footer || size.width <= 0 || size.height <= Footer)
        return NSZeroSize;
    CGFloat factor = MIN(1, MIN(NSWidth(area) / size.width, (NSHeight(area) - Footer) / (size.height - Footer)));
    return NSMakeSize(size.width * factor, (size.height - Footer) * factor + Footer);
}
static NSRect FitPin(NSRect f, NSRect area) {
    f.origin.x = MAX(NSMinX(area), MIN(NSMaxX(area) - NSWidth(f), NSMinX(f)));
    f.origin.y = MAX(NSMinY(area), MIN(NSMaxY(area) - NSHeight(f), NSMinY(f)));
    return f;
}
static NSRect QueueRect(NSRect area, SNPPreviewPosition corner, CGFloat height) {
    BOOL left = corner == SNPPreviewPositionTopLeft || corner == SNPPreviewPositionBottomLeft;
    BOOL top = corner == SNPPreviewPositionTopLeft || corner == SNPPreviewPositionTopRight;
    return NSMakeRect(left ? NSMinX(area) + 18 : NSMaxX(area) - 18 - CardWidth,
                      top ? NSMaxY(area) - 12 - height : NSMinY(area) + 20, CardWidth, height);
}

@interface SNPPinPanel : NSObject
@property (nonatomic, weak) NSWindow *window;
@property NSRect full, destination, start;
@property NSSize original;
@property CGFloat defaultHeight;
@property BOOL returning, moving, resizing, left, bottom, actual, hidden;
@property BOOL snapX, snapY;
@property NSPoint snapResidual;
@property NSTimeInterval snapTime;
@property NSUInteger order;
@property NSPoint down;
@property NSRect dragStart;
@property NSTimeInterval frameTime;
@property (nonatomic, strong) NSTimer *timer;
@property NSUInteger generation;
@end
static NSMutableDictionary<NSNumber *, SNPPinPanel *> *pins;
static id pinMonitor;
static NSUInteger frontOrder;
static NSRect InitialPinFrame(NSRect area, SNPPreviewPosition corner, CGFloat height) {
    NSRect origin = QueueRect(area, corner, height);
    CGFloat dx = (corner == SNPPreviewPositionTopLeft || corner == SNPPreviewPositionBottomLeft) ? 1 : -1;
    CGFloat dy = (corner == SNPPreviewPositionTopLeft || corner == SNPPreviewPositionTopRight) ? -1 : 1;
    NSRect best = FitPin(NSOffsetRect(origin, dx * (CardWidth + Gap), 0), area);
    CGFloat least = CGFLOAT_MAX;
    for (int row = 0; row <= NSHeight(area) / (height + Gap); row++) {
        for (int col = 1; col <= MAX(1, floor((NSWidth(area) - 26) / (CardWidth + Gap)) - 1); col++) {
            NSRect slot =
                FitPin(NSOffsetRect(origin, dx * col * (CardWidth + Gap), dy * row * (height + Gap)), area);
            CGFloat cost = 0;
            for (SNPPinPanel *pin in pins.allValues) {
                NSRect hit = NSIntersectionRect(NSInsetRect(pin.destination, -Gap, -Gap), slot);
                cost += NSWidth(hit) * NSHeight(hit);
            }
            if (!cost)
                return slot;
            if (cost < least) {
                best = slot;
                least = cost;
            }
        }
    }
    return best;
}
static NSRect PinStartFrame(NSRect queue, NSRect source, int sourceY) {
    // A partially clipped card has a negative offset within the preview stack.
    if (!NSIsEmptyRect(source))
        queue.origin = NSMakePoint(NSMinX(source) + 16, NSMaxY(source) - sourceY - NSHeight(queue));
    return queue;
}
static void SnapAxis(CGFloat *best, CGFloat delta) {
    if (fabs(delta) <= 8 && fabs(delta) < fabs(*best))
        *best = delta;
}
static NSRect SnapPin(SNPPinPanel *pin, NSRect f, NSRect area) {
    CGFloat x = 9, y = 9;

    for (SNPPinPanel *other in pins.allValues) {
        if (other == pin || other.hidden || other.returning)
            continue;
        NSRect r = other.full;
        if (!NSIntersectsRect(NSInsetRect(r, -24, -24), f))
            continue;
        SnapAxis(&x, NSMinX(r) - NSMinX(f));
        SnapAxis(&x, NSMaxX(r) - NSMaxX(f));
        SnapAxis(&x, NSMaxX(r) + Gap - NSMinX(f));
        SnapAxis(&x, NSMinX(r) - Gap - NSMaxX(f));
        SnapAxis(&y, NSMinY(r) - NSMinY(f));
        SnapAxis(&y, NSMaxY(r) - NSMaxY(f));
        SnapAxis(&y, NSMaxY(r) + Gap - NSMinY(f));
        SnapAxis(&y, NSMinY(r) - Gap - NSMaxY(f));
    }
    // A nearby card takes precedence over a nearly coincident screen margin.
    if (x == 9) {
        SnapAxis(&x, NSMinX(area) + Gap - NSMinX(f));
        SnapAxis(&x, NSMaxX(area) - Gap - NSMaxX(f));
    }
    if (y == 9) {
        SnapAxis(&y, NSMinY(area) + Gap - NSMinY(f));
        SnapAxis(&y, NSMaxY(area) - Gap - NSMaxY(f));
    }
    return NSOffsetRect(f, x == 9 ? 0 : x, y == 9 ? 0 : y);
}
static CGFloat Progress(NSTimeInterval start, NSTimeInterval duration) {
    CGFloat t = MIN(1, (CACurrentMediaTime() - start) / duration);
    return 1 - pow(1 - t, 3);
}
@implementation SNPPinPanel
- (void)apply {
    NSRect f = _full;
    if (_snapTime) {
        CGFloat remaining = 1 - Progress(_snapTime, 0.085);
        f.origin.x += _snapResidual.x * remaining;
        f.origin.y += _snapResidual.y * remaining;
        if (remaining <= 0)
            _snapTime = 0;
    }
    f.origin.x = round(f.origin.x);
    f.origin.y = round(f.origin.y);
    f.size.width = round(f.size.width);
    f.size.height = round(f.size.height);
    if (!NSEqualRects(f, _window.frame))
        [_window setFrame:f display:YES];
}
- (void)tick {
    if (_frameTime) {
        CGFloat t = Progress(_frameTime, 0.20);
        NSRect a = _start, b = _destination;
        _full = NSMakeRect(a.origin.x + (b.origin.x - a.origin.x) * t, a.origin.y + (b.origin.y - a.origin.y) * t,
                           a.size.width + (b.size.width - a.size.width) * t,
                           a.size.height + (b.size.height - a.size.height) * t);
        if (t >= 1) {
            _frameTime = 0;
            _full = b;
        }
    }
    [self apply];
    if (!_frameTime && !_snapTime) {
        [_timer invalidate];
        _timer = nil;
        if (_returning && _window) {
            uintptr_t handle = (uintptr_t)(__bridge void *)_window;
            dispatch_async(dispatch_get_main_queue(), ^{
                if (pins[@(handle)] == self)
                    SNPPinReturned(handle);
            });
        }
    }
}
- (void)animate {
    if (_timer)
        return;
    __weak typeof(self) weakSelf = self;
    _timer = [NSTimer timerWithTimeInterval:1.0 / 90
                                    repeats:YES
                                      block:^(NSTimer *timer) {
                                          [weakSelf tick];
                                      }];
    [NSRunLoop.mainRunLoop addTimer:_timer forMode:NSRunLoopCommonModes];
}
- (void)moveTo:(NSRect)frame animated:(BOOL)animated {
    if (!_moving)
        _snapTime = 0;
    _destination = frame;
    _start = _full;
    _frameTime = 0;
    if (animated && !SNPReducedMotion()) {
        _frameTime = CACurrentMediaTime();
        [self animate];
    } else {
        _full = frame;
        [self apply];
        if (_returning)
            [self animate];
    }
}
- (void)resizeTo:(NSSize)size anchored:(NSPoint)anchor animated:(BOOL)animated {
    NSScreen *screen = _window.screen ?: PinScreen(0);
    NSRect area = NSInsetRect(screen.visibleFrame, 4, 4);
    size = PinSizeInArea(size, area);
    if (!size.width) return;
    NSRect r = NSMakeRect(NSMinX(_full) + (NSWidth(_full) - size.width) * anchor.x,
                          NSMinY(_full) + (NSHeight(_full) - size.height) * anchor.y, size.width, size.height);
    [self moveTo:FitPin(r, area) animated:animated];
}
- (void)reset {
    _actual = NO;
    [self resizeTo:NSMakeSize(CardWidth, _defaultHeight + Footer) anchored:NSMakePoint(.5, .5) animated:YES];
}
- (void)zoom:(CGFloat)factor from:(NSRect)base anchor:(NSPoint)anchor {
    _actual = NO;
    factor = MAX(factor, MAX(256 / NSWidth(base), 90 / (NSHeight(base) - Footer)));
    [self resizeTo:NSMakeSize(NSWidth(base) * factor, (NSHeight(base) - Footer) * factor + Footer)
          anchored:anchor
          animated:NO];
}
- (void)cancelGesture {
    if (_moving || _resizing) [NSCursor.arrowCursor set];
    _moving = _resizing = _snapX = _snapY = NO;
    _snapTime = 0;
}
- (NSEvent *)event:(NSEvent *)e {
    if (_returning || _hidden)
        return e;
    NSPoint m = NSEvent.mouseLocation;
    if (_moving || _resizing) {
        if (e.type == NSEventTypeLeftMouseUp) {
            _moving = _resizing = NO;
            [NSCursor.arrowCursor set];
            return nil;
        }
        if (e.type == NSEventTypeLeftMouseDragged) {
            CGFloat dx = m.x - _down.x, dy = m.y - _down.y;
            if (_moving) {
                NSScreen *screen = _window.screen ?: PinScreen(0);
                for (NSScreen *s in NSScreen.screens)
                    if (NSPointInRect(m, s.frame)) {
                        screen = s;
                        break;
                    }
                NSRect area = screen.visibleFrame;
                NSRect f = NSOffsetRect(_dragStart, dx, dy);
                NSSize fit = PinSizeInArea(f.size, area);
                if (!fit.width) return nil;
                if (!NSEqualSizes(fit, f.size)) {
                    f.origin.x = m.x - (m.x - NSMinX(f)) * fit.width / NSWidth(f);
                    f.origin.y = m.y - (m.y - NSMinY(f)) * fit.height / NSHeight(f);
                    f.size = fit;
                    _actual = NO;
                }
                NSRect target = (e.modifierFlags & NSEventModifierFlagOption) ? f : SnapPin(self, f, area);
                BOOL snapX = target.origin.x != f.origin.x, snapY = target.origin.y != f.origin.y;
                if (snapX != _snapX || snapY != _snapY) {
                    // Ease only the magnetic correction. Pointer motion stays one-to-one.
                    _snapResidual =
                        NSMakePoint(snapX == _snapX ? 0 : MAX(-8, MIN(8, NSMinX(_window.frame) - NSMinX(target))),
                                    snapY == _snapY ? 0 : MAX(-8, MIN(8, NSMaxY(_window.frame) - NSMaxY(target))));
                    _snapTime = SNPReducedMotion() ? 0 : CACurrentMediaTime();
                    _snapX = snapX;
                    _snapY = snapY;
                    if (_snapTime)
                        [self animate];
                }
                // Permit a window to straddle displays during a drag.
                target.origin.y = MIN(NSMaxY(area) - NSHeight(f), MAX(NSMinY(area), target.origin.y));
                target.origin.x = MAX(NSMinX(area) - NSWidth(f) + 60, MIN(NSMaxX(area) - 60, target.origin.x));
                [self moveTo:target animated:NO];
                [NSCursor.closedHandCursor set];
            } else {
                CGFloat w = NSWidth(_dragStart), h = NSHeight(_dragStart) - Footer;
                CGFloat factor = 1 + ((_left ? -dx : dx) * w + (_bottom ? -dy : dy) * h) / (w * w + h * h);
                [self zoom:factor from:_dragStart anchor:NSMakePoint(_left ? 1 : 0, _bottom ? 1 : 0)];
            }
            return nil;
        }
    }
    if (e.window != _window)
        return e;
    NSPoint p = e.locationInWindow;
    CGFloat w = NSWidth(_window.frame), h = NSHeight(_window.frame);
    if (e.type == NSEventTypeScrollWheel || e.type == NSEventTypeMagnify) {
        CGFloat delta = e.type == NSEventTypeMagnify
                            ? e.magnification
                            : e.scrollingDeltaY * (e.hasPreciseScrollingDeltas ? .004 : .08);
        if (delta && e.momentumPhase == NSEventPhaseNone)
            [self zoom:exp(MAX(-.4, MIN(.4, delta)))
                  from:_full
                anchor:NSMakePoint(p.x / w, p.y / h)];
        return nil;
    }
    if (e.type != NSEventTypeLeftMouseDown)
        return e;
    _order = ++frontOrder;
    [_window orderFrontRegardless];
    _left = p.x < w / 2;
    _bottom = p.y < h / 2;
    _resizing = MIN(p.x, w - p.x) < 9 && MIN(p.y, h - p.y) < 9;
    BOOL imageArea = p.y > Footer && (p.y < h - 36 || (p.x > 38 && p.x < w - 38));
    BOOL handle = p.x > 38 && p.x < w - 38 && p.y > h - 24;
    BOOL toolbarBackground = p.y < Footer && p.x > 38 && p.x < w - 179;
    BOOL moveImage = imageArea && e.clickCount != 2;
    _moving = !_resizing && (toolbarBackground || (SNPImageDragEnabled() ? handle : moveImage));
    if (_moving || _resizing) {
        _snapTime = 0;
        _snapX = _snapY = NO;
        _down = m;
        _dragStart = _full;
        _destination = _full;
        _frameTime = 0;
        if (_moving)
            [NSCursor.closedHandCursor set];
        return nil;
    }
    if (e.clickCount == 2 && imageArea) {
        if (_actual)
            [self reset];
        else {
            _actual = YES;
            CGFloat scale = MAX(1, _window.backingScaleFactor);
            [self resizeTo:NSMakeSize(MAX(256, _original.width / scale + 16),
                                      MAX(90, _original.height / scale + 16) + Footer)
                  anchored:NSMakePoint(.5, .5)
                  animated:YES];
        }
        return nil;
    }
    return e;
}
@end

bool SNPHasHiddenPins(void) {
    for (SNPPinPanel *pin in pins.allValues)
        if (pin.hidden) return true;
    return false;
}

void SNPInterruptPinGestures(void) {
    for (SNPPinPanel *pin in pins.allValues)
        if (pin.moving || pin.resizing) [pin cancelGesture];
}

void SNPRefitPins(void) {
    SNPInterruptPinGestures();
    for (SNPPinPanel *pin in pins.allValues) {
        NSScreen *screen = pin.window.screen ?: PinScreen(0);
        NSRect area = NSInsetRect(screen.visibleFrame, 4, 4);
        NSRect frame = pin.destination;
        NSSize fit = PinSizeInArea(frame.size, area);
        if (!fit.width) continue;
        if (!NSEqualSizes(fit, frame.size)) pin.actual = NO;
        frame.size = fit;
        [pin moveTo:FitPin(frame, area) animated:!pin.hidden];
    }
}

void SNPAttachPin(uintptr_t handle, unsigned display, SNPPreviewPosition corner, int sourceY,
                  uintptr_t sourceWindow, int width, int height, int stageHeight) {
    NSWindow *w = (__bridge NSWindow *)(void *)handle;
    if (!w)
        return;
    if (!pins)
        pins = [NSMutableDictionary dictionary];
    SNPPinPanel *pin = [SNPPinPanel new];
    pin.window = w;
    pin.order = ++frontOrder;
    pin.original = NSMakeSize(width, height);
    pin.defaultHeight = stageHeight;
    NSRect area = PinScreen(display).visibleFrame;
    NSRect target = InitialPinFrame(area, corner, stageHeight + Footer);
    NSWindow *source = (__bridge NSWindow *)(void *)sourceWindow;
    NSRect start = PinStartFrame(QueueRect(area, corner, stageHeight + Footer),
                                 source ? source.frame : NSZeroRect, sourceY);
    pins[@(handle)] = pin;
    w.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces |
                           NSWindowCollectionBehaviorFullScreenAuxiliary | NSWindowCollectionBehaviorIgnoresCycle;
    w.level = NSFloatingWindowLevel;
    w.hidesOnDeactivate = NO;
    w.hasShadow = YES;
    w.acceptsMouseMovedEvents = YES;
    pin.full = start;
    [pin apply];
    [pin moveTo:target animated:YES];
    if (!pinMonitor) {
        pinMonitor = [NSEvent
            addLocalMonitorForEventsMatchingMask:NSEventMaskLeftMouseDown | NSEventMaskLeftMouseDragged |
                                                 NSEventMaskLeftMouseUp | NSEventMaskScrollWheel |
                                                 NSEventMaskMagnify
                                         handler:^NSEvent *(NSEvent *event) {
                                             if (event.type == NSEventTypeLeftMouseDown)
                                                 SNPInterruptPinGestures();
                                             for (SNPPinPanel *p in pins.allValues)
                                                 if (p.moving || p.resizing)
                                                     return [p event:event];
                                             SNPPinPanel *p = pins[@((uintptr_t)(__bridge void *)event.window)];
                                             return p ? [p event:event] : event;
                                         }];
    }
}
void SNPClosePin(uintptr_t handle) {
    SNPPinPanel *pin = pins[@(handle)];
    pin.returning = NO;
    pin.window.ignoresMouseEvents = YES;
    if (!pin.hidden && !SNPReducedMotion()) {
        NSRect f = pin.full;
        [pin moveTo:NSInsetRect(f, NSWidth(f) * (1 - SNPPanelExitScale) / 2,
                                NSHeight(f) * (1 - SNPPanelExitScale) / 2)
            animated:YES];
    }
    SNPSetPinVisible(handle, false, false);
}
void SNPDetachPin(uintptr_t handle) {
    SNPPinPanel *pin = pins[@(handle)];
    if (!pin)
        return;
    [pin.timer invalidate];
    pin.generation++;
    [pins removeObjectForKey:@(handle)];
    if (!pins.count && pinMonitor) {
        [NSEvent removeMonitor:pinMonitor];
        pinMonitor = nil;
    }
}
void SNPReturnPin(uintptr_t handle, unsigned display, SNPPreviewPosition corner) {
    SNPPinPanel *pin = pins[@(handle)];
    [pin cancelGesture];
    pin.window.ignoresMouseEvents = YES;
    pin.returning = YES;
    [pin moveTo:QueueRect(PinScreen(display).visibleFrame, corner, pin.defaultHeight + Footer) animated:!pin.hidden];
}
void SNPSetPinVisible(uintptr_t handle, bool visible, bool immediate) {
    SNPPinPanel *pin = pins[@(handle)];
    NSWindow *w = pin.window;
    if (!w)
        return;
    if (!visible) [pin cancelGesture];
    pin.hidden = !visible;
    NSUInteger token = ++pin.generation;
    if (immediate) {
        if (!visible)
            [w orderOut:nil];
        else
            [w orderFrontRegardless];
        w.alphaValue = visible ? 1 : 0;
        return;
    }
    if (visible) {
        SNPPinPanel *above = nil;
        for (SNPPinPanel *other in pins.allValues) {
            if (!other.hidden && other.order > pin.order && (!above || above.order > other.order))
                above = other;
        }
        if (above)
            [w orderWindow:NSWindowBelow relativeTo:above.window.windowNumber];
        else
            [w orderFrontRegardless];
    }
    [NSAnimationContext
        runAnimationGroup:^(NSAnimationContext *ctx) {
            ctx.duration = (SNPReducedMotion() ? SNPReducedMS : SNPPanelCloseMS) / 1000.0;
            [[w animator] setAlphaValue:visible ? 1 : 0];
        }
        completionHandler:^{
            if (token == pin.generation && !visible)
                [w orderOut:nil];
        }];
}
void SNPResetPin(uintptr_t handle) { [pins[@(handle)] reset]; }

NSSet<NSNumber *> *SNPVisiblePinNumbers(void) {
    NSMutableSet *numbers = [NSMutableSet set];
    for (SNPPinPanel *pin in pins.allValues)
        if (!pin.hidden && pin.window.isVisible)
            [numbers addObject:@(pin.window.windowNumber)];
    return numbers.copy;
}

#ifdef SNP_ENABLE_TEST_SUPPORT
int SNPTestPinGeometry(void) {
    @autoreleasepool {
        NSRect area = NSMakeRect(-1440, 50, 1440, 850);
        for (int corner = 0; corner < 4; corner++) {
            NSRect queue = QueueRect(area, corner, 215);
            NSRect first = InitialPinFrame(area, corner, 215);
            if (!NSContainsRect(area, first) || NSIntersectsRect(queue, first) ||
                fabs(NSMinX(first) - NSMinX(queue)) != CardWidth + Gap)
                return 1;
            SNPPinPanel *existing = [SNPPinPanel new];
            existing.full = existing.destination = first;
            NSMutableDictionary *saved = pins;
            pins = [@{@1 : existing} mutableCopy];
            NSRect next = InitialPinFrame(area, corner, 215);
            NSRect aligned = SnapPin(nil, NSOffsetRect(next, 3, 5), area);
            pins = saved;
            if (NSIntersectsRect(first, next) || !NSContainsRect(area, next))
                return 2;
            if (!NSEqualRects(next, aligned))
                return 3;
        }
        NSRect f = NSMakeRect(-1426, 65, 328, 221);
        NSRect snapped = SnapPin(nil, f, area);
        if (snapped.origin.x != -1430 || snapped.origin.y != 60)
            return 4;
        if (!NSEqualRects(SnapPin(nil, NSOffsetRect(f, 20, 20), area), NSOffsetRect(f, 20, 20)))
            return 5;
        for (int h = 112; h <= 312; h += 200) {
            NSSize size = NSMakeSize(328, h + Footer);
            for (int i = 0; i < 100; i++) {
                CGFloat scale = exp(i < 50 ? .004 : -.004);
                size = PinSizeInArea(NSMakeSize(size.width * scale, (size.height - Footer) * scale + Footer), area);
                if (fabs(size.width / (size.height - Footer) - 328.0 / h) > .00001) return 6;
            }
            if (fabs(size.width - 328) > .00001) return 7;
        }
        NSSize fit = PinSizeInArea(NSMakeSize(900, 1500 + Footer), area);
        if (fit.height > NSHeight(area) || fabs(fit.width / (fit.height - Footer) - .6) > .00001) return 8;
        if (PinSizeInArea(fit, NSZeroRect).width) return 9;
        SNPPinPanel *testPin = [SNPPinPanel new];
        // Start capture after mouse-down, before the matching mouse-up.
        NSMutableDictionary *saved = pins;
        pins = [@{@1 : testPin} mutableCopy];
        NSEvent *up = [NSEvent mouseEventWithType:NSEventTypeLeftMouseUp location:NSZeroPoint
                                    modifierFlags:0 timestamp:0 windowNumber:0 context:nil
                                      eventNumber:1 clickCount:1 pressure:0];
        BOOL released = up != nil;
        for (int mode = 0; mode < 2; mode++) {
            testPin.moving = mode == 0;
            testPin.resizing = mode == 1;
            SNPInterruptPinGestures();
            released &= !testPin.moving && !testPin.resizing && [testPin event:up] == up;
        }
        pins = saved;
        if (!released) return 10;
        NSRect stack = NSMakeRect(500, 30, 360, 510);
        if (NSMaxY(PinStartFrame(f, stack, -12)) != NSMaxY(stack) + 12 ||
            !NSEqualRects(PinStartFrame(f, NSZeroRect, 0), f)) return 11;
        return 0;
    }
}
#endif
