import AppKit
import Combine
import Foundation
import Sparkle

@MainActor
final class AppUpdater: ObservableObject {
    @Published private(set) var canCheckForUpdates = false
    @Published private(set) var automaticChecks = false
    private let controller: SPUStandardUpdaterController?
    private let installer: SilentInstaller

    init(bundle: Bundle = .main) {
        let installer = SilentInstaller()
        self.installer = installer
        guard bundle.object(forInfoDictionaryKey: "AimsUsagePreview") as? Bool != true,
            bundle.object(forInfoDictionaryKey: "AimsUsageDemo") as? Bool != true,
            ProcessInfo.processInfo.environment["AIMS_USAGE_FIXTURE"] == nil,
            let feed = bundle.object(forInfoDictionaryKey: "SUFeedURL") as? String,
            let url = URL(string: feed), url.scheme == "https", url.host != nil,
            let key = bundle.object(forInfoDictionaryKey: "SUPublicEDKey") as? String,
            Data(base64Encoded: key)?.count == 32
        else {
            controller = nil
            return
        }
        let controller = SPUStandardUpdaterController(
            startingUpdater: false, updaterDelegate: installer, userDriverDelegate: nil)
        self.controller = controller
        controller.updater.publisher(for: \.canCheckForUpdates).assign(to: &$canCheckForUpdates)
        controller.updater.publisher(for: \.automaticallyChecksForUpdates).assign(to: &$automaticChecks)
    }

    var isConfigured: Bool { controller != nil }

    /// A menu bar app is rarely quit, so a downloaded update would wait for a
    /// quit that never comes; it is installed as soon as it is ready instead.
    /// While automatic checks are on, the bundled CLI also upgrades an older
    /// terminal aims from Homebrew, npm or the install script every hour, in a
    /// detached process.
    func start() {
        guard let controller else { return }
        controller.startUpdater()
        controller.updater.automaticallyDownloadsUpdates = true
        guard let cli = Bundle.main.url(forResource: "aims", withExtension: nil) else { return }
        Task { [weak self] in
            while !Task.isCancelled {
                if self?.automaticChecks == true {
                    _ = try? await UsageCommand().run(executable: cli, arguments: ["__cli-update"])
                }
                try? await Task.sleep(for: .seconds(3600))
            }
        }
    }

    func checkForUpdates() {
        guard canCheckForUpdates else { return }
        NSApp.activate(ignoringOtherApps: true)
        controller?.checkForUpdates(nil)
    }

    func setAutomaticChecks(_ enabled: Bool) {
        controller?.updater.automaticallyChecksForUpdates = enabled
    }
}

private final class SilentInstaller: NSObject, SPUUpdaterDelegate {
    func updater(
        _ updater: SPUUpdater, willInstallUpdateOnQuit item: SUAppcastItem,
        immediateInstallationBlock immediateInstallHandler: @escaping () -> Void
    ) -> Bool {
        DispatchQueue.main.async { immediateInstallHandler() }
        return true
    }
}
