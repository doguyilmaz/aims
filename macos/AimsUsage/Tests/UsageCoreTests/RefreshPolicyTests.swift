import Foundation
import Testing

@testable import UsageCore

private let start = Date(timeIntervalSince1970: 1_800_000_000)

private func snapshot(_ percent: Double, limited: Bool = false, resetsIn: TimeInterval = 3_600) throws -> UsageSnapshot
{
    let resets = start.addingTimeInterval(resetsIn).ISO8601Format()
    return try UsageSnapshot.decode(
        Data(
            """
            {"schemaVersion":1,"generatedAt":"\(start.ISO8601Format())","providers":[{"id":"codex","name":"Codex","installed":true,"rows":[
              {"id":"work","name":"work","observedAt":"\(start.ISO8601Format())","windows":[{"label":"5h","pct":\(percent),"limited":\(limited),"resetsAt":"\(resets)"}]}]}]}
            """.utf8))
}

private func minutes(_ value: Double) -> Date { start.addingTimeInterval(value * 60) }

@Test func fixedIntervalsIgnoreActivityAndNeverShortenAfterFailures() throws {
    var activity = UsageActivity()
    activity.observe(try snapshot(70), at: start)
    let hot = try snapshot(90)
    activity.observe(hot, at: minutes(1))
    for cadence in RefreshPolicy.Cadence.allCases where cadence != .adaptive {
        for time in [minutes(2), minutes(40)] {
            let intervals = (0...3).map {
                RefreshPolicy.interval(snapshot: hot, activity: activity, now: time, failures: $0, cadence: cadence)
            }
            #expect(intervals.first == .seconds(60 * cadence.rawValue))
            #expect(intervals == intervals.sorted())
            #expect(intervals.last == .seconds(min(60 * cadence.rawValue * 8, 3_600)))
        }
    }
}

@Test func refreshesFastOnlyWhileANearLimitAccountIsInUse() throws {
    var activity = UsageActivity()
    activity.observe(try snapshot(70), at: start)
    let near = try snapshot(80)
    activity.observe(near, at: minutes(1))
    #expect(RefreshPolicy.interval(snapshot: near, activity: activity, now: minutes(2)) == RefreshPolicy.active)
    #expect(RefreshPolicy.interval(snapshot: near, activity: activity, now: minutes(17)) == RefreshPolicy.standard)

    var below = UsageActivity()
    below.observe(try snapshot(60), at: start)
    let rising = try snapshot(79)
    below.observe(rising, at: minutes(1))
    #expect(RefreshPolicy.interval(snapshot: rising, activity: below, now: minutes(2)) == RefreshPolicy.inUse)
}

@Test func nearLimitWithoutUseOrAfterTheResetIsNotHot() throws {
    var activity = UsageActivity()
    let quiet = try snapshot(90)
    activity.observe(quiet, at: start)
    activity.observe(quiet, at: minutes(1))
    #expect(RefreshPolicy.interval(snapshot: quiet, activity: activity, now: minutes(2)) == RefreshPolicy.standard)

    var used = UsageActivity()
    used.observe(try snapshot(80, resetsIn: 60), at: start)
    let reset = try snapshot(96, resetsIn: 60)
    used.observe(reset, at: minutes(0.5))
    #expect(RefreshPolicy.interval(snapshot: reset, activity: used, now: minutes(2)) == RefreshPolicy.inUse)
}

@Test func goesIdleOnlyAfterHalfAnHourWithoutUse() throws {
    var activity = UsageActivity()
    let reading = try snapshot(20)
    activity.observe(reading, at: start)
    #expect(RefreshPolicy.interval(snapshot: reading, activity: activity, now: minutes(29)) == RefreshPolicy.standard)
    #expect(RefreshPolicy.interval(snapshot: reading, activity: activity, now: minutes(30)) == RefreshPolicy.idle)
    activity.observe(try snapshot(25), at: minutes(40))
    #expect(RefreshPolicy.interval(snapshot: reading, activity: activity, now: minutes(60)) == RefreshPolicy.standard)
    #expect(RefreshPolicy.interval(snapshot: reading, activity: activity, now: minutes(71)) == RefreshPolicy.idle)
    #expect(RefreshPolicy.interval(snapshot: nil, activity: UsageActivity(), now: start) == RefreshPolicy.standard)
}

@Test func aDroppingPercentageIsAResetNotUse() throws {
    var activity = UsageActivity()
    activity.observe(try snapshot(90), at: start)
    let dropped = try snapshot(85)
    activity.observe(dropped, at: minutes(31))
    #expect(RefreshPolicy.interval(snapshot: dropped, activity: activity, now: minutes(32)) == RefreshPolicy.idle)
}

@Test func failedRefreshesBackOffUpToTheIdleInterval() throws {
    let reading = try snapshot(20)
    var activity = UsageActivity()
    activity.observe(reading, at: start)
    let intervals = (0...5).map {
        RefreshPolicy.interval(snapshot: reading, activity: activity, now: minutes(1), failures: $0)
    }
    #expect(
        intervals == [.seconds(300), .seconds(600), .seconds(600), .seconds(600), .seconds(600), .seconds(600)])

    var hot = UsageActivity()
    hot.observe(try snapshot(81), at: start)
    let near = try snapshot(90)
    hot.observe(near, at: minutes(1))
    #expect(RefreshPolicy.interval(snapshot: near, activity: hot, now: minutes(2), failures: 1) == .seconds(120))
    #expect(RefreshPolicy.interval(snapshot: near, activity: hot, now: minutes(2), failures: 4) == RefreshPolicy.idle)
}
