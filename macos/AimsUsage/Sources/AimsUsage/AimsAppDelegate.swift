import AppKit

@MainActor
final class AimsAppDelegate: NSObject, NSApplicationDelegate {
    let model = UsageModel()
    let overview = UsageOverviewController()
    let status = UsageStatusItemController()
    let dock = EdgeDockController()
    let reminders = ResetReminderNotifier()
    private var analyticsTask: Task<Void, Never>?
    private var refreshTask: Task<Void, Never>?

    func applicationDidFinishLaunching(_ notification: Notification) {
        NSApp.setActivationPolicy(.accessory)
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
            self?.dock.update()
            self?.overview.reposition()
        }
        model.dockBehaviorDidChange = { [weak self] in self?.dock.update() }
        refreshTask = Task { await model.run() }
        analyticsTask = Task { await model.analytics.monitor(model) }
        NSWorkspace.shared.notificationCenter.addObserver(
            self, selector: #selector(didWake), name: NSWorkspace.didWakeNotification, object: nil)
        refreshHealth()
        UserDefaults.standard.set(true, forKey: "hasLaunched")
        if model.isDemo {
            // SwiftUI installs its Settings command as the app finishes launching.
            DispatchQueue.main.async { [weak self] in
                self?.openDemoWindows()
            }
        } else if UserDefaults.standard.bool(forKey: "edgePanelVisible") {
            overview.restorePinned()
        } else if model.fixtureURL != nil {
            showOverview(from: .dock)
        }
    }

    private func openDemoWindows() {
        NSApp.activate()
        if let appMenu = NSApp.mainMenu?.items.first?.submenu,
            let settings = appMenu.items.firstIndex(where: {
                $0.keyEquivalent == "," && $0.keyEquivalentModifierMask == .command
            })
        {
            appMenu.performActionForItem(at: settings)
        }
        showOverview(from: .demo)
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

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        if !flag && !model.overviewPresentation.isVisible { showOverview(from: .menuBar) }
        return true
    }

    @objc private func didWake(_ notification: Notification) {
        Task { await model.analytics.refreshVisible(model) }
    }

    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        overview.prepareForTermination()
        status.stop()
        dock.shutdown()
        NSWorkspace.shared.notificationCenter.removeObserver(self)
        analyticsTask?.cancel()
        refreshTask?.cancel()
        Task {
            await model.shutdown()
            sender.reply(toApplicationShouldTerminate: true)
        }
        return .terminateLater
    }
}
