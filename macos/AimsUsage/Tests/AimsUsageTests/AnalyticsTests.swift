import AppKit
import SwiftUI
import Testing

@testable import AimsUsage

@Test func recoveryRequiresSameRegistrationAndNewObservation() {
    var tracker = QuotaRecovery()
    var row = TokenReport.Window(
        Account: "codex/work", Source: "app-server", State: "limited", Window: "5h",
        Observed: 101, Reset: 102, Limit: 0, Remaining: 0, Identity: "a")
    #expect(tracker.update([row]).isEmpty)
    row.State = "ready"
    #expect(tracker.update([row]).isEmpty)
    row.Observed = 104
    row.Identity = "b"
    #expect(tracker.update([row]).isEmpty)
    row.Identity = "a"
    row.State = "stale"
    #expect(tracker.update([row]).isEmpty)
    row.State = "ready"
    #expect(tracker.update([row]) == ["codex/work has quota again"])
    #expect(tracker.update([row]).isEmpty)
}

@MainActor @Test func sampleActivityConservesTokensAcrossFilters() {
    for days in [1, 7, 30, 90] {
        for group in ["provider", "session", "project", "account", "model"] {
            let r = TokenReport.sample(days: days, group: group, provider: "", preferences: .init(Enabled: true))
            #expect(r.Days.count == days)
            #expect(r.Total.Tokens == r.Groups.map(\.Tokens).reduce(0, +))
            #expect(r.Total.Tokens == r.Days.map(\.Tokens).reduce(0, +))
            #expect(r.Dock?.values.allSatisfy { $0.count == 14 } == true)
            #expect(r.Total.Tokens == r.Total.Input + r.Total.Read + r.Total.Write + r.Total.Output)
        }
    }
    let empty = TokenReport.sample(days: 1, group: "provider", provider: "agy", preferences: .init(Enabled: true))
    #expect(empty.Total.amount == "—")
    #expect(empty.Total.price == "—")
}

@MainActor @Test func analyticsSearchFindsEachDestination() {
    let catalog = SettingsTopic.catalog(loginItem: false, terminal: true, health: true, updates: false)
    for (term, page) in [
        ("tokens", SettingsPage.activity), ("forecast", .capacity), ("bütçe", .budgets), ("github issue", .providers),
    ] {
        #expect(SettingsTopic.matches(term, in: catalog).first?.page == page)
    }
}

@MainActor @Test func analyticsPagesSupportBothAppearances() throws {
    _ = NSApplication.shared
    let model = UsageModel(commandRunner: { _ in throw CancellationError() })
    model.analytics.report = .sample(days: 30, group: "provider", provider: "", preferences: .init(Enabled: true))
    for page in [SettingsPage.activity, .capacity, .budgets] {
        for appearance in [NSAppearance.Name.aqua, .darkAqua] {
            for width in [500, 670] {
                let host = NSHostingView(rootView: AnalyticsView(model: model, page: page))
                host.appearance = NSAppearance(named: appearance)
                host.frame = NSRect(x: 0, y: 0, width: width, height: 560)
                host.layoutSubtreeIfNeeded()
                #expect(host.bounds.width == CGFloat(width))
                #expect(host.bounds.height == 560)
            }
        }
    }
}

@Test func localCLIReportContract() throws {
    if let path = ProcessInfo.processInfo.environment["AIMS_TEST_TOKEN_REPORT"] {
        let r = try TokenReport.decode(Data(contentsOf: URL(fileURLWithPath: path)))
        #expect(r.Settings.Enabled)
        #expect(r.Total.Tokens == 2_000_200)
        #expect((r.Stats?.LastRecord ?? 0) > 0)
        #expect(r.Stats?.partial == false)
        #expect(r.Total.Hit == 37.5)
        #expect(r.Dock?["claude"]?.last == 2_000_200)
    }
    #expect(throws: (any Error).self) { try TokenReport.decode(Data("{}".utf8)) }
}

@Test func planInputMatchesCLIValidation() {
    #expect(TokenReport.Plan(Account: "claude/my.work", Renewal: "2028-02-29").valid)
    #expect(!TokenReport.Plan(Account: "codex/work", Renewal: "2026-02-29").valid)
    #expect(!TokenReport.Plan(Account: "unknown/work").valid)
    #expect(!TokenReport.Plan(Account: "codex/..").valid)
    #expect(!TokenReport.Plan(Account: "codex/work", Monthly: .infinity).valid)
}

@MainActor @Test func scopedDockLinkRequestsLocalIndexOnly() async {
    var received: [String] = []
    let model = UsageModel(commandRunner: { args in
        received = args
        throw CocoaError(.fileReadCorruptFile)
    })
    let store = model.analytics
    store.report = .sample(days: 30, group: "provider", provider: "claude", preferences: .init(Enabled: true))
    await store.focus("codex", in: model)
    #expect(received == ["tokens", "--json", "--days", "30", "--group", "provider", "--provider", "codex", "--cached"])
    #expect(store.error != nil)
    #expect(store.provider == "claude")
    #expect(store.report?.Provider == "claude")
}

