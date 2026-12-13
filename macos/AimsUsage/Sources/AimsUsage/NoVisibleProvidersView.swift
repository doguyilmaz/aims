import AppKit
import SwiftUI

struct NoVisibleProvidersView: View {
    let model: UsageModel
    var compact = false
    var iconOnly = false
    @Environment(\.openSettings) private var openSettings

    var body: some View {
        let hidden = model.allProvidersHidden
        let symbol = hidden ? "eye.slash" : "magnifyingglass"
        let title = hidden ? "All providers hidden" : "No providers found"
        if compact {
            Button(action: showProviderSettings) {
                VStack(spacing: 6) {
                    Image(systemName: symbol)
                    if !iconOnly { Text(hidden ? "Hidden" : "Set up") }
                }
                .font(.system(size: 12)).foregroundStyle(.secondary).frame(height: iconOnly ? 26 : 50)
            }
            .buttonStyle(.plain)
            .help("\(title) · open Settings → Providers")
            .accessibilityLabel("\(title), open Settings → Providers")
        } else {
            ContentUnavailableView {
                Label(title, systemImage: symbol)
            } description: {
                Text(hidden ? "Show them again in Settings → Providers." : "Find install commands in Settings → Providers.")
            } actions: {
                Button("Open Settings → Providers", action: showProviderSettings)
            }
            .frame(maxWidth: .infinity).padding(.vertical, 30)
        }
    }

    private func showProviderSettings() {
        model.requestedSettingsSection = .providers
        openSettings()
        NSApp.activate(ignoringOtherApps: true)
    }
}
