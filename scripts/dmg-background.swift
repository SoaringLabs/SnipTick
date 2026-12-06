import AppKit

let arguments = CommandLine.arguments
let destination = URL(fileURLWithPath: arguments[1])
let width = Int(arguments[2])!
let height = Int(arguments[3])!
let appX = CGFloat(Int(arguments[4])!)
let applicationsX = CGFloat(Int(arguments[5])!)
let iconY = CGFloat(Int(arguments[6])!)
let photoURL = URL(fileURLWithPath: arguments[7])
guard let photo = NSImage(contentsOf: photoURL) else {
    throw CocoaError(.fileReadCorruptFile, userInfo: [NSURLErrorKey: photoURL])
}

func color(_ rgb: UInt32) -> NSColor {
    NSColor(
        srgbRed: CGFloat(rgb >> 16) / 255,
        green: CGFloat((rgb >> 8) & 255) / 255,
        blue: CGFloat(rgb & 255) / 255,
        alpha: 1
    )
}

func drawText(_ value: String, top: CGFloat, font: NSFont, color: NSColor, leading: CGFloat? = nil) {
    let text = NSAttributedString(string: value, attributes: [
        .font: font,
        .foregroundColor: color,
    ])
    let size = text.size()
    let x = leading ?? (CGFloat(width) - size.width) / 2
    text.draw(at: CGPoint(x: x, y: CGFloat(height) - top - size.height))
}

func drawCaptureHeader(in frame: CGRect, accent: NSColor) {
    let scale = max(frame.width / photo.size.width, frame.height / photo.size.height)
    let size = CGSize(width: photo.size.width * scale, height: photo.size.height * scale)
    let photoBounds = CGRect(
        x: frame.midX - size.width / 2, y: frame.midY - size.height / 2,
        width: size.width, height: size.height
    )
    NSGraphicsContext.saveGraphicsState()
    NSBezierPath(rect: frame).addClip()
    NSGraphicsContext.current?.imageInterpolation = .high
    photo.draw(in: photoBounds)
    NSGraphicsContext.restoreGraphicsState()

    let selection = CGRect(x: 259, y: frame.maxY - 122, width: 257, height: 109)
    let mask = NSBezierPath(rect: frame)
    mask.appendRect(selection)
    mask.windingRule = .evenOdd
    color(0x1A264A).withAlphaComponent(0.48).setFill()
    mask.fill()

    let outline = NSBezierPath(rect: selection)
    accent.setStroke()
    outline.lineWidth = 1.5
    outline.stroke()
    let innerOutline = NSBezierPath(rect: selection.insetBy(dx: 1, dy: 1))
    NSColor.white.withAlphaComponent(0.8).setStroke()
    innerOutline.lineWidth = 0.65
    innerOutline.stroke()

    let crosshair = NSBezierPath()
    let center = CGPoint(x: selection.maxX, y: selection.minY)
    crosshair.move(to: CGPoint(x: center.x - 8, y: center.y))
    crosshair.line(to: CGPoint(x: center.x + 8, y: center.y))
    crosshair.move(to: CGPoint(x: center.x, y: center.y - 8))
    crosshair.line(to: CGPoint(x: center.x, y: center.y + 8))
    crosshair.lineCapStyle = .round
    color(0x20202A).setStroke()
    crosshair.lineWidth = 3.6
    crosshair.stroke()
    NSColor.white.setStroke()
    crosshair.lineWidth = 1.9
    crosshair.stroke()
}

func drawDragArrow(at center: CGPoint, tint: NSColor) {
    let arrow = NSBezierPath()
    arrow.move(to: CGPoint(x: center.x - 20, y: center.y))
    arrow.line(to: CGPoint(x: center.x + 20, y: center.y))
    arrow.move(to: CGPoint(x: center.x + 11, y: center.y + 9))
    arrow.line(to: CGPoint(x: center.x + 20, y: center.y))
    arrow.line(to: CGPoint(x: center.x + 11, y: center.y - 9))
    tint.setStroke()
    arrow.lineWidth = 2.8
    arrow.lineCapStyle = .round
    arrow.lineJoinStyle = .round
    arrow.stroke()
}

func render() -> NSBitmapImageRep {
    let bitmap = NSBitmapImageRep(
        bitmapDataPlanes: nil,
        pixelsWide: width,
        pixelsHigh: height,
        bitsPerSample: 8,
        samplesPerPixel: 4,
        hasAlpha: true,
        isPlanar: false,
        colorSpaceName: .deviceRGB,
        bytesPerRow: 0,
        bitsPerPixel: 0
    )!
    let graphics = NSGraphicsContext(bitmapImageRep: bitmap)!
    NSGraphicsContext.saveGraphicsState()
    NSGraphicsContext.current = graphics

    let bounds = CGRect(x: 0, y: 0, width: width, height: height)
    let accent = color(0x5145CD)
    color(0xFBF7F2).setFill()
    bounds.fill()
    let header = CGRect(x: 0, y: bounds.height - 134, width: bounds.width, height: 134)
    drawCaptureHeader(in: header, accent: accent)

    drawText("SnipTick", top: 25, font: .systemFont(ofSize: 32, weight: .bold), color: .white, leading: 39)
    drawText(
        "Quick Mac screenshots", top: 64, font: .systemFont(ofSize: 14, weight: .semibold),
        color: .white, leading: 39
    )
    drawText(
        "轻量 Mac 截图工具", top: 84, font: .systemFont(ofSize: 13, weight: .medium),
        color: color(0xEDF1FA), leading: 39
    )

    drawText(
        "Drag SnipTick to Applications", top: 144, font: .systemFont(ofSize: 15, weight: .semibold),
        color: color(0x23232B)
    )
    drawText(
        "将 SnipTick 拖到「应用程序」", top: 163, font: .systemFont(ofSize: 13, weight: .medium),
        color: color(0x575762)
    )
    drawDragArrow(at: CGPoint(x: (appX + applicationsX) / 2, y: bounds.height - iconY), tint: accent)

    NSGraphicsContext.restoreGraphicsState()
    return bitmap
}

// Finder treats the pixel dimensions of the background as window points.
try render().representation(using: .png, properties: [:])!.write(to: destination)
