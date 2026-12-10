#import "selection_markup.h"

#import <AppKit/AppKit.h>
#import <Carbon/Carbon.h>
#import <CoreText/CoreText.h>
#include <math.h>

const CGFloat SNPMarkupDefaultTextFontSize = 24.0;
const uint32_t SNPMarkupDefaultTextColorRGB = 0x20232A;
const NSUInteger SNPMarkupMaxRecentTextFonts = 6;

static NSString *const SNPMarkupRecentTextFontsKey = @"SnipTickRecentTextFontFamilies";
static const CGFloat SNPMarkupMinTextFontSize = 8.0;
static const CGFloat SNPMarkupMaxTextFontSize = 144.0;
static const CGFloat SNPMarkupPopupGap = 6.0;
static const CGFloat SNPMarkupPopupScreenMargin = 12.0;

static NSString *SNPMarkupTextLocalized(NSString *english) {
    return [NSBundle.mainBundle localizedStringForKey:english value:english table:nil];
}

static NSColor *SNPMarkupTextColorFromRGB(uint32_t rgb, CGFloat alpha) {
    return [NSColor colorWithSRGBRed:((rgb >> 16) & 255) / 255.0
                               green:((rgb >> 8) & 255) / 255.0
                                blue:(rgb & 255) / 255.0
                               alpha:alpha];
}

static CGFloat SNPMarkupClampTextFontSize(CGFloat size) {
    if (!isfinite(size) || size <= 0.0) return SNPMarkupDefaultTextFontSize;
    return MAX(SNPMarkupMinTextFontSize, MIN(SNPMarkupMaxTextFontSize, size));
}

@implementation SNPMarkupTextAnnotation

- (instancetype)initWithText:(NSString *)text
                      origin:(CGPoint)origin
                  fontFamily:(NSString *)fontFamily
                    fontSize:(CGFloat)fontSize
                         rgb:(uint32_t)rgb {
    self = [super init];
    if (!self) return nil;
    _text = [text copy] ?: @"";
    _origin = origin;
    _fontFamily = [fontFamily copy] ?: @"";
    _fontSize = fontSize;
    _rgb = rgb & 0xFFFFFFu;
    return self;
}

- (id)copyWithZone:(NSZone *)zone {
    return [[SNPMarkupTextAnnotation allocWithZone:zone] initWithText:_text
                                                               origin:_origin
                                                           fontFamily:_fontFamily
                                                             fontSize:_fontSize
                                                                  rgb:_rgb];
}

@end

NSArray<NSNumber *> *SNPMarkupTextFontSizePresets(void) {
    static NSArray<NSNumber *> *presets = nil;
    static dispatch_once_t onceToken;
    dispatch_once(&onceToken, ^{
        presets = @[@12, @14, @16, @18, @20, @24, @28, @32, @36, @44, @52, @64, @72];
    });
    return presets;
}

NSFont *SNPMarkupResolveTextFont(NSString *fontFamily, CGFloat fontSize) {
    CGFloat clampedSize = SNPMarkupClampTextFontSize(fontSize);
    if (fontFamily.length > 0) {
        NSFont *familyFont = [NSFontManager.sharedFontManager fontWithFamily:fontFamily
                                                                      traits:0
                                                                      weight:5
                                                                        size:clampedSize];
        if (familyFont) return familyFont;

        NSFont *named = [NSFont fontWithName:fontFamily size:clampedSize];
        if (named) return named;

        NSFontDescriptor *desc = [NSFontDescriptor fontDescriptorWithFontAttributes:@{
            NSFontFamilyAttribute: fontFamily,
        }];
        NSFont *fromDesc = [NSFont fontWithDescriptor:desc size:clampedSize];
        if (fromDesc) return fromDesc;
    }
    return [NSFont systemFontOfSize:clampedSize weight:NSFontWeightMedium];
}

NSString *SNPMarkupDisplayNameForFontFamily(NSString *fontFamily) {
    if (fontFamily.length == 0) {
        return SNPMarkupTextLocalized(@"System Font");
    }
    NSString *localized = [NSFontManager.sharedFontManager localizedNameForFamily:fontFamily face:nil];
    return localized.length > 0 ? localized : fontFamily;
}

