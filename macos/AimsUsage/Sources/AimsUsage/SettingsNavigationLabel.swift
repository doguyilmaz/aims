import SwiftUI

struct SettingsNavigationLabel: View {
    let section: UsageSettingsSection
    let needsAttention: Bool

    var body: some View {
        HStack(spacing: 9) {
            SettingsGlyph(section: section, attention: needsAttention)
            Text(section.title).lineLimit(1)
        }
        .padding(.vertical, 3)
        .accessibilityElement(children: .combine)
        .accessibilityLabel(needsAttention ? "\(section.title), needs attention" : section.title)
    }
}
