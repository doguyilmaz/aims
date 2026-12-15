import AppKit
import SwiftUI
import Testing

@testable import AimsUsage
@testable import UsageCore

/// Render the documentation in both themes using the native views and sample analytics
/// from `Fixtures/usage.json`. Run with
/// `AIMS_RENDER_DOCS_PREVIEWS=1 swift test --filter renderDocsPreviews`.
@Test(.enabled(if: ProcessInfo.processInfo.environment["AIMS_RENDER_DOCS_PREVIEWS"] != nil))
@MainActor func renderDocsPreviews() async throws {
    // FormatStyle also reads the process locale outside the SwiftUI environment.
    let prefs = UserDefaults.standard
    let domain = UserDefaults.argumentDomain
    let original = prefs.volatileDomain(forName: domain)
    prefs.setVolatileDomain(original.merging(["AppleLocale": "en_US"]) { _, new in new }, forName: domain)
    defer { prefs.setVolatileDomain(original, forName: domain) }
    _ = NSApplication.shared
    let repository = URL(filePath: #filePath).deletingLastPathComponent().appending(path: "../../../..")
        .standardizedFileURL
    for id in ["claude", "codex", "kiro", "grok", "agy", "opencode"] {
        let mark = try #require(
            NSImage(contentsOf: repository.appending(path: "packaging/provider-marks/\(id).svg")))
        mark.isTemplate = true
        mark.setName("aims.provider.\(id)")
    }

    // Other render tests run concurrently in this process.
    let suite = UUID().uuidString
    let defaults = try #require(UserDefaults(suiteName: suite))
    defer { defaults.removePersistentDomain(forName: suite) }
    defaults.set(true, forKey: "edgeDockPinned")
    let fixturePath = repository.appending(path: "macos/AimsUsage/Fixtures/usage.json")
    let model = UsageModel(
        configHomeOverride: "", pathDefaults: defaults, previewFixture: fixturePath,
        commandRunner: { _ in
            Issue.record("Docs previews must not run aims")
            throw CancellationError()
        })
    try #require(model.fixtureURL == fixturePath)
    try #require(model.edgeDockPinned)
    try #require(model.edgeDockSize == .standard && model.edgeDockSide == .right)
    try #require(model.edgeDockValueMode == .used && model.providerOrder.isEmpty && model.hiddenProviders.isEmpty)
    let snapshot = try UsageSnapshot.decodePreview(Data(contentsOf: fixturePath), now: .now.addingTimeInterval(30))
    model.snapshot = snapshot
    model.keepHistory(of: snapshot)
    try #require(model.displayProviders.count == 6)

    let doctor = try Data(contentsOf: fixturePath.deletingLastPathComponent().appending(path: "doctor.json"))
    let onboarding = UsageModel(configHomeOverride: "", pathDefaults: defaults, commandRunner: { _ in doctor })
    await onboarding.health.refresh()
    try #require(onboarding.health.report != nil)
    model.analytics.days = 90
    await model.analytics.load(model)
    try #require(model.analytics.report?.Settings.Enabled == true)
    let output = repository.appending(path: "docs/static/images")
    let gallery = output.appending(path: "dock-layouts")
    try FileManager.default.createDirectory(at: gallery, withIntermediateDirectories: true)
    let screen = CGRect(x: 0, y: 0, width: 1440, height: 900)
    let themes: [(suffix: String, appearance: NSAppearance.Name)] = [("", .aqua), ("-dark", .darkAqua)]
    model.dockDisplays = [DockDisplay(id: "sample", name: "Built-in display", frame: screen, visibleFrame: screen)]
    let icon = try #require(NSImage(contentsOf: output.appending(path: "logo-1024.png")))
    for theme in themes {
        var height: CGFloat = 0
        try await render(
            UsageDashboard(
                model: model, togglePin: {}, close: {},
                width: UsageOverviewLayout.width(in: screen),
                heightDidChange: { height = $0 }
            )
            .usagePanelSurface(in: RoundedRectangle(cornerRadius: 16)),
            width: UsageOverviewLayout.width(in: screen), height: { height },
            appearance: theme.appearance, to: output.appending(path: "aims-usage-overview\(theme.suffix).png"))

        for style in EdgeDockStyle.allCases {
            model.edgeDockStyle = style
            let dock = model.dockMetrics.frame(
                in: screen, count: model.displayProviders.count, side: .right, position: 0.5)
            let file = style == .rings ? output.appending(path: "aims-usage-edge-dock\(theme.suffix).png")
                : gallery.appending(path: "\(style.title.lowercased())\(theme.suffix).png")
            try await render(
                EdgeDockView(
                    model: model, maximumHeight: screen.height - 16, hoverProvider: { _ in }, selectProvider: { _ in },
                    openOverview: {}, showOptions: { _, _ in }
                ),
                width: dock.width, height: { dock.height }, appearance: theme.appearance, to: file)
        }
        model.edgeDockStyle = .rings
        height = 0
        let optionsWidth = DockOptionsLayout.width(in: screen)
        try await render(
            DockOptionsView(
                model: model, providerID: "claude", width: optionsWidth, maximumBodyHeight: screen.height - 80,
                close: {}, openOverview: {}, heightDidChange: { height = $0 }),
            width: optionsWidth, height: { height },
            appearance: theme.appearance, to: output.appending(path: "aims-usage-options\(theme.suffix).png"))

        func panel(_ name: String, _ height: CGFloat, _ view: some View) async throws {
            try await render(
                view.background(Color(nsColor: .windowBackgroundColor)),
                width: 656, height: { height }, appearance: theme.appearance,
                to: output.appending(path: "aims-usage-\(name)\(theme.suffix).png"))
        }
        try await panel("activity", 782, AnalyticsView(model: model, page: .activity))
        try await panel("capacity", 544, AnalyticsView(model: model, page: .capacity))
        try await panel("budgets", 530, AnalyticsView(model: model, page: .budgets))
        try await panel("welcome", 502, GettingStarted(model: onboarding, open: { _ in }, appIcon: icon))
        try await panel("providers", 598, ProviderSettings(model: model, reordering: .constant(false)))
        model.edgeDockStyle = .slim
        try await panel("appearance", 560, DockAppearanceSettings(model: model))
        model.edgeDockStyle = .horizontal
        try await panel("placement", 398, EdgeDockSettings(model: model, behavior: false))
        try await panel("behavior", 490, EdgeDockSettings(model: model, behavior: true))
        model.edgeDockStyle = .rings
        height = 0
        model.dockPeekPinned = true
        let peekWidth = EdgeDockLayout.peekWidth(in: screen, size: .standard)
        try await render(
            ProviderPeekView(
                model: model, providerID: "claude", width: peekWidth,
                maximumBodyHeight: EdgeDockLayout.peekMaximumBodyHeight(in: screen, size: .standard),
                close: {}, togglePin: {}, heightDidChange: { height = $0 }
            ),
            width: peekWidth, height: { height },
            appearance: theme.appearance, to: output.appending(path: "aims-usage-hover\(theme.suffix).png"))
        model.dockPeekPinned = false
    }
    let layouts = EdgeDockStyle.allCases.filter { $0 != .rings }.map { "dock-layouts/" + $0.title.lowercased() }
    let panels = ["overview", "edge-dock", "hover", "options", "appearance", "placement", "behavior",
                  "providers", "welcome", "activity", "capacity", "budgets"]
    for name in layouts + panels.map({ "aims-usage-" + $0 }) {
        let light = try #require(NSBitmapImageRep(data: Data(contentsOf: output.appending(path: "\(name).png"))))
        let dark = try #require(NSBitmapImageRep(data: Data(contentsOf: output.appending(path: "\(name)-dark.png"))))
        #expect(light.pixelsWide == dark.pixelsWide && light.pixelsHigh == dark.pixelsHigh, "\(name)")
    }
}

