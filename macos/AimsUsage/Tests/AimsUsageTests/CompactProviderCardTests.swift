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
    #expect(ProviderStyle.sharedMeterPlan(kiro) == "Pro Max")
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
    #expect(ProviderStyle.sharedMeterPlan(single) == nil)
    let multiple = try provider(budget + "," + budget.replacingOccurrences(of: "one", with: "two"), id: "opencode")
    #expect(CompactProviderCard(provider: multiple).headingAmount(at: now) == nil)
    let other = credit.replacingOccurrences(of: "Pro Max", with: "Pro").replacingOccurrences(of: "credits", with: "extra")
    let distinct = try provider(credit + "," + other)
    #expect(ProviderStyle.sharedMeterPlan(distinct) == nil)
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
