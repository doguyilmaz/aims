import AppKit
import SwiftUI

@MainActor
final class UsageOverviewController: NSObject, NSPopoverDelegate, NSWindowDelegate {
    private let popover = NSPopover()
    private weak var model: UsageModel?
    private var resolveAnchor: (@MainActor (UsageOverviewSource) -> UsageOverviewAnchor?)?
    private var panel: UsagePanel?
    private var host: UsageOverviewHostingController? {
        if let panel { return panel.contentViewController as? UsageOverviewHostingController }
        return popover.contentViewController as? UsageOverviewHostingController
    }
    private var desiredHeight: CGFloat = 420
    private var configuration = 0
    private var nativeClosing = false
    private var isTerminating = false
    private var pointerOpening = false

    func start(model: UsageModel, anchors: @escaping @MainActor (UsageOverviewSource) -> UsageOverviewAnchor?) {
        self.model = model
        resolveAnchor = anchors
        popover.delegate = self
        NotificationCenter.default.addObserver(
            self, selector: #selector(screenChanged), name: NSApplication.didChangeScreenParametersNotification,
            object: nil)
    }

    func toggle(from source: UsageOverviewSource) {
        guard let model, !focusSheetIfPresent() else { return }
        pointerOpening = UsagePointerFocus.isPointerEvent
        let source = source == .dock && !model.edgeDockEnabled ? .menuBar : source
        model.overviewPresentation.toggle(
            from: source, pinnedWhenOpening: UserDefaults.standard.bool(forKey: "edgePanelVisible"))
        if case .closing(_, nil) = model.overviewPresentation {
            UserDefaults.standard.set(false, forKey: "edgePanelVisible")
        }
        drive()
    }

    func restorePinned() {
        guard let model, !model.overviewPresentation.isVisible else { return }
        pointerOpening = true
        let source: UsageOverviewSource = model.edgeDockEnabled ? .dock : .menuBar
        model.overviewPresentation = .presented(UsageOverviewRequest(source: source, pinned: true))
        drive()
    }

    func show(from source: UsageOverviewSource) {
        guard let model, !focusSheetIfPresent() else { return }
        pointerOpening = UsagePointerFocus.isPointerEvent
        let wasShown = popover.isShown || panel != nil
        let source = source == .dock && !model.edgeDockEnabled ? .menuBar : source
        model.overviewPresentation.show(
            from: source, pinnedWhenOpening: UserDefaults.standard.bool(forKey: "edgePanelVisible"))
        drive()
        if wasShown, case .presented = model.overviewPresentation, !nativeClosing {
            reposition()
            if case .presented = model.overviewPresentation {
                host?.view.window?.makeKeyAndOrderFront(nil)
                UsagePointerFocus.clear(in: host?.view.window, pointerInitiated: pointerOpening)
            }
        }
    }

    func togglePin() {
        guard let model, case .presented = model.overviewPresentation, !focusSheetIfPresent() else { return }
        model.overviewPresentation.togglePin()
        popover.behavior = model.overviewPresentation.isPinned ? .applicationDefined : .transient
        UserDefaults.standard.set(model.overviewPresentation.isPinned, forKey: "edgePanelVisible")
    }

    func close() {
        guard let model, !focusSheetIfPresent() else { return }
        UserDefaults.standard.set(false, forKey: "edgePanelVisible")
        model.overviewPresentation.close()
        drive()
    }

    func prepareForTermination() {
        isTerminating = true
        NotificationCenter.default.removeObserver(self)
        popover.delegate = nil
        popover.close()
        dismissPanel()
    }

    func reposition() {
        guard let model, case .presented(let request) = model.overviewPresentation, !nativeClosing else { return }
        let anchor = resolveAnchor?(request.source)
        guard request.source != .dock || anchor != nil else { return }
        if let anchor, popover.isShown, let frame = anchor.view.window?.screen?.visibleFrame {
            _ = configureContent(in: frame)
            popover.positioningRect = anchor.rect
        } else if anchor == nil, panel != nil, let frame = fallbackVisibleFrame {
            _ = configureContent(in: frame)
        } else if popover.isShown || panel != nil {
            guard host?.view.window?.attachedSheet == nil else { return }
            model.overviewPresentation = .closing(current: request, next: request)
            drive()
        } else {
            drive()
        }
    }

    private func drive() {
        guard !isTerminating, let model else { return }
        switch model.overviewPresentation {
        case .hidden: return
        case .closing:
            if panel != nil {
                dismissPanel()
                model.overviewPresentation.didClose()
                drive()
            } else if popover.isShown && !nativeClosing {
                popover.performClose(nil)
            }
        case .presented(let request):
            guard !popover.isShown, panel == nil, !nativeClosing else { return }
            if let anchor = resolveAnchor?(request.source), let frame = anchor.view.window?.screen?.visibleFrame,
                !anchor.rect.isEmpty, configureContent(in: frame)
            {
                popover.behavior = request.pinned ? .applicationDefined : .transient
                popover.animates = !NSWorkspace.shared.accessibilityDisplayShouldReduceMotion
                popover.show(relativeTo: anchor.rect, of: anchor.view, preferredEdge: anchor.edge)
                return
            }
            if request.source != .dock, let frame = fallbackVisibleFrame, showPanel(in: frame) { return }
            model.overviewPresentation = .hidden
        }
    }

