import SwiftUI
import UsageCore

struct CompactProviderCard: View {
    let provider: UsageProvider
    var showHeading = true
    var refreshFailed = false
    var deadlines: [ResetDeadline] = []
    var resetThresholds = DockResetThresholds.standard
    @Environment(\.controlSize) private var controlSize
    @Environment(\.locale) private var locale
    @Environment(\.usageHistory) private var history
    private var isMini: Bool { controlSize == .mini }

    var body: some View {
        TimelineView(.periodic(from: .now, by: 60)) { context in
            VStack(alignment: .leading, spacing: isMini ? 6 : 8) {
                if showHeading {
                    HStack(spacing: 8) {
                        ProviderMark(id: provider.id, size: 20)
                        Text(ProviderStyle.title(provider)).font(.system(size: 13, weight: .semibold))
                        Spacer()
                        if provider.rows.count == 1, let row = provider.rows.first, row.amount == nil,
                            let detail = row.detail, !detail.isEmpty
                        {
                            Text(detail).font(.system(size: 11)).foregroundStyle(.secondary).lineLimit(1).help(detail)
                        }
                        if let error = provider.error, !error.isEmpty {
                            Image(systemName: "exclamationmark.triangle").foregroundStyle(.orange).help(error)
                        }
                    }.frame(height: 22)
                }
                if let notice = Self.notice(provider, now: context.date) {
                    Text(notice).font(.system(size: isMini ? 11 : 12)).foregroundStyle(.secondary)
                        .lineLimit(2).help(notice)
                }
                ForEach(provider.rows) { row in
                    let state = ReadingState(
                        row: row, provider: provider, refreshFailed: refreshFailed, now: context.date)
                    let wait = row.rateLimitHelp(at: context.date)
                    let softNote: String? = if case .rateLimited = state { state.note(now: context.date) } else { nil }
                    VStack(alignment: .leading, spacing: 4) {
                        HStack(spacing: isMini ? 8 : 12) {
                            VStack(alignment: .leading, spacing: isMini ? 2 : 4) {
                                HStack(spacing: 4) {
                                    Text(ProviderStyle.accountName(row)).font(
                                        .system(size: isMini ? 11 : 12, weight: .medium)
                                    )
                                    .lineLimit(1).truncationMode(.middle).help(row.name)
                                    UsageReadingDetails(provider: provider, row: row, now: context.date)
                                }
                                HStack(spacing: 4) {
                                    if let issue = [row.issue, provider.issue].compactMap({ $0 }).max(),
                                        issue >= .update
                                    {
                                        Text(issue.label).fontWeight(.medium)
                                            .foregroundStyle(issue == .signIn ? Color.red : .blue)
                                            .help(row.actionableError ?? provider.error ?? issue.label)
                                    } else if let note = state.note(now: context.date), softNote == nil {
                                        Text(note).help(
                                            [
                                                row.actionableError ?? provider.error, state.detail,
                                                row.amount?.usedLabel(locale: locale),
                                            ]
                                            .compactMap { $0 }
                                            .joined(separator: " · "))
                                    } else if let amount = row.amount,
                                        row.windows?.contains(where: { $0.needsRefresh(at: context.date) }) != true
                                    {
                                        Text(amount.remainingLabel(locale: locale)).fontWeight(.medium)
                                            .foregroundStyle(amount.isOverLimit ? Color.orange : .primary)
                                            .allowsTightening(true).minimumScaleFactor(0.8)
                                            .help(
                                                [amount.usedLabel(locale: locale), ProviderStyle.planLabel(row.plan)]
                                                    .compactMap { $0 }.joined(separator: " · "))
                                    } else if provider.id == "claude", state.isCurrent, let observedAt = row.observedAt
                                    {
                                        let updated =
                                            "Updated \(ReadingState.timeAgo(since: observedAt, now: context.date))"
                                        Text(updated).help(wait ?? ProviderStyle.planLabel(row.plan) ?? updated)
                                    } else if let plan = ProviderStyle.planLabel(row.plan) {
                                        Text(plan)
                                    }
                                    if row.bankedResets != nil {
                                        UsageReadingDetails(
                                            provider: provider, row: row, now: context.date, labelStyle: .compactBanked)
                                    }
                                    if let alert = DockResetAlert(
                                        deadlines: deadlines, providerID: provider.id, account: .account(row.id),
                                        now: context.date, thresholds: resetThresholds)
                                    {
                                        ResetAlertDetails(provider: provider, row: row, alert: alert, now: context.date)
                                    }
                                }.font(.system(size: isMini ? 10 : 11)).foregroundStyle(.secondary).lineLimit(1).frame(
                                    height: 14)
                            }.frame(width: isMini ? 96 : 124, alignment: .leading)
                            if let windows = row.windows, !windows.isEmpty {
                                LazyVGrid(
                                    columns: Array(
                                        repeating: GridItem(.flexible(), spacing: isMini ? 8 : 12),
                                        count: min(2, windows.count)),
                                    spacing: isMini ? 6 : 10
                                ) {
                                    ForEach(Array(windows.enumerated()), id: \.offset) { _, window in
                                        VStack(spacing: 2) {
                                            UsageMetricView(
                                                reading: WindowReading(window: window, state: state, now: context.date),
                                                tint: ProviderStyle.tint(provider.id), now: context.date)
                                            UsageSparkline(
                                                trend: history.trend(
                                                    provider: provider.id, row: row.id, window: window,
                                                    now: context.date),
                                                tint: ProviderStyle.tint(provider.id), label: WindowText.label(window))
                                        }
                                    }
                                }.frame(maxWidth: .infinity)
                            } else {
                                Text("Limits not reported").font(.system(size: isMini ? 11 : 12)).foregroundStyle(
                                    .secondary
                                )
                                .frame(maxWidth: .infinity, alignment: .leading)
                            }
                        }.frame(minHeight: isMini ? 36 : 44)
                        if let softNote {
                            Text(softNote).font(.system(size: isMini ? 10 : 11)).foregroundStyle(.secondary)
                                .fixedSize(horizontal: false, vertical: true).help(wait ?? softNote)
                        }
                    }
                }
            }.frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    static func notice(_ provider: UsageProvider, now: Date) -> String? {
        let hasReading = provider.rows.contains { $0.windows?.contains { $0.periodPercent(at: now) != nil } ?? false }
        if let error = provider.error, !error.isEmpty, !hasReading { return error }
        guard provider.rows.isEmpty else { return nil }
        if provider.id == "claude" || provider.id == "codex" {
            return "No accounts · select your data folder in Settings"
        }
        return provider.installed ? "No reading yet" : "CLI unavailable"
    }
}
