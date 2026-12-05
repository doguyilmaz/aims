import Foundation
import SwiftUI
import Testing
import UsageCore

@testable import AimsUsage

@MainActor @Test func sparklineIsHiddenBelowTwoPoints() {
    let end = Date(timeIntervalSince1970: 1_796_515_200)
    let one = [UsagePoint(date: end.addingTimeInterval(-3_600), percent: 30)]
    let two = one + [UsagePoint(date: end, percent: 45)]
    #expect(!UsageSparkline(trend: UsageTrend(points: [], end: end), tint: .teal, label: "5h").isShown)
    #expect(!UsageSparkline(trend: UsageTrend(points: one, end: end), tint: .teal, label: "5h").isShown)
    #expect(UsageSparkline(trend: UsageTrend(points: two, end: end), tint: .teal, label: "5h").isShown)
}

@MainActor @Test func previewFixtureHasATrendForEveryWindow() throws {
    let url = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
        .deletingLastPathComponent().appendingPathComponent("Fixtures/usage.json")
    let snapshot = try UsageSnapshot.decode(Data(contentsOf: url))
    var history = try #require(snapshot.history)
    history.asOf = snapshot.generatedAt
    for provider in snapshot.providers {
        for row in provider.rows {
            for window in row.windows ?? [] {
                let trend = history.trend(provider: provider.id, row: row.id, window: window, now: .now)
                #expect(trend.isVisible, "\(provider.id)/\(row.id) \(window.label)")
            }
        }
    }
}
