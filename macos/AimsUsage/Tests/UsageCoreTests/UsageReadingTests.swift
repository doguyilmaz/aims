import Foundation
import Testing

@testable import UsageCore

private let now = Date(timeIntervalSince1970: 1_800_000_000)

private func provider(
    observed minutesAgo: Double, pct: Double = 99, limited: Bool = false, resetsIn: TimeInterval = 3_600,
    rowError: String? = nil, errorKind: String? = nil, providerError: String? = nil, restUntil: Date? = nil
) throws -> UsageProvider {
    func text(_ value: String?) -> String { value.map { "\"\($0)\"" } ?? "null" }
    return try UsageSnapshot.decode(
        Data(
            """
            {"schemaVersion":1,"generatedAt":"\(now.ISO8601Format())","providers":[{"id":"codex","name":"Codex","installed":true,"error":\(text(providerError)),"rows":[
              {"id":"work","name":"work","error":\(text(rowError)),"errorKind":\(text(errorKind)),
               "restUntil":\(text(restUntil?.ISO8601Format())),"observedAt":"\(now.addingTimeInterval(-minutesAgo * 60).ISO8601Format())",
               "windows":[{"label":"5h","pct":\(pct),"limited":\(limited),"resetsAt":"\(now.addingTimeInterval(resetsIn).ISO8601Format())"}]}]}]}
            """.utf8)
    ).providers[0]
}

