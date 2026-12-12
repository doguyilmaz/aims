import SwiftUI

struct TokenTimeline: View {
    let report: TokenReport
    @State private var hovered: Int?
    @State private var pinned: Int?
    @FocusState private var focused: Bool

    private var day: TokenReport.Metric? {
        guard let i = pinned ?? hovered, report.Days.indices.contains(i) else { return nil }
        return report.Days[i]
    }

    static func shift(_ current: Int?, by step: Int, count: Int) -> Int? {
        guard count > 0 else { return nil }
        guard let current else { return step < 0 ? count - 1 : 0 }
        return max(0, min(current + step, count - 1))
    }

    var body: some View {
        let days = report.Days
        VStack(spacing: 6) {
            GeometryReader { geo in
                TokenStrip(values: days.map(\.Tokens), dates: days.map(\.Name),
                           tint: AnalyticsPalette.tint(report.Provider), pinned: pinned, inspect: { hovered = $0 })
                    .contentShape(Rectangle())
                    .onTapGesture { point in
                        let i = TokenStrip.index(at: point.x, width: geo.size.width,
                                                 gap: days.count > 50 ? 2 : 3, count: days.count)
                        pinned = i == pinned ? nil : i
                        focused = true
                    }
            }
            .frame(height: 26)
            .focusable()
            .focused($focused)
            .onKeyPress(.leftArrow) { pinned = Self.shift(pinned ?? hovered, by: -1, count: days.count); return .handled }
            .onKeyPress(.rightArrow) { pinned = Self.shift(pinned ?? hovered, by: 1, count: days.count); return .handled }
            .onKeyPress(.escape) { pinned = nil; return .handled }
            .help("Darker days have more tokens. Click to pin a day, use the arrow keys to move, or press Escape to unpin.")
            HStack(spacing: 6) {
                if let day {
                    if pinned != nil { Image(systemName: "pin.fill").foregroundStyle(.secondary) }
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
                    Text("Daily tokens · Click to pin")
                    Spacer(minLength: 0)
                    Text(report.Through)
                }
            }
            .font(.caption).monospacedDigit().lineLimit(1).frame(height: 16)
            .foregroundStyle(day == nil ? .secondary : .primary)
        }
        .onChange(of: report.From) { pinned = nil; hovered = nil }
        .onChange(of: report.Through) { pinned = nil; hovered = nil }
        .onChange(of: report.Provider) { pinned = nil; hovered = nil }
    }
}
