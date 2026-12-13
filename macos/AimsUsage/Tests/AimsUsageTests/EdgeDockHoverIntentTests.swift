import AppKit
import Testing

@testable import AimsUsage

@Test @MainActor func aRevealedDockIgnoresStationaryPointersAndContinuedApproachToTheScreenEdge() {
    var intent = EdgeDockHoverIntent.awaitingEntry(anchorX: -40, side: .right)
    // Entering the marker, continuing toward the edge and vertical drift must not open a card.
    for point in [CGPoint(x: -40, y: 350), CGPoint(x: -20, y: 350), CGPoint(x: -20, y: 380), CGPoint(x: -22, y: 380)] {
        let accepted = intent.acceptsHover(at: point)
        #expect(!accepted)
    }
    let entered = intent.acceptsHover(at: CGPoint(x: -24, y: 380))
    #expect(entered)
    // Once entered intentionally, moving between providers has no further movement threshold.
    let continued = intent.acceptsHover(at: CGPoint(x: -24, y: 381))
    #expect(continued)
}

@Test @MainActor func intentionalEntryMirrorsWithTheEdgeAndWorksWithinTheSameProvider() {
    for side in EdgeDockSide.allCases {
        let origin: CGFloat = side == .right ? 3420 : -1900
        let direction: CGFloat = side == .right ? -1 : 1
        var intent = EdgeDockHoverIntent.awaitingEntry(anchorX: origin, side: side)
        let stationary = intent.acceptsHover(at: CGPoint(x: origin, y: -300))
        let jitter = intent.acceptsHover(at: CGPoint(x: origin + 3 * direction, y: -300))
        #expect(!stationary && !jitter)
        let entered = intent.acceptsHover(at: CGPoint(x: origin + 4 * direction, y: -300))
        #expect(entered)
    }
}

@Test @MainActor func normalHoverAndExplicitClicksNeedNoRevealMovement() {
    var intent = EdgeDockHoverIntent.ready
    let point = CGPoint(x: 100, y: 200)
    let first = intent.acceptsHover(at: point)
    let repeated = intent.acceptsHover(at: point)
    #expect(first && repeated)
    intent = .awaitingEntry(anchorX: point.x, side: .right)
    let stationary = intent.acceptsHover(at: point)
    #expect(!stationary)
    intent = .ready  // always-visible/pinned Dock or an explicit provider click
    let explicit = intent.acceptsHover(at: point)
    #expect(explicit)
    intent = .awaitingEntry(anchorX: point.x, side: .right)  // a later reveal starts its own entry
    let revealedAgain = intent.acceptsHover(at: point)
    #expect(!revealedAgain)
}

@Test @MainActor func dockOwnsItsCursorWithoutTakingKeyboardFocus() throws {
    _ = NSApplication.shared
    let panel = UsagePanel(contentRect: .zero, styleMask: [.nonactivatingPanel, .borderless],
                           backing: .buffered, defer: false)
    panel.isReleasedWhenClosed = false
    defer { panel.close() }
    panel.keyEligible = false
    for _ in 0..<2 {
        let view = NSView()
        panel.setDockContent(view)
        let areas = view.trackingAreas.filter { $0.options.contains(.cursorUpdate) }
        #expect(areas.count == 1)
        let area = try #require(areas.first)
        #expect(area.options.contains([.activeAlways, .cursorUpdate, .inVisibleRect, .mouseEnteredAndExited]))
        let owner = try #require(area.owner as? NSResponder)
        let event = try #require(NSEvent.enterExitEvent(with: .cursorUpdate, location: .zero, modifierFlags: [],
            timestamp: 0, windowNumber: panel.windowNumber, context: nil, eventNumber: 0, trackingNumber: 0, userData: nil))
        let previous = NSCursor.current
        defer { previous.set() }
        let entry = try #require(NSEvent.enterExitEvent(with: .mouseEntered, location: .zero, modifierFlags: [],
            timestamp: 0, windowNumber: panel.windowNumber, context: nil, eventNumber: 0, trackingNumber: 0, userData: nil))
        NSCursor.iBeam.set()
        owner.mouseEntered(with: entry)
        #expect(NSCursor.current === NSCursor.arrow)
        NSCursor.iBeam.set()
        owner.cursorUpdate(with: event)
        #expect(NSCursor.current === NSCursor.arrow)
        #expect(!panel.canBecomeKey && !panel.isKeyWindow)
    }
}
