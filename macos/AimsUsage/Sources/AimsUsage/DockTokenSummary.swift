import Foundation

extension TokenReport {
    func coversToday(at now: Date = .now) -> Bool {
        let local = Calendar(identifier: .gregorian).dateComponents([.year, .month, .day], from: now)
        return Through == String(format: "%04d-%02d-%02d", local.year ?? 0, local.month ?? 0, local.day ?? 0)
    }
}

/// Dock values cover all accounts, regardless of the selected quota row.
/// A missing day is never a measured zero. Date labels follow the report,
/// including when yesterday's report is retained after a failed refresh.
struct DockTokenSummary {
    let values: [Int]
    let dates: [String]
    let today: Int?
    let credits: String?
    let partial: Bool

    var hasReading: Bool { today != nil || credits != nil }
    func period(pinned: Bool) -> Int { min(pinned ? 14 : 7, values.count) }

    init?(report: TokenReport?, provider: String, visible: Bool, now: Date = .now) {
        guard visible, let report, report.Settings.Enabled else { return nil }
        let days = report.Dock?[provider] ?? []
        credits = provider == "kiro" && report.coversToday(at: now) ? report.Today.creditText : nil
        partial = provider == "agy" && (report.Stats?.UnverifiedAgy ?? 0) > 0 ||
            provider == "kiro" && (report.Stats?.UnmeasuredKiro ?? 0) > 0
        let style = Date.ISO8601FormatStyle().year().month().day()
        let end = try? style.parse(report.Through)
        today = report.coversToday(at: now) ? days.last.flatMap { $0 > 0 ? $0 : nil } : nil
        if let end, days.contains(where: { $0 > 0 }) {
            // Treat calendar labels as UTC dates, independent of local DST transitions.
            values = days
            dates = days.indices.map { style.format(end.addingTimeInterval(Double($0 + 1 - days.count) * 86400)) }
        } else {
            values = []
            dates = []
        }
    }
}
