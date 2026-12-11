#import <AppKit/AppKit.h>
#import <ImageIO/ImageIO.h>
#import <UniformTypeIdentifiers/UniformTypeIdentifiers.h>
#include "_cgo_export.h"

@interface SNPScreenshotFormatPicker : NSObject
@property(nonatomic, weak) NSSavePanel *panel;
@property(nonatomic, copy) NSArray<UTType *> *types;
- (void)changeFormat:(NSPopUpButton *)sender;
@end

@implementation SNPScreenshotFormatPicker
- (void)changeFormat:(NSPopUpButton *)sender {
    UTType *type = self.types[sender.indexOfSelectedItem];
    NSSavePanel *panel = self.panel;
    NSString *name = panel.nameFieldStringValue;
    NSString *extension = name.pathExtension;
    UTType *current = extension.length ? [UTType typeWithFilenameExtension:extension] : nil;
    panel.allowedContentTypes = @[type];
    if (current && [self.types containsObject:current]) {
        panel.nameFieldStringValue = [name.stringByDeletingPathExtension stringByAppendingPathExtension:type.preferredFilenameExtension];
    }
}
@end

void SNPShowScreenshotSavePanel(uintptr_t parentHandle, const char *folder, const char *name,
                                const char *title, const char *prompt, const char *formatLabel, uintptr_t completion) {
    NSSavePanel *panel = [NSSavePanel savePanel];
    panel.directoryURL = [NSURL fileURLWithFileSystemRepresentation:folder isDirectory:YES relativeToURL:nil];
    panel.title = @(title);
    panel.prompt = @(prompt);
    panel.canCreateDirectories = YES;
    panel.allowsOtherFileTypes = NO;

    NSArray<UTType *> *types = @[UTTypePNG, UTTypeJPEG, UTTypeTIFF, UTTypeWebP];
    NSString *filename = @(name);
    UTType *defaultType = [UTType typeWithFilenameExtension:filename.pathExtension];
    NSUInteger defaultIndex = defaultType ? [types indexOfObject:defaultType] : NSNotFound;
    if (defaultIndex == NSNotFound) defaultIndex = 0;
    defaultType = types[defaultIndex];
    SNPScreenshotFormatPicker *formatPicker = nil;
    if (@available(macOS 15.0, *)) {
        panel.allowedContentTypes = types;
        panel.currentContentType = defaultType;
        panel.showsContentTypes = YES;
    } else {
        formatPicker = [[SNPScreenshotFormatPicker alloc] init];
        formatPicker.panel = panel;
        formatPicker.types = types;
        panel.allowedContentTypes = @[defaultType];

        NSTextField *label = [NSTextField labelWithString:@(formatLabel)];
        NSPopUpButton *popup = [[NSPopUpButton alloc] initWithFrame:NSZeroRect pullsDown:NO];
        [popup addItemsWithTitles:@[@"PNG", @"JPEG", @"TIFF", @"WebP"]];
        [popup selectItemAtIndex:defaultIndex];
        popup.target = formatPicker;
        popup.action = @selector(changeFormat:);
        popup.accessibilityLabel = label.stringValue;

        NSStackView *row = [NSStackView stackViewWithViews:@[label, popup]];
        row.orientation = NSUserInterfaceLayoutOrientationHorizontal;
        row.alignment = NSLayoutAttributeCenterY;
        row.edgeInsets = NSEdgeInsetsMake(8, 12, 8, 12);
        row.frame = (NSRect){NSZeroPoint, row.fittingSize};
        panel.accessoryView = row;
    }
    panel.nameFieldStringValue = filename;

    void (^finished)(NSModalResponse) = ^(NSModalResponse response) {
        // Retain the older-system popup's target until the panel is dismissed.
        (void)formatPicker;
        const char *path = response == NSModalResponseOK ? panel.URL.fileSystemRepresentation : NULL;
        SNPScreenshotSavePanelFinished(completion, (char *)path, response != NSModalResponseCancel && !path);
    };
    NSWindow *parent = (__bridge NSWindow *)(void *)parentHandle;
    if (parent.visible) {
        [panel beginSheetModalForWindow:parent completionHandler:finished];
    } else {
        if (@available(macOS 14.0, *)) {
            [NSApp activate];
        } else {
            [NSApp activateIgnoringOtherApps:YES];
        }
        [panel beginWithCompletionHandler:finished];
    }
}

int SNPEncodeScreenshotExport(const void *png, size_t size, const char *path, const char *type) {
    if (!png || size == 0) return 0;
    @autoreleasepool {
        NSData *data = [NSData dataWithBytesNoCopy:(void *)png length:size freeWhenDone:NO];
        CGImageSourceRef source = CGImageSourceCreateWithData((__bridge CFDataRef)data, NULL);
        if (!source) return 0;
        CGImageRef image = CGImageSourceCreateImageAtIndex(source, 0, NULL);
        CFRelease(source);
        if (!image) return 0;

        NSString *contentType = @(type);
        NSURL *url = [NSURL fileURLWithFileSystemRepresentation:path isDirectory:NO relativeToURL:nil];
        CGImageDestinationRef writer = CGImageDestinationCreateWithURL((__bridge CFURLRef)url, (__bridge CFStringRef)contentType, 1, NULL);
        BOOL success = NO;
        if (writer) {
            NSDictionary *properties;
            if ([contentType isEqualToString:UTTypeJPEG.identifier]) {
                properties = @{
                    (__bridge NSString *)kCGImageDestinationLossyCompressionQuality: @0.92,
                    (__bridge NSString *)kCGImageDestinationBackgroundColor: (__bridge id)CGColorGetConstantColor(kCGColorWhite),
                };
            } else {
                properties = @{(__bridge NSString *)kCGImagePropertyTIFFDictionary: @{
                    (__bridge NSString *)kCGImagePropertyTIFFCompression: @5, // LZW
                }};
            }
            CGImageDestinationAddImage(writer, image, (__bridge CFDictionaryRef)properties);
            success = CGImageDestinationFinalize(writer);
            CFRelease(writer);
        }
        CGImageRelease(image);
        return success;
    }
}
