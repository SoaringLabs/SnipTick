// Included only by selection_markup_darwin.m so tests can exercise private
// canvas and controller internals without exposing them in the public API.
#pragma once

#include <stdio.h>

void SNPTestMarkupToolbarOrigin(double screenW, double screenH,
                                double visibleX, double visibleY, double visibleW, double visibleH,
                                double selectionX, double selectionY, double selectionW, double selectionH,
                                double toolbarW, double toolbarH, double *outX, double *outY) {
    CGPoint origin = SNPMarkupComputeToolbarOrigin(CGRectMake(0, 0, screenW, screenH),
                                                   CGRectMake(visibleX, visibleY, visibleW, visibleH),
                                                   CGRectMake(selectionX, selectionY, selectionW, selectionH),
                                                   CGSizeMake(toolbarW, toolbarH));
    *outX = origin.x;
    *outY = origin.y;
}

bool SNPTestSizeBadgeFrame(double screenW, double screenH,
                           double visibleX, double visibleY, double visibleW, double visibleH,
                           double selectionX, double selectionY, double selectionW, double selectionH,
                           double badgeW, double badgeH,
                           double avoidX, double avoidY, double avoidW, double avoidH,
                           double *outX, double *outY, double *outW, double *outH, bool *outInside) {
    CGRect avoid = CGRectMake(avoidX, avoidY, avoidW, avoidH);
    const CGRect *avoidPtr = (!CGRectIsEmpty(avoid)) ? &avoid : NULL;
    NSUInteger avoidCount = avoidPtr ? 1 : 0;
    BOOL inside = NO;
    CGRect frame = SNPComputeSizeBadgeFrame(CGRectMake(0, 0, screenW, screenH),
                                            CGRectMake(visibleX, visibleY, visibleW, visibleH),
                                            CGRectMake(selectionX, selectionY, selectionW, selectionH),
                                            CGSizeMake(badgeW, badgeH),
                                            avoidPtr, avoidCount, &inside);
    if (CGRectIsEmpty(frame)) return false;
    *outX = CGRectGetMinX(frame);
    *outY = CGRectGetMinY(frame);
    *outW = CGRectGetWidth(frame);
    *outH = CGRectGetHeight(frame);
    *outInside = inside ? true : false;
    return true;
}

@interface SNPMarkupCanvasView (SNPTestHelpers)
- (void)snpTestAppendOutline:(SNPMarkupOutline *)outline;
- (void)snpTestSelectTextAtIndex:(NSUInteger)idx;
- (void)snpTestBeginReEditSelectedText;
@end

@implementation SNPMarkupCanvasView (SNPTestHelpers)
- (void)snpTestAppendOutline:(SNPMarkupOutline *)outline {
    [self pushUndoSnapshotWithIsAutoBatch:NO autoBatchRects:nil];
    [_outlines addObject:outline];
    [self.controller markupStateDidChange];
}
- (void)snpTestSelectTextAtIndex:(NSUInteger)idx {
    if (idx < _textItems.count) {
        _selectedTextID = _textItems[idx].itemID;
    }
}
- (void)snpTestBeginReEditSelectedText {
    SNPCanvasTextItem *item = [self selectedTextItem];
    if (item) [self beginEditingExistingTextItem:item];
}
@end

static int SNPTestFail(char *errBuf, size_t errBufSize, const char *msg) {
    if (errBuf && errBufSize > 0) {
        snprintf(errBuf, errBufSize, "%s", msg);
    }
    return 1;
}

@interface SNPMarkupBackdropView (SNPRegionHandleTest)
- (SNPRegionHandlesLayer *)snpTestRegionHandles;
@end

@implementation SNPMarkupBackdropView (SNPRegionHandleTest)
- (SNPRegionHandlesLayer *)snpTestRegionHandles {
    return _regionHandles;
}
@end

@interface SNPRegionHandlesLayer (SNPRegionHandleTest)
- (CAShapeLayer *)snpTestCornerHandleAtIndex:(NSUInteger)index;
- (CALayer *)snpTestEdgeHandleAtIndex:(NSUInteger)index;
- (CALayer *)snpTestEdgeHighlightAtIndex:(NSUInteger)index;
- (CGSize)snpTestCornerArmSize;
- (BOOL)snpTestAllRegionHintsHidden;
@end

@implementation SNPRegionHandlesLayer (SNPRegionHandleTest)
- (CAShapeLayer *)snpTestCornerHandleAtIndex:(NSUInteger)index {
    return index < 4 ? _cornerHandles[index] : nil;
}
- (CALayer *)snpTestEdgeHandleAtIndex:(NSUInteger)index {
    return index < 4 ? _edgeHandles[index] : nil;
}
- (CALayer *)snpTestEdgeHighlightAtIndex:(NSUInteger)index {
    return index < 4 ? _edgeHighlights[index] : nil;
}
- (CGSize)snpTestCornerArmSize {
    return _cachedCornerArmSize;
}
- (BOOL)snpTestAllRegionHintsHidden {
    for (NSUInteger i = 0; i < 4; i++) {
        if (!_cornerHandles[i].hidden || !_edgeHandles[i].hidden || !_edgeHighlights[i].hidden) {
            return NO;
        }
    }
    return YES;
}
@end

@interface SNPMarkupController (SNPRegionMoveTest)
- (void)snpTestSetRedactionSession:(uint64_t)sessionID;
- (void)snpTestSetActiveTool:(SNPMarkupTool)tool;
@end

@implementation SNPMarkupController (SNPRegionMoveTest)
- (void)snpTestSetRedactionSession:(uint64_t)sessionID {
    [_scan setTestSessionID:sessionID];
}
- (void)snpTestSetActiveTool:(SNPMarkupTool)tool {
    [self setActiveTool:tool];
}
@end

@interface SNPTestRegionPanel : NSPanel
@end

@implementation SNPTestRegionPanel
- (BOOL)isVisible { return YES; }
- (void)orderFrontRegardless {}
- (void)makeKeyWindow {}
@end

static NSEvent *SNPTestRegionMouse(NSEventType type, NSView *canvas, NSPoint point) {
    return [NSEvent mouseEventWithType:type
                            location:[canvas convertPoint:point toView:nil]
                       modifierFlags:0 timestamp:0 windowNumber:canvas.window.windowNumber
                             context:nil eventNumber:0 clickCount:1 pressure:1];
}

static BOOL SNPTestBackdropShowsOnlyHighlights(SNPRegionHandlesLayer *handles, SNPMarkupResizeEdges expected) {
    const SNPMarkupResizeEdges flags[4] = {
        SNPMarkupResizeLeft, SNPMarkupResizeRight, SNPMarkupResizeTop, SNPMarkupResizeBottom
    };
    for (NSUInteger i = 0; i < 4; i++) {
        BOOL wantVisible = (expected & flags[i]) != 0;
        if ([handles snpTestEdgeHighlightAtIndex:i].hidden == wantVisible) return NO;
    }
    return YES;
}

static BOOL SNPTestBackdropAllCornersVisible(SNPRegionHandlesLayer *handles, BOOL requireFullOpacity) {
    for (NSUInteger i = 0; i < 4; i++) {
        CAShapeLayer *corner = [handles snpTestCornerHandleAtIndex:i];
        if (!corner || corner.hidden) return NO;
        if (requireFullOpacity && fabs(corner.opacity - 1.0f) > 0.01f) return NO;
    }
    return YES;
}

static BOOL SNPTestBackdropMidHandlesVisible(SNPRegionHandlesLayer *handles, BOOL verticalVisible, BOOL horizontalVisible) {
    return [handles snpTestEdgeHandleAtIndex:0].hidden == !verticalVisible &&
           [handles snpTestEdgeHandleAtIndex:1].hidden == !verticalVisible &&
           [handles snpTestEdgeHandleAtIndex:2].hidden == !horizontalVisible &&
           [handles snpTestEdgeHandleAtIndex:3].hidden == !horizontalVisible;
}

int SNPTestMarkupRegionMove(char *errBuf, size_t errBufSize) {
    if (!SNPTestInitialRegionHandles()) {
        return SNPTestFail(errBuf, errBufSize, "resize grips did not follow initial region dragging");
    }
    SNPTestRegionPanel *panel = [[SNPTestRegionPanel alloc] initWithContentRect:CGRectMake(0, 0, 400, 300)
        styleMask:NSWindowStyleMaskBorderless backing:NSBackingStoreBuffered defer:NO];
    SNPTestRegionPanel *other = [[SNPTestRegionPanel alloc] initWithContentRect:CGRectMake(400, 0, 400, 300)
        styleMask:NSWindowStyleMaskBorderless backing:NSBackingStoreBuffered defer:NO];
    CGColorSpaceRef space = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    CGContextRef context = CGBitmapContextCreate(NULL, 800, 600, 8, 0, space, (CGBitmapInfo)kCGImageAlphaPremultipliedLast);
    CGContextSetRGBFillColor(context, 1, 0, 0, 1);
    CGContextFillRect(context, CGRectMake(0, 0, 400, 600));
    CGContextSetRGBFillColor(context, 0, 0, 1, 1);
    CGContextFillRect(context, CGRectMake(400, 0, 400, 600));
    id frozen = CFBridgingRelease(CGBitmapContextCreateImage(context));
    CGContextRelease(context);
    CGColorSpaceRelease(space);

    __block id output;
    __block SNPMarkupAction outputAction;
    NSDictionary *images = @{@(panel.windowNumber): frozen, @(other.windowNumber): frozen};
    CGRect selection = CGRectMake(20, 240, 40, 30);
    if (!SNPShowMarkupEditor(panel, @[other], selection, images,
                             ^(SNPMarkupAction action, CGImageRef image, NSArray *outlines,
                               NSArray *redactions, NSArray *texts, CGFloat imageShortSide, CGRect region) {
        outputAction = action;
        output = (__bridge id)image;
    })) return SNPTestFail(errBuf, errBufSize, "could not open the region editor");

    @try {
        SNPMarkupController *controller = activeMarkupController;
        SNPMarkupBackdropView *backdrop = (SNPMarkupBackdropView *)panel.contentView.subviews.firstObject;
        SNPRegionHandlesLayer *handles = [backdrop snpTestRegionHandles];
        SNPMarkupCanvasView *canvas = panel.contentView.subviews[1];
        CALayer *frozenLayer = backdrop.layer.sublayers.firstObject;
        CALayer *otherFrozenLayer = other.contentView.layer;
        if (frozenLayer.contents != frozen || otherFrozenLayer.contents != frozen) {
            return SNPTestFail(errBuf, errBufSize, "the frozen frame must remain visible on both displays");
        }
        if ([controller canAdjustRegion] || ![handles snpTestAllRegionHintsHidden]) {
            return SNPTestFail(errBuf, errBufSize, "resize hints must stay hidden before image arrives");
        }

        CGImageRef crop = SNPCopyDetachedRegionImage((__bridge CGImageRef)frozen, CGRectMake(40, 60, 80, 60));
        SNPSetMarkupImage(crop);
        CGImageRelease(crop);

        // Initial 40x30 selection: adjustable, corners visible (full-length arms), mid-edge capsules hidden (<48pt).
        if (![controller canAdjustRegion] || !SNPTestBackdropAllCornersVisible(handles, YES) ||
            !SNPTestBackdropMidHandlesVisible(handles, NO, NO) ||
            !SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeNone)) {
            return SNPTestFail(errBuf, errBufSize, "adjustable 40x30 region did not show expected resting handles");
        }
        CGSize initialArms = [handles snpTestCornerArmSize];
        if (fabs(initialArms.width - SNPRegionHandleCornerArmLength) > 0.01 || fabs(initialArms.height - SNPRegionHandleCornerArmLength) > 0.01) {
            return SNPTestFail(errBuf, errBufSize, "40x30 selection should use full-length corner arms");
        }

        // Hover coordinate-flip check: canvas top (y=29) maps to backdrop MaxY (~270); bottom (y=61) maps to MinY (~240).
        [canvas mouseMoved:SNPTestRegionMouse(NSEventTypeMouseMoved, canvas, NSMakePoint(40, 29))];
        if (!SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeTop) ||
            CGRectGetMidY([handles snpTestEdgeHighlightAtIndex:2].frame) < 268.0) {
            return SNPTestFail(errBuf, errBufSize, "hovering top edge did not highlight top bar at unflipped MaxY");
        }
        if (!NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion &&
            ![[handles snpTestEdgeHighlightAtIndex:2] animationForKey:SNPRegionEdgeHoverAnimation]) {
            return SNPTestFail(errBuf, errBufSize, "hovering a new edge did not fade in its highlight");
        }
        [canvas mouseMoved:SNPTestRegionMouse(NSEventTypeMouseMoved, canvas, NSMakePoint(19, 29))];
        if (!SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeTop | SNPMarkupResizeLeft) ||
            [handles snpTestCornerHandleAtIndex:0].lineWidth <= SNPRegionHandleThickness ||
            CGRectGetMaxY([handles snpTestCornerHandleAtIndex:0].frame) < 271.0) {
            return SNPTestFail(errBuf, errBufSize, "hovering top-left corner did not highlight both adjacent edges and corner");
        }
        if (!NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion &&
            ![[handles snpTestCornerHandleAtIndex:0] animationForKey:SNPRegionGripHoverAnimation]) {
            return SNPTestFail(errBuf, errBufSize, "hovering a corner did not animate its grip");
        }
        [canvas mouseMoved:SNPTestRegionMouse(NSEventTypeMouseMoved, canvas, NSMakePoint(40, 61))];
        if (!SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeBottom) ||
            CGRectGetMidY([handles snpTestEdgeHighlightAtIndex:3].frame) > 242.0) {
            return SNPTestFail(errBuf, errBufSize, "hovering bottom edge did not highlight bottom bar at unflipped MinY");
        }
        [canvas mouseMoved:SNPTestRegionMouse(NSEventTypeMouseMoved, canvas, NSMakePoint(40, 45))];
        if (!SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeNone)) {
            return SNPTestFail(errBuf, errBufSize, "hovering center move zone should not highlight resize edges");
        }
        [canvas mouseMoved:SNPTestRegionMouse(NSEventTypeMouseMoved, canvas, NSMakePoint(40, 29))];
        NSEvent *exitEvent = [NSEvent enterExitEventWithType:NSEventTypeMouseExited
                                                    location:[canvas convertPoint:NSMakePoint(40, 29) toView:nil]
                                               modifierFlags:0 timestamp:0 windowNumber:canvas.window.windowNumber
                                                     context:nil eventNumber:0 trackingNumber:0 userData:NULL];
        [canvas mouseExited:exitEvent];
        if (!SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeNone)) {
            return SNPTestFail(errBuf, errBufSize, "mouseExited did not clear edge hover highlight");
        }

        void (^drag)(NSPoint, NSPoint) = ^(NSPoint from, NSPoint to) {
            [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, from)];
            [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, to)];
            [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, to)];
        };
        // Exercise every canvas tool without starting a live redaction scan.
        SNPMarkupTool tools[] = {SNPMarkupToolRectangle, SNPMarkupToolCircle, SNPMarkupToolLine,
                                 SNPMarkupToolPen, SNPMarkupToolRedact, SNPMarkupToolText};
        for (NSUInteger i = 0; i < sizeof(tools) / sizeof(tools[0]); i++) {
            canvas.activeTool = tools[i];
            [canvas mouseMoved:SNPTestRegionMouse(NSEventTypeMouseMoved, canvas, NSMakePoint(40, 29))];
            NSCursor *interior = tools[i] == SNPMarkupToolText ? NSCursor.IBeamCursor : NSCursor.crosshairCursor;
            if (![controller canAdjustRegion] || !SNPTestBackdropAllCornersVisible(handles, YES) ||
                !SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeTop) ||
                [canvas canvasCursorAtPoint:NSMakePoint(40, 45)] != interior) {
                return SNPTestFail(errBuf, errBufSize, "active tool lost resize grips or interior tool cursor");
            }
            drag(NSMakePoint(60, 60), NSMakePoint(80, 75));
            if (!CGRectEqualToRect(canvas.imageRect, CGRectMake(20, 30, 60, 45)) ||
                canvas.activeTool != tools[i] || canvas.hasCommittedMarkup || canvas.isEditingText) {
                return SNPTestFail(errBuf, errBufSize, "corner resize changed tool or created a mark");
            }
            drag(NSMakePoint(80, 75), NSMakePoint(60, 60));
        }
        [canvas beginNewTextEditingAtViewPoint:NSMakePoint(30, 40)];
        if (!canvas.isEditingText || ![controller canAdjustRegion]) {
            return SNPTestFail(errBuf, errBufSize, "inline text editing hid the region grips");
        }
        drag(NSMakePoint(61, 45), NSMakePoint(81, 45));
        if (canvas.isEditingText || canvas.activeTool != SNPMarkupToolText || canvas.imageRect.size.width != 60) {
            return SNPTestFail(errBuf, errBufSize, "frame drag did not finish editing and retain text mode");
        }
        drag(NSMakePoint(81, 45), NSMakePoint(61, 45));
        [canvas mouseMoved:SNPTestRegionMouse(NSEventTypeMouseMoved, canvas, NSMakePoint(40, 29))];
        [controller snpTestSetActiveTool:SNPMarkupToolNone];
        if (!SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeTop) ||
            [canvas canvasCursorAtPoint:NSMakePoint(40, 45)] != NSCursor.openHandCursor) {
            return SNPTestFail(errBuf, errBufSize, "exiting tool lost frame hover or blank-area move cursor");
        }

        uint64_t scanID = ++nextRedactionSessionID;
        [controller snpTestSetRedactionSession:scanID];
        NSPoint start = NSMakePoint(30, 40);
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, start)];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, start)];
        if (!CGRectEqualToRect(canvas.imageRect, CGRectMake(20, 30, 40, 30))) {
            return SNPTestFail(errBuf, errBufSize, "single click moved the region");
        }

        [canvas snpTestAppendOutline:[[SNPMarkupOutline alloc] initWithBounds:CGRectMake(0, 0, 0.5, 0.5)
            strokeWidth:2 rgb:0x5145CD shape:SNPMarkupShapeRectangle]];
        NSEvent *rightClick = SNPTestRegionMouse(NSEventTypeRightMouseDown, canvas, NSMakePoint(50, 50));
        [other.contentView rightMouseDown:rightClick];
        if (activeMarkupController != controller) {
            return SNPTestFail(errBuf, errBufSize, "right-click on secondary display discarded markup");
        }
        canvas.redactionStyle = SNPRedactionStyleMosaic;
        NSArray *results = @[[NSValue valueWithRect:CGRectMake(0.2, 0.2, 0.4, 0.4)]];
        SNPReceiveRedactionResultsOnMain(scanID, SNPRedactionScanSourceLocal, results, NO);
        if (![controller canAdjustRegion] || !SNPTestBackdropAllCornersVisible(handles, YES) ||
            [canvas redactionsForConfirmation].count != 1) {
            return SNPTestFail(errBuf, errBufSize, "marks must keep the region adjustable");
        }
        // The box pins the top-left; the mask extends farther right and down.
        drag(NSMakePoint(20, 30), NSMakePoint(90, 90));
        if (!CGRectEqualToRect(canvas.imageRect, CGRectMake(20, 30, 40, 30))) {
            return SNPTestFail(errBuf, errBufSize, "top-left corner crossed a visible box");
        }
        drag(NSMakePoint(60, 60), NSMakePoint(0, 0));
        if (!CGRectEqualToRect(canvas.imageRect, CGRectMake(20, 30, 24, 18))) {
            return SNPTestFail(errBuf, errBufSize, "bottom-right corner cut into the mask or flipped sides");
        }
        drag(NSMakePoint(44, 48), NSMakePoint(60, 60));
        drag(NSMakePoint(59, 45), NSMakePoint(99, 45));
        SNPMarkupOutline *box = canvas.outlinesForConfirmation.firstObject;
        SNPRedactionMark *mask = canvas.redactionsForConfirmation.firstObject;
        if (!CGRectEqualToRect(canvas.imageRect, CGRectMake(20, 30, 80, 30)) ||
            !box || fabs(box.bounds.size.width - 0.25) > 1e-7 ||
            !mask || fabs(mask.bounds.origin.x - 0.1) > 1e-7) {
            return SNPTestFail(errBuf, errBufSize, "right resize scaled the box or mask");
        }
        drag(NSMakePoint(75, 45), NSMakePoint(91, 55));
        mask = canvas.redactionsForConfirmation.firstObject;
        if (!CGRectEqualToRect(canvas.imageRect, CGRectMake(36, 40, 80, 30)) ||
            !mask || fabs(mask.bounds.origin.x) > 1e-7 || fabs(mask.bounds.size.width * 80 - 8) > 1e-7 ||
            fabs(mask.bounds.origin.y) > 1e-7 || fabs(mask.bounds.size.height * 30 - 8) > 1e-7) {
            return SNPTestFail(errBuf, errBufSize, "moved crop must clip the original mask on both axes");
        }
        drag(NSMakePoint(36, 40), NSMakePoint(90, 60));
        if (!CGRectEqualToRect(canvas.imageRect, CGRectMake(36, 40, 80, 30))) {
            return SNPTestFail(errBuf, errBufSize, "partially visible marks must pin only their visible portion");
        }
        drag(NSMakePoint(85, 55), NSMakePoint(92.5, 55));
        if (canvas.redactionsForConfirmation.firstObject.style != SNPRedactionStyleSolid) {
            return SNPTestFail(errBuf, errBufSize, "one-pixel mosaic remnant must be opaque");
        }
        drag(NSMakePoint(123.5, 55), NSMakePoint(0, 55));
        if (!CGRectEqualToRect(canvas.imageRect, CGRectMake(43.5, 40, 2, 30))) {
            return SNPTestFail(errBuf, errBufSize, "minimum width moved the fixed edge off a one-pixel mask");
        }
        drag(NSMakePoint(45.5, 55), NSMakePoint(123.5, 55));
        drag(NSMakePoint(92.5, 55), NSMakePoint(125, 55));
        if (canvas.redactionsForConfirmation.count) {
            return SNPTestFail(errBuf, errBufSize, "fully clipped mask leaked into export");
        }
        drag(NSMakePoint(76, 40), NSMakePoint(86, 45));
        if (!CGRectEqualToRect(canvas.imageRect, CGRectMake(86, 45, 70, 25))) {
            return SNPTestFail(errBuf, errBufSize, "offscreen marks restricted resizing");
        }
        drag(NSMakePoint(86, 45), NSMakePoint(20, 30));
        mask = canvas.redactionsForConfirmation.firstObject;
        if (!mask || mask.style != SNPRedactionStyleMosaic || fabs(mask.bounds.origin.x * 136 - 8) > 1e-7 ||
            fabs(mask.bounds.size.width * 136 - 16) > 1e-7) {
            return SNPTestFail(errBuf, errBufSize, "expanding failed to restore the full mask");
        }
        [canvas undoLastMarkup];
        box = canvas.outlinesForConfirmation.firstObject;
        if (canvas.redactionsForConfirmation.count || !box || fabs(box.bounds.size.width * 136 - 20) > 1e-7) {
            return SNPTestFail(errBuf, errBufSize, "undo did not preserve the anchored box in the new crop");
        }
        [canvas undoLastMarkup];
        drag(NSMakePoint(156, 70), NSMakePoint(60, 60));
        if (canvas.hasVisibleMarkup || !CGRectEqualToRect(canvas.imageRect, CGRectMake(20, 30, 40, 30))) {
            return SNPTestFail(errBuf, errBufSize, "could not restore the unmarked crop");
        }

        CGRect original = canvas.imageRect;
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(40, 60))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(40, 30))];
        if (!CGRectEqualToRect(canvas.imageRect, CGRectMake(20, 29, 40, 2))) {
            return SNPTestFail(errBuf, errBufSize, "crossing dropped the minimum span or jumped away from the anchor");
        }
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(40, 17))];
        CGRect above = CGRectMake(20, 17, 40, 13);
        if (!CGRectEqualToRect(canvas.imageRect, above) ||
            !SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeTop)) {
            return SNPTestFail(errBuf, errBufSize, "dragging past the top did not flip the active edge");
        }
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(40, 17))];
        if (!CGRectEqualToRect(canvas.imageRect, above)) {
            return SNPTestFail(errBuf, errBufSize, "releasing a crossed edge reverted its crop");
        }
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(40, 17))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(40, 60))];
        if (!CGRectEqualToRect(canvas.imageRect, original)) {
            return SNPTestFail(errBuf, errBufSize, "dragging past the bottom did not restore the original crop");
        }

        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(20, 45))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(83, 45))];
        if (!CGRectEqualToRect(canvas.imageRect, CGRectMake(60, 30, 23, 30)) ||
            !SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeRight)) {
            return SNPTestFail(errBuf, errBufSize, "left edge did not cross the right edge");
        }
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(20, 45))];
        if (!CGRectEqualToRect(canvas.imageRect, original) ||
            !SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeLeft)) {
            return SNPTestFail(errBuf, errBufSize, "dragging back during the same gesture lost the original edge");
        }
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(20, 45))];

        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(60, 60))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(10, 15))];
        if (!CGRectEqualToRect(canvas.imageRect, CGRectMake(10, 15, 10, 15)) ||
            !SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeTop | SNPMarkupResizeLeft) ||
            [handles snpTestCornerArmSize].width >= SNPRegionHandleCornerArmLength) {
            return SNPTestFail(errBuf, errBufSize, "a corner drag did not flip both axes and fit grips to the narrow crop");
        }
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(60, 60))];
        if (!CGRectEqualToRect(canvas.imageRect, original)) {
            return SNPTestFail(errBuf, errBufSize, "a corner drag could not return across both axes");
        }

        NSPoint destination = NSMakePoint(410, 70);
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, start)];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, destination)];
        if (!SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeNone) ||
            [handles snpTestCornerHandleAtIndex:0].opacity >= 0.5f) {
            return SNPTestFail(errBuf, errBufSize, "moving the region should dim resize handles without edge highlights");
        }
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, destination)];
        if (!CGRectEqualToRect(canvas.imageRect, CGRectMake(360, 60, 40, 30)) || frozenLayer.contents != frozen) {
            return SNPTestFail(errBuf, errBufSize, "drag must move the fixed-size region within the frozen display");
        }
        if (!SNPTestBackdropAllCornersVisible(handles, YES) || !SNPTestBackdropShowsOnlyHighlights(handles, SNPMarkupResizeNone)) {
            return SNPTestFail(errBuf, errBufSize, "releasing move drag outside panel did not restore resting handle emphasis");
        }

        if (CGRectGetMaxX([handles snpTestCornerHandleAtIndex:1].frame) >= CGRectGetMaxX(backdrop.bounds)) {
            return SNPTestFail(errBuf, errBufSize, "right corner grip was clipped at the display edge");
        }

        const struct {
            CGPoint start;
            CGPoint end;
            CGRect expected;
            SNPMarkupResizeEdges dragEdges;
            SNPMarkupResizeEdges postHoverEdges;
            BOOL expectVerticalMid;
            BOOL expectHorizontalMid;
            BOOL expectShortHorizArm;
            const char *failure;
        } adjustments[] = {
            { {360, 75}, {350.5, 75}, {{350.5, 60}, {49.5, 30}},
              SNPMarkupResizeLeft, SNPMarkupResizeLeft, NO, YES, NO, "left edge did not resize" },
            { {399.5, 75}, {382.5, 75}, {{350.5, 60}, {32.5, 30}},
              SNPMarkupResizeRight, SNPMarkupResizeRight, NO, NO, NO, "right edge did not resize" },
            { {366, 60}, {366, 52.5}, {{350.5, 52.5}, {32.5, 37.5}},
              SNPMarkupResizeTop, SNPMarkupResizeTop, NO, NO, NO, "top edge did not resize" },
            { {366, 90}, {366, 104}, {{350.5, 52.5}, {32.5, 51.5}},
              SNPMarkupResizeBottom, SNPMarkupResizeBottom, YES, NO, NO, "bottom edge did not resize" },
            { {349.5, 51.5}, {344.5, -10}, {{345.5, 0}, {37.5, 104}},
              SNPMarkupResizeTop | SNPMarkupResizeLeft, SNPMarkupResizeNone, YES, NO, NO, "corner did not resize both axes or clamp to display" },
        };
        for (NSUInteger i = 0; i < sizeof(adjustments) / sizeof(adjustments[0]); i++) {
            [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, adjustments[i].start)];
            [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, adjustments[i].end)];
            if (!SNPTestBackdropShowsOnlyHighlights(handles, adjustments[i].dragEdges)) {
                return SNPTestFail(errBuf, errBufSize, "dragging did not highlight active edge(s)/corner");
            }
            BOOL isTopLeftCornerDrag = adjustments[i].dragEdges == (SNPMarkupResizeTop | SNPMarkupResizeLeft);
            if (isTopLeftCornerDrag) {
                if (fabs([handles snpTestCornerHandleAtIndex:0].opacity - 1.0f) > 0.01f ||
                    [handles snpTestCornerHandleAtIndex:1].opacity >= 0.5f ||
                    [handles snpTestCornerHandleAtIndex:2].opacity >= 0.5f ||
                    [handles snpTestCornerHandleAtIndex:3].opacity >= 0.5f) {
                    return SNPTestFail(errBuf, errBufSize, "corner drag did not emphasize active corner and dim others");
                }
            } else {
                if ([handles snpTestCornerHandleAtIndex:0].opacity >= 0.5f) {
                    return SNPTestFail(errBuf, errBufSize, "edge drag did not dim non-active corner handles");
                }
            }
            [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, adjustments[i].end)];
            if (!CGRectEqualToRect(canvas.imageRect, adjustments[i].expected)) {
                return SNPTestFail(errBuf, errBufSize, adjustments[i].failure);
            }
            if (!SNPTestBackdropAllCornersVisible(handles, YES) ||
                !SNPTestBackdropShowsOnlyHighlights(handles, adjustments[i].postHoverEdges) ||
                !SNPTestBackdropMidHandlesVisible(handles, adjustments[i].expectVerticalMid, adjustments[i].expectHorizontalMid)) {
                return SNPTestFail(errBuf, errBufSize, "post-drag handle visibility or hover restoration did not match resized rect");
            }
            CGRect unflippedRect = [backdrop convertRect:canvas.imageRect fromView:canvas];
            CGFloat maxOutset = SNPRegionHandleOutset + SNPRegionHandleHighContrastActiveThickness / 2.0 + 0.01;
            CGRect maxAllowedBounds = CGRectInset(unflippedRect, -maxOutset, -maxOutset);
            for (NSUInteger h = 0; h < 4; h++) {
                CAShapeLayer *corner = [handles snpTestCornerHandleAtIndex:h];
                CGRect cornerInk = CGRectInset(corner.frame, -corner.lineWidth * 0.5, -corner.lineWidth * 0.5);
                if (!CGRectContainsRect(maxAllowedBounds, cornerInk)) {
                    return SNPTestFail(errBuf, errBufSize, "corner handle protruded past the resize hit band");
                }
                CALayer *mid = [handles snpTestEdgeHandleAtIndex:h];
                if (!mid.hidden && !CGRectContainsRect(maxAllowedBounds, mid.frame)) {
                    return SNPTestFail(errBuf, errBufSize, "mid-edge handle protruded past the resize hit band");
                }
            }
            CGSize armSize = [handles snpTestCornerArmSize];
            BOOL isShortHoriz = armSize.width < SNPRegionHandleCornerArmLength - 0.1;
            if (isShortHoriz != adjustments[i].expectShortHorizArm || fabs(armSize.height - SNPRegionHandleCornerArmLength) > 0.01) {
                return SNPTestFail(errBuf, errBufSize, "corner arm shortening rule did not match resized dimensions");
            }
        }

        SNPReceiveRedactionResultsOnMain(scanID, SNPRedactionScanSourceCloud, results, NO);
        if (canvas.hasVisibleMarkup) {
            return SNPTestFail(errBuf, errBufSize, "a scan for the old crop applied marks after the region moved");
        }
        [controller confirm];
        if (frozenLayer.contents || otherFrozenLayer.contents) {
            return SNPTestFail(errBuf, errBufSize, "frozen layers still retain display images after confirmation");
        }
        if (![handles snpTestAllRegionHintsHidden]) {
            return SNPTestFail(errBuf, errBufSize, "resize hints were not hidden after confirmation");
        }
        CGImageRef finalCrop = (__bridge CGImageRef)output;
        if (outputAction != SNPMarkupActionCopyImage || !finalCrop ||
            CGImageGetWidth(finalCrop) != 75 || CGImageGetHeight(finalCrop) != 208 ||
            CGImageGetBytesPerRow(finalCrop) >= CGImageGetBytesPerRow((__bridge CGImageRef)frozen)) {
            return SNPTestFail(errBuf, errBufSize, "confirmation did not deliver the expected crop size");
        }
        NSData *pixels = CFBridgingRelease(CGDataProviderCopyData(CGImageGetDataProvider(finalCrop)));
        const uint8_t *rgba = pixels.bytes;
        if (pixels.length < 4 || rgba[0] != 0 || rgba[2] != 255) {
            return SNPTestFail(errBuf, errBufSize, "confirmation returned pixels from the old crop");
        }

        // Window/menu capture (no frozen images) must never show resize handles or hover highlights.
        if (!SNPShowMarkupEditor(panel, @[other], selection, nil,
                                 ^(SNPMarkupAction action, CGImageRef image, NSArray *outlines,
                                   NSArray *redactions, NSArray *texts, CGFloat imageShortSide, CGRect region) {
            outputAction = action;
            output = (__bridge id)image;
        })) {
            return SNPTestFail(errBuf, errBufSize, "could not open non-adjustable window/menu editor");
        }
        SNPSetMarkupImage(finalCrop);
        SNPMarkupToolbarView *windowToolbar = panel.contentView.subviews[3];
        if (windowToolbar.undoButton.nextKeyView != windowToolbar.recognizeTextButton) {
            return SNPTestFail(errBuf, errBufSize, "undo must lead directly to text recognition");
        }
        if (!windowToolbar.scrollButton.hidden) {
            return SNPTestFail(errBuf, errBufSize, "a window capture must not offer region scrolling");
        }
        [windowToolbar layoutSubtreeIfNeeded];
        CGFloat expectedWidth = SNPMarkupToolbarStandardWidth - SNPMarkupButtonSize - SNPMarkupToolbarButtonSpacing;
        CGFloat gap = NSMinX(windowToolbar.cancelButton.frame) - NSMaxX(windowToolbar.translateButton.frame);
        if (NSWidth(windowToolbar.frame) != expectedWidth || gap != 2 * SNPMarkupToolbarDividerSpacing + 1) {
            return SNPTestFail(errBuf, errBufSize, "window toolbar reserved space for the hidden scroll button");
        }
        SNPMarkupBackdropView *windowBackdrop = (SNPMarkupBackdropView *)panel.contentView.subviews.firstObject;
        SNPMarkupCanvasView *windowCanvas = panel.contentView.subviews[1];
        [windowCanvas mouseMoved:SNPTestRegionMouse(NSEventTypeMouseMoved, windowCanvas, NSMakePoint(40, 29))];
        if ([activeMarkupController canAdjustRegion] || ![[windowBackdrop snpTestRegionHandles] snpTestAllRegionHintsHidden]) {
            return SNPTestFail(errBuf, errBufSize, "window/menu capture must keep resize handles and highlights hidden");
        }
        if (![windowToolbar.confirmButton sendAction:windowToolbar.confirmButton.action to:windowToolbar.confirmButton.target] ||
            outputAction != SNPMarkupActionCopyImage || !output ||
            CGImageGetWidth((__bridge CGImageRef)output) != 75 || CGImageGetHeight((__bridge CGImageRef)output) != 208) {
            return SNPTestFail(errBuf, errBufSize, "copy action did not deliver the full screenshot");
        }
        return 0;
    } @finally {
        SNPCancelMarkupEditor();
    }
}

