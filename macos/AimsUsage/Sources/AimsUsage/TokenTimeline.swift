import SwiftUI

struct TokenTimeline: View {
    let report: TokenReport
    let unit: ActivityUnit

    var body: some View {
        let days = report.Days
        let tint = AnalyticsPalette.tint(report.Provider)
        let grid = days.count >= 90 ? TokenCalendarLayout(first: report.From, count: days.count) : nil
        VStack(spacing: 7) {
            if let grid {
                TokenCalendar(days: days, unit: unit, layout: grid, tint: tint)
            } else {
                TokenStrip(days: days, unit: unit,
                           tint: tint, floating: true)
                    .frame(height: 26)
                    .accessibilityHint("Stronger color indicates more \(unit.name).")
            }
            HStack(spacing: 6) {
                Text(report.From)
                Spacer(minLength: 0)
                if grid != nil {
                    HStack(spacing: 3) {
                        Text("Less")
                        ForEach(0..<5, id: \.self) { i in
                            RoundedRectangle(cornerRadius: 2).fill(tint.opacity(0.18 + Double(i) * 0.205))
                                .frame(width: 9, height: 9)
                        }
                        Text("More")
                    }.help("Daily \(unit.name) relative to the highest day in this period. Gray means no measurement.")
                } else { Text("Daily \(unit.name)") }
                Spacer(minLength: 0)
                Text(report.Through)
            }
            .font(.caption).monospacedDigit().lineLimit(1).frame(height: 16)
            .foregroundStyle(.secondary)
        }
    }
}
