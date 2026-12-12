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

    // A single balance belongs in the header. Multiple budgets must stay
    // attached to their own rows, as must balances in a headerless peek.
    func headingAmount(at now: Date) -> UsageAmount? {
        guard showHeading, provider.rows.count == 1, let row = provider.rows.first,
              let amount = row.amount,
              ReadingState(row: row, provider: provider, refreshFailed: refreshFailed, now: now).isCurrent,
              row.windows?.contains(where: { $0.needsRefresh(at: now) }) != true else { return nil }
        return amount
    }

    private func balance(_ amount: UsageAmount) -> some View {
        let usage = amount.usedLabel(locale: locale) + " used"
        return Text(amount.usageRatio(locale: locale)).fontWeight(.medium)
            .foregroundStyle(amount.isOverLimit ? Color.orange : .primary)
            .monospacedDigit().lineLimit(1).allowsTightening(true).minimumScaleFactor(0.8)
            .accessibilityLabel(usage)
            .help(usage + " · " + amount.remainingLabel(locale: locale))
    }

    var body: some View {
        TimelineView(.periodic(from: .now, by: 60)) { context in
            let headerBalance = headingAmount(at: context.date)
            let limits = OpenCodeLimits(provider)
            VStack(alignment: .leading, spacing: isMini ? 6 : 8) {
                if showHeading {
                    HStack(spacing: 8) {
                        ProviderMark(id: provider.id, size: 20)
                        Text(ProviderStyle.title(provider)).font(.system(size: 14, weight: .semibold))
                        Spacer()
                        if let headerBalance {
                            balance(headerBalance).font(.system(size: 12))
                        } else if provider.rows.count > 1, let limits {
                            limits.label.font(.callout).foregroundStyle(.secondary)
                        } else if provider.rows.count > 1, let plan = ProviderStyle.sharedMeterPlan(provider) {
                            Text(plan).font(.callout).foregroundStyle(.secondary).lineLimit(1)
                        } else if provider.rows.count == 1, let row = provider.rows.first, row.amount == nil,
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
                                        .system(size: isMini ? 12 : 13, weight: .medium)
                                    )
                                    .lineLimit(row.limitKind == "go" ? 3 : (row.amount == nil ? 1 : 2))
                                    .truncationMode(.middle).help(row.name)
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
                                    } else if headerBalance == nil, let amount = row.amount, state.isCurrent,
                                        row.windows?.contains(where: { $0.needsRefresh(at: context.date) }) != true
                                    {
                                        balance(amount)
                                    } else if showHeading, provider.rows.count == 1, limits == .console {
                                        OpenCodeLimits.console.label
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
                                }.font(.system(size: isMini ? 10 : 11)).foregroundStyle(.secondary).lineLimit(1)
                            }.frame(width: isMini ? 96 : 124, alignment: .leading)
                            if let windows = row.windows, !windows.isEmpty {
                                LazyVGrid(
                                    columns: Array(
                                        repeating: GridItem(.flexible(), spacing: isMini ? 8 : 12),
                                        count: min(2, windows.count)),
                                    spacing: isMini ? 6 : 10
                                ) {
                                    ForEach(Array(windows.enumerated()), id: \.offset) { _, window in
                                        UsageMetricView(
                                            reading: WindowReading(window: window, state: state, now: context.date),
                                            tint: ProviderStyle.tint(provider.id), now: context.date,
                                            trend: history.trend(
                                                provider: provider.id, row: row.id, window: window,
                                                now: context.date))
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
