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

    func presentForInteraction() {
        let pointerOpening = UsagePointerFocus.isPointerEvent
        makeKeyAndOrderFront(nil)
        UsagePointerFocus.clear(in: self, pointerInitiated: pointerOpening)
    }

    override func cancelOperation(_ sender: Any?) {
        if let onCancel { onCancel() } else { super.cancelOperation(sender) }
    }
}
