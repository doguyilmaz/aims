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

    let current: Bool
    var showsCredits: Bool { today == nil && credits != nil }
    var total: Int? {
        guard !values.isEmpty else { return nil }
        var sum = 0
        for value in values {
            let result = sum.addingReportingOverflow(value)
            guard !result.overflow, value >= 0 else { return nil }
            sum = result.partialValue
        }
        return sum
    }

    var period: Int? { showsCredits ? 1 : total == nil ? nil : values.count }

    var title: String {
        if showsCredits { return "Credits today" }
        guard let period else { return "Open Analytics" }
        return current ? "Tokens · \(period)d" : "Tokens · \(period)d to \(dates.last ?? "")"
    }

    var hint: String {
        if showsCredits, let credits { return "\(credits) Kiro credits used today across all accounts · Open Analytics" }
        guard let total, let start = dates.first, let end = dates.last else { return "No recent token measurements · Open Analytics" }
        let count = values.filter { $0 > 0 }.count
        let latest = current ? " · Today: " + (today.map { $0.formatted() } ?? "no measurement") : " · Previous report"
        return "\(total.formatted()) tokens across all accounts · \(start) – \(end) · \(count) days measured" +
            latest + (partial ? " · Partial local coverage" : "") + " · Open Analytics"
    }

    init?(report: TokenReport?, provider: String, visible: Bool, now: Date = .now) {
        guard visible, let report, report.Settings.Enabled else { return nil }
        let days = report.Dock?[provider] ?? []
        current = report.coversToday(at: now)
        credits = provider == "kiro" && current ? report.Today.creditText : nil
        partial = provider == "agy" && (report.Stats?.UnverifiedAgy ?? 0) > 0 ||
            provider == "kiro" && (report.Stats?.UnmeasuredKiro ?? 0) > 0
        let style = Date.ISO8601FormatStyle().year().month().day()
        let end = try? style.parse(report.Through)
        today = current ? days.last.flatMap { $0 > 0 ? $0 : nil } : nil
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
