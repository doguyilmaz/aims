import AppKit
import SwiftUI
import UsageCore

struct UsageSettings: View {
    @Bindable var model: UsageModel
    @State private var page: SettingsPage = .general
    @State private var highlight: SettingsTarget?
    @State private var query = ""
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
        NavigationSplitView {
            List(selection: selection) {
                ForEach(UsageSettingsSection.allCases.filter { !model.isDemo || $0 != .terminal }) { section in
                    if section.pages.count > 1 {
                        Text(section.title)
                            .font(.callout.weight(.semibold)).foregroundStyle(.secondary)
                            .padding(.top, 8)
                            .accessibilityAddTraits(.isHeader)
                            .selectionDisabled()
                    }
                    ForEach(section.pages, id: \.self) { destination in
                        NavigationLink(value: destination) {
                            SettingsNavigationLabel(
                                page: destination, needsAttention: destination == .checks && model.health.needsAttention)
                        }
                    }
                }
            }.listStyle(.sidebar).scrollContentBackground(.hidden)
                .safeAreaInset(edge: .bottom, alignment: .leading) {
                    HStack(spacing: 8) {
                        Image(nsImage: AimsBrandMark.menuImage).frame(width: 22, height: 22)
                            .foregroundStyle(.secondary)
                        VStack(alignment: .leading, spacing: 2) {
                            Text("Aims Usage").font(.callout.weight(.semibold))
                            Text(version + " · " + sourceRevision).font(.caption).foregroundStyle(.secondary)
                                .help(Bundle.main.object(forInfoDictionaryKey: "AimsSourceRevision") as? String ?? "")
                            HStack(spacing: 10) {
                                if let website = URL(string: "https://aims.doguyilmaz.com") {
                                    Link("Website", destination: website)
                                }
                                if let source = URL(string: "https://github.com/doguyilmaz/aims") {
                                    Link("Source", destination: source)
                                }
                            }.font(.caption)
                        }
                    }.padding(16)
                }.navigationSplitViewColumnWidth(184)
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
        .background(UsageScrollStyle())
        .background(SettingsWindowStyle())
        .environment(\.usageSlimScrollbars, model.slimScrollbars)
        .onChange(of: model.requestedSettingsSection) { showRequestedSection() }
        .onAppear {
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

    private func reveal(_ topic: SettingsTopic) {
        open(topic.page)
        highlight = topic.target
    }

    private func open(_ destination: SettingsPage) {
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
                Text("⌘F").font(.caption).foregroundStyle(.secondary).accessibilityHidden(true)
            } else if !query.isEmpty {
                Button { query = ""; searching = true } label: { Image(systemName: "xmark.circle.fill") }
                    .accessibilityLabel("Clear search")
            }
        }
        .buttonStyle(.plain)
        .padding(.horizontal, 11).frame(width: 218, height: 32)
        .background(.quaternary.opacity(0.65), in: Capsule())
        .overlay {
            Capsule().strokeBorder(
                searching ? Color.accentColor : .primary.opacity(0.12), lineWidth: searching ? 2 : 1)
        }
        .contentShape(Capsule())
        .onTapGesture { searching = true }
    }

    private var sourceRevision: String {
        let revision = Bundle.main.object(forInfoDictionaryKey: "AimsSourceRevision") as? String ?? "development"
        return String(revision.prefix(7)) + (revision.contains("dirty") ? "+" : "")
    }

    @ViewBuilder private var selectedPage: some View {
        switch page.section {
        case .general: generalSettings
        case .providers: ProviderSettings(model: model)
        case .dock: EdgeDockSettings(model: model, behavior: page == .behavior)
        case .accounts: AccountsSettings(model: model, switching: page == .switching)
        case .health: HealthSettings(model: model, page: $page)
        case .terminal:
            Form {
                TerminalCommandSettings()
                Section("CLI and data paths") { pathSettings }
            }.formStyle(.grouped)
        }
    }

    private var generalSettings: some View {
        let groups = (model.snapshot?.providers ?? []).reduce(into: [Int: [UsageProvider]]()) { groups, provider in
            if provider.installed, let interval = provider.refreshInterval, interval > 0 {
                groups[interval, default: []].append(provider)
            }
        }
        return Form {
            Section {
                if showsLoginItem { LoginItemSettings() }
                Toggle(isOn: $model.showMenuPercent) {
                    SettingsRowLabel("Show usage in the menu bar", "menubar.rectangle")
                }.settingsTarget(.menuBar)
                Toggle(isOn: $model.slimScrollbars) {
                    SettingsRowLabel("Use slim scrollbars", "rectangle.trailingthird.inset.filled")
                }.settingsTarget(.scrollbars)
                    .help(
                        "Use compact overlay indicators. Turn off to follow macOS scrollbar appearance and visibility.")
            }
            Section {
                Toggle(isOn: $model.automaticRefresh) {
                    SettingsRowLabel("Refresh providers automatically", "arrow.triangle.2.circlepath")
                }.settingsTarget(.refresh)
                if !groups.isEmpty {
                    VStack(spacing: 8) {
                        ForEach(groups.keys.sorted(), id: \.self) { interval in
                            let providers = groups[interval] ?? []
                            let duration = interval.isMultiple(of: 60) ? "\(interval / 60) min" : "\(interval) sec"
                            let reasons = Set(providers.map { provider in
                                switch provider.id {
                                case "claude": "Claude limits how often usage can be read."
                                case "agy": "Antigravity asks for Google verification when read often."
                                default: "Each check starts the tool briefly."
                                }
                            })
                            HStack(spacing: 9) {
                                ForEach(providers) { provider in
                                    HStack(spacing: 5) {
                                        ProviderMark(id: provider.id, size: 15).accessibilityHidden(true)
                                        Text(ProviderStyle.title(provider)).foregroundStyle(.secondary)
                                    }
                                }
                                Spacer(minLength: 6)
                                Text("\(duration)").monospacedDigit().fixedSize()
                            }
                                .opacity(model.automaticRefresh ? 1 : 0.5)
                                .help(reasons.sorted().joined(separator: " "))
                        }
                    }.font(.callout)
                }
            } footer: {
                Text(model.automaticRefresh
                    ? "Minimum time between checks. Live Claude sessions also update as you work."
                    : "Manual refresh only.")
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
                Button("Choose file…") { chooseExecutable() }.frame(width: 112)
                Button("Use bundled") { executablePath = "" }.frame(width: 100)
            }
            .settingsTarget(.executable)
            .help("The executable must support aims usage --json.")
        }
        VStack(alignment: .leading, spacing: 5) {
            Text("aims data folder").font(.headline)
            HStack {
                TextField("aims data folder", text: $configHome, prompt: Text("~/.aims"))
                    .labelsHidden().textFieldStyle(.roundedBorder)
                Button("Choose folder…") { chooseDataFolder() }.frame(width: 112)
                Button("Use default") { configHome = "" }.frame(width: 100)
            }.settingsTarget(.dataFolder)
            Text("Choose the AIMS_HOME folder you use in Terminal. No files are moved.")
                .font(.caption).foregroundStyle(.secondary)
        }
        VStack(alignment: .leading, spacing: 5) {
            Text("Additional CLI folders").font(.headline)
            TextEditor(text: $additionalPaths).font(.system(.caption, design: .monospaced)).frame(height: 48)
                .accessibilityLabel("Additional CLI folders").settingsTarget(.additionalPaths)
            HStack {
                Text("One folder per line, starting with / or ~/. Searched first.")
                    .font(.caption).foregroundStyle(.secondary)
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
