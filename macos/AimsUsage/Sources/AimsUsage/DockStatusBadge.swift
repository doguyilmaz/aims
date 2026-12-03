import SwiftUI
import UsageCore

/// The corner badges on an Edge Dock ring: what a reading needs at the
/// bottom, and the focused account at the top.
enum DockBadge: Equatable {
    case issue(UsageIssue)
    case cached

    var symbol: String {
        switch self {
        case .issue(.signIn): "key.fill"
        case .issue(.update): "arrow.down.circle.fill"
        case .issue(.unsupported): "minus.circle.fill"
        case .issue(.failed): "exclamationmark.triangle.fill"
        case .cached: "clock.fill"
        }
    }

    var color: Color {
        switch self {
        case .issue(.signIn): .red
        case .issue(.update): .blue
        case .issue(.unsupported): .secondary
        case .issue(.failed), .cached: .orange
        }
    }
}

struct DockStatusBadge: View {
    let badge: DockBadge
    let mini: Bool

    var body: some View {
        Image(systemName: badge.symbol)
            .font(.system(size: mini ? 8 : 10, weight: .semibold))
            .foregroundStyle(badge.color).padding(1)
            .background(.background, in: Circle())
    }
}

/// Flags a banked reset or reset reminder that is due within a week.
struct DockResetBadge: View {
    let deadline: ResetDeadline
    let now: Date
    let mini: Bool

    private var color: Color {
        let left = deadline.date.timeIntervalSince(now)
        return left <= 86_400 ? .red : left <= 3 * 86_400 ? .orange : .yellow
    }

    /// Hours left within the last day, otherwise whole days, both rounded up.
    var text: String {
        let hours = Int((max(0, deadline.date.timeIntervalSince(now)) / 3_600).rounded(.up))
        return hours < 24 ? "\(hours)h" : "\(Int((Double(hours) / 24).rounded(.up)))d"
    }

    var body: some View {
        HStack(spacing: 1) {
            if !mini { Image(systemName: "arrow.counterclockwise").font(.system(size: 7, weight: .heavy)) }
            Text(text).font(.system(size: mini ? 8 : 9, weight: .bold)).monospacedDigit()
        }
        .foregroundStyle(color == .yellow ? Color.black : .white).lineLimit(1).fixedSize()
        .padding(.horizontal, mini ? 3 : 4).frame(height: mini ? 12 : 14)
        .background(color, in: Capsule())
        .overlay(Capsule().strokeBorder(.background, lineWidth: 1))
    }
}

struct DockAccountChip: View {
    let monogram: String
    let tint: Color
    let mini: Bool

    var body: some View {
        Text(monogram)
            .font(.system(size: mini ? 7 : 9, weight: .bold)).monospaced()
            .foregroundStyle(.primary).lineLimit(1).fixedSize()
            .frame(width: mini ? 11 : 14, height: mini ? 11 : 14)
            .background(.background, in: Circle())
            .overlay(Circle().strokeBorder(tint, lineWidth: mini ? 1 : 1.5))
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
                        .offset(x: size == .mini ? -5 : -8)
                }
            }
            .overlay(alignment: .topTrailing) {
                if let monogram = account.monogram(in: provider) {
                    DockAccountChip(monogram: monogram, tint: ProviderStyle.tint(provider.id), mini: size == .mini)
                        .offset(x: 4)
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
