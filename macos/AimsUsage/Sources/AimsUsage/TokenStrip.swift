import SwiftUI

struct TokenInspectionKey: PreferenceKey {
    static let defaultValue: String? = nil

    static func reduce(value: inout String?, nextValue: () -> String?) {
        if let next = nextValue() { value = next }
    }
}

enum ActivityUnit {
    case tokens, credits

    func value(_ day: TokenReport.Metric) -> Double {
        self == .credits ? day.KiroCredits ?? 0 : Double(day.Tokens)
    }

    func caption(_ day: TokenReport.Metric) -> String {
        let value: String
        switch self {
        case .credits: value = day.creditText.map { $0 + " Kiro credits" } ?? "No credit measurement"
        case .tokens: value = day.Tokens > 0 ? "\(day.Tokens.formatted()) tokens" : "No measurements"
        }
        return day.Name + " · " + value
    }

    var name: String { self == .credits ? "credits" : "tokens" }
}

/// One continuous pointer region also covers the small gaps between days.
struct TokenStrip: View {
    let days: [TokenReport.Metric]
    let unit: ActivityUnit
    let tint: Color
    var floating = false
    @State private var selected: Int?

    private var gap: CGFloat { days.count > 50 ? 2 : 3 }

    static func index(at x: CGFloat, width: CGFloat, gap: CGFloat, count: Int) -> Int? {
        guard count > 0, width > 0, x >= 0, x <= width else { return nil }
        let pitch = (width + gap) / CGFloat(count)
        return min(count - 1, Int((x + gap / 2) / pitch))
    }

    func hoveredIndex(_ phase: HoverPhase, width: CGFloat) -> Int? {
        guard case .active(let point) = phase else { return nil }
        return Self.index(at: point.x, width: width, gap: gap, count: days.count)
    }

    func caption(_ i: Int) -> String? {
        guard days.indices.contains(i) else { return nil }
        return unit.caption(days[i])
    }

    var body: some View {
        let peak = days.map(unit.value).max() ?? 0
        GeometryReader { geometry in
            HStack(spacing: gap) {
                ForEach(days.indices, id: \.self) { i in
                    let n = unit.value(days[i])
                    let tile = RoundedRectangle(cornerRadius: 3)
                    tile.fill(n <= 0 ? Color.secondary.opacity(0.12) : tint.opacity(0.16 + 0.84 * n / peak))
                        .overlay(alignment: .bottom) {
                            if selected == i {
                                tile.strokeBorder(.primary, lineWidth: 1.5)
                            }
                        }
                        .accessibilityLabel(caption(i) ?? "")
                }
            }
            .activityHit { anchor in
                guard floating, let selected, days.indices.contains(selected) else { return nil }
                let pitch = (geometry.size.width + gap) / CGFloat(days.count)
                let cell = CGRect(x: CGFloat(selected) * pitch, y: 0, width: pitch - gap, height: geometry.size.height)
                return ActivityHit(chart: anchor, cell: cell, day: days[selected], unit: unit, tint: tint)
            }
            .contentShape(Rectangle())
            .onContinuousHover { phase in
                let next = hoveredIndex(phase, width: geometry.size.width)
                if selected != next { selected = next }
            }
        }
        .preference(key: TokenInspectionKey.self, value: floating ? nil : selected.flatMap(caption))
        .onChange(of: days.map(\.Name)) { selected = nil }
        .onChange(of: unit) { selected = nil }
        .onChange(of: tint) { selected = nil }
    }
}
