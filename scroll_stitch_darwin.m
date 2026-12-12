#import "scroll_capture.h"

// Each band is independent so a blinking caret or a hover change in one column
// needn't spoil the entire row. Ignore the edges, including transient scrollbars.
typedef struct { uint32_t band[3]; } RowSignature;

static void SampleRows(RowSignature *rows, const uint8_t *pixels, size_t w, size_t h, size_t stride) {
    for (size_t y = 0; y < h; y++) {
        for (int b = 0; b < 3; b++) {
            uint32_t hash = 2166136261u;
            for (int i = 0; i < 32; i++) {
                size_t x = (4 + 32 * b + i) * w / 104;
                const uint8_t *p = pixels + stride * y + 4 * x;
                hash = (hash ^ (p[0] | p[1] << 8 | p[2] << 16)) * 16777619u;
            }
            rows[y].band[b] = hash;
        }
    }
}

// Count exact matches in portions that actually changed. Stationary chrome and
// blank rows must not vote for an offset just because they're present everywhere.
static int ScrollOffset(const RowSignature *last, const RowSignature *next, int h) {
    int changes = 0, changedBands = 0;
    for (int y = 0; y < h; y++) {
        int n = 0;
        for (int b = 0; b < 3; b++) n += last[y].band[b] != next[y].band[b];
        if (n) changes++;
        changedBands += n;
    }
    // A caret, a hover highlight or another small animation should neither
    // grow the image nor ask the user to scroll back on an otherwise still page.
    if (changedBands <= MAX(9, h/6)) return 0;

    // Index distinctive rows only. Repeated whitespace, rules and identical
    // list items are poor anchors. Discard hash collisions conservatively.
    int slots = 1;
    while (slots < h * 4) slots *= 2;
    int *index = calloc(slots, sizeof(int));
    int *votes = calloc(2*h+1, sizeof(int));
    if (!index || !votes) {
        free(index);
        free(votes);
        return -1;
    }
    for (int b = 0; b < 3; b++) {
        memset(index, 0, slots * sizeof(int));
        for (int y = 0; y < h; y++) {
            uint32_t hash = last[y].band[b];
            int slot = (hash ^ (hash >> 16)) & (slots - 1);
            index[slot] = index[slot] ? -1 : y+1;
        }
        for (int y = 0; y < h; y++) {
            uint32_t hash = next[y].band[b];
            int slot = (hash ^ (hash >> 16)) & (slots - 1);
            int from = index[slot] - 1;
            if (from >= 0 && from != y && hash == last[from].band[b]) votes[h+from-y]++;
        }
    }
    int best = 0, second = 0, offset = 0;
    for (int dy = -h+1; dy < h; dy++) {
        if (votes[h+dy] > best) {
            second = best;
            best = votes[h+dy];
            offset = dy;
        } else if (votes[h+dy] > second) {
            second = votes[h+dy];
        }
    }
    free(index);
    free(votes);
    if (best < MAX(5, changes/32) || second*2 >= best) return -1;
    if (offset < 0) return 0; // Returning to earlier content: keep prompting to scroll down.
    if (offset > 2*h/3) return -1;

    // Verify the full overlap around the seam. Matching a small moving element
    // inside a mostly different page isn't evidence the whole region scrolled.
    int overlap = h - offset, compared = 0, matched = 0;
    for (int y = overlap/4; y < overlap - overlap/4; y++) {
        for (int b = 0; b < 3; b++) {
            uint32_t value = next[y].band[b];
            if (value == last[y].band[b] && value == next[y+offset].band[b]) continue;
            compared++;
            if (value == last[y+offset].band[b]) matched++;
        }
    }
    return matched >= 4 && matched * 4 >= compared * 3 ? offset : -1;
}

@implementation SNPScrollStitcher {
    size_t _width, _frameHeight;
    NSMutableData *_pixels;
    NSMutableData *_previous, *_current;
}

