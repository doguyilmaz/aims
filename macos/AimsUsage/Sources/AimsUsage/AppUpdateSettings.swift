import SwiftUI

struct AppUpdateSettings: View {
    @ObservedObject var updater: AppUpdater

    var body: some View {
        if updater.isConfigured {
            Toggle(
                "Automatically check for app updates",
                isOn: Binding(
                    get: { updater.automaticChecks }, set: { updater.setAutomaticChecks($0) })).settingsTarget(.updates)
            HStack {
                Text("Includes the app, Edge Dock and bundled CLI.")
                    .font(.caption).foregroundStyle(.secondary)
                Spacer()
                CheckForUpdatesButton(updater: updater)
            }
        } else {
            Text("This development build has no automatic update channel. Install a newer build manually.")
                .font(.caption).foregroundStyle(.secondary)
        }
    }
}
