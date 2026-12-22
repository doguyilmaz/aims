import SwiftUI
import UsageCore

struct CompactProviderCard: View {
    let provider: UsageProvider
    var valueMode: DockValueMode = .used
    var showHeading = true
    var refreshFailed = false
    var deadlines: [ResetDeadline] = []
    var resetThresholds = DockResetThresholds.standard
    var highlightedRows: Set<String> = []
    @Environment(\.controlSize) private var controlSize
    @Environment(\.locale) private var locale
    @Environment(\.usageHistory) private var history
    private var isMini: Bool { controlSize == .mini }

    private var entries: [ProviderCardEntry] { ProviderCardEntry.entries(for: provider) }

    func headingAmount(at now: Date, for cards: [ProviderCardEntry]? = nil) -> UsageAmount? {
        let cards = cards ?? entries
        return showHeading && cards.count == 1 ? currentAmount(cards[0].row, at: now) : nil
    }

    // Currency and credit totals belong to Overview. In a peek, the info
    // button still exposes the exact reading without displacing the plan.
    private func currentAmount(_ row: UsageRow, at now: Date) -> UsageAmount? {
        guard let amount = row.amount, canShowBalance(row, at: now) else { return nil }
        return amount
    }

    func headingDetail(at now: Date, for cards: [ProviderCardEntry]? = nil) -> String? {
        let cards = cards ?? entries
        guard showHeading, cards.count == 1, let row = cards.first?.row, row.amount == nil,
              let detail = row.detail, !detail.isEmpty, canShowBalance(row, at: now) else { return nil }
        return detail
    }

    private func canShowBalance(_ row: UsageRow, at now: Date) -> Bool {
        ReadingState(row: row, provider: provider, refreshFailed: refreshFailed, now: now).isCurrent
            && row.windows?.contains(where: { $0.needsRefresh(at: now) }) != true
    }

    private func balance(_ amount: UsageAmount) -> some View {
        let details = valueMode.balanceDetails(amount, locale: locale)
        return Text(valueMode.balance(amount, locale: locale)).fontWeight(.medium)
            .foregroundStyle(amount.isOverLimit ? Color.orange : .primary)
            .monospacedDigit().lineLimit(1).allowsTightening(true).minimumScaleFactor(0.8)
            .accessibilityLabel(details)
            .help(details)
    }

    var body: some View {
        let cards = entries
        return TimelineView(.periodic(from: .now, by: 60)) { context in
            let headerBalance = headingAmount(at: context.date, for: cards)
            VStack(alignment: .leading, spacing: isMini ? 6 : 8) {
                if showHeading {
                    HStack(spacing: 8) {
                        ProviderMark(id: provider.id, size: 20)
                        Text(ProviderStyle.title(provider)).font(.system(size: 14, weight: .semibold))
                        ReadingAge(provider: provider, now: context.date).font(.system(size: 11))
                        Spacer()
                        if let headerBalance {
                            balance(headerBalance).font(.system(size: 12))
                        } else if let detail = headingDetail(at: context.date, for: cards) {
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
                ForEach(cards) { entry in
                    let row = entry.row
                    let windows = entry.windows
                    let state = ReadingState(
                        row: row, provider: provider, refreshFailed: refreshFailed, now: context.date)
                    let amount = currentAmount(row, at: context.date)
                    let remaining = valueMode == .remaining ? amount?.remainingLabel(locale: locale) : nil
                    let wait = row.rateLimitHelp(at: context.date)
                    let softNote: String? = if case .rateLimited = state { state.note(now: context.date) } else { nil }
                    VStack(alignment: .leading, spacing: 4) {
                        HStack(spacing: isMini ? 8 : 12) {
                            VStack(alignment: .leading, spacing: isMini ? 2 : 4) {
                                HStack(spacing: 4) {
                                    Text(entry.title).font(
                                        .system(size: isMini ? 12 : 13, weight: .medium)
                                    )
                                    .lineLimit(1).allowsTightening(true).minimumScaleFactor(0.9)
                                    .truncationMode(.middle)
                                    .help([row.name, row.sharedModels].compactMap { $0 }.joined(separator: " · "))
                                    UsageReadingDetails(
                                        provider: provider, row: row, now: context.date, remaining: remaining,
                                        limits: entry.limits)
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
                                                row.amount.map { valueMode.balanceDetails($0, locale: locale) },
                                            ]
                                            .compactMap { $0 }
                                            .joined(separator: " · "))
                                    } else if let limits = entry.limits {
                                        limits.label
                                    } else if let plan = ProviderStyle.planLabel(row.plan) {
                                        Text(plan)
                                    }
                                    if row.bankedResets != nil {
                                        UsageReadingDetails(
                                            provider: provider, row: row, now: context.date, remaining: remaining,
                                            labelStyle: .compactBanked)
                                    }
                                    ForEach(entry.sources) { source in
                                        if let alert = DockResetAlert(
                                            deadlines: deadlines, providerID: provider.id, account: .account(source.id),
                                            now: context.date, thresholds: resetThresholds)
                                        {
                                            ResetAlertDetails(provider: provider, row: source, alert: alert, now: context.date)
                                        }
                                    }
                                }.font(.system(size: isMini ? 10 : 11)).foregroundStyle(.secondary).lineLimit(1)
                                if showHeading, cards.count > 1, let amount {
                                    balance(amount).font(.system(size: 11))
                                }
                            }.frame(width: isMini ? 96 : 124, alignment: .leading)
                            if !windows.isEmpty {
                                LazyVGrid(
                                    columns: Array(
                                        repeating: GridItem(.flexible(), spacing: isMini ? 8 : 12),
                                        count: min(2, windows.count)),
                                    spacing: isMini ? 6 : 10
                                ) {
                                    ForEach(Array(windows.enumerated()), id: \.offset) { _, item in
                                        UsageMetricView(
                                            reading: WindowReading(window: item.window, state: state, now: context.date),
                                            tint: ProviderStyle.tint(provider.id), now: context.date,
                                            trend: history.trend(
                                                provider: provider.id, row: item.source, window: item.window,
                                                now: context.date),
                                            valueMode: valueMode, labelOverride: item.label,
                                            shortLabel: entry.limits == .both && item.source == row.id ? "Budget" : nil)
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
                    .background {
                        if highlightedRows.contains(row.id) {
                            RoundedRectangle(cornerRadius: 8).fill(ProviderStyle.tint(provider.id).opacity(0.08))
                                .padding(-4)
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
