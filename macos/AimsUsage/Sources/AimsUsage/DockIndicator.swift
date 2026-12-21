import SwiftUI
import UsageCore

struct DockIndicator: View {
    let provider: UsageProvider
    let summary: DockSummary
    let metrics: DockMetrics
    let side: EdgeDockSide
    let now: Date

    private var tint: Color { ProviderStyle.tint(provider.id) }
    private var compact: Bool { metrics.mini }
    private var dial: some View {
        EdgeDockRing(provider: provider, summary: summary, size: metrics.size).dial
            .frame(width: metrics.dialSlot - 4, height: metrics.size.ringSize + 6)
            .overlay(alignment: .bottomLeading) {
                if summary.blocked { Image(systemName: "exclamationmark.circle.fill").foregroundStyle(.orange).font(.caption) }
            }
    }

    private var mark: some View {
        let separate = summary.isSplit || summary.secondaryLimit != nil
        return ProviderMark(id: provider.id, size: metrics.markSize - (separate && summary.monogram != nil ? 3 : 0))
            .frame(width: metrics.markSize + 6, height: metrics.markSize + 4)
            .overlay(alignment: .bottomLeading) {
                if !summary.usedUp.isEmpty { DockStatusBadge.limitDot(mini: compact) }
            }
            .overlay(alignment: .bottomTrailing) {
                if let badge = summary.badge { DockStatusBadge(badge: badge, mini: compact).offset(x: 3, y: 2) }
            }
            .overlay(alignment: .topLeading) {
                if let reset = summary.resetAlert {
                    DockResetBadge(alert: reset, mini: compact)
                        .background(.background.opacity(separate ? 1 : 0), in: Circle().inset(by: -1))
                        .offset(x: -3, y: -3)
                }
            }
            .overlay(alignment: .topTrailing) {
                if let letter = summary.monogram {
                    DockAccountChip(monogram: letter, tint: tint, mini: compact)
                        .background(.background.opacity(separate ? 1 : 0), in: Circle().inset(by: -1))
                        .offset(x: 4, y: -3)
                }
            }
    }

    private var value: some View {
        Text(summary.blocked ? "!" : summary.value)
            .font(.system(size: compact ? 12 : 13, weight: .semibold))
            .foregroundStyle(summary.blocked ? Color.orange : summary.isCached ? .secondary : .primary)
            .lineLimit(1).minimumScaleFactor(0.78).monospacedDigit()
    }

    private func bar(_ percent: Double?) -> some View {
        GeometryReader { proxy in
            if let percent {
                Capsule().fill(tint.opacity(0.18))
                    .overlay(alignment: .leading) {
                        Capsule().fill(summary.blocked ? .orange : tint)
                            .frame(width: proxy.size.width * min(1, max(0, percent / 100)))
                    }
                    .opacity(summary.isCached ? 0.45 : 1)
            } else {
                Capsule().fill(.secondary).frame(width: 7).frame(maxWidth: .infinity)
            }
        }.frame(height: compact ? 3 : 4)
    }

    @ViewBuilder private var secondaryBar: some View {
        if let limit = summary.secondaryLimit {
            DockLimitBar(percent: limit.percent, tint: tint, exhausted: summary.secondaryExhausted)
                .frame(height: compact ? 2 : 2.5)
                .opacity(summary.isCached ? 0.45 : 1)
        }
    }

    private var bars: some View {
        VStack(spacing: 2) {
            if !summary.longOnly { bar(summary.displayPercent) }
            secondaryBar
        }
    }

    private var time: some View {
        VStack(alignment: .leading, spacing: 2) {
            value
            Text(summary.resetText(now: now)).font(.system(size: compact ? 11 : 12))
                .foregroundStyle(.secondary).monospacedDigit().lineLimit(1).minimumScaleFactor(0.8)
        }
    }

    @ViewBuilder var body: some View {
        switch metrics.style {
        case .rings:
            EdgeDockRing(provider: provider, summary: summary, size: metrics.size)
        case .slim:
            VStack(spacing: 3) {
                mark
                if summary.blocked {
                    Image(systemName: "exclamationmark").font(.system(size: 8, weight: .bold)).foregroundStyle(.orange)
                    secondaryBar.frame(width: compact ? 26 : 32)
                } else {
                    bars.frame(width: compact ? 26 : 32)
                }
            }
        case .bars:
            VStack(spacing: 4) {
                HStack(spacing: 0) { mark; Spacer(minLength: 2); value }
                bars
            }.padding(.horizontal, compact ? 5 : 8)
        case .timed:
            HStack(spacing: 5) { dial; time.frame(width: compact ? 54 : 66, alignment: .leading) }
        case .adaptive:
            HStack(spacing: 0) {
                if side == .right { adaptiveDetail }
                dial
                if side == .left { adaptiveDetail }
            }.clipped()
        case .grid:
            VStack(spacing: 1) { dial; value }
        case .focus:
            HStack(spacing: 6) {
                mark
                bars
                value.frame(width: compact ? 38 : 44, alignment: .trailing)
            }.padding(.horizontal, 7)
        case .dual:
            HStack(spacing: 5) {
                mark
                if !summary.dualLimits.isEmpty {
                    ForEach(summary.dualLimits, id: \.label) { limit in
                        VStack(spacing: 2) {
                            Text(limit.label).font(.system(size: compact ? 11 : 12)).foregroundStyle(.secondary)
                            Text(DockSummary.formatted(limit.percent)).font(.system(size: compact ? 12 : 13, weight: .semibold))
                                .monospacedDigit().lineLimit(1).minimumScaleFactor(0.8)
                            bar(limit.percent)
                        }
                    }
                } else {
                    Text(summary.primaryLimit?.label ?? "").font(.system(size: compact ? 11 : 12)).foregroundStyle(.secondary)
                        .lineLimit(1).truncationMode(.tail)
                    Spacer(minLength: 0)
                    value.layoutPriority(1)
                }
            }.padding(.horizontal, 7)
        case .horizontal:
            HStack(spacing: 1) { dial; value }
        case .horizontalFocus:
            dial
        }
    }

    private var adaptiveDetail: some View {
        GeometryReader { proxy in
            time.frame(width: compact ? 60 : 72, height: proxy.size.height)
                .opacity(min(1, max(0, (proxy.size.width - 30) / 30)))
                .frame(width: proxy.size.width)
        }.clipped()
    }
}

struct DockLimitBar: View {
    let percent: Double
    let tint: Color
    let exhausted: Bool
    var vertical = false

    var body: some View {
        let color: Color = exhausted ? .orange : tint
        let fraction = min(1, percent / 100)
        GeometryReader { proxy in
            Capsule().fill(color.opacity(exhausted ? 1 : 0.18))
                .overlay(alignment: vertical ? .bottom : .leading) {
                    Capsule().fill(color)
                        .frame(width: vertical ? nil : proxy.size.width * fraction,
                               height: vertical ? proxy.size.height * fraction : nil)
                }
        }
    }
}
