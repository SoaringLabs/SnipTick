#import "scroll_capture.h"

// Each band is independent so a blinking caret or a hover change in one column
// needn't spoil the entire row. Ignore the edges, including transient scrollbars.
enum { BandCount = 12, SamplesPerBand = 8 };
typedef struct {
    uint32_t band[BandCount];
    uint32_t raw;
    unsigned detailMask;
} RowSignature;

static void SampleRows(RowSignature *rows, const uint8_t *pixels, size_t w, size_t h, size_t stride) {
    bool hasDetail = false;
    for (size_t y = 0; y < h; y++) {
        rows[y].detailMask = 0;
        uint32_t raw = 2166136261u;
        for (int b = 0; b < BandCount; b++) {
            uint32_t hash = 2166136261u;
            bool detail = false;
            int previous = 0;
            for (int i = 0; i < SamplesPerBand; i++) {
                size_t x = (4 + SamplesPerBand * b + i) * w / (8 + BandCount * SamplesPerBand);
                const uint8_t *p = pixels + stride * y + 4 * x;
                // A smooth animated gradient can vote for a plausible but unrelated
                // displacement. Anchor the feed on local contrast, such as glyph edges.
                int luma = (p[0] + 2*p[1] + p[2]) / 4;
                if (i && abs(luma - previous) >= 24) detail = true;
                previous = luma;
                hash = (hash ^ (p[0] | p[1] << 8 | p[2] << 16)) * 16777619u;
            }
            raw = (raw ^ hash) * 16777619u;
            rows[y].band[b] = hash;
            if (detail) rows[y].detailMask |= 1u << b;
            hasDetail |= detail;
        }
        rows[y].raw = raw;
    }
    // Low-contrast documents may have no horizontal edges at all.
    if (!hasDetail) return;
    for (size_t y = 0; y < h; y++) {
        for (int b = 0; b < BandCount; b++) {
            if (!(rows[y].detailMask & (1u << b))) rows[y].band[b] = 0;
        }
    }
}

// Verify the candidate across the overlap, not just its middle (which may
// contain a playing video). Only bands that actually moved can confirm it.
// Prefer a seam near the center, but avoid cutting through a changing card.
static bool FindSeam(const RowSignature *last, const RowSignature *next,
                     int overlap, int offset, int *seam) {
    enum { Sections = 12 };
    int good[Sections] = {0}, bad[Sections] = {0};
    unsigned columns = 0;
    for (int y = 0; y < overlap; y++) {
        int section = y * Sections / overlap;
        for (int b = 0; b < BandCount; b++) {
            uint32_t value = next[y].band[b];
            if (value == last[y].band[b]) continue;
            if (value == last[y + offset].band[b]) {
                good[section]++;
                columns |= 1u << b;
            } else {
                bad[section]++;
            }
        }
    }

    int supported = 0, matches = 0, misses = 0, bestDistance = overlap;
    for (int i = 0; i < Sections; i++) {
        matches += good[i];
        misses += bad[i];
        if (good[i] < 2 || good[i] < 2 * bad[i]) continue;
        supported++;
        // Stay away from sticky headers and footers at the overlap edges.
        if (i == 0 || i == Sections - 1) continue;
        int candidate = (2 * i + 1) * overlap / (2 * Sections);
        int distance = abs(candidate - overlap / 2);
        if (distance < bestDistance) {
            bestDistance = distance;
            *seam = candidate;
        }
    }
    if (supported < 3 || bestDistance == overlap || __builtin_popcount(columns) < 2 ||
        matches < MAX(6, overlap / 8) || matches * 2 < misses) return false;

    // Keep an animated card in one piece when possible. Even smooth colors
    // omitted from voting must agree across the actual cut.
    int run = 0;
    bestDistance = overlap;
    for (int y = overlap / 8; y < overlap - overlap / 8; y++) {
        run = next[y].raw == last[y + offset].raw ? run + 1 : 0;
        if (run < 6) continue;
        int candidate = y - 2;
        int distance = abs(candidate - overlap / 2);
        if (distance < bestDistance) {
            *seam = candidate;
            bestDistance = distance;
        }
    }
    return true;
}

