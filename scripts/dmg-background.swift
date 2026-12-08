import AppKit

let arguments = CommandLine.arguments
let destination = URL(fileURLWithPath: arguments[1])
let width = Int(arguments[2])!
let height = Int(arguments[3])!
let appX = CGFloat(Int(arguments[4])!)
let applicationsX = CGFloat(Int(arguments[5])!)
let iconY = CGFloat(Int(arguments[6])!)
let scale = Int(arguments[7])!

let w = CGFloat(width)
let h = CGFloat(height)

func srgb(_ hex: UInt32, alpha: CGFloat = 1.0) -> NSColor {
    NSColor(
        srgbRed: CGFloat((hex >> 16) & 0xFF) / 255.0,
        green: CGFloat((hex >> 8) & 0xFF) / 255.0,
        blue: CGFloat(hex & 0xFF) / 255.0,
        alpha: alpha
    )
}

func flipY(_ topY: CGFloat) -> CGFloat {
    h - topY
}

func drawCenteredText(_ value: String, top: CGFloat, font: NSFont, color: NSColor, kern: CGFloat) {
    let text = NSAttributedString(string: value, attributes: [
        .font: font,
        .foregroundColor: color,
        .kern: kern,
    ])
    let size = text.size()
    text.draw(at: CGPoint(x: (w - size.width) / 2, y: h - top - size.height))
}

func drawOpticalSpark(at center: CGPoint, radius: CGFloat, color: NSColor) {
    let path = NSBezierPath()
    let r = radius
    path.move(to: CGPoint(x: center.x, y: center.y + r))
    path.curve(
        to: CGPoint(x: center.x + r, y: center.y),
        controlPoint1: CGPoint(x: center.x, y: center.y + r * 0.14),
        controlPoint2: CGPoint(x: center.x + r * 0.14, y: center.y)
    )
    path.curve(
        to: CGPoint(x: center.x, y: center.y - r),
        controlPoint1: CGPoint(x: center.x + r * 0.14, y: center.y),
        controlPoint2: CGPoint(x: center.x, y: center.y - r * 0.14)
    )
    path.curve(
        to: CGPoint(x: center.x - r, y: center.y),
        controlPoint1: CGPoint(x: center.x, y: center.y - r * 0.14),
        controlPoint2: CGPoint(x: center.x - r * 0.14, y: center.y)
    )
    path.curve(
        to: CGPoint(x: center.x, y: center.y + r),
        controlPoint1: CGPoint(x: center.x - r * 0.14, y: center.y),
        controlPoint2: CGPoint(x: center.x, y: center.y + r * 0.14)
    )
    path.close()
    color.setFill()
    path.fill()
}

func drawMiniViewfinderMark(center: CGPoint, size: CGFloat) {
    let half = size / 2.0
    let arm: CGFloat = size * 0.34
    let r: CGFloat = 2.6

    let tl = NSBezierPath()
    tl.move(to: CGPoint(x: center.x - half, y: center.y + half - arm))
    tl.line(to: CGPoint(x: center.x - half, y: center.y + half - r))
    tl.curve(
        to: CGPoint(x: center.x - half + r, y: center.y + half),
        controlPoint1: CGPoint(x: center.x - half, y: center.y + half),
        controlPoint2: CGPoint(x: center.x - half, y: center.y + half)
    )
    tl.line(to: CGPoint(x: center.x - half + arm, y: center.y + half))

    let br = NSBezierPath()
    br.move(to: CGPoint(x: center.x + half - arm, y: center.y - half))
    br.line(to: CGPoint(x: center.x + half - r, y: center.y - half))
    br.curve(
        to: CGPoint(x: center.x + half, y: center.y - half + r),
        controlPoint1: CGPoint(x: center.x + half, y: center.y - half),
        controlPoint2: CGPoint(x: center.x + half, y: center.y - half)
    )
    br.line(to: CGPoint(x: center.x + half, y: center.y - half + arm))

    for p in [tl, br] {
        srgb(0x5145CD).setStroke()
        p.lineWidth = 1.65
        p.lineCapStyle = .round
        p.lineJoinStyle = .round
        p.stroke()
    }

    drawOpticalSpark(at: center, radius: size * 0.25, color: srgb(0x5145CD))
}

func drawBrandLockup(topY: CGFloat) {
    let titleFont = NSFont.systemFont(ofSize: 18.5, weight: .semibold)
    let attrs: [NSAttributedString.Key: Any] = [
        .font: titleFont,
        .foregroundColor: srgb(0x16161B),
        .kern: -0.35,
    ]
    let title = NSAttributedString(string: "SnipTick", attributes: attrs)
    let titleSize = title.size()

    let markSize: CGFloat = 14.0
    let gap: CGFloat = 8.0
    let totalW = markSize + gap + titleSize.width
    let startX = (w - totalW) / 2.0

    let textY = h - topY - titleSize.height
    let markCenter = CGPoint(x: startX + markSize / 2.0, y: textY + titleSize.height * 0.48)

    drawMiniViewfinderMark(center: markCenter, size: markSize)
    title.draw(at: CGPoint(x: startX + markSize + gap, y: textY))
}

