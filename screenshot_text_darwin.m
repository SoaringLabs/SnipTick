#import "screenshot_text.h"
#include "native.h"

static NSString *TextWindowLocalized(NSString *key) {
    return [NSBundle.mainBundle localizedStringForKey:key value:key table:nil];
}

@interface SNPScreenshotReferenceView : NSImageView
@end

@implementation SNPScreenshotReferenceView
- (NSSize)intrinsicContentSize {
    // The split determines the viewport size independently of the screenshot pixels.
    return NSMakeSize(NSViewNoIntrinsicMetric, NSViewNoIntrinsicMetric);
}
@end

@interface SNPScreenshotTextWindowController : NSWindowController <NSWindowDelegate, NSTextViewDelegate>
- (instancetype)initWithImage:(CGImageRef)image screen:(NSScreen *)screen;
- (void)recognizeImage:(CGImageRef)image;
@end

static NSMutableSet<SNPScreenshotTextWindowController *> *textWindows;

@implementation SNPScreenshotTextWindowController {
    NSTextView *_editor;
    NSTextField *_status;
    NSTextField *_copyFeedback;
    NSButton *_copyButton;
}

- (instancetype)initWithImage:(CGImageRef)image screen:(NSScreen *)screen {
    NSRect visible = (screen ?: NSScreen.mainScreen).visibleFrame;
    CGFloat width = NSWidth(visible) > 0 ? MIN(860, NSWidth(visible) - 32) : 860;
    CGFloat height = NSHeight(visible) > 0 ? MIN(540, NSHeight(visible) - 64) : 540;
    NSRect frame = NSMakeRect(NSMidX(visible) - width / 2, NSMidY(visible) - height / 2, width, height);
    NSWindow *window = [[NSWindow alloc] initWithContentRect:frame
        styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable
        backing:NSBackingStoreBuffered defer:NO];
    self = [super initWithWindow:window];
    if (!self) return nil;

    window.title = TextWindowLocalized(@"Screenshot Text");
    window.delegate = self;
    window.releasedWhenClosed = NO;
    window.restorable = NO;
    window.collectionBehavior = NSWindowCollectionBehaviorMoveToActiveSpace | NSWindowCollectionBehaviorFullScreenAuxiliary;
    window.contentMinSize = NSMakeSize(490, 320);

    NSSplitViewController *split = [[NSSplitViewController alloc] init];
    split.splitView.vertical = YES;
    split.splitView.dividerStyle = NSSplitViewDividerStyleThin;

    NSViewController *left = [[NSViewController alloc] init];
    left.view = [self imagePane:image];
    NSSplitViewItem *imageItem = [NSSplitViewItem splitViewItemWithViewController:left];
    imageItem.minimumThickness = 200;
    imageItem.preferredThicknessFraction = 0.46;
    [split addSplitViewItem:imageItem];

    NSViewController *right = [[NSViewController alloc] init];
    right.view = [self textPane];
    NSSplitViewItem *textItem = [NSSplitViewItem splitViewItemWithViewController:right];
    textItem.minimumThickness = 280;
    [split addSplitViewItem:textItem];

    window.contentViewController = split;
    [window setContentSize:frame.size];
    [window setFrameOrigin:frame.origin];
    [split.view layoutSubtreeIfNeeded];
    [split.splitView setPosition:width * 0.46 ofDividerAtIndex:0];
    return self;
}

- (NSView *)imagePane:(CGImageRef)image {
    NSView *pane = [[NSView alloc] init];
    NSImageView *preview = [[SNPScreenshotReferenceView alloc] init];
    preview.image = [[NSImage alloc] initWithCGImage:image size:NSZeroSize];
    preview.imageScaling = NSImageScaleProportionallyUpOrDown;
    preview.imageAlignment = NSImageAlignCenter;
    preview.translatesAutoresizingMaskIntoConstraints = NO;
    [preview setAccessibilityLabel:TextWindowLocalized(@"Screenshot")];
    [pane addSubview:preview];
    [NSLayoutConstraint activateConstraints:@[
        [preview.leadingAnchor constraintEqualToAnchor:pane.leadingAnchor constant:16],
        [preview.trailingAnchor constraintEqualToAnchor:pane.trailingAnchor constant:-16],
        [preview.topAnchor constraintEqualToAnchor:pane.topAnchor constant:16],
        [preview.bottomAnchor constraintEqualToAnchor:pane.bottomAnchor constant:-16],
    ]];
    return pane;
}

