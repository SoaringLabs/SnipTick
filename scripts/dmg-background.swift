import AppKit

let arguments = CommandLine.arguments
let destination = URL(fileURLWithPath: arguments[1])
let width = Int(arguments[2])!
let height = Int(arguments[3])!
let appX = CGFloat(Int(arguments[4])!)
let applicationsX = CGFloat(Int(arguments[5])!)
let iconY = CGFloat(Int(arguments[6])!)

func color(_ rgb: UInt32) -> NSColor {
    NSColor(
        srgbRed: CGFloat(rgb >> 16) / 255,
        green: CGFloat((rgb >> 8) & 255) / 255,
        blue: CGFloat(rgb & 255) / 255,
        alpha: 1
    )
}

func drawCentered(_ value: String, top: CGFloat, font: NSFont, color: NSColor) {
    let text = NSAttributedString(string: value, attributes: [
        .font: font,
        .foregroundColor: color,
    ])
    let size = text.size()
    text.draw(at: CGPoint(x: (CGFloat(width) - size.width) / 2, y: CGFloat(height) - top - size.height))
}

func drawGlow(at center: CGPoint, radius: CGFloat, tint: NSColor) {
    NSGradient(starting: tint, ending: tint.withAlphaComponent(0))!.draw(
        fromCenter: center, radius: 0, toCenter: center, radius: radius, options: []
    )
}

func drawSelection(at center: CGPoint, tint: NSColor, captionColor: NSColor) {
    let box = CGRect(x: center.x - 64, y: center.y - 43, width: 128, height: 96)
    let surface = NSBezierPath(roundedRect: box, xRadius: 19, yRadius: 19)
    NSColor.white.withAlphaComponent(0.56).setFill()
    surface.fill()
    tint.withAlphaComponent(0.22).setStroke()
    surface.lineWidth = 1
    surface.stroke()

    let corners = NSBezierPath()
    for xDirection: CGFloat in [-1, 1] {
        for yDirection: CGFloat in [-1, 1] {
            let x = box.midX + xDirection * (box.width / 2 + 4)
            let y = box.midY + yDirection * (box.height / 2 + 4)
            corners.move(to: CGPoint(x: x, y: y - yDirection * 12))
            corners.line(to: CGPoint(x: x, y: y - yDirection * 4))
            corners.curve(
                to: CGPoint(x: x - xDirection * 4, y: y),
                controlPoint1: CGPoint(x: x, y: y - yDirection * 2),
                controlPoint2: CGPoint(x: x - xDirection * 2, y: y)
            )
            corners.line(to: CGPoint(x: x - xDirection * 12, y: y))
        }
    }
    tint.setStroke()
    corners.lineWidth = 2.5
    corners.lineCapStyle = .round
    corners.stroke()

    // Finder draws its own dark or light icon labels over these midtone captions.
    let caption = CGRect(x: center.x - 67, y: center.y - 77, width: 134, height: 25)
    captionColor.setFill()
    NSBezierPath(roundedRect: caption, xRadius: 12.5, yRadius: 12.5).fill()
}

func drawDragArrow(at center: CGPoint, tint: NSColor) {
    let arrow = NSBezierPath()
    arrow.move(to: CGPoint(x: center.x - 45, y: center.y - 7))
    arrow.curve(
        to: CGPoint(x: center.x + 42, y: center.y + 7),
        controlPoint1: CGPoint(x: center.x - 12, y: center.y - 7),
        controlPoint2: CGPoint(x: center.x + 8, y: center.y + 7)
    )
    arrow.move(to: CGPoint(x: center.x + 30, y: center.y + 18))
    arrow.line(to: CGPoint(x: center.x + 42, y: center.y + 7))
    arrow.line(to: CGPoint(x: center.x + 30, y: center.y - 4))
    tint.setStroke()
    arrow.lineWidth = 3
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
    let violet = color(0x5145CD)
    let blue = color(0x3875C8)
    NSGradient(starting: color(0xFDFCFF), ending: color(0xEDEAFF))!.draw(in: bounds, angle: 270)
    drawGlow(at: CGPoint(x: appX - 26, y: 85), radius: 228, tint: color(0xC7ACFF).withAlphaComponent(0.77))
    drawGlow(
        at: CGPoint(x: applicationsX + 44, y: 89),
        radius: 240,
        tint: color(0xAFE3FF).withAlphaComponent(0.85)
    )

    drawCentered("SnipTick", top: 27, font: .systemFont(ofSize: 34, weight: .bold), color: color(0x201942))
    drawCentered(
        "Drag SnipTick to Applications",
        top: 75,
        font: .systemFont(ofSize: 15, weight: .semibold),
        color: color(0x322B60)
    )
    drawCentered(
        "将 SnipTick 拖到「应用程序」",
        top: 98,
        font: .systemFont(ofSize: 13, weight: .medium),
        color: color(0x534D76)
    )

    let itemY = bounds.height - iconY
    drawSelection(at: CGPoint(x: appX, y: itemY), tint: violet, captionColor: color(0x806D9C))
    drawSelection(at: CGPoint(x: applicationsX, y: itemY), tint: blue, captionColor: color(0x5E7891))
    drawDragArrow(at: CGPoint(x: (appX + applicationsX) / 2, y: itemY), tint: violet)

    NSGraphicsContext.restoreGraphicsState()
    return bitmap
}

// Finder treats the pixel dimensions of the background as window points.
try render().representation(using: .png, properties: [:])!.write(to: destination)
