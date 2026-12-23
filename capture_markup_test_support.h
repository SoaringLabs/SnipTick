// Included by native_darwin.m only in test builds to exercise private compositing paths.
#pragma once

static int SNPWriteTestErr(char *errBuf, size_t errBufSize, NSString *msg) {
    if (errBuf && errBufSize > 0) {
        snprintf(errBuf, errBufSize, "%s", msg.UTF8String ?: "test failure");
    }
    return 1;
}

static NSData *SNPCopyPackedImageBytes(CGImageRef img) {
    if (!img) return nil;
    size_t w = CGImageGetWidth(img);
    size_t h = CGImageGetHeight(img);
    size_t bpp = CGImageGetBitsPerPixel(img);
    size_t srcBpr = CGImageGetBytesPerRow(img);
    if (w == 0 || h == 0 || bpp == 0 || (bpp % 8) != 0) return nil;
    size_t rowBytes = w * (bpp / 8);
    if (srcBpr < rowBytes) return nil;
    CFDataRef raw = CGDataProviderCopyData(CGImageGetDataProvider(img));
    if (!raw) return nil;
    size_t minLen = (h - 1) * srcBpr + rowBytes;
    if (CFDataGetLength(raw) < (CFIndex)minLen) {
        CFRelease(raw);
        return nil;
    }
    NSMutableData *packed = [NSMutableData dataWithLength:h * rowBytes];
    const uint8_t *src = CFDataGetBytePtr(raw);
    uint8_t *dst = packed.mutableBytes;
    for (size_t y = 0; y < h; y++) {
        memcpy(dst + y * rowBytes, src + y * srcBpr, rowBytes);
    }
    CFRelease(raw);
    return packed;
}

