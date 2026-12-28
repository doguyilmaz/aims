import SwiftUI
import UsageCore

struct ProviderRefreshSchedule: View {
    let providers: [UsageProvider]

    var body: some View {
        let scheduled = providers.filter { $0.installed && ($0.refreshInterval ?? 0) > 0 }
        if !scheduled.isEmpty {
            VStack(alignment: .leading, spacing: 12) {
                Text("Minimum time between checks").font(.callout).foregroundStyle(.secondary)
                LazyVGrid(columns: [GridItem(.adaptive(minimum: 200), spacing: 36)], spacing: 12) {
                    ForEach(scheduled) { provider in
                        if let interval = provider.refreshInterval {
                            let duration = interval.isMultiple(of: 60) ? "\(interval / 60) min" : "\(interval) sec"
                            HStack(spacing: 8) {
                                ProviderMark(id: provider.id, size: 17).accessibilityHidden(true)
                                Text(ProviderStyle.title(provider))
                                Spacer(minLength: 4)
                                Text(duration)
                                    .monospacedDigit().fixedSize().foregroundStyle(.secondary)
                            }
                            .accessibilityElement(children: .ignore)
                            .accessibilityLabel(ProviderStyle.title(provider))
                            .accessibilityValue(duration)
                            .help(reason(for: provider.id))
                        }
                    }
                }.accessibilityElement(children: .contain)
            }.padding(.vertical, 4)
        }
    }

    private func reason(for provider: String) -> String {
        switch provider {
        case "claude": "Claude limits how often usage can be read."
        case "agy": "Frequent checks can trigger Google verification."
        case "grok": "Every 2 min while you use Grok, every 30 min otherwise."
        default: "Each check briefly starts the provider’s CLI."
        }
    }
}
