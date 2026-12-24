import AppKit
import SwiftUI
import UsageCore

struct UsageDashboard: View {
    @Bindable var model: UsageModel
    let togglePin: @MainActor () -> Void
    let close: @MainActor () -> Void
    var width: CGFloat = 400
    var maximumBodyHeight: CGFloat = 1_100
    var heightDidChange: @MainActor (CGFloat) -> Void = { _ in }
    @Environment(\.openSettings) private var openSettings
    @State private var inspection: TrendInspection?
    @State private var editingReminder = false
    @State private var showingReminders = false
    @State private var contentHeight: CGFloat = 320

    var body: some View {
        ScrollViewReader { proxy in
            dashboard(scroll: { proxy.scrollTo("sessions", anchor: .bottom) })
        }
    }

    private func dashboard(scroll: @escaping () -> Void) -> some View {
        VStack(spacing: 0) {
            header(scroll: scroll).frame(height: UsageOverviewLayout.headerHeight)
                .overlay(alignment: .bottom) { Divider() }
            ScrollView {
                content.id(model.configHome).padding(.horizontal, 16).padding(.vertical, 12)
                    .background {
                        GeometryReader { geometry in
                            Color.clear.preference(key: ContentHeightKey.self, value: geometry.size.height)
                        }
                    }
            }
            .frame(height: min(contentHeight, maximumBodyHeight))
            .scrollDisabled(contentHeight <= maximumBodyHeight + 1)
            .scrollIndicators(contentHeight > maximumBodyHeight + 1 ? .automatic : .hidden)
            .scrollBounceBehavior(.basedOnSize)
            footer.frame(height: UsageOverviewLayout.footerHeight)
                .overlay(alignment: .top) { Divider() }
        }
        .onPreferenceChange(ContentHeightKey.self) { value in
            guard value > 0 else { return }
            if abs(contentHeight - value) > 0.5 { contentHeight = value }
            heightDidChange(min(value, maximumBodyHeight) + UsageOverviewLayout.chromeHeight)
        }
        .onChange(of: maximumBodyHeight) {
            heightDidChange(min(contentHeight, maximumBodyHeight) + UsageOverviewLayout.chromeHeight)
        }
        .frame(width: width)
        .sheet(isPresented: $editingReminder) { CustomResetEditor(model: model) }
        .environment(\.usageHistory, model.history)
        .environment(\.inspectableTrends, true)
        .environment(\.allowWrappedInspection, true)
        .onPreferenceChange(TrendInspectionKey.self) { inspection = $0 }
        .onHover { model.holdOrder(.overview, $0) }
        .onDisappear { model.holdOrder(.overview, false) }
    }

    @ViewBuilder private var content: some View {
        let providers = model.displayProviders
        let signInEnds = (model.snapshot?.resetDeadlines ?? []).filter { $0.kind == .signIn }
        VStack(alignment: .leading, spacing: 14) {
            if let report = model.analytics.report, report.Settings.Enabled, report.Today.Records > 0, report.coversToday() {
                Button {
                    Task { await model.analytics.focus("", in: model, period: 1) }
                    model.requestedSettingsSection = .analytics
                    showSettings()
                } label: {
                    HStack {
                        Label("Today", systemImage: "chart.bar.xaxis")
                        Spacer()
                        Text(report.overviewActivity)
                        Image(systemName: "chevron.right").font(.caption)
                    }.foregroundStyle(.secondary).font(.callout).contentShape(Rectangle())
                }.buttonStyle(.plain).help("Local token activity. Ready counts Claude and Codex accounts with fresh available quota.")
            }
            if let error = model.error { notice(error) }
            if let error = model.snapshot?.customResetsError { notice(error) }
            let setup = model.health.report.flatMap { report in
                report.showsSetup(skipped: model.setupSkipped, isPreview: model.fixtureURL != nil,
                    inProgress: model.setupInProgress) ? report : nil
            }
            if let report = setup {
                SetupCard(model: model, report: report) {
                    model.requestedSettingsSection = .welcome
                    showSettings()
                }
            }
            if model.snapshot != nil && providers.isEmpty {
                if setup == nil { NoVisibleProvidersView(model: model) }
            } else if model.snapshot != nil && (setup == nil || providers.contains(where: { !$0.rows.isEmpty })) {
                VStack(spacing: maximumBodyHeight < 850 ? 7 : 10) {
                    ForEach(providers) { provider in
                        CompactProviderCard(
                            provider: provider, valueMode: model.edgeDockValueMode, refreshFailed: model.error != nil,
                            deadlines: signInEnds)
                        if provider.id != providers.last?.id {
                            Divider().opacity(0.7)
                        }
                    }
                }
            } else if setup == nil && model.error != nil {
                ContentUnavailableView(
                    "Usage unavailable", systemImage: "exclamationmark.triangle",
                    description: Text("Check the data folder and aims executable in Settings.")
                )
                .frame(maxWidth: .infinity).padding(.vertical, 30)
            } else if setup == nil {
                HStack(spacing: 10) {
                    ProgressView().controlSize(.small)
                    Text("Reading usage…").foregroundStyle(.secondary)
                }
                .frame(maxWidth: .infinity, minHeight: 96)
            }
            let sessions = model.sessionsModel()
            if !sessions.sessions.isEmpty || sessions.error != nil {
                Divider().opacity(0.7)
                if let error = sessions.error {
                    Text(sessions.sessions.isEmpty ? "Sessions unavailable" : "Showing the last session list")
                        .font(.caption).foregroundStyle(.orange).help(error)
                }
                SessionsSection(sessions: sessions, report: model.analytics.report).id("sessions")
            }
        }
        // Read while the dashboard shows, and not otherwise.
        .task(id: model.overviewPresentation.isVisible) {
            guard model.overviewPresentation.isVisible else { return }
            await model.sessionsModel().watch { await model.analytics.refreshVisible(model) }
        }
    }

