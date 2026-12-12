import SwiftUI

struct TokenShare: View {
    let item: TokenReport.Metric
    let report: TokenReport
    @State private var hovered = false

    var body: some View {
        let share = Double(item.Tokens) / Double(max(1, report.Total.Tokens))
        let percent = share.formatted(.percent.precision(.fractionLength(1)))
        ZStack {
            ProgressView(value: share)
                .tint(AnalyticsPalette.rowTint(item.Name, group: report.Group, provider: report.Provider))
                .opacity(hovered ? 0 : 1)
            if hovered {
                Text(percent).font(.caption.weight(.medium)).monospacedDigit().lineLimit(1)
            }
        }
        .frame(width: 68, height: 18).contentShape(Rectangle())
        .onHover { hovered = $0 }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Share of tokens")
        .accessibilityValue(percent)
        .help("\(item.Tokens.formatted()) of \(report.Total.Tokens.formatted()) tokens · \(percent)")
    }
}
