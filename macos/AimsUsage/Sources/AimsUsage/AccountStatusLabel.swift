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

    private var symbol: String {
        switch status {
        case .ready: "checkmark.circle.fill"
        case .needsLogin: "key.fill"
        case .paused: "pause.circle.fill"
        case .limited: "clock.fill"
        case .duplicate: "person.2.fill"
        case .needsUpdate: "arrow.down.circle.fill"
        case .unchecked: "questionmark.circle"
        case .earlierLogin, .readingUnavailable: "exclamationmark.circle.fill"
        }
    }

    private var label: String {
        switch status {
        case .earlierLogin: "Previous login"
        case .duplicate(let name): "Same as \(name)"
        case .unchecked: "Unchecked"
        default: status.text
        }
    }

    var body: some View {
        HStack(spacing: 5) {
            Image(systemName: symbol).foregroundStyle(tint).accessibilityHidden(true)
            Text(label).lineLimit(2).fixedSize(horizontal: false, vertical: true)
                .multilineTextAlignment(.trailing).foregroundStyle(.secondary)
        }
        .font(.callout)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(status.text)
        .help([status.text, status.detail].compactMap { $0 }.joined(separator: "\n"))
    }
}
