import SwiftUI

struct TokenTimeline: View {
    let report: TokenReport
    @State private var hovered: Int?

    private var day: TokenReport.Metric? {
        guard let i = hovered, report.Days.indices.contains(i) else { return nil }
        return report.Days[i]
    }

    var body: some View {
        let days = report.Days
        VStack(spacing: 6) {
            TokenStrip(values: days.map(\.Tokens), dates: days.map(\.Name),
                       tint: AnalyticsPalette.tint(report.Provider), inspect: { hovered = $0 })
                .frame(height: 26)
                .accessibilityHint("Stronger color indicates more tokens.")
            HStack(spacing: 6) {
                if let day {
                    Text(day.Name)
                    Spacer(minLength: 0)
                    if day.Records > 0 {
                        ViewThatFits(in: .horizontal) {
                            HStack(spacing: 10) {
                                Text("\(day.Tokens.formatted()) tokens").fontWeight(.medium)
                                if let hit = day.hitText { Text("\(hit) cached").foregroundStyle(.secondary) }
                                if day.APIUSD != nil { Text("API \(day.price)").help(day.priceHint) }
                            }.fixedSize()
                            Text("\(day.Tokens.formatted()) tokens")
                        }
                    } else { Text("No measurements").foregroundStyle(.secondary) }
                } else {
                    Text(report.From)
                    Spacer(minLength: 0)
                    Text("Daily tokens")
                    Spacer(minLength: 0)
                    Text(report.Through)
                }
            }
            .font(.caption).monospacedDigit().lineLimit(1).frame(height: 16)
            .foregroundStyle(day == nil ? .secondary : .primary)
        }
        .onChange(of: report.From) { hovered = nil }
        .onChange(of: report.Through) { hovered = nil }
        .onChange(of: report.Provider) { hovered = nil }
    }
}
