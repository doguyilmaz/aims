import SwiftUI

struct DoctorProviderRow: View {
    let provider: DoctorReport.Provider
    let model: UsageModel
    let setup: Bool
    @State private var accounts: AccountsModel
    @State private var isAdding = false

    init(provider: DoctorReport.Provider, model: UsageModel, setup: Bool = false) {
        self.provider = provider
        self.model = model
        self.setup = setup
        _accounts = State(initialValue: AccountsModel(
            terminalCommand: model.terminalLoginCommand,
            terminalDidFinish: { [weak model] in await model?.health.recheckAfterChange() },
            run: model.runAims))
    }

    private var health: HealthModel { model.health }

    var body: some View {
        HStack(spacing: 10) {
            HStack(spacing: 10) {
                ProviderMark(id: provider.id, size: 20)
                VStack(alignment: .leading, spacing: 3) {
                    Text(provider.title)
                    Label {
                        Text(provider.summary)
                    } icon: {
                        HealthStatusIcon(status: provider.status)
                    }
                    .font(.caption).foregroundStyle(.secondary)
                    if !setup, let summary = provider.update?.summary {
                        Text(summary).font(.caption).foregroundStyle(.secondary)
                    }
                    if !setup, let error = health.updateErrors[provider.id] {
                        Label(DoctorReport.Check.updateErrorLabel, systemImage: "exclamationmark.triangle")
                            .font(.caption).foregroundStyle(.orange).help(error)
                    }
                }
            }
            .help(provider.installationDetail)
            Spacer(minLength: 8)
            if health.updatingProviders.contains(provider.id) {
                ProgressView().controlSize(.small).accessibilityLabel(DoctorReport.Check.updatingLabel)
            } else if !setup, let update = provider.update {
                if update.isAvailable {
                    updateButton(update).controlSize(.small).help(update.command)
                } else if update.latest == nil {
                    Menu {
                        updateButton(update).help(update.command)
                    } label: {
                        Image(systemName: "ellipsis.circle")
                    }
                    .menuStyle(.borderlessButton)
                    .menuIndicator(.hidden)
                    .fixedSize()
                    .accessibilityLabel(DoctorReport.Check.updateMenuLabel)
                    .help(update.command)
                }
            }
            if let nativeAccount = provider.nativeAccount {
                HealthActionButton(check: nativeAccount, health: model.health)
            } else if provider.accountNames != nil, AccountCapabilities(provider.tool).allows(.login) {
                Group {
                    if setup { addButton.buttonStyle(.borderedProminent) } else { addButton }
                }
                    .controlSize(.small)
                    .disabled(model.health.isBusy || accounts.isBusy(provider.id))
                    .accessibilityLabel("Add \(provider.title) account")
                    .help(AccountCommand.help(AccountCommand.login(provider.id, "<name>")))
            }
        }
        .sheet(isPresented: $isAdding) {
            AddAccountSheet(
                tool: provider.tool, title: provider.title, accounts: accounts, adopt: false,
                knownAccountNames: provider.accountNames) {}
        }
    }

    private var addButton: some View {
        Button("Add account") { isAdding = true }
    }

    private func updateButton(_ update: DoctorReport.Check.Update) -> some View {
        Button(update.actionTitle) { Task { await health.updateProvider(provider.id) } }
    }
}