// Repeated cards can vote for a reverse scroll even after a forward jump
// with no overlap. Check the moving detail, excluding blank bands and the
// edges where sticky bars can obscure an otherwise valid reverse match.
static bool MatchesReverseScroll(const RowSignature *last, const RowSignature *next,
                                 int h, int distance) {
    int overlap = h - distance;
    int matches = 0, misses = 0;
    for (int y = overlap / 8; y < overlap - overlap / 8; y++) {
        for (int b = 0; b < BandCount; b++) {
            uint32_t value = last[y].band[b];
            if (!value || value == next[y].band[b]) continue;
            if (value == next[y + distance].band[b]) matches++;
            else misses++;
        }
    }
    return matches >= MAX(5, overlap / 32) && matches > misses;
}

static int ScrollOffset(const RowSignature *last, const RowSignature *next, int h, int *seam) {
    int changes = 0, changedBands = 0;
    unsigned moving = 0;
    for (int y = 0; y < h; y++) {
        int n = 0;
        for (int b = 0; b < BandCount; b++) {
            if (last[y].band[b] == next[y].band[b]) continue;
            n++;
            moving |= 1u << b;
        }
        if (n) changes++;
        changedBands += n;
    }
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
    // Look for unchanged landmarks in the same columns as a playing clip.
    // Ignore edge chrome and fixed sidebars when deciding the feed is still.
    unsigned stationary[2] = {0};
    for (int b = 0; b < BandCount; b++) {
        memset(index, 0, slots * sizeof(int));
        for (int y = 0; y < h; y++) {
            uint32_t hash = last[y].band[b];
            if (!hash) continue;
            int slot = (hash ^ (hash >> 16)) & (slots - 1);
            index[slot] = index[slot] ? -1 : y+1;
        }
        for (int y = 0; y < h; y++) {
            uint32_t hash = next[y].band[b];
            if (!hash) continue;
            int slot = (hash ^ (hash >> 16)) & (slots - 1);
            int from = index[slot] - 1;
            if (from < 0 || hash != last[from].band[b]) continue;
            if (from != y) {
                votes[h+from-y]++;
            } else if (y >= h/6 && y < h/3) {
                stationary[0] |= 1u << b;
            } else if (y >= 2*h/3 && y < 5*h/6) {
                stationary[1] |= 1u << b;
            }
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
    // Thin moving edges (e.g. the two sides of an animated card) can span
    // many rows while leaving the surrounding post completely unchanged.
    if (!best && changes < h/2 && changedBands <= h * BandCount / 16 &&
        __builtin_popcount(stationary[0] | stationary[1]) >= 2) return 0;
    unsigned stable = stationary[0] & stationary[1] & moving;
    if (changes < 2*h/3 && __builtin_popcount(stable) >= 2 &&
        __builtin_popcount(stable) * 2 >= __builtin_popcount(moving)) return 0;
    if (best < MAX(5, changes/32) || second * 2 >= best) return -1;
    if (offset > 2*h/3) return -1;

    // A panning video can cover either or both stationary landmark windows.
    // Look for detail that stayed put in the moving columns. Ignore edge
    // chrome and repeated rows that also agree with the proposed scroll.
    int fixed = 0;
    for (int b = 0; b < BandCount; b++) {
        if (!(moving & (1u << b))) continue;
        int fixedRows = 0;
        for (int y = h/12; y < h-h/12; y++) {
            if (!(next[y].detailMask & (1u << b))) continue;
            uint32_t hash = next[y].band[b];
            if (hash != last[y].band[b]) continue;
            if (y + offset >= 0 && y + offset < h && hash == last[y + offset].band[b]) continue;
            if (++fixedRows >= MAX(4, h/32)) {
                fixed++;
                break;
            }
        }
    }
    if (fixed >= 2 && fixed * 2 > __builtin_popcount(moving)) return 0;
    if (offset < 0) return MatchesReverseScroll(last, next, h, -offset) ? 0 : -1;
    return FindSeam(last, next, h - offset, offset, seam) ? offset : -1;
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
    int seam = 0;
    int delta = _height ? ScrollOffset(_previous.bytes, _current.bytes, (int)h, &seam) : (int)h;
    if (delta == 0) return SNPScrollStill;
    if (delta < 0) return SNPScrollLost;
    size_t newHeight = _height + delta;
    if (newHeight > self.maximumHeight) return SNPScrollLimit;

    // Replace the tail at the verified seam. This keeps the first
    // header and the latest footer, without duplicating either at every join.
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
