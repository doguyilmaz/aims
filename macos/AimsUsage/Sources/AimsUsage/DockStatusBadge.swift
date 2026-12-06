import SwiftUI
import UsageCore

/// Opaque badge fills, each with the ink that keeps its glyph or text at
/// 5.4:1 contrast or better in both themes. A hairline sets the badge off
/// from the ring and the panel behind it.
enum BadgeTone {
    case critical
    case warning
    case caution
    case info
    case neutral

    var fill: Color {
        switch self {
        case .critical: Color(red: 0.843, green: 0, blue: 0.082)
        case .warning: Color(red: 1, green: 0.584, blue: 0)
        case .caution: Color(red: 1, green: 0.8, blue: 0)
        case .info: Color(red: 0, green: 0.384, blue: 0.8)
        case .neutral: Color(red: 0.388, green: 0.388, blue: 0.4)
        }
    }

    var ink: Color { self == .warning || self == .caution ? .black : .white }
}

private struct BadgeOutline<S: InsettableShape>: ViewModifier {
    let shape: S

    func body(content: Content) -> some View {
        content.overlay(shape.strokeBorder(Color.primary.opacity(0.35), lineWidth: 0.5))
    }
}

/// The corner badges on an Edge Dock ring: what a reading needs at the
/// bottom, the focused account at the top right and a close reset at the
/// top left.
enum DockBadge: Equatable {
    case issue(UsageIssue)
    case cached

    var symbol: String {
        switch self {
        case .issue(.signIn): "person.fill"
        case .issue(.update): "arrow.down"
        case .issue(.unsupported): "minus"
        case .issue(.failed): "exclamationmark"
        case .cached: "clock"
        }
    }

    var tone: BadgeTone {
        switch self {
        case .issue(.signIn): .critical
        case .issue(.update): .info
        case .issue(.unsupported): .neutral
        case .issue(.failed): .warning
        case .cached: .caution
        }
    }
}

struct DockStatusBadge: View {
    let badge: DockBadge
    let mini: Bool

    var body: some View {
        Image(systemName: badge.symbol)
            .font(.system(size: mini ? 7 : 8.5, weight: .bold))
            .foregroundStyle(badge.tone.ink)
            .frame(width: mini ? 12 : 15, height: mini ? 12 : 15)
            .background(badge.tone.fill, in: Circle())
            .modifier(BadgeOutline(shape: Circle()))
    }
}

/// Flags a banked reset about to expire, or a reminder about to fall due,
/// with a bell so a reminder is not mistaken for a credit.
struct DockResetBadge: View {
    let alert: DockResetAlert
    let mini: Bool

    var icon: UsageControlIcon { alert.deadline.banked ? .bankedReset : .reminder }

    static func fill(_ tone: BadgeTone) -> Color {
        tone == .warning ? .yellow : tone.fill
    }

    static func rowTint(_ tone: BadgeTone, colorScheme: ColorScheme) -> Color {
        guard tone == .warning else { return tone.fill }
        return colorScheme == .dark ? .yellow : Color(red: 0.58, green: 0.42, blue: 0)
    }

    private static let warningRim = Color(red: 0.62, green: 0.44, blue: 0)

    var body: some View {
        let warning = alert.tone == .warning
        Image(systemName: icon.symbol)
            .font(.system(size: mini ? 8 : 10, weight: .bold))
            .foregroundStyle(.white)
            .frame(width: mini ? 12 : 15, height: mini ? 12 : 15)
            .background(Self.fill(alert.tone), in: Circle())
            .overlay {
                if warning {
                    Circle().strokeBorder(Self.warningRim, lineWidth: 1)
                }
            }
            .modifier(BadgeOutline(shape: Circle()))
    }
}

struct DockAccountChip: View {
    let monogram: String
    let tint: Color
    let mini: Bool

    var body: some View {
        Text(monogram)
            .font(.system(size: mini ? 8 : 10, weight: .bold))
            .foregroundStyle(.primary).lineLimit(1).fixedSize()
            .frame(width: Self.side(mini: mini), height: Self.side(mini: mini))
            .overlay(Circle().strokeBorder(tint, lineWidth: mini ? 1.25 : 1.5))
    }

    static func side(mini: Bool) -> CGFloat { mini ? 13 : 16 }
    static func offset(mini: Bool) -> CGFloat { mini ? 6 : 4 }
}

struct EdgeDockRing: View {
    let provider: UsageProvider
    let summary: DockSummary
    let account: DockAccountFocus
    let size: EdgeDockSize

