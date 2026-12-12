#import "scroll_capture.h"
#import "selection_markup.h"
#import <ScreenCaptureKit/ScreenCaptureKit.h>

@interface SNPScrollPanel : NSPanel
@end
@implementation SNPScrollPanel
- (BOOL)canBecomeKeyWindow { return YES; }
@end

@interface SNPScrollSession : NSObject <SCStreamDelegate, SCStreamOutput>
@property (nonatomic, copy) void (^completion)(CGImageRef, NSError *);
@property (atomic) BOOL stopped;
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

@implementation SNPScrollSession {
    SNPScrollPanel *_border, *_controls;
    SNPScrollToolbar *_toolbar;
    SCStream *_stream;
    dispatch_queue_t _samples;
    SNPScrollStitcher *_stitcher;
    BOOL _ready;
    BOOL _atLimit; // sample queue only
}

- (void)startOnScreen:(NSScreen *)screen region:(CGRect)region pixels:(CGSize)pixels {
    _samples = dispatch_queue_create("SnipTick.ScrollCapture", DISPATCH_QUEUE_SERIAL);
    _stitcher = [SNPScrollStitcher new];
    NSRect frame = screen.frame;
    NSRect visible = NSOffsetRect(screen.visibleFrame, -NSMinX(frame), -NSMinY(frame));
    visible.origin.y = NSHeight(frame) - NSMaxY(visible);
    NSRect selection = NSMakeRect(NSMinX(frame) + NSMinX(region), NSMaxY(frame) - NSMaxY(region),
                                  NSWidth(region), NSHeight(region));
    _border = ScrollPanel(NSInsetRect(selection, -1.5, -1.5), screen);
    _border.ignoresMouseEvents = YES;
    _border.contentView.wantsLayer = YES;
    _border.contentView.layer.borderWidth = 1.5;
    _border.contentView.layer.borderColor = SNPMarkupFrameAccent(_border.effectiveAppearance).CGColor;
    [_border orderFrontRegardless];

    NSSize size = NSMakeSize(300, 38);
    NSPoint pos = SNPMarkupComputeToolbarOrigin((NSRect){NSZeroPoint, frame.size}, visible, region, size);
    _controls = ScrollPanel(NSMakeRect(NSMinX(frame) + pos.x, NSMaxY(frame) - pos.y - size.height,
                                       size.width, size.height), screen);
    _controls.hasShadow = YES;
    _toolbar = [[SNPScrollToolbar alloc] initWithFrame:(NSRect){NSZeroPoint, size}];
    _controls.contentView = _toolbar;
    _toolbar.cancelButton.target = self;
    _toolbar.cancelButton.action = @selector(cancel:);
    _toolbar.confirmButton.target = self;
    _toolbar.confirmButton.action = @selector(confirm:);
    [_toolbar showStatus:NSLocalizedString(@"Preparing Screenshot…", nil) height:0 warning:NO];
    [_controls orderFrontRegardless];
    [_controls makeKeyWindow];

    CGDirectDisplayID displayID = [screen.deviceDescription[@"NSScreenNumber"] unsignedIntValue];
    __weak typeof(self) weakSelf = self;
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 8*NSEC_PER_SEC), dispatch_get_main_queue(), ^{
        SNPScrollSession *session = weakSelf;
        if (session && !session->_ready) [session end:NO error:ScrollError()];
    });
    [CATransaction flush];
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
        dispatch_async(dispatch_get_main_queue(), ^{
            if (self.stopped) return;
            if (result == SNPScrollError) {
                [self end:NO error:ScrollError()];
                return;
            }
            self->_ready = YES;
            NSString *message = NSLocalizedString(@"Scroll down", nil);
            if (result == SNPScrollLost) message = NSLocalizedString(@"Scroll back a little", nil);
            if (result == SNPScrollLimit) {
                message = NSLocalizedString(@"Length limit reached", nil);
                [self->_stream stopCaptureWithCompletionHandler:nil];
                self->_stream = nil;
            }
            [self->_toolbar showStatus:message height:height warning:result == SNPScrollLost || result == SNPScrollLimit];
        });
    }
}

- (void)confirm:(id)sender {
    if (_ready) [self end:YES error:nil];
}

- (void)cancel:(id)sender {
    [self end:NO error:nil];
}

- (void)end:(BOOL)finish error:(NSError *)error {
    if (self.stopped) return;
    self.stopped = YES;
    void (^completion)(CGImageRef, NSError *) = self.completion;
    self.completion = nil;
    [_controls orderOut:nil];
    [_border orderOut:nil];
    [_stream stopCaptureWithCompletionHandler:nil];
    _stream = nil;
    if (finish) {
        // Finish behind any in-flight frame without blocking the AppKit event loop.
        dispatch_async(_samples, ^{
            CGImageRef image = [self->_stitcher takeImage];
            dispatch_async(dispatch_get_main_queue(), ^{
                completion(image, image ? nil : ScrollError());
                if (image) CGImageRelease(image);
            });
        });
    } else {
        completion(NULL, error);
    }
    activeScroll = nil;
}
@end

void SNPBeginScrollCapture(NSScreen *screen, CGRect region, CGSize pixels,
                           void (^completion)(CGImageRef, NSError *)) {
    activeScroll = [SNPScrollSession new];
    activeScroll.completion = completion;
    [activeScroll startOnScreen:screen region:region pixels:pixels];
}

void SNPCancelScrollCapture(void) {
    [activeScroll cancel:nil];
}
