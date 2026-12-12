#import <AppKit/AppKit.h>
#import <CoreML/MLCPUComputeDevice.h>
#import <Vision/Vision.h>
#include <string.h>
#include "native.h"
#include "screenshot_text.h"
#include "_cgo_export.h"

VNRecognizeTextRequest *SNPCreateBilingualTextRecognitionRequest(void) {
    VNRecognizeTextRequest *request = [[VNRecognizeTextRequest alloc] init];
    // Prefer the revision that can recognize the bilingual fixture without
    // waiting for the newer Chinese model to compile on first use.
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
    NSUInteger bilingualRevision = VNRecognizeTextRequestRevision2;
#pragma clang diagnostic pop
    if ([VNRecognizeTextRequest.supportedRevisions containsIndex:bilingualRevision]) {
        request.revision = bilingualRevision;
    }
    request.recognitionLevel = VNRequestTextRecognitionLevelAccurate;
    request.recognitionLanguages = @[@"zh-Hans", @"en-US"];

    if (@available(macOS 14.0, *)) {
        NSDictionary<VNComputeStage, NSArray<id<MLComputeDeviceProtocol>> *> *devices =
            [request supportedComputeStageDevicesAndReturnError:nil];
        for (VNComputeStage stage in devices) {
            for (id<MLComputeDeviceProtocol> device in devices[stage]) {
                if ([device isKindOfClass:MLCPUComputeDevice.class]) {
                    [request setComputeDevice:device forComputeStage:stage];
                    break;
                }
            }
        }
    } else {
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
        request.usesCPUOnly = YES;
#pragma clang diagnostic pop
    }
    return request;
}

static NSString *RecognizeScreenshotText(VNImageRequestHandler *handler) {
    VNRecognizeTextRequest *request = SNPCreateBilingualTextRecognitionRequest();

    NSError *error = nil;
    if (![handler performRequests:@[request] error:&error]) {
        NSLog(@"Recognize screenshot text: %@", error.localizedDescription);
        return nil;
    }

    NSMutableArray<NSString *> *lines = [NSMutableArray array];
    for (VNRecognizedTextObservation *observation in request.results) {
        NSString *line = [[observation topCandidates:1].firstObject.string
            stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceAndNewlineCharacterSet];
        if (line.length > 0) [lines addObject:line];
    }
    return [lines componentsJoinedByString:@"\n"];
}

NSString *SNPRecognizeScreenshotImage(CGImageRef image) {
    size_t length = 0;
    void *png = SNPCopyOCRPNG((uintptr_t)image, &length);
    if (!png) return nil;
    char *text = SNPWorkerRecognizeSelection(png, length);
    free(png);
    if (!text) return nil;
    NSString *result = [NSString stringWithUTF8String:text];
    free(text);
    return result;
}

char *SNPCopyRecognizedScreenshotText(const void *bytes, size_t size) {
    if (!bytes || size == 0) return NULL;
    @autoreleasepool {
        NSData *png = [NSData dataWithBytesNoCopy:(void *)bytes length:size freeWhenDone:NO];
        VNImageRequestHandler *handler = [[VNImageRequestHandler alloc] initWithData:png options:@{}];
        NSString *text = RecognizeScreenshotText(handler);
        return text ? strdup(text.UTF8String) : NULL;
    }
}

char *SNPCopyRecognizedRecentScreenshotText(const char *path) {
    @autoreleasepool {
        NSURL *file = [NSURL fileURLWithFileSystemRepresentation:path isDirectory:NO relativeToURL:nil];
        dispatch_semaphore_t done = dispatch_semaphore_create(0);
        __block char *result = NULL;
        dispatch_block_t recognize = dispatch_block_create_with_qos_class(DISPATCH_BLOCK_ENFORCE_QOS_CLASS,
            QOS_CLASS_UTILITY, 0, ^{
                @autoreleasepool {
                    VNImageRequestHandler *handler = [[VNImageRequestHandler alloc] initWithURL:file options:@{}];
                    NSString *text = RecognizeScreenshotText(handler);
                    if (text) result = strdup(text.UTF8String);
                }
                dispatch_semaphore_signal(done);
            });
        dispatch_async(dispatch_get_global_queue(QOS_CLASS_UTILITY, 0), recognize);
        dispatch_semaphore_wait(done, DISPATCH_TIME_FOREVER);
        return result;
    }
}

