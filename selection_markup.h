#pragma once

#import <AppKit/AppKit.h>
#include <stdint.h>
#import "redaction.h"

typedef NS_ENUM(NSInteger, SNPMarkupShape) {
    SNPMarkupShapeRectangle = 0,
    SNPMarkupShapeEllipse = 1,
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

typedef NS_ENUM(NSInteger, SNPMarkupAction) {
    SNPMarkupActionCancel,
    SNPMarkupActionCopyImage,
    SNPMarkupActionRecognizeText,
};

typedef void (^SNPMarkupCompletion)(SNPMarkupAction action,
                                    CGImageRef image,
                                    NSArray<SNPMarkupOutline *> *outlines,
                                    NSArray<SNPRedactionMark *> *redactions,
                                    CGFloat imageShortSide);

// Region captures supply the full display image so the crop can move before markup is added.
BOOL SNPShowMarkupEditor(NSPanel *selectionPanel, NSArray<NSPanel *> *otherPanels, CGRect selectionFrame, BOOL regionSelection, SNPMarkupCompletion completion);
void SNPSetMarkupImage(CGImageRef image);
void SNPCancelMarkupEditor(void);
