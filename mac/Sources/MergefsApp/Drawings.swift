import SwiftUI

/// The SSD and the NAS, small: the same line drawings as the web app, drawn here so nothing is loaded.
struct SSDDrawing: View {
    var body: some View {
        Canvas { ctx, size in
            let r = CGRect(origin: .zero, size: size).insetBy(dx: 0.75, dy: 0.75)
            let shell = Path(roundedRect: r, cornerRadius: size.height * 0.17)
            ctx.fill(shell, with: .color(Theme.drawingFill))
            ctx.stroke(shell, with: .color(Theme.line), lineWidth: 1)
            let pill = CGRect(x: r.minX + size.height * 0.1, y: r.minY + size.height * 0.1, width: size.height * 0.2,
                              height: r.height - size.height * 0.2)
            ctx.fill(Path(roundedRect: pill, cornerRadius: pill.width / 2), with: .color(Theme.drawingPart))
            let step = size.height / 7
            var y = r.minY + step
            while y < r.maxY - step / 2 {
                var x = pill.maxX + step
                while x < r.maxX - step / 2 {
                    ctx.fill(Path(ellipseIn: CGRect(x: x - 0.8, y: y - 0.8, width: 1.6, height: 1.6)),
                             with: .color(Theme.drawingPart))
                    x += step
                }
                y += step
            }
        }
        .accessibilityHidden(true)
    }
}

struct NASDrawing: View {
    /// The bay lights: blue while files come in, orange while they go to fast.
    var lights: Color?
    @Environment(\.accessibilityReduceMotion) private var still

    var body: some View {
        TimelineView(.animation(minimumInterval: 0.14, paused: lights == nil || still)) { t in
            Canvas { ctx, size in
                let r = CGRect(origin: .zero, size: size).insetBy(dx: 0.75, dy: 0.75)
                let shell = Path(roundedRect: r, cornerRadius: 4)
                ctx.fill(shell, with: .color(Theme.drawingFill))
                ctx.stroke(shell, with: .color(Theme.line), lineWidth: 1)
                let pad = size.height * 0.1
                let bayW = (r.width * 0.78 - pad) / 8
                let tick = Int(t.date.timeIntervalSinceReferenceDate / 0.1375)
                for i in 0..<8 {
                    let bay = CGRect(x: r.minX + pad + CGFloat(i) * bayW, y: r.minY + pad, width: bayW - 1.5,
                                     height: r.height - pad * 2)
                    let p = Path(roundedRect: bay, cornerRadius: 1.5)
                    ctx.fill(p, with: .color(.white.opacity(0.0)))
                    ctx.stroke(p, with: .color(Theme.line), lineWidth: 0.9)
                    let led = CGRect(x: bay.minX + bay.width * 0.25, y: bay.minY + 2, width: bay.width * 0.5, height: 2)
                    // each bay blinks a little later than the one before (1.1 s), still with Reduce Motion
                    let on = still || (tick + 8 - i) % 8 < 4
                    let color = lights.map { on ? $0 : Theme.drawingPart } ?? Theme.drawingPart
                    ctx.fill(Path(roundedRect: led, cornerRadius: 0.5), with: .color(color))
                    ctx.stroke(Path(ellipseIn: CGRect(x: bay.midX - 2, y: bay.minY + bay.height * 0.25, width: 4,
                                                      height: 4)), with: .color(Theme.line), lineWidth: 0.8)
                }
                let gx = r.minX + pad + 8 * bayW + 2
                var y = r.minY + pad + 2
                while y < r.maxY - pad {
                    var x = gx
                    while x < r.maxX - 3 {
                        ctx.fill(Path(ellipseIn: CGRect(x: x, y: y, width: 1.6, height: 1.6)),
                                 with: .color(Theme.drawingPart))
                        x += 4
                    }
                    y += 4
                }
            }
        }
        .accessibilityHidden(true)
    }
}