long SNPScreenshotClipboardChangeCount(void) {
    return NSPasteboard.generalPasteboard.changeCount;
}

SNPClipboardResult SNPWriteRecognizedScreenshotText(const char *text, long expectedChangeCount) {
    NSPasteboard *board = NSPasteboard.generalPasteboard;
    if (board.changeCount != expectedChangeCount) return SNPClipboardSkipped;
    NSPasteboardItem *item = [[NSPasteboardItem alloc] init];
    if (![item setString:@(text) forType:NSPasteboardTypeString]) return SNPClipboardFailed;
    [board clearContents];
    return [board writeObjects:@[item]] ? SNPClipboardCopied : SNPClipboardFailed;
}

void SNPOpenScreenshotInPreview(const char *path) {
    NSWorkspace *workspace = NSWorkspace.sharedWorkspace;
    NSURL *preview = [workspace URLForApplicationWithBundleIdentifier:@"com.apple.Preview"];
    if (!preview) {
        SNPScreenshotSystemActionFinished(0, 1);
        return;
    }

    NSURL *file = [NSURL fileURLWithFileSystemRepresentation:path isDirectory:NO relativeToURL:nil];
    NSWorkspaceOpenConfiguration *options = [NSWorkspaceOpenConfiguration configuration];
    options.addsToRecentItems = NO;
    [workspace openURLs:@[file] withApplicationAtURL:preview configuration:options
        completionHandler:^(NSRunningApplication *application, NSError *error) {
        if (error) NSLog(@"Open screenshot in Preview: %@", error.localizedDescription);
        dispatch_async(dispatch_get_main_queue(), ^{
            SNPScreenshotSystemActionFinished(application != nil && error == nil, application == nil || error != nil);
        });
    }];
}

@interface SNPScreenshotShareDelegate : NSObject <NSSharingServicePickerDelegate>
@property (nonatomic, strong) NSSharingServicePicker *picker;
@end

static SNPScreenshotShareDelegate *activeShare;

@implementation SNPScreenshotShareDelegate
- (void)sharingServicePicker:(NSSharingServicePicker *)picker didChooseSharingService:(NSSharingService *)service {
    BOOL selected = service != nil;
    dispatch_async(dispatch_get_main_queue(), ^{
        if (activeShare.picker != picker) return;
        activeShare = nil;
        SNPScreenshotSystemActionFinished(selected, 0);
    });
}
@end

void SNPShareScreenshot(const char *path, uintptr_t handle, double x, double y, double width, double height) {
    NSWindow *window = (__bridge NSWindow *)(void *)handle;
    NSView *view = window.contentView;
    if (!window.visible || !view || activeShare) {
        NSLog(@"Share screenshot: preview window is unavailable or sharing is already active");
        SNPScreenshotSystemActionFinished(0, 1);
        return;
    }

    NSRect bounds = view.bounds;
    CGFloat originY = view.isFlipped ? y : NSHeight(bounds) - y - height;
    NSRect anchor = NSIntersectionRect(NSMakeRect(NSMinX(bounds) + x, NSMinY(bounds) + originY, width, height), bounds);
    if (NSIsEmptyRect(anchor)) {
        NSLog(@"Share screenshot: the actions button is outside the preview window");
        SNPScreenshotSystemActionFinished(0, 1);
        return;
    }

    NSURL *file = [NSURL fileURLWithFileSystemRepresentation:path isDirectory:NO relativeToURL:nil];
    activeShare = [[SNPScreenshotShareDelegate alloc] init];
    activeShare.picker = [[NSSharingServicePicker alloc] initWithItems:@[file]];
    activeShare.picker.delegate = activeShare;
    // The preview normally stays inactive. The share popover needs a key
    // window so that AppKit can focus its destinations.
    [NSApp activate];
    [window makeKeyAndOrderFront:nil];
    [activeShare.picker showRelativeToRect:anchor ofView:view preferredEdge:NSMaxYEdge];
}