NSArray<NSString *> *SNPMarkupAvailableLocalFontFamilies(void) {
    CFArrayRef rawFamilies = CTFontManagerCopyAvailableFontFamilyNames();
    NSArray<NSString *> *source = rawFamilies
        ? (__bridge_transfer NSArray<NSString *> *)rawFamilies
        : NSFontManager.sharedFontManager.availableFontFamilies;

    NSMutableSet<NSString *> *seen = [NSMutableSet setWithCapacity:source.count];
    NSMutableArray<NSString *> *families = [NSMutableArray arrayWithCapacity:source.count];
    for (NSString *family in source) {
        if (![family isKindOfClass:[NSString class]] || family.length == 0) continue;
        // Hide internal system families (".SF NS", ".AppleSystemUIFont", etc.).
        if ([family hasPrefix:@"."]) continue;
        if ([seen containsObject:family]) continue;
        [seen addObject:family];
        [families addObject:family];
    }
    [families sortUsingComparator:^NSComparisonResult(NSString *a, NSString *b) {
        NSString *da = SNPMarkupDisplayNameForFontFamily(a);
        NSString *db = SNPMarkupDisplayNameForFontFamily(b);
        NSComparisonResult cmp = [da localizedStandardCompare:db];
        if (cmp != NSOrderedSame) return cmp;
        return [a localizedStandardCompare:b];
    }];
    return [families copy];
}

NSArray<NSString *> *SNPMarkupRecentTextFontFamilies(void) {
    NSArray *saved = [NSUserDefaults.standardUserDefaults arrayForKey:SNPMarkupRecentTextFontsKey];
    if (![saved isKindOfClass:[NSArray class]] || saved.count == 0) return @[];

    NSSet<NSString *> *installed = [NSSet setWithArray:SNPMarkupAvailableLocalFontFamilies()];
    NSMutableOrderedSet<NSString *> *ordered = [NSMutableOrderedSet orderedSetWithCapacity:SNPMarkupMaxRecentTextFonts];
    for (id item in saved) {
        if (![item isKindOfClass:[NSString class]]) continue;
        NSString *family = (NSString *)item;
        if (family.length == 0 || ![installed containsObject:family]) continue;
        [ordered addObject:family];
        if (ordered.count >= SNPMarkupMaxRecentTextFonts) break;
    }
    return [ordered array];
}

void SNPMarkupRecordRecentTextFontFamily(NSString *fontFamily) {
    if (fontFamily.length == 0) return;
    NSSet<NSString *> *installed = [NSSet setWithArray:SNPMarkupAvailableLocalFontFamilies()];
    if (![installed containsObject:fontFamily]) return;

    NSMutableArray<NSString *> *updated = [NSMutableArray arrayWithObject:fontFamily];
    NSArray<NSString *> *existing = SNPMarkupRecentTextFontFamilies();
    for (NSString *family in existing) {
        if ([family isEqualToString:fontFamily]) continue;
        [updated addObject:family];
        if (updated.count >= SNPMarkupMaxRecentTextFonts) break;
    }
    [NSUserDefaults.standardUserDefaults setObject:[updated copy] forKey:SNPMarkupRecentTextFontsKey];
}

NSImage *SNPMarkupTextToolGlyphImage(void) {
    NSImage *image = [NSImage imageWithSize:NSMakeSize(14.0, 14.0)
                                    flipped:YES
                             drawingHandler:^BOOL(NSRect dstRect) {
        (void)dstRect;
        [[NSColor blackColor] setStroke];
        NSBezierPath *topBar = [NSBezierPath bezierPath];
        topBar.lineWidth = 1.5;
        topBar.lineCapStyle = NSLineCapStyleRound;
        [topBar moveToPoint:NSMakePoint(2.5, 2.5)];
        [topBar lineToPoint:NSMakePoint(11.5, 2.5)];
        [topBar stroke];

        NSBezierPath *stem = [NSBezierPath bezierPath];
        stem.lineWidth = 1.5;
        stem.lineCapStyle = NSLineCapStyleRound;
        [stem moveToPoint:NSMakePoint(7.0, 2.5)];
        [stem lineToPoint:NSMakePoint(7.0, 11.75)];
        [stem stroke];

        NSBezierPath *foot = [NSBezierPath bezierPath];
        foot.lineWidth = 1.35;
        foot.lineCapStyle = NSLineCapStyleRound;
        [foot moveToPoint:NSMakePoint(5.0, 11.75)];
        [foot lineToPoint:NSMakePoint(9.0, 11.75)];
        [foot stroke];
        return YES;
    }];
    image.template = YES;
    return image;
}

@interface SNPMarkupTextLayoutDelegate : NSObject <NSLayoutManagerDelegate>
@end

@implementation SNPMarkupTextLayoutDelegate