int SNPTestMarkupSizeBadge(char *errBuf, size_t errBufSize) {
    if (!SNPTestSelectionSizeBadge()) {
        return SNPTestFail(errBuf, errBufSize, "phase 1 selection size badge checks failed");
    }

    SNPTestRegionPanel *panel = [[SNPTestRegionPanel alloc] initWithContentRect:CGRectMake(0, 0, 400, 300)
        styleMask:NSWindowStyleMaskBorderless backing:NSBackingStoreBuffered defer:NO];
    CGColorSpaceRef space = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    CGContextRef context = CGBitmapContextCreate(NULL, 800, 600, 8, 0, space, (CGBitmapInfo)kCGImageAlphaPremultipliedLast);
    CGContextSetRGBFillColor(context, 0.2, 0.3, 0.4, 1);
    CGContextFillRect(context, CGRectMake(0, 0, 800, 600));
    id frozen = CFBridgingRelease(CGBitmapContextCreateImage(context));
    CGContextRelease(context);
    CGColorSpaceRelease(space);

    // 1. Mid-screen manual selection: badge stays outside above top-left, updates live on resize,
    //    and stays visible even while a markup tool is active/dragging.
    NSDictionary *images = @{@(panel.windowNumber): frozen};
    CGRect selection = CGRectMake(60, 120, 100, 80); // flipped y = 300 - (120 + 80) = 100, pixels = 200x160
    __block CGRect scrolledRegion = CGRectZero;
    if (!SNPShowMarkupEditor(panel, @[], selection, images,
                             ^(SNPMarkupAction action, CGImageRef image, NSArray *outlines,
                               NSArray *redactions, NSArray *texts, CGFloat imageShortSide, CGRect region) {
        if (action == SNPMarkupActionScroll && image && CGImageGetWidth(image) == 250 &&
            CGImageGetHeight(image) == 160 && !outlines.count && !redactions.count && !texts.count) {
            scrolledRegion = region;
        }
    })) {
        return SNPTestFail(errBuf, errBufSize, "could not open markup editor for size badge test");
    }

    @try {
        SNPMarkupController *controller = activeMarkupController;
        SNPMarkupCanvasView *canvas = panel.contentView.subviews[1];
        SNPMarkupToolbarView *toolbar = panel.contentView.subviews[3];
        CAAnimation *entrance = [toolbar.layer animationForKey:@"motion.toolbar"];
        if (!entrance || fabs(entrance.duration - (SNPReducedMotion() ? 0.12 : 0.4)) > 0.001 ||
            !CATransform3DIsIdentity(toolbar.layer.transform)) {
            return SNPTestFail(errBuf, errBufSize, "toolbar entrance changed final geometry or timing");
        }
        if (toolbar.scrollButton.hidden || toolbar.scrollButton.enabled) {
            return SNPTestFail(errBuf, errBufSize, "scroll must wait for the region image");
        }
        SNPSelectionSizeBadgeView *badge = (SNPSelectionSizeBadgeView *)panel.contentView.subviews[2];
        if (![badge isKindOfClass:SNPSelectionSizeBadgeView.class]) {
            return SNPTestFail(errBuf, errBufSize, "size badge subview missing in markup editor");
        }
        if (badge.hidden || ![badge.displayText isEqualToString:@"200 \u00D7 160"]) {
            return SNPTestFail(errBuf, errBufSize, "initial phase 2 badge did not show 200 x 160 before image arrived");
        }
        if (CGRectGetMaxY(badge.frame) > CGRectGetMinY(canvas.imageRect)) {
            return SNPTestFail(errBuf, errBufSize, "mid-screen badge should sit outside above the selection");
        }

        CGImageRef crop = SNPCopyDetachedRegionImage((__bridge CGImageRef)frozen, CGRectMake(120, 200, 200, 160));
        SNPSetMarkupImage(crop);
        CGImageRelease(crop);
        if (badge.hidden || ![badge.displayText isEqualToString:@"200 \u00D7 160"]) {
            return SNPTestFail(errBuf, errBufSize, "phase 2 badge did not preserve 200 x 160 after image arrived");
        }

        // Resize right edge +25pt (+50px) and verify live update during drag and after mouseUp.
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(160, 140))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(185, 140))];
        if (badge.hidden || ![badge.displayText isEqualToString:@"250 \u00D7 160"]) {
            return SNPTestFail(errBuf, errBufSize, "badge did not update live to 250 x 160 while resizing");
        }
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(185, 140))];
        if (badge.hidden || ![badge.displayText isEqualToString:@"250 \u00D7 160"]) {
            return SNPTestFail(errBuf, errBufSize, "badge did not keep 250 x 160 after committing resize");
        }

        if (!toolbar.scrollButton.enabled) {
            return SNPTestFail(errBuf, errBufSize, "resized region should allow scrolling");
        }
        if ([toolbar.layer animationForKey:@"motion.toolbar"]) {
            return SNPTestFail(errBuf, errBufSize, "drag must stop toolbar motion");
        }
        [toolbar.rectangleButton.cell setHighlighted:YES];
        CAAnimation *press = [toolbar.rectangleButton.layer animationForKey:@"motion.press"];
        [toolbar.rectangleButton.cell setHighlighted:NO];
        CAAnimation *releaseMotion = [toolbar.rectangleButton.layer animationForKey:@"motion.press"];
        if (SNPReducedMotion() ? (press || releaseMotion) :
            (!press || !releaseMotion || fabs(press.duration - 0.1) > 0.001 || fabs(releaseMotion.duration - 0.32) > 0.001)) {
            return SNPTestFail(errBuf, errBufSize, "button press/release did not honor motion policy");
        }
        [toolbar updateForActiveTool:SNPMarkupToolRectangle hasMarkup:NO];
        [toolbar updateForActiveTool:SNPMarkupToolCircle hasMarkup:NO];
        if (toolbar.rectangleButton.accentSelected || !toolbar.circleButton.accentSelected ||
            [toolbar.rectangleButton.layer animationForKey:@"motion.select"] ||
            [toolbar.rectangleButton.layer animationForKey:@"motion.deselect"] ||
            [toolbar.circleButton.layer animationForKey:@"motion.select"] ||
            [toolbar.circleButton.layer animationForKey:@"motion.deselect"]) {
            return SNPTestFail(errBuf, errBufSize, "primary tool switching must change color without animating either icon");
        }
        // Outside badge remains visible while dragging a rectangle annotation.
        [controller snpTestSetActiveTool:SNPMarkupToolRectangle];
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(80, 120))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(140, 160))];
        if (badge.hidden) {
            return SNPTestFail(errBuf, errBufSize, "outside size badge should stay visible while drawing markup");
        }
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(140, 160))];
        SNPMarkupOutline *original = canvas.outlinesForConfirmation.lastObject;
        // With a tool active, each axis stops independently at the drawn box.
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(60, 100))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(170, 110))];
        if (!CGRectEqualToRect(canvas.imageRect, CGRectMake(80, 110, 105, 70))) {
            return SNPTestFail(errBuf, errBufSize, "live resize must clamp just the constrained axis");
        }
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(60, 100))];
        // Resize with the rectangle tool still selected, then draw again inside.
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(185, 140))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(210, 140))];
        if (canvas.activeTool != SNPMarkupToolRectangle || !toolbar.rectangleButton.accentSelected ||
            toolbar.scrollButton.enabled || !CGRectEqualToRect(canvas.imageRect, CGRectMake(60, 100, 150, 80))) {
            return SNPTestFail(errBuf, errBufSize, "right-edge resize did not retain rectangle mode");
        }
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(156, 120))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(175, 150))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(175, 150))];
        SNPMarkupOutline *second = canvas.outlinesForConfirmation.lastObject;
        if (canvas.outlinesForConfirmation.count != 2 || second.strokeWidth != original.strokeWidth ||
            second.rgb != original.rgb || second.shape != original.shape) {
            return SNPTestFail(errBuf, errBufSize, "interior drag did not draw with the retained style");
        }
        [controller undoMarkupAction:nil];
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(210, 140))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(185, 140))];
        original = canvas.outlinesForConfirmation.lastObject;
        [controller snpTestSetActiveTool:SNPMarkupToolPen];
        NSPoint border = NSMakePoint(110, 120);
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, border)];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, border)];
        SNPMarkupStyleStripView *style = (id)[controller activeSecondaryStrip];
        if (!original || ![style isKindOfClass:SNPMarkupStyleStripView.class] || style.hidden ||
            !toolbar.rectangleButton.accentSelected || style.selectedStrokeWidth != original.strokeWidth ||
            style.selectedColorRGB != original.rgb || canvas.outlinesForConfirmation.lastObject != original) {
            return SNPTestFail(errBuf, errBufSize, "selecting a shape must reopen its style strip without editing it");
        }
        [controller snpTestSetActiveTool:SNPMarkupToolNone];
        [controller scrollCaptureAction:nil];
        if (toolbar.scrollButton.enabled || activeMarkupController != controller) {
            return SNPTestFail(errBuf, errBufSize, "scroll must not discard annotations");
        }
        [controller undoMarkupAction:nil];
        [controller scrollCaptureAction:nil];
        if (activeMarkupController || !CGRectEqualToRect(scrolledRegion, CGRectMake(60, 100, 125, 80))) {
            return SNPTestFail(errBuf, errBufSize, "scroll must use the final region in top-left display coordinates");
        }
    } @finally {
        SNPCancelMarkupEditor();
    }

    // 2. Fullscreen selection forces badge inside top-left: stays visible at rest, hides during markup drag,
    //    and reappears when drag ends.
    CGRect fullscreen = CGRectMake(0, 0, 400, 300);
    if (!SNPShowMarkupEditor(panel, @[], fullscreen, images,
                             ^(SNPMarkupAction action, CGImageRef image, NSArray *outlines,
                               NSArray *redactions, NSArray *texts, CGFloat imageShortSide, CGRect region) {
        (void)action; (void)image; (void)outlines; (void)redactions; (void)texts; (void)imageShortSide;
    })) {
        return SNPTestFail(errBuf, errBufSize, "could not open fullscreen markup editor for size badge test");
    }

    @try {
        SNPMarkupController *controller = activeMarkupController;
        SNPMarkupCanvasView *canvas = panel.contentView.subviews[1];
        SNPSelectionSizeBadgeView *badge = (SNPSelectionSizeBadgeView *)panel.contentView.subviews[2];
        CGImageRef crop = SNPCopyDetachedRegionImage((__bridge CGImageRef)frozen, CGRectMake(0, 0, 800, 600));
        SNPSetMarkupImage(crop);
        CGImageRelease(crop);

        if (badge.hidden || ![badge.displayText isEqualToString:@"800 \u00D7 600"]) {
            return SNPTestFail(errBuf, errBufSize, "fullscreen badge did not show 800 x 600");
        }
        if (!CGRectContainsRect(canvas.imageRect, badge.frame)) {
            return SNPTestFail(errBuf, errBufSize, "fullscreen badge should fall back inside the selection");
        }

        [controller snpTestSetActiveTool:SNPMarkupToolRectangle];
        if (badge.hidden) {
            return SNPTestFail(errBuf, errBufSize, "fullscreen badge should stay visible before drawing begins");
        }
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(40, 40))];
        if (!badge.hidden) {
            return SNPTestFail(errBuf, errBufSize, "inside-selection badge did not hide while drawing markup");
        }
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(120, 120))];
        NSEvent *rightClick = SNPTestRegionMouse(NSEventTypeRightMouseDown, canvas, NSMakePoint(120, 120));
        [canvas rightMouseDown:rightClick];
        if (activeMarkupController != controller) {
            return SNPTestFail(errBuf, errBufSize, "right-click discarded an in-progress rectangle");
        }
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(120, 120))];
        if (badge.hidden) {
            return SNPTestFail(errBuf, errBufSize, "inside-selection badge did not reappear after drawing ended");
        }
        SNPMarkupToolbarView *toolbar = panel.contentView.subviews[3];
        [canvas rightMouseDown:rightClick];
        [toolbar.cancelButton rightMouseDown:rightClick];
        [[controller activeSecondaryStrip] rightMouseDown:rightClick];
        if (activeMarkupController != controller || canvas.outlinesForConfirmation.count != 1) {
            return SNPTestFail(errBuf, errBufSize, "right-click on canvas or controls discarded a mark");
        }
        [canvas undoLastMarkup];
        [controller snpTestSetActiveTool:SNPMarkupToolText];
        [canvas beginNewTextEditingAtViewPoint:NSMakePoint(50, 50)];
        for (NSView *view in canvas.subviews) {
            if ([view isKindOfClass:SNPMarkupTextEditorView.class]) ((SNPMarkupTextEditorView *)view).string = @"draft";
        }
        [canvas rightMouseDown:rightClick];
        if (activeMarkupController != controller || !canvas.isEditingText) {
            return SNPTestFail(errBuf, errBufSize, "right-click discarded uncommitted text");
        }
        [canvas commitActiveTextEditing];
        [canvas deleteSelectedText];
        if (canvas.hasVisibleMarkup || !canvas.hasCommittedMarkup) {
            return SNPTestFail(errBuf, errBufSize, "expected an empty canvas with undo history");
        }
        [canvas rightMouseDown:rightClick];
        if (activeMarkupController) {
            return SNPTestFail(errBuf, errBufSize, "right-click should dismiss after deleting the last mark");
        }
        return 0;
    } @finally {
        SNPCancelMarkupEditor();
    }
}

@interface SNPTestKeyWindow : NSWindow
@end

@implementation SNPTestKeyWindow
- (BOOL)canBecomeKeyWindow { return YES; }
@end

typedef struct {
    BOOL valid;
    int minX;
    int maxX;
    int minY;
    int maxY;
    int pixelCount;
} SNPTestPixelBounds;

static SNPTestPixelBounds SNPTestEmptyPixelBounds(void) {
    SNPTestPixelBounds b = { NO, INT_MAX, -1, INT_MAX, -1, 0 };
    return b;
}

static void SNPTestIncludePixel(SNPTestPixelBounds *b, int x, int y) {
    b->valid = YES;
    if (x < b->minX) b->minX = x;
    if (x > b->maxX) b->maxX = x;
    if (y < b->minY) b->minY = y;
    if (y > b->maxY) b->maxY = y;
    b->pixelCount++;
}

static NSBitmapImageRep *SNPTestRenderViewToWhiteBitmap(NSView *view, NSSize size) {
    NSInteger w = (NSInteger)ceil(size.width);
    NSInteger h = (NSInteger)ceil(size.height);
    NSBitmapImageRep *rep = [[NSBitmapImageRep alloc] initWithBitmapDataPlanes:NULL
                                                                    pixelsWide:w
                                                                    pixelsHigh:h
                                                                 bitsPerSample:8
                                                               samplesPerPixel:4
                                                                      hasAlpha:YES
                                                                      isPlanar:NO
                                                                colorSpaceName:NSCalibratedRGBColorSpace
                                                                   bytesPerRow:0
                                                                  bitsPerPixel:0];
    rep.size = NSMakeSize(w, h);
    NSGraphicsContext *ctx = [NSGraphicsContext graphicsContextWithBitmapImageRep:rep];
    [NSGraphicsContext saveGraphicsState];
    [NSGraphicsContext setCurrentContext:ctx];
    [[NSColor whiteColor] setFill];
    NSRectFill(NSMakeRect(0, 0, w, h));
    [NSGraphicsContext restoreGraphicsState];
    [view cacheDisplayInRect:NSMakeRect(0, 0, w, h) toBitmapImageRep:rep];
    return rep;
}

static NSBitmapImageRep *SNPTestRenderEditorAtCanvasOrigin(SNPMarkupTextEditorView *editor, NSSize canvasSize) {
    NSInteger w = (NSInteger)ceil(canvasSize.width);
    NSInteger h = (NSInteger)ceil(canvasSize.height);
    NSBitmapImageRep *rep = [[NSBitmapImageRep alloc] initWithBitmapDataPlanes:NULL
                                                                    pixelsWide:w
                                                                    pixelsHigh:h
                                                                 bitsPerSample:8
                                                               samplesPerPixel:4
                                                                      hasAlpha:YES
                                                                      isPlanar:NO
                                                                colorSpaceName:NSCalibratedRGBColorSpace
                                                                   bytesPerRow:0
                                                                  bitsPerPixel:0];
    rep.size = NSMakeSize(w, h);
    NSGraphicsContext *ctx = [NSGraphicsContext graphicsContextWithBitmapImageRep:rep];
    [NSGraphicsContext saveGraphicsState];
    [NSGraphicsContext setCurrentContext:ctx];
    [[NSColor whiteColor] setFill];
    NSRectFill(NSMakeRect(0, 0, w, h));
    [NSGraphicsContext restoreGraphicsState];

    NSRect frame = editor.frame;
    NSBitmapImageRep *editorRep = SNPTestRenderViewToWhiteBitmap(editor, frame.size);
    [NSGraphicsContext saveGraphicsState];
    [NSGraphicsContext setCurrentContext:ctx];
    // Draw editorRep into flipped top-left position inside unflipped bitmap context.
    NSRect dst = NSMakeRect(NSMinX(frame), (CGFloat)h - NSMaxY(frame), NSWidth(frame), NSHeight(frame));
    [editorRep drawInRect:dst];
    [NSGraphicsContext restoreGraphicsState];
    return rep;
}

static void SNPTestMeasureActiveCanvasPixels(NSBitmapImageRep *fullRep,
                                             NSBitmapImageRep *editorOnlyRep,
                                             SNPTestPixelBounds *outBorder,
                                             SNPTestPixelBounds *outSelection,
                                             SNPTestPixelBounds *outInk) {
    SNPTestPixelBounds border = SNPTestEmptyPixelBounds();
    SNPTestPixelBounds sel = SNPTestEmptyPixelBounds();
    SNPTestPixelBounds ink = SNPTestEmptyPixelBounds();
    NSInteger w = fullRep.pixelsWide;
    NSInteger h = fullRep.pixelsHigh;
    const uint8_t *fullData = fullRep.bitmapData;
    const uint8_t *edData = editorOnlyRep.bitmapData;
    NSInteger fullBpr = fullRep.bytesPerRow;
    NSInteger edBpr = editorOnlyRep.bytesPerRow;
    for (NSInteger y = 0; y < h; y++) {
        const uint8_t *fpRow = fullData + y * fullBpr;
        const uint8_t *epRow = edData + y * edBpr;
        for (NSInteger x = 0; x < w; x++) {
            const uint8_t *fp = fpRow + x * 4;
            const uint8_t *ep = epRow + x * 4;
            int dr = abs((int)fp[0] - (int)ep[0]);
            int dg = abs((int)fp[1] - (int)ep[1]);
            int db = abs((int)fp[2] - (int)ep[2]);
            if (dr > 12 || dg > 12 || db > 12) {
                SNPTestIncludePixel(&border, (int)x, (int)y);
            }
            int er = ep[0], eg = ep[1], eb = ep[2];
            BOOL isWhite = (er > 246 && eg > 246 && eb > 246);
            BOOL isRedInk = (er > 165 && (er - eg) > 55 && (er - eb) > 45);
            if (isRedInk) {
                SNPTestIncludePixel(&ink, (int)x, (int)y);
            } else if (!isWhite) {
                // Any non-white, non-red-ink pixel painted by NSTextView during selectAll is selection highlight
                // (ignoring faint pink antialiased edge pixels of red ink on white).
                BOOL isPinkAntiAlias = (er >= eg + 8 && er >= eb + 8 && er > 180);
                if (!isPinkAntiAlias) {
                    SNPTestIncludePixel(&sel, (int)x, (int)y);
                }
            }
        }
    }
    if (outBorder) *outBorder = border;
    if (outSelection) *outSelection = sel;
    if (outInk) *outInk = ink;
}

