import AppKit

// One argument per column. Keep visual row positions independent of reading order.
let columns = CommandLine.arguments.dropFirst().map { $0.components(separatedBy: "\n") }
let font = ProcessInfo.processInfo.environment["SNIPTICK_FIXTURE_FONT"].flatMap { NSFont(name: $0, size: 34) }
let attributes: [NSAttributedString.Key: Any] = [
    .font: font ?? NSFont.systemFont(ofSize: 34), .foregroundColor: NSColor.black
]
let widths = columns.map { lines in
    ceil(lines.map { ($0 as NSString).size(withAttributes: attributes).width }.max()!)
}
let width = Int(widths.reduce(0, +)) + 80 + 160 * (columns.count - 1)
let height = columns.map(\.count).max()! * 54 + 80
let bitmap = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: width, pixelsHigh: height,
    bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
    colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: bitmap)!
NSColor.white.setFill()
NSRect(origin: .zero, size: bitmap.size).fill()
var x: CGFloat = 40
for (lines, columnWidth) in zip(columns, widths) {
    for (row, line) in lines.enumerated() {
        (line as NSString).draw(at: NSPoint(x: x, y: CGFloat(height - 86 - row * 54)),
                                withAttributes: attributes)
    }
    x += columnWidth + 160
}
FileHandle.standardOutput.write(bitmap.representation(using: .png, properties: [:])!)
