#pragma once

#import <AppKit/AppKit.h>

typedef void (^SNPMarkupCompletion)(BOOL confirmed, CGRect rectangle);

BOOL SNPShowMarkupEditor(NSScreen *screen, CGRect selectionFrame, CGImageRef image, SNPMarkupCompletion completion);
void SNPCancelMarkupEditor(void);
