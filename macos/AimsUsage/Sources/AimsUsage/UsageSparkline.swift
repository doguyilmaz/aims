import Charts
import SwiftUI
import UsageCore

extension EnvironmentValues {
    /// The overview's usage history; empty elsewhere, so other surfaces draw no trend lines.
    @Entry var usageHistory = UsageHistory.empty
}

/// A window's last 14 days as a compact line next to its reading. Hidden until there are two points.
struct UsageSparkline: View {
    let trend: UsageTrend
    let tint: Color
    let label: String
    var height: CGFloat = 12

    var isShown: Bool { trend.isVisible }

    var body: some View {
        if isShown {
            Chart(Array(trend.points.enumerated()), id: \.offset) { _, point in
                LineMark(x: .value("Time", point.date), y: .value("Used", point.percent))
                    .interpolationMethod(.linear)
                    .lineStyle(StrokeStyle(lineWidth: 1, lineCap: .round, lineJoin: .round))
                    .foregroundStyle(tint.opacity(0.72))
            }
            .chartXScale(domain: trend.start...trend.end)
            .chartYScale(domain: 0...max(100, trend.peak ?? 0))
            .chartXAxis(.hidden)
            .chartYAxis(.hidden)
            .chartLegend(.hidden)
            .frame(height: height)
            .help(trend.accessibilityLabel(window: label))
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(trend.accessibilityLabel(window: label))
        }
    }
}
