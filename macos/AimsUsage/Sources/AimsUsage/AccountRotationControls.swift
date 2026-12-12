import SwiftUI
import UsageCore

struct AccountRotationControls: View {
    let tool: String
    let account: AccountStatus
    let accounts: AccountsModel

    private var key: String { accounts.key(tool, account.name) }
    private var busy: Bool { accounts.isBusy(tool, account.name) || accounts.readOnly }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 12) {
                if let thresholds = account.thresholds {
                    thresholdStepper(.short, thresholds.short, own: account.ownThresholds.short)
                    thresholdStepper(.weekly, thresholds.weekly, own: account.ownThresholds.weekly)
                    Button("Use global") { Task { await accounts.useGlobalThresholds(tool, account.name) } }
                        .buttonStyle(.link).font(.caption)
                        .help("aims failover threshold \(tool) \(account.name) --reset")
                        .disabled(account.ownThresholds == FailoverThresholds(short: 0, weekly: 0))
                }
            }
            .disabled(busy)
            if let error = accounts.changeErrors[key] {
                Label(error, systemImage: "exclamationmark.triangle").font(.caption).foregroundStyle(.orange)
                    .textSelection(.enabled)
            }
        }
    }

    private func thresholdStepper(_ window: ThresholdWindow, _ value: Double, own: Double) -> some View {
        ThresholdStepper(window: window, value: Int(value), inherited: own == 0) { percent in
            await accounts.setThreshold(tool, account.name, window, percent)
        }
        .help("aims failover threshold \(tool) \(account.name) \(window.flag) N: the usage at which it counts as near its limit.")
    }
}

/// The thresholds of every account without its own.
struct GlobalThresholdsSection: View {
    let accounts: AccountsModel

    var body: some View {
        if let global = accounts.globalThresholds {
            VStack(alignment: .leading, spacing: 6) {
                Text("Every account").font(.headline).accessibilityAddTraits(.isHeader)
                HStack(spacing: 12) {
                    SettingsRowLabel("Switch accounts at", "arrow.triangle.swap")
                    Spacer()
                    ThresholdStepper(window: .short, value: Int(global.short), inherited: false) { percent in
                        await accounts.setGlobalThreshold(.short, percent)
                    }
                    ThresholdStepper(window: .weekly, value: Int(global.weekly), inherited: false) { percent in
                        await accounts.setGlobalThreshold(.weekly, percent)
                    }
                }
                .padding(12)
                .background(.quaternary.opacity(0.35), in: RoundedRectangle(cornerRadius: 10))
                .settingsTarget(.thresholds)
                .disabled(accounts.changing.contains(AccountsModel.global) || accounts.readOnly)
                .help("aims failover threshold --5h N --7d N: the usage at which an account counts as near its limit.")
                if let error = accounts.changeErrors[AccountsModel.global] {
                    Label(error, systemImage: "exclamationmark.triangle").font(.caption).foregroundStyle(.orange)
                }
            }
        }
    }
}

/// A percentage from 1 to 100 that commits once the clicks pause, so a held Stepper runs aims once.
struct ThresholdStepper: View {
    let window: ThresholdWindow
    let value: Int
    let inherited: Bool
    let commit: (Int) async -> Void
    @State private var draft: Int?

    var body: some View {
        Stepper(value: Binding(get: { draft ?? value }, set: { draft = $0 }), in: 1...100) {
            HStack(spacing: 4) {
                Text(window.label).foregroundStyle(.secondary)
                Text("\(draft ?? value)%").monospacedDigit()
                if inherited && draft == nil { Text("global").font(.caption).foregroundStyle(.tertiary) }
            }
        }
        .controlSize(.small)
        .task(id: draft) {
            guard let draft, draft != value else {
                self.draft = nil
                return
            }
            do { try await Task.sleep(for: .seconds(0.6)) } catch { return }
            await Task { await commit(draft) }.value
            if self.draft == draft { self.draft = nil }
        }
    }
}
