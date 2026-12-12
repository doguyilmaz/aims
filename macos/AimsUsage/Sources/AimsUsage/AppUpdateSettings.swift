import SwiftUI

struct AppUpdateSettings: View {
    @ObservedObject var updater: AppUpdater

    var body: some View {
        if updater.isConfigured {
            Toggle(isOn: Binding(get: { updater.automaticChecks }, set: { updater.setAutomaticChecks($0) })) {
                SettingsRowLabel("Automatically check for app updates", "arrow.down.circle")
            }.settingsTarget(.updates)
            HStack {
                Text("Includes Aims Usage and the bundled CLI.")
                    .font(.callout).foregroundStyle(.secondary)
                Spacer()
                CheckForUpdatesButton(updater: updater)
            }
        } else {
            SettingsRowLabel("Automatic updates unavailable", "arrow.down.circle",
                detail: "Install a newer build manually to update this version.")
        }
    }
}