/// Draws a view with its opaque Reduce Transparency surface, at 2× into an sRGB bitmap with alpha.
@MainActor private func render(
    _ view: some View, width: CGFloat, height: () -> CGFloat, appearance: NSAppearance.Name, to url: URL
) async throws {
    let scheme: ColorScheme = appearance == .darkAqua ? .dark : .light
    let host = NSHostingView(
        rootView: view.environment(\.locale, Locale(identifier: "en_US"))
            .environment(\.colorScheme, scheme).environment(\.usageOpaqueSurface, true))
    host.appearance = NSAppearance(named: appearance)
    host.frame = CGRect(x: 0, y: 0, width: width, height: 400)
    // The panels settle their height through a preference, so let SwiftUI apply it before sizing.
    for _ in 0..<6 {
        host.layoutSubtreeIfNeeded()
        try await Task.sleep(for: .milliseconds(50))
        if height() > 0 { host.setFrameSize(CGSize(width: width, height: height().rounded(.up))) }
    }
    let size = host.frame.size
    try #require(size.height > 0 && size.height == height().rounded(.up))
    host.layoutSubtreeIfNeeded()

    let bitmap = try #require(
        NSBitmapImageRep(
            bitmapDataPlanes: nil, pixelsWide: Int(size.width * 2), pixelsHigh: Int(size.height * 2),
            bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB,
            bytesPerRow: 0, bitsPerPixel: 0)?.retagging(with: .sRGB))
    bitmap.size = size
    host.cacheDisplay(in: host.bounds, to: bitmap)
    let png = try #require(bitmap.representation(using: .png, properties: [:]))
    try png.write(to: url)
}

