import Foundation

/// One history reading: when, and the percent used then. aims writes it as
/// `[unixSeconds, percent]`.
public struct UsagePoint: Decodable, Equatable, Sendable {
    public let date: Date
    public let percent: Double

    public init(date: Date, percent: Double) {
        self.date = date
        self.percent = percent
    }

    public init(from decoder: any Decoder) throws {
        var container = try decoder.unkeyedContainer()
        // History timestamps are Unix seconds, outside the decoder's Date strategy.
        let offset = decoder.userInfo[.previewDateOffset] as? TimeInterval ?? 0
        date = Date(timeIntervalSince1970: try container.decode(Double.self) + offset)
        percent = try container.decode(Double.self)
    }
}

/// The last 14 days of each window, from `aims usage --json --history`, keyed
/// by "<provider>/<rowId>" and then by the window's ID or label.
public struct UsageHistory: Decodable, Equatable, Sendable {
    public var rows: [String: [String: [UsagePoint]]]
    /// When the history was read; the right end of its trend lines.
    public var asOf: Date?

    public static let empty = UsageHistory(rows: [:])

    public init(rows: [String: [String: [UsagePoint]]], asOf: Date? = nil) {
        self.rows = rows
        self.asOf = asOf
    }

    public init(from decoder: any Decoder) throws {
        rows = try decoder.singleValueContainer().decode([String: [String: [UsagePoint]]].self)
    }

    public func points(provider: String, row: String, window: UsageWindow) -> [UsagePoint] {
        let key = window.id.flatMap { $0.isEmpty ? nil : $0 } ?? window.label
        return rows["\(provider)/\(row)"]?[key] ?? []
    }

    public func trend(provider: String, row: String, window: UsageWindow, now: Date) -> UsageTrend {
        UsageTrend(points: points(provider: provider, row: row, window: window), end: asOf ?? now)
    }
}

/// A window's usage over the last 14 days, as a trend line shows it.
public struct UsageTrend: Equatable, Sendable {
    public static let span: TimeInterval = 14 * 86_400

    public let points: [UsagePoint]
    public let start: Date
    public let end: Date

    public init(points: [UsagePoint], end: Date) {
        let start = end.addingTimeInterval(-Self.span)
        self.start = start
        self.end = end
        self.points = points.filter { $0.percent.isFinite && $0.percent >= 0 && $0.date >= start && $0.date <= end }
            .sorted { $0.date < $1.date }
    }

    /// A single point is not a trend.
    public var isVisible: Bool { points.count >= 2 }
    public var peak: Double? { points.map(\.percent).max() }

    /// Snap to an actual measurement. Interpolating across resets would invent values.
    public func nearestSample(to date: Date) -> UsagePoint? {
        guard isVisible, date >= start, date <= end else { return nil }
        var lower = 0
        var upper = points.count
        while lower < upper {
            let mid = lower + (upper - lower) / 2
            if points[mid].date < date { lower = mid + 1 } else { upper = mid }
        }
        guard lower > 0 else { return points.first }
        guard lower < points.count else { return points.last }
        let before = points[lower - 1], after = points[lower]
        return date.timeIntervalSince(before.date) <= after.date.timeIntervalSince(date) ? before : after
    }

    /// "7d trend, peak 82%".
    public func accessibilityLabel(window label: String) -> String {
        "\(label) trend over 14 days" + (peak.map { String(format: ", peak %.0f%%", $0) } ?? "")
    }
}