    private func header(scroll: @escaping () -> Void) -> some View {
        HStack(spacing: 8) {
            Image(nsImage: AimsBrandMark.menuImage).resizable().scaledToFit()
                .frame(width: 21, height: 18).accessibilityHidden(true)
            Text("aims").font(.system(size: 17, weight: .bold)).tracking(-0.5)
                .foregroundStyle(.primary)
            Spacer(minLength: 8)
            let count = model.sessionsModel().sessions.count
            if count > 0 && contentHeight > maximumBodyHeight + 1 {
                Button(action: scroll) {
                    Label("\(count)", systemImage: "terminal").font(.callout.monospacedDigit())
                        .padding(.horizontal, 7).frame(height: 24).background(.primary.opacity(0.06), in: Capsule())
                }.buttonStyle(.plain).help("Jump to sessions")
                    .accessibilityLabel("Jump to \(count) sessions")
            }
            UsageIconButton(title: "Refresh quotas", icon: .refresh, busy: model.isRefreshing) {
                Task { await model.refresh() }
            }.disabled(model.isRefreshing || model.fixtureURL != nil).help("Refresh quotas without a model prompt")
            UsageIconButton(
                title: model.overviewPresentation.isPinned ? "Unpin overview" : "Pin overview",
                icon: model.overviewPresentation.isPinned ? .pinned : .pin,
                selected: model.overviewPresentation.isPinned, action: togglePin)
            Menu {
                Button(
                    model.edgeDockEnabled ? "Hide Edge Dock" : "Show Edge Dock",
                    systemImage: model.edgeDockSide == .left ? "sidebar.left" : "sidebar.right"
                ) {
                    model.edgeDockEnabled.toggle()
                }
                Button("Add custom reset reminder…") { editingReminder = true }
                    .disabled(
                        model.fixtureURL != nil || model.snapshot?.providers.allSatisfy { $0.rows.isEmpty } != false)
                Button("Analytics…", systemImage: "chart.bar.xaxis") {
                    model.requestedSettingsSection = .analytics
                    showSettings()
                }
                Button("Settings…") { showSettings() }
                Button("Health…", systemImage: model.health.needsAttention ? "circle.fill" : "heart.text.square") {
                    model.requestedSettingsSection = .health
                    showSettings()
                }
                if !model.isDemo {
                    Button("Terminal command…") {
                        model.requestedSettingsSection = .terminal
                        showSettings()
                    }
                }
                if model.updater.isConfigured {
                    CheckForUpdatesButton(updater: model.updater)
                }
                Divider()
                Text(
                    "Aims Usage \(Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "Development")"
                )
                Text(
                    "Build \(Bundle.main.object(forInfoDictionaryKey: "AimsSourceRevision") as? String ?? "development")"
                )
                Button("Quit Aims Usage", role: .destructive) { NSApp.terminate(nil) }.keyboardShortcut("q")
            } label: {
                UsageControlSymbol(icon: .more).frame(width: 24, height: 24).foregroundStyle(.secondary)
                    .overlay(alignment: .topTrailing) {
                        if model.health.needsAttention {
                            Circle().fill(.orange).frame(width: 5, height: 5).padding(2)
                        }
                    }
            }
            .menuStyle(.borderlessButton).menuIndicator(.hidden).frame(width: 24)
            .help("More").accessibilityLabel(model.health.needsAttention ? "More, health needs attention" : "More")
            UsageIconButton(title: "Close overview", icon: .close, action: close)
        }
        .buttonStyle(.borderless).font(.system(size: 13, weight: .medium))
        .padding(.horizontal, 16)
    }

    private func notice(_ message: String) -> some View {
        Label(message, systemImage: "exclamationmark.triangle")
            .font(.system(size: 12)).foregroundStyle(.orange).lineLimit(1).help(message)
            .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var footer: some View {
        HStack(spacing: 6) {
            if let inspection {
                Text(inspection.label).lineLimit(1)
                Text(inspection.point.date, format: .dateTime.day().month().hour().minute())
                Text(inspection.value)
                    .monospacedDigit().fontWeight(.semibold).foregroundStyle(.primary)
            } else {
                Text(model.edgeDockValueMode.legend).fontWeight(.medium)
                Text("·")
                if model.fixtureURL != nil {
                    Text("Preview data")
                } else if model.isRefreshing {
                    Text("Refreshing…")
                } else {
                    Text(model.automaticRefresh ? "Automatic" : "Manual refresh")
                }
            }
            Spacer()
            if let reminders = model.snapshot?.customResets, !reminders.isEmpty {
                Button {
                    showingReminders.toggle()
                } label: {
                    Label("\(reminders.count)", systemImage: "calendar.badge.clock")
                }.buttonStyle(.borderless).help("Your reset reminders")
                    .popover(isPresented: $showingReminders) { ReminderListView(model: model).frame(width: 330) }
            }
            Button(action: showSettings) {
                Label("Settings", systemImage: "gearshape")
            }.buttonStyle(.borderless).help("Open settings")
        }
        .font(.callout).foregroundStyle(.secondary).padding(.horizontal, 16)
    }

    private func showSettings() {
        openSettings()
        NSApp.activate(ignoringOtherApps: true)
    }
}
