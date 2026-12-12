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
        #expect(r.Total.Hit == 37.5)
        #expect(r.Dock?["claude"]?.last == 2_000_200)
    }
    #expect(throws: (any Error).self) { try TokenReport.decode(Data("{}".utf8)) }
}
