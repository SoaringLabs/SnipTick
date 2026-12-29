#pragma once

#import <AppKit/AppKit.h>
#import <QuartzCore/QuartzCore.h>
#include <stdint.h>
#import "redaction.h"

// Keep selection, markup and live scrolling at the same background brightness.
static inline NSColor *SNPSelectionShadeColor(void) {
    return [NSColor colorWithWhite:0 alpha:0.23];
}

// Render the same resize grips in both phases of a manual region screenshot.
@interface SNPRegionHandlesLayer : CALayer
// The rectangle is in the layer's unflipped coordinates. An empty rectangle hides the grips.
- (void)updateForSelectionRect:(CGRect)rect appearance:(NSAppearance *)appearance scale:(CGFloat)scale;
@end

@interface SNPMarkupFloatingSurfaceView : NSView
@property (nonatomic, readonly) NSView *surfaceView;
- (void)refreshAppearance;
@end

// Shared frosted-glass pixel dimension badge used in both selection and markup phases.
@interface SNPSelectionSizeBadgeView : SNPMarkupFloatingSurfaceView
@property (nonatomic, readonly) NSInteger pixelWidth;
@property (nonatomic, readonly) NSInteger pixelHeight;
@property (nonatomic, readonly, copy) NSString *displayText;
- (NSSize)updatePixelWidth:(NSInteger)width height:(NSInteger)height;
@end

CGRect SNPSelectionPixelRectForRegion(CGRect region,
                                      CGSize viewSize,
                                      CGSize sourcePixelSize,
                                      CGFloat fallbackScale);

CGRect SNPComputeSizeBadgeFrame(CGRect screenBounds,
                                CGRect visibleFlipped,
                                CGRect selectionRect,
                                CGSize badgeSize,
                                const CGRect *avoidRects,
                                NSUInteger avoidCount,
                                BOOL *outInsideSelection);

#ifdef SNP_ENABLE_TEST_SUPPORT
bool SNPTestInitialRegionHandles(void);
bool SNPTestSelectionSizeBadge(void);
#endif

typedef NS_ENUM(NSInteger, SNPMarkupShape) {
    SNPMarkupShapeRectangle = 0,
    SNPMarkupShapeEllipse = 1,
    SNPMarkupShapeLine,
    SNPMarkupShapeArrow,
    SNPMarkupShapeDoubleArrow,
    SNPMarkupShapePen,
};

@interface SNPMarkupOutline : NSObject
@property (nonatomic, readonly) CGRect bounds;       // Unit coordinates with a top-left origin.
@property (nonatomic, readonly) CGFloat strokeWidth; // Points in the displayed image.
@property (nonatomic, readonly) uint32_t rgb;
@property (nonatomic, readonly) SNPMarkupShape shape;
- (instancetype)initWithBounds:(CGRect)bounds
                    strokeWidth:(CGFloat)strokeWidth
                            rgb:(uint32_t)rgb
                          shape:(SNPMarkupShape)shape;
@end

// Ordered, normalized points retain direction even for horizontal and vertical lines.
@interface SNPMarkupPath : SNPMarkupOutline
@property (nonatomic, readonly, copy) NSArray<NSValue *> *points;
- (instancetype)initWithPoints:(NSArray<NSValue *> *)points width:(CGFloat)width rgb:(uint32_t)rgb shape:(SNPMarkupShape)shape;
- (void)drawInContext:(CGContextRef)context imageRect:(CGRect)rect scale:(CGFloat)scale;
@end

@interface SNPMarkupTextAnnotation : NSObject <NSCopying>
// Preserve wrapping for cropped text whose origin may now be outside the image.
@property (nonatomic) CGFloat layoutWidth;
@property (nonatomic, readonly, copy) NSString *text;
@property (nonatomic, readonly) CGPoint origin;      // Unit coordinates with a top-left origin.
@property (nonatomic, readonly, copy) NSString *fontFamily; // Empty string selects System Font.
@property (nonatomic, readonly) CGFloat fontSize;    // Points in the displayed image.
@property (nonatomic, readonly) uint32_t rgb;
- (instancetype)initWithText:(NSString *)text
                      origin:(CGPoint)origin
                  fontFamily:(NSString *)fontFamily
                    fontSize:(CGFloat)fontSize
                         rgb:(uint32_t)rgb;
@end

extern const CGFloat SNPMarkupDefaultTextFontSize;
extern const uint32_t SNPMarkupDefaultTextColorRGB;
extern const NSUInteger SNPMarkupMaxRecentTextFonts;

NSFont *SNPMarkupResolveTextFont(NSString *fontFamily, CGFloat fontSize);
NSString *SNPMarkupDisplayNameForFontFamily(NSString *fontFamily);
NSArray<NSString *> *SNPMarkupAvailableLocalFontFamilies(void);
NSArray<NSString *> *SNPMarkupRecentTextFontFamilies(void);
void SNPMarkupRecordRecentTextFontFamily(NSString *fontFamily);
NSArray<NSNumber *> *SNPMarkupTextFontSizePresets(void);
CGSize SNPMarkupMeasureTextSize(NSString *text, NSString *fontFamily, CGFloat fontSize, CGFloat maxWidth);
CGSize SNPMarkupLayoutUsedSize(NSLayoutManager *layout,
                               NSTextContainer *container,
                               NSFont *font,
                               CGFloat fontSize);
