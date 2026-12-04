#pragma once

#import <AppKit/AppKit.h>

typedef void (^SNPMarkupCompletion)(BOOL confirmed, CGRect rectangle);

BOOL SNPShowMarkupEditor(NSPanel *selectionPanel, NSArray<NSPanel *> *otherPanels, CGRect selectionFrame, SNPMarkupCompletion completion);
void SNPSetMarkupImage(CGImageRef image);
void SNPCancelMarkupEditor(void);
