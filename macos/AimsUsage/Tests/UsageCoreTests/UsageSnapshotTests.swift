import Foundation
import Testing

@testable import UsageCore

@Test func preservesAccountGroupsAndResetInventory() throws {
    let snapshot = try UsageSnapshot.decode(
        Data(
            #"""
            {"schemaVersion":1,"generatedAt":"2026-11-12T00:00:00.123456Z","providers":[
              {"id":"codex","name":"Codex","installed":true,"refreshInterval":120,"rows":[
                {"id":"personal","name":"personal","windows":[{"label":"5h","pct":91,"resetsAt":"2026-11-12T01:00:00Z"}],"bankedResets":{"available":2,"credits":null},"observedAt":"2026-11-11T23:00:00Z"},
                {"id":"work","name":"work","windows":[],"bankedResets":null}]},
              {"id":"agy","name":"Antigravity","installed":true,"rows":[
                {"id":"argon","name":"Gemini 4 Argon","windows":[]},
                {"id":"carbon","name":"Gemini 4 Carbon","windows":[]}]}]}
            """#.utf8))
    #expect(snapshot.providers.count == 2)
    #expect(snapshot.providers[0].refreshInterval == 120)
    #expect(snapshot.providers[1].refreshInterval == nil)
    #expect(snapshot.providers[0].rows[0].bankedResets?.available == 2)
    #expect(snapshot.providers[0].rows[0].bankedResets?.credits == nil)
    #expect(snapshot.providers[0].rows[1].bankedResets == nil)
    #expect(snapshot.providers[1].rows.map(\.id) == ["argon", "carbon"])
    #expect(snapshot.generatedAt.timeIntervalSince1970 > 0)
}

@Test func decodesOptionalUsageAmountsAndLegacyDetail() throws {
    let snapshot = try UsageSnapshot.decode(Data(
        #"""
        {"schemaVersion":1,"generatedAt":"2026-11-12T00:00:00Z","providers":[
          {"id":"kiro","name":"Kiro","installed":true,"rows":[
            {"id":"credits","name":"Credits","detail":"3774.83 of 5000 credits","amount":{"used":3774.83,"limit":5000,"unit":"credits"}},
            {"id":"old","name":"Old reading","detail":"5000 credits allowance"}]},
          {"id":"opencode","name":"OpenCode","installed":true,"rows":[
            {"id":"budget","name":"Budget","detail":"$39.89 of $50","amount":{"used":39.89,"limit":50,"unit":"USD"}}]}]}
        """#.utf8))
    let credits = try #require(snapshot.providers[0].rows[0].amount)
    #expect(credits.used == Decimal(string: "3774.83"))
    #expect(credits.limit == 5_000)
    #expect(credits.unit == "credits")
    #expect(snapshot.providers[0].rows[1].amount == nil)
    #expect(snapshot.providers[0].rows[1].detail == "5000 credits allowance")

    let budget = try #require(snapshot.providers[1].rows[0].amount)
    #expect(budget.used == Decimal(string: "39.89"))
    #expect(budget.limit == 50)
    #expect(budget.unit == "USD")
    #expect(snapshot.providers[1].rows[0].detail == "$39.89 of $50")
}

@Test func pastResetRequiresRefreshWithoutChangingUsage() throws {
    let snapshot = try UsageSnapshot.decode(
        Data(
            #"""
            {"schemaVersion":1,"generatedAt":"2026-11-12T00:00:00Z","providers":[{"id":"codex","name":"Codex","installed":true,"rows":[{"id":"work","name":"work","windows":[{"label":"7d","pct":100,"resetsAt":"2026-11-11T00:00:00Z"}],"observedAt":"2026-11-10T00:00:00Z"}]}]}
            """#.utf8))
    let row = try #require(snapshot.providers.first?.rows.first)
    let window = try #require(row.windows?.first)
    #expect(window.needsRefresh(at: snapshot.generatedAt))
    #expect(window.validPercent == 100)
    #expect(row.isStale(at: snapshot.generatedAt))
    #expect(
        ResetPresentation.countdown(to: try #require(window.resetsAt), now: snapshot.generatedAt) == "Refresh needed")
}

@Test func rejectsUnsupportedSchema() {
    #expect(throws: UsageError.self) {
        try UsageSnapshot.decode(Data(#"{"schemaVersion":2,"generatedAt":"2026-11-12T00:00:00Z","providers":[]}"#.utf8))
    }
}
