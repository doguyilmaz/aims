import Foundation

enum EdgeDockVisibility {
    static let hideDelay: Duration = .milliseconds(400)

    static func shouldReveal(
        autoHide: Bool, expanded: Bool, pinned: Bool, dockPinned: Bool = false, optionsPresented: Bool = false,
        pointer: CGPoint,
        dock: CGRect, peek: CGRect?, activation: CGRect
    ) -> Bool {
        if !autoHide || pinned || dockPinned || optionsPresented { return true }
        if !expanded { return activation.contains(pointer) }
        return contains(pointer, dock: dock, peek: peek, activation: activation)
    }

    static func contains(_ pointer: CGPoint, dock: CGRect, peek: CGRect?, activation: CGRect) -> Bool {
        // Bridge just the space between the marker and an open Dock. Keep the
        // original hit target when hidden and the same tolerance toward other apps.
        dock.union(activation).contains(pointer)
            || dock.insetBy(dx: -14, dy: -14).contains(pointer)
            || peek?.insetBy(dx: -14, dy: -14).contains(pointer) == true
    }

    /// Hover region of a peek including attached transient windows such as popovers.
    static func region(peek: CGRect, children: [CGRect]) -> CGRect {
        children.reduce(peek) { $0.union($1) }
    }
}
