import SwiftUI

enum UsageSettingsSection: String, CaseIterable, Identifiable {
    case welcome
    case general
    case analytics
    case providers
    case terminal
    case dock
    case accounts
    case health

    var id: Self { self }

    var title: String {
        switch self {
        case .welcome: "Get started"
        case .general: "General"
        case .analytics: "Analytics"
        case .providers: "Providers"
        case .dock: "Edge Dock"
        case .accounts: "Accounts"
        case .terminal: "Terminal"
        case .health: "Health"
        }
    }

    var symbol: String {
        switch self {
        case .welcome: "sparkles"
        case .general: "slider.horizontal.3"
        case .analytics: "chart.bar"
        case .providers: "list.bullet"
        case .dock: "sidebar.right"
        case .accounts: "person.2"
        case .terminal: "terminal"
        case .health: "heart.text.square"
        }
    }

    var tint: Color {
        switch self {
        case .welcome: .indigo
        case .general: .blue
        case .analytics: .teal
        case .providers: .orange
        case .dock: .purple
        case .accounts: .green
        case .terminal: .indigo
        case .health: .orange
        }
    }

    var pages: [SettingsPage] {
        switch self {
        case .welcome: [.welcome]
        case .general: [.general]
        case .analytics: [.activity, .capacity, .budgets]
        case .providers: [.providers]
        case .dock: [.placement, .appearance, .behavior]
        case .accounts: [.profiles, .switching]
        case .terminal: [.terminal]
        case .health: [.tools, .checks]
        }
    }
}

enum SettingsPage: String, CaseIterable {
    case welcome = "Get started"
    case general = "General"
    case activity = "Activity"
    case capacity = "Capacity"
    case budgets = "Budgets"
    case providers = "Providers"
    case terminal = "Terminal"
    case placement = "Placement"
    case appearance = "Appearance"
    case behavior = "Behavior"
    case profiles = "Profiles"
    case switching = "Switching"
    case tools = "CLI updates"
    case checks = "Checks"

    var section: UsageSettingsSection {
        switch self {
        case .welcome: .welcome
        case .general: .general
        case .activity, .capacity, .budgets: .analytics
        case .providers: .providers
        case .placement, .appearance, .behavior: .dock
        case .profiles, .switching: .accounts
        case .terminal: .terminal
        case .tools, .checks: .health
        }
    }

    var symbol: String {
        switch self {
        case .welcome, .general, .providers, .terminal: section.symbol
        case .activity: "chart.bar.xaxis"
        case .capacity: "gauge.with.dots.needle.50percent"
        case .budgets: "creditcard"
        case .placement: "display"
        case .appearance: "rectangle.3.group"
        case .behavior: "switch.2"
        case .profiles: "person.2"
        case .switching: "arrow.triangle.swap"
        case .tools: "arrow.down.circle"
        case .checks: "heart.text.square"
        }
    }

    var path: String {
        section.pages.count > 1 ? "\(section.title) → \(rawValue)" : section.title
    }
}
