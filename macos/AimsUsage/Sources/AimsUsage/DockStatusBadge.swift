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

/// Flags a banked reset or reset reminder that is due within a week.
struct DockResetBadge: View {
    let deadline: ResetDeadline
    let now: Date
    let mini: Bool

    var tone: BadgeTone {
        let left = deadline.date.timeIntervalSince(now)
        return left <= 86_400 ? .critical : left <= 3 * 86_400 ? .warning : .caution
    }

    /// Hours left within the last day, otherwise whole days, both rounded up.
    var text: String {
        let hours = Int((max(0, deadline.date.timeIntervalSince(now)) / 3_600).rounded(.up))
        return hours < 24 ? "\(hours)h" : "\(Int((Double(hours) / 24).rounded(.up)))d"
    }

    var body: some View {
        HStack(spacing: 1) {
            if !mini { Image(systemName: "arrow.counterclockwise").font(.system(size: 8, weight: .heavy)) }
            Text(text).font(.system(size: mini ? 9 : 10, weight: .bold)).monospacedDigit()
        }
        .foregroundStyle(tone.ink).lineLimit(1).fixedSize()
        .padding(.horizontal, mini ? 3 : 4).frame(height: mini ? 13 : 15)
        .background(tone.fill, in: Capsule())
        .modifier(BadgeOutline(shape: Capsule()))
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
            .frame(width: mini ? 13 : 16, height: mini ? 13 : 16)
            .background(.background, in: Circle())
            .overlay(Circle().strokeBorder(tint, lineWidth: mini ? 1.25 : 1.5))
    }
}

struct EdgeDockRing: View {
    let provider: UsageProvider
    let summary: DockSummary
    let account: DockAccountFocus
    let size: EdgeDockSize
    var now: Date = .now

    var body: some View {
        VStack(spacing: size == .mini ? 2 : 4) {
            ZStack {
                Circle().stroke(ProviderStyle.tint(provider.id).opacity(0.14), lineWidth: 3)
                if let percent = summary.displayPercent {
                    Circle().trim(from: 0, to: min(1, percent / 100))
                        .stroke(ProviderStyle.tint(provider.id), style: StrokeStyle(lineWidth: 3, lineCap: .round))
                        .rotationEffect(.degrees(-90))
                        .opacity(summary.isCached ? 0.5 : 1)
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
                if let deadline = summary.deadline {
                    DockResetBadge(deadline: deadline, now: now, mini: size == .mini)
                        .offset(x: size == .mini ? -7 : -8)
                }
            }
            .overlay(alignment: .topTrailing) {
                if let monogram = account.monogram(in: provider) {
                    DockAccountChip(monogram: monogram, tint: ProviderStyle.tint(provider.id), mini: size == .mini)
                        .offset(x: size == .mini ? 6 : 4)
                }
            }
            Text(size == .mini && summary.blocked ? "!" : summary.value)
                .font(.system(size: size.labelSize, weight: .semibold))
                .monospacedDigit()
                .foregroundStyle(summary.blocked ? Color.orange : summary.isCached ? .secondary : .primary)
                .lineLimit(1)
        }
    }
}
