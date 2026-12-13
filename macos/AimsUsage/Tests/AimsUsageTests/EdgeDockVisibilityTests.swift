import Foundation
import Testing

@testable import AimsUsage

@Test @MainActor func railPinAndOpenMenusHoldTheDockWithoutPinningProviderDetails() {
    let dock = CGRect(x: 1000, y: 200, width: 64, height: 472)
    let activation = EdgeDockLayout.handleFrame(for: dock, side: .right)
    let outside = CGPoint(x: 400, y: 100)
    #expect(
        EdgeDockVisibility.shouldReveal(
            autoHide: true, expanded: true, pinned: false, dockPinned: true,
            pointer: outside, dock: dock, peek: nil, activation: activation))
    #expect(
        EdgeDockVisibility.shouldReveal(
            autoHide: true, expanded: true, pinned: false, optionsPresented: true,
            pointer: outside, dock: dock, peek: nil, activation: activation))
    #expect(
        !EdgeDockVisibility.shouldReveal(
            autoHide: true, expanded: true, pinned: false, dockPinned: false, optionsPresented: false,
            pointer: outside, dock: dock, peek: nil, activation: activation))
}

@Test @MainActor func hiddenDockRevealsOnlyAtItsSelectedEdgeRegion() {
    let screen = CGRect(x: -1512, y: 76, width: 1512, height: 872)
    for side in EdgeDockSide.allCases {
        let dock = EdgeDockLayout.frame(in: screen, providerCount: 6, side: side, size: .mini)
        let activation = EdgeDockLayout.handleFrame(for: dock, side: side)
        let nearEdgeX = side == .left ? screen.minX + 12 : screen.maxX - 12
        #expect(
            EdgeDockVisibility.shouldReveal(
                autoHide: true, expanded: false, pinned: false,
                pointer: CGPoint(x: nearEdgeX, y: dock.midY), dock: dock, peek: nil, activation: activation))
        #expect(
            EdgeDockVisibility.shouldReveal(
                autoHide: true, expanded: false, pinned: false,
                pointer: CGPoint(x: activation.midX, y: activation.midY), dock: dock, peek: nil, activation: activation)
        )
        #expect(
            !EdgeDockVisibility.shouldReveal(
                autoHide: true, expanded: false, pinned: false,
                pointer: CGPoint(x: dock.midX, y: dock.midY), dock: dock, peek: nil, activation: activation))
        #expect(
            !EdgeDockVisibility.shouldReveal(
                autoHide: true, expanded: false, pinned: false,
                pointer: CGPoint(x: activation.midX, y: screen.minY), dock: dock, peek: nil, activation: activation))
    }
}

@Test @MainActor func movingIntoDetailsKeepsDockOpenAndPinningSurvivesPointerExit() {
    let dock = CGRect(x: 1000, y: 200, width: 64, height: 472)
    let peek = CGRect(x: 588, y: 280, width: 400, height: 240)
    let activation = EdgeDockLayout.handleFrame(for: dock, side: .right)
    for point in [CGPoint(x: 1032, y: 300), CGPoint(x: 994, y: 350), CGPoint(x: 700, y: 350)] {
        #expect(
            EdgeDockVisibility.shouldReveal(
                autoHide: true, expanded: true, pinned: false, pointer: point,
                dock: dock, peek: peek, activation: activation))
    }
    let outside = CGPoint(x: 400, y: 100)
    #expect(
        !EdgeDockVisibility.shouldReveal(
            autoHide: true, expanded: true, pinned: false, pointer: outside,
            dock: dock, peek: peek, activation: activation))
    #expect(
        EdgeDockVisibility.shouldReveal(
            autoHide: true, expanded: true, pinned: true, pointer: outside,
            dock: dock, peek: peek, activation: activation))
    #expect(
        EdgeDockVisibility.shouldReveal(
            autoHide: false, expanded: false, pinned: false, pointer: outside,
            dock: dock, peek: nil, activation: activation))
}

@Test @MainActor func peekPopoverExtendsHoverRegionSoItNeedsNoPin() {
    let peek = CGRect(x: 700, y: 300, width: 300, height: 200)
    let popover = CGRect(x: 400, y: 320, width: 290, height: 150)
    let region = EdgeDockVisibility.region(peek: peek, children: [popover])
    #expect(region.contains(CGPoint(x: 450, y: 400)))
    #expect(!peek.contains(CGPoint(x: 450, y: 400)))
    #expect(EdgeDockVisibility.region(peek: peek, children: []) == peek)
}

@MainActor @Test func floatingGapKeepsDockOpenOnlyBetweenMarkerAndDock() {
    let screen = CGRect(x: -1280, y: 70, width: 1280, height: 720)
    for (spacing, standard, mini) in [(EdgeDockSpacing.compact, 10, 8), (.balanced, 16, 12), (.spacious, 20, 16)] {
        for size in EdgeDockSize.allCases {
            let gap = size == .mini ? mini : standard
            for (style, side) in [(EdgeDockStyle.slim, EdgeDockSide.right), (.slim, .left), (.horizontal, .left)] {
                let metrics = DockMetrics(style: style, size: size, wide: false, spacing: spacing)
                #expect(metrics.edgeGap == CGFloat(gap))
                let dock = metrics.frame(in: screen, count: 6, side: side, position: 0.5)
                let handle = EdgeDockLayout.handleFrame(
                    for: dock, side: side, size: size, horizontal: style.horizontal, screen: screen, edgeGap: metrics.edgeGap)
                func at(_ distance: CGFloat) -> CGPoint {
                    if style.horizontal { return CGPoint(x: dock.midX, y: screen.minY + distance) }
                    let x = side == .left ? screen.minX + distance : screen.maxX - distance
                    return CGPoint(x: x, y: dock.midY)
                }
                func shown(_ distance: CGFloat, expanded: Bool) -> Bool {
                    EdgeDockVisibility.shouldReveal(
                        autoHide: true, expanded: expanded, pinned: false, pointer: at(distance),
                        dock: dock, peek: nil, activation: handle)
                }
                #expect(shown(0.5, expanded: false))
                for offset in 0...gap {
                    #expect(shown(CGFloat(offset) + 0.5, expanded: true))
                }
                #expect(!shown(17, expanded: false))
                let depth = style.horizontal ? dock.height : dock.width
                #expect(!shown(CGFloat(gap) + depth + 15, expanded: true))
            }
        }
    }
}
