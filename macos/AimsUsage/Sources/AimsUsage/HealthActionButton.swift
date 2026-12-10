import SwiftUI

struct HealthActionButton: View {
    let check: DoctorReport.Check
    let health: HealthModel

    var body: some View {
        if let action = check.action, let command = check.command {
            Button(action.title) { Task { await health.perform(action) } }
                .controlSize(.small)
                .disabled(health.isBusy || health.terminalActions.contains(action))
                .help(command)
        }
    }
}
