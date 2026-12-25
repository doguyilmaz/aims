import Foundation

public struct UsageRow: Decodable, Identifiable, Sendable {
    public let id: String
    public let name: String
    public let plan: String?
    public let detail: String?
    public let amount: UsageAmount?
    public let limitKind: String?
    public let windows: [UsageWindow]?
    public let bankedResets: ResetBalance?
    public let observedAt: Date?
    public let source: String?
    public let error: String?
    public let errorKind: String?
    public let attemptedAt: Date?
    public let restUntil: Date?
    /// The named account of a meter reading, when the CLI reports one.
    public let profile: String?
    public let orderBlocked: Bool?
    /// When the sign-in ends for good, when the CLI knows it.
    public let loginEndsAt: Date?
    /// The models that share these windows, when the CLI names them.
    public let models: [String]?

    public var isRateLimited: Bool {
        errorKind == "rateLimited" || error?.hasPrefix("Claude usage is temporarily rate limited;") == true
    }

    public var sharedModels: String? {
        models.flatMap { $0.isEmpty ? nil : "Shared by " + $0.joined(separator: ", ") }
    }

    public var actionableError: String? { isRateLimited ? nil : error }

    public var issue: UsageIssue? { UsageIssue(error: actionableError, kind: errorKind) }

    public func rateLimitHelp(at now: Date) -> String? {
        guard isRateLimited else { return nil }
        if let restUntil, restUntil > now {
            let minutes = Int(ceil(restUntil.timeIntervalSince(now) / 60))
            return "Claude asked aims to wait. Next check in \(minutes) min or later."
        }
        return "Claude asked aims to wait before checking usage again."
    }
}
