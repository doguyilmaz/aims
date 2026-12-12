import SwiftUI

/// Handle movement in the field editor, where AppKit consumes the arrow keys
/// before a SwiftUI key handler on the enclosing view can see them.
struct SettingsQueryField: NSViewRepresentable {
    @Binding var query: String
    @Binding var focused: Bool
    let move: (Int) -> Void
    let submit: () -> Void
    let cancel: () -> Void

    func makeNSView(context: Context) -> NSTextField {
        let field = NSTextField()
        field.isBordered = false
        field.drawsBackground = false
        field.usesSingleLineMode = true
        field.cell?.isScrollable = true
        field.focusRingType = .none
        field.font = .systemFont(ofSize: NSFont.systemFontSize)
        field.placeholderString = "Search settings"
        field.setAccessibilityLabel("Search settings")
        field.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        field.delegate = context.coordinator
        return field
    }

    func updateNSView(_ field: NSTextField, context: Context) {
        context.coordinator.parent = self
        if field.stringValue != query { field.stringValue = query }
        if focused && field.currentEditor() == nil {
            field.window?.makeFirstResponder(field)
        } else if !focused && field.currentEditor() != nil {
            field.window?.makeFirstResponder(nil)
        }
    }

    func makeCoordinator() -> Coordinator { Coordinator(parent: self) }

    final class Coordinator: NSObject, NSTextFieldDelegate {
        var parent: SettingsQueryField

        init(parent: SettingsQueryField) { self.parent = parent }

        func controlTextDidBeginEditing(_ notification: Notification) { parent.focused = true }
        func controlTextDidEndEditing(_ notification: Notification) { parent.focused = false }

        func controlTextDidChange(_ notification: Notification) {
            guard let field = notification.object as? NSTextField else { return }
            parent.focused = true
            parent.query = field.stringValue
        }

        func control(_ control: NSControl, textView: NSTextView, doCommandBy command: Selector) -> Bool {
            guard !textView.hasMarkedText() else { return false }
            switch command {
            case #selector(NSResponder.cancelOperation(_:)): parent.cancel()
            case #selector(NSResponder.insertNewline(_:)): parent.submit()
            case #selector(NSResponder.moveDown(_:)) where !parent.query.isEmpty: parent.move(1)
            case #selector(NSResponder.moveUp(_:)) where !parent.query.isEmpty: parent.move(-1)
            default: return false
            }
            return true
        }
    }
}
