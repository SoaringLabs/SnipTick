#import <AppKit/AppKit.h>
#import <Carbon/Carbon.h>
#import <ImageIO/ImageIO.h>
#import <IOKit/hidsystem/IOLLEvent.h>
#import <QuartzCore/QuartzCore.h>
#import <ScreenCaptureKit/ScreenCaptureKit.h>
#import <zlib.h>
#include <dlfcn.h>
#include <limits.h>
#include <mach/mach.h>
#include <mach/mach_vm.h>
#include <stdatomic.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <unistd.h>
#ifdef SNP_ENABLE_TEST_SUPPORT
#include <libproc.h>
#include <malloc/malloc.h>
#include <time.h>
#endif
#include "native.h"
#import "motion_darwin.h"
#include "color_picker.h"
#include "redaction.h"
#include "screenshot_text.h"
#include "selection_markup.h"
#include "scroll_capture.h"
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

// Each independent window is requested at the trigger. A click may wait for
// that request, but never starts a new capture of a window that has since changed.
typedef void (^SNPWindowSnapshotCompletion)(CGImageRef, NSString *);

@interface SNPWindowSnapshot : NSObject {
    _Atomic(BOOL) _cancelled;
}
@property (nonatomic, strong, readonly) dispatch_group_t pending;
@property (nonatomic, strong) id image;
@property (nonatomic, copy) NSString *error;
- (BOOL)isCancelled;
- (void)cancel;
- (SNPWindowSnapshotCompletion)beginRequest;
@end

@implementation SNPWindowSnapshot
- (instancetype)init {
    self = [super init];
    if (self) {
        _pending = dispatch_group_create();
        atomic_init(&_cancelled, NO);
    }
    return self;
}

- (BOOL)isCancelled {
    return atomic_load_explicit(&_cancelled, memory_order_acquire);
}

- (void)cancel {
    atomic_store_explicit(&_cancelled, YES, memory_order_release);
}

- (SNPWindowSnapshotCompletion)beginRequest {
    dispatch_group_t pending = _pending;
    dispatch_group_enter(pending);
    __weak SNPWindowSnapshot *target = self;
    return ^(CGImageRef image, NSString *error) {
        SNPWindowSnapshot *snapshot = target;
        if (snapshot && !snapshot.isCancelled) {
            snapshot.image = (__bridge id)image;
            snapshot.error = error;
        }
        // The request owns the group even when the selection has discarded this window.
        dispatch_group_leave(pending);
    };
}
@end

@interface SNPSelectionSnapshot : NSObject {
    _Atomic(BOOL) _cancelled;
}
@property (nonatomic, strong) SNPWindowCatalog *catalog;
@property (nonatomic, copy) NSDictionary<NSNumber *, SNPWindowSnapshot *> *windows;
@property (nonatomic, strong) NSMutableDictionary<NSNumber *, id> *displays;
@property (nonatomic, strong) NSError *displayError;
- (BOOL)isCancelled;
- (void)cancel;
@end

@implementation SNPSelectionSnapshot
- (instancetype)init {
    self = [super init];
    if (self) atomic_init(&_cancelled, NO);
    return self;
}

- (BOOL)isCancelled {
    return atomic_load_explicit(&_cancelled, memory_order_acquire);
}

- (void)cancel {
    atomic_store_explicit(&_cancelled, YES, memory_order_release);
}
@end

static BOOL SNPDraggingLargePreview(void);
static BOOL selecting;
static BOOL capturing;
static SNPSelectionMode selectionMode;
static BOOL translateOnRelease;
static SNPSelectionMode hoverMode;
static BOOL windowPressed;
static CGPoint windowPressPoint;
static const CGFloat regionDragThreshold = 3;
static CGWindowID settingsWindowID;
static SNPMarkupCapture *activeMarkupCapture;
static SNPSelectionSnapshot *selectionSnapshot;
static CGFloat cachedDesktopTop;
static NSMutableArray<NSMenu *> *trackedMenus;
static BOOL shortcutSuspendedForMenu;
static BOOL menuKeyObserverInstalled;
static CGWindowID highlightedWindow;
static CGRect highlightedFrame;
static BOOL highlightedMenu;
static NSNumber *highlightedBadgeDisplay;
static NSCursor *windowCursor;
static NSSound *captureSound;
static NSPanel *colorCopyToast;

// Keep the corner nearest the pointer fixed, even when the loupe flipped at a screen edge.
static NSRect ColorReceiptFrame(NSRect loupe, NSPoint pointer, NSSize size, NSRect bounds) {
    CGFloat x = pointer.x < NSMidX(loupe) ? NSMinX(loupe) : NSMaxX(loupe) - size.width;
    CGFloat y = pointer.y < NSMidY(loupe) ? NSMinY(loupe) : NSMaxY(loupe) - size.height;
    return NSMakeRect(MAX(NSMinX(bounds) + 8, MIN(x, NSMaxX(bounds) - size.width - 8)),
                      MAX(NSMinY(bounds) + 8, MIN(y, NSMaxY(bounds) - size.height - 8)),
                      size.width, size.height);
}

static void DismissColorCopyToast(void) {
    [colorCopyToast orderOut:nil];
    colorCopyToast = nil;
}

static NSString *colorCopyKey = @"C";

