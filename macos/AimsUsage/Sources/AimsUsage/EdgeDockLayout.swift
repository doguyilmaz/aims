import Foundation

enum EdgeDockLayout {
    static let handleWidth: CGFloat = 16

    static func overviewAnchor(in bounds: CGRect, flipped: Bool, size: EdgeDockSize) -> CGRect {
        let buttonWidth: CGFloat = size == .mini ? 20 : 24
        let spacing: CGFloat = size == .mini ? 0 : 8
        let width = min(buttonWidth, max(0, bounds.width))
        let height = min(20, max(0, bounds.height))
        let preferredX = bounds.midX - (buttonWidth * 2 + spacing) / 2
        let preferredY = flipped ? bounds.maxY - size.contentInset - 20 : bounds.minY + size.contentInset
        return CGRect(
            x: min(bounds.maxX - width, max(bounds.minX, preferredX)),
            y: min(bounds.maxY - height, max(bounds.minY, preferredY)), width: width, height: height)
    }

    static func peekWidth(in visibleFrame: CGRect, size: EdgeDockSize) -> CGFloat {
        min(size.peekWidth, max(0, visibleFrame.width - 24))
    }

    static func peekMaximumBodyHeight(in visibleFrame: CGRect, size: EdgeDockSize) -> CGFloat {
        max(0, visibleFrame.height - size.peekChromeHeight - 24)
    }

    /// Use the larger half of the desktop for panels next to a freely positioned strip.
    static func stripPanelSpace(in screen: CGRect, dock: CGRect, gap: CGFloat) -> CGFloat {
        max(0, max(screen.maxY - dock.maxY, dock.minY - screen.minY) - gap - 12)
    }

    static func stripPanelY(in screen: CGRect, dock: CGRect, gap: CGFloat, height: CGFloat) -> CGFloat {
        dock.midY <= screen.midY ? dock.maxY + gap : dock.minY - gap - height
    }

    static func peekFrame(
        in visibleFrame: CGRect, dock: CGRect, side: EdgeDockSide, size: EdgeDockSize,
        providerIndex: Int, height: CGFloat, metrics: DockMetrics? = nil, scrollOffset: CGFloat = 0
    ) -> CGRect {
        let width = peekWidth(in: visibleFrame, size: size)
        let layout = metrics ?? DockMetrics(style: .rings, size: size, wide: false)
        let anchor = layout.anchor(in: dock, index: providerIndex, scrollOffset: scrollOffset)
        let horizontal = layout.style.horizontal
        let maximum = horizontal ? stripPanelSpace(in: visibleFrame, dock: dock, gap: size.peekGap) : visibleFrame.height - 24
        let height = min(max(0, height), max(0, maximum))
        let preferredY = horizontal ? stripPanelY(in: visibleFrame, dock: dock, gap: size.peekGap, height: height)
            : anchor.y - height / 2
        let preferredX = horizontal ? anchor.x - width / 2
            : side == .right ? dock.minX - width - size.peekGap : dock.maxX + size.peekGap
        return CGRect(
            x: min(visibleFrame.maxX - width - 12, max(visibleFrame.minX + 12, preferredX)),
            y: min(visibleFrame.maxY - height - 12, max(visibleFrame.minY + 12, preferredY)),
            width: width, height: height)
    }

    static func normalizedPosition(_ position: Double) -> Double {
        position.isFinite ? min(1, max(0, position)) : 0.5
    }

    static func frame(
        in visibleFrame: CGRect, providerCount: Int, side: EdgeDockSide = .right, size: EdgeDockSize = .standard,
        position: Double = 0.5, groupSpacing: CGFloat = 0
    ) -> CGRect {
        let desired =
            providerCount > 0
            ? CGFloat(providerCount) * size.rowStride + size.chromeHeight + groupSpacing : size.contentInset * 2 + 78
        let height = min(max(0, visibleFrame.height - 16), desired)
        let dockWidth = min(size.width, max(0, visibleFrame.width))
        let inset = min(8, max(0, visibleFrame.height / 2))
        let travel = max(0, visibleFrame.height - inset * 2 - height)
        return CGRect(
            x: side == .right ? visibleFrame.maxX - dockWidth : visibleFrame.minX,
            y: visibleFrame.maxY - inset - height - travel * normalizedPosition(position),
            width: dockWidth, height: height)
    }

    static func handleFrame(
        for dock: CGRect, side: EdgeDockSide, marker: EdgeDockMarkerStyle = .line, size: EdgeDockSize = .standard,
        horizontal: Bool = false, screen: CGRect? = nil, edgeGap: CGFloat = 0
    ) -> CGRect {
        // The hidden marker must remain reachable at the physical edge even for floating layouts.
        let edge = screen ?? dock
        // Only the marker reacts, so the rest of the edge stays free for the apps below.
        let length = marker.activationLength(for: size, horizontal: horizontal)
        if horizontal {
            let raised = dock.minY - edge.minY > max(12, edgeGap)
            let width = min(length, dock.width)
            return CGRect(x: dock.midX - width / 2, y: raised ? dock.minY : edge.minY, width: width,
                          height: min(dock.height, marker.activationWidth(for: size, horizontal: true)))
        }
        let width = min(marker.activationWidth(for: size), max(0, dock.width))
        let height = min(length, dock.height)
        return CGRect(
            x: side == .right ? edge.maxX - width : edge.minX, y: dock.midY - height / 2,
            width: width, height: height)
    }
}
