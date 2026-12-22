import SwiftUI
import UsageCore

/// How long ago the provider's oldest reading was taken.
struct ReadingAge: View {
    let provider: UsageProvider
    let now: Date

    var body: some View {
        if let oldest = provider.oldestReading {
            let age = ReadingState.timeAgo(since: oldest, now: now)
            let overdue = provider.isRefreshOverdue(at: now)
            Text(age).monospacedDigit().lineLimit(1).fixedSize()
                .foregroundStyle(overdue ? Color.orange : .secondary)
                .help(
                    "Oldest reported update: \(oldest.formatted(date: .abbreviated, time: .shortened))"
                        + (overdue ? " · due for a refresh" : ""))
                .accessibilityLabel("Checked \(age)" + (overdue ? ", due for a refresh" : ""))
        }
    }
}
