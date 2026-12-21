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
        let used: Double
        let reset: Date?
        let blocked: Bool
        let exhausted: Bool

        func limit(in mode: DockValueMode) -> DockSummary.Limit {
            .init(label: label, percent: mode.percent(fromUsed: used), reset: reset)
        }
    }

    let short: Window
    let long: Window

    init?(row: UsageRow, state: ReadingState, now: Date) {
        let windows = (row.windows ?? []).compactMap { window -> Window? in
            let reading = WindowReading(window: window, state: state, now: now)
            guard let used = reading.percent else { return nil }
            return Window(label: DockWindowFocus.normalized(window.label), used: used, reset: window.resetsAt,
                          blocked: reading.blocked, exhausted: reading.blocked || (reading.warns && used >= 100))
        }
        func unique(_ labels: [String]) -> Window? {
            for label in labels {
                let matches = windows.filter { $0.label == label }
                if !matches.isEmpty { return matches.count == 1 ? matches.first : nil }
            }
            return nil
        }
        guard let short = unique(["5h", "1d"]), let long = unique(["7d", "month"]) else { return nil }
        self.short = short
        self.long = long
    }
}
