#import <AppKit/AppKit.h>
#include "native.h"
#include "_cgo_export.h"

#import <NaturalLanguage/NaturalLanguage.h>

char *SNPTranslationLanguage(const char *text) {
    @autoreleasepool {
        NSString *language = [NLLanguageRecognizer dominantLanguageForString:[NSString stringWithUTF8String:text]];
        if (!language || [language isEqualToString:NLLanguageUndetermined]) return NULL;
        return strdup(language.UTF8String);
    }
}

static __weak NSWindow *snpTranslationWindow;
static uintptr_t snpTranslationHandle;
static id snpTranslationGlobalMonitor;
static id snpTranslationLocalMonitor;

static NSScreen *SNPTranslationResolveScreen(unsigned displayID, NSRect anchor) {
    if (displayID != 0) {
        for (NSScreen *screen in NSScreen.screens) {
            if ([screen.deviceDescription[@"NSScreenNumber"] unsignedIntValue] == displayID) {
                return screen;
            }
        }
    }
    if (!NSIsEmptyRect(anchor)) {
        NSPoint center = NSMakePoint(NSMidX(anchor), NSMidY(anchor));
        for (NSScreen *screen in NSScreen.screens) {
            if (NSPointInRect(center, screen.frame)) {
                return screen;
            }
        }
    }
    return NSScreen.mainScreen ?: NSScreen.screens.firstObject;
}

static BOOL SNPPointInsideWindowTree(NSWindow *root, NSPoint screenPoint, NSWindow *eventWindow) {
    if (!root || !root.isVisible) return NO;
    if (eventWindow == root || NSPointInRect(screenPoint, root.frame)) return YES;
    for (NSWindow *child in root.childWindows) {
        if (SNPPointInsideWindowTree(child, screenPoint, eventWindow)) return YES;
    }
    return NO;
}

static void SNPRemoveTranslationMonitors(void) {
    if (snpTranslationGlobalMonitor) {
        [NSEvent removeMonitor:snpTranslationGlobalMonitor];
        snpTranslationGlobalMonitor = nil;
    }
    if (snpTranslationLocalMonitor) {
        [NSEvent removeMonitor:snpTranslationLocalMonitor];
        snpTranslationLocalMonitor = nil;
    }
}

void SNPConfigureTranslationWindow(uintptr_t handle) {
    NSWindow *window = (__bridge NSWindow *)(void *)handle;
    if (!window) return;

    snpTranslationWindow = window;
    snpTranslationHandle = handle;
    window.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces |
                                NSWindowCollectionBehaviorFullScreenAuxiliary |
                                NSWindowCollectionBehaviorIgnoresCycle;
    window.level = NSFloatingWindowLevel;
    window.hidesOnDeactivate = NO;
    window.hasShadow = NO;
    window.opaque = NO;
    window.backgroundColor = NSColor.clearColor;

    NSEventMask mask = NSEventMaskLeftMouseDown | NSEventMaskRightMouseDown | NSEventMaskOtherMouseDown;
    if (!snpTranslationGlobalMonitor) {
        snpTranslationGlobalMonitor = [NSEvent addGlobalMonitorForEventsMatchingMask:mask
                                                                             handler:^(NSEvent *event) {
            (void)event;
            NSWindow *w = snpTranslationWindow;
            if (!w || !w.isVisible) return;
            NSPoint loc = NSEvent.mouseLocation;
            if (!SNPPointInsideWindowTree(w, loc, nil)) {
                dispatch_async(dispatch_get_main_queue(), ^{
                    SNPTranslationOutsideClicked();
                });
            }
        }];
    }
    if (!snpTranslationLocalMonitor) {
        snpTranslationLocalMonitor = [NSEvent addLocalMonitorForEventsMatchingMask:mask
                                                                           handler:^NSEvent *(NSEvent *event) {
            NSWindow *w = snpTranslationWindow;
            if (w && w.isVisible) {
                NSPoint loc = NSEvent.mouseLocation;
                if (!SNPPointInsideWindowTree(w, loc, event.window)) {
                    dispatch_async(dispatch_get_main_queue(), ^{
                        SNPTranslationOutsideClicked();
                    });
                }
            }
            return event;
        }];
    }
}

void SNPDetachTranslationWindow(uintptr_t handle) {
    if (snpTranslationHandle == handle || handle == 0) {
        snpTranslationWindow = nil;
        snpTranslationHandle = 0;
        SNPRemoveTranslationMonitors();
    }
}

void SNPGetTranslationScreenVisibleFrame(unsigned displayID,
                                         double anchorX, double anchorY, double anchorW, double anchorH,
                                         double *outX, double *outY, double *outW, double *outH) {
    NSRect anchor = NSMakeRect(anchorX, anchorY, anchorW, anchorH);
    NSScreen *screen = SNPTranslationResolveScreen(displayID, anchor);
    NSRect visible = screen ? screen.visibleFrame : NSMakeRect(0, 0, 1440, 900);
    if (outX) *outX = visible.origin.x;
    if (outY) *outY = visible.origin.y;
    if (outW) *outW = visible.size.width;
    if (outH) *outH = visible.size.height;
}

void SNPGetWindowScreenFrame(uintptr_t handle, double *outX, double *outY, double *outW, double *outH) {
    NSWindow *window = (__bridge NSWindow *)(void *)handle;
    NSRect frame = window ? window.frame : NSZeroRect;
    if (outX) *outX = frame.origin.x;
    if (outY) *outY = frame.origin.y;
    if (outW) *outW = frame.size.width;
    if (outH) *outH = frame.size.height;
}

void SNPSetWindowScreenFrame(uintptr_t handle, double x, double y, double width, double height) {
    NSWindow *window = (__bridge NSWindow *)(void *)handle;
    if (!window) return;
    NSRect next = NSMakeRect(round(x), round(y), round(width), round(height));
    if (!NSEqualRects(window.frame, next)) {
        [window setFrame:next display:YES];
    }
}
