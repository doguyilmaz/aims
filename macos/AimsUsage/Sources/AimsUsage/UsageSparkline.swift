import Charts
import SwiftUI
import UsageCore

extension EnvironmentValues {
    /// Only the overview and pinned standard Dock details supply history.
    @Entry var usageHistory = UsageHistory.empty
    @Entry var inspectableTrends = false
    /// The overview has room for wrapped history. Pinning the Dock must preserve row heights.
    @Entry var allowWrappedInspection = false
}

struct TrendInspection: Equatable {
    let label: String
    let point: UsagePoint

    var value: String { String(format: "%.0f%% used", point.percent) }
}

struct TrendInspectionKey: PreferenceKey {
    static let defaultValue: TrendInspection? = nil
    static func reduce(value: inout TrendInspection?, nextValue: () -> TrendInspection?) {
        if let next = nextValue() { value = next }
    }
}

/// A window's last 14 days as a compact line next to its reading. Hidden until there are two points.
struct UsageSparkline: View {
    let trend: UsageTrend
    let tint: Color
    let label: String
    var height: CGFloat = 12
    @Environment(\.inspectableTrends) private var inspectable

    var isShown: Bool { trend.isVisible }

    var body: some View {
        if isShown {
            let chart = Chart(Array(trend.points.enumerated()), id: \.offset) { _, point in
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
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(trend.accessibilityLabel(window: label))
            if inspectable {
                chart.chartOverlay { proxy in
                    TrendPointer(proxy: proxy, trend: trend, label: label, tint: tint)
                }
            } else {
                chart.help(trend.accessibilityLabel(window: label))
            }
        }
    }
}

/// Keep the pointer local to its chart. Only a changed sample reaches the panel footer.
private struct TrendPointer: View {
    let proxy: ChartProxy
    let trend: UsageTrend
    let label: String
    let tint: Color
    @State private var point: UsagePoint?

    var body: some View {
        GeometryReader { geometry in
            if let frame = proxy.plotFrame {
                let plot = geometry[frame]
                Color.clear.contentShape(Rectangle())
                    .onContinuousHover { phase in
                        guard case .active(let location) = phase,
                            let date = proxy.value(atX: location.x - plot.minX, as: Date.self)
                        else { point = nil; return }
                        // Do not snap across the empty part of a short history.
                        guard let nearest = trend.nearestSample(to: date),
                            let x = proxy.position(forX: nearest.date),
                            abs(plot.minX + x - location.x) <= 6
                        else { point = nil; return }
                        point = nearest
                    }
                if let point, let position = proxy.position(for: (x: point.date, y: point.percent)) {
                    Circle().fill(tint).frame(width: 6, height: 6)
                        .overlay(Circle().stroke(.background, lineWidth: 1))
                        .position(x: plot.minX + position.x, y: plot.minY + position.y)
                        .allowsHitTesting(false)
                        .preference(key: TrendInspectionKey.self, value: TrendInspection(label: label, point: point))
                }
            }
        }
        .onChange(of: trend) { point = nil }
    }
}
