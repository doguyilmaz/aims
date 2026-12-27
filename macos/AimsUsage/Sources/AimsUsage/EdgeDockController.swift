import AppKit
import SwiftUI

@MainActor
final class EdgeDockController: NSObject {
    private var dock: UsagePanel?
    private var dockHostingView: NSHostingView<AnyView>?
    private var handle: UsagePanel?
    private var peek: UsagePanel?
    private var peekHostingView: UsageRoundedHostingView?
    private weak var model: UsageModel?
    // Only used to detect changes; every layout resolves fresh display geometry.
    private var configuredDisplay: DockDisplay?
    private var peekHeight: CGFloat = 240
    private let pointerMonitor = EdgeDockPointerMonitor()
    private let options = DockOptionsController()
    private var openOverview: (@MainActor () -> Void)?
    private var closeOverview: (@MainActor () -> Void)?
    private var expanded = false
    private var hasPresented = false
    private var presentationGeneration = 0
    private var shuttingDown = false
    private var hoverIntent: EdgeDockHoverIntent = .ready
    private var hideTask: Task<Void, Never>?

    func start(
        model: UsageModel, openOverview: @escaping @MainActor () -> Void,
        closeOverview: @escaping @MainActor () -> Void
    ) {
        self.model = model
        model.dockDidScroll = { [weak self] in self?.positionPeek() }
        self.openOverview = openOverview
        self.closeOverview = closeOverview
        options.visibilityDidChange = { [weak self] in
            guard let self else { return }
            self.model?.holdOrder(.options, self.options.isPresented)
            self.pointerChanged(animated: false)
        }
        dock = makePanel(title: "Aims Edge Dock")
        // Pointer-only Dock actions must not steal keyboard focus from the active app.
        dock?.becomesKeyOnlyIfNeeded = true
        handle = makePanel(title: "Aims Dock edge marker")
        handle?.hasShadow = false
        NotificationCenter.default.addObserver(
            self, selector: #selector(screenChanged),
            name: NSApplication.didChangeScreenParametersNotification, object: nil)
        update()
    }

    private var currentDisplay: DockDisplay? {
        model?.edgeDockDisplay.resolve(in: DockDisplay.connected())
    }

    private func configureContent(in frame: CGRect) {
        guard let dock, let model, let openOverview else { return }
        let root = AnyView(
            EdgeDockView(
                model: model, maximumHeight: max(0, frame.height - 16),
                hoverProvider: { [weak self] id in self?.present(id, pin: false) },
                selectProvider: { [weak self] id in self?.present(id, pin: true) },
                openOverview: { [weak self] in
                    self?.options.close()
                    self?.closePeek()
                    openOverview()
                },
                showOptions: { [weak self] id, point in self?.showOptions(for: id, at: point) }))
        if let dockHostingView {
            dockHostingView.rootView = root
        } else {
            let host = NSHostingView(rootView: root)
            host.sizingOptions = []
            dockHostingView = host
            dock.setDockContent(host)
        }
        handle?.setDockContent(NSHostingView(
            rootView: EdgeDockHandleView(
                side: model.edgeDockSide, style: model.edgeDockMarkerStyle, size: model.edgeDockSize,
                horizontal: model.edgeDockStyle.horizontal,
                reveal: { [weak self] in self?.reveal() }).dockPresentation(model)))
    }

    var overviewAnchor: UsageOverviewAnchor? {
        guard let model, model.edgeDockEnabled, let view = dockHostingView else { return nil }
        return UsageOverviewAnchor(
            view: view,
            rect: model.dockMetrics.overview(in: view.bounds, flipped: view.isFlipped, side: model.edgeDockSide),
            edge: model.edgeDockStyle.horizontal
                ? (model.edgeDockFloating && model.edgeDockLift > 0.5 ? .minY : .maxY)
                : model.edgeDockSide == .right ? .minX : .maxX)
    }

    func positionChanged() {
        if let model, model.edgeDockStyle.horizontal {
            if model.movingStrip, let dock, let screen = configuredDisplay?.visibleFrame {
                // Keep expensive display discovery and SwiftUI hosting changes off the drag path.
                let target = model.dockFrame(in: screen)
                dock.setFrameOrigin(target.origin)
                if model.dockPeekPinned { positionPeek() } else { dismissPeek() }
                return
            }
            if model.dockPeekPinned {
                configurePeekContent()
            } else {
                dismissPeek()
            }
        }
        update()
    }

