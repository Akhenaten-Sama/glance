// Draws terminal output as a PNG. Usage: swift render.swift input.txt output.png
import AppKit

func rgb(_ hex: Int) -> NSColor {
    NSColor(srgbRed: CGFloat(hex >> 16 & 255) / 255, green: CGFloat(hex >> 8 & 255) / 255, blue: CGFloat(hex & 255) / 255, alpha: 1)
}
let background = rgb(0x1E2130), text = rgb(0xD5DAEA)
let palette = [0x3B4058, 0xF07A83, 0x9BD08A, 0xEBC57A, 0x82AAFF, 0xC99BF0, 0x6FD0D6, 0xD5DAEA].map(rgb)

let input = try String(contentsOfFile: CommandLine.arguments[1], encoding: .utf8)
let lines = input.components(separatedBy: "\n")
let regular = NSFont(name: "Menlo-Regular", size: 14)!, heavy = NSFont(name: "Menlo-Bold", size: 14)!
let cellW = regular.maximumAdvancement.width, cellH = ceil(regular.ascender - regular.descender)
let columns = lines.map { $0.replacingOccurrences(of: "\u{1b}\\[[0-9;]*m", with: "", options: .regularExpression).count }.max()!
let pad: CGFloat = 20, scale: CGFloat = 2
let width = CGFloat(columns) * cellW + pad * 2, height = CGFloat(lines.count) * cellH + pad * 2

let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: Int(width * scale), pixelsHigh: Int(height * scale), bitsPerSample: 8,
                           samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
rep.size = NSSize(width: width, height: height)
NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
background.setFill()
NSBezierPath(roundedRect: NSRect(x: 0, y: 0, width: width, height: height), xRadius: 12, yRadius: 12).fill()

for (row, line) in lines.enumerated() {
    var bold = false, faint = false, color = text, column = 0
    var rest = Substring(line)
    while let c = rest.first {
        if c == "\u{1b}", let end = rest.firstIndex(of: "m") {
            for code in rest[rest.index(rest.startIndex, offsetBy: 2)..<end].split(separator: ";", omittingEmptySubsequences: false) {
                switch Int(code) ?? 0 {
                case 0: bold = false; faint = false; color = text
                case 1: bold = true
                case 2: faint = true
                case 30...37: color = palette[Int(code)! - 30]
                default: break
                }
            }
            rest = rest[rest.index(after: end)...]
            continue
        }
        let y = height - pad - CGFloat(row + 1) * cellH
        String(c).draw(at: NSPoint(x: pad + CGFloat(column) * cellW, y: y), withAttributes: [
            .font: bold ? heavy : regular, .foregroundColor: faint ? color.withAlphaComponent(0.5) : color,
        ])
        column += 1
        rest = rest.dropFirst()
    }
}
try rep.representation(using: .png, properties: [:])!.write(to: URL(fileURLWithPath: CommandLine.arguments[2]))
