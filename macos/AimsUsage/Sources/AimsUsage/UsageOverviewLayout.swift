import Foundation

enum UsageOverviewLayout {
    static let preferredWidth: CGFloat = 400
    static let headerHeight: CGFloat = 52
    static let footerHeight: CGFloat = 32
    static var chromeHeight: CGFloat { headerHeight + footerHeight }

    static func width(in visibleFrame: CGRect) -> CGFloat {
        min(preferredWidth, max(0, visibleFrame.width - 24))
    }

    static func maximumBodyHeight(in visibleFrame: CGRect) -> CGFloat {
        max(0, visibleFrame.height - 24 - chromeHeight)
    }

    static func statusItemIsVisible(_ frame: CGRect, in menuBars: [CGRect]) -> Bool {
        guard frame.width > 2, frame.height > 2, frame.origin != .zero else { return false }
        return menuBars.contains { $0.insetBy(dx: 0, dy: -1).contains(frame) }
    }

    static func fallbackFrame(in visibleFrame: CGRect, size: CGSize) -> CGRect {
        CGRect(
            x: visibleFrame.maxX - size.width - 12, y: visibleFrame.maxY - size.height - 12,
            width: size.width, height: size.height)
    }
}
