import AppKit

@MainActor
final class AimsAppDelegate: NSObject, NSApplicationDelegate {
    let model = UsageModel()
    let overview = UsageOverviewController()
    let status = UsageStatusItemController()
    let dock = EdgeDockController()
    let reminders = ResetReminderNotifier()
    private let analyticsMonitor = AnalyticsMonitor()
    private var refreshTask: Task<Void, Never>?

    func applicationDidFinishLaunching(_ notification: Notification) {
        model.restoreDockIcon(apply: Self.applyDockIcon)
        ProviderAssets.prepare()
        model.updater.start()
        overview.start(model: model) { [weak self] source in
            switch source {
            case .menuBar: self?.status.anchor
            case .dock: self?.dock.overviewAnchor
            case .demo: nil
            }
        }
        status.start(model: model) { [weak self] in self?.toggleOverview(from: .menuBar) }
        dock.start(
            model: model, openOverview: { [weak self] in self?.showOverview(from: .dock) },
            closeOverview: { [weak self] in self?.overview.close() })
        reminders.start()
        model.presentationDidChange = { [weak self] in
            self?.dock.update()
            self?.overview.reposition()
            self?.updateReminders()
        }
        model.dockVisibilityDidChange = { [weak self] visible in
            self?.dock.setVisible(visible)
        }
        model.dockConfigurationDidChange = { [weak self] in
            self?.dock.configurationChanged()
            self?.overview.reposition()
        }
        model.dockPositionDidChange = { [weak self] in
            self?.dock.positionChanged()
            self?.overview.reposition()
        }
        model.dockBehaviorDidChange = { [weak self] in self?.dock.update() }
        refreshTask = Task { await model.run() }
        analyticsMonitor.start(model)
        let firstLaunch = !UserDefaults.standard.bool(forKey: "hasLaunched")
        let pinned = UserDefaults.standard.bool(forKey: "edgePanelVisible")
        if model.fixtureURL == nil {
            Task {
                await model.health.refresh()
                guard !Task.isCancelled, model.health.report != nil || model.health.error != nil else { return }
                UserDefaults.standard.set(true, forKey: "hasLaunched")
                guard !model.overviewPresentation.isVisible, !model.settingsOpened else { return }
                if model.shouldPresentGuide(firstLaunch: firstLaunch, pinned: pinned) {
                    model.requestedSettingsSection = .welcome
                    if !openSettingsWindow() { overview.show(from: .menuBar) }
                } else if model.isDemo && !pinned && firstLaunch {
                    _ = openSettingsWindow()
                    showOverview(from: .demo)
                }
            }
        }
        if pinned {
            overview.restorePinned()
        } else if model.fixtureURL != nil {
            showOverview(from: .dock)
        }
    }

    private func openSettingsWindow() -> Bool {
        NSApp.activate()
        if let appMenu = NSApp.mainMenu?.items.first?.submenu,
            let settings = appMenu.items.firstIndex(where: {
                $0.keyEquivalent == "," && $0.keyEquivalentModifierMask == .command
            })
        {
            appMenu.performActionForItem(at: settings)
            return true
        }
        return false
    }

    private func updateReminders() {
        // Example resets are visible in the preview, but must never schedule system notifications.
        guard model.fixtureURL == nil, let snapshot = model.snapshot else { return }
        let titles = Dictionary(
            snapshot.providers.map { ($0.id, ProviderStyle.title($0)) }, uniquingKeysWith: { first, _ in first })
        reminders.update(snapshot, providerTitles: titles)
    }

    func toggleOverview(from source: UsageOverviewSource) {
        dock.closePeek()
        overview.toggle(from: source)
        if model.overviewPresentation.isVisible { refreshHealth() }
    }

    func showOverview(from source: UsageOverviewSource) {
        dock.closePeek()
        overview.show(from: source)
        refreshHealth()
    }

    private func refreshHealth() {
        guard model.fixtureURL == nil else { return }
        Task { await model.health.refresh() }
    }

    func applicationDidBecomeActive(_ notification: Notification) {
        if model.health.report?.profileCount == 0 && !model.setupSkipped { refreshHealth() }
    }

    static func applyDockIcon(_ visible: Bool) -> Bool {
        let policy: NSApplication.ActivationPolicy = visible ? .regular : .accessory
        if NSApp.activationPolicy() == policy { return true }
        let window = NSApp.keyWindow
        guard NSApp.setActivationPolicy(policy) else { return false }
        if let window, window.isVisible {
            DispatchQueue.main.async {
                if window.isVisible {
                    NSApp.activate()
                    window.makeKeyAndOrderFront(nil)
                }
            }
        }
        return true
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        if sender.activationPolicy() == .regular && openSettingsWindow() { return false }
        if !flag && !model.overviewPresentation.isVisible { showOverview(from: .menuBar) }
        return true
    }

    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        overview.prepareForTermination()
        status.stop()
        dock.shutdown()
        analyticsMonitor.stop()
        refreshTask?.cancel()
        Task {
            await model.shutdown()
            sender.reply(toApplicationShouldTerminate: true)
        }
        return .terminateLater
    }
}

@MainActor
final class AnalyticsMonitor: NSObject {
    private let center: NotificationCenter
    private weak var model: UsageModel?
    private var periodic: Task<Void, Never>?
    private var wake: Task<Void, Never>?

    init(center: NotificationCenter = NSWorkspace.shared.notificationCenter) {
        self.center = center
    }

    func start(_ model: UsageModel) {
        guard periodic == nil else { return }
        self.model = model
        center.addObserver(self, selector: #selector(didWake), name: NSWorkspace.didWakeNotification, object: nil)
        periodic = Task { await model.analytics.monitor(model) }
    }

    @objc private func didWake(_ notification: Notification) {
        guard wake == nil, let model else { return }
        wake = Task { [weak self] in
            await model.analytics.refreshVisible(model)
            self?.wake = nil
        }
    }

    func stop() {
        center.removeObserver(self)
        periodic?.cancel()
        periodic = nil
        wake?.cancel()
        wake = nil
        model = nil
    }
}
