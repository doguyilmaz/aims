import Foundation
import UsageCore

struct MenuSummary {
    let provider: UsageProvider
    let percent: Double

    func label(in mode: DockValueMode) -> String {
        DockSummary.formatted(mode.percent(fromUsed: percent))
    }

    static func highest(snapshot: UsageSnapshot?, now: Date, globalError: String?, hidden: Set<String> = []) -> Self? {
        guard globalError == nil else { return nil }
        return snapshot?.displayProviders(order: [], hidden: hidden).compactMap { provider in
            DockSummary(provider: provider, now: now).currentPercent.map { Self(provider: provider, percent: $0) }
        }.max { $0.percent < $1.percent }
    }

    static func value(snapshot: UsageSnapshot?, now: Date, globalError: String?, hidden: Set<String> = []) -> String? {
        highest(snapshot: snapshot, now: now, globalError: globalError, hidden: hidden)?.label(in: .used)
    }
}
