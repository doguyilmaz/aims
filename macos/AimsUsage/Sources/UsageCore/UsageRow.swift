import Foundation

public struct UsageRow: Decodable, Identifiable, Sendable {
    public let id: String
    public let name: String
    public let plan: String?
    public let detail: String?
    public let amount: UsageAmount?
    public let windows: [UsageWindow]?
    public let bankedResets: ResetBalance?
    public let observedAt: Date?
    public let source: String?
    public let error: String?
    public let errorKind: String?
    public let attemptedAt: Date?
    /// The named account of a meter reading, when the CLI reports one.
    public let profile: String?

    public var issue: UsageIssue? { UsageIssue(error: error, kind: errorKind) }
}