- (BOOL)layoutManager:(NSLayoutManager *)layoutManager
shouldSetLineFragmentRect:(inout NSRect *)lineFragmentRect
     lineFragmentUsedRect:(inout NSRect *)lineFragmentUsedRect
           baselineOffset:(inout CGFloat *)baselineOffset
          inTextContainer:(NSTextContainer *)textContainer
            forGlyphRange:(NSRange)glyphRange {
    (void)textContainer;
    NSTextStorage *storage = layoutManager.textStorage;
    NSRange charRange = [layoutManager characterRangeForGlyphRange:glyphRange actualGlyphRange:NULL];
    if (charRange.length == 0 || NSMaxRange(charRange) > storage.length) return NO;

    // Exclude trailing line breaks so CTLineGetImageBounds measures visible glyphs on this line only.
    NSRange visibleRange = charRange;
    while (visibleRange.length > 0) {
        unichar ch = [storage.string characterAtIndex:NSMaxRange(visibleRange) - 1];
        if (ch == '\n' || ch == '\r') {
            visibleRange.length -= 1;
        } else {
            break;
        }
    }
    if (visibleRange.length == 0) return NO;

    NSAttributedString *sub = [storage attributedSubstringFromRange:visibleRange];
    CTLineRef ctLine = CTLineCreateWithAttributedString((__bridge CFAttributedStringRef)sub);
    if (!ctLine) return NO;
    CGRect ink = CTLineGetImageBounds(ctLine, NULL);
    CFRelease(ctLine);
    if (CGRectIsEmpty(ink)) return NO;

    // Ensure tall ascenders and deep descenders (e.g. Latin g/y/p in CJK fonts whose typographic
    // descent is tighter than their Latin glyph bounds) remain strictly inside the line fragment
    // so glyphs, selection highlights, carets, and the focus border stay in geometric agreement.
    CGFloat inkTop = *baselineOffset - CGRectGetMaxY(ink);
    CGFloat topPad = (inkTop < 0.0) ? ceil(-inkTop) : 0.0;
    CGFloat adjustedBaseline = *baselineOffset + topPad;
    CGFloat inkBottom = adjustedBaseline - CGRectGetMinY(ink);
    CGFloat minHeight = ceil(inkBottom + 1.0);
    CGFloat newHeight = MAX(lineFragmentRect->size.height + topPad, minHeight);

    if (topPad > 0.0 || newHeight > lineFragmentRect->size.height + 0.01) {
        *baselineOffset = adjustedBaseline;
        lineFragmentRect->size.height = newHeight;
        lineFragmentUsedRect->size.height = newHeight;
        return YES;
    }
    return NO;
}

@end

static SNPMarkupTextLayoutDelegate *SNPMarkupSharedTextLayoutDelegate(void) {
    static SNPMarkupTextLayoutDelegate *shared = nil;
    static dispatch_once_t onceToken;
    dispatch_once(&onceToken, ^{
        shared = [[SNPMarkupTextLayoutDelegate alloc] init];
    });
    return shared;
}

static NSParagraphStyle *SNPMarkupCreateTextParagraphStyle(NSFont *font) {
    NSMutableParagraphStyle *para = [[NSMutableParagraphStyle alloc] init];
    para.alignment = NSTextAlignmentLeft;
    para.lineBreakMode = NSLineBreakByWordWrapping;
    // NSLayoutManager.usesFontLeading is disabled so font leading never inflates single-line or
    // last-line selection/caret/outline geometry; retain proportional inter-line spacing for fonts
    // with intrinsic leading (e.g. Hiragino Sans) between lines only.
    if (font && font.leading > 0.5) {
        para.lineSpacing = ceil(font.leading * 0.35);
    }
    return para;
}

static void SNPMarkupConfigureTextLayout(NSLayoutManager *layout, NSTextContainer *container) {
    layout.usesFontLeading = NO;
    layout.backgroundLayoutEnabled = NO;
    layout.delegate = SNPMarkupSharedTextLayoutDelegate();
    container.lineFragmentPadding = 0.0;
}