func drawViewfinderCorners(in rect: CGRect) {
    let radius: CGFloat = 16
    let arm: CGFloat = 17
    let corners: [(x: CGFloat, y: CGFloat, inwardX: CGFloat, inwardY: CGFloat)] = [
        (rect.minX, rect.maxY, 1, -1),
        (rect.maxX, rect.maxY, -1, -1),
        (rect.minX, rect.minY, 1, 1),
        (rect.maxX, rect.minY, -1, 1),
    ]

    srgb(0x5145CD, alpha: 0.50).setStroke()
    for (x, y, inwardX, inwardY) in corners {
        let corner = CGPoint(x: x, y: y)
        let path = NSBezierPath()
        path.move(to: CGPoint(x: x, y: y + inwardY * arm))
        path.line(to: CGPoint(x: x, y: y + inwardY * radius))
        path.curve(
            to: CGPoint(x: x + inwardX * radius, y: y),
            controlPoint1: corner,
            controlPoint2: corner
        )
        path.line(to: CGPoint(x: x + inwardX * arm, y: y))
        path.lineWidth = 2
        path.lineCapStyle = .round
        path.lineJoinStyle = .round
        path.stroke()
    }
}

func drawPrecisionDragArrow(centerX: CGFloat, centerYTopDown: CGFloat) {
    let cx = centerX - 1.5
    let cy = flipY(centerYTopDown)

    let segments: [(x1: CGFloat, x2: CGFloat, alpha: CGFloat)] = [
        (cx - 36.0, cx - 31.5, 0.24),
        (cx - 25.5, cx - 18.5, 0.50),
    ]
    for seg in segments {
        let p = NSBezierPath()
        p.move(to: CGPoint(x: seg.x1, y: cy))
        p.line(to: CGPoint(x: seg.x2, y: cy))
        srgb(0x5145CD, alpha: seg.alpha).setStroke()
        p.lineWidth = 2.8
        p.lineCapStyle = .round
        p.stroke()
    }

    let shaftStart = cx - 11.5
    let tipX = cx + 36.5
    let shaftRect = CGRect(x: shaftStart, y: cy - 1.45, width: (tipX - 1.5) - shaftStart, height: 2.9)
    let shaftPath = NSBezierPath(roundedRect: shaftRect, xRadius: 1.45, yRadius: 1.45)
    if let grad = NSGradient(colors: [srgb(0x6D63EE), srgb(0x5145CD)]) {
        grad.draw(in: shaftPath, angle: 0)
    } else {
        srgb(0x5145CD).setFill()
        shaftPath.fill()
    }

    let head = NSBezierPath()
    head.move(to: CGPoint(x: tipX - 11.5, y: cy + 10.5))
    head.line(to: CGPoint(x: tipX, y: cy))
    head.line(to: CGPoint(x: tipX - 11.5, y: cy - 10.5))
    srgb(0x5145CD).setStroke()
    head.lineWidth = 3.0
    head.lineCapStyle = .round
    head.lineJoinStyle = .round
    head.stroke()
}

func render() -> NSBitmapImageRep {
    let bitmap = NSBitmapImageRep(
        bitmapDataPlanes: nil,
        pixelsWide: width * scale,
        pixelsHigh: height * scale,
        bitsPerSample: 8,
        samplesPerPixel: 4,
        hasAlpha: true,
        isPlanar: false,
        colorSpaceName: .deviceRGB,
        bytesPerRow: 0,
        bitsPerPixel: 0
    )!

    bitmap.size = NSSize(width: w, height: h)

    let context = NSGraphicsContext(bitmapImageRep: bitmap)!
    NSGraphicsContext.saveGraphicsState()
    NSGraphicsContext.current = context
    context.shouldAntialias = true
    context.imageInterpolation = .high

    let bounds = CGRect(x: 0, y: 0, width: w, height: h)

    if let bgGrad = NSGradient(colors: [srgb(0xF9FAFD), srgb(0xF3F4FA)]) {
        bgGrad.draw(in: bounds, angle: -90)
    } else {
        srgb(0xF7F8FC).setFill()
        bounds.fill()
    }

    drawBrandLockup(topY: 28)

    // Keep the icons and Finder labels inside the same viewfinder.
    let stage = CGRect(
        x: appX - 90,
        y: h - iconY - 88,
        width: applicationsX - appX + 180,
        height: 154
    )
    let stagePath = NSBezierPath(roundedRect: stage, xRadius: 16, yRadius: 16)

    NSGraphicsContext.saveGraphicsState()
    let stageShadow = NSShadow()
    stageShadow.shadowOffset = NSSize(width: 0, height: -5)
    stageShadow.shadowBlurRadius = 18
    stageShadow.shadowColor = srgb(0x1E1B4B, alpha: 0.055)
    stageShadow.set()
    srgb(0xFFFFFF).setFill()
    stagePath.fill()
    NSGraphicsContext.restoreGraphicsState()

    srgb(0xE2E5F0).setStroke()
    stagePath.lineWidth = 1.0
    stagePath.stroke()

    drawViewfinderCorners(in: stage)

    drawPrecisionDragArrow(centerX: (appX + applicationsX) / 2.0, centerYTopDown: iconY)

    drawCenteredText(
        "Drag SnipTick to Applications",
        top: 256,
        font: NSFont.systemFont(ofSize: 14.5, weight: .semibold),
        color: srgb(0x16161B),
        kern: -0.15
    )
    drawCenteredText(
        "将 SnipTick 拖到「应用程序」",
        top: 278,
        font: NSFont.systemFont(ofSize: 12.5, weight: .regular),
        color: srgb(0x606373),
        kern: 0.1
    )

    NSGraphicsContext.restoreGraphicsState()
    return bitmap
}

// dmgbuild combines the two PNGs into a TIFF with one shared point size.
guard let png = render().representation(using: .png, properties: [:]) else {
    fputs("Failed to encode PNG\n", stderr)
    exit(1)
}
try png.write(to: destination)
