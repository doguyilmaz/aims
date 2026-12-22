import AppKit
import SwiftUI
import Testing
import UsageCore

@testable import AimsUsage

@MainActor @Test func smallRemainingBalancesStayDistinctFromZero() {
    #expect(AnalyticsLabel.remaining(0.02).hasPrefix("<"))
    #expect(!AnalyticsLabel.remaining(0).hasPrefix("<"))
    #expect(!AnalyticsLabel.remaining(0.1).hasPrefix("<"))
}

@Test func recoveryRequiresSameRegistrationAndNewObservation() {
    var tracker = QuotaRecovery()
    var row = TokenReport.Window(
        Account: "codex/work", Source: "app-server", State: "limited", Window: "5h",
        Observed: 101, Reset: 102, Limit: 0, Remaining: 0, Identity: "a", WindowSet: "hours")
    #expect(tracker.update([row]).isEmpty)
    row.State = "ready"
    #expect(tracker.update([row]).isEmpty)
    row.Observed = 104
    row.Reset = 120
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
    for days in [1, 7, 14, 30, 90, 365] {
        for group in ["provider", "session", "project", "account", "model", "app"] {
            let r = TokenReport.sample(days: days, group: group, provider: "", preferences: .init(Enabled: true))
            #expect(r.Days.count == days)
            #expect(r.Total.Tokens == r.Groups.map(\.Tokens).reduce(0, +))
            #expect(r.Total.Tokens == r.Days.map(\.Tokens).reduce(0, +))
            #expect(r.Dock?.values.allSatisfy { $0.count == 14 } == true)
            #expect(r.Total.Tokens == r.Total.Input + r.Total.Read + r.Total.Write + r.Total.Output)
        }
    }
    let empty = TokenReport.sample(days: 1, group: "provider", provider: "kiro", preferences: .init(Enabled: true))
    #expect(empty.Total.KiroCredits == 0.75)
    #expect(empty.Total.amount == "—")
    #expect(empty.Total.price == "—")
}

@MainActor @Test func groupsReadAsNames() {
    for (id, name) in ["t3-code": "T3 Code", "claude-desktop": "Claude Desktop", "vscode": "VS Code", "sdk": "Agent SDK", "terminal": "Terminal", "Unknown": "Unknown"] {
        #expect(AnalyticsLabel.group(id, by: "app") == name)
    }
    #expect(AnalyticsLabel.group("agy", by: "provider") == "Antigravity")
    #expect(AnalyticsLabel.group("codex/work", by: "account") == "Codex · Work")
    #expect(AnalyticsLabel.group("claude/claude-opus-5-6", by: "model") == "claude/claude-opus-5-6")
}

@MainActor @Test func analyticsSearchFindsEachDestination() {
    let catalog = SettingsTopic.catalog(loginItem: false, terminal: true, health: true, updates: false)
    for (term, page) in [
        ("tokens", SettingsPage.activity), ("orchestrators", .activity), ("forecast", .capacity), ("bütçe", .budgets), ("github issue", .providers),
    ] {
        #expect(SettingsTopic.matches(term, in: catalog).first?.page == page)
    }
}