static void SNPTestMeasureCommittedCanvasPixels(NSBitmapImageRep *rep,
                                                SNPTestPixelBounds *outBorder,
                                                SNPTestPixelBounds *outInk) {
    SNPTestPixelBounds border = SNPTestEmptyPixelBounds();
    SNPTestPixelBounds ink = SNPTestEmptyPixelBounds();
    NSInteger w = rep.pixelsWide;
    NSInteger h = rep.pixelsHigh;
    const uint8_t *data = rep.bitmapData;
    NSInteger bpr = rep.bytesPerRow;
    for (NSInteger y = 0; y < h; y++) {
        const uint8_t *row = data + y * bpr;
        for (NSInteger x = 0; x < w; x++) {
            const uint8_t *p = row + x * 4;
            int r = p[0], g = p[1], b = p[2];
            if (r > 246 && g > 246 && b > 246) continue;
            BOOL isRedInk = (r > 165 && (r - g) > 55 && (r - b) > 45);
            BOOL isIndigoBorder = (b > r + 15 && b > g + 15);
            if (isRedInk) {
                SNPTestIncludePixel(&ink, (int)x, (int)y);
            } else if (isIndigoBorder) {
                SNPTestIncludePixel(&border, (int)x, (int)y);
            }
        }
    }
    if (outBorder) *outBorder = border;
    if (outInk) *outInk = ink;
}

static int SNPTestTextPresentationGeometry(char *errBuf, size_t errBufSize) {
    NSSize canvasSize = NSMakeSize(760.0, 420.0);
    SNPTestKeyWindow *win = [[SNPTestKeyWindow alloc] initWithContentRect:NSMakeRect(-2400.0, -2400.0, canvasSize.width, canvasSize.height)
                                                                styleMask:NSWindowStyleMaskBorderless
                                                                  backing:NSBackingStoreBuffered
                                                                    defer:NO];
    win.appearance = [NSAppearance appearanceNamed:NSAppearanceNameAqua];
    SNPMarkupCanvasView *canvas = [[SNPMarkupCanvasView alloc] initWithFrame:NSMakeRect(0, 0, canvasSize.width, canvasSize.height)];
    canvas.appearance = win.appearance;
    canvas.imageRect = CGRectMake(30.0, 30.0, 700.0, 360.0);
    win.contentView = canvas;
    canvas.activeTool = SNPMarkupToolText;

    NSMutableArray<NSString *> *families = [NSMutableArray arrayWithObject:@""];
    NSArray<NSString *> *available = NSFontManager.sharedFontManager.availableFontFamilies;
    if ([available containsObject:@"Hiragino Sans"]) {
        [families addObject:@"Hiragino Sans"];
    }
    if ([available containsObject:@"PingFang SC"]) {
        [families addObject:@"PingFang SC"];
    }

    NSArray<NSNumber *> *sizes = @[@24.0, @72.0];
    NSArray<NSString *> *samples = @[@"啊舒服 12412", @"啊舒服撒发", @"Hello 世界\n第二行 gyp"];

    for (NSString *family in families) {
        for (NSNumber *sizeNum in sizes) {
            CGFloat fontSize = sizeNum.doubleValue;
            for (NSString *sample in samples) {
                [canvas applyTextFontFamilyChoice:family];
                [canvas applyTextFontSizeChoice:fontSize];
                [canvas applyTextColorChoice:0xEB3741];
                [canvas beginNewTextEditingAtViewPoint:CGPointMake(80.0, 120.0)];

                SNPMarkupTextEditorView *editor = nil;
                for (NSView *sub in canvas.subviews) {
                    if ([sub isKindOfClass:[SNPMarkupTextEditorView class]]) {
                        editor = (SNPMarkupTextEditorView *)sub;
                        break;
                    }
                }
                if (!editor) return SNPTestFail(errBuf, errBufSize, "text editor missing during geometry test");

                // Use a deterministic high-contrast blue selection color in offscreen non-active window
                // while still exercising NSTextView's native selection layout and painting pipeline.
                editor.selectedTextAttributes = @{
                    NSBackgroundColorAttributeName: [NSColor colorWithSRGBRed:0.40 green:0.70 blue:0.98 alpha:1.0],
                    NSForegroundColorAttributeName: [NSColor colorWithSRGBRed:0xEB / 255.0 green:0x37 / 255.0 blue:0x41 / 255.0 alpha:1.0],
                };
                // 1. Active edit (unselected, caret at end): verify caret & glyph containment.
                editor.string = sample;
                [editor didChangeText];
                [win makeFirstResponder:editor];
                editor.selectedRange = NSMakeRange(editor.string.length, 0);

                NSBitmapImageRep *unselectedFullRep = SNPTestRenderViewToWhiteBitmap(canvas, canvasSize);
                NSBitmapImageRep *unselectedEdRep = SNPTestRenderEditorAtCanvasOrigin(editor, canvasSize);
                SNPTestPixelBounds unselBorder, unselSel, unselInk;
                SNPTestMeasureActiveCanvasPixels(unselectedFullRep, unselectedEdRep, &unselBorder, &unselSel, &unselInk);
                (void)unselSel;

                // 2. Active edit (Select All): exercise native TextKit selection painting under border.
                [editor selectAll:nil];

                NSBitmapImageRep *fullRep = SNPTestRenderViewToWhiteBitmap(canvas, canvasSize);
                NSBitmapImageRep *edRep = SNPTestRenderEditorAtCanvasOrigin(editor, canvasSize);
                SNPTestPixelBounds border, sel, editInk;
                SNPTestMeasureActiveCanvasPixels(fullRep, edRep, &border, &sel, &editInk);

                const char *famName = family.length ? family.UTF8String : "System";
                const char *txtName = [sample stringByReplacingOccurrencesOfString:@"\n" withString:@"\\n"].UTF8String;

                if (!unselBorder.valid || !unselInk.valid || !border.valid || !sel.valid || !editInk.valid) {
                    char msg[256];
                    snprintf(msg, sizeof(msg), "missing rendered pixels for %s %.0f '%s' (uB=%d uI=%d border=%d sel=%d ink=%d)",
                             famName, fontSize, txtName, unselBorder.valid, unselInk.valid, border.valid, sel.valid, editInk.valid);
                    return SNPTestFail(errBuf, errBufSize, msg);
                }
                if (abs(editInk.minY - unselInk.minY) > 1 || abs(editInk.maxY - unselInk.maxY) > 1 ||
                    abs(editInk.minX - unselInk.minX) > 1 || abs(editInk.maxX - unselInk.maxX) > 1 ||
                    abs(border.minY - unselBorder.minY) > 1 || abs(border.maxY - unselBorder.maxY) > 1) {
                    char msg[256];
                    snprintf(msg, sizeof(msg),
                             "text or outline shifted when toggling select-all for %s %.0f '%s'",
                             famName, fontSize, txtName);
                    return SNPTestFail(errBuf, errBufSize, msg);
                }
                if (sel.minY <= border.minY || sel.maxY >= border.maxY ||
                    sel.minX <= border.minX || sel.maxX >= border.maxX) {
                    char msg[256];
                    snprintf(msg, sizeof(msg),
                             "selection highlight [%d..%d, %d..%d] escapes focus border [%d..%d, %d..%d] for %s %.0f '%s'",
                             sel.minX, sel.maxX, sel.minY, sel.maxY,
                             border.minX, border.maxX, border.minY, border.maxY,
                             famName, fontSize, txtName);
                    return SNPTestFail(errBuf, errBufSize, msg);
                }
                int topSelGap = sel.minY - border.minY;
                int botSelGap = border.maxY - sel.maxY;
                if (abs(topSelGap - botSelGap) > 2) {
                    char msg[256];
                    snprintf(msg, sizeof(msg),
                             "asymmetric selection-to-border vertical padding (top=%d bot=%d) for %s %.0f '%s'",
                             topSelGap, botSelGap, famName, fontSize, txtName);
                    return SNPTestFail(errBuf, errBufSize, msg);
                }
                if (editInk.minY < border.minY + 1 || editInk.maxY > border.maxY - 1) {
                    char msg[256];
                    snprintf(msg, sizeof(msg),
                             "glyph ink [%d..%d] touches/escapes focus border [%d..%d] for %s %.0f '%s'",
                             editInk.minY, editInk.maxY, border.minY, border.maxY,
                             famName, fontSize, txtName);
                    return SNPTestFail(errBuf, errBufSize, msg);
                }
                // Single-line mixed CJK+digits should sit intuitively centered inside the selection highlight and border.
                if ([sample isEqualToString:@"啊舒服 12412"]) {
                    int topInkGap = editInk.minY - border.minY;
                    int botInkGap = border.maxY - editInk.maxY;
                    int maxSkew = MAX(4, (int)ceil((border.maxY - border.minY) * 0.12));
                    if (abs(topInkGap - botInkGap) > maxSkew) {
                        char msg[256];
                        snprintf(msg, sizeof(msg),
                                 "glyphs poorly centered inside border (top=%d bot=%d, maxSkew=%d) for %s %.0f '%s'",
                                 topInkGap, botInkGap, maxSkew, famName, fontSize, txtName);
                        return SNPTestFail(errBuf, errBufSize, msg);
                    }
                }

                // Verify native caret / line fragment geometry (start & end) agrees with outline and stays contained.
                NSLayoutManager *lm = editor.layoutManager;
                [lm ensureLayoutForTextContainer:editor.textContainer];
                NSRange allGlyphs = [lm glyphRangeForTextContainer:editor.textContainer];
                NSRect startCaretRect = [lm boundingRectForGlyphRange:NSMakeRange(0, 1) inTextContainer:editor.textContainer];
                NSRect endCaretRect = [lm boundingRectForGlyphRange:NSMakeRange(NSMaxRange(allGlyphs) - 1, 1) inTextContainer:editor.textContainer];
                NSRect startCaretCanvas = [canvas convertRect:startCaretRect fromView:editor];
                NSRect endCaretCanvas = [canvas convertRect:endCaretRect fromView:editor];
                NSRect outlineInCanvas = [canvas convertRect:[editor focusOutlineRect] fromView:editor];
                if (NSMinY(startCaretCanvas) < NSMinY(outlineInCanvas) - 0.5 ||
                    NSMaxY(startCaretCanvas) > NSMaxY(outlineInCanvas) + 0.5 ||
                    NSMinY(endCaretCanvas) < NSMinY(outlineInCanvas) - 0.5 ||
                    NSMaxY(endCaretCanvas) > NSMaxY(outlineInCanvas) + 0.5) {
                    char msg[256];
                    snprintf(msg, sizeof(msg),
                             "caret/line rect [%.1f..%.1f]/[%.1f..%.1f] disagrees with focus outline [%.1f..%.1f] for %s %.0f '%s'",
                             NSMinY(startCaretCanvas), NSMaxY(startCaretCanvas),
                             NSMinY(endCaretCanvas), NSMaxY(endCaretCanvas),
                             NSMinY(outlineInCanvas), NSMaxY(outlineInCanvas),
                             famName, fontSize, txtName);
                    return SNPTestFail(errBuf, errBufSize, msg);
                }

                // Commit with Return and verify zero visible text jump & outline jump!
                [canvas commitActiveTextEditing];
                NSBitmapImageRep *commitRep = SNPTestRenderViewToWhiteBitmap(canvas, canvasSize);
                SNPTestPixelBounds commitBorder, commitInk;
                SNPTestMeasureCommittedCanvasPixels(commitRep, &commitBorder, &commitInk);
                if (!commitBorder.valid || !commitInk.valid) {
                    char msg[256];
                    snprintf(msg, sizeof(msg), "committed render missing pixels for %s %.0f '%s'",
                             famName, fontSize, txtName);
                    return SNPTestFail(errBuf, errBufSize, msg);
                }
                if (abs(commitInk.minY - editInk.minY) > 1 || abs(commitInk.maxY - editInk.maxY) > 1 ||
                    abs(commitInk.minX - editInk.minX) > 1 || abs(commitInk.maxX - editInk.maxX) > 1) {
                    char msg[256];
                    snprintf(msg, sizeof(msg),
                             "text jumped on commit: edit=[%d..%d, %d..%d] commit=[%d..%d, %d..%d] for %s %.0f '%s'",
                             editInk.minX, editInk.maxX, editInk.minY, editInk.maxY,
                             commitInk.minX, commitInk.maxX, commitInk.minY, commitInk.maxY,
                             famName, fontSize, txtName);
                    return SNPTestFail(errBuf, errBufSize, msg);
                }
                if (abs(commitBorder.minY - border.minY) > 1 || abs(commitBorder.maxY - border.maxY) > 1 ||
                    abs(commitBorder.minX - border.minX) > 1 || abs(commitBorder.maxX - border.maxX) > 1) {
                    char msg[256];
                    snprintf(msg, sizeof(msg),
                             "outline jumped on commit: edit=[%d..%d, %d..%d] commit=[%d..%d, %d..%d] for %s %.0f '%s'",
                             border.minX, border.maxX, border.minY, border.maxY,
                             commitBorder.minX, commitBorder.maxX, commitBorder.minY, commitBorder.maxY,
                             famName, fontSize, txtName);
                    return SNPTestFail(errBuf, errBufSize, msg);
                }

                // Verify flattened 2x Retina export aligns with committed canvas overlay.
                NSArray<SNPMarkupTextAnnotation *> *annotations = [canvas textAnnotationsForConfirmation];
                if (annotations.count != 1) {
                    return SNPTestFail(errBuf, errBufSize, "expected 1 committed annotation during geometry test");
                }
                size_t expW = (size_t)(CGRectGetWidth(canvas.imageRect) * 2.0);
                size_t expH = (size_t)(CGRectGetHeight(canvas.imageRect) * 2.0);
                CGColorSpaceRef sRGB = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
                CGContextRef expCtx = CGBitmapContextCreate(NULL, expW, expH, 8, 0, sRGB,
                                                            kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big);
                CGContextSetRGBFillColor(expCtx, 1.0, 1.0, 1.0, 1.0);
                CGContextFillRect(expCtx, CGRectMake(0, 0, expW, expH));
                BOOL drewExport = SNPDrawMarkupTextAnnotations(expCtx, sRGB, CGSizeMake(expW, expH), 2.0, annotations);
                CGColorSpaceRelease(sRGB);
                if (!drewExport) {
                    CGContextRelease(expCtx);
                    return SNPTestFail(errBuf, errBufSize, "SNPDrawMarkupTextAnnotations failed during geometry test");
                }
                const uint8_t *expData = CGBitmapContextGetData(expCtx);
                size_t expBpr = CGBitmapContextGetBytesPerRow(expCtx);
                SNPTestPixelBounds expInk = SNPTestEmptyPixelBounds();
                for (size_t y = 0; y < expH; y++) {
                    const uint8_t *row = expData + y * expBpr;
                    for (size_t x = 0; x < expW; x++) {
                        const uint8_t *p = row + x * 4;
                        if (p[0] > 165 && ((int)p[0] - (int)p[1]) > 55 && ((int)p[0] - (int)p[2]) > 45) {
                            SNPTestIncludePixel(&expInk, (int)x, (int)y);
                        }
                    }
                }
                CGContextRelease(expCtx);
                if (!expInk.valid) {
                    return SNPTestFail(errBuf, errBufSize, "flattened export produced no red ink pixels");
                }
                // Convert 2x export coords back to canvas point coords (+imageRect.origin).
                double expMinX = expInk.minX / 2.0 + CGRectGetMinX(canvas.imageRect);
                double expMaxX = expInk.maxX / 2.0 + CGRectGetMinX(canvas.imageRect);
                double expMinY = expInk.minY / 2.0 + CGRectGetMinY(canvas.imageRect);
                double expMaxY = expInk.maxY / 2.0 + CGRectGetMinY(canvas.imageRect);
                if (fabs(expMinY - commitInk.minY) > 1.5 || fabs(expMaxY - commitInk.maxY) > 1.5 ||
                    fabs(expMinX - commitInk.minX) > 1.5 || fabs(expMaxX - commitInk.maxX) > 1.5) {
                    char msg[256];
                    snprintf(msg, sizeof(msg),
                             "export misaligned with committed overlay: exp=[%.1f..%.1f, %.1f..%.1f] commit=[%d..%d, %d..%d] for %s %.0f '%s'",
                             expMinX, expMaxX, expMinY, expMaxY,
                             commitInk.minX, commitInk.maxX, commitInk.minY, commitInk.maxY,
                             famName, fontSize, txtName);
                    return SNPTestFail(errBuf, errBufSize, msg);
                }

                // Re-enter edit mode on the committed annotation and verify zero jump.
                [canvas snpTestBeginReEditSelectedText];
                NSBitmapImageRep *reeditFullRep = SNPTestRenderViewToWhiteBitmap(canvas, canvasSize);
                NSBitmapImageRep *reeditEdRep = SNPTestRenderEditorAtCanvasOrigin(editor, canvasSize);
                SNPTestPixelBounds reeditBorder, reeditSel, reeditInk;
                SNPTestMeasureActiveCanvasPixels(reeditFullRep, reeditEdRep, &reeditBorder, &reeditSel, &reeditInk);
                (void)reeditSel;
                if (!reeditBorder.valid || !reeditInk.valid ||
                    abs(reeditInk.minY - commitInk.minY) > 1 || abs(reeditInk.maxY - commitInk.maxY) > 1 ||
                    abs(reeditBorder.minY - commitBorder.minY) > 1 || abs(reeditBorder.maxY - commitBorder.maxY) > 1) {
                    char msg[256];
                    snprintf(msg, sizeof(msg),
                             "re-edit shifted text or outline for %s %.0f '%s'",
                             famName, fontSize, txtName);
                    return SNPTestFail(errBuf, errBufSize, msg);
                }
                [canvas cancelActiveTextEditing];
                [canvas deleteSelectedText];
            }
        }
    }

    // Trailing newline must stay horizontally snug (never exploding to full image width) while expanding height for line 2.
    [canvas applyTextFontFamilyChoice:[available containsObject:@"Hiragino Sans"] ? @"Hiragino Sans" : @""];
    [canvas applyTextFontSizeChoice:72.0];
    [canvas applyTextColorChoice:0xEB3741];
    [canvas beginNewTextEditingAtViewPoint:CGPointMake(80.0, 120.0)];
    SNPMarkupTextEditorView *editor = nil;
    for (NSView *sub in canvas.subviews) {
        if ([sub isKindOfClass:[SNPMarkupTextEditorView class]]) {
            editor = (SNPMarkupTextEditorView *)sub;
            break;
        }
    }
    editor.string = @"啊舒服";
    [editor didChangeText];
    CGFloat singleLineW = NSWidth(editor.frame);
    CGFloat singleLineH = NSHeight(editor.frame);
    editor.string = @"啊舒服\n";
    [editor didChangeText];
    if (NSWidth(editor.frame) > singleLineW + 4.0) {
        char msg[256];
        snprintf(msg, sizeof(msg), "trailing newline exploded editor width from %.1f to %.1f", singleLineW, NSWidth(editor.frame));
        return SNPTestFail(errBuf, errBufSize, msg);
    }
    if (NSHeight(editor.frame) < singleLineH * 1.8) {
        char msg[256];
        snprintf(msg, sizeof(msg), "trailing newline failed to grow editor height (single=%.1f trailing=%.1f)", singleLineH, NSHeight(editor.frame));
        return SNPTestFail(errBuf, errBufSize, msg);
    }
    // IME marked text must also stay contained inside focus outline.
    [editor setMarkedText:@"ashufu" selectedRange:NSMakeRange(6, 0) replacementRange:NSMakeRange(NSNotFound, 0)];
    [editor.layoutManager ensureLayoutForTextContainer:editor.textContainer];
    NSRect imeRect = [editor.layoutManager boundingRectForGlyphRange:[editor.layoutManager glyphRangeForTextContainer:editor.textContainer]
                                                     inTextContainer:editor.textContainer];
    NSRect imeOutline = [editor focusOutlineRect];
    if (NSMinY(imeRect) < NSMinY(imeOutline) - 0.5 || NSMaxY(imeRect) > NSMaxY(imeOutline) + 0.5) {
        return SNPTestFail(errBuf, errBufSize, "IME marked text rect escapes focus outline");
    }
    [editor unmarkText];
    [canvas cancelActiveTextEditing];

    // Clipping near bottom-right corner must keep editor bounds inside imageRect and match committed outline.
    [canvas applyTextFontFamilyChoice:[available containsObject:@"Hiragino Sans"] ? @"Hiragino Sans" : @""];
    [canvas applyTextFontSizeChoice:72.0];
    [canvas applyTextColorChoice:0xEB3741];
    [canvas beginNewTextEditingAtViewPoint:CGPointMake(CGRectGetMaxX(canvas.imageRect) - 100.0,
                                                       CGRectGetMaxY(canvas.imageRect) - 40.0)];
    editor.string = @"裁剪\n第二行\n第三行";
    [editor didChangeText];
    NSRect clippedEditFrame = editor.frame;
    if (NSMaxX(clippedEditFrame) > CGRectGetMaxX(canvas.imageRect) + 0.5 ||
        NSMaxY(clippedEditFrame) > CGRectGetMaxY(canvas.imageRect) + 0.5) {
        return SNPTestFail(errBuf, errBufSize, "clipped active text editor overflowed imageRect");
    }
    [canvas commitActiveTextEditing];
    [canvas deleteSelectedText];

    [NSUserDefaults.standardUserDefaults removeObjectForKey:SNPMarkupTextStyleKey];
    [NSUserDefaults.standardUserDefaults removeObjectForKey:@"SnipTickRecentTextFontFamilies"];
    return 0;
}

