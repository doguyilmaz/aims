import Foundation
import Testing

@testable import AimsUsage

@Test @MainActor func statusItemMustFitAMenuBarToAnchorTheOverview() {
    let menuBars = [
        CGRect(x: 0, y: 860, width: 1440, height: 32),
        CGRect(x: -1920, y: 600, width: 1920, height: 24),
    ]
    #expect(UsageOverviewLayout.statusItemIsVisible(CGRect(x: 1300, y: 860, width: 40, height: 32), in: menuBars))
    #expect(UsageOverviewLayout.statusItemIsVisible(CGRect(x: -120, y: 600, width: 40, height: 24), in: menuBars))
    #expect(!UsageOverviewLayout.statusItemIsVisible(.zero, in: menuBars))
    #expect(!UsageOverviewLayout.statusItemIsVisible(CGRect(x: 1300, y: 860, width: 2, height: 2), in: menuBars))
    #expect(!UsageOverviewLayout.statusItemIsVisible(CGRect(x: 1300, y: 840, width: 40, height: 32), in: menuBars))
    #expect(!UsageOverviewLayout.statusItemIsVisible(CGRect(x: 1443, y: 860, width: 40, height: 32), in: menuBars))
    let originMenuBar = CGRect(x: 0, y: 0, width: 1440, height: 24)
    #expect(
        !UsageOverviewLayout.statusItemIsVisible(CGRect(x: 0, y: 0, width: 40, height: 24), in: [originMenuBar]))
}

@Test @MainActor func fallbackOverviewKeepsItsTopRightPositionAsItResizes() {
    let visibleFrame = CGRect(x: -920, y: 60, width: 900, height: 730)
    for height in [CGFloat(200), 420, 706] {
        let size = CGSize(width: 400, height: height)
        let frame = UsageOverviewLayout.fallbackFrame(in: visibleFrame, size: size)
        #expect(visibleFrame.contains(frame))
        #expect(frame.size == size)
        #expect(frame.maxX == visibleFrame.maxX - 12 && frame.maxY == visibleFrame.maxY - 12)
    }
}

@Test @MainActor func nativeOverviewContentFitsDifferentScreensWithoutChoosingItsOwnWindowPosition() {
    for screen in [
        CGRect(x: 0, y: 24, width: 1440, height: 850),
        CGRect(x: -1920, y: -200, width: 1920, height: 1080),
        CGRect(x: 200, y: 1200, width: 300, height: 480),
    ] {
        let width = UsageOverviewLayout.width(in: screen)
        let body = UsageOverviewLayout.maximumBodyHeight(in: screen)
        #expect(width > 0 && width <= UsageOverviewLayout.preferredWidth)
        #expect(width <= screen.width - 24)
        #expect(body >= 0 && body + UsageOverviewLayout.chromeHeight <= screen.height - 24)
    }
}

@Test @MainActor func dockOverviewAnchorFollowsTheFooterInFlippedAndUnflippedViews() {
    for size in EdgeDockSize.allCases {
        let bounds = CGRect(x: 10, y: 20, width: size.width, height: 400)
        let bottomUp = EdgeDockLayout.overviewAnchor(in: bounds, flipped: false, size: size)
        let topDown = EdgeDockLayout.overviewAnchor(in: bounds, flipped: true, size: size)
        #expect(bottomUp.minY == bounds.minY + size.contentInset)
        #expect(topDown.maxY == bounds.maxY - size.contentInset)
        #expect(bottomUp.minX == topDown.minX && bottomUp.width == topDown.width)
        #expect(bounds.contains(bottomUp) && bounds.contains(topDown))
        let tiny = CGRect(x: 0, y: 0, width: 10, height: 10)
        #expect(tiny.contains(EdgeDockLayout.overviewAnchor(in: tiny, flipped: true, size: size)))
    }
}
