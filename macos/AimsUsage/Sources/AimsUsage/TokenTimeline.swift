import SwiftUI

struct TokenTimeline: View {
    let report: TokenReport
    @State private var inspection: String?

    var body: some View {
        VStack(spacing: 6) {
            TokenStrip(values: report.Days.map(\.Tokens), dates: report.Days.map(\.Name),
                       tint: AnalyticsPalette.tint(report.Provider))
                .frame(height: 24)
                .onPreferenceChange(TokenInspectionKey.self) { inspection = $0 }
            HStack {
                Text(report.From)
                Spacer(minLength: 4)
                Text(inspection ?? "Daily tokens")
                    .foregroundStyle(inspection == nil ? .secondary : .primary)
                    .monospacedDigit().lineLimit(1).minimumScaleFactor(0.85)
                    .help("Stronger color means more tokens. Hover to inspect a day.")
                Spacer(minLength: 4)
                Text(report.Through)
            }.font(.caption).foregroundStyle(.secondary)
        }
    }
}
