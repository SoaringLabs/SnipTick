#pragma once

// Shared by AppKit and MyGo. Times are milliseconds, distances are points.
#define SNPPanelOpenMS 320
#define SNPPanelCloseMS 170
#define SNPPanelK 380
#define SNPPanelDamping 22
#define SNPPanelScale 0.93
#define SNPPanelTravel 7
#define SNPPanelExitScale 0.95
#define SNPPanelExitTravel 5
#define SNPReducedMS 120
#define SNPCopyMS 340
#define SNPCopyK 380
#define SNPCopyDamping 19
#define SNPCopyScale 0.68
#define SNPPressMS 100
#define SNPReleaseMS 320
#define SNPReleaseK 420
#define SNPReleaseDamping 20
#define SNPPressScale 0.895
#define SNPToolbarExitMS 195
#define SNPToolbarExitTravel 7
#define SNPToolbarExitScale 0.94
#define SNPToastHoldMS 1480

#ifdef __OBJC__
#import <AppKit/AppKit.h>
#import <QuartzCore/QuartzCore.h>

// Keep the product's spring presets here. Callers only supply the anchor direction.
typedef struct {
    double milliseconds, stiffness, damping;
    CGFloat scale;
} SNPMotionSpring;

static const SNPMotionSpring SNPToolbarEnter = {400, 360, 21.5, 0.925};
static const SNPMotionSpring SNPSelectionEnter = {340, 370, 24, 0.96};
static const SNPMotionSpring SNPPanelEnter = {SNPPanelOpenMS, SNPPanelK, SNPPanelDamping, SNPPanelScale};
static const SNPMotionSpring SNPToolSelect = {290, 400, 22, 0.86};
static const SNPMotionSpring SNPButtonRelease = {SNPReleaseMS, SNPReleaseK, SNPReleaseDamping, SNPPressScale};
static const SNPMotionSpring SNPToastEnter = {340, 370, 21, 0.90};
static const SNPMotionSpring SNPCopyConfirm = {SNPCopyMS, SNPCopyK, SNPCopyDamping, SNPCopyScale};

static inline BOOL SNPReducedMotion(void) {
    return NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion;
}

// Match dsPopoverTransition. Reduced motion keeps only the short linear fade.
static inline void SNPConfigurePanelFade(NSAnimationContext *context, BOOL opening, BOOL reduced) {
    context.duration = (reduced ? SNPReducedMS : (opening ? SNPPanelOpenMS : SNPPanelCloseMS)) / 1000.0;
    context.timingFunction = reduced ? [CAMediaTimingFunction functionWithName:kCAMediaTimingFunctionLinear]
        : opening ? [CAMediaTimingFunction functionWithControlPoints:0.2 :0.85 :0.3 :1]
                  : [CAMediaTimingFunction functionWithControlPoints:0.4 :0 :0.85 :0.6];
}

// Animate the presentation only. AppKit keeps final layout, focus and hit targets.
static inline CATransform3D SNPTransform(CALayer *layer, CGFloat scale, CGPoint offset) {
    CGPoint anchor = layer.anchorPoint;
    CGFloat dx = (0.5 - anchor.x) * layer.bounds.size.width;
    CGFloat dy = (0.5 - anchor.y) * layer.bounds.size.height;
    CATransform3D t = CATransform3DMakeScale(scale, scale, 1);
    t.m41 = offset.x + dx * (1 - scale);
    t.m42 = offset.y + dy * (1 - scale);
    return t;
}

static inline CAAnimation *SNPSpring(CATransform3D from, SNPMotionSpring spring) {
    // Sample the same unit-mass response as MyGo, with a fixed end time.
    CAKeyframeAnimation *a = [CAKeyframeAnimation animationWithKeyPath:@"transform"];
    NSMutableArray *values = [NSMutableArray array];
    double decay = spring.damping / 2, w = sqrt(spring.stiffness - decay * decay);
    const int steps = 48;
    a.duration = spring.milliseconds / 1000;
    for (int i = 0; i <= steps; i++) {
        double t = a.duration * i / steps;
        double remaining = i == steps ? 0 : exp(-decay*t) * (cos(w*t) + decay/w*sin(w*t));
        CATransform3D tr = CATransform3DMakeScale(1 + (from.m11 - 1)*remaining, 1 + (from.m22 - 1)*remaining, 1);
        tr.m41 = from.m41 * remaining;
        tr.m42 = from.m42 * remaining;
        [values addObject:[NSValue valueWithCATransform3D:tr]];
    }
    a.values = values;
    return a;
}

static inline CABasicAnimation *SNPFade(BOOL entering, double ms) {
    CABasicAnimation *a = [CABasicAnimation animationWithKeyPath:@"opacity"];
    a.fromValue = @(entering ? 0 : 1);
    a.toValue = @(entering ? 1 : 0);
    a.duration = ms / 1000;
    return a;
}

// A snapshot can take over an in-flight animation from a different layer.
static inline void SNPAppearFrom(CALayer *layer, NSString *key, CGPoint offset, SNPMotionSpring spring, CALayer *from) {
    if (!layer) return;
    BOOL reduced = SNPReducedMotion();
    CABasicAnimation *fade = SNPFade(YES, reduced ? SNPReducedMS : spring.milliseconds / 4.5);
    if (from) fade.fromValue = @(from.opacity);
    if (reduced) {
        [layer addAnimation:fade forKey:key];
        return;
    }
    CATransform3D start = from ? from.transform : SNPTransform(layer, spring.scale, offset);
    CAAnimationGroup *group = [CAAnimationGroup animation];
    group.duration = spring.milliseconds / 1000;
    group.animations = @[fade, SNPSpring(start, spring)];
    [layer addAnimation:group forKey:key];
}

static inline void SNPAppear(CALayer *layer, NSString *key, CGPoint offset, SNPMotionSpring spring) {
    SNPAppearFrom(layer, key, offset, spring, nil);
}

static inline void SNPDisappearFrom(CALayer *layer, NSString *key, CGPoint offset, CGFloat scale, double ms, CALayer *from) {
    BOOL reduced = SNPReducedMotion();
    CABasicAnimation *fade = SNPFade(NO, reduced ? SNPReducedMS : ms);
    if (from) fade.fromValue = @(from.opacity);
    if (reduced) {
        [layer addAnimation:fade forKey:key];
        return;
    }
    CAAnimationGroup *group = [CAAnimationGroup animation];
    group.duration = ms / 1000;
    CABasicAnimation *move = [CABasicAnimation animationWithKeyPath:@"transform"];
    move.fromValue = [NSValue valueWithCATransform3D:from ? from.transform : CATransform3DIdentity];
    move.toValue = [NSValue valueWithCATransform3D:SNPTransform(layer, scale, offset)];
    move.duration = group.duration;
    group.animations = @[fade, move];
    group.timingFunction = [CAMediaTimingFunction functionWithControlPoints:0.4 :0 :0.85 :0.6];
    [layer addAnimation:group forKey:key];
}

static inline void SNPDisappear(CALayer *layer, NSString *key, CGPoint offset, CGFloat scale, double ms) {
    SNPDisappearFrom(layer, key, offset, scale, ms, layer.presentationLayer);
}
#endif
