import AppKit
import SwiftUI

/// Shown instead of an empty overview or Edge Dock when the user hid every provider.
struct AllProvidersHiddenView: View {
    let model: UsageModel
    var compact = false
    @Environment(\.openSettings) private var openSettings

    var body: some View {
        if compact {
            Button(action: showProviderSettings) {
                VStack(spacing: 6) {
                    Image(systemName: "eye.slash")
                    Text("Hidden")
                }
                .font(.system(size: 12)).foregroundStyle(.secondary).frame(height: 50)
            }
            .buttonStyle(.plain)
            .help("All providers are hidden · show them in Settings → Providers")
            .accessibilityLabel("All providers are hidden; open Settings → Providers")
        } else {
            ContentUnavailableView {
                Label("All providers hidden", systemImage: "eye.slash")
            } description: {
                Text("Show them again in Settings → Providers.")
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
