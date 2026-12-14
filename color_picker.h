#pragma once

#import <AppKit/AppKit.h>
#include <stdbool.h>
#include <stdint.h>

NS_ASSUME_NONNULL_BEGIN

typedef NS_ENUM(NSInteger, SNPColorFormat) {
    SNPColorFormatHEX = 0,
    SNPColorFormatRGB = 1,
    SNPColorFormatHSL = 2,
};

typedef struct {
    uint8_t r;
    uint8_t g;
    uint8_t b;
} SNPColorRGB;

typedef struct {
    CGFloat r;
    CGFloat g;
    CGFloat b;
    CGFloat a;
} SNPColorRGBA;

typedef struct {
    BOOL isNeutralLight;
    SNPColorRGBA tintHi;
    SNPColorRGBA tintLo;
    SNPColorRGBA tintEnd;
    SNPColorRGBA border;
    SNPColorRGBA glow;
    SNPColorRGBA accentInk;
    SNPColorRGBA checkInk;
} SNPColorChromaticStyle;

extern const NSInteger SNPColorLoupeCols;
extern const NSInteger SNPColorLoupeRows;
extern const NSInteger SNPColorLoupeCenterCol;
extern const NSInteger SNPColorLoupeCenterRow;
extern const CGFloat SNPColorLoupeCellPoints;
extern const CGFloat SNPColorLoupeWidth;
extern const CGFloat SNPColorLoupeHeight;
extern const CGFloat SNPColorLoupeOffset;

SNPColorFormat SNPColorFormatNext(SNPColorFormat format, BOOL reverse);
NSString *SNPColorFormatString(SNPColorRGB rgb, SNPColorFormat format);
void SNPColorRGBToHSL(SNPColorRGB rgb, int *outH, int *outS, int *outL);
CGFloat SNPColorRelativeLuminance(CGFloat r, CGFloat g, CGFloat b);
CGFloat SNPColorContrastRatio(CGFloat l1, CGFloat l2);
SNPColorChromaticStyle SNPComputeColorChromaticStyle(SNPColorRGB rgb, BOOL highContrast);
CGColorRef SNPColorCreateSRGBCGColor(SNPColorRGBA rgba) CF_RETURNS_RETAINED;
NSColor *SNPColorNSColorFromRGBA(SNPColorRGBA rgba);
CGPathRef SNPCreateAnimatableRoundedRectPath(CGRect rect, CGFloat radius) CF_RETURNS_RETAINED;

CGPoint SNPColorPixelPointForViewPoint(CGPoint viewPoint, CGSize viewSize, CGSize pixelSize);
CGRect SNPComputeColorLoupeFrame(CGRect bounds, CGPoint cursorPoint, CGSize loupeSize);
NSCursor *SNPColorCrosshairCursor(void);
BOOL SNPWriteColorTextToClipboard(NSString *text);

@interface SNPColorPickerSampler : NSObject
@property (nonatomic, readonly) CGSize pixelSize;
@property (nonatomic, readonly) BOOL hasImage;
- (void)setFrozenImage:(nullable CGImageRef)image;
- (BOOL)samplePatchAtPixelX:(NSInteger)px
                     pixelY:(NSInteger)py
               outCenterRGB:(SNPColorRGB *)outRGB
                    outRGBA:(uint8_t * _Nullable)outRGBA;
@end

@interface SNPColorCrosshairGuideView : NSView
- (void)updateForCursorPoint:(CGPoint)point;
@end

@interface SNPColorLoupeView : NSView
@property (nonatomic, readonly) SNPColorRGB centerRGB;
@property (nonatomic, readonly) SNPColorChromaticStyle chromaticStyle;
@property (nonatomic, readonly) SNPColorFormat colorFormat;
@property (nonatomic, readonly) NSInteger pixelX;
@property (nonatomic, readonly) NSInteger pixelY;
@property (nonatomic, readonly, copy) NSString *formattedValue;
@property (nonatomic, readonly, copy) NSString *coordinateText;
@property (nonatomic, readonly, copy) NSString *tagText;
@property (nonatomic, readonly, copy) NSString *hintText;
- (void)setCopyKey:(NSString *)key;
- (void)updateWithPatchRGBA:(const uint8_t *)rgba
                  centerRGB:(SNPColorRGB)rgb
                     pixelX:(NSInteger)px
                     pixelY:(NSInteger)py
                     format:(SNPColorFormat)format;
- (void)refreshAppearance;
@end

#ifdef SNP_ENABLE_TEST_SUPPORT
typedef BOOL (^SNPColorClipboardTestSink)(NSString *text);
void SNPColorPickerSetClipboardTestSink(SNPColorClipboardTestSink _Nullable sink);
#endif

NS_ASSUME_NONNULL_END
