import AppKit
import SwiftUI

/// The spec's colors (docs/design-v2/spec.md), light and dark.
enum Theme {
    static func dynamic(_ light: NSColor, _ dark: NSColor) -> Color {
        Color(nsColor: NSColor(name: nil) { a in
            a.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua ? dark : light
        })
    }

    static func hex(_ v: UInt32, _ alpha: CGFloat = 1) -> NSColor {
        NSColor(srgbRed: CGFloat(v >> 16 & 0xff) / 255, green: CGFloat(v >> 8 & 0xff) / 255,
                blue: CGFloat(v & 0xff) / 255, alpha: alpha)
    }

    static let ink = dynamic(hex(0x0b1420), hex(0xf7f7f6))
    static let onInk = dynamic(.white, hex(0x0b1420))
    static let text2 = dynamic(hex(0x5b646d), hex(0xbcc2c7))
    static let sheet = dynamic(hex(0xffffff, 0.97), hex(0x111316, 0.86))
    static let quiet = dynamic(hex(0xeff0f0), hex(0xffffff, 0.1))
    static let hair = dynamic(hex(0x0b1420, 0.12), hex(0xffffff, 0.14))
    static let fast = Color(nsColor: hex(0xff7a14))
    static let safe = dynamic(hex(0x3f7dff), hex(0x6ea0ff))
    static let warn = dynamic(hex(0xc2330c), hex(0xff9a7d))
    static let line = dynamic(hex(0x26323d), hex(0xd5dade))
    static let drawingFill = dynamic(hex(0xf7f8f8), hex(0x1c1f23))
    static let drawingPart = dynamic(hex(0xcfd5d9), hex(0x4a525b))
}

/// A sheet of the panel: radius 7.
struct Sheet<Content: View>: View {
    @ViewBuilder var content: Content
    var body: some View {
        VStack(alignment: .leading, spacing: 0) { content }
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(Theme.sheet, in: RoundedRectangle(cornerRadius: 7))
    }
}

/// The plain bar: 8 high, radius 4.
struct Bar: View {
    var share: Double
    var tint: Color
    var body: some View {
        GeometryReader { g in
            ZStack(alignment: .leading) {
                Capsule().fill(Theme.quiet)
                Capsule().fill(tint).frame(width: g.size.width * min(1, max(0, share)))
            }
        }
        .frame(height: 8)
        .accessibilityValue("\(Int(share * 100))%")
    }
}

/// Buttons: quiet (grey) or main (ink), 32 high, radius 5.
struct PanelButtonStyle: ButtonStyle {
    var main = false
    func makeBody(configuration c: Configuration) -> some View {
        c.label
            .font(.system(size: 13, weight: .semibold))
            .padding(.horizontal, 12)
            .frame(height: 28)
            .foregroundStyle(main ? Theme.onInk : Theme.ink)
            .background(main ? Theme.ink : Theme.quiet, in: RoundedRectangle(cornerRadius: 5))
            .opacity(c.isPressed ? 0.8 : 1)
            .contentShape(Rectangle())
    }
}