    func configurationChanged() {
        options.close()
        configuredDisplay = nil
        update()
    }

    func setVisible(_ visible: Bool) {
        if visible && !shuttingDown {
            update()
        } else {
            model?.finishStripMove()
            presentationGeneration += 1
            cancelHide()
            hasPresented = false
            expanded = false
            hoverIntent = .ready
            options.close()
            dismissPeek()
            pointerMonitor.stop()
            model?.holdOrder(.dock, false)
            dock?.orderOut(nil)
            handle?.orderOut(nil)
        }
    }

    func update() {
        guard !shuttingDown, let model, let dock else { return }
        let displays = DockDisplay.connected()
        if model.dockDisplays != displays { model.dockDisplays = displays }
        guard let display = model.edgeDockDisplay.resolve(in: displays) else {
            configuredDisplay = nil
            setVisible(false)
            return
        }
        guard model.edgeDockEnabled else {
            setVisible(false)
            return
        }
        let frame = display.visibleFrame
        if configuredDisplay != display {
            configuredDisplay = display
            options.close()
            configureContent(in: frame)
            configurePeekContent()
        }
        let dockFrame = model.dockFrame(in: frame)
        dock.setFrame(dockFrame, display: true)
        handle?.setFrame(
            EdgeDockLayout.handleFrame(
                for: dockFrame, side: model.edgeDockSide, marker: model.edgeDockMarkerStyle,
                size: model.edgeDockSize, horizontal: model.edgeDockStyle.horizontal,
                screen: frame, edgeGap: model.dockMetrics.edgeGap), display: true)
        if let id = model.dockTile {
            if let tile = model.dockTiles.current(id) {
                if tile.id != id { model.dockTile = tile.id }
            } else {
                dismissPeek()
            }
        }
        if let id = options.providerID, !model.displayProviders.contains(where: { $0.id == id }) {
            options.close()
        }
        positionPeek()
        reconcileMonitors()
        pointerChanged(animated: false)
    }

    func closePeek() {
        dismissPeek()
        reconcileMonitors()
        pointerChanged()
    }

    private func dismissPeek() {
        guard model?.dockProvider != nil || model?.dockPeekPinned == true || peek?.isVisible == true else { return }
        peek?.orderOut(nil)
        // Discard the popover's SwiftUI state before showing this provider again.
        peek?.contentView = nil
        peekHostingView = nil
        model?.dockProvider = nil
        resizeAdaptive()
        model?.dockPeekPinned = false
    }

    func shutdown() {
        shuttingDown = true
        NotificationCenter.default.removeObserver(self)
        setVisible(false)
    }

    private func reveal() {
        guard !shuttingDown, model?.edgeDockEnabled == true else { return }
        setExpanded(true, animated: true)
    }

    private func present(_ id: DockTile.ID, pin: Bool) {
        guard !shuttingDown, let model, model.edgeDockEnabled else { return }
        if !pin {
            guard expanded, dock?.isVisible == true, hoverIntent.acceptsHover(at: approachPoint(model)) else { return }
        }
        defer { if pin { hoverIntent = .ready } }
        if options.isPresented {
            if !pin { return }
            options.close()
        }
        if model.overviewPresentation.isVisible {
            if !pin { return }
            closeOverview?()
        }
        if !pin && model.dockPeekPinned { return }
        if model.dockTile == id {
            if pin { togglePeekPin() }
            return
        }
        let firstHover = model.dockProvider == nil
        model.dockTile = id
        if firstHover { resizeAdaptive() }
        setExpanded(true, animated: true)
        if peek == nil {
            peek = makePanel(title: "Aims provider details")
            peek?.onCancel = { [weak self] in self?.closePeek() }
        }
        guard let peek else { return }
        configurePeekContent()
        positionPeek()
        presentPeek(peek, pinned: pin)
        reconcileMonitors()
    }

    private func resizeAdaptive() {
        guard let model, model.edgeDockStyle == .adaptive, !model.edgeDockExpanded,
              let dock, let screen = configuredDisplay?.visibleFrame else { return }
        let target = model.dockFrame(in: screen)
        if dock.isVisible && !model.edgeDockReduceMotion && !NSWorkspace.shared.accessibilityDisplayShouldReduceMotion {
            NSAnimationContext.runAnimationGroup { context in
                context.duration = 0.18
                context.timingFunction = CAMediaTimingFunction(name: .easeOut)
                dock.animator().setFrame(target, display: true)
            }
        } else {
            dock.setFrame(target, display: true)
        }
    }

