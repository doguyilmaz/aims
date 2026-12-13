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
    let creditDays: [Double]
    var days: [TokenReport.Metric] {
        dates.indices.map { i in
            showsCredits ? .init(Name: dates[i], KiroCredits: creditDays[i]) : .init(Name: dates[i], Tokens: values[i])
        }
    }
    let dates: [String]
    let today: Int?
    let credits: String?
    let partial: Bool

    let current: Bool
    var showsCredits: Bool { credits != nil }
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

    var period: Int? { showsCredits ? creditDays.count : total == nil ? nil : values.count }

    var title: String {
        guard let period else { return "Open Analytics" }
        if current && showsCredits && period == 1 { return "Credits today" }
        let label = (showsCredits ? "Credits" : "Tokens") + " · \(period)d"
        return current ? label : label + " to " + (dates.last ?? "")
    }

    var hint: String {
        if showsCredits, let credits {
            let count = creditDays.filter { $0 > 0 }.count
            return "\(credits) Kiro credits used across all accounts · \(dates.first ?? "") – \(dates.last ?? "") · \(count) days measured" +
                (current ? "" : " · Previous report") + " · Open Analytics"
        }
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
        partial = provider == "agy" && (report.Stats?.UnverifiedAgy ?? 0) > 0 ||
            provider == "kiro" && (report.Stats?.UnmeasuredKiro ?? 0) > 0
        let style = Date.ISO8601FormatStyle().year().month().day()
        let end = try? style.parse(report.Through)
        var daily: [Double] = []
        if provider == "kiro", end != nil {
            // Older CLI reports only supplied today's metering.
            daily = report.DockKiroCredits ?? (current ? [report.Today.KiroCredits ?? 0] : [])
        }
        let sum = daily.reduce(0, +)
        if sum > 0, sum.isFinite, daily.allSatisfy({ $0 >= 0 }) {
            creditDays = daily
            credits = TokenReport.Metric(KiroCredits: sum).creditText
            values = []
        } else {
            creditDays = []
            credits = nil
            values = end != nil && days.contains(where: { $0 > 0 }) ? days : []
        }
        today = current ? values.last.flatMap { $0 > 0 ? $0 : nil } : nil
        let count = max(values.count, creditDays.count)
        dates = end.map { last in
            (0..<count).map { style.format(last.addingTimeInterval(Double($0 + 1 - count) * 86400)) }
        } ?? []
    }
}