@MainActor @Test func previewDoesNotInventPricesForUnknownModels() {
    let sample = TokenReport.sample(days: 30, group: "provider", provider: "", preferences: .init(Enabled: true))
    let priced = sample.Groups.compactMap(\.APIUSD)
    #expect(priced.count == 2)
    #expect(abs((sample.Total.APIUSD ?? 0) - priced.reduce(0, +)) < 1e-8)
    #expect(sample.Total.price.hasSuffix("*"))
    let unknown = TokenReport.sample(days: 30, group: "model", provider: "kiro", preferences: .init(Enabled: true))
    #expect(unknown.Total.Records > 0)
    #expect(unknown.Total.Records == unknown.Total.Unpriced)
    #expect(unknown.Total.price == "—")
    #expect(unknown.Month.Tokens == sample.Month.Tokens)
}

@MainActor @Test func dockTokenPreferenceAndSearch() throws {
    let suite = "aims.tokens.tests." + UUID().uuidString
    let defaults = try #require(UserDefaults(suiteName: suite))
    defer { defaults.removePersistentDomain(forName: suite) }
    let model = UsageModel(configHomeOverride: "", pathDefaults: defaults)
    #expect(model.showDockTokens)
    model.showDockTokens = false
    #expect(!UsageModel(configHomeOverride: "", pathDefaults: defaults).showDockTokens)
    #expect(model.analytics.report == nil)
    let catalog = SettingsTopic.catalog(loginItem: false, terminal: true, health: true, updates: false)
    for term in ["dock tokens", "hover token", "dock token gizle"] {
        #expect(SettingsTopic.matches(term, in: catalog).first?.target == .dockTokens)
    }
    #expect(SettingsTopic.matches("token", in: catalog).first?.page == .activity)
}

@MainActor @Test func dockHandlesMissingDaysAndStaleReports() throws {
    var report = TokenReport.sample(days: 7, group: "provider", provider: "", preferences: .init(Enabled: true))
    #expect(DockTokenSummary(report: report, provider: "codex", visible: false) == nil)
    #expect(DockTokenSummary(report: report, provider: "agy", visible: true) == nil)
    let summary = try #require(DockTokenSummary(report: report, provider: "codex", visible: true))
    #expect(summary.today == report.Dock?["codex"]?.last)
    #expect(summary.dates.last == report.Through)
    #expect(summary.dates.count == 14)
    report.Dock = ["codex": [100, 0]]
    let missing = try #require(DockTokenSummary(report: report, provider: "codex", visible: true))
    #expect(missing.today == nil)
    #expect(missing.values == [100, 0])
    let empty = try #require(DockTokenSummary(report: report, provider: "claude", visible: true))
    #expect(empty.today == nil && empty.values.isEmpty)
    report.Through = "2024-03-01"
    report.Dock = ["codex": [1, 2, 3]]
    let stale = try #require(DockTokenSummary(report: report, provider: "codex", visible: true))
    #expect(stale.today == nil)
    #expect(stale.dates == ["2024-02-28", "2024-02-29", "2024-03-01"])
    report.Settings.Enabled = false
    #expect(DockTokenSummary(report: report, provider: "codex", visible: true) == nil)
}

@MainActor @Test func inspectDaysAndShares() {
    for count in [7, 14, 30, 90] {
        let width: CGFloat = 412
        let gap: CGFloat = count > 50 ? 2 : 3
        for i in 0..<count {
            let center = (CGFloat(i) + 0.5) * (width + gap) / CGFloat(count) - gap / 2
            #expect(TokenStrip.index(at: center, width: width, gap: gap, count: count) == i)
        }
        #expect(TokenStrip.index(at: 0, width: width, gap: gap, count: count) == 0)
        #expect(TokenStrip.index(at: width, width: width, gap: gap, count: count) == count - 1)
    }
    #expect(TokenStrip.index(at: 0, width: 80, gap: 3, count: 0) == nil)
    let strip = TokenStrip(values: [91, 0], dates: ["Day 1", "Day 2"], tint: .green)
    #expect(strip.caption(0) == "Day 1 · 91 tokens")
    #expect(strip.caption(1) == "Day 2 · No measurements")
    #expect(strip.caption(2) == nil)
    let providers = ["claude", "codex", "kiro", "grok", "opencode", "agy", ""]
    #expect(Set(providers.map { AnalyticsPalette.tint($0) }).count == providers.count)
    #expect(AnalyticsPalette.rowTint("claude/work", group: "account", provider: "") == ProviderStyle.tint("claude"))
    #expect(AnalyticsPalette.rowTint("Unassigned", group: "account", provider: "") == AnalyticsPalette.tint(""))
    #expect(AnalyticsPalette.rowTint("demo", group: "project", provider: "codex") == ProviderStyle.tint("codex"))
}
