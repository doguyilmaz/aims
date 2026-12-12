import SwiftUI

enum UsageSettingsSection: String, CaseIterable, Identifiable {
    case general
    case providers
    case dock
    case accounts
    case terminal
    case health

    var id: Self { self }

    var title: String {
        switch self {
        case .general: "General"
        case .providers: "Providers"
        case .dock: "Edge Dock"
        case .accounts: "Accounts"
        case .terminal: "Terminal"
        case .health: "Health"
        }
    }

    var symbol: String {
        switch self {
        case .general: "slider.horizontal.3"
        case .providers: "list.bullet"
        case .dock: "sidebar.right"
        case .accounts: "person.2"
        case .terminal: "terminal"
        case .health: "heart.text.square"
        }
    }

    var tint: Color {
        switch self {
        case .general: .blue
        case .providers: .orange
        case .dock: .purple
        case .accounts: .green
        case .terminal: .indigo
        case .health: .orange
        }
    }

    var pages: [SettingsPage] {
        switch self {
        case .general: [.general]
        case .providers: [.providers]
        case .dock: [.placement, .behavior]
        case .accounts: [.profiles, .switching]
        case .terminal: [.terminal]
        case .health: [.tools, .checks]
        }
    }
}

enum SettingsPage: String, CaseIterable {
    case general = "General"
    case providers = "Providers"
    case placement = "Placement"
    case behavior = "Behavior & alerts"
    case profiles = "Profiles"
    case switching = "Switching"
    case terminal = "Terminal"
    case tools = "Tools & updates"
    case checks = "Setup & checks"

    var section: UsageSettingsSection {
        switch self {
        case .general: .general
        case .providers: .providers
        case .placement, .behavior: .dock
        case .profiles, .switching: .accounts
        case .terminal: .terminal
        case .tools, .checks: .health
        }
    }

    var path: String {
        section.pages.count > 1 ? "\(section.title) → \(rawValue)" : section.title
    }
}