@MainActor @Test func analyticsPagesSupportBothAppearances() throws {
    _ = NSApplication.shared
    let model = UsageModel(pathDefaults: TestDefaults(), commandRunner: { _ in throw CancellationError() })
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
    let model = UsageModel(pathDefaults: TestDefaults(), commandRunner: { args in
        received = args
        throw CocoaError(.fileReadCorruptFile)
    })
    let store = model.analytics
    store.report = .sample(days: 30, group: "provider", provider: "claude", preferences: .init(Enabled: true))
    store.preferTokens = true
    await store.focus("codex", in: model, period: 14)
    #expect(store.preferTokens)
    #expect(received == ["tokens", "--json", "--days", "14", "--group", "provider", "--provider", "codex", "--event-provider", "all", "--cached"])
    #expect(store.error != nil)
    #expect(store.days == 30)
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

@MainActor @Test func dockTokenPreferenceAndSearch() {
    let defaults = TestDefaults()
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
    let agy = try #require(DockTokenSummary(report: report, provider: "agy", visible: true))
    #expect(agy.today != nil && agy.period == 14 && agy.title == "Tokens · 14d")
    let credits = try #require(DockTokenSummary(report: report, provider: "kiro", visible: true))
    #expect(credits.today == nil && credits.credits != nil && credits.showsCredits && credits.period == 14)
    let summary = try #require(DockTokenSummary(report: report, provider: "codex", visible: true))
    #expect(summary.today == report.Dock?["codex"]?.last)
    #expect(summary.dates.last == report.Through)
    #expect(summary.dates.count == 14)
    let matching = TokenReport.sample(days: 14, group: "provider", provider: "codex", preferences: .init(Enabled: true))
    #expect(summary.total == matching.Total.Tokens)
    #expect(summary.hint.contains("Today"))
    report.Dock = ["codex": [100, 0]]
    let missing = try #require(DockTokenSummary(report: report, provider: "codex", visible: true))
    #expect(missing.today == nil && missing.total == 100 && missing.title == "Tokens · 2d")
    #expect(missing.values == [100, 0])
    let empty = try #require(DockTokenSummary(report: report, provider: "claude", visible: true))
    #expect(empty.today == nil && empty.values.isEmpty)
    report.Through = "2024-03-01"
    report.Dock = ["codex": [1, 2, 3]]
    let stale = try #require(DockTokenSummary(report: report, provider: "codex", visible: true))
    #expect(stale.today == nil && stale.total == 6 && stale.title.contains(report.Through))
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
    let strip = TokenStrip(days: [.init(Name: "Day 1", Tokens: 91), .init(Name: "Day 2")], unit: .tokens, tint: .green)
    #expect(strip.hoveredIndex(.active(CGPoint(x: 20, y: 12)), width: 100) == 0)
    #expect(strip.hoveredIndex(.active(CGPoint(x: 80, y: 12)), width: 100) == 1)
    #expect(strip.hoveredIndex(.ended, width: 100) == nil)
    #expect(strip.caption(0) == "Day 1 · 91 tokens")
    #expect(strip.caption(1) == "Day 2 · No measurements")
    #expect(strip.caption(2) == nil)
    let providers = ["claude", "codex", "kiro", "grok", "opencode", "agy", ""]
    #expect(Set(providers.map { AnalyticsPalette.tint($0) }).count == providers.count)
    #expect(AnalyticsPalette.tint("opencode") == ProviderStyle.tint("opencode"))
    #expect(AnalyticsPalette.rowTint("claude/work", group: "account", provider: "") == ProviderStyle.tint("claude"))
    #expect(AnalyticsPalette.rowTint("Unassigned", group: "account", provider: "") == AnalyticsPalette.tint(""))
    #expect(AnalyticsPalette.rowTint("demo", group: "project", provider: "codex") == ProviderStyle.tint("codex"))
}

@MainActor @Test func retryOnlyUndeliveredCurrentNotifications() async {
    let store = AnalyticsStore()
    var report = TokenReport()
    report.Capacity = [.init(Account: "codex/work", Source: "app-server", State: "limited",
        Window: "5h", Observed: 101, Reset: 102, Limit: 0, Remaining: 0, Identity: "a", WindowSet: "hours")]
    await store.alert(report) { _ in Issue.record("No recovery yet") }
    report.Capacity[0].State = "ready"
    report.Capacity[0].Observed = 103
    report.Capacity[0].Reset = 120
    report.Alerts = ["Budget", "Spike"]
    var results: [String] = []
    await store.alert(report) { message in
        if message != "Budget" { throw CocoaError(.fileWriteNoPermission) }
        results.append(message)
    }
    #expect(store.notificationIssue != nil)
    report.Capacity[0].State = "stale"
    await store.alert(report) { results.append($0) }
    #expect(results == ["Budget", "Spike"])
    report.Capacity[0].State = "ready"
    await store.alert(report) { results.append($0) }
    await store.alert(report) { results.append($0) }
    #expect(results == ["Budget", "Spike", "codex/work has quota again"])
    #expect(store.notificationIssue == nil)
    report.Alerts = []
    await store.alert(report) { results.append($0) }
    report.Alerts = ["Budget"]
    await store.alert(report) { results.append($0) }
    #expect(results.count == 4 && results.last == "Budget")
}

@MainActor @Test func incompleteCoverageAndBudgetMeters() {
    var r = TokenReport()
    r.Provider = "agy"
    #expect(r.emptyReason.contains("timed Antigravity"))
    r.Provider = "kiro"
    r.Stats = .init(LastRecord: 0, Skipped: 0, Unavailable: 0, Duplicates: 0, UnmeasuredKiro: 4)
    #expect(r.emptyReason.contains("counters empty"))
    #expect(r.Total.priceHint.contains("No reliable price"))
    r.Total = .init(Records: 10, Unpriced: 2, APIUSD: 1.2)
    #expect(r.Total.priceHint.contains("8 of 10"))
    func meter(_ value: Double?, _ maximum: Double) -> Double? {
        BudgetMeter(title: "", amount: "", limit: "", value: value, maximum: maximum).fraction
    }
    #expect(meter(nil, 10) == nil && meter(100, 0) == nil)
    #expect(meter(5, 10) == 0.5 && meter(12, 10) == 1)
}

@MainActor @Test func capacityUsesTheSamePreviewAsTheDock() throws {
    let fixture = URL(filePath: #filePath).deletingLastPathComponent().appending(path: "../../Fixtures/usage.json")
    let snapshot = try UsageSnapshot.decodePreview(Data(contentsOf: fixture), now: .now)
    let report = TokenReport.sample(days: 7, group: "model", provider: "agy", preferences: .init(Enabled: true), snapshot: snapshot)
    #expect(report.Capacity.count == snapshot.providers.map(\.rows.count).reduce(0, +))
    #expect(report.Ready == 4)
    #expect(report.Capacity.first { $0.Account == "codex/personal" }?.Remaining == 12)
    #expect(report.Capacity.first { $0.Account == "agy/gemini" }?.Remaining == 46)
    #expect(report.Capacity.first { $0.Account == "kiro/credits" }?.balanceLabel?.hasSuffix("credits used") == true)
    #expect(report.Capacity.first { $0.Account == "kiro/credits" }?.Balance == "2,150 of 5,000 credits")
    #expect(report.Total.Records > 0 && report.Total.APIUSD == nil)
}

@Test func recoveryRequiresCompleteWindowsAndNewCodexEvidence() {
    var tracker = QuotaRecovery()
    var row = TokenReport.Window(Account: "codex/work", Source: "app-server", State: "limited", Window: "5h",
        Observed: 10, Reset: 100, Limit: 0, Remaining: 0, Identity: "a", WindowSet: "both")
    #expect(tracker.update([row]).isEmpty)
    row.State = "ready"
    row.Observed = 11
    row.WindowSet = "weekly"
    #expect(tracker.update([row]).isEmpty)
    row.Observed = 12
    #expect(tracker.update([row]).isEmpty)
    row.State = "limited"
    row.Observed = 13
    #expect(tracker.update([row]).isEmpty)
    row.State = "ready"
    row.Observed = 14
    #expect(tracker.update([row]).isEmpty)
    #expect(tracker.update([row]).isEmpty)
    row.Observed = 15
    #expect(tracker.update([row]) == ["codex/work has quota again"])
    row.State = "limited"
    row.Observed = 10
    #expect(tracker.update([row]).isEmpty)
    row.State = "ready"
    row.Observed = 16
    row.Reset = 120
    #expect(tracker.update([row]).isEmpty)
}

@MainActor @Test func calendarKeepsLocalDatesAndRejectsOutsideCells() throws {
    #expect(TokenCalendarLayout(first: "2026-02-29", count: 90) == nil)
    #expect(TokenCalendarLayout(first: "2026-01-01", count: 0) == nil)
    let leap = try #require(TokenCalendarLayout(first: "2024-02-29", count: 90))
    #expect(leap.offset == 3)
    #expect(leap.index(week: 0, row: 2) == nil)
    #expect(leap.index(week: 0, row: 3) == 0)
    #expect(leap.index(week: 1, row: 0) == 4)
    #expect(leap.index(week: 13, row: 1) == 89)
    #expect(leap.index(week: 13, row: 2) == nil)
    for days in [90, 365, 366] {
        for start in ["2024-01-01", "2024-03-10", "2026-12-12"] {
            let grid = try #require(TokenCalendarLayout(first: start, count: days))
            let size = CGSize(width: grid.weeks * 10 - 2, height: 68)
            var actual: [Int] = []
            for week in 0..<grid.weeks {
                for row in 0..<7 {
                    let point = CGPoint(x: 4 + week * 10, y: 4 + row * 10)
                    if let i = grid.index(at: point, size: size) { actual.append(i) }
                }
            }
            #expect(actual == Array(0..<days))
            #expect(grid.index(at: CGPoint(x: -1, y: 6), size: size) == nil)
            #expect(grid.index(at: CGPoint(x: 3, y: 72), size: size) == nil)
        }
    }
}

@MainActor @Test func creditDaysAreIndependentOfTokensAndOfTheActivityFilter() throws {
    var report = TokenReport.sample(days: 14, group: "provider", provider: "kiro", preferences: .init(Enabled: true))
    let dock = try #require(DockTokenSummary(report: report, provider: "kiro", visible: true))
    #expect(dock.credits == report.Total.creditText && dock.title == "Credits · 14d")
    #expect(dock.days.map(\.creditText) == report.Days.map(\.creditText))
    #expect(report.prefersCredits && report.Total.Records > 0)
    report.Total = .init(KiroCredits: 0.75)
    report.Days = [.init(Name: "a", KiroCredits: 0.75), .init(Name: "b", Tokens: 999)]
    #expect(report.prefersCredits && report.averageCreditText == report.Total.creditText)
    let strip = TokenStrip(days: report.Days, unit: .credits, tint: .green)
    #expect(strip.caption(1) == "b · No credit measurement")
    #expect(strip.caption(0)?.contains("Kiro credits") == true)
    report.Provider = ""
    #expect(report.prefersCredits)
    report.Total.Records = 1
    #expect(!report.prefersCredits)
    report.DockKiroCredits = nil
    let old = try #require(DockTokenSummary(report: report, provider: "kiro", visible: true))
    #expect(old.title == "Credits today" && old.credits == report.Today.creditText)
    report.Through = "2022-04-01"
    let stale = try #require(DockTokenSummary(report: report, provider: "kiro", visible: true))
    #expect(!stale.showsCredits)
    report.DockKiroCredits = [0.00001, 0]
    let previous = try #require(DockTokenSummary(report: report, provider: "kiro", visible: true))
    #expect(previous.credits?.hasPrefix("<") == true && previous.title.contains(report.Through))
}

@MainActor @Test func tooltipStaysInTheFormAndOffTheHoveredDay() throws {
    for width in [CGFloat(460), 670] {
        let bounds = CGRect(x: 20, y: 40, width: width, height: 420)
        let size = CGSize(width: width - 48, height: 100)
        for count in [90, 365] {
            let layout = try #require(TokenCalendarLayout(first: "2026-11-29", count: count))
            for i in 0..<count {
                let cell = layout.cell(at: i, size: size)
                #expect(layout.index(at: CGPoint(x: cell.midX, y: cell.midY), size: size) == i)
                for top in [bounds.minY, bounds.maxY - size.height] {
                    let hit = cell.offsetBy(dx: bounds.minX + 24, dy: top)
                    let tip = CGSize(width: 205, height: 102)
                    let origin = ActivityTipLayout.origin(cell: hit, tip: tip, bounds: bounds)
                    let box = CGRect(origin: origin, size: tip)
                    #expect(bounds.contains(box) && !box.intersects(hit))
                }
            }
        }
    }
}

@Test func coverageSignalsDoNotConfuseRetentionWithMissingUsage() {
    var report = TokenReport()
    report.Stats = .init(LastRecord: 1, Skipped: 0, Unavailable: 0, Duplicates: 0, Retained: 1)
    #expect(report.Stats?.partial == false)
    #expect(report.Stats?.retentionSummary == "History kept from 1 missing file")
    report.Stats?.RetainedPartial = 1
    #expect(report.Stats?.retentionSummary?.contains("1 partially imported") == true)
    #expect(report.Stats?.partial == false)
    report.Stats?.Unavailable = 1
    #expect(report.Stats?.partial == true)
    report.Month = .init(Records: 5, Unpriced: 5)
    #expect(report.monthlyCoverage?.contains("No reliable prices") == true)
    report.Month.Unpriced = 2
    report.Month.APIUSD = 12
    #expect(report.monthlyCoverage?.contains("3 of 5") == true)
    report.UnassignedTokens = 100
    report.Group = "account"
    #expect(report.assignmentSummary?.contains("100 unassigned") == true)
    report.Group = "model"
    #expect(report.assignmentSummary == nil)
}