// Use the same layout-aware interpretation during recording and capture.
static NSString *ColorKeyForEvent(NSEvent *event) {
    if (event.modifierFlags & (NSEventModifierFlagCommand | NSEventModifierFlagControl |
                               NSEventModifierFlagOption | NSEventModifierFlagShift)) return nil;
    NSString *chars = event.charactersIgnoringModifiers;
    if (chars.length == 1) {
        unichar ch = [chars characterAtIndex:0];
        if ((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9'))
            return chars.uppercaseString;
        if (ch < 128) return nil;
    }
    // Fall back to the physical letter key with non-Latin input sources.
    static const char keys[] = {
        [kVK_ANSI_A] = 'A', [kVK_ANSI_B] = 'B', [kVK_ANSI_C] = 'C', [kVK_ANSI_D] = 'D',
        [kVK_ANSI_E] = 'E', [kVK_ANSI_F] = 'F', [kVK_ANSI_G] = 'G', [kVK_ANSI_H] = 'H',
        [kVK_ANSI_I] = 'I', [kVK_ANSI_J] = 'J', [kVK_ANSI_K] = 'K', [kVK_ANSI_L] = 'L',
        [kVK_ANSI_M] = 'M', [kVK_ANSI_N] = 'N', [kVK_ANSI_O] = 'O', [kVK_ANSI_P] = 'P',
        [kVK_ANSI_Q] = 'Q', [kVK_ANSI_R] = 'R', [kVK_ANSI_S] = 'S', [kVK_ANSI_T] = 'T',
        [kVK_ANSI_U] = 'U', [kVK_ANSI_V] = 'V', [kVK_ANSI_W] = 'W', [kVK_ANSI_X] = 'X',
        [kVK_ANSI_Y] = 'Y', [kVK_ANSI_Z] = 'Z', [kVK_ANSI_0] = '0', [kVK_ANSI_1] = '1',
        [kVK_ANSI_2] = '2', [kVK_ANSI_3] = '3', [kVK_ANSI_4] = '4', [kVK_ANSI_5] = '5',
        [kVK_ANSI_6] = '6', [kVK_ANSI_7] = '7', [kVK_ANSI_8] = '8', [kVK_ANSI_9] = '9',
    };
    unsigned code = event.keyCode;
    if (code >= sizeof(keys) || !keys[code]) return nil;
    return [NSString stringWithFormat:@"%c", keys[code]];
}

static SNPColorFormat colorPickerFormat = SNPColorFormatHEX;
static NSNumber *activeColorPickerDisplay;

@class SNPSelectionView;

typedef struct {
    BOOL down;
    BOOL hasLastPoint;
    CGPoint lastPoint;
    BOOL active;
    BOOL tracking;
    CGPoint start;
    __weak SNPSelectionView *view;
} SNPEdgeDrag;

static SNPEdgeDrag edgeDrag;
static NSTimer *edgeDragTimer;
#ifdef SNP_ENABLE_TEST_SUPPORT
static void (^snpTestFinishRegionSink)(NSScreen *screen, CGRect region, BOOL canMove, BOOL translate);
static void (^snpTestCancelSelectionSink)(void);
#endif
static NSNumber *DisplayContainingScreenPoint(CGPoint mouse);
static void ActivateSelectionView(SNPSelectionView *view);
static void ResetEdgeDragState(void);
static void StopEdgeDragTimer(void);
static void StartEdgeDragTimer(CGPoint initialPointer);
static BOOL AnySelectionViewDragging(void);
static BOOL ShouldShowColorPicker(void);
static void HideColorPickerOnAllPanels(void);
static void UpdateColorPickerAtScreenPoint(CGPoint mouse);
static void RefreshSelectionCursors(void);
static BOOL CycleColorPickerFormat(BOOL reverse, BOOL useLiveMouse);
static BOOL CopyCurrentColorAndExit(BOOL useLiveMouse);

static BOOL SelectsWindows(void) {
    return selectionMode != SNPSelectionModeRegion;
}

static NSCursor *SelectionCursor(void) {
    if (ShouldShowColorPicker()) return SNPColorCrosshairCursor();
    if (hoverMode == SNPSelectionModeAutomatic) return SelectsWindows() ? NSCursor.arrowCursor : NSCursor.crosshairCursor;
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
@property(nonatomic) BOOL showsWindowSizeBadge;
@property(nonatomic) CGSize windowPixelSizeOverride;
@property CGPoint anchor;
@property CGPoint pointer;
@property CGPoint moveStart;
@property CGRect moveRect;
@property CGRect selection;
- (void)updateOverlay;
- (void)refreshBadgeAppearance;
- (void)setFrozenImage:(id)image;
- (BOOL)updateColorPickerAtPoint:(CGPoint)viewPoint format:(SNPColorFormat)format;
- (void)hideColorPicker;
- (SNPColorLoupeView *)colorLoupe;
- (BOOL)hasColorSample;
- (CGPoint)colorSampleViewPoint;
- (NSString *)currentColorPickerFormattedValue;
- (BOOL)handleColorPickerKeyEvent:(NSEvent *)event;
@end

@interface SNPSelectionPanel : NSPanel
#ifdef SNP_ENABLE_TEST_SUPPORT
@property(nonatomic) NSUInteger snpTestMakeKeyCount;
#endif
@end

@implementation SNPSelectionPanel
- (BOOL)canBecomeKeyWindow { return YES; }
- (BOOL)canBecomeMainWindow { return NO; }
#ifdef SNP_ENABLE_TEST_SUPPORT
- (void)makeKeyWindow {
    self.snpTestMakeKeyCount++;
    [super makeKeyWindow];
}
#endif
- (void)sendEvent:(NSEvent *)event {
    // The canvas owns the whole panel. AppKit hit testing can exclude a boundary
    // point, so route pointer and cancel events through the same receiver.
    if (selecting && [self.contentView isKindOfClass:SNPSelectionView.class]) {
        SNPSelectionView *view = (SNPSelectionView *)self.contentView;
        switch (event.type) {
            case NSEventTypeLeftMouseDown: [view mouseDown:event]; return;
            case NSEventTypeLeftMouseDragged: [view mouseDragged:event]; return;
            case NSEventTypeLeftMouseUp: [view mouseUp:event]; return;
            case NSEventTypeRightMouseDown: [view rightMouseDown:event]; return;
            case NSEventTypeKeyDown:
                if (event.keyCode == kVK_Tab && [view handleColorPickerKeyEvent:event]) return;
                break;
            default: break;
        }
    }
    [super sendEvent:event];
}
@end

static NSMutableDictionary<NSNumber *, SNPSelectionPanel *> *panels;
static BOOL HasAdjacentPanelAt(CGPoint probe, SNPSelectionPanel *excluding) {
    for (NSNumber *display in panels) {
        SNPSelectionPanel *other = panels[display];
        if (other == excluding) continue;
        if (CGRectContainsPoint(other.frame, probe)) return YES;
    }
    return NO;
}

// Include only outer display boundaries (excluding seams shared with an adjacent display).
static SNPSelectionPanel *EdgePanelAt(CGPoint point) {
    NSNumber *display = DisplayContainingScreenPoint(point);
    SNPSelectionPanel *panel = display ? panels[display] : nil;
    if (!panel) return nil;
    CGRect frame = panel.frame;
    CGFloat probeX = CGRectGetWidth(frame) > 1
        ? MIN(MAX(point.x, CGRectGetMinX(frame) + 0.5), CGRectGetMaxX(frame) - 0.5)
        : CGRectGetMidX(frame);
    CGFloat probeY = CGRectGetHeight(frame) > 1
        ? MIN(MAX(point.y, CGRectGetMinY(frame) + 0.5), CGRectGetMaxY(frame) - 0.5)
        : CGRectGetMidY(frame);
    if (point.x - CGRectGetMinX(frame) <= 1 &&
        !HasAdjacentPanelAt(CGPointMake(CGRectGetMinX(frame) - 0.5, probeY), panel)) return panel;
    if (CGRectGetMaxX(frame) - point.x <= 1 &&
        !HasAdjacentPanelAt(CGPointMake(CGRectGetMaxX(frame) + 0.5, probeY), panel)) return panel;
    if (point.y - CGRectGetMinY(frame) <= 1 &&
        !HasAdjacentPanelAt(CGPointMake(probeX, CGRectGetMinY(frame) - 0.5), panel)) return panel;
    if (CGRectGetMaxY(frame) - point.y <= 1 &&
        !HasAdjacentPanelAt(CGPointMake(probeX, CGRectGetMaxY(frame) + 0.5), panel)) return panel;
    return nil;
}

static void ActivateSelectionView(SNPSelectionView *view) {
    NSWindow *window = view.window;
    if (!window) return;
    if (!window.isKeyWindow) [window makeKeyWindow];
    if (window.firstResponder != view) [window makeFirstResponder:view];
}

static void ResetEdgeDragState(void) {
    edgeDrag = (SNPEdgeDrag){0};
}

static void CancelSelection(void);
static void FinishRegionSelection(NSScreen *screen, CGRect region, BOOL canMove);
static void FinishWindowSelection(NSScreen *screen);
static void SetSelectionMode(SNPSelectionMode mode);
static void HighlightWindowAt(CGPoint mouse);
static void ObserveMenuShortcuts(void);
static void FreezeSelection(SNPSelectionMode mode, NSArray<NSScreen *> *screens, NSArray<NSDictionary *> *windows,
                            NSArray<NSDictionary *> *menus, BOOL preserveMenus);

@implementation SNPSelectionView {
    CALayer *_frozenBackground;
    NSView *_overlay;
    CALayer *_shade[4];
    CALayer *_windowTint;
    CALayer *_shadowOutline;
    CALayer *_accentOutline;
    SNPRegionHandlesLayer *_regionHandles;
    SNPSelectionSizeBadgeView *_sizeBadge;
    SNPColorPickerSampler *_colorSampler;
    SNPColorCrosshairGuideView *_crosshairGuide;
    SNPColorLoupeView *_colorLoupe;
    BOOL _hasColorSample;
    CGPoint _colorSampleViewPoint;
    CGColorRef _accentColor;
    CGColorRef _tintColor;
    CGSize _frozenPixelSize;
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    self.wantsLayer = YES;
    _frozenBackground = [CALayer layer];
    _frozenBackground.contentsGravity = kCAGravityResize;
    [self.layer addSublayer:_frozenBackground];

    // Keep the full-screen surfaces in the compositor. Only the size badge draws pixels.
    _overlay = [[NSView alloc] initWithFrame:self.bounds];
    _overlay.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    CALayer *overlayLayer = [CALayer layer];
    overlayLayer.masksToBounds = YES;
    _overlay.layer = overlayLayer;
    _overlay.wantsLayer = YES;
    [self addSubview:_overlay];
    CGColorRef shadeColor = SNPSelectionShadeColor().CGColor;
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
    _regionHandles = [SNPRegionHandlesLayer layer];
    [overlayLayer addSublayer:_regionHandles];

    _sizeBadge = [[SNPSelectionSizeBadgeView alloc] initWithFrame:NSZeroRect];
    _sizeBadge.hidden = YES;
    [self addSubview:_sizeBadge];

    _colorSampler = [[SNPColorPickerSampler alloc] init];
    _crosshairGuide = [[SNPColorCrosshairGuideView alloc] initWithFrame:self.bounds];
    _crosshairGuide.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    _crosshairGuide.hidden = YES;
    [self addSubview:_crosshairGuide];

    _colorLoupe = [[SNPColorLoupeView alloc] initWithFrame:NSMakeRect(0, 0, SNPColorLoupeWidth, SNPColorLoupeHeight)];
    _colorLoupe.hidden = YES;
    [self addSubview:_colorLoupe];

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

- (void)setFrozenImage:(id)image {
    if (image) {
        [_colorLoupe setCopyKey:colorCopyKey];
        CGImageRef cgImage = (__bridge CGImageRef)image;
        _frozenPixelSize = CGSizeMake(CGImageGetWidth(cgImage), CGImageGetHeight(cgImage));
        [_colorSampler setFrozenImage:cgImage];
    } else {
        _frozenPixelSize = CGSizeZero;
        [_colorSampler setFrozenImage:NULL];
        [self hideColorPicker];
    }
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    _frozenBackground.frame = self.bounds;
    if (image && !_frozenBackground.contents) {
        for (NSUInteger i = 0; i < 4; i++) {
            CABasicAnimation *dim = SNPFade(YES, SNPReducedMotion() ? SNPReducedMS : 220);
            dim.timingFunction = [CAMediaTimingFunction functionWithControlPoints:0.22 :1 :0.36 :1];
            [_shade[i] addAnimation:dim forKey:@"motion.dim"];
        }
    }
    _frozenBackground.contents = image;
    if (!image) {
        [_regionHandles updateForSelectionRect:CGRectZero appearance:self.effectiveAppearance scale:_regionHandles.contentsScale];
    }
    [CATransaction commit];
}

- (void)refreshBadgeAppearance {
    [_sizeBadge refreshAppearance];
    [_colorLoupe refreshAppearance];
}

- (SNPColorLoupeView *)colorLoupe { return _colorLoupe; }

- (BOOL)hasColorSample {
    return _hasColorSample;
}

- (CGPoint)colorSampleViewPoint {
    return _colorSampleViewPoint;
}

- (NSString *)currentColorPickerFormattedValue {
    if (!_hasColorSample || _colorLoupe.hidden) return nil;
    return _colorLoupe.formattedValue.length > 0 ? _colorLoupe.formattedValue : nil;
}

- (BOOL)updateColorPickerAtPoint:(CGPoint)viewPoint format:(SNPColorFormat)format {
    if (translateOnRelease || !_colorSampler.hasImage || CGRectIsEmpty(self.bounds)) {
        [self hideColorPicker];
        return NO;
    }
    CGPoint clamped = CGPointMake(MAX(0.0, MIN(NSWidth(self.bounds), viewPoint.x)),
                                  MAX(0.0, MIN(NSHeight(self.bounds), viewPoint.y)));
    CGPoint pxPt = SNPColorPixelPointForViewPoint(clamped, self.bounds.size, _colorSampler.pixelSize);
    NSInteger px = (NSInteger)llround(pxPt.x);
    NSInteger py = (NSInteger)llround(pxPt.y);
    uint8_t patchRGBA[11 * 8 * 4];
    SNPColorRGB centerRGB = {0, 0, 0};
    if (![_colorSampler samplePatchAtPixelX:px pixelY:py outCenterRGB:&centerRGB outRGBA:patchRGBA]) {
        [self hideColorPicker];
        return NO;
    }

    _colorSampleViewPoint = clamped;
    _hasColorSample = YES;

    [_crosshairGuide updateForCursorPoint:clamped];
    _crosshairGuide.hidden = NO;

    [_colorLoupe updateWithPatchRGBA:patchRGBA centerRGB:centerRGB pixelX:px pixelY:py format:format];
    CGRect loupeFrame = SNPComputeColorLoupeFrame(self.bounds, clamped, NSMakeSize(SNPColorLoupeWidth, SNPColorLoupeHeight));
    if (CGRectIsEmpty(loupeFrame)) {
        _colorLoupe.hidden = YES;
    } else {
        if (!NSEqualRects(_colorLoupe.frame, loupeFrame)) {
            _colorLoupe.frame = loupeFrame;
        }
        _colorLoupe.hidden = NO;
    }
    return YES;
}

- (void)hideColorPicker {
    _hasColorSample = NO;
    _crosshairGuide.hidden = YES;
    _colorLoupe.hidden = YES;
}

- (BOOL)handleColorPickerKeyEvent:(NSEvent *)event {
    if (!selecting || self.dragging || windowPressed || edgeDrag.active) return NO;
    NSEventModifierFlags mods = event.modifierFlags & NSEventModifierFlagDeviceIndependentFlagsMask;
    NSEventModifierFlags disallowed = NSEventModifierFlagCommand | NSEventModifierFlagControl | NSEventModifierFlagOption;
    if ((mods & disallowed) != 0) return NO;

    BOOL inGlobalPanels = (self.window != nil && [panels.allValues containsObject:(SNPSelectionPanel *)self.window]);
    if (event.keyCode == kVK_Tab) {
        BOOL reverse = (mods & NSEventModifierFlagShift) != 0;
        if (inGlobalPanels) {
            return CycleColorPickerFormat(reverse, YES);
        }
        if (!_hasColorSample) return NO;
        colorPickerFormat = SNPColorFormatNext(colorPickerFormat, reverse);
        return [self updateColorPickerAtPoint:_colorSampleViewPoint format:colorPickerFormat];
    }

    BOOL isCopyKey = [colorCopyKey isEqualToString:ColorKeyForEvent(event)];
    if (isCopyKey && !event.isARepeat) {
        if (inGlobalPanels) {
            return CopyCurrentColorAndExit(YES);
        }
        NSString *text = [self currentColorPickerFormattedValue];
        if (text.length == 0) return NO;
        SNPWriteColorTextToClipboard(text);
        [self hideColorPicker];
        return YES;
    }
    return NO;
}

- (void)setFrameSize:(NSSize)newSize {
    [super setFrameSize:newSize];
    if (_sizeBadge) [self updateOverlay];
}

- (void)viewDidChangeEffectiveAppearance {
    [super viewDidChangeEffectiveAppearance];
    if (_sizeBadge) {
        [self refreshAccentColors];
        [_sizeBadge refreshAppearance];
        [_colorLoupe refreshAppearance];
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
    CGPoint mouse = NSEvent.mouseLocation;
    if (selecting && !edgeDrag.down && !edgeDrag.active && !windowPressed && !AnySelectionViewDragging()) {
        edgeDrag.lastPoint = mouse;
        edgeDrag.hasLastPoint = YES;
    }
    if (selecting && SelectsWindows() && !windowPressed && !edgeDrag.active) HighlightWindowAt(mouse);
    if (selecting && !self.dragging && !windowPressed && !edgeDrag.active) UpdateColorPickerAtScreenPoint(mouse);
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

    // A straight drag has no area yet. Draw its outline without changing the crop.
    BOOL showOutline = hasSelection || (self.dragging && !windowMode &&
        (selection.size.width > 0 || selection.size.height > 0));
    _shadowOutline.hidden = !showOutline;
    _accentOutline.hidden = !showOutline;
    _windowTint.hidden = !hasSelection || !windowMode;
    if (showOutline) {
        if (windowMode) _windowTint.frame = selection;
        _shadowOutline.frame = CGRectInset(selection, -1.5, -1.5);
        _accentOutline.borderWidth = windowMode ? 2 : 1;
        _accentOutline.frame = windowMode ? selection : CGRectInset(selection, -0.5, -0.5);
    }

    BOOL showHandles = selecting && !windowMode && self.dragging &&
                       CGRectGetWidth(selection) >= 2.0 && CGRectGetHeight(selection) >= 2.0;
    _regionHandles.frame = overlayBounds;
    [_regionHandles updateForSelectionRect:(showHandles ? hole : CGRectZero)
                               appearance:self.effectiveAppearance
                                    scale:(self.window ? self.window.backingScaleFactor : 1.0)];

    NSRect bounds = self.bounds;
    BOOL showSize = hasSelection && (!windowMode || self.showsWindowSizeBadge);
    NSInteger pixelWidth = 0;
    NSInteger pixelHeight = 0;
    if (showSize) {
        if (windowMode && self.windowPixelSizeOverride.width > 0.0 && self.windowPixelSizeOverride.height > 0.0) {
            pixelWidth = (NSInteger)llround(self.windowPixelSizeOverride.width);
            pixelHeight = (NSInteger)llround(self.windowPixelSizeOverride.height);
        } else {
            CGFloat fallbackScale = (self.window && self.window.backingScaleFactor > 0.0)
                ? self.window.backingScaleFactor : 1.0;
            CGRect pixels = SNPSelectionPixelRectForRegion(self.selection, bounds.size, _frozenPixelSize, fallbackScale);
            pixelWidth = (NSInteger)llround(CGRectGetWidth(pixels));
            pixelHeight = (NSInteger)llround(CGRectGetHeight(pixels));
        }
        if (pixelWidth <= 0 || pixelHeight <= 0) showSize = NO;
    }

    if (showSize) {
        NSSize badgeSize = [_sizeBadge updatePixelWidth:pixelWidth height:pixelHeight];
        CGRect visibleFlipped = bounds;
        if (self.window) {
            CGRect pf = self.window.frame;
            NSScreen *screen = self.window.screen;
            CGRect vf = (screen && CGRectIntersectsRect(screen.frame, pf)) ? CGRectIntersection(screen.visibleFrame, pf) : pf;
            if (!CGRectIsEmpty(vf)) {
                visibleFlipped = CGRectMake(CGRectGetMinX(vf) - CGRectGetMinX(pf),
                                            CGRectGetMaxY(pf) - CGRectGetMaxY(vf),
                                            CGRectGetWidth(vf),
                                            CGRectGetHeight(vf));
            }
        }
        CGRect sizeFrame = SNPComputeSizeBadgeFrame(bounds, visibleFlipped, self.selection,
                                                    badgeSize, NULL, 0, NULL);
        if (CGRectIsEmpty(sizeFrame)) {
            _sizeBadge.hidden = YES;
        } else {
            _sizeBadge.hidden = NO;
            if (!NSEqualRects(_sizeBadge.frame, sizeFrame)) {
                _sizeBadge.frame = sizeFrame;
                [_sizeBadge layoutSubtreeIfNeeded];
            }
        }
    } else {
        _sizeBadge.hidden = YES;
    }
    [CATransaction commit];
}

- (CGPoint)selectionPoint:(CGPoint)windowPoint {
    CGPoint point = [self convertPoint:windowPoint fromView:nil];
    return CGPointMake(MAX(0, MIN(self.bounds.size.width, point.x)),
                       MAX(0, MIN(self.bounds.size.height, point.y)));
}

- (void)mouseDown:(NSEvent *)event {
    if (!selecting) return;
    // Never let a delayed AppKit mouseDown reset anchor or selection when an
    // edge fallback or drag gesture is already in flight.
    if (self.dragging || AnySelectionViewDragging() || edgeDrag.tracking) {
        if (edgeDrag.view == self) ActivateSelectionView(self);
        return;
    }
    if (edgeDrag.active && edgeDrag.view) {
        SNPSelectionView *edgeView = edgeDrag.view;
        ActivateSelectionView(edgeView);
        if (selectionMode == SNPSelectionModeWindow) return;
        CGPoint edgeWindowPoint = [edgeView.window convertPointFromScreen:edgeDrag.start];
        edgeView.anchor = [edgeView selectionPoint:edgeWindowPoint];
        if (selectionMode == SNPSelectionModeAutomatic) {
            edgeView.pointer = edgeView.anchor;
            windowPressed = YES;
            windowPressPoint = edgeDrag.start;
            HideColorPickerOnAllPanels();
            RefreshSelectionCursors();
            HighlightWindowAt(edgeDrag.start);
        } else {
            CGPoint screenPoint = [self.window convertPointToScreen:event.locationInWindow];
            CGPoint currentWindowPoint = [edgeView.window convertPointFromScreen:screenPoint];
            edgeView.dragging = YES;
            edgeView.moving = NO;
            edgeDrag.tracking = YES;
            HideColorPickerOnAllPanels();
            RefreshSelectionCursors();
            [edgeView dragToWindowPoint:currentWindowPoint];
        }
        return;
    }
    ActivateSelectionView(self);
    if (selectionMode == SNPSelectionModeWindow) return;
    CGPoint screenPoint = [self.window convertPointToScreen:event.locationInWindow];
    SNPSelectionPanel *edgePanel = EdgePanelAt(screenPoint);
    self.pointer = [self selectionPoint:event.locationInWindow];
    self.anchor = self.pointer;
    if (selectionMode == SNPSelectionModeAutomatic) {
        windowPressed = YES;
        windowPressPoint = screenPoint;
        if (edgePanel && edgePanel.contentView == self) {
            edgeDrag.active = YES;
            edgeDrag.tracking = NO;
            edgeDrag.start = screenPoint;
            edgeDrag.view = self;
            edgeDrag.down = YES;
        } else {
            edgeDrag.active = NO;
            edgeDrag.tracking = NO;
            edgeDrag.view = nil;
        }
        HideColorPickerOnAllPanels();
        RefreshSelectionCursors();
        HighlightWindowAt(windowPressPoint);
        return;
    }
    self.dragging = YES;
    self.moving = NO;
    self.selection = CGRectZero;
    if (edgePanel && edgePanel.contentView == self) {
        edgeDrag.active = YES;
        edgeDrag.tracking = YES;
        edgeDrag.start = screenPoint;
        edgeDrag.view = self;
        edgeDrag.down = YES;
    } else {
        edgeDrag.active = NO;
        edgeDrag.tracking = NO;
        edgeDrag.view = nil;
    }
    HideColorPickerOnAllPanels();
    RefreshSelectionCursors();
    [self updateOverlay];
}

- (void)mouseDragged:(NSEvent *)event {
    if (!selecting) return;
    if (edgeDrag.active && edgeDrag.view && edgeDrag.view != self) {
        CGPoint screenPoint = [self.window convertPointToScreen:event.locationInWindow];
        SNPSelectionView *edgeView = edgeDrag.view;
        [edgeView dragToWindowPoint:[edgeView.window convertPointFromScreen:screenPoint]];
        return;
    }
    [self dragToWindowPoint:event.locationInWindow];
}

- (void)dragToWindowPoint:(CGPoint)windowPoint {
    if (!windowPressed && !self.dragging && edgeDrag.active && edgeDrag.view == self) {
        CGPoint point = [self.window convertPointToScreen:windowPoint];
        if (hypot(point.x - edgeDrag.start.x, point.y - edgeDrag.start.y) < regionDragThreshold) return;
        edgeDrag.tracking = YES;
        ActivateSelectionView(self);
        self.anchor = [self selectionPoint:[self.window convertPointFromScreen:edgeDrag.start]];
        self.dragging = YES;
        self.moving = NO;
        SetSelectionMode(SNPSelectionModeRegion);
    } else if (windowPressed) {
        // Measure before clamping to the display so a drag at its edge is still a drag.
        CGPoint point = [self.window convertPointToScreen:windowPoint];
        if (hypot(point.x - windowPressPoint.x, point.y - windowPressPoint.y) < regionDragThreshold) return;
        if (edgeDrag.active && edgeDrag.view == self) edgeDrag.tracking = YES;
        self.dragging = YES;
        SetSelectionMode(SNPSelectionModeRegion);
    }
    if (!self.dragging) return;
    self.pointer = [self selectionPoint:windowPoint];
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

- (void)finishMouseUpAtWindowPoint:(CGPoint)windowPoint {
    if (!selecting) return;
    BOOL ownedEdgePress = edgeDrag.active && edgeDrag.view == self;
    BOOL edgeClickPending = !self.dragging && !edgeDrag.tracking &&
        ((windowPressed && EdgePanelAt(windowPressPoint) != nil) || ownedEdgePress);
    if (edgeClickPending) {
        CGPoint targetPoint = ownedEdgePress ? edgeDrag.start : windowPressPoint;
        windowPressed = NO;
        edgeDrag.active = NO;
        edgeDrag.tracking = NO;
        edgeDrag.view = nil;
        edgeDrag.down = NO;
        SNPSelectionPanel *edgePanel = selectionMode == SNPSelectionModeAutomatic ? EdgePanelAt(targetPoint) : nil;
        if (edgePanel) {
            FinishRegionSelection(edgePanel.screen, edgePanel.contentView.bounds, YES);
            return;
        }
    }
    if (windowPressed || self.dragging) [self dragToWindowPoint:windowPoint];
    if (ownedEdgePress) {
        edgeDrag.active = NO;
        edgeDrag.tracking = NO;
        edgeDrag.view = nil;
        edgeDrag.down = NO;
    }
    if (SelectsWindows()) {
        if (selectionMode == SNPSelectionModeAutomatic && !windowPressed) return;
        CGPoint releasePoint = [self.window convertPointToScreen:windowPoint];
        CGPoint targetPoint = windowPressed ? windowPressPoint : releasePoint;
        windowPressed = NO;
        SNPSelectionPanel *edgePanel = selectionMode == SNPSelectionModeAutomatic ? EdgePanelAt(targetPoint) : nil;
        if (edgePanel) {
            FinishRegionSelection(edgePanel.screen, edgePanel.contentView.bounds, YES);
            return;
        }
        HighlightWindowAt(targetPoint);
        if (highlightedMenu) {
            FinishRegionSelection(self.window.screen, self.selection, NO);
        } else if (highlightedWindow != kCGNullWindowID) {
            FinishWindowSelection(self.window.screen);
        } else {
            HighlightWindowAt(releasePoint);
            UpdateColorPickerAtScreenPoint(releasePoint);
            RefreshSelectionCursors();
        }
        return;
    }
    if (!self.dragging) return;
    CGRect region = self.selection;
    NSScreen *screen = self.window.screen;
    self.dragging = NO;
    FinishRegionSelection(screen, region, YES);
}

- (void)mouseUp:(NSEvent *)event {
    if (!selecting) return;
    if (edgeDrag.active && edgeDrag.view && edgeDrag.view != self) {
        CGPoint screenPoint = [self.window convertPointToScreen:event.locationInWindow];
        SNPSelectionView *edgeView = edgeDrag.view;
        [edgeView finishMouseUpAtWindowPoint:[edgeView.window convertPointFromScreen:screenPoint]];
        return;
    }
    [self finishMouseUpAtWindowPoint:event.locationInWindow];
}

- (void)rightMouseDown:(NSEvent *)event {
    if (!selecting) return;
    CancelSelection();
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
        } else if (!translateOnRelease && !event.isARepeat && selecting && !windowPressed && !edgeDrag.active) {
            SetSelectionMode(SelectsWindows() ? SNPSelectionModeRegion : hoverMode);
        }
    } else {
        [self handleColorPickerKeyEvent:event];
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

#ifdef SNP_ENABLE_TEST_SUPPORT
- (BOOL)snpTestHasVisibleOutline {
    return !_accentOutline.hidden && !CGRectIsEmpty(_accentOutline.frame);
}
#endif
@end

// At a display boundary macOS can withhold the entire mouse sequence from
// the panel. Share unified edge state with normal AppKit dispatch.
static void SampleEdgeDrag(SNPEdgeDrag *edge, BOOL down, CGPoint point) {
    if (!selecting) {
        edge->down = down;
        edge->active = NO;
        edge->tracking = NO;
        edge->view = nil;
        return;
    }
    BOOL began = down && !edge->down;
    CGPoint prevPoint = edge->lastPoint;
    BOOL hasPrevPoint = edge->hasLastPoint;
    edge->down = down;
    edge->lastPoint = point;
    edge->hasLastPoint = YES;

    if (began && !edge->active && selectionMode != SNPSelectionModeWindow &&
        !windowPressed && !AnySelectionViewDragging()) {
        CGPoint startPoint = point;
        SNPSelectionPanel *panel = EdgePanelAt(point);
        if (!panel && hasPrevPoint) {
            panel = EdgePanelAt(prevPoint);
            if (panel) startPoint = prevPoint;
        }
        if (panel && [panel.contentView isKindOfClass:SNPSelectionView.class]) {
            SNPSelectionView *edgeView = (SNPSelectionView *)panel.contentView;
            edge->active = YES;
            edge->tracking = NO;
            edge->start = startPoint;
            edge->view = edgeView;
            ActivateSelectionView(edgeView);
            if (selectionMode == SNPSelectionModeAutomatic) {
                edgeView.anchor = [edgeView selectionPoint:[edgeView.window convertPointFromScreen:startPoint]];
                edgeView.pointer = edgeView.anchor;
                HideColorPickerOnAllPanels();
                RefreshSelectionCursors();
                HighlightWindowAt(startPoint);
            }
        }
    }
    if (!edge->active) return;
    SNPSelectionView *view = edge->view;
    if (!view) {
        edge->active = NO;
        edge->tracking = NO;
        return;
    }
    if (!edge->tracking) {
        if (selectionMode == SNPSelectionModeWindow || (AnySelectionViewDragging() && !view.dragging)) {
            edge->active = NO;
            edge->view = nil;
            return;
        }
        if (view.dragging) {
            edge->tracking = YES;
        } else if (!down) {
            edge->active = NO;
            edge->tracking = NO;
            edge->view = nil;
            windowPressed = NO;
            if (selectionMode == SNPSelectionModeAutomatic) {
                FinishRegionSelection(view.window.screen, view.bounds, YES);
            }
            return;
        } else {
            if (hypot(point.x - edge->start.x, point.y - edge->start.y) < regionDragThreshold) {
                return;
            }
            edge->tracking = YES;
            ActivateSelectionView(view);
            view.anchor = [view selectionPoint:[view.window convertPointFromScreen:edge->start]];
            view.dragging = YES;
            view.moving = NO;
            SetSelectionMode(SNPSelectionModeRegion);
        }
    }
    [view dragToWindowPoint:[view.window convertPointFromScreen:point]];
    if (!down) {
        CGRect region = view.selection;
        NSScreen *screen = view.window.screen;
        edge->active = NO;
        edge->tracking = NO;
        edge->view = nil;
        view.dragging = NO;
        FinishRegionSelection(screen, region, YES);
    }
}

static void EdgeDragTimerTick(BOOL down, CGPoint point) {
    if (!selecting) return;
    CGPoint prevPoint = edgeDrag.lastPoint;
    BOOL hasPrevPoint = edgeDrag.hasLastPoint;
    if (down || edgeDrag.down || edgeDrag.active) {
        SampleEdgeDrag(&edgeDrag, down, point);
        return;
    }
    edgeDrag.lastPoint = point;
    edgeDrag.hasLastPoint = YES;
    if (selectionMode == SNPSelectionModeAutomatic && !windowPressed &&
        (!hasPrevPoint || !CGPointEqualToPoint(prevPoint, point))) {
        SNPSelectionPanel *currentEdge = EdgePanelAt(point);
        SNPSelectionPanel *prevEdge = hasPrevPoint ? EdgePanelAt(prevPoint) : nil;
        if (currentEdge || prevEdge) {
            // At the menu bar even mouseMoved can be missing.
            if (currentEdge && [currentEdge.contentView isKindOfClass:SNPSelectionView.class]) {
                ActivateSelectionView((SNPSelectionView *)currentEdge.contentView);
            }
            HighlightWindowAt(point);
            UpdateColorPickerAtScreenPoint(point);
        }
    }
}

static void StopEdgeDragTimer(void) {
    [edgeDragTimer invalidate];
    edgeDragTimer = nil;
}

static void StartEdgeDragTimer(CGPoint initialPointer) {
    StopEdgeDragTimer();
    // Ignore a button already held when the overlay opened.
    edgeDrag = (SNPEdgeDrag){
        .down = (NSEvent.pressedMouseButtons & 1) != 0,
        .hasLastPoint = YES,
        .lastPoint = initialPointer,
    };
    edgeDragTimer = [NSTimer timerWithTimeInterval:1.0 / 120 repeats:YES block:^(NSTimer *timer) {
        if (!selecting) {
            [timer invalidate];
            if (edgeDragTimer == timer) edgeDragTimer = nil;
            return;
        }
        EdgeDragTimerTick((NSEvent.pressedMouseButtons & 1) != 0, NSEvent.mouseLocation);
    }];
    [NSRunLoop.mainRunLoop addTimer:edgeDragTimer forMode:NSRunLoopCommonModes];
}

#ifdef SNP_ENABLE_TEST_SUPPORT
bool SNPTestInitialRegionHandles(void) {
    SNPSelectionView *view = [[SNPSelectionView alloc] initWithFrame:CGRectMake(0, 0, 400, 300)];
    SNPRegionHandlesLayer *handles = (SNPRegionHandlesLayer *)view.subviews.firstObject.layer.sublayers.lastObject;
    if (![handles isKindOfClass:SNPRegionHandlesLayer.class]) return false;

    SNPSelectionMode previousMode = selectionMode;
    BOOL wasSelecting = selecting;
    @try {
        selecting = YES;
        selectionMode = SNPSelectionModeRegion;
        view.dragging = YES;
        [view updateOverlay];
        if (!handles.hidden) return false;

        view.selection = CGRectMake(60, 50, 120, 90);
        [view updateOverlay];
        if (handles.hidden) return false;

        selectionMode = SNPSelectionModeWindow;
        [view updateOverlay];
        if (!handles.hidden) return false;

        selectionMode = SNPSelectionModeRegion;
        view.dragging = NO;
        [view updateOverlay];
        return handles.hidden;
    } @finally {
        selecting = wasSelecting;
        selectionMode = previousMode;
    }
}

bool SNPTestSelectionSizeBadge(void) {
    SNPSelectionView *view = [[SNPSelectionView alloc] initWithFrame:CGRectMake(0, 0, 400, 300)];
    SNPSelectionSizeBadgeView *badge = nil;
    for (NSView *subview in view.subviews) {
        if ([subview isKindOfClass:SNPSelectionSizeBadgeView.class]) {
            badge = (SNPSelectionSizeBadgeView *)subview;
            break;
        }
    }
    if (!badge) return false;

    CGColorSpaceRef space = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    CGContextRef ctx = CGBitmapContextCreate(NULL, 800, 600, 8, 0, space, (CGBitmapInfo)kCGImageAlphaPremultipliedLast);
    id frozen = CFBridgingRelease(CGBitmapContextCreateImage(ctx));
    CGContextRelease(ctx);
    CGColorSpaceRelease(space);

    SNPSelectionMode previousMode = selectionMode;
    BOOL wasSelecting = selecting;
    @try {
        selecting = YES;
        [view setFrozenImage:frozen];

        // 1. Fractional region selection must match CGRectIntegral pixel crop parity.
        selectionMode = SNPSelectionModeRegion;
        view.dragging = YES;
        CGRect fractional = CGRectMake(10.2, 20.3, 100.3, 50.4);
        view.selection = fractional;
        [view updateOverlay];
        CGRect expectedPixels = SNPSelectionPixelRectForRegion(fractional, view.bounds.size, CGSizeMake(800, 600), 2.0);
        if (badge.hidden ||
            badge.pixelWidth != (NSInteger)llround(CGRectGetWidth(expectedPixels)) ||
            badge.pixelHeight != (NSInteger)llround(CGRectGetHeight(expectedPixels))) {
            return false;
        }
        if ([badge hitTest:NSMakePoint(CGRectGetMidX(badge.frame), CGRectGetMidY(badge.frame))] != nil) {
            return false;
        }

        // 2. Window hover mode shows badge on owner display and hides on secondary displays.
        selectionMode = SNPSelectionModeAutomatic;
        view.dragging = NO;
        view.selection = CGRectMake(40, 80, 200, 120);
        view.showsWindowSizeBadge = YES;
        view.windowPixelSizeOverride = CGSizeMake(1440, 900);
        [view updateOverlay];
        if (badge.hidden || ![badge.displayText isEqualToString:@"1440 \u00D7 900"]) {
            return false;
        }

        view.showsWindowSizeBadge = NO;
        [view updateOverlay];
        if (!badge.hidden) {
            return false;
        }

        return true;
    } @finally {
        [view setFrozenImage:nil];
        selecting = wasSelecting;
        selectionMode = previousMode;
    }
}

static int SNPSelectionTestFail(char *errBuf, size_t errBufSize, const char *fmt, ...) {
    if (errBuf && errBufSize > 0) {
        va_list ap;
        va_start(ap, fmt);
        vsnprintf(errBuf, errBufSize, fmt, ap);
        va_end(ap);
    }
    return 1;
}

static id SNPTestSolidSRGBImage(size_t width, size_t height, uint8_t r, uint8_t g, uint8_t b) {
    size_t bpr = width * 4;
    uint8_t *pixels = malloc(bpr * height);
    if (!pixels) return nil;
    for (size_t i = 0; i < width * height; i++) {
        pixels[i * 4 + 0] = r;
        pixels[i * 4 + 1] = g;
        pixels[i * 4 + 2] = b;
        pixels[i * 4 + 3] = 255;
    }
    CGColorSpaceRef space = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    CGContextRef ctx = CGBitmapContextCreate(pixels, width, height, 8, bpr, space,
                                             (CGBitmapInfo)kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big);
    id img = ctx ? CFBridgingRelease(CGBitmapContextCreateImage(ctx)) : nil;
    if (ctx) CGContextRelease(ctx);
    CGColorSpaceRelease(space);
    free(pixels);
    return img;
}

static SNPColorLoupeView *SNPFindColorLoupe(SNPSelectionView *view) {
    for (NSView *subview in view.subviews) {
        if ([subview isKindOfClass:SNPColorLoupeView.class]) return (SNPColorLoupeView *)subview;
    }
    return nil;
}

static SNPColorCrosshairGuideView *SNPFindCrosshairGuide(SNPSelectionView *view) {
    for (NSView *subview in view.subviews) {
        if ([subview isKindOfClass:SNPColorCrosshairGuideView.class]) return (SNPColorCrosshairGuideView *)subview;
    }
    return nil;
}

static NSEvent *SNPTestKeyEvent(NSWindow *window, unsigned short keyCode, NSString *chars, NSEventModifierFlags mods) {
    return [NSEvent keyEventWithType:NSEventTypeKeyDown
                            location:NSZeroPoint
                       modifierFlags:mods
                           timestamp:0
                        windowNumber:window.windowNumber
                             context:nil
                          characters:chars
         charactersIgnoringModifiers:chars
                           isARepeat:NO
                             keyCode:keyCode];
}

static NSEvent *SNPTestMouseEvent(NSEventType type, NSWindow *window, NSPoint windowPoint) {
    return [NSEvent mouseEventWithType:type
                              location:windowPoint
                         modifierFlags:0
                             timestamp:0
                          windowNumber:window.windowNumber
                               context:nil
                           eventNumber:0
                            clickCount:1
                              pressure:1.0];
}

static NSEvent *SNPTestKeyUpEvent(NSWindow *window, unsigned short keyCode, NSString *chars, NSEventModifierFlags mods) {
    return [NSEvent keyEventWithType:NSEventTypeKeyUp
                            location:NSZeroPoint
                       modifierFlags:mods
                           timestamp:0
                        windowNumber:window.windowNumber
                             context:nil
                          characters:chars
         charactersIgnoringModifiers:chars
                           isARepeat:NO
                             keyCode:keyCode];
}

static int SNPTestEdgeSelectionInteractions(char *errBuf, size_t errBufSize) {
    @autoreleasepool {
        NSMutableDictionary<NSNumber *, SNPSelectionPanel *> *savedPanels = panels;
        SNPSelectionMode savedMode = selectionMode;
        SNPSelectionMode savedHover = hoverMode;
        BOOL savedSelecting = selecting;
        BOOL savedWindowPressed = windowPressed;
        SNPSelectionSnapshot *savedSnapshot = selectionSnapshot;
        CGFloat savedDesktopTop = cachedDesktopTop;
        SNPEdgeDrag savedEdgeDrag = edgeDrag;

        __block NSUInteger finishCount = 0;
        __block CGRect finishedRegion = CGRectZero;
        __block BOOL finishedCanMove = NO, finishedTranslation = NO;
        BOOL savedTranslation = translateOnRelease;
        __block NSUInteger cancelCount = 0;

        SNPSelectionPanel *panel1 = nil;
        SNPSelectionPanel *panel2 = nil;
        SNPSelectionPanel *panelTop = nil;
        @try {
            CGRect frame1 = CGRectMake(50000, 50000, 400, 300);
            CGRect frame2 = CGRectMake(50400, 50000, 500, 300);
            CGRect frameTop = CGRectMake(50000, 50300, 400, 300);
            panel1 = [[SNPSelectionPanel alloc] initWithContentRect:frame1
                                                          styleMask:NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel
                                                            backing:NSBackingStoreBuffered defer:NO];
            panel2 = [[SNPSelectionPanel alloc] initWithContentRect:frame2
                                                          styleMask:NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel
                                                            backing:NSBackingStoreBuffered defer:NO];
            panelTop = [[SNPSelectionPanel alloc] initWithContentRect:frameTop
                                                            styleMask:NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel
                                                              backing:NSBackingStoreBuffered defer:NO];
            SNPSelectionView *view1 = [[SNPSelectionView alloc] initWithFrame:NSMakeRect(0, 0, 400, 300)];
            SNPSelectionView *view2 = [[SNPSelectionView alloc] initWithFrame:NSMakeRect(0, 0, 500, 300)];
            SNPSelectionView *viewTop = [[SNPSelectionView alloc] initWithFrame:NSMakeRect(0, 0, 400, 300)];
            panel1.contentView = view1;
            panel2.contentView = view2;
            panelTop.contentView = viewTop;

            snpTestFinishRegionSink = ^(NSScreen *screen, CGRect region, BOOL canMove, BOOL translate) {
                finishedTranslation = translate;
                finishCount++;
                finishedRegion = region;
                finishedCanMove = canMove;
            };
            snpTestCancelSelectionSink = ^{
                cancelCount++;
            };

            panels = [@{@101: panel1, @102: panel2} mutableCopy];
            cachedDesktopTop = 50300;

            void (^resetSession)(void) = ^{
                StopEdgeDragTimer();
                ResetEdgeDragState();
                view1.dragging = NO;
                view1.moving = NO;
                view1.selection = CGRectZero;
                view2.dragging = NO;
                view2.moving = NO;
                view2.selection = CGRectZero;
                selecting = YES;
                hoverMode = SNPSelectionModeAutomatic;
                selectionMode = SNPSelectionModeAutomatic;
                windowPressed = NO;
                highlightedWindow = kCGNullWindowID;
                highlightedFrame = CGRectZero;
                highlightedMenu = NO;
                finishCount = 0;
                finishedRegion = CGRectZero;
                finishedCanMove = NO;
                cancelCount = 0;
                selectionSnapshot = [SNPSelectionSnapshot new];
                SNPWindowEntry *fullScreen = calloc(1, sizeof(SNPWindowEntry));
                fullScreen->windowID = 4241;
                fullScreen->quartzBounds = CGRectMake(50400, 0, 500, 300);
                fullScreen->appKitFrame = frame2;
                selectionSnapshot.catalog = [[SNPWindowCatalog alloc] initWithEntries:fullScreen count:1];
            };

            // 1. Multi-display shared interior seams (horizontal and vertical) must not be treated as edges.
            resetSession();
            if (EdgePanelAt(CGPointMake(50400, 50220)) != nil ||
                EdgePanelAt(CGPointMake(50399, 50220)) != nil ||
                EdgePanelAt(CGPointMake(50401, 50220)) != nil) {
                return SNPSelectionTestFail(errBuf, errBufSize, "shared horizontal seam was misclassified as an edge");
            }
            if (EdgePanelAt(CGPointMake(50400, 50300)) == nil) {
                return SNPSelectionTestFail(errBuf, errBufSize, "outer top corner on shared seam should remain an edge");
            }
            HighlightWindowAt(CGPointMake(50400, 50220));
            if (highlightedWindow != 4241) {
                return SNPSelectionTestFail(errBuf, errBufSize, "shared seam did not preserve window hover");
            }
            panels = [@{@101: panel1, @103: panelTop} mutableCopy];
            if (EdgePanelAt(CGPointMake(50200, 50300)) != nil ||
                EdgePanelAt(CGPointMake(50200, 50299)) != nil ||
                EdgePanelAt(CGPointMake(50200, 50301)) != nil) {
                return SNPSelectionTestFail(errBuf, errBufSize, "shared vertical seam was misclassified as an edge");
            }
            if (EdgePanelAt(CGPointMake(50200, 50600)) != panelTop ||
                EdgePanelAt(CGPointMake(50200, 50000)) != panel1) {
                return SNPSelectionTestFail(errBuf, errBufSize, "outer vertical edges lost after seam check");
            }
            panels = [@{@101: panel1, @102: panel2} mutableCopy];

            // 2. Outer boundaries on all four sides highlight full screen and drag inward cleanly.
            struct {
                SNPSelectionPanel *panel;
                SNPSelectionView *view;
                NSPoint start;
                NSPoint inward;
                NSPoint target;
                CGRect expected;
            } edges[] = {
                {panel2, view2, NSMakePoint(120, 300), NSMakePoint(120, 160), NSMakePoint(180, 160), CGRectMake(120, 0, 60, 140)},
                {panel1, view1, NSMakePoint(0, 220),   NSMakePoint(180, 220), NSMakePoint(180, 160), CGRectMake(0, 80, 180, 60)},
                {panel2, view2, NSMakePoint(500, 220), NSMakePoint(180, 220), NSMakePoint(180, 160), CGRectMake(180, 80, 320, 60)},
                {panel2, view2, NSMakePoint(120, 0),   NSMakePoint(120, 160), NSMakePoint(180, 160), CGRectMake(120, 140, 60, 160)},
            };
            for (NSUInteger i = 0; i < sizeof(edges) / sizeof(edges[0]); i++) {
                resetSession();
                [edges[i].panel sendEvent:SNPTestMouseEvent(NSEventTypeLeftMouseDown, edges[i].panel, edges[i].start)];
                if (highlightedWindow != kCGNullWindowID || !CGRectEqualToRect(edges[i].view.selection, edges[i].view.bounds)) {
                    return SNPSelectionTestFail(errBuf, errBufSize, "expected full display at outer edge %lu", (unsigned long)i);
                }
                [edges[i].panel sendEvent:SNPTestMouseEvent(NSEventTypeLeftMouseDragged, edges[i].panel, edges[i].inward)];
                if (!edges[i].view.dragging || selectionMode != SNPSelectionModeRegion || windowPressed) {
                    return SNPSelectionTestFail(errBuf, errBufSize, "outer edge %lu did not start region drag", (unsigned long)i);
                }
                if (![edges[i].view snpTestHasVisibleOutline] || !CGRectIsEmpty(edges[i].view.selection)) {
                    return SNPSelectionTestFail(errBuf, errBufSize, "straight drag should show a line without adding area");
                }
                [edges[i].panel sendEvent:SNPTestMouseEvent(NSEventTypeLeftMouseDragged, edges[i].panel, edges[i].target)];
                if (!CGRectEqualToRect(edges[i].view.selection, edges[i].expected)) {
                    return SNPSelectionTestFail(errBuf, errBufSize, "outer edge %lu lost drag anchor", (unsigned long)i);
                }
            }

            // 3. Leaving edge via hover restores window highlight.
            resetSession();
            EdgeDragTimerTick(NO, CGPointMake(50520, 50300));
            if (highlightedWindow != kCGNullWindowID || !CGRectEqualToRect(view2.selection, view2.bounds)) {
                return SNPSelectionTestFail(errBuf, errBufSize, "edge hover tick did not highlight full screen");
            }
            EdgeDragTimerTick(NO, CGPointMake(50520, 50290));
            if (highlightedWindow != 4241) {
                return SNPSelectionTestFail(errBuf, errBufSize, "leaving edge did not restore window hover");
            }

            // 4. Single click on edge with cursor micro-movement must confirm full screen (not cancel or tiny patch).
            resetSession();
            [panel2 sendEvent:SNPTestMouseEvent(NSEventTypeLeftMouseDown, panel2, NSMakePoint(120, 300))];
            [panel2 sendEvent:SNPTestMouseEvent(NSEventTypeLeftMouseDragged, panel2, NSMakePoint(121, 299))];
            [panel2 sendEvent:SNPTestMouseEvent(NSEventTypeLeftMouseUp, panel2, NSMakePoint(122, 298))];
            if (finishCount != 1 || cancelCount != 0 || !CGRectEqualToRect(finishedRegion, view2.bounds) || !finishedCanMove) {
                return SNPSelectionTestFail(errBuf, errBufSize, "AppKit edge click with jitter did not confirm full screen");
            }

            resetSession();
            [panel2 sendEvent:SNPTestMouseEvent(NSEventTypeLeftMouseDown, panel2, NSMakePoint(120, 300))];
            [panel2 sendEvent:SNPTestMouseEvent(NSEventTypeLeftMouseUp, panel2, NSMakePoint(120, 296))];
            if (finishCount != 1 || cancelCount != 0 || !CGRectEqualToRect(finishedRegion, view2.bounds)) {
                return SNPSelectionTestFail(errBuf, errBufSize, "AppKit edge click with release drift did not confirm full screen");
            }

            resetSession();
            EdgeDragTimerTick(NO, CGPointMake(50520, 50300));
            SampleEdgeDrag(&edgeDrag, YES, CGPointMake(50520, 50300));
            SampleEdgeDrag(&edgeDrag, YES, CGPointMake(50520, 50299));
            if (view2.dragging || highlightedWindow != kCGNullWindowID || !CGRectEqualToRect(view2.selection, view2.bounds)) {
                return SNPSelectionTestFail(errBuf, errBufSize, "edge jitter started a drag");
            }
            SampleEdgeDrag(&edgeDrag, NO, CGPointMake(50524, 50296));
            if (finishCount != 1 || cancelCount != 0 || !CGRectEqualToRect(finishedRegion, view2.bounds)) {
                return SNPSelectionTestFail(errBuf, errBufSize, "timer edge click with release jitter did not confirm full screen");
            }

            // 5. Fast drag off edge where first down==YES sample is already off-edge must still anchor at previous edge point.
            resetSession();
            EdgeDragTimerTick(NO, CGPointMake(50520, 50300));
            SampleEdgeDrag(&edgeDrag, YES, CGPointMake(50680, 50160));
            if (!view2.dragging || selectionMode != SNPSelectionModeRegion ||
                !CGPointEqualToPoint(view2.anchor, CGPointMake(120, 0)) ||
                !CGRectEqualToRect(view2.selection, CGRectMake(120, 0, 160, 140))) {
                return SNPSelectionTestFail(errBuf, errBufSize, "fast drag off edge lost edge origin");
            }
            SampleEdgeDrag(&edgeDrag, NO, CGPointMake(50680, 50160));
            if (finishCount != 1 || cancelCount != 0 || !CGRectEqualToRect(finishedRegion, CGRectMake(120, 0, 160, 140))) {
                return SNPSelectionTestFail(errBuf, errBufSize, "fast drag off edge did not finish expected region");
            }

            // 6. Event handoff and race conditions between SampleEdgeDrag and AppKit mouse events.
            // 6a. Late mouseDown after timer already started tracking must not reset anchor or selection.
            resetSession();
            SampleEdgeDrag(&edgeDrag, YES, CGPointMake(50520, 50300));
            SampleEdgeDrag(&edgeDrag, YES, CGPointMake(50720, 50180));
            [panel2 sendEvent:SNPTestMouseEvent(NSEventTypeLeftMouseDown, panel2, NSMakePoint(300, 100))];
            if (!view2.dragging || !CGPointEqualToPoint(view2.anchor, CGPointMake(120, 0)) ||
                !CGRectEqualToRect(view2.selection, CGRectMake(120, 0, 200, 120))) {
                return SNPSelectionTestFail(errBuf, errBufSize, "late mouseDown reset edge drag anchor or selection");
            }

            // 6b. Late mouseDown arriving before threshold at a jittered off-edge point must preserve edge start.
            resetSession();
            SampleEdgeDrag(&edgeDrag, YES, CGPointMake(50520, 50300));
            [panel2 sendEvent:SNPTestMouseEvent(NSEventTypeLeftMouseDown, panel2, NSMakePoint(121, 298))];
            [panel2 sendEvent:SNPTestMouseEvent(NSEventTypeLeftMouseUp, panel2, NSMakePoint(121, 298))];
            if (finishCount != 1 || cancelCount != 0 || !CGRectEqualToRect(finishedRegion, view2.bounds)) {
                return SNPSelectionTestFail(errBuf, errBufSize, "late jittered mouseDown broke full-screen edge click");
            }

            // 6c. Timer captures press when mouseDown is dropped, then AppKit mouseDragged/mouseUp finishes region.
            resetSession();
            SampleEdgeDrag(&edgeDrag, YES, CGPointMake(50520, 50300));
            [panel2 sendEvent:SNPTestMouseEvent(NSEventTypeLeftMouseDragged, panel2, NSMakePoint(220, 180))];
            [panel2 sendEvent:SNPTestMouseEvent(NSEventTypeLeftMouseUp, panel2, NSMakePoint(220, 180))];
            if (finishCount != 1 || cancelCount != 0 || !CGRectEqualToRect(finishedRegion, CGRectMake(120, 0, 100, 120))) {
                return SNPSelectionTestFail(errBuf, errBufSize, "handoff from timer press to AppKit drag/up failed");
            }

            // 6d. AppKit mouseDown on edge followed by dropped drag/up still finishes via SampleEdgeDrag.
            resetSession();
            [panel2 sendEvent:SNPTestMouseEvent(NSEventTypeLeftMouseDown, panel2, NSMakePoint(120, 300))];
            SampleEdgeDrag(&edgeDrag, YES, CGPointMake(50620, 50200));
            SampleEdgeDrag(&edgeDrag, NO, CGPointMake(50620, 50200));
            if (finishCount != 1 || cancelCount != 0 || !CGRectEqualToRect(finishedRegion, CGRectMake(120, 0, 100, 100))) {
                return SNPSelectionTestFail(errBuf, errBufSize, "handoff from AppKit mouseDown to timer finish failed");
            }

            // 7. Edge fallback switches keyWindow/firstResponder and supports Space (move) and Esc (cancel).
            resetSession();
            [panel1 makeKeyWindow];
            [panel1 makeFirstResponder:view1];
            [panel2 makeFirstResponder:nil];
            NSUInteger beforeKeyCount = panel2.snpTestMakeKeyCount;
            SampleEdgeDrag(&edgeDrag, YES, CGPointMake(50520, 50300));
            SampleEdgeDrag(&edgeDrag, YES, CGPointMake(50620, 50200));
            if (panel2.snpTestMakeKeyCount <= beforeKeyCount || panel2.firstResponder != view2) {
                return SNPSelectionTestFail(errBuf, errBufSize, "edge fallback did not switch keyWindow/firstResponder to target panel");
            }
            [view2 keyDown:SNPTestKeyEvent(panel2, kVK_Space, @" ", 0)];
            if (!view2.moving) {
                return SNPSelectionTestFail(errBuf, errBufSize, "Space did not enter move mode during edge fallback drag");
            }
            SampleEdgeDrag(&edgeDrag, YES, CGPointMake(50650, 50170));
            if (!CGRectEqualToRect(view2.selection, CGRectMake(150, 30, 100, 100))) {
                return SNPSelectionTestFail(errBuf, errBufSize, "Space move during edge fallback drag produced wrong rect");
            }
            [view2 keyUp:SNPTestKeyUpEvent(panel2, kVK_Space, @" ", 0)];
            if (view2.moving) {
                return SNPSelectionTestFail(errBuf, errBufSize, "Space keyUp did not exit move mode");
            }
            [view2 keyDown:SNPTestKeyEvent(panel2, kVK_Escape, @"\x1b", 0)];
            if (cancelCount != 1 || selecting || edgeDrag.active) {
                return SNPSelectionTestFail(errBuf, errBufSize, "Esc did not cancel during edge fallback drag");
            }

            // 8. Right-click at exact display boundary must be forwarded by sendEvent to cancel selection.
            resetSession();
            [panel2 sendEvent:SNPTestMouseEvent(NSEventTypeRightMouseDown, panel2, NSMakePoint(500, 300))];
            if (cancelCount != 1 || selecting) {
                return SNPSelectionTestFail(errBuf, errBufSize, "boundary rightMouseDown did not cancel selection");
            }

            // Direct translation must stay region-only and never leak into the next capture.
            resetSession();
            selectionMode = SNPSelectionModeRegion;
            translateOnRelease = YES;
            [view2 keyDown:SNPTestKeyEvent(panel2, kVK_Space, @" ", 0)];
            if (SelectsWindows()) return SNPSelectionTestFail(errBuf, errBufSize, "translation switched to window mode");
            [view2 keyDown:SNPTestKeyEvent(panel2, kVK_Escape, @"", 0)];
            if (finishCount || cancelCount != 1 || translateOnRelease)
                return SNPSelectionTestFail(errBuf, errBufSize, "translation cancel left pending capture");
            for (int direct = 1; direct >= 0; direct--) {
                resetSession();
                selectionMode = SNPSelectionModeRegion;
                if (direct) translateOnRelease = YES;
                [view2 mouseDown:SNPTestMouseEvent(NSEventTypeLeftMouseDown, panel2, NSMakePoint(40, 250))];
                [view2 mouseUp:SNPTestMouseEvent(NSEventTypeLeftMouseUp, panel2, NSMakePoint(140, 180))];
                if (finishCount != 1 || cancelCount || finishedTranslation != direct || translateOnRelease ||
                    !CGRectEqualToRect(finishedRegion, CGRectMake(40, 50, 100, 70)))
                    return SNPSelectionTestFail(errBuf, errBufSize, "translation release routed to incorrect action or region");
            }

            // 9. 120Hz edgeDragTimer uses NSRunLoopCommonModes, invalidates old timer, and guards selecting.
            resetSession();
            StartEdgeDragTimer(CGPointMake(50520, 50300));
            NSTimer *firstTimer = edgeDragTimer;
            if (!firstTimer || !firstTimer.valid ||
                !CFRunLoopContainsTimer(CFRunLoopGetMain(), (__bridge CFRunLoopTimerRef)firstTimer, kCFRunLoopCommonModes)) {
                return SNPSelectionTestFail(errBuf, errBufSize, "edgeDragTimer not scheduled on NSRunLoopCommonModes");
            }
            StartEdgeDragTimer(CGPointMake(50520, 50300));
            NSTimer *secondTimer = edgeDragTimer;
            if (firstTimer.valid || !secondTimer || secondTimer == firstTimer || !secondTimer.valid) {
                return SNPSelectionTestFail(errBuf, errBufSize, "StartEdgeDragTimer did not invalidate previous timer");
            }
            selecting = NO;
            [secondTimer fire];
            if (secondTimer.valid || edgeDragTimer != nil) {
                return SNPSelectionTestFail(errBuf, errBufSize, "edgeDragTimer callback did not guard selecting and invalidate");
            }

            return 0;
        } @finally {
            StopEdgeDragTimer();
            translateOnRelease = savedTranslation;
            snpTestFinishRegionSink = nil;
            snpTestCancelSelectionSink = nil;
            [panel1 orderOut:nil];
            [panel2 orderOut:nil];
            [panelTop orderOut:nil];
            panels = savedPanels;
            selectionMode = savedMode;
            hoverMode = savedHover;
            selecting = savedSelecting;
            windowPressed = savedWindowPressed;
            selectionSnapshot = savedSnapshot;
            cachedDesktopTop = savedDesktopTop;
            edgeDrag = savedEdgeDrag;
        }
    }
}

int SNPTestColorPickerSelectionInteractions(char *errBuf, size_t errBufSize) {
    @autoreleasepool {
        NSMutableDictionary<NSNumber *, SNPSelectionPanel *> *savedPanels = panels;
        SNPSelectionMode savedMode = selectionMode;
        SNPSelectionMode savedHover = hoverMode;
        BOOL savedSelecting = selecting;
        BOOL savedWindowPressed = windowPressed;
        NSString *savedCopyKey = colorCopyKey;
        SNPColorFormat savedFormat = colorPickerFormat;
        NSNumber *savedActiveDisplay = activeColorPickerDisplay;
        SNPSelectionSnapshot *savedSnapshot = selectionSnapshot;
        CGFloat savedDesktopTop = cachedDesktopTop;

        __block NSMutableArray<NSString *> *copied = [NSMutableArray array];
        __block BOOL allowWrite = NO;
        SNPColorPickerSetClipboardTestSink(^BOOL(NSString *text) {
            if (!allowWrite) return NO;
            [copied addObject:text];
            return YES;
        });

        SNPSelectionPanel *panel1 = nil;
        SNPSelectionPanel *panel2 = nil;
        @try {
            // Place synthetic panels far off-screen so the live pointer never interferes with tests.
            CGRect frame1 = CGRectMake(50000, 50000, 400, 300);
            CGRect frame2 = CGRectMake(50400, 50000, 500, 300);
            panel1 = [[SNPSelectionPanel alloc] initWithContentRect:frame1
                                                          styleMask:NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel
                                                            backing:NSBackingStoreBuffered defer:NO];
            panel2 = [[SNPSelectionPanel alloc] initWithContentRect:frame2
                                                          styleMask:NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel
                                                            backing:NSBackingStoreBuffered defer:NO];
            SNPSelectionView *view1 = [[SNPSelectionView alloc] initWithFrame:NSMakeRect(0, 0, 400, 300)];
            SNPSelectionView *view2 = [[SNPSelectionView alloc] initWithFrame:NSMakeRect(0, 0, 500, 300)];
            panel1.contentView = view1;
            panel2.contentView = view2;

            SNPColorLoupeView *loupe1 = SNPFindColorLoupe(view1);
            SNPColorCrosshairGuideView *guide1 = SNPFindCrosshairGuide(view1);
            SNPColorLoupeView *loupe2 = SNPFindColorLoupe(view2);
            SNPColorCrosshairGuideView *guide2 = SNPFindCrosshairGuide(view2);
            if (!loupe1 || !guide1 || !loupe2 || !guide2) {
                return SNPSelectionTestFail(errBuf, errBufSize, "missing loupe or crosshair subview");
            }

            // The receipt must stay on the same side of the pointer for every loupe orientation.
            NSRect lens = NSMakeRect(50120, 50060, 148, 152);
            for (int corner = 0; corner < 4; corner++) {
                BOOL right = corner & 1, above = corner & 2;
                NSPoint cursor = NSMakePoint(right ? NSMaxX(lens) + 18 : NSMinX(lens) - 18,
                                             above ? NSMaxY(lens) + 18 : NSMinY(lens) - 18);
                NSRect result = ColorReceiptFrame(lens, cursor, NSMakeSize(215, 34), frame1);
                if (!NSContainsRect(frame1, result) ||
                    (right ? NSMaxX(result) != NSMaxX(lens) : NSMinX(result) != NSMinX(lens)) ||
                    (above ? NSMaxY(result) != NSMaxY(lens) : NSMinY(result) != NSMinY(lens))) {
                    return SNPSelectionTestFail(errBuf, errBufSize, "receipt anchor changed at corner %d", corner);
                }
            }

            // Frozen images: Display 1 is Retina 2x (#3B82F6), Display 2 is 1x (#F97316).
            id img1 = SNPTestSolidSRGBImage(800, 600, 0x3B, 0x82, 0xF6);
            id img2 = SNPTestSolidSRGBImage(500, 300, 0xF9, 0x73, 0x16);
            [view1 setFrozenImage:img1];
            [view2 setFrozenImage:img2];

            panels = [@{@101: panel1, @102: panel2} mutableCopy];
            selecting = YES;
            selectionMode = SNPSelectionModeAutomatic;
            hoverMode = SNPSelectionModeAutomatic;
            windowPressed = NO;
            colorPickerFormat = SNPColorFormatHEX;
            cachedDesktopTop = 50300;
            selectionSnapshot = [SNPSelectionSnapshot new];

            // 1. Hover Display 1 (Retina 2x): loupe & crosshair appear on Display 1, hidden on Display 2.
            UpdateColorPickerAtScreenPoint(CGPointMake(50100.0, 50200.0)); // flipped (100, 100) -> 2x pixel (200, 200)
            if (loupe1.hidden || guide1.hidden || !loupe2.hidden || !guide2.hidden) {
                return SNPSelectionTestFail(errBuf, errBufSize, "display 1 hover visibility mismatch");
            }
            if (![loupe1.formattedValue isEqualToString:@"#3B82F6"] ||
                ![loupe1.coordinateText isEqualToString:@"200, 200"]) {
                return SNPSelectionTestFail(errBuf, errBufSize, "display 1 readout got val=%s coords=%s",
                                            loupe1.formattedValue.UTF8String, loupe1.coordinateText.UTF8String);
            }
            if ([loupe1 hitTest:NSMakePoint(10, 10)] != nil || [guide1 hitTest:NSMakePoint(10, 10)] != nil) {
                return SNPSelectionTestFail(errBuf, errBufSize, "loupe or crosshair must ignore hitTest");
            }

            // 2. Move cursor to Display 2 (1x): Display 1 hides, Display 2 shows #F97316.
            UpdateColorPickerAtScreenPoint(CGPointMake(50520.0, 50220.0)); // flipped (120, 80) -> 1x pixel (120, 80)
            if (!loupe1.hidden || !guide1.hidden || loupe2.hidden || guide2.hidden) {
                return SNPSelectionTestFail(errBuf, errBufSize, "multi-display switch did not hide previous display");
            }
            if (![loupe2.formattedValue isEqualToString:@"#F97316"] ||
                ![loupe2.coordinateText isEqualToString:@"120, 80"]) {
                return SNPSelectionTestFail(errBuf, errBufSize, "display 2 readout got val=%s coords=%s",
                                            loupe2.formattedValue.UTF8String, loupe2.coordinateText.UTF8String);
            }

            // 3. Tab routed via Panel 1 (still key window!) cycles format on Display 2: HEX -> RGB -> HSL -> HEX.
            [panel1 sendEvent:SNPTestKeyEvent(panel1, kVK_Tab, @"\t", 0)];
            if (![loupe2.formattedValue isEqualToString:@"rgb(249, 115, 22)"]) {
                return SNPSelectionTestFail(errBuf, errBufSize, "Tab 1 got %s, want rgb(249, 115, 22)", loupe2.formattedValue.UTF8String);
            }
            [panel1 sendEvent:SNPTestKeyEvent(panel1, kVK_Tab, @"\t", 0)];
            if (![loupe2.formattedValue isEqualToString:@"hsl(25, 95%, 53%)"]) {
                return SNPSelectionTestFail(errBuf, errBufSize, "Tab 2 got %s, want hsl(25, 95%, 53%%)", loupe2.formattedValue.UTF8String);
            }
            [panel1 sendEvent:SNPTestKeyEvent(panel1, kVK_Tab, @"\t", 0)];
            if (![loupe2.formattedValue isEqualToString:@"#F97316"]) {
                return SNPSelectionTestFail(errBuf, errBufSize, "Tab 3 got %s, want #F97316", loupe2.formattedValue.UTF8String);
            }
            // Shift+Tab cycles backward HEX -> HSL.
            [panel1 sendEvent:SNPTestKeyEvent(panel1, kVK_Tab, @"\x19", NSEventModifierFlagShift)];
            if (![loupe2.formattedValue isEqualToString:@"hsl(25, 95%, 53%)"]) {
                return SNPSelectionTestFail(errBuf, errBufSize, "Shift+Tab got %s, want hsl(25, 95%, 53%%)", loupe2.formattedValue.UTF8String);
            }

            // 4. Cmd+C must be ignored (must not copy or exit).
            [view1 keyDown:SNPTestKeyEvent(panel1, kVK_ANSI_C, @"c", NSEventModifierFlagCommand)];
            if (copied.count != 0 || !selecting) {
                return SNPSelectionTestFail(errBuf, errBufSize, "Cmd+C unexpectedly triggered copy/exit");
            }

            // 5. Starting a drag hides loupe & crosshair immediately; C while dragging is ignored.
            [view2 mouseDown:SNPTestMouseEvent(NSEventTypeLeftMouseDown, panel2, NSMakePoint(120, 220))];
            if (!loupe2.hidden || !guide2.hidden) {
                return SNPSelectionTestFail(errBuf, errBufSize, "mouseDown in Automatic mode did not hide loupe/crosshair");
            }
            [view2 mouseDragged:SNPTestMouseEvent(NSEventTypeLeftMouseDragged, panel2, NSMakePoint(180, 160))];
            if (!view2.dragging || selectionMode != SNPSelectionModeRegion || !loupe2.hidden || !guide2.hidden) {
                return SNPSelectionTestFail(errBuf, errBufSize, "drag did not transition cleanly with hidden loupe");
            }
            [view2 keyDown:SNPTestKeyEvent(panel2, kVK_ANSI_C, @"c", 0)];
            if (copied.count != 0 || !selecting) {
                return SNPSelectionTestFail(errBuf, errBufSize, "pressing C during drag should be ignored");
            }

            // 6. Single-click window preservation: hovering/clicking a cataloged window still highlights it.
            view2.dragging = NO;
            view2.selection = CGRectZero;
            selectionMode = SNPSelectionModeAutomatic;
            windowPressed = NO;
            SNPWindowEntry *entry = malloc(sizeof(SNPWindowEntry));
            entry[0] = (SNPWindowEntry){
                .windowID = 4242,
                .quartzBounds = CGRectMake(50450, 50, 200, 150),
                .appKitFrame = CGRectMake(50450, 50100, 200, 150),
                .isMenu = NO,
            };
            selectionSnapshot.catalog = [[SNPWindowCatalog alloc] initWithEntries:entry count:1];
            HighlightWindowAt(CGPointMake(50520, 50180));
            if (highlightedWindow != 4242) {
                return SNPSelectionTestFail(errBuf, errBufSize, "window hover highlight broken: got %u", highlightedWindow);
            }
            // Empty desktop click (outside window) restores color picker on mouseUp.
            [panel2 sendEvent:SNPTestMouseEvent(NSEventTypeLeftMouseDown, panel2, NSMakePoint(10, 10))];
            [panel2 sendEvent:SNPTestMouseEvent(NSEventTypeLeftMouseUp, panel2, NSMakePoint(10, 10))];
            if (loupe2.hidden || guide2.hidden) {
                return SNPSelectionTestFail(errBuf, errBufSize, "empty desktop click did not restore loupe");
            }

            // Verify a changed preference on reused panels, including the inactive display.
            colorCopyKey = @"7";
            [view1 setFrozenImage:img1];
            [view2 setFrozenImage:img2];
            UpdateColorPickerAtScreenPoint(CGPointMake(50520.0, 50220.0));
            if (![loupe1.hintText containsString:@"7"] || ![loupe2.hintText containsString:@"7"] ||
                ![ColorKeyForEvent(SNPTestKeyEvent(panel1, kVK_ANSI_C, @"c", 0)) isEqualToString:@"C"] ||
                ColorKeyForEvent(SNPTestKeyEvent(panel1, kVK_Space, @" ", 0)) ||
                ColorKeyForEvent(SNPTestKeyEvent(panel1, kVK_Tab, @"\t", 0))) {
                return SNPSelectionTestFail(errBuf, errBufSize, "copy key hint or validation mismatch");
            }
            [view1 keyDown:SNPTestKeyEvent(panel1, kVK_ANSI_C, @"c", 0)];
            [view1 keyDown:SNPTestKeyEvent(panel1, kVK_ANSI_7, @"7", NSEventModifierFlagShift)];
            if (copied.count || !selecting) {
                return SNPSelectionTestFail(errBuf, errBufSize, "old key or modified key copied a color");
            }
            [view1 keyDown:SNPTestKeyEvent(panel1, kVK_ANSI_7, @"7", 0)];
            if (!selecting || copied.count || ![colorCopyToast.title isEqualToString:SNPLocalized(@"Couldn’t copy color. Try again.")]) {
                return SNPSelectionTestFail(errBuf, errBufSize, "failed copy must show an error and allow retry");
            }
            allowWrite = YES;
            [view1 keyDown:SNPTestKeyEvent(panel1, kVK_ANSI_7, @"7", 0)];
            if (copied.count != 1 || ![copied.firstObject isEqualToString:@"hsl(25, 95%, 53%)"]) {
                return SNPSelectionTestFail(errBuf, errBufSize, "custom key copy mismatch: count=%lu val=%s",
                                            (unsigned long)copied.count,
                                            copied.firstObject ? copied.firstObject.UTF8String : "(nil)");
            }
            if (![colorCopyToast.title hasPrefix:copied.firstObject] || ![colorCopyToast.title hasSuffix:SNPLocalized(@"Copied")] || !colorCopyToast.ignoresMouseEvents ||
                colorCopyToast.hasShadow || !NSContainsRect(panel2.frame, colorCopyToast.frame)) {
                return SNPSelectionTestFail(errBuf, errBufSize, "missing or misplaced copy confirmation");
            }
            if (selecting || !loupe1.hidden || !loupe2.hidden || !guide1.hidden || !guide2.hidden) {
                return SNPSelectionTestFail(errBuf, errBufSize, "custom key copy did not exit selection cleanly");
            }

            // Verify post-pick capsule freezes the exact sampled color (#F97316) with neutral swatch isolation,
            // chromatic frost gradient, and colored + ambient shadows even if loupe2 later changes color.
            uint8_t blackPatch[11 * 8 * 4];
            memset(blackPatch, 0, sizeof(blackPatch));
            [loupe2 updateWithPatchRGBA:blackPatch centerRGB:(SNPColorRGB){0, 0, 0} pixelX:0 pixelY:0 format:SNPColorFormatHEX];

            SNPColorChromaticStyle expectedStyle = SNPComputeColorChromaticStyle(
                (SNPColorRGB){0xF9, 0x73, 0x16},
                NSWorkspace.sharedWorkspace.accessibilityDisplayShouldIncreaseContrast);
            CAGradientLayer *capsuleGrad = nil;
            CALayer *capsuleShell = nil;
            NSInteger shadowLayerCount = 0;
            NSView *capsuleSwatchRing = nil;
            NSTextField *capsuleLabel = nil;
            for (NSView *sub in colorCopyToast.contentView.subviews) {
                for (CALayer *layer in sub.layer.sublayers) {
                    if (layer.shadowPath && layer.shadowOpacity > 0.0f) shadowLayerCount++;
                    for (CALayer *child in layer.sublayers) {
                        if ([child isKindOfClass:CAGradientLayer.class]) {
                            capsuleShell = layer;
                            capsuleGrad = (CAGradientLayer *)child;
                        }
                    }
                }
                for (NSView *rsub in sub.subviews) {
                    if ([rsub isKindOfClass:NSTextField.class]) capsuleLabel = (NSTextField *)rsub;
                    if (fabs(NSWidth(rsub.frame) - 18.0) < 0.5 && fabs(NSHeight(rsub.frame) - 18.0) < 0.5) {
                        capsuleSwatchRing = rsub;
                    }
                }
            }
            if (shadowLayerCount < 2 || !capsuleShell || !capsuleGrad || capsuleGrad.colors.count != 3) {
                return SNPSelectionTestFail(errBuf, errBufSize, "capsule missing chromatic gradient or dual shadow layers");
            }
            if (!capsuleSwatchRing || capsuleSwatchRing.subviews.count != 1 || !capsuleLabel ||
                ![capsuleLabel.stringValue containsString:@"✓"]) {
                return SNPSelectionTestFail(errBuf, errBufSize, "capsule missing neutral swatch ring or checkmark label");
            }
            CGColorRef frozenTop = (__bridge CGColorRef)capsuleGrad.colors[0];
            const CGFloat *topC = CGColorGetComponents(frozenTop);
            if (CGColorGetNumberOfComponents(frozenTop) < 4 ||
                fabs(topC[0] - expectedStyle.tintHi.r) > 0.02 ||
                fabs(topC[1] - expectedStyle.tintHi.g) > 0.02 ||
                fabs(topC[2] - expectedStyle.tintHi.b) > 0.02) {
                return SNPSelectionTestFail(errBuf, errBufSize, "capsule gradient did not freeze sampled color #F97316");
            }
            CGColorRef frozenSwatch = capsuleSwatchRing.subviews.firstObject.layer.backgroundColor;
            const CGFloat *swC = CGColorGetComponents(frozenSwatch);
            if (!frozenSwatch || CGColorGetNumberOfComponents(frozenSwatch) < 4 ||
                fabs(swC[0] - 0xF9 / 255.0) > 0.01 ||
                fabs(swC[1] - 0x73 / 255.0) > 0.01 ||
                fabs(swC[2] - 0x16 / 255.0) > 0.01) {
                return SNPSelectionTestFail(errBuf, errBufSize, "capsule swatch did not preserve exact untinted sRGB #F97316");
            }
        } @finally {
            DismissColorCopyToast();
            colorCopyKey = savedCopyKey;
            SNPColorPickerSetClipboardTestSink(nil);
            [panel1 orderOut:nil];
            [panel2 orderOut:nil];
            panels = savedPanels;
            selectionMode = savedMode;
            hoverMode = savedHover;
            selecting = savedSelecting;
            windowPressed = savedWindowPressed;
            colorPickerFormat = savedFormat;
            activeColorPickerDisplay = savedActiveDisplay;
            selectionSnapshot = savedSnapshot;
            cachedDesktopTop = savedDesktopTop;
        }
        return SNPTestEdgeSelectionInteractions(errBuf, errBufSize);
    }
}
#endif

static void RefreshDesktopTop(void) {
    NSScreen *primary = NSScreen.screens.firstObject;
    if (primary) cachedDesktopTop = CGRectGetMaxY(primary.frame);
}

static void RebuildPanels(void) {
    SNPCancelMarkupEditor();
    SNPCancelScrollCapture();
    if (selectionSnapshot) CancelSelection();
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
        if (!SNPDraggingLargePreview()) SNPHideLargePreview();
        SNPRefitPins();
        RebuildPanels();
    }];
    [[[NSWorkspace sharedWorkspace] notificationCenter] addObserverForName:NSWorkspaceActiveSpaceDidChangeNotification
                                                                     object:nil queue:NSOperationQueue.mainQueue
                                                                 usingBlock:^(NSNotification *note) {
        if (!SNPDraggingLargePreview()) SNPHideLargePreview();
        SNPInterruptPinGestures();
        SNPCancelMarkupEditor();
        SNPCancelScrollCapture();
        if (selectionSnapshot) CancelSelection();
    }];
    void (^calendarOrWakeChanged)(NSNotification *) = ^(NSNotification *note) {
        [NSTimeZone resetSystemTimeZone];
        SNPSystemCalendarOrWakeChanged();
    };
    [NSNotificationCenter.defaultCenter addObserverForName:NSCalendarDayChangedNotification
                                                    object:nil queue:NSOperationQueue.mainQueue
                                                usingBlock:calendarOrWakeChanged];
    [NSNotificationCenter.defaultCenter addObserverForName:NSSystemClockDidChangeNotification
                                                    object:nil queue:NSOperationQueue.mainQueue
                                                usingBlock:calendarOrWakeChanged];
    [NSNotificationCenter.defaultCenter addObserverForName:NSSystemTimeZoneDidChangeNotification
                                                    object:nil queue:NSOperationQueue.mainQueue
                                                usingBlock:calendarOrWakeChanged];
    [[[NSWorkspace sharedWorkspace] notificationCenter] addObserverForName:NSWorkspaceDidWakeNotification
                                                                    object:nil queue:NSOperationQueue.mainQueue
                                                                usingBlock:calendarOrWakeChanged];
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

typedef struct {
    CGFloat minX;
    CGFloat minY;
    CGFloat maxX;
    CGFloat maxY;
} SNPBox;

#define SNP_MAX_VISIBILITY_PIECES 128

static BOOL BoxFromCGRect(CGRect rect, SNPBox *out) {
    if (CGRectIsNull(rect) || CGRectIsEmpty(rect)) return NO;
    CGFloat minX = CGRectGetMinX(rect);
    CGFloat minY = CGRectGetMinY(rect);
    CGFloat maxX = CGRectGetMaxX(rect);
    CGFloat maxY = CGRectGetMaxY(rect);
    if (!(minX < maxX && minY < maxY)) return NO;
    *out = (SNPBox){minX, minY, maxX, maxY};
    return YES;
}

// Conservative exact hit-test reachability against LookupWindowAt's Quartz z-order
// and active display rects. Any overflow returns YES so selectable windows are never skipped.
static BOOL WindowCatalogEntryIsReachable(const SNPWindowEntry *entries, size_t index,
                                          const SNPBox *displayBoxes, size_t displayBoxCount) {
    if (!displayBoxes || displayBoxCount == 0) return YES;
    SNPBox target;
    if (!BoxFromCGRect(entries[index].quartzBounds, &target)) return NO;

    SNPBox pieces[SNP_MAX_VISIBILITY_PIECES];
    SNPBox nextPieces[SNP_MAX_VISIBILITY_PIECES];
    size_t pieceCount = 0;

    for (size_t d = 0; d < displayBoxCount; d++) {
        SNPBox inter = {
            MAX(target.minX, displayBoxes[d].minX),
            MAX(target.minY, displayBoxes[d].minY),
            MIN(target.maxX, displayBoxes[d].maxX),
            MIN(target.maxY, displayBoxes[d].maxY),
        };
        if (inter.minX < inter.maxX && inter.minY < inter.maxY) {
            if (pieceCount >= SNP_MAX_VISIBILITY_PIECES) return YES;
            pieces[pieceCount++] = inter;
        }
    }
    if (pieceCount == 0) return NO;

    for (size_t k = 0; k < index && pieceCount > 0; k++) {
        SNPBox occ;
        if (!BoxFromCGRect(entries[k].quartzBounds, &occ)) continue;
        size_t nextCount = 0;
        for (size_t p = 0; p < pieceCount; p++) {
            SNPBox r = pieces[p];
            CGFloat ix0 = MAX(r.minX, occ.minX);
            CGFloat iy0 = MAX(r.minY, occ.minY);
            CGFloat ix1 = MIN(r.maxX, occ.maxX);
            CGFloat iy1 = MIN(r.maxY, occ.maxY);
            if (!(ix0 < ix1 && iy0 < iy1)) {
                if (nextCount >= SNP_MAX_VISIBILITY_PIECES) return YES;
                nextPieces[nextCount++] = r;
                continue;
            }
            if (iy0 > r.minY) {
                if (nextCount >= SNP_MAX_VISIBILITY_PIECES) return YES;
                nextPieces[nextCount++] = (SNPBox){r.minX, r.minY, r.maxX, iy0};
            }
            if (iy1 < r.maxY) {
                if (nextCount >= SNP_MAX_VISIBILITY_PIECES) return YES;
                nextPieces[nextCount++] = (SNPBox){r.minX, iy1, r.maxX, r.maxY};
            }
            if (ix0 > r.minX) {
                if (nextCount >= SNP_MAX_VISIBILITY_PIECES) return YES;
                nextPieces[nextCount++] = (SNPBox){r.minX, iy0, ix0, iy1};
            }
            if (ix1 < r.maxX) {
                if (nextCount >= SNP_MAX_VISIBILITY_PIECES) return YES;
                nextPieces[nextCount++] = (SNPBox){ix1, iy0, r.maxX, iy1};
            }
        }
        memcpy(pieces, nextPieces, sizeof(SNPBox) * nextCount);
        pieceCount = nextCount;
    }
    return pieceCount > 0;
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

static void ShowSelection(SNPSelectionMode mode) {
    translateOnRelease = mode == SNPSelectionModeTranslate;
    if (translateOnRelease) mode = SNPSelectionModeRegion;
    StopEdgeDragTimer();
    ResetEdgeDragState();
    hoverMode = mode == SNPSelectionModeAutomatic ? SNPSelectionModeAutomatic : SNPSelectionModeWindow;
    selecting = YES;
    CGPoint pointer = NSEvent.mouseLocation;
    NSArray<SNPSelectionPanel *> *visiblePanels = panels.allValues;
    NSNumber *activeDisplay = DisplayContainingScreenPoint(pointer);
    SNPSelectionPanel *active = activeDisplay ? panels[activeDisplay] : visiblePanels.firstObject;
    for (NSNumber *display in panels) {
        SNPSelectionPanel *panel = panels[display];
        SNPSelectionView *view = (SNPSelectionView *)panel.contentView;
        [view setFrozenImage:selectionSnapshot.displays[display]];
        view.dragging = NO;
        view.moving = NO;
        view.showsWindowSizeBadge = NO;
        view.windowPixelSizeOverride = CGSizeZero;
        [view refreshBadgeAppearance];
    }
    SetSelectionMode(mode);
    for (SNPSelectionPanel *panel in visiblePanels) [panel orderFrontRegardless];
    [active makeKeyWindow];
    [active makeFirstResponder:active.contentView];
    StartEdgeDragTimer(pointer);
}

void SNPBeginSelection(bool fromShortcut, SNPSelectionMode mode, uintptr_t settingsHandle, char copyKey) {
    if (selecting || capturing || panels.count == 0) {
        SNPSelectionCancelled();
        return;
    }

    DismissColorCopyToast();
    // Commit window hiding before the unfiltered desktop snapshot starts.
    if (SNPHasHiddenPins()) [CATransaction flush];
    colorCopyKey = [NSString stringWithFormat:@"%c", copyKey];
    NSWindow *settingsWindow = (__bridge NSWindow *)(void *)settingsHandle;
    NSInteger number = settingsWindow.windowNumber;
    settingsWindowID = number > 0 ? (CGWindowID)number : kCGNullWindowID;

    RefreshDesktopTop();
    NSArray<NSDictionary *> *windows = CFBridgingRelease(CGWindowListCopyWindowInfo(
        kCGWindowListOptionOnScreenOnly, kCGNullWindowID));
    NSMutableArray<NSDictionary *> *menus = [NSMutableArray array];
    if (fromShortcut) {
        for (NSDictionary *window in windows) {
            if ([window[(id)kCGWindowLayer] intValue] == NSPopUpMenuWindowLevel &&
                [window[(id)kCGWindowAlpha] doubleValue] > 0 && !CGRectIsEmpty(WindowBounds(window))) {
                [menus addObject:window];
            }
        }
    }
    BOOL preserveMenus = fromShortcut && (trackedMenus.count > 0 || menus.count > 0);
    FreezeSelection(mode, NSScreen.screens, windows, menus, preserveMenus);
}

static void ResetSelectionStateKeepingWindow(SNPWindowSnapshot *keptWindow) {
    StopEdgeDragTimer();
    ResetEdgeDragState();
    selecting = NO;
    translateOnRelease = NO;
    selectionMode = SNPSelectionModeRegion;
    windowPressed = NO;
    SNPSelectionSnapshot *discarded = selectionSnapshot;
    selectionSnapshot = nil;
    if (discarded) {
        [discarded cancel];
        [discarded.windows enumerateKeysAndObjectsUsingBlock:^(NSNumber *windowID, SNPWindowSnapshot *target, BOOL *stop) {
            if (target != keptWindow) [target cancel];
        }];
    }
    highlightedWindow = kCGNullWindowID;
    highlightedBadgeDisplay = nil;
    activeColorPickerDisplay = nil;
}

static void ResetSelectionState(void) {
    ResetSelectionStateKeepingWindow(nil);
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

static void CancelSelection(void) {
#ifdef SNP_ENABLE_TEST_SUPPORT
    if (snpTestCancelSelectionSink) {
        ResetSelectionState();
        snpTestCancelSelectionSink();
        return;
    }
#endif
    capturing = NO;
    FinishSelection();
    SNPSelectionCancelled();
}

static BOOL LookupWindowAt(CGPoint mouse, CGWindowID *outWindow, CGRect *outFrame, BOOL *outIsMenu) {
    *outWindow = kCGNullWindowID;
    *outFrame = CGRectZero;
    *outIsMenu = NO;
    // Preview the frozen display even when no window covers the edge.
    SNPSelectionPanel *edgePanel = selectionMode == SNPSelectionModeAutomatic ? EdgePanelAt(mouse) : nil;
    if (edgePanel) {
        *outFrame = edgePanel.frame;
        return YES;
    }
    SNPWindowCatalog *windowCatalog = selectionSnapshot.catalog;
    if (!windowCatalog) return NO;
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

static NSNumber *WindowBadgeOwnerDisplay(CGRect frame, CGPoint mouse) {
    if (CGRectIsEmpty(frame)) return nil;
    NSNumber *bestDisplay = nil;
    CGFloat bestArea = 0.0;
    for (NSNumber *display in panels) {
        SNPSelectionPanel *panel = panels[display];
        CGRect inter = CGRectIntersection(frame, panel.frame);
        if (CGRectIsNull(inter) || CGRectIsEmpty(inter)) continue;
        if (CGRectContainsPoint(panel.frame, mouse)) return display;
        CGFloat area = CGRectGetWidth(inter) * CGRectGetHeight(inter);
        if (area > bestArea) {
            bestArea = area;
            bestDisplay = display;
        }
    }
    return bestDisplay;
}

static CGSize ResolveHoveredWindowPixelSize(NSNumber *ownerDisplay, BOOL *outAwaitingSnapshot) {
    if (outAwaitingSnapshot) *outAwaitingSnapshot = NO;
    if (!ownerDisplay || highlightedWindow == kCGNullWindowID || highlightedMenu || CGRectIsEmpty(highlightedFrame)) {
        return CGSizeZero;
    }
    SNPWindowSnapshot *snapshot = selectionSnapshot.windows[@(highlightedWindow)];
    if (snapshot) {
        if (dispatch_group_wait(snapshot.pending, DISPATCH_TIME_NOW) == 0) {
            id ready = snapshot.image;
            if (ready) {
                CGImageRef img = (__bridge CGImageRef)ready;
                return CGSizeMake(CGImageGetWidth(img), CGImageGetHeight(img));
            }
        } else if (outAwaitingSnapshot) {
            *outAwaitingSnapshot = YES;
        }
    }
    SNPSelectionPanel *panel = panels[ownerDisplay];
    CGFloat scale = panel.backingScaleFactor > 0.0 ? panel.backingScaleFactor :
        (panel.screen.backingScaleFactor > 0.0 ? panel.screen.backingScaleFactor : 1.0);
    return CGSizeMake(ceil(CGRectGetWidth(highlightedFrame) * scale),
                      ceil(CGRectGetHeight(highlightedFrame) * scale));
}

static void ScheduleHoveredWindowBadgeRefresh(CGWindowID windowID, NSNumber *ownerDisplay) {
    SNPWindowSnapshot *snapshot = selectionSnapshot.windows[@(windowID)];
    if (!snapshot) return;
    __weak SNPWindowSnapshot *weakSnapshot = snapshot;
    dispatch_group_notify(snapshot.pending, dispatch_get_main_queue(), ^{
        SNPWindowSnapshot *strongSnapshot = weakSnapshot;
        if (!strongSnapshot || strongSnapshot.isCancelled || !selecting || !SelectsWindows()) return;
        if (highlightedWindow != windowID || highlightedMenu) return;
        if (!ownerDisplay || ![ownerDisplay isEqual:highlightedBadgeDisplay]) return;
        id ready = strongSnapshot.image;
        if (!ready) return;
        CGImageRef img = (__bridge CGImageRef)ready;
        CGSize exact = CGSizeMake(CGImageGetWidth(img), CGImageGetHeight(img));
        SNPSelectionPanel *panel = panels[ownerDisplay];
        SNPSelectionView *view = (SNPSelectionView *)panel.contentView;
        if (!view || CGSizeEqualToSize(view.windowPixelSizeOverride, exact)) return;
        view.windowPixelSizeOverride = exact;
        [view updateOverlay];
    });
}

static void ApplyWindowHighlight(CGPoint mouse, BOOL forceUpdate) {
    NSNumber *ownerDisplay = SelectsWindows() ? WindowBadgeOwnerDisplay(highlightedFrame, mouse) : nil;
    highlightedBadgeDisplay = ownerDisplay;
    BOOL awaitingSnapshot = NO;
    CGSize windowPixels = ResolveHoveredWindowPixelSize(ownerDisplay, &awaitingSnapshot);
    for (NSNumber *display in panels) {
        SNPSelectionPanel *panel = panels[display];
        SNPSelectionView *view = (SNPSelectionView *)panel.contentView;
        CGRect nextSelection = SelectsWindows() ? PanelSelectionForFrame(highlightedFrame, panel.frame) : CGRectZero;
        BOOL nextShowBadge = ownerDisplay != nil && [display isEqual:ownerDisplay];
        CGSize nextPixels = nextShowBadge ? windowPixels : CGSizeZero;
        if (forceUpdate ||
            !CGRectEqualToRect(view.selection, nextSelection) ||
            view.showsWindowSizeBadge != nextShowBadge ||
            !CGSizeEqualToSize(view.windowPixelSizeOverride, nextPixels)) {
            view.selection = nextSelection;
            view.showsWindowSizeBadge = nextShowBadge;
            view.windowPixelSizeOverride = nextPixels;
            [view updateOverlay];
        }
    }
    if (awaitingSnapshot && ownerDisplay && highlightedWindow != kCGNullWindowID) {
        ScheduleHoveredWindowBadgeRefresh(highlightedWindow, ownerDisplay);
    }
}

static void HighlightWindowAt(CGPoint mouse) {
    CGWindowID candidate = kCGNullWindowID;
    CGRect frame = CGRectZero;
    BOOL isMenu = NO;
    LookupWindowAt(mouse, &candidate, &frame, &isMenu);
    NSNumber *nextOwner = WindowBadgeOwnerDisplay(frame, mouse);
    BOOL sameOwner = (highlightedBadgeDisplay == nextOwner) ||
                     (highlightedBadgeDisplay && nextOwner && [highlightedBadgeDisplay isEqual:nextOwner]);
    if (highlightedWindow == candidate && CGRectEqualToRect(highlightedFrame, frame) &&
        highlightedMenu == isMenu && sameOwner) {
        return;
    }
    highlightedWindow = candidate;
    highlightedFrame = frame;
    highlightedMenu = isMenu;
    ApplyWindowHighlight(mouse, NO);
}

static BOOL AnySelectionViewDragging(void) {
    for (NSNumber *display in panels) {
        SNPSelectionPanel *panel = panels[display];
        if (![panel.contentView isKindOfClass:SNPSelectionView.class]) continue;
        if (((SNPSelectionView *)panel.contentView).dragging) return YES;
    }
    return NO;
}

static BOOL ShouldShowColorPicker(void) {
    return selecting && !windowPressed && !edgeDrag.active && !AnySelectionViewDragging();
}

static void RefreshSelectionCursors(void) {
    for (NSNumber *display in panels) {
        SNPSelectionPanel *panel = panels[display];
        if (![panel.contentView isKindOfClass:SNPSelectionView.class]) continue;
        [panel invalidateCursorRectsForView:panel.contentView];
    }
    [SelectionCursor() set];
}

static void HideColorPickerOnAllPanels(void) {
    activeColorPickerDisplay = nil;
    for (NSNumber *display in panels) {
        SNPSelectionPanel *panel = panels[display];
        if (![panel.contentView isKindOfClass:SNPSelectionView.class]) continue;
        [(SNPSelectionView *)panel.contentView hideColorPicker];
    }
}

static NSNumber *DisplayContainingScreenPoint(CGPoint mouse) {
    for (NSNumber *display in panels) {
        SNPSelectionPanel *panel = panels[display];
        if (CGRectContainsPoint(panel.frame, mouse)) return display;
    }
    // Include inclusive maxX/maxY edges so pointers pinned to the bottom/right screen border still match.
    for (NSNumber *display in panels) {
        SNPSelectionPanel *panel = panels[display];
        CGRect f = panel.frame;
        if (mouse.x >= CGRectGetMinX(f) && mouse.x <= CGRectGetMaxX(f) &&
            mouse.y >= CGRectGetMinY(f) && mouse.y <= CGRectGetMaxY(f)) {
            return display;
        }
    }
    return nil;
}

static void UpdateColorPickerAtScreenPoint(CGPoint mouse) {
    if (!ShouldShowColorPicker()) {
        HideColorPickerOnAllPanels();
        return;
    }
    NSNumber *targetDisplay = DisplayContainingScreenPoint(mouse);
    if (!targetDisplay) {
        HideColorPickerOnAllPanels();
        return;
    }
    for (NSNumber *display in panels) {
        SNPSelectionPanel *panel = panels[display];
        if (![panel.contentView isKindOfClass:SNPSelectionView.class]) continue;
        SNPSelectionView *view = (SNPSelectionView *)panel.contentView;
        if ([display isEqual:targetDisplay]) {
            CGRect pf = panel.frame;
            CGPoint viewPoint = CGPointMake(mouse.x - CGRectGetMinX(pf),
                                            CGRectGetMaxY(pf) - mouse.y);
            if ([view updateColorPickerAtPoint:viewPoint format:colorPickerFormat]) {
                activeColorPickerDisplay = display;
            } else {
                activeColorPickerDisplay = nil;
            }
        } else {
            [view hideColorPicker];
        }
    }
}

static BOOL CycleColorPickerFormat(BOOL reverse, BOOL useLiveMouse) {
    if (!ShouldShowColorPicker()) return NO;
    colorPickerFormat = SNPColorFormatNext(colorPickerFormat, reverse);
    if (useLiveMouse) {
        CGPoint liveMouse = NSEvent.mouseLocation;
        if (DisplayContainingScreenPoint(liveMouse)) {
            UpdateColorPickerAtScreenPoint(liveMouse);
            return YES;
        }
    }
    if (activeColorPickerDisplay) {
        SNPSelectionPanel *panel = panels[activeColorPickerDisplay];
        if ([panel.contentView isKindOfClass:SNPSelectionView.class]) {
            SNPSelectionView *view = (SNPSelectionView *)panel.contentView;
            if ([view hasColorSample]) {
                return [view updateColorPickerAtPoint:[view colorSampleViewPoint] format:colorPickerFormat];
            }
        }
    }
    return NO;
}

static const NSTimeInterval ColorReceiptDuration = 0.34;

static void AddColorReceiptKeyframe(CALayer *layer, NSString *keyPath, NSArray *values, NSArray<CAMediaTimingFunction *> *timings) {
    CAKeyframeAnimation *motion = [CAKeyframeAnimation animationWithKeyPath:keyPath];
    motion.values = values;
    motion.keyTimes = @[@0, @0.42, @0.66, @0.85, @1];
    motion.timingFunctions = timings;
    motion.duration = ColorReceiptDuration;
    [layer addAnimation:motion forKey:keyPath];
}

static void AnimateColorReceipt(CALayer *shell, CAGradientLayer *tintGrad, CALayer *innerRim,
                                CALayer *glowShadow, CALayer *ambientShadow,
                                NSRect start, NSRect end) {
    // Animate the clip, not the contents. Matching bounds origins and positions
    // keep the loupe pixels stationary and the receipt text at its natural size.
    NSRect frames[] = {start, NSInsetRect(end, -6, 3), NSInsetRect(end, 3, -2),
                       NSInsetRect(end, -1, 0.6), end};
    NSMutableArray *shellBounds = [NSMutableArray array];
    NSMutableArray *gradBounds = [NSMutableArray array];
    NSMutableArray *rimBounds = [NSMutableArray array];
    NSMutableArray *centers = [NSMutableArray array];
    NSMutableArray *shellRadii = [NSMutableArray array];
    NSMutableArray *rimRadii = [NSMutableArray array];
    NSMutableArray *shadowPaths = [NSMutableArray array];
    for (NSUInteger i = 0; i < sizeof(frames) / sizeof(frames[0]); i++) {
        NSRect rect = frames[i];
        CGFloat radius = (i == 0) ? 12.0 : (NSHeight(rect) / 2.0);
        [shellBounds addObject:[NSValue valueWithRect:rect]];
        [gradBounds addObject:[NSValue valueWithRect:NSMakeRect(0, 0, NSWidth(rect), NSHeight(rect))]];
        [rimBounds addObject:[NSValue valueWithRect:NSMakeRect(0, 0, MAX(0, NSWidth(rect) - 2), MAX(0, NSHeight(rect) - 2))]];
        [centers addObject:[NSValue valueWithPoint:NSMakePoint(NSMidX(rect), NSMidY(rect))]];
        [shellRadii addObject:@(radius)];
        [rimRadii addObject:@(MAX(0.0, radius - 1.0))];
        CGPathRef path = SNPCreateAnimatableRoundedRectPath(rect, radius);
        [shadowPaths addObject:(__bridge id)path];
        CGPathRelease(path);
    }
    CAMediaTimingFunction *compress = [CAMediaTimingFunction functionWithControlPoints:0.32 :0.0 :0.50 :1.0];
    CAMediaTimingFunction *spring = [CAMediaTimingFunction functionWithName:kCAMediaTimingFunctionEaseInEaseOut];
    NSArray<CAMediaTimingFunction *> *timings = @[compress, spring, spring, spring];

    AddColorReceiptKeyframe(shell, @"bounds", shellBounds, timings);
    AddColorReceiptKeyframe(shell, @"position", centers, timings);
    AddColorReceiptKeyframe(shell, @"cornerRadius", shellRadii, timings);

    AddColorReceiptKeyframe(tintGrad, @"bounds", gradBounds, timings);
    AddColorReceiptKeyframe(tintGrad, @"position", centers, timings);

    AddColorReceiptKeyframe(innerRim, @"bounds", rimBounds, timings);
    AddColorReceiptKeyframe(innerRim, @"position", centers, timings);
    AddColorReceiptKeyframe(innerRim, @"cornerRadius", rimRadii, timings);

    AddColorReceiptKeyframe(glowShadow, @"shadowPath", shadowPaths, timings);
    AddColorReceiptKeyframe(ambientShadow, @"shadowPath", shadowPaths, timings);
}

static void ShowColorCopyToast(SNPSelectionView *view, NSString *value, BOOL copied) {
    DismissColorCopyToast();
    SNPColorLoupeView *loupe = view.colorLoupe;
    // Freeze the exact sampled color at confirmation so the post-pick capsule matches the loupe seamlessly.
    SNPColorRGB rgb = loupe.centerRGB;
    BOOL reduceTransparency = NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceTransparency;
    BOOL highContrast = NSWorkspace.sharedWorkspace.accessibilityDisplayShouldIncreaseContrast;
    NSAppearanceName bestAppearance = [view.effectiveAppearance bestMatchFromAppearancesWithNames:@[NSAppearanceNameAqua, NSAppearanceNameDarkAqua]];
    BOOL darkAppearance = [bestAppearance isEqualToString:NSAppearanceNameDarkAqua];

    SNPColorChromaticStyle style;
    if (copied) {
        style = SNPComputeColorChromaticStyle(rgb, highContrast);
    } else {
        // Cohesive frosted error capsule when clipboard write fails.
        memset(&style, 0, sizeof(style));
        style.tintHi  = (SNPColorRGBA){220.0 / 255.0, 38.0 / 255.0, 38.0 / 255.0, 0.12};
        style.tintLo  = (SNPColorRGBA){220.0 / 255.0, 38.0 / 255.0, 38.0 / 255.0, 0.04};
        style.tintEnd = (SNPColorRGBA){1.0, 1.0, 1.0, 0.16};
        style.border  = (SNPColorRGBA){220.0 / 255.0, 38.0 / 255.0, 38.0 / 255.0, highContrast ? 0.62 : 0.34};
        style.glow    = (SNPColorRGBA){185.0 / 255.0, 28.0 / 255.0, 28.0 / 255.0, 0.20};
        style.checkInk = (SNPColorRGBA){153.0 / 255.0, 27.0 / 255.0, 27.0 / 255.0, 1.0};
    }

    NSRect display = view.window.frame;
    NSRect source = [view.window convertRectToScreen:[loupe convertRect:loupe.bounds toView:nil]];
    NSPoint pointer = [view.window convertPointToScreen:[view convertPoint:view.colorSampleViewPoint toView:nil]];
    NSString *copiedWord = SNPLocalized(@"Copied");
    NSString *message = copied ? [NSString stringWithFormat:@"%@   ✓ %@", value, copiedWord]
                               : SNPLocalized(@"Couldn’t copy color. Try again.");

    NSTextField *label = [NSTextField labelWithString:@""];
    if (copied) {
        NSMutableAttributedString *attr = [[NSMutableAttributedString alloc] init];
        [attr appendAttributedString:[[NSAttributedString alloc] initWithString:value attributes:@{
            NSFontAttributeName: [NSFont monospacedSystemFontOfSize:12.0 weight:NSFontWeightSemibold],
            NSForegroundColorAttributeName: [NSColor colorWithSRGBRed:21.0/255.0 green:23.0/255.0 blue:34.0/255.0 alpha:1.0],
        }]];
        [attr appendAttributedString:[[NSAttributedString alloc] initWithString:@"  " attributes:@{
            NSFontAttributeName: [NSFont systemFontOfSize:12.0 weight:NSFontWeightRegular],
        }]];
        [attr appendAttributedString:[[NSAttributedString alloc] initWithString:@"✓" attributes:@{
            NSFontAttributeName: [NSFont systemFontOfSize:12.0 weight:NSFontWeightBold],
            NSForegroundColorAttributeName: SNPColorNSColorFromRGBA(style.checkInk),
        }]];
        [attr appendAttributedString:[[NSAttributedString alloc] initWithString:@" " attributes:@{
            NSFontAttributeName: [NSFont systemFontOfSize:10.0 weight:NSFontWeightRegular],
        }]];
        NSColor *statusColor = highContrast
            ? [NSColor colorWithSRGBRed:43.0/255.0 green:47.0/255.0 blue:62.0/255.0 alpha:1.0]
            : [NSColor colorWithSRGBRed:70.0/255.0 green:75.0/255.0 blue:96.0/255.0 alpha:1.0];
        [attr appendAttributedString:[[NSAttributedString alloc] initWithString:copiedWord attributes:@{
            NSFontAttributeName: [NSFont systemFontOfSize:12.0 weight:NSFontWeightMedium],
            NSForegroundColorAttributeName: statusColor,
        }]];
        label.attributedStringValue = attr;
    } else {
        label.stringValue = message;
        label.font = [NSFont systemFontOfSize:12.5 weight:NSFontWeightMedium];
        label.textColor = [NSColor colorWithSRGBRed:153.0/255.0 green:27.0/255.0 blue:27.0/255.0 alpha:1.0];
    }
    [label sizeToFit];

    CGFloat inset = copied ? 36.0 : 14.0;
    CGFloat rightPad = copied ? 13.0 : 14.0;
    NSSize size = NSMakeSize(ceil(NSWidth(label.frame)) + inset + rightPad, 34.0);
    NSRect target = ColorReceiptFrame(source, pointer, size, display);
    BOOL animate = copied && !NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion;
    // Capture only the loupe, before the selection panels release their frozen images.
    NSBitmapImageRep *snapshot = animate ? [loupe bitmapImageRepForCachingDisplayInRect:loupe.bounds] : nil;
    if (snapshot) [loupe cacheDisplayInRect:loupe.bounds toBitmapImageRep:snapshot];

    NSRect rawFrame = snapshot ? NSUnionRect(source, NSInsetRect(target, -6, -2)) : target;
    // Pad window bounds for the soft chromatic drop shadow while staying strictly inside the active display.
    NSRect frame = NSIntersectionRect(display, NSInsetRect(rawFrame, -24.0, -24.0));
    if (NSIsEmptyRect(frame)) frame = rawFrame;

    NSPanel *toast = [[NSPanel alloc] initWithContentRect:frame
        styleMask:NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel
        backing:NSBackingStoreBuffered defer:NO];
    toast.opaque = NO;
    toast.backgroundColor = NSColor.clearColor;
    toast.hasShadow = NO;
    toast.ignoresMouseEvents = YES;
    toast.hidesOnDeactivate = NO;
    toast.animationBehavior = NSWindowAnimationBehaviorNone;
    toast.level = NSScreenSaverWindowLevel + 1;
    toast.collectionBehavior = NSWindowCollectionBehaviorMoveToActiveSpace |
                               NSWindowCollectionBehaviorFullScreenAuxiliary |
                               NSWindowCollectionBehaviorIgnoresCycle;
    NSRect end = NSOffsetRect(target, -frame.origin.x, -frame.origin.y);
    NSRect start = NSOffsetRect(source, -frame.origin.x, -frame.origin.y);
    toast.contentView.wantsLayer = YES;
    toast.contentView.layer.masksToBounds = NO;

    CGFloat pillRadius = size.height / 2.0;

    // 1. Shadow host (below blur & shell): soft colored spread shadow + subtle neutral grounding shadow.
    NSView *shadowHost = [[NSView alloc] initWithFrame:toast.contentView.bounds];
    shadowHost.wantsLayer = YES;
    shadowHost.layer.masksToBounds = NO;
    [toast.contentView addSubview:shadowHost];

    CGPathRef endShadowPath = SNPCreateAnimatableRoundedRectPath(end, pillRadius);
    CGColorRef glowCG = SNPColorCreateSRGBCGColor((SNPColorRGBA){style.glow.r, style.glow.g, style.glow.b, 1.0});
    CALayer *glowShadow = [CALayer layer];
    glowShadow.frame = shadowHost.bounds;
    glowShadow.masksToBounds = NO;
    glowShadow.shadowPath = endShadowPath;
    glowShadow.shadowColor = glowCG;
    glowShadow.shadowOpacity = (float)style.glow.a;
    glowShadow.shadowRadius = 14.0;
    glowShadow.shadowOffset = CGSizeMake(0.0, -5.0);
    [shadowHost.layer addSublayer:glowShadow];
    if (glowCG) CGColorRelease(glowCG);

    CALayer *ambientShadow = [CALayer layer];
    ambientShadow.frame = shadowHost.bounds;
    ambientShadow.masksToBounds = NO;
    ambientShadow.shadowPath = endShadowPath;
    ambientShadow.shadowColor = [NSColor colorWithSRGBRed:15.0/255.0 green:23.0/255.0 blue:42.0/255.0 alpha:1.0].CGColor;
    ambientShadow.shadowOpacity = darkAppearance ? 0.28f : 0.14f;
    ambientShadow.shadowRadius = darkAppearance ? 8.0 : 4.5;
    ambientShadow.shadowOffset = CGSizeMake(0.0, -2.0);
    [shadowHost.layer addSublayer:ambientShadow];
    CGPathRelease(endShadowPath);

    // 2. Native frosted backdrop behind the settled capsule (fades in smoothly as the jelly settles).
    if (!reduceTransparency) {
        NSVisualEffectView *backdrop = [[NSVisualEffectView alloc] initWithFrame:end];
        backdrop.appearance = [NSAppearance appearanceNamed:NSAppearanceNameAqua];
        backdrop.material = NSVisualEffectMaterialPopover;
        backdrop.blendingMode = NSVisualEffectBlendingModeBehindWindow;
        backdrop.state = NSVisualEffectStateActive;
        backdrop.wantsLayer = YES;
        backdrop.layer.cornerRadius = pillRadius;
        backdrop.layer.cornerCurve = kCACornerCurveContinuous;
        backdrop.layer.masksToBounds = YES;
        [toast.contentView addSubview:backdrop];
        if (snapshot) {
            CABasicAnimation *blurIn = [CABasicAnimation animationWithKeyPath:@"opacity"];
            blurIn.fromValue = @0;
            blurIn.toValue = @1;
            blurIn.duration = 0.08;
            blurIn.beginTime = CACurrentMediaTime() + 0.28;
            blurIn.fillMode = kCAFillModeBackwards;
            [backdrop.layer addAnimation:blurIn forKey:@"backdropFadeIn"];
        }
    }

    // 3. Chromatic frost shell (clips morphing snapshot, 152deg chromatic gradient, and inner white glass rim).
    NSView *shellHost = [[NSView alloc] initWithFrame:toast.contentView.bounds];
    shellHost.wantsLayer = YES;
    shellHost.layer.masksToBounds = NO;
    [toast.contentView addSubview:shellHost];

    CGFloat frostAlpha = reduceTransparency ? 0.96 : (darkAppearance ? 0.88 : 0.85);
    CGColorRef tintHiCG = SNPColorCreateSRGBCGColor(style.tintHi);
    CGColorRef tintLoCG = SNPColorCreateSRGBCGColor(style.tintLo);
    CGColorRef tintEndCG = SNPColorCreateSRGBCGColor(style.tintEnd);
    CGColorRef borderCG = SNPColorCreateSRGBCGColor(style.border);

    CALayer *shell = [CALayer layer];
    shell.bounds = end;
    shell.position = NSMakePoint(NSMidX(end), NSMidY(end));
    shell.masksToBounds = YES;
    shell.cornerRadius = pillRadius;
    shell.cornerCurve = kCACornerCurveContinuous;
    shell.backgroundColor = [NSColor colorWithSRGBRed:252.0/255.0 green:253.0/255.0 blue:255.0/255.0 alpha:frostAlpha].CGColor;
    shell.borderWidth = highContrast ? 1.5 : 1.0;
    shell.borderColor = borderCG;
    [shellHost.layer addSublayer:shell];

    CAGradientLayer *tintGrad = [CAGradientLayer layer];
    tintGrad.bounds = CGRectMake(0, 0, NSWidth(end), NSHeight(end));
    tintGrad.position = CGPointMake(NSMidX(end), NSMidY(end));
    tintGrad.colors = @[(__bridge id)tintHiCG, (__bridge id)tintLoCG, (__bridge id)tintEndCG];
    tintGrad.locations = @[@0.0, @0.56, @1.0];
    tintGrad.startPoint = CGPointMake(0.26, 1.0);
    tintGrad.endPoint = CGPointMake(0.74, 0.0);
    [shell addSublayer:tintGrad];

    CALayer *innerRim = [CALayer layer];
    innerRim.bounds = CGRectMake(0, 0, MAX(0, NSWidth(end) - 2), MAX(0, NSHeight(end) - 2));
    innerRim.position = CGPointMake(NSMidX(end), NSMidY(end));
    innerRim.cornerRadius = MAX(0.0, pillRadius - 1.0);
    innerRim.cornerCurve = kCACornerCurveContinuous;
    innerRim.borderWidth = 1.0;
    innerRim.borderColor = [NSColor colorWithSRGBRed:1.0 green:1.0 blue:1.0 alpha:darkAppearance ? 0.86 : 0.78].CGColor;
    [shell addSublayer:innerRim];

    if (tintHiCG) CGColorRelease(tintHiCG);
    if (tintLoCG) CGColorRelease(tintLoCG);
    if (tintEndCG) CGColorRelease(tintEndCG);
    if (borderCG) CGColorRelease(borderCG);

    // 4. Receipt foreground (neutral-isolated true-color swatch + deep-ink/emerald text).
    NSView *receipt = [[NSView alloc] initWithFrame:end];
    receipt.wantsLayer = YES;
    [toast.contentView addSubview:receipt];
    if (copied) {
        NSView *swatchRing = [[NSView alloc] initWithFrame:NSMakeRect(10, 8, 18, 18)];
        swatchRing.wantsLayer = YES;
        swatchRing.layer.cornerRadius = 5.5;
        swatchRing.layer.cornerCurve = kCACornerCurveContinuous;
        swatchRing.layer.backgroundColor = [NSColor colorWithSRGBRed:1.0 green:1.0 blue:1.0 alpha:1.0].CGColor;
        swatchRing.layer.borderWidth = 0.75;
        swatchRing.layer.borderColor = [NSColor colorWithSRGBRed:15.0/255.0 green:23.0/255.0 blue:42.0/255.0 alpha:0.14].CGColor;
        [receipt addSubview:swatchRing];

        CGColorRef swatchCG = SNPColorCreateSRGBCGColor((SNPColorRGBA){rgb.r / 255.0, rgb.g / 255.0, rgb.b / 255.0, 1.0});
        NSView *swatch = [[NSView alloc] initWithFrame:NSMakeRect(2, 2, 14, 14)];
        swatch.wantsLayer = YES;
        swatch.layer.cornerRadius = 4.0;
        swatch.layer.cornerCurve = kCACornerCurveContinuous;
        swatch.layer.backgroundColor = swatchCG;
        swatch.layer.borderWidth = 1.0;
        swatch.layer.borderColor = [NSColor colorWithSRGBRed:15.0/255.0 green:23.0/255.0 blue:42.0/255.0 alpha:0.16].CGColor;
        [swatchRing addSubview:swatch];
        if (swatchCG) CGColorRelease(swatchCG);
    }
    [label setFrameOrigin:NSMakePoint(inset, floor((size.height - NSHeight(label.frame)) / 2))];
    [receipt addSubview:label];

    if (snapshot) {
        CALayer *pixels = [CALayer layer];
        pixels.frame = start;
        pixels.contents = (__bridge id)snapshot.CGImage;
        pixels.opacity = 0;
        [shell addSublayer:pixels];
        AnimateColorReceipt(shell, tintGrad, innerRim, glowShadow, ambientShadow, start, end);
        CABasicAnimation *fade = [CABasicAnimation animationWithKeyPath:@"opacity"];
        fade.fromValue = @1;
        fade.toValue = @0;
        fade.duration = 0.12;
        [pixels addAnimation:fade forKey:@"loupeFade"];
        fade.fromValue = @0;
        fade.toValue = @1;
        fade.beginTime = CACurrentMediaTime() + 0.09;
        fade.fillMode = kCAFillModeBackwards;
        [receipt.layer addAnimation:fade forKey:@"receiptFade"];
    }
    toast.title = message;
    colorCopyToast = toast;
    // Present the replacement before the selection panels are taken down.
    if (toast.screen) [toast orderFrontRegardless];
    if (copied) CancelSelection();
    NSTimeInterval delay = copied ? 1.0 + (snapshot ? ColorReceiptDuration : 0) : 2.0;
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(delay * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{
        if (colorCopyToast != toast) return;
        [NSAnimationContext runAnimationGroup:^(NSAnimationContext *context) {
            context.duration = 0.20;
            toast.animator.alphaValue = 0;
        } completionHandler:^{
            if (colorCopyToast == toast) DismissColorCopyToast();
        }];
    });
}

static BOOL CopyCurrentColorAndExit(BOOL useLiveMouse) {
    if (!ShouldShowColorPicker()) return NO;
    if (useLiveMouse) {
        CGPoint liveMouse = NSEvent.mouseLocation;
        if (DisplayContainingScreenPoint(liveMouse)) {
            UpdateColorPickerAtScreenPoint(liveMouse);
        }
    }
    if (!activeColorPickerDisplay) return NO;
    SNPSelectionPanel *panel = panels[activeColorPickerDisplay];
    if (![panel.contentView isKindOfClass:SNPSelectionView.class]) return NO;
    SNPSelectionView *view = (SNPSelectionView *)panel.contentView;
    NSString *colorText = [view currentColorPickerFormattedValue];
    if (colorText.length == 0) return NO;
    ShowColorCopyToast(view, colorText, SNPWriteColorTextToClipboard(colorText));
    return YES;
}

static void SetSelectionMode(SNPSelectionMode mode) {
    selectionMode = mode;
    windowPressed = NO;
    highlightedWindow = kCGNullWindowID;
    highlightedFrame = CGRectZero;
    highlightedMenu = NO;
    highlightedBadgeDisplay = nil;
    CGPoint mouse = NSEvent.mouseLocation;
    if (SelectsWindows()) {
        LookupWindowAt(mouse, &highlightedWindow, &highlightedFrame, &highlightedMenu);
    }
    ApplyWindowHighlight(mouse, YES);
    UpdateColorPickerAtScreenPoint(mouse);
    RefreshSelectionCursors();
}

static int WritePNGDataToClipboard(NSData *png) {
    if (png.length == 0) return 0;
    NSPasteboardItem *item = [[NSPasteboardItem alloc] init];
    if (![item setData:png forType:NSPasteboardTypePNG]) return 0;
    NSPasteboard *board = NSPasteboard.generalPasteboard;
    if (SNPDeviceSyncCanSend((void *)png.bytes, png.length, true)) {
        [board prepareForNewContentsWithOptions:NSPasteboardContentsCurrentHostOnly];
    } else {
        [board clearContents];
    }
    return [board writeObjects:@[item]] ? 1 : 0;
}

static size_t SNPPageSize(void) {
    static size_t pageSize = 0;
    static dispatch_once_t once;
    dispatch_once(&once, ^{
        long ps = sysconf(_SC_PAGESIZE);
        pageSize = (ps > 0) ? (size_t)ps : 16384;
    });
    return pageSize;
}

static size_t SNPRoundUpPage(size_t n) {
    size_t ps = SNPPageSize();
    if (n == 0 || n > SIZE_MAX - (ps - 1)) return 0;
    return (n + ps - 1) & ~(ps - 1);
}

static void SNPUnmapDataProvider(void *info, const void *data, size_t size) {
    (void)size;
    if (data && info) {
        uintptr_t base = (uintptr_t)data & ~(SNPPageSize() - 1);
        munmap((void *)base, (size_t)info);
    }
}

typedef struct {
    void *rawMap;
    size_t mappedLen;
    void *pixels;
    size_t bytesPerRow;
    size_t byteCount;
    BOOL cowPopulated;
} SNPMappedBitmap;

static void SNPFreeMappedBitmap(SNPMappedBitmap *bmp) {
    if (!bmp) return;
    if (bmp->rawMap && bmp->mappedLen > 0) {
        munmap(bmp->rawMap, bmp->mappedLen);
    }
    memset(bmp, 0, sizeof(*bmp));
}

static BOOL SNPComputePackedBitmapLayout(size_t width, size_t height, size_t bytesPerPixel,
                                         size_t *outBpr, size_t *outByteCount) {
    if (width == 0 || height == 0 || bytesPerPixel == 0) return NO;
    if (width > (SIZE_MAX - 15) / bytesPerPixel) return NO;
    size_t bpr = (width * bytesPerPixel + 15) & ~(size_t)15;
    if (bpr == 0 || height > SIZE_MAX / bpr) return NO;
    if (outBpr) *outBpr = bpr;
    if (outByteCount) *outByteCount = bpr * height;
    return YES;
}

static BOOL SNPAllocMappedBitmap(size_t bytesPerRow, size_t byteCount, size_t pageOffset, SNPMappedBitmap *out) {
    if (!out) return NO;
    memset(out, 0, sizeof(*out));
    size_t ps = SNPPageSize();
    if (byteCount == 0 || pageOffset >= ps || byteCount > SIZE_MAX - pageOffset) return NO;
    size_t mappedLen = SNPRoundUpPage(pageOffset + byteCount);
    if (mappedLen == 0) return NO;
    void *mapped = mmap(NULL, mappedLen, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANON, -1, 0);
    if (mapped == MAP_FAILED) return NO;
    out->rawMap = mapped;
    out->mappedLen = mappedLen;
    out->pixels = (uint8_t *)mapped + pageOffset;
    out->bytesPerRow = bytesPerRow;
    out->byteCount = byteCount;
    return YES;
}

static CGImageRef SNPCreateImageFromMappedBitmap(SNPMappedBitmap *bmp,
                                                 size_t width, size_t height,
                                                 size_t bpc, size_t bpp,
                                                 CGColorSpaceRef space,
                                                 CGBitmapInfo bitmapInfo,
                                                 bool shouldInterpolate,
                                                 CGColorRenderingIntent intent) {
    if (!bmp || !bmp->rawMap || !bmp->pixels || bmp->mappedLen == 0 || bmp->byteCount == 0) {
        SNPFreeMappedBitmap(bmp);
        return NULL;
    }
    void *pixels = bmp->pixels;
    size_t bpr = bmp->bytesPerRow;
    size_t byteCount = bmp->byteCount;
    size_t mappedLen = bmp->mappedLen;
    CGDataProviderRef provider = CGDataProviderCreateWithData((void *)mappedLen, pixels, byteCount, SNPUnmapDataProvider);
    if (!provider) {
        SNPFreeMappedBitmap(bmp);
        return NULL;
    }
    memset(bmp, 0, sizeof(*bmp));
    CGImageRef image = CGImageCreate(width, height, bpc, bpp, bpr, space, bitmapInfo,
                                     provider, NULL, shouldInterpolate, intent);
    CGDataProviderRelease(provider);
    return image;
}

static inline void WriteBE32(uint8_t *dst, uint32_t value) {
    dst[0] = (uint8_t)((value >> 24) & 0xFF);
    dst[1] = (uint8_t)((value >> 16) & 0xFF);
    dst[2] = (uint8_t)((value >> 8) & 0xFF);
    dst[3] = (uint8_t)(value & 0xFF);
}

static void WritePNGChunk(uint8_t **cursor, const char type[4], const void *payload, uint32_t length) {
    uint8_t *p = *cursor;
    WriteBE32(p, length);
    p += 4;
    memcpy(p, type, 4);
    p += 4;
    if (length > 0) {
        memcpy(p, payload, length);
        p += length;
    }
    uLong crc = crc32(0L, Z_NULL, 0);
    crc = crc32(crc, (const Bytef *)type, 4);
    if (length > 0) crc = crc32(crc, (const Bytef *)payload, length);
    WriteBE32(p, (uint32_t)crc);
    p += 4;
    *cursor = p;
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

static inline uint8_t UnpremultiplyChannel(uint8_t c, uint8_t a) {
    uint32_t v = ((uint32_t)c * 255u + (uint32_t)(a >> 1)) / (uint32_t)a;
    return (uint8_t)(v > 255u ? 255u : v);
}

static void FilterSubRows(const uint8_t *base, size_t srcBpr, size_t yStart, size_t rows,
                          size_t width, size_t rowBytes, SNPPixelLayout layout,
                          BOOL fastBGRAOpaque, BOOL fastBGRAPremul, uint8_t *dstBuf) {
    if (fastBGRAOpaque) {
        for (size_t i = 0; i < rows; i++) {
            const uint8_t *src = base + (yStart + i) * srcBpr;
            uint8_t *f = dstBuf + i * rowBytes;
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
            const uint8_t *src = base + (yStart + i) * srcBpr;
            uint8_t *f = dstBuf + i * rowBytes;
            f[0] = 1; // Sub filter
            uint8_t *dst = f + 1;
            uint8_t pr = 0, pg = 0, pb = 0, pa = 0;
            for (size_t x = 0; x < width; x++) {
                uint8_t b = src[0], g = src[1], r = src[2], a = src[3];
                if (a == 0) {
                    r = 0; g = 0; b = 0;
                } else if (a < 255) {
                    r = UnpremultiplyChannel(r, a);
                    g = UnpremultiplyChannel(g, a);
                    b = UnpremultiplyChannel(b, a);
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
            const uint8_t *src = base + (yStart + i) * srcBpr;
            uint8_t *f = dstBuf + i * rowBytes;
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
            const uint8_t *src = base + (yStart + i) * srcBpr;
            uint8_t *f = dstBuf + i * rowBytes;
            f[0] = 1;
            uint8_t *dst = f + 1;
            uint8_t pr = 0, pg = 0, pb = 0, pa = 0;
            for (size_t x = 0; x < width; x++) {
                uint8_t r = src[layout.rOff], g = src[layout.gOff], b = src[layout.bOff], a = src[layout.aOff];
                if (layout.isPremultiplied) {
                    if (a == 0) {
                        r = 0; g = 0; b = 0;
                    } else if (a < 255) {
                        r = UnpremultiplyChannel(r, a);
                        g = UnpremultiplyChannel(g, a);
                        b = UnpremultiplyChannel(b, a);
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
}

#define SNP_PNG_MMAP_THRESHOLD ((size_t)(256 * 1024))
#define SNP_PNG_OVERFLOW_CHUNK ((size_t)(256 * 1024))
#define SNP_PNG_FILTER_BATCH   ((size_t)(64 * 1024))

typedef struct {
    uint8_t *data;
    size_t len;
    size_t allocSize;
    BOOL isMapped;
} SNPPNGChunk;

typedef struct {
    SNPPNGChunk *chunks;
    size_t chunkCount;
    size_t chunkCap;
    size_t totalLen;
    uLong adler;
    uLong crc;
    size_t rawLen;
    BOOL ok;
} SNPPNGStripe;

static void SNPFreeChunk(SNPPNGChunk *chunk) {
    if (!chunk || !chunk->data) return;
    if (chunk->isMapped) {
        munmap(chunk->data, chunk->allocSize);
    } else {
        free(chunk->data);
    }
    chunk->data = NULL;
    chunk->len = 0;
    chunk->allocSize = 0;
    chunk->isMapped = NO;
}

static void SNPFreeStripe(SNPPNGStripe *stripe) {
    if (!stripe) return;
    for (size_t i = 0; i < stripe->chunkCount; i++) {
        SNPFreeChunk(&stripe->chunks[i]);
    }
    free(stripe->chunks);
    stripe->chunks = NULL;
    stripe->chunkCount = 0;
    stripe->chunkCap = 0;
    stripe->totalLen = 0;
}

static SNPPNGChunk *SNPStripeAllocChunk(SNPPNGStripe *stripe, size_t minCap) {
    if (stripe->chunkCount == stripe->chunkCap) {
        size_t nextCap = stripe->chunkCap ? stripe->chunkCap * 2 : 8;
        SNPPNGChunk *grown = realloc(stripe->chunks, nextCap * sizeof(SNPPNGChunk));
        if (!grown) return NULL;
        stripe->chunks = grown;
        stripe->chunkCap = nextCap;
    }
    uint8_t *mem = NULL;
    size_t allocSize = 0;
    BOOL isMapped = NO;
    if (stripe->chunkCount == 0 && minCap < SNP_PNG_MMAP_THRESHOLD) {
        allocSize = minCap;
        mem = malloc(allocSize);
        if (!mem) return NULL;
    } else {
        size_t req = MAX(minCap, SNP_PNG_OVERFLOW_CHUNK);
        allocSize = SNPRoundUpPage(req);
        if (allocSize == 0) return NULL;
        void *mapped = mmap(NULL, allocSize, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANON, -1, 0);
        if (mapped == MAP_FAILED) return NULL;
        mem = (uint8_t *)mapped;
        isMapped = YES;
    }
    SNPPNGChunk *chunk = &stripe->chunks[stripe->chunkCount++];
    *chunk = (SNPPNGChunk){mem, 0, allocSize, isMapped};
    return chunk;
}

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
    CFIndex rawDataLen = CFDataGetLength(rawData);
    if (rawDataLen < 0 || (size_t)rawDataLen < requiredBytes) {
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

        // Stream rows through an L1/L2-resident filter batch buffer instead of allocating
        // a full-stripe filtered buffer and a full deflateBound output buffer up front.
        size_t batchRows = MAX((size_t)1, SNP_PNG_FILTER_BATCH / rowBytes);
        if (batchRows > rows) batchRows = rows;
        uint8_t *batchBuf = malloc(batchRows * rowBytes);
        if (!batchBuf) return;

        z_stream zs;
        memset(&zs, 0, sizeof(zs));
        if (deflateInit2(&zs, 2, Z_DEFLATED, -15, 8, Z_DEFAULT_STRATEGY) != Z_OK) {
            free(batchBuf);
            return;
        }

        SNPPNGStripe st = {0};
        st.adler = 1L;
        st.crc = 0L;
        st.rawLen = rawLen;
        size_t firstCap = MIN((size_t)(64 * 1024), MAX((size_t)4096, rawLen / 8 + 128));
        SNPPNGChunk *cur = SNPStripeAllocChunk(&st, firstCap);
        if (!cur) {
            deflateEnd(&zs);
            free(batchBuf);
            SNPFreeStripe(&st);
            return;
        }

        BOOL isLast = (s == stripes - 1);
        BOOL failed = NO;
        for (size_t rowOff = 0; rowOff < rows && !failed; ) {
            size_t n = MIN(batchRows, rows - rowOff);
            size_t inLen = n * rowBytes;
            FilterSubRows(base, srcBpr, y0 + rowOff, n, width, rowBytes,
                          layout, fastBGRAOpaque, fastBGRAPremul, batchBuf);
            st.adler = adler32(st.adler, batchBuf, (uInt)inLen);
            rowOff += n;

            BOOL lastBatch = (rowOff == rows);
            int flush = lastBatch ? (isLast ? Z_FINISH : Z_SYNC_FLUSH) : Z_NO_FLUSH;
            zs.next_in = batchBuf;
            zs.avail_in = (uInt)inLen;

            for (;;) {
                if (cur->len == cur->allocSize) {
                    if (cur->len > 0) {
                        st.crc = crc32(st.crc, cur->data, (uInt)cur->len);
                        st.totalLen += cur->len;
                    }
                    cur = SNPStripeAllocChunk(&st, SNP_PNG_OVERFLOW_CHUNK);
                    if (!cur) {
                        failed = YES;
                        break;
                    }
                }
                size_t avail = cur->allocSize - cur->len;
                zs.next_out = cur->data + cur->len;
                zs.avail_out = (uInt)MIN(avail, (size_t)UINT_MAX);
                uInt beforeOut = zs.avail_out;
                int zret = deflate(&zs, flush);
                cur->len += (size_t)(beforeOut - zs.avail_out);

                if (flush == Z_FINISH) {
                    if (zret == Z_STREAM_END) break;
                    if (zret != Z_OK && zret != Z_BUF_ERROR) { failed = YES; break; }
                    if (zret == Z_BUF_ERROR && cur->len < cur->allocSize) { failed = YES; break; }
                } else if (flush == Z_SYNC_FLUSH) {
                    if (zret != Z_OK && zret != Z_BUF_ERROR) { failed = YES; break; }
                    if (zs.avail_in == 0 && zs.avail_out > 0) break;
                    if (zret == Z_BUF_ERROR && zs.avail_in == 0 && cur->len < cur->allocSize) { failed = YES; break; }
                } else {
                    if (zret != Z_OK && zret != Z_BUF_ERROR) { failed = YES; break; }
                    if (zs.avail_in == 0) break;
                    if (zret == Z_BUF_ERROR && cur->len < cur->allocSize) { failed = YES; break; }
                }
            }
        }

        if (!failed && cur->len > 0) {
            st.crc = crc32(st.crc, cur->data, (uInt)cur->len);
            st.totalLen += cur->len;
        }
        BOOL totalMatches = (!failed && zs.avail_in == 0 && st.totalLen == (size_t)zs.total_out);
        deflateEnd(&zs);
        free(batchBuf);
        if (!totalMatches) {
            SNPFreeStripe(&st);
            return;
        }
        st.ok = YES;
        outs[s] = st;
    };

    if (stripes == 1) {
        encodeStripe(0);
    } else {
        dispatch_apply(stripes, dispatch_get_global_queue(QOS_CLASS_USER_INTERACTIVE, 0), encodeStripe);
    }
    CFRelease(rawData);

    // Standard zlib header for deflate, 32K window, fast compression (0x785E % 31 == 0).
    static const uint8_t zlibHeader[2] = {0x78, 0x5E};
    BOOL allOK = YES;
    size_t idatLen = 2 + 4; // zlib header + Adler-32 trailer
    uLong totalAdler = 1L;
    uLong idatCRC = crc32(0L, Z_NULL, 0);
    idatCRC = crc32(idatCRC, (const Bytef *)"IDAT", 4);
    idatCRC = crc32(idatCRC, zlibHeader, 2);
    for (size_t s = 0; s < stripes; s++) {
        if (!outs[s].ok || outs[s].totalLen > (size_t)INT32_MAX - idatLen) {
            allOK = NO;
            break;
        }
        idatLen += outs[s].totalLen;
        totalAdler = adler32_combine(totalAdler, outs[s].adler, (z_off_t)outs[s].rawLen);
        idatCRC = crc32_combine(idatCRC, outs[s].crc, (z_off_t)outs[s].totalLen);
    }
    if (!allOK) {
        for (size_t s = 0; s < stripes; s++) SNPFreeStripe(&outs[s]);
        free(outs);
        return nil;
    }

    // Prepare sRGB or iCCP chunk before allocating the output buffer so we size it
    // once to the exact PNG length (avoiding NSMutableData reallocations on wide-gamut ICC).
    BOOL hasSRGB = NO;
    uint8_t *iccpPayload = NULL;
    uint32_t iccpPayloadLen = 0;
    size_t colorChunkTotal = 0;
    if (colorSpace) {
        CFStringRef csName = CGColorSpaceGetName(colorSpace);
        if (csName && CFEqual(csName, kCGColorSpaceSRGB)) {
            hasSRGB = YES;
            colorChunkTotal = 12 + 1;
        } else {
            CFDataRef icc = CGColorSpaceCopyICCData(colorSpace);
            if (icc) {
                CFIndex iccLen = CFDataGetLength(icc);
                if (iccLen > 0 && iccLen < 4 * 1024 * 1024) {
                    uLongf zLen = compressBound((uLong)iccLen);
                    static const char profileName[] = "ICC Profile";
                    size_t headerLen = sizeof(profileName) + 1; // name + NUL + compression method 0
                    iccpPayload = malloc(headerLen + zLen);
                    if (iccpPayload) {
                        memcpy(iccpPayload, profileName, sizeof(profileName));
                        iccpPayload[sizeof(profileName)] = 0;
                        if (compress2(iccpPayload + headerLen, &zLen, CFDataGetBytePtr(icc), (uLong)iccLen, 6) == Z_OK) {
                            iccpPayloadLen = (uint32_t)(headerLen + zLen);
                            colorChunkTotal = 12 + (size_t)iccpPayloadLen;
                        } else {
                            free(iccpPayload);
                            iccpPayload = NULL;
                        }
                    }
                }
                CFRelease(icc);
            }
        }
    }

    // Signature (8) + IHDR (25) + color chunk + IDAT (12 + idatLen) + IEND (12).
    size_t overhead = 8 + 25 + colorChunkTotal + 12 + 12;
    if (idatLen > (size_t)INT_MAX - overhead) {
        free(iccpPayload);
        for (size_t s = 0; s < stripes; s++) SNPFreeStripe(&outs[s]);
        free(outs);
        return nil;
    }
    size_t totalLen = overhead + idatLen;

    uint8_t *pngBuf = NULL;
    size_t mappedLen = 0;
    BOOL outputMapped = (totalLen >= SNP_PNG_MMAP_THRESHOLD);
    if (outputMapped) {
        mappedLen = SNPRoundUpPage(totalLen);
        if (mappedLen > 0) {
            void *mapped = mmap(NULL, mappedLen, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANON, -1, 0);
            if (mapped != MAP_FAILED) pngBuf = (uint8_t *)mapped;
        }
    } else {
        pngBuf = malloc(totalLen);
    }
    if (!pngBuf) {
        free(iccpPayload);
        for (size_t s = 0; s < stripes; s++) SNPFreeStripe(&outs[s]);
        free(outs);
        return nil;
    }

    uint8_t *p = pngBuf;
    static const uint8_t signature[8] = {137, 80, 78, 71, 13, 10, 26, 10};
    memcpy(p, signature, 8);
    p += 8;

    uint8_t ihdr[13] = {
        (uint8_t)((width >> 24) & 0xFF), (uint8_t)((width >> 16) & 0xFF),
        (uint8_t)((width >> 8) & 0xFF), (uint8_t)(width & 0xFF),
        (uint8_t)((height >> 24) & 0xFF), (uint8_t)((height >> 16) & 0xFF),
        (uint8_t)((height >> 8) & 0xFF), (uint8_t)(height & 0xFF),
        8, (uint8_t)(layout.isOpaque ? 2 : 6), 0, 0, 0
    };
    WritePNGChunk(&p, "IHDR", ihdr, 13);

    if (hasSRGB) {
        uint8_t intent = 0;
        WritePNGChunk(&p, "sRGB", &intent, 1);
    } else if (iccpPayload) {
        WritePNGChunk(&p, "iCCP", iccpPayload, iccpPayloadLen);
        free(iccpPayload);
        iccpPayload = NULL;
    }

    WriteBE32(p, (uint32_t)idatLen);
    p += 4;
    memcpy(p, "IDAT", 4);
    p += 4;
    memcpy(p, zlibHeader, 2);
    p += 2;
    for (size_t s = 0; s < stripes; s++) {
        for (size_t c = 0; c < outs[s].chunkCount; c++) {
            SNPPNGChunk *chunk = &outs[s].chunks[c];
            if (chunk->len > 0) {
                memcpy(p, chunk->data, chunk->len);
                p += chunk->len;
            }
            // Immediately release each chunk as its bytes are copied into the
            // demand-paged output buffer so at most one chunk overlaps in RAM.
            SNPFreeChunk(chunk);
        }
        free(outs[s].chunks);
    }
    free(outs);

    uint8_t adlerBytes[4] = {
        (uint8_t)((totalAdler >> 24) & 0xFF),
        (uint8_t)((totalAdler >> 16) & 0xFF),
        (uint8_t)((totalAdler >> 8) & 0xFF),
        (uint8_t)(totalAdler & 0xFF),
    };
    memcpy(p, adlerBytes, 4);
    p += 4;
    idatCRC = crc32(idatCRC, adlerBytes, 4);
    WriteBE32(p, (uint32_t)idatCRC);
    p += 4;
    WritePNGChunk(&p, "IEND", NULL, 0);

    if (outputMapped) {
        return [[NSData alloc] initWithBytesNoCopy:pngBuf
                                            length:totalLen
                                       deallocator:^(void *bytes, NSUInteger length) {
                                           (void)length;
                                           munmap(bytes, mappedLen);
                                       }];
    }
    return [[NSData alloc] initWithBytesNoCopy:pngBuf length:totalLen freeWhenDone:YES];
}

static NSData *PNGData(CGImageRef image) {
    NSData *fast = FastPNGData(image);
    return fast ?: ImageIOPNGData(image);
}

void *SNPCopyOCRPNG(uintptr_t imagePtr, size_t *length) {
    @autoreleasepool {
        NSData *png = PNGData((CGImageRef)imagePtr);
        if (!png.length) return NULL;
        void *result = malloc(png.length);
        if (!result) return NULL;
        memcpy(result, png.bytes, png.length);
        *length = png.length;
        return result;
    }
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

static BOOL DrawMarkupOutline(CGContextRef context, CGColorSpaceRef sRGB, CGSize imageSize,
                              CGFloat pixelsPerPoint, SNPMarkupOutline *outline) {
    if (!isfinite(outline.strokeWidth) || outline.strokeWidth <= 0) return NO;

    if ([outline isKindOfClass:SNPMarkupPath.class]) {
        CGContextSaveGState(context);
        CGContextTranslateCTM(context, 0, imageSize.height);
        CGContextScaleCTM(context, 1, -1);
        [(SNPMarkupPath *)outline drawInContext:context imageRect:(CGRect){CGPointZero, imageSize} scale:pixelsPerPoint];
        CGContextRestoreGState(context);
        return YES;
    }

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
    CGContextSaveGState(context);
    CGContextSetFillColorWithColor(context, ink);
    CGColorRelease(ink);

    if (outline.shape == SNPMarkupShapeEllipse) {
        CGRect outer = CGRectMake(x, y, w, h);
        CGContextBeginPath(context);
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
    CGContextRestoreGState(context);
    return YES;
}

typedef struct {
    CGColorSpaceRef space;
    BOOL sameColorSpace;
    size_t depth;
    size_t bytesPerPixel;
    CGBitmapInfo bitmapInfo;
} SNPCompositeBitmapFormat;

static BOOL SNPSourceMatchesBitmapContextFormat(CGImageRef original, size_t depth, size_t bytesPerPixel,
                                                CGBitmapInfo *outInfo) {
    if (CGImageIsMask(original) || CGImageGetDecode(original) != NULL) return NO;
    if (CGImageGetBitsPerComponent(original) != depth ||
        CGImageGetBitsPerPixel(original) != bytesPerPixel * 8) {
        return NO;
    }
    CGBitmapInfo info = CGImageGetBitmapInfo(original);
    if (info & kCGBitmapFloatComponents) return NO;
    CGBitmapInfo order = info & kCGBitmapByteOrderMask;
    CGImageAlphaInfo alpha = info & kCGBitmapAlphaInfoMask;
    if (depth == 8) {
        if (order == kCGBitmapByteOrder32Little) {
            if (alpha == kCGImageAlphaNoneSkipFirst || alpha == kCGImageAlphaPremultipliedFirst) {
                if (outInfo) *outInfo = info;
                return YES;
            }
            return NO;
        }
        if (order == kCGBitmapByteOrder32Big || order == kCGBitmapByteOrderDefault) {
            if (alpha == kCGImageAlphaNoneSkipLast || alpha == kCGImageAlphaPremultipliedLast ||
                alpha == kCGImageAlphaNoneSkipFirst || alpha == kCGImageAlphaPremultipliedFirst) {
                if (outInfo) *outInfo = info;
                return YES;
            }
        }
        return NO;
    }
    if (depth == 16) {
        if (order == kCGBitmapByteOrder16Host &&
            (alpha == kCGImageAlphaPremultipliedLast || alpha == kCGImageAlphaNoneSkipLast)) {
            if (outInfo) *outInfo = info;
            return YES;
        }
    }
    return NO;
}

static SNPCompositeBitmapFormat SNPResolveCompositeBitmapFormat(CGImageRef original, CGColorSpaceRef sRGB) {
    CGColorSpaceRef origSpace = CGImageGetColorSpace(original);
    BOOL sameColorSpace = (origSpace != NULL &&
                           CGColorSpaceGetModel(origSpace) == kCGColorSpaceModelRGB &&
                           CGColorSpaceSupportsOutput(origSpace));
    CGColorSpaceRef space = sameColorSpace ? origSpace : sRGB;
    size_t depth = CGImageGetBitsPerComponent(original) > 8 ? 16 : 8;
    size_t bytesPerPixel = (depth == 16) ? 8 : 4;

    CGBitmapInfo matchedInfo = 0;
    if (SNPSourceMatchesBitmapContextFormat(original, depth, bytesPerPixel, &matchedInfo)) {
        return (SNPCompositeBitmapFormat){
            .space = space,
            .sameColorSpace = sameColorSpace,
            .depth = depth,
            .bytesPerPixel = bytesPerPixel,
            .bitmapInfo = matchedInfo,
        };
    }

    // Outlines and redactions are fully opaque; preserve opacity on 8-bit opaque sources
    // so FastPNGData keeps 3-channel RGB encoding instead of bloating to 4-channel RGBA.
    CGImageAlphaInfo origAlpha = CGImageGetAlphaInfo(original);
    BOOL isOpaque8 = (depth == 8) &&
        (origAlpha == kCGImageAlphaNone ||
         origAlpha == kCGImageAlphaNoneSkipFirst ||
         origAlpha == kCGImageAlphaNoneSkipLast);
    CGBitmapInfo bitmapInfo = isOpaque8
        ? (CGBitmapInfo)(kCGImageAlphaNoneSkipFirst | kCGBitmapByteOrder32Little)
        : (depth == 16
           ? (CGBitmapInfo)(kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder16Host)
           : (CGBitmapInfo)(kCGImageAlphaPremultipliedFirst | kCGBitmapByteOrder32Little));
    return (SNPCompositeBitmapFormat){
        .space = space,
        .sameColorSpace = sameColorSpace,
        .depth = depth,
        .bytesPerPixel = bytesPerPixel,
        .bitmapInfo = bitmapInfo,
    };
}

// Populate a private mmap'd bitmap from `original` using page-aligned copy-on-write
// (mach_vm_copy) so untouched pages are shared with `original` instead of duplicating
// the full raster during markup compositing.
static BOOL SNPTryAllocMappedBitmapCOW(CGImageRef original,
                                       size_t width, size_t height,
                                       SNPCompositeBitmapFormat fmt,
                                       size_t packedBpr,
                                       SNPMappedBitmap *out) {
    if (!out || !fmt.sameColorSpace) return NO;
    if (CGImageIsMask(original) || CGImageGetDecode(original) != NULL) return NO;
    if (CGImageGetBitsPerComponent(original) != fmt.depth ||
        CGImageGetBitsPerPixel(original) != fmt.bytesPerPixel * 8 ||
        CGImageGetBitmapInfo(original) != fmt.bitmapInfo) {
        return NO;
    }

    size_t rowMinBytes = width * fmt.bytesPerPixel;
    size_t srcBpr = CGImageGetBytesPerRow(original);
    // Allow standard alignment padding (e.g. 64-byte IOSurface strides) while rejecting
    // wide-stride sub-image crops that would over-allocate compared to packed rows.
    if (srcBpr < rowMinBytes || (srcBpr % 16) != 0 || srcBpr > packedBpr + 64) return NO;
    if (height > SIZE_MAX / srcBpr) return NO;
    size_t dstByteCount = srcBpr * height;
    if (dstByteCount < SNP_PNG_MMAP_THRESHOLD) return NO;

    CGDataProviderRef provider = CGImageGetDataProvider(original);
    if (!provider) return NO;
    CFDataRef srcData = CGDataProviderCopyData(provider);
    if (!srcData) return NO;

    CFIndex rawLen = CFDataGetLength(srcData);
    size_t minRequired = (height - 1) * srcBpr + rowMinBytes;
    if (rawLen < 0 || (size_t)rawLen < minRequired) {
        CFRelease(srcData);
        return NO;
    }

    const uint8_t *srcPtr = CFDataGetBytePtr(srcData);
    if (!srcPtr) {
        CFRelease(srcData);
        return NO;
    }

    size_t ps = SNPPageSize();
    size_t pageOff = (uintptr_t)srcPtr & (ps - 1);
    if ((pageOff % 16) != 0) {
        CFRelease(srcData);
        return NO;
    }

    size_t copyLen = MIN((size_t)rawLen, dstByteCount);
    size_t head = (pageOff > 0) ? MIN(copyLen, ps - pageOff) : 0;
    size_t mid = (copyLen > head) ? ((copyLen - head) & ~(ps - 1)) : 0;
    size_t tail = copyLen - head - mid;
    if (mid < ps) {
        CFRelease(srcData);
        return NO;
    }

    SNPMappedBitmap bmp = {0};
    if (!SNPAllocMappedBitmap(srcBpr, dstByteCount, pageOff, &bmp)) {
        CFRelease(srcData);
        return NO;
    }

    uint8_t *dstPtr = (uint8_t *)bmp.pixels;
    kern_return_t kr = mach_vm_copy(mach_task_self(),
                                    (mach_vm_address_t)(srcPtr + head),
                                    (mach_vm_size_t)mid,
                                    (mach_vm_address_t)(dstPtr + head));
    if (kr != KERN_SUCCESS) {
        SNPFreeMappedBitmap(&bmp);
        CFRelease(srcData);
        return NO;
    }
    if (head > 0) memcpy(dstPtr, srcPtr, head);
    if (tail > 0) memcpy(dstPtr + head + mid, srcPtr + head + mid, tail);
    CFRelease(srcData);

    bmp.cowPopulated = YES;
    *out = bmp;
    return YES;
}

static BOOL SNPValidateMarkupInputs(CGSize imageSize,
                                    NSArray<SNPMarkupOutline *> *outlines,
                                    NSArray<SNPRedactionMark *> *redactions,
                                    NSArray<SNPMarkupTextAnnotation *> *textAnnotations,
                                    CGFloat imageShortSide) {
    if (!(imageSize.width > 0.0) || !(imageSize.height > 0.0)) return NO;
    if ((outlines.count > 0 || textAnnotations.count > 0) &&
        (!isfinite(imageShortSide) || imageShortSide <= 0.0)) {
        return NO;
    }
    for (SNPMarkupOutline *outline in outlines) {
        if (!isfinite(outline.strokeWidth) || outline.strokeWidth <= 0.0) return NO;
    }
    for (SNPMarkupTextAnnotation *ann in textAnnotations) {
        if (!SNPMarkupTextAnnotationIsValid(ann)) return NO;
    }
    for (SNPRedactionMark *mark in redactions) {
        CGRect r = mark.bounds;
        if (!isfinite(r.origin.x) || !isfinite(r.origin.y) ||
            !isfinite(r.size.width) || !isfinite(r.size.height) ||
            r.origin.x < 0.0 || r.origin.y < 0.0 ||
            r.size.width <= 0.0 || r.size.height <= 0.0 ||
            CGRectGetMaxX(r) > 1.000001 || CGRectGetMaxY(r) > 1.000001) {
            return NO;
        }
    }
    return YES;
}

static CGImageRef CopyImageWithMarkupAndRedactionsImpl(CGImageRef original,
                                                       NSArray<SNPMarkupOutline *> *outlines,
                                                       NSArray<SNPRedactionMark *> *redactions,
                                                       NSArray<SNPMarkupTextAnnotation *> *textAnnotations,
                                                       CGFloat imageShortSide,
                                                       BOOL forceDrawBase,
                                                       BOOL *outUsedCOW) {
    if (outUsedCOW) *outUsedCOW = NO;
    if (!original) return NULL;
    size_t width = CGImageGetWidth(original);
    size_t height = CGImageGetHeight(original);
    CGSize imageSize = CGSizeMake((CGFloat)width, (CGFloat)height);
    if (!SNPValidateMarkupInputs(imageSize, outlines, redactions, textAnnotations, imageShortSide)) {
        return NULL;
    }

    CGColorSpaceRef sRGB = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    if (!sRGB) return NULL;

    SNPCompositeBitmapFormat fmt = SNPResolveCompositeBitmapFormat(original, sRGB);
    size_t packedBpr = 0;
    size_t packedByteCount = 0;
    BOOL hasPackedLayout = SNPComputePackedBitmapLayout(width, height, fmt.bytesPerPixel, &packedBpr, &packedByteCount);

    SNPMappedBitmap bmp = {0};
    if (hasPackedLayout && packedByteCount >= SNP_PNG_MMAP_THRESHOLD) {
        if (!forceDrawBase) {
            SNPTryAllocMappedBitmapCOW(original, width, height, fmt, packedBpr, &bmp);
        }
        if (!bmp.rawMap) {
            SNPAllocMappedBitmap(packedBpr, packedByteCount, 0, &bmp);
        }
    }

    CGContextRef context = CGBitmapContextCreate(bmp.pixels, width, height, fmt.depth,
                                                 bmp.rawMap ? bmp.bytesPerRow : 0,
                                                 fmt.space, fmt.bitmapInfo);
    // A provider can expose a layout that this OS cannot use for drawing.
    // Retry with the original compositor's canonical format and redraw the base.
    if (!context) {
        SNPFreeMappedBitmap(&bmp);
        BOOL opaque = fmt.depth == 8 && (CGImageGetAlphaInfo(original) == kCGImageAlphaNone ||
                                       CGImageGetAlphaInfo(original) == kCGImageAlphaNoneSkipFirst ||
                                       CGImageGetAlphaInfo(original) == kCGImageAlphaNoneSkipLast);
        fmt.bitmapInfo = opaque ? (kCGImageAlphaNoneSkipFirst | kCGBitmapByteOrder32Little)
                                : (kCGImageAlphaPremultipliedLast |
                                   (fmt.depth == 16 ? kCGBitmapByteOrder16Host : kCGBitmapByteOrder32Big));
        context = CGBitmapContextCreate(NULL, width, height, fmt.depth, 0, fmt.space, fmt.bitmapInfo);
    }
    if (!context) {
        SNPFreeMappedBitmap(&bmp);
        CGColorSpaceRelease(sRGB);
        return NULL;
    }

    if (!bmp.cowPopulated) {
        CGContextSetBlendMode(context, kCGBlendModeCopy);
        CGContextDrawImage(context, CGRectMake(0, 0, (CGFloat)width, (CGFloat)height), original);
        CGContextSetBlendMode(context, kCGBlendModeNormal);
    } else if (outUsedCOW) {
        *outUsedCOW = YES;
    }

    BOOL ok = YES;
    CGFloat pixelsPerPoint = (outlines.count > 0 || textAnnotations.count > 0)
        ? (MIN((CGFloat)width, (CGFloat)height) / imageShortSide)
        : 1.0;

    for (SNPMarkupOutline *outline in outlines) {
        if (!DrawMarkupOutline(context, sRGB, imageSize, pixelsPerPoint, outline)) {
            ok = NO;
            break;
        }
    }
    if (ok && textAnnotations.count > 0) {
        ok = SNPDrawMarkupTextAnnotations(context, sRGB, imageSize, pixelsPerPoint, textAnnotations);
    }
    if (ok && redactions.count > 0) {
        ok = SNPDrawRedactionMarks(context, original, sRGB, imageSize, redactions);
    }

    CGImageRef marked = NULL;
    if (ok) {
        if (bmp.rawMap) {
            CGContextRelease(context);
            context = NULL;
            marked = SNPCreateImageFromMappedBitmap(&bmp, width, height, fmt.depth,
                                                    fmt.bytesPerPixel * 8, fmt.space, fmt.bitmapInfo,
                                                    false, kCGRenderingIntentDefault);
        } else {
            marked = CGBitmapContextCreateImage(context);
        }
    }

    if (context) CGContextRelease(context);
    SNPFreeMappedBitmap(&bmp);
    CGColorSpaceRelease(sRGB);
    return marked;
}

static CGImageRef CopyImageWithMarkupAndRedactions(CGImageRef original,
                                                   NSArray<SNPMarkupOutline *> *outlines,
                                                   NSArray<SNPRedactionMark *> *redactions,
                                                   NSArray<SNPMarkupTextAnnotation *> *textAnnotations,
                                                   CGFloat imageShortSide) {
    return CopyImageWithMarkupAndRedactionsImpl(original, outlines, redactions, textAnnotations,
                                                imageShortSide, NO, NULL);
}

#ifdef SNP_ENABLE_TEST_SUPPORT
CGImageRef SNPTestCopyMarkupPNGRoundTrip(CGImageRef original, NSArray<SNPMarkupOutline *> *outlines,
                                        NSArray<SNPRedactionMark *> *redactions, NSArray<SNPMarkupTextAnnotation *> *texts,
                                        CGFloat imageShortSide) {
    CGImageRef composed = CopyImageWithMarkupAndRedactions(original, outlines, redactions, texts, imageShortSide);
    if (!composed) return NULL;
    NSData *png = PNGData(composed);
    CGImageRelease(composed);
    if (!png.length) return NULL;
    CGImageSourceRef source = CGImageSourceCreateWithData((__bridge CFDataRef)png, NULL);
    if (!source) return NULL;
    CGImageRef decoded = CGImageSourceCreateImageAtIndex(source, 0, NULL);
    CFRelease(source);
    return decoded;
}

void *SNPCopyComposedPNGWithText(const void *bytes, size_t len,
                                 double imageShortSide,
                                 const SNPMarkupTestOutline *outlines, size_t outlineCount,
                                 const SNPRedactionTestMark *redactions, size_t redactionCount,
                                 const SNPMarkupTestText *texts, size_t textCount,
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
            if (mark.shape >= SNPMarkupShapeLine && mark.shape <= SNPMarkupShapePen) {
                NSArray *points = @[[NSValue valueWithPoint:NSMakePoint(mark.left, mark.top)],
                                    [NSValue valueWithPoint:NSMakePoint(mark.right, mark.bottom)]];
                [marks addObject:[[SNPMarkupPath alloc] initWithPoints:points width:mark.strokeFraction
                                                              rgb:mark.rgb shape:mark.shape]];
                continue;
            }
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
        NSMutableArray<SNPMarkupTextAnnotation *> *textMarks = [NSMutableArray arrayWithCapacity:textCount];
        for (size_t i = 0; i < textCount; i++) {
            SNPMarkupTestText tm = texts[i];
            NSString *textStr = tm.text ? [NSString stringWithUTF8String:tm.text] : @"";
            NSString *familyStr = tm.fontFamily ? [NSString stringWithUTF8String:tm.fontFamily] : @"";
            [textMarks addObject:[[SNPMarkupTextAnnotation alloc]
                initWithText:textStr
                      origin:CGPointMake(tm.originX, tm.originY)
                  fontFamily:familyStr
                    fontSize:tm.fontSize
                         rgb:tm.rgb]];
        }
        CGImageRef composed = CopyImageWithMarkupAndRedactions(original, marks, redactionMarks, textMarks, imageShortSide);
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

void *SNPCopyComposedPNG(const void *bytes, size_t len,
                         const SNPMarkupTestOutline *outlines, size_t outlineCount,
                         const SNPRedactionTestMark *redactions, size_t redactionCount,
                         int *outLen) {
    return SNPCopyComposedPNGWithText(bytes, len, 1.0, outlines, outlineCount, redactions, redactionCount, NULL, 0, outLen);
}

void *SNPCopyMarkedPNG(const void *bytes, size_t len, const SNPMarkupTestOutline *outlines, size_t count, int *outLen) {
    return SNPCopyComposedPNG(bytes, len, outlines, count, NULL, 0, outLen);
}

#include "capture_markup_test_support.h"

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

void *SNPCopyCustomTestPNG(const void *pixels, size_t pixelLen,
                           int width, int height, int bytesPerRow,
                           uint32_t bitmapInfo, int colorSpaceKind,
                           int cropX, int cropY, int cropW, int cropH,
                           bool allowImageIOFallback, size_t *outLen) {
    if (outLen) *outLen = 0;
    if (!pixels || pixelLen == 0 || width <= 0 || height <= 0 || bytesPerRow <= 0) return NULL;
    @autoreleasepool {
        CGColorSpaceRef cs = NULL;
        size_t bpc = 8;
        size_t bpp = 32;
        switch (colorSpaceKind) {
            case 0:
                cs = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
                break;
            case 1:
                cs = CGColorSpaceCreateWithName(kCGColorSpaceDisplayP3);
                break;
            case 2:
                cs = CGColorSpaceCreateWithName(kCGColorSpaceGenericRGBLinear);
                break;
            case 3:
                cs = CGColorSpaceCreateDeviceRGB();
                break;
            case 4:
                cs = CGColorSpaceCreateWithName(kCGColorSpaceGenericGrayGamma2_2);
                bpc = 8;
                bpp = 8;
                break;
            case 5:
                cs = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
                bpc = 16;
                bpp = 64;
                break;
            case 6:
                cs = CGColorSpaceCreateWithName(kCGColorSpaceExtendedSRGB);
                bpc = 32;
                bpp = 128;
                break;
            case 7:
                cs = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
                bpc = 8;
                bpp = 24;
                break;
            default:
                return NULL;
        }
        CFDataRef data = CFDataCreate(NULL, (const UInt8 *)pixels, (CFIndex)pixelLen);
        if (!data) {
            if (cs) CGColorSpaceRelease(cs);
            return NULL;
        }
        CGDataProviderRef provider = CGDataProviderCreateWithCFData(data);
        CFRelease(data);
        if (!provider) {
            if (cs) CGColorSpaceRelease(cs);
            return NULL;
        }
        CGImageRef img = CGImageCreate((size_t)width, (size_t)height, bpc, bpp, (size_t)bytesPerRow,
                                       cs, (CGBitmapInfo)bitmapInfo, provider, NULL, false, kCGRenderingIntentDefault);
        CGDataProviderRelease(provider);
        if (cs) CGColorSpaceRelease(cs);
        if (!img) return NULL;

        if (cropW > 0 && cropH > 0) {
            CGImageRef cropped = CGImageCreateWithImageInRect(img, CGRectMake(cropX, cropY, cropW, cropH));
            CGImageRelease(img);
            if (!cropped) return NULL;
            img = cropped;
        }

        NSData *png = allowImageIOFallback ? PNGData(img) : FastPNGData(img);
        CGImageRelease(img);
        if (png.length == 0) return NULL;
        void *copy = malloc(png.length);
        if (!copy) return NULL;
        memcpy(copy, png.bytes, png.length);
        if (outLen) *outLen = png.length;
        return copy;
    }
}

static CGImageRef CreateBenchmarkCGImage(int pattern, size_t w, size_t h) {
    BOOL premul = (pattern == 3 || pattern == 4);
    BOOL displayP3 = (pattern == 1 || pattern == 3 || pattern == 4);
    CGColorSpaceRef cs = CGColorSpaceCreateWithName(displayP3 ? kCGColorSpaceDisplayP3 : kCGColorSpaceSRGB);
    CGBitmapInfo info = (premul ? kCGImageAlphaPremultipliedFirst : kCGImageAlphaNoneSkipFirst) | kCGBitmapByteOrder32Little;
    CGContextRef ctx = CGBitmapContextCreate(NULL, w, h, 8, w * 4, cs, info);
    CGColorSpaceRelease(cs);
    if (!ctx) return NULL;
    uint8_t *buf = (uint8_t *)CGBitmapContextGetData(ctx);
    uint64_t rng = 0x9E3779B97F4A7C15ULL ^ ((uint64_t)w << 16) ^ (uint64_t)h ^ ((uint64_t)pattern << 48);

    for (size_t y = 0; y < h; y++) {
        uint8_t *row = buf + y * w * 4;
        if (pattern == 0 || pattern == 3) {
            // Synthetic UI-like desktop: solid panels, subtle header gradient, thin text-like bands.
            uint8_t bg = (y < 64) ? (uint8_t)(240 - y / 4) : 246;
            for (size_t x = 0; x < w; x++) {
                uint8_t r = bg, g = bg, b = (uint8_t)(bg + 2), a = 255;
                if (x >= w / 8 && x < w * 7 / 8 && y >= h / 8 && y < h * 7 / 8) {
                    r = 255; g = 255; b = 255;
                    if (((y % 28) >= 10 && (y % 28) <= 13) && ((x % 17) < 11)) {
                        r = 34; g = 38; b = 46;
                    }
                }
                if (premul) {
                    if (x < 32 || y < 32 || x >= w - 32 || y >= h - 32) {
                        a = (uint8_t)(((x + y) & 0x7F) + 64);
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
        } else if (pattern == 1) {
            // Nontrivial photo-like: smooth multi-frequency gradients + fine texture.
            for (size_t x = 0; x < w; x++) {
                uint32_t hval = (uint32_t)((x * 2654435761u) ^ (y * 2246822519u));
                uint8_t grain = (uint8_t)((hval >> 24) & 0x0F);
                uint8_t r = (uint8_t)(((x * 255) / w + grain) & 0xFF);
                uint8_t g = (uint8_t)(((y * 255) / h + ((x ^ y) & 0x1F)) & 0xFF);
                uint8_t b = (uint8_t)((((x + y) * 127) / (w + h) + grain * 3) & 0xFF);
                row[x * 4 + 0] = b;
                row[x * 4 + 1] = g;
                row[x * 4 + 2] = r;
                row[x * 4 + 3] = 255;
            }
        } else {
            // High-entropy deterministic PRNG noise (xorshift64*).
            for (size_t x = 0; x < w; x++) {
                rng ^= rng >> 12;
                rng ^= rng << 25;
                rng ^= rng >> 27;
                uint64_t v = rng * 2685821657736338717ULL;
                uint8_t b = (uint8_t)(v & 0xFF);
                uint8_t g = (uint8_t)((v >> 8) & 0xFF);
                uint8_t r = (uint8_t)((v >> 16) & 0xFF);
                if (premul) {
                    uint8_t a = (uint8_t)((v >> 24) & 0xFF);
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
    }
    CGImageRef img = CGBitmapContextCreateImage(ctx);
    CGContextRelease(ctx);
    return img;
}

static void ReadProcessMemoryMetrics(uint64_t *physNow, uint64_t *physPeak) {
    struct rusage_info_v4 ri;
    memset(&ri, 0, sizeof(ri));
    if (proc_pid_rusage(getpid(), RUSAGE_INFO_V4, (rusage_info_t *)&ri) == 0) {
        if (physNow) *physNow = ri.ri_phys_footprint;
        if (physPeak) *physPeak = ri.ri_lifetime_max_phys_footprint;
    }
}

bool SNPBenchmarkPNGEncode(int pattern, int width, int height, int iterations, bool withMarkupRect, SNPPNGBenchmarkResult *out) {
    if (!out || width <= 0 || height <= 0 || iterations <= 0) return false;
    memset(out, 0, sizeof(*out));
    out->minIterNanos = UINT64_MAX;
    NSData *sampleForVerify = nil;
    @autoreleasepool {
        CGImageRef img = CreateBenchmarkCGImage(pattern, (size_t)width, (size_t)height);
        if (!img) return false;
        NSArray<SNPMarkupOutline *> *outlines = nil;
        if (withMarkupRect) {
            SNPMarkupOutline *rect = [[SNPMarkupOutline alloc]
                initWithBounds:CGRectMake(0.15, 0.15, 0.5, 0.5)
                   strokeWidth:4.0 / (CGFloat)MIN(width, height)
                           rgb:0xeb3741
                         shape:SNPMarkupShapeRectangle];
            outlines = @[rect];
        }

        ReadProcessMemoryMetrics(&out->prePhysBytes, NULL);

        size_t lastLen = 0;
        for (int i = 0; i < iterations; i++) {
            @autoreleasepool {
                uint64_t t0 = clock_gettime_nsec_np(CLOCK_UPTIME_RAW);
                CGImageRef target = img;
                if (withMarkupRect) {
                    target = CopyImageWithMarkupAndRedactions(img, outlines, nil, nil, 1.0);
                    if (!target) {
                        CGImageRelease(img);
                        return false;
                    }
                }
                NSData *png = FastPNGData(target);
                if (withMarkupRect) {
                    CGImageRelease(target);
                }
                uint64_t t1 = clock_gettime_nsec_np(CLOCK_UPTIME_RAW);
                if (!png || png.length == 0) {
                    CGImageRelease(img);
                    return false;
                }
                uint64_t dt = t1 - t0;
                out->totalNanos += dt;
                if (dt < out->minIterNanos) out->minIterNanos = dt;
                if (dt > out->maxIterNanos) out->maxIterNanos = dt;
                lastLen = png.length;
            }
        }
        CGImageRelease(img);
        out->pngBytes = lastLen;
    }

    // Record memory metrics BEFORE running ImageIO verification so verification
    // allocations do not pollute the encode-only footprint numbers.
    ReadProcessMemoryMetrics(&out->postPhysBytes, &out->peakPhysBytes);
    malloc_statistics_t mstats;
    memset(&mstats, 0, sizeof(mstats));
    malloc_zone_statistics(NULL, &mstats);
    out->mallocMaxInUseBytes = mstats.max_size_in_use;
    out->mallocAllocatedAfterBytes = mstats.size_allocated;
    out->mallocInUseAfterBytes = mstats.size_in_use;

    // Verify correctness on a separate fresh encode after metrics are recorded.
    @autoreleasepool {
        CGImageRef img = CreateBenchmarkCGImage(pattern, (size_t)width, (size_t)height);
        if (img) {
            CGImageRef target = img;
            if (withMarkupRect) {
                SNPMarkupOutline *rect = [[SNPMarkupOutline alloc]
                    initWithBounds:CGRectMake(0.15, 0.15, 0.5, 0.5)
                       strokeWidth:4.0 / (CGFloat)MIN(width, height)
                               rgb:0xeb3741
                             shape:SNPMarkupShapeRectangle];
                target = CopyImageWithMarkupAndRedactions(img, @[rect], nil, nil, 1.0);
            }
            if (target) {
                sampleForVerify = FastPNGData(target);
                if (withMarkupRect) CGImageRelease(target);
            }
            CGImageRelease(img);
        }
        if (sampleForVerify.length > 0) {
            out->verified = SNPVerifyImageIODecodesPNG(sampleForVerify.bytes, sampleForVerify.length, width, height) != 0;
        }
    }
    return true;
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
                          NSArray<SNPMarkupTextAnnotation *> *textAnnotations,
                          CGFloat imageShortSide,
                          CGDirectDisplayID displayID) {
    NSInteger clipboardChangeCount = NSPasteboard.generalPasteboard.changeCount;
    CGImageRetain(image);
    dispatch_queue_t queue = dispatch_get_global_queue(QOS_CLASS_USER_INTERACTIVE, 0);
    dispatch_async(queue, ^{
        @autoreleasepool {
            CGImageRef output = image;
            if (outlines.count || redactions.count || textAnnotations.count) {
                output = CopyImageWithMarkupAndRedactions(image, outlines, redactions, textAnnotations, imageShortSide);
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
                @autoreleasepool {
                    thumbnail = ThumbnailRGBA(output, &thumbW, &thumbH);
                }
            });
            NSData *png = PNGData(output);
            dispatch_group_wait(group, DISPATCH_TIME_FOREVER);
            size_t width = CGImageGetWidth(output);
            size_t height = CGImageGetHeight(output);
            CGImageRelease(output);
            ReturnCapture(png, png ? thumbnail : nil, thumbW, thumbH,
                          width, height, displayID, clipboardChangeCount,
                          png ? nil : SNPLocalized(@"Couldn’t create a PNG screenshot."));
        }
    });
}

static void TranslateSelectionImage(NSTimeInterval started, CGImageRef image, CGDirectDisplayID displayID, CGRect anchorRect,
                                    NSArray<SNPMarkupOutline *> *outlines, NSArray<SNPRedactionMark *> *redactions,
                                    NSArray<SNPMarkupTextAnnotation *> *textAnnotations, CGFloat imageShortSide) {
    CGImageRef sourceImage = image;
    CGImageRetain(sourceImage);
    BOOL needsFlatten = (outlines.count > 0 || redactions.count > 0 || textAnnotations.count > 0);
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INTERACTIVE, 0), ^{
        CGImageRef targetImage = sourceImage;
        if (needsFlatten) {
            targetImage = CopyImageWithMarkupAndRedactions(sourceImage, outlines, redactions, textAnnotations, imageShortSide);
            CGImageRelease(sourceImage);
        }
        size_t pngLen = 0;
        void *pngBytes = targetImage ? SNPCopyCloudRedactionPNG((uintptr_t)targetImage, &pngLen) : NULL;
        if (targetImage) CGImageRelease(targetImage);
        dispatch_async(dispatch_get_main_queue(), ^{
            if (!pngBytes || pngLen == 0) {
                if (pngBytes) free(pngBytes);
                ReturnCapture(nil, nil, 0, 0, 0, 0, displayID, 0,
                              SNPLocalized(@"Couldn’t create a PNG screenshot."));
                return;
            }
            capturing = NO;
            SNPSelectionCompletedForTranslation(pngBytes, (int)pngLen, displayID,
                                                anchorRect.origin.x, anchorRect.origin.y,
                                                anchorRect.size.width, anchorRect.size.height, NSProcessInfo.processInfo.systemUptime - started);
            free(pngBytes);
        });
    });
}

static SNPMarkupCapture *BeginMarkupCapture(NSScreen *screen, CGRect selectionFrame,
                                            SNPWindowSnapshot *keptWindow, BOOL canMove) {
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
    // Hand the frozen displays to the region editor before discarding selection state.
    NSMutableDictionary<NSNumber *, id> *frozenPanelImages = canMove ? [NSMutableDictionary dictionary] : nil;
    if (canMove) {
        for (NSNumber *displayID in panels) {
            id image = selectionSnapshot.displays[displayID];
            if (image) frozenPanelImages[@(panels[displayID].windowNumber)] = image;
        }
    }
    ResetSelectionStateKeepingWindow(keptWindow);

    NSMutableArray<NSPanel *> *otherPanels = [NSMutableArray array];
    NSMutableArray<SNPSelectionView *> *selectionViews = [NSMutableArray array];
    for (SNPSelectionPanel *candidate in panels.allValues) {
        [selectionViews addObject:(SNPSelectionView *)candidate.contentView];
        if (candidate != panel) [otherPanels addObject:candidate];
    }
    // Swap the contents of the visible panels synchronously. The capture source is supplied separately.
    if (!SNPShowMarkupEditor(panel, otherPanels, selectionFrame, frozenPanelImages, ^(SNPMarkupAction action,
                                                                   CGImageRef image,
                                                                   NSArray<SNPMarkupOutline *> *outlines,
                                                                   NSArray<SNPRedactionMark *> *redactions,
                                                                   NSArray<SNPMarkupTextAnnotation *> *textAnnotations,
                                                                   CGFloat imageShortSide, CGRect displayRegion) {
        if (activeMarkupCapture != capture) return;
        activeMarkupCapture = nil;
        if (action == SNPMarkupActionScroll && image && canMove) {
            CGSize pixels = CGSizeMake(CGImageGetWidth(image), CGImageGetHeight(image));
            SNPBeginScrollCapture(screen, displayRegion, pixels, ^(CGImageRef result, BOOL annotate, NSError *error) {
                if (result && annotate) {
                    BOOL opened = SNPShowScrollMarkupEditor(screen, result, displayRegion, ^(SNPMarkupAction scrollAction,
                                                                                             CGImageRef finalImage,
                                                                                             NSArray<SNPMarkupOutline *> *finalOutlines,
                                                                                             NSArray<SNPRedactionMark *> *finalRedactions,
                                                                                             NSArray<SNPMarkupTextAnnotation *> *finalTexts,
                                                                                             CGFloat finalShortSide,
                                                                                             CGRect finalRegion) {
                        (void)finalRegion;
                        if (scrollAction == SNPMarkupActionCopyImage && finalImage) {
                            EncodeCapture(finalImage, finalOutlines, finalRedactions, finalTexts, finalShortSide, capture.displayID);
                        } else if (scrollAction == SNPMarkupActionRecognizeText && finalImage) {
                            if (finalOutlines.count > 0 || finalRedactions.count > 0 || finalTexts.count > 0) {
                                CGImageRef sourceImage = CGImageRetain(finalImage);
                                dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INTERACTIVE, 0), ^{
                                    CGImageRef flattened = CopyImageWithMarkupAndRedactions(sourceImage, finalOutlines, finalRedactions, finalTexts, finalShortSide);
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
                                id snapshot = (__bridge id)finalImage;
                                dispatch_async(dispatch_get_main_queue(), ^{
                                    capturing = NO;
                                    SNPSelectionCompletedForText();
                                    SNPShowScreenshotTextWindow((__bridge CGImageRef)snapshot, screen);
                                });
                            }
                        } else {
                            capturing = NO;
                            SNPSelectionCancelled();
                        }
                    });
                    if (!opened) {
                        capturing = NO;
                        SNPSelectionCancelled();
                    }
                } else if (result) {
                    EncodeCapture(result, @[], @[], @[], 0, capture.displayID);
                } else if (error) {
                    ReturnCapture(nil, nil, 0, 0, 0, 0, capture.displayID, 0, error.localizedDescription);
                } else {
                    capturing = NO;
                    SNPSelectionCancelled();
                }
            });
        } else if (action == SNPMarkupActionRecognizeText && image) {
            if (outlines.count > 0 || redactions.count > 0 || textAnnotations.count > 0) {
                CGImageRef sourceImage = image;
                CGImageRetain(sourceImage);
                dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INTERACTIVE, 0), ^{
                    CGImageRef flattened = CopyImageWithMarkupAndRedactions(sourceImage, outlines, redactions, textAnnotations, imageShortSide);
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
                id snapshot = (__bridge id)image;
                // AppKit is still handling the mouse event on the selection panel.
                // Let it finish moving focus before presenting the text window.
                dispatch_async(dispatch_get_main_queue(), ^{
                    capturing = NO;
                    SNPSelectionCompletedForText();
                    SNPShowScreenshotTextWindow((__bridge CGImageRef)snapshot, screen);
                });
            }
        } else if (action == SNPMarkupActionTranslateText && image) {
            CGRect screenFrame = screen ? screen.frame : selectionFrame;
            CGRect anchorRect = !CGRectIsEmpty(displayRegion)
                ? CGRectMake(CGRectGetMinX(screenFrame) + CGRectGetMinX(displayRegion),
                             CGRectGetMaxY(screenFrame) - CGRectGetMaxY(displayRegion),
                             CGRectGetWidth(displayRegion),
                             CGRectGetHeight(displayRegion))
                : selectionFrame;
            TranslateSelectionImage(NSProcessInfo.processInfo.systemUptime, image, capture.displayID, anchorRect, outlines, redactions, textAnnotations, imageShortSide);
        } else if (action == SNPMarkupActionCopyImage && image) {
            EncodeCapture(image, outlines, redactions, textAnnotations, imageShortSide, capture.displayID);
        } else if (capture.error) {
            [keptWindow cancel];
            ReturnCapture(nil, nil, 0, 0, 0, 0, capture.displayID, 0, capture.error);
        } else {
            [keptWindow cancel];
            capturing = NO;
            SNPSelectionCancelled();
        }
    })) {
        [keptWindow cancel];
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

static void CaptureVenturaDisplay(CGDirectDisplayID displayID, NSArray<NSDictionary *> *windows,
                                  BOOL preserveMenus, CGWindowID visibleSettings, NSSet<NSNumber *> *visiblePins,
                                  SNPSelectionSnapshot *snapshot,
                                  void (^completion)(CGImageRef, NSError *)) {
    __weak SNPSelectionSnapshot *pending = snapshot;
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INTERACTIVE, 0), ^{
        SNPSelectionSnapshot *current = pending;
        if (!current || current.isCancelled) {
            completion(NULL, nil);
            return;
        }
        CGRect bounds = CGDisplayBounds(displayID);
        if (!CGDisplayIsOnline(displayID) || CGRectIsEmpty(bounds)) {
            completion(NULL, DisplayCaptureError(SNPLocalized(@"The selected display disconnected.")));
            return;
        }

        // Quartz expects raw window IDs, in front-to-back order.
        CFMutableArrayRef windowIDs = CFArrayCreateMutable(kCFAllocatorDefault, 0, NULL);
        pid_t pid = getpid();
        for (NSDictionary *window in windows) {
            CGWindowID windowID = [window[(id)kCGWindowNumber] unsignedIntValue];
            if (windowID == kCGNullWindowID) continue;
            if (!preserveMenus && [window[(id)kCGWindowOwnerPID] intValue] == pid && windowID != visibleSettings && ![visiblePins containsObject:@(windowID)]) continue;
            CFArrayAppendValue(windowIDs, (const void *)(uintptr_t)windowID);
        }
        CGImageRef image = CreateVenturaCapture(bounds, windowIDs, kCGWindowImageBestResolution);
        CFRelease(windowIDs);
        completion(image, nil);
        if (image) CGImageRelease(image);
    });
}

static void CaptureVenturaWindow(CGWindowID windowID, SNPWindowSnapshot *snapshot) {
    SNPWindowSnapshotCompletion complete = [snapshot beginRequest];
    __weak SNPWindowSnapshot *pending = snapshot;
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INTERACTIVE, 0), ^{
        SNPWindowSnapshot *current = pending;
        if (!current || current.isCancelled) {
            complete(NULL, nil);
            return;
        }
        const void *window = (const void *)(uintptr_t)windowID;
        CFArrayRef windowIDs = CFArrayCreate(kCFAllocatorDefault, &window, 1, NULL);
        CGImageRef image = CreateVenturaCapture(CGRectNull, windowIDs,
            kCGWindowImageBoundsIgnoreFraming | kCGWindowImageBestResolution);
        CFRelease(windowIDs);
        // Quartz can return a 1 px placeholder if the window closed during capture.
        BOOL valid = image && CGImageGetWidth(image) > 1 && CGImageGetHeight(image) > 1;
        complete(valid ? image : NULL, valid ? nil : SNPLocalized(@"The selected window closed or couldn’t be captured."));
        if (image) CGImageRelease(image);
    });
}

static void CaptureFilteredDisplay(CGDirectDisplayID displayID, SCShareableContent *content, BOOL preserveMenus,
                                   CGWindowID visibleSettings, NSSet<NSNumber *> *visiblePins,
                                   void (^completion)(CGImageRef, NSError *)) API_AVAILABLE(macos(14.0));

static void CaptureFilteredDisplay(CGDirectDisplayID displayID, SCShareableContent *content, BOOL preserveMenus,
                                   CGWindowID visibleSettings, NSSet<NSNumber *> *visiblePins,
                                   void (^completion)(CGImageRef, NSError *)) {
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
    NSMutableArray<SCWindow *> *exceptions = [NSMutableArray array];
    if (!preserveMenus) {
        pid_t pid = getpid();
        for (SCRunningApplication *app in content.applications) {
            if (app.processID == pid) [excluded addObject:app];
        }
        // Keep SnipTick's overlays out, while preserving a visible Settings window.
        for (SCWindow *window in content.windows) {
            if ((window.windowID == visibleSettings || [visiblePins containsObject:@(window.windowID)]) && window.owningApplication.processID == pid && window.isOnScreen) {
                [exceptions addObject:window];
            }
        }
    }
    SCContentFilter *filter = [[SCContentFilter alloc] initWithDisplay:display
                                                 excludingApplications:excluded exceptingWindows:exceptions];
    if (@available(macOS 14.2, *)) filter.includeMenuBar = YES;
    CGFloat scale = filter.pointPixelScale;
    CGRect bounds = CGDisplayBounds(displayID);
    long width = lround(CGRectGetWidth(bounds) * scale);
    long height = lround(CGRectGetHeight(bounds) * scale);
    if (width <= 0 || height <= 0) {
        completion(NULL, DisplayCaptureError(SNPLocalized(@"Couldn’t read the display’s pixel scale.")));
        return;
    }

#if __MAC_OS_X_VERSION_MAX_ALLOWED >= 260000
    if (@available(macOS 26.0, *)) {
        // The stream screenshot omits native window framing on current macOS.
        SCScreenshotConfiguration *config = [[SCScreenshotConfiguration alloc] init];
        config.width = width;
        config.height = height;
        config.showsCursor = NO;
        config.ignoreShadows = NO;
        [SCScreenshotManager captureScreenshotWithFilter:filter configuration:config
            completionHandler:^(SCScreenshotOutput *output, NSError *error) {
                completion(output.sdrImage, error);
            }];
        return;
    }
#endif

    SCStreamConfiguration *config = [[SCStreamConfiguration alloc] init];
    config.width = (size_t)width;
    config.height = (size_t)height;
    config.showsCursor = NO;
    config.colorSpaceName = kCGColorSpaceSRGB;
    [SCScreenshotManager captureImageWithFilter:filter configuration:config completionHandler:completion];
}

static void CaptureIndependentWindow(SCWindow *window, SNPWindowSnapshot *snapshot) API_AVAILABLE(macos(14.0));

static void CaptureIndependentWindow(SCWindow *window, SNPWindowSnapshot *snapshot) {
    if (!window) {
        snapshot.error = SNPLocalized(@"The selected window closed or couldn’t be captured.");
        return;
    }

    SCContentFilter *filter = [[SCContentFilter alloc] initWithDesktopIndependentWindow:window];
    CGSize size = filter.contentRect.size;
    CGFloat scale = filter.pointPixelScale;
    if (size.width <= 0 || size.height <= 0 || scale <= 0) {
        snapshot.error = SNPLocalized(@"Couldn’t read the selected window’s pixel dimensions.");
        return;
    }
    SCStreamConfiguration *config = [[SCStreamConfiguration alloc] init];
    config.width = (size_t)ceil(size.width * scale);
    config.height = (size_t)ceil(size.height * scale);
    config.showsCursor = NO;
    config.ignoreShadowsSingleWindow = YES;
    config.ignoreGlobalClipSingleWindow = YES;
    config.colorSpaceName = kCGColorSpaceSRGB;
    SNPWindowSnapshotCompletion complete = [snapshot beginRequest];
    [SCScreenshotManager captureImageWithFilter:filter configuration:config
        completionHandler:^(CGImageRef image, NSError *error) {
            complete(image, error.localizedDescription);
        }];
}

typedef void (^SNPDisplaySnapshotCompletion)(NSNumber *, CGImageRef, NSError *);

extern NSSet<NSNumber *> *SNPVisiblePinNumbers(void);

static void RequestSelectionFrames(SNPSelectionSnapshot *snapshot, NSArray<NSNumber *> *displays,
                                   NSArray<NSDictionary *> *windows, BOOL preserveMenus,
                                   dispatch_group_t ready, SNPDisplaySnapshotCompletion completeDisplay) {
    CGWindowID visibleSettings = settingsWindowID;
    NSSet<NSNumber *> *visiblePins = SNPVisiblePinNumbers();
    if (@available(macOS 14.0, *)) {
        BOOL needsFilter = NO;
        if (@available(macOS 15.2, *)) {
            // Grab the composited desktop through the fast path when it already has the
            // desired windows. This also preserves transient UI such as menus and hover tips.
            if (!preserveMenus) {
                pid_t pid = getpid();
                for (NSDictionary *window in windows) {
                    if ([window[(id)kCGWindowOwnerPID] intValue] == pid &&
                        [window[(id)kCGWindowNumber] unsignedIntValue] != visibleSettings &&
                        ![visiblePins containsObject:window[(id)kCGWindowNumber]] &&
                        [window[(id)kCGWindowAlpha] doubleValue] > 0) {
                        needsFilter = YES;
                        break;
                    }
                }
            }
            if (!needsFilter) {
                for (NSNumber *display in displays) {
                    [SCScreenshotManager captureImageInRect:CGDisplayBounds(display.unsignedIntValue)
                        completionHandler:^(CGImageRef image, NSError *error) {
                            completeDisplay(display, image, error);
                        }];
                }
            }
        } else {
            needsFilter = YES;
        }

        // Share one system catalog across every filter. The selection can open as soon
        // as the displays are ready and all independent requests have been submitted.
        if (needsFilter || snapshot.windows.count) {
            dispatch_group_enter(ready);
            __weak SNPSelectionSnapshot *pending = snapshot;
            [SCShareableContent getShareableContentExcludingDesktopWindows:NO onScreenWindowsOnly:YES
                completionHandler:^(SCShareableContent *content, NSError *error) {
                    SNPSelectionSnapshot *current = pending;
                    BOOL obsolete = !current || current.isCancelled;
                    if (needsFilter) {
                        for (NSNumber *display in displays) {
                            if (obsolete || current.isCancelled) {
                                completeDisplay(display, NULL, nil);
                            } else if (error || !content) {
                                completeDisplay(display, NULL, error);
                            } else {
                                CaptureFilteredDisplay(display.unsignedIntValue, content, preserveMenus, visibleSettings, visiblePins,
                                    ^(CGImageRef image, NSError *captureError) {
                                        completeDisplay(display, image, captureError);
                                    });
                            }
                        }
                    }
                    if (!obsolete && !current.isCancelled && current.windows.count) {
                        if (error || !content) {
                            NSString *message = error.localizedDescription.length > 0
                                ? error.localizedDescription
                                : SNPLocalized(@"The selected window closed or couldn’t be captured.");
                            [current.windows enumerateKeysAndObjectsUsingBlock:
                                ^(NSNumber *windowID, SNPWindowSnapshot *target, BOOL *stop) {
                                    target.error = message;
                                }];
                        } else {
                            NSMutableDictionary<NSNumber *, SCWindow *> *candidates = [NSMutableDictionary dictionary];
                            for (SCWindow *window in content.windows) {
                                NSNumber *windowID = @(window.windowID);
                                if (current.windows[windowID]) candidates[windowID] = window;
                            }
                            [current.windows enumerateKeysAndObjectsUsingBlock:
                                ^(NSNumber *windowID, SNPWindowSnapshot *target, BOOL *stop) {
                                    if (current.isCancelled) {
                                        *stop = YES;
                                        return;
                                    }
                                    CaptureIndependentWindow(candidates[windowID], target);
                                }];
                        }
                    }
                    dispatch_group_leave(ready);
                }];
        }
        return;
    }

    for (NSNumber *display in displays) {
        CaptureVenturaDisplay(display.unsignedIntValue, windows, preserveMenus, visibleSettings, visiblePins, snapshot,
            ^(CGImageRef image, NSError *error) {
                completeDisplay(display, image, error);
            });
    }
    [snapshot.windows enumerateKeysAndObjectsUsingBlock:^(NSNumber *windowID, SNPWindowSnapshot *target, BOOL *stop) {
        CaptureVenturaWindow(windowID.unsignedIntValue, target);
    }];
}

static void FreezeSelection(SNPSelectionMode mode, NSArray<NSScreen *> *screens, NSArray<NSDictionary *> *windows,
                            NSArray<NSDictionary *> *menus, BOOL preserveMenus) {
    NSMutableArray<NSNumber *> *displays = [NSMutableArray arrayWithCapacity:screens.count];
    SNPBox *displayBoxes = screens.count ? malloc(sizeof(SNPBox) * screens.count) : NULL;
    size_t displayBoxCount = 0;
    for (NSScreen *screen in screens) {
        NSNumber *display = DisplayID(screen);
        SNPSelectionPanel *panel = display ? panels[display] : nil;
        if (!display || !panel) continue;
        [displays addObject:display];
        if (displayBoxes) {
            CGRect frame = panel.frame;
            displayBoxes[displayBoxCount++] = (SNPBox){
                .minX = CGRectGetMinX(frame),
                .minY = cachedDesktopTop - CGRectGetMaxY(frame),
                .maxX = CGRectGetMaxX(frame),
                .maxY = cachedDesktopTop - CGRectGetMinY(frame),
            };
        }
    }
    if (displays.count == 0) {
        free(displayBoxes);
        SNPSelectionCancelled();
        return;
    }

    SNPSelectionSnapshot *snapshot = [SNPSelectionSnapshot new];
    snapshot.catalog = BuildWindowCatalog(windows, menus, cachedDesktopTop, settingsWindowID);
    NSMutableDictionary<NSNumber *, SNPWindowSnapshot *> *targets = [NSMutableDictionary dictionary];
    const SNPWindowEntry *entries = snapshot.catalog ? snapshot.catalog->entries : NULL;
    size_t count = snapshot.catalog ? snapshot.catalog->count : 0;
    for (size_t i = 0; i < count; i++) {
        SNPWindowEntry entry = entries[i];
        if (!entry.isMenu && entry.windowID != kCGNullWindowID && !targets[@(entry.windowID)] &&
            WindowCatalogEntryIsReachable(entries, i, displayBoxes, displayBoxCount)) {
            targets[@(entry.windowID)] = [SNPWindowSnapshot new];
        }
    }
    free(displayBoxes);
    snapshot.windows = targets;
    snapshot.displays = [NSMutableDictionary dictionaryWithCapacity:displays.count];
    selectionSnapshot = snapshot;
    capturing = YES;

    dispatch_group_t ready = dispatch_group_create();
    for (NSUInteger i = 0; i < displays.count; i++) dispatch_group_enter(ready);
    __weak SNPSelectionSnapshot *pending = snapshot;
    RequestSelectionFrames(snapshot, displays, windows, preserveMenus, ready,
        ^(NSNumber *display, CGImageRef image, NSError *error) {
            SNPSelectionSnapshot *current = pending;
            if (current && !current.isCancelled) {
                @synchronized (current) {
                    if (image && !error) {
                        current.displays[display] = (__bridge id)image;
                    } else if (!current.displayError) {
                        current.displayError = error ?: DisplayCaptureError(SNPLocalized(@"Couldn’t freeze the screen."));
                    }
                }
            }
            dispatch_group_leave(ready);
        });

    dispatch_group_notify(ready, dispatch_get_global_queue(QOS_CLASS_USER_INTERACTIVE, 0), ^{
        CFRunLoopRef loop = CFRunLoopGetMain();
        NSArray *modes = @[NSDefaultRunLoopMode, NSEventTrackingRunLoopMode];
        CFRunLoopPerformBlock(loop, (__bridge CFArrayRef)modes, ^{
            SNPSelectionSnapshot *current = pending;
            if (!current || current.isCancelled || current != selectionSnapshot) return;
            if (current.displayError) {
                ResetSelectionState();
                ReturnCapture(nil, nil, 0, 0, 0, 0, displays.firstObject.unsignedIntValue,
                              0, current.displayError.localizedDescription);
                return;
            }

            void (^show)(void) = ^{
                if (current.isCancelled || current != selectionSnapshot) return;
                capturing = NO;
                ShowSelection(mode);
            };
            // Let AppKit finish menu or ordinary event tracking before the selection takes focus.
            if (trackedMenus.count > 0) {
                NSArray<NSMenu *> *openMenus = [trackedMenus copy];
                for (NSMenu *openMenu in openMenus.reverseObjectEnumerator) {
                    [openMenu cancelTrackingWithoutAnimation];
                }
                CFRunLoopPerformBlock(loop, kCFRunLoopDefaultMode, show);
                CFRunLoopWakeUp(loop);
            } else {
                CFRunLoopMode activeMode = CFRunLoopCopyCurrentMode(loop);
                BOOL inEventTracking = activeMode && CFEqual(activeMode, (__bridge CFRunLoopMode)NSEventTrackingRunLoopMode);
                if (activeMode) CFRelease(activeMode);
                if (inEventTracking) {
                    CFRunLoopPerformBlock(loop, kCFRunLoopDefaultMode, show);
                    CFRunLoopWakeUp(loop);
                } else {
                    show();
                }
            }
        });
        CFRunLoopWakeUp(loop);
    });
}

static BOOL CanDetachBitmapFormat(CGImageRef image, size_t *outBytesPerPixel) {
    CGColorSpaceRef space = CGImageGetColorSpace(image);
    if (!space || CGColorSpaceGetModel(space) != kCGColorSpaceModelRGB || !CGColorSpaceSupportsOutput(space)) {
        return NO;
    }
    if (CGImageGetDecode(image) != NULL) return NO;

    size_t bpc = CGImageGetBitsPerComponent(image);
    size_t bpp = CGImageGetBitsPerPixel(image);
    CGBitmapInfo info = CGImageGetBitmapInfo(image);
    CGImageAlphaInfo alpha = info & kCGBitmapAlphaInfoMask;
    CGBitmapInfo order = info & kCGBitmapByteOrderMask;
    BOOL isFloat = (info & kCGBitmapFloatComponents) != 0;

    if (bpc == 8 && bpp == 32 && !isFloat) {
        if (order == kCGBitmapByteOrder32Little) {
            if (alpha != kCGImageAlphaPremultipliedFirst && alpha != kCGImageAlphaNoneSkipFirst) return NO;
        } else if (order == kCGBitmapByteOrder32Big || order == kCGBitmapByteOrderDefault) {
            if (alpha != kCGImageAlphaPremultipliedFirst && alpha != kCGImageAlphaNoneSkipFirst &&
                alpha != kCGImageAlphaPremultipliedLast && alpha != kCGImageAlphaNoneSkipLast) return NO;
        } else {
            return NO;
        }
        *outBytesPerPixel = 4;
        return YES;
    }
    if (bpc == 16 && bpp == 64) {
        if (order != kCGBitmapByteOrder16Host && order != kCGBitmapByteOrderDefault) return NO;
        if (alpha != kCGImageAlphaPremultipliedLast && alpha != kCGImageAlphaNoneSkipLast) return NO;
        *outBytesPerPixel = 8;
        return YES;
    }
    return NO;
}

CGImageRef SNPCopyDetachedRegionImage(CGImageRef source, CGRect pixels) {
    CGImageRef cropped = CGImageCreateWithImageInRect(source, pixels);
    if (!cropped) return NULL;

    size_t srcW = CGImageGetWidth(source);
    size_t srcH = CGImageGetHeight(source);
    size_t width = CGImageGetWidth(cropped);
    size_t height = CGImageGetHeight(cropped);
    if (srcW == 0 || srcH == 0 || width == 0 || height == 0) return cropped;

    // Skip detaching large crops (>= 50% of full-screen area) to avoid duplicate near-full buffers.
    uint64_t srcPixels = (uint64_t)srcW * (uint64_t)srcH;
    uint64_t cropPixels = (uint64_t)width * (uint64_t)height;
    if (cropPixels >= (srcPixels + 1) / 2) return cropped;

    size_t bytesPerPixel = 0;
    if (!CanDetachBitmapFormat(cropped, &bytesPerPixel)) return cropped;

    size_t bpr = 0;
    size_t byteCount = 0;
    if (!SNPComputePackedBitmapLayout(width, height, bytesPerPixel, &bpr, &byteCount)) {
        return cropped;
    }

    SNPMappedBitmap bmp = {0};
    if (byteCount >= SNP_PNG_MMAP_THRESHOLD) {
        SNPAllocMappedBitmap(bpr, byteCount, 0, &bmp);
    }

    size_t bpc = CGImageGetBitsPerComponent(cropped);
    size_t bpp = CGImageGetBitsPerPixel(cropped);
    CGColorSpaceRef space = CGImageGetColorSpace(cropped);
    CGBitmapInfo bitmapInfo = CGImageGetBitmapInfo(cropped);
    CGContextRef context = CGBitmapContextCreate(bmp.pixels, width, height, bpc, bmp.rawMap ? bmp.bytesPerRow : 0, space, bitmapInfo);
    if (!context) {
        SNPFreeMappedBitmap(&bmp);
        return cropped;
    }

    CGContextSetBlendMode(context, kCGBlendModeCopy);
    CGContextSetInterpolationQuality(context, kCGInterpolationNone);
    CGContextDrawImage(context, CGRectMake(0, 0, (CGFloat)width, (CGFloat)height), cropped);

    CGImageRef detached = NULL;
    if (bmp.rawMap) {
        CGContextRelease(context);
        detached = SNPCreateImageFromMappedBitmap(&bmp, width, height, bpc, bpp, space, bitmapInfo,
                                                  CGImageGetShouldInterpolate(cropped),
                                                  CGImageGetRenderingIntent(cropped));
    } else {
        detached = CGBitmapContextCreateImage(context);
        CGContextRelease(context);
    }
    SNPFreeMappedBitmap(&bmp);
    if (!detached) return cropped;
    CGImageRelease(cropped);
    return detached;
}

static void FinishRegionSelection(NSScreen *screen, CGRect region, BOOL canMove) {
#ifdef SNP_ENABLE_TEST_SUPPORT
    if (snpTestFinishRegionSink) {
        BOOL translate = translateOnRelease;
        ResetSelectionState();
        snpTestFinishRegionSink(screen, region, canMove, translate);
        return;
    }
#endif
    id frozenImage = screen ? selectionSnapshot.displays[DisplayID(screen)] : nil;
    if (!frozenImage) {
        CancelSelection();
        return;
    }
    CGRect displayFrame = screen.frame;
    CGFloat screenWidth = CGRectGetWidth(displayFrame);
    CGFloat screenHeight = CGRectGetHeight(displayFrame);
    region = CGRectIntersection(region, CGRectMake(0, 0, screenWidth, screenHeight));
    if (CGRectIsEmpty(region) || region.size.width < 2 || region.size.height < 2) {
        CancelSelection();
        return;
    }
    CGImageRef source = (__bridge CGImageRef)frozenImage;
    CGFloat pixelWidth = CGImageGetWidth(source);
    CGFloat pixelHeight = CGImageGetHeight(source);
    CGAffineTransform toPixels = CGAffineTransformMakeScale(pixelWidth / screenWidth, pixelHeight / screenHeight);
    CGRect pixels = SNPSelectionPixelRectForRegion(region, displayFrame.size,
                                                   CGSizeMake(pixelWidth, pixelHeight),
                                                   screen.backingScaleFactor);
    // Show the same area that gets captured, including the pixels at fractional selection edges.
    region = CGRectApplyAffineTransform(pixels, CGAffineTransformInvert(toPixels));
    CGRect screenFrame = CGRectOffset(region, CGRectGetMinX(displayFrame), 0);
    screenFrame.origin.y = CGRectGetMaxY(displayFrame) - CGRectGetMaxY(region);
    if (translateOnRelease) {
        NSTimeInterval started = NSProcessInfo.processInfo.systemUptime;
        CGImageRef selection = SNPCopyDetachedRegionImage(source, pixels);
        if (!selection) {
            CancelSelection();
            return;
        }
        capturing = YES;
        FinishSelection();
        TranslateSelectionImage(started, selection, DisplayID(screen).unsignedIntValue, screenFrame, @[], @[], @[], 0);
        CGImageRelease(selection);
        return;
    }
    CGImageRetain(source);
    SNPMarkupCapture *capture = BeginMarkupCapture(screen, screenFrame, nil, canMove);
    if (!capture) {
        CGImageRelease(source);
        return;
    }
    CGImageRef selection = SNPCopyDetachedRegionImage(source, pixels);
    CGImageRelease(source);
    SupplyMarkupCapture(capture, selection, nil);
    if (selection) CGImageRelease(selection);
}

static void FinishWindowSelection(NSScreen *screen) {
    SNPWindowSnapshot *snapshot = selectionSnapshot.windows[@(highlightedWindow)];
    SNPMarkupCapture *capture = BeginMarkupCapture(screen, highlightedFrame, snapshot, NO);
    if (!capture) return;
    if (!snapshot) {
        SupplyMarkupCapture(capture, NULL, SNPLocalized(@"The selected window closed or couldn’t be captured."));
        return;
    }
    dispatch_group_notify(snapshot.pending, dispatch_get_main_queue(), ^{
        SupplyMarkupCapture(capture, (__bridge CGImageRef)snapshot.image, snapshot.error);
    });
}

static EventHotKeyRef shortcut;
static EventHandlerRef shortcutHandler;
static unsigned currentKey;
static unsigned currentModifiers;
static UInt32 currentShortcutID;
static id recordingMonitor;
static BOOL recordingColorKey, recordingPinKey, recordingTranslationKey;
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

static void RemoveMenuKeyHooks(void);
static void SuspendShortcutForMenu(void);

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
    if (shortcutSuspendedForMenu) {
        shortcutSuspendedForMenu = NO;
        RemoveMenuKeyHooks();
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

static EventHotKeyRef pinShortcut;
static UInt32 pinShortcutID;
static EventHotKeyRef translationShortcut;
static UInt32 translationShortcutID;
static OSStatus HandleShortcut(EventHandlerCallRef next, EventRef event, void *context) {
    EventHotKeyID keyID;
    if (GetEventParameter(event, kEventParamDirectObject, typeEventHotKeyID,
                          NULL, sizeof(keyID), NULL, &keyID) != noErr) return eventNotHandledErr;
    BOOL translation = keyID.signature == 'SnTr' && keyID.id == translationShortcutID && translationShortcut;
    if (translation || (keyID.signature == 'SnPn' && keyID.id == pinShortcutID && pinShortcut)) {
        if (recordingMonitor) {
            if (translation ? recordingTranslationKey : recordingPinKey) SNPShortcutRecordCancelled(); // Keep the existing binding.
            else SNPShortcutRecordConflict();
        } else if (!selecting && !capturing && !trackedMenus.count && !shortcutSuspendedForMenu) {
            if (translation) SNPTranslationShortcutPressed();
            else SNPTogglePins();
        }
        return noErr;
    }
    if (!shortcut || keyID.signature != 'SnTk' || keyID.id != currentShortcutID) return eventNotHandledErr;
    if (selecting || capturing) return noErr;
    if (recordingMonitor) {
        if (recordingColorKey || recordingPinKey || recordingTranslationKey) { SNPShortcutRecordConflict(); return noErr; }
        SNPStopRecording();
        SNPShortcutRecorded(currentKey, currentModifiers, false, NULL);
    } else {
        SNPShortcutPressed();
    }
    return noErr;
}

static int SetChordShortcut(unsigned key, unsigned modifiers, OSType signature, EventHotKeyRef *binding, UInt32 *generation) {
    if (!shortcutHandler && modifiers) {
        EventTypeSpec type = {kEventClassKeyboard, kEventHotKeyPressed};
        OSStatus status = InstallEventHandler(GetApplicationEventTarget(), HandleShortcut, 1, &type, NULL, &shortcutHandler);
        if (status != noErr) return status;
    }
    EventHotKeyRef replacement = NULL;
    if (modifiers) {
        EventHotKeyID ident = {signature, *generation + 1};
        OSStatus status = RegisterEventHotKey(key, modifiers, ident, GetApplicationEventTarget(), kEventHotKeyExclusive, &replacement);
        if (status != noErr) return status;
    }
    if (*binding && UnregisterEventHotKey(*binding) != noErr) {
        if (replacement) UnregisterEventHotKey(replacement);
        return paramErr;
    }
    *binding = replacement;
    (*generation)++;
    return noErr;
}

int SNPSetPinShortcut(unsigned key, unsigned modifiers) {
    return SetChordShortcut(key, modifiers, 'SnPn', &pinShortcut, &pinShortcutID);
}

int SNPSetTranslationShortcut(unsigned key, unsigned modifiers) {
    return SetChordShortcut(key, modifiers, 'SnTr', &translationShortcut, &translationShortcutID);
}

int SNPRegisterShortcut(unsigned key, unsigned modifiers, bool doubleTap) {
    if (doubleTap) return RegisterModifierShortcut(modifiers);
    if ((shortcut || shortcutSuspendedForMenu) && currentKey == key && currentModifiers == modifiers) return noErr;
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
    if (shortcutSuspendedForMenu) {
        shortcutSuspendedForMenu = NO;
        RemoveMenuKeyHooks();
    }
    if (trackedMenus.count > 0) {
        SuspendShortcutForMenu();
    }
    return noErr;
}

static BOOL MatchesMenuShortcut(NSEvent *event) {
    return shortcutSuspendedForMenu && trackedMenus.count > 0 && !modifierShortcutHandler &&
           event.type == NSEventTypeKeyDown &&
           event.keyCode == currentKey && ShortcutModifiers(event) == currentModifiers;
}

static void CaptureFromMenuShortcut(NSEvent *event) {
    if (event.isARepeat || selecting || capturing) return;

    SNPShortcutPressed();
}

static void RemoveMenuKeyHooks(void) {
    if (menuKeyObserverInstalled && menuKeyObserver) {
        CFRunLoopRemoveObserver(CFRunLoopGetMain(), menuKeyObserver,
                                (__bridge CFRunLoopMode)NSEventTrackingRunLoopMode);
        menuKeyObserverInstalled = NO;
    }
    if (menuKeyMonitor) {
        [NSEvent removeMonitor:menuKeyMonitor];
        menuKeyMonitor = nil;
    }
}

static void SuspendShortcutForMenu(void) {
    // A registered Carbon hotkey intercepts the key press while AppKit tracks a menu.
    // Suspend it so the menu's run loop receives the original key event.
    if (shortcutSuspendedForMenu || !shortcut || modifierShortcutHandler || !menuKeyObserver) return;
    if (UnregisterEventHotKey(shortcut) != noErr) return;
    shortcut = NULL;
    shortcutSuspendedForMenu = YES;
    CFRunLoopAddObserver(CFRunLoopGetMain(), menuKeyObserver,
                         (__bridge CFRunLoopMode)NSEventTrackingRunLoopMode);
    menuKeyObserverInstalled = YES;
    menuKeyMonitor = [NSEvent addLocalMonitorForEventsMatchingMask:NSEventMaskKeyDown
                                                         handler:^NSEvent *(NSEvent *event) {
        if (!MatchesMenuShortcut(event)) return event;
        CaptureFromMenuShortcut(event);
        return nil;
    }];
}

static void ObserveMenuShortcuts(void) {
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
        NSMenu *menu = [note.object isKindOfClass:NSMenu.class] ? (NSMenu *)note.object : nil;
        if (!menu) return;
        if (!trackedMenus) trackedMenus = [NSMutableArray array];
        [trackedMenus addObject:menu];
        SuspendShortcutForMenu();
    }];
    [center addObserverForName:NSMenuDidEndTrackingNotification object:nil queue:nil
                    usingBlock:^(NSNotification *note) {
        NSMenu *menu = [note.object isKindOfClass:NSMenu.class] ? (NSMenu *)note.object : nil;
        if (!menu) return;
        NSUInteger index = [trackedMenus indexOfObjectWithOptions:NSEnumerationReverse
                                                      passingTest:^BOOL(NSMenu *candidate, NSUInteger idx, BOOL *stop) {
            return candidate == menu;
        }];
        if (index == NSNotFound) return;
        [trackedMenus removeObjectAtIndex:index];
        if (trackedMenus.count > 0) return;

        RemoveMenuKeyHooks();
        if (!shortcutSuspendedForMenu) return;
        shortcutSuspendedForMenu = NO;
        if (modifierShortcutHandler) return;
        OSStatus status = SNPRegisterShortcut(currentKey, currentModifiers, false);
        if (status != noErr) SNPShortcutRestoreFailed(status);
    }];
}

void SNPStopRecording(void) {
    if (!recordingMonitor) return;
    [NSEvent removeMonitor:recordingMonitor];
    recordingMonitor = nil;
    recordingColorKey = recordingPinKey = recordingTranslationKey = NO;
    globalModifierTap = (ModifierTapState){0};
}

void SNPRecordShortcut(uintptr_t handle, bool colorOnly, bool chordsOnly, bool translation) {
    SNPStopRecording();
    recordingColorKey = colorOnly;
    recordingPinKey = chordsOnly && !translation;
    recordingTranslationKey = translation;
    globalModifierTap = (ModifierTapState){0};
    NSWindow *window = (__bridge NSWindow *)(void *)handle;
    __block ModifierTapState modifierTap = {0};
    NSEventMask mask = NSEventMaskKeyDown | NSEventMaskKeyUp | NSEventMaskFlagsChanged |
                       NSEventMaskLeftMouseDown | NSEventMaskRightMouseDown | NSEventMaskOtherMouseDown |
                       NSEventMaskScrollWheel;
    recordingMonitor = [NSEvent addLocalMonitorForEventsMatchingMask:mask handler:^NSEvent *(NSEvent *event) {
        if (NSApp.keyWindow != window) return event;
        if (event.type == NSEventTypeFlagsChanged) {
            if (colorOnly) return event;
            if (chordsOnly) {
                SNPShortcutRecordingChanged(ShortcutModifiers(event), 0);
                return event;
            }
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

        if (colorOnly) {
            NSString *key = ColorKeyForEvent(event);
            if (!key) {
                SNPShortcutRecordInvalid();
                return nil;
            }
            SNPStopRecording();
            SNPShortcutRecorded(event.keyCode, 0, false, (char *)key.UTF8String);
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

static NSRect PreviewFrameForArea(CGRect area, int width, int height, SNPPreviewPosition position) {
    const CGFloat margin = 2;
    CGFloat x;
    if (position == SNPPreviewPositionBottomLeft || position == SNPPreviewPositionTopLeft) {
        x = MAX(CGRectGetMinX(area), MIN(CGRectGetMaxX(area) - width, CGRectGetMinX(area) + margin));
    } else {
        x = MAX(CGRectGetMinX(area), CGRectGetMaxX(area) - width - margin);
    }

    CGFloat y;
    if (position == SNPPreviewPositionTopLeft || position == SNPPreviewPositionTopRight) {
        y = MAX(CGRectGetMinY(area), CGRectGetMaxY(area) - height - margin);
    } else {
        y = MAX(CGRectGetMinY(area), MIN(CGRectGetMaxY(area) - height, CGRectGetMinY(area) + margin));
    }
    return NSMakeRect(x, y, width, height);
}

void SNPPlacePreview(uintptr_t handle, unsigned displayID, int width, int height, SNPPreviewPosition position) {
    NSWindow *window = (__bridge NSWindow *)(void *)handle;
    NSScreen *screen = PreviewScreen(displayID);
    if (!window || !screen) return;
    NSRect frame = PreviewFrameForArea(screen.visibleFrame, width, height, position);
    if (!CGRectEqualToRect(window.frame, frame)) [window setFrame:frame display:NO];
}

#ifdef SNP_ENABLE_TEST_SUPPORT
void SNPTestPreviewFrame(double areaX, double areaY, double areaW, double areaH,
                         int width, int height, SNPPreviewPosition position,
                         double *outX, double *outY, double *outW, double *outH) {
    NSRect frame = PreviewFrameForArea(CGRectMake(areaX, areaY, areaW, areaH), width, height, position);
    if (outX) *outX = frame.origin.x;
    if (outY) *outY = frame.origin.y;
    if (outW) *outW = frame.size.width;
    if (outH) *outH = frame.size.height;
}
#endif

unsigned SNPWindowDisplayID(uintptr_t handle) {
    NSWindow *window = (__bridge NSWindow *)(void *)handle;
    NSScreen *screen = window.screen ?: NSScreen.mainScreen ?: NSScreen.screens.firstObject;
    NSNumber *display = screen ? DisplayID(screen) : nil;
    return display ? display.unsignedIntValue : 0;
}

int SNPCurrentTimeZoneOffsetSeconds(char *nameBuf, size_t nameBufSize) {
    @autoreleasepool {
        NSTimeZone *tz = NSTimeZone.systemTimeZone;
        if (nameBuf && nameBufSize > 0) {
            const char *utf8 = tz.name.UTF8String;
            if (utf8) {
                strlcpy(nameBuf, utf8, nameBufSize);
            } else {
                nameBuf[0] = '\0';
            }
        }
        return (int)[tz secondsFromGMTForDate:[NSDate date]];
    }
}

static const CGFloat SNPLargePreviewMaxZoom = 8;
static const CGFloat SNPLargePreviewZoomStep = 1.25;
static const CGFloat SNPLargePreviewDragThreshold = 4;

// Both image viewers export the original, never the rendered crop. Keep the
// ordinary pan gesture when the zoomed image extends beyond the viewport.
static BOOL SNPShouldDragImage(BOOL enabled, BOOL canPan, NSEventModifierFlags flags) {
    return enabled && (!canPan || (flags & NSEventModifierFlagCommand));
}

@interface SNPViewerDrag : NSObject <NSDraggingSource>
@property (nonatomic, weak) NSWindow *overlay;
@end

static SNPViewerDrag *activeViewerDrag;
static BOOL SNPDraggingLargePreview(void) {
    return activeViewerDrag.overlay != nil;
}
@implementation SNPViewerDrag
- (NSDragOperation)draggingSession:(NSDraggingSession *)session
       sourceOperationMaskForDraggingContext:(NSDraggingContext)context {
    return NSDragOperationCopy;
}
- (BOOL)ignoreModifierKeysForDraggingSession:(NSDraggingSession *)session { return YES; }
- (void)draggingSession:(NSDraggingSession *)session willBeginAtPoint:(NSPoint)point {
    // A full-screen preview otherwise covers the application receiving the file.
    self.overlay.ignoresMouseEvents = YES;
    self.overlay.alphaValue = 0;
}
- (void)draggingSession:(NSDraggingSession *)session endedAtPoint:(NSPoint)point operation:(NSDragOperation)op {
    NSWindow *overlay = self.overlay;
    SNPFinishViewerDrag(op != NSDragOperationNone);
    activeViewerDrag = nil;
    if (overlay.isVisible) {
        overlay.ignoresMouseEvents = NO;
        if (op == NSDragOperationNone && overlay.isOnActiveSpace) {
            overlay.alphaValue = 1;
            [overlay makeKeyWindow];
        } else {
            SNPHideLargePreview();
        }
    }
}
@end

static NSPasteboardItem *SNPViewerPasteboardItem(NSURL *url) {
    NSData *png = [NSData dataWithContentsOfURL:url options:NSDataReadingMappedIfSafe error:nil];
    if (!png.length) return nil;
    NSPasteboardItem *data = [NSPasteboardItem new];
    [data setString:url.absoluteString forType:NSPasteboardTypeFileURL];
    [data setData:png forType:NSPasteboardTypePNG];
    return data;
}

static void SNPDragViewerImage(NSView *view, NSImage *image, NSEvent *event, BOOL recent) {
    if (activeViewerDrag || image.size.width <= 0 || image.size.height <= 0) return;
    char *path = SNPBeginViewerDrag(recent);
    if (!path) return;
    NSURL *url = [NSURL fileURLWithPath:[NSString stringWithUTF8String:path]];
    free(path);
    NSPasteboardItem *data = SNPViewerPasteboardItem(url);
    if (!data) {
        SNPFinishViewerDrag(0);
        return;
    }
    NSDraggingItem *item = [[NSDraggingItem alloc] initWithPasteboardWriter:data];
    CGFloat scale = MIN(1, 180 / MAX(image.size.width, image.size.height));
    NSSize size = NSMakeSize(image.size.width * scale, image.size.height * scale);
    NSPoint center = [view convertPoint:event.locationInWindow fromView:nil];
    [item setDraggingFrame:NSMakeRect(center.x-size.width/2, center.y-size.height/2, size.width, size.height)
                  contents:image];
    activeViewerDrag = [SNPViewerDrag new];
    if (!recent) activeViewerDrag.overlay = view.window;
    if (![view beginDraggingSessionWithItems:@[item] event:event source:activeViewerDrag]) {
        activeViewerDrag = nil;
        SNPFinishViewerDrag(0);
    }
}

#ifdef SNP_ENABLE_TEST_SUPPORT
bool SNPTestViewerFileDrag(const char *path, const void *bytes, size_t count) {
    @autoreleasepool {
        NSURL *url = [NSURL fileURLWithPath:[NSString stringWithUTF8String:path]];
        NSPasteboardItem *data = SNPViewerPasteboardItem(url);
        return [[data stringForType:NSPasteboardTypeFileURL] isEqualToString:url.absoluteString] &&
               [[data dataForType:NSPasteboardTypePNG] isEqualToData:[NSData dataWithBytes:bytes length:count]] &&
               SNPShouldDragImage(YES, NO, 0) && !SNPShouldDragImage(YES, YES, 0) &&
               SNPShouldDragImage(YES, YES, NSEventModifierFlagCommand) &&
               !SNPShouldDragImage(NO, NO, 0) && !SNPShouldDragImage(NO, YES, NSEventModifierFlagCommand);
    }
}
#endif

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
        if (self.pointerMoved && self.pressedImage &&
            SNPShouldDragImage(SNPImageDragEnabled(), [self.zoomClip canPan], event.modifierFlags)) {
            self.trackingPointer = NO;
            NSImageView *imageView = (NSImageView *)self.scrollView.documentView;
            SNPDragViewerImage(self.contentView, imageView.image, event, NO);
            return YES;
        }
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
    if (largePreviewPanel == self && activeViewerDrag.overlay != self) SNPHideLargePreview();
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

static BOOL SNPHideRecentLightboxInternal(void);

void SNPHideLargePreview(void) {
    BOOL closedAny = NO;
    SNPLargePreviewPanel *panel = largePreviewPanel;
    if (panel) {
        largePreviewPanel = nil;
        [panel orderOut:nil];
        closedAny = YES;
    }
    if (SNPHideRecentLightboxInternal()) {
        closedAny = YES;
    }
    if (closedAny) {
        SNPLargePreviewClosed();
    }
}

#pragma mark - Recent Captures Window-Local Lightbox

static const CGFloat SNPRecentLightboxHeaderHeight = 44;
static const CGFloat SNPRecentLightboxFooterHeight = 48;
static const CGFloat SNPRecentLightboxBarPadX = 14;
static const CGFloat SNPRecentLightboxStagePadX = 46;
static const CGFloat SNPRecentLightboxStagePadY = 16;

static NSColor *SNPSRGB(uint32_t hex, CGFloat alpha) {
    return [NSColor colorWithSRGBRed:((hex >> 16) & 0xFF) / 255.0
                               green:((hex >> 8) & 0xFF) / 255.0
                                blue:(hex & 0xFF) / 255.0
                               alpha:alpha];
}

typedef NS_ENUM(NSInteger, SNPLightboxIconKind) {
    SNPLightboxIconNone = 0,
    SNPLightboxIconPrev,
    SNPLightboxIconNext,
    SNPLightboxIconSave,
    SNPLightboxIconCopy,
    SNPLightboxIconCheck,
    SNPLightboxIconAlert,
};

static NSImage *SNPLightboxIconImage(SNPLightboxIconKind kind, CGFloat size) {
    if (kind == SNPLightboxIconNone) return nil;
    NSImage *img = [NSImage imageWithSize:NSMakeSize(size, size) flipped:YES drawingHandler:^BOOL(NSRect dstRect) {
        CGFloat s = size / 16.0;
        NSAffineTransform *tx = [NSAffineTransform transform];
        [tx scaleBy:s];
        [tx concat];

        [NSColor.whiteColor setStroke];
        [NSColor.whiteColor setFill];

        NSBezierPath *path = [NSBezierPath bezierPath];
        path.lineCapStyle = NSLineCapStyleRound;
        path.lineJoinStyle = NSLineJoinStyleRound;

        switch (kind) {
            case SNPLightboxIconPrev:
                path.lineWidth = 1.7;
                [path moveToPoint:NSMakePoint(9.8, 3.8)];
                [path lineToPoint:NSMakePoint(5.6, 8.0)];
                [path lineToPoint:NSMakePoint(9.8, 12.2)];
                [path stroke];
                break;
            case SNPLightboxIconNext:
                path.lineWidth = 1.7;
                [path moveToPoint:NSMakePoint(6.2, 3.8)];
                [path lineToPoint:NSMakePoint(10.4, 8.0)];
                [path lineToPoint:NSMakePoint(6.2, 12.2)];
                [path stroke];
                break;
            case SNPLightboxIconSave:
                path.lineWidth = 1.45;
                [path moveToPoint:NSMakePoint(8.0, 2.6)];
                [path lineToPoint:NSMakePoint(8.0, 10.0)];
                [path moveToPoint:NSMakePoint(5.3, 7.4)];
                [path lineToPoint:NSMakePoint(8.0, 10.1)];
                [path lineToPoint:NSMakePoint(10.7, 7.4)];
                [path moveToPoint:NSMakePoint(3.0, 12.6)];
                [path lineToPoint:NSMakePoint(13.0, 12.6)];
                [path stroke];
                break;
            case SNPLightboxIconCopy: {
                path.lineWidth = 1.45;
                NSBezierPath *front = [NSBezierPath bezierPathWithRoundedRect:NSMakeRect(5.5, 5.5, 7.5, 7.5)
                                                                      xRadius:1.6 yRadius:1.6];
                front.lineWidth = 1.45;
                [front stroke];

                NSBezierPath *back = [NSBezierPath bezierPath];
                back.lineCapStyle = NSLineCapStyleRound;
                back.lineJoinStyle = NSLineJoinStyleRound;
                back.lineWidth = 1.45;
                [back moveToPoint:NSMakePoint(10.5, 5.5)];
                [back lineToPoint:NSMakePoint(10.5, 4.2)];
                [back appendBezierPathWithArcFromPoint:NSMakePoint(10.5, 3.0) toPoint:NSMakePoint(9.3, 3.0) radius:1.2];
                [back lineToPoint:NSMakePoint(4.2, 3.0)];
                [back appendBezierPathWithArcFromPoint:NSMakePoint(3.0, 3.0) toPoint:NSMakePoint(3.0, 4.2) radius:1.2];
                [back lineToPoint:NSMakePoint(3.0, 9.3)];
                [back appendBezierPathWithArcFromPoint:NSMakePoint(3.0, 10.5) toPoint:NSMakePoint(4.2, 10.5) radius:1.2];
                [back lineToPoint:NSMakePoint(5.5, 10.5)];
                [back stroke];
                break;
            }
            case SNPLightboxIconCheck:
                path.lineWidth = 1.8;
                [path moveToPoint:NSMakePoint(3.5, 8.5)];
                [path lineToPoint:NSMakePoint(6.5, 11.5)];
                [path lineToPoint:NSMakePoint(12.8, 4.8)];
                [path stroke];
                break;
            case SNPLightboxIconAlert: {
                NSBezierPath *circle = [NSBezierPath bezierPathWithOvalInRect:NSMakeRect(2.25, 2.25, 11.5, 11.5)];
                circle.lineWidth = 1.5;
                [circle stroke];
                path.lineWidth = 1.6;
                [path moveToPoint:NSMakePoint(8.0, 5.2)];
                [path lineToPoint:NSMakePoint(8.0, 8.5)];
                [path stroke];
                [[NSBezierPath bezierPathWithOvalInRect:NSMakeRect(7.35, 10.45, 1.3, 1.3)] fill];
                break;
            }
            default:
                break;
        }
        return YES;
    }];
    img.template = YES;
    return img;
}

@interface SNPLightboxButton : NSButton
@property (nonatomic, strong) NSColor *fillColor;
@property (nonatomic, strong) NSColor *hoverFillColor;
@property (nonatomic, strong) NSColor *pressedFillColor;
@property (nonatomic, strong) NSColor *borderColor;
@property (nonatomic, strong) NSColor *hoverBorderColor;
@property (nonatomic, strong) NSColor *textColor;
@property (nonatomic, strong) NSColor *hoverTextColor;
@property (nonatomic, strong) NSFont *buttonFont;
@property (nonatomic, copy) NSString *labelText;
@property (nonatomic) CGFloat cornerRadius;
@property (nonatomic) CGFloat horizontalPadding;
@property (nonatomic) CGFloat disabledAlpha;
@property (nonatomic) BOOL hovered;
@property (nonatomic) BOOL pressed;
- (void)updateStyle;
- (CGFloat)preferredWidth;
@end

@implementation SNPLightboxButton
- (instancetype)initWithFrame:(NSRect)frameRect {
    self = [super initWithFrame:frameRect];
    if (!self) return nil;
    self.bordered = NO;
    self.bezelStyle = NSBezelStyleShadowlessSquare;
    if ([self.cell isKindOfClass:[NSButtonCell class]]) {
        NSButtonCell *cell = (NSButtonCell *)self.cell;
        cell.highlightsBy = NSNoCellMask;
        cell.showsStateBy = NSNoCellMask;
    }
    self.wantsLayer = YES;
    self.imagePosition = NSImageLeft;
    self.imageHugsTitle = YES;
    self.focusRingType = NSFocusRingTypeExterior;
    self.cornerRadius = 7;
    self.horizontalPadding = 9;
    self.disabledAlpha = 0.52;
    self.buttonFont = [NSFont systemFontOfSize:12 weight:NSFontWeightMedium];
    return self;
}

- (void)updateTrackingAreas {
    [super updateTrackingAreas];
    for (NSTrackingArea *area in self.trackingAreas) {
        [self removeTrackingArea:area];
    }
    NSTrackingAreaOptions opts = NSTrackingMouseEnteredAndExited |
                                 NSTrackingActiveInKeyWindow |
                                 NSTrackingInVisibleRect;
    [self addTrackingArea:[[NSTrackingArea alloc] initWithRect:self.bounds options:opts owner:self userInfo:nil]];
}

- (void)resetCursorRects {
    [super resetCursorRects];
    if (self.enabled) {
        [self addCursorRect:self.bounds cursor:NSCursor.pointingHandCursor];
    }
}

- (void)setEnabled:(BOOL)enabled {
    [super setEnabled:enabled];
    if (!enabled) {
        self.hovered = NO;
        self.pressed = NO;
    }
    [self updateStyle];
    [self.window invalidateCursorRectsForView:self];
}

- (void)mouseEntered:(NSEvent *)event {
    [super mouseEntered:event];
    if (self.enabled) {
        self.hovered = YES;
        [self updateStyle];
    }
}

- (void)mouseExited:(NSEvent *)event {
    [super mouseExited:event];
    self.hovered = NO;
    [self updateStyle];
}

- (void)mouseDown:(NSEvent *)event {
    if (!self.enabled) return;
    self.pressed = YES;
    [self updateStyle];
    [super mouseDown:event];
    self.pressed = NO;
    if (self.window) {
        NSPoint local = [self convertPoint:self.window.mouseLocationOutsideOfEventStream fromView:nil];
        self.hovered = NSPointInRect(local, self.bounds);
    } else {
        self.hovered = NO;
    }
    [self updateStyle];
}

- (void)updateStyle {
    NSColor *bg = self.fillColor ?: NSColor.clearColor;
    if (self.enabled) {
        if (self.pressed && self.pressedFillColor) {
            bg = self.pressedFillColor;
        } else if (self.hovered && self.hoverFillColor) {
            bg = self.hoverFillColor;
        }
    }
    NSColor *border = (self.enabled && self.hovered && self.hoverBorderColor) ? self.hoverBorderColor : self.borderColor;
    NSColor *fg = (self.enabled && self.hovered && self.hoverTextColor) ? self.hoverTextColor : (self.textColor ?: NSColor.whiteColor);

    self.layer.cornerRadius = self.cornerRadius;
    self.layer.backgroundColor = bg.CGColor;
    if (border && border.alphaComponent > 0) {
        self.layer.borderWidth = 1;
        self.layer.borderColor = border.CGColor;
    } else {
        self.layer.borderWidth = 0;
        self.layer.borderColor = nil;
    }
    self.alphaValue = self.enabled ? 1.0 : self.disabledAlpha;
    self.contentTintColor = fg;

    if (self.labelText.length > 0) {
        NSMutableParagraphStyle *para = [[NSMutableParagraphStyle alloc] init];
        para.alignment = NSTextAlignmentCenter;
        para.lineBreakMode = NSLineBreakByTruncatingTail;
        NSDictionary *attrs = @{
            NSFontAttributeName: self.buttonFont ?: [NSFont systemFontOfSize:12 weight:NSFontWeightMedium],
            NSForegroundColorAttributeName: fg,
            NSParagraphStyleAttributeName: para,
        };
        self.attributedTitle = [[NSAttributedString alloc] initWithString:self.labelText attributes:attrs];
        self.imagePosition = self.image ? NSImageLeft : NSNoImage;
    } else {
        self.title = @"";
        self.imagePosition = self.image ? NSImageOnly : NSNoImage;
    }
}

- (CGFloat)preferredWidth {
    CGFloat textWidth = self.labelText.length > 0 ? ceil(self.attributedTitle.size.width) : 0;
    CGFloat iconWidth = self.image ? ceil(self.image.size.width) : 0;
    CGFloat gap = (textWidth > 0 && iconWidth > 0) ? 5 : 0;
    return ceil(textWidth + iconWidth + gap + 2 * self.horizontalPadding + 2);
}
@end

@interface SNPLightboxHeaderBar : NSView
@end

@implementation SNPLightboxHeaderBar
- (void)mouseDown:(NSEvent *)event {
    [self.window performWindowDragWithEvent:event];
}
@end

@class SNPRecentLightboxView;

@interface SNPLightboxScrollView : NSScrollView
@property (nonatomic, weak) SNPRecentLightboxView *lightbox;
@property (nonatomic, weak) SNPPreviewClipView *zoomClip;
@property (nonatomic) NSPoint pointerOrigin;
@property (nonatomic) NSPoint lastDragPoint;
@property (nonatomic) BOOL trackingPointer;
@property (nonatomic) BOOL pressedImage;
@property (nonatomic) BOOL pointerMoved;
@end

@interface SNPRecentLightboxView : NSView
@property (nonatomic, weak) NSWindow *ownerWindow;
@property (nonatomic, weak) NSResponder *savedFirstResponder;
@property (nonatomic) BOOL savedCloseHidden;
@property (nonatomic) BOOL savedMiniHidden;
@property (nonatomic) BOOL savedZoomHidden;
@property (nonatomic, strong) id keyMonitor;
@property (nonatomic, strong) id sheetEndObserver;

@property (nonatomic, strong) NSVisualEffectView *backdropEffect;
@property (nonatomic, strong) NSView *backdropTint;

@property (nonatomic, strong) SNPLightboxHeaderBar *headerBar;
@property (nonatomic, strong) NSView *headerBottomLine;
@property (nonatomic, strong) NSView *latestPill;
@property (nonatomic, strong) NSTextField *latestLabel;
@property (nonatomic, strong) NSTextField *titleLabel;
@property (nonatomic, strong) NSTextField *specsLabel;
@property (nonatomic, strong) NSView *zoomSegmentTrack;
@property (nonatomic, strong) SNPLightboxButton *zoomFitButton;
@property (nonatomic, strong) SNPLightboxButton *zoomActualButton;
@property (nonatomic, strong) SNPLightboxButton *closeButton;

@property (nonatomic, strong) NSView *stageView;
@property (nonatomic, strong) SNPLightboxScrollView *scrollView;
@property (nonatomic, strong) SNPPreviewClipView *zoomClip;
@property (nonatomic, strong) NSView *imageContainer;
@property (nonatomic, strong) NSImageView *imageView;
@property (nonatomic, strong) SNPLightboxButton *prevButton;
@property (nonatomic, strong) SNPLightboxButton *nextButton;
@property (nonatomic, strong) NSView *toastPill;
@property (nonatomic, strong) NSImageView *toastIcon;
@property (nonatomic, strong) NSTextField *toastLabel;

@property (nonatomic, strong) NSView *footerBar;
@property (nonatomic, strong) NSView *footerTopLine;
@property (nonatomic, strong) NSTextField *hintLabel;
@property (nonatomic, strong) SNPLightboxButton *saveActionButton;
@property (nonatomic, strong) SNPLightboxButton *primaryCopyButton;

@property (nonatomic) BOOL actualPixelsMode;
@property (nonatomic) NSSize currentImageSize;

- (void)applyImage:(NSImage *)image resetZoom:(BOOL)resetZoom;
- (void)applyState:(const SNPRecentLightboxState *)state;
- (void)setActualPixelsMode:(BOOL)actual centeredAtWindowPoint:(NSPoint)point;
- (void)toggleZoomModeAtWindowPoint:(NSPoint)point;
- (void)setZoomLevel:(CGFloat)zoom centeredAtWindowPoint:(NSPoint)point;
- (NSPoint)viewportCenterInWindow;
- (BOOL)handleLightboxKeyEvent:(NSEvent *)event;
@end

@implementation SNPLightboxScrollView
- (NSView *)hitTest:(NSPoint)point {
    NSView *hit = [super hitTest:point];
    if (!hit) return nil;
    if ([hit isKindOfClass:[NSScroller class]]) return hit;
    return self;
}

- (BOOL)isOverImageAtWindowPoint:(NSPoint)point {
    if (!self.zoomClip || !self.documentView) return NO;
    NSPoint clipPt = [self.zoomClip convertPoint:point fromView:nil];
    if (!NSPointInRect(clipPt, self.zoomClip.bounds)) return NO;
    NSPoint docPt = [self.documentView convertPoint:point fromView:nil];
    return NSPointInRect(docPt, self.documentView.bounds);
}

- (void)resetCursorRects {
    [super resetCursorRects];
    if (!self.zoomClip || !self.documentView) return;
    NSRect visibleDoc = NSIntersectionRect(self.zoomClip.visibleRect, self.documentView.frame);
    if (NSIsEmptyRect(visibleDoc)) return;
    NSRect rectInSelf = [self convertRect:visibleDoc fromView:self.zoomClip];
    if ([self.zoomClip canPan]) {
        [self addCursorRect:rectInSelf cursor:NSCursor.openHandCursor];
    } else {
        [self addCursorRect:rectInSelf cursor:NSCursor.pointingHandCursor];
    }
}

- (void)mouseDown:(NSEvent *)event {
    NSPoint point = event.locationInWindow;
    self.trackingPointer = YES;
    self.pressedImage = [self isOverImageAtWindowPoint:point];
    self.pointerMoved = NO;
    self.pointerOrigin = self.lastDragPoint = point;
}

- (void)mouseDragged:(NSEvent *)event {
    if (!self.trackingPointer) return;
    NSPoint point = event.locationInWindow;
    CGFloat dist = hypot(point.x - self.pointerOrigin.x, point.y - self.pointerOrigin.y);
    self.pointerMoved |= dist >= SNPLargePreviewDragThreshold;
    if (self.pointerMoved && self.pressedImage &&
        SNPShouldDragImage(SNPImageDragEnabled(), [self.zoomClip canPan], event.modifierFlags)) {
        self.trackingPointer = NO;
        SNPDragViewerImage(self, self.lightbox.imageView.image, event, YES);
        return;
    }
    if (self.pointerMoved && self.pressedImage && [self.zoomClip canPan]) {
        SNPPreviewClipView *clip = self.zoomClip;
        NSPoint prev = [clip convertPoint:self.lastDragPoint fromView:nil];
        NSPoint curr = [clip convertPoint:point fromView:nil];
        NSRect bounds = NSOffsetRect(clip.bounds, prev.x - curr.x, prev.y - curr.y);
        [clip scrollToPoint:[clip constrainBoundsRect:bounds].origin];
        [self reflectScrolledClipView:clip];
        self.lastDragPoint = point;
        [NSCursor.closedHandCursor set];
    }
}

- (void)mouseUp:(NSEvent *)event {
    if (!self.trackingPointer) return;
    self.trackingPointer = NO;
    NSPoint point = event.locationInWindow;
    BOOL overImage = [self isOverImageAtWindowPoint:point];
    if (self.pointerMoved) {
        if (overImage && [self.zoomClip canPan]) {
            [NSCursor.openHandCursor set];
        } else {
            [NSCursor.arrowCursor set];
        }
    } else if (self.pressedImage && overImage) {
        [self.lightbox toggleZoomModeAtWindowPoint:point];
    } else if (!self.pressedImage && !overImage) {
        SNPHideRecentLightbox();
    }
}

- (void)magnifyWithEvent:(NSEvent *)event {
    CGFloat zoom = self.magnification * MAX(0.05, 1 + event.magnification);
    [self.lightbox setZoomLevel:zoom centeredAtWindowPoint:event.locationInWindow];
}

- (void)smartMagnifyWithEvent:(NSEvent *)event {
    [self.lightbox toggleZoomModeAtWindowPoint:event.locationInWindow];
}

- (void)scrollWheel:(NSEvent *)event {
    if (event.hasPreciseScrollingDeltas && !(event.modifierFlags & NSEventModifierFlagCommand)) {
        [super scrollWheel:event];
        return;
    }
    if (event.momentumPhase != NSEventPhaseNone || event.scrollingDeltaY == 0) return;
    CGFloat rate = event.hasPreciseScrollingDeltas ? 0.012 : 0.15;
    CGFloat zoom = self.magnification * exp(event.scrollingDeltaY * rate);
    [self.lightbox setZoomLevel:zoom centeredAtWindowPoint:event.locationInWindow];
}
@end

static SNPRecentLightboxView *recentLightboxView;

static NSTextField *SNPMakeLightboxLabel(NSFont *font, NSColor *color) {
    NSTextField *label = [NSTextField labelWithString:@""];
    label.font = font;
    label.textColor = color;
    label.lineBreakMode = NSLineBreakByTruncatingTail;
    label.maximumNumberOfLines = 1;
    label.selectable = NO;
    label.editable = NO;
    label.drawsBackground = NO;
    label.bordered = NO;
    return label;
}

static void SNPStyleDarkActionButton(SNPLightboxButton *button, BOOL primary, SNPRecentActionState state,
                                     NSString *label, SNPLightboxIconKind idleIcon) {
    button.labelText = label ?: @"";
    button.enabled = (state != SNPRecentActionBusy);
    button.horizontalPadding = primary ? 10 : 9;
    button.buttonFont = [NSFont systemFontOfSize:12 weight:primary ? NSFontWeightSemibold : NSFontWeightMedium];
    button.cornerRadius = 7;

    switch (state) {
        case SNPRecentActionSuccess:
            button.image = SNPLightboxIconImage(SNPLightboxIconCheck, 13);
            if (primary) {
                button.fillColor = SNPSRGB(0x4ADE80, 1.0);
                button.hoverFillColor = SNPSRGB(0x4ADE80, 1.0);
                button.pressedFillColor = SNPSRGB(0x22C55E, 1.0);
                button.borderColor = SNPSRGB(0x4ADE80, 1.0);
                button.hoverBorderColor = SNPSRGB(0x4ADE80, 1.0);
                button.textColor = SNPSRGB(0x0B2414, 1.0);
                button.hoverTextColor = SNPSRGB(0x0B2414, 1.0);
            } else {
                button.fillColor = SNPSRGB(0x4ADE80, 0.15);
                button.hoverFillColor = SNPSRGB(0x4ADE80, 0.20);
                button.pressedFillColor = SNPSRGB(0x4ADE80, 0.24);
                button.borderColor = SNPSRGB(0x4ADE80, 0.34);
                button.hoverBorderColor = SNPSRGB(0x4ADE80, 0.42);
                button.textColor = SNPSRGB(0x4ADE80, 1.0);
                button.hoverTextColor = SNPSRGB(0x4ADE80, 1.0);
            }
            break;
        case SNPRecentActionError:
            button.image = SNPLightboxIconImage(SNPLightboxIconAlert, 13);
            button.fillColor = SNPSRGB(0xF87171, 0.16);
            button.hoverFillColor = SNPSRGB(0xF87171, 0.22);
            button.pressedFillColor = SNPSRGB(0xF87171, 0.28);
            button.borderColor = SNPSRGB(0xF87171, 0.38);
            button.hoverBorderColor = SNPSRGB(0xF87171, 0.46);
            button.textColor = SNPSRGB(0xFCA5A5, 1.0);
            button.hoverTextColor = SNPSRGB(0xFCA5A5, 1.0);
            break;
        default:
            button.image = SNPLightboxIconImage(idleIcon, 13);
            if (primary) {
                button.fillColor = SNPSRGB(0xA5B4FC, 1.0);
                button.hoverFillColor = SNPSRGB(0xBAC6FD, 1.0);
                button.pressedFillColor = SNPSRGB(0xC7D2FE, 1.0);
                button.borderColor = SNPSRGB(0xA5B4FC, 1.0);
                button.hoverBorderColor = SNPSRGB(0xBAC6FD, 1.0);
                button.textColor = SNPSRGB(0x161622, 1.0);
                button.hoverTextColor = SNPSRGB(0x161622, 1.0);
            } else {
                button.fillColor = SNPSRGB(0x31313A, 1.0);
                button.hoverFillColor = SNPSRGB(0x3A3A45, 1.0);
                button.pressedFillColor = SNPSRGB(0x434350, 1.0);
                button.borderColor = SNPSRGB(0xFFFFFF, 0.16);
                button.hoverBorderColor = SNPSRGB(0xFFFFFF, 0.22);
                button.textColor = SNPSRGB(0xF3F4F8, 1.0);
                button.hoverTextColor = SNPSRGB(0xFFFFFF, 1.0);
            }
            break;
    }
    button.accessibilityLabel = button.labelText;
    [button updateStyle];
}

@implementation SNPRecentLightboxView
- (instancetype)initWithFrame:(NSRect)frameRect {
    self = [super initWithFrame:frameRect];
    if (!self) return nil;
    self.wantsLayer = YES;
    self.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    self.appearance = [NSAppearance appearanceNamed:NSAppearanceNameDarkAqua];
    self.accessibilityRole = NSAccessibilityGroupRole;
    self.accessibilityLabel = SNPLocalized(@"Recent Captures");

    // Dark studio translucent backdrop.
    NSVisualEffectView *effect = [[NSVisualEffectView alloc] initWithFrame:self.bounds];
    effect.material = NSVisualEffectMaterialHUDWindow;
    effect.blendingMode = NSVisualEffectBlendingModeWithinWindow;
    effect.state = NSVisualEffectStateActive;
    effect.appearance = [NSAppearance appearanceNamed:NSAppearanceNameDarkAqua];
    effect.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    self.backdropEffect = effect;
    [self addSubview:effect];

    NSView *tint = [[NSView alloc] initWithFrame:self.bounds];
    tint.wantsLayer = YES;
    tint.layer.backgroundColor = SNPSRGB(0x18181E, 0.90).CGColor;
    tint.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    self.backdropTint = tint;
    [self addSubview:tint];

    // Stage area (between header and footer).
    self.stageView = [[NSView alloc] initWithFrame:NSZeroRect];
    self.stageView.wantsLayer = YES;
    self.stageView.layer.masksToBounds = YES;
    [self addSubview:self.stageView];

    SNPLightboxScrollView *scroll = [[SNPLightboxScrollView alloc] initWithFrame:NSZeroRect];
    scroll.lightbox = self;
    SNPPreviewClipView *clip = [[SNPPreviewClipView alloc] initWithFrame:scroll.contentView.frame];
    clip.drawsBackground = NO;
    scroll.contentView = clip;
    scroll.zoomClip = clip;
    scroll.drawsBackground = NO;
    scroll.automaticallyAdjustsContentInsets = NO;
    scroll.hasHorizontalScroller = YES;
    scroll.hasVerticalScroller = YES;
    scroll.autohidesScrollers = YES;
    scroll.scrollerStyle = NSScrollerStyleOverlay;
    scroll.horizontalScrollElasticity = NSScrollElasticityNone;
    scroll.verticalScrollElasticity = NSScrollElasticityNone;
    scroll.allowsMagnification = YES;
    scroll.maxMagnification = SNPLargePreviewMaxZoom;
    scroll.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    self.scrollView = scroll;
    self.zoomClip = clip;
    [self.stageView addSubview:scroll];

    // Circular previous / next stepping buttons over stage edges.
    self.prevButton = [self makeStepButtonWithIcon:SNPLightboxIconPrev
                                             label:SNPLocalized(@"Previous Capture (Newer)")
                                            action:@selector(onPrevClicked:)];
    self.nextButton = [self makeStepButtonWithIcon:SNPLightboxIconNext
                                             label:SNPLocalized(@"Next Capture (Older)")
                                            action:@selector(onNextClicked:)];
    [self.stageView addSubview:self.prevButton];
    [self.stageView addSubview:self.nextButton];

    // Transient real-action status pill inside bottom-center of stage.
    NSView *toast = [[NSView alloc] initWithFrame:NSZeroRect];
    toast.wantsLayer = YES;
    toast.layer.backgroundColor = SNPSRGB(0x16161B, 0.92).CGColor;
    toast.layer.borderWidth = 1;
    toast.layer.borderColor = SNPSRGB(0xFFFFFF, 0.12).CGColor;
    toast.hidden = YES;
    self.toastPill = toast;
    self.toastIcon = [[NSImageView alloc] initWithFrame:NSMakeRect(10, 6, 12, 12)];
    self.toastIcon.wantsLayer = YES;
    self.toastIcon.imageScaling = NSImageScaleProportionallyDown;
    [toast addSubview:self.toastIcon];
    self.toastLabel = SNPMakeLightboxLabel([NSFont systemFontOfSize:11.5 weight:NSFontWeightMedium], SNPSRGB(0xF5F6FA, 1.0));
    [toast addSubview:self.toastLabel];
    [self.stageView addSubview:toast];

    // Header bar.
    self.headerBar = [[SNPLightboxHeaderBar alloc] initWithFrame:NSZeroRect];
    self.headerBar.wantsLayer = YES;
    self.headerBar.layer.backgroundColor = SNPSRGB(0x232329, 0.94).CGColor;
    [self addSubview:self.headerBar];

    self.headerBottomLine = [[NSView alloc] initWithFrame:NSZeroRect];
    self.headerBottomLine.wantsLayer = YES;
    self.headerBottomLine.layer.backgroundColor = SNPSRGB(0xFFFFFF, 0.09).CGColor;
    [self.headerBar addSubview:self.headerBottomLine];

    self.latestPill = [[NSView alloc] initWithFrame:NSZeroRect];
    self.latestPill.wantsLayer = YES;
    self.latestPill.layer.backgroundColor = SNPSRGB(0xA5B4FC, 0.18).CGColor;
    self.latestPill.layer.cornerRadius = 5;
    self.latestLabel = SNPMakeLightboxLabel([NSFont systemFontOfSize:10.5 weight:NSFontWeightSemibold], SNPSRGB(0xA5B4FC, 1.0));
    self.latestLabel.stringValue = SNPLocalized(@"Latest");
    [self.latestLabel sizeToFit];
    [self.latestPill addSubview:self.latestLabel];
    [self.headerBar addSubview:self.latestPill];

    self.titleLabel = SNPMakeLightboxLabel([NSFont monospacedDigitSystemFontOfSize:13 weight:NSFontWeightSemibold], SNPSRGB(0xF3F4F8, 1.0));
    [self.headerBar addSubview:self.titleLabel];

    self.specsLabel = SNPMakeLightboxLabel([NSFont monospacedSystemFontOfSize:11 weight:NSFontWeightRegular], SNPSRGB(0xA5A8B6, 1.0));
    [self.headerBar addSubview:self.specsLabel];

    self.zoomSegmentTrack = [[NSView alloc] initWithFrame:NSZeroRect];
    self.zoomSegmentTrack.wantsLayer = YES;
    self.zoomSegmentTrack.layer.backgroundColor = SNPSRGB(0xFFFFFF, 0.08).CGColor;
    self.zoomSegmentTrack.layer.cornerRadius = 7;
    self.zoomSegmentTrack.layer.borderWidth = 1;
    self.zoomSegmentTrack.layer.borderColor = SNPSRGB(0xFFFFFF, 0.09).CGColor;
    self.zoomSegmentTrack.accessibilityRole = NSAccessibilityGroupRole;
    self.zoomSegmentTrack.accessibilityLabel = SNPLocalized(@"Zoom Mode");
    [self.headerBar addSubview:self.zoomSegmentTrack];

    self.zoomFitButton = [[SNPLightboxButton alloc] initWithFrame:NSZeroRect];
    self.zoomFitButton.target = self;
    self.zoomFitButton.action = @selector(onZoomFitClicked:);
    self.zoomFitButton.cornerRadius = 5;
    self.zoomFitButton.horizontalPadding = 8;
    self.zoomFitButton.labelText = SNPLocalized(@"Fit to Window");
    self.zoomFitButton.accessibilityLabel = SNPLocalized(@"Fit to Window");
    [self.zoomSegmentTrack addSubview:self.zoomFitButton];

    self.zoomActualButton = [[SNPLightboxButton alloc] initWithFrame:NSZeroRect];
    self.zoomActualButton.target = self;
    self.zoomActualButton.action = @selector(onZoomActualClicked:);
    self.zoomActualButton.cornerRadius = 5;
    self.zoomActualButton.horizontalPadding = 8;
    self.zoomActualButton.labelText = SNPLocalized(@"Actual Pixels");
    self.zoomActualButton.accessibilityLabel = SNPLocalized(@"Actual Pixels");
    [self.zoomSegmentTrack addSubview:self.zoomActualButton];

    self.closeButton = [[SNPLightboxButton alloc] initWithFrame:NSZeroRect];
    self.closeButton.target = self;
    self.closeButton.action = @selector(onCloseClicked:);
    SNPStyleDarkActionButton(self.closeButton, NO, SNPRecentActionIdle, SNPLocalized(@"Close"), SNPLightboxIconNone);
    [self.headerBar addSubview:self.closeButton];

    // Footer bar.
    self.footerBar = [[NSView alloc] initWithFrame:NSZeroRect];
    self.footerBar.wantsLayer = YES;
    self.footerBar.layer.backgroundColor = SNPSRGB(0x232329, 0.94).CGColor;
    [self addSubview:self.footerBar];

    self.footerTopLine = [[NSView alloc] initWithFrame:NSZeroRect];
    self.footerTopLine.wantsLayer = YES;
    self.footerTopLine.layer.backgroundColor = SNPSRGB(0xFFFFFF, 0.09).CGColor;
    [self.footerBar addSubview:self.footerTopLine];

    self.hintLabel = SNPMakeLightboxLabel([NSFont systemFontOfSize:11.5 weight:NSFontWeightRegular], SNPSRGB(0xA5A8B6, 1.0));
    self.hintLabel.stringValue = SNPLocalized(@"← → Navigate · Click image to zoom · Esc to close");
    [self.footerBar addSubview:self.hintLabel];

    self.saveActionButton = [[SNPLightboxButton alloc] initWithFrame:NSZeroRect];
    self.saveActionButton.target = self;
    self.saveActionButton.action = @selector(onSaveClicked:);
    SNPStyleDarkActionButton(self.saveActionButton, NO, SNPRecentActionIdle, SNPLocalized(@"Save Screenshot"), SNPLightboxIconSave);
    [self.footerBar addSubview:self.saveActionButton];

    self.primaryCopyButton = [[SNPLightboxButton alloc] initWithFrame:NSZeroRect];
    self.primaryCopyButton.target = self;
    self.primaryCopyButton.action = @selector(onCopyClicked:);
    SNPStyleDarkActionButton(self.primaryCopyButton, YES, SNPRecentActionIdle, SNPLocalized(@"Copy Image"), SNPLightboxIconCopy);
    [self.footerBar addSubview:self.primaryCopyButton];

    // Keep keyboard Tab ring trapped inside the lightbox dialog.
    self.zoomFitButton.nextKeyView = self.zoomActualButton;
    self.zoomActualButton.nextKeyView = self.closeButton;
    self.closeButton.nextKeyView = self.prevButton;
    self.prevButton.nextKeyView = self.nextButton;
    self.nextButton.nextKeyView = self.saveActionButton;
    self.saveActionButton.nextKeyView = self.primaryCopyButton;
    self.primaryCopyButton.nextKeyView = self.zoomFitButton;

    [self updateZoomSegmentStyles];
    return self;
}

- (SNPLightboxButton *)makeStepButtonWithIcon:(SNPLightboxIconKind)icon label:(NSString *)label action:(SEL)action {
    SNPLightboxButton *btn = [[SNPLightboxButton alloc] initWithFrame:NSMakeRect(0, 0, 26, 26)];
    btn.target = self;
    btn.action = action;
    btn.image = SNPLightboxIconImage(icon, 13);
    btn.cornerRadius = 13;
    btn.horizontalPadding = 0;
    btn.disabledAlpha = 0.28;
    btn.fillColor = SNPSRGB(0x31313A, 0.88);
    btn.hoverFillColor = SNPSRGB(0x434350, 1.0);
    btn.pressedFillColor = SNPSRGB(0x50505F, 1.0);
    btn.borderColor = SNPSRGB(0xFFFFFF, 0.16);
    btn.hoverBorderColor = SNPSRGB(0xFFFFFF, 0.24);
    btn.textColor = SNPSRGB(0xE4E6F0, 1.0);
    btn.hoverTextColor = NSColor.whiteColor;
    btn.accessibilityLabel = label;
    btn.toolTip = label;
    btn.layer.shadowColor = NSColor.blackColor.CGColor;
    btn.layer.shadowOpacity = 0.28;
    btn.layer.shadowRadius = 3;
    btn.layer.shadowOffset = CGSizeMake(0, -1);
    [btn updateStyle];
    return btn;
}

- (BOOL)acceptsFirstResponder { return YES; }

- (void)updateZoomSegmentStyles {
    BOOL fitActive = !self.actualPixelsMode;
    self.zoomFitButton.state = fitActive ? NSControlStateValueOn : NSControlStateValueOff;
    self.zoomActualButton.state = fitActive ? NSControlStateValueOff : NSControlStateValueOn;

    self.zoomFitButton.buttonFont = [NSFont systemFontOfSize:11.5 weight:fitActive ? NSFontWeightSemibold : NSFontWeightMedium];
    self.zoomFitButton.fillColor = fitActive ? SNPSRGB(0x3A3A45, 1.0) : NSColor.clearColor;
    self.zoomFitButton.hoverFillColor = fitActive ? SNPSRGB(0x3A3A45, 1.0) : SNPSRGB(0xFFFFFF, 0.06);
    self.zoomFitButton.pressedFillColor = SNPSRGB(0x434350, 1.0);
    self.zoomFitButton.textColor = fitActive ? NSColor.whiteColor : SNPSRGB(0xA5A8B6, 1.0);
    self.zoomFitButton.hoverTextColor = NSColor.whiteColor;
    [self.zoomFitButton updateStyle];

    self.zoomActualButton.buttonFont = [NSFont systemFontOfSize:11.5 weight:!fitActive ? NSFontWeightSemibold : NSFontWeightMedium];
    self.zoomActualButton.fillColor = !fitActive ? SNPSRGB(0x3A3A45, 1.0) : NSColor.clearColor;
    self.zoomActualButton.hoverFillColor = !fitActive ? SNPSRGB(0x3A3A45, 1.0) : SNPSRGB(0xFFFFFF, 0.06);
    self.zoomActualButton.pressedFillColor = SNPSRGB(0x434350, 1.0);
    self.zoomActualButton.textColor = !fitActive ? NSColor.whiteColor : SNPSRGB(0xA5A8B6, 1.0);
    self.zoomActualButton.hoverTextColor = NSColor.whiteColor;
    [self.zoomActualButton updateStyle];
}

- (CGFloat)fitMagnificationForStageSize:(NSSize)stageSize {
    if (self.currentImageSize.width <= 0 || self.currentImageSize.height <= 0) return 1.0;
    CGFloat availW = MAX(1, stageSize.width - 2 * SNPRecentLightboxStagePadX);
    CGFloat availH = MAX(1, stageSize.height - 2 * SNPRecentLightboxStagePadY);
    CGFloat fit = MIN(1.0, MIN(availW / self.currentImageSize.width, availH / self.currentImageSize.height));
    return (fit > 0 && isfinite(fit)) ? fit : 1.0;
}

- (void)updateImageChromeForMagnification:(CGFloat)mag {
    if (!self.imageView) return;
    CGFloat denom = MAX(0.25, mag);
    self.imageView.layer.borderWidth = 1.0 / denom;
    self.imageView.layer.cornerRadius = 5.0 / denom;
}

- (NSPoint)viewportCenterInWindow {
    NSRect bounds = self.zoomClip.bounds;
    return [self.zoomClip convertPoint:NSMakePoint(NSMidX(bounds), NSMidY(bounds)) toView:nil];
}

- (void)applyZoomLevel:(CGFloat)zoom centeredAtWindowPoint:(NSPoint)point updateMode:(BOOL)updateMode {
    if (!self.scrollView.documentView) return;
    NSScrollView *scroll = self.scrollView;
    CGFloat target = MIN(scroll.maxMagnification, MAX(scroll.minMagnification, zoom));
    NSPoint anchor = [self.zoomClip convertPoint:point fromView:nil];
    [scroll setMagnification:target centeredAtPoint:anchor];
    [self updateImageChromeForMagnification:scroll.magnification];
    [self.window invalidateCursorRectsForView:self.scrollView];
    if (updateMode) {
        BOOL nextActual = scroll.magnification > scroll.minMagnification + 0.001;
        if (nextActual != self.actualPixelsMode) {
            self.actualPixelsMode = nextActual;
            [self updateZoomSegmentStyles];
            self.needsLayout = YES;
        }
    }
}

- (void)setZoomLevel:(CGFloat)zoom centeredAtWindowPoint:(NSPoint)point {
    [self applyZoomLevel:zoom centeredAtWindowPoint:point updateMode:YES];
}

- (void)setActualPixelsMode:(BOOL)actual centeredAtWindowPoint:(NSPoint)point {
    self.actualPixelsMode = actual;
    [self updateZoomSegmentStyles];
    self.needsLayout = YES;
    if (!self.scrollView.documentView) return;
    CGFloat target = actual ? 1.0 : self.scrollView.minMagnification;
    [self applyZoomLevel:target centeredAtWindowPoint:point updateMode:NO];
}

- (void)toggleZoomModeAtWindowPoint:(NSPoint)point {
    [self setActualPixelsMode:!self.actualPixelsMode centeredAtWindowPoint:point];
}

- (void)applyImage:(NSImage *)image resetZoom:(BOOL)resetZoom {
    if (!image) return;
    NSSize size = image.size;
    if (size.width <= 0 || size.height <= 0) return;
    self.currentImageSize = size;

    NSView *container = [[NSView alloc] initWithFrame:NSMakeRect(0, 0, size.width, size.height)];
    container.wantsLayer = YES;
    container.layer.masksToBounds = NO;
    container.layer.shadowColor = NSColor.blackColor.CGColor;
    container.layer.shadowOpacity = 0.45;
    container.layer.shadowRadius = 16;
    container.layer.shadowOffset = CGSizeMake(0, -6);

    NSImageView *imgView = [[NSImageView alloc] initWithFrame:container.bounds];
    imgView.image = image;
    imgView.imageScaling = NSImageScaleProportionallyUpOrDown;
    imgView.wantsLayer = YES;
    imgView.layer.cornerRadius = 5;
    imgView.layer.masksToBounds = YES;
    imgView.layer.borderWidth = 1;
    imgView.layer.borderColor = SNPSRGB(0xFFFFFF, 0.12).CGColor;
    imgView.accessibilityLabel = SNPLocalized(@"Screenshot");
    [container addSubview:imgView];

    self.imageContainer = container;
    self.imageView = imgView;
    self.scrollView.minMagnification = 0.05;
    self.scrollView.magnification = 1.0;
    [self.zoomClip scrollToPoint:NSZeroPoint];
    self.scrollView.documentView = container;

    self.needsLayout = YES;
    [self layoutSubtreeIfNeeded];
    [self.scrollView tile];

    CGFloat fit = [self fitMagnificationForStageSize:self.stageView.bounds.size];
    self.scrollView.minMagnification = fit;
    if (resetZoom) {
        self.actualPixelsMode = NO;
        [self updateZoomSegmentStyles];
    }
    CGFloat target = self.actualPixelsMode ? 1.0 : fit;
    [self.scrollView setMagnification:target centeredAtPoint:NSMakePoint(size.width / 2.0, size.height / 2.0)];
    [self.zoomClip scrollToPoint:[self.zoomClip constrainBoundsRect:self.zoomClip.bounds].origin];
    [self.scrollView reflectScrolledClipView:self.zoomClip];
    [self updateImageChromeForMagnification:self.scrollView.magnification];
    [self.window invalidateCursorRectsForView:self.scrollView];
}

- (void)applyState:(const SNPRecentLightboxState *)state {
    if (!state) return;
    NSString *title = state->title ? [NSString stringWithUTF8String:state->title] : @"";
    NSString *specs = state->specs ? [NSString stringWithUTF8String:state->specs] : @"";
    NSString *copyLabel = state->copyLabel ? [NSString stringWithUTF8String:state->copyLabel] : SNPLocalized(@"Copy Image");
    NSString *saveLabel = state->saveLabel ? [NSString stringWithUTF8String:state->saveLabel] : SNPLocalized(@"Save Screenshot");
    NSString *toastText = (state->toastText && state->toastText[0] != '\0') ? [NSString stringWithUTF8String:state->toastText] : nil;

    self.latestPill.hidden = !state->isLatest;
    self.titleLabel.stringValue = title;
    [self.titleLabel sizeToFit];
    self.specsLabel.stringValue = specs;
    [self.specsLabel sizeToFit];
    self.accessibilityLabel = title.length > 0 ? title : SNPLocalized(@"Recent Captures");

    self.prevButton.enabled = state->canPrev;
    self.nextButton.enabled = state->canNext;

    SNPStyleDarkActionButton(self.saveActionButton, NO, state->saveState, saveLabel, SNPLightboxIconSave);
    SNPStyleDarkActionButton(self.primaryCopyButton, YES, state->copyState, copyLabel, SNPLightboxIconCopy);

    if (toastText.length > 0) {
        BOOL entering = self.toastPill.hidden || self.toastPill.alphaValue == 0 ||
            ![self.toastLabel.stringValue isEqualToString:toastText];
        self.toastPill.hidden = NO;
        self.toastPill.alphaValue = 1;
        self.toastLabel.stringValue = toastText;
        [self.toastLabel sizeToFit];
        self.toastIcon.image = SNPLightboxIconImage(state->toastError ? SNPLightboxIconAlert : SNPLightboxIconCheck, 12);
        self.toastIcon.contentTintColor = state->toastError ? SNPSRGB(0xFCA5A5, 1.0) : SNPSRGB(0x4ADE80, 1.0);
        if (entering) {
            // The stage is unflipped. This toast sits at its bottom edge.
            self.needsLayout = YES;
            [self layoutSubtreeIfNeeded];
            SNPAppear(self.toastPill.layer, @"motion.toast", CGPointMake(0, -8), SNPToastEnter);
            if (state->copyState == SNPRecentActionSuccess && !SNPReducedMotion()) {
                [self.toastIcon.layer addAnimation:SNPSpring(SNPTransform(self.toastIcon.layer, SNPCopyConfirm.scale, CGPointZero),
                                                            SNPCopyConfirm) forKey:@"motion.check"];
            } else {
                [self.toastIcon.layer removeAnimationForKey:@"motion.check"];
            }
        }
    } else if (!self.toastPill.hidden && self.toastPill.alphaValue != 0) {
        NSView *pill = self.toastPill;
        [CATransaction begin];
        [CATransaction setDisableActions:YES];
        [CATransaction setCompletionBlock:^{
            if (pill.alphaValue == 0) pill.hidden = YES;
        }];
        SNPDisappear(pill.layer, @"motion.toast", CGPointMake(0, -5), 0.94, 180);
        pill.alphaValue = 0;
        [CATransaction commit];
    }

    self.needsLayout = YES;
}

- (void)layout {
    [super layout];
    NSRect b = self.bounds;
    CGFloat W = b.size.width;
    CGFloat H = b.size.height;
    if (W <= 0 || H <= 0) return;

    self.backdropEffect.frame = b;
    self.backdropTint.frame = b;

    // Header (top 44pt), Footer (bottom 48pt), Stage (middle).
    CGFloat headerH = SNPRecentLightboxHeaderHeight;
    CGFloat footerH = SNPRecentLightboxFooterHeight;
    CGFloat stageH = MAX(1, H - headerH - footerH);

    self.footerBar.frame = NSMakeRect(0, 0, W, footerH);
    self.footerTopLine.frame = NSMakeRect(0, footerH - 1, W, 1);

    self.headerBar.frame = NSMakeRect(0, H - headerH, W, headerH);
    self.headerBottomLine.frame = NSMakeRect(0, 0, W, 1);

    NSSize prevStageSize = self.stageView.frame.size;
    self.stageView.frame = NSMakeRect(0, footerH, W, stageH);
    self.scrollView.frame = self.stageView.bounds;

    // Header right controls: [Fit | Actual] [Close].
    CGFloat closeW = MAX(48, [self.closeButton preferredWidth]);
    CGFloat closeH = 28;
    CGFloat closeX = W - SNPRecentLightboxBarPadX - closeW;
    self.closeButton.frame = NSMakeRect(closeX, floor((headerH - closeH) / 2), closeW, closeH);

    CGFloat fitW = [self.zoomFitButton preferredWidth];
    CGFloat actualW = [self.zoomActualButton preferredWidth];
    CGFloat segH = 26;
    CGFloat segW = fitW + actualW + 4;
    CGFloat segX = closeX - 8 - segW;
    self.zoomSegmentTrack.frame = NSMakeRect(segX, floor((headerH - segH) / 2), segW, segH);
    self.zoomFitButton.frame = NSMakeRect(2, 2, fitW, 22);
    self.zoomActualButton.frame = NSMakeRect(2 + fitW, 2, actualW, 22);

    // Header left info: [Latest] [Title] [Specs].
    CGFloat leftX = SNPRecentLightboxBarPadX;
    CGFloat leftMaxX = MAX(leftX, segX - 10);
    if (!self.latestPill.hidden) {
        [self.latestLabel sizeToFit];
        CGFloat pillW = ceil(self.latestLabel.frame.size.width) + 10;
        CGFloat pillH = 17;
        self.latestPill.frame = NSMakeRect(leftX, floor((headerH - pillH) / 2), pillW, pillH);
        self.latestLabel.frame = NSMakeRect(5, floor((pillH - self.latestLabel.frame.size.height) / 2),
                                            ceil(self.latestLabel.frame.size.width), ceil(self.latestLabel.frame.size.height));
        leftX += pillW + 8;
    }

    [self.titleLabel sizeToFit];
    CGFloat titleW = MIN(ceil(self.titleLabel.frame.size.width), MAX(0, leftMaxX - leftX));
    CGFloat titleH = ceil(self.titleLabel.frame.size.height);
    self.titleLabel.frame = NSMakeRect(leftX, floor((headerH - titleH) / 2), titleW, titleH);
    leftX += titleW + 8;

    [self.specsLabel sizeToFit];
    CGFloat specsAvail = leftMaxX - leftX;
    if (specsAvail >= 40) {
        self.specsLabel.hidden = NO;
        CGFloat specsW = MIN(ceil(self.specsLabel.frame.size.width), specsAvail);
        CGFloat specsH = ceil(self.specsLabel.frame.size.height);
        self.specsLabel.frame = NSMakeRect(leftX, floor((headerH - specsH) / 2), specsW, specsH);
    } else {
        self.specsLabel.hidden = YES;
    }

    // Stage circular arrow buttons & toast pill.
    CGFloat arrowSize = 26;
    CGFloat arrowY = floor((stageH - arrowSize) / 2);
    self.prevButton.frame = NSMakeRect(9, arrowY, arrowSize, arrowSize);
    self.nextButton.frame = NSMakeRect(W - 9 - arrowSize, arrowY, arrowSize, arrowSize);

    if (!self.toastPill.hidden) {
        [self.toastLabel sizeToFit];
        CGFloat labelW = ceil(self.toastLabel.frame.size.width);
        CGFloat labelH = ceil(self.toastLabel.frame.size.height);
        CGFloat toastH = 24;
        CGFloat toastW = MIN(W - 32, 10 + 12 + 5 + labelW + 10);
        self.toastPill.frame = NSMakeRect(floor((W - toastW) / 2), 10, toastW, toastH);
        self.toastPill.layer.cornerRadius = toastH / 2;
        self.toastIcon.frame = NSMakeRect(10, floor((toastH - 12) / 2), 12, 12);
        self.toastLabel.frame = NSMakeRect(27, floor((toastH - labelH) / 2), MAX(0, toastW - 37), labelH);
    }

    // Footer right buttons: [Save Screenshot] [Copy Image].
    CGFloat btnH = 28;
    CGFloat copyW = [self.primaryCopyButton preferredWidth];
    CGFloat saveW = [self.saveActionButton preferredWidth];
    CGFloat copyX = W - SNPRecentLightboxBarPadX - copyW;
    CGFloat saveX = copyX - 6 - saveW;
    self.primaryCopyButton.frame = NSMakeRect(copyX, floor((footerH - btnH) / 2), copyW, btnH);
    self.saveActionButton.frame = NSMakeRect(saveX, floor((footerH - btnH) / 2), saveW, btnH);

    // Footer left hint caption.
    [self.hintLabel sizeToFit];
    CGFloat hintAvail = saveX - 10 - SNPRecentLightboxBarPadX;
    if (hintAvail >= 140) {
        self.hintLabel.hidden = NO;
        CGFloat hintW = MIN(ceil(self.hintLabel.frame.size.width), hintAvail);
        CGFloat hintH = ceil(self.hintLabel.frame.size.height);
        self.hintLabel.frame = NSMakeRect(SNPRecentLightboxBarPadX, floor((footerH - hintH) / 2), hintW, hintH);
    } else {
        self.hintLabel.hidden = YES;
    }

    // Recompute fit scale cleanly when window/stage resizes.
    if (self.scrollView.documentView &&
        (fabs(prevStageSize.width - W) > 0.01 || fabs(prevStageSize.height - stageH) > 0.01)) {
        CGFloat fit = [self fitMagnificationForStageSize:NSMakeSize(W, stageH)];
        self.scrollView.minMagnification = fit;
        if (!self.actualPixelsMode) {
            [self applyZoomLevel:fit centeredAtWindowPoint:[self viewportCenterInWindow] updateMode:NO];
        } else if (self.scrollView.magnification < fit) {
            [self applyZoomLevel:fit centeredAtWindowPoint:[self viewportCenterInWindow] updateMode:NO];
        }
    }
}

- (void)onCloseClicked:(id)sender { SNPHideRecentLightbox(); }
- (void)onPrevClicked:(id)sender { SNPRecentLightboxStep(-1); }
- (void)onNextClicked:(id)sender { SNPRecentLightboxStep(1); }
- (void)onCopyClicked:(id)sender { SNPRecentLightboxCopy(); }
- (void)onSaveClicked:(id)sender { SNPRecentLightboxSave(); }
- (void)onZoomFitClicked:(id)sender { [self setActualPixelsMode:NO centeredAtWindowPoint:[self viewportCenterInWindow]]; }
- (void)onZoomActualClicked:(id)sender { [self setActualPixelsMode:YES centeredAtWindowPoint:[self viewportCenterInWindow]]; }

- (BOOL)handleLightboxKeyEvent:(NSEvent *)event {
    NSEventModifierFlags mods = event.modifierFlags & NSEventModifierFlagDeviceIndependentFlagsMask;
    BOOL hasCmd = (mods & NSEventModifierFlagCommand) != 0;
    BOOL hasCtrlOrOpt = (mods & (NSEventModifierFlagControl | NSEventModifierFlagOption)) != 0;
    BOOL hasShift = (mods & NSEventModifierFlagShift) != 0;

    if (event.keyCode == kVK_Escape) {
        SNPHideRecentLightbox();
        return YES;
    }
    if (hasCmd && !hasCtrlOrOpt && !hasShift) {
        NSString *lower = event.charactersIgnoringModifiers.lowercaseString;
        if ([lower isEqualToString:@"c"]) {
            SNPRecentLightboxCopy();
            return YES;
        }
        if ([lower isEqualToString:@"s"]) {
            SNPRecentLightboxSave();
            return YES;
        }
        if ([lower isEqualToString:@"w"]) {
            SNPHideRecentLightbox();
            return YES;
        }
    }
    if (!hasCmd && !hasCtrlOrOpt) {
        switch (event.keyCode) {
            case kVK_LeftArrow:
            case kVK_UpArrow:
                SNPRecentLightboxStep(-1);
                return YES;
            case kVK_RightArrow:
            case kVK_DownArrow:
                SNPRecentLightboxStep(1);
                return YES;
            case kVK_Home:
                SNPRecentLightboxStep(-2);
                return YES;
            case kVK_End:
                SNPRecentLightboxStep(2);
                return YES;
            case kVK_Space: {
                NSResponder *fr = self.window.firstResponder;
                if ([fr isKindOfClass:[NSButton class]] && fr != self.closeButton) {
                    return NO;
                }
                SNPHideRecentLightbox();
                return YES;
            }
            default:
                break;
        }
    }
    if (hasCtrlOrOpt) return NO;
    NSString *key = event.charactersIgnoringModifiers;
    if ([key isEqualToString:@"+"] || [key isEqualToString:@"="]) {
        [self setZoomLevel:self.scrollView.magnification * SNPLargePreviewZoomStep centeredAtWindowPoint:[self viewportCenterInWindow]];
        return YES;
    }
    if ([key isEqualToString:@"-"] || [key isEqualToString:@"−"]) {
        [self setZoomLevel:self.scrollView.magnification / SNPLargePreviewZoomStep centeredAtWindowPoint:[self viewportCenterInWindow]];
        return YES;
    }
    if ([key isEqualToString:@"0"]) {
        [self setActualPixelsMode:NO centeredAtWindowPoint:[self viewportCenterInWindow]];
        return YES;
    }
    if ([key isEqualToString:@"1"]) {
        [self setActualPixelsMode:YES centeredAtWindowPoint:[self viewportCenterInWindow]];
        return YES;
    }
    return NO;
}
@end

static NSImage *SNPDecodeLightboxImage(const void *bytes, size_t size, NSWindow *owner) {
    if (!bytes || !size) return nil;
    NSImage *image = [[NSImage alloc] initWithData:[NSData dataWithBytes:bytes length:size]];
    NSImageRep *rep = image.representations.firstObject;
    if (!rep || rep.pixelsWide <= 0 || rep.pixelsHigh <= 0) return nil;
    CGFloat scale = owner.screen.backingScaleFactor;
    if (scale <= 0) scale = NSScreen.mainScreen.backingScaleFactor;
    if (scale <= 0) scale = 1.0;
    image.size = NSMakeSize(rep.pixelsWide / scale, rep.pixelsHigh / scale);
    return image;
}

static BOOL SNPHideRecentLightboxInternal(void) {
    SNPRecentLightboxView *view = recentLightboxView;
    if (!view) return NO;
    recentLightboxView = nil;

    if (view.keyMonitor) {
        [NSEvent removeMonitor:view.keyMonitor];
        view.keyMonitor = nil;
    }
    if (view.sheetEndObserver) {
        [NSNotificationCenter.defaultCenter removeObserver:view.sheetEndObserver];
        view.sheetEndObserver = nil;
    }
    NSWindow *owner = view.ownerWindow;
    NSResponder *saved = view.savedFirstResponder;
    [view removeFromSuperview];
    if (owner) {
        [owner standardWindowButton:NSWindowCloseButton].hidden = view.savedCloseHidden;
        [owner standardWindowButton:NSWindowMiniaturizeButton].hidden = view.savedMiniHidden;
        [owner standardWindowButton:NSWindowZoomButton].hidden = view.savedZoomHidden;
        if (saved && [saved isKindOfClass:[NSView class]] && ((NSView *)saved).window == owner) {
            [owner makeFirstResponder:saved];
        }
    }
    return YES;
}

int SNPShowRecentLightbox(uintptr_t ownerWindow, const void *bytes, size_t size, const SNPRecentLightboxState *state) {
    @autoreleasepool {
        NSWindow *owner = (__bridge NSWindow *)(void *)ownerWindow;
        if (!owner || !owner.contentView || !bytes || !size) return 0;
        NSImage *image = SNPDecodeLightboxImage(bytes, size, owner);
        if (!image) return 0;

        if (recentLightboxView && recentLightboxView.ownerWindow == owner && recentLightboxView.superview == owner.contentView) {
            [recentLightboxView applyState:state];
            [recentLightboxView applyImage:image resetZoom:NO];
            return 1;
        }
        if (recentLightboxView) {
            SNPHideRecentLightboxInternal();
        }

        NSView *content = owner.contentView;
        SNPRecentLightboxView *view = [[SNPRecentLightboxView alloc] initWithFrame:content.bounds];
        view.ownerWindow = owner;
        view.savedFirstResponder = owner.firstResponder;

        NSButton *btnClose = [owner standardWindowButton:NSWindowCloseButton];
        NSButton *btnMini = [owner standardWindowButton:NSWindowMiniaturizeButton];
        NSButton *btnZoom = [owner standardWindowButton:NSWindowZoomButton];
        view.savedCloseHidden = btnClose.hidden;
        view.savedMiniHidden = btnMini.hidden;
        view.savedZoomHidden = btnZoom.hidden;
        btnClose.hidden = YES;
        btnMini.hidden = YES;
        btnZoom.hidden = YES;

        [content addSubview:view positioned:NSWindowAbove relativeTo:nil];
        recentLightboxView = view;

        [view applyState:state];
        [view applyImage:image resetZoom:YES];

        __weak SNPRecentLightboxView *weakView = view;
        view.keyMonitor = [NSEvent addLocalMonitorForEventsMatchingMask:NSEventMaskKeyDown handler:^NSEvent *(NSEvent *event) {
            SNPRecentLightboxView *strongView = weakView;
            if (!strongView || !strongView.window) return event;
            if (event.window != strongView.window || strongView.window.attachedSheet != nil) {
                return event;
            }
            return [strongView handleLightboxKeyEvent:event] ? nil : event;
        }];
        view.sheetEndObserver = [NSNotificationCenter.defaultCenter
            addObserverForName:NSWindowDidEndSheetNotification
                        object:owner
                         queue:NSOperationQueue.mainQueue
                    usingBlock:^(NSNotification *note) {
                        SNPRecentLightboxView *strongView = weakView;
                        if (!strongView || strongView != recentLightboxView) return;
                        NSWindow *win = strongView.ownerWindow;
                        if (win && win.isVisible && win.attachedSheet == nil) {
                            [win makeFirstResponder:strongView];
                        }
                    }];

        [owner makeFirstResponder:view];
        return 1;
    }
}

void SNPUpdateRecentLightboxState(const SNPRecentLightboxState *state) {
    @autoreleasepool {
        SNPRecentLightboxView *view = recentLightboxView;
        if (!view || !state) return;
        [view applyState:state];
        NSWindow *owner = view.ownerWindow;
        if (owner && owner.isKeyWindow && owner.attachedSheet == nil) {
            NSResponder *fr = owner.firstResponder;
            BOOL insideLightbox = [fr isKindOfClass:[NSView class]] && [(NSView *)fr isDescendantOf:view];
            if (!insideLightbox) {
                [owner makeFirstResponder:view];
            }
        }
    }
}

void SNPHideRecentLightbox(void) {
    if (SNPHideRecentLightboxInternal()) {
        SNPLargePreviewClosed();
    }
}

SNPClipboardResult SNPWriteClipboard(const void *bytes, int size) {
    if (!bytes || size <= 0) return SNPClipboardFailed;
    return WritePNGDataToClipboard([NSData dataWithBytes:bytes length:(NSUInteger)size])
        ? SNPClipboardCopied : SNPClipboardFailed;
}
