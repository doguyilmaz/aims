import AppKit
import SwiftUI
import UsageCore

struct UsageSettings: View {
    @Bindable var model: UsageModel
    @State private var section: UsageSettingsSection? = .general
    @State private var executablePath = ""
    @State private var configHome = ""
    @State private var additionalPaths = ""
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private var selectedSection: UsageSettingsSection { section ?? .general }
    private var version: String {
        Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "Development"
    }

    var body: some View {
        NavigationSplitView {
            List(selection: $section) {
                ForEach(UsageSettingsSection.allCases) { section in
                    NavigationLink(value: section) {
                        SettingsNavigationLabel(
                            section: section, needsAttention: section == .health && model.health.needsAttention)
                    }
                }
            }.listStyle(.sidebar).scrollContentBackground(.hidden)
                .safeAreaInset(edge: .bottom, alignment: .leading) {
                    HStack(spacing: 8) {
                        Image(nsImage: AimsBrandMark.menuImage).frame(width: 20, height: 20)
                        VStack(alignment: .leading, spacing: 2) {
                            Text("Aims Usage").font(.caption.weight(.medium))
                            Text(version + " · " + sourceRevision).font(.caption2).foregroundStyle(.secondary)
                                .help(Bundle.main.object(forInfoDictionaryKey: "AimsSourceRevision") as? String ?? "")
                            HStack(spacing: 10) {
                                if let website = URL(string: "https://aims.doguyilmaz.com") {
                                    Link("Website", destination: website)
                                }
                                if let source = URL(string: "https://github.com/doguyilmaz/aims") {
                                    Link("Source", destination: source)
                                }
                            }.font(.caption2)
                        }
                    }.padding(16)
                }.navigationSplitViewColumnWidth(196)
        } detail: {
            VStack(alignment: .leading, spacing: 0) {
                HStack(spacing: 14) {
                    Image(systemName: selectedSection.symbol)
                        .font(.system(size: 28, weight: .medium)).foregroundStyle(selectedSection.tint)
                        .frame(width: 36, height: 42)
                    VStack(alignment: .leading, spacing: 4) {
                        Text(selectedSection.title).font(.title2.weight(.semibold))
                        Text(selectedSection.subtitle).font(.callout).foregroundStyle(.secondary)
                    }
                    Spacer()
                    if selectedSection == .dock {
                        Toggle("Show Edge Dock", isOn: $model.edgeDockEnabled)
                            .toggleStyle(.switch).labelsHidden()
                            .help("Show Edge Dock")
                    }
                }.padding(.horizontal, 24).frame(height: 76)
                ZStack(alignment: .topLeading) {
                    selectedPage.contentMargins(.vertical, 8, for: .scrollContent)
                        // Large controls sit below their labels in macOS grouped forms.
                        .controlSize(selectedSection == .general || selectedSection == .dock ? .regular : .large)
                        .toggleStyle(.switch)
                        .id(selectedSection).transition(.opacity)
                }.frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                    .animation(reduceMotion ? nil : .easeInOut(duration: 0.14), value: selectedSection)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            .navigationTitle("Settings")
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
        section = requested
        model.requestedSettingsSection = nil
    }

    private var sourceRevision: String {
        let revision = Bundle.main.object(forInfoDictionaryKey: "AimsSourceRevision") as? String ?? "development"
        return String(revision.prefix(7)) + (revision.contains("dirty") ? "+" : "")
    }

    @ViewBuilder private var selectedPage: some View {
        switch selectedSection {
        case .general: generalSettings
        case .providers: ProviderSettings(model: model)
        case .dock: EdgeDockSettings(model: model)
        case .accounts: AccountsSettings(model: model)
        case .health: HealthSettings(model: model)
        }
    }

    private var generalSettings: some View {
        let groups = (model.snapshot?.providers ?? []).reduce(into: [Int: [UsageProvider]]()) { groups, provider in
            if provider.installed, let interval = provider.refreshInterval, interval > 0 {
                groups[interval, default: []].append(provider)
            }
        }
        return Form {
            if !model.isDemo && model.fixtureURL == nil && Bundle.main.bundleURL.pathExtension == "app"
                && Bundle.main.object(forInfoDictionaryKey: "AimsUsagePreview") as? Bool != true
            {
                LoginItemSettings()
            }
            Section("Appearance") {
                Toggle("Show usage in the menu bar", isOn: $model.showMenuPercent)
                Toggle("Use slim scrollbars", isOn: $model.slimScrollbars)
                    .help(
                        "Use compact overlay indicators. Turn off to follow macOS scrollbar appearance and visibility.")
            }
            Section {
                Toggle("Refresh providers automatically", isOn: $model.automaticRefresh)
                ForEach(groups.keys.sorted(), id: \.self) { interval in
                    let providers = groups[interval] ?? []
                    let names = providers.map(ProviderStyle.title).joined(separator: " · ")
                    let duration = interval.isMultiple(of: 60) ? "\(interval / 60) min" : "\(interval) sec"
                    let reasons = Set(providers.map { provider in
                        switch provider.id {
                        case "claude": "Claude limits how often usage can be read."
                        case "agy": "Antigravity asks for Google verification when read often."
                        default: "Each check starts the tool briefly."
                        }
                    })
                    LabeledContent(names, value: "Every \(duration)")
                        .opacity(model.automaticRefresh ? 1 : 0.5)
                        .help(reasons.sorted().joined(separator: " "))
                }
            } header: {
                Text("Refresh")
            } footer: {
                Text(model.automaticRefresh ? "Live Claude sessions update as you work." : "Manual refresh only.")
            }
            Section("Updates") { AppUpdateSettings(updater: model.updater) }
            if !model.isDemo {
                TerminalCommandSettings()
                Section {
                    DisclosureGroup("CLI and data paths") { pathSettings }
                } header: {
                    Text("Advanced")
                }
            }
        }.formStyle(.grouped)
    }

    @ViewBuilder private var pathSettings: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("aims executable").font(.headline)
            TextField("Bundled aims (default)", text: $executablePath).textFieldStyle(.roundedBorder)
            HStack {
                Button("Choose…") { chooseExecutable() }
                Button("Use bundled") { executablePath = "" }
            }
            Text(
                "Requires aims usage --json support. Provider logins remain in their existing homes; this app stores preferences and selected paths only."
            )
            .font(.caption).foregroundStyle(.secondary)
        }.padding(.top, 6)
        VStack(alignment: .leading, spacing: 8) {
            Text("aims data folder").font(.headline)
            TextField("Default: ~/.aims", text: $configHome).textFieldStyle(.roundedBorder)
            HStack {
                Button("Choose folder…") { chooseDataFolder() }
                Button("Use default") { configHome = "" }
            }
            Text(
                "For a custom AIMS_HOME, select the same existing folder you use in Terminal. Finder does not load shell exports. No files are moved."
            )
            .font(.caption).foregroundStyle(.secondary)
        }
        VStack(alignment: .leading, spacing: 8) {
            Text("Additional CLI folders").font(.headline)
            TextEditor(text: $additionalPaths).font(.system(.caption, design: .monospaced)).frame(height: 68)
            Text(
                "One absolute folder per line; ~/ is supported. These precede the standard Go, Cargo, npm, Homebrew and provider paths. No shell is started."
            )
            .font(.caption).foregroundStyle(.secondary)
            HStack {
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