static int SNPTestPathMarkup(char *errBuf, size_t errBufSize) {
    SNPMarkupCanvasView *canvas = [[SNPMarkupCanvasView alloc] initWithFrame:NSMakeRect(0,0,300,200)];
    canvas.imageRect = CGRectMake(10,10,200,100);
    canvas.activeTool = SNPMarkupToolLine;
    canvas.lineType = SNPMarkupShapeArrow;
    void (^drag)(NSPoint, NSPoint) = ^(NSPoint start, NSPoint end) {
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, start)];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, end)];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, end)];
    };
    drag(NSMakePoint(190,40), NSMakePoint(30,40));
    SNPMarkupPath *first = (id)canvas.outlinesForConfirmation.lastObject;
    if (first.shape != SNPMarkupShapeArrow || first.points.firstObject.pointValue.x != 0.9 ||
        first.points.lastObject.pointValue.x != 0.1)
        return SNPTestFail(errBuf, errBufSize, "horizontal arrow lost direction");
    CGRect arrowInk = [canvas visibleMarkupBounds];
    CGFloat wing = (10 + 4 * first.strokeWidth) * 0.46;
    if (fabs(CGRectGetMinY(arrowInk) - (40 - wing)) > 0.001 ||
        fabs(CGRectGetMaxY(arrowInk) - (40 + wing)) > 0.001)
        return SNPTestFail(errBuf, errBufSize, "resize bounds must include the full arrowhead");
    // The endpoint hit area extends beyond the visible square.
    drag(NSMakePoint(30,47), NSMakePoint(30,87));
    SNPMarkupPath *edited = (id)canvas.outlinesForConfirmation.lastObject;
    if (canvas.outlinesForConfirmation.count != 1 || edited.points.lastObject.pointValue.y != 0.7)
        return SNPTestFail(errBuf, errBufSize, "tip drag must preserve grab offset");
    [canvas undoLastMarkup];
    if (canvas.outlinesForConfirmation.lastObject != first)
        return SNPTestFail(errBuf, errBufSize, "endpoint undo did not restore original path");
    drag(NSMakePoint(110,40), NSMakePoint(110,60));
    canvas.lineType = SNPMarkupShapeDoubleArrow;
    SNPMarkupPath *moved = (id)canvas.outlinesForConfirmation.lastObject;
    if (moved.shape != SNPMarkupShapeDoubleArrow || moved.points.firstObject.pointValue.y != 0.5 ||
        moved.points.lastObject.pointValue.y != 0.5 || ![canvas deleteSelectedOutline] || canvas.hasVisibleMarkup)
        return SNPTestFail(errBuf, errBufSize, "move, restyle or delete arrow failed");
    [canvas undoLastMarkup];
    canvas.activeTool = SNPMarkupToolPen;
    [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown,canvas,NSMakePoint(20,20))];
    [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged,canvas,NSMakePoint(50,70))];
    [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp,canvas,NSMakePoint(90,20))];
    SNPMarkupPath *pen = (id)canvas.outlinesForConfirmation.lastObject;
    if (pen.shape != SNPMarkupShapePen || pen.points.count != 3)
        return SNPTestFail(errBuf, errBufSize, "freehand stroke lost samples");
    canvas.activeTool = SNPMarkupToolNone;
    if ([canvas canvasCursorAtPoint:NSMakePoint(20,20)] != NSCursor.openHandCursor ||
        [canvas canvasCursorAtPoint:NSMakePoint(120,60)] != NSCursor.openHandCursor ||
        [canvas canvasCursorAtPoint:NSMakePoint(120,95)] != NSCursor.arrowCursor ||
        [canvas deleteSelectedOutline])
        return SNPTestFail(errBuf, errBufSize, "path hover must indicate movability without selecting");
    drag(NSMakePoint(20,20), NSMakePoint(20,20));
    NSPoint corner = NSMakePoint(12,12);
    [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, corner)];
    [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(168,12))];
    SNPMarkupPath *flipped = (id)canvas.outlinesForConfirmation.lastObject;
    if ([canvas activeOutlineEdges] != (SNPMarkupResizeRight | SNPMarkupResizeTop) ||
        fabs(flipped.points.firstObject.pointValue.x - 0.75) > 0.0001 ||
        fabs(flipped.points[1].pointValue.x - 0.60) > 0.0001 ||
        fabs(flipped.points.lastObject.pointValue.x - 0.40) > 0.0001)
        return SNPTestFail(errBuf, errBufSize, "pen samples must mirror horizontally across the fixed edge");
    [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, corner)];
    if (canvas.outlinesForConfirmation.lastObject != pen)
        return SNPTestFail(errBuf, errBufSize, "dragging back must restore the original pen samples");
    [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(168,103))];
    flipped = (id)canvas.outlinesForConfirmation.lastObject;
    if (flipped.strokeWidth != pen.strokeWidth || flipped.rgb != pen.rgb ||
        fabs(flipped.points.firstObject.pointValue.y - 0.85) > 0.0001 ||
        fabs(flipped.points[1].pointValue.y - 0.60) > 0.0001 ||
        fabs(flipped.points[1].pointValue.x - 0.60) > 0.0001)
        return SNPTestFail(errBuf, errBufSize, "corner crossing must mirror both axes and preserve pen style");
    [canvas undoLastMarkup];
    if (canvas.outlinesForConfirmation.lastObject != pen)
        return SNPTestFail(errBuf, errBufSize, "reverse pen resize must undo in one step");
    drag(NSMakePoint(20,20), NSMakePoint(20,20));
    drag(NSMakePoint(98,78), NSMakePoint(168,103));
    SNPMarkupPath *scaled = (id)canvas.outlinesForConfirmation.lastObject;
    if (canvas.activeTool != SNPMarkupToolPen || scaled.points.count != 3 ||
        scaled.strokeWidth != pen.strokeWidth || scaled.rgb != pen.rgb ||
        fabs(scaled.points[1].pointValue.x - 0.35) > 0.0001 ||
        fabs(scaled.points[1].pointValue.y - 0.85) > 0.0001)
        return SNPTestFail(errBuf, errBufSize, "pen scaling must transform each sample and preserve ink");
    canvas.strokeColorRGB = pen.rgb ^ 0xffffff;
    SNPMarkupPath *recolored = (id)canvas.outlinesForConfirmation.lastObject;
    if (recolored.rgb == pen.rgb || ![recolored.points isEqual:scaled.points])
        return SNPTestFail(errBuf, errBufSize, "restyling a pen stroke must preserve its points");
    [canvas undoLastMarkup];
    [canvas undoLastMarkup];
    if (canvas.outlinesForConfirmation.lastObject != pen)
        return SNPTestFail(errBuf, errBufSize, "resize and color must undo separately");
    drag(NSMakePoint(20,20), NSMakePoint(209,109));
    SNPMarkupPath *shifted = (id)canvas.outlinesForConfirmation.lastObject;
    if (shifted.points.count != 3 || fabs(shifted.points.lastObject.pointValue.x - 1) > 0.0001 ||
        fabs(shifted.points[1].pointValue.y - 1) > 0.0001 ||
        fabs(shifted.points.firstObject.pointValue.x - 0.65) > 0.0001)
        return SNPTestFail(errBuf, errBufSize, "freehand drag must clamp the whole stroke");
    if (![canvas deleteSelectedOutline] || canvas.outlinesForConfirmation.lastObject != moved)
        return SNPTestFail(errBuf, errBufSize, "delete must affect only the selected stroke");
    [canvas undoLastMarkup];
    if (canvas.outlinesForConfirmation.lastObject != shifted)
        return SNPTestFail(errBuf, errBufSize, "undo delete must restore moved stroke");
    [canvas undoLastMarkup];
    if (canvas.outlinesForConfirmation.lastObject != pen)
        return SNPTestFail(errBuf, errBufSize, "undo drag must restore every sample");
    [canvas undoLastMarkup];
    if (canvas.outlinesForConfirmation.count != 1 || canvas.outlinesForConfirmation.lastObject != moved)
        return SNPTestFail(errBuf, errBufSize, "undo must remove exactly one freehand stroke");
    for (NSNumber *tool in @[@(SNPMarkupToolRectangle), @(SNPMarkupToolCircle)]) {
        canvas.activeTool = tool.integerValue;
        drag(NSMakePoint(30,20), NSMakePoint(150,90));
        SNPMarkupOutline *shape = canvas.outlinesForConfirmation.lastObject;
        canvas.activeTool = SNPMarkupToolPen;
        if ([canvas canvasCursorAtPoint:NSMakePoint(90,20)] != NSCursor.openHandCursor ||
            [canvas canvasCursorAtPoint:NSMakePoint(90,40)] != NSCursor.crosshairCursor)
            return SNPTestFail(errBuf, errBufSize, "only the visible outline should offer a grab cursor");
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(90,20))];
        if ([canvas canvasCursorAtPoint:NSMakePoint(110,30)] != NSCursor.closedHandCursor)
            return SNPTestFail(errBuf, errBufSize, "grabbed outline should keep a closed hand");
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(110,30))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(110,30))];
        if ([canvas canvasCursorAtPoint:NSMakePoint(110,30)] != NSCursor.openHandCursor)
            return SNPTestFail(errBuf, errBufSize, "release must restore hover cursor");
        SNPMarkupOutline *translated = canvas.outlinesForConfirmation.lastObject;
        if (canvas.outlinesForConfirmation.count != 2 || translated.shape != shape.shape ||
            !CGSizeEqualToSize(translated.bounds.size, shape.bounds.size) ||
            fabs(translated.bounds.origin.x - 0.2) > 0.0001 || fabs(translated.bounds.origin.y - 0.2) > 0.0001)
            return SNPTestFail(errBuf, errBufSize, "cross-tool outline drag must preserve size");
        if (canvas.activeTool != tool.integerValue || canvas.strokeWidth != translated.strokeWidth ||
            canvas.strokeColorRGB != translated.rgb)
            return SNPTestFail(errBuf, errBufSize, "selection must restore the shape tool and ink");
        SNPBoxGrip grips[8];
        SNPBoxGrips([canvas outlineBox:translated], grips);
        for (int g = 0; g < 8; g++) {
            if ([canvas outlineHandleAtPoint:grips[g].center] != grips[g].edges)
                return SNPTestFail(errBuf, errBufSize, "selection grip hit test must match drawing");
        }
        // Cross one axis, then both, then drag back without releasing the corner.
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, grips[3].center)];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(22,88))];
        if ([canvas activeOutlineEdges] != (SNPMarkupResizeLeft | SNPMarkupResizeBottom))
            return SNPTestFail(errBuf, errBufSize, "corner cursor must flip after crossing one axis");
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(22,12))];
        CGRect reversed = canvas.outlinesForConfirmation.lastObject.bounds;
        if ([canvas activeOutlineEdges] != (SNPMarkupResizeLeft | SNPMarkupResizeTop) ||
            fabs(reversed.origin.x - 0.1) > 0.0001 || fabs(reversed.origin.y - 0.1) > 0.0001 ||
            fabs(CGRectGetMaxX(reversed) - 0.2) > 0.0001 || fabs(CGRectGetMaxY(reversed) - 0.2) > 0.0001)
            return SNPTestFail(errBuf, errBufSize, "reverse corner drag must preserve the opposite anchor");
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, grips[3].center)];
        if (canvas.outlinesForConfirmation.lastObject != translated)
            return SNPTestFail(errBuf, errBufSize, "returning to the starting grip must preserve original geometry");
        drag(grips[7].center, NSMakePoint(250, 25));
        SNPMarkupOutline *wider = canvas.outlinesForConfirmation.lastObject;
        if (fabs(CGRectGetMaxX(wider.bounds) - 1) > 0.0001 ||
            fabs(wider.bounds.size.height - translated.bounds.size.height) > 0.0001 ||
            !CGPointEqualToPoint(wider.bounds.origin, translated.bounds.origin))
            return SNPTestFail(errBuf, errBufSize, "edge resize must clamp width without changing height");
        drag(NSMakePoint(42,22), NSMakePoint(62,32));
        SNPMarkupOutline *smaller = canvas.outlinesForConfirmation.lastObject;
        if (fabs(smaller.bounds.origin.x - 0.3) > 0.0001 || fabs(smaller.bounds.origin.y - 0.3) > 0.0001 ||
            fabs(CGRectGetMaxX(smaller.bounds) - 1) > 0.0001 || fabs(CGRectGetMaxY(smaller.bounds) - 0.9) > 0.0001)
            return SNPTestFail(errBuf, errBufSize, "corner resize must anchor the opposite corner");
        canvas.strokeWidth = smaller.strokeWidth + 1;
        if (canvas.outlinesForConfirmation.lastObject.strokeWidth != smaller.strokeWidth + 1 ||
            canvas.outlinesForConfirmation.firstObject != moved)
            return SNPTestFail(errBuf, errBufSize, "width must affect only the selected shape");
        [canvas undoLastMarkup];
        [canvas undoLastMarkup];
        [canvas undoLastMarkup];
        if (canvas.outlinesForConfirmation.lastObject != translated)
            return SNPTestFail(errBuf, errBufSize, "undo must restore shape geometry and ink");
        drag(NSMakePoint(110,30), NSMakePoint(110,30));
        drag(grips[6].center, NSMakePoint(198,65));
        CGRect crossed = canvas.outlinesForConfirmation.lastObject.bounds;
        if (fabs(crossed.origin.x - 0.8) > 0.0001 || fabs(crossed.size.width - 0.1) > 0.0001 ||
            crossed.origin.y != translated.bounds.origin.y || crossed.size.height != translated.bounds.size.height)
            return SNPTestFail(errBuf, errBufSize, "left grip must resize beyond the right edge");
        [canvas undoLastMarkup];
        if (canvas.outlinesForConfirmation.lastObject != translated)
            return SNPTestFail(errBuf, errBufSize, "a reverse resize must undo in a single step");
        canvas.activeTool = SNPMarkupToolNone;
        drag(NSMakePoint(110,30), NSMakePoint(110,30));
        drag(NSMakePoint(110,80), NSMakePoint(110,80));
        if ([canvas deleteSelectedOutline])
            return SNPTestFail(errBuf, errBufSize, "empty interior must deselect");
        drag(NSMakePoint(110,30), NSMakePoint(110,30));
        if (![canvas deleteSelectedOutline] || canvas.outlinesForConfirmation.lastObject != moved)
            return SNPTestFail(errBuf, errBufSize, "click and delete must preserve underlying arrow");
    }
    SNPMarkupStyleStripView *strip = [[SNPMarkupStyleStripView alloc] initWithFrame:NSZeroRect];
    [strip updateForActiveTool:SNPMarkupToolLine];
    for (NSInteger i = 0; i < 3; i++) {
        SNPMarkupIconButton *choice = strip.lineButtons[i];
        [choice sendAction:choice.action to:choice.target];
        for (SNPMarkupIconButton *button in strip.lineButtons) {
            if (!button.colorOnlySelection)
                return SNPTestFail(errBuf, errBufSize, "line type switching must not scale the icons");
            BOOL selected = button == choice;
            if (button.accentSelected != selected || (button.state == NSControlStateValueOn) != selected ||
                button.buttonRole != SNPMarkupButtonRoleToggleAccent || ![strip.focusableControls containsObject:button])
                return SNPTestFail(errBuf, errBufSize, "line type must use exclusive accent selection");
        }
        NSImage *icon = choice.image;
        if (!icon) return SNPTestFail(errBuf, errBufSize, "missing line icon");
        NSBitmapImageRep *bitmap = SNPToolbarBitmap(icon, 2);
        CGRect ink = SNPToolbarInkBounds(bitmap);
        if (ink.size.width != 26 || ink.size.height != 26)
            return SNPTestFail(errBuf, errBufSize, "line style icons must measure 13 pt at 2x");
        if (choice.tag == SNPMarkupShapeDoubleArrow) {
            // At 2x, sample the shaft and both wings at each outer corner.
            for (NSValue *sample in @[[NSValue valueWithPoint:NSMakePoint(23, 24)],
                                      [NSValue valueWithPoint:NSMakePoint(12, 28)],
                                      [NSValue valueWithPoint:NSMakePoint(19, 35)],
                                      [NSValue valueWithPoint:NSMakePoint(35, 19)],
                                      [NSValue valueWithPoint:NSMakePoint(28, 12)]]) {
                NSPoint pt = sample.pointValue;
                if ([bitmap colorAtX:pt.x y:pt.y].alphaComponent < 0.5)
                    return SNPTestFail(errBuf, errBufSize, "double arrow must point outward on a continuous shaft");
            }
        }
    }
    [strip updateForActiveTool:SNPMarkupToolPen];
    if ([strip.focusableControls containsObject:strip.lineButtons.firstObject]) return SNPTestFail(errBuf, errBufSize, "line styles visible for pen");
    SNPMarkupRedactionStripView *redaction = [[SNPMarkupRedactionStripView alloc] initWithFrame:NSZeroRect];
    SNPMarkupTextStyleStripView *text = [[SNPMarkupTextStyleStripView alloc] initWithFrame:NSZeroRect];
    NSUInteger toggles = 0;
    for (NSView *view in [redaction.focusableControls arrayByAddingObjectsFromArray:text.focusableControls]) {
        if (![view isKindOfClass:SNPMarkupIconButton.class]) continue;
        SNPMarkupIconButton *button = (SNPMarkupIconButton *)view;
        if (button.buttonRole != SNPMarkupButtonRoleToggleAccent) continue;
        if (!button.colorOnlySelection)
            return SNPTestFail(errBuf, errBufSize, "redaction and text selection must not scale buttons");
        toggles++;
    }
    if (toggles != 4) return SNPTestFail(errBuf, errBufSize, "expected mosaic, solid, font and size buttons");
    return 0;
}

static BOOL SNPTestExportPixelIsColor(const uint8_t *rgba, size_t bpr, size_t width, size_t height,
                                      int x, int y, uint8_t r, uint8_t g, uint8_t b, int tol) {
    if (x < 0 || y < 0 || (size_t)x >= width || (size_t)y >= height) return NO;
    const uint8_t *px = rgba + (size_t)y * bpr + (size_t)x * 4;
    return abs((int)px[0] - (int)r) <= tol &&
           abs((int)px[1] - (int)g) <= tol &&
           abs((int)px[2] - (int)b) <= tol;
}