static void SNPMarkupWithTextLayout(NSString *text,
                                    NSString *fontFamily,
                                    CGFloat fontSize,
                                    uint32_t rgb,
                                    CGFloat maxWidth,
                                    void (^block)(NSLayoutManager *layout,
                                                  NSTextContainer *container,
                                                  NSFont *font,
                                                  CGFloat clampedSize)) {
    static NSObject *layoutLock = nil;
    static dispatch_once_t onceToken;
    dispatch_once(&onceToken, ^{
        layoutLock = [[NSObject alloc] init];
    });

    @synchronized(layoutLock) {
        CGFloat clampedSize = SNPMarkupClampTextFontSize(fontSize);
        NSFont *font = SNPMarkupResolveTextFont(fontFamily, clampedSize);
        NSColor *ink = SNPMarkupTextColorFromRGB(rgb, 1.0);
        NSParagraphStyle *para = SNPMarkupCreateTextParagraphStyle(font);
        NSMutableDictionary<NSAttributedStringKey, id> *attrs = [NSMutableDictionary dictionaryWithCapacity:3];
        if (font) attrs[NSFontAttributeName] = font;
        if (ink) attrs[NSForegroundColorAttributeName] = ink;
        if (para) attrs[NSParagraphStyleAttributeName] = para;

        CGFloat constraintWidth = (isfinite(maxWidth) && maxWidth > 1.0) ? maxWidth : CGFLOAT_MAX;
        NSTextStorage *storage = [[NSTextStorage alloc] initWithString:(text ?: @"") attributes:attrs];
        NSLayoutManager *layout = [[NSLayoutManager alloc] init];
        NSTextContainer *container = [[NSTextContainer alloc] initWithContainerSize:NSMakeSize(constraintWidth, CGFLOAT_MAX)];
        SNPMarkupConfigureTextLayout(layout, container);
        [layout addTextContainer:container];
        [storage addLayoutManager:layout];

        block(layout, container, font, clampedSize);
    }
}

CGSize SNPMarkupLayoutUsedSize(NSLayoutManager *layout,
                               NSTextContainer *container,
                               NSFont *font,
                               CGFloat fontSize) {
    CGFloat clampedSize = SNPMarkupClampTextFontSize(fontSize);
    CGFloat maxWidth = container.containerSize.width;
    CGFloat defaultHeight = font ? ceil([layout defaultLineHeightForFont:font]) : ceil(clampedSize * 1.2);
    defaultHeight = MAX(1.0, defaultHeight);

    [layout ensureLayoutForTextContainer:container];
    NSRange glyphs = [layout glyphRangeForTextContainer:container];
    if (glyphs.length == 0) {
        CGFloat emptyW = MAX(32.0, ceil(clampedSize * 0.8));
        if (isfinite(maxWidth) && maxWidth > 0.0 && maxWidth < CGFLOAT_MAX) {
            emptyW = MIN(maxWidth, emptyW);
        }
        return CGSizeMake(MAX(1.0, emptyW), defaultHeight);
    }

    __block CGFloat maxX = 0.0;
    __block CGFloat maxY = 0.0;
    [layout enumerateLineFragmentsForGlyphRange:glyphs
                                     usingBlock:^(NSRect lineRect, NSRect usedRect,
                                                  NSTextContainer *lineContainer, NSRange lineGlyphs, BOOL *stop) {
        (void)lineRect;
        (void)lineContainer;
        (void)lineGlyphs;
        (void)stop;
        maxX = MAX(maxX, NSMaxX(usedRect));
        maxY = MAX(maxY, NSMaxY(usedRect));
    }];

    // Account for trailing newline caret line without adopting extraLineFragmentRect's full container width.
    NSRect extraRect = [layout extraLineFragmentRect];
    if (!NSIsEmptyRect(extraRect)) {
        maxY = MAX(maxY, NSMaxY(extraRect));
        NSRect extraUsed = [layout extraLineFragmentUsedRect];
        maxX = MAX(maxX, NSMaxX(extraUsed) + 2.0);
    }

    CGFloat w = (maxX < 1.0) ? MAX(12.0, ceil(clampedSize * 0.4)) : (ceil(maxX) + 2.0);
    CGFloat h = ceil(MAX(1.0, maxY));
    if (isfinite(maxWidth) && maxWidth > 0.0 && maxWidth < CGFLOAT_MAX) {
        w = MIN(maxWidth, w);
    }
    return CGSizeMake(MAX(1.0, w), h);
}

CGSize SNPMarkupMeasureTextSize(NSString *text, NSString *fontFamily, CGFloat fontSize, CGFloat maxWidth) {
    __block CGSize result = CGSizeZero;
    SNPMarkupWithTextLayout(text, fontFamily, fontSize, SNPMarkupDefaultTextColorRGB, maxWidth,
                            ^(NSLayoutManager *layout, NSTextContainer *container, NSFont *font, CGFloat clampedSize) {
        result = SNPMarkupLayoutUsedSize(layout, container, font, clampedSize);
    });
    return result;
}

