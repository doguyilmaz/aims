import SwiftUI

/// Keep the leading symbol centered against either one or two lines of copy.
struct SettingsRowLabel: View {
    let title: String
    let symbol: String

    let detail: String?

    init(_ title: String, _ symbol: String, detail: String? = nil) {
        self.title = title
        self.symbol = symbol
        self.detail = detail
    }

    var body: some View {
        HStack(spacing: 9) {
            Image(systemName: symbol)
                .font(.system(size: 13, weight: .medium))
                .foregroundStyle(.secondary)
                .frame(width: 18).accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 3) {
                Text(title)
                if let detail { Text(detail).font(.callout).foregroundStyle(.secondary) }
            }
        }.accessibilityElement(children: .combine)
    }
}