static int SNPTestMarkupReviewRegressions(char *errBuf, size_t errBufSize) {
    // 1. Four-edge flush reverse resize must stay pinned at minimum without bouncing outward or flipping.
    {
        SNPMarkupCanvasView *canvas = [[SNPMarkupCanvasView alloc] initWithFrame:NSMakeRect(0, 0, 300, 200)];
        canvas.imageRect = CGRectMake(10, 10, 200, 100);
        void (^drag)(NSPoint, NSPoint) = ^(NSPoint s, NSPoint e) {
            [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, s)];
            [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, e)];
            [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, e)];
        };
        const CGFloat minW = SNPMarkupMinDragPoints / 200.0;
        const CGFloat minH = SNPMarkupMinDragPoints / 100.0;
        struct {
            NSPoint a, b, pick, target;
            int gripIndex;
            SNPMarkupResizeEdges wantEdges;
            CGRect wantBounds;
            const char *label;
        } cases[4] = {
            // Left flush: pull right grip far left past x=0.
            { NSMakePoint(10, 30), NSMakePoint(90, 70), NSMakePoint(50, 30), NSMakePoint(-80, 50),
              7, SNPMarkupResizeRight, CGRectMake(0.0, 0.2, minW, 0.4), "left-edge flush reverse resize bounced" },
            // Right flush: pull left grip far right past x=1.
            { NSMakePoint(130, 30), NSMakePoint(210, 70), NSMakePoint(170, 30), NSMakePoint(320, 50),
              6, SNPMarkupResizeLeft, CGRectMake(1.0 - minW, 0.2, minW, 0.4), "right-edge flush reverse resize bounced" },
            // Top flush: pull bottom grip far up past y=0.
            { NSMakePoint(50, 10), NSMakePoint(130, 50), NSMakePoint(90, 10), NSMakePoint(90, -80),
              5, SNPMarkupResizeBottom, CGRectMake(0.2, 0.0, 0.4, minH), "top-edge flush reverse resize bounced" },
            // Bottom flush: pull top grip far down past y=1.
            { NSMakePoint(50, 70), NSMakePoint(130, 110), NSMakePoint(90, 70), NSMakePoint(90, 220),
              4, SNPMarkupResizeTop, CGRectMake(0.2, 1.0 - minH, 0.4, minH), "bottom-edge flush reverse resize bounced" },
        };
        for (int i = 0; i < 4; i++) {
            canvas.activeTool = SNPMarkupToolRectangle;
            drag(cases[i].a, cases[i].b);
            drag(cases[i].pick, cases[i].pick);
            SNPBoxGrip grips[8];
            SNPBoxGrips([canvas outlineBox:canvas.outlinesForConfirmation.lastObject], grips);
            [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, grips[cases[i].gripIndex].center)];
            [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, cases[i].target)];
            CGRect live = canvas.outlinesForConfirmation.lastObject.bounds;
            if ([canvas activeOutlineEdges] != cases[i].wantEdges ||
                fabs(live.origin.x - cases[i].wantBounds.origin.x) > 0.0001 ||
                fabs(live.origin.y - cases[i].wantBounds.origin.y) > 0.0001 ||
                fabs(live.size.width - cases[i].wantBounds.size.width) > 0.0001 ||
                fabs(live.size.height - cases[i].wantBounds.size.height) > 0.0001) {
                return SNPTestFail(errBuf, errBufSize, cases[i].label);
            }
            [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, cases[i].target)];
            CGRect committed = canvas.outlinesForConfirmation.lastObject.bounds;
            if (fabs(committed.origin.x - cases[i].wantBounds.origin.x) > 0.0001 ||
                fabs(committed.origin.y - cases[i].wantBounds.origin.y) > 0.0001 ||
                fabs(committed.size.width - cases[i].wantBounds.size.width) > 0.0001 ||
                fabs(committed.size.height - cases[i].wantBounds.size.height) > 0.0001) {
                return SNPTestFail(errBuf, errBufSize, cases[i].label);
            }
            if (![canvas deleteSelectedOutline]) {
                return SNPTestFail(errBuf, errBufSize, "edge flush test shape should remain selected");
            }
        }
        // Pen stroke flush on left edge must clamp without bouncing or mirroring sample order.
        canvas.activeTool = SNPMarkupToolPen;
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(10, 30))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(50, 70))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(90, 40))];
        drag(NSMakePoint(10, 30), NSMakePoint(10, 30));
        SNPBoxGrip penGrips[8];
        SNPBoxGrips([canvas outlineBox:canvas.outlinesForConfirmation.lastObject], penGrips);
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, penGrips[7].center)];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(-80, 50))];
        SNPMarkupPath *clampedPen = (id)canvas.outlinesForConfirmation.lastObject;
        if ([canvas activeOutlineEdges] != SNPMarkupResizeRight ||
            fabs(clampedPen.points[0].pointValue.x - 0.0) > 0.0001 ||
            fabs(clampedPen.points[1].pointValue.x - minW * 0.5) > 0.0001 ||
            fabs(clampedPen.points[2].pointValue.x - minW) > 0.0001) {
            return SNPTestFail(errBuf, errBufSize, "edge-flush pen reverse drag bounced or flipped samples");
        }
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(-80, 50))];
    }

    // 2. Dragging body from expanded hit zone must reach all image edges cleanly.
    {
        SNPMarkupCanvasView *canvas = [[SNPMarkupCanvasView alloc] initWithFrame:NSMakeRect(0, 0, 300, 200)];
        canvas.imageRect = CGRectMake(10, 10, 200, 100);
        void (^drag)(NSPoint, NSPoint) = ^(NSPoint s, NSPoint e) {
            [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, s)];
            [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, e)];
            [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, e)];
        };
        canvas.activeTool = SNPMarkupToolRectangle;
        drag(NSMakePoint(20, 15), NSMakePoint(80, 45)); // norm [0.05, 0.05, 0.3, 0.3]
        // Grab inside the 4pt expanded hit zone to the left and above the rectangle.
        drag(NSMakePoint(17, 12), NSMakePoint(-20, -20));
        SNPMarkupOutline *topLeft = canvas.outlinesForConfirmation.lastObject;
        if (fabs(topLeft.bounds.origin.x - 0.0) > 0.0001 || fabs(topLeft.bounds.origin.y - 0.0) > 0.0001 ||
            fabs(topLeft.bounds.size.width - 0.3) > 0.0001 || fabs(topLeft.bounds.size.height - 0.3) > 0.0001) {
            return SNPTestFail(errBuf, errBufSize, "dragging rectangle from expanded hit zone failed to reach top-left edge");
        }
        // Now grab from the expanded bottom-right hit zone and drag flush to bottom-right edge.
        drag(NSMakePoint(73, 43), NSMakePoint(260, 160));
        SNPMarkupOutline *botRight = canvas.outlinesForConfirmation.lastObject;
        if (fabs(CGRectGetMaxX(botRight.bounds) - 1.0) > 0.0001 || fabs(CGRectGetMaxY(botRight.bounds) - 1.0) > 0.0001 ||
            fabs(botRight.bounds.size.width - 0.3) > 0.0001 || fabs(botRight.bounds.size.height - 0.3) > 0.0001) {
            return SNPTestFail(errBuf, errBufSize, "dragging rectangle from expanded hit zone failed to reach bottom-right edge");
        }
        // Freehand pen stroke grabbed from its expanded stroked hit zone must also reach (0, 0).
        canvas.activeTool = SNPMarkupToolPen;
        canvas.strokeWidth = 2.0;
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(20, 20))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(60, 40))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(80, 25))];
        drag(NSMakePoint(16, 16), NSMakePoint(-20, -20));
        SNPMarkupPath *penFlush = (id)canvas.outlinesForConfirmation.lastObject;
        if (fabs(penFlush.points[0].pointValue.x - 0.0) > 0.0001 ||
            fabs(penFlush.points[0].pointValue.y - 0.0) > 0.0001 ||
            fabs(penFlush.points[1].pointValue.x - 0.2) > 0.0001 ||
            fabs(penFlush.points[1].pointValue.y - 0.2) > 0.0001) {
            return SNPTestFail(errBuf, errBufSize, "dragging pen stroke from expanded hit zone failed to reach edge");
        }
    }

    // 3. Perfectly horizontal and vertical freehand strokes: hover, move, flat-axis no-op, active-axis mirror.
    {
        SNPMarkupCanvasView *canvas = [[SNPMarkupCanvasView alloc] initWithFrame:NSMakeRect(0, 0, 300, 200)];
        canvas.imageRect = CGRectMake(10, 10, 200, 100);
        void (^drag)(NSPoint, NSPoint) = ^(NSPoint s, NSPoint e) {
            [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, s)];
            [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, e)];
            [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, e)];
        };
        canvas.activeTool = SNPMarkupToolPen;
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(30, 50))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(70, 50))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(110, 50))];
        if ([canvas canvasCursorAtPoint:NSMakePoint(70, 50)] != NSCursor.openHandCursor) {
            return SNPTestFail(errBuf, errBufSize, "horizontal pen stroke did not hit on hover");
        }
        drag(NSMakePoint(70, 50), NSMakePoint(90, 70));
        SNPMarkupPath *hMoved = (id)canvas.outlinesForConfirmation.lastObject;
        if (fabs(hMoved.points[0].pointValue.x - 0.2) > 0.0001 ||
            fabs(hMoved.points[2].pointValue.x - 0.6) > 0.0001 ||
            fabs(hMoved.points[1].pointValue.y - 0.6) > 0.0001) {
            return SNPTestFail(errBuf, errBufSize, "horizontal pen stroke did not translate cleanly");
        }
        SNPBoxGrip hGrips[8];
        SNPBoxGrips([canvas outlineBox:hMoved], hGrips);
        drag(hGrips[4].center, NSMakePoint(hGrips[4].center.x, hGrips[4].center.y + 20));
        if (canvas.outlinesForConfirmation.lastObject != hMoved) {
            return SNPTestFail(errBuf, errBufSize, "flat vertical drag on horizontal pen stroke must be a no-op");
        }
        drag(hGrips[6].center, NSMakePoint(178, 70));
        SNPMarkupPath *hFlipped = (id)canvas.outlinesForConfirmation.lastObject;
        if (fabs(hFlipped.points[0].pointValue.x - 0.8) > 0.0001 ||
            fabs(hFlipped.points[1].pointValue.x - 0.7) > 0.0001 ||
            fabs(hFlipped.points[2].pointValue.x - 0.6) > 0.0001 ||
            fabs(hFlipped.points[0].pointValue.y - 0.6) > 0.0001) {
            return SNPTestFail(errBuf, errBufSize, "horizontal pen stroke failed to mirror along X");
        }

        // Vertical pen stroke.
        canvas.activeTool = SNPMarkupToolNone;
        canvas.activeTool = SNPMarkupToolPen;
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(110, 20))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(110, 50))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(110, 80))];
        if ([canvas canvasCursorAtPoint:NSMakePoint(110, 50)] != NSCursor.openHandCursor) {
            return SNPTestFail(errBuf, errBufSize, "vertical pen stroke did not hit on hover");
        }
        drag(NSMakePoint(110, 50), NSMakePoint(130, 60));
        SNPMarkupPath *vMoved = (id)canvas.outlinesForConfirmation.lastObject;
        if (fabs(vMoved.points[0].pointValue.x - 0.6) > 0.0001 ||
            fabs(vMoved.points[0].pointValue.y - 0.2) > 0.0001 ||
            fabs(vMoved.points[2].pointValue.y - 0.8) > 0.0001) {
            return SNPTestFail(errBuf, errBufSize, "vertical pen stroke did not translate cleanly");
        }
        SNPBoxGrip vGrips[8];
        SNPBoxGrips([canvas outlineBox:vMoved], vGrips);
        drag(vGrips[7].center, NSMakePoint(vGrips[7].center.x + 20, vGrips[7].center.y));
        if (canvas.outlinesForConfirmation.lastObject != vMoved) {
            return SNPTestFail(errBuf, errBufSize, "flat horizontal drag on vertical pen stroke must be a no-op");
        }
        drag(vGrips[5].center, NSMakePoint(130, 12));
        SNPMarkupPath *vFlipped = (id)canvas.outlinesForConfirmation.lastObject;
        if (fabs(vFlipped.points[0].pointValue.y - 0.2) > 0.0001 ||
            fabs(vFlipped.points[1].pointValue.y - 0.15) > 0.0001 ||
            fabs(vFlipped.points[2].pointValue.y - 0.1) > 0.0001 ||
            fabs(vFlipped.points[0].pointValue.x - 0.6) > 0.0001) {
            return SNPTestFail(errBuf, errBufSize, "vertical pen stroke failed to mirror along Y");
        }
    }

    // 4. Pen immediate restyle via _stylesLastMarkup without auto-showing selection handles.
    {
        SNPMarkupCanvasView *canvas = [[SNPMarkupCanvasView alloc] initWithFrame:NSMakeRect(0, 0, 300, 200)];
        canvas.imageRect = CGRectMake(10, 10, 200, 100);
        canvas.activeTool = SNPMarkupToolPen;
        canvas.strokeWidth = 2.0;
        canvas.strokeColorRGB = 0xEB3741;
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(20, 20))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(50, 60))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(80, 30))];
        SNPMarkupPath *drawn = (id)canvas.outlinesForConfirmation.lastObject;
        if (!drawn || [canvas outlineHandleAtPoint:NSMakePoint(12, 12)] != SNPMarkupResizeNone ||
            [canvas deleteSelectedOutline]) {
            return SNPTestFail(errBuf, errBufSize, "fresh pen stroke must not auto-select handles");
        }
        canvas.strokeColorRGB = 0x2488E8;
        canvas.strokeWidth = 4.0;
        SNPMarkupPath *restyled = (id)canvas.outlinesForConfirmation.lastObject;
        if (restyled.shape != SNPMarkupShapePen || restyled.rgb != 0x2488E8 ||
            fabs(restyled.strokeWidth - 4.0) > 0.001 || ![restyled.points isEqual:drawn.points] ||
            [canvas deleteSelectedOutline]) {
            return SNPTestFail(errBuf, errBufSize, "fresh pen stroke must restyle immediately without showing handles");
        }
        [canvas undoLastMarkup];
        [canvas undoLastMarkup];
        if (canvas.outlinesForConfirmation.lastObject != drawn) {
            return SNPTestFail(errBuf, errBufSize, "immediate pen restyles must undo back to original stroke");
        }
        // Continuous second stroke + immediate restyle affects only the second stroke.
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(100, 20))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(140, 60))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(170, 30))];
        canvas.strokeColorRGB = 0x28A662;
        NSArray<SNPMarkupOutline *> *both = canvas.outlinesForConfirmation;
        if (both.count != 2 || both[0].rgb != 0xEB3741 || both[1].rgb != 0x28A662) {
            return SNPTestFail(errBuf, errBufSize, "immediate restyle after second pen stroke must affect only the latest stroke");
        }
    }

    // 5. Path bounding-box pre-filter, hit cache reuse, arrow wings/endpoints, imageRect invalidation, and NULL safety.
    {
        SNPMarkupCanvasView *canvas = [[SNPMarkupCanvasView alloc] initWithFrame:NSMakeRect(0, 0, 500, 300)];
        canvas.imageRect = CGRectMake(10, 10, 200, 100);
        NSMutableArray<NSValue *> *dense = [NSMutableArray arrayWithCapacity:200];
        for (int i = 0; i < 200; i++) {
            CGFloat t = (CGFloat)i / 199.0;
            [dense addObject:[NSValue valueWithPoint:CGPointMake(0.1 + t * 0.3, 0.25 + sin(t * M_PI * 2.0) * 0.1)]];
        }
        SNPMarkupPath *longPen = [[SNPMarkupPath alloc] initWithPoints:dense width:2.0 rgb:0xEB3741 shape:SNPMarkupShapePen];
        [canvas snpTestAppendOutline:longPen];
        if ([canvas outlineAtPoint:NSMakePoint(180, 90) dragMode:NULL] != nil ||
            longPen.snpTestHitCacheBuildCount != 0) {
            return SNPTestFail(errBuf, errBufSize, "hover outside path bounds must skip building stroked hit path");
        }
        if ([canvas outlineAtPoint:NSMakePoint(30, 35) dragMode:NULL] != longPen ||
            [canvas outlineAtPoint:NSMakePoint(60, 35) dragMode:NULL] != longPen ||
            [canvas outlineAtPoint:NSMakePoint(60, 15) dragMode:NULL] != nil ||
            longPen.snpTestHitCacheBuildCount != 1) {
            return SNPTestFail(errBuf, errBufSize, "repeated hover inside path bounds must reuse cached hit path");
        }
        canvas.imageRect = CGRectMake(20, 20, 400, 200);
        if ([canvas outlineAtPoint:NSMakePoint(60, 70) dragMode:NULL] != longPen ||
            [canvas outlineAtPoint:NSMakePoint(120, 70) dragMode:NULL] != longPen ||
            longPen.snpTestHitCacheBuildCount != 2) {
            return SNPTestFail(errBuf, errBufSize, "changing imageRect must invalidate and rebuild cached hit path once");
        }
        // Thick arrow wings (protruding past strokeWidth/2 + 5) and both endpoints must still hit cleanly.
        canvas.imageRect = CGRectMake(10, 10, 200, 100);
        SNPMarkupPath *arrow = [[SNPMarkupPath alloc] initWithPoints:@[
            [NSValue valueWithPoint:CGPointMake(0.1, 0.4)],
            [NSValue valueWithPoint:CGPointMake(0.9, 0.4)],
        ] width:4.0 rgb:0xEB3741 shape:SNPMarkupShapeArrow];
        [canvas snpTestAppendOutline:arrow];
        SNPLineDrag dragMode = SNPLineDragNew;
        // Centerline y=50, tip x=190, head=26 -> wing tip at (164, 38.04); y=36 is 14pt from centerline.
        if ([canvas outlineAtPoint:NSMakePoint(164, 36) dragMode:&dragMode] != arrow || dragMode != SNPLineDragBody) {
            return SNPTestFail(errBuf, errBufSize, "thick arrow wing must pass pre-filter and hit as body");
        }
        if ([canvas outlineAtPoint:NSMakePoint(30, 58) dragMode:&dragMode] != arrow || dragMode != SNPLineDragStart ||
            [canvas outlineAtPoint:NSMakePoint(190, 58) dragMode:&dragMode] != arrow || dragMode != SNPLineDragEnd) {
            return SNPTestFail(errBuf, errBufSize, "arrow endpoints must hit start/end drag modes");
        }
        // Degenerate paths must not crash.
        SNPMarkupPath *empty = [[SNPMarkupPath alloc] initWithPoints:@[] width:2 rgb:0xEB3741 shape:SNPMarkupShapePen];
        SNPMarkupPath *single = [[SNPMarkupPath alloc] initWithPoints:@[[NSValue valueWithPoint:CGPointMake(0.5, 0.5)]]
                                                                width:2 rgb:0xEB3741 shape:SNPMarkupShapePen];
        SNPMarkupPath *zeroLen = [[SNPMarkupPath alloc] initWithPoints:@[
            [NSValue valueWithPoint:CGPointMake(0.5, 0.5)],
            [NSValue valueWithPoint:CGPointMake(0.5, 0.5)],
        ] width:2 rgb:0xEB3741 shape:SNPMarkupShapeArrow];
        if ([empty hitTestPoint:CGPointMake(110, 60) inRect:canvas.imageRect dragMode:NULL] ||
            [single hitTestPoint:CGPointMake(110, 60) inRect:canvas.imageRect dragMode:NULL]) {
            return SNPTestFail(errBuf, errBufSize, "degenerate paths with <2 points must never hit");
        }
        (void)[zeroLen hitTestPoint:CGPointMake(110, 60) inRect:canvas.imageRect dragMode:NULL];
    }

    // 6. Cross-tool text and redaction selection/drag + undo without a controller.
    {
        SNPMarkupCanvasView *canvas = [[SNPMarkupCanvasView alloc] initWithFrame:NSMakeRect(0, 0, 300, 200)];
        canvas.imageRect = CGRectMake(10, 10, 200, 100);
        void (^drag)(NSPoint, NSPoint) = ^(NSPoint s, NSPoint e) {
            [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, s)];
            [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, e)];
            [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, e)];
        };
        canvas.activeTool = SNPMarkupToolText;
        [canvas beginNewTextEditingAtViewPoint:CGPointMake(30, 25)];
        SNPMarkupTextEditorView *editor = nil;
        for (NSView *sub in canvas.subviews) {
            if ([sub isKindOfClass:SNPMarkupTextEditorView.class]) { editor = (SNPMarkupTextEditorView *)sub; break; }
        }
        if (!editor) return SNPTestFail(errBuf, errBufSize, "cross-tool test missing inline text editor");
        editor.string = @"Cross";
        [canvas commitActiveTextEditing];
        CGPoint origText = canvas.textAnnotationsForConfirmation.firstObject.origin;
        CGRect textBounds = [canvas visibleMarkupBounds];
        if (fabs(textBounds.origin.x - 30) > 0.001 || textBounds.size.width < 10 || textBounds.size.height < 5)
            return SNPTestFail(errBuf, errBufSize, "resize bounds must include the laid-out text");

        canvas.activeTool = SNPMarkupToolRedact;
        canvas.redactionStyle = SNPRedactionStyleSolid;
        drag(NSMakePoint(130, 50), NSMakePoint(190, 95));
        CGRect origRedact = canvas.redactionsForConfirmation.firstObject.bounds;

        // From Rectangle tool (no controller), dragging text must switch tool to Text and undo cleanly.
        canvas.activeTool = SNPMarkupToolRectangle;
        drag(NSMakePoint(38, 34), NSMakePoint(78, 44));
        CGPoint movedText = canvas.textAnnotationsForConfirmation.firstObject.origin;
        if (canvas.activeTool != SNPMarkupToolText ||
            fabs(movedText.x - (origText.x + 0.2)) > 0.01 || fabs(movedText.y - (origText.y + 0.1)) > 0.01) {
            return SNPTestFail(errBuf, errBufSize, "cross-tool text drag without controller must switch to Text tool and move text");
        }
        [canvas undoLastMarkup];
        CGPoint undoneText = canvas.textAnnotationsForConfirmation.firstObject.origin;
        if (fabs(undoneText.x - origText.x) > 0.001 || fabs(undoneText.y - origText.y) > 0.001) {
            return SNPTestFail(errBuf, errBufSize, "undo after cross-tool text drag did not restore origin");
        }

        // From Pen tool (no controller), dragging redaction must switch tool to Redact and undo cleanly.
        canvas.activeTool = SNPMarkupToolPen;
        drag(NSMakePoint(160, 72), NSMakePoint(140, 62));
        CGRect movedRedact = canvas.redactionsForConfirmation.firstObject.bounds;
        if (canvas.activeTool != SNPMarkupToolRedact ||
            fabs(movedRedact.origin.x - (origRedact.origin.x - 0.1)) > 0.01 ||
            fabs(movedRedact.origin.y - (origRedact.origin.y - 0.1)) > 0.01) {
            return SNPTestFail(errBuf, errBufSize, "cross-tool redaction drag without controller must switch to Redact tool and move mask");
        }
        [canvas undoLastMarkup];
        CGRect undoneRedact = canvas.redactionsForConfirmation.firstObject.bounds;
        if (fabs(undoneRedact.origin.x - origRedact.origin.x) > 0.001 ||
            fabs(undoneRedact.origin.y - origRedact.origin.y) > 0.001) {
            return SNPTestFail(errBuf, errBufSize, "undo after cross-tool redaction drag did not restore bounds");
        }

        // Crop through the text origin and the mask. Confirm both go through
        // the same compositor and PNG round trip as an ordinary screenshot.
        [canvas snpTestAppendOutline:[[SNPMarkupPath alloc] initWithPoints:@[
            [NSValue valueWithPoint:CGPointMake(0.9, 0.35)],
            [NSValue valueWithPoint:CGPointMake(0.1, 0.35)]
        ] width:2 rgb:0xEB3741 shape:SNPMarkupShapeArrow]];
        [canvas commitRegion:CGRectMake(40, 10, 120, 100)];
        SNPMarkupTextAnnotation *label = canvas.textAnnotationsForConfirmation.firstObject;
        SNPMarkupPath *line = (id)canvas.outlinesForConfirmation.lastObject;
        if (!label || fabs(label.origin.x * 120 + 10) > 0.001 || fabs(label.layoutWidth - 180) > 0.001 ||
            fabs(line.points.firstObject.pointValue.x * 120 - 150) > 0.001 ||
            fabs(line.points.lastObject.pointValue.x * 120 + 10) > 0.001) {
            return SNPTestFail(errBuf, errBufSize, "cropping moved text or clamped arrow endpoints");
        }
        [canvas snpTestSelectTextAtIndex:0];
        [canvas snpTestBeginReEditSelectedText];
        editor.string = @"Cross edited";
        [canvas commitActiveTextEditing];
        CGColorSpaceRef rgb = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
        CGContextRef bitmap = CGBitmapContextCreate(NULL, 240, 200, 8, 0, rgb, (CGBitmapInfo)kCGImageAlphaPremultipliedLast);
        CGColorSpaceRelease(rgb);
        CGContextSetRGBFillColor(bitmap, 1, 1, 1, 1);
        CGContextFillRect(bitmap, CGRectMake(0, 0, 240, 200));
        CGImageRef base = CGBitmapContextCreateImage(bitmap);
        CGContextRelease(bitmap);
        CGImageRef png = SNPTestCopyMarkupPNGRoundTrip(base, canvas.outlinesForConfirmation,
            canvas.redactionsForConfirmation, canvas.textAnnotationsForConfirmation, 100);
        CGImageRelease(base);
        if (!png) return SNPTestFail(errBuf, errBufSize, "cropped text and mask failed PNG export");
        NSBitmapImageRep *rep = [[NSBitmapImageRep alloc] initWithCGImage:png];
        CGImageRelease(png);
        BOOL textInk = NO;
        for (NSInteger y = 0; y < 60 && !textInk; y++) {
            for (NSInteger x = 0; x < 100; x++) {
                if ([rep colorAtX:x y:y].greenComponent < 0.8) { textInk = YES; break; }
            }
        }
        if (!textInk || [rep colorAtX:238 y:120].redComponent > 0.3 || [rep colorAtX:170 y:120].redComponent < 0.95 ||
            [rep colorAtX:140 y:70].greenComponent > 0.5) {
            return SNPTestFail(errBuf, errBufSize, "PNG did not preserve clipped mask and arrow pixels");
        }
    }

    // 7. Multi-screen cursor cleanup, toolbar/text-editor cursor preservation, and selected-outline + mirrored-pen export pixel verification.
    SNPTestRegionPanel *primaryPanel = [[SNPTestRegionPanel alloc] initWithContentRect:CGRectMake(0, 0, 400, 300)
        styleMask:NSWindowStyleMaskBorderless backing:NSBackingStoreBuffered defer:NO];
    SNPTestRegionPanel *secondaryPanel = [[SNPTestRegionPanel alloc] initWithContentRect:CGRectMake(400, 0, 400, 300)
        styleMask:NSWindowStyleMaskBorderless backing:NSBackingStoreBuffered defer:NO];
    CGColorSpaceRef space = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    CGContextRef bgCtx = CGBitmapContextCreate(NULL, 400, 200, 8, 0, space, (CGBitmapInfo)kCGImageAlphaPremultipliedLast);
    CGContextSetRGBFillColor(bgCtx, 1, 1, 1, 1);
    CGContextFillRect(bgCtx, CGRectMake(0, 0, 400, 200));
    CGImageRef whiteCrop = CGBitmapContextCreateImage(bgCtx);
    CGContextRelease(bgCtx);

    __block CGImageRef exported = NULL;
    __block SNPMarkupAction confirmedAction = SNPMarkupActionCancel;
    CGRect selection = CGRectMake(50, 50, 200, 100); // flipped imageRect = {50, 150, 200, 100}
    if (!SNPShowMarkupEditor(primaryPanel, @[secondaryPanel], selection, nil,
                             ^(SNPMarkupAction action, CGImageRef image, NSArray<SNPMarkupOutline *> *outlines,
                               NSArray<SNPRedactionMark *> *redactions, NSArray<SNPMarkupTextAnnotation *> *texts,
                               CGFloat imageShortSide, CGRect region) {
        (void)redactions; (void)texts; (void)region;
        confirmedAction = action;
        if (image && outlines.count == 2) exported = SNPTestCopyMarkupPNGRoundTrip(image, outlines, redactions, texts, imageShortSide);
    })) {
        CGImageRelease(whiteCrop);
        CGColorSpaceRelease(space);
        return SNPTestFail(errBuf, errBufSize, "could not open multi-screen markup editor");
    }

    @try {
        SNPMarkupController *controller = activeMarkupController;
        SNPMarkupCanvasView *canvas = primaryPanel.contentView.subviews[1];
        SNPMarkupToolbarView *toolbar = primaryPanel.contentView.subviews[3];
        SNPMarkupDimView *dimView = (SNPMarkupDimView *)secondaryPanel.contentView;
        SNPSetMarkupImage(whiteCrop);

        // Cursor must not be stolen over toolbar or inline text editor, and must reset on leaving canvas / entering secondary display.
        [controller snpTestSetActiveTool:SNPMarkupToolPen];
        [canvas mouseMoved:SNPTestRegionMouse(NSEventTypeMouseMoved, canvas, NSMakePoint(150, 200))];
        if (NSCursor.currentCursor != NSCursor.crosshairCursor) {
            return SNPTestFail(errBuf, errBufSize, "hovering canvas with pen tool must set crosshair cursor");
        }
        NSPoint toolbarMid = [canvas convertPoint:NSMakePoint(NSMidX(toolbar.bounds), NSMidY(toolbar.bounds)) fromView:toolbar];
        [NSCursor.arrowCursor set];
        NSEvent *toolbarCursorEv = [NSEvent enterExitEventWithType:NSEventTypeCursorUpdate
                                                          location:[canvas convertPoint:toolbarMid toView:nil]
                                                     modifierFlags:0 timestamp:0 windowNumber:primaryPanel.windowNumber
                                                           context:nil eventNumber:0 trackingNumber:0 userData:NULL];
        [canvas mouseMoved:SNPTestRegionMouse(NSEventTypeMouseMoved, canvas, toolbarMid)];
        [canvas cursorUpdate:toolbarCursorEv];
        if (NSCursor.currentCursor != NSCursor.arrowCursor) {
            return SNPTestFail(errBuf, errBufSize, "canvas stole cursor over floating toolbar");
        }

        [controller snpTestSetActiveTool:SNPMarkupToolText];
        [canvas beginNewTextEditingAtViewPoint:CGPointMake(90, 180)];
        SNPMarkupTextEditorView *editor = nil;
        for (NSView *sub in canvas.subviews) {
            if ([sub isKindOfClass:SNPMarkupTextEditorView.class]) { editor = (SNPMarkupTextEditorView *)sub; break; }
        }
        if (!editor || editor.hidden) {
            return SNPTestFail(errBuf, errBufSize, "inline text editor failed to open for cursor test");
        }
        NSPoint editorMid = [canvas convertPoint:NSMakePoint(NSMidX(editor.bounds), NSMidY(editor.bounds)) fromView:editor];
        [NSCursor.IBeamCursor set];
        NSEvent *editorCursorEv = [NSEvent enterExitEventWithType:NSEventTypeCursorUpdate
                                                         location:[canvas convertPoint:editorMid toView:nil]
                                                    modifierFlags:0 timestamp:0 windowNumber:primaryPanel.windowNumber
                                                          context:nil eventNumber:0 trackingNumber:0 userData:NULL];
        [canvas mouseMoved:SNPTestRegionMouse(NSEventTypeMouseMoved, canvas, editorMid)];
        [canvas cursorUpdate:editorCursorEv];
        NSEvent *exitOverEditor = [NSEvent enterExitEventWithType:NSEventTypeMouseExited
                                                         location:[canvas convertPoint:editorMid toView:nil]
                                                    modifierFlags:0 timestamp:0 windowNumber:primaryPanel.windowNumber
                                                          context:nil eventNumber:0 trackingNumber:0 userData:NULL];
        [canvas mouseExited:exitOverEditor];
        if (NSCursor.currentCursor != NSCursor.IBeamCursor) {
            return SNPTestFail(errBuf, errBufSize, "canvas stole I-beam cursor from active inline text editor");
        }
        [canvas cancelActiveTextEditing];

        [controller snpTestSetActiveTool:SNPMarkupToolPen];
        [NSCursor.crosshairCursor set];
        NSEvent *exitOutside = [NSEvent enterExitEventWithType:NSEventTypeMouseExited
                                                      location:NSMakePoint(-20, -20)
                                                 modifierFlags:0 timestamp:0 windowNumber:primaryPanel.windowNumber
                                                       context:nil eventNumber:0 trackingNumber:0 userData:NULL];
        [canvas mouseExited:exitOutside];
        if (NSCursor.currentCursor != NSCursor.arrowCursor) {
            return SNPTestFail(errBuf, errBufSize, "leaving canvas left a stale cursor");
        }
        [NSCursor.openHandCursor set];
        NSEvent *enterDim = [NSEvent enterExitEventWithType:NSEventTypeMouseEntered
                                                   location:NSMakePoint(50, 50)
                                              modifierFlags:0 timestamp:0 windowNumber:secondaryPanel.windowNumber
                                                    context:nil eventNumber:0 trackingNumber:0 userData:NULL];
        // Synthetic tracking events do not change the physical mouse button state.
        dimView.testPressedButtons = @1;
        [dimView mouseEntered:enterDim];
        if (NSCursor.currentCursor != NSCursor.openHandCursor) {
            return SNPTestFail(errBuf, errBufSize, "secondary screen changed the cursor during a drag");
        }
        dimView.testPressedButtons = @0;
        [dimView mouseEntered:enterDim];
        if (NSCursor.currentCursor != NSCursor.arrowCursor) {
            return SNPTestFail(errBuf, errBufSize, "entering secondary screen dim view did not reset cursor to arrow");
        }
        [NSCursor.closedHandCursor set];
        NSEvent *dimCursorEv = [NSEvent enterExitEventWithType:NSEventTypeCursorUpdate
                                                      location:NSMakePoint(50, 50)
                                                 modifierFlags:0 timestamp:0 windowNumber:secondaryPanel.windowNumber
                                                       context:nil eventNumber:0 trackingNumber:0 userData:NULL];
        [dimView cursorUpdate:dimCursorEv];
        if (NSCursor.currentCursor != NSCursor.arrowCursor) {
            return SNPTestFail(errBuf, errBufSize, "secondary screen dim view cursorUpdate did not reset cursor to arrow");
        }

        // Draw non-overlapping rectangle + asymmetric pen stroke, mirror the pen stroke, keep it SELECTED, and confirm.
        [controller snpTestSetActiveTool:SNPMarkupToolRectangle];
        canvas.strokeWidth = 2.0;
        canvas.strokeColorRGB = 0xEB3741;
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(60, 220))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(90, 240))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(90, 240))];

        [controller snpTestSetActiveTool:SNPMarkupToolPen];
        canvas.strokeWidth = 3.0;
        canvas.strokeColorRGB = 0xEB3741;
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(70, 160))];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(80, 210))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(130, 170))];
        // Select and horizontally mirror pen across its right edge (x = 130 -> norm 0.40).
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, NSMakePoint(70, 160))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(70, 160))];
        SNPBoxGrip beforeGrips[8];
        SNPBoxGrips([canvas outlineBox:canvas.outlinesForConfirmation.lastObject], beforeGrips);
        [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, beforeGrips[6].center)];
        [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, NSMakePoint(198, 185))];
        [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, NSMakePoint(198, 185))];
        SNPBoxGrip mirroredGrips[8];
        SNPBoxGrips([canvas outlineBox:canvas.outlinesForConfirmation.lastObject], mirroredGrips);
        if ([canvas outlineHandleAtPoint:mirroredGrips[0].center] == SNPMarkupResizeNone) {
            return SNPTestFail(errBuf, errBufSize, "mirrored pen stroke should remain selected before confirm");
        }
        CGRect imageRect = canvas.imageRect;

        [controller confirm];
        // Inspect the actual composited PNG after decoding at its original Retina resolution.
        const size_t ew = 400, eh = 200;
        if (confirmedAction != SNPMarkupActionCopyImage || !exported ||
            CGImageGetWidth(exported) != ew || CGImageGetHeight(exported) != eh) {
            return SNPTestFail(errBuf, errBufSize, "selected markup PNG round trip failed");
        }
        CGContextRef expCtx = CGBitmapContextCreate(NULL, ew, eh, 8, ew * 4, space,
                                                    (CGBitmapInfo)kCGImageAlphaPremultipliedLast);
        if (!expCtx) return SNPTestFail(errBuf, errBufSize, "could not allocate export pixel buffer");
        CGContextDrawImage(expCtx, CGRectMake(0, 0, ew, eh), exported);
        const uint8_t *rgba = CGBitmapContextGetData(expCtx);
        size_t bpr = CGBitmapContextGetBytesPerRow(expCtx);
        // Mirrored pen quadratic Bézier passes through start (280, 20), curve midpoint B(0.5) = (252, 85),
        // join midpoint (210, 80), and end (160, 40); all must have red ink.
        // Note: CGBitmapContext backing memory row 0 is top of image (y=0 in flipped coordinates)!
        BOOL okMirrored = SNPTestExportPixelIsColor(rgba, bpr, ew, eh, 280, 20, 0xEB, 0x37, 0x41, 20) &&
                          SNPTestExportPixelIsColor(rgba, bpr, ew, eh, 252, 85, 0xEB, 0x37, 0x41, 20) &&
                          SNPTestExportPixelIsColor(rgba, bpr, ew, eh, 210, 80, 0xEB, 0x37, 0x41, 20) &&
                          SNPTestExportPixelIsColor(rgba, bpr, ew, eh, 160, 40, 0xEB, 0x37, 0x41, 20);
        // Original un-mirrored pen points (40, 20), (68, 85), and (110, 80) must remain pure white.
        BOOL okOldClean = SNPTestExportPixelIsColor(rgba, bpr, ew, eh, 40, 20, 255, 255, 255, 0) &&
                          SNPTestExportPixelIsColor(rgba, bpr, ew, eh, 68, 85, 255, 255, 255, 0) &&
                          SNPTestExportPixelIsColor(rgba, bpr, ew, eh, 110, 80, 255, 255, 255, 0);
        // All 8 selection grips and mid-frame border segments of the selected mirrored pen must be pure white.
        BOOL okNoGrips = YES;
        for (int g = 0; g < 8; g++) {
            int gx = (int)llround((mirroredGrips[g].center.x - imageRect.origin.x) * 2.0);
            int gy = (int)llround((mirroredGrips[g].center.y - imageRect.origin.y) * 2.0);
            if (!SNPTestExportPixelIsColor(rgba, bpr, ew, eh, gx, gy, 255, 255, 255, 0)) {
                okNoGrips = NO;
                break;
            }
        }
        int frameMidX = (int)llround((((mirroredGrips[0].center.x + mirroredGrips[4].center.x) * 0.5) - imageRect.origin.x) * 2.0);
        int frameMidY = (int)llround((mirroredGrips[0].center.y - imageRect.origin.y) * 2.0);
        if (!SNPTestExportPixelIsColor(rgba, bpr, ew, eh, frameMidX, frameMidY, 255, 255, 255, 0)) {
            okNoGrips = NO;
        }
        // Rectangle border at (50, 141) must be red.
        BOOL okRect = SNPTestExportPixelIsColor(rgba, bpr, ew, eh, 50, 141, 0xEB, 0x37, 0x41, 20);
        CGContextRelease(expCtx);
        if (!okMirrored || !okOldClean || !okNoGrips || !okRect) {
            char detail[160];
            snprintf(detail, sizeof(detail),
                     "selected mirrored pen export pixel mismatch (mirrored=%d oldClean=%d noGrips=%d rect=%d)",
                     okMirrored, okOldClean, okNoGrips, okRect);
            return SNPTestFail(errBuf, errBufSize, detail);
        }
    } @finally {
        SNPCancelMarkupEditor();
        [primaryPanel close];
        [secondaryPanel close];
        if (exported) CGImageRelease(exported);
        CGImageRelease(whiteCrop);
        CGColorSpaceRelease(space);
    }
    return 0;
}

