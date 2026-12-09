import SwiftUI

struct HealthSettings: View {
    let model: UsageModel

    private var health: HealthModel { model.health }
    private var isPreview: Bool { model.fixtureURL != nil }

    var body: some View {
        Form {
            if isPreview {
                Text("Health checks are unavailable in preview.").foregroundStyle(.secondary)
            } else {
                controls
                if let error = health.error {
                    Label(error, systemImage: "exclamationmark.triangle").foregroundStyle(.orange)
                        .textSelection(.enabled)
                }
                if let report = health.report {
                    Section {
                        ForEach(report.checks.indices, id: \.self) { index in
                            row(report.checks[index])
                        }
                    }
                }
            }
        }
        .formStyle(.grouped)
        .task {
            if !isPreview { await health.refresh() }
        }
    }

    private var controls: some View {
        HStack {
            Button("Recheck") { Task { await health.refresh() } }
            Button("Check logins") { Task { await health.refresh(checkLogins: true) } }
                .help("Inspect local provider logins. This may access the keychain.")
            if health.report?.profileCount == 0 && model.setupSkipped {
                Button("Show setup again") { model.resetSetup() }
            }
            if health.isBusy { ProgressView().controlSize(.small).padding(.leading, 4) }
        }
        .disabled(health.isBusy)
    }

    private func row(_ check: DoctorReport.Check) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 12) {
            Label {
                Text(check.message).textSelection(.enabled)
            } icon: {
                statusIcon(check.status)
            }
            Spacer(minLength: 8)
            if let action = check.action, let command = check.command {
                Button(action.title) { Task { await health.perform(action) } }
                    .controlSize(.small)
                    .disabled(health.isBusy || health.terminalActions.contains(action))
                    .help(command)
            }
        }
    }

    private func statusIcon(_ status: DoctorReport.Status) -> some View {
        let (symbol, tint, title): (String, Color, String) = switch status {
        case .ok: ("checkmark.circle.fill", .green, "OK")
        case .info: ("info.circle", .secondary, "Information")
        case .warn: ("exclamationmark.triangle.fill", .orange, "Warning")
        case .fail: ("xmark.circle.fill", .red, "Failed")
        }
        return Image(systemName: symbol).foregroundStyle(tint).accessibilityLabel(title)
    }
}