void SNPMarkupDrawTextInFlippedContext(CGContextRef context,
                                       NSString *text,
                                       NSString *fontFamily,
                                       CGFloat fontSize,
                                       uint32_t rgb,
                                       CGRect textRect) {
    if (!context || text.length == 0 || CGRectIsEmpty(textRect)) return;

    SNPMarkupWithTextLayout(text, fontFamily, fontSize, rgb, CGRectGetWidth(textRect),
                            ^(NSLayoutManager *layout, NSTextContainer *container, NSFont *font, CGFloat clampedSize) {
        (void)font;
        (void)clampedSize;
        [layout ensureLayoutForTextContainer:container];
        NSRange glyphs = [layout glyphRangeForTextContainer:container];
        if (glyphs.length == 0) return;

        CGContextSaveGState(context);
        CGContextSetAllowsAntialiasing(context, true);
        CGContextSetShouldAntialias(context, true);
        CGContextSetAllowsFontSubpixelPositioning(context, true);
        CGContextSetShouldSubpixelPositionFonts(context, true);
        NSGraphicsContext *ngc = [NSGraphicsContext graphicsContextWithCGContext:context flipped:YES];
        [NSGraphicsContext saveGraphicsState];
        [NSGraphicsContext setCurrentContext:ngc];
        [layout drawGlyphsForGlyphRange:glyphs atPoint:textRect.origin];
        [NSGraphicsContext restoreGraphicsState];
        CGContextRestoreGState(context);
    });
}

static BOOL SNPMarkupTextAnnotationIsValid(SNPMarkupTextAnnotation *annotation) {
    if (!annotation || annotation.text.length == 0) return NO;
    if (!isfinite(annotation.origin.x) || !isfinite(annotation.origin.y)) return NO;
    if (annotation.origin.x < 0.0 || annotation.origin.x > 1.0 ||
        annotation.origin.y < 0.0 || annotation.origin.y > 1.0) {
        return NO;
    }
    if (!isfinite(annotation.fontSize) || annotation.fontSize <= 0.0) return NO;
    return YES;
}

BOOL SNPDrawMarkupTextAnnotations(CGContextRef context,
                                  CGColorSpaceRef sRGB,
                                  CGSize imageSize,
                                  CGFloat pixelsPerPoint,
                                  NSArray<SNPMarkupTextAnnotation *> *annotations) {
    if (!context || !sRGB || annotations.count == 0) return YES;
    if (!isfinite(pixelsPerPoint) || pixelsPerPoint <= 0.0) return NO;
    if (imageSize.width <= 0.0 || imageSize.height <= 0.0) return NO;

    CGFloat displayW = imageSize.width / pixelsPerPoint;
    CGFloat displayH = imageSize.height / pixelsPerPoint;
    if (!(displayW > 0.0) || !(displayH > 0.0)) return NO;

    for (SNPMarkupTextAnnotation *annotation in annotations) {
        if (!SNPMarkupTextAnnotationIsValid(annotation)) return NO;

        CGFloat originX = annotation.origin.x * displayW;
        CGFloat originY = annotation.origin.y * displayH;
        CGFloat availW = MAX(1.0, displayW - originX);

        SNPMarkupWithTextLayout(annotation.text,
                                annotation.fontFamily,
                                annotation.fontSize,
                                annotation.rgb,
                                availW,
                                ^(NSLayoutManager *layout, NSTextContainer *container, NSFont *font, CGFloat clampedSize) {
            (void)font;
            (void)clampedSize;
            [layout ensureLayoutForTextContainer:container];
            NSRange glyphs = [layout glyphRangeForTextContainer:container];
            if (glyphs.length == 0) return;

            CGContextSaveGState(context);
            CGContextClipToRect(context, CGRectMake(0.0, 0.0, imageSize.width, imageSize.height));
            // Flip from Y-up bitmap pixels to top-left display points matching SNPMarkupCanvasView.
            CGContextTranslateCTM(context, 0.0, imageSize.height);
            CGContextScaleCTM(context, pixelsPerPoint, -pixelsPerPoint);
            CGContextSetAllowsAntialiasing(context, true);
            CGContextSetShouldAntialias(context, true);
            CGContextSetAllowsFontSmoothing(context, false);
            CGContextSetShouldSmoothFonts(context, false);
            CGContextSetAllowsFontSubpixelPositioning(context, true);
            CGContextSetShouldSubpixelPositionFonts(context, true);
            NSGraphicsContext *ngc = [NSGraphicsContext graphicsContextWithCGContext:context flipped:YES];
            [NSGraphicsContext saveGraphicsState];
            [NSGraphicsContext setCurrentContext:ngc];
            [layout drawGlyphsForGlyphRange:glyphs atPoint:NSMakePoint(originX, originY)];
            [NSGraphicsContext restoreGraphicsState];
            CGContextRestoreGState(context);
        });
    }
    return YES;
}