void SNPMarkupDrawTextInFlippedContext(CGContextRef context,
                                       NSString *text,
                                       NSString *fontFamily,
                                       CGFloat fontSize,
                                       uint32_t rgb,
                                       CGRect textRect);
BOOL SNPMarkupTextAnnotationIsValid(SNPMarkupTextAnnotation *annotation);
BOOL SNPDrawMarkupTextAnnotations(CGContextRef context,
                                  CGColorSpaceRef sRGB,
                                  CGSize imageSize,
                                  CGFloat pixelsPerPoint,
                                  NSArray<SNPMarkupTextAnnotation *> *annotations);
CGRect SNPMarkupComputeFontPickerFrame(CGRect screenBounds,
                                       CGRect visibleFlipped,
                                       CGRect imageRect,
                                       CGRect textStripFrame,
                                       CGRect anchorFrame,
                                       CGSize popupSize);

@interface SNPMarkupTextEditorView : NSTextView
@property (nonatomic) NSPoint contentOriginOffset;
@property (nonatomic, copy) void (^onTextDidChange)(void);
@property (nonatomic, copy) void (^onCommitRequest)(void);
@property (nonatomic, copy) void (^onCancelRequest)(void);
- (void)applyFontFamily:(NSString *)fontFamily fontSize:(CGFloat)fontSize rgb:(uint32_t)rgb;
- (NSRect)focusOutlineRect;
@end

typedef NS_ENUM(NSInteger, SNPMarkupAction) {
    SNPMarkupActionCancel,
    SNPMarkupActionCopyImage,
    SNPMarkupActionRecognizeText,
    SNPMarkupActionTranslateText,
    SNPMarkupActionScroll,
};

// The selected image is borrowed for the duration of the callback.
typedef void (^SNPMarkupCompletion)(SNPMarkupAction action,
                                    CGImageRef image,
                                    NSArray<SNPMarkupOutline *> *outlines,
                                    NSArray<SNPRedactionMark *> *redactions,
                                    NSArray<SNPMarkupTextAnnotation *> *textAnnotations,
                                    CGFloat imageShortSide,
                                    CGRect displayRegion);

// Frozen images keyed by panel window number enable translation for a manually selected region.
BOOL SNPShowMarkupEditor(NSPanel *selectionPanel, NSArray<NSPanel *> *otherPanels, CGRect selectionFrame,
                         NSDictionary<NSNumber *, id> *frozenPanelImages, SNPMarkupCompletion completion);
BOOL SNPShowScrollMarkupEditor(NSScreen *screen, CGImageRef image, CGRect displayRegion,
                               SNPMarkupCompletion completion);
CGImageRef SNPCopyDetachedRegionImage(CGImageRef source, CGRect pixels) CF_RETURNS_RETAINED;
void SNPSetMarkupImage(CGImageRef image);
void SNPCancelMarkupEditor(void);

NSColor *SNPMarkupFrameAccent(NSAppearance *appearance);
CGPoint SNPMarkupComputeToolbarOrigin(CGRect screenBounds, CGRect visibleFlipped,
                                      CGRect imageRect, CGSize toolbarSize);

@interface SNPScrollToolbar : NSView
// Visible frosted card and drop shadow mounted in the click-through overlay behind the toolbar window.
@property (nonatomic, readonly) SNPMarkupFloatingSurfaceView *surfaceBackdropView;
@property (nonatomic, readonly) NSButton *annotateButton;
@property (nonatomic, readonly) NSButton *cancelButton;
@property (nonatomic, readonly) NSButton *confirmButton;
@property (nonatomic, readonly) NSButton *previewButton;
- (void)refreshAppearance;
- (void)setPreviewVisible:(BOOL)visible;
- (void)showStatus:(NSString *)status height:(NSString *)height warning:(BOOL)warning;
@end

#ifdef SNP_ENABLE_TEST_SUPPORT
CGImageRef SNPTestCopyMarkupPNGRoundTrip(CGImageRef original, NSArray<SNPMarkupOutline *> *outlines,
                                        NSArray<SNPRedactionMark *> *redactions, NSArray<SNPMarkupTextAnnotation *> *texts,
                                        CGFloat imageShortSide) CF_RETURNS_RETAINED;
int SNPTestScrollMarkupEditor(char *errBuf, size_t errBufSize);

@interface SNPScrollToolbar (SNPTestSupport)
@property (nonatomic, readonly) NSTextField *statusLabel;
@property (nonatomic, readonly) NSImageView *indicatorView;
@property (nonatomic, readonly) NSView *dividerView;
@end
#endif
