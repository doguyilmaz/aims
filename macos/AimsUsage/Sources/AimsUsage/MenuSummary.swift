import Foundation
import UsageCore

struct MenuSummary {
    static func value(snapshot: UsageSnapshot?, now: Date, globalError: String?, hidden: Set<String> = []) -> String? {
        guard globalError == nil else { return nil }
        let percent = snapshot?.providers.filter { $0.installed && !hidden.contains($0.id) }.compactMap {
            DockSummary(provider: $0, now: now).currentPercent
        }.max()
        return percent.map { $0 >= 1_000 ? "999%+" : String(format: "%.0f%%", $0) }
    }
}