static BOOL SNPMarkupRectFitsInVisible(CGRect rect, CGRect visibleBounds, CGFloat margin) {
    CGFloat minX = CGRectGetMinX(visibleBounds) + margin;
    CGFloat maxX = CGRectGetMaxX(visibleBounds) - margin;
    CGFloat minY = CGRectGetMinY(visibleBounds) + margin;
    CGFloat maxY = CGRectGetMaxY(visibleBounds) - margin;
    return CGRectGetMinX(rect) >= minX - 0.5 &&
           CGRectGetMaxX(rect) <= maxX + 0.5 &&
           CGRectGetMinY(rect) >= minY - 0.5 &&
           CGRectGetMaxY(rect) <= maxY + 0.5;
}

static BOOL SNPMarkupRectClearOfSelection(CGRect rect, CGRect imageRect) {
    if (CGRectIsEmpty(imageRect)) return YES;
    CGRect overlap = CGRectIntersection(rect, imageRect);
    return CGRectIsNull(overlap) || CGRectGetWidth(overlap) <= 0.5 || CGRectGetHeight(overlap) <= 0.5;
}

CGRect SNPMarkupComputeFontPickerFrame(CGRect screenBounds,
                                       CGRect visibleFlipped,
                                       CGRect imageRect,
                                       CGRect textStripFrame,
                                       CGRect anchorFrame,
                                       CGSize popupSize) {
    CGRect visible = CGRectIsEmpty(visibleFlipped) ? screenBounds : CGRectIntersection(screenBounds, visibleFlipped);
    if (CGRectIsEmpty(visible)) visible = screenBounds;

    CGFloat marginX = MIN(SNPMarkupPopupScreenMargin, MAX(0.0, (CGRectGetWidth(visible) - popupSize.width) * 0.5));
    CGFloat marginY = MIN(SNPMarkupPopupScreenMargin, MAX(0.0, (CGRectGetHeight(visible) - popupSize.height) * 0.5));
    CGFloat w = MIN(popupSize.width, MAX(120.0, CGRectGetWidth(visible) - 2.0 * marginX));
    CGFloat h = MIN(popupSize.height, MAX(140.0, CGRectGetHeight(visible) - 2.0 * marginY));

    CGFloat minX = CGRectGetMinX(visible) + marginX;
    CGFloat maxX = MAX(minX, CGRectGetMaxX(visible) - marginX - w);
    CGFloat minY = CGRectGetMinY(visible) + marginY;
    CGFloat maxY = MAX(minY, CGRectGetMaxY(visible) - marginY - h);

    CGFloat anchorX = (!CGRectIsEmpty(anchorFrame)) ? CGRectGetMinX(anchorFrame) : CGRectGetMinX(textStripFrame);
    CGFloat clampedAnchorX = MAX(minX, MIN(maxX, round(anchorX)));

    CGRect belowStrip = CGRectMake(clampedAnchorX, round(CGRectGetMaxY(textStripFrame) + SNPMarkupPopupGap), w, h);
    CGRect aboveStrip = CGRectMake(clampedAnchorX, round(CGRectGetMinY(textStripFrame) - SNPMarkupPopupGap - h), w, h);

    CGFloat sideY = MAX(minY, MIN(maxY, round(CGRectGetMinY(textStripFrame))));
    CGRect rightOfSelection = CGRectMake(round(CGRectGetMaxX(imageRect) + SNPMarkupPopupGap), sideY, w, h);
    CGRect leftOfSelection = CGRectMake(round(CGRectGetMinX(imageRect) - SNPMarkupPopupGap - w), sideY, w, h);
    CGRect rightOfStrip = CGRectMake(round(CGRectGetMaxX(textStripFrame) + SNPMarkupPopupGap), sideY, w, h);
    CGRect leftOfStrip = CGRectMake(round(CGRectGetMinX(textStripFrame) - SNPMarkupPopupGap - w), sideY, w, h);

    BOOL stripAboveSelection = (!CGRectIsEmpty(imageRect) &&
                                CGRectGetMaxY(textStripFrame) <= CGRectGetMinY(imageRect) + 1.0);

    CGRect preferredCandidates[6];
    if (stripAboveSelection) {
        preferredCandidates[0] = aboveStrip;
        preferredCandidates[1] = belowStrip;
    } else {
        preferredCandidates[0] = belowStrip;
        preferredCandidates[1] = aboveStrip;
    }
    preferredCandidates[2] = rightOfSelection;
    preferredCandidates[3] = leftOfSelection;
    preferredCandidates[4] = rightOfStrip;
    preferredCandidates[5] = leftOfStrip;

    // 1. Prefer positions that fit on screen AND stay outside the screenshot selection.
    for (int i = 0; i < 6; i++) {
        CGRect candidate = preferredCandidates[i];
        if (SNPMarkupRectFitsInVisible(candidate, visible, MIN(marginX, marginY)) &&
            SNPMarkupRectClearOfSelection(candidate, imageRect)) {
            return candidate;
        }
    }

    // 2. Next prefer positions that fit on screen cleanly beside/below/above the strip.
    for (int i = 0; i < 2; i++) {
        CGRect candidate = preferredCandidates[i];
        if (SNPMarkupRectFitsInVisible(candidate, visible, MIN(marginX, marginY))) {
            return candidate;
        }
    }

    // 3. Fallback when space is tight (e.g. fullscreen capture): clamp within visible area,
    // choosing whichever side of the text strip has more vertical room.
    CGFloat roomBelow = CGRectGetMaxY(visible) - marginY - (CGRectGetMaxY(textStripFrame) + SNPMarkupPopupGap);
    CGFloat roomAbove = (CGRectGetMinY(textStripFrame) - SNPMarkupPopupGap) - (CGRectGetMinY(visible) + marginY);
    CGFloat fallbackY = (roomBelow >= roomAbove)
        ? MAX(minY, MIN(maxY, CGRectGetMaxY(textStripFrame) + SNPMarkupPopupGap))
        : MAX(minY, MIN(maxY, CGRectGetMinY(textStripFrame) - SNPMarkupPopupGap - h));
    return CGRectMake(clampedAnchorX, round(fallbackY), w, h);
}

