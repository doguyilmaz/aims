import SwiftUI
import UsageCore

struct GaugeAccountRow: View {
    let provider: UsageProvider
    let row: UsageRow
    let refreshFailed: Bool
    @Environment(\.usageHistory) private var history

    var body: some View {
        TimelineView(.periodic(from: .now, by: 60)) { context in
            let state = ReadingState(row: row, provider: provider, refreshFailed: refreshFailed, now: context.date)
            let note = state.note(now: context.date)
            HStack(alignment: .center, spacing: 10) {
                VStack(alignment: .leading, spacing: 1) {
                    Text(ProviderStyle.accountName(row))
                        .font(.system(size: 11, weight: .medium))
                        .lineLimit(1).truncationMode(.middle).help(row.name)
                    HStack(spacing: 4) {
                        if row.bankedResets != nil {
                            UsageReadingDetails(provider: provider, row: row, labelStyle: .compactBanked)
                        } else if note == nil, let plan = ProviderStyle.planLabel(row.plan) {
                            Text(plan).lineLimit(1).help(plan)
                        }
                        if let note {
                            Text(note).lineLimit(1).help(
                                [row.error ?? provider.error, state.detail].compactMap { $0 }.joined(separator: " · "))
                        }
                        UsageReadingDetails(provider: provider, row: row)
                    }.font(.system(size: 10)).foregroundStyle(.secondary)
                }.frame(width: 96, alignment: .leading)
                if let windows = row.windows, !windows.isEmpty {
                    LazyVGrid(
                        columns: [GridItem(.flexible(), spacing: 8), GridItem(.flexible(), spacing: 8)],
                        alignment: .leading, spacing: 6
                    ) {
                        ForEach(Array(windows.enumerated()), id: \.offset) { _, window in
                            VStack(alignment: .leading, spacing: 2) {
                                GaugeMetric(
                                    reading: WindowReading(window: window, state: state, now: context.date),
                                    tint: ProviderStyle.tint(provider.id), now: context.date)
                                UsageSparkline(
                                    trend: history.trend(
                                        provider: provider.id, row: row.id, window: window, now: context.date),
                                    tint: ProviderStyle.tint(provider.id), label: WindowText.label(window), height: 10)
                            }
                        }
                    }.frame(maxWidth: .infinity, alignment: .leading)
                } else {
                    Text("Limits not reported")
                        .font(.system(size: 11)).foregroundStyle(.secondary)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
            }.frame(maxWidth: .infinity, minHeight: 32, alignment: .leading)
        }
    }

}
