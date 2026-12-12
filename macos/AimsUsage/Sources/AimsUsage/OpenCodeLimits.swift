import SwiftUI
import UsageCore

/// These are the limits returned by one workspace, independent of how
/// individual requests were billed. Older caches omit the classification.
enum OpenCodeLimits: String {
    case go = "Go"
    case console = "Console"
    case both = "Go + Console"

    init?(row: UsageRow) {
        switch row.limitKind {
        case "go": self = .go
        case "console": self = .console
        default: return nil
        }
    }

    init?(_ provider: UsageProvider) {
        guard provider.id == "opencode", let first = provider.rows.first,
              provider.rows.allSatisfy({ $0.profile == first.profile }) else { return nil }
        let kinds = provider.rows.compactMap { OpenCodeLimits(row: $0) }
        guard kinds.count == provider.rows.count, let kind = kinds.first else { return nil }
        self = kinds.allSatisfy { $0 == kind } ? kind : .both
    }

    var help: String {
        switch self {
        case .go: "OpenCode Go allowance. The subscription tier is not reported."
        case .console: "Console spending limit. A budget can cover pay-as-you-go usage and other charges."
        case .both: "Go allowance and Console budget. The budget can cover extra usage paid from credits."
        }
    }

    var label: some View {
        Text(rawValue).lineLimit(1).help(help).accessibilityHint(help)
    }
}
