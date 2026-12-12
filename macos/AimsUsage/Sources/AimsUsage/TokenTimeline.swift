import SwiftUI

struct TokenTimeline: View {
    let report: TokenReport
    let unit: ActivityUnit
    @State private var hovered: Int?

    private var day: TokenReport.Metric? {
        guard let i = hovered, report.Days.indices.contains(i) else { return nil }
        return report.Days[i]
    }

    var body: some View {
        let days = report.Days
        let tint = AnalyticsPalette.tint(report.Provider)
        let grid = days.count >= 90 ? TokenCalendarLayout(first: report.From, count: days.count) : nil
        VStack(spacing: 7) {
            if let grid {
                TokenCalendar(days: days, unit: unit, layout: grid, tint: tint, hovered: $hovered)
            } else {
                TokenStrip(days: days, unit: unit,
                           tint: tint, inspect: { hovered = $0 })
                    .frame(height: 26)
                    .accessibilityHint("Stronger color indicates more \(unit.name).")
            }
            HStack(spacing: 6) {
                if let day {
                    Text(day.Name)
                    Spacer(minLength: 0)
                    if unit == .credits {
                        if let value = day.creditText {
                            Text("\(value) Kiro credits").fontWeight(.medium)
                        } else { Text("No credit measurement").foregroundStyle(.secondary) }
                    } else if day.Records > 0 {
                        ViewThatFits(in: .horizontal) {
                            HStack(spacing: 10) {
                                Text("\(day.Tokens.formatted()) tokens").fontWeight(.medium)
                                if let hit = day.hitText { Text("\(hit) cached").foregroundStyle(.secondary) }
                                if day.APIUSD != nil { Text("API \(day.price)").help(day.priceHint) }
                            }.fixedSize()
                            Text("\(day.Tokens.formatted()) tokens")
                        }
                    } else if let credits = day.creditText {
                        Text("\(credits) Kiro credits · No token measurements").foregroundStyle(.secondary)
                    } else { Text("No measurements").foregroundStyle(.secondary) }
                } else {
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
            }
            .font(.caption).monospacedDigit().lineLimit(1).frame(height: 16)
            .foregroundStyle(day == nil ? .secondary : .primary)
        }
        .onChange(of: unit) { hovered = nil }
        .onChange(of: report.From) { hovered = nil }
        .onChange(of: report.Through) { hovered = nil }
        .onChange(of: report.Provider) { hovered = nil }
    }
}
