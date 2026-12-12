import SwiftUI

/// Reserve the same leading space even for narrow symbols, such as a scrollbar.
struct SettingsRowLabel: View {
    let title: String
    let symbol: String

    init(_ title: String, _ symbol: String) {
        self.title = title
        self.symbol = symbol
    }

    var body: some View {
        HStack(spacing: 9) {
            Image(systemName: symbol)
                .font(.system(size: 13, weight: .medium))
                .foregroundStyle(.secondary)
                .frame(width: 18).accessibilityHidden(true)
            Text(title)
        }.accessibilityElement(children: .combine)
    }
}
