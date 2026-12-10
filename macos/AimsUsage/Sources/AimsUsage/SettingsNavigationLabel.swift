import SwiftUI

struct SettingsNavigationLabel: View {
    let section: UsageSettingsSection
    let needsAttention: Bool

    var body: some View {
        Label {
            Text(section.title)
        } icon: {
            Image(systemName: section.symbol)
                .font(.system(size: 16, weight: .medium))
                .foregroundStyle(section.tint)
                .frame(width: 24, height: 24)
                .overlay(alignment: .topTrailing) {
                    if needsAttention {
                        Circle().fill(.orange).frame(width: 5, height: 5)
                    }
                }
        }
        .padding(.vertical, 3)
        .accessibilityLabel(needsAttention ? "\(section.title), needs attention" : section.title)
    }
}
