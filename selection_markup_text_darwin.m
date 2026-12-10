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

static CTParagraphStyleRef SNPMarkupCreateParagraphStyle(void) CF_RETURNS_RETAINED {
    CTTextAlignment alignment = kCTTextAlignmentLeft;
    CTLineBreakMode lineBreak = kCTLineBreakByWordWrapping;
    CTParagraphStyleSetting settings[] = {
        { kCTParagraphStyleSpecifierAlignment, sizeof(alignment), &alignment },
        { kCTParagraphStyleSpecifierLineBreakMode, sizeof(lineBreak), &lineBreak },
    };
    return CTParagraphStyleCreate(settings, sizeof(settings) / sizeof(settings[0]));
}

static NSAttributedString *SNPMarkupCreateCoreTextAttributedString(NSString *text,
                                                                   NSString *fontFamily,
                                                                   CGFloat fontSize,
                                                                   CGColorRef inkColor) {
    NSString *safeText = text ?: @"";
    NSFont *font = SNPMarkupResolveTextFont(fontFamily, fontSize);
    CTParagraphStyleRef paragraph = SNPMarkupCreateParagraphStyle();

    NSMutableDictionary *attrs = [NSMutableDictionary dictionaryWithCapacity:3];
    if (font) {
        attrs[(__bridge NSString *)kCTFontAttributeName] = font;
    }
    if (paragraph) {
        attrs[(__bridge NSString *)kCTParagraphStyleAttributeName] = (__bridge id)paragraph;
        CFRelease(paragraph);
    }
    if (inkColor) {
        attrs[(__bridge NSString *)kCTForegroundColorAttributeName] = (__bridge id)inkColor;
    }
    return [[NSAttributedString alloc] initWithString:safeText attributes:attrs];
}

static CGFloat SNPMarkupSingleLineHeight(NSString *fontFamily, CGFloat fontSize) {
    NSFont *font = SNPMarkupResolveTextFont(fontFamily, fontSize);
    CGFloat h = ceil(font.ascender - font.descender + MAX(0.0, font.leading));
    return MAX(ceil(SNPMarkupClampTextFontSize(fontSize) * 1.2), h);
}

CGSize SNPMarkupMeasureTextSize(NSString *text, NSString *fontFamily, CGFloat fontSize, CGFloat maxWidth) {
    CGFloat clampedSize = SNPMarkupClampTextFontSize(fontSize);
    CGFloat lineHeight = SNPMarkupSingleLineHeight(fontFamily, clampedSize);
    CGFloat constraintWidth = (isfinite(maxWidth) && maxWidth > 1.0) ? maxWidth : CGFLOAT_MAX;

    if (text.length == 0) {
        return CGSizeMake(MIN(constraintWidth, MAX(12.0, ceil(clampedSize * 0.6))), lineHeight);
    }

    NSAttributedString *attributed = SNPMarkupCreateCoreTextAttributedString(text, fontFamily, clampedSize, NULL);
    CTFramesetterRef framesetter = CTFramesetterCreateWithAttributedString((__bridge CFAttributedStringRef)attributed);
    if (!framesetter) {
        return CGSizeMake(MIN(constraintWidth, 24.0), lineHeight);
    }

    CGSize constraints = CGSizeMake(constraintWidth, CGFLOAT_MAX);
    CGSize suggested = CTFramesetterSuggestFrameSizeWithConstraints(framesetter,
                                                                    CFRangeMake(0, 0),
                                                                    NULL,
                                                                    constraints,
                                                                    NULL);
    CFRelease(framesetter);

    CGFloat w = ceil(MAX(1.0, suggested.width));
    CGFloat h = ceil(MAX(lineHeight, suggested.height));
    // Account for an explicit trailing newline which CoreText's suggest helper omits from height.
    if ([text hasSuffix:@"\n"]) {
        h += lineHeight;
    }
    if (constraintWidth < CGFLOAT_MAX) {
        w = MIN(ceil(constraintWidth), w);
    }
    return CGSizeMake(w, h);
}

static void SNPMarkupDrawCoreTextInRect(CGContextRef context,
                                        NSAttributedString *attributed,
                                        CGRect yUpRect) {
    if (!context || attributed.length == 0 || CGRectIsEmpty(yUpRect)) return;
    CTFramesetterRef framesetter = CTFramesetterCreateWithAttributedString((__bridge CFAttributedStringRef)attributed);
    if (!framesetter) return;

    CGPathRef path = CGPathCreateWithRect(yUpRect, NULL);
    if (path) {
        CTFrameRef frame = CTFramesetterCreateFrame(framesetter, CFRangeMake(0, 0), path, NULL);
        if (frame) {
            CGContextSetTextMatrix(context, CGAffineTransformIdentity);
            CTFrameDraw(frame, context);
            CFRelease(frame);
        }
        CGPathRelease(path);
    }
    CFRelease(framesetter);
}

