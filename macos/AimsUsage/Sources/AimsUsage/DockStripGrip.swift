import AppKit
import SwiftUI

/// Use desktop coordinates throughout a drag. A gesture measured in a moving
/// window feeds its own movement back into the translation.
struct DockStripGrip: NSViewRepresentable {
    let model: UsageModel

    func makeNSView(context: Context) -> Grip { Grip() }
    func updateNSView(_ view: Grip, context: Context) { view.model = model }

    final class Grip: NSView {
        weak var model: UsageModel?
        private var grab: CGPoint?

        override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true }

        override func resetCursorRects() {
            addCursorRect(bounds, cursor: .openHand)
        }

        override func mouseDown(with event: NSEvent) {
            grab = event.locationInWindow
            NSCursor.closedHand.set()
        }

        override func mouseDragged(with event: NSEvent) { move(event, save: false) }

        override func mouseUp(with event: NSEvent) {
            if model?.movingStrip == true { move(event, save: true) }
            grab = nil
            NSCursor.openHand.set()
        }

        override func viewWillMove(toWindow newWindow: NSWindow?) {
            if newWindow == nil, let model, model.movingStrip {
                model.moveStrip(to: CGPoint(x: model.edgeDockPosition, y: model.edgeDockLift), save: true)
                grab = nil
            }
            super.viewWillMove(toWindow: newWindow)
        }

        private func move(_ event: NSEvent, save: Bool) {
            guard let grab, let window, let screen = window.screen?.visibleFrame,
                  let model, model.edgeDockStyle.horizontal else { return }
            let point = window.convertPoint(toScreen: event.locationInWindow)
            let origin = CGPoint(x: point.x - grab.x, y: point.y - grab.y)
            let position = model.dockMetrics.stripPosition(origin: origin, size: window.frame.size, in: screen)
            model.moveStrip(to: position, save: save)
        }
    }
}