static NSString *SNPVerifyCompositeCOWCase(NSString *label,
                                           CGImageRef original,
                                           NSArray<SNPMarkupOutline *> *outlines,
                                           NSArray<SNPRedactionMark *> *redactions,
                                           NSArray<SNPMarkupTextAnnotation *> *texts,
                                           CGFloat imageShortSide,
                                           BOOL expectCOW,
                                           BOOL expectOpaque,
                                           CFStringRef expectColorSpaceName) {
    NSData *srcBefore = SNPCopyPackedImageBytes(original);
    if (!srcBefore) return [NSString stringWithFormat:@"%@: failed to snapshot original pixels", label];

    BOOL usedCOW = NO;
    CGImageRef cowImg = CopyImageWithMarkupAndRedactionsImpl(original, outlines, redactions, texts,
                                                             imageShortSide, NO, &usedCOW);
    if (!cowImg) return [NSString stringWithFormat:@"%@: CopyImageWithMarkupAndRedactionsImpl(COW) returned NULL", label];
    if (usedCOW != expectCOW) {
        CGImageRelease(cowImg);
        return [NSString stringWithFormat:@"%@: usedCOW=%d want %d", label, usedCOW, expectCOW];
    }

    NSData *srcAfter = SNPCopyPackedImageBytes(original);
    if (![srcBefore isEqualToData:srcAfter]) {
        CGImageRelease(cowImg);
        return [NSString stringWithFormat:@"%@: source image pixels were mutated during compositing", label];
    }

    BOOL usedRef = NO;
    CGImageRef refImg = CopyImageWithMarkupAndRedactionsImpl(original, outlines, redactions, texts,
                                                             imageShortSide, YES, &usedRef);
    if (!refImg || usedRef) {
        CGImageRelease(cowImg);
        if (refImg) CGImageRelease(refImg);
        return [NSString stringWithFormat:@"%@: reference draw-base composition failed (usedRef=%d)", label, usedRef];
    }

    if (CGImageGetWidth(cowImg) != CGImageGetWidth(refImg) ||
        CGImageGetHeight(cowImg) != CGImageGetHeight(refImg) ||
        CGImageGetBitsPerComponent(cowImg) != CGImageGetBitsPerComponent(refImg)) {
        CGImageRelease(cowImg);
        CGImageRelease(refImg);
        return [NSString stringWithFormat:@"%@: image geometry/depth mismatch between COW and reference", label];
    }

    if (expectColorSpaceName) {
        CGColorSpaceRef cs = CGImageGetColorSpace(cowImg);
        CFStringRef csName = cs ? CGColorSpaceGetName(cs) : NULL;
        if (!csName || !CFEqual(csName, expectColorSpaceName)) {
            CGImageRelease(cowImg);
            CGImageRelease(refImg);
            return [NSString stringWithFormat:@"%@: color space mismatch (got %@, want %@)",
                    label, (__bridge NSString *)csName, (__bridge NSString *)expectColorSpaceName];
        }
    }

    if (expectOpaque) {
        CGImageAlphaInfo alpha = CGImageGetAlphaInfo(cowImg);
        if (alpha != kCGImageAlphaNone && alpha != kCGImageAlphaNoneSkipFirst && alpha != kCGImageAlphaNoneSkipLast) {
            CGImageRelease(cowImg);
            CGImageRelease(refImg);
            return [NSString stringWithFormat:@"%@: expected opaque alpha info, got %d", label, (int)alpha];
        }
    }

    NSData *cowPixels = SNPCopyPackedImageBytes(cowImg);
    NSData *refPixels = SNPCopyPackedImageBytes(refImg);
    NSData *cowPNG = PNGData(cowImg);
    NSData *refPNG = PNGData(refImg);
    size_t w = CGImageGetWidth(cowImg);
    size_t h = CGImageGetHeight(cowImg);
    CGImageRelease(cowImg);
    CGImageRelease(refImg);

    if (!cowPixels || ![cowPixels isEqualToData:refPixels]) {
        return [NSString stringWithFormat:@"%@: packed pixel bytes differ between COW and reference", label];
    }
    if (!cowPNG.length || ![cowPNG isEqualToData:refPNG]) {
        return [NSString stringWithFormat:@"%@: encoded PNG bytes differ between COW (%lu) and reference (%lu)",
                label, (unsigned long)cowPNG.length, (unsigned long)refPNG.length];
    }
    if (!SNPVerifyImageIODecodesPNG(cowPNG.bytes, cowPNG.length, (int)w, (int)h)) {
        return [NSString stringWithFormat:@"%@: ImageIO failed to decode composed PNG", label];
    }
    return nil;
}

static CGImageRef CreateTestCGImage(int kind, size_t w, size_t h);

