import AppKit
import SwiftUI
import UsageCore

struct UsageSettings: View {
    @Bindable var model: UsageModel
    @State private var size = SettingsWindowMetrics.size(on: NSScreen.main?.visibleFrame.size)
    @State private var page: SettingsPage = .general
    @State private var highlight: SettingsTarget?
    @State private var query = ""
    @State private var profileFilter = ProfileFilter()
    @State private var reorderingProviders = false
    @State private var selectedMatch = 0
    @State private var searching = false
    @State private var executablePath = ""
    @State private var configHome = ""
    @State private var additionalPaths = ""

    private var hasQuery: Bool { !query.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
    private var showsLoginItem: Bool {
        !model.isDemo && model.fixtureURL == nil && Bundle.main.bundleURL.pathExtension == "app"
            && Bundle.main.object(forInfoDictionaryKey: "AimsUsagePreview") as? Bool != true
    }

    private var matches: [SettingsTopic] {
        guard hasQuery else { return [] }
        return SettingsTopic.matches(query, in: SettingsTopic.catalog(
            loginItem: showsLoginItem, terminal: !model.isDemo,
            health: model.fixtureURL == nil || HealthSettings.previewReport != nil,
            updates: model.updater.isConfigured))
    }

    private var selection: Binding<SettingsPage?> {
        Binding(get: { hasQuery ? nil : page }, set: { if let destination = $0 { open(destination) } })
    }

    private var version: String {
        Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "Development"
    }

    var body: some View {
        NavigationSplitView(columnVisibility: .constant(.all)) {
            VStack(alignment: .leading, spacing: 0) {
                List(selection: selection) {
                    ForEach(UsageSettingsSection.allCases.filter { !model.isDemo || $0 != .terminal }) { section in
                        if section.pages.count > 1 {
                            Text(section.title)
                                .font(.callout.weight(.semibold)).foregroundStyle(.secondary)
                                .padding(.top, 4)
                                .accessibilityAddTraits(.isHeader)
                                .selectionDisabled()
                                .listRowSeparator(.hidden)
                                .listRowInsets(EdgeInsets(top: 0, leading: 8, bottom: 0, trailing: 8))
                        }
                        ForEach(section.pages, id: \.self) { destination in
                            NavigationLink(value: destination) {
                                SettingsNavigationLabel(
                                    page: destination, needsAttention: destination == .checks && model.health.needsAttention)
                            }
                            .listRowSeparator(.hidden)
                            .listRowInsets(EdgeInsets(top: 1, leading: 8, bottom: 1, trailing: 8))
                        }
                    }
                }.listStyle(.inset).scrollContentBackground(.hidden)
                .environment(\.defaultMinListRowHeight, 27)
                Divider()
                HStack(spacing: 8) {
                    Image(nsImage: AimsBrandMark.menuImage).frame(width: 22, height: 22)
                        .foregroundStyle(.secondary)
                    VStack(alignment: .leading, spacing: 2) {
                        Text("Aims Usage").font(.callout.weight(.semibold))
                        Text(version + " · " + sourceRevision).font(.callout).foregroundStyle(.secondary)
                            .help(Bundle.main.object(forInfoDictionaryKey: "AimsSourceRevision") as? String ?? "")
                        HStack(spacing: 10) {
                            if let website = URL(string: "https://aims.doguyilmaz.com") {
                                Link("Website", destination: website)
                            }
                            if let source = URL(string: "https://github.com/doguyilmaz/aims") {
                                Link("Source", destination: source)
                            }
                        }.font(.caption)
                        if let issues = URL(string: "https://github.com/doguyilmaz/aims/issues/new/choose") {
                            Link("Report an issue", destination: issues).font(.caption)
                        }
                    }
                }.padding(.horizontal, 16).padding(.vertical, 8)
            }
            .toolbar(removing: .sidebarToggle)
            .navigationSplitViewColumnWidth(SettingsWindowMetrics.sidebar)
        } detail: {
            VStack(alignment: .leading, spacing: 0) {
                ZStack(alignment: .topLeading) {
                    // Keep drafts and account operations alive while searching.
                    ScrollViewReader { scroll in
                        selectedPage
                            .controlSize(.regular).toggleStyle(.switch)
                            .id(page.section)
                            .environment(\.settingsHighlight, highlight)
                            .task(id: highlight) {
                                guard let highlight else { return }
                                await Task.yield()
                                guard !Task.isCancelled else { return }
                                scroll.scrollTo(highlight, anchor: .center)
                                try? await Task.sleep(for: .seconds(2))
                                if !Task.isCancelled { self.highlight = nil }
                            }
                    }
                    .opacity(hasQuery ? 0 : 1).disabled(hasQuery).accessibilityHidden(hasQuery)
                    if hasQuery {
                        SettingsResults(matches: matches, selected: selectedMatch, open: reveal)
                    }
                }.frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            }
            // Scroll views extend into the transparent title bar during keyboard navigation.
            .clipped()
            .navigationTitle(hasQuery ? "Search results" : page.path)
            .toolbar {
                if #available(macOS 26, *) {
                    ToolbarItem(placement: .primaryAction) { searchField }
                        .sharedBackgroundVisibility(.hidden)
                } else {
                    ToolbarItem(placement: .primaryAction) { searchField }
                }
            }
        }
        .frame(width: size.width, height: size.height)
        .background(SettingsWindowStyle(size: $size))
        .onChange(of: model.requestedSettingsSection) { showRequestedSection() }
        .onAppear {
            model.settingsOpened = true
            NSApp.activate(ignoringOtherApps: true)
            showRequestedSection()
            executablePath = model.executablePath
            configHome = model.configHome
            additionalPaths = model.additionalPaths
        }
    }

