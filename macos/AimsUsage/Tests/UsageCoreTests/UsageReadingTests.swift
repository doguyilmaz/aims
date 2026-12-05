import Foundation
import Testing

@testable import UsageCore

private let now = Date(timeIntervalSince1970: 1_800_000_000)

private func provider(
    observed minutesAgo: Double, pct: Double = 99, limited: Bool = false, resetsIn: TimeInterval = 3_600,
    rowError: String? = nil, providerError: String? = nil
) throws -> UsageProvider {
    func text(_ value: String?) -> String { value.map { "\"\($0)\"" } ?? "null" }
    return try UsageSnapshot.decode(
        Data(
            """
            {"schemaVersion":1,"generatedAt":"\(now.ISO8601Format())","providers":[{"id":"codex","name":"Codex","installed":true,"error":\(text(providerError)),"rows":[
              {"id":"work","name":"work","error":\(text(rowError)),"observedAt":"\(now.addingTimeInterval(-minutesAgo * 60).ISO8601Format())",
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
