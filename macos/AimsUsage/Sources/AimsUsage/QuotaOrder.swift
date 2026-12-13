import Foundation
import UsageCore

enum QuotaPeriod: String, CaseIterable {
    case long, weekly, monthly, daily, fiveHours

    var title: String {
        switch self {
        case .long: "Weekly or monthly"
        case .weekly: "Weekly"
        case .monthly: "Monthly"
        case .daily: "Daily"
        case .fiveHours: "5 hours"
        }
    }

    private var labels: [String] {
        switch self {
        case .long: ["7d", "month"]
        case .weekly: ["7d"]
        case .monthly: ["month"]
        case .daily: ["1d"]
        case .fiveHours: ["5h"]
        }
    }

    func point(_ windows: [UsageWindow], observed: Date?, interval: Int?, now: Date) -> QuotaPoint? {
        guard let observed, observed <= now,
              now.timeIntervalSince(observed) <= max(600, Double(interval ?? 0) * 2),
              windows.allSatisfy({ window in
                  guard let percent = window.periodPercent(at: now) else { return false }
                  return percent < 100 && window.limited != true
              }) else { return nil }
        for label in labels {
            let matches = windows.filter { DockWindowFocus.normalized($0.label) == label }
            if matches.isEmpty { continue }
            // Multiple readings with the same label have no unique comparison basis.
            guard matches.count == 1, let w = matches.first else { return nil }
            return QuotaPoint(label: label, remaining: 100 - w.pct, reset: w.resetsAt)
        }
        return nil
    }
}

struct QuotaPoint {
    let label: String
    let remaining: Double
    let reset: Date?
}

enum QuotaOrder: String, CaseIterable {
    case manual, least, reset, most

    var title: String {
        switch self {
        case .manual: "Manual"
        case .least: "Least remaining"
        case .reset: "Reset soonest"
        case .most: "Most remaining"
        }
    }

    func precedes(_ lhs: QuotaPoint?, _ rhs: QuotaPoint?) -> Bool {
        guard self != .manual, let lhs else { return false }
        guard let rhs else { return true }
        if self != .reset, lhs.remaining != rhs.remaining {
            return self == .least ? lhs.remaining < rhs.remaining : lhs.remaining > rhs.remaining
        }
        return (lhs.reset ?? .distantFuture) < (rhs.reset ?? .distantFuture)
    }

    func best(in provider: UsageProvider, account: DockAccountFocus, period: QuotaPeriod, now: Date)
        -> (row: UsageRow, point: QuotaPoint)?
    {
        guard self != .manual, provider.installed, provider.error == nil, provider.errorKind == nil else { return nil }
        let routed = provider.id == "claude" || provider.id == "codex"
        var best: (row: UsageRow, point: QuotaPoint)?
        for row in account.rows(in: provider) {
            guard !routed || !row.id.contains("/"), row.orderBlocked != true,
                  row.error == nil, row.errorKind == nil, row.amount?.unit != "USD", let windows = row.windows else { continue }
            let limits = windows.filter { !routed || $0.label.split(whereSeparator: \.isWhitespace).count <= 1 }
            guard let point = period.point(limits, observed: row.observedAt, interval: provider.refreshInterval, now: now),
                  self != .reset || point.reset != nil else { continue }
            if precedes(point, best?.point) { best = (row, point) }
        }
        return best
    }

    // Keep the original row (including its forecast) intact in the report.
    func ranked(_ row: TokenReport.Window, period: QuotaPeriod, now: Date) -> (TokenReport.Window, QuotaPoint?) {
        guard self != .manual, row.State == "ready" || row.State == "measured",
              row.Amount?.unit != "USD", let windows = row.Windows,
              let point = period.point(windows, observed: Date(timeIntervalSince1970: Double(row.Observed) / 1000),
                                       interval: row.RefreshInterval, now: now),
              self != .reset || point.reset != nil else { return (row, nil) }
        var reading = row
        if DockWindowFocus.normalized(row.Window) != point.label {
            reading.Pace = nil
            reading.Limit = 0
        }
        reading.Window = point.label
        reading.Remaining = point.remaining
        reading.Reset = point.reset.map { Int64($0.timeIntervalSince1970 * 1000) } ?? 0
        return (reading, point)
    }
}

extension UsageModel {
    func capacityReadings(_ rows: [TokenReport.Window]) -> [(row: TokenReport.Window, ranked: Bool)] {
        let manual = orderedProviders.map(\.id)
        func index(_ row: TokenReport.Window) -> Int {
            manual.firstIndex(of: String(row.Account.prefix { $0 != "/" })) ?? .max
        }
        return rows.sorted { index($0) < index($1) }
            .map { quotaOrder.ranked($0, period: quotaPeriod, now: summaryDate) }
            .sorted { quotaOrder.precedes($0.1, $1.1) }
            .map { ($0.0, $0.1 != nil) }
    }
}
