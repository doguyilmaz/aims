import Foundation

public struct UsageProvider: Decodable, Identifiable, Sendable {
    public let id: String
    public let name: String
    public let installed: Bool
    public let rows: [UsageRow]
    public let error: String?
    public let errorKind: String?
    public let attemptedAt: Date?
    public let refreshInterval: Int?

    public var isDiscovered: Bool { installed || !rows.isEmpty }
    public var issue: UsageIssue? { UsageIssue(error: error, kind: errorKind) }
    public var oldestReading: Date? { rows.compactMap(\.observedAt).min() }

    /// The provider with only these of its rows.
    public func with(rows: [UsageRow]) -> Self {
        Self(id: id, name: name, installed: installed, rows: rows, error: error, errorKind: errorKind,
             attemptedAt: attemptedAt, refreshInterval: refreshInterval)
    }

    /// Older than the refresh interval, with room for the app's one-minute tick and a slow read.
    public func isRefreshOverdue(at now: Date) -> Bool {
        guard let oldestReading, let refreshInterval, refreshInterval > 0 else { return false }
        return now.timeIntervalSince(oldestReading) > TimeInterval(refreshInterval) + 120
    }
}