int SNPTestMarkupCompositionCOW(char *errBuf, size_t errBufSize) {
    @autoreleasepool {
        CGColorSpaceRef sRGB = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
        CGColorSpaceRef p3 = CGColorSpaceCreateWithName(kCGColorSpaceDisplayP3);
        if (!sRGB || !p3) {
            if (sRGB) CGColorSpaceRelease(sRGB);
            if (p3) CGColorSpaceRelease(p3);
            return SNPWriteTestErr(errBuf, errBufSize, @"failed to create test color spaces");
        }

        // Mixed outlines (rectangle, ellipse, arrow, pen), text, and solid + mosaic redactions overlapping them.
        NSArray<SNPMarkupOutline *> *outlines = @[
            [[SNPMarkupOutline alloc] initWithBounds:CGRectMake(0.10, 0.12, 0.45, 0.40) strokeWidth:3.0 rgb:0xEB3741 shape:SNPMarkupShapeRectangle],
            [[SNPMarkupOutline alloc] initWithBounds:CGRectMake(0.35, 0.30, 0.40, 0.38) strokeWidth:4.0 rgb:0x28A662 shape:SNPMarkupShapeEllipse],
            [[SNPMarkupPath alloc] initWithPoints:@[[NSValue valueWithPoint:NSMakePoint(0.15, 0.78)],
                                                    [NSValue valueWithPoint:NSMakePoint(0.82, 0.72)]]
                                            width:3.0 rgb:0x2488E8 shape:SNPMarkupShapeArrow],
            [[SNPMarkupPath alloc] initWithPoints:@[[NSValue valueWithPoint:NSMakePoint(0.60, 0.15)],
                                                    [NSValue valueWithPoint:NSMakePoint(0.72, 0.22)],
                                                    [NSValue valueWithPoint:NSMakePoint(0.85, 0.18)]]
                                            width:2.5 rgb:0xF4B52C shape:SNPMarkupShapePen],
        ];
        NSArray<SNPMarkupTextAnnotation *> *texts = @[
            [[SNPMarkupTextAnnotation alloc] initWithText:@"COW 合成 Test 42"
                                                   origin:CGPointMake(0.14, 0.18)
                                               fontFamily:@""
                                                 fontSize:18.0
                                                      rgb:0x20232A],
        ];
        NSArray<SNPRedactionMark *> *redactions = @[
            // Mosaic overlaps the rectangle + text so it proves mosaic samples untouched `original`.
            [[SNPRedactionMark alloc] initWithBounds:CGRectMake(0.12, 0.14, 0.30, 0.24)
                                               style:SNPRedactionStyleMosaic
                                              origin:SNPRedactionOriginManual],
            [[SNPRedactionMark alloc] initWithBounds:CGRectMake(0.55, 0.52, 0.28, 0.22)
                                               style:SNPRedactionStyleSolid
                                              origin:SNPRedactionOriginManual],
        ];

        // 1. Opaque 8-bit sRGB (> 256 KiB): COW hit + parity + immutability + RGB preservation.
        {
            CGImageRef img = CreateTestCGImage(0, 512, 320);
            NSString *err = SNPVerifyCompositeCOWCase(@"srgb_opaque_512x320", img, outlines, redactions, texts,
                                                      160.0, YES, YES, kCGColorSpaceSRGB);
            CGImageRelease(img);
            if (err) { CGColorSpaceRelease(sRGB); CGColorSpaceRelease(p3); return SNPWriteTestErr(errBuf, errBufSize, err); }
        }

        // 2. Wide-gamut Display P3 + premultiplied alpha (> 256 KiB): COW hit + alpha & P3 preservation.
        {
            CGImageRef img = CreateTestCGImage(1, 512, 320);
            NSString *err = SNPVerifyCompositeCOWCase(@"p3_premul_512x320", img, outlines, redactions, texts,
                                                      160.0, YES, NO, kCGColorSpaceDisplayP3);
            CGImageRelease(img);
            if (err) { CGColorSpaceRelease(sRGB); CGColorSpaceRelease(p3); return SNPWriteTestErr(errBuf, errBufSize, err); }
        }

        // 3. 64-byte stride-padded source with exact minimum length (no last-row trailing padding).
        {
            const size_t w = 503, h = 300;
            const size_t bpr = (w * 4 + 63) & ~(size_t)63; // 2048 vs packed 2016
            const size_t minLen = (h - 1) * bpr + w * 4;
            NSMutableData *buf = [NSMutableData dataWithLength:minLen];
            uint8_t *p = buf.mutableBytes;
            for (size_t y = 0; y < h; y++) {
                uint8_t *row = p + y * bpr;
                for (size_t x = 0; x < w; x++) {
                    row[x * 4 + 0] = (uint8_t)((x * 11 + y * 5) & 0xFF);
                    row[x * 4 + 1] = (uint8_t)((x * 7 + y * 13) & 0xFF);
                    row[x * 4 + 2] = (uint8_t)((x * 3 + y * 17) & 0xFF);
                    row[x * 4 + 3] = 255;
                }
            }
            CGDataProviderRef prov = CGDataProviderCreateWithCFData((__bridge CFDataRef)buf);
            CGImageRef img = CGImageCreate(w, h, 8, 32, bpr, sRGB,
                                           kCGImageAlphaNoneSkipFirst | kCGBitmapByteOrder32Little,
                                           prov, NULL, false, kCGRenderingIntentDefault);
            CGDataProviderRelease(prov);
            NSString *err = SNPVerifyCompositeCOWCase(@"padded_64b_stride_503x300", img, outlines, redactions, nil,
                                                      150.0, YES, YES, kCGColorSpaceSRGB);
            CGImageRelease(img);
            if (err) { CGColorSpaceRelease(sRGB); CGColorSpaceRelease(p3); return SNPWriteTestErr(errBuf, errBufSize, err); }
        }

        // 4. Big-endian 32-bit layouts supported by CGBitmapContext.
        {
            const struct {
                const char *name;
                CGBitmapInfo info;
                BOOL opaque;
            } layouts[] = {
                {"32big_noneskiplast", kCGImageAlphaNoneSkipLast | kCGBitmapByteOrder32Big, YES},
                {"32big_premullast", kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big, NO},
                {"32big_noneskipfirst", kCGImageAlphaNoneSkipFirst | kCGBitmapByteOrder32Big, YES},
                {"32big_premulfirst", kCGImageAlphaPremultipliedFirst | kCGBitmapByteOrder32Big, NO},
            };
            const size_t w = 512, h = 256, bpr = w * 4;
            for (size_t i = 0; i < sizeof(layouts) / sizeof(layouts[0]); i++) {
                CGContextRef ctx = CGBitmapContextCreate(NULL, w, h, 8, bpr, sRGB, layouts[i].info);
                if (!ctx) {
                    CGColorSpaceRelease(sRGB); CGColorSpaceRelease(p3);
                    return SNPWriteTestErr(errBuf, errBufSize,
                                           [NSString stringWithFormat:@"failed to create context for %s", layouts[i].name]);
                }
                uint8_t *px = CGBitmapContextGetData(ctx);
                for (size_t y = 0; y < h; y++) {
                    for (size_t x = 0; x < w; x++) {
                        size_t off = y * bpr + x * 4;
                        px[off + 0] = (uint8_t)((x + y) & 0x7F);
                        px[off + 1] = (uint8_t)((x * 3) & 0x7F);
                        px[off + 2] = (uint8_t)((y * 5) & 0x7F);
                        px[off + 3] = 200;
                    }
                }
                CGImageRef img = CGBitmapContextCreateImage(ctx);
                CGContextRelease(ctx);
                NSString *err = SNPVerifyCompositeCOWCase([NSString stringWithUTF8String:layouts[i].name],
                                                          img, outlines, redactions, nil, 128.0, YES,
                                                          layouts[i].opaque, kCGColorSpaceSRGB);
                CGImageRelease(img);
                if (err) { CGColorSpaceRelease(sRGB); CGColorSpaceRelease(p3); return SNPWriteTestErr(errBuf, errBufSize, err); }
            }
        }

        // 5. 16-bit RGBA & 16-bit opaque RGB (> 256 KiB): COW hit + 16-bit precision preserved.
        {
            const struct {
                const char *name;
                CGBitmapInfo info;
                BOOL opaque;
            } deepLayouts[] = {
                {"16host_premullast", kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder16Host, NO},
                {"16host_noneskiplast", kCGImageAlphaNoneSkipLast | kCGBitmapByteOrder16Host, YES},
            };
            const size_t w = 320, h = 240, bpr = w * 8;
            for (size_t i = 0; i < sizeof(deepLayouts) / sizeof(deepLayouts[0]); i++) {
                CGContextRef ctx = CGBitmapContextCreate(NULL, w, h, 16, bpr, sRGB, deepLayouts[i].info);
                if (!ctx) {
                    CGColorSpaceRelease(sRGB); CGColorSpaceRelease(p3);
                    return SNPWriteTestErr(errBuf, errBufSize,
                                           [NSString stringWithFormat:@"failed to create 16-bit context for %s", deepLayouts[i].name]);
                }
                uint16_t *px = (uint16_t *)CGBitmapContextGetData(ctx);
                for (size_t y = 0; y < h; y++) {
                    for (size_t x = 0; x < w; x++) {
                        size_t off = (y * w + x) * 4;
                        px[off + 0] = (uint16_t)((x * 197 + 0x1234) & 0xFFFF);
                        px[off + 1] = (uint16_t)((y * 251 + 0x5678) & 0xFFFF);
                        px[off + 2] = (uint16_t)(((x + y) * 131 + 0x9ABC) & 0xFFFF);
                        px[off + 3] = 0xFFFF;
                    }
                }
                CGImageRef img = CGBitmapContextCreateImage(ctx);
                CGContextRelease(ctx);
                NSString *err = SNPVerifyCompositeCOWCase([NSString stringWithUTF8String:deepLayouts[i].name],
                                                          img, outlines, redactions, nil, 120.0, YES,
                                                          deepLayouts[i].opaque, kCGColorSpaceSRGB);
                CGImageRelease(img);
                if (err) { CGColorSpaceRelease(sRGB); CGColorSpaceRelease(p3); return SNPWriteTestErr(errBuf, errBufSize, err); }
            }
        }

        // 6. Cropped sub-images: full-width horizontal crop (COW) vs wide-stride interior crop (fallback).
        {
            CGImageRef parent = CreateTestCGImage(1, 800, 400);
            CGImageRef fullWidthCrop = CGImageCreateWithImageInRect(parent, CGRectMake(0, 80, 800, 240));
            NSString *err = SNPVerifyCompositeCOWCase(@"crop_full_width_800x240", fullWidthCrop, outlines, redactions, nil,
                                                      120.0, YES, NO, kCGColorSpaceDisplayP3);
            CGImageRelease(fullWidthCrop);
            if (!err) {
                CGImageRef innerCrop = CGImageCreateWithImageInRect(parent, CGRectMake(40, 60, 300, 220));
                err = SNPVerifyCompositeCOWCase(@"crop_interior_300x220", innerCrop, outlines, redactions, nil,
                                                110.0, NO, NO, kCGColorSpaceDisplayP3);
                CGImageRelease(innerCrop);
            }
            CGImageRelease(parent);
            if (err) { CGColorSpaceRelease(sRGB); CGColorSpaceRelease(p3); return SNPWriteTestErr(errBuf, errBufSize, err); }
        }

        // 7. Non-COW fallbacks: straight alpha, grayscale, and small image (< 256 KiB).
        {
            const size_t w = 512, h = 256, bpr = w * 4;
            NSMutableData *straight = [NSMutableData dataWithLength:bpr * h];
            uint8_t *p = straight.mutableBytes;
            for (size_t i = 0; i < bpr * h; i += 4) {
                p[i + 0] = 60; p[i + 1] = 120; p[i + 2] = 200; p[i + 3] = 128;
            }
            CGDataProviderRef prov = CGDataProviderCreateWithCFData((__bridge CFDataRef)straight);
            CGImageRef straightImg = CGImageCreate(w, h, 8, 32, bpr, sRGB,
                                                   kCGImageAlphaFirst | kCGBitmapByteOrder32Little,
                                                   prov, NULL, false, kCGRenderingIntentDefault);
            CGDataProviderRelease(prov);
            NSString *err = SNPVerifyCompositeCOWCase(@"fallback_straight_alpha", straightImg, outlines, redactions, nil,
                                                      128.0, NO, NO, kCGColorSpaceSRGB);
            CGImageRelease(straightImg);
            if (err) { CGColorSpaceRelease(sRGB); CGColorSpaceRelease(p3); return SNPWriteTestErr(errBuf, errBufSize, err); }

            CGImageRef grayImg = CreateTestCGImage(3, 512, 256);
            err = SNPVerifyCompositeCOWCase(@"fallback_grayscale", grayImg, outlines, redactions, nil,
                                            128.0, NO, YES, kCGColorSpaceSRGB);
            CGImageRelease(grayImg);
            if (err) { CGColorSpaceRelease(sRGB); CGColorSpaceRelease(p3); return SNPWriteTestErr(errBuf, errBufSize, err); }

            CGImageRef smallImg = CreateTestCGImage(0, 128, 96);
            err = SNPVerifyCompositeCOWCase(@"fallback_small_128x96", smallImg, outlines, redactions, nil,
                                            48.0, NO, YES, kCGColorSpaceSRGB);
            CGImageRelease(smallImg);
            if (err) { CGColorSpaceRelease(sRGB); CGColorSpaceRelease(p3); return SNPWriteTestErr(errBuf, errBufSize, err); }
        }

        // 8. Pre-flight failure semantics: invalid inputs return NULL without touching source.
        {
            CGImageRef img = CreateTestCGImage(0, 512, 320);
            if (CopyImageWithMarkupAndRedactions(NULL, outlines, nil, nil, 160.0) != NULL) {
                CGImageRelease(img); CGColorSpaceRelease(sRGB); CGColorSpaceRelease(p3);
                return SNPWriteTestErr(errBuf, errBufSize, @"accepted NULL original image");
            }
            if (CopyImageWithMarkupAndRedactions(img, outlines, nil, nil, 0.0) != NULL ||
                CopyImageWithMarkupAndRedactions(img, outlines, nil, nil, -10.0) != NULL ||
                CopyImageWithMarkupAndRedactions(img, outlines, nil, nil, NAN) != NULL) {
                CGImageRelease(img); CGColorSpaceRelease(sRGB); CGColorSpaceRelease(p3);
                return SNPWriteTestErr(errBuf, errBufSize, @"accepted invalid imageShortSide");
            }
            SNPMarkupOutline *badOutline = [[SNPMarkupOutline alloc] initWithBounds:CGRectMake(0.1, 0.1, 0.3, 0.3)
                                                                        strokeWidth:0.0 rgb:0xEB3741 shape:SNPMarkupShapeRectangle];
            if (CopyImageWithMarkupAndRedactions(img, @[badOutline], nil, nil, 160.0) != NULL) {
                CGImageRelease(img); CGColorSpaceRelease(sRGB); CGColorSpaceRelease(p3);
                return SNPWriteTestErr(errBuf, errBufSize, @"accepted zero strokeWidth outline");
            }
            SNPMarkupTextAnnotation *badText = [[SNPMarkupTextAnnotation alloc] initWithText:@"x"
                                                                                      origin:CGPointMake(1.2, 0.2)
                                                                                  fontFamily:@""
                                                                                    fontSize:16.0
                                                                                         rgb:0x20232A];
            if (CopyImageWithMarkupAndRedactions(img, nil, nil, @[badText], 160.0) != NULL) {
                CGImageRelease(img); CGColorSpaceRelease(sRGB); CGColorSpaceRelease(p3);
                return SNPWriteTestErr(errBuf, errBufSize, @"accepted out-of-bounds text annotation");
            }
            SNPRedactionMark *badRedaction = [[SNPRedactionMark alloc] initWithBounds:CGRectMake(0.5, 0.5, 0.6, 0.2)
                                                                                style:SNPRedactionStyleSolid
                                                                               origin:SNPRedactionOriginManual];
            if (CopyImageWithMarkupAndRedactions(img, nil, @[badRedaction], nil, 160.0) != NULL) {
                CGImageRelease(img); CGColorSpaceRelease(sRGB); CGColorSpaceRelease(p3);
                return SNPWriteTestErr(errBuf, errBufSize, @"accepted out-of-bounds redaction mark");
            }
            CGImageRelease(img);
        }

        CGColorSpaceRelease(sRGB);
        CGColorSpaceRelease(p3);
        return 0;
    }
}