- (NSView *)textPane {
    NSView *pane = [[NSView alloc] init];
    NSScrollView *scroll = [NSTextView scrollableTextView];
    scroll.translatesAutoresizingMaskIntoConstraints = NO;
    scroll.borderType = NSNoBorder;
    scroll.drawsBackground = NO;
    scroll.autohidesScrollers = YES;
    scroll.hasVerticalScroller = YES;
    _editor = (NSTextView *)scroll.documentView;
    _editor.richText = NO;
    _editor.allowsUndo = YES;
    _editor.drawsBackground = NO;
    _editor.editable = NO;
    _editor.selectable = NO;
    _editor.font = [NSFont systemFontOfSize:14];
    _editor.textContainerInset = NSMakeSize(15, 15);
    _editor.automaticSpellingCorrectionEnabled = NO;
    _editor.automaticQuoteSubstitutionEnabled = NO;
    _editor.automaticDashSubstitutionEnabled = NO;
    _editor.delegate = self;
    [_editor setAccessibilityLabel:TextWindowLocalized(@"Recognized Text")];

    _status = [NSTextField wrappingLabelWithString:TextWindowLocalized(@"Recognizing Text…")];
    _status.alignment = NSTextAlignmentCenter;
    _status.textColor = NSColor.secondaryLabelColor;
    _status.translatesAutoresizingMaskIntoConstraints = NO;
    [pane addSubview:scroll];
    [pane addSubview:_status];

    _copyButton = [NSButton buttonWithTitle:TextWindowLocalized(@"Copy All") target:self action:@selector(copyAll:)];
    _copyButton.enabled = NO;
    _copyButton.translatesAutoresizingMaskIntoConstraints = NO;
    [pane addSubview:_copyButton];

    _copyFeedback = [NSTextField labelWithString:@""];
    _copyFeedback.textColor = NSColor.secondaryLabelColor;
    _copyFeedback.lineBreakMode = NSLineBreakByTruncatingTail;
    _copyFeedback.translatesAutoresizingMaskIntoConstraints = NO;
    [pane addSubview:_copyFeedback];

    NSBox *divider = [[NSBox alloc] init];
    divider.boxType = NSBoxSeparator;
    divider.translatesAutoresizingMaskIntoConstraints = NO;
    [pane addSubview:divider];

    [NSLayoutConstraint activateConstraints:@[
        [scroll.leadingAnchor constraintEqualToAnchor:pane.leadingAnchor],
        [scroll.trailingAnchor constraintEqualToAnchor:pane.trailingAnchor],
        [scroll.topAnchor constraintEqualToAnchor:pane.topAnchor],
        [scroll.bottomAnchor constraintEqualToAnchor:divider.topAnchor],
        [_status.centerXAnchor constraintEqualToAnchor:scroll.centerXAnchor],
        [_status.centerYAnchor constraintEqualToAnchor:scroll.centerYAnchor],
        [_status.widthAnchor constraintLessThanOrEqualToAnchor:scroll.widthAnchor constant:-32],
        [divider.leadingAnchor constraintEqualToAnchor:pane.leadingAnchor],
        [divider.trailingAnchor constraintEqualToAnchor:pane.trailingAnchor],
        [divider.heightAnchor constraintEqualToConstant:1],
        [_copyButton.topAnchor constraintEqualToAnchor:divider.bottomAnchor constant:12],
        [_copyButton.bottomAnchor constraintEqualToAnchor:pane.bottomAnchor constant:-12],
        [_copyButton.trailingAnchor constraintEqualToAnchor:pane.trailingAnchor constant:-16],
        [_copyFeedback.centerYAnchor constraintEqualToAnchor:_copyButton.centerYAnchor],
        [_copyFeedback.leadingAnchor constraintEqualToAnchor:pane.leadingAnchor constant:16],
        [_copyFeedback.trailingAnchor constraintLessThanOrEqualToAnchor:_copyButton.leadingAnchor constant:-8],
    ]];
    return pane;
}

- (void)recognizeImage:(CGImageRef)image {
    // Keep the original pixels until Vision finishes even if the window closes.
    id snapshot = (__bridge id)image;
    __weak typeof(self) weakSelf = self;
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
        NSString *text = SNPRecognizeScreenshotImage((__bridge CGImageRef)snapshot);
        dispatch_async(dispatch_get_main_queue(), ^{
            [weakSelf showRecognizedText:text];
        });
    });
}

- (void)showRecognizedText:(NSString *)text {
    if (text.length == 0) {
        _status.stringValue = TextWindowLocalized(text ? @"No Text Found" : @"Couldn’t Recognize Text");
        return;
    }

    _status.hidden = YES;
    _editor.selectable = YES;
    _editor.editable = YES;
    _editor.string = text;
    _editor.selectedRange = NSMakeRange(0, 0);
    _copyButton.enabled = YES;
    if (self.window.isKeyWindow) [self.window makeFirstResponder:_editor];
}

- (void)textDidChange:(NSNotification *)notification {
    _copyButton.enabled = _editor.string.length > 0;
    _copyFeedback.stringValue = @"";
}

- (void)copyAll:(id)sender {
    if (_editor.string.length == 0) return;
    SNPClipboardResult result = SNPWriteRecognizedScreenshotText(
        _editor.string.UTF8String, SNPScreenshotClipboardChangeCount());
    _copyFeedback.stringValue = TextWindowLocalized(result == SNPClipboardCopied ? @"Text Copied" : @"Clipboard Write Failed");
}

- (void)windowWillClose:(NSNotification *)notification {
    [textWindows removeObject:self];
}
@end

void SNPShowScreenshotTextWindow(CGImageRef image, NSScreen *screen) {
    SNPScreenshotTextWindowController *controller = [[SNPScreenshotTextWindowController alloc] initWithImage:image screen:screen];
    if (!controller) return;
    if (!textWindows) textWindows = [NSMutableSet set];
    [textWindows addObject:controller];
    [NSApp activate];
    [controller.window orderFrontRegardless];
    [controller.window makeKeyWindow];
    [controller recognizeImage:image];
}
