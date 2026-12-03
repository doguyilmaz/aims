import SwiftUI

enum UsageSettingsSection: String, CaseIterable, Identifiable {
    case general
    case providers
    case dock

    var id: Self { self }

    var title: String {
        switch self {
        case .general: "General"
        case .providers: "Providers"
        case .dock: "Edge Dock"
        }
    }

    var symbol: String {
        switch self {
        case .general: "slider.horizontal.3"
        case .providers: "list.bullet"
        case .dock: "sidebar.right"
        }
    }

    var tint: Color {
        switch self {
        case .general: .blue
        case .providers: .orange
        case .dock: .purple
        }
    }

    var subtitle: String {
        switch self {
        case .general: "Appearance, refresh, updates and the aims CLI."
        case .providers: "Order providers and choose what Edge Dock shows for each."
        case .dock: "Where the Dock lives, how it behaves and what it shows."
        }
    }
}
