import AppKit

final class SettingsWindowView: NSView {
    var availableSizeChanged: ((CGSize) -> Void)?

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        NotificationCenter.default.removeObserver(self)
        guard let window else { return }
        NotificationCenter.default.addObserver(self, selector: #selector(screenChanged),
            name: NSWindow.didChangeScreenNotification, object: window)
        NotificationCenter.default.addObserver(self, selector: #selector(screenChanged),
            name: NSApplication.didChangeScreenParametersNotification, object: nil)
        Task { [weak self] in self?.screenChanged() }
    }

    @objc private func screenChanged() {
        guard let screen = window?.screen else { return }
        availableSizeChanged?(screen.visibleFrame.size)
    }

    override func hitTest(_ point: NSPoint) -> NSView? { nil }

    override func layout() {
        super.layout()
        guard let window else { return }
        // SwiftUI finishes configuring Settings chrome after the view attaches to its window.
        // Apply the native window style during layout, without replacing the system glass or its corner geometry.
        let mask: NSWindow.StyleMask = .fullSizeContentView
        if !window.styleMask.contains(mask) { window.styleMask.formUnion(mask) }
        if window.titlebarSeparatorStyle != .none { window.titlebarSeparatorStyle = .none }
        if window.toolbarStyle != .unified { window.toolbarStyle = .unified }
    }
}
