import Foundation

/// What a failed reading needs from the user, ordered by urgency.
public enum UsageIssue: Int, Comparable, Sendable {
    case unsupported
    case failed
    case update
    case signIn

    /// An error without a known kind, as an older or newer CLI may send, is a plain failure.
    public init?(error: String?, kind: String?) {
        guard let error, !error.isEmpty else { return nil }
        switch kind {
        case "signIn": self = .signIn
        case "update": self = .update
        case "unsupported": self = .unsupported
        default: self = .failed
        }
    }

    public static func < (lhs: Self, rhs: Self) -> Bool { lhs.rawValue < rhs.rawValue }

    public var label: String {
        switch self {
        case .signIn: "Sign in"
        case .update: "Update"
        case .unsupported: "Not reported"
        case .failed: "Failed"
        }
    }
}
