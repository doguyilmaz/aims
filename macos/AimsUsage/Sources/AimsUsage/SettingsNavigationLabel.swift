import SwiftUI

struct SettingsNavigationLabel: View {
    let page: SettingsPage
    let needsAttention: Bool

    var body: some View {
        HStack(spacing: 9) {
            SettingsGlyph(page: page, attention: needsAttention)
            Text(page.rawValue).lineLimit(1)
        }
        .accessibilityElement(children: .combine)
        .accessibilityLabel(needsAttention ? "\(page.path), needs attention" : page.path)
    }
}
