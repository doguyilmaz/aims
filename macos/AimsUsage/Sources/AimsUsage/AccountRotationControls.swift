import SwiftUI
import UsageCore

/// An account's place in rotation and its failover thresholds, changed with aims hold and aims failover threshold.
struct AccountRotationControls: View {
    let tool: ToolAccounts
    let account: AccountStatus
    let accounts: AccountsModel

    private var key: String { "\(tool.tool)/\(account.name)" }
    private var busy: Bool { accounts.changing.contains(key) || accounts.readOnly }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 12) {
                if let held = account.held {
                    Toggle(
                        "In rotation",
                        isOn: Binding(
                            get: { !held },
                            set: { on in Task { await accounts.setInRotation(tool.tool, account.name, on) } })
                    )
                    .toggleStyle(.switch).controlSize(.small)
                    .help(
                        held
                            ? "On hold: only an explicit start (@\(account.name)) uses it. aims hold \(tool.tool) \(account.name) --off"
                            : "aims hold \(tool.tool) \(account.name): leave it out of automatic choices.")
                }
                Spacer()
                if let thresholds = account.thresholds {
                    thresholdStepper(.short, thresholds.short, own: account.ownThresholds.short)
                    thresholdStepper(.weekly, thresholds.weekly, own: account.ownThresholds.weekly)
                    Button("Use global") { Task { await accounts.useGlobalThresholds(tool.tool, account.name) } }
                        .buttonStyle(.link).font(.caption)
                        .help("aims failover threshold \(tool.tool) \(account.name) --reset")
                        .frame(width: ThresholdStepper.trailingSlot, alignment: .trailing)
                        .hidden(account.ownThresholds == FailoverThresholds(short: 0, weekly: 0))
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
            await accounts.setThreshold(tool.tool, account.name, window, percent)
        }
        .help("aims failover threshold \(tool.tool) \(account.name) \(window.flag) N: the usage at which it counts as near its limit.")
    }
}

/// The thresholds of every account without its own.
struct GlobalThresholdsSection: View {
    let accounts: AccountsModel

    var body: some View {
        if let global = accounts.globalThresholds {
            Section {
                HStack(spacing: 12) {
                    Text("Switch accounts at")
                    Spacer()
                    ThresholdStepper(window: .short, value: Int(global.short), inherited: false) { percent in
                        await accounts.setGlobalThresholds(.init(short: Double(percent), weekly: global.weekly))
                    }
                    ThresholdStepper(window: .weekly, value: Int(global.weekly), inherited: false) { percent in
                        await accounts.setGlobalThresholds(.init(short: global.short, weekly: Double(percent)))
                    }
                    Color.clear.frame(width: ThresholdStepper.trailingSlot, height: 1)
                }
                .disabled(accounts.changing.contains(AccountsModel.global) || accounts.readOnly)
                .help("aims failover threshold --5h N --7d N: the usage at which an account counts as near its limit.")
                if let error = accounts.changeErrors[AccountsModel.global] {
                    Label(error, systemImage: "exclamationmark.triangle").font(.caption).foregroundStyle(.orange)
                }
            } header: {
                Text("Every account")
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

    static let trailingSlot: CGFloat = 64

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

extension View {
    @ViewBuilder fileprivate func hidden(_ hide: Bool) -> some View {
        if hide { hidden() } else { self }
    }
}
