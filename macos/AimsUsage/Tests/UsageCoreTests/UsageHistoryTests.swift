import Foundation
import Testing

@testable import UsageCore

private let rows = #"""
    "providers":[{"id":"claude","name":"Claude Code","installed":true,"rows":[{"id":"work","name":"work","windows":[{"label":"5h","pct":40},{"id":"weekly","label":"7d","pct":20}]}]}]
    """#

@Test func decodesTheUsageHistory() throws {
    let snapshot = try UsageSnapshot.decode(
        Data(
            #"""
            {"schemaVersion":1,"generatedAt":"2026-12-06T00:00:00Z",\#(rows),"customResets":[],
             "history":{"claude/work":{"5h":[[1796515200,12.5],[1796518800,40]],"weekly":[[1796515200,20]]}}}
            """#.utf8))
    let history = try #require(snapshot.history)
    let window = try #require(snapshot.providers.first?.rows.first?.windows)
    #expect(
        history.points(provider: "claude", row: "work", window: window[0]) == [
            UsagePoint(date: Date(timeIntervalSince1970: 1_796_515_200), percent: 12.5),
            UsagePoint(date: Date(timeIntervalSince1970: 1_796_518_800), percent: 40),
        ])
    // A window with an ID is keyed by it, not by its label.
    #expect(history.points(provider: "claude", row: "work", window: window[1]).count == 1)
    #expect(history.points(provider: "codex", row: "work", window: window[0]).isEmpty)
}

@Test func snapshotsWithoutOrWithAnUnreadableHistoryStillDecode() throws {
    let old = try UsageSnapshot.decode(
        Data(#"{"schemaVersion":1,"generatedAt":"2026-12-06T00:00:00Z",\#(rows)}"#.utf8))
    #expect(old.history == nil)
    #expect(old.providers.first?.rows.first?.windows?.count == 2)
    let odd = try UsageSnapshot.decode(
        Data(
            #"{"schemaVersion":1,"generatedAt":"2026-12-06T00:00:00Z",\#(rows),"history":{"claude/work":{"5h":[["x"]]}}}"#
                .utf8))
    #expect(odd.history == nil)
    #expect(odd.providers.count == 1)
}

@Test func inspectingHistorySnapsToRealSamplesAcrossResets() {
    let end = Date(timeIntervalSince1970: 1_796_515_200)
    let before = UsagePoint(date: end.addingTimeInterval(-120), percent: 99)
    let after = UsagePoint(date: end.addingTimeInterval(-30), percent: 1)
    let trend = UsageTrend(points: [after, before], end: end)
    #expect(trend.nearestSample(to: before.date) == before)
    #expect(trend.nearestSample(to: end.addingTimeInterval(-75)) == before)
    #expect(trend.nearestSample(to: end.addingTimeInterval(-74)) == after)
    #expect(trend.nearestSample(to: end) == after)
    #expect(trend.nearestSample(to: trend.start.addingTimeInterval(-1)) == nil)
    #expect(trend.nearestSample(to: end.addingTimeInterval(1)) == nil)
    #expect(UsageTrend(points: [after], end: end).nearestSample(to: end) == nil)
}

@Test func trendKeepsTheLastFourteenDaysAndNeedsTwoPoints() {
    let end = Date(timeIntervalSince1970: 1_796_515_200)
    let day: TimeInterval = 86_400
    let points = [
        UsagePoint(date: end.addingTimeInterval(-15 * day), percent: 99),
        UsagePoint(date: end.addingTimeInterval(-day), percent: 82),
        UsagePoint(date: end.addingTimeInterval(-2 * day), percent: 10),
        UsagePoint(date: end.addingTimeInterval(60), percent: 50),
    ]
    let trend = UsageTrend(points: points, end: end)
    #expect(trend.points.map(\.percent) == [10, 82])
    #expect(trend.isVisible)
    #expect(trend.peak == 82)
    #expect(trend.accessibilityLabel(window: "7d") == "7d trend over 14 days, peak 82%")
    #expect(!UsageTrend(points: Array(points[1...1]), end: end).isVisible)
    #expect(!UsageTrend(points: [], end: end).isVisible)
}
