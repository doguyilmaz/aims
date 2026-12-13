import AppKit
import SwiftUI

// The terminal chevron and cursor from assets/logo-small.svg, without the
// app-icon tile. Template alpha adapts to light/dark menu bars.
enum AimsBrandMark {
    static let appIcon = Bundle.main.url(forResource: "AppIcon", withExtension: "icns")
        .flatMap { NSImage(contentsOf: $0) } ?? menuImage

    nonisolated private static func chevron() -> Path {
        var chevron = Path()
        chevron.move(to: CGPoint(x: 4, y: 4))
        chevron.addLine(to: CGPoint(x: 18, y: 18))
        chevron.addLine(to: CGPoint(x: 4, y: 32))
        return chevron.strokedPath(StrokeStyle(lineWidth: 7.5, lineCap: .round, lineJoin: .round))
    }

    nonisolated private static func cursor(in rect: CGRect) -> Path {
        var cursor = Path()
        cursor.addRoundedRect(in: rect, cornerSize: CGSize(width: 1.8, height: 1.8))
        return cursor
    }

    nonisolated private static func fitted(_ path: Path, in rect: CGRect) -> Path {
        let scale = min(rect.width / 47, rect.height / 36)
        return path.applying(
            CGAffineTransform(scaleX: scale, y: scale)
                .concatenating(CGAffineTransform(translationX: rect.midX - 23.5 * scale, y: rect.midY - 18 * scale)))
    }

    static let menuImage = makeMenuImage(needsAttention: false)
    static let attentionMenuImage = makeMenuImage(needsAttention: true)

    private static func makeMenuImage(needsAttention: Bool) -> NSImage {
        let size = NSSize(width: needsAttention ? 24 : 19, height: 16)
        let image = NSImage(size: size, flipped: true) { rect in
            guard let context = NSGraphicsContext.current?.cgContext else { return false }
            let mark = CGRect(x: rect.minX, y: rect.minY, width: 19, height: rect.height)
            NSColor.black.setFill()
            context.addPath(Self.fitted(Self.chevron(), in: mark).cgPath)
            // Keep the original cursor width: Claude on the left, Codex on
            // the right, with a sub-point gap at the native menu size.
            context.addPath(Self.fitted(Self.cursor(in: CGRect(x: 23, y: 23, width: 9, height: 9)), in: mark).cgPath)
            context.fillPath()
            NSColor.black.withAlphaComponent(0.6).setFill()
            context.addPath(Self.fitted(Self.cursor(in: CGRect(x: 34, y: 23, width: 9, height: 9)), in: mark).cgPath)
            context.fillPath()
            if needsAttention {
                NSColor.black.setFill()
                context.fillEllipse(in: CGRect(x: rect.maxX - 5, y: rect.minY + 1, width: 4, height: 4))
            }
            return true
        }
        image.isTemplate = true
        image.accessibilityDescription = "aims"
        return image
    }
}