static BOOL SNPTestHasNonWhitePixelOutsideRect(NSBitmapImageRep *rep, CGRect insideRect) {
    NSInteger w = rep.pixelsWide;
    NSInteger h = rep.pixelsHigh;
    const uint8_t *data = rep.bitmapData;
    NSInteger bpr = rep.bytesPerRow;
    int minX = (int)floor(CGRectGetMinX(insideRect));
    int maxX = (int)ceil(CGRectGetMaxX(insideRect));
    int minY = (int)floor(CGRectGetMinY(insideRect));
    int maxY = (int)ceil(CGRectGetMaxY(insideRect));
    for (NSInteger y = 0; y < h; y++) {
        const uint8_t *row = data + y * bpr;
        for (NSInteger x = 0; x < w; x++) {
            if (x >= minX && x < maxX && y >= minY && y < maxY) continue;
            const uint8_t *p = row + x * 4;
            if (p[0] < 250 || p[1] < 250 || p[2] < 250) {
                return YES;
            }
        }
    }
    return NO;
}

static int SNPTestCroppedMarkupReviewFixes(char *errBuf, size_t errBufSize) {
    // 1. Issue 1: Orthogonal 2pt drags on partially clipped & oversized redactions, shapes, paths, and text
    //    must preserve existing out-of-bounds offset without snapping the orthogonal axis.
    {
        SNPMarkupCanvasView *canvas = [[SNPMarkupCanvasView alloc] initWithFrame:NSMakeRect(0, 0, 400, 300)];
        canvas.imageRect = CGRectMake(20, 30, 100, 100);
        void (^drag)(NSPoint, NSPoint) = ^(NSPoint s, NSPoint e) {
            [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, s)];
            [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, e)];
            [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, e)];
        };

        // 1A. Partially clipped redaction: draw [0.1, 0.2, 0.5, 0.4] in (20,30,100,100) -> display [30..80, 50..90].
        canvas.activeTool = SNPMarkupToolRedact;
        canvas.redactionStyle = SNPRedactionStyleSolid;
        drag(NSMakePoint(30, 50), NSMakePoint(80, 90));
        // Pan selection right by +30pt -> (50, 30, 100, 100): redaction becomes [-0.2, 0.2, 0.5, 0.4].
        [canvas commitRegion:CGRectMake(50, 30, 100, 100)];
        // Vertical 2pt drag on visible portion (x=65, y=70 -> x=65, y=72).
        drag(NSMakePoint(65, 70), NSMakePoint(65, 72));
        SNPCanvasRedactionItem *red = canvas.selectedRedactionItem;
        if (!red || fabs(red.bounds.origin.x - (-0.2)) > 1e-5 || fabs(red.bounds.origin.y - 0.22) > 1e-5 ||
            fabs(red.bounds.size.width - 0.5) > 1e-5 || fabs(red.bounds.size.height - 0.4) > 1e-5) {
            return SNPTestFail(errBuf, errBufSize, "vertical 2pt drag snapped clipped redaction X back to 0");
        }
        // Dragging further left must not increase left overflow.
        drag(NSMakePoint(65, 72), NSMakePoint(55, 72));
        if (fabs(red.bounds.origin.x - (-0.2)) > 1e-5) {
            return SNPTestFail(errBuf, errBufSize, "dragging clipped redaction further left increased overflow");
        }
        // Dragging right slides smoothly back inward without losing size.
        drag(NSMakePoint(65, 72), NSMakePoint(75, 72));
        if (fabs(red.bounds.origin.x - (-0.1)) > 1e-5) {
            return SNPTestFail(errBuf, errBufSize, "dragging clipped redaction inward did not move by exact delta");
        }
        [canvas undoLastMarkup]; // Back to [-0.2, 0.22, 0.5, 0.4].
        // Expand selection left back to (20, 30, 130, 100) -> redaction must still cover display x=[30..80].
        [canvas commitRegion:CGRectMake(20, 30, 130, 100)];
        SNPRedactionMark *expandedMask = canvas.redactionsForConfirmation.firstObject;
        if (!expandedMask || fabs(expandedMask.bounds.origin.x * 130.0 - 10.0) > 1e-4 ||
            fabs(expandedMask.bounds.size.width * 130.0 - 50.0) > 1e-4) {
            return SNPTestFail(errBuf, errBufSize, "expanding selection after vertical drag lost original redaction coverage");
        }

        // 1B. Oversized redaction (wider & taller than selection): [-0.3, -0.2, 1.6, 1.4].
        [canvas commitRegion:CGRectMake(50, 50, 40, 40)];
        red = canvas.selectedRedactionItem;
        if (!red) return SNPTestFail(errBuf, errBufSize, "expected selected redaction after undo and commitRegion");
        red.bounds = CGRectMake(-0.3, -0.2, 1.6, 1.4);
        drag(NSMakePoint(70, 70), NSMakePoint(70, 74)); // +4pt Y = +0.10 norm
        if (fabs(red.bounds.origin.x - (-0.3)) > 1e-5 || fabs(red.bounds.origin.y - (-0.1)) > 1e-5) {
            return SNPTestFail(errBuf, errBufSize, "oversized redaction jumped on orthogonal drag");
        }
        drag(NSMakePoint(70, 70), NSMakePoint(150, 70)); // Far right -> left edge clamps at 0.0
        if (fabs(red.bounds.origin.x - 0.0) > 1e-5 || fabs(CGRectGetMaxX(red.bounds) - 1.6) > 1e-5) {
            return SNPTestFail(errBuf, errBufSize, "oversized redaction did not clamp left edge at 0 on right drag");
        }
        drag(NSMakePoint(70, 70), NSMakePoint(-50, 70)); // Far left -> right edge clamps at 1.0
        if (fabs(red.bounds.origin.x - (-0.6)) > 1e-5 || fabs(CGRectGetMaxX(red.bounds) - 1.0) > 1e-5) {
            return SNPTestFail(errBuf, errBufSize, "oversized redaction did not clamp right edge at 1 on left drag");
        }
    }

    // 1C. Partially clipped & oversized Rectangle, Pen, Arrow, and Text orthogonal drag.
    {
        SNPMarkupCanvasView *canvas = [[SNPMarkupCanvasView alloc] initWithFrame:NSMakeRect(0, 0, 400, 300)];
        canvas.imageRect = CGRectMake(50, 50, 100, 100);
        void (^drag)(NSPoint, NSPoint) = ^(NSPoint s, NSPoint e) {
            [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, s)];
            [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, e)];
            [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, e)];
        };

        // Clipped rectangle [-0.3, 0.2, 0.7, 0.4] -> visible x=[50..90], y=[70..110].
        [canvas snpTestAppendOutline:[[SNPMarkupOutline alloc] initWithBounds:CGRectMake(-0.3, 0.2, 0.7, 0.4)
                                                                  strokeWidth:2 rgb:0xEB3741 shape:SNPMarkupShapeRectangle]];
        drag(NSMakePoint(70, 70), NSMakePoint(70, 74)); // +4pt Y on top border
        SNPMarkupOutline *rect = canvas.outlinesForConfirmation.lastObject;
        if (fabs(rect.bounds.origin.x - (-0.3)) > 1e-5 || fabs(rect.bounds.origin.y - 0.24) > 1e-5) {
            return SNPTestFail(errBuf, errBufSize, "clipped rectangle jumped horizontally during vertical drag");
        }
        // Oversized rectangle [-0.2, -0.1, 1.4, 1.2] -> top edge offscreen, grab interior? Use smaller Y [0.1, 0.6].
        [canvas deleteSelectedOutline];
        [canvas snpTestAppendOutline:[[SNPMarkupOutline alloc] initWithBounds:CGRectMake(-0.2, 0.1, 1.4, 0.5)
                                                                  strokeWidth:2 rgb:0xEB3741 shape:SNPMarkupShapeRectangle]];
        drag(NSMakePoint(100, 60), NSMakePoint(100, 64));
        SNPMarkupOutline *wideRect = canvas.outlinesForConfirmation.lastObject;
        if (fabs(wideRect.bounds.origin.x - (-0.2)) > 1e-5 || fabs(wideRect.bounds.origin.y - 0.14) > 1e-5) {
            return SNPTestFail(errBuf, errBufSize, "oversized rectangle jumped horizontally during vertical drag");
        }
        drag(NSMakePoint(100, 64), NSMakePoint(200, 64));
        wideRect = canvas.outlinesForConfirmation.lastObject;
        if (fabs(wideRect.bounds.origin.x - 0.0) > 1e-5 || fabs(wideRect.bounds.size.width - 1.4) > 1e-5) {
            return SNPTestFail(errBuf, errBufSize, "oversized rectangle failed to pan right to x=0");
        }
        [canvas deleteSelectedOutline];

        // Clipped pen stroke: (-0.2, 0.3) -> (0.2, 0.5) -> (0.5, 0.3).
        [canvas snpTestAppendOutline:[[SNPMarkupPath alloc] initWithPoints:@[
            [NSValue valueWithPoint:CGPointMake(-0.2, 0.3)],
            [NSValue valueWithPoint:CGPointMake(0.2, 0.5)],
            [NSValue valueWithPoint:CGPointMake(0.5, 0.3)],
        ] width:2 rgb:0xEB3741 shape:SNPMarkupShapePen]];
        drag(NSMakePoint(100, 80), NSMakePoint(100, 84)); // +4pt Y
        SNPMarkupPath *pen = (id)canvas.outlinesForConfirmation.lastObject;
        if (fabs(pen.points[0].pointValue.x - (-0.2)) > 1e-5 || fabs(pen.points[2].pointValue.x - 0.5) > 1e-5 ||
            fabs(pen.points[0].pointValue.y - 0.34) > 1e-5) {
            return SNPTestFail(errBuf, errBufSize, "clipped pen stroke jumped horizontally during vertical drag");
        }
        [canvas deleteSelectedOutline];

        // Clipped arrow: (-0.2, 0.5) -> (0.6, 0.5).
        [canvas snpTestAppendOutline:[[SNPMarkupPath alloc] initWithPoints:@[
            [NSValue valueWithPoint:CGPointMake(-0.2, 0.5)],
            [NSValue valueWithPoint:CGPointMake(0.6, 0.5)],
        ] width:2 rgb:0xEB3741 shape:SNPMarkupShapeArrow]];
        drag(NSMakePoint(80, 100), NSMakePoint(80, 104)); // Body drag +4pt Y
        SNPMarkupPath *arrow = (id)canvas.outlinesForConfirmation.lastObject;
        if (fabs(arrow.points[0].pointValue.x - (-0.2)) > 1e-5 || fabs(arrow.points[1].pointValue.x - 0.6) > 1e-5 ||
            fabs(arrow.points[0].pointValue.y - 0.54) > 1e-5) {
            return SNPTestFail(errBuf, errBufSize, "clipped arrow jumped horizontally during vertical drag");
        }
        [canvas deleteSelectedOutline];

        // Clipped text + oversized tall text.
        canvas.activeTool = SNPMarkupToolText;
        [canvas applyTextFontFamilyChoice:@""];
        [canvas applyTextFontSizeChoice:20.0];
        [canvas beginNewTextEditingAtViewPoint:CGPointMake(55, 60)];
        SNPMarkupTextEditorView *editor = nil;
        for (NSView *sub in canvas.subviews) {
            if ([sub isKindOfClass:SNPMarkupTextEditorView.class]) { editor = (SNPMarkupTextEditorView *)sub; break; }
        }
        if (!editor) return SNPTestFail(errBuf, errBufSize, "missing text editor in cropped drag test");
        editor.string = @"Wide Cropped Label";
        [canvas commitActiveTextEditing];
        // Pan selection right by +20pt so text origin becomes negative (-0.2).
        [canvas commitRegion:CGRectMake(70, 50, 100, 100)];
        CGPoint beforeDrag = canvas.textAnnotationsForConfirmation.firstObject.origin;
        if (beforeDrag.x >= 0.0) {
            return SNPTestFail(errBuf, errBufSize, "expected negative text origin after cropping right");
        }
        drag(NSMakePoint(85, 68), NSMakePoint(85, 72)); // +4pt Y
        CGPoint afterDrag = canvas.textAnnotationsForConfirmation.firstObject.origin;
        if (fabs(afterDrag.x - beforeDrag.x) > 1e-5 || fabs(afterDrag.y - (beforeDrag.y + 0.04)) > 1e-5) {
            return SNPTestFail(errBuf, errBufSize, "clipped text jumped horizontally during vertical drag");
        }
        [canvas deleteSelectedText];

        // Tall multi-line un-rebased text taller than selection: dragging horizontally must not jump Y,
        // and dragging upward past y=0 must capture layoutWidth so export remains valid.
        canvas.imageRect = CGRectMake(50, 50, 140, 50);
        canvas.activeTool = SNPMarkupToolText;
        [canvas applyTextFontSizeChoice:20.0];
        [canvas beginNewTextEditingAtViewPoint:CGPointMake(60, 55)];
        editor.string = @"Line 1\nLine 2\nLine 3\nLine 4";
        [canvas commitActiveTextEditing];
        CGPoint tallOrig = canvas.textAnnotationsForConfirmation.firstObject.origin;
        drag(NSMakePoint(70, 62), NSMakePoint(84, 62)); // +14pt X, 0pt Y
        CGPoint tallAfterX = canvas.textAnnotationsForConfirmation.firstObject.origin;
        if (fabs(tallAfterX.y - tallOrig.y) > 1e-5) {
            return SNPTestFail(errBuf, errBufSize, "oversized tall text jumped vertically on horizontal drag");
        }
        drag(NSMakePoint(84, 62), NSMakePoint(84, 42)); // -20pt Y -> origin.y < 0
        SNPMarkupTextAnnotation *tallExport = canvas.textAnnotationsForConfirmation.firstObject;
        if (!tallExport || tallExport.origin.y >= 0.0 || !SNPMarkupTextAnnotationIsValid(tallExport)) {
            return SNPTestFail(errBuf, errBufSize, "oversized tall text dragged upward must stay valid for export");
        }
    }

    // 2. Issue 2: Unified drawing & hit-testing inside imageRect, no ghost handles,
    //    no dark-desktop chrome overflow, and full hidden geometry preserved on resize.
    {
        NSSize canvasSize = NSMakeSize(400, 300);
        SNPTestKeyWindow *win = [[SNPTestKeyWindow alloc] initWithContentRect:NSMakeRect(-2400, -2400, canvasSize.width, canvasSize.height)
                                                                    styleMask:NSWindowStyleMaskBorderless
                                                                      backing:NSBackingStoreBuffered
                                                                        defer:NO];
        win.appearance = [NSAppearance appearanceNamed:NSAppearanceNameAqua];
        SNPMarkupCanvasView *canvas = [[SNPMarkupCanvasView alloc] initWithFrame:NSMakeRect(0, 0, canvasSize.width, canvasSize.height)];
        canvas.appearance = win.appearance;
        canvas.imageRect = CGRectMake(80, 60, 200, 140);
        win.contentView = canvas;
        void (^drag)(NSPoint, NSPoint) = ^(NSPoint s, NSPoint e) {
            [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, s)];
            [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, e)];
            [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, e)];
        };

        // 2A. Partially clipped Redaction: bounds = [-0.25, 0.2, 0.65, 0.5] -> visible x=[80..160], y=[88..158].
        canvas.activeTool = SNPMarkupToolRedact;
        canvas.redactionStyle = SNPRedactionStyleSolid;
        drag(NSMakePoint(100, 88), NSMakePoint(160, 158));
        drag(NSMakePoint(120, 120), NSMakePoint(120, 120)); // Select it.
        SNPCanvasRedactionItem *red = canvas.selectedRedactionItem;
        red.bounds = CGRectMake(-0.25, 0.2, 0.65, 0.5);
        // Raw offscreen left handle at x = 80 - 50 = 30 must NOT hit (no ghost handle).
        if ([canvas redactionHandleAtPoint:CGPointMake(30, 123)] != SNPMarkupResizeNone ||
            [canvas canvasCursorAtPoint:CGPointMake(30, 123)] != NSCursor.arrowCursor) {
            return SNPTestFail(errBuf, errBufSize, "clipped redaction exposed ghost handle outside selection");
        }
        // Clipped left edge at x = 80 must NOT offer a left resize handle.
        if ([canvas redactionHandleAtPoint:CGPointMake(80, 123)] != SNPMarkupResizeNone) {
            return SNPTestFail(errBuf, errBufSize, "clipped redaction left boundary should not expose resize handle");
        }
        // Visible top-mid handle sits at midX of visible [80..160] = 120, NOT raw midX (95).
        if ([canvas redactionHandleAtPoint:CGPointMake(120, 88)] != SNPMarkupResizeTop ||
            [canvas redactionHandleAtPoint:CGPointMake(95, 88)] != SNPMarkupResizeNone) {
            return SNPTestFail(errBuf, errBufSize, "redaction top-mid hit target did not match visible handle");
        }
        // Resize right handle (+20pt) must preserve hidden left (-0.25).
        drag(NSMakePoint(160, 123), NSMakePoint(180, 123));
        if (fabs(red.bounds.origin.x - (-0.25)) > 1e-5 || fabs(CGRectGetMaxX(red.bounds) - 0.5) > 1e-5) {
            return SNPTestFail(errBuf, errBufSize, "resizing clipped redaction truncated hidden left bounds");
        }
        NSBitmapImageRep *redRep = SNPTestRenderViewToWhiteBitmap(canvas, canvasSize);
        if (SNPTestHasNonWhitePixelOutsideRect(redRep, canvas.imageRect)) {
            return SNPTestFail(errBuf, errBufSize, "selected clipped redaction overflowed onto dark desktop");
        }
        [canvas deleteSelectedRedaction];

        // 2B. Partially clipped Rectangle: bounds = [-0.3, 0.2, 0.65, 0.5] -> visible x=[80..150], y=[88..158].
        [canvas snpTestAppendOutline:[[SNPMarkupOutline alloc] initWithBounds:CGRectMake(-0.3, 0.2, 0.65, 0.5)
                                                                  strokeWidth:2 rgb:0xEB3741 shape:SNPMarkupShapeRectangle]];
        drag(NSMakePoint(120, 88), NSMakePoint(120, 88)); // Select it.
        // Offscreen left grip at 80 - 60 - 8 = 12 must NOT hit.
        if ([canvas outlineHandleAtPoint:CGPointMake(12, 123)] != SNPMarkupResizeNone ||
            [canvas canvasCursorAtPoint:CGPointMake(12, 123)] != NSCursor.arrowCursor) {
            return SNPTestFail(errBuf, errBufSize, "clipped rectangle exposed ghost handle outside selection");
        }
        // Visible right grip at 80 + 70 + 8 = 158 must hit and preserve hidden left (-0.3).
        if ([canvas outlineHandleAtPoint:CGPointMake(158, 123)] != SNPMarkupResizeRight) {
            return SNPTestFail(errBuf, errBufSize, "clipped rectangle visible right grip did not hit");
        }
        NSBitmapImageRep *rectRep = SNPTestRenderViewToWhiteBitmap(canvas, canvasSize);
        if (SNPTestHasNonWhitePixelOutsideRect(rectRep, canvas.imageRect)) {
            return SNPTestFail(errBuf, errBufSize, "selected clipped rectangle chrome/handles overflowed onto dark desktop");
        }
        drag(NSMakePoint(158, 123), NSMakePoint(178, 123));
        SNPMarkupOutline *resizedRect = canvas.outlinesForConfirmation.lastObject;
        if (fabs(resizedRect.bounds.origin.x - (-0.3)) > 1e-5 || fabs(CGRectGetMaxX(resizedRect.bounds) - 0.45) > 1e-5) {
            return SNPTestFail(errBuf, errBufSize, "resizing clipped rectangle truncated hidden left bounds");
        }
        [canvas deleteSelectedOutline];

        // 2C. Partially clipped Arrow: (-0.3, 0.5) -> (0.6, 0.5).
        [canvas snpTestAppendOutline:[[SNPMarkupPath alloc] initWithPoints:@[
            [NSValue valueWithPoint:CGPointMake(-0.3, 0.5)],
            [NSValue valueWithPoint:CGPointMake(0.6, 0.5)],
        ] width:2 rgb:0xEB3741 shape:SNPMarkupShapeArrow]];
        drag(NSMakePoint(140, 130), NSMakePoint(140, 130)); // Select it.
        if ([canvas selectedEndpointAtPoint:CGPointMake(20, 130)] != SNPLineDragNew ||
            [canvas selectedEndpointAtPoint:CGPointMake(200, 130)] != SNPLineDragEnd) {
            return SNPTestFail(errBuf, errBufSize, "clipped arrow endpoint hit testing leaked offscreen or missed visible end");
        }
        NSBitmapImageRep *arrowRep = SNPTestRenderViewToWhiteBitmap(canvas, canvasSize);
        if (SNPTestHasNonWhitePixelOutsideRect(arrowRep, canvas.imageRect)) {
            return SNPTestFail(errBuf, errBufSize, "selected clipped arrow handle overflowed onto dark desktop");
        }
        drag(NSMakePoint(200, 130), NSMakePoint(200, 150));
        SNPMarkupPath *editedArrow = (id)canvas.outlinesForConfirmation.lastObject;
        if (fabs(editedArrow.points.firstObject.pointValue.x - (-0.3)) > 1e-5) {
            return SNPTestFail(errBuf, errBufSize, "dragging visible arrow tip truncated hidden start point");
        }
        [canvas deleteSelectedOutline];

        // 2D. Partially clipped Text re-editing (overflowing left, top, right, bottom).
        canvas.imageRect = CGRectMake(40, 40, 260, 160);
        canvas.activeTool = SNPMarkupToolText;
        [canvas applyTextFontFamilyChoice:@""];
        [canvas applyTextFontSizeChoice:28.0];
        [canvas applyTextColorChoice:0xEB3741];
        [canvas beginNewTextEditingAtViewPoint:CGPointMake(50, 48)];
        SNPMarkupTextEditorView *editor = nil;
        for (NSView *sub in canvas.subviews) {
            if ([sub isKindOfClass:SNPMarkupTextEditorView.class]) { editor = (SNPMarkupTextEditorView *)sub; break; }
        }
        if (!editor) return SNPTestFail(errBuf, errBufSize, "missing text editor in clipped re-edit test");
        editor.string = @"Clipped Header Line\nVisible Middle Row 1234567890\nOverflow Bottom Line";
        [canvas commitActiveTextEditing];
        // Crop inward on all 4 sides so text extends beyond left, top, right, and bottom of imageRect.
        [canvas commitRegion:CGRectMake(90, 75, 130, 50)];
        [canvas snpTestSelectTextAtIndex:0];
        NSBitmapImageRep *committedClippedRep = SNPTestRenderViewToWhiteBitmap(canvas, canvasSize);
        if (SNPTestHasNonWhitePixelOutsideRect(committedClippedRep, canvas.imageRect)) {
            return SNPTestFail(errBuf, errBufSize, "selected clipped text border overflowed onto dark desktop");
        }
        SNPTestPixelBounds commitBorder, commitInk;
        SNPTestMeasureCommittedCanvasPixels(committedClippedRep, &commitBorder, &commitInk);
        if (!commitInk.valid) {
            return SNPTestFail(errBuf, errBufSize, "clipped committed text rendered no visible ink");
        }

        [canvas snpTestBeginReEditSelectedText];
        if (!canvas.isEditingText || !CGRectContainsRect(canvas.imageRect, editor.frame) ||
            editor.contentOriginOffset.x >= 0.0 || editor.contentOriginOffset.y >= 0.0) {
            return SNPTestFail(errBuf, errBufSize, "re-editing clipped text overflowed imageRect or lost origin offset");
        }
        NSBitmapImageRep *editingClippedRep = SNPTestRenderViewToWhiteBitmap(canvas, canvasSize);
        if (SNPTestHasNonWhitePixelOutsideRect(editingClippedRep, canvas.imageRect)) {
            return SNPTestFail(errBuf, errBufSize, "re-editing clipped text editor or focus border overflowed onto dark desktop");
        }
        NSBitmapImageRep *editingOnlyRep = SNPTestRenderEditorAtCanvasOrigin(editor, canvasSize);
        SNPTestPixelBounds editBorder, editSel, editInk;
        SNPTestMeasureActiveCanvasPixels(editingClippedRep, editingOnlyRep, &editBorder, &editSel, &editInk);
        (void)editBorder; (void)editSel;
        if (!editInk.valid || abs(editInk.minX - commitInk.minX) > 2 || abs(editInk.maxX - commitInk.maxX) > 2 ||
            abs(editInk.minY - commitInk.minY) > 2 || abs(editInk.maxY - commitInk.maxY) > 2) {
            return SNPTestFail(errBuf, errBufSize, "clipped re-edit text glyphs jumped relative to committed render");
        }
        [canvas cancelActiveTextEditing];
        if (!NSEqualPoints(editor.contentOriginOffset, NSZeroPoint)) {
            return SNPTestFail(errBuf, errBufSize, "canceling clipped re-edit did not reset editor contentOriginOffset");
        }
    }

    // 3. Issue 3: Pan selection so text/redaction becomes completely invisible, then Undo.
    //    Hidden items must NOT be selected, must NOT open strips or draw floating chrome,
    //    and pressing Delete must NOT delete them; expanding back must recover them.
    SNPTestRegionPanel *panel = [[SNPTestRegionPanel alloc] initWithContentRect:CGRectMake(0, 0, 400, 300)
        styleMask:NSWindowStyleMaskBorderless backing:NSBackingStoreBuffered defer:NO];
    CGColorSpaceRef space = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    CGContextRef bgCtx = CGBitmapContextCreate(NULL, 800, 600, 8, 0, space, (CGBitmapInfo)kCGImageAlphaPremultipliedLast);
    CGContextSetRGBFillColor(bgCtx, 1, 1, 1, 1);
    CGContextFillRect(bgCtx, CGRectMake(0, 0, 800, 600));
    id frozen = CFBridgingRelease(CGBitmapContextCreateImage(bgCtx));
    CGContextRelease(bgCtx);
    CGColorSpaceRelease(space);

    // Selection at unflipped (20, 190, 100, 80) -> flipped imageRect = (20, 30, 100, 80).
    NSDictionary *images = @{@(panel.windowNumber): frozen};
    if (!SNPShowMarkupEditor(panel, @[], CGRectMake(20, 190, 100, 80), images,
                             ^(SNPMarkupAction action, CGImageRef image, NSArray *outlines,
                               NSArray *redactions, NSArray *texts, CGFloat imageShortSide, CGRect region) {
        (void)action; (void)image; (void)outlines; (void)redactions; (void)texts; (void)imageShortSide; (void)region;
    })) {
        return SNPTestFail(errBuf, errBufSize, "could not open editor for pan-then-undo visibility test");
    }

    @try {
        SNPMarkupController *controller = activeMarkupController;
        SNPMarkupCanvasView *canvas = panel.contentView.subviews[1];
        CGImageRef crop = SNPCopyDetachedRegionImage((__bridge CGImageRef)frozen, CGRectMake(40, 60, 200, 160));
        SNPSetMarkupImage(crop);
        CGImageRelease(crop);

        void (^drag)(NSPoint, NSPoint) = ^(NSPoint s, NSPoint e) {
            [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, s)];
            [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, e)];
            [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, e)];
        };
        NSEvent *deleteKey = [NSEvent keyEventWithType:NSEventTypeKeyDown location:NSZeroPoint modifierFlags:0
                                             timestamp:0 windowNumber:panel.windowNumber context:nil
                                            characters:@"\x7f" charactersIgnoringModifiers:@"\x7f"
                                             isARepeat:NO keyCode:kVK_Delete];

        // 3A. Text: create, recolor (snapshot selects T1), pan away so T1 is invisible, then Undo.
        [controller snpTestSetActiveTool:SNPMarkupToolText];
        [canvas applyTextFontFamilyChoice:@""];
        [canvas applyTextFontSizeChoice:16.0];
        [canvas applyTextColorChoice:0x20232A];
        [canvas beginNewTextEditingAtViewPoint:CGPointMake(30, 45)];
        SNPMarkupTextEditorView *editor = nil;
        for (NSView *sub in canvas.subviews) {
            if ([sub isKindOfClass:SNPMarkupTextEditorView.class]) { editor = (SNPMarkupTextEditorView *)sub; break; }
        }
        editor.string = @"Hide";
        [canvas commitActiveTextEditing];
        [canvas applyTextColorChoice:0xEB3741]; // Snapshot has selectedTextID = T1, color = 0x20232A.

        [controller snpTestSetActiveTool:SNPMarkupToolNone];
        // Pan selection +200pt right so T1 is completely offscreen.
        drag(NSMakePoint(100, 90), NSMakePoint(300, 90));
        if (canvas.textAnnotationsForConfirmation.count != 0) {
            return SNPTestFail(errBuf, errBufSize, "expected text to be completely clipped after panning");
        }
        [controller undoMarkupAction:nil];
        if (canvas.hasSelectedText || [controller activeSecondaryStrip] != nil) {
            return SNPTestFail(errBuf, errBufSize, "undo after pan selected completely invisible text or opened text strip");
        }
        NSBitmapImageRep *hiddenTextRep = SNPTestRenderViewToWhiteBitmap(canvas, canvas.bounds.size);
        if (SNPTestHasNonWhitePixelOutsideRect(hiddenTextRep, CGRectZero)) {
            return SNPTestFail(errBuf, errBufSize, "undo after pan drew floating selection chrome for hidden text");
        }
        [controller handleKeyEvent:deleteKey];
        // Pan back left -200pt -> T1 must still exist with its undone color (0x20232A)!
        drag(NSMakePoint(270, 70), NSMakePoint(70, 70));
        SNPMarkupTextAnnotation *recoveredText = canvas.textAnnotationsForConfirmation.firstObject;
        if (!recoveredText || recoveredText.rgb != 0x20232A) {
            return SNPTestFail(errBuf, errBufSize, "hidden text was deleted or lost undone color after pan+undo+Delete");
        }

        // 3B. Redaction: draw, select, delete (snapshot selects R1), pan away so R1 is invisible,
        //     switch to Redact, Undo -> R1 must NOT be selected and Delete must NOT remove it.
        [controller snpTestSetActiveTool:SNPMarkupToolRedact];
        canvas.redactionStyle = SNPRedactionStyleSolid;
        drag(NSMakePoint(25, 35), NSMakePoint(55, 65));
        drag(NSMakePoint(40, 50), NSMakePoint(40, 50)); // Select R1.
        [canvas deleteSelectedRedaction]; // Snapshot has R1 and selectedRedactionID = R1.

        [controller snpTestSetActiveTool:SNPMarkupToolNone];
        drag(NSMakePoint(100, 90), NSMakePoint(300, 90)); // Pan +200pt right.
        [controller snpTestSetActiveTool:SNPMarkupToolRedact];
        [controller undoMarkupAction:nil];
        if (canvas.hasSelectedRedaction) {
            return SNPTestFail(errBuf, errBufSize, "undo after pan selected completely invisible redaction");
        }
        [controller handleKeyEvent:deleteKey];
        // Pan back left -200pt -> R1 must still exist!
        [controller snpTestSetActiveTool:SNPMarkupToolNone];
        drag(NSMakePoint(270, 70), NSMakePoint(70, 70));
        if (canvas.redactionsForConfirmation.count != 1) {
            return SNPTestFail(errBuf, errBufSize, "hidden redaction was accidentally deleted after pan+undo+Delete");
        }
    } @finally {
        SNPCancelMarkupEditor();
        [panel close];
    }

    return 0;
}

