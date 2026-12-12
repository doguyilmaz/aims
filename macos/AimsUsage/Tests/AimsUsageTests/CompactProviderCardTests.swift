import Foundation
import Testing
import UsageCore

@testable import AimsUsage

@MainActor @Test func providerHeadingOnlyShowsOneCurrentBalance() throws {
    let now = Date(timeIntervalSince1970: 2_000)
    let decoder = JSONDecoder()
    decoder.dateDecodingStrategy = .secondsSince1970
    func provider(_ rows: String, id: String = "kiro") throws -> UsageProvider {
        try decoder.decode(UsageProvider.self, from: Data("""
            {"id":"\(id)","name":"Meter","installed":true,"rows":[\(rows)]}
            """.utf8))
    }

    let credit = #"""
        {"id":"credits","name":"Credits","plan":"Kiro Pro Max","observedAt":1900,
         "amount":{"used":2150,"limit":5000,"unit":"credits"},
         "windows":[{"label":"month","pct":43,"resetsAt":2100}]}
        """#
    let kiro = try provider(credit)
    let card = CompactProviderCard(provider: kiro)
    #expect(ProviderStyle.planLabel(kiro.rows.first?.plan) == "Pro Max")
    #expect(card.headingAmount(at: now)?.used == 2150)
    #expect(card.headingAmount(at: now.addingTimeInterval(100)) == nil)
    #expect(CompactProviderCard(provider: kiro, refreshFailed: true).headingAmount(at: now) == nil)
    #expect(CompactProviderCard(provider: kiro, showHeading: false).headingAmount(at: now) == nil)

    let budget = #"""
        {"id":"one","name":"Workspace","observedAt":1900,"amount":{"used":55,"limit":50,"unit":"USD"}}
        """#
    let single = try provider(budget, id: "opencode")
    let cost = CompactProviderCard(provider: single)
    #expect(cost.headingAmount(at: now)?.isOverLimit == true)
    #expect(cost.headingAmount(at: now.addingTimeInterval(ReadingState.staleAfter)) == nil)
    let multiple = try provider(budget + "," + budget.replacingOccurrences(of: "one", with: "two"), id: "opencode")
    #expect(CompactProviderCard(provider: multiple).headingAmount(at: now) == nil)
    let other = credit.replacingOccurrences(of: "Pro Max", with: "Pro").replacingOccurrences(of: "credits", with: "extra")
    let distinct = try provider(credit + "," + other)
    #expect(ProviderCardEntry.entries(for: distinct).count == 2)
}

@MainActor @Test func openCodeLabelsOnlyCombineLimitsFromTheSameProfile() throws {
    func labels(_ rows: String, id: String = "opencode") throws -> OpenCodeLimits? {
        let provider = try JSONDecoder().decode(UsageProvider.self, from: Data("""
            {"id":"\(id)","name":"Meter","installed":true,"rows":[\(rows)]}
            """.utf8))
        return OpenCodeLimits(provider)
    }
    let go = #"{"id":"a/go","name":"Workspace · Go","profile":"a","limitKind":"go"}"#
    let budget = #"{"id":"a/b","name":"Workspace","profile":"a","limitKind":"console"}"#
    let other = #"{"id":"b/c","name":"Workspace","profile":"b","limitKind":"console"}"#
    let unknown = #"{"id":"go","name":"Go","amount":{"used":12,"limit":50,"unit":"USD"}}"#
    #expect(try labels(go) == .go)
    #expect(try labels(budget) == .console)
    #expect(try labels(go + "," + budget) == .both)
    #expect(try labels(budget + "," + go) == .both)
    #expect(try labels(go + "," + other) == nil)
    #expect(try labels(unknown) == nil)
    #expect(try labels("") == nil)
    #expect(try labels(budget, id: "kiro") == nil)
}

@MainActor @Test func openCodeCardKeepsProfileAndReadingIdentities() throws {
    let decoder = JSONDecoder()
    decoder.dateDecodingStrategy = .secondsSince1970
    func provider(_ rows: String...) throws -> UsageProvider {
        try decoder.decode(UsageProvider.self, from: Data("""
            {"id":"opencode","name":"OpenCode","installed":true,"rows":[\(rows.joined(separator: ","))]}
            """.utf8))
    }
    let go = #"""
        {"id":"personal/go","name":"personal · Example · Go","profile":"personal","limitKind":"go",
         "observedAt":1900,"windows":[{"label":"rolling","pct":12},{"label":"7d","pct":18},{"label":"month","pct":35}]}
        """#
    let budget = #"""
        {"id":"personal/b1","name":"personal · Example","profile":"personal","limitKind":"console",
         "observedAt":1900,"amount":{"used":33.5,"limit":50,"unit":"USD"},"windows":[{"label":"budget","pct":67}]}
        """#
    let now = Date(timeIntervalSince1970: 2000)
    let combined = try provider(budget, go)
    let cards = ProviderCardEntry.entries(for: combined)
    #expect(cards.count == 1)
    let card = try #require(cards.first)
    #expect(card.title == "Personal")
    #expect(card.limits == .both)
    #expect(card.row.name == "personal · Example")
    #expect(card.sources.map(\.id) == ["personal/go", "personal/b1"])
    #expect(card.windows.map(\.source) == ["personal/go", "personal/go", "personal/go", "personal/b1"])
    #expect(!DockAccountFocus.all.canChoose(in: combined))
    #expect(DockAccountFocus.account("personal").title(in: combined) == "Personal")
    #expect(CompactProviderCard(provider: combined).headingAmount(at: now)?.limit == 50)
    #expect(CompactProviderCard(provider: combined, showHeading: false).headingAmount(at: now) == nil)
    #expect(try ProviderCardEntry.entries(for: provider(budget)).first?.title == "Personal")
    let other = budget.replacingOccurrences(of: "personal", with: "work")
    let multiple = try provider(go, budget, other)
    #expect(DockAccountFocus.all.canChoose(in: multiple))
    #expect(ProviderCardEntry.entries(for: multiple).map(\.title) == ["Personal", "Work"])
    #expect(CompactProviderCard(provider: multiple).headingAmount(at: now) == nil)
    for separate in [
        other,
        budget.replacingOccurrences(of: "Example", with: "Example · Model"),
        budget.replacingOccurrences(of: "1900", with: "1800"),
        budget.replacingOccurrences(of: "1900", with: #"1900,"error":"Unavailable""#),
    ] {
        #expect(try ProviderCardEntry.entries(for: provider(go, separate)).count == 2)
    }
    let extra = budget.replacingOccurrences(of: "/b1", with: "/b2")
    #expect(try ProviderCardEntry.entries(for: provider(go, budget, extra)).count == 3)
    let native = go.replacingOccurrences(of: #""profile":"personal","#, with: "")
        .replacingOccurrences(of: "personal · ", with: "")
    #expect(try ProviderCardEntry.entries(for: provider(native)).first?.title == "Example")
}
