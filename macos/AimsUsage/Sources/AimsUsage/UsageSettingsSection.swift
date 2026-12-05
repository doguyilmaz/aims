import SwiftUI

enum UsageSettingsSection: String, CaseIterable, Identifiable {
    case general
    case providers
    case dock
    case accounts

    var id: Self { self }

    var title: String {
        switch self {
        case .general: "General"
        case .providers: "Providers"
        case .dock: "Edge Dock"
        case .accounts: "Accounts"
        }
    }

    var symbol: String {
        switch self {
        case .general: "slider.horizontal.3"
        case .providers: "list.bullet"
        case .dock: "sidebar.right"
        case .accounts: "person.2"
        }
    }

    var tint: Color {
        switch self {
        case .general: .blue
        case .providers: .orange
        case .dock: .purple
        case .accounts: .green
        }
    }

    var subtitle: String {
        switch self {
        case .general: "Appearance, refresh, updates and the aims CLI."
        case .providers: "Order or hide providers and choose what Edge Dock shows for each."
        case .dock: "Where the Dock lives, how it behaves and what it shows."
        case .accounts: "Each login aims manages, and the account it really belongs to."
        }
    }
}
