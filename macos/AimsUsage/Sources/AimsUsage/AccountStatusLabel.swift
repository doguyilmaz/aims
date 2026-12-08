import SwiftUI

struct AccountStatusLabel: View {
    let status: AccountAvailability

    private var tint: Color {
        switch status {
        case .ready: .green
        case .needsLogin: .red
        case .paused, .unchecked, .readingUnavailable: .gray
        default: .orange
        }
    }

    var body: some View {
        HStack(spacing: 5) {
            Circle().fill(tint).frame(width: 6, height: 6).accessibilityHidden(true)
            Text(status.text).multilineTextAlignment(.trailing)
        }
        .font(.callout)
        .foregroundStyle(.secondary)
        .help(status.detail ?? status.text)
    }
}
