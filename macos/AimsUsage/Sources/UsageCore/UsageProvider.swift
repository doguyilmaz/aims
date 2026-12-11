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
}
