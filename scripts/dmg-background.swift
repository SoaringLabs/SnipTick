import AppKit

let arguments = CommandLine.arguments
let destination = URL(fileURLWithPath: arguments[1])
let width = Int(arguments[2])!
let height = Int(arguments[3])!
let iconY = CGFloat(Int(arguments[4])!)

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
    // A neutral background behind Finder's own dark or light icon labels.
    let labelBackground = color(0x767676)
    labelBackground.setFill()
    bounds.fill()
    let gradientHeight = iconY + 28
    let header = CGRect(x: 0, y: bounds.height - gradientHeight, width: bounds.width, height: gradientHeight)
    NSGradient(starting: color(0x272639), ending: labelBackground)!.draw(in: header, angle: 270)

    drawCentered("SnipTick", top: 31, font: .systemFont(ofSize: 32, weight: .semibold), color: color(0xF7F7FC))
    drawCentered(
        "Drag SnipTick to Applications",
        top: 79,
        font: .systemFont(ofSize: 14, weight: .medium),
        color: color(0xE4E5F2)
    )
    drawCentered(
        "将 SnipTick 拖到「应用程序」",
        top: 102,
        font: .systemFont(ofSize: 13),
        color: color(0xC0C2D8)
    )

    let center = CGPoint(x: bounds.midX, y: bounds.height - iconY)
    let arrow = NSBezierPath()
    arrow.move(to: CGPoint(x: center.x - 30, y: center.y))
    arrow.line(to: CGPoint(x: center.x + 30, y: center.y))
    arrow.move(to: CGPoint(x: center.x + 19, y: center.y + 11))
    arrow.line(to: CGPoint(x: center.x + 30, y: center.y))
    arrow.line(to: CGPoint(x: center.x + 19, y: center.y - 11))
    arrow.lineWidth = 2.5
    arrow.lineCapStyle = .round
    arrow.lineJoinStyle = .round
    color(0xE3E7FF).setStroke()
    arrow.stroke()

    NSGraphicsContext.restoreGraphicsState()
    return bitmap
}

// Finder treats the pixel dimensions of the background as window points.
try render().representation(using: .png, properties: [:])!.write(to: destination)
