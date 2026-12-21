import Foundation
import Testing
@testable import AimsUsage
@testable import UsageCore

private func quotas(at now: Date, weekly: Int = 92) throws -> UsageSnapshot {
    try UsageSnapshot.decodePreview(Data("""
    {"schemaVersion":1,"generatedAt":"2026-09-01T00:00:00Z","providers":[
      {"id":"claude","name":"Claude","installed":true,"rows":[
        {"id":"work","name":"work","observedAt":"2026-09-01T00:00:00Z","windows":[
          {"label":"5h","pct":94},{"label":"7d","pct":23,"resetsAt":"2026-09-03T00:00:00Z"}]},
        {"id":"work/opus","name":"opus","observedAt":"2026-09-01T00:00:00Z","windows":[{"label":"7d","pct":99}]},
        {"id":"home","name":"home","observedAt":"2026-09-01T00:00:00Z","windows":[
          {"label":"7d","pct":\(weekly),"resetsAt":"2026-09-04T00:00:00Z"}]}]},
      {"id":"codex","name":"Codex","installed":true,"rows":[
        {"id":"a","name":"a","observedAt":"2026-09-01T00:00:00Z","windows":[
          {"label":"5h","pct":5},{"label":"7d","pct":60,"resetsAt":"2026-09-02T00:00:00Z"}]}]},
      {"id":"kiro","name":"Kiro","installed":true,"rows":[
        {"id":"credits","name":"credits","observedAt":"2026-09-01T00:00:00Z","windows":[{"label":"month","pct":43}]}]},
      {"id":"opencode","name":"OpenCode","installed":true,"rows":[
        {"id":"budget","name":"budget","observedAt":"2026-09-01T00:00:00Z","amount":{"unit":"USD","limit":50,"used":49},
         "windows":[{"label":"month","pct":98}]}]}]}
    """.utf8), now: now.addingTimeInterval(-1))
}

@MainActor @Test func providerOrderIsLocalAndRestoresManualPositions() throws {
    let suite = UUID().uuidString
    let defaults = try #require(UserDefaults(suiteName: suite))
    defer { defaults.removePersistentDomain(forName: suite) }
    let manual = ["opencode", "kiro", "codex", "claude"]
    defaults.set(manual, forKey: "providerOrder")
    let m = UsageModel(configHomeOverride: "", pathDefaults: defaults)
    m.snapshot = try quotas(at: m.summaryDate)
    func ids() -> [String] { m.displayProviders.map(\.id) }
    #expect(ids() == manual)
    m.quotaOrder = .least
    #expect(ids() == ["claude", "codex", "kiro", "opencode"])
    let claude = try #require(m.displayProviders.first)
    #expect(m.orderingBasis(claude)?.row.id == "home")
    m.setDockAccount(.account("work"), for: claude)
    #expect(ids() == ["codex", "kiro", "claude", "opencode"])
    m.setDockAccount(.account("missing"), for: claude)
    #expect(m.orderingBasis(claude) == nil)
    m.setDockAccount(.all, for: claude)
    m.quotaOrder = .most
    #expect(ids() == ["claude", "kiro", "codex", "opencode"])
    m.quotaOrder = .reset
    #expect(ids() == ["codex", "claude", "opencode", "kiro"])
    m.quotaPeriod = .weekly
    m.setProvider("codex", hidden: true)
    let restored = UsageModel(configHomeOverride: "", pathDefaults: defaults)
    restored.snapshot = m.snapshot
    #expect(restored.quotaOrder == .reset && restored.quotaPeriod == .weekly)
    #expect(restored.displayProviders.map(\.id) == ["claude", "opencode", "kiro"])
    restored.setProvider("codex", hidden: false)
    restored.quotaOrder = .manual
    #expect(restored.displayProviders.map(\.id) == manual)
    #expect(defaults.stringArray(forKey: "providerOrder") == manual)
}