    private func showRequestedSection() {
        guard let requested = model.requestedSettingsSection else { return }
        open(defaultPage(for: requested))
        model.requestedSettingsSection = nil
    }

    private func defaultPage(for section: UsageSettingsSection) -> SettingsPage {
        if section == .health && model.health.report?.diagnostics.contains(where: { $0.status.needsAttention }) == true {
            return .checks
        }
        return section.pages[0]
    }

    private func showProfiles(_ target: SettingsTarget) {
        open(.profiles, searchResult: true)
        highlight = target
    }

    private func reveal(_ topic: SettingsTopic) {
        open(topic.page, searchResult: true)
        switch (topic.page, topic.target) {
        case (.activity, .provider(let id)):
            Task { await model.analytics.focus(id, in: model, preferTokens: topic.prefersTokens) }
        case (.capacity, .provider(let id)):
            model.analytics.capacityFilter = id
        default:
            highlight = topic.target
        }
    }

    private func open(_ destination: SettingsPage, searchResult: Bool = false) {
        // A result can point to a control hidden by a local filter or reorder mode.
        // Escape, by contrast, should return to the same view with those choices intact.
        if searchResult || destination != page {
            profileFilter = ProfileFilter()
            reorderingProviders = false
        }
        highlight = nil
        page = destination
        query = ""
        searching = false
    }

    private var searchField: some View {
        HStack(spacing: 6) {
            Button { searching = true } label: { Image(systemName: "magnifyingglass") }
                .keyboardShortcut("f", modifiers: .command).help("Find settings (⌘F)").accessibilityLabel("Find settings")
            SettingsQueryField(
                query: $query, focused: $searching,
                move: { step in selectedMatch = min(max(0, selectedMatch + step), max(0, matches.count - 1)) },
                submit: {
                    let results = matches
                    if results.indices.contains(selectedMatch) { reveal(results[selectedMatch]) }
                },
                cancel: { open(page) }
            )
            .onChange(of: query) {
                selectedMatch = 0
                if hasQuery { highlight = nil }
            }
            if !searching && query.isEmpty {
                Text("⌘F").font(.callout).foregroundStyle(.secondary).accessibilityHidden(true)
            } else if !query.isEmpty {
                Button { query = ""; searching = true } label: { Image(systemName: "xmark.circle.fill") }
                    .accessibilityLabel("Clear search")
            }
        }
        .buttonStyle(.plain)
        .padding(.horizontal, 11).frame(width: 218, height: SettingsWindowMetrics.toolbarControlHeight)
        .modifier(SettingsToolbarSurface(shape: Capsule(), focused: searching))
        .onTapGesture { searching = true }
    }