@implementation SNPMarkupTextEditorView {
    NSString *_fontFamily;
    CGFloat _fontSize;
    uint32_t _rgb;
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (!self) return nil;
    _fontFamily = @"";
    _fontSize = SNPMarkupDefaultTextFontSize;
    _rgb = SNPMarkupDefaultTextColorRGB;

    self.editable = YES;
    self.selectable = YES;
    self.richText = NO;
    self.importsGraphics = NO;
    self.allowsUndo = YES;
    self.drawsBackground = NO;
    self.backgroundColor = NSColor.clearColor;
    self.fieldEditor = NO;
    self.automaticQuoteSubstitutionEnabled = NO;
    self.automaticDashSubstitutionEnabled = NO;
    self.automaticTextReplacementEnabled = NO;
    self.automaticSpellingCorrectionEnabled = NO;
    self.continuousSpellCheckingEnabled = NO;
    self.grammarCheckingEnabled = NO;
    self.smartInsertDeleteEnabled = NO;
    self.usesFindPanel = NO;
    self.usesInspectorBar = NO;
    self.textContainerInset = NSZeroSize;
    self.textContainer.widthTracksTextView = NO;
    self.textContainer.heightTracksTextView = NO;
    SNPMarkupConfigureTextLayout(self.layoutManager, self.textContainer);
    self.horizontallyResizable = NO;
    self.verticallyResizable = NO;
    self.focusRingType = NSFocusRingTypeNone;
    if (@available(macOS 14.0, *)) {
        self.clipsToBounds = YES;
    }

    [self applyFontFamily:_fontFamily fontSize:_fontSize rgb:_rgb];
    return self;
}

- (BOOL)isOpaque { return NO; }
- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }

- (void)applyFontFamily:(NSString *)fontFamily fontSize:(CGFloat)fontSize rgb:(uint32_t)rgb {
    _fontFamily = [fontFamily copy] ?: @"";
    _fontSize = SNPMarkupClampTextFontSize(fontSize);
    _rgb = rgb & 0xFFFFFFu;

    NSFont *font = SNPMarkupResolveTextFont(_fontFamily, _fontSize);
    NSColor *ink = SNPMarkupTextColorFromRGB(_rgb, 1.0);
    NSParagraphStyle *para = SNPMarkupCreateTextParagraphStyle(font);

    NSDictionary<NSAttributedStringKey, id> *attrs = @{
        NSFontAttributeName: font,
        NSForegroundColorAttributeName: ink,
        NSParagraphStyleAttributeName: para,
    };
    self.font = font;
    self.textColor = ink;
    self.defaultParagraphStyle = para;
    self.typingAttributes = attrs;
    self.insertionPointColor = ink;

    if (self.textStorage.length > 0) {
        NSRange fullRange = NSMakeRange(0, self.textStorage.length);
        [self.textStorage beginEditing];
        if (self.hasMarkedText) {
            [self.textStorage addAttributes:attrs range:fullRange];
        } else {
            [self.textStorage setAttributes:attrs range:fullRange];
        }
        [self.textStorage endEditing];
    }
    self.needsDisplay = YES;
}