@MainActor @Test func pinnedPeekKeepsPositionButReceivesNewData() throws {
    let suite = UUID().uuidString
    defer { UserDefaults.standard.removePersistentDomain(forName: suite) }
    let m = UsageModel(configHomeOverride: "", pathDefaults: try #require(UserDefaults(suiteName: suite)))
    m.snapshot = try quotas(at: m.summaryDate)
    m.quotaOrder = .least
    m.holdOrder(.dock, true)
    m.dockProvider = "claude"
    m.holdOrder(.dock, false)
    m.snapshot = try quotas(at: m.summaryDate, weekly: 12)
    #expect(m.displayProviders.first?.id == "claude")
    #expect(m.displayProviders.first?.rows.last?.windows?.first?.pct == 12)
    m.dockProvider = nil
    #expect(m.displayProviders.first?.id == "codex")
    m.error = "refresh failed"
    #expect(m.displayProviders.first?.id == "claude")
}

@MainActor @Test func invalidOrBlockedQuotaNeverBecomesBest() throws {
    let now = Date()
    let p = try #require(try quotas(at: now).providers.first)
    let windows = try #require(p.rows.first?.windows)
    #expect(QuotaPeriod.weekly.point(windows, observed: now, interval: nil, now: now)?.remaining == 77)
    for stamp in [nil, now.addingTimeInterval(1), now.addingTimeInterval(-601)] {
        #expect(QuotaPeriod.long.point(windows, observed: stamp, interval: 120, now: now) == nil)
    }
    for extra in [#""orderBlocked":true"#, #""errorKind":"rateLimited""#, #""error":"stale""#,
                  #""windows":[{"label":"7d","pct":100}]"#, #""windows":[{"label":"7d","pct":0,"pctUnknown":true}]"#,
                  #""windows":[{"label":"7d","pct":50},{"label":"5h","pct":100}]"#,
                  #""windows":[{"label":"7d","pct":12,"resetsAt":"2026-08-30T00:00:00Z"}]"#,
                  #""windows":[{"label":"7d","pct":30,"limited":true}]"#] {
        let field = extra.hasPrefix("\"windows\"") ? extra : extra + #","windows":[{"label":"7d","pct":90}]"#
        let data = Data("""
        {"schemaVersion":1,"generatedAt":"2026-09-01T00:00:00Z","providers":[
         {"id":"codex","name":"Codex","installed":true,"rows":[
         {"id":"work","name":"work","observedAt":"2026-08-31T23:59:00Z",\(field)}]}]}
        """.utf8)
        let provider = try #require(try UsageSnapshot.decodePreview(data, now: now).providers.first)
        #expect(QuotaOrder.least.best(in: provider, account: .all, period: .long, now: now) == nil)
    }
}

@MainActor @Test func capacityUsesSelectedPeriodWithoutTransferringForecast() throws {
    let raw = Data(#"{"Account":"codex/a","Source":"fixture","State":"ready","Window":"5h","Observed":0,"Reset":0,"Limit":5,"Pace":2,"Remaining":1,"Windows":[{"label":"5h","pct":99},{"label":"7d","pct":70,"resetsAt":"2026-09-03T00:00:00.123Z"},{"label":"month","pct":90},{"label":"1d","pct":20}]}"#.utf8)
    var r = try aimsDecoder().decode(TokenReport.Window.self, from: raw)
    let now = Date(timeIntervalSince1970: 1_788_220_800)
    r.Observed = Int64(now.timeIntervalSince1970 * 1000)
    let (weekly, _) = QuotaOrder.least.ranked(r, period: .long, now: now)
    #expect(weekly.Remaining == 30 && weekly.Window == "7d" && weekly.Reset > 0)
    #expect(weekly.Pace == nil && weekly.Limit == 0)
    #expect(QuotaOrder.least.ranked(r, period: .fiveHours, now: now).0.Pace == 2)
    #expect(QuotaOrder.least.ranked(r, period: .daily, now: now).0.Remaining == 80)
    #expect(QuotaOrder.least.ranked(r, period: .monthly, now: now).0.Remaining == 10)
    r.State = "held"
    #expect(QuotaOrder.least.ranked(r, period: .long, now: now).1 == nil)
    r.Windows = nil
    r.State = "ready"
    #expect(QuotaOrder.least.ranked(r, period: .long, now: now).0.Remaining == 1)
}

@MainActor @Test func tiesFavorSoonerResetThenSavedOrderAndCapacityRanksEveryProfile() throws {
    let suite = UUID().uuidString
    defer { UserDefaults.standard.removePersistentDomain(forName: suite) }
    let m = UsageModel(configHomeOverride: "", pathDefaults: try #require(UserDefaults(suiteName: suite)))
    m.snapshot = try quotas(at: m.summaryDate, weekly: 60)
    m.quotaOrder = .least
    #expect(m.displayProviders.first?.id == "codex")
    let same = QuotaPoint(label: "7d", remaining: 5, reset: .now)
    #expect(!QuotaOrder.least.precedes(same, same))
    #expect(!QuotaOrder.most.precedes(nil, nil))
    let report = TokenReport.sample(days: 30, group: "provider", provider: "", preferences: .init(Enabled: true),
                                    snapshot: m.snapshot)
    let readings = m.capacityReadings(report.Capacity)
    #expect(readings.map(\.row.Account) == ["codex/a", "claude/home", "kiro/credits", "claude/work", "opencode/budget"])
    #expect(readings.last?.ranked == false)
    #expect(readings.first?.row.Remaining == 40)
    #expect(report.Capacity.first?.Window == "5h")
}

@MainActor @Test func equalQuotasAndResetsKeepManualOrderAcrossRefreshes() throws {
    let suite = UUID().uuidString
    defer { UserDefaults.standard.removePersistentDomain(forName: suite) }
    let model = UsageModel(configHomeOverride: "", pathDefaults: try #require(UserDefaults(suiteName: suite)))
    let ids = ["kiro", "claude", "grok", "codex"]
    let providers = ids.map { id in
        """
        {"id":"\(id)","name":"\(id)","installed":true,"rows":[
          {"id":"work","name":"work","observedAt":"2026-09-01T00:00:00Z","windows":[
           {"label":"7d","pct":35,"resetsAt":"2026-09-04T00:00:00Z"}]}]}
        """
    }
    for saved in [["grok", "codex", "kiro", "claude"], ["codex", "grok", "claude", "kiro"]] {
        model.providerOrder = saved
        for list in [providers, Array(providers.reversed())] {
            let data = Data("""
            {"schemaVersion":1,"generatedAt":"2026-09-01T00:00:00Z","providers":[\(list.joined(separator: ","))]}
            """.utf8)
            model.snapshot = try UsageSnapshot.decodePreview(data, now: .now.addingTimeInterval(-1))
            let sample = TokenReport.sample(days: 1, group: "provider", provider: "", preferences: .init(Enabled: true),
                                            snapshot: model.snapshot)
            for order in QuotaOrder.allCases {
                model.quotaOrder = order
                #expect(model.displayProviders.map(\.id) == saved)
                #expect(model.capacityReadings(sample.Capacity).map(\.row.Account) == saved.map { $0 + "/work" })
            }
        }
    }
}

@MainActor @Test func automaticDockLimitShowsMostRemainingRegardlessOfProviderOrder() throws {
    let suite = UUID().uuidString
    let defaults = try #require(UserDefaults(suiteName: suite))
    defer { defaults.removePersistentDomain(forName: suite) }
    let m = UsageModel(configHomeOverride: "", pathDefaults: defaults)
    let now = m.summaryDate
    m.snapshot = try quotas(at: now)
    let provider = try #require(m.displayProviders.first)
    func ring() -> DockSummary { m.dockSummary(for: provider, now: now) }
    #expect(ring().percent == 23)
    m.quotaOrder = .least
    #expect(m.orderingBasis(provider)?.row.id == "home")
    #expect(ring().percent == 23)
    #expect(ring().monogram == "W")
    #expect(ring().explanation.contains("Work"))
    #expect(ring().explanation.contains("Weekly"))
    m.quotaOrder = .most
    #expect(ring().percent == 23)
    m.setDockFocus(.window("5h"), for: provider.id)
    #expect(ring().percent == 94)
    m.setDockFocus(.automatic, for: provider.id)
    m.setDockAccount(.account("work"), for: provider)
    m.quotaOrder = .least
    #expect(ring().percent == 23)
    m.quotaOrder = .manual
    #expect(ring().percent == 94)
    m.setDockAccount(.all, for: provider)
    #expect(ring().percent == 23)
    #expect(m.dockAccount(for: provider) == .all)
    #expect(m.dockFocus(for: provider.id) == .automatic)
}

@MainActor @Test func rankedRingOnlyShowsResetAlertsForTheDisplayedAccount() throws {
    let now = Date()
    let provider = try #require(try quotas(at: now).providers.first)
    let ranked = try #require(QuotaOrder.least.best(in: provider, account: .all, period: .long, now: now))
    #expect(ranked.row.id == "home")
    let work = ResetDeadline(id: "a", providerID: "claude", rowID: "work", title: "Work",
                             date: now.addingTimeInterval(3600), banked: false)
    let home = ResetDeadline(id: "b", providerID: "claude", rowID: "home", title: "Home",
                             date: now.addingTimeInterval(172800), banked: true)
    let summary = DockSummary(provider: provider, now: now, deadlines: [work, home], ranked: ranked)
    #expect(summary.resetAlert?.deadline == home)
    #expect(summary.deadlineNote?.hasPrefix("home · ") == true)
    #expect(DockSummary(provider: provider, now: now, deadlines: [work], ranked: ranked).resetAlert == nil)
    #expect(DockSummary(provider: provider, now: now, deadlines: [work, home]).resetAlert?.deadline == work)
}
