import SwiftUI

/// Token charts have a separate aggregate color. Do not recolor quota states or brand marks.
enum AnalyticsPalette {
    static func tint(_ provider: String) -> Color {
        switch provider {
        case "claude", "codex", "kiro", "agy": ProviderStyle.tint(provider)
        case "grok": .secondary
        case "opencode": .orange
        default: .green
        }
    }

    static func rowTint(_ name: String, group: String, provider: String) -> Color {
        if !provider.isEmpty { return tint(provider) }
        switch group {
        case "provider": return tint(name)
        case "model", "session", "account":
            guard let separator = name.firstIndex(of: "/") else { return tint("") }
            return tint(String(name[..<separator]))
        default: return tint("")
        }
    }
}
