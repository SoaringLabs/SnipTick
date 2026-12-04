#pragma once

#import <AppKit/AppKit.h>
#include <stdint.h>

typedef struct {
    CGFloat strokeFraction;
    uint32_t rgb;
} SNPMarkupStyle;

typedef void (^SNPMarkupCompletion)(BOOL confirmed, CGRect rectangle, SNPMarkupStyle style);

BOOL SNPShowMarkupEditor(NSPanel *selectionPanel, NSArray<NSPanel *> *otherPanels, CGRect selectionFrame, SNPMarkupCompletion completion);
void SNPSetMarkupImage(CGImageRef image);
void SNPCancelMarkupEditor(void);
