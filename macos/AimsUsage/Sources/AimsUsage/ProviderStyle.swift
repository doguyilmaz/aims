import SwiftUI
import UsageCore

enum ProviderStyle {
    static func tint(_ id: String) -> Color {
        switch id {
        case "claude": Color(red: 0.851, green: 0.467, blue: 0.341)
        case "codex": .teal
        case "kiro": Color(red: 0.565, green: 0.275, blue: 1)
        case "grok", "opencode": .primary
        case "agy": Color(red: 0.192, green: 0.525, blue: 1)
        default: .gray
        }
    }
    static func symbol(_ id: String) -> String {
        switch id {
        case "claude": "sun.max.fill"
        case "codex": "terminal"
        case "kiro": "sparkle"
        case "grok": "bolt.fill"
        case "agy": "sparkles"
        default: "chevron.left.forwardslash.chevron.right"
        }
    }
    static func title(_ provider: UsageProvider) -> String {
        provider.id == "claude" ? "Claude" : provider.name
    }
    static func accountName(_ row: UsageRow) -> String { displayName(row.name) }

    /// Profile names are lowercase in aims; a model group row joins one to a
    /// provider's name with " · ", so each part is named on its own.
    private static func displayName(_ name: String) -> String {
        if let separator = name.range(of: " · ") {
            return displayName(String(name[..<separator.lowerBound])) + " · "
                + displayName(String(name[separator.upperBound...]))
        }
        switch name {
        case "Gemini Models": return "Gemini"
        case "Claude and GPT models": return "Claude / GPT"
        case "Gemini 4 Argon": return "Argon 4"
        case "Gemini 4 Carbon": return "Carbon 4"
        default: return name.prefix(1).uppercased() + name.dropFirst()
        }
    }

    /// When a balance occupies the subtitle, keep a common plan visible once.
    static func sharedMeterPlan(_ provider: UsageProvider) -> String? {
        guard let first = provider.rows.first, let plan = planLabel(first.plan),
              provider.rows.allSatisfy({ $0.amount != nil && planLabel($0.plan) == plan }) else { return nil }
        return plan
    }

    static func planLabel(_ plan: String?) -> String? {
        guard let plan, !plan.isEmpty else { return nil }
        switch plan.lowercased() {
        case "self_serve_business_prolite", "business": return "Business"
        case "plus": return "Plus"
        case "pro": return "Pro"
        case "team": return "Team"
        case "kiro pro max": return "Pro Max"
        default: return plan.replacingOccurrences(of: "_", with: " ")
        }
    }
}