int SNPTestTextMarkupInteractions(char *errBuf, size_t errBufSize) {
    @autoreleasepool {
        NSString *const recentKey = @"SnipTickRecentTextFontFamilies";
        id savedStyle = [NSUserDefaults.standardUserDefaults objectForKey:SNPMarkupTextStyleKey];
        id savedRecent = [NSUserDefaults.standardUserDefaults objectForKey:recentKey];
        [NSUserDefaults.standardUserDefaults removeObjectForKey:SNPMarkupTextStyleKey];
        [NSUserDefaults.standardUserDefaults removeObjectForKey:recentKey];
        @try {
            int pathRC = SNPTestPathMarkup(errBuf, errBufSize);
            if (pathRC != 0) return pathRC;
            int reviewRC = SNPTestMarkupReviewRegressions(errBuf, errBufSize);
            if (reviewRC != 0) return reviewRC;
            int croppedRC = SNPTestCroppedMarkupReviewFixes(errBuf, errBufSize);
            if (croppedRC != 0) return croppedRC;
            int geoRC = SNPTestTextPresentationGeometry(errBuf, errBufSize);
            if (geoRC != 0) return geoRC;
            // 1. Key routing during CJK IME composition (inline text & font picker search).
            if (SNPMarkupResolveKeyAction(kVK_Return, 0, @"\r", YES, YES, NO, NO, NO, NO, NO) != SNPMarkupKeyPassThrough) {
                return SNPTestFail(errBuf, errBufSize, "Return during IME composition must pass through");
            }
            if (SNPMarkupResolveKeyAction(kVK_Escape, 0, @"", YES, YES, NO, NO, NO, NO, NO) != SNPMarkupKeyPassThrough) {
                return SNPTestFail(errBuf, errBufSize, "Escape during IME composition must pass through");
            }
            if (SNPMarkupResolveKeyAction(kVK_ANSI_C, NSEventModifierFlagCommand, @"c", YES, YES, NO, NO, NO, NO, NO) != SNPMarkupKeyPassThrough) {
                return SNPTestFail(errBuf, errBufSize, "Cmd+C during IME composition must pass through");
            }
            if (SNPMarkupResolveKeyAction(kVK_Return, 0, @"\r", NO, NO, YES, YES, NO, NO, NO) != SNPMarkupKeyPassThrough) {
                return SNPTestFail(errBuf, errBufSize, "Return during font search IME composition must pass through");
            }
            if (SNPMarkupResolveKeyAction(kVK_Escape, 0, @"", NO, NO, YES, YES, NO, NO, NO) != SNPMarkupKeyPassThrough) {
                return SNPTestFail(errBuf, errBufSize, "Escape during font search IME composition must pass through");
            }

            // 2. Key routing while editing text (not composing).
            if (SNPMarkupResolveKeyAction(kVK_Return, 0, @"\r", YES, NO, NO, NO, NO, NO, NO) != SNPMarkupKeyCommitText) {
                return SNPTestFail(errBuf, errBufSize, "Return while editing text must commit text, not copy screenshot");
            }
            if (SNPMarkupResolveKeyAction(kVK_Return, NSEventModifierFlagShift, @"\r", YES, NO, NO, NO, NO, NO, NO) != SNPMarkupKeyPassThrough) {
                return SNPTestFail(errBuf, errBufSize, "Shift+Return while editing text must insert newline");
            }
            if (SNPMarkupResolveKeyAction(kVK_Escape, 0, @"", YES, NO, NO, NO, NO, NO, NO) != SNPMarkupKeyCancelText) {
                return SNPTestFail(errBuf, errBufSize, "Escape while editing text must cancel text edit, not cancel screenshot");
            }
            if (SNPMarkupResolveKeyAction(kVK_ANSI_C, NSEventModifierFlagCommand, @"c", YES, NO, NO, NO, NO, NO, NO) != SNPMarkupKeyPassThrough) {
                return SNPTestFail(errBuf, errBufSize, "Cmd+C while editing text must not trigger screenshot copy");
            }
            if (SNPMarkupResolveKeyAction(kVK_ANSI_Z, NSEventModifierFlagCommand, @"z", YES, NO, NO, NO, NO, NO, NO) != SNPMarkupKeyPassThrough) {
                return SNPTestFail(errBuf, errBufSize, "Cmd+Z while editing text must not trigger screenshot undo");
            }

            // 3. Key routing while font picker or size popup is open (not composing).
            if (SNPMarkupResolveKeyAction(kVK_Escape, 0, @"", NO, NO, YES, NO, NO, YES, NO) != SNPMarkupKeyCloseFontPicker) {
                return SNPTestFail(errBuf, errBufSize, "Escape with font picker open must close picker, not cancel screenshot");
            }
            if (SNPMarkupResolveKeyAction(kVK_Return, 0, @"\r", NO, NO, YES, NO, NO, YES, NO) != SNPMarkupKeyFontPickerConfirm) {
                return SNPTestFail(errBuf, errBufSize, "Return with font picker open must confirm font, not copy screenshot");
            }
            if (SNPMarkupResolveKeyAction(kVK_Escape, 0, @"", NO, NO, NO, NO, YES, YES, NO) != SNPMarkupKeyCloseSizePopup) {
                return SNPTestFail(errBuf, errBufSize, "Escape with size popup open must close popup");
            }

            // 4. Key routing when NOT editing (quick copy, cancel, Delete selected text, chronological Undo).
            if (SNPMarkupResolveKeyAction(kVK_Return, 0, @"\r", NO, NO, NO, NO, NO, YES, NO) != SNPMarkupKeyConfirmScreenshot) {
                return SNPTestFail(errBuf, errBufSize, "Return when not editing must keep quick copy screenshot");
            }
            if (SNPMarkupResolveKeyAction(kVK_ANSI_C, NSEventModifierFlagCommand, @"c", NO, NO, NO, NO, NO, YES, NO) != SNPMarkupKeyConfirmScreenshot) {
                return SNPTestFail(errBuf, errBufSize, "Cmd+C when not editing must keep quick copy screenshot");
            }
            if (SNPMarkupResolveKeyAction(kVK_Delete, 0, @"", NO, NO, NO, NO, NO, YES, NO) != SNPMarkupKeyDeleteSelectedText) {
                return SNPTestFail(errBuf, errBufSize, "Delete with selected text must delete selected text");
            }
            if (SNPMarkupResolveKeyAction(kVK_Escape, 0, @"", NO, NO, NO, NO, NO, YES, NO) != SNPMarkupKeyCancelScreenshot) {
                return SNPTestFail(errBuf, errBufSize, "Escape when not editing must cancel screenshot");
            }
            if (SNPMarkupResolveKeyAction(kVK_ANSI_Z, NSEventModifierFlagCommand, @"z", NO, NO, NO, NO, NO, YES, NO) != SNPMarkupKeyUndoMarkup) {
                return SNPTestFail(errBuf, errBufSize, "Cmd+Z when not editing must undo markup");
            }
            if (SNPMarkupResolveKeyAction(kVK_ANSI_T, NSEventModifierFlagCommand, @"t", NO, NO, NO, NO, NO, YES, NO) != SNPMarkupKeyTranslateScreenshot) {
                return SNPTestFail(errBuf, errBufSize, "Cmd+T when not editing must trigger screenshot translation");
            }
            if (SNPMarkupResolveKeyAction(kVK_ANSI_T, NSEventModifierFlagCommand, @"t", YES, NO, NO, NO, NO, NO, NO) != SNPMarkupKeyPassThrough) {
                return SNPTestFail(errBuf, errBufSize, "Cmd+T while editing text must not exit markup");
            }
            if (SNPMarkupResolveKeyAction(kVK_ANSI_T, NSEventModifierFlagCommand, @"t", NO, NO, YES, NO, NO, NO, NO) != SNPMarkupKeyPassThrough) {
                return SNPTestFail(errBuf, errBufSize, "Cmd+T while font picker is open must pass through");
            }

            // 5. Toolbar groups: annotation, capture modes, exit and copy.
            SNPMarkupToolbarView *toolbar = [[SNPMarkupToolbarView alloc] initWithFrame:NSMakeRect(0, 0, 400, 44) showsScrollButton:YES];
            NSStackView *stack = nil;
            for (NSView *sub in toolbar.surfaceView.subviews) {
                if ([sub isKindOfClass:[NSStackView class]]) {
                    stack = (NSStackView *)sub;
                    break;
                }
            }
            if (!stack) return SNPTestFail(errBuf, errBufSize, "toolbar stack missing");
            NSArray<NSView *> *arranged = stack.arrangedSubviews;
            if (arranged.count != 14) return SNPTestFail(errBuf, errBufSize, "unexpected toolbar button count");
            if (arranged[0] != toolbar.rectangleButton ||
                arranged[1] != toolbar.circleButton ||
                arranged[2] != toolbar.lineButton ||
                arranged[3] != toolbar.penButton ||
                arranged[4] != toolbar.redactButton ||
                arranged[5] != toolbar.textButton ||
                arranged[6] != toolbar.undoButton ||
                arranged[8] != toolbar.recognizeTextButton ||
                arranged[9] != toolbar.translateButton ||
                arranged[10] != toolbar.scrollButton ||
                arranged[12] != toolbar.cancelButton ||
                arranged[13] != toolbar.confirmButton) {
                return SNPTestFail(errBuf, errBufSize, "toolbar icon order mismatch");
            }

            if (toolbar.lineButton.image != SNPMarkupToolbarImage(@"arrow.up.right"))
                return SNPTestFail(errBuf, errBufSize, "line tool must always show the single arrow");
            if (!toolbar.scrollButton.image ||
                toolbar.scrollButton.accentSelected || !toolbar.scrollButton.hint.length)
                return SNPTestFail(errBuf, errBufSize, "scroll entry must be a neutral icon with a tooltip");

            SNPScrollToolbar *scrollBar = [[SNPScrollToolbar alloc] initWithFrame:NSZeroRect];
            for (NSView *bar in @[toolbar, scrollBar]) {
                [bar setFrameSize:bar.fittingSize];
                [bar layoutSubtreeIfNeeded];
            }
            NSArray *scrollActions = @[scrollBar.previewButton, scrollBar.cancelButton, scrollBar.confirmButton];
            for (NSView *view in [arranged arrayByAddingObjectsFromArray:scrollActions]) {
                if (![view isKindOfClass:SNPMarkupIconButton.class]) continue;
                NSImage *icon = ((SNPMarkupIconButton *)view).image;
                if (!icon.isTemplate || !NSEqualSizes(icon.size, NSMakeSize(24, 24)))
                    return SNPTestFail(errBuf, errBufSize, "toolbar needs a template symbol that fits its button");
                NSInteger height = 14;
                if (view == toolbar.rectangleButton || view == toolbar.confirmButton || view == scrollBar.confirmButton) height = 13;
                if (view == toolbar.circleButton) height = 15;
                if (view == toolbar.lineButton) height = 13;
                if (view == toolbar.redactButton || view == toolbar.cancelButton || view == scrollBar.cancelButton) height = 12;
                for (NSInteger scale = 1; scale <= 2; scale++) {
                    // Odd point heights straddle pixel boundaries when centered at 1x.
                    NSInteger tolerance = (height * scale) % 2;
                    CGRect ink = SNPToolbarInkBounds(SNPToolbarBitmap(icon, scale));
                    if (fabs(ink.size.height - height * scale) > tolerance || CGRectGetMidY(ink) != 12 * scale ||
                        fabs(CGRectGetMidX(ink) - 12 * scale) > 1) {
                        return SNPTestFail(errBuf, errBufSize, "toolbar symbol must be centered at its optical height at 1x and 2x");
                    }
                }
            }
            if (!NSEqualSizes(toolbar.frame.size, scrollBar.frame.size))
                return SNPTestFail(errBuf, errBufSize, "toolbar size changed on entering scroll capture");
            CGRect testScreen = CGRectMake(0, 0, 1440, 900);
            CGRect testRegion = CGRectMake(240, 140, 560, 380);
            CGPoint outerOrigin = SNPMarkupComputeToolbarOrigin(testScreen, testScreen, testRegion, toolbar.frame.size);
            CGPoint scrollOrigin = SNPMarkupComputeToolbarOrigin(testScreen, testScreen, testRegion, scrollBar.frame.size);
            if (!CGPointEqualToPoint(outerOrigin, scrollOrigin))
                return SNPTestFail(errBuf, errBufSize, "toolbar origin shifted on entering scroll capture");
            for (NSArray<NSView *> *pair in @[@[toolbar.cancelButton, scrollBar.cancelButton],
                                              @[toolbar.confirmButton, scrollBar.confirmButton]]) {
                NSRect outer = [pair[0] convertRect:pair[0].bounds toView:toolbar];
                NSRect inner = [pair[1] convertRect:pair[1].bounds toView:scrollBar];
                if (!NSEqualRects(outer, inner))
                    return SNPTestFail(errBuf, errBufSize, "toolbar right group geometry drifted on entering scroll capture");
            }
            NSRect scrollPreviewRect = [scrollBar.previewButton convertRect:scrollBar.previewButton.bounds toView:scrollBar];
            NSRect scrollDivRect = [scrollBar.dividerView convertRect:scrollBar.dividerView.bounds toView:scrollBar];
            NSRect scrollAnnotateRect = [scrollBar.annotateButton convertRect:scrollBar.annotateButton.bounds toView:scrollBar];
            NSRect scrollCancelRect = [scrollBar.cancelButton convertRect:scrollBar.cancelButton.bounds toView:scrollBar];
            if (NSMaxX(scrollPreviewRect) >= NSMinX(scrollDivRect) ||
                NSMaxX(scrollDivRect) >= NSMinX(scrollAnnotateRect) ||
                NSMaxX(scrollAnnotateRect) >= NSMinX(scrollCancelRect)) {
                return SNPTestFail(errBuf, errBufSize, "scroll toolbar annotate button ordering invalid");
            }
            NSArray<NSArray *> *statusCases = @[
                @[@"Preparing Screenshot\u2026", @"", @NO],
                @[@"Stitching", @"950", @NO],
                @[@"Return to last match", @"1,110", @YES],
                @[@"Length limit reached", @"16,383", @YES],
                @[@"正在准备截图\u2026", @"", @NO],
                @[@"正在拼接", @"950", @NO],
                @[@"请滚回上次衔接处", @"1,110", @YES],
                @[@"已达到长度上限", @"16,383", @YES],
            ];
            for (NSArray *item in statusCases) {
                NSString *st = item[0];
                NSString *ht = ((NSString *)item[1]).length ? item[1] : nil;
                BOOL warn = [item[2] boolValue];
                [scrollBar showStatus:st height:ht warning:warn];
                [scrollBar layoutSubtreeIfNeeded];
                if (!NSEqualSizes(scrollBar.fittingSize, toolbar.frame.size))
                    return SNPTestFail(errBuf, errBufSize, "scroll toolbar size drifted across localized status");
                NSRect labelRect = [scrollBar.statusLabel convertRect:scrollBar.statusLabel.bounds toView:scrollBar];
                NSRect previewRect = [scrollBar.previewButton convertRect:scrollBar.previewButton.bounds toView:scrollBar];
                if (ceil(scrollBar.statusLabel.cell.cellSize.width) > NSWidth(labelRect) + 0.5)
                    return SNPTestFail(errBuf, errBufSize, "scroll toolbar status truncated in localized state");
                if (NSMaxX(labelRect) + 4.5 > NSMinX(previewRect))
                    return SNPTestFail(errBuf, errBufSize, "scroll toolbar status collided with preview button");
            }

            // 6. Canvas defaults, inline text commit on tool switch, re-edit + cancel revert, style update, delete, and chronological undo.
            SNPMarkupCanvasView *canvas = [[SNPMarkupCanvasView alloc] initWithFrame:NSMakeRect(0, 0, 600, 400)];
            if (canvas.textFontFamily.length != 0 ||
                fabs(canvas.textFontSize - 24.0) > 0.01 ||
                canvas.textColorRGB != 0x20232A) {
                return SNPTestFail(errBuf, errBufSize, "unexpected default text style");
            }
            canvas.imageRect = CGRectMake(50, 50, 500, 300);
            canvas.activeTool = SNPMarkupToolText;

            // Place first text and commit via tool switch (must NOT drop entered text).
            [canvas beginNewTextEditingAtViewPoint:CGPointMake(120, 120)];
            if (!canvas.isEditingText) return SNPTestFail(errBuf, errBufSize, "canvas failed to enter inline text editing");
            SNPMarkupTextEditorView *editor = nil;
            for (NSView *sub in canvas.subviews) {
                if ([sub isKindOfClass:[SNPMarkupTextEditorView class]]) {
                    editor = (SNPMarkupTextEditorView *)sub;
                    break;
                }
            }
            if (!editor) return SNPTestFail(errBuf, errBufSize, "inline text editor subview missing");
            // A large CJK-only line uses the fallback font's native line metrics.
            // Keep the visible edit outline snug around that line and its caret.
            [canvas applyTextFontSizeChoice:72.0];
            editor.string = @"啊舒服撒发";
            [editor didChangeText];
            [editor.layoutManager ensureLayoutForTextContainer:editor.textContainer];
            NSRect inkLayout = [editor.layoutManager usedRectForTextContainer:editor.textContainer];
            if (NSHeight(inkLayout) <= 0.0 ||
                fabs(NSHeight(editor.frame) - NSMaxY(inkLayout)) > 2.0 ||
                NSWidth(editor.frame) - NSMaxX(inkLayout) > 4.0) {
                return SNPTestFail(errBuf, errBufSize, "editor outline has asymmetric slack around a CJK line");
            }
            if ([NSFontManager.sharedFontManager.availableFontFamilies containsObject:@"Hiragino Sans"]) {
                [editor applyFontFamily:@"Hiragino Sans" fontSize:72.0 rgb:0x20232A];
                editor.string = @"啊舒服 12";
                [editor didChangeText];
                NSRect outline = [editor focusOutlineRect];
                if (!NSEqualRects(outline, editor.bounds)) {
                    return SNPTestFail(errBuf, errBufSize, "focus outline diverged from authoritative editor layout bounds");
                }
                if (NSHeight(editor.bounds) > 76.0) {
                    return SNPTestFail(errBuf, errBufSize, "Hiragino Sans single line still inflated by trailing font leading");
                }
            }
            [canvas applyTextFontSizeChoice:24.0];
            editor.string = @"Hello 世界";
            canvas.activeTool = SNPMarkupToolRectangle; // Switch tools while typing!
            if (canvas.isEditingText) return SNPTestFail(errBuf, errBufSize, "tool switch did not close inline text editing");
            NSArray<SNPMarkupTextAnnotation *> *afterSwitch = [canvas textAnnotationsForConfirmation];
            if (afterSwitch.count != 1 || ![afterSwitch[0].text isEqualToString:@"Hello 世界"]) {
                return SNPTestFail(errBuf, errBufSize, "tool switch dropped entered text");
            }

            // Re-edit first text and cancel via Esc -> must preserve original text without dropping it.
            canvas.activeTool = SNPMarkupToolText;
            [canvas snpTestSelectTextAtIndex:0];
            [canvas snpTestBeginReEditSelectedText];
            editor.string = @"Draft Unsaved";
            [canvas cancelActiveTextEditing];
            NSArray<SNPMarkupTextAnnotation *> *afterCancelEdit = [canvas textAnnotationsForConfirmation];
            if (afterCancelEdit.count != 1 || ![afterCancelEdit[0].text isEqualToString:@"Hello 世界"]) {
                return SNPTestFail(errBuf, errBufSize, "canceling re-edit did not restore original text");
            }

            // Add an outline after the text annotation, then add a second text annotation.
            SNPMarkupOutline *rect = [[SNPMarkupOutline alloc] initWithBounds:CGRectMake(0.1, 0.1, 0.3, 0.3)
                                                                  strokeWidth:2.0
                                                                          rgb:0xEB3741
                                                                        shape:SNPMarkupShapeRectangle];
            [canvas snpTestAppendOutline:rect];

            canvas.activeTool = SNPMarkupToolText;
            [canvas beginNewTextEditingAtViewPoint:CGPointMake(200, 200)];
            editor.string = @"Second Label";
            [canvas commitActiveTextEditing];
            if ([canvas textAnnotationsForConfirmation].count != 2 || [canvas outlinesForConfirmation].count != 1) {
                return SNPTestFail(errBuf, errBufSize, "expected 2 text annotations and 1 outline");
            }

            // Style update in place on selected second text annotation.
            [canvas applyTextFontSizeChoice:36.0];
            [canvas applyTextColorChoice:0xEB3741];
            NSArray<SNPMarkupTextAnnotation *> *styled = [canvas textAnnotationsForConfirmation];
            if (styled.count != 2 || fabs(styled[1].fontSize - 36.0) > 0.01 || styled[1].rgb != 0xEB3741) {
                return SNPTestFail(errBuf, errBufSize, "style update did not apply in place to selected text");
            }

            // Delete selected text annotation, then verify chronological undo restores in reverse order.
            [canvas deleteSelectedText];
            if ([canvas textAnnotationsForConfirmation].count != 1) {
                return SNPTestFail(errBuf, errBufSize, "deleteSelectedText failed to remove selected text");
            }
            [canvas undoLastMarkup]; // Undo Delete -> restores 2nd text
            if ([canvas textAnnotationsForConfirmation].count != 2) {
                return SNPTestFail(errBuf, errBufSize, "undo after delete did not restore text");
            }
            [canvas undoLastMarkup]; // Undo Color change
            [canvas undoLastMarkup]; // Undo Size change
            [canvas undoLastMarkup]; // Undo 2nd text creation
            if ([canvas textAnnotationsForConfirmation].count != 1 || [canvas outlinesForConfirmation].count != 1) {
                return SNPTestFail(errBuf, errBufSize, "chronological undo failed to remove 2nd text while keeping outline");
            }
            [canvas undoLastMarkup]; // Undo outline creation
            if ([canvas textAnnotationsForConfirmation].count != 1 || [canvas outlinesForConfirmation].count != 0) {
                return SNPTestFail(errBuf, errBufSize, "chronological undo failed to remove outline while keeping 1st text");
            }
            [canvas undoLastMarkup]; // Undo 1st text creation
            if ([canvas textAnnotationsForConfirmation].count != 0 || canvas.hasCommittedMarkup) {
                return SNPTestFail(errBuf, errBufSize, "chronological undo failed to clear 1st text");
            }

            // 7. Local font catalog & bounded recent font list.
            NSArray<NSString *> *families = SNPMarkupAvailableLocalFontFamilies();
            if (families.count == 0) {
                return SNPTestFail(errBuf, errBufSize, "no local font families enumerated");
            }
            for (NSString *fam in families) {
                if ([fam hasPrefix:@"."]) {
                    return SNPTestFail(errBuf, errBufSize, "internal dot-prefixed font leaked into local font catalog");
                }
            }
            if (SNPMarkupRecentTextFontFamilies().count != 0) {
                return SNPTestFail(errBuf, errBufSize, "expected empty recent fonts initially");
            }
            NSUInteger toRecord = MIN(families.count, SNPMarkupMaxRecentTextFonts + 3);
            for (NSUInteger i = 0; i < toRecord; i++) {
                SNPMarkupRecordRecentTextFontFamily(families[i]);
            }
            NSArray<NSString *> *recent = SNPMarkupRecentTextFontFamilies();
            if (recent.count > SNPMarkupMaxRecentTextFonts || recent.count == 0) {
                return SNPTestFail(errBuf, errBufSize, "recent fonts list not bounded properly");
            }
            if (toRecord > 0 && ![recent.firstObject isEqualToString:families[toRecord - 1]]) {
                return SNPTestFail(errBuf, errBufSize, "recent fonts list not in MRU order");
            }

            return 0;
        } @finally {
            if (savedStyle) [NSUserDefaults.standardUserDefaults setObject:savedStyle forKey:SNPMarkupTextStyleKey];
            else [NSUserDefaults.standardUserDefaults removeObjectForKey:SNPMarkupTextStyleKey];
            if (savedRecent) [NSUserDefaults.standardUserDefaults setObject:savedRecent forKey:recentKey];
            else [NSUserDefaults.standardUserDefaults removeObjectForKey:recentKey];
        }
    }
}

