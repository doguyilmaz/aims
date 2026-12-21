import Foundation
import UsageCore

enum DockSecondLimit: String, CaseIterable {
    case off, bar, innerRing

    var title: String {
        switch self {
        case .off: "Off"
        case .bar: "Bar"
        case .innerRing: "Inner ring"
        }
    }
}

struct DockLimitPair {
    struct Window {
        let label: String
        let used: Double?
        let reset: Date?
        let blocked: Bool
        let exhausted: Bool

        func limit(in mode: DockValueMode) -> DockSummary.Limit? {
            used.map { .init(label: label, percent: mode.percent(fromUsed: $0), reset: reset) }
        }
    }

    /// Nil when the account has no five-hour or daily window at all.
    let short: Window?
    let long: Window

    init?(row: UsageRow, state: ReadingState, now: Date) {
        let windows = (row.windows ?? []).map { window in
            let reading = WindowReading(window: window, state: state, now: now)
            return Window(label: DockWindowFocus.normalized(window.label), used: reading.percent, reset: window.resetsAt,
                          blocked: reading.blocked, exhausted: reading.blocked || (reading.warns && (reading.percent ?? 0) >= 100))
        }
        func first(_ labels: [String]) -> [Window] {
            labels.lazy.map { label in windows.filter { $0.label == label } }.first { !$0.isEmpty } ?? []
        }
        let short = first(["5h", "1d"])
        let long = first(["7d", "month"])
        guard short.count <= 1, long.count == 1, long[0].used != nil else { return nil }
        self.short = short.first
        self.long = long[0]
    }
}