/// Optional, isolated rendering for the two themes and three Dock states.
/// Run only this test with AIMS_RENDER_TOKEN_DOCK set to a temporary directory.
@Test(.enabled(if: ProcessInfo.processInfo.environment["AIMS_RENDER_TOKEN_DOCK"] != nil))
@MainActor func renderTokenDock() async throws {
    _ = NSApplication.shared
    let output = URL(filePath: try #require(ProcessInfo.processInfo.environment["AIMS_RENDER_TOKEN_DOCK"]))
    let fixture = URL(filePath: #filePath).deletingLastPathComponent().appending(path: "../../Fixtures/usage.json")
    let suite = "aims.dock.preview." + UUID().uuidString
    let defaults = try #require(UserDefaults(suiteName: suite))
    defer { defaults.removePersistentDomain(forName: suite) }
    let model = UsageModel(configHomeOverride: "", pathDefaults: defaults, commandRunner: { _ in
        Issue.record("The Dock preview should never run a command")
        throw CancellationError()
    })
    let snapshot = try UsageSnapshot.decodePreview(Data(contentsOf: fixture), now: .now)
    model.snapshot = snapshot
    model.keepHistory(of: snapshot)
    model.analytics.report = .sample(days: 30, group: "provider", provider: "",
                                     preferences: .init(Enabled: true), snapshot: snapshot)
    for appearance in [NSAppearance.Name.aqua, .darkAqua] {
        var heights: [CGFloat] = []
        for variant in ["pinned", "hover", "off", "remaining"] {
            model.edgeDockValueMode = variant == "remaining" ? .remaining : .used
            model.showDockTokens = variant != "off"
            model.dockPeekPinned = variant == "pinned"
            var height: CGFloat = 0
            try await render(
                ProviderPeekView(model: model, providerID: "claude", width: 400, maximumBodyHeight: 720,
                                 close: {}, togglePin: {}, heightDidChange: { height = $0 }),
                width: 400, height: { height }, appearance: appearance,
                to: output.appending(path: "\(variant)-\(appearance.rawValue).png"))
            heights.append(height)
        }
        #expect(heights[0] == heights[1])
        #expect(heights[1] > heights[2])
        #expect(heights[1] == heights[3])
        model.edgeDockValueMode = .used
        model.showDockTokens = true
        var overviewHeight: CGFloat = 0
        try await render(
            UsageDashboard(model: model, togglePin: {}, close: {}, heightDidChange: { overviewHeight = $0 })
                .usagePanelSurface(in: RoundedRectangle(cornerRadius: 16)),
            width: 400, height: { overviewHeight }, appearance: appearance,
            to: output.appending(path: "overview-\(appearance.rawValue).png"))
        for (id, size) in [("kiro", EdgeDockSize.standard), ("opencode", .standard), ("agy", .standard),
                           ("claude", .mini), ("kiro", .mini), ("opencode", .mini)] {
            model.edgeDockSize = size
            var height: CGFloat = 0
            try await render(
                ProviderPeekView(model: model, providerID: id, width: size.peekWidth, maximumBodyHeight: 720,
                                 close: {}, togglePin: {}, heightDidChange: { height = $0 }),
                width: size.peekWidth, height: { height }, appearance: appearance,
                to: output.appending(path: "\(id)-\(size.rawValue)-\(appearance.rawValue).png"))
        }
        model.edgeDockSize = .standard
    }
}

@Test(.enabled(if: ProcessInfo.processInfo.environment["AIMS_RENDER_ANALYTICS"] != nil))
@MainActor func renderAnalytics() async throws {
    _ = NSApplication.shared
    let dir = URL(filePath: try #require(ProcessInfo.processInfo.environment["AIMS_RENDER_ANALYTICS"]))
    let suite = "aims.analytics.preview." + UUID().uuidString
    let defaults = try #require(UserDefaults(suiteName: suite))
    defer { defaults.removePersistentDomain(forName: suite) }
    let model = UsageModel(configHomeOverride: "", pathDefaults: defaults, commandRunner: { _ in
        throw CancellationError()
    })
    let fixture = URL(filePath: #filePath).deletingLastPathComponent().appending(path: "../../Fixtures/usage.json")
    let snapshot = try UsageSnapshot.decodePreview(Data(contentsOf: fixture), now: .now)
    model.snapshot = snapshot
    let prefs = TokenReport.Preferences(Enabled: true, DailyTokens: 300000, MonthlyUSD: 75,
        Plans: [.init(Account: "claude/work", Monthly: 20, Extra: 5, Renewal: "2027-01-01")])
    for (theme, name) in [(NSAppearance.Name.aqua, "light"), (.darkAqua, "dark")] {
        for (page, provider, days) in [
            (SettingsPage.activity, "", 30), (.capacity, "", 30), (.budgets, "", 30), (.activity, "agy", 30),
            (.activity, "kiro", 30), (.activity, "", 90), (.activity, "", 365), (.activity, "claude", 365),
            (.activity, "agy", 14), (.activity, "kiro", 1), (.activity, "kiro", 90), (.capacity, "kiro", 30)
        ] {
            model.analytics.days = days
            model.analytics.capacityFilter = provider
            model.analytics.provider = provider
            model.analytics.report = .sample(days: days, group: "provider", provider: provider, preferences: prefs, snapshot: snapshot)
            let prefix = days == 30 ? "" : "\(days)-"
            let filename = "\(prefix)\(page)-\(provider)-\(name).png"
            try await render(AnalyticsView(model: model, page: page, openCapacity: {}, openActivity: {}), width: name == "light" ? 500 : 670,
                             height: { 660 }, appearance: theme, to: dir.appending(path: filename))
            if page == .capacity {
                let report = try #require(model.analytics.report)
                #expect(!report.capacityRows(for: provider).isEmpty)
            }
        }
    }
}

@Test(.enabled(if: ProcessInfo.processInfo.environment["AIMS_RENDER_ANALYTICS"] != nil))
@MainActor func renderBusySessions() async throws {
    _ = NSApplication.shared
    let output = URL(filePath: try #require(ProcessInfo.processInfo.environment["AIMS_RENDER_ANALYTICS"]))
    let url = URL(filePath: #filePath).deletingLastPathComponent().appending(path: "../../Fixtures/sessions.json")
    let data = try Data(contentsOf: url)
    let json = try #require(JSONSerialization.jsonObject(with: data) as? [String: Any])
    let originals = try #require(json["sessions"] as? [[String: Any]])
    var rows = originals
    rows[1]["profile"] = "personal-research-long-account-name"
    rows[1]["dir"] = "~/projects/long-path/component/another-long-project-name"
    rows[1]["waiting"] = ["on": "extra-long-secondary-account"]
    for i in 3..<101 {
        var another = originals[i % 3]
        another["pid"] = 41001 + i
        another["conversation"] = "sample-\(i)"
        rows.append(another)
    }
    let sample = try JSONSerialization.data(withJSONObject: ["sessions": rows, "generatedAt": json["generatedAt"]!])
    let sessions = SessionsModel(readOnly: true) { $0.first == "sessions" ? sample : Data("[]".utf8) }
    await sessions.load()
    #expect(sessions.sessions.count == 101)
    var report = TokenReport.sample(days: 14, group: "provider", provider: "", preferences: .init(Enabled: true))
    report.Live[1].Account = sessions.sessions[1].profile
    report.Live[1].Tokens = 123456789
    report.Live[1].Partial = true
    let suite = "aims.sessions.preview." + UUID().uuidString
    let defaults = try #require(UserDefaults(suiteName: suite))
    defer { defaults.removePersistentDomain(forName: suite) }
    let model = UsageModel(configHomeOverride: "", pathDefaults: defaults, commandRunner: { args in
        switch args.first {
        case "sessions": return sample
        case "status": return Data("[]".utf8)
        default:
            Issue.record("Unexpected command during isolated overview render")
            throw CancellationError()
        }
    })
    let usage = try UsageSnapshot.decodePreview(
        Data(contentsOf: url.deletingLastPathComponent().appending(path: "usage.json")), now: .now)
    model.snapshot = usage
    model.keepHistory(of: usage)
    model.analytics.report = .sample(days: 14, group: "provider", provider: "",
                                     preferences: .init(Enabled: true), snapshot: usage)
    await model.sessionsModel().load()
    #expect(model.sessionsModel().sessions.count == 101)
    var height: CGFloat = 0
    try await render(UsageDashboard(model: model, togglePin: {}, close: {}, width: 400,
                                    maximumBodyHeight: 480, heightDidChange: { height = $0 })
        .usagePanelSurface(in: RoundedRectangle(cornerRadius: 16)),
        width: 400, height: { height }, appearance: .darkAqua,
        to: output.appending(path: "overview-short.png"))
    #expect(height == 480 + UsageOverviewLayout.chromeHeight)
    for (appearance, name) in [(NSAppearance.Name.aqua, "light"), (.darkAqua, "dark")] {
        for width: CGFloat in [320, 400] {
            try await render(SessionsSection(sessions: sessions, report: report)
                .padding(16).frame(width: width).background(.background), width: width, height: { 230 },
                appearance: appearance, to: output.appending(path: "sessions-\(Int(width))-\(name).png"))
        }
    }
}

@Test(.enabled(if: ProcessInfo.processInfo.environment["AIMS_RENDER_ANALYTICS"] != nil))
@MainActor func renderSetup() async throws {
    _ = NSApplication.shared
    let dir = URL(filePath: try #require(ProcessInfo.processInfo.environment["AIMS_RENDER_ANALYTICS"]))
    let fixture = URL(filePath: #filePath).deletingLastPathComponent().appending(path: "../../Fixtures/doctor.json")
    let iconURL = URL(filePath: #filePath).deletingLastPathComponent().appending(path: "../../../../packaging/AppIcon.icns")
    let icon = try #require(NSImage(contentsOf: iconURL))
    let configured = try Data(contentsOf: fixture)
    let full = try JSONDecoder().decode(DoctorReport.self, from: configured)
    let binaries = full.providers.map { provider in
        #"{"id":"\#(provider.id)/binary","status":"ok","message":"Installed","tool":{"tool":"\#(provider.id)","title":"\#(provider.title)","installed":true,"kind":"tool"}}"#
    }.joined(separator: ",")
    let cases: [(String, GettingStartedStage, Data)] = [
        ("empty", .install, Data(#"{"schemaVersion":"1.0.0","profileCount":0,"checks":[]}"#.utf8)),
        ("connect", .connect, Data(#"{"schemaVersion":"1.0.0","profileCount":0,"checks":[\#(binaries)]}"#.utf8)),
        ("configured", .configured, configured), ("failed", .unavailable, Data())
    ]
    for (name, expected, data) in cases {
        let suite = UUID().uuidString
        let defaults = try #require(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let model = UsageModel(configHomeOverride: "", pathDefaults: defaults) { args in
            #expect(args == ["doctor", "--json"])
            return data
        }
        await model.health.refresh()
        try #require(model.fixtureURL == nil)
        try #require(GettingStartedStage(model.health.report, failed: model.health.error != nil) == expected)
        for (theme, suffix) in [(NSAppearance.Name.aqua, "light"), (.darkAqua, "dark")] {
            try await render(GettingStarted(model: model, open: { _ in Issue.record("Unexpected navigation") }, appIcon: icon)
                .background(Color(nsColor: .windowBackgroundColor)),
                width: suffix == "light" ? 560 : 760, height: { suffix == "light" ? 540 : 660 },
                appearance: theme, to: dir.appending(path: "setup-\(name)-\(suffix).png"))
        }
    }
}

@Test(.enabled(if: ProcessInfo.processInfo.environment["AIMS_RENDER_ANALYTICS"] != nil))
@MainActor func renderQuotaOrdering() async throws {
    _ = NSApplication.shared
    let dir = URL(filePath: try #require(ProcessInfo.processInfo.environment["AIMS_RENDER_ANALYTICS"]))
    let suite = UUID().uuidString
    let defaults = try #require(UserDefaults(suiteName: suite))
    defer { defaults.removePersistentDomain(forName: suite) }
    let fixture = URL(filePath: #filePath).deletingLastPathComponent().appending(path: "../../Fixtures/usage.json")
    let model = UsageModel(configHomeOverride: "", pathDefaults: defaults, previewFixture: fixture,
                           commandRunner: { _ in Issue.record("Ordering must stay local"); throw CancellationError() })
    let snapshot = try UsageSnapshot.decodePreview(Data(contentsOf: fixture), now: model.summaryDate)
    model.snapshot = snapshot
    model.quotaOrder = .least
    model.analytics.report = .sample(days: 30, group: "provider", provider: "", preferences: .init(Enabled: true), snapshot: snapshot)
    #expect(model.displayProviders.first?.id == "codex")
    for (theme, name, width) in [(NSAppearance.Name.aqua, "light", 500.0), (.darkAqua, "dark", 660.0)] {
        try await render(ProviderSettings(model: model, reordering: .constant(false)), width: width, height: { 660 },
                         appearance: theme, to: dir.appending(path: "order-providers-\(name).png"))
        try await render(AnalyticsView(model: model, page: .capacity), width: width, height: { 660 },
                         appearance: theme, to: dir.appending(path: "order-capacity-\(name).png"))
    }
}
