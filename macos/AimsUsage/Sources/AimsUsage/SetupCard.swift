import SwiftUI
import UsageCore

struct SetupCard: View {
    private typealias Step = UsageModel.SetupStep

    let model: UsageModel
    let report: DoctorReport
    @State private var accounts: AccountsModel
    @State private var addingTool: ToolAccounts?

    init(model: UsageModel, report: DoctorReport) {
        self.model = model
        self.report = report
        _accounts = State(
            initialValue: AccountsModel(
                terminalCommand: model.terminalLoginCommand,
                terminalDidFinish: { [weak model] in await model?.health.recheckAfterChange() },
                run: model.runAims))
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack {
                Text("Setup").font(.headline)
                Spacer()
                if canFinish {
                    Button("Done") { model.resetSetup() }
                } else {
                    Button("Skip setup") {
                        model.setupInProgress = false
                        model.setupSkipped = true
                    }
                    .buttonStyle(.plain).foregroundStyle(.secondary)
                }
            }
            let tools = report.installedTools
            step(.tools, "Tools found", done: !tools.isEmpty) {
                Text(tools.isEmpty ? "No supported tools found." : tools.map(\.title).joined(separator: ", "))
                    .foregroundStyle(.secondary)
            }
            step(.accounts, DoctorReport.Action.addAccounts.title, done: report.accountsAdded) {
                let profileTools = tools.filter { AccountCapabilities($0).allows(.login) }
                if !report.accountsAdded {
                    if profileTools.isEmpty {
                        Text("Install a tool with profile support to add an account.").foregroundStyle(.secondary)
                    } else {
                        ForEach(profileTools) { tool in
                            Button("Add \(tool.title) account") { addingTool = tool }
                        }
                    }
                }
            }
            integration(.shell, "Shell integration")
            integration(.keepalive, "Login keepalive")
            if let error = model.health.error {
                Label(error, systemImage: "exclamationmark.triangle").foregroundStyle(.orange)
                    .font(.caption)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(14)
        .background(.primary.opacity(0.04), in: RoundedRectangle(cornerRadius: 10))
        .controlSize(.small)
        .onAppear {
            if report.profileCount == 0 && !model.setupInProgress { model.setupInProgress = true }
        }
        .sheet(item: $addingTool) { tool in
            AddAccountSheet(tool: tool, title: tool.title, accounts: accounts, adopt: false) {}
        }
    }

    private var canFinish: Bool {
        report.accountsAdded
            && [Step.shell, .keepalive].allSatisfy {
                model.skippedSetupSteps.contains($0) || report.check($0.rawValue)?.status == .ok
            }
    }

    private func integration(_ stepID: Step, _ title: String) -> some View {
        let check = report.check(stepID.rawValue)
        return step(stepID, title, done: check?.status == .ok) {
            if let check, let action = check.action, let command = check.command {
                Button(action.title) { Task { await model.health.perform(action) } }
                    .disabled(model.health.isBusy || model.health.terminalActions.contains(action))
                    .help(command)
            }
        }
    }

    private func step<Content: View>(
        _ id: Step, _ title: String, done: Bool = false, @ViewBuilder content: () -> Content
    ) -> some View {
        let isSkipped = !done && model.skippedSetupSteps.contains(id)
        return VStack(alignment: .leading, spacing: 5) {
            HStack {
                Label(title, systemImage: done ? "checkmark.circle.fill" : isSkipped ? "minus.circle" : "circle")
                    .foregroundStyle(isSkipped ? .secondary : .primary)
                Spacer()
                if !done {
                    Button(isSkipped ? "Undo" : "Skip") {
                        if isSkipped {
                            model.skippedSetupSteps.remove(id)
                        } else {
                            model.skippedSetupSteps.insert(id)
                        }
                    }
                    .buttonStyle(.plain).foregroundStyle(.secondary)
                    .accessibilityLabel(isSkipped ? "Undo skip for \(title)" : "Skip \(title)")
                }
            }
            if !isSkipped { content().font(.caption) }
        }
    }
}