- (SNPScrollResult)appendBGRA:(const uint8_t *)pixels width:(size_t)w
                       height:(size_t)h stride:(size_t)stride {
    // Bound raw storage to 128 MiB and stay within WebP's dimension limit.
    if (!pixels || w < 64 || h < 64 || w > 16383 || h > 16383 || stride < 4*w ||
        w*h > 32*1024*1024 || (_height && (w != _width || h != _frameHeight))) return SNPScrollError;
    if (!_height) {
        _width = w;
        _frameHeight = h;
        _pixels = [NSMutableData data];
        _current = [NSMutableData dataWithLength:h * sizeof(RowSignature)];
        _previous = [NSMutableData dataWithLength:_current.length];
    }
    SampleRows(_current.mutableBytes, pixels, w, h, stride);
    int delta = _height ? ScrollOffset(_previous.bytes, _current.bytes, (int)h) : (int)h;
    if (delta == 0) return SNPScrollStill;
    if (delta < 0) return SNPScrollLost;
    size_t newHeight = _height + delta;
    if (newHeight > self.maximumHeight) return SNPScrollLimit;

    // Replace the tail at the middle of the overlap. This keeps the first
    // header and the latest footer, without duplicating either at every join.
    size_t seam = (h - delta) / 2;
    _pixels.length = newHeight * w * 4;
    uint8_t *out = _pixels.mutableBytes;
    for (size_t y = seam; y < h; y++) {
        memcpy(out + (newHeight - h + y)*w*4, pixels + y*stride, w*4);
    }
    _height = newHeight;
    NSMutableData *old = _previous;
    _previous = _current;
    _current = old;
    return SNPScrollAdded;
}

- (size_t)maximumHeight {
    return _width ? MIN(16383, (32 * 1024 * 1024) / _width) : 0;
}

- (CGImageRef)copyPreviewWithWidth:(size_t)width maxHeight:(size_t)maxHeight {
    if (!_height || !width || !maxHeight) return NULL;
    width = MIN(width, _width);
    size_t height = MIN(maxHeight, MAX(1, lround((double)_height * width / _width)));
    size_t rows = MIN(_height, MAX(1, lround((double)height * _width / width)));
    // Borrow the backing rows only during this synchronous draw. Creating a
    // CFData snapshot of the full capture here would copy up to 128 MiB per frame.
    const uint8_t *base = (const uint8_t *)_pixels.bytes + (_height - rows) * _width * 4;
    CGDataProviderRef source = CGDataProviderCreateWithData(NULL, base, rows * _width * 4, NULL);
    CGColorSpaceRef rgb = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    CGBitmapInfo layout = kCGBitmapByteOrder32Little | kCGImageAlphaNoneSkipFirst;
    CGImageRef tail = CGImageCreate(_width, rows, 8, 32, _width*4, rgb, layout, source, NULL,
                                    true, kCGRenderingIntentDefault);
    CGContextRef thumb = CGBitmapContextCreate(NULL, width, height, 8, 0, rgb, layout);
    CGImageRef result = NULL;
    if (tail && thumb) {
        CGContextSetInterpolationQuality(thumb, kCGInterpolationLow);
        CGContextDrawImage(thumb, CGRectMake(0, 0, width, height), tail);
        result = CGBitmapContextCreateImage(thumb);
    }
    CGContextRelease(thumb);
    CGImageRelease(tail);
    CGColorSpaceRelease(rgb);
    CGDataProviderRelease(source);
    return result;
}

- (CGImageRef)takeImage {
    if (!_height) return NULL;
    CGColorSpaceRef space = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    CGDataProviderRef provider = CGDataProviderCreateWithCFData((__bridge CFDataRef)_pixels);
    CGImageRef image = CGImageCreate(_width, _height, 8, 32, _width*4, space,
        kCGBitmapByteOrder32Little | kCGImageAlphaNoneSkipFirst, provider, NULL, false, kCGRenderingIntentDefault);
    CGDataProviderRelease(provider);
    CGColorSpaceRelease(space);
    _pixels = nil;
    _height = 0;
    return image;
}
@end

#ifdef SNP_ENABLE_TEST_SUPPORT
int SNPTestScrollStitch(const uint8_t *frames, int count, int width, int height, int stride,
                        int *heights, uint8_t *output, int capacity) {
    @autoreleasepool {
        SNPScrollStitcher *stitcher = [SNPScrollStitcher new];
        SNPScrollResult result = SNPScrollError;
        for (int i = 0; i < count; i++) {
            result = [stitcher appendBGRA:frames + i*height*stride width:width height:height stride:stride];
            heights[i] = (int)stitcher.height;
        }
        CGImageRef image = [stitcher takeImage];
        if (image) {
            NSData *data = CFBridgingRelease(CGDataProviderCopyData(CGImageGetDataProvider(image)));
            CGImageRelease(image);
            if (data.length > capacity) return -1;
            memcpy(output, data.bytes, data.length);
        }
        return (int)result;
    }
}
#endif