static CGImageRef SNPTestCreateSolidRGBImage(size_t width, size_t height, uint8_t r, uint8_t g, uint8_t b) CF_RETURNS_RETAINED {
    CGColorSpaceRef sRGB = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    if (!sRGB) return NULL;
    CGContextRef ctx = CGBitmapContextCreate(NULL, width, height, 8, width * 4, sRGB,
        (CGBitmapInfo)(kCGImageAlphaPremultipliedFirst | kCGBitmapByteOrder32Little));
    CGColorSpaceRelease(sRGB);
    if (!ctx) return NULL;
    CGContextSetRGBFillColor(ctx, r / 255.0, g / 255.0, b / 255.0, 1.0);
    CGContextFillRect(ctx, CGRectMake(0, 0, (CGFloat)width, (CGFloat)height));
    CGImageRef image = CGBitmapContextCreateImage(ctx);
    CGContextRelease(ctx);
    return image;
}

static void SNPTestDragOnView(SNPMarkupCanvasView *canvas, CGPoint start, CGPoint end) {
    [canvas mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, canvas, start)];
    [canvas mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, canvas, end)];
    [canvas mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, canvas, end)];
}

int SNPTestScrollMarkupEditor(char *errBuf, size_t errBufSize) {
    @autoreleasepool {
        // 1. Deterministic workspace layout checks: standard screen, wide image + collapse, narrow screen.
        CGRect screen1440 = CGRectMake(0, 0, 1440, 900);
        CGRect visible1440 = CGRectMake(0, 25, 1440, 840);
        CGSize badgeSz = CGSizeMake(92, 22);
        CGSize zoomSz = CGSizeMake(96, 24);
        CGSize tbSz = CGSizeMake(SNPMarkupToolbarStandardWidth, 38);

        SNPScrollMarkupLayout stdOpen = SNPComputeScrollMarkupLayout(
            screen1440, visible1440, CGSizeMake(640, 1920), badgeSz, zoomSz, tbSz);
        if (!stdOpen.minimapAvailable || CGRectIsEmpty(stdOpen.minimapFrame)) {
            return SNPTestFail(errBuf, errBufSize, "minimap should be visible on standard desktop");
        }
        if (CGRectGetMinX(stdOpen.minimapFrame) <= CGRectGetMaxX(stdOpen.canvasFrame) ||
            CGRectGetMinY(stdOpen.minimapFrame) != CGRectGetMinY(stdOpen.canvasFrame) ||
            CGRectGetHeight(stdOpen.minimapFrame) != CGRectGetHeight(stdOpen.canvasFrame)) {
            return SNPTestFail(errBuf, errBufSize, "minimap frame not aligned beside canvas");
        }
        if (CGRectGetMinX(stdOpen.sizeBadgeFrame) != CGRectGetMinX(stdOpen.canvasFrame) ||
            CGRectGetMaxX(stdOpen.zoomPillFrame) != CGRectGetMaxX(stdOpen.canvasFrame) ||
            CGRectIntersectsRect(stdOpen.sizeBadgeFrame, stdOpen.zoomPillFrame) ||
            CGRectGetMaxY(stdOpen.sizeBadgeFrame) >= CGRectGetMinY(stdOpen.canvasFrame)) {
            return SNPTestFail(errBuf, errBufSize, "top size badge / zoom pill alignment invalid");
        }
        if (CGRectGetMinY(stdOpen.toolbarFrame) <= CGRectGetMaxY(stdOpen.canvasFrame) ||
            CGRectGetMaxY(stdOpen.toolbarFrame) + 38.0 > CGRectGetMaxY(visible1440)) {
            return SNPTestFail(errBuf, errBufSize, "toolbar frame missing style strip room inside visible screen");
        }

        SNPScrollMarkupLayout wideOpen = SNPComputeScrollMarkupLayout(
            screen1440, visible1440, CGSizeMake(1360, 2800), badgeSz, zoomSz, tbSz);
        if (wideOpen.fitScale >= 1.0 || CGRectGetMaxX(wideOpen.minimapFrame) > CGRectGetMaxX(visible1440)) {
            return SNPTestFail(errBuf, errBufSize, "wide image should fit beside reserved minimap space");
        }

        SNPScrollMarkupLayout narrow = SNPComputeScrollMarkupLayout(
            CGRectMake(0, 0, 420, 700), CGRectMake(0, 25, 420, 650), CGSizeMake(400, 1800), badgeSz, zoomSz, tbSz);
        if (narrow.minimapAvailable || !CGRectIsEmpty(narrow.minimapFrame)) {
            return SNPTestFail(errBuf, errBufSize, "narrow viewport should hide minimap gracefully");
        }

        // 2. Minimap thumbnail downscaling caps ultra-tall images safely while preserving aspect ratio.
        CGImageRef ultraTall = SNPTestCreateSolidRGBImage(640, 8000, 248, 250, 252);
        if (!ultraTall) return SNPTestFail(errBuf, errBufSize, "failed to create ultra-tall test image");
        CGImageRef ultraThumb = SNPCreateScrollMinimapThumbnail(ultraTall, 134.0, 2.0);
        CGImageRelease(ultraTall);
        if (!ultraThumb) return SNPTestFail(errBuf, errBufSize, "failed to create minimap thumbnail");
        size_t tw = CGImageGetWidth(ultraThumb), th = CGImageGetHeight(ultraThumb);
        SNPScrollMarkupMinimapContentView *map = [[SNPScrollMarkupMinimapContentView alloc]
            initWithFrame:NSMakeRect(0, 0, 134, 510)];
        map.thumbnail = ultraThumb;
        CGImageRelease(ultraThumb);
        map.visibleFraction = 250.0 / 16000.0;
        CGRect paper = [map paperImageRect];
        for (NSNumber *fraction in @[@0.1, @0.9]) {
            NSPoint click = NSMakePoint(CGRectGetMidX(paper), CGRectGetMinY(paper) + fraction.doubleValue * CGRectGetHeight(paper));
            [map mouseDown:SNPTestRegionMouse(NSEventTypeLeftMouseDown, map, click)];
            [map mouseDragged:SNPTestRegionMouse(NSEventTypeLeftMouseDragged, map, click)];
            [map mouseUp:SNPTestRegionMouse(NSEventTypeLeftMouseUp, map, click)];
            CGFloat center = map.scrollRatio * (16000.0 - 250.0) + 125.0;
            if (fabs(center - 16000.0 * fraction.doubleValue) > 1.0) {
                return SNPTestFail(errBuf, errBufSize, "minimum handle height displaced minimap click");
            }
        }
        if (th > 1600 || tw == 0 || fabs(((double)th / (double)tw) - (8000.0 / 640.0)) > 0.25) {
            return SNPTestFail(errBuf, errBufSize, "minimap thumbnail exceeded memory bound or distorted aspect ratio");
        }

        // 3. Long-screenshot toolbar verifies optical symbols & exact 419x38 size.
        SNPMarkupToolbarView *scrollMarkupBar = [[SNPMarkupToolbarView alloc] initWithFrame:NSZeroRect scrollMarkupMode:YES];
        [scrollMarkupBar setFrameSize:scrollMarkupBar.fittingSize];
        [scrollMarkupBar layoutSubtreeIfNeeded];
        if (NSWidth(scrollMarkupBar.frame) != SNPMarkupToolbarStandardWidth || NSHeight(scrollMarkupBar.frame) != 38) {
            return SNPTestFail(errBuf, errBufSize, "scroll markup toolbar size mismatch");
        }
        if (!scrollMarkupBar.panButton || !scrollMarkupBar.minimapButton || !scrollMarkupBar.recognizeTextButton ||
            scrollMarkupBar.translateButton || scrollMarkupBar.scrollButton) {
            return SNPTestFail(errBuf, errBufSize, "scroll markup toolbar button set mismatch");
        }

        // 4. End-to-end live editor: Retina 1280x3840 (displayRegion 640x480 -> 2x), minimap scrubbing, zoom,
        //    tool switches, drawing across scrolled positions, undo, and full-res compositing.
        CGImageRef longImg = SNPTestCreateSolidRGBImage(1280, 3840, 255, 255, 255);
        if (!longImg) return SNPTestFail(errBuf, errBufSize, "failed to create Retina long test image");

        __block SNPMarkupAction gotAction = SNPMarkupActionCancel;
        __block CGImageRef gotImage = NULL;
        __block NSArray<SNPMarkupOutline *> *gotOutlines = nil;
        __block NSArray<SNPRedactionMark *> *gotRedactions = nil;
        __block NSArray<SNPMarkupTextAnnotation *> *gotTexts = nil;
        __block CGFloat gotShortSide = 0;

        CGRect displayRegion = CGRectMake(120, 80, 640, 480);
        BOOL shown = SNPShowScrollMarkupEditor(NSScreen.mainScreen, longImg, displayRegion,
            ^(SNPMarkupAction action, CGImageRef img,
              NSArray<SNPMarkupOutline *> *outlines,
              NSArray<SNPRedactionMark *> *redactions,
              NSArray<SNPMarkupTextAnnotation *> *texts,
              CGFloat shortSide, CGRect region) {
                (void)region;
                gotAction = action;
                gotImage = img ? CGImageRetain(img) : NULL;
                gotOutlines = [outlines copy];
                gotRedactions = [redactions copy];
                gotTexts = [texts copy];
                gotShortSide = shortSide;
            });
        if (!shown || !activeScrollMarkupController) {
            CGImageRelease(longImg);
            return SNPTestFail(errBuf, errBufSize, "failed to show scroll markup editor");
        }

        SNPScrollMarkupController *ctrl = activeScrollMarkupController;
        if (fabs([ctrl testPixelsPerPoint] - 2.0) > 0.01 ||
            !CGSizeEqualToSize([ctrl testBaseSize], CGSizeMake(640, 1920))) {
            SNPCancelMarkupEditor();
            CGImageRelease(longImg);
            return SNPTestFail(errBuf, errBufSize, "Retina pixelsPerPoint or baseSize mismatch");
        }
        // Size badge must show dimensions only (no Y coordinate readout).
        NSString *badgeText = [ctrl testSizeBadgeView].displayText;
        if (![badgeText containsString:@"1280"] || ![badgeText containsString:@"3840"] ||
            [badgeText containsString:@"Y"]) {
            SNPCancelMarkupEditor();
            CGImageRelease(longImg);
            return SNPTestFail(errBuf, errBufSize, "size badge should show pixel dimensions only without coordinates");
        }
        // Minimap starts open and shows no annotation count / jump footer.
        SNPScrollMarkupMinimapView *minimap = [ctrl testMinimapView];
        if (![ctrl testMinimapOpen] || minimap.hidden ||
            minimap.content.superview != minimap.surfaceView ||
            minimap.content.subviews.count != 0) {
            SNPCancelMarkupEditor();
            CGImageRelease(longImg);
            return SNPTestFail(errBuf, errBufSize, "minimap structure invalid");
        }

        // Scrub minimap to middle & bottom and verify scroll synchronization.
        SNPScrollCanvasFrameView *frameView = [ctrl testCanvasFrameView];
        CGFloat initialY = frameView.clipView.bounds.origin.y;
        CGRect vpTop = [minimap.content viewportRect];
        [ctrl scrollToRatio:0.5];
        CGFloat midY = frameView.clipView.bounds.origin.y;
        CGRect vpMid = [minimap.content viewportRect];
        [ctrl scrollToRatio:1.0];
        CGFloat bottomY = frameView.clipView.bounds.origin.y;
        CGRect vpBottom = [minimap.content viewportRect];
        if (!(midY > initialY + 10.0) || !(bottomY > midY + 10.0) ||
            !(CGRectGetMinY(vpMid) > CGRectGetMinY(vpTop)) ||
            !(CGRectGetMinY(vpBottom) > CGRectGetMinY(vpMid))) {
            SNPCancelMarkupEditor();
            CGImageRelease(longImg);
            return SNPTestFail(errBuf, errBufSize, "minimap viewport and canvas scroll did not stay synchronized");
        }

        // Reverse a fade while zoomed and scrolled. The document must stay anchored.
        [ctrl zoomInAction:nil];
        [ctrl scrollToRatio:0.5];
        void (^settleFade)(void) = ^{
            [CATransaction flush];
            [NSRunLoop.currentRunLoop runUntilDate:[NSDate dateWithTimeIntervalSinceNow:
                MAX(SNPPanelOpenMS, SNPPanelCloseMS) / 1000.0 + 0.1]];
        };
        // AppKit tiles legacy scrollbars asynchronously after magnification.
        settleFade();
        CGRect originalCanvas = frameView.frame;
        CGRect originalViewport = frameView.clipView.bounds;
        CGFloat originalZoom = frameView.scrollView.magnification;
        [ctrl toggleMinimapAction:nil];
        if ([ctrl testMinimapOpen] || !CGRectEqualToRect(originalCanvas, frameView.frame) ||
            !CGRectEqualToRect(originalViewport, frameView.clipView.bounds) ||
            originalZoom != frameView.scrollView.magnification || [ctrl testToolbarView].minimapButton.state != NSControlStateValueOff) {
            SNPCancelMarkupEditor();
            CGImageRelease(longImg);
            return SNPTestFail(errBuf, errBufSize, "toggling minimap closed failed");
        }
        [ctrl toggleMinimapAction:nil];
        if (![ctrl testMinimapOpen] || minimap.hidden || !CGRectEqualToRect(originalCanvas, frameView.frame) ||
            !CGRectEqualToRect(originalViewport, frameView.clipView.bounds) ||
            originalZoom != frameView.scrollView.magnification || [ctrl testToolbarView].minimapButton.state != NSControlStateValueOn) {
            SNPCancelMarkupEditor();
            CGImageRelease(longImg);
            return SNPTestFail(errBuf, errBufSize, "toggling minimap open failed");
        }

        // Let AppKit deliver the completions, including the superseded fade-out.
        settleFade();
        BOOL reversed = !minimap.hidden && minimap.alphaValue == 1.0;
        [ctrl toggleMinimapAction:nil];
        settleFade();
        BOOL closed = minimap.hidden && minimap.alphaValue == 0.0;
        [ctrl toggleMinimapAction:nil];
        settleFade();
        if (!reversed || !closed || minimap.hidden || minimap.alphaValue != 1.0 ||
            !CGRectEqualToRect(originalViewport, frameView.clipView.bounds)) {
            SNPCancelMarkupEditor();
            CGImageRelease(longImg);
            return SNPTestFail(errBuf, errBufSize, "minimap did not settle after reversal, close and reopen");
        }
        [ctrl zoomResetAction:nil];

        // Zoom in, out, and reset to Fit.
        CGFloat fitMag = frameView.scrollView.magnification;
        [ctrl zoomInAction:nil];
        CGFloat zoomedInMag = frameView.scrollView.magnification;
        [ctrl zoomOutAction:nil];
        [ctrl zoomResetAction:nil];
        CGFloat resetMag = frameView.scrollView.magnification;
        if (!(zoomedInMag > fitMag + 0.05) || fabs(resetMag - fitMag) > 0.01) {
            SNPCancelMarkupEditor();
            CGImageRelease(longImg);
            return SNPTestFail(errBuf, errBufSize, "zoom controls failed to zoom in and reset to fit");
        }

        // Exercise tool toggles + style strips + light/dark appearance refresh.
        [ctrl setActiveTool:SNPMarkupToolRectangle];
        if ([ctrl testStyleStripView].hidden || ![ctrl testRedactionStripView].hidden || ![ctrl testTextStyleStripView].hidden) {
            SNPCancelMarkupEditor();
            CGImageRelease(longImg);
            return SNPTestFail(errBuf, errBufSize, "rectangle tool did not show style strip");
        }
        [ctrl setActiveTool:SNPMarkupToolText];
        if ([ctrl testTextStyleStripView].hidden || ![ctrl testStyleStripView].hidden) {
            SNPCancelMarkupEditor();
            CGImageRelease(longImg);
            return SNPTestFail(errBuf, errBufSize, "text tool did not show text style strip");
        }
        [ctrl setActiveTool:SNPMarkupToolNone];
        if (![ctrl testStyleStripView].hidden || ![ctrl testTextStyleStripView].hidden ||
            [ctrl testToolbarView].panButton.state != NSControlStateValueOn) {
            SNPCancelMarkupEditor();
            CGImageRelease(longImg);
            return SNPTestFail(errBuf, errBufSize, "pan tool did not hide strips and activate pan button");
        }

        // Draw rectangle near top, arrow & solid redaction near bottom, and test undo.
        SNPMarkupCanvasView *canvas = [ctrl testCanvasView];
        [ctrl scrollToRatio:0.0];
        [ctrl setActiveTool:SNPMarkupToolRectangle];
        canvas.strokeWidth = 2.0;
        canvas.strokeColorRGB = 0xEB3741;
        SNPTestDragOnView(canvas, CGPointMake(64, 120), CGPointMake(256, 220));

        [ctrl scrollToRatio:1.0];
        [ctrl setActiveTool:SNPMarkupToolLine];
        canvas.lineType = SNPMarkupShapeArrow;
        canvas.strokeWidth = 2.0;
        canvas.strokeColorRGB = 0x2488E8;
        SNPTestDragOnView(canvas, CGPointMake(100, 1600), CGPointMake(320, 1600));

        // Draw an extra rectangle and undo it to confirm Undo works cleanly.
        [ctrl setActiveTool:SNPMarkupToolRectangle];
        SNPTestDragOnView(canvas, CGPointMake(400, 1700), CGPointMake(500, 1780));
        if ([canvas outlinesForConfirmation].count != 3) {
            SNPCancelMarkupEditor();
            CGImageRelease(longImg);
            return SNPTestFail(errBuf, errBufSize, "expected 3 outlines before undo");
        }
        [ctrl undoMarkupAction:nil];
        if ([canvas outlinesForConfirmation].count != 2) {
            SNPCancelMarkupEditor();
            CGImageRelease(longImg);
            return SNPTestFail(errBuf, errBufSize, "undo did not remove last outline");
        }

        // Draw a manual solid redaction near bottom.
        [ctrl setActiveTool:SNPMarkupToolRedact];
        [canvas applyRedactionStyleChoice:SNPRedactionStyleSolid];
        SNPTestDragOnView(canvas, CGPointMake(80, 1720), CGPointMake(280, 1780));

        // Render just the minimap overlay on transparency. Both mask styles must fully cover the source.
        for (NSNumber *style in @[@(SNPRedactionStyleMosaic), @(SNPRedactionStyleSolid)]) {
            [canvas applyRedactionStyleChoice:style.integerValue];
            uint8_t pixels[192][64][4] = {0};
            CGColorSpaceRef space = CGColorSpaceCreateDeviceRGB();
            CGContextRef ctx = CGBitmapContextCreate(pixels, 64, 192, 8, 64 * 4, space,
                (CGBitmapInfo)(kCGBitmapByteOrder32Big | kCGImageAlphaPremultipliedLast));
            CGColorSpaceRelease(space);
            if (ctx) {
                // Match the flipped coordinate system of the AppKit minimap.
                CGContextTranslateCTM(ctx, 0, 192);
                CGContextScaleCTM(ctx, 1, -1);
                [canvas drawMinimapAnnotationsInContext:ctx rect:CGRectMake(0, 0, 64, 192)];
                CGContextRelease(ctx);
            }
            if (pixels[175][18][3] != 255 || [canvas redactionsForConfirmation].firstObject.style != style.integerValue) {
                SNPCancelMarkupEditor();
                CGImageRelease(longImg);
                NSString *reason = [NSString stringWithFormat:@"minimap mask style %@, actual %ld, alpha %d",
                    style, (long)[canvas redactionsForConfirmation].firstObject.style, pixels[175][18][3]];
                return SNPTestFail(errBuf, errBufSize, reason.UTF8String);
            }
        }

        // Add a text annotation in the middle.
        [ctrl scrollToRatio:0.5];
        [ctrl setActiveTool:SNPMarkupToolText];
        [canvas applyTextFontSizeChoice:20.0];
        [canvas applyTextColorChoice:0x28A662];
        NSPoint textPt = [canvas convertPoint:NSMakePoint(120, 960) toView:nil];
        NSEvent *textClick = [NSEvent mouseEventWithType:NSEventTypeLeftMouseDown
                                                location:textPt
                                           modifierFlags:0
                                               timestamp:0
                                            windowNumber:canvas.window.windowNumber
                                                 context:nil
                                             eventNumber:0
                                              clickCount:1
                                                pressure:1.0];
        [canvas mouseDown:textClick];
        [canvas mouseUp:textClick];
        NSTextView *editor = nil;
        for (NSView *sub in canvas.subviews) {
            if ([sub isKindOfClass:[SNPMarkupTextEditorView class]]) { editor = (NSTextView *)sub; break; }
        }
        if (editor) {
            editor.string = @"SNIPTICK LONG";
            [canvas commitActiveTextEditing];
        }

        // Refresh light and dark appearances before confirming.
        for (NSAppearanceName name in @[NSAppearanceNameAqua, NSAppearanceNameDarkAqua]) {
            canvas.window.appearance = [NSAppearance appearanceNamed:name];
            [ctrl refreshAllAppearances];
        }

        [ctrl confirm];
        if (gotAction != SNPMarkupActionCopyImage || !gotImage ||
            CGImageGetWidth(gotImage) != 1280 || CGImageGetHeight(gotImage) != 3840 ||
            fabs(gotShortSide - 640.0) > 0.01 ||
            gotOutlines.count != 2 || gotRedactions.count != 1 || gotTexts.count != 1) {
            if (gotImage) CGImageRelease(gotImage);
            CGImageRelease(longImg);
            return SNPTestFail(errBuf, errBufSize, "confirm callback payload mismatch");
        }

        // Flatten at full resolution (1280x3840) and verify Retina pixels at top, middle, and bottom!
        CGImageRef flat = SNPTestCopyMarkupPNGRoundTrip(gotImage, gotOutlines, gotRedactions, gotTexts, gotShortSide);
        CGImageRelease(gotImage);
        if (!flat || CGImageGetWidth(flat) != 1280 || CGImageGetHeight(flat) != 3840) {
            if (flat) CGImageRelease(flat);
            CGImageRelease(longImg);
            return SNPTestFail(errBuf, errBufSize, "full-resolution long-image compositing failed");
        }
        NSBitmapImageRep *rep = [[NSBitmapImageRep alloc] initWithCGImage:flat];
        CGImageRelease(flat);
        // Top rectangle border at base (64..256, 120..220) -> pixels (128..512, 240..440), red 0xEB3741 (235, 55, 65).
        NSUInteger topPx[4] = {0}, arrowPx[4] = {0}, botPx[4] = {0}, bgPx[4] = {0};
        [rep getPixel:topPx atX:240 y:241];
        // Lower blue arrow shaft at base (100..320, 1600) -> pixels (200..640, 3200), blue 0x2488E8 (36, 136, 232).
        [rep getPixel:arrowPx atX:420 y:3200];
        // Bottom solid redaction at base (80..280, 1720..1780) -> pixels (160..560, 3440..3560), dark 0x181A20 (24, 26, 32).
        [rep getPixel:botPx atX:320 y:3500];
        // Untouched corner stays pure white (255, 255, 255).
        [rep getPixel:bgPx atX:10 y:10];
        // Middle green text at base (120, 960) -> pixels around (240..600, 1920..1990).
        NSInteger textInkCount = 0;
        for (NSInteger ty = 1915; ty < 1985; ty += 2) {
            for (NSInteger tx = 235; tx < 560; tx += 2) {
                NSUInteger px[4] = {0};
                [rep getPixel:px atX:tx y:ty];
                if (px[1] > px[0] + 30 && px[1] > 100) textInkCount++;
            }
        }
        if (topPx[0] != 235 || topPx[1] != 55 || topPx[2] != 65 ||
            arrowPx[0] != 36 || arrowPx[1] != 136 || arrowPx[2] != 232 ||
            botPx[0] != 24 || botPx[1] != 26 || botPx[2] != 32 ||
            bgPx[0] != 255 || bgPx[1] != 255 || bgPx[2] != 255 ||
            textInkCount < 20) {
            NSString *diag = [NSString stringWithFormat:
                @"full-res pixel mismatch: top=(%lu,%lu,%lu) arrow=(%lu,%lu,%lu) bot=(%lu,%lu,%lu) bg=(%lu,%lu,%lu) textInk=%ld",
                (unsigned long)topPx[0], (unsigned long)topPx[1], (unsigned long)topPx[2],
                (unsigned long)arrowPx[0], (unsigned long)arrowPx[1], (unsigned long)arrowPx[2],
                (unsigned long)botPx[0], (unsigned long)botPx[1], (unsigned long)botPx[2],
                (unsigned long)bgPx[0], (unsigned long)bgPx[1], (unsigned long)bgPx[2],
                (long)textInkCount];
            CGImageRelease(longImg);
            return SNPTestFail(errBuf, errBufSize, diag.UTF8String);
        }

        // 5. Cancel path must return SNPMarkupActionCancel with NULL image and empty annotations.
        __block BOOL cancelFired = NO;
        __block SNPMarkupAction cancelAction = SNPMarkupActionCopyImage;
        __block BOOL cancelHadImage = YES;
        __block NSUInteger cancelCount = 99;
        BOOL shownCancel = SNPShowScrollMarkupEditor(NSScreen.mainScreen, longImg, displayRegion,
            ^(SNPMarkupAction action, CGImageRef img,
              NSArray<SNPMarkupOutline *> *outlines,
              NSArray<SNPRedactionMark *> *redactions,
              NSArray<SNPMarkupTextAnnotation *> *texts,
              CGFloat shortSide, CGRect region) {
                (void)shortSide; (void)region;
                cancelFired = YES;
                cancelAction = action;
                cancelHadImage = (img != NULL);
                cancelCount = outlines.count + redactions.count + texts.count;
            });
        if (!shownCancel || !activeScrollMarkupController) {
            CGImageRelease(longImg);
            return SNPTestFail(errBuf, errBufSize, "failed to reopen scroll markup editor for cancel test");
        }
        [activeScrollMarkupController setActiveTool:SNPMarkupToolRectangle];
        SNPTestDragOnView([activeScrollMarkupController testCanvasView], CGPointMake(40, 40), CGPointMake(140, 120));
        SNPCancelMarkupEditor();
        CGImageRelease(longImg);
        if (!cancelFired || cancelAction != SNPMarkupActionCancel || cancelHadImage || cancelCount != 0 || activeScrollMarkupController != nil) {
            return SNPTestFail(errBuf, errBufSize, "cancel path leaked image or annotations");
        }

        return 0;
    }
}
