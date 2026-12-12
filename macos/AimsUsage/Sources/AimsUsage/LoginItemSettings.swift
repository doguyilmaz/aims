import AppKit
import ServiceManagement
import SwiftUI

@MainActor
protocol LoginItemService {
    var status: SMAppService.Status { get }
    func register() throws
    func unregister() throws
}

extension SMAppService: LoginItemService {}

@Observable
final class LoginItemModel {
    private let service: any LoginItemService
    private(set) var status: SMAppService.Status
    private(set) var errorMessage: String?

    init(service: any LoginItemService) {
        self.service = service
        status = service.status
    }

    func refresh() {
        status = service.status
        errorMessage = nil
    }

    func setEnabled(_ enabled: Bool) {
        refresh()
        guard status == (enabled ? .notRegistered : .enabled) else { return }
        do {
            if enabled {
                try service.register()
            } else {
                try service.unregister()
            }
        } catch {
            errorMessage = error.localizedDescription
        }
        // macOS can require approval even when register() succeeds.
        status = service.status
        if status == .requiresApproval || status == (enabled ? .enabled : .notRegistered) {
            errorMessage = nil
        } else if errorMessage == nil {
            errorMessage = "macOS hasn’t confirmed the change. Check Login Items in System Settings."
        }
    }
}

struct LoginItemSettings: View {
    @State private var model: LoginItemModel

    init(service: any LoginItemService = SMAppService.mainApp) {
        _model = State(initialValue: LoginItemModel(service: service))
    }

    var body: some View {
        Group {
            switch model.status {
            case .enabled, .notRegistered:
                Toggle(isOn: Binding(get: { model.status == .enabled }, set: { model.setEnabled($0) })) {
                    SettingsRowLabel("Open Aims Usage at login", "power")
                }
                .settingsTarget(.login)
                .help("Show Aims Usage in the menu bar when you sign in to your Mac.")
            case .requiresApproval:
                LabeledContent("Allow Aims Usage to open at login") {
                    Button("Open Login Items…") { SMAppService.openSystemSettingsLoginItems() }
                }.settingsTarget(.login)
            case .notFound:
                Text("macOS couldn’t find Aims Usage in Login Items. Check that the app is installed in Applications.")
            @unknown default:
                Text("macOS couldn’t determine the login item status.")
            }
        }
        .onAppear { model.refresh() }
        .onReceive(NotificationCenter.default.publisher(for: NSApplication.didBecomeActiveNotification)) { _ in
            model.refresh()
        }
        if let error = model.errorMessage {
            Text(error).font(.caption).foregroundStyle(.orange).textSelection(.enabled)
        }
    }
}
