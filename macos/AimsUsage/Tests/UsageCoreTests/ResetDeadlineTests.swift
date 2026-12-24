import Foundation
import Testing

@testable import UsageCore

private let snapshotJSON = #"""
    {"schemaVersion":1,"generatedAt":"2026-12-03T00:00:00Z","providers":[
      {"id":"claude","name":"Claude","installed":true,"rows":[{"id":"work","name":"work","bankedResets":{"available":2,"credits":[
        {"id":"a","kind":"full","status":"available","title":"Full reset","expiresAt":"2026-12-11T00:00:00Z"},
        {"id":"b","kind":"full","status":"used","expiresAt":"2026-12-05T00:00:00Z"},
        {"id":"c","kind":"full","status":"available"}]}}]}],
      "customResets":[{"id":"r1","provider":"agy","row":"carbon","label":"Carbon reset","at":"2026-12-04T12:00:00Z"}]}
    """#

@Test func deadlinesCoverAvailableExpiringResetsAndReminders() throws {
    let snapshot = try UsageSnapshot.decode(Data(snapshotJSON.utf8))
    let deadlines = snapshot.resetDeadlines
    #expect(deadlines.map(\.id) == ["custom:r1", "banked:claude/work/a"])
    #expect(deadlines[1].kind == .banked && deadlines[1].rowID == "work" && deadlines[1].title == "Full reset")
}

@Test func remindersAreScheduledAheadAndOnlyTheLatestPassedOneIsDue() throws {
    let deadlines = try UsageSnapshot.decode(Data(snapshotJSON.utf8)).resetDeadlines
    let now = try Date("2026-12-03T00:00:00Z", strategy: .iso8601)
    let plan = ResetReminderPlan.make(deadlines, now: now)
    #expect(
        plan.upcoming.map(\.id) == [
            "custom:r1#1d", "banked:claude/work/a#7d", "banked:claude/work/a#3d", "banked:claude/work/a#1d",
        ])
    #expect(plan.due.map(\.id) == ["custom:r1#3d"])
    #expect(plan.upcoming[1].fireDate == (try Date("2026-12-04T00:00:00Z", strategy: .iso8601)))
    let later = ResetReminderPlan.make(deadlines, now: try Date("2026-12-12T00:00:00Z", strategy: .iso8601))
    #expect(later.upcoming.isEmpty && later.due.isEmpty)
}

@Test func aSignInEndIsADeadlineWithNoticeThreeDaysAndOneDayAhead() throws {
    let snapshot = try UsageSnapshot.decode(Data(#"""
        {"schemaVersion":1,"generatedAt":"2026-12-03T00:00:00Z","providers":[
          {"id":"claude","name":"Claude","installed":true,"rows":[
            {"id":"work","name":"work","loginEndsAt":"2026-12-08T00:00:00.123Z"},{"id":"work/fable","name":"work · Fable"}]}]}
        """#.utf8))
    let deadlines = snapshot.resetDeadlines
    #expect(deadlines.map(\.id) == ["login:claude/work"] && deadlines[0].kind == .signIn)
    let plan = ResetReminderPlan.make(deadlines, now: snapshot.generatedAt)
    #expect(plan.upcoming.map(\.id) == ["login:claude/work#3d", "login:claude/work#1d"] && plan.due.isEmpty)
    let day: TimeInterval = 86_400
    let end = deadlines[0].date
    #expect(!LoginEnd.isSoon(end, now: end.addingTimeInterval(-3 * day)))
    #expect(LoginEnd.isSoon(end, now: end.addingTimeInterval(-3 * day + 1)))
    #expect(!LoginEnd.isSoon(end, now: end) && !LoginEnd.isSoon(nil, now: end))
}
