import AppKit
// Draws the app icon and one picture per project (add a line at the bottom for a new one).
// Draws a rounded-square tile with a gradient and an emoji, saved as PNG.
func tile(_ emoji: String, _ c1: NSColor, _ c2: NSColor, size: CGFloat, inset: CGFloat, path: String) {
    let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: Int(size), pixelsHigh: Int(size), bitsPerSample: 8,
                               samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
    NSGraphicsContext.saveGraphicsState()
    NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
    let r = NSRect(x: inset, y: inset, width: size - 2*inset, height: size - 2*inset)
    let p = NSBezierPath(roundedRect: r, xRadius: r.width * 0.225, yRadius: r.width * 0.225)
    NSGradient(starting: c1, ending: c2)!.draw(in: p, angle: -90)
    let font = NSFont.systemFont(ofSize: r.width * 0.56)
    let s = NSAttributedString(string: emoji, attributes: [.font: font])
    let b = s.size()
    s.draw(at: NSPoint(x: r.midX - b.width/2, y: r.midY - b.height/2 - r.width*0.02))
    NSGraphicsContext.restoreGraphicsState()
    try! rep.representation(using: .png, properties: [:])!.write(to: URL(fileURLWithPath: path))
}
let hex = { (v: Int) in NSColor(srgbRed: CGFloat((v>>16)&255)/255, green: CGFloat((v>>8)&255)/255, blue: CGFloat(v&255)/255, alpha: 1) }
let out = CommandLine.arguments[1]
// App icon: macOS icon grid leaves ~10% margin.
for s in [16, 32, 64, 128, 256, 512, 1024] {
    tile("🖥️", hex(0x3B4A5C), hex(0x1C2430), size: CGFloat(s), inset: CGFloat(s)*0.1, path: "\(out)/icon_\(s).png")
}
tile("⛺", hex(0x5B8C5A), hex(0x2F5233), size: 256, inset: 0, path: "\(out)/projects/basecamp.png")
tile("📚", hex(0xC9A227), hex(0x8A6A12), size: 256, inset: 0, path: "\(out)/projects/borrowd.png")
