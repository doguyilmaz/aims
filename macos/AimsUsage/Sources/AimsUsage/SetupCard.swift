import SwiftUI
import UsageCore

struct SetupCard: View {
    let model: UsageModel
    let report: DoctorReport
    @State private var accounts: AccountsModel
    @State private var addingTool: ToolAccounts?
    @State private var skipped: Set<Step> = []

    init(model: UsageModel, report: DoctorReport) {
        self.model = model
        self.report = report
        _accounts = State(initialValue: AccountsModel(
            terminalCommand: model.terminalLoginCommand,
            terminalDidFinish: { [weak model] in await model?.health.recheckAfterTerminal() },
            run: model.runAims))
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack {
                Text("Setup").font(.headline)
                Spacer()
                Button("Skip setup") { model.setupSkipped = true }
                    .buttonStyle(.plain).foregroundStyle(.secondary)
            }
            let tools = report.installedTools
            step(.tools, "Tools found", done: !tools.isEmpty) {
                Text(tools.isEmpty ? "No supported tools found." : tools.map(\.title).joined(separator: ", "))
                    .foregroundStyle(.secondary)
            }
            step(.accounts, "Add accounts") {
                let profileTools = tools.filter { AccountCapabilities($0).allows(.login) }
                if profileTools.isEmpty {
                    Text("Install a tool with profile support to add an account.").foregroundStyle(.secondary)
                } else {
                    ForEach(profileTools) { tool in
                        Button("Add \(tool.title) account") { addingTool = tool }
                    }
                }
            }
            integration(.shell, "Shell integration", actionTitle: "Enable shell integration")
            integration(.keepalive, "Login keepalive", actionTitle: "Enable keepalive")
            if let error = model.health.error {
                Label(error, systemImage: "exclamationmark.triangle").foregroundStyle(.orange)
                    .font(.caption)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(14)
        .background(.primary.opacity(0.04), in: RoundedRectangle(cornerRadius: 10))
        .controlSize(.small)
        .sheet(item: $addingTool) { tool in
            AddAccountSheet(tool: tool, title: tool.title, accounts: accounts, adopt: false) {}
        }
    }

    private enum Step: String {
        case tools, accounts, shell, keepalive
    }

    private func integration(_ stepID: Step, _ title: String, actionTitle: String) -> some View {
        let check = report.check(stepID.rawValue)
        return step(stepID, title, done: check?.status == .ok) {
            if let action = check?.action {
                Button(actionTitle) { Task { await model.health.perform(action) } }
                    .disabled(model.health.isBusy)
            }
        }
    }

    private func step<Content: View>(
        _ id: Step, _ title: String, done: Bool = false, @ViewBuilder content: () -> Content
    ) -> some View {
        let isSkipped = skipped.contains(id)
        return VStack(alignment: .leading, spacing: 5) {
            HStack {
                Label(title, systemImage: done ? "checkmark.circle.fill" : isSkipped ? "minus.circle" : "circle")
                    .foregroundStyle(isSkipped ? .secondary : .primary)
                Spacer()
                if !done {
                    Button(isSkipped ? "Undo" : "Skip") {
                        if isSkipped { skipped.remove(id) } else { skipped.insert(id) }
                    }
                    .buttonStyle(.plain).foregroundStyle(.secondary)
                    .accessibilityLabel(isSkipped ? "Undo skip for \(title)" : "Skip \(title)")
                }
            }
            if !isSkipped { content().font(.caption) }
        }
    }
}