    private func presentPeek(_ peek: UsagePanel, pinned: Bool) {
        model?.dockPeekPinned = pinned
        peek.keyEligible = pinned
        if pinned {
            peek.presentForInteraction()
        } else {
            if peek.isKeyWindow { peek.orderOut(nil) }
            peek.orderFrontRegardless()
        }
    }

    private func togglePeekPin() {
        guard let model, let peek else { return }
        presentPeek(peek, pinned: !model.dockPeekPinned)
        pointerChanged()
    }

    private func configurePeekContent() {
        guard let peek, let model, let id = model.dockProvider,
            let frame = currentDisplay?.visibleFrame
        else { return }
        let maximum: CGFloat
        if model.edgeDockStyle.horizontal {
            let target = model.dockFrame(in: frame)
            let space = EdgeDockLayout.stripPanelSpace(in: frame, dock: target, gap: model.edgeDockSize.peekGap)
            maximum = max(0, space - model.edgeDockSize.peekChromeHeight)
        } else {
            maximum = EdgeDockLayout.peekMaximumBodyHeight(in: frame, size: model.edgeDockSize)
        }
        let root = AnyView(
            ProviderPeekView(
                model: model, providerID: id,
                width: EdgeDockLayout.peekWidth(in: frame, size: model.edgeDockSize), maximumBodyHeight: maximum,
                close: { [weak self] in self?.closePeek() },
                togglePin: { [weak self] in self?.togglePeekPin() },
                heightDidChange: { [weak self] height in
                    self?.peekHeight = height
                    self?.positionPeek()
                }
            ).id(id))
        if let peekHostingView {
            peekHostingView.cornerRadius = model.edgeDockSize.peekCornerRadius
            peekHostingView.rootView = root
        } else {
            let host = UsageRoundedHostingView(
                rootView: root, cornerRadius: model.edgeDockSize.peekCornerRadius)
            peekHostingView = host
            peek.setDockContent(host)
        }
    }

    private func positionPeek() {
        guard let peek, let model, let frame = configuredDisplay?.visibleFrame,
            let id = model.dockTile
        else { return }
        let layout = model.dockTiles
        guard let index = layout.index(of: id) else { return }
        // Use the final frame even while Bloom is animating into place.
        let target = layout.metrics.frame(
            in: frame, count: layout.slotCount, side: model.edgeDockSide, position: model.edgeDockPosition)
        peek.setFrame(
            EdgeDockLayout.peekFrame(
                in: frame, dock: target, side: model.edgeDockSide, size: model.edgeDockSize,
                providerIndex: index, height: peekHeight, metrics: layout.metrics, scrollOffset: model.dockScrollOffset), display: true)
    }

    private func reconcileMonitors() {
        guard !shuttingDown, let model, model.edgeDockEnabled else {
            pointerMonitor.stop()
            return
        }
        if (model.edgeDockAutoHide && !model.edgeDockPinned) || model.dockProvider != nil {
            pointerMonitor.start { [weak self] in self?.pointerChanged() }
        } else {
            pointerMonitor.stop()
        }
    }

    private func pointerChanged(animated: Bool = true, afterHideDelay: Bool = false) {
        guard !shuttingDown, let model, model.edgeDockEnabled, !model.movingStrip, let dock, let handle else { return }
        let point = NSEvent.mouseLocation
        let peekFrame = peek?.isVisible == true ? peek.map(Self.interactionRegion(of:)) : nil
        let inside = EdgeDockVisibility.contains(point, dock: dock.frame, peek: peekFrame, activation: handle.frame)
        let visible = EdgeDockVisibility.shouldReveal(
            autoHide: model.edgeDockAutoHide, expanded: expanded || dock.isVisible,
            pinned: model.dockPeekPinned && peek?.isVisible == true,
            dockPinned: model.edgeDockPinned,
            optionsPresented: options.isPresented || model.overviewPresentation.holdsDockOpen,
            pointer: point,
            dock: dock.frame, peek: peekFrame, activation: handle.frame)
        if visible {
            cancelHide()
        } else if expanded && !afterHideDelay {
            scheduleHide()
            return
        }
        if !model.dockPeekPinned && !options.isPresented && !inside { dismissPeek() }
        setExpanded(visible, animated: animated)
        reconcileMonitors()
    }