- (NSRect)focusOutlineRect {
    return self.bounds;
}

- (void)didChangeText {
    [super didChangeText];
    if (self.onTextDidChange) self.onTextDidChange();
}

- (void)setMarkedText:(id)string selectedRange:(NSRange)selectedRange replacementRange:(NSRange)replacementRange {
    [super setMarkedText:string selectedRange:selectedRange replacementRange:replacementRange];
    if (self.onTextDidChange) self.onTextDidChange();
}

- (void)unmarkText {
    [super unmarkText];
    if (self.onTextDidChange) self.onTextDidChange();
}

- (void)paste:(id)sender {
    [self pasteAsPlainText:sender];
}

- (void)rightMouseDown:(NSEvent *)event {
    (void)event;
    // Consume right-click inside the active editor so it never cancels the screenshot mid-edit.
}

- (void)doCommandBySelector:(SEL)selector {
    if (self.hasMarkedText) {
        [super doCommandBySelector:selector];
        return;
    }
    if (selector == @selector(insertNewline:)) {
        NSEventModifierFlags flags = NSApp.currentEvent.modifierFlags;
        if ((flags & (NSEventModifierFlagShift | NSEventModifierFlagOption)) != 0) {
            [super insertNewlineIgnoringFieldEditor:self];
            return;
        }
        if (self.onCommitRequest) {
            self.onCommitRequest();
            return;
        }
    } else if (selector == @selector(cancelOperation:)) {
        if (self.onCancelRequest) {
            self.onCancelRequest();
            return;
        }
    }
    [super doCommandBySelector:selector];
}

- (BOOL)performKeyEquivalent:(NSEvent *)event {
    if (!event || self.window.firstResponder != self) {
        return [super performKeyEquivalent:event];
    }
    if (self.hasMarkedText) {
        return NO;
    }
    NSEventModifierFlags relevant = event.modifierFlags &
        (NSEventModifierFlagCommand | NSEventModifierFlagOption | NSEventModifierFlagControl | NSEventModifierFlagShift);
    if ((event.keyCode == kVK_Return || event.keyCode == kVK_ANSI_KeypadEnter) &&
        relevant == NSEventModifierFlagCommand) {
        if (self.onCommitRequest) self.onCommitRequest();
        return YES;
    }
    NSString *chars = event.charactersIgnoringModifiers.lowercaseString;
    if (relevant == NSEventModifierFlagCommand) {
        if ([chars isEqualToString:@"a"] || event.keyCode == kVK_ANSI_A) {
            [self selectAll:nil];
            return YES;
        }
        if ([chars isEqualToString:@"c"] || event.keyCode == kVK_ANSI_C) {
            [self copy:nil];
            return YES;
        }
        if ([chars isEqualToString:@"x"] || event.keyCode == kVK_ANSI_X) {
            [self cut:nil];
            return YES;
        }
        if ([chars isEqualToString:@"v"] || event.keyCode == kVK_ANSI_V) {
            [self pasteAsPlainText:nil];
            return YES;
        }
        if ([chars isEqualToString:@"z"] || event.keyCode == kVK_ANSI_Z) {
            [self.undoManager undo];
            return YES;
        }
    } else if (relevant == (NSEventModifierFlagCommand | NSEventModifierFlagShift)) {
        if ([chars isEqualToString:@"z"] || event.keyCode == kVK_ANSI_Z) {
            [self.undoManager redo];
            return YES;
        }
    }
    return [super performKeyEquivalent:event];
}

@end

#ifdef SNP_ENABLE_TEST_SUPPORT
#include "native.h"

bool SNPTestFontPickerPlacement(double screenW, double screenH,
                                double selX, double selY, double selW, double selH,
                                double stripX, double stripY, double stripW, double stripH,
                                double anchorX, double anchorY, double anchorW, double anchorH,
                                double popupW, double popupH,
                                double *outX, double *outY, double *outW, double *outH) {
    CGRect screen = CGRectMake(0.0, 0.0, screenW, screenH);
    CGRect sel = CGRectMake(selX, selY, selW, selH);
    CGRect strip = CGRectMake(stripX, stripY, stripW, stripH);
    CGRect anchor = CGRectMake(anchorX, anchorY, anchorW, anchorH);
    CGRect frame = SNPMarkupComputeFontPickerFrame(screen, screen, sel, strip, anchor, CGSizeMake(popupW, popupH));
    if (outX) *outX = frame.origin.x;
    if (outY) *outY = frame.origin.y;
    if (outW) *outW = frame.size.width;
    if (outH) *outH = frame.size.height;
    return !CGRectIsEmpty(frame);
}
#endif
