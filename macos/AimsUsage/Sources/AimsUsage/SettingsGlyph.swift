import SwiftUI

/// A consistent navigation mark in the sidebar and in search results.
struct SettingsGlyph: View {
    let section: UsageSettingsSection
    var attention = false

    var body: some View {
        Image(systemName: section.symbol)
            .font(.system(size: 12, weight: .semibold))
            .foregroundStyle(.white)
            .frame(width: 22, height: 22)
            .background(section.tint.gradient, in: .rect(cornerRadius: 6))
            .overlay(alignment: .topTrailing) {
                if attention {
                    Image(systemName: "exclamationmark")
                        .font(.system(size: 8, weight: .heavy)).foregroundStyle(.white)
                        .frame(width: 12, height: 12).background(.red, in: Circle())
                        .offset(x: 4, y: -3)
                }
            }
            .accessibilityHidden(true)
    }
}
