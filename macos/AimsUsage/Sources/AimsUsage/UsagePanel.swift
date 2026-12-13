import AppKit

/// A borderless utility panel still needs key focus for menus, popovers and sheets.
final class UsagePanel: NSPanel {
    var onCancel: (@MainActor () -> Void)?

    static var castsWindowShadow: Bool {
        if #available(macOS 26.0, *) { return false }
        return true
    }

    /// Glass renders darker in a key window, so a hover-only surface opts out of key status
    /// to keep its look stable while popovers open and close above it.
    var keyEligible = true
    override var canBecomeKey: Bool { keyEligible }
    override var canBecomeMain: Bool { false }

    private final class DockCursor: NSResponder {
        // An inactive panel can receive mouseEntered without a cursorUpdate.
        override func mouseEntered(with event: NSEvent) { NSCursor.arrow.set() }
        override func cursorUpdate(with event: NSEvent) { NSCursor.arrow.set() }
    }
    private let dockCursor = DockCursor()

    /// The Dock can appear over a text editor without becoming key. Ask
    /// AppKit to update the cursor even when another app retains focus.
    func setDockContent(_ view: NSView) {
        contentView = view
        view.addTrackingArea(NSTrackingArea(
            rect: .zero, options: [.activeAlways, .inVisibleRect, .cursorUpdate, .mouseEnteredAndExited],
            owner: dockCursor, userInfo: nil))
    }

    func presentForInteraction() {
        let pointerOpening = UsagePointerFocus.isPointerEvent
        makeKeyAndOrderFront(nil)
        UsagePointerFocus.clear(in: self, pointerInitiated: pointerOpening)
    }

    override func cancelOperation(_ sender: Any?) {
        if let onCancel { onCancel() } else { super.cancelOperation(sender) }
    }
}