    private var sourceRevision: String {
        let revision = Bundle.main.object(forInfoDictionaryKey: "AimsSourceRevision") as? String ?? "development"
        return String(revision.prefix(7)) + (revision.contains("dirty") ? "+" : "")
    }

    @ViewBuilder private var selectedPage: some View {
        switch page.section {
        case .welcome:
            GettingStarted(model: model) { open($0, searchResult: true) }
        case .general: generalSettings
        case .analytics:
            AnalyticsView(model: model, page: page, openCapacity: { open(.capacity) },
                          openActivity: { open(.activity) }, showingSearchResults: hasQuery)
        case .providers: ProviderSettings(model: model, reordering: $reorderingProviders)
        case .dock:
            if page == .appearance {
                DockAppearanceSettings(model: model)
            } else {
                EdgeDockSettings(model: model, behavior: page == .behavior)
            }
        case .accounts:
            AccountsSettings(model: model, switching: page == .switching, filter: $profileFilter, showProfiles: showProfiles)
        case .health: HealthSettings(model: model, page: $page, showProfiles: showProfiles)
        case .terminal:
            Form {
                TerminalCommandSettings()
                Section("CLI and data paths") { pathSettings }
            }.formStyle(.grouped)
        }
    }

    private func menuHint(_ reading: MenuSummary?) -> String {
        if !model.showMenuPercent { return "Only the Aims icon appears in the menu bar." }
        if model.allProvidersHidden { return "All providers are hidden. Enable one in Providers." }
        if model.error != nil { return "Usage unavailable. Try Refresh in the overview." }
        guard let reading else { return "Waiting for a current usage reading." }
        return "\(model.edgeDockValueMode.selectionDescription) · \(ProviderStyle.title(reading.provider))"
    }

    private var generalSettings: some View {
        Form {
            Section {
                let reading = model.menuReading
                if showsLoginItem { LoginItemSettings() }
                HStack(spacing: 12) {
                    SettingsRowLabel("Show usage in the menu bar", "menubar.rectangle",
                        detail: menuHint(reading))
                    Spacer(minLength: 4)
                    HStack(spacing: 5) {
                        Image(nsImage: model.health.needsAttention ? AimsBrandMark.attentionMenuImage : AimsBrandMark.menuImage)
                        if let reading { Text(reading.label(in: model.edgeDockValueMode)).monospacedDigit() }
                    }
                    .fixedSize().padding(.horizontal, 9).frame(height: 26)
                    .background(.quaternary.opacity(0.55), in: RoundedRectangle(cornerRadius: 7))
                    .accessibilityElement(children: .ignore)
                    .accessibilityLabel(reading.map {
                        "Menu bar preview, \($0.label(in: model.edgeDockValueMode)) \(model.edgeDockValueMode.title.lowercased())"
                    } ?? "Menu bar icon only")
                    Toggle("Show usage in the menu bar", isOn: $model.showMenuPercent).labelsHidden()
                }.settingsTarget(.menuBar)
                HStack(spacing: 12) {
                    SettingsRowLabel("Show Aims in the macOS Dock", "dock.rectangle",
                        detail: model.dockIconFailed ? "macOS couldn’t change the Dock icon. Try again." :
                            "Open Settings from the Dock and switch to Aims with ⌘Tab.")
                    Spacer(minLength: 4)
                    Toggle("Show Aims in the macOS Dock", isOn: Binding(get: { model.showInDock }, set: { visible in
                        model.setDockIcon(visible, apply: AimsAppDelegate.applyDockIcon)
                    })).labelsHidden()
                }.settingsTarget(.macDock)
            }
            Section {
                Toggle(isOn: $model.automaticRefresh) {
                    SettingsRowLabel("Refresh providers automatically", "arrow.triangle.2.circlepath")
                }.settingsTarget(.refresh)
                if model.automaticRefresh {
                    if model.orderedProviders.isEmpty {
                        Text(model.isRefreshing ? "Looking for providers…" : "Check Providers to see which tools are installed.")
                            .font(.callout).foregroundStyle(.secondary)
                    } else {
                        ProviderRefreshSchedule(providers: model.orderedProviders)
                    }
                }
            } header: {
                Text("Usage checks")
            } footer: {
                if !model.automaticRefresh {
                    Text("Use Refresh in the overview to check quotas.").font(.callout)
                } else if model.orderedProviders.contains(where: { $0.id == "claude" && $0.installed }) {
                    Text("Live Claude sessions also update usage as you work.").font(.callout)
                }
            }
            Section("Updates") { AppUpdateSettings(updater: model.updater) }
        }.formStyle(.grouped)
    }