private func reading(_ provider: UsageProvider, refreshFailed: Bool = false) throws -> WindowReading {
    let row = provider.rows[0]
    let state = ReadingState(row: row, provider: provider, refreshFailed: refreshFailed, now: now)
    return WindowReading(window: try #require(row.windows?.first), state: state, now: now)
}

@Test func onlyACurrentReadingWarns() throws {
    let critical = try reading(provider(observed: 5, pct: 96))
    #expect(critical.state == .current && critical.warns && critical.level == .critical)
    #expect(try reading(provider(observed: 5, pct: 86)).level == .near)
    #expect(try reading(provider(observed: 5, pct: 84)).level == .normal)
    #expect(try reading(provider(observed: 5, pct: 10, limited: true)).blocked)
    #expect(try reading(provider(observed: 44, pct: 96)).warns)
}

@Test func aStaleReadingKeepsItsValueButNeverWarns() throws {
    for minutes in [46.0, -5] {
        let stale = try reading(provider(observed: minutes, pct: 99, limited: true))
        guard case .stale = stale.state else { Issue.record("\(minutes): \(stale.state)"); continue }
        #expect(stale.percent == 99)
        #expect(stale.dimmed && !stale.warns && !stale.blocked && stale.level == .normal)
    }
    #expect(try reading(provider(observed: 50)).state.note(now: now) == "Stale · 50m")
    #expect(try reading(provider(observed: 3 * 60)).state.note(now: now) == "Stale · 3h")
}

@Test func anAccountNeverReadIsNotCalledStale() {
    #expect(ReadingState.stale(observedAt: nil).note(now: now) == "No reading yet")
    #expect(ReadingState.stale(observedAt: nil).detail == "No usage reading yet")
    #expect(ReadingState.failed(lastGood: nil).note(now: now) == "Couldn't read")
    #expect(ReadingState.failed(lastGood: nil).detail == "Couldn't read usage")
}

@Test func aFailedReadKeepsTheLastGoodValueAndNeverCountsAsALimit() throws {
    let cases = [
        try reading(provider(observed: 10, limited: true, rowError: "timeout")),
        try reading(provider(observed: 10, limited: true, providerError: "refresh failed")),
        try reading(provider(observed: 10, limited: true), refreshFailed: true),
    ]
    for failed in cases {
        #expect(failed.state == .failed(lastGood: now.addingTimeInterval(-600)))
        #expect(failed.percent == 99)
        #expect(!failed.warns && !failed.blocked && failed.level == .normal)
        #expect(failed.state.note(now: now) == "Couldn't read · 10m")
        #expect(failed.state.detail?.hasPrefix("Couldn't read usage; showing the last good reading from ") == true)
    }
}

@Test func aWindowPastItsResetShowsNoOldPercentageAndNeverWarns() throws {
    let reset = try reading(provider(observed: 5, pct: 100, limited: true, resetsIn: -60))
    #expect(reset.isReset)
    #expect(reset.percent == nil)
    #expect(!reset.warns && !reset.blocked && reset.level == .normal)
}

@Test func aFreshRateLimitedReadingKeepsItsNormalPresentation() throws {
    let provider = try provider(
        observed: 29, pct: 12, rowError: "Claude asked aims to wait before checking usage again.",
        errorKind: "rateLimited", restUntil: now.addingTimeInterval(180))
    let row = try #require(provider.rows.first)
    let fresh = try reading(provider)
    #expect(fresh.state == .current)
    #expect(fresh.percent == 12 && !fresh.dimmed)
    #expect(fresh.state.note(now: now) == nil)
    #expect(row.issue == nil && row.actionableError == nil)
    #expect(row.rateLimitHelp(at: now) == "Claude asked aims to wait. Next check in 3 min or later.")
    #expect(ReadingState.timeAgo(since: try #require(row.observedAt), now: now) == "29 min ago")
}

@Test func aStaleRateLimitedReadingShowsOnlyAQuietNote() throws {
    for minutes in [30.0, 35.0] {
        let provider = try provider(
            observed: minutes, limited: true, rowError: "Claude asked aims to wait.", errorKind: "rateLimited")
        let row = try #require(provider.rows.first)
        let stale = try reading(provider)
        #expect(stale.state == .rateLimited(lastGood: row.observedAt))
        #expect(stale.percent == 99 && stale.dimmed && !stale.warns && !stale.blocked)
        #expect(stale.state.note(now: now) == "Couldn't refresh — showing reading from \(Int(minutes)) min ago")
        #expect(row.issue == nil && row.actionableError == nil)
    }
}

@Test func rateLimitingDoesNotHideARealRefreshFailure() throws {
    let provider = try provider(
        observed: 10, rowError: "Claude asked aims to wait.", errorKind: "rateLimited",
        providerError: "Cache unreadable")
    let failed = try reading(provider)
    #expect(failed.state == .failed(lastGood: now.addingTimeInterval(-600)))
    #expect(failed.state.note(now: now) == "Couldn't read · 10m")
}

@Test func anOlderCLIRateLimitAlsoKeepsAFreshReading() throws {
    let provider = try provider(
        observed: 10,
        rowError: "Claude usage is temporarily rate limited; the previous measurement is retained. Retry Refresh later.",
        errorKind: "failed")
    #expect(try reading(provider).state == .current)
    #expect(provider.rows.first?.issue == nil)
}

@Test func aProviderIsOverdueOnlyAfterItsOwnInterval() throws {
    func overdue(interval: String, minutes: [Double]) throws -> Bool {
        let rows = minutes.enumerated().map {
            #"{"id":"\#($0.offset)","name":"row","observedAt":"\#(now.addingTimeInterval(-$0.element * 60).ISO8601Format())"}"#
        }.joined(separator: ",")
        let json = #"{"id":"agy","name":"Antigravity","installed":true\#(interval),"rows":[\#(rows)]}"#
        return try aimsDecoder().decode(UsageProvider.self, from: Data(json.utf8)).isRefreshOverdue(at: now)
    }
    let quarterHour = #","refreshInterval":900"#
    #expect(try !overdue(interval: quarterHour, minutes: [1, 16]))
    #expect(try overdue(interval: quarterHour, minutes: [1, 18]))
    #expect(try overdue(interval: #","refreshInterval":120"#, minutes: [5]))
    #expect(try !overdue(interval: quarterHour, minutes: []))
    #expect(try !overdue(interval: "", minutes: [600]))
}

@Test func aRowNamesTheModelsThatShareItsLimits() throws {
    func shared(_ models: String) throws -> String? {
        let json = #"{"id":"gemini","name":"Gemini Models"\#(models)}"#
        return try aimsDecoder().decode(UsageRow.self, from: Data(json.utf8)).sharedModels
    }
    #expect(try shared(#","models":["Gemini Neon","Gemini Hydrogen"]"#) == "Shared by Gemini Neon, Gemini Hydrogen")
    #expect(try shared(#","models":[]"#) == nil)
    #expect(try shared("") == nil)
}
