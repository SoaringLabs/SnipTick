#import <AppKit/AppKit.h>
#import <CoreML/MLCPUComputeDevice.h>
#import <Vision/Vision.h>
#import <ImageIO/ImageIO.h>
#include <string.h>
#include "native.h"
#include "screenshot_text.h"
#include "_cgo_export.h"

static VNRecognizeTextRequest *ScreenshotTextRequest(int mode) {
    VNRecognizeTextRequest *request = [[VNRecognizeTextRequest alloc] init];
    if (mode == SNPTextAutomatic) {
        request.automaticallyDetectsLanguage = YES;
    } else {
        // Prefer the revision that can recognize the bilingual fixture without
        // waiting for the newer Chinese model to compile on first use.
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
        NSUInteger bilingualRevision = VNRecognizeTextRequestRevision2;
#pragma clang diagnostic pop
        if ([VNRecognizeTextRequest.supportedRevisions containsIndex:bilingualRevision]) {
            request.revision = bilingualRevision;
        }
        request.recognitionLanguages = mode == SNPTextLatin
            ? @[@"en-US", @"fr-FR", @"it-IT", @"de-DE", @"es-ES", @"pt-BR"]
            : mode == SNPTextEnglish ? @[@"en-US"] : @[@"zh-Hans", @"en-US"];
    }
    request.recognitionLevel = VNRequestTextRecognitionLevelAccurate;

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

VNRecognizeTextRequest *SNPCreateBilingualTextRecognitionRequest(void) {
    return ScreenshotTextRequest(SNPTextBilingual);
}

// Use the original observation's UTF-16 indices for Vision, then pass UTF-8
// offsets to Go. Only encode suspect spans, never the surrounding screenshot.
static char *CopyEnglishSegments(NSArray<VNRecognizedTextObservation *> *observations, NSData *data, NSURL *file, BOOL translation) {
    static NSRegularExpression *span, *suspect, *cjk, *option;
    static dispatch_once_t once;
    dispatch_once(&once, ^{
        span = [NSRegularExpression regularExpressionWithPattern:@"[A-Za-z0-9][ -~]*[A-Za-z0-9]" options:0 error:nil];
        suspect = [NSRegularExpression regularExpressionWithPattern:@"[A-Z]{2,}l" options:0 error:nil];
        option = [NSRegularExpression regularExpressionWithPattern:@"^[a-z][a-z0-9]*([ -][a-z][a-z0-9]*)+--[a-zA-Z][a-zA-Z0-9-]*$" options:0 error:nil];
        cjk = [NSRegularExpression regularExpressionWithPattern:@"[\\p{Han}\\p{Hiragana}\\p{Katakana}\\p{Hangul}]" options:0 error:nil];
    });
    CGImageRef image = NULL;
    NSMutableArray *parts = [NSMutableArray array];
    NSUInteger offset = 0;
    for (VNRecognizedTextObservation *observation in observations) {
        VNRecognizedText *candidate = [observation topCandidates:1].firstObject;
        NSString *raw = candidate.string;
        NSString *line = [raw stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceAndNewlineCharacterSet];
        if (!line.length) continue;
        NSRange range = [raw rangeOfString:line];
        NSUInteger start = offset;
        offset += [line lengthOfBytesUsingEncoding:NSUTF8StringEncoding] + 1;
        BOOL mixed = translation && [suspect firstMatchInString:raw options:0 range:range] &&
                     [cjk firstMatchInString:raw options:0 range:range];
        if (![line containsString:@"--"] && !mixed) continue;
        for (NSTextCheckingResult *match in [span matchesInString:raw options:0 range:range]) {
            if (match.range.length > 160) continue;
            BOOL command = [option firstMatchInString:raw options:0 range:match.range] != nil;
            if (!command && !(mixed && [suspect firstMatchInString:raw options:0 range:match.range])) continue;
            VNRectangleObservation *box = [candidate boundingBoxForRange:match.range error:nil];
            if (!box) continue;
            if (!image) {
                CGImageSourceRef source = file ? CGImageSourceCreateWithURL((__bridge CFURLRef)file, NULL)
                                               : CGImageSourceCreateWithData((__bridge CFDataRef)data, NULL);
                if (!source) return NULL;
                image = CGImageSourceCreateImageAtIndex(source, 0, NULL);
                CFRelease(source);
                if (!image) return NULL;
            }
            size_t width = CGImageGetWidth(image), height = CGImageGetHeight(image);
            CGRect rect = VNImageRectForNormalizedRect(box.boundingBox, width, height);
            rect.origin.y = height - CGRectGetMaxY(rect);
            // Horizontal padding can introduce a neighboring CJK stroke as a bullet.
            rect = CGRectIntersection(CGRectInset(rect, command ? 0 : -4, -4), CGRectMake(0, 0, width, height));
            if (CGRectIsEmpty(rect) || rect.size.width * rect.size.height > 1000000) continue;
            CGImageRef crop = CGImageCreateWithImageInRect(image, rect);
            if (!crop) continue;
            size_t length = 0;
            void *bytes = SNPCopyOCRPNG((uintptr_t)crop, &length);
            CGImageRelease(crop);
            if (!bytes) continue;
            NSData *png = [NSData dataWithBytesNoCopy:bytes length:length freeWhenDone:YES];
            NSString *prefix = [line substringToIndex:match.range.location - range.location];
            [parts addObject:@{@"offset": @(start + [prefix lengthOfBytesUsingEncoding:NSUTF8StringEncoding]),
                               @"text": [raw substringWithRange:match.range],
                               @"png": [png base64EncodedStringWithOptions:0]}];
            if (parts.count == 3) break;
        }
        if (parts.count == 3) break;
    }
    if (image) CGImageRelease(image);
    if (!parts.count) return NULL;
    NSData *json = [NSJSONSerialization dataWithJSONObject:parts options:0 error:nil];
    return json ? strndup(json.bytes, json.length) : NULL;
}

static NSString *RecognizeScreenshotText(VNImageRequestHandler *handler, int mode, float *confidence, NSData *data, NSURL *file, char **segments) {
    VNRecognizeTextRequest *request = ScreenshotTextRequest(mode);

    NSError *error = nil;
    if (![handler performRequests:@[request] error:&error]) {
        NSLog(@"Recognize screenshot text: %@", error.localizedDescription);
        return nil;
    }

    NSMutableArray<NSString *> *lines = [NSMutableArray array];
    double score = 0;
    NSUInteger length = 0;
    for (VNRecognizedTextObservation *observation in request.results) {
        VNRecognizedText *candidate = [observation topCandidates:1].firstObject;
        NSString *line = [candidate.string
            stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceAndNewlineCharacterSet];
        if (!line.length) continue;
        [lines addObject:line];
        score += candidate.confidence * line.length;
        length += line.length;
    }
    if (confidence) *confidence = length ? score / length : 0;
    if (segments && length && score / length >= 0.7) {
        *segments = CopyEnglishSegments(request.results, data, file, confidence != NULL);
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

char *SNPCopyTranslationOCR(const void *bytes, size_t size, int mode, float *confidence, char **segments) {
    if (!bytes || size == 0) return NULL;
    @autoreleasepool {
        NSData *png = [NSData dataWithBytesNoCopy:(void *)bytes length:size freeWhenDone:NO];
        VNImageRequestHandler *handler = [[VNImageRequestHandler alloc] initWithData:png options:@{}];
        NSString *text = RecognizeScreenshotText(handler, mode, confidence, png, nil, segments);
        return text ? strdup(text.UTF8String) : NULL;
    }
}

char *SNPCopyRecognizedRecentScreenshotText(const char *path, char **segments) {
    @autoreleasepool {
        NSURL *file = [NSURL fileURLWithFileSystemRepresentation:path isDirectory:NO relativeToURL:nil];
        dispatch_semaphore_t done = dispatch_semaphore_create(0);
        __block char *result = NULL;
        dispatch_block_t recognize = dispatch_block_create_with_qos_class(DISPATCH_BLOCK_ENFORCE_QOS_CLASS,
            QOS_CLASS_UTILITY, 0, ^{
                @autoreleasepool {
                    VNImageRequestHandler *handler = [[VNImageRequestHandler alloc] initWithURL:file options:@{}];
                    NSString *text = RecognizeScreenshotText(handler, SNPTextBilingual, NULL, nil, file, segments);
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

static SNPClipboardResult SNPWriteScreenshotText(const char *text, long expectedChangeCount, BOOL syncOCR) {
    NSPasteboard *board = NSPasteboard.generalPasteboard;
    if (board.changeCount != expectedChangeCount) return SNPClipboardSkipped;
    NSPasteboardItem *item = [[NSPasteboardItem alloc] init];
    if (![item setString:@(text) forType:NSPasteboardTypeString]) return SNPClipboardFailed;
    if (syncOCR && SNPDeviceSyncCanSend((void *)text, strlen(text), false)) {
        [board prepareForNewContentsWithOptions:NSPasteboardContentsCurrentHostOnly];
    } else {
        [board clearContents];
    }
    if (![board writeObjects:@[item]]) return SNPClipboardFailed;
    if (syncOCR) SNPRecognizedTextCopiedToClipboard((char *)text);
    return SNPClipboardCopied;
}

SNPClipboardResult SNPWriteRecognizedScreenshotText(const char *text, long expectedChangeCount) {
    return SNPWriteScreenshotText(text, expectedChangeCount, YES);
}

SNPClipboardResult SNPWriteTranslationText(const char *text, long expectedChangeCount) {
    return SNPWriteScreenshotText(text, expectedChangeCount, NO);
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