    @ViewBuilder private var pathSettings: some View {
        VStack(alignment: .leading, spacing: 5) {
            Text("aims executable").font(.headline)
            HStack {
                TextField("aims executable", text: $executablePath, prompt: Text("Bundled aims"))
                    .labelsHidden().textFieldStyle(.roundedBorder)
                Button("Choose file…") { chooseExecutable() }.settingsControlSizing(width: 112)
                Button("Use bundled") { executablePath = "" }.settingsControlSizing(width: 100)
            }
            .settingsTarget(.executable)
            .help("The executable must support aims usage --json.")
        }
        VStack(alignment: .leading, spacing: 5) {
            Text("aims data folder").font(.headline)
            HStack {
                TextField("aims data folder", text: $configHome, prompt: Text("~/.aims"))
                    .labelsHidden().textFieldStyle(.roundedBorder)
                Button("Choose folder…") { chooseDataFolder() }.settingsControlSizing(width: 112)
                Button("Use default") { configHome = "" }.settingsControlSizing(width: 100)
            }.settingsTarget(.dataFolder)
            Text("Choose the AIMS_HOME folder you use in Terminal. No files are moved.")
                .font(.callout).foregroundStyle(.secondary)
        }
        VStack(alignment: .leading, spacing: 5) {
            Text("Additional CLI folders").font(.headline)
            TextEditor(text: $additionalPaths).font(.system(.callout, design: .monospaced))
                .scrollContentBackground(.hidden).padding(4).frame(height: 58)
                .background(.background, in: RoundedRectangle(cornerRadius: 6))
                .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(.quaternary).allowsHitTesting(false))
                .accessibilityLabel("Additional CLI folders").settingsTarget(.additionalPaths)
            HStack {
                Text("One folder per line, starting with / or ~/. Searched first.")
                    .font(.callout).foregroundStyle(.secondary)
                Spacer()
                Button("Apply paths") {
                    Task {
                        if await model.applyPaths(
                            configHome: configHome, additionalPaths: additionalPaths, executablePath: executablePath)
                        {
                            configHome = model.configHome
                            additionalPaths = model.additionalPaths
                        }
                    }
                }
                .disabled(
                    model.isRefreshing || model.fixtureURL != nil
                        || (configHome == model.configHome && additionalPaths == model.additionalPaths
                            && executablePath == model.executablePath)
                )
            }
            if let error = model.error { Text(error).font(.caption).foregroundStyle(.orange) }
        }
    }

    private func chooseExecutable() {
        let picker = NSOpenPanel()
        picker.canChooseFiles = true
        picker.canChooseDirectories = false
        picker.allowsMultipleSelection = false
        picker.prompt = "Choose aims"
        if picker.runModal() == .OK, let url = picker.url { executablePath = url.path }
    }

    private func chooseDataFolder() {
        let picker = NSOpenPanel()
        picker.canChooseFiles = false
        picker.canChooseDirectories = true
        picker.allowsMultipleSelection = false
        picker.prompt = "Choose aims data"
        if picker.runModal() == .OK, let url = picker.url { configHome = url.path }
    }
}
