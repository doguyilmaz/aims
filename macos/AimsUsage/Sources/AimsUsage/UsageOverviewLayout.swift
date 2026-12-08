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
}