    private var fallbackVisibleFrame: CGRect? {
        // The first screen owns the main menu bar. NSScreen.main follows the key window.
        NSScreen.screens.first?.visibleFrame
    }

    private func showPanel(in frame: CGRect) -> Bool {
        let panel = UsagePanel(
            contentRect: .zero, styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: false)
        panel.title = "Aims Usage"
        panel.isOpaque = false
        panel.backgroundColor = .clear
        panel.hasShadow = UsagePanel.castsWindowShadow
        panel.isFloatingPanel = true
        panel.level = .floating
        panel.hidesOnDeactivate = false
        panel.collectionBehavior = [.moveToActiveSpace, .fullScreenAuxiliary]
        panel.delegate = self
        panel.onCancel = { [weak self] in self?.close() }
        self.panel = panel
        guard configureContent(in: frame) else {
            dismissPanel()
            return false
        }
        panel.makeKeyAndOrderFront(nil)
        UsagePointerFocus.clear(in: panel, pointerInitiated: pointerOpening)
        return true
    }

    private func dismissPanel() {
        guard let panel else { return }
        configuration += 1
        self.panel = nil
        panel.delegate = nil
        panel.orderOut(nil)
    }

    private func configureContent(in frame: CGRect) -> Bool {
        guard let model, !frame.isEmpty else { return false }
        configuration += 1
        let version = configuration
        let width = UsageOverviewLayout.width(in: frame)
        let maximum = UsageOverviewLayout.maximumBodyHeight(in: frame)
        guard width > 0 else { return false }
        let dashboard = UsageDashboard(
            model: model, togglePin: { [weak self] in self?.togglePin() },
            close: { [weak self] in self?.close() }, width: width, maximumBodyHeight: maximum,
            heightDidChange: { [weak self] height in
                guard let self, self.configuration == version else { return }
                self.desiredHeight = height
                if !self.nativeClosing {
                    self.resize(
                        width: width, height: min(height, maximum + UsageOverviewLayout.chromeHeight), in: frame)
                }
            })
        let root =
            panel == nil
            ? AnyView(dashboard)
            : AnyView(dashboard.usagePanelSurface(in: RoundedRectangle(cornerRadius: 16)))
        if let host {
            host.rootView = root
        } else {
            let host = UsageOverviewHostingController(rootView: root)
            host.onCancel = { [weak self] in self?.close() }
            if let panel {
                host.sizingOptions = []
                panel.contentViewController = host
            } else {
                popover.contentViewController = host
            }
        }
        resize(width: width, height: min(desiredHeight, maximum + UsageOverviewLayout.chromeHeight), in: frame)
        return true
    }

    private func resize(width: CGFloat, height: CGFloat, in frame: CGRect) {
        let size = NSSize(width: width, height: max(0, height))
        if let panel {
            let position = UsageOverviewLayout.fallbackFrame(in: frame, size: size)
            if panel.frame != position { panel.setFrame(position, display: true) }
        } else if popover.contentSize != size {
            host?.preferredContentSize = size
            popover.contentSize = size
        }
    }

    func windowDidResignKey(_ notification: Notification) {
        guard let panel, notification.object as? NSWindow === panel, panel.attachedSheet == nil,
            let model, case .presented(let request) = model.overviewPresentation, !request.pinned,
            request.source != .demo
        else { return }
        // A transient dismissal leaves the stored pin preference alone, as with NSPopover.
        model.overviewPresentation.close()
        drive()
    }

    private func focusSheetIfPresent() -> Bool {
        guard let sheet = host?.view.window?.attachedSheet else { return false }
        sheet.makeKeyAndOrderFront(nil)
        return true
    }

    func popoverShouldClose(_ popover: NSPopover) -> Bool { host?.view.window?.attachedSheet == nil }

    func popoverDidShow(_ notification: Notification) {
        guard !isTerminating else { return }
        host?.view.window?.title = "Aims Usage"
        host?.view.window?.makeKey()
        UsagePointerFocus.clear(in: host?.view.window, pointerInitiated: pointerOpening)
    }

    func popoverWillClose(_ notification: Notification) {
        guard !isTerminating else { return }
        nativeClosing = true
        model?.overviewPresentation.willClose()
    }

    func popoverDidClose(_ notification: Notification) {
        guard !isTerminating else { return }
        nativeClosing = false
        model?.overviewPresentation.didClose()
        drive()
    }

    @objc private func screenChanged() {
        if model?.overviewPresentation.isVisible == false && UserDefaults.standard.bool(forKey: "edgePanelVisible") {
            restorePinned()
        } else {
            reposition()
        }
    }
}
