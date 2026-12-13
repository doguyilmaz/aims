import SwiftUI

/// Resolve the hovered cell in the form, outside the clipping bounds of
/// individual chart rows. Moving inside the same day doesn't move the tip.
struct ActivityHit {
    let chart: Anchor<CGRect>
    let cell: CGRect
    let day: TokenReport.Metric
    let unit: ActivityUnit
    let tint: Color
}

private struct ActivityHitKey: PreferenceKey {
    static let defaultValue: ActivityHit? = nil

    static func reduce(value: inout ActivityHit?, nextValue: () -> ActivityHit?) {
        if let next = nextValue() { value = next }
    }
}

extension View {
    func activityHit(_ hit: @escaping (Anchor<CGRect>) -> ActivityHit?) -> some View {
        anchorPreference(key: ActivityHitKey.self, value: .bounds, transform: hit)
    }

    func activityTooltips() -> some View {
        overlayPreferenceValue(ActivityHitKey.self) { hit in
            if let hit {
                GeometryReader { geometry in
                    let chart = geometry[hit.chart]
                    let cell = hit.cell.offsetBy(dx: chart.minX, dy: chart.minY)
                    if CGRect(origin: .zero, size: geometry.size).intersects(cell) {
                        ActivityTipLayout(cell: cell) {
                            ActivityTip(day: hit.day, unit: hit.unit, tint: hit.tint)
                        }
                    }
                }
                .allowsHitTesting(false)
                .accessibilityHidden(true)
                .transaction { $0.animation = nil }
            }
        }
    }
}

struct ActivityTipLayout: Layout {
    let cell: CGRect

    static func origin(cell: CGRect, tip: CGSize, bounds: CGRect) -> CGPoint {
        let inset: CGFloat = 10
        let x = min(cell.midX - tip.width / 2, bounds.maxX - tip.width - inset)
        let above = cell.minY - tip.height - inset
        let y = above >= bounds.minY + inset ? above : cell.maxY + inset
        return CGPoint(x: max(bounds.minX + inset, x),
                       y: max(bounds.minY + inset, min(y, bounds.maxY - inset - tip.height)))
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        proposal.replacingUnspecifiedDimensions()
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        guard let tip = subviews.first else { return }
        let anchor = cell.offsetBy(dx: bounds.minX, dy: bounds.minY)
        tip.place(at: Self.origin(cell: anchor, tip: tip.sizeThatFits(.unspecified), bounds: bounds),
                  anchor: .topLeading, proposal: .unspecified)
    }
}

struct ActivityTip: View {
    let day: TokenReport.Metric
    let unit: ActivityUnit
    let tint: Color

    var body: some View {
        VStack(alignment: .leading, spacing: 7) {
            HStack(spacing: 6) {
                Circle().fill(tint).frame(width: 7, height: 7)
                Text(day.Name).fontWeight(.semibold)
            }
            if unit == .credits {
                if let credits = day.creditText {
                    line("Kiro credits", credits)
                } else { missing("No credit measurement") }
            } else if day.Records > 0 {
                line("Tokens", day.Tokens.formatted())
                if let hit = day.hitText { line("Cache hit", hit) }
                if day.APIUSD != nil {
                    line(day.Unpriced > 0 ? "Est. API (partial)" : "Est. API", day.price)
                }
            } else {
                missing("No token measurement")
                if let credits = day.creditText { line("Kiro credits", credits) }
            }
        }
        .font(.callout).monospacedDigit().foregroundStyle(.primary)
        .frame(minWidth: 166, alignment: .leading).fixedSize()
        .padding(.horizontal, 12).padding(.vertical, 10)
        .background(.thickMaterial, in: RoundedRectangle(cornerRadius: 11))
        .overlay { RoundedRectangle(cornerRadius: 11).strokeBorder(.primary.opacity(0.14)) }
        .shadow(color: .black.opacity(0.19), radius: 6, y: 2)
    }

    private func line(_ title: String, _ value: String) -> some View {
        HStack(spacing: 14) {
            Text(title).foregroundStyle(.secondary)
            Spacer(minLength: 0)
            Text(value).fontWeight(.medium)
        }
    }

    private func missing(_ text: String) -> some View {
        Text(text).foregroundStyle(.secondary)
    }
}
