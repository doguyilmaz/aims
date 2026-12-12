import Foundation
import SwiftUI
import Testing
import UsageCore

@testable import AimsUsage

@MainActor @Test func trendFitsBesideTheReadingAndWrapsOnlyWhenNecessary() throws {
    let now = Date()
    let window = try JSONDecoder().decode(UsageWindow.self, from: Data(#"{"label":"5h","pct":72}"#.utf8))
    let reading = WindowReading(window: window, state: .current, now: now)
    let points = [UsagePoint(date: now.addingTimeInterval(-300), percent: 66), UsagePoint(date: now, percent: 72)]
    func height(_ width: CGFloat, history: [UsagePoint], pinned: Bool = false, overview: Bool = false) -> CGFloat {
        NSHostingView(rootView: UsageMetricView(
            reading: reading, tint: .orange, now: now, trend: UsageTrend(points: history, end: now)
        ).environment(\.inspectableTrends, pinned || overview)
            .environment(\.allowWrappedInspection, overview)
            .frame(width: width).fixedSize(horizontal: false, vertical: true)).fittingSize.height
    }
    let plain = height(110, history: [])
    #expect(plain > 0)
    #expect(height(110, history: points) == plain)
    #expect(height(80, history: points) > height(80, history: []))
    #expect(height(80, history: points, overview: true) == height(80, history: points))
    // Pinning never adds another line or moves the reset countdown.
    for width: CGFloat in [80, 108, 232] {
        #expect(height(width, history: points, pinned: true) == height(width, history: []))
    }
}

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