    var body: some View {
        VStack(spacing: size == .mini ? 2 : 4) {
            ZStack {
                let tint = ProviderStyle.tint(provider.id)
                let stroke = StrokeStyle(lineWidth: 3, lineCap: .round)
                let gaps = badgeGaps
                ForEach(Array(Self.arcs(to: 1, skipping: gaps).enumerated()), id: \.offset) { _, arc in
                    Circle().trim(from: 0, to: arc.to - arc.from).stroke(tint.opacity(0.14), style: stroke)
                        .rotationEffect(.degrees(-90 + arc.from * 360))
                }
                if let percent = summary.displayPercent {
                    ForEach(Array(Self.arcs(to: min(1, percent / 100), skipping: gaps).enumerated()), id: \.offset) {
                        _, arc in
                        Circle().trim(from: 0, to: arc.to - arc.from).stroke(tint, style: stroke)
                            .rotationEffect(.degrees(-90 + arc.from * 360))
                            .opacity(summary.isCached ? 0.5 : 1)
                    }
                }
                ProviderMark(id: provider.id, size: size.iconSize)
            }
            .frame(width: size.ringSize, height: size.ringSize)
            .overlay(alignment: .bottomTrailing) {
                if let badge = summary.badge {
                    DockStatusBadge(badge: badge, mini: size == .mini).offset(x: 3, y: 2)
                }
            }
            .overlay(alignment: .topLeading) {
                if let alert = summary.resetAlert {
                    DockResetBadge(alert: alert, mini: size == .mini)
                        .offset(x: Self.resetOffset.width, y: Self.resetOffset.height)
                }
            }
            .overlay(alignment: .topTrailing) {
                if let monogram = account.monogram(in: provider) {
                    DockAccountChip(monogram: monogram, tint: ProviderStyle.tint(provider.id), mini: size == .mini)
                        .offset(x: DockAccountChip.offset(mini: size == .mini))
                }
            }
            Text(size == .mini && summary.blocked ? "!" : summary.value)
                .font(.system(size: size.labelSize, weight: .semibold))
                .monospacedDigit()
                .foregroundStyle(summary.blocked ? Color.orange : summary.isCached ? .secondary : .primary)
                .lineLimit(1)
        }
    }

    private typealias Arc = (from: Double, to: Double)

    private static let resetOffset = CGSize(width: -3, height: -1)
    private static func resetSide(mini: Bool) -> Double { mini ? 12 : 15 }

    /// The arcs of the ring, as fractions clockwise from the top, left open
    /// around the account letter and the reset badge so neither sits on the ring.
    private var badgeGaps: [Arc] {
        let mini = size == .mini
        let radius = Double(size.ringSize) / 2
        var gaps: [Arc] = []
        if account.monogram(in: provider) != nil {
            let side = Double(DockAccountChip.side(mini: mini))
            let x = radius + Double(DockAccountChip.offset(mini: mini)) - side / 2
            gaps.append(gap(aroundX: x, y: radius - side / 2, side: side))
        }
        if summary.resetAlert != nil {
            let side = Self.resetSide(mini: mini)
            let x = -radius + Double(Self.resetOffset.width) + side / 2
            let y = radius - Double(Self.resetOffset.height) - side / 2
            gaps.append(gap(aroundX: x, y: y, side: side))
        }
        return gaps
    }

    private func gap(aroundX x: Double, y: Double, side: Double) -> Arc {
        let radius = Double(size.ringSize) / 2
        let distance = (x * x + y * y).squareRoot()
        let clearance = side / 2 + 3
        let law = (radius * radius + distance * distance - clearance * clearance) / (2 * radius * distance)
        let cosine = min(1, max(-1, law))
        let center = atan2(x, y) / (2 * .pi)
        let half = acos(cosine) / (2 * .pi)
        return (center - half, center + half)
    }

    private static func arcs(to end: Double, skipping gaps: [Arc]) -> [Arc] {
        let pieces = gaps.flatMap { gap -> [Arc] in
            let from = gap.from - gap.from.rounded(.down)
            let to = from + gap.to - gap.from
            return to > 1 ? [(from, 1), (0, to - 1)] : [(from, to)]
        }
        .sorted { $0.from < $1.from }
        var arcs: [Arc] = []
        var start = 0.0
        for piece in pieces where piece.from < end {
            if piece.from > start { arcs.append((start, piece.from)) }
            start = max(start, piece.to)
        }
        if end > start { arcs.append((start, end)) }
        if end >= 1, arcs.count > 1, let first = arcs.first, let last = arcs.last, first.from == 0, last.to == 1 {
            arcs.removeFirst()
            arcs[arcs.count - 1] = (last.from, 1 + first.to)
        }
        return arcs
    }
}
