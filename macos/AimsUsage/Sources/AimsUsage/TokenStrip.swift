import SwiftUI

struct TokenInspectionKey: PreferenceKey {
    static let defaultValue: String? = nil

    static func reduce(value: inout String?, nextValue: () -> String?) {
        if let next = nextValue() { value = next }
    }
}

/// One continuous pointer region also covers the small gaps between days.
struct TokenStrip: View {
    let values: [Int]
    let dates: [String]
    let tint: Color
    var pinned: Int?
    var inspect: ((Int?) -> Void)?
    @State private var selected: Int?

    private var gap: CGFloat { values.count > 50 ? 2 : 3 }

    static func index(at x: CGFloat, width: CGFloat, gap: CGFloat, count: Int) -> Int? {
        guard count > 0, width > 0, x >= 0, x <= width else { return nil }
        let pitch = (width + gap) / CGFloat(count)
        return min(count - 1, Int((x + gap / 2) / pitch))
    }

    func caption(_ i: Int) -> String? {
        guard values.indices.contains(i), dates.indices.contains(i) else { return nil }
        let value = values[i]
        return dates[i] + (value > 0 ? " · \(value.formatted()) tokens" : " · No measurements")
    }

    var body: some View {
        let peak = max(1, values.max() ?? 1)
        GeometryReader { geometry in
            HStack(spacing: gap) {
                ForEach(values.indices, id: \.self) { i in
                    let n = values[i]
                    let tile = RoundedRectangle(cornerRadius: 3)
                    tile.fill(n == 0 ? Color.secondary.opacity(0.12) : tint.opacity(0.16 + 0.84 * Double(n) / Double(peak)))
                        .overlay {
                            if (pinned ?? selected) == i {
                                tile.strokeBorder(.primary, lineWidth: 1.5)
                            }
                        }
                        .accessibilityLabel(caption(i) ?? "")
                }
            }
            .contentShape(Rectangle())
            .onContinuousHover { phase in
                switch phase {
                case .active(let point):
                    let next = Self.index(at: point.x, width: geometry.size.width, gap: gap, count: values.count)
                    if selected != next { selected = next }
                case .ended: selected = nil
                }
            }
        }
        .preference(key: TokenInspectionKey.self, value: selected.flatMap(caption))
        .onChange(of: selected) { inspect?(selected) }
        .onChange(of: dates) { selected = nil }
    }
}
