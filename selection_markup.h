#pragma once

#import <AppKit/AppKit.h>
#include <stdint.h>

typedef NS_ENUM(NSInteger, SNPMarkupShape) {
    SNPMarkupShapeRectangle = 0,
    SNPMarkupShapeEllipse = 1,
};

typedef struct {
    CGFloat strokeFraction;
    uint32_t rgb;
    SNPMarkupShape shape;
} SNPMarkupStyle;

typedef void (^SNPMarkupCompletion)(BOOL confirmed, CGRect rectangle, SNPMarkupStyle style);

BOOL SNPShowMarkupEditor(NSPanel *selectionPanel, NSArray<NSPanel *> *otherPanels, CGRect selectionFrame, SNPMarkupCompletion completion);
void SNPSetMarkupImage(CGImageRef image);
void SNPCancelMarkupEditor(void);