    /// Slipping past the edge on the way to a control must not close the Dock.
    private func scheduleHide() {
        guard hideTask == nil else { return }
        hideTask = Task { [weak self] in
            try? await Task.sleep(for: EdgeDockVisibility.hideDelay)
            guard !Task.isCancelled, let self else { return }
            hideTask = nil
            pointerChanged(afterHideDelay: true)
        }
    }

    private func cancelHide() {
        hideTask?.cancel()
        hideTask = nil
    }

    /// The peek plus visible child windows (info/reset popovers), so a transient
    /// popover can be reached and used without pinning the peek.
    private static func interactionRegion(of peek: NSWindow) -> CGRect {
        EdgeDockVisibility.region(
            peek: peek.frame, children: (peek.childWindows ?? []).filter(\.isVisible).map(\.frame))
    }

    private func showOptions(for tile: DockTile.ID?, at point: CGPoint?) {
        guard let model, let dock, model.edgeDockEnabled,
            let frame = currentDisplay?.visibleFrame
        else { return }
        let layout = model.dockTiles
        let index = tile.flatMap(layout.index)
        if tile != nil && index == nil { return }
        let anchor = layout.metrics.anchor(in: dock.frame, index: index ?? 0, scrollOffset: model.dockScrollOffset)
        let anchorY = index == nil ? dock.frame.minY + model.edgeDockSize.contentInset + 10 : anchor.y
        if !model.dockPeekPinned { dismissPeek() }
        options.show(
            model: model, providerID: tile?.providerID, dock: dock.frame, side: model.edgeDockSide,
            screen: frame, pointerY: point?.y ?? anchorY,
            bottomX: model.edgeDockStyle.horizontal ? point?.x ?? anchor.x : nil,
            openOverview: { [weak self] in
                self?.closePeek()
                self?.openOverview?()
            })
    }

    private func approachPoint(_ model: UsageModel) -> CGPoint {
        let mouse = NSEvent.mouseLocation
        return model.edgeDockStyle.horizontal ? CGPoint(x: mouse.y, y: mouse.x) : mouse
    }

    private func setExpanded(_ visible: Bool, animated: Bool) {
        guard let dock, let handle else { return }
        let automaticEntry = model?.edgeDockAutoHide == true && model?.edgeDockPinned != true
        if !visible || !automaticEntry { hoverIntent = .ready }
        guard !hasPresented || expanded != visible else { return }
        if visible && automaticEntry, let model {
            hoverIntent = .awaitingEntry(anchorX: approachPoint(model).x, side: model.edgeDockStyle.horizontal ? .left : model.edgeDockSide)
        }
        hasPresented = true
        expanded = visible
        presentationGeneration += 1
        let generation = presentationGeneration
        let keyboard = NSApp.currentEvent?.type == .keyDown || NSApp.currentEvent?.type == .keyUp
        let animate = animated && model?.edgeDockReduceMotion != true && !keyboard && !NSWorkspace.shared.accessibilityDisplayShouldReduceMotion
        if visible {
            handle.orderOut(nil)
            if animate && !dock.isVisible { dock.alphaValue = 0 }
            dock.orderFrontRegardless()
            if animate {
                NSAnimationContext.runAnimationGroup { context in
                    context.duration = 0.16
                    dock.animator().alphaValue = 1
                }
            } else {
                dock.alphaValue = 1
            }
        } else {
            handle.orderFrontRegardless()
            if animate && dock.isVisible {
                NSAnimationContext.runAnimationGroup { context in
                    context.duration = 0.12
                    dock.animator().alphaValue = 0
                } completionHandler: { [weak self] in
                    DispatchQueue.main.async {
                        guard let self, self.presentationGeneration == generation else { return }
                        self.dock?.orderOut(nil)
                        self.dock?.alphaValue = 1
                    }
                }
            } else {
                dock.orderOut(nil)
                dock.alphaValue = 1
            }
        }
    }

    @objc private func screenChanged() {
        options.close()
        update()
    }

    private func makePanel(title: String) -> UsagePanel {
        let panel = UsagePanel(
            contentRect: .zero, styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: false)
        panel.title = title
        panel.isOpaque = false
        panel.backgroundColor = .clear
        panel.hasShadow = UsagePanel.castsWindowShadow
        panel.isFloatingPanel = true
        panel.level = .floating
        panel.hidesOnDeactivate = false
        panel.isReleasedWhenClosed = false
        panel.acceptsMouseMovedEvents = true
        panel.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary]
        return panel
    }
}
