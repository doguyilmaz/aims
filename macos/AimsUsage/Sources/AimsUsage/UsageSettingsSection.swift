import SwiftUI

enum UsageSettingsSection: String, CaseIterable, Identifiable {
    case general
    case providers
    case dock
    case accounts
    case health

    var id: Self { self }

    var title: String {
        switch self {
        case .general: "General"
        case .providers: "Providers"
        case .dock: "Edge Dock"
        case .accounts: "Accounts"
        case .health: "Health"
        }
    }

    var symbol: String {
        switch self {
        case .general: "slider.horizontal.3"
        case .providers: "list.bullet"
        case .dock: "sidebar.right"
        case .accounts: "person.2"
        case .health: "heart.text.square"
        }
    }

    var tint: Color {
        switch self {
        case .general: .blue
        case .providers: .orange
        case .dock: .purple
        case .accounts: .green
        case .health: .orange
        }
    }

    var subtitle: String {
        switch self {
        case .general: "Appearance, refresh, updates and the aims CLI."
        case .providers: "Order or hide providers and choose what Edge Dock shows for each."
        case .dock: "Where the Dock lives, how it behaves and what it shows."
        case .accounts: "Each login aims manages, and the account it really belongs to."
        case .health: "See which tools are available, what’s set up, and what needs attention."
        }
    }
}
