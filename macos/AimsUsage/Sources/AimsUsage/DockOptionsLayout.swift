import Foundation

enum DockOptionsLayout {
    static func width(in screen: CGRect) -> CGFloat { min(260, max(0, screen.width - 24)) }

    static func maximumHeight(in screen: CGRect, dock: CGRect, bottomX: CGFloat?) -> CGFloat {
        bottomX == nil ? max(0, screen.height - 24) : EdgeDockLayout.stripPanelSpace(in: screen, dock: dock, gap: 8)
    }

    static func frame(in screen: CGRect, dock: CGRect, side: EdgeDockSide, pointerY: CGFloat, height: CGFloat, bottomX: CGFloat? = nil) -> CGRect
    {
        let width = width(in: screen)
        let height = min(max(0, height), maximumHeight(in: screen, dock: dock, bottomX: bottomX))
        let preferredX = bottomX.map { $0 - width / 2 } ?? (side == .right ? dock.minX - width - 8 : dock.maxX + 8)
        let preferredY = bottomX == nil ? pointerY - height / 2
            : EdgeDockLayout.stripPanelY(in: screen, dock: dock, gap: 8, height: height)
        return CGRect(
            x: min(screen.maxX - width - 12, max(screen.minX + 12, preferredX)),
            y: min(screen.maxY - height - 12, max(screen.minY + 12, preferredY)),
            width: width, height: height)
    }
}