void SNPMarkupDrawTextInFlippedContext(CGContextRef context,
                                       NSString *text,
                                       NSString *fontFamily,
                                       CGFloat fontSize,
                                       uint32_t rgb,
                                       CGRect textRect) {
    if (!context || text.length == 0 || CGRectIsEmpty(textRect)) return;

    CGColorSpaceRef sRGB = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    if (!sRGB) return;
    CGFloat components[] = {
        ((rgb >> 16) & 255) / 255.0,
        ((rgb >> 8) & 255) / 255.0,
        (rgb & 255) / 255.0,
        1.0,
    };
    CGColorRef ink = CGColorCreate(sRGB, components);
    CGColorSpaceRelease(sRGB);
    if (!ink) return;

    NSAttributedString *attributed = SNPMarkupCreateCoreTextAttributedString(text, fontFamily, fontSize, ink);
    CGColorRelease(ink);

    CGFloat drawW = ceil(CGRectGetWidth(textRect)) + 2.0;
    CGFloat drawH = ceil(CGRectGetHeight(textRect)) + 4.0;

    CGContextSaveGState(context);
    CGContextSetAllowsAntialiasing(context, true);
    CGContextSetShouldAntialias(context, true);
    CGContextSetAllowsFontSubpixelPositioning(context, true);
    CGContextSetShouldSubpixelPositionFonts(context, true);
    // Flip locally around the top-left of textRect so CoreText draws Y-up starting at textRect.origin.
    CGContextTranslateCTM(context, CGRectGetMinX(textRect), CGRectGetMinY(textRect) + drawH);
    CGContextScaleCTM(context, 1.0, -1.0);
    SNPMarkupDrawCoreTextInRect(context, attributed, CGRectMake(0.0, 0.0, drawW, drawH));
    CGContextRestoreGState(context);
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
        CGSize measured = SNPMarkupMeasureTextSize(annotation.text,
                                                   annotation.fontFamily,
                                                   annotation.fontSize,
                                                   availW);
        CGFloat drawW = ceil(MAX(measured.width, MIN(availW, measured.width))) + 2.0;
        CGFloat drawH = ceil(measured.height) + 4.0;
        CGFloat topY = displayH - originY;
        CGFloat bottomY = topY - drawH;

        uint32_t rgb = annotation.rgb;
        CGFloat components[] = {
            ((rgb >> 16) & 255) / 255.0,
            ((rgb >> 8) & 255) / 255.0,
            (rgb & 255) / 255.0,
            1.0,
        };
        CGColorRef ink = CGColorCreate(sRGB, components);
        if (!ink) return NO;

        NSAttributedString *attributed = SNPMarkupCreateCoreTextAttributedString(annotation.text,
                                                                                 annotation.fontFamily,
                                                                                 annotation.fontSize,
                                                                                 ink);
        CGColorRelease(ink);

        CGContextSaveGState(context);
        CGContextClipToRect(context, CGRectMake(0.0, 0.0, imageSize.width, imageSize.height));
        CGContextScaleCTM(context, pixelsPerPoint, pixelsPerPoint);
        CGContextSetAllowsAntialiasing(context, true);
        CGContextSetShouldAntialias(context, true);
        CGContextSetAllowsFontSmoothing(context, false);
        CGContextSetShouldSmoothFonts(context, false);
        CGContextSetAllowsFontSubpixelPositioning(context, true);
        CGContextSetShouldSubpixelPositionFonts(context, true);
        SNPMarkupDrawCoreTextInRect(context, attributed, CGRectMake(originX, bottomY, drawW, drawH));
        CGContextRestoreGState(context);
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
    self.textContainer.lineFragmentPadding = 0.0;
    self.textContainer.widthTracksTextView = NO;
    self.textContainer.heightTracksTextView = NO;
    self.horizontallyResizable = NO;
    self.verticallyResizable = NO;
    self.focusRingType = NSFocusRingTypeNone;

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
    NSMutableParagraphStyle *para = [[NSMutableParagraphStyle alloc] init];
    para.alignment = NSTextAlignmentLeft;
    para.lineBreakMode = NSLineBreakByWordWrapping;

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
        [self.textStorage setAttributes:attrs range:fullRange];
        [self.textStorage endEditing];
    }
    self.needsDisplay = YES;
}

- (NSRect)focusOutlineRect {
    NSRect outline = self.bounds;
    NSTextStorage *storage = self.textStorage;
    if (storage.length == 0 || [storage.string hasSuffix:@"\n"]) return outline;

    NSLayoutManager *layout = self.layoutManager;
    NSTextContainer *container = self.textContainer;
    NSPoint containerOrigin = self.textContainerOrigin;
    NSRange glyphs = [layout glyphRangeForTextContainer:container];
    __block CGFloat inkTop = CGFLOAT_MAX;
    __block CGFloat inkBottom = -CGFLOAT_MAX;
    [layout enumerateLineFragmentsForGlyphRange:glyphs
                                     usingBlock:^(NSRect lineRect, NSRect usedRect,
                                                  NSTextContainer *lineContainer, NSRange lineGlyphs, BOOL *stop) {
        NSRange characters = [layout characterRangeForGlyphRange:lineGlyphs actualGlyphRange:NULL];
        if (characters.length == 0 || NSMaxRange(characters) > storage.length) return;

        NSAttributedString *text = [storage attributedSubstringFromRange:characters];
        CTLineRef line = CTLineCreateWithAttributedString((__bridge CFAttributedStringRef)text);
        if (!line) return;
        CGRect ink = CTLineGetImageBounds(line, NULL);
        CFRelease(line);
        if (CGRectIsEmpty(ink)) return;

        CGFloat baseline = containerOrigin.y + NSMinY(lineRect) + [layout locationForGlyphAtIndex:lineGlyphs.location].y;
        inkTop = MIN(inkTop, baseline - CGRectGetMaxY(ink));
        inkBottom = MAX(inkBottom, baseline - CGRectGetMinY(ink));
    }];
    inkTop = MAX(inkTop, NSMinY(outline));
    inkBottom = MIN(inkBottom, NSMaxY(outline));
    if (inkTop < inkBottom) {
        // Keep the native caret and text positions stable while centering the frame on the visible letters.
        outline.origin.y += (inkTop + inkBottom) * 0.5 - NSMidY(outline);
    }
    return outline;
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
